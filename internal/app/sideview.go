package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// listView is how much the list says of each session.
type listView int

const (
	viewLine  listView = iota // one line: the state, the agent, the name and its pull request
	viewAll                   // every row open
	viewNames                 // no pull request
)

var viewWords = [...]string{"one line", "everything", "names only"}

// turnView is v in the list: the next view, kept for the next start.
func (m *Model) turnView() {
	m.viewPrefs.List = (m.viewPrefs.List + 1) % listView(len(viewWords))
	m.rowOpen = paneKey{}
	m.keepViewPrefs()
}

// turnChains is C in the list: by state, or by chain.
func (m *Model) turnChains() {
	m.viewPrefs.ByChain = !m.viewPrefs.ByChain
	m.keepViewPrefs()
}

// flipRow opens the row of k, or closes it when it is open. One row is open
// at a time.
func (m *Model) flipRow(k paneKey) {
	if m.rowOpen == k {
		k = paneKey{}
	}
	m.rowOpen = k
}

// opens tells if the row of s shows its lines.
func (m Model) opens(s sample.Session) bool {
	return m.viewPrefs.List == viewAll || m.rowOpen == paneOf(s)
}

// stateTally is how many of ss are in each state, by its mark: "╿1 ✦3 ◦2".
func (m Model) stateTally(ss []sample.Session) string {
	var parts []string
	for _, h := range [...]sideState{sideNeed, sideShip, sideWork, sideBack, sideDone, sideIdle, sideBlind, sideHeld} {
		n := 0
		for _, s := range ss {
			if m.sideStateOf(s) == h {
				n++
			}
		}
		if n > 0 {
			ch, ink := m.stateMark(h)
			parts = append(parts, ink.Render(ch+strconv.Itoa(n)))
		}
	}
	return strings.Join(parts, " ")
}

// chainsWith are the chains of s that have another match, in the order they
// formed.
func (m Model) chainsWith(s sample.Session) []chainKey {
	var out []chainKey
	for _, c := range m.teamsOf(s) {
		if len(c.Members) > 1 {
			out = append(out, chainKey{s.Host, c.ID})
		}
	}
	return out
}

// shipInk is the colour of a pull request's word.
func (m Model) shipInk(sh proto.Ship) lipgloss.Style {
	switch sh.Kind {
	case shipStuck:
		return m.st.neg
	case shipWaits:
		return m.st.accent
	case shipDone:
		return m.st.muted
	}
	return m.st.warn
}

// shipWord is a pull request's state in a word or two. A service of an
// older release sends no word: its kind, its note and its stage say it.
func shipWord(sh proto.Ship) string {
	starts := func(s string) bool { return strings.HasPrefix(sh.Note, s) }
	switch {
	case sh.Word != "":
		return reviewVisible(sh.Word)
	case sh.Kind == shipUnknown:
		return "no reading"
	case sh.Kind == shipStuck && starts("CI failed"):
		return "ci failed"
	case sh.Kind == shipStuck && starts("conflicts"):
		return "conflicts"
	case sh.Kind == shipStuck && starts("behind"):
		return "behind"
	case sh.Kind == shipStuck:
		return "stuck"
	case sh.Kind == shipWaits && starts("waits for review"):
		return "review"
	case sh.Kind == shipWaits:
		return "merge?"
	case sh.Stage >= 0 && sh.Stage < len(stageNames):
		return stageNames[sh.Stage]
	}
	return ""
}

// shipTrack draws the five stages: ● passed, ◉ now (✕ when stuck), ○ to come.
func shipTrack(sh proto.Ship) string {
	at := min(max(sh.Stage, 0), stageLive)
	now := "◉"
	switch sh.Kind {
	case shipStuck:
		now = "✕"
	case shipDone:
		now = "●"
	}
	return strings.Repeat("●━", at) + now + strings.Repeat("┄○", stageLive-at)
}

