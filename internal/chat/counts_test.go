package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCountsAreSavedAndLoaded: Save writes the counts as {"counts":{...}},
// and Load adds them to the counts of a new process.
func TestCountsAreSavedAndLoaded(t *testing.T) {
	dir := t.TempDir()
	var c Counts
	c.Add("claude/9.9.9")
	c.Add("claude/9.9.9")
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "chat-unknown.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"counts":{"claude/9.9.9":2}`) {
		t.Fatalf("the file holds %s", b)
	}
	var next Counts
	next.Add("claude/9.9.9")
	if err := next.Load(dir); err != nil {
		t.Fatal(err)
	}
	if n := next.Get("claude/9.9.9"); n != 3 {
		t.Fatalf("after Load: %d, want 3", n)
	}
	if got, err := ReadCounts(dir); err != nil || got["claude/9.9.9"] != 2 {
		t.Fatalf("ReadCounts: %v %v", got, err)
	}
}

// TestCountsSaveOnlyWhatChanged: a Save with no Add since the last one
// leaves the file alone, so the service writes no file a minute for nothing.
func TestCountsSaveOnlyWhatChanged(t *testing.T) {
	dir := t.TempDir()
	var c Counts
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chat-unknown.v1.json")); !os.IsNotExist(err) {
		t.Fatalf("no count, and still a file: %v", err)
	}
	c.Add("codex/0.1")
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "chat-unknown.v1.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("nothing changed, and Save wrote: %v", err)
	}
}

func TestReadCountsOfNoFileIsNone(t *testing.T) {
	if got, err := ReadCounts(t.TempDir()); err != nil || len(got) != 0 {
		t.Fatalf("got %v %v", got, err)
	}
}
