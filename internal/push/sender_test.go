package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// fakeRelay records each event; fail, when set, says how a send ends.
type fakeRelay struct {
	mu     sync.Mutex
	events []Event
	fail   func(Event) error
}

func (r *fakeRelay) Send(_ context.Context, e Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
	if r.fail != nil {
		return r.fail(e)
	}
	return nil
}

// take returns the events sent since the last take.
func (r *fakeRelay) take() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	ev := r.events
	r.events = nil
	return ev
}

type phones []Registration

func (p phones) List() []Registration { return p }

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

// phone is a registration named name: its tokens and channel carry the name,
// and it holds a grant for each.
func phone(t *testing.T, name string, buzz, island bool) (Registration, *ecdh.PrivateKey) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := Registration{Device: name, At: t0, RegisterRequest: RegisterRequest{
		DeviceToken: "dev-" + name, NotifyKey: k.PublicKey().Bytes(), Buzz: buzz,
		Grants: map[string]string{"device:dev-" + name: "g-dev-" + name},
	}}
	if island {
		r.Island = &IslandReg{StartToken: "start-" + name, Channel: "chan-" + name}
		r.Grants["start:start-"+name] = "g-start-" + name
		r.Grants["channel:chan-"+name] = "g-chan-" + name
	}
	return r, k
}

func newSender(t *testing.T, r Relay, c *clock, regs ...Registration) *Sender {
	t.Helper()
	s := NewSender(r, phones(regs), openNumbers(t, t.TempDir()), t.TempDir(), fp, c.now)
	s.HostLabel = "work-1"
	t.Cleanup(s.Close)
	return s
}

func waiting(ids ...string) state.Doc {
	var ss []sample.Session
	var q []queue.Item
	for i, id := range ids {
		ss = append(ss, sess(id, false, t0))
		q = append(q, queue.Item{SessionID: id, Pane: "%" + id, Name: "api-" + id, State: queue.StateQuestion,
			Since: t0.Add(time.Duration(i) * time.Second), LastLine: "Run the migration?"})
	}
	return doc(ss, q)
}

func burning(pct int) state.Doc {
	s := sess("b", true, t0)
	s.Progress = &sample.Progress{Pct: pct}
	return doc([]sample.Session{s}, nil)
}

func ofKind(ev []Event, kind string) []Event {
	var out []Event
	for _, e := range ev {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// aps is the part of a liveactivity payload the tests read.
type aps struct {
	APS struct {
		Timestamp      int64           `json:"timestamp"`
		Event          string          `json:"event"`
		State          ContentState    `json:"content-state"`
		AttributesType string          `json:"attributes-type"`
		Attributes     json.RawMessage `json:"attributes"`
		Channel        string          `json:"input-push-channel"`
		StaleDate      int64           `json:"stale-date"`
	} `json:"aps"`
}

func liveOf(t *testing.T, e Event) aps {
	t.Helper()
	var a aps
	if err := json.Unmarshal(e.Payload, &a); err != nil {
		t.Fatalf("payload %s: %v", e.Payload, err)
	}
	return a
}

// A need that ends while the top stays goes at once: two finished turns,
// then one, kept the island at 2 for 3 minutes.
func TestANeedThatEndsGoesAtOnce(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)
	finished := func(ids ...string) state.Doc {
		var ss []sample.Session
		var q []queue.Item
		for i, id := range ids {
			ss = append(ss, sess(id, false, t0))
			q = append(q, queue.Item{SessionID: id, Pane: "%" + id, State: queue.StateFinished, Since: t0.Add(time.Duration(i) * time.Second)})
		}
		return doc(ss, q)
	}
	s.handle(finished("d1", "d2"))
	r.take()
	c.add(time.Minute)
	s.handle(finished("d1"))
	ev := ofKind(r.take(), "channel")
	if len(ev) != 1 || ev[0].Priority != 10 {
		t.Fatalf("the need that ended did not go at once: %+v", ev)
	}
}

func TestABuzzGoesAtMostEach30s(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := phone(t, "a", true, false)
	s := newSender(t, r, c, p)

	s.handle(waiting("x"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v", ev)
	}
	e := ev[0]
	if e.Target != "dev-a" || e.Grant != "g-dev-a" || e.PushType != "alert" || e.Priority != 10 {
		t.Fatalf("event %+v", e)
	}
	if strings.Contains(string(e.Payload), "api-x") || strings.Contains(string(e.Payload), "migration") {
		t.Fatalf("the buzz carries text in clear: %s", e.Payload)
	}
	var body struct {
		APS struct {
			Alert   json.RawMessage `json:"alert"`
			Mutable int             `json:"mutable-content"`
		} `json:"aps"`
		Buzz Buzz `json:"buzz"`
	}
	if err := json.Unmarshal(e.Payload, &body); err != nil {
		t.Fatal(err)
	}
	if body.APS.Mutable != 1 || len(body.APS.Alert) == 0 || body.Buzz.Host != Host8(fp) || body.Buzz.N != s.n.Session("x") {
		t.Fatalf("body %s", e.Payload)
	}
	plain, err := openWith(t, key.Bytes(), body.Buzz.Sealed)
	if err != nil || string(plain) != `work-1 · api-x waits: "Run the migration?"` {
		t.Fatalf("sealed opens to %q, %v", plain, err)
	}

	c.add(10 * time.Second)
	s.handle(waiting("x", "y"))
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a second buzz within 30 s: %+v", ev)
	}
	c.add(20 * time.Second)
	s.handle(waiting("x", "y"))
	ev = ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("the held buzz does not go at 30 s: %+v", ev)
	}
	json.Unmarshal(ev[0].Payload, &body)
	if body.Buzz.N != s.n.Session("y") {
		t.Fatalf("the buzz is not for the new wait: %+v", body.Buzz)
	}
	c.add(time.Minute)
	s.handle(waiting("x", "y"))
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a buzz with no change: %+v", ev)
	}
}

