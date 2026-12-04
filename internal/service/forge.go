package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
)

// forgeTimeout bounds one ask of gh.
const forgeTimeout = 10 * time.Second

// forgeMaxAnswer bounds what gh may answer.
const forgeMaxAnswer = 4 << 20

// mergedPR tells whether head reached branch of the remote at url through
// a merged pull request into branch, as GitHub says (the owner's ruling,
// 2026-12-04: such a head was reviewed there). why says why the forge
// could not be asked. An answer is kept, signed, so each head is asked
// once; a merged head becomes a pass, which later pushes are measured
// from.
func (s *Service) mergedPR(ctx context.Context, records *review.Records, url, branch, head string) (merged bool, why string) {
	if merged, known := records.PR(url, branch, head); known {
		return merged, ""
	}
	repoOf := s.forgeRepo
	if repoOf == nil {
		repoOf = githubRepo
	}
	repo, err := repoOf(url)
	if err != nil {
		return false, "not on GitHub: no pull request was checked"
	}
	run := s.forgeRun
	if run == nil {
		run = s.gh
	}
	ctx, cancel := context.WithTimeout(ctx, forgeTimeout)
	defer cancel()
	out, err := run(ctx, "api", "--method", "GET", "-H", "Accept: application/vnd.github+json", "repos/"+repo+"/commits/"+head+"/pulls")
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return false, "gh is not installed: the pull request was not checked"
	case err != nil && (strings.Contains(err.Error(), "gh auth login") || strings.Contains(err.Error(), "not logged in")):
		return false, "gh is not signed in: the pull request was not checked"
	case err != nil:
		return false, "gh could not ask GitHub: the pull request was not checked"
	}
	merged, err = mergedInto(out, branch, head)
	if err != nil {
		return false, "GitHub's answer does not read: the pull request was not checked"
	}
	if err := records.RecordPR(review.PRAnswer{URL: url, Branch: branch, Head: head, Merged: merged}); err != nil {
		return false, "the answer of GitHub is not kept: " + err.Error()
	}
	if merged {
		if err := records.AddPass(review.Pass{URL: url, Ref: "refs/heads/" + branch, Head: head}); err != nil {
			return false, "the merged pull request is not kept: " + err.Error()
		}
	}
	return merged, ""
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

// githubPart is one part of a GitHub repository's name.
var githubPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// githubRepo is the owner/name of a github.com remote url.
func githubRepo(remote string) (string, error) {
	path := ""
	if u, err := url.Parse(remote); err == nil && strings.Contains(remote, "://") {
		if !strings.EqualFold(u.Hostname(), "github.com") || u.Scheme != "https" && u.Scheme != "ssh" {
			return "", errors.New("not github.com")
		}
		path = u.Path
	} else if rest, ok := strings.CutPrefix(remote, "git@github.com:"); ok {
		path = rest
	} else {
		return "", errors.New("not github.com")
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if len(parts) != 2 {
		return "", errors.New("not owner/name")
	}
	for _, p := range parts {
		if !githubPart.MatchString(p) || p == "." || p == ".." {
			return "", fmt.Errorf("%q is no part of a repository name", p)
		}
	}
	return parts[0] + "/" + parts[1], nil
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
