package app

import (
	"regexp"
	"strings"
)

// listMark is a list's number or bullet before bold words: its list is not
// on the row.
var listMark = regexp.MustCompile(`^(?:[-*•]|\d+[.)])\s+\*\*`)

// boldPair is bold words with both their marks, and codePair code words.
// Marks inside code, a glob or a power are the text's own.
var (
	boldPair = regexp.MustCompile(`(^|[\s(])\*\*([^\s*](?:[^*]*[^\s*])?)\*\*`)
	codePair = regexp.MustCompile("(^|[\\s(])`([^`]+)`")
)

// plainWords is a line of an agent's Markdown as a row says it: no bold
// marks, no code marks. A menu's own "1. Yes" stays.
func plainWords(s string) string {
	if listMark.MatchString(s) {
		s = s[strings.Index(s, "**"):]
	}
	s = boldPair.ReplaceAllString(s, "$1$2")
	return codePair.ReplaceAllString(s, "$1$2")
}