func TestANewWaitUpdatesTheIslandAtOnce(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 {
		t.Fatalf("no start: %+v", ev)
	}
	c.add(time.Second)
	d := burning(10)
	d.Sessions = append(d.Sessions, sess("w", false, t0))
	d.Queue = []queue.Item{{SessionID: "w", Pane: "%w", State: queue.StatePermission, Since: t0}}
	s.handle(d)
	ev := r.take()
	if len(ev) != 1 || ev[0].Kind != "channel" || ev[0].Target != "chan-a" || ev[0].Grant != "g-chan-a" ||
		ev[0].PushType != "liveactivity" || ev[0].Priority != 10 {
		t.Fatalf("events %+v", ev)
	}
	a := liveOf(t, ev[0])
	if a.APS.Event != "update" || a.APS.Timestamp != c.t.Unix() || a.APS.State.Wait != 1 || a.APS.State.Top.State != "waits" {
		t.Fatalf("payload %s", ev[0].Payload)
	}
	// The wait breaks through the Usage face for 60 s: the activity goes stale then.
	if want := t0.Add(time.Minute).Unix(); a.APS.StaleDate != want {
		t.Fatalf("stale-date %d, want %d", a.APS.StaleDate, want)
	}
	c.add(time.Second)
	s.handle(d)
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("an update with no change: %+v", ev)
	}
}

func TestProgressWaits3Minutes(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	r.take()
	c.add(time.Minute)
	s.handle(burning(20))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("progress within 3 minutes: %+v", ev)
	}
	c.add(2 * time.Minute)
	s.handle(burning(20))
	ev := r.take()
	if len(ev) != 1 || ev[0].Priority != 10 || liveOf(t, ev[0]).APS.State.Top.Pct != 20 {
		t.Fatalf("progress at 3 minutes: %+v", ev)
	}
	c.add(time.Minute)
	s.handle(burning(30))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("progress 1 minute after the last: %+v", ev)
	}
}

func TestUsageWaitsFor2PercentOr5Minutes(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)
	use := func(five float64, resets time.Time) state.Doc {
		a := acct("a", five, 10, t0, &limits.Outlook{Lasts: true})
		a.Windows[1].ResetsAt = resets
		return doc(nil, nil, a)
	}
	r5 := t0.Add(2 * time.Hour)

	s.handle(use(40, r5))
	r.take()
	c.add(6 * time.Minute)
	s.handle(use(41, r5))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("a 1 %% change goes: %+v", ev)
	}
	s.handle(use(42, r5))
	ev := r.take()
	if len(ev) != 1 || ev[0].Priority != 5 || ev[0].Kind != "channel" || liveOf(t, ev[0]).APS.State.Accounts[0].Windows[0].Pct != 42 {
		t.Fatalf("a 2 %% change: %+v", ev)
	}
	c.add(time.Minute)
	s.handle(use(50, r5))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("usage within 5 minutes: %+v", ev)
	}
	c.add(4 * time.Minute)
	s.handle(use(50, r5))
	if ev := r.take(); len(ev) != 1 || ev[0].Priority != 5 {
		t.Fatalf("usage at 5 minutes: %+v", ev)
	}
	// A reset with almost the same percent goes too.
	c.add(5 * time.Minute)
	s.handle(use(49, r5.Add(5*time.Hour)))
	if ev := r.take(); len(ev) != 1 || ev[0].Priority != 5 {
		t.Fatalf("a reset: %+v", ev)
	}
}

func TestTheStokerFlipGoesAtOnce(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)
	d := doc(nil, nil)
	d.Stoker = &stoker.View{}

	s.handle(d)
	r.take()
	for _, on := range []bool{true, false} {
		c.add(time.Second)
		d.Stoker = &stoker.View{Mode: stoker.Mode{On: on}}
		s.handle(d)
		ev := r.take()
		if len(ev) != 1 || ev[0].Priority != 10 || liveOf(t, ev[0]).APS.State.Stoker != on {
			t.Fatalf("stoker %v: %+v", on, ev)
		}
	}
}

func TestTheIslandStartsAgainBefore8Hours(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	ev := r.take()
	if len(ev) != 1 || ev[0].Kind != "start" || ev[0].Target != "start-a" || ev[0].Grant != "g-start-a" ||
		ev[0].PushType != "liveactivity" || ev[0].Priority != 10 {
		t.Fatalf("start %+v", ev)
	}
	a := liveOf(t, ev[0])
	if a.APS.Event != "start" || a.APS.AttributesType != "IslandAttributes" || a.APS.Channel != "chan-a" ||
		string(a.APS.Attributes) != `{"host":"`+Host8(fp)+`"}` || a.APS.State.Top == nil {
		t.Fatalf("start payload %s", ev[0].Payload)
	}

	c.add(7*time.Hour + 29*time.Minute)
	s.handle(burning(10))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("before 7h30: %+v", ev)
	}
	c.add(time.Minute)
	s.handle(burning(10))
	if ev := r.take(); len(ev) != 1 || ev[0].Kind != "start" {
		t.Fatalf("at 7h30 no new start: %+v", ev)
	}
	c.add(time.Minute)
	s.handle(burning(10))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("a start after the new start: %+v", ev)
	}
}

func TestOnlyTheFollowingPhoneGetsTheIsland(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	a, _ := phone(t, "a", true, true)
	b, _ := phone(t, "b", true, false)
	s := newSender(t, r, c, a, b)

	s.handle(waiting("x"))
	ev := r.take()
	if d := ofKind(ev, "device"); len(d) != 2 {
		t.Fatalf("buzz to both: %+v", d)
	}
	for _, e := range ev {
		if e.Kind != "device" && strings.HasSuffix(e.Target, "-b") {
			t.Fatalf("the phone that does not follow gets %+v", e)
		}
	}
	if st := ofKind(ev, "start"); len(st) != 1 || st[0].Target != "start-a" {
		t.Fatalf("start %+v", st)
	}
}

func TestBuzzOffGetsNoBuzz(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(waiting("x"))
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("buzz off buzzes: %+v", ev)
	}
}

func TestAFailedStartAsksToRenew(t *testing.T) {
	r := &fakeRelay{fail: func(e Event) error {
		if e.Kind == "start" {
			return &RelayError{Code: http.StatusGone}
		}
		return nil
	}}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	if got := s.Status(); got != "island: open matchblox on the phone to renew" {
		t.Fatalf("status %q", got)
	}
	r.take()
	c.add(time.Minute)
	s.handle(waiting("x"))
	ev := r.take()
	if len(ev) != 1 || ev[0].Kind != "channel" {
		t.Fatalf("the channel updates do not go on: %+v", ev)
	}
	if got := s.Status(); got != "island: open matchblox on the phone to renew" {
		t.Fatalf("status after a channel update %q", got)
	}
	c.add(time.Hour)
	s.handle(waiting("x"))
	if ev := ofKind(r.take(), "start"); len(ev) != 0 {
		t.Fatalf("a dead token is tried again: %+v", ev)
	}
}

// hangRelay blocks every send until release closes, whatever its context.
type hangRelay struct{ release chan struct{} }

