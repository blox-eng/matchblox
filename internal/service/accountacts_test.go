package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func writeTest(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func accountAct(t *testing.T, id string, n proto.AccountAct) proto.Act {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return consoleAct(id, string(b))
}

var accountActIDs = []string{proto.AccountAdd, proto.AccountSignIn, proto.AccountMCPSignIns, proto.AccountRemove}

func TestAccountActsAreTheBuilders(t *testing.T) {
	for _, id := range accountActIDs {
		s, ran, home := accountTest(t)
		folder := prepared(t, home, "claude", "work")
		who := map[string]func(*proto.Act){
			"an agent's pane":                     func(a *proto.Act) { a.Console, a.From, a.FromPlaced = false, "%1", true },
			"an agent's pane that says a console": func(a *proto.Act) { a.From = "%1" },
			"a phone":                             func(a *proto.Act) { a.Phone = "p1" },
			"no console":                          func(a *proto.Act) { a.Console = false },
			"a console no pane is known of":       func(a *proto.Act) { a.FromKnown, a.FromPlaced = true, false },
			"another desk":                        func(a *proto.Act) { a.Person = true },
		}
		for name, change := range who {
			a := accountAct(t, id, proto.AccountAct{Agent: "claude", Name: "work"})
			change(&a)
			if res := s.act(t.Context(), a); !strings.Contains(res.Err, "machine itself") && res.Err != "only you do this, at the console" {
				t.Errorf("%s from %s ran", id, name)
			}
		}
		if _, err := os.Stat(folder); err != nil || len(*ran) != 0 {
			t.Errorf("%s: ran %q, folder %v", id, *ran, err)
		}
	}
}

func TestAccountActsAreNotTheStokers(t *testing.T) {
	for _, id := range accountActIDs {
		s, ran := handsLife(t)
		s.Home = t.TempDir()
		prepared(t, s.Home, "claude", "work")
		a := fromStokerAct(id, accountAct(t, id, proto.AccountAct{Agent: "claude", Name: "work"}).Text)
		for _, console := range []bool{false, true} {
			a.Console = console
			if res := s.act(t.Context(), a); res.Err != noAccounts || len(*ran) != 0 {
				t.Errorf("%s from the stoker (console %v): %+v ran %q", id, console, res, *ran)
			}
		}
	}
}

func TestAccountActsNeverLeaveTheMachine(t *testing.T) {
	s, _, _ := accountTest(t)
	for _, id := range accountActIDs {
		a := accountAct(t, id, proto.AccountAct{Agent: "claude", Name: "work"})
		a.Host = "desk"
		if res := s.relay(t.Context(), &client{}, a); res.Err != ownAccounts {
			t.Errorf("%s was relayed: %+v", id, res)
		}
	}
}

// Over the socket the service marks each console as placed: who it is has to
// be checked before that.
func TestAccountActsOverTheSocketNeedAPlacedConsole(t *testing.T) {
	s, ran, _, work := moveTest(t)
	s.PeerPane = func(pid int) string { return map[int]string{100: "%2", 300: "%4"}[pid] }
	s.TTYPane = func(int) (string, bool) { return "", false }
	picks := []proto.Act{newAct(t, proto.NewSession{Where: "/work/app", Agent: "claude", Name: "fresh", Account: "work"}), moveTo(t, "%1", "work")}
	for _, a := range picks {
		a.Console = false
		if res := actOver(t, s, 100, proto.ClientConsole, a); res.Err == "" || len(*ran) != 0 {
			t.Errorf("%s from an agent's pane: %+v ran %q", a.RecID, res, *ran)
		}
		a.Host = "desk"
		if res := actOver(t, s, 100, proto.ClientConsole, a); res.Err != accountRefused {
			t.Errorf("%s for another host from an agent's pane: %+v", a.RecID, res)
		}
	}
	var acts []proto.Act
	for _, id := range accountActIDs {
		acts = append(acts, accountAct(t, id, proto.AccountAct{Agent: "claude", Name: "work"}))
	}
	for _, a := range acts {
		a.Console = false
		for who, pid := range map[string]int{"an agent's pane": 100, "a process with no place": 777} {
			if res := actOver(t, s, pid, proto.ClientConsole, a); res.Err == "" || len(*ran) != 0 {
				t.Errorf("%s from %s: %+v ran %q", a.RecID, who, res, *ran)
			}
			a.Host = "desk"
			if res := actOver(t, s, pid, proto.ClientConsole, a); res.Err != accountRefused && res.Err != ownAccounts && res.Err != consoleOnly {
				t.Errorf("%s for another host from %s: %+v", a.RecID, who, res)
			}
			a.Host = ""
		}
	}
	if _, err := os.Stat(work); err != nil {
		t.Errorf("work: %v", err)
	}
	if res := actOver(t, s, 300, proto.ClientConsole, acts[len(acts)-1]); res.Err != "" {
		t.Errorf("a console in a pane of no agent is refused: %+v", res)
	}
}

// A console of another machine comes through ssh and serve --stdio: a
// process with no pane and no terminal. It starts and moves sessions on this
// host's accounts, as it did, and manages none.
func TestARemoteConsolePicksAnAccount(t *testing.T) {
	for _, a := range []proto.Act{newAct(t, proto.NewSession{Where: "/work/app", Agent: "claude", Name: "fresh", Account: "work"}), moveTo(t, "%1", "work")} {
		s, ran, _, _ := moveTest(t)
		s.PeerPane = func(int) string { return "" }
		s.TTYPane = func(int) (string, bool) { return "", false }
		a.Console, a.Person = false, true
		if res := actOver(t, s, 777, proto.ClientConsole, a); res.Err != "" || len(*ran) != 1 {
			t.Errorf("%s: %+v ran %q", a.RecID, res, *ran)
		}
	}
}

func TestAccountRemoveOnAMacNamesTheKeychain(t *testing.T) {
	s, _, home := accountTest(t)
	s.GOOS = "darwin"
	prepared(t, home, "claude", "work")
	res := s.act(t.Context(), accountAct(t, proto.AccountRemove, proto.AccountAct{Agent: "claude", Name: "work"}))
	if res.Err != "" || !strings.Contains(res.Note, "Keychain") || !strings.Contains(res.Note, "Claude Code-credentials-") {
		t.Errorf("%+v", res)
	}
}

func TestAccountActsNeedY(t *testing.T) {
	s, ran, home := accountTest(t)
	signedIn(t, filepath.Join(home, ".claude.json"), "alice@home.example", "a1")
	folder := prepared(t, home, "claude", "work")
	for _, id := range accountActIDs {
		a := accountAct(t, id, proto.AccountAct{Agent: "claude", Name: map[bool]string{true: "fresh", false: "work"}[id == proto.AccountAdd]})
		a.Confirm = ""
		if res := s.act(t.Context(), a); res.Err == "" {
			t.Errorf("%s ran with no y", id)
		}
	}
	if _, err := os.Stat(accounts.Folder(home, "claude", "fresh")); !os.IsNotExist(err) {
		t.Errorf("a folder was made: %v", err)
	}
	if _, err := os.Stat(folder); err != nil || len(*ran) != 0 {
		t.Errorf("ran %q, folder %v", *ran, err)
	}
}

func TestAccountSignInArgv(t *testing.T) {
	s, ran, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	for _, c := range []struct{ agent, name, session, end string }{
		{"claude", "work", "signin-work", "CLAUDE_CONFIG_DIR=" + folder + " claude auth login"},
		{"claude", "default", "signin-default", "-u CLAUDE_CONFIG_DIR claude auth login"},
		{"codex", "default", "signin-codex-default", "-u CODEX_HOME codex login --device-auth"},
	} {
		*ran = nil
		if res := s.act(t.Context(), accountAct(t, proto.AccountSignIn, proto.AccountAct{Agent: c.agent, Name: c.name})); res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s %s: err %q ran %q", c.agent, c.name, res.Err, *ran)
		}
		got := strings.Join((*ran)[0], " ")
		if !strings.HasSuffix(got, c.end) || !strings.Contains(got, "new-session -d -s "+c.session+" ") {
			t.Errorf("%s %s ran %q", c.agent, c.name, got)
		}
		for _, v := range signInEnv[c.agent] {
			if !strings.Contains(got, "-u "+v) {
				t.Errorf("%s %s keeps %s", c.agent, c.name, v)
			}
		}
	}
}

