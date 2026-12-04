package push

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "push", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestHost8MatchesItsFixture: the tag is the first 8 hex characters of the
// SHA-256 in the fingerprint; the Swift tests read the same file.
func TestHost8MatchesItsFixture(t *testing.T) {
	var rows []struct{ Fingerprint, Host8 string }
	if err := json.Unmarshal(fixture(t, "host8.json"), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("host8.json has %d rows, want 3", len(rows))
	}
	for _, r := range rows {
		if got := Host8(r.Fingerprint); got != r.Host8 {
			t.Errorf("Host8(%q) = %q, want %q", r.Fingerprint, got, r.Host8)
		}
	}
}

// TestThePayloadsRoundTripTheirFixtures: each fixture reads into its type and
// writes back the same bytes, so Go and Swift agree on the wire.
func TestThePayloadsRoundTripTheirFixtures(t *testing.T) {
	for name, v := range map[string]any{
		"content-state.json":    new(ContentState),
		"buzz.json":             new(Buzz),
		"register-request.json": new(RegisterRequest),
		"register-reply.json":   new(RegisterReply),
	} {
		raw := fixture(t, name)
		if err := json.Unmarshal(raw, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var want bytes.Buffer
		if err := json.Compact(&want, raw); err != nil {
			t.Fatal(err)
		}
		if string(got) != want.String() {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want.String())
		}
	}
}

// TestARegistrationHoldsTheRequestInline: the request's fields sit beside the
// device id and the time, not under a key.
func TestARegistrationHoldsTheRequestInline(t *testing.T) {
	var r Registration
	in := `{"device":"0123456789ab","device_token":"tok","grants":{},"notify_key":"AQ==","buzz":true,"at":"2026-10-21T10:00:00Z"}`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	if r.DeviceToken != "tok" || !r.Buzz || r.Device != "0123456789ab" {
		t.Fatalf("got %+v", r)
	}
	out, _ := json.Marshal(r)
	if string(out) != in {
		t.Errorf("got %s", out)
	}
}