func (h hangRelay) Send(context.Context, Event) error { <-h.release; return nil }

func TestARelayThatHangsDoesNotStallPublish(t *testing.T) {
	h := hangRelay{release: make(chan struct{})}
	defer close(h.release)
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, true)
	s := NewSender(h, phones{p}, openNumbers(t, t.TempDir()), t.TempDir(), fp, c.now)
	s.Timeout = 30 * time.Millisecond
	defer s.Close()

	for i := range 5 {
		start := time.Now()
		s.OnDoc(waiting("x"))
		if d := time.Since(start); d >= 10*time.Millisecond {
			t.Fatalf("OnDoc %d took %v", i, d)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Status() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := s.Status(); got != "push: timeout" {
		t.Fatalf("status %q", got)
	}
}

func TestTheRelayPostsTheEventToPushSend(t *testing.T) {
	var got map[string]any
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Path != "/push/send" || req.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %s %q", req.Method, req.URL.Path, req.Header.Get("Content-Type"))
		}
		b, _ := io.ReadAll(req.Body)
		got = nil
		if err := json.Unmarshal(b, &got); err != nil {
			t.Errorf("body %s: %v", b, err)
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	rl := NewHTTPRelay(srv.URL, time.Second)
	e := Event{Target: "chan-a", Kind: "channel", Grant: "g", PushType: "liveactivity", Priority: 5, Payload: []byte(`{"aps":{"event":"update"}}`)}
	if err := rl.Send(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if got["target"] != "chan-a" || got["kind"] != "channel" || got["grant"] != "g" || got["push_type"] != "liveactivity" ||
		got["priority"] != float64(5) {
		t.Fatalf("body %+v", got)
	}
	if pl, ok := got["payload"].(map[string]any); !ok || pl["aps"] == nil {
		t.Fatalf("payload is not the APNs body: %+v", got["payload"])
	}
	code = http.StatusGone
	var re *RelayError
	if err := rl.Send(context.Background(), e); err == nil || !errors.As(err, &re) || re.Code != 410 || err.Error() != "relay 410" {
		t.Fatalf("410: %v", err)
	}
}

func TestAFailedStartDoesNotSwallowAHeldChange(t *testing.T) {
	r := &fakeRelay{fail: func(e Event) error {
		if e.Kind == "start" {
			return &RelayError{Code: http.StatusServiceUnavailable}
		}
		return nil
	}}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10)) // the start fails; the first update goes to the channel
	r.take()
	c.add(time.Minute)
	s.handle(burning(20)) // held by the 3 minutes; the start is tried again and fails
	if ev := ofKind(r.take(), "channel"); len(ev) != 0 {
		t.Fatalf("progress within 3 minutes: %+v", ev)
	}
	c.add(2 * time.Minute)
	s.handle(burning(20))
	ev := ofKind(r.take(), "channel")
	if len(ev) != 1 || liveOf(t, ev[0]).APS.State.Top.Pct != 20 {
		t.Fatalf("the held progress is lost: %+v", ev)
	}
}

// livePhones is a list of registrations that can change between docs.
type livePhones struct {
	mu   sync.Mutex
	regs []Registration
}

func (p *livePhones) List() []Registration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Registration(nil), p.regs...)
}

func (p *livePhones) add(r Registration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.regs = append(p.regs, r)
}

func TestAStartOfAnotherPhoneDoesNotSwallowAHeldChange(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	a, _ := phone(t, "a", false, true)
	b, _ := phone(t, "b", false, true)
	ps := &livePhones{regs: []Registration{a}}
	s := NewSender(r, ps, openNumbers(t, t.TempDir()), t.TempDir(), fp, c.now)
	t.Cleanup(s.Close)

	s.handle(burning(10))
	r.take()
	c.add(time.Minute)
	ps.add(b)
	s.handle(burning(20)) // held for a; b starts with it
	ev := r.take()
	if len(ev) != 1 || ev[0].Kind != "start" || ev[0].Target != "start-b" {
		t.Fatalf("b's start: %+v", ev)
	}
	c.add(2 * time.Minute)
	s.handle(burning(20))
	var toA []Event
	for _, e := range ofKind(r.take(), "channel") {
		if e.Target == "chan-a" {
			toA = append(toA, e)
		}
	}
	if len(toA) != 1 || liveOf(t, toA[0]).APS.State.Top.Pct != 20 {
		t.Fatalf("a never gets the held progress: %+v", toA)
	}
}

// A wait that begins anew leaves the count and the top as they were, and still
// goes at once, so the island can break through for 60 s.
func TestAWaitThatBeginsAnewUpdatesAtOnce(t *testing.T) {
	for name, tc := range map[string]struct{ first, second state.Doc }{
		"another of two waits": {waiting("a", "b"), func() state.Doc {
			d := waiting("a", "b", "c")
			d.Queue = []queue.Item{d.Queue[0], d.Queue[2]}
			d.Queue[1].Since = t0.Add(10 * time.Second)
			return d
		}()},
		"the same session asks again": {waiting("a"), func() state.Doc {
			d := waiting("a")
			d.Queue[0].Since = t0.Add(5 * time.Second)
			return d
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			r := &fakeRelay{}
			c := &clock{t: t0}
			p, _ := phone(t, "a", false, true)
			s := newSender(t, r, c, p)
			s.handle(tc.first)
			r.take()
			c.add(time.Second)
			s.handle(tc.second)
			ev := r.take()
			if len(ev) != 1 || ev[0].Kind != "channel" || ev[0].Priority != 10 {
				t.Fatalf("events %+v", ev)
			}
			a := liveOf(t, ev[0])
			if !a.APS.State.WaitAt.Equal(tc.second.Queue[len(tc.second.Queue)-1].Since) {
				t.Fatalf("payload %s", ev[0].Payload)
			}
		})
	}
}

