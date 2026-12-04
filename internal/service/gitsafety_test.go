package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// armSignatureCheck sets the checkout's config to check each commit's
// signature with a program that leaves marker, and is marker.
func (w *scanWorld) armSignatureCheck() string {
	w.t.Helper()
	marker := filepath.Join(w.t.TempDir(), "ran")
	script := filepath.Join(w.t.TempDir(), "sig.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a test's own helper
		w.t.Fatal(err)
	}
	for _, kv := range [][2]string{{"log.showSignature", "true"}, {"gpg.program", script}, {"gpg.ssh.program", script}, {"gpg.x509.program", script}} {
		w.git(w.repo, "config", kv[0], kv[1])
	}
	return marker
}

// signedCommit commits name on the branch checked out as a commit that
// carries a signature, and is its sha.
func (w *scanWorld) signedCommit(name string) string {
	w.t.Helper()
	w.commit(name)
	tree := w.git(w.repo, "rev-parse", "HEAD^{tree}")
	parent := w.git(w.repo, "rev-parse", "HEAD^")
	body := "tree " + tree + "\nparent " + parent +
		"\nauthor t <t@t> 1700000000 +0000\ncommitter t <t@t> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----\n\nsigned " + name + "\n"
	cmd := exec.Command("git", "hash-object", "-t", "commit", "-w", "--stdin") //nolint:gosec // the test's own git
	cmd.Dir, cmd.Stdin = w.repo, strings.NewReader(body)
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatal(err)
	}
	sha := strings.TrimSpace(string(out))
	w.git(w.repo, "reset", "-q", "--hard", sha)
	return sha
}

// Hostile: the agent's config checks commit signatures with a program of
// its own, and a commit carries a signature. Neither the scan, nor the
// push act, nor the review's read runs that program as the service.
func TestTheServicesGitRunsNoSignatureProgram(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.signedCommit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.s.PeerPane = func(int) string { return "" }
	marker := w.armSignatureCheck()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the test's own setup ran the program")
	}
	w.scan()
	_ = pushOver(t, w.s, 4242, w.askOf("main", head))
	if _, err := review.LoadAt(t.Context(), scanGit, w.repo, w.git(w.repo, "rev-parse", head+"^"), head); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the service's git ran the checkout's signature program")
	}
}

// Hostile: a process asks the service about a push from a folder no match
// works in. The service reads nothing there and records nothing; the
// default branch waits.
func TestAPushFromAFolderOfNoMatchIsRefused(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	planted := filepath.Join(t.TempDir(), "planted")
	w.git(filepath.Dir(planted), "clone", "-q", w.remote, planted)
	head := w.git(planted, "rev-parse", "HEAD")
	ask := proto.PushAsk{Dir: planted, Remote: "origin", URL: w.remote,
		Refs: "refs/heads/main " + head + " refs/heads/main " + strings.Repeat("0", 40) + "\n"}
	inRepo := w.s.procCwd
	w.s.procCwd = func(int) (string, bool) { return planted, true }
	if why := pushOver(t, w.s, 4242, ask); !strings.Contains(why, "no match") {
		t.Fatalf("got %q, want a refusal: no match works in %s", why, planted)
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == planted }) {
		t.Fatalf("pushes %+v: a folder of no match is recorded", ps)
	}
	w.s.procCwd = inRepo
	if why := pushOver(t, w.s, 4242, w.askOf("feat", w.commit("notes.txt"))); why != "" {
		t.Fatalf("a push from the match's checkout waits: %q", why)
	}
}

// Hostile: the agent pushes a ci change and replaces that commit, in its
// clone, with an innocent one. The service judges and shows the commit
// that is pushed: its ci file.
func TestAReplaceRefHidesNothingFromTheService(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	w.git(w.repo, "checkout", "-q", "main")
	bad := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.git(w.repo, "checkout", "-q", "-b", "cover", "HEAD^")
	good := w.commit("docs/a.md")
	w.git(w.repo, "checkout", "-q", "main")
	w.git(w.repo, "replace", bad, good)
	if got := w.scan(); !pushedUnreviewed(got, "main", bad) || !hasWhy(got[0], "ci") {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s, why ci", got, bad[:7])
	}
	r, err := review.LoadAt(t.Context(), scanGit, w.repo, w.git(w.repo, "rev-parse", bad+"^"), bad)
	if err != nil || len(r.Files) != 1 || r.Files[0].New != ".github/workflows/x.yml" {
		t.Fatalf("LoadAt %+v, %v: want the pushed commit's ci file", r.Files, err)
	}
}

