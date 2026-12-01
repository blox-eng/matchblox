package service

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
)

// reviewsEvery is how often the scan asks each match's checkout for its
// heads. A head that did not move costs three rev-parse calls.
const reviewsEvery = 5 * time.Second

// reviewScan is what the last scan read. Only the scan touches it.
type reviewScan struct {
	cfgStamp string
	cfg      config.Review
	seen     map[string]reviewSeen // by session name
}

// reviewSeen is one match as the last scan found it: the scan diffs again
// only when a field of the key changes.
type reviewSeen struct {
	key   reviewKey
	repo  string
	store *review.Store
	sum   *review.Summary // nil: nothing waits
}

type reviewKey struct {
	dir, branch, head, remote, store, cfg string
}

// reviewsLoop keeps Doc.Reviews. A service with no binary writes no hooks,
// so no push of its matches waits.
func (s *Service) reviewsLoop(ctx context.Context) {
	if s.Exe == "" {
		return
	}
	t := time.NewTicker(reviewsEvery)
	defer t.Stop()
	for {
		s.scanReviews(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scanReviews decides, for each match in a checkout on a branch, whether
// its push waits, the way the pre-push hold decides, and publishes those
// that wait or pushed without an approval.
func (s *Service) scanReviews(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	run := s.ReviewGit
	if run == nil {
		run = gitscan.Git
	}
	sc := &s.reviewScan
	if stamp := fileStamp(config.Path()); stamp != sc.cfgStamp || sc.seen == nil {
		cfg, _ := config.Load(config.Path()) // a broken config: the default gate, as the hold
		sc.cfgStamp, sc.cfg = stamp, cfg.Review
	}
	s.mu.Lock()
	sessions := s.cur.Sessions
	s.mu.Unlock()
	seen := make(map[string]reviewSeen, len(sessions))
	var sums []review.Summary
	for _, x := range sessions {
		if x.Name == "" || x.Cwd == "" {
			continue
		}
		if _, dup := seen[x.Name]; dup {
			continue
		}
		next := s.reviewOf(ctx, run, x.Name, x.Cwd, sc.seen[x.Name])
		seen[x.Name] = next
		if next.sum != nil {
			sums = append(sums, *next.sum)
		}
	}
	sc.seen = seen
	s.mu.Lock()
	same := reflect.DeepEqual(s.cur.Reviews, sums)
	s.cur.Reviews = sums
	s.mu.Unlock()
	if !same {
		s.broadcast()
	}
}

// reviewOf reads the heads of the match name in dir, and decides again
// only when they, its store or the config changed since last.
func (s *Service) reviewOf(ctx context.Context, run gitscan.Runner, name, dir string, last reviewSeen) reviewSeen {
	git := func(args ...string) string {
		out, err := run(ctx, dir, args...)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	next := reviewSeen{key: reviewKey{dir: dir, cfg: s.reviewScan.cfgStamp}}
	next.key.head = git("rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}")
	next.key.branch = git("symbolic-ref", "--short", "-q", "HEAD")
	if next.key.head == "" || next.key.branch == "" {
		return next // no checkout, or a detached HEAD: no branch to push
	}
	next.key.remote = review.RemoteHead(ctx, run, dir, next.key.branch)
	if last.key.dir == dir && last.repo != "" {
		next.repo = last.repo
	} else {
		next.repo = review.RepoKey(ctx, run, dir)
	}
	if last.store != nil && last.repo == next.repo && last.key.branch == next.key.branch {
		next.store = last.store
	} else {
		st, err := review.Open(s.reviewsRoot(), next.repo, next.key.branch)
		if err != nil {
			return next
		}
		next.store = st
	}
	next.key.store = next.store.Stamp()
	if next.key == last.key {
		next.sum = last.sum
		return next
	}
	next.sum = s.decideReview(ctx, run, name, dir, next)
	return next
}

// decideReview measures the head as the hold measures its push: from
// origin's commit of the branch, or, for a branch origin does not have, from
// where it leaves origin's default branch. A head origin has already is
// measured that second way: its push is done, and nothing approved it.
func (s *Service) decideReview(ctx context.Context, run gitscan.Runner, name, dir string, m reviewSeen) *review.Summary {
	head, remote := m.key.head, m.key.remote
	if m.store.Approved(head) {
		return nil
	}
	base := remote
	if remote == "" || remote == head {
		out, err := run(ctx, dir, "merge-base", "--end-of-options", head, "refs/remotes/origin/"+review.DefaultBranch(ctx, run, dir))
		if err != nil {
			return nil
		}
		base = strings.TrimSpace(string(out))
	}
	r, err := review.LoadAt(ctx, run, dir, base, head)
	if err != nil || len(r.Commits) == 0 {
		return nil
	}
	r.Repo, r.Branch = m.repo, m.key.branch
	cfg := s.reviewScan.cfg
	v := review.Decide(cfg.StopFor(m.repo), r, review.FactsFor(ctx, run, dir, r, m.store.History()), cfg.SurfacesOrDefault())
	if !v.Waits {
		return nil
	}
	state := "waits"
	if remote == head {
		state = "pushed-unreviewed"
	}
	sum := review.SummaryOf(name, r, v, state)
	return &sum
}

// fileStamp changes when the file at path changes; "-" when it is not there.
func fileStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}
