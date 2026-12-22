package segments

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/testhome"
)

func TestMain(m *testing.M) {
	os.Exit(testhome.Run(m))
}

var t0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func first() Obs {
	return Obs{Pane: "%1", Agent: "claude", Login: "default", SessionID: "a", Name: "fix-login", PID: 10}
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func agents(st Seat) []string {
	var out []string
	for _, g := range st.Segments {
		out = append(out, g.Agent)
	}
	return out
}

func ids(st Seat) []string {
	var out []string
	for _, g := range st.Segments {
		out = append(out, g.SessionID)
	}
	return out
}

func TestAFirstSightSeedsTheNameFromTheAgent(t *testing.T) {
	st := open(t, "").Observe(first(), t0)
	if st.Name != "fix-login" || st.NamedBy != ByAgent || len(st.Segments) != 1 {
		t.Fatalf("seat = %+v", st)
	}
}

func TestASwitchAddsAPendingSegmentTheNextSightFills(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	if !s.Switch("%1", 10, Segment{Agent: "codex", Login: "default"}, t0) {
		t.Fatal("Switch found no seat on %1")
	}
	st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "b", Name: "codex", PID: 11}, t0.Add(time.Second))
	if st.Name != "fix-login" {
		t.Fatalf("name = %q, want fix-login", st.Name)
	}
	if got := agents(st); !reflect.DeepEqual(got, []string{"claude", "codex"}) {
		t.Fatalf("agents = %v", got)
	}
	if got := ids(st); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("ids = %v", got)
	}
	if st.Segments[1].PID != 11 {
		t.Fatalf("pid = %d, want 11", st.Segments[1].PID)
	}
}

func TestBackToAnOldConversationAppendsASegment(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "b", PID: 11}, t0)
	s.Switch("%1", 11, Segment{Agent: "claude"}, t0)
	st := s.Observe(Obs{Pane: "%1", Agent: "claude", SessionID: "a", PID: 12}, t0)
	if got := agents(st); !reflect.DeepEqual(got, []string{"claude", "codex", "claude"}) {
		t.Fatalf("agents = %v", got)
	}
	if st.Name != "fix-login" {
		t.Fatalf("name = %q", st.Name)
	}
}

func TestANewAgentInAnOldPaneGetsItsOwnSeat(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "z", PID: 99, Name: "other"}, t0)
	if st.Name != "other" || len(st.Segments) != 1 {
		t.Fatalf("new seat = %+v", st)
	}
	old := s.Observe(first(), t0)
	if old.Name != "fix-login" || len(old.Segments) != 1 {
		t.Fatalf("old seat changed: %+v", old)
	}
}

func TestANewConversationInTheSameProcessKeepsTheSeat(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	st := s.Observe(Obs{Pane: "%1", Agent: "claude", SessionID: "c", PID: 10, Name: "cleared"}, t0)
	if st.Name != "cleared" {
		t.Fatalf("name = %q, want the same process's cleared", st.Name)
	}
	if got := ids(st); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("ids = %v", got)
	}
}

func TestAnAgentWithNoIDKeepsItsSeatByProcess(t *testing.T) {
	s := open(t, "")
	o := Obs{Pane: "%2", Agent: "grok", Name: "grok", PID: 20}
	s.Observe(o, t0)
	s.Rename("%2", 0, "search")
	if st := s.Observe(o, t0); st.Name != "search" || len(st.Segments) != 1 {
		t.Fatalf("seat = %+v", st)
	}
}

func TestABuilderRenameWinsAndTheAgentNameDoesNot(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	if !s.Rename("%1", 0, "auth") {
		t.Fatal("Rename found no seat on %1")
	}
	o := first()
	o.Name = "something-else"
	st := s.Observe(o, t0)
	if st.Name != "auth" || st.NamedBy != ByBuilder {
		t.Fatalf("seat = %+v", st)
	}
}

func TestSegmentsCapAt256(t *testing.T) {
	s := open(t, "")
	s.Observe(Obs{Pane: "%1", Agent: "claude", SessionID: "s0", PID: 1}, t0)
	var st Seat
	for i := 1; i <= 300; i++ {
		s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
		st = s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "s" + strconv.Itoa(i), PID: 1 + i}, t0)
	}
	if len(st.Segments) != MaxSegments {
		t.Fatalf("len = %d, want %d", len(st.Segments), MaxSegments)
	}
	if st.Segments[0].SessionID != "s45" {
		t.Fatalf("first kept = %q, want s45 (the 46th made)", st.Segments[0].SessionID)
	}
}

func TestTheRecordSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "b", PID: 11}, t0)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	st := open(t, dir).Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "b", PID: 11, Name: "codex"}, t0)
	if st.Name != "fix-login" || len(st.Segments) != 2 {
		t.Fatalf("reopened seat = %+v", st)
	}
}

func TestPruneDropsSeatsUnseenFor30Days(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Rename("%1", 0, "auth")
	s.Prune(t0.Add(31 * 24 * time.Hour))
	st := s.Observe(first(), t0.Add(31*24*time.Hour))
	if st.Name != "fix-login" || st.NamedBy != ByAgent {
		t.Fatalf("seat = %+v, want a new one", st)
	}
}

func TestUnswitchDropsOnlyAPendingSegment(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	s.Unswitch("%1", 0)
	s.Unswitch("%1", 0)
	if st := s.Observe(first(), t0); len(st.Segments) != 1 || st.Segments[0].SessionID != "a" {
		t.Fatalf("seat = %+v", st)
	}
}

func TestTheSampledLoginReplacesTheSwitchLabel(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex", Login: "default"}, t0)
	st := s.Observe(Obs{Pane: "%1", Agent: "codex", Login: "work · Pro", SessionID: "b", PID: 11}, t0)
	if got := st.Segments[1].Login; got != "work · Pro" {
		t.Fatalf("login = %q, want the sampled label", got)
	}
}

func TestTheOldAgentSeenMidSwitchLeavesThePendingSegment(t *testing.T) {
	for name, old := range map[string]Obs{
		"with an id": first(),
		"with no id": {Pane: "%1", Agent: "claude", PID: 10},
	} {
		s := open(t, "")
		s.Observe(old, t0)
		s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
		s.Observe(old, t0)
		st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "b", PID: 11}, t0)
		if got := agents(st); !reflect.DeepEqual(got, []string{"claude", "codex"}) || st.Segments[1].PID != 11 {
			t.Fatalf("%s: segments = %+v", name, st.Segments)
		}
	}
}

func TestAStalePendingSegmentIsNotInherited(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	later := t0.Add(48 * time.Hour)
	st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "zzz", PID: 5, Name: "unrelated"}, later)
	if st.Name != "unrelated" || len(st.Segments) != 1 {
		t.Fatalf("new agent's seat = %+v", st)
	}
	if old := s.Observe(first(), later); len(old.Segments) != 1 {
		t.Fatalf("old seat kept its stale pending segment: %+v", old.Segments)
	}
}

func TestAPendingSegmentTakesOnlyItsAgent(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	st := s.Observe(Obs{Pane: "%1", Agent: "claude", SessionID: "zzz", PID: 5, Name: "unrelated"}, t0.Add(time.Second))
	if st.Name != "unrelated" || len(st.Segments) != 1 {
		t.Fatalf("seat = %+v", st)
	}
}

func TestASampleWithoutTheIDAddsNoSegment(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Observe(Obs{Pane: "%1", Agent: "claude", PID: 10}, t0)
	st := s.Observe(first(), t0)
	if got := ids(st); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("ids = %v", got)
	}
}

// TestAResumedOlderChatAddsOneSegment: /resume of a chat from before a
// /clear, sampled again and again, adds one segment, not one per sample.
func TestAResumedOlderChatAddsOneSegment(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	b := first()
	b.SessionID = "b"
	s.Observe(b, t0.Add(time.Minute))
	var st Seat
	for i := range 3 {
		st = s.Observe(first(), t0.Add(time.Duration(2+i)*time.Minute))
	}
	if got := ids(st); !reflect.DeepEqual(got, []string{"a", "b", "a"}) {
		t.Fatalf("ids = %v, want [a b a]", got)
	}
	s.dirty = false
	s.Observe(first(), t0.Add(10*time.Minute))
	if s.dirty {
		t.Fatal("a sample of the current chat writes the file")
	}
}

