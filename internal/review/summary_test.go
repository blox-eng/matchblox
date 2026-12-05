package review

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Hostile: a branch, folder, session or note can hold escapes and new
// lines (a branch name an agent made, a git error). Status and the log
// print a card's line as one line of plain text.
func TestACardsLineHasNoControlCharacters(t *testing.T) {
	s := Summary{Session: "fix\x1b]0;owned\x07", Folder: "app\r\nmatchblox: review: forged", Branch: "feat\x9b31m", Head: "3f9a2c1e5b",
		State: "cannot-read", Note: "git: \x1b[2Jbad\u202e", Why: []Reason{{Label: "ci"}}}
	for _, line := range []string{s.Card(), s.Line(), Summary{Folder: s.Folder, Branch: s.Branch}.Card()} {
		if i := strings.IndexFunc(line, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError }); i >= 0 {
			t.Fatalf("the line %q holds %q", line, line[i:])
		}
	}
	if got := s.Card(); got != "fix]0;owned feat31m 3f9a2c1" {
		t.Fatalf("Card() = %q", got)
	}
}
