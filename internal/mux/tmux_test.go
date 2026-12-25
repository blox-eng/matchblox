package mux

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// listFormat is today's pane list plus the tty, the dead flag, and the
// dead pane's exit status and signal.
const listFormat = "#{pane_id}\t#{session_name}:#{window_index}.#{pane_index}\t#{window_name}\t#{pane_pid}\t#{pane_current_command}\t#{pane_current_path}\t#{socket_path}\t#{pid}\t#{@matchblox-jump}\t#{start_time}\t#{pane_tty}\t#{pane_dead}\t#{pane_dead_status}\t#{pane_dead_signal}"

func TestTmuxTypeEscapesAFinalSemicolon(t *testing.T) {
	want := []string{"tmux", "send-keys", "-t", "%1", "-l", "--", `a\;`}
	if got := (Tmux{}).Type("%1", "a;"); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	want = []string{"tmux", "-L", "matchblox", "send-keys", "-t", "%1", "-l", "--", "a;b"}
	if got := (Tmux{}).Type("%1@matchblox", "a;b"); !slices.Equal(got, want) {
		t.Fatalf("on a server: got %q, want %q", got, want)
	}
}

func TestTmuxKeysPressKeyNames(t *testing.T) {
	want := []string{"tmux", "send-keys", "-t", "%1", "C-u", "Enter"}
	if got := (Tmux{}).Keys("%1", "C-u", "Enter"); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	want = []string{"tmux", "-L", "matchblox", "send-keys", "-t", "%2", "Enter"}
	if got := (Tmux{}).Keys("%2@matchblox", "Enter"); !slices.Equal(got, want) {
		t.Fatalf("on a server: got %q, want %q", got, want)
	}
}

func TestTmuxInModeReadsDisplayMessage(t *testing.T) {
	var ran []string
	m := Tmux{Run: func(argv []string) (string, error) { ran = argv; return "1\n", nil }}
	in, err := m.InMode("%1")
	if err != nil || !in {
		t.Fatalf("in = %v, %v", in, err)
	}
	if want := []string{"tmux", "display-message", "-p", "-t", "%1", "#{pane_in_mode}"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	m.Run = func([]string) (string, error) { return "0\n", nil }
	if in, err := m.InMode("%1"); err != nil || in {
		t.Fatalf("not in a mode: %v, %v", in, err)
	}
}

func TestTmuxScreensUsesItsCapture(t *testing.T) {
	m := Tmux{Capture: func(ps []string) map[string]string { return map[string]string{ps[0]: "screen"} }}
	if got := m.Screens([]string{"%1"}); got["%1"] != "screen" {
		t.Fatalf("got %q", got)
	}
}

func TestTmuxMarkSetsAndTakesOffThePaneOption(t *testing.T) {
	var ran [][]string
	m := Tmux{Run: func(argv []string) (string, error) { ran = append(ran, argv); return "", nil }}
	if err := m.Mark("%1", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Mark("%4@matchblox", false); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"tmux", "set-option", "-p", "-t", "%1", "@matchblox_match", "1"},
		{"tmux", "-L", "matchblox", "set-option", "-p", "-u", "-t", "%4", "@matchblox_match"},
	}
	if !slices.EqualFunc(ran, want, slices.Equal) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
}

func TestTmuxLoadPutsTheTextOnStdinAndPasteIsBracketed(t *testing.T) {
	var ran [][]string
	var in string
	m := Tmux{
		Run:   func(argv []string) (string, error) { ran = append(ran, argv); return "", nil },
		RunIn: func(argv []string, stdin string) error { ran = append(ran, argv); in = stdin; return nil },
	}
	if err := m.Load("%4@matchblox", "matchblox-paste-1", "a\nb;"); err != nil {
		t.Fatal(err)
	}
	if err := m.Drop("%1", "matchblox-paste-1"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"tmux", "-L", "matchblox", "load-buffer", "-b", "matchblox-paste-1", "-"},
		{"tmux", "delete-buffer", "-b", "matchblox-paste-1"},
	}
	if !slices.EqualFunc(ran, want, slices.Equal) || in != "a\nb;" {
		t.Fatalf("ran %q with %q, want %q", ran, in, want)
	}
	if got, want := m.Paste("%1", "matchblox-paste-1"), []string{"tmux", "paste-buffer", "-p", "-d", "-b", "matchblox-paste-1", "-t", "%1"}; !slices.Equal(got, want) {
		t.Fatalf("paste %q, want %q", got, want)
	}
}

