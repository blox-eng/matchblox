package service

import (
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

// Act runs a on host's service and waits for its result. The host's own
// checks judge it; the desk only refuses a host that is not one of its
// links, or whose link is not live. A watch: sends the host's screens and
// copies to watcher.
func (l *HostLinks) Act(ctx context.Context, host string, a proto.Act, watcher transport.Conn) proto.Result {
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
	l.seq++
	id := "relay-" + strconv.FormatUint(l.seq, 10)
	got := make(chan proto.Result, 1)
	k.waits[id] = got
	if strings.HasPrefix(a.RecID, proto.WatchPrefix) {
		k.watcher = watcher
	}
	c := k.conn
	l.mu.Unlock()

	// The act is the host's own there; the desk's panes mean nothing to it.
	a.Host, a.From = "", ""
	if err := c.Send(proto.KindAct, id, a); err != nil {
		l.unwait(k, id)
		return refuseText(host + " is not reachable: the link ended")
	}
	select {
	case res := <-got:
		return res
	case <-ctx.Done():
		l.unwait(k, id)
		return refuseText(host + " is not reachable: the desk stopped")
	}
}

func (l *HostLinks) unwait(k *hostLink, id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(k.waits, id)
}

// Forget drops c, a console that left, as the watcher of every host.
func (l *HostLinks) Forget(c transport.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range l.links {
		if k.watcher == c {
			k.watcher = nil
		}
	}
}

// linked makes c the live conn of k: acts go out on it.
func (l *HostLinks) linked(k *hostLink, c transport.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k.conn, k.waits = c, map[string]chan proto.Result{}
}

// unlinked ends k's live conn: each act that waits on it is refused.
func (l *HostLinks) unlinked(k *hostLink) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, got := range k.waits {
		got <- refuseText(k.link.Name + " is not reachable: the link ended")
	}
	k.conn, k.waits = nil, nil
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

// shown passes a screen or a copy of k's host to the console that watches.
func (l *HostLinks) shown(k *hostLink, env proto.Envelope) {
	l.mu.Lock()
	w := k.watcher
	l.mu.Unlock()
	if w != nil {
		_ = w.Send(env.Kind, "", env.Body) // a console that left misses it
	}
}

// relay runs a, an act for a.Host, there: from a person's console only.
func (s *Service) relay(ctx context.Context, cl *client, a proto.Act) proto.Result {
	if cl.phone {
		return refuseText(phoneOnThisMachine)
	}
	if !a.Console {
		return refuseText(consoleOnly)
	}
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l == nil {
		return refuseText(a.Host + " is not in this desk's hosts")
	}
	return l.Act(ctx, a.Host, a, cl.c)
}

// forgetWatcher drops cl as the watcher of every host it watched.
func (s *Service) forgetWatcher(cl *client) {
	s.mu.Lock()
	l := s.links
	s.mu.Unlock()
	if l != nil {
		l.Forget(cl.c)
	}
}
