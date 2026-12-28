package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// fakeMatch is one match's checkout as a scripted git answers it.
type fakeMatch struct {
	head, branch, remote, mergeBase string // remote "": origin has no such branch
	gitDir                          string // a real folder: the scan stats its files
	commonDir                       string // "": gitDir. Worktrees of one repository share it
	work                            bool   // branch is a work branch: origin's default is main
}

// def is the branch origin's HEAD names: the match's own, where its push
// waits, unless the match works on a branch of its own.
func (m *fakeMatch) def() string {
	if m.work {
		return "main"
	}
	return m.branch
}

// scriptedGit answers the scan's git calls for checkouts by folder and counts
// each command by its name.
type scriptedGit struct {
	mu      sync.Mutex
	matches map[string]*fakeMatch
	calls   map[string]int
}

func newScriptedGit() *scriptedGit {
	return &scriptedGit{matches: map[string]*fakeMatch{}, calls: map[string]int{}}
}

func (g *scriptedGit) set(dir string, change func(*fakeMatch)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := g.matches[dir]
	change(m)
	// as git does: a moved head or remote head writes the HEAD log
	f, err := os.OpenFile(filepath.Join(m.gitDir, "logs", "HEAD"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString(m.head + " " + m.remote + "\n")
		_ = f.Close()
	}
}

// fakeGitDir is a git folder whose HEAD names branch.
// gone: no checkout of the scripted git is at dir.
func (g *scriptedGit) gone(dir string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.matches[dir]
	return !ok
}

// The tmux server the tests' panes are on.
const (
	testSocket = "/tmp/tmux-test/default"
	testServer = "100"
)

// testPanePID is the pid of the shell of the tests' pane id.
func testPanePID(pane string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(pane))
	return 1000 + int(h.Sum32()%50000)
}

// pushBy is the owner of a push whose hook ran under pane's shell, which
// started at 1: none for "".
func pushBy(pane string) review.Owner {
	if pane == "" {
		return review.Owner{}
	}
	return review.Owner{Pane: pane, PID: testPanePID(pane), Start: 1}
}

// recordPushTo keeps p in s's signed records, as s's push act does.
func recordPushTo(s *Service, p review.PushRecord) error {
	records, err := s.reviewRecords()
	if err != nil {
		return err
	}
	if p.Dir != "" {
		p.Dir = realPath(p.Dir) // the push act keeps a checkout by its real path
	}
	return records.RecordPush(p)
}

func recordPush(t *testing.T, s *Service, p review.PushRecord) {
	t.Helper()
	if err := recordPushTo(s, p); err != nil {
		t.Fatal(err)
	}
}

// kept is the pushes s keeps.
func mustRecords(tb testing.TB, s *Service) *review.Records {
	tb.Helper()
	records, err := s.reviewRecords()
	if err != nil {
		tb.Fatal(err)
	}
	return records
}

func kept(s *Service) ([]review.PushRecord, error) {
	records, err := s.reviewRecords()
	if err != nil {
		return nil, err
	}
	return records.Pushes()
}

// onTestServer puts each session's pane on the tests' tmux server, each
// process started at 1 and working in the first session's folder.
func onTestServer(s *Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.procStart = func(int) (uint64, bool) { return 1, true }
	// No test reads the machine's ssh config: an alias test sets its own.
	s.sshG = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("no ssh in tests") }
	if len(s.cur.Sessions) > 0 {
		cwd := s.cur.Sessions[0].Cwd
		s.procCwd = func(int) (string, bool) { return cwd, true }
	}
	s.cur.Panes = nil
	for _, x := range s.cur.Sessions {
		s.cur.Panes = append(s.cur.Panes, sample.Pane{ID: x.Pane, PID: testPanePID(x.Pane), Socket: testSocket, Server: testServer})
	}
}

func fakeGitDir(tb testing.TB, branch string) string {
	tb.Helper()
	dir := tb.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		tb.Fatal(err)
	}
	for name, text := range map[string]string{"HEAD": "ref: refs/heads/" + branch + "\n", "logs/HEAD": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return dir
}

func (g *scriptedGit) count(cmd string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls[cmd]
}

func (g *scriptedGit) run(_ context.Context, dir string, args ...string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.matches[dir]
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	g.calls[args[0]]++
	last := args[len(args)-1]
	switch args[0] {
	case "worktree": // one checkout, no other worktree
		return []byte("worktree " + dir + "\nHEAD " + m.head + "\nbranch refs/heads/" + m.branch + "\n"), nil
	case "rev-parse":
		switch last {
		case "--show-toplevel":
			return []byte(dir + "\n"), nil
		case "--git-common-dir":
			return []byte(m.gitDir + "\n" + cmp.Or(m.commonDir, m.gitDir) + "\n"), nil
		case "HEAD^{commit}", m.head + "^{commit}":
			return []byte(m.head + "\n"), nil
		case "refs/remotes/origin/" + m.branch + "^{commit}":
			if m.remote != "" {
				return []byte(m.remote + "\n"), nil
			}
		}
		return nil, errors.New("unknown revision")
	case "symbolic-ref":
		if last == "refs/remotes/origin/HEAD" {
			return []byte("origin/" + m.def() + "\n"), nil
		}
		return []byte(m.branch + "\n"), nil
	case "remote":
		if last == "-v" {
			return []byte("origin\tgit@example.com:acme/app.git (fetch)\norigin\tgit@example.com:acme/app.git (push)\n"), nil
		}
		return []byte("git@example.com:acme/app.git\n"), nil
	case "reflog":
		return nil, nil
	case "ls-remote": // what for-each-ref says of origin
		def := "0b1c2d3"
		if m.remote != "" && !m.work {
			def = m.remote
		}
		heads := "ref: refs/heads/" + m.def() + "\tHEAD\n" + def + "\tHEAD\n" + def + "\trefs/heads/" + m.def() + "\n"
		if m.remote != "" && m.work {
			heads += m.remote + "\trefs/heads/" + m.branch + "\n"
		}
		return []byte(heads), nil
	case "merge-base":
		if slices.Contains(args, "--is-ancestor") { // the base is an ancestor of all, and each commit of itself
			if a := args[len(args)-2]; a != m.mergeBase && a != last {
				return nil, errors.New("not an ancestor")
			}
		}
		return []byte(m.mergeBase + "\n"), nil
	case "rev-list":
		if slices.Contains(args, "--branches") { // the commits the match made
			return []byte(m.head + "\n" + m.remote + "\n"), nil
		}
		return []byte("0\n"), nil
	case "cat-file":
		return nil, nil
	case "for-each-ref":
		def := "0b1c2d3"
		if m.remote != "" && !m.work {
			def = m.remote
		}
		refs := m.head + " refs/heads/" + m.branch + " \n0b1c2d3 refs/remotes/origin/HEAD refs/remotes/origin/" + m.def() + "\n" + def + " refs/remotes/origin/" + m.def() + " \n"
		if m.remote != "" && m.work {
			refs += m.remote + " refs/remotes/origin/" + m.branch + " \n"
		}
		return []byte(refs), nil
	case "diff":
		return []byte(fakeDiff), nil
	case "log":
		return []byte("aaa1111\x00one\nbbb2222\x00two\nccc3333\x00three\n"), nil
	}
	return nil, fmt.Errorf("unexpected git %q", args)
}

// fakeDiff changes a CI workflow and three Go files: 212 lines added, 38
// removed. Each line's text says "diff-line-text".
var fakeDiff = fileDiff(".github/workflows/test.yml", 12, 2) +
	fileDiff("internal/x/a.go", 100, 20) +
	fileDiff("internal/x/b.go", 50, 10) +
	fileDiff("internal/x/c.go", 50, 6)

func fileDiff(path string, added, removed int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n", path, path, path, path, removed, added)
	for i := range removed {
		fmt.Fprintf(&b, "-old diff-line-text %d\n", i)
	}
	for i := range added {
		fmt.Fprintf(&b, "+new diff-line-text %d\n", i)
	}
	return b.String()
}

