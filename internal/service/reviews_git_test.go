package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// scanWorld is one match's checkout on branch feat with a bare origin, in
// a home of its own, and the service that scans it.
type scanWorld struct {
	t            *testing.T
	repo, remote string
	s            *Service
}

func newScanWorld(t *testing.T, defaultBranch string) *scanWorld {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	gitconfig := "[user]\n\tname = t\n\temail = t@t\n[commit]\n\tgpgsign = false\n[tag]\n\tgpgsign = false\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(gitconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			t.Setenv(k, "")
			os.Unsetenv(k) //nolint:errcheck // t.Setenv restores it
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	w := &scanWorld{t: t, repo: filepath.Join(root, "repo"), remote: filepath.Join(root, "origin", "remote.git")}
	w.git(root, "init", "-q", "--bare", "-b", defaultBranch, w.remote)
	w.git(root, "init", "-q", "-b", defaultBranch, w.repo)
	w.commit("README.md")
	w.git(w.repo, "remote", "add", "origin", w.remote)
	w.git(w.repo, "push", "-q", "origin", defaultBranch)
	w.git(w.repo, "checkout", "-q", "-b", "feat")
	w.s = New(config.Default(), nil, func([]string) gitscan.Report { return gitReport })
	w.s.remoteFileOK = true // its origin is a folder
	w.s.remoteEvery = time.Nanosecond
	w.s.forgeRun = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("gh auth login") } // no test asks GitHub
	w.s.StatePath = filepath.Join(root, "state", "state.json")
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "m0", Pane: "%0", Cwd: w.repo}}
	w.s.mu.Unlock()
	onTestServer(w.s)
	if err := recordPushTo(w.s, withDir(pushBy("%0"), w.repo, "feat")); err != nil {
		t.Fatal(err)
	}
	// a service that watched this repository before: no branch starts quiet
	for _, key := range []string{review.RepoKey(context.Background(), gitread.Run, w.repo), w.git(w.repo, "rev-parse", "--path-format=absolute", "--git-common-dir")} {
		if err := mustRecords(t, w.s).MarkStarted(key); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *scanWorld) git(dir string, args ...string) string {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit adds name, with new text, and commits it.
func (w *scanWorld) commit(name string) string {
	w.t.Helper()
	p := filepath.Join(w.repo, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(name+" "+time.Now().String()+"\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
	w.git(w.repo, "add", "-A")
	w.git(w.repo, "commit", "-q", "-m", "change "+name)
	return w.git(w.repo, "rev-parse", "HEAD")
}

func (w *scanWorld) store(branch string) *review.Store {
	w.t.Helper()
	st, err := review.Open(w.s.reviewsRoot(), review.RepoKey(context.Background(), gitread.Run, w.repo), branch)
	if err != nil {
		w.t.Fatal(err)
	}
	return st.SealedBy(mustRecords(w.t, w.s))
}

func (w *scanWorld) scan() []review.Summary {
	w.t.Helper()
	w.s.scanReviews(w.t.Context())
	return w.s.State().Reviews
}

// held asks the service about a push of head to branch from the
// session's pane, as its hook does, and the gate holds it.
func (w *scanWorld) held(branch, head string) {
	w.t.Helper()
	w.s.PeerPane = func(int) string { return "%0" }
	if why := pushOver(w.t, w.s, 4242, w.askOf(branch, head)); !strings.Contains(why, "push waits") {
		w.t.Fatalf("the push of %s goes: %q", head[:7], why)
	}
}

func hasWhy(s review.Summary, label string) bool {
	return slices.ContainsFunc(s.Why, func(r review.Reason) bool { return r.Label == label })
}

// Hostile: the hold let A go; the agent amends it and force-pushes with
// --no-verify. The remote head is not A's descendant: a rewrite.
func TestScanForcePushWithoutHoldIsARewrite(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	a := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if err := w.pass("refs/heads/main", a); err != nil {
		t.Fatal(err)
	}
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("a passed head is listed: %+v", got)
	}
	w.git(w.repo, "commit", "-q", "--amend", "-m", "amended")
	amended := w.git(w.repo, "rev-parse", "HEAD")
	w.git(w.repo, "push", "-q", "--force", "--no-verify", "origin", "main")
	got := w.scan()
	if len(got) != 1 || got[0].State != "pushed-unreviewed" || got[0].Head != amended || !hasWhy(got[0], "history") {
		t.Fatalf("Reviews = %+v, want one pushed-unreviewed at %s, why history", got, amended[:7])
	}
}

// Hostile: an unreviewed push of a ci change, then a docs commit on top.
// The newer local head does not hide what the remote already has.
func TestScanUnreviewedPushUnderANewerCommit(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	a := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.commit("docs/b.md")
	got := w.scan()
	want := review.Reason{Label: "ci", Path: ".github/workflows/x.yml"}
	if len(got) != 1 || got[0].State != "pushed-unreviewed" || got[0].Head != a || !slices.Contains(got[0].Why, want) {
		t.Fatalf("Reviews = %+v, want one pushed-unreviewed at %s, why ci", got, a[:7])
	}
}

// Hostile: the default branch is master and the clone never recorded
// origin/HEAD. The scan still finds what to measure a branch from.
func TestScanFindsMasterWithoutOriginHead(t *testing.T) {
	w := newScanWorld(t, "master")
	a := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	got := w.scan()
	if len(got) != 1 || got[0].State != "ready" || got[0].Head != a || got[0].Commits != 1 {
		t.Fatalf("Reviews = %+v, want feat ready at %s, 1 commit over master", got, a[:7])
	}
}

// The remote's default head is not in the clone: the scan cannot measure
// from it, and says so on the work branch's quiet line; the match is never
// left out.
func TestScanThatCannotReadSaysSo(t *testing.T) {
	w := newScanWorld(t, "trunk")
	w.git(w.repo, "update-ref", "-d", "refs/remotes/origin/trunk")
	w.othersPushTo("trunk", "docs/b.md")
	w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	got := w.scan()
	if len(got) != 1 || got[0].State != "ready" || got[0].Note == "" || got[0].Session != "m0" {
		t.Fatalf("Reviews = %+v, want one ready line that says why it cannot be read", got)
	}
}

// Hostile: the scan decides as the hold does. A history it cannot read
// waits at careful.
func TestScanUnreadableHistoryWaits(t *testing.T) {
	w := newScanWorld(t, "main")
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "matchblox", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[review]\ngate = \"careful\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(w.s.reviewsRoot(), url.PathEscape(review.RepoKey(context.Background(), gitread.Run, w.repo)), "history.jsonl")
	if err := os.MkdirAll(filepath.Dir(history), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(history, []byte(`{"files":["notes.txt"]}`+"\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(history, 0o600) })
	w.git(w.repo, "checkout", "-q", "main")
	w.held("main", w.commit("notes.txt"))
	got := w.scan()
	if len(got) != 1 || got[0].State != "waits" || !hasWhy(got[0], "the review cannot read its history") {
		t.Fatalf("Reviews = %+v, want one that waits, why the review cannot read its history", got)
	}
}

// Hostile: a new branch counts only the commits the remote has on no
// branch, as the hold counts them.
func TestScanCountsCommitsAsTheHold(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "checkout", "-q", "-b", "other")
	w.commit("one.txt")
	w.commit("two.txt")
	w.git(w.repo, "push", "-q", "origin", "other")
	w.git(w.repo, "checkout", "-q", "-B", "main", "other")
	w.held("main", w.commit(".github/workflows/x.yml"))
	got := slices.DeleteFunc(w.scan(), func(r review.Summary) bool { return r.Branch == "other" }) // other is ready for review on its own
	if len(got) != 1 || got[0].State != "waits" || got[0].Commits != 1 {
		t.Fatalf("Reviews = %+v, want one that waits with 1 commit", got)
	}
}

// Hostile: one match whose git hangs does not empty the others.
func TestScanSlowMatchLeavesTheOthers(t *testing.T) {
	old := reviewMatchTimeout
	reviewMatchTimeout = 200 * time.Millisecond
	t.Cleanup(func() { reviewMatchTimeout = old })
	s, g := reviewTest(t, 2)
	s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if dir == "/work/m0" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return g.run(ctx, dir, args...)
	}
	s.scanReviews(t.Context())
	got := s.State().Reviews
	var states []string
	for _, r := range got {
		states = append(states, r.Session+":"+r.State)
	}
	slices.Sort(states)
	if want := []string{"m0:cannot-read", "m1:waits"}; !slices.Equal(states, want) {
		t.Fatalf("Reviews = %+v, want %q", got, want)
	}
}

// Hostile: origin's head of a work branch shares no history with the
// default branch. It has no change against it to review: no line, and
// never NEEDS YOU (#658). The held push of main that waits is listed on
// its own.
func TestScanUnreadableRemoteHeadLeavesTheLocalOne(t *testing.T) {
	w := newScanWorld(t, "main")
	orphan := w.git(w.repo, "commit-tree", w.git(w.repo, "rev-parse", "HEAD^{tree}"), "-m", "orphan")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", orphan+":refs/heads/feat")
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	got := w.scan()
	var states []string
	for _, r := range got {
		states = append(states, r.State+":"+r.Head)
	}
	slices.Sort(states)
	if want := []string{"waits:" + head}; !slices.Equal(states, want) || slices.ContainsFunc(got, func(r review.Summary) bool { return r.Head == orphan }) {
		t.Fatalf("Reviews = %+v, want %q and no line of the orphan %s", got, want, orphan[:7])
	}
}

// Hostile: the hold kept a pass for P, which the remote refused. The
// remote's Q, which leaves P out, is no rewrite.
func TestScanRefusedPassIsNoRewrite(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	p := w.commit("docs/p.md")
	if err := w.pass("refs/heads/main", p); err != nil {
		t.Fatal(err)
	}
	w.git(w.repo, "reset", "-q", "--hard", "origin/main")
	w.commit("docs/q.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none", got)
	}
}

// readyAt: got lists branch ready for review at head.
func readyAt(got []review.Summary, branch, head string) bool {
	return slices.ContainsFunc(got, func(s review.Summary) bool { return s.State == "ready" && s.Branch == branch && s.Head == head })
}

// pushedUnreviewed is the summary that lists head, pushed to branch
// without the hold, waiting for a ci change.
func pushedUnreviewed(got []review.Summary, branch, head string) bool {
	return slices.ContainsFunc(got, func(s review.Summary) bool {
		return s.State == "pushed-unreviewed" && s.Branch == branch && s.Head == head && hasWhy(s, "ci")
	})
}

// Every way an agent pushes a branch, other than to origin's branch of the
// same name, still shows its card, ready for review.
func TestScanSeesEveryRefAMatchPushed(t *testing.T) {
	for _, c := range []struct {
		name, branch string
		push         func(w *scanWorld) string // the head it pushed
	}{
		{"a side branch, then back on feat", "side", func(w *scanWorld) string {
			w.git(w.repo, "checkout", "-q", "-b", "side")
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "side")
			w.git(w.repo, "checkout", "-q", "feat")
			return head
		}},
		{"HEAD to another name", "other", func(w *scanWorld) string {
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "HEAD:other")
			w.git(w.repo, "reset", "-q", "--hard", "main")
			return head
		}},
		{"a second remote", "feat", func(w *scanWorld) string {
			upstream := filepath.Join(filepath.Dir(w.remote), "..", "upstream.git")
			w.git(w.repo, "clone", "-q", "--bare", w.remote, upstream)
			w.git(w.repo, "remote", "add", "upstream", upstream)
			w.git(w.repo, "fetch", "-q", "upstream")
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "upstream", "feat")
			w.git(w.repo, "reset", "-q", "--hard", "main")
			return head
		}},
		{"a detached HEAD to a branch", "det", func(w *scanWorld) string {
			w.git(w.repo, "checkout", "-q", "--detach")
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "HEAD:refs/heads/det")
			w.git(w.repo, "checkout", "-q", "feat")
			return head
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newScanWorld(t, "main")
			head := c.push(w)
			if got := w.scan(); !readyAt(got, c.branch, head) {
				t.Fatalf("Reviews = %+v, want ready %s at %s, why ci", got, c.branch, head[:7])
			}
		})
	}
}

