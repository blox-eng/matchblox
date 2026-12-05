package gitscan

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
)

// Hostile: a session's checkout names a clean filter or a file monitor.
// The live scan counts its dirty files and runs neither.
func TestScanRunsNoProgramOfTheCheckout(t *testing.T) {
	for name, plant := range map[string]func(testing.TB, string, string) string{
		"clean filter": gitreadtest.Filter,
		"fsmonitor":    gitreadtest.Fsmonitor,
	} {
		t.Run(name, func(t *testing.T) {
			root, repo := newRepo(t)
			open := filepath.Join(root, "wt", "open")
			marker := plant(t, open, "a.txt")
			s := &Scanner{Git: gitread.Run}
			r := s.Scan(context.Background(), Input{SessionCwds: []string{open}, Extra: []string{repo}})
			if gitreadtest.Ran(marker) {
				t.Fatal("the scan ran the checkout's program")
			}
			if wt := worktreeAt(r, open); wt == nil || wt.Dirty < 1 {
				t.Fatalf("the open worktree = %+v, want it dirty", wt)
			}
		})
	}
}

func worktreeAt(r Report, path string) *Worktree {
	for _, repo := range r.Repos {
		for i := range repo.Worktrees {
			if repo.Worktrees[i].Path == path {
				return &repo.Worktrees[i]
			}
		}
	}
	return nil
}
