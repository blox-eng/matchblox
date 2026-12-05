package service

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/retry"
	"github.com/blox-eng/matchblox/internal/transport"
)

// retryTest is a service with a state folder for its retry records.
func retryTest(t *testing.T) (*Service, string) {
	t.Helper()
	s := newTest(t, time.Hour)
	s.Spool = filepath.Join(t.TempDir(), "spool.jsonl")
	return s, filepath.Dir(s.Spool)
}

func blocked(hash string) hooks.Event {
	return hooks.Event{Name: "PermissionDenied", SessionID: "s1", Pane: "%5", Socket: "/tmp/tmux-1/default",
		Tool: "Write", InputHash: hash, At: time.Now()}
}

func TestBlockWithoutItsPaneIsNotRecorded(t *testing.T) {
	for name, ev := range map[string]hooks.Event{
		"no pane":   func() hooks.Event { e := blocked("h1"); e.Pane = ""; return e }(),
		"no socket": func() hooks.Event { e := blocked("h1"); e.Socket = ""; return e }(),
		"no hash":   blocked(""),
	} {
		s, dir := retryTest(t)
		if s.PermissionDenied(context.Background(), ev) {
			t.Errorf("%s: retry given", name)
		}
		if retry.Has(dir, ev.Socket, ev.Pane, time.Now()) {
			t.Errorf("%s: recorded", name)
		}
	}
	s := newTest(t, time.Hour) // no state folder
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Error("retry given with no state folder")
	}
}

func TestBlockIsRecordedForOneRetry(t *testing.T) {
	s, dir := retryTest(t)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	if !retry.Take(dir, "/tmp/tmux-1/default", "%5", "h1", time.Now()) {
		t.Fatal("the hook cannot take the retried call")
	}
}

func TestSecondBlockDropsTheOpenRetry(t *testing.T) {
	s, dir := retryTest(t)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no first retry")
	}
	if s.PermissionDenied(context.Background(), blocked("h2")) {
		t.Fatal("a second block while a retry is open got a retry")
	}
	if retry.Has(dir, "/tmp/tmux-1/default", "%5", time.Now()) {
		t.Fatal("the open retry stays")
	}
}

func TestBlockGetsOneRetryATurn(t *testing.T) {
	s, dir := retryTest(t)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no first retry")
	}
	retry.Take(dir, "/tmp/tmux-1/default", "%5", "h1", time.Now())
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("the same call got a second retry in its turn")
	}
	s.Hook(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%5", At: time.Now()})
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("a new turn gets no retry")
	}
}

// retryOver asks for the retry of ev as the process pid does.
func retryOver(t *testing.T, s *Service, pid int, ev hooks.Event) proto.RetryReply {
	t.Helper()
	x, y := net.Pipe()
	go func() { _ = s.HandlePeer(t.Context(), transport.NewConn(y), pid) }()
	c := transport.NewConn(x)
	defer c.Close()
	next(t, c, proto.KindHello)
	go func() { _ = c.Send(proto.KindRetry, "", ev) }()
	env := next(t, c, proto.KindRetry)
	var r proto.RetryReply
	if err := json.Unmarshal(env.Body, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRetryFromAnotherProcessIsRefused(t *testing.T) {
	for name, pid := range map[string]int{"a process in another pane": 200, "a process the service cannot name": 0} {
		s, dir := retryTest(t)
		s.PeerPane = func(pid int) string { return map[int]string{100: "%5", 200: "%9"}[pid] }
		if r := retryOver(t, s, pid, blocked("h1")); r.Retry {
			t.Errorf("%s: retry given", name)
		}
		if retry.Has(dir, "/tmp/tmux-1/default", "%5", time.Now()) {
			t.Errorf("%s: recorded", name)
		}
	}
	s, dir := retryTest(t)
	s.PeerPane = func(pid int) string { return map[int]string{100: "%5"}[pid] }
	if r := retryOver(t, s, 100, blocked("h1")); !r.Retry || !retry.Has(dir, "/tmp/tmux-1/default", "%5", time.Now()) {
		t.Error("the pane's own agent got no recorded retry")
	}
}
