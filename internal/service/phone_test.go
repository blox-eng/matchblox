package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/transport"
)

const phoneRefusal = phoneOnlyPicks

// phoneTest is a service whose session in %3 asks the question tool's
// call id, with every tmux command it ran in *ran.
func phoneTest(t *testing.T, id string) (*Service, context.Context, func() [][]string) {
	t.Helper()
	old := menuWait
	menuWait = 200 * time.Millisecond
	t.Cleanup(func() { menuWait = old })
	s := newTest(t, time.Hour)
	s.Host = "build-box"
	ask := &said.Ask{ID: id, Questions: []said.Question{{Question: "Which next?", Options: []said.Option{{Label: "a"}, {Label: "b"}}}}}
	s.sample = func() sample.Snapshot {
		return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{
			{Agent: "claude", Pane: "%3", Target: "app:1.1", Name: "app", Cwd: "/w/app", Status: "waiting", Ask: ask},
		}}
	}
	s.Capture = func([]string) map[string]string {
		return map[string]string{"%3": "Which next?\n❯ 1. a\n  2. b\n  3. Type something.\n"}
	}
	var mu sync.Mutex
	var ran [][]string
	s.Actions.Run = func(argv []string) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, argv)
		return nil
	}
	ctx := run(t, s)
	for deadline := time.Now().Add(5 * time.Second); !s.asking("%3", id); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the service never sampled the question")
		}
	}
	return s, ctx, func() [][]string {
		mu.Lock()
		defer mu.Unlock()
		return append([][]string(nil), ran...)
	}
}

// connectPhone joins a client that says hello as a phone and returns the
// service's hello.
func connectPhone(t *testing.T, ctx context.Context, s *Service) (transport.Conn, proto.Hello) {
	t.Helper()
	a, b := net.Pipe()
	go s.Handle(ctx, transport.NewConn(b)) //nolint:errcheck // ends with the test
	c := transport.NewConn(a)
	t.Cleanup(func() { c.Close() })
	sent := make(chan error, 1)
	go func() {
		sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientPhone})
	}()
	var h proto.Hello
	if err := json.Unmarshal(next(t, c, proto.KindHello).Body, &h); err != nil {
		t.Fatal(err)
	}
	if err := within(t, sent, "sent hello"); err != nil {
		t.Fatal(err)
	}
	return c, h
}

func phonePick(id string, picks ...int) string {
	b, _ := json.Marshal(said.Answer{ID: id, Choices: []said.Choice{{Picks: picks}}})
	return string(b)
}

func TestPhoneActsOtherThanPickAreRefused(t *testing.T) {
	s, ctx, ran := phoneTest(t, "toolu_1")
	c, _ := connectPhone(t, ctx, s)
	for i, a := range []proto.Act{
		{RecID: "kill:%3", Confirm: "y"},
		{RecID: proto.KeysPrefix + "%3", Text: "Enter", Confirm: "y"},
		{RecID: proto.PastePrefix + "%3", Text: "rm -rf /", Confirm: "y"},
		{RecID: proto.ChoosePrefix + "%3", Text: "1", Confirm: "y"},
		{RecID: "message:%3", Text: "go on", Confirm: "y"},
		{RecID: proto.WatchPrefix + "%3"},
	} {
		if res := act(t, c, fmt.Sprint("a", i), a); res.Err != phoneRefusal {
			t.Errorf("%s: %+v", a.RecID, res)
		}
	}
	if got := ran(); len(got) != 0 {
		t.Fatalf("a phone's act ran %q", got)
	}
}

func TestPhoneGetsPhoneSnapshots(t *testing.T) {
	s, ctx, _ := phoneTest(t, "toolu_1")
	c, _ := connectPhone(t, ctx, s)
	body := next(t, c, proto.KindSnapshot).Body
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"history", "found", "clones", "git", "processes"} {
		if _, ok := keys[k]; ok {
			t.Errorf("the phone got %q: %s", k, body)
		}
	}
	var ps proto.PhoneState
	if err := json.Unmarshal(body, &ps); err != nil {
		t.Fatal(err)
	}
	if ps.Host != "build-box" || len(ps.Sessions) != 1 || ps.Sessions[0].Pane != "%3" || ps.Sessions[0].Ask == nil {
		t.Fatalf("phone state %s", body)
	}
	var sessions []map[string]json.RawMessage
	if err := json.Unmarshal(keys["sessions"], &sessions); err != nil {
		t.Fatal(err)
	}
	if _, ok := sessions[0]["cwd"]; ok {
		t.Fatalf("the phone got a cwd: %s", body)
	}
}

func TestServiceHelloSaysPhone(t *testing.T) {
	s, ctx, _ := phoneTest(t, "toolu_1")
	if _, h := connectPhone(t, ctx, s); !h.Phone {
		t.Fatalf("hello %+v", h)
	}
}

func TestServiceHelloSaysPanes(t *testing.T) {
	s, ctx, _ := phoneTest(t, "toolu_1")
	if _, h := connectPhone(t, ctx, s); !h.Panes {
		t.Fatalf("hello %+v", h)
	}
}

// A phone's process is not in a pane, yet its pick is a person's: the
// gate's key line names them, as a console's terminal does.
func TestPhonePickLands(t *testing.T) {
	s, ctx, ran := phoneTest(t, "toolu_1")
	c, _ := connectPhone(t, ctx, s)
	res := act(t, c, "p", proto.Act{RecID: proto.PickPrefix + "%3", Confirm: "y", Text: phonePick("toolu_1", 1)})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if want := [][]string{{"tmux", "send-keys", "-t", "%3", "1"}}; fmt.Sprint(ran()) != fmt.Sprint(want) {
		t.Fatalf("ran %q, want %q", ran(), want)
	}
}

// A phone cannot say which pane it acts from: a wire From is dropped, so
// its pick never passes for an agent's or the stoker's.
func TestPhoneFromIsNotTakenFromTheWire(t *testing.T) {
	s, ctx, ran := phoneTest(t, "toolu_1")
	c, _ := connectPhone(t, ctx, s)
	res := act(t, c, "p", proto.Act{RecID: proto.PickPrefix + "%3", From: "%3", Confirm: "y", Text: phonePick("toolu_1", 1)})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if len(ran()) != 1 {
		t.Fatalf("ran %q", ran())
	}
}

func TestPhonePickToAMovedOnQuestionTypesNothing(t *testing.T) {
	s, ctx, ran := phoneTest(t, "toolu_2")
	c, _ := connectPhone(t, ctx, s)
	res := act(t, c, "p", proto.Act{RecID: proto.PickPrefix + "%3", Confirm: "y", Text: phonePick("toolu_1", 1)})
	if res.Err == "" {
		t.Fatalf("a pick to another question ran: %+v", res)
	}
	if got := ran(); len(got) != 0 {
		t.Fatalf("ran %q", got)
	}
}
