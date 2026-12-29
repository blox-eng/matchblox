package app

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// sideUnit is one entry of the list: one session, or a chain with its
// members in team order. waiting are the chain's members that wait for
// recover, elsewhere those whose row is in another chain of the list.
type sideUnit struct {
	chain     chainKey // zero for a session on its own
	members   []sample.Session
	waiting   []state.MateView
	elsewhere []elsewhere
}

// sideGroup is the units under one head: a state's sessions, or a chain's.
// count is its sessions. all is every session of a chain, where chain is set.
type sideGroup struct {
	group int // desklist.Waits … desklist.Held, or groupBack, groupChain, groupAlone
	chain chainKey
	count int
	units []sideUnit
	all   []sample.Session
}

// waitsOf are the members of unseen that wait for recover, as the doc of
// chain k's host tells them.
func (m Model) waitsOf(k chainKey, unseen []chains.Member) []state.MateView {
	cv := m.chainsOf(k.host)
	if cv == nil {
		return nil
	}
	var out []state.MateView
	for _, mb := range unseen {
		if i := slices.IndexFunc(cv.Mates, func(v state.MateView) bool { return v.Wait != nil && v.Member.Same(mb) }); i >= 0 {
			out = append(out, cv.Mates[i])
		}
	}
	return out
}

// sideTime is what a group orders its sessions by, as the board did: the
// wait, else the start, and the quiet ones by the last activity.
func (m Model) sideTime(h sideState, s sample.Session) time.Time {
	switch h {
	case sideNeed:
		return m.needSince(s)
	case sideDone, sideIdle:
		return m.lastActive(s)
	case sideBack:
		return m.lastActive(s)
	}
	return s.Started
}

// sideBefore orders two sessions of group g: the oldest first, the quiet
// ones newest first, and a session with no time last.
func (m Model) sideBefore(g int, a, b sample.Session) int {
	at, bt := m.sideTime(m.sideStateOf(a), a), m.sideTime(m.sideStateOf(b), b)
	switch {
	case at.IsZero() && !bt.IsZero():
		return 1
	case !at.IsZero() && bt.IsZero():
		return -1
	case g == desklist.Quiet:
		return bt.Compare(at)
	}
	return at.Compare(bt)
}

// shipTurn is the turn of s in SHIP. One the desk's list does not have there
// yet comes last.
func (m Model) shipTurn(s sample.Session) int {
	return cmp.Or(m.shipAt[desklist.KeyOf(s)].N, math.MaxInt)
}

// sideSessions are the sessions the list draws: every match on every host
// the console is linked to. The stoker's own agent is one only while it
// asks.
func (m Model) sideSessions() []sample.Session {
	return slices.DeleteFunc(slices.Clone(m.all.sessions), func(s sample.Session) bool {
		return m.isStoker(s) && !m.stokerAsksAsCard(s)
	})
}

// sideGroups are the groups that hold a session of the hosts in view, in
// their order. Each session is in the group of its own state, never of its
// chain's: a session that works stays out of NEEDS YOU (#737).
func (m Model) sideGroups() []sideGroup {
	if m.side != nil && m.side.built {
		return slices.Clip(m.side.groups)
	}
	groups := m.buildSideGroups()
	if m.side != nil {
		m.side.groups, m.side.built = groups, true
		m.side.builds++
	}
	return slices.Clip(groups)
}

// sideMemo keeps one build of the groups, and the order they give, for a
// step that changes nothing they are built from: a frame, the steps after
// a message, a move of the choice. builds counts its builds, for the tests.
type sideMemo struct {
	built           bool
	builds          int
	groups          []sideGroup
	order, walk     []paneKey
	ordered, walked bool
}

