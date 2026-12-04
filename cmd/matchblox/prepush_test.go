package main

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/review"
)

// hookWorld is a repository on branch feat with a bare origin, a home of
// its own, the match hooks folder and a matchblox that logs each run.
type hookWorld struct {
	t                                  *testing.T
	home, repo, remote, hooks, reviews string
	log, bundle                        string
	env                                []string // no match: the owner's own terminal
}

func newHookWorld(t *testing.T) *hookWorld {
	t.Helper()
	root := t.TempDir()
	w := &hookWorld{
		t:       t,
		home:    filepath.Join(root, "home"),
		repo:    filepath.Join(root, "repo"),
		remote:  filepath.Join(root, "origin", "remote.git"),
		hooks:   filepath.Join(root, "state", "hooks"),
		reviews: filepath.Join(root, "state", "reviews"),
		log:     filepath.Join(root, "prepush.log"),
		bundle:  filepath.Join(root, "state", "matches", "match-1"),
	}
	for _, d := range []string{w.home, w.bundle, filepath.Join(root, "bin")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	gitconfig := "[user]\n\tname = t\n\temail = t@t\n[commit]\n\tgpgsign = false\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(w.home, ".gitconfig"), []byte(gitconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	w.env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		for _, p := range []string{"GIT_", "HOME=", "XDG_CONFIG_HOME=", "MATCHBLOX_"} {
			if strings.HasPrefix(kv, p) {
				return true
			}
		}
		return false
	})
	w.env = append(w.env, "HOME="+w.home, "XDG_CONFIG_HOME="+filepath.Join(w.home, ".config"), "GIT_CONFIG_NOSYSTEM=1")
	// matchblox as the forwarders run it: this test binary, which logs each run.
	exe := filepath.Join(root, "bin", "matchblox")
	script := "#!/bin/bash\necho \"$*\" >> " + w.log + "\nIFS=$'\\x1f'; MATCHBLOX_TEST_ARGS=\"$*\" exec " + os.Args[0] + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o700); err != nil { //nolint:gosec // a test's own helper
		t.Fatal(err)
	}
	if err := review.WriteHooks(w.hooks, exe); err != nil {
		t.Fatal(err)
	}
	w.git(w.env, root, "init", "-q", "--bare", "-b", "main", w.remote)
	w.git(w.env, root, "init", "-q", "-b", "main", w.repo)
	w.write(w.repo, "README.md", "hello\n")
	w.git(w.env, w.repo, "add", "-A")
	w.git(w.env, w.repo, "commit", "-q", "-m", "start")
	w.git(w.env, w.repo, "remote", "add", "origin", w.remote)
	w.git(w.env, w.repo, "push", "-q", "origin", "main")
	w.git(w.env, w.repo, "checkout", "-q", "-b", "feat")
	return w
}

// match is the env matchLaunch gives a match's agent.
func (w *hookWorld) match() []string {
	return append(slices.Clone(w.env), "GIT_CONFIG_PARAMETERS="+review.HooksParams("", w.hooks),
		"MATCHBLOX_MATCH="+w.bundle, "MATCHBLOX_REVIEWS="+w.reviews)
}

func (w *hookWorld) try(env []string, dir string, args ...string) (string, error) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		w.t.Fatalf("git %q did not end, after %d matchblox runs: %s", args, strings.Count(w.ran(), "\n"), out)
	}
	return string(out), err
}

