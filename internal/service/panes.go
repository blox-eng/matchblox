package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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

// paneStream is one pane a phone shows, through its own control client.
type paneStream struct {
	id     string
	device string
	pane   string // as its server knows it
	ctl    *panestream.Ctl
	ring   *panestream.Ring
	keys   chan []byte
	done   chan struct{} // closed when the stream ends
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
	go s.pump(cl.c, st)
	go s.typeKeys(connCtx, cl, st)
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
	st := &paneStream{id: hex.EncodeToString(b), device: device, pane: pane, ctl: ctl, ring: panestream.NewRing(ringCap),
		keys: make(chan []byte, inputQueue), done: make(chan struct{})}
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

// paneInput queues the phone's bytes for the stream they name, a stream of
// this connection only, so the connection reads on while its pane takes
// them.
func (s *Service) paneInput(cl *client, body json.RawMessage) error {
	var in proto.PaneInput
	if err := json.Unmarshal(body, &in); err != nil {
		return errors.New("bad input")
	}
	s.streamMu.Lock()
	st, ok := cl.streams[in.Stream]
	s.streamMu.Unlock()
	if !ok {
		return errors.New("no such stream")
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

// typeKeys types each queued input into the stream's pane, fixed at open,
// as one send-keys of hex bytes: no byte can end or change the command,
// and tmux takes the input whole, between any other client's. A send past
// keysWait ends the stream.
func (s *Service) typeKeys(connCtx context.Context, cl *client, st *paneStream) {
	for {
		var data []byte
		select {
		case <-st.done:
			return
		case data = <-st.keys:
		}
		if len(data) == 0 {
			continue
		}
		args := []string{"send-keys", "-H", "-t", st.pane}
		for _, b := range data {
			args = append(args, fmt.Sprintf("%02x", b))
		}
		ctx, cancel := context.WithTimeout(connCtx, keysWait)
		_, err := st.ctl.Run(ctx, args...)
		cancel()
		if err == nil {
			continue
		}
		why := "gone"
		if errors.Is(err, context.DeadlineExceeded) {
			why = "stuck"
		}
		s.endStream(cl, st, why)
		return
	}
}

// pump sends a stream's output, gathered per outputEvery and numbered on
// from its snapshot, until its control client ends.
func (s *Service) pump(c transport.Conn, st *paneStream) {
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
		s.endStream(cl, st, "")
	}
}

// endStream drops st from both tables, tells the phone why unless why is
// empty, and then gives its window back: a stalled tmux delays only that.
func (s *Service) endStream(cl *client, st *paneStream, why string) {
	s.streamMu.Lock()
	if cl.streams[st.id] != st {
		s.streamMu.Unlock()
		return
	}
	delete(cl.streams, st.id)
	delete(s.streams, st.id)
	close(st.done)
	s.streamMu.Unlock()
	if why != "" {
		_ = cl.c.Send(proto.KindEnded, "", proto.PaneEnded{Stream: st.id, Why: why})
	}
	_ = s.sizer.Give(st.ctl, st.pane)
	st.ctl.Close()
}
