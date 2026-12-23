package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chat"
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
// past the target. The target must still show a moment later. The presses
// go on when ctx ends: a phone that drops must not leave the agent in a
// mode on the way.
func (s *Service) switchModeHeld(ctx context.Context, x sample.Session, mode string) proto.Result {
	defer s.kickScreens(x.Pane)
	ctx = context.WithoutCancel(ctx)
	start := s.paneMode(x)
	now := start
	for presses := 0; now != mode; presses++ {
		if now == "" && presses == 0 {
			return s.modeFailed(x, mode, "")
		}
		if now == "" || presses == modePresses || presses > 0 && now == start {
			return s.stepBack(ctx, x, start, mode, now)
		}
		if res := s.pressMode(ctx, x); res.Err != "" {
			if presses == 0 {
				return res
			}
			return s.stepBack(ctx, x, start, mode, now)
		}
		was := now
		if now = s.awaitMode(ctx, x, was); now == was || now == "" {
			return s.stepBack(ctx, x, start, mode, was)
		}
	}
	sleepCtx(ctx, modeSettle/5)
	if s.paneMode(x) != mode {
		return s.stepBack(ctx, x, start, mode, mode)
	}
	return proto.Result{}
}

// pressMode presses Shift+Tab once in x's pane.
func (s *Service) pressMode(ctx context.Context, x sample.Session) proto.Result {
	return s.Actions.Do(ctx, advice.Action{Label: "mode", Steps: [][]string{panes.Keys(x.Pane, "BTab")},
		Guards: []advice.Guard{{PID: x.PID, StartTicks: x.Start}}}, "")
}

// stepBack ends a switch from start to mode that stopped on the way, with
// last the mode seen last. While the footer names a mode that runs without
// asking, and that is not start, it presses on. It reads after a settle,
// for a press may still be on its way.
func (s *Service) stepBack(ctx context.Context, x sample.Session, start, mode, last string) proto.Result {
	for range modePresses {
		sleepCtx(ctx, modeSettle)
		now := s.paneMode(x)
		if now == mode {
			return proto.Result{}
		}
		if now == "" {
			break
		}
		last = now
		if now == start || !said.Widens(now) || s.pressMode(ctx, x).Err != "" {
			break
		}
		if s.awaitMode(ctx, x, now) == now {
			sleepCtx(ctx, modeSettle)
			if s.paneMode(x) == now {
				break
			}
		}
	}
	return s.modeFailed(x, mode, last)
}

