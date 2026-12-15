package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

func chatSession(t *testing.T, x sample.Session, agent, rows string) sample.Session {
	t.Helper()
	x.Agent = agent
	x.Transcript = filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(x.Transcript, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	return x
}

func TestPhoneReadsTheListedSessionChat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	desk := chatSession(t, ember(), "claude",
		`{"type":"user","message":{"role":"user","content":"Check the retry."}}`+"\n"+
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"hidden"},{"type":"text","text":"The retry passes."}]}}`+"\n")
	box := chatSession(t, flint(), "codex",
		strings.Repeat("x", chatReadBytes)+"\n"+
			`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"The remote test passes."}]}}`+"\n")
	rig := newPhoneRig(t, []sample.Session{desk}, box)
	pairPocket(t, rig.desk.home())
	p := readPhone(helloOver(t, rig.desk, 0, pocketHello))
	p.sees(t, "desk", sample.PhoneID(desk))
	p.sees(t, "build-box", sample.PhoneID(box))

	for _, tt := range []struct {
		name, host, id, refusal string
		want                    proto.ChatRead
	}{
		{name: "local", host: "desk", id: sample.PhoneID(desk), want: proto.ChatRead{
			Agent: "claude", Messages: []proto.ChatMessage{
				{Role: "user", Text: "Check the retry."},
				{Role: "assistant", Text: "The retry passes."},
			},
		}},
		{name: "relay", host: "build-box", id: sample.PhoneID(box), want: proto.ChatRead{
			Agent: "codex", Truncated: true, Messages: []proto.ChatMessage{
				{Role: "assistant", Text: "The remote test passes."},
			},
		}},
		{name: "wrong host", host: "desk", id: sample.PhoneID(box), refusal: notOnList},
		{name: "unknown id", host: "desk", id: "000000000000", refusal: notOnList},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := p.act(t, tt.name, proto.Act{RecID: proto.ChatReadAct, Host: tt.host, ID: tt.id})
			if got.Err != tt.refusal {
				t.Fatalf("read returned %q, want %q", got.Err, tt.refusal)
			}
			if tt.refusal != "" {
				if len(got.Body) != 0 {
					t.Fatal("a refused read returned a transcript")
				}
				return
			}
			var read proto.ChatRead
			if err := json.Unmarshal(got.Body, &read); err != nil || !reflect.DeepEqual(read, tt.want) {
				t.Fatalf("read = %+v (%v), want %+v", read, err, tt.want)
			}
		})
	}

	if err := os.WriteFile(filepath.Join(rig.desk.home(), ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := p.act(t, "revoked", proto.Act{RecID: proto.ChatReadAct, ID: sample.PhoneID(desk)})
	if got.Err != notPaired || len(got.Body) != 0 {
		t.Fatalf("a revoked phone read a transcript: %+v", got)
	}
}