// reviewTest is a service whose sessions are n matches, each on branch
// feature in its own checkout, with a head origin does not have yet, whose
// push the gate held.
func reviewTest(tb testing.TB, n int) (*Service, *scriptedGit) {
	tb.Helper()
	s := New(config.Default(), nil, func([]string) gitscan.Report { return gitReport })
	s.StatePath = filepath.Join(tb.TempDir(), "state.json")
	g := newScriptedGit()
	s.ReviewGit, s.reviewGone = g.run, g.gone
	s.remoteEvery = time.Nanosecond // each checkout's scripted remote is its own
	var sessions []sample.Session
	for i := range n {
		dir := fmt.Sprintf("/work/m%d", i)
		g.matches[dir] = &fakeMatch{head: "3f9a2c1", branch: "feature", mergeBase: "0b1c2d3", gitDir: fakeGitDir(tb, "feature")}
		sessions = append(sessions, sample.Session{Name: fmt.Sprintf("m%d", i), Pane: fmt.Sprintf("%%%d", i), Cwd: dir})
		held := withDir(pushBy(fmt.Sprintf("%%%d", i)), dir, "feature") // a push of the head the gate held
		held.Head, held.Held, held.Over = "3f9a2c1", true, "0b1c2d3"
		if err := recordPushTo(s, held); err != nil {
			tb.Fatal(err)
		}
	}
	s.mu.Lock()
	s.cur.Sessions = sessions
	s.mu.Unlock()
	onTestServer(s)
	// as a match's launch does, before the agent runs: origin's default
	// branch is the matches' own, at 0b1c2d3
	if err := mustRecords(tb, s).RecordDefaults(map[string]review.RemoteDefault{"git@example.com:acme/app.git": {Branch: "feature", SHA: "0b1c2d3"}}); err != nil {
		tb.Fatal(err)
	}
	// a service that watched acme/app before: no branch starts quiet
	if err := mustRecords(tb, s).MarkStarted("acme/app"); err != nil {
		tb.Fatal(err)
	}
	return s, g
}

func TestScanMarksAWaitingReview(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	want := []review.Summary{{
		Session: "m0", Pane: "%0", Dir: "/work/m0", Repo: "acme/app", Branch: "feature", Head: "3f9a2c1",
		Base: "0b1c2d3", URL: "git@example.com:acme/app.git", Over: "0b1c2d3",
		Commits: 3, Files: 4, Added: 212, Removed: 38,
		Why:   []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}},
		State: "waits",
	}}
	if got := s.State().Reviews; !reflect.DeepEqual(got, want) {
		t.Fatalf("Reviews = %+v\nwant %+v", got, want)
	}
}

func TestScanDiffsOnlyOnNewHead(t *testing.T) {
	s, g := reviewTest(t, 1)
	s.scanReviews(t.Context())
	s.scanReviews(t.Context())
	if n := g.count("diff"); n != 1 {
		t.Fatalf("git diff ran %d times for one head, want 1", n)
	}
	if n := g.count("rev-parse"); n < 2 {
		t.Fatalf("rev-parse ran %d times in two scans", n)
	}
	g.set("/work/m0", func(m *fakeMatch) { m.head, m.remote = "4e5f6a7", "4e5f6a7" }) // a new head lands
	s.scanReviews(t.Context())
	if n := g.count("diff"); n != 2 {
		t.Fatalf("git diff ran %d times after a new head, want 2", n)
	}
}

func TestPushedWithoutReview(t *testing.T) {
	s, g := reviewTest(t, 1)
	s.scanReviews(t.Context())
	g.set("/work/m0", func(m *fakeMatch) { m.remote = m.head })
	s.scanReviews(t.Context())
	got := s.State().Reviews
	if len(got) != 1 || got[0].State != "pushed-unreviewed" || got[0].Head != "3f9a2c1" {
		t.Fatalf("Reviews = %+v, want one pushed-unreviewed at 3f9a2c1", got)
	}
}

func TestApprovedIsNotListed(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	if len(s.State().Reviews) != 1 {
		t.Fatalf("Reviews = %+v, want one that waits", s.State().Reviews)
	}
	st, err := review.Open(s.reviewsRoot(), "acme/app", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SealedBy(mustRecords(t, s)).Approve("3f9a2c1", "desk", review.Target{URL: "git@example.com:acme/app.git", Ref: "refs/heads/feature", Base: "0b1c2d3"}); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	if got := s.State().Reviews; len(got) != 0 {
		t.Fatalf("Reviews = %+v after the approval, want none", got)
	}
}

func TestNoDiffTextInState(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	reviews := s.State().Reviews
	if len(reviews) == 0 {
		t.Fatal("no review listed")
	}
	b, err := json.Marshal(reviews)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "diff-line-text") {
		t.Fatalf("the state holds diff text: %s", b)
	}
}

func BenchmarkScan50(b *testing.B) {
	s, _ := reviewTest(b, 50)
	ctx := context.Background()
	s.scanReviews(ctx)
	for b.Loop() {
		s.scanReviews(ctx)
	}
}

// The scan reads matches four at a time, not one after another.
func TestScanReadsMatchesTogether(t *testing.T) {
	s, g := reviewTest(t, 8)
	var mu sync.Mutex
	now, most := 0, 0
	s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		return g.run(ctx, dir, args...)
	}
	s.scanReviews(t.Context())
	if most < 2 || most > 4 {
		t.Fatalf("at most %d matches read at once, want 2 to 4", most)
	}
	if got := len(s.State().Reviews); got != 8 {
		t.Fatalf("%d reviews, want 8", got)
	}
}

// Hostile: a scan cut short by its context publishes nothing: what was
// listed stays listed.
func TestScanCancelledPublishesNothing(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	before := s.State().Reviews
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.reviewScan.seen = nil // read again
	s.scanReviews(ctx)
	if got := s.State().Reviews; !reflect.DeepEqual(got, before) {
		t.Fatalf("Reviews = %+v after a cancelled scan, want %+v", got, before)
	}
}

// reviewActWorld is a scan world whose match is ux-pass in %0, and a tmux
// that only records the pastes.
func reviewActWorld(t *testing.T) (*scanWorld, *muxtest.Fake) {
	t.Helper()
	w := newScanWorld(t, "main")
	fake := &muxtest.Fake{}
	w.s.Mux = fake
	w.s.Actions.Run = func([]string) error { return nil }
	w.s.Actions.Check = nil // the process of the fake session is not on this machine
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.s.Holds = hs
	home, _ := os.UserHomeDir()
	pairPocket(t, home) // the scan world's own HOME
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "ux-pass", Pane: "%0", Cwd: w.repo, PID: 9, Start: 3, SessionID: "s0"}}
	w.s.mu.Unlock()
	return w, fake
}

// reviewAct is the review pane's act on %0, from the owner's console.
func (w *scanWorld) reviewAct(prefix string, in proto.ReviewAct) proto.Result {
	w.t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.s.act(w.t.Context(), proto.Act{RecID: prefix + "%0", Text: string(raw), Console: true, FromPlaced: true})
}

func reviewComment(file string, line int, text string) *review.Comment {
	return &review.Comment{File: file, Line: line, Side: "new", Code: "return nil", Text: text}
}

func (w *scanWorld) emptyStore(branch string) bool {
	w.t.Helper()
	empty, err := w.store(branch).Empty()
	if err != nil {
		w.t.Fatal(err)
	}
	return empty && len(w.store(branch).History()) == 0
}

// Hostile: the owner read 3f9a2c1, and the agent committed 8b0e4d2 since.
// An ok, a comment or a discard for the old head is refused, and nothing
// is kept: an ok counts for the head the owner read, never a newer one.
func TestStaleHeadRefused(t *testing.T) {
	w, fake := reviewActWorld(t)
	old := w.commit("a.go")
	w.commit("b.go")
	want := "ux-pass has a newer commit · review it first"
	for _, c := range []struct {
		prefix string
		in     proto.ReviewAct
	}{
		{proto.ReviewOKPrefix, proto.ReviewAct{Head: old, Dir: w.repo}},
		{proto.ReviewCommentPrefix, proto.ReviewAct{Head: old, Dir: w.repo, Comment: reviewComment("a.go", 1, "why")}},
		{proto.ReviewDiscardPrefix, proto.ReviewAct{Head: old, Dir: w.repo, Typed: "yes"}},
		{proto.ReviewOKPrefix, proto.ReviewAct{Head: old[:7], Dir: w.repo}},
	} {
		if res := w.reviewAct(c.prefix, c.in); res.Err != want {
			t.Errorf("%s at %s: %+v, want %q", c.prefix, c.in.Head[:7], res, want)
		}
	}
	if !w.emptyStore("feat") || w.store("feat").Approved(old) {
		t.Fatal("a refused act kept something")
	}
	if len(fake.Loads()) != 0 {
		t.Fatalf("the agent was told: %+v", fake.Loads())
	}
}

