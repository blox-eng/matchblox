package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// queued is a match in the queue for #n, and its pull request.
func queued(name string, n int, word string, mod func(*sample.ShipSpot)) (sample.Session, proto.Ship) {
	s := boardMatch(name, time.Hour)
	sh := proto.Ship{Repo: "hearth/web", Number: n, Word: word, Kind: shipRunning, Stage: ships.StageCI, Session: proto.ShipSession{Pane: s.Pane, ID: s.SessionID}}
	p := &sample.ShipSpot{State: "in", Repo: sh.Repo, Number: n, Word: word, Open: 1, Ready: boardAt}
	switch word {
	case "merge?":
		sh.Kind, sh.Stage, sh.CanMerge, p.Can = shipWaits, ships.StageGreen, true, true
		sh.Merge = []string{"gh", "pr", "merge", "--squash", "--match-head-commit", "4f1c2ab", "-R", sh.Repo}
	case "behind":
		sh.Kind, sh.OnlyBehind, p.Behind = shipStuck, true, true
	}
	if mod != nil {
		mod(p)
	}
	s.Ship = p
	return s, sh
}

func shipState(t *testing.T) proto.State {
	t.Helper()
	web, a := queued("kindle-web", 214, "merge?", nil)
	billing, b := queued("ember-billing", 219, "behind", nil)
	auth, c := queued("flint-auth", 205, "ci 14/30", func(p *sample.ShipSpot) { p.Open = 5 })
	api := boardMatch("hearth-api", time.Hour)
	st := boardState(auth, api, billing, web)
	st.Ships.Ships = []proto.Ship{a, b, c}
	return st
}

func rowOfList(text, word string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, word) {
			return strings.Join(strings.Fields(l), " ")
		}
	}
	return ""
}

func TestConsoleShipGroup(t *testing.T) {
	m := boardModel(t, shipState(t))
	list := listOf(m)
	at := -1
	for _, want := range []string{"SHIP · 3", "kindle-web", "ember-billing", "flint-auth", "QUIET · 1", "hearth-api"} {
		i := strings.Index(list, want)
		if i <= at {
			t.Fatalf("%q is not next in the list:\n%s", want, list)
		}
		at = i
	}
	for name, want := range map[string][2]string{
		"kindle-web": {"1 ", "#214 merge?"}, "ember-billing": {"2 ", "#219 behind"}, "flint-auth": {"3 ", "#205 ci 14/30 1 of 5"},
	} {
		if l := rowOfList(list, name); !strings.HasPrefix(strings.TrimPrefix(l, "▌"), want[0]) || !strings.HasSuffix(l, want[1]) {
			t.Errorf("%s: %q, want %q … %q", name, l, want[0], want[1])
		}
	}
	if strings.Contains(list, "NEEDS YOU") {
		t.Errorf("a waiting merge is still in NEEDS YOU:\n%s", list)
	}
	if list := listOf(boardModel(t, boardState(boardMatch("hearth-api", time.Hour)))); strings.Contains(list, "SHIP") {
		t.Errorf("an empty SHIP shows:\n%s", list)
	}
}

// TestARowInShipKeepsItsOwnNumber: ⌥1 chooses the session whose row shows 1
// at its left, in SHIP as in every group. The turn stands after it.
func TestARowInShipKeepsItsOwnNumber(t *testing.T) {
	st := shipState(t)
	want := map[string]string{"flint-auth": "1 3 ", "ember-billing": "3 2 ", "kindle-web": "4 1 "}
	for i := range st.Sessions {
		st.Sessions[i].Number = i + 1
	}
	m := boardModel(t, st)
	list := listOf(m)
	for name, nums := range want {
		if l := strings.TrimPrefix(rowOfList(list, name), "▌"); !strings.HasPrefix(l, nums) {
			t.Errorf("%s: %q, want its number and its turn %q first", name, l, nums)
		}
	}
	if l := rowOfList(list, "flint-auth"); !strings.Contains(l, "#205") {
		t.Errorf("a row with no room left names no pull request: %q", l)
	}
	if got := ansi.Strip(strings.Join(m.rowDetail(st.Sessions[0], 60), "\n")); !strings.Contains(got, "3 in SHIP · it cannot merge yet · 1 of 5") {
		t.Errorf("the open row does not say how many are open:\n%s", got)
	}
	m.jumpTo(1, st.Sessions[0].Host)
	if s, _ := m.sideChosen(); s.Name != "flint-auth" {
		t.Errorf("⌥1 chooses %s", s.Name)
	}
}

