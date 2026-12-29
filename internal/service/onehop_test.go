package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// fp is a made-up SHA256 host key fingerprint, one per seed.
func fp(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// fakeHostSaying is fakeHost with its own hello.
func fakeHostSaying(hello proto.Hello) transport.Conn {
	a, b := net.Pipe()
	far := transport.NewConn(b)
	go func() {
		defer far.Close()
		if far.Send(proto.KindHello, "", hello) != nil {
			return
		}
		if _, err := far.Recv(); err != nil {
			return
		}
		snap := proto.State{Doc: state.Doc{Snapshot: sample.Snapshot{Sessions: []sample.Session{{PID: 7, Pane: "%1", Name: hello.Host + "-agent"}}}}}
		if far.Send(proto.KindSnapshot, "", snap) != nil {
			return
		}
		for {
			if _, err := far.Recv(); err != nil {
				return
			}
		}
	}()
	return transport.NewConn(a)
}

// TestAHostsFileNamingItselfListsOnce: desk's hosts file names desk too;
// desk never dials itself, and lists no link to itself.
func TestAHostsFileNamingItselfListsOnce(t *testing.T) {
	d := &dialer{dial: func(host string, _ int) (transport.Conn, error) { return fakeHost(host, nil), nil }}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"desk", "build-box"} }}
	startLinks(t, l)
	eventually(t, "build-box live", func() bool {
		h, ok := linkOf(l, "build-box")
		return ok && h.Status == linkLive && h.State != nil
	})
	if got := d.dialed(); slices.Contains(got, "desk") {
		t.Fatalf("desk dialed itself: %q", got)
	}
	var names []string
	for _, h := range l.State().Hosts {
		names = append(names, h.Name)
	}
	if !slices.Equal(names, []string{"build-box"}) {
		t.Fatalf("links %q, want build-box only", names)
	}
}

