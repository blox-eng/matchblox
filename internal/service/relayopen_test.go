package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// slowRemote is build-box's service, listing x, that answers each open
// and each chat open only once gate is closed. Its hello reads reads, and
// each chat frame it gets goes to chats, when not nil.
func slowRemote(ctx context.Context, c transport.Conn, x sample.Session, gate <-chan struct{}, reads []string, chats chan<- proto.Envelope) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "build-box", Reads: reads}) != nil {
		return
	}
	if _, err := c.Recv(); err != nil {
		return
	}
	var d state.Doc
	d.At, d.Sessions = time.Now(), []sample.Session{x}
	if c.Send(proto.KindSnapshot, "", proto.State{Doc: d}) != nil {
		return
	}
	n := 0
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		var answer func(id, stream string)
		switch env.Kind {
		case proto.KindOpen:
			answer = func(id, stream string) {
				_ = c.Send(proto.KindOpened, id, proto.PaneOpened{Stream: stream, Snapshot: &proto.PaneSnapshot{Seq: 1, Text: "flint"}})
			}
		case proto.KindChatOpen, proto.KindChatResume, proto.KindChatOlder, proto.KindChatClose:
			if chats != nil {
				chats <- env
			}
			if env.Kind != proto.KindChatOpen {
				continue
			}
			answer = func(id, stream string) {
				_ = c.Send(proto.KindChatEntries, id, proto.ChatEntries{Stream: stream, Entries: []proto.ChatEntry{{ID: "u0#0", At: "0:0", Kind: "user", Text: "flint"}}})
			}
		default:
			continue
		}
		n++
		go func(id string, stream string) {
			select {
			case <-gate:
			case <-ctx.Done():
				return
			}
			answer(id, stream)
		}(env.ID, fmt.Sprintf("box-%d", n))
	}
}

// A phone whose relayed opens wait on a slow host still gets its pongs,
// and the opens still hold the phone's stream cap.
func TestASlowRelayedOpenHoldsUpNoPing(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go slowRemote(ctx, transport.NewConn(b), x, gate, nil, nil)
		return transport.NewConn(a), nil
	}
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	timersOf(desk)
	c := helloOver(t, desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	listedOver(t, c, "build-box", sample.PhoneID(x))
	got := make(chan proto.Envelope, 64)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				close(got)
				return
			}
			got <- env
		}
	}()

	opens := maxStreams + 2
	go func() { // the desk reads each send before the next goes
		for i := range opens {
			_ = c.Send(proto.KindOpen, fmt.Sprintf("o%d", i), proto.PaneOpen{ID: sample.PhoneID(x), Host: "build-box", Cols: 40, Rows: 20})
		}
		_ = c.Send(proto.KindPing, "p1", struct{}{})
	}()
	pongBy := time.After(time.Second)
	opened := map[string]proto.PaneOpened{}
	for ponged := false; !ponged; {
		select {
		case env := <-got:
			switch env.Kind {
			case proto.KindPong:
				ponged = true
			case proto.KindOpened:
				var o proto.PaneOpened
				_ = json.Unmarshal(env.Body, &o)
				opened[env.ID] = o
			}
		case <-pongBy:
			t.Fatalf("no pong in 1s while the host held its opens")
		}
	}

	close(gate)
	deadline := time.After(waitLimit)
	for len(opened) < opens {
		select {
		case env, ok := <-got:
			if !ok {
				t.Fatal("the phone's link closed")
			}
			if env.Kind == proto.KindOpened {
				var o proto.PaneOpened
				_ = json.Unmarshal(env.Body, &o)
				opened[env.ID] = o
			}
		case <-deadline:
			t.Fatalf("%d of %d opens answered in %v", len(opened), opens, waitLimit)
		}
	}
	streams, full := 0, 0
	for _, o := range opened {
		switch {
		case o.Stream != "":
			streams++
		case o.Code == proto.CodeFull:
			full++
		}
	}
	if streams != maxStreams || full != opens-maxStreams {
		t.Fatalf("%d streams and %d full of %d opens, want %d and %d: %+v", streams, full, opens, maxStreams, opens-maxStreams, opened)
	}
}

