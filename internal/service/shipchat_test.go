package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
)

// chatShipOf is the Ship part that a phone's sidebar gets of the session in
// pane.
func chatShipOf(t *testing.T, s *Service, pane, text string) *proto.ChatShip {
	t.Helper()
	x, _ := s.sessionAt(pane)
	res := s.chatAct(t.Context(), &client{phone: true}, pocketDevice, proto.Act{RecID: proto.ChatDestinationsAct, ID: sample.PhoneID(x), Text: text})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	var d proto.ChatDestinations
	if err := json.Unmarshal(res.Body, &d); err != nil {
		t.Fatal(err)
	}
	return d.Ship
}

func TestDestinationsSayTheShip(t *testing.T) {
	s, _ := mergeTest(t)
	first := readyShip("s1", 214)
	first.Base, first.Checks = "main", ships.Checks{Total: 30, Completed: 30}
	second := readyShip("s2", 219)
	second.Untested = true
	reportShips(s, first, second)
	drawForPhone(s)
	want := proto.ChatShip{In: true, Place: 1, Why: "it was ready first", Repo: "o/kindle-web", Number: 214, Title: "Export", Base: "main", Head: "abc",
		Word: "merge?", Checks: "30 checks passed", Can: true, First: true}
	if got := chatShipOf(t, s, "%1", proto.ChatFull); got == nil || *got != want {
		t.Errorf("the first:\n%+v, want\n%+v", got, want)
	}
	if got := chatShipOf(t, s, "%2", proto.ChatFull); got == nil || got.Place != 2 || got.First || got.After != "kindle-web" || got.Checks != "No check ran on it" {
		t.Errorf("the second: %+v", got)
	}
	if got := chatShipOf(t, s, "%1", ""); got != nil {
		t.Errorf("an answer that is not full: %+v", got)
	}
	queueAct(s, "%1", "off")
	drawForPhone(s)
	if got := chatShipOf(t, s, "%1", proto.ChatFull); got == nil || got.In || !got.CanAdd || got.Can || got.Place != 0 {
		t.Errorf("taken out: %+v", got)
	}
	reportShips(s, first)
	if got := chatShipOf(t, s, "%2", proto.ChatFull); got == nil || got.In || got.CanAdd {
		t.Errorf("no pull request: %+v", got)
	}
	red := redShip("s2", 219, 71)
	red.Repo = first.Repo
	reportShips(s, first, red)
	if got := chatShipOf(t, s, "%2", proto.ChatFull); got == nil || got.Failed != "test" || got.Can {
		t.Errorf("a failed check: %+v", got)
	}
	old := first
	old.Merge, old.Old = nil, t0Queue
	reportShips(s, old)
	queueAct(s, "%1", "on")
	drawForPhone(s)
	if got := chatShipOf(t, s, "%1", proto.ChatFull); got == nil || got.Can || !got.Old.Equal(t0Queue) {
		t.Errorf("an old reading: %+v", got)
	}
	s.MergeQ = nil
	sampleQueue(s)
	if got := chatShipOf(t, s, "%1", proto.ChatFull); got != nil {
		t.Errorf("no queue: %+v", got)
	}
}

// TestTheDeskSaysThePlaceOfAnotherMachine: the order is the desk's. build-box
// knows only its own sessions, and what it says of the order goes.
func TestTheDeskSaysThePlaceOfAnotherMachine(t *testing.T) {
	s, _ := mergeTest(t)
	far := numbered("7", deadPID+9)
	far.Name = "spark-docs"
	sh := readyShip(far.SessionID, 300)
	sh.Session.Pane = far.Pane
	far.Ship = &sample.ShipSpot{State: mergeq.In, Repo: sh.Repo, Number: 300, Can: true, Ready: time.Now().Add(time.Hour), Open: 1, Head: "abc", Word: "merge?"}
	box := proto.State{Doc: state.Doc{Ships: &ships.Report{Ships: []ships.Ship{sh}}}}
	box.Sessions = []sample.Session{far}
	links := []proto.HostLink{{Name: "build-box", Status: linkLive, State: &box}}
	s.mu.Lock()
	phoneListSettled(proto.PhoneHost{Name: s.hostName()}, s.cur, links, func(rows []desklist.Row) []desklist.Row { s.shipRows = rows; return rows })
	s.mu.Unlock()
	body, _ := json.Marshal(proto.ChatDestinations{Pane: far.Pane, State: "rests", Ship: &proto.ChatShip{In: true, Place: 1, First: true}})
	res := s.withShip(proto.Result{Body: body}, "build-box", far, &box)
	var d proto.ChatDestinations
	if err := json.Unmarshal(res.Body, &d); err != nil {
		t.Fatal(err)
	}
	if d.State != "rests" || d.Ship == nil || d.Ship.Place != 3 || d.Ship.First || d.Ship.After != "kindle-web" || d.Ship.Number != 300 {
		t.Errorf("%+v, ship %+v", d, d.Ship)
	}
}

// TestTheSidebarSaysWhenItIsBack: a session of the queue that stands in
// another group says what brings it back.
func TestTheSidebarSaysWhenItIsBack(t *testing.T) {
	clash := readyShip("s1", 219)
	clash.CanMerge, clash.Merge, clash.Kind, clash.Word = false, nil, ships.Stuck, "conflicts"
	for want, before := range map[string]func(*Service){
		"Back in SHIP when it rests": func(s *Service) {
			web := numbered("1", deadPID)
			web.Name, web.Busy, web.Status = "kindle-web", true, "busy"
			publishSessions(s, nil, web)
		},
		"Back in SHIP when nothing of it waits for you": func(s *Service) {
			web := numbered("1", deadPID)
			web.Name, web.Permits, web.Reported = "kindle-web", true, true
			publishSessions(s, nil, web)
		},
		"Back in SHIP when #219 is repaired: conflicts": func(s *Service) { reportShips(s, readyShip("s1", 214), clash) },
	} {
		s, _ := mergeTest(t)
		before(s)
		drawForPhone(s)
		if got := chatShipOf(t, s, "%1", proto.ChatFull); got == nil || !got.In || got.Place != 0 || got.Back != want {
			t.Errorf("%+v, want %q", got, want)
		}
	}
}
