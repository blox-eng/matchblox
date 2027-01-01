package service

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/sample"
)

const leftText = "[from peer-send %1] hi"

// leftHost is a sendHost whose mate's prompt did not show the line "hi":
// the line is left there.
func leftHost(t *testing.T) *sendHost {
	t.Helper()
	h := newSendHost(t, idleMate)
	h.hidden["%2"] = true
	if res := h.send(t, "%2", "hi"); res.Err != "" || res.Note != "waits for mate: its prompt did not take the line yet. You hear when it goes." {
		t.Fatalf("%+v", res)
	}
	return h
}

// rests runs n rests of the host, each restLatch after the one before.
func (h *sendHost) rests(n int) {
	for i := 1; i <= n; i++ {
		h.s.deliverAtRest(night0.Add(time.Duration(i) * restLatch))
	}
}

func (h *sendHost) show(pane, prompt string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.screens[pane] = strings.Replace(idleScreen, "> \n", "> "+prompt+"\n", 1)
}

func (h *sendHost) senderHears(t *testing.T) []string {
	t.Helper()
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	return h.s.Chains.Take(chains.Member{SessionID: "s1"}).Texts()
}

// The pile of 2026-12-28: a line that did not show was cleared with a key
// that did nothing, and typed again at each rest. Now it is typed one time,
// is in no inbox, and no key clears it.
func TestALineThatNeverShowsIsTypedOnce(t *testing.T) {
	h := leftHost(t)
	h.rests(leftRests + 2)
	k := h.keys()
	if got := typedLine(k); !slices.Equal(got, []string{leftText}) {
		t.Fatalf("typed %q", got)
	}
	if keyCount(k, "C-u") != 0 || keyCount(k, "Enter") != 0 {
		t.Fatalf("ran %q", k)
	}
	if h.lineWaits("s2") {
		t.Fatal("the line is in the inbox too")
	}
	want := "mate may not have your line: its prompt did not take it. Read its answer, or send the line again."
	if got := h.senderHears(t); !slices.Equal(got, []string{want}) {
		t.Fatalf("the sender hears %q", got)
	}
}

// Enter never goes on words that a person added to the line.
func TestEnterNeverGoesOnAddedWords(t *testing.T) {
	for _, prompt := range []string{leftText + " please wait", "first " + leftText, "something else"} {
		h := leftHost(t)
		h.show("%2", prompt)
		h.rests(leftRests + 1)
		if k := h.keys(); keyCount(k, "Enter") != 0 || len(typedLine(k)) != 1 {
			t.Fatalf("%q: ran %q", prompt, k)
		}
	}
}

func TestALeftLineInThePromptIsSent(t *testing.T) {
	h := leftHost(t)
	h.rests(1) // the prompt is empty: nothing to press
	h.show("%2", leftText)
	h.rests(2)
	k := h.keys()
	if keyCount(k, "Enter") != 1 || len(typedLine(k)) != 1 {
		t.Fatalf("ran %q", k)
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "mate got your line") {
		t.Fatalf("the sender hears %q", got)
	}
	if h.s.hasLeft("%2") {
		t.Fatal("the line is still kept as left")
	}
}

// A long line wraps in the field: it is still the line.
func TestAWrappedLeftLineIsKnown(t *testing.T) {
	h := leftHost(t)
	h.mu.Lock()
	h.screens["%2"] = "⏺ Done.\n\n────────────────────\n> [from peer-send\n  %1] hi\n────────────────────\n  ? for shortcuts\n"
	h.mu.Unlock()
	h.rests(1)
	if k := h.keys(); keyCount(k, "Enter") != 1 {
		t.Fatalf("ran %q", k)
	}
}

