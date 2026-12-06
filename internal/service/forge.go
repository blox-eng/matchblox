package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/clone"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
)

// forgeTimeout bounds one ask of gh.
const forgeTimeout = 10 * time.Second

// forgeMaxAnswer bounds what gh may answer.
const forgeMaxAnswer = 4 << 20

// Backoff of the asks of the forge about one head: a pull request not
// merged yet may merge later, and a forge that failed may answer later.
// A rate limit waits forgeLimitWait at least.
const (
	forgeFirstWait = time.Minute
	forgeMaxWait   = time.Hour
	forgeLimitWait = 15 * time.Minute
	// forgeAtOnce is how many asks of the forge run at once.
	forgeAtOnce = 2
)

// forgeChecking is a card's note while the forge is asked about it.
const forgeChecking = "checking GitHub…"

// forgeAsks is when each head's pull requests are asked again, by url,
// branch and head, and what the last ask said.
type forgeAsks struct {
	mu      sync.Mutex
	by      map[string]forgeBackoff
	asked   int // asks ended so far
	running int
}

type forgeBackoff struct {
	next    time.Time
	delay   time.Duration
	why     string
	running bool
}

// stamp changes when a head's ask comes due, and when an ask ends: the
// scan judges its card again then.
func (f *forgeAsks) stamp(now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	due := false
	for _, b := range f.by {
		due = due || !b.running && !now.Before(b.next)
	}
	return fmt.Sprintf("forge %d %v", f.asked, due)
}

// busy tells if an ask of the forge runs.
func (f *forgeAsks) busy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running > 0
}

// forgeNotAsked ends a note that says why the forge was not asked.
const forgeNotAsked = ": no pull request was checked"

// mergedPR tells whether head reached branch of the remote at url through
// a merged pull request into branch, as GitHub says (the owner's ruling,
// 2026-12-04: such a head was reviewed there). why says why the forge
// could not be asked. The forge is asked in the background, on a time of
// its own, never the scan's: meanwhile the card says forgeChecking. Which
// repository a remote by an ssh host alias names is read there too. A
// merged answer is kept, signed, and the head becomes a pass, which later
// pushes are measured from. Any other answer is asked again after
// forgeFirstWait, the wait doubling to forgeMaxWait.
func (s *Service) mergedPR(records *review.Records, url, branch, head string) (merged bool, why string) {
	if merged, known := records.PR(url, branch, head); known && merged {
		return true, ""
	}
	repoOf := s.forgeRepo
	if repoOf == nil {
		if _, ok := review.GitHubRepo(url); !ok {
			if _, _, _, _, ok := sshParts(url); !ok {
				return false, errNotGitHub.Error() + forgeNotAsked
			}
		}
		repoOf = s.githubRepo
	}
	key := url + " " + branch + " " + head
	f := &s.forge
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.by == nil {
		f.by = map[string]forgeBackoff{}
	}
	b, asked := f.by[key]
	switch {
	case b.running:
		return false, forgeChecking
	case asked && s.now().Before(b.next):
		return false, b.why
	case f.running >= forgeAtOnce:
		return false, forgeChecking
	}
	b.running = true
	f.by[key] = b
	f.running++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), forgeTimeout)
		defer cancel()
		var (
			merged, limited bool
			why             string
		)
		if repo, err := repoOf(url); err != nil {
			why = err.Error() + forgeNotAsked
		} else {
			merged, why, limited = s.askForge(ctx, records, repo, url, branch, head)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.running--
		f.asked++
		if merged {
			delete(f.by, key)
			return
		}
		b.running = false
		b.delay = min(max(2*b.delay, forgeFirstWait), forgeMaxWait)
		if limited {
			b.delay = max(b.delay, forgeLimitWait)
		}
		b.next, b.why = s.now().Add(b.delay), why
		f.by[key] = b
		for k, o := range f.by { // a head not asked about for long is gone
			if !o.running && s.now().Sub(o.next) > forgeMaxWait {
				delete(f.by, k)
			}
		}
	}()
	return false, forgeChecking
}

// askForge asks the forge, once, as mergedPR says. limited: the forge
// answered that its rate limit is reached.
func (s *Service) askForge(ctx context.Context, records *review.Records, repo, url, branch, head string) (merged bool, why string, limited bool) {
	run := s.forgeRun
	if run == nil {
		run = s.gh
	}
	out, err := run(ctx, "api", "--method", "GET", "-H", "Accept: application/vnd.github+json", "repos/"+repo+"/commits/"+head+"/pulls")
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return false, "gh is not installed: the pull request was not checked", false
	case err != nil && (strings.Contains(err.Error(), "gh auth login") || strings.Contains(err.Error(), "not logged in")):
		return false, "gh is not signed in: the pull request was not checked", false
	case err != nil && strings.Contains(strings.ToLower(err.Error()), "rate limit"):
		return false, "GitHub's rate limit is reached: the pull request was not checked", true
	case err != nil:
		return false, "gh could not ask GitHub: the pull request was not checked", false
	}
	merged, err = mergedInto(out, branch, head)
	if err != nil {
		return false, "GitHub's answer does not read: the pull request was not checked", false
	}
	if !merged {
		return false, "", false
	}
	if err := records.RecordPR(review.PRAnswer{URL: url, Branch: branch, Head: head, Merged: true}); err != nil {
		return false, "the answer of GitHub is not kept: " + err.Error(), false
	}
	if err := records.AddPass(review.Pass{URL: url, Ref: "refs/heads/" + branch, Head: head}); err != nil {
		return false, "the merged pull request is not kept: " + err.Error(), false
	}
	return true, "", false
}

