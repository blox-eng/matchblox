package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/state"
)

const moveID = "fbfc4958-3f4c-4896-9ca7-c3afc9ab31d7"

// moveTest is a service whose %1 runs conversation moveID on default, with
// an account work signed in to another login.
func moveTest(t *testing.T) (s *Service, ran *[][]string, home, work string) {
	t.Helper()
	s, ran, home = accountTest(t)
	s.IsDir = func(path string) bool { return path == "/work/app" || path == "/work/tree" }
	s.StatePath, s.Exe, s.settle = filepath.Join(home, "state", "state.json"), "/usr/bin/matchblox", 5*time.Second
	signedIn(t, filepath.Join(home, ".claude.json"), "alice@home.example", "a1")
	writeTest(t, filepath.Join(home, ".claude", "projects", "-work-app", moveID+".jsonl"), "one\n")
	work = prepared(t, home, "claude", "work")
	signedIn(t, filepath.Join(work, ".claude.json"), "alice@work.example", "a2")
	s.publish(moveSnap(), func(state.Doc) {})
	standInPane(s)
	paneWord = func(m accounts.Move) (string, string) { return m.Up, "" }
	return s, ran, home, work
}

// paneWord is what the pane of a move says, and the file it says it in.
var paneWord func(accounts.Move) (path, text string)

// standInPane stands in for the command a move runs in its pane.
func standInPane(s *Service) {
	inner := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		if len(argv) > 1 && argv[len(argv)-2] == accounts.MoveRun {
			b, err := os.ReadFile(argv[len(argv)-1])
			if err != nil {
				return err
			}
			var m accounts.Move
			if err := json.Unmarshal(b, &m); err != nil {
				return err
			}
			if path, text := paneWord(m); path != "" {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					return err
				}
			}
			moves[argv[len(argv)-1]] = m
		}
		return inner(argv)
	}
}

// moves are the moves the panes of these tests ran, by their file, which is
// gone once a move is answered.
var moves = map[string]accounts.Move{}

func moveSnap() sample.Snapshot {
	snap := lifeSnap(false)
	snap.Sessions[0].SessionID, snap.Sessions[0].Work = moveID, "/work/tree"
	return snap
}

func moveTo(t *testing.T, pane, name string) proto.Act {
	t.Helper()
	return switchAct(t, pane, proto.SwitchAgent{Agent: "claude", On: name})
}

func TestMoveKeepsTheConversation(t *testing.T) {
	s, ran, home, work := moveTest(t)
	bundle := filepath.Join(s.matchContextRoot(), "match-1")
	writeTest(t, filepath.Join(bundle, "awareness.md"), "brief")
	snap := moveSnap()
	snap.Sessions[0].MatchContext = filepath.Join(bundle, "awareness.md")
	s.publish(snap, func(state.Doc) {})

	res := s.act(t.Context(), moveTo(t, "%1", "work"))
	if res.Err != "" || len(*ran) != 1 || res.StartedIn != "/work/app" {
		t.Fatalf("%+v ran %q", res, *ran)
	}
	step := (*ran)[0]
	if i := slices.Index(step, "-c"); !slices.Contains(step, "respawn-pane") || i < 0 || step[i+1] != "/work/app" || step[len(step)-2] != "move-run" {
		t.Fatalf("ran %q", step)
	}
	m, ok := moves[step[len(step)-1]]
	if !ok || m.OldPID != 101 || m.OldStart != 7 {
		t.Fatalf("the pane's move = %+v", m)
	}
	if _, err := os.Stat(filepath.Dir(step[len(step)-1])); !os.IsNotExist(err) {
		t.Errorf("the move's folder stays: %v", err)
	}
	now := strings.Join(m.New, " ")
	for _, want := range []string{"CLAUDE_CONFIG_DIR=" + work, "-u ANTHROPIC_API_KEY", "claude --resume " + moveID, "MATCHBLOX_CONTEXT=" + snap.Sessions[0].MatchContext, "--add-dir " + bundle} {
		if !strings.Contains(now, want) {
			t.Errorf("the new agent's command lacks %q: %s", want, now)
		}
	}
	if m.From != filepath.Join(home, ".claude") || m.To != work || m.Conversation != moveID || m.Home != home || m.Project != "-work-app" {
		t.Errorf("the move = %+v", m)
	}
	if strings.Contains(now, proto.DefaultHandoff) || res.Preview != "" {
		t.Error("a move sends a prompt")
	}
}

