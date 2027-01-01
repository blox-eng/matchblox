package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/charmbracelet/x/ansi"
)

func loginsState() proto.State {
	st := lifeState()
	week := func(pct float64) []limits.Window {
		return []limits.Window{{UsedPct: pct, Minutes: 10080, ResetsAt: st.At.Add(48 * time.Hour)}}
	}
	st.Logins = []state.Login{
		{Agent: "claude", Name: "default", Login: "alice@home.example · Max", Live: 19, At: st.At, Windows: week(19)},
		{Agent: "claude", Name: "work", Login: "alice@work.example · Max", At: st.At.Add(-3 * time.Hour), Windows: week(2)},
		{Agent: "claude", Name: "studio", Login: "alice@home.example · Max", Same: "default"},
		{Agent: "claude", Name: "bare"},
		{Agent: "codex", Name: "default", Login: "alice@home.example · Pro", Live: 1},
	}
	return st
}

// onAccounts is the console with Accounts open from Machine.
func onAccounts(t *testing.T, width int, st proto.State) (Model, *fakeConn) {
	t.Helper()
	m, f := loadedWith(t, width, st)
	m.setTab(tabMachine)
	m = pressOn(m, "a")
	if m.accountSheet == nil {
		t.Fatal("a on Machine opened no accounts")
	}
	return m, f
}

func answerOf(t *testing.T, m Model, r proto.Result) Model {
	t.Helper()
	r.ActID = m.accountSheet.act
	next, _ := m.Update(resultMsg(r))
	return next.(Model)
}

func pressSend(m Model, k string) Model {
	next, cmd := key(m, k)
	drain(cmd)
	return next.(Model)
}

func sentAccount(t *testing.T, f *fakeConn) (proto.Act, proto.AccountAct) {
	t.Helper()
	acts := f.acts()
	if len(acts) != 1 {
		t.Fatalf("sent %+v", acts)
	}
	var n proto.AccountAct
	if err := json.Unmarshal([]byte(acts[0].Text), &n); err != nil {
		t.Fatal(err)
	}
	return acts[0], n
}

func TestAccountsOpensFromMachine(t *testing.T) {
	m, _ := loadedWith(t, 100, loginsState())
	m.setTab(tabMachine)
	if s := screen(m); !strings.Contains(s, "accounts") || !strings.Contains(s, "shared login") {
		t.Fatalf("Machine has no accounts row:\n%s", s)
	}
	m.selectRow(len(m.machineViews()) - 1)
	m = pressOn(m, "enter")
	if m.accountSheet == nil || !strings.Contains(screen(m), "ACCOUNTS · 5") {
		t.Fatalf("⏎ opened no accounts:\n%s", screen(m))
	}
	if m = pressOn(m, "esc"); m.accountSheet != nil || m.tab != tabMachine {
		t.Fatal("esc does not come back to Machine")
	}
}

func TestAccountsOpensFromTheDesksMachine(t *testing.T) {
	m, _ := loadedWith(t, 100, loginsState())
	m.cogSheet = &cogSheet{}
	m = pressOn(m, "a")
	if m.accountSheet == nil || !strings.Contains(screen(m), "ACCOUNTS · 5") {
		t.Fatalf("a in Machine's sheet opened no accounts:\n%s", screen(m))
	}
	if m = pressOn(m, "esc"); m.accountSheet != nil || m.cogSheet == nil {
		t.Fatal("esc does not come back to Machine's sheet")
	}
}

func TestAccountsNeedAServiceThatListsThem(t *testing.T) {
	m, _ := loadedWith(t, 100, lifeState())
	m.setTab(tabMachine)
	if s := screen(m); strings.Contains(s, "accounts") {
		t.Errorf("a row with no list:\n%s", s)
	}
	if m = pressOn(m, "a"); m.accountSheet != nil {
		t.Error("a opened an empty list")
	}
}

func TestAccountsRows(t *testing.T) {
	m, _ := onAccounts(t, 120, loginsState())
	s := screen(m)
	for _, want := range []string{"alice@home.example · Max", "LOGIN", "5H", "WEEK", "SESSIONS", " 19% ", "alice@work.example · Max", "3h ago", "not signed in", "no reading yet", "+ add an account"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "0%") {
		t.Errorf("an account with no reading shows a zero:\n%s", s)
	}
}

