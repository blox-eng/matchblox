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
	t.Setenv("GIT_CONFIG_COUNT", "")
	s, args, bundle := holdLaunch(t)
	state := filepath.Dir(s.StatePath)
	for _, want := range []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=core.hooksPath",
		"GIT_CONFIG_VALUE_0=" + filepath.Join(state, "hooks"),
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
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "pat")
	s, args, _ := holdLaunch(t)
	for _, want := range []string{
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=user.name",
		"GIT_CONFIG_VALUE_0=pat",
		"GIT_CONFIG_KEY_1=core.hooksPath",
		"GIT_CONFIG_VALUE_1=" + filepath.Join(filepath.Dir(s.StatePath), "hooks"),
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("argv %q lacks %q", args, want)
		}
	}
}

// A gap in the service's pairs (no GIT_CONFIG_KEY_0) would hand git an
// empty key, and every git of the match would fail.
func TestGitConfigGapIsDropped(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "")
	os.Unsetenv("GIT_CONFIG_KEY_0")
	t.Setenv("GIT_CONFIG_VALUE_0", "")
	os.Unsetenv("GIT_CONFIG_VALUE_0")
	t.Setenv("GIT_CONFIG_KEY_1", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_1", "pat")
	s, args, _ := holdLaunch(t)
	for _, want := range []string{
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=user.name",
		"GIT_CONFIG_VALUE_0=pat",
		"GIT_CONFIG_KEY_1=core.hooksPath",
		"GIT_CONFIG_VALUE_1=" + filepath.Join(filepath.Dir(s.StatePath), "hooks"),
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("argv %q lacks %q", args, want)
		}
	}
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH")}
	for _, a := range args {
		if strings.HasPrefix(a, "GIT_CONFIG_") {
			env = append(env, a)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "config", "user.name")
	cmd.Dir, cmd.Env = home, env
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "pat" {
		t.Fatalf("git in the match: %v\n%s", err, out)
	}
}
