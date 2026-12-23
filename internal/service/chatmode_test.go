package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
// next mode of cycle, and its screen shows the mode it is in, each press
// lag late.
type modePane struct {
	mu      sync.Mutex
	cycle   []string
	presses []time.Time
	lag     time.Duration
	early   int // presses made while an earlier one did not show yet
}

func (m *modePane) press() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if n := len(m.presses); n > 0 && now.Sub(m.presses[n-1]) < m.lag {
		m.early++
	}
	m.presses = append(m.presses, now)
}

func (m *modePane) pressed() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.presses)
}

func (m *modePane) pressedEarly() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.early
}

// mode is the mode the agent is in, shown or not yet.
func (m *modePane) mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cycle[len(m.presses)%len(m.cycle)]
}

func (m *modePane) screen() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	shown := 0
	for _, at := range m.presses {
		if time.Since(at) >= m.lag {
			shown++
		}
	}
	return footerScreen(m.cycle[shown%len(m.cycle)])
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

// TestASwitchThatNeverArrivesEndsWhereItBegan: one turn of a cycle that
// lacks the mode leaves the agent in the mode it had.
func TestASwitchThatNeverArrivesEndsWhereItBegan(t *testing.T) {
	_, p, m := modeDesk(t, "auto", "default", "acceptEdits") // no plan mode in this cycle
	got := p.act(t, "never", modeAct(viewAPI.Pane, viewAPI, "plan"))
	if want := "Couldn't switch to plan mode: Claude is in auto mode now. It runs without asking. Switch it in the terminal."; got.Err != want {
		t.Fatalf("got %q, want %q", got.Err, want)
	}
	if n := m.pressed(); n != 3 || m.mode() != "auto" {
		t.Fatalf("%d presses to %q, want 3 back to auto", n, m.mode())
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

// working is x while its turn runs.
func working(x sample.Session) sample.Session {
	x.Status, x.Busy = "busy", true
	return x
}

// nextOf is the mode queued for x's pane, and why the last queued switch
// failed, as the service's doc gives them.
func nextOf(s *Service, x sample.Session) (next, failed string) {
	for _, ps := range proto.Phone(s.State().Doc, "").Sessions {
		if ps.Pane == x.Pane {
			return ps.Next, ps.ModeFailed
		}
	}
	return "", ""
}

// endTurn lists x at rest and runs the rest runner's mode switches.
func endTurn(t *testing.T, s *Service, x sample.Session) {
	t.Helper()
	publishSessions(s, nil, x, viewWeb, viewCursor)
	s.switchModesAtRest(t.Context())
}

func TestAModePickedMidTurnWaitsForTheTurnToEnd(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)

	got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan"))
	if got.Err != "" || got.Note != "plan mode after this turn" {
		t.Fatalf("a pick mid-turn: %+v", got)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses mid-turn", n)
	}
	if next, _ := nextOf(s, viewAPI); next != "plan" {
		t.Fatalf("queued %q, want plan", next)
	}
	eventually(t, "the phone sees the queued mode", func() bool {
		states := p.states()
		for _, ps := range states[len(states)-1].Sessions {
			if ps.Pane == viewAPI.Pane {
				return ps.Next == "plan"
			}
		}
		return false
	})

	s.switchModesAtRest(t.Context())
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses while the turn still runs", n)
	}

	endTurn(t, s, viewAPI)
	if got := m.screen(); !strings.Contains(got, footers["plan"]) {
		t.Fatalf("after the turn the pane shows %q", got)
	}
	if next, failed := nextOf(s, viewAPI); next != "" || failed != "" {
		t.Fatalf("after the switch: next %q, failed %q", next, failed)
	}
	s.switchModesAtRest(t.Context())
	if n := m.pressed(); n != 3 {
		t.Fatalf("%d presses, want the 3 from auto to plan once", n)
	}
}

