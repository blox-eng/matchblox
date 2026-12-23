package service

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// readHost is a sendHost with one long message from peer-send in %1 to mate
// in %2, and the callers' panes by pid: 1 to 4 in %1 to %4, 77 the person's
// terminal, 88 no pane and no terminal.
func readHost(t *testing.T) (h *sendHost, id, text string) {
	t.Helper()
	h = newSendHost(t, idleMate)
	text = strings.Repeat("a line of it\n", 50)
	if res := h.send(t, "%2", text); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	h.s.PeerPane = func(pid int) string { return map[int]string{1: "%1", 2: "%2", 3: "%3", 4: "%4"}[pid] }
	h.s.TTYPane = func(pid int) (string, bool) { return "", pid == 77 }
	return h, h.stored(t).ID, text
}

// readAs asks for the message id from the process pid, which claims to be
// in the pane claim.
func readAs(t *testing.T, h *sendHost, pid int, client, claim, id string) proto.Result {
	t.Helper()
	res := actOver(t, h.s, pid, client, proto.Act{RecID: proto.ReadPrefix + id, From: claim})
	res.ActID = ""
	return res
}

// TestAThirdSessionReadsNothing: whatever it claims, it hears what it would
// for an id that is not there.
func TestAThirdSessionReadsNothing(t *testing.T) {
	h, id, text := readHost(t)
	for name, c := range map[string]struct {
		pid           int
		client, claim string
	}{
		"another session":                   {3, proto.ClientCLI, ""},
		"one that claims the receiver's":    {3, proto.ClientCLI, "%2"},
		"one that says it is a console":     {3, proto.ClientConsole, ""},
		"a chain mate":                      {4, proto.ClientCLI, "%1"},
		"a process with no place":           {88, proto.ClientCLI, "%2"},
		"one with no place, as a console":   {88, proto.ClientConsole, ""},
		"no peer credentials":               {-1, proto.ClientCLI, "%2"},
		"no peer credentials, as a console": {-1, proto.ClientConsole, "%2"},
	} {
		got := readAs(t, h, c.pid, c.client, c.claim, id)
		none := readAs(t, h, c.pid, c.client, c.claim, "maaaaaa")
		if got.Err != messages.ErrNone.Error() || none.Err != got.Err || got.Text != "" || got.Note != none.Note || got.Refused != none.Refused {
			t.Errorf("%s: %+v; for no message %+v", name, got, none)
		}
		if strings.Contains(got.Err, text[:12]) {
			t.Errorf("%s read %q", name, got.Err)
		}
	}
	if !h.stored(t).ReadAt.IsZero() {
		t.Error("a refused read marked the message read")
	}
	for _, bad := range []string{"", "../messages/" + id, id + ".json"} {
		if res := readAs(t, h, 77, proto.ClientCLI, "", bad); res.Err != messages.ErrNone.Error() {
			t.Errorf("the id %q: %+v", bad, res)
		}
	}
}

// TestAFormerPaneOwnerReadsNothing: another agent runs in the receiver's old
// pane, with or without a session id yet. The pane does not make it the
// receiver.
func TestAFormerPaneOwnerReadsNothing(t *testing.T) {
	for _, sid := range []string{"s9", ""} {
		h, id, _ := readHost(t)
		h.s.publish(sample.Snapshot{At: night0, Sessions: []sample.Session{
			{Agent: "claude", Pane: "%2", PID: 900, Start: 9, SessionID: sid, Name: "newcomer"},
		}}, func(state.Doc) {})
		if res := readAs(t, h, 2, proto.ClientCLI, "", id); res.Err != messages.ErrNone.Error() || res.Text != "" {
			t.Fatalf("session %q in the old pane: %+v", sid, res)
		}
	}
}

