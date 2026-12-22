package panes

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// TestHomeKeyTakesTheClientHome types the home key into a real client that
// is in another session, after the key was set: tmux moves it to the
// console's session.
func TestHomeKeyTakesTheClientHome(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	session := func() string { return tmux("list-clients", "-F", "#{client_session}") }
	tmux("new-session", "-d", "-s", Home)
	tmux("new-session", "-d", "-s", "work")

	term := attach(t, sock, "work")
	waitFor(t, func() bool { return session() == "work" })
	tmux(HomeKeyArgv()[1:]...)
	if _, err := term.WriteString(HomeKey); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return session() == Home })
}

// TestHomeKeyReachesTheConsoleAtHome types the home key, raw, into a real
// client that is in the console's session already: the console there still
// reads it, whole, through the input decoder it runs on (#261). Moving the
// client home would do nothing, and the chat would keep the keys.
func TestHomeKeyReachesTheConsoleAtHome(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test argv
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
	}
	got := t.TempDir() + "/events"
	tmux("new-session", "-d", "-s", Home, "-e", decodeTo+"="+got, consoleBinary(t), "-test.run=^TestDecodePane$")
	tmux(HomeKeyArgv()[1:]...)
	term := attach(t, sock, Home)
	want := eventLine(uv.UnknownApcEvent(HomeKey))
	waitFor(t, func() bool {
		b, _ := os.ReadFile(got)
		return strings.HasPrefix(string(b), "ready")
	})
	if _, err := term.WriteString(HomeKey); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		b, _ := os.ReadFile(got)
		return strings.Contains(string(b), want)
	})
	b, _ := os.ReadFile(got)
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 2 {
		t.Errorf("the console read %q, want only %s", lines[1:], want)
	}
}

