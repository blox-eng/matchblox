package proto

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func TestStateFoundRoundTrip(t *testing.T) {
	want := State{Found: &Found{Consent: "yes", Repos: []Checkout{{Path: "/h/a", Main: "/h/m", Remote: "git@h:o/a.git", Branch: "main", Active: time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)}}}}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got State
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Found, want.Found) {
		t.Fatalf("got %+v, want %+v", got.Found, want.Found)
	}
}

func TestStateWithoutFound(t *testing.T) {
	b, err := json.Marshal(State{})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(`"found"`)) {
		t.Fatalf("a snapshot with no Found carries the key: %s", b)
	}
}

func TestRoundTripEveryKind(t *testing.T) {
	at := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		kind Kind
		body any
		into any
	}{
		{KindHello, Hello{Version: Version, Binary: "v0.1.0", Host: "ws-1", OS: "linux", Arch: "amd64"}, &Hello{}},
		{KindSnapshot, State{
			Doc: state.Doc{
				Snapshot:        sample.Snapshot{At: at},
				Recommendations: []advice.Rec{{ID: "r1", Level: "warn", Title: "t", Evidence: "e"}},
			},
			History: &history.Series{Points: []history.Point{{At: at, CPU: 12.5}}},
		}, &State{}},
		{KindEvent, Event{Type: "alert", Text: "swap", Pane: "%1"}, &Event{}},
		{KindAct, Act{RecID: "r1", Which: "secondary", Confirm: "y"}, &Act{}},
		{KindResult, Result{ActID: "a1", Ran: [][]string{{"kill", "1"}}, Skipped: []string{"already done"}, Err: ""}, &Result{}},
		{KindStoker, map[string]string{"mode": "off"}, &map[string]string{}},
		{KindError, Error{Text: "bad"}, &Error{}},
	}
	var buf bytes.Buffer
	for _, c := range cases {
		if err := Encode(&buf, c.kind, "id-"+string(c.kind), c.body); err != nil {
			t.Fatalf("%s: encode: %v", c.kind, err)
		}
	}
	r := bufio.NewReader(&buf)
	for _, c := range cases {
		env, err := Decode(r)
		if err != nil {
			t.Fatalf("%s: decode: %v", c.kind, err)
		}
		if env.Kind != c.kind || env.ID != "id-"+string(c.kind) {
			t.Fatalf("got kind %q id %q, want %q", env.Kind, env.ID, c.kind)
		}
		if err := json.Unmarshal(env.Body, c.into); err != nil {
			t.Fatalf("%s: body: %v", c.kind, err)
		}
		if got := reflect.ValueOf(c.into).Elem().Interface(); !reflect.DeepEqual(got, c.body) {
			t.Fatalf("%s: got %#v, want %#v", c.kind, got, c.body)
		}
	}
}

func TestDecodeRejectsHugeLine(t *testing.T) {
	line := `{"kind":"event","body":"` + strings.Repeat("a", 17<<20) + "\"}\n"
	_, err := Decode(bufio.NewReader(strings.NewReader(line)))
	if !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("got %v, want ErrLineTooLong", err)
	}
}

func TestEachMessageIsOneLine(t *testing.T) {
	var buf bytes.Buffer
	if err := Encode(&buf, KindEvent, "", Event{Text: "a\nb"}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(buf.String(), "\n"); n != 1 || !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("want exactly one trailing newline, got %q", buf.String())
	}
}

func TestStartNotesAreTheSkipsOfARunAct(t *testing.T) {
	linked, shared, copied := NotLinked+"permission denied", StillShared+"/a -> /b: outside the default", NotCopied+"/d/pipe: not a file, folder or link"
	for _, c := range []struct {
		r    Result
		want []string
	}{
		{Result{Skipped: []string{linked}}, []string{linked}},
		{Result{Skipped: []string{shared, copied, CopyGoesOn}}, []string{shared, copied, CopyGoesOn}},
		{Result{Skipped: []string{linked, RecordWritten}}, []string{linked, RecordWritten}},
		{Result{Skipped: []string{NotRefreshed + "switched now"}}, []string{NotRefreshed + "switched now"}},
		{Result{}, nil},
		{Result{Skipped: []string{"guard stopped it"}}, nil},
		{Result{Skipped: []string{linked, "guard stopped it"}}, nil},
		{Result{Err: "no tmux", Skipped: []string{linked}}, nil},
	} {
		got, ok := StartNotes(c.r)
		if ok != (c.want != nil) || !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q %v", c.r, got, ok)
		}
	}
}