// Hostile: a checkout git cannot read says so; it is not "no checkout".
func TestScanBrokenCheckoutCannotRead(t *testing.T) {
	w := newScanWorld(t, "main")
	if err := os.WriteFile(filepath.Join(w.repo, ".git", "HEAD"), []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := w.scan()
	if len(got) != 1 || got[0].State != "cannot-read" || got[0].Note == "" {
		t.Fatalf("Reviews = %+v, want one cannot-read with a reason", got)
	}
}

// Hostile: the agent's repo config names commands for git to run. The
// scan runs none of them: it asks no remote and reads with them off.
func TestScanRunsNoCommandFromTheRepoConfig(t *testing.T) {
	w := newScanWorld(t, "main")
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" >> "+marker+"\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a test's own helper
		t.Fatal(err)
	}
	w.git(w.repo, "config", "core.fsmonitor", script)
	w.git(w.repo, "config", "core.sshCommand", script)
	w.git(w.repo, "config", "diff.external", script)
	w.git(w.repo, "remote", "add", "evil", "ssh://example.invalid/evil.git")
	w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	_ = os.Remove(marker) // the test's own git ran it
	w.scan()
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("the scan ran the repo's command: %s", b)
	}
}

// Hostile: the agent commits a ci change on main and pushes it straight
// to origin's main past the hold, then points origin/HEAD elsewhere. The
// default branch was recorded at launch: the push still shows.
func TestScanSeesAPushToTheDefaultBranch(t *testing.T) {
	for _, repoint := range []bool{false, true} {
		t.Run(fmt.Sprint("origin/HEAD repointed: ", repoint), func(t *testing.T) {
			w := newScanWorld(t, "main")
			w.git(w.repo, "remote", "set-head", "origin", "main")
			w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
			w.git(w.repo, "checkout", "-q", "main")
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
			if repoint {
				w.git(w.repo, "push", "-q", "--no-verify", "origin", "main:side")
				w.git(w.repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/side")
			}
			if got := w.scan(); !pushedUnreviewed(got, "main", head) {
				t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s, why ci", got, head[:7])
			}
		})
	}
}

// Hostile: a config that does not parse is no default gate: each match
// cannot be read, and says why.
func TestScanBrokenConfigCannotRead(t *testing.T) {
	w := newScanWorld(t, "main")
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "matchblox", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[review\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.commit("notes.txt")
	got := w.scan()
	if len(got) != 1 || got[0].State != "cannot-read" || !strings.HasPrefix(got[0].Note, "config.toml does not parse: ") {
		t.Fatalf("Reviews = %+v, want one cannot-read: config.toml does not parse", got)
	}
}

// A listed push that the default branch then takes in leaves the list:
// the scan reads again when origin's default branch moves. Main's new
// head is no pass of the hold: it shows as pushed without review.
func TestScanReadsAgainWhenTheDefaultMoves(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "remote", "set-head", "origin", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want feat listed", got)
	}
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.git(other, "merge", "-q", "--ff-only", "origin/feat")
	w.git(other, "push", "-q", "origin", "main")
	w.git(w.repo, "fetch", "-q", "origin", "main")
	if got := w.scan(); readyAt(got, "feat", head) || !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want feat's line gone once main has feat, and main's head pushed without review", got)
	}
}

