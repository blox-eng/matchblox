package review

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/gitscan"
)

// ErrUnseen means the clone lacks the remote's default branch, which the
// judgment is measured from: fetch it.
var ErrUnseen = errors.New("fetch first: this clone lacks the remote's default branch")

// ErrNoHistory is a branch that shares no commit with the remote's default
// branch: no change against it to review.
var ErrNoHistory = errors.New("it shares no history")

// maxWalk is how far back Judge looks for an approved or passed ancestor.
const maxWalk = 5000

// RemoteView is what a remote has: the branch its HEAD names and the commit
// of each branch, as the service asked the remote.
type RemoteView struct {
	Name, URL     string            // URL keys the store's passes
	DefaultBranch string            // "" when unknown
	Heads         map[string]string // commit by branch name
}

func (v RemoteView) DefaultSHA() string { return v.Heads[v.DefaultBranch] }

// JudgeInput is one head to judge for one ref of one remote.
type JudgeInput struct {
	SHA       string // the commit that goes, or went, to Ref
	Branch    string // the review it is read in
	Ref       string // refs/heads/<name> or refs/tags/<name> on the remote
	RemoteSHA string // what the remote has at Ref, "" none
	Remote    RemoteView
	Repo      string
	Store     *Store
	Stop      string
	Surfaces  map[string][]string
	// Held are commits the remote is known to have held at Ref, as the
	// service saw it: a pass to one of them was taken.
	Held []string
	// Passes are the heads the hold let go to Ref on Remote, oldest first,
	// from the service's records.
	Passes []string
}

// Judgment is the gate's answer for one head. Done: nothing was measured,
// because the owner approved the head and it adds to what the remote has
// or replaces the remote head the ok was given over,
// or because it is what the remote has and the hold let it go there.
type Judgment struct {
	Review  Review
	Verdict Verdict
	Done    bool
}

// Judge measures in.SHA from the newer of its newest ancestor that is
// approved or that the hold let go to in.Ref, and where it leaves the
// remote's default branch, and decides if it waits. The pre-push hold and the service's scan
// both decide with it.
func Judge(ctx context.Context, run gitscan.Runner, dir string, in JudgeInput) (Judgment, error) {
	git := func(args ...string) (string, error) {
		out, err := run(ctx, dir, args...)
		return strings.TrimSpace(string(out)), err
	}
	has := func(sha string) bool {
		_, err := git("cat-file", "-e", "--end-of-options", sha+"^{commit}")
		return err == nil
	}
	ancestor := func(a, b string) bool { // a commit the clone lacks is not
		_, err := git("merge-base", "--is-ancestor", "--end-of-options", a, b)
		return err == nil
	}
	sha, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", in.SHA+"^{commit}")
	if err != nil {
		return Judgment{}, errors.New("it sends no commit")
	}
	k, err := in.Store.locked()
	if err != nil {
		return Judgment{}, err
	}
	if in.RemoteSHA != "" && !has(in.RemoteSHA) {
		return Judgment{}, fmt.Errorf("fetch first: this clone lacks %s's %s", in.Remote.Name, short(in.RemoteSHA))
	}
	// An ok counts only for the remote and ref it was given for.
	k.Approvals = maps.Clone(k.Approvals)
	maps.DeleteFunc(k.Approvals, func(_ string, a approval) bool {
		return a.For.URL != in.Remote.URL || a.For.Ref != in.Ref
	})
	marks, passed, last := k.marks(in.Passes, remoteHolds(git, in.Remote, in.Held))
	rewritesRemote := in.RemoteSHA != "" && in.RemoteSHA != sha && !ancestor(in.RemoteSHA, sha)
	rewritesLast := last != "" && last != sha && !ancestor(last, sha)
	rewrites := rewritesRemote || rewritesLast
	// An ok settles a rewrite only where it was given: the remote, the ref
	// and the remote head it replaces, which is the last pass or others'
	// work on top of it.
	a, approved := k.Approvals[sha]
	settles := a.For.Over != "" && a.For.Over == in.RemoteSHA && (!rewritesLast || last == in.RemoteSHA || ancestor(last, in.RemoteSHA))
	approved = approved && (!rewrites || settles)
	if approved && a.For.Base == "" && a.PreBase || in.RemoteSHA == sha && passed[sha] {
		return Judgment{Done: true}, nil
	}
	if !passed[sha] {
		delete(marks, sha) // its own ok is no base of it: the ok is of its change
	}
	defaultSHA := in.Remote.DefaultSHA()
	base := ""
	if len(marks) > 0 {
		args := []string{"rev-list", "--topo-order", "--max-count=" + fmt.Sprint(maxWalk), "--ignore-missing", sha}
		if defaultSHA != "" {
			args = append(args, "--not", defaultSHA)
		}
		out, err := git(args...)
		if err != nil {
			return Judgment{}, err
		}
		for c := range strings.SplitSeq(out, "\n") {
			if marks[c] {
				base = c
				break
			}
		}
	}
	if base != "" && defaultSHA != "" && has(defaultSHA) {
		// What came in from the default branch since base is not the match's.
		// Measured from either, every change of the match since base shows;
		// the default branch's wins unless base came after it.
		if mb, err := git("merge-base", "--end-of-options", sha, defaultSHA); err == nil && mb != base && !ancestor(mb, base) {
			base = mb
		}
	}
	if base == "" {
		switch {
		case defaultSHA == "":
			return Judgment{}, fmt.Errorf("%s has no default branch to measure it from", in.Remote.Name)
		case !has(defaultSHA):
			return Judgment{}, ErrUnseen
		}
		if base, err = git("merge-base", "--end-of-options", sha, defaultSHA); err != nil {
			return Judgment{}, fmt.Errorf("it shares no history with %s's %s", in.Remote.Name, in.Remote.DefaultBranch)
		}
	}
	if approved && a.For.Base == base {
		return Judgment{Done: true}, nil
	}
	r, err := LoadAt(ctx, run, dir, base, sha)
	if err != nil {
		return Judgment{}, err
	}
	if r.Commits, err = newCommits(git, sha, base, in.Remote, in.Ref); err != nil {
		return Judgment{}, err
	}
	r.Repo, r.Branch = in.Repo, in.Branch
	history, herr := in.Store.ReadHistory()
	f := Facts{
		NoHistory: herr != nil,
		ToDefault: in.Remote.DefaultBranch == "" || in.Ref == "refs/heads/"+in.Remote.DefaultBranch,
		Rewrites:  rewrites,
	}
	if rewrites {
		f.Drops = dropped(git, sha, in.RemoteSHA, last)
	}
	for _, e := range history[max(0, len(history)-recentReviews):] {
		for _, p := range e.Files {
			if !slices.Contains(f.Commented, p) {
				f.Commented = append(f.Commented, p)
			}
		}
	}
	return Judgment{Review: r, Verdict: Decide(in.Stop, r, f, in.Surfaces)}, nil
}

