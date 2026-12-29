package ships

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestJobLogKeepsTheEndOnly: a log has no size limit of its own. Only its end
// is held in memory, and gh gets the repository and the job as they are.
func TestJobLogKeepsTheEndOnly(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
echo "$@" > "` + bin + `/args"
head -c 9000000 /dev/zero | tr '\0' a
echo; echo the end
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil { //nolint:gosec // a stand-in for gh
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	b, err := JobLog(t.Context(), "o/app", 71)
	if err != nil || len(b) != LogTail || !strings.HasSuffix(string(b), "a\nthe end\n") {
		t.Errorf("%d bytes, %v", len(b), err)
	}
	args, _ := os.ReadFile(filepath.Join(bin, "args"))
	if string(args) != "api repos/o/app/actions/jobs/71/logs\n" {
		t.Errorf("gh got %q", args)
	}
}
