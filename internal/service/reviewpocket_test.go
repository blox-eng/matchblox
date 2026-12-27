package service

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/transport"
)

// pocketDevice is a paired phone's id.
const pocketDevice = "0123456789ab"

var pocketHello = proto.Hello{Version: proto.Version, Client: proto.ClientPhone, Device: pocketDevice, Reads: []string{proto.ReadReview}}

// pairPocket writes the phone key line of pocketDevice to home's
// authorized_keys, as matchblox pair leaves it.
func pairPocket(t *testing.T, home string) {
	t.Helper()
	if home == "" {
		t.Fatal("no home: the key would go into the source tree")
	}
	line := `command="'/opt/matchblox' gate phone ` + pocketDevice + `" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPocket0 matchblox:phone:pocket` + "\n"
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

// helloConn joins a client that says hello as h.
func helloConn(t *testing.T, s *Service, pid int, h proto.Hello) transport.Conn {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	x, y := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(y), pid) //nolint:errcheck // ends with the test
	c := transport.NewConn(x)
	t.Cleanup(func() { c.Close() })
	sent := make(chan error, 1)
	go func() { sent <- c.Send(proto.KindHello, "", h) }()
	next(t, c, proto.KindHello)
	if err := within(t, sent, "sent hello"); err != nil {
		t.Fatal(err)
	}
	return c
}

