package service

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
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

// modeLate is how many modeSettles a press that did not show gets before
// the switch takes it for lost.
const modeLate = 6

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
		if now == "" {
			return s.modeFailed(x, mode, "", false)
		}
		if presses == modePresses || presses > 0 && now == start {
			return s.stepBack(ctx, x, start, mode, now, false)
		}
		if res := s.pressMode(ctx, x); res.Err != "" {
			if presses == 0 {
				return res
			}
			return s.stepBack(ctx, x, start, mode, now, false)
		}
		was := now
		if now = s.awaitMode(ctx, x, was, modeSettle); now == was || now == "" {
			return s.stepBack(ctx, x, start, mode, was, true)
		}
	}
	sleepCtx(ctx, modeSettle/5)
	if s.paneMode(x) != mode {
		return s.stepBack(ctx, x, start, mode, mode, true)
	}
	return proto.Result{}
}

// pressMode presses Shift+Tab once in x's pane.
func (s *Service) pressMode(ctx context.Context, x sample.Session) proto.Result {
	return s.Actions.Do(ctx, advice.Action{Label: "mode", Steps: [][]string{panes.Keys(x.Pane, "BTab")},
		Guards: []advice.Guard{{PID: x.PID, StartTicks: x.Start}}}, "")
}

// stepBack ends a switch from start to mode that stopped on the way, with
// last the mode seen last and late true while a press did not show yet.
// While the footer names a mode that runs without asking, and that is not
// start, it presses on. A late press gets modeLate settles to show first,
// and a second one that does not show ends it.
func (s *Service) stepBack(ctx context.Context, x sample.Session, start, mode, last string, late bool) proto.Result {
	lost := false
	for presses := 0; ; presses++ {
		if late {
			s.awaitMode(ctx, x, last, modeLate*modeSettle)
		}
		if lost { // two presses may show one after the other
			sleepCtx(ctx, modeSettle)
		}
		sleepCtx(ctx, modeSettle/5)
		now := s.paneMode(x)
		if now == mode {
			return proto.Result{}
		}
		if now == "" {
			break
		}
		if now != last {
			late, last = false, now
		}
		if now == start || !said.Widens(now) || presses == modePresses || late && lost {
			break
		}
		lost = late
		if s.pressMode(ctx, x).Err != "" {
			break
		}
		late = true
	}
	return s.modeFailed(x, mode, last, late)
}

