package ships

import (
	"testing"
	"time"
)

// reported is f as the tracker reports it a second after it was read, with
// what mod changes of the tracker.
func reported(f facts, number int, mod func(*Tracker)) Ship {
	f.Fetched, f.Trunk = now, "main"
	tr := &Tracker{st: &store{PRs: map[string]*pr{"x": {Repo: "o/app", Number: number, Facts: &f}}}}
	if mod != nil {
		mod(tr)
	}
	return tr.report(now.Add(time.Second)).Ships[0]
}

func mergeable(f *facts) { f.HeadOID = "abc" }

func behind(f *facts) { f.HeadOID, f.MergeState = "abc", "BEHIND" }

func inChecks(f *facts) { f.Checks.Completed = f.Checks.Total - 1 }

func TestNextIsTheOneThatMerges(t *testing.T) {
	ready := func(n int) Ship { return reported(open(mergeable), n, nil) }
	old := reported(open(mergeable), 214, func(tr *Tracker) { tr.failed = map[string]string{"o/app": "a timeout"} })
	late := reported(open(behind), 219, nil)
	runs := reported(open(inChecks), 205, nil)
	lateRuns := reported(open(func(f *facts) { behind(f); inChecks(f) }), 204, nil)
	draft := reported(open(func(f *facts) { f.Draft = true }), 9, nil)
	above := Ship{Repo: "o/app", Number: 7, Kind: Running, Stage: StageGreen, Word: "after #4", After: 4}
	live := Ship{Repo: "o/app", Number: 1, Kind: Done, Stage: StageLive}
	deploys := Ship{Repo: "o/app", Number: 2, Kind: Running, Stage: StageMerged}
	for name, c := range map[string]struct {
		all  []Ship
		want int
	}{
		"the one that can merge":              {[]Ship{late, ready(214), runs}, 214},
		"then the one that is only behind":    {[]Ship{runs, late}, 219},
		"then the one whose checks run":       {[]Ship{draft, runs}, 205},
		"behind with checks that run is that": {[]Ship{runs, lateRuns, draft}, 204},
		"two alike: the lower number":         {[]Ship{ready(300), ready(214)}, 214},
		"an old reading keeps its rank":       {[]Ship{late, old}, 214},
		"any other, by number":                {[]Ship{draft, above}, 7},
		"none is open":                        {[]Ship{live, deploys}, 0},
		"no ship":                             {nil, 0},
	} {
		got, ok := Next(c.all)
		if got.Number != c.want || ok != (c.want != 0) {
			t.Errorf("%s: #%d %v, want #%d", name, got.Number, ok, c.want)
		}
	}
	if Ready(draft) || Ready(above) || Ready(late) || !Ready(ready(214)) || !Ready(old) {
		t.Error("only one that can merge is ready")
	}
}

// TestAnOldReadingKeepsItsState: a merge is offered on a fresh reading
// only, but what was read stays, with its time.
func TestAnOldReadingKeepsItsState(t *testing.T) {
	for name, mod := range map[string]func(*Tracker){
		"a failed poll":   func(tr *Tracker) { tr.failed = map[string]string{"o/app": "a timeout"} },
		"a pause":         func(tr *Tracker) { tr.st.Paused = now.Add(time.Hour) },
		"no gh":           func(tr *Tracker) { tr.reason = "gh not signed in" },
		"three polls ago": func(tr *Tracker) { tr.st.PRs["x"].Facts.Fetched = now.Add(-3 * PollEvery) },
	} {
		sh := reported(open(mergeable), 214, mod)
		if !sh.CanMerge || len(sh.Merge) > 0 || sh.Old.IsZero() || sh.Head != "abc" {
			t.Errorf("%s: can %v, merge %v, old %v, head %q", name, sh.CanMerge, sh.Merge, sh.Old, sh.Head)
		}
	}
	if sh := reported(open(mergeable), 214, nil); !sh.CanMerge || !sh.Old.IsZero() || len(sh.Merge) == 0 {
		t.Errorf("a fresh reading: can %v, old %v, merge %v", sh.CanMerge, sh.Old, sh.Merge)
	}
}

func TestOnlyBehind(t *testing.T) {
	for name, c := range map[string]struct {
		mod  func(*facts)
		want bool
	}{
		"green":             {nil, true},
		"no checks":         {func(f *facts) { f.Checks = checks{} }, true},
		"a draft":           {func(f *facts) { f.Draft = true }, false},
		"review missing":    {func(f *facts) { f.Review = "REVIEW_REQUIRED" }, false},
		"changes requested": {func(f *facts) { f.Review = "CHANGES_REQUESTED" }, false},
		"a check runs":      {inChecks, false},
		"a check failed":    {func(f *facts) { f.Checks.Failed = 1 }, false},
		"another base":      {func(f *facts) { f.Base = "a" }, false},
	} {
		sh := reported(open(func(f *facts) {
			behind(f)
			if c.mod != nil {
				c.mod(f)
			}
		}), 219, nil)
		if sh.OnlyBehind != c.want {
			t.Errorf("%s: only behind %v (%s)", name, sh.OnlyBehind, sh.Word)
		}
	}
	if sh := reported(open(mergeable), 219, nil); sh.OnlyBehind {
		t.Error("one that can merge is not behind")
	}
}

// TestChangesRequested: the word can be another one, as behind comes first.
func TestChangesRequested(t *testing.T) {
	sh := reported(open(func(f *facts) { behind(f); f.Review = "CHANGES_REQUESTED" }), 219, nil)
	if !sh.Changes || sh.Word != "behind" {
		t.Errorf("changes %v, word %q", sh.Changes, sh.Word)
	}
}

func TestBuiltOn(t *testing.T) {
	base := Ship{Repo: "o/app", Number: 214}
	all := []Ship{base, {Repo: "o/app", Number: 230, After: 214}, {Repo: "O/App", Number: 219, After: 214}, {Repo: "o/web", Number: 215, After: 214}}
	if n := BuiltOn(all, base); n != 219 {
		t.Errorf("built on #214: #%d", n)
	}
	if n := BuiltOn(all, all[1]); n != 0 {
		t.Errorf("built on #230: #%d", n)
	}
}

// TestNextIsNoSlice: checks that run on a slice of a stack do not put it
// before the one that merges into the default branch.
func TestNextIsNoSlice(t *testing.T) {
	low := reported(open(func(f *facts) { f.HeadOID, f.Review = "abc", "REVIEW_REQUIRED" }), 214, nil)
	slice := reported(open(func(f *facts) { inChecks(f); f.Base = "feat/low" }), 215, nil)
	if got, _ := Next([]Ship{slice, low}); got.Number != 214 {
		t.Errorf("next is #%d %s", got.Number, got.Word)
	}
}