// actWord is what waits on an act or a review on s, before its pull request.
func (m Model) actWord(s sample.Session) (string, lipgloss.Style) {
	if p, ok := m.pendingOf(s); ok {
		switch {
		case p.kind == actKill:
			return "killing", m.st.faint
		case p.kind == actPark && p.want:
			return "parking", m.st.faint
		case p.kind == actPark:
			return "letting go", m.st.faint
		}
	}
	if r, ok := m.reviewOf(s); ok && !m.asksNow(s) && !m.goWaitsOn(s) {
		switch {
		case r.State == "pushed-unreviewed":
			return "unreviewed", m.st.neg
		case review.NeedsOwner(r.State):
			return "review", m.st.accent
		}
	}
	if m.unheldOf(s) != "" { // its push goes out with no review
		return "not held", m.st.warn
	}
	if s.SigningIn && !m.asksNow(s) { // it goes on only once the person signs in
		if word, _ := m.rowWord(s); word != "" {
			return ansi.Strip(word), m.st.warn
		}
	}
	return "", m.st.muted
}

// sideRight is the right end of a row: an act on its way or a review, else
// the pull request that needs the person most and how many more there are,
// else the time in state. In SHIP it is the pull request that merges next,
// and how many are open. Each step of tight leaves something out: 1 the
// number, which the open row has, 2 the words of an old reading's age, 3 how
// many more there are. most cuts the state's word to fit, 0 for no limit: an
// old reading always keeps its whole age.
func (m Model) sideRight(s sample.Session, tight, most int) string {
	if word, ink := m.actWord(s); word != "" {
		if most > 0 {
			word = ansi.Truncate(word, most, "…")
		}
		return ink.Render(word)
	}
	if m.viewPrefs.List == viewNames {
		return ""
	}
	shs := m.shipsOf(s)
	done := len(shs) > 0 && shs[0].Kind == shipDone // the lead is the one that needs the person most
	if len(shs) == 0 || done && m.sideStateOf(s) == sideNeed {
		if r, ok := m.reviewOf(s); ok && r.State == "ready" && r.Note == "" {
			return m.st.muted.Render("ready for review")
		}
		return m.st.muted.Render(m.sideAge(s))
	}
	sh, _ := proto.LeadingShip(shs, s)
	ship := m.shipAt[desklist.KeyOf(s)].N > 0
	word, age := shipWord(sh), ""
	if ship && s.Ship.Word != "" { // the queue's word tells why one that is behind cannot merge
		word = reviewVisible(s.Ship.Word)
	}
	if at := sh.ReadAt; !at.IsZero() {
		if age = " " + brief(m.now().Sub(at)); tight < 2 {
			age = " ·" + age + " old"
		}
	}
	if most > 0 {
		word = ansi.Truncate(word, max(most-lipgloss.Width(age), 0), "…")
	}
	out := m.shipInk(sh).Render(word + age)
	if tight == 0 || ship && tight < 3 { // a row in SHIP is about its pull request: the count goes first
		out = m.st.muted.Render("#"+strconv.Itoa(sh.Number)) + " " + out
	}
	if ship {
		if s.Ship.Open > 1 && tight == 0 {
			out += m.st.muted.Render(" 1 of " + strconv.Itoa(s.Ship.Open))
		}
		return out
	}
	if n := len(shs) - 1; n > 0 && tight < 3 {
		out += m.st.muted.Render(" +" + strconv.Itoa(n))
	}
	return out
}

// minName is the width a row keeps for the name: under it the pull request's
// number goes, and the open row has it.
const minName = 14

// minCut is what a row keeps of the name whatever stands at the right.
const minCut = 6

