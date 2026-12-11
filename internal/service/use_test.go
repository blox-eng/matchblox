package service

import (
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/engage"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// useTest is a service that counts use in memory, with sessions one and
// two listed in %1 and %2.
func useTest(t *testing.T) (*Service, *muxtest.Fake) {
	t.Helper()
	s := newTest(t, time.Hour)
	st, err := engage.Open("")
	if err != nil {
		t.Fatal(err)
	}
	s.Use = st
	f := &muxtest.Fake{}
	s.Mux = f
	publishSessions(s, nil, numbered("1", 11), numbered("2", 12))
	return s, f
}

// near: a score fades a little while a test runs.
func near(got, want float64) bool { return got > want-0.01 && got < want+0.01 }

func scoreOf(s *Service, pane string) float64 {
	x, _ := s.sessionAt(pane)
	return s.Use.Score(useKey(x), s.now())
}

func TestAnAnswerCountsAsASend(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "answer:%1", Console: true}, proto.Result{}, false)
	if got := scoreOf(s, "%1"); !near(got, engage.Send) {
		t.Fatalf("an answer from the console scored %v, want %v", got, engage.Send)
	}
	s.usedBy(proto.Act{RecID: proto.ChoosePrefix + "%2", Phone: "p1"}, proto.Result{}, false)
	if got := scoreOf(s, "%2"); !near(got, engage.Send) {
		t.Fatalf("a pick from a phone scored %v, want %v", got, engage.Send)
	}
}

func TestAnAgentsSendIsNoUse(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "message:%1", From: "%2", FromPlaced: true}, proto.Result{}, false)
	if got := scoreOf(s, "%1"); got != 0 {
		t.Fatalf("an agent's message scored %v", got)
	}
}

func TestARefusedAnswerIsNoUse(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "answer:%1", Console: true}, proto.Result{Err: "not waiting"}, false)
	if got := scoreOf(s, "%1"); got != 0 {
		t.Fatalf("a refused answer scored %v", got)
	}
}

func TestANonTypingActIsNoUse(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "rename:%1", Console: true}, proto.Result{}, false)
	if got := scoreOf(s, "%1"); got != 0 {
		t.Fatalf("a rename scored %v", got)
	}
}

func TestARelayedPersonActCountsOnItsHost(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "answer:%1", Person: true}, proto.Result{}, true)
	if got := scoreOf(s, "%1"); !near(got, engage.Send) {
		t.Fatalf("a person's act from the desk scored %v, want %v", got, engage.Send)
	}
}

func TestAnAgentsRelayedSendIsNoUse(t *testing.T) {
	s, _ := useTest(t)
	s.usedBy(proto.Act{RecID: "message:%1"}, proto.Result{}, true) // the desk did not mark it
	s.usedBy(proto.Act{RecID: "message:%2", Person: true}, proto.Result{}, false)
	if a, b := scoreOf(s, "%1"), scoreOf(s, "%2"); a != 0 || b != 0 {
		t.Fatalf("unmarked relayed send scored %v; a mark from no desk scored %v", a, b)
	}
}

func TestTheDeskMarksAPersonsForwardedAct(t *testing.T) {
	for _, c := range []struct {
		a    proto.Act
		want bool
	}{
		{proto.Act{RecID: "answer:%1", Console: true}, true},
		{proto.Act{RecID: "answer:%1", Phone: "p1"}, true},
		{proto.Act{RecID: "message:%1", From: "%4", FromPlaced: true}, false},
		{proto.Act{RecID: "message:%1", Person: true}, false}, // a mark is the desk's to set
	} {
		if got := forwarded(c.a, "v1"); got.Person != c.want || got.From != "" || got.Host != "" || got.Viewer != "v1" {
			t.Errorf("forwarded %+v = %+v, want Person %v", c.a, got, c.want)
		}
	}
}

func TestARelayedActCountsOnItsHostOnly(t *testing.T) {
	s, _ := useTest(t)
	// The desk's side of a relayed act: it forwards, and runs no act.
	s.usedBy(proto.Act{RecID: "answer:%1", Console: true, Host: "build-box"}, proto.Result{}, false)
	if got := scoreOf(s, "%1"); got != 0 {
		t.Fatalf("the desk counted an act it relayed: %v", got)
	}
}

func TestFocusCountsAMinute(t *testing.T) {
	s, f := useTest(t)
	f.Active = []string{"%1"}
	publishSessions(s, nil, numbered("1", 11), numbered("2", 12))
	if got := scoreOf(s, "%1"); !near(got, engage.Minute) {
		t.Fatalf("a focused minute scored %v, want %v", got, engage.Minute)
	}
	if got := scoreOf(s, "%2"); got != 0 {
		t.Fatalf("an unfocused pane scored %v", got)
	}
}

func TestPublishedUseReachesTheSnapshot(t *testing.T) {
	s, f := useTest(t)
	f.Active = []string{"%1"}
	start := time.Now()
	for m := range 11 {
		at := start.Add(time.Duration(m) * time.Minute)
		s.Now = func() time.Time { return at }
		s.publish(sample.Snapshot{At: at, Sessions: []sample.Session{numbered("1", 11), numbered("2", 12)}}, func(state.Doc) {})
	}
	for _, x := range s.State().Sessions {
		if x.Name == "1" && x.Use <= 0 {
			t.Fatalf("ten focused minutes published %v", x.Use)
		}
		if x.Name == "2" && x.Use != 0 {
			t.Fatalf("an unused session published %v", x.Use)
		}
	}
}

// TestAStreamCountsALookSendsAndMinutes: an open is a look, a Return a
// send, other keys an active minute; a resumed open is no new look.
func TestAStreamCountsALookSendsAndMinutes(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	xa, a := agentOn(t, tmux, server, api, "exec cat")
	xa.SessionID = "sid-api"
	s := listed(t, xa)
	st, _ := engage.Open("")
	s.Use = st
	score := func() float64 { return st.Score("sid-api", s.now()) }
	c := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	stream := openOver(t, c, "o1", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20}).Stream
	repliesOf(c)
	if got := score(); !near(got, engage.Look) {
		t.Fatalf("an open scored %v, want %v", got, engage.Look)
	}
	_ = c.Send(proto.KindInput, "i1", proto.PaneInput{Stream: stream, Data: []byte("l")})
	_ = c.Send(proto.KindInput, "i2", proto.PaneInput{Stream: stream, Data: []byte("ok\r")})
	until(t, "ok in api", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", a), "ok") })
	if got, want := score(), engage.Look+engage.Minute+engage.Send; got < want-0.01 || got > want+0.01 {
		t.Fatalf("a key and a Return scored %v, want %v", got, want)
	}
	c.Close()
	until(t, "the stream parked", func() bool { return parked(s, stream) })
	before := score()
	back := helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone})
	if got := openOver(t, back, "o2", proto.PaneOpen{ID: sample.PhoneID(xa), Cols: 40, Rows: 20, Resume: &proto.PaneResume{Stream: stream}}); !got.Resumed {
		t.Fatalf("the resume: %+v", got)
	}
	if got := score(); got > before+0.01 {
		t.Fatalf("a resumed open scored %v over %v", got-before, before)
	}
}
