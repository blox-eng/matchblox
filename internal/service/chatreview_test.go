package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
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
	if x["against"] != "main" || x["comments"] != "2" || x["time"] != at.Format(time.RFC3339) {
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
	got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(text, at.Add(25*time.Hour)))
	if got[0].Kind != chat.KindUser {
		t.Fatalf("entries %+v", got)
	}
}

// A busy agent takes the review when its turn ends, long after the send.
func TestAReviewTakenLateIsACard(t *testing.T) {
	w, text, at := sentReview(t)
	got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(text, at.Add(40*time.Minute)))
	if got[0].Kind != chat.KindReview {
		t.Fatalf("entries %+v", got)
	}
}

// One send is one card, read again or not: the same words typed after it
// are the builder's.
func TestOneSendIsOneCard(t *testing.T) {
	w, text, at := sentReview(t)
	es := typedEntry(text, at.Add(time.Second))
	es = append(es, chat.Entry{ID: "u2", Kind: chat.KindUser, Text: text, Time: at.Add(time.Minute)})
	for range 2 {
		got := w.s.reviewEntries(reviewStream(t, w, true), es)
		if got[0].Kind != chat.KindReview || got[1].Kind != chat.KindUser {
			t.Fatalf("entries %+v", got)
		}
	}
}

// keptComment keeps a comment on line 1 of a.go and gives the act that
// sends it.
func keptComment(t *testing.T, w *scanWorld) proto.ReviewAct {
	t.Helper()
	head := w.commit("a.go")
	at := proto.ReviewAct{Head: head, Dir: readReview(t, w, pocketHello).Dir}
	in := at
	in.Comment = reviewComment("a.go", 1, "say why")
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, in); res.Err != "" {
		t.Fatalf("comment: %+v", res)
	}
	return at
}

// The chat polls the transcript while the paste still runs: the line is a
// card then too.
func TestAReviewOnItsWayIsACard(t *testing.T) {
	w, fake := reviewActWorld(t)
	at := keptComment(t, w)
	var kind chat.Kind
	w.s.Actions.Run = func(argv []string) error {
		if argv[len(argv)-1] == "Enter" {
			got := w.s.reviewEntries(reviewStream(t, w, true), typedEntry(fake.Loads()[0].Text, time.Now()))
			kind = got[0].Kind
		}
		return nil
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, at); res.Err != "" || kind != chat.KindReview {
		t.Fatalf("send %+v, kind %q", res, kind)
	}
}

// Hostile: the agent asks a question between the check and the paste, or
// between the paste and Enter. The send says so, and the comments stay.
func TestAReviewThatDidNotGoKeepsItsComments(t *testing.T) {
	for steps, want := range []string{"it asks you now", "the review is in the prompt of ux-pass, not entered: it asks you now"} {
		w, _ := reviewActWorld(t)
		at := keptComment(t, w)
		n := 0
		w.s.Actions.Check = func(advice.Guard) error {
			if n++; n > steps {
				return errors.New("it asks you now")
			}
			return nil
		}
		res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, at)
		if res.Err != want || len(w.store("feat").Unsent(at.Head)) != 1 || len(w.store("feat").History()) != 0 {
			t.Fatalf("after %d steps: %+v, history %+v", steps, res, w.store("feat").History())
		}
	}
}

// A comment kept from another device while the paste runs was not in it.
func TestACommentKeptDuringASendStays(t *testing.T) {
	w, _ := reviewActWorld(t)
	at := keptComment(t, w)
	w.s.Actions.Run = func(argv []string) error {
		if argv[len(argv)-1] == "Enter" {
			late := *reviewComment("a.go", 2, "late")
			late.Head = at.Head
			return w.store("feat").Comment(late)
		}
		return nil
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, at); res.Err != "" {
		t.Fatalf("send: %+v", res)
	}
	left, h := w.store("feat").Unsent(at.Head), w.store("feat").History()
	if len(left) != 1 || left[0].Text != "late" || len(h) != 1 || len(h[0].Comments) != 1 {
		t.Fatalf("left %+v, history %+v", left, h)
	}
}

