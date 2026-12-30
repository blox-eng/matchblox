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
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
)

// chatEvery is how often an open chat stats its transcript, and how long
// it gathers new entries into one batch.
const chatEvery = 100 * time.Millisecond

// chatMax is the most entries an open, a resume or a page asks for.
const chatMax = 300

// chatFrame is the most of one frame of entries, as encoded: proto.MaxLine
// ends a connection, and the rest of the envelope needs room.
const chatFrame = proto.MaxLine / 2

// chatFrames are es in frames under chatFrame, the last as full as it goes.
// The entries of one record stay together: a page asks for what is before a
// record. A record larger than a frame has one of its own.
func chatFrames(es []chat.Entry) [][]chat.Entry {
	var out [][]chat.Entry
	end, size := len(es), 0
	for i := len(es); i > 0; {
		start, n := i, 0
		for ; start > 0 && es[start-1].At == es[i-1].At; start-- {
			b, _ := json.Marshal(chat.Wire(es[start-1 : start])) // strings, a number and a stamped time: it never fails
			n += len(b)
		}
		if size += n; size > chatFrame && i < end {
			out = append(out, es[i:end])
			end, size = i, n
		}
		i = start
	}
	if end > 0 {
		out = append(out, es[:end])
	}
	slices.Reverse(out)
	return out
}

// newestFrame is w with its newest entries, as many as one frame takes. The
// next older page has the rest.
func newestFrame(w chat.Window) chat.Window {
	if f := chatFrames(w.Entries); len(f) > 1 {
		w.Entries, w.More = f[len(f)-1], true
	}
	return w
}

// chatStream is one session's chat a phone shows: its history, and a
// follow of the newest transcript that ends with the phone's connection.
type chatStream struct {
	id     string
	cl     *client
	device string
	x      sample.Session // the session as it was opened
	// pid is the process the seat runs: a switch moves it; segs are the
	// seat's segments last seen, kept when the seat is forgotten. Only the
	// stream's open, then its follow, read and change them.
	pid  int
	segs []segments.Segment
	seq  uint64 // the stream's place in the order of opens
	n    int
	// messages: the client draws message entries (proto.ChatOpen).
	messages bool
	// reviews: the client draws review entries; reviewStore is the store
	// of x's repository, named at the first review line, and reviewTried
	// when git was last asked for it.
	reviews     bool
	reviewStore *review.Store
	reviewTried time.Time
	cancel      context.CancelFunc
	done        chan struct{} // closed when the follow ends
	mu          sync.Mutex
	hist        *chat.History // under mu: a replaced file replaces it
}

// chatFollow is where a stream follows its newest transcript. Entries at
// or before after, in segment seg, are in the window the phone has.
type chatFollow struct {
	path   string
	seg    int
	mark   chat.Mark
	dec    chat.Decoder
	after  int64
	tailed bool // the file's tail was read
}

