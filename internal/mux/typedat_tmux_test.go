package mux_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// TestTypedAtSkipsAControlClient: a pane stream's control client runs
// commands, and tmux counts them as its activity; no builder typed.
func TestTypedAtSkipsAControlClient(t *testing.T) {
	server := tmuxtest.Server(t)
	out, err := exec.Command("tmux", "-L", server, "-f", os.DevNull, "new-session", "-d", "-P", "-F", "#{pane_id}", "cat").Output() //nolint:gosec // test argv
	if err != nil {
		t.Fatal(err)
	}
	pane := strings.TrimSpace(string(out))
	tmuxtest.Control(t, server, pane, "-f", "ignore-size")
	if got := (mux.Tmux{}).TypedAt(mux.OnServer(pane, server)); !got.IsZero() {
		t.Fatalf("TypedAt = %v, want zero: only a control client is on the pane", got)
	}
}

// TestAPersonsControlModeTerminalCounts: tmux -CC on a terminal's tty
// (iTerm2's integration) is a person who types on the pane.
func TestAPersonsControlModeTerminalCounts(t *testing.T) {
	server := tmuxtest.Server(t)
	out, err := exec.Command("tmux", "-L", server, "-f", os.DevNull, "new-session", "-d", "-P", "-F", "#{pane_id}", "cat").Output() //nolint:gosec // test argv
	if err != nil {
		t.Fatal(err)
	}
	pane := strings.TrimSpace(string(out))
	tmuxtest.Control(t, server, pane, "-f", "ignore-size")
	tmuxtest.ControlTerminal(t, server, pane)
	if got := (mux.Tmux{}).TypedAt(mux.OnServer(pane, server)); got.IsZero() {
		t.Fatal("TypedAt is zero: a person's control-mode terminal is on the pane")
	}
}
