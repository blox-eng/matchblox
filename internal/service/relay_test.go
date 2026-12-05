package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// relayPair is a desk whose hosts file names build-box, and build-box's
// own service, joined by a pipe as ssh joins them. The desk's link to
// build-box is live when it returns.
func relayPair(t *testing.T) (desk, box *Service, ctx context.Context) {
	t.Helper()
	r := relayRig(t, flint())
	return r.desk, r.box, r.ctx
}

// relay is a desk and build-box, linked: screens are build-box's panes'
// texts, and links are build-box's ends of each link the desk dialed.
type relay struct {
	desk, box *Service
	ctx       context.Context
	screens   *captureOf
	mu        sync.Mutex
	links     []transport.Conn
}

// drop ends the desk's live link to build-box, as a lost ssh does.
func (r *relay) drop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.links[len(r.links)-1].Close()
}

func (r *relay) dials() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.links)
}

func relayRig(t *testing.T, sessions ...sample.Session) *relay {
	t.Helper()
	r := &relay{screens: &captureOf{screens: map[string]string{}}}
	for _, s := range sessions {
		r.screens.screens[s.Pane] = idleScreen
	}
	r.box, _ = holdsTest(t, sessions...)
	r.box.Host = "build-box"
	r.box.Capture = r.screens.capture
	r.box.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: sessions} }
	boxCtx := run(t, r.box)

	r.desk = newTest(t, time.Hour)
	r.desk.Host = "desk"
	r.desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(r.desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.desk.DialHost = func(_ context.Context, host string) (transport.Conn, error) {
		if host != "build-box" {
			t.Errorf("dialed %q", host)
		}
		a, b := net.Pipe()
		boxEnd := transport.NewConn(b)
		r.mu.Lock()
		r.links = append(r.links, boxEnd)
		r.mu.Unlock()
		go r.box.Handle(boxCtx, boxEnd) //nolint:errcheck // ends with the test
		return transport.NewConn(a), nil
	}
	r.ctx = run(t, r.desk)
	eventually(t, "build-box live", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "live"
	})
	return r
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
// A phone that is no pairing acts on no other machine; a paired one is
// TestPhoneActsStayInTheAllowList's.
func TestARelayFromAPhoneIsRefused(t *testing.T) {
	desk, _, ctx := relayPair(t)
	r := read(connectAs(t, ctx, desk, proto.ClientPhone))
	res := r.actWith(t, "p", proto.Act{RecID: proto.PickPrefix + "%3", Which: "primary", Host: "build-box"})
	if res.Err != phoneOnlyPicks {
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

func oak() sample.Session {
	return sample.Session{PID: 10, Start: 4, Pane: "%4", Name: "oak", SessionID: "s2", Status: "busy", Busy: true}
}

// connectListing is a console whose hello reads every machine from the
// service.
func connectListing(t *testing.T, ctx context.Context, s *Service) transport.Conn {
	t.Helper()
	a, b := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(b), 0) //nolint:errcheck // ends with the test
	c := transport.NewConn(a)
	t.Cleanup(func() { c.Close() })
	sent := make(chan error, 1)
	go func() {
		sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientConsole, List: true})
	}()
	next(t, c, proto.KindHello)
	if err := within(t, sent, "sent hello"); err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *reader) hostsThat(t *testing.T, ok func(proto.HostsState) bool) proto.HostsState {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		r.mu.Lock()
		got := slices.Clone(r.hosts)
		r.mu.Unlock()
		for _, h := range got {
			if ok(h) {
				return h
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t.Fatalf("no such hosts state in %+v", r.hosts)
	return proto.HostsState{}
}

func TestAListingConsoleGetsEveryHost(t *testing.T) {
	rg := relayRig(t, flint())
	r := read(connectListing(t, rg.ctx, rg.desk))
	first := r.hostsThat(t, func(h proto.HostsState) bool {
		return len(h.Hosts) == 1 && h.Hosts[0].Status == "live" && h.Hosts[0].State != nil
	})
	b := first.Hosts[0]
	if b.Name != "build-box" || b.Hello == nil || b.Hello.Host != "build-box" || len(b.State.Sessions) != 1 || b.State.History == nil {
		t.Fatalf("build-box's link: %+v", b)
	}
	// A plain console reads no list.
	plain := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	time.Sleep(300 * time.Millisecond)
	plain.mu.Lock()
	defer plain.mu.Unlock()
	if len(plain.hosts) != 0 {
		t.Fatalf("a console that asked for no list got %+v", plain.hosts)
	}
}

// The history goes once to each console, in its first state of a host, as
// a console's own snapshots do.
func TestAHostsHistoryGoesOnce(t *testing.T) {
	rg := relayRig(t, flint())
	r := read(connectListing(t, rg.ctx, rg.desk))
	r.hostsThat(t, func(h proto.HostsState) bool { return len(h.Hosts) == 1 && h.Hosts[0].State != nil })
	rg.box.mu.Lock()
	rg.box.cur.At = rg.box.cur.At.Add(time.Second) // a later state: the same one again is no news
	rg.box.mu.Unlock()
	rg.box.broadcast()
	later := r.hostsThat(t, func(h proto.HostsState) bool {
		return len(h.Hosts) == 1 && h.Hosts[0].State != nil && h.Hosts[0].State.History == nil
	})
	if len(later.Hosts[0].State.Sessions) != 1 {
		t.Fatalf("a later state: %+v", later.Hosts[0].State)
	}
}

func TestTwoConsolesWatchTwoPanesOnOneHost(t *testing.T) {
	rg := relayRig(t, flint(), oak())
	rg.screens.set("%4", "oak's screen\n")
	a := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	b := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := a.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("a's watch: %+v", res)
	}
	if res := b.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%4", Host: "build-box"}); res.Err != "" {
		t.Fatalf("b's watch: %+v", res)
	}
	rg.screens.set("%3", "flint moved\n")
	a.screenThat(t, func(sc proto.Screen) bool {
		return sc.Pane == "%3" && sc.Text == "flint moved\n" && sc.Host == "build-box"
	})
	b.screenThat(t, func(sc proto.Screen) bool {
		return sc.Pane == "%4" && sc.Text == "oak's screen\n" && sc.Host == "build-box"
	})
	time.Sleep(300 * time.Millisecond)
	for _, sc := range a.got() {
		if sc.Pane != "%3" {
			t.Fatalf("a watches %%3 and got %+v", sc)
		}
	}
	for _, sc := range b.got() {
		if sc.Pane != "%4" {
			t.Fatalf("b watches %%4 and got %+v", sc)
		}
	}
}

