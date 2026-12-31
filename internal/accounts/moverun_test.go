package accounts

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const conv = "fbfc4958-3f4c-4896-9ca7-c3afc9ab31d7"

// moveOf is a move from one folder to another whose agent is a script. The
// old account's agent says "on old" and ends well.
func moveOf(t *testing.T, newAgent string) (Move, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	m := Move{Conversation: conv, Home: filepath.Join(dir, "home"), Project: "-src",
		From: filepath.Join(dir, "from"), To: filepath.Join(dir, "to"), FromName: "personal", ToName: "work",
		New: []string{"sh", "-c", newAgent}, Old: []string{"sh", "-c", "echo on old"}, Report: filepath.Join(dir, "report"), Up: filepath.Join(dir, "up")}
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
	m, out := moveOf(t, "echo on new; sleep 0.5; exit 3")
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
	m, out := moveOf(t, "sleep 0.5")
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
	m, out := moveOf(t, "echo on new")
	old := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	code := m.run(strings.NewReader(""), out, out, moveTimes{settle: 300 * time.Millisecond, end: 600 * time.Millisecond})
	// A resume now would be a second agent on the conversation.
	if code == 0 || strings.Contains(out.String(), "on new") || strings.Contains(out.String(), "claude --resume") {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); !strings.Contains(got, "has not ended") {
		t.Errorf("report %q", got)
	}
}

// Claude Code writes sessions/<pid>.json before it has opened the
// conversation: the file alone is not up.
func TestAFailedStartRightAfterItsFileIsNotUp(t *testing.T) {
	m, out := moveOf(t, `mkdir -p "$TO/sessions"; echo {} > "$TO/sessions/$$.json"; sleep 0.3; exit 1`)
	t.Setenv("TO", m.To)
	if code := m.run(strings.NewReader(""), out, out, moveTimes{settle: time.Minute, steady: 2 * time.Second, end: time.Second}); code != 1 {
		t.Errorf("code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Up); !os.IsNotExist(err) {
		t.Errorf("it said it is up: %v", err)
	}
	if got := read(t, m.Report); got != "claude ended at once (exit 1)" {
		t.Errorf("report %q", got)
	}
}

func TestMoveSaysItIsUpWhenTheAgentStays(t *testing.T) {
	m, out := moveOf(t, `mkdir -p "$TO/sessions"; echo {} > "$TO/sessions/$$.json"; sleep 1.2; exit 1`)
	t.Setenv("TO", m.To)
	if code := m.run(strings.NewReader(""), out, out, moveTimes{settle: time.Minute, steady: 300 * time.Millisecond, end: time.Second}); code != 1 || out.String() != "" {
		t.Errorf("an agent that was up is said to have failed: code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Report); !os.IsNotExist(err) {
		t.Error("an agent that was up reports a failure")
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
	m, out := moveOf(t, "exit 0")
	if code := run(m, out); code != 0 || out.String() != "" {
		t.Errorf("code %d, said %q", code, out)
	}
}

// keys counts how often a move waits for a key once it has said that it
// failed: before that the agent reads the terminal.
type keys struct {
	report string
	asked  int
}

func (k *keys) Read([]byte) (int, error) {
	if _, err := os.Stat(k.report); err == nil {
		k.asked++
	}
	return 0, io.EOF
}

// The new agent ends at once: nothing starts in its place. The pane says
// why and how to go on, and stays until a key.
func TestAFailedStartDoesNotGoBack(t *testing.T) {
	m, out := moveOf(t, "exit 4")
	in := &keys{report: m.Report}
	if code := m.run(in, out, out, moveTimes{settle: 300 * time.Millisecond, steady: 200 * time.Millisecond, end: 3 * time.Second}); code != 4 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); got != "claude ended at once (exit 4)" {
		t.Errorf("report %q", got)
	}
	for _, want := range []string{"did not start on work: claude ended at once (exit 4)", "claude --resume " + conv, "Enter closes this pane."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the pane lacks %q: %q", want, out)
		}
	}
	if in.asked != 1 {
		t.Errorf("the pane waited for %d keys, want 1", in.asked)
	}
	if _, err := os.Stat(m.Up); !os.IsNotExist(err) {
		t.Errorf("it said it is up: %v", err)
	}
	// Both accounts can go on with it: the old one's is a link to the home's.
	if read(t, inHome(m)) != "one\n" || !isLinkTo(t, filepath.Join(m.From, "projects", "-src", conv+".jsonl"), inHome(m)) {
		t.Error("the old account cannot go on with the conversation")
	}
}

// The service keeps the pane of a hand off when its command ends: the
// words stay on the screen, and the record's acts find the pane free.
func TestAFailedStartOnAKeptPaneWaitsForNoKey(t *testing.T) {
	m, out := moveOf(t, "exit 4")
	m.Stays = true
	in := &keys{report: m.Report}
	if code := m.run(in, out, out, moveTimes{settle: 300 * time.Millisecond, steady: 200 * time.Millisecond, end: 3 * time.Second}); code != 4 || in.asked != 0 {
		t.Errorf("code %d, waited for %d keys, said %q", code, in.asked, out)
	}
	if !strings.Contains(out.String(), "claude --resume "+conv) || strings.Contains(out.String(), "Enter closes") {
		t.Errorf("the pane says %q", out)
	}
}

// The service keeps the pane and offers its acts there: a move whose old
// agent did not end leaves the pane too, and reads no key.
func TestAStayingMoveWaitsForNoKeyWhenTheOldAgentRuns(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	m.Stays = true
	old := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	in, typing, err := os.Pipe() // a terminal nobody types into
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = typing.Close(); _ = in.Close() })
	done := make(chan int, 1)
	go func() {
		done <- m.run(in, out, out, moveTimes{settle: 300 * time.Millisecond, end: 300 * time.Millisecond})
	}()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the move still holds its pane: it waits for a key")
	}
	if got := out.String(); strings.Contains(got, "claude --resume") || strings.Contains(got, "Enter closes") || strings.Contains(got, "on new") ||
		!strings.Contains(got, "has not ended (pid "+strconv.Itoa(m.OldPID)+"): end it first") {
		t.Errorf("the pane says %q", got)
	}
	if got := read(t, m.Report); !strings.Contains(got, "has not ended") {
		t.Errorf("report %q", got)
	}
}

