package app

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// A session's life from the console (#74): N opens New session, r opens
// Rename, A opens Switch agent, x kills (the secondary action of a
// session's row).

// killAnyway is the Text of a kill confirmed a second time (the service's
// KillAnyway).
const killAnyway = "anyway"

// The fields of the New session form, in the order Tab walks them.
const (
	fieldWhere = iota
	fieldBranch
	fieldName
	fieldAgent
	fieldFirst
	fieldFolders
	fieldAccount // after agent, for an agent with accounts
	fieldSetup   // under account, for a new account
	fieldStart   // Switch agent: continue from the handover, or no task
)

var formLabels = [...]string{"where", "branch", "name", "agent", "first", "folders", "account", "setup", "start"}

// The starts of a switch, in the order the start line shows them.
const (
	startContinue = "continue"
	startNoTask   = "no task"
)

var switchStarts = [...]string{startContinue, startNoTask}

// newAccountChoice is the last entry of the account field.
const newAccountChoice = "+ new account"

// accountNameWhy is why a new account's name is refused: the rule of
// accounts.CheckName, which needs the host's home and OS for Codex's
// socket length (the service checks that one).
const accountNameWhy = "a–z, 0–9 and -, up to 10"

// setups are the ways a new account starts, in the order ←→ walks them:
// the service's value, the words the form shows, and what it does.
var setups = [...]struct{ id, label, help string }{
	{"like-default", "like default", "shares skills, plugins and settings with default"},
	{"copy", "copy of default", "copies setup files once; any tokens stay on this machine"},
	{"empty", "empty", "nothing shared, the agent's first run"},
}

// checkAccountName is accounts.CheckName's name rule, as the builder types:
// 1 to 10 characters from a-z, 0-9 and -, and not "default".
func checkAccountName(name string) error {
	if name == "default" || name == "" || len(name) > 10 {
		return errors.New(accountNameWhy)
	}
	for _, r := range name {
		if r != '-' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return errors.New(accountNameWhy)
		}
	}
	return nil
}

// form is the open New session, Rename, Switch agent or scan folders form.
// Rename has the name only; Switch agent the agent, how it starts and the
// builder's extras for the handover (in first); the scan's folders the roots.
type form struct {
	host       string // the host it acts on: "" the home host
	rename     bool
	swap       bool   // Switch agent
	noTask     bool   // Switch agent: start with no task and no handover
	pick       bool   // the scan's folders, in roots
	roots      string // space separated
	pane, who  string // Rename, Switch agent: the session's pane and its name now
	from       string // Switch agent: the session's agent now (where: the folder it starts in)
	worktree   bool   // Switch agent: where is another worktree than the launch folder
	refused    string // Switch agent: why it does not start in the record's folder
	at         int    // the field the cursor is on
	where      string
	branch     string
	name       string
	named      bool // the name was typed: it no longer follows where
	agent      string
	first      string
	accts      map[string][]string        // the accounts each agent can start on
	skipped    map[string][]accounts.Skip // the folders not listed, per agent
	last       map[string]string          // the account last started, per agent
	logins     []state.Login              // Switch agent: the login each account holds
	on         string                     // Switch agent: the account the session runs on
	account    string                     // "": default; else the account, or the new one's name being typed
	newAccount bool                       // account is a name for a new one
	setup      string                     // a new account's setup: like-default | copy | empty
	act, err   string                     // the act in flight, and why the last one did not go
	// where's list (#174): its rows for the filter, the selected one and
	// the first shown; picked: where holds a pick or a ←→ step, not a
	// filter, and query is what was typed before it; extra: the folder N
	// opened on, when it is not a known repo. rowsFor is the filter the
	// rows are for: the scroll stays while it does.
	rows     []whereRow
	rowsFor  string
	sel, top int
	listOpen bool
	picked   bool
	query    string
	extra    string
	// A git URL in where (#176): plan is the service's plan for planFor,
	// planErr why there is none, planAct the clone:plan in flight.
	// cloning is the target of the clone this form started, startAct its
	// clone:start while it is on its way; startWhenDone: the final ⏎ came
	// while it ran, and the session starts as startAs when it is done.
	plan          *proto.ClonePlan
	planFor       string
	planErr       string
	planAct       string
	cloning       string
	startAct      string
	startWhenDone bool
	startAs       proto.NewSession
	pickOnPlan    bool // ⏎ or tab came before the plan: done when it lands
	// cloneID is the id the service gave the clone: only its records
	// count, never an earlier try's in the same folder. seen: a record of
	// it was listed.
	cloneID int64
	seen    bool
	// token is the form's own for its clone:start: after a lost answer,
	// only a clone listed with it is the form's, never another console's
	// start into the same folder.
	token string
	// cloned is the folder this form's clone made: a session there says
	// Cloned, and Cursor asks before it trusts it.
	cloned string
}

// cloneStop is a stop whose answer has not come: act is its clone:stop,
// or the clone:start it waits for (id 0 until that start answers), whose
// token is token.
type cloneStop struct {
	act, target, token string
	id                 int64
}

const maxField = 300

// limit is how many runes the field the cursor is on takes: Switch agent's
// extras take what fits after the handover line, as the CLI's --extra does.
func (f *form) limit() int {
	if f.swap && f.at == fieldFirst {
		return proto.ExtraLimit()
	}
	return maxField
}

// openNew is N: the New session form, where's list open on the selected
// row's folder (a Git worktree, a session's directory, the checkout of a
// ship nobody owns), or the first repo. It starts on the selected row's
// host, else on the home host.
func (m Model) openNew() (tea.Model, tea.Cmd) {
	at, host := "", m.opt.Host
	switch m.tab {
	case tabGit:
		if r, ok := m.selectedWorktree(); ok {
			at, host = r.wt.Path, r.host
		}
	case tabSessions:
		if s, ok := m.selectedSession(); ok {
			at, host = s.Cwd, s.Host
		}
	}
	return m.openNewAt(host, at, ""), nil
}

// openNewAt is the New session form on host, where's list open on at, with
// first as the first message to edit.
func (m Model) openNewAt(host, at, first string) Model {
	st := m.stateOf(host)
	switch why := m.refusal(host); {
	case why != "":
		m.sayError(why)
		return m
	case host == m.opt.Host && (m.conn == nil || m.lost):
		m.sayError("not sent, no connection")
		return m
	case len(st.Agents) == 0:
		m.sayError("no agent to start here: install claude, codex, opencode or cursor-agent")
		return m
	}
	f := &form{host: host, at: fieldWhere, agent: st.Agents[0], accts: st.Accounts, skipped: st.AccountsSkipped, last: st.LastAccount, first: first}
	// This console's last start first, else the service's, after a restart.
	if slices.Contains(st.Agents, m.lastAgent) {
		f.agent = m.lastAgent
	} else if slices.Contains(st.Agents, st.LastAgent) {
		f.agent = st.LastAgent
	}
	f.account = f.lastAccount()
	f.listOpen = true
	m.refreshWhere(f, at)
	if at != "" && filepath.Clean(m.whereSelectedIn(f).path()) != filepath.Clean(at) {
		f.extra = filepath.Clean(at) // not a known repo: the first row
		m.refreshWhere(f, at)
	}
	m.form, m.pending = f, nil
	return m
}

// openRename is r on a session: Rename, its name to edit.
func (m Model) openRename() (tea.Model, tea.Cmd) {
	s, ok := m.selectedSession()
	switch {
	case !ok:
		return m, nil
	case s.Pane == "":
		said := m.sayError(s.Name + " is outside tmux: nothing to rename")
		return m, said
	case m.refusal(s.Host) != "":
		said := m.sayError(m.refusal(s.Host))
		return m, said
	case s.Host == m.opt.Host && (m.conn == nil || m.lost):
		said := m.sayError("not sent, no connection")
		return m, said
	}
	name := s.Name
	if proto.CheckName(name) != nil {
		name = proto.NameOf(name)
	}
	m.form, m.pending = &form{host: s.Host, rename: true, pane: s.Pane, who: s.Name, name: name, named: true, at: fieldName}, nil
	return m, nil
}

