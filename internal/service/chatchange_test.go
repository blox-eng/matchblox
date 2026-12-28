package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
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

// The change of a session with a card is the card's: its folder, its head
// and its base, and the comments kept there.
func TestTheChangeOfACardIsTheCards(t *testing.T) {
	w, _ := reviewActWorld(t)
	base := w.commit("a.go")
	head := w.commit("b.go")
	card := review.Summary{Session: "ux-pass", Pane: "%0", Branch: "feat", Head: head, Base: base, State: "ready", Dir: w.repo}
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = t.TempDir()
	w.s.cur.Reviews = []review.Summary{card}
	w.s.mu.Unlock()
	got := changeDestinations(t, w, true).Change
	if got == nil || got.Head != head || got.Base != base[:7] || got.Files != 1 {
		t.Fatalf("change = %+v", got)
	}

	// Hostile: a card that could not be read names no head. The change is
	// not that of whatever is checked out.
	card.Head, card.State = "", "cannot-read"
	w.s.mu.Lock()
	w.s.cur.Reviews = []review.Summary{card}
	w.s.mu.Unlock()
	if d := changeDestinations(t, w, true); d.Change != nil || d.ChangeError == "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

func TestTheChangeOnNoBranch(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	w.git(w.repo, "checkout", "-q", "--detach")
	d := changeDestinations(t, w, true)
	if d.ChangeError != "" || d.Change == nil || d.Change.Branch != "" || d.Change.Head != head || d.Change.Files != 1 {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// Hostile: the sampler does not know the folder. Neither the change nor a
// review is that of the service's own folder.
func TestAnUnknownFolderIsNotTheServices(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = ""
	w.s.mu.Unlock()
	if d := changeDestinations(t, w, true); d.Change != nil || d.ChangeError != "The folder of ux-pass is not known." {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
	if res := actAs(t, w.s, pocketHello, proto.Act{RecID: proto.ReviewPrefix + "%0"}); res.Err != "the folder of ux-pass is not known" {
		t.Fatalf("read: %+v", res)
	}
}

// A repository git cannot read is not a folder with none.
func TestTheChangeOfABrokenRepository(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.ReviewGit = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("a partial clone") }
	if d := changeDestinations(t, w, true); d.Change != nil || d.ChangeError == "" {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// Time that runs out while git names the repository gives no count of
// another store's comments.
func TestASlowRepositoryNameIsNoCount(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.commit("a.go")
	old := changeTimeout
	changeTimeout = time.Second
	t.Cleanup(func() { changeTimeout = old })
	counted := false
	w.s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if counted {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		counted = args[0] == "diff"
		return gitread.Run(ctx, dir, args...)
	}
	if d := changeDestinations(t, w, true); d.Change != nil || !strings.Contains(d.ChangeError, "too long") {
		t.Fatalf("change = %+v, error %q", d.Change, d.ChangeError)
	}
}

// Hostile: a store that does not read says so with no path of the host.
func TestAStoreErrorNamesNoPath(t *testing.T) {
	w, _ := reviewActWorld(t)
	keptComment(t, w)
	files, _ := filepath.Glob(filepath.Join(w.s.reviewsRoot(), "*", "feat.json"))
	if len(files) != 1 {
		t.Fatalf("stores %q", files)
	}
	if err := os.WriteFile(files[0], []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d := changeDestinations(t, w, true); d.ChangeError != "The comments kept for ux-pass cannot be read on this host." {
		t.Fatalf("error %q", d.ChangeError)
	}
}
