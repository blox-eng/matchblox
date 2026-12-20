package service

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// footers are the status lines Claude Code 2.1.337 draws under its input
// for each mode, by the mode's transcript name.
var footers = map[string]string{
	"auto":        "⏵⏵ auto mode on (shift+tab to cycle)",
	"default":     "⏸ manual mode on",
	"acceptEdits": "⏵⏵ accept edits on (shift+tab to cycle)",
	"plan":        "⏸ plan mode on (shift+tab to cycle)",
	// Not captured: the words follow the others'.
	"bypassPermissions": "⏵⏵ bypass permissions on (shift+tab to cycle)",
}

func footerScreen(mode string) string {
	return "● Done. The tests pass.\n\n──────────────────────\n❯ \n──────────────────────\n  " + footers[mode] + "\n"
}

// modePane is a fake Claude Code in a pane: each Shift+Tab moves it to the
// next mode of cycle, and its screen shows the mode it is in.
type modePane struct {
	mu      sync.Mutex
	cycle   []string
	at      int
	presses int
}

func (m *modePane) press() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.presses++
	m.at = (m.at + 1) % len(m.cycle)
}

func (m *modePane) pressed() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.presses
}

func (m *modePane) screen() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return footerScreen(m.cycle[m.at])
}

// modeDesk is viewDesk with viewAPI's pane run by a fake Claude Code that
// cycles through cycle, from its first mode.
func modeDesk(t *testing.T, cycle ...string) (*Service, *phoneReader, *modePane) {
	t.Helper()
	s, p := viewDesk(t, "")
	m := &modePane{cycle: cycle}
	s.ScreenOf = func(pane string) (string, bool, bool) {
		if pane != viewAPI.Pane {
			return "", false, false
		}
		return m.screen(), false, true
	}
	s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "BTab") && slices.Contains(argv, viewAPI.Pane) {
			m.press()
		}
		return nil
	}
	return s, p, m
}

func modeAct(pane string, x sample.Session, mode string) proto.Act {
	return proto.Act{RecID: proto.ModePrefix + pane, ID: sample.PhoneID(x), Text: mode}
}

