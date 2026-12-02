package panestream

import (
	"reflect"
	"testing"
)

func TestParseLine(t *testing.T) {
	cases := []struct {
		line    string
		inBlock bool
		want    Event
	}{
		{`%output %3 hi\015\012`, false, Output{Pane: "%3", Data: []byte("hi\r\n")}},
		{`%output %3 a\134b`, false, Output{Pane: "%3", Data: []byte(`a\b`)}},
		{`%output %3 a\1b\9`, false, Output{Pane: "%3", Data: []byte(`a\1b\9`)}},
		{`%extended-output %3 120 : hi`, false, Output{Pane: "%3", Data: []byte("hi")}},
		{`%extended-output %3 0 : a\134b : c\015`, false, Output{Pane: "%3", Data: []byte("a\\b : c\r")}},
		{`%begin 1 2 1`, false, Begin{Time: 1, Num: 2, Flags: 1}},
		{`%end 1 2 1`, true, End{Time: 1, Num: 2, Flags: 1}},
		{`%error 1 2 1`, true, Error{Time: 1, Num: 2, Flags: 1}},
		{`%pause %3`, false, Pause{Pane: "%3"}},
		{`%exit`, false, Exit{}},
		{`%exit detached`, false, Exit{}},
		{`%window-close @1`, false, WindowChange{Window: "@1"}},
		{`%unlinked-window-close @1`, false, WindowChange{Window: "@1"}},
		{`%layout-change @1 b25f,80x24,0,0,2 b25f,80x24,0,0,2 *`, false, WindowChange{Window: "@1"}},
		{`%window-renamed @1 x`, false, nil},
		{`hi`, true, BlockLine{Line: []byte("hi")}},
		{`%output %3 not output`, true, BlockLine{Line: []byte("%output %3 not output")}},
		{`%output %3`, false, nil},
		{`%begin 1 x 1`, false, nil},
	}
	for _, c := range cases {
		if got := parseLine([]byte(c.line), c.inBlock); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseLine(%q, %v) = %#v, want %#v", c.line, c.inBlock, got, c.want)
		}
	}
}
