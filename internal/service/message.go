package service

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/messages"
)

// The lengths of a message, in characters: the most it may have, the most
// that goes whole as one line, and how many of a longer one its line shows.
const (
	messageMax   = 32000
	messageWhole = 400
	messageShown = 200
)

// cleanMessage is text as it is stored: its line breaks and tabs stay, and
// each other control character goes, counted in left. It refuses a text with
// nothing to show, and one that is too long.
func cleanMessage(text string) (clean string, left int, err error) {
	var b strings.Builder
	for i, r := range text {
		lineBreak := r == '\n' || r == '\r' && strings.HasPrefix(text[i:], "\r\n")
		if unicode.IsControl(r) && r != '\t' && !lineBreak {
			left++
			continue
		}
		b.WriteRune(r)
	}
	clean = b.String()
	if strings.TrimSpace(foldLine(clean)) == "" {
		return "", 0, errors.New("the message is empty")
	}
	if n := utf8.RuneCountInString(clean); n > messageMax {
		return "", 0, fmt.Errorf("the message has %s characters, and a message takes %s", thousands(n), thousands(messageMax))
	}
	return clean, left, nil
}

// foldLine is text on one line: each run of spaces, tabs and line breaks is
// one space, and what would hide in a line is out.
func foldLine(text string) string {
	return strings.Map(func(r rune) rune {
		if notInALine(r) {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(text), " "))
}

// whole is text as the line that shows all of it, when one can: it is
// short, on one line but for a break at its end, and hides nothing.
func whole(text string) (string, bool) {
	line := strings.TrimRight(text, "\r\n")
	return line, utf8.RuneCountInString(line) <= messageWhole && !strings.ContainsFunc(line, notInALine)
}

// lineOf is the one line that brings m to a prompt, after its sender's tag:
// all of it, or its start and the command that shows the rest.
func lineOf(tag string, m messages.Message) string {
	if line, ok := whole(m.Text); ok {
		return tag + " " + line
	}
	shown := foldLine(m.Text)
	if r := []rune(shown); len(r) > messageShown {
		shown = string(r[:messageShown]) + "…"
	}
	n := utf8.RuneCountInString(m.Text)
	return fmt.Sprintf("%s %s · %s %s · matchblox read %s shows it all", tag, shown, thousands(n), plural(n, "character"), m.ID)
}

// thousands is n, below a million, as a person reads it: 3,214.
func thousands(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// arrived marks the message id as read at at when its line showed all of it.
func (s *Service) arrived(id string, at time.Time) {
	if id == "" { // a line from before messages were stored
		return
	}
	m, err := s.Messages.Get(id)
	if err == nil {
		if _, all := whole(m.Text); all {
			err = s.Messages.MarkRead(id, at)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "matchblox: message %s: %v\n", id, err)
	}
}

// forgetMessage removes a message that did not go: its sender was told.
func (s *Service) forgetMessage(id string) {
	if err := s.Messages.Remove(id); err != nil {
		fmt.Fprintf(os.Stderr, "matchblox: message %s: %v\n", id, err)
	}
}
