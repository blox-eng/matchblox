package review

import (
	"os"
	"path/filepath"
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

// A work branch reads as its pull request: every commit since main. An ok
// of its head covers it, and still covers a later push that changes only
// files the ok saw; a push that adds a file is read again. A pass covers
// as an ok does.
func TestReadyCoversTheBranchAgainstItsBase(t *testing.T) {
	dir := repo(t)
	origin := gitIn(t, dir, "remote", "get-url", "origin")
	main := gitIn(t, dir, "rev-parse", "main")
	commit := func(name, text string) string {
		write(t, dir, name, text)
		gitIn(t, dir, "add", ".")
		gitIn(t, dir, "commit", "-q", "-m", name)
		return gitIn(t, dir, "rev-parse", "HEAD")
	}
	commit("b.go", "package a\n\nvar B = 1\n")
	first := commit("c.go", "package a\n\nvar C = 1\n")
	store, err := Open(t.TempDir(), "acme/app", "feat")
	if err != nil {
		t.Fatal(err)
	}
	in := func(sha string) JudgeInput {
		return JudgeInput{SHA: sha, Branch: "feat", Ref: "refs/heads/feat", Repo: "acme/app", Store: store,
			Remote: RemoteView{Name: "origin", URL: origin, DefaultBranch: "main", Heads: map[string]string{"main": main}}}
	}
	j, err := Ready(t.Context(), run, dir, in(first))
	if err != nil || j.Done || len(j.Review.Commits) != 2 || len(j.Review.Files) != 2 {
		t.Fatalf("the branch reads %+v, %v: want 2 commits and 2 files, not done", j, err)
	}
	if err := store.Approve(first, "desk", Target{URL: origin, Ref: "refs/heads/feat"}); err != nil {
		t.Fatal(err)
	}
	same := commit("c.go", "package a\n\nvar C = 2\n")
	for _, sha := range []string{first, same} {
		if j, err := Ready(t.Context(), run, dir, in(sha)); err != nil || !j.Done {
			t.Fatalf("%s after the ok: %+v, %v, want done", sha[:7], j, err)
		}
	}
	added := commit("d.go", "package a\n")
	if j, err := Ready(t.Context(), run, dir, in(added)); err != nil || j.Done || len(j.Review.Files) != 3 {
		t.Fatalf("a new file after the ok: %+v, %v, want 3 files to read", j, err)
	}
	passed := in(added)
	passed.Passes = []string{added}
	if j, err := Ready(t.Context(), run, dir, passed); err != nil || !j.Done {
		t.Fatalf("a passed head: %+v, %v, want done", j, err)
	}
	if err := store.Approve(added, "desk", Target{URL: origin, Ref: "refs/heads/other"}); err != nil {
		t.Fatal(err)
	}
	if j, err := Ready(t.Context(), run, dir, in(added)); err != nil || j.Done {
		t.Fatalf("an ok of another branch covers feat: %+v, %v", j, err)
	}
}

// Hostile: the owner's ok of a head over one base does not settle the same
// head measured over another: the agent cannot pick the base it is read
// from. On the default branch an ok with no base counts only when it
// predates bases: one the upgrade signed. A work branch's still counts.
func TestAnOkBindsTheBaseItWasGivenOver(t *testing.T) {
	dir := repo(t)
	origin := gitIn(t, dir, "remote", "get-url", "origin")
	base := gitIn(t, dir, "rev-parse", "main")
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".github/workflows/x.yml", "on: push\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "ci")
	head := gitIn(t, dir, "rev-parse", "HEAD")
	store, err := Open(t.TempDir(), "acme/app", "main")
	if err != nil {
		t.Fatal(err)
	}
	in := JudgeInput{SHA: head, Branch: "main", Ref: "refs/heads/main", RemoteSHA: base, Repo: "acme/app", Store: store, Stop: "sensitive",
		Remote: RemoteView{Name: "origin", URL: origin, DefaultBranch: "main", Heads: map[string]string{"main": base}}}
	for _, c := range []struct {
		over        string
		done, ready bool
	}{{head, false, false}, {base, true, true}, {"", false, true}} {
		if err := store.Approve(head, "desk", Target{URL: origin, Ref: in.Ref, Over: base, Base: c.over}); err != nil {
			t.Fatal(err)
		}
		j, err := Judge(t.Context(), run, dir, in)
		if err != nil || j.Done != c.done {
			t.Fatalf("an ok over base %.7q: done %v, %v, want done %v", c.over, j.Done, err, c.done)
		}
		ready := in
		ready.Ref, ready.Branch, ready.RemoteSHA = "refs/heads/feat", "feat", head
		if err := store.Approve(head, "desk", Target{URL: origin, Ref: ready.Ref, Over: head, Base: c.over}); err != nil {
			t.Fatal(err)
		}
		if j, err := Ready(t.Context(), run, dir, ready); err != nil || j.Done != c.ready {
			t.Fatalf("a ready line's ok over base %.7q: done %v, %v, want done %v", c.over, j.Done, err, c.ready)
		}
	}
	if err := store.Approve(head, "desk", Target{URL: origin, Ref: in.Ref, Over: base}); err != nil {
		t.Fatal(err)
	}
	records, err := OpenRecords(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.sealAll(records); err != nil {
		t.Fatal(err)
	}
	if j, err := Judge(t.Context(), run, dir, in); err != nil || !j.Done {
		t.Fatalf("an ok the upgrade signed, with no base: done %v, %v, want done", j.Done, err)
	}
}
