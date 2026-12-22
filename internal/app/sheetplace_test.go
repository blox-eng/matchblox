package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/remote"
)

// deskSheet is a beside console in a window of w columns, its list pane 40
// wide, after keys, with the zoom they ask for done.
func deskSheet(t *testing.T, w int, winW string, keys ...string) (Model, *besideTmux) {
	t.Helper()
	st := boardFixture(t)
	st.Logins = loginsState().Logins
	m, tm := besideConsoleWith(t, st, 40, 50, &besideTmux{winW: winW, winH: "50", agent: "\n\n\nagent says hello\n"})
	m.deskFrame = true
	tm.calls = nil
	for _, k := range keys {
		next, cmd := key(m, k)
		m = feed(t, next.(Model), cmd)
	}
	next, cmd := m.Update(tea.WindowSizeMsg{Width: w, Height: 50})
	return feed(t, next.(Model), cmd), tm
}

// TestSheetsTakeTheAgentsPlace: Machine and the accounts drew in the list's
// 40 columns and covered it. They draw beside it, over the agent's pane.
func TestSheetsTakeTheAgentsPlace(t *testing.T) {
	for want, keys := range map[string][]string{"ACCOUNTS · 5": {",", "a"}, "USAGE": {","}} {
		m, tm := deskSheet(t, 160, "160", keys...)
		if !tm.ran(remote.ZoomArgv("%1", true)) {
			t.Fatalf("%q: no zoom of the console: %q", keys, tm.lines())
		}
		frame, at := plainFrame(m), -1
		for _, l := range strings.Split(frame, "\n") {
			if before, _, ok := strings.Cut(l, want); ok {
				at = ansi.StringWidth(before)
				break
			}
		}
		if at < listWide {
			t.Errorf("%s starts at column %d, want it past the list:\n%s", want, at, frame)
		}
		if !strings.Contains(frame, "kindle-web") {
			t.Errorf("%s hides the list:\n%s", want, frame)
		}
		if strings.Contains(frame, "agent says hello") {
			t.Errorf("the agent's screen shows through %s:\n%s", want, frame)
		}
		if !strings.Contains(frame, "esc back") {
			t.Errorf("%s names no way back:\n%s", want, frame)
		}
	}
}

func TestAClosedSheetGivesTheAgentBack(t *testing.T) {
	m, tm := deskSheet(t, 160, "160", ",", "a")
	tm.calls = nil
	next, cmd := key(m, "esc")
	m = feed(t, next.(Model), cmd)
	if tm.ran(remote.ZoomArgv("%1", false)) || m.cogSheet == nil {
		t.Fatalf("esc in the accounts does not come back to Machine in its place: %q", tm.lines())
	}
	next, cmd = key(m, "esc")
	feed(t, next.(Model), cmd)
	if !tm.ran(remote.ZoomArgv("%1", false)) || !tm.ran(remote.ListWidthArgv("%1", listWide)) {
		t.Fatalf("the window is not given back: %q", tm.lines())
	}
}

func TestASheetInANarrowWindowTakesThePane(t *testing.T) {
	m, _ := deskSheet(t, 60, "60", ",", "a")
	if x, w := m.sheetPlace(60); x != 0 || w != 60 {
		t.Errorf("the sheet draws at %d, %d wide", x, w)
	}
}

// deskResize gives the list's pane the window's width, as the zoom does.
func deskResize(t *testing.T, m Model, tm *besideTmux) (Model, *besideTmux) {
	t.Helper()
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	return feed(t, next.(Model), cmd), tm
}
