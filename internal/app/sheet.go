package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
)

const (
	startingText = "starting the stoker…"
	busyText     = "the stoker is busy: your order waits for it to rest"
)

// sheet is the open launch sheet: the order's words, the go chips and the
// recipe chips. ⏎ sends the order, and the run starts at once. Tab takes
// the cursor from the order line to the chips (onChips), where at is the
// chip it is on: the go chips first, then the recipes.
type sheet struct {
	host           string // whose stoker the order goes to (R14)
	chain          string // the start sheet of this chain's stoker ("": the host stoker's)
	chainName      string
	matches        int // the chain's matches on its host
	night, restart bool
	text           string
	onChips        bool
	at             int
	goes           []string // the go chips that are on: merge, release, deploy, kill

	act string // the act in flight ("" none): the sheet closes when it goes through
	err string // why the last act did not go
	// queued: ⏎ was pressed while the stoker agent was not ready; the
	// order goes once it rests, never into a half-started agent.
	queued bool
}

// goChips are the go chips of the launch sheet: the go and its word.
var goChips = []struct{ go_, word string }{
	{"merge", "merges"},
	{"release", "releases"},
	{"deploy", "deploys"},
	{"kill", "kills"},
}

// maxOrder bounds the order. It was 500, and an order past it lost its end
// with no word: a longer order goes to the stoker as a file.
const maxOrder = 4000

// orderRoom is what the sheet says about the order's room: nothing while
// there is plenty.
func orderRoom(text string) string {
	switch left := maxOrder - len([]rune(text)); {
	case left > 100:
		return ""
	case left > 0:
		return fmt.Sprintf("%d characters left", left)
	}
	return fmt.Sprintf("The order is full: %d characters. Backspace makes room.", maxOrder)
}

// openSheet opens the launch sheet for a night, a day run, or by day a new
// order to the run that is on: its chips then start as the run's goes.
// With no stoker agent running, matchblox starts it now: the sheet says so
// until it rests. The sheet is host's stoker's.
func (m Model) openSheet(host string, night, restart bool) (Model, tea.Cmd) {
	m.sheet = &sheet{host: host, night: night, restart: restart}
	if o := m.stokerOf(host).Order; restart && o != nil {
		m.sheet.goes = slices.Clone(o.Grants)
	}
	m.pending = nil
	return m, m.startStoker()
}

// sheetView is the stoker view of the sheet's host.
func (m Model) sheetView() *proto.StokerView { return m.stokerOf(m.sheet.host) }

// startStoker asks the sheet's host to start its stoker agent, when there
// is one to start and it neither runs nor starts.
func (m Model) startStoker() tea.Cmd {
	v := m.sheetView()
	if m.noAgent() || v.PaneUp || v.Starting || m.unsent(m.sheet.host) != "" {
		return nil
	}
	return m.sendTo(m.sheet.host, proto.Act{RecID: "stoker:start", Which: "primary"})
}

// orderKey is o: a new order for a day run on the selected row's host. A
// night is sealed.
func (m Model) orderKey() (tea.Model, tea.Cmd) {
	host := m.rowHost()
	v := m.stokerOf(host)
	switch why := m.unsent(host); {
	case why != "":
		m.sayError(why)
	case v == nil:
		m.sayError("this service keeps no stoker")
	case v.On && !v.Until.IsZero():
		m.sayError(m.sealedText())
	case v.On:
		return m.openSheet(host, false, true)
	default:
		m.sayError(m.keys.main.Order.Help().Key + " gives a new order to a running stoker: " + m.keys.main.Stoke.Help().Key + " starts it")
	}
	return m, nil
}

// noAgent: there is no stoker agent to start (fixtures), or its command
// is not on PATH. ⏎ then turns today's stoker on.
func (m Model) noAgent() bool { v := m.sheetView(); return v.Agent == "" || v.Missing != "" }

func (m Model) sheetKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := *m.sheet
	m.sheet = &s
	sk := m.keys.sheet
	if bkey.Matches(k, sk.Send) {
		return m.sheetEnter()
	}
	if s.onChips {
		n := len(goChips) + len(m.sheetRecipes())
		switch {
		case bkey.Matches(k, sk.Close, sk.Chips):
			s.onChips = false
		case bkey.Matches(k, sk.Left):
			s.at = (s.at + n - 1) % n
		case bkey.Matches(k, sk.Right):
			s.at = (s.at + 1) % n
		case bkey.Matches(k, sk.Tick):
			s.pick(m.sheetRecipes())
		default:
			// Any other key is the order's: the cursor goes back to it.
			s.onChips = false
			s.typeText(k.Text)
		}
		return m, nil
	}
	switch {
	case bkey.Matches(k, sk.Close):
		m.sheet = nil // nothing is sent
		return m, nil
	case bkey.Matches(k, sk.Chips):
		s.onChips, s.at = true, 0
		return m, nil
	case bkey.Matches(k, sk.Erase):
		s.text = trimLast(s.text)
		return m, nil
	}
	s.typeText(k.Text)
	return m, nil
}

