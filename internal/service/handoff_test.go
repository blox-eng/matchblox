package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/state"
)

const asksFirst = "Answer the session's prompt before handing off."

// handoffRig is destinationsTest's rig with Codex signed in, every change
// of a hand off's record kept in order, and each step a pane runs kept
// too. With hold, a step waits in the pane until the test lets it go.
type handoffRig struct {
	s                 *Service
	home, work, spare string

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
	r := &handoffRig{entered: make(chan struct{}, 8)}
	r.s, r.home, r.work, r.spare = destinationsTest(t)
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

// handOff sends the desk's chat-handoff for the session in pane.
func (r *handoffRig) handOff(t *testing.T, pane, text string) proto.Result {
	t.Helper()
	x, ok := r.s.sessionAt(pane)
	if !ok {
		t.Fatalf("no session in %s", pane)
	}
	return r.s.chatAct(t.Context(), &client{relay: true}, "", proto.Act{
		ID: sample.PhoneID(x), RecID: proto.ChatHandoffAct, Person: true, Confirm: "y", Text: text,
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
	for name, word := range map[string]func(accounts.Move) (string, string){
		"the pane says it copied": func(m accounts.Move) (string, string) {
			if err := os.WriteFile(m.Copied, nil, 0o600); err != nil {
				return m.Report, err.Error()
			}
			return m.Up, ""
		},
		"a pane that only says it is up": func(m accounts.Move) (string, string) { return m.Up, "" },
	} {
		t.Run(name, func(t *testing.T) {
			r := handoffTest(t)
			paneWord = word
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
		})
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
	if res.Err != "the same login: the limits are the same" || !res.Refused || res.Body != nil {
		t.Fatalf("%+v", res)
	}
	r.untouched(t)

	for text, want := range map[string]string{
		`{"agent":"claude","account":"nope","when":"now"}`:      "Choose a destination agent and account.",
		`{"agent":"claude","account":"default","when":"now"}`:   "Choose a destination agent and account.",
		`{"agent":"codex","account":"work","when":"now"}`:       "Not signed in.",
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
		if res := r.handOff(t, "%1", text); res.Err != asksFirst || !res.Refused {
			t.Errorf("%s: %+v, want %q", text, res, asksFirst)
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