// movedOnce is the move the pane of the one switch of a test ran.
func movedOnce(t *testing.T, ran [][]string) accounts.Move {
	t.Helper()
	if len(ran) != 1 {
		t.Fatalf("ran %q, want one respawn", ran)
	}
	m, ok := moves[ran[0][len(ran[0])-1]]
	if !ok {
		t.Fatalf("ran %q, want a move", ran)
	}
	return m
}

func TestTheNewAgentContinuesTheSameConversation(t *testing.T) {
	s, ran, _, work := moveTest(t)
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	m := movedOnce(t, *ran)
	i := slices.Index(m.New, "claude")
	if i < 0 || !slices.Equal(m.New[i:], []string{"claude", "--resume", moveID}) {
		t.Fatalf("the new agent runs %q, want only claude --resume %s", m.New, moveID)
	}
	if !slices.Equal(m.New[:i], []string{"env", "-u", "CLAUDE_CODE_OAUTH_TOKEN", "-u", "ANTHROPIC_API_KEY", "-u", "ANTHROPIC_AUTH_TOKEN",
		"CLAUDE_CONFIG_DIR=" + work, "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1"}) {
		t.Errorf("the new agent's environment = %q", m.New[:i])
	}
	for _, not := range []string{"--name", "--fork-session"} {
		if slices.Contains(m.New, not) || slices.Contains(m.Old, not) {
			t.Errorf("the conversation is resumed with %s: %q, %q", not, m.New, m.Old)
		}
	}
	// Only this resume takes the conversation of another login.
	const quiet = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"
	if strings.Contains(strings.Join(m.Old, " "), quiet) || strings.Contains(strings.Join((*ran)[0], " "), quiet) || os.Getenv(quiet) != "" {
		t.Errorf("%s is set past the new agent: %q, %q", quiet, m.Old, (*ran)[0])
	}
	// What the pane runs when the person asks for the old account there.
	if want := []string{"env", "-u", "CLAUDE_CONFIG_DIR", "claude", "--resume", moveID}; !slices.Equal(m.Old, want) {
		t.Errorf("on the old account the pane would run %q, want %q", m.Old, want)
	}
}

