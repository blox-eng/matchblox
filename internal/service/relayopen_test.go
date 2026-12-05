package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// slowRemote is build-box's service, listing x, that answers each open
// only once gate is closed.
func slowRemote(ctx context.Context, c transport.Conn, x sample.Session, gate <-chan struct{}) {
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
	n := 0
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		if env.Kind != proto.KindOpen {
			continue
		}
		n++
		go func(id string, stream string) {
			select {
			case <-gate:
			case <-ctx.Done():
				return
			}
			_ = c.Send(proto.KindOpened, id, proto.PaneOpened{Stream: stream, Snapshot: &proto.PaneSnapshot{Seq: 1, Text: "flint"}})
		}(env.ID, fmt.Sprintf("box-%d", n))
	}
}

// A phone whose relayed opens wait on a slow host still gets its pongs,
// and the opens still hold the phone's stream cap.
func TestASlowRelayedOpenHoldsUpNoPing(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go slowRemote(ctx, transport.NewConn(b), x, gate)
		return transport.NewConn(a), nil
	}
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	timersOf(desk)
	c := helloOver(t, desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	listedOver(t, c, "build-box", sample.PhoneID(x))
	got := make(chan proto.Envelope, 64)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				close(got)
				return
			}
			got <- env
		}
	}()

	opens := maxStreams + 2
	go func() { // the desk reads each send before the next goes
		for i := range opens {
			_ = c.Send(proto.KindOpen, fmt.Sprintf("o%d", i), proto.PaneOpen{ID: sample.PhoneID(x), Host: "build-box", Cols: 40, Rows: 20})
		}
		_ = c.Send(proto.KindPing, "p1", struct{}{})
	}()
	pongBy := time.After(time.Second)
	opened := map[string]proto.PaneOpened{}
	for ponged := false; !ponged; {
		select {
		case env := <-got:
			switch env.Kind {
			case proto.KindPong:
				ponged = true
			case proto.KindOpened:
				var o proto.PaneOpened
				_ = json.Unmarshal(env.Body, &o)
				opened[env.ID] = o
			}
		case <-pongBy:
			t.Fatalf("no pong in 1s while the host held its opens")
		}
	}

	close(gate)
	deadline := time.After(waitLimit)
	for len(opened) < opens {
		select {
		case env, ok := <-got:
			if !ok {
				t.Fatal("the phone's link closed")
			}
			if env.Kind == proto.KindOpened {
				var o proto.PaneOpened
				_ = json.Unmarshal(env.Body, &o)
				opened[env.ID] = o
			}
		case <-deadline:
			t.Fatalf("%d of %d opens answered in %v", len(opened), opens, waitLimit)
		}
	}
	streams, full := 0, 0
	for _, o := range opened {
		switch {
		case o.Stream != "":
			streams++
		case o.Code == proto.CodeFull:
			full++
		}
	}
	if streams != maxStreams || full != opens-maxStreams {
		t.Fatalf("%d streams and %d full of %d opens, want %d and %d: %+v", streams, full, opens, maxStreams, opens-maxStreams, opened)
	}
}
