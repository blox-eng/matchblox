package app

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// chainKey is a chain on a host: chains live on one host.
type chainKey struct{ host, id string }

// memberOf is a session as the chains name it.
func memberOf(s sample.Session) chains.Member { return desklist.MemberOf(s) }

// chainsOf are the chains host sent last.
func (m Model) chainsOf(host string) *state.ChainsView {
	if host == m.opt.Host {
		return m.chains
	}
	return m.stateOf(host).Chains
}

// headOf is the chain stoker that heads chain k's fuse.
func (m Model) headOf(k chainKey) (state.ChainStoker, bool) {
	return desklist.HeadOf(m.stateOf(k.host).Stokers, k.id)
}

// unitOf is the last chain stoker host lists for chain k, ended or not.
func (m Model) unitOf(k chainKey) (state.ChainStoker, bool) {
	us := m.stateOf(k.host).Stokers
	for i := len(us) - 1; i >= 0; i-- {
		if us[i].Chain == k.id {
			return us[i], true
		}
	}
	return state.ChainStoker{}, false
}

// hasUnit tells if host lists a chain stoker for chain k: a new run then
// goes to it as an order.
func (m Model) hasUnit(k chainKey) bool {
	_, ok := m.unitOf(k)
	return ok
}

// stokerChain is the chain whose stoker's agent s is: tmux session
// stoker-<id> on the stoker's server, for a chain stoker id of s's host.
func (m Model) stokerChain(s sample.Session) (chainKey, bool) {
	if !m.isStoker(s) {
		return chainKey{}, false
	}
	for _, u := range m.stateOf(s.Host).Stokers {
		if s.TmuxSession() == sample.StokerSession+"-"+u.ID {
			return chainKey{s.Host, u.Chain}, true
		}
	}
	return chainKey{}, false
}

// agentOf is the session of chain stoker id's agent on host.
func (m Model) agentOf(host, id string) (sample.Session, bool) {
	return desklist.AgentOf(m.all.sessions, host, m.stateOf(host).StokerServer, id)
}

// headRow is the chain stoker whose head row s is.
func (m Model) headRow(s sample.Session) (state.ChainStoker, bool) { return m.chainIx.HeadRow(s) }

// chainName is the name of chain k, as the service names it: its first
// member's that host lists.
func (m Model) chainName(k chainKey) string {
	cv := m.chainsOf(k.host)
	if cv == nil {
		return k.id
	}
	for _, c := range cv.Chains {
		if c.ID != k.id {
			continue
		}
		for _, mb := range c.Members {
			for _, s := range m.sessionsOf(k.host) {
				if s.Name != "" && memberOf(s).Same(mb) {
					return s.Name
				}
			}
		}
	}
	return k.id
}

func (m Model) chainKeyOf(s sample.Session) (chainKey, bool) {
	k, ok := m.chainIx.Of[desklist.KeyOf(s)]
	return chainKey{k.Host, k.ID}, ok
}

// needGroup is the group a session is listed in: its own, or its chain's.
func (m Model) needGroup(s sample.Session) int { return m.chainIx.NeedGroup(s, m.groupOf(s)) }

// sparkKey is where a chain's spark is kept among the changes: apart from
// every pane, whose ids have no colon.
func sparkKey(k chainKey) paneKey { return paneKey{k.host, "chain:" + k.id} }

// noteSparks plays the spark of each chain whose spark moved since the
// console last saw it.
func (m *Model) noteSparks(host string, next *state.ChainsView, now time.Time) {
	if next == nil {
		return
	}
	was := map[string]time.Time{}
	if cv := m.chainsOf(host); cv != nil {
		for _, c := range cv.Chains {
			was[c.ID] = c.Spark
		}
	}
	for _, c := range next.Chains {
		if !c.Spark.IsZero() && !c.Spark.Equal(was[c.ID]) {
			m.changes[sparkKey(chainKey{host, c.ID})] = change{kind: changeSpark, at: now}
		}
	}
}

// teamsOf are the teams s is in, in the order they formed: it draws in the
// first one's fuse.
func (m Model) teamsOf(s sample.Session) []chains.Chain {
	return desklist.TeamsOf(m.chainsOf(s.Host), s)
}