func TestAMoveToTheDefaultTakesTheTokenOut(t *testing.T) {
	s, ran, home, work := moveTest(t)
	snap := moveSnap()
	snap.Sessions[0].AccountDir = work
	s.publish(snap, func(state.Doc) {})
	if res := s.act(t.Context(), moveTo(t, "%1", "default")); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	m := movedOnce(t, *ran)
	want := []string{"env", "-u", "CLAUDE_CONFIG_DIR", "-u", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1", "claude", "--resume", moveID}
	if !slices.Equal(m.New, want) {
		t.Errorf("the new agent runs %q, want %q", m.New, want)
	}
	if m.From != work || m.To != filepath.Join(home, ".claude") || m.Project != "-work-app" {
		t.Errorf("the move = %+v", m)
	}
}

func TestMoveRefusals(t *testing.T) {
	s, ran, home, _ := moveTest(t)
	signedIn(t, filepath.Join(prepared(t, home, "claude", "studio"), ".claude.json"), "alice@home.example", "a1")
	prepared(t, home, "claude", "bare")
	fresh := moveSnap()
	fresh.Sessions[1].Busy, fresh.Sessions[1].Status = false, "idle"
	fresh.Sessions[2].Cwd = "/work/app"
	s.publish(fresh, func(state.Doc) {})
	noY := moveTo(t, "%1", "work")
	noY.Confirm = ""
	for name, c := range map[string]struct {
		act  proto.Act
		want string
	}{
		"not signed in":    {moveTo(t, "%1", "bare"), "bare is not signed in: sign in under Machine › accounts"},
		"where it is":      {moveTo(t, "%1", "default"), "work is on default already"},
		"no such account":  {moveTo(t, "%1", "nope"), "no claude account nope"},
		"codex":            {switchAct(t, "%3", proto.SwitchAgent{Agent: "codex", On: "default"}), "only Claude Code conversations move"},
		"another process":  {switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", On: "work", ExpectedPID: 5}), "changed"},
		"no y":             {noY, "needs confirm"},
		"no account named": {switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", Account: "work"}), "runs claude already"},
	} {
		if res := s.act(t.Context(), c.act); !strings.Contains(res.Err, c.want) || !res.Refused || len(*ran) != 0 {
			t.Errorf("%s: %+v ran %q, want %q", name, res, *ran, c.want)
		}
	}
}

// A switch that cannot work says what to do about it, and stops nothing.
func TestRefusalsNameTheirFix(t *testing.T) {
	for name, c := range map[string]struct {
		set      func(home string, snap *sample.Snapshot)
		to, want string
	}{
		"same login": {func(home string, _ *sample.Snapshot) {
			signedIn(t, filepath.Join(prepared(t, home, "claude", "personal"), ".claude.json"), "alice@home.example", "a1")
		}, "personal", "Same login as default. The limits are the same. Sign personal in to another login: Machine › Accounts."},
		"no conversation": {func(_ string, snap *sample.Snapshot) {
			snap.Sessions[0].SessionID = "0d5c7a46-5a52-4b0e-9d43-5f3f1c0a2b11"
		},
			"work", "hearth-api has no conversation to move yet. Send it one message first."},
		"no id": {func(_ string, snap *sample.Snapshot) { snap.Sessions[0].SessionID = "" },
			"work", "hearth-api has no conversation to move yet. Send it one message first."},
		"two panes": {func(_ string, snap *sample.Snapshot) { snap.Sessions[1].SessionID = moveID },
			"work", "hearth-api is open in two panes. Close one first."},
		"bad id": {func(_ string, snap *sample.Snapshot) { snap.Sessions[0].SessionID = "--fork-session" },
			"work", "hearth-api has a conversation id that matchblox does not read. Start a new session for it."},
	} {
		s, ran, home, _ := moveTest(t)
		snap := moveSnap()
		snap.Sessions[0].Name = "hearth-api"
		c.set(home, &snap)
		s.publish(snap, func(state.Doc) {})
		res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", On: c.to, Anyway: true}))
		if res.Err != c.want || !res.Refused || len(*ran) != 0 {
			t.Errorf("%s: %+v ran %q, want the refusal %q and no step", name, res, *ran, c.want)
		}
	}
}

func TestMoveAsksAgainWhileItWorks(t *testing.T) {
	s, ran, home, _ := moveTest(t)
	writeTest(t, filepath.Join(home, ".claude", "projects", "-work-app", "s2.jsonl"), "one\n")
	if res := s.act(t.Context(), moveTo(t, "%2", "work")); !strings.Contains(res.Err, "y again") || len(*ran) != 0 {
		t.Fatalf("%+v ran %q", res, *ran)
	}
	if res := s.act(t.Context(), switchAct(t, "%2", proto.SwitchAgent{Agent: "claude", On: "work", Anyway: true})); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("%+v ran %q", res, *ran)
	}
}

const lineOfACutTurn = "This session moved to another account. Check if your last action finished, then carry on."

// cutMove is the move of %2, which works, to work, on the second y, as its
// pane read it, and the step that started that pane. name, when not empty,
// is the session's name.
func cutMove(t *testing.T, name string) (accounts.Move, []string) {
	t.Helper()
	s, ran, home, _ := moveTest(t)
	writeTest(t, filepath.Join(home, ".claude", "projects", "-work-app", "s2.jsonl"), "one\n")
	if name != "" {
		snap := moveSnap()
		snap.Sessions[1].Name = name
		s.publish(snap, func(state.Doc) {})
	}
	if res := s.act(t.Context(), switchAct(t, "%2", proto.SwitchAgent{Agent: "claude", On: "work", Anyway: true})); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	return movedOnce(t, *ran), (*ran)[0]
}

// Hostile: the line is a constant, and what a session is named never
// reaches the agent's command.
func TestTheLineIsOneArgument(t *testing.T) {
	plain, _ := cutMove(t, "")
	for _, name := range []string{"--dangerously-skip-permissions", `x" --fork-session "`, "it's; rm -rf ~", "a\nb", "$(id)"} {
		m, step := cutMove(t, name)
		if len(m.New) != len(plain.New) || m.New[len(m.New)-1] != lineOfACutTurn {
			t.Errorf("%q: the new agent runs %q, want the %d arguments of %q", name, m.New, len(plain.New), plain.New)
		}
		// The pane's command names the move's file only: no shell reads the line.
		if n := len(step); step[n-2] != accounts.MoveRun || strings.Contains(strings.Join(step[n-3:], " "), "moved to another account") {
			t.Errorf("%q: the pane runs %q", name, step)
		}
		for _, arg := range slices.Concat(m.New, m.Old) {
			if strings.Contains(arg, name) {
				t.Errorf("%q: the session's name is in the argument %q", name, arg)
			}
		}
	}
}

// Hostile: an id comes from disk. One that is no id reaches no file and no
// command, even when a file of its name is there.
func TestASwitchRefusesAnIdThatIsNoId(t *testing.T) {
	for _, id := range []string{"--fork-session", "-x", "../x", "a/b", "a b", `a"b`, "a'b", "a\nb", "*", ""} {
		s, ran, home, _ := moveTest(t)
		writeTest(t, filepath.Join(home, ".claude", "projects", "-work-app", id+".jsonl"), "one\n")
		snap := moveSnap()
		snap.Sessions[0].SessionID = id
		s.publish(snap, func(state.Doc) {})
		res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", On: "work", Anyway: true}))
		want := "has a conversation id that matchblox does not read"
		if id == "" {
			want = "has no conversation to move"
		}
		if !res.Refused || !strings.Contains(res.Err, want) || len(*ran) != 0 {
			t.Errorf("%q: %+v ran %q, want the refusal %q", id, res, *ran, want)
		}
		if left, _ := filepath.Glob(filepath.Join(s.matchContextRoot(), "move-*")); len(left) != 0 {
			t.Errorf("%q: a move was written: %q", id, left)
		}
	}
}

func TestACutTurnGetsOneLine(t *testing.T) {
	m, _ := cutMove(t, "")
	i := slices.Index(m.New, "claude")
	if i < 0 || !slices.Equal(m.New[i:], []string{"claude", "--resume", "s2", lineOfACutTurn}) {
		t.Errorf("the new agent runs %q, want it to end with the line", m.New)
	}
}

// A session that waits at a prompt is cut like one that works: what it
// asked for did not run.
func TestASwitchOfASessionThatAsksGetsTheLine(t *testing.T) {
	s, ran, _, _ := moveTest(t)
	snap := moveSnap()
	snap.Sessions[0].Permits = true
	s.publish(snap, func(state.Doc) {})
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "needs you") || len(*ran) != 0 {
		t.Fatalf("%+v ran %q, want the second y asked for", res, *ran)
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", On: "work", Anyway: true})); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	if m := movedOnce(t, *ran); m.New[len(m.New)-1] != lineOfACutTurn {
		t.Errorf("the new agent runs %q, want it to end with the line", m.New)
	}
}

// The session is read twice, and the second read is the one the respawn
// acts on: it says if a turn is cut.
func TestTheCutIsWhatTheLastReadSaw(t *testing.T) {
	for name, c := range map[string]struct {
		first, last bool // it works at the read
		want        string
	}{
		"a turn began meanwhile":   {false, true, lineOfACutTurn},
		"the turn ended meanwhile": {true, false, moveID},
	} {
		s, ran, _, _ := moveTest(t)
		at := func(works bool) sample.Snapshot {
			snap := moveSnap()
			if works {
				snap.Sessions[0].Busy, snap.Sessions[0].Status = true, "busy"
			}
			return snap
		}
		s.publish(at(c.first), func(state.Doc) {})
		isDir, read := s.IsDir, false
		s.IsDir = func(path string) bool { // between the two reads
			if !read {
				read = true
				s.publish(at(c.last), func(state.Doc) {})
			}
			return isDir(path)
		}
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", On: "work", Anyway: true})); res.Err != "" || !read {
			t.Fatalf("%s: %+v, read again %v", name, res, read)
		}
		if m := movedOnce(t, *ran); m.New[len(m.New)-1] != c.want {
			t.Errorf("%s: the new agent runs %q, want it to end with %q", name, m.New, c.want)
		}
	}
}

