package service

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

func TestPhoneMachineUsesTheFullestDiskAndOmitsPaths(t *testing.T) {
	m := phoneMachine(sample.Machine{
		CPU: 35, Cores: []float64{20, 50}, Load: [3]float64{1.4},
		MemTotal: 16, MemAvail: 4,
		Disks: []sample.Disk{
			{Path: "/work", Total: 100, Used: 62, Avail: 38},
			{Path: "/", Total: 100, Used: 96, Avail: 4},
		},
	})
	if m == nil || m.Cores != 2 || m.Load != 1.4 || m.CPU != 35 || m.MemUsed != 12 || m.Disk == nil || *m.Disk != 96 {
		t.Fatalf("machine = %+v", m)
	}
	json, err := json.Marshal(m)
	if err != nil || bytes.Contains(json, []byte("/work")) {
		t.Fatalf("machine encoding = %s, %v", json, err)
	}
	if phoneMachine(sample.Machine{}) != nil {
		t.Fatal("an empty snapshot showed machine metrics")
	}
}

var phoneVectorOut = flag.String("phone-vector", "", "TestPhoneGoldenMatchesTheVector: write the phone vector to this file (it is testdata/phone/demo.json)")

const (
	deskListDir = "../../testdata/desklist"
	phoneVector = "../../testdata/phone/demo.json"
)

// twoHosts is the desk list's fixture: desk, the machine that builds the
// list, and build-box.
func twoHosts(t *testing.T) desklist.Input {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(deskListDir, "two-hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in desklist.Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// linksOf are host links that dial nothing: each says what a link would.
func linksOf(ls ...proto.HostLink) *HostLinks {
	l := &HostLinks{links: map[string]*hostLink{}}
	for _, k := range ls {
		l.order = append(l.order, k.Name)
		l.links[k.Name] = &hostLink{link: k}
	}
	return l
}

// deskOfTwoHosts is desk's service with the fixture's state, linked to
// build-box by link.
func deskOfTwoHosts(t *testing.T, links ...proto.HostLink) *Service {
	t.Helper()
	s := newTest(t, time.Hour)
	s.Host = "desk"
	s.mu.Lock()
	s.cur, s.have, s.links = twoHosts(t).Hosts[0].State.Doc, true, linksOf(links...)
	s.mu.Unlock()
	return s
}

func liveBuildBox(t *testing.T) proto.HostLink {
	st := twoHosts(t).Hosts[1].State
	return proto.HostLink{Name: "build-box", Status: linkLive, State: &st,
		Hello: &proto.Hello{Version: proto.Version, Host: "build-box", HostKeys: []string{"SHA256:YnVpbGQtYm94IGVkMjU1MTkgaG9zdCBrZXkgZmFrZQ"}, Host8: "b0c1d2e3"}}
}

// TestPhoneListIsTheConsoleOrder: the phone gets the console's rows, in
// its order, each named by its machine and its group.
func TestPhoneListIsTheConsoleOrder(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	st, ok := s.phoneStateFor(false, nil, "")
	if !ok {
		t.Fatal("no phone state")
	}
	want, err := os.ReadFile(filepath.Join(deskListDir, "two-hosts.golden"))
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		Host  string `json:"host"`
		Name  string `json:"name"`
		Group string `json:"group"`
	}
	var got []byte
	for _, p := range st.Sessions {
		host := p.Host
		if host == "desk" {
			host = "" // the golden names the machine that builds the list ""
		}
		line, _ := json.Marshal(row{host, p.Name, p.Group})
		got = append(append(got, line...), '\n')
	}
	if string(got) != string(want) {
		t.Fatalf("the phone lists\n%s\nwant the console's\n%s", got, want)
	}
	for _, p := range st.Sessions {
		switch {
		case p.Host == "build-box" && p.Name == "question" && !p.Asks:
			t.Errorf("build-box's question asks nothing: %+v", p)
		case p.Host == "desk" && p.Name == "docs" && p.Asks:
			t.Errorf("a queue wait is no ask: %+v", p)
		case p.Host == "build-box" && p.Name == "stoker" && (!p.Headless || p.Pane != ""):
			t.Errorf("build-box's headless head: %+v", p)
		case p.Name != "stoker" && p.Headless:
			t.Errorf("a head with an agent is not headless: %+v", p)
		}
	}
}

// TestPhoneListCarriesTheSnoozeEnd: a snoozed hold's end reaches the phone.
func TestPhoneListCarriesTheSnoozeEnd(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	until := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s.mu.Lock()
	s.cur.Holds = slices.Clone(s.cur.Holds)
	s.cur.Holds[0].Until = until
	s.mu.Unlock()
	st, _ := s.phoneStateFor(false, nil, "")
	i := slices.IndexFunc(st.Sessions, func(p proto.PhoneSession) bool { return p.Name == "parked" })
	if i < 0 || !st.Sessions[i].HeldUntil.Equal(until) || st.Sessions[i].Group != "HELD" {
		t.Fatalf("parked: %+v", st.Sessions)
	}
}

// TestPhoneHostsNameReachability: every machine is named, this one first;
// one the desk cannot reach says so, and its rows are left out, even the
// last ones it sent.
func TestPhoneHostsNameReachability(t *testing.T) {
	lost := liveBuildBox(t)
	lost.Status, lost.Why, lost.Lost, lost.Redialing = linkReaching, "connection refused", true, true
	blocked := proto.HostLink{Name: "lab", Status: linkBlocked, Why: "host key changed: check it on desk", Lost: true}
	s := deskOfTwoHosts(t, lost, blocked)
	st, _ := s.phoneStateFor(false, nil, "")
	var got []string
	for _, h := range st.Hosts {
		got = append(got, h.Name+"|"+map[bool]string{true: "reachable", false: "not"}[h.Reachable]+"|"+h.Why)
	}
	want := []string{
		"desk|reachable|",
		"build-box|not|not reachable — desk tries again",
		"lab|not|host key changed: check it on desk",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("hosts %q, want %q", got, want)
	}
	for _, p := range st.Sessions {
		if p.Host != "desk" {
			t.Errorf("a row of a machine the desk cannot reach: %+v", p)
		}
	}
	if len(st.Sessions) == 0 {
		t.Fatal("desk's own rows are gone too")
	}
}

// TestHelloSaysList: the service's hello tells a phone it sends the
// desk's own list.
func TestHelloSaysList(t *testing.T) {
	s := newTest(t, time.Hour)
	s.Host, s.HostKeyFiles = "desk", func() []string { return nil }
	ctx := run(t, s)
	if _, h := connectPhone(t, ctx, s); !h.List {
		t.Fatalf("hello %+v", h)
	}
}

// TestPhoneHostsCarryTheRemoteHostKeys: each machine carries its own SSH
// host keys and push id, so a phone also paired to it directly shows it
// once: this machine's from its own key files, a remote's from its live
// link's hello, as far as ssh knows them (HostLinks.trust).
func TestPhoneHostsCarryTheRemoteHostKeys(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "ssh_host_ed25519_key.pub")
	if err := os.WriteFile(key, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl root@desk\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, time.Hour)
	s.Host = "desk"
	s.HostKeyFiles = func() []string { return []string{key} }
	buildBox := liveBuildBox(t)
	s.links = linksOf(buildBox)
	ctx := run(t, s)
	c, h := connectPhone(t, ctx, s)
	var st proto.PhoneState
	if err := json.Unmarshal(next(t, c, proto.KindSnapshot).Body, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Hosts) != 2 {
		t.Fatalf("hosts %+v", st.Hosts)
	}
	if own := st.Hosts[0]; own.Name != "desk" || !slices.Equal(own.HostKeys, h.HostKeys) || own.Host8 != host8Of(t, key) || len(own.HostKeys) != 1 {
		t.Errorf("this machine %+v, hello %+v", own, h)
	}
	if bb := st.Hosts[1]; bb.Name != "build-box" || !slices.Equal(bb.HostKeys, buildBox.Hello.HostKeys) || bb.Host8 != buildBox.Hello.Host8 {
		t.Errorf("build-box %+v", bb)
	}
}