// Hostile: the agent's grafts file gives a pushed commit another parent,
// so a commit of the push drops out of its history. The service reads
// the history as it is pushed.
func TestGraftsHideNoCommitFromTheService(t *testing.T) {
	w := mainWorld(t)
	base := w.git(w.repo, "rev-parse", "main")
	w.commit(".github/workflows/x.yml")
	head := w.commit("docs/a.md")
	graft := filepath.Join(w.git(w.repo, "rev-parse", "--absolute-git-dir"), "info", "grafts")
	if err := os.MkdirAll(filepath.Dir(graft), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(graft, []byte(head+" "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := review.LoadAt(t.Context(), scanGit, w.repo, base, head)
	if err != nil || len(r.Commits) != 2 {
		t.Fatalf("LoadAt commits %+v, %v: want both commits of the branch", r.Commits, err)
	}
}

// Hostile: the agent points origin at a repository the owner gates
// loosely, and pushes to the strict one by its URL. The push meets the
// strict repository's level: the level is of the URL pushed to.
func TestTheLevelIsOfTheURLPushedTo(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "matchblox", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[review]\ngate = \"off\"\n[review.repos.remote]\ngate = \"every\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(w.repo, "checkout", "-q", "main")
	ask := w.askOf("main", w.commit("docs/a.md"))
	w.git(w.repo, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "lax.git"))
	w.git(w.repo, "remote", "add", "strict", w.remote)
	ask.Remote = "strict"
	if why := pushOver(t, w.s, 4242, ask); !strings.Contains(why, "push waits: review waits") {
		t.Fatalf("got %q, want the strict repository's level: every change waits", why)
	}
	w.git(w.repo, "push", "-q", "--no-verify", "strict", "main")
	if got := w.scan(); len(got) != 1 || got[0].Repo != "remote" || got[0].State != "pushed-unreviewed" {
		t.Fatalf("Reviews = %+v, want main pushed-unreviewed at the strict repository's level", got)
	}
}

// Hostile: a process asks the service about pushes of heads the checkout
// has on no branch, or has not at all. None is recorded: a record is of
// a commit the checkout has on a branch.
func TestAnAskOfACommitNoBranchHasRecordsNothing(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	tree := w.git(w.repo, "rev-parse", "HEAD^{tree}")
	loose := w.git(w.repo, "commit-tree", "-m", "loose", tree)
	for _, head := range []string{loose, strings.Repeat("ab", 20)} {
		if why := pushOver(t, w.s, 4242, w.askOf("feat", head)); why != "" {
			t.Fatalf("a work branch ask waits: %q", why)
		}
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Head != "" }) {
		t.Fatalf("pushes %+v: a head on no branch is recorded", ps)
	}
}

// Hostile: the agent writes an ok of its own push into the review store,
// and deletes the mark that the review of its repository started. Neither
// the scan nor the push act takes the ok, and nothing starts quiet again.
func TestAForgedApprovalFileGrantsNothing(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	forged, err := review.Open(w.s.reviewsRoot(), review.RepoKey(t.Context(), scanGit, w.repo), "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := forged.Approve(head, "desk", review.Target{URL: w.remote, Ref: "refs/heads/main"}); err != nil {
		t.Fatal(err)
	}
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: ci") {
		t.Fatalf("got %q, want the push of the forged ok's head to wait", why)
	}
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	_ = os.Remove(filepath.Join(w.s.reviewsRoot(), url.PathEscape(review.RepoKey(t.Context(), scanGit, w.repo)), "started%.json"))
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s: a forged ok is none", got, head[:7])
	}
}

