package service

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
)

// footer is a Claude Code screen whose footer names mode.
func footer(mode string) string {
	glyph := "⏵⏵ "
	if mode == "manual mode on" || mode == "plan mode on" {
		glyph = "⏸ "
	}
	return "● Done.\n────\n❯ \n────\n  Opus 5.5 app\n  " + glyph + mode + " (shift+tab to cycle)\n"
}

// claudeCycle is the order Shift+Tab walks on Claude Code 2.1.337.
var claudeCycle = []string{"auto mode on", "manual mode on", "accept edits on", "plan mode on"}

// modePane is a fake pane whose footer moves one step along cycle on each
// BTab that reaches it.
type modePane struct {
	mu    sync.Mutex
	fake  *muxtest.Fake
	cycle []string
	at    int
	keys  [][]string
}

func newModePane(t *testing.T, s *Service, cycle []string) *modePane {
	t.Helper()
	p := &modePane{fake: &muxtest.Fake{}, cycle: cycle}
	p.fake.SetScreen("%5", footer(cycle[0]))
	s.Mux = p.fake
	s.Actions.Run = func(argv []string) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.keys = append(p.keys, argv)
		if slices.Equal(argv, []string{"fake", "keys", "%5", "BTab"}) {
			p.at = (p.at + 1) % len(p.cycle)
			p.fake.SetScreen("%5", footer(p.cycle[p.at]))
		}
		return nil
	}
	return p
}

func (p *modePane) mode() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cycle[p.at]
}

func (p *modePane) sent() [][]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.keys)
}

func blocked(hash string) hooks.Event {
	return hooks.Event{Name: "PermissionDenied", SessionID: "s1", Pane: "%5", Socket: sample.SocketPath("default"),
		Tool: "Write", InputHash: hash, At: time.Now()}
}

func TestBlockOnAnotherServerSendsNoKeys(t *testing.T) {
	for name, ev := range map[string]hooks.Event{
		"another socket":       func() hooks.Event { e := blocked("h1"); e.Socket = "/tmp/tmux-1/spike"; return e }(),
		"a server's pane":      func() hooks.Event { e := blocked("h1"); e.Pane = "stoker:%5"; return e }(),
		"no pane, outside tmux": func() hooks.Event { e := blocked("h1"); e.Pane = ""; return e }(),
	} {
		s := newTest(t, time.Hour)
		p := newModePane(t, s, claudeCycle)
		if s.PermissionDenied(context.Background(), ev) {
			t.Errorf("%s: retry given", name)
		}
		if k := p.sent(); len(k) != 0 {
			t.Errorf("%s: keys sent %q", name, k)
		}
	}
}

func TestBlockNeverTypesOverAPerson(t *testing.T) {
	for name, set := range map[string]func(f *muxtest.Fake){
		"copy mode":         func(f *muxtest.Fake) { f.Mode = map[string]bool{"%5": true} },
		"a person typed 1s": func(f *muxtest.Fake) { f.Typed = map[string]time.Time{"%5": time.Now().Add(-time.Second)} },
	} {
		s := newTest(t, time.Hour)
		p := newModePane(t, s, claudeCycle)
		set(p.fake)
		if s.PermissionDenied(context.Background(), blocked("h1")) {
			t.Errorf("%s: retry given", name)
		}
		if k := p.sent(); len(k) != 0 {
			t.Errorf("%s: keys sent %q", name, k)
		}
	}
}

func TestBlockRetriesInManualMode(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	if got := p.mode(); got != "manual mode on" {
		t.Fatalf("footer %q, want manual", got)
	}
	for _, k := range p.sent() {
		if k[2] != "%5" {
			t.Fatalf("keys reached %s", k[2])
		}
	}
	r, ok := s.openRetry("%5")
	if !ok || r.hash != "h1" || r.session != "s1" {
		t.Fatalf("open retry %+v, %v", r, ok)
	}
}

func TestBlockGetsOneRetryATurn(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no first retry")
	}
	s.closeRetry(context.Background(), "%5")
	if p.mode() != "auto mode on" {
		t.Fatalf("footer %q after the close", p.mode())
	}
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("the same call got a second retry in its turn")
	}
	s.retryEvent(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%5"})
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("after Stop, a new turn gets no retry")
	}
}

func TestBlockNeedsAutoModeToStart(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, []string{"plan mode on", "auto mode on"})
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("retry given from plan mode")
	}
	if k := p.sent(); len(k) != 0 {
		t.Fatalf("keys sent %q", k)
	}
}

func TestSecondBlockClosesTheOpenRetry(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no first retry")
	}
	if s.PermissionDenied(context.Background(), blocked("h2")) {
		t.Fatal("a second block while a retry is open got a retry")
	}
	if p.mode() != "auto mode on" {
		t.Fatalf("footer %q, want auto", p.mode())
	}
	if _, ok := s.openRetry("%5"); ok {
		t.Fatal("the retry stays open")
	}
}

func TestBlockGivesUpAndRestores(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, []string{"auto mode on", "plan mode on"}) // no manual on the way
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("retry given with no manual mode")
	}
	if p.mode() != "auto mode on" {
		t.Fatalf("footer %q, want auto", p.mode())
	}
}

func TestBlockStopsAtBypass(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, []string{"auto mode on", "bypass permissions on", "manual mode on"})
	if s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("retry given through bypass")
	}
	if p.mode() != "auto mode on" {
		t.Fatalf("footer %q, want auto", p.mode())
	}
}

func TestStuckRestoreWaitsForYou(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.mu.Lock()
	p.cycle = []string{"manual mode on"} // the footer never moves again
	p.at = 0
	p.mu.Unlock()
	s.closeRetry(context.Background(), "%5")
	s.mu.Lock()
	s.queue.Merge([]sample.Session{{SessionID: "s1", Pane: "%5", Name: "app", Status: "idle"}}, time.Now())
	items := s.queue.Items()
	s.mu.Unlock()
	if len(items) != 1 || items[0].State != queue.StateAutoOff || items[0].LastLine != autoOffLine {
		t.Fatalf("items %+v", items)
	}
}
