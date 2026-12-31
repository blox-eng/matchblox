package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/guard"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// lifeSessions are the builder's: work at rest in %1 (tmux session app,
// its only window), busy in %2 (session dev, one of two windows), a Codex
// one in %3. Each window carries its agent's name, as `new` and `r` name
// it.
func lifeSnap(busy bool) sample.Snapshot {
	return sample.Snapshot{At: night0, Sessions: []sample.Session{
		{Agent: "claude", PID: 101, Start: 7, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", SessionID: "s1", Name: "work", Status: "idle", Idle: 5 * time.Minute, Busy: busy},
		{Agent: "claude", PID: 102, Start: 7, Pane: "%2", Target: "dev:1.1", Cwd: "/work/app", SessionID: "s2", Name: "busy", Status: "busy", Busy: true},
		{Agent: "codex", PID: 103, Start: 7, Pane: "%3", Target: "cx:1.1", SessionID: "s3", Name: "cx", Status: "idle", Idle: time.Hour},
	}, Panes: []sample.Pane{
		{ID: "%1", Target: "app:1.1", Window: "work", Command: "claude"},
		{ID: "%2", Target: "dev:1.1", Window: "busy", Command: "claude"}, {ID: "%4", Target: "dev:2.1"},
		{ID: "%3", Target: "cx:1.1", Window: "cx", Command: "codex"},
		{ID: "%9@mbtest", Target: "stoker:1.1"},
	}}
}

// lifeTest is a service with the builder's sessions above, the steps it
// runs recorded, and the pane of a session it starts named by tmux.
func lifeTest(t *testing.T) (*Service, *[][]string) {
	t.Helper()
	s := newTest(t, time.Hour)
	s.StokerServer = "mbtest"
	s.LookPath = func(cmd string) (string, error) {
		if cmd == "opencode" {
			return "", exec.ErrNotFound
		}
		return "/usr/bin/" + cmd, nil
	}
	var mu sync.Mutex
	var ran [][]string
	s.Actions.Run = func(argv []string) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, argv)
		return nil
	}
	s.Capture = func([]string) map[string]string { return map[string]string{"%1": idleScreen, "%3": idleScreen} }
	startedPanes(s)
	s.publish(lifeSnap(false), func(state.Doc) {})
	return s, &ran
}

func consoleAct(id, text string) proto.Act {
	return proto.Act{RecID: id, Confirm: "y", Text: text, Console: true}
}

