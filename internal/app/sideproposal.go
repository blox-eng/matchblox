package app

import (
	"cmp"
	"strconv"
	"strings"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// hostProposal is a rule proposal and the host whose scan made it.
type hostProposal struct {
	host string
	review.Proposal
}

// proposals are the rule proposals of the hosts in view that answer, in
// Hosts order: they lead NEEDS YOU.
func (m Model) proposals() []hostProposal {
	var out []hostProposal
	add := func(host string, ps []review.Proposal) {
		if !m.inView(host) || m.stale(host) {
			return
		}
		for _, p := range ps {
			out = append(out, hostProposal{host, p})
		}
	}
	add(m.opt.Host, m.homeRules)
	for _, l := range m.peers {
		add(l.host, l.st.Proposals)
	}
	return out
}

// proposalKey is the list's key of a proposal. Its pane starts with
// "rule:", which no pane key has: no session act takes it.
func proposalKey(host, id string) paneKey { return paneKey{host, "rule:" + id} }

// proposes tells if k is the key of a rule proposal.
func (k paneKey) proposes() bool { return strings.HasPrefix(k.pane, "rule:") }

// chosenProposal is the proposal whose card the list chooses.
func (m Model) chosenProposal() (hostProposal, bool) {
	k := m.chosenSide()
	if !k.proposes() {
		return hostProposal{}, false
	}
	for _, p := range m.proposals() {
		if proposalKey(p.host, p.ID) == k {
			return p, true
		}
	}
	return hostProposal{}, false
}

// rulePlaceWords are the places a rule can live, by its key.
var rulePlaceWords = [...]string{1: "AGENTS.md line", 2: "a guard", 3: "a gate trigger"}

// placeOf is the place picked for proposal id: 1 until 2 or 3 is pressed.
func (m Model) placeOf(id string) int { return cmp.Or(m.rulePlace[id], 1) }

// proposalCard is the card of p in w: what it is, the rule, the three
// comments it comes from, the places with the one picked lit, and y n.
func (m Model) proposalCard(p hostProposal, w int, chosen bool) []string {
	st := m.st
	mark := " "
	if chosen {
		mark = st.accent.Render("▌")
	}
	room := max(w-5, 1)
	head := mark + "  " + st.text.Bold(true).Render(ansi.Truncate("a rule is ready · from "+strconv.Itoa(len(p.Comments))+" of your comments", room, "…"))
	lines := []string{fit(head, w), fit("     "+st.text.Render(ansi.Truncate(reviewVisible(p.Rule), room, "…")), w)}
	for _, c := range p.Comments {
		lines = append(lines, fit("     "+st.faint.Render(ansi.Truncate("· "+reviewVisible(strings.Join(strings.Fields(c.Text), " ")), room, "…")), w))
	}
	var places []string
	for i := 1; i < len(rulePlaceWords); i++ {
		ink := st.muted
		if i == m.placeOf(p.ID) {
			ink = st.accent
		}
		places = append(places, ink.Render(strconv.Itoa(i)+" "+rulePlaceWords[i]))
	}
	lines = append(lines, fit("     "+ansi.Truncate(strings.Join(places, "  "), room, "…"), w))
	rk := m.keys.rule
	lines = append(lines, fit("     "+st.muted.Render(ansi.Truncate(rk.Yes.Help().Key+" starts it on rule/"+reviewVisible(p.Slug)+" · "+rk.No.Help().Key+" drops it", room, "…")), w))
	return lines
}

// proposalKeyPress answers a key on the chosen proposal: 1 2 3 pick the place,
// y starts the rule's match there, n drops it. false: k is none of them.
func (m Model) proposalKeyPress(k tea.KeyPressMsg, p hostProposal) (Model, tea.Cmd, bool) {
	rk := m.keys.rule
	switch {
	case bkey.Matches(k, rk.Place):
		places := make(map[string]int, len(m.rulePlace)+1)
		for id, n := range m.rulePlace {
			places[id] = n
		}
		places[p.ID] = int(k.Code - '0')
		m.rulePlace = places
		return m, nil, true
	case bkey.Matches(k, rk.Yes):
		cmd := m.sendTo(p.host, proto.Act{RecID: proto.ProposalYesPrefix + p.ID, Confirm: "y", Text: strconv.Itoa(m.placeOf(p.ID))})
		return m, cmd, true
	case bkey.Matches(k, rk.No):
		cmd := m.sendTo(p.host, proto.Act{RecID: proto.ProposalNoPrefix + p.ID, Confirm: "y"})
		return m, cmd, true
	}
	return m, nil, false
}