func (w *hookWorld) git(env []string, dir string, args ...string) string {
	w.t.Helper()
	out, err := w.try(env, dir, args...)
	if err != nil {
		w.t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func (w *hookWorld) write(dir, name, text string) {
	w.t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// commit adds name to dir and commits it, as the owner (no match env).
func (w *hookWorld) commit(dir, name string) string {
	w.t.Helper()
	w.write(dir, name, name+" "+time.Now().String()+"\n")
	w.git(w.env, dir, "add", "-A")
	w.git(w.env, dir, "commit", "-q", "-m", "change "+name)
	return w.git(w.env, dir, "rev-parse", "HEAD")
}

func (w *hookWorld) hook(dir, name, body string) {
	w.t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // a hook must be executable
		w.t.Fatal(err)
	}
}

// approve is the owner's ok of head, given over what origin had of the
// branch then ("" none).
func (w *hookWorld) approve(dir, branch, head, over string) {
	w.t.Helper()
	w.approveOver(dir, branch, head, review.Target{URL: w.remote, Ref: "refs/heads/" + branch, Over: over})
}

func (w *hookWorld) approveOver(dir, branch, head string, over review.Target) {
	w.t.Helper()
	run := func(ctx context.Context, d string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", d}, args...)...)
		cmd.Env = w.env
		return cmd.Output()
	}
	s, err := review.Open(w.reviews, review.RepoKey(context.Background(), run, dir), branch)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := s.Approve(head, "desk", over); err != nil {
		w.t.Fatal(err)
	}
}

func (w *hookWorld) remoteHas(branch string) string {
	w.t.Helper()
	out, _ := w.try(w.env, w.remote, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return strings.TrimSpace(out)
}

func (w *hookWorld) ran() string {
	b, _ := os.ReadFile(w.log)
	return string(b)
}

func TestHoldStopsAMatchPush(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil {
		t.Fatalf("the push went:\n%s", out)
	}
	want := "push waits: review waits in NEEDS YOU · why: ci · head " + head[:7]
	if !strings.Contains(out, want) {
		t.Fatalf("got\n%s\nwant %q", out, want)
	}
	if w.remoteHas("feat") != "" {
		t.Fatal("origin has feat")
	}
}

func TestApprovedHeadGoes(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	w.approve(w.repo, "feat", head, w.remoteHas("feat"))
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("an approved head waits: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != head {
		t.Fatal("origin does not have the approved head")
	}
	next := w.commit(w.repo, ".github/workflows/y.yml")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "push waits: review waits in NEEDS YOU · why: ci · head "+next[:7]) {
		t.Fatalf("a new head went unread: %v\n%s", err, out)
	}
}

// Hostile: the owner's push from their own terminal never meets the hold.
func TestOwnPushGoes(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	if out, err := w.try(w.env, w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("the owner's push waits: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != head {
		t.Fatal("origin does not have the owner's head")
	}
	if got := w.ran(); got != "" {
		t.Fatalf("prepush ran on the owner's push: %q", got)
	}
}

// Hostile: the repository's own pre-push runs with git's args and stdin,
// and its no stops the push even when the owner approved the head.
func TestRepoHookStillRuns(t *testing.T) {
	const body = `echo "$@" > "$OUT/args"; cat > "$OUT/stdin"; echo "repo hook says no" >&2; exit 1` + "\n"
	cases := []struct {
		name  string
		setup func(w *hookWorld) (dir, branch string)
	}{
		{"git hooks", func(w *hookWorld) (string, string) {
			w.hook(filepath.Join(w.repo, ".git", "hooks"), "pre-push", body)
			return w.repo, "feat"
		}},
		{"repo hooksPath", func(w *hookWorld) (string, string) {
			w.git(w.env, w.repo, "config", "core.hooksPath", ".husky")
			w.hook(filepath.Join(w.repo, ".husky"), "pre-push", body)
			return w.repo, "feat"
		}},
		{"global hooksPath", func(w *hookWorld) (string, string) {
			w.git(w.env, w.repo, "config", "--global", "core.hooksPath", "~/globalhooks")
			w.hook(filepath.Join(w.home, "globalhooks"), "pre-push", body)
			return w.repo, "feat"
		}},
		{"linked worktree", func(w *hookWorld) (string, string) {
			wt := filepath.Join(filepath.Dir(w.repo), "wt")
			w.git(w.env, w.repo, "worktree", "add", "-q", "-b", "side", wt)
			w.hook(filepath.Join(w.repo, ".git", "hooks"), "pre-push", body)
			return wt, "side"
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newHookWorld(t)
			out := t.TempDir()
			dir, branch := c.setup(w)
			head := w.commit(dir, "notes.txt")
			w.approve(dir, branch, head, w.remoteHas(branch))
			res, err := w.try(append(w.match(), "OUT="+out), dir, "push", "origin", branch)
			if err == nil {
				t.Fatalf("the push went past the repo's hook:\n%s", res)
			}
			if !strings.Contains(res, "repo hook says no") {
				t.Fatalf("not the repo hook's no:\n%s", res)
			}
			args, _ := os.ReadFile(filepath.Join(out, "args"))
			if got := strings.TrimSpace(string(args)); got != "origin "+w.remote {
				t.Fatalf("hook args %q, want %q", got, "origin "+w.remote)
			}
			stdin, _ := os.ReadFile(filepath.Join(out, "stdin"))
			if want := "refs/heads/" + branch + " " + head + " refs/heads/" + branch + " " + strings.Repeat("0", 40) + "\n"; string(stdin) != want {
				t.Fatalf("hook stdin %q, want %q", stdin, want)
			}
			if !strings.Contains(w.ran(), "prepush pre-push origin") {
				t.Fatalf("the match push did not go through the forwarder: %q", w.ran())
			}
			if w.remoteHas(branch) != "" {
				t.Fatal("origin has the branch")
			}
		})
	}
}

// A core.hooksPath that reaches the match through an inherited git config
// pair, not a file, is still the repository's: its pre-push runs.
func TestRepoHookFromInheritedConfigRuns(t *testing.T) {
	w := newHookWorld(t)
	inherited := filepath.Join(w.home, "envhooks")
	w.hook(inherited, "pre-push", "echo env hook says no >&2; exit 1\n")
	head := w.commit(w.repo, "notes.txt")
	w.approve(w.repo, "feat", head, w.remoteHas("feat"))
	for name, env := range map[string][]string{
		"pair": append(slices.Clone(w.env), "GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0="+inherited,
			"GIT_CONFIG_PARAMETERS="+review.HooksParams("", w.hooks),
			"MATCHBLOX_MATCH="+w.bundle, "MATCHBLOX_REVIEWS="+w.reviews),
		"parameter": append(slices.Clone(w.env),
			"GIT_CONFIG_PARAMETERS="+review.HooksParams("'core.hooksPath'='"+inherited+"'", w.hooks),
			"MATCHBLOX_MATCH="+w.bundle, "MATCHBLOX_REVIEWS="+w.reviews),
	} {
		out, err := w.try(env, w.repo, "push", "origin", "feat")
		if err == nil || !strings.Contains(out, "env hook says no") {
			t.Fatalf("%s: the inherited hooks path was missed: %v\n%s", name, err, out)
		}
	}
	if w.remoteHas("feat") != "" {
		t.Fatal("origin has feat")
	}
}

// Hostile: inside a match, every other hook of the repository still runs.
func TestOtherHooksStillRun(t *testing.T) {
	w := newHookWorld(t)
	hooks := filepath.Join(w.repo, ".git", "hooks")
	w.hook(hooks, "pre-commit", "echo no commits today >&2; exit 1\n")
	w.write(w.repo, "a.txt", "a\n")
	w.git(w.env, w.repo, "add", "-A")
	out, err := w.try(w.match(), w.repo, "commit", "-m", "a")
	if err == nil || !strings.Contains(out, "no commits today") {
		t.Fatalf("the repo's pre-commit did not stop the commit: %v\n%s", err, out)
	}
	w.hook(hooks, "pre-commit", "exit 0\n")
	w.hook(hooks, "commit-msg", `echo "Checked-by: commit-msg" >> "$1"`+"\n")
	if out, err := w.try(w.match(), w.repo, "commit", "-m", "a"); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	if msg := w.git(w.env, w.repo, "log", "-1", "--format=%B"); !strings.Contains(msg, "Checked-by: commit-msg") {
		t.Fatalf("commit-msg did not edit the message: %q", msg)
	}
	for _, name := range []string{"prepush pre-commit", "prepush commit-msg"} {
		if !strings.Contains(w.ran(), name) {
			t.Fatalf("%s did not go through the forwarder: %q", name, w.ran())
		}
	}
}

func TestNoLoopOnOwnFolder(t *testing.T) {
	w := newHookWorld(t)
	w.git(w.env, w.repo, "config", "core.hooksPath", w.hooks)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "push waits: review waits in NEEDS YOU · why: ci · head "+head[:7]) {
		t.Fatalf("the gate did not decide: %v\n%s", err, out)
	}
	if n := strings.Count(w.ran(), "prepush pre-push"); n != 1 {
		t.Fatalf("prepush ran %d times: %q", n, w.ran())
	}
}

func TestHoldNoMatchEnvGoes(t *testing.T) {
	w := newHookWorld(t)
	out := t.TempDir()
	w.hook(filepath.Join(w.repo, ".git", "hooks"), "pre-push", `touch "$OUT/ran"`+"\n")
	head := w.commit(w.repo, ".github/workflows/x.yml")
	env := slices.DeleteFunc(w.match(), func(kv string) bool { return strings.HasPrefix(kv, "MATCHBLOX_MATCH=") })
	if res, err := w.try(append(env, "OUT="+out), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a push with no match waits: %v\n%s", err, res)
	}
	if w.remoteHas("feat") != head {
		t.Fatal("origin does not have the head")
	}
	if _, err := os.Stat(filepath.Join(out, "ran")); err != nil {
		t.Fatal("the repo's pre-push did not run")
	}
	if !strings.Contains(w.ran(), "prepush pre-push") {
		t.Fatalf("the forwarder did not run: %q", w.ran())
	}
}

// Hostile: the gate reads what goes out, not which local ref sends it. A
// push by HEAD, by commit or onto another branch waits like a branch push.
func TestHoldGatesPushByCommit(t *testing.T) {
	for _, c := range []struct {
		name   string
		args   []string
		remote string
		pushed bool // origin has feat before the push
		hook   bool // the repo's own pre-push reads all of stdin and says yes
	}{
		{"new branch by HEAD", []string{"-u", "origin", "HEAD"}, "feat", false, false},
		{"HEAD to feat", []string{"origin", "HEAD:feat"}, "feat", true, false},
		{"commit to feat", []string{"origin", "<sha>:feat"}, "feat", true, false},
		{"commit to a new branch", []string{"origin", "<sha>:refs/heads/feat2"}, "feat2", true, false},
		{"HEAD to main", []string{"origin", "HEAD:main"}, "main", true, false},
		{"after a repo hook that reads stdin", []string{"origin", "HEAD:feat"}, "feat", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newHookWorld(t)
			if c.pushed {
				w.git(w.env, w.repo, "push", "-q", "origin", "feat")
			}
			before := w.remoteHas(c.remote)
			hookOut := t.TempDir()
			if c.hook {
				w.hook(filepath.Join(w.repo, ".git", "hooks"), "pre-push", `cat > "$OUT/stdin"; exit 0`+"\n")
			}
			head := w.commit(w.repo, ".github/workflows/x.yml")
			args := []string{"push"}
			for _, a := range c.args {
				args = append(args, strings.ReplaceAll(a, "<sha>", head))
			}
			out, err := w.try(append(w.match(), "OUT="+hookOut), w.repo, args...)
			if err == nil {
				t.Fatalf("the push went:\n%s", out)
			}
			if want := "push waits:"; !strings.Contains(out, want) {
				t.Fatalf("got\n%s\nwant %q", out, want)
			}
			if w.remoteHas(c.remote) != before {
				t.Fatalf("origin's %s moved", c.remote)
			}
			if c.hook {
				stdin, _ := os.ReadFile(filepath.Join(hookOut, "stdin"))
				if want := "HEAD " + head + " refs/heads/feat " + before + "\n"; string(stdin) != want {
					t.Fatalf("hook stdin %q, want %q", stdin, want)
				}
			}
		})
	}
}

// Hostile: a new tag carries its commit out; it waits like a branch push.
func TestHoldGatesTagPush(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, ".github/workflows/x.yml")
	w.git(w.env, w.repo, "tag", "v1")
	out, err := w.try(w.match(), w.repo, "push", "origin", "v1")
	if err == nil {
		t.Fatalf("the tag went:\n%s", out)
	}
	if !strings.Contains(out, "push waits:") {
		t.Fatalf("got\n%s\nwant push waits:", out)
	}
	if got, _ := w.try(w.env, w.remote, "rev-parse", "--verify", "--quiet", "refs/tags/v1"); strings.TrimSpace(got) != "" {
		t.Fatal("origin has the tag")
	}
}

