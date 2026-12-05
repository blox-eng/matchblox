package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

const fixture = "../../testdata/machine"

func fixtureState() proto.State {
	s := &sample.Sampler{
		FS:   procfs.FS{Root: filepath.Join(fixture, "proc"), PageSize: procfs.FixturePage},
		Home: filepath.Join(fixture, "home"), HomeAs: "/home/user",
		Tmux:      func() ([]byte, error) { return os.ReadFile(filepath.Join(fixture, "tmux-panes.txt")) },
		Capture:   sample.CaptureDir(filepath.Join(fixture, "panes")),
		Rules:     sample.DefaultRules,
		LimitsDir: filepath.Join(fixture, "state"),
	}
	snap := s.Sample()
	// The limits lines move the tabs down; they have their own tests
	// (limits_test.go), the others keep rows where they count them.
	snap.Limits = nil
	q := queue.New()
	q.Merge(snap.Sessions, snap.At)
	st := proto.State{Doc: state.Doc{Snapshot: snap, Recommendations: advice.Build(snap, nil), Queue: q.Items()}}
	keysLongAgo(&st)
	return st
}

// keysLongAgo is a fixture: the owner gave each session of st the keys long
// ago, so a session at rest since then reads as DONE, as it did before DONE
// needed a proof (done_test.go has the tests that run without it).
func keysLongAgo(st *proto.State) {
	st.KeysAt = map[string]time.Time{}
	for _, s := range st.Sessions {
		if s.SessionID != "" {
			st.KeysAt[s.SessionID] = time.Unix(1, 0)
		}
	}
}

// fakeConn is a service that answers with what the test puts in. A view
// of it (peerView) is what it carries for one other host: its acts are
// those sent with that Host, as the host gets them.
type fakeConn struct {
	in     chan proto.Envelope
	mu     sync.Mutex
	sent   []proto.Envelope
	closed bool
	of     *fakeConn
	host   string
}

// peerView is what the service f carries to host.
func (f *fakeConn) peerView(host string) *fakeConn { return &fakeConn{of: f, host: host} }

func newFake() *fakeConn { return &fakeConn{in: make(chan proto.Envelope, 16)} }

func envelope(kind proto.Kind, id string, body any) proto.Envelope {
	raw, _ := json.Marshal(body)
	return proto.Envelope{Kind: kind, ID: id, Body: raw}
}

func (f *fakeConn) Send(kind proto.Kind, id string, body any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, envelope(kind, id, body))
	return nil
}

func (f *fakeConn) Recv() (proto.Envelope, error) {
	env, ok := <-f.in
	if !ok {
		return proto.Envelope{}, io.EOF
	}
	return env, nil
}

func (f *fakeConn) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.in)
	}
	return nil
}

// acts is what the console asked, but for the watch of the screen it keeps
// current on its own.
func (f *fakeConn) acts() []proto.Act {
	var out []proto.Act
	for _, a := range f.allActs() {
		if !strings.HasPrefix(a.RecID, proto.WatchPrefix) {
			out = append(out, a)
		}
	}
	return out
}

