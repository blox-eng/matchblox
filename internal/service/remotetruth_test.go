package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// Hostile: the agent pushes a ci change to main past the hold, then
// writes its clone's origin/main back to what the remote had, with a
// reflog line that says a fetch did it. The scan asks the remote: the
// head still shows as pushed without review.
func TestTrackingRefsTheAgentWritesMoveNoCard(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	before := w.git(w.repo, "rev-parse", "HEAD")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.git(w.repo, "update-ref", "-m", "fetch: fast-forward", "refs/remotes/origin/main", before)
	if err := os.Remove(filepath.Join(w.repo, ".git", "logs", "refs", "remotes", "origin", "main")); err != nil {
		t.Fatal(err)
	}
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s", got, head[:7])
	}
	w.git(w.repo, "update-ref", "-m", "fetch: fast-forward", "refs/remotes/origin/main", head)
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("after a forged fetch line: Reviews = %+v, want pushed-unreviewed main at %s", got, head[:7])
	}
}

// Hostile: the agent points its clone's origin/main at its own branch, as a
// fetch would, so that branch looks merged. The remote's main lacks it:
// the line stays.
func TestAForgedMergeKeepsTheReadyLine(t *testing.T) {
	w := mainWorld(t)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.git(w.repo, "update-ref", "-m", "fetch: fast-forward", "refs/remotes/origin/main", head)
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat ready: the remote's main has none of it", got)
	}
}

// A ready line goes once the remote has no such branch, though the clone
// never fetched and no push asked the service since.
func TestABranchTheRemoteDeletedClears(t *testing.T) {
	w := mainWorld(t)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat ready", got)
	}
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.git(other, "push", "-q", "origin", "--delete", "feat")
	if got := w.scan(); readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat gone: the remote has no feat", got)
	}
}

// countLsRemote makes w's service count its asks of a remote, and fail
// them while down is set.
func (w *scanWorld) countLsRemote(down *atomic.Bool) *atomic.Int32 {
	var n atomic.Int32
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ls-remote" {
			n.Add(1)
			if down.Load() {
				return nil, errors.New("the remote does not answer")
			}
			return exec.CommandContext(ctx, "git", args...).Output() //nolint:gosec // a test's own remote
		}
		return scanGit(ctx, dir, args...)
	}
	return &n
}

// The scan asks a remote at most once in 30 seconds. A remote that does
// not answer is read from its last answer; one that never answered is
// judged by nothing.
func TestTheRemoteIsAskedOnceIn30Seconds(t *testing.T) {
	w := mainWorld(t)
	w.s.remoteEvery = 0
	now := time.Now()
	w.s.Now = func() time.Time { return now }
	var down atomic.Bool
	asks := w.countLsRemote(&down)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s", got, head[:7])
	}
	w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.scan()
	if n := asks.Load(); n != 1 {
		t.Fatalf("asked the remote %d times in 30 s, want 1", n)
	}
	down.Store(true)
	now = now.Add(31 * time.Second)
	if got := w.scan(); !pushedUnreviewed(got, "main", head) || asks.Load() != 2 {
		t.Fatalf("Reviews = %+v after %d asks, want the last answer's card", got, asks.Load())
	}

	fresh := mainWorld(t)
	var off atomic.Bool
	off.Store(true)
	fresh.countLsRemote(&off)
	fresh.git(fresh.repo, "checkout", "-q", "main")
	fresh.commit(".github/workflows/x.yml")
	fresh.git(fresh.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := fresh.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none: the remote never answered", got)
	}
}