// Hostile: a review act from anything but the owner's console, or from a
// match's own pane that says it is a console, is refused: an agent never
// approves its own push.
func TestReviewActsAreTheOwners(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	raw, _ := json.Marshal(proto.ReviewAct{Head: head, Dir: w.repo})
	for _, a := range []proto.Act{
		{RecID: proto.ReviewOKPrefix + "%0", Text: string(raw), FromPlaced: true},
		{RecID: proto.ReviewOKPrefix + "%0", Text: string(raw), FromPlaced: true, FromKnown: true, From: "%0", Console: true},
		{RecID: proto.ReviewCommentsPrefix + "%0", Text: string(raw), FromPlaced: true, FromKnown: true, From: "%0", Console: true},
	} {
		if res := w.s.act(t.Context(), a); res.Err != noReview {
			t.Errorf("%+v: %+v, want %q", a, res, noReview)
		}
	}
	if !w.emptyStore("feat") || len(fake.Loads()) != 0 {
		t.Fatal("a refused ok was kept or told")
	}
}

// Hostile: a process in the match's own pane says hello as a console and
// sends every review act over the socket. Each is refused, nothing is
// kept, and the agent is told nothing.
func TestAMatchCannotApproveItself(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	w.s.PeerPane = func(pid int) string { return map[int]string{300: "%0"}[pid] }
	w.s.TTYPane = func(pid int) (string, bool) { return map[int]string{301: "%0"}[pid], true }
	at := proto.ReviewAct{Head: head, Dir: w.repo, Comment: reviewComment("a.go", 1, "fine"), Typed: "yes"}
	raw, err := json.Marshal(at)
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{300, 301} {
		for _, prefix := range []string{proto.ReviewCommentPrefix, proto.ReviewOKPrefix, proto.ReviewSentPrefix, proto.ReviewDiscardPrefix, proto.ReviewCommentsPrefix} {
			a := proto.Act{RecID: prefix + "%0", Text: string(raw), Console: true, FromPlaced: true}
			if res := actOver(t, w.s, pid, proto.ClientConsole, a); res.Err != noReview {
				t.Errorf("pid %d, %s: %+v, want %q", pid, prefix, res, noReview)
			}
		}
	}
	if !w.emptyStore("feat") || w.store("feat").Approved(head) || len(fake.Loads()) != 0 {
		t.Fatal("a match's own act was kept or told")
	}
}

// read is the review-comments read at head, as the pane makes it when the
// diff is read.
func (w *scanWorld) read(head string) proto.ReviewComments {
	w.t.Helper()
	res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: w.repo})
	var body proto.ReviewComments
	if res.Err != "" || json.Unmarshal(res.Body, &body) != nil {
		w.t.Fatalf("read: %+v", res)
	}
	return body
}

// okAt is the pane's ok at head: for the push its read showed.
func (w *scanWorld) okAt(head string) proto.ReviewAct {
	w.t.Helper()
	body := w.read(head)
	if body.For == nil {
		w.t.Fatal("the read names no push")
	}
	return proto.ReviewAct{Head: head, Dir: w.repo, ReviewFor: *body.For}
}

// Hostile: the owner reads feat, and the agent checks out another branch
// at the same head before y. The ok is refused and kept nowhere; so is an
// ok whose remote or remote head is not the clone's now.
func TestAnOkLandsOnlyOnTheBranchTheOwnerSaw(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	ok := w.okAt(head)
	if ok.Branch != "feat" || ok.Remote != "origin" || ok.URL != w.remote || ok.Over != "" {
		t.Fatalf("the read showed %+v", ok.ReviewFor)
	}
	want := "ux-pass changed branch · review it again"
	w.git(w.repo, "checkout", "-q", "-b", "other")
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != want {
		t.Fatalf("ok after the switch: %+v, want %q", res, want)
	}
	c := ok
	c.Comment = reviewComment("a.go", 1, "why")
	if res := w.reviewAct(proto.ReviewCommentPrefix, c); res.Err != want {
		t.Fatalf("a comment after the switch: %+v, want %q", res, want)
	}
	w.git(w.repo, "checkout", "-q", "feat")
	elsewhere, over := ok, ok
	elsewhere.URL = "/elsewhere.git"
	over.Over = head
	for _, in := range []proto.ReviewAct{elsewhere, over} {
		if res := w.reviewAct(proto.ReviewOKPrefix, in); res.Err != want {
			t.Errorf("ok for %+v: %+v, want %q", in.ReviewFor, res, want)
		}
	}
	if !w.emptyStore("feat") || !w.emptyStore("other") || len(fake.Loads()) != 0 {
		t.Fatal("a refused ok was kept or told")
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != "" || !w.store("feat").Approved(head) {
		t.Fatalf("the ok on the branch the owner saw: %+v", res)
	}
}

// Two cards of the session at one head, on feat and twin: an ok that
// names twin lands on twin, though feat is the card the session shows.
func TestAnOkLandsOnTheBranchItNames(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	w.git(w.repo, "branch", "twin")
	w.s.mu.Lock()
	for _, b := range []string{"feat", "twin"} {
		w.s.cur.Reviews = append(w.s.cur.Reviews, review.Summary{Session: "ux-pass", Pane: "%0", Branch: b, Head: head, State: "ready", Dir: w.repo})
	}
	w.s.mu.Unlock()
	res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: w.repo, ReviewFor: proto.ReviewFor{Branch: "twin"}})
	var body proto.ReviewComments
	if res.Err != "" || json.Unmarshal(res.Body, &body) != nil || body.For == nil || body.For.Branch != "twin" {
		t.Fatalf("the read of twin: %+v, for %+v", res, body.For)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, proto.ReviewAct{Head: head, Dir: w.repo, ReviewFor: *body.For}); res.Err != "" {
		t.Fatalf("the ok of twin: %+v", res)
	}
	if !w.store("twin").Approved(head) || w.store("feat").Approved(head) {
		t.Fatal("the ok did not land on twin alone")
	}
}

// Hostile: the review read the folder of another session than the one in
// the pane now: refused.
func TestReviewActForAnotherFolderIsRefused(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	if res := w.reviewAct(proto.ReviewOKPrefix, proto.ReviewAct{Head: head, Dir: t.TempDir()}); res.Err == "" {
		t.Fatal("an ok for another folder went")
	}
	if !w.emptyStore("feat") {
		t.Fatal("it was kept")
	}
}

// y with no comment: the store approves the head for feat on origin, and
// the agent reads one line that says so.
func TestYWithNoCommentApproves(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(head))
	if res.Err != "" || res.Note != "" {
		t.Fatalf("%+v", res)
	}
	if !w.store("feat").Approved(head) {
		t.Fatal("the head is not approved")
	}
	loads := fake.Loads()
	if len(loads) != 1 || loads[0].Pane != "%0" || loads[0].Text != "review ok · push "+head[:7] {
		t.Fatalf("pastes %+v, want one review ok · push %s to %%0", loads, head[:7])
	}
}

