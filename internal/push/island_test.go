package push

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// twoHosts is the desk list's fixture: desk, the machine that builds the
// list, and build-box.
func twoHosts(t *testing.T) desklist.Input {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/desklist/two-hosts.json")
	if err != nil {
		t.Fatal(err)
	}
	var in desklist.Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// answered is st with nothing that waits: no queue, no menu, no ask, and
// the sessions that waited gone.
func answered(st proto.State) proto.State {
	st.Queue = nil
	st.Sessions = slices.DeleteFunc(slices.Clone(st.Sessions), func(s sample.Session) bool {
		return s.Permits || s.Asks || s.Ask != nil || s.Name == "docs" || s.Name == "migrate" || s.Name == "chain-a" || s.Name == "chain-b"
	})
	return st
}

func TestIslandTopIsTheFirstWaitingRowOfEveryMachine(t *testing.T) {
	in := twoHosts(t)
	desk, box := in.Hosts[0].State, in.Hosts[1]
	n := openNumbers(t, t.TempDir())

	got := Island(desk.Doc, []desklist.HostState{box}, named, fp, n, t0)
	if got.Top == nil || got.Top.Host != "" || !got.Top.Asks || got.Top.State != "waits" || got.Top.N != n.Session("sid-api-fix") {
		t.Fatalf("top = %+v, want desk's api-fix, which asks", got.Top)
	}
	// api-fix, stoker-s1, migrate and docs on desk, question on build-box:
	// chain-a works and chain-b is cold, listed under NEEDS YOU only
	// with their chain.
	if got.Need != 5 {
		t.Fatalf("need = %d, want the 5 rows of both machines that wait themselves", got.Need)
	}
	// The lock screen's rows in the list's order, each on its machine; a
	// row with no session id has no number to name it by.
	if len(got.Needs) != 2 || got.Needs[0].Host != "" || got.Needs[0].N != n.Session("sid-api-fix") || got.Needs[0].Kind != "command" ||
		got.Needs[1].Host != "build-box" || got.Needs[1].N != n.Session("sid-question") {
		t.Fatalf("needs = %+v", got.Needs)
	}

	// Desk's own waits answered: the next row that waits is build-box's.
	got = Island(answered(desk).Doc, []desklist.HostState{box}, named, fp, n, t0)
	if got.Top == nil || got.Top.Host != "build-box" || !got.Top.Asks || got.Top.State != "waits" ||
		got.Top.N != n.Session("sid-question") || got.Top.ID != idOfRow(t, in, "build-box", "question") {
		t.Fatalf("top = %+v, want build-box's question", got.Top)
	}
	if got.Need != 1 || got.Wait != 1 || len(got.Needs) != 1 || got.Needs[0].Host != "build-box" || got.Needs[0].Kind != "question" {
		t.Fatalf("need %d wait %d needs %+v", got.Need, got.Wait, got.Needs)
	}
}

// idOfRow is the phone id of host's session called name in the fixture.
func idOfRow(t *testing.T, in desklist.Input, host, name string) string {
	t.Helper()
	for _, h := range in.Hosts {
		for _, s := range h.State.Sessions {
			if h.Name == host && s.Name == name {
				return sample.PhoneID(s)
			}
		}
	}
	t.Fatalf("no %s on %s", name, host)
	return ""
}

func TestIslandQuietWithNothingWaiting(t *testing.T) {
	in := twoHosts(t)
	desk, box := answered(in.Hosts[0].State), in.Hosts[1]
	box.State = answered(box.State)
	n := openNumbers(t, t.TempDir())
	got := Island(desk.Doc, []desklist.HostState{box}, named, fp, n, t0)
	if got.Need != 0 || got.Wait != 0 || len(got.Needs) != 0 {
		t.Fatalf("need %d wait %d needs %+v, want none", got.Need, got.Wait, got.Needs)
	}
	// The first WORKING row leads, on its machine: build-box's api-fix.
	if got.Top == nil || got.Top.State != "burns" || got.Top.Host != "build-box" || got.Top.Asks ||
		got.Top.ID != idOfRow(t, in, "build-box", "api-fix") {
		t.Fatalf("top = %+v, want build-box's api-fix burning", got.Top)
	}
}

// TestIslandLeavesAMachineItCannotReachOut: only the machines handed in
// count; a machine the desk does not reach now hands in none of its rows.
func TestIslandLeavesAMachineItCannotReachOut(t *testing.T) {
	in := twoHosts(t)
	n := openNumbers(t, t.TempDir())
	got := Island(answered(in.Hosts[0].State).Doc, nil, named, fp, n, t0)
	if got.Need != 0 || got.Top != nil && got.Top.Host != "" {
		t.Fatalf("need %d top %+v: build-box was not handed in", got.Need, got.Top)
	}
}

// TestIslandWaitIsAQueueWaitOrAnAsk: a queue wait by its pane counts in
// wait and leads, as the desk's list has it.
func TestIslandWaitIsAQueueWaitOrAnAsk(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	d := doc([]sample.Session{sess("burn", true, t0), sess("wait", false, t0)},
		[]queue.Item{{SessionID: "wait", Pane: "%wait", State: queue.StateQuestion, Since: t0}})
	got := Island(d, nil, named, fp, n, t0.Add(time.Minute))
	if got.Top == nil || got.Top.N != n.Session("wait") || got.Top.State != "waits" || got.Top.Asks ||
		got.Wait != 1 || !got.WaitAt.Equal(t0) || got.Burn != 1 || got.Need != 1 {
		t.Fatalf("got %+v top %+v", got, got.Top)
	}
}

// TestIslandDotsFollowTheList: one dot per row of every machine, in the
// desk's order, each by its own state.
func TestIslandDotsFollowTheList(t *testing.T) {
	in := twoHosts(t)
	n := openNumbers(t, t.TempDir())
	got := Island(in.Hosts[0].State.Doc, []desklist.HostState{in.Hosts[1]}, named, fp, n, t0)
	rows, _ := desklist.Build(desklist.Input{Hosts: []desklist.HostState{{State: in.Hosts[0].State}, in.Hosts[1]}})
	held := 0
	for _, r := range rows {
		if r.Group == desklist.Held {
			held++
		}
	}
	if held == 0 || len(got.Dots) != len(rows)-held || got.More != 0 {
		t.Fatalf("dots %q more %d, want one per row of the %d not held (%d held)", got.Dots, got.More, len(rows), held)
	}
	// api-fix and stoker-s1 ask; chain-a works and chain-b is cold under
	// NEEDS YOU with their chain; migrate finished its turn; then
	// build-box's question, …; the parked one shows only in HELD.
	if got.Dots != "wwbidwdbibibbiii" {
		t.Fatalf("dots = %q", got.Dots)
	}
	if !got.Back.IsZero() {
		t.Fatalf("back = %v, want none: no limit stopped a session", got.Back)
	}
	got = Island(in.Hosts[0].State.Doc, nil, named, fp, n, t0)
	if len(got.Dots) >= len(rows) {
		t.Fatalf("dots %q: build-box was not handed in", got.Dots)
	}
}

// TestIslandDotsFillByRank (#621, #701): past the cap the slots go to the
// waits, then the works, then done and out, then idle, each kept in the
// desk's order. Swift's testTheSlotsGoByRank pins the same input.
func TestIslandDotsFillByRank(t *testing.T) {
	desk := "wiidbiwdibbiiwidbbbi" + strings.Repeat("i", 60)
	dots, more := capDots([]byte(desk))
	if strings.Count(dots, "w") != 3 || strings.Count(dots, "b") != 6 || strings.Count(dots, "d") != 3 {
		t.Fatalf("dots %q: want every w, b and d kept", dots)
	}
	if len(dots) != MaxDots || more != len(desk)-MaxDots {
		t.Fatalf("dots %d more %d", len(dots), more)
	}
	if !strings.HasPrefix(dots, "wiidbiwdibbiiwidbbbi") {
		t.Fatalf("dots %q: the desk's order is lost", dots)
	}
	small := capDotsTo([]byte("wiidbiwdibbiiwidbbbi"), 10)
	if small != "wdbwbbwbbb" {
		t.Fatalf("ten slots: %q, want 3 w, 6 b, 1 d in the desk's order", small)
	}
}

// TestIslandDotsKeepEveryWaitPastTheCap: past MaxDots the dots keep their
// order, every wait among them, and More counts the rest.
func TestIslandDotsKeepEveryWaitPastTheCap(t *testing.T) {
	dots, more := capDots([]byte(strings.Repeat("b", 68) + "iwdw"))
	if len(dots) != 66 || more != 6 || strings.Count(dots, "w") != 2 || !strings.HasSuffix(dots, "ww") {
		t.Fatalf("dots %q more %d", dots, more)
	}
	if d, m := capDots([]byte("wbi")); d != "wbi" || m != 0 {
		t.Fatalf("dots %q more %d", d, m)
	}
	n := openNumbers(t, t.TempDir())
	var ss []sample.Session
	for i := range 72 {
		ss = append(ss, sess(fmt.Sprintf("s%02d", i), true, t0.Add(time.Duration(i)*time.Minute)))
	}
	got := Island(doc(ss, nil), nil, named, fp, n, t0)
	if got.Dots != strings.Repeat("b", 66) || got.More != 6 || got.Burn != 72 {
		t.Fatalf("dots %q more %d burn %d", got.Dots, got.More, got.Burn)
	}
}

// TestIslandBackIsTheFirstSessionALimitFrees: the stopped sessions' dots
// are out, and Back is the earliest of their returns.
func TestIslandBackIsTheFirstSessionALimitFrees(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	a, b := sess("a", false, t0), sess("b", false, t0)
	a.Out, b.Out = t0.Add(2*time.Hour), t0.Add(time.Hour)
	got := Island(doc([]sample.Session{a, b}, nil), nil, named, fp, n, t0)
	if got.Dots != "oo" || !got.Back.Equal(t0.Add(time.Hour)) {
		t.Fatalf("dots %q back %v", got.Dots, got.Back)
	}
}

// TestTheIslandsLiveActivityStaysWellUnder4KB: the largest island a desk
// sends, as the push-to-start body APNs takes, leaves room under 4 KB.
func TestTheIslandsLiveActivityStaysWellUnder4KB(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	var as []limits.Account
	for i := range 56 {
		a := acct(fmt.Sprintf("acct-%d", i), 99, 99, t0, &limits.Outlook{Out: t0.Add(time.Hour)})
		a.Windows = append(a.Windows, limits.Window{UsedPct: 88, Minutes: 30 * 24 * 60, ResetsAt: t0.Add(20 * 24 * time.Hour)})
		as = append(as, a)
	}
	var ss []sample.Session
	var q []queue.Item
	for i := range 80 {
		s := sess(fmt.Sprintf("session-%02d", i), false, t0)
		s.Progress = &sample.Progress{Pct: 95}
		ss = append(ss, s)
		q = append(q, queue.Item{SessionID: s.SessionID, Pane: s.Pane, State: queue.StatePermission, Since: t0.Add(time.Duration(i) * time.Second)})
	}
	desk := doc(ss, q, as...)
	host := strings.Repeat("h", 63) // a long machine name
	box := desklist.HostState{Name: host, State: proto.State{Doc: doc(ss, q)}}
	cs := Island(desk, []desklist.HostState{box}, named, fp, n, t0)
	for i := range cs.Needs {
		cs.Needs[i].Host = host
	}
	cs.Top.Host, cs.Top.Out, cs.Back = host, t0, t0
	if len(cs.Dots) != 66 || cs.More == 0 || len(cs.Needs) != MaxNeeds || len(cs.Accounts) <= 4 || len(cs.Accounts)+cs.MoreAccounts != len(as) || cs.MoreAccounts == 0 {
		t.Fatalf("not the largest: dots %d more %d needs %d accounts %d", len(cs.Dots), cs.More, len(cs.Needs), len(cs.Accounts))
	}
	b, _ := json.Marshal(liveBody{APS: liveAPS{Timestamp: t0.Unix(), Event: "start", State: cs,
		AttributesType: "IslandAttributes", Attributes: &islandAttributes{Host: cs.Host},
		Channel: strings.Repeat("c", 64), Alert: &startAlert{Title: "matchblox", Body: "matchblox"}, StaleDate: t0.Unix()}})
	if len(b) > 4096 {
		t.Fatalf("%d bytes: too near the 4 KB of a Live Activity", len(b))
	}
}

// TestADotThatChangesUpdatesTheIslandAtOnce: a session that stops for a
// limit, finishes or goes idle moves a dot but no count.
func TestADotThatChangesUpdatesTheIslandAtOnce(t *testing.T) {
	l := ContentState{Dots: "wbi"}
	for _, cs := range []ContentState{{Dots: "wbo"}, {Dots: "wbi", More: 1}, {Dots: "wbi", Back: t0}} {
		if !changed(&l, cs) {
			t.Errorf("%+v did not change from %+v", cs, l)
		}
	}
	if changed(&l, ContentState{Dots: "wbi"}) {
		t.Error("the same dots changed")
	}
	if !began(&l, ContentState{Dots: "wbb", Burn: 1}) {
		t.Error("a dot that began to burn is not low")
	}
}

// named tags a machine by its name, so a test reads which machine a row is on.
func named(name string) string { return name }

// TestIslandLeavesAHeldSessionOut: a held session shows only in HELD: no
// dot, no count, no top, no lock-screen row, even with a review that waits
// or as the only session (owner, 2026-12-09).
func TestIslandLeavesAHeldSessionOut(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	d := reviewDoc("aaa", "waits")
	d.Queue = []queue.Item{{SessionID: "ux", State: queue.StateQuestion, Since: t0}}
	d.Holds = []holds.Hold{{SessionID: "ux", By: holds.ByYou}}
	got := Island(d, nil, named, fp, n, t0)
	if got.Need != 0 || got.Wait != 0 || len(got.Needs) != 0 || got.Top != nil || got.Dots != "" {
		t.Fatalf("need %d wait %d needs %+v top %+v dots %q, want none", got.Need, got.Wait, got.Needs, got.Top, got.Dots)
	}
}

// TestShipRowsWaitForNobody: work that is ready to merge asks nothing. It
// has the dot of a finished turn, counts in no wait, and leads the island
// only when no session works; one that failed needs the person.
func TestShipRowsWaitForNobody(t *testing.T) {
	in := func(spot string, more ...sample.Session) ContentState {
		x := sample.Session{Name: "kindle-web", SessionID: "s1", PID: 5_000_001, Status: "idle", Idle: time.Minute, Ship: &sample.ShipSpot{State: spot, Number: 214, Can: true}}
		doc := state.Doc{}
		doc.Sessions = append([]sample.Session{x}, more...)
		return Island(doc, nil, named, fp, openNumbers(t, t.TempDir()), t0)
	}
	if cs := in("in"); cs.Wait != 0 || cs.Need != 0 || cs.Dots != "d" || cs.Top == nil || cs.Top.State != "done" {
		t.Errorf("ready: wait %d, need %d, dots %q, top %+v", cs.Wait, cs.Need, cs.Dots, cs.Top)
	}
	if cs := in("failed"); cs.Need != 1 {
		t.Errorf("failed: need %d", cs.Need)
	}
	works := sample.Session{Name: "hearth-api", SessionID: "s2", PID: 5_000_002, Status: "busy", Busy: true}
	if cs := in("in", works); cs.Top == nil || cs.Top.State != "burns" || cs.Burn != 1 {
		t.Errorf("beside one that works: top %+v, burn %d", cs.Top, cs.Burn)
	}
}
