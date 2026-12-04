package gitread_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// fixture builds repositories with the real git, under a home of its own
// that the reader reads too.
type fixture struct {
	t    *testing.T
	home string
	tick int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return &fixture{t: t, home: home}
}

func (f *fixture) env() []string {
	f.tick++
	date := fmt.Sprintf("@%d +0000", 1_700_000_000+f.tick*60)
	return []string{
		"HOME=" + f.home, "XDG_CONFIG_HOME=" + filepath.Join(f.home, ".config"), "PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C",
		"GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=" + date,
	}
}

// try runs the real git in dir, with no safety flag.
func (f *fixture) try(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, f.env()
	out, err := cmd.Output()
	return string(out), err
}

// git runs the real git in dir and fails the test when it fails.
func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, f.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// commit stages everything in dir and commits it.
func (f *fixture) commit(dir, msg string) string {
	f.t.Helper()
	f.git(dir, "add", "-A")
	f.git(dir, "commit", "-q", "-m", msg)
	return strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
}

// repo is a new repository in a new folder with one commit of files.
func (f *fixture) repo(files map[string]string) string {
	f.t.Helper()
	dir := filepath.Join(f.t.TempDir(), "desk")
	f.git(filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	for name, body := range files {
		write(f.t, filepath.Join(dir, name), body)
	}
	f.commit(dir, "first")
	return dir
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// planted is a program that leaves marker when anything runs it, then
// does what rest says.
func planted(t *testing.T, rest string) (script, marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "ran")
	script = filepath.Join(dir, "planted.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"+rest+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, marker
}

func ran(marker string) bool {
	_, err := os.Stat(marker)
	return err == nil
}

// proveRuns shows the plant works: the real git, without the safety
// flags, runs it.
func proveRuns(t *testing.T, f *fixture, dir, marker string, args ...string) {
	t.Helper()
	_, _ = f.try(dir, args...)
	if !ran(marker) {
		t.Fatalf("the plant did not run under git %s: the fixture proves nothing", strings.Join(args, " "))
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
}

// callerArgs are the reads the service and the desk make.
func callerArgs(base, head string) [][]string {
	diff := []string{"--no-color", "--no-ext-diff", "--no-textconv"}
	return [][]string{
		{"rev-parse", "--show-toplevel"},
		{"rev-parse", "--verify", "--quiet", "--end-of-options", head + "^{commit}"},
		{"status", "--porcelain=v1", "-z", "--no-renames"},
		{"status", "--porcelain=v1", "-z", "--untracked-files=normal", "--no-renames"},
		{"status", "--short", "--branch"},
		append(append([]string{"diff", "-U3"}, diff...), "-M", "--end-of-options", base),
		append(append([]string{"diff", "-U3"}, diff...), "-M", "--end-of-options", base, head),
		append(append([]string{"diff", "--numstat", "-z"}, diff...), "-M", "--end-of-options", base),
		append(append([]string{"-c", "core.quotePath=false", "diff"}, diff...), "--histogram", "-M", "--end-of-options", base+"..."+head),
		{"diff", "--stat"},
		{"diff", "--cached", "--stat"},
		{"diff", "--quiet", "--no-ext-diff", "--no-textconv", "--end-of-options", base, head, "--"},
		{"log", "--reverse", "--format=%h%x00%s", "--end-of-options", base + ".." + head},
		{"log", "-5", "--oneline"},
		{"rev-list", "--count", "--end-of-options", base + ".." + head},
		{"rev-list", "--topo-order", "--max-count=100", "--ignore-missing", head, "--not", base},
		{"merge-base", "--end-of-options", base, head},
		{"merge-base", "--is-ancestor", "--end-of-options", base, head},
		{"ls-files", "--others", "--exclude-standard", "-z", "--full-name", "--", ":/"},
	}
}

// readAll runs each caller read through the reader and fails when the
// marker appears or a read is unsupported. It returns the outputs by argv,
// an error as "error: ...".
func readAll(t *testing.T, dir, marker, base, head string) map[string]string {
	t.Helper()
	outs := map[string]string{}
	for _, args := range callerArgs(base, head) {
		out, err := gitread.Run(context.Background(), dir, args...)
		if ran(marker) {
			t.Fatalf("gitread %s ran the planted program", strings.Join(args, " "))
		}
		outs[strings.Join(args, " ")] = string(out)
		if err != nil {
			outs[strings.Join(args, " ")] = "error: " + err.Error()
			if strings.Contains(err.Error(), "unsupported") {
				t.Errorf("gitread %s: %v", strings.Join(args, " "), err)
			}
		}
	}
	return outs
}
