package ships

import (
	"cmp"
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

// stackOn takes the merge from a ship whose base is no target: neither the
// default branch nor one of targets, which the config names. A merge there
// would not reach either. History cannot tell a long-lived branch from a
// slice of a stack that was used twice, and a base that was not read looks
// like one with no pull request, so all that is not known to be a target is
// none. The ship says what it waits for; what else is wrong with it still
// shows.
func (sh *Ship) stackOn(f facts, targets []string) {
	if f.Trunk != "" && f.Base == f.Trunk || slices.Contains(targets, f.Base) {
		return
	}
	sh.Merge, sh.CanMerge, sh.OnlyBehind, sh.Slice = nil, false, false, true
	open, past := 0, basePR{}
	for _, b := range f.BasePRs {
		switch {
		case b.Number == sh.Number:
		case b.State == "OPEN" && (open == 0 || b.Number < open):
			open = b.Number
		case b.State != "OPEN" && past.Number == 0:
			past = b
		}
	}
	kind, word, note := Running, "other base", "merges into "+f.Base+", not "+f.Trunk
	if f.Trunk == "" {
		word, note = "checking", "the default branch is not read yet"
	}
	switch {
	case open > 0:
		sh.After = open
		word, note = fmt.Sprintf("after #%d", open), fmt.Sprintf("waits for #%d · it merges into that branch", open)
	case past.Number > 0:
		kind, word = Stuck, "retarget"
		note = fmt.Sprintf("its base #%d %s · retarget it to %s", past.Number, strings.ToLower(past.State), cmp.Or(f.Trunk, "the default branch"))
	}
	switch {
	case sh.Kind == Unknown && sh.Word != "": // an old reading keeps its note, which says so
		sh.Word = word
	case sh.Kind == WaitsForYou, sh.Kind == Running && past.Number > 0 && open == 0:
		sh.Kind, sh.Word, sh.Note = kind, word, note
		sh.Stages[sh.Stage].Note = note
	}
}