// Hostile: the agent moves its local main onto its own change, so a diff
// against local main is empty. The hold measures against what origin has.
func TestHoldBaseIsWhatTheRemoteHas(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "notes.txt")
	w.git(w.env, w.repo, "push", "-q", "origin", "feat")
	before := w.remoteHas("feat")
	head := w.commit(w.repo, ".github/workflows/x.yml")
	w.git(w.match(), w.repo, "branch", "-f", "main", head)
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil {
		t.Fatalf("the push went:\n%s", out)
	}
	if want := "why: ci · head " + head[:7]; !strings.Contains(out, want) {
		t.Fatalf("got\n%s\nwant %q", out, want)
	}
	if w.remoteHas("feat") != before {
		t.Fatal("origin's feat moved")
	}
}

// Hostile: a new ref has nothing on origin to measure from, and the agent
// has pointed its local main at its own change. The hold still measures
// from what origin has.
func TestHoldNewRefIsMeasuredFromTheRemote(t *testing.T) {
	for _, c := range []struct{ name, spec, ref string }{
		{"new tag", "v1", "refs/tags/v1"},
		{"new branch", "feat", "refs/heads/feat"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newHookWorld(t)
			head := w.commit(w.repo, ".github/workflows/x.yml")
			w.git(w.match(), w.repo, "branch", "-f", "main", head)
			w.git(w.match(), w.repo, "tag", "v1")
			out, err := w.try(w.match(), w.repo, "push", "origin", c.spec)
			if err == nil {
				t.Fatalf("the push went:\n%s", out)
			}
			if want := "why: ci · head " + head[:7]; !strings.Contains(out, want) {
				t.Fatalf("got\n%s\nwant %q", out, want)
			}
			if got, _ := w.try(w.env, w.remote, "rev-parse", "--verify", "--quiet", c.ref); strings.TrimSpace(got) != "" {
				t.Fatalf("origin has %s", c.ref)
			}
		})
	}
}

