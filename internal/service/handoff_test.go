package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/state"
)

// handoffRig is destinationsTest's rig with Codex signed in, every change
// of a hand off's record kept in order, and each step a pane runs kept
// too. With hold, a step waits in the pane until the test lets it go.
type handoffRig struct {
	s                 *Service
	home, work, spare string
	// desk is the link of the desk that relays the phone's acts.
	desk *client

	mu   sync.Mutex
	seen []proto.HandoffRecord
	ran  [][]string
	// entered gets a word when a step reaches the pane; hold, when not
	// nil, keeps it there until it is closed.
	entered chan struct{}
	hold    chan struct{}
}

func handoffTest(t *testing.T) *handoffRig {
	t.Helper()
	r := &handoffRig{entered: make(chan struct{}, 8), desk: &client{relay: true}}
	r.s, r.home, r.work, r.spare = destinationsTest(t)
	r.s.join(r.desk)
	writeTest(t, accounts.LoginFile(r.home, "codex", ""), `{"auth_mode":"apikey","OPENAI_API_KEY":"demo-key"}`)
	r.s.publish(moveSnap(), func(state.Doc) {})
	r.s.handoffSeen = func(h proto.HandoffRecord) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.seen = append(r.seen, h)
	}
	inner := r.s.Actions.Run
	r.s.Actions.Run = func(argv []string) error {
		r.mu.Lock()
		r.ran = append(r.ran, argv)
		hold := r.hold
		r.mu.Unlock()
		r.entered <- struct{}{}
		if hold != nil {
			<-hold
		}
		return inner(argv)
	}
	return r
}

// holdPane makes the next steps wait in the pane until the returned func
// runs, which the test's end does too.
func (r *handoffRig) holdPane(t *testing.T) (release func()) {
	t.Helper()
	hold := make(chan struct{})
	r.mu.Lock()
	r.hold = hold
	r.mu.Unlock()
	release = sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	return release
}

// handOff sends the desk's chat-handoff for the session in pane, in the
// name of the phone pocketDevice.
func (r *handoffRig) handOff(t *testing.T, pane, text string) proto.Result {
	t.Helper()
	x, ok := r.s.sessionAt(pane)
	if !ok {
		t.Fatalf("no session in %s", pane)
	}
	return r.s.chatAct(t.Context(), r.desk, "", proto.Act{
		ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Person: true, Confirm: "y", Text: text, Which: pocketDevice,
	})
}

// begins is handOff for a test that holds the pane: the answer must come
// while the pane's step waits.
func (r *handoffRig) begins(t *testing.T, pane, text string) string {
	t.Helper()
	answer := make(chan proto.Result, 1)
	go func() { answer <- r.handOff(t, pane, text) }()
	return started(t, within(t, answer, "answer before the switch is over"))
}

// started is the id in the answer of a hand off that began.
func started(t *testing.T, res proto.Result) string {
	t.Helper()
	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(res.Body, &body); err != nil || res.Err != "" || !proto.IsPhoneID(body.ID) {
		t.Fatalf("the hand off did not begin: err %q, body %s, %v", res.Err, res.Body, err)
	}
	return body.ID
}

// ended waits until the switch of pane's hand off returned.
func (r *handoffRig) ended(t *testing.T, pane string) {
	t.Helper()
	r.s.mu.Lock()
	run := r.s.handoffs[pane]
	r.s.mu.Unlock()
	if run == nil {
		t.Fatalf("no hand off of %s", pane)
	}
	select {
	case <-run.done:
	case <-time.After(waitLimit):
		stuck(t, "the hand off of %s did not end in %v", pane, waitLimit)
	}
}

// records are the hand offs in the doc now.
func (r *handoffRig) records() []proto.HandoffRecord {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return slices.Clone(r.s.cur.Handoffs)
}

// steps are the steps the record id showed, in order, each once.
func (r *handoffRig) steps(t *testing.T, id, kind string) []int {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []int
	for _, h := range r.seen {
		if h.ID != id || h.Kind != kind || h.Pane != "%1" {
			t.Fatalf("a change under another id, kind or pane: %+v, want %s %s", h, id, kind)
		}
		if len(out) == 0 || out[len(out)-1] != h.Step {
			out = append(out, h.Step)
		}
	}
	return out
}

func (r *handoffRig) launches() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ran)
}

// untouched fails unless no record was made, no step ran and the session
// in %1 is the process it was.
func (r *handoffRig) untouched(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	seen := len(r.seen)
	r.mu.Unlock()
	if got := r.records(); len(got) != 0 || seen != 0 {
		t.Errorf("a record was made: %+v, %d changes", got, seen)
	}
	if ran := r.launches(); len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
	if x, ok := r.s.sessionAt("%1"); !ok || x.PID != 101 || x.Start != 7 {
		t.Errorf("the session is not as it was: %+v, %v", x, ok)
	}
}

func TestAHandOffToAnotherAgentShowsItsSteps(t *testing.T) {
	r := handoffTest(t)
	release := r.holdPane(t)

	// The answer comes while the old agent still runs.
	id := r.begins(t, "%1", `{"agent":"codex","account":"default","when":"after"}`)
	within(t, r.entered, "respawn")
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 2 || got[0].Err != "" {
		t.Fatalf("while the old agent stops: %+v", got)
	}
	release()
	r.ended(t, "%1")

	if got := r.steps(t, id, "agent"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("the steps = %v, want 1, 2, 3", got)
	}
	want := proto.HandoffRecord{
		ID: id, Pane: "%1", Name: "work", Kind: "agent", Step: 3,
		From: proto.HandoffEnd{Agent: "claude", Account: "default"},
		To:   proto.HandoffEnd{Agent: "codex", Account: "default"},
	}
	got := r.records()
	if len(got) != 1 || got[0].At.IsZero() {
		t.Fatalf("the records = %+v", got)
	}
	got[0].At = time.Time{}
	if !slices.EqualFunc(got, []proto.HandoffRecord{want}, func(a, b proto.HandoffRecord) bool {
		return a.ID == b.ID && a.Pane == b.Pane && a.Name == b.Name && a.Kind == b.Kind && a.Step == b.Step &&
			a.From == b.From && a.To == b.To && a.Err == "" && len(a.Lines) == 0 && !a.Back
	}) {
		t.Fatalf("the record = %+v\nwant %+v", got[0], want)
	}
	ran := r.launches()
	if len(ran) != 1 || !slices.Contains(ran[0], "respawn-pane") || !slices.Contains(ran[0], "codex") {
		t.Fatalf("ran %q, want one launch of Codex", ran)
	}
	// A new sample keeps the list.
	r.s.publish(moveSnap(), func(state.Doc) {})
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("after a sample: %+v", got)
	}
	if pane, ok := r.s.handoffPane(id); !ok || pane != "%1" {
		t.Errorf("the record's pane = %q, %v", pane, ok)
	}
	if _, ok := r.s.handoffPane("0123456789ab"); ok {
		t.Error("an id of no record names a pane")
	}
}

func TestAHandOffToAnotherAccountKeepsTheConversation(t *testing.T) {
	r := handoffTest(t)
	paneWord = func(m accounts.Move) (string, string) { return m.Up, "" }
	release := r.holdPane(t)

	id := r.begins(t, "%1", `{"agent":"claude","account":"work","when":"now"}`)
	within(t, r.entered, "respawn")
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 1 {
		t.Fatalf("while the old agent stops: %+v", got)
	}
	release()
	r.ended(t, "%1")

	if got := r.steps(t, id, "account"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("the steps = %v, want 1, 2, 3", got)
	}
	got := r.records()
	if len(got) != 1 || got[0].Err != "" || got[0].Step != 3 || got[0].Name != "work" ||
		got[0].From != (proto.HandoffEnd{Agent: "claude", Account: "default"}) ||
		got[0].To != (proto.HandoffEnd{Agent: "claude", Account: "work"}) {
		t.Fatalf("the record = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(r.work, "projects", "-work-app", moveID+".jsonl")); err != nil {
		t.Errorf("the conversation is not in work's folder: %v", err)
	}
	if ran := r.launches(); len(ran) != 1 || ran[0][len(ran[0])-2] != accounts.MoveRun {
		t.Errorf("ran %q, want one move", ran)
	}
}

func TestAHandOffWithoutWhenIsAsToday(t *testing.T) {
	r := handoffTest(t)
	res := r.handOff(t, "%1", `{"agent":"codex","account":"default"}`)
	// The switch ran before the answer.
	ran := r.launches()
	if res.Err != "" || res.Body != nil || len(ran) != 1 || !slices.Contains(ran[0], "codex") {
		t.Fatalf("%+v ran %q", res, ran)
	}
	r.mu.Lock()
	seen := len(r.seen)
	r.mu.Unlock()
	if got := r.records(); len(got) != 0 || seen != 0 {
		t.Fatalf("a record was made: %+v, %d changes", got, seen)
	}
}

func TestANoteGoesAfterTheHandoff(t *testing.T) {
	r := handoffTest(t)
	const note = "Start with the failing test."
	started(t, r.handOff(t, "%1", `{"agent":"codex","account":"default","note":"`+note+`","when":"now"}`))
	r.ended(t, "%1")
	ran := r.launches()
	// The switch got proto.Handoff(note): its prompt ends with the note.
	want := chat.SwitchExtrasLead + strconv.Quote(note)
	if len(ran) != 1 || !slices.Contains(ran[0], "codex") || !strings.HasSuffix(ran[0][len(ran[0])-1], want) {
		t.Fatalf("ran %q, want a first message that ends with %q", ran, want)
	}
	if got := r.records(); len(got) != 1 || got[0].Err != "" {
		t.Fatalf("the record = %+v", got)
	}
}

func TestANoteOf334CharactersIsRefused(t *testing.T) {
	r := handoffTest(t)
	body, err := json.Marshal(proto.ChatHandoff{Agent: "codex", Account: "default", Note: strings.Repeat("a", 334), When: "now"})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.handOff(t, "%1", string(body)); !strings.Contains(res.Err, "333") || !res.Refused || res.Body != nil {
		t.Fatalf("%+v, want a refusal that names 333", res)
	}
	r.untouched(t)

	body, err = json.Marshal(proto.ChatHandoff{Agent: "codex", Account: "default", Note: strings.Repeat("a", 333), When: "now"})
	if err != nil {
		t.Fatal(err)
	}
	started(t, r.handOff(t, "%1", string(body)))
	r.ended(t, "%1")
}

func TestANoteWithALineBreakIsRefused(t *testing.T) {
	r := handoffTest(t)
	for _, note := range []string{"a\nb", "a\rb", "a\x1bb"} {
		body, err := json.Marshal(proto.ChatHandoff{Agent: "codex", Account: "default", Note: note, When: "now"})
		if err != nil {
			t.Fatal(err)
		}
		if res := r.handOff(t, "%1", string(body)); !strings.Contains(res.Err, "one line") || !res.Refused || res.Body != nil {
			t.Fatalf("%q: %+v, want a refusal for more than one line", note, res)
		}
	}
	r.untouched(t)
}

func TestAPickOfTheSameLoginIsRefused(t *testing.T) {
	r := handoffTest(t)
	res := r.handOff(t, "%1", `{"agent":"claude","account":"spare","when":"now"}`)
	if res.Err != "Same login as default. The limits are the same. Sign spare in to another login: Machine › Accounts." || !res.Refused || res.Body != nil {
		t.Fatalf("%+v", res)
	}
	r.untouched(t)

	for text, want := range map[string]string{
		`{"agent":"claude","account":"nope","when":"now"}`:      "Choose a destination agent and account.",
		`{"agent":"claude","account":"default","when":"now"}`:   "Choose a destination agent and account.",
		`{"agent":"codex","account":"work","when":"now"}`:       "Not signed in. Sign in: Machine › Accounts.",
		`{"agent":"codex","account":"default","when":"later"}`:  "Choose after this turn or now.",
		`{"agent":"opencode","account":"default","when":"now"}`: "Choose a destination agent and account.",
	} {
		if res := r.handOff(t, "%1", text); res.Err != want || !res.Refused {
			t.Errorf("%s: %+v, want %q", text, res, want)
		}
	}
	r.untouched(t)
}

func TestASessionThatAsksIsNotHandedOff(t *testing.T) {
	r := handoffTest(t)
	snap := moveSnap()
	snap.Sessions[0].Permits = true
	r.s.publish(snap, func(state.Doc) {})
	for _, text := range []string{
		`{"agent":"codex","account":"default","when":"after"}`,
		`{"agent":"claude","account":"work","when":"now"}`,
		`{"agent":"codex","account":"default"}`,
	} {
		if res := r.handOff(t, "%1", text); res.Err != handoffAsks || !res.Refused {
			t.Errorf("%s: %+v, want %q", text, res, handoffAsks)
		}
	}
	r.untouched(t)
}

func TestASecondHandOffOfAPaneIsRefused(t *testing.T) {
	r := handoffTest(t)
	release := r.holdPane(t)
	id := r.begins(t, "%1", `{"agent":"claude","account":"work","when":"now"}`)
	within(t, r.entered, "respawn")
	if got := r.records(); len(got) != 1 || got[0].Step != 1 {
		t.Fatalf("the first is not in step 1: %+v", got)
	}

	for name, res := range map[string]proto.Result{
		"a second hand off":   r.handOff(t, "%1", `{"agent":"codex","account":"default","when":"now"}`),
		"a hand off of today": r.handOff(t, "%1", `{"agent":"codex","account":"default"}`),
		"the console":         r.s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff})),
		"the console's move":  r.s.act(t.Context(), moveTo(t, "%1", "work")),
	} {
		if res.Err != "switching already" || !res.Refused || res.Body != nil {
			t.Errorf("%s: %+v, want switching already", name, res)
		}
	}
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("the records = %+v, want the first one only", got)
	}
	release()
	r.ended(t, "%1")
	if ran := r.launches(); len(ran) != 1 {
		t.Fatalf("ran %q, want the first hand off's one step", ran)
	}
	// Another pane's hand off is its own.
	if got := r.records(); len(got) != 1 || got[0].Err != "" || got[0].Step != 3 {
		t.Fatalf("the first hand off = %+v", got)
	}
}