// openSwitch is A on a session: Switch agent, on the session's own agent
// when it has another account to move to, else on the first other agent,
// continuing from the handover with no extras.
func (m Model) openSwitch() (tea.Model, tea.Cmd) {
	s, ok := m.selectedSession()
	switch {
	case !ok:
		return m, nil
	case s.Pane == "":
		said := m.sayError(s.Name + " is outside tmux: nothing to switch")
		return m, said
	case m.refusal(s.Host) != "":
		said := m.sayError(m.refusal(s.Host))
		return m, said
	case s.Host == m.opt.Host && (m.conn == nil || m.lost):
		said := m.sayError("not sent, no connection")
		return m, said
	}
	st := m.stateOf(s.Host)
	f := &form{host: s.Host, swap: true, pane: s.Pane, who: s.Name, from: s.Agent, where: cmp.Or(s.Work, s.Cwd), worktree: s.Work != "" && s.Work != s.Cwd, refused: s.WorkRefused, at: fieldAgent, accts: st.Accounts, skipped: st.AccountsSkipped, last: st.LastAccount, logins: st.Logins, on: "default"}
	if i := slices.IndexFunc(st.Logins, func(l state.Login) bool { return l.Agent == s.Agent && l.Dir != "" && l.Dir == s.AccountDir }); i >= 0 {
		f.on = st.Logins[i].Name
	}
	if f.moves() {
		f.setAgent(s.Agent)
	}
	for _, a := range st.Agents {
		if f.agent == "" && a != s.Agent {
			f.setAgent(a)
		}
	}
	if f.agent == "" {
		why := "no other agent to switch to here"
		if s.Agent == "claude" && len(st.Logins) > 0 {
			why += ", and no other account: add one under Machine › accounts"
		}
		said := m.sayError(why)
		return m, said
	}
	m.form, m.pending = f, nil
	return m, nil
}

// moves tells if the form offers the session's own agent: Claude Code, with
// another account to go on on.
func (f *form) moves() bool {
	return f.swap && f.from == "claude" && len(f.logins) > 0 && len(f.accountsOf("claude")) > 0
}

// isMove tells if the form moves the session: its own agent, on another
// account.
func (f *form) isMove() bool { return f.swap && f.agent == f.from }

// accountsOf are the accounts a switch can pick for agent: for the
// session's own, all but the one it runs on.
func (f *form) accountsOf(agent string) []string {
	if agent != f.from {
		return f.accts[agent]
	}
	return slices.DeleteFunc(slices.Clone(f.accts[agent]), func(a string) bool { return a == f.on })
}

// login is what the service says of the account the form shows.
func (f *form) login() (state.Login, bool) {
	i := slices.IndexFunc(f.logins, func(l state.Login) bool { return l.Agent == f.agent && l.Name == f.accountShown() })
	if i < 0 {
		return state.Login{}, false
	}
	return f.logins[i], true
}

// moveWhy is why the session cannot move to the account shown: "" when it
// can, or when only the service knows.
func (f *form) moveWhy() string {
	l, ok := f.login()
	switch {
	case !f.isMove() || !ok:
		return ""
	case l.Login == "":
		return l.Name + " is not signed in: sign in under Machine › accounts"
	case f.sameLogin(l):
		return "Same login as " + f.on + ". The limits are the same. Sign " + l.Name + " in to another login: Machine › Accounts."
	}
	return ""
}

// sameLogin tells if l is the login the session runs on: the service marks
// each later account of a login with the first.
func (f *form) sameLogin(l state.Login) bool {
	first := func(l state.Login) string { return cmp.Or(l.Same, l.Name) }
	return slices.ContainsFunc(f.logins, func(o state.Login) bool {
		return o.Agent == l.Agent && o.Name == f.on && first(o) == first(l)
	})
}

// moveAction is the plan of a move: the same conversation on the account
// the form shows.
func (m Model) moveAction(f form) *action {
	to := f.accountShown()
	sw := proto.SwitchAgent{Agent: f.agent, On: to, Account: to}
	a := &action{label: "move", destructive: true, rec: "switch:" + f.pane, host: f.host, tty: m.askedBy, paneAgent: f.agent,
		say: fmt.Sprintf("move %s to %s: the same conversation goes on in %s, then jump there", f.who, to, f.pane), done: "moved " + f.who + " to " + to}
	if i := slices.IndexFunc(m.snap.Sessions, func(s sample.Session) bool { return s.Host == m.formHostOf(&f) && s.Pane == f.pane }); i >= 0 {
		s := m.snap.Sessions[i]
		sw.ExpectedPID, sw.ExpectedStart = s.PID, s.Start
		a.again = m.againFor(s, "moves")
	}
	b, _ := json.Marshal(sw)
	sw.Anyway = true
	again, _ := json.Marshal(sw)
	a.text, a.againText = string(b), string(again)
	return a
}

// switchAction is the plan of a Switch agent form: it waits for a typed y,
// and a second one for a session that works or waits.
func (m Model) switchAction(f form) *action {
	// The folder the confirm names: the service refuses the switch when its
	// record names another by then.
	sw := proto.SwitchAgent{Agent: f.agent, ExpectedFolder: f.where}
	if !f.noTask {
		sw.Handoff = proto.Handoff(f.first)
	}
	in := func(s sample.Session) bool { return s.Host == m.formHostOf(&f) && s.Pane == f.pane }
	if i := slices.IndexFunc(m.snap.Sessions, in); i >= 0 {
		sw.ExpectedPID, sw.ExpectedStart = m.snap.Sessions[i].PID, m.snap.Sessions[i].Start
	}
	if len(f.accts[f.agent]) > 0 {
		// The account the confirm names: the service refuses the switch when
		// its last account is another by then, unless the builder picked it.
		sw.Account = f.accountShown()
		if f.account != f.lastAccount() {
			sw.On = sw.Account
		}
	}
	b, _ := json.Marshal(sw)
	sw.Anyway = true
	again, _ := json.Marshal(sw)
	// The service starts it on its last account: the confirm names it.
	on := ""
	if len(f.accts[f.agent]) > 0 {
		on = ", on " + f.accountShown()
	}
	where := f.where
	if f.worktree {
		where += " (its worktree)"
	}
	if f.refused != "" {
		where += "; " + f.refused
	}
	say := fmt.Sprintf("switch %s: %s → %s in %s, %s%s", f.who, f.from, f.agent, f.pane, where, on)
	if f.agent == "codex" {
		say += "; trust this workspace and enable workspace-write network access"
	}
	if f.noTask {
		say += ", then start it with no task" // its own line in the confirm
	}
	say += ", then jump there"
	a := &action{label: "switch", destructive: true, rec: "switch:" + f.pane, text: string(b), againText: string(again), say: say, done: "switched " + f.who + " to " + f.agent, paneAgent: f.agent, host: f.host, tty: m.askedBy}
	if i := slices.IndexFunc(m.snap.Sessions, in); i >= 0 {
		a.again = m.againFor(m.snap.Sessions[i], "switches")
	}
	return a
}

// refreshOf is the record refresh that runs in pane on host, before its
// switch.
func (m Model) refreshOf(host, pane string) (proto.Refresh, bool) {
	rs := m.stateOf(host).Refreshes
	if i := slices.IndexFunc(rs, func(r proto.Refresh) bool { return r.Pane == pane }); i >= 0 {
		return rs[i], true
	}
	return proto.Refresh{}, false
}

// recordWait is the record refresh the switch this console sent waits for.
func (m Model) recordWait() (proto.Refresh, bool) {
	if m.jumpAfter.act == "" {
		return proto.Refresh{}, false
	}
	return m.refreshOf(cmp.Or(m.jumpAfter.host, m.opt.Host), m.jumpAfter.pane)
}

func (m Model) waiting() bool {
	_, ok := m.recordWait()
	return ok
}

// switchNow ends the record wait of this console's switch: the switch
// goes ahead from the evidence. It sends once: the service refuses a
// second.
func (m *Model) switchNow() tea.Cmd {
	if m.jumpAfter.now {
		return nil
	}
	m.jumpAfter.now = true
	return m.sendTo(cmp.Or(m.jumpAfter.host, m.opt.Host), proto.Act{RecID: proto.SwitchNowPrefix + m.jumpAfter.pane})
}

