package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
	"github.com/blox-eng/matchblox/internal/transport"
)

var api = sample.Session{Name: "api", Pane: "%3", PID: 41, Start: 9}

// countOpens makes s count the control clients it would start; it starts
// none, so no tmux server is ever reached.
func countOpens(s *Service) *atomic.Int32 {
	var n atomic.Int32
	s.openCtl = func(context.Context, string, string) (*panestream.Ctl, error) {
		n.Add(1)
		return nil, errors.New("a test starts no control client")
	}
	return &n
}

// helloOver connects to s as the process pid and says hello.
func helloOver(t *testing.T, s *Service, pid int, h proto.Hello) transport.Conn {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	x, y := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(y), pid) //nolint:errcheck // ends with the test
	c := transport.NewConn(x)
	t.Cleanup(func() { c.Close(); cancel() })
	h.Version = proto.Version
	sent := make(chan error, 1)
	go func() { sent <- c.Send(proto.KindHello, "", h) }()
	next(t, c, proto.KindHello)
	if err := within(t, sent, "sent hello"); err != nil {
		t.Fatal(err)
	}
	return c
}

// openOver sends open as envelope envID and gives the opened that answers
// it, by its envelope id.
func openOver(t *testing.T, c transport.Conn, envID string, o proto.PaneOpen) proto.PaneOpened {
	t.Helper()
	go func() { _ = c.Send(proto.KindOpen, envID, o) }()
	for {
		env := next(t, c, proto.KindOpened)
		if env.ID != envID {
			continue
		}
		var got proto.PaneOpened
		if err := json.Unmarshal(env.Body, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
}

func withTmux(s *Service, v string) {
	s.tmuxMu.Lock()
	s.tmuxV, s.tmuxAt = v, time.Now()
	s.tmuxMu.Unlock()
}

// TestOpenIsRefusedToAllButAPhone: a console, or any command on the
// socket, gets no pane's screen and starts no control client.
func TestOpenIsRefusedToAllButAPhone(t *testing.T) {
	s := listed(t, api)
	withTmux(s, "3.4")
	opens := countOpens(s)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientConsole})

	if got := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(api), Cols: 40, Rows: 20}); got.Code != proto.CodeRefused || got.Snapshot != nil {
		t.Fatalf("a console's open: %+v", got)
	}
	if n := opens.Load(); n != 0 {
		t.Fatalf("%d control clients started for a console", n)
	}
	for kind, body := range map[proto.Kind]any{
		proto.KindInput: proto.PaneInput{Data: []byte("ls")},
		proto.KindSize:  proto.PaneSize{Cols: 40, Rows: 20},
		proto.KindClose: proto.PaneClose{},
		proto.KindPing:  struct{}{},
	} {
		go func() { _ = c.Send(kind, "k-"+string(kind), body) }()
		env := next(t, c, proto.KindError)
		var e proto.Error
		if err := json.Unmarshal(env.Body, &e); err != nil {
			t.Fatal(err)
		}
		if env.ID != "k-"+string(kind) || e.Text != "pane streams go only to a phone" {
			t.Errorf("%s from a console: %q %+v", kind, env.ID, e)
		}
	}
}

// TestOpenFromAnAgentsPaneIsRefused: an agent that dials the socket and
// says it is the phone opens no pane.
func TestOpenFromAnAgentsPaneIsRefused(t *testing.T) {
	s := listed(t, api)
	withTmux(s, "3.4")
	s.PeerPane = func(pid int) string { return map[int]string{100: api.Pane}[pid] }
	opens := countOpens(s)
	c := helloOver(t, s, 100, proto.Hello{Client: proto.ClientPhone, Device: phone})

	if got := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(api), Cols: 40, Rows: 20}); got.Code != proto.CodeRefused {
		t.Fatalf("an open from an agent's pane: %+v", got)
	}
	if n := opens.Load(); n != 0 {
		t.Fatalf("%d control clients started for an agent", n)
	}
}

func TestOpenUnknownIDSaysNotListed(t *testing.T) {
	outside := sample.Session{Name: "outside", PID: 74, Start: 2}
	s := listed(t, api, outside)
	withTmux(s, "3.4")
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})

	notListed := sample.PhoneID(sample.Session{Pane: "%0", PID: 7})
	if got := openOver(t, c, "o1", proto.PaneOpen{ID: notListed, Cols: 40, Rows: 20}); got.Code != proto.CodeNotListed {
		t.Errorf("an id not listed: %+v", got)
	}
	if got := openOver(t, c, "o2", proto.PaneOpen{ID: sample.PhoneID(outside), Cols: 40, Rows: 20}); got.Code != proto.CodeNoTmux {
		t.Errorf("a session outside tmux: %+v", got)
	}
}

func TestOpenOnOldTmuxSaysTmux(t *testing.T) {
	s := listed(t, api)
	withTmux(s, "3.1")
	opens := countOpens(s)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})

	if got := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(api), Cols: 40, Rows: 20}); got.Code != proto.CodeTmux {
		t.Fatalf("an open on tmux 3.1: %+v", got)
	}
	if n := opens.Load(); n != 0 {
		t.Fatalf("%d control clients started on tmux 3.1", n)
	}
}

