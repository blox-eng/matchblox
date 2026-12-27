package review

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func openStore(t *testing.T, root, repo, branch string) *Store {
	t.Helper()
	s, err := Open(root, repo, branch)
	if err != nil {
		t.Fatalf("Open(%q, %q): %v", repo, branch, err)
	}
	return s
}

func comment(head, file string, line int, text string) Comment {
	return Comment{File: file, Line: line, Side: "new", Code: "return nil", Text: text, Head: head, At: time.Unix(1700000000, 0).UTC()}
}

func TestApprovalBindsOneHead(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	if err := s.Approve("3f9a2c1", "desk", Target{URL: "u", Ref: "refs/heads/feat"}); err != nil {
		t.Fatal(err)
	}
	if !s.Approved("3f9a2c1") {
		t.Fatal("3f9a2c1 is not approved")
	}
	if s.Approved("8b0e4d2") {
		t.Fatal("8b0e4d2 is approved without a yes")
	}
}

func TestApprovalNamesItsSource(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	if err := s.Approve("3f9a2c1", "phone", Target{URL: "u", Ref: "refs/heads/feat"}); err == nil {
		t.Fatal("Approve from an unknown source: no error")
	}
}

func TestUnsentCommentsSurvive(t *testing.T) {
	root := t.TempDir()
	s := openStore(t, root, "acme/shop", "feat/ux-pass")
	want := []Comment{comment("3f9a2c1", "main.go", 12, "why nil?"), comment("3f9a2c1", "app.go", 4, "name it")}
	for _, c := range want {
		if err := s.Comment(c); err != nil {
			t.Fatal(err)
		}
	}
	again := openStore(t, root, "acme/shop", "feat/ux-pass")
	got := again.Unsent("3f9a2c1")
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("after reopen: %+v, want %+v", got, want)
	}
	if h := again.History(); len(h) != 0 {
		t.Fatalf("history before a send: %+v", h)
	}
}

