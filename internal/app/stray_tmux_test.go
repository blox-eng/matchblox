//go:build linux

package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/remote"
)

// TestAStrayViewLeavesTheAgentWindowUsable: a view pane the console no
// longer names (a kill that timed out on a busy machine) still runs a
// nested client on the agent's window. Squeezed to one column, it sizes
// that window to one column (#688). The next show closes it and gives the
// window its size back; the agent stays.
func TestAStrayViewLeavesTheAgentWindowUsable(t *testing.T) {
	e := newDeskEnv(t, "160", "40")
	agent := e.tmux("new-session", "-d", "-s", "ux-pass", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}", "sleep", "600")
	other := e.tmux("new-session", "-d", "-s", "ux-other", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}", "sleep", "600")
	m := e.start(t)
	sock := e.tmux("display", "-p", "#{socket_path}")

	j := remote.Jump{Pane: agent, Prefix: "C-b", ID: "0688abcd", Outer: true}
	split := []string{"split-window", "-d", "-h", "-t", m.beside, "-P", "-F", "#{pane_id}"}
	stray := e.tmux(append(split, remote.ViewArgv(j, "ux-pass", sock)...)...)
	placeholder := e.tmux(append(split, remote.BesideShell()...)...)
	jump := remote.JumpSessionName(j.ID)
	e.waitUntil(t, "the stray view attaches", func() bool { return e.hasSession(jump) })
	e.tmux("resize-pane", "-t", stray, "-x", "1")
	e.waitUntil(t, "the agent window takes the stray view's one column", func() bool { return e.windowWidth(agent) == 1 })

	st := boardFixture(t)
	st.Sessions[0].Name, st.Sessions[0].Pane, st.Sessions[0].Host = "ux-other", other, ""
	next, _ := m.Update(stateMsg(st))
	m = next.(Model)
	m.opt.Socket = sock
	m = chooseNamed(t, m, "ux-other")
	next, cmd := key(m, "enter")
	_ = untilShown(t, next.(Model), cmd)

	// The show may outlast the console's wait for a command and finish after it.
	e.waitUntil(t, "the stray view pane leaves the console's window", func() bool { return !e.live(stray) })
	e.waitUntil(t, "the stray placeholder pane leaves the console's window", func() bool { return !e.live(placeholder) })
	e.waitUntil(t, "the stray view's jump session ends", func() bool { return !e.hasSession(jump) })
	e.waitUntil(t, "the agent window gets its size back", func() bool { return e.windowWidth(agent) > 1 })
	if !e.live(agent) {
		t.Fatal("the agent pane of ux-pass was killed")
	}
}

func (e deskEnv) windowWidth(pane string) int {
	out, err := e.run("display", "-p", "-t", pane, "#{window_width}")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n
}

func (e deskEnv) waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(tmuxWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s: not within %s", what, tmuxWait)
}