// Hostile: another agent runs in the pane now. An act of the review opened
// on the first one reaches neither.
func TestAReviewIsOfItsSession(t *testing.T) {
	w, fake := reviewActWorld(t)
	at := keptComment(t, w)
	x, _ := w.s.sessionAt("%0")
	at.Session = sample.PhoneID(x)
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentsPrefix, at); res.Err != "" {
		t.Fatalf("its own session: %+v", res)
	}
	w.s.mu.Lock()
	w.s.cur.Sessions[0].PID++
	w.s.mu.Unlock()
	for _, prefix := range []string{proto.ReviewPrefix, proto.ReviewSendPrefix} {
		if res := reviewActAs(t, w, pocketHello, prefix, at); res.Err != "the session of this review ended · open the chat again" {
			t.Fatalf("%s: %+v", prefix, res)
		}
	}
	if len(fake.Loads()) != 0 {
		t.Fatal("the new agent got the review")
	}
}

// The app's flag reaches the entries of a line that arrives live, of an
// open, of an older page and of a resume.
func TestAPhoneGetsReviewEntries(t *testing.T) {
	w, text, at := sentReview(t)
	x, _ := w.s.sessionAt("%0")
	x.Agent, x.Transcript = "claude", writeRows(t, chatLines(0, 2))
	home := w.s.Home
	chatSeat(t, w.s, x)
	w.s.Home = home // where the review world paired the phone
	c := helloOver(t, w.s, 0, chatHello)
	ask := proto.ChatOpen{ID: sample.PhoneID(x), N: 40, Reviews: true}
	chatAsk(t, c, proto.KindChatOpen, "o1", ask)
	feed := chatFeed(c)
	appendChat(t, x.Transcript, typedRow("r1", text, at.Add(time.Second))+chatLines(2, 3))
	if got := chatUntil(t, feed, 2); got[0].Kind != "review" || got[0].Extra["comments"] != "2" {
		t.Fatalf("batch: %+v", got)
	}

	c = helloOver(t, w.s, 0, chatHello)
	open := chatAsk(t, c, proto.KindChatOpen, "o2", ask)
	if len(open.Entries) != 4 || open.Entries[2].Kind != "review" {
		t.Fatalf("open: %+v", open)
	}
	older := chatAsk(t, c, proto.KindChatOlder, "p1", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[3].At, N: 1})
	if len(older.Entries) != 1 || older.Entries[0].Kind != "review" {
		t.Fatalf("older: %+v", older)
	}
	after := open.Entries[1].At + "|" + open.Entries[1].ID
	resumed := chatAsk(t, helloOver(t, w.s, 0, chatHello), proto.KindChatResume, "r1", proto.ChatResume{ID: ask.ID, N: 40, After: after, Reviews: true})
	if len(resumed.Entries) != 2 || resumed.Entries[0].Kind != "review" {
		t.Fatalf("resume: %+v", resumed)
	}
	ask.Reviews = false
	if plain := chatAsk(t, helloOver(t, w.s, 0, chatHello), proto.KindChatOpen, "o3", ask); len(plain.Entries) != 4 || plain.Entries[2].Kind != "user" {
		t.Fatalf("an older app: %+v", plain)
	}
}

// A long range names every line and shows whole ones, blank ones too.
func TestReviewTextClipsByWholeLines(t *testing.T) {
	code := "func a() {\n\n\treturn\n" + strings.Repeat(strings.Repeat("x", 99)+"\n", 9) + "}"
	got := reviewText("ux-pass", "main", []review.Comment{{File: "a.go", Line: 1, End: 13, Side: "new", Code: code, Text: "why\n"}})
	if !strings.Contains(got, "1. a.go:1-13\n   func a() {\n\n   \treturn\n   xxx") || !strings.Contains(got, "x\n   … 8 more lines\n   why\n") {
		t.Fatalf("text:\n%s", got)
	}
}