// pressPrefixM is prefix m on a server with tmux's default prefix, one key at
// a time as a person types: two keys within assume-paste-time are a paste to
// tmux, which binds neither. A client just attached gets a moment first.
func pressPrefixM(t *testing.T, term *os.File) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	for _, k := range []string{"\x02", "m"} {
		if _, err := term.WriteString(k); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// consoleBinary is this test binary under the console's name, which is how
// tmux tells a console's pane.
func consoleBinary(t *testing.T) string {
	t.Helper()
	console := t.TempDir() + "/" + Home
	if err := os.Symlink(os.Args[0], console); err != nil {
		t.Fatal(err)
	}
	return console
}

// consolePane starts a server of its own with the console's session, whose
// pane writes what it reads to the file it returns.
func consolePane(t *testing.T) (sock string, tmux func(args ...string) string, got string) {
	t.Helper()
	return consolePaneIn(t, Home)
}

// consolePaneIn is consolePane with the console in session.
func consolePaneIn(t *testing.T, session string) (sock string, tmux func(args ...string) string, got string) {
	t.Helper()
	sock = tmuxtest.Server(t)
	tmux = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	got = t.TempDir() + "/events"
	tmux("new-session", "-d", "-s", session, "-e", decodeTo+"="+got, consoleBinary(t), "-test.run=^TestDecodePane$")
	if session == Home {
		tmux("set-option", "-t", "="+Home+":", HomeOption, "1")
	}
	waitFor(t, func() bool {
		b, _ := os.ReadFile(got)
		return strings.HasPrefix(string(b), "ready")
	})
	return sock, tmux, got
}

// paneRead is what the pane of consolePane read, one event a line.
func paneRead(t *testing.T, got string) []string {
	t.Helper()
	b, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")[1:]
}

// pressHomeKey is the app's ◂, ⌘M or ctrl+M: the home key's bytes, whole.
func pressHomeKey(t *testing.T, term *os.File) {
	t.Helper()
	if _, err := term.WriteString(HomeKey); err != nil {
		t.Fatal(err)
	}
}

// TestTheWayBackAtAnyConsolePane: on a pane that runs a console, in the home
// session or in place in another one, prefix m and the app's home key reach
// that console, whole and alone, and the client stays where it is. The home
// session is there too, to switch to if the test were wrong.
func TestTheWayBackAtAnyConsolePane(t *testing.T) {
	for _, session := range []string{Home, "blox"} {
		for name, press := range map[string]func(*testing.T, *os.File){"prefix m": pressPrefixM, "the home key": pressHomeKey} {
			t.Run(session+"/"+name, func(t *testing.T) {
				sock, tmux, got := consolePaneIn(t, session)
				if session != Home {
					tmux("new-session", "-d", "-s", Home, "sleep", "100")
				}
				tmux(HomeKeyArgv()[1:]...)
				term := attach(t, sock, session)
				waitFor(t, func() bool { return tmux("list-clients", "-F", "#{client_session}") == session })
				time.Sleep(100 * time.Millisecond)
				press(t, term)
				want := eventLine(uv.UnknownApcEvent(HomeKey))
				waitFor(t, func() bool { return slices.Contains(paneRead(t, got), want) })
				if lines := paneRead(t, got); len(lines) != 1 {
					t.Errorf("the console read %q, want only %s", lines, want)
				}
				if on := tmux("list-clients", "-F", "#{client_session}"); on != session {
					t.Errorf("the client went to %q, want it to stay in %q", on, session)
				}
			})
		}
	}
}

// TestTheWayBackFromAShellPane: on a pane that runs no console, prefix m and
// the app's home key show the home console, also when another window of the
// home session is the one on screen, and also from that window. The console
// reads nothing.
func TestTheWayBackFromAShellPane(t *testing.T) {
	for _, from := range []string{"another session", "the home session"} {
		for name, press := range map[string]func(*testing.T, *os.File){"prefix m": pressPrefixM, "the home key": pressHomeKey} {
			t.Run(from+"/"+name, func(t *testing.T) {
				sock, tmux, got := consolePane(t)
				tmux("new-window", "-t", "="+Home+":", "sleep", "100")
				session := Home
				if from == "another session" {
					session = "work"
					tmux("new-session", "-d", "-s", session, "sleep", "100")
				}
				tmux(HomeKeyArgv()[1:]...)
				term := attach(t, sock, session)
				waitFor(t, func() bool { return tmux("list-clients", "-F", "#{client_session}") == session })
				time.Sleep(100 * time.Millisecond)
				press(t, term)
				waitFor(t, func() bool {
					return tmux("list-clients", "-F", "#{client_session}") == Home &&
						tmux("display-message", "-p", "-t", "="+Home+":", "#{pane_current_command}") == Home
				})
				if lines := paneRead(t, got); len(lines) != 0 {
					t.Errorf("the console read %q", lines)
				}
			})
		}
	}
}

// TestTheWayBackFromTheDeskAgentGoesToTheList: in the desk, the header and
// the bar run matchblox too, as frames. Prefix m and the home key from the
// agent beside the list give the keys to the list, never to a frame.
// deskWindow splits the console's window as the desk does: a 1-row header
// and bar that run matchblox as frames, and an agent beside the list. It
// returns the list, header, bar and agent panes.
func deskWindow(t *testing.T, tmux func(...string) string, target string) (list, header, bar, agent string) {
	t.Helper()
	list = tmux("display-message", "-p", "-t", target, "#{pane_id}")
	// The frames run the test binary as matchblox, as the console does: a
	// link to /bin/sleep named matchblox exits at once where sleep is a
	// multi-call binary that reads its name.
	frame := func(where ...string) string {
		return tmux(append(append([]string{"split-window", "-v"}, where...), "-d", "-l", "1", "-t", list, "-P", "-F", "#{pane_id}",
			"-e", decodeTo+"="+t.TempDir()+"/events", consoleBinary(t), "-test.run=^TestDecodePane$")...)
	}
	header, bar = frame("-b"), frame()
	agent = tmux("split-window", "-h", "-t", list, "-P", "-F", "#{pane_id}", "sleep", "100")
	for k, v := range map[string]string{"@matchblox_console": list, "@matchblox_beside": agent, "@matchblox_header": header, "@matchblox_bar": bar} {
		tmux("set-option", "-w", "-t", list, k, v)
	}
	waitFor(t, func() bool {
		return tmux("display-message", "-p", "-t", bar, "#{pane_current_command}") == Home
	})
	return list, header, bar, agent
}

// The way back from the desk's agent, or from its header or bar after a tap
// there, gives the keys to the list: the frames run matchblox too, and
// neither reads the home key.
func TestTheWayBackFromTheDeskAgentGoesToTheList(t *testing.T) {
	for name, press := range map[string]func(*testing.T, *os.File){"prefix m": pressPrefixM, "the home key": pressHomeKey} {
		for _, from := range []string{"agent", "header", "bar"} {
			t.Run(name+" from the "+from, func(t *testing.T) {
				sock, tmux, _ := consolePane(t)
				list, header, bar, agent := deskWindow(t, tmux, "="+Home+":")
				tmux("select-pane", "-t", map[string]string{"agent": agent, "header": header, "bar": bar}[from])
				tmux(HomeKeyArgv()[1:]...)
				term := attach(t, sock, Home)
				waitFor(t, func() bool { return tmux("list-clients", "-F", "#{client_session}") == Home })
				time.Sleep(100 * time.Millisecond)
				press(t, term)
				time.Sleep(300 * time.Millisecond)
				if got := tmux("display-message", "-p", "-t", "="+Home+":", "#{pane_id}"); got != list {
					t.Errorf("the keys went to %s, want the list %s (header %s, bar %s, agent %s)", got, list, header, bar, agent)
				}
			})
		}
	}
}

// With no session named as the first console, the way back goes to a
// console in another session: on a desk, its list, never its bar.
func TestTheWayBackWithNoHomeSkipsTheDeskFrames(t *testing.T) {
	sock, tmux, _ := consolePane(t)
	tmux("rename-session", "-t", "="+Home, Home+"-2")
	list, header, bar, _ := deskWindow(t, tmux, "="+Home+"-2:")
	tmux("new-session", "-d", "-s", "work")
	tmux(HomeKeyArgv()[1:]...)
	term := attach(t, sock, "work")
	waitFor(t, func() bool { return tmux("list-clients", "-F", "#{client_session}") == "work" })
	time.Sleep(100 * time.Millisecond)
	pressPrefixM(t, term)
	time.Sleep(300 * time.Millisecond)
	if got := tmux("display-message", "-p", "#{pane_id}"); got != list {
		t.Errorf("the keys went to %s, want the list %s (header %s, bar %s)", got, list, header, bar)
	}
}

// TestPrefixMGivesTheKeysBackAtHome presses prefix m in a real client in the
// console's session: the console reads the home key, whole and alone, so its
// chat gives the keys back. tmux's own m, which marks a pane, is gone.
func TestPrefixMGivesTheKeysBackAtHome(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(HomeKeyArgv()[1:]...)
	term := attach(t, sock, Home)
	pressPrefixM(t, term)
	want := eventLine(uv.UnknownApcEvent(HomeKey))
	waitFor(t, func() bool { return slices.Contains(paneRead(t, got), want) })
	if lines := paneRead(t, got); len(lines) != 1 {
		t.Errorf("the console read %q, want only %s", lines, want)
	}
}

// TestPrefixMTakesTheClientHome presses prefix m in a real client in another
// session: tmux moves it to the console's session, and the console reads
// nothing.
func TestPrefixMTakesTheClientHome(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux("new-session", "-d", "-s", "work")
	tmux(HomeKeyArgv()[1:]...)
	term := attach(t, sock, "work")
	pressPrefixM(t, term)
	waitFor(t, func() bool { return tmux("list-clients", "-F", "#{client_session}") == Home })
	if lines := paneRead(t, got); len(lines) != 0 {
		t.Errorf("the console read %q", lines)
	}
}

// TestHomeKeyLeavesCopyMode: with the console's pane in copy mode, in either
// set of copy-mode keys, the home key and prefix m leave it and reach the
// console, whole. Copy mode would read the key's bytes as its own commands.
func TestHomeKeyLeavesCopyMode(t *testing.T) {
	for _, mode := range []string{"emacs", "vi"} {
		for name, press := range map[string]func(*testing.T, *os.File){
			"prefix m": pressPrefixM, "the home key": pressHomeKey,
		} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				sock, tmux, got := consolePane(t)
				tmux(HomeKeyArgv()[1:]...)
				tmux("set-option", "-g", "mode-keys", mode)
				term := attach(t, sock, Home)
				tmux("copy-mode", "-t", "="+Home+":")
				waitFor(t, func() bool { return tmux("display-message", "-p", "-t", "="+Home+":", "#{pane_in_mode}") == "1" })
				press(t, term)
				want := eventLine(uv.UnknownApcEvent(HomeKey))
				waitFor(t, func() bool { return slices.Contains(paneRead(t, got), want) })
				if lines := paneRead(t, got); len(lines) != 1 {
					t.Errorf("the console read %q, want only %s", lines, want)
				}
				if in := tmux("display-message", "-p", "-t", "="+Home+":", "#{pane_in_mode}"); in != "0" {
					t.Errorf("the pane stayed in copy mode")
				}
			})
		}
	}
}

