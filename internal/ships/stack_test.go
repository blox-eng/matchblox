package ships

import (
	"strings"
	"testing"
	"time"
)

// TestAStackWaitsForItsBase: four pull requests, each built on the one
// before, all said that they wait for a merge. A merge of one would have put
// it in the branch below it, and never in the default one.
func TestAStackWaitsForItsBase(t *testing.T) {
	one := func(n int, state string) []basePR { return []basePR{{Number: n, State: state}} }
	for name, c := range map[string]struct {
		base  string
		of    []basePR
		mod   func(*facts)
		after int
		kind  string
		word  string
		merge bool
	}{
		"into the default branch":             {"main", nil, nil, 0, WaitsForYou, "merge?", true},
		"the default branch has a release PR": {"main", one(99, "OPEN"), nil, 0, WaitsForYou, "merge?", true},
		"on an open one":                      {"a", one(1, "OPEN"), nil, 1, Running, "after #1", false},
		"on an open one, with no checks":      {"a", one(1, "OPEN"), func(f *facts) { f.Checks = checks{} }, 1, Running, "after #1", false},
		"on an open one, in conflict":         {"a", one(1, "OPEN"), func(f *facts) { f.Mergeable = "CONFLICTING" }, 1, Stuck, "conflicts", false},
		"two from one branch":                 {"a", []basePR{{Number: 6, State: "OPEN"}, {Number: 1, State: "OPEN"}}, nil, 1, Running, "after #1", false},
		"opened again":                        {"a", []basePR{{Number: 6, State: "OPEN"}, {Number: 1, State: "CLOSED"}}, nil, 6, Running, "after #6", false},
		"its base merged and stayed":          {"a", one(1, "MERGED"), nil, 0, Stuck, "retarget", false},
		"its base closed":                     {"a", one(1, "CLOSED"), nil, 0, Stuck, "retarget", false},
		"a slice pushed with no pull request": {"a", nil, nil, 0, Running, "other base", false},
		"a slice used twice":                  {"a", []basePR{{Number: 9, State: "OPEN"}, {Number: 1, State: "MERGED"}}, nil, 9, Running, "after #9", false},
		"a slice merged twice":                {"a", []basePR{{Number: 9, State: "MERGED"}, {Number: 1, State: "MERGED"}}, nil, 0, Stuck, "retarget", false},
		"a branch the config names":           {"develop", []basePR{{Number: 99, State: "OPEN"}, {Number: 80, State: "MERGED"}}, nil, 0, WaitsForYou, "merge?", true},
		"the default branch was not read":     {"a", nil, func(f *facts) { f.Trunk = "" }, 0, Running, "checking", false},
		"main, and the default was not read":  {"main", nil, func(f *facts) { f.Trunk = "" }, 0, Running, "checking", false},
		"main, and the default is develop":    {"main", nil, func(f *facts) { f.Trunk = "trunk" }, 0, Running, "other base", false},
		"an old reading":                      {"a", one(1, "OPEN"), func(f *facts) { f.Fetched = now.Add(-6 * time.Minute) }, 1, Unknown, "after #1", false},
	} {
		f := open(nil)
		f.Head, f.Base, f.HeadOID, f.Fetched, f.Trunk, f.BasePRs = "b", c.base, "abc", now, "main", c.of
		if c.mod != nil {
			c.mod(&f)
		}
		tr := &Tracker{Targets: map[string][]string{"O/App": {"develop"}}, st: &store{PRs: map[string]*pr{"x": {Repo: "o/app", Number: 7, Facts: &f}}}}
		sh := tr.report(now.Add(time.Second)).Ships[0]
		if sh.After != c.after || sh.Kind != c.kind || sh.Word != c.word || (len(sh.Merge) > 0) != c.merge {
			t.Errorf("%s: after %d, %s %q, merge %v", name, sh.After, sh.Kind, sh.Word, sh.Merge)
		}
	}
}

// TestTheBaseIsRead: the poll asks what the base branch is, and reads it.
func TestTheBaseIsRead(t *testing.T) {
	if q := query("o", "app", []int{7}, nil, true, false); !strings.Contains(q, "trunk:defaultBranchRef{name}") || !strings.Contains(q, "associatedPullRequests") {
		t.Fatal(q)
	}
	read := func(baseRef string) facts {
		t.Helper()
		a, err := parseAnswer([]byte(`{"data":{"repository":{"trunk":{"name":"main"},"pr7":{"number":7,"url":"https://github.com/o/app/pull/7","state":"OPEN","baseRefName":"a","baseRef":`+baseRef+`}}}}`), []int{7}, false, now)
		if err != nil {
			t.Fatal(err)
		}
		return *a.PRs[7]
	}
	f := read(`{"associatedPullRequests":{"nodes":[{"number":3,"state":"MERGED","baseRepository":{"nameWithOwner":"fork/app"}},{"number":1,"state":"OPEN","baseRepository":{"nameWithOwner":"O/app"}}]}}`)
	if f.Trunk != "main" || len(f.BasePRs) != 1 || f.BasePRs[0].Number != 1 {
		t.Fatalf("read %+v, want #1 of this repository alone", f)
	}
	for _, partial := range []string{`null`, `{"associatedPullRequests":null}`} { // a branch that is gone, or an error on it
		sh := Ship{Number: 7, Kind: WaitsForYou, Merge: []string{"gh"}}
		if sh.stackOn(read(partial), nil); sh.Merge != nil || sh.Kind == WaitsForYou {
			t.Errorf("%s: %s %q, merge %v", partial, sh.Kind, sh.Word, sh.Merge)
		}
	}
}
