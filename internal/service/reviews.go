package service

import (
	"context"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
)

// reviewsEvery is how often the scan looks at each match's checkout. A
// checkout whose git files did not change costs a few stats, no git.
const reviewsEvery = 5 * time.Second

// reviewMatchTimeout bounds the git of one match: a slow one gives its own
// "cannot-read" and leaves the others be.
var reviewMatchTimeout = 10 * time.Second

// reviewTagsEvery is how often the scan asks each remote for its tags.
const reviewTagsEvery = 10 * time.Minute

// reviewScan is what the last scan read. Only the scan touches it.
type reviewScan struct {
	cfgStamp string
	cfg      config.Review
	seen     map[string]reviewSeen // by session name
	tagsMu   sync.Mutex
	tags     map[string]remoteTags // by remote url
}

// remoteTags is what a remote last said of its tags: commit by tag name.
type remoteTags struct {
	at    time.Time
	stamp string
	tags  map[string]string
}

// reviewSeen is one match as the last scan found it. The scan runs git
// for it again only when stamp changes: a stat of the git files a commit,
// a push or a fetch touches, of its stores, of the config, and the tags
// its remotes last named.
type reviewSeen struct {
	dir, gitDir, commonDir string
	gitStamp, stamp        string // stamp "": decide again next scan
	repo                   string
	remotes                map[string]string // push url by remote name
	sums                   []review.Summary
}

