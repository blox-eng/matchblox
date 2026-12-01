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
	var remoteName, remoteURL string
	if len(args) >= 2 {
		remoteName, remoteURL = args[0], args[1]
	}
	if why := holdPush(ctx, gitscan.Git, in, getenv("MATCHBLOX_REVIEWS"), remoteName, remoteURL); why != "" {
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

// holdPush is why a match's push to the remote called name at url waits,
// "" when it goes. refs is git's pre-push stdin: one line per ref, local
// ref and sha, remote ref and sha. What the remote has comes from the
// remote itself, never from refs the agent can move in this clone.
func holdPush(ctx context.Context, run gitscan.Runner, refs []byte, reviews, name, url string) string {
	if !filepath.IsAbs(reviews) {
		return "push waits: MATCHBLOX_REVIEWS names no reviews folder"
	}
	dir := "."
	if top, err := run(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		dir = strings.TrimSpace(string(top))
	}
	remote, err := askRemote(ctx, run, dir, name, url)
	if err != nil {
		return remoteUnseen(remote)
	}
	cfg, _ := config.Load(config.Path()) // a broken config: the default gate
	h := hold{
		run: run, dir: dir, reviews: reviews, remote: remote,
		repo:     review.RepoKey(ctx, run, dir),
		surfaces: cfg.Review.SurfacesOrDefault(),
	}
	h.stop = cfg.Review.StopFor(h.repo)
	if sha := remote.DefaultSHA(); sha != "" { // the remote's own answer: what the scan measures its default from
		_ = review.RecordDefaults(reviews, h.repo, map[string]review.RemoteDefault{remote.URL: {Branch: remote.DefaultBranch, SHA: sha}})
	}
	var passes []passed
	sc := bufio.NewScanner(bytes.NewReader(refs))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 4 {
			continue
		}
		localRef, local, remoteRef, remoteSHA := f[0], f[1], f[2], f[3]
		if local == zeroSHA {
			continue // a delete sends no change
		}
		branch, isBranch := strings.CutPrefix(remoteRef, "refs/heads/")
		if !isBranch {
			if !strings.HasPrefix(remoteRef, "refs/tags/") {
				return "push waits: matchblox reviews branches and tags only · " + remoteRef
			}
			branch = tagStore(ctx, run, dir, remote.DefaultBranch)
		}
		localBranch, _ := strings.CutPrefix(localRef, "refs/heads/")
		p, why := h.ref(ctx, branch, localBranch, local, remoteRef, remoteSHA)
		if why != "" {
			return why
		}
		passes = append(passes, p)
	}
	for _, p := range passes {
		if err := p.store.Pass(remote.URL, p.ref, p.head); err != nil {
			return "push waits: the review cannot keep that " + p.head[:7] + " went: " + err.Error()
		}
	}
	return ""
}

// passed is one line of a push the hold lets go.
type passed struct {
	store     *review.Store
	ref, head string
}

func remoteUnseen(v review.RemoteView) string {
	return "push waits: the review cannot see what " + v.Name + " has: fetch it"
}

// askRemote asks the remote at url, once, for its HEAD and branches.
func askRemote(ctx context.Context, run gitscan.Runner, dir, name, url string) (review.RemoteView, error) {
	v := review.RemoteView{Name: name, URL: url, Heads: map[string]string{}}
	if v.Name == "" {
		v.Name = "the remote"
	}
	if url == "" {
		return v, errors.New("no remote url")
	}
	out, err := run(ctx, dir, "ls-remote", "--symref", "--", url, "HEAD", "refs/heads/*")
	if err != nil {
		return v, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		left, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if target, isSym := strings.CutPrefix(left, "ref: "); isSym {
			if ref == "HEAD" {
				v.DefaultBranch, _ = strings.CutPrefix(target, "refs/heads/")
			}
			continue
		}
		if !isSHA(left) {
			return v, fmt.Errorf("ls-remote answered %q", line)
		}
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			v.Heads[branch] = left
		}
	}
	return v, nil
}

func isSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// tagStore is the review a tag push is read in: the branch checked out,
// else the remote's default branch.
func tagStore(ctx context.Context, run gitscan.Runner, dir, remoteDefault string) string {
	if out, err := run(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		if b := strings.TrimSpace(string(out)); b != "" {
			return b
		}
	}
	return remoteDefault
}

// hold is what every line of one push is decided with.
type hold struct {
	run                      gitscan.Runner
	dir, reviews, repo, stop string
	surfaces                 map[string][]string
	remote                   review.RemoteView
}

// ref decides one pre-push line: local goes to remoteRef, which the remote
// has at remoteSHA. branch names the review it is read in; the owner's ok
// in the review of localBranch, the branch it goes from, counts too. A line
// that goes comes back as the pass to keep once the whole push goes.
func (h hold) ref(ctx context.Context, branch, localBranch, local, remoteRef, remoteSHA string) (passed, string) {
	cannot := func(err error) string {
		return fmt.Sprintf("push waits: the review cannot read %s for %s: %v · head %s", branch, remoteRef, err, local[:7])
	}
	if branch == "" {
		return passed{}, cannot(errors.New("no branch to read it in"))
	}
	store, err := review.Open(h.reviews, h.repo, branch)
	if err != nil {
		return passed{}, cannot(err)
	}
	var okStores []*review.Store
	if localBranch != "" && localBranch != branch {
		other, err := review.Open(h.reviews, h.repo, localBranch)
		if err != nil {
			return passed{}, cannot(err)
		}
		okStores = append(okStores, other)
	}
	if remoteSHA == zeroSHA {
		remoteSHA = ""
	}
	j, err := review.Judge(ctx, h.run, h.dir, review.JudgeInput{
		SHA: local, Branch: branch, Ref: remoteRef, RemoteSHA: remoteSHA,
		Remote: h.remote, Repo: h.repo, Store: store, OkStores: okStores, Stop: h.stop, Surfaces: h.surfaces,
		Fetch: func(ctx context.Context) error {
			_, err := h.run(ctx, h.dir, "fetch", "--no-tags", "--quiet", "--", h.remote.URL, "refs/heads/"+h.remote.DefaultBranch)
			return err
		},
	})
	switch {
	case errors.Is(err, review.ErrUnseen):
		return passed{}, remoteUnseen(h.remote)
	case err != nil:
		return passed{}, cannot(err)
	case j.Verdict.Waits:
		labels := make([]string, len(j.Verdict.Why))
		for i, w := range j.Verdict.Why {
			labels[i] = w.Label
		}
		return passed{}, "push waits: review waits in NEEDS YOU · why: " + strings.Join(labels, ", ") + " · head " + local[:7]
	}
	head := j.Review.Head
	if j.Done {
		head = local
	}
	return passed{store: store, ref: remoteRef, head: head}, ""
}
