//go:build linux

package panes

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

const rawCat = "stty raw -echo; exec cat -v > " // exec: the pane runs cat once raw

// besideEnv is a matchblox window with the list pane C, which runs no
// console (sleep), and the agent pane A beside it, with a client attached.
type besideEnv struct {
	tmux       func(args ...string) string
	sock       string
	term       *os.File
	c, a       string
	cOut, aOut string
}

func newBesideEnv(t *testing.T) besideEnv {
	t.Helper()
	sock := tmuxtest.Server(t)
	e := besideEnv{sock: sock, cOut: t.TempDir() + "/c", aOut: t.TempDir() + "/a"}
	e.tmux = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	e.c = e.tmux("new-session", "-d", "-s", Home, "-x", "100", "-y", "30", "-P", "-F", "#{pane_id}", "sh", "-c", rawCat+e.cOut)
	e.tmux("set-option", "-t", e.c, HomeOption, "1")
	e.a = e.tmux("split-window", "-d", "-h", "-t", e.c, "-P", "-F", "#{pane_id}", "sh", "-c", rawCat+e.aOut)
	e.tmux("set-option", "-w", "-t", e.c, sample.ConsoleOption, e.c, ";", "set-option", "-w", "-t", e.c, sample.BesideOption, e.a)
	e.tmux(BesideKeysArgv()[1:]...)
	e.waitRaw(t, e.c)
	e.waitRaw(t, e.a)
	e.term = attach(t, sock, Home)
	waitFor(t, func() bool { return e.tmux("list-clients", "-F", "#{client_session}") == Home })
	return e
}

// waitRaw waits until pane runs cat, after its stty raw: before it the
// terminal's flow control takes ctrl+q (XON) and the pane reads nothing.
func (e besideEnv) waitRaw(t *testing.T, pane string) {
	t.Helper()
	waitFor(t, func() bool { return e.tmux("display-message", "-p", "-t", pane, "#{pane_current_command}") == "cat" })
}

func (e besideEnv) active() string {
	return e.tmux("display-message", "-p", "-t", Home+":", "#{pane_id}")
}

func (e besideEnv) press(t *testing.T, s string) {
	t.Helper()
	if _, err := e.term.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func (e besideEnv) waitActive(t *testing.T, pane string) {
	t.Helper()
	waitFor(t, func() bool { return e.active() == pane })
}

func TestCtrlQGoesToTheAgentAndBack(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux("select-pane", "-t", e.a)
	e.press(t, "\x11")
	e.waitActive(t, e.c)
	e.press(t, "\x11")
	waitFor(t, func() bool {
		b, _ := os.ReadFile(e.cOut)
		return strings.Contains(string(b), "^Q")
	})
	if e.active() != e.c {
		t.Fatalf("focus left the list for %s", e.active())
	}
}

func TestCtrlQWithNoLastPaneGoesToTheAgent(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux("kill-pane", "-t", e.a)
	e.tmux("select-pane", "-t", e.c)
	e.press(t, "\x11")
	waitFor(t, func() bool {
		b, _ := os.ReadFile(e.cOut)
		return strings.Contains(string(b), "^Q")
	})
}

func TestTheFlipKeepsTheZoom(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux("select-pane", "-t", e.a, ";", "resize-pane", "-Z", "-t", e.a)
	e.press(t, "\x11")
	e.waitActive(t, e.c)
	if z := e.tmux("display-message", "-p", "-t", Home+":", "#{window_zoomed_flag}"); z != "1" {
		t.Fatalf("window_zoomed_flag = %s, want 1", z)
	}
}

func TestCtrlQFromListSendsToMatchblox(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux("select-pane", "-t", e.c)
	e.press(t, "\x11")
	waitFor(t, func() bool {
		b, _ := os.ReadFile(e.cOut)
		return strings.Contains(string(b), "^Q")
	})
	if b, _ := os.ReadFile(e.aOut); len(b) != 0 {
		t.Fatalf("C-q was sent into the agent: %q", b)
	}
	if e.active() != e.c {
		t.Fatalf("focus left the list for %s", e.active())
	}
}

func TestTheFlipKeyTypesOutsideTheConsoleWindow(t *testing.T) {
	e := newBesideEnv(t)
	out := t.TempDir() + "/q"
	e.tmux("new-session", "-d", "-s", "kindle-web", "-x", "80", "-y", "20", "sh", "-c", rawCat+out)
	e.waitRaw(t, "=kindle-web:")
	e.tmux("switch-client", "-t", "=kindle-web")
	waitFor(t, func() bool { return e.tmux("list-clients", "-F", "#{client_session}") == "kindle-web" })
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(out)
			t.Logf("%s; kindle-web's pane read %q; client in %s; C-q binds %s", e.tmux("-V"), b,
				e.tmux("list-clients", "-F", "#{client_session}"), e.tmux("list-keys", "-T", "root", BesideKey))
		}
	})
	e.press(t, "\x11")
	waitFor(t, func() bool { b, _ := os.ReadFile(out); return string(b) == "^Q" })
}

