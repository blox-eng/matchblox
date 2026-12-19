package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/segments"
)

// chatLast is how many entries `matchblox chat` prints: the Mac's window.
const chatLast = 300

// cliChat prints the chat of the session words names, from the segments
// kept in the state folder dir. It needs no running service.
func cliChat(words []string, dir string, w io.Writer, asJSON bool) error {
	if len(words) != 1 {
		return errors.New("chat needs one session name: matchblox chat <name>")
	}
	g, err := segments.Open(dir)
	if err != nil {
		return err
	}
	seat, ok := g.Named(words[0])
	if !ok {
		return fmt.Errorf("no session %s: matchblox sessions lists them", words[0])
	}
	h := chat.History{Segments: seat.Segments}
	es := h.Tail(chatLast).Entries
	out := make([]proto.ChatEntry, len(es))
	for i, e := range es {
		out[i] = proto.ChatEntry{ID: e.ID, At: e.At, Kind: string(e.Kind), Text: e.Text, Extra: e.Extra, Segment: e.Segment}
	}
	return writeChat(w, words[0], out, asJSON)
}

// writeChat prints one line an entry: its kind, then its text with each
// line break as \n.
func writeChat(w io.Writer, name string, es []proto.ChatEntry, asJSON bool) error {
	if asJSON {
		if es == nil {
			es = []proto.ChatEntry{}
		}
		return writeJSON(w, es)
	}
	if len(es) == 0 {
		_, err := fmt.Fprintf(w, "%s has no chat yet: its agent wrote no transcript\n", name)
		return err
	}
	var b strings.Builder
	for _, e := range es {
		fmt.Fprintf(&b, "%-9s  %s\n", e.Kind, oneLine(e.Text))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// oneLine keeps a text to one terminal line, and keeps the agent's control
// characters away from the terminal.
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", `\n`)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}
