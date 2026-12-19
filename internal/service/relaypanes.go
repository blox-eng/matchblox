package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// relayDevice names a desk's link on the host it reaches, as a phone's
// pairing names the phone: its streams resume only on that link's desk.
const relayDevice = "relay:"

// relayOpenWait bounds a relayed open: the host's own open has its own.
const relayOpenWait = 10 * time.Second

// relayStream is a pane of another machine a phone shows through the
// desk. The desk keeps what the host sent in its own ring, numbered as
// the phone knows it, so a phone that drops resumes here, and a link to
// the host that drops resumes there.
type relayStream struct {
	id, host, phoneID, device string
	kick                      chan struct{}

	mu sync.Mutex
	// remote is the stream's id on the host; off turns its numbers into
	// the phone's, after the host gave a new stream a fresh screen.
	remote string
	off    uint64
	ring   *panestream.Ring
	// reset is a fresh screen the phone has not had yet.
	reset *proto.PaneOutput
	// cl is the phone's connection, nil while it is parked; live: it has
	// its opened, and sent is the last seq it got.
	cl         *client
	live       bool
	sent       uint64
	parked     *park
	cols, rows int
	// ending: the stream is done; why, when not "", goes to the phone.
	ending bool
	why    string
}

func newRelayStream(host, phoneID, device string, cols, rows int) *relayStream {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	return &relayStream{id: hex.EncodeToString(b), host: host, phoneID: phoneID, device: device,
		kick: make(chan struct{}, 1), ring: panestream.NewRing(ringCap), cols: cols, rows: rows}
}

func (rs *relayStream) wake() {
	select {
	case rs.kick <- struct{}{}:
	default:
	}
}

// opened takes the host's answer to an open of rs: its first, a resume
// after a lost link, or a new stream with a fresh screen when the host
// could not resume.
func (rs *relayStream) opened(o proto.PaneOpened) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	switch {
	case o.Resumed:
	case rs.remote == "":
		if o.Snapshot != nil {
			rs.ring.Reset(o.Snapshot.Seq)
		}
	case o.Snapshot != nil:
		seq := rs.ring.Seq() + 1
		rs.ring.Reset(seq)
		rs.off = seq - o.Snapshot.Seq
		snap := *o.Snapshot
		snap.Seq = seq
		rs.reset = &proto.PaneOutput{Stream: rs.id, Seq: seq, Reset: &snap}
	}
	rs.remote = o.Stream
	rs.wake()
}

// output keeps one output of the host's stream, numbered as the phone's.
func (rs *relayStream) output(o proto.PaneOutput) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	seq := o.Seq + rs.off
	if o.Reset != nil {
		rs.ring.Reset(seq)
		snap := *o.Reset
		snap.Seq = seq
		rs.reset = &proto.PaneOutput{Stream: rs.id, Seq: seq, Reset: &snap}
	} else {
		if seq != rs.ring.Seq()+1 {
			rs.ring.Reset(seq - 1) // never on a link that keeps its order
		}
		rs.ring.Push(o.Data)
	}
	rs.wake()
}

// resumeOpen is the open that resumes rs on the host after a lost link.
func (rs *relayStream) resumeOpen() proto.PaneOpen {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return proto.PaneOpen{ID: rs.phoneID, Cols: rs.cols, Rows: rs.rows,
		Resume: &proto.PaneResume{Stream: rs.remote, Seq: rs.ring.Seq() - rs.off}}
}

