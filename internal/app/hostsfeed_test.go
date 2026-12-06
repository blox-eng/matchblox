package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
)

// The words the desk's service sends of a host, as KindHosts carries
// them: tests feed a host's state, hello and loss through these.

// linkState is host live, with st, its newest state.
func linkState(host string, st proto.State) hostsMsg {
	return hostsMsg{Hosts: []proto.HostLink{{Name: host, Status: "live", State: &st}}}
}

// linkHello is host live, saying h.
func linkHello(host string, h proto.Hello) hostsMsg {
	return hostsMsg{Hosts: []proto.HostLink{{Name: host, Status: "live", Hello: &h}}}
}

// linkLost is host's link lost with err: blocked when trying again cannot
// help, else reaching with its first backoff, as the service's HostLinks
// say it.
func linkLost(host string, err error) hostsMsg {
	l := proto.HostLink{Name: host, Status: "reaching", Why: "the link ended", Lost: true, Redialing: true, Backoff: 250 * time.Millisecond}
	if blocking(err) {
		l.Status, l.Why, l.Redialing, l.Backoff = "blocked", remote.BlockedWhy(err, host, "desk"), false, 0
	}
	return hostsMsg{Hosts: []proto.HostLink{l}}
}

// hostScreen is a screen of host's pane, relayed by the desk.
func hostScreen(host string, sc proto.Screen) screenMsg {
	sc.Host = host
	return screenMsg(sc)
}

// actsTo are the acts sent on c for host: "" the home host's own.
func actsTo(c *fakeConn, host string) []proto.Act { return c.peerView(host).acts() }

func TestConsoleDrawsHostsFromTheService(t *testing.T) {
	home := newFake()
	m := New(Options{NoMotion: true, Conn: home, Peers: []Peer{{Host: "build-box"}}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 132, Height: 30})
	next.(Model).hello()()
	var h proto.Hello
	home.mu.Lock()
	for _, env := range home.sent {
		if env.Kind == proto.KindHello {
			_ = json.Unmarshal(env.Body, &h)
		}
	}
	home.mu.Unlock()
	if !h.List {
		t.Fatalf("the console's hello asks for no list: %+v", h)
	}
	st := fixtureState()
	home.in <- envelope(proto.KindHosts, "", proto.HostsState{Hosts: []proto.HostLink{{
		Name: "build-box", Status: "live", Hello: &proto.Hello{Version: proto.Version, Host: "build-box"}, State: &st,
	}}})
	next, _ = next.Update(next.(Model).recv()())
	nm := next.(Model)
	i := slices.IndexFunc(nm.all.sessions, func(s sample.Session) bool { return s.Host == "build-box" })
	if i < 0 || len(st.Sessions) == 0 {
		t.Fatalf("build-box's sessions did not join the list: %d rows", len(nm.all.sessions))
	}
	if name := nm.all.sessions[i].Name; !strings.Contains(ansi.Strip(nm.render()), name) {
		t.Fatalf("the list does not draw build-box's %q", name)
	}
	if nm.refusal("build-box") != "" || nm.helloOf("build-box").Host != "build-box" {
		t.Fatalf("refusal %q, hello %+v", nm.refusal("build-box"), nm.helloOf("build-box"))
	}
}

func TestConsoleSendsPeerActsHome(t *testing.T) {
	m, home, _ := samePane(t, nil)
	pressAll(m, "z")
	got := actsTo(home, "ws-1")
	if len(got) != 1 || got[0].RecID != "park:%12" {
		t.Fatalf("home got %+v for ws-1", got)
	}
	if own := actsTo(home, ""); len(own) != 0 {
		t.Fatalf("home got %v as its own", recIDs(own))
	}
}

func TestConsoleShowsABlockedHost(t *testing.T) {
	m, _, _ := peered()
	next, _ := m.Update(tea.WindowSizeMsg{Width: 132, Height: 30})
	next, _ = next.Update(stateMsg(fixtureState()))
	next, _ = next.Update(linkLost("ws-1", remote.ErrHostKeyChanged))
	nm := next.(Model)
	bs := nm.blockedHosts()
	if len(bs) != 1 || bs[0].host != "ws-1" || !errors.Is(bs[0].err, remote.ErrHostKeyChanged) {
		t.Fatalf("blocked rows %+v", bs)
	}
	why, fix := nm.blockedWords(bs[0])
	if why != "host key changed: this can be an attack" || fix != "try again" {
		t.Fatalf("words %q, %q", why, fix)
	}
	if block := machineBlock(machinesText(nm), "ws-1"); !strings.Contains(block, why) || !strings.Contains(block, fix) {
		t.Fatalf("Machine's ws-1 lacks %q and %q:\n%s", why, fix, block)
	}

	// A lost link keeps its last state and hello at the service: the
	// console draws the host as lost, and its rows refuse acts.
	next, _ = m.Update(linkState("ws-1", fixtureState()))
	lost := linkLost("ws-1", errors.New("eof"))
	st := fixtureState()
	lost.Hosts[0].State, lost.Hosts[0].Hello = &st, &proto.Hello{Version: proto.Version, Host: "ws-1"}
	next, _ = next.Update(lost)
	nm = next.(Model)
	if p := nm.peers[0]; !p.lost || nm.refusal("ws-1") != "ws-1 is not connected. It tries again in 250ms." {
		t.Fatalf("lost %v, refusal %q", p.lost, nm.refusal("ws-1"))
	}
	// A console that opens on a lost link draws its rows stale at once.
	m2, _, _ := peered()
	old := fixtureState()
	old.At = m2.now().Add(-time.Hour)
	lost = linkLost("ws-1", errors.New("eof"))
	lost.Hosts[0].State = &old
	next, _ = m2.Update(lost)
	if nm := next.(Model); !nm.stale("ws-1") || !nm.peers[0].have {
		t.Fatalf("stale %v, have %v", nm.stale("ws-1"), nm.peers[0].have)
	}
}

func TestOpenDialsNoPeer(t *testing.T) {
	for _, hidden := range [][]string{nil, {"this machine"}} {
		r := hidingShell(t, []string{"build-box", "ci-1"}, hidden, "")
		if !slices.Equal(r.opened, []string{""}) {
			t.Fatalf("hidden %q: opened %q, want this machine's service only", hidden, r.opened)
		}
		if got := r.sh.cur.hosts(); !slices.Equal(got, []string{"", "build-box", "ci-1"}) {
			t.Fatalf("hidden %q: hosts %q", hidden, got)
		}
	}
	// This machine hidden: the first ticked host, build-box, shows first.
	r := hidingShell(t, []string{"build-box", "ci-1"}, []string{"this machine"}, "")
	if r.sh.curHost != "build-box" || !r.sh.cur.hostHidden("") || r.sh.cur.shownHosts()[0] != "build-box" {
		t.Fatalf("curHost %q, shown %q", r.sh.curHost, r.sh.cur.shownHosts())
	}
}
