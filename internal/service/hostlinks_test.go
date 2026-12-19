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
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// fakeHost is the far side of one link: a service on host that says
// hello, reads the link's hello into heard, sends one snapshot with one
// session named after the host, and reads until the link closes.
func fakeHost(host string, heard chan<- proto.Hello) transport.Conn {
	a, b := net.Pipe()
	far := transport.NewConn(b)
	go func() {
		defer far.Close()
		if far.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: host}) != nil {
			return
		}
		env, err := far.Recv()
		if err != nil {
			return
		}
		var h proto.Hello
		_ = json.Unmarshal(env.Body, &h)
		if heard != nil {
			heard <- h
		}
		snap := proto.State{Doc: state.Doc{Snapshot: sample.Snapshot{Sessions: []sample.Session{{PID: 7, Pane: "%1", Name: host + "-agent"}}}}}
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

// dialer is a fake Dial that records each host it is asked for.
type dialer struct {
	mu    sync.Mutex
	hosts []string
	dial  func(host string, n int) (transport.Conn, error)
}

func (d *dialer) Dial(_ context.Context, host string) (transport.Conn, error) {
	d.mu.Lock()
	d.hosts = append(d.hosts, host)
	n := 0
	for _, h := range d.hosts {
		if h == host {
			n++
		}
	}
	d.mu.Unlock()
	return d.dial(host, n)
}

func (d *dialer) dialed() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.hosts)
}

func (d *dialer) count(host string) int {
	n := 0
	for _, h := range d.dialed() {
		if h == host {
			n++
		}
	}
	return n
}

// startLinks runs l until the test ends, and waits for it to stop.
func startLinks(t *testing.T, l *HostLinks) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(waitLimit):
			t.Errorf("the host links did not stop in %v", waitLimit)
		}
	})
}

// eventually waits until ok holds, at most waitLimit.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !ok() {
		if time.Now().After(deadline) {
			stuck(t, "no %s in %v", what, waitLimit)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func linkOf(l *HostLinks, host string) (proto.HostLink, bool) {
	for _, h := range l.State().Hosts {
		if h.Name == host {
			return h, true
		}
	}
	return proto.HostLink{}, false
}

func TestHostLinksDialEachHostInOrder(t *testing.T) {
	heard := make(chan proto.Hello, 2)
	d := &dialer{dial: func(host string, _ int) (transport.Conn, error) { return fakeHost(host, heard), nil }}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box", "ci-1"} }}
	startLinks(t, l)
	eventually(t, "two live links", func() bool {
		st := l.State().Hosts
		return len(st) == 2 && st[0].Status == "live" && st[1].Status == "live" && st[0].State != nil && st[1].State != nil
	})
	st := l.State().Hosts
	for i, want := range []string{"build-box", "ci-1"} {
		h := st[i]
		if h.Name != want || h.Why != "" || h.Hello == nil || h.Hello.Host != want || h.Lost || h.Redialing {
			t.Fatalf("link %d: %+v", i, h)
		}
		if len(h.State.Sessions) != 1 || h.State.Sessions[0].Name != want+"-agent" {
			t.Fatalf("link %d state: %+v", i, h.State.Sessions)
		}
	}
	for range 2 {
		h := within(t, heard, "the link's hello")
		if h.Client != proto.ClientConsole || !slices.Equal(h.Reads, []string{"review", "chat"}) || !h.Relay || h.Version != proto.Version {
			t.Fatalf("the link said hello as %+v", h)
		}
	}
}

func TestHostLinksRedialWithBackoff(t *testing.T) {
	var mu sync.Mutex
	var waits []time.Duration
	d := &dialer{dial: func(string, int) (transport.Conn, error) {
		return nil, errors.New("ssh: connect to host build-box port 22: Connection refused")
	}}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
	l.after = func(w time.Duration) <-chan time.Time {
		mu.Lock()
		waits = append(waits, w)
		mu.Unlock()
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	startLinks(t, l)
	eventually(t, "nine dials", func() bool { return d.count("build-box") >= 9 })
	mu.Lock()
	got := slices.Clone(waits[:8])
	mu.Unlock()
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second}
	if !slices.Equal(got, want) {
		t.Fatalf("waits %v, want %v", got, want)
	}
	h, _ := linkOf(l, "build-box")
	if h.Status != "reaching" || !h.Lost || h.Why != "ssh is refused there" {
		t.Fatalf("link %+v", h)
	}
}

func TestHostLinksRedialFromTheStartAfterALiveLink(t *testing.T) {
	var mu sync.Mutex
	var waits []time.Duration
	d := &dialer{dial: func(host string, n int) (transport.Conn, error) {
		if n == 3 {
			c := fakeHost(host, nil)
			go func() { time.Sleep(20 * time.Millisecond); c.Close() }()
			return c, nil
		}
		return nil, errors.New("Connection timed out")
	}}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
	var clock time.Time
	l.now = func() time.Time { // each reading a minute on: the link stays live long enough
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Minute)
		return clock
	}
	l.after = func(w time.Duration) <-chan time.Time {
		mu.Lock()
		waits = append(waits, w)
		mu.Unlock()
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	startLinks(t, l)
	eventually(t, "five dials", func() bool { return d.count("build-box") >= 5 })
	mu.Lock()
	got := slices.Clone(waits[:4])
	mu.Unlock()
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond}
	if !slices.Equal(got, want) {
		t.Fatalf("waits %v, want %v: a link that was live starts its backoff again", got, want)
	}
}

