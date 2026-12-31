package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// accountSheet is the accounts of this console's host over the screen: the
// login each folder holds, and the acts on them. It opens from Machine, as
// a tab and as the desk's sheet, and esc goes back there.
type accountSheet struct {
	agent, name string // the chosen account; plus is the last row
	plus        bool
	ask         *accountAsk
	add         *accountAdd
	act, rec    string    // the act in flight, and what it is
	counted     proto.Act // a copy's count: the act its question sends
	said        string    // what the last act came to
	bad         bool
}

// accountAsk is the question in the sheet's box: y sends act.
type accountAsk struct {
	title  string
	lines  []string
	danger bool
	act    proto.Act
}

// accountAdd is the Add an account form.
type accountAdd struct {
	at                 int // the field the cursor is on
	agent, name, setup string
	err                string
}

const (
	addAgent = iota
	addName
	addSetup
	addFields
)

// addAgents are the agents an account can be added for here.
var addAgents = []string{"claude", "codex"}

// openAccounts opens the sheet on its first row. A service that lists no
// accounts opens none.
func (m Model) openAccounts() Model {
	if len(m.folderLogins) == 0 {
		m.sayError("this host's service lists no accounts: update matchblox there")
		return m
	}
	m.accountSheet = &accountSheet{agent: m.folderLogins[0].Agent, name: m.folderLogins[0].Name}
	return m
}

// accountsNote is what Machine's row says: how many there are, and when two
// hold one login.
func (m Model) accountsNote() string {
	note := fmt.Sprintf("%d · %s opens", len(m.folderLogins), m.keys.accounts.Open.Help().Key)
	if slices.ContainsFunc(m.folderLogins, func(l state.Login) bool { return l.Same != "" }) {
		note += " · shared login"
	}
	return note
}

// accountRow is the chosen row: a login's, or the one past them, which adds.
func (m Model) accountRow() int {
	s := m.accountSheet
	if s.plus {
		return len(m.folderLogins)
	}
	return max(slices.IndexFunc(m.folderLogins, func(l state.Login) bool { return l.Agent == s.agent && l.Name == s.name }), 0)
}

func (m Model) chosenAccount() (state.Login, bool) {
	if i := m.accountRow(); i < len(m.folderLogins) {
		return m.folderLogins[i], true
	}
	return state.Login{}, false
}

// accountsKey is k while the sheet is open.
func (m Model) accountsKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := *m.accountSheet
	m.accountSheet = &s
	switch {
	case s.ask != nil:
		ask := *s.ask
		s.ask = nil
		if bkey.Matches(k, m.keys.confirm.Yes) {
			return m, m.sendAccount(&s, ask.act)
		}
		s.said, s.bad = "cancelled", false
		return m, nil
	case s.add != nil:
		return m, m.addKey(&s, k)
	}
	mk, ak := m.keys.main, m.keys.accounts
	if s.act != "" && !bkey.Matches(k, mk.Back) {
		return m, nil // its answer is on its way, and is about the rows as they are
	}
	s.said, s.bad = "", false
	l, chosen := m.chosenAccount()
	switch {
	case bkey.Matches(k, mk.Back):
		m.accountSheet = nil
	case bkey.Matches(k, mk.Up, mk.Down):
		by := 1
		if bkey.Matches(k, mk.Up) {
			by = -1
		}
		at := min(max(m.accountRow()+by, 0), len(m.folderLogins))
		if s.plus = at == len(m.folderLogins); !s.plus {
			s.agent, s.name = m.folderLogins[at].Agent, m.folderLogins[at].Name
		}
	case bkey.Matches(k, ak.Add), bkey.Matches(k, mk.Open) && !chosen:
		s.add = &accountAdd{at: addName, agent: addAgents[0], setup: setups[0].id}
		if chosen {
			s.add.agent = l.Agent
		}
	case !chosen:
	case bkey.Matches(k, mk.Open) && l.SignIn != "":
		return m.toSignIn(l)
	case bkey.Matches(k, mk.Open):
		s.ask = askSignIn(l)
	case bkey.Matches(k, mk.Second):
		if l.Name == "default" {
			s.said, s.bad = "default is the sign-in you already have: it stays", true
			break
		}
		s.ask = &accountAsk{title: "Remove " + l.Name, danger: true, act: accountActOf(proto.AccountRemove, l.Agent, l.Name, ""),
			lines: []string{"its sign-in file is deleted", "its conversations move to ~/.matchblox/removed"}}
	case bkey.Matches(k, ak.Copy):
		if l.Agent != "claude" {
			s.said, s.bad = "only Claude Code's MCP servers are copied: codex accounts share the default's config", true
			break
		}
		a := accountActOf(proto.AccountCopyMCP, l.Agent, l.Name, "")
		s.counted, a.Confirm = a, "" // it counts first
		return m, m.sendAccount(&s, a)
	}
	return m, nil
}

