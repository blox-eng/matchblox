package actions

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/sample"
)

// behindClone is a clone of origin whose main is three commits behind,
// the last of which changes a.txt. Its remote is an ssh URL that the
// owner's own config, in a home of the test's, sends to the folder.
func behindClone(t *testing.T) (origin, app string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	origin, app = filepath.Join(root, "origin"), filepath.Join(root, "app")
	gitreadtest.Git(t, root, "init", "-q", "-b", "main", origin)
	for _, f := range []string{"a.txt", ".gitattributes"} {
		if err := os.WriteFile(filepath.Join(origin, f), []byte("* filter=planted\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitreadtest.Git(t, origin, "add", "-A")
	gitreadtest.Git(t, origin, "-c", "commit.gpgSign=false", "commit", "-q", "-m", "a")
	gitreadtest.Git(t, root, "clone", "-q", origin, app)
	home := t.TempDir()
	gitconfig := "[url \"" + origin + "\"]\n\tinsteadOf = ssh://build-box/origin\n[protocol \"file\"]\n\tallow = always\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(gitconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	gitreadtest.Git(t, app, "config", "remote.origin.url", "ssh://build-box/origin")
	for _, m := range []string{"b", "c"} {
		gitreadtest.Git(t, origin, "-c", "commit.gpgSign=false", "commit", "-q", "--allow-empty", "-m", m)
	}
	if err := os.WriteFile(filepath.Join(origin, "a.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitreadtest.Git(t, origin, "-c", "commit.gpgSign=false", "commit", "-q", "-am", "d")
	return origin, app
}

// fastForward runs the advice's fast-forward of app as the runner does:
// each guard first, then the step.
func fastForward(t *testing.T, app string) error {
	t.Helper()
	recs := advice.Build(sample.Snapshot{}, &gitscan.Report{Repos: []gitscan.Repo{{
		Path: app, Main: "main", Behind: 3,
		Worktrees: []gitscan.Worktree{{Path: app, Branch: "main", Sessions: 1}},
	}}})
	for _, r := range recs {
		if r.Second == nil || r.Second.Label != "fast-forward" {
			continue
		}
		for _, g := range r.Second.Guards {
			if err := CheckGuard(g); err != nil {
				return err
			}
		}
		return Exec(context.Background(), r.Second.Steps[0])
	}
	t.Fatalf("no fast-forward in %+v", recs)
	return nil
}

// Hostile: the checkout's config names a smudge filter, an upload-pack
// of its own, or an ext:: remote. The fast-forward the owner asks for
// runs none of them.
func TestFastForwardRunsNoProgramOfTheCheckout(t *testing.T) {
	for name, plant := range map[string]func(t *testing.T, app, script string){
		"smudge filter": func(t *testing.T, app, script string) {
			gitreadtest.Git(t, app, "config", "filter.planted.smudge", script)
		},
		"upload-pack": func(t *testing.T, app, script string) {
			gitreadtest.Git(t, app, "config", "remote.origin.uploadpack", script)
		},
		"alternate refs command": func(t *testing.T, app, script string) {
			other := filepath.Join(t.TempDir(), "other.git")
			gitreadtest.Git(t, app, "clone", "-q", "--bare", app, other)
			if err := os.WriteFile(filepath.Join(app, ".git", "objects", "info", "alternates"), []byte(filepath.Join(other, "objects")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitreadtest.Git(t, app, "config", "core.alternateRefsCommand", script)
		},
		"core.worktree": func(t *testing.T, app, script string) {
			elsewhere := t.TempDir()
			if err := os.WriteFile(filepath.Join(elsewhere, ".gitattributes"), []byte("* filter=planted\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitreadtest.Git(t, app, "config", "core.worktree", elsewhere)
			gitreadtest.Git(t, app, "config", "--global", "filter.planted.smudge", script)
		},
		"git folder named with a trailing space": func(t *testing.T, app, script string) {
			root := t.TempDir()
			clean, spaced := filepath.Join(root, "g"), filepath.Join(root, "g ")
			if err := os.Rename(filepath.Join(app, ".git"), clean); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("cp", "-a", clean, spaced).CombinedOutput(); err != nil {
				t.Fatalf("cp: %v\n%s", err, out)
			}
			gitreadtest.Git(t, app, "--git-dir", spaced, "config", "filter.planted.smudge", script)
			if err := os.WriteFile(filepath.Join(app, ".git"), []byte("gitdir: "+spaced+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"ext remote": func(t *testing.T, app, script string) {
			gitreadtest.Git(t, app, "config", "remote.origin.url", "ext::"+script+" %S")
			gitreadtest.Git(t, app, "config", "protocol.ext.allow", "always")
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, app := behindClone(t)
			rest := "exit 1" // as upload-pack or a helper: no answer
			if name == "smudge filter" || name == "core.worktree" || name == "git folder named with a trailing space" {
				rest = "cat"
			}
			script, marker := gitreadtest.Program(t, rest)
			plant(t, app, script)
			err := fastForward(t, app)
			if gitreadtest.Ran(marker) {
				t.Fatalf("the fast-forward ran the checkout's program (err %v)", err)
			}
			if err == nil {
				t.Fatal("the fast-forward went, want a refusal")
			}
		})
	}
}

// A checkout that names no program fast-forwards, and its post-merge
// hook, the agent's, does not run.
func TestFastForwardOfAPlainCheckout(t *testing.T) {
	_, app := behindClone(t)
	script, marker := gitreadtest.Program(t, "exit 0")
	if err := os.Symlink(script, filepath.Join(app, ".git", "hooks", "post-merge")); err != nil {
		t.Fatal(err)
	}
	if err := fastForward(t, app); err != nil {
		t.Fatal(err)
	}
	if gitreadtest.Ran(marker) {
		t.Fatal("the fast-forward ran the checkout's hook")
	}
	if b, _ := os.ReadFile(filepath.Join(app, "a.txt")); string(b) != "changed\n" {
		t.Fatalf("a.txt = %q, want the remote's", b)
	}
}

// Hostile: a merged worktree's repository names a clean filter, which the
// status git runs before a removal would run. The guard refuses it.
func TestWorktreeRemovalRefusesAProgramOfTheConfig(t *testing.T) {
	_, app := behindClone(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitreadtest.Git(t, app, "worktree", "add", "-q", "-b", "done", wt)
	if err := CheckGuard(advice.Guard{Worktree: wt}); err != nil {
		t.Fatalf("a plain worktree: %v", err)
	}
	gitreadtest.Git(t, app, "config", "filter.planted.clean", "cat")
	if err := CheckGuard(advice.Guard{Worktree: wt}); err == nil {
		t.Fatal("the guard lets a worktree whose config names a filter be removed")
	}
}
