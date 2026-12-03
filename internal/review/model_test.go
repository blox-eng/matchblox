package review

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func parseFixture(t *testing.T, name string) File {
	t.Helper()
	diff, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	files, err := Parse(diff)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	if len(files) != 1 {
		t.Fatalf("Parse(%s): %d files, want 1", name, len(files))
	}
	return files[0]
}

func TestParseKeepsGitsFacts(t *testing.T) {
	t.Run("rename with edits", func(t *testing.T) {
		f := parseFixture(t, "rename.diff")
		if f.Status != "renamed" || f.Old != "old.go" || f.New != "new.go" {
			t.Fatalf("got %q %q -> %q, want renamed old.go -> new.go", f.Status, f.Old, f.New)
		}
		if len(f.Hunks) != 1 || f.Added != 1 || f.Removed != 1 {
			t.Fatalf("got %d hunks, +%d -%d; want 1 hunk, +1 -1", len(f.Hunks), f.Added, f.Removed)
		}
	})

	t.Run("binary", func(t *testing.T) {
		f := parseFixture(t, "binary.diff")
		if !f.Binary || len(f.Hunks) != 0 {
			t.Fatalf("got Binary=%v with %d hunks, want binary and no hunks", f.Binary, len(f.Hunks))
		}
	})

	t.Run("no newline at end of file", func(t *testing.T) {
		f := parseFixture(t, "noeol.diff")
		want := []Line{
			{Kind: "ctx", Old: 1, New: 1, Text: "one"},
			{Kind: "del", Old: 2, Text: "two", NoEOL: true},
			{Kind: "add", New: 2, Text: "two"},
		}
		if len(f.Hunks) != 1 || !reflect.DeepEqual(f.Hunks[0].Lines, want) {
			t.Fatalf("got %+v, want one hunk of %+v", f.Hunks, want)
		}
	})

	t.Run("quoted path", func(t *testing.T) {
		f := parseFixture(t, "quoted.diff")
		if f.New != "café.go" || f.Status != "added" {
			t.Fatalf("got %q %q, want added café.go", f.Status, f.New)
		}
	})

	t.Run("mode change", func(t *testing.T) {
		f := parseFixture(t, "mode.diff")
		if f.OldMode != 0o100644 || f.NewMode != 0o100755 || len(f.Hunks) != 0 {
			t.Fatalf("got %o -> %o with %d hunks, want 100644 -> 100755 and no hunks", f.OldMode, f.NewMode, len(f.Hunks))
		}
		if f.Status != "modified" {
			t.Fatalf("got status %q, want modified", f.Status)
		}
	})

	t.Run("line numbers", func(t *testing.T) {
		f := parseFixture(t, "rename.diff")
		want := []Line{
			{Kind: "ctx", Old: 1, New: 1, Text: "package main"},
			{Kind: "del", Old: 2, Text: "var a = 1", Marks: []Span{{From: 8, To: 9}}},
			{Kind: "add", New: 2, Text: "var a = 2", Marks: []Span{{From: 8, To: 9}}},
			{Kind: "ctx", Old: 3, New: 3, Text: "var b = 3"},
		}
		if !reflect.DeepEqual(f.Hunks[0].Lines, want) {
			t.Fatalf("got %+v, want %+v", f.Hunks[0].Lines, want)
		}
	})

	t.Run("function context", func(t *testing.T) {
		f := parseFixture(t, "func.diff")
		h := f.Hunks[0]
		if h.Func != "func readSources()" || h.OldStart != 38 || h.NewStart != 38 {
			t.Fatalf("got @@ -%d +%d @@ %q, want -38 +38 func readSources()", h.OldStart, h.NewStart, h.Func)
		}
		if last := h.Lines[len(h.Lines)-1]; last.Old != 43 || last.New != 46 {
			t.Fatalf("last line at old %d new %d, want 43 46", last.Old, last.New)
		}
	})
}

func TestParseKeepsBytes(t *testing.T) {
	text := "x := \"\x1b]0;pwned\x07\""
	diff := "diff --git a/t.go b/t.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/t.go\n" +
		"+++ b/t.go\n" +
		"@@ -1 +1,2 @@\n" +
		" package t\n" +
		"+" + text + "\n"
	files, err := Parse([]byte(diff))
	if err != nil {
		t.Fatal(err)
	}
	if got := files[0].Hunks[0].Lines[1].Text; got != text {
		t.Fatalf("got %q, want %q", got, text)
	}
}