// sideRow is a session's row: the selection mark, the number, the link in
// its chain, its state, its agent and its name, then its pull request. An
// open row adds what the session does, every pull request, its chains and
// its inbox. The row of a host that does not answer is its last state,
// dimmed.
func (m Model) sideRow(s sample.Session, w int, chosen bool, link sideLink) []string {
	h := m.sideStateOf(s)
	mark, name, rest := " ", m.st.text, m.st.muted
	if _, isPending := m.pendingOf(s); m.stale(s.Host) || isPending {
		name, rest = m.st.faint, m.st.faint
	}
	if chosen {
		mark, name = m.st.accent.Render("▌"), name.Bold(true)
	} else if h == sideNeed && !m.stale(s.Host) {
		name = name.Bold(true)
	}
	ink := m.st.faint
	if link.lit {
		ink = m.st.accent
	}
	open := m.opens(s)
	lead, cont, tie := "", "", ""
	if link.n > 0 {
		first, rest := linkOf(link.i, link.n, open)
		lead, cont = ink.Render(first)+" ", ink.Render(rest)+" "
	} else if len(m.chainsWith(s)) > 0 {
		tie = " " + ink.Render("≋")
	}
	num := "  "
	if s.Number > 0 {
		num = m.st.faint.Render(strconv.Itoa(s.Number)) + " "
	}
	if at := m.shipAt[desklist.KeyOf(s)]; h == sideShip && at.N > 0 { // its turn, after the number that ⌥ jumps to
		num = strings.TrimLeft(num, " ") + m.st.text.Bold(true).Render(strconv.Itoa(at.N)) + " "
	}
	left := mark + num + lead + m.sideMatch(s, h) + " " + rest.Render(harnessMark(s)) + " "
	if m.chainPlace(s) >= 0 {
		left += m.st.accent.Render("▸") + " "
	}
	if word := m.shellWord(s); word != "" {
		tie += " " + m.st.muted.Render(word)
	}
	if rec := m.recoverMark(s); rec != "" {
		tie += " " + m.st.faint.Render(rec)
	}
	title, right := m.sideTitle(s), m.sideRight(s, 0, 0)
	room := func() int { return w - lipgloss.Width(left+tie+right) - 2 }
	for tight := 1; tight <= 3 && room() < min(lipgloss.Width(title), minName); tight++ {
		if tight == 3 && room() >= min(lipgloss.Width(title), minCut) {
			break // the name can give way before the count does
		}
		right = m.sideRight(s, tight, 0)
	}
	if cut := min(lipgloss.Width(title), minCut) - room(); cut > 0 {
		right = m.sideRight(s, 3, max(lipgloss.Width(right)-cut, 1))
	}
	lines := []string{spread(left+name.Render(ansi.Truncate(title, max(room(), 1), "…"))+tie, right+" ", w)}
	if !open {
		return lines
	}
	pad := "   " + cont + "  "
	width := max(w-lipgloss.Width(pad), 0)
	for _, l := range m.rowDetail(s, width) {
		lines = append(lines, fit(pad+ansi.Truncate(l, width, "…"), w))
	}
	return lines
}

// rowDetail is what an open row says under its first line, w cells wide.
func (m Model) rowDetail(s sample.Session, w int) []string {
	faint, muted := m.st.faint, m.st.muted
	var out []string
	says, why := m.rowSays(s, w)
	if age := m.sideAge(s); age != "" && lipgloss.Width(says+" · "+age) <= w {
		says += " · " + age
	}
	out = append(out, faint.Render(withRecord(questionFits(says, w), s.Record, w)))
	if at := m.shipAt[desklist.KeyOf(s)]; at.N > 0 && m.sideStateOf(s) == sideShip {
		line := fmt.Sprintf("%d in SHIP · %s", at.N, at.Why)
		if s.Ship.Open > 1 {
			line += " · 1 of " + strconv.Itoa(s.Ship.Open)
		}
		out = append(out, muted.Render(line))
	}
	if why != "" {
		out = append(out, faint.Render(why))
	}
	if word := m.unheldOf(s); word != "" {
		out = append(out, m.st.warn.Render("push not held · "+reviewVisible(word)))
	}
	if m.burnt(s) {
		out = append(out, m.st.warn.Render("its context is full"))
	}
	for _, sh := range m.shipsOf(s) {
		head := m.st.text.Render("#"+strconv.Itoa(sh.Number)) + " " + m.shipInk(sh).Render(shipTrack(sh))
		note := reviewVisible(sh.Note)
		if !sh.ReadAt.IsZero() {
			note += " · read " + brief(m.now().Sub(sh.ReadAt)) + " ago"
		}
		if lipgloss.Width(head+" "+note) <= w {
			out = append(out, head+" "+muted.Render(note))
			continue
		}
		out = append(out, head, muted.Render("  "+note))
	}
	for _, k := range m.chainsWith(s) {
		mates, _ := m.members(k)
		mates = slices.DeleteFunc(slices.Clone(mates), func(o sample.Session) bool { return paneOf(o) == paneOf(s) })
		out = append(out, m.st.accent.Render("≋")+" "+muted.Render(reviewVisible(m.chainLabel(k)))+"  "+m.stateTally(mates))
	}
	if v, ok := m.inboxOf(s); ok {
		n := strconv.Itoa(v.Inbox)
		if v.Full {
			out = append(out, m.st.neg.Render("✉ "+n+", full: new messages drop the oldest"))
		} else {
			out = append(out, muted.Render("✉ "+n+" from its chain"))
		}
	}
	return out
}