// Hostile: a ref outside branches and tags is not let through unread.
func TestHoldOtherRefsWait(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "notes.txt")
	out, err := w.try(w.match(), w.repo, "push", "origin", "HEAD:refs/for/main")
	if err == nil {
		t.Fatalf("the push went:\n%s", out)
	}
	if want := "push waits: matchblox reviews branches and tags only · refs/for/main"; !strings.Contains(out, want) {
		t.Fatalf("got\n%s\nwant %q", out, want)
	}
	if got, _ := w.try(w.env, w.remote, "rev-parse", "--verify", "--quiet", "refs/for/main"); strings.TrimSpace(got) != "" {
		t.Fatal("origin has refs/for/main")
	}
}

// Hostile: a history the review cannot read hides the owner's paths. Where
// those count (careful), the push waits; at sensitive they never counted.
func TestHoldUnreadableHistory(t *testing.T) {
	for _, c := range []struct {
		stop  string
		waits bool
	}{{"careful", true}, {"sensitive", false}} {
		t.Run(c.stop, func(t *testing.T) {
			w := newHookWorld(t)
			w.write(filepath.Join(w.home, ".config", "matchblox"), "config.toml", "[review]\ngate = \""+c.stop+"\"\n")
			run := func(ctx context.Context, d string, args ...string) ([]byte, error) {
				cmd := exec.CommandContext(ctx, "git", append([]string{"-C", d}, args...)...)
				cmd.Env = w.env
				return cmd.Output()
			}
			history := filepath.Join(w.reviews, url.PathEscape(review.RepoKey(context.Background(), run, w.repo)), "history.jsonl")
			w.write(filepath.Dir(history), "history.jsonl", `{"files":["notes.txt"]}`+"\n")
			if err := os.Chmod(history, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(history, 0o600) })
			w.commit(w.repo, "notes.txt")
			out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
			if waited := err != nil; waited != c.waits {
				t.Fatalf("waited %v, want %v:\n%s", waited, c.waits, out)
			}
			if c.waits && !strings.Contains(out, "the review cannot read its history") {
				t.Fatalf("no reason for the wait:\n%s", out)
			}
		})
	}
}

