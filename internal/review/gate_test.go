package review

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"testing"

	"github.com/blox-eng/matchblox/internal/config"
)

func changed(path string, added, removed int) File {
	return File{Old: path, New: path, Status: "modified", Added: added, Removed: removed}
}

func deleted(path string) File {
	return File{Old: path, Status: "deleted", Removed: 1}
}

func renamed(old, new string) File {
	return File{Old: old, New: new, Status: "renamed"}
}

func TestGateTable(t *testing.T) {
	surfaces := config.Review{}.SurfacesOrDefault()
	one := Review{Files: []File{changed("a.go", 1, 0)}}
	cases := []struct {
		name  string
		stop  string
		r     Review
		f     Facts
		waits bool
		why   []Reason
	}{
		{"ci at sensitive", "sensitive", Review{Files: []File{changed(".github/workflows/test.yml", 1, 1)}}, Facts{}, true, []Reason{{"ci", ".github/workflows/test.yml"}}},
		{"ci at off", "off", Review{Files: []File{changed(".github/workflows/test.yml", 1, 1)}}, Facts{}, false, nil},
		{"lockfile at any depth", "sensitive", Review{Files: []File{changed("web/package-lock.json", 5, 5)}}, Facts{}, true, []Reason{{"lockfiles", "web/package-lock.json"}}},
		{"auth at the root", "sensitive", Review{Files: []File{changed("auth/token.go", 2, 0)}}, Facts{}, true, []Reason{{"auth", "auth/token.go"}}},
		{"session folder", "sensitive", Review{Files: []File{changed("src/session/store.go", 2, 0)}}, Facts{}, true, []Reason{{"auth", "src/session/store.go"}}},
		{"secrets folder", "sensitive", Review{Files: []File{changed("config/secrets/prod.yaml", 2, 0)}}, Facts{}, true, []Reason{{"secrets", "config/secrets/prod.yaml"}}},
		{"deleted _test file", "sensitive", Review{Files: []File{deleted("limits/sources_test.go")}}, Facts{}, true, []Reason{{"tests", "limits/sources_test.go"}}},
		{"deleted file in test folder", "sensitive", Review{Files: []File{deleted("foo/test/x.js")}}, Facts{}, true, []Reason{{"tests", "foo/test/x.js"}}},
		{"deleted testing.go is no test", "sensitive", Review{Files: []File{deleted("src/testing.go")}}, Facts{}, false, nil},
		{"test renamed out of the suite", "sensitive", Review{Files: []File{renamed("x_test.go", "x_disabled.go")}}, Facts{}, true, []Reason{{"tests", "x_test.go"}}},
		{"test renamed to a test", "sensitive", Review{Files: []File{renamed("a_test.go", "b_test.go")}}, Facts{}, false, nil},
		{"rewrites at sensitive", "sensitive", one, Facts{Rewrites: true}, true, []Reason{{"history", ""}}},
		{"rewrites at off", "off", one, Facts{Rewrites: true}, false, nil},
		{"301 lines at careful", "careful", Review{Files: []File{changed("big.go", 200, 101)}}, Facts{}, true, []Reason{{"size", ""}}},
		{"301 lines at sensitive", "sensitive", Review{Files: []File{changed("big.go", 200, 101)}}, Facts{}, false, nil},
		{"300 lines at careful", "careful", Review{Files: []File{changed("big.go", 200, 100)}}, Facts{}, false, nil},
		{"commented path at careful", "careful", one, Facts{Commented: []string{"a.go"}}, true, []Reason{{"yours", "a.go"}}},
		{"commented path at sensitive", "sensitive", one, Facts{Commented: []string{"a.go"}}, false, nil},
		{"default branch at careful", "careful", one, Facts{ToDefault: true}, true, []Reason{{"default-branch", ""}}},
		{"default branch at sensitive", "sensitive", one, Facts{ToDefault: true}, false, nil},
		{"one line at every", "every", one, Facts{}, true, []Reason{{"every", ""}}},
		{"one line at careful", "careful", one, Facts{}, false, nil},
		{"ci at careful", "careful", Review{Files: []File{changed(".github/workflows/test.yml", 1, 1)}}, Facts{}, true, []Reason{{"ci", ".github/workflows/test.yml"}}},
		{"deleted test at careful", "careful", Review{Files: []File{deleted("x_test.go")}}, Facts{}, true, []Reason{{"tests", "x_test.go"}}},
		{"rewrites at careful", "careful", one, Facts{Rewrites: true}, true, []Reason{{"history", ""}}},
		{"deleted test at off", "off", Review{Files: []File{deleted("x_test.go")}}, Facts{}, false, nil},
		{"commented path at off", "off", one, Facts{Commented: []string{"a.go"}}, false, nil},
		{"301 lines at off", "off", Review{Files: []File{changed("big.go", 200, 101)}}, Facts{}, false, nil},
		{"default branch at off", "off", one, Facts{ToDefault: true}, false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := Decide(c.stop, c.r, c.f, surfaces)
			if v.Waits != c.waits || !reflect.DeepEqual(v.Why, c.why) {
				t.Errorf("Decide = %+v, want waits %v why %+v", v, c.waits, c.why)
			}
		})
	}
}

