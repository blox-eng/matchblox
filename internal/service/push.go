package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// pushJudgeTimeout bounds the judgment of one push: the remote is asked
// once, and each line of the default branch is read.
const pushJudgeTimeout = 50 * time.Second

const zeroSHA = "0000000000000000000000000000000000000000"

// pushAsksAtOnce is how many pushes the service judges at once, and
// pushAsksPerOwner how many of them one owner's: a push to a remote that
// never answers holds only its owner's. Past either, a push to the default
// branch waits and every other push goes, unjudged.
const (
	pushAsksAtOnce   = 4
	pushAsksPerOwner = 2
)

// remoteAskTimeout bounds the service's ask of a remote within a push's
// judgment.
const remoteAskTimeout = 10 * time.Second

// pushAct judges the push a match's pre-push hook asks about, as the
// hook's process pid: why it waits, "" when it goes. Only a line to the
// remote's default branch is judged; every other line goes, also when the
// service cannot ask the remote, read its config or open its records.
// A push from a folder no match works in is not judged: plainPush.
// See guarded for which lines are the default branch's. Each branch
// of a push from a checkout is recorded with its owner and whether it
// waits, and the pass of each line that goes is kept: in the service's
// records, which no match can write.
func (s *Service) pushAct(ctx context.Context, pid int, ask proto.PushAsk) proto.PushReply {
	ctx, cancel := context.WithTimeout(ctx, pushJudgeTimeout)
	defer cancel()
	if !filepath.IsAbs(ask.Dir) {
		return proto.PushReply{Why: "push waits: matchblox cannot tell which checkout pushes"}
	}
	ask.Dir = realPath(ask.Dir) // as git names the checkout, and as it is recorded
	if !wellFormed(ask.Refs) {
		return proto.PushReply{Why: "push waits: a line of the push is malformed · push again with git"}
	}
	if !s.callerIn(pid, ask.Dir) {
		return s.plainPush(ask, "push waits: matchblox cannot tell which checkout pushes")
	}
	owner := s.pushOwner(pid)
	if !s.pushAsks.take(owner) {
		return s.plainPush(ask, "push waits: matchblox is judging other pushes · push again in a moment")
	}
	defer s.pushAsks.give(owner)
	run := s.reviewGit()
	if !s.matchCheckout(ctx, run, ask.Dir) {
		return s.plainPush(ask, "push waits: matchblox finds no match working in "+ask.Dir)
	}
	// the repository pushed to, not the one origin names
	repo := repoOf(ask.URL, review.RepoKey(ctx, run, ask.Dir))
	var fault string // why a line to the default branch waits unjudged
	records, err := s.reviewRecords()
	if err != nil {
		fault = "push waits: the review cannot open its records: " + err.Error()
	}
	remote := review.RemoteView{Name: ask.Remote, URL: ask.URL, Heads: map[string]string{}}
	urls, _ := pushURLs(ctx, run, ask.Dir)
	if remoteOfURL(urls, ask.URL) == "" { // the service asks no other URL
		err = errors.New("no remote of the checkout")
		if fault == "" {
			fault = "push waits: matchblox asks only a remote of the checkout · add " + ask.URL + " as one, then push again"
		}
	} else if remote, err = s.askRemote(ctx, ask); err != nil && fault == "" {
		fault = review.RemoteUnseen(remote)
	}
	remote.URL = s.canonURL(ask.URL) // every spelling of the repository is one in the records
	answered := err == nil
	if answered {
		s.remotes.keep(ask.URL, remote, "", s.now()) // under the URL asked, as the scan keeps it
	}
	guard := s.guarded(ctx, run, ask.Dir, records, ask.Remote, &remote)
	cfg, err := config.Load(s.configPath())
	if err != nil && fault == "" { // it may hold a stricter gate
		fault = "push waits: config.toml does not parse: " + err.Error()
	}
	h := hold{run: run, dir: ask.Dir, reviews: s.reviewsRoot(), records: records, remote: remote,
		repo: repo, surfaces: cfg.Review.SurfacesOrDefault(), held: s.remotes.held(remote.URL)}
	h.stop = cfg.Review.StopFor(h.repo)
	top, _ := run(ctx, ask.Dir, "rev-parse", "--show-toplevel")
	// a bare clone has none; another session's checkout records nothing of the caller's
	checkout := records != nil && strings.TrimSpace(string(top)) == ask.Dir && s.ownCheckout(ctx, run, owner, ask.Dir)
	var passes []review.Pass
	var why string
	sc := bufio.NewScanner(strings.NewReader(ask.Refs))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 {
			continue
		}
		local, remoteRef, remoteSHA := f[1], f[2], strings.TrimPrefix(f[3], zeroSHA) // "": the remote has none
		branch, isBranch := strings.CutPrefix(remoteRef, "refs/heads/")
		switch {
		case !isBranch:
			continue // a tag never lands on the default branch
		case local == zeroSHA && slices.Contains(guard, branch) && why == "" && !h.deleteApproved(branch, remoteRef, remoteSHA):
			why = "push waits: deleting " + branch + " on " + ask.Remote + " waits for you, as a rewrite does"
			if checkout {
				if err := records.RecordPush(review.PushRecord{Owner: owner, Dir: ask.Dir, URL: remote.URL, Branch: branch, Head: zeroSHA, Held: true, Over: remoteSHA}); err != nil {
					_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox: review: a push is not recorded:", err)
				}
			}
			continue
		case local == zeroSHA:
			continue // a work branch's delete
		}
		held, base := false, ""
		switch {
		case !slices.Contains(guard, branch) || why != "":
		case fault != "":
			why, held = fault, true
		default:
			var p review.Pass
			var w string
			p, base, w = h.ref(ctx, branch, local, remoteRef, remoteSHA)
			if held = w != ""; held {
				why = w
			} else {
				passes = append(passes, p)
			}
		}
		if checkout && onBranch(ctx, run, ask.Dir, local) {
			if err := records.RecordPush(review.PushRecord{Owner: owner, Dir: ask.Dir, URL: remote.URL, Branch: branch, Head: local, Held: held, Over: remoteSHA, Base: base}); err != nil {
				_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox: review: a push is not recorded:", err)
			}
		}
	}
	if why != "" {
		return proto.PushReply{Why: why}
	}
	if answered { // the push goes: its work branches are there once it lands
		s.remotes.keep(ask.URL, remote, ask.Refs, s.now())
	}
	for _, p := range passes {
		if err := records.AddPass(p); err != nil {
			return proto.PushReply{Why: "push waits: the review cannot keep that " + p.Head[:min(7, len(p.Head))] + " went: " + err.Error()}
		}
	}
	return proto.PushReply{}
}