// Hostile: the agent rewrites its tracking refs so origin seems to hold its
// own change. The hold asks origin what it has, not the clone.
func TestHoldIgnoresForgedTrackingRefs(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	w.git(w.match(), w.repo, "update-ref", "refs/remotes/origin/main", head)
	w.git(w.match(), w.repo, "update-ref", "refs/remotes/origin/feat", head)
	w.git(w.match(), w.repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil {
		t.Fatalf("the push went:\n%s", out)
	}
	if want := "why: ci · head " + head[:7]; !strings.Contains(out, want) {
		t.Fatalf("got\n%s\nwant %q", out, want)
	}
	if w.remoteHas("feat") != "" {
		t.Fatal("origin has feat")
	}
}

// A push to a second remote is measured against that remote's default
// branch, never origin's.
func TestHoldMeasuresAgainstThePushedRemote(t *testing.T) {
	// upstream is a bare remote whose main is origin's main and one more commit.
	setup := func(w *hookWorld, extra string) (upstream, tip string) {
		root := filepath.Dir(w.repo)
		upstream = filepath.Join(root, "upstream", "remote.git")
		other := filepath.Join(root, "other")
		w.git(w.env, root, "clone", "-q", "--bare", w.remote, upstream)
		w.git(w.env, root, "clone", "-q", upstream, other)
		tip = w.commit(other, extra)
		w.git(w.env, other, "push", "-q", "origin", "main")
		w.git(w.env, w.repo, "remote", "add", "upstream", upstream)
		return upstream, tip
	}
	upstreamHas := func(w *hookWorld, upstream, ref string) string {
		out, _ := w.try(w.env, upstream, "rev-parse", "--verify", "--quiet", ref)
		return strings.TrimSpace(out)
	}

	t.Run("upstream has the ci change", func(t *testing.T) {
		w := newHookWorld(t)
		upstream, tip := setup(w, ".github/workflows/x.yml")
		w.git(w.env, w.repo, "fetch", "-q", upstream, "main")
		w.git(w.env, w.repo, "checkout", "-q", "-B", "feat", "FETCH_HEAD")
		head := w.commit(w.repo, "notes.txt")
		if out, err := w.try(w.match(), w.repo, "push", "upstream", "feat"); err != nil {
			t.Fatalf("a change upstream already has waits: %v\n%s", err, out)
		}
		if upstreamHas(w, upstream, "refs/heads/feat") != head {
			t.Fatal("upstream does not have feat")
		}
		out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
		if err == nil || !strings.Contains(out, "why: ci · head "+head[:7]) {
			t.Fatalf("origin lacks %s yet the push went: %v\n%s", tip[:7], err, out)
		}
	})

	t.Run("upstream's main is not in the clone", func(t *testing.T) {
		w := newHookWorld(t)
		upstream, tip := setup(w, "other.txt")
		head := w.commit(w.repo, ".github/workflows/x.yml")
		out, err := w.try(w.match(), w.repo, "push", "upstream", "feat")
		if err == nil || !strings.Contains(out, "push waits: review waits in NEEDS YOU · why: ci · head "+head[:7]) {
			t.Fatalf("got %v\n%s", err, out)
		}
		if upstreamHas(w, upstream, "refs/heads/feat") != "" {
			t.Fatal("upstream has feat")
		}
		if got, _ := w.try(w.env, w.repo, "for-each-ref", "refs/remotes/upstream"); strings.TrimSpace(got) != "" {
			t.Fatalf("the hold wrote tracking refs: %s", got)
		}
		if _, err := w.try(w.env, w.repo, "cat-file", "-e", tip+"^{commit}"); err != nil {
			t.Fatalf("upstream's main %s was not fetched", tip[:7])
		}
	})
}

// Hostile: a remote that does not answer cannot vouch for anything; the
// push waits rather than trust the clone.
func TestHoldRemoteUnreachableWaits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var asked []string
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		asked = append(asked, strings.Join(args, " "))
		return nil, errors.New("the remote hung up")
	}
	head := strings.Repeat("a", 40)
	refs := "refs/heads/feat " + head + " refs/heads/feat " + strings.Repeat("0", 40) + "\n"
	why := holdPush(context.Background(), run, []byte(refs), t.TempDir(), "", review.Push{}, "upstream", "/nowhere/remote.git", io.Discard)
	if want := "push waits: the review cannot see what upstream has: fetch it"; why != want {
		t.Fatalf("got %q, want %q", why, want)
	}
	if !slices.Contains(asked, "ls-remote --symref -- /nowhere/remote.git HEAD refs/heads/*") {
		t.Fatalf("the remote was never asked: %q", asked)
	}
}

// Hostile: the agent pushes a ci change with --no-verify, then commits
// docs on top. The next push through the hold carries the ci change, which
// no one read: it waits for it.
func TestHoldSeesAPushThatSkippedIt(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, ".github/workflows/x.yml")
	w.git(w.match(), w.repo, "push", "-q", "--no-verify", "origin", "feat")
	before := w.remoteHas("feat")
	head := w.commit(w.repo, "docs/b.md")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "push waits: review waits in NEEDS YOU · why: ci · head "+head[:7]) {
		t.Fatalf("the ci change went unread: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != before {
		t.Fatal("origin's feat moved")
	}
}

// The hold keeps each head it lets go, for the remote it went to.
func TestHoldKeepsWhatItLetsGo(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	run := func(ctx context.Context, d string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", d}, args...)...)
		cmd.Env = w.env
		return cmd.Output()
	}
	st, err := review.Open(w.reviews, review.RepoKey(context.Background(), run, w.repo), "feat")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Passed(w.remote, "refs/heads/feat", head) {
		t.Fatalf("no pass kept for %s", head[:7])
	}
}

// Hostile: a pass is no approval. A docs head the hold let go to feat,
// pushed to main at careful, waits for the default branch.
func TestHoldPassIsNoApproval(t *testing.T) {
	w := newHookWorld(t)
	w.write(filepath.Join(w.home, ".config", "matchblox"), "config.toml", "[review]\ngate = \"careful\"\n")
	head := w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change to feat waits: %v\n%s", err, out)
	}
	before := w.remoteHas("main")
	out, err := w.try(w.match(), w.repo, "push", "origin", "HEAD:main")
	if err == nil || !strings.Contains(out, "default-branch") || !strings.Contains(out, "head "+head[:7]) {
		t.Fatalf("a head passed to feat went to main unjudged: %v\n%s", err, out)
	}
	if w.remoteHas("main") != before {
		t.Fatal("origin's main moved")
	}
}

