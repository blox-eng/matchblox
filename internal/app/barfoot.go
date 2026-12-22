package app

import (
	"encoding/json"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/blox-eng/matchblox/internal/sample"
)

// tapKeys is a tap on the bar's ? keys.
const tapKeys = "keys"

// barPart is a part of the list's foot that the bar shows, and what a tap
// on it opens.
type barPart struct {
	Text  string `json:"text"`
	Short string `json:"short,omitempty"` // what it says where Text does not fit
	Press string `json:"press"`
}

// barShows: the bar is on the screen under this list, so the parts of the
// foot go there and the list keeps + new. Where one pane shows, the list
// covers the bar.
func (m Model) barShows() bool {
	return m.deskFrame && m.frameKind == "" && m.beside != "" && m.winW > 0 && !m.onePaneAt(m.winW, m.winH)
}

// footForBar are the parts for the bar, the first to keep first: a newer
// release, what is in trouble or waits, the tips, the exited agents.
func (m Model) footForBar() []barPart {
	var out, tips, exited []barPart
	if m.newer != "" {
		p := barPart{Text: m.newer}
		if m.startsAgain {
			p.Press, p.Short = tapAgain, m.keys.main.StartAgain.Help().Key+" start again"
		}
		out = append(out, p)
	}
	for _, p := range m.footParts() {
		b := barPart{Text: p.text, Press: p.press}
		switch p.press {
		case footNew:
		case footTips:
			tips = append(tips, b)
		case footExited:
			exited = append(exited, b)
		default:
			out = append(out, b)
		}
	}
	return append(append(out, tips...), exited...)
}

// publishFoot gives the bar the parts it shows, when they changed.
func (m *Model) publishFoot() tea.Cmd {
	run := m.tmuxRun()
	if run == nil || !m.barShows() {
		return nil
	}
	b, err := json.Marshal(m.footForBar())
	if err != nil || string(b) == m.footSaid {
		return nil
	}
	m.footSaid = string(b)
	console := m.opt.Pane
	return func() tea.Msg {
		_, _ = run("set-option", "-w", "-t", console, sample.FootOption, string(b))
		return nil
	}
}

// readFoot is the bar with the parts the list gave it. Parts that do not
// read stay as they were.
func (m frameModel) readFoot() frameModel {
	run := m.tmuxRun()
	if run == nil {
		return m
	}
	out, err := run("show-option", "-wqv", "-t", m.opt.Pane, sample.FootOption)
	if err != nil {
		return m
	}
	var parts []barPart
	if out = strings.TrimSpace(out); out != "" && json.Unmarshal([]byte(out), &parts) != nil {
		return m
	}
	m.barFoot = parts
	return m
}

// barFootRoom is the room the parts have in a bar of w columns, beside
// fixed columns of the rest and one host's chip.
func (m Model) barFootRoom(w, fixed int) int {
	return w - fixed - 16 - lipgloss.Width(m.barHosts(1))
}

// barFootLine draws the parts that fit in room columns, the first ones
// first, and how many it leaves out. The list's ↓ still walks to each.
// first is whether the first part is there.
func (m Model) barFootLine(room int) (line string, first bool) {
	sep := m.st.faint.Render(" · ")
	left := len(m.barFoot)
	more := func(n int) string { return m.st.muted.Render("+" + strconv.Itoa(n) + " more") }
	fits := func(text string, left int) bool {
		n := lipgloss.Width(line) + lipgloss.Width(text)
		if line != "" {
			n += 3
		}
		if left > 0 {
			n += 3 + lipgloss.Width(more(left))
		}
		return n <= room
	}
	for i, p := range m.barFoot {
		ink := m.st.warn
		switch {
		case p.Press == footTips, p.Press == footExited:
			ink = m.st.muted
		case strings.HasPrefix(p.Press, footReopen):
			ink = m.st.wait
		}
		text := p.Text
		if p.Short != "" && !fits(text, left-1) {
			text = p.Short
		}
		if !fits(text, left-1) {
			continue
		}
		if line != "" {
			line += sep
		}
		line += ink.Render(text)
		left--
		first = first || i == 0
	}
	switch {
	case left == 0:
	case line != "":
		line += sep + more(left)
	case lipgloss.Width(more(left)) <= room:
		line = more(left)
	}
	return line, first
}

// takeFoot opens the part a tap on the bar asked for. A box or a confirm
// that waits for its answer keeps the screen.
func (m *Model) takeFoot(act string) tea.Cmd {
	if m.lendsWindow() && !m.deskPlace() || m.pending != nil || m.held != nil || m.menu != nil {
		return nil
	}
	if act == tapAgain {
		next, cmd := m.startAgain()
		*m = next
		return cmd
	}
	next, cmd := m.openFoot(act)
	*m = next.(Model)
	return cmd
}
