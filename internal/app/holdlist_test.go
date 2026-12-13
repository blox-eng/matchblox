package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
)

// holdConsole is the console on the two-host fixture, sessions listed and
// the keys in the list, on a clock the test moves.
func holdConsole(t *testing.T) (Model, proto.State, proto.State, *time.Time) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(deskListDir, "two-hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Hosts []struct {
			Name  string      `json:"name"`
			State proto.State `json:"state"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	clock := demoAt
	m := New(Options{NoMotion: true, Conn: newFake(), Peers: []Peer{{Host: in.Hosts[1].Name}}, Now: func() time.Time { return clock }})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 132, Height: 30})
	next, _ = next.Update(stateMsg(in.Hosts[0].State))
	next, _ = next.Update(linkState(in.Hosts[1].Name, in.Hosts[1].State))
	m = next.(Model)
	m.toList()
	return m, in.Hosts[0].State, in.Hosts[1].State, &clock
}

// quietOrder is the desk's QUIET rows, by name, as the console lists them.
func quietOrder(m Model) []string {
	var out []string
	for _, s := range m.snap.Sessions {
		if m.groupLabel(s) == "QUIET" && s.Host == "" {
			out = append(out, s.Name)
		}
	}
	return out
}

func withDeskUse(st proto.State, name string, use float64) proto.State {
	st.Sessions = slices.Clone(st.Sessions)
	for i := range st.Sessions {
		if st.Sessions[i].Name == name {
			st.Sessions[i].Use = use
		}
	}
	return st
}

func TestTheListHoldsWhileYouMoveInIt(t *testing.T) {
	m, desk, _, clock := holdConsole(t)
	before := quietOrder(m)
	m = pressOn(m, "down")
	*clock = clock.Add(time.Second)
	next, _ := m.Update(stateMsg(withDeskUse(desk, "cold", 9)))
	if got := quietOrder(next.(Model)); !slices.Equal(got, before) {
		t.Fatalf("QUIET moved to %v under a key 1 s old, was %v", got, before)
	}
}

// TestTheListMovesFiveSecondsLater: 5 s after the last key the hold ends,
// and the move then waits the list's settle (desklist.SettleFor).
func TestTheListMovesFiveSecondsLater(t *testing.T) {
	m, desk, _, clock := holdConsole(t)
	m = pressOn(m, "down")
	*clock = clock.Add(5 * time.Second)
	next, _ := m.Update(stateMsg(withDeskUse(desk, "cold", 9)))
	if got := quietOrder(next.(Model)); len(got) > 0 && got[0] == "cold" {
		t.Fatalf("QUIET = %v at once: the move must settle first", got)
	}
	*clock = clock.Add(desklist.SettleFor)
	next, _ = next.(Model).Update(settleMsg{})
	if got := quietOrder(next.(Model)); len(got) == 0 || got[0] != "cold" {
		t.Fatalf("QUIET = %v once the list settled: cold must lead", got)
	}
}

func TestAnAskMovesThroughTheHold(t *testing.T) {
	m, desk, _, clock := holdConsole(t)
	m = pressOn(m, "down")
	*clock = clock.Add(time.Second)
	asks := slices.Clone(desk.Sessions)
	for i := range asks {
		if asks[i].Name == "cold" {
			asks[i].Permits, asks[i].Status = true, "idle"
		}
	}
	desk.Sessions = asks
	next, _ := m.Update(stateMsg(desk))
	for _, s := range next.(Model).snap.Sessions {
		if s.Name == "cold" && s.Host == "" {
			if g := next.(Model).groupLabel(s); g != "NEEDS YOU" {
				t.Fatalf("cold asks but is listed in %s during the hold", g)
			}
		}
	}
}
