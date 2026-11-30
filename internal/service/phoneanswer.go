package service

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/blox-eng/matchblox/internal/menu"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/setup"
)

// phoneAnswersOnly refuses every act of a phone hello but a ticketed
// answer: any local process can say it is the phone.
const phoneAnswersOnly = "not sent: the phone answers a menu, by the ticket its notification carried, and nothing else"

// maxTickets is how many answer tickets the service keeps; a newer one
// pushes out the oldest.
const maxTickets = 64

// ticket lets the paired device answer the menu signed sign in pane, for
// the agent pid started at start, with approve or reject and nothing else.
// It lives in memory and dies when shown.
type ticket struct {
	pane            string
	pid             int
	start           uint64
	sign            string
	approve, reject menu.Pick
	device          string
	n               uint64
}

// phoneOf is the paired device a hello names, or "": a hello that is not
// the phone's, an id no pairing gives, or a caller inside an agent's pane.
func (s *Service) phoneOf(h proto.Hello, pid int, a proto.Act) string {
	if h.Client != proto.ClientPhone || !setup.ValidPairID(h.Device) {
		return ""
	}
	if _, inAgent := s.sessionAt(a.From); inAgent || pid > 0 && s.agentsPane(a) {
		return ""
	}
	return h.Device
}

// mintTicket reads the menu in pane as choose will, and gives device a
// one-use ticket for its approve and reject picks. ok is false when the
// menu offers no such picks.
func (s *Service) mintTicket(pane, device string) (push.Answer, bool) {
	if !setup.ValidPairID(device) {
		return push.Answer{}, false
	}
	x, ok := s.sessionAt(pane)
	if !ok {
		return push.Answer{}, false
	}
	screen, ok := s.liveScreen(pane)
	if !ok {
		return push.Answer{}, false
	}
	approve, reject, ok := menu.Answers(menu.Read(screen), x.Agent)
	if !ok {
		return push.Answer{}, false
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	id := hex.EncodeToString(b)
	t := ticket{pane: pane, pid: x.PID, start: x.Start, sign: menu.Sign(screen), approve: approve, reject: reject, device: device}

	s.ticketMu.Lock()
	defer s.ticketMu.Unlock()
	if s.tickets == nil {
		s.tickets = map[string]ticket{}
	}
	if len(s.tickets) >= maxTickets {
		oldest := ""
		for k, o := range s.tickets {
			if oldest == "" || o.n < s.tickets[oldest].n {
				oldest = k
			}
		}
		delete(s.tickets, oldest)
	}
	s.ticketN++
	t.n = s.ticketN
	s.tickets[id] = t
	return push.Answer{Pane: pane, PID: x.PID, Start: x.Start, Sign: t.sign,
		Approve: push.Pick(approve), Reject: push.Pick(reject), Ticket: id}, true
}

// takeTicket uses up a's ticket, and tells if it lets a's device answer
// pane with a's pick. A ticket shown once is gone, whatever the answer.
func (s *Service) takeTicket(pane string, a proto.Act) bool {
	if a.Phone == "" || a.Ticket == "" {
		return false
	}
	s.ticketMu.Lock()
	t, ok := s.tickets[a.Ticket]
	delete(s.tickets, a.Ticket)
	s.ticketMu.Unlock()
	if !ok || t.device != a.Phone || t.pane != pane || t.pid != a.PID || t.start != a.Start {
		return false
	}
	parts := strings.Split(a.Text, "\x00")
	if len(parts) != 3 || parts[2] != t.sign {
		return false
	}
	for _, p := range []menu.Pick{t.approve, t.reject} {
		if parts[0] == p.Key() && parts[1] == p.Text {
			return true
		}
	}
	return false
}

// MintAnswer is mintTicket for the session with id sessionID, as the push
// sender knows a wait.
func (s *Service) MintAnswer(sessionID, device string) (push.Answer, bool) {
	s.mu.Lock()
	x, ok := s.hookSessionLocked(sessionID)
	s.mu.Unlock()
	if !ok {
		return push.Answer{}, false
	}
	return s.mintTicket(x.Pane, device)
}
