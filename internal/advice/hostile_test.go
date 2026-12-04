package advice

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/sample"
)

// Hostile: the agent plants a post-merge hook in the checkout whose main
// is behind. The fast-forward the owner asks for runs it not.
func TestFastForwardRunsNoHook(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	origin, app := filepath.Join(root, "origin"), filepath.Join(root, "app")
	gitreadtest.Git(t, root, "init", "-q", "-b", "main", origin)
	gitreadtest.Git(t, origin, "-c", "commit.gpgSign=false", "commit", "-q", "--allow-empty", "-m", "a")
	gitreadtest.Git(t, root, "clone", "-q", origin, app)
	for _, m := range []string{"b", "c", "d"} {
		gitreadtest.Git(t, origin, "-c", "commit.gpgSign=false", "commit", "-q", "--allow-empty", "-m", m)
	}
	script, marker := gitreadtest.Program(t, "exit 0")
	if err := os.Symlink(script, filepath.Join(app, ".git", "hooks", "post-merge")); err != nil {
		t.Fatal(err)
	}
	recs := Build(sample.Snapshot{}, &gitscan.Report{Repos: []gitscan.Repo{{
		Path: app, Main: "main", Behind: 3,
		Worktrees: []gitscan.Worktree{{Path: app, Branch: "main", Sessions: 1}},
	}}})
	var step []string
	for _, r := range recs {
		if r.Second != nil && r.Second.Label == "fast-forward" {
			step = r.Second.Steps[0]
		}
	}
	if step == nil {
		t.Fatalf("no fast-forward in %+v", recs)
	}
	if out, err := exec.Command(step[0], step[1:]...).CombinedOutput(); err != nil { //nolint:gosec // the step under test
		t.Fatalf("%v: %v\n%s", step, err, out)
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("the fast-forward ran the checkout's hook")
	}
}
