package service

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/retry"
)

// A call that auto mode blocks gets one retry, as a question for the
// builder (#609): the service records the call, and the PreToolUse hook of
// the retried call answers ask. The session never leaves auto mode, and
// matchblox presses no key in its pane.

// retryState holds the calls each session retried in its turn.
type retryState struct {
	mu      sync.Mutex
	retried map[string]map[string]bool // session -> the hashes retried in its turn
}

// PermissionDenied takes a call that auto mode blocked, as its hook saw
// it, and says if the agent may make it again. A block while the pane has a
// retry open drops that retry and gets none; a call gets one retry a turn.
func (s *Service) PermissionDenied(_ context.Context, ev hooks.Event) bool {
	if ev.Pane == "" || ev.Socket == "" || ev.InputHash == "" || s.Spool == "" {
		return false
	}
	dir, now := filepath.Dir(s.Spool), s.now()
	if retry.Has(dir, ev.Socket, ev.Pane, now) {
		_ = retry.Close(dir, ev.Socket, ev.Pane)
		return false
	}
	r := &s.retry
	r.mu.Lock()
	if r.retried[ev.SessionID][ev.InputHash] {
		r.mu.Unlock()
		return false
	}
	if r.retried == nil {
		r.retried = map[string]map[string]bool{}
	}
	if r.retried[ev.SessionID] == nil {
		r.retried[ev.SessionID] = map[string]bool{}
	}
	r.retried[ev.SessionID][ev.InputHash] = true
	r.mu.Unlock()
	return retry.Open(dir, ev.Socket, ev.Pane, ev.SessionID, ev.InputHash, now) == nil
}

// retryEvent takes every hook event: a Stop starts a new turn, in which a
// call blocked before may be retried again.
func (s *Service) retryEvent(ev hooks.Event) {
	if ev.Name != "Stop" {
		return
	}
	r := &s.retry
	r.mu.Lock()
	delete(r.retried, ev.SessionID)
	r.mu.Unlock()
}
