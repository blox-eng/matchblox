package service

import (
	"math"
	"slices"
	"strconv"

	"github.com/blox-eng/matchblox/internal/proto"
)

// badPlace refuses a place that is no number above 0.
const badPlace = "a place is a number above 0, as 2500: drag the row again"

// placeAt puts the session in pane at place text, the person's own order,
// and shows it at once.
func (s *Service) placeAt(pane, text string) proto.Result {
	p, err := strconv.ParseFloat(text, 64)
	if err != nil || p <= 0 || math.IsInf(p, 0) || math.IsNaN(p) {
		return proto.Result{Err: badPlace}
	}
	if s.Place == nil {
		return proto.Result{Err: "the order by hand is off: the service could not open its place file"}
	}
	s.mu.Lock()
	x, ok := s.sessionAtLocked(pane)
	if !ok {
		s.mu.Unlock()
		return proto.Result{Err: sessionEnded}
	}
	s.Place.Set(useKey(x), p, s.now())
	// A doc sent outside the lock may share this array: write a copy.
	s.cur.Sessions = slices.Clone(s.cur.Sessions)
	for i := range s.cur.Sessions {
		if s.cur.Sessions[i].Pane == pane {
			s.cur.Sessions[i].Place = p
		}
	}
	err = s.Place.Save()
	s.mu.Unlock()
	s.broadcast()
	if err != nil {
		return proto.Result{Err: "place: " + err.Error()}
	}
	return proto.Result{}
}

// placesLocked sets each session's place from the record and forgets the
// sessions gone long enough. Hold s.mu.
func (s *Service) placesLocked() {
	keys := make([]string, len(s.cur.Sessions))
	for i, x := range s.cur.Sessions {
		keys[i] = useKey(x)
	}
	now := s.now()
	s.Place.Prune(keys, now)
	for i, p := range s.Place.Published(keys) {
		s.cur.Sessions[i].Place = p
	}
	if err := s.Place.Save(); err != nil {
		s.cur.Errors = append(s.cur.Errors, "place: "+err.Error())
	}
}
