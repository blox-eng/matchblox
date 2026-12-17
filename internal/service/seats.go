package service

import (
	"slices"

	"github.com/blox-eng/matchblox/internal/segments"
)

// seatsLocked shows each session under its seat's name: the agent's own
// name only names a seat that has none. Names come from the sampler's
// copy, where they are still the agents' own; a Cursor's chat id comes
// from its hooks, as it has no session file. Hold s.mu.
func (s *Service) seatsLocked() {
	now := s.now()
	joined := s.queue.WithJoined(s.sampled)
	s.seatNames = map[string]string{}
	for i, x := range s.sampled {
		if x.Pane == "" {
			continue
		}
		st := s.Segments.Observe(segments.Obs{
			Pane: x.Pane, Agent: x.Agent, Login: x.Account,
			SessionID: joined[i].SessionID, Name: x.Name, PID: x.PID,
		}, now)
		if st.Name != "" {
			s.seatNames[x.Pane] = st.Name
		}
	}
	s.applySeatNamesLocked()
	s.Segments.Prune(now)
	if err := s.Segments.Save(); err != nil {
		s.cur.Errors = append(s.cur.Errors, "segments: "+err.Error())
	}
}

// applySeatNamesLocked puts each seat's name on its session. A doc sent
// outside the lock may share the array: it writes a copy. Hold s.mu.
func (s *Service) applySeatNamesLocked() {
	cloned := false
	for i, x := range s.cur.Sessions {
		name, ok := s.seatNames[x.Pane]
		if !ok || x.Name == name {
			continue
		}
		if !cloned {
			s.cur.Sessions, cloned = slices.Clone(s.cur.Sessions), true
		}
		s.cur.Sessions[i].Name = name
	}
}
