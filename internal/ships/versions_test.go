package ships

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/statefile"
)

func TestABrokenShipsFileIsNotWrittenOver(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(w.root, "state", "ships.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := w.session("a", "%1",
		toolUse("c1", "/w", "", "gh pr create --fill"),
		toolResult("c1", "/w", "https://github.com/hearth/hearth/pull/4557", nil),
	)
	rep := w.scan(w.tracker(), s)
	if find(rep, 4557) == nil {
		t.Fatalf("the tracker stopped: %+v", rep.Ships)
	}
	var broken *statefile.BrokenError
	if !errors.As(rep.Off, &broken) {
		t.Fatalf("Off: %v, want a BrokenError", rep.Off)
	}
	if b, _ := os.ReadFile(path); string(b) != "{nope" {
		t.Fatalf("ships.json changed: %s", b)
	}
}

// A ships.json repaired in place while the tracker runs is read again: its
// content wins over what the tracker held, and the tracker writes again.
func TestARepairedShipsFileIsReadAgain(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(w.root, "state", "ships.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := w.tracker()
	s := w.session("a", "%1",
		toolUse("c1", "/w", "", "gh pr create --fill"),
		toolResult("c1", "/w", "https://github.com/hearth/hearth/pull/4557", nil),
	)
	if rep := w.scan(tr, s); rep.Off == nil {
		t.Fatal("a broken ships.json was not off")
	}
	repaired := `{"transcripts":{},"prs":{"hearth/hearth#9":{"repo":"hearth/hearth","number":9,"claim":{"kind":"created"}}}}`
	if err := os.WriteFile(path, []byte(repaired), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := w.scan(tr, s)
	if rep.Off != nil {
		t.Fatalf("still off: %v", rep.Off)
	}
	var st struct {
		Format int                        `json:"format"`
		PRs    map[string]json.RawMessage `json:"prs"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	if _, kept := st.PRs["hearth/hearth#9"]; !kept {
		t.Fatalf("the repaired file's PR was written over: %s", b)
	}
	if st.Format != 2 {
		t.Fatalf("format %d: %s", st.Format, b)
	}
}

func TestANewerShipsFileIsNotWrittenOver(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(w.root, "state", "ships.json")
	newer := `{"format":3,"written_by":"9.0.0","prs":{}}`
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	s := w.session("a", "%1",
		toolUse("c1", "/w", "", "gh pr create --fill"),
		toolResult("c1", "/w", "https://github.com/hearth/hearth/pull/4557", nil),
	)
	rep := w.scan(w.tracker(), s)
	var e *statefile.NewerError
	if !errors.As(rep.Off, &e) {
		t.Fatalf("Off: %v, want a NewerError", rep.Off)
	}
	if b, _ := os.ReadFile(path); string(b) != newer {
		t.Fatalf("ships.json changed: %s", b)
	}
}
