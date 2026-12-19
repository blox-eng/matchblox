package chat

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// todoItem is one item of an agent's todo list, as Extra["items"] holds
// it: its words and its state in the agent's own word (pending,
// in_progress, completed). A task tool's update names the item by ID.
type todoItem struct {
	ID    string `json:"id,omitempty"`
	Text  string `json:"text,omitempty"`
	State string `json:"state"`
}

func todoJSON(items []todoItem) string {
	b, _ := json.Marshal(items) // strings only: it cannot fail
	return string(b)
}

// claudeTodo is the todo entry of Claude Code's TodoWrite, a whole list,
// or of its task tools, one item each, with Extra["task"] naming the
// change; ok is false for any other tool.
func claudeTodo(name string, input json.RawMessage, e Entry) (Entry, bool) {
	var in struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
		Subject string `json:"subject"`
		TaskID  string `json:"taskId"`
		Status  string `json:"status"`
	}
	_ = json.Unmarshal(input, &in)
	var items []todoItem
	switch name {
	case "TodoWrite":
		items = []todoItem{}
		for _, t := range in.Todos {
			items = append(items, todoItem{Text: t.Content, State: t.Status})
		}
	case "TaskCreate":
		items, e.Extra["task"] = []todoItem{{Text: in.Subject, State: "pending"}}, "create"
	case "TaskUpdate":
		items, e.Extra["task"] = []todoItem{{ID: in.TaskID, Text: in.Subject, State: in.Status}}, "update"
	default:
		return e, false
	}
	e.Kind, e.Extra["items"] = KindTodo, todoJSON(items)
	return e, true
}

// codexTodo is the todo entry of Codex's update_plan, a whole list.
func codexTodo(arguments string, e Entry) Entry {
	var in struct {
		Plan []struct {
			Step   string `json:"step"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	_ = json.Unmarshal([]byte(arguments), &in)
	items := []todoItem{}
	for _, p := range in.Plan {
		items = append(items, todoItem{Text: p.Step, State: p.Status})
	}
	e.Kind, e.Extra["items"] = KindTodo, todoJSON(items)
	return e
}

// progressLine is the line matchblox asks each reply to end on
// (hooks.ProgressPrompt): "Progress [███░░] the step".
var progressLine = regexp.MustCompile(`^Progress \[([█▓▰■]*)([░▱□]*)\]\s*(.*)$`)

// withProgress marks an assistant entry whose text ends on a Progress line
// with Extra["progress"]: the bar's done and total cells and the step. The
// line stays in the text.
func withProgress(e Entry) Entry {
	text := strings.TrimRight(e.Text, " \n")
	m := progressLine.FindStringSubmatch(text[strings.LastIndexByte(text, '\n')+1:])
	if m == nil {
		return e
	}
	done := utf8.RuneCountInString(m[1])
	total := done + utf8.RuneCountInString(m[2])
	if total == 0 {
		return e
	}
	b, _ := json.Marshal(struct {
		Done  int    `json:"done"`
		Total int    `json:"total"`
		Step  string `json:"step,omitempty"`
	}{done, total, strings.TrimSpace(m[3])})
	if e.Extra == nil {
		e.Extra = map[string]string{}
	}
	e.Extra["progress"] = string(b)
	return e
}