func TestTheLatestPickMidTurnWins(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	for _, mode := range []string{"plan", "default"} {
		if got := p.act(t, mode, modeAct(viewAPI.Pane, viewAPI, mode)); got.Err != "" {
			t.Fatalf("%s: %q", mode, got.Err)
		}
	}
	if next, _ := nextOf(s, viewAPI); next != "default" {
		t.Fatalf("queued %q, want default", next)
	}
	endTurn(t, s, viewAPI)
	if got := m.screen(); !strings.Contains(got, footers["default"]) || m.pressed() != 1 {
		t.Fatalf("after %d presses the pane shows %q", m.pressed(), got)
	}
}

func TestPickingTheRunningModeMidTurnCancels(t *testing.T) {
	s, p, m := modeDesk(t, "default", "acceptEdits", "plan", "auto")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	if got := p.act(t, "back", modeAct(viewAPI.Pane, viewAPI, "default")); got.Err != "" {
		t.Fatalf("the running mode: %q", got.Err)
	}
	if next, _ := nextOf(s, viewAPI); next != "" {
		t.Fatalf("queued %q after picking the running mode", next)
	}
	endTurn(t, s, viewAPI)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses after a cancel", n)
	}
}

// TestAWideningPickMidTurnNeedsConfirm: the confirm is asked at the pick,
// never again when the queued switch runs.
func TestAWideningPickMidTurnNeedsConfirm(t *testing.T) {
	s, p, m := modeDesk(t, "default", "acceptEdits", "plan", "auto")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "bare", modeAct(viewAPI.Pane, viewAPI, "auto")); got.Err != "Runs without asking. Confirm to switch." {
		t.Fatalf("auto without confirm: %q", got.Err)
	}
	if next, _ := nextOf(s, viewAPI); next != "" {
		t.Fatalf("queued %q without confirm", next)
	}
	if got := p.act(t, "confirmed", confirmed(modeAct(viewAPI.Pane, viewAPI, "auto"))); got.Err != "" {
		t.Fatalf("auto with confirm: %q", got.Err)
	}
	if next, _ := nextOf(s, viewAPI); next != "auto" {
		t.Fatalf("queued %q, want auto", next)
	}
	endTurn(t, s, viewAPI)
	if got := m.screen(); !strings.Contains(got, footers["auto"]) {
		t.Fatalf("after the turn the pane shows %q", got)
	}
}

func TestAQueuedModeDiesWithItsAgent(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	restarted := viewAPI
	restarted.PID = 99
	endTurn(t, s, restarted)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses into a new agent", n)
	}
	if next, _ := nextOf(s, restarted); next != "" {
		t.Fatalf("queued %q for a new agent", next)
	}
}

// TestAQueuedSwitchThatFailsSaysSo: at a menu the footer is gone, so the
// switch presses nothing and the session carries the service's words.
func TestAQueuedSwitchThatFailsSaysSo(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	s.ScreenOf = func(string) (string, bool, bool) {
		return " Bash command\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n", false, true
	}
	endTurn(t, s, viewAPI)
	next, failed := nextOf(s, viewAPI)
	if next != "" || failed != "Couldn't switch to plan mode. Switch it in the terminal." {
		t.Fatalf("next %q, failed %q", next, failed)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses at a menu", n)
	}
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if _, failed := nextOf(s, viewAPI); failed != "" {
		t.Fatalf("a new turn still shows %q", failed)
	}
}

func TestAStrangerCannotQueueAMode(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	stranger := chatHello
	stranger.Device = "ba9876543210"
	other := readPhone(helloOver(t, s, 0, stranger))
	if got := other.act(t, "q1", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != notPaired {
		t.Fatalf("an unpaired device: %q", got.Err)
	}
	if got := p.act(t, "q2", modeAct("%9", viewAPI, "plan")); got.Err != notOnList {
		t.Fatalf("a pane the phone was not shown: %q", got.Err)
	}
	if next, _ := nextOf(s, viewAPI); next != "" {
		t.Fatalf("queued %q", next)
	}
	endTurn(t, s, viewAPI)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses", n)
	}
}

