package service

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

// chatShip is the place of x, a session of host, in the queue, and its next
// pull request, as the desk drew its list last. nil: no queue speaks for x.
func (s *Service) chatShip(host string, x sample.Session, all []ships.Ship) *proto.ChatShip {
	p := x.Ship
	if p == nil {
		return nil
	}
	c := &proto.ChatShip{In: p.State == mergeq.In || p.Was}
	for _, sh := range ships.Of(all, x.Pane, x.SessionID) {
		if sh.Failed != "" && c.Failed == "" {
			c.Failed = sh.Failed
		}
	}
	sh, ok := ships.Merging(all, x)
	if !ok {
		return c
	}
	c.CanAdd = !c.In
	c.Repo, c.Number, c.Title, c.Base, c.Head, c.Word, c.Old = sh.Repo, sh.Number, sh.Title, sh.Base, sh.Head, sh.Word, sh.Old
	switch {
	case sh.Untested:
		c.Checks = "No check ran on it"
	case sh.Checks.Total > 0 && sh.Checks.Failed == 0 && sh.Checks.Completed >= sh.Checks.Total:
		c.Checks = fmt.Sprintf("%d checks passed", sh.Checks.Total)
		if sh.Checks.Total == 1 {
			c.Checks = "1 check passed"
		}
	default:
		c.Checks = sh.Note
	}
	if p.Merging {
		c.Word = p.Word
	}
	s.mu.Lock()
	key := desklist.Key{Host: host, PID: x.PID}
	at, group := desklist.ShipPlaces(s.shipRows)[key], -1
	if i := slices.IndexFunc(s.shipRows, func(r desklist.Row) bool { return r.Key == key }); i >= 0 {
		group = s.shipRows[i].Group
	}
	s.mu.Unlock()
	if p.State == mergeq.In {
		c.Place, c.Why, c.First, c.After = at.N, at.Why, at.First, at.After
		c.Can = p.Can && !p.Merging && p.Old.IsZero()
		c.Behind = p.Behind
	}
	if c.In && c.Place == 0 && c.Failed == "" {
		c.Back = backInShip(p, group, ships.Of(all, x.Pane, x.SessionID)[0])
	}
	return c
}

// backInShip says when a session of the queue, drawn in group, comes back to
// SHIP. worst is its pull request that most needs the person.
func backInShip(p *sample.ShipSpot, group int, worst ships.Ship) string {
	switch {
	case group == desklist.Held:
		return "Back in SHIP when you let it go"
	case p.State == mergeq.Failed:
		return fmt.Sprintf("Back in SHIP when #%d is repaired: %s", worst.Number, worst.Word)
	case group == desklist.Waits:
		return "Back in SHIP when nothing of it waits for you"
	}
	return "Back in SHIP when it rests"
}

// withShip is res, the answer of host for x's sidebar, with the queue as the
// desk has it: only the desk sees every machine's part of the order.
func (s *Service) withShip(res proto.Result, host string, x sample.Session, st *proto.State) proto.Result {
	var d proto.ChatDestinations
	if res.Err != "" || json.Unmarshal(res.Body, &d) != nil {
		return res
	}
	d.Ship = nil
	if st.Ships != nil {
		d.Ship = s.chatShip(host, x, st.Ships.Ships)
	}
	if body, err := json.Marshal(d); err == nil {
		res.Body = body
	}
	return res
}

// stateOn is the last state of host, a live link of this desk, or nil.
func (s *Service) stateOn(host string) *proto.State {
	for _, l := range s.hostsState().Hosts {
		if l.Name == host && l.Status == linkLive {
			return l.State
		}
	}
	return nil
}