func TestAHandOffToARemovedAccountIsRefused(t *testing.T) {
	r := handoffTest(t)
	d, _ := destinationsOf(t, r.s, "%1", proto.ChatFull)
	if c := choice(t, d, "claude", "work"); c.No != "" || !c.Keeps {
		t.Fatalf("work before it is removed = %+v", c)
	}
	if err := os.RemoveAll(r.work); err != nil {
		t.Fatal(err)
	}

	res := r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now"}`)
	if res.Err != "" {
		t.Logf("refused before a record: %q", res.Err)
		if !res.Refused || res.Body != nil {
			t.Fatalf("%+v", res)
		}
		r.untouched(t)
		return
	}
	id := started(t, res)
	r.ended(t, "%1")
	got := r.records()
	if len(got) != 1 || got[0].ID != id || got[0].Err == "" {
		t.Fatalf("the record = %+v, want the refusal in its error", got)
	}
	t.Logf("refused in the record: %q", got[0].Err)
	if ran := r.launches(); len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
	if x, ok := r.s.sessionAt("%1"); !ok || x.PID != 101 || x.Start != 7 {
		t.Errorf("the session is not as it was: %+v, %v", x, ok)
	}
}

// recordIn3 begins a hand off of %1 to Codex and waits until its switch
// returned: the record lives in step 3, and the old agent is listed in the
// pane again, as a sample that still sees it lists it.
func (r *handoffRig) recordIn3(t *testing.T) string {
	t.Helper()
	id := started(t, r.handOff(t, "%1", `{"agent":"codex","account":"default","when":"after"}`))
	r.ended(t, "%1")
	r.s.publish(moveSnap(), func(state.Doc) {})
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != "" {
		t.Fatalf("the record = %+v, want %s in step 3", got, id)
	}
	return id
}

// emptyPane lists the sessions with no agent in %1.
func (r *handoffRig) emptyPane() {
	snap := moveSnap()
	snap.Sessions = snap.Sessions[1:]
	r.s.publish(snap, func(state.Doc) {})
}

func TestARecordsIdNamesItsPanesSession(t *testing.T) {
	r := handoffTest(t)
	r.s.Host = "desk"
	r.s.Segments, _ = segments.Open("")
	r.s.Segments.Observe(segments.Obs{Pane: "%1", Agent: "claude", SessionID: moveID, PID: 101}, time.Now())
	pairPocket(t, r.home)
	release := r.holdPane(t)
	id := r.begins(t, "%1", `{"agent":"codex","account":"default","when":"after"}`)
	within(t, r.entered, "respawn")

	// The old agent still runs: the phone's list names its row by the record.
	p := readPhone(helloOver(t, r.s, 0, chatHello))
	p.sees(t, "desk", id)
	if got := p.act(t, "view", proto.Act{RecID: proto.ChatViewAct, ID: id, Text: proto.ViewTerminal}); got.Err != "" {
		t.Fatalf("chat-view by the record's id: %q", got.Err)
	}
	if st, _ := r.s.Segments.Seat("%1", 101); st.View != proto.ViewTerminal {
		t.Fatalf("the seat of the pane's session keeps %q, want terminal", st.View)
	}
	c := helloOver(t, r.s, 0, chatHello)
	if got := chatAsk(t, c, proto.KindChatOpen, "o1", proto.ChatOpen{ID: id, N: 40}); got.Code != "" || got.Err != "" || got.Stream == "" {
		t.Fatalf("a chat open by the record's id: %+v", got)
	}
	if x, ok := r.s.sessionOfPhoneID(id); !ok || x.Pane != "%1" || x.PID != 101 {
		t.Fatalf("the record's session = %+v, %v", x, ok)
	}
	if x, err := r.s.paneOfPhoneID(id); err != nil || x.PID != 101 {
		t.Fatalf("the record's pane session = %+v, %v", x, err)
	}
	if x, why := r.s.listedSession("", "%1", id); why != "" || x.PID != 101 {
		t.Fatalf("the listed session of the record = %+v, %q", x, why)
	}
	if _, why := r.s.listedSession("", "%2", id); why != sessionEnded {
		t.Fatalf("the record's id in another pane: %q, want %q", why, sessionEnded)
	}

	release()
	r.ended(t, "%1")
	r.s.publish(moveSnap(), func(state.Doc) {})
	before := len(r.launches())
	if got := p.act(t, "send", proto.Act{RecID: proto.ChatSendAct, ID: id, Text: "Check the test", Confirm: "y"}); got.Err != "" {
		t.Fatalf("chat-send by the record's id: %q", got.Err)
	}
	typed := r.launches()[before:]
	if !slices.ContainsFunc(typed, func(argv []string) bool {
		return slices.Contains(argv, "%1") && slices.Contains(argv, "Check the test")
	}) {
		t.Fatalf("the message did not reach the pane: %q", typed)
	}

	// No agent in the pane: the id names no session.
	r.emptyPane()
	before = len(r.launches())
	for name, a := range map[string]proto.Act{
		"send": {RecID: proto.ChatSendAct, ID: id, Text: "Check the test", Confirm: "y"},
		"view": {RecID: proto.ChatViewAct, ID: id, Text: proto.ViewChat},
	} {
		if got := p.act(t, "gone-"+name, a); got.Err != sessionEnded {
			t.Errorf("%s with no agent in the pane: %q, want %q", name, got.Err, sessionEnded)
		}
	}
	if got := chatAsk(t, c, proto.KindChatOpen, "o2", proto.ChatOpen{ID: id, N: 40}); got.Code != proto.CodeGone || got.Stream != "" {
		t.Errorf("a chat open with no agent in the pane: %+v", got)
	}
	if _, err := r.s.paneOfPhoneID(id); !errors.Is(err, errNotListed) {
		t.Errorf("a terminal open with no agent in the pane: %v", err)
	}
	if _, why := r.s.listedSession("", "%1", id); why != sessionEnded {
		t.Errorf("a row act with no agent in the pane: %q, want %q", why, sessionEnded)
	}
	if ran := r.launches()[before:]; len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
}

func TestARecordIdOfAnotherPhoneIsNotListed(t *testing.T) {
	r := handoffTest(t)
	pairPocket(t, r.home)
	id := r.recordIn3(t)
	before := len(r.launches())

	// The phone is paired, and no list it got named the record.
	phone := &client{phone: true}
	for name, a := range map[string]proto.Act{
		"send":         {RecID: proto.ChatSendAct, ID: id, Text: "Check the test", Confirm: "y"},
		"view":         {RecID: proto.ChatViewAct, ID: id, Text: proto.ViewTerminal},
		"destinations": {RecID: proto.ChatDestinationsAct, ID: id},
		"hand off":     {RecID: proto.ChatHandoffAct, ID: id, Confirm: "y", Text: `{"agent":"codex","account":"work","when":"now"}`},
	} {
		if got := r.s.chatAct(t.Context(), phone, pocketDevice, a); got.Err != notOnList || len(got.Body) != 0 {
			t.Errorf("%s: %q %s, want %q", name, got.Err, got.Body, notOnList)
		}
	}
	if _, why := r.s.listedSession("", "%1", id); why != notOnList {
		t.Errorf("a row act: %q, want %q", why, notOnList)
	}
	var opened proto.ChatEntries
	r.s.chatOpen(t.Context(), phone, pocketDevice, proto.ChatResume{ID: id, N: 40}, func(e proto.ChatEntries) { opened = e })
	if opened.Code != proto.CodeNotListed || opened.Stream != "" {
		t.Errorf("a chat open: %+v", opened)
	}
	if ran := r.launches()[before:]; len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 3 {
		t.Errorf("the record changed: %+v", got)
	}
}