// relayPump sends rs's phone what the host sent, in order, until rs ends.
// It alone sends rs's output, so a slow phone holds up no link.
func (s *Service) relayPump(rs *relayStream) {
	for range rs.kick {
		rs.mu.Lock()
		cl := rs.cl
		if !rs.live {
			cl = nil
		}
		var out []proto.PaneOutput
		behind := false
		if cl != nil {
			if rs.reset != nil {
				out = append(out, *rs.reset)
				rs.sent, rs.reset = rs.reset.Seq, nil
			}
			chunks, ok := rs.ring.Since(rs.sent)
			behind = !ok
			for _, ch := range chunks {
				out = append(out, proto.PaneOutput{Stream: rs.id, Seq: ch.Seq, Data: ch.Data})
				rs.sent = ch.Seq
			}
		}
		ending, why := rs.ending, rs.why
		rs.mu.Unlock()
		for _, o := range out {
			if cl.c.Send(proto.KindOutput, "", o) != nil {
				break // the phone's link parks the stream
			}
		}
		if behind && !ending {
			s.endRelayed(rs, "stuck", true) // the desk keeps no screen to start it again
			continue
		}
		if ending {
			if why != "" && cl != nil {
				_ = cl.c.Send(proto.KindEnded, "", proto.PaneEnded{Stream: rs.id, Why: why})
			}
			return
		}
	}
}

// endRelayed ends rs and tells its phone why, unless why is "". closeHost
// closes the host's stream too; a host that ended it has none.
func (s *Service) endRelayed(rs *relayStream, why string, closeHost bool) {
	s.streamMu.Lock()
	if s.relayed[rs.id] != rs {
		s.streamMu.Unlock()
		return
	}
	delete(s.relayed, rs.id)
	rs.mu.Lock()
	if rs.cl != nil {
		delete(rs.cl.relays, rs.id)
	}
	if rs.parked != nil {
		rs.parked.stop()
		rs.parked = nil
	}
	rs.ending, rs.why = true, why
	remote := rs.remote
	rs.mu.Unlock()
	s.streamMu.Unlock()
	rs.wake()
	if l := s.hostLinks(); l != nil {
		l.unstream(rs.host, remote, closeHost)
	}
}

func (s *Service) hostLinks() *HostLinks {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.links
}

// parkRelayed parks cl's relayed streams when its connection ends: each
// keeps taking the host's output for proto.PaneGrace.
func (s *Service) parkRelayed(cl *client) {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	for id, rs := range cl.relays {
		delete(cl.relays, id)
		p := &park{}
		p.stop = s.afterFunc(proto.PaneGrace, func() { s.endParkedRelay(rs, p) })
		rs.mu.Lock()
		rs.cl, rs.live, rs.parked = nil, false, p
		rs.mu.Unlock()
	}
}

func (s *Service) endParkedRelay(rs *relayStream, p *park) {
	rs.mu.Lock()
	still := rs.parked == p
	rs.mu.Unlock()
	if still {
		s.endRelayed(rs, "", true)
	}
}

