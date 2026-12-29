package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/place"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// placeTest is a service that keeps places in memory, with sessions one
// and two listed in %1 and %2.
func placeTest(t *testing.T) *Service {
	t.Helper()
	s := newTest(t, time.Hour)
	st, err := place.Open("")
	if err != nil {
		t.Fatal(err)
	}
	s.Place = st
	s.Mux = &muxtest.Fake{}
	publishSessions(s, nil, numbered("1", 11), numbered("2", 12))
	return s
}

func placeOf(s *Service, pane string) float64 {
	x, _ := s.sessionAt(pane)
	return x.Place
}

func TestAPlaceActSetsThePlace(t *testing.T) {
	s := placeTest(t)
	if res := s.act(context.Background(), proto.Act{RecID: proto.PlacePrefix + "%1", Text: "2500", Console: true}); res.Err != "" {
		t.Fatalf("place refused: %s", res.Err)
	}
	if got := placeOf(s, "%1"); got != 2500 {
		t.Fatalf("%%1 is at %v, want 2500 at once", got)
	}
	publishSessions(s, nil, numbered("1", 11), numbered("2", 12))
	if got := placeOf(s, "%1"); got != 2500 {
		t.Fatalf("%%1 is at %v after the next sample, want 2500", got)
	}
	if got := placeOf(s, "%2"); got != 0 {
		t.Fatalf("%%2 is at %v, want no place", got)
	}
}

func TestAPlaceActWithNoNumberIsRefused(t *testing.T) {
	s := placeTest(t)
	for _, text := range []string{"abc", "", "-5", "0", "NaN", "+Inf"} {
		res := s.act(context.Background(), proto.Act{RecID: proto.PlacePrefix + "%1", Text: text, Console: true})
		if !strings.Contains(res.Err, "a number above 0") {
			t.Errorf("place %q: %q, want a refusal that names the fix", text, res.Err)
		}
	}
}

func TestAPlaceActIsThePersonsOwn(t *testing.T) {
	if !yours(proto.PlacePrefix + "%1") {
		t.Fatal("a place act must be the person's own, as park is")
	}
}

// TestAPhonePlacesASession: a drag in Pocket or the Mac app comes as a
// paired phone's act on a listed session, through the phone's gate.
func TestAPhonePlacesASession(t *testing.T) {
	s := placeTest(t)
	x, _ := s.sessionAt("%1")
	st, _ := s.phoneStateFor(phoneReads{}, nil, "")
	s.noteListed(st) // the phone was sent the list, as its stream does
	res, ok := s.phoneListedAct(context.Background(), "phone-1", proto.Act{RecID: proto.PlacePrefix + "%1", Text: "2500", ID: sample.PhoneID(x)})
	if !ok || res.Err != "" {
		t.Fatalf("the phone's place: listed %v, %q", ok, res.Err)
	}
	if got := placeOf(s, "%1"); got != 2500 {
		t.Fatalf("%%1 is at %v, want 2500", got)
	}
}

// TestAPhonePlaceOnAnotherHostIsAListedAct: the desk passes a place for a
// session of another machine on, as it does a hold.
func TestAPhonePlaceOnAnotherHostIsAListedAct(t *testing.T) {
	if prefix, pane := phonePaneAct(proto.PlacePrefix+"%3", true); prefix != proto.PlacePrefix || pane != "%3" || !rowAct(prefix) {
		t.Fatalf("a relayed place is %q on %q, row act %v; want a listed row act", prefix, pane, rowAct(prefix))
	}
}

// TestAPlaceLeavesASentDocAsItWas: a doc a console marshals outside the
// lock shares its sessions with s.cur; a drop must not write into it.
func TestAPlaceLeavesASentDocAsItWas(t *testing.T) {
	s := placeTest(t)
	s.mu.Lock()
	sent := s.cur.Sessions
	s.mu.Unlock()
	if res := s.act(context.Background(), proto.Act{RecID: proto.PlacePrefix + "%1", Text: "2500", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	for _, x := range sent {
		if x.Place != 0 {
			t.Fatalf("the sent doc's %s changed to place %v", x.Pane, x.Place)
		}
	}
}
