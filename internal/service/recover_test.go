package service

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

const recSock = "/tmp/tmux-501/default"

// mainBranch: every folder is its own repository, on main.
func mainBranch(dir string) recovery.Checkout {
	return recovery.Checkout{Root: dir, Branch: "main", Ident: "origin " + dir}
}

// recoverTest is a service with a recovery record and a home where each
// agent is installed. Its record holds what the sessions of the first
// snapshot give it.
func recoverTest(t *testing.T, sessions ...sample.Session) (*Service, *[][]string) {
	t.Helper()
	s := newTest(t, time.Hour)
	s.Home = t.TempDir()
	rec, err := recovery.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec.Git = mainBranch
	s.Recovery = rec
	s.settle = time.Millisecond
	s.listPause = time.Nanosecond
	s.LookPath = func(bin string) (string, error) {
		switch bin {
		case "claude", "codex", sample.CursorAgent:
			return "/bin/" + bin, nil
		}
		return "", os.ErrNotExist
	}
	var ran [][]string
	s.Actions.Run = func(argv []string) error { ran = append(ran, argv); return nil }
	startedPanes(s) // each started agent runs: its pane is not dead
	publishOn(s, "100", sessions...)
	return s, &ran
}

// publishOn samples the sessions on the builder's server, whose pid is pid.
func publishOn(s *Service, pid string, sessions ...sample.Session) {
	var panes []sample.Pane
	for _, x := range sessions {
		panes = append(panes, sample.Pane{ID: x.Pane, Target: x.Target, Socket: recSock, Server: pid, ServerStart: "1" + pid})
	}
	panes = append(panes, sample.Pane{ID: "%99", Target: "shell:1.0", Socket: recSock, Server: pid, ServerStart: "1" + pid})
	s.publish(sample.Snapshot{At: time.Now(), Sessions: sessions, Panes: panes}, func(state.Doc) {})
}

// loseServer: the builder's server died, and a new one runs only a shell.
func loseServer(s *Service) { publishOn(s, "200") }

