package app

import (
	"os/exec"
	"strings"
	"testing"
)

// A peer whose matchblox predates gitread is told apart from a read that
// failed: the desk says to update matchblox there.
func TestAnOlderPeerSaysToUpdate(t *testing.T) {
	was := hostRun
	t.Cleanup(func() { hostRun = was })
	for stderr, want := range map[string]string{
		"matchblox: unknown command \"gitread\"\n":      "update matchblox on build-box",
		"matchblox gitread: git diff did not succeed\n": "git diff did not succeed",
	} {
		hostRun = func([]string) (string, error) { return "", &exec.ExitError{Stderr: []byte(stderr)} }
		if _, err := reviewGit("build-box", "/work", "diff", "--stat"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("stderr %q: %v, want %q", stderr, err, want)
		}
	}
}