// sheetRecipes are the recipe chips of the sheet: a chain's start sheet
// has the go chips alone.
func (m Model) sheetRecipes() []string {
	if m.sheet.chain != "" {
		return nil
	}
	return m.sheetView().Recipes
}

// orderRows is how many rows of a long order the sheet shows: its end,
// where the cursor is. More would push the gos and the send line off the
// screen.
const orderRows = 6

// orderTail is the rows of the order the sheet shows, and how many rows
// are above them.
func orderTail(rows []string) (above int, shown []string) {
	if len(rows) == 0 {
		return 0, []string{""}
	}
	above = max(len(rows)-orderRows, 0)
	return above, rows[above:]
}

// typeText adds text to the order, as much of it as the order has room for.
func (s *sheet) typeText(text string) {
	rs := []rune(text)
	s.text += string(rs[:min(len(rs), max(maxOrder-len([]rune(s.text)), 0))])
}

// pick is space on the chip the cursor is on: a go chip turns on or off,
// and a recipe goes into the order.
func (s *sheet) pick(recipes []string) {
	if s.at < len(goChips) {
		s.toggle(goChips[s.at].go_)
		return
	}
	i := s.at - len(goChips)
	if i >= len(recipes) { // the ways file lost recipes since the cursor got here
		s.at = len(goChips) + max(len(recipes)-1, 0)
		return
	}
	if r := recipes[i]; len([]rune(joinWords(s.text, r))) <= maxOrder {
		s.text = joinWords(s.text, r)
	}
}

// toggle turns the go chip of go_ on or off.
func (s *sheet) toggle(go_ string) {
	if i := slices.Index(s.goes, go_); i >= 0 {
		s.goes = slices.Delete(slices.Clone(s.goes), i, i+1)
	} else {
		s.goes = append(slices.Clip(s.goes), go_)
	}
}

func joinWords(text, word string) string {
	if text == "" || strings.HasSuffix(text, " ") {
		return text + word
	}
	return text + " " + word
}

func (m Model) sheetEnter() (tea.Model, tea.Cmd) {
	s := *m.sheet
	m.sheet = &s
	if why := m.unsent(s.host); why != "" {
		s.err = why
		return m, nil
	}
	if s.chain != "" {
		return m.sendChain()
	}
	if !m.noAgent() && !m.sheetView().Ready {
		s.queued, s.err = true, ""
		return m, m.startStoker()
	}
	return m.sendOrder()
}

// queuedOrder sends the order that waited for host's stoker agent, once
// it rests.
func (m Model) queuedOrder(host string) (Model, tea.Cmd) {
	if m.sheet == nil || m.sheet.host != host || !m.sheet.queued || m.sheet.act != "" {
		return m, nil
	}
	if v := m.stokerOf(host); v == nil || !v.Ready {
		return m, nil
	}
	return m.sendOrder()
}

// sendOrder sends the sheet's order: ⏎, or the stoker agent coming to
// rest after a ⏎ that waited for it.
func (m Model) sendOrder() (Model, tea.Cmd) {
	s := *m.sheet
	m.sheet = &s
	s.queued = false
	body, _ := json.Marshal(struct {
		Words  string   `json:"words"`
		Night  bool     `json:"night"`
		Grants []string `json:"grants,omitempty"`
	}{strings.TrimSpace(s.text), s.night, s.chipGoes()})
	cmd := m.sendTo(s.host, proto.Act{RecID: "stoker:order", Which: "primary", Confirm: "y", Text: string(body)})
	if m.noAgent() { // today's run starts at once: a refusal is a flash
		m.sheet = nil
		return m, cmd
	}
	s.act, s.err = fmt.Sprintf("a%d", m.acts), ""
	return m, cmd
}

// chipGoes are the goes of the chips that are on, in the chips' order.
func (s *sheet) chipGoes() []string {
	goes := []string{}
	for _, c := range goChips {
		if slices.Contains(s.goes, c.go_) {
			goes = append(goes, c.go_)
		}
	}
	return goes
}

