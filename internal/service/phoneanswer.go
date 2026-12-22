package service

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/menu"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/setup"
)

// maxTickets is how many answer tickets the service keeps; a newer one
// pushes out the oldest.
const maxTickets = 64

// ticket lets the paired device answer the menu signed sign in pane, for
// the agent pid started at start: a notification's with approve or reject
// and nothing else, a snapshot's (any) with any option of the menu. It
// lives in memory and dies when shown.
type ticket struct {
	host            string // "": this machine
	pane            string
	pid             int
	start           uint64
	sign            string
	approve, reject menu.Pick
	any             bool
	device          string
	n               uint64
}

// phoneOf is the paired device a hello names, or "": a hello that is not
// the phone's, an id no pairing gives, or a caller inside an agent's pane.
func (s *Service) phoneOf(h proto.Hello, pid int, a proto.Act) string {
	if h.Client != proto.ClientPhone || !setup.ValidPairID(h.Device) {
		return ""
	}
	if s.inAgentsPane(pid, a) {
		return ""
	}
	return h.Device
}

// inAgentsPane: the caller, process pid at a's pane, runs in an agent's
// pane: it is no phone and no desk's link, whatever its hello says.
func (s *Service) inAgentsPane(pid int, a proto.Act) bool {
	_, inAgent := s.sessionAt(a.From)
	return inAgent || pid > 0 && s.agentsPane(a)
}

// mintTicket reads the menu in pane as choose will, and gives device a
// one-use ticket for its approve and reject picks. ok is false when the
// menu offers no such picks.
func (s *Service) mintTicket(pane, device string) (push.Answer, bool) {
	if !setup.ValidPairID(device) {
		return push.Answer{}, false
	}
	ans, ok := s.menuAnswer(pane)
	if !ok {
		return push.Answer{}, false
	}
	return s.keepTicket("", ans, device), true
}

// menuAnswer is the approve and reject picks of the menu in pane, as
// choose will read it, with no ticket.
func (s *Service) menuAnswer(pane string) (push.Answer, bool) {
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
	return push.Answer{Pane: pane, PID: x.PID, Start: x.Start, Sign: menu.Sign(screen), Preview: menu.Preview(screen),
		Approve: push.Pick(approve), Reject: push.Pick(reject)}, true
}

// keepTicket gives device a one-use ticket for ans, a menu on host ("":
// this machine).
func (s *Service) keepTicket(host string, ans push.Answer, device string) push.Answer {
	ans.Ticket = s.storeTicket(ticket{host: host, pane: ans.Pane, pid: ans.PID, start: ans.Start, sign: ans.Sign,
		approve: menu.Pick(ans.Approve), reject: menu.Pick(ans.Reject), device: device})
	return ans
}

// menuTicket is device's ticket for any option of the menu signed sign in
// pane on host, for the agent pid started at start: the one it holds
// already, else a new one.
func (s *Service) menuTicket(host, pane string, pid int, start uint64, sign, device string) string {
	want := ticket{host: host, pane: pane, pid: pid, start: start, sign: sign, any: true, device: device}
	s.ticketMu.Lock()
	for id, t := range s.tickets {
		if t.n = 0; t == want {
			s.ticketMu.Unlock()
			return id
		}
	}
	s.ticketMu.Unlock()
	return s.storeTicket(want)
}

// storeTicket keeps t under a new id, and gives the id.
func (s *Service) storeTicket(t ticket) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	id := hex.EncodeToString(b)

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
	return id
}

// takeTicket uses up a's ticket, and tells if it lets a's device answer
// pane on host ("": this machine) with a's pick: a notification's ticket
// its approve or reject, for the agent a names; a snapshot's any option,
// from a phone still paired, for the agent the ticket names. A ticket
// shown once is gone, whatever the answer; the phones then get their
// next snapshot, with a new ticket for a menu that stands.
func (s *Service) takeTicket(host, pane string, a proto.Act) (ticket, bool) {
	if a.Phone == "" || a.Ticket == "" {
		return ticket{}, false
	}
	s.ticketMu.Lock()
	t, ok := s.tickets[a.Ticket]
	delete(s.tickets, a.Ticket)
	s.ticketMu.Unlock()
	if ok && t.any {
		defer s.broadcast()
	}
	if !ok || t.host != host || t.device != a.Phone || t.pane != pane {
		return ticket{}, false
	}
	if t.any {
		if a.PID != 0 && a.PID != t.pid || a.Start != 0 && a.Start != t.start || !s.pairedPhone(a.Phone) {
			return ticket{}, false
		}
	} else if t.pid != a.PID || t.start != a.Start {
		return ticket{}, false
	}
	parts := strings.Split(a.Text, "\x00")
	if len(parts) != 3 || parts[2] != t.sign {
		return ticket{}, false
	}
	if t.any {
		n, err := strconv.Atoi(parts[0])
		return t, err == nil && len(parts[0]) == 1 && n >= 1 && parts[1] != ""
	}
	for _, p := range []menu.Pick{t.approve, t.reject} {
		if parts[0] == p.Key() && parts[1] == p.Text {
			return t, true
		}
	}
	return ticket{}, false
}

// ticketPrompts gives each menu in st, a paired device's snapshot, the
// device's ticket for it. A question is answered by pick:, with no ticket.
func (s *Service) ticketPrompts(st *proto.PhoneState, device string) {
	for i, x := range st.Sessions {
		p := x.Prompt
		if p == nil || p.Kind == said.PromptQuestion || p.Sign == "" {
			continue
		}
		host := s.hostOf(x.Host)
		sessions, _ := s.sessionsOn(host)
		at := slices.IndexFunc(sessions, func(y sample.Session) bool { return sample.PhoneID(y) == x.ID })
		if at < 0 {
			continue
		}
		y := sessions[at]
		ticketed := *p
		ticketed.Ticket = s.menuTicket(host, y.Pane, y.PID, y.Start, p.Sign, device)
		st.Sessions[i].Prompt = &ticketed
	}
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