func TestALinkThatDropsAtOnceBacksOff(t *testing.T) {
	var mu sync.Mutex
	var waits []time.Duration
	d := &dialer{dial: func(host string, _ int) (transport.Conn, error) {
		a, b := net.Pipe()
		far := transport.NewConn(b)
		go func() {
			defer far.Close()
			if far.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: host}) == nil {
				_, _ = far.Recv()
			}
		}()
		return transport.NewConn(a), nil
	}}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
	l.after = func(w time.Duration) <-chan time.Time {
		mu.Lock()
		waits = append(waits, w)
		mu.Unlock()
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	startLinks(t, l)
	eventually(t, "five dials", func() bool { return d.count("build-box") >= 5 })
	mu.Lock()
	got := slices.Clone(waits[:4])
	mu.Unlock()
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second}
	if !slices.Equal(got, want) {
		t.Fatalf("waits %v, want %v: a link that drops right after its hello backs off", got, want)
	}
}

func TestABlockingErrorStopsRedials(t *testing.T) {
	d := &dialer{dial: func(string, int) (transport.Conn, error) {
		return nil, fmt.Errorf("build-box: %w", remote.ErrHostKeyChanged)
	}}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
	l.after = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	startLinks(t, l)
	eventually(t, "a blocked link", func() bool { h, _ := linkOf(l, "build-box"); return h.Status == "blocked" })
	time.Sleep(100 * time.Millisecond)
	h, _ := linkOf(l, "build-box")
	if h.Why != "host key changed: check it on desk" || h.Redialing {
		t.Fatalf("link %+v", h)
	}
	if n := d.count("build-box"); n != 1 {
		t.Fatalf("dialed %d times after a blocking error", n)
	}
}

func TestANewHostKeyWaitsForConnect(t *testing.T) {
	d := &dialer{dial: func(host string, n int) (transport.Conn, error) {
		if n == 1 {
			return nil, remote.ErrHostKeyUnknown
		}
		return fakeHost(host, nil), nil
	}}
	s := newTest(t, time.Hour)
	s.Host = "desk"
	s.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(s.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.DialHost = d.Dial
	ctx := run(t, s)
	eventually(t, "a blocked link", func() bool {
		st := s.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "blocked"
	})
	if h := s.hostsState().Hosts[0]; h.Why != "new machine: run matchblox connect build-box on desk" {
		t.Fatalf("link %+v", h)
	}
	if n := d.count("build-box"); n != 1 {
		t.Fatalf("dialed %d times before the connect", n)
	}
	if res := s.act(ctx, proto.Act{RecID: "redial:build-box"}); res.Err == "" {
		t.Fatal("a redial from no console dialed")
	}
	if res := s.act(ctx, proto.Act{Console: true, RecID: "redial:ci-1"}); res.Err == "" {
		t.Fatal("a redial of a host not in the file was taken")
	}
	if res := s.act(ctx, proto.Act{Console: true, RecID: "redial:build-box"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	eventually(t, "a live link after the redial", func() bool { return s.hostsState().Hosts[0].Status == "live" })
	if n := d.count("build-box"); n != 2 {
		t.Fatalf("dialed %d times", n)
	}
}

func TestHostLinksFollowTheHostsFile(t *testing.T) {
	var mu sync.Mutex
	list := []string{"build-box"}
	boxClosed := make(chan struct{})
	d := &dialer{dial: func(host string, _ int) (transport.Conn, error) {
		if host == "build-box" {
			return closeSpy{fakeHost(host, nil), boxClosed, &sync.Once{}}, nil
		}
		return fakeHost(host, nil), nil
	}}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Every: 10 * time.Millisecond, Hosts: func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(list)
	}}
	startLinks(t, l)
	eventually(t, "build-box live", func() bool { h, _ := linkOf(l, "build-box"); return h.Status == "live" })
	mu.Lock()
	list = []string{"ci-1", "build-box"}
	mu.Unlock()
	eventually(t, "ci-1 live, first", func() bool {
		st := l.State().Hosts
		return len(st) == 2 && st[0].Name == "ci-1" && st[0].Status == "live" && st[1].Name == "build-box"
	})
	mu.Lock()
	list = []string{"ci-1"}
	mu.Unlock()
	eventually(t, "build-box gone", func() bool { _, ok := linkOf(l, "build-box"); return !ok })
	select {
	case <-boxClosed:
	case <-time.After(waitLimit):
		t.Fatal("the link of a host gone from the file stays open")
	}
	if n := d.count("build-box"); n != 1 {
		t.Fatalf("build-box dialed %d times: a kept host keeps its link", n)
	}
}

// closeSpy closes closed at its first Close.
type closeSpy struct {
	transport.Conn
	closed chan struct{}
	once   *sync.Once
}

func (c closeSpy) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// TestAHostNamedLikeAFlagIsNeverDialed: hosts.Read drops such lines, and
// HostLinks checks again, for any other caller of Hosts.
func TestAHostNamedLikeAFlagIsNeverDialed(t *testing.T) {
	d := &dialer{dial: func(host string, _ int) (transport.Conn, error) { return fakeHost(host, nil), nil }}
	l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"-oProxyCommand=x", "a b", "build-box"} }}
	startLinks(t, l)
	eventually(t, "build-box live", func() bool { h, _ := linkOf(l, "build-box"); return h.Status == "live" })
	time.Sleep(50 * time.Millisecond)
	if got := d.dialed(); !slices.Equal(got, []string{"build-box"}) {
		t.Fatalf("dialed %q", got)
	}
	if st := l.State().Hosts; len(st) != 1 {
		t.Fatalf("links %+v", st)
	}
}

