package service

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/menu"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

const (
	phone      = "0123456789ab"
	otherPhone = "ba9876543210"
)

// phoneAct answers with pick, by the ticket in ans, as the service takes
// it from the paired phone device: placed, as the person.
func phoneAct(ans push.Answer, pick push.Pick, device string) proto.Act {
	key := menu.Pick{N: pick.N, Text: pick.Text}.Key()
	return proto.Act{
		RecID: proto.ChoosePrefix + ans.Pane, Ticket: ans.Ticket, Phone: device, FromPlaced: device != "",
		PID: ans.PID, Start: ans.Start, Text: key + "\x00" + pick.Text + "\x00" + ans.Sign,
	}
}

func mint(t *testing.T, s *Service) push.Answer {
	t.Helper()
	ans, ok := s.mintTicket("%3", phone)
	if !ok {
		t.Fatal("no ticket for the menu")
	}
	return ans
}

func TestAPhoneAnswerWithItsTicketTypes(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	if ans.Pane != "%3" || ans.Approve != (push.Pick{N: 1, Text: "Yes"}) || ans.Sign != menu.Sign(chooseScreen) || len(ans.Ticket) != 32 {
		t.Fatalf("answer %+v", ans)
	}
	res := s.act(t.Context(), phoneAct(ans, ans.Approve, phone))
	if want := []string{"tmux", "send-keys", "-t", "%3", "-l", "--", "1"}; res.Err != "" || len(*ran) != 1 || !slices.Equal((*ran)[0], want) {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
}

func TestAPhoneActWithNoTicketIsRefused(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	a := phoneAct(ans, ans.Approve, phone)
	a.Ticket = ""
	res := s.act(t.Context(), a)
	if res.Err != "not sent: only the console or your paired phone answers a menu" || len(*ran) != 0 {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
	a.Ticket = strings.Repeat("0", 32)
	if res := s.act(t.Context(), a); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("a made-up ticket: %+v, ran %q", res, *ran)
	}
}

// TestATicketOfAnotherDeviceIsRefused: the ticket dies when shown, so the
// device it was for cannot use it after.
func TestATicketOfAnotherDeviceIsRefused(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	if res := s.act(t.Context(), phoneAct(ans, ans.Approve, otherPhone)); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
	if res := s.act(t.Context(), phoneAct(ans, ans.Approve, phone)); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("a shown ticket still works: %+v, ran %q", res, *ran)
	}
}

func TestATicketWorksOnce(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	if res := s.act(t.Context(), phoneAct(ans, ans.Approve, phone)); res.Err != "" {
		t.Fatal(res.Err)
	}
	if res := s.act(t.Context(), phoneAct(ans, ans.Approve, phone)); res.Err == "" || len(*ran) != 1 {
		t.Fatalf("second use: %+v, ran %q", res, *ran)
	}
}

func TestAPhoneAnswerAfterTheMenuChangedTypesNothing(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	changed := strings.Replace(chooseScreen, "go test ./...", "rm -rf build/", 1)
	s.Capture = func([]string) map[string]string { return map[string]string{"%3": changed} }
	if res := s.act(t.Context(), phoneAct(ans, ans.Approve, phone)); res.Err != proto.QuestionChanged || len(*ran) != 0 {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
}

func TestAPhoneAnswerToAnotherProcessTypesNothing(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	for _, change := range []func(*proto.Act){
		func(a *proto.Act) { a.PID++ },
		func(a *proto.Act) { a.Start++ },
	} {
		ans := mint(t, s)
		a := phoneAct(ans, ans.Approve, phone)
		change(&a)
		if res := s.act(t.Context(), a); res.Err == "" || len(*ran) != 0 {
			t.Fatalf("%+v, ran %q", res, *ran)
		}
	}
}

// TestATicketAnswersOnlyItsApproveOrReject: another option of the same
// menu, say "don't ask again", is no answer the notification offered.
func TestATicketAnswersOnlyItsApproveOrReject(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	ans := mint(t, s)
	other := push.Pick{N: 2, Text: "Yes, and don't ask again for go test commands"}
	if res := s.act(t.Context(), phoneAct(ans, other, phone)); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("%+v, ran %q", res, *ran)
	}
	ans = mint(t, s)
	if res := s.act(t.Context(), phoneAct(ans, ans.Reject, phone)); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("the reject: %+v, ran %q", res, *ran)
	}
}

func TestTicketsKeepTheNewest64(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	first := mint(t, s)
	var last push.Answer
	for range 64 {
		last = mint(t, s)
	}
	if res := s.act(t.Context(), phoneAct(first, first.Approve, phone)); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("the 65th ticket kept the first: %+v", res)
	}
	if res := s.act(t.Context(), phoneAct(last, last.Approve, phone)); res.Err != "" {
		t.Fatalf("the newest: %+v", res)
	}
}

