package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/statefile"
)

func TestStatusReadsAVersionedStateFile(t *testing.T) {
	statefile.Build = "test"
	path := filepath.Join(t.TempDir(), "state.json")
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if err := Write(path, Doc{Snapshot: sample.Snapshot{At: at}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var head statefile.Head
	if err := json.Unmarshal(b, &head); err != nil || head != (statefile.Head{Format: 2, WrittenBy: "test"}) {
		t.Fatalf("head = %+v, %v; want format 2 by test", head, err)
	}
	doc, err := Read(path)
	if err != nil || !doc.At.Equal(at) {
		t.Fatalf("Read = %v, %v; want %v", doc.At, err, at)
	}
	if after, _ := os.ReadFile(path); string(after) != string(b) {
		t.Fatalf("Read wrote the file: %s", after)
	}
}

func TestUsedFileReadsAFormat1File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "used.json")
	if err := os.WriteFile(path, []byte(`{"repos":[{"path":"/src/a","at":"2026-11-30T09:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u, err := ReadUsed(path)
	if err != nil || len(u.Repos) != 1 || u.Repos[0].Path != "/src/a" {
		t.Fatalf("ReadUsed = %+v, %v", u, err)
	}
}

func TestABrokenUsedFileSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "used.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadUsed(path); err == nil {
		t.Fatal("ReadUsed of a broken file = nil error")
	}
	if err := WriteUsed(path, Used{}.Add(time.Now(), "/src/a")); err == nil {
		t.Fatal("WriteUsed over a broken file = nil error")
	}
	if b, _ := os.ReadFile(path); string(b) != "{nope" {
		t.Fatalf("used.json = %q, want it kept", b)
	}
}
