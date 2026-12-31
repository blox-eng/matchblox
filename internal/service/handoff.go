package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// handoffRun is one pane's hand off from the app. info is what the doc
// shows of it, old the session it began on, pick what the phone chose and
// by the phone that chose it. ended is why by's pick must not run, as
// nextMode has it. done closes when its switch returned, or was refused
// before it began. s.mu guards info, old, ended, begun and at3.
type handoffRun struct {
	info  proto.HandoffRecord
	old   sample.Session
	pick  proto.ChatHandoff
	by    picker
	ended string
	begun bool // its switch was started, or refused: once
	done  chan struct{}
	at3   time.Time // when step 3 began
	// failedAt is when a look first saw the record's Err; kept, that the pane was
	// asked to stay when its command ends.
	failedAt time.Time
	kept     bool
}

// handoffRuns refuses the cancel of a hand off past its wait, and a
// restart of the old agent while the new one may still come up.
const handoffRuns = "The hand off runs now."

// handoffAgentRuns refuses a restart of the old agent in a pane that
// holds an agent.
const handoffAgentRuns = "An agent runs in this session."

// handoffPaneRuns refuses a restart in a pane whose command lives and is
// no agent the sample saw: the builder ends it, and nothing is killed.
const handoffPaneRuns = "Something still runs in this pane. Stop it in the terminal, then start again."

// handoffUnread refuses a restart while the last sample did not read the
// sessions: an agent may run in the pane.
const handoffUnread = "The host could not read its sessions just now. Try again."

// handoffNoPhone refuses a hand off that a desk relays without the phone's
// name, as a desk of an older release does: its record could not end with
// the phone's pairing.
const handoffNoPhone = "The desk did not say which phone hands off. Update matchblox on the desk."

// handoffNoNote refuses a note on a move: the conversation goes with it.
const handoffNoNote = "A move carries no note."

// switchingAlready refuses a second switch or hand off of a pane.
const switchingAlready = "switching already"

// handoffLimit is how long a new agent has, from step 3, to show in its
// pane before the hand off counts as failed.
var handoffLimit = time.Minute

// handoffLines is how many of the pane's last lines a failed hand off keeps.
const handoffLines = 6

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

// takenLocked reports whether pane is in a hand off, a switch or a record
// refresh: it takes no other hand off then. Hold s.mu.
func (s *Service) takenLocked(pane string) bool {
	return s.handingOffLocked(pane) || s.switches[pane] || s.refreshes[pane] != nil
}

// claimSwitch takes pane for one switch, from its first check to past its
// respawn: of a console's switch and a phone's hand off, one runs. own is
// the hand off that runs the switch, nil for the console's. With no
// refusal the claim is the caller's, which releases it on every way out.
func (s *Service) claimSwitch(pane string, own *handoffRun) (release func(), refusal string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.handoffs[pane]
	switch {
	case s.switches[pane]:
		return nil, switchingAlready
	case own != nil || run == nil || run.info.Err != "":
	case run.info.Step == 0:
		return nil, run.info.Name + " hands off to " + sample.AgentLabel(run.info.To.Agent) + " after this turn, from the app: drop it there, or wait"
	default:
		return nil, switchingAlready
	}
	if s.switches == nil {
		s.switches = map[string]bool{}
	}
	s.switches[pane] = true
	return func() {
		s.mu.Lock()
		delete(s.switches, pane)
		s.mu.Unlock()
	}, ""
}

// dropHandoffLocked takes run's record away. Every end of a record goes
// through it. The func it returns gives the pane back to tmux when the
// record kept it: call it once s.mu is free. Hold s.mu.
func (s *Service) dropHandoffLocked(run *handoffRun) (giveBack func()) {
	if s.handoffs[run.info.Pane] == run {
		delete(s.handoffs, run.info.Pane)
		s.applyHandoffsLocked()
	}
	return func() { s.keepPane(run, false) }
}

