package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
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

func TestOpenUnknownIDSaysGone(t *testing.T) {
	outside := sample.Session{Name: "outside", PID: 74, Start: 2}
	s := listed(t, api, outside)
	withTmux(s, "3.4")
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})

	notListed := sample.PhoneID(sample.Session{Pane: "%0", PID: 7})
	if got := openOver(t, c, "o1", proto.PaneOpen{ID: notListed, Cols: 40, Rows: 20}); got.Code != proto.CodeGone {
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
	xa, a := agentOn(t, tmux, server, api, "trap 'echo STOPPED-BY-C-C' INT; sleep 30; exec cat")
	s := listed(t, xa)
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("\x03")})
	until(t, "the sleep ended by C-c", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "STOPPED-BY-C-C") })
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