// TestAQueuedModeRunsBeforeAWaitingLine: a mate's line starts a turn, so
// the switch picked for the end of the last one presses first, and never
// after the line.
func TestAQueuedModeRunsBeforeAWaitingLine(t *testing.T) {
	mate := busyMate
	mate.PID, mate.Start = 21, 3
	h := newSendHost(t, mate)
	m := &modePane{cycle: []string{"default", "acceptEdits", "plan"}}
	h.s.ScreenOf = func(pane string) (string, bool, bool) {
		if pane != "%2" {
			return "", false, false
		}
		return m.screen(), false, true
	}
	run := h.s.Actions.Run
	h.s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "BTab") {
			m.press()
		}
		return run(argv)
	}
	x, _ := h.s.sessionAt("%2")
	if got := h.s.pickMode(t.Context(), x, "plan", picker{}); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	if res := h.send(t, "%2", "hi"); !strings.HasPrefix(res.Note, "queued for mate") {
		t.Fatalf("%+v", res)
	}
	idle := idleMate
	idle.PID, idle.Start = 21, 3
	h.publish(idle)
	h.s.restWork(t.Context(), night0)

	line, presses := -1, []int{}
	for i, argv := range h.keys() {
		switch {
		case slices.Contains(argv, "BTab"):
			presses = append(presses, i)
		case slices.Contains(argv, "-l") && line < 0:
			line = i
		}
	}
	if line < 0 || len(presses) != 2 {
		t.Fatalf("line at %d, presses at %v: %q", line, presses, h.keys())
	}
	if presses[len(presses)-1] > line {
		t.Fatalf("a press came after the line: presses %v, line %d", presses, line)
	}
}

// TestAQueuedSwitchWaitsWhileTheTurnRuns: the agent took a new turn
// between the rest the runner saw and the press: the switch waits.
func TestAQueuedSwitchWaitsWhileTheTurnRuns(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	pick := queuedOn(s, viewAPI.Pane)
	s.runNextMode(t.Context(), viewAPI.Pane, pick)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses mid-turn", n)
	}
	if next, _ := nextOf(s, viewAPI); next != "plan" {
		t.Fatalf("queued %q, want plan kept", next)
	}
}

// TestANewerPickOvertakesTheOneTheRunnerSaw: a pick that replaced the
// queued mode after the runner collected it wins; the old one never
// presses.
func TestANewerPickOvertakesTheOneTheRunnerSaw(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	seen := queuedOn(s, viewAPI.Pane)
	if got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default")); got.Err != "" {
		t.Fatalf("default: %q", got.Err)
	}
	publishSessions(s, nil, viewAPI, viewWeb, viewCursor)
	s.runNextMode(t.Context(), viewAPI.Pane, seen)
	if n := m.pressed(); n != 0 {
		t.Fatalf("the overtaken pick pressed %d times", n)
	}
	s.switchModesAtRest(t.Context())
	if got := m.screen(); !strings.Contains(got, footers["default"]) || m.pressed() != 1 {
		t.Fatalf("after %d presses the pane shows %q", m.pressed(), got)
	}
}

// TestACancelMidTurnNeedsNoConfirm: picking the running mode while the
// turn runs only clears the queue, so a widening running mode needs no
// confirm; at rest the same act is refused and presses nothing.
func TestACancelMidTurnNeedsNoConfirm(t *testing.T) {
	s, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
		t.Fatalf("plan: %q", got.Err)
	}
	if got := p.act(t, "cancel", modeAct(viewAPI.Pane, viewAPI, "auto")); got.Err != "" {
		t.Fatalf("a cancel mid-turn: %q", got.Err)
	}
	if next, _ := nextOf(s, viewAPI); next != "" {
		t.Fatalf("queued %q after the cancel", next)
	}
	publishSessions(s, nil, viewAPI, viewWeb, viewCursor)
	if got := p.act(t, "rest", modeAct(viewAPI.Pane, viewAPI, "auto")); got.Err != "Runs without asking. Confirm to switch." {
		t.Fatalf("at rest without confirm: %q", got.Err)
	}
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses", n)
	}
}

func queuedOn(s *Service, pane string) nextMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextModes[pane]
}

// slowSettle makes a mode switch wait settle for each press to show.
func slowSettle(t *testing.T, settle time.Duration) {
	was := modeSettle
	modeSettle = settle
	t.Cleanup(func() { modeSettle = was })
}

