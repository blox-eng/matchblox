package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

// moveState is lifeState with accounts: %1 runs claude on default.
func moveState() proto.State {
	st := loginsState()
	st.Accounts = map[string][]string{"claude": {"default", "studio", "bare", "work"}, "codex": {"default", "side"}}
	st.Logins = []state.Login{st.Logins[0], st.Logins[2], st.Logins[3], st.Logins[1], st.Logins[4], {Agent: "codex", Name: "side", Login: "alice@work.example · Pro"}}
	return st
}

func switchForm(t *testing.T, st proto.State, keys ...string) (Model, *fakeConn) {
	t.Helper()
	next, f := switchState(t, st)
	return pressOn(next.(Model), append([]string{"A"}, keys...)...), f
}

func pendingSwitch(t *testing.T, m Model) proto.SwitchAgent {
	t.Helper()
	if m.pending == nil {
		t.Fatalf("nothing to confirm; form %+v\n%s", m.form, screen(m))
	}
	var sw proto.SwitchAgent
	if err := json.Unmarshal([]byte(m.pending.text), &sw); err != nil {
		t.Fatal(err)
	}
	return sw
}

// Switch agent opens on the session's own agent when it has another
// account to go on on, and on the first other agent when it has none.
func TestSwitchOpensOnTheSessionsAgent(t *testing.T) {
	m, _ := switchForm(t, moveState())
	if f := m.form; f == nil || f.agent != "claude" || f.accountShown() != "work" || f.at != fieldAgent {
		t.Fatalf("form %+v, want the session's own agent on the first account with another login", m.form)
	}
	if sw := pendingSwitch(t, pressOn(m, "enter")); sw.Agent != "claude" || sw.On != "work" || sw.Handoff != "" {
		t.Errorf("A and ⏎ send %+v, want the move to work", sw)
	}

	st := moveState()
	st.Accounts["claude"], st.Logins = []string{"default"}, append(st.Logins[:1:1], st.Logins[4:]...)
	m, _ = switchForm(t, st)
	if f := m.form; f == nil || f.agent != "codex" || f.at != fieldAgent {
		t.Fatalf("with no other account: form %+v, want the first other agent", m.form)
	}
	if sw := pendingSwitch(t, pressOn(m, "enter")); sw.Agent != "codex" || sw.On != "" || sw.Account != "default" || sw.Handoff != proto.DefaultHandoff {
		t.Errorf("with no other account, A and ⏎ send %+v", sw)
	}
}

func TestSwitchPicksAnAccount(t *testing.T) {
	m, _ := switchForm(t, moveState(), "right", "down", "right")
	if s := screen(m); !strings.Contains(s, "‹ side ›") || !strings.Contains(s, "alice@work.example") {
		t.Fatalf("the account line:\n%s", s)
	}
	m = pressOn(m, "enter")
	if sw := pendingSwitch(t, m); sw.Agent != "codex" || sw.On != "side" || sw.Account != "side" || sw.Handoff != proto.DefaultHandoff {
		t.Errorf("sends %+v", sw)
	}
	if !strings.Contains(m.pending.say, "on side") {
		t.Errorf("the box says %q", m.pending.say)
	}
}

func TestSwitchSameAgentIsAMove(t *testing.T) {
	m, f := switchForm(t, moveState())
	if m.form.agent != "claude" || m.form.accountShown() != "work" {
		t.Fatalf("opens the move on %s %s, want the first account with another login", m.form.agent, m.form.accountShown())
	}
	s := screen(m)
	if strings.Contains(s, "no task") || strings.Contains(s, "extra") || !strings.Contains(s, "same conversation") || !strings.Contains(s, "alice@work.example") || !strings.Contains(s, "wk 2%") {
		t.Errorf("the move's form:\n%s", s)
	}
	m = pressOn(m, "enter")
	if sw := pendingSwitch(t, m); sw.Agent != "claude" || sw.On != "work" || sw.Account != "work" || sw.Handoff != "" || sw.ExpectedFolder != "" || sw.ExpectedPID == 0 {
		t.Errorf("sends %+v", sw)
	}
	if s := screen(m); !strings.Contains(s, "Move app-feature to work") || !strings.Contains(s, "the same conversation goes on in %1") {
		t.Errorf("the box:\n%s", s)
	}
	m = pressSend(m, "y")
	if acts := f.acts(); len(acts) != 1 || acts[0].RecID != "switch:%1" || acts[0].Confirm != "y" {
		t.Fatalf("sent %+v", acts)
	}
	m.opt.Run = func([]string) error { return nil }
	done, cmd := m.Update(resultMsg(proto.Result{ActID: m.jumpAfter.act, Ran: [][]string{{"tmux"}}}))
	drain(cmd)
	if said := done.(Model).flash; !strings.Contains(said, "moved app-feature to work") {
		t.Errorf("says %q", said)
	}
}

func TestSwitchRefusesAMoveThatCannotGo(t *testing.T) {
	for name, want := range map[string]string{"studio": "Same login as default. The limits are the same. Sign studio in to another login: Machine › Accounts.", "bare": "bare is not signed in"} {
		m, f := switchForm(t, moveState(), "down")
		for i := 0; m.form.accountShown() != name; i++ {
			if i > 4 {
				t.Fatalf("%s is not offered", name)
			}
			m = pressOn(m, "right")
		}
		if s := screen(m); !strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(s, "│", " ")), " "), want) {
			t.Errorf("%s: the form does not say %q:\n%s", name, want, s)
		}
		if m = pressOn(m, "enter"); m.pending != nil || m.form == nil || len(f.acts()) != 0 {
			t.Errorf("%s: ⏎ went on: pending %+v", name, m.pending)
		}
	}
}

func TestSwitchNeverOffersTheAccountItIsOn(t *testing.T) {
	m, _ := switchForm(t, moveState(), "down")
	for range 5 {
		if m.form.accountShown() == "default" || m.form.newAccount {
			t.Fatalf("offers %s", m.form.accountShown())
		}
		m = pressOn(m, "right")
	}
}

func TestSwitchWithOneAgentOpensOnAMove(t *testing.T) {
	st := moveState()
	st.Agents = []string{"claude"}
	m, _ := switchForm(t, st)
	if m.form == nil || m.form.agent != "claude" || m.form.accountShown() != "work" {
		t.Fatalf("form %+v flash %q", m.form, m.flash)
	}
	st.Accounts["claude"], st.Logins = []string{"default"}, st.Logins[:1]
	if m, _ = switchForm(t, st); m.form != nil || !strings.Contains(m.flash, "Machine › accounts") {
		t.Errorf("one account: form %+v flash %q", m.form, m.flash)
	}
}

func TestSwitchOfCodexOffersNoMove(t *testing.T) {
	st := moveState()
	st.Sessions[0].Agent = "codex"
	m, _ := switchForm(t, st)
	for range 3 {
		if m.form.agent == "codex" {
			t.Fatal("a codex session is offered codex")
		}
		m = pressOn(m, "right")
	}
}
