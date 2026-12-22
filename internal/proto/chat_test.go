package proto

import (
	"bufio"
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// TestChatFramesRoundTrip pins each chat frame's kind and JSON keys, which
// Pocket's ChatWire reads, and checks that each one decodes to itself.
func TestChatFramesRoundTrip(t *testing.T) {
	cases := []struct {
		kind Kind
		body any
		into any
		json string
	}{
		{KindChatOpen, ChatOpen{ID: "a1b2c3d4e5f6", Host: "build-box", N: 40}, &ChatOpen{},
			`{"id":"a1b2c3d4e5f6","host":"build-box","n":40}`},
		{KindChatResume, ChatResume{ID: "a1b2c3d4e5f6", N: 40, After: "1765900000000000000:812|u7#0"}, &ChatResume{},
			`{"id":"a1b2c3d4e5f6","n":40,"after":"1765900000000000000:812|u7#0"}`},
		{KindChatOlder, ChatOlder{Stream: "c1", Before: "1765900000000000000:0", N: 40}, &ChatOlder{},
			`{"stream":"c1","before":"1765900000000000000:0","n":40}`},
		{KindChatClose, ChatClose{Stream: "c1"}, &ChatClose{},
			`{"stream":"c1"}`},
		{KindChatEntries, ChatEntries{
			Stream: "c1",
			Entries: []ChatEntry{
				{ID: "divider:1765900000000000000", At: "1765900000000000000:-1", Kind: "divider", Text: "Switched from Codex to Claude", Segment: 1765900000000000000},
				{ID: "u7#0", At: "1765900000000000000:812", Kind: "tool", Text: `{"file_path":"main.go"}`, Extra: map[string]string{"name": "Read", "call": "t1", "path": "main.go"}, Segment: 1765900000000000000},
			},
			More: true, Replace: true, Older: true,
		}, &ChatEntries{},
			`{"stream":"c1","entries":[` +
				`{"id":"divider:1765900000000000000","at":"1765900000000000000:-1","kind":"divider","text":"Switched from Codex to Claude","segment":1765900000000000000},` +
				`{"id":"u7#0","at":"1765900000000000000:812","kind":"tool","text":"{\"file_path\":\"main.go\"}","extra":{"call":"t1","name":"Read","path":"main.go"},"segment":1765900000000000000}],` +
				`"more":true,"replace":true,"older":true}`},
		{KindChatEntries, ChatEntries{Stream: "", Code: CodeOld, Err: "This machine needs a matchblox update to show chat."}, &ChatEntries{},
			`{"stream":"","entries":null,"code":"old","err":"This machine needs a matchblox update to show chat."}`},
	}
	var buf bytes.Buffer
	for _, c := range cases {
		b, err := json.Marshal(c.body)
		if err != nil {
			t.Fatalf("%s: marshal: %v", c.kind, err)
		}
		if string(b) != c.json {
			t.Errorf("%s writes\n %s\nwant\n %s", c.kind, b, c.json)
		}
		if err := Encode(&buf, c.kind, "e-"+string(c.kind), c.body); err != nil {
			t.Fatalf("%s: encode: %v", c.kind, err)
		}
	}
	r := bufio.NewReader(&buf)
	for _, c := range cases {
		env, err := Decode(r)
		if err != nil {
			t.Fatalf("%s: decode: %v", c.kind, err)
		}
		if env.Kind != c.kind || env.ID != "e-"+string(c.kind) {
			t.Fatalf("got kind %q id %q, want %q", env.Kind, env.ID, c.kind)
		}
		if err := json.Unmarshal(env.Body, c.into); err != nil {
			t.Fatalf("%s: body: %v", c.kind, err)
		}
		if got := reflect.ValueOf(c.into).Elem().Interface(); !reflect.DeepEqual(got, c.body) {
			t.Errorf("%s: got %#v, want %#v", c.kind, got, c.body)
		}
	}
}

// TestPhoneSessionCarriesTheView: a snapshot names each session's view, and
// a session with no chat leaves the key out.
func TestPhoneSessionCarriesTheView(t *testing.T) {
	for view, want := range map[string]string{"chat": `"view":"chat"`, "": ""} {
		b, err := json.Marshal(PhoneSession{View: view})
		if err != nil {
			t.Fatal(err)
		}
		if got := bytes.Contains(b, []byte(`"view"`)); got != (want != "") || !bytes.Contains(b, []byte(want)) {
			t.Errorf("View %q writes %s", view, b)
		}
	}
}

func TestHelloReadsChat(t *testing.T) {
	if !(Hello{Reads: []string{"review", "chat"}}).ReadsChat() {
		t.Error(`["review","chat"] does not read chat`)
	}
	if (Hello{Reads: []string{"review"}}).ReadsChat() {
		t.Error(`["review"] reads chat`)
	}
	if ReadChat != "chat" {
		t.Errorf("ReadChat = %q, want chat", ReadChat)
	}
}

// TestPhoneCarriesThePromptAndTheMode: a session's prompt and mode reach
// the phone as the sampler read them, and an older app sees no new key
// when there is neither.
func TestPhoneCarriesThePromptAndTheMode(t *testing.T) {
	prompt := &said.Prompt{Kind: said.PromptPermission, Tool: "Bash", Detail: "rm -rf build", Title: "Do you want to proceed?",
		Options: []said.PromptOption{{N: 1, Text: "Yes"}, {N: 2, Text: "No, and tell Claude what to do differently (esc)", Typed: true}}, Sign: "0a1b2c3d4e5f6a7b"}
	doc := state.Doc{Sessions: []sample.Session{
		{PID: 11, Start: 3, Pane: "%1", Agent: "claude", Prompt: prompt, Mode: "acceptEdits"},
		{PID: 12, Start: 3, Pane: "%2", Agent: "claude"},
	}}
	p := Phone(doc, "desk")
	if got := p.Sessions[0]; got.Prompt != prompt || got.Mode != "acceptEdits" {
		t.Fatalf("got prompt %+v, mode %q", got.Prompt, got.Mode)
	}
	b, err := json.Marshal(p.Sessions[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"mode":"acceptEdits"`, `"prompt":{"kind":"permission","tool":"Bash","detail":"rm -rf build","title":"Do you want to proceed?","options":[{"n":1,"text":"Yes"},{"n":2,"text":"No, and tell Claude what to do differently (esc)","typed":true}],"sign":"0a1b2c3d4e5f6a7b"}`} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("the session writes %s, want %s in it", b, want)
		}
	}
	b, err = json.Marshal(p.Sessions[1])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(`"prompt"`)) || bytes.Contains(b, []byte(`"mode"`)) {
		t.Errorf("a session with no prompt or mode writes %s", b)
	}
}
