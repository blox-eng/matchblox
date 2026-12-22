package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func needsYou(t *testing.T) (Model, sample.Session) {
	t.Helper()
	s := boardMatch("flint-auth", time.Hour)
	st := boardState(s)
	st.Queue = append(st.Queue, waitFor(s, queue.StatePermission, 4*time.Minute))
	m := boardModel(t, st)
	return m, m.all.sessions[0]
}

// opened is the row of s in m, open.
func opened(m Model, s sample.Session, w int, link sideLink) []string {
	m.rowOpen = paneOf(s)
	return plainLines(m.sideRow(s, w, false, link))
}

// TestARowIsOneLine: chosen or not, asking or not. → opens it, → again
// closes it.
func TestARowIsOneLine(t *testing.T) {
	m, s := needsYou(t)
	for _, chosen := range []bool{false, true} {
		if got := m.sideRow(s, 40, chosen, sideLink{}); len(got) != 1 {
			t.Fatalf("chosen %v: %d lines: %q", chosen, len(got), got)
		}
	}
	m.toList()
	m = pressOn(m, "right")
	if got := plainLines(m.sideRow(s, 60, true, sideLink{})); len(got) < 2 || !strings.HasPrefix(got[0], "▌") || !strings.Contains(got[1], "waits:") {
		t.Fatalf("→ does not open the row: %q", got)
	}
	if m = pressOn(m, "right"); len(m.sideRow(s, 60, true, sideLink{})) != 1 {
		t.Fatal("→ again does not close the row")
	}
}

func TestAnOpenRowSaysWhatTheSessionDoes(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	s.LastLine = "Reading the router."
	m := boardModel(t, boardState(s))
	if got := opened(m, m.all.sessions[0], 60, sideLink{}); !strings.Contains(got[1], "Reading the router.") {
		t.Fatalf("row %q", got)
	}
	s.LastLine = ""
	m = boardModel(t, boardState(s))
	if got := opened(m, m.all.sessions[0], 60, sideLink{}); strings.TrimSpace(got[1]) == "" {
		t.Fatalf("nothing said: row %q, want the state word", got)
	}
	st := boardState(s)
	st.Holds = append(st.Holds, proto.Hold{SessionID: s.SessionID, Pane: s.Pane, Name: s.Name, By: holdByYou, Until: boardAt.Add(40 * time.Minute)})
	m = boardModel(t, st)
	at, _ := m.stoppedAt(boardAt.Add(40 * time.Minute))
	if got := opened(m, m.all.sessions[0], 60, sideLink{}); !strings.Contains(got[1], "parked by you until "+at) {
		t.Fatalf("held row %q, want why and until when", got)
	}
}

// TestTheRowLeadsWithTheStateAndTheAgent: what the owner reads first (#737).
func TestTheRowLeadsWithTheStateAndTheAgent(t *testing.T) {
	for agent, mark := range map[string]string{"claude": "✻", "codex": "❋", "cursor": "⬢"} {
		s := boardMatch("hearth-api", time.Hour)
		s.Agent, s.Busy, s.Status = agent, true, "busy"
		m := boardModel(t, boardState(s))
		if l := plainLines(m.sideRow(m.all.sessions[0], 40, false, sideLink{}))[0]; !strings.Contains(l, " "+mark+" hearth-api") {
			t.Errorf("%s: row %q", agent, l)
		}
	}
}

