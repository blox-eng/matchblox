package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func userLine(i int) string {
	return fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"role":"user","content":"hello %d"}}`, i, i)
}

func writeLines(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func userLines(from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, userLine(i))
	}
	return out
}

func TestTailReturnsNPlusOne(t *testing.T) {
	w, err := Tail(writeLines(t, userLines(0, 500)...), 2, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) < 40 || !w.More {
		t.Fatalf("500 entries, n=40: got %d entries, More=%v", len(w.Entries), w.More)
	}
	if last := w.Entries[len(w.Entries)-1]; last.ID != "u499#0" || last.Segment != 2 {
		t.Errorf("the last entry is %s in segment %d, want u499#0 in 2", last.ID, last.Segment)
	}
	w, err = Tail(writeLines(t, userLines(0, 10)...), 2, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 10 || w.More {
		t.Fatalf("10 entries, n=40: got %d entries, More=%v", len(w.Entries), w.More)
	}
	if w.Entries[0].ID != "u0#0" || w.Entries[0].At != "2:0" {
		t.Errorf("the first entry is %s at %s, want u0#0 at 2:0", w.Entries[0].ID, w.Entries[0].At)
	}
}

func threeBlockLine(id string) string {
	return `{"type":"assistant","uuid":"` + id + `","message":{"role":"assistant","content":[` +
		`{"type":"thinking","thinking":""},{"type":"text","text":"a"},{"type":"text","text":"b"}]}}`
}

func TestAWindowSplitsNoRecord(t *testing.T) {
	lines := append(userLines(0, 5), threeBlockLine("big"))
	lines = append(lines, userLines(5, 9)...)
	path := writeLines(t, lines...)
	// n=5 takes 4 single entries, then the 3-entry record at the edge.
	w, err := Tail(path, 0, 5, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range w.Entries {
		ids = append(ids, e.ID)
	}
	got := strings.Join(ids, " ")
	if want := "big#0 big#1 big#2 u5#0 u6#0 u7#0 u8#0"; got != want || !w.More {
		t.Errorf("window %q More=%v, want %q More=true", got, w.More, want)
	}
}

func TestTailCrossesChunkEdges(t *testing.T) {
	var lines []string
	for i := range 6 {
		long := strings.Repeat(fmt.Sprintf("%d", i), 30<<10)
		lines = append(lines, fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"role":"user","content":"%s"}}`, i, long))
	}
	w, err := Tail(writeLines(t, lines...), 0, 100, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 6 || w.More {
		t.Fatalf("got %d entries, More=%v, want 6 and false: %v", len(w.Entries), w.More, kinds(w.Entries))
	}
	for i, e := range w.Entries {
		whole := e.Extra["cut"] == "30720" && strings.Trim(e.Text, fmt.Sprint(i)) == ""
		if e.ID != fmt.Sprintf("u%d#0", i) || e.Kind != KindUser || !whole {
			t.Errorf("entry %d: %s %s, cut from %s", i, e.ID, e.Kind, e.Extra["cut"])
		}
	}
}

func kinds(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.ID+" "+string(e.Kind))
	}
	return out
}

