package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
)

func keyedService(t *testing.T, stateDir string) *Service {
	t.Helper()
	s := New(config.Default(), nil, func([]string) gitscan.Report { return gitReport })
	s.StatePath = filepath.Join(stateDir, "state.json")
	return s
}

// Each host keys its phone tokens with a secret of its own, made once
// and kept owner-only in the matchblox state.
func TestPhoneTokenKeyedPerHost(t *testing.T) {
	const dir = "/srv/work/repo"
	one, two := t.TempDir(), t.TempDir()
	a := keyedService(t, one).phoneToken(dir)
	if again := keyedService(t, one).phoneToken(dir); again != a {
		t.Fatalf("one host gave %q then %q", a, again)
	}
	if b := keyedService(t, two).phoneToken(dir); b == a {
		t.Fatalf("two hosts gave one token %q", a)
	}
	fi, err := os.Stat(filepath.Join(one, phoneKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 || fi.Size() != 32 {
		t.Fatalf("the key is %v, %d bytes", fi.Mode().Perm(), fi.Size())
	}
}
