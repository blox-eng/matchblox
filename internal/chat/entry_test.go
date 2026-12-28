package chat

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEveryEntryCarriesItsTime(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 0, 5, 0, time.UTC)
	for name, got := range map[string][]Entry{
		"claude": decodeAll(NewClaude(&Counts{}),
			`{"type":"assistant","uuid":"u1","timestamp":"2026-12-28T10:00:05Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`),
		"codex": decodeAll(NewCodex("0.177.4", &Counts{}),
			`{"type":"response_item","timestamp":"2026-12-28T10:00:05Z","payload":{"type":"function_call","id":"fc1","call_id":"c1","name":"shell","arguments":"{\"command\":[\"ls\"]}"}}`),
	} {
		if len(got) != 1 || got[0].Kind != KindTool {
			t.Fatalf("%s: got %+v, want one tool entry", name, got)
		}
		if !got[0].Time.Equal(at) {
			t.Errorf("%s: the entry's time is %v, want %v", name, got[0].Time, at)
		}
	}
}

func TestWireSendsTheTime(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 0, 5, 0, time.UTC)
	b, err := json.Marshal(Wire([]Entry{{ID: "a", Kind: KindTool, Time: at}, {ID: "b", Kind: KindTool}}))
	if err != nil {
		t.Fatal(err)
	}
	timed, untimed, _ := strings.Cut(string(b), `},{`)
	if !strings.Contains(timed, `"time":"2026-12-28T10:00:05Z"`) {
		t.Errorf("the timed entry is %s, want its time", timed)
	}
	if strings.Contains(untimed, `"time"`) {
		t.Errorf("the entry with no time is %s, want no time key", untimed)
	}
}

// A record's time that Go reads but JSON cannot write must not cost the chat
// its frame: Parse takes an offset of 24 hours, Marshal does not.
func TestAnOddTimeNeverCostsTheFrame(t *testing.T) {
	for stamp, want := range map[string]string{
		"2026-12-28T10:00:05+24:00": `"time":"2026-12-27T10:00:05Z"`,
		"0000-01-01T00:00:00+01:00": "",
		"9999-12-31T23:59:59-01:00": "",
		"not a time":                "",
	} {
		e := Entry{ID: "a", Kind: KindTool}
		e.stamp(stamp)
		b, err := json.Marshal(Wire([]Entry{e}))
		if err != nil {
			t.Errorf("%s: the frame does not marshal: %v", stamp, err)
			continue
		}
		if want == "" && strings.Contains(string(b), `"time"`) || !strings.Contains(string(b), want) {
			t.Errorf("%s: the entry is %s, want %q", stamp, b, want)
		}
	}
}

func TestATimeIsSentInUTC(t *testing.T) {
	e := Entry{ID: "a", Kind: KindTool}
	e.stamp("2026-12-28T12:00:05+02:00")
	b, _ := json.Marshal(Wire([]Entry{e}))
	if !strings.Contains(string(b), `"time":"2026-12-28T10:00:05Z"`) {
		t.Errorf("the entry is %s, want its time in UTC", b)
	}
}
