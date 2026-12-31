package accounts

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const conv = "fbfc4958-3f4c-4896-9ca7-c3afc9ab31d7"

// moveOf is a move from one folder to another whose agents are scripts.
func moveOf(t *testing.T, newAgent, oldAgent string) (Move, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	m := Move{Conversation: conv, Home: filepath.Join(dir, "home"), Project: "-src",
		From: filepath.Join(dir, "from"), To: filepath.Join(dir, "to"), FromName: "personal", ToName: "work",
		New: []string{"sh", "-c", newAgent}, Old: []string{"sh", "-c", oldAgent}, Report: filepath.Join(dir, "report"), Up: filepath.Join(dir, "up")}
	put(t, filepath.Join(m.From, "projects", "-src", conv+".jsonl"), "one\n")
	if err := os.MkdirAll(filepath.Join(m.To, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	return m, &bytes.Buffer{}
}

// inHome is the conversation's one file, in the agent's home.
func inHome(m Move) string {
	return filepath.Join(m.Home, ".claude", "projects", m.Project, m.Conversation+".jsonl")
}

func isLinkTo(t *testing.T, path, want string) bool {
	t.Helper()
	to, err := os.Readlink(path)
	return err == nil && to == want
}

func run(m Move, out *bytes.Buffer) int {
	return m.run(strings.NewReader(""), out, out, moveTimes{settle: 300 * time.Millisecond, steady: 200 * time.Millisecond, end: 3 * time.Second})
}

func TestMoveRunsTheAgentOnTheNewAccount(t *testing.T) {
	m, out := moveOf(t, "echo on new; sleep 0.5; exit 3", "echo on old")
	if code := run(m, out); code != 3 || out.String() != "on new\n" {
		t.Errorf("code %d, said %q", code, out)
	}
	if read(t, filepath.Join(m.To, "projects", "-src", conv+".jsonl")) != "one\n" {
		t.Error("the conversation is not at the new account")
	}
	if _, err := os.Stat(m.Report); !os.IsNotExist(err) {
		t.Error("a move that went through reports a failure")
	}
}

// The old agent writes the end of its turn after its pane is gone: the new
// one starts with that too.
func TestMoveWaitsForTheOldAgentsLastWords(t *testing.T) {
	m, out := moveOf(t, "sleep 0.5", "echo on old")
	file := filepath.Join(m.From, "projects", "-src", conv+".jsonl")
	old := exec.Command("sh", "-c", "sleep 0.5; echo last-turn >> "+file)
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = old.Wait() }()
	m.OldPID = old.Process.Pid
	if code := run(m, out); code != 0 {
		t.Fatalf("code %d, said %q", code, out)
	}
	if got := read(t, filepath.Join(m.To, "projects", "-src", conv+".jsonl")); got != "one\nlast-turn\n" {
		t.Errorf("the new account goes on without the last turn: %q", got)
	}
}

func TestMoveStartsNoSecondAgentWhileTheOldOneRuns(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old")
	old := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	code := m.run(strings.NewReader(""), out, out, moveTimes{settle: 300 * time.Millisecond, end: 600 * time.Millisecond})
	if code == 0 || strings.Contains(out.String(), "on new") || strings.Contains(out.String(), "on old") || !strings.Contains(out.String(), "claude --resume "+conv) {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); !strings.Contains(got, "has not ended") {
		t.Errorf("report %q", got)
	}
}

// Claude Code writes sessions/<pid>.json before it has opened the
// conversation: the file alone is not up.
func TestMoveGoesBackWhenTheAgentEndsRightAfterItsFile(t *testing.T) {
	m, out := moveOf(t, `mkdir -p "$TO/sessions"; echo {} > "$TO/sessions/$$.json"; sleep 0.3; exit 1`, "echo on old")
	t.Setenv("TO", m.To)
	if code := m.run(strings.NewReader(""), out, out, moveTimes{settle: time.Minute, steady: 2 * time.Second, end: time.Second}); code != 0 || !strings.Contains(out.String(), "on old") {
		t.Errorf("code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Up); !os.IsNotExist(err) {
		t.Errorf("it said it is up: %v", err)
	}
	if got := read(t, m.Report); !strings.Contains(got, "ended at once on work") {
		t.Errorf("report %q", got)
	}
}

func TestMoveSaysItIsUpWhenTheAgentStays(t *testing.T) {
	m, out := moveOf(t, `mkdir -p "$TO/sessions"; echo {} > "$TO/sessions/$$.json"; sleep 1.2; exit 1`, "echo on old")
	t.Setenv("TO", m.To)
	if code := m.run(strings.NewReader(""), out, out, moveTimes{settle: time.Minute, steady: 300 * time.Millisecond, end: time.Second}); code != 1 || strings.Contains(out.String(), "on old") {
		t.Errorf("an agent that was up went back: code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Up); err != nil {
		t.Errorf("it never said it is up: %v", err)
	}
}

// An agent that has ended but is not reaped yet writes no more.
func TestMoveTakesAZombieForEnded(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only /proc tells a zombie apart")
	}
	old := exec.Command("true")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Wait() })
	if began := time.Now(); !waitEnd(old.Process.Pid, 0, 2*time.Second) || time.Since(began) > time.Second {
		t.Errorf("waited %v for a zombie", time.Since(began))
	}
}

