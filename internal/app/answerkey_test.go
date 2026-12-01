package app

import (
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/menu"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// waitMatch is kindle-web, Claude Code, at a menu that waits for wait.
func waitMatch(wait string) sample.Session {
	s := boardMatch("kindle-web", time.Hour)
	s.Agent, s.Permits, s.LastLine, s.Wait = "claude", true, "Do you want to proceed?", wait
	return s
}

// waitConsole is waitMatch chosen, with the stoker on, screen on its chat
// for peekDead.
func waitConsole(t *testing.T, wait, screen string) Model {
	t.Helper()
	st := boardState(waitMatch(wait))
	st.Stoker = &proto.StokerView{Mode: proto.StokerMode{On: true}}
	m, clock := sideConsole(t, st)
	return showScreen(t, m, clock, screen)
}

func oneChoose(t *testing.T, m Model, want string) {
	t.Helper()
	s, _ := m.sideChosen()
	got := sent(m)
	if len(got) != 1 || got[0].RecID != proto.ChoosePrefix+s.Pane || got[0].Text != want || got[0].Confirm != "y" || got[0].PID != s.PID {
		t.Fatalf("sent %+v, want one choose of %q", got, want)
	}
}

func TestOneKeyApproves(t *testing.T) {
	screen := menuFile(t, "claude-bash-2.1.330.txt")
	m := pressOn(waitConsole(t, "approval", screen), "a")
	oneChoose(t, m, "1\x00Yes\x00"+menu.Sign(screen))
	if s, _ := m.sideChosen(); m.lines[paneOf(s)] != "" || !strings.HasPrefix(m.noticeText, "approved kindle-web · ") {
		t.Fatalf("line %q, notice %q", m.lines[paneOf(s)], m.noticeText)
	}
}

func TestOneKeyRejects(t *testing.T) {
	screen := menuFile(t, "claude-bash-2.1.330.txt")
	oneChoose(t, pressOn(waitConsole(t, "approval", screen), "n"), "4\x00No\x00"+menu.Sign(screen))
}

func TestOneKeyApprovesAPlanAndEscRejectsIt(t *testing.T) {
	screen := menuFile(t, "claude-plan-2.1.332.txt")
	oneChoose(t, pressOn(waitConsole(t, "plan", screen), "a"), "2\x00Yes, manually approve edits\x00"+menu.Sign(screen))
	oneChoose(t, pressOn(waitConsole(t, "plan", screen), "n"), "Escape\x00\x00"+menu.Sign(screen))
}

func TestTheApproveKeysLeadTheKeyLine(t *testing.T) {
	m := waitConsole(t, "approval", menuFile(t, "claude-bash-2.1.330.txt"))
	if got := m.sideKeyWords(); !strings.HasPrefix(got, "writing to kindle-web · a approve · n reject · ") {
		t.Fatalf("key line %q", got)
	}
}

func TestNoKeyRightAfterANewMenu(t *testing.T) {
	m, _ := sideConsole(t, boardState(waitMatch("approval")))
	s, _ := m.sideChosen()
	m.watchHost, m.watching = s.Host, s.Pane
	m.screen = proto.Screen{Pane: s.Pane, At: m.now(), Text: menuFile(t, "claude-bash-2.1.330.txt")}
	m = upd(t, m, noticeMsg{})
	for _, k := range []string{"a", "n"} {
		if m = pressOn(m, k); len(sent(m)) != 0 || m.noticeText != "not sent: kindle-web asks something new — look again" {
			t.Fatalf("%s within %v: sent %+v, notice %q", k, peekDead, sent(m), m.noticeText)
		}
	}
	if m.lines[paneOf(s)] != "" {
		t.Fatalf("the refused key typed %q", m.lines[paneOf(s)])
	}
}

func TestNoApproveOnDontAskAgainOnly(t *testing.T) {
	screen := "Bash command\n  rm -rf build/\nDo you want to proceed?\n❯ 1. Yes, and don't ask again for rm commands\n  2. No\n"
	m := waitConsole(t, "approval", screen)
	if got := m.sideKeyWords(); strings.Contains(got, "approve") || strings.Contains(got, "reject") {
		t.Fatalf("key line %q", got)
	}
	m = pressOn(m, "a")
	if s, _ := m.sideChosen(); len(sent(m)) != 0 || m.lines[paneOf(s)] != "a" {
		t.Fatalf("sent %+v, line %q", sent(m), m.lines[paneOf(s)])
	}
}

func TestAQuestionGetsNoApproveKey(t *testing.T) {
	m := waitConsole(t, "", "Which way?\n❯ 1. Yes\n  2. No\n")
	if got := m.sideKeyWords(); strings.Contains(got, "approve") {
		t.Fatalf("key line %q", got)
	}
	m = pressOn(m, "a")
	if s, _ := m.sideChosen(); len(sent(m)) != 0 || m.lines[paneOf(s)] != "a" {
		t.Fatalf("sent %+v, line %q", sent(m), m.lines[paneOf(s)])
	}
}

func TestATypedLineKeepsTheLetters(t *testing.T) {
	m := typeLine(waitConsole(t, "approval", menuFile(t, "claude-bash-2.1.330.txt")), "yes an")
	if s, _ := m.sideChosen(); len(sent(m)) != 0 || m.lines[paneOf(s)] != "yes an" {
		t.Fatalf("sent %+v, line %q", sent(m), m.lines[paneOf(s)])
	}
}

func TestNStillStopsTheNightElsewhere(t *testing.T) {
	m := waitConsole(t, "approval", menuFile(t, "claude-bash-2.1.330.txt"))
	m.toList()
	if m = pressOn(m, "n"); len(sent(m)) != 0 || m.sheet == nil || !m.sheet.night {
		t.Fatalf("n in the list: sent %+v, sheet %+v", sent(m), m.sheet)
	}
}

// beltTapOn is a tap on the belt's act key key from the client on tty.
func beltTapOn(t *testing.T, m Model, key, tty string) Model {
	t.Helper()
	next, cmd := m.Update(tapFrom(key, tty))
	return fed(next, cmd).(Model)
}

func TestATapFromAnotherTerminalDoesNothing(t *testing.T) {
	m := waitConsole(t, "approval", menuFile(t, "claude-bash-2.1.330.txt"))
	pocketAndDesk(&m)
	for _, k := range []string{"a", "n"} {
		if got := beltTapOn(t, m, k, beltDesk); len(sent(got)) != 0 || got.noticeText != "a belt tap from a terminal that is not on its Board layout" {
			t.Errorf("%s from the desk: sent %+v, notice %q", k, sent(got), got.noticeText)
		}
	}
}

func TestATapApprovesAtOnce(t *testing.T) {
	screen := menuFile(t, "claude-bash-2.1.330.txt")
	for _, focus := range []string{"line", "list"} {
		for key, want := range map[string]string{"a": "1\x00Yes\x00", "n": "4\x00No\x00"} {
			m := waitConsole(t, "approval", screen)
			pocketOnly(&m)
			if focus == "list" {
				m.toList()
			}
			oneChoose(t, beltTapOn(t, m, key, beltPhone), want+menu.Sign(screen))
		}
	}
}

func TestBeltSaysApproveAndReject(t *testing.T) {
	m := waitConsole(t, "approval", menuFile(t, "claude-bash-2.1.330.txt"))
	if got := m.beltValue(); got != "a,n,1,2,3;s,g" {
		t.Errorf("an approval: %q, want a,n,1,2,3;s,g", got)
	}
	if got := typeLine(m, "h").beltValue(); got != ";a,n,1,2,3,up,down,s,g" {
		t.Errorf("an approval, the line holds text: %q", got)
	}
	if got := waitConsole(t, "", "Which way?\n❯ 1. Yes\n  2. No\n").beltValue(); got != "1,2;s,g" {
		t.Errorf("a question: %q, want 1,2;s,g", got)
	}
}

func TestATapOnRejectWithNoApprovalStopsNoNight(t *testing.T) {
	m := waitConsole(t, "", "Which way?\n❯ 1. Yes\n  2. No\n")
	pocketOnly(&m)
	if got := beltTapOn(t, m, "n", beltPhone); len(sent(got)) != 0 || got.sheet != nil || got.noticeText != "no approval waits here" {
		t.Errorf("n on a question: sent %+v, sheet %+v, notice %q", sent(got), got.sheet, got.noticeText)
	}
}