// allActs are the acts sent for f's host: a service's own, or a view's
// host's, without the Host that carried them.
func (f *fakeConn) allActs() []proto.Act {
	src := f
	if f.of != nil {
		src = f.of
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	var out []proto.Act
	for _, e := range src.sent {
		if e.Kind == proto.KindAct {
			var a proto.Act
			_ = json.Unmarshal(e.Body, &a)
			if a.Host == f.host {
				a.Host = ""
				out = append(out, a)
			}
		}
	}
	return out
}

func loadedWith(t *testing.T, width int, st proto.State) (Model, *fakeConn) {
	t.Helper()
	nm, f := loadedFirstSeen(t, width, st)
	sawFinish(&nm, nm.opt.Host, st.Sessions)
	return nm, f
}

// sawFinish is a fixture: the console saw each resting session of host end
// its turn, so it reads as DONE until the owner gives it the keys. A console
// that first sees a session idle has no such proof (loadedFirstSeen).
func sawFinish(m *Model, host string, ss []sample.Session) {
	for _, s := range ss {
		if !s.Works() {
			m.turnEnded[m.paneKeyOn(host, s)] = m.now()
		}
	}
}

// loadedFirstSeen is loadedWith with no turn end seen: every session is
// first seen as the state shows it.
func loadedFirstSeen(t *testing.T, width int, st proto.State) (Model, *fakeConn) {
	t.Helper()
	f := newFake()
	m := New(Options{NoMotion: true, Conn: f})
	m.viewPrefs.CopyCheckedPhone, m.viewPrefs.CopyCheckedDesk = true, true // the copy check is the setup steps' first-run door
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	next, _ = next.Update(stateMsg(st))
	nm := next.(Model)
	nm.toList() // the list's keys act on the chosen session
	return nm, f
}

// loaded is the console on the fixture machine, on the sessions tab.
func loaded(t *testing.T, width int) Model {
	t.Helper()
	m, _ := loadedWith(t, width, fixtureState())
	m.tab = tabSessions
	return m
}

// key presses k, named as keyPress names it.
func key(m tea.Model, k string) (tea.Model, tea.Cmd) {
	return m.Update(keyPress(k))
}

func TestCtrlORunsTheJumpAtOnce(t *testing.T) {
	var ran []string
	m := loaded(t, 100)
	m.opt.Run = func(argv []string) error { ran = argv; return nil }

	next, cmd := key(m, "ctrl+o")
	if cmd == nil || next.(Model).pending != nil {
		t.Fatalf("ctrl+o left %v pending, cmd %v: want the jump at once", next.(Model).pending, cmd != nil)
	}
	fed(next, cmd)
	if strings.Join(ran, " ") != "tmux switch-client -t %1" {
		t.Fatalf("ran %v", ran)
	}
}

func TestEscCancelsAction(t *testing.T) {
	m := loaded(t, 100)
	m.opt.Run = func([]string) error { t.Fatal("must not run"); return nil }
	next, _ := key(m, "x")
	next, cmd := key(next, "esc")
	drain(cmd) // on the board the cancel is a notice: nothing runs
	if !strings.Contains(next.(Model).render(), "cancelled") {
		t.Fatal("esc must cancel without running")
	}
}

func TestSelectionFollowsPID(t *testing.T) {
	m := loaded(t, 100)
	next, _ := key(m, "down")
	sel, _ := next.(Model).selected()
	next, _ = next.Update(stateMsg(fixtureState()))
	again, _ := next.(Model).selected()
	if sel.PID != again.PID {
		t.Fatalf("selection moved from %d to %d on resample", sel.PID, again.PID)
	}
}

// syncBuffer lets the program write while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestSmoke runs the real program against a service that sends the
// fixture machine, waits for the first rendered state, and quits.
func TestSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out syncBuffer
	f := newFake()
	f.in <- envelope(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "ws-1"})
	f.in <- envelope(proto.KindSnapshot, "", fixtureState())
	p := tea.NewProgram(New(Options{NoMotion: true, Conn: f}), tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(&out), tea.WithWindowSize(100, 30))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()

	// app-feature is the card the board chooses, whole at 100 columns.
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "app-feature") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	p.Quit()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "app-feature") {
		t.Fatalf("rendered output lacks the fixture session:\n%q", out.String())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 || f.sent[0].Kind != proto.KindHello {
		t.Fatalf("the console must say hello first, sent %+v", f.sent)
	}
}

func TestVersionMismatchShowsFix(t *testing.T) {
	m := New(Options{NoMotion: true, Conn: newFake()})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	next, _ = next.Update(helloMsg(proto.Hello{Version: 2, Binary: "v0.9.0", Host: "ws-1"}))
	out := next.(Model).render()
	for _, want := range []string{
		"the console is version 1, the host is version 2",
		"curl -fsSL https://matchblox.sh | sh",
		"update the console",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("view lacks %q:\n%s", want, out)
		}
	}
	next, _ = m.Update(helloMsg(proto.Hello{Version: 0, Host: "ws-1"}))
	if out := next.(Model).render(); !strings.Contains(out, "the console is version 1, the host is version 0") || !strings.Contains(out, "update ws-1") {
		t.Fatalf("an older host must name the host as the side to update:\n%s", out)
	}
}

func TestBeforeTheFirstStateTheViewSaysWhy(t *testing.T) {
	t.Skip("board rule: TestTheBoardsStates")
	m := New(Options{NoMotion: true, Conn: newFake()})
	if out := m.render(); !strings.Contains(out, "waiting for the service") {
		t.Fatalf("an empty screen is a dead end:\n%s", out)
	}
}

