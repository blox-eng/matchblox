package service

import (
	"errors"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux/muxtest"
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

func TestTheAgentsLaterNameDoesNotReplaceTheSeatName(t *testing.T) {
	s := seatsTest(t, "")
	publishSessions(s, nil, claudeIn("%1", "a", "fix-login", 11))
	publishSessions(s, nil, claudeIn("%1", "a", "claude-generated-title", 11))
	if got := nameAt(s, "%1"); got != "fix-login" {
		t.Fatalf("name = %q, want fix-login", got)
	}
}

func TestTheNameSurvivesAServiceRestart(t *testing.T) {
	dir := t.TempDir()
	publishSessions(seatsTest(t, dir), nil, claudeIn("%1", "a", "fix-login", 11))
	s := seatsTest(t, dir)
	publishSessions(s, nil, claudeIn("%1", "a", "other", 11))
	if got := nameAt(s, "%1"); got != "fix-login" {
		t.Fatalf("name after restart = %q, want fix-login", got)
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