// TestTheOpenRowSaysWhy: the open row says its place and the rule behind it.
func TestTheOpenRowSaysWhy(t *testing.T) {
	m := boardShot(t, shipState(t), 80, 31, chooseCard("kindle-web"))
	s, _ := m.selectedSession()
	if got := ansi.Strip(strings.Join(m.rowDetail(s, 60), "\n")); !strings.Contains(got, "1 in SHIP · it can merge now") {
		t.Errorf("the open row:\n%s", got)
	}
}

// TestConsoleAndPhoneAgree: the console groups a session by its own rules
// and the apps by the desk list's. The queue is one fact for both.
func TestConsoleAndPhoneAgree(t *testing.T) {
	question := queue.StateQuestion
	for name, c := range map[string]struct {
		mod  func(*sample.Session)
		wait string
		held bool
		doc  func(*proto.State)
	}{
		"ready":                   {},
		"ready, its turn ended":   {wait: queue.StateFinished},
		"ready, a question":       {wait: question},
		"ready, a question, cold": {wait: question, mod: func(s *sample.Session) { s.Idle = 26 * time.Hour }},
		"ready, a menu":           {mod: func(s *sample.Session) { s.Permits = true }},
		"ready, it works":         {mod: func(s *sample.Session) { s.Busy, s.Status = true, "busy" }},
		"ready, its agents work":  {mod: func(s *sample.Session) { s.Status = sample.StatusAgents }},
		"ready since yesterday":   {mod: func(s *sample.Session) { s.Idle = 26 * time.Hour }},
		"ready, a limit":          {mod: func(s *sample.Session) { s.Out = boardAt.Add(time.Hour) }},
		"ready, a shell":          {mod: func(s *sample.Session) { s.Shells = []sample.Shell{{}} }},
		"ready, held":             {held: true},
		"ready, a go waits": {mod: func(s *sample.Session) { s.Ship.Asks = true }, doc: func(st *proto.State) {
			st.Stoker = &proto.StokerView{Run: []stoker.Entry{{ID: "1", Rule: "go", Pane: "%kindle-web", Needs: "merge:#214", State: "waits"}}}
		}},
		"failed":                   {mod: func(s *sample.Session) { s.Ship.State = "failed" }},
		"failed, it works":         {mod: func(s *sample.Session) { s.Ship.State, s.Busy, s.Status = "failed", true, "busy" }},
		"failed, a shell":          {mod: func(s *sample.Session) { s.Ship.State, s.Shells = "failed", []sample.Shell{{}} }},
		"failed yesterday, was in": {mod: func(s *sample.Session) { s.Ship.State, s.Ship.Was, s.Idle = "failed", true, 26*time.Hour }},
		"failed yesterday":         {mod: func(s *sample.Session) { s.Ship.State, s.Idle = "failed", 26*time.Hour }},
	} {
		s, sh := queued("kindle-web", 214, "merge?", nil)
		if c.mod != nil {
			c.mod(&s)
		}
		if s.Ship.State == "failed" {
			sh.Kind, sh.Word, sh.CanMerge, sh.Merge = shipStuck, "ci failed", false, nil
		}
		st := boardState(s)
		st.Ships.Ships = []proto.Ship{sh}
		if c.wait != "" {
			st.Queue = []queue.Item{waitFor(s, c.wait, time.Minute)}
		}
		if c.held {
			st.Holds = []proto.Hold{{SessionID: s.SessionID, Pane: s.Pane, By: holdByYou}}
		}
		if c.doc != nil {
			c.doc(&st)
		}
		m := boardModel(t, st)
		console := m.sideStateOf(m.all.sessions[0]).group()
		if console == groupBack { // the apps have no IN BACKGROUND
			console = desklist.Working
		}
		rows, _ := desklist.Build(desklist.Input{Hosts: []desklist.HostState{{Name: "desk", State: st}}})
		if rows[0].Group != console {
			t.Errorf("%s: %s in the console, %s in the apps", name, groupName(console), groupName(rows[0].Group))
		}
	}
}

