package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// reviewLead starts each review the desk pastes (reviewText).
const reviewLead = "Review of "

// reviewEntries are es with each review the app sent to st's session as a
// review entry, when st's client draws them: the same text, sent from the
// app within sentWithin of the line. Callers hold st.mu.
func (s *Service) reviewEntries(st *chatStream, es []chat.Entry) []chat.Entry {
	if !st.reviews {
		return es
	}
	out := slices.Clone(es)
	for i, e := range out {
		if e.Kind != chat.KindUser || !strings.HasPrefix(e.Text, reviewLead) {
			continue
		}
		if st.reviewStore == nil {
			if st.reviewStore = s.reviewStoreOf(st.x); st.reviewStore == nil {
				return out
			}
		}
		paste := lineSum(e.Text)
		for _, h := range st.reviewStore.History() {
			if h.Kind != "send" || h.Paste != paste || (e.Time.Sub(h.At)).Abs() > sentWithin {
				continue
			}
			out[i].Kind = chat.KindReview
			out[i].Extra = map[string]string{
				"against":  againstOf(e.Text),
				"comments": strconv.Itoa(len(h.Comments)),
				"files":    strings.Join(h.Files, ","),
				"head":     h.Head,
				"time":     h.At.UTC().Format(time.RFC3339),
			}
			break
		}
	}
	return out
}

// againstOf is what the review text names its change against.
func againstOf(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	i := strings.LastIndex(first, " against ")
	if i < 0 {
		return ""
	}
	against, _, _ := strings.Cut(first[i+len(" against "):], ": ")
	return against
}

// reviewStoreOf is the store of the review of x, as a review that names no
// card keeps it; nil when git cannot name x's branch.
func (s *Service) reviewStoreOf(x sample.Session) *review.Store {
	s.mu.Lock()
	card, carded := review.CardOf(s.cur.Reviews, x.Pane, x.Name)
	s.mu.Unlock()
	if carded && card.Dir != "" {
		x.Cwd = card.Dir
	}
	x.Cwd = realPath(x.Cwd)
	ctx, cancel := context.WithTimeout(context.Background(), reviewMatchTimeout)
	defer cancel()
	run := s.reviewGit()
	git := func(args ...string) (string, error) {
		out, err := run(ctx, x.Cwd, args...)
		return strings.TrimSpace(string(out)), err
	}
	branch := card.Branch
	if !carded {
		branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
		card = review.Summary{}
	}
	if branch == "" {
		return nil
	}
	store, err := review.Open(s.reviewsRoot(), s.reviewRepo(ctx, run, git, x, card, branch), branch)
	if err != nil {
		return nil
	}
	return store
}