type waitTickMsg struct{}

// waitTick starts the second ticks of the record wait's clock, while this
// console's switch waits and none run yet.
func (m *Model) waitTick() tea.Cmd {
	if m.waitTicking || !m.waiting() {
		return nil
	}
	m.waitTicking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return waitTickMsg{} })
}

// waitRows are the hair's row and the key line while this console's switch
// waits for the record: who writes it, for how long, and how to stop
// waiting. ok is false when it waits for nothing, or esc goes elsewhere.
func (m Model) waitRows(w int) (wait, keys string, spans []span, ok bool) {
	back := m.keys.main.Back
	r, waits := m.recordWait()
	if !waits || m.focus(keyPress(back.Keys()[0])) != layerMain {
		return "", "", nil, false
	}
	st := m.st
	d := max(m.now().Sub(r.Since), 0).Truncate(time.Second)
	clock := fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
	wait = fit(" "+st.accent.Render("◐ ")+st.text.Render(r.Agent+" writes its task record ")+st.muted.Render(clock), w)
	if m.jumpAfter.now {
		return wait, fit(" "+st.muted.Render("switching now"), w), nil, true
	}
	esc := keyWord(back, st.accent, st.muted, " switches now")
	return wait, fit(" "+esc, w), []span{{1, 1 + lipgloss.Width(esc), back.Keys()[0]}}, true
}

// fields are the form's fields, in Tab's order.
func (f *form) fields() []int {
	switch {
	case f.pick:
		return []int{fieldFolders}
	case f.rename:
		return []int{fieldName}
	case f.swap:
		out := []int{fieldAgent}
		if f.hasAccounts() {
			out = append(out, fieldAccount)
		}
		switch {
		case f.isMove():
		case f.noTask:
			out = append(out, fieldStart)
		default:
			out = append(out, fieldStart, fieldFirst)
		}
		return out
	}
	out := []int{fieldWhere, fieldBranch, fieldName, fieldAgent}
	if f.hasAccounts() {
		out = append(out, fieldAccount)
		if f.newAccount {
			out = append(out, fieldSetup)
		}
	}
	if !f.newAccount {
		out = append(out, fieldFirst) // a new account signs in first: no message
	}
	return out
}

// hasAccounts tells if the New session form shows the account field: the
// agent keeps accounts, and the service listed them.
func (f *form) hasAccounts() bool {
	if f.swap { // one account is no choice, unless it is where a move goes
		return len(f.logins) > 0 && (f.isMove() || len(f.accts[f.agent]) > 1)
	}
	if f.rename {
		return false
	}
	switch f.agent {
	case "claude", "codex", "cursor-agent", "cursor":
		return len(f.accts[f.agent]) > 0
	}
	return false
}

// accountChoices are what ←→ walks on the account field: the accounts, the
// default first, and the new one.
func (f *form) accountChoices() []string {
	if f.swap {
		return f.accountsOf(f.agent)
	}
	return append(slices.Clone(f.accts[f.agent]), newAccountChoice)
}

// accountShown is the account the field names: default for "".
func (f *form) accountShown() string {
	switch {
	case f.newAccount:
		return newAccountChoice
	case f.account == "":
		return "default"
	}
	return f.account
}

// pickAccount moves the account field by one choice, wrapping.
func (f *form) pickAccount(by int) {
	cs := f.accountChoices()
	i := slices.Index(cs, f.accountShown())
	if i < 0 {
		i = 0
	}
	c := cs[(i+by+len(cs))%len(cs)]
	f.account, f.newAccount = c, false
	switch c {
	case "default":
		f.account = ""
	case newAccountChoice:
		f.account, f.newAccount = "", true
		if f.setup == "" {
			f.setup = setups[0].id
		}
	}
}

// lastAccount is the account the field opens on for the agent: the one last
// started when it is still in the agent's list, else "" for default. It is
// never the new account.
func (f *form) lastAccount() string {
	a := f.last[f.agent]
	if a == "default" || !slices.Contains(f.accts[f.agent], a) {
		return ""
	}
	return a
}

// setAgent picks the agent; another one starts on the account last started
// for it, else on its default account.
func (f *form) setAgent(a string) {
	if a != f.agent {
		f.agent = a
		f.account, f.newAccount, f.setup = f.lastAccount(), false, ""
		if f.isMove() {
			f.firstMove()
		}
	}
}

// firstMove picks the first account the session can move to, else the first
// other one.
func (f *form) firstMove() {
	cs := f.accountChoices()
	if len(cs) == 0 {
		return
	}
	pick := func(name string) {
		if f.account = name; name == "default" {
			f.account = ""
		}
	}
	for _, c := range cs {
		if pick(c); f.moveWhy() == "" {
			return
		}
	}
	pick(cs[0])
}

func (f *form) text(field int) *string {
	switch field {
	case fieldWhere:
		return &f.where
	case fieldBranch:
		return &f.branch
	case fieldName:
		return &f.name
	case fieldFirst:
		if f.newAccount && !f.swap {
			return nil
		}
		return &f.first
	case fieldFolders:
		return &f.roots
	case fieldAccount:
		if f.newAccount {
			return &f.account
		}
	}
	return nil
}

// autoName is the name a new session takes when none is typed: the
// worktree's for a branch, else the directory's, as the service makes it.
func (f *form) autoName() string {
	where := f.where
	if f.cloning != "" { // the session starts in the clone
		where = f.cloning
	}
	base := filepath.Base(filepath.Clean(where))
	if where == "" {
		return ""
	}
	if f.branch != "" {
		return proto.NameOf(base + "-" + proto.NameOf(f.branch))
	}
	return proto.NameOf(base)
}

func (f *form) move(by int) {
	fs := f.fields()
	i := slices.Index(fs, f.at)
	f.at = fs[(i+by+len(fs))%len(fs)]
}

// moveTo is move, and back on where the list opens (onWhere).
func (m *Model) moveTo(f *form, by int) tea.Cmd {
	f.move(by)
	return m.onWhere(f)
}

// onWhere is the cursor come back to where, by key or tap: the list
// opens, on a git URL whose clone failed or stopped with a fresh plan
// asked.
func (m *Model) onWhere(f *form) tea.Cmd {
	if f.at != fieldWhere || f.cloning != "" { // no list while it clones
		return nil
	}
	m.openWhere(f)
	return m.planWhere(f)
}