func TestAccountSignInRefuses(t *testing.T) {
	s, ran, home := accountTest(t)
	prepared(t, home, "claude", "work")
	snap := lifeSnap(false)
	snap.Panes = append(snap.Panes, sample.Pane{ID: "%8", Target: "signin-work:1.1"})
	s.publish(snap, func(state.Doc) {})
	for want, n := range map[string]proto.AccountAct{
		"signs in already":  {Agent: "claude", Name: "work"},
		"no claude account": {Agent: "claude", Name: "nope"},
		"no accounts here":  {Agent: "opencode", Name: "default"},
		"an account name":   {Agent: "claude", Name: "../work"},
	} {
		if res := s.act(t.Context(), accountAct(t, proto.AccountSignIn, n)); !strings.Contains(res.Err, want) {
			t.Errorf("%+v: err %q, want %q", n, res.Err, want)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q", *ran)
	}
}

func TestAccountAddStartsASignIn(t *testing.T) {
	s, ran, home := accountTest(t)
	writeTest(t, filepath.Join(home, ".claude.json"), `{"hasCompletedOnboarding":true,"oauthAccount":{"emailAddress":"alice@home.example"},"mcpServers":{"issues":{"type":"http","url":"https://issues.example"}},"projects":{"/src":{"hasTrustDialogAccepted":true}}}`)
	writeTest(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"home-login"},"mcpOAuth":{"issues|1":{"serverName":"issues","accessToken":"tok"}}}`)
	if res := s.act(t.Context(), accountAct(t, proto.AccountAdd, proto.AccountAct{Agent: "claude", Name: "work", Setup: "like-default"})); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	folder := accounts.Folder(home, "claude", "work")
	if !slices.Contains((*ran)[0], "CLAUDE_CONFIG_DIR="+folder) {
		t.Errorf("ran %q", (*ran)[0])
	}
	cfg, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"issues.example", "hasTrustDialogAccepted", "hasCompletedOnboarding"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("the new account lacks %s: %s", want, cfg)
		}
	}
	if creds, err := os.ReadFile(filepath.Join(folder, ".credentials.json")); !os.IsNotExist(err) {
		t.Errorf("the new account got a sign-in file nobody asked for (%v): %s", err, creds)
	}
	if strings.Contains(string(cfg), "home-login") || strings.Contains(string(cfg), "alice@home.example") {
		t.Errorf("the new account holds the home's login: %s", cfg)
	}
	if res := s.act(t.Context(), accountAct(t, proto.AccountAdd, proto.AccountAct{Agent: "claude", Name: "bare", Setup: "empty"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if _, err := os.Stat(filepath.Join(accounts.Folder(home, "claude", "bare"), ".claude.json")); !os.IsNotExist(err) {
		t.Errorf("an empty account got a setup: %v", err)
	}
	if res := s.act(t.Context(), accountAct(t, proto.AccountAdd, proto.AccountAct{Agent: "claude", Name: "work"})); !strings.Contains(res.Err, "there already") {
		t.Errorf("a second work: %q", res.Err)
	}
}

// homeSignIn gives the home an MCP server and a sign-in to it that works,
// beside the home's own login, and the account work the same server.
func homeSignIn(t *testing.T, home string) (signIns string) {
	t.Helper()
	const server = `"mcpServers":{"issues":{"type":"http","url":"https://issues.example/mcp"}}`
	writeTest(t, filepath.Join(home, ".claude.json"), `{`+homeOwnLogin+`,`+server+`}`)
	writeTest(t, filepath.Join(home, ".claude", ".credentials.json"), homeSignIns)
	work := prepared(t, home, "claude", "work")
	writeTest(t, filepath.Join(work, ".claude.json"), `{"oauthAccount":{"emailAddress":"alice@work.example","accountUuid":"a2"},`+server+`}`)
	return filepath.Join(work, ".credentials.json")
}

func copySignIns(t *testing.T) proto.Act {
	return accountAct(t, proto.AccountMCPSignIns, proto.AccountAct{Agent: "claude", Name: "work"})
}

func TestCopyMCPSignInsNeedsTheTypedY(t *testing.T) {
	s, _, home := accountTest(t)
	signIns := homeSignIn(t, home)
	for _, confirm := range []string{"", "n", "yes", "Y"} {
		a := copySignIns(t)
		a.Confirm = confirm
		if res := s.act(t.Context(), a); res.Err != "needs confirm" || !res.Refused {
			t.Errorf("confirm %q: %+v", confirm, res)
		}
	}
	if b, err := os.ReadFile(signIns); !os.IsNotExist(err) {
		t.Fatalf("a sign-in came with no y (%v): %s", err, b)
	}
	res := s.act(t.Context(), copySignIns(t))
	if res.Err != "" || res.Note != "1 MCP sign-in copied to work: its sessions see it after a restart. A server that renews one copy can end the other: sign in to that server again then." {
		t.Fatalf("%+v", res)
	}
	b, err := os.ReadFile(signIns)
	if err != nil || !strings.Contains(string(b), "home-mcp-token") || strings.Contains(string(b), "home-login") {
		t.Errorf("the sign-ins of work are wrong (%v): %s", err, b)
	}
	if res := s.act(t.Context(), copySignIns(t)); res.Err != "" || res.Note != "no MCP sign-in copied: the default has none that work lacks for its servers" {
		t.Errorf("a second copy: %+v", res)
	}
	s.GOOS = "darwin"
	if res := s.act(t.Context(), copySignIns(t)); res.Err != "" || !strings.Contains(res.Note, "Keychain") || !strings.Contains(res.Note, "Sign in to each server from a session on work.") {
		t.Errorf("on a Mac: %+v", res)
	}
}

func TestOnlyTheBuilderAtAConsoleCopiesMCPSignIns(t *testing.T) {
	s, _, home := accountTest(t)
	signIns := homeSignIn(t, home)
	for who, change := range map[string]func(*proto.Act){
		"an agent's pane":                     func(a *proto.Act) { a.Console, a.From, a.FromPlaced = false, "%1", true },
		"an agent's pane that says a console": func(a *proto.Act) { a.From = "%1" },
		"a phone":                             func(a *proto.Act) { a.Phone = "p1" },
	} {
		a := copySignIns(t)
		change(&a)
		if res := s.act(t.Context(), a); !strings.Contains(res.Err, "machine itself") {
			t.Errorf("from %s: %+v", who, res)
		}
	}
	st, _ := handsLife(t)
	st.Home = home
	for _, console := range []bool{false, true} {
		a := fromStokerAct(proto.AccountMCPSignIns, copySignIns(t).Text)
		a.Console = console
		if res := st.act(t.Context(), a); res.Err != noAccounts {
			t.Errorf("from the stoker (console %v): %+v", console, res)
		}
	}
	if b, err := os.ReadFile(signIns); !os.IsNotExist(err) {
		t.Errorf("a sign-in came (%v): %s", err, b)
	}
}

func TestCopyMCPSignInsRefusalsNameTheFix(t *testing.T) {
	s, _, home := accountTest(t)
	homeSignIn(t, home)
	for want, n := range map[string]proto.AccountAct{
		"default is where the sign-ins come from: pick another account":         {Agent: "claude", Name: "default"},
		"codex accounts share the default's config: pick a Claude Code account": {Agent: "codex", Name: "default"},
		"no claude account nope": {Agent: "claude", Name: "nope"},
	} {
		if res := s.act(t.Context(), accountAct(t, proto.AccountMCPSignIns, n)); !res.Refused || !strings.Contains(res.Err, want) {
			t.Errorf("%+v: %+v, want %q", n, res, want)
		}
	}
	work := accounts.Folder(home, "claude", "work")
	unlock, err := s.holdAccount("claude", &onAccount{name: "work", folder: work})
	if err != nil {
		t.Fatal(err)
	}
	if res := s.act(t.Context(), copySignIns(t)); !res.Refused || res.Err != "a start holds work: press c again when it ends" {
		t.Errorf("a held account: %+v", res)
	}
	unlock()
	writeTest(t, filepath.Join(home, ".claude", ".credentials.json"), `{"mcpOAuth":`)
	if res := s.act(t.Context(), copySignIns(t)); res.Err == "" || res.Refused {
		t.Errorf("a home file that does not read: %+v", res)
	}
}

func TestAccountRemove(t *testing.T) {
	s, _, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	snap := lifeSnap(false)
	snap.Sessions[0].AccountDir = folder
	s.publish(snap, func(state.Doc) {})
	remove := accountAct(t, proto.AccountRemove, proto.AccountAct{Agent: "claude", Name: "work"})
	if res := s.act(t.Context(), remove); !strings.Contains(res.Err, "1 session runs on work") {
		t.Errorf("err %q while a session runs", res.Err)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("removed while a session runs")
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	if res := s.act(t.Context(), remove); res.Err != "" || res.Note != "work is removed: its conversations stay in ~/.claude" {
		t.Errorf("remove = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(home, ".matchblox", "removed", "claude", "work")); err != nil {
		t.Errorf("the rest of the account: %v", err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if res := s.act(t.Context(), accountAct(t, proto.AccountRemove, proto.AccountAct{Agent: "claude", Name: "default"})); res.Err == "" {
		t.Error("default was removed")
	}
}

// A joined account's folder holds links only: its conversations are in the
// agent's home, and the removed folder is no copy of them.
func TestRemovingAJoinedAccountSaysWhereItsConversationsAre(t *testing.T) {
	s, _, home := accountTest(t)
	prepared(t, home, "claude", "work")
	prepared(t, home, "codex", "team")
	ownHistory(t, home, "claude", "older")
	for _, c := range []struct{ agent, name, want string }{
		{"claude", "work", "work is removed: its conversations stay in ~/.claude"},
		{"codex", "team", "team is removed: its conversations stay in ~/.codex"},
		{"claude", "older", "older is removed: its conversations are in ~/.matchblox/removed/claude/older"},
	} {
		res := s.act(t.Context(), accountAct(t, proto.AccountRemove, proto.AccountAct{Agent: c.agent, Name: c.name}))
		if res.Err != "" || res.Note != c.want {
			t.Errorf("%s: %+v, want the note %q", c.name, res, c.want)
		}
	}
	if b, err := os.ReadFile(filepath.Join(home, ".matchblox", "removed", "claude", "older", "projects", "p", "c1.jsonl")); err != nil || string(b) != "one\n" {
		t.Errorf("the conversation of an account that never joined = %q, %v", b, err)
	}
}

// ownHistory gives an account folder a conversation of its own, as an
// account made before the shared history holds.
func ownHistory(t *testing.T, home, agent, name string) string {
	t.Helper()
	folder := accounts.Folder(home, agent, name)
	writeTest(t, filepath.Join(folder, "projects", "p", "c1.jsonl"), "one\n")
	return folder
}

func noteOf(t *testing.T, s *Service, name string) string {
	t.Helper()
	for _, l := range s.State().Logins {
		if l.Agent == "claude" && l.Name == name {
			return l.Note
		}
	}
	t.Fatalf("no row of %s", name)
	return ""
}

// sampleOn publishes a sample with n sessions on folder, then lets the
// service join what can.
func sampleOn(s *Service, first bool, folders ...string) {
	snap := lifeSnap(false)
	for i, f := range folders {
		snap.Sessions[i].AccountDir = f
	}
	s.publish(snap, func(state.Doc) {})
	s.unifyWhenIdle(first)
	s.joinRun.wait()
	s.publish(snap, func(state.Doc) {})
}

func TestAnAccountWithARunningAgentIsNotUnified(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	idle := ownHistory(t, home, "claude", "work")
	sampleOn(s, true, folder)
	if fi, err := os.Lstat(filepath.Join(folder, "projects")); err != nil || !fi.IsDir() {
		t.Errorf("the history of an account with a session: %v, %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "projects", "p", "c1.jsonl")); err != nil {
		t.Errorf("the account with no session did not join at the start: %v", err)
	}
	if !accounts.Joined(home, "claude", idle) || accounts.Joined(home, "claude", folder) {
		t.Errorf("joined: idle %v, live %v", accounts.Joined(home, "claude", idle), accounts.Joined(home, "claude", folder))
	}
	if b, err := os.ReadFile(filepath.Join(folder, "projects", "p", "c1.jsonl")); err != nil || string(b) != "one\n" {
		t.Errorf("the conversation of the live account = %q, %v", b, err)
	}
}

func TestAnAccountJoinsWhenItsLastSessionEnds(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	sampleOn(s, true, folder, folder)
	sampleOn(s, false, folder)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined while one session still runs")
	}
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", folder) {
		t.Fatal("not joined after its last session ended")
	}
	if b, err := os.ReadFile(filepath.Join(home, ".claude", "projects", "p", "c1.jsonl")); err != nil || string(b) != "one\n" {
		t.Errorf("the conversation in the home = %q, %v", b, err)
	}
	if note := noteOf(t, s, "personal"); note != "" {
		t.Errorf("a joined account still says %q", note)
	}

	// A sample in which no session ended moves nothing.
	later := ownHistory(t, home, "claude", "work")
	sampleOn(s, false)
	if accounts.Joined(home, "claude", later) {
		t.Error("a sample with no session's end ran the move")
	}
}

func TestAWaitingAccountSaysSo(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	shared := prepared(t, home, "claude", "work")
	sampleOn(s, true, folder, shared)
	if got, want := noteOf(t, s, "personal"), "personal joins the shared history when its sessions end."; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	for _, name := range []string{"work", "default"} {
		if note := noteOf(t, s, name); note != "" {
			t.Errorf("%s shares its history and says %q", name, note)
		}
	}
}

// A sample that did not read its sessions shows none: that is no end of a
// session, at the service's start either.
func TestAMissedSampleJoinsNoAccount(t *testing.T) {
	missed := func(why string) sample.Snapshot {
		snap := lifeSnap(false)
		snap.Sessions, snap.Children, snap.Errors = nil, nil, []string{why}
		return snap
	}
	look := func(s *Service, snap sample.Snapshot, first bool) {
		s.publish(snap, func(state.Doc) {})
		s.unifyWhenIdle(first)
		s.joinRun.wait()
	}

	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	sampleOn(s, true, folder)
	look(s, missed("tmux: exit status 1"), false)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined after a sample that did not read tmux, with its session not seen to end")
	}
	sampleOn(s, false, folder)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined while its session runs, after a sample that missed")
	}
	look(s, missed("proc: open /proc: too many open files"), false)
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", folder) {
		t.Error("not joined after a good sample without its session")
	}

	s, _, home = accountTest(t)
	folder = ownHistory(t, home, "claude", "personal")
	look(s, missed("proc: open /proc: too many open files"), true)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined at a first sample that did not read the processes")
	}
	sampleOn(s, false, folder)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined under the session the next sample saw")
	}
	s, _, home = accountTest(t)
	folder = ownHistory(t, home, "claude", "personal")
	look(s, missed("tmux: exit status 1"), true)
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", folder) {
		t.Error("the join of the service's start is lost after a first sample that missed")
	}
}

// later moves the service's clock past the wait for another look at an
// account that an agent held.
func later(s *Service) {
	at := s.now().Add(joinAgainAfter)
	s.Now = func() time.Time { return at }
}

// The old agent of a switch writes the end of its turn after its pane has
// the move: it is no session of the sample, and its account does not join
// under it.
func TestAnOldAgentOfASwitchHoldsTheJoin(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	s.procs = runningProc(t, 101, 7)
	s.mu.Lock()
	s.handoffs = map[string]*handoffRun{"%1": {info: proto.HandoffRecord{ID: "h1", Pane: "%1"},
		old: sample.Session{Agent: "claude", Pane: "%1", PID: 101, Start: 7, AccountDir: folder}}}
	s.mu.Unlock()
	sampleOn(s, true)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined while the old agent of a switch runs")
	}
	if got, want := noteOf(t, s, "personal"), proto.JoinsLater("personal"); got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	sampleOn(s, false)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined at the next sample, the old agent still running")
	}
	s.procs = runningProc(t, 101, 8) // another process has its pid
	sampleOn(s, false)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("looked again before its time")
	}
	later(s)
	sampleOn(s, false) // no session ended: the service looks again by itself
	if !accounts.Joined(home, "claude", folder) {
		t.Error("not joined after the old agent ended")
	}
	if note := noteOf(t, s, "personal"); note != "" {
		t.Errorf("a joined account still says %q", note)
	}
}

// The pane of a switch shares the conversation as soon as the old agent
// has ended, and the sample shows no session on the account by then: the
// join leaves both accounts of the switch alone until the move has said
// what came of it.
func TestAJoinWaitsForAMoveUnderWay(t *testing.T) {
	s, _, home := accountTest(t)
	from, to := ownHistory(t, home, "claude", "older"), ownHistory(t, home, "claude", "work")
	dir := t.TempDir()
	s.moveBegins(dir, sample.Session{}, from, to)
	sampleOn(s, true)
	for name, folder := range map[string]string{"older": from, "work": to} {
		if accounts.Joined(home, "claude", folder) {
			t.Fatalf("%s joined while a move on it is under way", name)
		}
		if got, want := noteOf(t, s, name), proto.JoinsLater(name); got != want {
			t.Errorf("%s: note = %q, want %q", name, got, want)
		}
	}
	s.moveOver(dir)
	later(s)
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", from) || !accounts.Joined(home, "claude", to) {
		t.Error("not joined after the move said what came of it")
	}

	// A move that never says anything holds no account for good.
	late := ownHistory(t, home, "claude", "spare")
	s.moveBegins(t.TempDir(), sample.Session{}, late, to)
	at := s.now().Add(moveHolds)
	s.Now = func() time.Time { return at }
	sampleOn(s, true)
	if !accounts.Joined(home, "claude", late) {
		t.Error("a move with no word still holds its account after its time")
	}
}

// The old agent of a switch did not end, and the move said so: no session
// runs on either account, so each row names the pid that both wait for.
func TestAnAccountAStuckOldAgentHoldsNamesItsPid(t *testing.T) {
	s, _, home := accountTest(t)
	from, to := ownHistory(t, home, "claude", "older"), ownHistory(t, home, "claude", "work")
	s.procs = runningProc(t, 101, 7)
	old := sample.Session{Agent: "claude", Pane: "%1", PID: 101, Start: 7, AccountDir: from}
	s.mu.Lock()
	s.handoffs = map[string]*handoffRun{"%1": {info: proto.HandoffRecord{ID: "h1", Pane: "%1"}, old: old}}
	s.mu.Unlock()
	dir := t.TempDir()
	s.moveBegins(dir, old, from, to)
	s.moveOver(dir)
	sampleOn(s, true)
	for name, folder := range map[string]string{"older": from, "work": to} {
		if accounts.Joined(home, "claude", folder) {
			t.Fatalf("%s joined while the old agent of its switch runs", name)
		}
		if got, want := noteOf(t, s, name), name+" joins the shared history when pid 101 ends."; got != want {
			t.Errorf("%s: note = %q, want %q", name, got, want)
		}
	}
}

// An agent the sample does not list holds its folder: the account waits,
// says so, and joins by itself later.
func TestAnAccountAnUnseenAgentHoldsJoinsLater(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "personal")
	registry := filepath.Join(folder, "sessions", strconv.Itoa(os.Getpid())+".json")
	writeTest(t, registry, `{"sessionId":"c1"}`)
	sampleOn(s, true)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined under an agent its registry names")
	}
	// It is an agent, and ends by itself: nobody left it.
	if got, want := noteOf(t, s, "personal"), fmt.Sprintf("personal joins the shared history when pid %d (service.test) ends.", os.Getpid()); got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if err := os.Remove(registry); err != nil {
		t.Fatal(err)
	}
	later(s)
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", folder) {
		t.Error("not joined after the agent ended")
	}
}

// The join holds the folder while it moves the history, long across two
// file systems: a start in that time is told what holds the account.
func TestAStartDuringAJoinSaysSo(t *testing.T) {
	s, ran, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "work")
	done, err := s.holdForJoin("claude", &onAccount{name: "work", folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	start := newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work"})
	const want = "work joins the shared history now. Start it again in a moment."
	if res := s.act(t.Context(), start); res.Err != want || !res.Refused || len(*ran) != 0 {
		t.Errorf("a start during the join: %+v, ran %q, want the refusal %q", res, *ran, want)
	}
	done()
	if res := s.act(t.Context(), start); res.Err != "" {
		t.Errorf("a start after the join: %+v", res)
	}
}

const oneDiffers = "work keeps another version of a conversation in replaced-20261231-101500/differs. It may be the newer one: look, and move it back over ~/.claude/projects/p/c1.jsonl while no session runs on it."

// With no session to say which file is live, the file times decided, and
// they can be wrong: the row says that the copy may be the newer one, and
// how to put it back.
func TestTheRowOfACopyThatDiffersSaysHowToPutItBack(t *testing.T) {
	s, _, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	differs := filepath.Join(folder, "replaced-20261231-101500", "differs")
	writeTest(t, filepath.Join(differs, "projects", "p", "c1.jsonl"), "one\n")
	sampleOn(s, true)
	if got := noteOf(t, s, "work"); got != oneDiffers {
		t.Errorf("note = %q, want %q", got, oneDiffers)
	}
	writeTest(t, filepath.Join(differs, "projects", "p", "c1", "a.jsonl"), "side\n")
	writeTest(t, filepath.Join(differs, "projects", "q", "c2.jsonl"), "two\n")
	sampleOn(s, false)
	const several = "work keeps another version of 3 files in replaced-20261231-101500/differs. Some may be the newer ones: look, and move those back over the same paths in ~/.claude while no session runs on them."
	if got := noteOf(t, s, "work"); got != several {
		t.Errorf("with three: note = %q, want %q", got, several)
	}

	// A name from disk reaches the row as plain text.
	if err := os.RemoveAll(differs); err != nil {
		t.Fatal(err)
	}
	writeTest(t, filepath.Join(differs, "projects", "p\x1b[31m", "c1.jsonl"), "one\n")
	sampleOn(s, false)
	if got := noteOf(t, s, "work"); strings.ContainsAny(got, "\x1b\n") || !strings.Contains(got, "~/.claude/projects/p[31m/c1.jsonl") {
		t.Errorf("a hostile name: note = %q", got)
	}
}

// A copy that differs from the one kept is said as long as it is there:
// the folder says it, so a service that starts later says it too.
func TestAnAccountWithOlderCopiesSaysSo(t *testing.T) {
	s, _, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	aside := filepath.Join(folder, "replaced-20261231-101500")
	writeTest(t, filepath.Join(aside, "history.jsonl"), "typed\n")
	writeTest(t, filepath.Join(aside, "differs", "projects", "p", "c1.jsonl"), "one\n")
	sampleOn(s, true)
	if got, want := noteOf(t, s, "work"), oneDiffers; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if note := noteOf(t, s, "default"); note != "" {
		t.Errorf("default says %q", note)
	}
	if err := os.RemoveAll(filepath.Join(aside, "differs")); err != nil {
		t.Fatal(err)
	}
	sampleOn(s, false)
	if note := noteOf(t, s, "work"); note != "" {
		t.Errorf("with the copy gone it still says %q", note)
	}
}

// Anything that writes in an account folder can make a replaced-* folder,
// under any name: the row shows it as plain text only.
func TestTheRowOfACopyThatDiffersStaysPlain(t *testing.T) {
	s, _, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	differs := filepath.Join(folder, "replaced-x\x1b[31mred\a\nline\r", "differs")
	writeTest(t, filepath.Join(differs, "projects", "p", "c1.jsonl"), "one\n")
	sampleOn(s, true)
	plain := func(got string) {
		t.Helper()
		if !strings.Contains(got, "work keeps another version of ") || !strings.Contains(got, " in replaced-x[31mredline/differs. ") {
			t.Errorf("note = %q", got)
		}
		if strings.ContainsAny(got, "\x1b\a\n\r") {
			t.Errorf("the note carries a control character: %q", got)
		}
	}
	plain(noteOf(t, s, "work"))
	writeTest(t, filepath.Join(differs, "projects", "p", "c2.jsonl"), "two\n")
	sampleOn(s, false)
	plain(noteOf(t, s, "work"))
}

// A join that found two files that differ leaves the line on its row.
func TestAJoinThatReplacedAFileSaysSoAfterwards(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "work")
	writeTest(t, filepath.Join(home, ".claude", "projects", "p", "c1.jsonl"), "another\n")
	sampleOn(s, true)
	sampleOn(s, true)
	if !accounts.Joined(home, "claude", folder) {
		t.Fatal("not joined")
	}
	if got := noteOf(t, s, "work"); !strings.HasPrefix(got, "work keeps another version of a conversation in replaced-") || !strings.Contains(got, "/differs. ") {
		t.Errorf("note = %q", got)
	}
	if found, _ := filepath.Glob(filepath.Join(folder, "replaced-*", "differs", "projects", "p", "c1.jsonl")); len(found) != 1 {
		t.Errorf("the copy that differs = %q", found)
	}
}

// The typed lines went behind the home's, and the shorter duplicate is
// the start of the one kept: nothing is lost, and nothing is to look at.
func TestAJoinOfPlainHistorySaysNothing(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "work")
	writeTest(t, filepath.Join(folder, "history.jsonl"), "typed here\n")
	writeTest(t, filepath.Join(home, ".claude", "projects", "p", "c1.jsonl"), "one\ntwo\n")
	sampleOn(s, true)
	sampleOn(s, true)
	if !accounts.Joined(home, "claude", folder) {
		t.Fatal("not joined")
	}
	if found, _ := filepath.Glob(filepath.Join(folder, "replaced-*", "*")); len(found) == 0 {
		t.Fatal("nothing went aside: the test joins no duplicate")
	}
	if note := noteOf(t, s, "work"); note != "" {
		t.Errorf("a join of plain history says %q", note)
	}
}

// A history that cannot join stops nothing, and its account says why.
func TestAnAccountThatCannotJoinSaysWhy(t *testing.T) {
	s, _, home := accountTest(t)
	folder := accounts.Folder(home, "claude", "personal")
	writeTest(t, filepath.Join(home, "elsewhere", "p", "c1.jsonl"), "one\n")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(folder, "projects")); err != nil {
		t.Fatal(err)
	}
	other := ownHistory(t, home, "claude", "work")
	sampleOn(s, true)
	note := noteOf(t, s, "personal")
	if !strings.HasPrefix(note, "personal did not join the shared history: ") || !strings.Contains(note, "projects") {
		t.Errorf("note = %q", note)
	}
	if !accounts.Joined(home, "claude", other) {
		t.Error("one account's failure held another back")
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "personal"})); res.Err != "" {
		t.Errorf("a start on it: %q", res.Err)
	}
}
