package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/review"
)

func TestStartBranchGoesToTheStore(t *testing.T) {
	s, _ := lifeTest(t)
	dir := startBranchRepo(t, "ux-pass")
	s.recordStartBranch(t.Context(), "ux-pass", dir, "main")
	s.recordStartBranch(t.Context(), "ux-pass", dir, "dev")
	st, err := review.Open(filepath.Join(filepath.Dir(s.StatePath), "reviews"), filepath.Base(dir), "ux-pass")
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Base(); got != "main" {
		t.Fatalf("the store's base is %q, want main", got)
	}
}

// A session still on the branch it started from has no base of its own:
// that branch measured against itself would show no change at all.
func TestStartBranchOnItselfIsNoBase(t *testing.T) {
	s, _ := lifeTest(t)
	dir := startBranchRepo(t, "main")
	s.recordStartBranch(t.Context(), "w", dir, "main")
	st, err := review.Open(filepath.Join(filepath.Dir(s.StatePath), "reviews"), filepath.Base(dir), "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Base(); got != "" {
		t.Fatalf("the store's base is %q, want none", got)
	}
}

func holdLaunch(t *testing.T) (*Service, []string, string) {
	t.Helper()
	s, _ := switchTest(t)
	s.Home = t.TempDir()
	s.Exe = "/opt/mb/matchblox"
	args, bundle, err := s.matchLaunch(t.Context(), "claude", "work", t.TempDir(), "", "go", true, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, args, bundle
}

func TestLaunchEnvAddsHold(t *testing.T) {
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	s, args, bundle := holdLaunch(t)
	state := filepath.Dir(s.StatePath)
	for _, want := range []string{
		"GIT_CONFIG_PARAMETERS='core.hooksPath'='" + filepath.Join(state, "hooks") + "'",
		"MATCHBLOX_MATCH=" + bundle,
		"MATCHBLOX_REVIEWS=" + filepath.Join(state, "reviews"),
		"MATCHBLOX_CONTEXT=" + filepath.Join(bundle, "awareness.md"),
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("argv %q lacks %q", args, want)
		}
	}
	b, err := os.ReadFile(filepath.Join(state, "hooks", "pre-push"))
	if err != nil || !strings.Contains(string(b), `exec '/opt/mb/matchblox' prepush pre-push "$@"`) {
		t.Fatalf("the pre-push forwarder: %v\n%s", err, b)
	}
}

func TestKeepsOtherGitConfigEnv(t *testing.T) {
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.name'='pat'")
	s, args, _ := holdLaunch(t)
	want := "GIT_CONFIG_PARAMETERS='user.name'='pat' 'core.hooksPath'='" + filepath.Join(filepath.Dir(s.StatePath), "hooks") + "'"
	if !slices.Contains(args, want) {
		t.Fatalf("argv %q lacks %q", args, want)
	}
}

// The service's GIT_CONFIG_COUNT pairs reach the match as they are, a gap
// and all: the hold adds none, so it cannot break git where it worked.
func TestHoldLeavesGitConfigPairsAlone(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "")
	os.Unsetenv("GIT_CONFIG_KEY_0")
	t.Setenv("GIT_CONFIG_KEY_1", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_1", "pat")
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	s, args, _ := holdLaunch(t)
	for _, a := range args {
		if strings.HasPrefix(a, "GIT_CONFIG_COUNT=") || strings.HasPrefix(a, "GIT_CONFIG_KEY_") || strings.HasPrefix(a, "GIT_CONFIG_VALUE_") {
			t.Fatalf("argv %q sets the pair %q", args, a)
		}
	}
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=pat"}
	for _, a := range args {
		if strings.HasPrefix(a, "GIT_CONFIG_") {
			env = append(env, a)
		}
	}
	for key, want := range map[string]string{"user.name": "pat", "core.hooksPath": filepath.Join(filepath.Dir(s.StatePath), "hooks")} {
		cmd := exec.CommandContext(t.Context(), "git", "config", key)
		cmd.Dir, cmd.Env = home, env
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("git config %s in the match: %v\n%s", key, err, out)
		}
	}
}

// TestHoldEnvSurvivesKeyFilter: an agent whose env drops every variable
// with KEY in its name (a hardened Codex) still has a git that works, and
// that runs the hooks of the hold.
func TestHoldEnvSurvivesKeyFilter(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "")
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	s, args, _ := holdLaunch(t)
	// git 2.46 and later runs reference-transaction in `git init` before
	// the folder looks like a repository, so the forwarder runs the
	// binary: it must exist.
	stub := filepath.Join(t.TempDir(), "matchblox")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { //nolint:gosec // a test hook binary
		t.Fatal(err)
	}
	if err := review.WriteHooks(filepath.Join(filepath.Dir(s.StatePath), "hooks"), stub); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH")}
	for _, a := range args {
		if k, _, ok := strings.Cut(a, "="); ok && strings.HasPrefix(k, "GIT_") && !strings.Contains(k, "KEY") {
			env = append(env, a)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir, cmd.Env = home, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q in the match: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("status")
	if got, want := git("config", "core.hooksPath"), filepath.Join(filepath.Dir(s.StatePath), "hooks"); got != want {
		t.Fatalf("core.hooksPath is %q, want %q", got, want)
	}
}

// A hold that cannot arm is said on the match: no binary for the hooks,
// or a hooks folder that cannot be written. One that arms says nothing.
func TestUnarmedHoldIsPublished(t *testing.T) {
	s, _ := switchTest(t)
	s.Home = t.TempDir()
	launch := func() string {
		t.Helper()
		if _, _, err := s.matchLaunch(t.Context(), "claude", "work", t.TempDir(), "", "go", true, nil, nil, ""); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur.Unheld["work"]
	}
	if why := launch(); !strings.Contains(why, "no matchblox binary") {
		t.Fatalf("no Exe: the match says %q", why)
	}
	s.Exe = "/opt/mb/matchblox"
	if why := launch(); why != "" {
		t.Fatalf("an armed hold says %q", why)
	}
	if err := os.RemoveAll(s.hooksRoot()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.hooksRoot(), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	if why := launch(); !strings.Contains(why, "hooks not written") {
		t.Fatalf("no forwarders: the match says %q", why)
	}
}