// TestPhoneGoldenMatchesTheVector pins what Pocket reads: the desk list's
// fixture through the phone list, as one desk's state. Write it with
// -phone-vector testdata/phone/demo.json when the change is meant.
func TestPhoneGoldenMatchesTheVector(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	st, ok := s.phoneStateFor(false, []string{"SHA256:ZGVzayBlZDI1NTE5IGhvc3Qga2V5IGZha2UgZm9yIGRlbW8"}, "d0e1f2a3")
	if !ok {
		t.Fatal("no phone state")
	}
	got, err := json.MarshalIndent([]proto.PhoneState{st}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *phoneVectorOut != "" {
		if err := os.WriteFile(*phoneVectorOut, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(phoneVector)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("phone state differs from %s; write it with -phone-vector if the change is meant:\n%s", phoneVector, got)
	}
	if !strings.Contains(string(got), `"group": "NEEDS YOU"`) {
		t.Errorf("the vector names no group")
	}
}

// TestPhoneRowsCarryTheIslandsDots: each row names its island dot, so the
// phone draws its loading dots as the island does, and computes none.
// The letters are TestIslandDotsFollowTheList's, for the same fixture.
func TestPhoneRowsCarryTheIslandsDots(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	st, ok := s.phoneStateFor(false, nil, "")
	if !ok {
		t.Fatal("no phone state")
	}
	var got strings.Builder
	for _, p := range st.Sessions {
		got.WriteString(p.Dot)
	}
	if got.String() != "wwbidwdbibibbiiii" {
		t.Fatalf("the rows' dots are %q, want the island's", got.String())
	}
}

// TestPhoneListSinksAHeldChainMember: a held member of a chain that needs
// you is sent in HELD, after every other row (#683).
func TestPhoneListSinksAHeldChainMember(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	s.mu.Lock()
	s.cur.Holds = append(slices.Clone(s.cur.Holds), proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	s.mu.Unlock()
	st, _ := s.phoneStateFor(false, nil, "")
	i := slices.IndexFunc(st.Sessions, func(p proto.PhoneSession) bool { return p.Name == "chain-b" })
	if i < 0 || st.Sessions[i].Group != "HELD" {
		t.Fatalf("chain-b: %+v", st.Sessions)
	}
	for _, p := range st.Sessions[i:] {
		if p.Group != "HELD" {
			t.Fatalf("%s in %s after the held chain-b", p.Name, p.Group)
		}
	}
}

func phoneRow(t *testing.T, st proto.PhoneState, name string) proto.PhoneSession {
	t.Helper()
	i := slices.IndexFunc(st.Sessions, func(p proto.PhoneSession) bool { return p.Name == name && p.Host == "desk" })
	if i < 0 {
		t.Fatalf("no row %s in %+v", name, st.Sessions)
	}
	return st.Sessions[i]
}

func chainOn(st proto.PhoneState, host, id string) (proto.PhoneChain, bool) {
	i := slices.IndexFunc(st.Chains, func(c proto.PhoneChain) bool { return c.Host == host && c.ID == id })
	if i < 0 {
		return proto.PhoneChain{}, false
	}
	return st.Chains[i], true
}

// TestPhoneListSendsTheBlockAndItsStep: two free members of chain c1 are a
// block; both rows name it and the chain carries its step.
func TestPhoneListSendsTheBlockAndItsStep(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	st, _ := s.phoneStateFor(false, nil, "")
	for _, name := range []string{"chain-a", "chain-b"} {
		if p := phoneRow(t, st, name); p.ChainID != "c1" || !p.InBlock {
			t.Errorf("%s: chain_id %q in_block %v, want c1 in a block", name, p.ChainID, p.InBlock)
		}
	}
	c, ok := chainOn(st, "desk", "c1")
	if !ok {
		t.Fatalf("no chain c1 on desk in %+v", st.Chains)
	}
	if c.Step < 1 || c.Steps < 2 || c.Step > c.Steps || c.Count != 2 {
		t.Errorf("c1: %+v, want step 1..steps of 2 or more, count 2", c)
	}
}

// TestPhoneListTagsTheHeldAndTheLoneMember: with one of two members held,
// c1 is no block: no chain is sent and both rows carry only its tag.
func TestPhoneListTagsTheHeldAndTheLoneMember(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	s.mu.Lock()
	s.cur.Holds = append(slices.Clone(s.cur.Holds), proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	s.mu.Unlock()
	st, _ := s.phoneStateFor(false, nil, "")
	if c, ok := chainOn(st, "desk", "c1"); ok {
		t.Errorf("c1 sent as a block: %+v", c)
	}
	for _, name := range []string{"chain-a", "chain-b"} {
		if p := phoneRow(t, st, name); p.ChainID != "c1" || p.InBlock {
			t.Errorf("%s: chain_id %q in_block %v, want a c1 tag", name, p.ChainID, p.InBlock)
		}
	}
	if g := phoneRow(t, st, "chain-b").Group; g != "HELD" {
		t.Errorf("chain-b in %s, want HELD", g)
	}
}

// TestPhoneListKeepsTheOldChainName: old apps and the island still read
// the chain's name on its members.
func TestPhoneListKeepsTheOldChainName(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	st, _ := s.phoneStateFor(false, nil, "")
	if p := phoneRow(t, st, "chain-a"); p.Chain != "chain-a" {
		t.Errorf("chain-a's chain name is %q, want chain-a", p.Chain)
	}
}

// TestPhoneListDrawsTheSettledOrder: the phone gets its rows in the order
// the settle draws, not the desk's fresh one.
func TestPhoneListDrawsTheSettledOrder(t *testing.T) {
	d := twoHosts(t).Hosts[0].State.Doc
	fresh := phoneList(proto.PhoneHost{Name: "desk"}, d, nil)
	reversed := phoneListSettled(proto.PhoneHost{Name: "desk"}, d, nil, func(rows []desklist.Row) []desklist.Row {
		out := slices.Clone(rows)
		slices.Reverse(out)
		return out
	})
	if len(fresh.Sessions) < 2 || reversed.Sessions[0].ID != fresh.Sessions[len(fresh.Sessions)-1].ID {
		t.Fatalf("settled order not drawn: first %q, want %q", reversed.Sessions[0].Name, fresh.Sessions[len(fresh.Sessions)-1].Name)
	}
}

// TestPhoneListCarriesThePlace: a placed session tells the phone its
// place, so a drag can set the next one between its neighbours.
func TestPhoneListCarriesThePlace(t *testing.T) {
	d := twoHosts(t).Hosts[0].State.Doc
	for i, s := range d.Sessions {
		if s.Name == "cold" {
			d.Sessions[i].Place = 2500
		}
	}
	st := phoneList(proto.PhoneHost{Name: "desk"}, d, nil)
	if p := phoneRow(t, st, "cold"); p.Place != 2500 {
		t.Fatalf("cold's place is %v, want 2500", p.Place)
	}
}
