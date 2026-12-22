package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/segments"
)

var h0 = time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)

func fixture(t *testing.T, agent, ver, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", "transcripts", agent, ver, name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// rows shows entries as `id|kind|text|segment`.
func rows(es []Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, fmt.Sprintf("%s|%s|%s|%d", e.ID, e.Kind, e.Text, e.Segment))
	}
	return out
}

func fileRows(t *testing.T, g segments.Segment, dec Decoder) []string {
	t.Helper()
	w, err := Tail(g.Transcript, int(g.Start.UnixNano()), 1000, dec)
	if err != nil {
		t.Fatal(err)
	}
	return rows(w.Entries)
}

func dividerRow(g segments.Segment, text string) string {
	k := strconv.FormatInt(g.Start.UnixNano(), 10)
	return "divider:" + k + "|divider|" + text + "|" + k
}

// walk pages back from the end of h, n entries at a time, and gives the
// whole history oldest first.
func walk(t *testing.T, h *History, n int) []Entry {
	t.Helper()
	w := h.Tail(n)
	all := w.Entries
	for pages := 0; w.More; pages++ {
		if pages > 1000 {
			t.Fatalf("the walk passed 1000 pages; it repeats %q", rows(w.Entries))
		}
		var err error
		if w, err = h.Older(all[0].At, n); err != nil {
			t.Fatal(err)
		}
		if len(w.Entries) == 0 {
			t.Fatalf("an older page is empty and says More=%v", w.More)
		}
		all = append(append([]Entry(nil), w.Entries...), all...)
	}
	return all
}

func TestClaudeToCodexToClaudeKeepsOrderAndDividers(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "shell")},
		{Agent: "codex", Start: h0.Add(time.Minute), Transcript: fixture(t, "codex", "0.177.4", "text")},
		{Agent: "claude", Start: h0.Add(2 * time.Minute), Transcript: fixture(t, "claude", "2.1.352", "read")},
	}
	var want []string
	want = append(want, fileRows(t, segs[0], NewClaude(nil))...)
	want = append(want, dividerRow(segs[1], "Switched from Claude to Codex"))
	want = append(want, fileRows(t, segs[1], NewCodex("0.177.4", nil))...)
	want = append(want, dividerRow(segs[2], "Switched from Codex to Claude"))
	want = append(want, fileRows(t, segs[2], NewClaude(nil))...)

	h := &History{Segments: segs}
	if w := h.Tail(1000); !reflect.DeepEqual(rows(w.Entries), want) || w.More {
		t.Fatalf("Tail(1000), More=%v:\n got %q\nwant %q", w.More, rows(w.Entries), want)
	}
	for _, n := range []int{1, 2, 5} {
		if got := rows(walk(t, h, n)); !reflect.DeepEqual(got, want) {
			t.Errorf("a walk back %d at a time:\n got %q\nwant %q", n, got, want)
		}
	}
}

func TestALoginSwitchShowsLoginsInTheDivider(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", Login: "work", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "text")},
		{Agent: "claude", Login: "personal", Start: h0.Add(time.Minute), Transcript: fixture(t, "claude", "2.1.352", "think")},
	}
	want := dividerRow(segs[1], "Claude · work → personal")
	got := rows((&History{Segments: segs}).Tail(1000).Entries)
	for _, r := range got {
		if r == want {
			return
		}
	}
	t.Fatalf("no row %q in %q", want, got)
}

func TestANewConversationShowsADivider(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", Login: "work", SessionID: "a", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "text")},
		{Agent: "claude", Login: "work", SessionID: "b", Start: h0.Add(time.Minute), Transcript: fixture(t, "claude", "2.1.352", "think")},
	}
	want := dividerRow(segs[1], "New conversation")
	got := rows((&History{Segments: segs}).Tail(1000).Entries)
	for _, r := range got {
		if r == want {
			return
		}
	}
	t.Fatalf("no row %q in %q", want, got)
}

func TestSegmentsInOneSecondPageBackCleanly(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", SessionID: "a", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "shell")},
		{Agent: "claude", SessionID: "b", Start: h0.Add(300 * time.Millisecond), Transcript: fixture(t, "claude", "2.1.352", "read")},
	}
	want := append(fileRows(t, segs[0], NewClaude(nil)), dividerRow(segs[1], "New conversation"))
	want = append(want, fileRows(t, segs[1], NewClaude(nil))...)
	h := &History{Segments: segs}
	for _, n := range []int{1, 2, 5} {
		if got := rows(walk(t, h, n)); !reflect.DeepEqual(got, want) {
			t.Errorf("a walk back %d at a time:\n got %q\nwant %q", n, got, want)
		}
	}
}

func TestAFreshSegmentWithNoTranscriptYetGivesNoRow(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", SessionID: "a", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "text")},
		{Agent: "codex", Start: h0.Add(time.Minute)},
	}
	logged := 0
	h := &History{Segments: segs, Logf: func(string, ...any) { logged++ }}
	want := append(fileRows(t, segs[0], NewClaude(nil)), dividerRow(segs[1], "Switched from Claude to Codex"))
	if w := h.Tail(1000); !reflect.DeepEqual(rows(w.Entries), want) || w.More {
		t.Fatalf("More=%v\n got %q\nwant %q", w.More, rows(w.Entries), want)
	}
	if logged != 0 {
		t.Errorf("logged %d times, want 0", logged)
	}
}