// relayOpen opens, for a phone, a session the desk listed on another
// machine, through the desk's link to it. ctx is the phone's link.
func (s *Service) relayOpen(ctx context.Context, cl *client, envID, device string, req proto.PaneOpen) {
	send := func(o proto.PaneOpened) { _ = cl.c.Send(proto.KindOpened, envID, o) }
	host := req.Host
	if device == "" {
		send(proto.PaneOpened{Code: proto.CodeRefused})
		return
	}
	if !s.wasListed(host, req.ID) {
		send(proto.PaneOpened{Code: proto.CodeNotListed})
		return
	}
	sessions, live := s.sessionsOn(host)
	if !live {
		send(proto.PaneOpened{Err: host + " is not reachable now"})
		return
	}
	found := false
	for _, x := range sessions {
		found = found || sample.PhoneID(x) == req.ID
	}
	if !found {
		send(proto.PaneOpened{Code: proto.CodeGone})
		return
	}
	if req.Resume != nil && s.relayResume(cl, envID, device, req) {
		return
	}
	s.streamMu.Lock()
	full := s.streamsOfLocked(device) >= maxStreams
	if !full {
		if s.relayOpening == nil {
			s.relayOpening = map[string]int{}
		}
		s.relayOpening[device]++
	}
	s.streamMu.Unlock()
	if full {
		send(proto.PaneOpened{Code: proto.CodeFull, Err: fmt.Sprintf("a phone shows at most %d panes at once", maxStreams)})
		return
	}
	opening := true
	defer func() {
		if opening {
			s.streamMu.Lock()
			s.openedLocked(device)
			s.streamMu.Unlock()
		}
	}()
	l := s.hostLinks()
	if l == nil {
		send(proto.PaneOpened{Code: proto.CodeNotListed})
		return
	}
	rs := newRelayStream(host, req.ID, device, req.Cols, req.Rows)
	openCtx, cancel := context.WithTimeout(ctx, relayOpenWait)
	o := l.open(openCtx, host, proto.PaneOpen{ID: req.ID, Cols: req.Cols, Rows: req.Rows}, rs)
	cancel()
	if o.Code == proto.CodeRefused {
		// Its matchblox opens panes for a phone only: a release before
		// the desk carried them.
		o.Err = "Update matchblox on " + host + " to open its sessions"
	}
	if o.Stream == "" {
		send(o)
		return
	}
	s.streamMu.Lock()
	s.openedLocked(device)
	opening = false
	if ctx.Err() != nil { // the phone's link ended and parked its streams
		s.streamMu.Unlock()
		l.unstream(host, o.Stream, true)
		return
	}
	s.relayed[rs.id] = rs
	cl.relays[rs.id] = rs
	rs.mu.Lock()
	rs.cl = cl
	rs.mu.Unlock()
	s.streamMu.Unlock()
	go s.relayPump(rs)
	o.Stream = rs.id
	send(o)
	rs.mu.Lock()
	rs.live = true
	if o.Snapshot != nil {
		rs.sent = o.Snapshot.Seq
	}
	rs.mu.Unlock()
	rs.wake()
}

// openedLocked ends one of device's relayed opens that wait on their host.
func (s *Service) openedLocked(device string) {
	if s.relayOpening[device]--; s.relayOpening[device] <= 0 {
		delete(s.relayOpening, device)
	}
}

// relayResume gives cl the parked relayed stream req names, when device
// opened it on the same session and the desk still holds all the phone
// missed: the opened, then the missed output, before any later output.
func (s *Service) relayResume(cl *client, envID, device string, req proto.PaneOpen) bool {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	rs := s.relayed[req.Resume.Stream]
	if rs == nil || rs.device != device || rs.phoneID != req.ID || rs.host != req.Host {
		return false
	}
	rs.mu.Lock()
	if rs.cl != nil || rs.ending {
		rs.mu.Unlock()
		return false
	}
	if _, ok := rs.ring.Since(req.Resume.Seq); !ok && rs.reset == nil {
		rs.mu.Unlock()
		return false
	}
	rs.parked.stop()
	rs.parked, rs.cl, rs.sent = nil, cl, req.Resume.Seq
	rs.mu.Unlock()
	cl.relays[rs.id] = rs
	go func() {
		_ = cl.c.Send(proto.KindOpened, envID, proto.PaneOpened{Stream: rs.id, Resumed: true})
		rs.mu.Lock()
		rs.live = rs.cl == cl
		rs.mu.Unlock()
		rs.wake()
	}()
	return true
}

