package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// modePresses is how many times a mode switch presses Shift+Tab before it
// gives up: the agent's cycle has at most five modes.
const modePresses = 5

// modeSettle is how long a switch waits after a press for the footer to
// show another mode.
var modeSettle = 500 * time.Millisecond

// switchMode presses Shift+Tab in x's pane until its footer shows mode,
// reading the pane after each press. It presses only while the footer
// names a mode: a menu in its place would take the key as an answer.
func (s *Service) switchMode(ctx context.Context, x sample.Session, mode string) proto.Result {
	unlock := s.holdPane(x.Pane)
	defer unlock()
	return s.switchModeHeld(ctx, x, mode)
}

// switchModeHeld is switchMode for a caller that holds x's pane. It
// presses only once the last press shows: a footer that does not change
// within modeSettle ends the switch, so a slow redraw never draws a press
// past the target. The target must still show a moment later.
func (s *Service) switchModeHeld(ctx context.Context, x sample.Session, mode string) proto.Result {
	defer s.kickScreens(x.Pane)
	now := s.paneMode(x)
	for presses := 0; now != mode; presses++ {
		if now == "" || presses == modePresses {
			return s.modeFailed(ctx, x, mode, presses > 0)
		}
		res := s.Actions.Do(ctx, advice.Action{Label: "mode", Steps: [][]string{panes.Keys(x.Pane, "BTab")},
			Guards: []advice.Guard{{PID: x.PID, StartTicks: x.Start}}}, "")
		if res.Err != "" {
			return res
		}
		was := now
		if now = s.awaitMode(ctx, x, was); now == was {
			return s.modeFailed(ctx, x, mode, true)
		}
	}
	if !sleepCtx(ctx, modeSettle/5) || s.paneMode(x) != mode {
		return s.modeFailed(ctx, x, mode, false)
	}
	return proto.Result{}
}

// modeFailed is the refusal of a switch to mode that did not arrive. It
// names the mode x's footer shows, read after a settle when a press may
// still be on its way, and says so when that mode runs without asking.
func (s *Service) modeFailed(ctx context.Context, x sample.Session, mode string, pressed bool) proto.Result {
	words := "Couldn't switch to " + said.ModeLabel(mode)
	if pressed {
		sleepCtx(ctx, modeSettle)
	}
	if now := s.paneMode(x); now != "" {
		words += ": Claude is in " + modeName(now) + " now."
		if said.Widens(now) {
			words += " It runs without asking."
		}
	} else {
		words += "."
	}
	return refuseText(words + " Switch it in the terminal.")
}

// modeName is mode in words that end in "mode": "accept edits mode".
func modeName(mode string) string {
	label := said.ModeLabel(mode)
	if strings.HasSuffix(label, " mode") {
		return label
	}
	return label + " mode"
}

// sleepCtx waits d, and tells false when ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// paneMode is the mode x's pane shows now, or "".
func (s *Service) paneMode(x sample.Session) string {
	screen, ok := s.liveScreen(x.Pane)
	if !ok {
		return ""
	}
	return said.Mode(screen, x.Agent)
}

// awaitMode reads x's pane until its footer shows a mode other than was,
// for up to modeSettle, and gives the mode it shows then.
func (s *Service) awaitMode(ctx context.Context, x sample.Session, was string) string {
	deadline := time.Now().Add(modeSettle)
	for {
		now := s.paneMode(x)
		if now != was || !time.Now().Before(deadline) {
			return now
		}
		if !sleepCtx(ctx, 20*time.Millisecond) {
			return now
		}
	}
}

// nextMode is a mode switch picked while a turn ran, for the agent with
// pid and start: it runs when the turn ends. failed is why such a switch
// did not run, kept until the next pick, turn or agent.
type nextMode struct {
	mode, failed string
	pid          int
	start        uint64
}

// atRest tells if x's turn has ended: a mode switch presses at once.
func atRest(x sample.Session) bool { return x.Resting() && !x.Works() }

