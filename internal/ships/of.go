package ships

import (
	"fmt"
	"slices"
	"strings"
)

// Drives says whether the session in pane with session id drives sh: by
// its session id when both have one, so an agent that ran earlier in the
// same pane keeps its own ships, else by its pane.
func Drives(sh Ship, pane, id string) bool {
	if sh.Session.ID != "" && id != "" {
		return sh.Session.ID == id
	}
	return sh.Session.Pane != "" && sh.Session.Pane == pane
}

// Of are the ships the session in pane with session id drives, the one that
// most needs you first (see Rank). Ships of a rank keep the report's order.
// The console's row leads with the first; the service, the CLI and the
// stoker name it.
func Of(all []Ship, pane, id string) []Ship {
	var out []Ship
	for _, sh := range all {
		if Drives(sh, pane, id) {
			out = append(out, sh)
		}
	}
	slices.SortStableFunc(out, func(a, b Ship) int { return Rank(a) - Rank(b) })
	return out
}

// Rank is where a ship stands among a session's: stuck, waiting for you,
// in flight, merged, then live. A merged ship still deploying runs, so the
// stage tells it from one in flight.
func Rank(sh Ship) int {
	switch {
	case sh.Kind == Stuck:
		return 0
	case sh.Kind == WaitsForYou:
		return 1
	case sh.Stage < StageMerged:
		return 2
	case sh.Kind != Done:
		return 3
	}
	return 4
}

// Reached is the stage a ship counts as for one who waits for it. With no
// checks to run it is as green as it gets, and with no known deploy a merge
// that is done is as live as it gets: waiting longer would never end.
func (sh Ship) Reached() int {
	switch {
	case sh.Untested && sh.Stage < StageGreen:
		return StageGreen
	case sh.Stage == StageMerged && sh.Kind == Done:
		return StageLive
	}
	return sh.Stage
}

// baseOf is the pull request f is built on, and its state; 0 when f merges
// into a branch that is a target of its own: the default branch, one with no
// pull request, or a long-lived one, whose own pull requests merge again and
// again (a release branch). known is false while the default branch was not
// read and the base has no name of one.
func (f facts) baseOf() (n int, state string, known bool) {
	if f.Trunk == "" && f.Base != "main" && f.Base != "master" {
		return 0, "", false
	}
	if f.Trunk == "" || f.Base == f.Trunk {
		return 0, "", true
	}
	by := map[string][]int{}
	for _, b := range f.BasePRs {
		by[b.State] = append(by[b.State], b.Number)
	}
	opens, merged, closed := by["OPEN"], by["MERGED"], by["CLOSED"]
	switch {
	case len(merged) > 1, len(merged) == 1 && len(opens) > 0:
		return 0, "", true
	case len(opens) > 0:
		return slices.Min(opens), "OPEN", true
	case len(merged) > 0:
		return merged[0], "MERGED", true
	case len(closed) > 0:
		return closed[0], "CLOSED", true
	}
	return 0, "", true
}

// stackOn gives a ship built on another pull request its state: a merge now
// would put it in that one's branch and not in the default one. It waits
// for an open one. When that one merged or closed and its branch stayed, the
// ship must be retargeted first. What else is wrong with it still shows.
func (sh *Ship) stackOn(f facts) {
	n, state, known := f.baseOf()
	if !known {
		sh.Merge = nil
	}
	if n == 0 || n == sh.Number {
		return
	}
	sh.Merge = nil
	say := func(kind, word, note string) {
		if sh.Kind != Stuck && sh.Kind != Unknown {
			sh.Kind, sh.Word, sh.Note = kind, word, note
			sh.Stages[sh.Stage].Note = note
		}
	}
	if state == "OPEN" {
		sh.After = n
		if sh.Kind == WaitsForYou {
			say(Running, fmt.Sprintf("after #%d", n), fmt.Sprintf("waits for #%d · it merges into that branch", n))
		}
		return
	}
	say(Stuck, "retarget", fmt.Sprintf("its base #%d %s · retarget it to %s", n, strings.ToLower(state), f.Trunk))
}