// chatRelay is a desk, with pocketDevice paired, linked to build-box,
// which runs x: a Claude session whose transcript holds rows.
func chatRelay(t *testing.T, rows string) (*relay, sample.Session) {
	t.Helper()
	x := sample.Session{Name: "api", Pane: "%3", PID: 41, Start: 9, Agent: "claude", SessionID: "s-api",
		Transcript: filepath.Join(t.TempDir(), "transcript.jsonl")}
	if err := os.WriteFile(x.Transcript, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &relay{}
	r.box, _ = holdsTest(t, x)
	r.box.Host = "build-box"
	r.box.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{x}} }
	boxCtx := run(t, r.box)

	r.desk = newTest(t, time.Hour)
	r.desk.Host = "desk"
	r.desk.Home = t.TempDir()
	pairPocket(t, r.desk.Home)
	r.desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(r.desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.desk.DialHost = func(_ context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		boxEnd := transport.NewConn(b)
		r.mu.Lock()
		r.links = append(r.links, boxEnd)
		r.mu.Unlock()
		go r.box.Handle(boxCtx, boxEnd) //nolint:errcheck // ends with the test
		return transport.NewConn(a), nil
	}
	r.ctx = run(t, r.desk)
	eventually(t, "build-box live", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	return r, x
}

// chatPhone is pocketDevice on the desk, shown x on build-box.
func chatPhone(t *testing.T, r *relay, x sample.Session, h proto.Hello) transport.Conn {
	t.Helper()
	c := helloOver(t, r.desk, 0, h)
	listedOver(t, c, "build-box", sample.PhoneID(x))
	return c
}

// chatsOn counts s's own chat streams and the ones it shows from another
// machine.
func chatsOn(s *Service) (own, relayed int) {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	return len(s.chats), len(s.relayChats)
}

func noChatsOn(t *testing.T, r *relay, after string) {
	t.Helper()
	eventually(t, "no chat stream on build-box or the desk after "+after, func() bool {
		box, _ := chatsOn(r.box)
		_, desk := chatsOn(r.desk)
		return box == 0 && desk == 0
	})
}

func TestChatFramesReachASessionOnAnotherMachine(t *testing.T) {
	r, x := chatRelay(t, chatLines(0, 60))
	c := chatPhone(t, r, x, chatHello)

	open := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	if open.Code != "" || open.Err != "" || len(open.Entries) != 40 || !open.More || open.Entries[39].ID != "u59#0" {
		t.Fatalf("the relayed open: %+v", open)
	}
	if len(open.Stream) != 32 || strings.Trim(open.Stream, "0123456789abcdef") != "" {
		t.Fatalf("stream id %q, want the desk's own 32 hex", open.Stream)
	}
	older := chatAsk(t, c, proto.KindChatOlder, "p1", proto.ChatOlder{Stream: open.Stream, Before: open.Entries[0].At, N: 40})
	if older.Stream != open.Stream || !older.Older || len(older.Entries) != 20 || older.Entries[0].ID != "u0#0" {
		t.Fatalf("the relayed page: %+v", older)
	}

	feed := chatFeed(c)
	appendChat(t, x.Transcript, chatLines(60, 62))
	if got := chatUntil(t, feed, 2); !slices.Equal(ids(got), []string{"u60#0", "u61#0"}) {
		t.Fatalf("the relayed follow sent %v", ids(got))
	}

	go func() { _ = c.Send(proto.KindChatClose, "c1", proto.ChatClose{Stream: open.Stream}) }()
	noChatsOn(t, r, "a close")
}

func TestAnOldMachineAnswersCodeOld(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	close(gate)
	chats := make(chan proto.Envelope, 8)
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.Home = t.TempDir()
	pairPocket(t, desk.Home)
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go slowRemote(ctx, transport.NewConn(b), x, gate, nil, chats)
		return transport.NewConn(a), nil
	}
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	c := helloOver(t, desk, 0, chatHello)
	listedOver(t, c, "build-box", sample.PhoneID(x))

	got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	if got.Code != proto.CodeOld || len(got.Entries) != 0 || got.Stream != "" {
		t.Fatalf("an open on an old machine: %+v", got)
	}
	select {
	case env := <-chats:
		t.Fatalf("the old machine got a chat frame: %s", env.Kind)
	case <-time.After(200 * time.Millisecond):
	}
}

// slowChatDesk is a desk, with pocketDevice paired, linked to a slowRemote
// that reads chat, lists x and answers once gate closes. Each chat frame
// the remote gets goes to chats.
func slowChatDesk(t *testing.T, x sample.Session, gate <-chan struct{}, chats chan<- proto.Envelope) *Service {
	t.Helper()
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.Home = t.TempDir()
	pairPocket(t, desk.Home)
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go slowRemote(ctx, transport.NewConn(b), x, gate, []string{proto.ReadReview, proto.ReadChat}, chats)
		return transport.NewConn(a), nil
	}
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	return desk
}

