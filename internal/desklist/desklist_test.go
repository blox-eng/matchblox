package desklist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

var dir = filepath.Join("..", "..", "testdata", "desklist")

func twoHosts(t *testing.T) Input {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "two-hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// TestBuildMatchesTheConsoleOrder: the golden is the order the console drew
// before the rules moved here (internal/app TestConsoleOrderIsTheDeskListGolden).
func TestBuildMatchesTheConsoleOrder(t *testing.T) {
	rows, _ := Build(twoHosts(t))
	type row struct {
		Host  string `json:"host"`
		Name  string `json:"name"`
		Group string `json:"group"`
	}
	var got []byte
	for _, r := range rows {
		line, _ := json.Marshal(row{r.Host, r.Session.Name, GroupNames[r.Group]})
		got = append(append(got, line...), '\n')
	}
	want, err := os.ReadFile(filepath.Join(dir, "two-hosts.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("Build lists\n%s\nwant\n%s", got, want)
	}
	for _, r := range rows {
		if r.Host == "build-box" && r.Session.Name == "stoker" && (!r.Head || !r.Headless || r.Chain != "c2") {
			t.Errorf("build-box's headless head: %+v", r)
		}
	}
}

func TestAsksIsMenuPermitOrAsk(t *testing.T) {
	rows, _ := Build(twoHosts(t))
	asks := map[[2]string]bool{}
	for _, r := range rows {
		asks[[2]string{r.Host, r.Session.Name}] = r.Asks
	}
	for k, want := range map[[2]string]bool{
		{"", "docs"}:              false, // waits by its queue row only
		{"", "api-fix"}:           true,  // a drawn menu
		{"build-box", "review"}:   true,  // a permit while it works
		{"build-box", "question"}: true,  // an adapter's question, no menu
		{"build-box", "api-fix"}:  false,
	} {
		if got, ok := asks[k]; !ok || got != want {
			t.Errorf("%v asks %v (listed %v), want %v", k, got, ok, want)
		}
	}
}

// groupsOf is each row's group name on one host, by session name.
func groupsOf(rows []Row, host string) map[string]string {
	m := map[string]string{}
	for _, r := range rows {
		if r.Host == host {
			m[r.Session.Name] = GroupNames[r.Group]
		}
	}
	return m
}

// TestAHeldChainMemberSinksToHeld: a hold beats the chain's need (#683).
func TestAHeldChainMemberSinksToHeld(t *testing.T) {
	in := twoHosts(t)
	in.Hosts[0].State.Holds = append(in.Hosts[0].State.Holds, proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	rows, _ := Build(in)
	got := groupsOf(rows, "")
	// chain-a is the one member left: no block lifts it, it is in its own group.
	if got["chain-b"] != "HELD" || got["chain-a"] != "WORKING" {
		t.Fatalf("chain-b %q, chain-a %q; want HELD and WORKING", got["chain-b"], got["chain-a"])
	}
	if last := rows[len(rows)-1]; GroupNames[last.Group] != "HELD" {
		t.Fatalf("last row %s in %s; HELD is last", last.Session.Name, GroupNames[last.Group])
	}
}

// TestAWhollyHeldChainLeavesNothingOutside: every member held, all in HELD.
// The head is not a member: one that asks stays in NEEDS YOU, since it asks.
func TestAWhollyHeldChainLeavesNothingOutside(t *testing.T) {
	in := twoHosts(t)
	in.Hosts[0].State.Holds = append(in.Hosts[0].State.Holds,
		proto.Hold{SessionID: "sid-a", Pane: "%7", Name: "chain-a"},
		proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	rows, _ := Build(in)
	got := groupsOf(rows, "")
	if got["chain-a"] != "HELD" || got["chain-b"] != "HELD" {
		t.Fatalf("chain-a %q, chain-b %q; want both HELD", got["chain-a"], got["chain-b"])
	}
	if got["stoker-s1"] != "NEEDS YOU" {
		t.Fatalf("the head that asks is in %q, want NEEDS YOU", got["stoker-s1"])
	}
}

// TestAHeldHeadSinksAlone: a held head goes to HELD; its members keep their
// own groups.
func TestAHeldHeadSinksAlone(t *testing.T) {
	in := twoHosts(t)
	in.Hosts[0].State.Holds = append(in.Hosts[0].State.Holds, proto.Hold{Pane: "%9@mbx", Name: "stoker-s1"})
	rows, _ := Build(in)
	got := groupsOf(rows, "")
	if got["stoker-s1"] != "HELD" || got["chain-a"] == "HELD" || got["chain-b"] == "HELD" {
		t.Fatalf("stoker-s1 %q, chain-a %q, chain-b %q; want only the head in HELD", got["stoker-s1"], got["chain-a"], got["chain-b"])
	}
}

// withUse sets the published use of the session name on host.
func withUse(t *testing.T, in Input, host, name string, use float64) {
	t.Helper()
	for i := range in.Hosts {
		if in.Hosts[i].Name != host {
			continue
		}
		for j := range in.Hosts[i].State.Sessions {
			if in.Hosts[i].State.Sessions[j].Name == name {
				in.Hosts[i].State.Sessions[j].Use = use
				return
			}
		}
	}
	t.Fatalf("no session %s on %s", name, host)
}

// groupOrder is the "host/name" of each row in group g, in order.
func groupOrder(rows []Row, g int) []string {
	var out []string
	for _, r := range rows {
		if r.Group == g {
			out = append(out, r.Session.Host+"/"+r.Session.Name)
		}
	}
	return out
}

func TestUseLeadsInsideAGroup(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "desk", "cold", 9)
	rows, _ := Build(in)
	if got := groupOrder(rows, Quiet); got[0] != "desk/cold" {
		t.Fatalf("QUIET = %v: the used session must lead", got)
	}
}

func TestUseLeadsInsideNeedsYou(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "desk", "docs", 5)
	rows, _ := Build(in)
	if got := groupOrder(rows, Waits); got[0] != "desk/docs" {
		t.Fatalf("NEEDS YOU = %v: the used session must lead", got)
	}
}

func TestUseNeverCrossesAGroup(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "desk", "pocket", 50)
	rows, _ := Build(in)
	seenWorking := false
	for _, r := range rows {
		switch {
		case r.Group == Working:
			seenWorking = true
		case r.Group == Waits && seenWorking:
			t.Fatalf("%s needs you but sits after WORKING", r.Session.Name)
		}
	}
	if got := groupOrder(rows, Working); got[0] != "desk/pocket" {
		t.Fatalf("WORKING = %v: the used session must lead its own group", got)
	}
}

func TestAnOlderHostRanksAfterUsedOnes(t *testing.T) {
	in := twoHosts(t) // build-box sends no use
	withUse(t, in, "desk", "notes", 2)
	withUse(t, in, "desk", "cold", 1)
	rows, _ := Build(in)
	got := groupOrder(rows, Quiet)
	if want := []string{"desk/notes", "desk/cold", "build-box/notes"}; !slices.Equal(got, want) {
		t.Fatalf("QUIET = %v, want %v", got, want)
	}
}

func TestAChainSitsByItsMostUsedMatch(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "build-box", "chain-x", 7)
	withUse(t, in, "desk", "pocket", 3)
	rows, _ := Build(in)
	got := groupOrder(rows, Working)
	// Inside the chain the needier match leads, as before: use orders
	// the chain among the group, not its matches against their need.
	if want := []string{"build-box/stoker", "build-box/chain-y", "build-box/chain-x", "desk/pocket"}; !slices.Equal(got[:4], want) {
		t.Fatalf("WORKING = %v: the chain, by its most used match, must lead, then pocket", got)
	}
}