// sendChain sends the start sheet's run to its chain: stoker:new for a
// chain with no stoker, else stoker:order-chain, which starts the run of
// the one it has. The service refuses at night, at max_chains and a go
// the person lacks: the refusal stays in the sheet.
func (m Model) sendChain() (Model, tea.Cmd) {
	s := *m.sheet
	m.sheet = &s
	body, _ := json.Marshal(struct {
		Chain  string   `json:"chain"`
		Words  string   `json:"words"`
		Grants []string `json:"grants"`
	}{s.chain, strings.TrimSpace(s.text), s.chipGoes()})
	rec := "stoker:new"
	if m.hasUnit(chainKey{s.host, s.chain}) {
		rec = "stoker:order-chain"
	}
	cmd := m.sendTo(s.host, proto.Act{RecID: rec, Which: "primary", Confirm: "y", Text: string(body)})
	s.act, s.err = fmt.Sprintf("a%d", m.acts), ""
	return m, cmd
}

// sheetResult takes the result of the sheet's act: the sheet closes when
// it went through, and a refusal stays in it, where the builder can read
// it and edit.
func (m Model) sheetResult(r proto.Result) (Model, bool) {
	if m.sheet == nil || m.sheet.act != r.ActID {
		return m, false
	}
	s := *m.sheet
	m.sheet = &s
	s.act = ""
	if r.Err != "" {
		s.err = r.Err
		return m, true
	}
	m.sheet = nil
	return m, true
}

// sheetBox is the sheet's lines in bw columns, the key each line presses
// on a tap, the footer's key spans, and the go chips' line in the box with
// the key a tap on each chip presses.
func (m Model) sheetBox(bw int) (box, press []string, spans []span, goesAt int, goes []span) {
	st, s := m.st, m.sheet
	iw := bw - 4
	var lines []string
	add := func(l ...string) { lines = append(lines, l...) }
	title := st.accent.Bold(true).Render("New order")
	prompt := "How should I run?"
	switch {
	case s.chain != "":
		title = st.accent.Bold(true).Render(ansi.Truncate(fmt.Sprintf("Stoke the chain %s (%d matches)?", s.chainName, s.matches), bw-5, "…"))
		prompt = "How should I run this chain?"
	case s.night:
		title = st.stoker.Bold(true).Render("☾ Night")
		prompt = "How should I run tonight?"
	}
	add(st.muted.Render(prompt), "")
	above, words := orderTail(wrapPlain(s.text, iw-2))
	if above > 0 {
		add(st.muted.Render(fmt.Sprintf("  … %d lines above", above)))
	}
	for i, l := range words {
		lead := "  "
		if i == 0 {
			lead = st.accent.Render("› ")
		}
		l = st.text.Render(l)
		if i == len(words)-1 && !s.onChips {
			l += st.accent.Render("▏")
		}
		add(lead + l)
	}
	if room := orderRoom(s.text); room != "" {
		add(st.muted.Render("  " + room))
	}
	line, chipSpans := m.goLine(iw)
	add("")
	goesAt = len(lines) + 1 // the box's top line comes first
	add(line)
	if r := m.sheetRecipes(); len(r) > 0 {
		focus := -1
		if s.onChips {
			focus = s.at - len(goChips)
		}
		add(m.chips(r, iw, focus))
	}
	for i := range chipSpans {
		chipSpans[i].x0 += 2 // the box's "│ "
		chipSpans[i].x1 += 2
	}
	switch v := m.sheetView(); {
	case s.chain != "": // the service starts the chain's agent on Enter
	case v.Agent == "":
	case v.Missing != "":
		// The agent cannot start: the door comes first, not after ⏎.
		add("")
		for i, l := range wrapPlain(v.Missing, iw-2) {
			lead := "  "
			if i == 0 {
				lead = st.warn.Render("! ")
			}
			add(lead + st.text.Render(l))
		}
	case m.stokerAsks():
		add("", st.warn.Render("! ")+st.text.Render("the stoker needs you: tap its word at the top to answer it"))
	case !v.Ready && v.PaneUp && !v.Starting:
		// Up and mid-turn, started long ago: the order waits for its rest.
		add("")
		for _, l := range wrapPlain(busyText, iw-2) {
			add("  " + st.muted.Render(l))
		}
	case !v.Ready:
		line := startingText
		if s.queued {
			line += " the order goes once it rests"
		}
		add("")
		for _, l := range wrapPlain(line, iw-2) {
			add("  " + st.muted.Render(l))
		}
		if v.Start != "" {
			for _, l := range wrapPlain(v.Start, iw-2) {
				add("  " + st.faint.Render(l))
			}
		}
	}
	if s.err != "" {
		add("")
		for _, l := range wrapPlain(s.err, iw-2) {
			add(st.warn.Render("! ") + st.text.Render(l))
		}
	}
	box, spans = boxFrame(st.hair, title, lines, m.sheetFoot(), bw)
	return box, make([]string, len(box)), spans, goesAt, chipSpans
}

