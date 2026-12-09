package service

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// worktreeSession adds a worktree of w.repo on a new branch from main, and
// a session in pane whose pane sits in it.
func (w *scanWorld) worktreeSession(pane, name, branch string) string {
	w.t.Helper()
	wt := filepath.Join(filepath.Dir(w.repo), branch)
	w.git(w.repo, "worktree", "add", "-q", "-b", branch, wt, "main")
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: name, Pane: pane, Cwd: wt})
	w.s.mu.Unlock()
	return wt
}

func readyOn(sums []review.Summary, pane string) []string {
	var out []string
	for _, r := range sums {
		if r.State == "ready" && r.Pane == pane {
			out = append(out, r.Branch)
		}
	}
	slices.Sort(out)
	return out
}

// #658: one clone, a session in the main checkout and one in each of two
// worktrees. Each worktree session pushes its branch. Each session's list
// holds its own branch alone: a branch of another worktree is a local
// branch of the shared clone, not the work of the main checkout's session.
func TestEachWorktreeSessionSeesOnlyItsBranch(t *testing.T) {
	w := newScanWorld(t, "main") // m0 in %0, in the main checkout on feat
	a := w.worktreeSession("%1", "wa", "wt-a")
	b := w.worktreeSession("%2", "wb", "wt-b")
	aHead := w.commitIn(a, "a.txt")
	w.git(a, "push", "-q", "--no-verify", "origin", "wt-a")
	w.pushedBy("%1", a, "wt-a", aHead)
	bHead := w.commitIn(b, "b.txt")
	w.git(b, "push", "-q", "--no-verify", "origin", "wt-b")
	w.pushedBy("%2", b, "wt-b", bHead)

	// a worktree whose session ended, and one pushed from a plain shell:
	// no session of the list made them
	c := w.worktreeSession("%3", "wc", "wt-c")
	cHead := w.commitIn(c, "c.txt")
	w.git(c, "push", "-q", "--no-verify", "origin", "wt-c")
	w.pushedBy("%3", c, "wt-c", cHead)
	d := filepath.Join(filepath.Dir(w.repo), "wt-d")
	w.git(w.repo, "worktree", "add", "-q", "-b", "wt-d", d, "main")
	w.commitIn(d, "d.txt")
	w.git(d, "push", "-q", "--no-verify", "origin", "wt-d")
	w.s.mu.Lock()
	w.s.cur.Sessions = slices.DeleteFunc(w.s.cur.Sessions, func(x sample.Session) bool { return x.Pane == "%3" })
	w.s.mu.Unlock()

	got := w.scan()
	if on := readyOn(got, "%0"); len(on) != 0 {
		t.Errorf("the main checkout's session lists %v, want none: %+v", on, got)
	}
	if on := readyOn(got, "%1"); !slices.Equal(on, []string{"wt-a"}) {
		t.Errorf("%%1 lists %v, want [wt-a]", on)
	}
	if on := readyOn(got, "%2"); !slices.Equal(on, []string{"wt-b"}) {
		t.Errorf("%%2 lists %v, want [wt-b]", on)
	}
}

// #658: a pushed branch that shares no history with main has no change to
// review against it: no line says it is ready, and none counts as ready.
func TestAnOrphanBranchIsNotReady(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "checkout", "-q", "--orphan", "lonely")
	w.git(w.repo, "rm", "-rfq", ".")
	w.commitIn(w.repo, "other.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "lonely")
	w.pushedBy("%0", w.repo, "lonely", w.git(w.repo, "rev-parse", "HEAD"))
	for _, r := range w.scan() {
		if r.Branch == "lonely" {
			t.Fatalf("the orphan branch has a line: %+v", r)
		}
	}
}

// #658: a branch whose pull request closed after another pull request
// brought its files to main has nothing left to review: no line.
func TestABranchWhoseFilesLandedHasNoLine(t *testing.T) {
	w := newScanWorld(t, "main")
	w.git(w.repo, "checkout", "-q", "-b", "closed", "main")
	w.commitIn(w.repo, "landed.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "closed")
	w.pushedBy("%0", w.repo, "closed", w.git(w.repo, "rev-parse", "HEAD"))
	if on := readyOn(w.scan(), "%0"); !slices.Contains(on, "closed") {
		t.Fatalf("before it landed, %%0 lists %v, want closed", on)
	}
	// another pull request squashes the same file onto main
	w.git(w.repo, "checkout", "-q", "main")
	w.commitIn(w.repo, "landed.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.git(w.repo, "checkout", "-q", "closed")
	for _, r := range w.scan() {
		if r.Branch == "closed" {
			t.Fatalf("the landed branch has a line: %+v", r)
		}
	}
}
