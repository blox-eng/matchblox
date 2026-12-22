package ships

import (
	"testing"
	"time"
)

// TestAStackWaitsForItsBase: four pull requests, each built on the one
// before, all said that they wait for a merge. A merge of one would have put
// it in the branch below it.
func TestAStackWaitsForItsBase(t *testing.T) {
	add := func(st *store, n int, head, base string, mod func(*facts)) {
		f := open(mod)
		f.Head, f.Base, f.HeadOID, f.Fetched = head, base, "abc", now
		st.PRs[key("o/app", n)] = &pr{Repo: "o/app", Number: n, Facts: &f}
	}
	st := &store{PRs: map[string]*pr{}}
	add(st, 1, "a", "main", nil)
	add(st, 2, "b", "a", func(f *facts) { f.Checks = checks{} })
	add(st, 3, "c", "b", nil)
	add(st, 4, "d", "c", func(f *facts) { f.Mergeable = "CONFLICTING" })
	add(st, 5, "e", "release-1", nil)
	got := map[int]Ship{}
	for _, sh := range (&Tracker{st: st}).report(now.Add(time.Second)).Ships {
		got[sh.Number] = sh
	}
	for n, want := range map[int]struct {
		after int
		kind  string
		word  string
		merge bool
	}{1: {0, WaitsForYou, "merge?", true}, 2: {1, Running, "after #1", false}, 3: {2, Running, "after #2", false}, 4: {3, Stuck, "conflicts", false}, 5: {0, WaitsForYou, "merge?", true}} {
		sh := got[n]
		if sh.After != want.after || sh.Kind != want.kind || sh.Word != want.word || (len(sh.Merge) > 0) != want.merge {
			t.Errorf("#%d: after %d, %s %q, merge %v", n, sh.After, sh.Kind, sh.Word, sh.Merge)
		}
	}
	st.PRs[key("o/app", 1)].Facts.State = "MERGED"
	for _, sh := range (&Tracker{st: st}).report(now).Ships {
		if sh.Number == 2 && sh.After != 0 {
			t.Errorf("its base merged, and #2 still waits for #%d", sh.After)
		}
	}
}
