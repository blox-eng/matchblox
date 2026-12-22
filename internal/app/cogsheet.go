package app

import (
	"fmt"
	"slices"
	"strings"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/sample"
)

// cogSheet is Machine open over the list. Nil while it is closed.
// part is the section a chip asked for: "" is the top, as `,` opens it.
type cogSheet struct {
	part string
}

// cogSheetKey is a key while Machine is open over the list.
// esc, ctrl+q and `,`, the key that opened it, close it. The list's row
// stays where it was.
func (m Model) cogSheetKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.cogSheet == nil {
		return m, nil
	}
	if bkey.Matches(k, m.keys.accounts.Open) {
		return m.openAccounts(), nil
	}
	if bkey.Matches(k, m.keys.side.Flip, m.keys.main.Back, m.keys.desk.Cog) {
		m.cogSheet = nil
	}
	return m, nil
}

// sheetMax is the widest a sheet's rows go: past it their columns part.
const sheetMax = 100

// sheetPlace is where Machine and the accounts draw: the agent's place
// beside the list, or the whole pane where the list has no room beside it.
func (m Model) sheetPlace(w int) (x, pw int) {
	if m.sideActive() {
		if box := m.sideBoxAt(w); box.listW > 0 && box.chatW >= chatMin {
			return box.chatX, box.chatW
		}
	}
	return 0, w
}

// putSheet draws lines from the body's top at column x, pw wide, and
// blanks the rest of the place.
func putSheet(sc *drawn, x, pw int, lines []string) {
	for i := max(sc.bodyTop, 0); i < len(sc.lines); i++ {
		l := ""
		if at := i - sc.bodyTop; at < len(lines) {
			l = lines[at]
		}
		left := ansi.Truncate(sc.lines[i], x, "")
		sc.lines[i] = left + strings.Repeat(" ", max(x-ansi.StringWidth(left), 0)) + fit(l, pw)
	}
}

// paintCogSheet draws today's Machine over the list body. The header stays.
// Rows the sheet does not cover stay, dimmed.
func (m Model) paintCogSheet(sc *drawn, w int) {
	top := sc.bodyTop
	if m.cogSheet == nil || top < 0 || top > len(sc.lines) {
		return
	}
	if x, pw := m.sheetPlace(w); x > 0 {
		lines, at := m.cogLines(min(pw, sheetMax))
		room := len(sc.lines) - top - 2
		shown := append([]string(nil), cogWindow(lines, room, at)...)
		for len(shown) < room {
			shown = append(shown, "")
		}
		keys := plainHints(hintFor(m.keys.accounts.Open, "accounts"), hintFor(m.keys.main.Back, "back"))
		putSheet(sc, x, pw, append(shown, "", " "+m.st.muted.Render(keys)))
		return
	}
	lines, at := m.cogLines(w)
	for i := top; i < len(sc.lines); i++ {
		sc.lines[i] = m.st.faint.Render(ansi.Strip(sc.lines[i]))
	}
	room := len(sc.lines) - top
	for i, line := range cogWindow(lines, room, at) {
		if top+i >= len(sc.lines) {
			break
		}
		sc.lines[top+i] = fit(line, w)
	}
}

// cogLines are today's Machine, from dock.go, and the line a chip asked
// to put at the top. A peer's busy loop is drawn with the same procs
// Machine uses for the home host: the Machine panel names that host and
// does not repeat its loops.
func (m Model) cogLines(w int) (lines []string, at int) {
	b := m.machinePanel(w)
	lines = append([]string(nil), b.lines...)
	if m.cogSheet == nil {
		return lines, 0
	}
	part := m.cogSheet.part
	switch {
	case strings.HasPrefix(part, "loop:"):
		at = m.cogShowLoop(&lines, w, strings.TrimPrefix(part, "loop:"), b.heads)
	case part == "usage":
		at = cogFind(lines, "USAGE")
	case part == "stoker":
		at = cogFind(lines, "stoker")
	case strings.HasPrefix(part, "host:"):
		if i, ok := b.heads[strings.TrimPrefix(part, "host:")]; ok {
			at = i
		}
	}
	return lines, at
}

