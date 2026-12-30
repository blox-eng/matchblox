package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// readHost is a sendHost with one long message from peer-send in %1 to mate
// in %2, and the callers by pid: 201 to 204 below the agents of %1 to %4, 77
// in the person's terminal, 88 in no pane and no terminal.
func readHost(t *testing.T) (h *sendHost, id, text string) {
	t.Helper()
	h = newSendHost(t, idleMate)
	h.pids = map[string]int{"%1": 101, "%2": 102, "%3": 103, "%4": 104}
	h.publish(idleMate)
	h.s.procs = procTree(t, "5 1 5 tmux: server",
		"11 5 11 zsh", "101 11 11 claude", "201 101 11 matchblox",
		"12 5 12 zsh", "102 12 12 claude", "202 102 12 matchblox",
		"13 5 13 zsh", "103 13 13 claude", "203 103 13 matchblox",
		"14 5 14 zsh", "104 14 14 claude", "204 104 14 matchblox",
		"60 1 60 sshd", "70 60 70 zsh", "77 70 70 matchblox", "88 1 88 matchblox")
	text = strings.Repeat("a line of it\n", 50)
	if res := h.send(t, "%2", text); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	h.s.PeerPane = func(pid int) string { return map[int]string{201: "%1", 202: "%2", 203: "%3", 204: "%4"}[pid] }
	h.s.TTYPane = func(pid int) (string, bool) { return "", pid == 77 }
	return h, h.stored(t).ID, text
}

// procTree is a /proc with a process for each row: its pid, its parent, its
// session's leader and its command line.
func procTree(t *testing.T, rows ...string) procfs.FS {
	t.Helper()
	root := t.TempDir()
	for _, row := range rows {
		f := strings.SplitN(row, " ", 4)
		argv := strings.Fields(f[3])
		dir := filepath.Join(root, f[0])
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]string{
			"stat":    f[0] + " (" + argv[0] + ") S " + f[1] + " " + f[2] + " " + f[2] + " 34816 0 0 0 0 0 0 0 0 0 0 20 0 1 0 1 0 0\n",
			"cmdline": strings.Join(argv, "\x00") + "\x00",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return procfs.FS{Root: root}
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
		"another session":                   {203, proto.ClientCLI, ""},
		"one that claims the receiver's":    {203, proto.ClientCLI, "%2"},
		"one that says it is a console":     {203, proto.ClientConsole, ""},
		"a chain mate":                      {204, proto.ClientCLI, "%1"},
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
			{Agent: "claude", Pane: "%2", PID: 900, Start: 1, SessionID: sid, Name: "newcomer"},
		}}, func(state.Doc) {})
		h.s.procs = procTree(t, "12 1 12 zsh", "900 12 12 claude", "202 900 12 matchblox")
		if res := readAs(t, h, 202, proto.ClientCLI, "", id); res.Err != messages.ErrNone.Error() || res.Text != "" {
			t.Fatalf("session %q in the old pane: %+v", sid, res)
		}
	}
}