// wellFormed: each line of refs is git's "<local ref> <local sha>
// <remote ref> <remote sha>", with whole shas.
func wellFormed(refs string) bool {
	for line := range strings.SplitSeq(refs, "\n") {
		f := strings.Fields(line)
		if len(f) != 0 && (len(f) != 4 || !review.IsSHA(f[1]) || !review.IsSHA(f[3])) {
			return false
		}
	}
	return true
}

// askSlots are the pushes the service judges, by owner; the zero owner,
// one the service cannot name, is one owner.
type askSlots struct {
	mu  sync.Mutex
	all int
	by  map[review.Owner]int
}

// take is a slot for one of owner's pushes, if one is free.
func (a *askSlots) take(owner review.Owner) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.all >= pushAsksAtOnce || a.by[owner] >= pushAsksPerOwner {
		return false
	}
	if a.by == nil {
		a.by = map[review.Owner]int{}
	}
	a.all++
	a.by[owner]++
	return true
}

// give frees a slot owner took.
func (a *askSlots) give(owner review.Owner) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.all--
	if a.by[owner]--; a.by[owner] == 0 {
		delete(a.by, owner)
	}
}

// askRemote asks the remote of ask what it has, within remoteWait.
func (s *Service) askRemote(ctx context.Context, ask proto.PushAsk) (review.RemoteView, error) {
	wait := s.remoteWait
	if wait == 0 {
		wait = remoteAskTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return review.AskRemote(ctx, s.remoteGit(), ask.Dir, ask.Remote, ask.URL)
}

// plainPush answers a push the service does not judge: a line to the
// default branch the records name, else to main or master, waits for why;
// every other line goes. Nothing is recorded.
func (s *Service) plainPush(ask proto.PushAsk, why string) proto.PushReply {
	guard := []string{"main", "master"}
	if records, err := s.reviewRecords(); err == nil {
		if b := records.Defaults()[ask.URL].Branch; b != "" {
			guard = []string{b}
		}
	}
	for line := range strings.SplitSeq(ask.Refs, "\n") {
		if f := strings.Fields(line); len(f) == 4 && slices.ContainsFunc(guard, func(b string) bool { return f[2] == "refs/heads/"+b }) {
			return proto.PushReply{Why: why}
		}
	}
	return proto.PushReply{}
}

// callerIn: the process pid, as the kernel named it, works in dir or a
// folder within it. An ask names a checkout; only a hook that git runs
// there may speak for it.
func (s *Service) callerIn(pid int, dir string) bool {
	if pid <= 0 {
		return false
	}
	cwdOf := cwdOf
	if s.procCwd != nil {
		cwdOf = s.procCwd
	}
	cwd, ok := cwdOf(pid)
	if !ok {
		return false
	}
	cwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return false
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return false
	}
	rel, err := filepath.Rel(dir, cwd)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ownCheckout: dir is a checkout of owner's live session, whose push it
// may record: the checkout the session started in; else a checkout of the
// repository it started in, or one inside the folder it started in when
// that is no repository, that no other live session started in. It is
// decided anew on each ask, from the live sessions: an earlier push grants
// nothing. Another session whose folder cannot be read fails it; one whose
// repository the reader refuses takes only a checkout its folder is in. A
// push of no owner owns no card: it is recorded as before.
func (s *Service) ownCheckout(ctx context.Context, run gitscan.Runner, owner review.Owner, dir string) bool {
	if owner == (review.Owner{}) {
		return true
	}
	sessions := s.reviewSessions()
	// top is the checkout d is in: "" when d is in none; ok false when d
	// cannot be read
	top := func(d string) (string, bool) {
		if d == "" {
			return "", false
		}
		out, err := run(ctx, d, "rev-parse", "--show-toplevel")
		if err != nil {
			return "", strings.Contains(err.Error(), "not a git repository")
		}
		return strings.TrimSpace(string(out)), true
	}
	// refused: the reader will not read d's repository, a partial clone
	// say, so its checkout is not known: it holds d and no folder above
	refused := func(d string) bool {
		_, err := run(ctx, d, "rev-parse", "--show-toplevel")
		return err != nil && strings.Contains(err.Error(), "gitread: refused")
	}
	common := func(d string) string {
		out, err := run(ctx, d, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	mine := slices.IndexFunc(sessions, func(x sample.Session) bool {
		return owner.Pane != "" && x.Pane == owner.Pane || owner.Pane == "" && x.Name == owner.Session
	})
	if mine < 0 {
		return false
	}
	if s.sharesGitFolder(ctx, run, sessions, dir) {
		return false
	}
	start := sessions[mine].Cwd
	startTop, ok := top(start)
	switch {
	case !ok:
		return false
	case startTop == dir:
		return true
	case startTop == "" && !inside(start, dir):
		return false
	case startTop != "" && (common(dir) == "" || common(dir) != common(start)):
		return false
	}
	for i, x := range sessions {
		if i == mine {
			continue
		}
		if x.Cwd != "" && refused(x.Cwd) {
			if inside(dir, x.Cwd) {
				return false
			}
			continue
		}
		if t, ok := top(x.Cwd); !ok || t == dir {
			return false
		}
	}
	return true
}

// sharesGitFolder: dir's git folder is that of another checkout the
// service knows, a live session's or one a push was recorded from. A .git
// file can name any git folder that is no checkout's own .git, so two
// checkouts can read as one repository: neither owns it. A git folder
// that cannot be read is shared.
func (s *Service) sharesGitFolder(ctx context.Context, run gitscan.Runner, sessions []sample.Session, dir string) bool {
	gitDir := func(d string) string {
		out, err := run(ctx, d, "rev-parse", "--path-format=absolute", "--git-dir")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	mine := gitDir(dir)
	if mine == "" {
		return true
	}
	var others []string
	for _, x := range sessions {
		others = append(others, x.Cwd)
	}
	if records, err := s.reviewRecords(); err == nil {
		if ps, err := pushesOf(records); err == nil {
			for _, p := range ps {
				others = append(others, p.Dir)
			}
		}
	}
	slices.Sort(others)
	for _, d := range slices.Compact(others) {
		if d == "" || d == dir {
			continue
		}
		if top, err := run(ctx, d, "rev-parse", "--show-toplevel"); err == nil && strings.TrimSpace(string(top)) != dir && gitDir(d) == mine {
			return true
		}
	}
	return false
}

// inside tells if path is dir or inside it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// onBranch: sha is a commit dir has on a local branch or tag. A push
// recorded of any other head would be of a commit the checkout never made.
func onBranch(ctx context.Context, run gitscan.Runner, dir, sha string) bool {
	if !review.IsSHA(sha) {
		return false
	}
	out, err := run(ctx, dir, "for-each-ref", "--count=1", "--format=%(refname)", "--contains", sha, "refs/heads/", "refs/tags/")
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// matchCheckout: dir is the top of a checkout a live match works in, a
// worktree of the repository a session's folder is in, as git in that
// folder lists them, or a checkout a push was recorded from. No git runs
// in dir itself before this says yes.
func (s *Service) matchCheckout(ctx context.Context, run gitscan.Runner, dir string) bool {
	if records, err := s.reviewRecords(); err == nil {
		if ps, err := pushesOf(records); err == nil && slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == dir }) {
			return true
		}
	}
	var asked []string
	for _, x := range s.reviewSessions() {
		if x.Cwd == "" || slices.Contains(asked, x.Cwd) {
			continue
		}
		asked = append(asked, x.Cwd)
		out, err := run(ctx, x.Cwd, "worktree", "list", "--porcelain")
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			if p, ok := strings.CutPrefix(line, "worktree "); ok && realPath(p) == dir {
				return true
			}
		}
	}
	return false
}

// realPath is p with its links followed, as git names a checkout; p
// cleaned when it cannot be followed. A Mac's /var is /private/var.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// reviewSessions are the live sessions with each start folder a realPath,
// so the review compares it with the checkouts git names and the pushes
// recorded. The sessions shown keep the folder as sampled.
func (s *Service) reviewSessions() []sample.Session {
	s.mu.Lock()
	sessions := slices.Clone(s.cur.Sessions)
	s.mu.Unlock()
	for i := range sessions {
		if sessions[i].Cwd != "" {
			sessions[i].Cwd = realPath(sessions[i].Cwd)
		}
	}
	return sessions
}

// pushesOf are the pushes records keeps, each folder a realPath: a record
// of an older service may name its checkout through a link.
func pushesOf(records *review.Records) ([]review.PushRecord, error) {
	ps, err := records.Pushes()
	for i := range ps {
		ps[i].Dir = realPath(ps[i].Dir)
	}
	return ps, err
}

// hold is what every line of one push is decided with.
type hold struct {
	run                      gitscan.Runner
	dir, reviews, repo, stop string
	records                  *review.Records
	surfaces                 map[string][]string
	remote                   review.RemoteView
	held                     []string // the heads of the default branch the service saw the remote hold
}

// deleteApproved: the owner approved deleting branch, which the remote has
// at remoteSHA, at remoteRef of this remote.
func (h hold) deleteApproved(branch, remoteRef, remoteSHA string) bool {
	if h.records == nil { // no seal: no ok counts
		return false
	}
	store, err := review.Open(h.reviews, h.repo, branch)
	return err == nil && store.SealedBy(h.records).ApprovedFor(zeroSHA, review.Target{URL: h.remote.URL, Ref: remoteRef, Over: remoteSHA})
}

// ref decides one line of a push: local goes to remoteRef, which the
// remote has at remoteSHA, read in the review of branch, measured from
// base. A line that goes comes back as the pass to keep once the whole
// push goes.
func (h hold) ref(ctx context.Context, branch, local, remoteRef, remoteSHA string) (pass review.Pass, base, why string) {
	cannot := func(err error) string {
		return fmt.Sprintf("push waits: the review cannot read %s for %s: %v · head %s", branch, remoteRef, err, local[:min(7, len(local))])
	}
	store, err := review.Open(h.reviews, h.repo, branch)
	if err != nil {
		return review.Pass{}, "", cannot(err)
	}
	store.SealedBy(h.records)
	j, err := review.Judge(ctx, h.run, h.dir, review.JudgeInput{
		SHA: local, Branch: branch, Ref: remoteRef, RemoteSHA: remoteSHA,
		Remote: h.remote, Repo: h.repo, Store: store, Stop: h.stop, Surfaces: h.surfaces,
		Passes: h.records.Passes(h.remote.URL, remoteRef), Held: h.held,
	})
	switch {
	case errors.Is(err, review.ErrUnseen):
		return review.Pass{}, "", review.RemoteUnseen(h.remote)
	case err != nil:
		return review.Pass{}, "", cannot(err)
	case j.Verdict.Waits:
		labels := make([]string, len(j.Verdict.Why))
		for i, w := range j.Verdict.Why {
			labels[i] = w.Label
		}
		return review.Pass{}, j.Review.Base, "push waits: review waits in NEEDS YOU · why: " + strings.Join(labels, ", ") + " · head " + local[:min(7, len(local))]
	}
	head := j.Review.Head
	if j.Done {
		head = local
	}
	return review.Pass{URL: h.remote.URL, Ref: remoteRef, Head: head}, j.Review.Base, ""
}

// remoteGit asks a remote what it has: ReviewGit, else git run in the
// service's own records folder, with the owner's own config and
// credentials. git looks for no repository above that folder: one a match
// planted in a shared folder, such as the temp folder, would run its
// config as the service. The URL is the agent's: only https and ssh are
// asked, never a local repository, whose upload-pack reads its config, nor
// a remote helper. The owner's credential helpers stand: they are how a
// private remote answers.
func (s *Service) remoteGit() gitscan.Runner {
	if s.ReviewGit != nil {
		return s.ReviewGit
	}
	dir := s.recordsRoot()
	pre := []string{
		"--no-replace-objects", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
	}
	if s.remoteFileOK {
		pre = append(pre, "-c", "protocol.file.allow=always")
	}
	return func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", slices.Concat(pre, args)...) //nolint:gosec // ls-remote with its own argv
		cmd.Dir = dir
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") }),
			"GIT_NO_REPLACE_OBJECTS=1", "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		return gitscan.OutputMax(cmd, review.MaxDiff)
	}
}

// reviewRecords are the service's signed records of passes and pushes,
// opened at the first use that succeeds: an open that fails is tried
// again at the next use. What older review stores kept moves in at that
// open, once: what does not move is logged and never tried again.
func (s *Service) reviewRecords() (*review.Records, error) {
	s.reviewRecs.mu.Lock()
	defer s.reviewRecs.mu.Unlock()
	if s.reviewRecs.r != nil {
		return s.reviewRecs.r, nil
	}
	r, err := review.OpenRecords(s.recordsRoot())
	if err != nil {
		return nil, err
	}
	if err := r.Migrate(s.reviewsRoot()); err != nil {
		_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox: review: the records of the review stores did not move:", err)
	}
	s.reviewRecs.r = r
	return r, nil
}

// remoteEvery is how often the service asks one remote what it has: in
// between, the scan reads the answer it kept.
const remoteEvery = 30 * time.Second

// remoteHeads is what each remote had, by url, as the service last asked
// it: its own ls-remote, never the clone's refs, which the agent writes.
type remoteHeads struct {
	mu sync.Mutex
	by map[string]remoteAnswer
}

// remoteAnswer is a remote's last answer, and when it was last asked: an
// ask that fails keeps the answer before it.
type remoteAnswer struct {
	view     review.RemoteView
	answered bool
	asked    time.Time
	held     []string // each head of its default branch an answer showed, the newest last
}

// remoteHeldKept is how many heads of a default branch the service keeps
// of the answers it saw.
const remoteHeldKept = 100

// remoteView is what the remote called name at url has: the answer kept,
// while it is younger than remoteEvery, else a new ask. false: the remote
// never answered. The view is under the URL the records keep url's
// repository under; the answer is kept under url, as asked.
func (s *Service) remoteView(ctx context.Context, dir, name, url string) (review.RemoteView, bool) {
	every := s.remoteEvery
	if every == 0 {
		every = remoteEvery
	}
	key := s.canonURL(url)
	r := &s.remotes
	r.mu.Lock()
	a, ok := r.by[url]
	r.mu.Unlock()
	if !ok || s.now().Sub(a.asked) >= every {
		v, err := s.askRemote(ctx, proto.PushAsk{Dir: dir, Remote: name, URL: url})
		if err == nil {
			v.URL = key
			r.keep(url, v, "", s.now())
			if records, err := s.reviewRecords(); err == nil && url == key {
				_ = records.MarkAnswered(key) // without it, only a remote that stops answering goes unsaid
			}
			return v, true
		}
		r.mu.Lock()
		r.init()
		a = r.by[url]
		a.asked = s.now()
		r.by[url] = a
		r.mu.Unlock()
	}
	v := a.view
	v.Name = name
	return v, a.answered
}

func (r *remoteHeads) init() {
	if r.by == nil {
		r.by = map[string]remoteAnswer{}
	}
}

// keep keeps v as what the remote at url has, with each work branch of
// refs, a push's lines that go: those are there once the push goes.
func (r *remoteHeads) keep(url string, v review.RemoteView, refs string, at time.Time) {
	v.Heads = maps.Clone(v.Heads)
	for line := range strings.SplitSeq(refs, "\n") {
		f := strings.Fields(line)
		if len(f) != 4 {
			continue
		}
		if b, ok := strings.CutPrefix(f[2], "refs/heads/"); ok && b != v.DefaultBranch {
			if f[1] == zeroSHA {
				delete(v.Heads, b)
			} else {
				v.Heads[b] = f[1]
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init()
	held := r.by[url].held
	if sha := v.DefaultSHA(); sha != "" && !slices.Contains(held, sha) {
		held = append(held, sha)
		held = held[max(0, len(held)-remoteHeldKept):]
	}
	r.by[url] = remoteAnswer{view: v, answered: true, asked: at, held: held}
}

// held is each head of the default branch of the remote at url that an
// answer showed since the service started.
func (r *remoteHeads) held(url string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.by[url].held)
}

// recordsOpen is the service's records, once they open.
type recordsOpen struct {
	mu sync.Mutex
	r  *review.Records
}

// pushOwner is the session whose process pid is, as the kernel named it
// to the service: the pane PeerPane finds by pid's parents, else a
// session outside tmux whose process is among them, by its name. Each
// comes with the pid it was found by and that process's start, so a pid
// another process takes later owns nothing. Nothing the hook sends names
// the owner.
func (s *Service) pushOwner(pid int) review.Owner {
	if pid <= 0 {
		return review.Owner{}
	}
	s.mu.Lock()
	panes, sessions := slices.Clone(s.cur.Panes), slices.Clone(s.cur.Sessions)
	s.mu.Unlock()
	if pane := s.PeerPane(pid); pane != "" {
		i := slices.IndexFunc(panes, func(p sample.Pane) bool { return p.ID == pane })
		if i < 0 {
			return review.Owner{}
		}
		start, ok := s.startOf(panes[i].PID)
		if !ok {
			return review.Owner{}
		}
		return review.Owner{Pane: pane, PID: panes[i].PID, Start: start}
	}
	for cur, hops := pid, 0; cur > 1 && hops < 64; hops++ {
		for _, x := range sessions {
			if x.Pane == "" && x.Name != "" && x.PID == cur {
				if start, ok := s.startOf(cur); ok {
					return review.Owner{Session: x.Name, PID: cur, Start: start}
				}
			}
		}
		next, ok := parentOf(cur)
		if !ok {
			break
		}
		cur = next
	}
	return review.Owner{}
}

// startOf is when pid started: procStart, else the system's word.
func (s *Service) startOf(pid int) (uint64, bool) {
	if s.procStart != nil {
		return s.procStart(pid)
	}
	return startOf(pid)
}

// guarded are the branches of the remote called name whose pushes are
// judged as the default branch's, and v's DefaultBranch the one each is
// measured from. The remote's own word names it, else the service's
// record made before the agent ran; with neither, main and master are
// guarded. The clone's remote-tracking refs, which the agent can write,
// only ever add a branch: never take one away.
func (s *Service) guarded(ctx context.Context, run gitscan.Runner, dir string, records *review.Records, name string, v *review.RemoteView) []string {
	if v.DefaultBranch == "" && records != nil {
		v.DefaultBranch = records.Defaults()[v.URL].Branch
	}
	guard := []string{v.DefaultBranch}
	if v.DefaultBranch == "" {
		guard = []string{"main", "master"}
	}
	if _, views, err := refViews(ctx, run, dir, map[string]string{name: v.URL}); err == nil && views[name].DefaultBranch != "" {
		guard = append(guard, views[name].DefaultBranch)
	}
	return guard
}