func TestAnAccountShowsItsNote(t *testing.T) {
	st := loginsState()
	st.Logins[1].Note = proto.JoinsLater("work")
	st.Logins[2].Note = "studio did not join the shared history: projects is a link"
	st.Logins[0].Note = st.Logins[0].Name + " keeps another version of a conversation in replaced-20261231-101500/differs. It may be the newer one: look, and move it back over ~/.claude/projects/p/c1.jsonl while no session runs on it."
	wide := screen(onAccountsOf(t, 120, st))
	// A file may be lost for the person: no muted line.
	for _, want := range []string{"work joins the shared history when its sessions end.", "! studio did not join the shared history: projects is a link", "! " + st.Logins[0].Note} {
		if !strings.Contains(strings.Join(strings.Fields(wide), " "), want) { // the long one wraps
			t.Errorf("lacks %q:\n%s", want, wide)
		}
	}
	if strings.Contains(wide, "! work joins") {
		t.Errorf("an account that only waits is shown as a warning:\n%s", wide)
	}
	st.Logins[0].Note = "" // its lines would fill a sheet this small
	narrow := strings.Join(strings.Fields(screen(onAccountsOf(t, 40, st))), " ")
	for _, want := range []string{"work joins the shared history when its sessions end.", "projects is a link"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("a narrow sheet cuts %q:\n%s", want, narrow)
		}
	}
}

// An account's folder that holds the login of another one says so, with
// what to do, beside what its history says.
func TestAnAccountThatHoldsAnothersLoginSaysSo(t *testing.T) {
	st := loginsState()
	st.Logins[2].Name, st.Logins[2].Same = "personal", "work"
	st.Logins[2].Note = proto.JoinsLater("personal")
	for _, w := range []int{40, 120} {
		s := strings.Join(strings.Fields(screen(onAccountsOf(t, w, st))), " ")
		for _, want := range []string{"! personal now holds the login of work. Sign it in again.", "personal joins the shared history when its sessions end."} {
			if !strings.Contains(s, want) {
				t.Errorf("at %d columns the sheet lacks %q:\n%s", w, want, s)
			}
		}
		if strings.Contains(s, "same login as") {
			t.Errorf("at %d columns the sheet says it twice:\n%s", w, s)
		}
	}
}

func onAccountsOf(t *testing.T, width int, st proto.State) Model {
	t.Helper()
	m, _ := onAccounts(t, width, st)
	return m
}

func TestAccountsFitEveryWidth(t *testing.T) {
	st := loginsState()
	st.Logins[0].Note = proto.JoinsLater("default")
	st.Logins[1].Login = "a-very-long-address-of-a-person@a-long-company-name.example · Enterprise"
	for _, w := range []int{40, 60, 80, 120, 200} {
		m, _ := onAccounts(t, w, st)
		for _, open := range []string{"", "x", "enter", "n", "c"} {
			mm := m
			if open != "" {
				mm = pressOn(m, "down", open)
			}
			for i, l := range strings.Split(mm.render(), "\n") {
				if got := lipgloss.Width(l); got > max(w, minWidth) {
					t.Errorf("width %d, %q open: line %d is %d wide", w, open, i, got)
				}
			}
		}
	}
}

func TestAccountsSignInRunsOnYOnly(t *testing.T) {
	m, f := onAccounts(t, 100, loginsState())
	m = pressOn(m, "enter")
	s := screen(m)
	for _, want := range []string{"Sign in again · default", "alice@home.example", "19 sessions use it", "y run"} {
		if !strings.Contains(s, want) {
			t.Errorf("the box lacks %q:\n%s", want, s)
		}
	}
	for _, k := range []string{"enter", "n", "esc", "x"} {
		if after := pressSend(m, k); after.accountSheet == nil || after.accountSheet.ask != nil || len(f.acts()) != 0 {
			t.Fatalf("%s: ask %+v sent %+v", k, after.accountSheet, f.acts())
		}
	}
	m = pressSend(m, "y")
	if a, n := sentAccount(t, f); a.RecID != proto.AccountSignIn || a.Confirm != "y" || n != (proto.AccountAct{Agent: "claude", Name: "default"}) {
		t.Fatalf("sent %+v %+v", a, n)
	}
	m = answerOf(t, m, proto.Result{Ran: [][]string{{"tmux"}}, Note: "default signs in: finish in your browser"})
	if !strings.Contains(screen(m), "default signs in: finish in your browser") {
		t.Errorf("says nothing:\n%s", screen(m))
	}
}

