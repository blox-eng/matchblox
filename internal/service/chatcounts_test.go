package service

import (
	"context"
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