// The ok the review gives is the one the hold looks for: after y, Judge
// settles that exact push, a force push over what origin has included.
func TestYSettlesTheHoldsPush(t *testing.T) {
	w, _ := reviewActWorld(t)
	a := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if err := w.pass("refs/heads/feat", a); err != nil {
		t.Fatal(err)
	}
	w.git(w.repo, "commit", "-q", "--amend", "-m", "amended")
	amended := w.git(w.repo, "rev-parse", "HEAD")
	judge := func() review.Judgment {
		t.Helper()
		j, err := review.Judge(t.Context(), gitread.Run, w.repo, review.JudgeInput{
			SHA: amended, Branch: "feat", Ref: "refs/heads/feat", RemoteSHA: a,
			Remote: review.RemoteView{Name: "origin", URL: w.remote, DefaultBranch: "main", Heads: map[string]string{
				"main": w.git(w.repo, "rev-parse", "main"), "feat": a,
			}},
			Repo: "r", Store: w.store("feat"), Stop: "every",
		})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	if j := judge(); j.Done || !j.Verdict.Waits {
		t.Fatalf("before y the force push goes: %+v", j)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(amended)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if j := judge(); !j.Done {
		t.Fatalf("after y the hold still holds it: %+v", j)
	}
}

// y with comments not sent: the ok waits until they are discarded, with
// yes typed, or sent.
func TestYWithCommentsAsks(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	at := w.okAt(head)
	for _, c := range []*review.Comment{reviewComment("a.go", 1, "name this"), reviewComment("a.go", 3, "why 1")} {
		in := at
		in.Comment = c
		if res := w.reviewAct(proto.ReviewCommentPrefix, in); res.Err != "" {
			t.Fatal(res.Err)
		}
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, at); res.Err != "2 comments are not sent · discard them first" {
		t.Fatalf("ok with comments: %+v", res)
	}
	no := at
	no.Typed = "y"
	if res := w.reviewAct(proto.ReviewDiscardPrefix, no); res.Err == "" || len(w.store("feat").Unsent(head)) != 2 {
		t.Fatalf("a discard without yes: %+v", res)
	}
	yes := at
	yes.Typed = "yes"
	if res := w.reviewAct(proto.ReviewDiscardPrefix, yes); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, at); res.Err != "" || !w.store("feat").Approved(head) || len(fake.Loads()) != 1 {
		t.Fatalf("ok after the discard: %+v", res)
	}
}

// Comments are kept unsent per head and read back; a send moves them to
// the history, and a new head reads them as sent at the old one.
func TestNewHeadShowsSentComments(t *testing.T) {
	w, _ := reviewActWorld(t)
	old := w.commit("a.go")
	at := proto.ReviewAct{Head: old, Dir: w.repo}
	for _, c := range []*review.Comment{reviewComment("a.go", 1, "name this"), reviewComment("b.go", 3, "why 1")} {
		in := at
		in.Comment = c
		if res := w.reviewAct(proto.ReviewCommentPrefix, in); res.Err != "" {
			t.Fatal(res.Err)
		}
	}
	read := func(head string) proto.ReviewComments {
		t.Helper()
		res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: w.repo})
		var body proto.ReviewComments
		if res.Err != "" || json.Unmarshal(res.Body, &body) != nil {
			t.Fatalf("read: %+v", res)
		}
		return body
	}
	if got := read(old); len(got.Unsent) != 2 || got.Unsent[0].Text != "name this" || got.Unsent[0].Head != old || len(got.Sent) != 0 {
		t.Fatalf("read at the head: %+v", got)
	}
	if res := w.reviewAct(proto.ReviewSentPrefix, at); res.Err != "" {
		t.Fatal(res.Err)
	}
	newer := w.commit("c.go")
	got := read(newer)
	if len(got.Unsent) != 0 || len(got.Sent) != 1 || got.Sent[0].Head != old || len(got.Sent[0].Comments) != 2 {
		t.Fatalf("read at a new head: %+v", got)
	}
}

// singleBranch makes the match's checkout a clone of main alone, as
// `git clone --single-branch` or a shallow clone makes it, on branch feat:
// a push of feat leaves no remote-tracking ref.
func (w *scanWorld) singleBranch() {
	w.t.Helper()
	clone := filepath.Join(filepath.Dir(w.repo), "single")
	w.git(filepath.Dir(w.repo), "clone", "-q", "--single-branch", "--branch", "main", w.remote, clone)
	w.git(clone, "checkout", "-q", "-b", "feat")
	w.repo = clone
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = clone
	w.s.mu.Unlock()
	if err := recordPushTo(w.s, withDir(pushBy("%0"), clone, "feat")); err != nil {
		w.t.Fatal(err) // the match works in the clone now
	}
}

