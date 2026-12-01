package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/statefile"
	"github.com/blox-eng/matchblox/internal/stoker"
)

const newerDriven = `{"format":3,"written_by":"9.0.0","run":"r","panes":{"%1":["release","merge"]}}`

// A driven.json from a newer build stays as it is while the run goes on,
// grants nothing, and is named on the doc.
func TestANewerDrivenFileIsNotWrittenOver(t *testing.T) {
	s, _, clock := guardedRun(t)
	path := filepath.Join(s.Stoker.Dir(), "driven.json")
	if err := os.WriteFile(path, []byte(newerDriven), 0o600); err != nil {
		t.Fatal(err)
	}
	s.stoke(t.Context(), *clock)
	s.syncDriven()
	if b, _ := os.ReadFile(path); string(b) != newerDriven {
		t.Fatalf("driven.json changed: %s", b)
	}
	if !denies(t, s, "%1", "gh release create v1") {
		t.Fatal("a newer driven.json let a release through")
	}
	want := "driven: driven.json was written by matchblox 9.0.0 (format 3, this build knows 2). Install 9.0.0 again, or run `matchblox update`."
	if got := s.offLines(); !slices.Contains(got, want) {
		t.Fatalf("off %q, want %q", got, want)
	}
}

// Once driven.json reads again, its panes are taken, the off line goes, and
// the service writes it once more.
func TestARepairedDrivenFileIsReadAgain(t *testing.T) {
	s, _, clock := guardedRun(t)
	path := filepath.Join(s.Stoker.Dir(), "driven.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.syncDriven()
	if b, _ := os.ReadFile(path); string(b) != "{nope" {
		t.Fatalf("driven.json changed: %s", b)
	}
	if len(s.offLines()) == 0 {
		t.Fatal("a broken driven.json is not off")
	}
	if err := os.WriteFile(path, []byte(`{"run":"r","panes":{"%1":[],"%5":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.stoke(t.Context(), *clock)
	s.syncDriven()
	if got := s.offLines(); len(got) != 0 {
		t.Fatalf("still off: %q", got)
	}
	d, err := stoker.ReadDriven(s.Stoker.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := d.Panes["%5"]; !kept {
		t.Fatalf("the repaired file's panes were written over: %+v", d)
	}
}

func TestAShipsFileThatIsOffShowsOnTheDoc(t *testing.T) {
	s := newTest(t, time.Hour)
	s.Ships = func(context.Context, []sample.Session, *gitscan.Report) ships.Report {
		return ships.Report{Off: &statefile.BrokenError{File: "ships.json"}}
	}
	run(t, s)
	want := "ships: ships.json does not parse. Move it away, and matchblox starts it empty."
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Contains(s.offLines(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("off %q, want %q", s.offLines(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestABrokenChainStokerIsNamedOnTheDoc(t *testing.T) {
	s, _, _ := stokerTest(t)
	bad := stoker.FamilyDir(s.Stoker.Dir(), "s2")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "link.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = s.loadFamily()
	want := "stokers/s2: link.json does not parse. Move it away, and matchblox starts it empty."
	if got := s.offLines(); !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, want) }) {
		t.Fatalf("off %q, want %q", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(bad, "link.json")); string(b) != "{" {
		t.Fatalf("link.json changed: %s", b)
	}
}

func TestTheRunEndsAndANewerDrivenFileStays(t *testing.T) {
	s, _, _ := guardedRun(t)
	path := filepath.Join(s.Stoker.Dir(), "driven.json")
	if err := os.WriteFile(path, []byte(newerDriven), 0o600); err != nil {
		t.Fatal(err)
	}
	mustAct(t, s, proto.Act{Console: true, RecID: "stoker:off", Confirm: "y"})
	if b, _ := os.ReadFile(path); string(b) != newerDriven {
		t.Fatalf("driven.json changed or went: %s", b)
	}
	if len(s.offLines()) == 0 {
		t.Fatal("the newer driven.json is not named on the doc")
	}
}
