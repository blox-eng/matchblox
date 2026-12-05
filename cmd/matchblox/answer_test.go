package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
)

const answerTicket = "00112233445566778899aabbccddeeff"

type gotAnswer struct {
	hello proto.Hello
	act   proto.Act
	more  bool
}

// fakeChooser is a service socket that takes one hello and one act, and
// replies res to it. It sends what it got on the returned channel.
func fakeChooser(t *testing.T, res proto.Result) (string, <-chan gotAnswer) {
	t.Helper()
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan gotAnswer, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		c := transport.NewConn(nc)
		defer c.Close()
		var g gotAnswer
		defer func() { got <- g }()
		env, err := c.Recv()
		if err != nil || env.Kind != proto.KindHello || json.Unmarshal(env.Body, &g.hello) != nil {
			return
		}
		c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
		c.Send(proto.KindSnapshot, "", proto.State{})
		env, err = c.Recv()
		if err != nil || env.Kind != proto.KindAct || json.Unmarshal(env.Body, &g.act) != nil {
			return
		}
		res.ActID = env.ID
		c.Send(proto.KindResult, env.ID, res)
		_, err = c.Recv()
		g.more = err == nil
	}()
	return sock, got
}

func answerLine(t *testing.T, n int, text string) string {
	t.Helper()
	b, err := json.Marshal(answerRequest{Ticket: answerTicket, Pane: "%3", PID: 4242, Start: 987654, N: n, Text: text, Sign: "s1gn"})
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func answer(t *testing.T, sock, in string) string {
	t.Helper()
	var out bytes.Buffer
	if err := answerMain(sock, strings.NewReader(in), &out, regID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), answerTicket) {
		t.Fatalf("the reply holds the ticket: %s", out.String())
	}
	return strings.TrimSpace(out.String())
}

// TestAnswerMainSendsOneAct: the phone's one line is one choose act, said
// as the paired phone, with its ticket and the agent it saw.
func TestAnswerMainSendsOneAct(t *testing.T) {
	for name, c := range map[string]struct {
		n          int
		text, want string
	}{
		"approve": {1, "Yes", "1\x00Yes\x00s1gn"},
		"esc":     {0, "", "Escape\x00\x00s1gn"},
	} {
		t.Run(name, func(t *testing.T) {
			sock, got := fakeChooser(t, proto.Result{})
			if reply := answer(t, sock, answerLine(t, c.n, c.text)); reply != `{"ok":true}` {
				t.Fatalf("reply = %s", reply)
			}
			g := <-got
			if g.hello.Client != proto.ClientPhone || g.hello.Device != regID || g.hello.Version != proto.Version {
				t.Fatalf("hello = %+v", g.hello)
			}
			want := proto.Act{RecID: proto.ChoosePrefix + "%3", Ticket: answerTicket, PID: 4242, Start: 987654, Text: c.want}
			if g.act != want {
				t.Fatalf("act = %+v, want %+v", g.act, want)
			}
			if g.more {
				t.Fatal("answer sent more than one act")
			}
		})
	}
}

// TestAnswerForARelayedRowNamesItsMachine: a buzz the desk relays from
// build-box is answered to the desk, and the act names build-box, so the
// desk sends it on there and never to its own pane of that number.
func TestAnswerForARelayedRowNamesItsMachine(t *testing.T) {
	sock, got := fakeChooser(t, proto.Result{})
	b, _ := json.Marshal(answerRequest{Ticket: answerTicket, Pane: "%3", PID: 4242, Start: 987654, N: 1, Text: "Yes", Sign: "s1gn", Host: "build-box"})
	if reply := answer(t, sock, string(b)+"\n"); reply != `{"ok":true}` {
		t.Fatalf("reply = %s", reply)
	}
	want := proto.Act{RecID: proto.ChoosePrefix + "%3", Ticket: answerTicket, PID: 4242, Start: 987654, Text: "1\x00Yes\x00s1gn", Host: "build-box"}
	if g := <-got; g.act != want {
		t.Fatalf("act = %+v, want %+v", g.act, want)
	}
}

