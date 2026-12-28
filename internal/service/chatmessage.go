package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/segments"
)

// sentWithin is how long after its send began a typed line may reach the
// transcript. The same words later are the person's own.
const sentWithin = time.Minute

// SentLines are the lines matchblox typed for one agent into the prompt of
// another. The transcript shows such a line as the person's words: they tell
// which were not.
type SentLines struct {
	messages messages.Store
	mu       sync.Mutex
	byHash   map[string][]*sentLine
}

// sentLine is one typed line. entry is the chat entry that shows it, once
// one does: a second one with the same words is the person's.
type sentLine struct {
	peerRecord
	entry string
}

// OpenSentLines reads the send log at path; none is an empty one. A line
// that does not parse is skipped. The texts come from store.
func OpenSentLines(path string, store messages.Store) (*SentLines, error) {
	l := &SentLines{messages: store, byHash: map[string][]*sentLine{}}
	if path == "" {
		return l, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	for line := range bytes.Lines(b) {
		var r peerRecord
		if json.Unmarshal(line, &r) == nil && r.Result == "sent" && r.LineSHA256 != "" {
			l.add(r)
		}
	}
	return l, err
}

// sentLines is the service's own, read from the send log at first use.
func (s *Service) sentLines() *SentLines {
	s.sentOnce.Do(func() {
		var err error
		if s.sent, err = OpenSentLines(s.PeerLog, s.Messages); err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: peers.jsonl:", err)
		}
	})
	return s.sent
}

// sentEntries are es of st's chat, with the messages and the reviews in it
// when st's client draws them. Callers hold st.mu.
func (s *Service) sentEntries(st *chatStream, es []chat.Entry) []chat.Entry {
	if st.messages {
		es = s.sentLines().Entries(st.hist, es)
	}
	return s.reviewEntries(st, es)
}

func (l *SentLines) add(r peerRecord) *sentLine {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := &sentLine{peerRecord: r}
	l.byHash[r.LineSHA256] = append(l.byHash[r.LineSHA256], line)
	return line
}

// drop forgets a line that did not go.
func (l *SentLines) drop(line *sentLine) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.byHash[line.LineSHA256] = slices.DeleteFunc(l.byHash[line.LineSHA256], func(o *sentLine) bool { return o == line })
}

// Entries are es, of the chat h, with each line another agent sent as a
// message: who sent it, and the whole text.
func (l *SentLines) Entries(h *chat.History, es []chat.Entry) []chat.Entry {
	out := slices.Clone(es)
	for i, e := range out {
		if e.Kind != chat.KindUser || !strings.HasPrefix(e.Text, peerLead) {
			continue
		}
		for j, g := range h.Segments {
			if h.Key(j) != e.Segment {
				continue
			}
			if r, ok := l.find(e, g); ok {
				out[i].Kind, out[i].Text = chat.KindMessage, l.text(r, e.Text)
				out[i].Extra = map[string]string{"from": r.From, "pane": r.FromPane, "to": r.To, "id": r.ID, "time": r.At.UTC().Format(time.RFC3339)}
			}
		}
	}
	return out
}

// find is the send that wrote e into the session of g: the same words, to
// that session, just before.
func (l *SentLines) find(e chat.Entry, g segments.Segment) (peerRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.byHash[lineSum(e.Text)] {
		to := r.ToSession != "" && r.ToSession == g.SessionID || r.ToPID != 0 && r.ToPID == g.PID
		// A transcript's times are in milliseconds.
		inTime := !e.Time.Before(r.At.Truncate(time.Millisecond)) && e.Time.Sub(r.At) <= sentWithin
		if to && inTime && (r.entry == "" || r.entry == e.ID) {
			r.entry = e.ID
			return r.peerRecord, true
		}
	}
	return peerRecord{}, false
}

// text is the whole text of r, or what its line shows once the message is
// removed.
func (l *SentLines) text(r peerRecord, line string) string {
	if m, err := l.messages.Get(r.ID); err == nil {
		return m.Text
	}
	_, shown, _ := strings.Cut(line, "] ")
	return shown
}

// lineSum is the hash of a typed line. An agent trims what it submits.
func lineSum(line string) string { return sum(strings.TrimSpace(line)) }
