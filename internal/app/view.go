package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// series keeps the last n machine samples for the dock's sparkline and the
// Machine tab's chart.
type series struct {
	n                            int
	cpu, mem, net, io, lat, load []float64
}

func newSeries(n int) *series { return &series{n: n} }

func (s *series) push(m sample.Machine) {
	add := func(xs *[]float64, v float64) {
		*xs = append(*xs, v)
		if len(*xs) > s.n {
			*xs = (*xs)[len(*xs)-s.n:]
		}
	}
	add(&s.cpu, m.CPU)
	if m.MemTotal > 0 {
		add(&s.mem, float64(m.MemTotal-m.MemAvail))
	}
	add(&s.net, m.NetRx+m.NetTx)
	add(&s.io, m.DiskRead+m.DiskWrite)
	add(&s.lat, float64(m.Latency))
	add(&s.load, m.Load[0])
}

var blocks = []rune("▁▂▃▄▅▆▇█")

// spark draws the last w values scaled to their own max (or ceil if larger).
func spark(xs []float64, w int, ceil float64) string {
	if len(xs) > w {
		xs = xs[len(xs)-w:]
	}
	top := ceil
	for _, x := range xs {
		top = max(top, x)
	}
	var b strings.Builder
	for _, x := range xs {
		i := 0
		if top > 0 {
			i = min(int(x/top*float64(len(blocks)-1)+0.5), len(blocks)-1)
		}
		b.WriteRune(blocks[i])
	}
	return b.String()
}

func (m Model) render() string {
	if m.quitting {
		return ""
	}
	w := max(m.width, minWidth)
	if m.splashing() && !m.asking() {
		return m.splashView(w)
	}
	if m.pair.owns() && !m.asking() {
		return m.pairView(w)
	}
	if m.night() {
		m.st = nightStyles()
		f := m.frame(w)
		if n := strings.Count(f, "\n") + 1; n < m.height {
			f += strings.Repeat("\n", m.height-n) // the night covers every row
		}
		return paint(f, m.st.ground, w)
	}
	if m.deskEdgeOn() {
		return m.withDeskEdge(m.frame(w-1), w-1)
	}
	return m.frame(w)
}

// deskEdge is the list's right edge on the four-pane desk, lit on the half
// that says where the keys are.
const deskEdge = "▕"

// deskEdgeOn: this is the list pane of an open four-pane desk. There tmux
// paints a whole pane's outline, so the list draws its own lit edge.
func (m Model) deskEdgeOn() bool {
	return m.deskFrame && m.frameKind == "" && m.opt.Beside && m.beside != ""
}

// withDeskEdge pads each line of f to w and adds the edge: lit on the top
// half while the list has the keys, on the bottom half while the agent has
// them, as tmux's border did between two panes.
func (m Model) withDeskEdge(f string, w int) string {
	lines := strings.Split(f, "\n")
	for i, l := range lines {
		l = ansi.Truncate(l, w, "")
		edge := " "
		if top := i < m.height/2; top != m.agentKeys {
			edge = m.st.accent.Render(deskEdge)
		}
		lines[i] = l + strings.Repeat(" ", max(w-ansi.StringWidth(l), 0)) + edge
	}
	return strings.Join(lines, "\n")
}

func (m Model) frame(w int) string {
	sc := m.draw(w)
	if m.shown != nil {
		*m.shown = shownFrame{ok: true, w: w, sc: sc}
	}
	return strings.Join(sc.lines, "\n")
}

// shownFrame is the last frame View drew, and its width.
type shownFrame struct {
	ok bool
	w  int
	sc drawn
}

// onScreen is the frame the person sees. View draws one after every
// message, so a wheel tick needs no second draw. kept is false with no
// frame yet, or one of another width.
func (m Model) onScreen(w int) (sc drawn, kept bool) {
	if m.shown != nil && m.shown.ok && m.shown.w == w {
		return m.shown.sc, true
	}
	return drawn{}, false
}

// span is a tap target on a line: columns x0 to x1, and the key it presses.
type span struct {
	x0, x1 int
	press  string
}

func spanAt(spans []span, x int) (span, bool) {
	for _, s := range spans {
		if x >= s.x0 && x < s.x1 {
			return s, true
		}
	}
	return span{}, false
}