func TestSendMovesComments(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	for _, c := range []Comment{comment("3f9a2c1", "main.go", 12, "a"), comment("3f9a2c1", "main.go", 30, "b")} {
		if err := s.Comment(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sent("3f9a2c1"); err != nil {
		t.Fatal(err)
	}
	if u := s.Unsent("3f9a2c1"); len(u) != 0 {
		t.Fatalf("unsent after Sent: %+v", u)
	}
	if u := s.Unsent("8b0e4d2"); len(u) != 0 {
		t.Fatalf("new head lists unsent: %+v", u)
	}
	h := s.History()
	if len(h) != 1 {
		t.Fatalf("history: %+v, want one send", h)
	}
	e := h[0]
	if e.Kind != "send" || e.Head != "3f9a2c1" || e.Repo != "acme/shop" || e.Branch != "ux-pass" || len(e.Comments) != 2 {
		t.Fatalf("entry: %+v", e)
	}
	if len(e.Files) != 1 || e.Files[0] != "main.go" {
		t.Fatalf("files: %v, want [main.go]", e.Files)
	}
}

func TestSendTwiceIsOneSend(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	if err := s.Comment(comment("3f9a2c1", "main.go", 1, "a")); err != nil {
		t.Fatal(err)
	}
	if err := s.Sent("3f9a2c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Sent("3f9a2c1"); !errors.Is(err, ErrNothingToSend) {
		t.Fatalf("second Sent: %v, want ErrNothingToSend", err)
	}
	if h := s.History(); len(h) != 1 {
		t.Fatalf("history: %d entries, want 1", len(h))
	}
}

func TestTwoApprovalsAtOnce(t *testing.T) {
	root := t.TempDir()
	desk := openStore(t, root, "acme/shop", "ux-pass")
	pocket := openStore(t, root, "acme/shop", "ux-pass")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, a := range []struct {
		s    *Store
		from string
	}{{desk, "desk"}, {pocket, "pocket"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = a.s.Approve("3f9a2c1", a.from, Target{URL: "u", Ref: "refs/heads/feat"})
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !desk.Approved("3f9a2c1") {
		t.Fatal("not approved")
	}
	if h := desk.History(); len(h) != 1 || h[0].Kind != "ok" {
		t.Fatalf("history: %+v, want one ok", h)
	}
}

func TestDiscardNeedsYes(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	if err := s.Comment(comment("3f9a2c1", "main.go", 1, "a")); err != nil {
		t.Fatal(err)
	}
	if err := s.Discard(""); err == nil {
		t.Fatal("Discard without yes: no error")
	}
	if u := s.Unsent("3f9a2c1"); len(u) != 1 {
		t.Fatalf("comments after a refused discard: %+v", u)
	}
	if err := s.Discard("yes"); err != nil {
		t.Fatal(err)
	}
	if u := s.Unsent("3f9a2c1"); len(u) != 0 {
		t.Fatalf("comments after discard: %+v", u)
	}
}

func TestHistoryIsPerRepo(t *testing.T) {
	root := t.TempDir()
	shop := openStore(t, root, "acme/shop", "ux-pass")
	if err := shop.Approve("3f9a2c1", "desk", Target{URL: "u", Ref: "refs/heads/feat"}); err != nil {
		t.Fatal(err)
	}
	web := openStore(t, root, "acme/web", "ux-pass")
	if h := web.History(); len(h) != 0 {
		t.Fatalf("acme/web history: %+v", h)
	}
	if web.Approved("3f9a2c1") {
		t.Fatal("acme/web sees acme/shop's approval")
	}
	if h := shop.History(); len(h) != 1 || h[0].Repo != "acme/shop" {
		t.Fatalf("acme/shop history: %+v", h)
	}
}

func TestBaseIsKeptOnce(t *testing.T) {
	root := t.TempDir()
	s := openStore(t, root, "acme/shop", "ux-pass")
	if err := s.SetBase("main"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBase("dev"); err != nil {
		t.Fatal(err)
	}
	if b := openStore(t, root, "acme/shop", "ux-pass").Base(); b != "main" {
		t.Fatalf("Base() = %q, want main", b)
	}
}

func TestStoreRefusesEscapingNames(t *testing.T) {
	for _, n := range []struct{ repo, branch string }{
		{"../x", "main"},
		{"a/../../b", "main"},
		{"acme/shop", "../x"},
		{"acme/shop", "a/../../b"},
		{"", "main"},
		{"acme/shop", ""},
		{"..", "main"},
	} {
		if _, err := Open(t.TempDir(), n.repo, n.branch); err == nil {
			t.Errorf("Open(%q, %q): no error", n.repo, n.branch)
		}
	}
}

// A second comment on a line takes the first one's place, and a comment
// with no text takes the line's comment away, as in the review pane.
func TestACommentReplacesItsLine(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "ux-pass")
	for _, c := range []Comment{comment("3f9a2c1", "main.go", 12, "first"), comment("3f9a2c1", "main.go", 12, "second"), comment("3f9a2c1", "app.go", 4, "keep")} {
		if err := s.Comment(c); err != nil {
			t.Fatal(err)
		}
	}
	if u := s.Unsent("3f9a2c1"); len(u) != 2 || u[0].Text != "second" || u[1].Text != "keep" {
		t.Fatalf("unsent %+v, want second and keep", u)
	}
	if err := s.Comment(comment("3f9a2c1", "main.go", 12, "")); err != nil {
		t.Fatal(err)
	}
	if u := s.Unsent("3f9a2c1"); len(u) != 1 || u[0].Text != "keep" {
		t.Fatalf("unsent %+v, want keep only", u)
	}
}

// A comment is one a first line: the same range again replaces it, and a
// comment on the first line with no end (the console's, an old app's)
// edits the range and keeps its end.
func TestARangeKeepsOneComment(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "feat/ux-pass")
	ranged := func(end int, text string) Comment {
		c := comment("3f9a2c1", "main.go", 12, text)
		c.End = end
		return c
	}
	for _, c := range []Comment{ranged(15, "first"), ranged(15, "again"), ranged(0, "the line alone")} {
		if err := s.Comment(c); err != nil {
			t.Fatal(err)
		}
	}
	got := s.Unsent("3f9a2c1")
	if len(got) != 1 || got[0].Text != "the line alone" || got[0].End != 15 {
		t.Fatalf("kept %+v", got)
	}
	if err := s.Comment(ranged(0, "")); err != nil {
		t.Fatal(err)
	}
	if got := s.Unsent("3f9a2c1"); len(got) != 0 {
		t.Fatalf("a delete by the first line kept %+v", got)
	}
}

// A range keeps its lines and its code through an edit and a move that name
// no end, as an older console makes them, and into the history.
func TestARangeKeepsItsLines(t *testing.T) {
	s := openStore(t, t.TempDir(), "acme/shop", "feat/ux-pass")
	c := comment("3f9a2c1", "main.go", 12, "why")
	c.End, c.Code = 14, "a\nb\nc"
	edit := comment("3f9a2c1", "main.go", 12, "why not")
	edit.Code = "a"
	moved := comment("8b0e4d2", "main.go", 20, "why not")
	moved.Code = "a"
	for _, err := range []error{s.Comment(c), s.Comment(edit), s.Move(edit, moved)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := s.Unsent("8b0e4d2")
	if len(got) != 1 || got[0].Line != 20 || got[0].End != 22 || got[0].Code != "a\nb\nc" || got[0].Text != "why not" {
		t.Fatalf("kept %+v", got)
	}
	if err := s.SentPaste(Entry{Head: "8b0e4d2", Comments: got, Paste: "p"}); err != nil {
		t.Fatal(err)
	}
	h := s.History()
	if len(s.Unsent("8b0e4d2")) != 0 || len(h) != 1 || h[0].Kind != "send" || h[0].Comments[0].End != 22 {
		t.Fatalf("history %+v", h)
	}
}

func TestClipCode(t *testing.T) {
	for _, c := range []struct{ code, want string }{
		{"ab\n\ncd", "ab\n\ncd"},
		{"abcdefgh", "abcde…"},
		{"abc\ndef\ng", "abc\n… 2 more lines"},
		{"abc\ndef", "abc\n… 1 more line"},
	} {
		if got := ClipCode(c.code, 5); got != c.want {
			t.Errorf("ClipCode(%q) = %q, want %q", c.code, got, c.want)
		}
	}
}