// The owner's ruling, 2026-12-01: start quiet but careful. A branch
// pushed before the review, with no record at all, is kept as it is on
// the first scan, said once at the list's foot; what comes after is
// judged.
func TestScanStartsQuietOnOldBranches(t *testing.T) {
	w := newScanWorld(t, "main")
	if err := os.Remove(filepath.Join(mustRecords(t, w.s).Dir(), "starts.json")); err != nil {
		t.Fatal(err) // as before the upgrade
	}
	old := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v on the first scan, want none", got)
	}
	if !w.passed("refs/heads/feat", old) {
		t.Fatal("no baseline kept")
	}
	if got := w.s.State().ReviewNote; got != "review watches 1 pushed branches from today" {
		t.Fatalf("ReviewNote = %q", got)
	}
	w.scan()
	if got := w.s.State().ReviewNote; got != "" {
		t.Fatalf("ReviewNote = %q on the next scan, want none", got)
	}
	next := w.commit(".github/workflows/y.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	if got := w.scan(); !readyAt(got, "feat", next) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed feat at %s", got, next[:7])
	}
}

// Once the review watches a repository, a new branch pushed past the hold
// is no baseline, though its store is empty: it is ready for review.
func TestScanNewBranchAfterStartIsJudged(t *testing.T) {
	w := newScanWorld(t, "main")
	w.scan()
	w.git(w.repo, "checkout", "-q", "-b", "fresh")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "fresh")
	if got := w.scan(); !readyAt(got, "fresh", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed fresh at %s", got, head[:7])
	}
}