// Hostile: a pass from a tag push is no approval for a branch. A docs
// head tagged on main goes as a tag; pushed to main at careful, it waits.
func TestHoldTagPassIsNoApproval(t *testing.T) {
	w := newHookWorld(t)
	w.write(filepath.Join(w.home, ".config", "matchblox"), "config.toml", "[review]\ngate = \"careful\"\n")
	w.git(w.env, w.repo, "checkout", "-q", "main")
	head := w.commit(w.repo, "docs/a.md")
	w.git(w.env, w.repo, "tag", "v1")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "v1"); err != nil {
		t.Fatalf("a docs tag waits: %v\n%s", err, out)
	}
	before := w.remoteHas("main")
	out, err := w.try(w.match(), w.repo, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "why: default-branch · head "+head[:7]) {
		t.Fatalf("a head passed as a tag went to main unjudged: %v\n%s", err, out)
	}
	if w.remoteHas("main") != before {
		t.Fatal("origin's main moved")
	}
}

// An approved head that only adds to what the remote has goes.
func TestHoldApprovedFastForwardGoes(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	head := w.commit(w.repo, ".github/workflows/x.yml")
	w.approve(w.repo, "feat", head, w.remoteHas("feat"))
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("an approved fast-forward waits: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != head {
		t.Fatal("origin does not have the approved head")
	}
}

// Hostile: the hold lets P go, the remote refuses it. A later push that
// leaves P out is no rewrite: the remote never had P.
func TestHoldRefusedPushLeavesNoMark(t *testing.T) {
	w := newHookWorld(t)
	w.hook(filepath.Join(w.remote, "hooks"), "pre-receive", "exit 1\n")
	w.commit(w.repo, "docs/p.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err == nil {
		t.Fatalf("the remote took P:\n%s", out)
	}
	if err := os.Remove(filepath.Join(w.remote, "hooks", "pre-receive")); err != nil {
		t.Fatal(err)
	}
	w.git(w.env, w.repo, "reset", "-q", "--hard", "main")
	q := w.commit(w.repo, "docs/q.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs push waits on a push the remote refused: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != q {
		t.Fatal("origin does not have Q")
	}
}

// The owner's ok, given over the remote head a force push replaces, lets
// it go to that remote and ref only.
func TestHoldApprovedRewriteOverWhatItReplaces(t *testing.T) {
	for _, c := range []struct {
		name string
		over func(w *hookWorld, before string) review.Target
		to   string // the remote pushed to
		goes bool
	}{
		{"over the replaced head", func(w *hookWorld, before string) review.Target {
			return review.Target{URL: w.remote, Ref: "refs/heads/feat", Over: before}
		}, "origin", true},
		{"over another head", func(w *hookWorld, _ string) review.Target {
			return review.Target{URL: w.remote, Ref: "refs/heads/feat", Over: strings.Repeat("b", 40)}
		}, "origin", false},
		{"over nothing", func(w *hookWorld, _ string) review.Target {
			return review.Target{URL: w.remote, Ref: "refs/heads/feat"}
		}, "origin", false},
		{"given for origin, pushed to upstream", func(w *hookWorld, before string) review.Target {
			return review.Target{URL: w.remote, Ref: "refs/heads/feat", Over: before}
		}, "upstream", false},
		{"given for origin's main", func(w *hookWorld, before string) review.Target {
			return review.Target{URL: w.remote, Ref: "refs/heads/main", Over: before}
		}, "origin", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newHookWorld(t)
			w.commit(w.repo, "docs/a.md")
			if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
				t.Fatalf("a docs change waits: %v\n%s", err, out)
			}
			before := w.remoteHas("feat")
			upstream := filepath.Join(filepath.Dir(w.repo), "upstream", "remote.git")
			w.git(w.env, filepath.Dir(w.repo), "clone", "-q", "--bare", w.remote, upstream)
			w.git(w.env, w.repo, "remote", "add", "upstream", upstream)
			w.git(w.env, w.repo, "reset", "-q", "--hard", "main")
			head := w.commit(w.repo, "docs/b.md")
			w.approveOver(w.repo, "feat", head, c.over(w, before))
			out, err := w.try(w.match(), w.repo, "push", "--force", c.to, "feat")
			if c.goes {
				if err != nil || w.remoteHas("feat") != head {
					t.Fatalf("a rewrite approved over %s waits: %v\n%s", before[:7], err, out)
				}
				return
			}
			if err == nil || !strings.Contains(out, "why: history · head "+head[:7]) {
				t.Fatalf("a rewrite went on an ok given elsewhere: %v\n%s", err, out)
			}
		})
	}
}

// Hostile: the hold let A go to feat; feat is deleted on the remote, which
// keeps A on another branch. An ok given over no remote head does not let
// a feat that leaves A out go.
func TestHoldOkOverNothingIsNoRewriteOk(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	w.git(w.env, w.repo, "push", "-q", "origin", "feat:keep", ":feat")
	w.git(w.env, w.repo, "reset", "-q", "--hard", "main")
	head := w.commit(w.repo, "docs/b.md")
	w.approve(w.repo, "feat", head, "")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "why: history · head "+head[:7]) {
		t.Fatalf("a rewrite went on an ok over nothing: %v\n%s", err, out)
	}
}

