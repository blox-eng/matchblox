// Package gitread answers a closed set of git read commands in-process,
// in git's own output format, so a checkout an agent writes is read
// without running git: no program its config or attributes name runs
// (filter, textconv, external diff, signature check, file monitor, hook,
// pager), no replace ref or graft stands in for a commit, nothing is
// fetched, and nothing in the repository is written, not even the index.
//
// A repository it cannot read whole, or that reads from elsewhere, is
// refused before any read: a partial clone or a promisor remote,
// alternates, a working tree set by core.worktree, sha256, a format
// version above 1 or an extension it does not know. extensions.worktreeConfig is honoured.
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
//
// It reads within limits: a blob or working-tree file over 32 MiB is a
// binary file too large to show, as git shows a big file; a command reads
// at most 256 MiB of them; a FIFO or a device in the working tree is a
// changed file, never read; a file of the git folder that is none (a
// ref, an object, a pack, the index, HEAD) is refused, opened without
// blocking. Every object read hashes to its name, or the command fails.
package gitread

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Run answers git args in dir, as a gitscan.Runner does by running git.
// A command outside the closed set is an error, never a run of git. It
// returns when ctx ends, as a killed git would. No read waits on a FIFO:
// each file of the repository is opened without blocking and read only
// when it is a regular file.
func Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	type answer struct {
		out []byte
		err error
	}
	done := make(chan answer, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- answer{nil, errors.New("gitread: the read failed")}
			}
		}()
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
		err = noIndex(ctx, &out, dir, rest)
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

// dropGlobals drops the one global option a caller passes, which only
// says what the reader always does: it quotes no path.
func dropGlobals(args []string) ([]string, error) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if len(args) < 2 || args[0] != "-c" || !strings.EqualFold(args[1], "core.quotePath=false") {
			return nil, unsupported(args[0])
		}
		args = args[2:]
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