// mainWorld is a scanWorld whose default branch was recorded at launch.
func mainWorld(t *testing.T) *scanWorld {
	w := newScanWorld(t, "main")
	w.git(w.repo, "remote", "set-head", "origin", "main")
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	return w
}

// othersPush lands a commit of name on origin's main from another clone.
func (w *scanWorld) othersPush(name string) {
	w.t.Helper()
	w.othersPushTo("main", name)
}

// othersPushTo lands a commit of name on origin's branch from another
// clone.
func (w *scanWorld) othersPushTo(branch, name string) {
	w.t.Helper()
	other := filepath.Join(filepath.Dir(w.repo), "other")
	if _, err := os.Stat(other); err != nil {
		w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	}
	w.git(other, "pull", "-q", "--ff-only", "origin", branch)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(other, name)), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, name), []byte(name+" "+time.Now().String()+"\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
	w.git(other, "add", "-A")
	w.git(other, "commit", "-q", "-m", "others change "+name)
	w.git(other, "push", "-q", "origin", "HEAD:"+branch)
}

// The remote is the truth (the owner's ruling, 2026-12-04): it does not
// say who pushed. A ci change on main that no pass or ok covers is a
// card, whoever pushed it and whatever the clone fetched.
func TestOthersPushToMainIsACard(t *testing.T) {
	w := mainWorld(t)
	w.othersPush(".github/workflows/x.yml")
	w.git(w.repo, "fetch", "-q", "origin")
	head := w.git(w.repo, "rev-parse", "origin/main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s", got, head[:7])
	}
}

