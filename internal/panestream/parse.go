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
	// Mark is what "%begin|%end|%error <time> <number> <flags>" carry: a
	// block ends only on the %end or %error with its %begin's three.
	Mark struct {
		Time  int64
		Num   int
		Flags int
	}
	Begin        Mark
	End          Mark
	Error        Mark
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
			if m, ok := markOf(rest); ok {
				return End(m)
			}
		case "%error":
			if m, ok := markOf(rest); ok {
				return Error(m)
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
		if m, ok := markOf(rest); ok {
			return Begin(m)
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

func markOf(rest []byte) (Mark, bool) {
	f := bytes.Fields(rest)
	if len(f) != 3 {
		return Mark{}, false
	}
	at, err1 := strconv.ParseInt(string(f[0]), 10, 64)
	n, err2 := strconv.Atoi(string(f[1]))
	flags, err3 := strconv.Atoi(string(f[2]))
	return Mark{Time: at, Num: n, Flags: flags}, err1 == nil && err2 == nil && err3 == nil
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
