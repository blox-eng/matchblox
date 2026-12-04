package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/transport"
)

// prepush is what each forwarder of a match's hooks folder runs: the
// repository's own hook of that name first, with git's args and stdin,
// then, for a pre-push of a match, the gate. It answers with the exit code.
// The service judges the push; with none, only the default branch waits.
func prepush(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "matchblox prepush: needs a hook name")
		return 1
	}
	name, args := args[0], args[1:]
	ctx := context.Background()
	gate := name == "pre-push" && getenv("MATCHBLOX_MATCH") != ""
	var in []byte
	if gate {
		var err error
		if in, err = io.ReadAll(stdin); err != nil {
			_, _ = fmt.Fprintln(stderr, "matchblox prepush:", err)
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
	if why := holdPush(ctx, agentGit, in, transport.SocketPath(), remoteName, remoteURL); why != "" {
		_, _ = fmt.Fprintln(stderr, why)
		return 1
	}
	return 0
}

// agentGit runs git as the agent whose push this is, in its own clone:
// the hook asks the remote and fetches, which the reader does not.
func agentGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // argv, never a shell string
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	return cmd.Output()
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
		_, _ = fmt.Fprintf(stderr, "matchblox prepush: %s: %v\n", hook, err)
		return 1
	}
}

// ownHooksDir is the hooks folder git would use without the match's own
// core.hooksPath parameter: core.hooksPath from any config, relative to the top of
// the working tree, else the hooks of the common git folder.
func ownHooksDir(ctx context.Context) string {
	env := withoutOwnHooksParam(os.Environ())
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git with this function's own fixed args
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

// withoutOwnHooksParam is env with GIT_CONFIG_PARAMETERS less ours: a
// core.hooksPath to a folder of forwarders.
func withoutOwnHooksParam(env []string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_PARAMETERS=") })
	for _, kv := range env {
		if params, ok := strings.CutPrefix(kv, "GIT_CONFIG_PARAMETERS="); ok {
			if kept := review.WithoutForwarderParams(params); kept != "" {
				out = append(out, "GIT_CONFIG_PARAMETERS="+kept)
			}
		}
	}
	return out
}

// pushAskWait bounds the service's judgment of one push: it asks the
// remote and reads each line of the default branch.
const pushAskWait = 60 * time.Second

// noService and unreachable are why a push to the default branch waits
// when no service answers: nothing else may judge it. With its socket
// file there, the service may run where a sandbox blocks the socket.
const (
	noService   = "push waits: matchblox is not running · start it, then push again"
	unreachable = "push waits: cannot reach matchblox (a sandbox may block its socket) · start it or allow its socket, then push again"
)

// holdPush is why a match's push to the remote called name at url waits,
// "" when it goes. refs is git's pre-push stdin: one line per ref, local
// ref and sha, remote ref and sha. The service on sock judges it, as this
// process, which the kernel names to it. Before it asks, the hook brings
// the remote's default branch into the clone when the clone lacks it: the
// service reads the clone, and never fetches into it. With no service, a
// work branch goes and only a push or a delete of the default branch
// waits: main and master when the remote names none or cannot be read.
func holdPush(ctx context.Context, run gitscan.Runner, refs []byte, sock, name, url string) string {
	dir, _ := os.Getwd()
	if top, err := run(ctx, ".", "rev-parse", "--show-toplevel"); err == nil {
		dir = strings.TrimSpace(string(top))
	}
	remote, seen := review.AskRemote(ctx, run, dir, name, url)
	if sha := remote.DefaultSHA(); seen == nil && sha != "" {
		if _, err := run(ctx, dir, "cat-file", "-e", "--end-of-options", sha+"^{commit}"); err != nil {
			_, _ = run(ctx, dir, "fetch", "--no-tags", "--quiet", "--", url, "refs/heads/"+remote.DefaultBranch)
		}
	}
	var reply proto.PushReply
	err := transport.Ask(sock, pushAskWait, proto.KindPush, proto.PushAsk{Dir: dir, Remote: name, URL: url, Refs: string(refs)}, &reply)
	if err == nil {
		return reply.Why
	}
	why := unreachable
	if errors.Is(err, fs.ErrNotExist) {
		why = noService
	}
	guard := []string{remote.DefaultBranch}
	if remote.DefaultBranch == "" {
		guard = []string{"main", "master"}
	}
	sc := bufio.NewScanner(bytes.NewReader(refs))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 4 || !slices.ContainsFunc(guard, func(b string) bool { return f[2] == "refs/heads/"+b }) {
			continue
		}
		if seen != nil {
			return review.RemoteUnseen(remote) + " · only default-branch pushes wait"
		}
		return why
	}
	return ""
}
