package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// readyShip is a green pull request that the session id drives, as a fresh
// reading of GitHub reports it.
func readyShip(id string, n int) ships.Ship {
	return ships.Ship{
		Repo: "o/kindle-web", Number: n, Title: "Export", Session: ships.SessionRef{ID: id}, Stage: ships.StageGreen,
		Kind: ships.WaitsForYou, Word: "merge?", Note: ships.NoteWaitsForMerge, CanMerge: true, Head: "abc", Base: "main",
		Merge: []string{"gh", "pr", "merge", strconv.Itoa(n), "--squash", "--match-head-commit", "abc", "-R", "o/kindle-web"},
	}
}

// queueTest is a service that keeps the merge queue in dir, with sessions
// kindle-web in %1 and hearth-api in %2, and #214 ready in %1.
func queueTest(t *testing.T, dir string) *Service {
	t.Helper()
	s := placeTest(t)
	s.Home = t.TempDir()
	q, err := mergeq.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.MergeQ = q
	sampleQueue(s)
	reportShips(s, readyShip("s1", 214))
	return s
}

func sampleQueue(s *Service) {
	web, api := numbered("1", deadPID), numbered("2", deadPID+1)
	web.Name, api.Name = "kindle-web", "hearth-api"
	publishSessions(s, nil, web, api)
}

// reportShips is a reading of GitHub that arrives.
func reportShips(s *Service, all ...ships.Ship) { s.setShips(ships.Report{At: time.Now(), Ships: all}) }

func spotIn(s *Service, pane string) sample.ShipSpot {
	x, _ := s.sessionAt(pane)
	if x.Ship == nil {
		return sample.ShipSpot{State: "nil"}
	}
	return *x.Ship
}

func queueAct(s *Service, pane, text string) string {
	return s.act(context.Background(), proto.Act{RecID: proto.QueuePrefix + pane, Text: text, Console: true}).Err
}

func TestTheHostPublishesTheSpot(t *testing.T) {
	s := queueTest(t, "")
	if p := spotIn(s, "%1"); p.State != mergeq.In || p.Number != 214 || !p.Can || p.Asks {
		t.Errorf("kindle-web: %+v", p)
	}
	if p := spotIn(s, "%2"); p.State != "" {
		t.Errorf("hearth-api, with no pull request: %+v", p)
	}
	s.mu.Lock()
	s.cur.Reviews = []review.Summary{{Session: "kindle-web", Pane: "%1", State: "waits"}}
	s.mu.Unlock()
	sampleQueue(s)
	if !spotIn(s, "%1").Asks {
		t.Error("a review card that waits does not ask")
	}
	s.mu.Lock()
	s.cur.Reviews = nil
	s.cur.Stoker = &stoker.View{Run: []stoker.Entry{
		{ID: "1", Rule: "go", Pane: "%1", Needs: "merge:#214", State: "waits"},
		{ID: "2", Rule: "go", Pane: "%2", Needs: "merge:#9", State: "waits"},
		{ID: "3", Rule: "go", Pane: "%2", Needs: "merge:#9", State: "done"},
	}}
	s.spotsLocked()
	s.mu.Unlock()
	if !spotIn(s, "%1").Asks || spotIn(s, "%2").Asks {
		t.Errorf("a go that waits: %v, one that was given: %v", spotIn(s, "%1").Asks, spotIn(s, "%2").Asks)
	}
	// With no store no queue speaks for the session.
	off := placeTest(t)
	reportShips(off, readyShip("s1", 214))
	if p := spotIn(off, "%1"); p.State != "nil" {
		t.Errorf("no store: %+v", p)
	}
}

// TestAHookKeepsTheSpot: a hook event builds the sessions again from the
// last sample, a copy when one of them asks.
func TestAHookKeepsTheSpot(t *testing.T) {
	s := queueTest(t, "")
	s.Hook(hooks.Event{Name: "Notification", Kind: hooks.KindPermission, SessionID: "s2", Pane: "%2", At: time.Now()})
	if p := spotIn(s, "%1"); p.State != mergeq.In {
		t.Errorf("after a hook: %+v", p)
	}
}

