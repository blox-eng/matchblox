package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// The limits of peer sends: one send from a session to another in
// PeerPairEvery, and PeerSendsPerHour sends from one session in an hour.
const (
	PeerPairEvery    = 30 * time.Second
	PeerSendsPerHour = 20
)

const sendOff = `send is off on this host: [chains] send = "off"`

// didNotGet is what the sender of a waiting line hears when it is dropped
// before it went: who did not get it, and why.
func didNotGet(who, why string) string { return who + " did not get your line: " + why }

// peerShowWait is how long a typed line has to show in the prompt before
// matchblox clears it.
var peerShowWait = 2 * time.Second

// isSend tells if act a is a plain send (message:<pane>), and to which pane.
func isSend(a proto.Act) (string, bool) {
	return strings.CutPrefix(a.RecID, "message:")
}

// peerAct is the pane a peer send goes to, when act a is one: a plain send
// whose sender the service found itself, by the caller's pid, and that is
// not the stoker's.
func (s *Service) peerAct(a proto.Act) (string, bool) {
	pane, ok := isSend(a)
	if _, own := s.unitOf(a); !ok || !a.FromKnown || own {
		return "", false
	}
	return pane, true
}

// peerSend sends one line from the session sender to the one it may reach in
// pane, as "[from <sender> <pane>] <text>". It stores the text first: a long
// one, or one of several lines, goes as its start and the command that
// shows it all. The tag is matchblox's, from the
// pane the service found for the sender. A mate that rests and reads a
// prompt line gets it typed; a busy one hears it at its next step (Codex:
// typed once it rests); OpenCode gets none. It is no stoker step: it counts
// in no run, drives no pane and gives no go.
func (s *Service) peerSend(ctx context.Context, sender sample.Session, pane string, a proto.Act) proto.Result {
	if a.Confirm != "y" {
		return proto.Result{Err: "needs confirm"}
	}
	text, left, err := cleanMessage(a.Text)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	a.Text = text
	var res proto.Result
	if id, ok := strings.CutPrefix(pane, "sid:"); ok {
		res = s.sendToWaiting(sender, id, a)
	} else {
		res = s.sendToPane(ctx, sender, pane, a)
	}
	if left > 0 && res.Err == "" {
		res.Note = fmt.Sprintf("%s. %d control %s left out.", strings.TrimSuffix(res.Note, "."), left, wereLeft(left))
	}
	return res
}

func wereLeft(n int) string {
	if n == 1 {
		return "character was"
	}
	return "characters were"
}