// Hostile: the agent moves its clone's main and origin/main onto its own
// branch, so a read from them shows nothing. The card's base is what the
// remote had, the read shows base..head, and the ok binds that base.
func TestTheBaseIsTheRemotesNotTheClones(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	base := w.git(w.repo, "rev-parse", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.git(w.repo, "update-ref", "refs/heads/main", head)
	w.git(w.repo, "update-ref", "-m", "fetch: fast-forward", "refs/remotes/origin/main", head)
	got := w.scan()
	if !readyAt(got, "feat", head) || got[0].Base != base {
		t.Fatalf("Reviews = %+v, want feat ready at %s over base %s", got, head[:7], base[:7])
	}
	res := w.reviewAct(proto.ReviewPrefix, proto.ReviewAct{Head: head, Dir: w.repo})
	var read proto.ReviewRead
	if res.Err != "" || json.Unmarshal(res.Body, &read) != nil || read.Review.Base != base || len(read.Review.Files) != 1 {
		t.Fatalf("read %+v %s, want base %s and its one file", res, read.Review.Base, base[:7])
	}
	ok := w.okAt(head)
	if ok.Base != base {
		t.Fatalf("the ok is for %+v, want base %s", ok.ReviewFor, base[:7])
	}
	if res := w.reviewAct(proto.ReviewOKPrefix, ok); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := w.scan(); readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want the ok to settle feat", got)
	}
}

// A held push's signed record keeps the URL it went to and the base its
// judgment measured from; its card reads from that base.
func TestAHeldPushKeepsItsURLAndBase(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	base := w.git(w.repo, "rev-parse", "HEAD")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if p := ps[len(ps)-1]; p.Head != head || p.URL != w.remote || p.Base != base {
		t.Fatalf("record %+v, want url %s and base %s", p, w.remote, base[:7])
	}
	if got := w.scan(); len(got) != 1 || got[0].State != "waits" || got[0].Base != base {
		t.Fatalf("Reviews = %+v, want main waiting over base %s", got, base[:7])
	}
}

// A head the remote has and the clone lacks is never fetched: its card
// says to fetch first, and a work branch's line says so too.
func TestACommitTheCloneLacksSaysFetchFirst(t *testing.T) {
	w := mainWorld(t)
	w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.othersPush(".github/workflows/x.yml")
	head := w.git(filepath.Dir(w.repo), "--git-dir", w.remote, "rev-parse", "main")
	got := w.scan()
	i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "main" })
	if i < 0 || got[i].State != "pushed-unreviewed" || got[i].Head != head || !strings.HasPrefix(got[i].Note, "fetch to review") {
		t.Fatalf("Reviews = %+v, want main pushed without review at %s, saying fetch to review", got, head[:7])
	}
	if i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "feat" }); i < 0 || !strings.HasPrefix(got[i].Note, "fetch first") {
		t.Fatalf("Reviews = %+v, want feat's line to say fetch first", got)
	}
	if err := exec.Command("git", "-C", w.repo, "cat-file", "-e", head+"^{commit}").Run(); err == nil {
		t.Fatal("the scan fetched into the agent's clone")
	}
}

// A head of the default branch the clone lacks meets the level: at gate
// off it is no card; else it is a NEEDS YOU card that says to fetch,
// until the clone has it; then it is judged as any other, and the level
// may clear it.
func TestAHeadTheCloneLacksMeetsTheLevel(t *testing.T) {
	w := mainWorld(t)
	w.othersPush("docs/b.md")
	head := w.git(filepath.Dir(w.repo), "--git-dir", w.remote, "rev-parse", "main")
	gate := func(level string) {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("[review]\ngate = \""+level+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		w.s.ConfigPath = path
	}
	gate("off")
	if got := w.scan(); slices.ContainsFunc(got, func(r review.Summary) bool { return r.Branch == "main" }) {
		t.Fatalf("Reviews = %+v at gate off, want no card of main", got)
	}
	gate("sensitive")
	got := w.scan()
	if i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "main" }); i < 0 || got[i].State != "pushed-unreviewed" ||
		got[i].Head != head || !strings.HasPrefix(got[i].Note, "fetch to review: this clone lacks "+head[:7]) {
		t.Fatalf("Reviews = %+v, want main pushed without review, saying fetch to review", got)
	}
	w.git(w.repo, "fetch", "-q", "origin")
	if got := w.scan(); slices.ContainsFunc(got, func(r review.Summary) bool { return r.Branch == "main" }) {
		t.Fatalf("Reviews = %+v once fetched, want a docs change at sensitive cleared", got)
	}
}