// A wait answered, or a burn that ends, goes at once though the top stays:
// the island must not say "2 waiting" until usage moves.
func TestACountThatDropsUpdatesAtOnce(t *testing.T) {
	burns := func(ids ...string) state.Doc {
		d := waiting("x")
		for _, id := range ids {
			d.Sessions = append(d.Sessions, sess(id, true, t0))
		}
		return d
	}
	for name, tc := range map[string]struct {
		first, second state.Doc
		prio          int
		check         func(ContentState) bool
	}{
		"a wait answered": {waiting("x", "y"), waiting("x"), 10, func(cs ContentState) bool { return cs.Wait == 1 }},
		"a burn ends":     {burns("b1", "b2"), burns("b1"), 10, func(cs ContentState) bool { return cs.Burn == 1 && cs.Wait == 1 }},
		// A session that starts asks nothing of the person: at once, but low.
		"a burn begins": {burns("b1"), burns("b1", "b2"), 5, func(cs ContentState) bool { return cs.Burn == 2 }},
	} {
		t.Run(name, func(t *testing.T) {
			r := &fakeRelay{}
			c := &clock{t: t0}
			p, _ := phone(t, "a", false, true)
			s := newSender(t, r, c, p)
			s.handle(tc.first)
			r.take()
			c.add(time.Second)
			s.handle(tc.second)
			ev := r.take()
			if len(ev) != 1 || ev[0].Kind != "channel" || ev[0].Priority != tc.prio {
				t.Fatalf("events %+v", ev)
			}
			if a := liveOf(t, ev[0]); !tc.check(a.APS.State) {
				t.Fatalf("payload %s", ev[0].Payload)
			}
			c.add(time.Second)
			s.handle(tc.second)
			if ev := r.take(); len(ev) != 0 {
				t.Fatalf("an update with no change: %+v", ev)
			}
		})
	}
}

// A number that cannot be written down is not sent: the buzz and the island
// wait, and the Machine tab says why.
func TestANumberThatCannotBeSavedIsNotSent(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, true)
	s := newSender(t, r, c, p)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.n.dir = filepath.Join(blocked, "sub")

	s.handle(waiting("x"))
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("sent with an unsaved number: %+v", ev)
	}
	if st := s.Status(); !strings.HasPrefix(st, "push: numbers: ") {
		t.Fatalf("status %q", st)
	}
	s.n.dir = t.TempDir()
	c.add(time.Minute)
	s.handle(waiting("x"))
	if ev := r.take(); len(ofKind(ev, "device")) != 1 || len(ofKind(ev, "start")) != 1 {
		t.Fatalf("after the disk mends: %+v", ev)
	}
	if st := s.Status(); st != "" {
		t.Fatalf("status after the disk mends %q", st)
	}
}

// A restart of the service does not start a second island: the starts are
// kept on disk, and the new sender starts again only near the 8 hours.
func TestARestartDoesNotStartASecondIsland(t *testing.T) {
	dir := t.TempDir()
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := NewSender(r, phones{p}, openNumbers(t, dir), dir, fp, c.now)
	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 {
		t.Fatalf("first start %+v", ev)
	}
	s.Close()

	c.add(time.Hour)
	s = NewSender(r, phones{p}, openNumbers(t, dir), dir, fp, c.now)
	t.Cleanup(s.Close)
	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 0 {
		t.Fatalf("a second island after a restart: %+v", ev)
	}
	c.add(6*time.Hour + 30*time.Minute)
	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 {
		t.Fatalf("no new start at 7h30: %+v", ev)
	}
	// A starts file that does not parse is no start: the island starts.
	if err := os.WriteFile(filepath.Join(dir, "starts.v2.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2 := NewSender(r, phones{p}, openNumbers(t, dir), dir, fp, c.now)
	t.Cleanup(s2.Close)
	s2.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 {
		t.Fatalf("a bad starts file: %+v", ev)
	}
}

// With no phone left, the last failure goes: nothing is being sent.
func TestNoPhoneLeftClearsTheStatus(t *testing.T) {
	r := &fakeRelay{fail: func(Event) error { return &RelayError{Code: http.StatusServiceUnavailable} }}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	ps := &livePhones{regs: []Registration{p}}
	s := NewSender(r, ps, openNumbers(t, t.TempDir()), t.TempDir(), fp, c.now)
	t.Cleanup(s.Close)
	s.handle(burning(10))
	if st := s.Status(); st != "push: relay 503" {
		t.Fatalf("status %q", st)
	}
	ps.mu.Lock()
	ps.regs = nil
	ps.mu.Unlock()
	c.add(time.Minute)
	s.handle(burning(10))
	if st := s.Status(); st != "" {
		t.Fatalf("status with no phone %q", st)
	}
}

// A channel update that fails is sent again, not swallowed: at most once a
// minute while the relay fails, never each tick.
func TestAFailedUpdateIsSentAgain(t *testing.T) {
	var mu sync.Mutex
	down := false
	r := &fakeRelay{fail: func(e Event) error {
		mu.Lock()
		defer mu.Unlock()
		if e.Kind == "channel" && down {
			down = false
			return &RelayError{Code: http.StatusServiceUnavailable}
		}
		return nil
	}}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	r.take()
	c.add(time.Second)
	d := burning(10)
	d.Sessions = append(d.Sessions, sess("w", false, t0))
	d.Queue = []queue.Item{{SessionID: "w", Pane: "%w", State: queue.StatePermission, Since: t0}}
	mu.Lock()
	down = true
	mu.Unlock()
	s.handle(d) // the update fails
	if ev := ofKind(r.take(), "channel"); len(ev) != 1 {
		t.Fatalf("the update: %+v", ev)
	}
	for range 29 {
		c.add(2 * time.Second)
		s.handle(d)
		if ev := ofKind(r.take(), "channel"); len(ev) != 0 {
			t.Fatalf("sent again within a minute: %+v", ev)
		}
	}
	c.add(2 * time.Second)
	s.handle(d)
	ev := ofKind(r.take(), "channel")
	if len(ev) != 1 || liveOf(t, ev[0]).APS.State.Wait != 1 {
		t.Fatalf("the failed update is never sent again: %+v", ev)
	}
	c.add(2 * time.Second)
	s.handle(d)
	if ev := r.take(); len(ev) != 0 {
		t.Fatalf("an update after the good one: %+v", ev)
	}
}

// A channel the relay refuses for good (a 4xx) is not tried again each
// minute: the update counts as gone, so the other phones' channels are not
// sent the same state over and over.
func TestARefusedUpdateIsNotSentAgain(t *testing.T) {
	r := &fakeRelay{fail: func(e Event) error {
		if e.Kind == "channel" {
			return &RelayError{Code: http.StatusGone}
		}
		return nil
	}}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(burning(10))
	r.take()
	c.add(time.Second)
	d := burning(10)
	d.Sessions = append(d.Sessions, sess("w", false, t0))
	d.Queue = []queue.Item{{SessionID: "w", Pane: "%w", State: queue.StatePermission, Since: t0}}
	s.handle(d) // the update is refused
	if ev := ofKind(r.take(), "channel"); len(ev) != 1 {
		t.Fatalf("the update: %+v", ev)
	}
	c.add(2 * time.Minute)
	s.handle(d)
	if ev := ofKind(r.take(), "channel"); len(ev) != 0 {
		t.Fatalf("a refused update was sent again: %+v", ev)
	}
}

// The minute after a failed update holds only the same state: a new change
// goes at once.
func TestANewChangeGoesAtOnceAfterAFailedUpdate(t *testing.T) {
	var mu sync.Mutex
	down := true
	r := &fakeRelay{fail: func(e Event) error {
		mu.Lock()
		defer mu.Unlock()
		if e.Kind == "channel" && down {
			down = false
			return &RelayError{Code: http.StatusServiceUnavailable}
		}
		return nil
	}}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	s := newSender(t, r, c, p)

	s.handle(waiting("x"))
	r.take()
	c.add(time.Second)
	s.handle(waiting("x", "y")) // fails
	r.take()
	c.add(10 * time.Second)
	s.handle(waiting("x", "y", "z"))
	ev := ofKind(r.take(), "channel")
	if len(ev) != 1 || liveOf(t, ev[0]).APS.State.Wait != 3 {
		t.Fatalf("the new wait is held by the failure: %+v", ev)
	}
}

// When Follow moves to another host the app ends this host's activity and
// registers here without an island; following back must start it anew.
func TestFollowingBackStartsTheIslandAgain(t *testing.T) {
	for name, restart := range map[string]bool{"in one run": false, "across a restart": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			r := &fakeRelay{}
			c := &clock{t: t0}
			p, _ := phone(t, "a", false, true)
			away := p
			away.Island = nil
			ps := &livePhones{regs: []Registration{p}}
			s := NewSender(r, ps, openNumbers(t, dir), dir, fp, c.now)
			t.Cleanup(func() { s.Close() })

			s.handle(burning(10))
			if ev := ofKind(r.take(), "start"); len(ev) != 1 {
				t.Fatalf("first start %+v", ev)
			}
			if restart {
				s.Close()
				s = NewSender(r, ps, openNumbers(t, dir), dir, fp, c.now)
			}
			c.add(time.Minute)
			ps.mu.Lock()
			ps.regs = []Registration{away}
			ps.mu.Unlock()
			s.handle(burning(10))
			if ev := r.take(); len(ev) != 0 {
				t.Fatalf("events while away: %+v", ev)
			}
			c.add(time.Minute)
			ps.mu.Lock()
			ps.regs = []Registration{p}
			ps.mu.Unlock()
			s.handle(burning(10))
			if ev := ofKind(r.take(), "start"); len(ev) != 1 || ev[0].Target != "start-a" {
				t.Fatalf("no new start after following back: %+v", ev)
			}
			c.add(time.Minute)
			s.handle(burning(10))
			if ev := ofKind(r.take(), "start"); len(ev) != 0 {
				t.Fatalf("a start after the new start: %+v", ev)
			}
		})
	}
}

