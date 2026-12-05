package service

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/transport"
)

// pushOver asks s about a push as a hook whose process is pid, as the
// kernel names it, and is why the push waits.
func pushOver(t *testing.T, s *Service, pid int, ask proto.PushAsk) string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x, y := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(y), pid) //nolint:errcheck // ends with the test
	c := transport.NewConn(x)
	defer c.Close()
	next(t, c, proto.KindHello)
	go func() { _ = c.Send(proto.KindPush, "", ask) }()
	var r proto.PushReply
	if err := json.Unmarshal(next(t, c, proto.KindPush).Body, &r); err != nil {
		t.Fatal(err)
	}
	return r.Why
}

// askOf is the push of local to branch from w's checkout.
func (w *scanWorld) askOf(branch, local string) proto.PushAsk {
	before := w.git(w.repo, "ls-remote", "origin", "refs/heads/"+branch)
	remote := strings.Repeat("0", 40)
	if f := strings.Fields(before); len(f) > 0 {
		remote = f[0]
	}
	return proto.PushAsk{Dir: w.repo, Remote: "origin", URL: w.remote,
		Refs: "refs/heads/" + branch + " " + local + " refs/heads/" + branch + " " + remote + "\n"}
}

// A sandbox numbers its processes apart, but the kernel gives the service
// the hook's pid as the host sees it: its parents lead to the pane, and
// the push is that pane's session's. Nothing the hook sends names a pane.
func TestASandboxPidIsTheHostPid(t *testing.T) {
	w := newScanWorld(t, "main")
	parents := map[int]int{9001: 9000, 9000: testPanePID("%0")}
	w.s.PeerPane = func(pid int) string {
		w.s.mu.Lock()
		panes := w.s.cur.Panes
		w.s.mu.Unlock()
		return paneOfPID(pid, func(p int) (int, bool) { q, ok := parents[p]; return q, ok }, panes)
	}
	head := w.commit("notes.txt")
	if why := pushOver(t, w.s, 9001, w.askOf("feat", head)); why != "" {
		t.Fatalf("a work branch push waits: %s", why)
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	ps = slices.DeleteFunc(ps, func(p review.PushRecord) bool { return p.Head == "" }) // the world's own record
	want := review.Owner{Pane: "%0", PID: testPanePID("%0"), Start: 1}
	if len(ps) != 1 || ps[0].Owner != want || ps[0].Dir != realPath(w.repo) || ps[0].Branch != "feat" || ps[0].Head != head || ps[0].Held {
		t.Fatalf("pushes %+v, want one of %%0 from %s on feat at %s", ps, w.repo, head[:7])
	}
}

// A push the gate holds is recorded as held, with its head; a push from
// a process in no session's pane is recorded with no owner.
func TestTheServiceRecordsAHeldPush(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	why := pushOver(t, w.s, 4242, w.askOf("main", head))
	if want := "push waits: review waits in NEEDS YOU · why: ci · head " + head[:7]; why != want {
		t.Fatalf("got %q, want %q", why, want)
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	ps = slices.DeleteFunc(ps, func(p review.PushRecord) bool { return p.Head == "" })
	if len(ps) != 1 || ps[0].Owner != (review.Owner{}) || ps[0].Branch != "main" || ps[0].Head != head || !ps[0].Held {
		t.Fatalf("pushes %+v, want one held, of no owner", ps)
	}
}

// Hostile: a match plants a repository in the temp folder or in the
// service's state folder, whose config runs a command over ssh. The
// service asks a remote from a folder of its own, and git finds no
// repository there or above it: nothing of the planted config runs.
func TestRemoteGitReadsNoPlantedRepo(t *testing.T) {
	tmp, state := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(state, "state.json")
	if _, err := s.reviewRecords(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	for _, dir := range []string{tmp, state} {
		for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "config", "core.sshCommand", "touch " + marker + "; false"}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { //nolint:gosec // the test's own git
				t.Fatalf("git %q: %v\n%s", args, err, out)
			}
		}
	}
	_, _ = review.AskRemote(t.Context(), s.remoteGit(), "", "origin", "ssh://git@example.invalid/remote.git")
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the planted repository's core.sshCommand ran as the service")
	}
}

