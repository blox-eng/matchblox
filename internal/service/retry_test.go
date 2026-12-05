package service

import (
	"context"
	"encoding/json"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		"another socket":        func() hooks.Event { e := blocked("h1"); e.Socket = "/tmp/tmux-1/spike"; return e }(),
		"a server's pane":       func() hooks.Event { e := blocked("h1"); e.Pane = "stoker:%5"; return e }(),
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
	if len(items) != 1 || items[0].State != queue.StateAutoOff || !strings.HasPrefix(items[0].LastLine, "Auto mode did not come back") {
		t.Fatalf("items %+v", items)
	}
}

// eventually waits up to 3 s for ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what)
}

func TestRetryClosesAndRestores(t *testing.T) {
	for _, ev := range []hooks.Event{
		{Name: "PostToolUse", InputHash: "h1"},
		{Name: "PostToolUseFailure", InputHash: "h1"},
		{Name: "Stop"},
	} {
		s := newTest(t, time.Hour)
		p := newModePane(t, s, claudeCycle)
		if !s.PermissionDenied(context.Background(), blocked("h1")) {
			t.Fatal("no retry")
		}
		ev.SessionID, ev.Pane, ev.At = "s1", "%5", time.Now()
		s.Hook(ev)
		eventually(t, ev.Name+": the footer is not back to auto", func() bool { return p.mode() == "auto mode on" })
		if _, ok := s.openRetry("%5"); ok {
			t.Errorf("%s: the retry stays open", ev.Name)
		}
	}
}

func TestAnotherCallLeavesTheRetryOpen(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	s.Hook(hooks.Event{Name: "PostToolUse", SessionID: "s1", Pane: "%5", InputHash: "h2", At: time.Now()})
	time.Sleep(200 * time.Millisecond)
	if _, ok := s.openRetry("%5"); !ok || p.mode() != "manual mode on" {
		t.Fatalf("another call closed the retry: open %v, footer %q", ok, p.mode())
	}
}

func autoOffItems(s *Service) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue.Merge([]sample.Session{{SessionID: "s1", Pane: "%5", Name: "app", Status: "idle"}}, time.Now())
	n := 0
	for _, it := range s.queue.Items() {
		if it.State == queue.StateAutoOff {
			n++
		}
	}
	return n
}

// stuckOutOfAuto leaves the pane's footer on manual for good, after a retry.
func stuckOutOfAuto(t *testing.T, s *Service, p *modePane) {
	t.Helper()
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.mu.Lock()
	p.cycle, p.at = []string{"manual mode on"}, 0
	p.mu.Unlock()
	s.closeRetry(context.Background(), "%5")
	if autoOffItems(s) != 1 {
		t.Fatal("no auto-off item")
	}
}

func (p *modePane) setMode(mode string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cycle, p.at = []string{mode}, 0
	p.fake.SetScreen("%5", footer(mode))
}

func TestAutoOffGoesAtThePanesNextEvent(t *testing.T) {
	s := newTest(t, time.Hour)
	s.retry.every = time.Hour
	p := newModePane(t, s, claudeCycle)
	stuckOutOfAuto(t, s, p)
	p.setMode("auto mode on")
	s.Hook(hooks.Event{Name: "UserPromptSubmit", SessionID: "s1", Pane: "%5", At: time.Now()})
	eventually(t, "the item stays after an event of a pane in auto mode", func() bool { return autoOffItems(s) == 0 })
}

func TestAutoOffGoesAtTheRecheck(t *testing.T) {
	s := newTest(t, time.Hour)
	s.retry.every = 50 * time.Millisecond
	p := newModePane(t, s, claudeCycle)
	stuckOutOfAuto(t, s, p)
	time.Sleep(150 * time.Millisecond)
	if autoOffItems(s) != 1 {
		t.Fatal("the item went while the footer still reads manual")
	}
	p.setMode("auto mode on")
	eventually(t, "the recheck keeps the item of a pane in auto mode", func() bool { return autoOffItems(s) == 0 })
}

