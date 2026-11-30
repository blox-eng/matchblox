package service

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// A state.json from a newer build stays as it is, and the service keeps
// sampling and serving consoles, the state line on each snapshot.
func TestANewerStateFileIsNotWritten(t *testing.T) {
	statefile.Build = "test"
	s := newTest(t, 20*time.Millisecond)
	newer := `{"format":3,"written_by":"9.0.0","at":"2026-11-30T09:00:00Z"}`
	if err := os.WriteFile(s.StatePath, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := run(t, s)
	c, _ := connect(t, ctx, s)
	want := "state: state.json was written by matchblox 9.0.0 (format 3, this build knows 2)."
	named := func(off []string) bool {
		return slices.ContainsFunc(off, func(l string) bool { return strings.HasPrefix(l, want) })
	}
	var off []string
	for range 20 {
		if off = snapshot(t, c).Off; named(off) {
			break
		}
	}
	if !named(off) {
		t.Fatalf("off = %q, want %q", off, want)
	}
	if b, _ := os.ReadFile(s.StatePath); string(b) != newer {
		t.Fatalf("state.json = %s, want it as the newer build left it", b)
	}
}

// A state.json repaired in place is written again with no restart, and its
// line leaves the doc.
func TestARepairedStateFileIsWrittenAgain(t *testing.T) {
	statefile.Build = "test"
	s := newTest(t, time.Hour)
	if err := os.WriteFile(s.StatePath, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := s.recorder()
	t0 := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	rec(state.Doc{Snapshot: sample.Snapshot{At: t0}})
	want := []string{"state: state.json does not parse. Move it away, and matchblox starts it empty."}
	if off := s.offLines(); !slices.Equal(off, want) {
		t.Fatalf("off = %q, want %q", off, want)
	}
	if b, _ := os.ReadFile(s.StatePath); string(b) != "{nope" {
		t.Fatalf("state.json = %q, want it kept", b)
	}
	if err := os.WriteFile(s.StatePath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	t1 := t0.Add(stateEvery)
	rec(state.Doc{Snapshot: sample.Snapshot{At: t1}})
	if off := s.offLines(); len(off) != 0 {
		t.Fatalf("off = %q, want none", off)
	}
	if d, err := state.Read(s.StatePath); err != nil || !d.At.Equal(t1) {
		t.Fatalf("state.json at %v, %v; want %v", d.At, err, t1)
	}
}
