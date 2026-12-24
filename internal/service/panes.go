package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/blox-eng/matchblox/internal/engage"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/transport"
)

var (
	errNotListed   = errors.New("no listed agent session has this id")
	errOutsideTmux = errors.New("the session runs outside tmux")
)

// paneOfPhoneID resolves id only against the listed sessions, so a phone
// can never name a pane that is not an agent's. The id of a failed hand
// off names its pane with no agent in it: the terminal shows what the
// start said.
func (s *Service) paneOfPhoneID(id string) (sample.Session, error) {
	if !proto.IsPhoneID(id) {
		return sample.Session{}, errNotListed
	}
	x, ok := s.sessionOfPhoneID(id)
	if !ok {
		x, ok = s.failedHandoffPane(id)
	}
	if !ok {
		return sample.Session{}, errNotListed
	}
	if x.Pane == "" {
		return sample.Session{}, errOutsideTmux
	}
	return x, nil
}

// outputEvery is how long a stream gathers a pane's output into one
// envelope.
const outputEvery = 16 * time.Millisecond

// ringCap is how much of a stream's output is kept for a resume.
const ringCap = 1 << 20

// sizeWait is how long a stream waits for the phone's size to settle.
const sizeWait = 100 * time.Millisecond

// paneStream is one pane a phone shows, through its own control client.
type paneStream struct {
	id      string
	device  string
	phoneID string
	pane    string // as its server knows it
	use     string // the session's key in the use record
	ctl     *panestream.Ctl
	// sendMu orders the ring and what goes out: a resume replays the ring
	// before any later output.
	sendMu sync.Mutex
	ring   *panestream.Ring
	held   atomic.Int64 // output the pump holds, not yet sent
	keys   chan []byte
	done   chan struct{} // closed when the stream ends
	// cl is the connection the stream sends on, nil while the stream is
	// parked; parked is that park. missed counts the samples in a row
	// without its session. All under streamMu.
	cl     *client
	parked *park
	missed int

	// sized wakes the stream's worker for the latest size, cols x rows.
	sized      chan struct{}
	sizeMu     sync.Mutex
	sizing     *time.Timer // set while a size waits for sizeWait
	cols, rows int
}

// paneKind serves a pane stream's message; they go only to a phone. A
// stream works under ctx, the service's, since it outlives a dropped link;
// a relayed open waits on its host under connCtx, the link's, apart from
// the link's reads.
func (s *Service) paneKind(ctx, connCtx context.Context, cl *client, h proto.Hello, pid int, env proto.Envelope) {
	if env.Kind != proto.KindOpen {
		if cl.phone && env.Kind != proto.KindPing && s.relayedKind(cl, env) {
			return
		}
		var err error
		switch {
		case !cl.phone && !cl.relay:
			err = errors.New("pane streams go only to a phone")
		case env.Kind == proto.KindPing:
			_ = cl.c.Send(proto.KindPong, env.ID, struct{}{})
		case env.Kind == proto.KindInput:
			err = s.paneInput(cl, env.Body)
		case env.Kind == proto.KindSize:
			err = s.paneSize(cl, env.Body)
		case env.Kind == proto.KindClose:
			err = s.paneClose(cl, env.Body)
		}
		if err != nil {
			_ = cl.c.Send(proto.KindError, env.ID, proto.Error{Text: err.Error()})
		}
		return
	}
	var req proto.PaneOpen
	if err := json.Unmarshal(env.Body, &req); err != nil {
		_ = cl.c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Err: "bad open"})
		return
	}
	device := s.phoneOf(h, pid, cl.from)
	if cl.relay {
		// A desk's link opens for the desk's phones: the desk checked
		// that it listed the session, and the session is this machine's.
		device = relayDevice + h.Host
		if req.Host != "" {
			_ = cl.c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Code: proto.CodeNotListed})
			return
		}
	}
	if req.Host = s.hostOf(req.Host); req.Host != "" {
		if !cl.phone {
			_ = cl.c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Code: proto.CodeRefused})
			return
		}
		go s.relayOpen(connCtx, cl, env.ID, device, req)
		return
	}
	if req.Resume != nil && s.resume(cl, env.ID, device, req) {
		return
	}
	if !cl.relay && device != "" && !s.wasListed("", req.ID) {
		_ = cl.c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Code: proto.CodeNotListed})
		return
	}
	opened, st := s.paneOpen(ctx, cl, device, req)
	if err := cl.c.Send(proto.KindOpened, env.ID, opened); err != nil || st == nil {
		return
	}
	go s.pump(ctx, st)
	go s.work(ctx, st)
	go s.followPane(ctx, st)
}

