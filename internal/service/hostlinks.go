package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/hosts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/transport"
)

// Statuses of a HostLink.
const (
	linkLive     = "live"
	linkReaching = "reaching"
	linkBlocked  = "blocked"
)

// hostsEvery is how often HostLinks reads the hosts again.
const hostsEvery = 2 * time.Second

// HostLinks are the desk service's links to the machines of its hosts
// file: one goroutine per host dials it, says hello as a console, keeps
// its last state, and dials again after a loss, unless trying again
// cannot help.
type HostLinks struct {
	// Self is this machine's name, in the fix a why names. A host of
	// that name is never dialed.
	Self string
	// Keys are this machine's host key fingerprints and Host8 its push
	// id: a hello that names one is this machine, reached back by an alias.
	Keys  []string
	Host8 string
	// Known is the fingerprints ssh accepts for host. A hello's HostKeys
	// and Host8 are kept only as far as they are known. Nil: none are.
	Known func(ctx context.Context, host string) []string
	// Dial reaches host's service.
	Dial func(ctx context.Context, host string) (transport.Conn, error)
	// Hosts are the machines to link, in their order.
	Hosts func() []string
	// Every is how often Hosts is read again. Zero: hostsEvery.
	Every time.Duration
	// after waits a backoff. Nil: time.After.
	after func(time.Duration) <-chan time.Time
	// now is the time a link went live and was lost. Nil: time.Now.
	now func() time.Time
	// Changed is called after any link changes, outside the lock.
	Changed func()
	// OnState is given each new state of a live host, with the Host8 its
	// hello named and ssh trusts, outside the lock. Nil: none.
	OnState func(host, host8 string, st proto.State)
	// endStream ends a phone's stream of a host that ended it there, or
	// that the desk lost.
	endStream func(rs *relayStream, why string)
	// afterFunc runs f after d unless stopped. Nil: time.AfterFunc. l.mu
	// guards it.
	afterFunc func(d time.Duration, f func()) (stop func() bool)

	mu    sync.Mutex
	order []string
	links map[string]*hostLink
	// seq numbers the acts relayed, on every link.
	seq uint64
	// ver counts the changes of every link.
	ver uint64
}

type hostLink struct {
	link   proto.HostLink
	stop   context.CancelFunc
	redial chan struct{}
	// conn is the live link, nil when it is not; waits are the relayed
	// acts it owes a result, by the id it was sent with.
	conn  transport.Conn
	waits map[string]chan proto.Result
	// watchers are the consoles that watch a pane there, by viewer; asked
	// are the watches sent and not yet answered. A host may send a watch's
	// first screen before its result, so that screen goes to asked's console.
	watchers, asked map[string]*watcher
	// opens are the phones' opens it owes an opened, by the id they went
	// with; streams are the phones' streams it shows, by its own id. The
	// streams stay over a lost link and resume on the next, for
	// proto.PaneGrace; lost is that grace's, nil while the link is live.
	opens   map[string]*openWait
	streams map[string]*relayStream
	lost    *park
	// chats are the phones' chats it shows, by its own stream id; chatAsks
	// are the chat opens and pages it owes a reply, by the id they went with.
	chats    map[string]*relayChat
	chatAsks map[string]*chatWait
	// st is the host's last state, without its history, found and used,
	// which hist, found and used keep from the snapshots that had them.
	// stGen counts its states, foundGen the changes of found or used.
	st              *proto.State
	hist            *history.Series
	found           *proto.Found
	used            *proto.Used
	stGen, foundGen uint64
}

