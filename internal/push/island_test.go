package push

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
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

	got := Island(desk.Doc, []desklist.HostState{box}, fp, n, t0)
	if got.Top == nil || got.Top.Host != "" || !got.Top.Asks || got.Top.State != "waits" || got.Top.N != n.Session("sid-api-fix") {
		t.Fatalf("top = %+v, want desk's api-fix, which asks", got.Top)
	}
	// api-fix, stoker-s1, migrate and docs on desk, question on build-box:
	// chain-a works and chain-b is cold, listed under WAITS FOR YOU only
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
	got = Island(answered(desk).Doc, []desklist.HostState{box}, fp, n, t0)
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
	got := Island(desk.Doc, []desklist.HostState{box}, fp, n, t0)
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
	got := Island(answered(in.Hosts[0].State).Doc, nil, fp, n, t0)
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
	got := Island(d, nil, fp, n, t0.Add(time.Minute))
	if got.Top == nil || got.Top.N != n.Session("wait") || got.Top.State != "waits" || got.Top.Asks ||
		got.Wait != 1 || !got.WaitAt.Equal(t0) || got.Burn != 1 || got.Need != 1 {
		t.Fatalf("got %+v top %+v", got, got.Top)
	}
}