// TestARestartKeepsTheQueue: a service that starts again shows the queue and
// its order before it reads GitHub.
func TestARestartKeepsTheQueue(t *testing.T) {
	dir := t.TempDir()
	s := queueTest(t, dir)
	if res := s.act(context.Background(), proto.Act{RecID: proto.QueuePlacePrefix + "%1", Text: "2500", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	if p := spotIn(s, "%1"); p.Place != 2500 {
		t.Fatalf("at once: %+v", p)
	}
	again := placeTest(t)
	q, err := mergeq.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.MergeQ = q
	for range 2 {
		sampleQueue(again)
		if p := spotIn(again, "%1"); p.State != mergeq.In || p.Place != 2500 || p.Old.IsZero() {
			t.Fatalf("before GitHub is read: %+v", p)
		}
	}
	reportShips(again, readyShip("s1", 214))
	if p := spotIn(again, "%1"); p.State != mergeq.In || p.Place != 2500 || !p.Old.IsZero() {
		t.Errorf("after: %+v", p)
	}
}

func TestQueueActs(t *testing.T) {
	s := queueTest(t, "")
	if err := queueAct(s, "%1", "off"); err != "" {
		t.Fatal(err)
	}
	if p := spotIn(s, "%1"); p.State != "" {
		t.Errorf("taken out, at once: %+v", p)
	}
	sampleQueue(s)
	reportShips(s, readyShip("s1", 214))
	if p := spotIn(s, "%1"); p.State != "" {
		t.Errorf("taken out, after a reading: %+v", p)
	}
	if err := queueAct(s, "%1", "on"); err != "" || spotIn(s, "%1").State != mergeq.In {
		t.Errorf("put in: %q %+v", err, spotIn(s, "%1"))
	}
	for name, c := range map[string]struct{ pane, text, want string }{
		"no pull request": {"%2", "on", "hearth-api has no open pull request"},
		"not in, out":     {"%2", "off", "hearth-api is not in SHIP"},
		"another word":    {"%1", "toggle", "the queue takes on or off"},
		"no session":      {"%9", "on", sessionEnded},
	} {
		if err := queueAct(s, c.pane, c.text); err != c.want {
			t.Errorf("%s: %q, want %q", name, err, c.want)
		}
	}
	res := s.act(context.Background(), proto.Act{RecID: proto.QueuePrefix + "%1", Text: "off", Console: true, PID: 7, Start: 1})
	if res.Err != sessionEnded || spotIn(s, "%1").State != mergeq.In {
		t.Errorf("another agent in the pane: %q", res.Err)
	}
	if err := queueAct(placeTest(t), "%1", "on"); !strings.Contains(err, "the merge queue is off") {
		t.Errorf("no store: %q", err)
	}
}

func TestQueuePlaceRefusesABadNumber(t *testing.T) {
	s := queueTest(t, "")
	for _, text := range []string{"", "abc", "-1", "0", "NaN", "+Inf"} {
		if res := s.act(context.Background(), proto.Act{RecID: proto.QueuePlacePrefix + "%1", Text: text, Console: true}); res.Err != badPlace {
			t.Errorf("%q: %q", text, res.Err)
		}
	}
	if res := s.act(context.Background(), proto.Act{RecID: proto.QueuePlacePrefix + "%2", Text: "5", Console: true}); res.Err != "hearth-api is not in SHIP" {
		t.Errorf("out of the queue: %q", res.Err)
	}
}

// TestAnAgentDoesNotMoveTheQueue: the order of the merges is the person's.
func TestAnAgentDoesNotMoveTheQueue(t *testing.T) {
	s := queueTest(t, "")
	for _, id := range []string{proto.QueuePrefix + "%1", proto.QueuePlacePrefix + "%1"} {
		text := map[bool]string{true: "off", false: "9"}[strings.HasPrefix(id, proto.QueuePrefix)]
		if res := s.act(context.Background(), proto.Act{RecID: id, Text: text, From: "%2", FromPlaced: true, FromKnown: true}); res.Err == "" {
			t.Errorf("an agent's pane: %s ran", id)
		}
		hands, _ := handsTest(t)
		if res := hands.act(context.Background(), fromStokerAct(id, text)); res.Err != noQueueMove {
			t.Errorf("the stoker: %s: %q", id, res.Err)
		}
	}
	// A console's hello makes no person of an agent, here or on another host.
	for _, id := range []string{proto.QueuePrefix + "%1", proto.QueuePlacePrefix + "%1"} {
		a := proto.Act{RecID: id, Text: "9", Console: true, From: "%2", FromPlaced: true, FromKnown: true}
		if strings.HasPrefix(id, proto.QueuePrefix) {
			a.Text = "off"
		}
		if res := s.act(context.Background(), a); res.Err != onlyYouMoveTheQueue {
			t.Errorf("an agent that says it is a console: %s: %q", id, res.Err)
		}
		a.Host = "build-box"
		if res := s.relay(context.Background(), &client{}, a); res.Err != onlyYouMoveTheQueue {
			t.Errorf("the same, for build-box: %s: %q", id, res.Err)
		}
	}
	if p := spotIn(s, "%1"); p.State != mergeq.In || p.Place != 0 {
		t.Errorf("the queue moved: %+v", p)
	}
}

// TestAnUnplacedCallerDoesNotMoveTheQueue: a process in no pane that says it
// is a console could be an agent's. A desk's link is in no pane either, and
// says that the person took the act there.
func TestAnUnplacedCallerDoesNotMoveTheQueue(t *testing.T) {
	s := queueTest(t, "")
	s.PeerPane, s.TTYPane = func(int) string { return "" }, nil
	send := func(h proto.Hello, a proto.Act) string {
		t.Helper()
		c := helloConn(t, s, deadPID, h)
		go func() { _ = c.Send(proto.KindAct, "q", a) }()
		var res proto.Result
		if err := json.Unmarshal(next(t, c, proto.KindResult).Body, &res); err != nil {
			t.Fatal(err)
		}
		return res.Err
	}
	console := proto.Hello{Version: proto.Version, Client: proto.ClientConsole}
	desk := console
	desk.Host, desk.Relay = "desk", true
	off := proto.Act{RecID: proto.QueuePrefix + "%1", Text: "off", Person: true}
	if err := send(console, off); err == "" || spotIn(s, "%1").State != mergeq.In {
		t.Errorf("a process in no pane: %q", err)
	}
	if res := s.relay(context.Background(), &client{}, proto.Act{RecID: off.RecID, Text: "off", Host: "build-box", Console: true, FromKnown: true}); res.Err != onlyYouMoveTheQueue {
		t.Errorf("the same, for build-box: %q", res.Err)
	}
	if err := send(desk, off); err != "" || spotIn(s, "%1").State != "" {
		t.Errorf("the person, at a desk that links here: %q", err)
	}
}

// listedAct is a listed act of device on the session in pane.
func listedAct(t *testing.T, s *Service, device string, a proto.Act) string {
	t.Helper()
	st, _ := s.phoneStateFor(phoneReads{ship: true}, nil, "")
	s.noteListed(st)
	if _, pane, ok := phonePaneActOf(a); ok && a.ID == "" && a.Host == "" {
		x, _ := s.sessionAt(pane)
		a.ID = sample.PhoneID(x)
	}
	res, ok := s.phoneListedAct(context.Background(), device, a)
	if !ok {
		return "not a listed act"
	}
	return res.Err
}

func TestAPhoneQueuesHereOnly(t *testing.T) {
	s := queueTest(t, "")
	off := proto.Act{RecID: proto.QueuePrefix + "%1", Text: "off"}
	if err := listedAct(t, s, pocketDevice, off); err != notPaired {
		t.Errorf("a phone that is not paired: %q", err)
	}
	pairPocket(t, s.Home)
	if err := listedAct(t, s, pocketDevice, proto.Act{RecID: off.RecID, Text: "off", Host: "build-box", ID: "x"}); err != phoneOnThisMachine {
		t.Errorf("a session of build-box: %q", err)
	}
	if spotIn(s, "%1").State != mergeq.In {
		t.Error("a refused act moved the queue")
	}
	if err := listedAct(t, s, pocketDevice, off); err != "" || spotIn(s, "%1").State != "" {
		t.Errorf("a paired phone: %q", err)
	}
	if prefix, _ := phonePaneAct(proto.QueuePlacePrefix+"%3", true); prefix != proto.QueuePlacePrefix {
		t.Error("a place in the queue is not passed on to build-box")
	}
}

// appRows is a phone's snapshot in one line for each session.
func appRows(t *testing.T, s *Service, reads []string) map[string]proto.PhoneSession {
	t.Helper()
	pairPocket(t, s.Home)
	var rows []proto.PhoneSession
	if err := json.Unmarshal(firstSnapshot(t, s, proto.Hello{Version: proto.Version, Client: proto.ClientPhone, Device: pocketDevice, Reads: reads})["sessions"], &rows); err != nil {
		t.Fatal(err)
	}
	out := map[string]proto.PhoneSession{}
	for _, r := range rows {
		out[r.Name] = r
	}
	return out
}

func TestAnAppThatReadsShipGetsTheGroup(t *testing.T) {
	s := queueTest(t, "")
	knows := []string{proto.ReadReview, proto.ReadChat, proto.ReadShip}
	web := appRows(t, s, knows)["kindle-web"]
	if web.Group != "SHIP" || web.Dot != "d" || web.Ship == nil || *web.Ship != (proto.PhoneShip{N: 1, Number: 214, Word: "merge?", Open: 1, Can: true, First: true}) {
		t.Errorf("kindle-web: %s, dot %q, %+v", web.Group, web.Dot, web.Ship)
	}
	if api := appRows(t, s, knows)["hearth-api"]; api.Ship != nil {
		t.Errorf("hearth-api, out of the queue: %+v", api.Ship)
	}
	s.mu.Lock()
	s.cur.Reviews = []review.Summary{{Session: "kindle-web", Pane: "%1", State: "waits"}}
	s.spotsLocked()
	s.mu.Unlock()
	if web := appRows(t, s, knows)["kindle-web"]; web.Group != "NEEDS YOU" {
		t.Errorf("with a review card: %s", web.Group)
	}
}

// TestAnOlderAppGetsTodaysGroups: an app whose hello does not name ship gets
// the very list of a service with no queue.
func TestAnOlderAppGetsTodaysGroups(t *testing.T) {
	list := func(queue bool, idle time.Duration) string {
		s := queueTest(t, "")
		if !queue {
			s.MergeQ = nil
		}
		web := numbered("1", deadPID)
		web.Name, web.Idle = "kindle-web", idle
		s.publish(sample.Snapshot{At: t0Queue, Sessions: []sample.Session{web}}, func(state.Doc) {})
		s.Hook(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%1", At: t0Queue})
		reportShips(s, readyShip("s1", 214))
		st, ok := s.phoneStateFor(phoneReads{reviews: true}, nil, "")
		if !ok {
			t.Fatal("no state")
		}
		b, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for name, idle := range map[string]time.Duration{"today": time.Minute, "a day later": 26 * time.Hour} {
		with, without := list(true, idle), list(false, idle)
		if with != without || strings.Contains(with, "SHIP") {
			t.Errorf("%s:\n%s\nwant\n%s", name, with, without)
		}
		if want := map[string]string{"today": "NEEDS YOU", "a day later": "QUIET"}[name]; !strings.Contains(with, `"group":"`+want+`"`) {
			t.Errorf("%s: not in %s: %s", name, want, with)
		}
	}
}

// TestTwoAppsSettleApart: a new order waits until it is still, for each kind
// of app. With one drawn order for both, each snapshot of one kind put rows
// in and out of SHIP, and the other kind's rows jumped.
func TestTwoAppsSettleApart(t *testing.T) {
	s := queueTest(t, "")
	list := func(flint, wick float64) {
		web, a, b := numbered("1", deadPID), numbered("2", deadPID+1), numbered("3", deadPID+2)
		web.Name, a.Name, b.Name, a.Use, b.Use = "kindle-web", "flint-auth", "wick-mobile", flint, wick
		publishSessions(s, nil, web, a, b)
	}
	order := func(r phoneReads) string {
		st, _ := s.phoneStateFor(r, nil, "")
		var out []string
		for _, x := range st.Sessions {
			if x.Name != "kindle-web" {
				out = append(out, x.Name)
			}
		}
		return strings.Join(out, " ")
	}
	list(9, 1)
	knows, older := phoneReads{ship: true}, phoneReads{}
	for _, r := range []phoneReads{knows, older} {
		if got := order(r); got != "flint-auth wick-mobile" {
			t.Fatalf("%+v: %s", r, got)
		}
	}
	list(1, 9)
	for range 2 {
		for _, r := range []phoneReads{knows, older} {
			if got := order(r); got != "flint-auth wick-mobile" {
				t.Errorf("%+v: the new order shows at once: %s", r, got)
			}
		}
	}
}

// TestTwoSessionsWithOnePid: a machine that says two sessions with one pid
// stops no list: the spot of the one is not read for the other.
func TestTwoSessionsWithOnePid(t *testing.T) {
	web, api := numbered("1", deadPID), numbered("2", deadPID)
	web.Ship = &sample.ShipSpot{State: mergeq.In, Repo: "o/web", Number: 214, Can: true}
	box := proto.State{}
	box.Sessions = []sample.Session{web, api}
	st := phoneList(proto.PhoneHost{Name: "desk"}, state.Doc{}, []proto.HostLink{{Name: "build-box", Status: linkLive, State: &box}})
	for _, x := range st.Sessions {
		if (x.Ship != nil) != (x.Group == "SHIP") {
			t.Errorf("%s in %s: %+v", x.Name, x.Group, x.Ship)
		}
	}
	if len(st.Sessions) != 2 {
		t.Errorf("%d rows", len(st.Sessions))
	}
}

var t0Queue = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

// TestTheReasonFollowsTheSpot: why a session rests names the pull request of
// its place, after a sample as after a reading.
func TestTheReasonFollowsTheSpot(t *testing.T) {
	s := queueTest(t, "")
	late := readyShip("s1", 219)
	late.CanMerge, late.Merge, late.OnlyBehind, late.Kind, late.Word = false, nil, true, ships.Stuck, "behind"
	reason := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return fmt.Sprint(s.cur.Reasons)
	}
	reportShips(s, late, readyShip("s1", 214))
	want := reason()
	if !strings.Contains(want, "214") {
		t.Fatalf("after a reading: %s", want)
	}
	for range 2 {
		sampleQueue(s)
		if got := reason(); got != want {
			t.Errorf("after a sample: %s, want %s", got, want)
		}
	}
}
