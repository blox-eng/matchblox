package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// lostRig is a desk linked to a build-box that lists x and opens any of
// its panes for the desk's phone; a test drops the link and says how the
// next dials fare.
type lostRig struct {
	desk    *Service
	timers  *fakeTimers
	phone   transport.Conn
	stream  string
	mu      sync.Mutex
	links   []transport.Conn
	dialErr atomic.Pointer[error]
}

func newLostRig(t *testing.T) *lostRig {
	t.Helper()
	r := &lostRig{}
	x := flint()
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		if err := r.dialErr.Load(); err != nil {
			return nil, *err
		}
		a, b := net.Pipe()
		box := transport.NewConn(b)
		r.mu.Lock()
		r.links = append(r.links, box)
		r.mu.Unlock()
		go streamingRemote(ctx, box, x)
		return transport.NewConn(a), nil
	}
	r.desk = desk
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	// The links' own timers: the phone's silence runs as long as a grace.
	r.timers = &fakeTimers{}
	l := desk.hostLinks()
	l.mu.Lock()
	l.afterFunc = r.timers.afterFunc
	l.mu.Unlock()
	r.phone = helloOver(t, desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	listedOver(t, r.phone, "build-box", sample.PhoneID(x))
	got := openOver(t, r.phone, "o1", proto.PaneOpen{ID: sample.PhoneID(x), Host: "build-box", Cols: 40, Rows: 20})
	if got.Stream == "" {
		t.Fatalf("the relayed open: %+v", got)
	}
	r.stream = got.Stream
	return r
}

// lose ends the live link; each next dial fails with err.
func (r *lostRig) lose(t *testing.T, err error) {
	t.Helper()
	r.dialErr.Store(&err)
	r.mu.Lock()
	r.links[len(r.links)-1].Close()
	r.mu.Unlock()
	eventually(t, "build-box lost", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status != linkLive
	})
}

// relayedOf counts the phone's relayed streams the desk keeps: each counts
// toward its cap.
func (r *lostRig) relayedOf() int {
	r.desk.streamMu.Lock()
	defer r.desk.streamMu.Unlock()
	return r.desk.streamsOfLocked(phone)
}

// ended reads the phone's link until the desk ends the stream.
func (r *lostRig) ended(t *testing.T) proto.PaneEnded {
	t.Helper()
	for {
		env := next(t, r.phone, proto.KindEnded)
		var e proto.PaneEnded
		if json.Unmarshal(env.Body, &e) == nil && e.Stream == r.stream {
			return e
		}
	}
}

// streamingRemote is build-box's service as a desk's link sees it: it
// lists x and opens, or resumes, a stream of any pane.
func streamingRemote(ctx context.Context, c transport.Conn, x sample.Session) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "build-box"}) != nil {
		return
	}
	if _, err := c.Recv(); err != nil {
		return
	}
	var d state.Doc
	d.At, d.Sessions = time.Now(), []sample.Session{x}
	if c.Send(proto.KindSnapshot, "", proto.State{Doc: d}) != nil {
		return
	}
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		if env.Kind != proto.KindOpen {
			continue
		}
		var o proto.PaneOpen
		_ = json.Unmarshal(env.Body, &o)
		if o.Resume != nil {
			_ = c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Stream: o.Resume.Stream, Resumed: true})
			continue
		}
		_ = c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Stream: "box-1", Snapshot: &proto.PaneSnapshot{Seq: 1, Cols: o.Cols, Rows: o.Rows, Text: "flint"}})
	}
}

// A host taken out of the hosts file ends each phone stream on it, and
// says so.
func TestARemovedHostEndsItsStreams(t *testing.T) {
	r := newLostRig(t)
	if err := os.WriteFile(r.desk.HostsPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if e := r.ended(t); e.Why != "build-box is not in this desk's hosts" {
		t.Fatalf("the stream of a removed host ended with %+v", e)
	}
	if n := r.relayedOf(); n != 0 {
		t.Fatalf("the ended stream still counts: %d", n)
	}
}

// A host that becomes blocked ends each phone stream on it with the
// link's why.
func TestABlockedHostEndsItsStreams(t *testing.T) {
	r := newLostRig(t)
	r.lose(t, remote.ErrHostKeyChanged)
	var why string
	eventually(t, "build-box blocked", func() bool {
		st := r.desk.hostsState().Hosts
		why = st[0].Why
		return st[0].Status == linkBlocked
	})
	if e := r.ended(t); e.Why != "build-box is not reachable: "+why || why == "" {
		t.Fatalf("the stream of a blocked host ended with %+v, the link says %q", e, why)
	}
	if n := r.relayedOf(); n != 0 {
		t.Fatalf("the ended stream still counts: %d", n)
	}
}

// A lost link that does not come back within the grace ends each phone
// stream on it with the link's why; one that comes back keeps them.
func TestALostLinkEndsItsStreamsAfterTheGrace(t *testing.T) {
	r := newLostRig(t)
	r.lose(t, errors.New("ssh: connect to host build-box port 22: Connection refused"))
	eventually(t, "the redial failed", func() bool {
		return r.desk.hostsState().Hosts[0].Why == "ssh is refused there"
	})
	if n := r.relayedOf(); n != 1 {
		t.Fatalf("a lost link ended its stream before the grace: %d kept", n)
	}
	grace := r.timers.lastOf(proto.PaneGrace)
	if grace == nil {
		t.Fatal("no grace for the lost link's streams")
	}
	grace()
	if e := r.ended(t); e.Why != "build-box is not reachable: ssh is refused there" {
		t.Fatalf("the stream of a lost link ended with %+v", e)
	}
	if n := r.relayedOf(); n != 0 {
		t.Fatalf("the ended stream still counts: %d", n)
	}
}

func TestALinkBackWithinTheGraceKeepsItsStreams(t *testing.T) {
	r := newLostRig(t)
	r.lose(t, errors.New("ssh: connect to host build-box port 22: Connection refused"))
	grace := r.timers.lastOf(proto.PaneGrace)
	if grace == nil {
		t.Fatal("no grace for the lost link's streams")
	}
	r.dialErr.Store(nil)
	r.desk.hostLinks().Redial("build-box")
	eventually(t, "build-box back", func() bool {
		return r.desk.hostsState().Hosts[0].Status == linkLive
	})
	grace() // a grace that fired as the link came back
	time.Sleep(50 * time.Millisecond)
	if n := r.relayedOf(); n != 1 {
		t.Fatalf("a link back within the grace kept %d streams, want 1", n)
	}
}
