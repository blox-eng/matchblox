// Package gitscan reports on the checkouts agents work in: dirty paths, how
// far the default branch is behind its remote, and which worktrees are safe
// to remove. Every git call is read-only and skips optional locks, so it
// never contends with the agents' own git use.
package gitscan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/blox-eng/matchblox/internal/gitsafe"
)

type Report struct {
	At       time.Time     `json:"at"`
	Took     time.Duration `json:"took_ns"` // this scan's own wall time
	Repos    []Repo        `json:"repos"`
	Errors   []string      `json:"errors,omitempty"`
	Watching []string      `json:"watching"`
}

type Repo struct {
	Path      string     `json:"path"` // the main checkout
	Main      string     `json:"main"`
	Behind    int        `json:"main_behind"` // commits <remote>/<main> has that <main> lacks
	Worktrees []Worktree `json:"worktrees"`
}

type Worktree struct {
	Path     string   `json:"path"`
	Branch   string   `json:"branch"`
	Dirty    int      `json:"dirty"` // -1: not checked
	Sessions int      `json:"sessions"`
	Merged   bool     `json:"merged"`
	InUse    bool     `json:"in_use"` // a process has its cwd inside
	Safe     bool     `json:"safe"`   // merged, clean, unused
	Remove   []string `json:"remove,omitempty"`
	PR       *PR      `json:"pr,omitempty"` // the open pull request of the branch
}

// PR is an open pull request.
type PR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Draft  bool   `json:"draft,omitempty"`
}

// Open lists the open pull requests by head branch. Nil when unknown.
type Open func(ctx context.Context, repo string) map[string]PR

// GHOpen asks the GitHub CLI for the open pull requests of a repository.
func GHOpen(ctx context.Context, repo string) map[string]PR {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--state", "open", "--limit", "1000",
		"--json", "number,title,url,isDraft,headRefName,isCrossRepository")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseOpen(out)
}

// parseOpen skips pull requests from forks: a fork's branch can have the
// name of one of ours. A title is not trusted: control keys are dropped.
func parseOpen(b []byte) map[string]PR {
	var prs []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		URL    string `json:"url"`
		Draft  bool   `json:"isDraft"`
		Head   string `json:"headRefName"`
		Fork   bool   `json:"isCrossRepository"`
	}
	if json.Unmarshal(b, &prs) != nil {
		return nil
	}
	set := map[string]PR{}
	for _, p := range prs {
		if p.Fork {
			continue
		}
		title := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, p.Title)
		set[p.Head] = PR{Number: p.Number, Title: title, URL: p.URL, Draft: p.Draft}
	}
	return set
}

// Input is what the live sampler knows: which directories sessions and
// other processes sit in.
type Input struct {
	SessionCwds []string
	ProcessCwds []string
	Extra       []string // configured repositories
	Main        string
	Remote      string
}

// Runner runs git with the given arguments in dir.
type Runner func(ctx context.Context, dir string, args ...string) ([]byte, error)

func Git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", slices.Concat(gitsafe.Args, []string{"-C", dir}, args)...) //nolint:gosec // argv, never a shell string
	cmd.Env = append(os.Environ(), append(gitsafe.Env, "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")...)
	return cmd.Output()
}

// ErrTooLarge: git said more than the reader takes.
var ErrTooLarge = errors.New("git said more than matchblox reads")

// OutputMax is cmd.Output, which stops reading past max bytes: it kills
// git and gives ErrTooLarge.
func OutputMax(cmd *exec.Cmd, max int) ([]byte, error) {
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out, rerr := io.ReadAll(io.LimitReader(pipe, int64(max)+1))
	if len(out) > max {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, ErrTooLarge
	}
	if err := cmd.Wait(); err != nil {
		return out, err
	}
	return out, rerr
}

// Merged lists branch names whose pull requests merged. Nil when unknown.
type Merged func(ctx context.Context, repo string) map[string]bool

// GHMerged asks the GitHub CLI; squash merges leave no trace in git itself.
func GHMerged(ctx context.Context, repo string) map[string]bool {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--state", "merged", "--limit", "1000",
		"--json", "headRefName", "--jq", ".[].headRefName")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, b := range strings.Fields(string(out)) {
		set[b] = true
	}
	return set
}

// RepoOf finds the checkout cwd is in: the longest repo or worktree path that
// is cwd or one of its parents. A repo's own path is its worktree path too.
func RepoOf(r *Report, cwd string) (repoPath, worktreePath string, ok bool) {
	if r == nil {
		return "", "", false
	}
	best := 0
	within := func(dir, repo, wt string) {
		if (cwd == dir || strings.HasPrefix(cwd, dir+"/")) && len(dir) > best {
			best, repoPath, worktreePath, ok = len(dir), repo, wt, true
		}
	}
	for _, repo := range r.Repos {
		within(repo.Path, repo.Path, repo.Path)
		for _, wt := range repo.Worktrees {
			within(wt.Path, repo.Path, wt.Path)
		}
	}
	return repoPath, worktreePath, ok
}