func (m Model) buildSideGroups() []sideGroup {
	// A member that waits in two teams is one row, in the first: a second
	// row with the same key would stop ↓, as for a session in two chains.
	placed := map[paneKey]bool{}
	once := func(k chainKey, ws []state.MateView) []state.MateView {
		return slices.DeleteFunc(ws, func(v state.MateView) bool {
			key := waitKey(k, v)
			had := placed[key]
			placed[key] = true
			return had
		})
	}
	listed := slices.DeleteFunc(m.sideSessions(), func(s sample.Session) bool { return !m.inView(s.Host) })
	if m.viewPrefs.ByChain {
		return m.chainGroups(listed, once)
	}
	by := map[int]*sideGroup{}
	for _, g := range sideHeads {
		by[g] = &sideGroup{group: g}
	}
	for _, s := range listed {
		g := by[m.sideStateOf(s).group()]
		g.count++
		g.units = append(g.units, sideUnit{members: []sample.Session{s}})
	}
	for _, g := range by {
		slices.SortStableFunc(g.units, func(a, b sideUnit) int { return m.sideBefore(g.group, a.members[0], b.members[0]) })
	}
	slices.SortStableFunc(by[desklist.Ship].units, func(a, b sideUnit) int {
		return cmp.Compare(m.shipTurn(a.members[0]), m.shipTurn(b.members[0]))
	})
	quiet := by[desklist.Quiet]
	for _, host := range m.hosts() { // the members that wait for recover, last in QUIET
		cv := m.chainsOf(host)
		if cv == nil || !m.inView(host) {
			continue
		}
		for _, c := range cv.Chains {
			k := chainKey{host, c.ID}
			_, unseen := m.members(k)
			if ws := once(k, m.waitsOf(k, unseen)); len(ws) > 0 {
				quiet.count += len(ws)
				quiet.units = append(quiet.units, sideUnit{chain: k, waiting: ws})
			}
		}
	}
	var out []sideGroup
	for _, g := range sideHeads {
		if len(by[g].units) > 0 {
			out = append(out, *by[g])
		}
	}
	return out
}

// sideOrder is the sessions of the list in drawn order: the units of each
// group in order, a chain's members in team order, a folded group's too.
func (m Model) sideOrder() []paneKey { return m.sidePanes(true) }

// sideWalk is the sessions ↑↓ walk: sideOrder without the rows of a folded
// group, which the list does not draw.
func (m Model) sideWalk() []paneKey { return m.sidePanes(false) }

func (m Model) sidePanes(folded bool) []paneKey {
	if m.side != nil {
		got, done := &m.side.walk, &m.side.walked
		if folded {
			got, done = &m.side.order, &m.side.ordered
		}
		if !*done {
			*got, *done = m.buildSidePanes(folded), true
		}
		return slices.Clip(*got)
	}
	return m.buildSidePanes(folded)
}

func (m Model) buildSidePanes(folded bool) []paneKey {
	var out []paneKey
	if folded || !m.sideFold[foldKey{group: desklist.Waits}] {
		for _, p := range m.proposals() {
			out = append(out, proposalKey(p.host, p.ID))
		}
	}
	for _, g := range m.sideGroups() {
		if !folded && m.sideFold[g.fold()] {
			continue
		}
		for _, u := range m.sideShows(g) {
			for _, s := range u.members {
				if !m.killing(s) {
					out = append(out, paneOf(s))
				}
			}
			for _, v := range u.waiting {
				out = append(out, waitKey(u.chain, v))
			}
		}
	}
	return out
}

// waitKey is the list's key of v, a member of chain k that waits for
// recover. Its pane starts with "wait:", which no pane key has: no live
// row and no act takes it for a session.
func waitKey(k chainKey, v state.MateView) paneKey {
	return paneKey{k.host, "wait:" + v.Member.SessionID}
}

// waits tells if k is the key of a member that waits for recover.
func (k paneKey) waits() bool { return strings.HasPrefix(k.pane, "wait:") }

// sideWaiting is the member that waits for recover whose row the list
// chooses, and its chain. false: the list chooses no such row.
func (m Model) sideWaiting() (state.MateView, chainKey, bool) {
	k := m.chosenSide()
	if !k.waits() {
		return state.MateView{}, chainKey{}, false
	}
	for _, g := range m.sideGroups() {
		for _, u := range g.units {
			for _, v := range u.waiting {
				if waitKey(u.chain, v) == k {
					return v, u.chain, true
				}
			}
		}
	}
	return state.MateView{}, chainKey{}, false
}

// shellWord is the row's shell tag: the word shell while a shell pane
// matchblox opened under s is still there, else "".
func (m Model) shellWord(s sample.Session) string {
	if m.shells == nil {
		return ""
	}
	id := m.shells[shellKey(s.Host, s.Pane)]
	if id == "" {
		return ""
	}
	// A peer's shell pane is not on this tmux. The same id here is another pane.
	if s.Host != "" && s.Host != m.opt.Host {
		return "shell"
	}
	if !m.shellLives(id) { // read on the poll: a draw asks tmux nothing
		return ""
	}
	return "shell"
}