// TestTheConfigAndTheServerBindPrefixMAlike: the way back in the tmux config
// and the binding the console sets are one, so a config sourced again leaves
// prefix m as the console set it.
func TestTheConfigAndTheServerBindPrefixMAlike(t *testing.T) {
	_, tmux, _ := consolePane(t)
	tmux(HomeKeyArgv()[1:]...)
	set := tmux("list-keys", "-T", "prefix", "m")
	conf := t.TempDir() + "/tmux.conf"
	if err := os.WriteFile(conf, []byte(WayBack), 0o600); err != nil {
		t.Fatal(err)
	}
	tmux("unbind-key", "-T", "prefix", "m")
	tmux("source-file", conf)
	if got := tmux("list-keys", "-T", "prefix", "m"); got != set {
		t.Errorf("the config binds\n%s\nthe console bound\n%s", got, set)
	}
}

// agentPane is a client attached to a pane in session work that the
// console marked as agent's, which writes what reaches it, as cat -v shows
// it, to the file it returns. T10, T23.
func agentPane(t *testing.T, agent string) (client *os.File, typed string) {
	t.Helper()
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	typed = t.TempDir() + "/typed"
	tmux("new-session", "-d", "-s", "work", "sh", "-c", "stty raw -echo; exec cat -v > "+typed)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	tmux("set-option", "-p", "-t", pane, "@matchblox_agent", agent)
	tmux(CommandKeysArgv()[1:]...)
	waitFor(t, func() bool { return tmux("display-message", "-p", "-t", pane, "#{pane_current_command}") == "cat" })
	return attach(t, sock, "work"), typed
}

