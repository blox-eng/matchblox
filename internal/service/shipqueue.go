package service

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

// noQueueMove refuses the stoker a move in the merge queue.
const noQueueMove = "the stoker does not move the merge queue: S is yours"

// onlyYouMoveTheQueue refuses a move that could be an agent's, whatever its
// hello says: the order of the merges is the person's.
const onlyYouMoveTheQueue = "only you move the merge queue: S in the list, or the app"

// queuesOne tells an act that moves the merge queue.
func queuesOne(recID string) bool {
	return strings.HasPrefix(recID, proto.QueuePrefix) || strings.HasPrefix(recID, proto.QueuePlacePrefix)
}

// queueOff answers a move while the service keeps no queue.
const queueOff = "the merge queue is off: the service could not open its file"

// setShips publishes a reading of GitHub, and each session's place in the
// merge queue by it.
func (s *Service) setShips(r ships.Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur.Ships = &r
	s.seenMergesLocked(r)
	s.spotsLocked()
	s.setReasons() // by the spots
}

// spotsLocked sets each session's place in the merge queue, and forgets the
// sessions gone long enough. A doc sent outside the lock may share the
// sessions: it writes to a copy. Hold s.mu.
func (s *Service) spotsLocked() {
	if s.MergeQ == nil {
		return
	}
	var all []ships.Ship
	read := s.cur.Ships != nil
	if read {
		all = s.cur.Ships.Ships
	}
	now := s.now()
	keys := make([]string, len(s.cur.Sessions))
	s.cur.Sessions = slices.Clone(s.cur.Sessions)
	for i, x := range s.cur.Sessions {
		keys[i] = useKey(x)
		p := s.MergeQ.Spot(keys[i], ships.Of(all, x.Pane, x.SessionID), all, read, now)
		if p != nil {
			p.Asks = s.asksBesideLocked(x)
			if _, p.Merging = s.merging[mergeKey(p.Repo, p.Number)]; p.Merging {
				p.Word = "merging"
			}
		}
		s.cur.Sessions[i].Ship = p
	}
	s.MergeQ.Prune(keys, now)
	if err := s.MergeQ.Save(); err != nil {
		s.cur.Errors = append(slices.Clip(s.cur.Errors), "merge queue: "+err.Error())
	}
}

// asksBesideLocked: something beside the agent itself waits for the person
// on x: a review card, or a stoker's step for its go. Hold s.mu.
func (s *Service) asksBesideLocked(x sample.Session) bool {
	if r, ok := review.CardOf(s.cur.Reviews, x.Pane, x.Name); ok && review.NeedsOwner(r.State) {
		return true
	}
	if _, waits := s.cur.Stoker.GoSince(x.Pane); waits {
		return true
	}
	for i := range s.cur.Stokers {
		if _, waits := s.cur.Stokers[i].View.GoSince(x.Pane); waits {
			return true
		}
	}
	return false
}

// queueAct puts the session in pane in the merge queue (text on) or takes
// it out (off), and shows it at once.
func (s *Service) queueAct(pane, text string) proto.Result {
	if text != "on" && text != "off" {
		return refuseText("the queue takes on or off")
	}
	return s.moveQueue(pane, func(x sample.Session, own []ships.Ship) string {
		if text == "on" {
			next, ok := ships.Next(own)
			if !ok {
				return x.Name + " has no open pull request"
			}
			s.MergeQ.Put(useKey(x), next, s.now())
			return ""
		}
		at := slices.IndexFunc(own, func(sh ships.Ship) bool { return x.Ship != nil && sh.Number == x.Ship.Number && sh.Repo == x.Ship.Repo })
		if at < 0 {
			return x.Name + " is not in SHIP"
		}
		s.MergeQ.Take(useKey(x), own[at], own, s.now())
		return ""
	})
}

// queuePlaceAt puts the session in pane at place text of the merge queue,
// the person's own order.
func (s *Service) queuePlaceAt(pane, text string) proto.Result {
	p, err := strconv.ParseFloat(text, 64)
	if err != nil || p <= 0 || math.IsInf(p, 0) || math.IsNaN(p) {
		return refuseText(badPlace)
	}
	return s.moveQueue(pane, func(x sample.Session, _ []ships.Ship) string {
		if !s.MergeQ.SetPlace(useKey(x), p) {
			return x.Name + " is not in SHIP"
		}
		return ""
	})
}

// moveQueue runs move on the session in pane with its ships, and shows the
// queue again unless move says why not.
func (s *Service) moveQueue(pane string, move func(sample.Session, []ships.Ship) string) proto.Result {
	if s.MergeQ == nil {
		return refuseText(queueOff)
	}
	s.mu.Lock()
	x, ok := s.sessionAtLocked(pane)
	why := sessionEnded
	if ok {
		var own []ships.Ship
		if s.cur.Ships != nil {
			own = ships.Of(s.cur.Ships.Ships, x.Pane, x.SessionID)
		}
		why = move(x, own)
	}
	if why == "" {
		s.spotsLocked()
	}
	s.mu.Unlock()
	if why != "" {
		return refuseText(why)
	}
	s.broadcast()
	return proto.Result{}
}
