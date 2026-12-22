package accounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShareTrust(t *testing.T) {
	home := t.TempDir()
	to := Folder(home, "claude", "work")
	put(t, filepath.Join(home, ".claude.json"), `{"projects":{"/src/api":{"hasTrustDialogAccepted":true,"history":["x"]},"/src/new":{"hasTrustDialogAccepted":true},"/src/odd":{"hasTrustDialogAccepted":false}}}`)
	put(t, filepath.Join(to, ".claude.json"), `{"numStartups":4,"projects":{"/src/api":{"allowedTools":["Bash"],"hasTrustDialogAccepted":false},"/src/own":{"hasTrustDialogAccepted":true}}}`)
	if err := ShareTrust(home, to); err != nil {
		t.Fatal(err)
	}
	got := readBack(t, filepath.Join(to, ".claude.json"))
	for path, want := range map[string]any{"/src/api": true, "/src/new": true, "/src/own": true, "/src/odd": nil} {
		if v := at(got, "projects", path, "hasTrustDialogAccepted"); v != want {
			t.Errorf("trust of %s = %v, want %v", path, v, want)
		}
	}
	if at(got, "projects", "/src/api", "allowedTools") == nil || at(got, "projects", "/src/api", "history") != nil || at(got, "numStartups") != 4.0 {
		t.Errorf("more than trust changed: %v", got)
	}
}

func TestShareTrustOfABrokenDefaultChangesNothing(t *testing.T) {
	home := t.TempDir()
	to := Folder(home, "claude", "work")
	put(t, filepath.Join(home, ".claude.json"), `{"projects":`)
	put(t, filepath.Join(to, ".claude.json"), `{"a":1}`)
	if err := ShareTrust(home, to); err == nil {
		t.Error("a broken default gave no error")
	}
	if b, _ := os.ReadFile(filepath.Join(to, ".claude.json")); string(b) != `{"a":1}` {
		t.Errorf("the account changed: %s", b)
	}
}

func TestShareTrustWithNothingToAddWritesNothing(t *testing.T) {
	home := t.TempDir()
	to := Folder(home, "claude", "work")
	if err := os.MkdirAll(to, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ShareTrust(home, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, ".claude.json")); !os.IsNotExist(err) {
		t.Errorf("a file was made: %v", err)
	}
}