// An island that ended (swiped away, or a new build installed) was not
// started again for 7 h 30: the host never knew (2026-11-26). The phone says
// so at its next open, and the host starts one at once, once.
func TestAnEndedIslandStartsAgainAtTheNextOpen(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", false, true)
	ps := &livePhones{regs: []Registration{p}}
	dir := t.TempDir()
	s := NewSender(r, ps, openNumbers(t, dir), dir, fp, c.now)
	t.Cleanup(func() { s.Close() })

	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 {
		t.Fatalf("first start %+v", ev)
	}
	c.add(time.Hour)
	ended := p
	ended.At = c.now()
	isl := *p.Island
	isl.Ended = true
	ended.Island = &isl
	ps.mu.Lock()
	ps.regs = []Registration{ended}
	ps.mu.Unlock()
	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 1 || ev[0].Target != "start-a" {
		t.Fatalf("no new start for an ended island: %+v", ev)
	}
	c.add(time.Minute)
	s.handle(burning(10))
	if ev := ofKind(r.take(), "start"); len(ev) != 0 {
		t.Fatalf("the same report started again: %+v", ev)
	}
}

// The starts are kept in wall-clock time: Go's monotonic reading stops while
// the machine sleeps, so after a wake a start would look younger than it is.
func TestTheStartsKeepWallClockTime(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: time.Now()}
	p, _ := phone(t, "a", false, true)
	q, _ := phone(t, "b", false, true)
	r.fail = func(e Event) error {
		if e.Target == "start-b" {
			return &RelayError{Code: http.StatusServiceUnavailable}
		}
		return nil
	}
	s := newSender(t, r, c, p, q)
	s.handle(burning(10))
	if len(s.started) != 1 || len(s.tried) != 1 {
		t.Fatalf("started %v tried %v", s.started, s.tried)
	}
	for _, m := range []map[string]time.Time{s.started, s.tried} {
		for k, at := range m {
			if strings.Contains(at.String(), "m=") {
				t.Fatalf("%s keeps a monotonic reading: %s", k, at)
			}
		}
	}
}

// A failure says nothing once no phone wants anything sent: the phone turned
// the buzz off and follows no host.
func TestNothingToSendClearsTheStatus(t *testing.T) {
	r := &fakeRelay{fail: func(Event) error { return &RelayError{Code: http.StatusServiceUnavailable} }}
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, false)
	ps := &livePhones{regs: []Registration{p}}
	s := NewSender(r, ps, openNumbers(t, t.TempDir()), t.TempDir(), fp, c.now)
	t.Cleanup(s.Close)
	s.handle(waiting("x"))
	if st := s.Status(); st != "push: relay 503" {
		t.Fatalf("status %q", st)
	}
	p.Buzz = false
	ps.mu.Lock()
	ps.regs = []Registration{p}
	ps.mu.Unlock()
	c.add(time.Minute)
	s.handle(waiting("x"))
	if st := s.Status(); st != "" {
		t.Fatalf("status with nothing to send %q", st)
	}
}

// finishedDoc is one session, x, whose turn has just finished.
func finishedDoc() state.Doc {
	return doc([]sample.Session{sess("x", false, t0)},
		[]queue.Item{{SessionID: "x", Pane: "%x", Name: "api-x", State: queue.StateFinished, Since: t0, LastLine: "All tests pass."}})
}

func buzzSound(t *testing.T, e Event) string {
	t.Helper()
	var body struct {
		APS struct {
			Sound string `json:"sound"`
		} `json:"aps"`
	}
	if err := json.Unmarshal(e.Payload, &body); err != nil {
		t.Fatal(err)
	}
	return body.APS.Sound
}

