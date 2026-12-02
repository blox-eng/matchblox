package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func focusService(t *testing.T) (*Service, *push.Numbers, *time.Time) {
	t.Helper()
	s := newTest(t, time.Hour)
	now := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	n, err := push.OpenNumbers(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.PushNumbers = n
	s.mu.Lock()
	s.cur.Sessions = []sample.Session{{Pane: "%1", Name: "api", SessionID: "sess-a"}}
	s.mu.Unlock()
	return s, n, &now
}

func focusOf(s *Service) *state.Focus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.Focus
}

// The focus act names the session of a number and its pane in the doc, so
// every console gets it with the next broadcast.
func TestTheFocusActNamesTheSession(t *testing.T) {
	s, n, now := focusService(t)
	num := n.Session("sess-a")
	if res := s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(num)), Text: "/dev/ttys004", Session: "matchblox-2"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if f := focusOf(s); f == nil || *f != (state.Focus{SessionID: "sess-a", Pane: "%1", Client: "/dev/ttys004", Console: "matchblox-2", At: *now}) {
		t.Fatalf("focus = %+v", f)
	}
	// A name that is no console's session names none: the first console takes it.
	*now = now.Add(time.Second)
	s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(num)), Text: "/dev/ttys004", Session: "work;kill-server"})
	if f := focusOf(s); f == nil || f.Console != "" {
		t.Fatalf("focus = %+v", f)
	}
	// A client that is not a tty name moves no client.
	*now = now.Add(time.Second)
	s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(num)), Text: "/dev/tty;kill-server"})
	if f := focusOf(s); f == nil || f.Client != "" || f.Pane != "%1" {
		t.Fatalf("focus = %+v", f)
	}
}

// A buzz names its session by its island number, which numbers.json keeps
// past 9 (the ⌥N of a card stops there): a tap on the buzz of the twelfth
// session opens that session, not the list (#572).
func TestTheFocusOfANumberPastNineNamesItsSession(t *testing.T) {
	s, n, _ := focusService(t)
	for i := range 11 {
		n.Session("old-" + strconv.Itoa(i))
	}
	num := n.Session("sess-a")
	if num <= 9 {
		t.Fatalf("number = %d, want one past 9", num)
	}
	if res := s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(num))}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if f := focusOf(s); f == nil || f.Gone || f.SessionID != "sess-a" || f.Pane != "%1" {
		t.Fatalf("focus = %+v", f)
	}
}

// A number of a session that ended, or one never given, is gone.
func TestTheFocusOfAnEndedSessionIsGone(t *testing.T) {
	s, n, now := focusService(t)
	ended := n.Session("sess-old")
	for _, num := range []int{ended, 99} {
		*now = now.Add(time.Second)
		if res := s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(num))}); res.Err != "" {
			t.Fatal(res.Err)
		}
		f := focusOf(s)
		if f == nil || !f.Gone || f.Pane != "" || !f.At.Equal(*now) {
			t.Fatalf("number %d: focus = %+v", num, f)
		}
	}
}

// Without the numbers the act resolves nothing and sets nothing: no
// console flashes a session as ended that may well run.
func TestTheFocusWithoutNumbersDoesNothing(t *testing.T) {
	s, _, _ := focusService(t)
	s.PushNumbers = nil
	if res := s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(1))}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if f := focusOf(s); f != nil {
		t.Fatalf("focus = %+v", f)
	}
}

func TestTheFocusActRefusesABadNumber(t *testing.T) {
	s, _, _ := focusService(t)
	for _, id := range []string{"focus:", "focus:x", "focus:0", "focus:-1", "focus:012", "focus:1 2", "focus:0123456789AB", "focus:0123456789a", "focus:0123456789abc"} {
		if res := s.act(context.Background(), proto.Act{RecID: id}); res.Err == "" {
			t.Errorf("%q: no error", id)
		}
		if f := focusOf(s); f != nil {
			t.Fatalf("%q: focus = %+v", id, f)
		}
	}
}

// A focus does not stick: a console that opens later than focusFor after
// it does not move.
func TestTheFocusEndsAfterAWhile(t *testing.T) {
	s, n, now := focusService(t)
	s.act(context.Background(), proto.Act{RecID: FocusAct(strconv.Itoa(n.Session("sess-a")))})
	*now = now.Add(focusFor - time.Second)
	s.publish(sample.Snapshot{At: *now}, func(state.Doc) {})
	if focusOf(s) == nil {
		t.Fatal("the focus ended too soon")
	}
	*now = now.Add(2 * time.Second)
	s.publish(sample.Snapshot{At: *now}, func(state.Doc) {})
	if f := focusOf(s); f != nil {
		t.Fatalf("focus = %+v after %v", f, focusFor+time.Second)
	}
}

// A session past the numbers has none: a tap on its card names it by its
// phone id, and the focus finds it without the numbers.
func TestTheFocusFindsASessionByItsPhoneID(t *testing.T) {
	s, _, now := focusService(t)
	s.PushNumbers = nil
	s.mu.Lock()
	s.cur.Sessions = append(s.cur.Sessions, sample.Session{Pane: "%7", Name: "web", SessionID: "sess-b", PID: 42, Start: 9})
	id := proto.PhoneID(s.cur.Sessions[1])
	s.mu.Unlock()
	if res := s.act(context.Background(), proto.Act{RecID: FocusAct(id), Text: "/dev/ttys004", Session: "matchblox-2"}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if f := focusOf(s); f == nil || *f != (state.Focus{SessionID: "sess-b", Pane: "%7", Client: "/dev/ttys004", Console: "matchblox-2", At: *now}) {
		t.Fatalf("focus = %+v", f)
	}
	// An id no session has is gone.
	*now = now.Add(time.Second)
	s.act(context.Background(), proto.Act{RecID: FocusAct("0123456789ab")})
	if f := focusOf(s); f == nil || !f.Gone || f.Pane != "" {
		t.Fatalf("focus = %+v", f)
	}
}

// An agent whose session id is not read yet (a hook or transcript still to
// come) runs all the same: a tap by its phone id finds its pane, never
// "That session ended."
func TestTheFocusFindsASessionWithNoSessionIDByItsPhoneID(t *testing.T) {
	s, _, _ := focusService(t)
	s.mu.Lock()
	s.cur.Sessions = append(s.cur.Sessions, sample.Session{Pane: "%9", Name: "fresh", PID: 7, Start: 3})
	id := proto.PhoneID(s.cur.Sessions[1])
	s.mu.Unlock()
	s.act(context.Background(), proto.Act{RecID: FocusAct(id)})
	if f := focusOf(s); f == nil || f.Gone || f.Pane != "%9" {
		t.Fatalf("focus = %+v", f)
	}
}

// An agent outside tmux whose session id is not read yet has nothing a
// console can open or match: a tap by its phone id leaves the consoles where
// they are, and never says "That session ended." of it.
func TestTheFocusOfAnIDWithNothingToOpenLeavesTheConsoles(t *testing.T) {
	s, _, _ := focusService(t)
	s.mu.Lock()
	s.cur.Sessions = append(s.cur.Sessions, sample.Session{Name: "outside", PID: 8, Start: 4})
	id := proto.PhoneID(s.cur.Sessions[1])
	s.mu.Unlock()
	if res := s.act(context.Background(), proto.Act{RecID: FocusAct(id)}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if f := focusOf(s); f != nil {
		t.Fatalf("focus = %+v, want none", f)
	}
}
