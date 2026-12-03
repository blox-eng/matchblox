package service

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/transport"
)

// relayPair is a desk whose hosts file names build-box, and build-box's
// own service, joined by a pipe as ssh joins them. The desk's link to
// build-box is live when it returns.
func relayPair(t *testing.T) (desk, box *Service, ctx context.Context) {
	t.Helper()
	box, _ = holdsTest(t, flint())
	box.Host = "build-box"
	box.Capture = func([]string) map[string]string { return map[string]string{"%3": idleScreen} }
	box.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{flint()}} }
	boxCtx := run(t, box)

	desk = newTest(t, time.Hour)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(_ context.Context, host string) (transport.Conn, error) {
		if host != "build-box" {
			t.Errorf("dialed %q", host)
		}
		a, b := net.Pipe()
		go box.Handle(boxCtx, transport.NewConn(b)) //nolint:errcheck // ends with the test
		return transport.NewConn(a), nil
	}
	ctx = run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "live"
	})
	return desk, box, ctx
}

func TestAnActForAnUnknownHostIsRefused(t *testing.T) {
	d := &dialer{dial: func(string, int) (transport.Conn, error) {
		return nil, errors.New("ssh: connect to host ci-1 port 22: Connection refused")
	}}
	s := newTest(t, time.Hour)
	s.Host = "desk"
	s.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(s.HostsPath, []byte("ci-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.DialHost = d.Dial
	var ran [][]string
	s.Actions.Run = func(argv []string) error { ran = append(ran, argv); return nil }
	ctx := run(t, s)
	eventually(t, "ci-1 reaching with a why", func() bool {
		st := s.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "reaching" && st[0].Why != ""
	})
	r := read(connectAs(t, ctx, s, proto.ClientConsole))

	res := r.actWith(t, "k1", proto.Act{RecID: "kill:%1", Confirm: "y", Host: "build-box"})
	if res.Err != "build-box is not in this desk's hosts" || res.ActID != "k1" {
		t.Fatalf("an act for an unknown host: %+v", res)
	}
	res = r.actWith(t, "k2", proto.Act{RecID: "kill:%1", Confirm: "y", Host: "ci-1"})
	if res.Err != "ci-1 is not reachable: ssh is refused there" {
		t.Fatalf("an act for a host that is not live: %+v", res)
	}
	if len(ran) != 0 {
		t.Fatalf("the desk ran %q for another machine's act", ran)
	}
	if got := d.dialed(); strings.Contains(strings.Join(got, " "), "build-box") {
		t.Fatalf("dialed %q", got)
	}
}

func TestARelayKeepsTheRemoteChecks(t *testing.T) {
	desk, box, ctx := relayPair(t)
	r := read(connectAs(t, ctx, desk, proto.ClientConsole))
	want := box.act(ctx, proto.Act{Console: true, RecID: "kill:%3"}).Err
	if want == "" {
		t.Fatal("build-box itself takes a kill with no confirm")
	}
	if res := r.actWith(t, "k1", proto.Act{RecID: "kill:%3", Host: "build-box"}); res.Err != want {
		t.Fatalf("relayed kill with no confirm: err %q, want build-box's own %q", res.Err, want)
	}
	// flint works on build-box: only build-box knows to ask again.
	want = box.act(ctx, proto.Act{Console: true, RecID: "kill:%3", Confirm: "y"}).Err
	if mine := desk.act(ctx, proto.Act{Console: true, RecID: "kill:%3", Confirm: "y"}).Err; want == "" || want == mine {
		t.Fatalf("build-box says %q, the desk %q: the test cannot tell them apart", want, mine)
	}
	if res := r.actWith(t, "k2", proto.Act{RecID: "kill:%3", Confirm: "y", Host: "build-box"}); res.Err != want {
		t.Fatalf("relayed kill of a working session: err %q, want build-box's own %q", res.Err, want)
	}
}

// A phone reaches another machine only in Task 8: a pick, which a phone
// may send to the desk, is refused for build-box.
func TestARelayFromAPhoneIsRefused(t *testing.T) {
	desk, _, ctx := relayPair(t)
	r := read(connectAs(t, ctx, desk, proto.ClientPhone))
	res := r.actWith(t, "p", proto.Act{RecID: proto.PickPrefix + "%3", Which: "primary", Host: "build-box"})
	if res.Err != phoneOnThisMachine {
		t.Fatalf("a phone's act for build-box: %+v", res)
	}
}

func TestARelayedActRunsOnItsHost(t *testing.T) {
	desk, box, ctx := relayPair(t)
	r := read(connectAs(t, ctx, desk, proto.ClientConsole))
	res := r.actWith(t, "p1", proto.Act{RecID: "park:%3", Host: "build-box"})
	if res.Err != "" || res.ActID != "p1" {
		t.Fatalf("relayed park: %+v", res)
	}
	if h := box.State().Holds; len(h) != 1 || h[0].SessionID != "s1" || h[0].Pane != "%3" {
		t.Fatalf("build-box holds %+v", h)
	}
	if h := desk.State().Holds; len(h) != 0 {
		t.Fatalf("the desk holds %+v", h)
	}
}

func TestAWatchOnAHostStreamsItsScreen(t *testing.T) {
	desk, _, ctx := relayPair(t)
	asker := read(connectAs(t, ctx, desk, proto.ClientConsole))
	other := read(connectAs(t, ctx, desk, proto.ClientConsole))
	if res := asker.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" || res.ActID != "w" {
		t.Fatalf("relayed watch: %+v", res)
	}
	asker.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%3" && sc.Text == idleScreen })
	time.Sleep(300 * time.Millisecond)
	if g := other.got(); len(g) != 0 {
		t.Fatalf("a console that asked nothing got %+v", g)
	}
}

// A command, or an agent, says no console hello: the link would carry its
// act with a console's trust.
func TestARelayFromNoConsoleIsRefused(t *testing.T) {
	desk, box, ctx := relayPair(t)
	r := read(connectAs(t, ctx, desk, ""))
	if res := r.actWith(t, "p", proto.Act{RecID: "park:%3", Host: "build-box"}); res.Err != consoleOnly {
		t.Fatalf("a command's act for build-box: %+v", res)
	}
	if h := box.State().Holds; len(h) != 0 {
		t.Fatalf("build-box holds %+v after a command's act", h)
	}
}
