package service

import (
	"errors"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

var (
	errNotListed   = errors.New("no listed agent session has this id")
	errOutsideTmux = errors.New("the session runs outside tmux")
)

// paneOfPhoneID resolves id only against the listed sessions, so a phone
// can never name a pane that is not an agent's.
func (s *Service) paneOfPhoneID(id string) (sample.Session, error) {
	if !proto.IsPhoneID(id) {
		return sample.Session{}, errNotListed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.cur.Sessions {
		if sample.PhoneID(x) != id {
			continue
		}
		if x.Pane == "" {
			return sample.Session{}, errOutsideTmux
		}
		return x, nil
	}
	return sample.Session{}, errNotListed
}
