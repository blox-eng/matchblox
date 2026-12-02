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
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

var (
	errNotListed   = errors.New("no listed agent session has this id")
	errOutsideTmux = errors.New("the session runs outside tmux")
)

// paneOfPhoneID resolves id only against the listed sessions, so a phone
// can never name a pane that is not an agent's.
func (s *Service) paneOfPhoneID(id string) (sample.Session, error) {
	if !proto.IsPhoneID(id) {
		return sample.Session{}, errNotListed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.cur.Sessions {
		if sample.PhoneID(x) != id {
			continue
		}
		if x.Pane == "" {
			return sample.Session{}, errOutsideTmux
		}
		return x, nil
	}
	return sample.Session{}, errNotListed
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
	ctl     *panestream.Ctl
	ring    *panestream.Ring
	keys    chan []byte
	done    chan struct{} // closed when the stream ends
	// cl is the connection the stream sends on; missed counts the samples
	// in a row without its session. Both under streamMu.
	cl     *client
	missed int

	// sized wakes the stream's worker for the latest size, cols x rows.
	sized      chan struct{}
	sizeMu     sync.Mutex
	sizing     *time.Timer // set while a size waits for sizeWait
	cols, rows int
}

// paneKind serves a pane stream's message; they go only to a phone. Keys
// are typed under connCtx, the connection's context.
func (s *Service) paneKind(ctx, connCtx context.Context, cl *client, h proto.Hello, pid int, env proto.Envelope) {
	if env.Kind != proto.KindOpen {
		var err error
		switch {
		case !cl.phone:
			err = errors.New("pane streams go only to a phone")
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
	opened, st := s.paneOpen(ctx, cl, h, pid, req)
	if err := cl.c.Send(proto.KindOpened, env.ID, opened); err != nil || st == nil {
		return
	}
	go s.pump(st)
	go s.work(connCtx, st)
	go s.followPane(connCtx, st)
}

// paneOpen opens the listed session the phone names by its phone id; the
// pane is never the wire's.
func (s *Service) paneOpen(ctx context.Context, cl *client, h proto.Hello, pid int, req proto.PaneOpen) (proto.PaneOpened, *paneStream) {
	device := s.phoneOf(h, pid, cl.from)
	if device == "" {
		return proto.PaneOpened{Code: proto.CodeRefused}, nil
	}
	if !panestream.Streams(s.tmuxVersion()) {
		return proto.PaneOpened{Code: proto.CodeTmux}, nil
	}
	x, err := s.paneOfPhoneID(req.ID)
	switch {
	case errors.Is(err, errNotListed):
		return proto.PaneOpened{Code: proto.CodeGone}, nil
	case errors.Is(err, errOutsideTmux):
		return proto.PaneOpened{Code: proto.CodeNoTmux}, nil
	}
	server, pane := mux.SplitPane(x.Pane)
	ctl, err := s.openCtl(ctx, server, pane)
	if err != nil {
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	if err := s.sizer.Take(ctx, ctl, pane, req.Cols, req.Rows); err != nil {
		ctl.Close()
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	snap, err := panestream.Snapshot(ctx, ctl, pane)
	if err != nil {
		_ = s.sizer.Give(ctl, pane)
		ctl.Close()
		return proto.PaneOpened{Err: err.Error()}, nil
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	st := &paneStream{id: hex.EncodeToString(b), device: device, phoneID: req.ID, pane: pane, ctl: ctl, ring: panestream.NewRing(ringCap),
		keys: make(chan []byte, inputQueue), sized: make(chan struct{}, 1), done: make(chan struct{}), cl: cl}
	snap.Seq = st.ring.Seq()
	s.streamMu.Lock()
	cl.streams[st.id] = st
	s.streams[st.id] = st
	s.streamMu.Unlock()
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
		return nil
	default:
		return errors.New("input queue full")
	}
}

// work runs the stream's tmux commands one at a time, so a later size
// always lands after an earlier one. It types each queued input into the
// stream's pane, fixed at open, as one send-keys of hex bytes: no byte can
// end or change the command, and tmux takes the input whole, between any
// other client's. It sizes the window to the latest size only. A command
// past keysWait ends the stream.
func (s *Service) work(connCtx context.Context, st *paneStream) {
	for {
		var args []string
		select {
		case <-st.done:
			return
		case data := <-st.keys:
			if len(data) == 0 {
				continue
			}
			args = []string{"send-keys", "-H", "-t", st.pane}
			for _, b := range data {
				args = append(args, fmt.Sprintf("%02x", b))
			}
		case <-st.sized:
		}
		select {
		case <-st.done: // a size or keys queued after the end are dropped
			return
		default:
		}
		ctx, cancel := context.WithTimeout(connCtx, keysWait)
		var err error
		if args != nil {
			_, err = st.ctl.Run(ctx, args...)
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
func (s *Service) followPane(connCtx context.Context, st *paneStream) {
	for {
		select {
		case <-st.done:
			return
		case <-st.ctl.Changed():
		}
		ctx, cancel := context.WithTimeout(connCtx, keysWait)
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

// pump sends a stream's output, gathered per outputEvery and numbered on
// from its snapshot, until its control client ends; a client that ends
// by itself (tmux's %exit) ends the stream.
func (s *Service) pump(st *paneStream) {
	defer s.endStream(st, "gone")
	s.streamMu.Lock()
	c := st.cl.c
	s.streamMu.Unlock()
	out := st.ctl.Output()
	for b := range out {
		gather := time.After(outputEvery)
	more:
		for {
			select {
			case m, ok := <-out:
				if !ok {
					break more
				}
				b = append(b, m...)
			case <-gather:
				break more
			}
		}
		if c.Send(proto.KindOutput, "", proto.PaneOutput{Stream: st.id, Seq: st.ring.Push(b), Data: b}) != nil {
			return
		}
	}
}

// endStreams gives back the windows of a connection's streams once it
// leaves.
func (s *Service) endStreams(cl *client) {
	s.streamMu.Lock()
	sts := make([]*paneStream, 0, len(cl.streams))
	for _, st := range cl.streams {
		sts = append(sts, st)
	}
	s.streamMu.Unlock()
	for _, st := range sts {
		s.endStream(st, "")
	}
}

// endedWait bounds the ended a phone is told.
const endedWait = 2 * time.Second

// endStream drops st from both tables, tells the phone why unless why is
// empty, and then gives its window back: a stalled tmux delays only that.
func (s *Service) endStream(st *paneStream, why string) {
	s.streamMu.Lock()
	cl := st.cl
	if cl.streams[st.id] != st {
		s.streamMu.Unlock()
		return
	}
	delete(cl.streams, st.id)
	delete(s.streams, st.id)
	close(st.done)
	s.streamMu.Unlock()
	if why != "" {
		sent := make(chan struct{})
		go func() {
			_ = cl.c.Send(proto.KindEnded, "", proto.PaneEnded{Stream: st.id, Why: why})
			close(sent)
		}()
		select {
		case <-sent:
		case <-time.After(endedWait):
			cl.c.Close() // a phone that reads nothing more is gone
		}
	}
	_ = s.sizer.Give(st.ctl, st.pane)
	st.ctl.Close()
}