// agentIn is an agent with a saved history, in a folder that is there.
func agentIn(t *testing.T, s *Service, agent, id, name, pane string) sample.Session {
	t.Helper()
	dir := filepath.Join(s.Home, "src", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var history string
	switch agent {
	case "claude":
		history = filepath.Join(s.Home, ".claude", "projects", "-src-"+name, id+".jsonl")
	case "codex":
		history = filepath.Join(s.Home, ".codex", "sessions", "2026", "10", "28", "rollout-2026-10-28T09-00-00-"+id+".jsonl")
	}
	if history != "" {
		if err := os.MkdirAll(filepath.Dir(history), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(history, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return sample.Session{PID: 10, Agent: agent, SessionID: id, Name: name, Pane: pane, Target: name + ":1.0", Cwd: dir, Status: "idle"}
}

func recoverAct(t *testing.T, s *Service, r proto.Recover, from string) proto.Result {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return s.act(t.Context(), proto.Act{RecID: RecoverID, Confirm: "y", Text: string(b), From: from})
}

func rows(res proto.Result) map[string]proto.Recovered {
	m := map[string]proto.Recovered{}
	for _, r := range res.Recover {
		m[r.Name] = r
	}
	return m
}

func listPanesCalls(asked [][]string) int {
	n := 0
	for _, argv := range asked {
		if slices.Contains(argv, "list-panes") {
			n++
		}
	}
	return n
}

func newSessionCalls(ran [][]string) int {
	n := 0
	for _, argv := range ran {
		if slices.Contains(argv, "new-session") {
			n++
		}
	}
	return n
}

// TestTheServiceRecordsTheBuildersAgents: each sample writes the agents of
// the builder's server to the record, with their server. The stoker's
// server, an agent with no conversation yet and an agent recover cannot
// resume stay out.
func TestTheServiceRecordsTheBuildersAgents(t *testing.T) {
	s := newTest(t, time.Hour)
	rec, err := recovery.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec.Git = mainBranch
	s.Recovery = rec
	in := []sample.Session{
		{Agent: "claude", SessionID: "c1", Pane: "%3", Target: "api:1.0", Cwd: "/src/api"},
		{Agent: sample.CursorAgent, SessionID: "u1", Pane: "%4", Target: "web:1.0", Cwd: "/src/web"},
		{Agent: "codex", SessionID: "x1", Pane: "%1@" + sample.StokerServer, Target: "stoker:1.0", Cwd: "/src"},
		{Agent: "claude", Pane: "%5", Target: "new:1.0", Cwd: "/src"},
		{Agent: "opencode", SessionID: "o1", Pane: "%6", Target: "oc:1.0", Cwd: "/src"},
	}
	publishOn(s, "100", in...)
	got := rec.List()
	if len(got) != 2 || got[0].ConversationID != "c1" || got[1].ConversationID != "u1" {
		t.Fatalf("the record holds %+v, want c1 and u1", got)
	}
	if e := got[0]; e.Session != "api" || e.Socket != recSock || e.ServerPID != "100" || e.ServerStart != "1100" || e.Repo != "/src/api" || e.Ident != "origin /src/api" {
		t.Fatalf("the entry is %+v", e)
	}
}

// TestRecoverPreviewsWithoutChange: with no All and no Names, recover
// tells each entry's state and runs nothing.
func TestRecoverPreviewsWithoutChange(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", api, web)
	web.Pane, web.Target = "%0", "web:1.0"
	publishOn(s, "200", web) // the server died; web was started again by hand
	res := recoverAct(t, s, proto.Recover{}, "")
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	r := rows(res)
	if r["api"].State != proto.RecoverReady || r["web"].State != proto.RecoverLive {
		t.Fatalf("rows %+v", res.Recover)
	}
	if len(*ran) != 0 {
		t.Fatalf("a preview ran %q", *ran)
	}
}

// TestRecoverReopensEachConversationOnce: after the server loss, recover
// reopens each conversation in its folder, in a tmux session of its name,
// with no prompt. A second recover finds them live and starts nothing.
func TestRecoverReopensEachConversationOnce(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	ui := agentIn(t, s, sample.CursorAgent, "u1", "ui", "%5")
	publishOn(s, "100", api, web, ui)
	loseServer(s)
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	pre := "env -u GIT_TERMINAL_PROMPT -u GIT_SSH_COMMAND -u MATCHBLOX_HOME tmux new-session -d"
	want := []string{
		pre + " -s api -n api -c " + api.Cwd + " claude --resume c1",
		pre + " -s ui -n ui -c " + ui.Cwd + " cursor-agent --resume u1",
		pre + " -s web -n web -c " + web.Cwd + " codex resume x1",
	}
	if len(*ran) != len(want) {
		t.Fatalf("ran %q", *ran)
	}
	for i, argv := range *ran {
		if got := strings.Join(argv, " "); got != want[i] {
			t.Errorf("step %d:\n got %s\nwant %s", i, got, want[i])
		}
		if slices.Contains(argv, "respawn-pane") {
			t.Errorf("step %d respawns a pane: recover opens a session", i)
		}
	}
	for _, r := range res.Recover {
		if r.State != proto.RecoverReopened || r.As != r.Name {
			t.Errorf("row %+v", r)
		}
	}
	if r := rows(res)["ui"]; !strings.Contains(r.Why, "history not checked") {
		t.Errorf("a Cursor row does not say its history is not checked: %+v", r)
	}

	// The reopened agents show in the next sample.
	api.Pane, web.Pane, ui.Pane = "%0", "%1", "%2"
	publishOn(s, "200", api, web, ui)
	*ran = nil
	res = recoverAct(t, s, proto.Recover{All: true}, "")
	if len(*ran) != 0 {
		t.Fatalf("a second recover ran %q", *ran)
	}
	for _, r := range res.Recover {
		if r.State != proto.RecoverLive {
			t.Errorf("after reopening, row %+v", r)
		}
	}
	if n := len(s.Recovery.List()); n != 3 {
		t.Fatalf("the record holds %d entries, want 3", n)
	}
}

// TestRecoverSaysWhyItCannot: an entry that cannot reopen says its cause
// and the fix, and recover reopens the others.
func TestRecoverSaysWhyItCannot(t *testing.T) {
	s, ran := recoverTest(t)
	gone := agentIn(t, s, "claude", "c1", "gone", "%1")
	nohist := agentIn(t, s, "claude", "c2", "nohist", "%2")
	moved := agentIn(t, s, "claude", "c3", "moved", "%3")
	open := agentIn(t, s, "claude", "c4", "open", "%4")
	ok := agentIn(t, s, "claude", "c5", "ok", "%5")
	publishOn(s, "100", gone, nohist, moved, open, ok)
	loseServer(s)

	must(t, os.RemoveAll(gone.Cwd))
	must(t, os.RemoveAll(filepath.Join(s.Home, ".claude", "projects", "-src-nohist")))
	s.Recovery.Git = func(dir string) recovery.Checkout {
		c := mainBranch(dir)
		if dir == moved.Cwd {
			c.Branch = "other"
		}
		return c
	}
	reg := filepath.Join(s.Home, ".claude", "sessions", strconv.Itoa(os.Getpid())+".json")
	must(t, os.MkdirAll(filepath.Dir(reg), 0o700))
	must(t, os.WriteFile(reg, []byte(`{"sessionId":"c4"}`), 0o600))
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)
	for name, want := range map[string]string{
		"gone":   "matchblox recover gone --dir ",
		"nohist": "no saved history",
		"moved":  "is on branch other now, not main",
		"open":   "open in another process (pid " + strconv.Itoa(os.Getpid()) + ")",
	} {
		if r[name].State != proto.RecoverCannot || !strings.Contains(r[name].Why, want) {
			t.Errorf("%s: %+v, want a cannot that says %q", name, r[name], want)
		}
	}
	if r["ok"].State != proto.RecoverReopened || len(*ran) != 1 {
		t.Errorf("ok: %+v, ran %q", r["ok"], *ran)
	}
}

// TestRecoverNamesTheMissingCLI: an agent that is not installed now cannot
// reopen, and the row says to install it.
func TestRecoverNamesTheMissingCLI(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	s.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "codex is not installed") {
		t.Fatalf("row %+v", r)
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

// TestRecoverTakesAMovedFolder: --dir gives a session's folder its new
// place. The conversation reopens there when it is the same branch.
func TestRecoverTakesAMovedFolder(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	to := filepath.Join(s.Home, "elsewhere")
	must(t, os.Rename(api.Cwd, to))
	s.Recovery.Git = func(dir string) recovery.Checkout { // the clone moved: same repository
		return recovery.Checkout{Root: dir, Branch: "main", Ident: "origin " + api.Cwd}
	}
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}, Dirs: map[string]string{"api": to}}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverReopened || r.Dir != to {
		t.Fatalf("row %+v", r)
	}
	if len(*ran) != 1 || !strings.Contains(strings.Join((*ran)[0], " "), " -c "+to+" ") {
		t.Fatalf("ran %q", *ran)
	}
}

// TestRecoverTakesAFreeName: a tmux session of the entry's name is there
// already, with no agent of the conversation. The reopened one takes a
// free name.
func TestRecoverTakesAFreeName(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	s.publish(sample.Snapshot{At: time.Now(), Panes: []sample.Pane{{ID: "%0", Target: "api:1.0", Socket: recSock, Server: "200"}}}, func(state.Doc) {})
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverReopened || r.As != "api-2" {
		t.Fatalf("row %+v", r)
	}
	if len(*ran) != 1 || !strings.Contains(strings.Join((*ran)[0], " "), " -s api-2 -n api-2 ") {
		t.Fatalf("ran %q", *ran)
	}
}

// TestRecoverIsTheBuilders: an agent's pane may preview, but only the
// builder reopens: recover starts agents.
func TestRecoverIsTheBuilders(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	web := agentIn(t, s, "claude", "c2", "web", "%4")
	publishOn(s, "100", api, web)
	web.Pane = "%0"
	publishOn(s, "200", web)
	if res := recoverAct(t, s, proto.Recover{}, "%0"); res.Err != "" || len(res.Recover) != 2 {
		t.Fatalf("a preview from an agent's pane: %+v", res)
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "%0")
	if res.Err != notTheBuilders || len(*ran) != 0 {
		t.Fatalf("a reopen from an agent's pane: %+v, ran %q", res, *ran)
	}
}

// TestRecoverRefusesAnUnknownName: a name not in the record reopens
// nothing and says how to list the names.
func TestRecoverRefusesAnUnknownName(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	res := recoverAct(t, s, proto.Recover{Names: []string{"apx"}}, "")
	if !strings.Contains(res.Err, "apx") || !strings.Contains(res.Err, "matchblox recover") || len(*ran) != 0 {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
}

// TestRecoverRefusesAFolderOfAnotherRepository: --dir names a folder of
// another repository on the same branch. The conversation does not reopen
// there.
func TestRecoverRefusesAFolderOfAnotherRepository(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	other := filepath.Join(s.Home, "other")
	must(t, os.MkdirAll(other, 0o700))
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}, Dirs: map[string]string{"api": other}}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "is another repository than "+api.Cwd) {
		t.Fatalf("row %+v", r)
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

// TestRecoverRefusesARelativeDir: the service does not know the builder's
// folder, so a --dir that is not a full path reopens nothing.
func TestRecoverRefusesARelativeDir(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}, Dirs: map[string]string{"api": "."}}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "not a full path") || len(*ran) != 0 {
		t.Fatalf("row %+v, ran %q", r, *ran)
	}
}

