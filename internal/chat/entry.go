// Package chat reads agent transcripts as chat entries.
package chat

import (
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/proto"
)

type Kind string

const (
	KindUser      Kind = "user"
	KindAssistant Kind = "assistant"
	KindThinking  Kind = "thinking"
	KindTool      Kind = "tool"
	KindResult    Kind = "result"
	KindDiff      Kind = "diff"
	KindQuestion  Kind = "question"
	KindTodo      Kind = "todo"
	KindPlan      Kind = "plan"
	KindDivider   Kind = "divider"
	KindUnknown   Kind = "unknown"
	KindCut       Kind = "cut"
	// KindMessage is a line another agent sent. No decoder gives it: the
	// transcript shows it as the person's, and the service knows its sends.
	KindMessage Kind = "message"
	// KindReview is a review the app sent: the service knows its sends too.
	KindReview Kind = "review"
)

// Entry is one block of a transcript record, as the chat shows it.
// At is the record's place, `<segment>:<offset>`, opaque to the apps.
type Entry struct {
	ID      string
	At      string
	Segment int
	Kind    Kind
	Text    string
	Extra   map[string]string
	// Time is when the record was written, zero when it does not say. Wire
	// sends it; the goldens leave it out.
	Time time.Time `json:"-"`
}

// stamp gives an entry the time its record names, in UTC. A time that JSON
// cannot write (Parse takes an offset of 24 hours, Marshal does not) is no
// time: one bad record must not cost the chat its frame.
func (e *Entry) stamp(timestamp string) {
	t, err := time.Parse(time.RFC3339, timestamp)
	if t = t.UTC(); err != nil || t.Year() < 1 || t.Year() > 9999 {
		t = time.Time{}
	}
	e.Time = t
}

// Wire is es as the apps read them.
func Wire(es []Entry) []proto.ChatEntry {
	out := make([]proto.ChatEntry, len(es))
	for i, e := range es {
		out[i] = proto.ChatEntry{ID: e.ID, At: e.At, Kind: string(e.Kind), Text: e.Text, Extra: e.Extra, Segment: e.Segment, Time: e.Time}
	}
	return out
}

// Decoder turns one transcript record into its entries, in block order.
type Decoder interface {
	Decode(rec []byte, at string) []Entry
}

// TextCap is the most of an entry's text the chat carries.
const TextCap = 16 << 10

// capText cuts a text over TextCap on a rune boundary and marks the cut
// with the original size.
func (e *Entry) capText() {
	if len(e.Text) <= TextCap {
		return
	}
	if e.Extra == nil {
		e.Extra = map[string]string{}
	}
	e.Extra["cut"] = strconv.Itoa(len(e.Text))
	e.Text = cutOnRune(e.Text, TextCap)
}

// cutOnRune cuts s to at most n bytes, on a rune boundary.
func cutOnRune(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