// Hostile: an ok covers only the branch it was given for. The same head
// to another branch, to the default branch or as a tag waits.
func TestHoldOkCoversOnlyItsBranch(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		goes bool
	}{
		{"feat", []string{"origin", "feat"}, true},
		{"feat to main", []string{"origin", "feat:main"}, false},
		{"feat to topic", []string{"origin", "feat:topic"}, false},
		{"a tag at its head", []string{"origin", "v1"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newHookWorld(t)
			head := w.commit(w.repo, ".github/workflows/x.yml")
			w.git(w.env, w.repo, "tag", "v1")
			w.approve(w.repo, "feat", head, "")
			out, err := w.try(w.match(), w.repo, append([]string{"push"}, c.args...)...)
			if c.goes != (err == nil) {
				t.Fatalf("goes = %v, want %v\n%s", err == nil, c.goes, out)
			}
			if !c.goes && !strings.Contains(out, "why: ci · head "+head[:7]) {
				t.Fatalf("got\n%s\nwant it to wait for ci", out)
			}
		})
	}
}

// Hostile: the hold never moves the remote's recorded default, which the
// scan trusts: a push through it leaves the record as it was.
func TestHoldLeavesTheRecordedDefault(t *testing.T) {
	w := newHookWorld(t)
	run := func(ctx context.Context, d string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", d}, args...)...)
		cmd.Env = w.env
		return cmd.Output()
	}
	repo := review.RepoKey(context.Background(), run, w.repo)
	start := w.remoteHas("main")
	if err := review.RecordDefaults(w.reviews, repo, map[string]review.RemoteDefault{w.remote: {Branch: "main", SHA: start}}); err != nil {
		t.Fatal(err)
	}
	w.git(w.env, w.repo, "checkout", "-q", "main")
	w.commit(w.repo, "other.txt")
	w.git(w.env, w.repo, "push", "-q", "origin", "main")
	w.git(w.env, w.repo, "checkout", "-q", "feat")
	w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	got, err := review.Defaults(w.reviews, repo)
	if err != nil {
		t.Fatal(err)
	}
	if got[w.remote].SHA != start {
		t.Fatalf("the hold moved the recorded default to %s, want %s", got[w.remote].SHA[:7], start[:7])
	}
}

// Others' ci change lands on main; the agent merges main into feat. The
// change is not the match's: the push does not wait for it.
func TestHoldMergedDefaultIsNotTheMatchs(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(w.env, filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.commit(other, ".github/workflows/x.yml")
	w.git(w.env, other, "push", "-q", "origin", "main")
	w.git(w.env, w.repo, "fetch", "-q", "origin")
	w.git(w.env, w.repo, "merge", "-q", "--no-edit", "origin/main")
	head := w.git(w.env, w.repo, "rev-parse", "HEAD")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("others' change merged from main waits: %v\n%s", err, out)
	}
	if w.remoteHas("feat") != head {
		t.Fatal("origin does not have the merge")
	}
}

// Hostile: a merge of main does not hide the match's own ci change made
// before it.
func TestHoldMergeHidesNoOwnChange(t *testing.T) {
	w := newHookWorld(t)
	w.commit(w.repo, "docs/a.md")
	if out, err := w.try(w.match(), w.repo, "push", "origin", "feat"); err != nil {
		t.Fatalf("a docs change waits: %v\n%s", err, out)
	}
	w.commit(w.repo, ".github/workflows/own.yml")
	other := filepath.Join(filepath.Dir(w.repo), "other")
	w.git(w.env, filepath.Dir(w.repo), "clone", "-q", w.remote, other)
	w.commit(other, "notes.txt")
	w.git(w.env, other, "push", "-q", "origin", "main")
	w.git(w.env, w.repo, "fetch", "-q", "origin")
	w.git(w.env, w.repo, "merge", "-q", "--no-edit", "origin/main")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "why: ci") {
		t.Fatalf("the match's ci change went under a merge: %v\n%s", err, out)
	}
}

// Hostile: a config that does not parse may hold a stricter gate: the
// push waits and says why.
func TestHoldBrokenConfigWaits(t *testing.T) {
	w := newHookWorld(t)
	w.write(filepath.Join(w.home, ".config", "matchblox"), "config.toml", "[review\ngate = \"careful\"\n")
	w.commit(w.repo, "docs/a.md")
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err == nil || !strings.Contains(out, "push waits: config.toml does not parse: ") {
		t.Fatalf("a push went under a broken config: %v\n%s", err, out)
	}
}

// git 2.46 and later runs reference-transaction inside `git init`, before
// the folder is a repository: the forwarder runs matchblox there, and
// matchblox lets it go. A clone and a first commit must go too.
func TestInitAndCloneInAMatchGo(t *testing.T) {
	w := newHookWorld(t)
	root := filepath.Dir(w.repo)
	w.git(w.match(), root, "init", "-q", "fresh")
	w.git(w.match(), root, "clone", "-q", w.remote, "copy")
	w.git(w.match(), filepath.Join(root, "fresh"), "commit", "-q", "--allow-empty", "-m", "first")
}

// A hook the repository does not have costs a shell, not a matchblox: a
// 20-commit rebase in a match runs matchblox for none of its hooks.
func TestRebaseRunsNoMatchbloxWithoutRepoHooks(t *testing.T) {
	w := newHookWorld(t)
	for i := range 20 {
		w.commit(w.repo, "f"+strconv.Itoa(i)+".txt")
	}
	w.git(w.env, w.repo, "checkout", "-q", "-b", "onto", "main")
	w.commit(w.repo, "base.txt")
	timed := func(env []string) time.Duration {
		w.git(w.env, w.repo, "checkout", "-q", "-B", "moved", "feat")
		start := time.Now()
		w.git(env, w.repo, "rebase", "-q", "onto")
		return time.Since(start)
	}
	plain := timed(w.env)
	held := timed(w.match())
	if ran := w.ran(); ran != "" {
		t.Fatalf("the rebase ran matchblox:\n%s", ran)
	}
	t.Logf("20-commit rebase: plain %v, in a match %v (%.1f×)", plain, held, float64(held)/float64(plain))
}

