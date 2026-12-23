package chat

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
)

// claudeQuiet are Claude Code's bookkeeping records. They hold no chat.
var claudeQuiet = map[string]bool{
	"summary": true, "attachment": true, "session-owner": true, "derived-from": true,
	"api-request": true, "api-request-route": true, "api-request-shape": true, "api-request-blob": true,
	"queue-operation": true, "data-flow-records": true, "atis-latch": true, "last-prompt": true,
	"tools-used": true, "call-started": true, "cost-state": true,
	"agent-name": true, "custom-title": true, "mode": true, "permission-mode": true,
	"pr-link": true, "file-history-snapshot": true, "file-history-delta": true,
	"artifact-autoreact-ledger": true, "data-flow-incomplete": true, "continued-in": true,
	"system": true, // compact_boundary, turn_duration, stop_hook_summary, init
}

type claude struct{ counts *Counts }

// NewClaude decodes Claude Code's transcript lines. It counts each record
// it cannot read in counts, under `claude/<version>`.
func NewClaude(counts *Counts) Decoder { return claude{counts} }

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func (c claude) Decode(rec []byte, at string) []Entry {
	var row struct {
		RowFlags
		Type      string `json:"type"`
		UUID      string `json:"uuid"`
		Version   string `json:"version"`
		Timestamp string `json:"timestamp"`
		Message   struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(rec, &row) != nil {
		return c.unknown(at, at, "unknown")
	}
	if SkipRow(row.RowFlags) {
		return nil
	}
	if row.Type == "attachment" {
		return queuedMessage(rec, row.UUID, at)
	}
	if claudeQuiet[row.Type] {
		return nil
	}
	if row.Type != "user" && row.Type != "assistant" {
		// A record type of a newer Claude Code holds no message: count it, show nothing.
		c.counts.Add("claude/" + row.Version)
		return nil
	}
	base := row.UUID
	if base == "" {
		base = at
	}
	var blocks []claudeBlock
	content := row.Message.Content
	if len(content) > 0 && content[0] == '"' {
		var plain string
		if json.Unmarshal(content, &plain) != nil {
			return c.unknown(base, at, row.Version)
		}
		blocks = []claudeBlock{{Type: "text", Text: plain}}
	} else if json.Unmarshal(content, &blocks) != nil {
		return c.unknown(base, at, row.Version)
	}
	var out []Entry
	for i, b := range blocks {
		e, ok := claudeEntry(row.Type, b)
		if !ok {
			continue
		}
		if e.Kind == KindUnknown {
			c.counts.Add("claude/" + row.Version)
		}
		e.ID, e.At = base+"#"+strconv.Itoa(i), at
		e.stamp(row.Timestamp)
		e.capText()
		out = append(out, e)
	}
	return out
}

// queuedMessage is the user entry of a message typed while Claude worked,
// which Claude Code may log only as a queued_command attachment. Every
// other attachment is bookkeeping and gives nothing.
func queuedMessage(rec []byte, uuid, at string) []Entry {
	var row struct {
		Timestamp  string `json:"timestamp"`
		Attachment struct {
			Type       string `json:"type"`
			Prompt     string `json:"prompt"`
			SourceUUID string `json:"source_uuid"`
			Origin     struct {
				Kind string `json:"kind"`
			} `json:"origin"`
		} `json:"attachment"`
	}
	a := &row.Attachment
	if json.Unmarshal(rec, &row) != nil || a.Type != "queued_command" || a.Origin.Kind != "human" {
		return nil
	}
	e, ok := claudeEntry("user", claudeBlock{Type: "text", Text: a.Prompt})
	if !ok {
		return nil
	}
	e.ID, e.At = cmp.Or(a.SourceUUID, uuid, at)+"#0", at
	e.stamp(row.Timestamp)
	e.capText()
	return []Entry{e}
}

func claudeEntry(role string, b claudeBlock) (Entry, bool) {
	switch {
	case b.Type == "text" && role == "user":
		if HarnessText(b.Text) {
			return Entry{}, false
		}
		if cmd, ok := SlashCommand(b.Text); ok {
			return Entry{Kind: KindUser, Text: cmd}, cmd != ""
		}
		if _, ok := IsSwitchPrompt(b.Text); ok {
			return Entry{Kind: KindDivider, Text: "Switch prompt from matchblox"}, true
		}
		return Entry{Kind: KindUser, Text: b.Text}, true
	case b.Type == "text":
		return withProgress(Entry{Kind: KindAssistant, Text: b.Text}), true
	case b.Type == "image" && role == "user":
		return Entry{Kind: KindUser, Text: "Image", Extra: map[string]string{"image": "1"}}, true
	case b.Type == "thinking", b.Type == "redacted_thinking":
		return Entry{Kind: KindThinking, Text: b.Thinking}, true
	case b.Type == "tool_use":
		return toolEntry(b), true
	case b.Type == "tool_result":
		e := Entry{Kind: KindResult, Text: resultText(b.Content), Extra: map[string]string{"call": b.ToolUseID}}
		if b.IsError {
			e.Extra["error"] = "true"
		}
		return e, true
	}
	return Entry{Kind: KindUnknown}, true
}

func toolEntry(b claudeBlock) Entry {
	var in struct {
		FilePath  string `json:"file_path"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
		Content   string `json:"content"`
		Edits     []struct {
			OldString string `json:"old_string"`
			NewString string `json:"new_string"`
		} `json:"edits"`
		Questions []struct {
			Question string `json:"question"`
			Options  []struct {
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(b.Input, &in)
	e := Entry{Kind: KindTool, Text: string(b.Input), Extra: map[string]string{"name": b.Name, "call": b.ID}}
	if in.FilePath != "" {
		e.Extra["path"] = in.FilePath
	}
	if todo, ok := claudeTodo(b.Name, b.Input, e); ok {
		return todo
	}
	switch b.Name {
	case "Edit":
		e.Kind, e.Text = KindDiff, diffText(in.OldString, in.NewString)
	case "MultiEdit":
		var parts []string
		for _, ed := range in.Edits {
			parts = append(parts, diffText(ed.OldString, ed.NewString))
		}
		e.Kind, e.Text = KindDiff, strings.Join(parts, "\n")
	case "Write":
		e.Kind, e.Text = KindDiff, diffText("", in.Content)
	case "AskUserQuestion":
		var lines []string
		for _, q := range in.Questions {
			lines = append(lines, q.Question)
			for _, o := range q.Options {
				lines = append(lines, "- "+o.Label)
			}
		}
		e.Kind, e.Text = KindQuestion, strings.Join(lines, "\n")
	case "ExitPlanMode":
		var plan struct {
			Plan string `json:"plan"`
		}
		_ = json.Unmarshal(b.Input, &plan)
		e.Kind, e.Text = KindPlan, plan.Plan
	}
	return e
}

// diffText shows an edit as its removed lines, then its added lines.
func diffText(old, new string) string {
	var lines []string
	for _, l := range splitLines(old) {
		lines = append(lines, "- "+l)
	}
	for _, l := range splitLines(new) {
		lines = append(lines, "+ "+l)
	}
	return strings.Join(lines, "\n")
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// resultText is a tool result's words: a string, or its text blocks.
func resultText(content json.RawMessage) string {
	var plain string
	if json.Unmarshal(content, &plain) == nil {
		return plain
	}
	var parts []claudeBlock
	_ = json.Unmarshal(content, &parts)
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func (c claude) unknown(base, at, version string) []Entry {
	c.counts.Add("claude/" + version)
	return []Entry{{ID: base + "#0", At: at, Kind: KindUnknown}}
}