func TestAServiceThatRestartsKeepsNoRecord(t *testing.T) {
	r := handoffTest(t)
	id := r.recordIn3(t)
	r.s.mu.Lock()
	doc := r.s.cur
	r.s.mu.Unlock()
	if err := state.Write(r.s.StatePath, doc); err != nil {
		t.Fatal(err)
	}
	if old, err := state.Read(r.s.StatePath); err != nil || len(old.Handoffs) != 1 {
		t.Fatalf("the state file of the first service: %+v, %v", old.Handoffs, err)
	}

	again := newTest(t, time.Hour)
	again.Home, again.StatePath = r.home, r.s.StatePath
	again.publish(moveSnap(), func(state.Doc) {})
	if got := again.State().Handoffs; len(got) != 0 {
		t.Fatalf("the new service keeps %+v", got)
	}
	if _, ok := again.handoffPane(id); ok {
		t.Fatal("the new service knows the record's id")
	}
	x, ok := again.sessionAt("%1")
	if !ok {
		t.Fatal("no session in %1")
	}
	rows := proto.Phone(again.State().Doc, "desk").Sessions
	at := slices.IndexFunc(rows, func(row proto.PhoneSession) bool { return row.Pane == "%1" })
	if at < 0 || rows[at].ID != sample.PhoneID(x) || rows[at].Handoff != nil {
		t.Fatalf("the row of the pane = %+v", rows)
	}
	if _, ok := again.sessionOfPhoneID(id); ok {
		t.Fatal("the record's id names a session of the new service")
	}
}

const (
	toCodex      = `{"agent":"codex","account":"default","when":"after"}`
	toCodexNow   = `{"agent":"codex","account":"default","when":"now"}`
	phoneIsGone  = "Didn't hand off: the phone that picked it is not paired any more."
	deskIsGone   = "Didn't hand off: the link to the desk that picked it ended."
	handOffRuns  = "The hand off runs now."
	switchingNow = "switching already"
)

// works lists the session in %1 in a turn, and rests lists it at rest.
func (r *handoffRig) works() {
	snap := moveSnap()
	snap.Sessions[0].Busy, snap.Sessions[0].Status = true, "busy"
	r.s.publish(snap, func(state.Doc) {})
}

func (r *handoffRig) rests() { r.s.publish(moveSnap(), func(state.Doc) {}) }

// cancel sends the desk's chat-handoff-cancel for the record id.
func (r *handoffRig) cancel(t *testing.T, id string) proto.Result {
	t.Helper()
	return r.s.chatAct(t.Context(), r.desk, "", proto.Act{ID: id, RecID: proto.ChatHandoffCancelAct, Person: true})
}

// pocket is the link of the paired phone pocketDevice, with the rows of
// now listed to it.
func (r *handoffRig) pocket(t *testing.T) *client {
	t.Helper()
	pairPocket(t, r.home)
	r.s.noteListed(proto.Phone(r.s.State().Doc, r.s.hostName()))
	return &client{phone: true}
}

// unpair removes every phone's key line.
func (r *handoffRig) unpair(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.home, ".ssh", "authorized_keys")); err != nil {
		t.Fatal(err)
	}
}

// oldAgentRuns fails unless the session in %1 is the process it was.
func (r *handoffRig) oldAgentRuns(t *testing.T) {
	t.Helper()
	if x, ok := r.s.sessionAt("%1"); !ok || x.PID != 101 || x.Start != 7 {
		t.Errorf("the session is not as it was: %+v, %v", x, ok)
	}
}

// waitsForRecord makes the session in %1 a match with a task record, as
// refreshTest does: a hand off to another agent asks it for the record and
// waits. typed gets a word when the request's Enter went. Only a respawn
// reaches the rig's pane.
func (r *handoffRig) waitsForRecord(t *testing.T) (typed chan struct{}) {
	t.Helper()
	limit, poll := refreshLimit, refreshPoll
	refreshLimit, refreshPoll = waitLimit, 5*time.Millisecond
	t.Cleanup(func() { refreshLimit, refreshPoll = limit, poll })
	bundle := filepath.Join(r.s.matchContextRoot(), "outgoing")
	writeTest(t, filepath.Join(bundle, "handover.md"), formRecord("/work/app", "> Fix exports", ""))
	snap := moveSnap()
	snap.Sessions[0].Transcript = filepath.Join(t.TempDir(), "s1.jsonl")
	snap.Sessions[0].MatchContext = filepath.Join(bundle, "awareness.md")
	r.s.publish(snap, func(state.Doc) {})
	r.s.TmuxOut = func(argv []string) (string, error) {
		if slices.Contains(argv, "#{pane_in_mode}") {
			return "0\n", nil
		}
		return "%42\n", nil
	}
	var mu sync.Mutex
	screen := idleScreen
	r.s.Capture = func([]string) map[string]string {
		mu.Lock()
		defer mu.Unlock()
		return map[string]string{"%1": screen, "%3": idleScreen}
	}
	typed = make(chan struct{}, 1)
	pane := r.s.Actions.Run
	r.s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "respawn-pane") {
			return pane(argv)
		}
		mu.Lock()
		defer mu.Unlock()
		last := argv[len(argv)-1]
		switch {
		case slices.Contains(argv, "-l"):
			screen = strings.Replace(idleScreen, "> \n", "> "+last+"\n", 1)
		case last == "Enter":
			screen = idleScreen
			typed <- struct{}{}
		case last == "C-u":
			screen = idleScreen
		}
		return nil
	}
	return typed
}

func TestAHandOffAfterThisTurnWaits(t *testing.T) {
	r := handoffTest(t)
	r.works()
	id := started(t, r.handOff(t, "%1", toCodex))
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 0 || got[0].Err != "" {
		t.Fatalf("the record of a hand off that waits = %+v", got)
	}
	// The turn runs on: nothing runs.
	r.s.restWork(t.Context(), time.Now())
	if ran := r.launches(); len(ran) != 0 {
		t.Fatalf("ran %q while the turn ran", ran)
	}
	r.oldAgentRuns(t)
	if got := r.records(); len(got) != 1 || got[0].Step != 0 {
		t.Fatalf("after a look while the turn ran: %+v", got)
	}
	if res := r.handOff(t, "%1", toCodexNow); res.Err != switchingNow || !res.Refused {
		t.Fatalf("a second hand off of a pane that waits: %+v", res)
	}

	r.rests()
	r.s.restWork(t.Context(), time.Now())
	r.ended(t, "%1")
	if got := r.steps(t, id, "agent"); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Fatalf("the steps = %v, want 0, 1, 2, 3", got)
	}
	if ran := r.launches(); len(ran) != 1 || !slices.Contains(ran[0], "respawn-pane") || !slices.Contains(ran[0], "codex") {
		t.Fatalf("ran %q, want one launch of Codex", ran)
	}
	// It runs once.
	r.s.restWork(t.Context(), time.Now())
	if ran := r.launches(); len(ran) != 1 {
		t.Fatalf("a second look ran %q", ran)
	}
}

func TestAWaitingHandOffIsDropped(t *testing.T) {
	r := handoffTest(t)
	r.works()
	id := started(t, r.handOff(t, "%1", toCodex))
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the cancel of a hand off that waits: %+v", res)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the cancel = %+v", got)
	}
	if _, ok := r.s.handoffPane(id); ok {
		t.Fatal("the dropped record still names a pane")
	}
	r.rests()
	r.s.restWork(t.Context(), time.Now())
	if ran := r.launches(); len(ran) != 0 {
		t.Fatalf("a dropped hand off ran %q", ran)
	}
	r.oldAgentRuns(t)
	if res := r.cancel(t, id); res.Err != notOnList || !res.Refused {
		t.Fatalf("a second cancel: %+v, want %q", res, notOnList)
	}

	// Another agent took the pane before the turn's end: the record goes.
	r.works()
	started(t, r.handOff(t, "%1", toCodex))
	snap := moveSnap()
	snap.Sessions[0].PID = 201
	r.s.publish(snap, func(state.Doc) {})
	r.s.restWork(t.Context(), time.Now())
	if got, ran := r.records(), r.launches(); len(got) != 0 || len(ran) != 0 {
		t.Fatalf("after another agent took the pane: %+v, ran %q", got, ran)
	}

	// A hand off that runs is not dropped.
	r.rests()
	release := r.holdPane(t)
	id = r.begins(t, "%1", `{"agent":"claude","account":"work","when":"after"}`)
	within(t, r.entered, "respawn")
	if got := r.records(); len(got) != 1 || got[0].Step != 1 {
		t.Fatalf("the hand off is not in step 1: %+v", got)
	}
	if res := r.cancel(t, id); res.Err != handOffRuns || !res.Refused {
		t.Fatalf("a cancel in step 1: %+v, want %q", res, handOffRuns)
	}
	release()
	r.ended(t, "%1")
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != "" {
		t.Fatalf("the hand off after a refused cancel = %+v", got)
	}
}

func TestAHandOffNowStopsTheTurn(t *testing.T) {
	r := handoffTest(t)
	r.works()
	id := started(t, r.handOff(t, "%1", toCodexNow))
	r.s.mu.Lock()
	n := r.s.handoffs["%1"].switchOf()
	r.s.mu.Unlock()
	if !n.Anyway || !n.NoRefresh || n.ExpectedPID != 101 || n.Agent != "codex" {
		t.Fatalf("the switch of a hand off now, mid-turn = %+v", n)
	}
	r.ended(t, "%1")
	// No step 0: it did not wait for the turn's end.
	if got := r.steps(t, id, "agent"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("the steps = %v, want 1, 2, 3", got)
	}
	if got := r.records(); len(got) != 1 || got[0].Err != "" {
		t.Fatalf("the record = %+v", got)
	}
	if ran := r.launches(); len(ran) != 1 || !slices.Contains(ran[0], "respawn-pane") || !slices.Contains(ran[0], "codex") {
		t.Fatalf("ran %q, want one launch of Codex", ran)
	}

	// At rest, a hand off is the switch of today: it stops no turn.
	rest := handoffTest(t)
	started(t, rest.handOff(t, "%1", toCodexNow))
	rest.s.mu.Lock()
	n = rest.s.handoffs["%1"].switchOf()
	rest.s.mu.Unlock()
	if n.Anyway || n.NoRefresh {
		t.Fatalf("the switch of a hand off at rest = %+v", n)
	}
	rest.ended(t, "%1")
}