// TestOpenAnswersOnceWithTheSnapshot: the one reply to an open carries the
// pane's screen; output after it comes numbered on from the snapshot.
func TestOpenAnswersOnceWithTheSnapshot(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	x, pane := agentOn(t, tmux, server, api, "printf 'MARKER-api\\n'; exec cat")
	until(t, "the marker on the screen", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "MARKER-api") })
	s := listed(t, x)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})

	got := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(x), Cols: 40, Rows: 20})
	if got.Code != "" || got.Err != "" || got.Snapshot == nil {
		t.Fatalf("opened %+v", got)
	}
	if len(got.Stream) != 32 || strings.Trim(got.Stream, "0123456789abcdef") != "" {
		t.Errorf("stream id %q, want 32 hex", got.Stream)
	}
	if !strings.Contains(got.Snapshot.Text, "MARKER-api") {
		t.Errorf("the snapshot lacks the pane's marker: %q", got.Snapshot.Text)
	}

	tmux("send-keys", "-t", pane, "-l", "more")
	var text strings.Builder
	for want := got.Snapshot.Seq + 1; !strings.Contains(text.String(), "more"); {
		env, err := recv(t, c, "output")
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind == proto.KindOpened {
			t.Fatalf("a second opened: %s", env.Body)
		}
		if env.Kind != proto.KindOutput {
			continue
		}
		var out proto.PaneOutput
		if err := json.Unmarshal(env.Body, &out); err != nil {
			t.Fatal(err)
		}
		if out.Stream != got.Stream || out.Seq != want {
			t.Fatalf("output of stream %q seq %d, want %q seq %d", out.Stream, out.Seq, got.Stream, want)
		}
		want++
		text.Write(out.Data)
	}
}

// TestOpenPastTheCapIsRefused: a phone holds at most maxStreams panes at
// once, across its connections; each would start a tmux client.
func TestOpenPastTheCapIsRefused(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	first := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	second := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	open := proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}
	for i := range 8 {
		c := first
		if i%2 == 1 {
			c = second
		}
		if got := openOver(t, c, "o"+strconv.Itoa(i), open); got.Stream == "" {
			t.Fatalf("open %d of 8: %+v", i+1, got)
		}
	}

	got := openOver(t, second, "o9", open)
	if got.Code != proto.CodeFull || got.Stream != "" || !strings.Contains(got.Err, "8") {
		t.Errorf("the 9th open: %+v, want full with the limit", got)
	}
	if n := controlClients(tmux); n != 8 {
		t.Errorf("%d control clients run, want 8", n)
	}
}

// tmuxOn runs tmux commands on server and gives their output.
func tmuxOn(t *testing.T, server string) func(args ...string) string {
	return func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

// agentOn runs cmd in a session of x's name on server and gives x with
// that pane, and the pane as server knows it.
func agentOn(t *testing.T, tmux func(...string) string, server string, x sample.Session, cmd string) (sample.Session, string) {
	t.Helper()
	tmux("new-session", "-d", "-s", x.Name, "-x", "80", "-y", "24", cmd)
	pane := tmux("display-message", "-p", "-t", x.Name, "#{pane_id}")
	x.Pane = mux.OnServer(pane, server)
	return x, pane
}

var web = sample.Session{Name: "web", Pane: "%5", PID: 52, Start: 11}

// repliesOf reads c to its end, so a stream's output never stalls the
// connection, and gives its error and ended envelopes.
func repliesOf(c transport.Conn) <-chan proto.Envelope {
	replies := make(chan proto.Envelope, 64)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			if env.Kind == proto.KindError || env.Kind == proto.KindEnded {
				replies <- env
			}
		}
	}()
	return replies
}

// TestInputReachesOnlyItsStreamsPane: keys name their stream, and only that
// stream's pane gets them, whichever pane the phone shows.
func TestInputReachesOnlyItsStreamsPane(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	xw, w := agentOn(t, tmux, server, web, "exec cat")
	s := listed(t, xa, xw)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	streamA := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	streamB := openOver(t, c, "o2", proto.PaneOpen{ID: sample.PhoneID(xw), Cols: 40, Rows: 20}).Stream
	repliesOf(c)

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: streamA, Data: []byte("ls-a")})
	_ = c.Send(proto.KindInput, "i2", proto.PaneInput{Stream: streamB, Data: []byte("ls-b")})

	until(t, "ls-a in api", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "ls-a") })
	until(t, "ls-b in web", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", w), "ls-b") })
	if got := tmux("capture-pane", "-p", "-t", a); strings.Contains(got, "ls-b") {
		t.Errorf("api got web's keys: %q", got)
	}
	if got := tmux("capture-pane", "-p", "-t", w); strings.Contains(got, "ls-a") {
		t.Errorf("web got api's keys: %q", got)
	}
}

// errorText waits for the next reply, an error, and gives its id and text.
func errorText(t *testing.T, replies <-chan proto.Envelope) (string, string) {
	t.Helper()
	env := within(t, replies, "an error")
	if env.Kind != proto.KindError {
		t.Fatalf("%s, want an error: %s", env.Kind, env.Body)
	}
	var e proto.Error
	if err := json.Unmarshal(env.Body, &e); err != nil {
		t.Fatal(err)
	}
	return env.ID, e.Text
}

