package mergeq

import (
	"cmp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

var t0 = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

const repo = "o/kindle-web"

// ship is an open pull request that word says the state of.
func ship(n int, word string) ships.Ship {
	sh := ships.Ship{Repo: repo, Number: n, Word: word, Kind: ships.Running, Stage: ships.StageCI, Head: "h"}
	switch word {
	case "merge?", "no checks":
		sh.Kind, sh.Stage, sh.CanMerge = ships.WaitsForYou, ships.StageGreen, true
	case "behind":
		sh.Kind, sh.OnlyBehind = ships.Stuck, true
	case "ci failed", "conflicts", "changes", "retarget":
		sh.Kind = ships.Stuck
	case "ci 14/30":
		sh.Checks = ships.Checks{Total: 30, Completed: 14}
	case "deploying":
		sh.Stage = ships.StageMerged
	case "no deploy":
		sh.Kind, sh.Stage = ships.Stuck, ships.StageMerged
	case "merged":
		sh.Kind, sh.Stage = ships.Done, ships.StageMerged
	case "live":
		sh.Kind, sh.Stage = ships.Done, ships.StageLive
	case "closed":
		sh.Kind, sh.Stage = ships.Done, ships.StageOpen
	}
	return sh
}

func old(sh ships.Ship) ships.Ship { sh.Old = t0; return sh }

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// says is a spot in one line: its state, number, word, and what holds.
func says(p *sample.ShipSpot) string {
	if p == nil {
		return "nil"
	}
	if p.State == "" {
		return "-"
	}
	out := []string{p.State}
	if p.Number > 0 {
		out = append(out, "#"+strconv.Itoa(p.Number)+" "+p.Word)
	}
	for _, f := range []struct {
		on   bool
		word string
	}{{p.Can, "can"}, {p.Behind, "behind-only"}, {p.Going, "going"}, {p.Was, "was"}, {!p.Old.IsZero(), "old"}} {
		if f.on {
			out = append(out, f.word)
		}
	}
	return strings.Join(out, " ")
}

func TestSpot(t *testing.T) {
	type step struct {
		after time.Duration
		own   []ships.Ship
		do    func(*Store)
		want  string
	}
	one := func(sh ...ships.Ship) []ships.Ship { return sh }
	put := func(sh ships.Ship) func(*Store) { return func(s *Store) { s.Put("a", sh, t0) } }
	take := func(sh ships.Ship) func(*Store) { return func(s *Store) { s.Take("a", sh, nil, t0) } }
	in := "in #214 merge? can"
	draft := ship(9, "draft")
	lateDraft := ship(9, "behind")
	lateDraft.OnlyBehind = false
	lateChanges := ship(9, "behind")
	lateChanges.OnlyBehind, lateChanges.Changes = false, true
	for name, steps := range map[string][]step{
		"ready is in, and stays overnight": {
			{own: one(ship(214, "merge?")), want: in},
			{after: 26 * time.Hour, own: one(ship(214, "merge?")), want: in},
		},
		"no checks can merge": {{own: one(ship(214, "no checks")), want: "in #214 no checks can"}},
		"only behind is in":   {{own: one(ship(214, "behind")), want: "in #214 behind behind-only"}},
		"once in, it stays while it is open": {
			{own: one(ship(214, "merge?")), want: in},
			{own: one(ship(214, "ci 14/30")), want: "in #214 ci 14/30"},
			{own: one(ship(214, "checking")), want: "in #214 checking"},
			{own: one(ship(214, "blocked")), want: "in #214 blocked"},
			{own: one(ship(214, "auto-merge")), want: "in #214 auto-merge"},
			{own: one(ship(214, "merge?")), want: in},
		},
		"checks that run bring none in": {{own: one(ship(214, "ci 14/30")), want: "-"}},
		"checking brings none in":       {{own: one(ship(214, "checking")), want: "-"}},
		"a draft that is behind":        {{own: one(lateDraft), want: "-"}},
		"live is out, the next slice is in": {
			{own: one(ship(214, "merge?"), ship(219, "after #214")), want: in},
			{own: one(ship(214, "live"), ship(219, "ci 14/30")), want: "-"},
			{own: one(ship(214, "live"), ship(219, "merge?")), want: "in #219 merge? can"},
		},
		"merged with no deploy known is out": {{own: one(ship(214, "merge?")), want: in}, {own: one(ship(214, "merged")), want: "-"}},
		"closed is out":                      {{own: one(ship(214, "merge?")), want: in}, {own: nil, want: "-"}},
		"a deploy keeps the row": {
			{own: one(ship(214, "merge?")), want: in},
			{own: one(ship(214, "deploying")), want: "in #214 deploying going"},
			{own: one(ship(214, "deploying"), ship(219, "ci 14/30")), want: "in #214 deploying going"},
			{own: one(ship(214, "deploying"), ship(219, "merge?")), want: "in #219 merge? can"},
		},
		"a deploy brings none in": {{own: one(ship(214, "deploying")), want: "-"}},
		"a failed deploy": {
			{own: one(ship(214, "merge?")), want: in},
			{own: one(ship(214, "deploying")), want: "in #214 deploying going"},
			{own: one(ship(214, "no deploy")), want: "failed #214 no deploy was"},
			{after: 26 * time.Hour, own: one(ship(214, "no deploy")), want: "failed #214 no deploy was"},
			{own: one(ship(214, "live")), want: "-"},
		},
		"a failure decides, with a ready one too": {{own: one(ship(214, "merge?"), ship(219, "ci failed")), want: "failed #214 merge? can was"}},
		"conflicts":                       {{own: one(ship(9, "conflicts")), want: "failed #9 conflicts"}},
		"changes requested":               {{own: one(ship(9, "changes")), want: "failed #9 changes"}},
		"changes requested, and behind":   {{own: one(lateChanges), want: "failed #9 behind"}},
		"its base is gone":                {{own: one(ship(9, "retarget")), want: "failed #9 retarget"}},
		"red, repaired: back in its turn": {{own: one(ship(214, "merge?")), want: in}, {own: one(ship(214, "ci failed")), want: "failed #214 ci failed was"}, {own: one(ship(214, "ci 14/30")), want: "in #214 ci 14/30"}},
		"red, never in the queue":         {{own: one(ship(214, "ci failed")), want: "failed #214 ci failed"}},
		"put in by hand, not ready": {
			{own: one(draft), want: "-"},
			{do: put(draft), own: one(draft), want: "in #9 draft"},
			{after: time.Hour, own: one(draft), want: "in #9 draft"},
		},
		"taken out by hand, it stays out": {
			{own: one(ship(214, "merge?")), want: in},
			{do: take(ship(214, "merge?")), own: one(ship(214, "merge?")), want: "-"},
			{own: one(ship(214, "ci 14/30")), want: "-"},
			{own: one(ship(214, "merge?")), want: "-"},
			{own: one(ship(214, "merge?"), ship(219, "merge?")), want: "in #219 merge? can"},
			{do: put(ship(214, "merge?")), own: one(ship(214, "merge?")), want: in},
		},
		"an old reading keeps all": {
			{own: one(ship(214, "merge?")), want: in},
			{own: one(old(ship(214, "merge?"))), want: in + " old"},
			{own: one(ship(214, "merge?")), want: in},
		},
		"an old reading of a failure": {{own: one(func() ships.Ship { sh := old(ship(214, "ci failed")); sh.Kind = ships.Unknown; return sh }()), want: "failed #214 ci failed old"}},
	} {
		s := open(t, "")
		now := t0
		for i, st := range steps {
			now = now.Add(cmp.Or(st.after, time.Minute))
			if st.do != nil {
				st.do(s)
			}
			if got := says(s.Spot("a", st.own, st.own, true, now)); got != st.want {
				t.Errorf("%s, step %d: %s, want %s", name, i+1, got, st.want)
			}
		}
	}
}

func TestSpotSaysMore(t *testing.T) {
	s := open(t, "")
	mine, other := ship(214, "merge?"), ship(219, "after #214")
	other.After, mine.Files = 214, []string{"a.go"}
	p := s.Spot("a", []ships.Ship{mine, ship(220, "draft"), ship(200, "live")}, []ships.Ship{mine, other}, true, t0)
	if p.Repo != repo || p.Open != 2 || p.On != 219 || p.Head != "h" || !p.Ready.Equal(t0) || len(p.Files) != 1 {
		t.Errorf("%+v", p)
	}
	// Ready is since when: it stays while the pull request is ready, and
	// starts again after a push.
	if p = s.Spot("a", []ships.Ship{mine}, nil, true, t0.Add(time.Hour)); !p.Ready.Equal(t0) {
		t.Errorf("ready since %v", p.Ready)
	}
	s.Spot("a", []ships.Ship{ship(214, "ci 14/30")}, nil, true, t0.Add(2*time.Hour))
	if p = s.Spot("a", []ships.Ship{mine}, nil, true, t0.Add(3*time.Hour)); !p.Ready.Equal(t0.Add(3 * time.Hour)) {
		t.Errorf("ready again since %v", p.Ready)
	}
}

// TestQueueSurvivesARestart: a session put in, one taken out and one with a
// place are the same after the file is read again, and before GitHub is.
func TestQueueSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	draft, ready := ship(9, "draft"), ship(214, "merge?")
	s.Put("hand", draft, t0)
	s.Take("out", ready, nil, t0)
	s.Spot("placed", []ships.Ship{ready}, nil, true, t0)
	if !s.SetPlace("placed", 2500) {
		t.Fatal("no place in the queue")
	}
	for _, k := range []string{"hand", "out", "placed"} {
		s.Spot(k, map[string][]ships.Ship{"hand": {draft}, "out": {ready}, "placed": {ready}}[k], nil, true, t0)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	for i := range 2 { // two samples before the first report
		p := s.Spot("placed", nil, nil, false, t0.Add(time.Duration(i+1)*time.Minute))
		if says(p) != "in #214 merge? can old" || p.Place != 2500 || !p.Old.Equal(t0) {
			t.Fatalf("before GitHub is read: %s at %v, old %v", says(p), p.Place, p.Old)
		}
	}
	if p := s.Spot("new", nil, nil, false, t0); p != nil {
		t.Errorf("a session with no record: %s", says(p))
	}
	for k, want := range map[string]string{"hand": "in #9 draft", "out": "-", "placed": "in #214 merge? can"} {
		own := map[string][]ships.Ship{"hand": {draft}, "out": {ready}, "placed": {ready}}[k]
		if got := says(s.Spot(k, own, nil, true, t0.Add(time.Hour))); got != want {
			t.Errorf("%s: %s, want %s", k, got, want)
		}
	}
}

func TestAPlaceEndsWithTheQueue(t *testing.T) {
	s := open(t, "")
	if s.SetPlace("a", 1000) {
		t.Error("a session out of the queue took a place")
	}
	s.Spot("a", []ships.Ship{ship(214, "merge?")}, nil, true, t0)
	s.SetPlace("a", 1000)
	if p := s.Spot("a", []ships.Ship{ship(214, "ci 14/30")}, nil, true, t0); p.Place != 1000 {
		t.Errorf("in the queue: place %v", p.Place)
	}
	s.Spot("a", []ships.Ship{ship(214, "live")}, nil, true, t0)
	if p := s.Spot("a", []ships.Ship{ship(219, "merge?")}, nil, true, t0); p.State != In || p.Place != 0 {
		t.Errorf("back with the next slice: %s at %v", says(p), p.Place)
	}
}

func TestAGoneSessionIsForgotten(t *testing.T) {
	s := open(t, "")
	s.Put("a", ship(9, "draft"), t0)
	s.Prune([]string{"a"}, t0.Add(20*time.Hour))
	s.Prune(nil, t0.Add(40*time.Hour))
	if p := s.Spot("a", nil, nil, false, t0.Add(41*time.Hour)); p == nil {
		t.Error("forgotten too soon")
	}
	s.Prune(nil, t0.Add(45*time.Hour))
	if p := s.Spot("a", nil, nil, false, t0.Add(45*time.Hour)); p != nil {
		t.Errorf("kept: %s", says(p))
	}
}

func TestABrokenFileIsKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mergeq.v1.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("a broken file opened")
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Errorf("the file is now %q", b)
	}
}