func (m Model) formKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := *m.form
	m.form = &f
	fk := m.keys.form
	if f.at == fieldWhere && bkey.Matches(k, fk.Enter, fk.Next) && m.demoRefusesClone(&f) {
		m.form = nil
		said := m.sayError(m.opt.Demo)
		return m, said
	}
	if f.whereList() {
		f.err = ""
		if r := m.whereSelectedIn(&f); r.kind == rowClone && bkey.Matches(k, fk.Enter, fk.Next) {
			if r.repo.path == "" { // the plan is on its way, or asked for now
				f.pickOnPlan = true
				return m, m.planWhere(&f)
			}
			return m, m.startClone(&f, r)
		}
		if bkey.Matches(k, fk.Enter) && f.pickWhere() {
			return m, nil
		}
		if m.whereKey(&f, k) {
			f.top = scrollTop(f.top, f.sel, m.listHeight(), len(f.rows))
			return m, nil
		}
	}
	switch {
	case bkey.Matches(k, fk.Close):
		if f.cloning != "" { // the first esc stops the clone; the form stays
			return m, m.stopClone(&f)
		}
		m.form = nil // nothing is sent
		return m, nil
	case bkey.Matches(k, fk.Enter):
		return m.formEnter()
	case bkey.Matches(k, fk.Next, fk.Down):
		return m, m.moveTo(&f, 1)
	case bkey.Matches(k, fk.Prev, fk.Up):
		return m, m.moveTo(&f, -1)
	}
	f.err = ""
	if f.at == fieldAgent {
		agents := m.formAgents()
		if len(agents) == 0 {
			return m, nil
		}
		i := slices.Index(agents, f.agent)
		switch {
		case bkey.Matches(k, fk.Left):
			f.setAgent(agents[(i+len(agents)-1)%len(agents)])
		case bkey.Matches(k, fk.Right):
			f.setAgent(agents[(i+1)%len(agents)])
		}
		return m, nil
	}
	// On a new account's name, space is not a pick: only the arrows are.
	if f.at == fieldAccount && bkey.Matches(k, fk.Left, fk.Right) && (k.Text == "" || !f.newAccount) {
		by := 1
		if bkey.Matches(k, fk.Left) {
			by = -1
		}
		f.pickAccount(by)
		return m, nil
	}
	if f.at == fieldStart {
		if bkey.Matches(k, fk.Left, fk.Right) {
			f.noTask = !f.noTask
		}
		return m, nil
	}
	if f.at == fieldSetup {
		i := setupAt(f.setup)
		switch {
		case bkey.Matches(k, fk.Left):
			f.setup = setups[(i+len(setups)-1)%len(setups)].id
		case bkey.Matches(k, fk.Right):
			f.setup = setups[(i+1)%len(setups)].id
		}
		return m, nil
	}
	// Editing where stops the clone of the URL there.
	var stop tea.Cmd
	if f.at == fieldWhere && f.cloning != "" && (k.Text != "" || bkey.Matches(k, fk.Erase, fk.Left, fk.Right)) {
		stop = m.stopClone(&f)
	}
	// On where, space is text: only the arrows pick.
	if f.at == fieldWhere && k.Text == "" && bkey.Matches(k, fk.Left, fk.Right) {
		m.stepRepo(&f, bkey.Matches(k, fk.Right))
		f.top = scrollTop(f.top, f.sel, m.listHeight(), len(f.rows))
		return m, stop
	}
	switch {
	case bkey.Matches(k, fk.Erase):
		m.eraseField(&f)
	case k.Text != "" && len([]rune(m.fieldText(&f)+k.Text)) <= f.limit():
		m.typeField(&f, k.Text)
	}
	return m, tea.Batch(stop, m.planSoon(&f))
}

// fieldText is the text of the field the cursor is on.
func (m Model) fieldText(f *form) string {
	if t := f.text(f.at); t != nil {
		return *t
	}
	return ""
}

// typeField is text typed or pasted on the field the cursor is on, cut at
// its limit.
func (m Model) typeField(f *form, text string) {
	t := f.text(f.at)
	switch {
	case t == nil:
	case f.at == fieldWhere:
		m.typeWhere(f, text)
	default:
		*t = cutField(*t+text, f.limit())
		f.named = f.named || f.at == fieldName
	}
}

// eraseField is ⌫: on a pick in where, back to what was typed before it.
func (m Model) eraseField(f *form) {
	t := f.text(f.at)
	switch {
	case t == nil:
		return
	case f.at == fieldWhere && f.picked:
		f.where, f.picked, f.query = f.query, false, ""
	default:
		*t = trimLast(*t)
	}
	switch f.at {
	case fieldWhere:
		f.listOpen, f.pickOnPlan = true, false
		m.refreshWhere(f, "")
	case fieldName:
		f.named = f.name != ""
	}
}

// formPaste is a paste on the open form: its text goes in the field the
// cursor is on as typed, line breaks dropped and the ends trimmed.
func (m Model) formPaste(text string) (tea.Model, tea.Cmd) {
	f := *m.form
	m.form = &f
	text = strings.TrimSpace(strings.NewReplacer("\r\n", "", "\n", "", "\r", "").Replace(text))
	if text == "" || f.text(f.at) == nil {
		return m, nil
	}
	f.err = ""
	var stop tea.Cmd
	if f.at == fieldWhere {
		stop = m.stopClone(&f)
	}
	m.typeField(&f, text)
	return m, tea.Batch(stop, m.planWhere(&f))
}

// formAgents are the agents the form picks from: Switch agent leaves out
// the one the session runs.
func (m Model) formAgents() []string {
	agents := m.stateOf(m.formHost()).Agents
	if !m.form.swap {
		return agents
	}
	var out []string
	for _, a := range agents {
		if a != m.form.from || m.form.moves() {
			out = append(out, a)
		}
	}
	return out
}

// demoRefusesClone: on the demo host, where holds a git URL. A phone clones
// nothing, and any row under the URL is a clone's.
func (m Model) demoRefusesClone(f *form) bool {
	if m.opt.Demo == "" {
		return false
	}
	_, clones := cloneOf(strings.TrimSpace(f.filter()))
	return clones
}

// formEnter sends the form: a refusal stays in it, where it can be fixed.
func (m Model) formEnter() (tea.Model, tea.Cmd) {
	f := *m.form
	m.form = &f
	if why := m.refusal(m.formHostOf(&f)); why != "" {
		f.err = why
		return m, nil
	}
	if m.formHostOf(&f) == m.opt.Host && (m.conn == nil || m.lost) {
		f.err = "not sent, no connection"
		return m, nil
	}
	if f.swap {
		return m.swapEnter(f)
	}
	if f.pick {
		roots, err := splitFolders(f.roots)
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		if len(roots) == 0 {
			f.err = "which folders? ~ is your home"
			return m, nil
		}
		cmd := m.send(proto.Act{RecID: "scan:yes", Confirm: "y", Text: strings.Join(roots, "\n")})
		f.act, f.err = fmt.Sprintf("a%d", m.acts), ""
		return m, cmd
	}
	name := strings.TrimSpace(f.name)
	if f.rename || f.named {
		if err := proto.CheckName(name); err != nil {
			f.err, f.at = err.Error(), fieldName
			return m, nil
		}
	}
	var cmd tea.Cmd
	if f.rename {
		var id string
		host := m.formHostOf(&f)
		id, cmd = m.sendToID(host, proto.Act{RecID: "rename:" + f.pane, Confirm: "y", Text: name})
		if s, ok := m.sessionAt(host, f.pane); ok {
			m.expect(id, actRename, s, name, false)
		}
		m = m.pairActed(action{rec: "rename:" + f.pane, host: f.host})
	} else {
		if strings.TrimSpace(f.where) == "" {
			f.err = "where does it start? type a path"
			if len(m.formRepos()) > 0 {
				f.err = "where does it start? a path, or " + m.keys.form.Left.Help().Key + " for a repository"
			}
			m.openWhere(&f)
			return m, nil
		}
		n := f.newSession(strings.TrimSpace(f.where))
		if n.NewAccount {
			if err := checkAccountName(f.account); err != nil {
				f.err, f.at = "name the new account: "+err.Error(), fieldAccount
				return m, nil
			}
		}
		if f.cloning != "" { // it starts when the clone is done
			f.startWhenDone, f.startAs, f.err = true, n, ""
			return m, nil
		}
		if _, ok := cloneOf(f.where); ok && !f.picked && m.clonesIn(&f) {
			// A URL that is not cloned: back to its rows, where ⏎ clones.
			m.openWhere(&f)
			return m, m.planWhere(&f)
		}
		cmd := m.startNew(&f, n)
		return m, cmd
	}
	f.act, f.err = fmt.Sprintf("a%d", m.acts), ""
	return m, cmd
}

// newSession is the New session form's new:session, in where.
func (f *form) newSession(where string) proto.NewSession {
	n := proto.NewSession{Where: where, Branch: strings.TrimSpace(f.branch), Agent: f.agent, First: strings.TrimSpace(f.first)}
	n.Cloned = f.cloned != "" && filepath.Clean(where) == filepath.Clean(f.cloned)
	if f.named {
		n.Name = strings.TrimSpace(f.name)
	}
	switch {
	case f.hasAccounts() && f.newAccount:
		n.Account, n.NewAccount, n.Setup, n.First = f.account, true, f.setup, "" // it signs in in the session first
	case f.hasAccounts():
		// The account is always named, default too: the service
		// remembers only a start that names its account.
		n.Account = f.accountShown()
	}
	return n
}

