package review

import (
	"context"
	"net/url"
	"path/filepath"
	"regexp"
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
	if err != nil {
		return r, err
	}
	if r.Files, err = Parse(diff); err != nil {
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
