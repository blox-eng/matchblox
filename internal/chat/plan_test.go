package chat

import "testing"

func TestATodoListIsATodoEntry(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"TodoWrite","input":{"todos":[{"content":"Fix the sign","status":"completed","activeForm":"Fixing the sign"},{"content":"Run the tests","status":"in_progress","activeForm":"Running the tests"},{"content":"Ship","status":"pending","activeForm":"Shipping"}]}}]}}`,
	)
	if len(got) != 1 || got[0].Kind != KindTodo {
		t.Fatalf("want one todo entry: %+v", got)
	}
	want := `[{"text":"Fix the sign","state":"completed"},{"text":"Run the tests","state":"in_progress"},{"text":"Ship","state":"pending"}]`
	if got[0].Extra["items"] != want || got[0].Extra["call"] != "t1" || got[0].Extra["name"] != "TodoWrite" {
		t.Errorf("extras %v, want items %s", got[0].Extra, want)
	}
}

// TestTheTaskToolsAreTodoEntries: Claude Code's task tools change one
// item at a time; each entry says which change it is.
func TestTheTaskToolsAreTodoEntries(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"TaskCreate","input":{"subject":"Write the tests","description":"Cover the sign"}}]}}`,
		`{"type":"assistant","uuid":"u2","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"TaskUpdate","input":{"taskId":"1","status":"completed"}}]}}`,
	)
	if len(got) != 2 || got[0].Kind != KindTodo || got[1].Kind != KindTodo {
		t.Fatalf("want two todo entries: %+v", got)
	}
	if got[0].Extra["items"] != `[{"text":"Write the tests","state":"pending"}]` || got[0].Extra["task"] != "create" {
		t.Errorf("create: %v", got[0].Extra)
	}
	if got[1].Extra["items"] != `[{"id":"1","state":"completed"}]` || got[1].Extra["task"] != "update" {
		t.Errorf("update: %v", got[1].Extra)
	}
}

func TestThePlanToolIsAPlanEntry(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"ExitPlanMode","input":{"plan":"Fix the sign\n1. Change - to +"}}]}}`,
	)
	if len(got) != 1 || got[0].Kind != KindPlan || got[0].Text != "Fix the sign\n1. Change - to +" || got[0].Extra["call"] != "t1" {
		t.Fatalf("want one plan entry: %+v", got)
	}
}

// TestAProgressLineEndsAReply: matchblox asks each reply to end on its
// Progress line; the bar's fraction and step ride along, and the line
// stays in the text.
func TestAProgressLineEndsAReply(t *testing.T) {
	text := "Tests pass now.\n\nProgress [███░░] Write the docs"
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Tests pass now.\n\nProgress [███░░] Write the docs"}]}}`,
		`{"type":"assistant","uuid":"u2","message":{"role":"assistant","content":[{"type":"text","text":"Progress [█░░░] early\nThen more words."}]}}`,
		`{"type":"user","uuid":"u3","message":{"role":"user","content":"Progress [██░░] mine"}}`,
		`{"type":"assistant","uuid":"u4","message":{"role":"assistant","content":[{"type":"text","text":"Progress [░░░░]"}]}}`,
	)
	if len(got) != 4 || got[0].Text != text {
		t.Fatalf("entries %+v", got)
	}
	if p := got[0].Extra["progress"]; p != `{"done":3,"total":5,"step":"Write the docs"}` {
		t.Errorf("progress %q", p)
	}
	for _, e := range got[1:3] {
		if p, ok := e.Extra["progress"]; ok {
			t.Errorf("%s: progress %q from a line that does not end a reply", e.ID, p)
		}
	}
	if p := got[3].Extra["progress"]; p != `{"done":0,"total":4}` {
		t.Errorf("an empty bar: progress %q", p)
	}
	codex := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"response_item","payload":{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"Done.\nProgress [██] Ship"}]}}`,
	)
	if len(codex) != 1 || codex[0].Extra["progress"] != `{"done":2,"total":2,"step":"Ship"}` {
		t.Errorf("codex: %+v", codex)
	}
}

// TestCodexsPlanToolIsATodoEntry: Codex keeps its checklist with the
// update_plan tool, the whole list each call.
func TestCodexsPlanToolIsATodoEntry(t *testing.T) {
	got := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"response_item","payload":{"type":"function_call","id":"fc1","call_id":"c1","name":"update_plan","arguments":"{\"explanation\":\"Start\",\"plan\":[{\"step\":\"Read the code\",\"status\":\"completed\"},{\"step\":\"Fix it\",\"status\":\"in_progress\"}]}"}}`,
	)
	if len(got) != 1 || got[0].Kind != KindTodo {
		t.Fatalf("want one todo entry: %+v", got)
	}
	if want := `[{"text":"Read the code","state":"completed"},{"text":"Fix it","state":"in_progress"}]`; got[0].Extra["items"] != want {
		t.Errorf("items %q, want %s", got[0].Extra["items"], want)
	}
}