// startNew starts n, f's new session; one on a new account waits for its
// typed y first.
func (m *Model) startNew(f *form, n proto.NewSession) tea.Cmd {
	if n.NewAccount {
		sess := strings.TrimSpace(f.name)
		if !f.named {
			sess = f.autoName()
		}
		m.form, m.pending = nil, m.startAction(n, sess)
		m.pending.host = f.host
		return nil
	}
	if n.Account != "" && n.Account != "default" {
		m.say(fmt.Sprintf("start %s in %s on %s", n.Agent, tilde(n.Where), n.Account))
	}
	return m.sendNew(f, n)
}

// sendNew sends n as f's act.
func (m *Model) sendNew(f *form, n proto.NewSession) tea.Cmd {
	b, _ := json.Marshal(n)
	cmd := m.sendTo(m.formHostOf(f), proto.Act{RecID: "new:session", Confirm: "y", Text: string(b)})
	f.act, f.err = fmt.Sprintf("a%d", m.acts), ""
	return cmd
}

// The clone in the form (#176): a git URL in where asks the service for a
// plan; ⏎ on its clone row starts the clone, and the builder fills the
// rest while it runs.

// cloneList tells if where's list holds the rows of a git URL.
func (f *form) cloneList() bool {
	_, ok := cloneOf(f.filter())
	return ok
}

// planWhere asks the service where a clone of the git URL in where goes,
// once for each text.
func (m *Model) planWhere(f *form) tea.Cmd {
	q := strings.TrimSpace(f.filter())
	if _, ok := cloneOf(q); f.at != fieldWhere || !ok || q == f.planFor || !m.clonesIn(f) {
		return nil
	}
	f.plan, f.planErr, f.planFor = nil, "", q
	cmd := m.send(proto.Act{RecID: "clone:plan", Text: q})
	f.planAct = fmt.Sprintf("a%d", m.acts)
	return cmd
}

// planTickMsg is a typed git URL that has stood still for planWait: the
// plan is asked for text if it is still the text in where.
type planTickMsg struct{ text string }

// planWait is how long typed text stands still before its plan is asked for:
// a URL typed by hand is not planned for each key.
const planWait = 250 * time.Millisecond

// planSoon is planWhere for typed text: it waits until the text has stood
// still for planWait. A paste and ⏎ plan at once.
func (m *Model) planSoon(f *form) tea.Cmd {
	q := strings.TrimSpace(f.filter())
	if _, ok := cloneOf(q); f.at != fieldWhere || !ok || q == f.planFor {
		return nil
	}
	return tea.Tick(planWait, func(time.Time) tea.Msg { return planTickMsg{q} })
}

// planTick plans the text of a tick that is still the text in where.
func (m Model) planTick(msg planTickMsg) (tea.Model, tea.Cmd) {
	if m.form == nil || strings.TrimSpace(m.form.filter()) != msg.text {
		return m, nil
	}
	f := *m.form
	m.form = &f
	return m, m.planWhere(&f)
}

// startClone is ⏎ or tab on a clone row: the clone starts in the service,
// where keeps the URL and the cursor goes to branch. Nothing while the
// plan is on its way.
func (m *Model) startClone(f *form, r whereRow) tea.Cmd {
	if r.kind != rowClone || r.repo.path == "" || f.plan == nil {
		return nil
	}
	token := startToken()
	b, _ := json.Marshal(proto.CloneStart{URL: f.plan.URL, Target: r.repo.path, Token: token})
	cmd := m.send(proto.Act{RecID: "clone:start", Text: string(b)})
	f.startAct, f.cloning, f.startWhenDone, f.err = fmt.Sprintf("a%d", m.acts), r.repo.path, false, ""
	f.token = token
	f.cloneID, f.seen = 0, false
	f.listOpen, f.at = false, fieldBranch
	return cmd
}

// startToken is a fresh token for a clone:start.
func startToken() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails
	return fmt.Sprintf("%x", b)
}

// stopClone stops the clone f started: the form forgets it and the
// service deletes its partial folder. The next ⏎ asks for a fresh plan.
func (m *Model) stopClone(f *form) tea.Cmd {
	target := f.cloning
	if target == "" {
		return nil
	}
	if f.startAct != "" { // a stop now could come before the start: it stops when the start lands
		m.stopAfter = append(slices.Clone(m.stopAfter), cloneStop{act: f.startAct, target: target, token: f.token})
		f.forgetClone("")
		return nil
	}
	id := f.cloneID
	f.forgetClone("")
	return m.sendStop(target, id)
}

// sendStop sends clone:stop for the clone id into target, kept until
// its answer comes: a stop the connection lost goes again. Its answer
// says nothing, the builder has moved on, but for a clone that was done
// by then: where it is.
func (m *Model) sendStop(target string, id int64) tea.Cmd {
	b, _ := json.Marshal(proto.CloneStop{Target: target, ID: id})
	cmd := m.send(proto.Act{RecID: "clone:stop", Text: string(b)})
	m.stopQuiet = append(slices.Clone(m.stopQuiet), cloneStop{act: fmt.Sprintf("a%d", m.acts), target: target, id: id})
	return cmd
}

// stopResult takes the answer to a start that esc came before, or to a
// stop: they live on past the form, which may have closed.
func (m Model) stopResult(r proto.Result) (Model, tea.Cmd, bool) {
	id := r.ActID
	if i := slices.IndexFunc(m.stopQuiet, func(s cloneStop) bool { return s.act == id }); i >= 0 {
		m.stopQuiet = slices.Delete(slices.Clone(m.stopQuiet), i, i+1)
		if r.Note != "" { // the clone was done: its folder is there
			m.say(tilde(r.Note))
		}
		return m, nil, true
	}
	i := slices.IndexFunc(m.stopAfter, func(s cloneStop) bool { return s.act == id })
	if i < 0 {
		return m, nil, false
	}
	target := m.stopAfter[i].target
	m.stopAfter = slices.Delete(slices.Clone(m.stopAfter), i, i+1)
	if r.Err != "" { // it did not start: nothing to stop
		return m, nil, true
	}
	return m, m.sendStop(target, r.CloneID), true
}

// cloneAgain is the first snapshot after a lost connection, for the
// clone acts whose answers went with it: a plan is asked again; a start
// is the clone the snapshot lists there, else it never started; a clone
// never listed and gone now is not waited for; a stop with no answer goes
// again; and the stops that waited for a start go to the clone listed.
// A clone listed is a start's only when it carries that start's token:
// another console may have started one into the same folder.
func (m *Model) cloneAgain() tea.Cmd {
	var cmds []tea.Cmd
	stops := m.stopQuiet
	for _, s := range m.stopAfter {
		if c, ok := m.cloneFor(s.target); ok && c.Err == "" && ownStart(c, s.token) {
			stops = append(slices.Clone(stops), cloneStop{target: s.target, id: c.ID})
		}
	}
	m.stopAfter, m.stopQuiet = nil, nil
	for _, s := range stops {
		if s.id == 0 { // a bare stop would stop whatever runs there
			continue
		}
		cmds = append(cmds, m.sendStop(s.target, s.id))
	}
	if m.form == nil {
		return tea.Batch(cmds...)
	}
	f := *m.form
	m.form = &f
	if f.planAct != "" {
		f.planAct, f.planFor, f.pickOnPlan = "", "", false
		cmds = append(cmds, m.planWhere(&f))
	}
	c, ok := m.cloneFor(f.cloning)
	switch {
	case f.cloning == "":
	case f.startAct != "" && ok && c.Err == "" && ownStart(c, f.token): // a failed one may be the last try's
		f.startAct, f.cloneID = "", c.ID
	case f.startAct != "":
		f.forgetClone("the clone's start got no answer: " + m.keys.form.Enter.Help().Key + " tries again")
	case !f.seen && (!ok || c.ID != f.cloneID):
		f.forgetClone("the clone of " + f.cloneRepo() + " stopped before it was done")
	}
	return tea.Batch(cmds...)
}

// ownStart tells if c is the clone of the start whose token is token.
func ownStart(c proto.Clone, token string) bool {
	return token != "" && c.Token == token
}

// forgetClone drops the form's clone and its plan, err the form's error:
// a clone that failed or stopped is planned afresh.
func (f *form) forgetClone(err string) {
	if err != "" {
		f.err = err
	}
	f.cloning, f.startWhenDone, f.plan, f.planFor = "", false, nil, ""
	f.startAct, f.cloneID, f.seen, f.token = "", 0, false, ""
}

