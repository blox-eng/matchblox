//go:build linux

package panes

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// ownServer is one tmux server with a console session per terminal.
type ownServer struct {
	sock string
	tmux func(args ...string) string
}

// ownConsole is one console session: the list pane c and the agent pane a
// beside it, each a raw cat into its own file, and the terminal attached.
type ownConsole struct {
	name       string
	c, a       string
	cOut, aOut string
	term       *os.File
}

func newOwnServer(t *testing.T) ownServer {
	t.Helper()
	sock := tmuxtest.Server(t)
	s := ownServer{sock: sock}
	s.tmux = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	return s
}

// console makes the console session name, marked as a console, without a
// terminal.
func (s ownServer) console(t *testing.T, name string) ownConsole {
	t.Helper()
	dir := t.TempDir()
	o := ownConsole{name: name, cOut: dir + "/c", aOut: dir + "/a"}
	o.c = s.tmux("new-session", "-d", "-s", name, "-x", "100", "-y", "30", "-P", "-F", "#{pane_id}", "sh", "-c", rawCat+o.cOut)
	o.a = s.tmux("split-window", "-d", "-h", "-t", o.c, "-P", "-F", "#{pane_id}", "sh", "-c", rawCat+o.aOut)
	s.tmux("set-option", "-w", "-t", o.c, sample.ConsoleOption, o.c, ";", "set-option", "-w", "-t", o.c, sample.BesideOption, o.a,
		";", "set-option", "-t", o.c, HomeOption, "1")
	for _, p := range []string{o.c, o.a} {
		waitFor(t, func() bool { return s.tmux("display-message", "-p", "-t", p, "#{pane_current_command}") == "cat" })
	}
	return o
}

// attach gives o a terminal.
func (s ownServer) attach(t *testing.T, o *ownConsole) {
	t.Helper()
	o.term = attach(t, s.sock, o.name)
	waitFor(t, func() bool { return strings.Contains(s.tmux("list-clients", "-F", "#{client_session}"), o.name) })
}

func (s ownServer) active(o ownConsole) string {
	return s.tmux("display-message", "-p", "-t", "="+o.name+":", "#{pane_id}")
}