// TestTheRowSaysThePullRequestThatNeedsYouMost, and how many more; open, it
// has each on its track.
func TestTheRowSaysThePullRequestThatNeedsYouMost(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	st := boardState(s)
	word := func(sh proto.Ship, w string) proto.Ship { sh.Word = w; return sh }
	old := word(shipFor(s, 4551, shipRunning, "CI · 6 of 9 jobs", 1, time.Hour), "ci 6/9")
	old.ReadAt = boardAt.Add(-6 * time.Minute)
	st.Ships.Ships = []proto.Ship{old, word(shipFor(s, 4552, shipStuck, "conflicts with main", 1, time.Hour), "conflicts"), shipFor(s, 4553, shipDone, "live", 4, time.Hour)}
	m := boardModel(t, st)
	s = m.all.sessions[0]
	if l := plainLines(m.sideRow(s, 50, false, sideLink{}))[0]; !strings.Contains(l, "#4552 conflicts +2") {
		t.Fatalf("row %q", l)
	}
	if l := plainLines(m.sideRow(s, 34, false, sideLink{}))[0]; !strings.Contains(l, "hearth-api") || !strings.Contains(l, "conflicts +2") {
		t.Fatalf("a narrow row %q loses the name or the state", l)
	}
	text := strings.Join(opened(m, s, 60, sideLink{}), "\n")
	for _, want := range []string{"#4552 ●━✕┄○┄○┄○ conflicts with main", "#4551 ●━◉┄○┄○┄○ CI · 6 of 9 jobs · read 6m ago", "#4553 ●━●━●━●━● live"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	st.Ships.Ships = []proto.Ship{old}
	m = boardModel(t, st)
	if l := plainLines(m.sideRow(m.all.sessions[0], 60, false, sideLink{}))[0]; !strings.Contains(l, "#4551 ci 6/9 · 6m old") {
		t.Fatalf("an old reading does not say so: %q", l)
	}
	m.viewPrefs.List = viewNames
	if l := plainLines(m.sideRow(m.all.sessions[0], 60, false, sideLink{}))[0]; strings.Contains(l, "4551") {
		t.Fatalf("names only: %q", l)
	}
}

// TestAShellLeftBehindIsNoWork: the turn ended and a shell of it still ran,
// and the list said WORKING for days (#737).
func TestAShellLeftBehindIsNoWork(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	s.Reported, s.Status, s.StatusAt = true, sample.StatusShell, boardAt.Add(-18*time.Hour)
	s.Idle = 18 * time.Hour
	m := boardModel(t, boardState(s))
	s = m.all.sessions[0]
	if h := m.sideStateOf(s); h != sideBack {
		t.Fatalf("state %s", h)
	}
	if list := listOf(m); !strings.Contains(list, "IN BACKGROUND · 1") || strings.Contains(list, "WORKING") {
		t.Fatalf("the list:\n%s", list)
	}
	if got := opened(m, s, 60, sideLink{}); !strings.Contains(got[0], "18h") || !strings.Contains(got[1], "its turn ended · 1 shell still runs") {
		t.Fatalf("row %q", got)
	}
}

// TestASessionNothingReadsSaysSo and is never idle.
func TestASessionNothingReadsSaysSo(t *testing.T) {
	s := boardMatch("claude", time.Hour)
	s.Pane, s.Target, s.SessionID, s.Status, s.Context, s.Idle = "", "", "", "", "unknown", 0
	m := boardModel(t, boardState(s))
	if got := plainLines(m.sideRow(m.all.sessions[0], 50, false, sideLink{}))[0]; !strings.Contains(got, "? ") || strings.Contains(got, "now") {
		t.Fatalf("row %q", got)
	}
	for _, agent := range []string{"claude", "codex", "opencode", "cursor", "other"} {
		for _, pane := range []string{"", "%7"} { // a pane: its first sample, or one that could not be read
			for _, ctx := range []string{"unknown", "unmeasured", "fresh"} {
				s.Agent, s.Pane, s.Context, s.SessionID = agent, pane, ctx, "sid-x"
				m = boardModel(t, boardState(s))
				if h := m.sideStateOf(m.all.sessions[0]); h != sideBlind {
					t.Errorf("%s in pane %q, context %s: %s", agent, pane, ctx, h)
				}
			}
		}
	}
}

// TestARowSaysItsChains: a mark on the line, lit for the chosen session's
// chain, and on the open row each chain, its mates' states and the inbox.
func TestARowSaysItsChains(t *testing.T) {
	m := loginChain(t, nil)
	s := sessionNamed(m, "sid-flint-auth")
	m.chains.Mates = []state.MateView{{Member: memberOf(s), Inbox: 20, Full: true}}
	if l := plainLines(m.sideRow(s, 50, false, sideLink{}))[0]; !strings.Contains(l, "flint-auth ≋") {
		t.Fatalf("row %q has no chain mark", l)
	}
	if m.sideRow(s, 50, false, sideLink{lit: true})[0] == m.sideRow(s, 50, false, sideLink{})[0] {
		t.Fatal("a lit chain mark draws as an unlit one")
	}
	text := strings.Join(opened(m, s, 60, sideLink{}), "\n")
	for _, want := range []string{"≋ login  ✦1 ✓1", "✉ 20, full"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestHeldSessionThatAsksShowsItsQuestion(t *testing.T) {
	s := boardMatch("flint-auth", time.Hour)
	s.Ask = &said.Ask{ID: "toolu_a", Questions: []said.Question{{Question: "Do I skip the lint?"}}}
	s.Asks, s.Reported, s.Status = true, true, "waiting"
	st := boardState(s)
	st.Holds = append(st.Holds, proto.Hold{SessionID: s.SessionID, Pane: s.Pane, Name: s.Name, By: "stoker", Why: "not the priority"})
	m := boardModel(t, st)
	s = m.all.sessions[0]
	if m.sideStateOf(s) != sideNeed {
		t.Fatalf("fixture state is %v, not NEEDS YOU", m.sideStateOf(s))
	}
	got := opened(m, s, 50, sideLink{})
	if !strings.Contains(got[1], "Do I skip the lint?") {
		t.Fatalf("row %q, want the question", got)
	}
}

func TestRowShowsAnotherHost(t *testing.T) {
	m, _ := twoHostBoard(t, 120, "flint-auth")
	var other, home sample.Session
	for _, s := range m.all.sessions {
		if s.Host != m.opt.Host {
			other = s
		} else {
			home = s
		}
	}
	if l := plainLines(m.sideRow(other, 50, false, sideLink{}))[0]; !strings.Contains(l, "flint-auth@ws-1") {
		t.Errorf("another host's row %q, want flint-auth@ws-1", l)
	}
	if l := plainLines(m.sideRow(home, 50, false, sideLink{}))[0]; strings.Contains(l, "@") {
		t.Errorf("the home row %q has a host", l)
	}
	one := boardModel(t, boardState(boardMatch("flint-auth", time.Hour)))
	if l := plainLines(one.sideRow(one.all.sessions[0], 50, false, sideLink{}))[0]; strings.Contains(l, "@") {
		t.Errorf("one host: row %q has a host", l)
	}
}

func TestLinksLightOnlyWhenTheChosenIsInTheChain(t *testing.T) {
	m := loginChain(t, nil)
	s := m.all.sessions[slices.IndexFunc(m.all.sessions, func(s sample.Session) bool { return s.Name == "flint-auth" })]
	m.rowOpen = paneOf(s)
	lit := m.sideRow(s, 40, false, sideLink{i: 0, n: 3, lit: true})
	dim := m.sideRow(s, 40, false, sideLink{i: 0, n: 3, lit: false})
	for i := range lit {
		if lit[i] == dim[i] {
			t.Errorf("line %d: a lit link draws as an unlit one: %q", i, lit[i])
		}
	}
	got := plainLines(lit)
	if !strings.Contains(got[0], "├") || !strings.HasPrefix(got[1], "   │") {
		t.Errorf("links %q, want ├ then │ under a two-line row", got)
	}
	last := plainLines(m.sideRow(s, 40, false, sideLink{i: 2, n: 3}))
	if !strings.Contains(last[0], "└") || strings.Contains(last[1], "│") {
		t.Errorf("last link %q, want └ and no │", last)
	}
	f, r := linkOf(1, 3, true)
	if f != "├" || r != "│" {
		t.Errorf("linkOf(1,3,true) = %q %q", f, r)
	}
	if f, r := linkOf(0, 1, true); f != "└" || r != " " {
		t.Errorf("linkOf(0,1,true) = %q %q", f, r)
	}
}

func TestSideMatchHasAGlyphForEachState(t *testing.T) {
	m := loginChain(t, nil)
	want := map[sideState]string{sideNeed: "╿", sideDone: "✓", sideWork: "✦", sideHeld: "╽", sideIdle: "╵", sideBack: "◦", sideBlind: "?"}
	for h, g := range want {
		if got := ansi.Strip(m.sideMatch(sample.Session{}, h)); got != g {
			t.Errorf("%s: %q, want %q", h, got, g)
		}
	}
}

func TestRowFitsItsWidth(t *testing.T) {
	m, a := needsYou(t)
	a.Agent = "cursor"
	rows := []Model{m}
	subjects := []sample.Session{a}
	ship := boardMatch("hearth-api", time.Hour)
	sst := boardState(ship)
	sst.Ships.Ships = append(sst.Ships.Ships, shipFor(ship, 4551, shipRunning, "CI runs", 1, time.Hour))
	sm := boardModel(t, sst)
	rows, subjects = append(rows, sm), append(subjects, sm.all.sessions[0])
	hm, _ := twoHostBoard(t, 120, "flint-auth")
	for _, s := range hm.all.sessions {
		if s.Host != hm.opt.Host {
			rows, subjects = append(rows, hm), append(subjects, s)
		}
	}
	for i := range rows {
		rows[i].viewPrefs.List = viewAll
	}
	m.viewPrefs.List = viewAll
	chain := loginChain(t, nil).byChain()
	for w := 24; w <= 60; w++ {
		for i := range rows {
			for _, l := range rows[i].sideRow(subjects[i], w, true, sideLink{i: 1, n: 3, lit: true}) {
				if lw := ansi.StringWidth(l); lw > w {
					t.Fatalf("width %d, row %d: line is %d wide: %q", w, i, lw, ansi.Strip(l))
				}
			}
		}
		for _, chosen := range []bool{false, true} {
			for _, link := range []sideLink{{}, {i: 0, n: 2, lit: true}} {
				for _, l := range m.sideRow(a, w, chosen, link) {
					if lw := ansi.StringWidth(l); lw > w {
						t.Fatalf("width %d: line is %d wide: %q", w, lw, ansi.Strip(l))
					}
				}
			}
		}
		if lw := ansi.StringWidth(chain.groupHead(chain.sideGroups()[0], 0, false, true, w)); lw > w {
			t.Fatalf("width %d: head is %d wide", w, lw)
		}
	}
}

func TestTheRowShowsTheRecordFlag(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	s.Idle = 30 * time.Hour
	s.Record = "record: no Next step"
	m := boardModel(t, boardState(s))
	got := opened(m, m.all.sessions[0], 60, sideLink{})
	if !strings.Contains(got[1], "record: no Next step") {
		t.Fatalf("row %q; want a second line with the record flag", got)
	}

	m, a := needsYou(t)
	waits := opened(m, a, 60, sideLink{})[1]
	a.Record = "record: no Next step"
	got = opened(m, a, 60, sideLink{})
	if want := strings.TrimSpace(waits) + " · record: no Next step"; strings.TrimSpace(got[1]) != want {
		t.Fatalf("row %q; want the wait words, then the flag: %q", got, want)
	}
	narrow := opened(m, a, 24, sideLink{})
	if strings.Contains(narrow[1], "record") || !strings.HasPrefix(strings.TrimSpace(waits), strings.TrimSuffix(strings.TrimSpace(narrow[1]), "…")) {
		t.Fatalf("a narrow row %q; want the wait words cut, and no flag", narrow)
	}
}

// TestAFullContextHidesNoState: the burnt match of a full context stood in
// for the state, so a session that worked or asked showed neither (#737).
func TestAFullContextHidesNoState(t *testing.T) {
	m := loginChain(t, nil)
	s := sessionNamed(m, "sid-flint-auth")
	s.ContextPct = 99
	for h, want := range map[sideState]string{sideNeed: "╿", sideWork: "✦", sideBack: "◦", sideDone: "✓", sideHeld: "╽", sideIdle: "│"} {
		if got := ansi.Strip(m.sideMatch(s, h)); got != want {
			t.Errorf("%s: %q, want %q", h, got, want)
		}
	}
}

// TestAShellLeftBehindHidesNothing: the shell's group came before a merge
// that waits for you, and after a day the session was idle (#737).
func TestAShellLeftBehindHidesNothing(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	s.Reported, s.Status, s.StatusAt, s.Idle = true, sample.StatusShell, boardAt.Add(-3*time.Hour), 5*time.Minute
	st := boardState(s)
	st.Ships.Ships = []proto.Ship{shipFor(s, 4551, shipWaits, "green · waits for your merge", 2, time.Hour)}
	m := boardModel(t, st)
	if h := m.sideStateOf(m.all.sessions[0]); h != sideNeed || m.needCount() != 1 {
		t.Errorf("a merge waits: %s, need %d", h, m.needCount())
	}
	st.Ships.Ships[0].Kind = shipStuck
	m = boardModel(t, st)
	if h := m.sideStateOf(m.all.sessions[0]); h != sideBack {
		t.Errorf("stuck, and the shell may fix it: %s", h)
	}
	if got := m.sideAge(m.all.sessions[0]); got != "5m" {
		t.Errorf("age %q, want the time since the turn ended", got)
	}
	s.Idle = 30 * time.Hour
	m = boardModel(t, boardState(s))
	if h := m.sideStateOf(m.all.sessions[0]); h != sideBack {
		t.Errorf("after a day: %s", h)
	}
	st = boardState(s)
	st.Ships.Ships = []proto.Ship{shipFor(s, 4551, shipWaits, "green · waits for your merge", 2, time.Hour)}
	m = boardModel(t, st)
	if h := m.sideStateOf(m.all.sessions[0]); h != sideNeed || m.needCount() != 1 {
		t.Errorf("a merge waits after a day: %s, need %d", h, m.needCount())
	}
	// Claude Code's registry can say idle, with the shell seen under it and
	// the queue listing the ended turn.
	s.Idle, s.Status, s.Shells = 5*time.Minute, "idle", []sample.Shell{{}}
	st = boardState(s)
	st.Queue = []queue.Item{waitFor(s, queue.StateFinished, 5*time.Minute)}
	m = boardModel(t, st)
	if h := m.sideStateOf(m.all.sessions[0]); h != sideBack || m.needCount() != 0 {
		t.Errorf("a finished turn with a shell: %s, need %d", h, m.needCount())
	}
}

// TestAnOldReadingLeavesTheName: the age and the count took the whole row.
func TestAnOldReadingLeavesTheName(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	st := boardState(s)
	for n := range 5 {
		sh := shipFor(s, 4551+n, shipStuck, "CI failed · lint", 1, time.Hour)
		sh.Word, sh.ReadAt = "ci failed", boardAt.Add(-12*time.Minute)
		st.Ships.Ships = append(st.Ships.Ships, sh)
	}
	m := boardModel(t, st)
	for w := 24; w <= 60; w++ {
		l := plainLines(m.sideRow(m.all.sessions[0], w, false, sideLink{i: 0, n: 3}))[0]
		if !strings.Contains(l, "✻ hea") || w >= 34 && !strings.Contains(l, "12m") || ansi.StringWidth(l) > w {
			t.Fatalf("width %d: %q", w, l)
		}
	}
}

// TestAnotherServicesWords: a peer's word is text from another machine, and
// an old service sends none.
func TestAnotherServicesWords(t *testing.T) {
	for want, sh := range map[string]proto.Ship{
		"review":    {Kind: shipWaits, Stage: 2, Note: "waits for review"},
		"merge?":    {Kind: shipWaits, Stage: 2, Note: "green · waits for your merge"},
		"conflicts": {Kind: shipStuck, Stage: 1, Note: "conflicts with main"},
		"behind":    {Kind: shipStuck, Stage: 1, Note: "behind main"},
	} {
		if got := shipWord(sh); got != want {
			t.Errorf("%q: %q, want %q", sh.Note, got, want)
		}
	}
	if got := shipWord(proto.Ship{Word: "ci\n6/9\x1b[2J"}); strings.ContainsAny(got, "\n\x1b") {
		t.Errorf("a raw word: %q", got)
	}
}

// TestAFinishedPullRequestIsNoReason: a session that asks showed its live
// pull request, which says nothing of why it needs you.
func TestAFinishedPullRequestIsNoReason(t *testing.T) {
	s := boardMatch("spark-docs", time.Hour)
	st := boardState(s)
	st.Queue = []queue.Item{waitFor(s, queue.StatePermission, 4*time.Minute)}
	st.Ships.Ships = []proto.Ship{shipFor(s, 4540, shipDone, "live", 4, time.Hour)}
	m := boardModel(t, st)
	if l := plainLines(m.sideRow(m.all.sessions[0], 50, false, sideLink{}))[0]; !strings.Contains(l, "4m") || strings.Contains(l, "4540") {
		t.Fatalf("row %q, want how long it waits", l)
	}
	st.Queue = nil
	m = boardModel(t, st)
	if l := plainLines(m.sideRow(m.all.sessions[0], 50, false, sideLink{}))[0]; !strings.Contains(l, "#4540 live") {
		t.Fatalf("row %q, want the pull request", l)
	}
}
