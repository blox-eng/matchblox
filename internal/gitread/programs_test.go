package gitread_test

import (
	"context"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// TestProgramsOfTheConfig: a write the owner asks for is refused in a
// repository whose config names a program, or, when it fetches, a remote
// that is no https or ssh URL.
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
	} {
		f := newFixture(t)
		dir := f.repo(map[string]string{"a.txt": "one\n"})
		f.git(dir, "config", tc.key, tc.value)
		if err := gitread.Programs(context.Background(), dir, tc.fetch); (err == nil) != tc.ok {
			t.Errorf("%s=%s (fetch %v): %v, want ok %v", tc.key, tc.value, tc.fetch, err, tc.ok)
		}
	}
}