// cogShowLoop scrolls to host's detached busy loop. When Machine's panel
// does not list it, the loop's lines go under that host's head.
func (m Model) cogShowLoop(lines *[]string, w int, host string, heads map[string]int) int {
	os := m.orphansOf(host)
	if len(os) == 0 {
		if i, ok := heads[host]; ok {
			return i
		}
		return 0
	}
	needle := fmt.Sprintf("%d %s", os[0].PID, os[0].Comm)
	if i := cogIndex(*lines, needle); i >= 0 {
		return cogRegionAt(*lines, i)
	}
	extra := m.cogLoopLines(host, w)
	if len(extra) == 0 {
		if i, ok := heads[host]; ok {
			return i
		}
		return 0
	}
	at := len(*lines)
	if i, ok := heads[host]; ok {
		at = i + 1
	}
	*lines = slices.Insert(*lines, at, extra...)
	if i := cogIndex((*lines)[at:], needle); i >= 0 {
		return cogRegionAt(*lines, at+i)
	}
	return at
}

// cogLoopLines are host's detached busy loops, drawn as Machine draws them,
// and nothing past that region.
func (m Model) cogLoopLines(host string, w int) []string {
	p := m.viewOf(host).procs(w)
	var out []string
	for _, l := range p.lines {
		if strings.Contains(strings.ToUpper(ansi.Strip(l)), "TOP PROCESSES") {
			break
		}
		out = append(out, l)
	}
	return out
}

func cogFind(lines []string, sub string) int {
	if i := cogIndex(lines, sub); i >= 0 {
		return i
	}
	return 0
}

func cogIndex(lines []string, sub string) int {
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), sub) {
			return i
		}
	}
	return -1
}

// cogRegionAt is the detached-busy-loops head above the orphan line i.
func cogRegionAt(lines []string, i int) int {
	for j := i; j >= 0; j-- {
		if strings.Contains(strings.ToUpper(ansi.Strip(lines[j])), "DETACHED BUSY LOOPS") {
			return j
		}
	}
	return i
}

func cogWindow(lines []string, room, at int) []string {
	if room <= 0 || len(lines) == 0 {
		return nil
	}
	if len(lines) <= room {
		return lines
	}
	if at < 0 {
		at = 0
	}
	if at > len(lines)-room {
		at = len(lines) - room
	}
	return lines[at : at+room]
}

func writeCog(run func(args ...string) (string, error), console, act string) {
	if act == "" {
		_, _ = run("set-option", "-wu", "-t", console, sample.CogOption)
		return
	}
	_, _ = run("set-option", "-w", "-t", console, sample.CogOption, act)
}

func (m Model) readCog() (string, bool) {
	run := m.tmuxRun()
	if run == nil {
		return "", false
	}
	out, err := run("show-option", "-wqv", "-t", m.opt.Pane, sample.CogOption)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(out), true
}

func (m Model) writeCogAct(act string) tea.Cmd {
	run := m.tmuxRun()
	if run == nil || act == "" {
		return nil
	}
	console := m.opt.Pane
	return func() tea.Msg {
		writeCog(run, console, act)
		return nil
	}
}

func (m Model) clearCogAct() tea.Cmd {
	run := m.tmuxRun()
	if run == nil {
		return nil
	}
	console := m.opt.Pane
	return func() tea.Msg {
		writeCog(run, console, "")
		return nil
	}
}

// applyCogOption opens Machine from a header or bar tap, then clears the
// one-shot act. A keys sheet that is already open stays the only overlay.
func (m *Model) applyCogOption() tea.Cmd {
	if !m.deskFrame || m.frameKind != "" {
		return nil
	}
	got, ok := m.readCog()
	if !ok || got == "" {
		return nil
	}
	return m.takeCog(got)
}

// takeCog opens Machine on act. "open" is the top, the same place `,` uses.
// The act is cleared either way, so a second poll does not open it again.
func (m *Model) takeCog(act string) tea.Cmd {
	clear := m.clearCogAct()
	if act == "" || m.keySheet != nil {
		return clear
	}
	if act == tapKeys {
		m.keySheet = &keySheet{}
		return tea.Batch(m.syncDeskMode(), clear, m.keysToList())
	}
	if act == tapAgain || strings.HasPrefix(act, footPress) {
		m.searching = false
		return tea.Batch(m.takeFoot(act), clear, m.keysToList())
	}
	if act == "open" {
		act = ""
	}
	m.cogSheet = &cogSheet{part: act}
	return tea.Batch(m.syncDeskMode(), clear, m.keysToList())
}

// keysToList selects the list's pane. A tap on the header or the bar
// leaves the keys in that frame, which reads none.
func (m Model) keysToList() tea.Cmd {
	run := m.tmuxRun()
	if run == nil || m.opt.Pane == "" {
		return nil
	}
	console := m.opt.Pane
	return func() tea.Msg {
		_, _ = run("select-pane", "-t", console)
		return nil
	}
}
