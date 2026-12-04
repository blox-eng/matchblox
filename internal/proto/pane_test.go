package proto

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestPaneOpenTakesNoLinesAndNoPane: a phone names a session by its id and
// a size; it cannot ask for more scrollback or for a pane or server of its
// own choosing.
func TestPaneOpenTakesNoLinesAndNoPane(t *testing.T) {
	in := `{"id":"a1b2c3d4e5f6","cols":40,"rows":20,"lines":999999,"pane":"%0","server":"x"}`
	var open PaneOpen
	if err := json.Unmarshal([]byte(in), &open); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(open)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(out, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"id": true, "cols": true, "rows": true}
	if len(fields) != len(want) {
		t.Errorf("re-encoded open = %s, want only id, cols, rows", out)
	}
	for k := range fields {
		if !want[k] {
			t.Errorf("re-encoded open carries %q: %s", k, out)
		}
	}
}

const paneVector = "../../testdata/phone/pane.json"

type paneEntry struct {
	Kind Kind            `json:"kind"`
	JSON json.RawMessage `json:"json"`
}

// TestPaneWireMatchesTheVector pins the pane bodies Go sends and Pocket
// reads, compared as decoded values so either side may order its keys.
func TestPaneWireMatchesTheVector(t *testing.T) {
	snap := &PaneSnapshot{
		Seq: 7, Cols: 40, Rows: 20, CursorX: 2, CursorY: 19,
		Alt: true, CursorOn: true, KeypadCursor: true, Keypad: true,
		ScrollUpper: 3, ScrollLower: 9,
		MouseAny: true, MouseSGR: true,
		Text: "\x1b[1mready\x1b[0m\r\n> ",
	}
	bodies := []struct {
		kind Kind
		body any
	}{
		{KindOpen, PaneOpen{ID: "a1b2c3d4e5f6", Cols: 40, Rows: 20, Resume: &PaneResume{Stream: "s1", Seq: 7}}},
		{KindOpened, PaneOpened{Stream: "s1", Resumed: true, Snapshot: snap}},
		{KindOpened, PaneOpened{Err: "the session ended", Code: CodeGone}},
		{KindOpened, PaneOpened{Err: "a phone shows at most 8 panes at once", Code: CodeFull}},
		{KindOpen, PaneOpen{ID: "b2c3d4e5f6a1", Host: "build-box", Cols: 40, Rows: 20}},
		{KindOpened, PaneOpened{Err: "the desk does not list this session", Code: CodeNotListed}},
		{KindOutput, PaneOutput{Stream: "s1", Seq: 8, Data: []byte{0x1b, '[', 'K', 'o', 'k', '\r', '\n', 0x00, 0xff}}},
		{KindOutput, PaneOutput{Stream: "s1", Seq: 9, Reset: snap}},
		{KindInput, PaneInput{Stream: "s1", Data: []byte("yes\r")}},
		{KindSize, PaneSize{Stream: "s1", Cols: 60, Rows: 30}},
		{KindClose, PaneClose{Stream: "s1"}},
		{KindEnded, PaneEnded{Stream: "s1", Why: "gone"}},
	}

	if *update {
		var entries []paneEntry
		for _, b := range bodies {
			raw, err := json.Marshal(b.body)
			if err != nil {
				t.Fatal(err)
			}
			entries = append(entries, paneEntry{Kind: b.kind, JSON: raw})
		}
		out, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paneVector, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(paneVector)
	if err != nil {
		t.Fatalf("read the vector (run with -update to write it): %v", err)
	}
	var entries []paneEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(bodies) {
		t.Fatalf("vector has %d entries, want %d; run with -update if the change is meant", len(entries), len(bodies))
	}
	for i, b := range bodies {
		e := entries[i]
		if e.Kind != b.kind {
			t.Errorf("entry %d kind = %q, want %q", i, e.Kind, b.kind)
			continue
		}
		got := reflect.New(reflect.TypeOf(b.body))
		if err := json.Unmarshal(e.JSON, got.Interface()); err != nil {
			t.Errorf("%s: %v", e.Kind, err)
			continue
		}
		if !reflect.DeepEqual(got.Elem().Interface(), b.body) {
			t.Errorf("%s decodes to %+v, want %+v; run with -update if the change is meant", e.Kind, got.Elem().Interface(), b.body)
		}
	}
}