// typedThen types key, then x, into client, and is what the pane read
// once the x came.
func typedThen(t *testing.T, client *os.File, typed, key string) string {
	t.Helper()
	if _, err := client.WriteString(key + "x"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		b, _ := os.ReadFile(typed)
		return strings.HasSuffix(string(b), "x")
	})
	b, _ := os.ReadFile(typed)
	return string(b)
}

// TestCommandKeyTypesIntoAMarkedAgentPane: in a pane marked as Claude
// Code's, the compact key types /compact, and no Return.
func TestCommandKeyTypesIntoAMarkedAgentPane(t *testing.T) {
	client, typed := agentPane(t, "claude")
	if got := typedThen(t, client, typed, keycmd.Sequence("compact")); got != "/compactx" {
		t.Errorf("the pane read %q, want /compact and no Return", got)
	}
}

// TestCommandKeyDoesNothingInAnotherAgentsPane: a Claude Code command in a
// pane marked as Codex's types nothing.
func TestCommandKeyDoesNothingInAnotherAgentsPane(t *testing.T) {
	client, typed := agentPane(t, "codex")
	if got := typedThen(t, client, typed, keycmd.Sequence("compact")); got != "x" {
		t.Errorf("the pane read %q, want nothing of the command", got)
	}
}

// TestCommandKeyDoesNothingElsewhere types a command key into a client in
// another session: tmux drops it, so no agent there reads it as typing.
// Without the binding tmux hands the sequence on to the pane.
func TestCommandKeyDoesNothingElsewhere(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test argv
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
	}
	got := t.TempDir() + "/events"
	tmux("new-session", "-d", "-s", Home)
	tmux("new-session", "-d", "-s", "work", "-e", decodeTo+"="+got, os.Args[0], "-test.run=^TestDecodePane$")
	tmux(CommandKeysArgv()[1:]...)
	term := attach(t, sock, "work")
	waitFor(t, func() bool {
		b, _ := os.ReadFile(got)
		return strings.HasPrefix(string(b), "ready")
	})
	if _, err := term.WriteString(keycmd.Sequence("compact") + "x"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		b, _ := os.ReadFile(got)
		return strings.Contains(string(b), "KeyPressEvent")
	})
	if b, _ := os.ReadFile(got); strings.Contains(string(b), "UnknownApcEvent") {
		t.Errorf("the pane read the command key: %q", b)
	}
}

