package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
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
	x, card, carded := s.reviewCheckout(x)
	if x.Cwd == "" {
		return nil, "The folder of " + x.Name + " is not known."
	}
	if carded && card.Head == "" {
		return nil, "The review of " + x.Name + " cannot be read now."
	}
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
			if errors.Is(err, gitread.ErrNoRepo) {
				return &proto.ChatChange{}, "" // no repository: no change
			}
			return unread()
		}
		branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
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
		if ctx.Err() != nil {
			return unread() // the name is a guess: it can be another store
		}
		store, err := review.Open(s.reviewsRoot(), repo, branch)
		if err != nil { // the error can name a path of this machine
			fmt.Fprintln(os.Stderr, "matchblox: review comments:", err)
			return nil, "The comments kept for " + x.Name + " cannot be read on this host."
		}
		c.Comments = len(store.Unsent(head))
	}
	return &c, ""
}