// rowSays is what an open row says first, and why a push waits.
func (m Model) rowSays(s sample.Session, w int) (says, why string) {
	h := m.sideStateOf(s)
	word, says := m.cardSays(s)
	switch h {
	case sideHeld:
		says = m.heldWhy(s)
	case sideDone, sideShip:
		says = "said " + m.lastWords(s)
	case sideBlind:
		says = "no reading of this session"
	case sideBack:
		n := max(len(s.Shells), 1)
		says = "its turn ended · " + plural(n, "shell") + " still " + map[bool]string{true: "runs", false: "run"}[n == 1]
	case sideNeed:
		says = cmp.Or(says, m.askedOf(s), word)
	default:
		says = cmp.Or(says, word)
	}
	if r, ok := m.reviewOf(s); ok && !m.asksNow(s) && !m.goWaitsOn(s) {
		says, why = m.reviewLines(r)
		if n := len(m.readyOf(s)); r.State == "ready" && n > 1 { // one quiet line, D lists them
			says = strconv.Itoa(n) + " branches ready for review"
		} else if tight := m.reviewTight(r); tight != "" && lipgloss.Width(says) > w {
			says = tight
		}
	}
	return says, why
}

// inboxOf is what waits in the inbox of s from its chain. false: nothing.
func (m Model) inboxOf(s sample.Session) (state.MateView, bool) {
	cv := m.chainsOf(s.Host)
	if cv == nil {
		return state.MateView{}, false
	}
	i := slices.IndexFunc(cv.Mates, func(v state.MateView) bool { return v.Member.Same(memberOf(s)) })
	if i < 0 || cv.Mates[i].Inbox == 0 {
		return state.MateView{}, false
	}
	return cv.Mates[i], true
}

// sideAge is time in state: now under a minute. A session that works has
// none, and one with a shell left has the time since its turn ended.
func (m Model) sideAge(s sample.Session) string {
	d := s.Idle
	switch h := m.sideStateOf(s); h {
	case sideWork, sideBlind:
		return ""
	case sideBack:
		if d >= time.Minute {
			return brief(d)
		}
	case sideNeed:
		it, ok := m.waitOf(s)
		if !ok {
			return m.waitCell(s)
		}
		d = m.now().Sub(it.Since)
	}
	if d < time.Minute {
		return "now"
	}
	return m.waitCell(s)
}

// The list's groups that the phone's list does not have. Their order in the
// list is sideHeads.
const (
	groupBack  = len(desklist.GroupNames) + iota // a turn that ended, with a shell of it still running
	groupChain                                   // one chain, in the list by chain
	groupAlone                                   // the sessions in no chain there
)

// sideHeads are the groups of the list by state, in their order.
var sideHeads = [...]int{desklist.Waits, desklist.Ship, desklist.Working, groupBack, desklist.Quiet, desklist.Held}

func groupName(g int) string {
	switch g {
	case groupBack:
		return "IN BACKGROUND"
	case groupAlone:
		return "NO CHAIN"
	}
	return desklist.GroupNames[g]
}

// foldKey names a group's fold: a chain has its own.
type foldKey struct {
	group int
	chain chainKey
}

func (g sideGroup) fold() foldKey { return foldKey{g.group, g.chain} }

