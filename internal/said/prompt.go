package said

import (
	"regexp"
	"strings"

	"github.com/blox-eng/matchblox/internal/menu"
)

// The kinds of prompt an agent puts to the person.
const (
	PromptPermission = "permission"
	PromptQuestion   = "question"
	PromptPlan       = "plan"
	PromptTrust      = "trust"
	PromptMenu       = "menu"
)

// Prompt is what an agent asks the person now, in its own words, as the
// apps show it. A question is answered with a pick: act, by Ask and the
// picks of Questions; any other kind with a choose: act, by an option's N
// and Text and Sign.
type Prompt struct {
	Kind string `json:"kind"`
	// Tool is the tool a permission asks about, and Detail what it does:
	// the command, the file, the address.
	Tool   string `json:"tool,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Title is the line that asks.
	Title   string         `json:"title,omitempty"`
	Options []PromptOption `json:"options,omitempty"`
	// Questions, Ask and Typed are a question tool's: each question with
	// its options and single or multi choice, the call's id, and that a
	// typed answer is taken.
	Questions []Question `json:"questions,omitempty"`
	Ask       string     `json:"ask,omitempty"`
	Typed     bool       `json:"typed,omitempty"`
	// Plan is the plan a plan prompt asks to approve, as the agent wrote it.
	Plan string `json:"plan,omitempty"`
	// Sign is menu.Sign of the screen the options were read from.
	Sign string `json:"sign,omitempty"`
	// Ticket lets the paired phone whose snapshot carries it pick any
	// option of this menu once, with choose:. The service sets it.
	Ticket string `json:"ticket,omitempty"`
}

// PromptOption is one option of a menu, by its number, in its own words.
// Typed: picking it asks the person for a typed line next. Widens: it lets
// the agent run without asking, so a phone confirms it first.
type PromptOption struct {
	N      int    `json:"n"`
	Text   string `json:"text"`
	Typed  bool   `json:"typed,omitempty"`
	Widens bool   `json:"widens,omitempty"`
}

var (
	// headerRe is the header Claude Code draws over a permission prompt,
	// naming the tool.
	headerRe = regexp.MustCompile(`^(?:(\w+) command|(Edit|Write|Read|Create) file|(Fetch))$`)
	// editRe is Claude Code's question for an edit or a new file.
	editRe = regexp.MustCompile(`^Do you want to (?:make this edit to|create) (.+)\?$`)
	// typedRe is an option after which the agent takes a typed line.
	typedRe = regexp.MustCompile(`(?i)\btell (?:claude|codex) what to do differently\b`)
)

// PromptOf reads the menu an agent draws at the foot of screen as a
// prompt, or nil when it draws none. It reads the menu's block only
// (menu.Block): nothing of the reply above it.
func PromptOf(screen, agent string) *Prompt {
	options, above := menu.Block(screen)
	if options == nil {
		return nil
	}
	p := &Prompt{Kind: PromptMenu, Sign: menu.Sign(screen)}
	for n := 1; n <= len(options); n++ {
		t := Clean(options[n])
		p.Options = append(p.Options, PromptOption{N: n, Text: t, Typed: typedRe.MatchString(t), Widens: OptionWidens(t)})
	}
	for i := range above {
		above[i] = Clean(above[i])
	}
	q := -1 // the line that asks
	for i := len(above) - 1; i >= 0; i-- {
		if strings.HasSuffix(above[i], "?") {
			q = i
			break
		}
	}
	if q >= 0 {
		p.Title = above[q]
	}
	first := strings.ToLower(p.Options[0].Text)
	switch {
	case planOptions(p.Options):
		p.Kind = PromptPlan
	case strings.Contains(first, "trust this folder") || strings.HasPrefix(first, "trust and continue"):
		p.Kind = PromptTrust
		if q >= 0 {
			p.Detail = strings.Join(above[q+1:], "\n")
		}
	case strings.HasPrefix(first, "yes") && hasNo(p.Options) && q >= 0:
		p.Kind = PromptPermission
		p.Tool, p.Detail = permission(above, q, agent)
	}
	return p
}

// planOptions: the menu that ends plan mode keeps manual approval of
// edits in one of its yeses, or keeps planning in its no.
func planOptions(opts []PromptOption) bool {
	for _, o := range opts {
		t := strings.ToLower(o.Text)
		if strings.HasPrefix(t, "yes") && strings.Contains(t, "approve edits") || strings.HasPrefix(t, "no, keep planning") {
			return true
		}
	}
	return false
}

func hasNo(opts []PromptOption) bool {
	for _, o := range opts {
		if t := strings.ToLower(o.Text); t == "no" || strings.HasPrefix(t, "no,") || strings.HasPrefix(t, "no ") {
			return true
		}
	}
	return false
}

// permission is the tool a permission prompt asks about and its detail:
// Claude Code's header and the lines under it, or the file of an edit;
// Codex's lines under its question.
func permission(above []string, q int, agent string) (string, string) {
	if m := editRe.FindStringSubmatch(above[q]); m != nil {
		tool := "Edit"
		if strings.HasPrefix(above[q], "Do you want to create") {
			tool = "Write"
		}
		return tool, m[1]
	}
	if agent == "codex" {
		tool := ""
		switch {
		case strings.Contains(above[q], "run the following command"):
			tool = "shell"
		case strings.Contains(above[q], "make the following edits"):
			tool = "apply_patch"
		}
		return tool, strings.TrimPrefix(strings.Join(above[q+1:], "\n"), "$ ")
	}
	if q == 0 {
		return "", ""
	}
	m := headerRe.FindStringSubmatch(above[0])
	if m == nil {
		return "", ""
	}
	tool := m[1] + m[2]
	if m[3] != "" {
		tool = "WebFetch"
	}
	return tool, strings.Join(above[1:q], "\n")
}

// widening are words of an option that lets the agent run without asking:
// a mode that skips the asks, or a rule that keeps a yes.
var widening = []string{
	"auto-accept", "accept edits", "bypass", "auto mode",
	"don't ask again", "do not ask again", "allow all", "during this session", "always allow", "allow always",
}

// OptionWidens tells if a menu option, in its own words, lets the agent
// run without asking: accept edits, bypass, auto, don't ask again, allow
// all during this session.
func OptionWidens(text string) bool {
	t := strings.ToLower(strings.ReplaceAll(text, "’", "'"))
	for _, w := range widening {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}
