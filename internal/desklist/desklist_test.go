package desklist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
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
	if got["chain-b"] != "HELD" || got["chain-a"] != "NEEDS YOU" {
		t.Fatalf("chain-b %q, chain-a %q; want HELD and NEEDS YOU", got["chain-b"], got["chain-a"])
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