// Hostile: an agent's process asks the service about the head another
// session pushed, without pushing it. The card stays with the session
// that pushed it first.
func TestALaterAskOfTheSameHeadMovesNoCard(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m1", Pane: "%1", Cwd: t.TempDir()})
	w.s.mu.Unlock()
	onTestServer(w.s)
	panes := map[int]string{100: "%0", 101: "%1"}
	w.s.PeerPane = func(pid int) string { return panes[pid] }
	head := w.commit("docs/a.md")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	for _, pid := range []int{100, 101} {
		if why := pushOver(t, w.s, pid, w.askOf("feat", head)); why != "" {
			t.Fatalf("pid %d: %q", pid, why)
		}
	}
	w.s.scanReviews(t.Context())
	if card, ok := review.CardOf(w.s.State().Reviews, "%0", "m0"); !ok || card.Head != head {
		t.Fatalf("reviews %+v, want feat's card on %%0, which pushed it first", w.s.State().Reviews)
	}
}

// Hostile: the agent names the remote's URL. A local path, a file:// URL
// or a remote helper's URL is refused, and nothing it would run runs:
// not the upload-pack of a repository the agent made, nor a helper on
// the PATH.
func TestRemoteGitAsksOnlyRealTransports(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	if _, err := s.reviewRecords(); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	for _, name := range []string{"git-remote-planted", "git-upload-pack"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a test's own program
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	for _, url := range []string{repo, "file://" + repo, "planted::" + repo, "ext::sh -c touch% " + marker} {
		if _, err := review.AskRemote(t.Context(), s.remoteGit(), "", "origin", url); err == nil {
			t.Errorf("ls-remote of %s succeeded, want a refusal", url)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("ls-remote of %s ran a program", url)
			_ = os.Remove(marker)
		}
	}
}

// Hostile: a process asks with lines whose shas are no shas. Each push to
// the default branch waits with a plain sentence that quotes none of the
// line, and the service answers the next ask.
func TestAMalformedLineWaitsAndCrashesNothing(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	w.git(w.repo, "checkout", "-q", "main")
	remote := w.git(w.repo, "rev-parse", "origin/main")
	w.commit(".github/workflows/x.yml")
	head := w.git(w.repo, "rev-parse", "HEAD")
	for _, line := range []string{
		"refs/heads/main @ refs/heads/main " + remote,
		"refs/heads/main x refs/heads/main " + remote,
		"refs/heads/main " + head + " refs/heads/main @<script>",
		"refs/heads/main " + head[:12] + " refs/heads/main " + remote,
	} {
		ask := proto.PushAsk{Dir: w.repo, Remote: "origin", URL: w.remote, Refs: line + "\n"}
		why := pushOver(t, w.s, 4242, ask)
		if want := "push waits: a line of the push is malformed · push again with git"; why != want {
			t.Fatalf("%q: got %q, want %q", line, why, want)
		}
	}
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); !strings.HasSuffix(why, "· head "+head[:7]) {
		t.Fatalf("a good push after them: %q", why)
	}
}

// A request that stops the service's code on an error closes only its own
// connection: the log says so in one line that holds nothing it sent, and
// the next connection is answered.
func TestAPanickingRequestLeavesTheServiceAnswering(t *testing.T) {
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	var log strings.Builder
	s.reviewLog = &log
	s.cur.Sessions = []sample.Session{{Name: "m0", Pane: "%0", Cwd: t.TempDir()}}
	s.ReviewGit = func(context.Context, string, ...string) ([]byte, error) { panic("secret-in-request") }
	ask := proto.PushAsk{Dir: t.TempDir(), Remote: "origin", URL: "ssh://example.invalid/r.git",
		Refs: "refs/heads/main " + strings.Repeat("a", 40) + " refs/heads/main " + strings.Repeat("0", 40) + "\n"}
	s.procCwd = func(int) (string, bool) { return ask.Dir, true }
	x, y := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- s.HandlePeer(t.Context(), transport.NewConn(y), 4242) }()
	c := transport.NewConn(x)
	next(t, c, proto.KindHello)
	go func() { _ = c.Send(proto.KindPush, "", ask) }()
	if env, err := c.Recv(); err == nil {
		t.Fatalf("got %s, want the connection closed", env.Kind)
	}
	c.Close()
	if err := <-done; err == nil {
		t.Fatal("HandlePeer returned no error")
	}
	if got := log.String(); strings.Count(got, "\n") != 1 || strings.Contains(got, "secret") || strings.Contains(got, ask.Dir) {
		t.Fatalf("log %q, want one line with nothing of the request", got)
	}
	s.ReviewGit = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("no git") }
	if why := pushOver(t, s, 4242, ask); why == "" {
		t.Fatal("the next ask went, want it answered with a wait")
	}
}

