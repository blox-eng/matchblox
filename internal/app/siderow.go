package app

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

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
	first, rest := " ", " "
	if link.n > 0 {
		first, rest = linkOf(link.i, link.n, chosen)
	}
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
