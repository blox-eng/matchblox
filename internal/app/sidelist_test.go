package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// loginChain is kindle-web (idle), flint-auth (needs you) and wick-mobile
// (works) in one chain, in that team order. edit changes the state first.
func loginChain(t *testing.T, edit func(*proto.State, map[string]*sample.Session)) Model {
	t.Helper()
	return boardModel(t, loginState(edit))
}

// loginState is the state of loginChain.
func loginState(edit func(*proto.State, map[string]*sample.Session)) proto.State {
	ss := map[string]*sample.Session{}
	var list []sample.Session
	for _, n := range []string{"kindle-web", "flint-auth", "wick-mobile"} {
		s := boardMatch(n, time.Hour)
		list = append(list, s)
	}
	for i := range list {
		ss[list[i].Name] = &list[i]
	}
	st := boardState()
	st.Queue = append(st.Queue, waitFor(list[1], queue.StatePermission, 4*time.Minute))
	ss["wick-mobile"].Busy, ss["wick-mobile"].Status, ss["wick-mobile"].Idle = true, "busy", 0
	if edit != nil {
		edit(&st, ss)
	}
	st.Sessions = list
	st.Chains = &state.ChainsView{Chains: []chains.Chain{{ID: "c1", Name: "login", Repo: "/home/user/src/hearth"}}}
	for _, s := range list {
		st.Chains.Chains[0].Members = append(st.Chains.Chains[0].Members, memberOf(s))
	}
	return st
}

// waitingLogin is loginChain with the named members gone from the host:
// each waits for recover.
func waitingLogin(t *testing.T, names ...string) Model {
	t.Helper()
	st := loginState(nil)
	st.Sessions = slices.DeleteFunc(st.Sessions, func(s sample.Session) bool {
		if !slices.Contains(names, s.Name) {
			return false
		}
		st.Chains.Mates = append(st.Chains.Mates, state.MateView{Member: memberOf(s), Wait: &state.WaitView{Name: s.Name, Agent: "claude"}})
		return true
	})
	return boardModel(t, st)
}

// groupOfState is the group a session in state h is listed in.
func groupOfState(gs []sideGroup, h sideState) (sideGroup, bool) {
	for _, g := range gs {
		if g.group == h.group() {
			return g, true
		}
	}
	return sideGroup{}, false
}

func unitNames(u sideUnit) []string {
	var out []string
	for _, s := range u.members {
		out = append(out, s.Name)
	}
	return out
}

func TestEmptyGroupHasNoEntry(t *testing.T) {
	s := boardMatch("hearth-api", time.Hour)
	st := boardState(s)
	gs := boardModel(t, st).sideGroups()
	if _, ok := groupOfState(gs, sideNeed); ok {
		t.Fatalf("NEEDS YOU has an entry with no session that needs you: %v", gs)
	}
	if g, ok := groupOfState(gs, sideDone); !ok || g.count != 1 {
		t.Fatalf("QUIET %v, want one session", g)
	}
	if _, ok := groupOfState(gs, sideWork); ok {
		t.Fatalf("WORKING has an entry for a quiet turn: %v", gs)
	}
}

// The sidebar's groups are the desk list's: NEEDS YOU · WORKING · QUIET ·
// HELD, one set on the console, its sidebar and the phone (owner,
// 2026-12-05). A finished turn and an idle agent share QUIET.
func TestSidebarGroupsAreTheDeskListGroups(t *testing.T) {
	done := boardMatch("hearth-api", time.Hour)
	idle := boardMatch("ember-cli", 2*time.Hour)
	idle.Idle = 25 * time.Hour // cold: idle, not finished
	m := boardModel(t, boardState(done, idle))
	if h := m.sideStateOf(m.all.sessions[1]); h != sideIdle {
		t.Fatalf("ember-cli is %v, want idle", h)
	}
	gs := m.sideGroups()
	if len(gs) != 1 || gs[0].group != desklist.Quiet || gs[0].count != 2 {
		t.Fatalf("groups %+v, want one QUIET group of two", gs)
	}
	if !slices.Equal(desklist.GroupNames[:], []string{"NEEDS YOU", "SHIP", "WORKING", "QUIET", "HELD"}) {
		t.Fatalf("desk list groups %v", desklist.GroupNames)
	}
	list := listOf(m)
	if !strings.Contains(list, "QUIET · 2") || strings.Contains(list, "DONE") || strings.Contains(list, "IDLE") {
		t.Fatalf("the list:\n%s", list)
	}
}

