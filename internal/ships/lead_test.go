package ships

import (
	"testing"

	"github.com/blox-eng/matchblox/internal/sample"
)

// TestTheRowAndTheMergeNameOnePullRequest: what a row names and what a merge
// of the session merges, by its spot in the queue.
func TestTheRowAndTheMergeNameOnePullRequest(t *testing.T) {
	mine := func(n int, kind, word string, can bool) Ship {
		return Ship{Repo: "o/app", Number: n, Kind: kind, Word: word, CanMerge: can, Session: SessionRef{ID: "s1"}}
	}
	red, late := mine(219, Stuck, "ci failed", false), mine(219, Stuck, "behind", false)
	first, second := mine(214, WaitsForYou, "merge?", true), mine(220, WaitsForYou, "merge?", true)
	spot := func(state string, n int) *sample.ShipSpot {
		return &sample.ShipSpot{State: state, Repo: "O/App", Number: n}
	}
	for name, c := range map[string]struct {
		all         []Ship
		spot        *sample.ShipSpot
		row, merges int
	}{
		"no queue: the one that needs you most": {[]Ship{first, red}, nil, 219, 219},
		"in the queue, beside one behind":       {[]Ship{late, first}, spot("in", 214), 214, 214},
		"a failure leads the row, not p":        {[]Ship{first, red}, spot("failed", 214), 219, 214},
		"#214 was taken out, #220 is in":        {[]Ship{first, second}, spot("in", 220), 220, 220},
		"taken out: p still merges it":          {[]Ship{first}, spot("", 0), 214, 214},
		"the spot's one is gone from the list":  {[]Ship{second}, spot("in", 214), 220, 220},
		"none":                                  {nil, spot("in", 214), 0, 0},
	} {
		x := sample.Session{SessionID: "s1", Ship: c.spot}
		row, _ := Leading(c.all, x)
		merges, _ := Merging(c.all, x)
		if row.Number != c.row || merges.Number != c.merges {
			t.Errorf("%s: the row names #%d, a merge #%d; want #%d and #%d", name, row.Number, merges.Number, c.row, c.merges)
		}
	}
}