// The line is for the agent the switch cut, on the account it moves to.
func TestTheOldAccountGetsNoLine(t *testing.T) {
	if m, _ := cutMove(t, ""); slices.Contains(m.Old, lineOfACutTurn) {
		t.Errorf("on the old account the pane would send the line: %q", m.Old)
	}
}

// After a switch from the console that failed, the person picks in the pane
// how to go on, and the service hears of it from its samples only. The seat
// says the login of the agent that runs then, and the chat shows a change
// of account only when there was one.
func TestTheSeatFollowsTheAgentThatRunsAfterAFailedSwitch(t *testing.T) {
	for name, c := range map[string]struct {
		login string
		want  []string
	}{
		"o, the old account again":     {"alice@home.example", []string{"user hello 0", "user hello 1", "user hello 2"}},
		"n, the new account after all": {"alice@work.example", []string{"user hello 0", "user hello 1", "divider Claude · alice@home.example → alice@work.example", "user hello 2"}},
	} {
		s, _, home, _ := moveTest(t)
		path := moveSeat(t, s, home, chatLines(0, 2))
		paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
		if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "did not start on work") {
			t.Fatalf("%s: %+v", name, res)
		}
		appendChat(t, path, chatLine(2)+"\n")
		snap := moveSnap()
		snap.Sessions[0].PID, snap.Sessions[0].Account, snap.Sessions[0].Transcript = 301, c.login, path
		s.publish(snap, func(state.Doc) {})
		seat, ok := s.Segments.Seat("%1", 301)
		if !ok {
			t.Fatalf("%s: no seat", name)
		}
		if last := seat.Segments[len(seat.Segments)-1]; last.Login != c.login || last.PID != 301 || last.SessionID != moveID {
			t.Errorf("%s: the seat's agent = %+v, want %s", name, last, c.login)
		}
		h := &chat.History{Segments: seat.Segments}
		if got := rowsOf(chat.Wire(h.Tail(40).Entries)); !slices.Equal(got, c.want) {
			t.Errorf("%s: the chat reads %q, want %q", name, got, c.want)
		}
	}
}