// TestRecoverRefusesASessionItCannotSignInAgain: a session that ran on
// Bedrock, Vertex or an API key got its sign-in from the shell. recover
// cannot give it again, so it does not reopen the conversation on the
// builder's default sign-in.
func TestRecoverRefusesASessionItCannotSignInAgain(t *testing.T) {
	s, ran := recoverTest(t)
	bed := agentIn(t, s, "claude", "c1", "bed", "%3")
	bed.Provider = "bedrock"
	key := agentIn(t, s, "claude", "c2", "key", "%4")
	key.Account, key.EnvAPIKey = "a@b.c · Max", true // signed in, and a key in the shell wins
	stored := agentIn(t, s, "codex", "x1", "stored", "%5")
	stored.Account = "API key" // codex login --api-key: in auth.json, so it signs in again
	publishOn(s, "100", bed, key, stored)
	loseServer(s)
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)
	if r["bed"].State != proto.RecoverCannot || !strings.Contains(r["bed"].Why, "bedrock") || !strings.Contains(r["bed"].Why, "claude --resume c1") {
		t.Errorf("bed: %+v", r["bed"])
	}
	if r["key"].State != proto.RecoverCannot || !strings.Contains(r["key"].Why, "API key") || !strings.Contains(r["key"].Why, "claude --resume c2") {
		t.Errorf("key: %+v", r["key"])
	}
	if r["stored"].State != proto.RecoverReopened || len(*ran) != 1 {
		t.Fatalf("a Codex with its key in auth.json: %+v, ran %q", r["stored"], *ran)
	}
}