// TestARenameAndASwitchTakeTheSeatOfTheirProcess: a pane can hold two
// agents (a Claude Code stopped with Ctrl-Z, a Cursor in its shell). A
// rename or a switch goes to the seat of the session acted on, also after
// a restart, when both seats were seen in the same sample.
func TestARenameAndASwitchTakeTheSeatOfTheirProcess(t *testing.T) {
	for range 20 {
		dir := t.TempDir()
		s := open(t, dir)
		cur := Obs{Pane: "%1", Agent: "cursor-agent", Name: "cur", PID: 30}
		s.Observe(first(), t0)
		s.Observe(cur, t0)
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
		r := open(t, dir)
		r.Rename("%1", 10, "auth")
		r.Switch("%1", 10, Segment{Agent: "codex"}, t0)
		if st := r.Observe(cur, t0); st.Name != "cur" || len(st.Segments) != 1 {
			t.Fatalf("cursor seat = %q %v, want cur untouched", st.Name, agents(st))
		}
		if st := r.Observe(Obs{Pane: "%1", Agent: "codex", PID: 40}, t0); st.Name != "auth" || !reflect.DeepEqual(agents(st), []string{"claude", "codex"}) {
			t.Fatalf("claude seat = %q %v, want auth [claude codex]", st.Name, agents(st))
		}
	}
}

// TestARestartKeepsASeatSeenLately: a seat unchanged for 40 days but seen
// every day outlives a restart. Its last sighting reaches the file.
func TestARestartKeepsASeatSeenLately(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Observe(first(), t0)
	s.Rename("%1", 10, "auth")
	for day := range 41 {
		s.Observe(first(), t0.Add(time.Duration(day)*24*time.Hour))
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
	}
	r := open(t, dir)
	r.Prune(t0.Add(41 * 24 * time.Hour))
	if st := r.Observe(first(), t0.Add(41*24*time.Hour)); st.Name != "auth" {
		t.Fatalf("name after restart = %q, want auth", st.Name)
	}
}

// TestAnAgentNamedSeatFollowsItsAgentUntilRenamed: a fresh agent is first
// seen under a stand-in (its tmux window or session). Its own later name,
// a /rename typed in it, names the seat until the builder renames it in
// matchblox. A switched-in agent never renames the seat.
func TestAnAgentNamedSeatFollowsItsAgentUntilRenamed(t *testing.T) {
	s := open(t, "")
	o := first()
	o.Name = "claude"
	s.Observe(o, t0)
	if st := s.Observe(first(), t0); st.Name != "fix-login" {
		t.Fatalf("name = %q, want the agent's own fix-login", st.Name)
	}
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	if st := s.Observe(Obs{Pane: "%1", Agent: "codex", Name: "codex", PID: 11}, t0); st.Name != "fix-login" {
		t.Fatalf("name after a switch = %q, want fix-login", st.Name)
	}
	r := open(t, "")
	r.Observe(first(), t0)
	r.Rename("%1", 10, "auth")
	o.Name = "later"
	if st := r.Observe(o, t0); st.Name != "auth" {
		t.Fatalf("name after a rename = %q, want auth", st.Name)
	}
}

// TestAStandInNameNeverRenamesTheSeat: a Claude Code that exits during a
// switch can lose its session file before its process. That one sample
// names it by its tmux window and has no chat id. Found by review: the
// seat then kept "api" for good, as the switched-in agent never renames it.
func TestAStandInNameNeverRenamesTheSeat(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	if st := s.Observe(Obs{Pane: "%1", Agent: "claude", Name: "api", PID: 10}, t0); st.Name != "fix-login" {
		t.Fatalf("name after a stand-in = %q, want fix-login", st.Name)
	}
	if st := s.Observe(Obs{Pane: "%1", Agent: "codex", Name: "codex", PID: 11}, t0); st.Name != "fix-login" {
		t.Fatalf("name after the switch = %q, want fix-login", st.Name)
	}
}

// TestTheFirstAgentStillNamesTheSeatAfterOldSegmentsGo: a seat drops its
// oldest segments past MaxSegments. Found by review: the switched-in agent
// then counted as the seat's first and renamed it.
func TestTheFirstAgentStillNamesTheSeatAfterOldSegmentsGo(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	for i := range MaxSegments {
		s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "x" + strconv.Itoa(i), Name: "codex", PID: 11}, t0)
	}
	if st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "y", Name: "codex-title", PID: 11}, t0); st.Name != "fix-login" {
		t.Fatalf("name = %q, want fix-login", st.Name)
	}
}