func TestASwitchAtRestSendsNothing(t *testing.T) {
	for name, n := range map[string]proto.SwitchAgent{
		"one y":           {Agent: "claude", On: "work"},
		"y again at rest": {Agent: "claude", On: "work", Anyway: true},
	} {
		s, ran, _, _ := moveTest(t)
		if res := s.act(t.Context(), switchAct(t, "%1", n)); res.Err != "" {
			t.Fatalf("%s: %+v", name, res)
		}
		if m := movedOnce(t, *ran); m.New[len(m.New)-1] != moveID {
			t.Errorf("%s: the new agent runs %q, want nothing after the conversation", name, m.New)
		}
	}
}

// A switch from the console that fails after the stop says so. No record
// keeps its pane, so the move waits there for a key.
func TestAFailedStartFromTheConsoleSaysWhy(t *testing.T) {
	s, ran, _, _ := moveTest(t)
	snap := moveSnap()
	snap.Sessions[0].Name = "hearth-api"
	s.publish(snap, func(state.Doc) {})
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
	res := s.act(t.Context(), moveTo(t, "%1", "work"))
	if res.Err != "hearth-api did not start on work: claude ended at once (exit 1)." || res.Refused {
		t.Fatalf("%+v", res)
	}
	if m := movedOnce(t, *ran); m.Stays {
		t.Error("the pane of a console's switch closes with its command, and the move waits for no key")
	}
}

