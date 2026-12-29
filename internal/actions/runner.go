// Package actions runs the steps of an action on the service host. Each
// guard is checked again just before its step: the evidence can be minutes
// old.
package actions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/proto"
)

// StepTimeout bounds every step; a git fetch over a dead network would
// otherwise hang the action forever.
const StepTimeout = 2 * time.Minute

type Runner struct {
	// Run executes one step. Nil means Exec.
	Run func(argv []string) error
	// Check verifies a pid or worktree guard. Nil checks nothing.
	Check func(advice.Guard) error
	// Idle tells if the agent in a pane is idle now. Nil means never idle.
	Idle func(pane string) bool
	// Resting tells if no turn runs in a pane: idle, or only its
	// subagents work. Nil means never.
	Resting func(pane string) bool
	// Answerable tells if the agent in a pane still waits for a typed
	// answer (not at a permission prompt). Nil means never.
	Answerable func(pane string) bool
	// Messageable reads a pane for a message: nil when agent pid is still
	// the one there and a typed line goes to it as a message. Nil means
	// never.
	Messageable func(pane string, pid int) error
	// Asking tells if the agent in a pane still waits on the question
	// tool's call id. Nil means never.
	Asking func(pane, id string) bool
	// Menu reads a pane again: nil when it shows page page (from 1) of the
	// question tool's call id. Nil means never.
	Menu func(pane, id string, page int) error
	// Stokable reads a pane again for a stoker step: nil when it may be
	// typed into. Nil means never.
	Stokable func(pane, typed string) error
	// PeerStokable is Stokable for a chain-mate's line (Guard.PeerLine): a
	// session that waits for you may take it.
	PeerStokable func(pane, typed string) error
}

// Do runs the steps in order, each after its guard. A guard that fails
// stops the action there and says why in Skipped; in an Each action it
// skips only its own step. A destructive action runs only with confirm "y".
func (r Runner) Do(ctx context.Context, a advice.Action, confirm string) proto.Result {
	if a.Destructive && confirm != "y" {
		return proto.Result{Err: "needs confirm"}
	}
	run := r.Run
	if run == nil {
		run = func(argv []string) error { return Exec(ctx, argv) }
	}
	var res proto.Result
	for i, step := range a.Steps {
		if i < len(a.Guards) {
			if err := r.guard(a.Guards[i]); err != nil {
				if !a.Each {
					res.Skipped = append(res.Skipped, err.Error())
					return res
				}
				res.Skipped = append(res.Skipped, strings.Join(step, " ")+": "+err.Error())
				continue
			}
		}
		if err := run(step); err != nil {
			res.Err = strings.Join(step, " ") + ": " + err.Error()
			return res
		}
		res.Ran = append(res.Ran, step)
	}
	return res
}

func (r Runner) guard(g advice.Guard) error {
	if g.IdlePane != "" && (r.Idle == nil || !r.Idle(g.IdlePane)) {
		return fmt.Errorf("the session in %s is no longer idle", g.IdlePane)
	}
	if g.RestPane != "" && (r.Resting == nil || !r.Resting(g.RestPane)) {
		return fmt.Errorf("the session in %s is no longer at rest", g.RestPane)
	}
	if g.AnswerPane != "" && (r.Answerable == nil || !r.Answerable(g.AnswerPane)) {
		return fmt.Errorf("the session in %s no longer waits for an answer", g.AnswerPane)
	}
	if g.MessagePane != "" {
		if r.Messageable == nil {
			return fmt.Errorf("the pane %s cannot be read", g.MessagePane)
		}
		if err := r.Messageable(g.MessagePane, g.MessagePID); err != nil {
			return err
		}
	}
	if g.AskPane != "" && (r.Asking == nil || !r.Asking(g.AskPane, g.AskID)) {
		return fmt.Errorf("the session in %s no longer waits on that question", g.AskPane)
	}
	if g.AskPane != "" && g.Page > 0 {
		if r.Menu == nil {
			return fmt.Errorf("the pane %s cannot be read", g.AskPane)
		}
		if err := r.Menu(g.AskPane, g.AskID, g.Page); err != nil {
			return err
		}
	}
	if g.StokePane != "" {
		stokable := r.Stokable
		if g.PeerLine {
			stokable = r.PeerStokable
		}
		if stokable == nil {
			return fmt.Errorf("the pane %s cannot be read", g.StokePane)
		}
		if err := stokable(g.StokePane, g.Typed); err != nil {
			return err
		}
	}
	if r.Check != nil {
		return r.Check(g)
	}
	return nil
}

// Exec runs one step without a terminal: git and ssh fail instead of
// prompting for credentials.
func Exec(ctx context.Context, argv []string) error {
	ctx, cancel := context.WithTimeout(ctx, StepTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv built by advice, never a shell string
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	var said tail
	c.Stderr = &said
	c.WaitDelay = time.Second // a helper that keeps stderr open does not hold the step
	err := c.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the program itself ended well
	}
	if words := said.line(); err != nil && words != "" {
		return fmt.Errorf("%w: %s", err, words)
	}
	return err
}

// tail keeps the end of what a program says.
type tail []byte

const tailMax = 500

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	if n := len(*t) - tailMax; n > 0 {
		*t = append((*t)[:0], (*t)[n:]...)
	}
	return len(p), nil
}

// line is the end as one line, without what a terminal reads.
func (t tail) line() string {
	plain := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x80 && r < 0xa0 {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(ansi.Strip(string(t)), ""))
	return strings.Join(strings.Fields(plain), " ")
}
