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
	one := func(n int, state string) []basePR { return []basePR{{n, state}} }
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
		"two from one branch":                 {"a", []basePR{{6, "OPEN"}, {1, "OPEN"}}, nil, 1, Running, "after #1", false},
		"opened again":                        {"a", []basePR{{6, "OPEN"}, {1, "CLOSED"}}, nil, 6, Running, "after #6", false},
		"its base merged and stayed":          {"a", one(1, "MERGED"), nil, 0, Stuck, "retarget", false},
		"its base closed":                     {"a", one(1, "CLOSED"), nil, 0, Stuck, "retarget", false},
		"a branch with no pull request":       {"release-1", nil, nil, 0, WaitsForYou, "merge?", true},
		"a long-lived branch":                 {"develop", []basePR{{99, "OPEN"}, {80, "MERGED"}}, nil, 0, WaitsForYou, "merge?", true},
		"a long-lived branch, released":       {"develop", []basePR{{90, "MERGED"}, {80, "MERGED"}}, nil, 0, WaitsForYou, "merge?", true},
		"the default branch was not read":     {"a", nil, func(f *facts) { f.Trunk = "" }, 0, WaitsForYou, "merge?", false},
	} {
		f := open(nil)
		f.Head, f.Base, f.HeadOID, f.Fetched, f.Trunk, f.BasePRs = "b", c.base, "abc", now, "main", c.of
		if c.mod != nil {
			c.mod(&f)
		}
		tr := &Tracker{st: &store{PRs: map[string]*pr{"x": {Repo: "o/app", Number: 7, Facts: &f}}}}
		sh := tr.report(now.Add(time.Second)).Ships[0]
		if sh.After != c.after || sh.Kind != c.kind || sh.Word != c.word || (len(sh.Merge) > 0) != c.merge {
			t.Errorf("%s: after %d, %s %q, merge %v", name, sh.After, sh.Kind, sh.Word, sh.Merge)
		}
	}
}

// TestTheBaseIsRead: the poll asks what the base branch is, and reads it.
func TestTheBaseIsRead(t *testing.T) {
	if q := query("o", "app", []int{7}, true, false); !strings.Contains(q, "trunk:defaultBranchRef{name}") || !strings.Contains(q, "associatedPullRequests") {
		t.Fatal(q)
	}
	a, err := parseAnswer([]byte(`{"data":{"repository":{"trunk":{"name":"main"},"pr7":{"number":7,"state":"OPEN","baseRefName":"a","baseRef":{"associatedPullRequests":{"nodes":[{"number":1,"state":"OPEN"}]}}}}}}`), []int{7}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if n, state, known := a.PRs[7].baseOf(); n != 1 || state != "OPEN" || !known {
		t.Fatalf("base #%d %s, known %v", n, state, known)
	}
}