// A head the clone lacks that came through a merged pull request is no
// card: the forge needs only its sha.
func TestALackedHeadFromAMergedPullRequestIsNoCard(t *testing.T) {
	var head string
	w, _ := githubWorld(t, func([]string) ([]byte, error) {
		return pulls("main", "2026-12-04T10:00:00Z", head, head), nil
	})
	w.git(w.repo, "checkout", "-q", "feat")
	w.othersPush(".github/workflows/x.yml")
	head = w.git(filepath.Dir(w.repo), "--git-dir", w.remote, "rev-parse", "main")
	if got := w.scanSettled(); slices.ContainsFunc(got, func(r review.Summary) bool { return r.Branch == "main" }) {
		t.Fatalf("Reviews = %+v, want no card of a merged head", got)
	}
}

// Every push the hold held has its card, measured against the remote it
// went to, and the owner's ok on it lets the same push go: one to a
// remote other than origin, and a delete of main.
func TestEveryHeldPushHasACard(t *testing.T) {
	t.Run("to another remote", func(t *testing.T) {
		w, _ := reviewActWorld(t)
		w.s.PeerPane = func(int) string { return "%0" }
		fork := filepath.Join(filepath.Dir(w.remote), "fork.git")
		w.git(w.repo, "clone", "-q", "--bare", w.remote, fork)
		w.git(w.repo, "remote", "add", "fork", fork)
		w.git(w.repo, "checkout", "-q", "main")
		head := w.commit(".github/workflows/x.yml")
		ask := w.askOf("main", head)
		ask.Remote, ask.URL = "fork", fork
		if why := pushOver(t, w.s, 4242, ask); !strings.Contains(why, "why: ci") {
			t.Fatalf("got %q, want the ci change to wait", why)
		}
		got := w.scan()
		if len(got) != 1 || got[0].State != "waits" || got[0].Head != head || got[0].URL != fork {
			t.Fatalf("Reviews = %+v, want main waiting at %s for fork", got, head[:7])
		}
		if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(head)); res.Err != "" {
			t.Fatal(res.Err)
		}
		if why := pushOver(t, w.s, 4242, ask); why != "" {
			t.Fatalf("after the ok the push waits: %q", why)
		}
	})
	t.Run("a rewrite of a main the clone's tracking ref missed", func(t *testing.T) {
		w, _ := reviewActWorld(t)
		w.s.PeerPane = func(int) string { return "%0" }
		w.othersPush("docs/b.md")
		w.git(w.repo, "fetch", "-q", "origin", "main:refs/others/main") // its objects, not its tracking ref
		w.git(w.repo, "checkout", "-q", "main")
		head := w.commit("docs/a.md")
		if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: history") {
			t.Fatalf("got %q, want the rewrite to wait", why)
		}
		if got := w.scan(); len(got) != 1 || got[0].State != "waits" || got[0].Head != head {
			t.Fatalf("Reviews = %+v, want main's rewrite waiting at %s", got, head[:7])
		}
	})
	t.Run("a delete of main", func(t *testing.T) {
		w, _ := reviewActWorld(t)
		w.s.PeerPane = func(int) string { return "%0" }
		ask := w.askOf("main", strings.Repeat("0", 40))
		if why := pushOver(t, w.s, 4242, ask); !strings.Contains(why, "deleting main") {
			t.Fatalf("got %q, want the delete to wait", why)
		}
		got := w.scan()
		if len(got) != 1 || got[0].State != "waits" || got[0].Branch != "main" || got[0].Note != "deletes main" {
			t.Fatalf("Reviews = %+v, want main's delete waiting", got)
		}
		at := proto.ReviewAct{Head: got[0].Head, Dir: w.repo, ReviewFor: *w.read(got[0].Head).For}
		if res := w.reviewAct(proto.ReviewOKPrefix, at); res.Err != "" {
			t.Fatal(res.Err)
		}
		if why := pushOver(t, w.s, 4242, ask); why != "" {
			t.Fatalf("after the ok the delete waits: %q", why)
		}
	})
}

