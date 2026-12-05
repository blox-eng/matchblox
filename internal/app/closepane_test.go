package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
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

// viewStart is how tmux shows a view's start command: the ended view waits
// in sh.
var viewStart = `/bin/sh -c "n=$1; shift; printf '\\n%s ` + remote.ViewMark + `\\n' \"\$m\"" sh flint-auth`

func TestPrefixXClosesAnOrphanPane(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%30"}, cmd: "sh", start: viewStart})
	m, ran := pressClose(t, m, tm, "%30")
	if !strings.Contains(ran, "kill-pane -t %30") || strings.Contains(ran, "kill-pane -t %9") || strings.Contains(ran, "respawn-pane") {
		t.Fatalf("after prefix x on an orphan: %q", ran)
	}
	m.noticeText = ""
	m, ran = pressClose(t, m, tm, "%50") // a pane of another window
	if strings.Contains(ran, "kill-pane") || strings.Contains(ran, "resize-pane") {
		t.Fatalf("a pane outside the console's window closed: %q", ran)
	}
	if m.noticeText != notHere {
		t.Fatalf("notice %q", m.noticeText)
	}
}

// TestPrefixXLeavesAPaneThatShowsNoView: a pane the builder split in the
// console's window runs their own work, an ssh as a view does. tmux asked
// y/n before it closed.
func TestPrefixXLeavesAPaneThatShowsNoView(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%30"}, cmd: "ssh", start: "ssh prod"})
	m, ran := pressClose(t, m, tm, "%30")
	if strings.Contains(ran, "kill-pane") {
		t.Fatalf("prefix x closed a pane that shows no view: %q", ran)
	}
	if m.noticeText != noView {
		t.Fatalf("notice %q", m.noticeText)
	}
}

// TestPrefixXLeavesAnAgentInTheConsolesWindow: an agent can run in the
// console's own window. prefix x closes views, and never an agent.
func TestPrefixXLeavesAnAgentInTheConsolesWindow(t *testing.T) {
	m, tm := besideConsoleWith(t, chainOf(t, loginNames...), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%41"}, cmd: "tmux", start: viewStart})
	m, ran := pressClose(t, m, tm, "%41")
	if strings.Contains(ran, "kill-pane") {
		t.Fatalf("prefix x ended the agent in %%41: %q", ran)
	}
	if !strings.HasPrefix(m.noticeText, "flint-auth runs in this pane") {
		t.Fatalf("notice %q", m.noticeText)
	}
}

// TestPrefixXOnAChainOfOneLeavesTheHint: a chain view shows one pane when
// its other members run in the console's own window.
func TestPrefixXOnAChainOfOneLeavesTheHint(t *testing.T) {
	m, tm := besideConsoleWith(t, chainOf(t, "kindle-web", "flint-auth"), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%41"}})
	m.opt.Socket = "/tmp/tmux-1000/default"
	next, cmd := key(chooseNamed(t, m, "kindle-web"), "g")
	m = afterChoice(next, cmd)
	if m.chain == nil || len(m.chain.panes) != 1 {
		t.Fatalf("want a chain view of one, got %+v", m.chain)
	}
	m, ran := pressClose(t, m, tm, m.chain.panes[0])
	hint := strings.Join(append([]string{"respawn-pane -k -t %9 --"}, remote.BesideShell()...), " ")
	if !strings.Contains(ran, hint) || !strings.Contains(ran, "set-option -wu -t %1 @matchblox_chain") || strings.Contains(ran, "kill-pane") {
		t.Fatalf("after prefix x: %q", ran)
	}
	if m.chain != nil || m.besideShows != (paneKey{}) || m.beside != "%9" {
		t.Fatalf("chain %+v, shows %v, beside %q", m.chain, m.besideShows, m.beside)
	}
}

func TestPrefixXOnTheAgentPaneOfAChainOfTwo(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, "kindle-web", "flint-auth"))
	stays := m.chain.on[1]
	m, ran := pressClose(t, m, tm, "%9")
	at := strings.Index(ran, "@matchblox_beside %21")
	if at < 0 || at > strings.Index(ran, "kill-pane -t %9") || !strings.Contains(ran, "set-option -wu -t %1 @matchblox_chain") {
		t.Fatalf("after prefix x: %q", ran)
	}
	if m.chain != nil || m.beside != "%21" || m.besideShows != m.shownKey(stays.host, stays.pane) {
		t.Fatalf("chain %+v, beside %q, shows %v", m.chain, m.beside, m.besideShows)
	}
}