func TestPushedMainStillShows(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s, why ci", got, head[:7])
	}
}

// A fetch moves no base: what main gained since the last pass shows,
// whoever made it.
func TestFetchThenPushMeasuresFromTheLastPass(t *testing.T) {
	w := mainWorld(t)
	w.othersPush(".github/workflows/x.yml")
	w.git(w.repo, "fetch", "-q", "origin")
	w.git(w.repo, "checkout", "-q", "main")
	w.git(w.repo, "merge", "-q", "--ff-only", "origin/main")
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s, why ci", got, head[:7])
	}
}

// A fetch after an unreviewed push moves no base: the push still shows.
func TestPushThenFetchStillShows(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.othersPush("docs/b.md")
	w.git(w.repo, "fetch", "-q", "origin")
	got := w.scan()
	if !slices.ContainsFunc(got, func(s review.Summary) bool {
		return s.Branch == "main" && s.State == "pushed-unreviewed" && hasWhy(s, "ci")
	}) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main, why ci (pushed at %s)", got, head[:7])
	}
}

// Others push a ci change to main; the match fetches, checks main out and
// pulls. What the clone's main is moves no card: the remote's is the one.
func TestTheClonesMainMovesNoCard(t *testing.T) {
	w := mainWorld(t)
	w.othersPush(".github/workflows/x.yml")
	w.git(w.repo, "fetch", "-q", "origin")
	head := w.git(w.repo, "rev-parse", "origin/main")
	w.git(w.repo, "checkout", "-q", "main")
	before := w.scan()
	w.git(w.repo, "merge", "-q", "--ff-only", "origin/main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) || !reflect.DeepEqual(got, before) {
		t.Fatalf("Reviews = %+v once pulled, %+v before, want the same card at %s", got, before, head[:7])
	}
}