// The conversation never left the old account: a plain resume would find
// none, so the pane says where it is.
func TestAShareThatDidNotReachTheHomeSaysWhereTheConversationIs(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	put(t, filepath.Join(inHome(m), "in-the-way"), "a folder where the conversation goes")
	if code := run(m, out); code == 0 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); !strings.Contains(got, "matchblox: the conversation is still on personal\n") || strings.Contains(got, "claude --resume") || strings.Contains(got, "on new") {
		t.Errorf("the pane says %q", got)
	}
	if read(t, filepath.Join(m.From, "projects", "-src", conv+".jsonl")) != "one\n" {
		t.Error("the old account cannot go on with the conversation")
	}
}

// The conversation is in the home, and only its link into the new account
// failed: a plain resume goes on with it.
func TestAShareThatReachedTheHomeSaysHowToGoOn(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	put(t, filepath.Join(m.To, "projects", "-src"), "a file where the folder goes")
	if code := run(m, out); code == 0 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); !strings.Contains(got, "matchblox: go on with: claude --resume "+conv+"\n") || strings.Contains(got, "is still on") {
		t.Errorf("the pane says %q", got)
	}
	if read(t, inHome(m)) != "one\n" {
		t.Error("the conversation is not in the home")
	}
}

// The conversation did not reach the new account: no agent starts, and the
// old account still holds it.
func TestAFailedStartOfAShareStartsNoAgent(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	put(t, filepath.Join(m.To, "projects", "-src"), "a file where the folder goes")
	if code := run(m, out); code == 0 || strings.Contains(out.String(), "on new") {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := read(t, m.Report); !strings.HasPrefix(got, "the conversation is not shared with work: ") {
		t.Errorf("report %q", got)
	}
	if read(t, filepath.Join(m.From, "projects", "-src", conv+".jsonl")) != "one\n" {
		t.Error("the old account cannot go on with the conversation")
	}
}

// typed is a terminal a person typed text into, and then left.
func typed(t *testing.T, text string) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := w.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return r
}

const paneAsks = "matchblox: o then Enter starts it again on personal · n then Enter tries work again · Enter closes this pane.\n"

