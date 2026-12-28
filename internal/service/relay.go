package service

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
)

// phoneOnThisMachine refuses a phone's act for another machine.
const phoneOnThisMachine = "a phone acts on this machine's sessions only"

// consoleOnly refuses an act for another machine from anyone but a person's
// console: the link carries it with a console's trust.
const consoleOnly = "only a console acts on another machine"

// outboxSize is how many relayed screens and copies wait for a console
// that reads slowly; past it the oldest goes.
const outboxSize = 16

// outbox sends a console what other machines show it, in its own
// goroutine: a console that stops reading loses its oldest screens, and
// holds up no host link and no other console.
type outbox struct {
	q chan proto.Envelope
}

func newOutbox(ctx context.Context, c transport.Conn) *outbox {
	o := &outbox{q: make(chan proto.Envelope, outboxSize)}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case env := <-o.q:
				if c.Send(env.Kind, "", env.Body) != nil {
					return
				}
			}
		}
	}()
	return o
}

// put queues one message, dropping the oldest when the queue is full.
func (o *outbox) put(kind proto.Kind, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		return
	}
	env := proto.Envelope{Kind: kind, Body: raw}
	for {
		select {
		case o.q <- env:
			return
		default:
		}
		select {
		case <-o.q:
		default:
		}
	}
}

// watcher is one console's watch of a pane on a host.
type watcher struct {
	pane string
	out  *outbox
}

// Act runs a on host's service and waits for its result, or for ctx, the
// asking console's connection, to end. The host's own checks judge it;
// the desk only refuses a host that is not one of its links, or whose link
// is not live. A watch: the host takes sends its screens of that pane to
// out, as viewer's.
func (l *HostLinks) Act(ctx context.Context, host string, a proto.Act, viewer string, out *outbox) proto.Result {
	pane, watch := strings.CutPrefix(a.RecID, proto.WatchPrefix)
	watch = watch && out != nil
	l.mu.Lock()
	k, ok := l.links[host]
	if !ok {
		l.mu.Unlock()
		return refuseText(host + " is not in this desk's hosts")
	}
	if k.conn == nil {
		why := k.link.Why
		l.mu.Unlock()
		if why == "" {
			why = "the desk is still reaching it"
		}
		return refuseText(host + " is not reachable: " + why)
	}
	id, got := l.waitFor(k)
	var w *watcher
	if watch && pane != "" {
		w = &watcher{pane: pane, out: out}
		k.asked[viewer] = w
	}
	c := k.conn
	l.mu.Unlock()

	if err := c.Send(proto.KindAct, id, forwarded(a, viewer)); err != nil {
		l.unwait(k, id)
		l.watched(ctx, k, viewer, w, false)
		return refuseText(host + " is not reachable: the link ended")
	}
	select {
	case res := <-got:
		if watch {
			l.watched(ctx, k, viewer, w, res.Err == "")
		}
		return res
	case <-ctx.Done():
		l.unwait(k, id)
		l.watched(ctx, k, viewer, w, false)
		return refuseText(host + " is not reachable: the desk stopped")
	}
}

// waitFor is a new relayed act id on k and where its result comes. l.mu
// is held.
func (l *HostLinks) waitFor(k *hostLink) (string, chan proto.Result) {
	l.seq++
	id := "relay-" + strconv.FormatUint(l.seq, 10)
	got := make(chan proto.Result, 1)
	k.waits[id] = got
	return id, got
}

// watched settles viewer's watch w, asked of k's host: it becomes viewer's
// watch when the host took it and ctx, viewer's connection, has not ended.
// A refused watch leaves viewer's watch as it was. A nil w is a watch of no
// pane: taken, it ends viewer's watch.
func (l *HostLinks) watched(ctx context.Context, k *hostLink, viewer string, w *watcher, took bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w != nil && k.asked[viewer] == w {
		delete(k.asked, viewer)
	}
	// Forget runs after ctx ends: a watch taken after it is kept by no one.
	if !took || ctx.Err() != nil {
		return
	}
	if w == nil {
		delete(k.watchers, viewer)
		return
	}
	k.watchers[viewer] = w
}

func (l *HostLinks) unwait(k *hostLink, id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(k.waits, id)
}

// Forget drops viewer, a console that left, as the watcher of every host,
// and ends its watch there.
func (l *HostLinks) Forget(viewer string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range l.links {
		_, watches := k.watchers[viewer]
		_, asked := k.asked[viewer]
		if !watches && !asked {
			continue
		}
		delete(k.watchers, viewer)
		delete(k.asked, viewer)
		if c := k.conn; c != nil {
			go c.Send(proto.KindAct, "relay-forget", proto.Act{RecID: proto.WatchPrefix, Viewer: viewer}) //nolint:errcheck // a lost link ends the watch too
		}
	}
}

