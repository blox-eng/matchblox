package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitscan"
)

// run is git in dir, as Load and its kin run it, without the GIT_ variables
// of a hook that may run the tests.
func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // a test's own repository
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	return cmd.Output()
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run(context.Background(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if err != nil {
		t.Fatalf("git %q: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repo is a repository on branch feat, one commit after main, with a bare
// origin that has seen nothing yet.
func repo(t *testing.T) string {
	t.Helper()
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", origin)
	write(t, dir, "a.go", "package a\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "feat")
	return dir
}

func TestBaseMovedIntact(t *testing.T) {
	cases := []struct {
		name     string
		recorded string
		setup    func(t *testing.T, dir string)
		against  string
		gone     bool
	}{
		{"recorded", "main", func(*testing.T, string) {}, "main", false},
		{"recorded is gone", "main", func(t *testing.T, dir string) {
			gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "main")
			gitIn(t, dir, "branch", "-D", "main")
		}, "origin/main", true},
		{"origin/HEAD", "", func(t *testing.T, dir string) {
			gitIn(t, dir, "update-ref", "refs/remotes/origin/trunk", "main")
			gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		}, "origin/trunk", false},
		{"main", "", func(*testing.T, string) {}, "main", false},
		{"master", "", func(t *testing.T, dir string) { gitIn(t, dir, "branch", "-m", "main", "master") }, "master", false},
		{"a recorded name git must not read", "-x..y", func(*testing.T, string) {}, "main", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := repo(t)
			want := gitIn(t, dir, "rev-parse", "main")
			c.setup(t, dir)
			git := func(args ...string) (string, error) {
				out, err := run(context.Background(), dir, args...)
				return string(out), err
			}
			against, sha, gone := Base(git, c.recorded)
			if against != c.against || sha != want || gone != c.gone {
				t.Fatalf("Base = %q %q %v, want %q %q %v", against, sha, gone, c.against, want, c.gone)
			}
		})
	}
	t.Run("no base", func(t *testing.T) {
		dir := t.TempDir()
		gitIn(t, dir, "init", "-q", "-b", "trunk")
		git := func(args ...string) (string, error) {
			out, err := run(context.Background(), dir, args...)
			return string(out), err
		}
		if against, sha, _ := Base(git, ""); against != "" || sha != "" {
			t.Fatalf("Base = %q %q, want none", against, sha)
		}
	})
}

func TestLoadCommitted(t *testing.T) {
	dir := repo(t)
	for i, subject := range []string{"one", "two", "three"} {
		write(t, dir, "b.go", "package a\n\nconst B = "+string(rune('1'+i))+"\n")
		gitIn(t, dir, "add", ".")
		gitIn(t, dir, "commit", "-q", "-m", subject)
	}
	write(t, dir, "a.go", "package a // not committed\n")
	write(t, dir, "b.go", "package a\n\nconst B = 3\nconst C = 4 // not committed\n")
	write(t, dir, "c.go", "package a\n")

	r, err := Load(context.Background(), run, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, c := range r.Commits {
		subjects = append(subjects, c.Subject)
		if c.Hash == "" {
			t.Errorf("commit %q has no hash", c.Subject)
		}
	}
	if !slices.Equal(subjects, []string{"one", "two", "three"}) {
		t.Fatalf("commits %q, want one two three in order", subjects)
	}
	if len(r.Files) != 1 || r.Files[0].New != "b.go" || r.Files[0].Status != "added" || r.Files[0].Added != 3 {
		t.Fatalf("files %+v, want only b.go added with 3 lines", r.Files)
	}
	if want := gitIn(t, dir, "rev-parse", "HEAD"); r.Head != want || r.Base != "main" {
		t.Fatalf("head %q base %q, want %q main", r.Head, r.Base, want)
	}
}

// TestLoadSetsBranch: a loaded review names the branch checked out, so its
// facts know where the push goes; a detached HEAD names none.
func TestLoadSetsBranch(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	write(t, dir, "b.go", "package a\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "one")

	r, err := Load(ctx, run, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if r.Branch != "feat" {
		t.Errorf("branch %q, want feat", r.Branch)
	}

	gitIn(t, dir, "checkout", "-q", "--detach")
	if r, err = Load(ctx, run, dir, "main"); err != nil {
		t.Fatal(err)
	}
	if r.Branch != "" {
		t.Errorf("detached: branch %q, want none", r.Branch)
	}
}

func TestRemoteHead(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	if got := RemoteHead(ctx, run, dir, "feat"); got != "" {
		t.Fatalf("before a push: %q, want none", got)
	}
	write(t, dir, "b.go", "package a\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "b")
	gitIn(t, dir, "push", "-q", "origin", "HEAD")
	pushed := gitIn(t, dir, "rev-parse", "HEAD")
	write(t, dir, "b.go", "package b\n")
	gitIn(t, dir, "commit", "-q", "-am", "after the push")
	if got := RemoteHead(ctx, run, dir, "feat"); got != pushed {
		t.Fatalf("after git push origin HEAD: %q, want %q", got, pushed)
	}

	t.Run("upstream of another name", func(t *testing.T) {
		gitIn(t, dir, "checkout", "-q", "-b", "local")
		gitIn(t, dir, "push", "-q", "origin", "HEAD:shared")
		gitIn(t, dir, "branch", "-q", "--set-upstream-to=origin/shared")
		want := gitIn(t, dir, "rev-parse", "HEAD")
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "later")
		if got := RemoteHead(ctx, run, dir, "local"); got != want {
			t.Fatalf("from @{upstream}: %q, want %q", got, want)
		}
	})
}

func TestRepoKey(t *testing.T) {
	ctx := context.Background()
	for _, url := range []string{"git@github.com:acme/shop.git", "https://github.com/acme/shop", "ssh://git@host:22/acme/shop.git"} {
		dir := repo(t)
		gitIn(t, dir, "remote", "set-url", "origin", url)
		if got := RepoKey(ctx, run, dir); got != "acme/shop" {
			t.Errorf("RepoKey(%s) = %q, want acme/shop", url, got)
		}
	}
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	if got := RepoKey(ctx, run, dir); got != "shop" {
		t.Errorf("no origin: %q, want the folder name shop", got)
	}
}

// A local remote's path has no owner: its key is the folder's name, never
// a "../o" the store refuses.
func TestRepoKeyLocalRemote(t *testing.T) {
	ctx := context.Background()
	for _, url := range []string{"../o.git", "/srv/git/o.git", "file:///srv/o.git"} {
		dir := repo(t)
		gitIn(t, dir, "remote", "set-url", "origin", url)
		if got := RepoKey(ctx, run, dir); got != "o" {
			t.Errorf("RepoKey(%s) = %q, want o", url, got)
		}
	}
}

func TestDefaultBranch(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	if got := DefaultBranch(ctx, run, dir); got != "main" {
		t.Fatalf("no origin/HEAD: %q, want main", got)
	}
	gitIn(t, dir, "update-ref", "refs/remotes/origin/trunk", "main")
	gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := DefaultBranch(ctx, run, dir); got != "trunk" {
		t.Fatalf("origin/HEAD at trunk: %q, want trunk", got)
	}
}

// A diff over MaxDiff is not read whole: the files come by their names and
// counts, each TooLarge, and the gate still sees every path.
func TestLoadBoundsTheDiff(t *testing.T) {
	dir := repo(t)
	write(t, dir, "a.go", "package a\n\nvar x = 1\n")
	write(t, dir, "b.go", "package a\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "two")
	defer func(n int) { MaxDiff = n }(MaxDiff)
	MaxDiff = 10
	for _, runner := range []struct {
		name string
		run  func(context.Context, string, ...string) ([]byte, error)
	}{
		{"long output", run},
		{"stopped runner", func(ctx context.Context, dir string, args ...string) ([]byte, error) {
			if slices.Contains(args, "--histogram") {
				return nil, gitscan.ErrTooLarge
			}
			return run(ctx, dir, args...)
		}},
	} {
		r, err := Load(context.Background(), runner.run, dir, "main")
		if err != nil {
			t.Fatalf("%s: %v", runner.name, err)
		}
		got := map[string]File{}
		for _, f := range r.Files {
			if !f.TooLarge || len(f.Hunks) != 0 {
				t.Errorf("%s: %s whole: %+v", runner.name, f.New, f)
			}
			got[f.New+"|"+f.Status] = f
		}
		if f, ok := got["a.go|modified"]; !ok || f.Added != 2 || f.Removed != 0 {
			t.Errorf("%s: a.go %+v of %v", runner.name, f, got)
		}
		if f, ok := got["b.go|added"]; !ok || f.Added != 1 || f.Old != "" {
			t.Errorf("%s: b.go %+v of %v", runner.name, f, got)
		}
		if len(r.Files) != 2 || len(r.Commits) != 1 || r.Head == "" {
			t.Errorf("%s: %+v", runner.name, r)
		}
	}
}
