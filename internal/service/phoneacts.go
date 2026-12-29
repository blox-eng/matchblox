package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/setup"
)

// notOnList refuses a phone's act or open on a session the desk did not
// list to it.
const notOnList = "That session is not on this list"

// sessionEnded refuses a phone's act on a row whose session is no longer
// the one in its pane.
const sessionEnded = "That session ended"

// phoneParkText refuses a phone's park: with no on or off: a toggle sent
// twice would undo itself.
const phoneParkText = "a phone holds with on and lets go with off"

// menuPrefix asks a host for the approve and reject picks of the menu in
// a pane, with no ticket: the desk mints its own. Only a desk's link asks.
const menuPrefix = "menu:"

// listedFor is how long a phone id the desk listed stays one a phone may
// name.
const listedFor = 24 * time.Hour

// mintWait bounds the desk's ask for a host's menu.
const mintWait = 3 * time.Second

// noteListed keeps the ids of p, a phone's snapshot, as listed now.
func (s *Service) noteListed(p proto.PhoneState) {
	now := s.now()
	self := s.hostName()
	s.listedMu.Lock()
	defer s.listedMu.Unlock()
	if s.listed == nil {
		s.listed = map[string]map[string]time.Time{}
	}
	for _, x := range p.Sessions {
		host := x.Host
		if host == self {
			host = ""
		}
		ids := s.listed[host]
		if ids == nil {
			ids = map[string]time.Time{}
			s.listed[host] = ids
		}
		ids[x.ID] = now
	}
	for host, ids := range s.listed {
		for id, at := range ids {
			if now.Sub(at) > listedFor {
				delete(ids, id)
			}
		}
		if len(ids) == 0 {
			delete(s.listed, host)
		}
	}
}

// listNow keeps id on host ("": this machine) as listed now: an answer
// gave it to a phone before any list did.
func (s *Service) listNow(host, id string) {
	s.listedMu.Lock()
	defer s.listedMu.Unlock()
	if s.listed == nil {
		s.listed = map[string]map[string]time.Time{}
	}
	if s.listed[host] == nil {
		s.listed[host] = map[string]time.Time{}
	}
	s.listed[host][id] = s.now()
}

// wasListed tells if id on host was listed to a phone within listedFor.
func (s *Service) wasListed(host, id string) bool {
	s.listedMu.Lock()
	at, ok := s.listed[host][id]
	s.listedMu.Unlock()
	return ok && s.now().Sub(at) <= listedFor
}

// hostOf is the host a phone names: "" for this machine.
func (s *Service) hostOf(name string) string {
	if name == s.hostName() {
		return ""
	}
	return name
}

// sessionsOn are host's sessions now ("": this machine's), and false when
// it is no live link of the desk.
func (s *Service) sessionsOn(host string) ([]sample.Session, bool) {
	if host == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return append([]sample.Session(nil), s.cur.Sessions...), true
	}
	for _, l := range s.hostsState().Hosts {
		if l.Name == host && l.Status == linkLive && l.State != nil {
			return l.State.Sessions, true
		}
	}
	return nil, false
}

// handoffsOn are host's hand offs now ("": this machine's).
func (s *Service) handoffsOn(host string) []proto.HandoffRecord {
	if host == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur.Handoffs
	}
	for _, l := range s.hostsState().Hosts {
		if l.Name == host && l.Status == linkLive && l.State != nil {
			return l.State.Handoffs
		}
	}
	return nil
}

// listedSession is the session in pane on host that a phone's act may
// reach, or why not. id is the phone id of the row the act names; ""
// takes the session in pane now (an answer, whose ticket or question
// names its own agent). Either was listed to a phone in the last 24 h.
// The id of the pane's hand off names the session as its own id does.
func (s *Service) listedSession(host, pane, id string) (sample.Session, string) {
	if pane == "" || (id != "" && !s.wasListed(host, id)) {
		return sample.Session{}, notOnList
	}
	sessions, live := s.sessionsOn(host)
	if !live && id != "" {
		return sample.Session{}, host + " is not reachable now"
	}
	handoffs := s.handoffsOn(host)
	for _, x := range sessions {
		if x.Pane != pane {
			continue
		}
		own := sample.PhoneID(x)
		if id == "" {
			// Its row was listed under its hand off's id, if it has one.
			at := slices.IndexFunc(handoffs, func(h proto.HandoffRecord) bool { return h.Pane == pane })
			if s.wasListed(host, own) || at >= 0 && s.wasListed(host, handoffs[at].ID) {
				return x, ""
			}
			return sample.Session{}, notOnList
		}
		if y, ok := handoffSession(handoffs, sessions, id); own == id || ok && y.Pane == pane {
			return x, ""
		}
		return sample.Session{}, sessionEnded
	}
	if id == "" {
		return sample.Session{}, notOnList
	}
	return sample.Session{}, sessionEnded
}