// linked makes c the live conn of k: acts go out on it, and each console's
// watch is asked for again, since the host's new link watches nothing. A
// watch the host refuses now ends, and its console is told why.
func (l *HostLinks) linked(k *hostLink, c transport.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k.conn, k.waits = c, map[string]chan proto.Result{}
	if k.lost != nil {
		k.lost.stop()
		k.lost = nil
	}
	l.reopen(k, c, l.endStream)
	for viewer, w := range k.watchers {
		id, got := l.waitFor(k)
		go func() {
			if c.Send(proto.KindAct, id, proto.Act{RecID: proto.WatchPrefix + w.pane, Viewer: viewer}) != nil {
				return // the link ended: the next one asks again
			}
			if res := <-got; res.Err != "" && !strings.HasSuffix(res.Err, "the link ended") {
				l.mu.Lock()
				if k.watchers[viewer] == w {
					delete(k.watchers, viewer)
				}
				l.mu.Unlock()
				w.out.put(proto.KindScreen, proto.Screen{Pane: w.pane, Host: k.link.Name, Err: k.link.Name + ": " + res.Err})
			}
		}()
	}
}

// unlinked ends k's live conn: each act that waits on it is refused. The
// watches stay, for the next link.
func (l *HostLinks) unlinked(k *hostLink) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, got := range k.waits {
		got <- refuseText(k.link.Name + " is not reachable: the link ended")
	}
	k.conn, k.waits = nil, nil
	l.unlinkedOpens(k)
	l.unlinkedChats(k)
	if len(k.streams) > 0 && k.lost == nil {
		p := &park{}
		p.stop = l.afterLocked(proto.PaneGrace, func() { l.endLost(k, p) })
		k.lost = p
	}
}

// endLost ends k's phone streams when the link lost at p is not back.
func (l *HostLinks) endLost(k *hostLink, p *park) {
	l.mu.Lock()
	if k.lost != p || k.conn != nil {
		l.mu.Unlock()
		return
	}
	k.lost = nil
	why := cmp.Or(k.link.Why, "the link ended")
	lost := l.takeStreams(k)
	l.mu.Unlock()
	l.endStreams(lost, "is not reachable: "+why)
}

// answered passes the host's result of the relayed act id to its asker.
func (l *HostLinks) answered(k *hostLink, id string, body json.RawMessage) {
	var res proto.Result
	if json.Unmarshal(body, &res) != nil {
		return
	}
	l.mu.Lock()
	got, ok := k.waits[id]
	delete(k.waits, id)
	l.mu.Unlock()
	if ok {
		got <- res
	}
}

// shown passes a screen of k's host to the console it is for, and a copy
// to each console that watches there, named by the host.
func (l *HostLinks) shown(k *hostLink, env proto.Envelope) {
	host := k.link.Name
	switch env.Kind {
	case proto.KindScreen:
		var sc proto.Screen
		if json.Unmarshal(env.Body, &sc) != nil {
			return
		}
		l.mu.Lock()
		w := k.watchers[sc.Viewer]
		if w == nil {
			w = k.asked[sc.Viewer]
		}
		l.mu.Unlock()
		if w == nil {
			return
		}
		sc.Host, sc.Viewer = host, ""
		w.out.put(proto.KindScreen, sc)
	case proto.KindCopy:
		var cp proto.Copy
		if json.Unmarshal(env.Body, &cp) != nil {
			return
		}
		cp.Host = host
		l.mu.Lock()
		outs := map[*outbox]bool{}
		for _, w := range k.watchers {
			outs[w.out] = true
		}
		l.mu.Unlock()
		for o := range outs {
			o.put(proto.KindCopy, cp)
		}
	}
}

// relay runs a, an act for a.Host, there: from a person's console only.
// ctx is the console's connection: the wait ends when it leaves.
func (s *Service) relay(ctx context.Context, cl *client, a proto.Act) proto.Result {
	if cl.phone {
		return refuseText(phoneOnThisMachine)
	}
	if !a.Console {
		return refuseText(consoleOnly)
	}
	if strings.HasPrefix(a.RecID, proto.AccountPrefix) {
		return refuseText(ownAccounts)
	}
	if _, agent := s.sessionAt(a.From); agent && queuesOne(a.RecID) {
		return refuseText(onlyYouMoveTheQueue)
	}
	if _, agent := s.sessionAt(a.From); agent && picksOne(a) {
		return refuseText(accountRefused)
	}
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil {
		return refuseText(a.Host + " is not in this desk's hosts")
	}
	return l.Act(ctx, a.Host, a, cl.viewer, cl.out)
}

// forgetWatcher drops cl as the watcher of every host it watched.
func (s *Service) forgetWatcher(cl *client) {
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l != nil && cl.viewer != "" {
		l.Forget(cl.viewer)
	}
}

// forwarded is a as the desk sends it to its host: the act is the host's
// own there, and the desk's panes mean nothing to it. Person tells the host
// the person took it, at this desk's console or phone: Console and Phone
// do not cross the link, and only the desk sets the mark.
func forwarded(a proto.Act, viewer string) proto.Act {
	a.Host, a.From, a.Viewer = "", "", viewer
	a.Person = a.Console || a.Phone != ""
	return a
}