// formClone is the service's clone of the form, while it runs; false
// while its start is on its way.
func (m Model) formClone(f *form) (proto.Clone, bool) {
	if f.startAct != "" {
		return proto.Clone{}, false
	}
	c, ok := m.cloneFor(f.cloning)
	return c, ok && c.ID == f.cloneID && c.Err == "" && !c.Done
}

// cloneRepo is the o/r the form clones.
func (f *form) cloneRepo() string {
	if f.plan != nil {
		return f.plan.Repo
	}
	r, _ := cloneOf(f.where)
	return r.Slug()
}

// cloneFor is the service's clone into target.
func (m Model) cloneFor(target string) (proto.Clone, bool) {
	target = filepath.Clean(target)
	i := slices.IndexFunc(m.clones, func(c proto.Clone) bool { return filepath.Clean(c.Target) == target })
	if i < 0 {
		return proto.Clone{}, false
	}
	return m.clones[i], true
}

// cloneNews is what a snapshot says of the form's clone: a failure is the
// form's error; done, its folder is where, and a session that waited for
// it starts there.
func (m *Model) cloneNews() tea.Cmd {
	f := *m.form
	m.form = &f
	if f.startAct != "" {
		return nil // no id yet
	}
	// Only a record with the clone's id counts: snapshots are not ordered
	// against the start's answer, and one built before the service took
	// the start may list an earlier try in this folder, or none.
	c, ok := m.cloneFor(f.cloning)
	switch ok = ok && c.ID == f.cloneID; {
	case !ok && !f.seen:
		return nil
	case !ok: // the service restarted, or the console was away past the minute
		f.forgetClone("the clone of " + f.cloneRepo() + " stopped before it was done")
		return nil
	case c.Err != "":
		f.forgetClone(c.Err)
		return nil
	case !c.Done:
		f.seen = true
		return nil
	}
	f.where, f.picked, f.query, f.planFor, f.cloning = f.cloning, true, "", "", ""
	f.cloned = f.where
	if !f.startWhenDone {
		return nil
	}
	f.startWhenDone = false
	n := f.startAs
	n.Where, n.Cloned = f.where, true
	return m.startNew(&f, n)
}

// cloneText is where's line while the clone runs, in w columns: how far
// it is, and that the session starts when it is done.
func (m Model) cloneText(f *form, w int) string {
	repo := f.cloneRepo()
	pct := ""
	if c, ok := m.formClone(f); ok {
		repo = cmp.Or(c.Repo, repo)
		if c.Pct >= 0 {
			pct = fmt.Sprintf(" %d%%", c.Pct)
		}
	}
	line := "cloning " + repo + "…" + pct
	if f.startWhenDone {
		const after = "starts when the clone is done"
		for _, l := range []string{line + " · " + after, strings.TrimSpace(pct) + " · " + after, after} {
			if lipgloss.Width(l) <= w && !strings.HasPrefix(l, " ") {
				return l
			}
		}
		line = after
	}
	return fit(line, w)
}

// startAction is the plan of a start on a new account: it waits for a typed
// y, the service's confirmed act. The account is made first and signs in in
// the session, sess.
func (m Model) startAction(n proto.NewSession, sess string) *action {
	b, _ := json.Marshal(n)
	say := fmt.Sprintf("new %s account %q, %s: sign in in the session", n.Agent, n.Account, setups[setupAt(n.Setup)].label)
	return &action{label: "start", destructive: true, rec: "new:session", text: string(b), say: say, agent: n.Agent,
		done: "started " + sess + ": sign in in " + sess}
}

// setupAt is the index in setups of the setup id, 0 (like default) if none.
func setupAt(id string) int {
	return max(slices.IndexFunc(setups[:], func(x struct{ id, label, help string }) bool { return x.id == id }), 0)
}

// swapEnter turns the Switch agent form into its plan, checked as the
// service checks it.
func (m Model) swapEnter(f form) (tea.Model, tea.Cmd) {
	if f.agent == "" {
		m.form.err, m.form.at = "which agent? "+m.keys.form.Left.Help().Key+" picks one", fieldAgent
		return m, nil
	}
	if f.isMove() {
		if m.form.err = f.moveWhy(); m.form.err == "" {
			m.form, m.pending = nil, m.moveAction(f)
		}
		return m, nil
	}
	if !f.noTask {
		if err := proto.CheckExtra(f.first); err != nil {
			m.form.err, m.form.at = err.Error(), fieldFirst
			return m, nil
		}
	}
	m.form, m.pending = nil, m.switchAction(f)
	return m, nil
}

// formResult takes the result of the form's act: it closes when the act
// went through, and a refusal stays in it.
func (m Model) formResult(r proto.Result) (Model, tea.Cmd, bool) {
	if m, cmd, ok := m.stopResult(r); ok {
		return m, cmd, true
	}
	if m.form != nil && r.ActID != "" && (r.ActID == m.form.planAct || r.ActID == m.form.startAct) {
		m, cmd := m.cloneResult(r)
		return m, cmd, true
	}
	if m.form == nil || m.form.act != r.ActID {
		return m, nil, false
	}
	f := *m.form
	m.form = &f
	f.act = ""
	// A start with notes on what its account shared or skipped ran all
	// the same.
	notes, ran := proto.StartNotes(r)
	if !f.rename && ran {
		r.Skipped = nil
	}
	switch {
	case r.Err != "":
		f.err = r.Err // the folders typed stay, to fix
		return m, nil, true
	case f.pick: // as the box's yes: the reply says how it went
		m = m.closeScan()
		roots, _ := splitFolders(f.roots)
		m.say(m.scanFlash(r, showFolders(roots)))
	case len(r.Skipped) > 0 && f.rename && strings.HasSuffix(r.Skipped[0], "renames when it rests"):
		m.sayError(r.Skipped[0])
	case len(r.Skipped) > 0:
		f.err = strings.Join(r.Skipped, "; ")
		return m, nil, true
	case f.rename:
		m.say("renamed " + f.who + " to " + strings.TrimSpace(f.name))
	default:
		name := strings.TrimSpace(f.name)
		if !f.named {
			name = f.autoName()
		}
		said := "started " + name + ": it shows on the board in a few seconds"
		if r.Note != "" { // what its where came to
			said = tilde(r.Note) + " · " + said
		}
		if len(notes) > 0 {
			said += "; " + strings.Join(notes, "; ")
		}
		m.say(said)
		m.lastAgent = f.agent
	}
	m.form = nil
	return m, nil, true
}

// cloneResult takes the result of a clone act of the form: the plan
// fills where's rows, and a ⏎ that came before it goes now; a clone that
// does not start or stop says why.
func (m Model) cloneResult(r proto.Result) (Model, tea.Cmd) {
	f := *m.form
	m.form = &f
	switch r.ActID {
	case f.startAct:
		f.startAct = ""
		if r.Err != "" {
			f.forgetClone(r.Err)
		} else {
			f.cloneID = r.CloneID
			// A snapshot may have said it is done before this answer: read it now.
			return m, m.cloneNews()
		}
		return m, nil
	}
	f.planAct, f.plan, f.planErr = "", r.Clone, r.Err
	if f.planErr != "" && m.opt.Demo != "" { // no words about a config a phone has not got
		f.planErr = m.opt.Demo
	}
	if f.plan == nil && f.planErr == "" {
		f.planErr = "no plan for this git URL"
	}
	pick := f.pickOnPlan
	f.pickOnPlan = false
	if !f.whereList() {
		return m, nil
	}
	was := m.whereSelectedIn(&f)
	m.refreshWhere(&f, was.path())
	if was.kind == rowClone { // the clone row was selected: the plan's first row is
		if i := slices.IndexFunc(f.rows, func(r whereRow) bool { return r.kind == rowHave || r.kind == rowClone }); i >= 0 {
			f.sel = i
		}
	}
	if !pick || f.planErr != "" {
		return m, nil
	}
	if sel := m.whereSelectedIn(&f); sel.kind == rowClone {
		return m, m.startClone(&f, sel)
	}
	f.pickWhere()
	return m, nil
}