var c1 = ChainKey{"desk", "c1"}

// rowNamed is the row of session name on host ("" is the desk).
func rowNamed(t *testing.T, rows []Row, host, name string) Row {
	t.Helper()
	for _, r := range rows {
		if r.Host == host && r.Session.Name == name {
			return r
		}
	}
	t.Fatalf("no row %s on %q", name, host)
	return Row{}
}

// withMember adds a quiet session to the desk and makes it a member of c1
// at place at in team order.
func withMember(in Input, name string, pid int, sid string, at int) {
	st := &in.Hosts[0].State
	st.Sessions = append(st.Sessions, sample.Session{Name: name, PID: pid, SessionID: sid, Pane: "%" + strconv.Itoa(pid), Status: "idle"})
	ms := st.Chains.Chains[0].Members
	st.Chains.Chains[0].Members = slices.Insert(slices.Clone(ms), at, chains.Member{SessionID: sid})
}

// withWait makes sid a member of c1 at place at that waits for recover.
func withWait(in Input, sid string, at int) {
	st := &in.Hosts[0].State
	ms := st.Chains.Chains[0].Members
	st.Chains.Chains[0].Members = slices.Insert(slices.Clone(ms), at, chains.Member{SessionID: sid})
	st.Chains.Mates = append(slices.Clone(st.Chains.Mates), state.MateView{Member: chains.Member{SessionID: sid}, Wait: &state.WaitView{}})
}

