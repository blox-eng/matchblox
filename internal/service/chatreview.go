package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// reviewLead starts each review the desk pastes (reviewText).
const reviewLead = "Review of "

// reviewWithin is how long after its send a review may reach the
// transcript: a busy agent takes it when its turn ends.
const reviewWithin = 24 * time.Hour

// reviewStoreRetry is how long a chat waits before it asks git again for a
// store it could not name.
const reviewStoreRetry = time.Minute

// reviewStoreTimeout bounds that git: the chat waits for it.
var reviewStoreTimeout = 2 * time.Second

// reviewSends are the reviews the app sends: those whose paste is on its
// way, and the chat entry that shows each send.
type reviewSends struct {
	panes   sync.Map // pane → *sync.Mutex, held by the one send that runs there
	mu      sync.Mutex
	pending []review.Entry
	shown   map[string]string // a send's paste and time → its entry's id
}

// lock waits for a send that runs into pane, and gives its unlock.
func (r *reviewSends) lock(pane string) func() {
	v, _ := r.panes.LoadOrStore(pane, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// began notes a send before its paste; the func it gives ends it.
func (r *reviewSends) began(e review.Entry) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending = append(r.pending, e)
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.pending = slices.DeleteFunc(r.pending, func(o review.Entry) bool { return o.Paste == e.Paste && o.At.Equal(e.At) })
	}
}

// find is the send among kept and those on their way that wrote e: the same
// words, the newest before it that no other entry shows. One send is one
// entry: the same words again are the builder's.
func (r *reviewSends) find(e chat.Entry, kept []review.Entry) (review.Entry, bool) {
	paste := lineSum(e.Text)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range slices.Backward(slices.Concat(kept, r.pending)) {
		// A transcript's times are in milliseconds.
		inTime := !e.Time.Before(h.At.Truncate(time.Millisecond)) && e.Time.Sub(h.At) <= reviewWithin
		if h.Kind != "send" || h.Paste != paste || !inTime {
			continue
		}
		key := h.Paste + h.At.UTC().Format(time.RFC3339Nano)
		if id, ok := r.shown[key]; ok && id != e.ID {
			continue
		}
		if r.shown == nil {
			r.shown = map[string]string{}
		}
		r.shown[key] = e.ID
		return h, true
	}
	return review.Entry{}, false
}

// reviewEntries are es with each review the app sent to st's session as a
// review entry, when st's client draws them. Callers hold st.mu.
func (s *Service) reviewEntries(st *chatStream, es []chat.Entry) []chat.Entry {
	if !st.reviews {
		return es
	}
	out := slices.Clone(es)
	var kept []review.Entry
	read := false
	for i, e := range out {
		if e.Kind != chat.KindUser || !strings.HasPrefix(e.Text, reviewLead) {
			continue
		}
		if !read {
			kept, read = s.reviewHistory(st), true
		}
		h, ok := s.reviewSends.find(e, kept)
		if !ok {
			continue
		}
		out[i].Kind = chat.KindReview
		out[i].Extra = map[string]string{
			"against":  h.Against,
			"comments": strconv.Itoa(len(h.Comments)),
			"time":     h.At.UTC().Format(time.RFC3339),
		}
	}
	return out
}

// reviewHistory is the history of the repository of st's session, none
// when git cannot name it.
func (s *Service) reviewHistory(st *chatStream) []review.Entry {
	if st.reviewStore == nil {
		if time.Since(st.reviewTried) < reviewStoreRetry {
			return nil
		}
		st.reviewStore, st.reviewTried = s.reviewStoreOf(st.x), time.Now()
	}
	if st.reviewStore == nil {
		return nil
	}
	return st.reviewStore.History()
}

// reviewStoreOf is the store of the review of x, as a review that names no
// card keeps it; nil when git cannot name x's branch in time.
func (s *Service) reviewStoreOf(x sample.Session) *review.Store {
	x, card, carded := s.reviewCheckout(x)
	if x.Cwd == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), reviewStoreTimeout)
	defer cancel()
	run := s.reviewGit()
	git := func(args ...string) (string, error) {
		out, err := run(ctx, x.Cwd, args...)
		return strings.TrimSpace(string(out)), err
	}
	branch := card.Branch
	if !carded {
		branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
	}
	if branch == "" {
		return nil
	}
	repo := s.reviewRepo(ctx, run, git, x, card, branch)
	if ctx.Err() != nil {
		return nil // the name is a guess: it can be another store
	}
	store, err := review.Open(s.reviewsRoot(), repo, branch)
	if err != nil {
		return nil
	}
	return store
}

// reviewCheckout is x in the folder a review of it that names no card
// reads, "" unknown, and the card of that review.
func (s *Service) reviewCheckout(x sample.Session) (sample.Session, review.Summary, bool) {
	s.mu.Lock()
	card, carded := review.CardOf(s.cur.Reviews, x.Pane, x.Name)
	s.mu.Unlock()
	if !carded {
		card = review.Summary{}
	}
	if card.Dir != "" {
		x.Cwd = card.Dir
	}
	if x.Cwd != "" { // the real path of "" is the service's own folder
		x.Cwd = realPath(x.Cwd)
	}
	return x, card, carded
}