// resume gives cl the parked stream req names when device opened it on the
// same session and its ring still holds all after req's seq: the opened,
// then the missed output, before any later output.
func (s *Service) resume(cl *client, envID, device string, req proto.PaneOpen) bool {
	s.streamMu.Lock()
	st := s.streams[req.Resume.Stream]
	s.streamMu.Unlock()
	if device == "" || st == nil || st.device != device || st.phoneID != req.ID {
		return false
	}
	st.sendMu.Lock()
	defer st.sendMu.Unlock()
	chunks, ok := st.ring.Since(req.Resume.Seq)
	if !ok {
		return false
	}
	s.streamMu.Lock()
	if s.streams[st.id] != st || st.cl != nil {
		s.streamMu.Unlock()
		return false
	}
	st.cl = cl
	cl.streams[st.id] = st
	st.parked.stop()
	st.parked = nil
	s.streamMu.Unlock()
	if cl.c.Send(proto.KindOpened, envID, proto.PaneOpened{Stream: st.id, Resumed: true}) != nil {
		return true
	}
	for _, ch := range chunks {
		if cl.c.Send(proto.KindOutput, "", proto.PaneOutput{Stream: st.id, Seq: ch.Seq, Data: ch.Data}) != nil {
			break
		}
	}
	return true
}

// maxStreams bounds the streams, live or parked, one phone holds: each
// runs a tmux client.
const maxStreams = 8

// streamsOfLocked counts device's streams, live or parked, of this
// machine and relayed.
func (s *Service) streamsOfLocked(device string) int {
	n := 0
	for _, st := range s.streams {
		if st.device == device {
			n++
		}
	}
	for _, rs := range s.relayed {
		if rs.device == device {
			n++
		}
	}
	return n + s.relayOpening[device]
}