// relayedKind sends a phone's keys, size or close on to the host of its
// relayed stream; false when the stream is none of cl's relayed ones.
func (s *Service) relayedKind(cl *client, env proto.Envelope) bool {
	var ref struct {
		Stream string `json:"stream"`
	}
	if json.Unmarshal(env.Body, &ref) != nil {
		return false
	}
	s.streamMu.Lock()
	rs := cl.relays[ref.Stream]
	s.streamMu.Unlock()
	if rs == nil {
		return false
	}
	l := s.hostLinks()
	rs.mu.Lock()
	remote := rs.remote
	rs.mu.Unlock()
	var err error
	switch env.Kind {
	case proto.KindInput:
		var in proto.PaneInput
		switch {
		case json.Unmarshal(env.Body, &in) != nil:
			err = errors.New("bad input")
		case len(in.Data) > proto.MaxInput:
			err = fmt.Errorf("input over %d bytes", proto.MaxInput)
		default:
			in.Stream = remote
			l.pane(rs.host, proto.KindInput, in)
		}
	case proto.KindSize:
		var in proto.PaneSize
		if json.Unmarshal(env.Body, &in) != nil {
			err = errors.New("bad size")
			break
		}
		rs.mu.Lock()
		rs.cols, rs.rows = in.Cols, in.Rows
		rs.mu.Unlock()
		in.Stream = remote
		l.pane(rs.host, proto.KindSize, in)
	case proto.KindClose:
		s.endRelayed(rs, "", true)
	}
	if err != nil {
		_ = cl.c.Send(proto.KindError, env.ID, proto.Error{Text: err.Error()})
	}
	return true
}

// openWait is a relayed open the host owes its opened.
type openWait struct {
	got chan proto.PaneOpened
	rs  *relayStream
}

// open sends req to host's service for rs and waits for its opened. The
// stream's output goes to rs from the opened on.
func (l *HostLinks) open(ctx context.Context, host string, req proto.PaneOpen, rs *relayStream) proto.PaneOpened {
	l.mu.Lock()
	k, ok := l.links[host]
	if !ok {
		l.mu.Unlock()
		return proto.PaneOpened{Code: proto.CodeNotListed}
	}
	if k.conn == nil {
		l.mu.Unlock()
		return proto.PaneOpened{Err: host + " is not reachable now"}
	}
	id, got := l.openFor(k, rs)
	c := k.conn
	l.mu.Unlock()
	req.Host = ""
	if c.Send(proto.KindOpen, id, req) != nil {
		l.unopen(k, id)
		return proto.PaneOpened{Err: host + " is not reachable: the link ended"}
	}
	select {
	case o := <-got:
		return o
	case <-ctx.Done():
		l.unopen(k, id)
		return proto.PaneOpened{Err: host + " did not open it in time"}
	}
}

// openFor is a new relayed open id on k and where its opened comes. l.mu
// is held.
func (l *HostLinks) openFor(k *hostLink, rs *relayStream) (string, chan proto.PaneOpened) {
	l.seq++
	id := "open-" + strconv.FormatUint(l.seq, 10)
	got := make(chan proto.PaneOpened, 1)
	k.opens[id] = &openWait{got: got, rs: rs}
	return id, got
}

func (l *HostLinks) unopen(k *hostLink, id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(k.opens, id)
}

// paneOpened passes the host's opened to its asker. A stream it opened
// takes the host's output from here on, before any of it is read.
func (l *HostLinks) paneOpened(k *hostLink, env proto.Envelope) {
	var o proto.PaneOpened
	if json.Unmarshal(env.Body, &o) != nil {
		return
	}
	l.mu.Lock()
	w := k.opens[env.ID]
	delete(k.opens, env.ID)
	if w != nil && o.Stream != "" {
		for remote, rs := range k.streams {
			if rs == w.rs {
				delete(k.streams, remote)
			}
		}
		k.streams[o.Stream] = w.rs
		w.rs.opened(o)
	}
	l.mu.Unlock()
	if w != nil {
		w.got <- o
	}
}

// paneShown passes an output or an ended of the host's stream to the
// phone's.
func (l *HostLinks) paneShown(k *hostLink, env proto.Envelope, end func(*relayStream, string)) {
	switch env.Kind {
	case proto.KindOutput:
		var o proto.PaneOutput
		if json.Unmarshal(env.Body, &o) != nil {
			return
		}
		l.mu.Lock()
		rs := k.streams[o.Stream]
		l.mu.Unlock()
		if rs != nil {
			rs.output(o)
		}
	case proto.KindEnded:
		var e proto.PaneEnded
		if json.Unmarshal(env.Body, &e) != nil {
			return
		}
		l.mu.Lock()
		rs := k.streams[e.Stream]
		delete(k.streams, e.Stream)
		l.mu.Unlock()
		if rs != nil && end != nil {
			end(rs, e.Why)
		}
	}
}

