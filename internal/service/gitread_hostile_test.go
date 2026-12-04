package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
	"github.com/blox-eng/matchblox/internal/review"
)

// Hostile: the match's checkout holds a submodule whose own config diffs
// with a program, and asks for a submodule's change as a diff. The scan
// reads the change and runs nothing.
func TestScanRunsNoSubmoduleDiffProgram(t *testing.T) {
	w := newScanWorld(t, "main")
	w.commit(".github/workflows/x.yml")
	marker := gitreadtest.SubmoduleDiff(t, w.repo)
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.scan()
	if gitreadtest.Ran(marker) {
		t.Fatal("the scan ran the submodule's diff program")
	}
}

// Hostile: the checkout is a partial clone whose promisor remote fetches
// with a program. The scan fetches nothing and says it cannot read it.
func TestScanRefusesAPartialClone(t *testing.T) {
	w := newScanWorld(t, "main")
	w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	marker := gitreadtest.PartialClone(t, w.repo)
	got := w.scan()
	if gitreadtest.Ran(marker) {
		t.Fatal("the scan fetched with the promisor remote's program")
	}
	if len(got) != 1 || got[0].State != "cannot-read" || got[0].Note == "" {
		t.Fatalf("Reviews = %+v, want one cannot-read with a reason", got)
	}
}

// Hostile: the review's read of a pushed change, through the service's
// runner, runs neither a textconv program nor the promisor's fetch.
func TestReviewReadRunsNoProgramOfTheCheckout(t *testing.T) {
	for name, plant := range map[string]func(t testing.TB, dir string) string{
		"textconv":      func(t testing.TB, dir string) string { return gitreadtest.Textconv(t, dir, "README.md") },
		"submodule":     gitreadtest.SubmoduleDiff,
		"partial clone": gitreadtest.PartialClone,
	} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t, "main")
			w.commit("a.txt")
			marker := plant(t, w.repo)
			_, _ = review.LoadAt(t.Context(), scanGit, w.repo, "main", "HEAD")
			_, _ = review.Judge(t.Context(), scanGit, w.repo, review.JudgeInput{SHA: "HEAD", Ref: "refs/heads/feat", Store: w.store("feat")})
			if gitreadtest.Ran(marker) {
				t.Fatal("the review's read ran the checkout's program")
			}
		})
	}
}

// Hostile: the context a new match gets reads the old checkout's status
// and diff stat; a clean filter of that checkout does not run.
func TestMatchContextRunsNoFilter(t *testing.T) {
	w := newScanWorld(t, "main")
	marker := gitreadtest.Filter(t, w.repo, "README.md")
	for _, args := range [][]string{{"status", "--short", "--branch"}, {"diff", "--stat"}, {"diff", "--cached", "--stat"}} {
		if _, err := matchGit(context.Background(), w.repo, args...); err != nil {
			t.Errorf("git %v: %v", args, err)
		}
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("the match's context ran the checkout's filter")
	}
}

// Hostile: chain news counts a commit's files; a textconv program, a
// submodule's diff program or the promisor's fetch does not run.
func TestChainNewsRunsNoDiffProgram(t *testing.T) {
	for name, plant := range map[string]func(t testing.TB, dir string) string{
		"textconv":      func(t testing.TB, dir string) string { return gitreadtest.Textconv(t, dir, "README.md") },
		"submodule":     gitreadtest.SubmoduleDiff,
		"partial clone": gitreadtest.PartialClone,
	} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t, "main")
			w.commit("a.txt")
			marker := plant(t, w.repo)
			s := &Service{}
			old := head{commit: w.git(w.repo, "rev-parse", "HEAD^")}
			cur := head{commit: w.git(w.repo, "rev-parse", "HEAD"), branch: "feat"}
			if n := s.filesChanged(w.repo, old, cur); n == 0 && name != "partial clone" {
				t.Error("filesChanged = 0, want the commit's files")
			}
			_ = s.firstFiles(w.repo, old, cur)
			if gitreadtest.Ran(marker) {
				t.Fatal("chain news ran the checkout's diff program")
			}
		})
	}
}

// Hostile: the agent plants a post-checkout hook in the repository a new
// session's worktree is added to. Adding it, as the owner asked, runs it
// not.
func TestWorktreeAddRunsNoHook(t *testing.T) {
	w := newScanWorld(t, "main")
	script, marker := gitreadtest.Program(t, "exit 0")
	hook := filepath.Join(w.repo, ".git", "hooks", "post-checkout")
	if err := os.MkdirAll(filepath.Dir(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(script, hook); err != nil {
		t.Fatal(err)
	}
	gitreadtest.Git(t, w.repo, "checkout", "-q", "main")
	if !gitreadtest.Ran(marker) {
		t.Fatal("git checkout did not run the planted hook: the plant proves nothing")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	argv, wt, err := worktreeStep(t.Context(), w.repo, "side")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil { //nolint:gosec // the step under test
		t.Fatalf("%v: %v\n%s", argv, err, out)
	}
	if _, err := os.Stat(filepath.Join(wt, "README.md")); err != nil {
		t.Fatalf("the worktree was not added: %v", err)
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("adding the worktree ran the repository's hook")
	}
}

// Hostile: the repository a new session's worktree is added to names a
// smudge filter. The service does not add it, and says to do it by hand.
func TestWorktreeAddRefusesAProgramOfTheConfig(t *testing.T) {
	w := newScanWorld(t, "main")
	marker := gitreadtest.Filter(t, w.repo, "README.md")
	gitreadtest.Git(t, w.repo, "checkout", "--", "README.md")
	_ = os.Remove(marker) // the test's own checkout ran it
	argv, _, err := worktreeStep(t.Context(), w.repo, "side")
	if err == nil {
		_, _ = exec.Command(argv[0], argv[1:]...).CombinedOutput() //nolint:gosec // the step under test
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("adding the worktree ran the repository's filter")
	}
	if err == nil || !strings.Contains(err.Error(), "yourself") {
		t.Fatalf("worktreeStep = %v, want a refusal that says to add it yourself", err)
	}
}
