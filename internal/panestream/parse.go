// Package panestream streams one tmux pane to a phone through a tmux control-mode client.
package panestream

import (
	"bytes"
	"strconv"
)

// Event is one line of tmux control mode, or nil for a line the stream ignores.
type Event any

type (
	Output struct {
		Pane string
		Data []byte
	}
	Begin        struct{ Num int }
	End          struct{ Num int }
	Error        struct{ Num int }
	BlockLine    struct{ Line []byte }
	Pause        struct{ Pane string }
	Exit         struct{}
	WindowChange struct{ Window string }
)

func parseLine(line []byte, inBlock bool) Event {
	name, rest, _ := bytes.Cut(line, []byte(" "))
	if inBlock {
		switch string(name) {
		case "%end":
			if n, ok := blockNum(rest); ok {
				return End{Num: n}
			}
		case "%error":
			if n, ok := blockNum(rest); ok {
				return Error{Num: n}
			}
		}
		return BlockLine{Line: line}
	}
	switch string(name) {
	case "%output":
		pane, data, ok := bytes.Cut(rest, []byte(" "))
		if !ok {
			return nil
		}
		return Output{Pane: string(pane), Data: unescape(data)}
	case "%extended-output":
		pane, more, _ := bytes.Cut(rest, []byte(" "))
		_, data, ok := bytes.Cut(more, []byte(" : "))
		if !ok {
			return nil
		}
		return Output{Pane: string(pane), Data: unescape(data)}
	case "%begin":
		if n, ok := blockNum(rest); ok {
			return Begin{Num: n}
		}
	case "%pause":
		return Pause{Pane: string(rest)}
	case "%exit":
		return Exit{}
	case "%window-close", "%unlinked-window-close", "%layout-change":
		window, _, _ := bytes.Cut(rest, []byte(" "))
		return WindowChange{Window: string(window)}
	}
	return nil
}

// blockNum reads the command number of "%begin|%end|%error <time> <number> <flags>".
func blockNum(rest []byte) (int, bool) {
	fields := bytes.Fields(rest)
	if len(fields) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(string(fields[1]))
	return n, err == nil
}

// unescape turns tmux's \ooo escapes into their bytes and leaves every other byte.
func unescape(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == '\\' && i+3 < len(b) && isOctal(b[i+1]) && isOctal(b[i+2]) && isOctal(b[i+3]) {
			out = append(out, (b[i+1]-'0')<<6|(b[i+2]-'0')<<3|(b[i+3]-'0'))
			i += 3
			continue
		}
		out = append(out, b[i])
	}
	return out
}

func isOctal(c byte) bool { return c >= '0' && c <= '7' }
