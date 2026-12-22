package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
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
		if _, err := TrustFolders(home, "", root); err != nil {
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
	if _, err := TrustFolders(home, "", "/src/new"); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.Stat(file); !os.SameFile(was, now) {
		t.Error("a folder trusted already was written again")
	}
	put(t, file, `{"projects":`)
	if _, err := TrustFolders(home, "", "/src/api"); err == nil {
		t.Error("a broken file gave no error")
	}
}

func TestUntrustFolderTakesBackOnlyTrust(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, ".claude.json")
	put(t, file, `{"projects":{"/src/api":{"allowedTools":["Bash"]},"/src/old":{"hasTrustDialogAccepted":true}}}`)
	added, err := TrustFolders(home, "", "/src/api", "/src/old", "/src/new")
	if err != nil || !slices.Equal(added, []string{"/src/api", "/src/new"}) {
		t.Fatalf("added %q, %v", added, err)
	}
	for _, root := range added {
		if err := UntrustFolder(home, "", root); err != nil {
			t.Fatal(err)
		}
	}
	got := readBack(t, file)
	if at(got, "projects", "/src/api", "allowedTools") == nil || at(got, "projects", "/src/api", "hasTrustDialogAccepted") != nil ||
		at(got, "projects", "/src/new") != nil || at(got, "projects", "/src/old", "hasTrustDialogAccepted") != true {
		t.Errorf("left %v", got)
	}
}

func TestTwoStartsKeepBothTrusts(t *testing.T) {
	home := t.TempDir()
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			if _, err := TrustFolders(home, "", "/src/"+strconv.Itoa(i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := readBack(t, filepath.Join(home, ".claude.json"))
	for i := range 40 {
		if at(got, "projects", "/src/"+strconv.Itoa(i), "hasTrustDialogAccepted") != true {
			t.Errorf("the trust of %d is lost", i)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json.lock")); !os.IsNotExist(err) {
		t.Error("the lock stays")
	}
}

// A lock left behind stops no start, and is not this program's to remove.
func TestAStaleLockStopsNoWrite(t *testing.T) {
	home := t.TempDir()
	lock := filepath.Join(home, ".claude.json.lock")
	old := time.Now().Add(-time.Minute)
	if err := errors.Join(os.Mkdir(lock, 0o700), os.Chtimes(lock, old, old)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := TrustFolders(home, "", "/src/"+strconv.Itoa(i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := range 20 {
		if ok, err := Trusts(home, "", "/src/"+strconv.Itoa(i)); !ok || err != nil {
			t.Errorf("%d: trusts %v, %v", i, ok, err)
		}
	}
	if _, err := os.Stat(lock); err != nil {
		t.Error("another program's lock is gone")
	}
}
