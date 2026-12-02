package mux_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// TestRestorePocketAfterACrash: a service that dies while the phone holds
// a window leaves the mark; the next start gives it all back from it.
func TestRestorePocketAfterACrash(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // the test's own server
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	in := tmuxtest.Control(t, server, "work")
	if _, err := io.WriteString(in, "refresh-client -C 200x50\n"); err != nil {
		t.Fatal(err)
	}
	size := func() string { return tmux("display-message", "-p", "-t", "work", "#{window_width}x#{window_height}") }
	for end := time.Now().Add(2 * time.Second); size() != "200x50"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no desk size")
		}
	}
	agent := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	tmux("split-window", "-h", "-t", agent, "cat")
	state := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_width}x#{window_height} #{window_zoomed_flag} #{pane_id} #{window_layout} [#{window-status-format}]")
	}
	before := state()

	c, err := panestream.Open(context.Background(), server, agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := panestream.NewSizer().Take(t.Context(), c, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	c.Close()

	m := mux.Tmux{Server: server}
	windows, err := m.PocketWindows()
	if err != nil || len(windows) != 1 {
		t.Fatalf("marked windows %v, %v; want the one taken", windows, err)
	}
	if err := m.RestorePocket(windows[0].Window, windows[0].Mark); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(2 * time.Second); state() != before; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("after the restore %q, want %q", state(), before)
		}
	}
	if got := tmux("show-options", "-wqv", "-t", "work", mux.PocketMark); got != "" {
		t.Fatalf("mark %q left", got)
	}
}