func TestKillEndsTheAgentAndItsPane(t *testing.T) {
	s, ran := lifeTest(t)
	res := s.act(t.Context(), consoleAct("kill:%1", ""))
	want := [][]string{{"tmux", "kill-pane", "-t", "%1"}, {"kill", "-TERM", "101"}}
	if res.Err != "" || !slices.EqualFunc(seatLaunches(*ran), want, slices.Equal) {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestKillNeedsTheTypedY(t *testing.T) {
	s, ran := lifeTest(t)
	a := consoleAct("kill:%1", "")
	a.Confirm = ""
	if res := s.act(t.Context(), a); res.Err != "needs confirm" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestKillAsksAgainWhileItWorks(t *testing.T) {
	s, ran := lifeTest(t)
	res := s.act(t.Context(), consoleAct("kill:%2", ""))
	if res.Err != "busy works: y again kills it mid-turn" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if res := s.act(t.Context(), consoleAct("kill:%2", KillAnyway)); res.Err != "" || len(*ran) != 2 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestKillNeverTheStokersSession(t *testing.T) {
	s, ran := lifeTest(t)
	snap := lifeSnap(false)
	snap.Sessions = append(snap.Sessions, sample.Session{Agent: "claude", PID: 109, Pane: "%9@mbtest", Name: "stoker", Status: "idle"})
	s.publish(snap, func(state.Doc) {})
	res := s.act(t.Context(), consoleAct("kill:%9@mbtest", KillAnyway))
	if res.Err != "the stoker is not killed here: Q on Machine › stoker quits it" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestKillAGoneSession(t *testing.T) {
	s, _ := lifeTest(t)
	if res := s.act(t.Context(), consoleAct("kill:%77", "")); res.Err != "no agent session in %77 any more" {
		t.Fatal(res.Err)
	}
}

func TestRenameNamesTmuxAndTheAgentAlike(t *testing.T) {
	s, ran := lifeTest(t)
	res := s.act(t.Context(), consoleAct("rename:%1", "ships-flake"))
	// The agent's /rename goes first: a guard that stops it leaves tmux
	// as it was, so the two names never part.
	want := [][]string{
		{"tmux", "send-keys", "-t", "%1", "-l", "--", "/rename ships-flake"},
		{"tmux", "send-keys", "-t", "%1", "Enter"},
		{"tmux", "rename-window", "-t", "%1", "ships-flake"},
		{"tmux", "rename-session", "-t", "%1", "ships-flake"},
	}
	if res.Err != "" || !slices.EqualFunc(seatLaunches(*ran), want, slices.Equal) {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestRenameKeepsASessionOfManyWindows(t *testing.T) {
	s, ran := lifeTest(t)
	snap := lifeSnap(false)
	snap.Sessions[1].Busy, snap.Sessions[1].Status = false, "idle"
	s.publish(snap, func(state.Doc) {})
	s.Capture = func([]string) map[string]string { return map[string]string{"%2": idleScreen} }
	if res := s.act(t.Context(), consoleAct("rename:%2", "two")); res.Err != "" {
		t.Fatal(res.Err)
	}
	for _, step := range *ran {
		if slices.Contains(step, "rename-session") {
			t.Fatalf("renamed dev, which holds two windows: %q", *ran)
		}
	}
}

func TestRenameRefusesABadOrTakenName(t *testing.T) {
	s, ran := lifeTest(t)
	for name, why := range map[string]string{
		"a.b": "a name is letters, digits, - and _, and starts with a letter or a digit",
		"dev": "a tmux session is named dev already: choose another name",
	} {
		if res := s.act(t.Context(), consoleAct("rename:%1", name)); res.Err != why {
			t.Errorf("%s: %q", name, res.Err)
		}
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

func TestRenameOfABusySessionWaitsForItsRest(t *testing.T) {
	s, ran := lifeTest(t)
	s.publish(lifeSnap(true), func(state.Doc) {})
	res := s.act(t.Context(), consoleAct("rename:%1", "later"))
	if res.Err != "" || len(*ran) != 0 || !slices.Equal(res.Skipped, []string{"work renames when it rests"}) {
		t.Fatalf("err %q skipped %q ran %q", res.Err, res.Skipped, *ran)
	}
	s.renameAtRest(t.Context()) // still busy
	if len(*ran) != 0 {
		t.Fatalf("ran while busy: %q", *ran)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	s.renameAtRest(t.Context())
	if len(*ran) != 4 || (*ran)[2][len((*ran)[2])-1] != "later" {
		t.Fatalf("ran %q", *ran)
	}
	s.renameAtRest(t.Context())
	if len(*ran) != 4 {
		t.Fatalf("renamed twice: %q", *ran)
	}
}

func TestRenameOfCodexIsTmuxOnly(t *testing.T) {
	s, ran := lifeTest(t)
	if res := s.act(t.Context(), consoleAct("rename:%3", "cx2")); res.Err != "" {
		t.Fatal(res.Err)
	}
	for _, step := range *ran {
		if slices.Contains(step, "send-keys") {
			t.Fatalf("typed into Codex: %q", *ran)
		}
	}
	if len(*ran) != 2 {
		t.Fatalf("ran %q", *ran)
	}
}

func newAct(t *testing.T, n proto.NewSession) proto.Act {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return consoleAct("new:session", string(b))
}

func TestNewStartsTheAgentInASessionOfItsName(t *testing.T) {
	s, ran := lifeTest(t)
	dir := t.TempDir()
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: "claude", Name: "fresh", First: "fix the flaky test"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	want := "tmux new-session -d -s fresh -n fresh -c " + dir + " claude --name fresh fix the flaky test"
	if !strings.HasSuffix(got, want) || !strings.HasPrefix(got, "env -u GIT_TERMINAL_PROMPT") || slices.Contains((*ran)[0], "-L") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewNamesItAfterItsDirectory(t *testing.T) {
	s, ran := lifeTest(t)
	dir := filepath.Join(t.TempDir(), "blox-api")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, "-s blox-api -n blox-api -c "+dir+" codex") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewAddsAWorktreeForABranch(t *testing.T) {
	s, ran := lifeTest(t)
	// git names the repository by its real path: macOS's temp dir is a link.
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(tmp, "blox-api")
	for _, c := range [][]string{{"init", "-q", repo}, {"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", c...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", err, out)
		}
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: repo, Branch: "feat/88-x", Agent: "claude"}))
	if res.Err != "" || len(*ran) != 2 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	wt := filepath.Join(filepath.Dir(repo), "blox-api-feat-88-x")
	if got, want := strings.Join(seatLaunch((*ran)[0]), " "), "git -c core.hooksPath=/dev/null -c core.fsmonitor=false -C "+repo+" worktree add --no-track -b feat/88-x "+wt+" HEAD"; got != want {
		t.Fatalf("ran %q, want %q", got, want)
	}
	if got := strings.Join(seatLaunch((*ran)[1]), " "); !strings.HasSuffix(got, "-s blox-api-feat-88-x -n blox-api-feat-88-x -c "+wt+" claude --name blox-api-feat-88-x") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewRefuses(t *testing.T) {
	s, ran := lifeTest(t)
	dir := t.TempDir()
	for why, n := range map[string]proto.NewSession{
		"a tmux session is named dev already: choose another name":                        {Where: dir, Agent: "claude", Name: "dev"},
		"opencode is not installed here":                                                  {Where: dir, Agent: "opencode", Name: "x"},
		"aider is not an agent matchblox starts: claude, codex, opencode or cursor-agent": {Where: dir, Agent: "aider", Name: "x"},
		"no directory " + dir + "/nope":                                                   {Where: dir + "/nope", Agent: "claude", Name: "x"},
		"a new session starts in a full path":                                             {Where: "rel", Agent: "claude", Name: "x"},
		"a new worktree needs a git repository: " + dir + " is none":                      {Where: dir, Branch: "b", Agent: "claude"},
		"a first message does not start with -":                                           {Where: dir, Agent: "claude", Name: "x", First: "--dangerously-skip-permissions"},
		"the first message must be one line, without control keys":                        {Where: dir, Agent: "claude", Name: "x", First: "a\nb"},
	} {
		if res := s.act(t.Context(), newAct(t, n)); res.Err != why {
			t.Errorf("want %q, got %q", why, res.Err)
		}
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

// The stoker's hands: kill waits for the builder's go unless the order
// gave kills, and is refused on a session that works, waits or is parked.

func handsLife(t *testing.T) (*Service, *[][]string) {
	t.Helper()
	s, ran := handsTest(t)
	startedPanes(s)
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Holds = hs
	return s, ran
}

func TestStokerKillWaitsForTheBuildersGo(t *testing.T) {
	s, ran := handsLife(t)
	res := s.act(t.Context(), fromStokerAct("kill:%1", ""))
	if res.Err != "the kill waits for the builder's go: it is on the card, y gives it" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	run := s.Stoker.View().Run
	e := run[len(run)-1]
	if e.Rule != stoker.RuleGo || e.State != stoker.StepWaits || e.Needs != "kill:%1" || e.Text != "stoker wants to kill work" {
		t.Fatalf("card %+v", e)
	}
	// Asked twice, the card asks once.
	s.act(t.Context(), fromStokerAct("kill:%1", ""))
	if n := len(s.Stoker.View().Run); n != len(run) {
		t.Fatalf("the card asks twice: %d steps, was %d", n, len(run))
	}
	if res := s.act(t.Context(), consoleAct("stoker:grant", e.ID)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := s.act(t.Context(), fromStokerAct("kill:%1", "")); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	// The go was good for one kill.
	s.publish(sample.Snapshot{At: night0, Sessions: []sample.Session{
		{Agent: "claude", Pane: "%1", SessionID: "s1", Name: "work", Status: "idle", Idle: 5 * time.Minute},
		{Agent: "claude", Pane: "%9@mbtest", SessionID: "s9", Name: "stoker", Status: "busy", Busy: true},
	}}, func(state.Doc) {})
	if res := s.act(t.Context(), fromStokerAct("kill:%1", "")); !strings.HasPrefix(res.Err, "the kill waits") {
		t.Fatalf("a second kill on one go: %q", res.Err)
	}
}

func TestStokerKillsWithTheKillsGo(t *testing.T) {
	s, ran := handsLife(t)
	if _, err := s.Stoker.Update(func(m stoker.Mode) (stoker.Mode, bool) {
		m.Order = &stoker.Order{ID: "run-1", State: stoker.OrderRunning, Grants: []string{"kill"}, At: night0, Went: night0}
		return m, true
	}); err != nil {
		t.Fatal(err)
	}
	if res := s.act(t.Context(), fromStokerAct("kill:%1", "")); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestStokerNeverKillsWorkWaitsOrParked(t *testing.T) {
	s, ran := handsLife(t)
	if _, err := s.Stoker.Update(func(m stoker.Mode) (stoker.Mode, bool) {
		m.Order = &stoker.Order{ID: "run-1", State: stoker.OrderRunning, Grants: []string{"kill"}, At: night0, Went: night0}
		return m, true
	}); err != nil {
		t.Fatal(err)
	}
	snap := sample.Snapshot{At: night0, Sessions: []sample.Session{
		{Agent: "claude", Pane: "%1", SessionID: "s1", Name: "work", Status: "busy", Busy: true},
		{Agent: "claude", Pane: "%5", SessionID: "s5", Name: "parked", Status: "idle", Idle: time.Hour},
		{Agent: "claude", Pane: "%9@mbtest", SessionID: "s9", Name: "stoker", Status: "busy", Busy: true},
	}}
	s.publish(snap, func(state.Doc) {})
	if err := s.Holds.Set(holds.Hold{SessionID: "s5", Pane: "%5", Name: "parked", By: holds.ByYou, At: night0}); err != nil {
		t.Fatal(err)
	}
	for pane, why := range map[string]string{
		"%1": "work works: the stoker kills only a session at rest",
		"%5": "parked by you: the stoker leaves it alone",
	} {
		if res := s.act(t.Context(), fromStokerAct("kill:"+pane, KillAnyway)); res.Err != why {
			t.Errorf("%s: %q", pane, res.Err)
		}
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

func TestStokerStartsSessionsOnTheBuildersServerAndDrivesThem(t *testing.T) {
	s, ran := handsLife(t)
	b, _ := json.Marshal(proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "n88", First: "work on #88"})
	res := s.act(t.Context(), fromStokerAct("new:session", string(b)))
	if res.Err != "" || len(*ran) != 1 || slices.Contains((*ran)[0], "-L") {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	es := s.Stoker.Entries()
	if e := es[len(es)-1]; !e.Ordered() || e.Pane != "%42" || e.Name != "n88" {
		t.Fatalf("not counted: %+v", e)
	}
	if !s.agentsPane(proto.Act{From: "%42"}) {
		t.Fatal("the session the stoker started is not one it drives")
	}
}

func TestStokerStartsNothingWithNoRun(t *testing.T) {
	s, ran := handsLife(t)
	if err := s.Stoker.Set(stoker.Mode{}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "n88"})
	for _, a := range []proto.Act{fromStokerAct("new:session", string(b)), fromStokerAct("kill:%1", ""), fromStokerAct("rename:%1", "x")} {
		if res := s.act(t.Context(), a); res.Err != "the stoker is off: no run" {
			t.Errorf("%s: %q", a.RecID, res.Err)
		}
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

func TestKillOfACodexAtRestTakesOneY(t *testing.T) {
	s, ran := lifeTest(t)
	if res := s.act(t.Context(), consoleAct("kill:%3", "")); res.Err != "" || len(*ran) != 2 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

// TestANewSessionIsSampledAtOnce: the service knows it made a pane, so it
// samples now instead of at the next tick.
func TestANewSessionIsSampledAtOnce(t *testing.T) {
	s, _ := lifeTest(t) // a tick of an hour
	var samples atomic.Int32
	s.sample = func() sample.Snapshot {
		samples.Add(1)
		snap := lifeSnap(false)
		snap.At = time.Now()
		return snap
	}
	ctx := run(t, s)
	c, _ := connect(t, ctx, s)
	snapshot(t, c)
	before := samples.Load()
	if r := act(t, c, "n", newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh"})); r.Err != "" {
		t.Fatalf("%+v", r)
	}
	deadline := time.Now().Add(2 * time.Second)
	for samples.Load() == before {
		if time.Now().After(deadline) {
			t.Fatal("no sample after the new session: it waits for the tick")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLaunchArgvOfEachAgent(t *testing.T) {
	for _, c := range []struct {
		bin, agent, first string
		want              []string
	}{
		{"claude", "claude", "go", []string{"claude", "--name", "work", "go"}},
		{"codex", "codex", "", []string{"codex"}},
		{"opencode", "opencode", "go", []string{"opencode", "--prompt", "go"}},
		{"agent", sample.CursorAgent, "go", []string{"agent", "--trust", "go"}},
		{"cursor-agent", sample.CursorAgent, "", []string{"cursor-agent", "--trust"}},
	} {
		if got := launchArgv(c.bin, c.agent, "work", c.first, true, nil); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: got %q, want %q", c.agent, c.first, got, c.want)
		}
	}
	// a folder the builder did not choose: Cursor asks
	if got, want := launchArgv("agent", sample.CursorAgent, "work", "go", false, nil), []string{"agent", "go"}; !slices.Equal(got, want) {
		t.Errorf("untrusted: got %q, want %q", got, want)
	}
}

func TestNewStartsCursor(t *testing.T) {
	for _, agent := range []string{"cursor-agent", "cursor"} {
		s, ran := lifeTest(t)
		dir := t.TempDir()
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: agent, Name: "fresh", First: "fix the build"}))
		if res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s: err %q ran %q", agent, res.Err, *ran)
		}
		if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, "-c "+dir+" cursor-agent --trust fix the build") {
			t.Errorf("%s: ran %q", agent, got)
		}
	}
}

// TestNewStartsCursorByAgentWhenOnlyThatIsInstalled: Cursor's installer
// adds both commands, a hand install may add only `agent`.
func TestNewStartsCursorByAgentWhenOnlyThatIsInstalled(t *testing.T) {
	s, ran := lifeTest(t)
	agent := cursorInstall(t)
	s.LookPath = func(cmd string) (string, error) {
		switch cmd {
		case "cursor-agent":
			return "", exec.ErrNotFound
		case "agent":
			return agent, nil
		}
		return "/usr/bin/" + cmd, nil
	}
	dir := t.TempDir()
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: "cursor-agent", Name: "fresh", First: "fix the build"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, "-c "+dir+" agent --trust fix the build") {
		t.Errorf("ran %q", got)
	}
	if !slices.Contains(s.startable(), "cursor-agent") {
		t.Errorf("startable %q, want cursor-agent", s.startable())
	}
}

// cursorInstall is Cursor's installer's `agent`: a link into its versions.
func cursorInstall(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "share", "cursor-agent", "versions", "2026.10.19-6bbf2c4", "cursor-agent")
	link := filepath.Join(home, ".local", "bin", "agent")
	for _, d := range []string{filepath.Dir(bin), filepath.Dir(link)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bin, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// TestAnotherAgentIsNotCursor: "agent" is a common name. Only Cursor's
// own counts for Cursor.
func TestAnotherAgentIsNotCursor(t *testing.T) {
	s, ran := lifeTest(t)
	other := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.LookPath = func(cmd string) (string, error) {
		switch cmd {
		case "cursor-agent":
			return "", exec.ErrNotFound
		case "agent":
			return other, nil
		}
		return "/usr/bin/" + cmd, nil
	}
	if slices.Contains(s.startable(), "cursor-agent") {
		t.Errorf("startable %q offers cursor-agent for another agent", s.startable())
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "cursor-agent", Name: "fresh"}))
	if res.Err != "cursor-agent is not installed here" || len(*ran) != 0 {
		t.Errorf("err %q ran %q, want it not installed", res.Err, *ran)
	}
}

// switchTest is lifeTest with holds kept and /work/app there.
func switchTest(t *testing.T) (*Service, *[][]string) {
	t.Helper()
	s, ran := lifeTest(t)
	s.IsDir = func(path string) bool { return path == "/work/app" }
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Holds = hs
	return s, ran
}

func switchAct(t *testing.T, pane string, n proto.SwitchAgent) proto.Act {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return consoleAct("switch:"+pane, string(b))
}

func TestSwitchRespawnsTheAgentInItsPane(t *testing.T) {
	s, ran := switchTest(t)
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}))
	want := [][]string{{"tmux", "respawn-pane", "-k", "-t", "%1", "-c", "/work/app",
		"env", "-u", "GIT_TERMINAL_PROMPT", "-u", "GIT_SSH_COMMAND", "-u", panes.HomeEnv, "codex", proto.DefaultHandoff}}
	if res.Err != "" || !slices.EqualFunc(seatLaunches(*ran), want, slices.Equal) {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	for _, step := range *ran {
		if slices.Contains(step, "kill-pane") || slices.Contains(step, "new-session") {
			t.Fatalf("a switch closed or opened a pane: %q", *ran)
		}
	}
}

func TestSwitchToClaudeKeepsTheName(t *testing.T) {
	s, ran := switchTest(t)
	snap := lifeSnap(false)
	snap.Sessions[2].Cwd = "/work/app"
	s.publish(snap, func(state.Doc) {})
	if res := s.act(t.Context(), switchAct(t, "%3", proto.SwitchAgent{Agent: "claude"})); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, " claude --name cx") {
		t.Fatalf("ran %q", got)
	}
}

// TestTheSeatKeepsItsNameThroughSwitches: the sampler names an agent that
// keeps no name of its own as its tmux window (see
// TestAnAgentWithoutANameIsCalledAsItsTmuxWindow). A seat whose window tmux names after its command is named for the switch,
// so Codex there reads as the seat, and a switch back starts Claude with
// the seat's name.
func TestTheSeatKeepsItsNameThroughSwitches(t *testing.T) {
	for _, c := range []struct {
		window string
		rename bool
	}{
		{"work", false},  // new and r name the window as the seat
		{"claude", true}, // tmux names it after the command it runs
	} {
		s, ran := switchTest(t)
		snap := lifeSnap(false)
		snap.Panes[0].Window = c.window
		s.publish(snap, func(state.Doc) {})
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
			t.Fatalf("%s: %+v", c.window, res)
		}
		steps := 1
		if c.rename {
			steps = 2
		}
		named := slices.Equal((*ran)[0], []string{"tmux", "rename-window", "-t", "%1", "work"})
		if named != c.rename || len(*ran) != steps {
			t.Fatalf("%s: ran %q", c.window, *ran)
		}
		// Codex runs in the seat, named as its window, which says work now.
		snap = lifeSnap(false)
		snap.Sessions[0] = sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", Name: "work", Status: "idle"}
		snap.Panes[0].Command = "codex"
		s.publish(snap, func(state.Doc) {})
		*ran = nil
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"})); res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s: back to claude: %+v ran %q", c.window, res, *ran)
		}
		if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, " claude --name work") {
			t.Fatalf("%s: back to claude ran %q", c.window, got)
		}
	}
}

func TestSwitchToCursorTrusts(t *testing.T) {
	s, ran := switchTest(t)
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "cursor", Handoff: "go on"})); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.HasSuffix(got, " cursor-agent --trust go on") {
		t.Fatalf("ran %q", got)
	}
}

func TestSwitchAsksAgainWhileItWorks(t *testing.T) {
	s, ran := switchTest(t)
	res := s.act(t.Context(), switchAct(t, "%2", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "busy works: y again switches it mid-turn" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if res := s.act(t.Context(), switchAct(t, "%2", proto.SwitchAgent{Agent: "codex", Anyway: true})); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestSwitchRefuses(t *testing.T) {
	s, ran := switchTest(t)
	snap := lifeSnap(false)
	snap.Sessions = append(snap.Sessions, sample.Session{Agent: "claude", PID: 109, Pane: "%9@mbtest", Name: "stoker", Status: "idle", Cwd: "/work/app"})
	s.publish(snap, func(state.Doc) {})
	unconfirmed := switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})
	unconfirmed.Confirm = ""
	for _, c := range []struct {
		a   proto.Act
		why string
	}{
		{unconfirmed, "needs confirm"},
		{switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"}), "work runs claude already"},
		{switchAct(t, "%1", proto.SwitchAgent{Agent: "gpt"}), "gpt is not an agent matchblox starts: claude, codex, opencode or cursor-agent"},
		{switchAct(t, "%1", proto.SwitchAgent{Agent: "opencode"}), "opencode is not installed here"},
		{switchAct(t, "%77", proto.SwitchAgent{Agent: "codex"}), "no agent session in %77 any more"},
		{switchAct(t, "%9@mbtest", proto.SwitchAgent{Agent: "codex"}), "the stoker's session keeps its agent"},
		{switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: "--yolo"}), "the handoff does not start with -"},
		{switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: "a\x1bb"}), "the handoff must be one line, without control keys"},
	} {
		if res := s.act(t.Context(), c.a); res.Err != c.why {
			t.Errorf("%s %s: want %q, got %q", c.a.RecID, c.a.Text, c.why, res.Err)
		}
	}
	s.IsDir = func(string) bool { return false }
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "no directory /work/app" {
		t.Errorf("want no directory, got %q", res.Err)
	}
	// A process that hides its folder (Cursor's CLI) leaves none to name:
	// the refusal says what to do (matchbloxenhanced, 2026-11-26).
	s.IsDir = func(string) bool { return true }
	hidden := lifeSnap(false)
	hidden.Sessions = append(hidden.Sessions, sample.Session{Agent: "cursor-agent", PID: 110, Pane: "%10", Name: "hid", Status: "idle"})
	s.publish(hidden, func(state.Doc) {})
	if res := s.act(t.Context(), switchAct(t, "%10", proto.SwitchAgent{Agent: "codex"})); res.Err != hiddenFolder("hid") {
		t.Errorf("want %q, got %q", hiddenFolder("hid"), res.Err)
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}

	// A session the stoker drives does not switch another's agent.
	h, hran := handsLife(t)
	h.drive(h.hostUnit(), "%4")
	b, _ := json.Marshal(proto.SwitchAgent{Agent: "codex"})
	res := h.act(t.Context(), proto.Act{RecID: "switch:%1", Confirm: "y", Text: string(b), From: "%4"})
	if res.Err != "the stoker does not switch agents: the builder does" || len(*hran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *hran)
	}
}