// The desk checks the phone before any chat frame goes to the far machine.
func TestARelayedChatKeepsTheDeskGuards(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	close(gate)
	chats := make(chan proto.Envelope, 8)
	desk := slowChatDesk(t, x, gate, chats)
	id := sample.PhoneID(x)

	stranger := chatHello
	stranger.Device = "ba9876543210"
	c := helloOver(t, desk, 0, stranger)
	listedOver(t, c, "build-box", id)
	if got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: id, Host: "build-box", N: 40}); got.Code != proto.CodeRefused || got.Stream != "" {
		t.Fatalf("an unpaired device's relayed open: %+v", got)
	}
	c = helloOver(t, desk, 0, pocketHello)
	if got := chatAsk(t, c, proto.KindChatOpen, "o2", proto.ChatOpen{ID: id, Host: "build-box", N: 40}); got.Code != proto.CodeRefused || got.Stream != "" {
		t.Fatalf("a hello without chat opened a relayed one: %+v", got)
	}
	c = helloOver(t, desk, 0, chatHello)
	never := sample.PhoneID(sample.Session{Pane: "%0", PID: 7})
	if got := chatAsk(t, c, proto.KindChatOpen, "o3", proto.ChatOpen{ID: never, Host: "build-box", N: 40}); got.Code != proto.CodeNotListed || got.Stream != "" {
		t.Fatalf("an id never listed on build-box: %+v", got)
	}
	if got := chatAsk(t, c, proto.KindChatOpen, "o4", proto.ChatOpen{ID: id, Host: "nowhere", N: 40}); got.Code != proto.CodeNotListed || got.Stream != "" {
		t.Fatalf("a host the desk has not: %+v", got)
	}
	select {
	case env := <-chats:
		t.Fatalf("build-box got %s for a phone the desk refused", env.Kind)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestARevokeAtTheDeskEndsARelayedChat(t *testing.T) {
	r, x := chatRelay(t, chatLines(0, 3))
	c := chatPhone(t, r, x, chatHello)
	open := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	if open.Stream == "" {
		t.Fatalf("the relayed open: %+v", open)
	}
	feed := chatFeed(c)
	if err := os.WriteFile(filepath.Join(r.desk.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	appendChat(t, x.Transcript, chatLine(3)+"\n")
	deadline := time.After(2*time.Second + 500*time.Millisecond)
	for refused := false; !refused; {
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
	noChatsOn(t, r, "a revoke")
	appendChat(t, x.Transcript, chatLine(4)+"\n")
	select {
	case e := <-feed:
		t.Fatalf("after the refused reply the phone got %+v", e)
	case <-time.After(1500 * time.Millisecond):
	}
}

func TestADroppedPhoneEndsTheFarChat(t *testing.T) {
	r, x := chatRelay(t, chatLines(0, 3))
	c := chatPhone(t, r, x, chatHello)
	if open := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40}); open.Stream == "" {
		t.Fatalf("the relayed open: %+v", open)
	}
	if box, desk := chatsOn(r.box); box != 1 || desk != 0 {
		t.Fatalf("build-box holds %d chats and %d relayed, want 1 and 0", box, desk)
	}
	c.Close()
	noChatsOn(t, r, "the phone dropped")
}

func TestALostLinkEndsItsRelayedChats(t *testing.T) {
	r, x := chatRelay(t, chatLines(0, 3))
	c := chatPhone(t, r, x, chatHello)
	open := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	feed := chatFeed(c)
	r.drop()
	select {
	case e := <-feed:
		if e.Stream != open.Stream || e.Err != "build-box is not reachable: the link ended" || len(e.Entries) != 0 {
			t.Fatalf("the phone got %+v when the link ended", e)
		}
	case <-time.After(waitLimit):
		t.Fatal("the phone was not told the link ended")
	}
	noChatsOn(t, r, "the link ended")
}

// A phone whose relayed chat opens wait on a slow host still gets its
// pongs, and the opens hold the connection's cap.
func TestASlowRelayedChatHoldsUpNoPing(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	desk := slowChatDesk(t, x, gate, nil)
	c := helloOver(t, desk, 0, chatHello)
	listedOver(t, c, "build-box", sample.PhoneID(x))
	got := make(chan proto.Envelope, 64)
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				close(got)
				return
			}
			got <- env
		}
	}()

	opens := maxStreams + 2
	go func() {
		for i := range opens {
			_ = c.Send(proto.KindChatOpen, fmt.Sprintf("o%d", i), proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
		}
		_ = c.Send(proto.KindPing, "p1", struct{}{})
	}()
	answered := map[string]proto.ChatEntries{}
	take := func(env proto.Envelope) {
		var e proto.ChatEntries
		if env.Kind == proto.KindChatEntries && env.ID != "" && json.Unmarshal(env.Body, &e) == nil {
			answered[env.ID] = e
		}
	}
	pongBy := time.After(time.Second)
	for ponged := false; !ponged; {
		select {
		case env := <-got:
			ponged = env.Kind == proto.KindPong
			take(env)
		case <-pongBy:
			t.Fatal("no pong in 1s while the host held its chat opens")
		}
	}
	close(gate)
	deadline := time.After(waitLimit)
	for len(answered) < opens {
		select {
		case env, ok := <-got:
			if !ok {
				t.Fatal("the phone's link closed")
			}
			take(env)
		case <-deadline:
			t.Fatalf("%d of %d chat opens answered in %v", len(answered), opens, waitLimit)
		}
	}
	streams, full := 0, 0
	for _, e := range answered {
		switch {
		case e.Stream != "" && len(e.Entries) == 1:
			streams++
		case e.Code == proto.CodeFull:
			full++
		}
	}
	if streams != maxStreams || full != opens-maxStreams {
		t.Fatalf("%d streams and %d full of %d opens, want %d and %d: %+v", streams, full, opens, maxStreams, opens-maxStreams, answered)
	}
}