// TestRecoverByNameAnswersForThoseNames: matchblox recover api answers for
// api only, so another entry that cannot reopen does not fail it.
func TestRecoverByNameAnswersForThoseNames(t *testing.T) {
	s, _ := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	old := agentIn(t, s, "claude", "c2", "old", "%4")
	publishOn(s, "100", api, old)
	loseServer(s)
	must(t, os.RemoveAll(old.Cwd))
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}}, "")
	if len(res.Recover) != 1 || res.Recover[0].Name != "api" || res.Recover[0].State != proto.RecoverReopened {
		t.Fatalf("rows %+v", res.Recover)
	}
}

// TestRecoverTwiceBeforeASampleStartsNothing: a second recover comes
// before a sample shows the reopened agents, or the sample shows the pane
// before the agent's id. It starts no second agent.
func TestRecoverTwiceBeforeASampleStartsNothing(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	recoverAct(t, s, proto.Recover{All: true}, "")
	if len(*ran) != 1 {
		t.Fatalf("ran %q", *ran)
	}
	api.Pane, api.SessionID = "%0", "" // the sample sees the pane, not yet the id
	publishOn(s, "200", api)
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if len(*ran) != 1 || rows(res)["api"].State != proto.RecoverLive {
		t.Fatalf("a second recover: %+v, ran %q", res.Recover, *ran)
	}
}

// TestRecoverSaysWhenTheAgentExitsAtOnce: tmux started the session, but
// the agent exited and took it along. The row says so, with the command
// to run to see why, and the conversation does not count as live.
func TestRecoverSaysWhenTheAgentExitsAtOnce(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	s.TmuxOut = func([]string) (string, error) { return "", nil }
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)["web"]
	if r.State != proto.RecoverCannot || !strings.Contains(r.Why, "codex exited at once: run cd "+web.Cwd+" && codex resume x1") {
		t.Fatalf("row %+v", r)
	}
	if live, _ := s.recoverLive(); live[conversation("codex", "x1")] {
		t.Fatal("an agent that exited counts as live")
	}
}

// TestRecoverDoesNotTreatAListFailureAsExited: list-panes failed after
// new-session. That is not "the agent exited"; recover must not kill the
// session and must not say to run the agent by hand as if it died.
func TestRecoverDoesNotTreatAListFailureAsExited(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		return "", &exec.ExitError{}
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)["web"]
	if r.State != proto.RecoverCannot || r.Why != "Recover didn’t hear back · ⏎ retry" || strings.Contains(r.Why, "exited at once") {
		t.Fatalf("row %+v", r)
	}
	if live, _ := s.recoverLive(); live[conversation("codex", "x1")] {
		t.Fatal("a list failure counts as live")
	}
	for _, argv := range asked {
		if slices.Contains(argv, "kill-session") {
			t.Fatalf("killed after a list failure: %q", argv)
		}
	}
}

// TestRecoverListGlitchThenLiveReopens: the first two lists fail, the
// third shows a live session. Recover reopened it and never showed the CTA.
func TestRecoverListGlitchThenLiveReopens(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var n int
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		if !slices.Contains(argv, "list-panes") {
			return "", nil
		}
		n++
		if n < 3 {
			return "", &exec.ExitError{}
		}
		return paneLine("%42", "web:1.1", 1, "/dev/pts/9", false), nil
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)["web"]
	if r.State != proto.RecoverReopened || r.Why != "" {
		t.Fatalf("row %+v", r)
	}
	if listPanesCalls(asked) != 3 {
		t.Fatalf("list-panes %d, want 3; asked %q", listPanesCalls(asked), asked)
	}
}