// Another process of the old agent's pid is not the old agent.
func TestMoveNeverEndsAnotherProcessOfThePid(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only /proc gives the start")
	}
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = other.Wait(); close(ended) }()
	t.Cleanup(func() { _ = other.Process.Kill(); <-ended })
	if !waitEnd(other.Process.Pid, 1, 300*time.Millisecond) {
		t.Error("waited for a process that is not the old agent")
	}
	select {
	case <-ended:
		t.Error("ended a process that is not the old agent")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestMoveAnAgentThatQuitsCleanlyStaysEnded(t *testing.T) {
	m, out := moveOf(t, "exit 0", "echo on old")
	if code := run(m, out); code != 0 || out.String() != "" {
		t.Errorf("code %d, said %q", code, out)
	}
}

func TestMoveFallsBackWhenTheNewAgentEndsAtOnce(t *testing.T) {
	m, out := moveOf(t, "exit 1", "echo on old; sleep 0.5")
	if code := run(m, out); code != 0 || !strings.Contains(out.String(), "on old") {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); !strings.Contains(got, "ended at once on work") || !strings.Contains(got, "personal") {
		t.Errorf("report %q", got)
	}
}

// The old agent has ended by then: the session must not be lost.
func TestMoveFallsBackWhenTheShareFails(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old; sleep 0.5")
	put(t, filepath.Join(m.To, "projects", "-src"), "a file where the folder goes")
	if code := run(m, out); code != 0 || strings.Contains(out.String(), "on new") || !strings.Contains(out.String(), "on old") {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); !strings.Contains(got, "did not reach work") || !strings.Contains(got, "personal") {
		t.Errorf("report %q", got)
	}
	if read(t, filepath.Join(m.From, "projects", "-src", conv+".jsonl")) != "one\n" {
		t.Error("the old account cannot go on with the conversation")
	}
}

func TestMoveThatRunsNowhereSaysHowToGoOn(t *testing.T) {
	m, out := moveOf(t, "exit 1", "exit 2")
	if code := run(m, out); code != 2 || !strings.Contains(out.String(), "claude --resume "+conv) {
		t.Errorf("code %d, said %q", code, out)
	}
}

func TestMoveSpecRoundTrip(t *testing.T) {
	m, _ := moveOf(t, "true", "true")
	path := filepath.Join(t.TempDir(), "move.json")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", fi.Mode(), err)
	}
	if got, err := loadMove(path); err != nil || got.Conversation != conv || len(got.New) != 3 {
		t.Errorf("read %+v, %v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the spec stays after it is read")
	}
}

// Hostile: a move's file is read again from disk.
func TestAMoveOfNoIdIsNotLoaded(t *testing.T) {
	for _, id := range []string{"--fork-session", "-x", "../x", "a/b", "a b", `a"b`, "a\nb", "*", ""} {
		m, _ := moveOf(t, "true", "true")
		m.Conversation = id
		path := filepath.Join(t.TempDir(), "move.json")
		if err := m.Save(path); err != nil {
			t.Fatal(err)
		}
		if _, err := loadMove(path); err == nil {
			t.Errorf("a move of the conversation %q is read", id)
		}
		if err := ShareConversation(m.Home, m.From, m.Project, id); err == nil {
			t.Errorf("the conversation %q is shared", id)
		}
		if err := LinkConversation(m.Home, m.To, m.Project, id); err == nil {
			t.Errorf("the conversation %q is linked", id)
		}
	}
}