// TestPrefixXKeepsAnOpenReview: the review holds comments not yet sent.
func TestPrefixXKeepsAnOpenReview(t *testing.T) {
	m, tm := shownAt(t, "kindle-web", "160")
	m = enter(t, m)
	m.reviewing = &reviewOn{host: m.opt.Host, pane: "%2", name: "kindle-web"}
	m, ran := pressClose(t, m, tm, "%9")
	if strings.Contains(ran, "respawn-pane") || strings.Contains(ran, "kill-pane") {
		t.Fatalf("prefix x closed the review: %q", ran)
	}
	if m.reviewing == nil || m.noticeText != m.reviewStays() {
		t.Fatalf("reviewing %+v, notice %q", m.reviewing, m.noticeText)
	}
}

// TestPrefixXWaitsForAViewThatOpens: the view's end would name the pane
// again after the close.
func TestPrefixXWaitsForAViewThatOpens(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, loginNames...))
	m.showing = true
	m, ran := pressClose(t, m, tm, "%22")
	if strings.Contains(ran, "kill-pane") || len(m.chain.on) != 3 {
		t.Fatalf("a close ran while a view opens: %q, chain %+v", ran, m.chain)
	}
	if m.noticeText != viewOpens {
		t.Fatalf("notice %q", m.noticeText)
	}
}

// TestPrefixXWaitsForTheCloseBefore: each close writes the chain it saw,
// so a second one waits for the first.
func TestPrefixXWaitsForTheCloseBefore(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, "kindle-web", "flint-auth", "hearth-api", "spark-search"))
	next, first := m.Update(uv.UnknownApcEvent(keycmd.ClosePrefix + "%22\x1b\\"))
	next, second := next.(Model).Update(uv.UnknownApcEvent(keycmd.ClosePrefix + "%23\x1b\\"))
	m = feed(t, next.(Model), second)
	if m.noticeText != closing {
		t.Fatalf("notice %q", m.noticeText)
	}
	m = feed(t, m, first)
	if strings.Contains(strings.Join(tm.lines(), "\n"), "kill-pane -t %23") || !slices.Equal(m.chain.panes, []string{"%9", "%21", "%23"}) {
		t.Fatalf("chain %+v after %q", m.chain, tm.lines())
	}
	m, ran := pressClose(t, m, tm, "%23")
	if !strings.Contains(ran, "@matchblox_chain %9 %21") || strings.Contains(ran, "%22") {
		t.Fatalf("the second close: %q", ran)
	}
}

// TestAShowWaitsForTheClose: a ⏎ during a close would respawn the pane the
// close acts on, so it runs after the close.
func TestAShowWaitsForTheClose(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m.opt.Socket = "/tmp/tmux-1000/default"
	m = enter(t, chooseNamed(t, m, "flint-auth"))
	next, closing := m.Update(uv.UnknownApcEvent(keycmd.ClosePrefix + "%9\x1b\\"))
	before := len(tm.calls)
	m = enter(t, chooseNamed(t, next.(Model), "kindle-web"))
	if ran := strings.Join(tm.lines()[before:], "\n"); strings.Contains(ran, "respawn-pane") || m.showNext == nil {
		t.Fatalf("the show ran during the close: %q", ran)
	}
	m = feed(t, m, closing)
	ran := strings.Join(tm.lines()[before:], "\n")
	if shell, show := strings.Index(ran, "shows its agent here"), strings.Index(ran, "kindle-web"); shell < 0 || show < shell {
		t.Fatalf("the close and then the show: %q", ran)
	}
}