// TestAMemberStaysInItsOwnState: a chain moved all its members to the group
// of its neediest one, so sessions that worked stood under NEEDS YOU (#737).
func TestAMemberStaysInItsOwnState(t *testing.T) {
	gs := loginChain(t, nil).sideGroups()
	for h, want := range map[sideState]string{sideNeed: "flint-auth", sideWork: "wick-mobile", sideDone: "kindle-web"} {
		if g, ok := groupOfState(gs, h); !ok || g.count != 1 || len(g.units) != 1 || g.units[0].members[0].Name != want {
			t.Errorf("%s holds %+v, want %s alone", h.head(), g, want)
		}
	}
}

// TestByChainKeepsEachChainWhole: every member in team order, held ones too,
// and the neediest chain first.
func TestByChainKeepsEachChainWhole(t *testing.T) {
	m := loginChain(t, func(st *proto.State, ss map[string]*sample.Session) {
		s := ss["kindle-web"]
		st.Holds = append(st.Holds, proto.Hold{SessionID: s.SessionID, Pane: s.Pane, Name: s.Name, By: holdByYou})
	})
	m = pressOn(m, "C")
	gs := m.sideGroups()
	if gs[0].group != groupChain || !slices.Equal(unitNames(gs[0].units[0]), []string{"kindle-web", "flint-auth", "wick-mobile"}) {
		t.Fatalf("groups %+v, want the login chain first and whole", gs)
	}
	list := listOf(m)
	if !strings.Contains(list, "≋ login") || !strings.Contains(list, "╿1 ✦1 ╽1") {
		t.Fatalf("the head does not count its states:\n%s", list)
	}
	if m = pressOn(m, "C"); m.sideGroups()[0].group != desklist.Waits {
		t.Fatal("C again does not group by state")
	}
}

// TestAFoldedChainDrawsNoRow: a tap on a chain's head folds that chain alone.
func TestAFoldedChainDrawsNoRow(t *testing.T) {
	m := pressOn(loginChain(t, nil), "C")
	m.sideFold = map[foldKey]bool{m.sideGroups()[0].fold(): true}
	if list := listOf(m); strings.Contains(list, "flint-auth") || !strings.Contains(list, "≋ login") {
		t.Fatalf("a folded chain:\n%s", list)
	}
	if len(m.sideWalk()) != 0 {
		t.Fatalf("the keys walk a folded chain: %v", m.sideWalk())
	}
}

// A session in two chains is one row: the list walks by session, so a
// second row of it stopped ↓ and ↑ there (owner, 2026-11-16).
func TestASessionInTwoChainsIsOneRow(t *testing.T) {
	var list []sample.Session
	for _, n := range []string{"kindle-web", "flint-auth", "ember-billing"} {
		list = append(list, boardMatch(n, time.Hour))
	}
	st := boardState()
	st.Sessions = list
	st.Chains = &state.ChainsView{Chains: []chains.Chain{
		{ID: "c1", Name: "login", Repo: "/home/user/src/hearth", Members: []chains.Member{memberOf(list[0]), memberOf(list[1])}},
		{ID: "c2", Name: "billing", Repo: "/home/user/src/hearth", Members: []chains.Member{memberOf(list[1]), memberOf(list[2])}},
	}}
	by := boardModel(t, st)
	for range 2 {
		twoChainWalk(t, by)
		by = pressOn(by, "C")
	}
	if list := listOf(by.byChain()); !strings.Contains(list, "flint-auth · in login") {
		t.Fatalf("the second chain does not name flint-auth:\n%s", list)
	}
}