func TestAModeFromAnUnpairedPhoneChangesNothing(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")

	stranger := chatHello
	stranger.Device = "ba9876543210"
	other := readPhone(helloOver(t, s, 0, stranger))
	if got := other.act(t, "m1", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != notPaired {
		t.Fatalf("an unpaired device: %q, want %q", got.Err, notPaired)
	}
	never := sample.Session{Pane: "%9", PID: 77, Start: 1, Agent: "claude"}
	if got := p.act(t, "m2", modeAct(never.Pane, never, "plan")); got.Err != notOnList {
		t.Fatalf("a session never shown: %q, want %q", got.Err, notOnList)
	}
	if got := p.act(t, "m3", modeAct("%9", viewAPI, "plan")); got.Err != notOnList {
		t.Fatalf("a pane the phone was not shown: %q, want %q", got.Err, notOnList)
	}
	if got := p.act(t, "m4", modeAct(viewWeb.Pane, viewAPI, "plan")); got.Err != notOnList {
		t.Fatalf("another listed session's pane: %q, want %q", got.Err, notOnList)
	}
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.act(t, "m5", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != notPaired {
		t.Fatalf("a revoked phone: %q, want %q", got.Err, notPaired)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d Shift+Tab presses reached the pane", n)
	}
}

func TestAModeThatIsNotTheAgentsIsRefused(t *testing.T) {
	_, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	for i, mode := range []string{"<script>", "", "Plan", "plan mode", "plan ", "yolo"} {
		got := p.act(t, fmt.Sprintf("bad%d", i), modeAct(viewAPI.Pane, viewAPI, mode))
		if !strings.Contains(got.Err, "is not a mode of") {
			t.Fatalf("mode %q: %q, want a refusal", mode, got.Err)
		}
	}
	if got := p.act(t, "cursor", modeAct(viewCursor.Pane, viewCursor, "plan")); !strings.Contains(got.Err, "is not a mode of") {
		t.Fatalf("a mode for cursor-agent: %q, want a refusal", got.Err)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d Shift+Tab presses reached the pane", n)
	}
}

func TestASwitchThatNeverArrivesStopsAfterFivePresses(t *testing.T) {
	_, p, m := modeDesk(t, "auto", "default", "acceptEdits") // no plan mode in this cycle
	got := p.act(t, "never", modeAct(viewAPI.Pane, viewAPI, "plan"))
	if want := "Couldn't switch to plan mode. Switch it in the terminal."; got.Err != want {
		t.Fatalf("got %q, want %q", got.Err, want)
	}
	if n := m.pressed(); n != 5 {
		t.Fatalf("%d presses, want 5", n)
	}
}

func TestTheModeSwitchStopsAtItsTarget(t *testing.T) {
	_, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	if got := p.act(t, "edits", confirmed(modeAct(viewAPI.Pane, viewAPI, "acceptEdits"))); got.Err != "" {
		t.Fatalf("to accept edits: %q", got.Err)
	}
	if n := m.pressed(); n != 2 {
		t.Fatalf("%d presses from auto to accept edits, want 2", n)
	}
	if got := p.act(t, "again", confirmed(modeAct(viewAPI.Pane, viewAPI, "acceptEdits"))); got.Err != "" || m.pressed() != 2 {
		t.Fatalf("the mode it is in: %q after %d presses", got.Err, m.pressed())
	}
}

// TestAModeSwitchPressesNothingAtAMenu: at a permission prompt the footer
// is gone, and Shift+Tab there would answer the prompt.
func TestAModeSwitchPressesNothingAtAMenu(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "plan")
	s.ScreenOf = func(string) (string, bool, bool) {
		return " Edit file\n Do you want to make this edit to calc.py?\n ❯ 1. Yes\n   2. Yes, allow all edits during this session (shift+tab)\n   3. No\n", false, true
	}
	if got := p.act(t, "menu", modeAct(viewAPI.Pane, viewAPI, "plan")); !strings.Contains(got.Err, "Couldn't switch to plan mode") {
		t.Fatalf("got %q, want a refusal", got.Err)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses at a menu", n)
	}
}

func confirmed(a proto.Act) proto.Act {
	a.Confirm = "y"
	return a
}

// TestAWideningModeNeedsConfirm: accept edits, auto and bypass run
// without asking, so the phone confirms them; plan and default need not.
func TestAWideningModeNeedsConfirm(t *testing.T) {
	for _, mode := range []string{"acceptEdits", "auto", "bypassPermissions"} {
		_, p, m := modeDesk(t, "plan", "default", "acceptEdits", "auto", "bypassPermissions")
		if got := p.act(t, "bare", modeAct(viewAPI.Pane, viewAPI, mode)); got.Err != "Runs without asking. Confirm to switch." {
			t.Fatalf("%s without confirm: %q", mode, got.Err)
		}
		if n := m.pressed(); n != 0 {
			t.Fatalf("%s without confirm: %d presses", mode, n)
		}
		if got := p.act(t, "confirmed", confirmed(modeAct(viewAPI.Pane, viewAPI, mode))); got.Err != "" {
			t.Fatalf("%s with confirm: %q", mode, got.Err)
		}
		if got := m.screen(); !strings.Contains(got, footers[mode]) && mode != "bypassPermissions" {
			t.Fatalf("%s with confirm: the pane shows %q", mode, got)
		}
	}
}

func TestANarrowingModeNeedsNoConfirm(t *testing.T) {
	_, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	for _, mode := range []string{"plan", "default"} {
		if got := p.act(t, mode, modeAct(viewAPI.Pane, viewAPI, mode)); got.Err != "" {
			t.Fatalf("%s: %q", mode, got.Err)
		}
		if got := m.screen(); !strings.Contains(got, footers[mode]) {
			t.Fatalf("%s: the pane shows %q", mode, got)
		}
	}
}
