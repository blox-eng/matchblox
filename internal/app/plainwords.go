package app

import (
	"regexp"
	"strings"
)

// listMark is a list's number or bullet before bold words: its list is not
// on the row.
var listMark = regexp.MustCompile(`^(?:[-*•]|\d+[.)])\s+\*\*`)

// plainWords is a line of an agent's Markdown as a row says it: no bold
// marks, no code marks. A menu's own "1. Yes" stays.
func plainWords(s string) string {
	s = listMark.ReplaceAllString(s, "")
	return strings.NewReplacer("**", "", "`", "").Replace(s)
}
