package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// handoffRun is one pane's hand off from the app. info is what the doc
// shows of it, old the session it began on, pick what the phone chose and
// by the phone that chose it. ended is why by's pick must not run, as
// nextMode has it. done closes when its switch returned, or was refused
// before it began. s.mu guards info, old, ended and begun.
type handoffRun struct {
	info  proto.HandoffRecord
	old   sample.Session
	pick  proto.ChatHandoff
	by    picker
	ended string
	begun bool // its switch was started, or refused: once
	done  chan struct{}
}

// handoffRuns refuses the cancel of a hand off past its wait.
const handoffRuns = "The hand off runs now."

// handoffAsks refuses a hand off of a session that waits for an answer.
const handoffAsks = "Answer the session's prompt before handing off."

// handingOffLocked reports whether a hand off of pane runs: one that
// failed keeps its record, and runs no more. Hold s.mu.
func (s *Service) handingOffLocked(pane string) bool {
	run := s.handoffs[pane]
	return run != nil && run.info.Err == ""
}

// handingOff is handingOffLocked for a caller without the lock.
func (s *Service) handingOff(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handingOffLocked(pane)
}

// handoffPane is the pane of the hand off with the record id.
func (s *Service) handoffPane(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pane, run := range s.handoffs {
		if run.info.ID == id {
			return pane, true
		}
	}
	return "", false
}

// handoffSession is the session the record id names: the one in its
// record's pane. handoffs and sessions are one host's, so the desk asks it
// of another machine's state too. With no agent in the pane it is false.
func handoffSession(handoffs []proto.HandoffRecord, sessions []sample.Session, id string) (sample.Session, bool) {
	for _, h := range handoffs {
		if h.ID != id || h.Pane == "" {
			continue
		}
		for _, x := range sessions {
			if x.Pane == h.Pane {
				return x, true
			}
		}
	}
	return sample.Session{}, false
}

// rowSession is the session a phone's row id names: the process with
// that id, else the one in the pane of the hand off with it.
func rowSession(handoffs []proto.HandoffRecord, sessions []sample.Session, id string) (sample.Session, bool) {
	for _, x := range sessions {
		if sample.PhoneID(x) == id {
			return x, true
		}
	}
	return handoffSession(handoffs, sessions, id)
}

// applyHandoffsLocked puts the hand offs in the doc, by pane. A doc sent
// outside the lock may share the array: it writes a new one. Hold s.mu.
func (s *Service) applyHandoffsLocked() {
	var list []proto.HandoffRecord
	for _, run := range s.handoffs {
		list = append(list, run.info)
	}
	slices.SortFunc(list, func(a, b proto.HandoffRecord) int { return strings.Compare(a.Pane, b.Pane) })
	s.cur.Handoffs = list
}

// changeHandoff changes run's record and shows it at once.
func (s *Service) changeHandoff(run *handoffRun, change func(*proto.HandoffRecord)) {
	s.mu.Lock()
	change(&run.info)
	s.applyHandoffsLocked()
	if s.handoffSeen != nil {
		s.handoffSeen(run.info)
	}
	s.mu.Unlock()
	s.broadcast()
}

