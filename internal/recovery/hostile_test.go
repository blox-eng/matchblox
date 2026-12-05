package recovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
)

func hostileRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "desk")
	gitreadtest.Git(t, filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitreadtest.Git(t, dir, "add", "-A")
	gitreadtest.Git(t, dir, "-c", "commit.gpgSign=false", "commit", "-q", "-m", "first")
	return dir
}

// Hostile: the folder of a session names a file monitor. Reading its
// checkout runs it not.
func TestReadCheckoutRunsNoFileMonitor(t *testing.T) {
	dir := hostileRepo(t)
	marker := gitreadtest.Fsmonitor(t, dir, "a.txt")
	if c := ReadCheckout(dir); c.Branch != "main" || c.Ident == "" {
		t.Errorf("ReadCheckout = %+v, want main and an ident", c)
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("reading the checkout ran its file monitor")
	}
}