// lifeStoker turns a stoker run on in a lifeTest service.
func lifeStoker(t *testing.T, s *Service) {
	t.Helper()
	st, err := stoker.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Stoker = st
	s.Activity = func() time.Time { return time.Time{} }
	if err := st.Set(stoker.Mode{}.TurnOn(night0)); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchTakesTheSeatFromTheStoker(t *testing.T) {
	s, _ := switchTest(t)
	lifeStoker(t, s)
	s.drive(s.hostUnit(), "%1")
	if !s.agentsPane(proto.Act{From: "%1"}) {
		t.Fatal("the stoker does not drive %1")
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" || len(res.Ran) != 1 {
		t.Fatalf("%+v", res)
	}
	if s.agentsPane(proto.Act{From: "%1"}) {
		t.Fatal("the stoker still drives the switched seat")
	}
}

func TestSwitchKeepsTheParkOnTheSeat(t *testing.T) {
	s, _ := switchTest(t)
	if res := s.act(t.Context(), consoleAct("park:%1", "")); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" || len(res.Ran) != 1 {
		t.Fatalf("%+v", res)
	}
	if h, ok := s.holdAt("%1"); !ok || h.By != holds.ByYou {
		t.Fatalf("the park left the seat: %+v %v", h, ok)
	}
	// The new agent has no session id yet: the seat is still parked.
	snap := lifeSnap(false)
	snap.Sessions[0] = sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", Name: "work", Status: "idle"}
	s.publish(snap, func(state.Doc) {})
	if err := s.messageable("%1", 201); err == nil || err.Error() != "work is parked: z lets it go" {
		t.Fatalf("messageable %v", err)
	}
	if h, ok := s.holdAt("%1"); !ok || h.By != holds.ByYou {
		t.Fatalf("no hold at the seat before its id: %+v %v", h, ok)
	}
	if !s.heldSessions()["s1"] {
		t.Fatalf("held %v", s.heldSessions())
	}
	// Its id shows: the park follows it.
	snap.Sessions[0].SessionID = "s9"
	s.publish(snap, func(state.Doc) {})
	if _, ok := s.Holds.Of("s9"); !ok {
		t.Fatalf("the park did not follow the new agent: %+v", s.Holds.List())
	}
	if _, ok := s.Holds.Of("s1"); ok {
		t.Fatalf("the old session is still parked: %+v", s.Holds.List())
	}
}

func TestASwitchTheGuardStopsLeavesTheHoldAsItWas(t *testing.T) {
	s, ran := switchTest(t)
	if res := s.act(t.Context(), consoleAct("park:%1", "")); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.Actions.Check = func(advice.Guard) error { return errors.New("another process has pid 101 now") }
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if len(res.Ran) != 0 || len(*ran) != 0 {
		t.Fatalf("%+v ran %q", res, *ran)
	}
	if _, pending := s.Holds.Pending("%1"); pending {
		t.Fatal("a stopped switch left the hold waiting for a new agent")
	}
	if h, ok := s.Holds.Of("s1"); !ok || h.Rebind {
		t.Fatalf("the park is not as it was: %+v %v", h, ok)
	}
}

func TestASwitchForgetsTheOldTurn(t *testing.T) {
	s, _ := switchTest(t)
	s.Hook(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%1", At: night0})
	if _, ok := s.queued("%1"); !ok {
		t.Fatal("the turn does not wait")
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" || len(res.Ran) != 1 {
		t.Fatalf("%+v", res)
	}
	snap := lifeSnap(false)
	snap.Sessions[0] = sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", Name: "work", Status: "idle"}
	s.publish(snap, func(state.Doc) {})
	// The new agent at rest with no hook yet is guessed to wait, as any is;
	// the old agent's hooked turn is gone.
	if it, ok := s.queued("%1"); ok && !it.Estimated {
		t.Fatalf("the old turn still waits: %+v", it)
	}
}

// TestASwitchTheGuardStopsAfterTheRenameFails: the window was named, then
// the guard stopped the respawn. The old agent still runs, so the switch
// says it did not happen and the hold is as it was.
func TestASwitchTheGuardStopsAfterTheRenameFails(t *testing.T) {
	s, ran := switchTest(t)
	snap := lifeSnap(false)
	snap.Panes[0].Window = "claude"
	s.publish(snap, func(state.Doc) {})
	if res := s.act(t.Context(), consoleAct("park:%1", "")); res.Err != "" {
		t.Fatal(res.Err)
	}
	checks := 0
	s.Actions.Check = func(advice.Guard) error {
		if checks++; checks == 2 {
			return errors.New("another process has pid 101 now")
		}
		return nil
	}
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "another process has pid 101 now" || len(res.Skipped) != 0 || len(*ran) != 1 {
		t.Fatalf("%+v ran %q", res, *ran)
	}
	if _, pending := s.Holds.Pending("%1"); pending {
		t.Fatal("a stopped switch left the hold waiting for a new agent")
	}
	if h, ok := s.Holds.Of("s1"); !ok || h.Rebind {
		t.Fatalf("the park is not as it was: %+v %v", h, ok)
	}
}

// TestASharedWindowKeepsItsName: a window tmux named after its command
// that holds another pane too is not the seat's to rename. A pane of the
// same name on another server does not share it.
func TestASharedWindowKeepsItsName(t *testing.T) {
	for _, c := range []struct {
		other  string
		rename bool
	}{
		{"%5", false},
		{"%5@other", true},
	} {
		s, ran := switchTest(t)
		snap := lifeSnap(false)
		snap.Panes[0].Window = "claude"
		snap.Panes = append(snap.Panes, sample.Pane{ID: c.other, Target: "app:1.2", Window: "claude", Command: "zsh"})
		s.publish(snap, func(state.Doc) {})
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
			t.Fatalf("%s: %+v", c.other, res)
		}
		named := slices.Contains((*ran)[0], "rename-window")
		if named != c.rename {
			t.Fatalf("%s: ran %q", c.other, *ran)
		}
	}
}

// TestASwitchHearsTheNewAgentThatHooksInAtOnce: the new agent's first hook
// can land before the switch returns. Only the old agent's ids are
// forgotten, so the new one is heard.
func TestASwitchHearsTheNewAgentThatHooksInAtOnce(t *testing.T) {
	s, _ := switchTest(t)
	s.Hook(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%1", At: night0})
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		if err := run(argv); err != nil {
			return err
		}
		if slices.Contains(argv, "respawn-pane") {
			s.Hook(hooks.Event{Name: "Stop", SessionID: "s9", Pane: "%1", At: night0.Add(time.Second)})
		}
		return nil
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	snap := lifeSnap(false)
	snap.At = night0.Add(2 * time.Second)
	snap.Sessions[0] = sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", Name: "work", SessionID: "s9", Status: "idle"}
	s.publish(snap, func(state.Doc) {})
	if it, ok := s.queued("%1"); !ok || it.Estimated || it.SessionID != "s9" {
		t.Fatalf("the new agent's hook was forgotten: %+v %v", it, ok)
	}
}

// accountTest is lifeTest with the builder's home in a temp dir.
func accountTest(t *testing.T) (*Service, *[][]string, string) {
	t.Helper()
	s, ran := lifeTest(t)
	// Short: codex refuses a folder whose socket path would be too long.
	home, err := os.MkdirTemp("/tmp", "mb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	s.Home = home
	s.GOOS = "linux"
	s.procs = procfs.FS{Root: t.TempDir()} // the fake pids are no processes of this machine
	return s, ran, home
}

func prepared(t *testing.T, home, agent, name string) string {
	t.Helper()
	folder := accounts.Folder(home, agent, name)
	if _, err := accounts.Prepare(home, agent, folder, accounts.Empty); err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestStartOnAnAccount(t *testing.T) {
	s, ran, home := accountTest(t)
	folder := prepared(t, home, "claude", "work")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	if !strings.HasSuffix(got, envOn("claude")+" CLAUDE_CONFIG_DIR="+folder+" claude --name fresh") || strings.Contains(got, "BROWSER") {
		t.Fatalf("ran %q", got)
	}
}

func TestUnknownAccountIsRefused(t *testing.T) {
	s, ran, _ := accountTest(t)
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Account: "nope"}))
	if !strings.Contains(res.Err, "no claude account nope") || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestNewAccountPreparesAndStartsWithoutFirst(t *testing.T) {
	s, ran, home := accountTest(t)
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work2", NewAccount: true, Setup: "copy", First: "x"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	folder := accounts.Folder(home, "claude", "work2")
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		t.Fatalf("no folder: %v", err)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	if !strings.Contains(got, "BROWSER=/usr/bin/true") || !strings.HasSuffix(got, " claude --name fresh") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewAccountEmptySetupMeansLikeDefaultAndUnknownIsRefused(t *testing.T) {
	s, ran, home := accountTest(t)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Account: "w", NewAccount: true}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if _, err := os.Lstat(filepath.Join(accounts.Folder(home, "claude", "w"), "settings.json")); err != nil {
		t.Fatalf("like-default links the default's settings: %v", err)
	}
	n := len(*ran)
	res = s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Account: "w3", NewAccount: true, Setup: "bogus"}))
	for _, m := range []string{"like-default", "copy", "empty"} {
		if !strings.Contains(res.Err, m) {
			t.Fatalf("err %q does not name %s", res.Err, m)
		}
	}
	if len(*ran) != n {
		t.Fatalf("ran %q", *ran)
	}
	if _, err := os.Stat(accounts.Folder(home, "claude", "w3")); err == nil {
		t.Fatal("a refused setup wrote a folder")
	}
}