func TestTheWayBackSelectsTheConsolePane(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux(HomeKeyArgv()[1:]...)
	e.tmux("select-pane", "-t", e.a, ";", "resize-pane", "-Z", "-t", e.a)
	e.press(t, HomeKey)
	e.waitActive(t, e.c)
	if z := e.tmux("display-message", "-p", "-t", Home+":", "#{window_zoomed_flag}"); z != "1" {
		t.Fatalf("window_zoomed_flag = %s, want 1", z)
	}
}

func TestAMarkReachesTheConsoleFromTheAgentPane(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux(MarkKeyArgv()[1:]...)
	e.tmux("select-pane", "-t", e.a)
	e.press(t, keycmd.MarkKey)
	waitFor(t, func() bool {
		b, _ := os.ReadFile(e.cOut)
		return strings.Contains(string(b), "matchblox;from=")
	})
	if b, _ := os.ReadFile(e.aOut); len(b) != 0 {
		t.Fatalf("the agent pane read %q", b)
	}
}

// installClose binds prefix x as the console's start does. list-keys
// fails on an unbound x, and says nothing.
func (e besideEnv) installClose() {
	keys, _ := exec.Command("tmux", "-L", e.sock, "-f", os.DevNull, "list-keys", "-T", "prefix", "x").Output() //nolint:gosec // test argv
	kept := e.tmux("show-option", "-gqv", CloseBeforeOption)
	e.tmux(CloseKeyArgv(CloseKeyBefore(string(keys), kept))[1:]...)
}

