package said

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/menu"
)

// canary is text the agent's reply put above a menu: a prompt read from
// the pane never carries it.
const canary = "canary-9d1 export TOKEN=[REDACTED]"

// The captures below are written by hand from the agents' own menus, in
// the layout of the captures in testdata/menus and menu_test.go. Claude
// Code draws its prompts under a rule; Codex draws its approval under its
// reply, with no rule.
const (
	claudeBash = `● I'll clean the build folder first. ` + canary + `
  ⎿  ` + canary + `

────────────────────────────────────────────────────────────
 Bash command

   rm -rf build
   Remove the old build output

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and don't ask again for rm commands in /work/app
   3. No, and tell Claude what to do differently (esc)

 Esc to cancel · Tab to amend
`
	claudeEdit = `● Fixing the sign in add(). ` + canary + `

────────────────────────────────────────────────────────────
 Edit file
 ╭──────────────────────────────────────────────────────────╮
 │ calc.py                                                  │
 │                                                          │
 │ 1  def add(a, b):                                        │
 │ 2 -    return a - b                                      │
 │ 2 +    return a + b                                      │
 ╰──────────────────────────────────────────────────────────╯
 Do you want to make this edit to calc.py?
 ❯ 1. Yes
   2. Yes, allow all edits during this session (shift+tab)
   3. No, and tell Claude what to do differently (esc)

 Esc to cancel
`
	claudeFetch = `● Reading the docs page. ` + canary + `

────────────────────────────────────────────────────────────
 Fetch

   https://example.com/docs
   Claude wants to fetch content from example.com

 Do you want to allow Claude to fetch this content?
 ❯ 1. Yes
   2. Yes, and don't ask again for example.com
   3. No, and tell Claude what to do differently (esc)

 Esc to cancel
`
	claudePlan = `● The plan is ready. ` + canary + `

 Ready to code?

 Here is Claude's plan:
╭────────────────────────────────────────────────────────────╮
│ Fix the sign in add() ` + canary + `                         │
│ 1. Change - to +                                           │
│ 2. Run the tests                                           │
╰────────────────────────────────────────────────────────────╯

 Would you like to proceed?

 ❯ 1. Yes, and use auto mode
   2. Yes, and manually approve edits
   3. No, keep planning

 Esc to cancel
`
	claudeTrust = `` + canary + `
────────────────────────────────────────────────────────────
 Do you trust the files in this folder?

 /work/app

 Claude Code may read, write, or execute files contained in this
 directory. This can pose security risks, so only use files from
 trusted sources.

 ❯ 1. Yes, I trust this folder
   2. No, exit

 Enter to confirm · Esc to cancel
`
	claudeModel = `● Done. ` + canary + `

` + canary + `
 ❯ 1. Default (recommended)
   2. Opus
   3. Haiku

 Enter to select · Esc to cancel
`
	codexRun = `› Run the tests
• I'll run the test suite. ` + canary + `

  Would you like to run the following command?

  $ go test ./...

› 1. Yes, just this once (y)
  2. Yes, and don't ask again for this command in this session (a)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
)

// TestAPromptCarriesOnlyItsMenuBlock: whatever the reply above a menu
// says, the prompt read from the pane holds the menu block alone: the
// lines under the rule or the box above it, else the question and what
// follows it. A menu with neither has no title.
func TestAPromptCarriesOnlyItsMenuBlock(t *testing.T) {
	far := canary + "\n" + strings.Repeat("  building the release notes\n", 14)
	for name, c := range map[string]struct{ screen, agent string }{
		"claude bash":            {claudeBash, "claude"},
		"claude edit":            {claudeEdit, "claude"},
		"claude fetch":           {claudeFetch, "claude"},
		"claude plan":            {claudePlan, "claude"},
		"claude trust":           {claudeTrust, "claude"},
		"a menu with no title":   {claudeModel, "claude"},
		"codex approval":         {codexRun, "codex"},
		"a question far up":      {far + " Which one?\n ❯ 1. Fast\n   2. Safe\n", "claude"},
		"lines under a far rule": {"────\n" + far + " ❯ 1. Fast\n   2. Safe\n", "claude"},
	} {
		p := PromptOf(c.screen, c.agent)
		if p == nil {
			t.Errorf("%s: no prompt", name)
			continue
		}
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "canary-9d1") || strings.Contains(string(b), "release notes") {
			t.Errorf("%s: the prompt carries text from outside its menu: %s", name, b)
		}
	}
}

// TestPromptKinds: each agent's menu gives its kind, the tool and what it
// does, and the options in order in the agent's own words.
func TestPromptKinds(t *testing.T) {
	deny := PromptOption{N: 3, Text: "No, and tell Claude what to do differently (esc)", Typed: true}
	for name, c := range map[string]struct {
		screen, agent string
		want          Prompt
	}{
		"claude bash": {claudeBash, "claude", Prompt{Kind: PromptPermission, Tool: "Bash", Detail: "rm -rf build\nRemove the old build output",
			Title: "Do you want to proceed?", Options: []PromptOption{{N: 1, Text: "Yes"}, {N: 2, Text: "Yes, and don't ask again for rm commands in /work/app", Widens: true}, deny}}},
		"claude edit": {claudeEdit, "claude", Prompt{Kind: PromptPermission, Tool: "Edit", Detail: "calc.py",
			Title: "Do you want to make this edit to calc.py?", Options: []PromptOption{{N: 1, Text: "Yes"}, {N: 2, Text: "Yes, allow all edits during this session (shift+tab)", Widens: true}, deny}}},
		"claude fetch": {claudeFetch, "claude", Prompt{Kind: PromptPermission, Tool: "WebFetch", Detail: "https://example.com/docs\nClaude wants to fetch content from example.com",
			Title: "Do you want to allow Claude to fetch this content?", Options: []PromptOption{{N: 1, Text: "Yes"}, {N: 2, Text: "Yes, and don't ask again for example.com", Widens: true}, deny}}},
		"claude plan": {claudePlan, "claude", Prompt{Kind: PromptPlan, Title: "Would you like to proceed?",
			Options: []PromptOption{{N: 1, Text: "Yes, and use auto mode", Widens: true}, {N: 2, Text: "Yes, and manually approve edits"}, {N: 3, Text: "No, keep planning"}}}},
		"claude trust": {claudeTrust, "claude", Prompt{Kind: PromptTrust, Title: "Do you trust the files in this folder?",
			Detail:  "/work/app\nClaude Code may read, write, or execute files contained in this\ndirectory. This can pose security risks, so only use files from\ntrusted sources.",
			Options: []PromptOption{{N: 1, Text: "Yes, I trust this folder"}, {N: 2, Text: "No, exit"}}}},
		"another menu": {claudeModel, "claude", Prompt{Kind: PromptMenu,
			Options: []PromptOption{{N: 1, Text: "Default (recommended)"}, {N: 2, Text: "Opus"}, {N: 3, Text: "Haiku"}}}},
		"codex approval": {codexRun, "codex", Prompt{Kind: PromptPermission, Tool: "shell", Detail: "go test ./...", Title: "Would you like to run the following command?",
			Options: []PromptOption{{N: 1, Text: "Yes, just this once (y)"}, {N: 2, Text: "Yes, and don't ask again for this command in this session (a)", Widens: true},
				{N: 3, Text: "No, and tell Codex what to do differently (esc)", Typed: true}}}},
	} {
		got := PromptOf(c.screen, c.agent)
		if got == nil {
			t.Errorf("%s: no prompt", name)
			continue
		}
		if got.Sign == "" {
			t.Errorf("%s: no signature", name)
		}
		got.Sign = ""
		if !reflect.DeepEqual(*got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, *got, c.want)
		}
	}
	for _, screen := range []string{"● Done. The tests pass.\n\n────\n❯ \n────\n  ⏵⏵ auto mode on (shift+tab to cycle)\n", "● Two ways:\n  1. Fast\n  2. Safe\n\n────\n❯ \n────\n"} {
		if p := PromptOf(screen, "claude"); p != nil {
			t.Errorf("no menu, got %+v", p)
		}
	}
}

// codexTrust is Codex 0.172's Folder access prompt, as said_test.go
// captured it.
const codexTrust = `
  Folder access
  /work/app

  Trust this folder? Codex can read, edit, and run files here, subject to your permission settings. Folder settings can run code
  automatically, even without a model request. Continue only if you trust these files. Your trust decision will be saved.

› 1. Trust and continue
  2. Back to Agent Command Center

  enter continue · esc back
`

// TestCodexFolderAccessIsATrustPrompt: the card's options are the menu's
// own words, so a choose: act with one of them matches the pane.
func TestCodexFolderAccessIsATrustPrompt(t *testing.T) {
	p := PromptOf(codexTrust, "codex")
	if p == nil {
		t.Fatal("no prompt")
	}
	want := []PromptOption{{N: 1, Text: "Trust and continue"}, {N: 2, Text: "Back to Agent Command Center"}}
	if p.Kind != PromptTrust || !reflect.DeepEqual(p.Options, want) {
		t.Fatalf("got %+v", *p)
	}
	read := menu.Read(codexTrust)
	for _, o := range p.Options {
		if read[o.N] != o.Text {
			t.Errorf("option %d: the card says %q, the pane %q", o.N, o.Text, read[o.N])
		}
	}
}

// TestOptionWidens: an option that lets the agent run without asking
// widens; one that answers this once does not. The agents' own words, from
// the captures and the 2026-12-22 ruling.
func TestOptionWidens(t *testing.T) {
	for text, want := range map[string]bool{
		// Claude Code's permission prompts.
		"Yes": false,
		"Yes, and don't ask again for go test commands":            true,
		"Yes, and don't ask again for rm commands in /work/app":    true,
		"Yes, and don't ask again for example.com":                 true,
		"Yes, and don’t ask again for example.com":                 true,
		"Yes, allow all edits during this session (shift+tab)":     true,
		"Yes, and always allow access to <work> from this project": true,
		"Allow access to <work> from this project":                 false,
		"No": false,
		"No, and tell Claude what to do differently (esc)": false,
		// Claude Code's plan menu.
		"Yes, and use auto mode":                               true,
		"Yes, and auto-accept edits":                           true,
		"Yes, clear context and auto-accept edits (shift+tab)": true,
		"Yes, and bypass permissions":                          true,
		"Yes, and manually approve edits":                      false,
		"Yes, manually approve edits":                          false,
		"No, keep planning":                                    false,
		// Claude Code's trust prompt.
		"Yes, I trust this folder": false,
		"No, exit":                 false,
		// Codex.
		"Yes, just this once (y)": false,
		"Yes, and don't ask again for this command in this session (a)": true,
		"Yes, and do not ask again for this command (a)":                true,
		"No, and tell Codex what to do differently (esc)":               false,
		// OpenCode.
		"Allow once":   false,
		"Allow always": true,
		"Reject":       false,
		// A menu of the agent's own.
		"Default (recommended)": false,
		"ACCEPT EDITS":          true,
	} {
		if got := OptionWidens(text); got != want {
			t.Errorf("OptionWidens(%q) = %v, want %v", text, got, want)
		}
	}
}