// Run links each host until ctx ends.
func (l *HostLinks) Run(ctx context.Context) {
	every := l.Every
	if every <= 0 {
		every = hostsEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		l.follow(ctx, &wg, l.Hosts())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// follow makes hosts the linked ones, in their order: a kept host keeps
// its link, a dropped one is closed, a new one is dialed.
func (l *HostLinks) follow(ctx context.Context, wg *sync.WaitGroup, hosts []string) {
	var order []string
	for _, h := range hosts {
		// hosts.Read drops a name ssh would read as an option; any other
		// Hosts is checked here, before it reaches Dial.
		if remote.ValidHost(h) && h != l.Self && !slices.Contains(order, h) {
			order = append(order, h)
		}
	}
	l.mu.Lock()
	changed := !slices.Equal(order, l.order)
	var gone []*relayStream
	defer func() {
		if changed {
			l.ver++
		}
		l.mu.Unlock()
		if changed {
			l.changed()
		}
		l.endStreams(gone, "is not in this desk's hosts")
	}()
	if l.links == nil {
		l.links = map[string]*hostLink{}
	}
	for h, k := range l.links {
		if !slices.Contains(order, h) {
			k.stop()
			delete(l.links, h)
			gone = append(gone, l.takeStreams(k)...)
		}
	}
	for _, h := range order {
		if _, ok := l.links[h]; ok {
			continue
		}
		hctx, stop := context.WithCancel(ctx)
		k := &hostLink{link: proto.HostLink{Name: h, Status: linkReaching}, stop: stop, redial: make(chan struct{}, 1), watchers: map[string]*watcher{}, asked: map[string]*watcher{},
			opens: map[string]*openWait{}, streams: map[string]*relayStream{}, chats: map[string]*relayChat{}, chatAsks: map[string]*chatWait{}}
		l.links[h] = k
		wg.Add(1)
		go func() { defer wg.Done(); l.keep(hctx, k) }()
	}
	l.order = order
}

// State is each host's link, in the hosts' order.
func (l *HostLinks) State() proto.HostsState {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := proto.HostsState{Hosts: []proto.HostLink{}}
	for _, h := range l.order {
		if k, ok := l.links[h]; ok {
			st.Hosts = append(st.Hosts, k.link)
		}
	}
	return st
}

// Redial dials host again now: after a connect fixed what blocked it, or
// in place of the rest of a backoff. False: no such host.
func (l *HostLinks) Redial(host string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	k, ok := l.links[host]
	if ok {
		select {
		case k.redial <- struct{}{}:
		default:
		}
	}
	return ok
}

func (l *HostLinks) update(k *hostLink, f func(*proto.HostLink)) {
	l.mu.Lock()
	f(&k.link)
	l.ver++
	l.mu.Unlock()
	l.changed()
}

func (l *HostLinks) changed() {
	if l.Changed != nil {
		l.Changed()
	}
}

// snapshot keeps st, the host's newest state. A state the host sent
// again unchanged is no change: two machines that link each other send
// their states on every change, and would echo them back and forth.
func (l *HostLinks) snapshot(k *hostLink, st proto.State) {
	l.mu.Lock()
	news := st.History != nil || st.Found != nil || st.Used != nil
	if st.History != nil {
		k.hist = st.History
	}
	if st.Found != nil || st.Used != nil {
		k.found, k.used = cmp.Or(st.Found, k.found), cmp.Or(st.Used, k.used)
		k.foundGen++
	}
	st.History, st.Found, st.Used = nil, nil, nil
	if !news && k.st != nil && reflect.DeepEqual(*k.st, st) {
		l.mu.Unlock()
		return
	}
	k.st, k.link.State = &st, &st
	k.stGen++
	l.ver++
	host, host8 := k.link.Name, ""
	if k.link.Hello != nil {
		host8 = k.link.Hello.Host8
	}
	l.mu.Unlock()
	l.changed()
	if l.OnState != nil {
		l.OnState(host, host8, st)
	}
}

// hostsSeen is what one console was sent of the links: their change count,
// and of each host the state and found it had.
type hostsSeen struct {
	ver   uint64
	hosts map[string]hostSeen
}

type hostSeen struct{ st, found uint64 }

// StateFor is each host's link for a console that saw seen, and false
// when nothing changed since. A host's state goes only when it is new to
// that console: its history in the first, its found and used then and
// when they change.
func (l *HostLinks) StateFor(seen *hostsSeen) (proto.HostsState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seen.hosts != nil && seen.ver == l.ver {
		return proto.HostsState{}, false
	}
	if seen.hosts == nil {
		seen.hosts = map[string]hostSeen{}
	}
	seen.ver = l.ver
	out := proto.HostsState{Hosts: []proto.HostLink{}}
	for _, h := range l.order {
		k, ok := l.links[h]
		if !ok {
			continue
		}
		link := k.link
		link.State = nil
		had, ok := seen.hosts[h]
		if k.st != nil && (!ok || had.st != k.stGen) {
			st := *k.st
			if !ok {
				st.History = k.hist
			}
			if !ok || had.found != k.foundGen {
				st.Found, st.Used = k.found, k.used
			}
			link.State = &st
			seen.hosts[h] = hostSeen{st: k.stGen, found: k.foundGen}
		}
		out.Hosts = append(out.Hosts, link)
	}
	return out, true
}

// keep dials k's host until ctx ends.
func (l *HostLinks) keep(ctx context.Context, k *hostLink) {
	host := k.link.Name
	var backoff time.Duration
	for {
		select {
		case <-k.redial: // a redial asked for before this dial is this dial
		default:
		}
		err := l.serve(ctx, k)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errWasLive) {
			backoff = 0
		}
		if blocking(err) {
			why := blockedWhy(err, host, l.Self)
			l.update(k, func(h *proto.HostLink) {
				h.Status, h.Why, h.Lost, h.Redialing, h.Backoff = linkBlocked, why, true, false, 0
			})
			// No redial comes by itself: the phone hears why now.
			l.mu.Lock()
			blocked := l.takeStreams(k)
			l.mu.Unlock()
			l.endStreams(blocked, "is not reachable: "+why)
			select {
			case <-ctx.Done():
				return
			case <-k.redial:
			}
			backoff = 0
			l.update(k, func(h *proto.HostLink) { h.Status, h.Why = linkReaching, "" })
			continue
		}
		backoff = redialAfter(backoff)
		l.update(k, func(h *proto.HostLink) {
			h.Status, h.Why, h.Lost, h.Redialing, h.Backoff = linkReaching, reachWhy(err), true, true, backoff
		})
		select {
		case <-ctx.Done():
			return
		case <-k.redial:
		case <-l.wait(backoff):
		}
	}
}

func (l *HostLinks) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *HostLinks) wait(d time.Duration) <-chan time.Time {
	if l.after != nil {
		return l.after(d)
	}
	return time.After(d)
}