// sendToPane is peerSend to a session that runs in pane.
func (s *Service) sendToPane(ctx context.Context, sender sample.Session, pane string, a proto.Act) proto.Result {
	_, own := s.unitOf(proto.Act{From: pane})
	switch {
	case own:
		return proto.Result{Err: stokersOwn}
	case pane == a.From:
		return proto.Result{Err: "a session does not send to itself"}
	}
	x, ok := s.sessionAt(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	chainID, owner, no := s.mayReach(sender, x)
	if no.send != "" {
		return proto.Result{Err: no.send}
	}
	// Not into the inbox either: the agent would read it in its refresh turn.
	if err := s.switchingErr(pane, nil); err != nil {
		return proto.Result{Err: err.Error()}
	}
	now := s.now()
	slot, err := s.peers.reserve(a.From, pane, x.Name, now)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	m, err := s.storeMessage(sender, x, a.Text, now)
	if err != nil {
		s.peers.release(slot)
		return proto.Result{Err: notSent(x.Name, err)}
	}
	tag := peerTag(sender)
	line := lineOf(tag, m)
	rec := peerRecord{At: now, From: sender.Name, FromPane: a.From, To: x.Name, ToPane: pane, Len: len(a.Text), SHA256: sum(a.Text)}
	inbox := func(note string) proto.Result {
		if err := s.postMessage(chainID, x, chains.Item{At: now, Text: line, From: memberOf(sender), Owner: owner, ID: m.ID}); err != nil {
			s.peers.release(slot)
			s.forgetMessage(m.ID)
			return proto.Result{Err: notSent(x.Name, err)}
		}
		rec.Via, rec.Result = "inbox", "queued"
		s.logPeer(rec)
		return proto.Result{Note: note}
	}
	switch {
	case x.Agent == "opencode":
		return inbox("kept for " + x.Name + ": OpenCode takes no typed lines. It shows in matchblox peek " + x.Name + ".")
	case !readsPrompt[x.Agent]:
		return inbox("queued for " + x.Name + ": it takes no typed lines. It hears the line at its next step.")
	}
	wait := func(why string) proto.Result { return inbox(queuedFor(x, why)) }
	why, err := s.peerWait(pane, x)
	switch {
	case err != nil:
		s.peers.release(slot)
		s.forgetMessage(m.ID)
		return proto.Result{Err: err.Error()}
	case why != "":
		return wait(why)
	case s.lineWaits(x):
		return wait("a line to it waits before yours")
	}
	// A pane takes one typed line at a time: a send while one types waits for
	// its next rest.
	if !s.peers.claim(pane) {
		return wait("a line to it types now")
	}
	res, typed, cleared, stuck := s.typeLine(ctx, x, line, tag, peerLead, nil)
	s.peers.unclaim(pane)
	if !typed || cleared {
		why, _ := s.peerWait(pane, x)
		if !typed && why == "" {
			why = "its prompt would not take it now"
		} else if why == "" {
			why = "its prompt did not show the line"
		}
		return wait(why)
	}
	if stuck || res.Err != "" {
		rec.Via, rec.Result = "typed", typedResult(res)
		s.logPeer(rec)
		return res
	}
	s.arrived(m.ID, now)
	s.spark(chainID, now)
	rec.Via, rec.Result = "typed", typedResult(res)
	s.logPeer(rec)
	return proto.Result{Ran: res.Ran, Note: "sent"}
}

// queuedFor is what the sender of a line that waits hears: why it waits. It
// is typed at the match's rest, unless a Claude Code match hears it first, at
// its next step.
func queuedFor(x sample.Session, why string) string {
	return "queued for " + x.Name + ": " + why + ". It gets the line at its next rest."
}

// peerTries is how many rests a waiting line gets to show in the prompt.
const peerTries = 3

// lineWaits tells if a line waits in x's inbox.
func (s *Service) lineWaits(x sample.Session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chainsLocked().HasLine(memberOf(x))
}

// deliverAtRest types the oldest line waiting in the inbox of each match
// that rests now, with an empty prompt: one line a pane each sample. A line
// no key reached waits for a later rest, and so does one typed and cleared,
// up to peerTries; then its sender hears it did not go. A line that may
// still be in the prompt is dropped, so it is never typed twice. A line
// waits while its match lives, however long; one whose sender may no longer
// send it is dropped, and its sender hears why. A sample that missed the
// sessions changes nothing.
func (s *Service) deliverAtRest(now time.Time) {
	s.mu.Lock()
	var at []sample.Session
	if !s.sampleMissedLocked() {
		for _, x := range s.cur.Sessions {
			if readsPrompt[x.Agent] && !s.onStokerServer(x.Pane) && s.chainsLocked().HasLine(memberOf(x)) {
				at = append(at, x)
			}
		}
	}
	s.mu.Unlock()
	for _, x := range at {
		if why, err := s.peerWait(x.Pane, x); err != nil || why != "" || !s.peers.claim(x.Pane) {
			continue
		}
		s.typeWaiting(x, now)
		s.peers.unclaim(x.Pane)
	}
}

// typeWaiting types the oldest line in x's inbox, and tells its sender what
// came of it. The caller claimed x's pane.
func (s *Service) typeWaiting(x sample.Session, now time.Time) {
	me := memberOf(x)
	s.mu.Lock()
	it, ok := s.chainsLocked().TakeLine(me)
	s.mu.Unlock()
	if !ok {
		return
	}
	note := ""
	if no := s.mayStillReach(it, x); no.late != "" {
		note = didNotGet(x.Name, no.late)
	} else {
		tag, _, _ := strings.Cut(it.Text, "] ")
		res, typed, cleared, stuck := s.typeLine(context.Background(), x, it.Text, tag+"]", peerLead, nil)
		if typed {
			s.logTyped(it, x, res, now)
		}
		switch {
		case !typed: // no key went: it waits for a later rest
		case cleared:
			if it.Tries++; it.Tries == peerTries {
				note = fmt.Sprintf("%s could not take your line: it did not show after %d tries", x.Name, peerTries)
			}
		case stuck:
			note = didNotGet(x.Name, "matchblox could not clear it")
		case res.Err != "":
			note = didNotGet(x.Name, "its prompt would not take it")
		default:
			s.arrived(it.ID, now)
			note = gotYourLine(x.Name, "typed", now)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.chainsLocked()
	if note == "" {
		st.GiveBack(me, chains.Taken{Items: []chains.Item{it}})
	} else {
		st.Post(it.From, note, now)
	}
	s.saveTakenLocked()
}

// typeLine types line and Enter into x's pane, which rests: never over a
// draft or into a pane in copy mode, each key guarded as a stoker step is,
// and Enter only once the prompt shows a line that starts with lead. A
// line that does not show in peerShowWait is cleared. typed tells if any
// key reached the pane, cleared if the line typed did not go and is cleared
// from the prompt, and stuck if it did not go and its clear failed: it may
// still be there. own is the refresh that types line as its request: only
// it passes the pane's switching mark. It is nil for any other line.
func (s *Service) typeLine(ctx context.Context, x sample.Session, line, tag, lead string, own *refreshRun) (res proto.Result, typed, cleared, stuck bool) {
	pane := x.Pane
	defer s.holdPane(pane)()
	if err := s.switchingErr(pane, own); err != nil {
		return proto.Result{Err: err.Error()}, false, false, false
	}
	// Read again under the hold: the look before it may be stale.
	switch why, err := s.peerWait(pane, x); {
	case err != nil:
		return proto.Result{Err: err.Error()}, false, false, false
	case why != "":
		return proto.Result{Err: why}, false, false, false
	}
	run := s.Actions
	if own != nil {
		run.Messageable = func(pane string, pid int) error { return s.messageableFor(pane, pid, own) }
		run.Stokable = func(pane, typed string) error { return s.stokableFor(pane, typed, own) }
	}
	// A refresh request is no chain-mate's line: the plain stoker guard holds.
	g := advice.Guard{PID: x.PID, StartTicks: x.Start, RestPane: pane, StokePane: pane, MessagePane: pane, MessagePID: x.PID, PeerLine: own == nil}
	res = run.Do(ctx, peerStep(s.mux().Type(pane, line), g), "y")
	if len(res.Ran) == 0 {
		return refusedStep(res), false, false, false
	}
	if !s.showsLine(ctx, pane, lead) {
		cleared = s.clearLine(ctx, pane)
		return proto.Result{Ran: res.Ran, Err: "not delivered: " + x.Name + " did not show the line"}, true, cleared, !cleared
	}
	g.Typed = tag
	enter := run.Do(ctx, peerStep(s.mux().Keys(pane, "Enter"), g), "y")
	res.Ran = append(res.Ran, enter.Ran...)
	if len(enter.Ran) == 0 {
		// The line stays the mate's draft unless it goes: clear it while it is
		// still ours alone.
		if screen, ok := s.mux().Screens([]string{pane})[pane]; ok && strings.HasPrefix(said.Draft(screen), tag) {
			cleared = s.clearLine(ctx, pane)
			stuck = !cleared
		}
		enter = refusedStep(enter)
		return proto.Result{Ran: res.Ran, Err: enter.Err}, true, cleared, stuck
	}
	s.latchRest(pane)
	return res, true, false, false
}

func peerStep(step []string, g advice.Guard) advice.Action {
	return advice.Action{Label: "peer send", Steps: [][]string{step}, Destructive: true, Guards: []advice.Guard{g}}
}

// refusedStep is the result of a step that did not run, its guard's
// refusal as the error.
func refusedStep(res proto.Result) proto.Result {
	if res.Err == "" && len(res.Skipped) > 0 {
		res.Err, res.Skipped = res.Skipped[0], nil
	}
	return res
}

func typedResult(res proto.Result) string {
	switch {
	case res.Err == "" && len(res.Ran) == 2:
		return "sent"
	case len(res.Ran) == 1 && strings.HasSuffix(res.Err, "did not show the line"):
		return "typed, cleared"
	}
	return "typed, not sent"
}

// showsLine reads the pane until its prompt shows a line that starts with
// lead, for up to peerShowWait.
func (s *Service) showsLine(ctx context.Context, pane, lead string) bool {
	deadline := time.Now().Add(peerShowWait)
	for {
		if screen, ok := s.mux().Screens([]string{pane})[pane]; ok && strings.HasPrefix(said.Draft(screen), lead) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// clearLine empties the prompt line of pane, even after the act ends: a
// typed line must not stay behind as a draft. It tells if the clear ran.
func (s *Service) clearLine(ctx context.Context, pane string) bool {
	res := s.Actions.Do(context.WithoutCancel(ctx), advice.Action{Label: "peer send", Steps: [][]string{s.mux().Keys(pane, "C-u")}, Destructive: true}, "y")
	if res.Err != "" {
		fmt.Fprintln(os.Stderr, "matchblox: peer send: the line in", pane, "is not cleared:", res.Err)
		return false
	}
	return true
}

// sendToWaiting puts sender's line in the inbox of the chain-mate whose
// conversation id waits for recover: its pane went with its server.
// Recover reopens it with the same id, and then it reads the line.
func (s *Service) sendToWaiting(sender sample.Session, id string, a proto.Act) proto.Result {
	s.mu.Lock()
	w, ok := s.waiting[id]
	s.mu.Unlock()
	if !ok {
		return proto.Result{Err: "no match waits for recover as " + id}
	}
	to := chains.Member{SessionID: id}
	chainID, owner, no := s.mayReach(sender, sample.Session{SessionID: id, Name: w.Name, Cwd: s.recordedCwd(id)})
	switch {
	case no.send != "" && s.ChainsSend == "chain":
		return proto.Result{Err: "you are not chained with " + w.Name}
	case no.send != "":
		return proto.Result{Err: no.send}
	}
	now := s.now()
	slot, err := s.peers.reserve(a.From, "sid:"+id, w.Name, now)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	m, err := s.storeMessage(sender, sample.Session{SessionID: id, Name: w.Name}, a.Text, now)
	if err != nil {
		s.peers.release(slot)
		return proto.Result{Err: notSent(w.Name, err)}
	}
	s.mu.Lock()
	st := s.chainsLocked()
	if err := st.PostLine(to, chains.Item{At: now, Text: lineOf(peerTag(sender), m), From: memberOf(sender), Owner: owner, ID: m.ID}); err != nil {
		s.mu.Unlock()
		s.peers.release(slot)
		s.forgetMessage(m.ID)
		return proto.Result{Err: notSent(w.Name, err)}
	}
	n, _ := st.InboxCount(to)
	err = s.saveChainsLocked() // it may wait for days, across restarts
	s.mu.Unlock()
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: chains.json:", err)
	}
	s.spark(chainID, now)
	s.logPeer(peerRecord{At: now, From: sender.Name, FromPane: a.From, To: w.Name, ToPane: "sid:" + id,
		Len: len(a.Text), SHA256: sum(a.Text), Via: "inbox", Result: "queued"})
	return proto.Result{Note: fmt.Sprintf("%s waits for recover: your line waits in its inbox (%d now)", w.Name, n)}
}

// storeMessage stores text from sender to to.
func (s *Service) storeMessage(sender, to sample.Session, text string, now time.Time) (messages.Message, error) {
	m := messages.Message{At: now, From: memberOf(sender), FromName: sender.Name, To: memberOf(to), ToName: to.Name, Text: text}
	var err error
	m.ID, err = s.Messages.Add(m)
	return m, err
}

// recordedCwd is the folder of the conversation id in the recovery record.
func (s *Service) recordedCwd(id string) string {
	if s.Recovery == nil {
		return ""
	}
	entries := s.Recovery.List()
	if i := slices.IndexFunc(entries, func(e recovery.Entry) bool { return e.ConversationID == id }); i >= 0 {
		return entries[i].Cwd
	}
	return ""
}

// postMessage puts line in x's inbox, saves it and sparks the chain. It
// fails when the inbox takes no more messages.
func (s *Service) postMessage(chainID string, x sample.Session, line chains.Item) error {
	s.mu.Lock()
	err := s.chainsLocked().PostLine(memberOf(x), line)
	if err == nil {
		s.saveTakenLocked() // its sender hears it waits: a restart must not lose it
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.spark(chainID, line.At)
	return nil
}

// notSent is what the sender hears when the inbox of who refused its line
// with err.
func notSent(who string, err error) string {
	if full, ok := errors.AsType[*chains.FullError](err); ok {
		return fmt.Sprintf("not sent: %s has %d unread messages. Send again once it has read them.", who, full.Unread)
	}
	return "not sent: " + err.Error()
}

// spark marks the chain and sends the consoles the spark at once.
func (s *Service) spark(chainID string, now time.Time) {
	s.mu.Lock()
	st := s.chainsLocked()
	st.Spark(chainID, now)
	s.cur.Chains = chainsView(st, s.waiting)
	s.mu.Unlock()
	s.broadcast()
}

func (s *Service) sessionOf(m chains.Member) (sample.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionOfLocked(m)
}

// personTypes is how long a person's key in a pane keeps chain lines out
// of it.
const personTypes = 2 * time.Minute

// peerWait is why the receiver cannot take a typed line now, read now:
// "" when it can. err: the receiver is gone, or another agent runs in its
// pane, so the line has nobody to wait for.
func (s *Service) peerWait(pane string, x sample.Session) (why string, err error) {
	cur, ok := s.sessionAt(pane)
	switch {
	case !ok:
		return "", fmt.Errorf("no agent session in %s any more", pane)
	case cur.PID != x.PID:
		return "", fmt.Errorf("another agent runs in %s now", pane)
	case cur.Ask != nil:
		return "it asks a question now", nil
	case cur.Permits:
		return "it shows a permission prompt", nil
	}
	if h, held := s.heldIn(pane, cur); held {
		if h.By == holds.ByStoker {
			return "the stoker holds it", nil
		}
		return "it is parked", nil
	}
	if it, ok := s.queued(pane); ok && it.State == queue.StatePermission {
		return "it shows a permission prompt", nil
	}
	if !s.resting(pane) {
		return "it is busy", nil
	}
	if mode, err := s.mux().InMode(pane); err != nil {
		return "its pane cannot be read", nil
	} else if mode {
		return "its pane is in copy mode", nil
	}
	// A prompt can be empty while a person starts to type: the line would
	// mix into theirs.
	if at := s.mux().TypedAt(pane); !at.IsZero() && s.now().Sub(at) < personTypes {
		return "a person types in it", nil
	}
	screen, ok := s.mux().Screens([]string{pane})[pane]
	if !ok {
		return "its pane cannot be read", nil
	}
	switch _, kind := said.Screen(screen); {
	case kind == said.Permits:
		return "it shows a permission prompt", nil
	case kind == said.Asks:
		return "it asks a question now", nil
	case said.Draft(screen) != "":
		return "it has a draft in its prompt", nil
	}
	return "", nil
}

// peerStokable is the stoker's screen guard for a chain-mate's line, read
// now: no menu, no question, no draft but the line's own. A session that
// waits for you may take the line: it wakes it.
func (s *Service) peerStokable(pane, typed string) error {
	screen, ok := s.mux().Screens([]string{pane})[pane]
	if !ok {
		return fmt.Errorf("the pane %s cannot be read", pane)
	}
	return stokableScreen(pane, screen, typed)
}

// gotYourLine is what the sender of a line that waited hears once its
// match got it: typed into its prompt, or heard at its next step.
func gotYourLine(name, how string, at time.Time) string {
	return fmt.Sprintf("[matchblox] %s got your line (%s %s)", name, how, at.Format("15:04"))
}

// notInALine tells if r would end a line, press a key, or make the line read
// as another: a control character, a line or paragraph separator, or a
// hidden format character (a bidi control, a zero-width space). The
// zero-width joiner of an emoji sequence passes.
func notInALine(r rune) bool {
	const zwj = 0x200d
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Cf, r) && r != zwj || unicode.Is(unicode.Bidi_Control, r)
}

// tagName is the sender for its tag: its name, without a character that
// would end the tag or the line, then its pane.
func tagName(x sample.Session) string {
	name := strings.Map(func(r rune) rune {
		if r == ']' || notInALine(r) {
			return -1
		}
		return r
	}, x.Name)
	if name = strings.TrimSpace(name); name == "" {
		return x.Pane
	}
	return name + " " + x.Pane
}

func peerTag(x sample.Session) string { return peerLead + tagName(x) + "]" }

// peerLead starts every peer line, as the prompt shows it.
const peerLead = "[from "

// peerSent is one peer send that counts in the limits; n tells it from
// the others.
type peerSent struct {
	from, to string
	at       time.Time
	n        uint64
}

// peerSends are the peer sends of the last hour, oldest first, and the
// panes a line types into now. mu is held only to read or change them, never
// while a send types.
type peerSends struct {
	mu     sync.Mutex
	sent   []peerSent
	typing map[string]bool
	last   uint64
}

// claim takes pane for one typed line; false when a line types there now.
func (p *peerSends) claim(pane string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.typing[pane] {
		return false
	}
	if p.typing == nil {
		p.typing = map[string]bool{}
	}
	p.typing[pane] = true
	return true
}

func (p *peerSends) unclaim(pane string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.typing, pane)
}

// reserve spends a slot of the limits for a send from to to, or says when
// the next is allowed.
func (p *peerSends) reserve(from, to, toName string, now time.Time) (uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(from, to, toName, now); err != nil {
		return 0, err
	}
	p.last++
	p.sent = append(p.sent, peerSent{from: from, to: to, at: now, n: p.last})
	return p.last, nil
}

// release gives back slot n: its send reached no pane.
func (p *peerSends) release(n uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = slices.DeleteFunc(p.sent, func(e peerSent) bool { return e.n == n })
}

// check is nil when from may send to the pane to (the session toName) at
// now; else when it may. It drops the sends older than an hour. Callers
// hold mu.
func (p *peerSends) check(from, to, toName string, now time.Time) error {
	var kept []peerSent
	var mine []time.Time
	var last time.Time
	for _, e := range p.sent {
		if now.Sub(e.at) >= time.Hour {
			continue
		}
		kept = append(kept, e)
		if e.from != from {
			continue
		}
		mine = append(mine, e.at)
		if e.to == to && e.at.After(last) {
			last = e.at
		}
	}
	p.sent = kept
	if !last.IsZero() && now.Sub(last) < PeerPairEvery {
		next := last.Add(PeerPairEvery)
		return fmt.Errorf("one send to %s in %s: the next is allowed at %s (in %s)", toName, PeerPairEvery, next.Format("15:04:05"), next.Sub(now).Round(time.Second))
	}
	if len(mine) >= PeerSendsPerHour {
		next := mine[len(mine)-PeerSendsPerHour].Add(time.Hour)
		return fmt.Errorf("%d sends an hour from one session: the next is allowed at %s (in %s)", PeerSendsPerHour, next.Format("15:04:05"), next.Sub(now).Round(time.Second))
	}
	return nil
}

// peerRecord is the log line of a peer send. It holds the text's length
// and sha256, never the text.
type peerRecord struct {
	At       time.Time `json:"at"`
	From     string    `json:"from"`
	FromPane string    `json:"from_pane"`
	To       string    `json:"to"`
	ToPane   string    `json:"to_pane"`
	Len      int       `json:"len"`
	SHA256   string    `json:"sha256"`
	Via      string    `json:"via"`    // typed, typed at rest or inbox
	Result   string    `json:"result"` // sent, queued, typed, cleared, or typed, not sent
}

// logTyped logs the line it, typed into x's prompt at its rest.
func (s *Service) logTyped(it chains.Item, x sample.Session, res proto.Result, now time.Time) {
	m, err := s.Messages.Get(it.ID)
	if err != nil { // a line from before messages were stored
		m.Text = it.Text
	}
	s.logPeer(peerRecord{At: now, From: m.FromName, FromPane: it.From.Pane, To: x.Name, ToPane: x.Pane,
		Len: len(m.Text), SHA256: sum(m.Text), Via: "typed at rest", Result: typedResult(res)})
}

func sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// logPeer writes a peer send to PeerLog, and to stderr, which is serve.log
// when a console started the service.
func (s *Service) logPeer(r peerRecord) {
	fmt.Fprintf(os.Stderr, "matchblox: peer send %s via %s: %s (%s) to %s (%s), %d bytes, sha256 %s\n",
		r.Result, r.Via, r.From, r.FromPane, r.To, r.ToPane, r.Len, r.SHA256)
	if s.PeerLog == "" {
		return
	}
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	f, err := os.OpenFile(s.PeerLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the service's own state folder
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: peers.jsonl:", err)
		return
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: peers.jsonl:", err)
	}
	if err := f.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: peers.jsonl:", err)
	}
}
