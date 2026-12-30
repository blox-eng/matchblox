package service

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// leftLine is a line that matchblox typed into a pane and that did not go:
// it did not show in the prompt, or its Enter was refused. It may still be
// in the prompt, so matchblox types it no second time and types nothing
// else there. settleLeft ends it.
type leftLine struct {
	// item is the line as its sender sent it: its text, its sender, who
	// hears what came of it, and what the send was allowed by.
	item  chains.Item
	rec   peerRecord
	pid   int
	start uint64
	// size is how long the receiver's transcript was when the line was
	// typed: a line the agent took stands after it.
	size  int64
	rests int
	last  time.Time
	// closed: the sender has its note, and the line may still be in the
	// prompt. The pane takes no typed line until a turn ran there.
	closed bool
}

// leftRests is how many rests a left line gets before its sender hears that
// it may not have gone.
const leftRests = 3

// leftNotTaken is why a left line ends when nothing showed that it went.
const leftNotTaken = "its prompt did not take it"

// leftWait is why nothing else is typed beside a left line.
const leftWait = "a line to it is in its prompt"

// transcriptOf is the path of x's transcript, "" when there is none. Tests
// replace it.
var transcriptOf = func(s *Service, x sample.Session) string {
	if x.SessionID == "" {
		return ""
	}
	folder := x.AccountDir
	if x.Agent == "claude" {
		folder = s.claudeFolder(x.AccountDir)
	}
	path, _ := recovery.History(x.Agent, folder, x.SessionID)
	return path
}

// keepLeft keeps l as the line left in x's pane.
func (s *Service) keepLeft(x sample.Session, l leftLine) {
	l.pid, l.start, l.last = x.PID, x.Start, s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left == nil {
		s.left = map[string]leftLine{}
	}
	s.left[x.Pane] = l
}

// hasLeft tells if a line is left in pane.
func (s *Service) hasLeft(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.left[pane]
	return ok
}

// transcriptSize is how long x's transcript is now, 0 when there is none.
// Read it before a line is typed: what the agent takes stands after it.
func (s *Service) transcriptSize(x sample.Session) int64 {
	fi, err := os.Stat(transcriptOf(s, x))
	if err != nil {
		return 0
	}
	return fi.Size()
}

// tookLine tells if x's transcript holds l's line as a text of its own,
// after the place where it ended when the line was typed. A record that
// quotes the line among other words does not count, and neither does a
// transcript that cannot be read.
func (s *Service) tookLine(x sample.Session, l leftLine) bool {
	f, err := os.Open(transcriptOf(s, x))
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := f.Seek(l.size, io.SeekStart); err != nil {
		return false
	}
	want := strings.TrimSpace(l.item.Text)
	for r := bufio.NewReader(f); ; {
		record, err := r.ReadBytes('\n')
		var v any
		if json.Unmarshal(record, &v) == nil && holdsText(v, want) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

// holdsText tells if a string anywhere in v is text, and nothing more.
func holdsText(v any, text string) bool {
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v) == text
	case []any:
		for _, e := range v {
			if holdsText(e, text) {
				return true
			}
		}
	case map[string]any:
		for _, e := range v {
			if holdsText(e, text) {
				return true
			}
		}
	}
	return false
}