// The far machine gives a chat to a desk's link that reads chat, from no
// agent's pane, of its own sessions only.
func TestAFarMachineKeepsItsChatGuards(t *testing.T) {
	s, x := chatDesk(t, chatLines(0, 3))
	s.PeerPane = func(pid int) string { return map[int]string{100: x.Pane}[pid] }
	link := proto.Hello{Client: proto.ClientConsole, Relay: true, Host: "desk", Reads: []string{proto.ReadReview, proto.ReadChat}}
	id := sample.PhoneID(x)

	c := helloOver(t, s, 100, link)
	if got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: id, N: 40}); got.Code != proto.CodeRefused || got.Stream != "" {
		t.Fatalf("a desk's link from an agent's pane: %+v", got)
	}
	old := link
	old.Reads = []string{proto.ReadReview}
	c = helloOver(t, s, 0, old)
	if got := chatAsk(t, c, proto.KindChatOpen, "o2", proto.ChatOpen{ID: id, N: 40}); got.Code != proto.CodeRefused || got.Stream != "" {
		t.Fatalf("a desk's link that reads no chat: %+v", got)
	}
	c = helloOver(t, s, 0, link)
	if got := chatAsk(t, c, proto.KindChatOpen, "o3", proto.ChatOpen{ID: id, Host: "build-box", N: 40}); got.Code != proto.CodeNotListed || got.Stream != "" {
		t.Fatalf("a desk's link that names another host: %+v", got)
	}
	if got := chatAsk(t, c, proto.KindChatOpen, "o4", proto.ChatOpen{ID: id, N: 40}); got.Stream == "" || len(got.Entries) != 3 {
		t.Fatalf("a desk's link's open: %+v", got)
	}
}

// floodRemote is build-box's service, listing x and reading chat, that
// answers a chat open with its stream "box-1" and then sends n batches of
// it at once. Each chat frame it gets goes to chats.
func floodRemote(ctx context.Context, c transport.Conn, x sample.Session, n int, chats chan<- proto.Envelope) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "build-box", Reads: []string{proto.ReadReview, proto.ReadChat}}) != nil {
		return
	}
	if _, err := c.Recv(); err != nil {
		return
	}
	var d state.Doc
	d.At, d.Sessions = time.Now(), []sample.Session{x}
	if c.Send(proto.KindSnapshot, "", proto.State{Doc: d}) != nil {
		return
	}
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		switch env.Kind {
		case proto.KindChatOpen:
			_ = c.Send(proto.KindChatEntries, env.ID, proto.ChatEntries{Stream: "box-1"})
			go func() {
				for i := range n {
					e := proto.ChatEntry{ID: fmt.Sprintf("u%d#0", i), At: fmt.Sprintf("0:%d", i), Kind: "user", Text: "flood"}
					if c.Send(proto.KindChatEntries, "", proto.ChatEntries{Stream: "box-1", Entries: []proto.ChatEntry{e}}) != nil {
						return
					}
				}
			}()
		case proto.KindChatClose, proto.KindChatOlder:
			chats <- env
		}
	}
}

