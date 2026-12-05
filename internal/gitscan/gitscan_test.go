package gitscan

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepo builds a main checkout one commit behind origin/main, with four
// linked worktrees: merged+clean, merged+untracked file, merged+in use, and
// an open branch a session works in.
func newRepo(t *testing.T) (root, repo string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root, _ = filepath.EvalSymlinks(t.TempDir())
	repo = filepath.Join(root, "app")
	run(t, root, "init", "-q", "-b", "main", repo)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644)
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "a")
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "b")
	run(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	run(t, repo, "reset", "-q", "--hard", "HEAD~1")
	for _, b := range []string{"done", "untracked", "busy", "open"} {
		run(t, repo, "worktree", "add", "-q", "-b", b, filepath.Join(root, "wt", b))
	}
	os.WriteFile(filepath.Join(root, "wt", "untracked", "new.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "wt", "open", "a.txt"), []byte("changed"), 0o644)
	return root, repo
}

func TestScan(t *testing.T) {
	root, repo := newRepo(t)
	merged := func(context.Context, string) map[string]bool {
		return map[string]bool{"done": true, "untracked": true, "busy": true}
	}
	in := Input{
		SessionCwds: []string{filepath.Join(root, "wt", "open", "sub"), repo},
		ProcessCwds: []string{filepath.Join(root, "wt", "busy")},
	}
	os.MkdirAll(filepath.Join(root, "wt", "open", "sub"), 0o755)
	rep := Scan(context.Background(), in, gitread.Run, merged)
	if len(rep.Errors) > 0 || len(rep.Repos) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	r := rep.Repos[0]
	if r.Path != repo || r.Behind != 1 || len(r.Worktrees) != 5 {
		t.Fatalf("repo = %+v", r)
	}
	got := map[string]Worktree{}
	for _, wt := range r.Worktrees {
		got[filepath.Base(wt.Path)] = wt
	}
	if wt := got["done"]; !wt.Safe || wt.Dirty != 0 || strings.Join(wt.Remove, " ") != "git -c core.hooksPath=/dev/null -c core.fsmonitor=false -C "+repo+" worktree remove "+wt.Path {
		t.Errorf("done = %+v", wt)
	}
	if wt := got["untracked"]; wt.Safe || wt.Dirty != 1 {
		t.Errorf("an untracked file must block removal: %+v", wt)
	}
	if wt := got["busy"]; wt.Safe || !wt.InUse {
		t.Errorf("a process inside must block removal: %+v", wt)
	}
	if wt := got["open"]; wt.Safe || wt.Merged || wt.Sessions != 1 || wt.Dirty != 1 {
		t.Errorf("open = %+v", wt)
	}
	if wt := got["app"]; wt.Sessions != 1 || wt.Dirty != 0 || wt.Branch != "main" {
		t.Errorf("main checkout = %+v", wt)
	}
}

func TestScanFallsBackToGitMerged(t *testing.T) {
	root, repo := newRepo(t)
	// No PR data: only branches git itself sees merged count. All four
	// branches point at main's commit, which origin/main contains.
	rep := Scan(context.Background(), Input{SessionCwds: []string{repo}}, gitread.Run, func(context.Context, string) map[string]bool { return nil })
	n := 0
	for _, wt := range rep.Repos[0].Worktrees {
		if wt.Merged {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("want 4 merged by git, got %d (%s)", n, root)
	}
}

func TestToplevelAndMainCheckout(t *testing.T) {
	root, repo := newRepo(t)
	wt := filepath.Join(root, "wt", "open")
	os.MkdirAll(filepath.Join(wt, "deep", "er"), 0o755)
	if got := Toplevel(filepath.Join(wt, "deep", "er")); got != wt {
		t.Fatalf("toplevel = %q", got)
	}
	if got := mainCheckout(wt); got != repo {
		t.Fatalf("main checkout = %q", got)
	}
	if got := Toplevel(root); got != "" {
		t.Fatalf("no repo above %s, got %q", root, got)
	}
}

func TestScannerCachesIdleWorktrees(t *testing.T) {
	root, repo := newRepo(t)
	calls := map[string]int{}
	counting := func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "status" {
			calls[filepath.Base(dir)]++
		}
		return gitread.Run(ctx, dir, args...)
	}
	merged := func(context.Context, string) map[string]bool { return map[string]bool{"done": true} }
	s := &Scanner{Git: counting, Merged: merged, RecheckIdle: 30 * time.Minute}
	in := Input{SessionCwds: []string{filepath.Join(root, "wt", "open")}}
	s.Scan(context.Background(), in)
	s.Scan(context.Background(), in)
	if calls["open"] != 2 || calls["app"] != 2 {
		t.Errorf("checkouts in use must be counted every scan: %v", calls)
	}
	if calls["done"] != 1 {
		t.Errorf("a merged idle worktree must come from the cache: %v (%s)", calls, repo)
	}
}

func TestScanFindsTheRemotesDefaultBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(root, "app")
	run(t, root, "init", "-q", "-b", "trunk", repo)
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "a")
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "b")
	run(t, repo, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	run(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	run(t, repo, "reset", "-q", "--hard", "HEAD~1")
	run(t, repo, "worktree", "add", "-q", "-b", "done", filepath.Join(root, "wt", "done"))

	rep := Scan(context.Background(), Input{SessionCwds: []string{repo}}, gitread.Run, func(context.Context, string) map[string]bool { return nil })
	r := rep.Repos[0]
	if r.Main != "trunk" || r.Behind != 1 {
		t.Fatalf("want trunk 1 behind, got %s %d behind", r.Main, r.Behind)
	}
	if wt := r.Worktrees[1]; !wt.Merged {
		t.Fatalf("a branch merged into trunk must count as merged: %+v", wt)
	}
}

// TestAnOpenPullRequestIsOnItsWorktree: the open PR of a branch shows on
// the worktree that has the branch checked out; the main checkout never
// takes one.
func TestAnOpenPullRequestIsOnItsWorktree(t *testing.T) {
	root, repo := newRepo(t)
	s := &Scanner{Git: gitread.Run, Open: func(context.Context, string) map[string]PR {
		return map[string]PR{"open": {Number: 42, Title: "Add the cache", URL: "https://example.com/pr/42"}, "main": {Number: 7}}
	}}
	rep := s.Scan(context.Background(), Input{SessionCwds: []string{filepath.Join(root, "wt", "open"), repo}})
	for _, wt := range rep.Repos[0].Worktrees {
		switch filepath.Base(wt.Path) {
		case "open":
			if wt.PR == nil || wt.PR.Number != 42 || wt.PR.Title != "Add the cache" {
				t.Errorf("open: PR %+v", wt.PR)
			}
		default:
			if wt.PR != nil {
				t.Errorf("%s: PR %+v, want none", filepath.Base(wt.Path), wt.PR)
			}
		}
	}
}

// TestParseOpenSkipsForksAndControlKeys: a fork's branch can share a name
// with ours, and a title is not trusted.
func TestParseOpenSkipsForksAndControlKeys(t *testing.T) {
	out := `[{"number":42,"title":"Add\u001b]52;c;eA==\u0007 cache","url":"u","isDraft":true,"headRefName":"feat","isCrossRepository":false},
	{"number":9,"title":"x","url":"v","isDraft":false,"headRefName":"main","isCrossRepository":true}]`
	got := parseOpen([]byte(out))
	if len(got) != 1 || got["feat"].Number != 42 || !got["feat"].Draft || got["feat"].Title != "Add]52;c;eA== cache" {
		t.Fatalf("got %+v", got)
	}
}

// TestThePrimaryCheckoutOnABranchShowsItsPR: many builders never use
// worktrees; an agent in the main checkout on a feature branch has a PR
// too. The PR list is asked for once per repository per mergedEvery, and
// not at all when every checkout is on the default branch.
func TestThePrimaryCheckoutOnABranchShowsItsPR(t *testing.T) {
	root, repo := newRepo(t)
	run(t, repo, "checkout", "-q", "-b", "feat")
	asked := 0
	s := &Scanner{Git: gitread.Run, Open: func(context.Context, string) map[string]PR {
		asked++
		return map[string]PR{"feat": {Number: 42}}
	}}
	in := Input{SessionCwds: []string{repo}}
	rep := s.Scan(context.Background(), in)
	if wt := rep.Repos[0].Worktrees[0]; wt.PR == nil || wt.PR.Number != 42 {
		t.Fatalf("main checkout on feat: PR %+v", wt.PR)
	}
	s.Scan(context.Background(), in)
	if asked != 1 {
		t.Fatalf("the PR list was asked for %d times in two scans, want 1", asked)
	}
	_ = root
}

func TestReportResolvesConfigRepos(t *testing.T) {
	root, repo := newRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	cfg := filepath.Join(link, "app")
	merged := func(context.Context, string) map[string]bool { return nil }

	rep := Scan(context.Background(), Input{Extra: []string{cfg}}, gitread.Run, merged)
	if len(rep.Watching) != 1 || rep.Watching[0] != repo {
		t.Fatalf("watching = %v, want [%s]", rep.Watching, repo)
	}
	rep = Scan(context.Background(), Input{SessionCwds: []string{repo}, Extra: []string{cfg}}, gitread.Run, merged)
	if len(rep.Watching) != 1 || rep.Watching[0] != repo {
		t.Fatalf("watching with a session = %v, want [%s]", rep.Watching, repo)
	}
}

func TestRepoOfFindsTheWorktreesRepo(t *testing.T) {
	r := &Report{Repos: []Repo{{Path: "/r", Worktrees: []Worktree{{Path: "/r-wt"}}}}}
	repo, wt, ok := RepoOf(r, "/r-wt/internal")
	if !ok || repo != "/r" || wt != "/r-wt" {
		t.Fatalf("worktree session: got (%q, %q, %v), want (/r, /r-wt, true)", repo, wt, ok)
	}
	if _, _, ok := RepoOf(r, "/rx"); ok {
		t.Fatal("/rx is not inside /r: a prefix without a slash is no parent")
	}
	if _, _, ok := RepoOf(nil, "/r"); ok {
		t.Fatal("a nil report finds no repo")
	}
}

func TestRepoOfTheRepoItselfIsItsWorktree(t *testing.T) {
	r := &Report{Repos: []Repo{{Path: "/r"}}}
	repo, wt, ok := RepoOf(r, "/r")
	if !ok || repo != "/r" || wt != "/r" {
		t.Fatalf("repo path: got (%q, %q, %v), want (/r, /r, true)", repo, wt, ok)
	}
}

func TestRepoOfLongestMatchWins(t *testing.T) {
	r := &Report{Repos: []Repo{{Path: "/r", Worktrees: []Worktree{{Path: "/r/wt"}}}}}
	repo, wt, ok := RepoOf(r, "/r/wt/src")
	if !ok || repo != "/r" || wt != "/r/wt" {
		t.Fatalf("nested worktree: got (%q, %q, %v), want (/r, /r/wt, true)", repo, wt, ok)
	}
}

// TestNameTellsSameNamedReposApart: two repos with one base name are named
// by parent and base; a unique one by its base.
func TestNameTellsSameNamedReposApart(t *testing.T) {
	r := &Report{Repos: []Repo{{Path: "/dev/api"}, {Path: "/work/api"}, {Path: "/dev/web"}}}
	for repo, want := range map[string]string{"/dev/api": "dev/api", "/work/api": "work/api", "/dev/web": "web"} {
		if got := Name(r, repo); got != want {
			t.Errorf("Name(%s) = %q, want %q", repo, got, want)
		}
	}
	if got := Name(nil, "/dev/api"); got != "api" {
		t.Errorf("Name with no report = %q, want api", got)
	}
}

// OutputMax stops reading past max and says so; under it, it is Output.
func TestOutputMaxStops(t *testing.T) {
	out, err := OutputMax(exec.Command("git", "--version"), 1<<20)
	if err != nil || !strings.HasPrefix(string(out), "git version") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := OutputMax(exec.Command("git", "--version"), 3); !errors.Is(err, ErrTooLarge) || out != nil {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := OutputMax(exec.Command("git", "no-such-command"), 1<<20); err == nil {
		t.Fatal("a failing git gave no error")
	}
}
