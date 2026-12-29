package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

// noStokerMerge refuses the stoker a merge, by any act.
const noStokerMerge = "the stoker does not merge: p is yours"

// mergeSeen is how long a merge that ran keeps its mark when no reading of
// GitHub comes after it.
const mergeSeen = 5 * time.Minute

// mergeKey names a pull request among the merges under way, and among the
// acts, as p's merge of it does.
func mergeKey(repo string, number int) string { return "ship:" + repo + "#" + strconv.Itoa(number) }

// mergeFirst merges the pull request of x that the person confirmed on
// device: the one its row in SHIP names, at the commit they saw, and only
// as the first of its repository. The merge ends without the phone.
func (s *Service) mergeFirst(ctx context.Context, device string, x sample.Session, a proto.Act) proto.Result {
	if a.Confirm != "y" {
		return refuseText("needs confirm")
	}
	var ask proto.ShipMerge
	if json.Unmarshal([]byte(a.Text), &ask) != nil || ask.Number <= 0 {
		return refuseText("matchblox cannot read this merge")
	}
	sh, why := s.beginMerge(x, ask)
	if why != "" {
		return refuseText(why)
	}
	key := mergeKey(sh.Repo, sh.Number)
	act := key + "\x00secondary" // one lock with the console's p
	if !s.acts.begin(act, doneFor) {
		s.endMerge(key, false)
		return refuseText(mergesAlready(sh.Number))
	}
	res := s.Actions.Do(context.WithoutCancel(ctx), advice.Action{Label: "merge", Steps: [][]string{sh.Merge}, Destructive: true}, a.Confirm)
	ran := res.Err == "" && len(res.Ran) > 0
	s.acts.end(act, ran)
	s.endMerge(key, ran)
	how, lost := "merged", !ran && lostAnswer.MatchString(res.Err)
	switch {
	case ran && sh.Queues:
		how = "given to GitHub's merge queue"
	case lost:
		how = "no answer from GitHub"
	case !ran:
		how = "not merged"
	}
	_, _ = fmt.Fprintf(s.reviewLogger(), "matchblox: merge: %s#%d at %s: %s, from a phone (%s)\n", sh.Repo, sh.Number, sh.Head, how, device)
	if ran && sh.Queues { // the app knows these words too
		return refuseText(fmt.Sprintf("In GitHub's queue: #%d merges there.", sh.Number))
	}
	if lost { // the app knows the words: it says neither merged nor refused
		return refuseText(fmt.Sprintf("No answer from GitHub. Check #%d before you try again.", sh.Number))
	}
	if !ran {
		return refuseText(strings.TrimPrefix(res.Err, strings.Join(sh.Merge, " ")+": "))
	}
	return res
}

// lostAnswer tells an error of gh after which the merge may have run: it was
// cut off, or the network was.
var lostAnswer = regexp.MustCompile(`(?i)signal: |timeout|timed out|deadline exceeded|connection re(?:set|fused)|broken pipe|unexpected EOF|error connecting|no such host|HTTP 5\d\d`)

func mergesAlready(number int) string { return fmt.Sprintf("#%d merges already", number) }

// beginMerge checks ask against the queue as it is now, marks the pull
// request as merging and is its ship, or why it does not merge.
func (s *Service) beginMerge(x sample.Session, ask proto.ShipMerge) (ships.Ship, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, ok := s.sessionAtLocked(x.Pane)
	if !ok || now.PID != x.PID || now.Start != x.Start {
		return ships.Ship{}, sessionEnded
	}
	p := now.Ship
	if p == nil || p.State != mergeq.In || s.cur.Ships == nil || !s.standsInShip(now) {
		return ships.Ship{}, x.Name + " is not in SHIP"
	}
	key := mergeKey(p.Repo, p.Number)
	if _, merging := s.merging[mergeKey(p.Repo, ask.Number)]; merging {
		return ships.Ship{}, mergesAlready(ask.Number)
	}
	sh, ok := ships.Merging(s.cur.Ships.Ships, now)
	switch {
	case !ok || ask.Number != p.Number:
		return ships.Ship{}, fmt.Sprintf("%s merges #%d next. Open it again.", x.Name, p.Number)
	case ask.Head == "" || ask.Head != sh.Head || ask.Base != sh.Base || !strings.EqualFold(ask.Repo, sh.Repo):
		return ships.Ship{}, fmt.Sprintf("#%d changed since you looked. Open it again, then merge.", p.Number)
	case !p.Old.IsZero():
		return ships.Ship{}, "GitHub was not read since " + p.Old.Local().Format("15:04") + ". Try again in a minute."
	case p.Behind:
		return ships.Ship{}, fmt.Sprintf("#%d is behind its base. Update it first.", p.Number)
	case !p.Can || len(sh.Merge) == 0:
		return ships.Ship{}, fmt.Sprintf("#%d cannot merge yet: %s", p.Number, p.Word)
	}
	// The order is the one the phone was drawn, not a newer one it has not
	// seen.
	at := desklist.ShipPlaces(s.shipRows)[desklist.Key{Host: s.hostName(), PID: now.PID}]
	switch {
	case at.N == 0:
		return ships.Ship{}, x.Name + " is not in SHIP"
	case !at.First && at.After != "":
		return ships.Ship{}, "Merges after " + at.After
	}
	if s.merging == nil {
		s.merging = map[string]time.Time{}
	}
	s.merging[key] = time.Time{}
	s.spotsLocked()
	return sh, ""
}

// standsInShip tells that no question, failure or turn of x goes before its
// merge now. Hold s.mu.
func (s *Service) standsInShip(x sample.Session) bool {
	rows, _ := desklist.Build(desklist.Input{Hosts: []desklist.HostState{{Name: s.hostName(), State: proto.State{Doc: s.cur}}}})
	for _, r := range rows {
		if r.Session.Pane == x.Pane && r.Session.PID == x.PID {
			return r.Group == desklist.Ship
		}
	}
	return false
}

// endMerge takes the mark of a merge that was refused away. One that ran
// keeps it until GitHub is read again. Both ask for that: a refusal says that
// the last reading is not true any more.
func (s *Service) endMerge(key string, ran bool) {
	s.mu.Lock()
	if ran {
		s.merging[key] = time.Now()
	} else {
		delete(s.merging, key)
	}
	s.spotsLocked()
	s.mu.Unlock()
	s.pollShips()
	s.broadcast()
}

// seenMergesLocked drops the mark of each merge that a reading of GitHub
// came after. Hold s.mu.
func (s *Service) seenMergesLocked(r ships.Report) {
	for key, ended := range s.merging {
		if ended.IsZero() {
			continue // it still runs
		}
		seen := time.Since(ended) > mergeSeen
		listed := false
		for _, sh := range r.Ships {
			if mergeKey(sh.Repo, sh.Number) == key {
				listed = true
				seen = seen || sh.Fetched.After(ended)
			}
		}
		if seen || !listed {
			delete(s.merging, key)
		}
	}
}

// pollShips asks for a reading of GitHub now.
func (s *Service) pollShips() {
	if s.ShipsSoon != nil {
		s.ShipsSoon()
	}
	select {
	case s.shipsNow <- struct{}{}:
	default: // one is on its way
	}
}
