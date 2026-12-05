package service

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func holdsTest(t *testing.T, sessions ...sample.Session) (*Service, *[][]string) {
	t.Helper()
	s := newTest(t, time.Hour)
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Holds = hs
	var ran [][]string
	s.Actions.Run = func(argv []string) error { ran = append(ran, argv); return nil }
	s.publish(sample.Snapshot{At: time.Now(), Sessions: sessions}, func(state.Doc) {})
	return s, &ran
}

func flint() sample.Session {
	return sample.Session{PID: 9, Start: 3, Pane: "%3", Name: "flint", SessionID: "s1", Status: "busy", Busy: true}
}

func TestParkTogglesAndRefusesMessages(t *testing.T) {
	s, ran := holdsTest(t, flint())
	ctx := t.Context()
	if res := s.act(ctx, proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 1 || h[0].SessionID != "s1" || h[0].By != holds.ByYou || h[0].Pane != "%3" {
		t.Fatalf("holds %+v", h)
	}
	res := s.act(ctx, proto.Act{RecID: "message:%3", Which: "secondary", Confirm: "y", Text: "go", FromPlaced: true})
	if res.Err != "flint is parked: z lets it go" {
		t.Fatalf("err %q", res.Err)
	}
	if len(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
	if res := s.act(ctx, proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 0 {
		t.Fatalf("still held %+v", h)
	}
}

func TestHoldFollowsTheSessionNotThePane(t *testing.T) {
	s, _ := holdsTest(t, flint())
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	now := time.Now()
	s.Now = func() time.Time { return now }
	other := sample.Session{PID: 12, Pane: "%3", Name: "other", SessionID: "s2", Status: "idle"}
	s.publish(sample.Snapshot{At: now, Sessions: []sample.Session{other}}, func(state.Doc) {})
	if _, held := s.heldOf("s2"); held {
		t.Fatal("the new agent in the pane is held")
	}
	if err := s.messageable("%3", 12); err != nil {
		t.Fatalf("new agent refused: %v", err)
	}
	if h := s.State().Holds; len(h) != 1 || h[0].SessionID != "s1" {
		t.Fatalf("holds %+v", h)
	}
	now = now.Add(holds.GoneFor)
	s.publish(sample.Snapshot{At: now, Sessions: []sample.Session{other}}, func(state.Doc) {})
	if h := s.State().Holds; len(h) != 0 {
		t.Fatalf("gone for 24 h, still held: %+v", h)
	}
}

func TestStokerHoldQueuesOneMessage(t *testing.T) {
	s, ran := holdsTest(t, flint())
	res := s.act(t.Context(), proto.Act{RecID: "hold:%3", Confirm: "y", Text: "not priority"})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	want := [][]string{
		{"tmux", "send-keys", "-t", "%3", "-l", "--", "finish this step, then stop and wait"},
		{"tmux", "send-keys", "-t", "%3", "Enter"},
	}
	if fmt.Sprint(*ran) != fmt.Sprint(want) {
		t.Fatalf("ran %q", *ran)
	}
	h, ok := s.Holds.Of("s1")
	if !ok || h.By != holds.ByStoker || h.Why != "not priority" {
		t.Fatalf("hold %+v %v", h, ok)
	}
	if err := s.messageable("%3", 9); err == nil || err.Error() != "flint is held by the stoker: z lets it go" {
		t.Fatalf("err %v", err)
	}
	*ran = nil
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "release:%3", Confirm: "y"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	want = [][]string{
		{"tmux", "send-keys", "-t", "%3", "-l", "--", "carry on"},
		{"tmux", "send-keys", "-t", "%3", "Enter"},
	}
	if fmt.Sprint(*ran) != fmt.Sprint(want) {
		t.Fatalf("release ran %q", *ran)
	}
	if _, ok := s.Holds.Of("s1"); ok {
		t.Fatal("still held")
	}
}

func TestReleaseOfAParkSendsNothing(t *testing.T) {
	s, ran := holdsTest(t, flint())
	s.act(t.Context(), proto.Act{Console: true, RecID: "park:%3"})
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "release:%3", Confirm: "y"}); res.Err != "" || len(*ran) != 0 {
		t.Fatalf("%+v %q", res, *ran)
	}
	if len(s.Holds.List()) != 0 {
		t.Fatal("still parked")
	}
}

// TestParkACursorSessionJoinedByItsHook: Cursor's sampler has no session
// file; its hooks name the chat. After a turn, z parks that chat.
func TestParkACursorSessionJoinedByItsHook(t *testing.T) {
	cur := sample.Session{PID: 9, Start: 3, Pane: "%3", Name: "cur", Agent: sample.CursorAgent, Status: "idle"}
	s, _ := holdsTest(t, cur)
	s.Hook(hooks.Event{Name: "Stop", Agent: hooks.CursorAgent, SessionID: "chat1", Pane: "%3", At: time.Now()})
	if x, ok := s.sessionAt("%3"); !ok || x.SessionID != "chat1" {
		t.Fatalf("session %+v, want chat1 from its hook", x)
	}
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 1 || h[0].SessionID != "chat1" || h[0].By != holds.ByYou {
		t.Fatalf("holds %+v", h)
	}
}

// TestAParkedSessionThatLosesItsIDStaysParked: a Codex session's id comes
// from a rollout the sampler can lose sight of (two Codex in a directory,
// a /new). While the pane's session has no id, the builder's park on that
// pane still refuses messages, as the console still shows it parked.
func TestAParkedSessionThatLosesItsIDStaysParked(t *testing.T) {
	cx := flint()
	cx.Agent = "codex"
	s, ran := holdsTest(t, cx)
	ctx := t.Context()
	if res := s.act(ctx, proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	cx.SessionID = ""
	s.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{cx}}, func(state.Doc) {})
	res := s.act(ctx, proto.Act{RecID: "message:%3", Which: "secondary", Confirm: "y", Text: "go", FromPlaced: true})
	if res.Err != "flint is parked: z lets it go" || len(*ran) != 0 {
		t.Fatalf("err %q, ran %q: a parked pane took a message once its id was lost", res.Err, *ran)
	}
}