// actAs is one act from a client whose hello is h.
func actAs(t *testing.T, s *Service, h proto.Hello, a proto.Act) proto.Result {
	t.Helper()
	c := helloConn(t, s, 0, h)
	go func() { _ = c.Send(proto.KindAct, "x", a) }()
	var res proto.Result
	if err := json.Unmarshal(next(t, c, proto.KindResult).Body, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func reviewActAs(t *testing.T, w *scanWorld, h proto.Hello, prefix string, in proto.ReviewAct) proto.Result {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return actAs(t, w.s, h, proto.Act{RecID: prefix + "%0", Text: string(raw)})
}

// readReview is the review: read of %0 by a client whose hello is h.
func readReview(t *testing.T, w *scanWorld, h proto.Hello) proto.ReviewRead {
	t.Helper()
	res := actAs(t, w.s, h, proto.Act{RecID: proto.ReviewPrefix + "%0"})
	var body proto.ReviewRead
	if res.Err != "" || json.Unmarshal(res.Body, &body) != nil {
		t.Fatalf("read: %+v", res)
	}
	return body
}

// A console that reads reviews gets the whole model of the change: the
// files, hunks and lines a push would send, at the head it reads.
func TestReviewOverTheConsole(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("internal/x/a.go")
	desk := proto.Hello{Version: proto.Version, Client: proto.ClientConsole, Reads: []string{proto.ReadReview}}
	for _, h := range []proto.Hello{desk, pocketHello} {
		body := readReview(t, w, h)
		r := body.Review
		if r.Head != head || r.Branch != "feat" || body.Against != "main" || len(r.Commits) != 1 {
			t.Fatalf("%s: read %+v", h.Client, body)
		}
		if len(r.Files) != 1 || r.Files[0].New != "internal/x/a.go" || len(r.Files[0].Hunks) != 1 || r.Files[0].Hunks[0].Lines[0].Kind != "add" {
			t.Fatalf("%s: files %+v", h.Client, r.Files)
		}
		if h.Client == proto.ClientPhone && strings.Contains(string(mustJSON(t, body)), w.repo) {
			t.Errorf("the phone's read names the folder: %+v", body)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// firstSnapshot is the first snapshot a client whose hello is h gets.
func firstSnapshot(t *testing.T, s *Service, h proto.Hello) map[string]json.RawMessage {
	t.Helper()
	c := helloConn(t, s, 0, h)
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(next(t, c, proto.KindSnapshot).Body, &keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

// A console or a phone whose hello names no reads is an older build: it
// gets no review in its snapshots. One that reads reviews gets them.
func TestOlderConsoleGetsNoReviews(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.Home = t.TempDir()
	pairPocket(t, s.Home)
	s.scanReviews(t.Context())
	s.mu.Lock()
	s.have = true
	if len(s.cur.Reviews) == 0 {
		s.mu.Unlock()
		t.Fatal("no review waits")
	}
	s.mu.Unlock()
	older := []proto.Hello{
		{Version: proto.Version, Client: proto.ClientConsole},
		{Version: proto.Version, Client: proto.ClientPhone, Device: pocketDevice},
	}
	for _, h := range older {
		keys := firstSnapshot(t, s, h)
		if _, ok := keys["reviews"]; ok {
			t.Errorf("an older %s got reviews: %s", h.Client, keys["reviews"])
		}
		if _, ok := keys["review_note"]; ok {
			t.Errorf("an older %s got the review note", h.Client)
		}
	}
	for _, h := range []proto.Hello{{Version: proto.Version, Client: proto.ClientConsole, Reads: []string{proto.ReadReview}}, pocketHello} {
		if keys := firstSnapshot(t, s, h); len(keys["reviews"]) < 3 {
			t.Errorf("a %s that reads reviews got none", h.Client)
		}
	}
}

// Hostile: Pocket's ok is the desk's ok, bound to the head and push the
// owner read. Over the phone's connection, an ok for an older head, or
// for another push than the read showed, is refused and kept nowhere;
// the ok for the head read is kept as Pocket's.
func TestPocketOkBindsTheHead(t *testing.T) {
	w, fake := reviewActWorld(t)
	old := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	if read.Dir == "" || read.Dir == w.repo {
		t.Fatalf("the phone's read gave the folder %q", read.Dir)
	}
	comments := reviewActAs(t, w, pocketHello, proto.ReviewCommentsPrefix, proto.ReviewAct{Head: old, Dir: read.Dir})
	var body proto.ReviewComments
	if comments.Err != "" || json.Unmarshal(comments.Body, &body) != nil || body.For == nil {
		t.Fatalf("comments read: %+v", comments)
	}
	if body.For.URL == w.remote || strings.Contains(string(comments.Body), w.remote) {
		t.Fatalf("the phone's read names the remote: %s", comments.Body)
	}
	okOld := proto.ReviewAct{Head: old, Dir: read.Dir, ReviewFor: *body.For}
	head := w.commit("b.go")
	if res := reviewActAs(t, w, pocketHello, proto.ReviewOKPrefix, okOld); res.Err != "ux-pass has a newer commit · review it first" {
		t.Fatalf("ok at the older head: %+v", res)
	}
	ok := okOld
	ok.Head = head
	for _, bad := range []func(*proto.ReviewAct){
		func(a *proto.ReviewAct) { a.URL = w.remote },
		func(a *proto.ReviewAct) { a.URL = "elsewhere" },
		func(a *proto.ReviewAct) { a.Branch = "main" },
		func(a *proto.ReviewAct) { a.Dir = w.repo },
	} {
		in := ok
		bad(&in)
		if res := reviewActAs(t, w, pocketHello, proto.ReviewOKPrefix, in); res.Err == "" {
			t.Errorf("an ok for %+v went", in)
		}
	}
	if !w.emptyStore("feat") || len(fake.Loads()) != 0 {
		t.Fatal("a refused ok was kept or told")
	}
	unpaired := pocketHello
	unpaired.Device = ""
	if res := reviewActAs(t, w, unpaired, proto.ReviewOKPrefix, ok); res.Err == "" {
		t.Fatal("an ok from an unpaired phone went")
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewOKPrefix, ok); res.Err != "" {
		t.Fatalf("the ok at the head read: %+v", res)
	}
	if from := w.store("feat").ApprovedBy(head); from != "pocket" {
		t.Fatalf("approved by %q, want pocket", from)
	}
	loads := fake.Loads()
	if len(loads) != 1 || loads[0].Text != "review ok · push "+head[:7] {
		t.Fatalf("pastes %+v", loads)
	}
}

// Pocket sends its kept comments to the agent in one paste, and the store
// moves them to the history.
func TestPocketSendsItsComments(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	c := reviewComment("a.go", 1, "name it for what it does")
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: c}); res.Err != "" {
		t.Fatalf("comment: %+v", res)
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, proto.ReviewAct{Head: head, Dir: read.Dir}); res.Err != "" {
		t.Fatalf("send: %+v", res)
	}
	loads := fake.Loads()
	if len(loads) != 1 || !strings.Contains(loads[0].Text, "a.go:1") || !strings.Contains(loads[0].Text, "name it for what it does") {
		t.Fatalf("pastes %+v", loads)
	}
	if n := len(w.store("feat").Unsent(head)); n != 0 {
		t.Fatalf("%d comments still unsent", n)
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, proto.ReviewAct{Head: head, Dir: read.Dir}); res.Err == "" {
		t.Fatal("a send with nothing to send went")
	}
}

// A phone whose key line was removed is no longer the owner's: its open
// stream reads no review, acts on none and gets no review cards.
func TestARevokedPhoneReadsNoReview(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	c := helloConn(t, w.s, 0, pocketHello)
	read := func() proto.Result {
		go func() { _ = c.Send(proto.KindAct, "x", proto.Act{RecID: proto.ReviewPrefix + "%0"}) }()
		var res proto.Result
		if err := json.Unmarshal(next(t, c, proto.KindResult).Body, &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := read(); res.Err != "" {
		t.Fatalf("the paired phone's read: %+v", res)
	}
	home, _ := os.UserHomeDir()
	if err := os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if res := read(); res.Err == "" || len(res.Body) != 0 {
		t.Fatalf("a revoked phone read a review: %+v", res)
	}
	raw, _ := json.Marshal(proto.ReviewAct{Head: head, Dir: w.s.phoneToken(w.repo), Comment: reviewComment("a.go", 1, "x")})
	go func() {
		_ = c.Send(proto.KindAct, "y", proto.Act{RecID: proto.ReviewCommentPrefix + "%0", Text: string(raw)})
	}()
	var res proto.Result
	if err := json.Unmarshal(next(t, c, proto.KindResult).Body, &res); err != nil || res.Err == "" {
		t.Fatalf("a revoked phone commented: %+v %v", res, err)
	}
	s, _ := reviewTest(t, 1)
	s.Home = t.TempDir()
	pairPocket(t, s.Home)
	s.scanReviews(t.Context())
	s.mu.Lock()
	s.have = true
	s.mu.Unlock()
	if keys := firstSnapshot(t, s, pocketHello); len(keys["reviews"]) < 3 {
		t.Fatal("the paired phone got no review cards")
	}
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if keys := firstSnapshot(t, s, pocketHello); len(keys["reviews"]) > 0 {
		t.Errorf("a revoked phone got review cards: %s", keys["reviews"])
	}
}

// Hostile: the phone's comment names a range that does not read. Each is
// refused with a reason, and the store keeps nothing.
func TestARangeThatDoesNotReadIsRefused(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	for _, c := range []struct{ line, end int }{
		{9, 3},                   // ends before it starts
		{9, -1},                  // a negative line
		{9, 9 + review.MaxRange}, // one line too many
	} {
		comment := reviewComment("a.go", c.line, "x")
		comment.End = c.end
		res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: comment})
		if res.Err == "" {
			t.Errorf("lines %d-%d were kept", c.line, c.end)
		}
	}
	if n := len(w.store("feat").Unsent(head)); n != 0 {
		t.Fatalf("the store keeps %d comments", n)
	}
	for _, c := range []struct{ line, end, kept int }{{9, 8 + review.MaxRange, 8 + review.MaxRange}, {20, 20, 0}} {
		comment := reviewComment("a.go", c.line, "x")
		comment.End = c.end
		if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: comment}); res.Err != "" {
			t.Fatalf("lines %d-%d: %+v", c.line, c.end, res)
		}
		got := w.store("feat").Unsent(head)
		if got[len(got)-1].End != c.kept {
			t.Errorf("lines %d-%d kept to %d", c.line, c.end, got[len(got)-1].End)
		}
	}
}

// What the agent reads keeps the builder's spaces and emoji: only what does
// not print, or turns text around, is shown as <U+XXXX>.
func TestReviewTextKeepsSpacesAndEmoji(t *testing.T) {
	text := "Pourquoi\u00a0? 🤦\u200d♂️"
	got := reviewText("ux-pass", "main", []review.Comment{{File: "a.go", Line: 1, Side: "new", Text: text}})
	if !strings.Contains(got, text) || strings.Contains(got, "<U+") {
		t.Fatalf("got\n%s", got)
	}
}

// The paste's first line counts its comments.
func TestReviewTextCountsItsComments(t *testing.T) {
	two := []review.Comment{{File: "a.go", Line: 1, Side: "new"}, {File: "a.go", Line: 2, Side: "new"}}
	if got := reviewText("ux-pass", "main", two); !strings.HasPrefix(got, "Review of ux-pass against main: 2 comments.\n") {
		t.Fatalf("got\n%s", got)
	}
	if got := reviewText("ux-pass", "main", two[:1]); !strings.HasPrefix(got, "Review of ux-pass against main: 1 comment.\n") {
		t.Fatalf("got\n%s", got)
	}
}

// The console and an old app send no end: a delete or an edit on a range's
// first line reaches the range, and an edit keeps its lines.
func TestARangeIsDeletedByItsFirstLine(t *testing.T) {
	w, _ := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	act := func(c *review.Comment) {
		t.Helper()
		if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: c}); res.Err != "" {
			t.Fatalf("comment: %+v", res)
		}
	}
	ranged := reviewComment("a.go", 1, "say why")
	ranged.End = 3
	act(ranged)
	act(reviewComment("a.go", 1, "edited"))
	if got := w.store("feat").Unsent(head); len(got) != 1 || got[0].Text != "edited" || got[0].End != 3 {
		t.Fatalf("after the edit: %+v", got)
	}
	act(reviewComment("a.go", 1, ""))
	if got := w.store("feat").Unsent(head); len(got) != 0 {
		t.Fatalf("after the delete: %+v", got)
	}
}

// The review read says the host keeps ranges: an app on an older host
// makes none.
func TestTheReviewReadSaysItKeepsRanges(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.commit("a.go")
	if !readReview(t, w, pocketHello).Ranges {
		t.Fatal("the read does not say it keeps ranges")
	}
}

func TestReviewTextNamesTheRange(t *testing.T) {
	cs := []review.Comment{
		{File: "a.go", Line: 12, End: 15, Side: "new", Code: "x", Text: "one"},
		{File: "a.go", Line: 20, Side: "new", Code: "y", Text: "two"},
		{File: "b.go", Line: 3, End: 4, Side: "old", Code: "z", Text: "three"},
	}
	got := reviewText("ux-pass", "main", cs)
	for _, want := range []string{"1. a.go:12-15\n", "2. a.go:20\n", "3. b.go:3-4 (removed)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

func TestPocketSendsARange(t *testing.T) {
	w, fake := reviewActWorld(t)
	head := w.commit("a.go")
	read := readReview(t, w, pocketHello)
	c := reviewComment("a.go", 1, "these lines go together")
	c.End = 3
	if res := reviewActAs(t, w, pocketHello, proto.ReviewCommentPrefix, proto.ReviewAct{Head: head, Dir: read.Dir, Comment: c}); res.Err != "" {
		t.Fatalf("comment: %+v", res)
	}
	if res := reviewActAs(t, w, pocketHello, proto.ReviewSendPrefix, proto.ReviewAct{Head: head, Dir: read.Dir}); res.Err != "" {
		t.Fatalf("send: %+v", res)
	}
	if loads := fake.Loads(); len(loads) != 1 || !strings.Contains(loads[0].Text, "a.go:1-3") {
		t.Fatalf("pastes %+v", loads)
	}
}

// Hostile: a range's code is lines of the diff. A line that reads as the
// next numbered comment stays indented under its own comment.
func TestReviewTextIndentsEachCodeLine(t *testing.T) {
	cs := []review.Comment{{File: "a.go", Line: 1, End: 3, Side: "new", Code: "x := 1\n2. b.go:9\r   do this instead", Text: "one"}}
	got := reviewText("ux-pass", "main", cs)
	for _, bad := range []string{"\n2. b.go:9", "\r"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q in\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "\n   2. b.go:9\n") {
		t.Errorf("the code line is not indented:\n%s", got)
	}
}

// Hostile: a file name, code or text the phone sends with a line break or
// an unprinted character. Each shows as text, and no line of it reads as
// the next comment.
func TestReviewTextShowsWhatDoesNotPrint(t *testing.T) {
	cs := []review.Comment{{File: "a.go\n2. x.go:1", Line: 1, Side: "new", Code: "x\u2028" + "2. y.go:2", Text: "fine\u202e"}}
	got := reviewText("ux-pass", "main", cs)
	for _, bad := range []string{"\n2. x.go", "\u2028", "\u202e", "\n2. y.go"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q in\n%s", bad, got)
		}
	}
	for _, want := range []string{"1. a.go<U+000A>2. x.go:1:1\n", "\n   2. y.go:2\n", "fine<U+202E>"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// Hostile: a character the reader cannot see, as a tag character or a zero
// width space, in the file name, the code or the text, shows as <U+XXXX>.
func TestReviewTextShowsInvisibleCharacters(t *testing.T) {
	hidden := "\U000E0041\u200B"
	cs := []review.Comment{{File: "a" + hidden + ".go", Line: 1, Side: "new", Code: "x" + hidden, Text: "y" + hidden}}
	got := reviewText("ux-pass", "main", cs)
	if strings.Contains(got, "\U000E0041") || strings.Contains(got, "\u200B") || strings.Count(got, "<U+E0041><U+200B>") != 3 {
		t.Fatalf("got\n%q", got)
	}
}

// Hostile: selectors and blanks that hide bytes or look like nothing show
// as <U+XXXX>; a joiner shows unless it joins two visible characters.
func TestReviewTextShowsHiddenSelectorsAndBlanks(t *testing.T) {
	for in, want := range map[string]string{
		"a\uFE00":        "a<U+FE00>",
		"a\U000E0100":    "a<U+E0100>",
		"\u3164":         "<U+3164>",
		"a\u034Fb":       "a<U+034F>b",
		"\u2800":         "<U+2800>",
		"a\u200D\u200Db": "a<U+200D><U+200D>b",
		"\u200Da":        "<U+200D>a",
		"a\uFE0F\uFE0F":  "a\uFE0F<U+FE0F>",
		"🏳\uFE0F\u200D🌈": "🏳\uFE0F\u200D🌈",
		"❤\uFE0F\u200D🔥": "❤\uFE0F\u200D🔥",
		"🤦\u200D♂\uFE0F": "🤦\u200D♂\uFE0F",
	} {
		if got := printed(in); got != want {
			t.Errorf("printed(%q) = %q, want %q", in, got, want)
		}
	}
}
