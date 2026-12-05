package service

import (
	"context"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// expireEvery is how often a snooze's end is looked at between samples.
const expireEvery = 30 * time.Second

const (
	snoozeRefused = "Snooze takes 15m, 1h or asks"
	stokerHolds   = "The stoker holds this session"
)

// Text the stoker types to a session it holds and to one it lets go.
const (
	holdMessage    = "finish this step, then stop and wait"
	releaseMessage = "carry on"
)

func (s *Service) heldOf(sessionID string) (holds.Hold, bool) {
	if s.Holds == nil || sessionID == "" {
		return holds.Hold{}, false
	}
	return s.Holds.Of(sessionID)
}

// heldIn is the hold on x, the session in pane, or the hold of a switch
// that waits for the new agent's session id there.
func (s *Service) heldIn(pane string, x sample.Session) (holds.Hold, bool) {
	if h, ok := s.heldOf(x.SessionID); ok {
		return h, true
	}
	if s.Holds == nil {
		return holds.Hold{}, false
	}
	if x.SessionID == "" && pane != "" {
		// An id the sampler lost sight of (a Codex rollout it can no longer
		// tell apart): the park on the pane holds, as the console shows.
		for _, h := range s.Holds.List() {
			if h.Pane == pane && !h.Rebind {
				return h, true
			}
		}
	}
	return s.Holds.Pending(pane)
}

// heldSessions is the session ids the stoker leaves alone, a switched
// seat's new session among them before its hold moves to it. Nil: none.
func (s *Service) heldSessions() map[string]bool {
	if s.Holds == nil {
		return nil
	}
	held := s.Holds.Held()
	for _, h := range s.Holds.List() {
		if !h.Rebind {
			continue
		}
		if x, ok := s.sessionAt(h.Pane); ok && x.SessionID != "" {
			held[x.SessionID] = true
		}
	}
	return held
}

// holdAt is the hold on the session in pane, or on the one that was there
// when it was held and is gone from the snapshot.
func (s *Service) holdAt(pane string) (holds.Hold, bool) {
	if x, ok := s.sessionAt(pane); ok {
		return s.heldIn(pane, x)
	}
	if s.Holds != nil {
		for _, h := range s.Holds.List() {
			if h.Pane == pane {
				return h, true
			}
		}
	}
	return holds.Hold{}, false
}

// parkPendingID is the hold key for a pane whose agent has no session id
// yet. A later sample that sees an id Rebinds the hold onto it.
func parkPendingID(pane string) string { return "pane:" + pane }

// park sets the builder's hold on the session in pane: text "" toggles
// it, as a console's z does; "on" holds and "off" lets go, whatever it was,
// as a phone asks. Nothing types into a parked session, and the stoker
// leaves it alone.
func (s *Service) park(pane, text string) proto.Result {
	if text != "" && text != "on" && text != "off" {
		return proto.Result{Err: phoneParkText}
	}
	if s.Holds == nil {
		return proto.Result{Err: "parking is off"}
	}
	if h, ok := s.holdAt(pane); ok {
		if h.By == holds.ByStoker {
			return proto.Result{Err: h.Name + " is held by the stoker: z lets it go"}
		}
		if text == "on" {
			if h.Until.IsZero() && !h.UntilAsks {
				return proto.Result{}
			}
			h.Until, h.UntilAsks = time.Time{}, false // a snooze held on lifts no more
			return s.setHold(h)
		}
		if _, _, err := s.Holds.Release(h.SessionID); err != nil {
			return proto.Result{Err: err.Error()}
		}
		s.republish()
		return proto.Result{}
	}
	if text == "off" {
		return proto.Result{}
	}
	h, ok := s.newHold(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	return s.setHold(h)
}

// newHold is the builder's hold on the session in pane.
func (s *Service) newHold(pane string) (holds.Hold, bool) {
	x, ok := s.sessionAt(pane)
	if !ok {
		return holds.Hold{}, false
	}
	id, rebind := x.SessionID, false
	if id == "" {
		// Codex may never get a rollout id (two in one directory, a /new).
		// Park the pane until a sample sees one, then Rebind moves the hold.
		id, rebind = parkPendingID(pane), true
	}
	return holds.Hold{SessionID: id, Pane: pane, Name: x.Name, By: holds.ByYou, Rebind: rebind, At: s.now()}, true
}

func (s *Service) setHold(h holds.Hold) proto.Result {
	if err := s.Holds.Set(h); err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.republish()
	return proto.Result{}
}

// snooze holds the session in pane until text's end: 15m, 1h, or asks,
// its next ask. A hold of yours keeps on with the new end; the stoker's
// stays the stoker's.
func (s *Service) snooze(pane, text string) proto.Result {
	var until time.Time
	switch text {
	case "15m":
		until = s.now().Add(15 * time.Minute)
	case "1h":
		until = s.now().Add(time.Hour)
	case "asks":
	default:
		return proto.Result{Err: snoozeRefused}
	}
	if s.Holds == nil {
		return proto.Result{Err: "parking is off"}
	}
	h, ok := s.holdAt(pane)
	if ok && h.By == holds.ByStoker {
		return proto.Result{Err: stokerHolds}
	}
	if !ok {
		if h, ok = s.newHold(pane); !ok {
			return proto.Result{Err: "no agent session in " + pane + " any more"}
		}
	}
	h.Until, h.UntilAsks = until, text == "asks"
	return s.setHold(h)
}

// asksOf says if a hold's session asks in sessions, by the desk list's
// rule. A pane's pending hold is its session's.
func asksOf(sessions []sample.Session) func(holds.Hold) bool {
	asking := map[string]bool{}
	for _, x := range sessions {
		id := x.SessionID
		if id == "" && x.Pane != "" {
			id = parkPendingID(x.Pane)
		}
		if id != "" && desklist.Asks(x) {
			asking[id] = true
		}
	}
	return func(h holds.Hold) bool { return asking[h.SessionID] }
}

// expireLoop lifts the snoozes that ended, every expireEvery, between the
// samples that lift them too.
func (s *Service) expireLoop(ctx context.Context) {
	ticks := s.expireTicks
	if ticks == nil {
		t := time.NewTicker(expireEvery)
		defer t.Stop()
		ticks = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			s.expireHolds()
		}
	}
}

// expireHolds lifts the snoozes that ended and shows it at once. A lifted
// session that asks goes to the phone as any new ask does. A hold file that
// will not write is said by the next sample's own Expire.
func (s *Service) expireHolds() {
	if s.Holds == nil {
		return
	}
	s.mu.Lock()
	asks := asksOf(s.cur.Sessions)
	s.mu.Unlock()
	if lifted, err := s.Holds.Expire(s.now(), asks); err != nil || len(lifted) == 0 {
		return
	}
	s.republish()
	if s.Push != nil {
		s.Push.OnDoc(s.State().Doc)
	}
}

// hold is the stoker's: it queues one message to the session, then holds
// it, with a.Text as why. The message goes first, so the hold's own
// refusal does not stop it. It never sends Esc or Ctrl+C.
func (s *Service) hold(ctx context.Context, pane string, a proto.Act) proto.Result {
	why, err := stoker.Why(a.Text)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	if s.Holds == nil {
		return proto.Result{Err: "holds are off"}
	}
	x, ok := s.sessionAt(pane)
	switch {
	case !ok:
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	case x.SessionID == "":
		return proto.Result{Err: x.Name + " has no session id yet"}
	}
	msg := a
	msg.Text = holdMessage
	res := s.message(ctx, pane, msg)
	if res.Err != "" || len(res.Ran) == 0 {
		return res
	}
	if err := s.Holds.Set(holds.Hold{SessionID: x.SessionID, Pane: pane, Name: x.Name, By: holds.ByStoker, Why: why, At: s.now()}); err != nil {
		res.Err = err.Error()
	}
	s.republish()
	return res
}

// release lets a session go. The hold comes off first, or the held
// refusal would stop the stoker's "carry on".
func (s *Service) release(ctx context.Context, pane string, a proto.Act) proto.Result {
	h, ok := s.holdAt(pane)
	if !ok {
		return proto.Result{Err: "nothing holds " + pane}
	}
	if h.By != holds.ByStoker && !a.Console {
		return proto.Result{Err: "parked by you: only z lets it go"}
	}
	if _, _, err := s.Holds.Release(h.SessionID); err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.republish()
	if h.By != holds.ByStoker {
		return proto.Result{}
	}
	msg := a
	msg.Text = releaseMessage
	return s.message(ctx, pane, msg)
}

// republish shows the holds as they are now, without waiting for a sample.
func (s *Service) republish() {
	s.mu.Lock()
	s.cur.Holds = s.Holds.List()
	s.mu.Unlock()
	s.broadcast()
}