func TestNewAccountAlreadyThereIsRefused(t *testing.T) {
	s, _, home := accountTest(t)
	prepared(t, home, "claude", "work")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Account: "work", NewAccount: true}))
	if !strings.Contains(res.Err, "work") || !strings.Contains(res.Err, "already") {
		t.Fatalf("err %q", res.Err)
	}
}

func TestDryNewAccountWritesNothing(t *testing.T) {
	s, ran, home := accountTest(t)
	a := newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Account: "work", NewAccount: true})
	a.Confirm = ""
	res := s.act(t.Context(), a)
	if res.Err == "" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if _, err := os.Stat(accounts.Root(home)); err == nil {
		t.Fatal("a dry plan wrote the account folder")
	}
}

func TestNewAccountLabelNamesTheSetup(t *testing.T) {
	got := newAccountLabel("claude", "work", "copy")
	if want := `new claude account "work", copy: sign in in the session`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCodexAccountForcesFileStore(t *testing.T) {
	s, ran, home := accountTest(t)
	folder := prepared(t, home, "codex", "work")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "fresh", Account: "work"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	if !strings.HasSuffix(got, envOn("codex")+" CODEX_HOME="+folder+" codex -c cli_auth_credentials_store=\"file\"") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewAccountStepsNeverNameTheDefault(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "cursor-agent"} {
		s, ran, home := accountTest(t)
		s.GOOS = "darwin" // Cursor accounts run on macOS only
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: agent, Name: "fresh", Account: "work", NewAccount: true}))
		if res.Err != "" {
			t.Fatalf("%s: %s", agent, res.Err)
		}
		for _, step := range *ran {
			got := strings.Join(step, " ")
			for _, bad := range []string{home + "/.claude", home + "/.codex", home + "/.cursor/auth.json", "security"} {
				if strings.Contains(got, bad) {
					t.Errorf("%s: step %q names %q", agent, got, bad)
				}
			}
		}
	}
}

func TestAccountEnvIsOnTheCommandNotTheSession(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "cursor-agent"} {
		s, ran, _ := accountTest(t)
		s.GOOS = "darwin" // Cursor accounts run on macOS only
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: agent, Name: "fresh", Account: "work", NewAccount: true}))
		if res.Err != "" {
			t.Fatalf("%s: %s", agent, res.Err)
		}
		for _, step := range *ran {
			for _, bad := range []string{"-e", "set-environment", "setenv"} {
				if slices.Contains(step, bad) {
					t.Errorf("%s: step %q has %s", agent, step, bad)
				}
			}
		}
	}
}

func TestDefaultStartsAsToday(t *testing.T) {
	for _, account := range []string{"", "default"} {
		s, ran, home := accountTest(t)
		dir := t.TempDir()
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: "claude", Name: "fresh", Account: account, First: "go"}))
		if res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%q: err %q ran %q", account, res.Err, *ran)
		}
		got := strings.Join(seatLaunch((*ran)[0]), " ")
		want := "env -u GIT_TERMINAL_PROMPT -u GIT_SSH_COMMAND -u MATCHBLOX_HOME tmux new-session -d -s fresh -n fresh -c " + dir + " claude --name fresh go"
		if got != want {
			t.Errorf("%q: got %q, want %q", account, got, want)
		}
		if _, err := os.Stat(accounts.Root(home)); err == nil {
			t.Error("the default made an account folder")
		}
	}
}

func TestOpencodeHasNoAccounts(t *testing.T) {
	s, ran, _ := accountTest(t)
	s.LookPath = func(cmd string) (string, error) { return "/usr/bin/" + cmd, nil }
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "opencode", Account: "work"}))
	if !strings.Contains(res.Err, "opencode has no accounts") || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestStartOnAHandMadeFolder(t *testing.T) {
	s, ran, home := accountTest(t)
	old := filepath.Join(home, ".claude-old")
	snap := lifeSnap(false)
	snap.Sessions[0].AccountDir = old
	s.publish(snap, func(state.Doc) {})
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "~/.claude-old"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	if !strings.Contains(got, envOn("claude")+" CLAUDE_CONFIG_DIR="+old+" claude") || strings.Contains(got, "BROWSER=") {
		t.Fatalf("ran %q", got)
	}
}

// TestHandMadeCodexFolderKeepsItsStore: a hand-made Codex folder may keep
// its sign-in in the keyring, so its start does not force the file store.
func TestHandMadeCodexFolderKeepsItsStore(t *testing.T) {
	s, ran, home := accountTest(t)
	old := filepath.Join(home, ".codex-old")
	snap := lifeSnap(false)
	snap.Sessions[2].AccountDir = old
	s.publish(snap, func(state.Doc) {})
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "fresh", Account: "~/.codex-old"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	if !strings.HasSuffix(got, envOn("codex")+" CODEX_HOME="+old+" codex") || strings.Contains(got, "cli_auth_credentials_store") {
		t.Fatalf("ran %q", got)
	}
}

func TestUnknownFolderIsRefused(t *testing.T) {
	s, ran, home := accountTest(t)
	snap := lifeSnap(false)
	snap.Sessions[2].AccountDir = filepath.Join(home, ".codex-old") // another agent's
	s.publish(snap, func(state.Doc) {})
	for _, acct := range []string{"~/.claude-old", home + "/.claude-old", "/etc"} {
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: acct}))
		if !strings.Contains(res.Err, "no claude account") {
			t.Fatalf("%s: err %q", acct, res.Err)
		}
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "fresh", Account: "~/.codex-old", NewAccount: true}))
	if res.Err == "" || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

func TestCursorAccountsRunOnMacOnly(t *testing.T) {
	s, ran, home := accountTest(t) // linux
	prepared(t, home, "cursor-agent", "work")
	for _, n := range []proto.NewSession{
		{Agent: "cursor-agent", Account: "work"},
		{Agent: "cursor-agent", Account: "new1", NewAccount: true},
		{Agent: "cursor", Account: "work"},
	} {
		n.Where, n.Name = t.TempDir(), "fresh"
		res := s.act(t.Context(), newAct(t, n))
		if res.Err != "Grok Build accounts run on macOS only for now" {
			t.Fatalf("%+v: err %q", n, res.Err)
		}
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
	if _, err := os.Stat(accounts.Folder(home, "cursor-agent", "new1")); err == nil {
		t.Fatal("a refused Cursor account wrote a folder")
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "cursor-agent", Name: "fresh", Account: "default"}))
	if res.Err != "" {
		t.Fatalf("the default: %s", res.Err)
	}
	s.GOOS = "darwin"
	res = s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "cursor-agent", Name: "mac", Account: "work"}))
	if res.Err != "" {
		t.Fatalf("on macOS: %s", res.Err)
	}
}

// writeDefault writes a file in the builder's default folder of an agent.
func writeDefault(t *testing.T, home, rel string) {
	t.Helper()
	path := filepath.Join(home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# fixture configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLikeDefaultAccountGetsNewEntriesOnStart(t *testing.T) {
	s, _, home := accountTest(t)
	writeDefault(t, home, ".claude/settings.json")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "one", Account: "work", NewAccount: true}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	writeDefault(t, home, ".claude/CLAUDE.md")
	res = s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "two", Account: "work"}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	got, err := os.Readlink(filepath.Join(accounts.Folder(home, "claude", "work"), "CLAUDE.md"))
	if err != nil || got != filepath.Join(home, ".claude", "CLAUDE.md") {
		t.Fatalf("CLAUDE.md: link %q, %v", got, err)
	}
}

func TestCopyAccountIsNotLinkedAgain(t *testing.T) {
	s, _, home := accountTest(t)
	writeDefault(t, home, ".codex/config.toml")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "one", Account: "work", NewAccount: true, Setup: "copy"}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	writeDefault(t, home, ".codex/AGENTS.md")
	res = s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "two", Account: "work"}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if _, err := os.Lstat(filepath.Join(accounts.Folder(home, "codex", "work"), "AGENTS.md")); err == nil {
		t.Fatal("a copy account got a new entry of the default")
	}
}

func TestAStartOnACutCopyAccountResumesIt(t *testing.T) {
	s, _, home := accountTest(t)
	folder := accounts.Folder(home, "codex", "work")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, accounts.SetupFile), []byte("copy\nincomplete\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeDefault(t, home, ".codex/config.toml")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "two", Account: "work"}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	fi, err := os.Lstat(filepath.Join(folder, "config.toml"))
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("config.toml was not copied: %v, %v", fi, err)
	}
	if accounts.Incomplete(folder) {
		t.Error("the resumed copy is still marked incomplete")
	}
}

func TestAccountWithNoMarkerIsLikeDefault(t *testing.T) {
	s, _, home := accountTest(t)
	folder := accounts.Folder(home, "claude", "old")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDefault(t, home, ".claude/settings.json")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "two", Account: "old"}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if _, err := os.Readlink(filepath.Join(folder, "settings.json")); err != nil {
		t.Fatalf("an account made before the marker was not linked: %v", err)
	}
}

func TestFailedNewAccountLeavesNoFolder(t *testing.T) {
	t.Run("the start fails", func(t *testing.T) {
		s, _, home := accountTest(t)
		s.Actions.Run = func([]string) error { return errors.New("no tmux") }
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work", NewAccount: true}))
		if res.Err == "" {
			t.Fatal("the start did not fail")
		}
		if _, err := os.Lstat(accounts.Folder(home, "claude", "work")); err == nil {
			t.Fatal("the folder stayed")
		}
		s.Actions.Run = func([]string) error { return nil }
		if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work", NewAccount: true})); res.Err != "" {
			t.Fatalf("the retry: %s", res.Err)
		}
	})
	t.Run("the copy fails", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a file of mode 0")
		}
		s, ran, home := accountTest(t)
		writeDefault(t, home, ".claude/settings.json")
		if err := os.Chmod(filepath.Join(home, ".claude", "settings.json"), 0); err != nil {
			t.Fatal(err)
		}
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work", NewAccount: true, Setup: "copy"}))
		if res.Err == "" || len(*ran) != 0 {
			t.Fatalf("err %q ran %q", res.Err, *ran)
		}
		if _, err := os.Lstat(accounts.Folder(home, "claude", "work")); err == nil {
			t.Fatal("the folder stayed")
		}
	})
}