// reviewsLoop keeps Doc.Reviews. A service with no binary writes no hooks,
// so no push of its matches waits.
func (s *Service) reviewsLoop(ctx context.Context) {
	if s.Exe == "" {
		return
	}
	t := time.NewTicker(reviewsEvery)
	defer t.Stop()
	for {
		s.scanReviews(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scanReviews decides, for each match in a checkout, whether its push
// waits and whether a remote has a head of it that skipped the hold, with
// the hold's own decision, and publishes what it finds.
func (s *Service) scanReviews(ctx context.Context) {
	run := s.ReviewGit
	if run == nil {
		run = gitscan.Git
	}
	sc := &s.reviewScan
	if stamp := fileStamp(config.Path()); stamp != sc.cfgStamp || sc.seen == nil {
		cfg, _ := config.Load(config.Path()) // a broken config: the default gate, as the hold
		sc.cfgStamp, sc.cfg = stamp, cfg.Review
	}
	s.mu.Lock()
	sessions := s.cur.Sessions
	s.mu.Unlock()
	seen := make(map[string]reviewSeen, len(sessions))
	var sums []review.Summary
	for _, x := range sessions {
		if x.Name == "" || x.Cwd == "" {
			continue
		}
		if _, dup := seen[x.Name]; dup {
			continue
		}
		next := s.reviewOf(ctx, run, x.Name, x.Cwd, sc.seen[x.Name])
		seen[x.Name] = next
		sums = append(sums, next.sums...)
	}
	sc.seen = seen
	s.mu.Lock()
	same := reflect.DeepEqual(s.cur.Reviews, sums)
	s.cur.Reviews = sums
	s.mu.Unlock()
	if !same {
		s.broadcast()
	}
}

// reviewOf reads the match name in dir again when its stamp changed.
func (s *Service) reviewOf(ctx context.Context, run gitscan.Runner, name, dir string, last reviewSeen) reviewSeen {
	ctx, cancel := context.WithTimeout(ctx, reviewMatchTimeout)
	defer cancel()
	next := reviewSeen{dir: dir}
	cannot := func(err error) reviewSeen {
		next.stamp = ""
		next.sums = []review.Summary{{Session: name, Repo: next.repo, State: "cannot-read", Note: err.Error()}}
		return next
	}
	if last.dir == dir && last.gitDir != "" {
		next.gitDir, next.commonDir = last.gitDir, last.commonDir
	} else {
		out, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
		if ctx.Err() != nil {
			return cannot(ctx.Err())
		}
		dirs := strings.Fields(string(out))
		if err != nil || len(dirs) != 2 {
			if !hasGitAbove(dir) {
				return next // no checkout: nothing to push
			}
			if err == nil {
				err = fmt.Errorf("git answered %q", out)
			}
			return cannot(fmt.Errorf("git cannot read the checkout: %w", err))
		}
		next.gitDir, next.commonDir = dirs[0], dirs[1]
	}
	next.gitStamp = refsStamp(next.gitDir, next.commonDir)
	if next.gitStamp == last.gitStamp && last.remotes != nil {
		next.repo, next.remotes = last.repo, last.remotes
	} else {
		next.repo = review.RepoKey(ctx, run, dir)
		remotes, err := pushURLs(ctx, run, dir)
		if err != nil {
			if ctx.Err() != nil {
				return cannot(ctx.Err())
			}
			return cannot(err)
		}
		next.remotes = remotes
	}
	if len(next.remotes) == 0 {
		return next // no remote: nothing to push to
	}
	tags := map[string]map[string]string{}
	next.stamp = next.gitStamp + review.StoresStamp(s.reviewsRoot(), next.repo) + s.reviewScan.cfgStamp
	for _, r := range sortedKeys(next.remotes) {
		t := s.tagsOf(ctx, run, dir, r, next.remotes[r])
		tags[r] = t.tags
		next.stamp += t.stamp
	}
	if next.stamp == last.stamp {
		next.sums = last.sums
		return next
	}
	sums, err := s.judgeMatch(ctx, run, name, dir, next, tags)
	if err != nil {
		return cannot(err)
	}
	next.sums = sums
	if slices.ContainsFunc(next.sums, func(r review.Summary) bool { return r.State == "cannot-read" }) {
		next.stamp = "" // read it again next scan
	}
	return next
}

// hasGitAbove: dir or a folder above it has a .git, so a git that cannot
// read it is a broken checkout, not none.
func hasGitAbove(dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// pushURLs is the push url of each remote of the checkout in dir.
func pushURLs(ctx context.Context, run gitscan.Runner, dir string) (map[string]string, error) {
	out, err := run(ctx, dir, "remote", "-v")
	if err != nil {
		return nil, fmt.Errorf("git cannot list the remotes: %w", err)
	}
	urls := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		if u, isPush := strings.CutSuffix(rest, " (push)"); ok && isPush && name != "" {
			urls[name] = u
		}
	}
	return urls, nil
}

// tagsOf is what the remote called name at url last said of its tags,
// asked again once reviewTagsEvery. A remote that does not answer is
// logged and keeps what it said before.
func (s *Service) tagsOf(ctx context.Context, run gitscan.Runner, dir, name, url string) remoteTags {
	sc := &s.reviewScan
	sc.tagsMu.Lock()
	t, ok := sc.tags[url]
	sc.tagsMu.Unlock()
	if ok && time.Since(t.at) < reviewTagsEvery {
		return t
	}
	t.at = time.Now()
	out, err := run(ctx, dir, "ls-remote", "--tags", "--", url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "matchblox: review: %s does not list its tags: %v\n", name, err)
	} else {
		t.tags = map[string]string{}
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			sha, ref, ok := strings.Cut(line, "\t")
			tag, isTag := strings.CutPrefix(ref, "refs/tags/")
			if !ok || !isTag {
				continue
			}
			if peeled, ok := strings.CutSuffix(tag, "^{}"); ok {
				t.tags[peeled] = sha // the commit an annotated tag names
			} else if _, seen := t.tags[tag]; !seen {
				t.tags[tag] = sha
			}
		}
		t.stamp = fmt.Sprint(t.tags)
	}
	sc.tagsMu.Lock()
	if sc.tags == nil {
		sc.tags = map[string]remoteTags{}
	}
	sc.tags[url] = t
	sc.tagsMu.Unlock()
	return t
}

// reviewRef is one ref of one remote the scan judges.
type reviewRef struct {
	remote, branch, ref, sha string // branch: the review it is read in
}

// judgeMatch judges each ref a remote has of the match's work, when no
// approval or pass covers it, and the local head of the branch checked
// out when it is not what origin has.
func (s *Service) judgeMatch(ctx context.Context, run gitscan.Runner, name, dir string, m reviewSeen, tags map[string]map[string]string) ([]review.Summary, error) {
	headFile, err := os.ReadFile(filepath.Join(m.gitDir, "HEAD"))
	if err != nil {
		return nil, err
	}
	branch, onBranch := strings.CutPrefix(strings.TrimSpace(string(headFile)), "ref: refs/heads/")
	head := ""
	if out, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}"); err == nil {
		head = strings.TrimSpace(string(out))
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	local, views, err := refViews(ctx, run, dir, m.remotes)
	if err != nil {
		return nil, err
	}
	mine, err := madeHere(ctx, run, dir, views)
	if err != nil {
		return nil, err
	}
	var watch []reviewRef
	for _, r := range sortedKeys(views) {
		v := views[r]
		for _, b := range sortedKeys(v.Heads) {
			if sha := v.Heads[b]; b != v.DefaultBranch && (mine[sha] || local[b] != "") {
				watch = append(watch, reviewRef{remote: r, branch: b, ref: "refs/heads/" + b, sha: sha})
			}
		}
		store := branch
		if !onBranch {
			store = v.DefaultBranch
		}
		for _, t := range sortedKeys(tags[r]) {
			if sha := tags[r][t]; mine[sha] {
				watch = append(watch, reviewRef{remote: r, branch: store, ref: "refs/tags/" + t, sha: sha})
			}
		}
	}
	cfg := s.reviewScan.cfg
	var sums []review.Summary
	// judge lists in.SHA when it waits, or when it cannot be judged.
	judge := func(in review.JudgeInput, state string) (bool, error) {
		in.Repo, in.Stop, in.Surfaces = m.repo, cfg.StopFor(m.repo), cfg.SurfacesOrDefault()
		cannot := func(err error) (bool, error) {
			sums = append(sums, review.Summary{Session: name, Repo: m.repo, Branch: in.Branch, Head: in.SHA, State: "cannot-read", Note: err.Error()})
			return true, nil
		}
		if in.Branch == "" {
			return cannot(fmt.Errorf("%s has no default branch to read %s in", in.Remote.Name, in.Ref))
		}
		store, err := review.Open(s.reviewsRoot(), m.repo, in.Branch)
		if err != nil {
			return cannot(err)
		}
		in.Store = store
		j, err := review.Judge(ctx, run, dir, in)
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case err != nil:
			return cannot(err)
		case j.Done || !j.Verdict.Waits:
			return false, nil
		}
		sums = append(sums, review.SummaryOf(name, j.Review, j.Verdict, state))
		return true, nil
	}
	ownRemote := "origin"
	if _, ok := views[ownRemote]; !ok {
		ownRemote = sortedKeys(views)[0]
	}
	var seen []string // remote heads of the branch checked out that are listed
	for _, w := range watch {
		in := review.JudgeInput{SHA: w.sha, Branch: w.branch, Ref: w.ref, RemoteSHA: w.sha, Remote: views[w.remote]}
		if b, ok := strings.CutPrefix(w.ref, "refs/heads/"); ok {
			if out, err := run(ctx, dir, "reflog", "show", "--format=%H", "-n", "100", "--end-of-options", "refs/remotes/"+w.remote+"/"+b); err == nil {
				in.Held = strings.Fields(string(out)) // what pushes that the remote took left
			}
		}
		listed, err := judge(in, "pushed-unreviewed")
		if err != nil {
			return nil, err
		}
		if listed && w.remote == ownRemote && w.ref == "refs/heads/"+branch {
			seen = append(seen, w.sha)
		}
	}
	if onBranch && head != "" {
		v := views[ownRemote]
		if remoteSHA := v.Heads[branch]; head != remoteSHA {
			in := review.JudgeInput{SHA: head, Branch: branch, Ref: "refs/heads/" + branch, RemoteSHA: remoteSHA, Remote: v, Seen: seen}
			if _, err := judge(in, "waits"); err != nil {
				return nil, err
			}
		}
	}
	return sums, nil
}