// giveKeptPanesBack stops keeping the panes of the hand offs in the state
// file of the service before this one: its records ended with it.
func (s *Service) giveKeptPanesBack() {
	if s.StatePath == "" || s.KeepPane == nil {
		return
	}
	old, err := state.Read(s.StatePath)
	if err != nil {
		return // no file yet, or one of another build: nothing to give back
	}
	for _, h := range old.Handoffs {
		_ = s.KeepPane(h.Pane, false) // a pane that is gone keeps nothing
	}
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
	if by.desk != nil && by.phone == "" {
		return refuseText(handoffNoPhone)
	}
	if id, ok := s.handoffNow(x.Pane, h); ok {
		return proto.Result{Body: []byte(`{"id":"` + id + `"}`)}
	}
	if s.waitsOn(x.Pane, x) {
		return refuseText(handoffAsks)
	}
	s.mu.Lock()
	taken := s.takenLocked(x.Pane)
	s.mu.Unlock()
	if taken {
		return refuseText(switchingAlready)
	}
	if err := proto.CheckExtra(h.Note); err != nil {
		return refuse(err)
	}
	if h.Note != "" && h.Agent == x.Agent {
		return refuseText(handoffNoNote)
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
		return refuseText(strings.TrimSpace(to.No + " " + to.Fix))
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
	if s.takenLocked(x.Pane) {
		s.mu.Unlock()
		return refuseText(switchingAlready)
	}
	giveBack := func() {}
	if failed := s.handoffs[x.Pane]; failed != nil {
		giveBack = s.dropHandoffLocked(failed)
	}
	if s.handoffs == nil {
		s.handoffs = map[string]*handoffRun{}
	}
	s.handoffs[x.Pane] = run
	s.mu.Unlock()
	giveBack()
	if by.desk == nil {
		// The answer gives the phone the record's id: its next act may name it.
		s.listNow("", run.info.ID)
	}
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
	var dropped []func()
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
			dropped = append(dropped, s.dropHandoffLocked(run))
		case atRest(x) && x.Ask == nil && !x.Permits:
			run.old = x // where it rests: its folder may have moved
			due = append(due, run)
		}
	}
	s.mu.Unlock()
	for _, giveBack := range dropped {
		giveBack()
	}
	if len(dropped) > 0 {
		s.broadcast()
	}
	for _, run := range due {
		s.beginHandoff(ctx, run)
	}
}

// cancelHandoff drops the hand off with the record id while it waits for
// its turn's end, when nothing of it ran, or once it failed.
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
	case run.info.Step != 0 && run.info.Err == "":
		s.mu.Unlock()
		return refuseText(handoffRuns)
	}
	giveBack := s.dropHandoffLocked(run)
	s.mu.Unlock()
	giveBack()
	s.broadcast()
	return proto.Result{}
}

// watchHandoffs reads the sample for each hand off whose switch returned.
// The new agent is in the pane: the record ends. The pane's command ended,
// or no agent showed within handoffLimit of step 3: the record says the
// agent did not start, with the pane's last lines. A record whose pane is
// gone from tmux goes too. One that failed stays until it is dismissed, its
// hour is over, or an agent shows in the pane after all.
func (s *Service) watchHandoffs(now time.Time) {
	var failed []*handoffRun
	var ended []func()
	s.mu.Lock()
	if s.sampleMissedLocked() { // every pane would look gone
		s.mu.Unlock()
		return
	}
	dead, there := map[string]bool{}, map[string]bool{}
	for _, p := range s.cur.Panes {
		there[p.ID], dead[p.ID] = true, p.Dead
	}
	for pane, run := range s.handoffs {
		x, agent := s.sessionAtLocked(pane)
		returned := false
		select {
		case <-run.done:
			returned = true
		default:
		}
		if run.info.Err != "" && run.failedAt.IsZero() {
			run.failedAt = now // this look's clock: the limit counts from it
		}
		switch {
		case !agent && !there[pane]:
			ended = append(ended, s.dropHandoffLocked(run))
		case run.info.Err != "" && now.Sub(run.failedAt) >= handoffKeep:
			// A terminal opens by a failed record's id: not for ever.
			ended = append(ended, s.dropHandoffLocked(run))
		case run.info.Step != 3 || !returned:
		case agent && (x.PID != run.old.PID || x.Start != run.old.Start):
			// The new agent, seen after the limit too: no row says it did
			// not start while it runs.
			ended = append(ended, s.dropHandoffLocked(run))
		case run.info.Err != "":
		case dead[pane] || now.Sub(run.at3) >= handoffLimit:
			failed = append(failed, run)
			run.failedAt = now
		}
	}
	s.mu.Unlock()
	for _, giveBack := range ended {
		giveBack()
	}
	if len(ended) > 0 {
		s.broadcast()
	}
	for _, run := range failed {
		lines := s.paneTail(run.info.Pane)
		said := false
		s.changeHandoff(run, func(h *proto.HandoffRecord) {
			if said = h.Err == ""; said {
				h.Err, h.Lines = sample.AgentLabel(h.To.Agent)+" did not start.", lines
			}
		})
		if said {
			handoffLog(run.old, run.info.To.Agent, run.info.To.Account, "failed: "+sample.AgentLabel(run.info.To.Agent)+" did not start.")
		}
	}
}