// decodeTo names the file TestDecodePane writes the events it reads to.
const decodeTo = "MATCHBLOX_TEST_DECODE_TO"

// TestDecodePane is the pane of TestHomeKeyReachesTheConsoleAtHome: a raw
// terminal read by the decoder the console runs on, one line per event.
func TestDecodePane(t *testing.T) {
	path := os.Getenv(decodeTo)
	if path == "" {
		t.Skip("the pane of TestHomeKeyReachesTheConsoleAtHome")
	}
	if _, err := term.MakeRaw(os.Stdin.Fd()); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan uv.Event)
	go func() {
		for e := range events {
			_, _ = fmt.Fprintln(f, eventLine(e))
		}
	}()
	_, _ = fmt.Fprintln(f, "ready")
	_ = uv.NewTerminalReader(os.Stdin, "xterm-256color").StreamEvents(context.Background(), events)
}

func eventLine(e uv.Event) string { return fmt.Sprintf("%T %q", e, fmt.Sprint(e)) }

// attach runs `tmux attach -t target` on a new pseudo-terminal and returns
// the terminal's side, where the test types.
func attach(t *testing.T, sock, target string) *os.File {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals: %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close() })
	if err := unix.IoctlSetPointerInt(int(ptmx.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	pts, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pts.Close() }()
	// tmux takes a key that comes within 1 ms of other activity for pasted
	// text, which runs no binding. A test types as soon as its client is
	// attached, and lost up to half of such keys (#729, #529).
	if out, err := exec.Command("tmux", "-L", sock, "set-option", "-g", "assume-paste-time", "0").CombinedOutput(); err != nil { //nolint:gosec // test argv
		t.Fatalf("assume-paste-time: %v\n%s", err, out)
	}
	cmd := exec.Command("tmux", "-L", sock, "attach", "-t", target) //nolint:gosec // test argv
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pts, pts, pts
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	d := &drawing{}
	drawn.Store(ptmx, d)
	t.Cleanup(func() { drawn.Delete(ptmx) })
	go drain(ptmx, d)
	return ptmx
}

// drawn is what tmux drew last on each attached terminal.
var drawn sync.Map // *os.File to *drawing

type drawing struct {
	mu    sync.Mutex
	b     []byte
	total int // bytes drawn since attach; a mark counts these, so a trim keeps it
}

// drawingKept is how much of a terminal's output a drawing keeps.
const drawingKept = 64 << 10

