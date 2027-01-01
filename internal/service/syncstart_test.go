package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

const homeOwnLogin = `"oauthAccount":{"emailAddress":"alice@home.example","accountUuid":"a1"}`

// homeSignIns is the home's sign-in file: its login, and a sign-in to its
// MCP server that works.
const homeSignIns = `{"claudeAiOauth":{"accessToken":"home-login"},"mcpOAuth":{"issues|1":{"serverName":"issues","accessToken":"home-mcp-token"}}}`

// homeGains gives the home's Claude Code config an MCP server and a trusted
// folder, beside its login, and a sign-in to that server.
func homeGains(t *testing.T, home string) {
	t.Helper()
	writeTest(t, filepath.Join(home, ".claude", ".credentials.json"), homeSignIns)
	writeTest(t, filepath.Join(home, ".claude.json"), `{`+homeOwnLogin+`,"primaryApiKey":"sk-home-key",
		"mcpServers":{"issues":{"type":"http","url":"https://issues.example/mcp"}},"projects":{"/src/api":{"hasTrustDialogAccepted":true}}}`)
}

// synced tells if the account in folder has the server and the trusted
// folder homeGains gave the home, and fails when anything of the home's
// login or an MCP sign-in came with them.
func synced(t *testing.T, folder string) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "alice@home.example") || strings.Contains(string(b), "sk-home-key") {
		t.Errorf("the account holds the home's login: %s", b)
	}
	if signIns, _ := os.ReadFile(filepath.Join(folder, ".credentials.json")); strings.Contains(string(signIns), "mcpOAuth") || strings.Contains(string(signIns), "home-") {
		t.Errorf("a start copied a sign-in: %s", signIns)
	}
	var c struct {
		Login struct {
			Email string `json:"emailAddress"`
		} `json:"oauthAccount"`
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Login.Email != "alice@work.example" {
		t.Errorf("the account's login is now %q", c.Login.Email)
	}
	return c.Servers["issues"] != nil && trusts(t, folder, "/src/api")
}

// stderrOf is what run wrote to the standard error.
func stderrOf(t *testing.T, run func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = old }()
	run()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// starts are the four ways matchblox starts an agent on an account. Each
// gives the account's folder and the start, which fails the test when it
// does not run.
var starts = map[string]func(t *testing.T, gain func(home string)) (folder string, start func()){
	"a new session": func(t *testing.T, gain func(string)) (string, func()) {
		s, _, home, work := moveTest(t)
		gain(home)
		return work, func() {
			res := s.act(t.Context(), newAct(t, proto.NewSession{Where: "/work/app", Agent: "claude", Name: "fresh", Account: "work"}))
			if res.Err != "" || len(res.Ran) == 0 {
				t.Fatalf("the new session: %+v", res)
			}
		}
	},
	"a switch": func(t *testing.T, gain func(string)) (string, func()) {
		// From an account of its own: a switch reads the login it leaves.
		s, ran, home, work := moveTest(t)
		side := prepared(t, home, "claude", "side")
		signedIn(t, filepath.Join(side, ".claude.json"), "alice@side.example", "a3")
		writeTest(t, filepath.Join(side, "projects", "-work-app", moveID+".jsonl"), "one\n")
		snap := moveSnap()
		snap.Sessions[0].AccountDir = side
		s.publish(snap, func(state.Doc) {})
		gain(home)
		return work, func() {
			if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" || len(*ran) != 1 {
				t.Fatalf("the switch: %+v ran %q", res, *ran)
			}
		}
	},
	"a recover": func(t *testing.T, gain func(string)) (string, func()) {
		s, ran := recoverTest(t)
		work := prepared(t, s.Home, "claude", "work")
		signedIn(t, filepath.Join(work, ".claude.json"), "alice@work.example", "a2")
		x := agentIn(t, s, "claude", moveID, "api", "%1")
		x.AccountDir = work
		publishOn(s, "100", x)
		loseServer(s)
		gain(s.Home)
		return work, func() {
			res := recoverAct(t, s, proto.Recover{Names: []string{"api"}}, "")
			if res.Err != "" || len(*ran) != 1 || rows(res)["api"].State != proto.RecoverReopened {
				t.Fatalf("the recover: %+v ran %q", res, *ran)
			}
		}
	},
	"a restart": func(t *testing.T, gain func(string)) (string, func()) {
		r := handoffTest(t)
		id := r.failed(t, func(x *sample.Session) { x.AccountDir = r.work })
		gain(r.home)
		return r.work, func() {
			before := len(r.launches())
			if res := r.restart(t, id); res.Err != "" || len(r.launches()) != before+1 {
				t.Fatalf("the restart: %+v", res)
			}
		}
	},
}

func TestAStartSyncsTheAccount(t *testing.T) {
	for name, rig := range starts {
		t.Run(name, func(t *testing.T) {
			folder, start := rig(t, func(home string) { homeGains(t, home) })
			if synced(t, folder) {
				t.Fatal("the account has it before the start: the test proves nothing")
			}
			if said := stderrOf(t, start); strings.Contains(said, "MCP servers") {
				t.Errorf("a sync that worked said %q", said)
			}
			if !synced(t, folder) {
				t.Error("the account lacks the home's MCP server or its trusted folder after the start")
			}
		})
	}
}

// A home config that does not read stops no start: the account stays as it
// is, and the service says so once.
func TestABrokenHomeConfigStopsNoStart(t *testing.T) {
	for name, rig := range starts {
		t.Run(name, func(t *testing.T) {
			folder, start := rig(t, func(home string) {
				writeTest(t, filepath.Join(home, ".claude.json"), `{`+homeOwnLogin+`,"mcpServers":{"issues":{}},"projects":`)
			})
			was, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
			if err != nil {
				t.Fatal(err)
			}
			said := stderrOf(t, start) // start fails the test when it does not run
			other := 0                 // the lines that are not a hand off's steps
			for line := range strings.Lines(said) {
				if !strings.HasPrefix(line, "matchblox: hand off ") {
					other++
				}
			}
			if n := strings.Count(said, "matchblox: the MCP servers and trusted folders did not reach "); n != 1 || other != 1 || !strings.Contains(said, folder) {
				t.Errorf("the standard error = %q, want one line that names %s", said, folder)
			}
			if strings.Contains(said, "alice@home.example") {
				t.Errorf("the line holds the login: %q", said)
			}
			var now struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			}
			b, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
			if err != nil || json.Unmarshal(b, &now) != nil || now.Servers != nil {
				t.Errorf("the account's config after a broken home: %s (%v), was %s", b, err, was)
			}
		})
	}
}
