package ships

import (
	"cmp"
	"slices"
	"strings"
)

// Next is the pull request a session merges next, among all of its ships:
// one that can merge, else one that is only behind, else one whose checks
// run, else any other that is open. Of two alike, the lower number. An old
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
	case sh.Checks.Failed == 0 && sh.Checks.Completed < sh.Checks.Total:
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
