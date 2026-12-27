package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"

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
	w.commit("a.go")
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "diff" {
			return nil, errors.New("bad object")
		}
		return gitread.Run(ctx, dir, args...)
	}
	d := changeDestinations(t, w, true)
	if d.Change != nil || d.ChangeError == "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// A session in a folder that is no repository has no change: no branch,
// no file, and no warning.
func TestDestinationsOfASessionWithNoRepository(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = t.TempDir()
	w.s.mu.Unlock()
	d := changeDestinations(t, w, true)
	if d.Change == nil || *d.Change != (proto.ChatChange{}) || d.ChangeError != "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// A slow git does not hold the hand off sheet: the change has its own
// time, and past it the answer says so.
func TestASlowChangeDoesNotHoldTheDestinations(t *testing.T) {
	w, _ := reviewActWorld(t)
	old := changeTimeout
	changeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { changeTimeout = old })
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	start := time.Now()
	d := changeDestinations(t, w, true)
	if d.Change != nil || !strings.Contains(d.ChangeError, "too long") || time.Since(start) > 5*time.Second {
		t.Fatalf("change = %+v, error %q after %v", d.Change, d.ChangeError, time.Since(start))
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
