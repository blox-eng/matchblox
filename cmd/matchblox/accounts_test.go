package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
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
		{Agent: "claude", Name: "bare"},
	}
	return doc
}

func TestCliAccounts(t *testing.T) {
	var buf bytes.Buffer
	if err := writeAccounts(&buf, accountsDoc(), false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	for i, want := range [][]string{{"claude", "default", "alice@home.example · Max", "wk 19%", "19 sessions"}, {"studio", "same login as default", "no reading yet"}, {"bare", "not signed in"}} {
		for _, w := range want {
			if len(lines) != 3 || !strings.Contains(lines[i], w) {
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

func TestCliAccountsCopyMCP(t *testing.T) {
	home := t.TempDir()
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(home, ".claude.json"), `{"mcpServers":{"issues":{"type":"http","url":"https://issues.example"}}}`)
	put(filepath.Join(home, ".claude", ".credentials.json"), `{"mcpOAuth":{"issues|1":{"serverName":"issues","accessToken":"secret-token"}}}`)
	work, studio := accounts.Folder(home, "claude", "work"), accounts.Folder(home, "claude", "studio")
	put(filepath.Join(work, ".claude.json"), `{}`)
	put(filepath.Join(studio, ".claude.json"), `{}`)
	has := func(folder string) bool {
		b, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
		return err == nil && strings.Contains(string(b), "issues.example")
	}
	run := func(answer string, tty bool, words ...string) (string, error) {
		var out bytes.Buffer
		err := cliCopyMCP(words, home, strings.NewReader(answer), &out, tty)
		if strings.Contains(out.String(), "secret") {
			t.Error("a token was printed")
		}
		return out.String(), err
	}
	if _, err := run("y\n", false, "default"); err == nil || has(work) {
		t.Errorf("no terminal: %v", err)
	}
	if out, err := run("n\n", true, "default"); err != nil || has(work) || !strings.Contains(out, "work") || !strings.Contains(out, "1 server · 1 sign-in") {
		t.Errorf("n: %v %q", err, out)
	}
	if out, err := run("y\n", true, "default", "work"); err != nil || !has(work) || has(studio) {
		t.Errorf("y: %v %q", err, out)
	}
	if out, err := run("", true, "default", "work"); err != nil || !strings.Contains(out, "nothing to add") {
		t.Errorf("again: %v %q", err, out)
	}
	for _, words := range [][]string{nil, {"nope"}, {"default", "nope"}, {"work", "work"}, {"../x"}} {
		if _, err := run("y\n", true, words...); err == nil {
			t.Errorf("%q ran", words)
		}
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