func TestStartOnAHandMadeFolderByItsFullPath(t *testing.T) {
	s, ran, home := accountTest(t)
	old := filepath.Join(home, ".claude-old")
	snap := lifeSnap(false)
	snap.Sessions[0].AccountDir = old
	s.publish(snap, func(state.Doc) {})
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: old + "/"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); !strings.Contains(got, envOn("claude")+" CLAUDE_CONFIG_DIR="+old+" claude") {
		t.Fatalf("ran %q", got)
	}
}

func TestNewAccountWithNoPaneSaysByHand(t *testing.T) {
	s, _, _ := accountTest(t)
	s.TmuxOut = func([]string) (string, error) { return "", nil }
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work", NewAccount: true}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := s.State().SignIns["fresh"]; got != SignInByHand {
		t.Fatalf("notes %v", s.State().SignIns)
	}
	snap := lifeSnap(false)
	snap.Panes = append(snap.Panes, sample.Pane{ID: "%50", Target: "fresh:1.1"})
	s.publish(snap, func(state.Doc) {})
	if got := s.State().SignIns["fresh"]; got != SignInByHand {
		t.Fatalf("the note went while its session is here: %v", s.State().SignIns)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	if n := s.State().SignIns; n != nil {
		t.Fatalf("the note stayed after its session went: %v", n)
	}
}

// TestTwoConfirmsOfOneNewAccountMakeItOnce: two confirms of one new account
// at once start it once. Both pass the first check before either makes the
// folder; the second is refused, as busy or as there already, and
// the first's folder stays.
func TestTwoConfirmsOfOneNewAccountMakeItOnce(t *testing.T) {
	s, _, home := accountTest(t)
	// Each act looks up its agent after it checks the account: hold both
	// there until both are in flight.
	var arrived atomic.Int32
	var timedOut atomic.Bool
	both := make(chan struct{})
	s.LookPath = func(cmd string) (string, error) {
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(2 * time.Second):
			timedOut.Store(true)
		}
		return "/usr/bin/" + cmd, nil
	}
	var starts atomic.Int32
	s.Actions.Run = func([]string) error {
		if starts.Add(1) > 1 {
			return errors.New("no tmux") // a failed second start must not take the folder
		}
		return nil
	}
	results := make(chan proto.Result, 2)
	for _, name := range []string{"one", "two"} {
		go func() {
			results <- s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: name, Account: "work", NewAccount: true}))
		}()
	}
	var ok, refused int
	for range 2 {
		switch res := <-results; {
		case res.Err == "":
			ok++
		case res.Refused && (strings.Contains(res.Err, "the claude account work is there already") ||
			res.Err == "the claude account work is busy with another start: start it when that ends"):
			refused++
		default:
			t.Errorf("err %q", res.Err)
		}
	}
	// An act waits at its first look-up, so the second arrival is the
	// other act's: a barrier that timed out proves nothing.
	if timedOut.Load() || arrived.Load() < 2 {
		t.Fatalf("the acts were not in flight together: %d look-ups, timed out %v", arrived.Load(), timedOut.Load())
	}
	if ok != 1 || refused != 1 || starts.Load() != 1 {
		t.Fatalf("%d started, %d refused, %d starts", ok, refused, starts.Load())
	}
	if _, err := os.Lstat(filepath.Join(accounts.Folder(home, "claude", "work"), accounts.SetupFile)); err != nil {
		t.Fatalf("the first's folder went: %v", err)
	}
}

// TestFailedRelinkStillStarts: when the entries of an existing like-default
// account cannot be linked again, it starts all the same, and the result
// names the first error.
func TestFailedRelinkStillStarts(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 0")
	}
	s, ran, home := accountTest(t)
	writeDefault(t, home, ".claude/settings.json")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "one", Account: "work", NewAccount: true}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	def := filepath.Join(home, ".claude")
	if err := os.Chmod(def, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(def, 0o700) })
	*ran = nil
	res = s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "two", Account: "work"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	// The default's sign-ins are in that folder: the sync of the start has
	// its own note.
	if len(res.Skipped) != 2 || !strings.HasPrefix(res.Skipped[0], "some shared entries did not link: ") || !strings.Contains(res.Skipped[0], "permission denied") ||
		!strings.HasPrefix(res.Skipped[1], proto.NotCopied+"MCP servers and folder trust: ") {
		t.Fatalf("skipped %q", res.Skipped)
	}
}

func TestStokerStartsOnDefaultOnly(t *testing.T) {
	for _, n := range []proto.NewSession{
		{Agent: "claude", Name: "n88", Account: "work"},
		{Agent: "claude", Name: "n88", Account: "fresh", NewAccount: true},
		{Agent: "claude", Name: "n88", Account: "default", NewAccount: true},
	} {
		s, ran := handsLife(t)
		n.Where = t.TempDir()
		b := newAct(t, n)
		if res := s.act(t.Context(), fromStokerAct("new:session", b.Text)); res.Err != "the stoker starts on default only" || len(*ran) != 0 {
			t.Fatalf("%+v: err %q ran %q", n, res.Err, *ran)
		}
	}
}

// switchAccountTest is accountTest with switchTest's holds and /work/app.
func switchAccountTest(t *testing.T) (*Service, *[][]string, string) {
	t.Helper()
	s, ran, home := accountTest(t)
	s.IsDir = func(path string) bool {
		fi, err := os.Stat(path)
		return path == "/work/app" || err == nil && fi.IsDir()
	}
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Holds = hs
	return s, ran, home
}

func TestSwitchUsesTheTargetsLastAccount(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	folder := prepared(t, home, "codex", "team")
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "a1", Account: "team"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	got := strings.Join(seatLaunch((*ran)[0]), " ")
	want := " -u " + panes.HomeEnv + envOn("codex") + " CODEX_HOME=" + folder + ` codex -c cli_auth_credentials_store="file" ` + proto.DefaultHandoff
	if !strings.HasSuffix(got, want) {
		t.Fatalf("ran %q, want it to end %q", got, want)
	}
	if slices.Contains((*ran)[0], "new-session") || strings.Contains(got, " -e ") {
		t.Fatalf("the env is not on the command: %q", got)
	}
	if got := lastOf(s, "codex"); got != "team" {
		t.Fatalf("the switch changed the remembered account: %q", got)
	}
}

func TestSwitchOnAGoneAccountUsesDefault(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	folder := prepared(t, home, "codex", "team")
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "a1", Account: "team"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); strings.Contains(got, "CODEX_HOME") || strings.Contains(got, "cli_auth_credentials_store") || !strings.HasSuffix(got, " -u "+panes.HomeEnv+" codex") {
		t.Fatalf("ran %q, want the default", got)
	}
}

func TestSwitchNeverMakesAnAccount(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	// The file names an account that is not there, and a hand-made folder
	// no live session runs on.
	for _, label := range []string{"ghost", "~/.codex-old"} {
		s.lastAccounts.set(lastAccountsPath(s.StatePath), "codex", label)
		*ran = nil
		res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
		if res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s: err %q ran %q", label, res.Err, *ran)
		}
		if got := strings.Join(seatLaunch((*ran)[0]), " "); strings.Contains(got, "CODEX_HOME") {
			t.Fatalf("%s: ran %q, want the default", label, got)
		}
		if _, err := os.Lstat(accounts.Root(home)); !os.IsNotExist(err) {
			t.Fatalf("%s: the switch made the accounts root: %v", label, err)
		}
	}
}

// TestSwitchOnACursorAccountOffMacOSUsesDefault: Cursor accounts run on
// macOS only, so a switch elsewhere starts Cursor on the default.
func TestSwitchOnACursorAccountOffMacOSUsesDefault(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	prepared(t, home, sample.CursorAgent, "team")
	s.lastAccounts.set(lastAccountsPath(s.StatePath), sample.CursorAgent, "team")
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "cursor-agent"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); strings.Contains(got, "CURSOR_CONFIG_DIR") {
		t.Fatalf("ran %q, want the default", got)
	}
}

// An unreadable Codex configuration cannot be checked for restrictive trust.
// Refuse before replacement so the old agent remains available.
func TestSwitchWithUnreadableConfigKeepsTheOldAgent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 0")
	}
	s, ran, home := switchAccountTest(t)
	writeDefault(t, home, ".codex/config.toml")
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "one", Account: "team", NewAccount: true})); res.Err != "" {
		t.Fatal(res.Err)
	}
	def := filepath.Join(home, ".codex")
	if err := os.Chmod(def, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(def, 0o700) })
	// The new account is the last one once its session is signed in.
	snap := lifeSnap(false)
	snap.Sessions[2].AccountDir, snap.Sessions[2].Account = accounts.Folder(home, "codex", "team"), "you@example.com"
	s.publish(snap, func(state.Doc) {})
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if !strings.Contains(res.Err, "permission denied") || len(*ran) != 0 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

// signInEnv is what an account start unsets, per agent: the sign-in a tmux
// server can pass on.
var signInEnv = map[string][]string{
	"claude":       {"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
	"codex":        {"CODEX_API_KEY", "CODEX_ACCESS_TOKEN", "OPENAI_API_KEY"},
	"cursor-agent": {"CURSOR_API_KEY", "CURSOR_AUTH_TOKEN"},
}

// envOn is the start of the env command of an account start, joined by
// spaces: env and the unsets of agent's sign-in.
func envOn(agent string) string {
	out := " env"
	for _, n := range signInEnv[agent] {
		out += " -u " + n
	}
	return out
}

// unsetsBefore says whether argv has `env -u <each name> ...` before want.
func unsetsBefore(argv []string, names []string, want string) bool {
	at := slices.Index(argv, want)
	if at < 0 {
		return false
	}
	for _, n := range names {
		i := slices.Index(argv, n)
		if i < 1 || i > at || argv[i-1] != "-u" {
			return false
		}
	}
	return true
}

// TestAccountStartDropsTheServersSignIn: a start on an account unsets the
// sign-in env of its agent, so the account's own sign-in is used. A start
// on default keeps it.
func TestAccountStartDropsTheServersSignIn(t *testing.T) {
	for agent, names := range signInEnv {
		s, ran, home := accountTest(t)
		s.GOOS = "darwin" // Cursor accounts run on macOS only
		folder := prepared(t, home, agent, "work")
		res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: agent, Name: "a1", Account: "work"}))
		if res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s: err %q ran %q", agent, res.Err, *ran)
		}
		first := accounts.Env(agent, folder, false)[0]
		if !unsetsBefore((*ran)[0], names, first) {
			t.Errorf("%s: ran %q, want %v unset before %s", agent, (*ran)[0], names, first)
		}
		*ran = nil
		if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: agent, Name: "a2", Account: "default"})); res.Err != "" || len(*ran) != 1 {
			t.Fatalf("%s default: err %q ran %q", agent, res.Err, *ran)
		}
		for _, n := range names {
			if slices.Contains((*ran)[0], n) {
				t.Errorf("%s: a default start unsets %s: %q", agent, n, (*ran)[0])
			}
		}
	}
}

