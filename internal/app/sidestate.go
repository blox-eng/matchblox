package app

import (
	"cmp"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// sideState is the state of a session in the list: its glyph and its
// words. The list groups it by the desk list's groups (group).
type sideState int

const (
	sideNeed sideState = iota
	sideShip           // it waits to merge (#743)
	sideDone
	sideWork
	sideBack  // its turn ended, and a shell it left still runs
	sideBlind // nothing reads its state
	sideIdle
	sideHeld // last: the builder put it away (#211)
)

// group is the desk list's group a session in state h sits in: a finished
// turn, an idle agent and one nothing reads are QUIET.
func (h sideState) group() int {
	return [...]int{desklist.Waits, desklist.Ship, desklist.Quiet, desklist.Working, groupBack, desklist.Quiet, desklist.Quiet, desklist.Held}[h]
}

// head is the name of h's group.
func (h sideState) head() string { return groupName(h.group()) }

// String is the state's own word, for a test's words: two states share
// QUIET.
func (h sideState) String() string {
	return [...]string{"needs you", "in ship", "done", "working", "in background", "no reading", "idle", "held"}[h]
}

// sideStateOf is the state of a session: the first rule that holds. A park
// by the owner holds anything. A review that waits, went out unreviewed or
// cannot be read needs the owner before the rest, unless the session is
// held: a held session shows only in HELD (owner, 2026-12-09). A question,
// a permission or a go needs the owner even while the session works or
// the stoker holds it. A session that waits on a ship runs on the agent's
// own state. A finished match is idle.
func (m Model) sideStateOf(s sample.Session) sideState {
	h, held := m.holdOf(s)
	if p, ok := m.pendingOf(s); ok && p.kind == actPark { // a park sent shows at once
		if p.want {
			return sideHeld
		}
		held = false
	}
	if held && h.By == holdByYou {
		return sideHeld
	}
	if r, ok := m.reviewOf(s); ok && review.NeedsOwner(r.State) && !held {
		return sideNeed
	}
	if held && !m.asksNow(s) && !m.goWaitsOn(s) {
		return sideHeld // the stoker's hold, as the list has it, however old
	}
	if g, ok := desklist.SpotGroup(s, m.asksNow(s) || m.goWaitsOn(s)); ok {
		switch {
		case g == desklist.Ship:
			return sideShip
		case g == desklist.Working:
			return sideBack // it failed, and a shell of it runs
		}
		return sideNeed
	}
	back := !s.Busy && (s.Status == sample.StatusShell || s.Status != sample.StatusAgents && len(s.Shells) > 0)
	if age := s.Age(); age == "cold" || age == "stale" || s.Stopped() {
		if _, waits := m.shipNeeds(s, shipWaits); back && waits {
			return sideNeed
		}
		if back && !s.Stopped() { // a wait of another day is cold; the shell runs on
			return sideBack
		}
		return sideIdle
	}
	if m.asksNow(s) || m.goWaitsOn(s) {
		return sideNeed
	}
	if held {
		return sideHeld
	}
	if s.Busy || s.Status == sample.StatusAgents {
		return sideWork
	}
	if _, waits := m.waitOf(s); waits && !back { // a turn that ended with a shell left asks nothing: asksNow is above
		return sideNeed
	}
	if _, ok := m.shipNeeds(s, shipWaits); ok {
		return sideNeed
	}
	if back { // a stuck pull request may be what the shell works on; the row says it
		return sideBack
	}
	if _, ok := m.shipNeeds(s, shipStuck); ok {
		return sideNeed
	}
	if s.Status == "" {
		return sideBlind
	}
	if s.SigningIn {
		return sideIdle
	}
	if _, ok := m.refreshOf(s.Host, s.Pane); ok {
		return sideIdle
	}
	if m.finished(s) {
		return sideDone
	}
	return sideIdle
}

// finished tells if the session's last turn ended since the owner gave it
// the keys. It needs a proof: a turn end this console saw, or a KeysAt that
// the session's last activity is after. A session first seen idle, with no
// KeysAt, has no proof and is IDLE: the service restarts on each update and
// forgets KeysAt, and DONE must not fill with every idle agent.
func (m Model) finished(s sample.Session) bool {
	at := m.keysAtOf(s)
	_, saw := m.turnEnded[m.paneKeyOf(s)]
	if !saw && at.IsZero() {
		return false
	}
	return m.lastActive(s).After(at)
}

func (m Model) paneKeyOf(s sample.Session) paneKey { return m.paneKeyOn(m.opt.Host, s) }

// paneKeyOn is the key of s, on host when the sample names none.
func (m Model) paneKeyOn(host string, s sample.Session) paneKey {
	k := paneOf(s)
	k.host = cmp.Or(s.Host, host)
	return k
}

// keysAtOf is when the owner last gave s the keys: the later of the
// service's KeysAt (by session id) and this console's own give (by pane,
// for a session with no id yet).
func (m Model) keysAtOf(s sample.Session) time.Time {
	var at time.Time
	if s.SessionID != "" {
		at = m.keysAt[s.SessionID]
	}
	if g := m.gave[m.paneKeyOf(s)]; g.After(at) {
		at = g
	}
	return at
}

// noteGave records that this console gave s the keys.
func (m *Model) noteGave(s sample.Session) {
	if m.gave == nil {
		m.gave = map[paneKey]time.Time{}
	}
	m.gave[m.paneKeyOf(s)] = m.now()
}

// noteTurnEnds records each session of host that went from work to rest
// between prev and next. The first sample of a host (had false) holds none:
// a session first seen idle did not end a turn that this console saw. A
// session that works again loses its mark; a session that is gone loses it.
func (m *Model) noteTurnEnds(host string, prev []sample.Session, had bool, next []sample.Session) {
	if m.turnEnded == nil {
		m.turnEnded = map[paneKey]time.Time{}
	}
	was := map[string]bool{}
	for _, s := range prev {
		was[paneOf(s).pane] = s.Works()
	}
	here := map[paneKey]bool{}
	for _, s := range next {
		at := m.paneKeyOn(host, s)
		here[at] = true
		switch {
		case s.Works():
			delete(m.turnEnded, at)
		case had && was[at.pane]:
			m.turnEnded[at] = m.now()
		}
	}
	for at := range m.turnEnded {
		if at.host == host && !here[at] {
			delete(m.turnEnded, at)
		}
	}
}

// takeKeysAt replaces this host's KeysAt from st. It copies the snapshot's
// ids and drops this host's session ids that the snapshot does not name.
// Other hosts' ids stay: a home sample must not wipe a peer's times.
func (m *Model) takeKeysAt(prev []sample.Session, st proto.State) {
	if m.keysAt == nil {
		m.keysAt = map[string]time.Time{}
	}
	ours := map[string]struct{}{}
	for _, s := range prev {
		if s.SessionID != "" {
			ours[s.SessionID] = struct{}{}
		}
	}
	for _, s := range st.Sessions {
		if s.SessionID != "" {
			ours[s.SessionID] = struct{}{}
		}
	}
	for id := range ours {
		if _, ok := st.KeysAt[id]; !ok {
			delete(m.keysAt, id)
		}
	}
	for id, at := range st.KeysAt {
		if _, ok := ours[id]; ok {
			m.keysAt[id] = at
		}
	}
}

// heldWhy is the words of a hold: who holds the session, and why.
func (m Model) heldWhy(s sample.Session) string {
	h, ok := m.holdOf(s)
	switch {
	case !ok:
		return ""
	case h.By == holdByYou:
		until := ""
		if !h.Until.IsZero() {
			at, _ := m.stoppedAt(h.Until)
			until = " until " + at
		}
		return "parked by you" + until + " · z lets it go"
	case h.Why != "":
		return "held by the stoker · " + h.Why
	}
	return "held by the stoker"
}

// needCount is every session that needs the owner, on every host in view
// and in every chain, whatever the filters hide, and every rule proposal:
// one the owner parked is not counted unless it has a review card, nor one
// on a host that is not reached, nor one on a hidden host that s does not
// show.
func (m Model) needCount() int {
	n := len(m.proposals())
	for _, s := range m.sideSessions() {
		if m.sideStateOf(s) == sideNeed && !m.stale(s.Host) && (!m.hostHidden(s.Host) || m.inView(s.Host)) {
			n++
		}
	}
	return n
}

// doneCount is the finished sessions in the list.
func (m Model) doneCount() int {
	n := 0
	for _, g := range m.sideGroups() {
		for _, u := range g.units {
			for _, s := range u.members {
				if m.sideStateOf(s) == sideDone {
					n++
				}
			}
		}
	}
	return n
}