// Hostile: only the owner dismisses a held card, at a console or on a
// paired phone; a match's own act is refused. The dismissal is signed and
// kept: the card stays gone after a restart, and the push still waits.
func TestTheOwnerDismissesAHeldCard(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	if got := w.scan(); len(got) != 1 || got[0].State != "waits" {
		t.Fatalf("Reviews = %+v, want main waiting", got)
	}
	raw, err := json.Marshal(proto.ReviewAct{Head: head, Dir: w.repo, Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	a := proto.Act{RecID: proto.ReviewDismissPrefix + "%0", Text: string(raw), Console: true, FromPlaced: true}
	if res := actOver(t, w.s, 4242, proto.ClientConsole, a); res.Err != noReview {
		t.Fatalf("the match's own dismiss: %+v, want %q", res, noReview)
	}
	if got := w.scan(); len(got) != 1 {
		t.Fatalf("Reviews = %+v after the match's dismiss, want the card", got)
	}
	if res := w.reviewAct(proto.ReviewDismissPrefix, proto.ReviewAct{Head: head, Dir: w.repo, Branch: "main"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want the card dismissed", got)
	}
	w.restart()
	w.s.PeerPane = func(int) string { return "%0" }
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v after a restart, want the card still dismissed", got)
	}
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.Contains(why, "why: ci") {
		t.Fatalf("got %q, want the push to wait still", why)
	}
	// the push asked again waits again: its card is back
	if got := w.scan(); len(got) != 1 || got[0].State != "waits" {
		t.Fatalf("Reviews = %+v after the push was asked again, want its card back", got)
	}
}

// One branch pushed at one head to two remotes is one ready line.
func TestABranchOnTwoRemotesIsOneLine(t *testing.T) {
	w := mainWorld(t)
	fork := filepath.Join(filepath.Dir(w.remote), "fork.git")
	w.git(w.repo, "clone", "-q", "--bare", w.remote, fork)
	w.git(w.repo, "remote", "add", "fork", fork)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.git(w.repo, "push", "-q", "--no-verify", "fork", "feat")
	got := w.scan()
	if n := len(slices.DeleteFunc(slices.Clone(got), func(r review.Summary) bool { return r.Branch != "feat" || r.Head != head })); n != 1 {
		t.Fatalf("Reviews = %+v, want one line of feat at %s", got, head[:7])
	}
}

// A branch pushed to a fork with no upstream set: the owner's ok is for
// the remote it went to, so its ready line clears.
func TestAnOkOfAForkBranchClearsIt(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	fork := filepath.Join(filepath.Dir(w.remote), "fork.git")
	w.git(w.repo, "clone", "-q", "--bare", w.remote, fork)
	w.git(w.repo, "remote", "add", "fork", fork)
	head := w.commit("docs/a.md")
	ask := w.askOf("feat", head)
	ask.Remote, ask.URL = "fork", fork
	if why := pushOver(t, w.s, 4242, ask); why != "" {
		t.Fatalf("a work branch waits: %q", why)
	}
	w.git(w.repo, "push", "-q", "--no-verify", "fork", "feat")
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat ready", got)
	}
	w.s.mu.Lock()
	w.s.cur.Reviews = nil // no card: the ok reads the push's own record
	w.s.mu.Unlock()
	if res := w.reviewAct(proto.ReviewOKPrefix, w.okAt(head)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := w.scan(); readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want the ok to clear feat", got)
	}
}

// A remote with two push URLs: a push to either is judged as the
// remote's, and goes when the change waits for no one.
func TestEachPushURLOfARemoteIsItsOwn(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	mirror := filepath.Join(filepath.Dir(w.remote), "mirror.git")
	w.git(w.repo, "clone", "-q", "--bare", w.remote, mirror)
	w.git(w.repo, "remote", "set-url", "--add", "--push", "origin", w.remote)
	w.git(w.repo, "remote", "set-url", "--add", "--push", "origin", mirror)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit("docs/a.md")
	for _, url := range []string{w.remote, mirror} {
		ask := w.askOf("main", head)
		ask.URL = url
		if why := pushOver(t, w.s, 4242, ask); why != "" {
			t.Fatalf("the push to %s waits: %q", filepath.Base(url), why)
		}
	}
}

// When only the remote's default branch moved and the clone lacks it, a
// ready line keeps what it said, and the scan does not judge again until
// something changes.
func TestADefaultTheCloneLacksFloodsNoReadyLine(t *testing.T) {
	w := mainWorld(t)
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	before := w.scan()
	if len(before) != 1 || before[0].State != "ready" || before[0].Note != "" {
		t.Fatalf("control: Reviews = %+v, want feat ready", before)
	}
	w.othersPush("docs/b.md")
	got := w.scan()
	if i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "feat" }); i < 0 || got[i].Head != head || got[i].Note != "" || got[i].Commits != before[0].Commits {
		t.Fatalf("Reviews = %+v after main moved, want feat's line as it was: %+v", got, before)
	}
	var reads atomic.Int32
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if len(args) > 0 && (args[0] == "diff" || args[0] == "merge-base" || args[0] == "rev-list" || args[0] == "log") {
			reads.Add(1)
		}
		if len(args) > 0 && args[0] == "ls-remote" {
			return exec.CommandContext(ctx, "git", args...).Output() //nolint:gosec // a test's own remote
		}
		return scanGit(ctx, dir, args...)
	}
	w.scan()
	w.scan()
	if n := reads.Load(); n != 0 {
		t.Fatalf("the scan judged again %d times with nothing changed", n)
	}
}