// TestASlowRedrawNeverOvershootsTheMode: a footer that shows each press
// after the switch stopped waiting must not draw another press on top. The
// switch never rests in a mode on the way that runs without asking.
func TestASlowRedrawNeverOvershootsTheMode(t *testing.T) {
	slowSettle(t, 50*time.Millisecond)

	t.Run("direct", func(t *testing.T) {
		_, p, m := modeDesk(t, "plan", "bypassPermissions", "default", "acceptEdits")
		m.lag = 80 * time.Millisecond
		got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default"))
		if m.pressedEarly() != 0 {
			t.Fatalf("%d presses while one did not show yet", m.pressedEarly())
		}
		if got.Err != "" || m.mode() != "default" {
			t.Fatalf("got %q with the agent in %q, want default", got.Err, m.mode())
		}
	})

	t.Run("queued", func(t *testing.T) {
		s, p, m := modeDesk(t, "plan", "bypassPermissions", "default", "acceptEdits")
		m.lag = 80 * time.Millisecond
		publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
		if got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default")); got.Err != "" {
			t.Fatalf("default: %q", got.Err)
		}
		endTurn(t, s, viewAPI)
		if m.pressedEarly() != 0 {
			t.Fatalf("%d presses while one did not show yet", m.pressedEarly())
		}
		if _, failed := nextOf(s, viewAPI); failed != "" || m.mode() != "default" {
			t.Fatalf("failed %q with the agent in %q, want default", failed, m.mode())
		}
	})

	t.Run("in time", func(t *testing.T) {
		_, p, m := modeDesk(t, "auto", "default", "acceptEdits", "plan")
		m.lag = 20 * time.Millisecond
		if got := p.act(t, "plan", modeAct(viewAPI.Pane, viewAPI, "plan")); got.Err != "" {
			t.Fatalf("plan: %q", got.Err)
		}
		if m.pressedEarly() != 0 || m.mode() != "plan" || m.pressed() != 3 {
			t.Fatalf("%d early of %d presses, agent in %q", m.pressedEarly(), m.pressed(), m.mode())
		}
	})
}

// TestALostPressStepsOutOfAWideningMode: the press past bypass is lost, so
// the switch fails, but not with the agent left running without asking.
func TestALostPressStepsOutOfAWideningMode(t *testing.T) {
	slowSettle(t, 20*time.Millisecond)
	s, p, m := modeDesk(t, "plan", "bypassPermissions", "default", "acceptEdits", "auto")
	run, tries := s.Actions.Run, 0
	s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "BTab") {
			if tries++; tries == 2 {
				return nil
			}
		}
		return run(argv)
	}
	got := p.act(t, "auto", confirmed(modeAct(viewAPI.Pane, viewAPI, "auto")))
	if want := "Couldn't switch to auto mode: Claude is in default mode now. Switch it in the terminal."; got.Err != want || m.mode() != "default" {
		t.Fatalf("got %q with the agent in %q, want %q", got.Err, m.mode(), want)
	}
}

// TestASwitchOutlivesThePhoneThatAsked: a phone that drops mid-switch must
// not leave the agent in a mode on the way.
func TestASwitchOutlivesThePhoneThatAsked(t *testing.T) {
	s, _, m := modeDesk(t, "plan", "bypassPermissions", "default")
	ctx, drop := context.WithCancel(t.Context())
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		drop()
		return run(argv)
	}
	if got := s.switchMode(ctx, viewAPI, "default"); got.Err != "" || m.mode() != "default" {
		t.Fatalf("got %q with the agent in %q, want default", got.Err, m.mode())
	}
}

// TestAMenuMidSwitchNamesTheLastMode: a menu hides the footer, so no press
// is safe; the words still say that the agent runs without asking.
func TestAMenuMidSwitchNamesTheLastMode(t *testing.T) {
	slowSettle(t, 20*time.Millisecond)
	s, p, m := modeDesk(t, "plan", "bypassPermissions", "default")
	reads := 0
	s.ScreenOf = func(string) (string, bool, bool) {
		if m.pressed() > 0 {
			if reads++; reads > 1 {
				return " Bash command\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n", false, true
			}
		}
		return m.screen(), false, true
	}
	got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default"))
	if !strings.Contains(got.Err, "bypass permissions mode now. It runs without asking.") {
		t.Fatalf("got %q", got.Err)
	}
}