func TestAnswerMainSaysTheQuestionChanged(t *testing.T) {
	sock, _ := fakeChooser(t, proto.Result{Err: proto.QuestionChanged})
	if reply := answer(t, sock, answerLine(t, 1, "Yes")); reply != `{"ok":false,"error":"The question changed. Open the match to see it."}` {
		t.Fatalf("reply = %s", reply)
	}
}

func TestAnswerMainWithoutAServiceSaysSo(t *testing.T) {
	if reply := answer(t, isolate(t), answerLine(t, 1, "Yes")); reply != `{"ok":false,"error":"matchblox is not running: matchblox serve"}` {
		t.Fatalf("reply = %s", reply)
	}
}

// listenCounting is a service socket that only counts who dials it.
func listenCounting(t *testing.T) (string, func() int) {
	t.Helper()
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	dials := make(chan net.Conn, 8)
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				close(dials)
				return
			}
			dials <- nc
		}
	}()
	return sock, func() int {
		l.Close()
		n := 0
		for nc := range dials {
			nc.Close()
			n++
		}
		return n
	}
}

// Hostile: a line over 4 KiB, or one that does not read as an answer, is
// refused before the service is dialled.
func TestAnswerMainRefusesALongLine(t *testing.T) {
	long := answerLine(t, 1, strings.Repeat("y", 4096))
	if len(long) <= 4096 {
		t.Fatalf("the line is only %d bytes", len(long))
	}
	sock, dials := listenCounting(t)
	if reply := answer(t, sock, long); reply != `{"ok":false,"error":"bad request"}` {
		t.Fatalf("reply = %s", reply)
	}
	if n := dials(); n != 0 {
		t.Fatalf("dialled the service %d times", n)
	}
}

func TestAnswerMainRefusesABadRequest(t *testing.T) {
	ok := answerRequest{Ticket: answerTicket, Pane: "%3", PID: 4242, Start: 987654, N: 1, Text: "Yes", Sign: "s1gn"}
	line := func(f func(r *answerRequest)) string {
		r := ok
		f(&r)
		b, _ := json.Marshal(r)
		return string(b) + "\n"
	}
	for name, in := range map[string]string{
		"not json":          "matchblox\n",
		"unterminated":      strings.Repeat("{", 5000),
		"no ticket":         line(func(r *answerRequest) { r.Ticket = "" }),
		"no sign":           line(func(r *answerRequest) { r.Sign = "" }),
		"n over 9":          line(func(r *answerRequest) { r.N = 10 }),
		"n under 0":         line(func(r *answerRequest) { r.N = -1 }),
		"nul in text":       line(func(r *answerRequest) { r.Text = "Yes\x001" }),
		"nul in sign":       line(func(r *answerRequest) { r.Sign = "s\x00x" }),
		"pane not a pane":   line(func(r *answerRequest) { r.Pane = "%3;x" }),
		"no pane":           line(func(r *answerRequest) { r.Pane = "" }),
		"host like a flag":  line(func(r *answerRequest) { r.Host = "-oProxyCommand=x" }),
		"host with a space": line(func(r *answerRequest) { r.Host = "build box" }),
	} {
		t.Run(name, func(t *testing.T) {
			sock, dials := listenCounting(t)
			if reply := answer(t, sock, in); reply != `{"ok":false,"error":"bad request"}` {
				t.Fatalf("reply = %s", reply)
			}
			if n := dials(); n != 0 {
				t.Fatalf("dialled the service %d times", n)
			}
		})
	}
}

func TestAnswerMainRefusesASlowPhone(t *testing.T) {
	old := registerReadTimeout
	registerReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { registerReadTimeout = old })
	sock, dials := listenCounting(t)
	r, w := io.Pipe()
	defer w.Close()
	var out bytes.Buffer
	if err := answerMain(sock, r, &out, regID); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != `{"ok":false,"error":"too slow"}` {
		t.Fatalf("reply = %s", got)
	}
	if n := dials(); n != 0 {
		t.Fatalf("dialled the service %d times", n)
	}
}