// TestTheContentStateFixtureHasNoName: every string in a content state is a
// tag, a phone id, a state, a need's kind, a window short name or a time; no
// name can leave the host.
func TestTheContentStateFixtureHasNoName(t *testing.T) {
	ok := regexp.MustCompile(`^([0-9a-f]{8}|[0-9a-f]{12}|command|burns|waits|done|out|quiet|5h|wk|mo|\d{4}-.*Z)$`)
	var doc any
	if err := json.Unmarshal(fixture(t, "content-state.json"), &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if !ok.MatchString(x) {
				t.Errorf("string %q may carry a name", x)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
}

// secretDoc is one session, api in /work/secret-client at %3 with pid 41,
// that asks at a drawn menu: its buzz and its island are what a phone gets
// for it.
func secretDoc() (state.Doc, sample.Session) {
	s := sample.Session{SessionID: "sid-api", Name: "api", Cwd: "/work/secret-client", Pane: "%3", PID: 41, Start: 917, Started: t0,
		Status: "idle", Permits: true}
	s.Progress = &sample.Progress{Pct: 40}
	s.Out = t0.Add(time.Hour)
	return doc([]sample.Session{s}, []queue.Item{{SessionID: s.SessionID, Pane: "%3", Name: "api",
		State: queue.StateQuestion, Since: t0, LastLine: "Deploy /work/secret-client?"}}), s
}

// sentPayloads is the buzz and the content state a sender sends one phone for d.
func sentPayloads(t *testing.T, d state.Doc) (buzz, island map[string]any) {
	t.Helper()
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, true)
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(d)
	for _, e := range r.take() {
		var body map[string]any
		if err := json.Unmarshal(e.Payload, &body); err != nil {
			t.Fatal(err)
		}
		switch e.Kind {
		case "device":
			if len(e.Payload) > 4096 {
				t.Errorf("the buzz is %d bytes, over the APNs limit", len(e.Payload))
			}
			buzz, _ = body["buzz"].(map[string]any)
		case "start":
			island, _ = body["aps"].(map[string]any)["content-state"].(map[string]any)
		}
	}
	if buzz == nil || island == nil {
		t.Fatalf("buzz %v, island %v", buzz, island)
	}
	return buzz, island
}

func keysOf(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func TestPayloadNamesSessionsOnlyByID(t *testing.T) {
	d, s := secretDoc()
	buzz, island := sentPayloads(t, d)
	id := sample.PhoneID(s)

	if got := keysOf(buzz); !slices.Equal(got, []string{"host", "id", "n", "sealed"}) {
		t.Errorf("buzz keys %v", got)
	}
	if buzz["id"] != id {
		t.Errorf("buzz id %v, want %s", buzz["id"], id)
	}
	needs, _ := island["needs"].([]any)
	if len(needs) != 1 {
		t.Fatalf("needs %v", island["needs"])
	}
	for _, e := range needs {
		need := e.(map[string]any)
		if got := keysOf(need); !slices.Equal(got, []string{"id", "kind", "n"}) {
			t.Errorf("need keys %v", got)
		}
		if need["id"] != id {
			t.Errorf("need id %v, want %s", need["id"], id)
		}
	}
	top, _ := island["top"].(map[string]any)
	if got := keysOf(top); !slices.Equal(got, []string{"asks", "id", "n", "out", "pct", "state"}) {
		t.Errorf("top keys %v", got)
	}
	if top["id"] != id {
		t.Errorf("top id %v, want %s", top["id"], id)
	}

	var walk func(where string, v any)
	walk = func(where string, v any) {
		switch x := v.(type) {
		case string:
			if x == "api" || x == "%3" || x == "41" || strings.Contains(x, "secret-client") || strings.HasPrefix(x, "/work") {
				t.Errorf("%s carries %q", where, x)
			}
		case float64:
			if x == 41 {
				t.Errorf("%s carries the pid", where)
			}
		case []any:
			for _, e := range x {
				walk(where, e)
			}
		case map[string]any:
			for _, e := range x {
				walk(where, e)
			}
		}
	}
	walk("buzz", buzz)
	walk("island", island)
}

func TestBuzzAndIslandCarryTheID(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	d := waiting("x", "y")
	for i := range d.Sessions {
		d.Sessions[i].Pane, d.Sessions[i].PID = fmt.Sprintf("%%%d", i+1), 100+i
	}
	s.handle(d)
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v", ev)
	}
	var body struct{ Buzz Buzz }
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	if want := sample.PhoneID(d.Sessions[1]); body.Buzz.ID != want {
		t.Errorf("Buzz.ID %q, want %q (the newest wait, y)", body.Buzz.ID, want)
	}

	cs := Build(d, fp, s.n, t0)
	byN := map[int]string{}
	for _, x := range d.Sessions {
		byN[s.n.Session(x.SessionID)] = sample.PhoneID(x)
	}
	if len(cs.Needs) != 2 {
		t.Fatalf("needs %+v", cs.Needs)
	}
	for _, nd := range cs.Needs {
		if nd.ID != byN[nd.N] {
			t.Errorf("need %d id %q, want %q", nd.N, nd.ID, byN[nd.N])
		}
	}
	if cs.Top == nil || cs.Top.ID != byN[cs.Top.N] {
		t.Errorf("top %+v, want id %q", cs.Top, byN[cs.Top.N])
	}

	if *update {
		var b Buzz
		if err := json.Unmarshal(fixture(t, "buzz.json"), &b); err != nil {
			t.Fatal(err)
		}
		b.ID = sample.PhoneID(sample.Session{Pane: "%3", PID: 4242, Start: 917})
		out, _ := json.Marshal(b)
		if err := os.WriteFile(filepath.Join("..", "..", "testdata", "push", "buzz.json"), append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var v Buzz
	if err := json.Unmarshal(fixture(t, "buzz.json"), &v); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(v.ID) {
		t.Errorf("buzz.json id %q is not a phone id", v.ID)
	}
}
