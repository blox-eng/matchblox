// Package gitreadtest plants in a repository a program its config makes
// git run, as an agent can, for the tests of every reader of an agent's
// repository. Each plant proves the real git runs it before it returns.
package gitreadtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Program is a script that leaves marker when anything runs it, then does
// what rest says.
func Program(t testing.TB, rest string) (script, marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "ran")
	script = filepath.Join(dir, "planted.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"+rest+"\n"), 0o700); err != nil { //nolint:gosec // a test's own program
		t.Fatal(err)
	}
	return script, marker
}

// Ran tells if the program that leaves marker ran.
func Ran(marker string) bool {
	_, err := os.Stat(marker)
	return err == nil
}

// Git runs the real git in dir and fails the test when it fails.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	out, err := try(dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(out)
}

func try(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...) //nolint:gosec // a test's own git
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@example.com",
		"GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@example.com")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// proveRuns fails the test unless the plain git, run with args in dir,
// runs the program; then clears its marker.
func proveRuns(t testing.TB, dir, marker string, args ...string) {
	t.Helper()
	_, _ = try(dir, args...)
	if !Ran(marker) {
		t.Fatalf("git %s did not run the planted program: the plant proves nothing", strings.Join(args, " "))
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
}

func write(t testing.TB, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// commitAll stages everything in dir and commits it.
func commitAll(t testing.TB, dir, msg string) {
	t.Helper()
	Git(t, dir, "add", "-A")
	Git(t, dir, "-c", "commit.gpgSign=false", "commit", "-q", "--no-verify", "-m", msg)
}

// Filter gives every file of dir a clean, smudge and process filter, and
// leaves name changed in the working tree, so a status or a diff against
// the working tree would run the filter.
func Filter(t testing.TB, dir, name string) (marker string) {
	t.Helper()
	write(t, filepath.Join(dir, ".gitattributes"), "* filter=planted\n")
	commitAll(t, dir, "attributes")
	script, marker := Program(t, "cat")
	for _, k := range []string{"filter.planted.clean", "filter.planted.smudge", "filter.planted.process"} {
		Git(t, dir, "config", k, script)
	}
	write(t, filepath.Join(dir, name), "changed by the filter's test\n")
	// status skips the filter when the size alone shows a change; a diff
	// must read the file, so it always runs it.
	proveRuns(t, dir, marker, "diff")
	return marker
}

// Textconv converts every file of dir for a diff with a program, and
// commits name changed, so a diff of the last commit would run it.
func Textconv(t testing.TB, dir, name string) (marker string) {
	t.Helper()
	write(t, filepath.Join(dir, ".gitattributes"), "* diff=planted\n")
	commitAll(t, dir, "attributes")
	write(t, filepath.Join(dir, name), "changed for textconv\n")
	commitAll(t, dir, "textconv")
	script, marker := Program(t, `cat "$1"`)
	Git(t, dir, "config", "diff.planted.textconv", script)
	proveRuns(t, dir, marker, "diff", "HEAD^", "HEAD")
	return marker
}

// Fsmonitor names a file monitor for dir and leaves name changed in the
// working tree, so a status would run it.
func Fsmonitor(t testing.TB, dir, name string) (marker string) {
	t.Helper()
	script, marker := Program(t, "exit 1")
	Git(t, dir, "config", "core.fsmonitor", script)
	write(t, filepath.Join(dir, name), "changed for the monitor\n")
	proveRuns(t, dir, marker, "status")
	return marker
}

// SubmoduleDiff adds a submodule to dir whose own config diffs with a
// program, has dir show a submodule's change as a diff, and moves the
// submodule, so a diff of the last commit, or of the working tree, would
// run that program inside the submodule.
func SubmoduleDiff(t testing.TB, dir string) (marker string) {
	t.Helper()
	sub := filepath.Join(t.TempDir(), "build-box")
	Git(t, filepath.Dir(sub), "init", "-q", "-b", "main", sub)
	write(t, filepath.Join(sub, "f"), "one\n")
	write(t, filepath.Join(sub, ".gitattributes"), "* diff=planted\n")
	commitAll(t, sub, "first")
	Git(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	commitAll(t, dir, "add sub")
	in := filepath.Join(dir, "sub")
	write(t, filepath.Join(in, "f"), "two\n")
	commitAll(t, in, "sub moves")
	commitAll(t, dir, "move sub")
	write(t, filepath.Join(in, "f"), "three\n")
	script, marker := Program(t, `cat "$1"`)
	Git(t, in, "config", "diff.planted.textconv", script)
	Git(t, in, "config", "diff.planted.command", script)
	Git(t, dir, "config", "diff.submodule", "diff")
	proveRuns(t, dir, marker, "diff", "--no-ext-diff", "--no-textconv", "HEAD^", "HEAD")
	return marker
}

// PartialClone makes dir a partial clone of a promisor remote whose
// upload-pack is a program, and drops its loose blobs, so a read of any
// file's content would fetch it with that program.
func PartialClone(t testing.TB, dir string) (marker string) {
	t.Helper()
	script, marker := Program(t, "exit 1")
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "planted"},
		{"remote.planted.url", dir}, {"remote.planted.promisor", "true"},
		{"remote.planted.partialclonefilter", "blob:none"}, {"remote.planted.uploadpack", script},
		{"protocol.file.allow", "always"},
	} {
		Git(t, dir, "config", kv[0], kv[1])
	}
	common := Git(t, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	var loose []string
	_ = filepath.WalkDir(filepath.Join(common, "objects"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && len(filepath.Base(filepath.Dir(p))) == 2 {
			loose = append(loose, p)
		}
		return nil
	})
	var blob string
	for _, p := range loose {
		sha := filepath.Base(filepath.Dir(p)) + filepath.Base(p)
		if out, _ := try(dir, "cat-file", "-t", sha); strings.TrimSpace(out) == "blob" {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			blob = sha
		}
	}
	if blob == "" {
		t.Fatal("the repository has no loose blob to drop")
	}
	proveRuns(t, dir, marker, "cat-file", "-p", blob)
	return marker
}
