package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// chatHello is a paired phone that reads chat.
var chatHello = proto.Hello{Client: proto.ClientPhone, Device: pocketDevice, Reads: []string{proto.ReadReview, proto.ReadChat}}

func chatLine(i int) string {
	return fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"role":"user","content":"hello %d"}}`, i, i)
}

func chatLines(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		b.WriteString(chatLine(i) + "\n")
	}
	return b.String()
}

// chatDesk lists one Claude session whose transcript holds rows, to a
// phone paired with the service.
func chatDesk(t *testing.T, rows string) (*Service, sample.Session) {
	t.Helper()
	s := newTest(t, time.Hour)
	return s, chatOn(t, s, rows)
}

// chatOn lists on s one Claude session whose transcript holds rows, to a
// phone paired with s.
func chatOn(t *testing.T, s *Service, rows string) sample.Session {
	t.Helper()
	x := sample.Session{Name: "api", Pane: "%3", PID: 41, Start: 9, Agent: "claude", SessionID: "s-api",
		Transcript: filepath.Join(t.TempDir(), "transcript.jsonl")}
	if err := os.WriteFile(x.Transcript, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	chatSeat(t, s, x)
	return x
}

// chatSeat lists x on s, in a seat, to a phone paired with s.
func chatSeat(t *testing.T, s *Service, x sample.Session) {
	t.Helper()
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{x}
	s.mu.Unlock()
	if s.Segments == nil {
		s.Segments, _ = segments.Open("")
	}
	s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: x.Agent, SessionID: x.SessionID, PID: x.PID, Transcript: x.Transcript}, time.Now())
	s.noteListed(proto.PhoneState{Sessions: []proto.PhoneSession{{ID: sample.PhoneID(x)}}})
	s.Home = t.TempDir()
	pairPocket(t, s.Home)
}

// chatAsk sends body as kind under envID and gives the chat-entries that
// answers it.
func chatAsk(t *testing.T, c transport.Conn, kind proto.Kind, envID string, body any) proto.ChatEntries {
	t.Helper()
	go func() { _ = c.Send(kind, envID, body) }()
	for {
		env := next(t, c, proto.KindChatEntries)
		if env.ID != envID {
			continue
		}
		var got proto.ChatEntries
		if err := json.Unmarshal(env.Body, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
}

// chatBatch is the next chat-entries the service sends unasked.
func chatBatch(t *testing.T, c transport.Conn) proto.ChatEntries {
	t.Helper()
	for {
		env := next(t, c, proto.KindChatEntries)
		if env.ID != "" {
			continue
		}
		var got proto.ChatEntries
		if err := json.Unmarshal(env.Body, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
}

func appendChat(t *testing.T, path, rows string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(rows); err != nil {
		t.Fatal(err)
	}
}

// TestAnUnpairedDeviceCannotOpenAChat: a phone whose key line is gone gets
// no chat of a listed session, and a paired phone gets none of a session
// it was never shown.
func TestAnUnpairedDeviceCannotOpenAChat(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))

	stranger := chatHello
	stranger.Device = "ba9876543210"
	c := helloOver(t, s, 0, stranger)
	got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), N: 40})
	if got.Code != proto.CodeRefused || len(got.Entries) != 0 || got.Stream != "" {
		t.Fatalf("an unpaired device's open: %+v", got)
	}

	c = helloOver(t, s, 0, chatHello)
	never := sample.PhoneID(sample.Session{Pane: "%0", PID: 7})
	got = chatAsk(t, c, proto.KindChatOpen, "o2", proto.ChatOpen{ID: never, N: 40})
	if got.Code != proto.CodeNotListed || len(got.Entries) != 0 || got.Stream != "" {
		t.Fatalf("an id never listed: %+v", got)
	}
	got = chatAsk(t, c, proto.KindChatResume, "o3", proto.ChatResume{ID: never, N: 40, After: "0:0|u0#0"})
	if got.Code != proto.CodeNotListed || len(got.Entries) != 0 {
		t.Fatalf("a resume of an id never listed: %+v", got)
	}
}

func ids(es []proto.ChatEntry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

// chatOpen opens x's chat on a fresh connection of a paired phone.
func chatOpen(t *testing.T, s *Service, x sample.Session, n int) (transport.Conn, proto.ChatEntries) {
	t.Helper()
	c := helloOver(t, s, 0, chatHello)
	return c, chatAsk(t, c, proto.KindChatOpen, "open", proto.ChatOpen{ID: sample.PhoneID(x), N: n})
}

func TestChatOpenSendsTheTail(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 60))
	c, got := chatOpen(t, s, x, 40)
	if got.Code != "" || got.Stream == "" || !got.More || got.Replace || len(got.Entries) != 40 {
		t.Fatalf("open: code %q stream %q more %v replace %v, %d entries", got.Code, got.Stream, got.More, got.Replace, len(got.Entries))
	}
	first, last := got.Entries[0], got.Entries[39]
	if first.ID != "u20#0" || last.ID != "u59#0" || last.Kind != "user" || last.Text != "hello 59" || last.At == "" {
		t.Fatalf("the window runs %+v to %+v, want u20 to u59", first, last)
	}

	appendChat(t, x.Transcript, chatLine(60)+"\n")
	if b := chatBatch(t, c); b.Stream != got.Stream || b.Replace || len(b.Entries) != 1 || b.Entries[0].ID != "u60#0" {
		t.Fatalf("the follow sent %+v, want u60 on the stream", b)
	}
}

func TestTheChatOpenSizeIsClamped(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 400))
	if _, got := chatOpen(t, s, x, 1000000); len(got.Entries) != chatMax || !got.More {
		t.Errorf("N=1000000 gave %d entries, want %d", len(got.Entries), chatMax)
	}
	if _, got := chatOpen(t, s, x, 0); len(got.Entries) != 1 || got.Entries[0].ID != "u399#0" {
		t.Errorf("N=0 gave %v, want the newest entry", ids(got.Entries))
	}
}

// resume reopens x's chat after its entry last, as an app does after a
// reconnect.
func resume(t *testing.T, s *Service, x sample.Session, last proto.ChatEntry, n int) proto.ChatEntries {
	t.Helper()
	c := helloOver(t, s, 0, chatHello)
	return chatAsk(t, c, proto.KindChatResume, "resume", proto.ChatResume{ID: sample.PhoneID(x), N: n, After: last.At + "|" + last.ID})
}

func TestResumeAfterAKnownIDSendsWhatFollows(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 50))
	c, open := chatOpen(t, s, x, 40)
	c.Close()
	appendChat(t, x.Transcript, chatLines(50, 60))
	got := resume(t, s, x, open.Entries[len(open.Entries)-1], 40)
	if got.Replace || got.Stream == "" || len(got.Entries) != 10 || got.Entries[0].ID != "u50#0" || got.Entries[9].ID != "u59#0" {
		t.Fatalf("resume: replace %v, %v; want u50 to u59 after the window", got.Replace, ids(got.Entries))
	}
}

func TestAResumeFarBehindGetsTheTail(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 50))
	c, open := chatOpen(t, s, x, 40)
	c.Close()
	appendChat(t, x.Transcript, chatLines(50, 550))
	got := resume(t, s, x, open.Entries[len(open.Entries)-1], 40)
	if !got.Replace || !got.More || len(got.Entries) != 40 || got.Entries[0].ID != "u510#0" || got.Entries[39].ID != "u549#0" {
		t.Fatalf("resume 500 behind: replace %v more %v, %v; want the newest 40", got.Replace, got.More, ids(got.Entries))
	}
}

func TestResumeWithAMissingIDSendsANewTail(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 50))
	got := resume(t, s, x, proto.ChatEntry{ID: "gone#0", At: "0:5"}, 40)
	if !got.Replace || !got.More || len(got.Entries) != 40 || got.Entries[39].ID != "u49#0" {
		t.Fatalf("resume after an unknown id: replace %v, %v; want a new tail", got.Replace, ids(got.Entries))
	}
}

func TestARotatedFileSendsReplace(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 50))
	c, open := chatOpen(t, s, x, 40)
	fresh := x.Transcript + ".new"
	if err := os.WriteFile(fresh, []byte(chatLines(100, 103)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fresh, x.Transcript); err != nil {
		t.Fatal(err)
	}
	got := chatBatch(t, c)
	if got.Stream != open.Stream || !got.Replace || got.More || len(got.Entries) != 3 || got.Entries[0].ID != "u100#0" {
		t.Fatalf("after a rotation: %+v, want a replace with u100 to u102", got)
	}
	appendChat(t, x.Transcript, chatLine(103)+"\n")
	if b := chatBatch(t, c); len(b.Entries) != 1 || b.Entries[0].ID != "u103#0" {
		t.Fatalf("the follow after a rotation sent %v, want u103", ids(b.Entries))
	}
}

func TestChatOlderPagesBack(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 50))
	c, open := chatOpen(t, s, x, 40)
	got := chatAsk(t, c, proto.KindChatOlder, "older", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[0].At, N: 40})
	if !got.Older || got.More || len(got.Entries) != 10 || got.Entries[0].ID != "u0#0" || got.Entries[9].ID != "u9#0" {
		t.Fatalf("older: %+v, want u0 to u9", got)
	}
	other := helloOver(t, s, 0, chatHello)
	if got := chatAsk(t, other, proto.KindChatOlder, "theirs", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[0].At, N: 40}); len(got.Entries) != 0 || got.Err == "" {
		t.Fatalf("another connection paged a stream not its own: %+v", got)
	}
}

func TestAnOldHelloGetsNoChatFrames(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 5))
	c := helloOver(t, s, 0, pocketHello)
	got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), N: 40})
	if got.Code != proto.CodeRefused || len(got.Entries) != 0 || got.Stream != "" {
		t.Fatalf("a hello without chat opened one: %+v", got)
	}
}

func TestPushPayloadsCarryNoEntryText(t *testing.T) {
	r := &pushRelay{}
	s, clock := pushService(t, r, islandPhone())
	log := &syncBuffer{}
	s.reviewLog = log
	x := chatOn(t, s, chatLines(0, 3))
	c, _ := chatOpen(t, s, x, 40)

	canary := `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"canary-7f3"}]}}`
	appendChat(t, x.Transcript, canary+"\n")
	if b := chatBatch(t, c); len(b.Entries) != 1 || b.Entries[0].Text != "canary-7f3" {
		t.Fatalf("the chat did not carry the canary: %+v", b)
	}
	busy := x
	busy.Busy, busy.Status = true, "busy"
	s.publish(sample.Snapshot{At: clock.now(), Sessions: []sample.Session{busy}}, func(state.Doc) {})
	for _, e := range r.waitFor(t, 1) {
		if strings.Contains(string(e.Payload), "canary-7f3") || strings.Contains(fmt.Sprint(e), "canary-7f3") {
			t.Errorf("a push holds the entry text: %s", e.Payload)
		}
	}
	if strings.Contains(log.String(), "canary-7f3") {
		t.Errorf("the log holds the entry text: %s", log.String())
	}
}

func TestTheChatStreamEndsWithThePhone(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 5))
	stream := func(id string) *chatStream {
		s.streamMu.Lock()
		defer s.streamMu.Unlock()
		return s.chats[id]
	}
	ended := func(st *chatStream, how string) {
		t.Helper()
		select {
		case <-st.done:
		case <-time.After(waitLimit):
			t.Fatalf("the follow did not end after %s", how)
		}
		if stream(st.id) != nil {
			t.Fatalf("the stream is still kept after %s", how)
		}
	}

	c, open := chatOpen(t, s, x, 40)
	st := stream(open.Stream)
	if st == nil {
		t.Fatal("no stream kept for the open")
	}
	go func() { _ = c.Send(proto.KindChatClose, "close", proto.ChatClose{Stream: open.Stream}) }()
	ended(st, "a close")

	c, open = chatOpen(t, s, x, 40)
	st = stream(open.Stream)
	c.Close()
	ended(st, "a disconnect")
}

// With its segment store off, a session's chat is its own transcript.
func TestAChatWithNoSeatReadsTheSession(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 5))
	s.Segments = nil
	_, got := chatOpen(t, s, x, 40)
	if len(got.Entries) != 5 || got.Entries[0].Segment != 0 || got.Entries[0].At != "0:0" {
		t.Fatalf("open with no seat: %+v", got)
	}
}

// chatFeed gives each chat-entries c gets unasked, from now on.
func chatFeed(c transport.Conn) <-chan proto.ChatEntries {
	feed := make(chan proto.ChatEntries, 64)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			var e proto.ChatEntries
			if env.Kind == proto.KindChatEntries && env.ID == "" && json.Unmarshal(env.Body, &e) == nil {
				feed <- e
			}
		}
	}()
	return feed
}

// chatUntil reads feed until it holds n entries, none of them a replace.
func chatUntil(t *testing.T, feed <-chan proto.ChatEntries, n int) []proto.ChatEntry {
	t.Helper()
	var got []proto.ChatEntry
	for len(got) < n {
		select {
		case e := <-feed:
			if e.Replace || e.Code != "" {
				t.Fatalf("got %+v, want entries appended", e)
			}
			got = append(got, e.Entries...)
		case <-time.After(waitLimit):
			t.Fatalf("got %v, want %d entries", ids(got), n)
		}
	}
	return got
}

func rowsOf(es []proto.ChatEntry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Kind + " " + e.Text
	}
	return out
}

func writeChat(t *testing.T, rows string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "next.jsonl")
	if err := os.WriteFile(path, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAClearMidStreamShowsANewConversation(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c, _ := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	next := writeChat(t, chatLines(100, 102))
	s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: "claude", SessionID: "s-api-2", PID: x.PID, Transcript: next}, time.Now())
	got := chatUntil(t, feed, 3)
	if want := []string{"divider New conversation", "user hello 100", "user hello 101"}; !slices.Equal(rowsOf(got), want) {
		t.Fatalf("after a /clear the chat got %q, want %q", rowsOf(got), want)
	}
	appendChat(t, next, chatLine(102)+"\n")
	if got := chatUntil(t, feed, 1); got[0].ID != "u102#0" {
		t.Fatalf("the follow after a /clear sent %v, want u102", ids(got))
	}
}

func TestAFreshSessionStreamsOnceItsPathAppears(t *testing.T) {
	s := newTest(t, time.Hour)
	x := sample.Session{Name: "api", Pane: "%3", PID: 41, Start: 9, Agent: "claude", SessionID: "s-api"}
	chatSeat(t, s, x)
	c, open := chatOpen(t, s, x, 40)
	if len(open.Entries) != 0 || open.Code != "" {
		t.Fatalf("a fresh session opened with %+v", open)
	}
	feed := chatFeed(c)
	path := writeChat(t, chatLines(0, 2))
	s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: "claude", SessionID: "s-api", PID: x.PID, Transcript: path}, time.Now())
	if got := chatUntil(t, feed, 2); !slices.Equal(ids(got), []string{"u0#0", "u1#0"}) {
		t.Fatalf("the fresh session streamed %v, want u0 and u1", ids(got))
	}
}

func TestAnAgentSwitchStreamsTheCodexFile(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c, _ := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	if !s.Segments.Switch(x.Pane, x.PID, segments.Segment{Agent: "codex"}, time.Now()) {
		t.Fatal("no seat to switch")
	}
	codex := writeChat(t, `{"type":"session_meta","payload":{"id":"c1","cli_version":"0.177.4"}}`+"\n"+
		`{"type":"response_item","payload":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"Codex here."}]}}`+"\n")
	y := sample.Session{Name: "api", Pane: x.Pane, PID: 77, Start: 12, Agent: "codex", SessionID: "c1", Transcript: codex}
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{y}
	s.mu.Unlock()
	s.Segments.Observe(segments.Obs{Pane: y.Pane, Agent: y.Agent, SessionID: y.SessionID, PID: y.PID, Transcript: codex}, time.Now())
	got := chatUntil(t, feed, 2)
	if want := []string{"divider Switched from Claude to Codex", "assistant Codex here."}; !slices.Equal(rowsOf(got), want) {
		t.Fatalf("after a switch the chat got %q, want %q", rowsOf(got), want)
	}
}

// An open chat follows a move to another account on to the copy, and gets
// only what the agent wrote there.
func TestAMoveSendsTheOpenChatOnlyNewLines(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: x.Agent, Login: "alice@one", SessionID: x.SessionID, PID: x.PID, Transcript: x.Transcript}, time.Now())
	c, _ := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	b, err := os.ReadFile(x.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Segments.Switch(x.Pane, x.PID, segments.Segment{Agent: "claude", Login: "alice@two", From: int64(len(b))}, time.Now()) {
		t.Fatal("no seat to switch")
	}
	copied := writeChat(t, string(b)+chatLine(3)+"\n")
	y := sample.Session{Name: "api", Pane: x.Pane, PID: 77, Start: 12, Agent: "claude", SessionID: x.SessionID, Transcript: copied}
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{y}
	s.mu.Unlock()
	s.Segments.Observe(segments.Obs{Pane: y.Pane, Agent: y.Agent, Login: "alice@two", SessionID: y.SessionID, PID: y.PID, Transcript: copied}, time.Now())
	got := chatUntil(t, feed, 2)
	if want := []string{"divider Claude · alice@one → alice@two", "user hello 3"}; !slices.Equal(rowsOf(got), want) {
		t.Fatalf("after a move the chat got %q, want %q", rowsOf(got), want)
	}
}

func TestChatStreamsArePerConnectionCapped(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c := helloOver(t, s, 0, chatHello)
	for i := range maxStreams {
		if got := chatAsk(t, c, proto.KindChatOpen, fmt.Sprint("o", i), proto.ChatOpen{ID: sample.PhoneID(x), N: 40}); got.Stream == "" {
			t.Fatalf("open %d: %+v", i, got)
		}
	}
	got := chatAsk(t, c, proto.KindChatOpen, "over", proto.ChatOpen{ID: sample.PhoneID(x), N: 40})
	if got.Code != proto.CodeFull || got.Stream != "" || len(got.Entries) != 0 {
		t.Fatalf("an open over the cap: %+v", got)
	}
	if _, got := chatOpen(t, s, x, 40); got.Stream == "" {
		t.Fatalf("another connection's open was capped: %+v", got)
	}
}

func TestARevokedPhoneGetsNoMoreEntries(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c, open := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	appendChat(t, x.Transcript, chatLine(3)+"\n")
	deadline := time.After(2*time.Second + 500*time.Millisecond)
	refused := false
	for !refused {
		select {
		case e := <-feed:
			if len(e.Entries) > 0 {
				t.Fatalf("a revoked phone got %v", ids(e.Entries))
			}
			refused = e.Code == proto.CodeRefused && e.Err == notPaired && e.Stream == open.Stream
		case <-deadline:
			t.Fatal("no refused reply within 2 s of the revoke")
		}
	}
	appendChat(t, x.Transcript, chatLine(4)+"\n")
	select {
	case e := <-feed:
		t.Fatalf("after the refused reply the phone got %+v", e)
	case <-time.After(1500 * time.Millisecond):
	}
}

// TestFollowSendsEveryBlockOfALine: the blocks of one line share its
// offset, and each of them goes out.
func TestFollowSendsEveryBlockOfALine(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c, _ := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	appendChat(t, x.Transcript, `{"type":"user","uuid":"m1","message":{"role":"user","content":[{"type":"text","text":"look"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]}}`+"\n")
	if got := chatUntil(t, feed, 2); !slices.Equal(ids(got), []string{"m1#0", "m1#1"}) {
		t.Fatalf("a line of two blocks sent %v, want m1#0 and m1#1", ids(got))
	}
}

// TestARevokedPhoneGetsNoReplacedWindow: a file replaced after the revoke
// sends the phone its one refusal, not the new file's entries.
func TestARevokedPhoneGetsNoReplacedWindow(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	c, open := chatOpen(t, s, x, 40)
	feed := chatFeed(c)
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := x.Transcript + ".new"
	if err := os.WriteFile(fresh, []byte(chatLines(100, 103)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fresh, x.Transcript); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2*time.Second + 500*time.Millisecond)
	for refused := false; !refused; {
		select {
		case e := <-feed:
			if len(e.Entries) > 0 || e.Replace {
				t.Fatalf("a revoked phone got %+v", e)
			}
			refused = e.Code == proto.CodeRefused && e.Stream == open.Stream
		case <-deadline:
			t.Fatal("no refused reply within 2 s of the revoke")
		}
	}
	select {
	case e := <-feed:
		t.Fatalf("after the refused reply the phone got %+v", e)
	case <-time.After(500 * time.Millisecond):
	}
}

// TestTwoStreamsCountAnUnknownLineOnce: one seat's line is counted by one
// of its streams; when that one ends, another counts.
func TestTwoStreamsCountAnUnknownLineOnce(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	a, openA := chatOpen(t, s, x, 40)
	b, _ := chatOpen(t, s, x, 40)
	feedA, feedB := chatFeed(a), chatFeed(b)
	appendChat(t, x.Transcript, `{"type":"assistant","uuid":"z1","version":"9.9.9","message":{"content":42}}`+"\n")
	chatUntil(t, feedA, 1)
	chatUntil(t, feedB, 1)
	if n := s.chatCounts.Get("claude/9.9.9"); n != 1 {
		t.Fatalf("two streams counted one unknown line %d times", n)
	}

	s.streamMu.Lock()
	st := s.chats[openA.Stream]
	s.streamMu.Unlock()
	go func() { _ = a.Send(proto.KindChatClose, "close", proto.ChatClose{Stream: openA.Stream}) }()
	<-st.done
	appendChat(t, x.Transcript, `{"type":"assistant","uuid":"z2","version":"9.9.9","message":{"content":42}}`+"\n")
	chatUntil(t, feedB, 1)
	if n := s.chatCounts.Get("claude/9.9.9"); n != 2 {
		t.Fatalf("after the counting stream closed the count is %d, want 2", n)
	}
}

// TestAPrunedSeatKeepsPaging: a seat forgotten under a live stream keeps
// its segments' keys, so the stream follows on and pages back.
func TestAPrunedSeatKeepsPaging(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 60))
	s.Segments.Observe(segments.Obs{Pane: x.Pane, Agent: "claude", SessionID: "s-api-2", PID: x.PID, Transcript: x.Transcript}, time.Now())
	c, open := chatOpen(t, s, x, 40)
	s.Segments.Prune(time.Now().Add(segments.Forget + time.Hour))
	time.Sleep(chat.MovedEvery + 500*time.Millisecond) // the follow asks the seat
	appendChat(t, x.Transcript, chatLine(60)+"\n")
	if b := chatBatch(t, c); b.Replace || len(b.Entries) != 1 || b.Entries[0].ID != "u60#0" || b.Entries[0].Segment != open.Entries[39].Segment {
		t.Fatalf("after the prune the follow sent %+v", b)
	}
	got := chatAsk(t, c, proto.KindChatOlder, "older", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[0].At, N: 40})
	if got.Err != "" || len(got.Entries) == 0 {
		t.Fatalf("paging after the prune: %+v", got)
	}
}