// TestNoKeyMaterialInStatus: what ssh says when it fails can name the
// key, its file or the desk's fingerprint. None of it reaches a status.
func TestNoKeyMaterialInStatus(t *testing.T) {
	const deskFP = "SHA256:Zm9vYmFyYmF6cXV4cXV1eHF1dXhxdXV4cXV1eHF1dXg"
	errs := []error{
		errors.New(`Load key "/u/x/.ssh/matchblox_ed25519": invalid format`),
		errors.New("-----BEGIN OPENSSH PRIVATE KEY-----"),
		errors.New("Warning: Identity file ~/.ssh/matchblox_ed25519 not accessible"),
		errors.New("Server accepts key: /u/x/.ssh/matchblox_ed25519 ED25519 " + deskFP),
		fmt.Errorf("%w: /u/x/.ssh/matchblox_ed25519", remote.ErrNotConnected),
		fmt.Errorf("%w: ED25519 key "+deskFP, remote.ErrHostKeyChanged),
		fmt.Errorf("%w: -----BEGIN OPENSSH PRIVATE KEY-----", remote.ErrNotInstalled),
	}
	for i, e := range errs {
		d := &dialer{dial: func(string, int) (transport.Conn, error) { return nil, e }}
		l := &HostLinks{Self: "desk", Dial: d.Dial, Hosts: func() []string { return []string{"build-box"} }}
		l.after = func(time.Duration) <-chan time.Time { return make(chan time.Time) }
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { l.Run(ctx); close(done) }()
		eventually(t, "a failed dial", func() bool { h, _ := linkOf(l, "build-box"); return h.Lost })
		b, err := json.Marshal(l.State())
		cancel()
		within(t, done, "the links to stop")
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"BEGIN", ".ssh", deskFP, "matchblox_ed25519"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("error %d: the status names %q: %s", i, bad, b)
			}
		}
	}
}

func TestTheServiceHelloNamesItsHostKeys(t *testing.T) {
	dir := t.TempDir()
	keys := map[string]string{
		"ssh_host_ed25519_key.pub": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl root@build-box\n",
		"ssh_host_rsa_key.pub":     "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQ== root@build-box\n",
	}
	var files []string
	for name, k := range keys {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(k), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	slices.Sort(files)
	s := newTest(t, time.Hour)
	s.HostKeyFiles = func() []string { return files }
	ctx := run(t, s)
	_, h := connect(t, ctx, s)
	if len(h.HostKeys) != 2 {
		t.Fatalf("host keys %q", h.HostKeys)
	}
	for _, fp := range h.HostKeys {
		if !strings.HasPrefix(fp, "SHA256:") {
			t.Fatalf("host keys %q", h.HostKeys)
		}
	}
	// Host8 is the ed25519 key's, the one the pair link pins and push tags.
	if want := host8Of(t, filepath.Join(dir, "ssh_host_ed25519_key.pub")); h.Host8 != want {
		t.Fatalf("host8 %q, want %q", h.Host8, want)
	}
}

func host8Of(t *testing.T, path string) string {
	t.Helper()
	fp, err := setup.HostKeyFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	h := push.Host8(fp)
	if len(h) != 8 {
		t.Fatalf("host8 %q of %s", h, fp)
	}
	return h
}