func TestASlowConsoleStallsNoOther(t *testing.T) {
	rg := relayRig(t, flint(), oak())
	slow := connectAs(t, rg.ctx, rg.desk, proto.ClientConsole) // never read
	if err := slow.Send(proto.KindAct, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); err != nil {
		t.Fatal(err)
	}
	for i := range 20 { // more screens than any buffer the slow one has
		rg.screens.set("%3", fmt.Sprintf("flint %d\n", i))
		time.Sleep(2 * watchEvery)
	}
	b := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := b.actWith(t, "p", proto.Act{RecID: "park:%4", Host: "build-box"}); res.Err != "" {
		t.Fatalf("b's park: %+v", res)
	}
	if res := b.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%4", Host: "build-box"}); res.Err != "" {
		t.Fatalf("b's watch: %+v", res)
	}
	b.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%4" })
}

// A watch build-box refuses leaves the console's own watch: it is still of
// %3, and after a relink the desk asks build-box for %3 again, not %9.
func TestARefusedWatchTakesNoStream(t *testing.T) {
	rg := relayRig(t, flint())
	a := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := a.actWith(t, "w3", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("a's watch of %%3: %+v", res)
	}
	if res := a.actWith(t, "w9", proto.Act{RecID: proto.WatchPrefix + "%9", Host: "build-box"}); res.Err == "" {
		t.Fatal("build-box took a watch of a pane with no session")
	}
	if w := rg.watching(); !slices.Equal(w, []string{"%3"}) {
		t.Fatalf("after a refused watch of %%9 the desk watches %q", w)
	}
	rg.drop()
	eventually(t, "build-box live again", func() bool {
		st := rg.desk.hostsState().Hosts
		return rg.dials() == 2 && len(st) == 1 && st[0].Status == "live"
	})
	rg.screens.set("%3", "after the relink\n")
	a.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%3" && sc.Text == "after the relink\n" })
	for _, sc := range a.got() {
		if sc.Err != "" {
			t.Fatalf("the relink asked build-box for another pane: %+v", sc)
		}
	}
	if w := rg.watching(); !slices.Equal(w, []string{"%3"}) {
		t.Fatalf("after the relink the desk watches %q", w)
	}
}