func unpair(t *testing.T, s *Service) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestAQueuedModeDiesWithItsPairing: a mode picked mid-turn does not run
// once the phone that picked it is no longer paired, and the row says so.
func TestAQueuedModeDiesWithItsPairing(t *testing.T) {
	s, p, m := modeDesk(t, "default", "acceptEdits", "plan", "auto")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	if got := p.act(t, "auto", confirmed(modeAct(viewAPI.Pane, viewAPI, "auto"))); got.Err != "" {
		t.Fatalf("auto: %q", got.Err)
	}
	unpair(t, s)
	endTurn(t, s, viewAPI)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses for a revoked phone", n)
	}
	next, failed := nextOf(s, viewAPI)
	if next != "" || failed != "Didn't switch to auto mode: the phone that picked it is not paired any more." {
		t.Fatalf("next %q, failed %q", next, failed)
	}
}

// farPick is a phone of the desk that queued auto on build-box mid-turn.
func farPick(t *testing.T) (rig *phoneRig, m *modePane, rest func()) {
	t.Helper()
	x := working(viewAPI)
	x.Mode = "default"
	m = &modePane{cycle: []string{"default", "acceptEdits", "plan", "auto"}}
	rig = newPhoneRig(t, nil, x)
	pairPocket(t, rig.desk.Home)
	rig.box.ScreenOf = func(string) (string, bool, bool) { return m.screen(), false, true }
	rig.box.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "BTab") {
			m.press()
		}
		return nil
	}
	p := readPhone(helloOver(t, rig.desk, 0, chatHello))
	eventually(t, "the phone lists the session", func() bool { return len(p.views()) == 1 })
	a := confirmed(modeAct(x.Pane, x, "auto"))
	a.Host = "build-box"
	if got := p.act(t, "auto", a); got.Err != "" {
		t.Fatalf("auto: %q", got.Err)
	}
	return rig, m, func() {
		publishSessions(rig.box, nil, viewAPI)
		rig.box.switchModesAtRest(t.Context())
	}
}

func TestAFarPickRunsWhileItsPhoneIsPaired(t *testing.T) {
	rig, m, rest := farPick(t)
	rig.desk.revokeFarPhones(t.Context())
	rest()
	if m.mode() != "auto" {
		t.Fatalf("the agent is in %q, want auto", m.mode())
	}
}

// TestARevokedPhonesFarPickNeverRuns: the host has the desk's word for the
// phone, so the desk says when the pairing ends.
func TestARevokedPhonesFarPickNeverRuns(t *testing.T) {
	rig, m, rest := farPick(t)
	unpair(t, rig.desk)
	rig.desk.revokeFarPhones(t.Context())
	rest()
	if _, failed := nextOf(rig.box, viewAPI); m.pressed() != 0 || failed != "Didn't switch to auto mode: the phone that picked it is not paired any more." {
		t.Fatalf("%d presses, failed %q", m.pressed(), failed)
	}
}

// TestAFarPickEndsWithTheDesksLink: a desk that is gone can no longer say
// that the phone is.
func TestAFarPickEndsWithTheDesksLink(t *testing.T) {
	rig, m, rest := farPick(t)
	rig.drop()
	eventually(t, "build-box ends the pick", func() bool { return queuedOn(rig.box, viewAPI.Pane).ended != "" })
	rest()
	if _, failed := nextOf(rig.box, viewAPI); m.pressed() != 0 || failed != "Didn't switch to auto mode: the link to the desk that picked it ended." {
		t.Fatalf("%d presses, failed %q", m.pressed(), failed)
	}
}

