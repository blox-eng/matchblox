package chat

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/segments"
)

// History reads a seat's segments as one chat, oldest first, with a
// divider at each switch of agent or login. A segment it cannot read
// gives one "Earlier history unavailable" row, and nothing before it; the
// newest segment with no transcript yet gives nothing.
type History struct {
	Segments []segments.Segment
	// Logf hears why a segment could not be read. It may be nil.
	Logf func(string, ...any)
	decs map[int]Decoder
}

// Tail gives the newest entries: at least n of them, and every entry of
// each record it holds.
func (h *History) Tail(n int) Window {
	return h.walk(len(h.Segments)-1, math.MaxInt64, n)
}

// Older gives the entries before the place at, an entry's At, as Tail
// gives the newest. It goes on across a file's start into the segment
// before it.
func (h *History) Older(at string, n int) (Window, error) {
	k, off, _ := strings.Cut(at, ":")
	seg, err := strconv.Atoi(k)
	before, err2 := strconv.ParseInt(off, 10, 64)
	// Only a place this history gave out is read: no sign, no offset below -1.
	if err != nil || err2 != nil || before < -1 || strings.ContainsRune(at, '+') {
		return Window{}, fmt.Errorf("chat: no place %q", at)
	}
	for i := len(h.Segments) - 1; i >= 0; i-- {
		if h.Key(i) != seg {
			continue
		}
		if before < 0 { // a row before the segment: the segment is read
			return h.walk(i-1, math.MaxInt64, n), nil
		}
		return h.walk(i, before, n), nil
	}
	return Window{}, fmt.Errorf("chat: no segment %d", seg)
}

// walk reads back from segment i, before the offset before, until it
// holds n entries.
func (h *History) walk(i int, before int64, n int) Window {
	var pages [][]Entry // newest first
	count := 0
	for ; i >= 0; i, before = i-1, math.MaxInt64 {
		if count >= n {
			return Window{Entries: join(pages, count), More: true}
		}
		g := h.Segments[i]
		w, err := h.read(i, before, n-count)
		switch {
		case err == nil:
		case g.Transcript == "" && i == len(h.Segments)-1:
			// A fresh agent has written nothing yet.
		default:
			if h.Logf != nil {
				h.Logf("chat: the %s segment from %s is unavailable: %v", g.Agent, g.Start.Format("2006-01-02 15:04:05"), err)
			}
			pages = append(pages, []Entry{h.rowBefore(i, "unavailable", KindUnknown, "Earlier history unavailable")})
			return Window{Entries: join(pages, count+1)}
		}
		pages = append(pages, w.Entries)
		count += len(w.Entries)
		if w.More {
			return Window{Entries: join(pages, count), More: true}
		}
		if i > 0 {
			if text := switched(h.Segments[i-1], g); text != "" {
				pages = append(pages, []Entry{h.rowBefore(i, "divider", KindDivider, text)})
				count++
			}
		}
	}
	return Window{Entries: join(pages, count)}
}

func (h *History) read(i int, before int64, n int) (Window, error) {
	g := h.Segments[i]
	if g.Transcript == "" {
		return Window{}, errors.New("it has no transcript path")
	}
	dec, err := h.decoder(i)
	if err != nil {
		return Window{}, err
	}
	// A move's copy holds this segment's lines up to the next one's From.
	if i+1 < len(h.Segments) && h.Segments[i+1].From > 0 {
		before = min(before, h.Segments[i+1].From)
	}
	return Older(g.Transcript, h.Key(i), g.From, before, n, dec)
}

// decoder reads the segment's agent. It counts no unknown record: only a
// follow sees each line once.
func (h *History) decoder(i int) (Decoder, error) {
	if dec, ok := h.decs[h.Key(i)]; ok {
		return dec, nil
	}
	dec, err := NewDecoder(h.Segments[i], nil)
	if err != nil {
		return nil, err
	}
	if h.decs == nil {
		h.decs = map[int]Decoder{}
	}
	h.decs[h.Key(i)] = dec
	return dec, nil
}

// NewDecoder reads the transcript of g's agent, counting into counts.
func NewDecoder(g segments.Segment, counts *Counts) (Decoder, error) {
	switch g.Agent {
	case "claude":
		return NewClaude(counts), nil
	case "codex":
		first, err := firstLine(g.Transcript)
		if err != nil {
			return nil, err
		}
		return NewCodex(CodexVersion(first), counts), nil
	}
	return nil, fmt.Errorf("matchblox reads no %s transcript", g.Agent)
}

// firstLine is the file's first line, read forward, at most one chunk.
func firstLine(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, chunk)
	n, err := io.ReadFull(f, b)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	line, _, _ := bytes.Cut(b[:n], []byte{'\n'})
	return line, nil
}

// switched is a divider's text, or "" when the agent, the login and the
// conversation stay.
func switched(from, to segments.Segment) string {
	switch {
	case from.Agent != to.Agent:
		return "Switched from " + agentName(from.Agent) + " to " + agentName(to.Agent)
	case from.Login != "" && to.Login != "" && from.Login != to.Login:
		return agentName(to.Agent) + " · " + from.Login + " → " + to.Login
	case from.SessionID != to.SessionID:
		return "New conversation"
	}
	return ""
}

func agentName(agent string) string {
	switch agent {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	}
	return agent
}

// rowBefore is a row of matchblox's own before the segment's first record.
// Its place, offset -1, sends Older on to the segment before.
func (h *History) rowBefore(i int, id string, kind Kind, text string) Entry {
	k := h.Key(i)
	ks := strconv.Itoa(k)
	return Entry{ID: id + ":" + ks, At: ks + ":-1", Segment: k, Kind: kind, Text: text}
}

// Key is segment i's number in At and Entry.Segment: its start in unix
// nanoseconds, which stays when Prune drops older segments. A start that is
// not after the one before (a save that kept only seconds) takes the next
// nanosecond, so no two segments share a number and paging always ends.
func (h *History) Key(i int) int {
	k := 0
	for j := 0; j <= i; j++ {
		s := int(h.Segments[j].Start.UnixNano())
		if j > 0 && s <= k {
			s = k + 1
		}
		k = s
	}
	return k
}

// join puts newest-first pages in file order.
func join(pages [][]Entry, count int) []Entry {
	out := make([]Entry, 0, count)
	for i := len(pages) - 1; i >= 0; i-- {
		out = append(out, pages[i]...)
	}
	return out
}