// TestParkACodexSessionWithNoIDParksThePane: a Codex session that is not
// measured has no rollout id (two Codex in its directory, a /new). z parks
// that pane anyway. A later sample that sees an id moves the hold onto it.
func TestParkACodexSessionWithNoIDParksThePane(t *testing.T) {
	cx := flint()
	cx.Agent, cx.SessionID, cx.Context = "codex", "", "unmeasured"
	s, ran := holdsTest(t, cx)
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 1 || h[0].Pane != "%3" || h[0].By != holds.ByYou || !h[0].Rebind || h[0].SessionID != parkPendingID("%3") {
		t.Fatalf("holds %+v", h)
	}
	res := s.act(t.Context(), proto.Act{RecID: "message:%3", Which: "secondary", Confirm: "y", Text: "go", FromPlaced: true})
	if res.Err != "flint is parked: z lets it go" || len(*ran) != 0 {
		t.Fatalf("err %q, ran %q", res.Err, *ran)
	}
	cx.SessionID = "s1"
	s.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{cx}}, func(state.Doc) {})
	if h := s.State().Holds; len(h) != 1 || h[0].SessionID != "s1" || h[0].Rebind {
		t.Fatalf("after the id %+v", h)
	}
}

// snoozeTest is holdsTest on a clock the test moves.
func snoozeTest(t *testing.T, sessions ...sample.Session) (*Service, *pushClock) {
	t.Helper()
	s, _ := holdsTest(t, sessions...)
	c := &pushClock{t: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
	s.Now = c.now
	return s, c
}

func TestSnoozeActHoldsAndLifts(t *testing.T) {
	s, c := snoozeTest(t, flint())
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "snooze:%3", Text: "15m"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	h := s.State().Holds
	if len(h) != 1 || h[0].By != holds.ByYou || !h[0].Until.Equal(c.now().Add(15*time.Minute)) {
		t.Fatalf("holds %+v, want yours until 15 min from now", h)
	}
	c.add(15 * time.Minute)
	s.publish(sample.Snapshot{At: c.now(), Sessions: []sample.Session{flint()}}, func(state.Doc) {})
	if h := s.State().Holds; len(h) != 0 {
		t.Fatalf("still held after 15 min: %+v", h)
	}
}

func TestSnoozeTakesOnlyItsThreeLengths(t *testing.T) {
	s, _ := snoozeTest(t, flint())
	for _, text := range []string{"", "2h", "15", "off"} {
		res := s.act(t.Context(), proto.Act{Console: true, RecID: "snooze:%3", Text: text})
		if res.Err != "Snooze takes 15m, 1h or asks" {
			t.Fatalf("snooze %q: err %q", text, res.Err)
		}
	}
	if h := s.State().Holds; len(h) != 0 {
		t.Fatalf("held %+v", h)
	}
}

func TestSnoozeReplacesTheEndOfYourHold(t *testing.T) {
	s, c := snoozeTest(t, flint())
	ctx := t.Context()
	if res := s.act(ctx, proto.Act{Console: true, RecID: "park:%3"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := s.act(ctx, proto.Act{Console: true, RecID: "snooze:%3", Text: "1h"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 1 || !h[0].Until.Equal(c.now().Add(time.Hour)) {
		t.Fatalf("holds %+v, want one until 1 h from now", h)
	}
	if res := s.act(ctx, proto.Act{Console: true, RecID: "snooze:%3", Text: "asks"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if h := s.State().Holds; len(h) != 1 || !h[0].Until.IsZero() || !h[0].UntilAsks {
		t.Fatalf("holds %+v, want one until it asks", h)
	}
}

func TestSnoozeRefusesTheStokersHold(t *testing.T) {
	s, _ := snoozeTest(t, flint())
	if err := s.Holds.Set(holds.Hold{SessionID: "s1", Pane: "%3", Name: "flint", By: holds.ByStoker, Why: "not now"}); err != nil {
		t.Fatal(err)
	}
	res := s.act(t.Context(), proto.Act{Console: true, RecID: "snooze:%3", Text: "15m"})
	if res.Err != "The stoker holds this session" {
		t.Fatalf("err %q", res.Err)
	}
	if h, _ := s.Holds.Of("s1"); h.By != holds.ByStoker || !h.Until.IsZero() {
		t.Fatalf("hold %+v, want the stoker's unchanged", h)
	}
}

func TestSnoozeLiftsOnTheTickWithoutASample(t *testing.T) {
	s, c := snoozeTest(t, flint())
	ticks := make(chan time.Time)
	s.expireTicks = ticks
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go s.expireLoop(ctx)
	if res := s.act(ctx, proto.Act{Console: true, RecID: "snooze:%3", Text: "15m"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	ticks <- c.now()
	ticks <- c.now() // the loop finished the first tick's work
	if h := s.State().Holds; len(h) != 1 {
		t.Fatalf("lifted early: %+v", h)
	}
	c.add(15 * time.Minute)
	ticks <- c.now()
	ticks <- c.now()
	if h := s.State().Holds; len(h) != 0 {
		t.Fatalf("still held after the tick: %+v", h)
	}
}

func TestALiftedSnoozeThatAsksBuzzesThePhone(t *testing.T) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ph := push.Registration{Device: "dev-a", RegisterRequest: push.RegisterRequest{
		DeviceToken: "tok-a", NotifyKey: k.PublicKey().Bytes(), Buzz: true,
		Grants: map[string]string{"device:tok-a": "g-dev"},
	}}
	r := &pushRelay{}
	s, c := pushService(t, r, ph)
	hs, err := holds.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Holds = hs
	ticks := make(chan time.Time)
	s.expireTicks = ticks
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go s.expireLoop(ctx)
	quiet := flint()
	s.publish(sample.Snapshot{At: c.now(), Sessions: []sample.Session{quiet}}, func(state.Doc) {})
	if res := s.act(ctx, proto.Act{Console: true, RecID: "snooze:%3", Text: "15m"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	asking := quiet
	asking.Busy, asking.Status, asking.Permits = false, "idle", true
	s.publish(sample.Snapshot{At: c.now(), Sessions: []sample.Session{asking}}, func(state.Doc) {})
	c.add(time.Minute)
	ticks <- c.now()
	ticks <- c.now()
	time.Sleep(50 * time.Millisecond) // the sender's worker had its chance
	if ev := devices(r.all()); len(ev) != 0 {
		t.Fatalf("a snoozed session buzzed: %+v", ev)
	}
	c.add(15 * time.Minute)
	ticks <- c.now()
	deadline := time.Now().Add(5 * time.Second)
	for len(devices(r.all())) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ev := devices(r.all()); len(ev) != 1 {
		t.Fatalf("buzzes %+v, want one when the snooze lifted on an ask", r.all())
	}
}

func devices(ev []push.Event) []push.Event {
	var out []push.Event
	for _, e := range ev {
		if e.Kind == "device" {
			out = append(out, e)
		}
	}
	return out
}

// A hold "on" over a snooze keeps the session held: the snooze's end no
// longer lifts it.
func TestHoldOnOverASnoozeStaysHeld(t *testing.T) {
	s, c := snoozeTest(t, flint())
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "snooze:%3", Text: "15m"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := s.act(t.Context(), proto.Act{Console: true, RecID: "park:%3", Text: "on"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	h := s.State().Holds
	if len(h) != 1 || !h[0].Until.IsZero() || h[0].UntilAsks {
		t.Fatalf("holds %+v, want one with no end", h)
	}
	c.add(15 * time.Minute)
	s.publish(sample.Snapshot{At: c.now(), Sessions: []sample.Session{flint()}}, func(state.Doc) {})
	if h := s.State().Holds; len(h) != 1 {
		t.Fatalf("held with on after a snooze, and the hold lifted at the snooze's end: %+v", h)
	}
}
