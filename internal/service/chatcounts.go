package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// chatCountsEvery is how often the unknown chat records reach their file.
const chatCountsEvery = time.Minute

// saveChatCounts adds the counts an earlier run saved to the service's,
// then saves them every while they change, and once more when ctx ends. `matchblox
// agents` reads the file.
func (s *Service) saveChatCounts(ctx context.Context, every time.Duration) {
	if s.StatePath == "" {
		return
	}
	dir := filepath.Dir(s.StatePath)
	if err := s.chatCounts.Load(dir); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: the unreadable chat records are not kept:", err)
		return
	}
	save := func() {
		if err := s.chatCounts.Save(dir); err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: the unreadable chat records are not kept this time:", err)
		}
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			save() // the counts of the last minute
			return
		case <-t.C:
			save()
		}
	}
}