func TestAPartialLastLineWaits(t *testing.T) {
	path := writeLines(t, userLines(0, 3)...)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(userLine(3)); err != nil {
		t.Fatal(err)
	}
	w, err := Tail(path, 0, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 3 {
		t.Fatalf("with a partial last line: %v, want 3 entries", kinds(w.Entries))
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	w, err = Tail(path, 0, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 4 || w.Entries[3].ID != "u3#0" {
		t.Fatalf("after the newline: %v, want 4 entries ending in u3#0", kinds(w.Entries))
	}
}

func TestOlderPagesWalkTheWholeFile(t *testing.T) {
	lines := userLines(0, 300)
	for i := 0; i < 300; i += 37 {
		lines[i] = threeBlockLine(fmt.Sprintf("m%d", i))
	}
	path := writeLines(t, lines...)
	w, err := Tail(path, 1, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	pages := [][]Entry{w.Entries}
	for w.More {
		before, err := strconv.ParseInt(strings.TrimPrefix(w.Entries[0].At, "1:"), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if w, err = Older(path, 1, 0, before, 40, NewClaude(nil)); err != nil {
			t.Fatal(err)
		}
		pages = append(pages, w.Entries)
	}
	var walked []Entry
	for i := len(pages) - 1; i >= 0; i-- {
		walked = append(walked, pages[i]...)
	}
	all, err := Tail(path, 1, 1<<20, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(kinds(walked)) != fmt.Sprint(kinds(all.Entries)) {
		t.Fatalf("the walk gave %d entries, the file holds %d:\n%v", len(walked), len(all.Entries), kinds(walked))
	}
	if len(pages) < 8 {
		t.Errorf("the walk took %d pages, want at least 8", len(pages))
	}
}

func TestARecordOver2MBIsCut(t *testing.T) {
	head, tail := `{"type":"user","uuid":"big","message":{"role":"user","content":"`, `"}}`
	big := head + "x" + strings.Repeat("é", (3<<20-len(head)-len(tail))/2) + tail
	if len(big) != 3<<20 {
		t.Fatalf("the line is %d bytes", len(big))
	}
	w, err := Tail(writeLines(t, userLine(0), big, userLine(2)), 4, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 3 {
		t.Fatalf("got %v, want 3 entries", kinds(w.Entries))
	}
	cut := w.Entries[1]
	if cut.Kind != KindCut || cut.Extra["cut"] != "3145728" || cut.At != "4:"+strconv.Itoa(len(userLine(0))+1) {
		t.Fatalf("got %s %s at %s cut %q, want a cut of 3145728", cut.ID, cut.Kind, cut.At, cut.Extra["cut"])
	}
	if cut.ID != cut.At+"#0" || cut.Segment != 4 {
		t.Errorf("the cut is %s in segment %d", cut.ID, cut.Segment)
	}
	if !utf8.ValidString(cut.Text) || len(cut.Text) > TextCap || !strings.HasPrefix(big, cut.Text) || len(cut.Text) < TextCap-3 {
		t.Errorf("the cut holds %d bytes, want the line's first 16 KB on a rune edge", len(cut.Text))
	}
}

func TestRotationIsSeen(t *testing.T) {
	cases := map[string]struct {
		change  func(t *testing.T, path string)
		changed bool
	}{
		"an append":      {func(t *testing.T, path string) { appendTo(t, path, userLine(9)+"\n") }, false},
		"a partial line": {func(t *testing.T, path string) { appendTo(t, path, `{"type":`) }, false},
		"a new inode": {func(t *testing.T, path string) {
			fresh := path + ".new"
			data, _ := os.ReadFile(path)
			if err := os.WriteFile(fresh, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(fresh, path); err != nil {
				t.Fatal(err)
			}
		}, true},
		"a shrink below the offset": {func(t *testing.T, path string) {
			if err := os.Truncate(path, int64(len(userLine(0)))); err != nil {
				t.Fatal(err)
			}
		}, true},
		"a changed guard": {func(t *testing.T, path string) {
			f, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			info, _ := f.Stat()
			if _, err := f.WriteAt([]byte("X"), info.Size()-10); err != nil {
				t.Fatal(err)
			}
		}, true},
		"a removed file": {func(t *testing.T, path string) { os.Remove(path) }, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeLines(t, userLines(0, 3)...)
			w, err := Tail(path, 0, 40, NewClaude(nil))
			if err != nil {
				t.Fatal(err)
			}
			if Changed(path, w.Mark) {
				t.Fatal("Changed before any change")
			}
			c.change(t, path)
			if got := Changed(path, w.Mark); got != c.changed {
				t.Errorf("Changed = %v, want %v", got, c.changed)
			}
		})
	}
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestABlankCRLFLineGivesNoRow(t *testing.T) {
	w, err := Tail(writeLines(t, userLine(0)+"\r", "\r", userLine(1)+"\r"), 0, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Entries) != 2 || w.Entries[0].ID != "u0#0" || w.Entries[1].ID != "u1#0" {
		t.Fatalf("got %+v, want u0 and u1 only", w.Entries)
	}
}

func TestNoEntriesAskedStillGivesOne(t *testing.T) {
	path := writeLines(t, userLines(0, 5)...)
	for _, n := range []int{0, -5} {
		w, err := Tail(path, 0, n, NewClaude(nil))
		if err != nil {
			t.Fatal(err)
		}
		if len(w.Entries) != 1 || !w.More {
			t.Errorf("n=%d: got %d entries, More=%v; want 1 entry and More", n, len(w.Entries), w.More)
		}
	}
}

func TestAZeroMarkIsChanged(t *testing.T) {
	if !Changed(writeLines(t, userLine(0)), Mark{}) {
		t.Fatal("a zero Mark reads as unchanged")
	}
}