// A watch build-box refuses after a relink, its pane closed while the link
// was down, ends: its console gets a screen that says why and names
// build-box, and the desk keeps no watcher of it.
func TestAWatchRefusedAfterARelinkEnds(t *testing.T) {
	rg := relayRig(t, flint())
	a := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := a.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("a's watch: %+v", res)
	}
	a.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%3" })
	rg.box.publish(sample.Snapshot{At: time.Now()}, func(state.Doc) {}) // flint's pane closes
	rg.drop()
	eventually(t, "build-box live again", func() bool {
		st := rg.desk.hostsState().Hosts
		return rg.dials() == 2 && len(st) == 1 && st[0].Status == "live"
	})
	sc := a.screenThat(t, func(sc proto.Screen) bool { return sc.Err != "" })
	if sc.Pane != "%3" || sc.Host != "build-box" || !strings.Contains(sc.Err, "build-box") || !strings.Contains(sc.Err, "%3") {
		t.Fatalf("the refused watch's screen: %+v", sc)
	}
	eventually(t, "the watcher gone", func() bool { return len(rg.watching()) == 0 })
}

// watching is the panes the desk watches on build-box, one per console.
func (r *relay) watching() []string {
	l := r.desk.links
	l.mu.Lock()
	defer l.mu.Unlock()
	var panes []string
	for _, w := range l.links["build-box"].watchers {
		panes = append(panes, w.pane)
	}
	slices.Sort(panes)
	return panes
}

// After the link drops and comes back, the console still gets the screens
// of the pane it watched.
func TestAWatchSurvivesARelink(t *testing.T) {
	rg := relayRig(t, flint())
	a := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := a.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("a's watch: %+v", res)
	}
	a.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%3" })
	rg.drop()
	eventually(t, "build-box live again", func() bool {
		st := rg.desk.hostsState().Hosts
		return rg.dials() == 2 && len(st) == 1 && st[0].Status == "live"
	})
	rg.screens.set("%3", "after the relink\n")
	a.screenThat(t, func(sc proto.Screen) bool { return sc.Text == "after the relink\n" })
}

// A console that leaves ends its relayed act's wait: no goroutine waits on
// a host that never answers.
func TestALeavingConsoleEndsItsRelayedWait(t *testing.T) {
	desk, ctx, _ := fakeHostDesk(t, func(transport.Conn, string, proto.Act) {}) // answers nothing
	c := connectAs(t, ctx, desk, proto.ClientConsole)
	if err := c.Send(proto.KindAct, "p", proto.Act{RecID: "park:%3", Host: "build-box"}); err != nil {
		t.Fatal(err)
	}
	waits := func() int {
		desk.links.mu.Lock()
		defer desk.links.mu.Unlock()
		return len(desk.links.links["build-box"].waits)
	}
	eventually(t, "the act in flight", func() bool { return waits() == 1 })
	c.Close()
	eventually(t, "the wait ended with its console", func() bool { return waits() == 0 })
}