func TestAWaitBuzzesWithThePinch(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(waiting("x"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 || buzzSound(t, ev[0]) != BuzzSound {
		t.Fatalf("buzz %+v, want one with the sound %q", ev, BuzzSound)
	}
}

func TestAFinishedTurnBuzzes(t *testing.T) {
	r := &fakeRelay{}
	p, key := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(finishedDoc())
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 || buzzSound(t, ev[0]) != BuzzSound {
		t.Fatalf("buzz %+v, want one finished buzz with the pinch", ev)
	}
	var body struct {
		Buzz Buzz `json:"buzz"`
	}
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	plain, err := openWith(t, key.Bytes(), body.Buzz.Sealed)
	if err != nil || string(plain) != `work-1 · api-x finished its turn: "All tests pass."` {
		t.Fatalf("sealed opens to %q, %v", plain, err)
	}
}

func TestAWaitWinsTheWindow(t *testing.T) {
	r := &fakeRelay{}
	p, key := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := waiting("w")
	d.Sessions = append(d.Sessions, sess("x", false, t0))
	d.Queue = append(d.Queue, queue.Item{SessionID: "x", Pane: "%x", Name: "api-x", State: queue.StateFinished, Since: t0.Add(time.Minute)})
	s.handle(d)
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v, want one", ev)
	}
	var body struct {
		Buzz Buzz `json:"buzz"`
	}
	_ = json.Unmarshal(ev[0].Payload, &body)
	plain, _ := openWith(t, key.Bytes(), body.Buzz.Sealed)
	if !strings.Contains(string(plain), "api-w waits") {
		t.Fatalf("the buzz says %q, want the wait", plain)
	}
}

// TestTheBuzzSoundShipsInTheApp: the sound the push names is a file the app
// bundles; a name with no file plays the default sound, and nothing says so.
func TestTheBuzzSoundShipsInTheApp(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", "ios", "Matchblox", "Sounds", BuzzSound)); err != nil {
		t.Fatalf("the app has no %s: %v", BuzzSound, err)
	}
}

// TestAFinishThatTurnsIntoAQuestionBuzzesAgain: Stop and Reply can land in two
// docs; the question must not hide behind the finish already buzzed (review).
func TestAFinishThatTurnsIntoAQuestionBuzzesAgain(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, c, p)
	s.handle(finishedDoc())
	if ev := ofKind(r.take(), "device"); len(ev) != 1 {
		t.Fatalf("finish buzz %+v", ev)
	}
	c.add(31 * time.Second)
	s.handle(waiting("x"))
	if ev := ofKind(r.take(), "device"); len(ev) != 1 {
		t.Fatalf("the question after the finish: %+v, want one buzz", ev)
	}
}

// TestAnOldFinishDoesNotBuzzOnStart: a turn finished long before the service
// started is not news (review).
func TestAnOldFinishDoesNotBuzzOnStart(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0.Add(3 * time.Hour)}, p)
	s.handle(finishedDoc())
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a finish 3 h old buzzed: %+v", ev)
	}
}

// TestAnEstimatedFinishDoesNotBuzz: a finish guessed from a pane's look comes and
// goes with sampler noise; only a hook's Stop buzzes (review).
func TestAnEstimatedFinishDoesNotBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := finishedDoc()
	d.Queue[0].Estimated = true
	s.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("an estimated finish buzzed: %+v", ev)
	}
}

// TestAParkedSessionDoesNotBuzz: a session you parked needs nothing from you.
func TestAParkedSessionDoesNotBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := waiting("x")
	d.Holds = []holds.Hold{{SessionID: "x", By: holds.ByYou}}
	s.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a parked session buzzed: %+v", ev)
	}
}