// A switch from the console that failed: nobody keeps the pane, so it asks
// there, and starts nothing before an answer.
func TestAFailedSwitchAsksInItsPane(t *testing.T) {
	m, out := moveOf(t, "echo on new; exit 4")
	if code := m.run(typed(t, "\n"), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 4 {
		t.Errorf("code %d, said %q", code, out)
	}
	want := "on new\nmatchblox: the session did not start on work: claude ended at once (exit 4)\nmatchblox: go on with: claude --resume " + conv + "\n" + paneAsks
	if out.String() != want {
		t.Errorf("the pane says %q, want %q", out, want)
	}
}

func TestOStartsTheOldAccount(t *testing.T) {
	m, out := moveOf(t, "exit 4")
	m.Old = []string{"sh", "-c", "echo on old; sleep 0.5; exit 3"}
	if code := m.run(typed(t, "o\n"), out, out, moveTimes{settle: 300 * time.Millisecond, steady: 200 * time.Millisecond, end: time.Second}); code != 3 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); !strings.HasSuffix(got, paneAsks+"on old\n") || strings.Count(got, paneAsks) != 1 {
		t.Errorf("the pane says %q, want the old account's agent after one question", got)
	}
	// The service heard of the first failure only, and of no agent that is up.
	if got := read(t, m.Report); got != "claude ended at once (exit 4)" {
		t.Errorf("report %q", got)
	}
	if _, err := os.Stat(m.Up); !os.IsNotExist(err) {
		t.Errorf("it said the agent is up on the new account: %v", err)
	}

	// It ends at once there too: the same question comes back.
	m, out = moveOf(t, "exit 4")
	m.Old = []string{"sh", "-c", "echo on old; exit 5"}
	if code := m.run(typed(t, "o\n\n"), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 5 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); strings.Count(got, paneAsks) != 2 || strings.Count(got, "on old\n") != 1 || !strings.Contains(got, "did not start on personal: claude ended at once (exit 5)") {
		t.Errorf("the pane says %q, want the question again after the old account's agent ended", got)
	}
}

func TestNTriesTheNewAccountAgain(t *testing.T) {
	m, out := moveOf(t, `test -e "$TO/second" && { echo on new; exit 0; }; touch "$TO/second"; exit 4`)
	t.Setenv("TO", m.To)
	if code := m.run(typed(t, "n\n"), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 0 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); !strings.HasSuffix(got, paneAsks+"on new\n") || strings.Count(got, paneAsks) != 1 || strings.Contains(got, "on old") {
		t.Errorf("the pane says %q, want the new account's agent after one question", got)
	}
	if !isLinkTo(t, filepath.Join(m.To, "projects", "-src", conv+".jsonl"), inHome(m)) {
		t.Error("the new account's conversation is no link into the home")
	}
	// The service stopped listening at the first failure.
	if _, err := os.Stat(m.Up); !os.IsNotExist(err) {
		t.Errorf("the second try wrote its word: %v", err)
	}

	// The second try fails too: the question comes back, and Enter closes.
	m, out = moveOf(t, "exit 4")
	if code := m.run(typed(t, "n\n\n"), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 4 || strings.Count(out.String(), paneAsks) != 2 {
		t.Errorf("code %d, said %q", code, out)
	}
}

func TestEnterOrAClosedInputClosesThePane(t *testing.T) {
	for name, text := range map[string]string{"Enter": "\n", "Enter in a raw terminal": "\r", "a closed input": "", "o with no Enter, then closed": "o"} {
		m, out := moveOf(t, "exit 4")
		if code := m.run(typed(t, text), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 4 {
			t.Errorf("%s: code %d, said %q", name, code, out)
		}
		if got := out.String(); strings.Count(got, paneAsks) != 1 || strings.Contains(got, "on old") {
			t.Errorf("%s: the pane says %q, want one question and no agent", name, got)
		}
	}
}

func TestAnotherKeyAsksAgain(t *testing.T) {
	m, out := moveOf(t, "exit 4")
	if code := m.run(typed(t, "x\noo\n y \n\n"), out, out, moveTimes{settle: time.Minute, steady: time.Minute, end: time.Second}); code != 4 {
		t.Errorf("code %d, said %q", code, out)
	}
	if got := out.String(); strings.Count(got, paneAsks) != 4 || strings.Contains(got, "on old") {
		t.Errorf("the pane says %q, want the question four times and no agent", got)
	}
}

// pane is what a move's pane shows, read while the move still runs.
type pane struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *pane) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}

func (p *pane) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

// shows waits until the pane holds text.
func (p *pane) shows(t *testing.T, text string) {
	t.Helper()
	for began := time.Now(); !strings.Contains(p.String(), text); time.Sleep(10 * time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("the pane never says %q: %q", text, p.String())
		}
	}
}

// slowMove is a console's move whose old agent ignores its end, in a pane
// with a terminal: typing writes to it, the move's end comes on done.
func slowMove(t *testing.T) (m Move, out *pane, old *exec.Cmd, typing *os.File, done chan int) {
	t.Helper()
	m, _ = moveOf(t, "echo on new")
	old = exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	in, typing, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = typing.Close(); _ = in.Close() })
	out, done = &pane{}, make(chan int, 1)
	go func() {
		done <- m.run(in, out, out, moveTimes{settle: 300 * time.Millisecond, steady: 200 * time.Millisecond, end: 300 * time.Millisecond})
	}()
	return m, out, old, typing, done
}

