package said

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModeReadsTheFooter(t *testing.T) {
	for file, want := range map[string]string{
		"footer-auto.txt":         ModeAuto,
		"footer-manual.txt":       ModeManual,
		"footer-accept-edits.txt": ModeAcceptEdits,
		"footer-plan.txt":         ModePlan,
		"answered.txt":            ModeAuto,
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "menus", file))
		if err != nil {
			t.Fatal(err)
		}
		if got := Mode(string(b)); got != want {
			t.Errorf("%s: Mode = %q, want %q", file, got, want)
		}
	}
}

func TestModeReadsOnlyBelowThePrompt(t *testing.T) {
	for name, screen := range map[string]string{
		"no footer": "● Done.\n────\n❯ \n────\n  Opus 5.5 app\n",
		"quoted above the prompt": "● The footer said ⏵⏵ auto mode on (shift+tab to cycle)\n" +
			"  ⏵⏵ auto mode on (shift+tab to cycle)\n────\n❯ \n────\n  Opus 5.5 app\n",
		"no prompt": "  ⏵⏵ auto mode on (shift+tab to cycle)\n",
	} {
		if got := Mode(screen); got != "" {
			t.Errorf("%s: Mode = %q, want \"\"", name, got)
		}
	}
}

func TestModeReadsAStyledFooter(t *testing.T) {
	screen := "────\n❯ \n────\n  \x1b[38;5;141m⏵⏵ bypass permissions on\x1b[39m (shift+tab to cycle)\n"
	if got := Mode(screen); got != ModeBypass {
		t.Errorf("Mode = %q, want %q", got, ModeBypass)
	}
}
