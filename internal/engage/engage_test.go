package engage

import (
	"bytes"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

func mem(t *testing.T) *Store {
	t.Helper()
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUseAllDayBeatsOneTouchNow(t *testing.T) {
	s := mem(t)
	end := t0.Add(8 * time.Hour)
	for at := t0; at.Before(end); at = at.Add(time.Minute) {
		s.Active("a", at)
	}
	s.Add("b", Send, end)
	if a, b := s.Score("a", end), s.Score("b", end); a <= b {
		t.Fatalf("a day of use scores %v, one send now %v: the day must win", a, b)
	}
}

func TestScoreHalvesInTwoHours(t *testing.T) {
	s := mem(t)
	s.Add("a", 4, t0)
	if got := s.Score("a", t0.Add(HalfLife)); math.Abs(got-2) > 1e-9 {
		t.Fatalf("score after one half-life = %v, want 2", got)
	}
}

func TestActiveCountsOncePerMinute(t *testing.T) {
	s := mem(t)
	for i := range 3 {
		s.Active("a", t0.Add(time.Duration(i)*10*time.Second))
	}
	if got := s.Score("a", t0.Add(30*time.Second)); math.Abs(got-Minute) > 0.01 {
		t.Fatalf("three samples in one minute scored %v, want %v", got, Minute)
	}
}

func TestSaveAndOpenKeepScores(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Add("a", Send, t0)
	if err := s.Save(time.Time{}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := again.Score("a", t0.Add(time.Hour)), s.Score("a", t0.Add(time.Hour)); math.Abs(got-want) > 1e-9 {
		t.Fatalf("score after reopen = %v, want %v", got, want)
	}
}

func TestSaveWaitsAMinute(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Add("a", Send, t0)
	if err := s.Save(t0); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engage.v1.json")
	first, _ := os.ReadFile(path)
	s.Add("b", Send, t0.Add(20*time.Second))
	if err := s.Save(t0.Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, first) {
		t.Fatal("a save 30 s after the last one wrote the file")
	}
	if err := s.Save(t0.Add(61 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); bytes.Equal(b, first) {
		t.Fatal("a save 61 s after the last one did not write the file")
	}
}

func TestPruneForgetsAfterADay(t *testing.T) {
	s := mem(t)
	s.Add("gone", Send, t0)
	s.Add("here", Send, t0)
	now := t0.Add(25 * time.Hour)
	s.Prune([]string{"here"}, now)
	if s.Score("gone", now) != 0 {
		t.Fatal("a session unseen for 25 h is still in the record")
	}
	if s.Score("here", now) == 0 {
		t.Fatal("a present session was dropped")
	}
	s.Prune(nil, now.Add(time.Hour))
	if s.Score("here", now.Add(time.Hour)) == 0 {
		t.Fatal("a session seen an hour ago was dropped")
	}
}

func TestOpenBrokenFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engage.v1.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("a broken record opened")
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Fatal("the broken record was changed")
	}
}

func TestPublishedWaitsTenMinutes(t *testing.T) {
	s := mem(t)
	s.Add("a", Send, t0)
	first := s.Published([]string{"a"}, t0)[0]
	s.Add("a", 3*Send, t0.Add(5*time.Minute))
	if got := s.Published([]string{"a"}, t0.Add(5*time.Minute))[0]; got != first {
		t.Fatalf("published %v 5 min after %v: it must wait 10 min", got, first)
	}
	if got := s.Published([]string{"a"}, t0.Add(Settle))[0]; got == first {
		t.Fatal("published score unchanged after 10 min of four times the use")
	}
}

func TestPublishedNeedsAClearStep(t *testing.T) {
	s := mem(t)
	s.Add("a", 10, t0)
	first := s.Published([]string{"a"}, t0)[0]
	at := t0.Add(Settle)
	live := s.Score("a", at)
	s.Add("a", 1.4*first-live, at) // live is now 1.4x the published score
	if got := s.Published([]string{"a"}, at)[0]; got != first {
		t.Fatalf("a 1.4x step moved the published score to %v", got)
	}
	s.Add("a", 0.2*first, at) // 1.6x
	if got := s.Published([]string{"a"}, at)[0]; got == first {
		t.Fatal("a 1.6x step left the published score unchanged")
	}
}

func TestNearScoresDoNotShake(t *testing.T) {
	s := mem(t)
	keys := []string{"a", "b"}
	flips, ahead := 0, 0
	for m := 0; m <= 60; m++ {
		now := t0.Add(time.Duration(m) * time.Minute)
		if m%5 == 0 {
			s.Add(keys[(m/5)%2], Send, now)
		}
		p := s.Published(keys, now)
		lead := 0
		switch {
		case p[0] > p[1]:
			lead = 1
		case p[1] > p[0]:
			lead = -1
		}
		if lead != 0 && ahead != 0 && lead != ahead {
			flips++
		}
		if lead != 0 {
			ahead = lead
		}
	}
	if flips > 1 {
		t.Fatalf("two sessions with near use swapped %d times in an hour", flips)
	}
}

func TestPublishedSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Add("a", Send, t0)
	s.Add("b", Look, t0)
	keys := []string{"a", "b"}
	before := s.Published(keys, t0)
	if err := s.Save(time.Time{}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	after := again.Published(keys, t0.Add(time.Minute))
	if after[0] != before[0] || after[1] != before[1] {
		t.Fatalf("published %v after a restart, %v before", after, before)
	}
}

func TestUnusedPublishesZero(t *testing.T) {
	if got := mem(t).Published([]string{"nobody"}, t0)[0]; got != 0 {
		t.Fatalf("a session with no use published %v", got)
	}
}

// TestNearScoresRarelySwapFromAnyStart: two sessions that start within 10%
// of each other and take turns being used swap places rarely, from any
// start, not only from zero.
func TestNearScoresRarelySwapFromAnyStart(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	worst, many := 0, 0
	const runs = 300
	for range runs {
		s := mem(t)
		base := 2 + rng.Float64()*10
		s.Add("a", base, t0)
		s.Add("b", base*(0.9+rng.Float64()*0.2), t0)
		keys := []string{"a", "b"}
		gap := time.Duration(1+rng.IntN(10)) * time.Minute
		flips, ahead, turn := 0, 0, 0
		next := t0.Add(gap)
		for at := t0; at.Before(t0.Add(time.Hour)); at = at.Add(2 * time.Second) {
			if !at.Before(next) {
				s.Add(keys[turn%2], Send, at)
				turn++
				next = next.Add(gap)
			}
			p := s.Published(keys, at)
			lead := 0
			switch {
			case p[0] > p[1]:
				lead = 1
			case p[1] > p[0]:
				lead = -1
			}
			if lead != 0 && ahead != 0 && lead != ahead {
				flips++
			}
			if lead != 0 {
				ahead = lead
			}
		}
		worst = max(worst, flips)
		if flips > 1 {
			many++
		}
	}
	// Measured before the ladder: up to 5 swaps, 141 of 300 runs past one.
	if worst > 3 || many > runs/50 {
		t.Fatalf("near sessions swapped up to %d times an hour; %d of %d runs swapped more than once", worst, many, runs)
	}
}
