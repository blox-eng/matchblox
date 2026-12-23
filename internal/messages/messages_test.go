package messages

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/chains"
)

var t0 = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func mem(name string) chains.Member { return chains.Member{SessionID: name, Pane: "%" + name} }

func storeOf(t *testing.T) Store {
	t.Helper()
	return Store{Dir: filepath.Join(t.TempDir(), "messages")}
}

// add stores text from a to b at t0.
func add(t *testing.T, s Store, text string) string {
	t.Helper()
	id, err := s.Add(Message{At: t0, From: mem("a"), FromName: "api", To: mem("b"), ToName: "web-cart", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func everyone(chains.Member) bool { return true }

func TestAMessageReadsBackByteForByte(t *testing.T) {
	s := storeOf(t)
	line := "does <this> & \"that\"\ttouch the table?\r\n\u2028👩‍💻\n"
	text := strings.Repeat(line, 8000/utf8.RuneCountInString(line)+1)
	text = string([]rune(text)[:8000])
	id := add(t, s, text)
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != text {
		t.Fatalf("%d bytes read back as %d, or not the same", len(text), len(m.Text))
	}
	if m.ID != id || !m.At.Equal(t0) || m.From != mem("a") || m.To != mem("b") || m.FromName != "api" || m.ToName != "web-cart" || !m.ReadAt.IsZero() {
		t.Fatalf("message = %+v", m)
	}
}

func TestATextThatWouldNotReadBackIsRefused(t *testing.T) {
	s := storeOf(t)
	if id, err := s.Add(Message{Text: "half a rune \xf0\x9f"}); err == nil {
		t.Fatalf("stored as %s", id)
	}
}

func TestAMessageFileIsTheUsersAlone(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	for path, want := range map[string]os.FileMode{s.Dir: 0o700, filepath.Join(s.Dir, id+".json"): 0o600} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", filepath.Base(path), got, want)
		}
	}
}

// TestAnIDThatIsAPathIsRefused: each id would name a real message by a path.
func TestAnIDThatIsAPathIsRefused(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	sub := Store{Dir: filepath.Join(s.Dir, "a")}
	inSub := add(t, sub, "hi")
	for _, bad := range []string{"", "../x", "a/b", "a/" + inSub, "../messages/" + id, id + "\n", strings.ToUpper(id), id + ".json"} {
		if _, err := s.Get(bad); !errors.Is(err, ErrNone) {
			t.Errorf("Get(%q) = %v, want ErrNone", bad, err)
		}
		if err := s.Remove(bad); !errors.Is(err, ErrNone) {
			t.Errorf("Remove(%q) = %v, want ErrNone", bad, err)
		}
		if err := s.MarkRead(bad, t0); !errors.Is(err, ErrNone) {
			t.Errorf("MarkRead(%q) = %v, want ErrNone", bad, err)
		}
	}
	if _, err := s.Get("maaaaaa"); !errors.Is(err, ErrNone) {
		t.Errorf("an id that is not there: %v, want ErrNone", err)
	}
}

func TestARemovedMessageIsGone(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	for range 2 { // the second finds nothing to do
		if err := s.Remove(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Get(id); !errors.Is(err, ErrNone) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := (Store{}).Add(Message{Text: "hi"}); err == nil {
		t.Fatal("a store with no folder took a message")
	}
}

func TestTheFirstReadStays(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "one")
	for _, at := range []time.Time{t0.Add(time.Minute), t0.Add(time.Hour)} {
		if err := s.MarkRead(id, at); err != nil {
			t.Fatal(err)
		}
	}
	if m, err := s.Get(id); err != nil || !m.ReadAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("read at %v, %v; want the first read", m.ReadAt, err)
	}
}

func TestAReadMessageGoesAfter14Days(t *testing.T) {
	s := storeOf(t)
	if err := s.Prune(t0, everyone); err != nil {
		t.Fatalf("no folder yet: %v", err)
	}
	read, unread := add(t, s, "read"), add(t, s, "unread")
	if err := s.MarkRead(read, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(t0.Add(Keep-time.Second), everyone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(read); err != nil {
		t.Fatalf("gone before 14 days: %v", err)
	}
	receiver := func(m chains.Member) bool { return m.Same(mem("b")) }
	if err := s.Prune(t0.Add(Keep), receiver); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(read); !errors.Is(err, ErrNone) {
		t.Fatalf("read 14 days ago, still there: %v", err)
	}
	if _, err := s.Get(unread); err != nil {
		t.Fatalf("an unread message of a live receiver went: %v", err)
	}
}

func TestAMessageGoesWithBothItsSessions(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	if err := s.Prune(t0, func(m chains.Member) bool { return m.Same(mem("a")) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(id); err != nil {
		t.Fatalf("its sender lives, and it went: %v", err)
	}
	if err := s.Prune(t0, func(chains.Member) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(id); !errors.Is(err, ErrNone) {
		t.Fatalf("both are gone, and it stayed: %v", err)
	}
}

// TestABrokenFileStopsNoOther: one file that does not parse is named, and
// the others are still pruned.
func TestABrokenFileStopsNoOther(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	if err := os.WriteFile(filepath.Join(s.Dir, "maaaaaa.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := s.Prune(t0, func(chains.Member) bool { return false })
	if err == nil || !strings.Contains(err.Error(), "maaaaaa.json") {
		t.Fatalf("prune said %v, want the broken file's name", err)
	}
	if _, err := s.Get(id); !errors.Is(err, ErrNone) {
		t.Fatalf("the broken file kept another: %v", err)
	}
}

// TestAMessageFollowsItsSessions: a renamed session is renamed in each
// message it sent or got, and the rest of the message stays.
func TestAMessageFollowsItsSessions(t *testing.T) {
	s := storeOf(t)
	if ms, err := s.Members(); err != nil || len(ms) != 0 {
		t.Fatalf("no folder yet: %v, %v", ms, err)
	}
	id, again := add(t, s, "hi"), add(t, s, "again")
	ms, err := s.Members()
	if err != nil || len(ms) != 2 || !slices.Contains(ms, mem("a")) || !slices.Contains(ms, mem("b")) {
		t.Fatalf("members = %v, %v", ms, err)
	}
	if err := s.Rename(map[chains.Member]chains.Member{mem("b"): mem("b2"), mem("z"): mem("z2")}); err != nil {
		t.Fatal(err)
	}
	m, err := s.Get(id)
	if err != nil || m.From != mem("a") || m.To != mem("b2") || m.Text != "hi" || !m.At.Equal(t0) {
		t.Fatalf("message = %+v, %v", m, err)
	}
	if m, err := s.Get(again); err != nil || m.To != mem("b2") {
		t.Fatalf("the second message = %+v, %v", m, err)
	}
}

// files are the names and texts of the store's files.
func files(t *testing.T, s Store) map[string]string {
	t.Helper()
	list, err := os.ReadDir(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range list {
		b, err := os.ReadFile(filepath.Join(s.Dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name()] = string(b)
	}
	return out
}

// TestARenameRewritesNoMessage: its time is the same for one message and for
// thousands.
func TestARenameRewritesNoMessage(t *testing.T) {
	s := storeOf(t)
	for range 20 {
		add(t, s, "hi")
	}
	before := files(t, s)
	if err := s.Rename(map[chains.Member]chains.Member{mem("b"): mem("b2")}); err != nil {
		t.Fatal(err)
	}
	after := files(t, s)
	if len(after) != len(before)+1 {
		t.Fatalf("%d files, then %d", len(before), len(after))
	}
	for name, text := range before {
		if after[name] != text {
			t.Errorf("%s was written again", name)
		}
	}
}

// TestARenameLeavesLaterMessages: a name that comes back is another session's
// or the same one's again. Only the messages stored before a rename follow it,
// through each that came since.
func TestARenameLeavesLaterMessages(t *testing.T) {
	s := storeOf(t)
	rename := func(from, to string) {
		t.Helper()
		if err := s.Rename(map[chains.Member]chains.Member{mem(from): mem(to)}); err != nil {
			t.Fatal(err)
		}
	}
	first := add(t, s, "first")
	rename("b", "b2")
	later := add(t, s, "later")
	rename("b2", "b3")
	if err := s.MarkRead(later, t0); err != nil {
		t.Fatal(err)
	}
	check := func(when string, want map[string]string) {
		t.Helper()
		for id, to := range want {
			if m, err := s.Get(id); err != nil || m.To != mem(to) || m.From != mem("a") {
				t.Fatalf("%s: %q is to %+v, %v; want %s", when, m.Text, m.To, err, to)
			}
		}
	}
	check("after two renames", map[string]string{first: "b3", later: "b"})
	if ms, err := s.Members(); err != nil || len(ms) != 3 || !slices.Contains(ms, mem("b3")) || !slices.Contains(ms, mem("b")) {
		t.Fatalf("members = %v, %v", ms, err)
	}

	// Prune drops the renames only first needed, and the count goes on.
	if err := s.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(t0, everyone); err != nil {
		t.Fatal(err)
	}
	if got := files(t, s)["names.json"]; strings.Contains(got, `"b2"`) {
		t.Fatalf("the names after a prune: %s", got)
	}
	last := add(t, s, "last")
	rename("b", "b4")
	check("after the prune", map[string]string{later: "b4", last: "b4"})
}

// TestBrokenNamesGiveNoMessage: without the renames, a message could go to a
// session it is not for.
func TestBrokenNamesGiveNoMessage(t *testing.T) {
	s := storeOf(t)
	id := add(t, s, "hi")
	if err := os.WriteFile(filepath.Join(s.Dir, "names.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Get(id); err == nil {
		t.Fatalf("got %+v", m)
	}
}

// TestMessagesOutliveTheirNamesFile: the person moved a broken names.json
// away. Each later rename still reaches the messages from before.
func TestMessagesOutliveTheirNamesFile(t *testing.T) {
	s := storeOf(t)
	for _, to := range []string{"x2", "x3"} {
		if err := s.Rename(map[chains.Member]chains.Member{mem("x"): mem(to)}); err != nil {
			t.Fatal(err)
		}
	}
	id := add(t, s, "hi")
	if err := os.Remove(filepath.Join(s.Dir, "names.json")); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(map[chains.Member]chains.Member{mem("b"): mem("b2")}); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"at once", "after a prune"} {
		if m, err := s.Get(id); err != nil || m.To != mem("b2") {
			t.Fatalf("%s: to %+v, %v; want b2", when, m.To, err)
		}
		if err := s.Prune(t0, everyone); err != nil {
			t.Fatal(err)
		}
	}
}
