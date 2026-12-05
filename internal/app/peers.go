package app

import (
	"cmp"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/hosts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
)

// Peer is a ticked host other than the home host. The console dials none:
// its own service reaches each host of the hosts file, and sends what it
// knows of each as KindHosts.
type Peer struct {
	Host string
}

// link is what the console knows of one peer, as the service says it,
// with what the home host keeps in Model's own fields.
type link struct {
	host string
	// up: the service's link to the host is live. epoch counts the times
	// it came up, so a silent tick of an earlier one finds nothing.
	up                        bool
	epoch                     int
	lost, redialing, answered bool
	silent                    bool // connected, and no state in silentAfter: a row says why
	backoff                   time.Duration
	blocked                   error
	mismatch                  bool // the peer runs another version: a blocked row
	hello                     proto.Hello
	at                        time.Time     // the last stateMsg
	gap                       time.Duration // between the last two states, 0: not known
	st                        proto.State   // the last state; History, Found, Used kept from the first
	have                      bool
	cpu                       *series        // the Machine's graphs, as Model.history
	hist                      history.Series // the History tab's points, as Model.hist
	acts                      []string       // the act ids sent for the host with no result yet
	wrepos                    []whereRepo
	wfrom                     []string // what wrepos was built from, as Model's
}

// hostsMsg is the service's links to the other hosts: KindHosts.
type hostsMsg proto.HostsState

// peerMsg tags a message with the peer it is of, and the epoch of its
// link it came in.
type peerMsg struct {
	host  string
	epoch int
	msg   tea.Msg
}

// Statuses of a proto.HostLink.
const (
	linkLive    = "live"
	linkBlocked = "blocked"
)

func links(peers []Peer) []link {
	var out []link
	for _, p := range peers {
		out = append(out, newLink(p))
	}
	return out
}

// newLink is a peer before the service says anything of it: its first
// dial runs.
func newLink(p Peer) link {
	return link{host: p.Host, redialing: true, cpu: newSeries(60)}
}

// hostCount is the hosts of the console: home and its peers.
func (m Model) hostCount() int { return 1 + len(m.peers) }

func (m Model) peerAt(host string) int {
	return slices.IndexFunc(m.peers, func(l link) bool { return l.host == host })
}

// silentTick ticks once silentAfter passes on peer i's link, as
// watchSilence does for the home host.
func (m Model) silentTick(i int) tea.Cmd {
	host, epoch := m.peers[i].host, m.peers[i].epoch
	return tea.Tick(silentAfter, func(time.Time) tea.Msg { return peerMsg{host: host, epoch: epoch, msg: silentMsg{}} })
}

// sendPeer sends a on peer i and keeps its id until its result comes, so a
// lost conn can say which acts have no answer.
func (m *Model) sendPeer(i int, a proto.Act) tea.Cmd {
	_, cmd := m.sendPeerID(i, a)
	return cmd
}

// sendPeerID is sendPeer, with the act's id: it goes on the home conn,
// and the service carries it to the peer.
func (m *Model) sendPeerID(i int, a proto.Act) (string, tea.Cmd) {
	m.peers = slices.Clone(m.peers)
	l := &m.peers[i]
	a.Host = l.host
	id, cmd := m.sendOn(m.conn, a)
	l.acts = append(slices.Clone(l.acts), id)
	return id, cmd
}

// helloOf is the hello a host sent; the zero one before it says hello.
func (m Model) helloOf(host string) proto.Hello {
	if host == m.opt.Host {
		return m.host
	}
	if i := m.peerAt(host); i >= 0 {
		return m.peers[i].hello
	}
	return proto.Hello{}
}

// refusal is why an act cannot go to host now; "" when it can. One host
// keeps today's checks and their words. A lost host refuses, however
// short the loss: its act would have no answer.
func (m Model) refusal(host string) string {
	var redialing bool
	var backoff time.Duration
	switch i := m.peerAt(host); {
	case host == m.opt.Host:
		if m.hostCount() == 1 || m.conn != nil && !m.lost && !m.mismatch {
			return ""
		}
		redialing, backoff = m.redialing, m.backoff
	case i >= 0:
		l := m.peers[i]
		if l.up && !l.lost && !l.mismatch && m.conn != nil && !m.lost {
			return ""
		}
		redialing, backoff = l.redialing, l.backoff
	}
	why := m.nameOf(host) + " is not connected."
	if redialing && backoff > 0 { // 0: its first dial runs
		why += " It tries again in " + backoff.String() + "."
	}
	return why
}

// hostName is a host as the console names it.
func hostName(host string) string { return cmp.Or(host, hosts.ThisMachine) }

