package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestDeskEdgeLightsItsHalf: on the four-pane desk the list's right edge
// lights its top half while the list has the keys, and its bottom half while
// the agent has them, as tmux's border did with two panes.
func TestDeskEdgeLightsItsHalf(t *testing.T) {
	st := boardFixture(t)
	m := boardShot(t, st, 32, 20, func(m *Model) {
		m.deskFrame, m.beside, m.opt.Beside = true, "%9", true
	})
	for _, c := range []struct {
		listKeys      bool
		litTop, litLo bool
	}{{true, true, false}, {false, false, true}} {
		m.agentKeys = !c.listKeys
		lines := strings.Split(m.render(), "\n")
		if len(lines) != 20 {
			t.Fatalf("%d lines, want 20", len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w != 32 {
				t.Fatalf("line %d is %d wide, want 32: %q", i, w, ansi.Strip(l))
			}
			last := ansi.Strip(ansi.Cut(l, 31, 32))
			want := " "
			if i < 10 && c.litTop || i >= 10 && c.litLo {
				want = deskEdge
			}
			if last != want {
				t.Fatalf("list keys %v: line %d ends %q, want %q", c.listKeys, i, last, want)
			}
		}
	}
}
