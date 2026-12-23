package chat

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// codexQuiet are the response items Codex keeps for itself. They hold no chat.
var codexQuiet = map[string]bool{"additional_tools": true}

type codex struct {
	version string
	counts  *Counts
}

// NewCodex decodes the lines of a Codex rollout that version of Codex
// wrote. It reads only the response items: the event messages repeat them.
// It counts each item it cannot read in counts, under `codex/<version>`.
func NewCodex(version string, counts *Counts) Decoder {
	if version == "" {
		version = "unknown"
	}
	return codex{version, counts}
}

// CodexVersion is the version of Codex that wrote a rollout, from its first
// line, or "" when that line is not the session's meta.
func CodexVersion(first []byte) string {
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			Version string `json:"cli_version"`
		} `json:"payload"`
	}
	if json.Unmarshal(first, &meta) != nil || meta.Type != "session_meta" {
		return ""
	}
	return meta.Payload.Version
}

type codexItem struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	CallID  string `json:"call_id"`
	Role    string `json:"role"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Input     string          `json:"input"`
	Action    json.RawMessage `json:"action"`
	Output    json.RawMessage `json:"output"`
}

func (c codex) Decode(rec []byte, at string) []Entry {
	var row struct {
		Type      string    `json:"type"`
		Timestamp string    `json:"timestamp"`
		Payload   codexItem `json:"payload"`
	}
	if json.Unmarshal(rec, &row) != nil {
		// Another record's payload may not fit an item's fields: only
		// then is the line read a second time, for its type alone.
		var head struct {
			Type string `json:"type"`
		}
		key := "codex/" + c.version
		if json.Unmarshal(rec, &head) != nil {
			key = "codex/unknown"
		} else if head.Type != "response_item" {
			return nil
		}
		c.counts.Add(key)
		return []Entry{{ID: at + "#0", At: at, Kind: KindUnknown}}
	}
	p := row.Payload
	if row.Type != "response_item" || codexQuiet[p.Type] || p.Type == "message" && p.Role == "developer" {
		return nil
	}
	// An output shares its call's call_id, so only a call falls back to it.
	base := p.ID
	if base == "" && !strings.HasSuffix(p.Type, "_output") {
		base = p.CallID
	}
	if base == "" {
		base = at
	}
	var out []Entry
	add := func(i int, e Entry) {
		if e.Kind == KindUnknown {
			c.counts.Add("codex/" + c.version)
		}
		e.ID, e.At = base+"#"+strconv.Itoa(i), at
		e.stamp(row.Timestamp)
		e.capText()
		out = append(out, e)
	}
	switch p.Type {
	case "message":
		for i, b := range p.Content {
			switch {
			case b.Type == "input_text" && p.Role == "user":
				if !HarnessText(b.Text) {
					add(i, Entry{Kind: KindUser, Text: b.Text})
				}
			case b.Type == "input_image" && p.Role == "user":
				add(i, Entry{Kind: KindUser, Text: "Image", Extra: map[string]string{"image": "1"}})
			case b.Type == "output_text" && p.Role == "assistant":
				add(i, withProgress(Entry{Kind: KindAssistant, Text: b.Text}))
			default:
				add(i, Entry{Kind: KindUnknown})
			}
		}
	case "reasoning":
		var texts []string
		for _, s := range p.Summary {
			texts = append(texts, s.Text)
		}
		add(0, Entry{Kind: KindThinking, Text: strings.Join(texts, "\n\n")})
	case "function_call":
		var args struct {
			Input string `json:"input"`
		}
		if p.Name == "apply_patch" {
			_ = json.Unmarshal([]byte(p.Arguments), &args)
		}
		e := codexTool(p.Name, p.CallID, p.Arguments, args.Input)
		if p.Name == "update_plan" {
			e = codexTodo(p.Arguments, e)
		}
		add(0, e)
	case "custom_tool_call":
		var patch string
		switch p.Name {
		case "apply_patch":
			patch = p.Input
		case "exec":
			patch = execPatch(p.Input)
		}
		e := codexTool(p.Name, p.CallID, p.Input, patch)
		if cmd := execCommand(p.Input); p.Name == "exec" && e.Kind == KindTool && cmd != "" {
			e.Extra["command"] = cmd
		}
		add(0, e)
	case "local_shell_call":
		var action struct {
			Command []string `json:"command"`
		}
		_ = json.Unmarshal(p.Action, &action)
		var patch string
		if len(action.Command) == 2 && action.Command[0] == "apply_patch" {
			patch = action.Command[1]
		}
		add(0, codexTool("local_shell", p.CallID, string(p.Action), patch))
	case "web_search_call":
		add(0, codexTool("web_search", p.CallID, string(p.Action), ""))
	case "function_call_output", "custom_tool_call_output":
		e := Entry{Kind: KindResult, Text: codexOutput(p.Output), Extra: map[string]string{"call": p.CallID}}
		if out, failed, ok := execOutput(e.Text); ok && p.Type == "custom_tool_call_output" {
			e.Text = out
			if failed {
				e.Extra["error"] = "true"
			}
		}
		add(0, e)
	default:
		add(0, Entry{Kind: KindUnknown})
	}
	return out
}

// codexTool is a tool call's entry: a diff when patch, all that the call
// does, is one patch. Any other call keeps text whole, so that nothing it
// ran stays out of view.
func codexTool(name, call, text, patch string) Entry {
	e := Entry{Kind: KindTool, Text: text, Extra: map[string]string{"name": name, "call": call}}
	patch = strings.TrimSpace(patch)
	const begin, end = "*** Begin Patch", "*** End Patch"
	if !strings.HasPrefix(patch, begin+"\n") || !strings.HasSuffix(patch, "\n"+end) ||
		strings.Count("\n"+patch, "\n"+end) != 1 {
		return e
	}
	e.Kind, e.Text = KindDiff, patch
	for _, l := range strings.Split(patch, "\n") {
		for _, op := range []string{"*** Update File: ", "*** Add File: ", "*** Delete File: "} {
			if path, ok := strings.CutPrefix(l, op); ok {
				e.Extra["path"] = path
				return e
			}
		}
	}
	return e
}

// The forms of exec code Codex writes: one exec_command call, bare or in
// text(await …) or text((await …).output), whose object holds cmd and then
// only number or boolean options.
var (
	execHead = regexp.MustCompile(`^\s*(?:text\(\(?await\s+)?tools\.exec_command\(\s*\{\s*cmd\s*:\s*`)
	execTail = regexp.MustCompile(`^(?:\s*,\s*[A-Za-z_]\w*\s*:\s*(?:\d+|true|false))*\s*,?\s*\}\s*\)(?:\s*\)|\s*\)\s*\.output\s*\))?\s*;?\s*$`)
)

// execCommand is the command the code of Codex's exec tool runs, when the
// whole code is one of the forms execHead and execTail name and cmd is one
// string literal; else "". Any other code shows no command: the row must
// never name a command other than the one that ran.
func execCommand(code string) string {
	at := execHead.FindStringIndex(code)
	if at == nil {
		return ""
	}
	cmd, rest, ok := jsString(code[at[1]:])
	if !ok || !execTail.MatchString(rest) || strings.Contains(rest, "cmd") {
		return ""
	}
	return cmd
}

var (
	patchHead = regexp.MustCompile(`^\s*(?:text\(\(?)?\s*(?:await\s+)?tools\.apply_patch\(\s*`)
	patchTail = regexp.MustCompile(`^\s*\)(?:\s*\)|\s*\)\s*\.output\s*\))?\s*;?\s*$`)
)

// execPatch is the patch the code of Codex's exec tool applies, when the
// whole code is one apply_patch call of one string literal; else "".
func execPatch(code string) string {
	at := patchHead.FindStringIndex(code)
	if at == nil {
		return ""
	}
	patch, rest, ok := jsString(code[at[1]:])
	if !ok || !patchTail.MatchString(rest) {
		return ""
	}
	return patch
}

// jsString reads the JavaScript string literal s starts with: quoted, or a
// template with no ${…} in it, and gives the code after it. It is false for
// any other code.
func jsString(s string) (lit, rest string, ok bool) {
	if s == "" || !strings.ContainsRune("\"'`", rune(s[0])) {
		return "", "", false
	}
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == q:
			return b.String(), s[i+1:], true
		case c == '\\' && i+1 < len(s):
			i++
			switch e := s[i]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\\', '"', '\'', '`', '$':
				b.WriteByte(e)
			default:
				return "", "", false
			}
		case c == '\n' && q != '`', c == '$' && q == '`' && strings.HasPrefix(s[i+1:], "{"):
			return "", "", false
		default:
			b.WriteByte(c)
		}
	}
	return "", "", false
}

// execOutput is the output that the result of Codex's exec tool holds as
// JSON after its "Script completed" lines, and whether its command failed.
// ok is false for any other text.
func execOutput(text string) (out string, failed, ok bool) {
	rest, ok := strings.CutPrefix(text, "Script completed\n")
	if !ok {
		return "", false, false
	}
	_, body, ok := strings.Cut(rest, "\nOutput:\n")
	if !ok {
		return "", false, false
	}
	var r struct {
		ExitCode *int    `json:"exit_code"`
		Output   *string `json:"output"`
	}
	if json.Unmarshal([]byte(body), &r) != nil || r.Output == nil {
		return "", false, false
	}
	return *r.Output, r.ExitCode != nil && *r.ExitCode != 0, true
}

// codexOutput is a tool output's words: a string, or its text parts.
func codexOutput(output json.RawMessage) string {
	if t := bytes.TrimLeft(output, " \t\r\n"); len(t) > 0 && t[0] == '"' {
		var plain string
		_ = json.Unmarshal(output, &plain)
		return plain
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(output, &parts)
	var texts []string
	for _, p := range parts {
		if p.Type == "input_text" || p.Type == "output_text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}
