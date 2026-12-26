package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// changeOf is x's change as a review of x that names no card reads it: the
// card's head and branch, else x's HEAD against the branch x started from.
// The error is a line for the builder.
func (s *Service) changeOf(ctx context.Context, x sample.Session) (*proto.ChatChange, string) {
	s.mu.Lock()
	card, carded := review.CardOf(s.cur.Reviews, x.Pane, x.Name)
	s.mu.Unlock()
	if carded && card.Dir != "" {
		x.Cwd = card.Dir
	}
	x.Cwd = realPath(x.Cwd)
	ctx, cancel := context.WithTimeout(ctx, reviewMatchTimeout)
	defer cancel()
	run := s.reviewGit()
	git := func(args ...string) (string, error) {
		out, err := run(ctx, x.Cwd, args...)
		return strings.TrimSpace(string(out)), err
	}
	unread := "Git cannot read the change of " + x.Name + "."
	head, branch := card.Head, card.Branch
	if !carded {
		var err error
		if head, err = git("rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}"); err != nil {
			return nil, unread
		}
		branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
		card = review.Summary{}
	}
	against, sha, _ := s.reviewBase(git, x)
	if card.Base != "" {
		against, sha = card.Base[:min(7, len(card.Base))], card.Base
	}
	if sha == "" {
		return nil, x.Name + " has no base branch to compare with (main, master or origin/HEAD)."
	}
	stat, err := git("diff", "--numstat", sha+"..."+head)
	if err != nil {
		return nil, unread
	}
	c := proto.ChatChange{Branch: branch, Base: against, Head: head}
	for line := range strings.Lines(stat) {
		added, rest, _ := strings.Cut(line, "\t")
		removed, _, _ := strings.Cut(rest, "\t")
		c.Files++
		a, _ := strconv.Atoi(added) // "-" for a binary file: no lines
		r, _ := strconv.Atoi(removed)
		c.Added, c.Removed = c.Added+a, c.Removed+r
	}
	if branch != "" {
		repo := s.reviewRepo(ctx, run, git, x, card, branch)
		store, err := review.Open(s.reviewsRoot(), repo, branch)
		if err != nil {
			return nil, "The review of " + x.Name + " cannot open its comments: " + err.Error()
		}
		c.Comments = len(store.Unsent(head))
	}
	return &c, ""
}