// starts.json is an old build's: the starts move to starts.v2.json, and
// starts.json keeps its bytes for that build, even after a save.
func TestStartsMoveToANewName(t *testing.T) {
	statefile.Build = "test"
	dir := t.TempDir()
	key := startKey("start-a")
	old := []byte(`{"` + key + `":"2026-11-30T10:00:00Z"}`)
	if err := os.WriteFile(filepath.Join(dir, "starts.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	got, err := loadStarts(dir)
	if err != nil || !got[key].Equal(at) {
		t.Fatalf("loadStarts = %v, %v; want %s at %s", got, err, key, at)
	}
	var v2 struct {
		Format    int                  `json:"format"`
		WrittenBy string               `json:"written_by"`
		Starts    map[string]time.Time `json:"starts"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "starts.v2.json"))
	if err != nil || json.Unmarshal(b, &v2) != nil {
		t.Fatalf("starts.v2.json = %s, %v", b, err)
	}
	if v2.Format != 2 || v2.WrittenBy != "test" || !v2.Starts[key].Equal(at) {
		t.Fatalf("starts.v2.json = %s", b)
	}

	c := &clock{t: at.Add(time.Hour)}
	s := NewSender(&fakeRelay{}, phones{}, openNumbers(t, t.TempDir()), dir, fp, c.now)
	t.Cleanup(s.Close)
	s.started[startKey("start-b")] = c.t
	s.saveStarts(c.t)
	if b, err := os.ReadFile(filepath.Join(dir, "starts.json")); err != nil || string(b) != string(old) {
		t.Fatalf("starts.json = %s, %v; want it unchanged", b, err)
	}
	if st := s.Status(); st != "" {
		t.Fatalf("status %q", st)
	}
}

// A starts.v2.json from a newer build is never written, and StartsErr says
// why; the push line stays for push failures.
func TestNewerStartsAreNotWritten(t *testing.T) {
	statefile.Build = "test"
	dir := t.TempDir()
	newer := []byte(`{"format":3,"written_by":"0.72.0","starts":{}}`)
	if err := os.WriteFile(filepath.Join(dir, "starts.v2.json"), newer, 0o600); err != nil {
		t.Fatal(err)
	}
	c := &clock{t: t0}
	s := NewSender(&fakeRelay{}, phones{}, openNumbers(t, t.TempDir()), dir, fp, c.now)
	t.Cleanup(s.Close)
	want := "starts.v2.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`."
	if err := s.StartsErr(); err == nil || err.Error() != want || s.Status() != "" {
		t.Fatalf("starts %v, push line %q; want %q and no push line", err, s.Status(), want)
	}
	s.started[startKey("start-a")] = c.t
	s.saveStarts(c.t)
	if b, err := os.ReadFile(filepath.Join(dir, "starts.v2.json")); err != nil || string(b) != string(newer) {
		t.Fatalf("starts.v2.json = %s, %v; want it unchanged", b, err)
	}
	if err := s.StartsErr(); err == nil || err.Error() != want {
		t.Fatalf("starts after a save %v, want %q", err, want)
	}
}

// theAnswer is what the fake service mints for every device.
var theAnswer = Answer{Pane: "%3", PID: 4242, Start: 917, Sign: "5f0c2d9a7e31b864",
	Approve: Pick{N: 1, Text: "Yes"}, Reject: Pick{N: 3, Text: "No, and tell the agent what to do differently"},
	Ticket: "c0ffee00c0ffee00c0ffee00c0ffee00"}

// minted records each call of the fake Answers, as session|device.
type minted struct {
	mu    sync.Mutex
	calls []string
	ok    bool
}

func (m *minted) answers(sessionID, device string) (Answer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, sessionID+"|"+device)
	a := theAnswer
	a.Ticket = device + "-" + a.Ticket
	return a, m.ok
}

// answering is a phone that asks for answer data in its buzz.
func answering(t *testing.T, name string) (Registration, *ecdh.PrivateKey) {
	t.Helper()
	r, k := phone(t, name, true, false)
	r.Answers = true
	return r, k
}

// approval is a doc where session x waits at a tool's permission menu of
// kind wait ("approval", "plan" or "" for a question) since since.
func approval(wait string, unread bool, since time.Time) state.Doc {
	x := sess("x", false, t0)
	x.Wait, x.MenuUnread = wait, unread
	st := queue.StatePermission
	if wait == "" && !unread {
		st = queue.StateQuestion
	}
	return doc([]sample.Session{x}, []queue.Item{{SessionID: "x", Pane: "%3", Name: "api-x", State: st, Since: since, LastLine: "Bash"}})
}

// sealedOf opens the one device buzz in ev with key.
func sealedOf(t *testing.T, ev []Event, key *ecdh.PrivateKey) []byte {
	t.Helper()
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v", ev)
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	plain, err := openWith(t, key.Bytes(), body.Buzz.Sealed)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

// TestTheClearPartNamesNothing: outside buzz.sealed, the APNs payload of an
// approval's buzz holds no pane, process, sign, option text or ticket.
func TestTheClearPartNamesNothing(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := answering(t, "a")
	s := newSender(t, r, c, p)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("approval", false, t0))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 || len(m.calls) != 1 {
		t.Fatalf("buzz events %+v, minted %q", ev, m.calls)
	}
	var clear map[string]any
	if err := json.Unmarshal(ev[0].Payload, &clear); err != nil {
		t.Fatal(err)
	}
	buzz, _ := clear["buzz"].(map[string]any)
	if buzz["sealed"] == nil {
		t.Fatalf("no sealed part: %s", ev[0].Payload)
	}
	delete(buzz, "sealed")
	out, _ := json.Marshal(clear)
	for _, secret := range []string{"%3", "4242", "917", theAnswer.Sign, "Yes", "tell the agent", theAnswer.Ticket, "ticket", "pane", "sign", "approve", "reject", "api-x"} {
		if strings.Contains(string(out), secret) {
			t.Errorf("the clear part names %q: %s", secret, out)
		}
	}
}

func TestTheBuzzSealsTheAnswer(t *testing.T) {
	for _, wait := range []string{"approval", "plan"} {
		t.Run(wait, func(t *testing.T) {
			r := &fakeRelay{}
			c := &clock{t: t0}
			p, key := answering(t, "a")
			s := newSender(t, r, c, p)
			m := &minted{ok: true}
			s.Answers = m.answers
			s.handle(approval(wait, false, t0))
			plain := sealedOf(t, ofKind(r.take(), "device"), key)
			var got struct {
				Line   string  `json:"line"`
				Answer *Answer `json:"answer"`
			}
			if err := json.Unmarshal(plain, &got); err != nil {
				t.Fatalf("sealed %q: %v", plain, err)
			}
			want := theAnswer
			want.Ticket = "a-" + want.Ticket
			if got.Line != `work-1 · api-x asks: "Bash"` || got.Answer == nil || *got.Answer != want {
				t.Fatalf("sealed %s", plain)
			}
			for _, k := range []string{`"pane"`, `"pid"`, `"start"`, `"sign"`, `"approve":{"n":1,"text":"Yes"}`, `"reject":{"n":3,`, `"ticket"`} {
				if !strings.Contains(string(plain), k) {
					t.Errorf("sealed misses %s: %s", k, plain)
				}
			}
			if len(m.calls) != 1 || m.calls[0] != "x|a" {
				t.Fatalf("minted %q", m.calls)
			}
		})
	}
}

// TestEachPhoneGetsItsOwnTicket: a ticket is bound to one device.
func TestEachPhoneGetsItsOwnTicket(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	pa, ka := answering(t, "a")
	pb, kb := answering(t, "b")
	s := newSender(t, r, c, pa, pb)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("approval", false, t0))
	ev := ofKind(r.take(), "device")
	if len(ev) != 2 || !slices.Equal(m.calls, []string{"x|a", "x|b"}) {
		t.Fatalf("events %d, minted %q", len(ev), m.calls)
	}
	for i, k := range []*ecdh.PrivateKey{ka, kb} {
		plain := sealedOf(t, ev[i:i+1], k)
		if want := `"ticket":"` + []string{"a", "b"}[i] + "-"; !strings.Contains(string(plain), want) {
			t.Errorf("phone %d sealed %s", i, plain)
		}
	}
}

func TestAnOldPhoneGetsTheLine(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := phone(t, "a", true, false)
	s := newSender(t, r, c, p)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("approval", false, t0))
	if plain := sealedOf(t, ofKind(r.take(), "device"), key); string(plain) != `work-1 · api-x asks: "Bash"` {
		t.Fatalf("sealed %q", plain)
	}
	if len(m.calls) != 0 {
		t.Fatalf("a ticket minted for a phone that cannot answer: %q", m.calls)
	}
}

func TestAQuestionBuzzHasNoAnswer(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := answering(t, "a")
	s := newSender(t, r, c, p)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("", false, t0))
	if plain := sealedOf(t, ofKind(r.take(), "device"), key); string(plain) != `work-1 · api-x waits: "Bash"` {
		t.Fatalf("sealed %q", plain)
	}
	if len(m.calls) != 0 {
		t.Fatalf("a ticket minted for a question: %q", m.calls)
	}
}