// refViews is the local branches of the checkout in dir, and what it last
// saw of each remote: its remote-tracking refs, with no network. A
// remote's default branch is the one <remote>/HEAD names, else main, else
// master.
func refViews(ctx context.Context, run gitscan.Runner, dir string, urls map[string]string) (map[string]string, map[string]review.RemoteView, error) {
	views := map[string]review.RemoteView{}
	for name, url := range urls {
		views[name] = review.RemoteView{Name: name, URL: url, Heads: map[string]string{}}
	}
	local := map[string]string{}
	out, err := run(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/heads/", "refs/remotes/")
	if err != nil {
		return nil, nil, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if b, ok := strings.CutPrefix(f[1], "refs/heads/"); ok {
			local[b] = f[0]
			continue
		}
		rest, ok := strings.CutPrefix(f[1], "refs/remotes/")
		if !ok {
			continue
		}
		for name, v := range views { // a remote's name may hold a slash
			b, ok := strings.CutPrefix(rest, name+"/")
			switch {
			case !ok:
			case b == "HEAD" && len(f) == 3:
				v.DefaultBranch, _ = strings.CutPrefix(f[2], "refs/remotes/"+name+"/")
			case b != "HEAD":
				v.Heads[b] = f[0]
			}
			views[name] = v
		}
	}
	for name, v := range views {
		for _, b := range []string{"main", "master"} {
			if v.DefaultBranch == "" && v.Heads[b] != "" {
				v.DefaultBranch = b
			}
		}
		views[name] = v
	}
	return local, views, nil
}

// madeHere is the commits the match made: reachable from its local
// branches and tags or from its HEAD's reflog, and from no remote's
// default branch.
func madeHere(ctx context.Context, run gitscan.Runner, dir string, views map[string]review.RemoteView) (map[string]bool, error) {
	args := []string{"rev-list", "--max-count=20000", "--ignore-missing", "--branches", "--tags"}
	if out, err := run(ctx, dir, "reflog", "show", "--format=%H", "-n", "500", "HEAD"); err == nil {
		for _, sha := range slices.Compact(strings.Fields(string(out))) {
			args = append(args, sha)
		}
	}
	args = append(args, "--not")
	for _, v := range views {
		if sha := v.DefaultSHA(); sha != "" {
			args = append(args, sha)
		}
	}
	out, err := run(ctx, dir, args...)
	if err != nil {
		return nil, fmt.Errorf("git cannot list the match's commits: %w", err)
	}
	mine := map[string]bool{}
	for _, sha := range strings.Fields(string(out)) {
		mine[sha] = true
	}
	return mine, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// refsStamp changes when a ref, a reflog, HEAD or the config of the
// checkout changes: a stat of each file under refs and logs.
func refsStamp(gitDir, commonDir string) string {
	h := fnv.New64a()
	for _, p := range []string{
		filepath.Join(gitDir, "HEAD"), filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(commonDir, "packed-refs"), filepath.Join(commonDir, "config"),
	} {
		fmt.Fprintf(h, "%s=%s;", p, fileStamp(p))
	}
	for _, root := range []string{filepath.Join(commonDir, "refs"), filepath.Join(commonDir, "logs", "refs")} {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				fmt.Fprintf(h, "%s=%s;", p, fileStamp(p))
			}
			return nil
		})
	}
	return fmt.Sprintf("%x;", h.Sum64())
}

// fileStamp changes when the file at path changes; "-" when it is not there.
func fileStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}
