package app

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// sideLink is a row's place in a chain: member i of n, lit while the
// chosen session is in the chain. The zero value is a row in no chain.
type sideLink struct {
	i, n int
	lit  bool
}

// linkOf is the link glyph of member i of n, and the one under it when the
// row has a second line.
func linkOf(i, n int, twoLines bool) (first, rest string) {
	if i == n-1 {
		return "└", " "
	}
	if twoLines {
		return "├", "│"
	}
	return "├", " "
}

// sideRow is a session's row: line 1 holds the selection mark, the number,
// the link, the match, the name, the wait or the badge, and the agent's
// mark. A second line shows what a session that needs you asks, or what
// the chosen session does, or why a held one is held, and then what its
// task record misses. The row of a host
// that does not answer is its last state, dimmed.
func (m Model) sideRow(s sample.Session, w int, chosen bool, link sideLink) []string {
	h := m.sideStateOf(s)
	word, says := m.cardSays(s)
	switch {
	case h == sideHeld:
		says = m.heldWhy(s)
	case h == sideDone:
		says = "said " + m.lastWords(s)
	case says == "" && h == sideNeed:
		says = cmp.Or(m.askedOf(s), word)
	case says == "":
		says = word
	}
	var why, tight, full string
	ready := false // a branch ready for review shows on any row
	if r, ok := m.reviewOf(s); ok && !m.asksNow(s) && !m.goWaitsOn(s) {
		says, why = m.reviewLines(r)
		full, tight, ready = says, m.reviewTight(r), r.State == "ready"
		if n := len(m.readyOf(s)); ready && n > 1 { // one quiet line, D lists them
			says, full, tight = strconv.Itoa(n)+" branches ready for review", "", ""
		}
	}
	pending, isPending := m.pendingOf(s)
	switch {
	case !isPending:
	case pending.kind == actKill:
		says = "killing"
	case pending.kind == actPark && pending.want:
		says = "parking"
	case pending.kind == actPark:
		says = "letting go"
	}
	if h != sideNeed && h != sideDone && !chosen && !isPending && !ready {
		says = ""
	}
	if why := m.unheldOf(s); why != "" && (says == "" || chosen && h != sideNeed) {
		says = "push not held · " + reviewVisible(why)
	}
	two := says != "" || s.Record != ""

	mark, name, rest := " ", m.st.text, m.st.muted
	if m.stale(s.Host) || isPending { // its host does not answer, or an act on it waits for the sample: dimmed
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
	lead, cont := "", ""
	if link.n > 0 {
		first, rest := linkOf(link.i, link.n, two)
		lead, cont = ink.Render(first)+" ", ink.Render(rest)+" "
	}

	agent := rest.Render(harnessMark(s))
	if word := m.shellWord(s); word != "" {
		agent = m.st.muted.Render(word) + " " + agent
	}
	right := rest.Render(m.sideRight(s)) + " " + agent
	title := m.sideTitle(s)
	num := "  "
	if s.Number > 0 {
		num = m.st.faint.Render(strconv.Itoa(s.Number)) + " "
	}
	left := mark + num + lead + m.sideMatch(s, h) + " "
	if m.chainPlace(s) >= 0 {
		left += m.st.accent.Render("▸") + " "
	}
	tag := ""
	if k, ok := m.chainTag(s); ok {
		tag = m.st.faint.Render(" ≋ " + m.chainLabel(k))
	}
	recMark := m.recoverMark(s)
	if recMark != "" {
		recMark = " " + m.st.faint.Render(recMark)
	}
	room := w - lipgloss.Width(left+right+tag+recMark) - 1
	line := spread(left+name.Render(ansi.Truncate(title, max(room, 1), "…"))+tag+recMark, right, w)
	if !two {
		return []string{line}
	}
	pad := "   " + cont + "  "
	room = max(w-lipgloss.Width(pad), 0)
	if says == full && tight != "" && lipgloss.Width(says) > room {
		says = tight
	}
	text := withRecord(questionFits(says, room), s.Record, room)
	text = ansi.Truncate(text, room, "…")
	lines := []string{line, fit(pad+m.st.faint.Render(text), w)}
	if why != "" {
		lines = append(lines, fit(pad+m.st.faint.Render(ansi.Truncate(why, room, "…")), w))
	}
	return lines
}

// reviewLines are the review card's two lines: what the review says, and
// why the push waits ("" when the gate gave no reason).
func (m Model) reviewLines(r review.Summary) (says, why string) {
	switch r.State {
	case "pushed-unreviewed":
		says = "pushed without review · " + m.keys.desk.Diff.Help().Key + " review it now · head " + reviewVisible(shortHead(r.Head))
	case "cannot-read":
		return "the review cannot read · " + reviewVisible(r.Note), ""
	case "ready":
		if r.Note != "" { // a work branch the scan cannot read: quiet, as it blocks nothing
			return "the review cannot read · " + reviewVisible(r.Note), "" // not ready (#658)
		}
		return "ready for review · " + plural(r.Commits, "commit") + " · " + plural(r.Files, "file") +
			" +" + strconv.Itoa(r.Added) + " −" + strconv.Itoa(r.Removed), ""
	default:
		if r.Commits == 0 && r.Files == 0 && r.Note != "" { // a rewrite that says what it drops
			says = "review waits · " + reviewVisible(r.Note)
			break
		}
		says = "review waits · " + plural(r.Commits, "commit") + " · " + plural(r.Files, "file") +
			" +" + strconv.Itoa(r.Added) + " −" + strconv.Itoa(r.Removed)
	}
	if len(r.Why) > 0 {
		reasons := make([]string, len(r.Why))
		for i, w := range r.Why {
			reasons[i] = strings.TrimSpace(reviewVisible(strings.ToLower(w.Label) + " " + w.Path))
		}
		why = "why  " + strings.Join(reasons, " · ")
	}
	if r.State == "pushed-unreviewed" && r.Note != "" { // to fetch, or GitHub being asked: before the reasons
		why = strings.TrimSuffix(reviewVisible(r.Note)+" · "+why, " · ")
	}
	return says, why
}

// reviewTight is the review card's line for a narrow list, "" when the
// full line is the only one: a push without review keeps its key and
// drops the head.
func (m Model) reviewTight(r review.Summary) string {
	if r.State != "pushed-unreviewed" {
		return ""
	}
	return "pushed without review · " + m.keys.desk.Diff.Help().Key + " review"
}

// shortHead is a commit as the review names it: its first seven digits.
func shortHead(sha string) string {
	return sha[:min(len(sha), 7)]
}

// questionWords lead a question's line; minQuestion is the room a question
// needs after them, or the line drops them to show the question.
const (
	questionWords = "waits: question · "
	minQuestion   = 24
)

// questionFits drops the question's wait words from says when the line
// would cut the question and leaves it fewer than minQuestion columns:
// what it asks tells more than that it asks. An approval and a plan keep
// theirs.
func questionFits(says string, room int) string {
	i := strings.Index(says, questionWords)
	if i < 0 || lipgloss.Width(says) <= room || room-lipgloss.Width(says[:i+len(questionWords)]) >= minQuestion {
		return says
	}
	return says[:i] + says[i+len(questionWords):]
}

// withRecord joins the record flag after says, unless the two do not fit
// in room: then the flag is cut first.
func withRecord(says, record string, room int) string {
	switch {
	case record == "":
		return says
	case says == "":
		return record
	case lipgloss.Width(says+" · "+record) <= room:
		return says + " · " + record
	}
	return says
}

// sideRight is the wait of a session, or its pull request's badge when it
// waits for nothing: the number and the stage word, then time in state.
func (m Model) sideRight(s sample.Session) string {
	badge := ""
	if _, waits := m.waitOf(s); !waits {
		if ships := m.shipsOf(s); len(ships) > 0 {
			badge = "#" + strconv.Itoa(ships[0].Number) + " " + stageNames[ships[0].Stage]
		}
	}
	age := m.sideAge(s)
	switch {
	case badge != "" && age != "":
		return badge + " " + age
	case badge != "":
		return badge
	}
	return age
}

// sideAge is time in state at the right: now under a minute, else today's
// age cell.
func (m Model) sideAge(s sample.Session) string {
	if m.sideStateOf(s) == sideWork {
		return ""
	}
	d := s.Idle
	if h := m.sideStateOf(s); h == sideNeed {
		if it, ok := m.waitOf(s); ok {
			d = m.now().Sub(it.Since)
		} else {
			return m.waitCell(s)
		}
	}
	if d < time.Minute {
		return "now"
	}
	return m.waitCell(s)
}

// chainHead is the head row of a chain: "≋ login   step 2 of 3 · 3". With
// members that wait for recover it reads "step 2 of 3 · 2 + 1 wait", and
// "3 wait" when all wait.
func (m Model) chainHead(u sideUnit, w int, lit bool) string {
	n, of := u.step()
	matches := len(u.members)
	if u.of > 0 {
		matches = u.matches
	}
	count := "step " + strconv.Itoa(n) + " of " + strconv.Itoa(of) + " · " + strconv.Itoa(matches)
	waits := m.st.wait.Render(strconv.Itoa(len(u.waiting)) + " wait")
	right := m.st.muted.Render(count)
	switch {
	case len(u.members) == 0:
		right = waits
	case len(u.waiting) > 0:
		right = m.st.muted.Render(count+" + ") + waits
	}
	name := m.st.text.Bold(true)
	if lit {
		name = m.st.accent.Bold(true)
	}
	left := " " + name.Render(ansi.Truncate("≋ "+m.chainLabel(u.chain), max(w-lipgloss.Width(right)-2, 1), "…"))
	return spread(left, right+" ", w)
}

// heldLine is the muted line a held member leaves in its chain: "Held
// until 14:00 · below", or "Held · below" for a hold with no end. Its row
// is in HELD.
func (m Model) heldLine(s sample.Session, w int, link sideLink) string {
	ink := m.st.faint
	if link.lit {
		ink = m.st.accent
	}
	first, _ := linkOf(link.i, link.n, false)
	says := "Held · below"
	if h, ok := desklist.HoldOf(m.stateOf(s.Host).Holds, s); ok && !h.Until.IsZero() {
		at, _ := m.stoppedAt(h.Until)
		says = "Held until " + at + " · below"
	}
	left := "   " + ink.Render(first) + " "
	return fit(left+m.st.faint.Render(ansi.Truncate(says, max(w-lipgloss.Width(left), 0), "…")), w)
}

// chainTag is the chain of a row drawn outside its chain's block: a held
// member, or the one member left.
func (m Model) chainTag(s sample.Session) (chainKey, bool) {
	key := desklist.KeyOf(s)
	for _, r := range m.drawn {
		if r.Key == key && r.Tag != "" {
			return chainKey{s.Host, r.Tag}, true
		}
	}
	return chainKey{}, false
}

// waitRow is the row of a chain member that waits for recover: the link,
// ◌ and its name, and "waits for recover", in the wait color. The chosen
// row has a second line: why it waits and since when, and the keys. On a desk
// the console draws no chat, so this line carries the facts.
func (m Model) waitRow(v state.MateView, w int, link sideLink, chosen bool) []string {
	ink := m.st.faint
	if link.lit {
		ink = m.st.accent
	}
	mark := " "
	if chosen {
		mark = m.st.accent.Render("▌")
	}
	first, rest := linkOf(link.i, link.n, chosen)
	right := m.st.wait.Render("waits for recover") + " "
	left := mark + "  " + ink.Render(first) + " "
	room := w - lipgloss.Width(left+right) - 1
	line := spread(left+m.st.wait.Render(ansi.Truncate("◌ "+v.Wait.Name, max(room, 1), "…")), right, w)
	if !chosen {
		return []string{line}
	}
	at, _ := m.stoppedAt(v.Wait.Since)
	says := waitCause(v.Wait.Why) + " " + at + " · " + m.keys.side.Enter.Help().Key + " reopen · " + m.keys.board.Menu.Help().Key + " menu"
	pad := "   " + ink.Render(rest) + "  "
	return []string{line, fit(pad+m.st.faint.Render(ansi.Truncate(says, max(w-lipgloss.Width(pad), 0), "…")), w)}
}

// waitCause says why a member waits for recover, short for a row.
func waitCause(why string) string {
	switch why {
	case state.WaitKilled:
		return "killed for memory"
	case state.WaitStopped:
		return "its agent stopped"
	}
	return "its server stopped"
}

// stoppedAt is t in local time: the clock when t is today, else the day
// ("30 Sep"). today tells which.
func (m Model) stoppedAt(t time.Time) (at string, today bool) {
	t = t.Local()
	if t.Format(time.DateOnly) == m.now().Local().Format(time.DateOnly) {
		return t.Format("15:04"), true
	}
	return t.Format("2 Jan"), false
}

// askedOf is what a session asks, whether or not a hold covers it.
func (m Model) askedOf(s sample.Session) string {
	if s.Ask != nil && len(s.Ask.Questions) > 0 {
		return s.Ask.Questions[0].Question
	}
	if s.WaitingFor != "" {
		return s.WaitingFor
	}
	q, _ := m.headAsks(s)
	return q
}
