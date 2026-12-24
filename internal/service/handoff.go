package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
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
	delete(s.handoffs, run.info.Pane)
	s.applyHandoffsLocked()
	s.mu.Unlock()
	s.keepPane(run, false)
	s.broadcast()
	return proto.Result{}
}

// watchHandoffs reads the sample for each hand off whose switch returned.
// The new agent is in the pane: the record ends. The pane's command ended,
// or no agent showed within handoffLimit of step 3: the record says the
// agent did not start, with the pane's last lines. A record whose pane is
// gone from tmux goes too. One that failed stays until it is dismissed.
func (s *Service) watchHandoffs(now time.Time) {
	var failed, ended []*handoffRun
	changed := false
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
			delete(s.handoffs, pane)
			changed = true
		case run.info.Err != "" && now.Sub(run.failedAt) >= handoffKeep:
			// A terminal opens by a failed record's id: not for ever.
			delete(s.handoffs, pane)
			ended = append(ended, run)
			changed = true
		case run.info.Err != "" || run.info.Step != 3 || !returned:
		case agent && (x.PID != run.old.PID || x.Start != run.old.Start):
			delete(s.handoffs, pane)
			ended = append(ended, run)
			changed = true
		case dead[pane] || now.Sub(run.at3) >= handoffLimit:
			failed = append(failed, run)
			run.failedAt = now
		}
	}
	if changed {
		s.applyHandoffsLocked()
	}
	s.mu.Unlock()
	if changed {
		s.broadcast()
	}
	for _, run := range ended {
		s.keepPane(run, false)
	}
	for _, run := range failed {
		lines := s.paneTail(run.info.Pane)
		s.changeHandoff(run, func(h *proto.HandoffRecord) {
			if h.Err == "" {
				h.Err, h.Lines = sample.AgentLabel(h.To.Agent)+" did not start.", lines
			}
		})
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

// restartHandoff starts the old agent of the failed hand off with the
// record id again in its pane, with its conversation, on its account and
// in its folder, and drops the record. It is refused while an agent runs
// in the pane, and while the hand off may still bring its own.
func (s *Service) restartHandoff(ctx context.Context, id string) proto.Result {
	pane, ok := s.handoffPane(id)
	if !ok {
		return refuseText(notOnList)
	}
	// In the pane's hold: of two taps, one starts the agent.
	unlock := s.holdPane(pane)
	defer unlock()
	s.mu.Lock()
	run := s.handoffs[pane]
	if run == nil || run.info.ID != id {
		s.mu.Unlock()
		return refuseText(notOnList)
	}
	old, failed := run.old, run.info.Err != ""
	_, agent := s.sessionAtLocked(pane)
	s.mu.Unlock()
	bin := s.agentBin(old.Agent)
	switch {
	case agent:
		return refuseText(handoffAgentRuns)
	case !failed:
		return refuseText(handoffRuns)
	case bin == "":
		return refuseText(old.Agent + " is not installed here")
	case old.Cwd == "":
		return refuseText(hiddenFolder(old.Name))
	}
	act := advice.Action{Label: "restart", Steps: mux.Tmux{}.Respawn(pane, old.Cwd, nil, s.restartArgv(old, bin))}
	res := s.Actions.Do(ctx, act, "")
	if res.Err != "" || len(res.Ran) < len(act.Steps) {
		return res
	}
	s.mu.Lock()
	if s.handoffs[pane] == run {
		delete(s.handoffs, pane)
		s.applyHandoffsLocked()
	}
	s.mu.Unlock()
	s.keepPane(run, false)
	s.broadcast()
	s.sampleSoon()
	return res
}

// restartArgv is the command that starts old's agent again, run as bin:
// behind its account's environment, with its conversation when it has
// one, under its session's name.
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
	return append(env, guardArgv(s.guardLink(), s.goos(), old.Agent, old.Name, agent)...)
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
// record stays when the switch returned: with its error, and Back for a
// move that went back, or in step 3 until watchHandoffs sees the new agent.
func (s *Service) runHandoff(ctx context.Context, run *handoffRun) {
	defer close(run.done)
	x := run.old
	n := run.switchOf()
	body, err := json.Marshal(n)
	if err != nil {
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err = err.Error() })
		return
	}
	back := false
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
		}, func() { back = true })
	if res.Err != "" {
		// The old agent runs, or went back: its pane closes as before.
		s.keepPane(run, false)
		s.changeHandoff(run, func(h *proto.HandoffRecord) { h.Err, h.Back = res.Err, back })
	}
}