// holdPush pushes branch to origin as the hold lets it go: Judge with
// what the remote has, a real push when the head goes, and the pass the
// hold keeps. It reports whether the push waits.
func (w *scanWorld) holdPush(branch string) bool {
	w.t.Helper()
	head := w.git(w.repo, "rev-parse", "HEAD")
	heads := map[string]string{}
	for line := range strings.SplitSeq(w.git(w.repo, "ls-remote", "origin", "refs/heads/*"), "\n") {
		if sha, ref, ok := strings.Cut(line, "\t"); ok {
			heads[strings.TrimPrefix(ref, "refs/heads/")] = sha
		}
	}
	ref := "refs/heads/" + branch
	j, err := review.Judge(w.t.Context(), gitread.Run, w.repo, review.JudgeInput{
		SHA: head, Branch: branch, Ref: ref, RemoteSHA: heads[branch],
		Remote: review.RemoteView{Name: "origin", URL: w.remote, DefaultBranch: "main", Heads: heads},
		Repo:   "r", Store: w.store(branch), Stop: "every",
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if !j.Done && j.Verdict.Waits {
		return true
	}
	w.git(w.repo, "push", "-q", "--force", "--no-verify", "origin", branch)
	if err := w.pass(ref, head); err != nil {
		w.t.Fatal(err)
	}
	return false
}

// A clone with no remote-tracking ref of feat: the ok is given over the
// head the hold last let go, so an amend and a force push after y go.
func TestAnOkWorksWithNoTrackingRef(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.singleBranch()
	a := w.commit("a.go")
	if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(a)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if w.holdPush("feat") {
		t.Fatal("the first push waits after y")
	}
	if refs := w.git(w.repo, "for-each-ref", "refs/remotes/origin/feat"); refs != "" {
		t.Fatalf("the clone tracks feat: %s", refs)
	}
	w.git(w.repo, "commit", "-q", "--amend", "-m", "amended")
	amended := w.git(w.repo, "rev-parse", "HEAD")
	ok := w.okAt(amended)
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != "" {
		t.Fatal(res.Err)
	}
	if w.holdPush("feat") {
		t.Fatalf("the amend waits after y, given over %q", ok.Over)
	}
	if got := w.git(w.remote, "rev-parse", "refs/heads/feat"); got != amended {
		t.Fatalf("origin has %s, want %s", got[:7], amended[:7])
	}
}

// A clone with no remote-tracking ref and no pass of feat, whose feat
// went upstream past the hold: no ok, the owner fetches first.
func TestAnOkWithNothingToGoOverSaysFetchFirst(t *testing.T) {
	w, fake := reviewActWorld(t)
	w.singleBranch()
	a := w.commit("a.go")
	w.git(w.repo, "push", "-q", "-u", "--no-verify", "origin", "feat")
	ok := w.okAt(a)
	if !ok.Fetch {
		t.Fatalf("the read showed %+v, want fetch", ok.ReviewFor)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != "fetch first, then review" {
		t.Fatalf("%+v", res)
	}
	if w.store("feat").Approved(a) || len(fake.Loads()) != 0 {
		t.Fatal("an ok over nothing known was kept or told")
	}
}

// Someone else pushed R2 on top of the agent's last push P; the agent
// fetches, amends P and force-pushes over R2 after y, given over R2. The
// ok settles that push: P, the last pass, is under what it replaces.
func TestAnOkHoldsWhenOthersPushedOnTop(t *testing.T) {
	w, _ := reviewActWorld(t)
	p := w.commit("a.go")
	if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(p)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if w.holdPush("feat") {
		t.Fatal("the first push waits after y")
	}
	other := filepath.Join(filepath.Dir(w.repo), "teammate")
	w.git(filepath.Dir(w.repo), "clone", "-q", "--branch", "feat", w.remote, other)
	if err := os.WriteFile(filepath.Join(other, "b.go"), []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(other, "add", "-A")
	w.git(other, "commit", "-q", "-m", "on top")
	w.git(other, "push", "-q", "origin", "feat")
	r2 := w.git(other, "rev-parse", "HEAD")
	w.git(w.repo, "fetch", "-q", "origin")
	w.git(w.repo, "commit", "-q", "--amend", "-m", "amended")
	amended := w.git(w.repo, "rev-parse", "HEAD")
	ok := w.okAt(amended)
	if ok.Over != r2 {
		t.Fatalf("the ok goes over %q, want %s", ok.Over, r2[:7])
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != "" {
		t.Fatal(res.Err)
	}
	if w.holdPush("feat") {
		t.Fatal("the force push over what the owner saw waits after y")
	}
	if got := w.git(w.remote, "rev-parse", "refs/heads/feat"); got != amended {
		t.Fatalf("origin has %s, want %s", got[:7], amended[:7])
	}
}

// Comments not sent at an older head are read at the new one; one moved
// to its line at the new head leaves the old head, and the rest still
// keep the ok back until they are discarded.
func TestUnsentCommentsFollowTheChange(t *testing.T) {
	w, _ := reviewActWorld(t)
	old := w.commit("a.go")
	for _, c := range []*review.Comment{reviewComment("a.go", 1, "name this"), reviewComment("b.go", 3, "why 1")} {
		if res := w.reviewAct(proto.ReviewCommentPrefix, proto.ReviewAct{Head: old, Dir: w.repo, Comment: c}); res.Err != "" {
			t.Fatal(res.Err)
		}
	}
	head := w.commit("c.go")
	got := w.read(head)
	if len(got.Unsent) != 0 || len(got.Older) != 2 || got.Older[0].Head != old || got.Older[0].Text != "name this" {
		t.Fatalf("read at the new head: %+v", got)
	}
	moved := got.Older[0]
	moved.Line = 2
	at := w.okAt(head)
	in := at
	in.Comment, in.Was = &moved, &got.Older[0]
	if res := w.reviewAct(proto.ReviewCommentPrefix, in); res.Err != "" {
		t.Fatal(res.Err)
	}
	got = w.read(head)
	if len(got.Unsent) != 1 || got.Unsent[0].Line != 2 || got.Unsent[0].Head != head || len(got.Older) != 1 || got.Older[0].File != "b.go" {
		t.Fatalf("after the move: %+v", got)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, at); res.Err != "2 comments are not sent · discard them first" {
		t.Fatalf("ok with an older comment: %+v", res)
	}
	yes := at
	yes.Typed = "yes"
	if res := w.reviewAct(proto.ReviewDiscardPrefix, yes); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got = w.read(head); len(got.Unsent) != 0 || len(got.Older) != 0 {
		t.Fatalf("after the discard: %+v", got)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, at); res.Err != "" {
		t.Fatalf("ok after the discard: %+v", res)
	}
}

func TestConfigPathIsAbsolute(t *testing.T) {
	s := &Service{ConfigPath: "strict.toml"}
	got := s.configPath()
	if !filepath.IsAbs(got) {
		t.Fatalf("configPath() = %q: a hook in another folder cannot find it", got)
	}
}

// The log says once when a card appears, and once when it clears: a scan
// that finds the same card again says nothing.
func TestScanLogsACardOnChangeOnly(t *testing.T) {
	s, _ := reviewTest(t, 1)
	log := &syncBuffer{}
	s.reviewLog = log
	s.scanReviews(t.Context())
	s.reviewScan.seen = nil // read again: the same card
	s.scanReviews(t.Context())
	want := "matchblox: review: m0 (%0) feature 3f9a2c1 waits: ci\n"
	if got := log.String(); got != want {
		t.Fatalf("log after two scans of one card:\n%q\nwant\n%q", got, want)
	}
	st, err := review.Open(s.reviewsRoot(), "acme/app", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SealedBy(mustRecords(t, s)).Approve("3f9a2c1", "desk", review.Target{URL: "git@example.com:acme/app.git", Ref: "refs/heads/feature", Base: "0b1c2d3"}); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	want += "matchblox: review: m0 (%0) feature 3f9a2c1 clears\n"
	if got := log.String(); got != want {
		t.Fatalf("log after the card cleared:\n%q\nwant\n%q", got, want)
	}
}

// Two sessions share a name in different folders, and only one has a push
// that landed unreviewed: the card goes to its pane, and the other gets
// none.
func TestReviewFollowsThePaneNotTheName(t *testing.T) {
	s, g := reviewTest(t, 1)
	g.matches["/work/m0"].remote = "3f9a2c1"
	g.matches["/work/api"] = g.matches["/work/m0"]
	delete(g.matches, "/work/m0")
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{
		{Name: "api-fix", Pane: "%2", PID: 2, Cwd: "/elsewhere/notes"}, // no checkout
		{Name: "api-fix", Pane: "%1", PID: 1, Cwd: "/work/api"},
	}
	s.mu.Unlock()
	onTestServer(s)
	pushFrom(t, s, "%1", "/work/api")
	s.scanReviews(t.Context())
	got := s.State().Reviews
	if len(got) != 1 || got[0].Pane != "%1" || got[0].State != "pushed-unreviewed" {
		t.Fatalf("Reviews = %+v, want one pushed unreviewed in %%1", got)
	}
	cards := proto.PhoneReviews(s.State().Doc)
	if len(cards) != 1 || cards[0].Pane != "%1" || cards[0].ID != sample.PhoneID(s.State().Sessions[1]) {
		t.Fatalf("phone cards = %+v, want one on %%1", cards)
	}
}

// withDir is a push of owner from dir, of branch, now.
func withDir(owner review.Owner, dir, branch string) review.PushRecord {
	return review.PushRecord{Owner: owner, Dir: dir, Branch: branch, At: time.Now()}
}

// pushFrom records that pane pushed branch feature from dir.
func pushFrom(t *testing.T, s *Service, pane, dir string) {
	t.Helper()
	if err := recordPushTo(s, withDir(pushBy(pane), dir, "feature")); err != nil {
		t.Fatal(err)
	}
}

// worktrees is two sessions started in /work/main, each pushing from a
// worktree of its own: api-fix in %1 from /work/a, ui-fix in %2 from
// /work/b. The main checkout has commits of its own. Each change landed
// on origin's feature, the default branch, unreviewed.
func worktrees(t *testing.T) (*Service, *scriptedGit) {
	t.Helper()
	s, g := reviewTest(t, 0)
	for dir, head := range map[string]string{"/work/main": "5a5a5a5", "/work/a": "3f9a2c1", "/work/b": "4e5f6a7"} {
		g.matches[dir] = &fakeMatch{head: head, branch: "feature", remote: head, mergeBase: "0b1c2d3", gitDir: fakeGitDir(t, "feature")}
	}
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{
		{Name: "api-fix", Pane: "%1", PID: 1, Cwd: "/work/main"},
		{Name: "ui-fix", Pane: "%2", PID: 2, Cwd: "/work/main"},
	}
	s.mu.Unlock()
	onTestServer(s)
	return s, g
}

// headsBy is each review's head by its session, "" for one no session owns.
func headsBy(sums []review.Summary) map[string]string {
	out := map[string]string{}
	for _, r := range sums {
		out[r.Session+r.Pane] = r.Head
	}
	return out
}

// Two sessions in one folder push from two worktrees: each gets its own
// card, and the main checkout's change goes to a session started there,
// the first by pane: never to "no session" while one lives there.
func TestAReviewFollowsThePush(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/a")
	pushFrom(t, s, "%2", "/work/b")
	s.scanReviews(t.Context())
	var got []string
	for _, r := range s.State().Reviews {
		got = append(got, r.Pane+" "+r.Dir+" "+r.Head)
	}
	slices.Sort(got)
	want := []string{"%1 /work/a 3f9a2c1", "%1 /work/main 5a5a5a5", "%2 /work/b 4e5f6a7"}
	if !slices.Equal(got, want) {
		t.Fatalf("reviews %q, want %q", got, want)
	}
	if card, _ := review.CardOf(s.State().Reviews, "%1", "api-fix"); card.Dir != "/work/a" {
		t.Fatalf("api-fix opens %+v, want the card it pushed, of /work/a", card)
	}
	cards := map[string]string{}
	for _, c := range proto.PhoneReviews(s.State().Doc) {
		if c.Head != "5a5a5a5" {
			cards[c.Pane] = c.Head
		}
	}
	if !reflect.DeepEqual(cards, map[string]string{"%1": "3f9a2c1", "%2": "4e5f6a7"}) {
		t.Fatalf("phone cards by pane %v", cards)
	}
}

// A shared folder with local commits and no push recorded (a hook that
// could not write its record, a push with --no-verify, an agent started
// outside matchblox): its review goes to a live session started in that
// checkout, the first by pane, and so reaches the phone.
func TestAnUnpushedFolderGoesToASessionInIt(t *testing.T) {
	s, _ := worktrees(t)
	s.scanReviews(t.Context())
	got := s.State().Reviews
	if len(got) != 1 || got[0].Pane != "%1" || got[0].Head != "5a5a5a5" || got[0].Dir != "/work/main" {
		t.Fatalf("reviews %+v, want main's on api-fix in %%1", got)
	}
	if cards := proto.PhoneReviews(s.State().Doc); len(cards) != 1 || cards[0].Pane != "%1" {
		t.Fatalf("phone cards %+v, want main's on %%1", cards)
	}
}

// Of the sessions in a checkout, the one whose pane pushed there last
// gets its review, though that push was of another branch.
func TestAnUnownedCardGoesToTheSessionThatPushedThere(t *testing.T) {
	s, _ := worktrees(t)
	if err := recordPushTo(s, withDir(pushBy("%2"), "/work/main", "other")); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	if got := headsBy(s.State().Reviews); got["ui-fix%2"] != "5a5a5a5" || len(got) != 1 {
		t.Fatalf("reviews by owner %v, want main's on ui-fix in %%2", got)
	}
}

// An agent started in a subfolder of a checkout whose pusher has gone:
// the review goes to it, and opens at the top, where the push was.
func TestACardWhosePusherIsGoneGoesToASessionBelow(t *testing.T) {
	s, g := worktrees(t)
	g.matches["/work/a/web"] = g.matches["/work/a"]
	s.mu.Lock()
	s.cur.Sessions = append(s.cur.Sessions, sample.Session{Name: "web", Pane: "%3", PID: 3, Cwd: "/work/a/web"})
	s.mu.Unlock()
	onTestServer(s)
	pushFrom(t, s, "%9", "/work/a")
	s.scanReviews(t.Context())
	card, ok := review.CardOf(s.State().Reviews, "%3", "web")
	if !ok || card.Head != "3f9a2c1" || card.Dir != "/work/a" {
		t.Fatalf("web's card %+v of %+v, want /work/a's", card, s.State().Reviews)
	}
	x, _ := s.sessionAt("%3")
	if dir := s.checkoutOf(x); dir != "/work/a" {
		t.Fatalf("web's review opens %s, want /work/a", dir)
	}
}

// The pane that pushed has died, or was no pane (a plain shell), and no
// session started in its checkout: the review is no session's.
func TestADeadOrNoPaneLeavesTheReviewUnowned(t *testing.T) {
	s, _ := worktrees(t)
	for _, p := range []struct{ pane, dir, head string }{{"%9", "/work/a", "3f9a2c1"}, {"", "/work/b", "4e5f6a7"}} {
		push := withDir(pushBy(p.pane), p.dir, "feature")
		push.Head = p.head
		recordPush(t, s, push)
	}
	s.scanReviews(t.Context())
	got := s.State().Reviews
	for _, r := range got {
		if r.Dir != "/work/main" && (r.Session != "" || r.Pane != "") {
			t.Fatalf("review %+v is owned, want none", r)
		}
	}
	if len(got) != 3 || headsBy(got)["api-fix%1"] != "5a5a5a5" {
		t.Fatalf("reviews %+v, want a's and b's by no session, main's on %%1", got)
	}
}

// A recorded checkout that was deleted is dropped from the record.
func TestADeletedCheckoutIsForgotten(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/gone")
	pushFrom(t, s, "%2", "/work/b")
	s.scanReviews(t.Context())
	ps, err := kept(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Dir != "/work/b" {
		t.Fatalf("pushes %+v, want b's alone", ps)
	}
}

// The review a session opens is of its card, in the checkout it pushed
// from, not of the folder it started in.
func TestTheReviewOpensWhereThePushWas(t *testing.T) {
	w, _ := reviewActWorld(t)
	wt := filepath.Join(filepath.Dir(w.repo), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "wt-work", wt)
	if err := os.WriteFile(filepath.Join(wt, "wt.md"), []byte("wt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(wt, "add", "-A")
	w.git(wt, "commit", "-q", "-m", "wt")
	w.git(wt, "push", "-q", "--no-verify", "origin", "wt-work")
	recordPush(t, w.s, withDir(pushBy("%0"), wt, "wt-work"))
	onTestServer(w.s)
	w.s.scanReviews(t.Context())
	res := w.reviewAct(proto.ReviewPrefix, proto.ReviewAct{})
	var read proto.ReviewRead
	if res.Err != "" || json.Unmarshal([]byte(res.Body), &read) != nil || read.Dir != realPath(wt) {
		t.Fatalf("the review read %q (%s), want %s", read.Dir, res.Err, realPath(wt))
	}
}

// The stoker's agents run on a tmux server of their own, whose pane ids
// the builder's server has too: a push from the stoker's %3 is the
// session in %3@stoker, never the builder's %3.
func TestAStokerPushOwnsItsStokerPane(t *testing.T) {
	s, _ := worktrees(t)
	const stokerSocket = "/tmp/tmux-test/stoker"
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{
		{Name: "driven", Pane: "%3@stoker", PID: 3, Cwd: "/work/a"},
		{Name: "owner-shell", Pane: "%3", PID: 4, Cwd: "/work/main"},
	}
	s.cur.Panes = []sample.Pane{
		{ID: "%3@stoker", PID: testPanePID("%3@stoker"), Socket: stokerSocket, Server: "300"},
		{ID: "%3", PID: testPanePID("%3"), Socket: testSocket, Server: testServer},
	}
	s.mu.Unlock()
	if err := recordPushTo(s, withDir(pushBy("%3@stoker"), "/work/a", "feature")); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	if got := headsBy(s.State().Reviews); got["driven%3@stoker"] != "3f9a2c1" || got["owner-shell%3"] == "3f9a2c1" {
		t.Fatalf("reviews by owner %v, want /work/a's on driven in %%3@stoker", got)
	}
}

// A worktree inside the repository that was removed: the git folder above
// it is no checkout of it. Its record goes, and no card is left.
func TestADeletedInRepoWorktreeIsForgotten(t *testing.T) {
	s, _ := worktrees(t)
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.reviewGone = nil // the folder on disk decides
	pushFrom(t, s, "%1", filepath.Join(repo, ".worktrees", "fix-1"))
	for range 2 {
		s.scanReviews(t.Context())
	}
	if ps, err := kept(s); err != nil || len(ps) != 0 {
		t.Fatalf("pushes %+v, %v: want none", ps, err)
	}
	for _, r := range s.State().Reviews {
		if r.Dir != "/work/main" || r.State == "cannot-read" {
			t.Fatalf("review %+v of a removed worktree", r)
		}
	}
}

// One pane pushed from /work/a, then from /work/b: it owns both reviews,
// and opens the one it pushed last first.
func TestOnePaneTwoCheckoutsTwoCards(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/a")
	pushFrom(t, s, "%1", "/work/b")
	s.scanReviews(t.Context())
	var mine []string
	for _, r := range s.State().Reviews {
		if r.Pane == "%1" {
			mine = append(mine, r.Head)
		}
	}
	slices.Sort(mine)
	if !slices.Equal(mine, []string{"3f9a2c1", "4e5f6a7", "5a5a5a5"}) {
		t.Fatalf("%%1 owns heads %v of %+v, want a's, b's and main's", mine, s.State().Reviews)
	}
}

// The desk opens the card's folder and acts there, as the service does:
// for an agent started in the repository that pushed from a worktree, and
// for one started in a subfolder, whose push is from the top. y works.
func TestTheDeskActsInTheFolderOfTheCard(t *testing.T) {
	for _, c := range []struct {
		name  string
		where func(w *scanWorld, head string) (cwd, pushed, branch string)
	}{
		{"a worktree", func(w *scanWorld, _ string) (string, string, string) {
			wt := filepath.Join(filepath.Dir(w.repo), "wt")
			w.git(w.repo, "worktree", "add", "-q", "-b", "wt-work", wt)
			w.git(wt, "push", "-q", "--no-verify", "origin", "wt-work") // a branch ready for review
			return w.repo, wt, "wt-work"
		}},
		{"a subfolder", func(w *scanWorld, _ string) (string, string, string) {
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat") // a branch ready for review
			return filepath.Join(w.repo, ".github"), w.repo, "feat"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := reviewActWorld(t)
			head := w.commit(".github/workflows/x.yml")
			cwd, pushed, branch := c.where(w, head)
			w.s.mu.Lock()
			w.s.cur.Sessions[0].Cwd = cwd
			w.s.mu.Unlock()
			if err := recordPushTo(w.s, withDir(pushBy("%0"), pushed, branch)); err != nil {
				t.Fatal(err)
			}
			w.s.scanReviews(t.Context())
			card, ok := review.CardOf(w.s.State().Reviews, "%0", "ux-pass")
			if !ok || card.Dir != realPath(pushed) {
				t.Fatalf("card %+v of %+v, want one of %s", card, w.s.State().Reviews, realPath(pushed))
			}
			res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: card.Dir})
			var body proto.ReviewComments
			if res.Err != "" || json.Unmarshal(res.Body, &body) != nil || body.For == nil {
				t.Fatalf("the desk's read in %s: %+v", card.Dir, res)
			}
			if res := w.reviewAct(proto.ReviewOKPrefix, proto.ReviewAct{Head: head, Dir: card.Dir, ReviewFor: *body.For}); res.Err != "" {
				t.Fatalf("y in %s: %+v", card.Dir, res)
			}
			if !w.store(branch).Approved(head) {
				t.Fatal("the head is not approved")
			}
		})
	}
}

// Two sessions share a checkout and push one branch in turn: the card of
// the head %1 pushed is %1's, though %2 pushed that branch since.
func TestASharedCheckoutsCardIsThePanesThatPushedItsHead(t *testing.T) {
	s, _ := worktrees(t)
	for _, p := range []struct{ pane, head string }{{"%1", "5a5a5a5"}, {"%2", "9b9b9b9"}} {
		push := withDir(pushBy(p.pane), "/work/main", "feature")
		push.Head = p.head
		if err := recordPushTo(s, push); err != nil {
			t.Fatal(err)
		}
	}
	s.scanReviews(t.Context())
	if got := headsBy(s.State().Reviews); got["api-fix%1"] != "5a5a5a5" || len(got) != 1 {
		t.Fatalf("reviews by owner %v, want 5a5a5a5 on api-fix in %%1", got)
	}
}

// Two worktrees of one repository both see the head one of them pushed
// without review: its card shows once, on the session that pushed it,
// never as a copy on the other worktree's session.
func TestAPushedBranchShowsOnceAcrossWorktrees(t *testing.T) {
	s, g := worktrees(t)
	common := t.TempDir()
	for _, dir := range []string{"/work/a", "/work/b"} {
		g.matches[dir].commonDir = common
	}
	for _, p := range []struct{ pane, dir, head string }{{"%1", "/work/a", "3f9a2c1"}, {"%2", "/work/b", "4e5f6a7"}} {
		push := withDir(pushBy(p.pane), p.dir, "feature")
		push.Head = p.head
		if err := recordPushTo(s, push); err != nil {
			t.Fatal(err)
		}
	}
	s.scanReviews(t.Context())
	for _, dir := range []string{"/work/a", "/work/b"} { // a pushes with --no-verify: origin/feature is a ref of both
		g.set(dir, func(m *fakeMatch) { m.remote = "3f9a2c1" })
	}
	s.scanReviews(t.Context())
	var copies []string
	for _, r := range s.State().Reviews {
		if r.Head == "3f9a2c1" {
			copies = append(copies, r.Pane+" "+r.Dir+" "+r.State)
		}
	}
	if !slices.Equal(copies, []string{"%1 /work/a pushed-unreviewed"}) {
		t.Fatalf("3f9a2c1 pushed without review shows as %q in %+v, want once, on %%1 in /work/a", copies, s.State().Reviews)
	}
}

// A push is forgotten after 14 days, also a live pane's; a newer one is
// kept.
func TestAPushAgesOut(t *testing.T) {
	s, _ := worktrees(t)
	for _, p := range []struct {
		pane, dir, branch string
		age               time.Duration
	}{{"%9", "/work/a", "feature", 15 * 24 * time.Hour}, {"%9", "/work/a", "other", 24 * time.Hour}, {"%1", "/work/b", "feature", 15 * 24 * time.Hour}} {
		push := withDir(pushBy(p.pane), p.dir, p.branch)
		push.At = time.Now().Add(-p.age)
		if err := recordPushTo(s, push); err != nil {
			t.Fatal(err)
		}
	}
	s.scanReviews(t.Context())
	ps, err := kept(s)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, p := range ps {
		kept = append(kept, p.Dir+" "+p.Branch)
	}
	if !slices.Equal(kept, []string{"/work/a other"}) {
		t.Fatalf("pushes kept %q, want a's newer one alone", kept)
	}
}

// Hostile: the agent writes push records by hand, unsigned or signed with
// a key of its own, naming its pane for another session's checkout. They
// own nothing: the card stays with the session started there.
func TestAForgedPushRecordMovesNoCard(t *testing.T) {
	s, _ := worktrees(t)
	records, err := s.reviewRecords()
	if err != nil {
		t.Fatal(err)
	}
	other, err := review.OpenRecords(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := other.RecordPush(withDir(pushBy("%2"), "/work/main", "feature")); err != nil {
		t.Fatal(err)
	}
	theirs, err := os.ReadFile(filepath.Join(other.Dir(), "pushes.json"))
	if err != nil {
		t.Fatal(err)
	}
	unsigned := fmt.Sprintf(`{"owner":{"pane":"%%2","pid":%d,"start":1},"dir":"/work/main","branch":"feature","head":"5a5a5a5","at":%q}`,
		testPanePID("%2"), time.Now().UTC().Format(time.RFC3339))
	forged := "[" + unsigned + "," + strings.Trim(strings.TrimSpace(string(theirs)), "[]") + "]"
	if err := os.WriteFile(filepath.Join(records.Dir(), "pushes.json"), []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	if got := headsBy(s.State().Reviews); got["api-fix%1"] != "5a5a5a5" || got["ui-fix%2"] != "" {
		t.Fatalf("reviews by owner %v, want main's on api-fix in %%1, none on %%2", got)
	}
}

// A session started in a checkout keeps its card there though its newest
// push is from another checkout: a live session in a checkout never
// leaves a "no session" row.
func TestALiveSessionInACheckoutIsNeverNoSession(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/a")
	pushFrom(t, s, "%2", "/work/b")
	s.scanReviews(t.Context())
	for _, r := range s.State().Reviews {
		if r.Session == "" {
			t.Fatalf("review %+v is no session's, with two live sessions started in /work/main", r)
		}
	}
	if got := headsBy(s.State().Reviews); got["api-fix%1"] == "" && got["ui-fix%2"] == "" {
		t.Fatalf("reviews %v", got)
	}
}

// A session started in a subfolder of a checkout, with no push recorded,
// owns that checkout's card.
func TestASessionStartedInASubfolderOwnsTheCheckout(t *testing.T) {
	s, g := reviewTest(t, 0)
	g.matches["/work/a"] = &fakeMatch{head: "3f9a2c1", branch: "feature", remote: "3f9a2c1", mergeBase: "0b1c2d3", gitDir: fakeGitDir(t, "feature")}
	g.matches["/work/a/web"] = g.matches["/work/a"]
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{{Name: "web", Pane: "%3", PID: 3, Cwd: "/work/a/web"}}
	s.mu.Unlock()
	onTestServer(s)
	s.scanReviews(t.Context())
	if card, ok := review.CardOf(s.State().Reviews, "%3", "web"); !ok || card.Head != "3f9a2c1" {
		t.Fatalf("web's card %+v of %+v", card, s.State().Reviews)
	}
}

// The machine restarted: a new tmux server has a pane of the same id, and
// its shell took the pid the old one had. A push from the old pane is
// none of the new one's: the shell started at another time.
func TestAReusedPidOwnsNothing(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/a")
	s.procStart = func(pid int) (uint64, bool) { return 2, true } // every process started after the push's
	s.scanReviews(t.Context())
	for _, r := range s.State().Reviews {
		if r.Pane == "%1" && r.Head == "3f9a2c1" {
			t.Fatalf("review %+v follows a pid another process took", r)
		}
	}
}

// After a tmux restart the pane id comes back with another shell: the
// push of the old pane owns nothing.
func TestATmuxRestartOwnsNothing(t *testing.T) {
	s, _ := worktrees(t)
	pushFrom(t, s, "%1", "/work/a")
	s.mu.Lock()
	for i := range s.cur.Panes {
		s.cur.Panes[i].PID += 7
	}
	s.mu.Unlock()
	s.scanReviews(t.Context())
	for _, r := range s.State().Reviews {
		if r.Pane == "%1" && r.Head == "3f9a2c1" {
			t.Fatalf("review %+v follows a pane id of another tmux server", r)
		}
	}
}

// An agent that runs outside tmux has no pane: its push is its session's,
// by name, and the card stays on it.
func TestASessionOutsideTmuxKeepsItsCardByName(t *testing.T) {
	s, _ := worktrees(t)
	s.mu.Lock()
	s.cur.Sessions = append(s.cur.Sessions, sample.Session{Name: "bare", PID: 500, Cwd: "/work/elsewhere"})
	s.mu.Unlock()
	recordPush(t, s, withDir(review.Owner{Session: "bare", PID: 500, Start: 1}, "/work/a", "feature"))
	s.scanReviews(t.Context())
	card, ok := review.CardOf(s.State().Reviews, "", "bare")
	if !ok || card.Head != "3f9a2c1" || card.Session != "bare" || card.Pane != "" {
		t.Fatalf("bare's card %+v of %+v", card, s.State().Reviews)
	}
}

// Two worktrees see one head pushed without review. The worktree that
// pushed it has no live session any more: the card goes to the worktree
// whose session lives, never to a "no session" row.
func TestADuplicateCardGoesToTheOwnedWorktree(t *testing.T) {
	s, g := worktrees(t)
	common := t.TempDir()
	for _, dir := range []string{"/work/a", "/work/b"} {
		g.matches[dir].commonDir = common
	}
	p := withDir(pushBy("%9"), "/work/a", "feature")
	p.Head = "3f9a2c1"
	recordPush(t, s, p)
	pushFrom(t, s, "%2", "/work/b")
	s.scanReviews(t.Context()) // the repository's first read: what origin has starts quiet
	for _, dir := range []string{"/work/a", "/work/b"} {
		g.set(dir, func(m *fakeMatch) { m.remote = "3f9a2c1" })
	}
	s.scanReviews(t.Context())
	var copies []string
	for _, r := range s.State().Reviews {
		if r.Head == "3f9a2c1" {
			copies = append(copies, r.Pane+" "+r.Dir)
		}
	}
	if !slices.Equal(copies, []string{"%2 /work/b"}) {
		t.Fatalf("3f9a2c1 shows as %q in %+v, want once, on %%2 in /work/b", copies, s.State().Reviews)
	}
}

// y on a branch the agent already pushed tells it the review is ok, and
// not to push: the remote has that head.
func TestAnOkOfAPushedHeadSaysNoPush(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(head)); res.Err != "" || res.Note != "" {
		t.Fatalf("%+v", res)
	}
	if loads := fake.Loads(); len(loads) != 1 || loads[0].Text != "review ok · "+head[:7] {
		t.Fatalf("pastes %+v, want one review ok · %s", loads, head[:7])
	}
}

// An agent on a work branch pushes it to main, and the gate holds it. The
// checkout stays on its branch, yet the held head has its card, on the
// pusher, and its review reads that head: never the checkout's HEAD,
// which has moved on.
func TestAHeldPushOfABranchNotCheckedOutHasACard(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.git(w.repo, "remote", "set-head", "origin", "main")
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	w.s.PeerPane = func(int) string { return "%0" }
	onTestServer(w.s)
	head := w.commit(".github/workflows/x.yml")
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: ci") {
		t.Fatalf("the push to main went: %q", why)
	}
	later := w.commit("docs/later.md")
	w.s.scanReviews(t.Context())
	card, ok := review.CardOf(w.s.State().Reviews, "%0", "ux-pass")
	if !ok || card.State != "waits" || card.Branch != "main" || card.Head != head {
		t.Fatalf("card %+v of %+v, want main held at %s", card, w.s.State().Reviews, head[:7])
	}
	res := w.reviewAct(proto.ReviewPrefix, proto.ReviewAct{})
	var read proto.ReviewRead
	if res.Err != "" || json.Unmarshal(res.Body, &read) != nil || read.Review.Head != head || read.Review.Branch != "main" {
		t.Fatalf("the read %+v (%s), want main at %s, not %s", read.Review, res.Err, head[:7], later[:7])
	}
	if res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: w.repo}); res.Err != "" {
		t.Fatalf("a read of the card's comments at its head: %+v", res)
	}
	if res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: later, Dir: w.repo}); res.Err == "" {
		t.Fatal("an act at the checkout's HEAD went for the card of another head")
	}
}

// A session with no card is acted on in the folder it started in, the
// one the desk sends, though its newest push was from another checkout.
func TestADeskActOnASessionWithNoCard(t *testing.T) {
	w, _ := reviewActWorld(t)
	wt := filepath.Join(filepath.Dir(w.repo), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "wt-work", wt)
	recordPush(t, w.s, withDir(pushBy("%0"), wt, "wt-work"))
	onTestServer(w.s)
	head := w.commit("a.go")
	w.s.scanReviews(t.Context())
	if _, ok := review.CardOf(w.s.State().Reviews, "%0", "ux-pass"); ok {
		t.Fatalf("a card: %+v", w.s.State().Reviews)
	}
	if res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: w.repo}); res.Err != "" {
		t.Fatalf("the desk's act in the start folder: %+v", res)
	}
}

// What a phone is told when an act fails names no folder: a folder's name
// never leaves the host.
func TestAPhoneErrorNamesNoFolder(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	w.s.mu.Lock()
	w.s.cur.Reviews = []review.Summary{{Session: "ux-pass", Pane: "%0", Branch: "fix-1", Head: strings.Repeat("e", 40), State: "pushed-unreviewed", Dir: w.repo}}
	w.s.mu.Unlock()
	folder := filepath.Base(w.repo)
	for _, a := range []struct {
		prefix string
		in     proto.ReviewAct
	}{
		{proto.ReviewPrefix, proto.ReviewAct{}},
		{proto.ReviewCommentsPrefix, proto.ReviewAct{Head: head, Dir: "elsewhere"}},
		{proto.ReviewOKPrefix, proto.ReviewAct{Head: head, Dir: w.s.phoneToken(w.repo)}},
	} {
		res := reviewActAs(t, w, pocketHello, a.prefix, a.in)
		if res.Err == "" || strings.Contains(res.Err, folder) {
			t.Errorf("%s: the phone is told %q", a.prefix, res.Err)
		}
	}
}

// The owner's own commits in a checkout where no session lives are no
// card: an ownerless checkout shows only the heads an agent's push named,
// under its full path.
func TestTheOwnersPushInAnOwnerlessCheckoutShowsNothing(t *testing.T) {
	s, g := worktrees(t)
	p := withDir(pushBy("%9"), "/work/a", "feature") // an agent that has gone
	p.Head = "3f9a2c1"
	recordPush(t, s, p)
	pushFrom(t, s, "%9", "/work/b") // a push of b's branch, at no head of b's
	s.scanReviews(t.Context())
	var unowned []string
	for _, r := range s.State().Reviews {
		if r.Session == "" {
			unowned = append(unowned, r.Folder+" "+r.Head)
		}
	}
	if !slices.Equal(unowned, []string{"/work/a 3f9a2c1"}) {
		t.Fatalf("no-session cards %q of %+v, want /work/a's agent head alone, by its full path", unowned, s.State().Reviews)
	}
	g.set("/work/a", func(m *fakeMatch) { m.head = "7c7c7c7" }) // the owner commits on top
	s.scanReviews(t.Context())
	for _, r := range s.State().Reviews {
		if r.Session == "" && r.Head == "7c7c7c7" {
			t.Fatalf("the owner's own head shows: %+v", r)
		}
	}
}

// A checkout an agent pushed from that git cannot read says so on its
// no-session row: that is no commit of the owner's to keep quiet.
func TestAnOwnerlessCheckoutThatCannotBeReadSaysSo(t *testing.T) {
	s, g := worktrees(t)
	pushFrom(t, s, "%9", "/work/a")
	s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if dir == "/work/a" && args[0] == "for-each-ref" {
			return nil, errors.New("fatal: bad object")
		}
		return g.run(ctx, dir, args...)
	}
	s.scanReviews(t.Context())
	if !slices.ContainsFunc(s.State().Reviews, func(r review.Summary) bool { return r.Folder == "/work/a" && r.State == "cannot-read" }) {
		t.Fatalf("reviews %+v, want /work/a's cannot-read row", s.State().Reviews)
	}
}
