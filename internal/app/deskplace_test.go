package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
)

// TestAFootPartOpensWhereItIsSeen: on the desk the tips and the setup step
// opened in a chat's place that the desk does not draw. Nothing showed, and
// the hidden place took every key.
func TestAFootPartOpensWhereItIsSeen(t *testing.T) {
	for press, want := range map[string]string{footTips: "TIPS", footSetup: "SET UP", footExited: "EXITED · 1"} {
		m, tm := deskSheet(t, 160, "160")
		m.snap.Exited = []sample.Exited{{PID: 77, Parent: 7, ParentComm: "sh"}}
		m.recs = fixtureState().Recommendations[:2]
		m.doors = []doors.Door{{ID: "claude", Title: "Add the Claude Code hooks", Why: "matchblox hears when Claude Code waits."}}
		next, cmd := m.openFoot(press)
		// the zoom follows any message
		m = feed(t, next.(Model), cmd)
		m, tm2 := deskResize(t, m, tm)
		if !tm2.ran(remote.ZoomArgv("%1", true)) {
			t.Fatalf("%s: the window is not lent: %q", press, tm2.lines())
		}
		frame, at := plainFrame(m), -1
		for _, l := range strings.Split(frame, "\n") {
			if before, _, ok := strings.Cut(l, want); ok {
				at = ansi.StringWidth(before)
				break
			}
		}
		if at < listWide {
			t.Fatalf("%s: %q starts at column %d, want it past the list:\n%s", press, want, at, frame)
		}
		if !strings.Contains(frame, "esc") {
			t.Errorf("%s names no way back:\n%s", press, frame)
		}
		tm2.calls = nil
		nx, c := key(m, "esc")
		m = feed(t, nx.(Model), c)
		if m.sidePlace != placeChat || !tm2.ran(remote.ZoomArgv("%1", false)) {
			t.Errorf("%s: esc does not give the agent back: %q", press, tm2.lines())
		}
	}
}

// wideDesk is deskSheet with its window's size known.
func wideDesk(t *testing.T) (Model, *besideTmux) {
	t.Helper()
	m, tm := deskSheet(t, 40, "160")
	m.winW, m.winH = 160, 50
	m.recs = fixtureState().Recommendations[:2]
	m.doors = []doors.Door{{ID: "claude", Title: "Add the Claude Code hooks", Why: "matchblox hears when Claude Code waits."}}
	return m, tm
}

// TestTheBarShowsTheFootsParts: the tips and the setup steps crowded the
// list's 40 columns while the bar under it was almost empty.
func TestTheBarShowsTheFootsParts(t *testing.T) {
	m, _ := wideDesk(t)
	foot, _ := m.sideFoot(40)
	if got := strings.TrimSpace(ansi.Strip(foot)); got != "+ new" {
		t.Errorf("the list's foot %q, want + new only", got)
	}
	bar := newFrame("bar", m)
	bar.barFoot = m.footForBar()
	line := ansi.Strip(bar.barLine(160))
	for _, want := range []string{"✧ 2 tips", "! 1 setup", "? keys"} {
		if !strings.Contains(line, want) {
			t.Fatalf("bar %q, missing %q", line, want)
		}
	}
	for text, want := range map[string]string{"✧ 2 tips": footTips, "! 1 setup": footSetup, "? keys": tapKeys} {
		before, _, _ := strings.Cut(line, text)
		if got := bar.barPress(ansi.StringWidth(before)+1, 160); got != want {
			t.Errorf("a tap on %q presses %q, want %q", text, got, want)
		}
	}
	if w := ansi.StringWidth(bar.barLine(100)); w > 100 {
		t.Errorf("a bar of 100 columns draws %d", w)
	}
}

func TestATapOnTheBarOpensThePart(t *testing.T) {
	for act, open := range map[string]func(Model) bool{
		footTips:  func(m Model) bool { return m.sidePlace == placeTips },
		footSetup: func(m Model) bool { return m.sidePlace == placeSetup },
		tapKeys:   func(m Model) bool { return m.keySheet != nil },
	} {
		m, tm := wideDesk(t)
		tm.calls = nil
		cmd := m.takeCog(act)
		if m = feed(t, m, cmd); !open(m) {
			t.Errorf("%s opens nothing", act)
		}
		if !tm.ran([]string{"tmux", "select-pane", "-t", "%1"}) {
			t.Errorf("%s leaves the keys in the bar: %q", act, tm.lines())
		}
	}
}

// TestAnOlderConsoleSaysSoOnTheBar: the desk draws no key line, so after an
// update nothing said that R starts the console again.
func TestAnOlderConsoleSaysSoOnTheBar(t *testing.T) {
	m, _ := wideDesk(t)
	m.newer, m.startsAgain = "R start again · service v2, console v1", true
	bar := newFrame("bar", m)
	bar.barFoot = m.footForBar()
	line := ansi.Strip(bar.barLine(160))
	before, _, ok := strings.Cut(line, "R start again")
	if !ok || bar.barPress(ansi.StringWidth(before)+1, 160) != tapAgain {
		t.Fatalf("bar %q does not start the console again", line)
	}
}