// TestARestartedAgentKeepsItsPlace: while an agent restarts, its pull
// requests have no session for a reading or two. The queue waits for it.
func TestARestartedAgentKeepsItsPlace(t *testing.T) {
	s := open(t, "")
	mine, nobodys := ship(214, "merge?"), ship(214, "merge?")
	mine.Session = ships.SessionRef{ID: "s1", Pane: "%1"}
	s.Spot("a", []ships.Ship{mine}, []ships.Ship{mine}, true, t0)
	s.SetPlace("a", 2500)
	if p := s.Spot("a", nil, []ships.Ship{nobodys}, true, t0.Add(time.Minute)); says(p) != "in #214 merge? can" || p.Place != 2500 {
		t.Errorf("in the gap: %s at %v", says(p), p.Place)
	}
	if p := s.Spot("a", []ships.Ship{mine}, []ships.Ship{mine}, true, t0.Add(2*time.Minute)); p.Place != 2500 || !p.Ready.Equal(t0) {
		t.Errorf("back: place %v, ready since %v", p.Place, p.Ready)
	}
	another := mine
	another.Session = ships.SessionRef{ID: "s2", Pane: "%2"}
	if p := s.Spot("a", nil, []ships.Ship{another}, true, t0.Add(3*time.Minute)); p.State != "" {
		t.Errorf("another session drives it: %s", says(p))
	}
}