// phoneOver sends one act over a connection whose hello says it is the
// phone device, from the process pid.
func phoneOver(t *testing.T, s *Service, pid int, device string, a proto.Act) proto.Result {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x, y := net.Pipe()
	go s.HandlePeer(ctx, transport.NewConn(y), pid) //nolint:errcheck // ends with the test
	c := transport.NewConn(x)
	defer c.Close()
	sent := make(chan error, 1)
	go func() {
		sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientPhone, Device: device})
	}()
	next(t, c, proto.KindHello)
	if err := within(t, sent, "sent hello"); err != nil {
		t.Fatal(err)
	}
	go func() { _ = c.Send(proto.KindAct, "x", a) }()
	var res proto.Result
	if err := json.Unmarshal(next(t, c, proto.KindResult).Body, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// TestAPhoneHelloFromAnAgentsPaneIsNotAPhone: another agent can dial the
// socket and say it is the phone. Its pane says otherwise, and so does a
// device id that no pairing gives.
func TestAPhoneHelloFromAnAgentsPaneIsNotAPhone(t *testing.T) {
	s, ran := chooseTest(t, chooseScreen)
	x, _ := s.sessionAt("%3")
	s.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{x, {PID: 50, Start: 7, Pane: "%5", Name: "ember", SessionID: "s5", Agent: "claude"}}}, func(state.Doc) {})
	s.PeerPane = func(pid int) string { return map[int]string{100: "%5"}[pid] }
	ans := mint(t, s)
	if res := phoneOver(t, s, 100, phone, phoneAct(ans, ans.Approve, "")); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("from an agent's pane: %+v, ran %q", res, *ran)
	}
	hello := proto.Hello{Client: proto.ClientPhone, Device: phone}
	if d := s.phoneOf(hello, 100, proto.Act{From: "%5", FromKnown: true}); d != "" {
		t.Fatalf("an agent's pane is the phone %q", d)
	}
	ans = mint(t, s)
	if res := phoneOver(t, s, 555, "../../etc", phoneAct(ans, ans.Approve, "")); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("a bad device id: %+v, ran %q", res, *ran)
	}
	ans = mint(t, s)
	a := phoneAct(ans, ans.Approve, "")
	a.Phone = "the wire never sets this"
	if res := phoneOver(t, s, 555, phone, a); res.Err != "" || len(*ran) != 1 {
		t.Fatalf("the phone itself: %+v, ran %q", res, *ran)
	}
}

// TestAPhoneRejectsAPlanWithEsc: a plan's ticket carries Esc as its reject,
// and a permission's ticket takes no Esc.
func TestAPhoneRejectsAPlanWithEsc(t *testing.T) {
	plan := planScreen(t)
	s, ran := chooseTest(t, plan)
	ans := mint(t, s)
	if ans.Reject != (push.Pick{}) {
		t.Fatalf("a plan's reject %+v", ans.Reject)
	}
	if res := s.act(t.Context(), phoneAct(ans, ans.Reject, phone)); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	if want := []string{"tmux", "send-keys", "-t", "%3", "Escape"}; len(*ran) != 1 || !slices.Equal((*ran)[0], want) {
		t.Fatalf("ran %q, want %q", *ran, want)
	}

	s, ran = chooseTest(t, chooseScreen)
	ans = mint(t, s)
	if res := s.act(t.Context(), phoneAct(ans, push.Pick{}, phone)); res.Err == "" || len(*ran) != 0 {
		t.Fatalf("Esc on a permission: %+v, ran %q", res, *ran)
	}
}

// TestAPhoneHelloRunsNoOtherAct: any local process can say hello as the
// phone. Outside every pane, that hello answers a menu by ticket and does
// nothing else: it types no message and no answer, which a command from
// there may not either.
func TestAPhoneHelloRunsNoOtherAct(t *testing.T) {
	for _, a := range []proto.Act{
		{RecID: "message:%3", Confirm: "y", Text: "rm -rf build/"},
		{RecID: "answer:%3", Confirm: "y", Text: "yes"},
	} {
		x := flintAuth()
		x.Busy, x.Status, x.Agent = false, "idle", "claude"
		s, ran := holdsTest(t, x)
		s.PeerPane = func(int) string { return "" }
		s.TTYPane = func(int) (string, bool) { return "", false } // detached: no pane, no terminal
		a.PID, a.Start = x.PID, x.Start
		if res := actOver(t, s, 555, proto.ClientCLI, a); res.Err == "" || len(*ran) != 0 {
			t.Fatalf("%s from a command: %+v, ran %q", a.RecID, res, *ran)
		}
		if res := phoneOver(t, s, 555, phone, a); res.Err == "" || len(*ran) != 0 {
			t.Errorf("%s: %+v, ran %q", a.RecID, res, *ran)
		}
	}
}

// TestMintAnswerFindsTheSessionByID: the push sender knows a wait by its
// session id; the ticket is for that session's pane and the device asked.
func TestMintAnswerFindsTheSessionByID(t *testing.T) {
	s, _ := chooseTest(t, chooseScreen)
	ans, ok := s.MintAnswer("s1", phone)
	if !ok || ans.Pane != "%3" || ans.PID != 9 || ans.Start != 3 || len(ans.Ticket) != 32 {
		t.Fatalf("answer %+v, %v", ans, ok)
	}
	if _, ok := s.MintAnswer("nobody", phone); ok {
		t.Fatal("a ticket for a session that does not exist")
	}
	if _, ok := s.MintAnswer("", phone); ok {
		t.Fatal("a ticket for no session id")
	}
}