// TestAPickAfterItsDeskLeftNeverRuns: the pick's act was still on its way
// when the link ended.
func TestAPickAfterItsDeskLeftNeverRuns(t *testing.T) {
	s, _, m := modeDesk(t, "default", "auto")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	s.pickMode(t.Context(), working(viewAPI), "auto", picker{phone: "p", desk: &client{relay: true}})
	endTurn(t, s, viewAPI)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses", n)
	}
}

func TestAPhoneCannotRevokeAnother(t *testing.T) {
	_, p, _ := modeDesk(t, "default", "auto")
	if got := p.act(t, "r", proto.Act{RecID: proto.ModeRevokedAct, ID: sample.PhoneID(viewAPI), Text: "x"}); got.Err != notOnList {
		t.Fatalf("got %q, want %q", got.Err, notOnList)
	}
}

// TestALatePressIsNeverPressedOver: presses that show long after a settle
// draw no press on top, and the words name the mode the agent is in.
func TestALatePressIsNeverPressedOver(t *testing.T) {
	slowSettle(t, 40*time.Millisecond)
	for _, settles := range []int{2, 3, 5} {
		_, p, m := modeDesk(t, "plan", "bypassPermissions", "acceptEdits", "default", "auto")
		m.lag = time.Duration(settles) * modeSettle
		got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default"))
		if m.pressedEarly() != 0 || got.Err != "" || m.mode() != "default" {
			t.Fatalf("a lag of %d settles: %d early presses, %q, agent in %q", settles, m.pressedEarly(), got.Err, m.mode())
		}
	}
}

func TestAPressThatNeverShowsSaysTheModeCanChange(t *testing.T) {
	slowSettle(t, 10*time.Millisecond)
	_, p, m := modeDesk(t, "plan", "default")
	m.lag = time.Hour
	want := "Couldn't switch to default mode: Claude is in plan mode now. The last key did not show, so the mode can still change. Switch it in the terminal."
	if got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default")); got.Err != want || m.pressed() != 1 {
		t.Fatalf("got %q after %d presses, want %q", got.Err, m.pressed(), want)
	}
}

// TestARevokeReachesAPickOfAnOlderLink: the desk dialed again before the
// host saw the old link end, so the revoke comes by another link.
func TestARevokeReachesAPickOfAnOlderLink(t *testing.T) {
	s, _, m := modeDesk(t, "default", "auto")
	publishSessions(s, nil, working(viewAPI), viewWeb, viewCursor)
	old, now := &client{relay: true}, &client{relay: true}
	s.mu.Lock()
	s.clients[old], s.clients[now] = struct{}{}, struct{}{}
	s.mu.Unlock()
	s.pickMode(t.Context(), working(viewAPI), "auto", picker{phone: "p", desk: old})
	got := s.chatAct(t.Context(), now, "", proto.Act{RecID: proto.ModeRevokedAct, Text: "p", Person: true})
	s.mu.Lock()
	delete(s.clients, old)
	delete(s.clients, now)
	s.mu.Unlock()
	if got.Err != "" {
		t.Fatalf("the revoke: %q", got.Err)
	}
	endTurn(t, s, viewAPI)
	if n := m.pressed(); n != 0 {
		t.Fatalf("%d presses after the revoke", n)
	}
}

// TestTwoLatePressesAreNoSuccess: the press taken for lost shows just
// before the one after it, so the mode asked for only passes by.
func TestTwoLatePressesAreNoSuccess(t *testing.T) {
	slowSettle(t, 50*time.Millisecond)
	s, p, m := modeDesk(t, "plan", "bypassPermissions", "default", "acceptEdits", "auto")
	var second time.Time
	s.ScreenOf = func(string) (string, bool, bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		shown := len(m.presses)
		switch shown {
		case 3: // 2 shows with 3, and 3 a little later
			if second.IsZero() {
				second = time.Now()
			}
			if time.Since(second) < modeSettle/2 {
				shown = 2
			}
		case 2:
			shown = 1
		}
		return footerScreen(m.cycle[shown%len(m.cycle)]), false, true
	}
	got := p.act(t, "default", modeAct(viewAPI.Pane, viewAPI, "default"))
	if got.Err == "" && m.mode() != "default" {
		t.Fatalf("success with the agent in %q", m.mode())
	}
}
