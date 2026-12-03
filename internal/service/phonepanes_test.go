package service

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
	"github.com/blox-eng/matchblox/internal/transport"
)

// listedOver reads c until a snapshot lists id on host.
func listedOver(t *testing.T, c transport.Conn, host, id string) {
	t.Helper()
	for {
		env, err := recv(t, c, host+" listing "+id)
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind != proto.KindSnapshot {
			continue
		}
		var st proto.PhoneState
		if json.Unmarshal(env.Body, &st) == nil && slices.ContainsFunc(st.Sessions, func(s proto.PhoneSession) bool { return s.Host == host && s.ID == id }) {
			return
		}
	}
}

// relayedMissed is what the desk keeps of stream's output after seq.
func relayedMissed(s *Service, stream string, seq uint64) string {
	s.streamMu.Lock()
	rs := s.relayed[stream]
	s.streamMu.Unlock()
	if rs == nil {
		return ""
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	chunks, _ := rs.ring.Since(seq)
	var text strings.Builder
	for _, ch := range chunks {
		text.Write(ch.Data)
	}
	return text.String()
}

// TestRelayedPaneStreams: a build-box session opens on the phone through
// the desk, and takes keys, a size and a close there. A phone that drops
// resumes with what it missed; a desk whose link to build-box drops goes
// on with the next link.
func TestRelayedPaneStreams(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	x, pane := agentOn(t, tmux, server, api, "printf 'MARKER-api\\n'; exec cat")
	x.SessionID = "s-api"
	until(t, "the marker on the screen", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "MARKER-api") })
	r := newPhoneRig(t, nil, x)
	timersOf(r.desk) // the desk's grace for a dropped phone never ends here
	id := sample.PhoneID(x)
	c := helloOver(t, r.desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	listedOver(t, c, "build-box", id)

	got := openOver(t, c, "o1", proto.PaneOpen{ID: id, Host: "build-box", Cols: 40, Rows: 20})
	if got.Code != "" || got.Err != "" || got.Snapshot == nil || !strings.Contains(got.Snapshot.Text, "MARKER-api") {
		t.Fatalf("the relayed open: %+v", got)
	}
	stream := got.Stream
	if len(stream) != 32 || strings.Trim(stream, "0123456789abcdef") != "" {
		t.Fatalf("stream id %q, want 32 hex", stream)
	}

	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("typed-1\n")})
	until(t, "typed-1 in the pane", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "typed-1") })
	seqs, _ := outputs(t, c, stream, "typed-1")
	if seqs[0] != got.Snapshot.Seq+1 {
		t.Fatalf("the first output's seq %d after a snapshot at %d", seqs[0], got.Snapshot.Seq)
	}

	_ = c.Send(proto.KindSize, "z1", proto.PaneSize{Stream: stream, Cols: 60, Rows: 30})
	until(t, "the phone's size", func() bool {
		return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") == "60x30"
	})

	// The phone drops; build-box's output goes on into the desk's ring.
	var last uint64
	_ = c.Send(proto.KindInput, "i2", proto.PaneInput{Stream: stream, Data: []byte("seen-2\n")})
	seqs, _ = outputs(t, c, stream, "seen-2")
	last = seqs[len(seqs)-1]
	c.Close()
	tmux("send-keys", "-t", pane, "-l", "missed-1\n")
	until(t, "missed-1 kept on the desk", func() bool {
		return strings.Count(relayedMissed(r.desk, stream, last), "missed-1") == 2 // the echo and cat's copy
	})
	back := helloOver(t, r.desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	again := openOver(t, back, "o2", proto.PaneOpen{ID: id, Host: "build-box", Cols: 60, Rows: 30, Resume: &proto.PaneResume{Stream: stream, Seq: last}})
	if !again.Resumed || again.Stream != stream || again.Snapshot != nil || again.Err != "" {
		t.Fatalf("the resume through the desk: %+v", again)
	}
	seqs, _ = outputs(t, back, stream, "missed-1")
	for i, seq := range seqs {
		if seq != last+1+uint64(i) {
			t.Fatalf("seqs after %d: %v", last, seqs)
		}
	}

	// The desk's link to build-box drops: the stream goes on over the next.
	r.drop()
	eventually(t, "build-box linked again", func() bool {
		st := r.desk.hostsState().Hosts
		return r.dials() == 2 && len(st) == 1 && st[0].Status == "live"
	})
	_ = back.Send(proto.KindInput, "i3", proto.PaneInput{Stream: stream, Data: []byte("after-drop\n")})
	outputs(t, back, stream, "after-drop")

	_ = back.Send(proto.KindClose, "c1", proto.PaneClose{Stream: stream})
	until(t, "build-box's control client gone", func() bool { return controlClients(tmux) == 0 })
}

// TestRelayedOpenFromAnAgentsPaneIsRefused: an agent that dials the socket
// and says it is a desk's link opens no pane.
func TestRelayedOpenFromAnAgentsPaneIsRefused(t *testing.T) {
	s := listed(t, api)
	withTmux(s, "3.4")
	s.PeerPane = func(pid int) string { return map[int]string{100: api.Pane}[pid] }
	opens := countOpens(s)
	c := helloOver(t, s, 100, proto.Hello{Client: proto.ClientConsole, Relay: true, Host: "desk"})

	if got := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(api), Cols: 40, Rows: 20}); got.Code != proto.CodeRefused {
		t.Fatalf("a relayed open from an agent's pane: %+v", got)
	}
	if n := opens.Load(); n != 0 {
		t.Fatalf("%d control clients started for an agent", n)
	}
}