// TestRecoverListGlitchGivesRetryCTA: three list errors. The row cannot
// with the retry Why, Start ran once, the session was not killed, and
// the conversation is not live.
func TestRecoverListGlitchGivesRetryCTA(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		return "", &exec.ExitError{}
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)["web"]
	if r.State != proto.RecoverCannot || r.Why != "Recover didn’t hear back · ⏎ retry" {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
	if live, _ := s.recoverLive(); live[conversation("codex", "x1")] {
		t.Fatal("a list failure counts as live")
	}
	for _, argv := range asked {
		if slices.Contains(argv, "kill-session") {
			t.Fatalf("killed after a list failure: %q", argv)
		}
	}
}

// TestRecoverListSucceedsOnFirstTryListsOnce: a live pane on the first
// list is reopened, and recover does not list again.
func TestRecoverListSucceedsOnFirstTryListsOnce(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		if slices.Contains(argv, "list-panes") {
			return paneLine("%42", "web:1.1", 1, "/dev/pts/9", false), nil
		}
		return "", nil
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("row %+v", r)
	}
	if listPanesCalls(asked) != 1 {
		t.Fatalf("list-panes %d, want 1; asked %q", listPanesCalls(asked), asked)
	}
}

// TestRecoverNoServerIsExitedAtOnce: no server is an empty list, not a
// ListStrict error. Recover takes today's exited-at-once path, one list.
func TestRecoverNoServerIsExitedAtOnce(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		return "", &exec.ExitError{Stderr: []byte("no server running on /tmp/tmux-1000/default\n")}
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	r := rows(res)["web"]
	if r.State != proto.RecoverCannot || !strings.Contains(r.Why, "exited at once") {
		t.Fatalf("row %+v", r)
	}
	if r.Why == "Recover didn’t hear back · ⏎ retry" {
		t.Fatal("no-server used the list-retry CTA")
	}
	if listPanesCalls(asked) != 1 {
		t.Fatalf("list-panes %d, want 1; asked %q", listPanesCalls(asked), asked)
	}
}

// TestRecoverMissingAgentHasNoListRetry: a missing binary cannot reopen
// before Start. Recover does not list panes.
func TestRecoverMissingAgentHasNoListRetry(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	s.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		return "", nil
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "codex is not installed") {
		t.Fatalf("row %+v", r)
	}
	if listPanesCalls(asked) != 0 {
		t.Fatalf("list-panes %d, want 0; asked %q", listPanesCalls(asked), asked)
	}
}

func recoverUntilListCTA(t *testing.T) (*Service, *[][]string, *[][]string) {
	t.Helper()
	s, ran := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		return "", &exec.ExitError{}
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || r.Why != recoverListRetryWhy {
		t.Fatalf("cta %+v", r)
	}
	return s, ran, &asked
}