// pickMode switches x's pane to mode now if x rests, else at its turn's
// end. The latest pick replaces a waiting one; the running mode cancels it.
func (s *Service) pickMode(ctx context.Context, x sample.Session, mode string) proto.Result {
	if atRest(x) {
		s.setNextMode(x, nextMode{})
		return s.switchMode(ctx, x, mode)
	}
	if mode == s.runningMode("", x) {
		s.setNextMode(x, nextMode{})
		return proto.Result{}
	}
	s.setNextMode(x, nextMode{mode: mode})
	return proto.Result{Note: said.ModeLabel(mode) + " after this turn"}
}

// runningMode is the mode x runs now: its pane's footer on this machine,
// else the mode x's host sampled.
func (s *Service) runningMode(host string, x sample.Session) string {
	if host != "" {
		return x.Mode
	}
	return cmp.Or(s.paneMode(x), x.Mode)
}

// setNextMode keeps next for x's pane, or forgets the pane's for a zero
// next, and shows it at once.
func (s *Service) setNextMode(x sample.Session, next nextMode) {
	s.mu.Lock()
	if next == (nextMode{}) {
		delete(s.nextModes, x.Pane)
	} else {
		if s.nextModes == nil {
			s.nextModes = map[string]nextMode{}
		}
		next.pid, next.start = x.PID, x.Start
		s.nextModes[x.Pane] = next
	}
	s.applyNextModesLocked()
	s.mu.Unlock()
	s.broadcast()
}

// applyNextModesLocked puts each pane's waiting mode, or its failure, on
// its session, and forgets those whose agent is gone and failures a new
// turn passed. A doc sent outside the lock may share the array: it writes
// a copy. Hold s.mu.
func (s *Service) applyNextModesLocked() {
	missed := s.sampleMissedLocked()
	shown := map[string]bool{}
	cloned := false
	for i, x := range s.cur.Sessions {
		next, ok := s.nextModes[x.Pane]
		if ok && (next.pid != x.PID || next.start != x.Start || next.mode == "" && !atRest(x)) {
			delete(s.nextModes, x.Pane)
			next = nextMode{}
		}
		shown[x.Pane] = true
		if x.Next == next.mode && x.ModeFailed == next.failed {
			continue
		}
		if !cloned {
			s.cur.Sessions, cloned = slices.Clone(s.cur.Sessions), true
		}
		s.cur.Sessions[i].Next, s.cur.Sessions[i].ModeFailed = next.mode, next.failed
	}
	if missed { // every pane would look gone
		return
	}
	for pane := range s.nextModes {
		if !shown[pane] {
			delete(s.nextModes, pane)
		}
	}
}

// switchModesAtRest runs each waiting mode switch whose agent now rests.
// A switch that fails leaves its words on the session.
func (s *Service) switchModesAtRest(ctx context.Context) {
	dues := map[string]nextMode{}
	s.mu.Lock()
	for _, x := range s.cur.Sessions {
		next, ok := s.nextModes[x.Pane]
		if ok && next.mode != "" && next.pid == x.PID && next.start == x.Start && atRest(x) {
			dues[x.Pane] = next
		}
	}
	s.mu.Unlock()
	for pane, pick := range dues {
		s.runNextMode(ctx, pane, pick)
	}
}

// runNextMode runs pick, the switch queued for pane, in the pane's hold:
// only while pick is still the latest and its agent still rests, else it
// keeps whatever is queued now. A newer pick made while it presses stays.
func (s *Service) runNextMode(ctx context.Context, pane string, pick nextMode) {
	unlock := s.holdPane(pane)
	defer unlock()
	s.mu.Lock()
	x, ok := s.sessionAtLocked(pane)
	if !ok || s.nextModes[pane] != pick || x.PID != pick.pid || x.Start != pick.start || !atRest(x) {
		s.mu.Unlock()
		return
	}
	delete(s.nextModes, pane)
	s.mu.Unlock()
	res := s.switchModeHeld(ctx, x, pick.mode)
	s.mu.Lock()
	if _, newer := s.nextModes[pane]; !newer && res.Err != "" {
		s.nextModes[pane] = nextMode{failed: res.Err, pid: x.PID, start: x.Start}
	}
	s.applyNextModesLocked()
	s.mu.Unlock()
	s.broadcast()
}
