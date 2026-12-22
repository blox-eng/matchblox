package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const conv = "fbfc4958-3f4c-4896-9ca7-c3afc9ab31d7"

func TestCopyConversation(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "projects", "-src-api", conv+".jsonl"), "one\ntwo\n")
	put(t, filepath.Join(from, "projects", "-src-api", conv, "subagents", "a.jsonl"), "sub\n")
	put(t, filepath.Join(from, "projects", "-src-api", "other.jsonl"), "no\n")
	if n, err := CopyConversation(from, to, conv, removedAt); err != nil || n != int64(len("one\ntwo\n")) {
		t.Fatalf("copied %d bytes: %v", n, err)
	}
	at := filepath.Join(to, "projects", "-src-api")
	if read(t, filepath.Join(at, conv+".jsonl")) != "one\ntwo\n" || read(t, filepath.Join(at, conv, "subagents", "a.jsonl")) != "sub\n" {
		t.Error("the copy differs")
	}
	if es, _ := os.ReadDir(at); len(es) != 2 {
		t.Errorf("the target holds %v", es)
	}
	if _, err := CopyConversation(from, to, conv, removedAt); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(at); len(es) != 2 {
		t.Errorf("an equal copy was kept twice: %v", es)
	}
}

// A move copies while the old agent runs: a line it is half way through
// writing is not part of the copy's size, so the chat after the move
// starts with that whole line and loses it on neither side.
func TestCopyConversationDuringAWriteEndsAtTheLastWholeLine(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "projects", "-src-api", conv+".jsonl"), "one\ntw")
	if n, err := CopyConversation(from, to, conv, removedAt); err != nil || n != int64(len("one\n")) {
		t.Fatalf("copied %d bytes, want %d: %v", n, len("one\n"), err)
	}
}

func TestCopyConversationKeepsTheOlderCopy(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "projects", "-src-api", conv+".jsonl"), "one\ntwo\n")
	put(t, filepath.Join(to, "projects", "-src-api", conv+".jsonl"), "one\nelse\n")
	if _, err := CopyConversation(from, to, conv, removedAt); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(to, "projects", "-src-api", conv+".jsonl")
	if read(t, at) != "one\ntwo\n" || read(t, at+".20261221-100000") != "one\nelse\n" {
		t.Error("the older copy is not beside the new one")
	}
}

// A conversation that only grew since its last copy loses nothing: no
// older copy piles up.
func TestCopyConversationThatGrewKeepsNoOlderCopy(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "projects", "-src-api", conv+".jsonl"), "one\ntwo\n")
	put(t, filepath.Join(to, "projects", "-src-api", conv+".jsonl"), "one\n")
	if _, err := CopyConversation(from, to, conv, removedAt); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(filepath.Join(to, "projects", "-src-api")); len(es) != 1 {
		t.Errorf("the target holds %v", es)
	}
}

func TestCopyConversationRefuses(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "x.jsonl"), "secret")
	for _, id := range []string{"../../x", "", "*", "a/b", conv + "/.."} {
		if _, err := CopyConversation(from, to, id, removedAt); err == nil {
			t.Errorf("the id %q was taken", id)
		}
	}
	if _, err := CopyConversation(from, to, conv, removedAt); !errors.Is(err, ErrNoConversation) {
		t.Errorf("no conversation: %v", err)
	}
	put(t, filepath.Join(from, "projects", "-a", conv+".jsonl"), "")
	if _, err := CopyConversation(from, to, conv, removedAt); !errors.Is(err, ErrNoConversation) {
		t.Errorf("an empty conversation: %v", err)
	}
}