func TestHandOffNowSkipsTheRecordWait(t *testing.T) {
	r := handoffTest(t)
	typed := r.waitsForRecord(t)
	id := started(t, r.handOff(t, "%1", toCodex))
	within(t, typed, "request for the task record")
	if got := r.records(); len(got) != 1 || got[0].Step != 1 || len(refreshes(r.s)) != 1 {
		t.Fatalf("the hand off does not wait for the record: %+v", got)
	}
	for name, text := range map[string]string{
		"the same pick, after this turn": toCodex,
		"another account, now":           `{"agent":"claude","account":"work","when":"now"}`,
	} {
		if res := r.handOff(t, "%1", text); res.Err != switchingNow || !res.Refused || res.Body != nil {
			t.Errorf("%s: %+v, want %q", name, res, switchingNow)
		}
	}
	if len(refreshes(r.s)) != 1 || len(r.launches()) != 0 {
		t.Fatal("a refused hand off ended the wait")
	}

	if again := started(t, r.handOff(t, "%1", toCodexNow)); again != id {
		t.Fatalf("hand off now answered with %s, want the record %s", again, id)
	}
	r.ended(t, "%1")
	if got := r.steps(t, id, "agent"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("the steps = %v, want 1, 2, 3", got)
	}
	if ran := r.launches(); len(ran) != 1 || !slices.Contains(ran[0], "codex") {
		t.Fatalf("ran %q, want one launch of Codex", ran)
	}
	if got := r.records(); len(got) != 1 || got[0].Err != "" {
		t.Fatalf("the record = %+v", got)
	}
	// No wait is left to end.
	if res := r.handOff(t, "%1", toCodexNow); res.Err != switchingNow {
		t.Fatalf("hand off now after the wait: %+v", res)
	}
}

func TestAWaitingHandOffEndsWithItsPhonesPairing(t *testing.T) {
	for name, c := range map[string]struct {
		begin func(*testing.T, *handoffRig) proto.Result
		end   func(*testing.T, *handoffRig)
		want  string
	}{
		"a phone of this machine": {
			begin: func(t *testing.T, r *handoffRig) proto.Result {
				phone := r.pocket(t)
				x, _ := r.s.sessionAt("%1")
				return r.s.chatAct(t.Context(), phone, pocketDevice, proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Confirm: "y", Text: toCodex})
			},
			end:  func(t *testing.T, r *handoffRig) { r.unpair(t) },
			want: phoneIsGone,
		},
		"a phone of the desk": {
			begin: func(t *testing.T, r *handoffRig) proto.Result {
				x, _ := r.s.sessionAt("%1")
				return r.s.chatAct(t.Context(), r.desk, "", proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Person: true, Confirm: "y", Text: toCodex, Which: pocketDevice})
			},
			end: func(t *testing.T, r *handoffRig) {
				// The desk dialed again: its word comes by another link.
				res := r.s.chatAct(t.Context(), &client{relay: true}, "", proto.Act{RecID: proto.ModeRevokedAct, Person: true, Text: pocketDevice})
				if res.Err != "" {
					t.Fatalf("the desk's word: %+v", res)
				}
			},
			want: phoneIsGone,
		},
		"the desk's link ends": {
			begin: func(t *testing.T, r *handoffRig) proto.Result { return r.handOff(t, "%1", toCodex) },
			end: func(_ *testing.T, r *handoffRig) {
				r.s.leave(r.desk)
				r.s.endPicks(r.desk, "", deskGone)
			},
			want: deskIsGone,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := handoffTest(t)
			r.works()
			id := started(t, c.begin(t, r))
			c.end(t, r)
			if got := r.records(); len(got) != 1 || got[0].Step != 0 || got[0].Err != "" {
				t.Fatalf("before the turn's end: %+v", got)
			}
			r.rests()
			r.s.restWork(t.Context(), time.Now())
			r.ended(t, "%1")
			if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Err != c.want || got[0].Step != 0 {
				t.Fatalf("the record = %+v, want the error %q", got, c.want)
			}
			if ran := r.launches(); len(ran) != 0 {
				t.Fatalf("ran %q", ran)
			}
			r.oldAgentRuns(t)
			// It does not run at a later rest.
			r.s.restWork(t.Context(), time.Now())
			if ran := r.launches(); len(ran) != 0 {
				t.Fatalf("a later rest ran %q", ran)
			}
		})
	}
}

// A pick that comes by a link the desk has ended already never runs.
func TestAHandOffByAnEndedLinkDoesNotRun(t *testing.T) {
	r := handoffTest(t)
	r.s.leave(r.desk)
	r.s.endPicks(r.desk, "", deskGone)
	id := started(t, r.handOff(t, "%1", toCodexNow))
	r.ended(t, "%1")
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Err != deskIsGone {
		t.Fatalf("the record = %+v, want the error %q", got, deskIsGone)
	}
	if ran := r.launches(); len(ran) != 0 {
		t.Fatalf("ran %q", ran)
	}
	r.oldAgentRuns(t)
}

func TestAPhoneUnpairedDuringTheRecordWaitGetsNoSwitch(t *testing.T) {
	r := handoffTest(t)
	typed := r.waitsForRecord(t)
	phone := r.pocket(t)
	x, _ := r.s.sessionAt("%1")
	a := proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Confirm: "y", Text: toCodex}
	id := started(t, r.s.chatAct(t.Context(), phone, pocketDevice, a))
	within(t, typed, "request for the task record")
	if got := r.records(); len(got) != 1 || got[0].Step != 1 || got[0].Err != "" {
		t.Fatalf("the hand off does not wait for the record: %+v", got)
	}

	r.unpair(t)
	// The phone that is gone ends no wait.
	a.Text = toCodexNow
	if res := r.s.chatAct(t.Context(), phone, pocketDevice, a); res.Err != notPaired || len(refreshes(r.s)) != 1 {
		t.Fatalf("hand off now from a phone that is not paired: %+v", res)
	}
	// The builder's console does: the switch goes on to its respawn.
	if res := r.s.act(t.Context(), switchNowAct("%1")); res.Err != "" {
		t.Fatalf("switch now: %+v", res)
	}
	r.ended(t, "%1")

	if ran := r.launches(); len(ran) != 0 {
		t.Fatalf("ran %q, want no respawn", ran)
	}
	r.oldAgentRuns(t)
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Err != phoneIsGone {
		t.Fatalf("the record = %+v, want the error %q", got, phoneIsGone)
	}
	if r.s.switching("%1") {
		t.Error("the refused switch left its mark")
	}
}

func TestCancelWithAnIdThatWasNotListedIsRefused(t *testing.T) {
	r := handoffTest(t)
	phone := r.pocket(t) // the list it got has no hand off yet
	r.works()
	id := started(t, r.handOff(t, "%1", toCodex))
	cancel := proto.Act{ID: id, RecID: proto.ChatHandoffCancelAct}
	if res := r.s.chatAct(t.Context(), phone, pocketDevice, cancel); res.Err != notOnList || !res.Refused {
		t.Errorf("a record's id the phone was not listed: %+v, want %q", res, notOnList)
	}
	if res := r.s.chatAct(t.Context(), phone, "ba9876543210", cancel); res.Err != notPaired || !res.Refused {
		t.Errorf("a phone that is not paired: %+v, want %q", res, notPaired)
	}
	if res := r.cancel(t, "0123456789ab"); res.Err != notOnList || !res.Refused {
		t.Errorf("an id of no record: %+v, want %q", res, notOnList)
	}
	if res := r.s.act(t.Context(), proto.Act{ID: id, RecID: proto.ChatHandoffCancelAct, Console: true, Confirm: "y"}); res.Err == "" {
		t.Errorf("a cancel outside the chat acts: %+v", res)
	}
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 0 || got[0].Err != "" {
		t.Fatalf("a refused cancel changed the record: %+v", got)
	}

	// Once its list names the record, the phone drops it.
	r.s.noteListed(proto.Phone(r.s.State().Doc, r.s.hostName()))
	if res := r.s.chatAct(t.Context(), phone, pocketDevice, cancel); res.Err != "" {
		t.Fatalf("the cancel of a listed record: %+v", res)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the cancel = %+v", got)
	}
}

// TestAFarHandOffKeepsItsPhone: the host that owns a session has only the
// desk's word for the phone. The desk names it with the hand off (the host
// reads it in TestAWaitingHandOffEndsWithItsPhonesPairing), and keeps it
// to say when its pairing ends.
func TestAFarHandOffKeepsItsPhone(t *testing.T) {
	rig := newPhoneRig(t, nil, working(viewAPI))
	pairPocket(t, rig.desk.Home)
	p := readPhone(helloOver(t, rig.desk, 0, chatHello))
	eventually(t, "the phone lists the session", func() bool { return len(p.views()) == 1 })
	kept := func() bool {
		rig.desk.mu.Lock()
		defer rig.desk.mu.Unlock()
		return rig.desk.farPhones[farPhone{"build-box", pocketDevice}]
	}
	// The host answers for its own accounts: only the desk's part is read here.
	a := proto.Act{RecID: proto.ChatHandoffAct, ID: sample.PhoneID(viewAPI), Host: "build-box", Text: `{"agent":"codex","account":"default"}`}
	p.act(t, "of today", a)
	if kept() {
		t.Fatal("the desk keeps the phone of a hand off with no record")
	}
	a.Text = toCodex
	p.act(t, "after this turn", a)
	if !kept() {
		t.Fatal("the desk does not keep the phone of a far hand off")
	}
}

const (
	codexDidNotStart = "Codex did not start."
	agentRuns        = "An agent runs in this session."
)

// deadPane lists %1 with no agent and its command ended.
func (r *handoffRig) deadPane() {
	snap := moveSnap()
	snap.Sessions = snap.Sessions[1:]
	snap.Panes[0].Dead = true
	r.s.publish(snap, func(state.Doc) {})
}

// newAgent lists Codex in %1, as the sample after a hand off sees it.
func (r *handoffRig) newAgent() {
	snap := moveSnap()
	snap.Sessions[0].Agent, snap.Sessions[0].PID, snap.Sessions[0].SessionID = "codex", 201, "c1"
	r.s.publish(snap, func(state.Doc) {})
}