// TestRecoverRetryAfterListCTADoesNotStartAgain: ⏎ after the CTA lists
// again and does not start a second session.
func TestRecoverRetryAfterListCTADoesNotStartAgain(t *testing.T) {
	s, ran, asked := recoverUntilListCTA(t)
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || r.Why != recoverListRetryWhy {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
	if listPanesCalls(*asked) != 6 {
		t.Fatalf("list-panes %d, want 6; asked %q", listPanesCalls(*asked), *asked)
	}
}

// TestRecoverRetryAfterListCTAReopensWhenListWorks: a later live list
// after the CTA is reopened, with no second start.
func TestRecoverRetryAfterListCTAReopensWhenListWorks(t *testing.T) {
	s, ran, _ := recoverUntilListCTA(t)
	s.TmuxOut = func(argv []string) (string, error) {
		if slices.Contains(argv, "list-panes") {
			return paneLine("%42", "web:1.1", 1, "/dev/pts/9", false), nil
		}
		return "", nil
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverReopened || r.Why != "" {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
}

// TestRecoverRetryAfterListCTAExitedAtOnce: a later dead pane after the
// CTA is today's exited-at-once path, and recover still kills that session.
func TestRecoverRetryAfterListCTAExitedAtOnce(t *testing.T) {
	s, ran, _ := recoverUntilListCTA(t)
	var asked [][]string
	s.TmuxOut = func(argv []string) (string, error) {
		asked = append(asked, argv)
		if slices.Contains(argv, "list-panes") {
			return paneLine("%7", "web:0.0", 1, "/dev/pts/7", true), nil
		}
		return "", nil
	}
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "exited at once") {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
	if !slices.ContainsFunc(asked, func(argv []string) bool {
		return slices.Equal(argv, []string{"tmux", "kill-session", "-t", "=web"})
	}) {
		t.Fatalf("no kill-session of web: %q", asked)
	}
}

// TestRecoverRetryAfterListCTADoesNotWaitSettle: confirm lists at once
// and does not wait recoverSettle.
func TestRecoverRetryAfterListCTADoesNotWaitSettle(t *testing.T) {
	s, _, _ := recoverUntilListCTA(t)
	s.settle = time.Hour
	s.TmuxOut = func(argv []string) (string, error) {
		if slices.Contains(argv, "list-panes") {
			return paneLine("%42", "web:1.1", 1, "/dev/pts/9", false), nil
		}
		return "", nil
	}
	done := make(chan proto.Result, 1)
	go func() { done <- recoverAct(t, s, proto.Recover{All: true}, "") }()
	select {
	case res := <-done:
		if r := rows(res)["web"]; r.State != proto.RecoverReopened {
			t.Fatalf("row %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("confirm waited settle")
	}
}

// TestRecoverRetryAfterListCTAListsAs: Start took web-2. Confirm lists
// that session, not web.
func TestRecoverRetryAfterListCTAListsAs(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	s.publish(sample.Snapshot{At: time.Now(), Panes: []sample.Pane{{ID: "%0", Target: "web:1.0", Socket: recSock, Server: "200"}}}, func(state.Doc) {})
	s.TmuxOut = func([]string) (string, error) { return "", &exec.ExitError{} }
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || r.As != "web-2" || r.Why != recoverListRetryWhy {
		t.Fatalf("cta %+v", r)
	}
	s.TmuxOut = func(argv []string) (string, error) {
		if slices.Contains(argv, "list-panes") {
			return paneLine("%42", "web-2:1.1", 1, "/dev/pts/9", false), nil
		}
		return "", nil
	}
	res = recoverAct(t, s, proto.Recover{All: true}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverReopened || r.As != "web-2" {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
}

// TestRecoverPreviewAfterListCTAIsLiveWhenSampleShowsIt: the list glitch
// passed and a sample now shows the agent. Preview says live, not the CTA.
func TestRecoverPreviewAfterListCTAIsLiveWhenSampleShowsIt(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "codex", "x1", "web", "%4")
	publishOn(s, "100", web)
	loseServer(s)
	s.TmuxOut = func([]string) (string, error) { return "", &exec.ExitError{} }
	if r := rows(recoverAct(t, s, proto.Recover{All: true}, ""))["web"]; r.Why != recoverListRetryWhy {
		t.Fatalf("cta %+v", r)
	}
	web.Pane = "%0"
	publishOn(s, "200", web)
	res := recoverAct(t, s, proto.Recover{}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverLive {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
}

// TestRecoverPreviewAfterListCTAKeepsWhy: a preview after the CTA stays
// cannot with that Why, not can reopen.
func TestRecoverPreviewAfterListCTAKeepsWhy(t *testing.T) {
	s, ran, _ := recoverUntilListCTA(t)
	res := recoverAct(t, s, proto.Recover{}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || r.Why != recoverListRetryWhy {
		t.Fatalf("row %+v", r)
	}
	if newSessionCalls(*ran) != 1 {
		t.Fatalf("new-session %d, ran %q", newSessionCalls(*ran), *ran)
	}
}

// TestRecoverEndsASessionWhoseAgentIsDead: tmux started the session, and
// remain-on-exit kept it with a dead pane. recover ends that session by its
// exact name, says the agent exited, and never respawns a pane. A session
// that is gone is not ended again.
func TestRecoverEndsASessionWhoseAgentIsDead(t *testing.T) {
	for _, c := range []struct {
		name, list string
		killed     bool
	}{
		{"dead pane", paneLine("%7", "web:0.0", 1, "/dev/pts/7", true), true},
		{"session gone", paneLine("%8", "other:0.0", 1, "/dev/pts/8", false), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, ran := recoverTest(t)
			web := agentIn(t, s, "codex", "x1", "web", "%4")
			publishOn(s, "100", web)
			loseServer(s)
			var asked [][]string
			s.TmuxOut = func(argv []string) (string, error) {
				asked = append(asked, argv)
				return c.list, nil
			}
			res := recoverAct(t, s, proto.Recover{All: true}, "")
			if r := rows(res)["web"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "codex exited at once") {
				t.Fatalf("row %+v", r)
			}
			killed := slices.ContainsFunc(asked, func(argv []string) bool {
				return slices.Equal(argv, []string{"tmux", "kill-session", "-t", "=web"})
			})
			if killed != c.killed {
				t.Errorf("kill-session of web: %v, want %v; tmux asked %q", killed, c.killed, asked)
			}
			for _, argv := range slices.Concat(*ran, asked) {
				if slices.Contains(argv, "respawn-pane") {
					t.Fatalf("recover respawned a pane: %q", argv)
				}
			}
		})
	}
}

// TestRecoverRefusesWhenGitDoesNotAnswer: git did not answer for the
// folder in time, so recover cannot check its checkout and reopens nothing.
// An entry whose checkout was never read takes no --dir either.
func TestRecoverRefusesWhenGitDoesNotAnswer(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	web := agentIn(t, s, "claude", "c2", "web", "%4")
	s.Recovery.Git = func(dir string) recovery.Checkout {
		if dir == web.Cwd {
			return recovery.Checkout{Unread: true}
		}
		return mainBranch(dir)
	}
	publishOn(s, "100", api, web)
	loseServer(s)
	s.Recovery.Git = func(string) recovery.Checkout { return recovery.Checkout{Unread: true} }
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "git did not answer") {
		t.Errorf("api: %+v", r)
	}
	other := filepath.Join(s.Home, "other")
	must(t, os.MkdirAll(other, 0o700))
	res = recoverAct(t, s, proto.Recover{Names: []string{"web"}, Dirs: map[string]string{"web": other}}, "")
	if r := rows(res)["web"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "git never answered") {
		t.Errorf("web: %+v", r)
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

// TestARecoveredAgentThatExitsLaterIsNotLive: a sample after recover has
// no session of the reopened name: the agent exited after recover looked.
// The next recover reopens it again instead of calling it live.
func TestARecoveredAgentThatExitsLaterIsNotLive(t *testing.T) {
	s, ran := recoverTest(t)
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	recoverAct(t, s, proto.Recover{All: true}, "")
	time.Sleep(time.Millisecond) // the next sample is after the reopen
	loseServer(s)
	res := recoverAct(t, s, proto.Recover{All: true}, "")
	if len(*ran) != 2 || rows(res)["api"].State != proto.RecoverReopened {
		t.Fatalf("rows %+v, ran %q", res.Recover, *ran)
	}
}

// TestRecoverRefusesDirForARepoWithNoIdentity: a repository with no origin
// and no commit has nothing that names it, so --dir cannot be checked.
func TestRecoverRefusesDirForARepoWithNoIdentity(t *testing.T) {
	s, ran := recoverTest(t)
	s.Recovery.Git = func(dir string) recovery.Checkout { return recovery.Checkout{Root: dir, Branch: "main"} }
	api := agentIn(t, s, "claude", "c1", "api", "%3")
	publishOn(s, "100", api)
	loseServer(s)
	other := filepath.Join(s.Home, "other")
	must(t, os.MkdirAll(other, 0o700))
	res := recoverAct(t, s, proto.Recover{Names: []string{"api"}, Dirs: map[string]string{"api": other}}, "")
	if r := rows(res)["api"]; r.State != proto.RecoverCannot || !strings.Contains(r.Why, "cannot tell") || len(*ran) != 0 {
		t.Fatalf("row %+v, ran %q", r, *ran)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// deadOn samples the sessions on the builder's server "100", where pane
// dead still shows, with its agent gone.
func deadOn(s *Service, dead string, sessions ...sample.Session) {
	panes := []sample.Pane{{ID: dead, Target: "web:1.0", Socket: recSock, Server: "100", ServerStart: "1100", Dead: true, DeadSignal: 9}}
	for _, x := range sessions {
		panes = append(panes, sample.Pane{ID: x.Pane, Target: x.Target, Socket: recSock, Server: "100", ServerStart: "1100"})
	}
	s.publish(sample.Snapshot{At: time.Now(), Sessions: sessions, Panes: panes}, func(state.Doc) {})
}

// TestRecordableKeepsPIDAndUnit: the entry names the agent's process and
// the cgroup unit it ran in, which tell later why it ended. The cgroup is
// read once for a process, not at each sample.
func TestRecordableKeepsPIDAndUnit(t *testing.T) {
	s, _ := recoverTest(t)
	reads := 0
	s.Cgroup = func(pid int) string {
		reads++
		if pid != 4242 {
			return ""
		}
		return "/user.slice/user-1000.slice/user@1000.service/app.slice/tmux-spawn-1.scope"
	}
	web := agentIn(t, s, "claude", "c1", "web", "%4")
	web.PID, web.Start = 4242, 7
	publishOn(s, "100", web)
	publishOn(s, "100", web)
	got := s.Recovery.List()
	if len(got) != 1 || got[0].PID != 4242 || got[0].Unit != "tmux-spawn-1.scope" {
		t.Fatalf("the record holds %+v, want pid 4242 in tmux-spawn-1.scope", got)
	}
	if reads != 1 {
		t.Fatalf("the cgroup was read %d times, want 1", reads)
	}
}

// TestRecoverFindsADeadPaneOnALiveServer: the agent in web died and tmux
// kept its pane, on a server that still runs (#565). recover lists web as
// ready, and recover web does not say it is not in the record.
func TestRecoverFindsADeadPaneOnALiveServer(t *testing.T) {
	s, _ := recoverTest(t)
	web := agentIn(t, s, "claude", "c1", "web", "%4")
	publishOn(s, "100", web)
	deadOn(s, "%4")
	s.mu.Lock()
	ended := s.lastEnded
	s.mu.Unlock()
	if len(ended) != 1 || ended[0].Session != "web" || !ended[0].Dead {
		t.Fatalf("ended %+v, want web, dead", ended)
	}
	if r := rows(recoverAct(t, s, proto.Recover{}, ""))["web"]; r.State != proto.RecoverReady {
		t.Fatalf("row %+v, want ready", r)
	}
	if res := recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""); strings.Contains(res.Err, "no session web") {
		t.Fatalf("recover web: %s", res.Err)
	}
}

// respawnCalls are the respawn-pane steps in ran.
func respawnCalls(ran [][]string) [][]string {
	var out [][]string
	for _, argv := range ran {
		if slices.Contains(argv, "respawn-pane") {
			out = append(out, argv)
		}
	}
	return out
}

// TestRecoverRespawnsADeadPane: the agent in web died and tmux kept its
// pane %4. recover web opens the conversation again in %4, not in a new
// session.
func TestRecoverRespawnsADeadPane(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "claude", "x1", "web", "%4")
	publishOn(s, "100", web)
	deadOn(s, "%4")
	respawned := false
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		respawned = respawned || slices.Contains(argv, "respawn-pane")
		return run(argv)
	}
	s.TmuxOut = func([]string) (string, error) {
		return paneLine("%4", "web:1.0", 1, "/dev/pts/4", !respawned), nil
	}
	r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]
	if r.State != proto.RecoverReopened || r.As != "web" {
		t.Fatalf("row %+v, want reopened as web", r)
	}
	steps := respawnCalls(*ran)
	if len(steps) != 1 {
		t.Fatalf("respawn steps %q, want 1; ran %q", steps, *ran)
	}
	argv := steps[0]
	i := slices.Index(argv, "respawn-pane")
	if !slices.Equal(argv[i:i+6], []string{"respawn-pane", "-k", "-t", "%4", "-c", web.Cwd}) ||
		!slices.Equal(argv[len(argv)-3:], []string{"claude", "--resume", "x1"}) {
		t.Fatalf("respawn step %q", argv)
	}
	if n := newSessionCalls(*ran); n != 0 {
		t.Fatalf("recover ran %d new-session steps, want 0: %q", n, *ran)
	}
}

// TestRecoverDoesNotRespawnALivePane: the last sample saw %4 dead, but it
// runs something again when recover looks right before the step. recover
// respawns nothing there and says why.
func TestRecoverDoesNotRespawnALivePane(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "claude", "x1", "web", "%4")
	publishOn(s, "100", web)
	deadOn(s, "%4")
	s.TmuxOut = func([]string) (string, error) {
		return paneLine("%4", "web:1.0", 1, "/dev/pts/4", false), nil
	}
	r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]
	if r.State != proto.RecoverCannot || !strings.Contains(r.Why, "%4 runs something again") {
		t.Fatalf("row %+v, want cannot: the pane runs something again", r)
	}
	if steps := respawnCalls(*ran); len(steps) != 0 {
		t.Fatalf("recover respawned a live pane: %q", steps)
	}
	if n := newSessionCalls(*ran); n != 0 {
		t.Fatalf("recover ran %d new-session steps, want 0", n)
	}
}

// TestRecoverUsesTheRecordedID: web ran x1 as pid 4242, then /clear moved it
// to x2 before the next sample. The agent's own registry for 4242 says x2,
// so recover resumes x2.
func TestRecoverUsesTheRecordedID(t *testing.T) {
	s, ran := recoverTest(t)
	web := agentIn(t, s, "claude", "x1", "web", "%4")
	agentIn(t, s, "claude", "x2", "web", "%4")
	web.PID = 4242
	publishOn(s, "100", web)
	deadOn(s, "%4")
	registry := filepath.Join(s.Home, ".claude", "sessions")
	must(t, os.MkdirAll(registry, 0o700))
	must(t, os.WriteFile(filepath.Join(registry, "4242.json"), []byte(`{"sessionId":"x2"}`), 0o600))
	respawned := false
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		respawned = respawned || slices.Contains(argv, "respawn-pane")
		return run(argv)
	}
	s.TmuxOut = func([]string) (string, error) {
		return paneLine("%4", "web:1.0", 1, "/dev/pts/4", !respawned), nil
	}
	r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]
	if r.State != proto.RecoverReopened {
		t.Fatalf("row %+v, want reopened", r)
	}
	steps := respawnCalls(*ran)
	if len(steps) != 1 || !slices.Equal(steps[0][len(steps[0])-3:], []string{"claude", "--resume", "x2"}) {
		t.Fatalf("respawn steps %q, want one that resumes x2", steps)
	}
}
