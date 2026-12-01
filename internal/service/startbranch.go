package service

import (
	"context"
	"maps"
	"strings"

	"github.com/blox-eng/matchblox/internal/review"
)

// startBranchOf is the branch dir is on now: `git rev-parse --abbrev-ref
// HEAD`. "" when dir is no checkout, git does not answer, or HEAD is
// detached: the review then diffs against the host's default branch.
func (s *Service) startBranchOf(ctx context.Context, dir string) string {
	git := s.WorkGit
	if git == nil {
		git = workGit
	}
	out, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	branch := strings.TrimSpace(out)
	if err != nil || branch == "" || branch == "HEAD" || strings.ContainsAny(branch, "\n\x00") {
		return ""
	}
	return branch
}

// recordStartBranch keeps the branch a session started from, by the
// session's name, for the review. Only a start the owner confirmed in a
// folder that had a branch comes here. The reviews store of the branch dir
// is on keeps it too, for the push hook, which has no service.
func (s *Service) recordStartBranch(ctx context.Context, name, dir, branch string) {
	if name == "" || branch == "" {
		return
	}
	if dir != "" {
		s.recordBase(ctx, dir, branch)
	}
	s.mu.Lock()
	next := maps.Clone(s.cur.StartBranch)
	if next == nil {
		next = map[string]string{}
	}
	next[name] = branch
	s.cur.StartBranch = next
	delete(s.startSeen, name) // a new session of that name: seen again from its first sample
	s.mu.Unlock()
	s.broadcast()
}

// recordBase keeps base in the reviews store of the branch dir is on.
// Still on base, the branch is no base of itself: the review's fallbacks.
func (s *Service) recordBase(ctx context.Context, dir, base string) {
	on := s.startBranchOf(ctx, dir)
	if on == "" || on == base {
		return
	}
	run := func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		out, err := workGit(ctx, dir, args...)
		return []byte(out), err
	}
	if st, err := review.Open(s.reviewsRoot(), review.RepoKey(ctx, run, dir), on); err == nil {
		_ = st.SetBase(base) // no record: the review's own fallbacks
	}
}

// pruneStartBranch forgets the start branch of a session that was seen
// and is gone, so a later session by hand under the same name does not
// inherit it. A start the sampler has not seen yet stays. Hold s.mu.
func (s *Service) pruneStartBranch() {
	if len(s.cur.StartBranch) == 0 {
		return
	}
	live := map[string]bool{}
	for _, x := range s.cur.Sessions {
		live[x.Name] = true
	}
	var next map[string]string
	for name := range s.cur.StartBranch {
		switch {
		case live[name]:
			if s.startSeen == nil {
				s.startSeen = map[string]bool{}
			}
			s.startSeen[name] = true
		case s.startSeen[name]:
			if next == nil {
				next = maps.Clone(s.cur.StartBranch)
			}
			delete(next, name)
			delete(s.startSeen, name)
		}
	}
	if next != nil {
		if len(next) == 0 {
			next = nil
		}
		s.cur.StartBranch = next
	}
}