// byChain is m with its list by chain.
func (m Model) byChain() Model {
	m.viewPrefs.ByChain, m.side = true, nil
	return m
}

func twoChainWalk(t *testing.T, m Model) {
	t.Helper()
	walk := m.sideWalk()
	if len(walk) != 3 {
		t.Fatalf("the list has %d rows for 3 sessions: %v", len(walk), walk)
	}
	m.sideAt = walk[0]
	seen := []paneKey{m.chosenSide()}
	for range 4 {
		m.sideMove(1)
		if c := m.chosenSide(); c != seen[len(seen)-1] {
			seen = append(seen, c)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("↓ from the top reached %v, want all 3 sessions", seen)
	}
}

func TestOrderInAGroupHoldsWhileStatesHold(t *testing.T) {
	build := func(order ...int) Model {
		var ss []sample.Session
		st := boardState()
		for i, n := range []string{"hearth-api", "spark-docs", "cinder-ci", "ember-billing"} {
			s := boardMatch(n, time.Hour)
			s.Busy, s.Status, s.Idle = true, "busy", 0
			s.Started = boardAt.Add(-time.Duration(4-i) * time.Hour)
			ss = append(ss, s)
		}
		for _, i := range order {
			st.Sessions = append(st.Sessions, ss[i])
		}
		return boardModel(t, st)
	}
	a, b := build(2, 0, 3, 1).sideOrder(), build(3, 1, 0, 2).sideOrder()
	if !slices.Equal(a, b) {
		t.Fatalf("two refreshes with the input in another order\n%v\n%v", a, b)
	}
	var names []string
	for _, p := range a {
		names = append(names, p.pane)
	}
	if want := []string{"%hearth-api", "%spark-docs", "%cinder-ci", "%ember-billing"}; !slices.Equal(names, want) {
		t.Fatalf("order %v, want the oldest start first %v", names, want)
	}
}

// TestAWhollyHeldChainDrawsNoEmptyChain: every member held, each in HELD,
// and no chain unit is left with nothing in it.
func TestAWhollyHeldChainDrawsNoEmptyChain(t *testing.T) {
	m := loginChain(t, func(st *proto.State, ss map[string]*sample.Session) {
		for _, s := range ss {
			st.Holds = append(st.Holds, proto.Hold{SessionID: s.SessionID, Pane: s.Pane, Name: s.Name, By: holdByYou})
		}
	})
	gs := m.sideGroups()
	if len(gs) != 1 || gs[0].group != desklist.Held || gs[0].count != 3 || len(gs[0].units) != 3 {
		t.Fatalf("groups %+v, want HELD alone with three rows", gs)
	}
}

// TestByChainKeepsEachWaitingMember: a member that waits for recover with no
// live mate was in no chain and in no group.
func TestByChainKeepsEachWaitingMember(t *testing.T) {
	for n := 1; n <= 3; n++ {
		names := []string{"kindle-web", "flint-auth", "wick-mobile"}
		m := waitingLogin(t, names[:n]...)
		m.all.sessions = nil
		m = m.byChain()
		if list := listOf(m); strings.Count(list, "◌ ") != n || len(m.sideWalk()) != n {
			t.Errorf("%d wait: the list walks %d:\n%s", n, len(m.sideWalk()), list)
		}
	}
}

// TestANarrowedListCountsItsRows: with one chain shown, the heads counted
// the sessions of every chain.
func TestANarrowedListCountsItsRows(t *testing.T) {
	st, other := loginState(nil), boardMatch("spark-docs", time.Hour)
	st.Sessions = append(st.Sessions, other)
	st.Queue = append(st.Queue, waitFor(other, queue.StatePermission, time.Minute))
	m := boardModel(t, st)
	if list := listOf(m); !strings.Contains(list, "NEEDS YOU · 2") {
		t.Fatalf("the whole list:\n%s", list)
	}
	m.boardChain = "login"
	if list := listOf(m); !strings.Contains(list, "NEEDS YOU · 1") || strings.Contains(list, "spark-docs") {
		t.Fatalf("one chain:\n%s", list)
	}
}