// Name is how a person tells repo apart from the others r knows: its base
// name, or parent/base when another repo of r shares the base name.
func Name(r *Report, repo string) string {
	base := filepath.Base(repo)
	if r != nil && slices.ContainsFunc(r.Repos, func(o Repo) bool { return o.Path != repo && filepath.Base(o.Path) == base }) {
		return filepath.Join(filepath.Base(filepath.Dir(repo)), base)
	}
	return base
}

// Toplevel walks up from dir to the directory holding .git (a directory for a
// main checkout, a file for a linked worktree) without running git.
func Toplevel(dir string) string {
	for d := filepath.Clean(dir); d != "/" && d != "."; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
	}
	return ""
}

// mainCheckout resolves a linked worktree to its main checkout by reading
// the gitdir line of its .git file.
func mainCheckout(top string) string {
	b, err := os.ReadFile(filepath.Join(top, ".git"))
	if err != nil {
		return top // .git is a directory: already the main checkout
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return top
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(top, gitdir)
	}
	// <main>/.git/worktrees/<name>
	if i := strings.Index(gitdir, string(filepath.Separator)+".git"+string(filepath.Separator)+"worktrees"+string(filepath.Separator)); i >= 0 {
		return gitdir[:i]
	}
	return top
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// Scanner remembers dirty counts between scans. Checkouts sessions use are
// counted every scan; a merged worktree only every RecheckIdle, because it
// can number in the hundreds and `git worktree remove` (without --force)
// refuses a dirty or untracked worktree at action time anyway.
type Scanner struct {
	Git         Runner
	Merged      Merged
	Open        Open
	RecheckIdle time.Duration
	Now         func() time.Time
	dirty       map[string]dirtyAt
	merged      map[string]mergedAt
	open        map[string]openAt
}

type openAt struct {
	set map[string]PR
	at  time.Time
}

// openPRs asks for the open pull requests of a repository at most every
// mergedEvery, and only when a checkout is on a branch other than def.
func (s *Scanner) openPRs(ctx context.Context, path, def string, wts []Worktree) map[string]PR {
	if s.Open == nil {
		return nil
	}
	branch := false
	for _, wt := range wts {
		branch = branch || (wt.Branch != "" && wt.Branch != def)
	}
	if !branch {
		return nil
	}
	if c, ok := s.open[path]; ok && s.Now().Sub(c.at) < mergedEvery {
		return c.set
	}
	set := s.Open(ctx, path)
	s.open[path] = openAt{set, s.Now()}
	return set
}

// mergedEvery bounds how often merged-branch data is fetched per repository.
const mergedEvery = 10 * time.Minute

type mergedAt struct {
	set map[string]bool
	at  time.Time
}

type dirtyAt struct {
	n  int
	at time.Time
}

// Scan reports on every repository a session works in plus the extra ones.
func Scan(ctx context.Context, in Input, git Runner, merged Merged) Report {
	return (&Scanner{Git: git, Merged: merged}).Scan(ctx, in)
}

func (s *Scanner) Scan(ctx context.Context, in Input) Report {
	if s.dirty == nil {
		s.dirty, s.merged, s.open = map[string]dirtyAt{}, map[string]mergedAt{}, map[string]openAt{}
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	git, merged := s.Git, s.Merged
	start := time.Now()
	rep := Report{At: start}
	if in.Remote == "" {
		in.Remote = "origin"
	}

	sessionsIn := map[string]int{}
	repos := map[string]bool{}
	for _, cwd := range in.SessionCwds {
		if top := Toplevel(cwd); top != "" {
			sessionsIn[top]++
			repos[mainCheckout(top)] = true
		}
	}
	for _, r := range in.Extra {
		// Session cwds are kernel-resolved; resolve configured paths the same way.
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			r = rr
		} else {
			r = filepath.Clean(r)
		}
		if top := Toplevel(r); top != "" {
			repos[mainCheckout(top)] = true
		}
	}
	for r := range repos {
		rep.Watching = append(rep.Watching, r)
	}
	sort.Strings(rep.Watching)

	for _, path := range rep.Watching {
		r, err := s.scanRepo(ctx, path, in, sessionsIn, git, merged)
		if err != nil {
			rep.Errors = append(rep.Errors, path+": "+err.Error())
			continue
		}
		rep.Repos = append(rep.Repos, r)
	}
	rep.Took = time.Since(start)
	return rep
}

func (s *Scanner) scanRepo(ctx context.Context, path string, in Input, sessionsIn map[string]int, git Runner, merged Merged) (Repo, error) {
	def := in.Main
	if def == "" {
		def = defaultBranch(ctx, git, path, in.Remote)
	}
	r := Repo{Path: path, Main: def}
	if out, err := git(ctx, path, "rev-list", "--count", "refs/heads/"+def+"..refs/remotes/"+in.Remote+"/"+def); err == nil {
		r.Behind, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	out, err := git(ctx, path, "worktree", "list", "--porcelain")
	if err != nil {
		return r, err
	}
	r.Worktrees = parseWorktrees(out)
	open := s.openPRs(ctx, path, def, r.Worktrees)

	var mergedSet map[string]bool
	if c, ok := s.merged[path]; ok && s.Now().Sub(c.at) < mergedEvery {
		mergedSet = c.set
	} else if merged != nil {
		mergedSet = merged(ctx, path)
		s.merged[path] = mergedAt{mergedSet, s.Now()}
	}
	if mergedSet == nil {
		mergedSet = map[string]bool{}
		if out, err := git(ctx, path, "branch", "--format=%(refname:short)", "--merged", "refs/remotes/"+in.Remote+"/"+def); err == nil {
			for _, b := range strings.Fields(string(out)) {
				mergedSet[b] = true
			}
		}
	}

	for i := range r.Worktrees {
		wt := &r.Worktrees[i]
		wt.Dirty = -1
		wt.Sessions = sessionsIn[wt.Path]
		for _, cwd := range append(in.SessionCwds, in.ProcessCwds...) {
			if within(cwd, wt.Path) {
				wt.InUse = true
				break
			}
		}
		main := i == 0
		wt.Merged = !main && wt.Branch != "" && wt.Branch != def && mergedSet[wt.Branch]
		if pr, ok := open[wt.Branch]; ok && wt.Branch != def {
			wt.PR = &pr
		}
		switch {
		case wt.Sessions > 0 || main:
			wt.Dirty = s.count(ctx, git, wt.Path, 0)
		case wt.Merged:
			wt.Dirty = s.count(ctx, git, wt.Path, s.RecheckIdle)
		}
		wt.Safe = wt.Merged && wt.Dirty == 0 && !wt.InUse
		if wt.Safe {
			wt.Remove = []string{"git", "-C", path, "worktree", "remove", wt.Path}
		}
	}
	return r, nil
}

// defaultBranch is the branch the remote's HEAD points at (main, master,
// develop...), or "main" when the clone never recorded it.
func defaultBranch(ctx context.Context, git Runner, path, remote string) string {
	out, err := git(ctx, path, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD")
	if b, ok := strings.CutPrefix(strings.TrimSpace(string(out)), remote+"/"); err == nil && ok && b != "" {
		return b
	}
	return "main"
}

// count returns a cached dirty count younger than maxAge, or counts again.
func (s *Scanner) count(ctx context.Context, git Runner, dir string, maxAge time.Duration) int {
	if c, ok := s.dirty[dir]; ok && s.Now().Sub(c.at) < maxAge {
		return c.n
	}
	n := dirty(ctx, git, dir)
	s.dirty[dir] = dirtyAt{n, s.Now()}
	return n
}

// dirty counts changed and untracked paths; -1 when git fails.
func dirty(ctx context.Context, git Runner, dir string) int {
	out, err := git(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--no-renames")
	if err != nil {
		return -1
	}
	return bytes.Count(out, []byte{0})
}

func parseWorktrees(b []byte) []Worktree {
	var out []Worktree
	for _, block := range strings.Split(strings.TrimSpace(string(b)), "\n\n") {
		var wt Worktree
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				wt.Path = strings.TrimPrefix(line, "worktree ")
			case strings.HasPrefix(line, "branch "):
				wt.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
			}
		}
		if wt.Path != "" {
			out = append(out, wt)
		}
	}
	return out
}

// VerifyRemovable checks, now, that a worktree has no tracked or untracked
// changes and that no process works inside it.
func VerifyRemovable(ctx context.Context, git Runner, path string, processCwds []string) error {
	for _, cwd := range processCwds {
		if within(cwd, path) {
			return fmt.Errorf("a process works in %s", cwd)
		}
	}
	switch n := dirty(ctx, git, path); {
	case n < 0:
		return fmt.Errorf("git status failed in %s", path)
	case n > 0:
		return fmt.Errorf("%s has %d changed or untracked paths", path, n)
	}
	return nil
}