func TestAMessageIsReadByItsOwn(t *testing.T) {
	h, id, text := readHost(t)
	h.heardBy("s1")
	for name, pid := range map[string]int{"its sender": 1, "the person": 77} {
		if res := readAs(t, h, pid, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
			t.Fatalf("%s: %+v", name, res)
		}
	}
	if !h.stored(t).ReadAt.IsZero() || len(h.heardBy("s1")) != 0 {
		t.Fatal("a read by another than the receiver counts as its read")
	}
	for range 2 {
		if res := readAs(t, h, 2, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
			t.Fatalf("its receiver: %+v", res)
		}
	}
	if at := h.stored(t).ReadAt; !at.Equal(night0) {
		t.Fatalf("read at %v", at)
	}
	want := []string{"[matchblox] mate read your message " + id + " (" + night0.Format("15:04") + ")"}
	if got := h.heardBy("s1"); !slices.Equal(got, want) { // told once
		t.Fatalf("the sender heard %q, want %q", got, want)
	}
}

// TestAReceiverReadsItsMessageAfterAClear: a cleared chat has a new session
// id. The message is still its own, also when the service restarted in
// between, and its sender's clear changes nothing.
func TestAReceiverReadsItsMessageAfterAClear(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		h, id, text := readHost(t)
		h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%2"}) // no chain names it
		h.publish(idleMate)
		if restarted {
			h.s.mu.Lock()
			h.s.Chains, h.s.messageMembers = nil, nil
			h.s.mu.Unlock()
		}
		cleared := []sample.Session{
			{Agent: "claude", Pane: "%1", SessionID: "s1-new", Name: "peer-send"},
			{Agent: "claude", Pane: "%2", SessionID: "s2-new", Name: "mate"},
		}
		h.s.publish(sample.Snapshot{At: night0, Sessions: cleared}, func(state.Doc) {})
		for _, pid := range []int{1, 2} {
			if res := readAs(t, h, pid, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
				t.Fatalf("restarted %v: pid %d after the clear: %+v", restarted, pid, res)
			}
		}
		if got := h.heardBy("s1-new"); !slices.ContainsFunc(got, func(l string) bool { return strings.Contains(l, "mate read your message") }) {
			t.Fatalf("the sender's new chat heard %q", got)
		}
	}
}

// TestMessagesArePrunedOnceAnHour: a message whose sessions are both gone
// goes with the next hour's prune, not each sample's, and none goes on a
// sample that missed the sessions.
func TestMessagesArePrunedOnceAnHour(t *testing.T) {
	h, _, _ := readHost(t)
	now := night0
	h.s.Now = func() time.Time { return now }
	left := func(snap sample.Snapshot) int {
		h.s.publish(snap, func(state.Doc) {})
		h.s.pruneRun.wait()
		return len(storedIDs(t, h.s))
	}
	h.publish(idleMate)
	h.s.pruneRun.wait()
	none := sample.Snapshot{At: night0}
	if n := left(none); n != 1 {
		t.Fatalf("%d messages within the hour", n)
	}
	now = now.Add(time.Hour)
	if n := left(sample.Snapshot{At: night0, Errors: []string{"tmux: no server"}}); n != 1 {
		t.Fatalf("%d messages after a sample that missed the sessions", n)
	}
	if n := left(none); n != 0 {
		t.Fatalf("%d messages after an hour", n)
	}
}

// TestAMessageStaysWithItsRecord: its sessions wait for recover.
func TestAMessageStaysWithItsRecord(t *testing.T) {
	s, one, two := rebootPair(t)
	two.Status, two.Busy = "busy", true
	publishOn(s, "100", one, two)
	if res := s.act(t.Context(), proto.Act{RecID: "message:%2", Confirm: "y", Text: "hi", From: "%1", FromKnown: true, FromPlaced: true}); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	s.pruneRun.wait()
	s.mu.Lock()
	s.prunedAt = time.Time{}
	s.mu.Unlock()
	loseServer(s)
	s.pruneRun.wait()
	if ids := storedIDs(t, s); len(ids) != 1 {
		t.Fatalf("stored %q", ids)
	}
}