// pane sends a phone's keys or size on to host, when its link is live.
func (l *HostLinks) pane(host string, kind proto.Kind, body any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	var c interface {
		Send(proto.Kind, string, any) error
	}
	if k, ok := l.links[host]; ok && k.conn != nil {
		c = k.conn
	}
	l.mu.Unlock()
	if c != nil {
		_ = c.Send(kind, "", body) // a lost link drops it, as a lost phone link does
	}
}

// unstream forgets host's stream remote, and closes it there when
// closeHost.
func (l *HostLinks) unstream(host, remote string, closeHost bool) {
	l.mu.Lock()
	k, ok := l.links[host]
	if !ok || remote == "" {
		l.mu.Unlock()
		return
	}
	delete(k.streams, remote)
	c := k.conn
	l.mu.Unlock()
	if closeHost && c != nil {
		go c.Send(proto.KindClose, "", proto.PaneClose{Stream: remote}) //nolint:errcheck // a lost link parks it, and its grace ends it
	}
}

// reopen asks host again, after a new link, for each stream it showed:
// a resume, or a fresh screen. A stream it no longer has ends.
func (l *HostLinks) reopen(k *hostLink, c relayConn, end func(*relayStream, string)) {
	for _, rs := range k.streams {
		id, got := l.openFor(k, rs)
		go func() {
			if c.Send(proto.KindOpen, id, rs.resumeOpen()) != nil {
				return // the link ended: the next one asks again
			}
			if o := <-got; o.Stream == "" && o.Err != k.link.Name+" is not reachable: the link ended" && end != nil {
				l.mu.Lock()
				for remote, x := range k.streams {
					if x == rs {
						delete(k.streams, remote)
					}
				}
				l.mu.Unlock()
				end(rs, "gone")
			}
		}()
	}
}

// takeStreams forgets each phone stream k shows, and gives them. l.mu is
// held.
func (l *HostLinks) takeStreams(k *hostLink) []*relayStream {
	var out []*relayStream
	for remote, rs := range k.streams {
		delete(k.streams, remote)
		if !slices.Contains(out, rs) {
			out = append(out, rs)
		}
	}
	if k.lost != nil {
		k.lost.stop()
		k.lost = nil
	}
	return out
}

// endStreams ends each of streams, telling its phone the host's name and
// why. l.mu is not held.
func (l *HostLinks) endStreams(streams []*relayStream, why string) {
	for _, rs := range streams {
		if l.endStream != nil {
			l.endStream(rs, rs.host+" "+why)
		}
	}
}

// afterLocked is l.afterFunc, or time.AfterFunc. l.mu is held.
func (l *HostLinks) afterLocked(d time.Duration, f func()) func() bool {
	if l.afterFunc != nil {
		return l.afterFunc(d, f)
	}
	return time.AfterFunc(d, f).Stop
}

// relayConn is what reopen sends on.
type relayConn interface {
	Send(proto.Kind, string, any) error
}

// unlinkedOpens refuses each open that waits on k's lost link. l.mu is
// held.
func (l *HostLinks) unlinkedOpens(k *hostLink) {
	for _, w := range k.opens {
		w.got <- proto.PaneOpened{Err: k.link.Name + " is not reachable: the link ended"}
	}
	k.opens = map[string]*openWait{}
}

// relayChatQueue is the most batches the desk holds for a phone that does
// not read its relayed chat. A host sends at most one batch per two polls
// of 100 ms, so it is some 13 s of a phone that reads nothing; a resume
// reads the tail again, so ending the chat loses the phone nothing.
const relayChatQueue = 64