// startHandoff begins the hand off h of x that the phone by picked, and
// answers at once with the id of its record: the switch runs after, and
// the record shows its steps. A hand off it refuses leaves no record and
// runs nothing.
func (s *Service) startHandoff(ctx context.Context, x sample.Session, h proto.ChatHandoff, by picker) proto.Result {
	if id, ok := s.handoffNow(x.Pane, h); ok {
		return proto.Result{Body: []byte(`{"id":"` + id + `"}`)}
	}
	if s.waitsOn(x.Pane, x) {
		return refuseText(handoffAsks)
	}
	if s.handingOff(x.Pane) || s.switching(x.Pane) {
		return refuseText("switching already")
	}
	if err := proto.CheckExtra(h.Note); err != nil {
		return refuse(err)
	}
	if h.When != proto.HandoffAfter && h.When != proto.HandoffNow {
		return refuseText("Choose after this turn or now.")
	}
	choices := s.destinations(x, true).Choices
	at := slices.IndexFunc(choices, func(c proto.ChatDestination) bool { return c.Agent == h.Agent && c.Account == h.Account })
	if h.Agent == "" || h.Account == "" || at < 0 {
		return refuseText("Choose a destination agent and account.")
	}
	if to := choices[at]; to.No != "" {
		if to.Keeps && s.sameLogin(x, to) {
			return refuseText("the same login: the limits are the same")
		}
		return refuseText(to.No)
	}
	var id [6]byte
	if _, err := rand.Read(id[:]); err != nil {
		return proto.Result{Err: err.Error()}
	}
	run := &handoffRun{
		info: proto.HandoffRecord{
			ID: hex.EncodeToString(id[:]), Pane: x.Pane, Name: x.Name,
			From: proto.HandoffEnd{Agent: x.Agent, Account: s.accountName(x.AccountDir)},
			To:   proto.HandoffEnd{Agent: h.Agent, Account: h.Account},
			Kind: proto.HandoffAgent, Step: 1, At: s.now(),
		},
		old: x, pick: h, by: by, done: make(chan struct{}),
	}
	if h.Agent == x.Agent {
		run.info.Kind = proto.HandoffAccount
	}
	waits := h.When == proto.HandoffAfter && !atRest(x)
	if waits {
		run.info.Step = 0
	}
	s.mu.Lock()
	if by.desk != nil {
		if _, on := s.clients[by.desk]; !on {
			run.ended = deskGone
		}
	}
	// Again, with the record's own lock: of two picks at once, one runs.
	if s.handingOffLocked(x.Pane) || s.refreshes[x.Pane] != nil {
		s.mu.Unlock()
		return refuseText("switching already")
	}
	if s.handoffs == nil {
		s.handoffs = map[string]*handoffRun{}
	}
	s.handoffs[x.Pane] = run
	s.mu.Unlock()
	if waits {
		s.changeHandoff(run, func(*proto.HandoffRecord) {})
	} else {
		s.beginHandoff(ctx, run)
	}
	return proto.Result{Body: []byte(`{"id":"` + run.info.ID + `"}`)}
}

// handoffNow ends the wait for the task record of pane's hand off, as the
// console's switch now does, when h is that hand off's own pick with now
// for its time. It gives the record's id. Any other pick is not its word.
func (s *Service) handoffNow(pane string, h proto.ChatHandoff) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, r := s.handoffs[pane], s.refreshes[pane]
	if run == nil || run.info.Err != "" || run.info.Step != 1 || run.info.Kind != proto.HandoffAgent ||
		h.When != proto.HandoffNow || run.info.To != (proto.HandoffEnd{Agent: h.Agent, Account: h.Account}) ||
		r == nil || !r.waiting {
		return "", false
	}
	r.waiting = false
	close(r.skip)
	return run.info.ID, true
}

// beginHandoff starts the switch of run, which goes on after the phone's
// act answered. A hand off whose picker is gone does not begin: its record
// says why. At a turn's end, one that was dropped meanwhile does not either.
func (s *Service) beginHandoff(ctx context.Context, run *handoffRun) {
	err := s.handoffAllowed(run)
	live := false
	s.changeHandoff(run, func(h *proto.HandoffRecord) {
		if live = s.handoffs[h.Pane] == run && !run.begun; !live {
			return
		}
		run.begun = true
		if err != nil {
			h.Err = err.Error()
		} else if h.Step == 0 {
			h.Step = 1
		}
	})
	if !live {
		return
	}
	if err != nil {
		close(run.done)
		return
	}
	s.mu.Lock()
	life := s.life
	s.mu.Unlock()
	if life == nil { // no Run: a test's service
		life = context.WithoutCancel(ctx)
	}
	go s.runHandoff(life, run)
}