// errWasLive wraps the loss of a link that stayed live: its backoff starts
// again.
var errWasLive = errors.New("the link was live")

// stayedLive is how long a link is live before its loss starts the backoff
// again: one that drops right after its hello keeps backing off.
const stayedLive = 30 * time.Second

// serve dials k's host and reads it until the link ends.
func (l *HostLinks) serve(ctx context.Context, k *hostLink) error {
	c, err := l.Dial(ctx, k.link.Name)
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	live := false
	var liveAt time.Time
	lost := func(err error) error {
		if live && l.clock().Sub(liveAt) >= stayedLive {
			return errors.Join(errWasLive, err)
		}
		return err
	}
	for {
		env, err := c.Recv()
		if err != nil {
			return lost(err)
		}
		switch env.Kind {
		case proto.KindHello:
			var h proto.Hello
			if json.Unmarshal(env.Body, &h) != nil {
				continue
			}
			if l.isSelf(h) {
				return errSelf
			}
			if l.trust(ctx, k.link.Name, &h); l.isSelf(h) {
				return errSelf
			}
			if h.Version != proto.Version {
				// Its service ends a link of another version: a row says so.
				l.update(k, func(link *proto.HostLink) { link.Hello = &h })
				return versionErr{h.Version}
			}
			if err := c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: l.Self, Client: proto.ClientConsole, Reads: []string{proto.ReadReview, proto.ReadChat}, Relay: true}); err != nil {
				return lost(err)
			}
			if !live {
				l.linked(k, c)
				defer l.unlinked(k)
				liveAt = l.clock()
			}
			live = true
			l.update(k, func(link *proto.HostLink) {
				link.Status, link.Why, link.Hello, link.Lost, link.Redialing, link.Backoff = linkLive, "", &h, false, false, 0
			})
		case proto.KindSnapshot:
			var st proto.State
			if json.Unmarshal(env.Body, &st) != nil {
				continue
			}
			l.snapshot(k, st)
		case proto.KindResult:
			l.answered(k, env.ID, env.Body)
		case proto.KindScreen, proto.KindCopy:
			l.shown(k, env)
		case proto.KindOpened:
			l.paneOpened(k, env)
		case proto.KindOutput, proto.KindEnded:
			l.paneShown(k, env, l.endStream)
		case proto.KindChatEntries:
			l.chatShown(k, env)
		}
	}
}

// errSelf is a host that is this machine: an alias that reaches it back.
var errSelf = errors.New("the host is this machine")

// isSelf: h names one of this machine's own host keys or its push id.
func (l *HostLinks) isSelf(h proto.Hello) bool {
	return (l.Host8 != "" && h.Host8 == l.Host8) || slices.ContainsFunc(h.HostKeys, func(k string) bool { return slices.Contains(l.Keys, k) })
}

// trust keeps of h's host keys the ones ssh accepts for host, and its
// Host8 only when it is one of theirs: a remote names whatever it likes.
// An older matchblox names no keys: it gets every key ssh accepts for
// host, as ssh reached it with one of them.
func (l *HostLinks) trust(ctx context.Context, host string, h *proto.Hello) {
	var known []string
	if l.Known != nil {
		known = l.Known(ctx, host)
	}
	claimed := h.HostKeys
	if len(claimed) == 0 && h.Host8 == "" {
		claimed = known
	}
	var keys []string
	host8 := ""
	for _, k := range claimed {
		if !slices.Contains(known, k) || slices.Contains(keys, k) {
			continue
		}
		keys = append(keys, k)
		if h.Host8 != "" && push.Host8(k) == h.Host8 {
			host8 = h.Host8
		}
	}
	h.HostKeys, h.Host8 = keys, host8
}