func accountActOf(rec, agent, name, setup string) proto.Act {
	b, _ := json.Marshal(proto.AccountAct{Agent: agent, Name: name, Setup: setup})
	return proto.Act{RecID: rec, Confirm: "y", Text: string(b)}
}

func askSignIn(l state.Login) *accountAsk {
	ask := &accountAsk{title: "Sign in to " + l.Name, act: accountActOf(proto.AccountSignIn, l.Agent, l.Name, ""), lines: []string{"now not signed in"}}
	if l.Login != "" {
		ask.title, ask.lines = "Sign in again · "+l.Name, []string{"now " + l.Login}
	}
	if l.Live > 0 {
		use := "use"
		if l.Live == 1 {
			use = "uses"
		}
		ask.lines = append(ask.lines, plural(l.Live, "session")+" "+use+" it, and may need a restart")
	}
	ask.lines = append(ask.lines, l.Agent+"'s own sign-in opens in a tmux session")
	return ask
}

// toSignIn goes to the tmux session l signs in in.
func (m Model) toSignIn(l state.Login) (tea.Model, tea.Cmd) {
	i := slices.IndexFunc(m.snap.Panes, func(p sample.Pane) bool { return strings.HasPrefix(p.Target, l.SignIn+":") })
	if i < 0 {
		m.accountSheet.said, m.accountSheet.bad = "the sign-in of "+l.Name+" just ended", false
		return m, nil
	}
	a := m.jumpOn(m.opt.Host, m.snap.Panes[i].ID)
	if a == nil {
		m.accountSheet.said, m.accountSheet.bad = "go to the tmux session "+l.SignIn+" to finish", true
		return m, nil
	}
	return m.confirm(*a)
}

// sendAccount sends a and waits for its answer in s.
func (m *Model) sendAccount(s *accountSheet, a proto.Act) tea.Cmd {
	why := m.refusal(m.opt.Host)
	switch {
	case m.opt.Demo != "":
		why = m.opt.Demo
	case why == "" && (m.conn == nil || m.lost):
		why = "not sent, no connection"
	}
	if why != "" {
		s.said, s.bad = why, true
		if s.add != nil {
			s.add.err = why
		}
		return nil
	}
	id, cmd := m.sendToID(m.opt.Host, a)
	s.act, s.rec = id, a.RecID
	if a.Confirm == "" {
		s.rec = ""
	}
	s.said, s.bad = "one moment…", false
	return cmd
}

// addKey is k in the Add an account form.
func (m *Model) addKey(s *accountSheet, k tea.KeyPressMsg) tea.Cmd {
	f := *s.add
	s.add = &f
	fk := m.keys.form
	step := func(n, by int) int { return (n + by + addFields) % addFields }
	switch {
	case bkey.Matches(k, fk.Close):
		s.add = nil
		return nil
	case s.act != "" && s.rec == proto.AccountAdd: // its answer is on its way
		return nil
	case bkey.Matches(k, fk.Enter):
		if f.err = m.addWhy(f); f.err != "" {
			f.at = addName
			return nil
		}
		return m.sendAccount(s, accountActOf(proto.AccountAdd, f.agent, f.name, f.setup))
	case bkey.Matches(k, fk.Next, fk.Down):
		f.at = step(f.at, 1)
	case bkey.Matches(k, fk.Prev, fk.Up):
		f.at = step(f.at, -1)
	case f.at == addName:
		f.err = ""
		switch {
		case bkey.Matches(k, fk.Erase):
			f.name = trimLast(f.name)
		case k.Text != "" && len(f.name) < maxField:
			f.name += k.Text
		}
	case bkey.Matches(k, fk.Left, fk.Right):
		by := 1
		if bkey.Matches(k, fk.Left) {
			by = -1
		}
		if f.at == addAgent {
			f.agent = addAgents[(slices.Index(addAgents, f.agent)+by+len(addAgents))%len(addAgents)]
		} else {
			f.setup = setups[(setupAt(f.setup)+by+len(setups))%len(setups)].id
		}
	}
	return nil
}

