package said

import (
	"regexp"
	"strings"
)

// claudeModes are Claude Code's permission modes, by the name its
// transcript gives them (permissionMode), and the words its footer shows
// for each. Shift+Tab cycles through those the session offers.
var claudeModes = []struct{ name, words, label string }{
	{"default", "manual mode", "default mode"},
	{"acceptEdits", "accept edits", "accept edits"},
	{"plan", "plan mode", "plan mode"},
	{"auto", "auto mode", "auto mode"},
	{"bypassPermissions", "bypass permissions", "bypass permissions"},
}

// footerRe is the footer under Claude Code's input that names its mode.
var footerRe = regexp.MustCompile(`^(?:⏵⏵|⏸)\s+([a-z ]+?) on\b`)

// footerWithin is how many lines under the input box the footer may sit.
const footerWithin = 3

// Mode is the mode an agent's footer shows, by its transcript name, or ""
// when no footer under the input names one in words it knows. Only Claude
// Code's modes are known.
func Mode(screen, agent string) string {
	if agent != "claude" {
		return ""
	}
	raw := strings.Split(strings.TrimRight(Clean(screen), "\n"), "\n")
	from := max(len(raw)-footerWithin, 0)
	for i := len(raw) - 1; i >= from; i-- {
		if edgeLine(raw[i]) {
			from = i + 1 // the input box's foot: only the lines under it
			break
		}
	}
	for _, l := range raw[from:] {
		m := footerRe.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		for _, c := range claudeModes {
			if c.words == m[1] {
				return c.name
			}
		}
	}
	return ""
}

// edgeLine is a line of box drawing alone: a rule, a box's edge.
func edgeLine(l string) bool {
	t := strings.TrimSpace(l)
	return len([]rune(t)) >= 3 && strings.Trim(t, "─━╭╮╰╯") == ""
}

// IsMode tells if mode is the transcript name of one of agent's modes.
func IsMode(agent, mode string) bool {
	if agent != "claude" {
		return false
	}
	for _, c := range claudeModes {
		if c.name == mode {
			return true
		}
	}
	return false
}

// Widens tells if mode lets the agent run without asking: accept edits,
// auto and bypass. A switch to one is confirmed first.
func Widens(mode string) bool {
	return mode == "acceptEdits" || mode == "auto" || mode == "bypassPermissions"
}

// ModeLabel is a mode in words a person reads: "plan mode".
func ModeLabel(mode string) string {
	for _, c := range claudeModes {
		if c.name == mode {
			return c.label
		}
	}
	return mode
}