// paneOpen opens the listed session the phone names by its phone id; the
// pane is never the wire's.
func (s *Service) paneOpen(ctx context.Context, cl *client, device string, req proto.PaneOpen) (proto.PaneOpened, *paneStream) {
	if device == "" {
		return proto.PaneOpened{Code: proto.CodeRefused}, nil
	}
	tooMany := proto.PaneOpened{Code: proto.CodeFull, Err: fmt.Sprintf("a phone shows at most %d panes at once", maxStreams)}
	s.streamMu.Lock()
	n := s.streamsOfLocked(device)
	s.streamMu.Unlock()
	if n >= maxStreams {
		return tooMany, nil
	}
	// The session first: an ended one is gone whatever this tmux can do.
	x, err := s.paneOfPhoneID(req.ID)
	switch {
	case errors.Is(err, errNotListed):
		return proto.PaneOpened{Code: proto.CodeGone}, nil
	case errors.Is(err, errOutsideTmux):
		return proto.PaneOpened{Code: proto.CodeNoTmux}, nil
	}
	if !panestream.Streams(s.tmuxVersion()) {
		return proto.PaneOpened{Code: proto.CodeTmux}, nil
	}
	server, pane := mux.SplitPane(x.Pane)
	openCtx, cancel := context.WithTimeout(ctx, keysWait)
	defer cancel()
	ctl, err := s.openCtl(openCtx, server, pane)
	if err != nil {
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	if err := s.sizer.Take(openCtx, ctl, pane, req.Cols, req.Rows); err != nil {
		go ctl.Close() // a stalled server holds Close until it runs again
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	snap, err := panestream.Snapshot(openCtx, ctl, pane)
	if err != nil {
		go s.giveBack(context.WithoutCancel(ctx), ctl, pane) // the window goes back after the phone left
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	st := &paneStream{id: hex.EncodeToString(b), device: device, phoneID: req.ID, pane: pane, use: useKey(x), ctl: ctl, ring: panestream.NewRing(ringCap),
		keys: make(chan []byte, inputQueue), sized: make(chan struct{}, 1), done: make(chan struct{}), cl: cl}
	snap.Seq = st.ring.Seq()
	s.streamMu.Lock()
	if s.streamsOfLocked(device) >= maxStreams { // another link of the phone opened meanwhile
		s.streamMu.Unlock()
		go s.giveBack(context.WithoutCancel(ctx), ctl, pane) // the window goes back after the phone left
		return tooMany, nil
	}
	cl.streams[st.id] = st
	s.streams[st.id] = st
	s.streamMu.Unlock()
	if s.Use != nil && req.Resume == nil { // a re-open after a reconnect is no new look
		s.Use.Add(st.use, engage.Look, s.now())
	}
	return proto.PaneOpened{Stream: st.id, Snapshot: &snap}, st
}

// inputQueue is how many inputs a stream holds while its pane takes keys.
const inputQueue = 16

// keysWait bounds one input's send-keys; a pane that takes longer ends
// its stream.
const keysWait = 2 * time.Second

var errNoStream = errors.New("no such stream")

// streamOf is the stream id names among cl's own, never another
// connection's.
func (s *Service) streamOf(cl *client, id string) (*paneStream, error) {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if st, ok := cl.streams[id]; ok {
		return st, nil
	}
	return nil, errNoStream
}

// paneInput queues the phone's bytes for the stream they name, a stream of
// this connection only, so the connection reads on while its pane takes
// them.
func (s *Service) paneInput(cl *client, body json.RawMessage) error {
	var in proto.PaneInput
	if err := json.Unmarshal(body, &in); err != nil {
		return errors.New("bad input")
	}
	st, err := s.streamOf(cl, in.Stream)
	if err != nil {
		return err
	}
	if len(in.Data) > proto.MaxInput {
		return fmt.Errorf("input over %d bytes", proto.MaxInput)
	}
	select {
	case st.keys <- in.Data:
		s.streamed(st.use, in.Data)
		return nil
	default:
		return errors.New("input queue full")
	}
}

// work runs the stream's tmux commands one at a time, so a later size
// always lands after an earlier one. It types each queued input into the
// stream's pane, fixed at open, as one send-keys of hex bytes: no byte can
// end or change the command, and tmux takes the input whole, between any
// other client's. The pane leaves any mode first: the phone shows its live
// screen, so the keys are the program's. It sizes the window to the latest size only. A command
// past keysWait ends the stream.
func (s *Service) work(streamCtx context.Context, st *paneStream) {
	for {
		var keys []byte
		select {
		case <-st.done:
			return
		case keys = <-st.keys:
			if len(keys) == 0 {
				continue
			}
		case <-st.sized:
		}
		select {
		case <-st.done: // a size or keys queued after the end are dropped
			return
		default:
		}
		ctx, cancel := context.WithTimeout(streamCtx, keysWait)
		var err error
		if keys != nil {
			err = st.ctl.Type(ctx, st.pane, keys)
		} else {
			st.sizeMu.Lock()
			cols, rows := st.cols, st.rows
			st.sizeMu.Unlock()
			err = s.resizeWindow(ctx, st.ctl, st.pane, cols, rows)
		}
		cancel()
		if err != nil {
			s.endStream(st, whyEnded(err))
			return
		}
	}
}

// whyEnded tells the phone why a command of its stream failed: tmux past
// its deadline, or the pane gone.
func whyEnded(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "stuck"
	}
	return "gone"
}

// paneSize hands the stream's worker the phone's size once it has settled
// for sizeWait: a rising keyboard sends several.
func (s *Service) paneSize(cl *client, body json.RawMessage) error {
	var in proto.PaneSize
	if err := json.Unmarshal(body, &in); err != nil {
		return errors.New("bad size")
	}
	st, err := s.streamOf(cl, in.Stream)
	if err != nil {
		return err
	}
	st.sizeMu.Lock()
	defer st.sizeMu.Unlock()
	st.cols, st.rows = in.Cols, in.Rows
	if st.sizing == nil {
		st.sizing = time.AfterFunc(sizeWait, func() {
			st.sizeMu.Lock()
			st.sizing = nil
			st.sizeMu.Unlock()
			select {
			case st.sized <- struct{}{}:
			default: // the worker has a size to read already
			}
		})
	}
	return nil
}

// paneClose ends a stream of this connection; the phone that closed it
// needs no ended.
func (s *Service) paneClose(cl *client, body json.RawMessage) error {
	var in proto.PaneClose
	if err := json.Unmarshal(body, &in); err != nil {
		return errors.New("bad close")
	}
	st, err := s.streamOf(cl, in.Stream)
	if err != nil {
		return err
	}
	s.endStream(st, "")
	return nil
}

// followPane asks tmux about the stream's pane each time a window of its
// session changes, and ends the stream once tmux says the pane is dead or
// gone: a missing pane answers with no value, not an error.
func (s *Service) followPane(streamCtx context.Context, st *paneStream) {
	for {
		select {
		case <-st.done:
			return
		case <-st.ctl.Changed():
		}
		ctx, cancel := context.WithTimeout(streamCtx, keysWait)
		dead, err := st.ctl.Run(ctx, "display-message", "-p", "-t", st.pane, "#{pane_dead}")
		cancel()
		if err == nil && strings.TrimSuffix(dead, "\n") == "0" {
			continue
		}
		s.endStream(st, whyEnded(err))
		return
	}
}

// endUnlisted ends each stream whose session the last two samples that
// read tmux did not list: one sample can miss a session for a moment. The
// sample loop only decides; the end runs off it.
func (s *Service) endUnlisted() {
	s.mu.Lock()
	if s.sampleMissedLocked() {
		s.mu.Unlock()
		return
	}
	listed := make(map[string]bool, len(s.cur.Sessions))
	for _, x := range s.cur.Sessions {
		listed[sample.PhoneID(x)] = true
	}
	for _, h := range s.cur.Handoffs { // a stream opened under a hand off's id
		listed[h.ID] = true
	}
	s.mu.Unlock()
	var gone []*paneStream
	s.streamMu.Lock()
	for _, st := range s.streams {
		if listed[st.phoneID] {
			st.missed = 0
			continue
		}
		if st.missed++; st.missed >= 2 {
			gone = append(gone, st)
		}
	}
	s.streamMu.Unlock()
	for _, st := range gone {
		go s.endStream(st, "gone")
	}
}

// pump keeps a stream's output in its ring, gathered per outputEvery and
// numbered on from its snapshot, and sends it while the stream has a
// connection, until its control client ends; a client that ends by itself
// (tmux's %exit) ends the stream. A stream whose phone fell behind gets a
// fresh screen in place of the output it fell behind on.
func (s *Service) pump(ctx context.Context, st *paneStream) {
	defer s.endStream(st, "gone")
	out, paused := st.ctl.Output(), st.ctl.Paused()
	for {
		var b []byte
		behind := false
		select {
		case m, ok := <-out:
			if !ok {
				return
			}
			b = m
			st.held.Store(int64(len(b)))
			gather := time.After(outputEvery)
		more:
			for {
				select {
				case m, ok := <-out:
					if !ok {
						break more
					}
					b = append(b, m...)
					st.held.Store(int64(len(b)))
				case <-paused:
					behind = true
					break more
				case <-gather:
					break more
				}
			}
		case <-paused:
			behind = true
		case <-ctx.Done():
			return
		}
		select {
		case <-paused: // a drop the gather did not see leaves a hole in b
			behind = true
		default:
		}
		if behind {
			st.held.Store(0)
			if err := s.reset(ctx, st); err != nil {
				s.endStream(st, whyEnded(err))
				return
			}
			continue
		}
		st.sendMu.Lock()
		seq := st.ring.Push(b)
		if cl := s.connOf(st); cl != nil {
			_ = cl.c.Send(proto.KindOutput, "", proto.PaneOutput{Stream: st.id, Seq: seq, Data: b}) // a link that fails parks the stream
		}
		st.sendMu.Unlock()
		st.held.Store(0)
	}
}

// reset drops the output st's phone fell behind on and gives it the
// pane's screen afresh. The screen takes a seq of its own, past every
// chunk before it, so no resume from before it can skip what was dropped.
func (s *Service) reset(ctx context.Context, st *paneStream) error {
	runCtx, cancel := context.WithTimeout(ctx, keysWait)
	_, err := st.ctl.Run(runCtx, "refresh-client", "-A", st.pane+":continue")
	cancel()
	if err != nil {
		return err
	}
	snap, err := panestream.Snapshot(ctx, st.ctl, st.pane)
	if err != nil {
		return err
	}
	st.sendMu.Lock()
	defer st.sendMu.Unlock()
	snap.Seq = st.ring.Seq() + 1
	st.ring.Reset(snap.Seq)
	if cl := s.connOf(st); cl != nil {
		_ = cl.c.Send(proto.KindOutput, "", proto.PaneOutput{Stream: st.id, Seq: snap.Seq, Reset: &snap}) // a link that fails parks the stream
	}
	return nil
}

// connOf is the connection st sends on: nil while it is parked or once it
// has ended.
func (s *Service) connOf(st *paneStream) *client {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if s.streams[st.id] != st {
		return nil
	}
	return st.cl
}

// pending is how many bytes of the pane's output wait for the phone.
func (st *paneStream) pending() int { return st.ctl.Pending() + int(st.held.Load()) }

// dropIfSilent closes a phone's connection that holds a stream and sends
// nothing for PaneSilence: the phone pings every 5 s, so its link is gone.
func (s *Service) dropIfSilent(cl *client) (stop func() bool) {
	if !cl.phone {
		return func() bool { return false }
	}
	return s.afterFunc(proto.PaneSilence, func() {
		s.streamMu.Lock()
		n := len(cl.streams) + len(cl.relays)
		s.streamMu.Unlock()
		if n > 0 {
			cl.c.Close()
		}
	})
}

// park is one wait of a stream for its phone; stop ends its grace.
type park struct{ stop func() bool }

// parkStreams keeps a gone connection's streams for PaneGrace, so their
// phone can resume them; then each ends and gives its window back.
func (s *Service) parkStreams(cl *client) {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	for id, st := range cl.streams {
		delete(cl.streams, id)
		p := &park{}
		p.stop = s.afterFunc(proto.PaneGrace, func() { s.endParked(st, p) })
		st.cl, st.parked = nil, p
	}
}

// endParked ends st while it is still in park p: a grace that fired late
// ends no later park.
func (s *Service) endParked(st *paneStream, p *park) {
	s.streamMu.Lock()
	ok := st.parked == p && s.unlistLocked(st)
	s.streamMu.Unlock()
	if ok {
		s.giveBack(context.Background(), st.ctl, st.pane)
	}
}

// giveBack gives a stream's window back within keysWait and ends its
// control client.
func (s *Service) giveBack(ctx context.Context, ctl *panestream.Ctl, pane string) {
	ctx, cancel := context.WithTimeout(ctx, keysWait)
	_ = s.sizer.Give(ctx, ctl, pane)
	cancel()
	ctl.Close()
}

// unlistLocked drops st from both tables and stops its grace; false when
// it has ended already.
func (s *Service) unlistLocked(st *paneStream) bool {
	if s.streams[st.id] != st {
		return false
	}
	delete(s.streams, st.id)
	if st.cl != nil {
		delete(st.cl.streams, st.id)
	}
	if st.parked != nil {
		st.parked.stop()
		st.parked = nil
	}
	close(st.done)
	return true
}

// sendWait bounds one send to a phone; a link that takes longer is gone.
const sendWait = 10 * time.Second

// phoneConn closes a phone's connection when a send takes past sendWait,
// which parks its streams: a link that died mid-send would hold them, and
// their windows, for as long as the kernel keeps the socket.
type phoneConn struct {
	transport.Conn
	afterFunc func(time.Duration, func()) func() bool
}

func (c phoneConn) Send(kind proto.Kind, id string, body any) error {
	stop := c.afterFunc(sendWait, func() { c.Close() })
	defer stop()
	return c.Conn.Send(kind, id, body)
}

// endedWait bounds the ended a phone is told.
const endedWait = 2 * time.Second

// endStream drops st from both tables, tells its phone why unless why is
// empty or the stream is parked, and then gives its window back in the
// background: a stalled tmux holds up neither its caller nor the phone's
// link, which a close runs on.
func (s *Service) endStream(st *paneStream, why string) {
	s.streamMu.Lock()
	cl := st.cl
	ok := s.unlistLocked(st)
	s.streamMu.Unlock()
	if !ok {
		return
	}
	if why != "" && cl != nil {
		sent := make(chan struct{})
		go func() {
			st.sendMu.Lock() // after a replay under way
			_ = cl.c.Send(proto.KindEnded, "", proto.PaneEnded{Stream: st.id, Why: why})
			st.sendMu.Unlock()
			close(sent)
		}()
		select {
		case <-sent:
		case <-time.After(endedWait):
			cl.c.Close() // a phone that reads nothing more is gone
		}
	}
	go s.giveBack(context.Background(), st.ctl, st.pane)
}