// bindX binds prefix x from a config line, as a builder's tmux.conf does.
func (e besideEnv) bindX(t *testing.T, line string) {
	t.Helper()
	conf := t.TempDir() + "/x.conf"
	if err := os.WriteFile(conf, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.tmux("source-file", conf)
}

// inSession gives the client a new session's pane, outside the console's.
func (e besideEnv) inSession(t *testing.T, name string) string {
	t.Helper()
	pane := e.tmux("new-session", "-d", "-s", name, "-P", "-F", "#{pane_id}", "sleep", "600")
	e.tmux("switch-client", "-t", "="+name)
	waitFor(t, func() bool { return e.tmux("list-clients", "-F", "#{client_session}") == name })
	return pane
}

// asks counts the y/n questions the client draws from now on. tmux has no
// format that says a prompt is open.
func (e besideEnv) asks() func() int {
	_, mark := drewSince(e.term, 0)
	n := 0
	return func() int {
		var s string
		s, mark = drewSince(e.term, mark)
		n += strings.Count(s, "(y/n)")
		return n
	}
}

func TestCloseKeyActsOnlyInTheConsolesWindow(t *testing.T) {
	e := newBesideEnv(t)
	e.installClose()
	e.tmux("select-pane", "-t", e.a)
	e.press(t, "\x02x") // the server runs with no config: its prefix is C-b
	waitFor(t, func() bool {
		b, _ := os.ReadFile(e.cOut)
		return strings.Contains(string(b), "matchblox;close="+e.a)
	})
	if !slices.Contains(e.panes(), e.a) {
		t.Fatalf("tmux closed the agent pane itself: %q", e.panes())
	}
	if b, _ := os.ReadFile(e.aOut); len(b) != 0 {
		t.Fatalf("the agent pane read %q", b)
	}

	other := e.inSession(t, "kindle-web")
	asks := e.asks()
	e.press(t, "\x02x")
	waitFor(t, func() bool { return asks() == 1 })
	if !slices.Contains(e.panes(), other) {
		t.Fatalf("tmux's prefix x closed the pane before its y/n: %q", e.panes())
	}
	e.press(t, "n")
	e.press(t, "\x02x") // tmux reads the keys in order: n answered the first
	waitFor(t, func() bool { return asks() == 2 })
	if !slices.Contains(e.panes(), other) {
		t.Fatalf("n closed the pane: %q", e.panes())
	}
	e.press(t, "y")
	waitFor(t, func() bool { return !slices.Contains(e.panes(), other) })
}

// TestCloseKeyInAnotherHomeWindowIsTmuxs: the console's own session can
// have other windows. Only the console's window hands the key over.
func TestCloseKeyInAnotherHomeWindowIsTmuxs(t *testing.T) {
	e := newBesideEnv(t)
	e.installClose()
	w := e.tmux("new-window", "-t", Home+":", "-P", "-F", "#{pane_id}", "sleep", "600")
	waitFor(t, func() bool { return e.active() == w })
	asks := e.asks()
	e.press(t, "\x02x")
	waitFor(t, func() bool { return asks() == 1 })
	e.press(t, "y")
	waitFor(t, func() bool { return !slices.Contains(e.panes(), w) })
	if b, _ := os.ReadFile(e.cOut); strings.Contains(string(b), "close=") {
		t.Fatalf("the console read %q", b)
	}
}

func TestCloseKeyKeepsTheBindingBefore(t *testing.T) {
	e := newBesideEnv(t)
	line := `bind-key -r -T prefix x set-option -g @closed-a 1 \; set-option -g @closed-before yes`
	e.bindX(t, line)
	e.installClose()
	e.installClose() // a second console start
	if got := e.tmux("show-option", "-gqv", CloseBeforeOption); got != line {
		t.Fatalf("kept %q, want %q", got, line)
	}
	bound := e.tmux("list-keys", "-T", "prefix", "x")
	if n := strings.Count(bound, hexKeys(keycmd.ClosePrefix)); n != 1 || !strings.HasPrefix(bound, "bind-key -r -T prefix x if-shell") {
		t.Fatalf("the binding nests or lost -r: %q", bound)
	}
	e.inSession(t, "kindle-web")
	e.press(t, "\x02x")
	waitFor(t, func() bool {
		return e.tmux("show-option", "-gqv", "@closed-a") == "1" && e.tmux("show-option", "-gqv", "@closed-before") == "yes"
	})
}

func TestCloseKeyLeavesAnUnboundXUnbound(t *testing.T) {
	e := newBesideEnv(t)
	e.tmux("unbind-key", "-T", "prefix", "x")
	e.installClose()
	e.installClose()
	if bound := e.tmux("list-keys", "-T", "prefix", "x"); strings.Contains(bound, "kill-pane") {
		t.Fatalf("an unbound x got tmux's kill-pane back: %q", bound)
	}
}

// consoleEnds respawns the console pane with a command that ends once the
// returned stop is called, and adds a chain pane under the agent's.
func (e besideEnv) consoleEnds(t *testing.T) (chain string, stop func()) {
	t.Helper()
	e.tmux("new-session", "-d", "-s", "keep", "sleep", "600") // the server outlives the console's session
	chain = e.tmux("split-window", "-d", "-v", "-t", e.a, "-P", "-F", "#{pane_id}", "sleep", "600")
	e.tmux("set-option", "-w", "-t", e.c, sample.ChainOption, e.a+" "+chain)
	e.tmux(BesideHookArgv()[1:]...)
	flag := t.TempDir() + "/stop"
	e.tmux("respawn-pane", "-k", "-t", e.c, "sh", "-c", "until [ -e "+flag+" ]; do sleep 0.05; done")
	return chain, func() { _ = os.WriteFile(flag, nil, 0o600) }
}

func (e besideEnv) panes() []string {
	return strings.Fields(e.tmux("list-panes", "-a", "-F", "#{pane_id}"))
}

func TestTheAgentPanesEndWithTheConsole(t *testing.T) {
	e := newBesideEnv(t)
	chain, stop := e.consoleEnds(t)
	stop()
	waitFor(t, func() bool {
		p := e.panes()
		return !slices.Contains(p, e.c) && !slices.Contains(p, e.a) && !slices.Contains(p, chain)
	})
	if got := e.tmux("list-sessions", "-F", "#{session_name}"); got != "keep" {
		t.Fatalf("sessions left: %q", got)
	}
	// The hook ran with no client: an error of it would cover the next
	// console, as tmux shows a client the errors kept for it.
	e.tmux("new-session", "-d", "-s", Home, "sleep", "600")
	attach(t, e.sock, Home)
	waitFor(t, func() bool { return strings.Contains(e.tmux("list-clients", "-F", "#{client_session}"), Home) })
	time.Sleep(200 * time.Millisecond)
	if m := e.tmux("display-message", "-p", "-t", Home+":", "#{pane_in_mode}"); m != "0" {
		t.Fatalf("the next console is covered: pane_in_mode = %s", m)
	}
}

func TestARespawnedConsoleKeepsItsAgentPane(t *testing.T) {
	e := newBesideEnv(t)
	chain, stop := e.consoleEnds(t)
	defer stop()
	e.tmux("respawn-pane", "-k", "-t", e.c, "sleep", "600")
	time.Sleep(300 * time.Millisecond)
	if p := e.panes(); !slices.Contains(p, e.a) || !slices.Contains(p, chain) || !slices.Contains(p, e.c) {
		t.Fatalf("panes after a respawn: %q (console %s, agent %s, chain %s)", p, e.c, e.a, chain)
	}
}