// drain reads what tmux draws, so a full terminal never blocks it, and
// keeps its end in d.
func drain(f *os.File, d *drawing) {
	b := make([]byte, 4096)
	for {
		n, err := f.Read(b)
		d.mu.Lock()
		d.b, d.total = append(d.b, b[:n]...), d.total+n
		if len(d.b) > drawingKept {
			d.b = d.b[len(d.b)-drawingKept:]
		}
		d.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func TestDrewSinceKeepsItsMarkPastTheKeptEnd(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	d := &drawing{}
	drawn.Store(r, d)
	t.Cleanup(func() { drawn.Delete(r) })
	go drain(r, d)
	_, _ = w.Write(bytes.Repeat([]byte("."), drawingKept))
	_ = w.Close()
	var mark int
	waitFor(t, func() bool { _, mark = drewSince(r, 0); return mark == drawingKept })
	d.mu.Lock() // as drain does once the drawing is full
	d.b, d.total = append(d.b, "(y/n)"...), d.total+5
	if len(d.b) > drawingKept {
		d.b = d.b[len(d.b)-drawingKept:]
	}
	d.mu.Unlock()
	if s, next := drewSince(r, mark); s != "(y/n)" || next != drawingKept+5 {
		t.Fatalf("drew %q, next mark %d", s, next)
	}
}

// drewSince is what tmux drew on f after the mark from, and the next mark.
func drewSince(f *os.File, from int) (string, int) {
	v, ok := drawn.Load(f)
	if !ok {
		return "", from
	}
	d := v.(*drawing)
	d.mu.Lock()
	defer d.mu.Unlock()
	at := from - (d.total - len(d.b)) // the bytes before d.b are trimmed
	at = max(0, min(at, len(d.b)))
	return string(d.b[at:]), d.total
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	// A busy CI runner takes seconds; a test that passes returns at once.
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}

// clientTTYs are the ttys of the clients attached to sock.
func clientTTYs(tmux func(args ...string) string) []string {
	return strings.Fields(tmux("list-clients", "-F", "#{client_tty}"))
}

func TestAMarkedReturnNamesTheClientThatSentIt(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(MarkKeyArgv()[1:]...)
	attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	desk := clientTTYs(tmux)[0]
	phone := attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 2 })
	phoneTTY := ""
	for _, tty := range clientTTYs(tmux) {
		if tty != desk {
			phoneTTY = tty
		}
	}
	if _, err := phone.WriteString(keycmd.MarkKey + "\r"); err != nil {
		t.Fatal(err)
	}
	mark := eventLine(uv.UnknownApcEvent(keycmd.MarkedPrefix + phoneTTY + "\x1b\\"))
	enter := eventLine(uv.KeyPressEvent{Code: uv.KeyEnter})
	waitFor(t, func() bool { return slices.Contains(paneRead(t, got), enter) })
	lines := paneRead(t, got)
	if i, j := slices.Index(lines, mark), slices.Index(lines, enter); i < 0 || i > j {
		t.Errorf("want %q before %q in %q", mark, enter, lines)
	}
}

// TestTheBeltsAnswerNamesTheClientThatSentIt: the app's answer to the
// board's keys reaches the console with the tty of the client that sent
// it, and of no other.
func TestTheBeltsAnswerNamesTheClientThatSentIt(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(BeltKeyArgv()[1:]...)
	attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	desk := clientTTYs(tmux)[0]
	phone := attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 2 })
	phoneTTY := ""
	for _, tty := range clientTTYs(tmux) {
		if tty != desk {
			phoneTTY = tty
		}
	}
	if _, err := phone.WriteString(keycmd.BeltKey); err != nil {
		t.Fatal(err)
	}
	belt := eventLine(uv.UnknownApcEvent(keycmd.BeltFromPrefix + phoneTTY + "\x1b\\"))
	waitFor(t, func() bool { return slices.Contains(paneRead(t, got), belt) })
	if deskBelt := eventLine(uv.UnknownApcEvent(keycmd.BeltFromPrefix + desk + "\x1b\\")); slices.Contains(paneRead(t, got), deskBelt) {
		t.Errorf("the answer names the desk %s: %q", desk, paneRead(t, got))
	}
}