func TestALineTheSessionTookIsDone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s2.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"user","message":{"content":"earlier"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := transcriptOf
	transcriptOf = func(*Service, sample.Session) string { return path }
	t.Cleanup(func() { transcriptOf = old })
	h := leftHost(t)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"user","message":{"content":"` + leftText + `"}}` + "\n")
	f.Close()
	h.rests(1)
	if k := h.keys(); keyCount(k, "Enter") != 0 || len(typedLine(k)) != 1 {
		t.Fatalf("ran %q", k)
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "mate got your line") {
		t.Fatalf("the sender hears %q", got)
	}
}

// A transcript that held the same words before the line was typed proves
// nothing.
func TestAnOlderMessageIsNotTheLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s2.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"user","message":{"content":"`+leftText+`"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := transcriptOf
	transcriptOf = func(*Service, sample.Session) string { return path }
	t.Cleanup(func() { transcriptOf = old })
	h := leftHost(t)
	h.rests(1)
	if !h.s.hasLeft("%2") {
		t.Fatal("an older message ended the left line")
	}
}

func TestNothingElseIsTypedBesideALeftLine(t *testing.T) {
	h := leftHost(t)
	h.hidden["%2"] = false
	res := h.send(t, "%2", "second")
	if want := "queued for mate: " + leftWait + ". It gets the line after its next turn."; res.Note != want {
		t.Fatalf("%+v", res)
	}
	h.rests(1)
	if got := typedLine(h.keys()); len(got) != 1 {
		t.Fatalf("typed %q", got)
	}
}

// The agent in the pane changed: the line was the old agent's.
func TestALeftLineGoesWithItsAgent(t *testing.T) {
	h := leftHost(t)
	h.pids = map[string]int{"%2": 4242}
	h.publish(idleMate)
	h.show("%2", leftText)
	h.rests(1)
	if k := h.keys(); keyCount(k, "Enter") != 0 {
		t.Fatalf("ran %q", k)
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "its agent ended before it took the line") {
		t.Fatalf("the sender hears %q", got)
	}
	if h.s.hasLeft("%2") {
		t.Fatal("the pane still holds a left line")
	}
}

// A line that waited in the inbox and did not show at its rest is left too,
// and never typed again.
func TestAQueuedLineThatDoesNotShowIsLeft(t *testing.T) {
	codex := sample.Session{Agent: "codex", Status: "busy", Busy: true}
	h := newSendHost(t, codex)
	h.send(t, "%2", "hi")
	codex.Status, codex.Busy = "idle", false
	h.publish(codex)
	h.hidden["%2"] = true
	h.s.deliverAtRest(night0)
	h.rests(leftRests + 1)
	k := h.keys()
	if len(typedLine(k)) != 1 || keyCount(k, "C-u") != 0 || keyCount(k, "Enter") != 0 || h.lineWaits("s2") {
		t.Fatalf("ran %q", k)
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "may not have your line") {
		t.Fatalf("the sender hears %q", got)
	}
}

// peerRows are the rows of the host's peer log.
func (h *sendHost) peerRows(t *testing.T) []peerRecord {
	t.Helper()
	f, err := os.Open(h.s.PeerLog)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []peerRecord
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var r peerRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("%s: %v", sc.Text(), err)
		}
		rows = append(rows, r)
	}
	return rows
}

// A send that is refused wrote no row: nobody could see why a session's
// line did not go.
func TestARefusedSendIsLogged(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.s.PeerLog = filepath.Join(t.TempDir(), "peers.jsonl")
	res := h.send(t, "%3", "hi") // stranger is in no chain
	if res.Err == "" {
		t.Fatalf("%+v", res)
	}
	rows := h.peerRows(t)
	if len(rows) != 1 || rows[0].Result != "refused" || rows[0].Why != res.Err || rows[0].To != "stranger" || rows[0].From != "peer-send" {
		t.Fatalf("%+v", rows)
	}
}

// The log says what happened to a line that is left, and how it ended.
func TestALogRowSaysWhatHappened(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.s.PeerLog = filepath.Join(t.TempDir(), "peers.jsonl")
	h.hidden["%2"] = true
	h.send(t, "%2", "hi")
	h.rests(leftRests + 1)
	rows := h.peerRows(t)
	if len(rows) != 2 || rows[0].Via != "typed" || rows[0].Result != "left in the prompt" ||
		rows[1].Result != "not sent" || rows[1].Why != "its prompt did not take it" {
		t.Fatalf("%+v", rows)
	}
}

// The Enter of a left line is a send: a session that is parked, a pane in
// copy mode and a person who types hold it, as they hold a typed line.
func TestALeftLineWaitsLikeATypedLine(t *testing.T) {
	for name, hold := range map[string]func(h *sendHost){
		"copy mode": func(h *sendHost) { h.mu.Lock(); h.inMode["%2"] = "1"; h.mu.Unlock() },
		"a person types": func(h *sendHost) {
			h.mu.Lock()
			h.clients = fmt.Sprintf("%d %%2\n", night0.Add(restLatch).Unix())
			h.mu.Unlock()
		},
	} {
		h := leftHost(t)
		h.show("%2", leftText)
		hold(h)
		h.rests(1)
		if k := h.keys(); keyCount(k, "Enter") != 0 {
			t.Fatalf("%s: ran %q", name, k)
		}
		if !h.s.hasLeft("%2") {
			t.Fatalf("%s: the line is no longer kept", name)
		}
	}
}

// A sender that left the chain since it sent the line has no reach any
// more: the line in the prompt gets no Enter.
func TestALeftLineOfASenderOutOfReachIsNotSent(t *testing.T) {
	h := leftHost(t)
	h.show("%2", leftText)
	h.s.mu.Lock()
	h.s.ChainsSend = "off"
	h.s.mu.Unlock()
	h.rests(1)
	if k := h.keys(); keyCount(k, "Enter") != 0 {
		t.Fatalf("ran %q", k)
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "may not have your line") {
		t.Fatalf("the sender hears %q", got)
	}
}

// The stoker's command is drawn a moment after its keys: the guard of its
// Enter waits for it. On 2026-12-29 one that looked a single time left
// "/compact" in the field.
func TestTheEnterWaitsForItsText(t *testing.T) {
	h := newSendHost(t, idleMate)
	reads := 0
	h.s.Capture = func([]string) map[string]string {
		reads++
		if reads < 3 {
			return map[string]string{"%2": idleScreen}
		}
		return map[string]string{"%2": strings.Replace(idleScreen, "> \n", "> /compact keep the plan\n", 1)}
	}
	if err := h.s.stokable("%2", "/compact"); err != nil {
		t.Fatalf("after %d reads: %v", reads, err)
	}
	h.s.Capture = func([]string) map[string]string { return map[string]string{"%2": idleScreen} }
	if err := h.s.stokable("%2", "/compact"); err == nil || !strings.Contains(err.Error(), "does not show /compact") {
		t.Fatalf("a field that never shows it: %v", err)
	}
}

// A pane or a name that a caller made up cannot add a line to the log.
func TestALogLineIsOneLine(t *testing.T) {
	if got := logWord("%9\nmatchblox: peer send sent\x1b[2J"); strings.ContainsAny(got, "\n\x1b") {
		t.Fatalf("%q", got)
	}
	if got := logWord(strings.Repeat("a", 500)); len([]rune(got)) != 201 {
		t.Fatalf("%d characters", len([]rune(got)))
	}
}

// deafTo makes pane take a key without its effect on the screen.
func (h *sendHost) deafTo(pane, key string) {
	run := h.s.Actions.Run
	h.s.Actions.Run = func(argv []string) error {
		if argv[len(argv)-1] == key && argv[slices.Index(argv, "-t")+1] == pane {
			h.mu.Lock()
			h.ran = append(h.ran, argv)
			h.mu.Unlock()
			return nil
		}
		return run(argv)
	}
}

// Review, 2026-12-30: when a left line ended with its note, the pane opened
// again and each queued line was typed into the same prompt: a pile.
func TestLinesBehindALeftLineStayInTheInbox(t *testing.T) {
	h := leftHost(t)
	h.send(t, "%2", "two")
	h.send(t, "%2", "three")
	h.rests(12)
	if got := typedLine(h.keys()); !slices.Equal(got, []string{leftText}) {
		t.Fatalf("typed %q", got)
	}
	if !h.lineWaits("s2") {
		t.Fatal("the lines behind it left the inbox")
	}
	if got := h.senderHears(t); len(got) != 1 {
		t.Fatalf("the sender hears %q", got)
	}
}

// The pane takes lines again once a turn ran there: the prompt was sent.
func TestAPaneOpensAgainAfterATurn(t *testing.T) {
	h := leftHost(t)
	h.send(t, "%2", "two")
	h.rests(leftRests + 1)
	h.publish(busyMate)
	h.rests(1)
	h.hidden["%2"] = false
	h.publish(idleMate)
	h.s.deliverAtRest(night0.Add(time.Hour))
	if got := typedLine(h.keys()); len(got) != 2 || got[1] != "[from peer-send %1] two" {
		t.Fatalf("typed %q", got)
	}
}

// An agent that drops the Enter keeps the line in its input: the sender
// must not read "sent".
func TestADroppedEnterIsALeftLine(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.deafTo("%2", "Enter")
	res := h.send(t, "%2", "hi")
	if res.Note != "waits for mate: its prompt did not take the line yet. You hear when it goes." || !h.s.hasLeft("%2") {
		t.Fatalf("%+v, left %v", res, h.s.hasLeft("%2"))
	}
	if got := typedLine(h.keys()); len(got) != 1 {
		t.Fatalf("typed %q", got)
	}
}

func transcriptAt(t *testing.T, first string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s2.jsonl")
	if err := os.WriteFile(path, []byte(first), 0o600); err != nil {
		t.Fatal(err)
	}
	old := transcriptOf
	transcriptOf = func(*Service, sample.Session) string { return path }
	t.Cleanup(func() { transcriptOf = old })
	return path
}

func addRecord(t *testing.T, path, record string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(record + "\n"); err != nil {
		t.Fatal(err)
	}
}

// A transcript writes an arrow as it is, and a JSON encoder of Go does not.
func TestATakenLineWithAnArrowIsDone(t *testing.T) {
	path := transcriptAt(t, "")
	h := newSendHost(t, idleMate)
	h.hidden["%2"] = true
	h.send(t, "%2", "run a -> b & tell me")
	addRecord(t, path, `{"type":"user","message":{"content":[{"type":"text","text":"[from peer-send %1] run a -> b & tell me"}]}}`)
	h.rests(1)
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "mate got your line") {
		t.Fatalf("the sender hears %q", got)
	}
}

// A record that only quotes the line, or a longer line that starts the
// same, is not the line.
func TestAQuoteOfTheLineIsNotATake(t *testing.T) {
	path := transcriptAt(t, "")
	h := leftHost(t)
	addRecord(t, path, `{"type":"user","message":{"content":[{"type":"tool_result","content":"grep: `+leftText+` in notes.md"}]}}`)
	addRecord(t, path, `{"type":"user","message":{"content":"`+leftText+` there"}}`)
	addRecord(t, path, `not json`)
	h.rests(1)
	if !h.s.hasLeft("%2") {
		t.Fatal("a quote ended the left line")
	}
}

// A send that is refused before it reaches a pane leaves a row too.
func TestARefusalToAWaitingMatchIsLogged(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.s.PeerLog = filepath.Join(t.TempDir(), "peers.jsonl")
	res := h.send(t, "sid:nope", "hi")
	if res.Err == "" {
		t.Fatalf("%+v", res)
	}
	if rows := h.peerRows(t); len(rows) != 1 || rows[0].Result != "refused" || rows[0].Why != res.Err {
		t.Fatalf("%+v", rows)
	}
}

// A guard over a person's own words fails for good: it does not wait.
func TestAGuardOverOtherWordsRefusesAtOnce(t *testing.T) {
	h := newSendHost(t, idleMate)
	old := peerShowWait
	peerShowWait = 5 * time.Second
	t.Cleanup(func() { peerShowWait = old })
	h.show("%2", "my own words")
	start := time.Now()
	if err := h.s.stokable("%2", "/compact"); err == nil {
		t.Fatal("the guard passed")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("the refusal took %s", d)
	}
}

// at runs one rest of the host at night0 + d.
func (h *sendHost) at(d time.Duration) { h.s.deliverAtRest(night0.Add(d)) }

// Review round 2: a pane that closed after a line the agent would not send
// stayed closed for good on a session at rest, though its prompt was empty
// again.
func TestAClosedPaneOpensOnAnEmptyPrompt(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.deafTo("%2", "Enter")
	h.send(t, "%2", "hi") // the line shows, and stays
	h.send(t, "%2", "two")
	h.publishAt(idleMate, night0.Add(restLatch+time.Second)) // a sample from after the Enter
	h.rests(leftRests + 1)
	if got := typedLine(h.keys()); len(got) != 1 {
		t.Fatalf("typed %q beside the line", got)
	}
	if k := h.keys(); keyCount(k, "Enter") != 1+leftRests {
		t.Fatalf("the Enter went %d times", keyCount(k, "Enter"))
	}
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "may not have your line") {
		t.Fatalf("the sender hears %q", got)
	}
	h.mu.Lock()
	h.screens["%2"] = idleScreen // the person sent or cleared it
	h.mu.Unlock()
	h.publishAt(idleMate, night0.Add(time.Hour))
	h.at(time.Hour)
	h.at(2 * time.Hour)
	if got := typedLine(h.keys()); len(got) != 2 || got[1] != "[from peer-send %1] two" {
		t.Fatalf("typed %q", got)
	}
}

// A record that is no turn, such as a title, opens no pane.
func TestATitleRecordDoesNotOpenAPane(t *testing.T) {
	path := transcriptAt(t, "")
	h := leftHost(t) // the line never showed: an empty field proves nothing
	h.send(t, "%2", "two")
	h.rests(leftRests + 1)
	addRecord(t, path, `{"type":"custom-title","customTitle":"notes"}`)
	h.publishAt(idleMate, night0.Add(time.Hour))
	h.at(time.Hour)
	h.at(2 * time.Hour)
	if got := typedLine(h.keys()); len(got) != 1 {
		t.Fatalf("typed %q", got)
	}
}

// A session with no transcript that takes the line a moment late, and then
// works, took it: its sender is not told to send it again.
func TestALineTakenLateWithNoTranscriptIsNotSentAgain(t *testing.T) {
	h := newSendHost(t, idleMate)
	h.deafTo("%2", "Enter")
	h.send(t, "%2", "hi")
	h.mu.Lock()
	h.screens["%2"] = idleScreen
	h.mu.Unlock()
	h.publish(busyMate)
	h.rests(1)
	h.publishAt(idleMate, night0.Add(time.Hour))
	h.at(time.Hour)
	if got := h.senderHears(t); len(got) != 1 || !strings.Contains(got[0], "mate got your line") {
		t.Fatalf("the sender hears %q", got)
	}
	if h.s.hasLeft("%2") {
		t.Fatal("the pane is still closed")
	}
}

// A person cleared the line and sent their own words: the transcript is
// there to say that the session never took the line.
func TestAClearedLineWithATranscriptIsNotSent(t *testing.T) {
	path := transcriptAt(t, "")
	h := newSendHost(t, idleMate)
	h.deafTo("%2", "Enter")
	h.send(t, "%2", "hi")
	h.mu.Lock()
	h.screens["%2"] = idleScreen
	h.mu.Unlock()
	addRecord(t, path, `{"type":"user","message":{"content":"my own question"}}`)
	h.publish(busyMate)
	h.rests(1)
	h.publishAt(idleMate, night0.Add(time.Hour))
	h.at(time.Hour)
	for _, line := range h.senderHears(t) {
		if strings.Contains(line, "got your line") {
			t.Fatalf("sent for a line the transcript does not hold: %q", line)
		}
	}
}

// A queued line that is left has one row for its typing, and none that
// says "cleared".
func TestAQueuedLeftLineHasOneTypedRow(t *testing.T) {
	codex := sample.Session{Agent: "codex", Status: "busy", Busy: true}
	h := newSendHost(t, codex)
	h.s.PeerLog = filepath.Join(t.TempDir(), "peers.jsonl")
	h.send(t, "%2", "hi")
	codex.Status, codex.Busy = "idle", false
	h.publish(codex)
	h.hidden["%2"] = true
	h.s.deliverAtRest(night0)
	var got []string
	for _, r := range h.peerRows(t) {
		got = append(got, r.Via+"/"+r.Result)
	}
	if !slices.Equal(got, []string{"inbox/queued", "typed at rest/left in the prompt"}) {
		t.Fatalf("%q", got)
	}
}

// The transcript is read from where the last read ended, not from the
// start each time.
func TestATailIsReadOnce(t *testing.T) {
	path := transcriptAt(t, "")
	h := leftHost(t)
	addRecord(t, path, `{"type":"assistant","message":{"content":"working"}}`)
	h.rests(1)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	size := h.s.left["%2"].size
	h.s.mu.Unlock()
	if size != fi.Size() {
		t.Fatalf("the next read starts at %d of %d", size, fi.Size())
	}
}
