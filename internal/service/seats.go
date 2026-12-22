package service

import (
	"slices"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/segments"
)

// seatsLocked shows each session under its seat's name and with its
// seat's view: the agent's own name only names a seat that has none. Names come from the sampler's
// copy, where they are still the agents' own; a Cursor's chat id comes
// from its hooks, as it has no session file. Hold s.mu.
func (s *Service) seatsLocked() {
	now := s.now()
	joined := s.queue.WithJoined(s.sampled)
	s.seatNames, s.seatViews = map[seatKey]string{}, map[seatKey]string{}
	for i, x := range s.sampled {
		if x.Pane == "" {
			continue
		}
		st := s.Segments.Observe(segments.Obs{
			Pane: x.Pane, Agent: x.Agent, Login: x.Account,
			SessionID: joined[i].SessionID, Name: x.Name, PID: x.PID,
			Transcript: x.Transcript,
		}, now)
		if st.Name != "" {
			s.seatNames[seatKey{x.Pane, x.PID}] = st.Name
		}
		if st.View != "" {
			s.seatViews[seatKey{x.Pane, x.PID}] = st.View
		}
	}
	s.applySeatsLocked()
	s.Segments.Prune(now)
	if err := s.Segments.Save(); err != nil {
		s.cur.Errors = append(s.cur.Errors, "segments: "+err.Error())
	}
}

// seatKey is one session: a pane can hold two agents.
type seatKey struct {
	pane string
	pid  int
}

// applySeatsLocked puts each seat's name and view on its session. A doc
// sent outside the lock may share the array: it writes a copy. Hold s.mu.
func (s *Service) applySeatsLocked() {
	cloned := false
	for i, x := range s.cur.Sessions {
		k := seatKey{x.Pane, x.PID}
		name, named := s.seatNames[k]
		if !named {
			name = x.Name
		}
		view := viewOf(x.Agent, s.seatViews[k])
		if x.Name == name && x.View == view {
			continue
		}
		if !cloned {
			s.cur.Sessions, cloned = slices.Clone(s.cur.Sessions), true
		}
		s.cur.Sessions[i].Name, s.cur.Sessions[i].View = name, view
	}
}

// viewOf is the view of an agent's session whose seat keeps choice: chat
// unless the builder chose the terminal, and none for an agent whose
// transcript matchblox does not read.
func viewOf(agent, choice string) string {
	if agent != "claude" && agent != "codex" {
		return ""
	}
	if choice == "" {
		return proto.ViewChat
	}
	return choice
}
