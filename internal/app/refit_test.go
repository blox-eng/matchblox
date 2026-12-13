package app

import (
	"slices"
	"testing"
)

// TestRefitResizesAndUnsetsInOneCall: resize-window -A leaves the window
// at window-size manual. A timeout between it and the unset would keep the
// agent's window at one size for good, and the next refit would take that
// size as the owner's (#688 review). Both go to tmux as one command list.
func TestRefitResizesAndUnsetsInOneCall(t *testing.T) {
	var calls [][]string
	run := func(args ...string) (string, error) {
		calls = append(calls, args)
		return "", nil
	}
	refit(run, "@7")
	for _, c := range calls {
		if slices.Contains(c, "resize-window") {
			if !slices.Contains(c, "set-option") {
				t.Fatalf("resize-window went alone, so a timeout can leave window-size manual: %q", calls)
			}
			return
		}
	}
	t.Fatalf("refit sent no resize-window: %q", calls)
}
