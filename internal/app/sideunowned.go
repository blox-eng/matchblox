package app

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/review"
)

// unownedReviews are the reviews no session owns, of the hosts in view
// that answer: a folder an agent started in, with work no session pushed.
// They lead NEEDS YOU after the rule cards.
func (m Model) unownedReviews() []review.Summary {
	var out []review.Summary
	add := func(host string, sums []review.Summary) {
		if !m.inView(host) || m.stale(host) {
			return
		}
		for _, r := range sums {
			if r.Session == "" && r.Pane == "" && review.NeedsOwner(r.State) {
				out = append(out, r)
			}
		}
	}
	add(m.opt.Host, m.homeReviews)
	for _, l := range m.peers {
		add(l.host, l.st.Reviews)
	}
	return out
}

// unownedRow is the "no session" row of r in w: its folder, what the
// review says and why.
func (m Model) unownedRow(r review.Summary, w int) []string {
	st := m.st
	room := max(w-5, 1)
	says, why := m.reviewLines(r)
	lines := []string{
		fit("   "+st.text.Bold(true).Render(ansi.Truncate("no session · "+reviewVisible(r.Folder), room, "…")), w),
		fit("     "+st.faint.Render(ansi.Truncate(says, room, "…")), w),
	}
	if why != "" {
		lines = append(lines, fit("     "+st.faint.Render(ansi.Truncate(why, room, "…")), w))
	}
	return lines
}
