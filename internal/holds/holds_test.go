package holds

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

func TestHoldsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 13, 9, 0, 0, 0, time.UTC)
	if err := s.Set(Hold{SessionID: "s1", Pane: "%1", Name: "a", By: ByYou, At: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Hold{SessionID: "s2", Pane: "%2", Name: "b", By: ByStoker, Why: "not priority", At: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	h, ok, err := s.Release("s1")
	if err != nil || !ok || h.Name != "a" {
		t.Fatalf("release: %+v %v %v", h, ok, err)
	}
	re, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := re.List()
	if len(got) != 1 || got[0].SessionID != "s2" || got[0].Why != "not priority" || !got[0].At.Equal(at.Add(time.Minute)) {
		t.Fatalf("list %+v", got)
	}
	if _, ok := re.Of("s1"); ok {
		t.Fatal("s1 came back")
	}
}

func TestInMemoryWithoutADir(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Hold{SessionID: "s1", By: ByYou}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Of("s1"); !ok {
		t.Fatal("lost")
	}
}

func TestPruneDropsAHoldGoneForADay(t *testing.T) {
	s, _ := Open(t.TempDir())
	t0 := time.Date(2026, 10, 13, 9, 0, 0, 0, time.UTC)
	_ = s.Set(Hold{SessionID: "s1", By: ByYou})
	_ = s.Prune(map[string]bool{"s1": true}, t0)
	_ = s.Prune(nil, t0.Add(23*time.Hour))
	if _, ok := s.Of("s1"); !ok {
		t.Fatal("pruned after 23 h")
	}
	_ = s.Prune(nil, t0.Add(24*time.Hour))
	if _, ok := s.Of("s1"); ok {
		t.Fatal("kept after 24 h")
	}
}

func TestAHoldMarkedRebindMovesToTheNextSessionInItsPane(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Hold{SessionID: "old", Pane: "%1", By: ByYou, Rebind: true}); err != nil {
		t.Fatal(err)
	}
	if h, ok := s.Pending("%1"); !ok || h.SessionID != "old" {
		t.Fatalf("pending %%1: %+v %v", h, ok)
	}
	if _, ok := s.Pending("%2"); ok {
		t.Fatal("%2 has no pending hold")
	}
	for _, id := range []string{"old", ""} {
		if moved, err := s.Rebind("%1", id); moved || err != nil {
			t.Fatalf("rebind to %q: %v %v", id, moved, err)
		}
	}
	if h, ok := s.Of("old"); !ok || !h.Rebind {
		t.Fatalf("old changed: %+v %v", h, ok)
	}
	if moved, err := s.Rebind("%1", "new"); !moved || err != nil {
		t.Fatalf("rebind: %v %v", moved, err)
	}
	check := func(s *Store) {
		t.Helper()
		if h, ok := s.Of("new"); !ok || h.By != ByYou || h.Pane != "%1" || h.Rebind {
			t.Fatalf("new: %+v %v", h, ok)
		}
		if _, ok := s.Of("old"); ok {
			t.Fatal("old is still held")
		}
		if _, ok := s.Pending("%1"); ok {
			t.Fatal("%1 is still pending")
		}
	}
	check(s)
	re, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	check(re)
}

func TestRebindRoundTripsThroughJSONAndAPlainHoldHasNoKey(t *testing.T) {
	b, err := json.Marshal(Hold{SessionID: "a", Rebind: true})
	if err != nil || !strings.Contains(string(b), `"rebind":true`) {
		t.Fatalf("%s %v", b, err)
	}
	var h Hold
	if err := json.Unmarshal(b, &h); err != nil || !h.Rebind {
		t.Fatalf("%+v %v", h, err)
	}
	b, _ = json.Marshal(Hold{SessionID: "a"})
	if strings.Contains(string(b), "rebind") {
		t.Fatalf("plain hold: %s", b)
	}
}

// TestHoldsMigrateToANewName: a holds.json array moves into holds.v2.json,
// and the old file stays for an older build.
func TestHoldsMigrateToANewName(t *testing.T) {
	statefile.Build = "test"
	dir := t.TempDir()
	old := []byte(`[{"session_id":"s1","pane":"%1","name":"a","by":"you","at":"2026-10-13T09:00:00Z"}]`)
	if err := os.WriteFile(filepath.Join(dir, "holds.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := s.Of("s1"); !ok || h.Name != "a" {
		t.Fatalf("the hold is %+v, %v", h, ok)
	}
	b, err := os.ReadFile(filepath.Join(dir, "holds.v2.json"))
	if err != nil || !strings.Contains(string(b), `"format":2`) || !strings.Contains(string(b), `"holds":[`) {
		t.Fatalf("holds.v2.json = %s, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "holds.json")); err != nil || string(b) != string(old) {
		t.Fatalf("holds.json = %s, %v; want it unchanged", b, err)
	}
}

// TestABrokenHoldsFileTurnsParkingOff: Open says the file does not parse,
// and the file stays where it is.
func TestABrokenHoldsFileTurnsParkingOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "holds.v2.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(dir)
	if be := (*statefile.BrokenError)(nil); !errors.As(err, &be) || be.File != "holds.v2.json" {
		t.Fatalf("Open = %v, want a BrokenError for holds.v2.json", err)
	}
	if names, _ := filepath.Glob(filepath.Join(dir, "*")); len(names) != 1 {
		t.Fatalf("files in the dir: %v", names)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "holds.v2.json")); string(b) != "{nope" {
		t.Fatalf("holds.v2.json = %s", b)
	}
}

func TestExpireLiftsAHoldPastItsEnd(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	for _, h := range []Hold{
		{SessionID: "past", By: ByYou, Until: now.Add(-time.Second)},
		{SessionID: "ahead", By: ByYou, Until: now.Add(time.Minute)},
		{SessionID: "parked", By: ByYou},
	} {
		if err := s.Set(h); err != nil {
			t.Fatal(err)
		}
	}
	lifted, err := s.Expire(now, func(Hold) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(lifted) != 1 || lifted[0].SessionID != "past" {
		t.Fatalf("lifted %+v, want past only", lifted)
	}
	re, _ := Open(dir)
	got := re.List()
	if len(got) != 2 {
		t.Fatalf("kept %+v, want ahead and parked", got)
	}
	for _, h := range got {
		if h.SessionID == "ahead" && !h.Until.Equal(now.Add(time.Minute)) {
			t.Fatalf("ahead lost its end: %+v", h)
		}
	}
}

func TestExpireLiftsUntilAsksWhenItAsks(t *testing.T) {
	s, _ := Open(t.TempDir())
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	if err := s.Set(Hold{SessionID: "quiet", By: ByYou, UntilAsks: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Hold{SessionID: "asking", By: ByYou, UntilAsks: true}); err != nil {
		t.Fatal(err)
	}
	asks := map[string]bool{"asking": true}
	of := func(h Hold) bool { return asks[h.SessionID] }
	if lifted, _ := s.Expire(now, of); len(lifted) != 0 {
		t.Fatalf("lifted %+v before anything asked again", lifted)
	}
	asks["quiet"] = true
	lifted, err := s.Expire(now, of)
	if err != nil {
		t.Fatal(err)
	}
	if len(lifted) != 1 || lifted[0].SessionID != "quiet" {
		t.Fatalf("lifted %+v, want quiet: it asks now", lifted)
	}
	// "asking" was snoozed on the ask it still shows: it lifts on the next one.
	asks["asking"] = false
	s.Expire(now, of)
	asks["asking"] = true
	if lifted, _ := s.Expire(now, of); len(lifted) != 1 || lifted[0].SessionID != "asking" {
		t.Fatalf("lifted %+v, want asking once it asked again", lifted)
	}
}
