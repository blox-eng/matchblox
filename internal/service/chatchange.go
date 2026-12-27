package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// changeTimeout is how long the change of a session may take to read: the
// hand off sheet waits for the same answer.
var changeTimeout = 3 * time.Second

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
	ctx, cancel := context.WithTimeout(ctx, changeTimeout)
	defer cancel()
	run := s.reviewGit()
	git := func(args ...string) (string, error) {
		out, err := run(ctx, x.Cwd, args...)
		return strings.TrimSpace(string(out)), err
	}
	unread := func() (*proto.ChatChange, string) {
		if ctx.Err() != nil {
			return nil, "The change of " + x.Name + " took too long to read."
		}
		return nil, "Git cannot read the change of " + x.Name + "."
	}
	head, branch := card.Head, card.Branch
	if !carded {
		var err error
		if head, err = git("rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}"); err != nil {
			if _, in := git("rev-parse", "--is-inside-work-tree"); in != nil && ctx.Err() == nil {
				return &proto.ChatChange{}, "" // no repository: no change
			}
			return unread()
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
		return unread()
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