// TestInputOfAnotherConnectionIsRefused: a stream id is good only on the
// connection that opened it; another's, or one never opened, types nothing.
func TestInputOfAnotherConnectionIsRefused(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	xw, w := agentOn(t, tmux, server, web, "exec cat")
	s := listed(t, xa, xw)
	c1 := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	c2 := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	streamA := openOver(t, c1, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	streamB := openOver(t, c2, "o2", proto.PaneOpen{ID: sample.PhoneID(xw), Cols: 40, Rows: 20}).Stream
	errs1, errs2 := repliesOf(c1), repliesOf(c2)

	_ = c2.Send(proto.KindInput, "i1", proto.PaneInput{Stream: streamA, Data: []byte("evil")})
	if id, text := errorText(t, errs2); id != "i1" || text != "no such stream" {
		t.Errorf("another connection's stream: %q %q", id, text)
	}
	_ = c1.Send(proto.KindInput, "i2", proto.PaneInput{Stream: strings.Repeat("f", 32), Data: []byte("evil")})
	if id, text := errorText(t, errs1); id != "i2" || text != "no such stream" {
		t.Errorf("a stream never opened: %q %q", id, text)
	}

	_ = c1.Send(proto.KindInput, "i3", proto.PaneInput{Stream: streamA, Data: []byte("ok-a")})
	_ = c2.Send(proto.KindInput, "i4", proto.PaneInput{Stream: streamB, Data: []byte("ok-b")})
	until(t, "ok-a in api", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "ok-a") })
	until(t, "ok-b in web", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", w), "ok-b") })
	for _, p := range []string{a, w} {
		if got := tmux("capture-pane", "-p", "-t", p); strings.Contains(got, "evil") {
			t.Errorf("pane %s got refused keys: %q", p, got)
		}
	}
}

func TestInputPastTheCapIsRefused(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	errs := repliesOf(c)

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte(strings.Repeat("z", 5000))})
	if id, text := errorText(t, errs); id != "i1" || text != "input over 4096 bytes" {
		t.Errorf("5000 bytes: %q %q", id, text)
	}
	_ = c.Send(proto.KindInput, "i2", proto.PaneInput{Stream: stream, Data: []byte("ok")})
	until(t, "ok in api", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "ok") })
	if got := tmux("capture-pane", "-p", "-t", a); strings.Contains(got, "z") {
		t.Errorf("input past the cap was typed: %q", got)
	}
}

// TestInputSendsControlBytes: a byte is a key, C-c included.
func TestInputSendsControlBytes(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "trap 'echo STOPPED-BY-C-C' INT; echo TRAP-SET; sleep 30; exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)
	// A C-c before the trap ends the shell, and tmux closes its pane.
	until(t, "the trap is set", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "TRAP-SET") })

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("\x03")})
	until(t, "the sleep ended by C-c", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "STOPPED-BY-C-C") })
}

// TestPhoneKeysLeaveCopyMode: the desk left the pane in copy mode; the
// phone shows the live screen, so its keys reach the program, not the mode.
func TestPhoneKeysLeaveCopyMode(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	tmux("copy-mode", "-t", a)
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("x\r")})
	until(t, "x in the pane", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "x") })
	if got := tmux("display-message", "-p", "-t", a, "#{pane_in_mode}"); got != "0" {
		t.Errorf("pane_in_mode %s after the phone's keys, want 0", got)
	}
}

// fullInput is n bytes of fill with a UTF-8 character across byte 512 and an
// escape sequence right after it.
func fullInput(fill byte, n int) []byte {
	b := bytes.Repeat([]byte{fill}, n)
	copy(b[511:], "é\x1b[A")
	return b
}

// TestInputOfTheCapArrivesWhole: an input of MaxInput bytes is one key
// press for tmux, so two phones typing into one pane at once never split
// each other's escape sequence or character.
func TestInputOfTheCapArrivesWhole(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	file := filepath.Join(t.TempDir(), "typed")
	xa, _ := agentOn(t, tmux, server, api, "stty raw -echo; exec cat > '"+file+"'")
	s := listed(t, xa)
	c1 := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	c2 := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream1 := openOver(t, c1, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	stream2 := openOver(t, c2, "o2", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c1)
	repliesOf(c2)
	one, two := fullInput('a', proto.MaxInput), fullInput('b', proto.MaxInput)

	const rounds = 5
	for range rounds {
		go func() { _ = c1.Send(proto.KindInput, "", proto.PaneInput{Stream: stream1, Data: one}) }()
		go func() { _ = c2.Send(proto.KindInput, "", proto.PaneInput{Stream: stream2, Data: two}) }()
	}
	var got []byte
	until(t, "every input in the pane", func() bool {
		got, _ = os.ReadFile(file)
		return len(got) >= rounds*2*proto.MaxInput
	})
	if len(got) != rounds*2*proto.MaxInput {
		t.Fatalf("%d bytes typed, want %d", len(got), rounds*2*proto.MaxInput)
	}
	for i := 0; i < len(got); i += proto.MaxInput {
		if b := got[i : i+proto.MaxInput]; !bytes.Equal(b, one) && !bytes.Equal(b, two) {
			t.Fatalf("input at byte %d came split or changed: %q", i, b[500:530])
		}
	}
}

// TestAStalledPaneDoesNotStallTheConnection: keys a pane cannot take wait
// on their own stream; the connection reads on, and the stream ends at its
// deadline so the phone knows.
func TestAStalledPaneDoesNotStallTheConnection(t *testing.T) {
	serverA, serverW := tmuxtest.Server(t), tmuxtest.Server(t)
	tmuxA, tmuxW := tmuxOn(t, serverA), tmuxOn(t, serverW)
	xa, _ := agentOn(t, tmuxA, serverA, api, "exec cat")
	xw, w := agentOn(t, tmuxW, serverW, web, "exec cat")
	s := listed(t, xa, xw)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	streamA := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	streamB := openOver(t, c, "o2", proto.PaneOpen{ID: sample.PhoneID(xw), Cols: 40, Rows: 20}).Stream
	replies := repliesOf(c)

	// A control client's stdin and stdout belong to the server once it
	// attaches, so a stopped server, not a stopped client, stalls its keys.
	pid, err := strconv.Atoi(tmuxA("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	resume := func() { _ = syscall.Kill(pid, syscall.SIGCONT) }
	t.Cleanup(resume)

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: streamA, Data: []byte("stuck")})
	asked := time.Now()
	_ = c.Send(proto.KindInput, "i2", proto.PaneInput{Stream: strings.Repeat("f", 32), Data: []byte("x")})
	if id, text := errorText(t, replies); id != "i2" || text != "no such stream" {
		t.Errorf("an unknown stream behind a stalled one: %q %q", id, text)
	}
	if d := time.Since(asked); d > 500*time.Millisecond {
		t.Errorf("the connection answered after %v behind a stalled pane", d)
	}
	for range inputQueue + 1 {
		_ = c.Send(proto.KindInput, "full", proto.PaneInput{Stream: streamA, Data: []byte("more")})
	}
	if id, text := errorText(t, replies); id != "full" || text != "input queue full" {
		t.Errorf("input past a full queue: %q %q", id, text)
	}

	_ = c.Send(proto.KindInput, "i3", proto.PaneInput{Stream: streamB, Data: []byte("ok-b")})
	until(t, "ok-b in web", func() bool { return strings.Contains(tmuxW("capture-pane", "-p", "-t", w), "ok-b") })

	env := within(t, replies, "ended")
	var ended proto.PaneEnded
	if err := json.Unmarshal(env.Body, &ended); err != nil {
		t.Fatal(err)
	}
	if env.Kind != proto.KindEnded || ended.Stream != streamA || ended.Why != "stuck" {
		t.Fatalf("after the deadline: %s %+v", env.Kind, ended)
	}
	if d := time.Since(asked); d > 3*time.Second {
		t.Errorf("the stalled stream ended after %v", d)
	}
	resume()
	until(t, "the stalled control client gone", func() bool {
		return !strings.Contains(tmuxA("list-clients", "-F", "#{client_control_mode}"), "1")
	})
}

// openedWithin sends open on c and gives the opened that answers it, false
// when none comes within d.
func openedWithin(c transport.Conn, o proto.PaneOpen, d time.Duration) (proto.PaneOpened, bool) {
	got := make(chan proto.PaneOpened, 1)
	go func() {
		_ = c.Send(proto.KindOpen, "o", o)
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			var opened proto.PaneOpened
			if env.Kind == proto.KindOpened && json.Unmarshal(env.Body, &opened) == nil {
				got <- opened
				return
			}
		}
	}()
	select {
	case opened := <-got:
		return opened, true
	case <-time.After(d):
		return proto.PaneOpened{}, false
	}
}