// The owner acts on the second and third of three branches ready for
// review: each act names its card, and the service acts on that card.
func TestAnActOnAReadyBranchActsOnThatBranch(t *testing.T) {
	w := newScanWorld(t, "main")
	heads := map[string]string{}
	for _, b := range []string{"feat", "b2", "b3"} {
		if b != "feat" {
			w.git(w.repo, "checkout", "-q", "-b", b, "main")
		}
		heads[b] = w.commit("docs/" + b + ".md")
		w.git(w.repo, "push", "-q", "--no-verify", "origin", b)
	}
	w.git(w.repo, "checkout", "-q", "feat")
	for _, b := range []string{"feat", "b2", "b3"} {
		if got := w.scan(); !readyAt(got, b, heads[b]) {
			t.Fatalf("Reviews = %+v, want %s ready", got, b)
		}
	}
	res := w.reviewAct(proto.ReviewCommentsPrefix, proto.ReviewAct{Head: heads["b2"], Dir: w.repo, ReviewFor: proto.ReviewFor{Branch: "b2"}})
	var kept proto.ReviewComments
	if res.Err != "" || json.Unmarshal(res.Body, &kept) != nil || kept.For == nil || kept.For.Branch != "b2" {
		t.Fatalf("comments of b2: %+v, want them for b2", res)
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, proto.ReviewAct{Head: heads["b2"], Dir: w.repo, ReviewFor: *kept.For}); res.Err != "" {
		t.Fatalf("ok of b2: %s", res.Err)
	}
	if !w.store("b2").Approved(heads["b2"]) {
		t.Fatal("the ok of b2 is not kept in b2's review")
	}
	c := reviewComment("docs/b3.md", 1, "say why")
	if res := w.reviewAct(proto.ReviewCommentPrefix, proto.ReviewAct{Head: heads["b3"], Dir: w.repo, Comment: c, ReviewFor: proto.ReviewFor{Branch: "b3"}}); res.Err != "" {
		t.Fatalf("comment on b3: %s", res.Err)
	}
	if got := w.store("b3").Unsent(heads["b3"]); len(got) != 1 {
		t.Fatalf("b3 keeps %d comments, want the one", len(got))
	}
}

// A branch ready for review that lands on main by a squash merge is no
// card any more once the clone sees main with its change.
func TestASquashMergedBranchIsNoCard(t *testing.T) {
	w := mainWorld(t)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat ready", got)
	}
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.git(other, "merge", "-q", "--squash", "origin/feat")
	w.git(other, "commit", "-q", "-m", "squashed feat")
	w.git(other, "push", "-q", "origin", "main")
	w.git(w.repo, "fetch", "-q", "origin")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none: feat's change is on main", got)
	}
}

// A branch ready for review whose remote branch is deleted, as a merged
// pull request's is, is no card once the service asks that remote.
func TestADeletedRemoteBranchIsNoCard(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat ready", got)
	}
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.git(other, "push", "-q", "origin", "--delete", "feat")
	w.git(w.repo, "checkout", "-q", "-b", "next", "main")
	next := w.commit("docs/b.md")
	if why := pushOver(t, w.s, 4242, w.askOf("next", next)); why != "" {
		t.Fatalf("a work branch waits: %q", why)
	}
	if got := w.scan(); readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat gone: the remote has no feat", got)
	}
}

// heldMain is a world whose session's push of a ci change to main was
// held, with the session back on feat: main's card waits at the head.
func heldMain(t *testing.T) (*scanWorld, string) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: ci") {
		t.Fatalf("got %q, want the ci change to wait", why)
	}
	w.git(w.repo, "checkout", "-q", "feat")
	if got := w.scan(); len(got) != 1 || got[0].Branch != "main" || got[0].Head != head || got[0].State != "waits" {
		t.Fatalf("Reviews = %+v, want main waiting at %s", got, head[:7])
	}
	return w, head
}

// The agent drops a held head of main and pushes another one that goes:
// the held head's card clears.
func TestAHeldHeadTheAgentDropsClears(t *testing.T) {
	w, _ := heldMain(t)
	w.git(w.repo, "checkout", "-q", "main")
	w.git(w.repo, "reset", "-q", "--hard", "origin/main")
	next := w.commit("docs/a.md")
	if why := pushOver(t, w.s, 4242, w.askOf("main", next)); why != "" {
		t.Fatalf("a docs change waits: %q", why)
	}
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.git(w.repo, "checkout", "-q", "feat")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none: the held head was dropped", got)
	}
}

