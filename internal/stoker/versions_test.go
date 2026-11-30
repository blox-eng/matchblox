package stoker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/statefile"
)

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func bytesOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A driven.json from a newer build may grant what this build cannot read:
// it grants nothing, and the guard fails closed while a run is on.
func TestNewerDrivenGrantsNothing(t *testing.T) {
	merge := Guards("gh pr merge 4")
	for name, mode := range map[string]string{
		"this build's mode":    `{"on":true}`,
		"a newer build's mode": `{"format":3,"written_by":"9.0.0","on":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			driven := `{"format":3,"written_by":"9.0.0","run":"r","panes":{"%1":["merge"]}}`
			put(t, dir, "stoker.json", mode)
			put(t, dir, "driven.json", driven)
			var newer *statefile.NewerError
			if _, err := ReadDriven(dir); !errors.As(err, &newer) {
				t.Errorf("ReadDriven: %v, want a NewerError", err)
			}
			if why := Deny(dir, "", "%1", merge); why == "" {
				t.Fatal("a newer driven.json let a merge through")
			}
			if why := DenyFamily(dir, "", "%1", merge); why == "" {
				t.Fatal("a newer driven.json let a merge through the family guard")
			}
			if err := WriteDriven(dir, Driven{Run: "r", Panes: map[string][]string{"%2": nil}}); !errors.As(err, &newer) {
				t.Fatalf("WriteDriven: %v, want a NewerError", err)
			}
			if got := bytesOf(t, filepath.Join(dir, "driven.json")); got != driven {
				t.Fatalf("driven.json changed: %s", got)
			}
		})
	}
}

func TestBrokenDrivenGrantsNothing(t *testing.T) {
	dir := t.TempDir()
	driven := `{"run":"r","panes":{"%1":["merge"]}`
	put(t, dir, "stoker.json", `{"on":true}`)
	put(t, dir, "driven.json", driven)
	var broken *statefile.BrokenError
	if _, err := ReadDriven(dir); !errors.As(err, &broken) {
		t.Fatalf("ReadDriven: %v, want a BrokenError", err)
	}
	if why := Deny(dir, "", "%1", Guards("gh pr merge 4")); why == "" {
		t.Fatal("a broken driven.json let a merge through")
	}
	if err := WriteDriven(dir, Driven{Run: "r"}); !errors.As(err, &broken) {
		t.Fatalf("WriteDriven: %v, want a BrokenError", err)
	}
	if got := bytesOf(t, filepath.Join(dir, "driven.json")); got != driven {
		t.Fatalf("driven.json changed: %s", got)
	}
}

func TestABrokenStokerModeStays(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "stoker.json", "{not json")
	var broken *statefile.BrokenError
	if _, err := Open(dir); !errors.As(err, &broken) {
		t.Fatalf("Open: %v, want a BrokenError", err)
	}
	if got := bytesOf(t, filepath.Join(dir, "stoker.json")); got != "{not json" {
		t.Fatalf("stoker.json changed: %s", got)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatalf("files beside it: %v", files)
	}
}

func TestStokerModeMigrates(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "stoker.json", `{"on":true}`)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Mode().On {
		t.Fatal("the mode was lost")
	}
	if got := bytesOf(t, filepath.Join(dir, "stoker.json.v1")); got != `{"on":true}` {
		t.Fatalf("stoker.json.v1: %s", got)
	}
	if err := s.Set(Mode{}); err != nil {
		t.Fatal(err)
	}
	var h statefile.Head
	if err := (statefile.File{Dir: dir, Name: "stoker.json", Format: 2}).Read(&h); err != nil || h.Format != 2 {
		t.Fatalf("head %+v, %v", h, err)
	}
}

func TestANewerStokerModeIsNotWritten(t *testing.T) {
	dir := t.TempDir()
	newer := `{"format":3,"written_by":"9.0.0","on":true}`
	put(t, dir, "stoker.json", newer)
	var e *statefile.NewerError
	if _, err := Open(dir); !errors.As(err, &e) {
		t.Fatalf("Open: %v, want a NewerError", err)
	}
	if m, err := ReadMode(dir); err != nil || !m.On {
		t.Fatalf("ReadMode reads it as it is: %+v, %v", m, err)
	}
	if got := bytesOf(t, filepath.Join(dir, "stoker.json")); got != newer {
		t.Fatalf("stoker.json changed: %s", got)
	}
}

func TestLinkMigrates(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "link.json", `{"id":"s1","chain":"api","giver":"person","grants":["merge"]}`)
	l, err := ReadLink(dir)
	if err != nil || l.ID != "s1" || len(l.Grants) != 1 {
		t.Fatalf("ReadLink: %+v, %v", l, err)
	}
	l.Name = "api"
	if err := WriteLink(dir, l); err != nil {
		t.Fatal(err)
	}
	var h statefile.Head
	if err := (statefile.File{Dir: dir, Name: "link.json", Format: 2}).Read(&h); err != nil || h.Format != 2 {
		t.Fatalf("head %+v, %v", h, err)
	}
	if got, err := ReadLink(dir); err != nil || got.Name != "api" {
		t.Fatalf("read back %+v, %v", got, err)
	}
}

func TestANewerLinkIsNotWritten(t *testing.T) {
	dir := t.TempDir()
	newer := `{"format":3,"written_by":"9.0.0","id":"s1","grants":["merge"]}`
	put(t, dir, "link.json", newer)
	var e *statefile.NewerError
	if _, err := ReadLink(dir); !errors.As(err, &e) {
		t.Fatalf("ReadLink: %v, want a NewerError", err)
	}
	if err := WriteLink(dir, Link{ID: "s1"}); !errors.As(err, &e) {
		t.Fatalf("WriteLink: %v, want a NewerError", err)
	}
	if got := bytesOf(t, filepath.Join(dir, "link.json")); got != newer {
		t.Fatalf("link.json changed: %s", got)
	}
}

// The merge guard reads driven.json beside the service that writes it: a
// read never writes, or it could put back a go the service just took away.
func TestReadingDrivenNeverWrites(t *testing.T) {
	dir := t.TempDir()
	old := `{"run":"r","panes":{"%1":["merge"]}}`
	put(t, dir, "driven.json", old)
	if d, err := ReadDriven(dir); err != nil || len(d.Panes["%1"]) != 1 {
		t.Fatalf("ReadDriven: %+v, %v", d, err)
	}
	if got := bytesOf(t, filepath.Join(dir, "driven.json")); got != old {
		t.Fatalf("driven.json changed: %s", got)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatalf("files beside it: %v", files)
	}
}

func TestANewerDrivenIsNotRemoved(t *testing.T) {
	for _, body := range []string{`{"format":3,"written_by":"9.0.0","run":"r"}`, `{nope`} {
		dir := t.TempDir()
		put(t, dir, "driven.json", body)
		if err := RemoveDriven(dir); err == nil {
			t.Errorf("%s: removed with no error", body)
		}
		if got := bytesOf(t, filepath.Join(dir, "driven.json")); got != body {
			t.Errorf("driven.json changed: %s", got)
		}
	}
}