// relayChat is a chat of another machine a phone shows through the desk.
// Its pump alone sends the phone what the host sent, in order, so a slow
// phone holds up no link. It ends with the phone's connection.
type relayChat struct {
	id, host, device string
	openID           string // the phone's open's envelope id
	cl               *client
	ctx              context.Context
	cancel           context.CancelFunc
	kick             chan struct{}

	mu sync.Mutex
	// remote is the stream's id on the host, "" until it opened; q is
	// what the pump has yet to send, each under its envelope id; behind:
	// q passed relayChatQueue, and the chat ends.
	remote string
	q      []chatOut
	behind bool
	// answered: the phone got its open's reply. Only the pump uses it.
	answered bool
	// fellBehind ends the chat when q passes relayChatQueue.
	fellBehind func()
}

type chatOut struct {
	envID string
	e     proto.ChatEntries
}

// put queues e for the phone, under the phone's stream id.
func (rc *relayChat) put(envID string, e proto.ChatEntries) {
	if e.Stream != "" {
		e.Stream = rc.id
	}
	rc.mu.Lock()
	if rc.behind {
		rc.mu.Unlock()
		return
	}
	rc.q = append(rc.q, chatOut{envID, e})
	if len(rc.q) > relayChatQueue {
		rc.behind = true
		full := chatOut{"", proto.ChatEntries{Stream: rc.id, Code: proto.CodeFull, Err: "this chat fell behind · open it again"}}
		if rc.q[0].envID == rc.openID { // the open's reply is not out yet: this is it
			full.envID, full.e.Stream = rc.openID, ""
		}
		rc.q = []chatOut{full}
		go rc.fellBehind() // put may run under the links' lock
	}
	rc.mu.Unlock()
	select {
	case rc.kick <- struct{}{}:
	default:
	}
}