// dropped counts the commits of the old heads, the remote's and the last
// pass, that sha lacks.
func dropped(git func(...string) (string, error), sha string, old ...string) int {
	args := []string{"rev-list", "--count", "--ignore-missing", "--end-of-options"}
	for _, o := range old {
		if o != "" && o != sha {
			args = append(args, o)
		}
	}
	out, err := git(append(args, "^"+sha)...)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(out)
	return n
}

// newCommits are the commits of base..sha that the remote has on no branch
// but ref itself.
func newCommits(git func(...string) (string, error), sha, base string, v RemoteView, ref string) ([]Commit, error) {
	args := []string{"log", "--reverse", "--format=%h%x00%s", "--ignore-missing", sha, "--not", base}
	for name, head := range v.Heads {
		if "refs/heads/"+name != ref {
			args = append(args, head)
		}
	}
	out, err := git(args...)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for line := range strings.SplitSeq(out, "\n") {
		if hash, subject, ok := strings.Cut(line, "\x00"); ok {
			commits = append(commits, Commit{Hash: hash, Subject: subject})
		}
	}
	return commits, nil
}

// marks are the heads approved or passed (passes, oldest first), passed
// those passed, and last the newest pass. A pass is pending until the
// remote holds its head: one the remote refused counts for nothing.
func (k kept) marks(passes []string, holds func(string) bool) (marks, passed map[string]bool, last string) {
	marks, passed = map[string]bool{}, map[string]bool{}
	for head := range k.Approvals {
		marks[head] = true
	}
	for i := len(passes) - 1; i >= 0; i-- {
		head := passes[i]
		if passed[head] || !holds(head) {
			continue
		}
		marks[head], passed[head] = true, true
		if last == "" {
			last = head
		}
	}
	return marks, passed, last
}

// remoteHolds tells whether a branch of v, or a commit of held, is sha or
// a descendant of it. A commit the clone lacks is not held.
func remoteHolds(git func(...string) (string, error), v RemoteView, held []string) func(string) bool {
	var tops []string
	for _, h := range v.Heads {
		if h != "" {
			tops = append(tops, h)
		}
	}
	tops = append(tops, held...)
	known := map[string]bool{}
	return func(sha string) bool {
		if ok, seen := known[sha]; seen {
			return ok
		}
		ok := slices.Contains(tops, sha)
		if !ok && len(tops) > 0 {
			args := append([]string{"rev-list", "--max-count=1", "--ancestry-path", "--ignore-missing"}, tops...)
			out, err := git(append(args, "--not", sha)...)
			ok = err == nil && out != ""
		}
		known[sha] = ok
		return ok
	}
}