// TestAccountSwitchDropsTheServersSignIn: a switch onto an account unsets
// the sign-in env of the new agent.
func TestAccountSwitchDropsTheServersSignIn(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	folder := prepared(t, home, "codex", "team")
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "a1", Account: "team"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if !unsetsBefore((*ran)[0], signInEnv["codex"], "CODEX_HOME="+folder) {
		t.Errorf("ran %q, want %v unset", (*ran)[0], signInEnv["codex"])
	}
}

// TestNewAccountRefusedFromAgentPaneClaimingConsole: a console hello does not
// make an agent's pane a person's, so it picks no account, new or existing.
func TestNewAccountRefusedFromAgentPaneClaimingConsole(t *testing.T) {
	for _, n := range []proto.NewSession{
		{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work2", NewAccount: true},
		{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work"},
	} {
		s, ran := lifeTest(t)
		a := newAct(t, n)
		a.From = "%1"
		if res := s.act(t.Context(), a); res.Err != accountRefused || len(*ran) != 0 {
			t.Fatalf("%+v: err %q ran %q", n, res.Err, *ran)
		}
	}
}

// TestNewOnDefaultStillStartsFromAConsoleInAnAgentPane: only an account is
// refused there, a plain new session on default is not.
func TestNewOnDefaultStillStartsFromAConsoleInAnAgentPane(t *testing.T) {
	s, ran := lifeTest(t)
	a := newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "default"})
	a.From = "%1"
	if res := s.act(t.Context(), a); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
}

// blockedNewAccount starts a new account of agent named name and holds its
// start in tmux until release is closed; it returns once the folder is
// made and the start holds the account's lock. done gets its result.
func blockedNewAccount(t *testing.T, s *Service, agent, name string) (release chan struct{}, done chan proto.Result) {
	t.Helper()
	in, release, done := make(chan struct{}), make(chan struct{}), make(chan proto.Result, 1)
	var first atomic.Bool
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		if first.CompareAndSwap(false, true) {
			close(in)
			<-release
			return errors.New("no tmux")
		}
		return run(argv)
	}
	go func() {
		done <- s.act(context.Background(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: agent, Name: "a1", Account: name, NewAccount: true}))
	}()
	select {
	case <-in:
	case <-time.After(5 * time.Second):
		t.Fatal("the new account did not reach its start")
	}
	return release, done
}

// atOnce is the result of do, or a failure when it waits on something
// for seconds.
func atOnce(t *testing.T, do func() proto.Result) proto.Result {
	t.Helper()
	got := make(chan proto.Result, 1)
	go func() { got <- do() }()
	select {
	case res := <-got:
		return res
	case <-time.After(5 * time.Second):
		t.Fatal("the start waited on the account's lock")
		return proto.Result{}
	}
}

// TestASecondStartOfABusyAccountIsRefusedAtOnce: while a start
// holds an account's folder, another start or a switch on it is refused at
// once, and runs nothing.
func TestASecondStartOfABusyAccountIsRefusedAtOnce(t *testing.T) {
	s, ran, _ := switchAccountTest(t)
	release, done := blockedNewAccount(t, s, "codex", "team")
	const busy = "the codex account team is busy with another start: start it when that ends"
	res := atOnce(t, func() proto.Result {
		return s.act(context.Background(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "b1", Account: "team"}))
	})
	if res.Err != busy || !res.Refused || len(*ran) != 0 {
		t.Fatalf("start: err %q refused %v ran %q", res.Err, res.Refused, *ran)
	}
	s.lastAccounts.set(lastAccountsPath(s.StatePath), "codex", "team")
	if err := s.Holds.Set(holds.Hold{SessionID: "s1", Pane: "%1", Name: "work", By: holds.ByYou, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	res = atOnce(t, func() proto.Result {
		return s.act(context.Background(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	})
	if res.Err != busy || len(*ran) != 0 {
		t.Fatalf("switch: err %q ran %q", res.Err, *ran)
	}
	if h, ok := s.Holds.Of("s1"); !ok || h.Rebind {
		t.Fatalf("a refused switch moved the hold: %+v %v", h, ok)
	}
	close(release)
	<-done
}

// TestStartAfterAFailedNewAccountIsRefused: a start on an account checked
// while a new account's start made its folder, then let go after that
// start failed and took the folder away, is refused as gone, and makes
// nothing.
func TestStartAfterAFailedNewAccountIsRefused(t *testing.T) {
	s, ran, home := accountTest(t)
	release, done := blockedNewAccount(t, s, "claude", "work")
	// The second start waits after its check, on its agent's look-up.
	looked, goOn := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.LookPath = func(cmd string) (string, error) {
		once.Do(func() { close(looked); <-goOn })
		return "/usr/bin/" + cmd, nil
	}
	second := make(chan proto.Result, 1)
	go func() {
		second <- s.act(context.Background(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "b1", Account: "work"}))
	}()
	<-looked
	close(release)
	if res := <-done; res.Err == "" {
		t.Fatal("the new account started")
	}
	close(goOn)
	res := <-second
	if res.Err != "the claude account work is gone" || !res.Refused || len(*ran) != 0 {
		t.Fatalf("err %q refused %v ran %q", res.Err, res.Refused, *ran)
	}
	if _, err := os.Lstat(accounts.Folder(home, "claude", "work")); err == nil {
		t.Fatal("the refused start made the folder again")
	}
}

// TestACopyStartNamesWhatItSharedAndSkipped: a new copy account that
// started names each link left on the default and each entry not copied.
func TestACopyStartNamesWhatItSharedAndSkipped(t *testing.T) {
	s, _, home := accountTest(t)
	writeDefault(t, home, ".claude/settings.json")
	def := filepath.Join(home, ".claude")
	writeDefault(t, home, ".claude/skills/x/SKILL.md")
	if err := os.Symlink("/etc/hosts", filepath.Join(def, "skills", "hosts")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(def, "skills", "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "fresh", Account: "work", NewAccount: true, Setup: "copy"}))
	folder := accounts.Folder(home, "claude", "work")
	want := []string{
		proto.StillShared + filepath.Join(folder, "skills", "hosts") + " -> /etc/hosts: outside the default",
		proto.NotCopied + filepath.Join(def, "skills", "pipe") + ": not a file, folder or link",
	}
	if notes, ok := proto.StartNotes(res); !ok || !slices.Equal(notes, want) {
		t.Fatalf("err %q skipped %q", res.Err, res.Skipped)
	}
}

// TestACopyThatStaysIncompleteSaysItGoesOn: a start on a cut copy that
// still did not end starts, and says the copy goes on at the next start.
func TestACopyThatStaysIncompleteSaysItGoesOn(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 0")
	}
	s, ran, home := accountTest(t)
	folder := accounts.Folder(home, "codex", "work")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, accounts.SetupFile), []byte("copy\nincomplete\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeDefault(t, home, ".codex/config.toml")
	if err := os.Chmod(filepath.Join(home, ".codex", "config.toml"), 0); err != nil {
		t.Fatal(err)
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "two", Account: "work"}))
	notes, ok := proto.StartNotes(res)
	if !ok || len(*ran) != 1 || notes[len(notes)-1] != proto.CopyGoesOn {
		t.Fatalf("err %q skipped %q ran %q", res.Err, res.Skipped, *ran)
	}
	if !strings.HasPrefix(notes[0], proto.NotCopied) || !strings.Contains(notes[0], "permission denied") {
		t.Fatalf("notes %q", notes)
	}
}

// TestSwitchSaysRefusedOnlyForARefusal: a switch the service refuses is
// Refused; one whose respawn ran and failed is not.
func TestSwitchSaysRefusedOnlyForARefusal(t *testing.T) {
	s, _, _ := switchAccountTest(t)
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"})); res.Err == "" || !res.Refused {
		t.Fatalf("same agent: err %q refused %v", res.Err, res.Refused)
	}
	s.Actions.Run = func([]string) error { return errors.New("exit status 1") }
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err == "" || res.Refused {
		t.Fatalf("respawn failed: err %q refused %v", res.Err, res.Refused)
	}
}

// TestAnUnreadableAccountsFolderIsAFailure: a start whose accounts folder
// does not read failed; it is no refusal.
func TestAnUnreadableAccountsFolderIsAFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 0")
	}
	s, ran, home := accountTest(t)
	prepared(t, home, "claude", "work")
	dir := filepath.Dir(accounts.Folder(home, "claude", "work"))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "claude", Name: "two", Account: "work"}))
	if !strings.Contains(res.Err, "permission denied") || res.Refused || len(*ran) != 0 {
		t.Fatalf("err %q refused %v ran %q", res.Err, res.Refused, *ran)
	}
}

// TestEachFailureOfAStartIsItsOwnNote: a resumed copy that fails on many
// entries names each failure in a note of its own, five, then how many more.
func TestEachFailureOfAStartIsItsOwnNote(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 0")
	}
	s, _, home := accountTest(t)
	folder := accounts.Folder(home, "codex", "work")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, accounts.SetupFile), []byte("copy\nincomplete\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		f := filepath.Join(".codex", "rules", fmt.Sprintf("f%d", i))
		writeDefault(t, home, f)
		if err := os.Chmod(filepath.Join(home, f), 0); err != nil {
			t.Fatal(err)
		}
	}
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "two", Account: "work"}))
	notes, ok := proto.StartNotes(res)
	if !ok || len(notes) != 7 || notes[5] != proto.NotCopied+"and 2 more" || notes[6] != proto.CopyGoesOn {
		t.Fatalf("err %q notes %q", res.Err, res.Skipped)
	}
	for _, n := range notes[:5] {
		if !strings.Contains(n, "permission denied") || strings.Contains(n, "; ") {
			t.Fatalf("notes %q", notes)
		}
	}
}

// TestSwitchRefusesWhenTheLastAccountChanged: a switch whose confirm named
// an account the target no longer starts on is refused, with nothing run.
func TestSwitchRefusesWhenTheLastAccountChanged(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	prepared(t, home, "codex", "team")
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: t.TempDir(), Agent: "codex", Name: "a1", Account: "team"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Account: "default"}))
	if want := "the last codex account is now team: switch again"; res.Err != want || !res.Refused || len(*ran) != 0 {
		t.Fatalf("err %q refused %v ran %q, want %q refused and nothing run", res.Err, res.Refused, *ran, want)
	}
	res = s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Account: "team"}))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("the account it named: err %q ran %q", res.Err, *ran)
	}
}

// confirmedAccount is the account matchblox switch sends for agent, as
// cmd/matchblox switchAct computes it: the last one if it is listed, else
// default.
func confirmedAccount(doc proto.State, agent string) string {
	if a := doc.LastAccount[agent]; a != "default" && slices.Contains(doc.Accounts[agent], a) {
		return a
	}
	return "default"
}

// TestSwitchWithTwoSpellingsOfTheLastFolderRuns: the last account is a
// hand-made folder stored in a spelling the list drops for another. The
// confirm shows the listed spelling, and the switch runs on its folder.
func TestSwitchWithTwoSpellingsOfTheLastFolderRuns(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	hand := filepath.Join(home, ".claude-work")
	if err := os.Mkdir(hand, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".claude-link")
	if err := os.Symlink(hand, link); err != nil {
		t.Fatal(err)
	}
	snap := lifeSnap(false)
	snap.Sessions[0].AccountDir = link
	snap.Sessions[1].AccountDir = hand
	snap.Sessions[2].Cwd = "/work/app"
	s.lastAccounts.set(lastAccountsPath(s.StatePath), "claude", "~/.claude-work")
	s.publish(snap, func(state.Doc) {})
	*ran = nil
	sw := proto.SwitchAgent{Agent: "claude", Handoff: proto.DefaultHandoff, Account: confirmedAccount(s.State(), "claude")}
	if sw.Account != "~/.claude-link" {
		t.Fatalf("the confirm shows %q, want the listed spelling ~/.claude-link", sw.Account)
	}
	res := s.act(t.Context(), switchAct(t, "%3", sw))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("sent %q: err %q ran %q", sw.Account, res.Err, *ran)
	}
	if !slices.Contains((*ran)[0], "CLAUDE_CONFIG_DIR="+link) {
		t.Fatalf("ran %q, want it on %s, the folder the confirm shows", (*ran)[0], link)
	}
}

