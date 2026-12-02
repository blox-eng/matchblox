package review

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A hooks folder with a quote, a bang and a space in its name reads back
// whole in git, and only ours leaves the parameters.
func TestHooksParamsQuoting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's a !hooks")
	if err := WriteHooks(dir, "/opt/mb/matchblox"); err != nil {
		t.Fatal(err)
	}
	params := HooksParams("'user.name'='pat' 'core.hooksPath=/elsewhere'", dir)
	home := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "git", "config", "core.hooksPath")
	cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_PARAMETERS=" + params}
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != dir {
		t.Fatalf("git reads %q (%v), want %q", out, err, dir)
	}
	if got, want := WithoutForwarderParams(params), "'user.name'='pat' 'core.hooksPath=/elsewhere'"; got != want {
		t.Fatalf("without ours: %q, want %q", got, want)
	}
}
