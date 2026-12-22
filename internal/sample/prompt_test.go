package sample

import (
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/said"
)

func promptRow(mode string) string {
	return `{"type":"user","isSidechain":false,"permissionMode":"` + mode + `","timestamp":"2026-12-19T10:00:00Z","message":{"role":"user","content":"Fix the sign in add()"}}` + "\n"
}

// TestTheModeIsTheNewestTranscriptRows: the newest row that names a
// permission mode tells it; a name matchblox does not know tells none.
func TestTheModeIsTheNewestTranscriptRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	for body, want := range map[string]string{
		promptRow("default") + promptRow("acceptEdits"): "acceptEdits",
		promptRow("auto") + claudeAsks:                  "auto",
		promptRow("auto") + promptRow("yolo"):           "",
		claudeAsks:                                      "",
	} {
		writeFile(t, path, body)
		if u, _ := lastUsage(path, int64(len(body))); u.Mode != want {
			t.Errorf("mode %q, want %q, from\n%s", u.Mode, want, body)
		}
	}
}

// claudeEndsPlan is a turn that ends plan mode: the plan tool's call, waiting.
const claudeEndsPlan = `{"type":"assistant","isSidechain":false,"timestamp":"2026-12-19T10:01:00Z","message":{"model":"m","content":[{"type":"tool_use","id":"toolu_01P","name":"ExitPlanMode","input":{"plan":"Fix the sign in add()\n1. Change - to +\n2. Run the tests"}}],"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n"

func TestAPendingPlanIsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, claudeEndsPlan)
	if u, _ := lastUsage(path, int64(len(claudeEndsPlan))); u.Plan != "Fix the sign in add()\n1. Change - to +\n2. Run the tests" {
		t.Fatalf("plan %q", u.Plan)
	}
	approved := claudeEndsPlan + `{"type":"user","isSidechain":false,"message":{"content":[{"type":"tool_result","content":"User has approved your plan.","tool_use_id":"toolu_01P"}]}}` + "\n"
	writeFile(t, path, approved)
	if u, _ := lastUsage(path, int64(len(approved))); u.Plan != "" {
		t.Fatalf("an approved plan still waits: %q", u.Plan)
	}
}

const (
	bashMenu = "────\n Bash command\n\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No, and tell Claude what to do differently (esc)\n\n Esc to cancel\n"
	planMenu = " Would you like to proceed?\n\n ❯ 1. Yes, and use auto mode\n   2. Yes, and manually approve edits\n   3. No, keep planning\n"
	atRest   = "● Done.\n\n────\n❯ \n────\n  ⏸ plan mode on (shift+tab to cycle)\n"
	noFooter = "● Done.\n\n────\n❯ \n────\n"
)

// TestReadMenusSetsThePromptAndTheMode: the pane's menu is the prompt,
// with the plan from the transcript on a plan menu; a waiting question
// tool is the prompt from its call; the footer's mode wins over the
// transcript's, which stays when the pane names none.
func TestReadMenusSetsThePromptAndTheMode(t *testing.T) {
	ask := &said.Ask{ID: "toolu_012X", Questions: []said.Question{{Question: "Which next?", Multi: true, Options: []said.Option{{Label: "A"}, {Label: "B"}}}}}
	screens := map[string]string{"%1": bashMenu, "%2": planMenu, "%3": "anything\n", "%4": atRest, "%5": noFooter}
	s := &Sampler{Capture: func([]string) map[string]string { return screens }}
	read := map[string]func([]Session, []int){
		"readMenus": s.readMenus,
		"readPanes": func(ss []Session, idx []int) { s.readPanes(ss, idx, fixtureNow) },
	}
	for name, fill := range read {
		sessions := []Session{
			{Pane: "%1", Agent: "claude", Reported: true},
			{Pane: "%2", Agent: "claude", Reported: true, plan: "Fix the sign"},
			{Pane: "%3", Agent: "claude", Reported: true, Ask: ask},
			{Pane: "%4", Agent: "claude", Reported: true, Mode: "auto"},
			{Pane: "%5", Agent: "claude", Reported: true, Mode: "auto"},
		}
		fill(sessions, []int{0, 1, 2, 3, 4})
		if p := sessions[0].Prompt; p == nil || p.Kind != said.PromptPermission || p.Tool != "Bash" || len(p.Options) != 2 {
			t.Errorf("%s: the permission menu gives %+v", name, p)
		}
		if p := sessions[1].Prompt; p == nil || p.Kind != said.PromptPlan || p.Plan != "Fix the sign" {
			t.Errorf("%s: the plan menu gives %+v", name, p)
		}
		if p := sessions[2].Prompt; p == nil || p.Kind != said.PromptQuestion || p.Ask != "toolu_012X" || !p.Typed ||
			len(p.Questions) != 1 || !p.Questions[0].Multi {
			t.Errorf("%s: the question tool gives %+v", name, p)
		}
		if p := sessions[3].Prompt; p != nil {
			t.Errorf("%s: a pane at rest gives %+v", name, p)
		}
		if got := sessions[3].Mode; got != "plan" {
			t.Errorf("%s: the footer's mode is %q, want plan", name, got)
		}
		if got := sessions[4].Mode; got != "auto" {
			t.Errorf("%s: with no footer the transcript's mode is %q, want auto", name, got)
		}
	}
}