// fakeHostDesk is a desk whose hosts file names build-box, and build-box
// a fake: it says hello, then passes each act the desk sends it to
// answer, on its end of the link. acts is every act it got.
func fakeHostDesk(t *testing.T, answer func(c transport.Conn, id string, a proto.Act)) (desk *Service, ctx context.Context, acts func() []proto.Act) {
	t.Helper()
	desk = newTest(t, time.Hour)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []proto.Act
	desk.DialHost = func(context.Context, string) (transport.Conn, error) {
		a, b := net.Pipe()
		box := transport.NewConn(b)
		go func() {
			_ = box.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "build-box"})
			for {
				env, err := box.Recv()
				if err != nil {
					return
				}
				var act proto.Act
				if env.Kind != proto.KindAct || json.Unmarshal(env.Body, &act) != nil {
					continue
				}
				mu.Lock()
				got = append(got, act)
				mu.Unlock()
				answer(box, env.ID, act)
			}
		}()
		return transport.NewConn(a), nil
	}
	ctx = run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "live"
	})
	return desk, ctx, func() []proto.Act {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// takesEvery answers each act it is passed as taken.
func takesEvery(c transport.Conn, id string, _ proto.Act) {
	_ = c.Send(proto.KindResult, id, proto.Result{ActID: id})
}

// build-box may send a watch's first screen before the watch's result,
// since its stream runs on its own: the console gets that screen all the
// same.
func TestAWatchsFirstScreenMayComeBeforeItsResult(t *testing.T) {
	desk, ctx, _ := fakeHostDesk(t, func(c transport.Conn, id string, a proto.Act) {
		if a.RecID == proto.WatchPrefix+"%3" {
			_ = c.Send(proto.KindScreen, "", proto.Screen{Pane: "%3", Text: "first\n", Viewer: a.Viewer})
		}
		takesEvery(c, id, a)
	})
	r := read(connectAs(t, ctx, desk, proto.ClientConsole))
	if res := r.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("relayed watch: %+v", res)
	}
	r.screenThat(t, func(sc proto.Screen) bool { return sc.Pane == "%3" && sc.Text == "first\n" && sc.Host == "build-box" })
}

// A console that leaves ends its watch on build-box too: the desk tells
// build-box to stop the stream of that console's viewer.
func TestALeavingConsoleEndsItsWatchOnTheHost(t *testing.T) {
	desk, ctx, acts := fakeHostDesk(t, takesEvery)
	c := connectAs(t, ctx, desk, proto.ClientConsole)
	r := read(c)
	if res := r.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("relayed watch: %+v", res)
	}
	viewer := acts()[0].Viewer
	if viewer == "" {
		t.Fatalf("the watch names no viewer: %+v", acts())
	}
	c.Close()
	eventually(t, "build-box told to stop the stream", func() bool {
		return slices.Contains(acts(), proto.Act{RecID: proto.WatchPrefix, Viewer: viewer})
	})
}

// A watch whose result comes back as its console leaves is kept by no
// one: the console's connection ended before the desk keeps it.
func TestAWatchTakenAfterItsConsoleLeftIsKeptByNoOne(t *testing.T) {
	l := &HostLinks{}
	k := &hostLink{watchers: map[string]*watcher{}, asked: map[string]*watcher{}}
	w := &watcher{pane: "%3"}
	k.asked["v1"] = w
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.watched(ctx, k, "v1", w, true)
	if len(k.watchers) != 0 || len(k.asked) != 0 {
		t.Fatalf("watchers %+v, asked %+v after the console left", k.watchers, k.asked)
	}
}

func TestARelayedCopyGoesToTheWatchingConsole(t *testing.T) {
	rg := relayRig(t, flint())
	a := read(connectAs(t, rg.ctx, rg.desk, proto.ClientConsole))
	if res := a.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + "%3", Host: "build-box"}); res.Err != "" {
		t.Fatalf("a's watch: %+v", res)
	}
	rg.box.sendCopy("copied on build-box")
	eventually(t, "the copy", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.copies) == 1 && a.copies[0].Text == "copied on build-box" && a.copies[0].Host == "build-box"
	})
}

// A desk's link is no person at a console: with only it open, the machine
// is alone, so its stoker rests.
func TestADesksLinkLeavesTheMachineAlone(t *testing.T) {
	s := newTest(t, time.Hour)
	ctx := run(t, s)
	alone := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.alone.IsZero()
	}
	a, b := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(b), 0) //nolint:errcheck // ends with the test
	c := transport.NewConn(a)
	t.Cleanup(func() { c.Close() })
	go func() {
		_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientConsole, Relay: true})
	}()
	next(t, c, proto.KindHello)
	next(t, c, proto.KindSnapshot) // it joined: it gets the state
	if !alone() {
		t.Fatal("a desk's link counts as a console: the stoker never rests")
	}
	read(connectAs(t, ctx, s, proto.ClientConsole))
	eventually(t, "a console counted", func() bool { return !alone() })
}