// relayChatOpen opens, for a phone, a chat the desk listed on another
// machine, through the desk's link to it. The phone's checks are made
// here: chatKind's, then the listing; the host's own come after.
func (s *Service) relayChatOpen(connCtx context.Context, cl *client, device, host string, env proto.Envelope, req proto.ChatResume, reply func(proto.ChatEntries)) {
	if !s.wasListed(host, req.ID) {
		reply(proto.ChatEntries{Code: proto.CodeNotListed})
		return
	}
	link, live := s.hostLinkOf(host)
	if !live {
		reply(proto.ChatEntries{Err: host + " is not reachable now"})
		return
	}
	if !slices.ContainsFunc(link.State.Sessions, func(x sample.Session) bool { return sample.PhoneID(x) == req.ID }) {
		reply(proto.ChatEntries{Code: proto.CodeGone})
		return
	}
	if link.Hello == nil || !link.Hello.ReadsChat() {
		reply(proto.ChatEntries{Code: proto.CodeOld})
		return
	}
	l := s.hostLinks()
	// The open holds its slot of the cap while it waits on the host.
	s.streamMu.Lock()
	if s.chatsOfLocked(cl) >= maxStreams {
		s.streamMu.Unlock()
		reply(proto.ChatEntries{Code: proto.CodeFull, Err: fmt.Sprintf("a phone shows at most %d chats at once", maxStreams)})
		return
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	rc := &relayChat{id: hex.EncodeToString(b), host: host, device: device, openID: env.ID, cl: cl, kick: make(chan struct{}, 1)}
	rc.ctx, rc.cancel = context.WithCancel(connCtx)
	rc.fellBehind = func() { s.endRelayChat(rc) }
	s.relayChats[rc.id] = rc
	s.streamMu.Unlock()
	go s.relayChatPump(rc)
	go func() {
		openCtx, cancel := context.WithTimeout(rc.ctx, relayOpenWait)
		defer cancel()
		req.Host = ""
		e, queued := l.chatOpen(openCtx, host, env.Kind, req, rc, env.ID)
		switch {
		case !queued:
			rc.put(env.ID, e)
			rc.cancel()
		case e.Stream == "":
			rc.cancel()
		case rc.ctx.Err() != nil: // it ended before the host's stream was known
			l.unchat(host, e.Stream)
		}
	}()
}

// hostLinkOf is host's link, and true when it is live with a state.
func (s *Service) hostLinkOf(host string) (proto.HostLink, bool) {
	for _, l := range s.hostsState().Hosts {
		if l.Name == host {
			return l, l.Status == linkLive && l.State != nil
		}
	}
	return proto.HostLink{}, false
}

// relayChatPump sends rc's phone what the host sent until rc ends. A phone
// no longer paired gets one refusal and nothing after it; the pairing is
// checked before each send and once a chat.MovedEvery.
func (s *Service) relayChatPump(rc *relayChat) {
	defer s.endRelayChat(rc)
	tick := time.NewTicker(chat.MovedEvery)
	defer tick.Stop()
	for {
		ended := false
		select {
		case <-rc.ctx.Done():
			ended = true
		case <-rc.kick:
		case <-tick.C:
		}
		rc.mu.Lock()
		out := rc.q
		rc.q = nil
		rc.mu.Unlock()
		if !s.pairedPhone(rc.device) {
			// An open still waiting gets its answer under its own id.
			refused := proto.ChatEntries{Code: proto.CodeRefused, Err: notPaired}
			envID := rc.openID
			if rc.answered {
				refused.Stream, envID = rc.id, ""
			}
			_ = rc.cl.c.Send(proto.KindChatEntries, envID, refused)
			return
		}
		for _, o := range out {
			rc.answered = rc.answered || o.envID == rc.openID
			_ = rc.cl.c.Send(proto.KindChatEntries, o.envID, o.e) // a link that fails ends the connection
		}
		if ended {
			return
		}
	}
}

// endRelayChat ends rc and its stream on the host.
func (s *Service) endRelayChat(rc *relayChat) {
	s.streamMu.Lock()
	if s.relayChats[rc.id] != rc {
		s.streamMu.Unlock()
		return
	}
	delete(s.relayChats, rc.id)
	s.streamMu.Unlock()
	rc.cancel()
	rc.mu.Lock()
	remote := rc.remote
	rc.mu.Unlock()
	if l := s.hostLinks(); l != nil && remote != "" {
		l.unchat(rc.host, remote)
	}
}

// relayChatOf is the relayed chat id names among cl's own.
func (s *Service) relayChatOf(cl *client, id string) *relayChat {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if rc := s.relayChats[id]; rc != nil && rc.cl == cl {
		return rc
	}
	return nil
}

// relayChatPage sends a phone's page of its relayed chat on to the host;
// false when the stream is none of cl's relayed chats.
func (s *Service) relayChatPage(cl *client, envID string, req proto.ChatOlder) bool {
	rc := s.relayChatOf(cl, req.Stream)
	if rc == nil {
		return false
	}
	rc.mu.Lock()
	req.Stream = rc.remote
	rc.mu.Unlock()
	if req.Stream == "" || !s.hostLinks().chatPage(rc.host, req, rc, envID) {
		rc.put(envID, proto.ChatEntries{Stream: rc.id, Err: rc.host + " is not reachable now"})
	}
	return true
}

// chatWait is a chat open or page a host owes a reply: it goes to rc's
// phone under envID. An open's reply goes to got too.
type chatWait struct {
	rc    *relayChat
	envID string
	got   chan proto.ChatEntries
}

// askChat sends body as kind to host for rc. l.mu is not held.
func (l *HostLinks) askChat(host string, kind proto.Kind, body any, a *chatWait) (id string, k *hostLink, ok bool) {
	l.mu.Lock()
	k, ok = l.links[host]
	if !ok || k.conn == nil {
		l.mu.Unlock()
		return "", nil, false
	}
	l.seq++
	id = "chat-" + strconv.FormatUint(l.seq, 10)
	k.chatAsks[id] = a
	c := k.conn
	l.mu.Unlock()
	if c.Send(kind, id, body) != nil {
		l.unask(k, id)
		return "", nil, false
	}
	return id, k, true
}

// unask forgets k's chat ask id: false when its reply came first.
func (l *HostLinks) unask(k *hostLink, id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := k.chatAsks[id]
	delete(k.chatAsks, id)
	return ok
}

// chatOpen sends a phone's chat open on to host for rc, and gives the
// host's first reply. queued: that reply went to rc's phone; else it is
// the desk's own, for the phone.
func (l *HostLinks) chatOpen(ctx context.Context, host string, kind proto.Kind, req proto.ChatResume, rc *relayChat, envID string) (e proto.ChatEntries, queued bool) {
	got := make(chan proto.ChatEntries, 1)
	id, k, ok := l.askChat(host, kind, req, &chatWait{rc: rc, envID: envID, got: got})
	if !ok {
		return proto.ChatEntries{Err: host + " is not reachable: the link ended"}, false
	}
	select {
	case e := <-got:
		return e, true
	case <-ctx.Done():
		if l.unask(k, id) {
			return proto.ChatEntries{Err: host + " did not open it in time"}, false
		}
		return <-got, true
	}
}

// chatPage sends a phone's page of rc on to host; its reply goes to the
// phone under envID.
func (l *HostLinks) chatPage(host string, req proto.ChatOlder, rc *relayChat, envID string) bool {
	_, _, ok := l.askChat(host, proto.KindChatOlder, req, &chatWait{rc: rc, envID: envID})
	return ok
}

// chatShown passes the host's chat entries to the phone whose chat they
// are. A stream the desk does not know is closed on the host: an open
// that came too late, or a chat that ended meanwhile.
func (l *HostLinks) chatShown(k *hostLink, env proto.Envelope) {
	var e proto.ChatEntries
	if json.Unmarshal(env.Body, &e) != nil {
		return
	}
	l.mu.Lock()
	var rc *relayChat
	a := k.chatAsks[env.ID]
	if env.ID != "" && a != nil {
		delete(k.chatAsks, env.ID)
		rc = a.rc
		if a.got != nil && e.Stream != "" {
			k.chats[e.Stream] = rc
			rc.mu.Lock()
			rc.remote = e.Stream
			rc.mu.Unlock()
		}
	} else {
		rc = k.chats[e.Stream]
	}
	c := k.conn
	l.mu.Unlock()
	switch {
	case a != nil:
		rc.put(a.envID, e)
		if a.got != nil {
			a.got <- e
		}
	case rc != nil:
		rc.put("", e)
	case e.Stream != "" && c != nil:
		go c.Send(proto.KindChatClose, "", proto.ChatClose{Stream: e.Stream}) //nolint:errcheck // a lost link ends it there
	}
}

// unchat forgets host's chat stream remote and closes it there.
func (l *HostLinks) unchat(host, remote string) {
	l.mu.Lock()
	k, ok := l.links[host]
	if !ok {
		l.mu.Unlock()
		return
	}
	delete(k.chats, remote)
	c := k.conn
	l.mu.Unlock()
	if c != nil {
		go c.Send(proto.KindChatClose, "", proto.ChatClose{Stream: remote}) //nolint:errcheck // a lost link ends it there
	}
}

// unlinkedChats ends each chat k's lost link showed, and answers each ask
// it owed: the host's chat streams ended with the link. l.mu is held.
func (l *HostLinks) unlinkedChats(k *hostLink) {
	lost := proto.ChatEntries{Err: k.link.Name + " is not reachable: the link ended"}
	for id, a := range k.chatAsks {
		delete(k.chatAsks, id)
		e := lost
		if a.got == nil {
			e.Stream = a.rc.id
		}
		a.rc.put(a.envID, e)
		if a.got != nil {
			a.got <- e
		}
	}
	for remote, rc := range k.chats {
		delete(k.chats, remote)
		rc.mu.Lock()
		rc.remote = ""
		rc.mu.Unlock()
		e := lost
		e.Stream = rc.id
		rc.put("", e)
		rc.cancel()
	}
}
