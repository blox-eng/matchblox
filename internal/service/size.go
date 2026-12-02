package service

import (
	"slices"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/sample"
)

// A console's view never sizes an agent's window: each resize made a
// full-screen agent such as Codex draw its whole screen again (#351).
// Older services sized windows and marked them.

// restoreSized puts back each window a service before this one left
// sized, on the builder's multiplexer and on matchblox's own: one that
// ended without its stop. Then it gives back each window a phone held.
func (s *Service) restoreSized() {
	servers := []mux.Mux{s.mux()}
	if s.StokerServer != "" {
		servers = append(servers, s.tmuxOn(s.StokerServer))
	}
	for _, m := range servers {
		windows, err := m.SizedWindows()
		if err != nil {
			continue // no server: nothing sized
		}
		for _, w := range windows {
			_ = m.RestoreWindow(w.Window, w.Mark) // best effort: the next start tries again
		}
	}
	s.restorePockets()
}

// restorePockets gives back each window a phone held, on the builder's
// and the stoker's servers and on each server a pane of the last sample
// is on; a window a stream of this service holds stays.
func (s *Service) restorePockets() {
	for _, server := range s.sampledServers() {
		m := s.tmuxOn(server)
		windows, err := m.PocketWindows()
		if err != nil {
			continue // no server: no phone held a window there
		}
		for _, w := range windows {
			if !s.sizer.Holds(server, w.Window) {
				_ = m.RestorePocket(w.Window, w.Mark) // best effort: the next start tries again
			}
		}
	}
}

// sampledServers are the builder's tmux server, the stoker's, and each
// server a pane of the last sample is on, once each.
func (s *Service) sampledServers() []string {
	servers := []string{""}
	if s.StokerServer != "" {
		servers = append(servers, s.StokerServer)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sampled {
		if server, _ := sample.SplitPane(x.Pane); !slices.Contains(servers, server) {
			servers = append(servers, server)
		}
	}
	return servers
}