// TestSwitchOnALastAccountAStartRefusesShowsAndRunsDefault: a listed codex
// account whose socket path would be too long is not the last account: the
// confirm shows default, and default runs.
func TestSwitchOnALastAccountAStartRefusesShowsAndRunsDefault(t *testing.T) {
	s, ran, home := switchAccountTest(t)
	s.Home = filepath.Join(home, strings.Repeat("h", 60))
	prepared(t, s.Home, "codex", "team")
	if accounts.CheckName("codex", "team", s.Home, s.goos()) == nil {
		t.Fatal("the test needs a name a start refuses")
	}
	s.lastAccounts.set(lastAccountsPath(s.StatePath), "codex", "team")
	s.publish(lifeSnap(false), func(state.Doc) {})
	doc := s.State()
	if !slices.Contains(doc.Accounts["codex"], "team") {
		t.Fatalf("team is not listed: %v", doc.Accounts["codex"])
	}
	sw := proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, Account: confirmedAccount(doc, "codex")}
	if sw.Account != "default" {
		t.Fatalf("the confirm shows %q, want default", sw.Account)
	}
	*ran = nil
	res := s.act(t.Context(), switchAct(t, "%1", sw))
	if res.Err != "" || len(*ran) != 1 {
		t.Fatalf("err %q ran %q", res.Err, *ran)
	}
	if got := strings.Join(seatLaunch((*ran)[0]), " "); strings.Contains(got, "CODEX_HOME") {
		t.Fatalf("ran %q, want the default", got)
	}
}

// seatLaunch removes the independently tested launch-context layer so these
// lifecycle assertions keep checking pane identity, account selection and task
// delivery. matchcontext_test.go checks the raw arguments and saved evidence.
func seatLaunch(argv []string) []string {
	var out []string
	for i := 0; i < len(argv); i++ {
		if argv[i] == "env" && i+1 < len(argv) && strings.HasPrefix(argv[i+1], "MATCHBLOX_CONTEXT=") {
			i++
			if i+1 < len(argv) && strings.HasPrefix(argv[i+1], "CODEX_HOME=") {
				i++
			}
			continue
		}
		if (argv[i] == "--append-system-prompt" || argv[i] == "--plugin-dir" || argv[i] == "--add-dir") && i+1 < len(argv) {
			i++
			continue
		}
		if argv[i] == "-c" && i+1 < len(argv) && (strings.HasPrefix(argv[i+1], "projects=") || strings.HasPrefix(argv[i+1], "sandbox_workspace_write.network_access=") || strings.HasPrefix(argv[i+1], "developer_instructions=")) {
			i++
			continue
		}
		if strings.HasPrefix(argv[i], "Read the repository instructions. Then read the handover evidence in ") && strings.Contains(argv[i], "/capture.md") {
			out = append(out, proto.DefaultHandoff)
			continue
		}
		out = append(out, argv[i])
	}
	return out
}
func seatLaunches(steps [][]string) [][]string {
	out := make([][]string, len(steps))
	for i, step := range steps {
		out[i] = seatLaunch(step)
	}
	return out
}

// The capture takes time. A turn that starts during it, or a new session in
// the pane, refuses the switch: nothing is killed without the second y.
func TestASwitchChecksTheSessionAgainAfterTheCapture(t *testing.T) {
	for name, next := range map[string]func() sample.Snapshot{
		"a turn starts": func() sample.Snapshot { return lifeSnap(true) },
		"a new session": func() sample.Snapshot {
			d := lifeSnap(false)
			d.Sessions[0].PID++
			return d
		},
	} {
		s, ran := switchTest(t)
		s.MatchGit = func(context.Context, string, ...string) (string, error) {
			s.publish(next(), func(state.Doc) {})
			return "", nil
		}
		res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}))
		if !strings.Contains(res.Err, "while this switch read it: switch again") || len(seatLaunches(*ran)) != 0 {
			t.Errorf("%s: err %q ran %q", name, res.Err, *ran)
		}
		if left, _ := filepath.Glob(filepath.Join(s.matchContextRoot(), "match-*")); len(left) != 0 {
			t.Errorf("%s: a refused switch leaves %q", name, left)
		}
	}
	s, ran := switchTest(t)
	s.MatchGit = func(context.Context, string, ...string) (string, error) {
		s.publish(lifeSnap(true), func(state.Doc) {})
		return "", nil
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, Anyway: true})); res.Err != "" || len(seatLaunches(*ran)) != 1 {
		t.Errorf("a second y still switches: err %q ran %q", res.Err, *ran)
	}
}

// A stale switch refuses before any capture, whatever its handoff.
func TestAStaleSwitchRefusesEveryHandoff(t *testing.T) {
	x := lifeSnap(false).Sessions[0]
	for _, h := range []string{"", proto.DefaultHandoff, proto.Handoff("Keep CSV only."), "Only explain the failing test."} {
		s, ran := switchTest(t)
		captured := false
		s.MatchGit = func(context.Context, string, ...string) (string, error) { captured = true; return "", nil }
		res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: h, ExpectedPID: x.PID + 1, ExpectedStart: x.Start}))
		if res.Err != "the session changed since this switch read it: switch again" || len(*ran) != 0 || captured {
			t.Errorf("%q: err %q ran %q captured %v", h, res.Err, *ran, captured)
		}
	}
}

// switchChainTest is a switch test where work (%1) is chained with cx (%3),
// on a clock the test moves.
func switchChainTest(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	s, _ := switchTest(t)
	clock := night0
	s.Now = func() time.Time { return clock }
	s.ChainsPath = filepath.Join(t.TempDir(), "chains.json")
	if res := chainFrom(t, s, "%1", proto.ChainPrefix+"%3"); res.Err != "" {
		t.Fatalf("work chains cx: %+v", res)
	}
	chainInbox(s, lifeSnap(false).Sessions[2]) // cx heard work join
	return s, &clock
}

// switchSample publishes lifeSnap with work's place taken by agent, or
// empty when agent is nil.
func switchSample(s *Service, agent *sample.Session) state.Doc {
	snap := lifeSnap(false)
	snap.Sessions = slices.Clone(snap.Sessions[1:])
	if agent != nil {
		snap.Sessions = append(snap.Sessions, *agent)
	}
	var doc state.Doc
	s.publish(snap, func(d state.Doc) { doc = d })
	return doc
}

// TestASwitchKeepsTheChain: #333. A switch respawns the pane, so the new
// agent has another pid, start and session id; the match keeps its chain
// and its notices, with no new handshake.
func TestASwitchKeepsTheChain(t *testing.T) {
	s, clock := switchChainTest(t)
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if st, err := chains.Load(s.ChainsPath); err != nil || len(st.Moves) != 1 { // a restart keeps the place
		t.Fatalf("on disk: %+v %v", st, err)
	}
	*clock = clock.Add(time.Second)
	if doc := switchSample(s, nil); doc.Chains == nil || len(doc.Chains.Chains) != 1 {
		t.Fatalf("while the pane starts the new agent: %+v", doc.Chains)
	}
	codex := sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", Name: "work", Status: "idle"}
	for range 2 { // no id read yet: a Codex chat before its first turn, which may take long
		if doc := switchSample(s, &codex); doc.Chains == nil || len(doc.Chains.Chains) != 1 {
			t.Fatalf("before the new agent's id: %+v", doc.Chains)
		}
		*clock = clock.Add(10 * time.Minute)
	}
	codex.SessionID = "c1"
	doc := switchSample(s, &codex)
	if doc.Chains == nil || len(doc.Chains.Chains) != 1 {
		t.Fatalf("after the switch: %+v", doc.Chains)
	}
	if c := doc.Chains.Chains[0]; len(c.Members) != 2 || !slices.ContainsFunc(c.Members, memberOf(codex).Same) {
		t.Fatalf("chain = %+v", c)
	}
	if got := chainInbox(s, lifeSnap(false).Sessions[2]); len(got) != 0 {
		t.Fatalf("cx heard %q", got)
	}
	d := s.news(proto.News{Pane: "%1"})
	if !strings.Contains(d.text, "you are chained with cx") {
		t.Fatalf("the new agent heard %q", d.text)
	}
	s.mu.Lock()
	moves := len(s.Chains.Moves)
	s.mu.Unlock()
	if moves != 0 {
		t.Fatalf("%d moves wait after the new agent showed", moves)
	}
}

// TestASwitchWithNoNewAgentStaysWhileItsPaneLives: a pane with no agent
// after a switch keeps its match, unseen, for the 2 minutes its agent has
// to show; once the pane closes, the match is gone.
func TestASwitchWithNoNewAgentStaysWhileItsPaneLives(t *testing.T) {
	s, clock := switchChainTest(t)
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	*clock = clock.Add(time.Minute)
	if doc := switchSample(s, nil); doc.Chains == nil || len(doc.Chains.Chains) != 1 {
		t.Fatalf("a minute on, its pane alive: %+v", doc.Chains)
	}
	snap := lifeSnap(false)
	snap.Sessions = slices.Clone(snap.Sessions[1:])
	snap.Panes = slices.DeleteFunc(slices.Clone(snap.Panes), func(p sample.Pane) bool { return p.ID == "%1" })
	var doc state.Doc
	s.publish(snap, func(d state.Doc) { doc = d })
	if doc.Chains != nil {
		t.Fatalf("its pane closed, it stayed: %+v", doc.Chains)
	}
	if got := chainInbox(s, lifeSnap(false).Sessions[2]); !slices.Equal(got, []string{"work left the chain"}) {
		t.Fatalf("cx heard %q", got)
	}
}

// TestASwitchTheGuardStopsKeepsNoMove: the old agent still runs, so a new
// agent started by hand later is not taken for it.
func TestASwitchTheGuardStopsKeepsNoMove(t *testing.T) {
	s, _ := switchChainTest(t)
	s.Actions.Check = func(advice.Guard) error { return errors.New("another process has pid 101 now") }
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); len(res.Ran) != 0 {
		t.Fatalf("%+v", res)
	}
	s.mu.Lock()
	moves := len(s.Chains.Moves)
	s.mu.Unlock()
	if moves != 0 {
		t.Fatalf("a stopped switch left %d moves", moves)
	}
}

// TestGuardArgv: matchblox starts Cursor behind its redraw guard (#399) on
// Linux and macOS, when it knows its own binary. Every other agent, Windows
// and a service that does not know its binary start as before.
func TestGuardArgv(t *testing.T) {
	cursor := []string{"cursor-agent", "--trust", "go"}
	guarded := []string{"env", "MATCHBLOX_SESSION=web", "/state/matchblox-guard", "guard", "--", "cursor-agent", "--trust", "go"}
	for _, tc := range []struct {
		link, goos, agent string
		argv, want        []string
	}{
		{"/state/matchblox-guard", "linux", sample.CursorAgent, cursor, guarded},
		{"/state/matchblox-guard", "darwin", sample.CursorAgent, cursor, guarded},
		{"/state/matchblox-guard", "windows", sample.CursorAgent, cursor, cursor},
		{"", "linux", sample.CursorAgent, cursor, cursor},
		{"/state/matchblox-guard", "linux", "claude", []string{"claude", "--name", "web"}, []string{"claude", "--name", "web"}},
		{"/state/matchblox-guard", "linux", "codex", []string{"codex", "go"}, []string{"codex", "go"}},
		{"/state/matchblox-guard", "linux", "opencode", []string{"opencode"}, []string{"opencode"}},
	} {
		if got := guardArgv(tc.link, tc.goos, tc.agent, "web", tc.argv); !slices.Equal(got, tc.want) {
			t.Errorf("guardArgv(%q, %q, %q): %q, want %q", tc.link, tc.goos, tc.agent, got, tc.want)
		}
	}
}