// From the respawn until the move has said what came of it, both of its
// accounts are held from the join.
func TestASwitchHoldsItsAccountsFromTheJoin(t *testing.T) {
	s, _, home, work := moveTest(t)
	def := filepath.Join(home, ".claude")
	var during []bool
	paneWord = func(m accounts.Move) (string, string) {
		during = []bool{moveHeld(s, def), moveHeld(s, work)}
		return m.Up, ""
	}
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" {
		t.Fatalf("the switch: %+v", res)
	}
	if !slices.Equal(during, []bool{true, true}) {
		t.Errorf("while the pane runs the move, held = %v", during)
	}
	if moveHeld(s, def) || moveHeld(s, work) {
		t.Error("the move said that it is up, and still holds its accounts")
	}
}

// The pane of a console's switch said that the old agent has not ended,
// and waits for it to share the conversation: both accounts stay held from
// the join while that agent runs, and for moveHolds after it.
func TestAConsoleMoveThatWaitsKeepsItsAccountsHeld(t *testing.T) {
	s, _, home, work := moveTest(t)
	def := filepath.Join(home, ".claude")
	now := time.Now()
	s.Now = func() time.Time { return now }
	gone := s.procs
	s.procs = runningProc(t, 101, 7)
	paneWord = func(m accounts.Move) (string, string) {
		return m.Report, "the agent on default has not ended (pid 101): end it first"
	}
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "has not ended") {
		t.Fatalf("the switch: %+v", res)
	}
	now = now.Add(time.Hour)
	if !moveHeld(s, def) || !moveHeld(s, work) {
		t.Fatalf("the old agent runs and the pane waits for it: held = %v, %v", moveHeld(s, def), moveHeld(s, work))
	}
	s.procs = gone
	if !moveHeld(s, def) || !moveHeld(s, work) {
		t.Error("the old agent has just ended, and the pane shares now: nothing holds the accounts")
	}
	now = now.Add(moveHolds)
	if moveHeld(s, def) || moveHeld(s, work) {
		t.Error("the old agent ended long ago, and the accounts are still held")
	}
}

// Of two files of the conversation that differ one gave way: the switch
// went through, and its answer says so, not only its pane.
func TestAMoveSaysWhenBothAreKept(t *testing.T) {
	s, _, _, _ := moveTest(t)
	note := "/h/a.jsonl and /w/replaced-20261231-101500/differs/projects/p/a.jsonl differ: " + accounts.ErrBothKept.Error()
	paneWord = func(m accounts.Move) (string, string) { return m.Up, note }
	var res proto.Result
	said := stderrOf(t, func() { res = s.act(t.Context(), moveTo(t, "%1", "work")) })
	if notes, ran := proto.StartNotes(res); !ran || !slices.Contains(notes, note) {
		t.Errorf("%+v reads as %q, ran %v: want the note %q", res, notes, ran, note)
	}
	if !strings.Contains(said, ": "+note+"\n") {
		t.Errorf("the standard error lacks %q:\n%s", note, said)
	}
}

// No word from the pane is no success.
func TestMoveWithNoWordIsNoSuccess(t *testing.T) {
	s, _, _, _ := moveTest(t)
	s.settle = 50 * time.Millisecond
	paneWord = func(accounts.Move) (string, string) { return "", "" }
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "has not said") {
		t.Fatalf("%+v", res)
	}
}

func TestSwitchToAnotherAgentOnAPickedAccount(t *testing.T) {
	s, ran, home, _ := moveTest(t)
	folder := prepared(t, home, "codex", "side")
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", On: "side", Account: "side"}))
	if res.Err != "" || len(*ran) != 1 || !slices.Contains((*ran)[0], "CODEX_HOME="+folder) {
		t.Fatalf("%+v ran %q", res, *ran)
	}
	if last := s.lastListed(map[string][]string{"codex": {"default", "side"}})["codex"]; last == "side" {
		t.Error("the pick changed the account N opens on")
	}
}

