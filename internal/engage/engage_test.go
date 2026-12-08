package engage

import (
	"bytes"
	"math"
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