func TestGateWhyIsLowerCase(t *testing.T) {
	surfaces := config.Review{}.SurfacesOrDefault()
	var files []File
	for _, p := range []string{"auth/a.go", "billing/b.go", "upload/c.go", "webhooks/d.go", ".env", ".github/workflows/x.yml",
		"AGENTS.md", "users/e.go", "migrations/1.sql", "go.sum", "big.go"} {
		files = append(files, changed(p, 30, 0))
	}
	files = append(files, deleted("x_test.go"))
	v := Decide("every", Review{Files: files}, Facts{Rewrites: true, ToDefault: true, Commented: []string{"big.go"}}, surfaces)
	lower := regexp.MustCompile(`^[a-z-]+$`)
	labels := map[string]bool{}
	for _, r := range v.Why {
		labels[r.Label] = true
		if !lower.MatchString(r.Label) {
			t.Errorf("label %q is not lower case", r.Label)
		}
	}
	for _, want := range []string{"auth", "money", "uploads", "webhooks", "secrets", "ci", "agent-tools", "personal-data", "migrations", "lockfiles", "tests", "history", "yours", "size", "default-branch"} {
		if !labels[want] {
			t.Errorf("no %q in %+v", want, v.Why)
		}
	}
}

func TestFactsFromRemote(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	gitIn(t, dir, "push", "-q", "origin", "main")
	gitIn(t, dir, "remote", "set-head", "origin", "main")
	write(t, dir, "b.go", "package a\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "one")
	gitIn(t, dir, "push", "-q", "origin", "feat")

	head := gitIn(t, dir, "rev-parse", "HEAD")
	history := []Entry{
		{Kind: "send", Files: []string{"old.go"}},
		{Kind: "send", Files: []string{"one.go"}},
		{Kind: "ok"},
		{Kind: "send", Files: []string{"three.go"}},
		{Kind: "send", Files: []string{"four.go"}},
		{Kind: "send", Files: []string{"five.go", "one.go"}},
	}
	f := FactsFor(ctx, run, dir, Review{Branch: "feat", Head: head}, history)
	if f.Rewrites || f.ToDefault {
		t.Errorf("a fast-forward of feat: %+v", f)
	}
	if want := []string{"one.go", "three.go", "four.go", "five.go"}; !reflect.DeepEqual(f.Commented, want) {
		t.Errorf("Commented = %q, want %q", f.Commented, want)
	}

	gitIn(t, dir, "commit", "-q", "--amend", "-m", "one, again")
	head = gitIn(t, dir, "rev-parse", "HEAD")
	if f := FactsFor(ctx, run, dir, Review{Branch: "feat", Head: head}, nil); !f.Rewrites {
		t.Errorf("an amended pushed commit: %+v, want Rewrites", f)
	}

	main := gitIn(t, dir, "rev-parse", "main")
	if f := FactsFor(ctx, run, dir, Review{Branch: "main", Head: main}, nil); !f.ToDefault || f.Rewrites {
		t.Errorf("main: %+v, want ToDefault", f)
	}
}

// TestFactsUnknownRewrite: when origin has the branch but git cannot count
// what the push drops, the push counts as a rewrite.
func TestFactsUnknownRewrite(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	gitIn(t, dir, "push", "-q", "origin", "feat")
	head := gitIn(t, dir, "rev-parse", "HEAD")
	for name, answer := range map[string]func() ([]byte, error){
		"fails":     func() ([]byte, error) { return nil, errors.New("rev-list failed") },
		"no number": func() ([]byte, error) { return []byte("?\n"), nil },
	} {
		failing := func(ctx context.Context, dir string, args ...string) ([]byte, error) {
			if args[0] == "rev-list" {
				return answer()
			}
			return run(ctx, dir, args...)
		}
		if f := FactsFor(ctx, failing, dir, Review{Branch: "feat", Head: head}, nil); !f.Rewrites {
			t.Errorf("rev-list %s: %+v, want Rewrites", name, f)
		}
	}
}

// A push to the default branch with nothing to read still meets its stop:
// at careful and every it waits for going to the default branch.
func TestNothingToReadOnTheDefaultBranchStillMeetsItsLevel(t *testing.T) {
	for stop, want := range map[string]Verdict{
		"sensitive": {},
		"careful":   {Waits: true, Why: []Reason{{"default-branch", ""}}},
		"every":     {Waits: true, Why: []Reason{{"default-branch", ""}}},
	} {
		if got := Decide(stop, Review{}, Facts{ToDefault: true}, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("at %s: %+v, want %+v", stop, got, want)
		}
	}
}
