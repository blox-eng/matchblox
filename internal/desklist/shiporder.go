package desklist

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/sample"
)

// ShipPlace is where a row stands in SHIP, as it is drawn.
type ShipPlace struct {
	N int // from the top, 1-based
	// First: the first of its repository that can merge, by a reading that
	// is not old. After names the
	// first one, on each other row of that repository; "" for none.
	First bool
	After string
	// Why is the rule that put the row where it is, in a few words.
	Why string
}

// ShipPlaces numbers the rows of SHIP in the order they are drawn.
func ShipPlaces(rows []Row) map[Key]ShipPlace {
	rows = slices.Clone(rows)
	rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Group != Ship || r.Session.Ship == nil })
	first := map[string]Key{}
	name := map[string]string{}
	for _, r := range rows {
		repo := strings.ToLower(r.Session.Ship.Repo)
		if _, ok := first[repo]; !ok && r.Session.Ship.Can && !r.Session.Ship.Merging && r.Session.Ship.Old.IsZero() {
			first[repo], name[repo] = r.Key, r.Session.Name
		}
	}
	shared := sharedFiles(rows)
	out := make(map[Key]ShipPlace, len(rows))
	for i, r := range rows {
		repo := strings.ToLower(r.Session.Ship.Repo)
		p := ShipPlace{N: i + 1, Why: whyHere(rows, i, shared)}
		if first[repo] == r.Key {
			p.First = true
		} else {
			p.After = name[repo]
		}
		out[r.Key] = p
	}
	return out
}

// shipTier is how near a spot is to its merge: it can merge or is only
// behind, it cannot yet, it merged and deploys.
func shipTier(p *sample.ShipSpot) int {
	switch {
	case p.Going:
		return 2
	case p.Can || p.Behind:
		return 0
	}
	return 1
}

// The rules of the order, the first that tells two rows apart decides.
const (
	byGoing = iota
	byPlace
	byTier
	byStack
	byBehind
	byReady
	byNothing
)

// shipRule is the rule that tells a and b apart, and c < 0 when a is
// first. It does not compare files: see shipOrder.
func shipRule(a, b *sample.ShipSpot) (rule, c int) {
	yes := func(v bool) int {
		if v {
			return 0
		}
		return 1
	}
	for rule, c := range [...]int{
		byGoing:  yes(!a.Going) - yes(!b.Going),
		byPlace:  cmp.Compare(b.Place, a.Place),
		byTier:   shipTier(a) - shipTier(b),
		byStack:  yes(a.On > 0) - yes(b.On > 0),
		byBehind: yes(!a.Behind) - yes(!b.Behind),
		byReady:  a.Ready.Compare(b.Ready),
	} {
		if c != 0 {
			return rule, c
		}
	}
	return byNothing, 0
}

// shipOrder sorts the rows of SHIP. The rows of one repository that only
// their time of ready tells apart then change places with each other, the
// one that shares the fewest files first: files say nothing between two
// repositories, so no row of another one moves.
func shipOrder(rows []Row, hostOrder func(string) int) {
	slices.SortStableFunc(rows, func(a, b Row) int {
		_, c := shipRule(a.Session.Ship, b.Session.Ship)
		return cmp.Or(c, strings.Compare(strings.ToLower(a.Session.Ship.Repo), strings.ToLower(b.Session.Ship.Repo)),
			a.Session.Ship.Number-b.Session.Ship.Number, hostOrder(a.Session.Host)-hostOrder(b.Session.Host), a.Key.PID-b.Key.PID)
	})
	shared := sharedFiles(rows)
	for i := 0; i < len(rows); {
		end := i + 1
		for end < len(rows) && alike(rows[i], rows[end]) {
			end++
		}
		at := map[string][]int{} // a repository's places in the run
		for j := i; j < end; j++ {
			repo := strings.ToLower(rows[j].Session.Ship.Repo)
			at[repo] = append(at[repo], j)
		}
		for _, js := range at {
			mine := make([]Row, len(js))
			for k, j := range js {
				mine[k] = rows[j]
			}
			slices.SortStableFunc(mine, func(a, b Row) int { return shared[a.Key] - shared[b.Key] })
			for k, j := range js {
				rows[j] = mine[k]
			}
		}
		i = end
	}
}

// alike: only the time they got ready tells a and b apart.
func alike(a, b Row) bool {
	rule, _ := shipRule(a.Session.Ship, b.Session.Ship)
	return rule >= byReady
}

// sharedFiles counts, for each row, its changed files that another pull
// request of its repository changes too. While the files of one are not read, the
// rows of that repository count none.
func sharedFiles(rows []Row) map[Key]int {
	first, more := map[[2]string]int{}, map[[2]string]bool{} // who changes a file: a number, and whether another does
	unread := map[string]bool{}
	for _, r := range rows {
		p := r.Session.Ship
		repo := strings.ToLower(p.Repo)
		unread[repo] = unread[repo] || p.Files == nil
		for _, f := range p.Files {
			at := [2]string{repo, f}
			if n, ok := first[at]; ok && n != p.Number {
				more[at] = true
			} else {
				first[at] = p.Number
			}
		}
	}
	out := make(map[Key]int, len(rows))
	for _, r := range rows {
		repo := strings.ToLower(r.Session.Ship.Repo)
		if unread[repo] {
			continue
		}
		for _, f := range r.Session.Ship.Files {
			if more[[2]string{repo, f}] {
				out[r.Key]++
			}
		}
	}
	return out
}

// whyHere is the rule that put row i before the next one, or the last row
// after the one before it.
func whyHere(rows []Row, i int, shared map[Key]int) string {
	p := rows[i].Session.Ship
	switch {
	case p.Going:
		return "its deploy runs"
	case p.Place > 0:
		return "your order"
	case shipTier(p) == 1:
		return "it cannot merge yet"
	case p.On > 0:
		return fmt.Sprintf("#%d is built on it", p.On)
	case p.Behind:
		return "it is only behind"
	case i+1 == len(rows) || !alike(rows[i], rows[i+1]):
		return "it can merge now"
	}
	for _, r := range rows[i+1:] { // the next one of its repository, whatever stands between
		if !alike(rows[i], r) {
			break
		}
		if strings.EqualFold(p.Repo, r.Session.Ship.Repo) {
			if shared[rows[i].Key] < shared[r.Key] {
				return "it shares the fewest files"
			}
			break
		}
	}
	return "it was ready first"
}

// SpotGroup is the group a session's spot in the merge queue gives it, and
// false when the rules of a session with no spot decide. asks: the session
// asks the person something.
func SpotGroup(s sample.Session, asks bool) (int, bool) {
	p := s.Ship
	if p == nil || p.State == "" || s.Busy || s.Status == sample.StatusAgents {
		return 0, false
	}
	if p.State == mergeq.Failed && !p.Was && (s.Age() != "idle" || s.Stopped()) {
		return 0, false // old red work that never waited to merge stays where it is
	}
	switch {
	case asks && !s.Stopped() || p.Asks:
		return Waits, true
	case p.State == mergeq.In:
		return Ship, true
	case s.Status == sample.StatusShell || len(s.Shells) > 0:
		return Working, true // the shell may be at work on it
	}
	return Waits, true
}