// modeFailed is the refusal of a switch to mode that did not arrive. It
// names the mode x's footer shows, else last, the one it showed before a
// menu hid it, and says so when that mode runs without asking. late says
// that a press did not show yet, so the mode may still move.
func (s *Service) modeFailed(x sample.Session, mode, last string, late bool) proto.Result {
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
		if late {
			words += " The last key did not show, so the mode can still change."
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
// for up to wait, and gives the mode it shows then.
func (s *Service) awaitMode(ctx context.Context, x sample.Session, was string, wait time.Duration) string {
	deadline := time.Now().Add(wait)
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
	by           picker
	ended        string // why by's pick must not run
	pid          int
	start        uint64
}

// picker is the phone that picked a mode, and the desk's link it came by,
// nil for a phone of this machine.
type picker struct {
	phone string
	desk  *client
}

// atRest tells if x's turn has ended: a mode switch presses at once.
func atRest(x sample.Session) bool { return x.Resting() && !x.Works() }

// pickMode switches x's pane to mode now if x rests, else at its turn's
// end. The latest pick replaces a waiting one; the running mode cancels it.
func (s *Service) pickMode(ctx context.Context, x sample.Session, mode string, by picker) proto.Result {
	if atRest(x) {
		s.setNextMode(x, nextMode{})
		return s.switchMode(ctx, x, mode)
	}
	if mode == s.runningMode("", x) {
		s.setNextMode(x, nextMode{})
		return proto.Result{}
	}
	s.setNextMode(x, nextMode{mode: mode, by: by})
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
		if desk := next.by.desk; desk != nil {
			if _, on := s.clients[desk]; !on {
				next.ended = deskGone
			}
		}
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
// A switch that fails leaves its words on the session. An agent that a hand
// off replaces takes none: its pick waits, and goes with it.
func (s *Service) switchModesAtRest(ctx context.Context) {
	dues := map[string]nextMode{}
	s.mu.Lock()
	for _, x := range s.cur.Sessions {
		next, ok := s.nextModes[x.Pane]
		if ok && next.mode != "" && next.pid == x.PID && next.start == x.Start && atRest(x) && !s.handingOffLocked(x.Pane) {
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
	if !ok || s.nextModes[pane] != pick || x.PID != pick.pid || x.Start != pick.start || !atRest(x) || s.handingOffLocked(pane) {
		s.mu.Unlock()
		return
	}
	delete(s.nextModes, pane)
	s.mu.Unlock()
	why := pick.ended
	if why == "" && pick.by.desk == nil && pick.by.phone != "" && !s.pairedPhone(pick.by.phone) {
		why = phoneGone
	}
	var res proto.Result
	if why != "" {
		res = refuseText("Didn't switch to " + said.ModeLabel(pick.mode) + ": " + why + ".")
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

// Why a queued pick does not run.
const (
	phoneGone = "the phone that picked it is not paired any more"
	deskGone  = "the link to the desk that picked it ended"
)

// endPicks marks the queued picks and the hand offs that came by the link
// desk, or that any desk relayed for phone, so that none runs: each says
// why at its turn's end. A phone's picks go whatever link they came by: a
// desk that dialed again speaks on another one.
func (s *Service) endPicks(desk *client, phone, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pane, next := range s.nextModes {
		if next.mode != "" && next.by.desk != nil && (next.by.desk == desk || phone != "" && next.by.phone == phone) {
			next.ended = why
			s.nextModes[pane] = next
		}
	}
	// A hand off is marked at any step: it asks again right before its respawn.
	for _, run := range s.handoffs {
		if run.info.Err == "" && run.by.desk != nil && (run.by.desk == desk || phone != "" && run.by.phone == phone) {
			run.ended = why
		}
	}
}

// farPhone is a phone of this desk that picked a mode on another host.
type farPhone struct{ host, phone string }

// revokeWait bounds one word to a host that a phone is gone.
const revokeWait = 5 * time.Second

// pickFar relays a phone's mode pick to host. The phone is kept before the
// act leaves and again after it, so no pick there lacks its word when the
// pairing ends. The act goes on when the phone's connection ends.
func (s *Service) pickFar(ctx context.Context, links *HostLinks, host, phone string, a proto.Act) proto.Result {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*modeLate*modeSettle+revokeWait)
	defer cancel()
	a.Which = phone
	s.keepFarPhone(farPhone{host, phone})
	defer s.keepFarPhone(farPhone{host, phone})
	return links.Act(ctx, host, a, "", nil)
}

func (s *Service) keepFarPhone(f farPhone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.farPhones == nil {
		s.farPhones = map[farPhone]bool{}
	}
	s.farPhones[f] = true
}

// farPhonesLoop runs revokeFarPhones once a chat.MovedEvery until ctx ends.
func (s *Service) farPhonesLoop(ctx context.Context) {
	t := time.NewTicker(chat.MovedEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.revokeFarPhones(ctx)
		}
	}
}

// revokeFarPhones tells each host that a phone which picked a mode there
// is no longer paired here: the host has only this desk's word for it. A
// host that does not answer is told at the next look. A host whose link
// ended dropped the picks by itself.
func (s *Service) revokeFarPhones(ctx context.Context) {
	links := s.hostLinks()
	if links == nil {
		return
	}
	s.mu.Lock()
	phones := slices.Collect(maps.Keys(s.farPhones))
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, f := range phones {
		if s.pairedPhone(f.phone) {
			continue
		}
		wg.Go(func() {
			// Forgotten before the word goes: a pick made meanwhile is kept anew.
			s.mu.Lock()
			delete(s.farPhones, f)
			s.mu.Unlock()
			ctx, cancel := context.WithTimeout(ctx, revokeWait)
			defer cancel()
			res := links.Act(ctx, f.host, proto.Act{RecID: proto.ModeRevokedAct, Text: f.phone, Phone: f.phone}, "", nil)
			if res.Err != "" && res.Err != notOnList { // an older host queues no mode
				s.keepFarPhone(f)
			}
		})
	}
	wg.Wait()
}