// main moves on the remote past a held head, by a merged pull request:
// the held head's card clears.
func TestAHeldHeadTheRemoteMovesPastClears(t *testing.T) {
	w, _ := heldMain(t)
	w.othersPush("docs/b.md")
	w.git(w.repo, "fetch", "-q", "origin")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none: main moved past the held head", got)
	}
}

// Deleting the default branch on the remote waits, as a rewrite does; a
// work branch's delete goes.
func TestDeletingTheDefaultBranchWaits(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	main := w.git(w.repo, "rev-parse", "main")
	zero := strings.Repeat("0", 40)
	del := func(branch, at string) proto.PushAsk {
		return proto.PushAsk{Dir: w.repo, Remote: "origin", URL: w.remote, Refs: "(delete) " + zero + " refs/heads/" + branch + " " + at + "\n"}
	}
	if why := pushOver(t, w.s, 4242, del("main", main)); !strings.Contains(why, "push waits") {
		t.Fatalf("got %q, want deleting main to wait", why)
	}
	if why := pushOver(t, w.s, 4242, del("feat", main)); why != "" {
		t.Fatalf("deleting a work branch waits: %q", why)
	}
}

// The records that cannot open once, as a full disk can make them, open
// at the next use: the error is not kept.
func TestRecordsThatFailToOpenAreTriedAgain(t *testing.T) {
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(s.recordsRoot(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reviewRecords(); err == nil {
		t.Fatal("records under a file opened")
	}
	if err := os.Remove(s.recordsRoot()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reviewRecords(); err != nil {
		t.Fatalf("the records do not open after the cause is gone: %v", err)
	}
}

// Hostile: a process asks about a push to a URL that is no remote of the
// checkout. The service asks no such URL; a work branch still goes, and
// the default branch waits.
func TestTheServiceAsksOnlyACheckoutsRemotes(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	var asked []string
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "ls-remote" {
			asked = append(asked, args[len(args)-3])
		}
		return scanGit(ctx, dir, args...)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
	w.git(w.repo, "init", "-q", "--bare", elsewhere)
	for _, branch := range []string{"feat", "main"} {
		ask := w.askOf(branch, w.git(w.repo, "rev-parse", branch))
		ask.URL = elsewhere
		why := pushOver(t, w.s, 4242, ask)
		if branch == "feat" && why != "" || branch == "main" && !strings.Contains(why, "push waits") {
			t.Fatalf("%s: got %q", branch, why)
		}
	}
	if slices.Contains(asked, elsewhere) {
		t.Fatalf("the service asked %s, no remote of the checkout", elsewhere)
	}
}

// Hostile: many asks at once. Past pushAsksAtOnce the service judges no
// more: a work branch goes, the default branch waits.
func TestPushAsksPastTheBoundFailClosedOnTheDefaultBranch(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	for i := range pushAsksAtOnce {
		w.s.pushAsks.take(review.Owner{Pane: fmt.Sprintf("%%%d", 10+i)})
	}
	if why := pushOver(t, w.s, 4242, w.askOf("feat", w.git(w.repo, "rev-parse", "feat"))); why != "" {
		t.Fatalf("a work branch waits: %q", why)
	}
	if why := pushOver(t, w.s, 4242, w.askOf("main", w.git(w.repo, "rev-parse", "main"))); !strings.Contains(why, "other pushes") {
		t.Fatalf("got %q, want main to wait for the other pushes", why)
	}
}

// Hostile: one agent's pushes hang on a remote that never answers. They
// hold that agent's own asks only: another session's push to the default
// branch is judged.
func TestOneOwnerHoldingItsAsksBlocksNoOther(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(pid int) string {
		if pid == 4343 {
			return "%0"
		}
		return ""
	}
	tarpit := filepath.Join(t.TempDir(), "tarpit.git")
	w.git(w.repo, "init", "-q", "--bare", tarpit)
	w.git(w.repo, "remote", "add", "tarpit", tarpit)
	release, done := make(chan struct{}), make(chan struct{}, 2*pushAsksAtOnce)
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "ls-remote" && slices.Contains(args, tarpit) {
			done <- struct{}{}
			<-release
		}
		return scanGit(ctx, dir, args...)
	}
	main := w.askOf("main", w.git(w.repo, "rev-parse", "main"))
	hang := main
	hang.Remote, hang.URL = "tarpit", tarpit
	var asks sync.WaitGroup
	defer asks.Wait()
	defer close(release)
	for range pushAsksAtOnce {
		asks.Go(func() {
			pushOver(t, w.s, 4242, hang)
			done <- struct{}{}
		})
	}
	for range pushAsksAtOnce {
		<-done // each of the agent's asks hangs at the remote or is turned away
	}
	if why := pushOver(t, w.s, 4343, main); strings.Contains(why, "other pushes") {
		t.Fatalf("got %q: another session's asks block this one", why)
	}
}

// Hostile: a push to a remote that never answers is judged within the
// service's wait for the remote, and waits.
func TestARemoteThatNeverAnswersTimesOut(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "" }
	w.s.remoteWait = 50 * time.Millisecond
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "ls-remote" {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, errors.New("the remote answered late")
			}
		}
		return scanGit(ctx, dir, args...)
	}
	start := time.Now()
	why := pushOver(t, w.s, 4242, w.askOf("main", w.git(w.repo, "rev-parse", "main")))
	if took := time.Since(start); took > 2*time.Second || !strings.Contains(why, "cannot see what origin has") {
		t.Fatalf("got %q after %s, want the remote unseen within its wait", why, took)
	}
}