// TestAStalledServerFailsTheOpenInTime: one tmux server stops answering
// while a stream of it gives its window back. An open on it fails in time,
// and a phone's open on another server waits for neither.
func TestAStalledServerFailsTheOpenInTime(t *testing.T) {
	serverA, serverW := tmuxtest.Server(t), tmuxtest.Server(t)
	tmuxA, tmuxW := tmuxOn(t, serverA), tmuxOn(t, serverW)
	xa, _ := agentOn(t, tmuxA, serverA, api, "exec cat")
	xw, _ := agentOn(t, tmuxW, serverW, web, "exec cat")
	s := listed(t, xa, xw)
	giving := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, giving, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	pid, err := strconv.Atoi(tmuxA("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
	_ = giving.Send(proto.KindClose, "c1", proto.PaneClose{Stream: stream})

	stalled := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	other := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	type answer struct {
		opened proto.PaneOpened
		ok     bool
	}
	onA, onW := make(chan answer, 1), make(chan answer, 1)
	go func() {
		opened, ok := openedWithin(stalled, proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}, 3*time.Second)
		onA <- answer{opened, ok}
	}()
	go func() {
		opened, ok := openedWithin(other, proto.PaneOpen{ID: sample.PhoneID(xw), Cols: 40, Rows: 20}, 3*time.Second)
		onW <- answer{opened, ok}
	}()
	if a := <-onA; !a.ok || a.opened.Err == "" || a.opened.Stream != "" {
		t.Errorf("an open on the stalled server: answered %v, %+v; want an Err within 3 s", a.ok, a.opened)
	}
	if w := <-onW; !w.ok || w.opened.Stream == "" || w.opened.Err != "" {
		t.Errorf("an open on another server: answered %v, %+v; want a stream within 3 s", w.ok, w.opened)
	}
}

// deskOn attaches a desk client of 200x50 to session on server.
func deskOn(t *testing.T, tmux func(...string) string, server, session string) {
	t.Helper()
	in := tmuxtest.Control(t, server, session)
	if _, err := io.WriteString(in, "refresh-client -C 200x50\n"); err != nil {
		t.Fatal(err)
	}
	until(t, "the desk size", func() bool {
		return tmux("display-message", "-p", "-t", session, "#{window_width}x#{window_height}") == "200x50"
	})
}

// controlClients counts the control clients on a tmux server.
func controlClients(tmux func(...string) string) int {
	return strings.Count(tmux("list-clients", "-F", "#{client_control_mode}"), "1")
}

// endedOf waits for the next reply, an ended, and gives it.
func endedOf(t *testing.T, replies <-chan proto.Envelope) proto.PaneEnded {
	t.Helper()
	env := within(t, replies, "ended")
	var ended proto.PaneEnded
	if err := json.Unmarshal(env.Body, &ended); err != nil {
		t.Fatal(err)
	}
	if env.Kind != proto.KindEnded {
		t.Fatalf("%s, want ended: %s", env.Kind, env.Body)
	}
	return ended
}

// quiet fails if a reply comes within d.
func quiet(t *testing.T, replies <-chan proto.Envelope, d time.Duration, what string) {
	t.Helper()
	select {
	case env := <-replies:
		t.Fatalf("%s: %s %s", what, env.Kind, env.Body)
	case <-time.After(d):
	}
}

func TestSizeResizesTheWindow(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)

	_ = c.Send(proto.KindSize, "s1", proto.PaneSize{Stream: stream, Cols: 50, Rows: 30})
	until(t, "the window at 50x30", func() bool {
		return tmux("display-message", "-p", "-t", a, "#{window_width}x#{window_height}") == "50x30"
	})
}