func short(sha string) string { return sha[:min(7, len(sha))] }

// landed: the default branch at defaultSHA has each file of files as sha
// has it: the branch landed there, by a squash or a rebase, if not by a
// merge.
func landed(git func(...string) (string, error), defaultSHA, sha string, files []File) bool {
	if len(files) == 0 {
		return false
	}
	args := []string{"diff", "--quiet", "--no-ext-diff", "--no-textconv", "--end-of-options", defaultSHA, sha, "--"}
	for _, f := range files {
		for _, p := range []string{f.Old, f.New} {
			if p != "" {
				args = append(args, ":(literal)"+p)
			}
		}
	}
	_, err := git(args...)
	return err == nil
}

// Ready reads a work branch as its pull request does: in.SHA against its
// merge base with the remote's default branch, every commit since. Done:
// nothing to read, the branch landed on the default branch, or a head of
// in.Ref that the owner approved or that was passed covers it: in.SHA descends from it and the commits since
// change no file that head did not, or in.SHA is a rebase of it whose
// change has no file that head's change did not.
func Ready(ctx context.Context, run gitscan.Runner, dir string, in JudgeInput) (Judgment, error) {
	git := func(args ...string) (string, error) {
		out, err := run(ctx, dir, args...)
		return strings.TrimSpace(string(out)), err
	}
	sha, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", in.SHA+"^{commit}")
	if err != nil {
		return Judgment{}, errors.New("it sends no commit")
	}
	defaultSHA := in.Remote.DefaultSHA()
	if defaultSHA == "" {
		return Judgment{}, fmt.Errorf("%s has no default branch to measure it from", in.Remote.Name)
	}
	if _, err := git("cat-file", "-e", "--end-of-options", defaultSHA+"^{commit}"); err != nil {
		return Judgment{}, ErrUnseen
	}
	base, err := git("merge-base", "--end-of-options", sha, defaultSHA)
	if err != nil {
		return Judgment{}, fmt.Errorf("%w with %s's %s", ErrNoHistory, in.Remote.Name, in.Remote.DefaultBranch)
	}
	r, err := LoadAt(ctx, run, dir, base, sha)
	if err != nil {
		return Judgment{}, err
	}
	if r.Commits, err = newCommits(git, sha, base, RemoteView{}, in.Ref); err != nil {
		return Judgment{}, err
	}
	r.Repo, r.Branch = in.Repo, in.Branch
	if len(r.Files) == 0 && len(r.Commits) == 0 || landed(git, defaultSHA, sha, r.Files) {
		return Judgment{Done: true}, nil
	}
	k, err := in.Store.locked()
	if err != nil {
		return Judgment{}, err
	}
	marks := slices.Clone(in.Passes)
	for head, a := range k.Approvals {
		switch {
		case a.For.URL != in.Remote.URL || a.For.Ref != in.Ref:
		case head != sha:
			marks = append(marks, head)
		case a.For.Base == "" || a.For.Base == base: // an ok of this head over another base is of another change
			return Judgment{Done: true}, nil
		}
	}
	for _, m := range marks {
		if m == sha {
			return Judgment{Done: true}, nil
		}
		if _, err := git("merge-base", "--is-ancestor", "--end-of-options", m, sha); err != nil {
			// a rebase or an amend: the mark covers it when the branch,
			// as it is now, changes no file the mark's own change did not
			// (the owner's ruling)
			from, err := git("merge-base", "--end-of-options", m, defaultSHA)
			if err != nil {
				continue
			}
			if seen, err := LoadAt(ctx, run, dir, from, m); err == nil && covers(seen.Files, r.Files) {
				return Judgment{Done: true}, nil
			}
			continue
		}
		seen, err := LoadAt(ctx, run, dir, base, m)
		if err != nil {
			continue
		}
		since, err := LoadAt(ctx, run, dir, m, sha)
		if err != nil {
			continue
		}
		if covers(seen.Files, since.Files) {
			return Judgment{Done: true}, nil
		}
	}
	return Judgment{Review: r}, nil
}

// covers: every path of since is a path of seen.
func covers(seen, since []File) bool {
	var paths []string
	for _, f := range seen {
		paths = append(paths, pathsOf(f)...)
	}
	for _, f := range since {
		for _, p := range pathsOf(f) {
			if !slices.Contains(paths, p) {
				return false
			}
		}
	}
	return true
}