// TestABeltTapNamesItsKeyAndTheClientThatSentIt: a tap on the app's belt
// reaches the console as its key and the tty of the client that tapped, of
// no other.
func TestABeltTapNamesItsKeyAndTheClientThatSentIt(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(TapKeysArgv()[1:]...)
	attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	desk := clientTTYs(tmux)[0]
	phone := attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 2 })
	phoneTTY := ""
	for _, tty := range clientTTYs(tmux) {
		if tty != desk {
			phoneTTY = tty
		}
	}
	for _, k := range []string{"c", "/", "N"} {
		if _, err := phone.WriteString(keycmd.TapKey(k)); err != nil {
			t.Fatal(err)
		}
		tap := eventLine(uv.UnknownApcEvent(keycmd.TappedPrefix + k + ";" + phoneTTY + "\x1b\\"))
		waitFor(t, func() bool { return slices.Contains(paneRead(t, got), tap) })
		if deskTap := eventLine(uv.UnknownApcEvent(keycmd.TappedPrefix + k + ";" + desk + "\x1b\\")); slices.Contains(paneRead(t, got), deskTap) {
			t.Errorf("the tap %s names the desk %s", k, desk)
		}
	}
}

func TestABeltTapElsewhereTypesNothing(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	typed := t.TempDir() + "/typed"
	tmux("new-session", "-d", "-s", "work", "cat -v > "+typed)
	tmux(TapKeysArgv()[1:]...)
	client := attach(t, sock, "work")
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	if _, err := client.WriteString(keycmd.TapKey("z") + "x\r"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(typed); return strings.Contains(string(b), "x") })
	if b, _ := os.ReadFile(typed); strings.Contains(string(b), "matchblox") || strings.Contains(string(b), "tap") {
		t.Errorf("the belt's tap was typed: %q", b)
	}
}

func TestABeltAnswerElsewhereTypesNothing(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	typed := t.TempDir() + "/typed"
	tmux("new-session", "-d", "-s", "work", "cat -v > "+typed)
	tmux(BeltKeyArgv()[1:]...)
	client := attach(t, sock, "work")
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	if _, err := client.WriteString(keycmd.BeltKey + "x\r"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(typed); return strings.Contains(string(b), "x") })
	if b, _ := os.ReadFile(typed); strings.Contains(string(b), "matchblox") || strings.Contains(string(b), "belt") {
		t.Errorf("the belt's answer was typed: %q", b)
	}
}

func TestAMarkElsewhereTypesNothing(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	typed := t.TempDir() + "/typed"
	tmux("new-session", "-d", "-s", "work", "cat -v > "+typed)
	tmux(MarkKeyArgv()[1:]...)
	client := attach(t, sock, "work")
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	if _, err := client.WriteString(keycmd.MarkKey + "x\r"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(typed); return strings.Contains(string(b), "x") })
	if b, _ := os.ReadFile(typed); strings.Contains(string(b), "matchblox") {
		t.Errorf("the mark was typed: %q", b)
	}
}

// TestATerminalThatComesToTheConsoleTellsIt: a second terminal attaches, and
// one switches over from another session; each time the console hears it at
// once, so it announces the marks before the person presses a key.
func TestATerminalThatComesToTheConsoleTellsIt(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(ViewerHookArgv()[1:]...)
	tmux("new-session", "-d", "-s", "work", "cat")
	viewer := eventLine(uv.UnknownApcEvent(keycmd.ViewerKey))
	count := func() int {
		n := 0
		for _, l := range paneRead(t, got) {
			if l == viewer {
				n++
			}
		}
		return n
	}
	attach(t, sock, Home)
	waitFor(t, func() bool { return count() >= 1 }) // the attach and its session change may both tell
	time.Sleep(200 * time.Millisecond)
	before := count()
	attach(t, sock, "work")
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 2 })
	time.Sleep(200 * time.Millisecond)
	if n := count(); n != before {
		t.Fatalf("a terminal of another session told the console: %d, want %d", n, before)
	}
	for _, tty := range clientTTYs(tmux) {
		if strings.Contains(tmux("display-message", "-p", "-c", tty, "#{session_name}"), "work") {
			tmux("switch-client", "-c", tty, "-t", Home)
		}
	}
	waitFor(t, func() bool { return count() > before })
}

