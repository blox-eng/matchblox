package service

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
)

// TestIslandMachinesAreTheLiveOnes: the island reads the machines the desk
// reaches now; one it dials again, or one that refused it, hands in nothing,
// not even the last state it sent.
func TestIslandMachinesAreTheLiveOnes(t *testing.T) {
	live := liveBuildBox(t)
	if got := deskOfTwoHosts(t, live).IslandMachines(); len(got) != 1 || got[0].Name != "build-box" || len(got[0].State.Sessions) == 0 {
		t.Fatalf("machines %+v, want build-box's state", got)
	}
	for _, status := range []string{linkReaching, linkBlocked} {
		stale := live
		stale.Status = status
		if got := deskOfTwoHosts(t, stale).IslandMachines(); len(got) != 0 {
			t.Errorf("%s: machines %+v, want none", status, got)
		}
	}
	linking := live
	linking.State = nil
	if got := deskOfTwoHosts(t, linking, proto.HostLink{Name: "other", Status: linkLive}).IslandMachines(); len(got) != 0 {
		t.Errorf("a live link with no state yet: machines %+v, want none", got)
	}
}

// TestNamesNameTheSessionsOfEveryLiveMachine: the island leads with a
// build-box session by its number, so the phone learns its name too.
func TestNamesNameTheSessionsOfEveryLiveMachine(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	n, err := push.OpenNumbers(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.PushNumbers = n
	got := s.names().Names.Sessions
	if got[n.Session("sid-question")] != "question" || got[n.Session("sid-api-fix")] != "api-fix" {
		t.Fatalf("names %v, want build-box's question and desk's api-fix", got)
	}
}

// TestNamesMapEachMachineTagToItsName: the island and a buzz name
// build-box by its tag; the names a phone gets when it registers map the
// tag back, so the lock screen can say build-box.
func TestNamesMapEachMachineTagToItsName(t *testing.T) {
	s := deskOfTwoHosts(t, liveBuildBox(t))
	n, err := push.OpenNumbers(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.PushNumbers = n
	s.Push = push.NewSender(&pushRelay{}, pushPhones{}, n, t.TempDir(), pushFP, time.Now)
	t.Cleanup(s.Push.Close)
	got := s.names().Names.Machines
	if tag := s.Push.Tag("build-box"); len(got) != 1 || got[tag] != "build-box" {
		t.Fatalf("machines %v, want build-box by its tag %q", got, tag)
	}
}