// TestALinkThatReachesBackToItselfIsDropped: laptop, in desk's hosts
// file, is an ssh alias that reaches desk itself. Its hello names desk's
// own key, or only desk's push id: the link stops, says why, and none of
// its rows reach the phone.
func TestALinkThatReachesBackToItselfIsDropped(t *testing.T) {
	own := fp("desk ed25519")
	for _, tc := range []struct {
		name  string
		hello proto.Hello
	}{
		{"by a host key", proto.Hello{Version: proto.Version, Host: "desk", HostKeys: []string{fp("desk rsa"), own}}},
		{"by the push id", proto.Hello{Version: proto.Version, Host: "desk", Host8: push.Host8(own)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &dialer{dial: func(string, int) (transport.Conn, error) { return fakeHostSaying(tc.hello), nil }}
			l := &HostLinks{Self: "desk", Keys: []string{own}, Host8: push.Host8(own), Dial: d.Dial, Hosts: func() []string { return []string{"laptop"} }}
			startLinks(t, l)
			eventually(t, "laptop blocked", func() bool {
				h, ok := linkOf(l, "laptop")
				return ok && h.Status == linkBlocked
			})
			h, _ := linkOf(l, "laptop")
			if h.Why != "this is desk itself" || h.State != nil {
				t.Fatalf("laptop: %+v", h)
			}
			time.Sleep(50 * time.Millisecond) // a snapshot after the hello would land now
			p := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, l.State().Hosts)
			for _, s := range p.Sessions {
				if s.Host == "laptop" {
					t.Errorf("a row of desk itself, as laptop: %+v", s)
				}
			}
			if len(p.Hosts) != 2 || p.Hosts[1].Reachable || p.Hosts[1].Why != "this is desk itself" {
				t.Errorf("hosts %+v", p.Hosts)
			}
			if d.count("laptop") != 1 {
				t.Errorf("laptop dialed %d times; a link to itself waits for a redial", d.count("laptop"))
			}
		})
	}
	t.Run("the service's own hello", func(t *testing.T) {
		key := filepath.Join(t.TempDir(), "ssh_host_ed25519_key.pub")
		if err := os.WriteFile(key, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl root@desk\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := newTest(t, time.Hour)
		s.Host = "desk"
		s.HostKeyFiles = func() []string { return []string{key} }
		s.HostsPath = filepath.Join(t.TempDir(), "hosts")
		if err := os.WriteFile(s.HostsPath, []byte("laptop\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var ctx context.Context
		var mu sync.Mutex
		s.DialHost = func(context.Context, string) (transport.Conn, error) {
			a, b := net.Pipe()
			mu.Lock()
			c := ctx
			mu.Unlock()
			go s.Handle(c, transport.NewConn(b)) //nolint:errcheck // ends with the test
			return transport.NewConn(a), nil
		}
		mu.Lock()
		ctx = run(t, s)
		mu.Unlock()
		eventually(t, "laptop blocked as desk itself", func() bool {
			st := s.hostsState().Hosts
			return len(st) == 1 && st[0].Status == linkBlocked && st[0].Why == "this is desk itself"
		})
	})
}

// TestARemoteClaimingAnotherKeyIsNotTrusted: build-box's hello claims a
// key ssh never accepted for it, and that key's push id. The phone gets
// only the keys ssh knows for build-box, and a push id only of one of
// them.
func TestARemoteClaimingAnotherKeyIsNotTrusted(t *testing.T) {
	box, other := fp("build-box ed25519"), fp("laptop ed25519")
	for _, tc := range []struct {
		name      string
		host8     string
		wantHost8 string
	}{
		{"its own push id", push.Host8(box), push.Host8(box)},
		{"another's push id", push.Host8(other), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var asked []string
			known := func(_ context.Context, host string) []string {
				mu.Lock()
				asked = append(asked, host)
				mu.Unlock()
				return []string{fp("build-box rsa"), box}
			}
			hello := proto.Hello{Version: proto.Version, Host: "build-box", HostKeys: []string{other, box}, Host8: tc.host8}
			d := &dialer{dial: func(string, int) (transport.Conn, error) { return fakeHostSaying(hello), nil }}
			l := &HostLinks{Self: "desk", Known: known, Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
			startLinks(t, l)
			eventually(t, "build-box live with a state", func() bool {
				h, ok := linkOf(l, "build-box")
				return ok && h.Status == linkLive && h.State != nil
			})
			p := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, l.State().Hosts)
			bb := p.Hosts[1]
			if !slices.Equal(bb.HostKeys, []string{box}) || bb.Host8 != tc.wantHost8 {
				t.Fatalf("build-box keys %q host8 %q, want %q and %q", bb.HostKeys, bb.Host8, []string{box}, tc.wantHost8)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(asked, []string{"build-box"}) {
				t.Fatalf("known keys asked for %q", asked)
			}
		})
	}
	t.Run("no known keys", func(t *testing.T) {
		hello := proto.Hello{Version: proto.Version, Host: "build-box", HostKeys: []string{box}, Host8: push.Host8(box)}
		d := &dialer{dial: func(string, int) (transport.Conn, error) { return fakeHostSaying(hello), nil }}
		l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
		startLinks(t, l)
		eventually(t, "build-box live with a state", func() bool {
			h, ok := linkOf(l, "build-box")
			return ok && h.Status == linkLive && h.State != nil
		})
		if bb := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, l.State().Hosts).Hosts[1]; len(bb.HostKeys) != 0 || bb.Host8 != "" {
			t.Fatalf("build-box with no keys ssh knows: %+v", bb)
		}
	})
}

// TestAnOlderRemoteCarriesTheKeysSSHKnows: an older matchblox names no
// host keys in its hello. The link carries the keys ssh accepted for the
// host, so a phone paired with that machine too sees it once, through
// the desk; and an alias of this machine is still refused.
func TestAnOlderRemoteCarriesTheKeysSSHKnows(t *testing.T) {
	laptop, desk := fp("laptop ed25519"), fp("desk ed25519")
	older := proto.Hello{Version: proto.Version, Binary: "matchblox", Host: "laptop", OS: "linux", Arch: "amd64", Phone: true, Panes: true}
	d := &dialer{dial: func(string, int) (transport.Conn, error) { return fakeHostSaying(older), nil }}
	known := func(context.Context, string) []string { return []string{fp("laptop rsa"), laptop, laptop} }
	l := &HostLinks{Self: "desk", Keys: []string{desk}, Known: known, Dial: d.Dial, Hosts: func() []string { return []string{"laptop"} }}
	startLinks(t, l)
	eventually(t, "laptop live with a state", func() bool {
		h, ok := linkOf(l, "laptop")
		return ok && h.Status == linkLive && h.State != nil
	})
	if lt := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, l.State().Hosts).Hosts[1]; !slices.Equal(lt.HostKeys, []string{fp("laptop rsa"), laptop}) || lt.Host8 != "" {
		t.Fatalf("an older laptop: %+v", lt)
	}

	self := &HostLinks{Self: "desk", Keys: []string{desk}, Known: func(context.Context, string) []string { return []string{desk} },
		Dial: d.Dial, Hosts: func() []string { return []string{"desk-alias"} }}
	startLinks(t, self)
	eventually(t, "the alias refused as this machine", func() bool {
		h, ok := linkOf(self, "desk-alias")
		return ok && h.Status == linkBlocked
	})
}