// hostsFrom takes what the service says of each peer: a link that came
// up, its hello, its newest state, or its loss. A host that is no peer of
// this console is kept for when it becomes one.
func (m Model) hostsFrom(hs hostsMsg) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	for _, l := range hs.Hosts {
		m.known = m.knownWith(l)
		i := m.peerAt(l.Name)
		if i < 0 || m.quitting {
			continue
		}
		var cmd tea.Cmd
		m, cmd = m.linkFrom(i, l)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// knownWith is the last link the service sent of each host, with the last
// state it sent: a peer added later starts from it.
func (m Model) knownWith(l proto.HostLink) map[string]proto.HostLink {
	known := maps.Clone(m.known)
	if known == nil {
		known = map[string]proto.HostLink{}
	}
	if l.State == nil {
		l.State = known[l.Name].State
	}
	known[l.Name] = l
	return known
}

// linkFrom takes l, the service's link to peer i.
func (m Model) linkFrom(i int, l proto.HostLink) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	p := m.peers[i]
	switch live := l.Status == linkLive; {
	case live && !p.up:
		var cmd tea.Cmd
		m, cmd = m.peerUp(i, l.Hello)
		cmds = append(cmds, cmd)
	case live && l.Hello != nil && !reflect.DeepEqual(*l.Hello, p.hello):
		var cmd tea.Cmd
		m, cmd = m.peerHello(i, *l.Hello)
		cmds = append(cmds, cmd)
	case !live:
		var cmd tea.Cmd
		m, cmd = m.peerDown(i, l)
		cmds = append(cmds, cmd)
	}
	if l.State != nil {
		var cmd tea.Cmd
		m, cmd = m.peerState(i, proto.State(*l.State), l.Status == linkLive)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// peerUp is peer i's link come up: a short loss showed nothing, and its
// end shows nothing either.
func (m Model) peerUp(i int, h *proto.Hello) (Model, tea.Cmd) {
	stale := m.stale(m.peers[i].host)
	m.peers = slices.Clone(m.peers)
	p := &m.peers[i]
	p.up, p.epoch = true, p.epoch+1
	p.redialing, p.answered, p.silent, p.blocked, p.mismatch, p.acts = false, false, false, nil, false, nil
	if stale {
		m.say(p.host + ": connected again")
	}
	cmds := []tea.Cmd{m.silentTick(i)}
	if h != nil {
		var cmd tea.Cmd
		m, cmd = m.peerHello(i, *h)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// peerHello is the hello peer i's service said.
func (m Model) peerHello(i int, h proto.Hello) (Model, tea.Cmd) {
	m.peers = slices.Clone(m.peers)
	p := &m.peers[i]
	p.hello = h
	p.hello.Tmux = remote.HostTmux(p.hello.Tmux)
	if p.mismatch = p.hello.Version != proto.Version; p.mismatch {
		return m, nil // a row with the fix
	}
	return m.checkLogin(p.host)
}

// peerDown is peer i's link not live: lost now, or still lost, blocked, or
// in its first dial.
func (m Model) peerDown(i int, l proto.HostLink) (Model, tea.Cmd) {
	p := m.peers[i]
	other := l.Status == linkBlocked && l.Hello != nil && l.Hello.Version != proto.Version
	var err error = errors.New(l.Why)
	if l.Status == linkBlocked && !other {
		err = remote.BlockedErr(l.Why)
	}
	var cmd tea.Cmd
	if l.Lost && (p.up || !p.lost) {
		m, cmd = m.peerLost(i, err)
	}
	m.peers = slices.Clone(m.peers)
	q := &m.peers[i]
	q.up = false
	q.redialing, q.backoff = l.Redialing || !l.Lost && l.Status != linkBlocked, l.Backoff
	switch {
	case other:
		q.hello, q.mismatch, q.blocked = *l.Hello, true, nil
	case l.Status == linkBlocked:
		q.blocked = err
	default:
		q.blocked, q.mismatch = nil, false
	}
	return m, cmd
}

func (m Model) peerUpdate(pm peerMsg) (tea.Model, tea.Cmd) {
	i := m.peerAt(pm.host)
	if i < 0 {
		return m, nil
	}
	if _, ok := pm.msg.(silentMsg); ok {
		m.peers = slices.Clone(m.peers)
		p := &m.peers[i]
		p.silent = pm.epoch == p.epoch && p.up && !p.answered && !p.mismatch && p.blocked == nil
	}
	return m, nil
}

// peerState is peer i's newest state. On a link that is not live it is
// the last one the service had: its rows show it from when it was taken.
func (m Model) peerState(i int, st proto.State, live bool) (Model, tea.Cmd) {
	m.peers = slices.Clone(m.peers)
	p := &m.peers[i]
	msg := st
	st.History = cmp.Or(st.History, p.st.History)
	st.Found = cmp.Or(st.Found, p.st.Found)
	st.Used = cmp.Or(st.Used, p.st.Used)
	m.noteChanges(p.host, st.Sessions, st.Chains)
	first := !p.have
	m.noteTurnEnds(p.host, p.st.Sessions, !first, st.Sessions)
	at := m.now()
	if !live && !st.At.IsZero() {
		at = st.At
	}
	p.gap = 0
	if p.answered {
		p.gap = at.Sub(p.at)
	}
	m.takeKeysAt(p.st.Sessions, st)
	p.st, p.at, p.have = st, at, true
	if live {
		p.answered, p.silent = true, false
	}
	if p.host == m.watchHost {
		m.watchHeld = ""
	}
	p.cpu.push(st.Machine)
	switch {
	case msg.History != nil:
		p.hist = *msg.History
	case !first:
		p.hist.Append(history.FromSnapshot(st.Snapshot))
	}
	if from := m.whereFrom(p.host); msg.Found != nil || msg.Used != nil || !slices.Equal(from, p.wfrom) {
		p.wrepos, p.wfrom = m.whereRepos(p.host), from
	}
	if m.form != nil && m.form.host == p.host && m.form.whereList() && !m.form.cloneList() {
		f := *m.form
		m.form = &f
		m.refreshWhere(&f, m.whereSelected().path())
	}
	if p.lost && live {
		p.lost, p.backoff = false, 0
		if strings.HasPrefix(m.flash, p.host+": ") {
			m.flash = ""
		}
	}
	m.merge()
	look := m.rememberShells(p.host, st.Sessions)
	m.settle(p.host)
	m.keepSelection()
	next, order := m.queuedOrder(p.host)
	tick := next.waitTick()
	return next, tea.Batch(order, tick, look)
}

// peerOfAct is the peer whose act id is in flight, -1 for none.
func (m Model) peerOfAct(id string) int {
	return slices.IndexFunc(m.peers, func(l link) bool { return slices.Contains(l.acts, id) })
}

// peerResult is the result of an act sent for peer i.
func (m Model) peerResult(i int, r proto.Result) (Model, tea.Cmd) {
	m.peers = slices.Clone(m.peers)
	p := &m.peers[i]
	at := slices.Index(p.acts, r.ActID)
	p.acts = slices.Delete(slices.Clone(p.acts), at, at+1)
	return m.result(r)
}

// peerLost is peer i's link lost: its acts in flight say at once that
// they have no answer. A short loss shows nothing: from staleAfter its
// rows and the key line say so. Its service dials it again.
func (m Model) peerLost(i int, err error) (Model, tea.Cmd) {
	m.peers = slices.Clone(m.peers)
	p := &m.peers[i]
	first := !p.lost
	p.up, p.lost, p.silent = false, true, false
	m = m.roomLost(p.host).lineLost(p.host)
	m, notConfirmed := m.actsLost(p.host)
	if notConfirmed != "" {
		m.sayError(notConfirmed)
	}
	m, answer := m.answerLost(p.host, p.acts)
	p = &m.peers[i]
	news := tea.Batch(m.noAnswer(*p), answer)
	m.batchLost(p.host, p.acts)
	m.goneActs = maps.Clone(m.goneActs)
	if m.goneActs == nil {
		m.goneActs = map[string]bool{}
	}
	for _, id := range p.acts {
		m.goneActs[id] = true
	}
	p.acts = nil
	if blocking(err) {
		// Its row says why: the flash of the host goes.
		p.blocked = err
		if strings.HasPrefix(m.flash, p.host+": ") {
			m.flash = ""
		}
		return m, news
	}
	var stale tea.Cmd
	if first {
		stale = m.staleTick(p.at)
	}
	return m, tea.Batch(news, stale)
}

// peersLost is each live peer lost with the home conn, which carried them.
func (m Model) peersLost(err error) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	for i := range m.peers {
		if m.peers[i].up {
			var cmd tea.Cmd
			m, cmd = m.peerLost(i, err)
			cmds = append(cmds, cmd)
		}
	}
	return m, tea.Batch(cmds...)
}

// noAnswer says at once that l's acts in flight have no answer.
func (m *Model) noAnswer(l link) tea.Cmd {
	n := len(l.acts)
	if n == 0 {
		return nil
	}
	verb := "have"
	if n == 1 {
		verb = "has"
	}
	return m.say(l.host + ": " + plural(n, "act") + " " + verb + " no answer")
}

// reconcile makes peers the console's peers, in their order (R12): a link
// whose host stays is kept, with its state; a dropped one goes, with its
// acts in flight; a new one starts from what the service said of it.
func (m Model) reconcile(peers []Peer) (Model, tea.Cmd) {
	var next []link
	var start []int
	for _, p := range peers {
		if i := m.peerAt(p.Host); i >= 0 {
			next = append(next, m.peers[i])
			continue
		}
		start = append(start, len(next))
		next = append(next, newLink(p))
	}
	var news []tea.Cmd
	for _, l := range m.peers {
		if slices.ContainsFunc(next, func(n link) bool { return n.host == l.host }) {
			continue
		}
		news = append(news, m.noAnswer(l))
		m.batchLost(l.host, l.acts)
		m, _ = m.actsLost(l.host) // the host is gone: its rows go with it
		m.dropLogin(l.host)
	}
	m.peers = next
	for _, i := range start {
		if l, ok := m.known[m.peers[i].host]; ok {
			var cmd tea.Cmd
			m, cmd = m.linkFrom(i, l)
			news = append(news, cmd)
		}
	}
	m.merge()
	m.keepSelection()
	return m, tea.Batch(news...)
}

// closeStreams closes the console's stream to its service.
func (m Model) closeStreams() {
	if m.conn != nil {
		_ = m.conn.Close()
	}
}