// TestCloseGivesTheSizeBack: the phone's close gives the desk its window
// and ends the stream's control client, with no ended: the phone knows.
func TestCloseGivesTheSizeBack(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	deskOn(t, tmux, server, xa.Name)
	desks := controlClients(tmux)
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	replies := repliesOf(c)
	size := func() string { return tmux("display-message", "-p", "-t", a, "#{window_width}x#{window_height}") }
	if got := size(); got != "40x20" {
		t.Fatalf("the open window is %s, want 40x20", got)
	}

	_ = c.Send(proto.KindClose, "c1", proto.PaneClose{Stream: stream})
	until(t, "the desk size back", func() bool { return size() == "200x50" })
	if got := tmux("show-options", "-wqv", "-t", a, "window-status-format"); strings.Contains(got, "on Pocket") {
		t.Errorf("window-status-format still %q", got)
	}
	until(t, "the stream's control client gone", func() bool { return controlClients(tmux) == desks })
	quiet(t, replies, 300*time.Millisecond, "a reply to the phone's own close")
	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("x")})
	if id, text := errorText(t, replies); id != "i1" || text != "no such stream" {
		t.Errorf("input to a closed stream: %q %q", id, text)
	}
}

// TestOneMissingSampleEndsNothing (the owner, D4): a sample can miss a
// session for a moment; only two in a row without it end its stream, and
// a sample that could not read tmux says nothing either way.
func TestOneMissingSampleEndsNothing(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	replies := repliesOf(c)
	sampled := func(snap sample.Snapshot) { s.publish(snap, func(state.Doc) {}) }
	with := sample.Snapshot{At: time.Now(), Sessions: []sample.Session{xa}}
	without := sample.Snapshot{At: time.Now()}
	unread := sample.Snapshot{At: time.Now(), Errors: []string{"tmux: no server"}}

	sampled(without)
	sampled(with)
	sampled(without)
	sampled(unread)
	quiet(t, replies, 300*time.Millisecond, "a stream ended without two samples in a row")

	sampled(without)
	if got := endedOf(t, replies); got.Stream != stream || got.Why != "gone" {
		t.Errorf("after two samples without api: %+v", got)
	}
}

// TestAnEndedPaneSaysEnded: tmux says the pane is gone while its session
// lives on; the phone hears it and the desk gets its window back.
func TestAnEndedPaneSaysEnded(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	tmux("split-window", "-t", a, "exec cat")
	deskOn(t, tmux, server, xa.Name)
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	replies := repliesOf(c)

	tmux("kill-pane", "-t", a)
	killed := time.Now()
	if got := endedOf(t, replies); got.Stream != stream || got.Why != "gone" {
		t.Errorf("after kill-pane: %+v", got)
	}
	if d := time.Since(killed); d > 3*time.Second {
		t.Errorf("ended %v after kill-pane", d)
	}
	until(t, "the desk size back", func() bool {
		return tmux("display-message", "-p", "-t", xa.Name, "#{window_width}x#{window_height}") == "200x50"
	})
}

// TestTheLastSizeWins: a size that waits behind a slow one never lands
// after a newer one.
func TestTheLastSizeWins(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	var calls atomic.Int32
	s.resizeWindow = func(ctx context.Context, c *panestream.Ctl, pane string, cols, rows int) error {
		if calls.Add(1) == 1 {
			time.Sleep(500 * time.Millisecond)
		}
		return s.sizer.Resize(ctx, c, pane, cols, rows)
	}
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)

	for i, cols := range []int{50, 60, 70} {
		if i > 0 {
			time.Sleep(2 * sizeWait)
		}
		_ = c.Send(proto.KindSize, "", proto.PaneSize{Stream: stream, Cols: cols, Rows: 30})
	}
	time.Sleep(time.Second)
	if got := tmux("display-message", "-p", "-t", a, "#{window_width}x#{window_height}"); got != "70x30" {
		t.Errorf("after three sizes the window is %s, want the last, 70x30", got)
	}
}

// TestAPhoneThatStopsReadingStallsNoSample: the sample loop only decides
// that a stream ends; a phone that reads nothing more cannot hold it, and
// its stream still gives the window back.
func TestAPhoneThatStopsReadingStallsNoSample(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20})

	for i := range 3 {
		done := make(chan struct{})
		go func() {
			s.publish(sample.Snapshot{At: time.Now()}, func(state.Doc) {})
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("sample %d waited for a phone that reads nothing", i+1)
		}
	}
	until(t, "the stream's control client gone", func() bool { return controlClients(tmux) == 0 })
}

// fakeTimers runs the service's afterFuncs only when a test moves it on.
type fakeTimers struct {
	mu      sync.Mutex
	elapsed time.Duration
	timers  []*fakeTimer
}

type fakeTimer struct {
	d, at      time.Duration
	f          func()
	done, stop bool
}

func timersOf(s *Service) *fakeTimers {
	k := &fakeTimers{}
	s.afterFunc = k.afterFunc
	return k
}

func (k *fakeTimers) afterFunc(d time.Duration, f func()) func() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	t := &fakeTimer{d: d, at: k.elapsed + d, f: f}
	k.timers = append(k.timers, t)
	return func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		was := !t.done && !t.stop
		t.stop = true
		return was
	}
}

// pending counts the timers still to fire.
func (k *fakeTimers) pending() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	n := 0
	for _, t := range k.timers {
		if !t.done && !t.stop {
			n++
		}
	}
	return n
}

