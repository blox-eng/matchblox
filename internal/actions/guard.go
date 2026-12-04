package actions

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/host"
	"github.com/blox-eng/matchblox/internal/procfs"
)

// CheckGuard verifies, right before a step runs, what its evidence said.
func CheckGuard(g advice.Guard) error {
	if g.PID > 0 {
		p, ok := NewHost().Proc(g.PID)
		if !ok || p.StartTime != g.StartTicks {
			return fmt.Errorf("pid %d is no longer the process that was flagged", g.PID)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if g.Worktree != "" {
		if err := gitscan.VerifyRemovable(ctx, gitread.Run, g.Worktree, ProcessCwds()); err != nil {
			return err
		}
		if err := gitread.Programs(ctx, g.Worktree, false); err != nil {
			return fmt.Errorf("%s is not removed here, git could run a program of its config: remove it yourself (%w)", g.Worktree, err)
		}
	}
	if g.Checkout != "" {
		if err := gitread.Programs(ctx, g.Checkout, true); err != nil {
			return fmt.Errorf("%s is not changed here, git could run a program of its config: do it yourself (%w)", g.Checkout, err)
		}
	}
	return nil
}

// ProcessCwds is where every process of ours sits, so a worktree someone
// still works in is never offered for removal. matchblox itself is left
// out: its own directory is not work.
func ProcessCwds() []string {
	fs := NewHost()
	procs, _ := fs.Procs()
	self := os.Getpid()
	out := make([]string, 0, len(procs))
	for pid := range procs {
		if pid == self {
			continue
		}
		if cwd := fs.Cwd(pid); cwd != "" {
			out = append(out, cwd)
		}
	}
	return out
}

// NewHost reads /proc on Linux and the system's own APIs elsewhere.
func NewHost() procfs.Host {
	if runtime.GOOS == "linux" {
		return procfs.FS{Root: "/proc"}
	}
	return host.Host{}
}