// inFolder is a process working in dir, until the test ends.
func inFolder(t *testing.T, dir string) int {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

// Hostile: a process working in another folder names a match's checkout
// and the head of its held push. Nothing is recorded, so the card stays
// the match's; its line to the default branch waits with a sentence that
// names no session, and a work branch goes.
func TestAnAskFromAnotherFolderClaimsNothing(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	if why := pushOver(t, w.s, 4242, w.askOf("main", head)); why == "" {
		t.Fatal("the match's held push went")
	}
	before, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	w.s.procCwd = nil // the kernel's word
	pid := inFolder(t, t.TempDir())
	why := pushOver(t, w.s, pid, w.askOf("main", head))
	if why == "" || strings.Contains(why, "m0") || strings.Contains(why, "%0") || strings.Contains(why, "NEEDS YOU") {
		t.Fatalf("the default branch line from another folder: %q, want a plain wait", why)
	}
	if why := pushOver(t, w.s, pid, w.askOf("feat", head)); why != "" {
		t.Fatalf("a work branch from another folder waits: %s", why)
	}
	after, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("pushes %+v, want them unchanged: %+v", after, before)
	}
}

// A caller speaks for a checkout from its top or a folder within it, by
// either side of a link; never from a folder beside it whose name starts
// alike.
func TestCallerInTheCheckout(t *testing.T) {
	root := t.TempDir()
	repo, beside, link := filepath.Join(root, "repo"), filepath.Join(root, "repo2"), filepath.Join(root, "link")
	for _, d := range []string{filepath.Join(repo, "sub"), beside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	s := New(config.Default(), nil, nil)
	for cwd, want := range map[string]bool{repo: true, filepath.Join(repo, "sub"): true, filepath.Join(link, "sub"): true, beside: false, root: false, "": false} {
		s.procCwd = func(int) (string, bool) { return cwd, cwd != "" }
		if got := s.callerIn(4242, link); got != want {
			t.Errorf("a caller in %q: %v, want %v", cwd, got, want)
		}
	}
	if s.callerIn(0, repo) {
		t.Error("a caller the kernel did not name speaks for the checkout")
	}
}

// A checkout no session lists (a clone in another folder, a repository
// nested in the match's, one beside a start folder that is no repository):
// its work branch goes, unjudged and unrecorded; its default branch waits.
func TestAWorkBranchFromAnUnlistedFolderGoes(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	start := t.TempDir() // no repository
	clone := filepath.Join(t.TempDir(), "clone")
	w.git(filepath.Dir(clone), "clone", "-q", w.remote, clone)
	nested := filepath.Join(w.repo, "vendor", "lib")
	w.git(w.repo, "init", "-q", nested)
	beside := filepath.Join(start, "tool")
	w.git(start, "clone", "-q", w.remote, beside)
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m1", Pane: "%1", Cwd: start})
	w.s.mu.Unlock()
	head := w.git(clone, "rev-parse", "HEAD")
	before, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{clone, nested, beside} {
		w.s.procCwd = func(int) (string, bool) { return dir, true }
		line := func(b string) proto.PushAsk {
			return proto.PushAsk{Dir: dir, Remote: "origin", URL: w.remote,
				Refs: "refs/heads/" + b + " " + head + " refs/heads/" + b + " " + strings.Repeat("0", 40) + "\n"}
		}
		if why := pushOver(t, w.s, 4242, line("feat")); why != "" {
			t.Errorf("a work branch from %s waits: %s", dir, why)
		}
		if why := pushOver(t, w.s, 4242, line("main")); !strings.Contains(why, "no match") {
			t.Errorf("the default branch from %s: %q, want it to wait", dir, why)
		}
	}
	if after, _ := kept(w.s); !reflect.DeepEqual(before, after) {
		t.Fatalf("pushes %+v, want them unchanged", after)
	}
}

// Hostile: the agent commits a workflow change to main, then writes a
// loose object under the name of the commit's tree that holds only a
// README change. The judgment reads a damaged object, not the README
// change: the push waits.
func TestADamagedObjectMakesThePushWait(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "-b", "side", "main")
	harmless := w.commit("README.md")
	w.git(w.repo, "checkout", "-q", "main")
	w.git(w.repo, "branch", "-q", "-D", "side")
	head := w.commit(".github/workflows/x.yml")
	cmd := exec.Command("git", "cat-file", "tree", harmless+"^{tree}")
	cmd.Dir = w.repo
	fake, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	tree := w.git(w.repo, "rev-parse", head+"^{tree}")
	loose := filepath.Join(w.repo, ".git", "objects", tree[:2], tree[2:])
	if err := os.Remove(loose); err != nil {
		t.Fatal(err)
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	fmt.Fprintf(zw, "tree %d\x00%s", len(fake), fake)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loose, z.Bytes(), 0o444); err != nil {
		t.Fatal(err)
	}
	w.s.PeerPane = func(int) string { return "%0" }
	why := pushOver(t, w.s, 4242, w.askOf("main", head))
	if !strings.Contains(why, "damaged object") {
		t.Fatalf("the push says %q, want it to wait on a damaged object", why)
	}
}

