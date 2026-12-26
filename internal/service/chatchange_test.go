package service

import (
	"encoding/json"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// changeDestinations is the chat-destinations answer for %0 of the review world,
// full or not, as a desk relays it from the app.
func changeDestinations(t *testing.T, w *scanWorld, full bool) proto.ChatDestinations {
	t.Helper()
	x, ok := w.s.sessionAt("%0")
	if !ok {
		t.Fatal("no session in %0")
	}
	act := proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatDestinationsAct, Person: true}
	if full {
		act.Text = proto.ChatFull
	}
	res := w.s.chatAct(t.Context(), &client{relay: true}, "", act)
	var d proto.ChatDestinations
	if res.Err != "" || json.Unmarshal(res.Body, &d) != nil {
		t.Fatalf("destinations: %+v", res)
	}
	return d
}

func TestDestinationsNameTheChange(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commitFiles(map[string]string{"a.go": "one\ntwo\nthree\n", "README.md": ""})
	got := changeDestinations(t, w, true).Change
	want := proto.ChatChange{Branch: "feat", Base: "main", Head: head, Files: 2, Added: 3, Removed: 1}
	if got == nil || *got != want {
		t.Fatalf("change = %+v, want %+v", got, want)
	}
}

func TestDestinationsOfASessionWithNoChange(t *testing.T) {
	w, _ := reviewActWorld(t)
	d := changeDestinations(t, w, true)
	if d.Change == nil || d.Change.Files != 0 || d.Change.Branch != "feat" || d.ChangeError != "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// An app of today asks for the short answer and reads nothing new.
func TestDestinationsNotFullHaveNoChange(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.commit("a.go")
	if d := changeDestinations(t, w, false); d.Change != nil || d.ChangeError != "" {
		t.Fatalf("a short answer holds %+v, %q", d.Change, d.ChangeError)
	}
}

// A change git cannot read is said, never sent as a change of 0 files.
func TestDestinationsOfAChangeThatDoesNotRead(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = t.TempDir() // no repository
	w.s.mu.Unlock()
	d := changeDestinations(t, w, true)
	if d.Change != nil || d.ChangeError == "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

func TestChangeCountsTheKeptComments(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	c := reviewComment("a.go", 1, "name it for what it does")
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: c}); res.Err != "" {
		t.Fatalf("comment: %+v", res)
	}
	if got := changeDestinations(t, w, true).Change; got == nil || got.Comments != 1 || got.Files != 1 {
		t.Fatalf("change = %+v", got)
	}
}
