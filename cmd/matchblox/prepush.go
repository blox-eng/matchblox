package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
)

const zeroSHA = "0000000000000000000000000000000000000000"

// prepush is what each forwarder of a match's hooks folder runs: the
// repository's own hook of that name first, with git's args and stdin,
// then, for a pre-push of a match, the gate. It answers with the exit code.
// It never asks the service: the hold decides when the service is down.
func prepush(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "matchblox prepush: needs a hook name")
		return 1
	}
	name, args := args[0], args[1:]
	ctx := context.Background()
	gate := name == "pre-push" && getenv("MATCHBLOX_MATCH") != ""
	var in []byte
	if gate {
		var err error
		if in, err = io.ReadAll(stdin); err != nil {
			fmt.Fprintln(stderr, "matchblox prepush:", err)
			return 1
		}
		stdin = bytes.NewReader(in)
	}
	if code := runRepoHook(ctx, name, args, stdin, stdout, stderr); code != 0 {
		return code
	}
	if !gate {
		return 0
	}
	if why := holdPush(ctx, in, getenv("MATCHBLOX_REVIEWS")); why != "" {
		fmt.Fprintln(stderr, why)
		return 1
	}
	return 0
}

// runRepoHook runs the repository's own hook called name, if it has one
// that is not ours.
func runRepoHook(ctx context.Context, name string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	dir := ownHooksDir(ctx)
	if dir == "" {
		return 0
	}
	hook := filepath.Join(dir, name)
	if fi, err := os.Stat(hook); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 || review.IsForwarder(hook) {
		return 0
	}
	cmd := exec.CommandContext(ctx, hook, args...) //nolint:gosec // the hook git itself would run
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() > 0:
		return exit.ExitCode()
	default:
		fmt.Fprintf(stderr, "matchblox prepush: %s: %v\n", hook, err)
		return 1
	}
}

// ownHooksDir is the hooks folder git would use without the match's own
// git config pair: core.hooksPath from any config, relative to the top of
// the working tree, else the hooks of the common git folder.
func ownHooksDir(ctx context.Context) string {
	env := withoutOwnHooksPair(os.Environ())
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if p := git("config", "--path", "core.hooksPath"); p != "" {
		if filepath.IsAbs(p) {
			return p
		}
		top := git("rev-parse", "--show-toplevel")
		if top == "" {
			top, _ = os.Getwd()
		}
		return filepath.Join(top, p)
	}
	if common := git("rev-parse", "--path-format=absolute", "--git-common-dir"); common != "" {
		return filepath.Join(common, "hooks")
	}
	return ""
}

// withoutOwnHooksPair is env with the GIT_CONFIG pairs renumbered from 0,
// less ours: a core.hooksPath to a folder of forwarders.
func withoutOwnHooksPair(env []string) []string {
	vars := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vars[k] = v
		}
	}
	count, _ := strconv.Atoi(vars["GIT_CONFIG_COUNT"])
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_") })
	n := 0
	for i := range count {
		key := vars["GIT_CONFIG_KEY_"+strconv.Itoa(i)]
		value, ok := vars["GIT_CONFIG_VALUE_"+strconv.Itoa(i)]
		if key == "" || !ok || strings.EqualFold(key, "core.hooksPath") && review.IsForwarder(filepath.Join(value, "pre-push")) {
			continue
		}
		k := strconv.Itoa(n)
		out = append(out, "GIT_CONFIG_KEY_"+k+"="+key, "GIT_CONFIG_VALUE_"+k+"="+value)
		n++
	}
	if n > 0 {
		out = append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(n))
	}
	return out
}

// holdPush is why a match's push waits, "" when it goes. refs is git's
// pre-push stdin: one line per ref, local ref and sha, remote ref and sha.
func holdPush(ctx context.Context, refs []byte, reviews string) string {
	if !filepath.IsAbs(reviews) {
		return "push waits: MATCHBLOX_REVIEWS names no reviews folder"
	}
	run := gitscan.Git
	dir := "."
	if top, err := run(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		dir = strings.TrimSpace(string(top))
	}
	cfg, _ := config.Load(config.Path()) // a broken config: the default gate
	repo := review.RepoKey(ctx, run, dir)
	stop := cfg.Review.StopFor(repo)
	sc := bufio.NewScanner(bytes.NewReader(refs))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 4 {
			continue
		}
		local, remoteRef, remote := f[1], f[2], f[3]
		if local == zeroSHA {
			continue // a delete sends no change
		}
		branch, isBranch := strings.CutPrefix(remoteRef, "refs/heads/")
		if !isBranch {
			if !strings.HasPrefix(remoteRef, "refs/tags/") {
				return "push waits: matchblox reviews branches and tags only · " + remoteRef
			}
			branch = tagStore(ctx, run, dir)
		}
		if why := holdRef(ctx, run, dir, reviews, repo, branch, local, remoteRef, remote, stop, cfg.Review.SurfacesOrDefault()); why != "" {
			return why
		}
	}
	return ""
}

