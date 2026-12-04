package review

import (
	"reflect"
	"slices"
	"testing"
)

// rewound is a clone whose feat went to origin two commits after main and
// was then reset to main: its head changes no file and adds no commit.
func rewound(t *testing.T) (dir string, in JudgeInput) {
	t.Helper()
	dir = repo(t)
	origin := gitIn(t, dir, "remote", "get-url", "origin")
	gitIn(t, dir, "push", "-q", "origin", "main")
	write(t, dir, "b.go", "package a\n\nvar B = 1\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "b")
	write(t, dir, "c.go", "package a\n\nvar C = 1\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "c")
	gitIn(t, dir, "push", "-q", "origin", "feat")
	pushed := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "reset", "-q", "--hard", "main")
	main := gitIn(t, dir, "rev-parse", "main")
	store, err := Open(t.TempDir(), "acme/app", "feat")
	if err != nil {
		t.Fatal(err)
	}
	return dir, JudgeInput{SHA: main, Branch: "feat", Ref: "refs/heads/feat", RemoteSHA: pushed, Repo: "acme/app", Store: store,
		Remote: RemoteView{Name: "origin", URL: origin, DefaultBranch: "main", Heads: map[string]string{"main": main, "feat": pushed}}}
}

// A push that changes no file but takes commits off the remote still
// waits, as the pre-push hold decides it, and says what it drops.
func TestARewriteWithNoFileWaitsAndSaysWhatItDrops(t *testing.T) {
	dir, in := rewound(t)
	for _, stop := range []string{"sensitive", "careful", "every"} {
		in.Stop = stop
		j, err := Judge(t.Context(), run, dir, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(j.Review.Files) != 0 || len(j.Review.Commits) != 0 {
			t.Fatalf("at %s the head reads %d files and %d commits, want none", stop, len(j.Review.Files), len(j.Review.Commits))
		}
		want := Verdict{Waits: true, Why: []Reason{{"history", ""}}, Drops: 2}
		if !reflect.DeepEqual(j.Verdict, want) {
			t.Fatalf("at %s the verdict is %+v, want %+v", stop, j.Verdict, want)
		}
		sum := SummaryOf("api-fix", "%1", j.Review, j.Verdict, "waits")
		if sum.Note != "rewrites history · drops 2 commits" || sum.Drops != 2 {
			t.Fatalf("at %s the card says %q, drops %d", stop, sum.Note, sum.Drops)
		}
	}
}

// A head with nothing to read and no rewrite does not wait, at any stop.
func TestNothingToReadDoesNotWait(t *testing.T) {
	dir, in := rewound(t)
	in.RemoteSHA, in.Ref, in.Branch = "", "refs/heads/spare", "spare"
	delete(in.Remote.Heads, "feat")
	for _, stop := range []string{"sensitive", "careful", "every"} {
		in.Stop = stop
		j, err := Judge(t.Context(), run, dir, in)
		if err != nil {
			t.Fatal(err)
		}
		if j.Verdict.Waits {
			t.Fatalf("at %s a head with nothing to read waits: %+v", stop, j.Verdict)
		}
	}
	in.Ref, in.Branch, in.Stop = "refs/heads/main", "main", "careful" // the default branch meets its level
	want := Verdict{Waits: true, Why: []Reason{{"default-branch", ""}}}
	if j, err := Judge(t.Context(), run, dir, in); err != nil || !reflect.DeepEqual(j.Verdict, want) {
		t.Fatalf("a push of nothing to the default branch: %+v, %v, want %+v", j.Verdict, err, want)
	}
}

func TestGateNothingToReadWaitsOnlyForHistory(t *testing.T) {
	for _, stop := range []string{"sensitive", "careful", "every"} {
		if v := Decide(stop, Review{}, Facts{NoHistory: true}, nil); v.Waits {
			t.Errorf("at %s nothing to read waits: %+v", stop, v)
		}
		want := Verdict{Waits: true, Why: []Reason{{"history", ""}}, Drops: 4}
		if v := Decide(stop, Review{}, Facts{Rewrites: true, Drops: 4, NoHistory: true}, nil); !reflect.DeepEqual(v, want) {
			t.Errorf("at %s a rewrite of nothing: %+v, want %+v", stop, v, want)
		}
	}
	if v := Decide("off", Review{}, Facts{Rewrites: true, Drops: 4}, nil); v.Waits {
		t.Errorf("at off a rewrite waits: %+v", v)
	}
}

// Hostile: an old head that reads as an option ("--all", from a ref the
// agent named) is a revision to rev-list, never an option.
func TestDroppedReadsOldHeadsAsRevisions(t *testing.T) {
	var got []string
	git := func(args ...string) (string, error) { got = args; return "0", nil }
	dropped(git, "3f9a2c1", "--all", "9e8d7c6")
	end := slices.Index(got, "--end-of-options")
	if end < 0 || slices.Index(got, "--all") < end || slices.Contains(got, "--not") || got[len(got)-1] != "^3f9a2c1" {
		t.Fatalf("rev-list %q: want --end-of-options before every head, and ^3f9a2c1 for what sha has", got)
	}
}