// lineGone waits until pane's prompt no longer shows a peer's line, for as
// long as a typed line gets to show, and tells if it went. An agent that
// drops an Enter keeps the line.
func (s *Service) lineGone(ctx context.Context, pane string) bool {
	deadline := time.Now().Add(peerShowWait)
	for {
		screen, ok := s.mux().Screens([]string{pane})[pane]
		if !ok || !strings.HasPrefix(said.Draft(screen), peerLead) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// settleLefts ends each left line that can end now: its agent is gone, its
// session took it, or its prompt still holds exactly the line and gets its
// Enter. One that can do none of these counts a rest, and after leftRests
// its sender hears that it may not have gone.
func (s *Service) settleLefts(ctx context.Context, now time.Time) {
	s.mu.Lock()
	if s.sampleMissedLocked() {
		s.mu.Unlock()
		return
	}
	lefts := make(map[string]leftLine, len(s.left))
	for pane, l := range s.left {
		lefts[pane] = l
	}
	s.mu.Unlock()
	for pane, l := range lefts {
		s.settleLeft(ctx, pane, l, now)
	}
}

func (s *Service) settleLeft(ctx context.Context, pane string, l leftLine, now time.Time) {
	release := s.holdPane(pane)
	defer release()
	x, ok := s.sessionAt(pane)
	gone := !ok || x.PID != l.pid || x.Start != l.start
	if l.closed {
		// A turn that ran, or a transcript that grew, sent what the prompt
		// held; a new agent has a new prompt.
		if gone || !s.resting(pane) || s.transcriptSize(x) > l.size {
			s.mu.Lock()
			delete(s.left, pane)
			s.mu.Unlock()
		}
		return
	}
	if gone {
		s.endLeft(pane, l, "not sent", "its agent ended before it took the line", now)
		return
	}
	if s.tookLine(x, l) {
		s.arrived(l.rec.ID, now)
		s.endLeft(pane, l, "sent", "", now)
		return
	}
	if !s.resting(pane) || now.Sub(l.last) < restLatch {
		return
	}
	// The Enter is a send: every reason that holds a typed line holds it,
	// but the draft, which is the line itself.
	if _, held := s.heldIn(pane, x); held || x.Ask != nil || x.Permits {
		return
	}
	if mode, err := s.mux().InMode(pane); err != nil || mode {
		return
	}
	if at := s.mux().TypedAt(pane); !at.IsZero() && now.Sub(at) < personTypes {
		return
	}
	screen, ok := s.mux().Screens([]string{pane})[pane]
	if _, kind := said.Screen(screen); !ok || kind == said.Permits || kind == said.Asks || said.Working(screen) {
		return
	}
	if field, ok := inField(screen); ok && squash(field) != "" && squash(field) == squash(l.item.Text) {
		// The sender may have lost its reach since it sent the line.
		switch no := s.mayStillReach(l.item, x); {
		case no.late != "":
			s.endLeft(pane, l, "not sent", no.late, now)
			return
		case no.unread:
			return
		}
		// The chat knows the line as its sender's from now, not from when
		// it was typed.
		rec := l.rec
		rec.At = now
		sent := s.sentLines().add(rec)
		g := advice.Guard{PID: x.PID, StartTicks: x.Start, RestPane: pane, StokePane: pane, MessagePane: pane, MessagePID: x.PID, PeerLine: true, Typed: said.Draft(screen)}
		res := s.Actions.Do(ctx, peerStep(s.mux().Keys(pane, "Enter"), g), "y")
		if len(res.Ran) > 0 && s.lineGone(ctx, pane) {
			s.latchRest(pane)
			s.arrived(l.rec.ID, now)
			s.endLeft(pane, l, "sent", "", now)
			return
		}
		s.sentLines().drop(sent)
	}
	l.rests, l.last = l.rests+1, now
	if l.rests >= leftRests {
		s.endLeft(pane, l, "not sent", leftNotTaken, now)
		return
	}
	s.mu.Lock()
	if _, still := s.left[pane]; still {
		s.left[pane] = l
	}
	s.mu.Unlock()
}

// endLeft forgets the line left in pane, logs what came of it and tells its
// sender.
func (s *Service) endLeft(pane string, l leftLine, result, why string, now time.Time) {
	note := gotYourLine(l.rec.To, "typed", now)
	if result != "sent" {
		note = l.rec.To + " may not have your line: " + why + ". Read its answer, or send the line again."
	}
	l.rec.At, l.rec.Via, l.rec.Result, l.rec.Why = now, "left in the prompt", result, why
	s.mu.Lock()
	delete(s.left, pane)
	if why == leftNotTaken {
		l.closed = true
		s.left[pane] = l
	}
	s.chainsLocked().Post(l.item.From, note, now)
	s.saveTakenLocked()
	s.mu.Unlock()
	s.logPeer(l.rec)
}

// leftNote is what the sender of a line that is left in x's prompt hears.
func leftNote(x sample.Session) proto.Result {
	return proto.Result{Note: "waits for " + x.Name + ": its prompt did not take the line yet. You hear when it goes."}
}