func TestAStartOnAnAccountSharesTrust(t *testing.T) {
	s, _, home, work := moveTest(t)
	writeTest(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"alice@home.example","accountUuid":"a1","organizationUuid":"o"},"projects":{"/work/app":{"hasTrustDialogAccepted":true}}}`)
	trusts := func() bool {
		b, err := os.ReadFile(filepath.Join(work, ".claude.json"))
		return err == nil && strings.Contains(string(b), "hasTrustDialogAccepted")
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: "/work/app", Agent: "claude", Name: "fresh", Account: "work"})); res.Err != "" || !trusts() {
		t.Errorf("a new session: %+v, trusts %v", res, trusts())
	}
	signedIn(t, filepath.Join(work, ".claude.json"), "alice@work.example", "a2")
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" || !trusts() {
		t.Errorf("a move: %+v, trusts %v", res, trusts())
	}
}

func TestAnAgentMovesNoSession(t *testing.T) {
	s, ran, _, _ := moveTest(t)
	for _, console := range []bool{false, true} {
		a := moveTo(t, "%1", "work")
		a.From, a.FromPlaced, a.Console = "%2", true, console
		if res := s.act(t.Context(), a); res.Err == "" || len(*ran) != 0 {
			t.Errorf("console %v: %+v ran %q", console, res, *ran)
		}
	}
}

// A note on what did not come along is no failure: the start ran.
func TestAStartWithNoTrustToShareRanAllTheSame(t *testing.T) {
	s, _, _, work := moveTest(t)
	writeTest(t, filepath.Join(work, ".claude.json"), "{")
	res := s.act(t.Context(), newAct(t, proto.NewSession{Where: "/work/app", Agent: "claude", Name: "fresh", Account: "work"}))
	if notes, ran := proto.StartNotes(res); !ran || len(notes) != 1 || !strings.Contains(notes[0], "folder trust") {
		t.Errorf("%+v reads as %q, ran %v", res, notes, ran)
	}
}

// moveSeat gives the moveTest session %1 a seat whose transcript holds
// rows, and gives the transcript's path.
func moveSeat(t *testing.T, s *Service, home, rows string) string {
	t.Helper()
	path := filepath.Join(home, ".claude", "projects", "-work-app", moveID+".jsonl")
	writeTest(t, path, rows)
	s.Segments, _ = segments.Open("")
	s.Segments.Observe(segments.Obs{Pane: "%1", Agent: "claude", Login: "alice@home.example", SessionID: moveID, PID: 101, Transcript: path}, time.Now())
	return path
}

func TestAMovedChatShowsTheConversationOnce(t *testing.T) {
	s, _, home, work := moveTest(t)
	moveSeat(t, s, home, chatLines(0, 2))
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	// The new agent writes on in the same file, by its account's link.
	linked := filepath.Join(work, "projects", "-work-app", moveID+".jsonl")
	if fi, err := os.Lstat(filepath.Join(work, "projects")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the account's projects is no link: %v, %v", fi, err)
	}
	appendChat(t, linked, chatLine(2)+"\n")
	s.Segments.Observe(segments.Obs{Pane: "%1", Agent: "claude", Login: "alice@work.example", SessionID: moveID, PID: 201, Transcript: linked}, time.Now())

	seat, _ := s.Segments.Seat("%1", 201)
	h := &chat.History{Segments: seat.Segments}
	want := []string{"user hello 0", "user hello 1", "divider Claude · alice@home.example → alice@work.example", "user hello 2"}
	if got := rowsOf(chat.Wire(h.Tail(40).Entries)); !slices.Equal(got, want) {
		t.Fatalf("the moved chat reads %q, want %q", got, want)
	}
}

func moveHeld(s *Service, folder string) bool {
	_, held := s.moveUnderWay(folder)
	return held
}