// addWhy is why the form does not go: "" when it does.
func (m *Model) addWhy(f accountAdd) string {
	if err := checkAccountName(f.name); err != nil {
		return "a name: " + err.Error()
	}
	if slices.ContainsFunc(m.folderLogins, func(l state.Login) bool { return l.Agent == f.agent && l.Name == f.name }) {
		return f.name + " is there already"
	}
	return ""
}

// accountResult takes the answer of an act the sheet sent.
func (m Model) accountResult(r proto.Result) (Model, bool) {
	if m.accountSheet == nil || r.ActID == "" || r.ActID != m.accountSheet.act {
		return m, false
	}
	s := *m.accountSheet
	m.accountSheet = &s
	rec := s.rec
	s.act, s.rec, s.said, s.bad = "", "", "", false
	notes, ran := proto.StartNotes(r)
	why := r.Err
	if why == "" && len(r.Skipped) > 0 && !ran {
		why = r.Skipped[len(r.Skipped)-1]
	}
	if why != "" {
		s.said, s.bad = tilde(why), true
		if s.add != nil && rec == proto.AccountAdd {
			s.add = &accountAdd{at: addName, agent: s.add.agent, name: s.add.name, setup: s.add.setup, err: s.said}
		}
		return m, true
	}
	if rec == "" { // the count of a copy: ask with it
		s.said, s.ask = m.askCopy(r)
		s.bad = s.ask == nil && s.said == ""
		return m, true
	}
	if rec == proto.AccountAdd {
		if s.add != nil {
			s.agent, s.name, s.plus = s.add.agent, s.add.name, false
		}
		s.add = nil
	}
	s.said = tilde(strings.Join(append([]string{r.Note}, notes...), "; "))
	return m, true
}

// askCopy is the question of a copy of MCP servers, with what each account
// gets; or what to say when there is nothing to ask.
func (m Model) askCopy(r proto.Result) (string, *accountAsk) {
	var copies []proto.MCPCopy
	if err := json.Unmarshal(r.Body, &copies); err != nil {
		return "the count of the MCP servers does not read: " + err.Error(), nil
	}
	act := m.accountSheet.counted
	var from proto.AccountAct
	if err := json.Unmarshal([]byte(act.Text), &from); err != nil {
		return "the account does not read: " + err.Error(), nil
	}
	var lines []string
	some := false
	for _, c := range copies {
		words := MCPWords(c.MCPCount)
		some = some || c.Servers > 0 || c.SignIns > 0
		lines = append(lines, pad(c.Name, 11)+words)
	}
	if !some {
		return "nothing to add: the other accounts have every MCP server and sign-in of " + from.Name, nil
	}
	return "", &accountAsk{title: "Copy MCP servers from " + from.Name, lines: append(lines, "", MCPRisk), act: act}
}

// paintAccounts draws the sheet in its place: the rows, what the last act
// came to, the keys, and the box or the form over them.
func (m Model) paintAccounts(sc *drawn, w int) {
	x, pw := m.sheetPlace(w)
	room := len(sc.lines) - max(sc.bodyTop, 0)
	iw := min(pw, sheetMax)
	foot := m.accountsFoot(iw)
	out := append([]string(nil), windowed(m.accountsBody(iw), max(room-len(foot), 1), m.accountRow()).lines...)
	for len(out) < room-len(foot) {
		out = append(out, "")
	}
	out = append(out, foot...)
	bw := min(66, iw)
	if iw > 74 {
		bw = min(66, iw-8)
	}
	var box []string
	switch s := m.accountSheet; {
	case s.ask != nil:
		box = m.accountAskBox(*s.ask, bw)
	case s.add != nil:
		box = m.accountAddBox(*s.add, bw)
	}
	if box != nil {
		for i := range out {
			out[i] = m.st.faint.Render(ansi.Strip(out[i]))
		}
		left, at := strings.Repeat(" ", max((iw-bw)/2, 0)), max((room-len(box))/2, 0)
		for i, l := range box {
			if at+i < len(out) {
				out[at+i] = left + l
			}
		}
	}
	putSheet(sc, x, pw, out)
}

