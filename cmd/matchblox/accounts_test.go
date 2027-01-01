package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

func accountsDoc() state.Doc {
	doc := cliDoc()
	doc.At = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	doc.Logins = []state.Login{
		{Agent: "claude", Name: "default", Login: "alice@home.example · Max", Live: 19, At: doc.At, Windows: []limits.Window{{UsedPct: 19, Minutes: 10080, ResetsAt: doc.At.Add(time.Hour)}}},
		{Agent: "claude", Name: "studio", Login: "alice@home.example · Max", Same: "default"},
		{Agent: "claude", Name: "bare", Note: "bare joins the shared history when its sessions end."},
	}
	return doc
}

func TestCliAccounts(t *testing.T) {
	var buf bytes.Buffer
	if err := writeAccounts(&buf, accountsDoc(), false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	// What an account has to say is a line of its own, under it.
	for i, want := range [][]string{{"claude", "default", "alice@home.example · Max", "wk 19%", "19 sessions"}, {"studio", "no reading yet"},
		{"  studio now holds the login of default. Sign it in again."}, {"bare", "not signed in"}, {"  bare joins the shared history when its sessions end."}} {
		for _, w := range want {
			if len(lines) != 5 || !strings.Contains(lines[i], w) {
				t.Errorf("line %d lacks %q:\n%s", i, w, buf.String())
			}
		}
	}
	buf.Reset()
	var rows []state.Login
	if err := writeAccounts(&buf, accountsDoc(), true); err != nil || json.Unmarshal(buf.Bytes(), &rows) != nil || len(rows) != 3 {
		t.Errorf("json: %v %s", err, buf.String())
	}
	if err := writeAccounts(&buf, cliDoc(), false); err == nil {
		t.Error("a service with no rows gave an empty list")
	}
}

func TestCliCopyMCPIsGoneAndSaysSo(t *testing.T) {
	var out bytes.Buffer
	if err := cliCopyMCPGone(&out); err != nil || out.String() != "MCP servers come with every start now. Sign-ins: Machine › Accounts, c.\n" {
		t.Errorf("said %q, %v", out.String(), err)
	}
}

func TestSwitchActAccount(t *testing.T) {
	doc := cliDoc()
	doc.Sessions[0].Agent = "claude"
	doc.Accounts = map[string][]string{"claude": {"default", "work"}, "codex": {"default", "side"}}
	read := func(o switchOpts) proto.SwitchAgent {
		t.Helper()
		a, err := switchAct(doc, []string{"api"}, o, "")
		if err != nil {
			t.Fatal(err)
		}
		var n proto.SwitchAgent
		if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := read(switchOpts{account: "work"}); n.Agent != "claude" || n.On != "work" || n.Account != "work" || n.Handoff != "" {
		t.Errorf("a move = %+v", n)
	}
	if n := read(switchOpts{agent: "codex", account: "side"}); n.Agent != "codex" || n.On != "side" || n.Account != "side" || n.Handoff != proto.DefaultHandoff {
		t.Errorf("a switch on an account = %+v", n)
	}
	if n := read(switchOpts{agent: "codex"}); n.On != "" {
		t.Errorf("a plain switch picks an account: %+v", n)
	}
	custom := "x"
	for _, o := range []switchOpts{{account: "work", extra: "x"}, {account: "work", handoff: &custom}} {
		if _, err := switchAct(doc, []string{"api"}, o, ""); err == nil || !strings.Contains(err.Error(), "same conversation") {
			t.Errorf("%+v: %v", o, err)
		}
	}
}

func TestSwitchedWordsNameAMove(t *testing.T) {
	for want, o := range map[string]switchOpts{"moved api to work": {agent: "claude", account: "work"}, "switched api to codex": {agent: "codex"}, "switched api to codex on side": {agent: "codex", account: "side"}} {
		if got := switchedWords("api", "claude", o); got != want {
			t.Errorf("%+v: %q, want %q", o, got, want)
		}
	}
	if got := switchedWords("api", "claude", switchOpts{account: "work"}); got != "moved api to work" {
		t.Errorf("no agent named: %q", got)
	}
}