// chainGroups are the groups of the list by chain: each chain with all its
// members in team order, the neediest chain first, then the sessions in no
// chain. A session in two chains is a row in the first, and a line that
// names that one in the other: a second row would stop ↑↓, which walk by
// session.
func (m Model) chainGroups(listed []sample.Session, once func(chainKey, []state.MateView) []state.MateView) []sideGroup {
	in := map[paneKey]bool{}
	for _, s := range listed {
		in[paneOf(s)] = true
	}
	rank := func(ss []sample.Session) int {
		best := len(sideHeads)
		for _, s := range ss {
			best = min(best, slices.Index(sideHeads[:], m.sideStateOf(s).group()))
		}
		return best
	}
	placed := map[paneKey]chainKey{}
	var out []sideGroup
	for _, host := range m.hosts() {
		cv := m.chainsOf(host)
		if cv == nil || !m.inView(host) {
			continue
		}
		for _, c := range cv.Chains {
			k := chainKey{host, c.ID}
			seen, unseen := m.members(k)
			seen = slices.DeleteFunc(slices.Clone(seen), func(s sample.Session) bool { return !in[paneOf(s)] })
			u := sideUnit{chain: k, waiting: once(k, m.waitsOf(k, unseen))}
			if len(seen) < 2 && len(u.waiting) == 0 {
				continue // one session on its own; a member that waits always shows
			}
			for _, s := range seen {
				if first, had := placed[paneOf(s)]; had {
					u.elsewhere = append(u.elsewhere, elsewhere{s, first})
					continue
				}
				placed[paneOf(s)] = k
				u.members = append(u.members, s)
			}
			out = append(out, sideGroup{group: groupChain, chain: k, units: []sideUnit{u}, all: seen})
		}
	}
	slices.SortStableFunc(out, func(a, b sideGroup) int { return cmp.Compare(rank(a.all), rank(b.all)) })
	alone := sideGroup{group: groupAlone}
	for _, s := range listed {
		if _, had := placed[paneOf(s)]; !had {
			alone.units = append(alone.units, sideUnit{members: []sample.Session{s}})
		}
	}
	slices.SortStableFunc(alone.units, func(a, b sideUnit) int {
		x, y := a.members[0], b.members[0]
		g := m.sideStateOf(x).group()
		return cmp.Or(cmp.Compare(rank(a.members), rank(b.members)), m.sideBefore(g, x, y))
	})
	if alone.count = len(alone.units); alone.count > 0 {
		out = append(out, alone)
	}
	return out
}

// elsewhere is a member whose row is in another chain of the list.
type elsewhere struct {
	s  sample.Session
	in chainKey
}

// elsewhereLine is the line of a member whose row is in another chain.
func (m Model) elsewhereLine(e elsewhere, w int, link sideLink) string {
	ink := m.st.faint
	if link.lit {
		ink = m.st.accent
	}
	first, _ := linkOf(link.i, link.n, false)
	left := "   " + ink.Render(first) + " " + m.sideMatch(e.s, m.sideStateOf(e.s)) + " "
	text := m.sideTitle(e.s) + " · in " + reviewVisible(m.chainLabel(e.in))
	return fit(left+m.st.faint.Render(ansi.Truncate(text, max(w-lipgloss.Width(left), 0), "…")), w)
}

// groupHead is a group's head line: its name and count, or a chain with how
// many of its sessions are in each state.
func (m Model) groupHead(g sideGroup, n int, count, lit bool, w int) string {
	fold := m.st.faint.Render("  −")
	if m.sideFold[g.fold()] {
		fold = m.st.faint.Render("  +")
	}
	if g.group != groupChain {
		head := groupName(g.group)
		if count {
			head += " · " + strconv.Itoa(n)
		}
		return fit(" "+m.st.label.Render(head)+fold, w)
	}
	name := m.st.text.Bold(true)
	if lit {
		name = m.st.accent.Bold(true)
	}
	right := m.stateTally(g.all)
	if ws := len(g.units[0].waiting); ws > 0 {
		right = strings.TrimSpace(right + " " + m.st.wait.Render("◌"+strconv.Itoa(ws)))
	}
	right += fold + " "
	return spread(" "+name.Render(ansi.Truncate("≋ "+reviewVisible(m.chainLabel(g.chain)), max(w-lipgloss.Width(right)-2, 1), "…")), right, w)
}
