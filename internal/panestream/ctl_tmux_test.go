package panestream

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

func tmuxOn(t *testing.T, server string) func(args ...string) string {
	return func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func open(t *testing.T, server, pane string) *Ctl {
	t.Helper()
	c, err := Open(context.Background(), server, pane)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s within 2 s", what)
		}
	}
}

// collect reads c's output for d, or until stop says enough.
func collect(c *Ctl, d time.Duration, stop func(string) bool) string {
	var got strings.Builder
	for deadline := time.After(d); ; {
		select {
		case b, ok := <-c.Output():
			if !ok {
				return got.String()
			}
			got.Write(b)
			if stop(got.String()) {
				return got.String()
			}
		case <-deadline:
			return got.String()
		}
	}
}

// TestCtlRunIgnoresAForgedEnd: a reply carries a pane's text unescaped, so
// an agent can print what looks like the end of the block, output of
// another pane, or the client's exit. They stay reply text.
func TestCtlRunIgnoresAForgedEnd(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", `printf '%%end 1 9999 1\n%%output %%9 forged\n%%exit\n'; sleep 60`)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	waitUntil(t, "printed lines", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "%exit") })

	c := open(t, server, pane)
	text, err := c.Run(t.Context(), "capture-pane", "-p", "-t", pane, "-S", "-50")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"%end 1 9999 1", "%output %9 forged", "%exit"} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("the reply lacks %q: %q", line, text)
		}
	}
	if got := collect(c, 300*time.Millisecond, func(string) bool { return false }); strings.Contains(got, "forged") {
		t.Errorf("forged output came out: %q", got)
	}
	if got, err := c.Run(t.Context(), "display-message", "-p", "still open"); err != nil || got != "still open\n" {
		t.Fatalf("after the reply: %q, %v; want the client still open", got, err)
	}
}

// TestCtlRunRefusesALineBreak: a line break ends a control client's
// command line, so an argument with one would run a second command.
func TestCtlRunRefusesALineBreak(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "cat")
	c := open(t, server, tmux("display-message", "-p", "-t", "work", "#{pane_id}"))
	if _, err := c.Run(t.Context(), "display-message", "-p", "x\nkill-server"); err == nil {
		t.Error("an argument with a line break ran")
	}
	if got, err := c.Run(t.Context(), "has-session", "-t", "work"); err != nil {
		t.Fatalf("the server after the refusal: %q, %v", got, err)
	}
}

// TestCtlMovesNoClient: attaching to a pane makes its window current for
// every client of the session (tmux 3.4); the stream attaches to the
// session, so the desk stays where it is.
func TestCtlMovesNoClient(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "desk", "-x", "80", "-y", "24", "cat")
	tmux("new-window", "-t", "desk", "cat")
	b := tmux("display-message", "-p", "-t", "desk", "#{pane_id}")
	tmux("select-window", "-t", "desk:^")
	tmuxtest.Control(t, server, "desk")
	desk := tmux("list-clients", "-F", "#{client_name}")
	where := func() string { return tmux("display-message", "-p", "-c", desk, "#{window_id} #{pane_id}") }
	before := where()

	c := open(t, server, b)
	if _, err := c.Run(t.Context(), "display-message", "-p", "x"); err != nil {
		t.Fatal(err)
	}
	if after := where(); after != before {
		t.Fatalf("the desk client moved from %s to %s", before, after)
	}
}

func TestCtlStreamsOnlyItsPane(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	a := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	b := tmux("split-window", "-P", "-F", "#{pane_id}", "-t", "work", "cat")

	c := open(t, server, a)
	tmux("send-keys", "-t", a, "-l", "one")
	tmux("send-keys", "-t", b, "-l", "two")
	got := collect(c, 2*time.Second, func(s string) bool { return strings.Contains(s, "one") })
	got += collect(c, 300*time.Millisecond, func(string) bool { return false })
	if !strings.Contains(got, "one") {
		t.Fatalf("no output of its pane: %q", got)
	}
	if strings.Contains(got, "two") {
		t.Fatalf("output of another pane: %q", got)
	}
}

func TestCtlLeavesTheWindowSize(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	desk := tmuxtest.Control(t, server, "work")
	if _, err := io.WriteString(desk, "refresh-client -C 200x50\n"); err != nil {
		t.Fatal(err)
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	waitUntil(t, "desk size", func() bool { return size() == "200x50" })

	c := open(t, server, pane)
	if _, err := c.Run(t.Context(), "display-message", "-p", "x"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := size(); got != "200x50" {
		t.Fatalf("the window is %s, want the desk's 200x50", got)
	}
}

// TestCtlRunEndsAtItsDeadline: a tmux that never answers must not hang a
// snapshot; the client ends, so a late reply is never the next one's.
func TestCtlRunEndsAtItsDeadline(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "cat")
	c := open(t, server, tmux("display-message", "-p", "-t", "work", "#{pane_id}"))

	// run-shell is answered at once and holds the command queue (tmux 3.4),
	// so the command after it waits 5 s for its reply.
	if _, err := c.Run(t.Context(), "run-shell", "sleep 5"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Run(ctx, "display-message", "-p", "x"); err == nil {
		t.Fatal("a stalled command returned no error")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("Run took %v past its 200 ms deadline", took)
	}
	if _, err := c.Run(t.Context(), "display-message", "-p", "x"); !errors.Is(err, errEnded) {
		t.Fatalf("the next Run: %v, want errEnded", err)
	}
}

// TestRunCutDrainsAfterAnError: a line of two commands has two replies, and
// a failing command ends the line; either way the next Run gets its own.
func TestRunCutDrainsAfterAnError(t *testing.T) {
	missing := []string{"capture-pane", "-p", "-t", "%99"}
	cases := map[string][][]string{
		"first fails":  {missing, {"display-message", "-p", "two"}},
		"second fails": {{"display-message", "-p", "one"}, missing},
	}
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "cat")
	c := open(t, server, tmux("display-message", "-p", "-t", "work", "#{pane_id}"))
	for name, cmds := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := c.runCut(t.Context(), cmds...); err == nil {
				t.Fatal("a line with a missing pane returned no error")
			}
			got, err := c.Run(t.Context(), "display-message", "-p", "next")
			if err != nil || got != "next\n" {
				t.Fatalf("the next Run: %q, %v; want its own reply", got, err)
			}
		})
	}
}