// TestGuardLink: the guard runs under its own name, a link to this binary
// beside the state file: tmux names a pane after its program, and a pane
// named matchblox is a console to the way back. The link follows the binary.
func TestGuardLink(t *testing.T) {
	s, _ := switchTest(t)
	dir := t.TempDir()
	s.StatePath = filepath.Join(dir, "state.json")
	if got := s.guardLink(); got != "" {
		t.Fatalf("a service that does not know its binary gives the link %q", got)
	}
	for _, exe := range []string{"/opt/matchblox", "/usr/local/bin/matchblox"} {
		s.Exe = exe
		link := s.guardLink()
		if link != filepath.Join(dir, guard.LinkName) {
			t.Fatalf("the link is %q, want %q", link, filepath.Join(dir, guard.LinkName))
		}
		if to, err := os.Readlink(link); err != nil || to != exe {
			t.Fatalf("the link goes to %q (%v), want %q", to, err, exe)
		}
	}
}

// TestNewAndRecoverStartCursorBehindTheGuard: the two ways matchblox starts
// Cursor both go through the guard, under the guard's own name.
func TestNewAndRecoverStartCursorBehindTheGuard(t *testing.T) {
	s, _ := switchTest(t)
	s.Home, s.GOOS, s.Exe = t.TempDir(), "linux", "/opt/matchblox"
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	args, _, err := s.matchLaunch(t.Context(), sample.CursorAgent, "work", t.TempDir(), "", "", true, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(s.StatePath), guard.LinkName)
	if got := strings.Join(args, " "); !strings.Contains(got, "env MATCHBLOX_SESSION=work "+link+" guard -- cursor-agent ") {
		t.Errorf("a new Cursor session starts as %q, want it behind the guard", got)
	}

	r, ran := recoverTest(t)
	r.GOOS, r.Exe = "linux", "/opt/matchblox"
	r.StatePath = filepath.Join(t.TempDir(), "state.json")
	ui := agentIn(t, r, sample.CursorAgent, "u1", "ui", "%5")
	publishOn(r, "100", ui)
	loseServer(r)
	if res := recoverAct(t, r, proto.Recover{All: true}, ""); res.Err != "" {
		t.Fatal(res.Err)
	}
	want := "-c " + ui.Cwd + " env MATCHBLOX_SESSION=ui " + filepath.Join(filepath.Dir(r.StatePath), guard.LinkName) + " guard -- cursor-agent --resume u1"
	if len(*ran) != 1 || !strings.HasSuffix(strings.Join((*ran)[0], " "), want) {
		t.Errorf("recover ran %q, want it to end with %q", *ran, want)
	}
}

// TestGuardLinkAtOnce: two Cursor sessions started at the same moment both
// get the guard: neither loses the link to the other making it.
func TestGuardLinkAtOnce(t *testing.T) {
	s, _ := switchTest(t)
	s.Exe = "/opt/matchblox"
	for round := range 300 {
		s.StatePath = filepath.Join(t.TempDir(), "state.json")
		var wg sync.WaitGroup
		var got [2]string
		for i := range got {
			wg.Go(func() { got[i] = s.guardLink() })
		}
		wg.Wait()
		if got[0] == "" || got[1] == "" {
			t.Fatalf("round %d: two launches at once got the links %q", round, got)
		}
	}
}

// worktreeSwitch is switchTest with %1 launched in a repository's main
// folder, its record's Workspace line set to workspace. It answers with
// the main folder and its worktree, links resolved.
func worktreeSwitch(t *testing.T, workspace func(main, wt string) string) (s *Service, ran *[][]string, main, wt string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, wt = filepath.Join(root, "main"), filepath.Join(root, "wt")
	repoWithWorktree(t, main, wt)
	s, ran = switchTest(t)
	s.IsDir = nil
	s.Home = t.TempDir()
	bundle := filepath.Join(s.matchContextRoot(), "match-old")
	if err := os.MkdirAll(bundle, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "handover.md"), []byte("Workspace: "+workspace(main, wt)+"\nGoal: CSV exports.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap := lifeSnap(false)
	snap.Sessions[0].Cwd = main
	snap.Sessions[0].MatchContext = filepath.Join(bundle, "awareness.md")
	s.publish(snap, func(state.Doc) {})
	return s, ran, main, wt
}

// respawnDir is the -c folder of the respawn among steps, or "".
func respawnDir(steps [][]string) string {
	for _, step := range steps {
		if i := slices.Index(step, "respawn-pane"); i >= 0 {
			if j := slices.Index(step[i:], "-c"); j >= 0 && i+j+1 < len(step) {
				return step[i+j+1]
			}
		}
	}
	return ""
}

// switchCapture is the capture.md a switch left, or "".
func switchCapture(t *testing.T, s *Service) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(s.matchContextRoot(), "*", "capture.md"))
	if len(files) != 1 {
		t.Fatalf("captures %q", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A record names /tmp: the agent's own text, so the switch never starts
// there. It starts in the launch folder and says why.
func TestSwitchWithARefusedWorkspaceStartsAtLaunch(t *testing.T) {
	s, ran, main, _ := worktreeSwitch(t, func(string, string) string { return "/tmp" })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := respawnDir(*ran); got != main {
		t.Errorf("respawn in %q; want %q", got, main)
	}
	if res.StartedIn != main {
		t.Errorf("StartedIn %q; want %q", res.StartedIn, main)
	}
	if want := "/tmp is not a worktree of this repository: it starts in " + main; res.WorkRefused != want {
		t.Errorf("WorkRefused %q; want %q", res.WorkRefused, want)
	}
	if capture := switchCapture(t, s); !strings.Contains(capture, fmt.Sprintf("Workspace: %q\n", main)) {
		t.Errorf("capture is not of %q: %s", main, capture)
	}
	if notes, ran := proto.StartNotes(res); !ran || slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "/tmp") }) {
		t.Errorf("skips %q are not only start notes", res.Skipped)
	}
}

func TestSwitchStartsInTheWorktree(t *testing.T) {
	s, ran, _, wt := worktreeSwitch(t, func(_, wt string) string { return wt })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}))
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := respawnDir(*ran); got != wt {
		t.Errorf("respawn in %q; want %q", got, wt)
	}
	if res.StartedIn != wt || res.WorkRefused != "" {
		t.Errorf("StartedIn %q, WorkRefused %q; want %q, none", res.StartedIn, res.WorkRefused, wt)
	}
	if trust := "projects={" + tomlString(wt) + "="; !slices.ContainsFunc((*ran)[0], func(a string) bool { return strings.HasPrefix(a, trust) }) {
		t.Errorf("Codex trusts no %q: %q", wt, (*ran)[0])
	}
	capture := switchCapture(t, s)
	for _, want := range []string{fmt.Sprintf("Workspace: %q\n", wt), "Command: git rev-parse --show-toplevel\n> " + wt + "\n"} {
		if !strings.Contains(capture, want) {
			t.Errorf("capture lacks %q: %s", want, capture)
		}
	}
	if _, ran := proto.StartNotes(res); !ran {
		t.Errorf("skips %q are not only start notes", res.Skipped)
	}
}

func TestSwitchRefusesAMovedWorkspace(t *testing.T) {
	s, ran, main, wt := worktreeSwitch(t, func(main, _ string) string { return main })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, ExpectedFolder: wt, NoRefresh: true}))
	if want := "the workspace changed to " + main + ": switch again"; res.Err != want {
		t.Errorf("err %q; want %q", res.Err, want)
	}
	if respawnDir(*ran) != "" {
		t.Errorf("a respawn ran: %q", *ran)
	}
}

// The worktree is made after the record named it: the confirm bound the
// switch to the launch folder the cache still held, and it was refused.
// That refusal asks Git again, so the next confirm names the worktree and
// its switch runs.
func TestASwitchAgainAfterAMovedWorkspaceRuns(t *testing.T) {
	s, ran, main, wt := worktreeSwitch(t, func(_, wt string) string { return wt })
	gitIn(t, "-C", main, "worktree", "remove", wt)
	go s.workLoop(t.Context())
	work := func() string {
		t.Helper()
		s.mu.Lock()
		s.mergeQueue()
		s.mu.Unlock()
		s.works.wait()
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur.Sessions[0].Work
	}
	if got := work(); got != main {
		t.Fatalf("Work %q before the worktree; want %q", got, main)
	}
	gitIn(t, "-C", main, "worktree", "add", "-q", wt)
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, ExpectedFolder: main, NoRefresh: true}))
	if want := "the workspace changed to " + wt + ": switch again"; res.Err != want {
		t.Fatalf("err %q; want %q", res.Err, want)
	}
	if got := work(); got != wt {
		t.Fatalf("Work %q after the refusal; want %q", got, wt)
	}
	res = s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, ExpectedFolder: wt, NoRefresh: true}))
	if res.Err != "" || respawnDir(*ran) != wt {
		t.Fatalf("err %q ran %q; want a respawn in %q", res.Err, *ran, wt)
	}
}

func TestSwitchWithNoTaskStartsInTheWorktree(t *testing.T) {
	s, ran, _, wt := worktreeSwitch(t, func(_, wt string) string { return wt })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "" || respawnDir(*ran) != wt || res.StartedIn != wt {
		t.Fatalf("err %q StartedIn %q ran %q; want a respawn in %q", res.Err, res.StartedIn, *ran, wt)
	}
}

func TestSwitchPreviewNamesTheWorktree(t *testing.T) {
	s, ran, _, wt := worktreeSwitch(t, func(_, wt string) string { return wt })
	res := s.act(t.Context(), proto.Act{RecID: "switch-preview:%1", From: "%2"})
	if res.Err != "" || !strings.Contains(res.Preview, fmt.Sprintf("Workspace: %q\n", wt)) || len(*ran) != 0 {
		t.Fatalf("preview %+v ran %q; want it of %q", res, *ran, wt)
	}
}

// An older console sends no ExpectedFolder: a record that moved since its
// confirm switches all the same.
func TestAnOldClientSwitchesAsBefore(t *testing.T) {
	s, ran, _, _ := worktreeSwitch(t, func(_, wt string) string { return wt })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, NoRefresh: true}))
	if res.Err != "" || respawnDir(*ran) == "" {
		t.Fatalf("err %q ran %q; want a switch", res.Err, *ran)
	}
}

// The console binds every switch to the folder its confirm shows: with no
// record, that is the launch folder, and the switch goes on.
func TestASwitchBoundToItsLaunchFolderRuns(t *testing.T) {
	s, ran := switchTest(t)
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff, ExpectedFolder: "/work/app"}))
	if res.Err != "" || respawnDir(*ran) != "/work/app" || res.StartedIn != "/work/app" {
		t.Fatalf("err %q StartedIn %q ran %q; want a respawn in /work/app", res.Err, res.StartedIn, *ran)
	}
}