func withBusy(t *testing.T, in Input, name string) {
	t.Helper()
	for i, s := range in.Hosts[0].State.Sessions {
		if s.Name == name {
			in.Hosts[0].State.Sessions[i].Busy = true
			return
		}
	}
	t.Fatalf("no session %s on the desk", name)
}

func hold(in Input, h proto.Hold) {
	in.Hosts[0].State.Holds = append(slices.Clone(in.Hosts[0].State.Holds), h)
}

func TestAHeldMemberLeavesALoneRowTagged(t *testing.T) {
	in := twoHosts(t)
	hold(in, proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	rows, ix := Build(in)
	if a := rowNamed(t, rows, "", "chain-a"); a.Chain != "" || a.Tag != "c1" {
		t.Fatalf("chain-a Chain %q Tag %q; want a plain row tagged c1", a.Chain, a.Tag)
	}
	if _, ok := ix.BlockOf(c1); ok {
		t.Fatalf("c1 is a block with one free member")
	}
	if b := rowNamed(t, rows, "", "chain-b"); b.Group != Held || b.Tag != "c1" || b.Chain != "" {
		t.Fatalf("chain-b %s Chain %q Tag %q; want HELD tagged c1", GroupNames[b.Group], b.Chain, b.Tag)
	}
}

func TestTwoFreeMembersMakeABlockWithTheHeldOneListed(t *testing.T) {
	in := twoHosts(t)
	withMember(in, "chain-c", 111, "sid-c", 2)
	hold(in, proto.Hold{SessionID: "sid-c", Pane: "%111", Name: "chain-c"})
	_, ix := Build(in)
	b, ok := ix.BlockOf(c1)
	if !ok || len(b.Members) != 2 || len(b.Held) != 1 || b.Steps != 3 {
		t.Fatalf("block %+v (%v); want 2 members, 1 held, 3 steps", b, ok)
	}
}

func TestAMemberAndAWaitMakeABlock(t *testing.T) {
	in := twoHosts(t)
	hold(in, proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	withWait(in, "sid-w", 2)
	rows, ix := Build(in)
	b, ok := ix.BlockOf(c1)
	if !ok || b.Waits != 1 || len(b.Members) != 1 {
		t.Fatalf("block %+v (%v); want 1 member and 1 wait", b, ok)
	}
	if a := rowNamed(t, rows, "", "chain-a"); a.Chain != "c1" {
		t.Fatalf("chain-a Chain %q; want c1, in the block", a.Chain)
	}
}

func TestTheStepIsTheFirstListedFreeMember(t *testing.T) {
	in := twoHosts(t)
	withMember(in, "chain-c", 111, "sid-c", 2)
	withBusy(t, in, "chain-b") // both work; the more used chain-b leads
	withUse(t, in, "desk", "chain-b", 5)
	_, ix := Build(in)
	if b, _ := ix.BlockOf(c1); b.Step != 2 || b.Steps != 3 {
		t.Fatalf("step %d of %d; want 2 of 3", b.Step, b.Steps)
	}
	withWait(in, "sid-w", 1)
	_, ix = Build(in)
	if b, _ := ix.BlockOf(c1); b.Step != 3 || b.Steps != 4 {
		t.Fatalf("with a wait ahead: step %d of %d; want 3 of 4", b.Step, b.Steps)
	}
}

func TestAHeldHeadKeepsTheHeadLine(t *testing.T) {
	in := twoHosts(t)
	hold(in, proto.Hold{Pane: "%9@mbx", Name: "stoker-s1"})
	rows, ix := Build(in)
	if h := rowNamed(t, rows, "", "stoker-s1"); h.Group != Held || h.Tag != "c1" {
		t.Fatalf("head %s Tag %q; want HELD tagged c1", GroupNames[h.Group], h.Tag)
	}
	if b, ok := ix.BlockOf(c1); !ok || len(b.Members) != 2 {
		t.Fatalf("block %+v (%v); want its two members", b, ok)
	}
}

func TestTheStepCountsAHeldMemberBefore(t *testing.T) {
	in := twoHosts(t)
	withMember(in, "chain-c", 111, "sid-c", 0) // team order c, a, b; the desk lists a first
	hold(in, proto.Hold{SessionID: "sid-c", Pane: "%111", Name: "chain-c"})
	_, ix := Build(in)
	if b, _ := ix.BlockOf(c1); b.Step != 2 || b.Steps != 3 {
		t.Fatalf("step %d of %d; want 2 of 3: the held chain-c is step 1", b.Step, b.Steps)
	}
}

func withPlace(t *testing.T, in Input, host, name string, p float64) {
	t.Helper()
	for i := range in.Hosts {
		for j, s := range in.Hosts[i].State.Sessions {
			if in.Hosts[i].Name == host && s.Name == name {
				in.Hosts[i].State.Sessions[j].Place = p
				return
			}
		}
	}
	t.Fatalf("no session %s on %s", name, host)
}

func TestAPlacedSessionLeadsItsGroup(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "desk", "notes", 5)
	withPlace(t, in, "desk", "cold", 1000)
	rows, _ := Build(in)
	if got := groupOrder(rows, Quiet); got[0] != "desk/cold" {
		t.Fatalf("QUIET = %v: placed cold must lead used notes", got)
	}
}

func TestPlacesOrderHigherFirst(t *testing.T) {
	in := twoHosts(t)
	withPlace(t, in, "desk", "notes", 1000)
	withPlace(t, in, "build-box", "notes", 2000)
	rows, _ := Build(in)
	if got := groupOrder(rows, Quiet); !slices.Equal(got[:2], []string{"build-box/notes", "desk/notes"}) {
		t.Fatalf("QUIET = %v: the higher place leads", got)
	}
}

func TestAPlacedSessionThatAsksStillGoesUp(t *testing.T) {
	in := twoHosts(t)
	withPlace(t, in, "desk", "cold", 1000)
	for i, s := range in.Hosts[0].State.Sessions {
		if s.Name == "cold" {
			in.Hosts[0].State.Sessions[i].Permits = true
		}
	}
	rows, _ := Build(in)
	if r := rowNamed(t, rows, "", "cold"); r.Group != Waits {
		t.Fatalf("placed cold that asks is in %s, want NEEDS YOU", GroupNames[r.Group])
	}
}

func TestAChainTakesItsHighestPlace(t *testing.T) {
	in := twoHosts(t)
	withUse(t, in, "desk", "pocket", 3)
	withPlace(t, in, "build-box", "chain-y", 1000)
	rows, _ := Build(in)
	got := groupOrder(rows, Working)
	if i, j := slices.Index(got, "build-box/chain-y"), slices.Index(got, "desk/pocket"); i < 0 || j < 0 || i > j {
		t.Fatalf("WORKING = %v: the placed chain must lead used pocket", got)
	}
}
