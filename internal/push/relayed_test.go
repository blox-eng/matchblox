package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// boxFP is build-box's own host key: its Host8 tags build-box's pushes.
const boxFP = "SHA256:Zb3PqQx8kq0y3yT0n5v2y1VbZ3lK0c9pZb7G1h2J3k4"

// paneHash is how a collapse id names a pane: 16 hex characters of its
// SHA-256.
func paneHash(pane string) string {
	sum := sha256.Sum256([]byte(pane))
	return hex.EncodeToString(sum[:8])
}

// TestRelayedWaitBuzzesWithTheHostsCollapseID: the desk buzzes a new wait
// on build-box, named build-box inside the seal, with build-box's Host8 and pane's hash as the
// collapse id, and the ticket the desk minted. build-box's own buzz of the
// same wait, to a phone paired with it, collapses into it.
func TestRelayedWaitBuzzesWithTheHostsCollapseID(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, key := answering(t, "a")
	s := newSender(t, r, c, p)
	var minted []string
	s.HostAnswers = func(host, sessionID, device string) (Answer, bool) {
		minted = append(minted, host+"|"+sessionID+"|"+device)
		a := theAnswer
		a.Ticket = "desk-ticket"
		return a, true
	}
	s.Answers = func(string, string) (Answer, bool) {
		t.Fatal("the desk minted a ticket of its own machine for build-box's wait")
		return Answer{}, false
	}
	box8 := Host8(boxFP)
	d := approval("approval", false, t0)

	s.handleHost("build-box", box8, d)
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v", ev)
	}
	if want := box8 + paneHash("%x"); ev[0].CollapseID != want {
		t.Fatalf("collapse id %q, want %q", ev[0].CollapseID, want)
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	if body.Buzz.Host != box8 || body.Buzz.Via != Host8(fp) || body.Buzz.ID != idOf("x") {
		t.Fatalf("buzz %+v", body.Buzz)
	}
	plain := sealedOf(t, ev, key)
	if !strings.HasPrefix(string(plain), `{"line":"build-box · api-x asks`) || !strings.Contains(string(plain), `"machine":"build-box"`) || !strings.Contains(string(plain), `"ticket":"desk-ticket"`) {
		t.Fatalf("sealed %s", plain)
	}
	if len(minted) != 1 || minted[0] != "build-box|x|a" {
		t.Fatalf("minted %q", minted)
	}

	c.add(time.Minute)
	s.handleHost("build-box", box8, d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("the same wait buzzed twice: %+v", ev)
	}

	// The desk's own wait carries the desk's Host8.
	s.handle(waiting("y"))
	if ev := ofKind(r.take(), "device"); len(ev) != 1 || ev[0].CollapseID != Host8(fp)+paneHash("%y") {
		t.Fatalf("the desk's own buzz: %+v", ev)
	}

	// build-box buzzes the same wait to a phone paired with it directly.
	direct := NewSender(r, phones{p}, openNumbers(t, t.TempDir()), t.TempDir(), boxFP, c.now)
	t.Cleanup(direct.Close)
	direct.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 1 || ev[0].CollapseID != box8+paneHash("%x") {
		t.Fatalf("build-box's own buzz: %+v", ev)
	}
}

// A host's waits and the desk's own keep their own 30 s: a wait on
// build-box does not hold back the desk's.
func TestRelayedWaitsKeepTheirOwnPace(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, c, p)
	s.handleHost("build-box", Host8(boxFP), waiting("x"))
	s.handle(waiting("y"))
	if ev := ofKind(r.take(), "device"); len(ev) != 2 {
		t.Fatalf("buzz events %+v, want build-box's and the desk's", ev)
	}
}

func TestRelayedEventPostsItsCollapseID(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		got = nil
		_ = json.Unmarshal(b, &got)
	}))
	defer srv.Close()
	rl := NewHTTPRelay(srv.URL, time.Second)
	if err := rl.Send(context.Background(), Event{Target: "dev-a", Kind: "device", Grant: "g", PushType: "alert", Priority: 10, CollapseID: "f10f7812%3", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if got["collapse_id"] != "f10f7812%3" {
		t.Fatalf("body %+v", got)
	}
	if err := rl.Send(context.Background(), Event{Target: "chan-a", Kind: "channel", Grant: "g", PushType: "liveactivity", Priority: 5, Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["collapse_id"]; ok {
		t.Fatalf("an event with no collapse id sends one: %+v", got)
	}
}

// A host whose Host8 the desk does not trust buzzes with no collapse id at
// all: a bare pane would fold the waits of two machines into one alert.
func TestAnUntrustedHostBuzzesWithNoCollapseID(t *testing.T) {
	r := &fakeRelay{}
	c := &clock{t: t0}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, c, p)
	s.handleHost("build-box", "", waiting("x"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 || ev[0].CollapseID != "" {
		t.Fatalf("an untrusted host's buzz: %+v, want no collapse id", ev)
	}
}
