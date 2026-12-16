package service

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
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
