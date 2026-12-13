package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/place"
	"github.com/blox-eng/matchblox/internal/proto"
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
