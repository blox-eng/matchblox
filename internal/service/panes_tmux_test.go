package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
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
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "printf 'MARKER-api\\n'; exec cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	until(t, "the marker on the screen", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "MARKER-api") })
	x := api
	x.Pane = mux.OnServer(pane, server)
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