// mergedInto reads gh's answer of commits/<head>/pulls strictly: one JSON
// array, nothing after it. head came through a merged pull request into
// branch when one of them is merged, into branch, with head as its merge
// commit or its own head, to the byte.
func mergedInto(out []byte, branch, head string) (bool, error) {
	var prs []struct {
		MergedAt       *string `json:"merged_at"`
		MergeCommitSHA string  `json:"merge_commit_sha"`
		Base           struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	if err := dec.Decode(&prs); err != nil {
		return false, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return false, errors.New("more than one answer")
	}
	if !review.IsSHA(head) {
		return false, nil
	}
	for _, pr := range prs {
		if pr.MergedAt != nil && *pr.MergedAt != "" && pr.Base.Ref == branch && (pr.MergeCommitSHA == head || pr.Head.SHA == head) {
			return true, nil
		}
	}
	return false, nil
}

// aliasTimeout bounds one ssh -G.
const aliasTimeout = 2 * time.Second

// errNotGitHub: a remote names no github.com repository.
var errNotGitHub = errors.New("not on GitHub")

// sshWord is a host, user or port that reaches ssh's argv: never an
// option, nothing a shell or a token reads.
var sshWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// ghPath is the path of a GitHub repository, as git sends it: owner/name,
// with no byte that url.Parse would read otherwise (%, ?, #).
var ghPath = regexp.MustCompile(`^/?[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/?$`)

// githubRepo is the owner/name, in lower case, of a GitHub remote url:
// https, ssh:// (port 443 of ssh.github.com too) or scp form, by its own
// host or by a host alias of the owner's ssh config that resolves to one
// of them. The alias is read with ssh -G: it connects nowhere, but runs
// the config's Match exec commands, as a push to that host would.
func (s *Service) githubRepo(remote string) (string, error) {
	if repo, ok := review.GitHubRepo(remote); ok {
		return repo, nil
	}
	user, host, port, path, ok := sshParts(strings.TrimSpace(remote))
	if !ok {
		return "", errNotGitHub
	}
	args := []string{"-G"}
	if user != "" {
		args = append(args, "-l", user)
	}
	if port != "" {
		args = append(args, "-p", port)
	}
	run := s.sshG
	if run == nil {
		run = runSSH
	}
	ctx, cancel := context.WithTimeout(context.Background(), aliasTimeout)
	defer cancel()
	out, err := run(ctx, append(args, "--", host)...)
	if err != nil {
		return "", fmt.Errorf("the ssh alias %s could not be read (%w)", host, err)
	}
	var to struct{ host, user, port string }
	for line := range strings.Lines(string(out)) {
		switch k, v, _ := strings.Cut(strings.TrimSpace(line), " "); k {
		case "hostname":
			to.host = strings.ToLower(v)
		case "user":
			to.user = v
		case "port":
			to.port = v
		}
	}
	if to.host == "" || to.port == "" {
		return "", fmt.Errorf("the ssh alias %s could not be read (ssh -G names no host)", host)
	}
	if repo, ok := review.GitHubRepo("ssh://" + to.user + "@" + to.host + ":" + to.port + "/" + strings.TrimPrefix(path, "/")); ok {
		return repo, nil
	}
	return "", fmt.Errorf("%w: %s reaches %s@%s:%s", errNotGitHub, host, to.user, to.host, to.port)
}

// runSSH runs ssh with args, in a process group of its own: a stop also
// ends what a Match exec started.
func runSSH(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	clone.OwnGroup(cmd)
	return gitscan.OutputMax(cmd, 1<<20)
}

// sshParts splits an ssh remote, ssh://[user@]host[:port]/path or
// [user@]host:path, into its words. ok is false for any other url, and
// for a word sshWord or ghPath refuses.
func sshParts(remote string) (user, host, port, path string, ok bool) {
	if rest, found := strings.CutPrefix(remote, "ssh://"); found {
		authority, p, found := strings.Cut(rest, "/")
		if !found {
			return "", "", "", "", false
		}
		if i := strings.LastIndex(authority, "@"); i >= 0 {
			user, authority = authority[:i], authority[i+1:]
		}
		host, port, _ = strings.Cut(authority, ":")
		path = p
	} else {
		colon := strings.Index(remote, ":")
		if colon <= 0 || strings.Contains(remote[:colon], "/") || strings.Contains(remote, "://") {
			return "", "", "", "", false
		}
		host, path = remote[:colon], remote[colon+1:]
		if i := strings.LastIndex(host, "@"); i >= 0 {
			user, host = host[:i], host[i+1:]
		}
	}
	for _, w := range []string{user, port} {
		if w != "" && !sshWord.MatchString(w) {
			return "", "", "", "", false
		}
	}
	if port != "" && strings.Trim(port, "0123456789") != "" {
		return "", "", "", "", false
	}
	return user, host, port, path, sshWord.MatchString(host) && ghPath.MatchString(path)
}

// gh runs gh as the owner, from the service's records folder, with only
// the environment gh needs: no setting a match left in the service's
// environment reaches it.
func (s *Service) gh(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = s.recordsRoot()
	cmd.Env = []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1", "LC_ALL=C"}
	for _, k := range []string{"PATH", "HOME", "XDG_CONFIG_HOME", "GH_CONFIG_DIR", "GH_TOKEN", "GITHUB_TOKEN"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := gitscan.OutputMax(cmd, forgeMaxAnswer)
	if err != nil && stderr.Len() > 0 {
		return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()[:min(stderr.Len(), 400)]))
	}
	return out, err
}