// TestTakeOutWithTwoReady: taken out is out, not on to the next ready one.
func TestTakeOutWithTwoReady(t *testing.T) {
	s := open(t, "")
	two := []ships.Ship{ship(214, "merge?"), ship(219, "merge?")}
	s.Spot("a", two, two, true, t0)
	s.Take("a", two[0], two, t0)
	if p := s.Spot("a", two, two, true, t0); p.State != "" {
		t.Errorf("after one take: %s", says(p))
	}
	three := append(two, ship(220, "merge?"))
	if p := s.Spot("a", three, three, true, t0); says(p) != "in #220 merge? can" {
		t.Errorf("a later one: %s", says(p))
	}
	s.Take("a", three[2], three[2:], t0)
	if p := s.Spot("a", three, three, true, t0); p.State != "" {
		t.Errorf("the first two came back: %s", says(p))
	}
}

// TestARebootAfterADaysOffKeepsTheRecord: the time that the service did not
// run is no time that a session was gone.
func TestARebootAfterADaysOffKeepsTheRecord(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ready := ship(214, "merge?")
	s.Take("a", ready, []ships.Ship{ready}, t0)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	s.Prune(nil, t0.Add(60*time.Hour)) // its agent is not up yet
	if p := s.Spot("a", []ships.Ship{ready}, []ships.Ship{ready}, true, t0.Add(60*time.Hour)); p.State != "" {
		t.Errorf("taken out before the reboot: %s", says(p))
	}
}