func TestAccountsSigningInOpensItsSession(t *testing.T) {
	st := loginsState()
	st.Logins[3].SignIn = "signin-bare"
	st.Panes = append(st.Panes, sample.Pane{ID: "%77", Target: "signin-bare:1.1"})
	m, _ := onAccounts(t, 100, st)
	var ran []string
	m.opt.Run = func(argv []string) error { ran = append(ran, strings.Join(argv, " ")); return nil }
	if !strings.Contains(screen(m), "signing in") {
		t.Fatalf("the row does not say so:\n%s", screen(m))
	}
	pressSend(pressOn(m, "down", "down", "down"), "enter")
	if len(ran) != 1 || !strings.Contains(ran[0], "%77") {
		t.Errorf("ran %q", ran)
	}
}

func TestAccountsRemove(t *testing.T) {
	m, f := onAccounts(t, 100, loginsState())
	if refused := pressOn(m, "x"); refused.accountSheet.ask != nil || !strings.Contains(screen(refused), "default is the sign-in you already have") {
		t.Fatalf("x on default:\n%s", screen(refused))
	}
	m = pressOn(m, "down", "x")
	if s := screen(m); !strings.Contains(s, "Remove work") || !strings.Contains(s, "conversations move to ~/.matchblox/removed") {
		t.Fatalf("the box:\n%s", s)
	}
	m = pressSend(m, "y")
	if a, n := sentAccount(t, f); a.RecID != proto.AccountRemove || a.Confirm != "y" || n.Name != "work" {
		t.Fatalf("sent %+v %+v", a, n)
	}
	m = answerOf(t, m, proto.Result{Err: "2 sessions run on work: move or end them first", Refused: true})
	if !strings.Contains(screen(m), "2 sessions run on work") {
		t.Errorf("the refusal is not said:\n%s", screen(m))
	}
}

func TestAccountsAddTwoInARow(t *testing.T) {
	m, f := onAccounts(t, 100, loginsState())
	m = pressOn(m, "n")
	if s := screen(m); !strings.Contains(s, "Add an account") || !strings.Contains(s, "like default") {
		t.Fatalf("the form:\n%s", s)
	}
	if early := pressSend(m, "enter"); len(f.acts()) != 0 || early.accountSheet.add == nil {
		t.Fatal("an empty name was sent")
	}
	for _, bad := range []string{"W", "work"} {
		mm := m
		for _, r := range bad {
			mm = pressOn(mm, string(r))
		}
		if mm = pressSend(mm, "enter"); len(f.acts()) != 0 || mm.accountSheet.add == nil {
			t.Fatalf("%q was sent", bad)
		}
	}
	m = pressOn(m, "c", "l", "i", "x", "backspace", "e", "n", "t", "down", "right")
	m = pressSend(m, "enter")
	if a, n := sentAccount(t, f); a.RecID != proto.AccountAdd || a.Confirm != "y" || n != (proto.AccountAct{Agent: "claude", Name: "client", Setup: "copy"}) {
		t.Fatalf("sent %+v %+v", a, n)
	}
	if again := pressSend(m, "enter"); len(f.acts()) != 1 || again.accountSheet.add == nil {
		t.Fatal("a second ⏎ sent it twice")
	}
	refused := answerOf(t, m, proto.Result{Err: "the claude account client is there already", Refused: true})
	if refused.accountSheet.add == nil || !strings.Contains(screen(refused), "there already") {
		t.Fatalf("a refusal closed the form:\n%s", screen(refused))
	}
	m = answerOf(t, m, proto.Result{Ran: [][]string{{"tmux"}}, Note: "client signs in: finish in your browser"})
	if m.accountSheet == nil || m.accountSheet.add != nil {
		t.Fatal("the list is not back for the next account")
	}
	if m = pressOn(m, "n"); m.accountSheet.add == nil || m.accountSheet.add.name != "" {
		t.Error("n does not start the next account")
	}
}

func TestAccountsCopyMCPSignInsRunsOnYOnly(t *testing.T) {
	m, f := onAccounts(t, 100, loginsState())
	if refused := pressSend(m, "c"); refused.accountSheet.ask != nil || !strings.Contains(screen(refused), "default is where the sign-ins come from: pick another account") {
		t.Fatalf("c on default:\n%s", screen(refused))
	}
	if codex := pressSend(pressOn(m, "down", "down", "down", "down"), "c"); codex.accountSheet.ask != nil || !strings.Contains(screen(codex), "codex accounts share the default's config: pick a Claude Code account") {
		t.Fatalf("c on codex:\n%s", screen(codex))
	}
	m = pressOn(m, "down", "c")
	s := screen(m)
	for _, want := range []string{"Copy MCP sign-ins to work", "work gets the default's sign-ins to the MCP servers it has", "a server that renews one copy can end the other", "y run"} {
		if !strings.Contains(s, want) {
			t.Errorf("the box lacks %q:\n%s", want, s)
		}
	}
	for _, k := range []string{"enter", "n", "esc", "c"} {
		if after := pressSend(m, k); after.accountSheet == nil || after.accountSheet.ask != nil || len(f.acts()) != 0 {
			t.Fatalf("%s: ask %+v sent %+v", k, after.accountSheet, f.acts())
		}
	}
	m = pressSend(m, "y")
	if a, n := sentAccount(t, f); a.RecID != proto.AccountMCPSignIns || a.Confirm != "y" || n != (proto.AccountAct{Agent: "claude", Name: "work"}) {
		t.Fatalf("sent %+v %+v", a, n)
	}
	m = answerOf(t, m, proto.Result{Note: "no MCP sign-in copied: the default has none that work lacks for its servers"})
	if !strings.Contains(screen(m), "no MCP sign-in copied: the default has none that work lacks") {
		t.Errorf("says nothing:\n%s", screen(m))
	}
}

