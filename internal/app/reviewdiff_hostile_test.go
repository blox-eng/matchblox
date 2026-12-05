package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
)

// hostileCheckout is a checkout on a work branch one commit past main,
// with a new file git does not track yet.
func hostileCheckout(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "desk")
	gitreadtest.Git(t, filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one\n")
	gitreadtest.Git(t, dir, "add", "-A")
	gitreadtest.Git(t, dir, "-c", "commit.gpgSign=false", "commit", "-q", "-m", "base")
	gitreadtest.Git(t, dir, "checkout", "-q", "-b", "work")
	write("a.txt", "two\n")
	gitreadtest.Git(t, dir, "-c", "commit.gpgSign=false", "commit", "-q", "-am", "work")
	return dir
}

// Hostile: the checkout the desk reviews names a clean or smudge filter,
// or a textconv program. The review of its working tree, its status and
// its new files, runs none of them.
func TestReviewOfTheCheckoutRunsNoProgram(t *testing.T) {
	for name, plant := range map[string]func(testing.TB, string, string) string{
		"filter":   gitreadtest.Filter,
		"textconv": gitreadtest.Textconv,
	} {
		t.Run(name, func(t *testing.T) {
			dir := hostileCheckout(t)
			marker := plant(t, dir, "a.txt")
			if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got := loadReview(reviewSpec{name: "desk", dir: dir, base: "main", branch: "work"})
			if gitreadtest.Ran(marker) {
				t.Fatal("the desk's review ran the checkout's program")
			}
			if got.diff == nil || len(got.diff.files) < 2 {
				t.Fatalf("loadReview = %+v, want the changed and the new file", got)
			}
		})
	}
}

// Hostile: the desk reads a peer's checkout through matchblox on that
// peer, never through a git that its config could make run a program.
func TestPeerReviewRunsMatchbloxGitread(t *testing.T) {
	argv := peerGitArgv("build-box", "/work/desk", []string{"diff", "--stat"})
	if argv[0] != "ssh" {
		t.Fatalf("argv = %q, want ssh", argv)
	}
	script := argv[len(argv)-1]
	_, run, _ := strings.Cut(script, `exec "$@"' sh `)
	if run != "matchblox gitread -C /work/desk -- diff --stat" {
		t.Errorf("the peer runs %q, want matchblox gitread -C /work/desk -- diff --stat", run)
	}
	if slices.Contains(strings.Fields(script), "git") {
		t.Errorf("the peer runs git: %s", script)
	}
}
