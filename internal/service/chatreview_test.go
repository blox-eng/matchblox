package service

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
)

// sentReview sends two comments on a.go from the phone and gives the text
// pasted into %0 and when the send was kept.
func sentReview(t *testing.T) (*scanWorld, string, time.Time) {
	t.Helper()
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	for _, line := range []int{1, 2} {
		c := reviewComment("a.go", line, "say why")
		if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: c}); res.Err != "" {
			t.Fatalf("comment: %+v", res)
		}
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, proto.ReviewAct{Head: head, Dir: read.Dir}); res.Err != "" {
		t.Fatalf("send: %+v", res)
	}
	h := w.store("feat").History()
	if len(h) != 1 || h[0].Paste == "" || len(fake.Loads()) != 1 {
		t.Fatalf("history %+v", h)
	}
	return w, fake.Loads()[0].Text, h[0].At
}

// reviewStream is the chat stream of %0, opened by an app that draws
// review entries or not.
func reviewStream(t *testing.T, w *scanWorld, reviews bool) *chatStream {
	t.Helper()
	x, ok := w.s.sessionAt("%0")
	if !ok {
		t.Fatal("no session in %0")
	}
	return &chatStream{x: x, reviews: reviews}
}

func typedEntry(text string, at time.Time) []chat.Entry {
	return []chat.Entry{{ID: "u1", Kind: chat.KindUser, Text: text, Time: at}}
}

func TestASentReviewIsACard(t *testing.T) {
	w, text, at := sentReview(t)
	got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(text, at.Add(10*time.Second)))
	if len(got) != 1 || got[0].Kind != chat.KindReview || got[0].Text != text {
		t.Fatalf("entries %+v", got)
	}
	x := got[0].Extra
	if x["against"] != "main" || x["comments"] != "2" || x["files"] != "a.go" || x["head"] == "" || x["time"] != at.Format(time.RFC3339) {
		t.Fatalf("extra %+v", x)
	}
}

// The same words with no send in the history are the builder's own line.
func TestATypedReviewStaysTheBuildersLine(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.commit("a.go")
	text := "Review of ux-pass against main: 1 comment.\n\n1. a.go:1\n   x\n   y\n"
	got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(text, time.Now()))
	if got[0].Kind != chat.KindUser {
		t.Fatalf("entries %+v", got)
	}
}

// An app of today draws no review entry: it keeps the line.
func TestAnOldAppGetsTheLine(t *testing.T) {
	w, text, at := sentReview(t)
	got := w.s.reviewEntries(reviewStream(t, w, false), typedEntry(text, at.Add(10*time.Second)))
	if got[0].Kind != chat.KindUser {
		t.Fatalf("entries %+v", got)
	}
}

func TestAReviewSentLongAgoIsNotMatched(t *testing.T) {
	w, text, at := sentReview(t)
	got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(text, at.Add(2*time.Minute)))
	if got[0].Kind != chat.KindUser {
		t.Fatalf("entries %+v", got)
	}
}