// drawn is a frame and where its parts are, so a tap finds what it
// hit: the header, the tabs, the body rows and the key line.
type drawn struct {
	lines   []string
	waits   span // the header's "● N need you"
	hostAt  span // the board's host filter in the header: a tap turns it
	tabs    []span
	bodyTop int   // the line of the first body row
	rows    []int // the row each body line shows; -1 none, headerRow
	noteAt  int   // the board's notice row; -1 when it has none
	noteTap span  // a tap on the notice row
	keysAt  int   // the key line; -1 when there is none
	keys    []span
	// A box over the screen (the sheet, a form): its first line and
	// column, its width, the key a tap on each of its lines presses, and
	// the keys of its footer.
	boxAt, boxX, boxW int
	boxRows           []string
	boxKeys           []span
	// The launch sheet's go chips: their line, and the key a tap on each
	// one presses.
	sheetGoesAt int
	sheetGoes   []span
	// The New session form's agent chips: their line, and the agent a tap
	// on each picks.
	formAgentsAt int
	formAgents   []span
	stokerAt     span   // the header's stoker word
	warnAt       span   // the header's ⚠ mark: a tap says the standing errors again
	spaces       []span // the header's repo chips; a tap filters the list
	// sayY0, sayY1, sayX0: the toast stack's lines and its first column; a
	// tap there ends the toasts and reaches nothing under them.
	sayY0, sayY1, sayX0 int
	// names are the sessions that need you, which the header names while
	// the list is hidden, and namePanes the session of each.
	names     []span
	namePanes []paneKey
	// placeFull: the chat is the whole screen, and a tap on its title row
	// goes back to Sessions. viewRows: the lines of the agent's screen the
	// chat shows.
	placeFull bool
	// viewAt, viewW: the first row of the agent's screen in the chat, and
	// the screen's width; viewW 0: no chat.
	viewAt, viewW int
	viewRows      int
}

// draw is the screen, with an ssh prompt over everything.
func (m Model) draw(w int) drawn { return m.drawWith(w, &sideMemo{}) }

// drawWith is draw with memo as the frame's one build of the list's groups.
func (m Model) drawWith(w int, memo *sideMemo) drawn {
	m.side = memo
	sc := m.drawScreen(w)
	if m.asking() {
		m.overlayAsk(&sc, w)
	}
	m.overlayDrag(&sc)
	return sc
}

// drawScreen lays out the screen, top to bottom: the header, the tabs, a
// hairline, the body, then a hairline and the key line (design/0006
// §4.1).
func (m Model) drawScreen(w int) drawn {
	head, waits, stokerAt, named := m.headerOf(w)
	tabs, tabSpans := m.tabsLine(w)
	sc := drawn{lines: []string{head, tabs, m.st.rule.Render(strings.Repeat("─", w))}, waits: waits, stokerAt: stokerAt, tabs: tabSpans,
		bodyTop: 3, noteAt: -1, keysAt: -1, hostAt: m.boardHostHit(head), warnAt: warnHit(head), spaces: m.spaceSpans(head, w)}
	switch {
	case m.hostCount() > 1 && m.shows():
		// A blocked host of two or more is a row, never the screen.
	case m.mismatch:
		sc.lines = append(sc.lines, "", m.mismatchText(w))
		return sc
	case m.blocked != nil:
		sc.lines = append(sc.lines, "", m.blockedText(w))
		return sc
	case !m.have && !m.boardShown():
		why := m.waitingWhy()
		if len(sc.lines)+markH/2+3 <= m.height {
			sc.lines = append(append(sc.lines, ""), m.markLines(w)...)
		}
		sc.lines = append(sc.lines, "", strings.Repeat(" ", max((w-lipgloss.Width(why))/2, 0))+m.st.faint.Render(why))
		if m.opt.Layered {
			keys := plainHints(hintFor(m.keys.main.Back, "hosts"), hintFor(m.keys.main.Quit, ""))
			sc.lines = append(sc.lines, "", strings.Repeat(" ", max((w-len(keys))/2, 0))+m.st.muted.Render(keys))
		}
		return sc
	}
	if m.viewFull() { // the stand-in takes the screen
		sc := m.viewScreen(w)
		m.overlaySaying(&sc, w, [2]int{sc.boxAt, sc.boxAt + len(sc.boxRows)})
		return sc
	}
	room := m.bodyRows()
	var b body
	switch {
	case m.sideActive():
		b = m.sideBody(w, room)
		sc.names, sc.namePanes = named.spans, named.panes
	default:
		b = m.body(w)
	}
	vis := windowed(b, room, m.rowIndex())
	if at, ok := b.heads[m.machineJump]; ok && m.machineJumped && m.tab == tabMachine {
		end := min(at+room, len(b.lines))
		vis = body{lines: b.lines[at:end], rows: b.rows[at:end]}
	}
	for i := range room {
		line, row := "", -1
		if i < len(vis.lines) {
			line, row = vis.lines[i], vis.rows[i]
		}
		sc.lines, sc.rows = append(sc.lines, line), append(sc.rows, row)
	}
	if !m.beltOnly() && (!m.deskFrame || m.frameKind != "") { // the desk's keys are the bar's
		hair, keys, keySpans := m.keyRows(w)
		sc.keysAt, sc.keys = len(sc.lines)+1, keySpans
		sc.lines = append(sc.lines, hair, keys)
	}
	switch {
	case m.consenting():
		m.overlayConsent(&sc, w)
	case m.sheet != nil:
		m.overlaySheet(&sc, w)
	case m.form != nil:
		m.overlayForm(&sc, w)
	case m.spaceMenu != nil && m.boardShown():
		m.overlaySpaceMenu(&sc, w)
	case m.menu != nil && m.boardShown():
		m.overlayMenu(&sc, w)
	}
	box := [2]int{sc.boxAt, sc.boxAt + len(sc.boxRows)}
	if m.sideActive() { // over a box too: what a box's act says shows
		m.sideNotices(&sc, w)
	}
	m.overlaySaying(&sc, w, box)
	if m.keySheet != nil { // the keys sheet covers the list; the agent pane is untouched
		m.paintKeySheet(&sc, w)
	}
	if m.cogSheet != nil { // Machine covers the list; the agent pane is untouched
		m.paintCogSheet(&sc, w)
	}
	if m.accountSheet != nil {
		m.paintAccounts(&sc, w)
	}
	return sc
}