// TestAnAgentTheSampleMissedReadsNothing: an agent that started since the
// last sample is not the person, nor the agent that sample saw in its pane.
func TestAnAgentTheSampleMissedReadsNothing(t *testing.T) {
	const read = 301
	for name, c := range map[string]struct {
		pane string
		tree []string
	}{
		"in a pane no sample listed": {"%9", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 claude", "301 300 9 matchblox"}},
		"its script runs in node":    {"%9", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 node /opt/bin/codex", "301 300 9 matchblox"}},
		"a print run":                {"%9", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 node /opt/cursor-agent -p hi", "301 300 9 matchblox"}},
		"a daemon":                   {"%9", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 codex app-server", "301 300 9 matchblox"}},
		"in a plain terminal":        {"", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 claude", "301 300 9 matchblox"}},
		"it left the agent's tree":   {"", []string{"5 1 5 tmux", "9 5 9 zsh", "300 9 9 claude", "301 1 9 matchblox"}},
		"its agent left a terminal":  {"", []string{"300 1 300 bash", "301 300 300 matchblox"}},
		"and systemd took it over":   {"", []string{"8 1 8 systemd", "300 8 300 bash", "301 300 300 matchblox"}},
		"its parent cannot be read":  {"%9", []string{"5 1 5 tmux", "9 5 9 zsh", "301 300 301 matchblox"}},
		"it cannot be read":          {"%9", nil},
		"in the receiver's pane":     {"%2", []string{"5 1 5 tmux", "12 5 12 zsh", "300 12 12 claude", "301 300 12 matchblox"}},
		"there, out of its tree":     {"%2", []string{"5 1 5 tmux", "12 5 12 zsh", "300 12 12 claude", "301 1 12 matchblox"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, id, _ := readHost(t)
			h.s.PeerPane = func(int) string { return c.pane }
			h.s.TTYPane = func(int) (string, bool) { return "", true }
			h.s.procs = procTree(t, c.tree...)
			for _, client := range []string{proto.ClientCLI, proto.ClientConsole} {
				if res := readAs(t, h, read, client, "", id); res.Err != messages.ErrNone.Error() || res.Text != "" {
					t.Errorf("as %s: read %d characters, error %q", client, len(res.Text), res.Err)
				}
			}
		})
	}
	for name, tree := range map[string][]string{
		"a shell pane":        {"5 1 5 tmux", "9 5 9 zsh", "301 9 9 matchblox"},
		"a terminal's window": {"8 1 8 systemd", "50 8 50 kitty", "9 50 9 zsh", "301 9 9 matchblox"},
		"ssh with a command":  {"50 1 50 sshd", "301 50 301 matchblox"},
		"a job of a script":   {"5 1 5 tmux", "9 5 9 zsh", "300 9 300 make", "301 300 300 matchblox"},
	} {
		h, id, text := readHost(t)
		h.s.PeerPane = func(int) string { return "" }
		h.s.TTYPane = func(int) (string, bool) { return "", true }
		h.s.procs = procTree(t, tree...)
		for _, client := range []string{proto.ClientCLI, proto.ClientConsole} {
			if res := readAs(t, h, read, client, "", id); res.Err != "" || res.Text != text {
				t.Errorf("the person in %s, as %s: %+v", name, client, res)
			}
		}
	}
}

// TestAMessageOutlivesASwitch: no chain names the session. Its waiting line
// and its stored messages are its next agent's, also when the service
// restarts before that one shows.
func TestAMessageOutlivesASwitch(t *testing.T) {
	for _, waits := range []bool{true, false} {
		for _, restarted := range []bool{false, true} {
			s, _ := switchTest(t)
			clock := night0
			s.Now = func() time.Time { return clock }
			s.ChainsPath = filepath.Join(t.TempDir(), "chains.json")
			s.publish(lifeSnap(false), func(state.Doc) {})
			from, to := lifeSnap(false).Sessions[2], lifeSnap(false).Sessions[0]
			m, err := s.storeMessage(from, to, "the whole text", night0)
			if err != nil {
				t.Fatal(err)
			}
			if waits {
				if err := s.postMessage("", to, chains.Item{At: night0, Text: "[from cx %3] hi", From: memberOf(from), Owner: "acme", ID: m.ID}); err != nil {
					t.Fatal(err)
				}
			}
			if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
				t.Fatal(res.Err)
			}
			if restarted {
				s.mu.Lock()
				s.Chains, s.messageMembers = nil, nil
				s.mu.Unlock()
			}
			clock = clock.Add(time.Second)
			switchSample(s, nil) // the pane starts the new agent
			codex := sample.Session{Agent: "codex", PID: 201, Start: 1, Pane: "%1", Cwd: "/work/app", Name: "work", Status: "idle"}
			switchSample(s, &codex) // no id read yet
			codex.SessionID = "c1"
			switchSample(s, &codex)
			s.PeerPane = func(int) string { return "%1" }
			s.procs = procTree(t, "11 1 11 zsh", "201 11 11 codex", "301 201 11 matchblox")
			if res := actOver(t, s, 301, proto.ClientCLI, proto.Act{RecID: proto.ReadPrefix + m.ID}); res.Err != "" || res.Text != "the whole text" {
				t.Errorf("waits %v, restarted %v: the new agent read %+v", waits, restarted, res)
			}
			s.mu.Lock()
			st := s.chainsLocked()
			if got := st.HasLine(memberOf(codex)); got != waits {
				t.Errorf("waits %v, restarted %v: a line waits for the new agent: %v", waits, restarted, got)
			}
			if len(st.Moves) != 0 {
				t.Errorf("waits %v, restarted %v: moves = %+v after the new agent showed", waits, restarted, st.Moves)
			}
			s.mu.Unlock()
		}
	}
}

// TestAReusedPaneTakesNoPlace: a session that shows in a switched one's pane
// takes its chain, its waiting line and its messages only when the switch can
// have started it: in its time, and on its tmux server.
func TestAReusedPaneTakesNoPlace(t *testing.T) {
	for name, c := range map[string]struct {
		shows   time.Duration // after the switch
		started time.Duration // the same, 0: not known
		server  string
		takes   bool
	}{
		"in time":                              {shows: time.Minute, server: "100", takes: true},
		"in time, by its start":                {shows: time.Minute, started: time.Second, server: "100", takes: true},
		"started in time, seen late":           {shows: time.Hour, started: time.Second, server: "100", takes: true},
		"late":                                 {shows: moveLandsIn + time.Second, server: "100"},
		"late, by its start":                   {shows: time.Hour, started: 30 * time.Minute, server: "100"},
		"started before the switch":            {shows: time.Second, started: -time.Minute, server: "100"},
		"on another server":                    {shows: time.Second, server: "200"},
		"on another server, by its start also": {shows: time.Second, started: time.Millisecond, server: "200"},
	} {
		for _, chained := range []bool{true, false} {
			s, _ := switchTest(t)
			clock := night0
			s.Now = func() time.Time { return clock }
			s.ChainsPath = filepath.Join(t.TempDir(), "chains.json")
			publish := func(server string, work sample.Session) {
				snap := lifeSnap(false)
				snap.Sessions = append(slices.Clone(snap.Sessions[1:]), work)
				for i := range snap.Panes {
					snap.Panes[i].Socket, snap.Panes[i].Server, snap.Panes[i].ServerStart = "/tmp/sock", server, "1"+server
				}
				s.publish(snap, func(state.Doc) {})
			}
			from, to := lifeSnap(false).Sessions[2], lifeSnap(false).Sessions[0]
			publish("100", to)
			if chained {
				if res := chainFrom(t, s, "%1", proto.ChainPrefix+"%3"); res.Err != "" {
					t.Fatalf("%+v", res)
				}
			}
			m, err := s.storeMessage(from, to, "the whole text", night0)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.postMessage("", to, chains.Item{At: night0, Text: "[from cx %3] hi", From: memberOf(from), Owner: "acme", ID: m.ID}); err != nil {
				t.Fatal(err)
			}
			if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
				t.Fatal(res.Err)
			}
			chainInbox(s, from)
			clock = night0.Add(c.shows)
			codex := sample.Session{Agent: "codex", PID: 201, Start: 1, Pane: "%1", Cwd: "/work/app", SessionID: "c1", Name: "work", Status: "idle"}
			if c.started != 0 {
				codex.Started = night0.Add(c.started)
			}
			publish(c.server, codex)
			publish(c.server, codex)

			s.mu.Lock()
			st := s.chainsLocked()
			lines, teams, moves := st.HasLine(memberOf(codex)), len(st.TeamsOf(memberOf(codex))), len(st.Moves)
			s.mu.Unlock()
			if lines != c.takes || teams != 0 != (c.takes && chained) || moves != 0 {
				t.Errorf("%s, chained %v: a line waits for it: %v, its chains: %d, moves: %d", name, chained, lines, teams, moves)
			}
			s.PeerPane = func(int) string { return "%1" }
			s.procs = procTree(t, "5 1 5 tmux", "11 5 11 zsh", "201 11 11 codex", "301 201 11 matchblox")
			if res := actOver(t, s, 301, proto.ClientCLI, proto.Act{RecID: proto.ReadPrefix + m.ID}); (res.Text != "") != c.takes {
				t.Errorf("%s, chained %v: it read %+v", name, chained, res)
			}
			heard := slices.ContainsFunc(chainInbox(s, from), func(l string) bool { return strings.Contains(l, "did not get your line") })
			if heard == c.takes {
				t.Errorf("%s, chained %v: the sender heard of a lost line: %v", name, chained, heard)
			}
		}
	}
}

// TestASwitchWithNoNewAgentLeavesItsMessages: the switch started none, so an
// agent that shows in the pane later is not the receiver.
func TestASwitchWithNoNewAgentLeavesItsMessages(t *testing.T) {
	s, _ := switchTest(t)
	clock := night0
	s.Now = func() time.Time { return clock }
	s.ChainsPath = filepath.Join(t.TempDir(), "chains.json")
	s.publish(lifeSnap(false), func(state.Doc) {})
	m, err := s.storeMessage(lifeSnap(false).Sessions[2], lifeSnap(false).Sessions[0], "the whole text", night0)
	if err != nil {
		t.Fatal(err)
	}
	if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	clock = clock.Add(moveLandsIn + time.Second)
	switchSample(s, nil)
	codex := sample.Session{Agent: "codex", PID: 201, Start: 1, Pane: "%1", Cwd: "/work/app", SessionID: "c1", Name: "work", Status: "idle"}
	switchSample(s, &codex)
	s.PeerPane = func(int) string { return "%1" }
	s.procs = procTree(t, "11 1 11 zsh", "201 11 11 codex", "301 201 11 matchblox")
	if res := actOver(t, s, 301, proto.ClientCLI, proto.Act{RecID: proto.ReadPrefix + m.ID}); res.Err != messages.ErrNone.Error() {
		t.Fatalf("%+v", res)
	}
}

func TestAMessageIsReadByItsOwn(t *testing.T) {
	h, id, text := readHost(t)
	h.heardBy("s1")
	for name, pid := range map[string]int{"its sender": 201, "the person": 77} {
		if res := readAs(t, h, pid, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
			t.Fatalf("%s: %+v", name, res)
		}
	}
	if !h.stored(t).ReadAt.IsZero() || len(h.heardBy("s1")) != 0 {
		t.Fatal("a read by another than the receiver counts as its read")
	}
	for range 2 {
		if res := readAs(t, h, 202, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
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
			{Agent: "claude", Pane: "%1", PID: 101, Start: 1, SessionID: "s1-new", Name: "peer-send"},
			{Agent: "claude", Pane: "%2", PID: 102, Start: 1, SessionID: "s2-new", Name: "mate"},
		}
		h.s.publish(sample.Snapshot{At: night0, Sessions: cleared}, func(state.Doc) {})
		for _, pid := range []int{201, 202} {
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

// TestASampleWaitsForNoMessageFile: a clear while the files are busy, as in
// the hourly prune, holds up no sample. The receiver still reads its message
// at once by its new id, and another session does not.
func TestASampleWaitsForNoMessageFile(t *testing.T) {
	h, id, text := readHost(t)
	h.s.messageFiles.Lock()
	unlock := sync.OnceFunc(h.s.messageFiles.Unlock)
	defer unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.s.publish(sample.Snapshot{At: night0, Sessions: []sample.Session{
			{Agent: "claude", Pane: "%1", PID: 101, Start: 1, SessionID: "s1", Name: "peer-send"},
			{Agent: "claude", Pane: "%2", PID: 102, Start: 1, SessionID: "s2-new", Name: "mate"},
			{Agent: "claude", Pane: "%3", PID: 103, Start: 1, SessionID: "s3", Name: "stranger"},
		}}, func(state.Doc) {})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		unlock()
		<-done
		t.Fatal("the sample waited for the message files")
	}
	unlock()
	if res := readAs(t, h, 203, proto.ClientCLI, "", id); res.Err != messages.ErrNone.Error() {
		t.Fatalf("a stranger: %+v", res)
	}
	if res := readAs(t, h, 202, proto.ClientCLI, "", id); res.Err != "" || res.Text != text {
		t.Fatalf("the receiver, by its new id: %+v", res)
	}
}

// TestAPruneSeesAClear: a message of a session that cleared just before the
// hourly prune is not one of a session that is gone.
func TestAPruneSeesAClear(t *testing.T) {
	h, _, _ := readHost(t)
	h.s.mu.Lock()
	h.s.prunedAt = time.Time{}
	h.s.mu.Unlock()
	h.s.publish(sample.Snapshot{At: night0, Sessions: []sample.Session{ // the sender is gone
		{Agent: "claude", Pane: "%2", PID: 102, Start: 1, SessionID: "s2-new", Name: "mate"},
	}}, func(state.Doc) {})
	h.s.pruneRun.wait()
	if n := len(storedIDs(t, h.s)); n != 1 {
		t.Fatalf("%d messages after the prune", n)
	}
}

// TestAMessageStoredDuringAReadOfTheMembers: the folder is listed before the
// message is there. Its sessions are still known, so a clear renames them.
func TestAMessageStoredDuringAReadOfTheMembers(t *testing.T) {
	h, _, _ := readHost(t)
	h.s.pruneRun.wait()                                     // it would wait at the pipe for good
	pipe := filepath.Join(h.s.Messages.Dir, "maaaaaa.json") // the read of it waits for a writer
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	h.s.messageMembers = nil
	h.s.mu.Unlock()
	read := make(chan struct{})
	go func() {
		defer close(read)
		h.s.readMessageMembers()
	}()
	w, err := os.OpenFile(pipe, os.O_WRONLY, 0) // returns once the read is at the pipe
	if err != nil {
		t.Fatal(err)
	}
	from, to := sample.Session{Pane: "%3", SessionID: "s3"}, sample.Session{Pane: "%4", SessionID: "s4"}
	stored := make(chan error, 1)
	go func() {
		_, err := h.s.storeMessage(from, to, "hi", night0)
		stored <- err
	}()
	time.Sleep(100 * time.Millisecond) // the store ends now, or waits for the read
	w.Close()
	<-read
	if err := <-stored; err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	if !h.s.messageMembers[memberOf(from)] || !h.s.messageMembers[memberOf(to)] {
		t.Fatalf("the sessions are not among %v", h.s.messageMembers)
	}
}