// TestATerminalElsewhereTellsTheConsoleNothing: the hook runs only at the
// console; a terminal that attaches to another session types nothing there.
func TestATerminalElsewhereTellsTheConsoleNothing(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	typed := t.TempDir() + "/typed"
	tmux("new-session", "-d", "-s", "work", "cat -v > "+typed)
	tmux(ViewerHookArgv()[1:]...)
	client := attach(t, sock, "work")
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	if _, err := client.WriteString("x\r"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(typed); return strings.Contains(string(b), "x") })
	if b, _ := os.ReadFile(typed); strings.Contains(string(b), "matchblox") {
		t.Errorf("the hook typed into another session: %q", b)
	}
}

// TestHomeListSkipsAControlClient: a pane stream's control client on a
// console's session is no terminal there, so the phone may take that
// console back; a real terminal still counts.
func TestHomeListSkipsAControlClient(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return string(out)
	}
	tmux("new-session", "-d", "-s", Home, "cat")
	tmux("new-session", "-d", "-s", Home+"-2", "cat")
	attach(t, sock, Home)
	waitFor(t, func() bool { return len(clientTTYs(tmux)) == 1 })
	tmuxtest.Control(t, sock, Home+"-2", "-f", "ignore-size")

	got := ParseHomeList(tmux(HomeListArgv()[1:]...))
	if n, ok := got[Home+"-2"]; !ok || n != 0 {
		t.Errorf("%s-2 with a control client: %d terminals (listed %v), want 0", Home, n, ok)
	}
	if got[Home] != 1 {
		t.Errorf("%s with a terminal: %d, want 1", Home, got[Home])
	}
}

// TestAControlClientSendsNoViewerKey: a pane stream's control client that
// attaches to an agent's session tells the console nothing.
func TestAControlClientSendsNoViewerKey(t *testing.T) {
	sock, tmux, got := consolePane(t)
	tmux(ViewerHookArgv()[1:]...)
	tmux("new-session", "-d", "-s", "work", "cat")
	viewer := eventLine(uv.UnknownApcEvent(keycmd.ViewerKey))
	tmuxtest.Control(t, sock, "work", "-f", "ignore-size")
	time.Sleep(300 * time.Millisecond)
	for _, l := range paneRead(t, got) {
		if l == viewer {
			t.Fatal("a control client on an agent's session told the console")
		}
	}
}

// TestAPersonsControlModeTerminalCounts: tmux -CC on a terminal's tty
// (iTerm2's integration) is a terminal of its session; a piped control
// client beside it still is not.
func TestAPersonsControlModeTerminalCounts(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return string(out)
	}
	tmux("new-session", "-d", "-s", Home, "cat")
	tmuxtest.Control(t, sock, Home, "-f", "ignore-size")
	tmuxtest.ControlTerminal(t, sock, Home)
	if got := ParseHomeList(tmux(HomeListArgv()[1:]...))[Home]; got != 1 {
		t.Errorf("%s with a control-mode terminal and a piped control client: %d terminals, want 1", Home, got)
	}
}

// TestConsoleRunsOnlyWhileItsPaneLives: a console session whose console
// pane is gone, with only the view beside it left, or one a shell took
// over under the same name, runs no console. A phone sent there saw a bare
// prompt, and no console moved it to the session it opened (2026-12-02).
func TestConsoleRunsOnlyWhileItsPaneLives(t *testing.T) {
	sock := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runs := func() bool { t.Helper(); return ConsoleRuns(tmux(ConsoleRunsArgv("matchblox-3")[1:]...)) }
	console := tmux("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "matchblox-3", "sleep", "600")
	tmux("split-window", "-d", "-t", console, "sleep", "600")
	if runs() {
		t.Fatal("a session whose console never marked its pane runs a console")
	}
	tmux(ConsoleMarkArgv(console)[1:]...)
	if !runs() {
		t.Fatal("the marked console pane is not seen")
	}
	tmux("kill-pane", "-t", console)
	if runs() {
		t.Fatal("the view left beside a gone console counts as a console")
	}
	tmux("kill-session", "-t", "=matchblox-3")
	tmux("new-session", "-d", "-s", "matchblox-3", "sleep", "600")
	if runs() {
		t.Fatal("a shell under the console's name counts as a console")
	}
}