// bodyRows is how many rows the body has under the header and over the key
// line; on Pocket's belt, to the bottom.
func (m Model) bodyRows() int {
	if m.beltOnly() || m.deskFrame && m.frameKind == "" { // no key line under the desk list
		return max(m.height-3, 1)
	}
	return max(m.height-5, 1)
}

// windowed is the part of a body that fits in room lines: it scrolls so
// every line of the selected row is on the screen, with a line to spare.
func windowed(b body, room, sel int) body {
	if len(b.lines) <= room {
		return b
	}
	start := windowStart(b, room, sel)
	return body{lines: b.lines[start : start+room], rows: b.rows[start : start+room]}
}

// windowStart is the first line of b that windowed shows.
func windowStart(b body, room, sel int) int {
	if len(b.lines) <= room {
		return 0
	}
	first, last := -1, -1
	for i, r := range b.rows {
		if r == sel && r >= 0 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	start := 0
	if last >= room {
		start = min(last-room+2, len(b.lines)-room)
	}
	if first >= 0 && first < start {
		start = max(first-1, 0)
	}
	return start
}

// header is one line: the mark, the name and the host on the left; who
// waits and the stoker on the right, or a toast after an action. The
// spans are what a tap on who waits, and on the stoker's word, presses.
func (m Model) header(w int) (string, span, span) {
	line, waits, stoker, _ := m.headerOf(w)
	return line, waits, stoker
}

// headNamed are the names of the waits the header draws while the list is
// hidden: where each is, and its session.
type headNamed struct {
	spans []span
	panes []paneKey
}

// headerOf is header, with where it drew the names of the waits.
func (m Model) headerOf(w int) (string, span, span, headNamed) {
	st := m.st
	left := " " + st.accent.Render("▰") + " " + st.text.Render("matchblox")
	host := m.opt.Host
	if host == "" {
		host = m.host.Host
	}
	if shown := m.shownHosts(); m.hostHidden(m.opt.Host) && len(shown) == 1 {
		host = m.nameOf(shown[0]) // this machine hidden: the one host shown is the console's, as when it was home
	} else if n := m.hostCount(); n > 1 && m.boardShown() {
		host = m.hostWord()
	} else if n > 1 {
		host = fmt.Sprintf("%d hosts", n)
	}
	lost := ""
	switch names := m.staleHosts(); {
	case m.sideActive() && m.hostCount() > 1:
		// The host word says it of the one host s shows.
		var words []string
		for _, h := range m.hosts() {
			if m.boardHost == "" && m.inView(h) && m.stale(h) {
				words = append(words, m.unreachedWord(h))
			}
		}
		if len(words) > 0 {
			lost = st.faint.Render(" · ") + st.warn.Render(strings.Join(words, " · "))
		}
	case len(names) > 0:
		lost = st.faint.Render(" · ") + st.warn.Render(strings.Join(names, ", ")+" stale")
	case m.stale(m.opt.Host):
		// One host: what shows is the last state it sent.
		lost = st.faint.Render(" · ") + st.warn.Render("stale")
	}
	if n := m.hiddenByThePerson(); n > 0 {
		// All hosts leaves a hidden host out, so no count of its waits (R6).
		lost += st.faint.Render(" · ") + st.muted.Render(fmt.Sprintf("%d hidden", n))
	}
	if !m.shows() {
		if host != "" {
			left += st.faint.Render(" · ") + st.muted.Render(host)
		}
		return fit(left, w), span{}, span{}, headNamed{}
	}
	n, count := m.needCount(), "● %d need you"
	stoker := m.stokerBadge(m.layoutAt(w) == Narrow)
	if n := len(m.standing()); n > 0 && m.have { // the errors that last: a tap says them again
		warn := st.warn.Render(fmt.Sprintf("⚠ %d", n))
		if stoker != "" {
			warn += " "
		}
		stoker = warn + stoker
	}
	// Short of room the host goes first (a phone), then the words of who
	// waits; the count stays.
	waits := []string{""}
	switch {
	case n > 0:
		waits = []string{fmt.Sprintf(count, n), fmt.Sprintf("● %d", n)}
	case m.have:
		waits = []string{"✓ nothing needs you", "✓"}
	}
	lefts := []string{left}
	if host != "" {
		lefts = []string{left + st.faint.Render(" · ") + st.muted.Render(host), left}
	}
	var right string
	// With the list hidden, the names of the sessions that need you come
	// first. Short of room the words go first, then the last names, which
	// a count stands for.
	var named []string
	names, waiting := m.headNames(), m.sideWaits()
	for k := len(names); k > 0; k-- {
		more := ""
		if k < len(names) {
			more = st.muted.Render(" · +" + strconv.Itoa(len(names)-k))
		}
		named = append(named, st.text.Render(strings.Join(names[:k], " · "))+more+"  ")
	}
	named = append(named, "")
	for j, pre := range named {
		for _, word := range waits {
			right = stoker + " "
			ink := st.accent
			if n == 0 {
				ink = st.muted
			}
			switch {
			case word != "" && stoker != "":
				right = ink.Render(word) + "  " + right
			case word != "":
				right = ink.Render(word) + " "
			}
			right = pre + right
			hit := span{}
			if word != "" && n > 0 {
				x := w - lipgloss.Width(right) + lipgloss.Width(pre)
				hit = span{x, x + lipgloss.Width(word), "waits"}
			}
			for _, l := range lefts {
				if lipgloss.Width(l+lost)+lipgloss.Width(right)+1 <= w {
					var at headNamed
					x := w - lipgloss.Width(right)
					for i := range len(names) - j { // named[j] names the first len(names)-j
						nw := lipgloss.Width(names[i])
						at.spans, at.panes = append(at.spans, span{x, x + nw, "name"}), append(at.panes, paneOf(waiting[i]))
						x += nw + 3
					}
					return spread(l+lost, right, w), hit, m.stokerHit(stoker, w), at
				}
			}
		}
	}
	return spread(left+lost, right, w), span{}, m.stokerHit(stoker, w), headNamed{}
}

// stokerHit is where the header's stoker word is, the line's last word:
// a tap opens the stoker agent.
func (m Model) stokerHit(word string, w int) span {
	if !m.hasAgent() || word == "" {
		return span{}
	}
	return span{w - 1 - lipgloss.Width(word), w - 1, "stoker"}
}

// stokerBadge is the stoker's word: off in faint, on and the night in the
// stoker's token, resting in muted, then the chain stokers at work. A
// phone drops the night's end.
func (m Model) stokerBadge(short bool) string {
	word, n := m.hostBadge(short), 0
	for _, h := range m.namedHosts() {
		n += m.chainsAtWork(h)
	}
	if word == "" || n == 0 {
		return word
	}
	// The stokers that run, as one count: ≋ 2. A host stoker that asks, or
	// wears the night, keeps its word before the count.
	if m.stoker != nil && m.stoker.On && !m.resting() && m.hostCount() == 1 {
		if m.stokerAsks() || !m.stoker.Until.IsZero() {
			return word + m.st.stoker.Render(" ≋ "+strconv.Itoa(n))
		}
		n++
	}
	return m.st.stoker.Render("≋ " + strconv.Itoa(n))
}

// hostBadge is the host stoker's word of stokerBadge.
func (m Model) hostBadge(short bool) string {
	st := m.st
	if m.opt.Demo != "" {
		return ""
	}
	if m.hostCount() > 1 {
		return m.stokersBadge(short)
	}
	switch {
	case m.stoker == nil:
		return ""
	case m.stokerAsks() && short:
		return st.accent.Render("stoker asks")
	case m.stokerAsks():
		return st.accent.Render("stoker needs you")
	case !m.stoker.On:
		return st.faint.Render("stoker off")
	case m.resting():
		return st.muted.Render("stoker rests")
	case !m.stoker.Until.IsZero() && short:
		return st.stoker.Render("☾ night")
	case !m.stoker.Until.IsZero():
		return st.stoker.Render("☾ " + stokerWordOf(m.stoker.Mode))
	}
	return st.stoker.Render("stoker")
}

// tabPress is what a tap on tab i's name presses: no key, since a digit
// answers a card's question on the board (ruling 37).
func tabPress(i int) string { return "tab:" + strconv.Itoa(i) }

// tabOfPress is the tab a tab span's press opens.
func tabOfPress(press string) (int, bool) {
	n, ok := strings.CutPrefix(press, "tab:")
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(n)
	return i, err == nil && i >= 0 && i < len(tabNames)
}

// tabsLine names both tabs: the open one uppercase in the accent with its
// rule, the other lowercase in faint, a count after a name when it means
// something. Short of room the gap between them narrows; a tab's span
// presses tabPress.
func (m Model) tabsLine(w int) (string, []span) {
	alert := m.alert()
	aw := lipgloss.Width(alert)
	var line string
	var spans []span
	for _, gap := range []string{"    ", "   ", "  "} {
		line, spans = " ", nil
		for i := range tabNames {
			if m.deskFrame && m.frameKind == "" && i == tabMachine {
				continue
			}
			if i > 0 && line != " " {
				line += gap
			}
			label := m.tabLabel(i)
			x := lipgloss.Width(line)
			spans = append(spans, span{x, x + lipgloss.Width(label), tabPress(i)})
			line += label
		}
		if lipgloss.Width(line)+aw+2 <= w {
			break
		}
	}
	if alert != "" {
		line += strings.Repeat(" ", max(w-lipgloss.Width(line)-aw-1, 2)) + alert
	}
	return fit(line, w), spans
}

// tabLabel is a tab's name and count.
func (m Model) tabLabel(i int) string {
	st := m.st
	name, count := tabNames[i], ""
	switch i {
	case tabSessions:
		count = strconv.Itoa(len(m.all.sessions))
	case tabMachine:
		if len(m.all.orphans) > 0 || len(m.nearlySpent()) > 0 {
			count = "!" // a detached busy loop burns, or a plan is nearly spent
		}
	}
	switch {
	case i == m.openTab() && count == "":
		return st.tabActive.Render(strings.ToUpper(name))
	case i == m.openTab():
		return st.tabActive.Render(strings.ToUpper(name)) + st.accent.Render(" "+count)
	case count == "!":
		return st.faint.Render(name) + st.neg.Render(" !")
	case count != "":
		return st.faint.Render(name + " " + count)
	}
	return st.faint.Render(name)
}

func (m Model) alert() string {
	n := len(m.snap.Alerts)
	if n == 0 {
		return ""
	}
	if m.layoutAt(m.width) == Narrow {
		return m.st.warn.Render(fmt.Sprintf("▲ %d", n))
	}
	alert := m.st.warn.Render(fmt.Sprintf("▲ %d alert", n))
	if n > 1 {
		plural := "s" // the plural, not the sort key
		alert += m.st.warn.Render(plural)
	}
	return alert
}

// keyLine is the bottom line: the keys of the open tab, each a tap target,
// or what the person acts on now: an answer, a search, the take-over
// question, a pending step and its confirm, or the tap again. What the
// console says is a toast (#450), never here.
func (m Model) keyLine(w int) (string, []span) {
	st := m.st
	if m.searching {
		return fit(" "+st.label.Render(m.keys.main.Search.Help().Key+" ")+st.text.Render(m.filter)+st.accent.Render("▏")+"  "+st.faint.Render(plainHints(hintFor(m.keys.search.Keep, ""), hintFor(m.keys.search.Clear, ""))), w), nil
	}
	if m.consenting() {
		return "", nil // the box says it all
	}
	if m.held != nil {
		switch {
		case m.flash != "":
			return fit(" "+st.text.Render("Take over? ")+st.warn.Render(m.flash), w), nil
		case m.layoutAt(w) == Narrow:
			return fit(" "+st.text.Render("Stoker on. Take over? ")+keyWord(m.keys.takeOver.Rest, st.accent, st.muted, " rest · ")+
				keyWord(m.keys.takeOver.Keep, st.accent, st.muted, " keep"), w), nil
		}
		return fit(" "+st.text.Render("The stoker is on. Take over?  ")+keyWord(m.keys.takeOver.Rest, st.accent, st.muted, " rests it while you work · ")+
			keyWord(m.keys.takeOver.Keep, st.accent, st.muted, " keeps it on"), w), nil
	}
	if m.pending != nil {
		ck := m.keys.confirm
		confirm := plainHints(hintFor(ck.Enter, ""), hintFor(m.keys.main.Back, "cancel"))
		if m.pending.destructive {
			confirm = keyWord(ck.Yes, st.neg, st.muted, " run  any other key cancels")
		}
		if !m.previewSeen() {
			confirm = st.muted.Render(plainHints(hintFor(ck.ScrollDown, ""))+", then ") + st.neg.Render(ck.Yes.Help().Key)
		}
		return fit(" "+st.label.Render("RUN ")+st.text.Render(m.pending.String())+"   "+st.muted.Render(confirm), w), nil
	}
	if m.pair.strips() && (m.pair.beat == 4 || !m.askingAgain()) {
		return fit(" "+st.text.Render(m.pair.line), w), nil
	}
	if m.askingAgain() {
		return fit(" "+st.text.Render(m.flash), w), nil
	}
	if l := m.lostLine(); l != "" { // a lost host outranks the stand-in's keys, which may not go
		return fit(" "+st.text.Render(l), w), nil
	}
	if m.room != nil && m.room.typing && m.boardShown() {
		return m.roomKeyLine(w), nil
	}
	if m.viewFull() {
		return m.liveKeyLine(w)
	}
	if m.sideActive() {
		return m.sideKeyLine(w)
	}
	hints := slices.DeleteFunc(slices.Clone(m.view().keys(m)), func(h hint) bool { return h == (hint{}) })
	if _, ok := m.openedView(); ok { // esc comes back to Machine
		hints = append([]hint{hintFor(m.keys.main.Back, "machine")}, hints...)
	}
	if m.layoutAt(w) == Wide {
		mk := m.keys.main
		hints = append([]hint{noTap(hintFor(mk.Up, ""))}, hints...)
		hints = append(hints, hintFor(mk.Search, ""), noTap(hintFor(mk.Quit, "")))
	}
	line, x := " ", 1
	var spans []span
	if m.newer != "" { // first: its key stays when the line is cut
		if m.startsAgain {
			spans = append(spans, span{x, x + lipgloss.Width(m.newer), tapAgain})
		}
		line += st.warn.Render(m.newer) + "  "
		x += lipgloss.Width(m.newer) + 2
	}
	if m.filter != "" {
		lead := m.keys.main.Search.Help().Key + " " + m.filter + " · " + m.keys.main.Back.Help().Key + " clears  "
		line += st.muted.Render(lead)
		x += lipgloss.Width(lead)
	}
	age := st.faint.Render("sampled " + sample.Human(m.now().Sub(m.snap.At)) + " ago ")
	ageW := lipgloss.Width("sampled 59m ago ")
	room := w - x
	if fit := fitHints(hints, room-ageW); hintsWidth(fit) <= room-ageW {
		hints = fit
	} else {
		hints = fitHints(hints, room)
	}
	for m.newer != "" && len(hints) > 0 && hintsWidth(hints) > room {
		hints = hints[:len(hints)-1] // whole keys after the notice, never one cut in half
	}
	parts := 0
	add := func(part, press string) {
		if parts++; parts > 1 {
			line += "  "
			x += 2
		}
		if press != "" {
			spans = append(spans, span{x, x + lipgloss.Width(part), press})
		}
		line += part
		x += lipgloss.Width(part)
	}
	for _, h := range hints {
		add(st.accent.Render(h.key)+st.muted.Render(" "+h.label), h.press)
	}
	if lipgloss.Width(line)+lipgloss.Width(age)+1 > w {
		return fit(line, w), spans // the keys matter more than the age
	}
	return line + strings.Repeat(" ", w-lipgloss.Width(line)-lipgloss.Width(age)) + age, spans
}

// spareKeys are the keys a short key line drops first, in that order:
// each one is reached another way (a tab tap, the docs). esc, the way back
// from a view of Machine, goes last: a tap on the tab row's MACHINE also
// goes back.
var spareKeys = func() []string {
	k := defaultKeys().main
	return []string{k.Switch.Help().Key, k.Up.Help().Key, k.Quit.Help().Key, k.Search.Help().Key, k.Park.Help().Key, k.Stoke.Help().Key,
		k.Back.Help().Key}
}()

// fitHints drops spare keys until the hints fit in room columns. The
// row's own keys always stay: a line that is still too long is cut.
func fitHints(hints []hint, room int) []hint {
	for _, k := range spareKeys {
		if hintsWidth(hints) <= room {
			break
		}
		hints = slices.DeleteFunc(slices.Clone(hints), func(h hint) bool { return h.key == k })
	}
	return hints
}

func hintsWidth(hs []hint) int {
	n := 0
	for i, h := range hs {
		if i > 0 {
			n += 2
		}
		n += lipgloss.Width(h.key) + 1 + lipgloss.Width(h.label)
	}
	return n
}

// idleCell is how long a session sat idle, or, while the plan's limit stops
// it, when it can work again: 19:50 within a day, else the weekday.
func (m Model) idleCell(s sample.Session) string {
	switch {
	case !s.Stopped():
		return sample.Human(s.Idle)
	case s.Out.Sub(m.now()) < 24*time.Hour:
		return s.Out.Local().Format("15:04")
	}
	return s.Out.Local().Format("Mon")
}

func (m Model) full() sample.Full {
	return sample.Full{Pct: m.opt.CompactAt, Tokens: m.opt.CompactTokens}
}

// plural is "1 shell", "2 shells".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	if strings.HasSuffix(noun, "s") {
		return strconv.Itoa(n) + " " + noun + "es"
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// place names a pane the way the tmux status bar does (session:window.pane),
// falling back to its id when tmux did not list it.
func place(target, id string) string {
	if target != "" {
		return target
	}
	if id == "" {
		return "outside tmux"
	}
	return id
}

func pad(s string, w int) string {
	s = ansi.Truncate(s, w-1, "…")
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
}

// padLeft is s at the right end of w columns.
func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(w-lipgloss.Width(s), 0)) + s
}