// TestASessionOutsideTheQueueKeepsItsGroup: a queue that speaks of other
// sessions changes nothing for this one, but for a merge the person took out.
func TestASessionOutsideTheQueueKeepsItsGroup(t *testing.T) {
	for name, c := range map[string]struct {
		sh   proto.Ship
		idle time.Duration
		want sideState
	}{
		"waits for a review":     {proto.Ship{Kind: shipWaits, Word: "review"}, time.Minute, sideNeed},
		"a draft that is behind": {proto.Ship{Kind: shipStuck, Word: "behind"}, time.Minute, sideNeed},
		"old red work":           {proto.Ship{Kind: shipStuck, Word: "ci failed"}, 26 * time.Hour, sideIdle},
		"ready, taken out":       {proto.Ship{Kind: shipWaits, Word: "merge?", CanMerge: true}, time.Minute, sideDone},
		"behind, taken out":      {proto.Ship{Kind: shipStuck, Word: "behind", OnlyBehind: true}, time.Minute, sideDone},
	} {
		s := boardMatch("kindle-web", time.Hour)
		s.Idle, s.Ship = c.idle, &sample.ShipSpot{}
		c.sh.Repo, c.sh.Number, c.sh.Session = "hearth/web", 214, proto.ShipSession{Pane: s.Pane, ID: s.SessionID}
		st := boardState(s)
		st.Ships.Ships = []proto.Ship{c.sh}
		m := boardModel(t, st)
		if got := m.sideStateOf(m.all.sessions[0]); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestSKey(t *testing.T) {
	st := shipState(t)
	m := pressOn(boardShot(t, st, 80, 31, chooseCard("kindle-web")), "S")
	if acts := boardFake(m).acts(); len(acts) != 1 || acts[0].RecID != proto.QueuePrefix+"%kindle-web" || acts[0].Text != "off" {
		t.Errorf("S on a match in SHIP sent %+v", acts)
	}
	draft, sh := queued("hearth-api", 9, "draft", func(p *sample.ShipSpot) { *p = sample.ShipSpot{Open: 1} })
	out := boardState(draft)
	out.Ships.Ships = []proto.Ship{sh}
	m = pressOn(boardShot(t, out, 80, 31, chooseCard("hearth-api")), "S")
	if acts := boardFake(m).acts(); len(acts) != 1 || acts[0].Text != "on" {
		t.Errorf("S on a match out of SHIP sent %+v", acts)
	}
	for name, c := range map[string]struct {
		spot *sample.ShipSpot
		want string
	}{
		"no pull request": {&sample.ShipSpot{}, "hearth-api has no open pull request"},
		"no queue":        {nil, "no merge queue on this host · update matchblox there"},
	} {
		s := boardMatch("hearth-api", time.Hour)
		s.Ship = c.spot
		m = pressOn(boardShot(t, boardState(s), 80, 31, chooseCard("hearth-api")), "S")
		if got := noticeRow(m); got != c.want || len(boardFake(m).acts()) != 0 {
			t.Errorf("%s: %q, sent %+v", name, got, boardFake(m).acts())
		}
	}
}

func TestPMergesTheNextPullRequest(t *testing.T) {
	for name, other := range map[string]proto.Ship{
		"beside one behind":      {Kind: shipStuck, Word: "behind", OnlyBehind: true},
		"beside one that failed": {Kind: shipStuck, Word: "ci failed"},
	} {
		s, sh := queued("kindle-web", 214, "merge?", nil)
		if other.Word == "ci failed" {
			s.Ship.State = "failed"
		}
		other.Repo, other.Number, other.Session = sh.Repo, 219, sh.Session
		st := boardState(s)
		st.Ships.Ships = []proto.Ship{other, sh}
		m := pressOn(boardShot(t, st, 80, 31, chooseCard("kindle-web")), "p", "y")
		if acts := boardFake(m).acts(); len(acts) != 1 || acts[0].RecID != "ship:hearth/web#214" || acts[0].Text != "4f1c2ab" {
			t.Errorf("%s: p sent %+v", name, acts)
		}
	}
}