// The default branch's base moves on: a head that does not wait is kept
// as a pass, so the next change is measured from it, not from what the
// remote had weeks back.
func TestTheDefaultBranchsBaseAdvances(t *testing.T) {
	w := mainWorld(t)
	w.othersPush("docs/b.md")
	settled := w.git(filepath.Dir(w.repo), "--git-dir", w.remote, "rev-parse", "main")
	w.git(w.repo, "fetch", "-q", "origin")
	if got := w.scan(); slices.ContainsFunc(got, func(r review.Summary) bool { return r.Branch == "main" }) {
		t.Fatalf("Reviews = %+v, want a docs change on main to clear", got)
	}
	if !w.passed("refs/heads/main", settled) {
		t.Fatal("the settled head is no pass")
	}
	w.othersPush(".github/workflows/x.yml")
	w.git(w.repo, "fetch", "-q", "origin")
	got := w.scan()
	i := slices.IndexFunc(got, func(r review.Summary) bool { return r.Branch == "main" })
	if i < 0 || got[i].Base != settled || got[i].Commits != 1 {
		t.Fatalf("Reviews = %+v, want main's card measured from %s, one commit", got, settled[:7])
	}
}

// The read of a card whose head the clone lacks says to fetch first, as
// its card does, on the desk and the phone alike.
func TestTheReadOfALackedHeadSaysFetchFirst(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	w.othersPush(".github/workflows/x.yml")
	head := w.git(filepath.Dir(w.repo), "--git-dir", w.remote, "rev-parse", "main")
	if got := w.scan(); !slices.ContainsFunc(got, func(r review.Summary) bool { return r.Branch == "main" && r.Head == head }) {
		t.Fatalf("control: Reviews = %+v", got)
	}
	res := w.reviewAct(proto.ReviewPrefix, proto.ReviewAct{Head: head, Dir: w.repo, Branch: "main"})
	if !strings.HasPrefix(res.Err, "fetch first") {
		t.Fatalf("the read: %+v, want fetch first", res)
	}
}