// promptScreen is a Claude Code permission prompt, where Shift+Tab picks
// "Yes, and always allow".
func promptScreen(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "menus", "claude-bash-2.1.330.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRestoreNeverPressesAtAPrompt(t *testing.T) {
	s := newTest(t, time.Hour)
	s.retry.every = 50 * time.Millisecond
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.fake.SetScreen("%5", promptScreen(t)) // the agent's next call asks
	before := len(p.sent())
	s.closeRetry(context.Background(), "%5")
	if k := p.sent()[before:]; len(k) != 0 {
		t.Fatalf("keys sent at a prompt: %q", k)
	}
	if autoOffItems(s) != 1 {
		t.Fatal("no auto-off item while the restore waits")
	}
	p.fake.SetScreen("%5", footer(p.mode())) // the prompt is answered, the turn ends
	setTurn(s, false)
	eventually(t, "the recheck did not finish the restore", func() bool { return p.mode() == "auto mode on" })
	eventually(t, "the item stays once auto mode is back", func() bool { return autoOffItems(s) == 0 })
}

func TestRestoreNeverPressesOverAPerson(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.fake.Typed = map[string]time.Time{"%5": time.Now()}
	before := len(p.sent())
	s.closeRetry(context.Background(), "%5")
	if k := p.sent()[before:]; len(k) != 0 {
		t.Fatalf("keys sent while a person types: %q", k)
	}
}

func TestAutoOffNamesTheMode(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.setMode("accept edits on") // stuck on accept edits
	s.closeRetry(context.Background(), "%5")
	s.mu.Lock()
	s.queue.Merge([]sample.Session{{SessionID: "s1", Pane: "%5", Name: "app", Status: "idle"}}, time.Now())
	items := s.queue.Items()
	s.mu.Unlock()
	if len(items) != 1 || !strings.Contains(items[0].LastLine, "accept edits on") {
		t.Fatalf("items %+v, want a line that names accept edits", items)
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
		s := newTest(t, time.Hour)
		p := newModePane(t, s, claudeCycle)
		s.PeerPane = func(pid int) string { return map[int]string{100: "%5", 200: "%9"}[pid] }
		if r := retryOver(t, s, pid, blocked("h1")); r.Retry {
			t.Errorf("%s: retry given", name)
		}
		if k := p.sent(); len(k) != 0 {
			t.Errorf("%s: keys sent %q", name, k)
		}
	}
	s := newTest(t, time.Hour)
	newModePane(t, s, claudeCycle)
	s.PeerPane = func(pid int) string { return map[int]string{100: "%5"}[pid] }
	if r := retryOver(t, s, 100, blocked("h1")); !r.Retry {
		t.Error("the pane's own agent got no retry")
	}
}

// setTurn makes the sampler see session s1 in pane %5 working or idle.
func setTurn(s *Service, working bool) {
	ss := sample.Session{SessionID: "s1", Pane: "%5", Name: "app", Status: "idle"}
	if working {
		ss.Status, ss.Busy = "busy", true
	}
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{ss}
	s.mu.Unlock()
}

// stuckAtPrompt leaves pane %5 in manual mode with an auto-off item: its
// restore met a prompt.
func stuckAtPrompt(t *testing.T, s *Service, p *modePane) {
	t.Helper()
	if !s.PermissionDenied(context.Background(), blocked("h1")) {
		t.Fatal("no retry")
	}
	p.fake.SetScreen("%5", promptScreen(t))
	s.closeRetry(context.Background(), "%5")
	p.fake.SetScreen("%5", footer(p.mode()))
	if autoOffItems(s) != 1 {
		t.Fatal("no auto-off item")
	}
}

func TestRecheckNeverPressesInATurn(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	stuckAtPrompt(t, s, p)
	setTurn(s, true)
	before := len(p.sent())
	s.recheckAutoOff()
	if k := p.sent()[before:]; len(k) != 0 {
		t.Fatalf("keys sent while a turn runs: %q", k)
	}
	setTurn(s, false)
	s.recheckAutoOff()
	if p.mode() != "auto mode on" || autoOffItems(s) != 0 {
		t.Fatalf("idle: footer %q, items %d", p.mode(), autoOffItems(s))
	}
}

func TestRecheckLeavesAModeAPersonPicked(t *testing.T) {
	s := newTest(t, time.Hour)
	p := newModePane(t, s, claudeCycle)
	stuckAtPrompt(t, s, p)
	setTurn(s, false)
	p.setMode("plan mode on") // the builder chose plan mode
	before := len(p.sent())
	s.recheckAutoOff()
	if k := p.sent()[before:]; len(k) != 0 {
		t.Fatalf("keys sent over the builder's own mode: %q", k)
	}
	if autoOffItems(s) != 0 {
		t.Fatal("the item stays after the builder took the mode")
	}
	s.retry.mu.Lock()
	_, tracked := s.retry.stuck["%5"]
	s.retry.mu.Unlock()
	if tracked {
		t.Fatal("the pane is still rechecked")
	}
}
