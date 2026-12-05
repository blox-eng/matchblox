package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
)

// Hostile: the desk reads a peer's checkout through `matchblox gitread`
// there. A filter or a textconv program of that checkout does not run,
// and an error quotes nothing of it.
func TestGitreadRunsNoProgramOfTheCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "desk")
	gitreadtest.Git(t, filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitreadtest.Git(t, dir, "add", "-A")
	gitreadtest.Git(t, dir, "-c", "commit.gpgSign=false", "commit", "-q", "-m", "base")
	base := gitreadtest.Git(t, dir, "rev-parse", "HEAD")
	textconv := gitreadtest.Textconv(t, dir, "a.txt")
	filter := gitreadtest.Filter(t, dir, "a.txt")
	for _, args := range [][]string{
		{"status", "--porcelain=v1", "-z", "--no-renames"},
		{"diff", "-U3", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--end-of-options", base},
	} {
		var out, errOut bytes.Buffer
		if code := gitreadMain(append([]string{"-C", dir, "--"}, args...), &out, &errOut); code != 0 || !strings.Contains(out.String(), "a.txt") {
			t.Errorf("gitread %v = %d, %q, %q; want the changed file", args, code, out.String(), errOut.String())
		}
	}
	if gitreadtest.Ran(textconv) || gitreadtest.Ran(filter) {
		t.Fatal("matchblox gitread ran the checkout's program")
	}
	var out, errOut bytes.Buffer
	if code := gitreadMain([]string{"-C", dir, "--", "show", "HEAD:a.txt"}, &out, &errOut); code == 0 || out.Len() != 0 || strings.Contains(errOut.String(), "changed") {
		t.Errorf("gitread show = %d, %q, %q; want a refusal that quotes nothing", code, out.String(), errOut.String())
	}
}
