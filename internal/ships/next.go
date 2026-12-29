package ships

import (
	"cmp"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/sample"
)

// Next is the pull request a session merges next, among all of its ships:
// one that can merge, else one that is only behind, else one whose checks
// run and that merges into the default branch or a target, else any other that is open. Of two alike, the lower number. An old
// reading keeps its rank. False: none is open.
func Next(all []Ship) (Ship, bool) {
	open := slices.DeleteFunc(slices.Clone(all), func(sh Ship) bool { return sh.Stage >= StageMerged || sh.Kind == Done })
	if len(open) == 0 {
		return Ship{}, false
	}
	return slices.MinFunc(open, func(a, b Ship) int {
		return cmp.Or(cmp.Compare(nextRank(a), nextRank(b)), cmp.Compare(a.Number, b.Number), strings.Compare(a.Repo, b.Repo))
	}), true
}

func nextRank(sh Ship) int {
	switch {
	case Ready(sh):
		return 0
	case sh.OnlyBehind:
		return 1
	case !sh.Slice && sh.Checks.Failed == 0 && sh.Checks.Completed < sh.Checks.Total:
		return 2
	}
	return 3
}

// Ready says whether sh can merge, as GitHub was last read. A merge also
// needs a fresh reading: sh.Merge.
func Ready(sh Ship) bool { return sh.CanMerge }

// BuiltOn is the lowest open pull request that merges into sh's branch, 0
// for none.
func BuiltOn(all []Ship, sh Ship) int {
	on := 0
	for _, o := range all {
		if o.After == sh.Number && strings.EqualFold(o.Repo, sh.Repo) && (on == 0 || o.Number < on) {
			on = o.Number
		}
	}
	return on
}

// Leading is the ship that the row of session x names, among all the ships
// of its host: in the merge queue the one that merges next, else the one
// that most needs the person (Of). False: x drives none.
func Leading(all []Ship, x sample.Session) (Ship, bool) {
	own := Of(all, x.Pane, x.SessionID)
	if len(own) == 0 {
		return Ship{}, false
	}
	if x.Ship != nil && x.Ship.State == "in" {
		if sh, ok := ofSpot(own, x.Ship); ok {
			return sh, true
		}
	}
	return own[0], true
}

// Merging is the ship that a merge of session x merges: the one its spot in
// the queue names, else its next one. With no queue, the leading one.
func Merging(all []Ship, x sample.Session) (Ship, bool) {
	if x.Ship == nil {
		return Leading(all, x)
	}
	own := Of(all, x.Pane, x.SessionID)
	if sh, ok := ofSpot(own, x.Ship); ok {
		return sh, true
	}
	return Next(own)
}

func ofSpot(own []Ship, p *sample.ShipSpot) (Ship, bool) {
	i := slices.IndexFunc(own, func(sh Ship) bool { return sh.Number == p.Number && strings.EqualFold(sh.Repo, p.Repo) })
	if i < 0 {
		return Ship{}, false
	}
	return own[i], true
}