// Hostile: the agent of the review ends after the act was checked, and
// another starts in its pane. The review does not go to it.
func TestAReviewNeverGoesToTheNextAgent(t *testing.T) {
	w, fake := reviewActWorld(t)
	at := keptComment(t, w)
	x, _ := w.s.sessionAt("%0")
	at.Session = sample.PhoneID(x)
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		w.s.mu.Lock()
		w.s.cur.Sessions[0].PID = x.PID + 1 // git runs after the check
		w.s.mu.Unlock()
		return gitread.Run(ctx, dir, args...)
	}
	res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, at)
	if res.Err != "another agent runs in %0 now" || len(fake.Loads()) != 0 || len(w.store("feat").Unsent(at.Head)) != 1 {
		t.Fatalf("send %+v, pasted %d", res, len(fake.Loads()))
	}
}

// An ok whose line the agent did not take is kept, and says so.
func TestAnOKTheAgentDidNotTakeSaysSo(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	at := proto.ReviewAct{Head: head, Dir: readReview(t, w, pocketHello).Dir}
	var kept proto.ReviewComments
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentsPrefix, at); res.Err != "" || json.Unmarshal(res.Body, &kept) != nil || kept.For == nil {
		t.Fatalf("comments: %+v", res)
	}
	at.ReviewFor = *kept.For
	w.s.Actions.Check = func(advice.Guard) error { return errors.New("it asks you now") }
	res := reviewActAs(t, w, pocketHello, proto.ReviewOKPrefix, at)
	if res.Err != "" || !strings.Contains(res.Note, "ux-pass was not told: it asks you now") {
		t.Fatalf("ok: %+v", res)
	}
}

// The same review went twice, and a chat that knows neither send reads the
// newer line first: each line is the card of its own send.
func TestTheSameReviewSentTwice(t *testing.T) {
	first := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	text := "Review of ux-pass against main: 1 comment.\n"
	send := func(at time.Time) review.Entry { return review.Entry{Kind: "send", Paste: lineSum(text), At: at} }
	kept := []review.Entry{send(first), send(first.Add(time.Hour))}
	var r reviewSends
	for _, c := range []struct {
		id   string
		at   time.Duration
		want time.Time
	}{{"new", time.Hour + time.Second, kept[1].At}, {"old", time.Second, kept[0].At}} {
		h, ok := r.find(chat.Entry{ID: c.id, Kind: chat.KindUser, Text: text, Time: first.Add(c.at)}, kept)
		if !ok || !h.At.Equal(c.want) {
			t.Fatalf("%s: %v, %v", c.id, h.At, ok)
		}
	}
}

// A send of one session does not wait for the paste into another, and one
// that waited too long for its own says so.
func TestASendWaitsOnlyForItsPane(t *testing.T) {
	w, fake := reviewActWorld(t)
	at := keptComment(t, w)
	defer w.s.reviewSends.lock("%1")()
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, at); res.Err != "" || len(fake.Loads()) != 1 {
		t.Fatalf("send: %+v", res)
	}
}

// The console's sent marks only what it pasted: a comment the phone kept
// meanwhile stays. A console that names none marks them all, as before.
func TestTheConsolesSentMarksWhatItPasted(t *testing.T) {
	w, _ := reviewActWorld(t)
	at := keptComment(t, w)
	at.Dir = w.repo
	pasted := w.store("feat").Unsent(at.Head)[0]
	late := *reviewComment("a.go", 2, "late")
	late.Head = at.Head
	if err := w.store("feat").Comment(late); err != nil {
		t.Fatal(err)
	}
	in := at
	in.Sent = []review.Comment{{File: pasted.File, Line: pasted.Line, Side: pasted.Side, Text: pasted.Text}}
	if res := w.reviewAct(proto.ReviewSentPrefix, in); res.Err != "" {
		t.Fatalf("sent: %+v", res)
	}
	if left := w.store("feat").Unsent(at.Head); len(left) != 1 || left[0].Text != "late" {
		t.Fatalf("left %+v", left)
	}
	if res := w.reviewAct(proto.ReviewSentPrefix, at); res.Err != "" || len(w.store("feat").Unsent(at.Head)) != 0 {
		t.Fatalf("an old console: %+v", res)
	}
}