// A phone that stops reading its relayed chat loses the chat, not the
// desk's memory: past relayChatQueue batches the stream ends on both
// machines, and the phone is told why.
func TestARelayedChatThatFallsBehindEnds(t *testing.T) {
	x := flint()
	chats := make(chan proto.Envelope, 8)
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.Home = t.TempDir()
	pairPocket(t, desk.Home)
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	flood := 4 * relayChatQueue
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go floodRemote(ctx, transport.NewConn(b), x, flood, chats)
		return transport.NewConn(a), nil
	}
	run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == linkLive && st[0].State != nil
	})
	c := helloOver(t, desk, 0, chatHello)
	listedOver(t, c, "build-box", sample.PhoneID(x))
	open := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	// On a loaded machine the flood can pass the limit before the open's
	// reply goes out: then the open itself is told, under its own id.
	fellAtOpen := open.Stream == "" && open.Code == proto.CodeFull && open.Err == "this chat fell behind · open it again"
	if open.Stream == "" && !fellAtOpen {
		t.Fatalf("the relayed open: %+v", open)
	}

	// The phone reads nothing now.
	select {
	case env := <-chats:
		if env.Kind != proto.KindChatClose || !strings.Contains(string(env.Body), `"box-1"`) {
			t.Fatalf("build-box got %s %s, want the close of box-1", env.Kind, env.Body)
		}
	case <-time.After(waitLimit):
		t.Fatal("build-box's stream was not closed when the phone fell behind")
	}
	if _, n := chatsOn(desk); n != 0 {
		t.Fatalf("the desk still holds %d relayed chats", n)
	}
	if fellAtOpen {
		return
	}

	got := 0
	for {
		var e proto.ChatEntries
		if err := json.Unmarshal(next(t, c, proto.KindChatEntries).Body, &e); err != nil {
			t.Fatal(err)
		}
		if e.Code == "" {
			got++
			continue
		}
		if e.Code != proto.CodeFull || e.Err != "this chat fell behind · open it again" || e.Stream != open.Stream || len(e.Entries) != 0 {
			t.Fatalf("the phone was told %+v", e)
		}
		break
	}
	if got > relayChatQueue+1 {
		t.Fatalf("the phone got %d batches, more than the desk may hold (%d) and the one in flight", got, relayChatQueue)
	}
}

// A revoke while a relayed open waits on its host answers that open, under
// its own id, and the host's late stream is closed there.
func TestARevokeAnswersAWaitingRelayedOpen(t *testing.T) {
	x := flint()
	gate := make(chan struct{})
	chats := make(chan proto.Envelope, 8)
	desk := slowChatDesk(t, x, gate, chats)
	c := helloOver(t, desk, 0, chatHello)
	listedOver(t, c, "build-box", sample.PhoneID(x))
	go func() {
		_ = c.Send(proto.KindChatOpen, "o1", proto.ChatOpen{ID: sample.PhoneID(x), Host: "build-box", N: 40})
	}()
	if env := <-chats; env.Kind != proto.KindChatOpen {
		t.Fatalf("build-box got %s, want the open", env.Kind)
	}
	if err := os.WriteFile(filepath.Join(desk.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var got proto.ChatEntries
	for env := next(t, c, proto.KindChatEntries); ; env = next(t, c, proto.KindChatEntries) {
		if env.ID == "o1" {
			_ = json.Unmarshal(env.Body, &got)
			break
		}
	}
	if got.Code != proto.CodeRefused || len(got.Entries) != 0 {
		t.Fatalf("the waiting open was answered %+v", got)
	}
	close(gate)
	select {
	case env := <-chats:
		if env.Kind != proto.KindChatClose {
			t.Fatalf("build-box got %s, want the close of its late stream", env.Kind)
		}
	case <-time.After(waitLimit):
		t.Fatal("build-box's late stream was not closed")
	}
	if _, n := chatsOn(desk); n != 0 {
		t.Fatalf("the desk still holds %d relayed chats", n)
	}
}