// goLine is the go chips: each on (✓, the run gives it) or off (asks you),
// the one the cursor is on reversed, and the span of each a tap toggles.
func (m Model) goLine(iw int) (string, []span) {
	st, s := m.st, m.sheet
	line, x := st.faint.Render("gos "), 4
	need := x
	for i, c := range goChips {
		need += 2*min(i, 1) + lipgloss.Width("○ "+c.word)
	}
	if need > iw {
		line, x = "", 0 // a phone: the chips alone, ✓ and ○ say what they are
	}
	var spans []span
	for i, c := range goChips {
		if i > 0 {
			line += "  "
			x += 2
		}
		chip := "○ " + c.word
		style := st.muted
		if slices.Contains(s.goes, c.go_) {
			chip, style = "✓ "+c.word, st.accent
		}
		if s.onChips && s.at == i {
			style = style.Reverse(true)
		}
		line += style.Render(chip)
		spans = append(spans, span{x, x + lipgloss.Width(chip), c.go_})
		x += lipgloss.Width(chip)
	}
	if rest := "  off asks you"; x+lipgloss.Width(rest) <= iw {
		line += st.faint.Render(rest)
	}
	return line, spans
}

func (m Model) sheetFoot() []footPart {
	st := m.st
	sk, sep := m.keys.sheet, " ─ "
	verb := "send"
	if m.sheet.chain != "" || m.noAgent() {
		verb = "start"
	}
	foot := []footPart{st.footFor(sk.Send, verb, sep)}
	if m.sheet.onChips {
		return append(foot, st.footFor(sk.Tick, "", sep), st.footFor(sk.Chips, "back", sep))
	}
	return append(foot, st.footFor(sk.Chips, "", sep), st.footFor(sk.Close, "", sep))
}

// chips are the recipes of the ways file, as many as the line holds, the
// one at focus (-1: none) reversed. A recipe the line does not reach
// starts the line, so the cursor is always seen.
func (m Model) chips(recipes []string, iw, focus int) string {
	st := m.st
	from := 0
	if focus >= fitting(recipes, iw) {
		from = focus
	}
	line, w := st.faint.Render("ways "), 5
	if from > 0 {
		lead := fmt.Sprintf("+%d  ", from)
		line, w = line+st.faint.Render(lead), w+lipgloss.Width(lead)
	}
	for i := from; i < len(recipes); i++ {
		r := recipes[i]
		rest := len(recipes) - i
		more := ""
		if rest > 1 {
			more = fmt.Sprintf("  +%d", rest-1)
		}
		if w+2+lipgloss.Width(r)+lipgloss.Width(more) > iw && i > from || w+lipgloss.Width(r) > iw {
			return line + st.faint.Render(fmt.Sprintf("  +%d", rest))
		}
		if i > from {
			line += "  "
			w += 2
		}
		style := st.accent.Underline(true)
		if i == focus {
			style = style.Reverse(true)
		}
		line += style.Render(r)
		w += lipgloss.Width(r)
	}
	return line
}

// fitting is how many recipes the ways line shows from the first.
func fitting(recipes []string, iw int) int {
	w := 5
	for i, r := range recipes {
		more := 0
		if rest := len(recipes) - i; rest > 1 {
			more = lipgloss.Width(fmt.Sprintf("  +%d", rest-1))
		}
		if w+2+lipgloss.Width(r)+more > iw && i > 0 || w+lipgloss.Width(r) > iw {
			return i
		}
		if i > 0 {
			w += 2
		}
		w += lipgloss.Width(r)
	}
	return len(recipes)
}

// asksFor are the goes the run does not give: merges, releases and
// deploys ask the builder unless a chip gives them.
func asksFor(grants []string) []string {
	var out []string
	for _, c := range goChips {
		if !slices.Contains(grants, c.go_) {
			out = append(out, c.word)
		}
	}
	return out
}

// grantNames name the goes the run gives, in the words of the line.
func grantNames(grants []string) []string {
	var out []string
	for _, c := range goChips {
		if slices.Contains(grants, c.go_) {
			out = append(out, c.word)
		}
	}
	return out
}

