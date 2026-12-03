package review

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func testHunk(lines ...Line) *Hunk { return &Hunk{Lines: lines} }

func del(text string) Line { return Line{Kind: "del", Text: text} }
func add(text string) Line { return Line{Kind: "add", Text: text} }

func marked(l Line) []string {
	var words []string
	for _, s := range l.Marks {
		words = append(words, l.Text[s.From:s.To])
	}
	return words
}

func TestMarksChangedWords(t *testing.T) {
	h := testHunk(del("\tif err != nil { return nil, err }"), add("\tif err != nil {"))
	Mark(h)
	if got, want := marked(h.Lines[0]), []string{"return nil, err }"}; !reflect.DeepEqual(got, want) {
		t.Errorf("removed line marks %q, want %q", got, want)
	}
	if h.Lines[1].Marks != nil {
		t.Errorf("added line marks %q, want none", marked(h.Lines[1]))
	}
}

func TestNoMarksWhenLinesDiffer(t *testing.T) {
	h := testHunk(del("x := 1"), add(`log.Printf("skip")`))
	Mark(h)
	for _, l := range h.Lines {
		if l.Marks != nil {
			t.Errorf("%s %q marks %q, want none", l.Kind, l.Text, marked(l))
		}
	}
}

func TestMarksPairInOrder(t *testing.T) {
	h := testHunk(
		del("a := 1"), del("b := 2"),
		add("a := 3"), add("b := 4"), add("c := 5"),
	)
	Mark(h)
	want := [][]string{{"1"}, {"2"}, {"3"}, {"4"}, nil}
	for i, l := range h.Lines {
		if got := marked(l); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("line %d %q marks %q, want %q", i, l.Text, got, want[i])
		}
	}
}

func TestMarkSkipsHugePairs(t *testing.T) {
	var old, new strings.Builder
	for i := range 10_000 {
		fmt.Fprintf(&old, "w%d ", i)
		if i%100 == 0 {
			fmt.Fprintf(&new, "x%d ", i)
		} else {
			fmt.Fprintf(&new, "w%d ", i)
		}
	}
	h := testHunk(del("a := 1"), del(old.String()), add("a := 2"), add(new.String()))
	Mark(h)
	if h.Lines[1].Marks != nil || h.Lines[3].Marks != nil {
		t.Errorf("huge pair marks %d and %d spans, want none", len(h.Lines[1].Marks), len(h.Lines[3].Marks))
	}
	if got, want := marked(h.Lines[0]), []string{"1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("normal pair marks %q, want %q", got, want)
	}
}