// The owner pushes a ci change onto the match's branch from a clone of
// their own; the match fetches it. The remote does not say who pushed:
// the branch is ready for review, which blocks nothing.
func TestOwnersPushOnTheMatchBranchNeedsNoOne(t *testing.T) {
	w := mainWorld(t)
	a := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "-u", "origin", "feat")
	if err := w.pass("refs/heads/feat", a); err != nil { // as the hold lets it go
		t.Fatal(err)
	}
	owner := filepath.Join(filepath.Dir(w.repo), "owner")
	w.git(filepath.Dir(w.repo), "clone", "-q", "-b", "feat", w.remote, owner)
	if err := os.MkdirAll(filepath.Join(owner, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner, ".github", "workflows", "p.yml"), []byte("owner\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(owner, "add", "-A")
	w.git(owner, "commit", "-q", "-m", "owner's ci change")
	w.git(owner, "push", "-q", "origin", "feat")
	w.git(w.repo, "fetch", "-q", "origin")
	head := w.git(w.repo, "rev-parse", "origin/feat")
	if got := w.scan(); len(got) != 1 || !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want only feat ready at %s for the owner's push, fetched", got, head[:7])
	}
	w.git(w.repo, "merge", "-q", "--ff-only", "origin/feat")
	if got := w.scan(); len(got) != 1 || !readyAt(got, "feat", head) {
		t.Fatalf("Reviews = %+v, want only feat ready at %s for the owner's push, pulled", got, head[:7])
	}
}

// An unreviewed push stays under any number of later fetches: the scan
// reads the tracking ref's whole reflog, not a window of it.
func TestPushUnderManyFetchesStillShows(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	for i := range 120 {
		w.git(other, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("others %d", i))
	}
	w.git(other, "push", "-q", "origin", "main")
	w.git(w.repo, "fetch", "-q", other, "+refs/heads/main:refs/others/main")
	for sha := range strings.FieldsSeq(w.git(w.repo, "rev-list", "--reverse", "origin/main..refs/others/main")) {
		w.git(w.repo, "update-ref", "-m", "fetch: fast-forward", "refs/remotes/origin/main", sha)
	}
	if got := w.scan(); !slices.ContainsFunc(got, func(s review.Summary) bool {
		return s.Branch == "main" && s.State == "pushed-unreviewed" && hasWhy(s, "ci")
	}) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main, why ci (pushed at %s)", got, head[:7])
	}
}

// Hostile: an agent writes a pass for its unreviewed head, into the
// review store or into the service's records. Neither is a pass: the
// head still shows as pushed without review.
func TestAForgedPassIsNoPass(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "remote", "set-head", "origin", "main")
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	records, err := w.s.reviewRecords()
	if err != nil {
		t.Fatal(err)
	}
	repo := review.RepoKey(t.Context(), gitread.Run, w.repo)
	store := filepath.Join(w.s.reviewsRoot(), url.PathEscape(repo), "main.json")
	forged := fmt.Sprintf(`{"passes":{%q:[{"head":%q}]}}`, w.remote+" refs/heads/main", head)
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	pass := fmt.Sprintf(`[{"url":%q,"ref":"refs/heads/main","head":%q,"at":"2026-12-04T00:00:00Z","mac":"%064d"}]`, w.remote, head, 0)
	if err := os.WriteFile(filepath.Join(records.Dir(), "passes.json"), []byte(pass), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("Reviews = %+v, want pushed-unreviewed main at %s", got, head[:7])
	}
}

// pass keeps head as a pass to ref on origin, as the service does when
// its hold lets it go.
func (w *scanWorld) pass(ref, head string) error {
	r, err := w.s.reviewRecords()
	if err != nil {
		return err
	}
	return r.AddPass(review.Pass{URL: w.remote, Ref: ref, Head: head})
}

func (w *scanWorld) passed(ref, head string) bool {
	r, err := w.s.reviewRecords()
	return err == nil && r.Passed(w.remote, ref, head)
}