func TestTmuxTypedAtIsTheLatestKeyOfAClientOnThePane(t *testing.T) {
	var ran []string
	m := Tmux{Run: func(argv []string) (string, error) {
		ran = argv
		return "1700000000 %1\n1700000100 %1\n1700000500 %2\ncan't find session: gone\n", nil
	}}
	if got := m.TypedAt("%1"); !got.Equal(time.Unix(1700000100, 0)) {
		t.Fatalf("TypedAt = %v", got)
	}
	if want := []string{"tmux", "list-clients", "-F", "#{?" + PipedClient + ",,#{client_activity} #{pane_id}}"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	if got := m.TypedAt("%3"); !got.IsZero() {
		t.Fatalf("no client on %%3: %v", got)
	}
	m.TypedAt("%4@matchblox")
	if want := []string{"tmux", "-L", "matchblox", "list-clients", "-F", "#{?" + PipedClient + ",,#{client_activity} #{pane_id}}"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	m.Run = func([]string) (string, error) { return "", errors.New("no server") }
	if got := m.TypedAt("%1"); !got.IsZero() {
		t.Fatalf("no server: %v", got)
	}
}

func TestKillStepsTermOnlyThePanePid(t *testing.T) {
	got := (Tmux{}).Kill("%1", 99)
	want := [][]string{
		{"tmux", "kill-pane", "-t", "%1"},
		{"kill", "-TERM", "99"},
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("got %q, want %q", got, want)
	}
	only := (Tmux{}).Kill("%1", 0)
	if !slices.EqualFunc(only, [][]string{want[0]}, slices.Equal) {
		t.Fatalf("pid 0 is the pane only: %q", only)
	}
	if neg := (Tmux{}).Kill("%1", -1); !slices.EqualFunc(neg, [][]string{want[0]}, slices.Equal) {
		t.Fatalf("negative pid is the pane only: %q", neg)
	}
	on := (Tmux{}).Kill("%4@matchblox", 99)
	wantOn := [][]string{
		{"tmux", "-L", "matchblox", "kill-pane", "-t", "%4"},
		{"kill", "-TERM", "99"},
	}
	if !slices.EqualFunc(on, wantOn, slices.Equal) {
		t.Fatalf("server: got %q, want %q", on, wantOn)
	}
}

func TestStartErrorOmitsEnvValues(t *testing.T) {
	const secret = "sk-test"
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	ran := false
	m := Tmux{Run: func([]string) (string, error) {
		ran = true
		return "", errors.New("start failed: " + secret)
	}}
	steps := m.Start(Start{
		Name:     "api",
		Dir:      "/work",
		Env:      []string{"ANTHROPIC_API_KEY=" + secret},
		Argv:     []string{"claude", "--name", "api"},
		Detached: true,
	})
	if ran {
		t.Fatal("Start returns steps for Actions.Do; it does not run")
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("log holds the env value: %q", logs.String())
	}
	for _, step := range steps {
		for _, word := range step {
			if strings.Contains(word, secret) && word != "ANTHROPIC_API_KEY="+secret {
				t.Fatalf("env value leaked into %q", word)
			}
		}
	}
	want := [][]string{{
		"env", "-u", "GIT_TERMINAL_PROMPT", "-u", "GIT_SSH_COMMAND", "-u", "MATCHBLOX_HOME",
		"tmux", "new-session", "-d", "-s", "api", "-n", "api", "-c", "/work",
		"-e", "ANTHROPIC_API_KEY=" + secret,
		"claude", "--name", "api",
	}}
	if !slices.EqualFunc(steps, want, slices.Equal) {
		t.Fatalf("got %q, want %q", steps, want)
	}

	stoker := (Tmux{Server: "matchblox"}).Start(Start{
		Name: "stoker", Dir: "/home/builder", Argv: []string{"claude"},
		Detached: true, EmptyExit: true,
	})
	wantStoker := [][]string{{
		"env", "-u", "GIT_TERMINAL_PROMPT", "-u", "GIT_SSH_COMMAND", "-u", "MATCHBLOX_HOME",
		"tmux", "-L", "matchblox", "-f", os.DevNull,
		"new-session", "-d", "-s", "stoker", "-c", "/home/builder",
		"claude", ";", "set-option", "-s", "exit-empty", "on",
	}}
	if !slices.EqualFunc(stoker, wantStoker, slices.Equal) {
		t.Fatalf("stoker: got %q, want %q", stoker, wantStoker)
	}
}

func TestRespawnKeepsPaneID(t *testing.T) {
	got := (Tmux{}).Respawn("%3", "/work", nil, []string{"codex"})
	want := [][]string{{
		"tmux", "respawn-pane", "-k", "-t", "%3", "-c", "/work",
		"env", "-u", "GIT_TERMINAL_PROMPT", "-u", "GIT_SSH_COMMAND", "-u", "MATCHBLOX_HOME",
		"codex",
	}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, step := range got {
		if slices.Contains(step, "new-session") {
			t.Fatalf("respawn opened a session: %q", got)
		}
	}
	on := (Tmux{}).Respawn("%3@matchblox", "/work", []string{"FOO=bar"}, []string{"claude"})
	wantOn := [][]string{{
		"tmux", "-L", "matchblox", "respawn-pane", "-k", "-t", "%3", "-c", "/work",
		"env", "-u", "GIT_TERMINAL_PROMPT", "-u", "GIT_SSH_COMMAND", "-u", "MATCHBLOX_HOME",
		"FOO=bar", "claude",
	}}
	if !slices.EqualFunc(on, wantOn, slices.Equal) {
		t.Fatalf("server: got %q, want %q", on, wantOn)
	}
}

func TestRenameNamesTheWindow(t *testing.T) {
	got := (Tmux{}).Rename("%1", "api")
	want := [][]string{{"tmux", "rename-window", "-t", "%1", "api"}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("got %q, want %q", got, want)
	}
	on := (Tmux{}).Rename("%4@matchblox", "api")
	wantOn := [][]string{{"tmux", "-L", "matchblox", "rename-window", "-t", "%4", "api"}}
	if !slices.EqualFunc(on, wantOn, slices.Equal) {
		t.Fatalf("server: got %q, want %q", on, wantOn)
	}
	for _, step := range append(got, on...) {
		if slices.Contains(step, "send-keys") || slices.Contains(step, "rename-session") {
			t.Fatalf("rename did more than the window: %q", step)
		}
	}
}

func TestRenameSessionNamesTheSessionOfThePane(t *testing.T) {
	if got, want := (Tmux{}).RenameSession("%1", "api"), []string{"tmux", "rename-session", "-t", "%1", "api"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{}).RenameSession("%4@matchblox", "api")
	if want := []string{"tmux", "-L", "matchblox", "rename-session", "-t", "%4", "api"}; !slices.Equal(got, want) {
		t.Fatalf("server: got %q, want %q", got, want)
	}
}

func TestNewWindowOpensAWindowOfTheClientsServer(t *testing.T) {
	if got, want := (Tmux{}).NewWindow("", "/work/api"), []string{"tmux", "new-window", "-c", "/work/api"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{}).NewWindow("swap", "", "sudo", "sh", "-c", "swapoff -a")
	if want := []string{"tmux", "new-window", "-n", "swap", "sudo", "sh", "-c", "swapoff -a"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestOutputRunsTheArgsOnThatServer(t *testing.T) {
	var got []string
	m := Tmux{Server: "matchblox", Run: func(argv []string) (string, error) { got = argv; return "ok", nil }}
	out, err := m.Output(context.Background(), "list-clients", "-F", "#{client_tty}")
	want := []string{"tmux", "-L", "matchblox", "list-clients", "-F", "#{client_tty}"}
	if err != nil || out != "ok" || !slices.Equal(got, want) {
		t.Fatalf("got %q %q %v, want %q", got, out, err, want)
	}
}

func TestHasSessionAsksForThatName(t *testing.T) {
	if got, want := (Tmux{}).HasSession("api"), []string{"tmux", "has-session", "-t", "=api"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{Server: "matchblox"}).HasSession("stoker")
	if want := []string{"tmux", "-L", "matchblox", "has-session", "-t", "=stoker"}; !slices.Equal(got, want) {
		t.Fatalf("server: got %q, want %q", got, want)
	}
}

func TestKillSessionEndsThatName(t *testing.T) {
	if got, want := (Tmux{}).KillSession("api"), []string{"tmux", "kill-session", "-t", "=api"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{Server: "matchblox"}).KillSession("stoker")
	want := []string{"tmux", "-L", "matchblox", "kill-session", "-t", "=stoker"}
	if !slices.Equal(got, want) {
		t.Fatalf("server: got %q, want %q", got, want)
	}
	got = (Tmux{Server: "matchblox", Socket: "/tmp/mb.sock"}).KillSession("api")
	want = []string{"tmux", "-S", "/tmp/mb.sock", "kill-session", "-t", "=api"}
	if !slices.Equal(got, want) {
		t.Fatalf("socket: got %q, want %q", got, want)
	}
}

func TestListWithNoTmuxIsEmpty(t *testing.T) {
	missing := Tmux{LookPath: func(string) (string, error) { return "", errors.New("tmux not found") }}
	panes, err := missing.List()
	if err != nil || len(panes) != 0 {
		t.Fatalf("no tmux: %d panes, err %v", len(panes), err)
	}
	// A Run that execs tmux itself and finds none is the same empty list.
	for name, list := range map[string]func(Tmux) ([]Pane, error){"List": Tmux.List, "ListStrict": Tmux.ListStrict} {
		notFound := Tmux{Run: func([]string) (string, error) { return "", &exec.Error{Name: "tmux", Err: exec.ErrNotFound} }}
		if panes, err := list(notFound); err != nil || len(panes) != 0 {
			t.Fatalf("%s, Run finds no tmux: %d panes, err %v", name, len(panes), err)
		}
	}

	exitErr := exec.Command("false").Run()
	var got [][]string
	gone := Tmux{
		LookPath: func(string) (string, error) { return "tmux", nil },
		Run: func(argv []string) (string, error) {
			got = append(got, slices.Clone(argv))
			return "no server", exitErr
		},
	}
	panes, err = gone.List()
	if err != nil || len(panes) != 0 {
		t.Fatalf("no server: %d panes, err %v", len(panes), err)
	}
	want := [][]string{
		{"tmux", "-u", "list-panes", "-a", "-F", listFormat},
	}
	gone.Server = "matchblox"
	if _, err := gone.List(); err != nil {
		t.Fatal(err)
	}
	want = append(want, []string{"tmux", "-u", "-L", "matchblox", "list-panes", "-a", "-F", listFormat})
	gone.Socket = "/tmp/mb.sock"
	if _, err := gone.List(); err != nil {
		t.Fatal(err)
	}
	want = append(want, []string{"tmux", "-u", "-S", "/tmp/mb.sock", "list-panes", "-a", "-F", listFormat})
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("ran %q, want %q", got, want)
	}

	gone.Run = func([]string) (string, error) { return "", errors.New("boom") }
	if _, err := gone.List(); err == nil {
		t.Fatal("a run error that is not an exit must stay")
	}
}

func TestListIsPerSocket(t *testing.T) {
	ownTmux(t)
	endServer(t, "")
	endServer(t, "matchblox")
	tmuxCmd(t, "", "new-session", "-d", "-s", "only-builder", "sleep", "60")
	tmuxCmd(t, "matchblox", "new-session", "-d", "-s", "only-stoker", "sleep", "60")

	stoker, err := (Tmux{Server: "matchblox"}).List()
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := paneSession(stoker, "only-builder"); ok {
		t.Fatalf("builder pane on the stoker socket: %+v", p)
	}
	p, ok := paneSession(stoker, "only-stoker")
	if !ok || !strings.HasSuffix(p.ID, "@matchblox") {
		t.Fatalf("stoker pane: %+v ok=%v", p, ok)
	}
	builder, err := (Tmux{}).List()
	if err != nil {
		t.Fatal(err)
	}
	home, ok := paneSession(builder, "only-builder")
	if !ok || strings.Contains(home.ID, "@") {
		t.Fatalf("builder pane: %+v ok=%v", home, ok)
	}
	if p, ok := paneSession(builder, "only-stoker"); ok {
		t.Fatalf("stoker pane on the builder socket: %+v", p)
	}
}

func TestListFieldsMatchPaneFormat(t *testing.T) {
	ownTmux(t)
	const server = "mb-fields"
	endServer(t, server)
	dir := t.TempDir()
	for _, k := range []string{"LANG", "LC_ALL", "LC_CTYPE", "LC_MESSAGES"} {
		t.Setenv(k, "")
	}
	tmuxCmd(t, server, "new-session", "-d", "-s", "fields", "-n", "desk", "-c", dir, "sleep", "60")
	tmuxCmd(t, server, "set-option", "-t", "=fields:", "@matchblox-jump", "1")
	tmuxCmd(t, server, "set-option", "-t", "fields", "remain-on-exit", "on")
	tmuxCmd(t, server, "split-window", "-t", "fields", "-d", "true")

	var panes []Pane
	deadline := time.Now().Add(2 * time.Second)
	for {
		var err error
		panes, err = (Tmux{Server: server}).List()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := paneByDead(panes, false); ok {
			if _, ok := paneByDead(panes, true); ok {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("panes = %+v", panes)
		}
		time.Sleep(20 * time.Millisecond)
	}
	live, _ := paneByDead(panes, false)
	dead, _ := paneByDead(panes, true)
	assertPaneFormat(t, server, live, dir)
	if live.Command != "sleep" || live.Window != "desk" || live.Target != "fields:0.0" || live.Jump != "1" || live.Dead {
		t.Fatalf("live pane: %+v", live)
	}
	if !dead.Dead || !strings.HasSuffix(dead.ID, "@"+server) || dead.ServerPID != live.ServerPID {
		t.Fatalf("dead pane: %+v", dead)
	}
}

func assertPaneFormat(t *testing.T, server string, p Pane, dir string) {
	t.Helper()
	bare, ok := strings.CutSuffix(p.ID, "@"+server)
	if !ok || !strings.HasPrefix(bare, "%") {
		t.Fatalf("id %q", p.ID)
	}
	// The end mark keeps a live pane's empty status and signal from the trim.
	got := strings.TrimSuffix(tmuxCmd(t, server, "display-message", "-p", "-t", bare, listFormat+"\tend"), "\tend")
	f := strings.Split(got, "\t")
	if len(f) != 14 {
		t.Fatalf("format fields %d: %q", len(f), got)
	}
	pid, err := strconv.Atoi(f[3])
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != OnServer(f[0], server) || p.Target != f[1] || p.Window != f[2] || p.PID != pid || p.Command != f[4] || p.Path != f[5] || p.Socket != f[6] || p.ServerPID != f[7] || p.Jump != f[8] || p.ServerStart != f[9] || p.TTY != f[10] || p.Dead != (f[11] == "1") ||
		strconv.Itoa(p.DeadStatus) != cmp.Or(f[12], "0") || strconv.Itoa(p.DeadSignal) != cmp.Or(f[13], "0") {
		t.Fatalf("pane %+v, format %q", p, f)
	}
	if p.PID <= 0 || p.Path != dir || p.Socket == "" || p.ServerPID == "" || p.ServerPID == strconv.Itoa(p.PID) || p.TTY == "" || p.Jump != "1" {
		t.Fatalf("pane %+v", p)
	}
	if _, err := strconv.ParseInt(p.ServerStart, 10, 64); err != nil {
		t.Fatalf("start %q", p.ServerStart)
	}
}

func paneSession(panes []Pane, session string) (Pane, bool) {
	for _, p := range panes {
		name, _, _ := strings.Cut(p.Target, ":")
		if name == session {
			return p, true
		}
	}
	return Pane{}, false
}

func paneByDead(panes []Pane, dead bool) (Pane, bool) {
	for _, p := range panes {
		if p.Dead == dead {
			return p, true
		}
	}
	return Pane{}, false
}

func ownTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
}

func endServer(t *testing.T, server string) {
	t.Helper()
	t.Cleanup(func() {
		argv := []string{"kill-server"}
		if server != "" {
			argv = append([]string{"-L", server}, argv...)
		}
		_ = exec.Command("tmux", argv...).Run() //nolint:gosec // no socket on purpose: the builder's own server, which TestMain moved into a scratch TMUX_TMPDIR
	})
}

func tmuxCmd(t *testing.T, server string, args ...string) string {
	t.Helper()
	argv := []string{"-f", os.DevNull}
	if server != "" {
		argv = append([]string{"-L", server}, argv...)
	}
	argv = append(argv, args...)
	out, err := exec.Command("tmux", argv...).CombinedOutput() //nolint:gosec // no socket on purpose: "" is the builder's own server, which TestMain moved into a scratch TMUX_TMPDIR
	if err != nil {
		t.Fatalf("tmux %q: %v\n%s", argv, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestSplitEdgeOpensAOneRowPaneAbove(t *testing.T) {
	ownTmux(t)
	const server = "mb-split-edge"
	endServer(t, server)
	tmuxCmd(t, server, "new-session", "-d", "-s", "edge", "-x", "80", "-y", "24", "sleep", "60")
	target := tmuxCmd(t, server, "display", "-p", "-t", "edge:", "#{pane_id}")

	got, err := (Tmux{Server: server}).SplitEdge(target, []string{"sleep", "60"}, "above", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, id := SplitPane(got)
	if !strings.HasPrefix(id, "%") {
		t.Fatalf("got %q, want a %% pane id", got)
	}
	h := tmuxCmd(t, server, "display", "-p", "-t", id, "#{pane_height}")
	if h != "1" {
		t.Fatalf("pane height = %s, want 1", h)
	}
}

func TestSplitReturnsNewPaneID(t *testing.T) {
	ownTmux(t)
	const server = "mb-split"
	endServer(t, server)
	tmuxCmd(t, server, "new-session", "-d", "-s", "splitme", "sleep", "60")

	got, err := (Tmux{Server: server}).Split("splitme", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	_, id := SplitPane(got)
	if !strings.HasPrefix(id, "%") || strings.ContainsAny(got, " \n") {
		t.Fatalf("got %q, want a %% pane id", got)
	}
	if n := len(strings.Fields(tmuxCmd(t, server, "list-panes", "-t", "splitme", "-F", "#{pane_id}"))); n != 2 {
		t.Fatalf("session has %d panes, want 2", n)
	}
}

func TestSplitBuildsTheSplitWindowArgv(t *testing.T) {
	var got []string
	tm := Tmux{Server: "matchblox", Run: func(argv []string) (string, error) {
		got = argv
		return "%7\n", nil
	}}
	id, err := tm.Split("work", []string{"claude", "--resume"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux", "-L", "matchblox", "split-window", "-t", "work", "-P", "-F", "#{pane_id}", "--", "claude", "--resume"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if id != "%7@matchblox" {
		t.Fatalf("got %q, want %q", id, "%7@matchblox")
	}
}

func TestSplitErrorsWithoutAPaneID(t *testing.T) {
	tm := Tmux{Run: func([]string) (string, error) { return "\n", nil }}
	if id, err := tm.Split("work", nil); err == nil {
		t.Fatalf("got id %q and no error", id)
	}
	tm = Tmux{Run: func([]string) (string, error) { return "", errors.New("no server") }}
	if _, err := tm.Split("work", nil); err == nil {
		t.Fatal("run error was swallowed")
	}
}

func TestFocusArgvSelectsThePane(t *testing.T) {
	got := (Tmux{}).Focus("%3")
	want := [][]string{
		{"tmux", "select-window", "-t", "%3"},
		{"tmux", "select-pane", "-t", "%3"},
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("got %q, want %q", got, want)
	}
	on := (Tmux{}).Focus("%3@matchblox")
	wantOn := [][]string{
		{"tmux", "-L", "matchblox", "select-window", "-t", "%3"},
		{"tmux", "-L", "matchblox", "select-pane", "-t", "%3"},
	}
	if !slices.EqualFunc(on, wantOn, slices.Equal) {
		t.Fatalf("server: got %q, want %q", on, wantOn)
	}
	for _, step := range append(got, on...) {
		if slices.Contains(step, "attach-session") {
			t.Fatalf("focus attached: %q", step)
		}
	}
}

func TestAttachNamesTheSession(t *testing.T) {
	if got, want := (Tmux{}).Attach("api"), []string{"tmux", "attach-session", "-t", "api"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{Server: "matchblox"}).Attach("stoker")
	if want := []string{"tmux", "-L", "matchblox", "attach-session", "-t", "stoker"}; !slices.Equal(got, want) {
		t.Fatalf("server: got %q, want %q", got, want)
	}
	got = (Tmux{Socket: "/tmp/s"}).Attach("api")
	if want := []string{"tmux", "-S", "/tmp/s", "attach-session", "-t", "api"}; !slices.Equal(got, want) {
		t.Fatalf("socket: got %q, want %q", got, want)
	}
}

func TestCallerReadsTMUX_PANE(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	if got := (Tmux{}).Caller(); got != "%9" {
		t.Fatalf("got %q, want %%9", got)
	}
	t.Setenv("TMUX_PANE", "")
	if got := (Tmux{}).Caller(); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestLastClientPicksTheLatestActivity(t *testing.T) {
	var got []string
	tm := Tmux{Run: func(argv []string) (string, error) {
		got = argv
		return "100 50 /dev/pts/1\n300 200 /dev/pts/2\nbad line\n200 150 /dev/pts/3\n", nil
	}}
	tty, at, err := tm.LastClient("console")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux", "list-clients", "-t", "=console", "-F", "#{client_activity} #{client_created} #{client_tty}"}
	if !slices.Equal(got, want) {
		t.Fatalf("argv: got %q, want %q", got, want)
	}
	if tty != "/dev/pts/2" || !at.Equal(time.Unix(200, 0)) {
		t.Fatalf("got %q %v, want /dev/pts/2 and the created time 200", tty, at)
	}
}

func TestLastClientSkipsUnparseableLines(t *testing.T) {
	for _, none := range []string{"", "\n", "x y z\nnot-a-number 1 /dev/ttys1\n1 not-a-number /dev/ttys1\n1700000100 /dev/ttys003\n"} {
		tm := Tmux{Run: func([]string) (string, error) { return none, nil }}
		tty, at, err := tm.LastClient("console")
		if err != nil || tty != "" || !at.IsZero() {
			t.Errorf("%q gave %q %v %v", none, tty, at, err)
		}
	}
}

func TestLastClientSwallowsATmuxError(t *testing.T) {
	tm := Tmux{Run: func([]string) (string, error) { return "", errors.New("no server running") }}
	tty, at, err := tm.LastClient("console")
	if err != nil || tty != "" || !at.IsZero() {
		t.Fatalf("got %q %v %v, want empty, zero and nil", tty, at, err)
	}
}

func TestListStrictTellsNoServerFromFailure(t *testing.T) {
	line := "%1\tapp:0.0\twin\t7\tsleep\t/\t\t\t\t\t/dev/pts/1\t0\t\t\n"
	for _, c := range []struct {
		name   string
		out    string
		err    error
		strict bool // ListStrict errors
		loose  bool // List errors
	}{
		{"lists", line, nil, false, false},
		{"no server", "", &exec.ExitError{Stderr: []byte("no server running on /tmp/tmux-1000/default\n")}, false, false},
		{"no socket", "", &exec.ExitError{Stderr: []byte("error connecting to /tmp/tmux-1000/default (No such file or directory)\n")}, false, false},
		{"killed", "", &exec.ExitError{}, true, false},
		{"protocol", "", &exec.ExitError{Stderr: []byte("protocol version mismatch (client 8, server 7)\n")}, true, false},
		{"permission", "", &exec.ExitError{Stderr: []byte("error connecting to /tmp/tmux-1000/default (Permission denied)\n")}, true, false},
		{"not exit error", "", errors.New("signal: killed"), true, true},
	} {
		m := Tmux{Run: func([]string) (string, error) { return c.out, c.err }}
		if _, err := m.ListStrict(); (err != nil) != c.strict {
			t.Errorf("%s: ListStrict error %v, want error %v", c.name, err, c.strict)
		}
		if _, err := m.List(); (err != nil) != c.loose {
			t.Errorf("%s: List error %v, want error %v", c.name, err, c.loose)
		}
	}
	none := Tmux{LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}
	if p, err := none.ListStrict(); p != nil || err != nil {
		t.Errorf("no tmux installed: %v, %v", p, err)
	}
}

func TestBesideBuildsTheSideBySideSplitArgv(t *testing.T) {
	var got []string
	tm := Tmux{Run: func(argv []string) (string, error) {
		got = argv
		return "%7\n", nil
	}}
	id, err := tm.Beside("%1", 75, []string{"/bin/sh", "-c", "read _"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux", "split-window", "-h", "-d", "-t", "%1", "-l", "75%", "-P", "-F", "#{pane_id}", "--", "/bin/sh", "-c", "read _"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if id != "%7" {
		t.Fatalf("got %q, want %%7", id)
	}
}

func TestBesideErrorsWithoutAPaneID(t *testing.T) {
	tm := Tmux{Run: func([]string) (string, error) { return "\n", nil }}
	if id, err := tm.Beside("%1", 60, nil); err == nil {
		t.Fatalf("got id %q and no error", id)
	}
	tm = Tmux{Run: func([]string) (string, error) { return "%abc\n", nil }}
	if id, err := tm.Beside("%1", 60, nil); err == nil {
		t.Fatalf("non-numeric pane id %q", id)
	}
	tm = Tmux{Run: func([]string) (string, error) { return "", errors.New("no server") }}
	if _, err := tm.Beside("%1", 60, nil); err == nil {
		t.Fatal("run error was swallowed")
	}
}

func TestAttachUsesThePaneServer(t *testing.T) {
	got := (Tmux{}).Attach("%3@matchblox")
	want := []string{"tmux", "-L", "matchblox", "attach-session", "-t", "%3"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := (Tmux{}).Attach("console"); !slices.Equal(got, []string{"tmux", "attach-session", "-t", "console"}) {
		t.Fatalf("session name: got %q", (Tmux{}).Attach("console"))
	}
}

func TestListSkipsALineWhoseWindowNameHasATab(t *testing.T) {
	// A tab in window_name would shift tty/dead if parsePanes kept going
	// after six fields.
	line := "%1\tapp:0.0\twin\twith\ttab\t7\tsleep\t/\t\t\t\t\t/dev/pts/1\t0\t\t\n"
	m := Tmux{Run: func([]string) (string, error) { return line, nil }}
	got, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v; a shifted line must not become a pane", got)
	}
}

func TestSwitchClientNamesThePane(t *testing.T) {
	if got, want := (Tmux{}).SwitchClient("%3"), []string{"tmux", "switch-client", "-t", "%3"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := (Tmux{}).SwitchClient("%3@matchblox")
	if want := []string{"tmux", "-L", "matchblox", "switch-client", "-t", "%3"}; !slices.Equal(got, want) {
		t.Fatalf("server: got %q, want %q", got, want)
	}
}

func TestViewCmdIsTheNestedClientsName(t *testing.T) {
	if got := (Tmux{}).ViewCmd(); got != "tmux" {
		t.Fatalf("got %q, want tmux", got)
	}
}

// TestListWithRunNeedsNoTmuxOnPath: a replacement Run stands in for tmux, so
// List, and ListStrict, must not look for tmux on PATH first. A machine with
// no tmux still runs the service tests.
func TestListWithRunNeedsNoTmuxOnPath(t *testing.T) {
	for name, list := range map[string]func(Tmux) ([]Pane, error){
		"List":       Tmux.List,
		"ListStrict": Tmux.ListStrict,
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			tm := Tmux{
				LookPath: func(string) (string, error) { return "", errors.New("no tmux on PATH") },
				Run: func([]string) (string, error) {
					calls++
					return "%1\ts:0.0\tw\t42\tbash\t/tmp\t\t\t\t\t/dev/pts/1\t0\t\t\n", nil
				},
			}
			panes, err := list(tm)
			if err != nil || calls != 1 || len(panes) != 1 {
				t.Fatalf("panes %v, err %v, Run calls %d: want one pane from one Run call", panes, err, calls)
			}
		})
	}
}

// TestPaneActsOnAServerStayOnIt: one Tmux is one socket. A pane id with no
// @server suffix acts on the socket of the Tmux that holds it.
func TestPaneActsOnAServerStayOnIt(t *testing.T) {
	named := Tmux{Server: "matchblox"}
	if got := named.Kill("%3", 0)[0]; !slices.Equal(got, []string{"tmux", "-L", "matchblox", "kill-pane", "-t", "%3"}) {
		t.Fatalf("Kill on a server: got %q", got)
	}
	sock := Tmux{Socket: "/tmp/s"}
	if got := sock.Paste("%3", "b"); !slices.Equal(got[:3], []string{"tmux", "-S", "/tmp/s"}) || !slices.Contains(got, "paste-buffer") {
		t.Fatalf("Paste on a socket: got %q", got)
	}
	// A suffix still names its own server.
	if got := named.Kill("%3@other", 0)[0]; !slices.Equal(got, []string{"tmux", "-L", "other", "kill-pane", "-t", "%3"}) {
		t.Fatalf("suffix: got %q", got)
	}
}

func TestTmuxActivePanesSkipsStaleAndPipedClients(t *testing.T) {
	var ran []string
	m := Tmux{Run: func(argv []string) (string, error) {
		ran = argv
		// A piped client's line is blank; %2's last key is two minutes old.
		return "1700000100 %1\n\n1699999980 %2\n1700000120 %3\n1700000130 %1\n", nil
	}}
	got := m.ActivePanes(time.Unix(1700000100, 0))
	if want := []string{"%1", "%3"}; !slices.Equal(got, want) {
		t.Fatalf("ActivePanes = %q, want %q", got, want)
	}
	if want := []string{"tmux", "list-clients", "-F", "#{?" + PipedClient + ",,#{client_activity} #{pane_id}}"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	m.Run = func([]string) (string, error) { return "", errors.New("no server") }
	if got := m.ActivePanes(time.Unix(0, 0)); len(got) != 0 {
		t.Fatalf("no server: %q", got)
	}
}

// TestMuxParsePanesExact14: a pane line is exactly the 14 fields of
// PaneFormat, its dead status and signal last; an empty one is 0. A tab
// in the window name shifts every field after it, so that line is refused.
func TestMuxParsePanesExact14(t *testing.T) {
	got := parsePanes("%1\tapp:0.0\twin\t7\tsleep\t/\t\t\t\t\t/dev/pts/1\t1\t\t9\n"+
		"%2\tapp:0.1\twin\t8\tsleep\t/\t\t\t\t\t/dev/pts/2\t1\t3\t\n"+
		"%3\tapp:0.2\twin\twith\ttab\t9\tsleep\t/\t\t\t\t\t/dev/pts/3\t1\t\t9\n"+
		"%4\tapp:0.3\twin\t10\tsleep\t/\t\t\t\t\t/dev/pts/4\t0\n"+
		"%5\tapp:0.4\twin\t11\tsleep\t/\t\t\t\t\t/dev/pts/5\t1\t\t\n", "")
	if len(got) != 3 {
		t.Fatalf("got %+v, want the three 14-field lines", got)
	}
	if p := got[2]; p.ID != "%5" || !p.Dead || !p.DeadUntold || got[0].DeadUntold || got[1].DeadUntold {
		t.Fatalf("a dead pane with no status and no signal: %+v", got)
	}
	if p := got[0]; p.ID != "%1" || !p.Dead || p.DeadStatus != 0 || p.DeadSignal != 9 {
		t.Fatalf("killed pane: %+v", p)
	}
	if p := got[1]; p.ID != "%2" || !p.Dead || p.DeadStatus != 3 || p.DeadSignal != 0 {
		t.Fatalf("exited pane: %+v", p)
	}
}

func TestKeepOnExitSetsAndUnsetsThePanesOwnOption(t *testing.T) {
	on := strings.Join(Tmux{}.KeepOnExit("%4", true), " ")
	off := strings.Join(Tmux{}.KeepOnExit("%4", false), " ")
	if !strings.HasSuffix(on, "set-option -p -t %4 remain-on-exit on") || !strings.HasSuffix(off, "set-option -p -u -t %4 remain-on-exit") {
		t.Fatalf("on = %q, off = %q", on, off)
	}
}
