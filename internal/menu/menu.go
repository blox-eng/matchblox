// Package menu reads the numbered menu an agent draws at the foot of its
// screen: a permission prompt, a question, a choice. It reads text only,
// so the console and the service read a screen the same way.
package menu

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// optionLine is a line of a menu: its mark or blanks, the option's number,
// and its text.
var optionLine = regexp.MustCompile(`^\s*[›❯>]?\s*(\d+)\.\s+(.*?)\s*$`)

// hintLine is the keys line under a menu: Claude Code's "Enter to select
// · … · Esc to cancel", Codex's "enter continue · esc back".
var hintLine = regexp.MustCompile(`(?i)\bto (select|navigate|cancel)\b|\benter continue\b`)

// Read is the menu an agent draws at the foot of screen: its options by
// number, each text with the mark and spaces trimmed, and the lines of an
// option that wraps (indented, with no number) joined to it. The menu is
// the last run of options N down to 1. Below it are only blank lines, box
// lines and a keys hint. Nil when there is no menu: a numbered list in a
// reply has other text under it, or the agent's empty input, which a menu
// takes the place of.
func Read(screen string) map[int]string {
	menu, _ := read(screen)
	return menu
}

// signLines is how many lines above a menu its signature holds: the
// question, and the command a permission prompt asks about.
const signLines = 12

// Sign is the signature of the menu at the foot of screen: a hash of its
// lines and the signLines lines above it, each with its box and blanks
// taken off. Two prompts with the same options for two commands sign
// apart. "" when there is no menu.
func Sign(screen string) string {
	menu, top := read(screen)
	if menu == nil {
		return ""
	}
	lines := strings.Split(ansi.Strip(screen), "\n")
	h := sha256.New()
	for _, l := range lines[max(top-signLines, 0):] {
		if t := strings.TrimSpace(unboxed(l)); t != "" {
			h.Write([]byte(t + "\n"))
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Preview returns the nonempty context lines covered by Sign, excluding the choices.
func Preview(screen string) string {
	options, top := read(screen)
	if options == nil {
		return ""
	}
	lines := strings.Split(ansi.Strip(screen), "\n")
	var context []string
	for _, line := range lines[max(0, top-signLines):top] {
		if text := strings.TrimSpace(unboxed(line)); text != "" {
			context = append(context, text)
		}
	}
	return strings.Join(context, "\n")
}

// Block is the menu at the foot of screen and the lines of its block above
// its options: those under the nearest rule or box edge, within signLines
// of the options; with no such line, the nearest line that asks (ends in
// "?") and those under it; else none. Each line has its box and blanks
// taken off. Nothing above the block is in it: a reply's text there is
// not the menu's.
func Block(screen string) (map[int]string, []string) {
	options, top := read(screen)
	if options == nil {
		return nil, nil
	}
	lines := strings.Split(ansi.Strip(screen), "\n")
	from := -1
	for i := top - 1; i >= max(top-signLines, 0); i-- {
		if edge(lines[i]) {
			from = i + 1
			break
		}
	}
	if from < 0 {
		for i := top - 1; i >= max(top-signLines, 0); i-- {
			if strings.HasSuffix(strings.TrimSpace(unboxed(lines[i])), "?") {
				from = i
				break
			}
		}
	}
	if from < 0 {
		return options, nil
	}
	var above []string
	for _, l := range lines[from:top] {
		if t := strings.TrimSpace(unboxed(l)); t != "" {
			above = append(above, t)
		}
	}
	return options, above
}

// edge is a rule or a box's top or bottom: box drawing alone.
func edge(l string) bool {
	t := strings.TrimSpace(l)
	return len([]rune(t)) >= 3 && strings.Trim(t, "─━╭╮╰╯") == ""
}

// read is Read, and the index of the menu's first line in screen.
func read(screen string) (map[int]string, int) {
	lines := strings.Split(ansi.Strip(screen), "\n")
	i := len(lines) - 1
	for ; i >= 0; i-- { // the foot
		if t := unboxed(lines[i]); t != "" && !hintLine.MatchString(t) {
			break
		}
	}
	menu := map[int]string{}
	var wrapped []string
	want := 0 // the number the next option up has; 0 before the first
	for ; i >= 0 && want != 1; i-- {
		l := unboxed(lines[i])
		g := optionLine.FindStringSubmatch(l)
		switch {
		case g != nil:
			n, err := strconv.Atoi(g[1])
			if err != nil || n < 1 || want != 0 && n != want-1 {
				return nil, 0
			}
			menu[n] = strings.Join(append([]string{g[2]}, wrapped...), " ")
			want, wrapped = n, nil
		case l == "":
			// a blank or a rule between options
		case indent(l) >= 3:
			wrapped = append([]string{strings.TrimSpace(l)}, wrapped...)
		default:
			return nil, 0
		}
	}
	if want != 1 {
		return nil, 0
	}
	return menu, i + 1
}

// unboxed is a line with a box's sides and its end blanks taken off; ""
// for a blank line or a line of a box's rule.
func unboxed(l string) string {
	l = strings.TrimRight(l, " ")
	if t, ok := strings.CutPrefix(strings.TrimLeft(l, " "), "│"); ok {
		l = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(t, " "), "│"), " ")
	}
	if strings.Trim(l, " ─│╭╮╰╯") == "" {
		return ""
	}
	return l
}

// indent counts the blanks a line starts with.
func indent(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

// Pick is an answer to a menu: option N, whose text is Text, or, with N 0,
// the Esc key, which a plan menu takes as its reject.
type Pick struct {
	N    int
	Text string
}

// Esc reports whether p is the Esc key rather than an option.
func (p Pick) Esc() bool { return p.N == 0 }

// Key is what p sends to the pane: the option's digit, or tmux's Escape.
func (p Pick) Key() string {
	if p.Esc() {
		return "Escape"
	}
	return strconv.Itoa(p.N)
}

// Answers finds the approve and reject picks of a Claude Code menu. On a
// permission menu, approve is the exact "Yes", which allows this one call,
// and reject the first "No" option. On a plan menu, approve is the yes that
// keeps manual approval of edits, and reject is Esc. ok is false when either
// is missing, and for every other agent: a guessed option may allow more
// than one call.
func Answers(opts map[int]string, agent string) (approve, reject Pick, ok bool) {
	if agent != "claude" {
		return Pick{}, Pick{}, false
	}
	for n := 1; n <= len(opts); n++ {
		t := opts[n]
		switch {
		case t == "Yes" && approve.N == 0:
			approve = Pick{n, t}
		case (t == "No" || strings.HasPrefix(t, "No,") || strings.HasPrefix(t, "No ")) && reject.N == 0:
			reject = Pick{n, t}
		}
	}
	if approve.N != 0 && reject.N != 0 {
		return approve, reject, true
	}
	for n := 1; n <= len(opts); n++ {
		if t := opts[n]; strings.HasPrefix(t, "Yes") && strings.Contains(t, "manually approve edits") {
			return Pick{n, t}, Pick{}, true
		}
	}
	return Pick{}, Pick{}, false
}
