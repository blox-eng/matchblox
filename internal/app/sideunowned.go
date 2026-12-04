package app

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/review"
)

// unownedReviews are the reviews no session owns, of the hosts in view
// that answer: a checkout no live session pushed from or started in.
// They lead NEEDS YOU after the rule cards, and count nowhere: nothing
// can act on one until a session starts in its folder.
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
// review says and why, and how to clear it. It names no key: nothing acts
// on it until a session starts there.
func (m Model) unownedRow(r review.Summary, w int) []string {
	st := m.st
	room := max(w-5, 1)
	says, why := m.reviewLines(r)
	if r.State == "pushed-unreviewed" {
		says = "pushed without review · head " + reviewVisible(shortHead(r.Head))
	}
	lines := []string{
		fit("   "+st.text.Bold(true).Render(ansi.Truncate("no session · "+reviewVisible(r.Folder), room, "…")), w),
		fit("     "+st.faint.Render(ansi.Truncate(says, room, "…")), w),
	}
	if why != "" {
		lines = append(lines, fit("     "+st.faint.Render(ansi.Truncate(why, room, "…")), w))
	}
	clear := "start a session in " + reviewVisible(r.Folder) + " to review it"
	return append(lines, fit("     "+st.faint.Render(ansi.Truncate(clear, room, "…")), w))
}