// phoneListedAct is a phone's act on a session the desk lists: a hold, a
// snooze, a kill, and, on another machine, an answer. ok is false for any
// other act: the phone's older allow list judges it.
func (s *Service) phoneListedAct(ctx context.Context, device string, a proto.Act) (res proto.Result, ok bool) {
	host := s.hostOf(a.Host)
	prefix, pane := phonePaneAct(a.RecID, host != "")
	if prefix == "" {
		return proto.Result{}, false
	}
	if device == "" {
		return proto.Result{Err: phoneOnlyPicks}, true
	}
	// The pairing is asked for again, as the act comes.
	if ofTheQueue(prefix) && !s.pairedPhone(device) {
		return refuseText(notPaired), true
	}
	if ofTheQueue(prefix) && prefix != proto.QueuePlacePrefix && host != "" {
		return refuseText(phoneOnThisMachine), true
	}
	id := a.ID
	if id == "" && rowAct(prefix) {
		return proto.Result{Err: notOnList}, true
	}
	x, why := s.listedSession(host, pane, id)
	if why != "" {
		return proto.Result{Err: why}, true
	}
	if rowAct(prefix) {
		// The host checks the agent again as it acts: a desk's view of
		// another machine lags it.
		a.PID, a.Start = x.PID, x.Start
	}
	switch prefix { // no other caller reaches these two
	case proto.MergePrefix:
		return s.mergeFirst(ctx, device, x, a), true
	case proto.SendFailurePrefix:
		res := s.sendFailure(ctx, x, a)
		s.usedBy(a, res, false)
		return res, true
	}
	switch {
	case prefix == "park:" && a.Text != "on" && a.Text != "off":
		return proto.Result{Err: phoneParkText}, true
	case prefix == "kill:" && a.Confirm != "y":
		return proto.Result{Err: "needs confirm"}, true
	case prefix == proto.ChoosePrefix && a.Ticket == "":
		return proto.Result{Err: phoneOnlyPicks}, true
	}
	// The gate's key line names the person; the pane it acts from is never
	// the wire's.
	a.From, a.FromPlaced, a.Phone = "", true, device
	if host == "" {
		// The desk's checks above are the console's z and kill: the act
		// goes on as the person's at a console.
		a.Console = true
		res := s.act(ctx, a)
		s.usedBy(a, res, false)
		return res, true
	}
	if prefix == proto.ChoosePrefix {
		// The phone's own confirm, judged before the confirm below stands
		// for the ticket.
		if unconfirmedWidening(a) {
			return proto.Result{Err: widensUnconfirmed}, true
		}
		t, ok := s.takeTicket(host, pane, a)
		if !ok {
			return proto.Result{Err: "not sent: only the console or your paired phone answers a menu"}, true
		}
		a.PID, a.Start = t.pid, t.start
		// The desk checked the ticket; build-box checks its menu as it
		// does a console's pick.
		a.Ticket, a.Confirm = "", "y"
	}
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil {
		return refuseText(host + " is not in this desk's hosts"), true
	}
	return l.Act(ctx, host, a, "", nil), true
}

// rowAct: a phone's act of prefix names its row's session by its id.
func rowAct(prefix string) bool {
	return prefix == "park:" || prefix == "snooze:" || prefix == "kill:" || prefix == proto.PlacePrefix || ofTheQueue(prefix)
}

// ofTheQueue: a phone's act of prefix is one of the merge queue: a move, a
// merge, or a failure that goes to its agent.
func ofTheQueue(prefix string) bool {
	return queuesOne(prefix) || prefix == proto.MergePrefix || prefix == proto.SendFailurePrefix
}

// phonePaneActOf is phonePaneAct for a, as the phone names its host.
func phonePaneActOf(a proto.Act) (prefix, pane string, ok bool) {
	prefix, pane = phonePaneAct(a.RecID, a.Host != "")
	return prefix, pane, prefix != ""
}

// phonePaneAct is the prefix and pane of a phone's act on a listed
// session, or "": a hold, a snooze, a kill or a place (a drag) anywhere,
// and an answer on another machine (this machine's answers keep their own
// checks).
func phonePaneAct(recID string, relayed bool) (prefix, pane string) {
	prefixes := []string{"park:", "snooze:", "kill:", proto.PlacePrefix, proto.QueuePrefix, proto.QueuePlacePrefix, proto.MergePrefix, proto.SendFailurePrefix}
	if relayed {
		prefixes = append(prefixes, proto.PickPrefix, proto.ChoosePrefix)
	}
	for _, p := range prefixes {
		if pane, ok := strings.CutPrefix(recID, p); ok {
			return p, pane
		}
	}
	return "", ""
}

// menuAct answers a desk's link with the picks of the menu in pane.
func (s *Service) menuAct(cl *client, pane string) proto.Result {
	if !cl.relay {
		return proto.Result{Err: "only a desk's link reads a menu this way"}
	}
	ans, ok := s.menuAnswer(pane)
	if !ok {
		return proto.Result{Err: "no menu to answer in " + pane}
	}
	body, err := json.Marshal(ans)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	return proto.Result{Body: body}
}

// MintHostAnswer is MintAnswer for a session of host: the desk reads the
// menu there and keeps the ticket itself, so the answer comes back
// through it.
func (s *Service) MintHostAnswer(host, sessionID, device string) (push.Answer, bool) {
	if !setup.ValidPairID(device) || sessionID == "" {
		return push.Answer{}, false
	}
	sessions, ok := s.sessionsOn(host)
	if !ok || host == "" {
		return push.Answer{}, false
	}
	pane := ""
	for _, x := range sessions {
		if x.SessionID == sessionID {
			pane = x.Pane
		}
	}
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if pane == "" || l == nil {
		return push.Answer{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), mintWait)
	defer cancel()
	res := l.Act(ctx, host, proto.Act{RecID: menuPrefix + pane}, "", nil)
	var ans push.Answer
	if res.Err != "" || json.Unmarshal(res.Body, &ans) != nil || ans.Pane != pane {
		return push.Answer{}, false
	}
	return s.keepTicket(host, ans, device), true
}