// The console keeps no record of a switch: its pane is the only place that
// knows the conversation. It waits for the old agent, however long that
// takes, and then asks how to go on.
func TestAConsoleMoveAsksOnceTheOldAgentEnded(t *testing.T) {
	m, out, old, typing, done := slowMove(t)
	out.shows(t, "Enter closes this pane.")
	if got := out.String(); !strings.Contains(got, "kill "+strconv.Itoa(m.OldPID)) || strings.Contains(got, "o then Enter") || strings.Contains(got, "claude --resume") {
		t.Errorf("while the old agent runs the pane says %q", got)
	}
	time.Sleep(500 * time.Millisecond) // longer than the move waits before it gives up
	if _, err := os.Lstat(inHome(m)); !os.IsNotExist(err) {
		t.Fatalf("the conversation moved under a running agent: %v", err)
	}
	select {
	case code := <-done:
		t.Fatalf("the pane closed while the old agent runs: code %d, %q", code, out)
	default:
	}

	_ = old.Process.Kill()
	out.shows(t, paneAsks)
	if got := out.String(); strings.Contains(got, "on new") || strings.Contains(got, "on old") || !strings.Contains(got, "matchblox: go on with: claude --resume "+conv+"\n") {
		t.Errorf("once the old agent ended the pane says %q", got)
	}
	if read(t, inHome(m)) != "one\n" {
		t.Error("the conversation is not shared")
	}
	if _, err := typing.WriteString("n\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(out.String(), "on new") {
			t.Errorf("after n: code %d, %q", code, out)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("n started nothing: %q", out)
	}
}

func TestEnterStillClosesWhileTheOldAgentRuns(t *testing.T) {
	m, out, _, typing, done := slowMove(t)
	out.shows(t, "Enter closes this pane.")
	if _, err := typing.WriteString("o\n\n"); err != nil { // o starts nothing while it runs
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Enter did not close the pane: %q", out)
	}
	if got := out.String(); strings.Contains(got, "on old") || strings.Contains(got, "on new") || strings.Contains(got, "o then Enter") {
		t.Errorf("the pane says %q", got)
	}
	if _, err := os.Lstat(inHome(m)); !os.IsNotExist(err) {
		t.Errorf("the conversation moved under a running agent: %v", err)
	}
}

// The old agent may still write: its pane offers no start.
func TestAnOldAgentThatHasNotEndedGetsNoQuestion(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	old := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill(); <-ended })
	m.OldPID = old.Process.Pid
	m.run(typed(t, "o\nn\n"), out, out, moveTimes{settle: 300 * time.Millisecond, end: 600 * time.Millisecond})
	if got := out.String(); strings.Contains(got, "on old") || strings.Contains(got, "on new") || strings.Contains(got, "o then Enter") || !strings.HasSuffix(got, "Enter closes this pane.\n") {
		t.Errorf("the pane says %q", got)
	}
}

func TestMoveSpecRoundTrip(t *testing.T) {
	m, _ := moveOf(t, "true")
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
		m, _ := moveOf(t, "true")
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
	m, out := moveOf(t, "echo on new")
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
	m, out := moveOf(t, `test -L "$TO/projects/-src/`+conv+`.jsonl" && echo linked`)
	t.Setenv("TO", m.To)
	if code := run(m, out); code != 0 || out.String() != "linked\n" {
		t.Fatalf("code %d, said %q", code, out)
	}
	if !isLinkTo(t, filepath.Join(m.To, "projects", "-src", conv+".jsonl"), inHome(m)) {
		t.Error("the new account's conversation is no link into the home")
	}
}

func TestAMoveCopiesNothing(t *testing.T) {
	m, out := moveOf(t, "echo on new")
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
	m, out := moveOf(t, "echo on new")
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

// Of two files that differ one gave way: the move goes on and says so.
func TestAMoveGoesOnWhenBothAreKept(t *testing.T) {
	m, out := moveOf(t, "echo on new")
	put(t, inHome(m), "another\n")
	if code := run(m, out); code != 0 || !strings.Contains(out.String(), "on new") || !strings.Contains(out.String(), ErrBothKept.Error()) {
		t.Errorf("code %d, said %q", code, out)
	}
	if _, err := os.Stat(m.Report); !os.IsNotExist(err) {
		t.Error("a move that went through reports a failure")
	}
	// The service reads it there: the pane is not the only place that says it.
	if got := read(t, m.Up); !strings.HasSuffix(got, ErrBothKept.Error()) || strings.Contains(got, "\n") {
		t.Errorf("the move's word to the service = %q", got)
	}
}