// lastOf is the callback of the newest timer of d, stopped or not: a timer
// that fired and waits for a lock runs it late.
func (k *fakeTimers) lastOf(d time.Duration) func() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for i := len(k.timers) - 1; i >= 0; i-- {
		if k.timers[i].d == d {
			return k.timers[i].f
		}
	}
	return nil
}

// advance moves the clock on by d and runs each timer due by then.
func (k *fakeTimers) advance(d time.Duration) {
	k.mu.Lock()
	k.elapsed += d
	var due []func()
	for _, t := range k.timers {
		if !t.done && !t.stop && t.at <= k.elapsed {
			t.done = true
			due = append(due, t.f)
		}
	}
	k.mu.Unlock()
	for _, f := range due {
		f()
	}
}

// parked tells whether stream waits for its phone with no connection.
func parked(s *Service, stream string) bool {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	st, ok := s.streams[stream]
	return ok && st.cl == nil
}

// outputs reads c's output envelopes of stream until text holds want, and
// gives the seqs it read and their text.
func outputs(t *testing.T, c transport.Conn, stream, want string) ([]uint64, string) {
	t.Helper()
	var seqs []uint64
	var text strings.Builder
	for !strings.Contains(text.String(), want) {
		env, err := recv(t, c, "output")
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if env.Kind != proto.KindOutput {
			continue
		}
		var out proto.PaneOutput
		if err := json.Unmarshal(env.Body, &out); err != nil {
			t.Fatal(err)
		}
		if out.Stream != stream {
			t.Fatalf("output of stream %q, want %q", out.Stream, stream)
		}
		seqs = append(seqs, out.Seq)
		text.Write(out.Data)
	}
	return seqs, text.String()
}

// TestResumeOfAnotherDeviceIsRefused: a parked stream is its own phone's;
// another paired device that names it gets a fresh screen of its own, and
// the stream still waits for the phone that opened it.
func TestResumeOfAnotherDeviceIsRefused(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	timersOf(s)
	id := sample.PhoneID(xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	a := openOver(t, c, "o1", proto.PaneOpen{ID: id, Cols: 40, Rows: 20}).Stream
	c.Close()
	until(t, "A parked", func() bool { return parked(s, a) })

	other := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: "abcdef012345"})
	got := openOver(t, other, "o2", proto.PaneOpen{ID: id, Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: a, Seq: 0}})
	if got.Resumed || got.Stream == a || got.Snapshot == nil {
		t.Fatalf("another device's resume of A: %+v", got)
	}
	if !parked(s, a) {
		t.Fatal("A no longer waits for the phone that opened it")
	}

	again := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	if got := openOver(t, again, "o3", proto.PaneOpen{ID: id, Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: a, Seq: 0}}); !got.Resumed || got.Stream != a {
		t.Fatalf("the phone's own resume of A: %+v", got)
	}
}

// missed is what stream's ring holds after seq, under its locks.
func missed(s *Service, stream string, seq uint64) (string, bool) {
	s.streamMu.Lock()
	st := s.streams[stream]
	s.streamMu.Unlock()
	if st == nil {
		return "", false
	}
	st.sendMu.Lock()
	defer st.sendMu.Unlock()
	chunks, ok := st.ring.Since(seq)
	var text strings.Builder
	for _, ch := range chunks {
		text.Write(ch.Data)
	}
	return text.String(), ok
}

// TestResumeReplaysWhatWasMissed: a phone back within the grace gets the
// output it missed, numbered on from where it stopped, then the live one.
func TestResumeReplaysWhatWasMissed(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	timersOf(s)
	id := sample.PhoneID(xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: id, Cols: 40, Rows: 20}).Stream
	var last uint64
	for i := 1; last < 5; i++ {
		word := "seen-" + strconv.Itoa(i)
		tmux("send-keys", "-t", a, "-l", word+"\n")
		seqs, _ := outputs(t, c, stream, word)
		last = seqs[len(seqs)-1]
	}
	c.Close()
	until(t, "the stream parked", func() bool { return parked(s, stream) })

	tmux("send-keys", "-t", a, "-l", "missed-1\n")
	tmux("send-keys", "-t", a, "-l", "missed-2\n")
	until(t, "both in the ring", func() bool {
		text, _ := missed(s, stream, last)
		return strings.Count(text, "missed-2") == 2 // the echo and cat's copy
	})

	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	got := openOver(t, back, "o2", proto.PaneOpen{ID: id, Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream, Seq: last}})
	if !got.Resumed || got.Stream != stream || got.Snapshot != nil || got.Code != "" || got.Err != "" {
		t.Fatalf("the resume: %+v", got)
	}
	seqs, text := outputs(t, back, stream, "missed-2")
	for i, seq := range seqs {
		if seq != last+1+uint64(i) {
			t.Fatalf("seqs after %d: %v", last, seqs)
		}
	}
	if i := strings.Index(text, "missed-1"); i < 0 || i > strings.Index(text, "missed-2") {
		t.Errorf("the missed output out of order: %q", text)
	}
	tmux("send-keys", "-t", a, "-l", "live\n")
	outputs(t, back, stream, "live")
}

// TestResumeTooOldGetsASnapshot: a phone whose place has left the ring gets
// the screen again, never a gap.
func TestResumeTooOldGetsASnapshot(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "read x; yes 0123456789abcdef | head -c 1500000; exec cat")
	s := listed(t, xa)
	timersOf(s)
	id := sample.PhoneID(xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: id, Cols: 40, Rows: 20}).Stream
	c.Close()
	until(t, "the stream parked", func() bool { return parked(s, stream) })

	tmux("send-keys", "-t", a, "Enter")
	until(t, "the first output out of the ring", func() bool {
		_, ok := missed(s, stream, 0)
		return !ok
	})

	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	got := openOver(t, back, "o2", proto.PaneOpen{ID: id, Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream, Seq: 0}})
	if got.Resumed || got.Snapshot == nil || got.Stream == "" {
		t.Fatalf("a resume before the ring: %+v", got)
	}
}

