package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/blox-eng/matchblox/internal/review"
)

// unreviewedMain is a main world where the match pushed a ci change to
// main without the hook, and the scan shows it.
func unreviewedMain(t *testing.T) (*scanWorld, string) {
	t.Helper()
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("control: Reviews = %+v", got)
	}
	return w, head
}

// Hostile: after the push, the agent points origin at another spelling of
// the same remote. Its first answer is no new trusted default: the card
// stays.
func TestAnAliasOfTheRemoteHidesNoCard(t *testing.T) {
	for _, alias := range []string{"/.", "/", ".git"} {
		t.Run(alias, func(t *testing.T) {
			w, head := unreviewedMain(t)
			if alias == ".git" { // the remote's folder is remote.git: its other spelling drops it
				w.git(w.repo, "remote", "set-url", "origin", w.remote[:len(w.remote)-len(".git")])
			} else {
				w.git(w.repo, "remote", "set-url", "origin", w.remote+alias)
			}
			if got := w.scan(); !pushedUnreviewed(got, "main", head) {
				t.Errorf("Reviews = %+v after origin's URL changed to an alias, want the card", got)
			}
		})
	}
}

// Hostile: the agent points origin at a remote that never answers, or
// removes it. The service still asks the remote it knew: the card stays.
func TestARemoteTheCloneDropsIsStillAsked(t *testing.T) {
	for name, drop := range map[string]func(w *scanWorld){
		"dead url": func(w *scanWorld) { w.git(w.repo, "remote", "set-url", "origin", "/nonexistent/x.git") },
		"removed":  func(w *scanWorld) { w.git(w.repo, "remote", "remove", "origin") },
	} {
		t.Run(name, func(t *testing.T) {
			w, head := unreviewedMain(t)
			drop(w)
			if got := w.scan(); !pushedUnreviewed(got, "main", head) {
				t.Errorf("Reviews = %+v, want the card", got)
			}
		})
	}
}

// A remote that answered before and now does not, with no answer kept
// (the service restarted), is a card that says the remote cannot be read:
// what it holds could hide a change pushed without review.
func TestAKnownRemoteThatStopsAnsweringSaysSo(t *testing.T) {
	w, _ := unreviewedMain(t)
	if err := os.Rename(w.remote, w.remote+".gone"); err != nil {
		t.Fatal(err)
	}
	w.restart()
	got := w.scan()
	if !slices.ContainsFunc(got, func(s review.Summary) bool {
		return s.State == "cannot-read" && s.Branch == "main" && s.Note != ""
	}) {
		t.Fatalf("Reviews = %+v, want a cannot-read card on main", got)
	}
}

// Hostile: the known remote has a change pushed without review; the agent
// points origin at another spelling of the same GitHub repository, which
// answers with a copy that still has the old head. The known URL is still
// asked: the card stays, or says the remote cannot be read; never a pass.
func TestASpellingThatAnswersOtherwiseIsNoPass(t *testing.T) {
	w := mainWorld(t)
	real, stale := filepath.Join(t.TempDir(), "real.git"), filepath.Join(t.TempDir(), "stale.git")
	w.git(w.repo, "clone", "-q", "--bare", w.remote, real)
	w.git(w.repo, "clone", "-q", "--bare", w.remote, stale)
	known, alias := "https://github.com/alice/desk.git", "git@github.com:Alice/Desk"
	reaches := map[string]string{known: real, alias: stale}
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ls-remote" {
			args = slices.Clone(args)
			for i, a := range args {
				if to, ok := reaches[a]; ok {
					args[i] = to
				}
			}
			return exec.CommandContext(ctx, "git", args...).Output() //nolint:gosec // a test's own remotes
		}
		return scanGit(ctx, dir, args...)
	}
	w.git(w.repo, "remote", "set-url", "origin", known)
	w.scan()
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", real, "main")
	if got := w.scan(); !pushedUnreviewed(got, "main", head) {
		t.Fatalf("control: Reviews = %+v", got)
	}
	w.git(w.repo, "remote", "set-url", "origin", alias)
	for range 2 {
		got := w.scan()
		if !slices.ContainsFunc(got, func(s review.Summary) bool {
			return s.Branch == "main" && (s.State == "cannot-read" || s.State == "pushed-unreviewed" && s.Head == head)
		}) {
			t.Fatalf("Reviews = %+v after origin moved to a spelling that answers otherwise, want a card on main", got)
		}
	}
}