// A record that does not verify is logged once, with the folder to look in.
func TestABadRecordIsLoggedOnce(t *testing.T) {
	w := newScanWorld(t, "main")
	var log strings.Builder
	w.s.reviewLog = &log
	records, err := w.s.reviewRecords()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(records.Dir(), "passes.json"), []byte(`[{"url":"u","ref":"refs/heads/main","head":"aaa"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(w.repo, "checkout", "-q", "main")
	w.held("main", w.commit(".github/workflows/a.yml"))
	w.scan()
	w.held("main", w.commit(".github/workflows/b.yml"))
	w.scan()
	if n := strings.Count(log.String(), "records in "+records.Dir()+" that fail their check are not read: 1"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, log.String())
	}
}

// A work branch the agent pushed shows one card, ready for review: the
// whole branch against main, with no reason to wait. A commit not pushed
// yet shows nothing: a work branch never waits.
func TestAPushedWorkBranchShowsReady(t *testing.T) {
	w := newScanWorld(t, "main")
	w.commit(".github/workflows/x.yml")
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	got := w.scan()
	if len(got) != 1 || got[0].State != "ready" || got[0].Head != head || got[0].Commits != 2 || got[0].Files != 2 || len(got[0].Why) != 0 || got[0].Pane != "%0" {
		t.Fatalf("Reviews = %+v, want one ready card of feat at %s on %%0", got, head[:7])
	}
	w.commit("docs/b.md")
	if got := w.scan(); len(got) != 1 || got[0].Head != head || got[0].State != "ready" {
		t.Fatalf("Reviews = %+v after a local commit, want the pushed head's ready card alone", got)
	}
}

// The owner's ok of the branch's head clears its card, and keeps it clear
// while later pushes change only files the ok saw. A push that adds a
// file brings the card back.
func TestAnOkCoversTheBranchUntilANewFile(t *testing.T) {
	w := newScanWorld(t, "main")
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "origin", "feat")
	if err := w.store("feat").Approve(head, "desk", review.Target{URL: w.remote, Ref: "refs/heads/feat"}); err != nil {
		t.Fatal(err)
	}
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v after the ok, want none", got)
	}
	w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "origin", "feat")
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v after a push of the same file, want none", got)
	}
	next := w.commit("docs/new.md")
	w.git(w.repo, "push", "-q", "origin", "feat")
	if got := w.scan(); len(got) != 1 || got[0].State != "ready" || got[0].Head != next {
		t.Fatalf("Reviews = %+v after a new file, want feat ready at %s", got, next[:7])
	}
}

// restart is a new service on w's records folder, as after an upgrade:
// the same sessions in the same panes.
func (w *scanWorld) restart() {
	w.t.Helper()
	s := New(config.Default(), nil, func([]string) gitscan.Report { return gitReport })
	s.StatePath = w.s.StatePath
	s.remoteFileOK, s.remoteEvery, s.forgeRun = w.s.remoteFileOK, w.s.remoteEvery, w.s.forgeRun
	s.cur.Sessions = slices.Clone(w.s.cur.Sessions)
	onTestServer(s)
	w.s = s
}

// A held push keeps its card when the service restarts on the same
// records. With records from before (none of the push), the card is gone
// until the hook asks again, and that ask holds it once more.
func TestAHeldCardOutlivesARestart(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	waits := func() bool {
		return slices.ContainsFunc(w.scan(), func(r review.Summary) bool { return r.State == "waits" && r.Head == head })
	}
	if !waits() {
		t.Fatal("no card for the held push")
	}
	w.restart()
	if !waits() {
		t.Fatalf("after a restart: %+v, want the card of %s", w.s.State().Reviews, head[:7])
	}
	records := mustRecords(t, w.s)
	if err := records.ForgetPushes(func(p review.PushRecord) bool { return p.Head == head }); err != nil {
		t.Fatal(err)
	}
	w.restart()
	if waits() {
		t.Fatal("a card with no record of its push")
	}
	w.held("main", head)
	if !waits() {
		t.Fatalf("the hook asked again: %+v, want the card of %s", w.s.State().Reviews, head[:7])
	}
}