// formBox is the form's lines in bw columns, the key a tap on each line
// presses, the footer's key spans, and the agent chips' line with the
// agent a tap on each chip picks.
func (m Model) formBox(bw int) (box, press []string, spans []span, agentsAt int, agents []span) {
	st, f := m.st, m.form
	iw := bw - 4
	var lines []string
	press = []string{""} // the box's top edge
	add := func(p string, l ...string) {
		for _, x := range l {
			lines, press = append(lines, x), append(press, p)
		}
	}
	field := func(id int, value, placeholder string) {
		label := fmt.Sprintf("%-7s", formLabels[id])
		if f.swap && id == fieldFirst {
			label = fmt.Sprintf("%-7s", "extra")
		}
		lead := st.faint.Render(label) + "  "
		if f.at == id {
			lead = st.muted.Render(label) + st.accent.Render("› ")
		}
		room := iw - 9
		shown := tilde(value)
		if w := lipgloss.Width(shown); w > room-1 {
			r := []rune(shown)
			shown = "…" + string(r[len(r)-min(max(room-2, 0), len(r)):])
		}
		body := st.text.Render(shown)
		switch {
		case id == fieldWhere && f.cloning != "":
			body = st.muted.Render(m.cloneText(f, room-1))
		case value == "":
			body = st.faint.Render(fit(placeholder, room-1))
		}
		if f.at == id {
			body += st.accent.Render("▏")
		}
		add(fmt.Sprintf("field:%d", id), lead+body)
	}
	title := st.accent.Bold(true).Render("New session")
	switch {
	case f.swap:
		title = st.accent.Bold(true).Render("Switch agent of " + f.who)
		agentsAt = len(press)
		line, chips := m.agentChips(iw)
		add(fmt.Sprintf("field:%d", fieldAgent), line)
		agents = chips
		if f.hasAccounts() {
			m.accountLines(iw, field, add)
			m.loginLines(iw, add)
		}
		if f.isMove() {
			break
		}
		line, _ = m.startChips(iw)
		add(fmt.Sprintf("field:%d", fieldStart), line)
		if !f.noTask {
			field(fieldFirst, f.first, "blank: just continue")
		}
	case f.pick:
		title = st.accent.Bold(true).Render("Find repositories in these folders")
		field(fieldFolders, f.roots, "~ is your home")
		add("", "", st.faint.Render(fit(`a space between folders; "~/My Work" keeps its space`, iw)))
	case f.rename:
		title = st.accent.Bold(true).Render("Rename " + f.who)
		field(fieldName, f.name, "")
		add("", "", st.faint.Render(fit("tmux and the agent take this name", iw)))
	case f.whereList():
		field(fieldWhere, f.where, "a repo, a path, or a git URL")
		add("", "")
		rows, keys := m.whereLines(iw)
		for i, l := range rows {
			add(keys[i], l)
		}
		add("", "", m.thenLine(iw))
	default:
		hint := "a path"
		if len(m.formRepos()) > 0 {
			hint = "a path, or " + m.keys.form.Left.Help().Key + " for a repository"
		}
		field(fieldWhere, f.where, hint)
		field(fieldBranch, f.branch, "blank: no new worktree")
		name := f.name
		if !f.named {
			name = ""
		}
		field(fieldName, name, f.autoName())
		agentsAt = len(press)
		line, chips := m.agentChips(iw)
		add(fmt.Sprintf("field:%d", fieldAgent), line)
		agents = chips
		if f.hasAccounts() {
			m.accountLines(iw, field, add)
		}
		if f.newAccount {
			field(fieldFirst, "", "after sign-in")
		} else {
			field(fieldFirst, f.first, "blank: it waits for your first prompt")
		}
	}
	if !f.rename && !f.pick {
		if f.agent == "codex" {
			for _, l := range wrapPlain("Codex: trust this workspace; workspace-write network on", iw) {
				add("", st.muted.Render(l)) // whole on a phone: it is a permission
			}
		}
	}
	if f.act != "" {
		add("", "", st.muted.Render("starting…"))
	}
	if f.err != "" {
		add("", "")
		for _, l := range wrapPlain(f.err, iw-2) {
			add("", st.warn.Render("! ")+st.text.Render(l))
		}
	}
	box, spans = boxFrame(st.hair, title, lines, m.formFoot(bw), bw)
	press = append(press, "") // the box's bottom edge: its footer keys are spans
	return box, press, spans, agentsAt, agents
}

// accountLines are the account field, and for a new account its name's
// reason when refused and the setup row with a line of help.
func (m Model) accountLines(iw int, field func(int, string, string), add func(string, ...string)) {
	st, f := m.st, m.form
	room := iw - 9
	lead := func(id int) string {
		label := fmt.Sprintf("%-7s", formLabels[id])
		if f.at == id {
			return st.muted.Render(label) + st.accent.Render("› ")
		}
		return st.faint.Render(label) + "  "
	}
	// choose is ‹ the one chosen › and the others, as many as fit.
	choose := func(chosen string, others []string) string {
		out := st.accent.Render("‹ " + chosen + " ›")
		if rest := strings.Join(others, " · "); rest != "" && lipgloss.Width(out)+2+lipgloss.Width(rest) <= room {
			out += "  " + st.faint.Render(rest)
		}
		return out
	}
	notListed := func() {
		if why := notListedLine(f.skipped[f.agent]); why != "" {
			add("", st.faint.Render(strings.Repeat(" ", 9)+fit(why, room)))
		}
	}
	if f.newAccount {
		field(fieldAccount, f.account, "a name, up to 10")
		notListed()
		if f.account != "" && checkAccountName(f.account) != nil {
			add("", st.faint.Render(strings.Repeat(" ", 9))+st.warn.Render(fit(accountNameWhy, room)))
		}
		labels := make([]string, len(setups))
		for i, x := range setups {
			labels[i] = x.label
		}
		i := setupAt(f.setup)
		add(fmt.Sprintf("field:%d", fieldSetup), lead(fieldSetup)+choose(labels[i], slices.Delete(slices.Clone(labels), i, i+1)))
		for _, l := range wrapPlain(setups[i].label+": "+setups[i].help, room) {
			add(fmt.Sprintf("field:%d", fieldSetup), strings.Repeat(" ", 9)+st.faint.Render(l))
		}
		return
	}
	add(fmt.Sprintf("field:%d", fieldAccount), lead(fieldAccount)+choose(f.accountShown(), f.accountChoices()))
	notListed()
}

// loginLines are, under a switch's account, the login it holds with its
// last usage, and what a move to it does or why it cannot.
func (m Model) loginLines(iw int, add func(string, ...string)) {
	st, f := m.st, m.form
	indent := strings.Repeat(" ", 9)
	if l, ok := f.login(); ok && l.Login != "" {
		words := l.Login
		for _, u := range (limits.Account{Windows: l.Windows}).Uses(m.now()) {
			words += fmt.Sprintf("  %s %.0f%%", u.Name, u.Pct)
		}
		add("", indent+st.muted.Render(ansi.Truncate(words, iw-9, "…")))
	}
	if !f.isMove() {
		return
	}
	ink, say := st.faint, "the same conversation goes on there"
	if why := f.moveWhy(); why != "" {
		ink, say = st.warn, why
	}
	for _, x := range wrapPlain(say, iw-9) {
		add("", indent+ink.Render(x))
	}
}

// notListedLine names the folders the account list left out, and why:
// "not listed: A, b_ (why)" when they share the reason, else each with its
// own; three named, then how many more. A skip of the agent's accounts
// folder itself (a child of the accounts root) says it was not read. "" when
// none.
func notListedLine(skips []accounts.Skip) string {
	if len(skips) == 0 {
		return ""
	}
	if s := skips[0]; filepath.Base(filepath.Dir(s.Path)) == "accounts" {
		return "accounts not read: " + s.Why
	}
	shared := !slices.ContainsFunc(skips, func(s accounts.Skip) bool { return s.Why != skips[0].Why })
	var names []string
	for i, s := range skips {
		if i == 3 {
			names = append(names, fmt.Sprintf("and %d more", len(skips)-3))
			break
		}
		n := filepath.Base(s.Path)
		if !shared {
			n += " (" + s.Why + ")"
		}
		names = append(names, n)
	}
	line := "not listed: " + strings.Join(names, ", ")
	if shared {
		line += " (" + skips[0].Why + ")"
	}
	return line
}

