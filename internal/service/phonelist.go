package service

import (
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// notReachable is why a machine the desk dials again has no rows.
const notReachable = "not reachable — desk tries again"

// linking is why a live machine whose first state has not come has no rows.
const linking = "linking…"

// phoneList is the desk's own list for a phone: the rows of this machine
// and every live one, in the console's groups and order, and each machine
// with its reach. self is this machine, named with its host keys; home is
// its state. A machine the desk cannot reach now lists none of its rows,
// not even the last ones it sent.
func phoneList(self proto.PhoneHost, home state.Doc, links []proto.HostLink) proto.PhoneState {
	own := proto.Phone(home, self.Name)
	self.Reachable, self.Meters = true, own.Meters
	self.Machine = phoneMachine(home.Machine)
	p := proto.PhoneState{Host: self.Name, At: home.At, Sessions: []proto.PhoneSession{},
		Chains: own.Chains, Meters: own.Meters, Hosts: []proto.PhoneHost{self}}
	in := desklist.Input{Hosts: []desklist.HostState{{Name: self.Name, State: proto.State{Doc: home}}}}
	docs := map[string]state.Doc{self.Name: home}
	cards := map[string]map[string]proto.PhoneSession{self.Name: byPhoneID(own)}
	for _, l := range links {
		h := proto.PhoneHost{Name: l.Name}
		switch l.Status {
		case linkLive:
			// Only a live link's hello is this host's now; its keys are the
			// ones ssh accepted for it (HostLinks.trust).
			if l.Hello != nil {
				h.HostKeys, h.Host8 = l.Hello.HostKeys, l.Hello.Host8
			}
			if l.State == nil {
				h.Why = linking
				break
			}
			h.Reachable = true
			ps := proto.Phone(l.State.Doc, l.Name)
			h.Meters = ps.Meters
			h.Machine = phoneMachine(l.State.Machine)
			p.Chains = append(p.Chains, ps.Chains...)
			in.Hosts = append(in.Hosts, desklist.HostState{Name: l.Name, State: *l.State})
			docs[l.Name], cards[l.Name] = l.State.Doc, byPhoneID(ps)
		case linkBlocked:
			h.Why = l.Why
		default:
			h.Why = notReachable
		}
		p.Hosts = append(p.Hosts, h)
	}
	rows, ix := desklist.Build(in)
	reviewed := push.Reviewed(home)
	for _, r := range rows {
		host, doc := r.Session.Host, docs[r.Session.Host]
		ps, ok := cards[host][sample.PhoneID(r.Session)]
		if !ok { // a head whose agent is gone: no session of its host
			doc.Sessions = []sample.Session{r.Session}
			ps = proto.Phone(doc, host).Sessions[0]
		}
		ps.Group, ps.Asks, ps.Headless = desklist.GroupNames[r.Group], r.Asks, r.Headless
		ps.Dot = push.Dot(r, doc, ix, host == self.Name && r.Session.Name != "" && reviewed[r.Session.Name])
		if h, held := desklist.HoldOf(doc.Holds, r.Session); held {
			ps.HeldUntil = h.Until
		}
		p.Sessions = append(p.Sessions, ps)
	}
	return p
}

func phoneMachine(m sample.Machine) *proto.PhoneMachine {
	if len(m.Cores) == 0 && m.MemTotal == 0 && len(m.Disks) == 0 {
		return nil
	}
	status := &proto.PhoneMachine{
		Load: m.Load[0], Cores: len(m.Cores), CPU: m.CPU,
		MemUsed: m.MemTotal - min(m.MemAvail, m.MemTotal), MemTotal: m.MemTotal,
	}
	for _, disk := range m.Disks {
		if percent := disk.Pct(); disk.Total > 0 && (status.Disk == nil || percent > *status.Disk) {
			status.Disk = &percent
		}
	}
	return status
}

func byPhoneID(p proto.PhoneState) map[string]proto.PhoneSession {
	m := make(map[string]proto.PhoneSession, len(p.Sessions))
	for _, s := range p.Sessions {
		m[s.ID] = s
	}
	return m
}

// IslandMachines are the machines the desk reaches now, with their last
// states, in hosts-file order: the island's list reads them as the phone's
// does. A machine it dials again, or that refused it, hands in nothing.
func (s *Service) IslandMachines() []desklist.HostState {
	var out []desklist.HostState
	for _, l := range s.hostsState().Hosts {
		if l.Status == linkLive && l.State != nil {
			out = append(out, desklist.HostState{Name: l.Name, State: *l.State})
		}
	}
	return out
}
