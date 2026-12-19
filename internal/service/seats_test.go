package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/state"
)

// seatsTest is a service that keeps seats in dir ("" keeps them in memory).
func seatsTest(t *testing.T, dir string) *Service {
	t.Helper()
	s := newTest(t, time.Hour)
	st, err := segments.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Segments = st
	s.Mux = &muxtest.Fake{}
	return s
}

func claudeIn(pane, id, name string, pid int) sample.Session {
	return sample.Session{PID: pid, Start: 3, Pane: pane, Name: name, Agent: "claude", SessionID: id, Status: "idle"}
}

func nameAt(s *Service, pane string) string {
	x, _ := s.sessionAt(pane)
	return x.Name
}

func TestTheAgentsLaterNameFollowsUntilRenamed(t *testing.T) {
	s := seatsTest(t, "")
	publishSessions(s, nil, claudeIn("%1", "a", "main", 11))
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	if got := nameAt(s, "%1"); got != "fix-login" {
		t.Fatalf("name = %q, want the agent's own fix-login", got)
	}
	s.nameSeat("%1", 11, "auth")
	publishSessions(s, nil, claudeIn("%1", "a", "claude-generated-title", 11))
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name after a rename = %q, want auth", got)
	}
}

func TestTheNameSurvivesAServiceRestart(t *testing.T) {
	dir := t.TempDir()
	s := seatsTest(t, dir)
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	s.nameSeat("%1", 11, "auth")
	s = seatsTest(t, dir)
	publishSessions(s, nil, claudeIn("%1", "a", "other", 11))
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name after restart = %q, want auth", got)
	}
}

func TestTheSeatRecordsTheTranscript(t *testing.T) {
	s := seatsTest(t, "")
	x := claudeIn("%1", "a", "fix-login", 11)
	x.Transcript = "/work/a.jsonl"
	publishSessions(s, nil, x)
	st, ok := s.Segments.Seat("%1", 11)
	if !ok || st.Segments[len(st.Segments)-1].Transcript != "/work/a.jsonl" {
		t.Fatalf("seat = %+v, found %v; want the last segment to hold /work/a.jsonl", st, ok)
	}
}

func TestWithNoSeatsTheNamesAreTheAgents(t *testing.T) {
	s := newTest(t, time.Hour)
	s.Mux = &muxtest.Fake{}
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	publishSessions(s, nil, claudeIn("%1", "a", "later", 11))
	if got := nameAt(s, "%1"); got != "later" {
		t.Fatalf("name = %q, want the agent's own", got)
	}
}

// seatLife is lifeTest with seats kept in memory.
func seatLife(t *testing.T) (*Service, *[][]string) {
	t.Helper()
	s, ran := lifeTest(t)
	st, err := segments.Open("")
	if err != nil {
		t.Fatal(err)
	}
	s.Segments = st
	s.publish(lifeSnap(false), func(state.Doc) {})
	return s, ran
}

func TestARenameNamesTheSeat(t *testing.T) {
	s, _ := seatLife(t)
	if res := s.act(t.Context(), consoleAct("rename:%1", "auth")); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name at once = %q, want auth", got)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name after the agent's next sample = %q, want auth", got)
	}
}

