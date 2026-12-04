package said

import "strings"

// The permission modes a Claude Code footer names, as Mode gives them.
const (
	ModeAuto        = "auto"
	ModeManual      = "manual"
	ModeAcceptEdits = "accept edits"
	ModePlan        = "plan"
	ModeBypass      = "bypass"
)

// modeFooters are the footer texts after the glyph, each with its mode.
var modeFooters = []struct{ text, mode string }{
	{"auto mode on", ModeAuto},
	{"manual mode on", ModeManual},
	{"accept edits on", ModeAcceptEdits},
	{"plan mode on", ModePlan},
	{"bypass permissions on", ModeBypass},
}

// ModeFooter is the footer text that names mode, as Claude Code draws it.
func ModeFooter(mode string) string {
	for _, f := range modeFooters {
		if f.mode == mode {
			return f.text
		}
	}
	return mode
}

// Mode is the permission mode that a Claude Code pane's footer shows: one
// of the Mode constants, or "" when no footer shows one. Only the lines
// under the lowest prompt line count, so a reply that quotes a footer
// never reads as one.
func Mode(screen string) string {
	raw := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	prompt := -1
	for i := len(raw) - 1; i >= max(len(raw)-2*ScreenWithin, 0); i-- {
		text, _ := styled(raw[i])
		if strings.HasPrefix(strings.TrimLeft(text, " │┃"), "❯") {
			prompt = i
			break
		}
	}
	if prompt < 0 {
		return ""
	}
	for _, line := range raw[prompt+1:] {
		text, _ := styled(line)
		rest, ok := strings.CutPrefix(strings.TrimSpace(text), "⏵⏵ ")
		if !ok {
			rest, ok = strings.CutPrefix(strings.TrimSpace(text), "⏸ ")
		}
		if !ok {
			continue
		}
		for _, f := range modeFooters {
			if strings.HasPrefix(rest, f.text) {
				return f.mode
			}
		}
	}
	return ""
}