// TestAnEmptySeatInTheFileIsSkipped: a hand-edited or cut file with a
// null seat or one with no segments opens, and a sample in its pane works.
func TestAnEmptySeatInTheFileIsSkipped(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Observe(first(), t0)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "segments.v1.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	seats := f["seats"].(map[string]any)
	seats["x"] = nil
	seats["y"] = map[string]any{"pane": "%1", "segments": []any{}}
	if b, err = json.Marshal(f); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r := open(t, dir)
	if st := r.Observe(Obs{Pane: "%1", Agent: "codex", PID: 50}, t0); len(st.Segments) != 1 {
		t.Fatalf("seat = %+v", st)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestASegmentKeepsItsTranscriptPath(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	o := first()
	s.Observe(o, t0)
	o.Transcript = "/work/a.jsonl"
	s.Observe(o, t0)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	st, ok := open(t, dir).Seat("%1", 10)
	if !ok || st.Segments[0].Transcript != "/work/a.jsonl" {
		t.Fatalf("after a reload: seat %+v, found %v", st, ok)
	}
}

func TestANewConversationGetsItsOwnTranscript(t *testing.T) {
	s := open(t, "")
	o := first()
	o.Transcript = "/work/a.jsonl"
	s.Observe(o, t0)
	o.SessionID, o.Transcript = "b", "/work/b.jsonl"
	st := s.Observe(o, t0.Add(time.Second))
	if len(st.Segments) != 2 || st.Segments[0].Transcript != "/work/a.jsonl" || st.Segments[1].Transcript != "/work/b.jsonl" {
		t.Fatalf("segments = %+v", st.Segments)
	}
}

func TestTheOldAgentMidSwitchGivesThePendingSegmentNoTranscript(t *testing.T) {
	s := open(t, "")
	old := first()
	old.Transcript = "/work/a.jsonl"
	s.Observe(old, t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	st := s.Observe(old, t0)
	if got := st.Segments[1].Transcript; got != "" {
		t.Fatalf("the pending segment's transcript = %q, want none", got)
	}
}

func TestSeatAndNamedFindASeat(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "z", Name: "other", PID: 20}, t0)
	if st, ok := s.Seat("%1", 10); !ok || st.Name != "fix-login" {
		t.Fatalf("Seat(%%1, 10) = %+v, %v", st, ok)
	}
	if st, ok := s.Named("other"); !ok || st.Segments[0].PID != 20 {
		t.Fatalf("Named(other) = %+v, %v", st, ok)
	}
	if _, ok := s.Seat("%1", 99); ok {
		t.Fatal("Seat(%1, 99) found a seat")
	}
	if _, ok := s.Named("nobody"); ok {
		t.Fatal("Named(nobody) found a seat")
	}
}

// TestTheOldAgentSeenAfterTheSwitchFilledAddsNoSegment: one sample can see
// the new agent and then the old one on its way out. Found by review: the
// old chat came back as a third segment, so the chat showed it twice.
func TestTheOldAgentSeenAfterTheSwitchFilledAddsNoSegment(t *testing.T) {
	s := open(t, "")
	old := first()
	old.Transcript = "/work/a.jsonl"
	s.Observe(old, t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "x", PID: 30}, t0.Add(time.Second))
	st := s.Observe(old, t0.Add(time.Second))
	if got := ids(st); !reflect.DeepEqual(got, []string{"a", "x"}) {
		t.Fatalf("ids = %v, want [a x]", got)
	}
	if got := st.Segments[1].Transcript; got != "" {
		t.Fatalf("codex segment's transcript = %q, want none", got)
	}
}

// TestAClearedChatResumedInTheOldProcessAfterASwitchAddsNoSegment: the old
// process's older chat, seen after a switch filled, is not a return either.
func TestAClearedChatResumedInTheOldProcessAfterASwitchAddsNoSegment(t *testing.T) {
	s := open(t, "")
	s.Observe(first(), t0)
	b := first()
	b.SessionID = "b"
	s.Observe(b, t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "x", PID: 30}, t0)
	st := s.Observe(first(), t0)
	if got := ids(st); !reflect.DeepEqual(got, []string{"a", "b", "x"}) {
		t.Fatalf("ids = %v, want [a b x]", got)
	}
}

// TestTheOldAgentGivesThePendingSegmentNoLogin: the pending segment takes
// its login from its own agent, not from the one it replaces.
func TestTheOldAgentGivesThePendingSegmentNoLogin(t *testing.T) {
	s := open(t, "")
	old := first()
	old.Login = "work · Max"
	s.Observe(old, t0)
	s.Switch("%1", 10, Segment{Agent: "codex"}, t0)
	if st := s.Observe(old, t0); st.Segments[1].Login != "" {
		t.Fatalf("pending segment's login = %q, want none", st.Segments[1].Login)
	}
	st := s.Observe(Obs{Pane: "%1", Agent: "codex", SessionID: "x", PID: 30}, t0)
	if got := st.Segments[1].Login; got != "" {
		t.Fatalf("codex segment's login = %q, want none", got)
	}
}
