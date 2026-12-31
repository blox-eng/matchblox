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
	now, before := strings.Join(m.New, " "), strings.Join(m.Old, " ")
	for _, want := range []string{"CLAUDE_CONFIG_DIR=" + work, "-u ANTHROPIC_API_KEY", "claude --resume " + moveID, "MATCHBLOX_CONTEXT=" + snap.Sessions[0].MatchContext, "--add-dir " + bundle} {
		if !strings.Contains(now, want) {
			t.Errorf("the new agent's command lacks %q: %s", want, now)
		}
	}
	if !strings.Contains(before, "-u CLAUDE_CONFIG_DIR") || !strings.Contains(before, "claude --resume "+moveID) {
		t.Errorf("the way back = %s", before)
	}
	if m.From != filepath.Join(home, ".claude") || m.To != work || m.Conversation != moveID {
		t.Errorf("the copy = %+v", m)
	}
	if strings.Contains(now, proto.DefaultHandoff) || res.Preview != "" {
		t.Error("a move sends a prompt")
	}
	if _, err := os.Stat(filepath.Join(work, "projects", "-work-app", moveID+".jsonl")); err != nil {
		t.Errorf("not copied before the agent ended: %v", err)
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
		"same login":       {moveTo(t, "%1", "studio"), "studio holds the same login as default"},
		"not signed in":    {moveTo(t, "%1", "bare"), "bare is not signed in: sign in under Machine › accounts"},
		"no conversation":  {moveTo(t, "%2", "work"), "busy has no conversation to move"},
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

func TestMoveCopyFailureLeavesTheAgent(t *testing.T) {
	s, ran, _, work := moveTest(t)
	// The account's projects is a link into the home: a file takes its place.
	if err := os.Remove(filepath.Join(work, "projects")); err != nil {
		t.Fatal(err)
	}
	writeTest(t, filepath.Join(work, "projects"), "a file where the folder goes")
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "the conversation did not copy") || !strings.Contains(res.Err, "work stays on default") || len(*ran) != 0 {
		t.Fatalf("%+v ran %q", res, *ran)
	}
}

func TestMoveSaysWhenItFellBack(t *testing.T) {
	s, _, _, _ := moveTest(t)
	paneWord = func(m accounts.Move) (string, string) {
		return m.Report, "claude ended at once on work: it goes on on default"
	}
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); !strings.Contains(res.Err, "it goes on on default") || res.Refused {
		t.Fatalf("%+v", res)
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
	copied := filepath.Join(work, "projects", "-work-app", moveID+".jsonl")
	appendChat(t, copied, chatLine(2)+"\n")
	s.Segments.Observe(segments.Obs{Pane: "%1", Agent: "claude", Login: "alice@work.example", SessionID: moveID, PID: 201, Transcript: copied}, time.Now())

	seat, _ := s.Segments.Seat("%1", 201)
	h := &chat.History{Segments: seat.Segments}
	want := []string{"user hello 0", "user hello 1", "divider Claude · alice@home.example → alice@work.example", "user hello 2"}
	if got := rowsOf(chat.Wire(h.Tail(40).Entries)); !slices.Equal(got, want) {
		t.Fatalf("the moved chat reads %q, want %q", got, want)
	}
}