// tagStore is the review a tag push is read in: the branch checked out,
// else the remote's default branch.
func tagStore(ctx context.Context, run gitscan.Runner, dir string) string {
	if out, err := run(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		if b := strings.TrimSpace(string(out)); b != "" {
			return b
		}
	}
	return review.DefaultBranch(ctx, run, dir)
}

// holdRef decides one pre-push line: local goes to remoteRef, which origin
// has at remote. branch names the review it is read in.
func holdRef(ctx context.Context, run gitscan.Runner, dir, reviews, repo, branch, local, remoteRef, remote, stop string, surfaces map[string][]string) string {
	cannot := func(err error) string {
		return fmt.Sprintf("push waits: the review cannot read %s for %s: %v · head %s", branch, remoteRef, err, local[:7])
	}
	if branch == "" {
		return cannot(errors.New("no branch to read it in"))
	}
	store, err := review.Open(reviews, repo, branch)
	if err != nil {
		return cannot(err)
	}
	git := func(args ...string) (string, error) {
		out, err := run(ctx, dir, args...)
		return string(out), err
	}
	head, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", local+"^{commit}")
	if err != nil {
		return cannot(errors.New("it sends no commit"))
	}
	local = strings.TrimSpace(head)
	if store.Approved(local) {
		return ""
	}
	base, err := pushBase(ctx, run, dir, git, remote, local)
	if err != nil {
		return cannot(err)
	}
	r, err := review.LoadAt(ctx, run, dir, base, local)
	if err != nil {
		return cannot(err)
	}
	if remote == zeroSHA {
		if r.Commits, err = newCommits(git, local); err != nil {
			return cannot(err)
		}
	}
	r.Repo, r.Branch = repo, branch
	history, herr := store.ReadHistory()
	facts := review.FactsFor(ctx, run, dir, r, history)
	facts.NoHistory = herr != nil
	facts.Rewrites = remote != zeroSHA && !ancestor(ctx, run, dir, remote, local)
	facts.ToDefault = remoteRef == "refs/heads/"+review.DefaultBranch(ctx, run, dir)
	v := review.Decide(stop, r, facts, surfaces)
	if !v.Waits {
		return ""
	}
	labels := make([]string, len(v.Why))
	for i, w := range v.Why {
		labels[i] = w.Label
	}
	return "push waits: review waits in NEEDS YOU · why: " + strings.Join(labels, ", ") + " · head " + local[:7]
}

// pushBase is the commit a push is measured from: what origin has, never a
// local branch the agent can move. An update is measured from the ref's
// commit on origin; a new ref from where it leaves origin's default branch.
func pushBase(ctx context.Context, run gitscan.Runner, dir string, git func(args ...string) (string, error), remote, local string) (string, error) {
	if remote != zeroSHA {
		out, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", remote+"^{commit}")
		if err != nil {
			return "", fmt.Errorf("origin's %s is not in this clone: fetch it", remote[:7])
		}
		return strings.TrimSpace(out), nil
	}
	tracking := "refs/remotes/origin/" + review.DefaultBranch(ctx, run, dir)
	out, err := git("merge-base", "--end-of-options", local, tracking)
	if err != nil {
		return "", fmt.Errorf("nothing from origin to measure it from: fetch %s", strings.TrimPrefix(tracking, "refs/remotes/"))
	}
	return strings.TrimSpace(out), nil
}

// newCommits are the commits of local that origin has on no ref.
func newCommits(git func(args ...string) (string, error), local string) ([]review.Commit, error) {
	out, err := git("log", "--reverse", "--format=%h%x00%s", "--not", "--remotes=origin", "--not", "--end-of-options", local)
	if err != nil {
		return nil, err
	}
	var commits []review.Commit
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if hash, subject, ok := strings.Cut(line, "\x00"); ok {
			commits = append(commits, review.Commit{Hash: hash, Subject: subject})
		}
	}
	return commits, nil
}

// ancestor: commit a is in b's history. A commit this clone does not have
// is not: the push would replace what origin has.
func ancestor(ctx context.Context, run gitscan.Runner, dir, a, b string) bool {
	_, err := run(ctx, dir, "merge-base", "--is-ancestor", "--end-of-options", a, b)
	return err == nil
}
