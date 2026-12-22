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

func TestTrustFolders(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, ".claude.json")
	put(t, file, `{"numStartups":4,"projects":{"/src/api":{"allowedTools":["Bash"],"hasTrustDialogAccepted":false}}}`)
	for _, root := range []string{"/src/api", "/src/new"} {
		if err := TrustFolders(home, "", root); err != nil {
			t.Fatal(err)
		}
		if at(readBack(t, file), "projects", root, "hasTrustDialogAccepted") != true {
			t.Errorf("%s is not trusted", root)
		}
	}
	got := readBack(t, file)
	if at(got, "numStartups") != 4.0 || at(got, "projects", "/src/api", "allowedTools") == nil {
		t.Errorf("more than trust changed: %v", got)
	}
	was, _ := os.Stat(file)
	if err := TrustFolders(home, "", "/src/new"); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.Stat(file); !os.SameFile(was, now) {
		t.Error("a folder trusted already was written again")
	}
	put(t, file, `{"projects":`)
	if err := TrustFolders(home, "", "/src/api"); err == nil {
		t.Error("a broken file gave no error")
	}
}
