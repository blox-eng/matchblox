package app

import (
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/remote"
)

// pressClose is prefix x on pane: tmux hands the console the pane's id.
func pressClose(t *testing.T, m Model, tm *besideTmux, pane string) (Model, string) {
	t.Helper()
	before := len(tm.calls)
	next, cmd := m.Update(uv.UnknownApcEvent(keycmd.ClosePrefix + pane + "\x1b\\"))
	m = feed(t, next.(Model), cmd)
	return m, strings.Join(tm.lines()[before:], "\n")
}

func respawnedLast(tm *besideTmux) string {
	l := tm.lines()
	for i := len(l) - 1; i >= 0; i-- {
		if strings.HasPrefix(l[i], "respawn-pane") {
			return l[i]
		}
	}
	return ""
}

func noAgentEnds(t *testing.T, ran string) {
	t.Helper()
	for _, not := range []string{"kill-session", "kill -TERM", "kill-server"} {
		if strings.Contains(ran, not) {
			t.Fatalf("a close ran %q: %q", not, ran)
		}
	}
}

func TestPrefixXClosesOneChainPane(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, "kindle-web", "flint-auth", "hearth-api", "spark-search"))
	if !slices.Equal(m.chain.panes, []string{"%9", "%21", "%22", "%23"}) {
		t.Fatalf("chain panes %q", m.chain.panes)
	}
	gone := m.chain.on[2]
	m, ran := pressClose(t, m, tm, "%22")
	if !strings.Contains(ran, "kill-pane -t %22") || !strings.Contains(ran, "@matchblox_chain %9 %21 %23") {
		t.Fatalf("after prefix x: %q", ran)
	}
	noAgentEnds(t, ran)
	if m.chain == nil || len(m.chain.on) != 3 || slices.Contains(m.chain.on, gone) {
		t.Fatalf("chain %+v", m.chain)
	}
	if n := strings.Count(plainFrame(m), "▸"); n != 3 {
		t.Fatalf("%d members marked on screen:\n%s", n, plainFrame(m))
	}
}

func TestPrefixXOnTheAgentPaneOfAChain(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, loginNames...))
	m, ran := pressClose(t, m, tm, "%9")
	at := strings.Index(ran, "@matchblox_beside %21")
	if at < 0 || at > strings.Index(ran, "kill-pane -t %9") {
		t.Fatalf("want %%21 named the agent pane before %%9 closes: %q", ran)
	}
	noAgentEnds(t, ran)
	if m.beside != "%21" || m.chain == nil || !slices.Equal(m.chain.panes, []string{"%21", "%22"}) {
		t.Fatalf("beside %q, chain %+v", m.beside, m.chain)
	}
}

func TestPrefixXOnTheLastViewLeavesTheHint(t *testing.T) {
	m, tm := shownAt(t, "kindle-web", "160")
	m = enter(t, m)
	m, ran := pressClose(t, m, tm, "%9")
	hint := strings.Join(append([]string{"respawn-pane -k -t %9 --"}, remote.BesideShell()...), " ")
	if !strings.Contains(ran, hint) || strings.Contains(ran, "kill-pane") {
		t.Fatalf("after prefix x: %q", ran)
	}
	noAgentEnds(t, ran)
	if m.besideShows != (paneKey{}) {
		t.Fatalf("shows %v after the close", m.besideShows)
	}
	enter(t, chooseNamed(t, m, "flint-auth"))
	if tm.count("split-window -h") != 1 || !strings.HasPrefix(respawnedLast(tm), "respawn-pane -k -t %9 -- /bin/sh") || !strings.Contains(respawnedLast(tm), "flint-auth") {
		t.Fatalf("the next ⏎ did not show flint-auth in %%9: %q", tm.lines())
	}
}

func TestPrefixXClosesAnOrphanPane(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%30"}})
	m, ran := pressClose(t, m, tm, "%30")
	if !strings.Contains(ran, "kill-pane -t %30") || strings.Contains(ran, "kill-pane -t %9") || strings.Contains(ran, "respawn-pane") {
		t.Fatalf("after prefix x on an orphan: %q", ran)
	}
	_, ran = pressClose(t, m, tm, "%50") // a pane of another window
	if strings.Contains(ran, "kill-pane") {
		t.Fatalf("a pane outside the console's window closed: %q", ran)
	}
}

func TestPrefixXOnTheListClosesNothing(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true, header: "%8", bar: "%6", own: []string{"%8", "%6"}})
	for _, pane := range []string{"%1", "%8", "%6"} {
		m.noticeText = ""
		var ran string
		m, ran = pressClose(t, m, tm, pane)
		if strings.Contains(ran, "kill-pane") || strings.Contains(ran, "respawn-pane") {
			t.Fatalf("prefix x on %s ran %q", pane, ran)
		}
		if m.noticeText != listStays {
			t.Fatalf("prefix x on %s: notice %q", pane, m.noticeText)
		}
	}
}

// TestPrefixXKeepsANarrowWindowOnePane: tmux unzooms a window as its
// zoomed pane closes, and a phone would show every pane at once.
func TestPrefixXKeepsANarrowWindowOnePane(t *testing.T) {
	m, tm := besideConsoleWith(t, chainOf(t, loginNames...), 40, 50, &besideTmux{winW: "70", alive: true})
	m.opt.Socket = "/tmp/tmux-1000/default"
	next, cmd := key(chooseNamed(t, m, "kindle-web"), "g")
	m = afterChoice(next, cmd)
	_, ran := pressClose(t, m, tm, "%21")
	if !strings.Contains(ran, "kill-pane -t %21") || !strings.Contains(ran, "resize-pane -Z") {
		t.Fatalf("after prefix x on a narrow window: %q", ran)
	}
}

func TestPrefixXOnAChainOfTwoLeavesOneView(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, "kindle-web", "flint-auth"))
	stays := m.chain.on[0]
	m, ran := pressClose(t, m, tm, "%21")
	if !strings.Contains(ran, "kill-pane -t %21") || !strings.Contains(ran, "set-option -wu -t %1 @matchblox_chain") {
		t.Fatalf("after prefix x: %q", ran)
	}
	if m.chain != nil || m.besideShows != stays {
		t.Fatalf("chain %+v, shows %v, want %v", m.chain, m.besideShows, stays)
	}
}
