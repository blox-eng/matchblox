package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The owner's three like comments, each sent in its own review.
var likeComments = []string{
	"Skipped with no word. Say which file and why.",
	"This fails silently — say which file failed and why.",
	"No message when the file is skipped: name the file and the reason.",
}

// sendAll sends each text as one review of repo, on its own head.
func sendAll(t *testing.T, root, repo string, texts ...string) {
	t.Helper()
	s := openStore(t, root, repo, "feat")
	for i, text := range texts {
		head := fmt.Sprintf("head%d", len(s.History()))
		if err := s.Comment(comment(head, "internal/sync/run.go", 10+i, text)); err != nil {
			t.Fatal(err)
		}
		if err := s.Sent(head); err != nil {
			t.Fatal(err)
		}
	}
}

// sendOne sends every text as one review of repo, at one head.
func sendOne(t *testing.T, root, repo string, texts ...string) {
	t.Helper()
	s := openStore(t, root, repo, "feat")
	head := fmt.Sprintf("head%d", len(s.History()))
	for i, text := range texts {
		if err := s.Comment(comment(head, "internal/sync/run.go", 10+i, text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sent(head); err != nil {
		t.Fatal(err)
	}
}

func proposalsOf(t *testing.T, root, repo string) []Proposal {
	t.Helper()
	ps, err := Proposals(root, repo)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// fakeProposer answers every ask with out, or err; it keeps the asks.
type fakeProposer struct {
	out  []Proposed
	err  error
	asks []Ask
}

func (f *fakeProposer) Propose(_ context.Context, a Ask) ([]Proposed, error) {
	f.asks = append(f.asks, a)
	return f.out, f.err
}

func learn(t *testing.T, root, repo string, p Proposer) []string {
	t.Helper()
	dropped, err := Learn(t.Context(), root, repo, p)
	if err != nil && !errors.Is(err, ErrFewComments) {
		t.Fatal(err)
	}
	return dropped
}

func TestLearnKeepsAValidProposal(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments...)
	p := &fakeProposer{out: []Proposed{{Rule: "Say which file was skipped and why.", CommentIDs: []string{"c1", "c2", "c3"}}}}
	if dropped := learn(t, root, "acme/shop", p); len(dropped) != 0 {
		t.Fatalf("dropped %q", dropped)
	}
	ask := p.asks[0]
	var texts []string
	for _, c := range ask.Comments {
		texts = append(texts, c.Text)
		if c.File != "internal/sync/run.go" || c.ID == "" {
			t.Fatalf("asked with %+v", c)
		}
	}
	if !slices.Equal(texts, likeComments) {
		t.Fatalf("asked with %q", texts)
	}
	ps := proposalsOf(t, root, "acme/shop")
	if len(ps) != 1 {
		t.Fatalf("%d proposals, want one: %+v", len(ps), ps)
	}
	got := ps[0]
	texts = nil
	for _, c := range got.Comments {
		texts = append(texts, c.Text)
	}
	if !slices.Equal(texts, likeComments) || got.Repo != "acme/shop" || got.Rule != "Say which file was skipped and why." {
		t.Fatalf("proposal %+v", got)
	}
	if want := "say-which-file-was-skipped-and-why-" + got.ID[:4]; got.Slug != want {
		t.Fatalf("slug %q, want %q", got.Slug, want)
	}
	// The same proposal again is kept once.
	learn(t, root, "acme/shop", p)
	if again := proposalsOf(t, root, "acme/shop"); len(again) != 1 || again[0].ID != got.ID {
		t.Fatalf("a second learn gives %+v", again)
	}
}

// Every proposal that breaks a rule is dropped with its reason; the
// valid one beside it is kept.
func TestLearnDropsInvalid(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments...)
	sendOne(t, root, "acme/shop", "one", "two", "three")
	decided := &fakeProposer{out: []Proposed{{Rule: "Name the file.", CommentIDs: []string{"c1", "c2", "c3"}}}}
	learn(t, root, "acme/shop", decided)
	if err := Dismiss(root, "acme/shop", proposalsOf(t, root, "acme/shop")[0].ID); err != nil {
		t.Fatal(err)
	}
	cases := map[string]Proposed{
		"two ids":      {Rule: "Say why.", CommentIDs: []string{"c1", "c2"}},
		"repeated ids": {Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c2"}},
		"unknown id":   {Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c99"}},
		"one send":     {Rule: "Count to three.", CommentIDs: []string{"c4", "c5", "c6"}},
		"decided":      {Rule: "Say which file.", CommentIDs: []string{"c3", "c2", "c1"}},
		"long rule":    {Rule: strings.Repeat("a", 299) + ".", CommentIDs: []string{"c1", "c2", "c4"}},
		"two rules":    {Rule: "Say why. Name the file.", CommentIDs: []string{"c1", "c2", "c4"}},
		"no rule":      {Rule: "  ", CommentIDs: []string{"c1", "c2", "c4"}},
		"escape":       {Rule: "Say why.\x1b]0;x\x07", CommentIDs: []string{"c1", "c2", "c4"}},
		"bidi":         {Rule: "Say why \u202e.", CommentIDs: []string{"c1", "c2", "c4"}},
		"c1 control":   {Rule: "Say why \u009b.", CommentIDs: []string{"c1", "c2", "c4"}},
	}
	for name, bad := range cases {
		dropped := learn(t, root, "acme/shop", &fakeProposer{out: []Proposed{bad}})
		if len(dropped) != 1 || dropped[0] == "" {
			t.Errorf("%s: dropped %q, want one reason", name, dropped)
		}
		if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 0 {
			t.Fatalf("%s: proposed %+v", name, ps)
		}
	}
	good := Proposed{Rule: "Say why, in one line.", CommentIDs: []string{"c1", "c4", "c5"}}
	learn(t, root, "acme/shop", &fakeProposer{out: []Proposed{cases["unknown id"], good}})
	if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 1 || ps[0].Rule != good.Rule {
		t.Fatalf("the valid one beside a bad one: %+v", ps)
	}
}

// The proposer reads the last 30 sent comments of the repository, and the
// rules already decided or open; a failure keeps nothing.
func TestLearnAsksWithTheLast30(t *testing.T) {
	root := t.TempDir()
	var texts []string
	for i := range 35 {
		texts = append(texts, fmt.Sprintf("comment %d", i))
	}
	sendAll(t, root, "acme/shop", texts...)
	sendAll(t, root, "acme/blog", "one", "two", "three")
	p := &fakeProposer{out: []Proposed{{Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c3"}}}}
	learn(t, root, "acme/shop", p)
	learn(t, root, "acme/shop", p)
	ask := p.asks[1]
	if len(ask.Comments) != 30 || ask.Comments[0].Text != "comment 5" || ask.Comments[29].Text != "comment 34" {
		t.Fatalf("asked with %d comments, %+v", len(ask.Comments), ask.Comments)
	}
	if !slices.Equal(ask.Rules, []string{"Say why."}) {
		t.Fatalf("asked with rules %q", ask.Rules)
	}
	failing := &fakeProposer{err: errors.New("no answer")}
	if _, err := Learn(t.Context(), root, "acme/blog", failing); err == nil {
		t.Fatal("a failed proposer: no error")
	}
	if ps := proposalsOf(t, root, "acme/blog"); len(ps) != 0 {
		t.Fatalf("a failed proposer proposed %+v", ps)
	}
}

func TestOtherRepoDoesNotCount(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments[:2]...)
	sendAll(t, root, "acme/blog", likeComments[2])
	p := &fakeProposer{out: []Proposed{{Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c3"}}}}
	for _, repo := range []string{"acme/shop", "acme/blog"} {
		learn(t, root, repo, p)
		if ps := proposalsOf(t, root, repo); len(ps) != 0 {
			t.Fatalf("%s proposes with another repository's comment: %+v", repo, ps)
		}
	}
	if len(p.asks) != 0 {
		t.Fatalf("fewer than 3 comments asked the proposer: %+v", p.asks)
	}
}

// A decided cluster is proposed no more, even when the proposer cites it
// again with a new rule.
func TestDecidedIsNotProposedAgain(t *testing.T) {
	for _, how := range []string{"no", "yes"} {
		root := t.TempDir()
		sendAll(t, root, "acme/shop", likeComments...)
		learn(t, root, "acme/shop", &fakeProposer{out: []Proposed{{Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c3"}}}})
		p := proposalsOf(t, root, "acme/shop")[0]
		decide := Dismiss
		if how == "yes" {
			decide = func(root, repo, id string) error { return Take(root, repo, id, 1) }
		}
		if err := decide(root, "acme/shop", p.ID); err != nil {
			t.Fatal(err)
		}
		learn(t, root, "acme/shop", &fakeProposer{out: []Proposed{{Rule: "Name the file.", CommentIDs: []string{"c2", "c1", "c3"}}}})
		if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 0 {
			t.Fatalf("%s: proposed again: %+v", how, ps)
		}
	}
	if err := Dismiss(t.TempDir(), "acme/shop", "nope"); err == nil {
		t.Fatal("a decision on no proposal: no error")
	}
}

// Two rules with the same words, or with none in ASCII, start on
// branches of their own.
func TestSlugIsUnique(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", "a1", "a2", "a3", "b1", "b2", "b3", "x1", "x2", "x3")
	learn(t, root, "acme/shop", &fakeProposer{out: []Proposed{
		{Rule: "Say why.", CommentIDs: []string{"c1", "c2", "c3"}},
		{Rule: "Say why!", CommentIDs: []string{"c4", "c5", "c6"}},
		{Rule: "Кажи защо.", CommentIDs: []string{"c7", "c8", "c9"}},
	}})
	ps := proposalsOf(t, root, "acme/shop")
	if len(ps) != 3 {
		t.Fatalf("%d proposals: %+v", len(ps), ps)
	}
	if ps[0].Slug == ps[1].Slug || !strings.HasPrefix(ps[0].Slug, "say-why-") {
		t.Fatalf("slugs %q and %q", ps[0].Slug, ps[1].Slug)
	}
	if want := "rule-" + ps[2].ID[:4]; ps[2].Slug != want {
		t.Fatalf("a rule with no ASCII word: slug %q, want %q", ps[2].Slug, want)
	}
}