func TestAReviewWaitsForTheClose(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m = enter(t, chooseNamed(t, m, "flint-auth"))
	next, _ := m.Update(uv.UnknownApcEvent(keycmd.ClosePrefix + "%9\x1b\\"))
	before := len(tm.calls)
	next, cmd := chooseNamed(t, next.(Model), "flint-auth").askReview()
	m = feed(t, next.(Model), cmd)
	if ran := strings.Join(tm.lines()[before:], "\n"); strings.Contains(ran, "respawn-pane") || m.reviewing != nil || m.noticeText != reviewWaits {
		t.Fatalf("ran %q, notice %q", ran, m.noticeText)
	}
}

func TestPrefixXOnTheStartTextClosesNothingWhenTmuxDoesNotSay(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m.opt.Tmux = func(args ...string) (string, error) {
		if args[0] == "display" && args[len(args)-1] == "#{pane_start_command}" {
			return "", errors.New("server exited")
		}
		return tm.run(args...)
	}
	m, ran := pressClose(t, m, tm, "%9")
	if strings.Contains(ran, "respawn-pane") || !strings.Contains(m.flash, "the pane did not close") {
		t.Fatalf("ran %q, flash %q", ran, m.flash)
	}
}

// TestPrefixXSaysWhenThePaneDoesNotClose: the list keeps the pane until
// tmux closed it.
func TestPrefixXSaysWhenThePaneDoesNotClose(t *testing.T) {
	m, tm := chainShown(t, chainOf(t, loginNames...))
	m.opt.Tmux = func(args ...string) (string, error) {
		if args[0] == "kill-pane" {
			tm.calls = append(tm.calls, args)
			return "", errors.New("can't find pane: %22")
		}
		return tm.run(args...)
	}
	m, ran := pressClose(t, m, tm, "%22")
	if strings.Contains(ran, sample.ChainOption) {
		t.Fatalf("the chain was written for a pane that did not close: %q", ran)
	}
	if !slices.Equal(m.chain.panes, []string{"%9", "%21", "%22"}) || !strings.Contains(m.flash, "the pane did not close") {
		t.Fatalf("chain %+v, flash %q", m.chain, m.flash)
	}
}

// TestPrefixXClosesNothingWhenTmuxDoesNotNameTheFrame: a header or bar that
// tmux did not name is not taken as an orphan.
func TestPrefixXClosesNothingWhenTmuxDoesNotNameTheFrame(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true, own: []string{"%30"}, cmd: "tmux", start: viewStart})
	m.opt.Tmux = func(args ...string) (string, error) {
		if args[0] == "show-option" && args[len(args)-1] == sample.BarOption {
			tm.calls = append(tm.calls, args)
			return "", errors.New("server exited")
		}
		return tm.run(args...)
	}
	m, ran := pressClose(t, m, tm, "%30")
	if strings.Contains(ran, "kill-pane") || !strings.Contains(m.flash, "the pane did not close") {
		t.Fatalf("ran %q, flash %q", ran, m.flash)
	}
}

func TestPrefixXOnTheStartTextSaysSo(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m, ran := pressClose(t, m, tm, "%9")
	if strings.Contains(ran, "respawn-pane") || m.noticeText != noShow {
		t.Fatalf("ran %q, notice %q", ran, m.noticeText)
	}
}

func TestPrefixXSaysWhyNothingClosesWithNoAgentPane(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m.beside, m.opt.Beside = "", false
	m, ran := pressClose(t, m, tm, "%9")
	if strings.Contains(ran, "kill-pane") || strings.Contains(ran, "respawn-pane") || m.noticeText != noBeside {
		t.Fatalf("ran %q, notice %q", ran, m.noticeText)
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

// The review opens in the folder of its card, the checkout the agent
// pushed from, which the service acts in too: not the folder the agent
// started in.
func TestAReviewOpensInTheFolderOfItsCard(t *testing.T) {
	m, tm := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "160", alive: true})
	m = chooseNamed(t, m, "flint-auth")
	s, _ := m.sideChosen()
	m.homeReviews = []review.Summary{{Session: s.Name, Pane: s.Pane, Branch: "feature", Head: "3f9a2c1", State: "waits", Dir: "/work/flint-wt"}}
	next, cmd := m.askReview()
	feed(t, next.(Model), cmd)
	if r := respawnedLast(tm); !strings.Contains(r, " --dir /work/flint-wt") {
		t.Fatalf("the review ran %q, want it in /work/flint-wt, not %s", r, s.Cwd)
	}
}
