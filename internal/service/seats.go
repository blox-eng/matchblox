package service

import "github.com/blox-eng/matchblox/internal/segments"

// seatsLocked shows each session under its seat's name: the agent's own
// name only names a seat that has none. Hold s.mu.
func (s *Service) seatsLocked() {
	now := s.now()
	for i, x := range s.cur.Sessions {
		if x.Pane == "" {
			continue
		}
		st := s.Segments.Observe(segments.Obs{
			Pane: x.Pane, Agent: x.Agent, Login: x.Account,
			SessionID: x.SessionID, Name: x.Name, PID: x.PID,
		}, now)
		if st.Name != "" {
			s.cur.Sessions[i].Name = st.Name
		}
	}
	s.Segments.Prune(now)
	if err := s.Segments.Save(); err != nil {
		s.cur.Errors = append(s.cur.Errors, "segments: "+err.Error())
	}
}