// The owner's ruling: review is at the push. A commit on main that was
// never pushed is no card; a push of it the gate held is one, also while
// main is checked out.
func TestAnUnpushedCommitOnMainIsNoCard(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none for a commit never pushed", got)
	}
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: ci") {
		t.Fatalf("got %q, want the ci change to wait", why)
	}
	if got := w.scan(); len(got) != 1 || got[0].Head != head || got[0].State != "waits" {
		t.Fatalf("Reviews = %+v, want main waiting at %s", got, head[:7])
	}
}

// A repository whose default branch is trunk, with no origin/HEAD in the
// clone: the service measures from its recorded default, and with none it
// never judges a work branch as the default branch.
func TestAWorkBranchIsNeverJudgedAsTheDefault(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		t.Run(fmt.Sprint("recorded: ", recorded), func(t *testing.T) {
			w := newScanWorld(t, "trunk")
			if recorded {
				w.s.recordRemoteDefaults(map[string]review.RemoteDefault{w.remote: {Branch: "trunk", SHA: w.git(w.repo, "rev-parse", "trunk")}})
			}
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
			got := w.scan()
			if slices.ContainsFunc(got, func(r review.Summary) bool { return review.NeedsOwner(r.State) }) {
				t.Fatalf("Reviews = %+v: a work branch needs the owner", got)
			}
			i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "feat" })
			if i < 0 || got[i].Head != head || got[i].State != "ready" || recorded != (got[i].Note == "") {
				t.Fatalf("Reviews = %+v, want feat ready at %s", got, head[:7])
			}
		})
	}
}

// The owner's ruling: a rebase that brings no new file keeps the ok of
// the branch; one that brings a new file is ready for review again.
func TestARebaseWithNoNewFileKeepsTheOk(t *testing.T) {
	w := mainWorld(t)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if err := w.store("feat").Approve(head, "desk", review.Target{URL: w.remote, Ref: "refs/heads/feat"}); err != nil {
		t.Fatal(err)
	}
	w.othersPush("docs/b.md")
	w.git(w.repo, "fetch", "-q", "origin")
	w.git(w.repo, "rebase", "-q", "origin/main")
	w.git(w.repo, "push", "-q", "--force", "--no-verify", "origin", "feat")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v after a rebase with no new file, want none", got)
	}
	next := w.commit("docs/new.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", next) {
		t.Fatalf("Reviews = %+v after a new file, want feat ready at %s", got, next[:7])
	}
}
