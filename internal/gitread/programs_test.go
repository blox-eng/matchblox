package gitread_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// TestProgramsOfTheConfig: a write the owner asks for is refused in a
// repository whose config sets anything but the few inert settings, or,
// when it fetches, has a remote that is no https or ssh URL.
func TestProgramsOfTheConfig(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		fetch, ok  bool
	}{
		{"user.name", "alice", true, true},
		{"remote.origin.url", "https://example.invalid/o/r.git", true, true},
		{"remote.origin.url", "ssh://git@example.invalid/o/r.git", true, true},
		{"remote.origin.url", "git@example.invalid:o/r.git", true, true},
		{"remote.origin.url", "/srv/r.git", false, true},
		{"remote.origin.url", "/srv/r.git", true, false},
		{"remote.origin.url", "file:///srv/r.git", true, false},
		{"remote.origin.url", "ext::sh -c x", true, false},
		{"remote.origin.url", "planted::x", true, false},
		{"remote.origin.url", "git://example.invalid/r.git", true, false},
		{"remote.origin.uploadpack", "x", false, false},
		{"filter.x.smudge", "x", false, false},
		{"include.path", "x", false, false},
		{"url.x.insteadOf", "y", false, false},
		{"credential.helper", "x", false, false},
		{"core.sshCommand", "x", false, false},
		{"protocol.ext.allow", "always", false, false},
		{"diff.x.textconv", "x", false, false},
		{"merge.x.driver", "x", false, false},
		{"submodule.recurse", "true", false, false},
		{"core.alternateRefsCommand", "x", false, false},
		{"core.autocrlf", "true", false, false},
		{"branch.main.merge", "refs/heads/main", true, true},
		{"core.logAllRefUpdates", "true", true, true},
	} {
		f := newFixture(t)
		dir := f.repo(map[string]string{"a.txt": "one\n"})
		f.git(dir, "config", tc.key, tc.value)
		if err := gitread.Programs(context.Background(), dir, tc.fetch); (err == nil) != tc.ok {
			t.Errorf("%s=%s (fetch %v): %v, want ok %v", tc.key, tc.value, tc.fetch, err, tc.ok)
		}
	}
}

// TestReaderStaysInTheRepository: alternates, or a working tree that
// core.worktree sets elsewhere, would have the reader read another
// folder: it refuses the repository.
func TestReaderStaysInTheRepository(t *testing.T) {
	for name, plant := range map[string]func(f *fixture, dir string){
		"alternates": func(f *fixture, dir string) {
			other := f.repo(map[string]string{"b.txt": "two\n"})
			write(t, filepath.Join(dir, ".git", "objects", "info", "alternates"), filepath.Join(other, ".git", "objects")+"\n")
		},
		"core.worktree": func(f *fixture, dir string) {
			f.git(dir, "config", "core.worktree", t.TempDir())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dir := f.repo(map[string]string{"a.txt": "one\n"})
			plant(f, dir)
			if out, err := gitread.Run(context.Background(), dir, "status", "--porcelain=v1", "-z", "--no-renames"); err == nil {
				t.Errorf("status = %q, want a refusal", out)
			}
		})
	}
}
