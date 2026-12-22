package said

import "testing"

// TestModeReadsTheFooter: the footer under Claude Code's input names its
// mode in these words (2.1.337, captured in testdata/menus/footer-*.txt).
// Only the lines under the input count; words it does not know give "".
func TestModeReadsTheFooter(t *testing.T) {
	input := "● Done. The tests pass.\n\n──────────────────────\n❯ \n──────────────────────\n"
	for footer, want := range map[string]string{
		"  ⏵⏵ auto mode on (shift+tab to cycle)":                "auto",
		"  ⏵⏵ auto mode on (shift+tab to cycle) · ← 1 agent":    "auto",
		"  ⏸ manual mode on":                                    "default",
		"  ⏵⏵ accept edits on (shift+tab to cycle)":             "acceptEdits",
		"  ⏸ plan mode on (shift+tab to cycle)":                 "plan",
		"  ⏵⏵ bypass permissions on (shift+tab to cycle)":       "bypassPermissions",
		"  ? for shortcuts":                                     "",
		"  ⏵⏵ turbo mode on (shift+tab to cycle)":               "",
		"  ⏸ Plan Mode On":                                      "",
		"":                                                      "",
		"  ⏵⏵ accept edits on (shift+tab to cycle)\n  ctx: 41%": "acceptEdits",
	} {
		if got := Mode(input+footer+"\n", "claude"); got != want {
			t.Errorf("footer %q: got %q, want %q", footer, got, want)
		}
	}
	quoted := "● The footer said ⏵⏵ auto mode on before.\n  ⏸ plan mode on\n──────────────────────\n❯ \n──────────────────────\n  ? for shortcuts\n"
	if got := Mode(quoted, "claude"); got != "" {
		t.Errorf("a reply that quotes the words above the input: got %q", got)
	}
	if got := Mode(input+"  ⏵⏵ auto mode on (shift+tab to cycle)\n", "codex"); got != "" {
		t.Errorf("another agent: got %q", got)
	}
}

func TestOnlyAnAgentsOwnModesAreModes(t *testing.T) {
	for _, m := range []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"} {
		if !IsMode("claude", m) {
			t.Errorf("%q is Claude Code's", m)
		}
	}
	for _, m := range []string{"", "Plan", "plan ", "dontAsk", "<script>"} {
		if IsMode("claude", m) {
			t.Errorf("%q is no mode of Claude Code", m)
		}
	}
	if IsMode("codex", "plan") || IsMode("cursor-agent", "plan") {
		t.Error("only Claude Code's modes are known")
	}
	if got := ModeLabel("plan"); got != "plan mode" {
		t.Errorf("ModeLabel(plan) = %q", got)
	}
}

// TestModeReadsTheBypassFooterAsCaptured: the screen of Claude Code started
// with --dangerously-skip-permissions, as the owner captured it on
// 2026-12-22. A status line sits between the input box and the footer.
func TestModeReadsTheBypassFooterAsCaptured(t *testing.T) {
	screen := "                                        ◐ medium · /effort\n" +
		"──────────────────────\n" +
		"❯ Try \"fix typecheck errors\"\n" +
		"──────────────────────\n" +
		"  Opus 5.6 api\n" +
		"  ⏵⏵ bypass permissions on (shift+tab to cycle) · ← 2 agents\n"
	if got := Mode(screen, "claude"); got != "bypassPermissions" {
		t.Errorf("got %q, want bypassPermissions", got)
	}
}
