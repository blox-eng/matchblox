package service

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
)

// countedConn counts the snapshots a link reads.
type countedConn struct {
	transport.Conn
	snapshots *atomic.Int64
}

func (c countedConn) Recv() (proto.Envelope, error) {
	env, err := c.Conn.Recv()
	if err == nil && env.Kind == proto.KindSnapshot {
		c.snapshots.Add(1)
	}
	return env, err
}

// TestTwoMachinesThatListEachOtherRestWhenIdle: desk lists laptop and
// laptop lists desk, each service linking the other. With nothing
// changing on either machine, the links carry a few snapshots, not a
// state echoed back and forth forever.
func TestTwoMachinesThatListEachOtherRestWhenIdle(t *testing.T) {
	desk, laptop := newTest(t, time.Hour), newTest(t, time.Hour)
	desk.Host, laptop.Host = "desk", "laptop"
	var read [2]atomic.Int64
	ctxs := map[string]context.Context{}
	bothRun := make(chan struct{})
	link := func(from, to *Service, n int) {
		from.HostsPath = filepath.Join(t.TempDir(), "hosts")
		if err := os.WriteFile(from.HostsPath, []byte(to.Host+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		from.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
			if host != to.Host {
				t.Errorf("%s dialed %q", from.Host, host)
			}
			select {
			case <-bothRun:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			a, b := net.Pipe()
			go to.Handle(ctxs[to.Host], transport.NewConn(b)) //nolint:errcheck // ends with the test
			return countedConn{transport.NewConn(a), &read[n]}, nil
		}
	}
	link(desk, laptop, 0)
	link(laptop, desk, 1)
	ctxs["desk"] = run(t, desk)
	ctxs["laptop"] = run(t, laptop)
	close(bothRun)
	for _, s := range []*Service{desk, laptop} {
		eventually(t, s.Host+" links the other", func() bool {
			st := s.hostsState().Hosts
			return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
		})
	}
	time.Sleep(200 * time.Millisecond) // the first states settle
	before := [2]int64{read[0].Load(), read[1].Load()}
	time.Sleep(time.Second)
	for i, name := range []string{"desk", "laptop"} {
		if got := read[i].Load() - before[i]; got > 2 {
			t.Errorf("%s read %d snapshots in an idle second", name, got)
		}
	}
	for _, s := range []*Service{desk, laptop} {
		st, ok := s.phoneStateFor(phoneReads{}, nil, "")
		var rows []string
		for _, r := range st.Sessions {
			rows = append(rows, r.Host+" "+r.Pane)
		}
		if !ok || len(rows) != 2 || rows[0] == rows[1] {
			t.Errorf("%s lists %q, want each machine's one session once", s.Host, rows)
		}
	}
}
