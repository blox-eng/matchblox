package place

import (
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func TestASetPlaceIsPublished(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Set("sid-a", 2500, t0)
	if got := s.Published([]string{"sid-a", "sid-b"}); !slices.Equal(got, []float64{2500, 0}) {
		t.Fatalf("published %v, want [2500 0]", got)
	}
}

func TestAPlaceSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	s.Set("sid-a", 1000, t0)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Published([]string{"sid-a"}); got[0] != 1000 {
		t.Fatalf("after a restart sid-a is at %v, want 1000", got[0])
	}
}

func TestAGoneSessionIsForgotten(t *testing.T) {
	s, _ := Open("")
	s.Set("sid-a", 1000, t0)
	s.Set("sid-b", 2000, t0)
	s.Prune([]string{"sid-b"}, t0.Add(Forget+time.Minute))
	if got := s.Published([]string{"sid-a", "sid-b"}); !slices.Equal(got, []float64{0, 2000}) {
		t.Fatalf("published %v, want sid-a forgotten: [0 2000]", got)
	}
}