func (m Model) accountAskBox(a accountAsk, bw int) []string {
	st := m.st
	var how []string
	for _, l := range a.lines {
		for _, x := range wrapPlain(l, bw-4-2*consentPad) {
			how = append(how, st.text.Render(x))
		}
		if l == "" {
			how = append(how, "")
		}
	}
	ink := st.accent
	if a.danger {
		ink = st.neg
	}
	box, _ := boxFrame(st.hair, ink.Bold(true).Render(ansi.Truncate(a.title, bw-6, "…")), padded([][]string{how}, bw),
		[]footPart{st.footKey(m.keys.confirm.Yes, "run", "", ink), {st.muted.Render("any other key cancels"), "", " ─ "}}, bw)
	return box
}

func (m Model) accountAddBox(f accountAdd, bw int) []string {
	st := m.st
	room := bw - 4 - 9
	lead := func(at int, label string) string {
		if f.at == at {
			return st.muted.Render(pad(label, 7)) + st.accent.Render("› ")
		}
		return st.faint.Render(pad(label, 7)) + "  "
	}
	pick := func(word string) string { return st.accent.Render("‹ " + word + " ›") }
	name := st.text.Render(ansi.Truncate(f.name, room-1, "…"))
	if f.name == "" {
		name = st.faint.Render("a name, up to 10")
	}
	if f.at == addName {
		name += st.accent.Render("▏")
	}
	setup := setups[setupAt(f.setup)]
	lines := []string{"", lead(addAgent, "agent") + pick(f.agent), lead(addName, "name") + name, lead(addSetup, "setup") + pick(setup.label)}
	for _, l := range wrapPlain(setup.help, room) {
		lines = append(lines, strings.Repeat(" ", 9)+st.faint.Render(l))
	}
	if f.agent == "claude" && f.setup != "empty" {
		for _, l := range wrapPlain("it starts with the default's MCP servers and their sign-ins", room) {
			lines = append(lines, strings.Repeat(" ", 9)+st.faint.Render(l))
		}
	}
	lines = append(lines, "")
	for _, l := range wrapPlain(f.err, bw-6) {
		if l != "" {
			lines = append(lines, st.warn.Render("! ")+st.text.Render(l))
		}
	}
	fk := m.keys.form
	box, _ := boxFrame(st.hair, st.accent.Bold(true).Render("Add an account"), lines,
		[]footPart{st.footFor(fk.Enter, "sign in", ""), st.footFor(fk.Next, "", " ─ "), st.footFor(fk.Close, "close", " ─ ")}, bw)
	return box
}

// accountsFoot is what the last act came to and the keys, at the bottom.
func (m Model) accountsFoot(w int) []string {
	st, s := m.st, m.accountSheet
	out := []string{""}
	ink := st.text
	if s.bad {
		ink = st.warn
	}
	if s.said != "" {
		for _, l := range wrapPlain(s.said, w-2) {
			out = append(out, " "+ink.Render(l))
		}
	}
	mk, ak := m.keys.main, m.keys.accounts
	hints := []hint{hintFor(mk.Open, "add"), hintFor(mk.Back, "back")}
	if l, ok := m.chosenAccount(); ok {
		open := "sign in again"
		switch {
		case l.SignIn != "":
			open = "go to it"
		case l.Login == "":
			open = "sign in"
		}
		hints = []hint{hintFor(mk.Open, open), hintFor(ak.Add, ""), hintFor(ak.Copy, ""), hintFor(mk.Second, "remove"), hintFor(mk.Back, "back")}
	}
	for _, l := range wrapHints(hints, w-2) {
		out = append(out, " "+st.muted.Render(l))
	}
	return out
}

// wrapHints is hints in lines of w at most, broken between two keys and
// never inside one's words.
func wrapHints(hints []hint, w int) []string {
	var out []string
	for _, h := range hints {
		word := plainHints(h)
		if n := len(out) - 1; n >= 0 && ansi.StringWidth(out[n]+" · "+word) <= w {
			out[n] += " · " + word
		} else {
			out = append(out, word)
		}
	}
	return out
}

// staleReading is how old a reading may be before its row names its age.
const staleReading = 5 * time.Minute

// The columns of the accounts, and the narrowest sheet that has them.
const (
	accountNameW  = 11
	accountUseW   = 7
	accountLiveW  = 9
	accountsTable = accountNameW + 24 + 2*accountUseW + accountLiveW
)