// modeFailed is the refusal of a switch to mode that did not arrive. It
// names the mode x's footer shows, else last, the one it showed before a
// menu hid it, and says so when that mode runs without asking.
func (s *Service) modeFailed(x sample.Session, mode, last string) proto.Result {
	words := "Couldn't switch to " + said.ModeLabel(mode)
	if now := cmp.Or(s.paneMode(x), last); now != "" {
		label := said.ModeLabel(now)
		if !strings.HasSuffix(label, " mode") {
			label += " mode"
		}
		words += ": Claude is in " + label + " now."
		if said.Widens(now) {
			words += " It runs without asking."
		}
	} else {
		words += "."
	}
	return refuseText(words + " Switch it in the terminal.")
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
// did not run, kept until the next pick, turn or agent. phone is the
// device that picked it, "" for a pick relayed by a desk: that desk takes
// it back when the phone's pairing ends (cancelRevokedModes).
type nextMode struct {
	mode, failed string
	phone        string
	pid          int
	start        uint64
}

// atRest tells if x's turn has ended: a mode switch presses at once.
func atRest(x sample.Session) bool { return x.Resting() && !x.Works() }

// pickMode switches x's pane to mode now if x rests, else at its turn's
// end. The latest pick replaces a waiting one; the running mode cancels it.
func (s *Service) pickMode(ctx context.Context, x sample.Session, mode, phone string) proto.Result {
	if atRest(x) {
		s.setNextMode(x, nextMode{})
		return s.switchMode(ctx, x, mode)
	}
	if mode == s.runningMode("", x) {
		s.setNextMode(x, nextMode{})
		return proto.Result{}
	}
	s.setNextMode(x, nextMode{mode: mode, phone: phone})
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
	var res proto.Result
	if pick.phone != "" && !s.pairedPhone(pick.phone) {
		res = refuseText("Didn't switch to " + said.ModeLabel(pick.mode) + ": the phone that picked it is not paired any more.")
	} else {
		res = s.switchModeHeld(ctx, x, pick.mode)
	}
	s.mu.Lock()
	if _, newer := s.nextModes[pane]; !newer && res.Err != "" {
		s.nextModes[pane] = nextMode{failed: res.Err, pid: x.PID, start: x.Start}
	}
	s.applyNextModesLocked()
	s.mu.Unlock()
	s.broadcast()
}

// farMode is a mode a phone of this desk queued on another host.
type farMode struct {
	host, pane, mode, phone string
	pid                     int
	start                   uint64
	shown                   bool // the host's doc showed it queued
	asks                    int  // the looks made before it showed
}

// farModeAsks is how many looks, a chat.MovedEvery apart, a pick has to
// show in its host's doc.
const farModeAsks = 10

// watchFarMode keeps the pick a phone queued on host for x's pane until it
// ran or was replaced.
func (s *Service) watchFarMode(host string, x sample.Session, mode, phone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.farModes = slices.DeleteFunc(s.farModes, func(f farMode) bool { return f.host == host && f.pane == x.Pane })
	s.farModes = append(s.farModes, farMode{host: host, pane: x.Pane, mode: mode, phone: phone, pid: x.PID, start: x.Start})
}

// farModesLoop runs cancelRevokedModes once a chat.MovedEvery until ctx ends.
func (s *Service) farModesLoop(ctx context.Context) {
	t := time.NewTicker(chat.MovedEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.cancelRevokedModes(ctx)
		}
	}
}

// cancelRevokedModes takes back each mode queued on another host by a
// phone that is no longer paired here: the host has only this desk's word
// for the phone. A host out of reach is asked again at the next look.
func (s *Service) cancelRevokedModes(ctx context.Context) {
	s.mu.Lock()
	watched := slices.Clone(s.farModes)
	s.mu.Unlock()
	for _, f := range watched {
		next := f
		if s.lookFarMode(ctx, &next) {
			s.keepFarMode(f, &next)
		} else {
			s.keepFarMode(f, nil)
		}
	}
}

// keepFarMode puts next in the place of was, or drops was for a nil next,
// unless a newer pick took the place.
func (s *Service) keepFarMode(was farMode, next *farMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.Index(s.farModes, was)
	switch {
	case i < 0:
	case next == nil:
		s.farModes = slices.Delete(s.farModes, i, i+1)
	default:
		s.farModes[i] = *next
	}
}

// lookFarMode tells if f still waits on its host, and cancels it there
// when its phone is no longer paired.
func (s *Service) lookFarMode(ctx context.Context, f *farMode) bool {
	sessions, live := s.sessionsOn(f.host)
	if !live {
		return true
	}
	at := slices.IndexFunc(sessions, func(x sample.Session) bool {
		return x.Pane == f.pane && x.PID == f.pid && x.Start == f.start
	})
	if at < 0 {
		return false
	}
	x := sessions[at]
	if x.Next == f.mode {
		f.shown = true
	} else if f.asks++; f.shown || f.asks > farModeAsks {
		return false
	}
	if s.pairedPhone(f.phone) {
		return true
	}
	links := s.hostLinks()
	if links == nil {
		return true
	}
	// The mode the agent runs cancels a queued one. Default, when the host
	// names none, asks before it acts.
	res := links.Act(ctx, f.host, proto.Act{RecID: proto.ModePrefix + x.Pane, ID: sample.PhoneID(x),
		Text: cmp.Or(x.Mode, "default"), Phone: f.phone}, "", nil)
	return res.Err != ""
}