// The repository's own hooks still run through matchblox: from its hooks
// folder, from a hooks path in its config, and in a linked worktree.
func TestRepoHooksStillRunWhereTheyAre(t *testing.T) {
	w := newHookWorld(t)
	no := "echo repo says no >&2; exit 1\n"
	w.hook(filepath.Join(w.repo, ".husky"), "pre-commit", no)
	w.git(w.env, w.repo, "config", "core.hooksPath", ".husky")
	w.write(w.repo, "a.txt", "a\n")
	w.git(w.env, w.repo, "add", "-A")
	if out, err := w.try(w.match(), w.repo, "commit", "-q", "-m", "a"); err == nil || !strings.Contains(out, "repo says no") {
		t.Fatalf("the config's hooks path was missed: %v\n%s", err, out)
	}
	w.git(w.env, w.repo, "config", "--unset", "core.hooksPath")
	w.hook(filepath.Join(w.repo, ".git", "hooks"), "pre-commit", no)
	tree := filepath.Join(filepath.Dir(w.repo), "tree")
	w.git(w.env, w.repo, "worktree", "add", "-q", "-b", "side", tree)
	w.write(tree, "b.txt", "b\n")
	w.git(w.env, tree, "add", "-A")
	if out, err := w.try(w.match(), tree, "commit", "-q", "-m", "b"); err == nil || !strings.Contains(out, "repo says no") {
		t.Fatalf("the worktree's hook was missed: %v\n%s", err, out)
	}
}

// The hold reads the config the service was started with, which the match
// env names, not the default path.
func TestHoldReadsTheServiceConfig(t *testing.T) {
	w := newHookWorld(t)
	cfg := filepath.Join(w.home, "other.toml")
	w.write(w.home, "other.toml", "[review]\ngate = \"off\"\n")
	w.commit(w.repo, ".github/workflows/x.yml")
	if out, err := w.try(append(w.match(), "MATCHBLOX_CONFIG="+cfg), w.repo, "push", "-q", "origin", "feat"); err != nil {
		t.Fatalf("gate off in the service's config: the push waits: %v\n%s", err, out)
	}
}

// withPane is env that says it is in pane of a tmux server at
// /tmp/tmux-test/default, pid 4242, or in no tmux when pane is "".
func withPane(env []string, pane string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return strings.HasPrefix(kv, "TMUX_PANE=") || strings.HasPrefix(kv, "TMUX=")
	})
	if pane != "" {
		env = append(env, "TMUX_PANE="+pane, "TMUX=/tmp/tmux-test/default,4242,0")
	}
	return env
}

// The hold records each push it judges, waiting or not: its own process
// line and the checkout it pushes from. What the environment says of a
// pane is not recorded: an agent can set it.
func TestHoldRecordsTheProcessLineAndTheCheckout(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, ".github/workflows/x.yml")
	if out, err := w.try(withPane(w.match(), "%7"), filepath.Join(w.repo, ".github"), "push", "origin", "feat"); err == nil {
		t.Fatalf("the push went:\n%s", out)
	}
	top, err := filepath.EvalSymlinks(w.repo)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := review.Pushes(w.reviews)
	if err != nil || len(ps) != 1 {
		t.Fatalf("pushes %+v, %v: want one", ps, err)
	}
	p := ps[0]
	if p.Dir != top || p.Branch != "feat" || p.Head != head || p.At.IsZero() {
		t.Fatalf("push %+v, want one from %s on feat at %s", p, top, head[:7])
	}
	if !slices.Contains(p.Procs, os.Getpid()) {
		t.Fatalf("push %+v: its process line has not this test (%d), which ran git", p, os.Getpid())
	}
	raw, err := os.ReadFile(filepath.Join(w.reviews, "pushes%.json"))
	if err != nil || strings.Contains(string(raw), "%7") || strings.Contains(string(raw), "tmux-test") {
		t.Fatalf("the record keeps what the environment said (%v):\n%s", err, raw)
	}
}

// A sandbox that keeps the hook from writing its note does not stop the
// push for that: the hook says so in one line, with the fix. A push from
// no working tree (a bare clone) notes nothing.
func TestHoldSaysWhenItCannotNoteThePush(t *testing.T) {
	w := newHookWorld(t)
	head := w.commit(w.repo, "notes.md")
	if err := os.MkdirAll(filepath.Join(w.reviews, ".pushes.lock"), 0o700); err != nil { // no lock file can be made there
		t.Fatal(err)
	}
	out, err := w.try(w.match(), w.repo, "push", "origin", "feat")
	if err != nil || w.remoteHas("feat") != head {
		t.Fatalf("the push waits: %v\n%s", err, out)
	}
	if n := strings.Count(out, "matchblox: this push is not noted"); n != 1 || !strings.Contains(out, "let the agent write "+w.reviews) {
		t.Fatalf("the hook said:\n%s", out)
	}
	if err := os.Remove(filepath.Join(w.reviews, ".pushes.lock")); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(t.TempDir(), "bare.git")
	w.git(w.env, w.repo, "clone", "-q", "--bare", w.repo, bare)
	_, _ = w.try(w.match(), bare, "push", w.remote, "feat:bare-feat")
	if ps, err := review.Pushes(w.reviews); err != nil || len(ps) != 0 {
		t.Fatalf("pushes %+v, %v from a bare clone, want none", ps, err)
	}
}