func TestAccountsKeepTheChosenRowAsTheyChange(t *testing.T) {
	m, _ := onAccounts(t, 100, loginsState())
	m = pressOn(m, "down")
	st := loginsState()
	st.Logins = append([]state.Login{{Agent: "claude", Name: "alpha"}}, st.Logins...)
	next, _ := m.Update(stateMsg(st))
	if l, ok := next.(Model).chosenAccount(); !ok || l.Name != "work" {
		t.Errorf("the row went to %+v", l)
	}
}

// What the first look at the drawn sheet found.
func TestAccountsReadWell(t *testing.T) {
	m, _ := onAccounts(t, 100, loginsState())
	if s := screen(pressOn(m, "down")); !strings.Contains(s, "▌work") || strings.Contains(s, "▌default") {
		t.Errorf("the chosen row has no mark:\n%s", s)
	}
	if s := screen(m); !strings.Contains(s, "⏎ sign in again · n add · c copy MCP sign-ins · x remove · esc back") {
		t.Errorf("the keys run together:\n%s", s)
	}
	if s := screen(pressOn(m, "n", "c", "l")); !strings.Contains(s, "› cl▏") {
		t.Errorf("the cursor is not after the name:\n%s", s)
	}
	if s := screen(pressOn(m, "enter")); !strings.Contains(s, "─ Sign in again · default ─") {
		t.Errorf("the title is padded:\n%s", s)
	}
	narrow, _ := onAccounts(t, 40, loginsState())
	s := screen(narrow)
	for _, want := range []string{"wk 19% · 19 sessions", "c copy MCP sign-ins", "x remove"} {
		if !strings.Contains(s, want) {
			t.Errorf("a narrow sheet cuts %q:\n%s", want, s)
		}
	}
}

// The keys wait for the answer of an act that is on its way.
func TestAccountsKeysWaitForAnAnswer(t *testing.T) {
	m, f := onAccounts(t, 100, loginsState())
	m = pressSend(pressOn(m, "enter"), "y")
	for _, k := range []string{"down", "x", "enter", "n", "c"} {
		m = pressSend(m, k)
	}
	if m.accountSheet.ask != nil || m.accountSheet.add != nil || len(f.acts()) != 1 {
		t.Fatalf("a key acted while the answer was on its way: %+v", m.accountSheet)
	}
	if closed := pressSend(m, "esc"); closed.accountSheet != nil {
		t.Error("esc does not close the sheet while an answer is on its way")
	}
}

// Each number stands under its column's name, at every width with columns.
func TestAccountsColumnsLineUp(t *testing.T) {
	st := loginsState()
	st.Logins[0].Windows = append(st.Logins[0].Windows, limits.Window{UsedPct: 7, Minutes: 300, ResetsAt: st.At.Add(time.Hour)})
	for _, w := range []int{accountsTable + 2, 80, 119, 200} {
		m, _ := onAccounts(t, w, st)
		var head, row string
		for _, l := range strings.Split(screen(m), "\n") {
			if strings.Contains(l, "SESSIONS") && strings.Contains(l, "LOGIN") {
				head = l
			}
			if strings.HasPrefix(l, "▌default") {
				row = l
			}
		}
		for name, val := range map[string]string{"5H": "7%", "WEEK": "19%", "SESSIONS": "19"} {
			end := lipgloss.Width(head[:strings.Index(head, name)+len(name)])
			cut := ansi.Truncate(row, end, "")
			if head == "" || !strings.HasSuffix(cut, " "+val) {
				t.Errorf("width %d: %s does not stand over %s:\n%s\n%s", w, name, val, head, row)
			}
		}
	}
}