// versionErr is a host that runs another version of matchblox.
type versionErr struct{ v int }

func (e versionErr) Error() string { return fmt.Sprintf("matchblox version %d", e.v) }

// blocking: trying again cannot help, connecting the host can.
func blocking(err error) bool {
	if errors.Is(err, errSelf) || errors.As(err, new(versionErr)) {
		return true
	}
	for _, e := range []error{remote.ErrNotConnected, remote.ErrNotInstalled, remote.ErrHostKeyUnknown, remote.ErrHostKeyChanged} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// redialAfter is the wait after b: 250 ms, doubling to 10 s.
func redialAfter(b time.Duration) time.Duration {
	return min(max(b*2, 250*time.Millisecond), 10*time.Second)
}

// blockedWhy is what blocks host, and its fix on self. It never quotes
// err: what ssh says can name the key and its file.
func blockedWhy(err error, host, self string) string {
	connect := "run matchblox connect " + host + " on " + self
	var v versionErr
	switch {
	case errors.Is(err, errSelf):
		return "this is " + self + " itself"
	case errors.As(err, &v) && v.v > proto.Version:
		return fmt.Sprintf("is version %d, %s is version %d: update matchblox on %s", v.v, self, proto.Version, self)
	case errors.As(err, &v):
		return fmt.Sprintf("is version %d, %s is version %d: %s", v.v, self, proto.Version, connect)
	}
	return remote.BlockedWhy(err, host, self)
}

// reachWhy names why a dial failed in ssh's known words, or not at all:
// the rest of what ssh says can name the key and its file.
func reachWhy(err error) string {
	msg := err.Error()
	for _, w := range []struct{ said, why string }{
		{"Connection refused", "ssh is refused there"},
		{"timed out", "it does not answer"},
		{"Could not resolve hostname", "no such host name"},
		{"No route to host", "no route to it"},
		{"Network is unreachable", "no network"},
	} {
		if strings.Contains(msg, w.said) {
			return w.why
		}
	}
	return "the link ended"
}

// redialPrefix is the act that dials a host of the links again: the
// console sends it after a connect.
const redialPrefix = "redial:"

// startLinks starts the links of the hosts file, when the service has one.
func (s *Service) startLinks(ctx context.Context) {
	if s.HostsPath == "" || s.DialHost == nil {
		return
	}
	path := s.HostsPath
	keys, host8 := s.hostKeys()
	l := &HostLinks{Self: s.hostName(), Keys: keys, Host8: host8, Known: s.KnownKeys, Dial: s.DialHost, Hosts: func() []string { return hosts.Read(path) }, Changed: s.broadcast,
		OnState: func(host, host8 string, st proto.State) {
			if s.Push != nil {
				s.Push.OnHost(host, host8, st)
			}
		},
		endStream: func(rs *relayStream, why string) { s.endRelayed(rs, why, false) }, afterFunc: s.afterFunc}
	s.mu.Lock()
	s.links = l
	s.mu.Unlock()
	go l.Run(ctx)
}

// hostsState is the links' state: none without links.
func (s *Service) hostsState() proto.HostsState {
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil {
		return proto.HostsState{Hosts: []proto.HostLink{}}
	}
	return l.State()
}

func (s *Service) redial(host string) proto.Result {
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil || !l.Redial(host) {
		return refuseText(host + " is not in the hosts file")
	}
	return proto.Result{}
}

// hostKeys are the fingerprints of this machine's SSH host keys, and the
// Host8 of the ed25519 one, the tag its pushes carry. A file that does not
// read is skipped.
func (s *Service) hostKeys() (fps []string, host8 string) {
	var files []string
	if s.HostKeyFiles != nil {
		files = s.HostKeyFiles()
	} else {
		files, _ = filepath.Glob(filepath.Join(filepath.Dir(setup.DefaultHostKey), "ssh_host_*_key.pub"))
	}
	for _, f := range files {
		fp, err := setup.HostKeyFingerprint(f)
		if err != nil {
			continue
		}
		fps = append(fps, fp)
		if filepath.Base(f) == filepath.Base(setup.DefaultHostKey) {
			host8 = push.Host8(fp)
		}
	}
	return fps, host8
}

// hostsFor is the links' state for cl, a console that reads the list, and
// false when it has nothing new.
func (s *Service) hostsFor(cl *client) (proto.HostsState, bool) {
	if !cl.list {
		return proto.HostsState{}, false
	}
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil {
		return proto.HostsState{}, false
	}
	return l.StateFor(&cl.hostsSeen)
}