// agentChips is the agent chips, the one chosen filled, with the span of
// each a tap picks.
func (m Model) agentChips(iw int) (string, []span) {
	st, f := m.st, m.form
	label := fmt.Sprintf("%-7s", formLabels[fieldAgent])
	line := st.faint.Render(label) + "  "
	if f.at == fieldAgent {
		line = st.muted.Render(label) + st.accent.Render("› ")
	}
	x := 9
	var spans []span
	for i, a := range m.formAgents() {
		if i > 0 {
			line += "  "
			x += 2
		}
		chip, style := "○ "+a, st.muted
		if a == f.agent {
			chip, style = "● "+a, st.accent
		}
		if x+lipgloss.Width(chip) > iw {
			break
		}
		line += style.Render(chip)
		spans = append(spans, span{x + 2, x + 2 + lipgloss.Width(chip), a}) // + the box's "│ "
		x += lipgloss.Width(chip)
	}
	return line, spans
}

// startChips is the start line of Switch agent, each start where it always
// is, and the start a tap on each chip picks.
func (m Model) startChips(iw int) (string, []span) {
	st, f := m.st, m.form
	label := fmt.Sprintf("%-7s", formLabels[fieldStart])
	line := st.faint.Render(label) + "  "
	if f.at == fieldStart {
		line = st.muted.Render(label) + st.accent.Render("› ")
	}
	x := 9
	var spans []span
	for i, s := range switchStarts {
		chip, style := "○ "+s, st.muted
		if (s == startNoTask) == f.noTask {
			chip, style = "● "+s, st.accent
		}
		gap := 0
		if i > 0 {
			gap = 2
		}
		if x+gap+lipgloss.Width(chip) > iw {
			break
		}
		line += strings.Repeat(" ", gap)
		x += gap
		line += style.Render(chip)
		spans = append(spans, span{x + 2, x + 2 + lipgloss.Width(chip), s}) // + the box's "│ "
		x += lipgloss.Width(chip)
	}
	return line, spans
}

func (m Model) formFoot(bw int) []footPart {
	st := m.st
	fk, sep := m.keys.form, " ─ "
	switch {
	case m.form.whereList():
		return m.listFoot(bw)
	case m.form.pick:
		return []footPart{st.footFor(fk.Enter, "find", sep), st.footFor(fk.Close, "", sep)}
	case m.form.rename:
		return []footPart{st.footFor(fk.Enter, "rename", sep), st.footFor(fk.Close, "", sep)}
	case m.form.swap:
		return []footPart{st.footFor(fk.Enter, "plan", sep), st.footFor(fk.Next, "", sep), st.footFor(fk.Close, "", sep)}
	}
	return []footPart{st.footFor(fk.Enter, "", sep), st.footFor(fk.Next, "", sep), st.footFor(fk.Close, "", sep)}
}

func (m Model) overlayForm(sc *drawn, w int) {
	if m.sideActive() {
		m.formInChat(sc, w)
		return
	}
	phone := m.layoutAt(w) == Narrow || m.upright()
	bw := min(w, 72)
	if !phone {
		bw = min(62, w-8)
	}
	box, press, spans, agentsAt, agents := m.formBox(bw)
	m.overlayBox(sc, w, bw, phone, box, press, spans)
	sc.formAgentsAt, sc.formAgents = sc.boxAt+agentsAt, agents
}

// tapForm: a tap on a field puts the cursor there, one on an agent or start
// chip picks it, one on a key of the footer presses it.
func (m Model) tapForm(ms tea.Mouse, sc drawn) (tea.Model, tea.Cmd) {
	i, dx := ms.Y-sc.boxAt, ms.X-sc.boxX
	if i < 0 || i >= len(sc.boxRows) || dx < 0 || dx >= sc.boxW {
		return m, nil
	}
	f := *m.form
	if ms.Y == sc.formAgentsAt {
		if c, ok := spanAt(sc.formAgents, dx); ok {
			f.setAgent(c.press)
			f.at = fieldAgent
			m.form = &f
			return m, nil
		}
	}
	if i == len(sc.boxRows)-1 {
		if s, ok := spanAt(sc.boxKeys, dx); ok {
			return m.formKey(keyPress(s.press))
		}
		return m, nil
	}
	var id int
	if _, err := fmt.Sscanf(sc.boxRows[i], "row:%d", &id); err == nil && f.whereList() && id < len(f.rows) && f.rows[id].kind != rowLabel {
		if m.demoRefusesClone(&f) {
			m.form = nil
			m.sayError(m.opt.Demo)
			return m, nil
		}
		m.form = &f
		if f.sel = id; f.rows[id].kind == rowClone {
			f.pickOnPlan = f.rows[id].repo.path == ""
			return m, m.startClone(&f, f.rows[id])
		}
		if !f.pickWhere() {
			f.top = scrollTop(f.top, f.sel, m.listHeight(), len(f.rows))
		}
		return m, nil
	}
	if _, err := fmt.Sscanf(sc.boxRows[i], "field:%d", &id); err == nil {
		m.form = &f
		if _, starts := m.startChips(sc.boxW - 4); id == fieldStart {
			if c, ok := spanAt(starts, dx); ok { // a tap on the label only moves the cursor
				f.noTask = c.press == startNoTask
			}
		}
		if f.at = id; !f.listOpen {
			cmd := m.onWhere(&f)
			return m, cmd
		}
	}
	return m, nil
}

// killAction is x on a session: kill-pane, then a TERM for an agent that
// outlived it. One that works or waits asks for a second y.
func (m Model) killAction(s sample.Session) *action {
	if s.Pane == "" {
		return nil
	}
	if sv, _ := sample.SplitPane(s.Pane); sv != "" && sv == m.stateOf(s.Host).StokerServer {
		return nil // the stoker's own session: Q on its tab quits it
	}
	steps := proto.KillSteps(s.Pane, s.PID)
	say := "kill " + s.Name + ": " + shellLine(steps[0])
	if len(steps) > 1 {
		say += ", then " + shellLine(steps[1])
	}
	return &action{label: "kill", steps: steps, destructive: true, rec: "kill:" + s.Pane, which: "secondary", say: say, again: m.againFor(s, "kills"), host: s.Host}
}

// againFor is what the second y's confirm says when s works or waits for
// you, verb what y again does; "" when it rests.
func (m Model) againFor(s sample.Session, verb string) string {
	switch {
	case s.Ask != nil || s.Permits || m.waitsFor(s):
		return s.Name + " needs you: " + m.keys.main.Grant.Help().Key + " again " + verb + " it all the same"
	case s.Works():
		return s.Name + " works: " + m.keys.main.Grant.Help().Key + " again " + verb + " it mid-turn"
	}
	return ""
}

// waitsFor tells if the queue says s waits for you.
func (m Model) waitsFor(s sample.Session) bool {
	for _, it := range m.queue {
		if it.Host == s.Host && it.Pane == s.Pane && (it.State == queue.StatePermission || it.State == queue.StateQuestion && !it.Reminder) {
			return true
		}
	}
	return false
}

// splitFolders is the folders field: a space between folders, and a
// folder in double quotes keeps its spaces.
func splitFolders(s string) ([]string, error) {
	var out []string
	var word strings.Builder
	quoted := false
	end := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
		}
		word.Reset()
	}
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case !quoted && unicode.IsSpace(r):
			end()
		default:
			word.WriteRune(r)
		}
	}
	if quoted {
		return nil, errors.New("a quote is not closed")
	}
	end()
	return out, nil
}

// showFolders is folders as the field takes them, ~ the home.
func showFolders(folders []string) string {
	shown := make([]string, len(folders))
	for i, f := range folders {
		if shown[i] = tilde(f); strings.ContainsFunc(f, unicode.IsSpace) {
			shown[i] = `"` + shown[i] + `"`
		}
	}
	return strings.Join(shown, " ")
}
