// Package gitread answers a closed set of git read commands in-process,
// in git's own output format, so a checkout an agent writes is read
// without running git: no program its config or attributes name runs
// (filter, textconv, external diff, signature check, file monitor, hook,
// pager), no replace ref or graft stands in for a commit, nothing is
// fetched, and nothing in the repository is written, not even the index.
//
// A repository it cannot read whole is refused before any read: a partial
// clone or a promisor remote, sha256, a format version above 1 or an
// extension it does not know. extensions.worktreeConfig is honoured.
//
// Where it answers otherwise than git: a diff uses go-git's Myers line
// diff, not --histogram, so its hunks may differ while its files, counts
// and new text agree; a rename's score is its own, near git's, and
// renames are looked for whatever diff.renames says, among at most 1000
// files a side; an abbreviated hash is always 7 digits; status reads a
// submodule's HEAD, not its own changes, and ignores
// status.showUntrackedFiles; branch names a detached HEAD "detached at"
// its commit; linked worktrees list by their folder's name; neither the
// system config nor a config include is read; a revision is a sha or a
// ref, never one with ^ or ~ after it.
package gitread

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/gitsafe"
)

// Run answers git args in dir, as a gitscan.Runner does by running git.
// A command outside the closed set is an error, never a run of git. It
// returns when ctx ends, as a killed git would, even while a read of the
// file system blocks: that read ends on its own.
func Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	type answer struct {
		out []byte
		err error
	}
	done := make(chan answer, 1)
	go func() {
		out, err := run(ctx, dir, args...)
		done <- answer{out, err}
	}()
	select {
	case a := <-done:
		return a.out, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	args, err := dropGlobals(args)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, unsupported("no command")
	}
	var out bytes.Buffer
	name, rest := args[0], args[1:]
	switch {
	case name == "check-ref-format":
		err = checkRefFormat(&out, rest)
	case name == "diff" && slices.Contains(rest, "--no-index"):
		err = noIndex(&out, dir, rest)
	default:
		cmd, ok := commands[name]
		if !ok {
			return nil, unsupported(name)
		}
		r, oerr := open(ctx, dir)
		if oerr != nil {
			return nil, oerr
		}
		err = cmd(r, &out, rest)
	}
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

var commands map[string]func(*repo, *bytes.Buffer, []string) error

func init() {
	commands = map[string]func(*repo, *bytes.Buffer, []string) error{
		"branch":       branchCmd,
		"cat-file":     catFile,
		"config":       configCmd,
		"diff":         diffCmd,
		"for-each-ref": forEachRef,
		"log":          logCmd,
		"ls-files":     lsFiles,
		"merge-base":   mergeBaseCmd,
		"reflog":       reflogCmd,
		"remote":       remoteCmd,
		"rev-list":     revListCmd,
		"rev-parse":    revParse,
		"status":       statusCmd,
		"symbolic-ref": symbolicRef,
		"worktree":     worktreeCmd,
	}
}

func unsupported(what string) error { return fmt.Errorf("gitread: unsupported: %s", what) }

// restated are the -c settings callers pass that only say what the reader
// always does: it runs no program, asks no remote and quotes no path.
var restated = func() map[string]bool {
	m := map[string]bool{}
	for i, a := range gitsafe.Args {
		if a == "-c" && i+1 < len(gitsafe.Args) {
			m[strings.ToLower(gitsafe.Args[i+1])] = true
		}
	}
	for _, kv := range []string{"core.sshCommand=false", "protocol.allow=never", "credential.helper=", "core.askPass=false", "core.quotePath=false", "core.quotepath=off"} {
		m[strings.ToLower(kv)] = true
	}
	return m
}()

// dropGlobals drops git's global options that restate the reader.
func dropGlobals(args []string) ([]string, error) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch a := args[0]; a {
		case "--no-pager", "--no-replace-objects", "--no-optional-locks":
			args = args[1:]
		case "-c":
			if len(args) < 2 || !restated[strings.ToLower(args[1])] {
				return nil, unsupported("a -c setting")
			}
			args = args[2:]
		default:
			return nil, unsupported(a)
		}
	}
	return args, nil
}

// flags are a command's parsed arguments.
type flags struct {
	on    map[string]string // each flag given, with its value
	pos   []string          // revisions in order, with --not and the like
	paths []string          // the pathspecs after "--"
}

// Kinds of flag a command takes.
const (
	flagBool  = iota // --x
	flagValue        // --x=v, or -x v
	flagPos          // kept in order among the revisions
	flagNoop         // restates the reader
)

// noops restate a diff of the reader: no colour, no program, its own
// line diff.
var noops = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--histogram"}

// parse reads args by spec; a flag spec does not name is unsupported.
func parse(args []string, spec map[string]int) (flags, error) {
	f := flags{on: map[string]string{}}
	opts := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			f.paths = args[i+1:]
			return f, nil
		case !opts || !strings.HasPrefix(a, "-") || a == "-":
			f.pos = append(f.pos, a)
			continue
		case a == "--end-of-options":
			opts = false
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		kind, ok := spec[name]
		if !ok && isCount(a) && spec["-n"] == flagValue {
			name, value, hasValue, kind, ok = "-n", a[1:], true, flagValue, true
		}
		switch {
		case !ok:
			return f, unsupported(a)
		case kind == flagNoop:
		case kind == flagPos:
			f.pos = append(f.pos, a)
		case kind == flagValue && !hasValue:
			if i+1 >= len(args) {
				return f, unsupported(a + " without a value")
			}
			i++
			f.on[name] = args[i]
		case kind == flagBool && hasValue:
			return f, unsupported(a)
		default:
			f.on[name] = value
		}
	}
	return f, nil
}

func isCount(a string) bool {
	if len(a) < 2 || a[0] != '-' {
		return false
	}
	for _, c := range a[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (f flags) has(names ...string) bool {
	for _, n := range names {
		if _, ok := f.on[n]; ok {
			return true
		}
	}
	return false
}

// spec builds a flag spec: kind, then the names of that kind.
func spec(groups ...any) map[string]int {
	m := map[string]int{}
	kind := flagBool
	for _, g := range groups {
		switch v := g.(type) {
		case int:
			kind = v
		case string:
			m[v] = kind
		case []string:
			for _, s := range v {
				m[s] = kind
			}
		}
	}
	return m
}
