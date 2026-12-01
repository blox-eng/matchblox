package review

import (
	"fmt"
	"slices"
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

func proposalsOf(t *testing.T, root, repo string) []Proposal {
	t.Helper()
	ps, err := Proposals(root, repo)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func TestKeywords(t *testing.T) {
	got := Keywords("This fails silently — say which file failed and why.")
	want := []string{"fail", "silent", "say", "file", "why"}
	if !slices.Equal(got, want) {
		t.Fatalf("Keywords = %q, want %q", got, want)
	}
	if got := Keywords("Skipped, running, is"); !slices.Equal(got, []string{"skip", "run"}) {
		t.Fatalf("Keywords = %q, want [skip run]", got)
	}
}

func TestThirdLikeCommentProposes(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments...)
	ps := proposalsOf(t, root, "acme/shop")
	if len(ps) != 1 {
		t.Fatalf("%d proposals, want one: %+v", len(ps), ps)
	}
	p := ps[0]
	var texts []string
	for _, c := range p.Comments {
		texts = append(texts, c.Text)
	}
	if !slices.Equal(texts, likeComments) {
		t.Fatalf("the proposal holds %q, want the three", texts)
	}
	if p.Repo != "acme/shop" || p.ID == "" {
		t.Fatalf("proposal %+v: no repo or id", p)
	}
	if p.Rule != "Say which file and why." || p.Slug != "say-which-file-and-why" {
		t.Fatalf("rule %q slug %q", p.Rule, p.Slug)
	}
	if again := proposalsOf(t, root, "acme/shop"); len(again) != 1 || again[0].ID != p.ID {
		t.Fatalf("a second read gives %+v: the id must hold", again)
	}
}

func TestUnlikeDoesNotJoin(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments[0], likeComments[1], "Rename this variable to count.")
	if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 0 {
		t.Fatalf("an unlike comment joined: %+v", ps)
	}
	if got := Keywords("Rename this variable to count."); len(shared(got, Keywords(likeComments[0]))) > 0 {
		t.Fatalf("Rename shares %q with the first", shared(got, Keywords(likeComments[0])))
	}
}

func TestTwoDoNotPropose(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments[:2]...)
	if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 0 {
		t.Fatalf("two comments proposed: %+v", ps)
	}
}

func TestOtherRepoDoesNotCount(t *testing.T) {
	root := t.TempDir()
	sendAll(t, root, "acme/shop", likeComments[:2]...)
	sendAll(t, root, "acme/blog", likeComments[2])
	for _, repo := range []string{"acme/shop", "acme/blog"} {
		if ps := proposalsOf(t, root, repo); len(ps) != 0 {
			t.Fatalf("%s proposes with another repository's comment: %+v", repo, ps)
		}
	}
}

// A dismissed cluster is proposed no more, even when a fourth like
// comment joins it.
func TestDecidedIsNotProposedAgain(t *testing.T) {
	for _, how := range []string{"no", "yes"} {
		root := t.TempDir()
		sendAll(t, root, "acme/shop", likeComments...)
		p := proposalsOf(t, root, "acme/shop")[0]
		decide := Dismiss
		if how == "yes" {
			decide = func(root, repo, id string) error { return Take(root, repo, id, 1) }
		}
		if err := decide(root, "acme/shop", p.ID); err != nil {
			t.Fatal(err)
		}
		sendAll(t, root, "acme/shop", "Say which file was skipped and why it was.")
		if ps := proposalsOf(t, root, "acme/shop"); len(ps) != 0 {
			t.Fatalf("%s: proposed again: %+v", how, ps)
		}
	}
	if err := Dismiss(t.TempDir(), "acme/shop", "nope"); err == nil {
		t.Fatal("a decision on no proposal: no error")
	}
}