// chatKind serves a chat stream's message. Only a paired phone whose hello
// reads chat gets a chat, and only of a session it was listed.
func (s *Service) chatKind(connCtx context.Context, cl *client, h proto.Hello, pid int, env proto.Envelope) {
	reply := func(e proto.ChatEntries) { _ = cl.c.Send(proto.KindChatEntries, env.ID, e) }
	device := s.phoneOf(h, pid, cl.from)
	if cl.relay {
		// A desk's link asks for the desk's phones: the desk checked their
		// pairing and listing, and checks the pairing on.
		device = relayDevice + h.Host
	}
	if !cl.chat || !cl.relay && (!cl.phone || device == "" || !s.pairedPhone(device)) {
		reply(proto.ChatEntries{Code: proto.CodeRefused})
		return
	}
	switch env.Kind {
	case proto.KindChatOpen, proto.KindChatResume:
		var req proto.ChatResume // a ChatOpen is a resume after nothing
		if json.Unmarshal(env.Body, &req) != nil {
			reply(proto.ChatEntries{Err: "bad open"})
			return
		}
		if env.Kind == proto.KindChatOpen {
			req.After = ""
		}
		if host := s.hostOf(req.Host); host != "" && !cl.relay {
			s.relayChatOpen(connCtx, cl, device, host, env, req, reply)
			return
		}
		s.chatOpen(connCtx, cl, device, req, reply)
	case proto.KindChatOlder:
		var req proto.ChatOlder
		if json.Unmarshal(env.Body, &req) != nil {
			reply(proto.ChatEntries{Err: "bad page"})
			return
		}
		st := s.chatOf(cl, req.Stream)
		if st == nil && s.relayChatPage(cl, env.ID, req) {
			return
		}
		if st == nil {
			reply(proto.ChatEntries{Stream: req.Stream, Err: errNoStream.Error()})
			return
		}
		st.mu.Lock()
		w, err := st.hist.Older(req.Before, chatSize(req.N))
		w.Entries = s.sentEntries(st, w.Entries)
		st.mu.Unlock()
		if err != nil {
			reply(proto.ChatEntries{Stream: st.id, Err: err.Error()})
			return
		}
		w = newestFrame(w)
		reply(proto.ChatEntries{Stream: st.id, Entries: chat.Wire(w.Entries), More: w.More, Older: true})
	case proto.KindChatClose:
		var req proto.ChatClose
		_ = json.Unmarshal(env.Body, &req)
		if st := s.chatOf(cl, req.Stream); st != nil {
			st.cancel()
			return
		}
		if rc := s.relayChatOf(cl, req.Stream); rc != nil {
			s.endRelayChat(rc)
			return
		}
		_ = cl.c.Send(proto.KindError, env.ID, proto.Error{Text: errNoStream.Error()})
	}
}

func chatSize(n int) int { return min(max(n, 1), chatMax) }

