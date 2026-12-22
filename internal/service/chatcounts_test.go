package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
)

// TestTheChatCountsAreSaved: the service adds the counts an earlier run
// saved to its own, and saves them while they change.
func TestTheChatCountsAreSaved(t *testing.T) {
	dir := t.TempDir()
	var earlier chat.Counts
	earlier.Add("claude/9.9.9")
	earlier.Add("claude/9.9.9")
	if err := earlier.Save(dir); err != nil {
		t.Fatal(err)
	}
	s := &Service{StatePath: filepath.Join(dir, "state.json")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.saveChatCounts(ctx, 10*time.Millisecond)
	}()
	s.chatCounts.Add("claude/9.9.9")
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := chat.ReadCounts(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got["claude/9.9.9"] == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the file holds %v, want claude/9.9.9: 3", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestTheChatCountsAreSavedOnceAMinute(t *testing.T) {
	if chatCountsEvery != time.Minute {
		t.Fatalf("the counts are saved every %s, want 1m", chatCountsEvery)
	}
}

// TestTheChatCountsAreSavedAtStop: the counts of the last minute reach the
// file when the service stops.
func TestTheChatCountsAreSavedAtStop(t *testing.T) {
	dir := t.TempDir()
	s := &Service{StatePath: filepath.Join(dir, "state.json")}
	s.chatCounts.Add("codex/0.1.0")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.saveChatCounts(ctx, time.Hour)
	if got, err := chat.ReadCounts(dir); err != nil || got["codex/0.1.0"] != 1 {
		t.Fatalf("after a stop the file holds %v (%v), want codex/0.1.0: 1", got, err)
	}
}

// TestAFailedSaveTriesAgain: a folder that refuses one save does not stop
// the saves after it.
func TestAFailedSaveTriesAgain(t *testing.T) {
	dir := t.TempDir()
	s := &Service{StatePath: filepath.Join(dir, "state.json")}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.saveChatCounts(ctx, 10*time.Millisecond)
	}()
	s.chatCounts.Add("claude/9.9.9")
	time.Sleep(50 * time.Millisecond)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := chat.ReadCounts(dir); got["claude/9.9.9"] == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("after one failed save the counts never reached the file")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}