// TestAStaleLinkSendsNoKeys: a link that is not live names no host keys
// and no push id, though its last hello did.
func TestAStaleLinkSendsNoKeys(t *testing.T) {
	hello := &proto.Hello{Version: proto.Version, Host: "build-box", HostKeys: []string{fp("build-box ed25519")}, Host8: push.Host8(fp("build-box ed25519"))}
	for _, status := range []string{linkReaching, linkBlocked} {
		p := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, []proto.HostLink{{Name: "build-box", Status: status, Why: "x", Lost: true, Hello: hello}})
		if bb := p.Hosts[1]; len(bb.HostKeys) != 0 || bb.Host8 != "" {
			t.Errorf("%s link: %+v", status, bb)
		}
	}
}

// TestALinkWithNoStateYetSaysLinking: a live link whose first state has
// not come is not reachable yet, and says so.
func TestALinkWithNoStateYetSaysLinking(t *testing.T) {
	p := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, []proto.HostLink{{Name: "build-box", Status: linkLive, Hello: &proto.Hello{Version: proto.Version}}})
	if bb := p.Hosts[1]; bb.Reachable || bb.Why != "linking…" {
		t.Fatalf("build-box with no state yet: %+v", bb)
	}
}

// linkSpy keeps what one end of a link sent and read.
type linkSpy struct {
	transport.Conn
	mu    *sync.Mutex
	sent  *[]proto.Hello
	kinds *[]proto.Kind
}

func (c linkSpy) Send(kind proto.Kind, id string, body any) error {
	if h, ok := body.(proto.Hello); ok && kind == proto.KindHello {
		c.mu.Lock()
		*c.sent = append(*c.sent, h)
		c.mu.Unlock()
	}
	return c.Conn.Send(kind, id, body)
}

func (c linkSpy) Recv() (proto.Envelope, error) {
	env, err := c.Conn.Recv()
	if err == nil {
		c.mu.Lock()
		*c.kinds = append(*c.kinds, env.Kind)
		c.mu.Unlock()
	}
	return env, err
}

// TestTwoDesksListingEachOtherShowEachSessionOnce: desk and laptop each
// name the other in its hosts file. Each phone list holds every session
// once, both build in bounded time, and a link carries only its host's own
// sessions: it asks for no list, and gets no machines.
func TestTwoDesksListingEachOtherShowEachSessionOnce(t *testing.T) {
	var mu sync.Mutex
	var sent []proto.Hello
	var kinds []proto.Kind
	svc := map[string]*Service{}
	ctxs := map[string]context.Context{}
	for i, name := range []string{"desk", "laptop"} {
		other := map[string]string{"desk": "laptop", "laptop": "desk"}[name]
		s := newTest(t, time.Hour)
		s.Host = name
		s.HostKeyFiles = func() []string { return nil }
		sessions := []sample.Session{{PID: 10 + i, Start: 3, Pane: "%1", Name: name + "-agent", SessionID: name + "-s1", Status: "busy", Busy: true}}
		s.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: sessions} }
		s.HostsPath = filepath.Join(t.TempDir(), "hosts")
		if err := os.WriteFile(s.HostsPath, []byte(other+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.DialHost = func(_ context.Context, host string) (transport.Conn, error) {
			if host != other {
				t.Errorf("%s dialed %q", name, host)
			}
			mu.Lock()
			far, farCtx := svc[host], ctxs[host]
			mu.Unlock()
			a, b := net.Pipe()
			go far.Handle(farCtx, transport.NewConn(b)) //nolint:errcheck // ends with the test
			return linkSpy{Conn: transport.NewConn(a), mu: &mu, sent: &sent, kinds: &kinds}, nil
		}
		svc[name] = s
	}
	// Both run before either dials: each DialHost reads the other's ctx.
	mu.Lock()
	for _, name := range []string{"desk", "laptop"} {
		ctxs[name] = run(t, svc[name])
	}
	mu.Unlock()

	want := []string{"desk/desk-agent", "laptop/laptop-agent"}
	for _, name := range []string{"desk", "laptop"} {
		eventually(t, name+"'s phone list of both machines", func() bool {
			st, ok := svc[name].phoneStateFor(phoneReads{}, nil, "")
			return ok && len(st.Sessions) >= 2
		})
	}
	time.Sleep(200 * time.Millisecond) // a second hop, were there one, would land now
	for _, name := range []string{"desk", "laptop"} {
		st, _ := svc[name].phoneStateFor(phoneReads{}, nil, "")
		var got []string
		for _, p := range st.Sessions {
			got = append(got, p.Host+"/"+p.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s's phone lists %q, want each session once: %q", name, got, want)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) < 2 {
		t.Fatalf("links said %d hellos", len(sent))
	}
	for _, h := range sent {
		if h.List {
			raw, _ := json.Marshal(h)
			t.Errorf("a link asked for the other's list: %s", raw)
		}
	}
	if slices.Contains(kinds, proto.KindHosts) {
		t.Errorf("a link carried another machine's links: %q", kinds)
	}
}