// TestNoTicketGivesTheLine: the menu offers no picks, so the line goes alone.
func TestNoTicketGivesTheLine(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := answering(t, "a")
	s := newSender(t, r, c, p)
	s.Answers = (&minted{}).answers
	s.handle(approval("approval", false, t0))
	if plain := sealedOf(t, ofKind(r.take(), "device"), key); string(plain) != `work-1 · api-x asks: "Bash"` {
		t.Fatalf("sealed %q", plain)
	}
}

func TestABuzzWaitsForTheMenuToDraw(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := answering(t, "a")
	s := newSender(t, r, c, p)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("", true, t0))
	c.add(2 * time.Second)
	s.handle(approval("", true, t0))
	if ev := ofKind(r.take(), "device"); len(ev) != 0 || len(m.calls) != 0 {
		t.Fatalf("a buzz before the menu drew: %+v, minted %q", ev, m.calls)
	}
	c.add(time.Second)
	s.handle(approval("approval", false, t0))
	plain := sealedOf(t, ofKind(r.take(), "device"), key)
	if !strings.Contains(string(plain), `"ticket":"a-`) {
		t.Fatalf("sealed %s", plain)
	}
}

// TestAMenuUnreadFor5sBuzzesWithNoAnswer: after 5 s the buzz goes, with the
// line alone: no ticket for a menu nobody read.
func TestAMenuUnreadFor5sBuzzesWithNoAnswer(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := answering(t, "a")
	s := newSender(t, r, c, p)
	m := &minted{ok: true}
	s.Answers = m.answers
	s.handle(approval("", true, t0))
	c.add(5 * time.Second)
	s.handle(approval("", true, t0))
	if plain := sealedOf(t, ofKind(r.take(), "device"), key); string(plain) != `work-1 · api-x asks: "Bash"` {
		t.Fatalf("sealed %q", plain)
	}
	if len(m.calls) != 0 {
		t.Fatalf("minted %q for an unread menu", m.calls)
	}
}

// TestAStokerHeldSessionDoesNotBuzz: a hold is a hold, whoever holds it.
func TestAStokerHeldSessionDoesNotBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := waiting("x")
	d.Holds = []holds.Hold{{SessionID: "x", By: holds.ByStoker}}
	s.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a session the stoker holds buzzed: %+v", ev)
	}
}

// memDoc is web (c1) in %4, with its memory recovery row in state st.
func memDoc(st string, count int) state.Doc {
	x := sess("c1", false, t0)
	x.Name = "web"
	d := doc([]sample.Session{x}, nil)
	line := fmt.Sprintf("web was killed for memory at 01:39 and is back (r%d)", count)
	if st != state.RecoverBack {
		line = "web was killed for memory at 01:39. Memory use is 91 %: recover waits until it is below 85 %."
	}
	d.Recovered = map[string]state.Recovered{"c1": {Name: "web", Pane: "%c1", Count: count, State: st, Line: line}}
	return d
}

// TestRecoveryIsOneBuzz: a recovery buzzes once with its line; the next
// doc does not buzz it again, the next recovery does, and a wait for
// memory never buzzes.
func TestRecoveryIsOneBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, key := phone(t, "a", true, false)
	c := &clock{t: t0}
	s := newSender(t, r, c, p)
	s.handle(memDoc(state.RecoverBack, 1))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v, want one", ev)
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	plain, err := openWith(t, key.Bytes(), body.Buzz.Sealed)
	if err != nil {
		t.Fatal(err)
	}
	if want := "work-1 · web was killed for memory at 01:39 and is back (r1)"; string(plain) != want {
		t.Fatalf("sealed %q, want %q", plain, want)
	}
	if body.Buzz.N != s.n.Session("c1") || strings.Contains(string(ev[0].Payload), "web") {
		t.Fatalf("buzz %s, want c1's number and no name in clear", ev[0].Payload)
	}
	for i, step := range []struct {
		st     string
		count  int
		buzzes int
	}{
		{state.RecoverBack, 1, 0},
		{state.RecoverWaiting, 1, 0},
		{state.RecoverBack, 2, 1},
	} {
		c.add(time.Minute)
		s.handle(memDoc(step.st, step.count))
		if got := len(ofKind(r.take(), "device")); got != step.buzzes {
			t.Fatalf("step %d (%s r%d): %d buzzes, want %d", i, step.st, step.count, got, step.buzzes)
		}
	}
}

// TestRecoverOffDoesNotBuzz: a kill whose recover the builder turned off
// (auto off, skip or b) tells the console only: no buzz.
func TestRecoverOffDoesNotBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := memDoc(state.RecoverMarked, 0)
	d.Recovered["c1"] = state.Recovered{Name: "web", Pane: "%c1", State: state.RecoverMarked, Line: "web was killed for memory at 01:39. matchblox does not recover it on its own: matchblox recover web brings it back."}
	s.handle(d)
	d.Recovered["c1"] = state.Recovered{Name: "web", Pane: "%c1", State: state.RecoverOff, Switched: true, Line: "web was killed for memory at 01:39. Recover is off for it: matchblox recover web brings it back."}
	s.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("buzzes %+v, want none", ev)
	}
}

func TestPreviewKeepsTheRequestAndTicketInsideTheSealedBudget(t *testing.T) {
	r := &fakeRelay{}
	p, key := answering(t, "a")
	p.Reads = []string{"preview"}
	s := newSender(t, r, &clock{t: t0}, p)
	s.Answers = func(string, string) (Answer, bool) {
		a := theAnswer
		a.Preview = strings.Repeat(strings.Repeat("中", 240)+"\n", 12) + "run checks\nProceed?"
		return a, true
	}
	s.handle(approval("approval", false, t0))
	events := ofKind(r.take(), "device")
	plain := sealedOf(t, events, key)
	if len(events[0].Payload) > 4096 || strings.Contains(string(events[0].Payload), "run checks") {
		t.Fatal("invalid alert envelope")
	}
	var got struct {
		Title, Ask string
		Lines      []string
		Answer     Answer
	}
	if err := json.Unmarshal(plain, &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "api-x" || got.Ask != "run checks\nProceed?" || len(got.Lines) == 0 || len(got.Lines) >= 11 || got.Answer != theAnswer {
		t.Fatalf("unexpected preview: %+v", got)
	}
}

func TestPreviewPhonesKeepFinishesSilent(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	p.Reads = []string{"preview"}
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(finishedDoc())
	if len(ofKind(r.take(), "device")) != 0 {
		t.Fatal("a completed turn sent an alert")
	}
	s.handle(waiting("x"))
	if len(ofKind(r.take(), "device")) != 1 {
		t.Fatal("a quiet finish delayed the next question")
	}
}