func TestPanelKillNamesTheOrphan(t *testing.T) {
	st := fixtureState()
	st.Orphans = []sample.Orphan{{PID: 4242, Start: 7, Comm: "bash", Kill: []string{"kill", "4242"}}}
	m, f := loadedWith(t, 100, st)
	m.tab = tabMachine
	m.selectRow(m.rowBase(rowOrphans)) // the orphan, under the machines
	next, _ := key(m, "x")
	_, cmd := key(next, "y")
	drain(cmd)
	if acts := f.acts(); len(acts) != 1 || acts[0].RecID != "orphan:4242" || acts[0].Confirm != "y" {
		t.Fatalf("sent %+v", acts)
	}
}

func TestResultShowsInTheFooter(t *testing.T) {
	m := loaded(t, 100)
	next, _ := m.Update(resultMsg(proto.Result{Skipped: []string{"already done"}}))
	if out := next.(Model).render(); !strings.Contains(out, "already done") {
		t.Fatalf("footer lacks the result:\n%s", out)
	}
}

func TestConnectionLostKeepsStateAndRedials(t *testing.T) {
	again := newFake()
	m := New(Options{NoMotion: true, Conn: newFake(), Redial: func() (transport.Conn, error) { return again, nil }})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	next, _ = next.Update(stateMsg(fixtureState()))
	next, cmd := next.Update(lostMsg{err: io.EOF})
	out := next.(Model).render()
	if !strings.Contains(out, "connection lost") || !strings.Contains(out, "app-feature") { // the card the board chose
		t.Fatalf("lost connection must keep the last state and say so:\n%s", out)
	}
	if cmd == nil {
		t.Fatal("no redial scheduled")
	}
	next, _ = next.Update(redialMsg{})
	next, _ = next.Update(connMsg{conn: again})
	if next.(Model).conn != again {
		t.Fatal("the console did not take the new connection")
	}
}

func TestGitRescanAsksTheService(t *testing.T) {
	m, f := loadedWith(t, 100, fixtureState())
	m.tab = tabGit
	_, cmd := key(m, "r")
	if cmd == nil {
		t.Fatal("r sent nothing")
	}
	drain(cmd)
	if acts := f.acts(); len(acts) != 1 || acts[0].RecID != "rescan:git" {
		t.Fatalf("sent %+v", acts)
	}
}

func TestOlderLocalServiceIsReplaced(t *testing.T) {
	for _, h := range []proto.Hello{
		{Version: proto.Version, Binary: "v0.1.0", Host: "ws-1"}, // same wire, older build
		{Version: proto.Version - 1, Binary: "v0.0.1", Host: "ws-1"},
	} {
		f := newFake()
		m := New(Options{NoMotion: true, Conn: f, Local: true, Binary: "v0.2.0", Redial: func() (transport.Conn, error) { return newFake(), nil }})
		next, cmd := m.Update(helloMsg(h))
		drain(cmd)
		if acts := f.acts(); len(acts) != 1 || acts[0].RecID != "service:replace" {
			t.Fatalf("%+v: sent %+v", h, acts)
		}
		if out := next.(Model).render(); strings.Contains(out, "curl") {
			t.Fatalf("%+v: a local console must not ask the person to update what it can replace:\n%s", h, out)
		}
		// The old service goes away; the console connects again.
		if _, cmd := next.Update(lostMsg{err: io.EOF, conn: f}); cmd == nil {
			t.Fatalf("%+v: no redial after the replace", h)
		}
	}
}

func TestReplaceAtMostOnce(t *testing.T) {
	f := newFake()
	g := newFake()
	m := New(Options{NoMotion: true, Conn: f, Local: true, Binary: "v0.2.0", Redial: func() (transport.Conn, error) { return g, nil }})
	next, cmd := m.Update(helloMsg(proto.Hello{Version: proto.Version, Binary: "v0.1.0"}))
	drain(cmd)
	if len(f.acts()) != 1 {
		t.Fatal("the first hello did not replace")
	}
	next, _ = next.Update(connMsg{conn: g})
	_, cmd = next.Update(helloMsg(proto.Hello{Version: proto.Version, Binary: "v0.1.0"}))
	drain(cmd)
	if acts := g.acts(); len(acts) != 0 {
		t.Fatalf("two consoles of two versions would replace each other forever: %+v", acts)
	}
}