func press(t *testing.T, o ownConsole, keys string) {
	t.Helper()
	if _, err := o.term.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// TestTwoConsolesKeepTheirKeysApart: the second terminal flips to its own
// agent and types; the text reaches that agent alone, and the first
// terminal's keys stay where they were.
func TestTwoConsolesKeepTheirKeysApart(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(BesideKeysArgv()[1:]...)
	s.attach(t, &one)
	s.attach(t, &two)

	s.tmux("select-pane", "-t", two.a)
	press(t, two, "rm -rf x")
	waitFor(t, func() bool { return strings.Contains(read(two.aOut), "rm -rf x") })
	time.Sleep(100 * time.Millisecond)
	if got := read(one.aOut) + read(one.cOut); strings.Contains(got, "rm") {
		t.Errorf("the first console's panes read %q", got)
	}
	press(t, two, "\x11") // ctrl+q back to the list
	waitFor(t, func() bool { return s.active(two) == two.c })
	if got := s.active(one); got != one.c {
		t.Errorf("the first console's active pane is %s, want its list %s", got, one.c)
	}
}

// TestAConsoleMarksItsOwnSession: the console's mark lands on the session
// of its pane, and on no other.
func TestAConsoleMarksItsOwnSession(t *testing.T) {
	s := newOwnServer(t)
	s.tmux("new-session", "-d", "-s", "work")
	pane := s.tmux("new-session", "-d", "-s", Home+"-2", "-P", "-F", "#{pane_id}")
	s.tmux(HomeMarkArgv(pane)[1:]...)
	if got := s.tmux("display-message", "-p", "-t", pane, "#{"+HomeOption+"}"); got != "1" {
		t.Errorf("the console's session has %s = %q, want 1", HomeOption, got)
	}
	if got := s.tmux("display-message", "-p", "-t", "work:", "#{"+HomeOption+"}"); got != "" {
		t.Errorf("work has %s = %q, want none", HomeOption, got)
	}
}

// TestAConsoleEndsOnlyItsOwnAgentPane: the second console exits; its agent
// pane goes with it, and the first console keeps both of its panes.
func TestAConsoleEndsOnlyItsOwnAgentPane(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(BesideHookArgv()[1:]...)
	flag := t.TempDir() + "/stop"
	s.tmux("respawn-pane", "-k", "-t", two.c, "sh", "-c", "until [ -e "+flag+" ]; do sleep 0.05; done")
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	panes := func() []string { return strings.Fields(s.tmux("list-panes", "-a", "-F", "#{pane_id}")) }
	waitFor(t, func() bool { return !slices.Contains(panes(), two.c) })
	waitFor(t, func() bool { return !slices.Contains(panes(), two.a) })
	if p := panes(); !slices.Contains(p, one.c) || !slices.Contains(p, one.a) {
		t.Errorf("panes left %q, want the first console's %s and %s", p, one.c, one.a)
	}
}

// sessions are the sessions of sock's clients, one per line.
func (s ownServer) sessions() string { return s.tmux("list-clients", "-F", "#{client_session}") }

// TestTheWayBackStaysInItsOwnConsole: from the agent beside its list, the
// second terminal's way back shows its own list; the first console stays
// as it was.
func TestTheWayBackStaysInItsOwnConsole(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(HomeKeyArgv()[1:]...)
	s.attach(t, &one)
	s.attach(t, &two)
	s.tmux("select-pane", "-t", two.a)
	s.tmux("select-pane", "-t", one.a)
	press(t, two, HomeKey)
	waitFor(t, func() bool { return s.active(two) == two.c })
	if got := strings.Fields(s.sessions()); len(got) != 2 || !slices.Contains(got, one.name) || !slices.Contains(got, two.name) {
		t.Errorf("clients are in %q, want one in each console", got)
	}
	if got := s.active(one); got != one.a {
		t.Errorf("the first console's active pane is %s, want its agent %s", got, one.a)
	}
}

// focus is a session the way Ctrl+O makes it, marked with the console it
// came from, with a terminal in it.
func (s ownServer) focus(t *testing.T, back string) ownConsole {
	t.Helper()
	f := ownConsole{name: "in-" + back}
	f.a = s.tmux("new-session", "-d", "-s", f.name, "-P", "-F", "#{pane_id}", "sleep", "600")
	s.tmux("set-option", "-t", f.a, sample.BackOption, back)
	s.attach(t, &f)
	return f
}

// tty is the tty of the terminal in o.
func (s ownServer) tty(o ownConsole) string {
	return s.tmux("list-clients", "-t", o.name, "-F", "#{client_tty}")
}

// at is the session of the terminal on tty.
func (s ownServer) at(tty string) string {
	return s.tmux("list-clients", "-F", "#{client_session}", "-f", "#{==:#{client_tty},"+tty+"}")
}

// TestTwoClientsGoBackAtOnceEachToItsOwn: two terminals, each in an agent
// opened from its own console, press prefix m in one tmux command sequence;
// each lands on its own console, and no server-wide option holds the way.
func TestTwoClientsGoBackAtOnceEachToItsOwn(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(HomeKeyArgv()[1:]...)
	f1, f2 := s.focus(t, one.name), s.focus(t, two.name)
	tty1, tty2 := s.tty(f1), s.tty(f2)
	s.tmux("send-keys", "-K", "-c", tty1, "C-b", "m", ";", "send-keys", "-K", "-c", tty2, "C-b", "m")
	waitFor(t, func() bool { return s.at(tty1) != f1.name && s.at(tty2) != f2.name })
	time.Sleep(100 * time.Millisecond)
	if got1, got2 := s.at(tty1), s.at(tty2); got1 != one.name || got2 != two.name {
		t.Errorf("the clients landed on %q and %q, want %q and %q", got1, got2, one.name, two.name)
	}
	if got := s.tmux("show-options", "-gqv", "@matchblox_to"); got != "" {
		t.Errorf("@matchblox_to is set server-wide to %q", got)
	}
}

// TestTwoFlipsAtOnceEachJumpFromItsOwn: two terminals, each in an agent
// opened from its own console, press ⌥4 and then ⌥s in one tmux command
// sequence; each console reads its own terminal's tty alone, ⌥s takes each
// terminal to its own console, and no server-wide option holds the way.
func TestTwoFlipsAtOnceEachJumpFromItsOwn(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(FlipKeysArgv()[1:]...)
	s.tmux(JumpKeysArgv()[1:]...)
	f1, f2 := s.focus(t, one.name), s.focus(t, two.name)
	for _, f := range []ownConsole{f1, f2} {
		s.tmux("set-option", "-p", "-t", f.a, MatchOption, "1")
	}
	tty1, tty2 := s.tty(f1), s.tty(f2)
	for i, key := range []string{"M-4", "M-s"} {
		s.tmux("send-keys", "-K", "-c", tty1, key, ";", "send-keys", "-K", "-c", tty2, key)
		waitFor(t, func() bool {
			return strings.Count(read(one.cOut), "^[_") > i && strings.Count(read(two.cOut), "^[_") > i
		})
		time.Sleep(100 * time.Millisecond)
		if strings.Contains(read(one.cOut), tty2+" ") || strings.Contains(read(two.cOut), tty1+" ") {
			t.Fatalf("after %s the consoles read %q and %q, want %s only in the first, %s only in the second",
				key, read(one.cOut), read(two.cOut), tty1, tty2)
		}
		for _, o := range []string{"@matchblox_to", "@matchblox_jump", "@matchblox_flip"} {
			if got := s.tmux("show-options", "-gqv", o); got != "" {
				t.Errorf("after %s %s is set server-wide to %q", key, o, got)
			}
		}
	}
	if got1, got2 := s.at(tty1), s.at(tty2); got1 != one.name || got2 != two.name {
		t.Errorf("after ⌥s the clients are in %q and %q, want %q and %q", got1, got2, one.name, two.name)
	}
}

// TestAHostileConsoleNameRunsNothing: a back option or a console's name that
// tmux would read as a command, or as the end of a quoted word or a format:
// ⌥4 and prefix m run nothing from it, and the client goes to matchblox.
func TestAHostileConsoleNameRunsNothing(t *testing.T) {
	for _, c := range []struct{ name, console, back string }{
		{"a back option of a command", "", "#(touch <ran>)"},
		{"a console named with a command", "a##(touch <ran>)", ""},
		{"a console named with a quote and a brace", `q"}`, `q"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			ran := t.TempDir() + "/ran"
			s := newOwnServer(t)
			home := s.console(t, Home)
			s.tmux(HomeKeyArgv()[1:]...)
			s.tmux(FlipKeysArgv()[1:]...)
			s.tmux(JumpKeysArgv()[1:]...)
			agent := ""
			if c.console != "" {
				agent = s.console(t, strings.ReplaceAll(c.console, "<ran>", ran)).a
			}
			if c.back != "" {
				agent = s.tmux("new-session", "-d", "-s", "in", "-P", "-F", "#{pane_id}", "sleep", "600")
				s.tmux("set-option", "-t", agent, sample.BackOption, strings.ReplaceAll(c.back, "<ran>", ran))
			}
			s.tmux("set-option", "-p", "-t", agent, MatchOption, "1")
			term := attach(t, s.sock, agent)
			waitFor(t, func() bool { return s.sessions() != "" })
			if _, err := term.WriteString("\x1b4"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return strings.Contains(read(home.cOut), "jump=4") })
			if _, err := term.WriteString("\x02m"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return s.sessions() == Home })
			time.Sleep(200 * time.Millisecond)
			if _, err := os.Stat(ran); err == nil {
				t.Error("a command in the name ran")
			}
		})
	}
}

// TestTheWayBackFromAFocusGoesToItsConsole: a terminal that went into an
// agent from the second console comes back to the second console.
func TestTheWayBackFromAFocusGoesToItsConsole(t *testing.T) {
	s := newOwnServer(t)
	s.console(t, Home)
	two := s.console(t, Home+"-2")
	s.tmux(HomeKeyArgv()[1:]...)
	f := s.focus(t, two.name)
	press(t, f, HomeKey)
	waitFor(t, func() bool { return s.sessions() == two.name })
	if got := s.active(two); got != two.c {
		t.Errorf("the console's active pane is %s, want its list %s", got, two.c)
	}
}

// TestTheWayBackFromAFocusOfAGoneConsoleGoesToTheFirst: the console the
// terminal came from has ended: the way back goes to the first console,
// not to a dead end.
func TestTheWayBackFromAFocusOfAGoneConsoleGoesToTheFirst(t *testing.T) {
	s := newOwnServer(t)
	s.console(t, Home)
	s.tmux(HomeKeyArgv()[1:]...)
	f := s.focus(t, Home+"-9")
	press(t, f, HomeKey)
	waitFor(t, func() bool { return s.sessions() == Home })
}

// TestFlipHandsOffToItsOwnConsole: ⌥s in an agent's pane reached from the
// second console hands off to the second console, and to no other.
func TestFlipHandsOffToItsOwnConsole(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.tmux(FlipKeysArgv()[1:]...)
	f := s.focus(t, two.name)
	s.tmux("set-option", "-p", "-t", f.a, MatchOption, "1")
	press(t, f, "\x1bs")
	waitFor(t, func() bool { return s.sessions() == two.name && read(two.cOut) != "" })
	time.Sleep(100 * time.Millisecond)
	if got := read(one.cOut); got != "" {
		t.Errorf("the first console read %q", got)
	}
}

// TestWayBackToSessionZero: a builder starts tmux, then a console in place,
// in tmux's first session, "0". From an agent they opened there, the way
// back goes to that console, not to the other one: 0 is not tmux's false.
func TestWayBackToSessionZero(t *testing.T) {
	s := newOwnServer(t)
	s.console(t, Home)
	zero := s.console(t, "0")
	s.tmux(HomeKeyArgv()[1:]...)
	f := s.focus(t, zero.name)
	press(t, f, HomeKey)
	waitFor(t, func() bool { return s.sessions() == zero.name })
}

// TestJumpFromSessionBackToZeroReachesItsConsole: ⌥4 in an agent opened
// from the console in session "0" hands the jump to that console only.
func TestJumpFromSessionBackToZeroReachesItsConsole(t *testing.T) {
	s := newOwnServer(t)
	one, zero := s.console(t, Home), s.console(t, "0")
	s.tmux(FlipKeysArgv()[1:]...)
	s.tmux(JumpKeysArgv()[1:]...)
	f := s.focus(t, zero.name)
	s.tmux("set-option", "-p", "-t", f.a, MatchOption, "1")
	press(t, f, "\x1b4")
	waitFor(t, func() bool { return read(zero.cOut) != "" })
	time.Sleep(100 * time.Millisecond)
	if got := read(one.cOut); got != "" {
		t.Errorf("the other console read %q", got)
	}
}

// TestAClosedTerminalOrphansItsConsole reads a real server: the second
// console is not orphaned while its terminal shows it, nor while that
// terminal is in an agent it opened, nor while it looks at another session;
// once the terminal closes, it is.
func TestAClosedTerminalOrphansItsConsole(t *testing.T) {
	s := newOwnServer(t)
	one, two := s.console(t, Home), s.console(t, Home+"-2")
	s.attach(t, &one)
	s.attach(t, &two)
	seen, seenOne := map[string]bool{}, map[string]bool{}
	orphaned := func() bool { return Orphaned(two.name, seen, s.tmux(ClientsArgv()[1:]...)) }
	if orphaned() {
		t.Fatal("orphaned while its terminal shows it")
	}
	tty := strings.Fields(s.tmux("list-clients", "-t", two.name, "-F", "#{client_tty}"))[0]
	for _, to := range []string{"matchblox-in-1", "work"} {
		s.tmux("new-session", "-d", "-s", to, "sleep", "600")
		s.tmux("switch-client", "-c", tty, "-t", to)
		waitFor(t, func() bool { return strings.Contains(s.sessions(), to) })
		if orphaned() {
			t.Fatalf("orphaned while its terminal is in %s", to)
		}
	}
	pid, err := strconv.Atoi(s.tmux("list-clients", "-t", "work", "-F", "#{client_pid}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(pid, syscall.SIGHUP) // the terminal closes
	waitFor(t, orphaned)
	if Orphaned(one.name, seenOne, s.tmux(ClientsArgv()[1:]...)) {
		t.Error("the first console is orphaned")
	}
}

// TestATerminalThatWentInAtOnceStillEndsItsConsole: the terminal goes into
// an agent before the console's first check; the console still ends once
// that terminal closes.
func TestATerminalThatWentInAtOnceStillEndsItsConsole(t *testing.T) {
	s := newOwnServer(t)
	two := s.console(t, Home+"-2")
	f := s.focus(t, two.name)
	seen := map[string]bool{}
	orphaned := func() bool { return Orphaned(two.name, seen, s.tmux(ClientsArgv()[1:]...)) }
	if orphaned() {
		t.Fatal("orphaned while its terminal is in an agent it opened")
	}
	pid, err := strconv.Atoi(s.tmux("list-clients", "-t", f.name, "-F", "#{client_pid}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(pid, syscall.SIGHUP)
	waitFor(t, orphaned)
}

// TestAnUnmarkedFirstConsoleKeepsItsKeys: a first console that an older
// matchblox started has no mark; a newer console's keys still flip in it.
func TestAnUnmarkedFirstConsoleKeepsItsKeys(t *testing.T) {
	s := newOwnServer(t)
	one := s.console(t, Home)
	s.tmux("set-option", "-u", "-t", one.c, HomeOption)
	s.tmux(BesideKeysArgv()[1:]...)
	s.attach(t, &one)
	s.tmux("select-pane", "-t", one.a)
	press(t, one, "\x11") // ctrl+q
	waitFor(t, func() bool { return s.active(one) == one.c })
}