// TestATapOnAFrameGivesTheListTheKeys: tmux gives the keys to the pane a
// tap lands in, and the header and the bar read none, so every key was dead
// after a tap on an empty part of them.
func TestATapOnAFrameGivesTheListTheKeys(t *testing.T) {
	for _, kind := range []string{"header", "bar"} {
		for name, msg := range map[string]tea.Msg{
			"tap": tea.MouseClickMsg{X: 5, Button: tea.MouseLeft},
			"key": tea.KeyPressMsg{Code: 'q', Text: "q"},
		} {
			var ran []string
			f := newFrame(kind, New(Options{NoMotion: true, Conn: newFake(), Pane: "%2", Tmux: func(args ...string) (string, error) {
				ran = append(ran, strings.Join(args, " "))
				if args[len(args)-1] == sample.ConsoleOption {
					return "%1", nil
				}
				if args[0] == "display" {
					return args[3], nil
				}
				return "", nil
			}}))
			f.width = 160
			_, cmd := f.Update(msg)
			for _, m := range cmdMsgs(cmd) {
				_ = m
			}
			if !strings.Contains(strings.Join(ran, "\n"), "select-pane -t %1") {
				t.Errorf("%s, %s: the keys stay in the frame: %q", kind, name, ran)
			}
		}
	}
}

func TestQQuitsFromTheDesksList(t *testing.T) {
	m, _ := wideDesk(t)
	if m = pressOn(m, "q"); !m.quitting {
		t.Fatalf("q does not quit the desk: %q", m.noticeText)
	}
}

// TestQDoesNotQuitTheSidebar: q quits only where the bar says the keys. In
// a list beside one agent, and on Pocket, a stray q closed the console.
func TestQDoesNotQuitTheSidebar(t *testing.T) {
	for name, set := range map[string]func(*Model){
		"two panes": func(m *Model) { m.winW, m.winH = 90, 50 },
		"pocket":    func(m *Model) { m.winW, m.winH = 120, 30; pocketOnly(m) },
	} {
		m, _ := besideConsoleWith(t, boardFixture(t), 40, 50, &besideTmux{winW: "90", winH: "50"})
		set(&m)
		if slices.ContainsFunc(m.keyItems(), func(it keyItem) bool { return it.does == "quit matchblox" }) {
			t.Errorf("%s: the keys sheet says q quits", name)
		}
		if m = pressOn(m, "q"); m.quitting {
			t.Errorf("%s: q quits", name)
		}
	}
}

// TestTheBarKeepsThePartsAt100Columns: the list keeps only + new, so what
// the bar has no room for must still be named, the update before the plan.
func TestTheBarKeepsThePartsAt100Columns(t *testing.T) {
	for _, again := range []bool{true, false} {
		says, press := "R start again", tapAgain
		if !again {
			says, press = "quit and reopen", ""
		}
		for _, mode := range []string{"LIST", "AGENT"} {
			for w := 100; w <= 160; w++ {
				m, _ := wideDesk(t)
				m.newer, m.startsAgain = says+" · service v0.89.0, console v0.88.0", again
				bar := newFrame("bar", m)
				bar.barMode, bar.barFoot = mode, m.footForBar()
				line := ansi.Strip(bar.barLine(w))
				before, _, ok := strings.Cut(line, says)
				if !ok || bar.barPress(ansi.StringWidth(before)+1, w) != press {
					t.Fatalf("%s, %d columns: no %q: %q", mode, w, says, line)
				}
				left := 0
				for _, part := range []string{"! 1 setup", "✧ 2 tips"} {
					if !strings.Contains(line, part) {
						left++
					}
				}
				if left > 0 && !strings.Contains(line, "+"+strconv.Itoa(left)+" more") {
					t.Fatalf("%s, %d columns: %d parts left out unsaid: %q", mode, w, left, line)
				}
				if got := ansi.StringWidth(line); got != w {
					t.Fatalf("%s: a bar of %d columns draws %d: %q", mode, w, got, line)
				}
			}
		}
	}
}

// TestCtrlQFromTheTipsGivesTheDeskBack: the place stayed open and kept the
// window lent, so the agent took all of it.
func TestCtrlQFromTheTipsGivesTheDeskBack(t *testing.T) {
	m, tm := deskSheet(t, 160, "160")
	m.recs = fixtureState().Recommendations[:2]
	next, cmd := m.openFoot(footTips)
	m = feed(t, next.(Model), cmd)
	m, tm = deskResize(t, m, tm)
	tm.calls = nil
	next, cmd = key(m, "ctrl+q")
	m = feed(t, next.(Model), cmd)
	if m.sidePlace != placeChat || !tm.ran(remote.ZoomArgv("%1", false)) {
		t.Fatalf("place %v, the window stays lent: %q", m.sidePlace, tm.lines())
	}
}

func TestATapOnTheBarEndsTheSearch(t *testing.T) {
	for _, act := range []string{footTips, tapKeys, "usage"} {
		m, _ := wideDesk(t)
		m = pressOn(m, "/")
		if m = feed(t, m, m.takeCog(act)); m.searching {
			t.Errorf("%s: the keys stay in the search", act)
		}
	}
}