// selfOver is a console binary, stamped as the console started on it, then
// installed over when over is true.
func selfOver(t *testing.T, over bool) (string, os.FileInfo) {
	t.Helper()
	self := filepath.Join(t.TempDir(), "matchblox")
	if err := os.WriteFile(self, []byte("v0.42.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	at, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	if over {
		if err := os.WriteFile(self, []byte("v0.43.0, a new install"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return self, at
}

// TestOldConsoleDoesNotReplaceANewerService: a console left open on an old
// release never puts that release back over a newer service. It says so,
// and R in the list starts this console again on the new binary.
func TestOldConsoleDoesNotReplaceANewerService(t *testing.T) {
	f := newFake()
	restarts := 0
	self, at := selfOver(t, true)
	m := New(Options{NoMotion: true, Conn: f, Local: true, Binary: "v0.42.0", Self: self, SelfAt: at,
		Redial: func() (transport.Conn, error) { return newFake(), nil }, Restart: func() error { restarts++; return nil }})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	next, cmd := next.Update(helloMsg(proto.Hello{Version: proto.Version, Binary: "v0.43.0", Host: "ws-1"}))
	drain(cmd)
	next, _ = next.Update(stateMsg(fixtureState()))
	if acts := f.acts(); len(acts) != 0 {
		t.Fatalf("an old console sent %+v to a newer service", acts)
	}
	if out := ansi.Strip(next.(Model).render()); !strings.Contains(out, "R start again · service v0.43.0, console v0.42.0") {
		t.Fatalf("no notice:\n%s", out)
	}
	if err := next.(Model).Restart(); err != nil || restarts != 0 {
		t.Fatalf("started again before R: %d, %v", restarts, err)
	}
	next, _ = key(next, "esc") // in the line R types
	next, cmd = key(next, "R")
	if !slices.ContainsFunc(cmdMsgs(cmd), func(msg tea.Msg) bool { _, ok := msg.(tea.QuitMsg); return ok }) {
		t.Fatal("R did not end the console")
	}
	if err := next.(Model).Restart(); err != nil || restarts != 1 {
		t.Fatalf("R started again %d times, %v", restarts, err)
	}
}

func TestNewConsoleStillReplacesAnOlderService(t *testing.T) {
	const pseudo = "v0.42.1-0.20261112093000-f15b80c1abcd"
	for _, tc := range []struct {
		console, service string
		replace          bool
	}{
		{"v0.43.0", "v0.42.0", true},
		{"v0.10.0", "v0.9.0", true},   // by number, not by letter
		{"v0.42.0", "v0.43.0", false}, // the notice and R instead
		{"v0.42.0", "v0.42.0", false},
		{"v0.42.0", "dev", true},
		{"v0.43.0", pseudo, true},
		{pseudo, "v0.43.0", true},
		{pseudo, "dev", true},
		{"dev", "v0.42.0", false}, // a checkout's build replaces only an older wire
		{"dev", pseudo, false},
	} {
		f := newFake()
		m := New(Options{NoMotion: true, Conn: f, Local: true, Binary: tc.console, Redial: func() (transport.Conn, error) { return newFake(), nil }})
		_, cmd := m.Update(helloMsg(proto.Hello{Version: proto.Version, Binary: tc.service, Host: "ws-1"}))
		drain(cmd)
		n := 0
		for _, a := range f.acts() {
			if a.RecID == "service:replace" {
				n++
			}
		}
		if want := map[bool]int{true: 1, false: 0}[tc.replace]; n != want {
			t.Errorf("console %s, service %s: %d replaces, want %d", tc.console, tc.service, n, want)
		}
	}
}

// TestAConsoleThatCannotStartAgainAsksThePerson: without Restart, or when
// the binary this console started on was not installed over (R would
// start the same release into the same notice), the notice offers no key,
// and R does nothing.
func TestAConsoleThatCannotStartAgainAsksThePerson(t *testing.T) {
	self, at := selfOver(t, false)
	for name, opt := range map[string]Options{
		"no Restart":        {Self: self, SelfAt: at},
		"the same binary":   {Self: self, SelfAt: at, Restart: func() error { return nil }},
		"no binary stamped": {Self: self, Restart: func() error { return nil }},
	} {
		f := newFake()
		opt.NoMotion, opt.Conn, opt.Local, opt.Binary = true, f, true, "v0.42.0"
		opt.Redial = func() (transport.Conn, error) { return newFake(), nil }
		m := New(opt)
		next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		next, cmd := next.Update(helloMsg(proto.Hello{Version: proto.Version, Binary: "v0.43.0", Host: "ws-1"}))
		drain(cmd)
		next, _ = next.Update(stateMsg(fixtureState()))
		out := ansi.Strip(next.(Model).render())
		if !strings.Contains(out, "quit and reopen · service v0.43.0, console v0.42.0") || strings.Contains(out, "start again") {
			t.Fatalf("%s: notice:\n%s", name, out)
		}
		if _, cmd := key(next, "R"); slices.ContainsFunc(cmdMsgs(cmd), func(msg tea.Msg) bool { _, ok := msg.(tea.QuitMsg); return ok }) {
			t.Fatalf("%s: R ended the console", name)
		}
	}
}

func TestRemoteHostIsNeverReplaced(t *testing.T) {
	f := newFake()
	m := New(Options{NoMotion: true, Conn: f, Binary: "v0.2.0"})
	next, _ := m.Update(helloMsg(proto.Hello{Version: proto.Version - 1, Binary: "v0.0.1", Host: "ws-1"}))
	if acts := f.acts(); len(acts) != 0 {
		t.Fatalf("sent %+v", acts)
	}
	if out := next.(Model).render(); !strings.Contains(out, "update ws-1") {
		t.Fatalf("a remote host shows the fix:\n%s", out)
	}
}

func TestTwoLostEventsRedialOnce(t *testing.T) {
	x := newFake()
	dials := 0
	m := New(Options{NoMotion: true, Conn: x, Redial: func() (transport.Conn, error) { dials++; return newFake(), nil }})
	next, cmd := m.Update(lostMsg{err: io.EOF, conn: x})
	if cmd == nil {
		t.Fatal("no redial scheduled")
	}
	if !x.closed {
		t.Fatal("the lost connection was not closed")
	}
	// The send and the recv of the same connection both report the loss.
	if _, cmd := next.Update(lostMsg{err: io.EOF, conn: x}); cmd != nil {
		t.Fatal("a second loss of the same connection scheduled a second redial")
	}
}

func TestMessagesFromAnOldConnAreIgnored(t *testing.T) {
	x, y := newFake(), newFake()
	m := New(Options{NoMotion: true, Conn: x, Redial: func() (transport.Conn, error) { return y, nil }})
	next, _ := m.Update(lostMsg{err: io.EOF, conn: x})
	next, _ = next.Update(connMsg{conn: y})
	next, cmd := next.Update(fromConn{conn: x, msg: stateMsg(fixtureState())})
	if cmd != nil || next.(Model).have {
		t.Fatal("a message from the old connection was handled; it would start a second reader on the new one")
	}
}

// drain runs cmd and every command it batches or sequences, skipping any
// that block (a recv on an empty connection).
func drain(cmd tea.Cmd) { cmdMsgs(cmd) }

// A service that accepts but never answers (stopped, wedged) must not
// leave an empty screen.
func TestSilentServiceShowsFix(t *testing.T) {
	f := newFake()
	m := New(Options{NoMotion: true, Conn: f, Owner: func() int { return 4321 }})
	next, _ := m.Update(silentMsg{conn: f})
	if said := shownSaid(next.(Model)); !strings.Contains(said, "does not answer") || !strings.Contains(said, "kill 4321") {
		t.Fatalf("view lacks the fix: %q\n%s", said, next.(Model).render())
	}
	// Once the state arrives, a late timer changes nothing.
	m2, _ := loadedWith(t, 100, fixtureState())
	next, _ = m2.Update(silentMsg{conn: m2.conn})
	if strings.Contains(next.(Model).render(), "does not answer") {
		t.Fatal("a late timer claimed a live service is silent")
	}
}

// TestASilentServicesFixFitsAShortPane: on a short pane the board still
// says the silent service's fix whole, and draws no line past the pane.
func TestASilentServicesFixFitsAShortPane(t *testing.T) {
	for _, size := range [][2]int{{100, 12}, {44, 12}, {100, 8}} {
		w, h := size[0], size[1]
		f := newFake()
		var next tea.Model = New(Options{NoMotion: true, Conn: f, Owner: func() int { return 4321 }})
		next, _ = next.Update(tea.WindowSizeMsg{Width: w, Height: h})
		next, _ = next.Update(silentMsg{conn: f})
		lines := strings.Split(ansi.Strip(next.(Model).render()), "\n")
		if len(lines) > h {
			t.Errorf("%dx%d: %d lines in the pane", w, h, len(lines))
		}
		if said := shownSaid(next.(Model)); !strings.Contains(said, "kill 4321") {
			t.Errorf("%dx%d: the fix fell off the pane:\n%s", w, h, strings.Join(lines, "\n"))
		}
	}
}

func TestSilentAfterReconnectShowsFix(t *testing.T) {
	m, _ := loadedWith(t, 100, fixtureState())
	m.opt.Owner = func() int { return 77 }
	y := newFake()
	next, _ := m.Update(connMsg{conn: y})
	next, _ = next.Update(silentMsg{conn: y})
	if !strings.Contains(next.(Model).render(), "kill 77") {
		t.Fatalf("a silent service after a reconnect went unnoticed:\n%s", next.(Model).render())
	}
}

// tmux runs a trailing shell command for new-window and splits commands on
// a ";" argument: a Nav step must have exactly the shape advice builds.
func TestNavAllowlistIsExact(t *testing.T) {
	ok := [][]string{
		{"tmux", "switch-client", "-t", "%1"},
		{"tmux", "new-window", "-c", "/w/app"},
	}
	bad := [][]string{
		{"tmux", "new-window", "-c", "/w", "rm -rf ~"},
		{"tmux", "switch-client", "-t", "%1", ";", "run-shell", "rm -rf ~"},
		{"tmux", "new-window", "-c", "/w", ";", "run-shell", "x"},
		{"tmux", "switch-client", "-t", "%1;run-shell x"},
		{"tmux", "switch-client", "-E", "-t", "%1"},
		{"tmux", "new-window", "-c", "-e"},
		{"tmux", "switch-client"},
		{"tmux", "run-shell", "x"},
		// tmux format-expands these: #() runs a shell command.
		{"tmux", "new-window", "-c", "#(rm -rf ~)"},
		{"tmux", "new-window", "-c", "/w/#(id)"},
		{"tmux", "switch-client", "-t", "#(id)"},
		{"tmux", "switch-client", "-t", "work:1"},
		{"tmux", "new-window", "-c", "relative/dir"},
	}
	for _, a := range ok {
		if !remote.NavAllowed(a) {
			t.Errorf("refused %v", a)
		}
	}
	for _, a := range bad {
		if remote.NavAllowed(a) {
			t.Errorf("allowed %v", a)
		}
	}
}

func TestHeaderShowsHost(t *testing.T) {
	m := loaded(t, 100)
	next, _ := m.Update(helloMsg{Version: proto.Version, Host: "ws-1"})
	first := strings.Split(ansi.Strip(next.(Model).render()), "\n")[0]
	if !strings.HasPrefix(first, " ▰ matchblox · ws-1") {
		t.Fatalf("header %q, want it to start with the mark, the name and the host", first)
	}
}

func TestFooterUsesClock(t *testing.T) {
	t.Skip("board rule: TestOldDataSaysSo")
	st := fixtureState()
	f := newFake()
	m := New(Options{NoMotion: true, Conn: f, Now: func() time.Time { return st.At.Add(5 * time.Second) }})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	next, _ = next.Update(stateMsg(st))
	lines := strings.Split(ansi.Strip(next.(Model).render()), "\n")
	if last := strings.TrimRight(lines[len(lines)-1], " "); !strings.HasSuffix(last, "sampled 5s ago") {
		t.Fatalf("key line %q, want it to end with sampled 5s ago", last)
	}
}

// actIDs are the ids of the acts sent for f's host, in order.
func (f *fakeConn) actIDs() []string {
	src := f
	if f.of != nil {
		src = f.of
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	var out []string
	for _, e := range src.sent {
		var a proto.Act
		if e.Kind == proto.KindAct && json.Unmarshal(e.Body, &a) == nil && a.Host == f.host {
			out = append(out, e.ID)
		}
	}
	return out
}

func (f *fakeConn) lastActID() string {
	ids := f.actIDs()
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}
