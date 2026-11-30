package service

import (
	"slices"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// A store that is off is named on the doc, once, and the service keeps publishing.
func TestStoreOffKeepsTheServiceRunning(t *testing.T) {
	s := newTest(t, time.Hour)
	s.StoreOff("holds", &statefile.BrokenError{File: "holds.v2.json"})
	s.StoreOff("holds", &statefile.BrokenError{File: "holds.v2.json"})
	s.StoreOff("alt-numbers", &statefile.BrokenError{File: "alt-numbers.v2.json"})
	var got state.Doc
	s.publish(burns(40, time.Now()), func(d state.Doc) { got = d })
	want := []string{
		"alt-numbers: alt-numbers.v2.json does not parse. Move it away, and matchblox starts it empty.",
		"holds: holds.v2.json does not parse. Move it away, and matchblox starts it empty.",
	}
	if !slices.Equal(got.Off, want) {
		t.Fatalf("off %q, want %q", got.Off, want)
	}
	if got.At.IsZero() {
		t.Fatal("no doc published")
	}
}

func TestStoreOffWithNoErrorClearsItsLine(t *testing.T) {
	s := newTest(t, time.Hour)
	s.StoreOff("holds", &statefile.BrokenError{File: "holds.v2.json"})
	s.StoreOff("chains", &statefile.BrokenError{File: "chains.json"})
	s.StoreOff("chains", nil)
	want := []string{"holds: holds.v2.json does not parse. Move it away, and matchblox starts it empty."}
	if got := s.offLines(); !slices.Equal(got, want) {
		t.Fatalf("off %q, want %q", got, want)
	}
}