func TestAMoveSharesAfterTheOldAgentEnded(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old")
	file := filepath.Join(m.From, "projects", "-src", conv+".jsonl")
	old := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	if code := m.run(strings.NewReader(""), out, out, moveTimes{settle: 300 * time.Millisecond, end: 600 * time.Millisecond}); code == 0 {
		t.Fatalf("code %d, said %q", code, out)
	}
	if fi, err := os.Lstat(file); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the conversation moved under a running agent: %v, %v", fi, err)
	}
	if _, err := os.Lstat(inHome(m)); !os.IsNotExist(err) {
		t.Errorf("the home holds the conversation of a running agent: %v", err)
	}

	m.OldPID = 0
	if code := run(m, out); code != 0 {
		t.Fatalf("code %d, said %q", code, out)
	}
	if fi, err := os.Lstat(inHome(m)); err != nil || !fi.Mode().IsRegular() || read(t, inHome(m)) != "one\n" {
		t.Errorf("the conversation is not in the home: %v, %v", fi, err)
	}
	if !isLinkTo(t, file, inHome(m)) {
		t.Error("the old account holds no link to the conversation")
	}
}

// The new agent finds the link when it starts.
func TestAMoveLinksIntoTheTarget(t *testing.T) {
	m, out := moveOf(t, `test -L "$TO/projects/-src/`+conv+`.jsonl" && echo linked`, "echo on old")
	t.Setenv("TO", m.To)
	if code := run(m, out); code != 0 || out.String() != "linked\n" {
		t.Fatalf("code %d, said %q", code, out)
	}
	if !isLinkTo(t, filepath.Join(m.To, "projects", "-src", conv+".jsonl"), inHome(m)) {
		t.Error("the new account's conversation is no link into the home")
	}
}

func TestAMoveCopiesNothing(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old")
	if code := run(m, out); code != 0 {
		t.Fatalf("code %d, said %q", code, out)
	}
	var files []string
	err := filepath.WalkDir(filepath.Dir(m.Home), func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.Contains(d.Name(), conv) {
			files = append(files, path)
		}
		return err
	})
	if err != nil || len(files) != 1 || files[0] != inHome(m) {
		t.Errorf("the conversation is in %q, %v: want only %s", files, err, inHome(m))
	}
}

// The default's folder is the home: its conversation is where it belongs.
func TestAMoveFromAndToTheDefaultLeavesTheHomeAsItIs(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old")
	def := filepath.Join(m.Home, ".claude")
	put(t, inHome(m), "one\n")
	account := m.To
	for _, c := range []struct{ from, to string }{{def, account}, {account, def}} {
		m.From, m.To = c.from, c.to
		out.Reset()
		if code := run(m, out); code != 0 || out.String() != "on new\n" {
			t.Fatalf("from %s: code %d, said %q", c.from, code, out)
		}
		if fi, err := os.Lstat(inHome(m)); err != nil || !fi.Mode().IsRegular() || read(t, inHome(m)) != "one\n" {
			t.Errorf("from %s: the home's conversation = %v, %v", c.from, fi, err)
		}
	}
	if !isLinkTo(t, filepath.Join(account, "projects", "-src", conv+".jsonl"), inHome(m)) {
		t.Error("the account holds no link to the conversation")
	}
}

// Two files that differ are both in the home: the move goes on and says so.
func TestAMoveGoesOnWhenBothAreKept(t *testing.T) {
	m, out := moveOf(t, "echo on new", "echo on old")
	put(t, inHome(m), "another\n")
	if code := run(m, out); code != 0 || !strings.Contains(out.String(), "on new") || !strings.Contains(out.String(), ErrBothKept.Error()) {
		t.Errorf("code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Report); !os.IsNotExist(err) {
		t.Error("a move that went through reports a failure")
	}
}