// failed hands the session in %1, as change leaves it, to Codex, which
// ends at once: the record has its error, and the pane holds no agent.
func (r *handoffRig) failed(t *testing.T, change func(*sample.Session)) string {
	t.Helper()
	snap := moveSnap()
	if change != nil {
		change(&snap.Sessions[0])
	}
	r.s.publish(snap, func(state.Doc) {})
	id := started(t, r.handOff(t, "%1", toCodex))
	r.ended(t, "%1")
	r.deadPane()
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Err != codexDidNotStart {
		t.Fatalf("the record = %+v, want %s with %q", got, id, codexDidNotStart)
	}
	return id
}

// restart sends the desk's chat-restart for the record id.
func (r *handoffRig) restart(t *testing.T, id string) proto.Result {
	t.Helper()
	return r.s.chatAct(t.Context(), r.desk, "", proto.Act{ID: id, RecID: proto.ChatRestartAct, Person: true})
}

func TestANewAgentThatEndsFailsTheHandOff(t *testing.T) {
	r := handoffTest(t)
	r.s.Capture = func([]string) map[string]string {
		return map[string]string{"%1": "\x1b[1mcodex\x1b[0m 1.2\n\nzero\none\n   \ntwo\nthree\t3\nfour\n\x1b[31merror: no login\x1b[0m  \n\nPane is dead (status 1)\n\n"}
	}
	id := r.recordIn3(t)
	// The old agent is still listed: no word yet.
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 1 || got[0].Err != "" || got[0].Step != 3 {
		t.Fatalf("before the pane's command ended: %+v", got)
	}

	r.deadPane()
	r.s.watchHandoffs(time.Now())
	got := r.records()
	if len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != codexDidNotStart || got[0].Back {
		t.Fatalf("the record = %+v, want the error %q", got, codexDidNotStart)
	}
	want := []string{"one", "two", "three 3", "four", "error: no login", "Pane is dead (status 1)"}
	if !slices.Equal(got[0].Lines, want) {
		t.Fatalf("the lines = %q, want %q", got[0].Lines, want)
	}
	// The record stays for its hour, and the pane takes a new hand off.
	r.s.watchHandoffs(time.Now().Add(59 * time.Minute))
	if got := r.records(); len(got) != 1 || got[0].Err != codexDidNotStart {
		t.Fatalf("after another look: %+v", got)
	}
	if r.s.handingOff("%1") {
		t.Error("the failed hand off still holds the pane")
	}
}

func TestNoAgentAfter60SecondsFailsTheHandOff(t *testing.T) {
	r := handoffTest(t)
	now := night0
	r.s.Now = func() time.Time { return now }
	id := r.recordIn3(t)
	r.emptyPane() // the pane lives, with no agent in it
	r.s.watchHandoffs(now.Add(59 * time.Second))
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != "" {
		t.Fatalf("at 59 s: %+v", got)
	}
	r.s.watchHandoffs(now.Add(60 * time.Second))
	got := r.records()
	if len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != codexDidNotStart {
		t.Fatalf("at 60 s: %+v, want the error %q", got, codexDidNotStart)
	}
	if len(got[0].Lines) == 0 || len(got[0].Lines) > 6 {
		t.Errorf("the lines = %q", got[0].Lines)
	}
}

func TestANewAgentEndsTheRecord(t *testing.T) {
	r := handoffTest(t)
	id := r.recordIn3(t)
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("while the sample still lists the old agent: %+v", got)
	}
	r.newAgent()
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the new agent is seen = %+v", got)
	}
	if _, ok := r.s.handoffPane(id); ok {
		t.Error("the ended record still names a pane")
	}
	x, _ := r.s.sessionAt("%1")
	rows := proto.Phone(r.s.State().Doc, "desk").Sessions
	at := slices.IndexFunc(rows, func(row proto.PhoneSession) bool { return row.Pane == "%1" })
	if at < 0 || rows[at].ID != sample.PhoneID(x) || rows[at].Handoff != nil {
		t.Fatalf("the row of the pane = %+v", rows)
	}
}

func TestAFinishedHandOffFreesThePane(t *testing.T) {
	r := handoffTest(t)
	r.recordIn3(t)
	toClaude := switchAct(t, "%1", proto.SwitchAgent{Agent: "claude", Handoff: proto.DefaultHandoff})
	if res := r.s.act(t.Context(), toClaude); res.Err != switchingNow {
		t.Fatalf("the console's switch before the new agent is seen: %+v", res)
	}

	r.newAgent()
	r.s.watchHandoffs(time.Now())
	if r.s.handingOff("%1") {
		t.Fatal("the finished hand off still holds the pane")
	}
	if res := r.s.act(t.Context(), toClaude); res.Err == switchingNow {
		t.Fatalf("the console's switch: %+v", res)
	}
	r.newAgent()
	res := r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now"}`)
	if res.Err == switchingNow {
		t.Fatalf("a new hand off: %+v", res)
	}
	if res.Err == "" {
		r.ended(t, "%1") // it began: its switch ends before the test does
	}
}

// moveFailures are what a move's pane says when its agent did not start on
// the new account. With the second the conversation never reached it.
var moveFailures = map[string]string{
	"the agent ended at once":         "claude ended at once (exit 1)",
	"the conversation was not shared": "the conversation is not shared with work: rename a b: not a directory",
}

