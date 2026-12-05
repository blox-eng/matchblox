package review

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/gitscan"
)

var branchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+@-]*$`)

// validBranch: a name that is safe as part of a ref we ask git about. It
// comes from a service, maybe a peer's.
func validBranch(name string) bool {
	return len(name) <= 200 && branchName.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, "@{") && !strings.HasSuffix(name, ".lock")
}

// Base finds the commit to diff against. recorded is the branch the
// session started from, "" when none is known: then the host's default
// branch (origin/HEAD, else main, else master). A recorded branch that is
// gone locally falls back to origin/<it>, else the default branch; gone says
// so. against names the base for the head.
func Base(git func(args ...string) (string, error), recorded string) (against, sha string, gone bool) {
	commit := func(ref string) string {
		out, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(out)
	}
	if recorded != "" && validBranch(recorded) {
		if sha := commit("refs/heads/" + recorded); sha != "" {
			return recorded, sha, false
		}
		gone = true
		if sha := commit("refs/remotes/origin/" + recorded); sha != "" {
			return "origin/" + recorded, sha, true
		}
	}
	if out, err := git("symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		ref := strings.TrimSpace(out)
		if rest, ok := strings.CutPrefix(ref, "refs/remotes/"); ok && validBranch(rest) {
			if sha := commit(ref); sha != "" {
				return rest, sha, gone
			}
		}
	}
	for _, name := range []string{"main", "master"} {
		if sha := commit("refs/heads/" + name); sha != "" {
			return name, sha, gone
		}
	}
	return "", "", gone
}

// Load reads the committed change of the branch in dir against base: what
// a push would send. Uncommitted and untracked files are not in it. Branch
// is the branch checked out, "" on a detached HEAD.
func Load(ctx context.Context, run gitscan.Runner, dir, base string) (Review, error) {
	r, err := LoadAt(ctx, run, dir, base, "HEAD")
	if err != nil {
		return r, err
	}
	if out, err := run(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		r.Branch = strings.TrimSpace(string(out))
	}
	return r, nil
}

// LoadAt is Load of the commit head in place of HEAD: a push can send a
// branch that is not checked out.
func LoadAt(ctx context.Context, run gitscan.Runner, dir, base, head string) (Review, error) {
	r := Review{Base: base}
	diff, err := run(ctx, dir, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--histogram", "-M", "--end-of-options", base+"..."+head)
	switch {
	case errors.Is(err, gitscan.ErrTooLarge) || err == nil && len(diff) > MaxDiff:
		r.Files, err = listFiles(ctx, run, dir, base+"..."+head)
	case err == nil:
		r.Files, err = Parse(diff)
	}
	if err != nil {
		return r, err
	}
	log, err := run(ctx, dir, "log", "--reverse", "--format=%h%x00%s", "--end-of-options", base+".."+head)
	if err != nil {
		return r, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(log)), "\n") {
		if hash, subject, ok := strings.Cut(line, "\x00"); ok {
			r.Commits = append(r.Commits, Commit{Hash: hash, Subject: subject})
		}
	}
	sha, err := run(ctx, dir, "rev-parse", "--verify", "--end-of-options", head+"^{commit}")
	if err != nil {
		return r, err
	}
	r.Head = strings.TrimSpace(string(sha))
	return r, nil
}

// MaxDiff is the most git diff a review reads whole. A larger change lists
// its files by their names and counts, each TooLarge.
var MaxDiff = 32 << 20

// listFiles is the change in span by its files' names, statuses and
// counts, without hunks.
func listFiles(ctx context.Context, run gitscan.Runner, dir, span string) ([]File, error) {
	diff := []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "-z"}
	names, err := run(ctx, dir, append(diff, "--name-status", "--end-of-options", span)...)
	if err != nil {
		return nil, err
	}
	counts, err := run(ctx, dir, append(diff, "--numstat", "--end-of-options", span)...)
	if err != nil {
		return nil, err
	}
	var files []File
	f := strings.Split(strings.TrimSuffix(string(names), "\x00"), "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		file := File{Old: f[i+1], New: f[i+1], Status: "modified", TooLarge: true}
		switch f[i][0] {
		case 'A':
			file.Old, file.Status = "", "added"
		case 'D':
			file.New, file.Status = "", "deleted"
		case 'R', 'C':
			if i+2 >= len(f) {
				return nil, fmt.Errorf("git diff --name-status ends in %q", f[i])
			}
			file.New, file.Status = f[i+2], map[byte]string{'R': "renamed", 'C': "copied"}[f[i][0]]
			i++
		}
		files = append(files, file)
	}
	c := strings.Split(strings.TrimSuffix(string(counts), "\x00"), "\x00")
	for n, i := 0, 0; n < len(files) && i < len(c); n, i = n+1, i+1 {
		added, rest, _ := strings.Cut(c[i], "\t")
		removed, path, _ := strings.Cut(rest, "\t")
		if path == "" {
			i += 2 // a rename: its two names follow
		}
		if added == "-" {
			files[n].Binary, files[n].TooLarge = true, false
			continue
		}
		files[n].Added, _ = strconv.Atoi(added)
		files[n].Removed, _ = strconv.Atoi(removed)
	}
	return files, nil
}

// RemoteHead is the commit origin last had of branch: refs/remotes/origin/<branch>,
// which a plain `git push origin HEAD` updates, else the branch's upstream.
// "" when origin has none.
func RemoteHead(ctx context.Context, run gitscan.Runner, dir, branch string) string {
	if !validBranch(branch) {
		return ""
	}
	for _, ref := range []string{"refs/remotes/origin/" + branch, branch + "@{upstream}"} {
		if out, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}"); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// RepoKey names the repository the same on every clone: owner/name from
// origin's URL, else the folder's name.
func RepoKey(ctx context.Context, run gitscan.Runner, dir string) string {
	if out, err := run(ctx, dir, "remote", "get-url", "origin"); err == nil {
		if key := repoKeyOf(strings.TrimSpace(string(out))); key != "" {
			return key
		}
	}
	if out, err := run(ctx, dir, "rev-parse", "--show-toplevel"); err == nil && strings.TrimSpace(string(out)) != "" {
		return filepath.Base(strings.TrimSpace(string(out)))
	}
	return filepath.Base(dir)
}

// RepoKeyOf names the repository at the remote URL as RepoKey does: ""
// for a URL it cannot name.
func RepoKeyOf(remote string) string { return repoKeyOf(remote) }

// repoKeyOf is the last two parts of a remote URL's path, without .git:
// scheme://host/owner/name or user@host:owner/name. A local remote, a path
// or file://, has no owner: its key is the folder's name.
func repoKeyOf(remote string) string {
	path, local := remote, false
	if u, err := url.Parse(remote); err == nil && u.Scheme != "" && strings.Contains(remote, "://") {
		path, local = u.Path, u.Scheme == "file"
	} else if colon := strings.Index(remote, ":"); colon >= 0 && !strings.Contains(remote[:colon], "/") {
		path = remote[colon+1:]
	} else {
		local = true
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(strings.TrimRight(path, "/"), ".git"), "/"), "/")
	keep := 2
	if local {
		keep = 1
	}
	if len(parts) > keep {
		parts = parts[len(parts)-keep:]
	}
	return strings.Join(parts, "/")
}

// DefaultBranch is the branch origin's HEAD points at, or main when the
// clone never recorded it.
func DefaultBranch(ctx context.Context, run gitscan.Runner, dir string) string {
	out, err := run(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if b, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "origin/"); err == nil && ok && b != "" {
		return b
	}
	return "main"
}