// Hostile: the agent of session m1, started in its own clone, works in
// m0's checkout and pushes from there. Its push gets its verdict, but
// nothing is recorded under m1: m0's card stays m0's. m0's own push from
// a worktree of its repository is recorded.
func TestAPushFromAnotherSessionsCheckoutIsNotRecorded(t *testing.T) {
	w := newScanWorld(t, "main")
	other := filepath.Join(t.TempDir(), "other")
	w.git(filepath.Dir(other), "clone", "-q", w.remote, other)
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m1", Pane: "%1", Cwd: other})
	w.s.mu.Unlock()
	onTestServer(w.s)
	head := w.commit("notes.txt")
	w.s.PeerPane = func(int) string { return "%1" }
	if why := pushOver(t, w.s, 4242, w.askOf("feat", head)); why != "" {
		t.Fatalf("m1's work branch push waits: %s", why)
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Owner.Pane == "%1" }) {
		t.Fatalf("pushes %+v: m1 took a push in m0's checkout", ps)
	}

	wt := filepath.Join(t.TempDir(), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "side", wt)
	w.s.procCwd = func(int) (string, bool) { return wt, true }
	w.s.PeerPane = func(int) string { return "%0" }
	side := w.git(wt, "rev-parse", "HEAD")
	if why := pushOver(t, w.s, 4242, proto.PushAsk{Dir: wt, Remote: "origin", URL: w.remote,
		Refs: "refs/heads/side " + side + " refs/heads/side " + strings.Repeat("0", 40) + "\n"}); why != "" {
		t.Fatalf("m0's push from its worktree waits: %s", why)
	}
	if ps, _ = kept(w.s); !slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Owner.Pane == "%0" && p.Dir == realPath(wt) }) {
		t.Fatalf("pushes %+v, want m0's push from its worktree", ps)
	}
}