// accountsBody is a row for each account under its agent, then the row that
// adds one. The one thing to know of an account has a line of its own. A
// narrow sheet has no columns: the usage and the sessions take a line.
func (m Model) accountsBody(w int) body {
	st := m.st
	var b body
	table := w >= accountsTable+2
	loginW := min(w-2-(accountsTable-24), 44)
	b.add(-1, st.label.Render(fmt.Sprintf(" ACCOUNTS · %d", len(m.folderLogins))))
	if table {
		b.add(-1, "", " "+st.faint.Render(pad("", accountNameW)+pad("LOGIN", loginW)+padLeft("5H", accountUseW)+padLeft("WEEK", accountUseW)+padLeft("SESSIONS", accountLiveW+1)))
	}
	sel, agent := m.accountRow(), ""
	for i, l := range m.folderLogins {
		if l.Agent != agent {
			if agent = l.Agent; !table || i > 0 {
				b.add(-1, "")
			}
			b.add(-1, " "+st.faint.Render(agent))
		}
		on := i == sel
		mark := " "
		if on {
			mark = "▌"
		}
		c := m.accountCells(l)
		name := st.ink(on).Render(mark + pad(l.Name, accountNameW))
		var lines []string
		if table {
			live := ""
			if l.Live > 0 {
				live = strconv.Itoa(l.Live)
			}
			lines = []string{name + pad(c.login, loginW) + st.muted.Render(padLeft(cmp.Or(c.use["5h"], c.none), accountUseW)+padLeft(cmp.Or(c.use["wk"], c.none), accountUseW)+padLeft(live, accountLiveW+1))}
		} else {
			lines = []string{name + c.login}
			var words []string
			for _, u := range []string{"5h", "wk"} {
				if c.use[u] != "" {
					words = append(words, u+" "+c.use[u])
				}
			}
			if l.Live > 0 {
				words = append(words, plural(l.Live, "session"))
			}
			if len(words) > 0 {
				lines = append(lines, strings.Repeat(" ", accountNameW+1)+st.muted.Render(strings.Join(words, " · ")))
			}
		}
		if c.note != "" {
			lines = append(lines, strings.Repeat(" ", accountNameW+1)+c.note)
		}
		if l.Note != "" {
			note, ink := "! "+tilde(l.Note), st.warn
			if l.Note == proto.JoinsLater(l.Name) { // it ends by itself: nothing to do
				note, ink = l.Note, st.muted
			}
			for _, n := range wrapPlain(note, w-accountNameW-2) {
				lines = append(lines, strings.Repeat(" ", accountNameW+1)+ink.Render(n))
			}
		}
		b.addRow(i, on, w, st, lines...)
	}
	b.add(-1, "")
	on := sel == len(m.folderLogins)
	mark := " "
	if on {
		mark = "▌"
	}
	b.addRow(len(m.folderLogins), on, w, st, st.accent.Render(mark+"+ add an account"))
	return b
}

// accountCells are what a row says: the login, its usage by window, what an
// unread window shows, and the one thing to know of it.
type accountCells struct {
	login, none, note string
	use               map[string]string
}

func (m Model) accountCells(l state.Login) accountCells {
	st := m.st
	switch {
	case l.SignIn != "":
		return accountCells{login: st.accent.Render("signing in"), note: st.muted.Render("finish in your browser")}
	case l.Err != "":
		return accountCells{login: st.warn.Render("not read"), note: st.muted.Render(tilde(l.Err))}
	case l.Login == "":
		return accountCells{login: st.muted.Render("not signed in")}
	}
	c := accountCells{login: st.text.Render(l.Login), none: "–", use: map[string]string{}}
	now := m.now()
	var notes []string
	if l.Same != "" {
		notes = append(notes, st.warn.Render("! same login as "+l.Same))
	}
	for _, u := range (limits.Account{Windows: l.Windows}).Uses(now) {
		if u.Name == "5h" || u.Name == "wk" {
			c.use[u.Name] = fmt.Sprintf("%.0f%%", u.Pct)
		} else {
			notes = append(notes, st.muted.Render(fmt.Sprintf("%s %.0f%%", u.Name, u.Pct)))
		}
	}
	switch old := now.Sub(l.At); {
	case len(l.Windows) == 0:
		notes = append(notes, st.muted.Render("no reading yet"))
	case old >= staleReading:
		notes = append(notes, st.muted.Render("read "+brief(old)+" ago"))
	}
	c.note = strings.Join(notes, st.faint.Render(" · "))
	return c
}