// TestASilentPhoneIsDropped: a phone with a stream that says nothing for
// PaneSilence has lost its link; the service closes the connection.
func TestASilentPhoneIsDropped(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	clock := timersOf(s)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	until(t, "the silence timer", func() bool { return clock.pending() == 1 })

	clock.advance(proto.PaneSilence - time.Second)
	if parked(s, stream) {
		t.Fatal("the link dropped before PaneSilence")
	}
	clock.advance(time.Second)
	for {
		env, err := recv(t, c, "the connection's end")
		if err != nil {
			break
		}
		if env.Kind == proto.KindEnded {
			t.Fatalf("a silent phone's stream ended: %s", env.Body)
		}
	}
	until(t, "the stream parked", func() bool { return parked(s, stream) })
}

// TestTheWindowIsBackWithin30sOfADrop (the owner's ruling): PaneSilence
// after the phone's last ping its link counts as dropped, and PaneGrace
// later the desk has its window back and the stream is gone.
func TestTheWindowIsBackWithin30sOfADrop(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	deskOn(t, tmux, server, xa.Name)
	desks := controlClients(tmux)
	s := listed(t, xa)
	clock := timersOf(s)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	size := func() string { return tmux("display-message", "-p", "-t", xa.Name, "#{window_width}x#{window_height}") }
	if got := size(); got != "40x20" {
		t.Fatalf("the open window is %s, want 40x20", got)
	}

	go func() { _ = c.Send(proto.KindPing, "p1", struct{}{}) }()
	if env := next(t, c, proto.KindPong); env.ID != "p1" {
		t.Fatalf("pong for %q, want p1", env.ID)
	}
	go func() {
		for {
			if _, err := c.Recv(); err != nil {
				return
			}
		}
	}()
	until(t, "the silence timer after the ping", func() bool { return clock.pending() == 1 })

	clock.advance(proto.PaneSilence)
	until(t, "the stream parked at t+15 s", func() bool { return parked(s, stream) && clock.pending() == 1 })
	if got := size(); got != "40x20" {
		t.Errorf("a parked stream's window is %s, want the phone's 40x20", got)
	}

	clock.advance(proto.PaneGrace)
	until(t, "the desk size back at t+30 s", func() bool { return size() == "200x50" })
	until(t, "the stream's control client gone", func() bool { return controlClients(tmux) == desks })
	s.streamMu.Lock()
	_, open := s.streams[stream]
	s.streamMu.Unlock()
	if open {
		t.Error("the stream is still open after its grace")
	}
}

// parkedWithOutput opens xa's pane, reads it to seq 1 or later, drops the
// link and has the pane print each of words while the stream is parked.
// It gives the stream, the seq the phone stopped at, and the text missed.
func parkedWithOutput(t *testing.T, s *Service, tmux func(...string) string, xa sample.Session, a string, words ...string) (string, uint64) {
	t.Helper()
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	tmux("send-keys", "-t", a, "-l", "seen\n")
	seqs, _ := outputs(t, c, stream, "seen")
	last := seqs[len(seqs)-1]
	c.Close()
	until(t, "the stream parked", func() bool { return parked(s, stream) })
	for _, w := range words {
		tmux("send-keys", "-t", a, "-l", w+"\n")
		until(t, w+" in the ring", func() bool {
			text, _ := missed(s, stream, last)
			return strings.Count(text, w) == 2 // the echo and cat's copy
		})
	}
	return stream, last
}

// TestAPhoneThatStallsInTheReplayGivesTheWindowBack: a link that dies
// while the missed output goes out is dropped at the send's deadline, and
// the stream parks as for any drop, so the desk has its window back within
// 30 s of the stall.
func TestAPhoneThatStallsInTheReplayGivesTheWindowBack(t *testing.T) {
	if sendWait+proto.PaneGrace > 30*time.Second {
		t.Fatalf("sendWait %v and PaneGrace %v pass 30 s", sendWait, proto.PaneGrace)
	}
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	deskOn(t, tmux, server, xa.Name)
	s := listed(t, xa)
	clock := timersOf(s)
	stream, last := parkedWithOutput(t, s, tmux, xa, a, "missed")
	size := func() string { return tmux("display-message", "-p", "-t", xa.Name, "#{window_width}x#{window_height}") }

	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	if got := openOver(t, back, "o2", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream, Seq: last}}); !got.Resumed {
		t.Fatalf("the resume: %+v", got)
	}
	until(t, "the replay waiting on the phone", func() bool { return clock.pending() == 1 })
	clock.advance(sendWait)
	until(t, "the stream parked again", func() bool { return parked(s, stream) })
	if got := size(); got != "40x20" {
		t.Fatalf("the parked window is %s, want the phone's 40x20", got)
	}
	clock.advance(proto.PaneGrace)
	until(t, "the desk size back", func() bool { return size() == "200x50" })
}