// Hostile: another live session's folder cannot be read, or names none.
// Nothing tells that it is not the checkout m0 pushes from: m0's push from
// a worktree is not recorded.
func TestAnUnreadableSessionFolderRecordsNothing(t *testing.T) {
	for name, cwd := range map[string]func(t *testing.T) string{
		"unreadable": func(t *testing.T) string {
			d := filepath.Join(t.TempDir(), "locked")
			if err := os.MkdirAll(filepath.Join(d, "inner"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(d, 0o700) })
			return filepath.Join(d, "inner")
		},
		"none": func(*testing.T) string { return "" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t, "main")
			wt := filepath.Join(t.TempDir(), "wt")
			w.git(w.repo, "worktree", "add", "-q", "-b", "side", wt)
			w.s.mu.Lock()
			w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m2", Pane: "%2", Cwd: cwd(t)})
			w.s.mu.Unlock()
			onTestServer(w.s)
			w.s.procCwd = func(int) (string, bool) { return wt, true }
			w.s.PeerPane = func(int) string { return "%0" }
			side := w.git(wt, "rev-parse", "HEAD")
			_ = pushOver(t, w.s, 4242, proto.PushAsk{Dir: wt, Remote: "origin", URL: w.remote,
				Refs: "refs/heads/side " + side + " refs/heads/side " + strings.Repeat("0", 40) + "\n"})
			if ps, _ := kept(w.s); slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == wt }) {
				t.Fatalf("pushes %+v, want none from the worktree", ps)
			}
		})
	}
}

// Hostile: m0 pushed from a worktree once; since, session m1 started
// there. m0's old record lets it record no new push there.
func TestAnOldRecordGivesNoCheckoutAnotherSessionStartedIn(t *testing.T) {
	w := newScanWorld(t, "main")
	wt := filepath.Join(t.TempDir(), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "side", wt)
	w.s.procCwd = func(int) (string, bool) { return wt, true }
	w.s.PeerPane = func(int) string { return "%0" }
	ask := func(head string) {
		_ = pushOver(t, w.s, 4242, proto.PushAsk{Dir: wt, Remote: "origin", URL: w.remote,
			Refs: "refs/heads/side " + head + " refs/heads/side " + strings.Repeat("0", 40) + "\n"})
	}
	ask(w.git(wt, "rev-parse", "HEAD"))
	if ps, _ := kept(w.s); !slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == realPath(wt) && p.Owner.Pane == "%0" }) {
		t.Fatalf("pushes %+v, want m0's first push from the worktree", ps)
	}
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m1", Pane: "%1", Cwd: wt})
	w.s.mu.Unlock()
	onTestServer(w.s)
	w.s.procCwd = func(int) (string, bool) { return wt, true }
	if err := os.WriteFile(filepath.Join(wt, "n.txt"), []byte("n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.git(wt, "add", "n.txt")
	w.git(wt, "commit", "-q", "-m", "n")
	head := w.git(wt, "rev-parse", "HEAD")
	ask(head)
	if ps, _ := kept(w.s); slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Head == head && p.Owner.Pane == "%0" }) {
		t.Fatalf("pushes %+v: m0 took a push in m1's checkout", ps)
	}
}

// A push that waits lands none of its lines: what the service keeps of
// the remote shows none of them.
func TestAPushThatWaitsAddsNoBranchToTheRemote(t *testing.T) {
	w := mainWorld(t)
	w.s.PeerPane = func(int) string { return "%0" }
	feat := w.commit("notes.txt")
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	ask := w.askOf("main", head)
	ask.Refs += "refs/heads/feat " + feat + " refs/heads/feat " + strings.Repeat("0", 40) + "\n"
	if why := pushOver(t, w.s, 4242, ask); why == "" {
		t.Fatal("the push went")
	}
	w.s.remotes.mu.Lock()
	got := w.s.remotes.by[w.remote].view.Heads["feat"]
	w.s.remotes.mu.Unlock()
	if got != "" {
		t.Fatalf("the remote's kept answer has feat at %s from a push that waits", got[:7])
	}
}

