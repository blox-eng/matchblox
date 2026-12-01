package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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

// reviewScan is what the last scan read. Only the scan touches it.
type reviewScan struct {
	cfgStamp string
	cfg      config.Review
	seen     map[string]reviewSeen // by session name
}

// reviewSeen is one match as the last scan found it. The scan runs git
// for it again only when stamp changes: a stat of the git files a commit,
// a push or a fetch touches, of its store, and of the config.
type reviewSeen struct {
	dir, gitDir, commonDir string
	gitStamp, stamp        string // stamp "": decide again next scan
	repo, url, branch      string
	store                  *review.Store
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

// scanReviews decides, for each match in a checkout on a branch, whether
// its push waits and whether origin has a head that skipped the hold, with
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
		next.sums = []review.Summary{{Session: name, Repo: next.repo, Branch: next.branch, State: "cannot-read", Note: err.Error()}}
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
			return next // no checkout: nothing to push
		}
		next.gitDir, next.commonDir = dirs[0], dirs[1]
	}
	head, err := os.ReadFile(filepath.Join(next.gitDir, "HEAD"))
	if err != nil {
		return cannot(err)
	}
	branch, onBranch := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if !onBranch {
		return next // a detached HEAD: no branch to push
	}
	next.branch = branch
	stamps := []string{
		filepath.Join(next.gitDir, "HEAD"), filepath.Join(next.gitDir, "logs", "HEAD"),
		filepath.Join(next.commonDir, "packed-refs"), filepath.Join(next.commonDir, "config"),
		filepath.Join(next.commonDir, "refs", "heads", filepath.FromSlash(branch)),
		filepath.Join(next.commonDir, "refs", "remotes", "origin", filepath.FromSlash(branch)),
	}
	for _, p := range stamps {
		next.gitStamp += fileStamp(p) + ";"
	}
	if next.gitStamp == last.gitStamp && last.branch == branch {
		next.repo, next.url, next.store = last.repo, last.url, last.store
	} else {
		next.repo = review.RepoKey(ctx, run, dir)
		if out, err := run(ctx, dir, "remote", "get-url", "--push", "origin"); err == nil {
			next.url = strings.TrimSpace(string(out))
		}
		if ctx.Err() != nil {
			return cannot(ctx.Err())
		}
	}
	if next.url == "" {
		return next // no origin: nothing to push to
	}
	if next.store == nil {
		if next.store, err = review.Open(s.reviewsRoot(), next.repo, branch); err != nil {
			return cannot(err)
		}
	}
	next.stamp = next.gitStamp + next.store.Stamp() + s.reviewScan.cfgStamp
	if next.stamp == last.stamp {
		next.sums = last.sums
		return next
	}
	if next.sums, err = s.judgeMatch(ctx, run, name, dir, next); err != nil {
		return cannot(err)
	}
	if slices.ContainsFunc(next.sums, func(r review.Summary) bool { return r.State == "cannot-read" }) {
		next.stamp = "" // read it again next scan
	}
	return next
}

// judgeMatch judges what origin has of the match's branch, when no
// approval or pass covers it, and the local head when it is not that one.
func (s *Service) judgeMatch(ctx context.Context, run gitscan.Runner, name, dir string, m reviewSeen) ([]review.Summary, error) {
	out, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil // no commit yet
	}
	head := strings.TrimSpace(string(out))
	view, err := trackingView(ctx, run, dir, m.url)
	if err != nil {
		return nil, err
	}
	cfg := s.reviewScan.cfg
	in := review.JudgeInput{
		Branch: m.branch, Ref: "refs/heads/" + m.branch, RemoteSHA: view.Heads[m.branch],
		Remote: view, Repo: m.repo, Store: m.store, Stop: cfg.StopFor(m.repo), Surfaces: cfg.SurfacesOrDefault(),
	}
	if out, err := run(ctx, dir, "reflog", "show", "--format=%H", "-n", "100", "--end-of-options", "refs/remotes/origin/"+m.branch); err == nil {
		in.Held = strings.Fields(string(out)) // what pushes that the remote took left
	}
	var sums []review.Summary
	// judge lists sha when it waits, or when it cannot be judged.
	judge := func(sha, state string) (bool, error) {
		in.SHA = sha
		j, err := review.Judge(ctx, run, dir, in)
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case err != nil:
			sums = append(sums, review.Summary{Session: name, Repo: m.repo, Branch: m.branch, Head: sha, State: "cannot-read", Note: err.Error()})
			return true, nil
		case j.Done || !j.Verdict.Waits:
			return false, nil
		}
		sums = append(sums, review.SummaryOf(name, j.Review, j.Verdict, state))
		return true, nil
	}
	if in.RemoteSHA != "" {
		listed, err := judge(in.RemoteSHA, "pushed-unreviewed")
		if err != nil {
			return nil, err
		}
		if listed {
			in.Seen = []string{in.RemoteSHA} // the local head adds to what is listed already
		}
	}
	if head != in.RemoteSHA {
		if _, err := judge(head, "waits"); err != nil {
			return nil, err
		}
	}
	return sums, nil
}

// trackingView is what the clone last saw of origin, at url: its
// remote-tracking refs, with no network. The default branch is the one
// origin/HEAD names, else main, else master.
func trackingView(ctx context.Context, run gitscan.Runner, dir, url string) (review.RemoteView, error) {
	v := review.RemoteView{Name: "origin", URL: url, Heads: map[string]string{}}
	out, err := run(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/remotes/origin/")
	if err != nil {
		return v, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name, ok := strings.CutPrefix(f[1], "refs/remotes/origin/")
		switch {
		case !ok:
		case name == "HEAD" && len(f) == 3:
			v.DefaultBranch, _ = strings.CutPrefix(f[2], "refs/remotes/origin/")
		case name != "HEAD":
			v.Heads[name] = f[0]
		}
	}
	for _, b := range []string{"main", "master"} {
		if v.DefaultBranch == "" && v.Heads[b] != "" {
			v.DefaultBranch = b
		}
	}
	return v, nil
}

// fileStamp changes when the file at path changes; "-" when it is not there.
func fileStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}