// handoffAllowed is nil while the phone that picked run's hand off is
// still paired, and the desk's link it came by lives.
func (s *Service) handoffAllowed(run *handoffRun) error {
	s.mu.Lock()
	why := run.ended
	s.mu.Unlock()
	if why == "" && run.by.desk == nil && run.by.phone != "" && !s.pairedPhone(run.by.phone) {
		why = phoneGone
	}
	if why == "" {
		return nil
	}
	return errors.New("Didn't hand off: " + why + ".")
}

// handoffsAtRest begins each hand off that waited for its turn's end,
// once its session rests. One whose agent left the pane is dropped.
func (s *Service) handoffsAtRest(ctx context.Context) {
	var due []*handoffRun
	dropped := false
	s.mu.Lock()
	missed := s.sampleMissedLocked()
	for pane, run := range s.handoffs {
		if run.info.Step != 0 || run.info.Err != "" {
			continue
		}
		x, ok := s.sessionAtLocked(pane)
		switch {
		case missed: // every pane would look empty
		case !ok || x.PID != run.old.PID || x.Start != run.old.Start:
			delete(s.handoffs, pane)
			dropped = true
		case atRest(x) && x.Ask == nil && !x.Permits:
			run.old = x // where it rests: its folder may have moved
			due = append(due, run)
		}
	}
	if dropped {
		s.applyHandoffsLocked()
	}
	s.mu.Unlock()
	if dropped {
		s.broadcast()
	}
	for _, run := range due {
		s.beginHandoff(ctx, run)
	}
}

// cancelHandoff drops the hand off with the record id while it waits for
// its turn's end: nothing of it ran.
func (s *Service) cancelHandoff(id string) proto.Result {
	s.mu.Lock()
	var run *handoffRun
	for _, r := range s.handoffs {
		if r.info.ID == id {
			run = r
		}
	}
	switch {
	case run == nil:
		s.mu.Unlock()
		return refuseText(notOnList)
	case run.info.Step != 0:
		s.mu.Unlock()
		return refuseText(handoffRuns)
	}
	delete(s.handoffs, run.info.Pane)
	s.applyHandoffsLocked()
	s.mu.Unlock()
	s.broadcast()
	return proto.Result{}
}

// sameLogin reports whether the account of the choice to holds the login x
// runs on.
func (s *Service) sameLogin(x sample.Session, to proto.ChatDestination) bool {
	acct, err := s.account(proto.NewSession{Agent: to.Agent, Account: to.Account})
	if err != nil {
		return false
	}
	was, _ := accounts.LoginOf(s.home(), x.Agent, x.AccountDir)
	next, err := accounts.LoginOf(s.home(), to.Agent, acct.folderOrEmpty())
	return err == nil && next.Same(was)
}

// switchOf is the switch that run's hand off runs. Hold s.mu, or be the
// one that runs it.
func (run *handoffRun) switchOf() proto.SwitchAgent {
	x, to := run.old, run.info.To
	n := proto.SwitchAgent{Agent: to.Agent, On: to.Account, ExpectedPID: x.PID, ExpectedStart: x.Start}
	if !atRest(x) { // now, mid-turn: it stops the turn and waits for no record
		n.Anyway, n.NoRefresh = true, true
	}
	if run.info.Kind == proto.HandoffAgent {
		n.Account, n.Handoff = to.Account, proto.Handoff(run.pick.Note)
		if !slices.Contains(accountAgents, to.Agent) {
			n.On = "" // an agent with no accounts takes no pick of one
		}
	}
	return n
}

// runHandoff runs the switch of run and keeps its record in step. The
// record stays when the switch returned: with its error, or in step 3
// until the new agent is seen.
func (s *Service) runHandoff(ctx context.Context, run *handoffRun) {
	defer close(run.done)
	x := run.old
	n := run.switchOf()
	body, err := json.Marshal(n)
	if err != nil {
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = err.Error() })
		return
	}
	res := s.switchAgentSteps(ctx, x.Pane, proto.Act{Text: string(body), Confirm: "y", FromPlaced: true, Console: true},
		func(step int) {
			if step != run.info.Step { // only this run writes it
				s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Step = step })
			}
		}, func() error { return s.handoffAllowed(run) })
	if res.Err != "" {
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = res.Err })
	}
}