// Hostile: session m3's checkout a has a .git file naming the git folder
// of b, which another session works in, or a push was recorded from.
// Both read as one repository; m3's push from a is not recorded. While
// b is known to no one, a's push is m3's.
func TestACheckoutOnAnotherCheckoutsGitFolderRecordsNothing(t *testing.T) {
	for how, mine := range map[string]bool{"live session": false, "recorded push": false, "b not known": true} {
		t.Run(how, func(t *testing.T) {
			w := newScanWorld(t, "main")
			root := t.TempDir()
			b, a := filepath.Join(root, "b"), filepath.Join(root, "a")
			sep := filepath.Join(a, "g")
			if err := os.MkdirAll(a, 0o755); err != nil {
				t.Fatal(err)
			}
			w.git(root, "clone", "-q", "--separate-git-dir", sep, w.remote, b)
			if err := os.WriteFile(filepath.Join(a, ".git"), []byte("gitdir: "+sep+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			w.s.mu.Lock()
			w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m3", Pane: "%3", Cwd: a})
			if how == "live session" {
				w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m1", Pane: "%1", Cwd: b})
			}
			w.s.mu.Unlock()
			onTestServer(w.s)
			if how == "recorded push" {
				if err := recordPushTo(w.s, withDir(pushBy("%1"), b, "main")); err != nil {
					t.Fatal(err)
				}
			}
			w.s.procCwd = func(int) (string, bool) { return a, true }
			w.s.PeerPane = func(int) string { return "%3" }
			head := w.git(b, "rev-parse", "HEAD")
			why := pushOver(t, w.s, 4242, proto.PushAsk{Dir: a, Remote: "origin", URL: w.remote,
				Refs: "refs/heads/side " + head + " refs/heads/side " + strings.Repeat("0", 40) + "\n"})
			if why != "" {
				t.Fatalf("m3's work branch push waits: %s", why)
			}
			ps, _ := kept(w.s)
			if got := slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == realPath(a) && p.Owner.Pane == "%3" }); got != mine {
				t.Fatalf("m3's push recorded: %v, want %v (pushes %+v)", got, mine, ps)
			}
		})
	}
}

// Another live session works in a partial clone elsewhere, which the
// reader refuses. It owns its own folder only: m0's push from a worktree
// of its repository is still recorded. One that works inside that
// worktree, refused too, takes it.
func TestARefusedSessionFolderOwnsOnlyItsPath(t *testing.T) {
	for where, mine := range map[string]bool{"elsewhere": true, "inside the worktree": false} {
		t.Run(where, func(t *testing.T) {
			w := newScanWorld(t, "main")
			wt := filepath.Join(t.TempDir(), "wt")
			w.git(w.repo, "worktree", "add", "-q", "-b", "side", wt)
			partial := filepath.Join(t.TempDir(), "partial")
			if !mine {
				partial = filepath.Join(wt, "partial")
			}
			w.git(filepath.Dir(partial), "init", "-q", partial)
			w.git(partial, "config", "extensions.partialclone", "origin")
			w.s.mu.Lock()
			w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "m2", Pane: "%2", Cwd: partial})
			w.s.mu.Unlock()
			onTestServer(w.s)
			w.s.procCwd = func(int) (string, bool) { return wt, true }
			w.s.PeerPane = func(int) string { return "%0" }
			side := w.git(wt, "rev-parse", "HEAD")
			_ = pushOver(t, w.s, 4242, proto.PushAsk{Dir: wt, Remote: "origin", URL: w.remote,
				Refs: "refs/heads/side " + side + " refs/heads/side " + strings.Repeat("0", 40) + "\n"})
			ps, _ := kept(w.s)
			if got := slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == realPath(wt) && p.Owner.Pane == "%0" }); got != mine {
				t.Fatalf("m0's push from its worktree recorded: %v, want %v (pushes %+v)", got, mine, ps)
			}
		})
	}
}

// A checkout reached through a link, as a Mac's /var is /private/var: git
// names it by its real path, the session and the hook by the link. The
// push is the session's all the same, recorded under the real path, and
// its card is the session's.
func TestAPushThroughALinkedFolderIsTheSessions(t *testing.T) {
	w := newScanWorld(t, "main")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(w.repo), link); err != nil {
		t.Fatal(err)
	}
	real := realPath(w.repo)
	w.repo = filepath.Join(link, "repo")
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "m0", Pane: "%0", Cwd: w.repo}}
	w.s.mu.Unlock()
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	ps = slices.DeleteFunc(ps, func(p review.PushRecord) bool { return p.Head != head })
	if len(ps) != 1 || ps[0].Dir != real || ps[0].Owner != pushBy("%0") || !ps[0].Held {
		t.Fatalf("pushes %+v, want one held of %%0 from %s", ps, real)
	}
	if got := w.scan(); len(got) != 1 || got[0].State != "waits" || got[0].Session != "m0" || got[0].Dir != real {
		t.Fatalf("Reviews = %+v, want main waiting in %s for m0", got, real)
	}
}