func TestAMissingEarlierFileShowsOneUnavailableRow(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone.jsonl")
	early := h0.Add(time.Minute)
	for name, before := range map[string][]segments.Segment{
		"no path":          {{Agent: "claude", Start: early}},
		"a file gone":      {{Agent: "claude", Start: early, Transcript: gone}},
		"two with no path": {{Agent: "claude", Start: h0}, {Agent: "claude", Start: early}},
	} {
		codex := segments.Segment{Agent: "codex", Start: h0.Add(2 * time.Minute), Transcript: fixture(t, "codex", "0.177.4", "text")}
		logged := 0
		h := &History{
			Segments: append(before, codex),
			Logf:     func(string, ...any) { logged++ },
		}
		k := strconv.FormatInt(early.UnixNano(), 10)
		want := append([]string{
			"unavailable:" + k + "|unknown|Earlier history unavailable|" + k,
			dividerRow(codex, "Switched from Claude to Codex"),
		}, fileRows(t, codex, NewCodex("0.177.4", nil))...)
		w := h.Tail(1000)
		if got := rows(w.Entries); !reflect.DeepEqual(got, want) || w.More {
			t.Errorf("%s: More=%v\n got %q\nwant %q", name, w.More, got, want)
		}
		if logged != 1 {
			t.Errorf("%s: logged %d times, want 1", name, logged)
		}
	}
}

func TestAnAgentWithNoDecoderIsUnavailable(t *testing.T) {
	g := segments.Segment{Agent: "cursor-agent", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "text")}
	got := rows((&History{Segments: []segments.Segment{g}}).Tail(10).Entries)
	k := strconv.FormatInt(h0.UnixNano(), 10)
	if want := []string{"unavailable:" + k + "|unknown|Earlier history unavailable|" + k}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestOlderRefusesACursorItDoesNotKnow(t *testing.T) {
	h := &History{Segments: []segments.Segment{{Agent: "claude", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "text")}}}
	k := strconv.FormatInt(h0.UnixNano(), 10)
	for _, at := range []string{"", "x", "1:2", k + ":y", k + ":-2", k + ":-9223372036854775808", "+" + k + ":5", k + ":+5"} {
		if _, err := h.Older(at, 10); err == nil {
			t.Errorf("Older(%q) gave no error", at)
		}
	}
}

// Two segments may share a start: a save from an older build keeps only
// seconds. Paging back must still end, with each entry once.
func TestSegmentsWithOneStartPageBackCleanly(t *testing.T) {
	segs := []segments.Segment{
		{Agent: "claude", SessionID: "a", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "shell")},
		{Agent: "claude", SessionID: "b", Start: h0, Transcript: fixture(t, "claude", "2.1.352", "read")},
	}
	h := &History{Segments: segs}
	want := rows(h.Tail(1000).Entries)
	if len(want) != len(fileRows(t, segs[0], NewClaude(nil)))+1+len(fileRows(t, segs[1], NewClaude(nil))) {
		t.Fatalf("the tail holds %d rows, want both files and one divider: %q", len(want), want)
	}
	seen := map[string]bool{}
	for _, r := range want {
		if id, _, _ := strings.Cut(r, "|"); seen[id] {
			t.Fatalf("the tail repeats %s", id)
		} else {
			seen[id] = true
		}
	}
	for _, n := range []int{1, 2, 5} {
		if got := rows(walk(t, h, n)); !reflect.DeepEqual(got, want) {
			t.Errorf("a walk back %d at a time:\n got %q\nwant %q", n, got, want)
		}
	}
}

// A move to another account copies the conversation, and the agent goes on
// in the copy: the chat shows the copied part once, before the divider. A
// move that falls back goes on in the old file. The old agent may write
// after the service's copy, before it ends; that line shows once, after
// the divider.
func TestAMovedConversationShowsOnce(t *testing.T) {
	for _, fellBack := range []bool{false, true} {
		dir := t.TempDir()
		old := filepath.Join(dir, "one", "S.jsonl")
		if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte(userLine(0)+"\n"+userLine(1)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		st, _ := segments.Open("")
		st.Observe(segments.Obs{Pane: "%1", Agent: "claude", Login: "alice@one", SessionID: "S", PID: 10, Transcript: old}, h0)
		info, err := os.Stat(old)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Switch("%1", 10, segments.Segment{Agent: "claude", Login: "alice@two", From: info.Size()}, h0.Add(time.Minute)) {
			t.Fatal("no seat to switch")
		}
		appendTo(t, old, userLine(2)+"\n") // the old agent's last word
		next, login := old, "alice@one"
		if !fellBack {
			b, err := os.ReadFile(old)
			if err != nil {
				t.Fatal(err)
			}
			next, login = filepath.Join(dir, "two", "S.jsonl"), "alice@two"
			if err := os.MkdirAll(filepath.Dir(next), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(next, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		appendTo(t, next, userLine(3)+"\n")
		st.Observe(segments.Obs{Pane: "%1", Agent: "claude", Login: login, SessionID: "S", PID: 20, Transcript: next}, h0.Add(2*time.Minute))
		seat, _ := st.Seat("%1", 20)
		if len(seat.Segments) != 2 {
			t.Fatalf("fell back %v: %d segments, want 2", fellBack, len(seat.Segments))
		}

		want := []string{"user hello 0", "user hello 1", "divider Claude · alice@one → alice@two", "user hello 2", "user hello 3"}
		if fellBack {
			want = slices.Delete(want, 2, 3)
		}
		h := &History{Segments: seat.Segments}
		if got := texts(h.Tail(40).Entries); !slices.Equal(got, want) {
			t.Errorf("fell back %v: the chat reads %q, want %q", fellBack, got, want)
		}
		for _, n := range []int{1, 2} {
			if got := texts(walk(t, h, n)); !slices.Equal(got, want) {
				t.Errorf("fell back %v, a walk back %d at a time: %q, want %q", fellBack, n, got, want)
			}
		}
	}
}

// texts shows entries as `kind text`.
func texts(es []Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, string(e.Kind)+" "+e.Text)
	}
	return out
}
