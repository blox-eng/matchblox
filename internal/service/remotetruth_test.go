package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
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