// chatOpen sends the newest entries of the listed session req names, or
// what follows req.After when the newest hold it, and follows on.
func (s *Service) chatOpen(connCtx context.Context, cl *client, device string, req proto.ChatResume, reply func(proto.ChatEntries)) {
	if s.hostOf(req.Host) != "" || !cl.relay && !s.wasListed("", req.ID) {
		reply(proto.ChatEntries{Code: proto.CodeNotListed})
		return
	}
	x, ok := s.sessionOfPhoneID(req.ID)
	if !ok {
		reply(proto.ChatEntries{Code: proto.CodeGone})
		return
	}
	// Opens of one connection come one at a time: the count holds.
	s.streamMu.Lock()
	open := s.chatsOfLocked(cl)
	s.streamMu.Unlock()
	if open >= maxStreams {
		reply(proto.ChatEntries{Code: proto.CodeFull, Err: fmt.Sprintf("a phone shows at most %d chats at once", maxStreams)})
		return
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never returns an error: it crashes the program instead
	ctx, cancel := context.WithCancel(connCtx)
	st := &chatStream{id: hex.EncodeToString(b), cl: cl, device: device, x: x, pid: x.PID, n: chatSize(req.N), messages: req.Messages, reviews: req.Reviews, cancel: cancel, done: make(chan struct{})}
	w, fol := s.chatTail(st)
	out := proto.ChatEntries{Stream: st.id, Entries: chat.Wire(w.Entries), More: w.More}
	if at, id, ok := strings.Cut(req.After, "|"); ok {
		out.Replace = true
		for i, e := range w.Entries {
			if e.At == at && e.ID == id {
				out = proto.ChatEntries{Stream: st.id, Entries: chat.Wire(w.Entries[i+1:])}
				break
			}
		}
	}
	s.streamMu.Lock()
	s.chatSeq++
	st.seq = s.chatSeq
	s.chats[st.id] = st
	s.streamMu.Unlock()
	reply(out)
	go s.followChat(ctx, st, fol)
}

// sessionOfPhoneID is this machine's session of the phone id: a hand
// off's id names the session in its pane.
func (s *Service) sessionOfPhoneID(id string) (sample.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return rowSession(s.cur.Handoffs, s.cur.Sessions, id)
}

// chatTail reads st's history afresh and gives its newest n entries, and
// where to follow on. The follow's mark is taken first: a line written
// between the two is in the window and the follow drops it.
func (s *Service) chatTail(st *chatStream) (chat.Window, chatFollow) {
	segs := s.chatSegments(st)
	h := &chat.History{Segments: segs, Logf: s.chatLogf}
	last := len(segs) - 1
	fol := chatFollow{path: segs[last].Transcript, seg: h.Key(last), after: -1}
	if loud, err := chat.NewDecoder(segs[last], &s.chatCounts); err == nil {
		quiet, _ := chat.NewDecoder(segs[last], nil) // a tail counts nothing
		fol.dec = countedDecoder{counts: func() bool { return s.countsFor(st) }, loud: loud, quiet: quiet}
		if t, err := chat.Tail(fol.path, fol.seg, 1, quiet); err == nil {
			fol.mark, fol.tailed = t.Mark, true
		}
	}
	st.mu.Lock()
	st.hist = h
	w := h.Tail(st.n)
	w.Entries = s.sentEntries(st, w.Entries)
	st.mu.Unlock()
	w = newestFrame(w)
	for _, e := range w.Entries {
		if off, ok := chatOffset(e, fol.seg); ok {
			fol.after = max(fol.after, off)
		}
	}
	return w, fol
}

// chatSegments are the segments of st's seat. A switch moves the seat to
// the process of its new agent, and st.pid with it. With no seat (its
// store is off), the session is the one segment.
func (s *Service) chatSegments(st *chatStream) []segments.Segment {
	if s.Segments != nil {
		if seat, ok := s.Segments.Seat(st.x.Pane, st.pid); ok && len(seat.Segments) > 0 {
			st.segs = seat.Segments
			return seat.Segments
		}
		s.mu.Lock()
		sessions := s.cur.Sessions
		s.mu.Unlock()
		for _, y := range sessions {
			if y.Pane != st.x.Pane || y.PID == st.pid {
				continue
			}
			seat, ok := s.Segments.Seat(y.Pane, y.PID)
			if ok && slices.ContainsFunc(seat.Segments, func(g segments.Segment) bool { return g.PID == st.pid }) {
				st.pid, st.segs = y.PID, seat.Segments
				return seat.Segments
			}
		}
		if st.segs != nil { // the seat was forgotten: its keys stay
			return st.segs
		}
	}
	return []segments.Segment{{Agent: st.x.Agent, SessionID: st.x.SessionID, Transcript: st.x.Transcript, Start: time.Unix(0, 0)}}
}

// chatMoved says the seat's newest segment is not the one fol follows: a new
// segment, or a transcript path that appeared or changed.
func (s *Service) chatMoved(st *chatStream, fol chatFollow) bool {
	segs := s.chatSegments(st)
	last := len(segs) - 1
	h := chat.History{Segments: segs}
	return h.Key(last) != fol.seg || segs[last].Transcript != fol.path
}

// movedOn picks from w, a fresh window after a follow of old moved on,
// the entries the phone lacks: those of later segments, and those of old's
// segment past what it was sent (all its file's, when the file changed).
// whole: w holds every one of them.
func movedOn(w chat.Window, old, now chatFollow) (lacks []chat.Entry, whole bool) {
	after := old.after
	if now.seg == old.seg && now.path != old.path {
		after = -1
	}
	whole = !w.More
	for _, e := range w.Entries {
		lack := e.Segment > old.seg
		if e.Segment == old.seg {
			off, ok := chatOffset(e, old.seg)
			lack = ok && off > after
		}
		if lack {
			lacks = append(lacks, e)
		} else {
			whole = true
		}
	}
	return lacks, whole
}

// chatOffset is the offset of e's record when e is of segment seg.
func chatOffset(e chat.Entry, seg int) (int64, bool) {
	k, off, _ := strings.Cut(e.At, ":")
	if k != strconv.Itoa(seg) {
		return 0, false
	}
	n, err := strconv.ParseInt(off, 10, 64)
	return n, err == nil
}

// followChat sends st's phone each batch of new entries. It follows the
// seat on to its newest transcript, appending a divider when the history
// gives one; a replaced file sends a fresh tail in place of the window. A
// phone no longer paired gets one refusal and nothing after it. It ends
// with ctx: the close, or the phone's connection.
func (s *Service) followChat(ctx context.Context, st *chatStream, fol chatFollow) {
	defer s.endChat(st)
	send := func(e proto.ChatEntries) { _ = st.cl.c.Send(proto.KindChatEntries, "", e) } // a link that fails ends the connection
	revoked := false
	paired := func() bool {
		if !revoked && !strings.HasPrefix(st.device, relayDevice) && !s.pairedPhone(st.device) {
			revoked = true
			send(proto.ChatEntries{Stream: st.id, Code: proto.CodeRefused, Err: notPaired})
			st.cancel()
		}
		return !revoked
	}
	emit := func(es []chat.Entry) {
		if !paired() {
			return
		}
		fresh, after := es[:0], fol.after // a line's blocks share its offset
		for _, e := range es {
			off, ok := chatOffset(e, fol.seg)
			if !ok || off > after {
				fresh = append(fresh, e)
			}
			if ok {
				fol.after = max(fol.after, off)
			}
		}
		if len(fresh) > 0 {
			st.mu.Lock()
			fresh = s.sentEntries(st, fresh)
			st.mu.Unlock()
			for _, f := range chatFrames(fresh) {
				send(proto.ChatEntries{Stream: st.id, Entries: chat.Wire(f)})
			}
		}
	}
	moved := func() bool { return !paired() || s.chatMoved(st, fol) }
	for {
		var err error
		if fol.dec != nil {
			err = chat.Follow(ctx, fol.path, fol.seg, fol.mark, fol.dec, chatEvery, emit, moved)
		} else {
			err = waitMoved(ctx, moved)
		}
		if revoked || ctx.Err() != nil || !errors.Is(err, chat.ErrChanged) && !errors.Is(err, chat.ErrMoved) {
			return
		}
		old := fol
		var w chat.Window
		w, fol = s.chatTail(st)
		if !fol.tailed {
			fol.dec = nil // no file to follow yet, or one that cannot be read: watch the seat
		}
		lacks, whole := movedOn(w, old, fol)
		if ctx.Err() != nil || !paired() {
			return
		}
		switch {
		case errors.Is(err, chat.ErrChanged) && old.tailed, !whole:
			send(proto.ChatEntries{Stream: st.id, Entries: chat.Wire(w.Entries), More: w.More, Replace: true})
		case len(lacks) > 0:
			send(proto.ChatEntries{Stream: st.id, Entries: chat.Wire(lacks)})
		}
	}
}

// countedDecoder counts unknown records with loud while counts says so,
// and else decodes with quiet.
type countedDecoder struct {
	counts      func() bool
	loud, quiet chat.Decoder
}

func (d countedDecoder) Decode(rec []byte, at string) []chat.Entry {
	if d.counts() {
		return d.loud.Decode(rec, at)
	}
	return d.quiet.Decode(rec, at)
}

// countsFor says st counts the unknown records of its pane's transcript:
// it is the first open of the pane's streams, so a line two phones follow
// counts once, and the next takes over when it ends.
func (s *Service) countsFor(st *chatStream) bool {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	for _, o := range s.chats {
		if o.x.Pane == st.x.Pane && o.seq < st.seq {
			return false
		}
	}
	return true
}

// waitMoved waits until moved, asked every chat.MovedEvery, says so.
func waitMoved(ctx context.Context, moved func() bool) error {
	tick := time.NewTicker(chat.MovedEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if moved() {
				return chat.ErrMoved
			}
		}
	}
}

// endChat drops st once its follow has ended.
func (s *Service) endChat(st *chatStream) {
	st.cancel()
	s.streamMu.Lock()
	delete(s.chats, st.id)
	s.streamMu.Unlock()
	close(st.done)
}

// chatsOfLocked counts cl's chat streams, its own machine's and the
// relayed ones. streamMu is held.
func (s *Service) chatsOfLocked(cl *client) int {
	n := 0
	for _, st := range s.chats {
		if st.cl == cl {
			n++
		}
	}
	for _, rc := range s.relayChats {
		if rc.cl == cl {
			n++
		}
	}
	return n
}

// chatOf is the chat stream id names among cl's own.
func (s *Service) chatOf(cl *client, id string) *chatStream {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if st := s.chats[id]; st != nil && st.cl == cl {
		return st
	}
	return nil
}

// chatLogf logs why a segment of a chat could not be read: never an
// entry's text.
func (s *Service) chatLogf(format string, args ...any) {
	_, _ = fmt.Fprintf(s.reviewLogger(), "matchblox: "+format+"\n", args...)
}