// failedMove hands the session in %1, as hearth-api, to the account work,
// where its agent does not start for why: the record has its error, and the
// pane holds no agent. when is the hand off's time.
func (r *handoffRig) failedMove(t *testing.T, why, when string) string {
	t.Helper()
	snap := moveSnap()
	snap.Sessions[0].Name = "hearth-api"
	if when == proto.HandoffNow {
		snap.Sessions[0].Busy, snap.Sessions[0].Status = true, "busy"
	}
	r.s.publish(snap, func(state.Doc) {})
	paneWord = func(m accounts.Move) (string, string) { return m.Report, why }
	id := started(t, r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"`+when+`"}`))
	r.ended(t, "%1")
	r.deadPane()
	r.s.watchHandoffs(time.Now())
	want := "hearth-api did not start on work: " + why + "."
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Err != want {
		t.Fatalf("the record = %+v, want %s with %q", got, id, want)
	}
	return id
}

// retry sends the desk's chat-retry for the record id.
func (r *handoffRig) retry(t *testing.T, id string) proto.Result {
	t.Helper()
	return r.s.chatAct(t.Context(), r.desk, "", proto.Act{ID: id, RecID: proto.ChatRetryAct, Person: true})
}

// lastMove is the move the last step ran in its pane.
func (r *handoffRig) lastMove(t *testing.T) accounts.Move {
	t.Helper()
	ran := r.launches()
	return movedOnce(t, ran[len(ran)-1:])
}

func TestAFailedStartDoesNotGoBack(t *testing.T) {
	for name, why := range moveFailures {
		r := handoffTest(t)
		asked := r.keeps()
		id := r.failedMove(t, why, proto.HandoffAfter)
		got := r.records()[0]
		if got.Back || got.Step != 3 || got.Kind != proto.HandoffAccount || got.Name != "hearth-api" {
			t.Errorf("%s: the record = %+v", name, got)
		}
		// One respawn, the move's: nothing started in its place.
		if ran := r.launches(); len(ran) != 1 || !r.lastMove(t).Stays {
			t.Errorf("%s: ran %q, want only the move, in a pane that stays", name, ran)
		}
		if kept := *asked; !slices.Equal(kept, []string{"%1 true"}) {
			t.Errorf("%s: the pane's keep = %q, want it kept with the reason on it", name, kept)
		}
		if r.s.handingOff("%1") {
			t.Errorf("%s: the hand off that failed still holds the pane", name)
		}
		// It stays on the list while no agent runs there.
		r.s.watchHandoffs(time.Now().Add(handoffKeep - time.Minute))
		if got := r.records(); len(got) != 1 || got[0].ID != id {
			t.Errorf("%s: later the records = %+v", name, got)
		}
		// An agent the builder started there ends it.
		r.newAgent()
		r.s.watchHandoffs(time.Now())
		if got := r.records(); len(got) != 0 {
			t.Errorf("%s: with an agent in the pane the records = %+v", name, got)
		}
	}
}

func TestStartItAgainOnTheOldAccount(t *testing.T) {
	for name, why := range moveFailures {
		r := handoffTest(t)
		asked := r.keeps()
		id := r.failedMove(t, why, proto.HandoffAfter)
		if res := r.restart(t, id); res.Err != "" {
			t.Fatalf("%s: the restart: %+v", name, res)
		}
		ran := r.launches()
		want := []string{"env", "-u", "CLAUDE_CONFIG_DIR", "claude", "--resume", moveID, "--name", "hearth-api"}
		if len(ran) != 2 || !slices.Contains(ran[1], "respawn-pane") || !slices.Equal(ran[1][len(ran[1])-len(want):], want) {
			t.Fatalf("%s: ran %q, want one more respawn that ends with %q", name, ran, want)
		}
		if got := r.records(); len(got) != 0 {
			t.Errorf("%s: the records after the restart = %+v", name, got)
		}
		if kept := *asked; !slices.Equal(kept, []string{"%1 true", "%1 false"}) {
			t.Errorf("%s: the pane's keep = %q", name, kept)
		}
	}
}

// runningProc is a /proc in which pid runs, begun at start.
func runningProc(t *testing.T, pid int, start uint64) procfs.FS {
	t.Helper()
	root := t.TempDir()
	stat := fmt.Sprintf("%d (claude) S 1 %d %d 34816 0 0 0 0 0 0 0 0 0 0 20 0 1 0 %d 0 0\n", pid, pid, pid, start)
	writeTest(t, filepath.Join(root, strconv.Itoa(pid), "stat"), stat)
	return procfs.FS{Root: root}
}

// The old agent ignored its end and still writes: neither act starts a
// second agent on its conversation, and each says what to do first.
func TestAFailedSwitchWhoseOldAgentRunsStartsNothing(t *testing.T) {
	r := handoffTest(t)
	r.keeps()
	id := r.failedMove(t, "the agent on personal has not ended (pid 101): end it first", proto.HandoffAfter)
	gone := r.s.procs
	r.s.procs = runningProc(t, 101, 7)
	const want = "End claude (pid 101) first."
	for name, res := range map[string]proto.Result{"restart": r.restart(t, id), "retry": r.retry(t, id)} {
		if res.Err != want || !res.Refused {
			t.Errorf("%s: %+v, want the refusal %q", name, res, want)
		}
	}
	if ran := r.launches(); len(ran) != 1 {
		t.Fatalf("ran %q, want only the first move", ran)
	}
	// Another process has the pid now: the old agent has ended.
	r.s.procs = runningProc(t, 101, 8)
	if res := r.restart(t, id); res.Err != "" {
		t.Errorf("with the pid of another process: %+v", res)
	}
	r.s.procs = gone
}

func TestTryTheNewAccountAgain(t *testing.T) {
	for name, why := range moveFailures {
		r := handoffTest(t)
		r.keeps()
		id := r.failedMove(t, why, proto.HandoffAfter)
		paneWord = func(m accounts.Move) (string, string) { return m.Up, "" }
		if res := r.retry(t, id); res.Err != "" {
			t.Fatalf("%s: the retry: %+v", name, res)
		}
		ran := r.launches()
		if i := slices.Index(ran[len(ran)-1], "-c"); len(ran) != 2 || !slices.Contains(ran[1], "respawn-pane") || !slices.Contains(ran[1], "%1") || i < 0 || ran[1][i+1] != "/work/app" {
			t.Fatalf("%s: ran %q, want one more respawn of %%1 in /work/app", name, ran)
		}
		m := r.lastMove(t)
		at := slices.Index(m.New, "claude")
		if m.To != r.work || m.Conversation != moveID || m.OldPID != 101 || !m.Stays || at < 0 || !slices.Equal(m.New[at:], []string{"claude", "--resume", moveID}) ||
			!slices.Contains(m.New, "CLAUDE_CONFIG_DIR="+r.work) || !slices.Contains(m.New, "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1") {
			t.Errorf("%s: the move = %+v", name, m)
		}
		eventually(t, "the record says that the agent starts", func() bool {
			got := r.records()
			return len(got) == 1 && got[0].ID == id && got[0].Err == "" && got[0].Step == 3
		})
		snap := moveSnap()
		snap.Sessions[0].PID = 201
		r.s.publish(snap, func(state.Doc) {})
		r.s.watchHandoffs(time.Now())
		if got := r.records(); len(got) != 0 {
			t.Errorf("%s: with the agent up the records = %+v", name, got)
		}
	}
}

// A turn the first try cut is still cut: the agent never got its line.
func TestTryAgainSendsTheLineOfACutTurn(t *testing.T) {
	r := handoffTest(t)
	id := r.failedMove(t, moveFailures["the agent ended at once"], proto.HandoffNow)
	if first := r.lastMove(t); first.New[len(first.New)-1] != lineOfACutTurn {
		t.Fatalf("the first try runs %q, want the line", first.New)
	}
	paneWord = func(m accounts.Move) (string, string) { return m.Up, "" }
	if res := r.retry(t, id); res.Err != "" {
		t.Fatalf("the retry: %+v", res)
	}
	if m := r.lastMove(t); m.New[len(m.New)-1] != lineOfACutTurn {
		t.Errorf("the second try runs %q, want the line", m.New)
	}
	eventually(t, "the second try ends", func() bool { got := r.records(); return len(got) == 1 && got[0].Step == 3 })
}

// A second failure is a failure like the first: both ways on are still there.
func TestTryAgainThatFailsSaysSoAgain(t *testing.T) {
	r := handoffTest(t)
	id := r.failedMove(t, "claude ended at once (exit 1)", proto.HandoffAfter)
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 2)" }
	if res := r.retry(t, id); res.Err != "" {
		t.Fatalf("the retry: %+v", res)
	}
	eventually(t, "the record says why the second try failed", func() bool {
		got := r.records()
		return len(got) == 1 && got[0].ID == id && got[0].Err == "hearth-api did not start on work: claude ended at once (exit 2)."
	})
	if res := r.restart(t, id); res.Err != "" || len(r.launches()) != 3 {
		t.Fatalf("the restart after two tries: %+v, ran %q", res, r.launches())
	}
}

func TestTryAgainIsRefusedWhenItCannotRun(t *testing.T) {
	r := handoffTest(t)
	refused := func(what, id, want string) {
		t.Helper()
		before := len(r.launches())
		if res := r.retry(t, id); res.Err != want || !res.Refused {
			t.Fatalf("a retry %s: %+v, want %q", what, res, want)
		}
		if ran := r.launches()[before:]; len(ran) != 0 {
			t.Fatalf("a retry %s ran %q", what, ran)
		}
	}
	refused("of no record", "0123456789ab", notOnList)

	// Another agent did not start: its record has no account to try again.
	id := r.failed(t, nil)
	refused("of a hand off to another agent", id, "Only a switch to another account is tried again. Hand off again.")
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the dismiss: %+v", res)
	}

	id = r.failedMove(t, "claude ended at once (exit 1)", proto.HandoffAfter)
	r.rests()
	refused("with an agent in the pane", id, agentRuns)
	r.deadPane()
	r.tmuxLists(false)
	refused("of a pane that runs a command now", id, "Something still runs in this pane. Stop it in the terminal, then start again.")
	r.tmuxLists(true)

	// The account holds the session's login by now.
	signedIn(t, filepath.Join(r.work, ".claude.json"), "alice@home.example", "a1")
	refused("to an account of the same login", id, "Same login as default. The limits are the same. Sign work in to another login: Machine › Accounts.")
	signedIn(t, filepath.Join(r.work, ".claude.json"), "alice@work.example", "a2")

	// While a try runs, a second one starts nothing.
	paneWord = func(accounts.Move) (string, string) { return "", "" }
	if res := r.retry(t, id); res.Err != "" {
		t.Fatalf("the retry: %+v", res)
	}
	refused("while a try runs", id, handOffRuns)
	if err := os.WriteFile(r.lastMove(t).Up, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the try ends", func() bool { got := r.records(); return len(got) == 1 && got[0].Step == 3 })
}

// handOffLines are the lines of the standard error said that tell of a hand
// off, each without what they all begin with.
func handOffLines(t *testing.T, said, begin string) []string {
	t.Helper()
	var out []string
	for line := range strings.Lines(said) {
		if strings.ContainsAny(strings.TrimSuffix(line, "\n"), "\x1b\r") || !strings.HasPrefix(line, "matchblox: ") {
			t.Errorf("the standard error has the line %q", line)
		}
		if rest, ok := strings.CutPrefix(line, "matchblox: hand off "); ok {
			if rest, ok = strings.CutPrefix(rest, begin); !ok {
				t.Errorf("the line %q does not begin with %q", line, begin)
			}
			out = append(out, strings.TrimSuffix(rest, "\n"))
		}
	}
	return out
}

// Hostile: a session's name comes from a session. One with a line break or
// an escape sequence is one line of the log all the same.
func TestAHandOffWritesItsSteps(t *testing.T) {
	const name, shown = "hearth\napi\x1b[2J", "hearthapi[2J"
	rig := func() *handoffRig {
		r := handoffTest(t)
		snap := moveSnap()
		snap.Sessions[0].Name = name
		r.s.publish(snap, func(state.Doc) {})
		return r
	}
	toWork := `{"agent":"claude","account":"work","when":"after"}`

	r := rig()
	said := stderrOf(t, func() {
		started(t, r.handOff(t, "%1", toWork))
		r.ended(t, "%1")
	})
	if got, want := handOffLines(t, said, shown+" (%1) to claude on work: "), []string{"starts", "step 1", "step 2", "step 3", "done"}; !slices.Equal(got, want) {
		t.Errorf("a switch to another account wrote %q, want %q", got, want)
	}

	r = rig()
	said = stderrOf(t, func() {
		started(t, r.handOff(t, "%1", toCodex))
		r.ended(t, "%1")
	})
	if got, want := handOffLines(t, said, shown+" (%1) to codex on default: "), []string{"starts", "step 1", "step 2", "step 3", "done"}; !slices.Equal(got, want) {
		t.Errorf("a hand off to another agent wrote %q, want %q", got, want)
	}
	// Its switch is done, and then the new agent does not show.
	said = stderrOf(t, func() {
		r.deadPane()
		r.s.watchHandoffs(time.Now())
	})
	if got, want := handOffLines(t, said, shown+" (%1) to codex on default: "), []string{"failed: " + codexDidNotStart}; !slices.Equal(got, want) {
		t.Errorf("a new agent that did not start wrote %q, want %q", got, want)
	}

	r = rig()
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
	var id string
	said = stderrOf(t, func() {
		id = started(t, r.handOff(t, "%1", toWork))
		r.ended(t, "%1")
	})
	failed := "failed: " + shown + " did not start on work: claude ended at once (exit 1)."
	if got, want := handOffLines(t, said, shown+" (%1) to claude on work: "), []string{"starts", "step 1", failed}; !slices.Equal(got, want) {
		t.Errorf("a switch that failed wrote %q, want %q", got, want)
	}
	r.deadPane()
	said = stderrOf(t, func() {
		if res := r.retry(t, id); res.Err != "" {
			t.Fatalf("the retry: %+v", res)
		}
		eventually(t, "the second try failed", func() bool { got := r.records(); return len(got) == 1 && got[0].Step == 3 })
	})
	if got, want := handOffLines(t, said, shown+" (%1) to claude on work: "), []string{"tries again", failed}; !slices.Equal(got, want) {
		t.Errorf("a second try wrote %q, want %q", got, want)
	}
	said = stderrOf(t, func() {
		if res := r.restart(t, id); res.Err != "" {
			t.Fatalf("the restart: %+v", res)
		}
	})
	if got, want := handOffLines(t, said, shown+" (%1) to claude on default: "), []string{"starts again", "done"}; !slices.Equal(got, want) {
		t.Errorf("a start on the old account wrote %q, want %q", got, want)
	}
}

func TestRestartStartsTheOldAgentAgain(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*handoffRig, *sample.Session)
		want   func(*handoffRig) []string
	}{
		"on the default account": {
			want: func(*handoffRig) []string {
				return []string{"env", "-u", "CLAUDE_CONFIG_DIR", "claude", "--resume", moveID, "--name", "work"}
			},
		},
		"on an account": {
			change: func(r *handoffRig, x *sample.Session) { x.AccountDir = r.work },
			want: func(r *handoffRig) []string {
				return slices.Concat(accounts.EnvArgv("claude", r.work, false), []string{"claude", "--resume", moveID, "--name", "work"})
			},
		},
		"with no conversation": {
			change: func(_ *handoffRig, x *sample.Session) { x.SessionID = "" },
			want: func(*handoffRig) []string {
				return []string{"env", "-u", "CLAUDE_CONFIG_DIR", "claude", "--name", "work"}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := handoffTest(t)
			id := r.failed(t, func(x *sample.Session) {
				if c.change != nil {
					c.change(r, x)
				}
			})
			before := len(r.launches())
			if res := r.restart(t, id); res.Err != "" {
				t.Fatalf("the restart: %+v", res)
			}
			ran := r.launches()[before:]
			want := c.want(r)
			if len(ran) != 1 || len(ran[0]) < len(want) || !slices.Equal(ran[0][len(ran[0])-len(want):], want) {
				t.Fatalf("ran %q, want one respawn that ends with %q", ran, want)
			}
			if i := slices.Index(ran[0], "-c"); !slices.Contains(ran[0], "respawn-pane") || !slices.Contains(ran[0], "%1") || i < 0 || ran[0][i+1] != "/work/app" {
				t.Fatalf("ran %q, want a respawn of %%1 in /work/app", ran[0])
			}
			if got := r.records(); len(got) != 0 {
				t.Fatalf("the records after the restart = %+v", got)
			}
			// The record is gone: a second tap starts nothing.
			if res := r.restart(t, id); res.Err != notOnList || len(r.launches()) != before+1 {
				t.Fatalf("a second restart: %+v", res)
			}
		})
	}
}

func TestRestartIsRefusedWhileAnAgentRuns(t *testing.T) {
	r := handoffTest(t)
	refused := func(what, id, want string) {
		t.Helper()
		before := len(r.launches())
		if res := r.restart(t, id); res.Err != want || !res.Refused {
			t.Fatalf("a restart %s: %+v, want %q", what, res, want)
		}
		if ran := r.launches()[before:]; len(ran) != 0 {
			t.Fatalf("a restart %s ran %q", what, ran)
		}
	}
	// A move that failed, and then an agent the builder started there.
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
	id := started(t, r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now"}`))
	r.ended(t, "%1")
	r.rests()
	refused("of a move that failed, with an agent in the pane", id, agentRuns)
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the dismiss: %+v", res)
	}

	// A start that failed, and then an agent the builder started there.
	id = r.failed(t, nil)
	r.newAgent()
	refused("with an agent in the pane", id, agentRuns)
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the dismiss: %+v", res)
	}

	// A hand off that still runs: its new agent may be on its way.
	r.rests()
	id = r.recordIn3(t)
	r.emptyPane()
	refused("of a hand off that runs", id, handOffRuns)
}