// handoffKeep is how long a failed hand off keeps its record.
var handoffKeep = time.Hour

// keepPane asks tmux to keep run's pane when its command ends, or to stop:
// only a pane that was kept is given back.
func (s *Service) keepPane(run *handoffRun, on bool) {
	s.mu.Lock()
	change := run.kept != on && s.KeepPane != nil
	if change {
		run.kept = on
	}
	s.mu.Unlock()
	if change {
		_ = s.KeepPane(run.info.Pane, on) // a pane that closes drops its record
	}
}

// paneTail is the last handoffLines lines with text on pane's screen,
// without their styles: the host's own words for a start that failed.
func (s *Service) paneTail(pane string) []string {
	var out []string
	for l := range strings.SplitSeq(said.Clean(s.Capture([]string{pane})[pane]), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out[max(0, len(out)-handoffLines):]
}

// failedHandoffPane is the pane of the failed hand off with the record id,
// as a session with no agent: what a terminal opens on. False when the
// pane is gone from tmux.
func (s *Service) failedHandoffPane(id string) (sample.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pane, run := range s.handoffs {
		if run.info.ID == id && run.info.Err != "" &&
			slices.ContainsFunc(s.cur.Panes, func(p sample.Pane) bool { return p.ID == pane }) {
			return sample.Session{Pane: pane, Name: run.info.Name}, true
		}
	}
	return sample.Session{}, false
}

// failedHandoff is the failed hand off with the record id in pane, which
// holds no agent, for an act that starts one there. It is refused while an
// agent runs in the pane, while the hand off may still bring its own, and
// while the old agent of a switch has not ended.
// The last sample is one word for that, and it is seconds old: a sample
// that missed refuses, and startIn reads tmux again right before the
// respawn. The caller holds the pane (holdPane): of two taps, one starts
// an agent.
func (s *Service) failedHandoff(id, pane string) (run *handoffRun, old sample.Session, refusal string) {
	s.mu.Lock()
	run = s.handoffs[pane]
	if run == nil || run.info.ID != id {
		s.mu.Unlock()
		return nil, old, notOnList
	}
	old = run.old
	failed := run.info.Err != ""
	_, agent := s.sessionAtLocked(pane)
	missed := s.sampleMissedLocked()
	s.mu.Unlock()
	switch {
	case missed: // every pane would look empty
		return nil, old, handoffUnread
	case agent:
		return nil, old, handoffAgentRuns
	case !failed:
		return nil, old, handoffRuns
	case s.runsStill(old): // it ignored its end, and may still write
		return nil, old, fmt.Sprintf("End %s (pid %d) first.", old.Agent, old.PID)
	case s.agentBin(old.Agent) == "":
		return nil, old, old.Agent + " is not installed here"
	case old.Cwd == "":
		return nil, old, hiddenFolder(old.Name)
	}
	return run, old, ""
}

// startIn respawns pane, which the sample saw no agent in, with argv in
// old's folder, and tells if it ran. No guard of a step says that a pane
// runs nothing: tmux says it here. before runs once tmux said so, right
// before the respawn.
func (s *Service) startIn(ctx context.Context, pane string, old sample.Session, argv []string, before func()) (res proto.Result, ran bool) {
	act := advice.Action{Label: "restart", Steps: mux.Tmux{}.Respawn(pane, old.Cwd, nil, argv)}
	if runs, err := s.paneRuns(pane); err != nil {
		return refuse(err), false
	} else if runs {
		// A start that hangs, or a shell.
		return refuseText(handoffPaneRuns), false
	}
	before()
	res = s.Actions.Do(ctx, act, "")
	return res, res.Err == "" && len(res.Ran) == len(act.Steps)
}

// restartHandoff starts the old agent of the failed hand off with the
// record id again in its pane, with its conversation, on its account and
// in its folder, and drops the record.
func (s *Service) restartHandoff(ctx context.Context, id string) proto.Result {
	pane, ok := s.handoffPane(id)
	if !ok {
		return refuseText(notOnList)
	}
	unlock := s.holdPane(pane)
	defer unlock()
	run, old, refusal := s.failedHandoff(id, pane)
	if refusal != "" {
		return refuseText(refusal)
	}
	log := func(what string) { handoffLog(old, old.Agent, run.info.From.Account, what) }
	began := false
	res, ran := s.startIn(ctx, pane, old, s.restartArgv(old, s.agentBin(old.Agent)), func() {
		began = true
		log("starts again")
		s.syncConfig(old.Agent, old.AccountDir) // what did not come is on the standard error
	})
	if !ran {
		if began {
			log("failed: " + cmp.Or(res.Err, strings.Join(res.Skipped, "; ")))
		}
		return res
	}
	log("done")
	s.mu.Lock()
	giveBack := s.dropHandoffLocked(run)
	s.mu.Unlock()
	giveBack()
	s.broadcast()
	s.sampleSoon()
	return res
}

// handoffNoRetry refuses a second try of a hand off to another agent: its
// record has no conversation that goes on.
const handoffNoRetry = "Only a switch to another account is tried again. Hand off again."

// retryHandoff tries the switch of the failed hand off with the record id
// again: the same conversation in its pane, on the account the record
// names. It answers once the pane runs the move, and the record says what
// comes of it, as it did the first time.
func (s *Service) retryHandoff(ctx context.Context, id string) proto.Result {
	pane, ok := s.handoffPane(id)
	if !ok {
		return refuseText(notOnList)
	}
	unlock := s.holdPane(pane)
	defer unlock()
	run, old, refusal := s.failedHandoff(id, pane)
	if refusal != "" {
		return refuseText(refusal)
	}
	to := run.info.To
	if run.info.Kind != proto.HandoffAccount {
		return refuseText(handoffNoRetry)
	}
	// What the account holds may have changed since the first try.
	_, acct, err := s.pickedAccount(proto.SwitchAgent{Agent: to.Agent, On: to.Account})
	if err == nil {
		err = s.checkMove(old, to.Account, acct)
	}
	if err != nil {
		return refuseUnlessRead(err)
	}
	if acct != nil {
		free, err := s.holdAccount(to.Agent, acct)
		if err != nil {
			return refuseUnlessRead(err)
		}
		defer free()
	}
	// The first try cut the turn, and its agent never got the line.
	argv, dir, _, err := s.moveLaunch(old, to.Account, acct, !atRest(old), s.KeepPane != nil)
	if err != nil {
		return refuse(err)
	}
	log := func(what string) { handoffLog(old, to.Agent, to.Account, what) }
	began := false
	res, ran := s.startIn(ctx, pane, old, argv, func() {
		began = true
		log("tries again")
		s.syncAccount(to.Agent, acct) // what did not come is on the standard error
	})
	if !ran {
		_ = os.RemoveAll(dir)
		if began {
			log("failed: " + cmp.Or(res.Err, strings.Join(res.Skipped, "; ")))
		}
		return res
	}
	s.changeHandoff(run, func(h *proto.HandoffRecord) {
		h.Err, h.Lines, h.Step = "", nil, 1
		run.failedAt = time.Time{}
	})
	s.mu.Lock()
	life := s.life
	s.mu.Unlock()
	if life == nil { // no Run: a test's service
		life = context.WithoutCancel(ctx)
	}
	go func() {
		why, note, _ := s.moved(life, dir, old.Name, to.Account, func() {})
		if note != "" {
			log(note)
		}
		if why != "" {
			log("failed: " + why)
		} else {
			log("done")
		}
		at := s.now()
		s.changeHandoff(run, func(h *proto.HandoffRecord) {
			// Step 3 with no error waits for the sample to see the agent.
			h.Err, h.Step = why, 3
			run.at3 = at
		})
		s.sampleSoon()
	}()
	return res
}

// paneRuns asks tmux now whether pane's command runs: an agent that came
// up since the last sample is one. A pane tmux does not list runs nothing,
// and its respawn fails by itself.
func (s *Service) paneRuns(pane string) (bool, error) {
	m := s.mux()
	if server, _ := sample.SplitPane(pane); server != "" {
		m = s.tmuxOn(server)
	}
	listed, err := m.ListStrict()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(listed, func(p mux.Pane) bool { return p.ID == pane })
	return i >= 0 && !listed[i].Dead, nil
}

// restartArgv is the command that starts old's agent again, run as bin:
// behind its account's environment, with its conversation when it has
// one, under its session's name, and with what its match keeps.
func (s *Service) restartArgv(old sample.Session, bin string) []string {
	agent := []string{bin}
	var env []string
	switch {
	case old.AccountDir != "":
		env = accounts.EnvArgv(old.Agent, old.AccountDir, false)
		if accounts.Under(accounts.Root(s.home()), old.AccountDir) {
			agent = append(agent, accounts.Args(old.Agent)...) // a hand-made folder may sign in by the keyring
		}
	case old.Agent == "claude":
		env = []string{"env", "-u", "CLAUDE_CONFIG_DIR"} // the default folder, whatever the pane ran on
	}
	if old.SessionID != "" && slices.Contains(recoverable, old.Agent) {
		agent = append(agent, resumeArgs(old.Agent, old.SessionID)...)
	}
	if old.Agent == "claude" {
		agent = append(agent, "--name", old.Name)
	}
	// A restart is a start by matchblox: the match's pushes wait for the
	// review as before, and its agent reads its brief.
	if keeps, bundle := s.matchKeeps(old); bundle != "" {
		if len(env) == 0 {
			env = []string{"env"}
		}
		env = append(env, keeps...)
		if old.Agent == "claude" {
			agent = append(agent, "--add-dir", bundle, "--append-system-prompt", matchBootstrap(bundle))
		}
	}
	return append(env, guardArgv(s.guardLink(), s.goos(), old.Agent, old.Name, agent)...)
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
// record stays when the switch returned: with its error, or in step 3 until
// watchHandoffs sees the new agent. A move that failed after the old agent
// ended keeps its pane too, with the move's words on it: no agent runs
// there, and the record offers both ways on (restartHandoff, retryHandoff).
func (s *Service) runHandoff(ctx context.Context, run *handoffRun) {
	defer close(run.done)
	x := run.old
	n := run.switchOf()
	body, err := json.Marshal(n)
	if err != nil {
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = err.Error() })
		return
	}
	release, refusal := s.claimSwitch(x.Pane, run)
	if refusal != "" {
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = refusal })
		return
	}
	defer release()
	stopped := false
	res := s.switchAgentSteps(ctx, x.Pane, proto.Act{Text: string(body), Confirm: "y", FromPlaced: true, Console: true},
		func(step int) {
			if step == run.info.Step { // only this run writes it
				return
			}
			at := s.now()
			s.changeHandoff(run, func(h *proto.HandoffRecord) {
				if h.Step = step; step == 3 {
					run.at3 = at
				}
			})
		}, func() error {
			if err := s.handoffAllowed(run); err != nil {
				return err
			}
			s.keepPane(run, true)
			return nil
		}, func() { stopped = true })
	switch {
	case res.Err == "":
	case stopped:
		// In step 3, an agent the sample sees in the pane ends the record.
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err, h.Step = res.Err, 3 })
	default:
		// The old agent runs: its pane closes as before.
		s.keepPane(run, false)
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = res.Err })
	}
}
