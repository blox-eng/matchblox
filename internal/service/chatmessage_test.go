package service

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
)

// typedRow is a Claude Code transcript row of a prompt submitted at at.
func typedRow(uuid, text string, at time.Time) string {
	b, _ := json.Marshal(text)
	return `{"type":"user","uuid":"` + uuid + `","timestamp":"` + at.UTC().Format("2006-01-02T15:04:05.000Z") + `","message":{"role":"user","content":` + string(b) + `}}` + "\n"
}

// cardHost is a sendHost with a send log, whose panes run the agents 101 to
// 104.
func cardHost(t *testing.T, mate sample.Session) *sendHost {
	t.Helper()
	h := newSendHost(t, mate)
	h.s.PeerLog = filepath.Join(t.TempDir(), "peers.jsonl")
	h.pids = map[string]int{"%1": 101, "%2": 102, "%3": 103, "%4": 104}
	h.publish(mate)
	return h
}

// typed is the last line typed on h.
func (h *sendHost) typed(t *testing.T) string {
	t.Helper()
	lines := typedLine(h.keys())
	if len(lines) == 0 {
		t.Fatal("nothing typed")
	}
	return lines[len(lines)-1]
}

func writeRows(t *testing.T, rows ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(rows, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// chatRows are rows as the chat of the session sid, in the process pid,
// shows them.
func chatRows(t *testing.T, l *SentLines, sid string, pid int, rows ...string) []proto.ChatEntry {
	t.Helper()
	h := &chat.History{Segments: []segments.Segment{{Agent: "claude", SessionID: sid, PID: pid, Start: night0, Transcript: writeRows(t, rows...)}}}
	return chat.Wire(l.Entries(h, h.Tail(100).Entries))
}

// TestASentLineIsAMessageEntry: whole on one line, or cut and stored; typed
// at once, or at a rest; also once the send log is read again.
func TestASentLineIsAMessageEntry(t *testing.T) {
	long := strings.Repeat("a line of it, with a tab\t and – more\n", 800)
	for name, text := range map[string]string{"short": "hi", "long": long, "a space at its end": "hi "} {
		for _, rests := range []bool{true, false} {
			mate := idleMate
			if !rests {
				mate = busyMate
			}
			h := cardHost(t, mate)
			if res := h.send(t, "%2", text); res.Err != "" {
				t.Fatalf("%+v", res)
			}
			if !rests {
				h.publish(idleMate)
				h.s.deliverAtRest(night0)
			}
			row := typedRow("u1", strings.TrimSpace(h.typed(t)), night0.Add(300*time.Millisecond))
			extra := map[string]string{"from": "peer-send", "pane": "%1", "to": "mate", "id": h.stored(t).ID, "time": night0.UTC().Format(time.RFC3339)}
			again, err := OpenSentLines(h.s.PeerLog, h.s.Messages)
			if err != nil {
				t.Fatal(err)
			}
			for from, l := range map[string]*SentLines{"the service": h.s.sentLines(), "the log": again} {
				for range 2 { // a second open of the chat shows the same
					got := chatRows(t, l, "s2", 102, row)
					if len(got) != 1 || got[0].ID != "u1#0" || got[0].Kind != "message" || got[0].Text != text || !maps.Equal(got[0].Extra, extra) {
						t.Fatalf("%s, rests %v, from %s: %.300q %v", name, rests, from, rowsOf(got), got[0].Extra)
					}
				}
			}
		}
	}
}

// TestAMessageIsAnEntryBeforeItsSendEnds: an open chat may read the row
// before the send is logged.
func TestAMessageIsAnEntryBeforeItsSendEnds(t *testing.T) {
	h := cardHost(t, idleMate)
	run := h.s.Actions.Run
	kind := ""
	h.s.Actions.Run = func(argv []string) error {
		if argv[len(argv)-1] == "Enter" {
			kind = chatRows(t, h.s.sentLines(), "s2", 102, typedRow("u1", h.typed(t), night0))[0].Kind
		}
		return run(argv)
	}
	if res := h.send(t, "%2", "hi"); res.Err != "" || kind != "message" {
		t.Fatalf("%+v, and at Enter its row is a %q", res, kind)
	}
}

// TestAForgottenMessageKeepsItsLine: its file is gone 14 days after it was
// read.
func TestAForgottenMessageKeepsItsLine(t *testing.T) {
	h := cardHost(t, idleMate)
	h.send(t, "%2", "hi there")
	if err := h.s.Messages.Remove(h.stored(t).ID); err != nil {
		t.Fatal(err)
	}
	got := chatRows(t, h.s.sentLines(), "s2", 102, typedRow("u1", h.typed(t), night0))
	if got[0].Kind != "message" || got[0].Text != "hi there" {
		t.Fatalf("%+v", got)
	}
}

// TestTheSameLineTypedByHandIsThePersons: only the row a send wrote is a
// message.
func TestTheSameLineTypedByHandIsThePersons(t *testing.T) {
	h := cardHost(t, idleMate)
	if res := h.send(t, "%2", "hi"); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	line := h.typed(t)
	noTime := `{"type":"user","uuid":"u0","message":{"role":"user","content":"` + line + `"}}` + "\n"
	got := chatRows(t, h.s.sentLines(), "s2", 102,
		noTime,
		typedRow("before", line, night0.Add(-time.Minute)),
		typedRow("other", "[from peer-send %1] ho", night0),
		typedRow("sent", line, night0.Add(time.Second)),
		typedRow("again", line, night0.Add(5*time.Second)),
		typedRow("later", line, night0.Add(time.Hour)))
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []string{"user", "user", "user", "message", "user", "user"}) || got[5].Text != line {
		t.Fatalf("%q", rowsOf(got))
	}

	h = cardHost(t, idleMate)
	h.hidden["%2"] = true // the prompt never shows the line: it is cleared, and waits
	h.send(t, "%2", "hi")
	if got := chatRows(t, h.s.sentLines(), "s2", 102, typedRow("u1", h.typed(t), night0)); got[0].Kind != "user" {
		t.Fatalf("a line that did not go: %+v", got)
	}
}

// TestASentLineOfAnotherSessionIsNoMessage: the hash is known, for another
// receiver.
func TestASentLineOfAnotherSessionIsNoMessage(t *testing.T) {
	h := cardHost(t, idleMate)
	if res := h.send(t, "%2", "hi"); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	row := typedRow("u1", h.typed(t), night0)
	for name, x := range map[string]sample.Session{"another": {SessionID: "s3", PID: 103}, "one with no id": {}} {
		if got := chatRows(t, h.s.sentLines(), x.SessionID, x.PID, row); got[0].Kind != "user" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A Codex session has no id before its first turn: its process names it.
	if got := chatRows(t, h.s.sentLines(), "", 102, row); got[0].Kind != "message" {
		t.Errorf("the receiver's process: %+v", got)
	}
}

// TestAPhoneGetsMessageEntries: in a batch of an open chat, in the chat it
// opens, and in an older page.
func TestAPhoneGetsMessageEntries(t *testing.T) {
	h := cardHost(t, idleMate)
	x := idleMate
	x.Name, x.Pane, x.PID, x.Start, x.SessionID, x.Transcript = "mate", "%2", 102, 1, "s2", writeRows(t, chatLines(0, 2))
	h.s.Segments, _ = segments.Open("")
	chatSeat(t, h.s, x)
	c := helloOver(t, h.s, 0, chatHello)
	ask := proto.ChatOpen{ID: sample.PhoneID(x), N: 40, Messages: true}
	chatAsk(t, c, proto.KindChatOpen, "o1", ask)
	feed := chatFeed(c)
	h.publish(x) // the sender is listed again
	if res := h.send(t, "%2", "two"); res.Note != "sent" {
		t.Fatalf("%+v", res)
	}
	appendChat(t, x.Transcript, typedRow("m1", h.typed(t), night0)+chatLines(2, 3))
	if got := chatUntil(t, feed, 2); got[0].Kind != "message" || got[0].Text != "two" || got[0].Extra["from"] != "peer-send" {
		t.Fatalf("batch: %+v", got)
	}

	c = helloOver(t, h.s, 0, chatHello)
	open := chatAsk(t, c, proto.KindChatOpen, "o2", ask)
	if len(open.Entries) != 4 || open.Entries[2].Kind != "message" || open.Entries[2].Text != "two" {
		t.Fatalf("open: %+v", open)
	}
	older := chatAsk(t, c, proto.KindChatOlder, "p1", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[3].At, N: 1})
	if len(older.Entries) != 1 || older.Entries[0].Kind != "message" {
		t.Fatalf("older: %+v", older)
	}

	// An app that does not draw the kind keeps the line with its sender.
	ask.Messages = false
	plain := chatAsk(t, helloOver(t, h.s, 0, chatHello), proto.KindChatOpen, "o3", ask)
	if len(plain.Entries) != 4 || plain.Entries[2].Kind != "user" || plain.Entries[2].Text != "[from peer-send %1] two" {
		t.Fatalf("an older app: %+v", plain)
	}
}

// TestAnOldSendLogOpens: its lines name no typed line, and a broken one
// stops no other. No log yet is an empty one.
func TestAnOldSendLogOpens(t *testing.T) {
	h := cardHost(t, idleMate)
	if _, err := OpenSentLines(h.s.PeerLog, messages.Store{}); err != nil {
		t.Fatal(err)
	}
	old := `{"at":"2026-12-01T10:00:00Z","from":"api","from_pane":"%1","to":"web","to_pane":"%2","len":2,"sha256":"x","via":"typed","result":"sent"}` + "\n{broken\n"
	if err := os.WriteFile(h.s.PeerLog, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	h.send(t, "%2", "hi")
	l, err := OpenSentLines(h.s.PeerLog, h.s.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if got := chatRows(t, l, "s2", 102, typedRow("u1", h.typed(t), night0)); got[0].Kind != "message" {
		t.Fatalf("%+v", got)
	}
}
