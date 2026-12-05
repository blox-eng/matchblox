package service

import (
	"encoding/json"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// heldMainCard is a review world with main's push held, and the act that
// dismisses its card.
func heldMainCard(t *testing.T) (*scanWorld, proto.Act) {
	t.Helper()
	w, _ := reviewActWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.commit(".github/workflows/x.yml")
	w.held("main", head)
	if got := w.scan(); len(got) != 1 || got[0].State != "waits" {
		t.Fatalf("Reviews = %+v, want main waiting", got)
	}
	raw, err := json.Marshal(proto.ReviewAct{Head: head, Dir: w.repo, Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	return w, proto.Act{RecID: proto.ReviewDismissPrefix + "%0", Text: string(raw)}
}

// Hostile: an agent's process leaves its tree (setsid, its parent gone):
// no pane, no terminal. It says it is a console and dismisses its own
// held card: refused, as is a caller whose pid the service cannot read.
func TestADetachedProcessIsNoConsole(t *testing.T) {
	w, a := heldMainCard(t)
	w.s.PeerPane = func(int) string { return "" }
	w.s.TTYPane = func(int) (string, bool) { return "", false }
	for _, pid := range []int{5555, -1} {
		if res := actOver(t, w.s, pid, proto.ClientConsole, a); res.Err != noReview {
			t.Errorf("pid %d: %+v, want %q", pid, res, noReview)
		}
	}
	if got := w.scan(); len(got) != 1 {
		t.Fatalf("Reviews = %+v, want the card kept", got)
	}
}

// The owner's desk, in a terminal no agent runs on, dismisses it.
func TestTheOwnersDeskStillActs(t *testing.T) {
	w, a := heldMainCard(t)
	w.s.PeerPane = func(int) string { return "" }
	w.s.TTYPane = func(int) (string, bool) { return "", true }
	if res := actOver(t, w.s, 5555, proto.ClientConsole, a); res.Err != "" {
		t.Fatalf("the desk's dismiss: %+v", res)
	}
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want the card dismissed", got)
	}
}

// Hostile: an agent runs outside tmux; its process keeps the agent's
// terminal. That terminal is no pane, but it is an agent's: nothing tells
// that the person sends.
func TestAnAgentsTerminalOutsideTmuxIsNotThePersons(t *testing.T) {
	w, _ := reviewActWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "solo", PID: 9}}
	w.s.mu.Unlock()
	tty := func(pid int) (ttyDevice, bool) { return ttyDevice{136, 4}, pid == 9 || pid == 5555 }
	dev := func(string) (ttyDevice, bool) { return ttyDevice{}, false }
	if pane, ok := w.s.paneOfTerminal(5555, tty, dev); ok {
		t.Fatalf("paneOfTerminal = %q, true; want it unplaced", pane)
	}
}