func TestRestartOfAnUnknownIdIsRefused(t *testing.T) {
	r := handoffTest(t)
	phone := r.pocket(t) // the list it got has no hand off
	id := r.failed(t, nil)
	before := len(r.launches())
	other, _ := r.s.sessionAt("%2")
	for name, res := range map[string]proto.Result{
		"an id of no record":             r.restart(t, "0123456789ab"),
		"the id of a session":            r.restart(t, sample.PhoneID(other)),
		"an id that is no phone id":      r.restart(t, "%1"),
		"a record the phone did not get": r.s.chatAct(t.Context(), phone, pocketDevice, proto.Act{ID: id, RecID: proto.ChatRestartAct}),
	} {
		if res.Err != notOnList || !res.Refused {
			t.Errorf("%s: %+v, want %q", name, res, notOnList)
		}
	}
	if res := r.s.chatAct(t.Context(), phone, "ba9876543210", proto.Act{ID: id, RecID: proto.ChatRestartAct}); res.Err != notPaired {
		t.Errorf("a phone that is not paired: %+v, want %q", res, notPaired)
	}
	if ran := r.launches()[before:]; len(ran) != 0 {
		t.Fatalf("ran %q", ran)
	}
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("the record changed: %+v", got)
	}
}

func TestAFailedRecordIsDismissed(t *testing.T) {
	r := handoffTest(t)
	id := r.failed(t, nil)
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the dismiss of a failed record: %+v", res)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the dismiss = %+v", got)
	}

	// A sample that did not read tmux drops no record.
	r.rests()
	id = r.failed(t, nil)
	r.s.publish(sample.Snapshot{At: night0, Errors: []string{"tmux: no answer"}}, func(state.Doc) {})
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("after a sample that missed: %+v", got)
	}
	// The pane is gone from tmux: its record goes too.
	snap := moveSnap()
	snap.Sessions, snap.Panes = snap.Sessions[1:], snap.Panes[1:]
	r.s.publish(snap, func(state.Doc) {})
	r.s.watchHandoffs(time.Now())
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the pane is gone = %+v", got)
	}
	if _, ok := r.s.handoffPane(id); ok {
		t.Error("the record of a pane that is gone still names it")
	}
}

func TestTheTerminalOpensOnAFailedHandOff(t *testing.T) {
	r := handoffTest(t)
	id := r.recordIn3(t)
	r.deadPane()
	// It did not fail yet: the id names no session, as before.
	if _, err := r.s.paneOfPhoneID(id); !errors.Is(err, errNotListed) {
		t.Fatalf("a terminal open before the hand off failed: %v", err)
	}
	r.s.watchHandoffs(time.Now())
	x, err := r.s.paneOfPhoneID(id)
	if err != nil || x.Pane != "%1" || x.Name != "work" || x.PID != 0 {
		t.Fatalf("the pane of a failed hand off = %+v, %v", x, err)
	}
	if _, err := r.s.paneOfPhoneID("0123456789ab"); !errors.Is(err, errNotListed) {
		t.Errorf("an id of no record: %v", err)
	}
	// The pane is gone: there is no terminal to open.
	snap := moveSnap()
	snap.Sessions, snap.Panes = snap.Sessions[1:], snap.Panes[1:]
	r.s.publish(snap, func(state.Doc) {})
	if _, err := r.s.paneOfPhoneID(id); !errors.Is(err, errNotListed) {
		t.Errorf("a terminal open of a pane that is gone: %v", err)
	}
}

// keeps records what the service asks tmux to keep of a pane after its
// command ends.
func (r *handoffRig) keeps() *[]string {
	var asked []string
	r.s.KeepPane = func(pane string, on bool) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		asked = append(asked, fmt.Sprintf("%s %t", pane, on))
		return nil
	}
	return &asked
}

func TestAHandOffKeepsThePaneOfAStartThatFails(t *testing.T) {
	r := handoffTest(t)
	asked := r.keeps()
	r.recordIn3(t)
	if got := *asked; !slices.Equal(got, []string{"%1 true"}) {
		t.Fatalf("before the new agent is seen, the pane's keep = %q", got)
	}
	r.newAgent()
	r.s.watchHandoffs(time.Now())
	if got := *asked; !slices.Equal(got, []string{"%1 true", "%1 false"}) {
		t.Fatalf("after the new agent is seen, the pane's keep = %q", got)
	}
}

func TestARefusedHandOffKeepsNoPane(t *testing.T) {
	r := handoffTest(t)
	asked := r.keeps()
	r.handOff(t, "%1", `{"agent":"claude","account":"spare","when":"after"}`)
	if got := *asked; len(got) != 0 {
		t.Fatalf("the pane's keep = %q, want none", got)
	}
}

func TestAFailedRecordGoesAfterAnHour(t *testing.T) {
	r := handoffTest(t)
	now := night0
	r.s.Now = func() time.Time { return now }
	asked := r.keeps()
	id := r.recordIn3(t)
	r.deadPane()
	r.s.watchHandoffs(now)
	if got := r.records(); len(got) != 1 || got[0].Err != codexDidNotStart {
		t.Fatalf("the failed record: %+v", got)
	}
	r.s.watchHandoffs(now.Add(time.Hour - time.Second))
	if got := r.records(); len(got) != 1 {
		t.Fatalf("at 59 min 59 s: %+v", got)
	}
	r.s.watchHandoffs(now.Add(time.Hour))
	if got := r.records(); len(got) != 0 {
		t.Fatalf("at 1 h: %+v", got)
	}
	if _, ok := r.s.failedHandoffPane(id); ok {
		t.Error("a terminal still opens on the record that is gone")
	}
	if got := *asked; !slices.Equal(got, []string{"%1 true", "%1 false"}) {
		t.Errorf("the pane's keep = %q", got)
	}
}

func TestAFarHandOffGoesOnWhenThePhoneLeaves(t *testing.T) {
	rig := newPhoneRig(t, nil, working(viewAPI))
	pairPocket(t, rig.desk.Home)
	p := readPhone(helloOver(t, rig.desk, 0, chatHello))
	eventually(t, "the phone lists the session", func() bool { return len(p.views()) == 1 })
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	a := proto.Act{RecID: proto.ChatHandoffAct, ID: sample.PhoneID(viewAPI), Host: "build-box", Text: toCodex}
	if got := rig.desk.chatAct(gone, &client{phone: true}, pocketDevice, a); strings.Contains(got.Err, "the desk stopped") {
		t.Fatalf("the relay ended with the phone's request: %q", got.Err)
	}
}

// tmuxLists makes tmux list %1 now, dead or with a command that runs.
func (r *handoffRig) tmuxLists(dead bool) {
	r.s.TmuxOut = func(argv []string) (string, error) {
		if !slices.Contains(argv, "list-panes") {
			return "", nil
		}
		return paneLine("%1", "app:1.1", 901, "/dev/pts/9", dead), nil
	}
}

func TestRestartAfterAMissedSampleIsRefused(t *testing.T) {
	const unread = "The host could not read its sessions just now. Try again."
	r := handoffTest(t)
	refused := func(what, id, want string) {
		t.Helper()
		before := len(r.launches())
		if res := r.restart(t, id); res.Err != want || !res.Refused {
			t.Fatalf("a restart %s: %+v, want %q", what, res, want)
		}
		if ran := r.launches()[before:]; len(ran) != 0 {
			t.Fatalf("a restart %s ran %q", what, ran)
		}
	}
	// A move that failed, and one sample that missed.
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
	id := started(t, r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now"}`))
	r.ended(t, "%1")
	r.rests()
	r.s.publish(sample.Snapshot{At: night0, Errors: []string{"tmux: no answer"}}, func(state.Doc) {})
	refused("after a sample that missed", id, unread)
	if got := r.records(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("the refused restart changed the record: %+v", got)
	}
	r.rests()
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the dismiss: %+v", res)
	}

	// A start that failed, and a command that came up in the pane since the
	// last sample: the restart reads the pane first.
	id = r.failed(t, nil)
	r.tmuxLists(false)
	refused("of a pane that runs a command now", id, "Something still runs in this pane. Stop it in the terminal, then start again.")
	r.tmuxLists(true)
	before := len(r.launches())
	if res := r.restart(t, id); res.Err != "" {
		t.Fatalf("a restart of a pane whose command ended: %+v", res)
	}
	if ran := r.launches()[before:]; len(ran) != 1 || !slices.Contains(ran[0], "respawn-pane") {
		t.Fatalf("ran %q, want one respawn", ran)
	}
}