func TestADeferredRenameNamesTheSeatWhenItRuns(t *testing.T) {
	s, _ := seatLife(t)
	s.publish(lifeSnap(true), func(state.Doc) {})
	if res := s.act(t.Context(), consoleAct("rename:%1", "auth")); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.publish(lifeSnap(true), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "work" {
		t.Fatalf("name while it works = %q, want work", got)
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	s.renameAtRest(t.Context())
	s.publish(lifeSnap(false), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name after the rename ran = %q, want auth", got)
	}
}

func TestARefusedRenameLeavesTheSeat(t *testing.T) {
	s, _ := seatLife(t)
	s.Actions.Run = func([]string) error { return errors.New("tmux: no such pane") }
	if res := s.act(t.Context(), consoleAct("rename:%1", "auth")); res.Err == "" {
		t.Fatal("the rename ran with a failing tmux")
	}
	s.publish(lifeSnap(false), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "work" {
		t.Fatalf("name = %q, want work", got)
	}
}

// seatSwitch is switchTest with seats kept in dir ("" keeps them in memory).
func seatSwitch(t *testing.T, dir string) (*Service, *[][]string) {
	t.Helper()
	s, ran := switchTest(t)
	st, err := segments.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Segments = st
	s.publish(lifeSnap(false), func(state.Doc) {})
	return s, ran
}

// withIn is lifeSnap with agent x in %1.
func withIn(x sample.Session) sample.Snapshot {
	snap := lifeSnap(false)
	snap.Sessions[0] = x
	snap.Panes[0].Command = x.Agent
	return snap
}

var codexIn1 = sample.Session{Agent: "codex", PID: 201, Start: 9, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", SessionID: "c1", Name: "codex", Status: "idle"}

func seatOf(s *Service, x sample.Session) segments.Seat {
	return s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: x.Agent, SessionID: x.SessionID, PID: x.PID}, s.now())
}

func segAgents(st segments.Seat) []string {
	var out []string
	for _, g := range st.Segments {
		out = append(out, g.Agent)
	}
	return out
}

func TestASwitchKeepsTheNameAndAddsASegment(t *testing.T) {
	s, _ := seatSwitch(t, "")
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.publish(withIn(codexIn1), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "work" {
		t.Fatalf("name = %q, want work", got)
	}
	st := seatOf(s, codexIn1)
	if got := segAgents(st); !slices.Equal(got, []string{"claude", "codex"}) {
		t.Fatalf("agents = %v", got)
	}
	if got := st.Segments[1].Login; got != "default" {
		t.Fatalf("codex login = %q, want default", got)
	}
}

func TestASwitchAndBackKeepsOrder(t *testing.T) {
	s, _ := seatSwitch(t, "")
	s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	s.publish(withIn(codexIn1), func(state.Doc) {})
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	back := sample.Session{Agent: "claude", PID: 301, Start: 11, Pane: "%1", Target: "app:1.1", Cwd: "/work/app", SessionID: "s9", Name: "claude-title", Status: "idle"}
	s.publish(withIn(back), func(state.Doc) {})
	if got := nameAt(s, "%1"); got != "work" {
		t.Fatalf("name = %q, want work", got)
	}
	if got := segAgents(seatOf(s, back)); !slices.Equal(got, []string{"claude", "codex", "claude"}) {
		t.Fatalf("agents = %v", got)
	}
}

func TestAFailedSwitchAddsNoSegment(t *testing.T) {
	for name, fail := range map[string]func(*Service){
		"the respawn fails": func(s *Service) { s.Actions.Run = func([]string) error { return errors.New("tmux: no such pane") } },
		"a guard stops it": func(s *Service) {
			s.Actions.Check = func(advice.Guard) error { return errors.New("another process has pid 101 now") }
		},
	} {
		s, _ := seatSwitch(t, "")
		fail(s)
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err == "" {
			t.Fatalf("%s: the switch ran", name)
		}
		x, _ := s.sessionAt("%1")
		if st := seatOf(s, x); len(st.Segments) != 1 {
			t.Fatalf("%s: segments = %+v, want 1", name, st.Segments)
		}
	}
}

func TestASwitchSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	s, _ := seatSwitch(t, dir)
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	again := seatsTest(t, dir)
	publishSessions(again, nil, codexIn1)
	if got := nameAt(again, "%1"); got != "work" {
		t.Fatalf("name after restart = %q, want work", got)
	}
	if st := seatOf(again, codexIn1); len(st.Segments) != 2 {
		t.Fatalf("segments after restart = %+v, want 2", st.Segments)
	}
}

// rejoin runs what a hook event runs between samples: the sessions joined
// again from the sampler's own copy, which holds the agents' names.
func rejoin(s *Service) {
	s.mu.Lock()
	s.sampled = slices.Clone(s.sampled)
	for i := range s.sampled {
		if s.sampled[i].Pane == "%1" {
			s.sampled[i].Name = "agent-name"
		}
	}
	s.mergeQueue()
	s.mu.Unlock()
}

func TestAHookKeepsTheSeatName(t *testing.T) {
	s := seatsTest(t, "")
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	rejoin(s)
	if got := nameAt(s, "%1"); got != "fix-login" {
		t.Fatalf("name after a hook = %q, want fix-login", got)
	}
}

func TestAHookAfterARenameKeepsIt(t *testing.T) {
	s, _ := seatLife(t)
	if res := s.act(t.Context(), consoleAct("rename:%1", "auth")); res.Err != "" {
		t.Fatal(res.Err)
	}
	rejoin(s)
	if got := nameAt(s, "%1"); got != "auth" {
		t.Fatalf("name after a hook = %q, want auth", got)
	}
}

func TestANewAgentInANamedPaneTakesItsOwnName(t *testing.T) {
	s := seatsTest(t, "")
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	publishSessions(s, nil, sample.Session{Agent: "codex", PID: 99, Start: 4, Pane: "%1", SessionID: "z", Name: "other", Status: "idle"})
	if got := nameAt(s, "%1"); got != "other" {
		t.Fatalf("name = %q, want other", got)
	}
}

// TestAJoinedChatIDIsRecorded: Cursor's sampler has no session file; its
// hook names the chat, and the seat records that chat's id.
func TestAJoinedChatIDIsRecorded(t *testing.T) {
	dir := t.TempDir()
	s := seatsTest(t, dir)
	cur := sample.Session{PID: 30, Start: 3, Pane: "%2", Name: "cur", Agent: sample.CursorAgent, Status: "idle"}
	publishSessions(s, nil, cur)
	s.Hook(hooks.Event{Name: "Stop", Agent: hooks.CursorAgent, SessionID: "c1", Pane: "%2", At: time.Now()})
	publishSessions(s, nil, cur)
	b, err := os.ReadFile(filepath.Join(dir, "segments.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"session_id":"c1"`) {
		t.Fatalf("segments.v1.json has no chat c1:\n%s", b)
	}
}

// TestTwoSessionsInOnePaneKeepTheirOwnIDs: a pane can hold two agents, as
// a Claude Code stopped with Ctrl-Z and a Cursor started in its shell. The
// Cursor has no id of its own, never takes the Claude Code's, and keeps
// one seat over many samples.
func TestTwoSessionsInOnePaneKeepTheirOwnIDs(t *testing.T) {
	dir := t.TempDir()
	s := seatsTest(t, dir)
	cur := sample.Session{PID: 30, Start: 3, Pane: "%2", Name: "cur", Agent: sample.CursorAgent, Status: "idle"}
	for range 3 {
		publishSessions(s, nil, claudeIn("%2", "a", "fix-login", 11), cur)
	}
	b, err := os.ReadFile(filepath.Join(dir, "segments.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct{ Seats map[string]segments.Seat }
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.Seats) != 2 {
		t.Fatalf("%d seats, want 2:\n%s", len(rec.Seats), b)
	}
	got := map[string]segments.Segment{}
	for _, st := range rec.Seats {
		for _, g := range st.Segments {
			got[g.Agent] = g
		}
	}
	if c, x := got["claude"], got[sample.CursorAgent]; c.SessionID != "a" || c.PID != 11 || x.PID != 30 || x.SessionID != "" {
		t.Fatalf("want claude a/11 and a Cursor 30 with no id:\n%s", b)
	}
}

// TestTwoSessionsInOnePaneKeepTheirOwnNames: each session in a shared
// pane shows its own seat's name, also after a hook re-joins them.
func TestTwoSessionsInOnePaneKeepTheirOwnNames(t *testing.T) {
	s := seatsTest(t, "")
	cur := sample.Session{PID: 30, Start: 3, Pane: "%2", Name: "cur", Agent: sample.CursorAgent, Status: "idle"}
	publishSessions(s, nil, claudeIn("%2", "a", "fix-login", 11), cur)
	check := func(when string) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, x := range s.cur.Sessions {
			if want := map[int]string{11: "fix-login", 30: "cur"}[x.PID]; x.Name != want {
				t.Fatalf("%s: pid %d shows %q, want %q", when, x.PID, x.Name, want)
			}
		}
	}
	check("after a sample")
	s.mu.Lock()
	s.mergeQueue()
	s.mu.Unlock()
	check("after a hook")
}

// TestARenameWithNoSeatShowsNoNameItCannotKeep: with no seat to keep it,
// the name is the agent's /rename alone, which the next sample shows; the
// service does not show one first that it never stored.
func TestARenameWithNoSeatShowsNoNameItCannotKeep(t *testing.T) {
	s, _ := seatLife(t)
	empty, err := segments.Open("")
	if err != nil {
		t.Fatal(err)
	}
	s.Segments = empty
	if res := s.act(t.Context(), consoleAct("rename:%1", "auth")); res.Err != "" {
		t.Fatal(res.Err)
	}
	s.mu.Lock()
	got := s.seatNames[seatKey{"%1", 101}]
	s.mu.Unlock()
	if got == "auth" {
		t.Fatal("a name with no seat is shown as kept")
	}
}

// TestASwitchWhoseSeatCannotBeSavedRunsAndSaysSo: a read-only state
// folder does not stop the switch, and the result names the failed write.
func TestASwitchWhoseSeatCannotBeSavedRunsAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	s, _ := seatSwitch(t, dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"}))
	if res.Err != "" {
		t.Fatalf("the switch stopped: %s", res.Err)
	}
	if !slices.ContainsFunc(res.Skipped, func(n string) bool { return strings.HasPrefix(n, "segments: ") }) {
		t.Fatalf("notes %q name no failed seat write", res.Skipped)
	}
}