// joinNews is the toast for a change of the teams from the console's last
// view to next: a match that joined a team, or a team that formed. "" for
// none, and on the first view.
func (m Model) joinNews(next *state.ChainsView, sessions []sample.Session) string {
	if next == nil || m.chains == nil && !m.have {
		return ""
	}
	name := func(mb chains.Member) string {
		for _, s := range sessions {
			if memberOf(s).Same(mb) {
				return s.Name
			}
		}
		return mb.Pane
	}
	was := map[string]chains.Chain{}
	if m.chains != nil {
		for _, c := range m.chains.Chains {
			was[c.ID] = c
		}
	}
	for _, c := range next.Chains {
		old, ok := was[c.ID]
		if !ok {
			var names []string
			for _, mb := range c.Members {
				names = append(names, name(mb))
			}
			return c.Name + " formed: " + strings.Join(names, ", ")
		}
		for _, mb := range c.Members {
			// a /clear or switch renames a member in its pane: no join
			if !slices.ContainsFunc(old.Members, func(o chains.Member) bool { return o.Same(mb) || o.Pane == mb.Pane }) {
				out := " · out of " + c.Name + " is in its menu, in the room"
				if m.width < 50 {
					out = " · m: out"
				}
				return name(mb) + " joined " + c.Name + out
			}
		}
	}
	return ""
}

// outOfTeam is the act that takes the match name out of team on host,
// from the console only: it asks first, as the match did not ask to leave.
// target is its pane, or "sid:<id>" for a member that waits for recover.
func (m Model) outOfTeam(name, target, host, team string) action {
	what := "take " + name + " out of " + team
	return action{
		label:       what,
		say:         what, // the confirm's words: it has no command of its own
		rec:         proto.ChainPrefix + "out:" + target + "@" + team,
		destructive: true,
		host:        host,
	}
}

// sealedFamily is what a sealed night says to a start or an order of the
// person's.
const sealedFamily = "the night is sealed: answer the stoker's prompts, or give the order in the morning"

// headAsks tells if a chain stoker's agent waits for the person, and its
// question.
func (m Model) headAsks(s sample.Session) (string, bool) {
	if !m.asks(s) && !s.Asks && !s.Permits {
		return "", false
	}
	if s.Ask != nil && len(s.Ask.Questions) > 0 {
		return s.Ask.Questions[0].Question, true
	}
	return m.lastWords(s), true
}

// sealedNight tells if host's stoker runs a night: the person answers
// prompts only.
func (m Model) sealedNight(host string) bool {
	v := m.stokerOf(host)
	return v != nil && v.On && v.Nightly
}

// headPane tells if a on head row s shows the stoker's pane: its run is
// on, or a night runs, and its agent has a pane.
func (m Model) headPane(s sample.Session, u state.ChainStoker) bool {
	return s.Pane != "" && (u.View.On || m.sealedNight(s.Host))
}

// headAct is a on the selected head row s: the stoker's pane in a popup,
// else the start sheet of its chain. A sealed night starts nothing.
func (m Model) headAct(s sample.Session, u state.ChainStoker) (tea.Model, tea.Cmd) {
	switch {
	case m.headPane(s, u):
		// The stoker's pane is on matchblox's own tmux server, which no
		// switch-client reaches: it opens in a popup, as on the STOKER tab.
		return m.openUnit(u)
	case m.sealedNight(s.Host):
		said := m.sayError(sealedFamily)
		return m, said
	}
	k, _ := m.chainKeyOf(s)
	return m.openChainSheet(k), nil
}

// stokeChain is F on the selected row: the start sheet of its chain, or a
// on its head when it has one.
func (m Model) stokeChain() (tea.Model, tea.Cmd) {
	s, ok := m.selectedSession()
	if !ok {
		return m, nil
	}
	if u, head := m.headRow(s); head {
		return m.headAct(s, u)
	}
	k, chained := m.chainKeyOf(s)
	if !chained {
		said := m.sayError(s.Name + " is in no chain")
		return m, said
	}
	for i, h := range m.snap.Sessions {
		hk, _ := m.chainKeyOf(h)
		if u, head := m.headRow(h); head && hk == k {
			m.selectRow(len(m.doors) + i)
			return m.headAct(h, u)
		}
	}
	return m.startChain(k), nil
}

// startChain opens the start sheet of chain k, which has no head row. A
// sealed night starts nothing.
func (m Model) startChain(k chainKey) Model {
	if m.sealedNight(k.host) {
		m.sayError(sealedFamily)
		return m
	}
	return m.openChainSheet(k)
}

// titleOf names a session in a title: a head row by its
// chain, not by its agent's tmux session.
func (m Model) titleOf(s sample.Session) string {
	if u, head := m.headRow(s); head {
		return "stoker of chain " + u.Name
	}
	return s.Name
}

// openChainSheet opens the start sheet of chain k: a run of its stoker
// needs an order and its goes.
func (m Model) openChainSheet(k chainKey) Model {
	name := m.chainLabel(k)
	if u, ok := m.unitOf(k); ok {
		name = u.Name // the service's name for it
	}
	m.sheet = &sheet{host: k.host, chain: k.id, chainName: name, matches: m.chainIx.Present[desklist.ChainKey{Host: k.host, ID: k.id}]}
	m.pending = nil
	return m
}