func TestNotesNameFiveThenHowManyMore(t *testing.T) {
	items := []string{"a", "b", "c", "d", "e", "f", "g"}
	want := []string{NotCopied + "a", NotCopied + "b", NotCopied + "c", NotCopied + "d", NotCopied + "e", NotCopied + "and 2 more"}
	if got := Notes(NotCopied, items); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if got := Notes(NotCopied, items[:5]); len(got) != 5 || got[4] != NotCopied+"e" {
		t.Fatalf("%q", got)
	}
	if got := Notes(NotCopied, nil); got != nil {
		t.Fatalf("%q", got)
	}
}

func TestSwitchAgentOmitsNoRefresh(t *testing.T) {
	b, err := json.Marshal(SwitchAgent{Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(`"no_refresh"`)) {
		t.Fatalf("a switch that does not skip the refresh carries the key: %s", b)
	}
	b, err = json.Marshal(SwitchAgent{Agent: "codex", NoRefresh: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"no_refresh":true`)) {
		t.Fatalf("a switch that skips the refresh lacks the key: %s", b)
	}
}

func TestStateCarriesRefreshes(t *testing.T) {
	want := State{Refreshes: []Refresh{{Pane: "%1"}}}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got State
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Refreshes, want.Refreshes) {
		t.Fatalf("got %+v, want %+v", got.Refreshes, want.Refreshes)
	}
}

// TestHostsAndRelayFieldsRoundTrip: a console reads every machine's link
// from the service, and an act, an open and a hello name the machine; an
// old message carries none of the new keys.
func TestHostsAndRelayFieldsRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		kind Kind
		body any
		into any
	}{
		{KindHosts, HostsState{Hosts: []HostLink{
			{Name: "build-box", Status: "up", State: &State{Doc: state.Doc{Snapshot: sample.Snapshot{At: at}}},
				Hello: &Hello{Version: Version, Host: "build-box", HostKeys: []string{"SHA256:bb"}, Host8: "b0x00001"}},
			{Name: "ws-2", Status: "down", Why: "ssh: connect timed out", Lost: true, Redialing: true, Backoff: 4 * time.Second},
		}}, &HostsState{}},
		{KindAct, Act{RecID: "park:%3", Which: "primary", Text: "on", Host: "build-box"}, &Act{}},
		{KindHello, Hello{Version: Version, Host: "desk", Client: ClientConsole, List: true, Relay: true,
			HostKeys: []string{"SHA256:desk"}, Host8: "d35k0001"}, &Hello{}},
	}
	var buf bytes.Buffer
	for _, c := range cases {
		if err := Encode(&buf, c.kind, "", c.body); err != nil {
			t.Fatalf("%s: encode: %v", c.kind, err)
		}
	}
	r := bufio.NewReader(&buf)
	for _, c := range cases {
		env, err := Decode(r)
		if err != nil {
			t.Fatalf("%s: decode: %v", c.kind, err)
		}
		if env.Kind != c.kind {
			t.Fatalf("got kind %q, want %q", env.Kind, c.kind)
		}
		if err := json.Unmarshal(env.Body, c.into); err != nil {
			t.Fatalf("%s: body: %v", c.kind, err)
		}
		if got := reflect.ValueOf(c.into).Elem().Interface(); !reflect.DeepEqual(got, c.body) {
			t.Errorf("%s: got %#v, want %#v", c.kind, got, c.body)
		}
	}

	old := []struct {
		body any
		keys []string
	}{
		{Act{RecID: "r1"}, []string{"host"}},
		{Hello{Version: Version, Host: "desk"}, []string{"list", "relay", "host_keys", "host8"}},
	}
	for _, o := range old {
		b, err := json.Marshal(o.body)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range o.keys {
			if bytes.Contains(b, []byte(`"`+k+`"`)) {
				t.Errorf("an old %T carries %q: %s", o.body, k, b)
			}
		}
	}
}