func joinList(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// overlaySheet lays the sheet over the dimmed screen: full
// width up to 72 columns on a phone, else a centred box.
func (m Model) overlaySheet(sc *drawn, w int) {
	phone := m.layoutAt(w) == Narrow || m.upright()
	bw := min(w, 72)
	if !phone {
		bw = min(62, w-8)
	}
	box, press, spans, goesAt, goes := m.sheetBox(bw)
	m.overlayBox(sc, w, bw, phone, box, press, spans)
	sc.sheetGoesAt, sc.sheetGoes = sc.boxAt+goesAt, goes
}

// tapSheet: a tap on a go chip toggles it, and one on a key of the footer
// presses it; any other tap does nothing, so the screen behind stays.
func (m Model) tapSheet(ms tea.Mouse, sc drawn) (tea.Model, tea.Cmd) {
	dx := ms.X - sc.boxX
	if dx < 0 || dx >= sc.boxW {
		return m, nil
	}
	if ms.Y == sc.sheetGoesAt {
		if c, ok := spanAt(sc.sheetGoes, dx); ok {
			s := *m.sheet
			s.toggle(c.press)
			m.sheet = &s
		}
		return m, nil
	}
	if ms.Y != sc.boxAt+len(sc.boxRows)-1 {
		return m, nil
	}
	if s, ok := spanAt(sc.boxKeys, dx); ok {
		return m.sheetKey(keyPress(s.press))
	}
	return m, nil
}

// sealedText is what a sealed night says of its key.
func (m Model) sealedText() string {
	return "The night is sealed: " + m.keys.main.Night.Help().Key + " stops it, then launch a new one."
}

// footPart is one part of a box's footer: its text, the key a tap on it
// presses ("" none) and the separator before it.
type footPart struct{ text, press, sep string }

// boxFrame draws the rounded box the launch sheet and the forms share: the
// title in the top edge, each body line between the sides ("sep" is a
// divider) and the footer in the bottom edge, with the footer's keys as
// spans from the box's left edge.
func boxFrame(hair lipgloss.Style, title string, lines []string, foot []footPart, bw int) ([]string, []span) {
	iw := bw - 4
	top := hair.Render("╭─ ") + title + " "
	out := []string{top + hair.Render(strings.Repeat("─", max(bw-lipgloss.Width(top)-1, 0))+"╮")}
	for _, l := range lines {
		if l == "sep" {
			out = append(out, hair.Render("├"+strings.Repeat("─", bw-2)+"┤"))
		} else {
			out = append(out, hair.Render("│ ")+fit(l, iw)+hair.Render(" │"))
		}
	}
	line, x := hair.Render("╰─ "), 3
	var spans []span
	for i, f := range slices.DeleteFunc(slices.Clone(foot), func(f footPart) bool { return f == (footPart{}) }) {
		if i > 0 {
			line += hair.Render(f.sep)
			x += lipgloss.Width(f.sep)
		}
		if f.press != "" {
			spans = append(spans, span{x, x + lipgloss.Width(f.text), f.press})
		}
		line += f.text
		x += lipgloss.Width(f.text)
	}
	line += " "
	out = append(out, ansi.Truncate(line, bw-1, "")+hair.Render(strings.Repeat("─", max(bw-1-lipgloss.Width(line), 0))+"╯"))
	return out, spans
}

// overlayBox dims the screen and lays a box over it, bw columns wide: on a
// phone with its foot on the key line's hairline, else centred.
func (m Model) overlayBox(sc *drawn, w, bw int, phone bool, box, press []string, spans []span) {
	x, y := layBox(m.st, sc.lines, w, bw, phone, box)
	sc.boxAt, sc.boxX, sc.boxW, sc.boxRows, sc.boxKeys = y, x, bw, press, spans
}

// layBox dims lines, a screen with its key line and the hairline over it
// last, and lays box over them in place, bw columns wide: on a phone with
// its foot on that hairline, else centred. It says where the box went.
func layBox(st styles, lines []string, w, bw int, phone bool, box []string) (x, y int) {
	bottom := len(lines) - 2 // the key line's hairline
	x, y = (w-bw)/2, bottom-len(box)
	if !phone {
		y = max((len(lines)-len(box))/2-1, 1)
	}
	y = max(y, 1)
	for i, l := range lines {
		lines[i] = st.faint.Render(ansi.Strip(l))
	}
	for j, b := range box {
		r := y + j
		if r >= len(lines) {
			break
		}
		plain := ansi.Strip(lines[r])
		left := ansi.Truncate(plain, x, "")
		left += strings.Repeat(" ", x-lipgloss.Width(left))
		right := ansi.TruncateLeft(plain, x+bw, "")
		lines[r] = st.faint.Render(left) + b + st.faint.Render(right)
	}
	return x, y
}