func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
}

func gib(b uint64) string { return fmt.Sprintf("%.0fG", float64(b)/(1<<30)) }

// size renders bytes or bytes per second compactly: 512B, 12K, 3.4M, 1.2G.
func size(b float64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1fG", b/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1fM", b/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0fK", b/(1<<10))
	}
	return fmt.Sprintf("%.0fB", b)
}

// now is the console's clock.
func (m Model) now() time.Time {
	if m.opt.Now != nil {
		return m.opt.Now()
	}
	return time.Now()
}

// mismatchText names both versions and the command for the older side
// (design §6).
func (m Model) mismatchText(w int) string {
	host := m.host.Host
	if host == "" {
		host = "the host"
	}
	side := "update the console"
	if m.host.Version < proto.Version {
		side = "update " + host
	}
	cmd := installCmd
	if a := m.connectAction(); a != nil && m.host.Version < proto.Version {
		cmd = shellLine(a.steps[0])
	}
	lines := []string{
		fit(" "+m.st.text.Render(fmt.Sprintf("the console is version %d, the host is version %d", proto.Version, m.host.Version)), w),
		"",
		fit(" "+m.st.label.Render(side+": ")+m.st.text.Render(cmd), w),
		"",
		m.connectKeys(w),
	}
	return strings.Join(lines, "\n")
}

// warnHit is where the header's ⚠ mark is, if it shows.
func warnHit(head string) span {
	plain := ansi.Strip(head)
	i := strings.Index(plain, "⚠ ")
	if i < 0 {
		return span{}
	}
	x := ansi.StringWidth(plain[:i])
	return span{x, x + 2 + len(strings.Fields(plain[i+len("⚠ "):])[0]), "warn"}
}