func TestAReplacedFailedRecordGivesItsPaneBack(t *testing.T) {
	r := handoffTest(t)
	asked := r.keeps()
	r.failed(t, nil)
	if got := *asked; !slices.Equal(got, []string{"%1 true"}) {
		t.Fatalf("the failed record's keep = %q", got)
	}
	// The builder started Codex there, and hands it off before the next look.
	snap := moveSnap()
	snap.Sessions[0].Agent, snap.Sessions[0].PID, snap.Sessions[0].SessionID = "codex", 201, "c1"
	snap.Sessions[0].Busy, snap.Sessions[0].Status = true, "busy"
	r.s.publish(snap, func(state.Doc) {})
	id := started(t, r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"after"}`))
	if got := *asked; !slices.Equal(got, []string{"%1 true", "%1 false"}) {
		t.Fatalf("after the failed record was replaced, the pane's keep = %q", got)
	}
	if res := r.cancel(t, id); res.Err != "" {
		t.Fatalf("the cancel: %+v", res)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records = %+v", got)
	}
	if got := *asked; got[len(got)-1] != "%1 false" {
		t.Fatalf("at the end the pane's keep = %q", got)
	}
}

func TestAServiceThatStartsGivesKeptPanesBack(t *testing.T) {
	r := handoffTest(t)
	r.recordIn3(t)
	r.s.mu.Lock()
	doc := r.s.cur
	r.s.mu.Unlock()
	if err := state.Write(r.s.StatePath, doc); err != nil {
		t.Fatal(err)
	}

	again := newTest(t, time.Hour)
	again.Home, again.StatePath = r.home, r.s.StatePath
	var mu sync.Mutex
	var asked []string
	again.KeepPane = func(pane string, on bool) error {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, fmt.Sprintf("%s %t", pane, on))
		return nil
	}
	run(t, again)
	eventually(t, "first sample of the new service", func() bool { return !again.State().At.IsZero() })
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"%1 false"}) {
		t.Fatalf("the new service asked %q, want one unset of %%1", asked)
	}
}

func TestAWaitingHandOffOfARelayThatNamesNoPhoneIsRefused(t *testing.T) {
	const noPhone = "The desk did not say which phone hands off. Update matchblox on the desk."
	r := handoffTest(t)
	x, _ := r.s.sessionAt("%1")
	// A desk of the release before names the phone in Phone only.
	a := proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Person: true, Confirm: "y", Phone: pocketDevice}
	for name, c := range map[string]struct {
		works bool
		text  string
	}{
		"after this turn, mid-turn": {true, toCodex},
		"now, mid-turn":             {true, toCodexNow},
		"at rest":                   {false, toCodex},
	} {
		if r.rests(); c.works {
			r.works()
		}
		a.Text = c.text
		if res := r.s.chatAct(t.Context(), r.desk, "", a); res.Err != noPhone || !res.Refused || res.Body != nil {
			t.Errorf("%s: %+v, want %q", name, res, noPhone)
		}
	}
	r.rests()
	r.untouched(t)
}

func TestAHandOffDuringAConsoleSwitchIsRefused(t *testing.T) {
	r := handoffTest(t)
	release := r.holdPane(t)
	// The console's move has no record refresh: nothing marks the pane.
	console := make(chan proto.Result, 1)
	go func() { console <- r.s.act(t.Context(), moveTo(t, "%1", "work")) }()
	within(t, r.entered, "the console's respawn")

	if res := r.handOff(t, "%1", toCodexNow); res.Err != switchingNow || !res.Refused || res.Body != nil {
		t.Fatalf("a hand off during the console's switch: %+v, want %q", res, switchingNow)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the refused hand off left %+v", got)
	}
	if res := r.s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff})); res.Err != switchingNow {
		t.Fatalf("a second console switch: %+v, want %q", res, switchingNow)
	}
	release()
	if res := within(t, console, "the console's switch"); res.Err != "" {
		t.Fatalf("the console's switch: %+v", res)
	}
	respawns := 0
	for _, argv := range r.launches() {
		if slices.Contains(argv, "respawn-pane") {
			respawns++
		}
	}
	if respawns != 1 {
		t.Fatalf("%d respawns of the pane, want 1: %q", respawns, r.launches())
	}
	// The switch is over: the pane takes a hand off again.
	r.rests()
	if res := r.handOff(t, "%1", toCodexNow); res.Err == switchingNow {
		t.Fatalf("a hand off after the console's switch: %+v", res)
	} else if res.Err == "" {
		r.ended(t, "%1")
	}
}

func TestAnAgentSeenAfterTheLimitEndsTheRecord(t *testing.T) {
	r := handoffTest(t)
	now := night0
	r.s.Now = func() time.Time { return now }
	asked := r.keeps()
	r.recordIn3(t)
	r.emptyPane()
	r.s.watchHandoffs(now.Add(60 * time.Second))
	if got := r.records(); len(got) != 1 || got[0].Err != codexDidNotStart {
		t.Fatalf("at 60 s: %+v, want the error %q", got, codexDidNotStart)
	}
	// Codex shows at 70 s: the row is its own, with no failure on it.
	r.newAgent()
	r.s.watchHandoffs(now.Add(70 * time.Second))
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the agent is seen = %+v", got)
	}
	if got := *asked; !slices.Equal(got, []string{"%1 true", "%1 false"}) {
		t.Fatalf("the pane's keep = %q", got)
	}
}

func TestTheConsolesSwitchNamesAWaitingHandOff(t *testing.T) {
	const waits = "work hands off to Codex after this turn, from the app: drop it there, or wait"
	r := handoffTest(t)
	r.works()
	id := started(t, r.handOff(t, "%1", toCodex))
	toCursor := switchAct(t, "%1", proto.SwitchAgent{Agent: "cursor-agent", Handoff: proto.DefaultHandoff, Anyway: true})
	if res := r.s.act(t.Context(), toCursor); res.Err != waits || !res.Refused {
		t.Fatalf("the console's switch while a hand off waits: %+v, want %q", res, waits)
	}
	if got, ran := r.records(), r.launches(); len(got) != 1 || got[0].ID != id || got[0].Step != 0 || len(ran) != 0 {
		t.Fatalf("the refused switch changed the hand off: %+v, ran %q", got, ran)
	}
	// Past its wait, the hand off is a switch that runs.
	r.rests()
	release := r.holdPane(t)
	r.s.restWork(t.Context(), time.Now())
	within(t, r.entered, "respawn")
	if res := r.s.act(t.Context(), toCursor); res.Err != switchingNow {
		t.Fatalf("the console's switch while the hand off runs: %+v, want %q", res, switchingNow)
	}
	release()
	r.ended(t, "%1")
}

func TestCancelWithTheAnswersIdBeforeAList(t *testing.T) {
	r := handoffTest(t)
	phone := r.pocket(t) // the list it got has no hand off
	r.works()
	x, _ := r.s.sessionAt("%1")
	id := started(t, r.s.chatAct(t.Context(), phone, pocketDevice, proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Confirm: "y", Text: toCodex}))
	if res := r.s.chatAct(t.Context(), phone, pocketDevice, proto.Act{ID: id, RecID: proto.ChatHandoffCancelAct}); res.Err != "" {
		t.Fatalf("the cancel with the id of the answer: %+v", res)
	}
	if got := r.records(); len(got) != 0 {
		t.Fatalf("the records after the cancel = %+v", got)
	}
}

func TestAHandOffAtRestTakesNoModeAndNoLine(t *testing.T) {
	r := handoffTest(t)
	chainUp(r.s, "%1", "%2")
	// At rest the pane takes a line: only the hand off keeps it away.
	r.s.TmuxOut = func(argv []string) (string, error) {
		if slices.Contains(argv, "#{pane_in_mode}") {
			return "0\n", nil
		}
		return "", nil
	}
	if why, err := r.s.peerWait("%1", moveSnap().Sessions[0]); why != "" || err != nil {
		t.Fatalf("the pane takes no line in this rig: %q, %v", why, err)
	}
	r.works()
	x, _ := r.s.sessionAt("%1")
	if res := r.s.pickMode(t.Context(), x, "plan", picker{}); res.Err != "" || queuedOn(r.s, "%1").mode != "plan" {
		t.Fatalf("the mode pick mid-turn: %+v", res)
	}
	r.s.mu.Lock()
	err := r.s.chainsLocked().PostLine(memberOf(x), chains.Item{From: chains.Member{SessionID: "s2", Pane: "%2"}, Text: "[busy] hi", At: night0})
	r.s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	id := started(t, r.handOff(t, "%1", toCodex))

	r.rests()
	r.s.restWork(t.Context(), night0)
	r.ended(t, "%1")
	ran := r.launches()
	if len(ran) != 1 || !slices.Contains(ran[0], "respawn-pane") || !slices.Contains(ran[0], "codex") {
		t.Fatalf("ran %q, want only the launch of Codex: no key and no line for the old agent", ran)
	}
	if next, failed := nextOf(r.s, x); failed != "" {
		t.Fatalf("the mode pick ran on the pane in the hand off: next %q, failed %q", next, failed)
	}
	if got := r.records(); len(got) != 1 || got[0].ID != id || got[0].Step != 3 || got[0].Err != "" {
		t.Fatalf("the record = %+v", got)
	}
}

func TestANoteOnAMoveIsRefused(t *testing.T) {
	const noNote = "A move carries no note."
	r := handoffTest(t)
	res := r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now","note":"Check the test first"}`)
	if res.Err != noNote || !res.Refused || res.Body != nil {
		t.Fatalf("a move with a note: %+v, want %q", res, noNote)
	}
	r.untouched(t)
	// To another agent the note goes, and the move goes without one.
	started(t, r.handOff(t, "%1", `{"agent":"claude","account":"work","when":"now"}`))
	r.ended(t, "%1")
}

// A restart is a start by matchblox: the agent's pushes wait for the review
// as before, and it reads its brief.
func TestARestartedAgentKeepsItsHoldAndItsBrief(t *testing.T) {
	r := handoffTest(t)
	bundle := filepath.Join(r.s.matchContextRoot(), "match-1")
	id := r.failed(t, func(x *sample.Session) { x.MatchContext = filepath.Join(bundle, "awareness.md") })
	before := len(r.launches())
	if res := r.restart(t, id); res.Err != "" {
		t.Fatalf("the restart: %+v", res)
	}
	ran := r.launches()[before:]
	if len(ran) != 1 {
		t.Fatalf("ran %q, want one respawn", ran)
	}
	line := strings.Join(ran[0], " ")
	hold, _ := r.s.holdEnv(bundle)
	if len(hold) == 0 {
		t.Fatal("the rig gives no hold to compare with")
	}
	for _, want := range append(hold, matchContextEnv+"="+filepath.Join(bundle, "awareness.md"), "--add-dir "+bundle, "--append-system-prompt "+matchBootstrap(bundle)) {
		if !strings.Contains(line, want) {
			t.Errorf("the restart ran %q, without %q", line, want)
		}
	}
}