// TestAnEndWaitsForTheReplay: the phone hears that a stream ended only
// after the output it missed, never between its chunks.
func TestAnEndWaitsForTheReplay(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	tmux("split-window", "-t", a, "exec cat")
	s := listed(t, xa)
	timersOf(s)
	words := []string{"m1", "m2", "m3", "m4", "m5"}
	stream, last := parkedWithOutput(t, s, tmux, xa, a, words...)
	_, ring := missed(s, stream, last)
	if !ring {
		t.Fatal("the ring lost the missed output")
	}

	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	go func() {
		_ = back.Send(proto.KindOpen, "o2", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream, Seq: last}})
	}()
	next(t, back, proto.KindOpened)
	tmux("kill-pane", "-t", a)
	time.Sleep(300 * time.Millisecond) // the end waits while the replay is stuck on its first chunk

	var text strings.Builder
	for {
		env, err := recv(t, back, "ended")
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind == proto.KindEnded {
			break
		}
		if env.Kind != proto.KindOutput {
			continue
		}
		var out proto.PaneOutput
		if err := json.Unmarshal(env.Body, &out); err != nil {
			t.Fatal(err)
		}
		text.Write(out.Data)
	}
	if !strings.Contains(text.String(), "m5") {
		t.Errorf("ended came before the replay's end: %q", text.String())
	}
}

// TestALateGraceEndsNoNewPark: a grace timer that fired before a resume and
// runs late ends nothing; the stream parked since has a grace of its own.
func TestALateGraceEndsNoNewPark(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	clock := timersOf(s)
	id := sample.PhoneID(xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: id, Cols: 40, Rows: 20}).Stream
	c.Close()
	until(t, "the stream parked", func() bool { return parked(s, stream) })
	late := clock.lastOf(proto.PaneGrace)

	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	if got := openOver(t, back, "o2", proto.PaneOpen{ID: id, Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream, Seq: 0}}); !got.Resumed {
		t.Fatalf("the resume: %+v", got)
	}
	back.Close()
	until(t, "the stream parked again", func() bool { return parked(s, stream) })

	late()
	if !parked(s, stream) {
		t.Fatal("the first park's grace ended the second park")
	}
}

// streamIn gives s's stream of id.
func streamIn(t *testing.T, s *Service, id string) *paneStream {
	t.Helper()
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	st, ok := s.streams[id]
	if !ok {
		t.Fatalf("no stream %q", id)
	}
	return st
}

// resetOf reads c from now on and gives the first output of stream that
// carries a fresh screen, within d; it reads on to c's end after it.
func resetOf(t *testing.T, c transport.Conn, stream string, d time.Duration) proto.PaneSnapshot {
	t.Helper()
	resets := make(chan proto.PaneSnapshot, 1)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			var out proto.PaneOutput
			if env.Kind != proto.KindOutput || json.Unmarshal(env.Body, &out) != nil || out.Stream != stream || out.Reset == nil {
				continue
			}
			select {
			case resets <- *out.Reset:
			default:
			}
		}
	}()
	select {
	case snap := <-resets:
		return snap
	case <-time.After(d):
		t.Fatalf("no reset of stream %q in %v", stream, d)
		return proto.PaneSnapshot{}
	}
}

// flood is a shell line that writes 20 MB to its pane in the background.
const flood = "yes | head -c 20000000 &"

// TestAPausedPaneSendsAReset: a phone that falls behind its pane gets a
// fresh, capped screen once it reads again, and the computer keeps no
// backlog of the output for it meanwhile.
func TestAPausedPaneSendsAReset(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec sh")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	st := streamIn(t, s, stream)

	tmux("send-keys", "-t", a, flood, "Enter")
	most := 0
	for stalled := time.Now(); time.Since(stalled) < 3*time.Second; time.Sleep(5 * time.Millisecond) {
		most = max(most, st.pending())
	}
	if most >= 2<<20 {
		t.Errorf("the stream held %d bytes for a phone that reads nothing", most)
	}

	snap := resetOf(t, c, stream, 2*time.Second)
	if lines := strings.Count(snap.Text, "\n"); lines > proto.SnapshotLines+snap.Rows {
		t.Errorf("the reset carried %d lines, past %d of history and %d rows", lines, proto.SnapshotLines, snap.Rows)
	}
}

// TestRunDoesNotWaitBehindAStalledPhone: keys of a phone that reads
// nothing still reach its pane, and it gets a fresh screen once it reads.
func TestRunDoesNotWaitBehindAStalledPhone(t *testing.T) {
	typed := filepath.Join(t.TempDir(), "typed")
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec sh")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	st := streamIn(t, s, stream)

	tmux("send-keys", "-t", a, flood+" exec cat > "+typed, "Enter")
	stalled := time.Now()
	until(t, "the phone behind", func() bool { return st.pending() > 0 })
	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("typed\r")})
	asked := time.Now()
	until(t, "the keys in the pane", func() bool {
		b, _ := os.ReadFile(typed) //nolint:gosec // the test's own file
		return strings.Contains(string(b), "typed")
	})
	if d := time.Since(asked); d > time.Second {
		t.Errorf("the keys landed after %v behind a phone that reads nothing", d)
	}

	time.Sleep(3*time.Second - time.Since(stalled))
	resetOf(t, c, stream, 2*time.Second)
}

// TestAClosedPaneOnAStalledServerKeepsTheLink: a close waits for no
// stalled tmux, so the same link answers its next ping at once.
func TestAClosedPaneOnAStalledServerKeepsTheLink(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, _ := agentOn(t, tmux, server, api, "exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	pid, err := strconv.Atoi(tmux("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
	pong := make(chan struct{})
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			if env.Kind == proto.KindPong && env.ID == "p1" {
				close(pong)
				return
			}
		}
	}()
	go func() {
		_ = c.Send(proto.KindClose, "c1", proto.PaneClose{Stream: stream})
		_ = c.Send(proto.KindPing, "p1", struct{}{})
	}()
	select {
	case <-pong:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("no pong within 500 ms of a close on a stalled server")
	}
}
