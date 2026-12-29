package service

import (
	"cmp"
	"slices"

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
// not even the last ones it sent. A pane in a hand off has one row under
// its record's id, with an agent in it or with none.
func phoneList(self proto.PhoneHost, home state.Doc, links []proto.HostLink) proto.PhoneState {
	return phoneListSettled(self, home, links, nil)
}

// phoneListSettled is phoneList with the rows in the order settle draws;
// nil draws the desk's order as it is.
func phoneListSettled(self proto.PhoneHost, home state.Doc, links []proto.HostLink, settle func([]desklist.Row) []desklist.Row) proto.PhoneState {
	own := proto.Phone(home, self.Name)
	self.Reachable, self.Meters = true, own.Meters
	self.Machine = phoneMachine(home.Machine)
	p := proto.PhoneState{Host: self.Name, At: home.At, Sessions: []proto.PhoneSession{},
		Meters: own.Meters, Hosts: []proto.PhoneHost{self}}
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
	if settle != nil {
		rows = settle(rows)
	}
	places := desklist.ShipPlaces(rows)
	reviewed := push.Reviewed(home)
	sent := map[desklist.ChainKey]bool{}
	for _, r := range rows {
		host, doc := r.Session.Host, docs[r.Session.Host]
		ps, ok := cards[host][proto.RowID(doc, r.Session)]
		if !ok { // a head whose agent is gone: no session of its host
			doc.Sessions = []sample.Session{r.Session}
			ps = proto.Phone(doc, host).Sessions[0]
		}
		ps.Group, ps.Asks, ps.Headless = desklist.GroupNames[r.Group], r.Asks, r.Headless
		ps.Dot = push.Dot(r, doc, ix, host == self.Name && r.Session.Name != "" && reviewed[r.Session.Name])
		if h, held := desklist.HoldOf(doc.Holds, r.Session); held {
			ps.HeldUntil = h.Until
		}
		at, ok := places[r.Key]
		if q := r.Session.Ship; ok && q != nil && r.Group == desklist.Ship { // a pid can repeat on a machine that says so
			ps.Ship = &proto.PhoneShip{N: at.N, Number: q.Number, Word: q.Word, Open: q.Open, Can: q.Can && !q.Merging, First: at.First, Place: q.Place, Old: q.Old}
		}
		ps.ChainID, ps.InBlock, ps.Head = cmp.Or(r.Chain, r.Tag), r.Chain != "", r.Head
		if k := (desklist.ChainKey{Host: host, ID: r.Chain}); r.Chain != "" && !sent[k] {
			sent[k] = true
			p.Chains = append(p.Chains, phoneChain(k, ix.Blocks[k], docs[host]))
		}
		p.Sessions = append(p.Sessions, ps)
	}
	// A hand off whose pane holds no agent is no row of the desk's list:
	// the pane's row goes first in its group, so each group stays whole.
	for _, h := range p.Hosts {
		doc := docs[h.Name]
		for _, rec := range doc.Handoffs {
			if slices.ContainsFunc(doc.Sessions, func(x sample.Session) bool { return x.Pane == rec.Pane }) {
				continue
			}
			ps := cards[h.Name][rec.ID]
			group := desklist.Working
			ps.Dot = "b"
			if rec.Err != "" {
				group, ps.Dot = desklist.Waits, "w"
			}
			ps.Group = desklist.GroupNames[group]
			at := slices.IndexFunc(p.Sessions, func(x proto.PhoneSession) bool { return x.Group == ps.Group })
			if at < 0 { // the first of its group: before the groups after it
				at = slices.IndexFunc(p.Sessions, func(x proto.PhoneSession) bool {
					return slices.Index(desklist.GroupNames[:], x.Group) > group
				})
			}
			if at < 0 {
				at = len(p.Sessions)
			}
			p.Sessions = slices.Insert(p.Sessions, at, ps)
		}
	}
	return p
}

// noShip is doc with no merge queue, for an app that does not draw SHIP:
// its sessions keep the groups they had before the queue.
func noShip(doc state.Doc) state.Doc {
	doc.Sessions = slices.Clone(doc.Sessions)
	for i := range doc.Sessions {
		doc.Sessions[i].Ship = nil
	}
	return doc
}

// noShips is links with no merge queue on any machine.
func noShips(links []proto.HostLink) []proto.HostLink {
	links = slices.Clone(links)
	for i, l := range links {
		if l.State != nil {
			st := *l.State
			st.Doc = noShip(st.Doc)
			links[i].State = &st
		}
	}
	return links
}

// phoneChain is block b of chain k, named by its host's doc.
func phoneChain(k desklist.ChainKey, b desklist.Block, doc state.Doc) proto.PhoneChain {
	c := proto.PhoneChain{ID: k.ID, Host: k.Host, Count: len(b.Members), Step: b.Step, Steps: b.Steps, Waits: b.Waits}
	for _, ch := range doc.Chains.Chains {
		if ch.ID == k.ID {
			c.Name = ch.Name
		}
	}
	return c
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
