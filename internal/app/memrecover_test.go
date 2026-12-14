package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/state"
)

// rowText is s's list row as plain text, by its name.
func rowText(t *testing.T, m Model, name string) string {
	t.Helper()
	for _, s := range m.sideSessions() {
		if s.Name == name {
			return ansi.Strip(strings.Join(m.sideRow(s, 100, false, sideLink{}), "\n"))
		}
	}
	t.Fatalf("no %s in the list", name)
	return ""
}

// TestBTogglesTheRow: b on web's row sends memrecover:%4, and the row shows
// the off mark at once and once the service says so.
func TestBTogglesTheRow(t *testing.T) {
	web := boardMatch("web", time.Hour)
	web.Pane = "%4"
	st := boardState(web)
	m := listShot(t, st, 160, 38, "web")
	if row := rowText(t, m, "web"); strings.Contains(row, "r off") {
		t.Fatalf("row before b: %q", row)
	}
	m = pressOn(m, "b")
	if !hasAct(boardFake(m), "memrecover:%4") {
		t.Fatalf("b sent %+v, want memrecover:%%4", boardFake(m).acts())
	}
	if row := rowText(t, m, "web"); !strings.Contains(row, "web r off") {
		t.Fatalf("row after b: %q, want the off mark", row)
	}
	st.RecoverOff = map[string]bool{web.SessionID: true}
	next, _ := m.Update(stateMsg(st))
	m = next.(Model)
	if row := rowText(t, m, "web"); !strings.Contains(row, "web r off") || len(m.pendingActs) != 0 {
		t.Fatalf("row %q, pending %+v: want the off mark from the service", row, m.pendingActs)
	}
}

// TestRecoveredRowShowsItsCount: the row of a session the OS killed and
// matchblox brought back once ends its name with r1.
func TestRecoveredRowShowsItsCount(t *testing.T) {
	web := boardMatch("web", time.Hour)
	st := boardState(web)
	st.Recovered = map[string]state.Recovered{web.SessionID: {Name: "web", Pane: web.Pane, Count: 1, State: state.RecoverBack}}
	m := listShot(t, st, 160, 38, "web")
	if row := rowText(t, m, "web"); !strings.Contains(row, "web r1") {
		t.Fatalf("row %q, want web r1", row)
	}
}
