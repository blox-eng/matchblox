package accounts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var removedAt = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

func TestRemove(t *testing.T) {
	home := t.TempDir()
	seen := map[string]bool{}
	for range 3 {
		folder := Folder(home, "claude", "work")
		put(t, filepath.Join(folder, ".credentials.json"), `{"claudeAiOauth":{"accessToken":"secret"}}`)
		put(t, filepath.Join(folder, "projects", "-src", "c1.jsonl"), "{}\n")
		to, err := Remove(home, "claude", "work", removedAt)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(to) != filepath.Join(home, ".matchblox", "removed", "claude") || seen[to] {
			t.Errorf("moved to %s", to)
		}
		seen[to] = true
		if _, err := os.Stat(filepath.Join(to, "projects", "-src", "c1.jsonl")); err != nil {
			t.Errorf("the conversation is gone: %v", err)
		}
		if _, err := os.Stat(filepath.Join(to, ".credentials.json")); !os.IsNotExist(err) {
			t.Errorf("the sign-in is still there: %v", err)
		}
		if _, err := os.Stat(folder); !os.IsNotExist(err) {
			t.Errorf("the account is still there: %v", err)
		}
	}
	if !seen[filepath.Join(home, ".matchblox", "removed", "claude", "work")] {
		t.Errorf("the first one has no plain name: %v", seen)
	}
}

func TestRemoveCodexDeletesItsSignIn(t *testing.T) {
	home := t.TempDir()
	put(t, filepath.Join(Folder(home, "codex", "work"), "auth.json"), `{}`)
	to, err := Remove(home, "codex", "work", removedAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, "auth.json")); !os.IsNotExist(err) {
		t.Errorf("the sign-in is still there: %v", err)
	}
}

func TestRemoveFollowsNoLink(t *testing.T) {
	home := t.TempDir()
	settings := filepath.Join(home, ".claude", "settings.json")
	put(t, settings, `{}`)
	folder := Folder(home, "claude", "work")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(settings, filepath.Join(folder, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".claude"), Folder(home, "claude", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(home, "claude", "work", removedAt); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"linked", "default", "..", "../claude/work", "", "gone"} {
		if _, err := Remove(home, "claude", name, removedAt); err == nil {
			t.Errorf("%q was removed", name)
		}
	}
	if _, err := os.Stat(settings); err != nil {
		t.Errorf("the default lost its settings: %v", err)
	}
}
