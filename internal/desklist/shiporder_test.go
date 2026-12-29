package desklist

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func in(p sample.ShipSpot) func(*sample.Session) {
	p.State = mergeq.In
	return func(x *sample.Session) { x.Ship = &p }
}

func broken(p sample.ShipSpot) func(*sample.Session) {
	p.State = mergeq.Failed
	return func(x *sample.Session) { x.Ship = &p }
}

func both(mods ...func(*sample.Session)) func(*sample.Session) {
	return func(x *sample.Session) {
		for _, m := range mods {
			m(x)
		}
	}
}

// TestShipGroup: the group of a session that the merge queue speaks for.
func TestShipGroup(t *testing.T) {
	ready := in(sample.ShipSpot{Number: 214, Can: true})
	red, wasIn := broken(sample.ShipSpot{Number: 214}), broken(sample.ShipSpot{Number: 214, Was: true})
	for name, c := range map[string]groupCase{
		"ready":                                {mod: ready, want: "SHIP"},
		"ready, its turn ended":                {mod: ready, wait: finished, want: "SHIP"},
		"ready, a reminder of its turn":        {mod: ready, wait: reminder, want: "SHIP"},
		"ready, a question":                    {mod: ready, wait: question, want: "NEEDS YOU"},
		"ready, a permission":                  {mod: ready, wait: permit, want: "NEEDS YOU"},
		"ready, a drawn menu":                  {mod: both(ready, atMenu), want: "NEEDS YOU"},
		"ready, its own report of a wait":      {mod: both(ready, reports), want: "NEEDS YOU"},
		"ready, a review card or a go waits":   {mod: in(sample.ShipSpot{Number: 214, Can: true, Asks: true}), want: "NEEDS YOU"},
		"ready, a question of another day":     {mod: both(ready, cold), wait: question, want: "NEEDS YOU"},
		"ready, it works":                      {mod: both(ready, busy), want: "WORKING"},
		"ready, its subagents work":            {mod: both(ready, inAgents), want: "WORKING"},
		"ready, held":                          {mod: ready, held: true, want: "HELD"},
		"ready since yesterday":                {mod: both(ready, cold), want: "SHIP"},
		"ready, its limit stopped it":          {mod: both(ready, stopped), want: "SHIP"},
		"ready, a shell of it runs":            {mod: both(ready, shell), want: "SHIP"},
		"ready, in a shell":                    {mod: both(ready, inShell), want: "SHIP"},
		"failed":                               {mod: red, want: "NEEDS YOU"},
		"failed, it works":                     {mod: both(red, busy), want: "WORKING"},
		"failed, a shell of it runs":           {mod: both(red, shell), want: "WORKING"},
		"failed, in a shell":                   {mod: both(red, inShell), want: "WORKING"},
		"failed yesterday, never in the queue": {mod: both(red, cold), want: "QUIET"},
		"failed yesterday, from the queue":     {mod: both(wasIn, cold), want: "NEEDS YOU"},
		"failed, its limit stopped it":         {mod: both(wasIn, stopped), want: "NEEDS YOU"},
		"out of the queue, its turn ended":     {mod: func(x *sample.Session) { x.Ship = &sample.ShipSpot{} }, wait: finished, want: "NEEDS YOU"},
		"out of the queue, at rest":            {mod: func(x *sample.Session) { x.Ship = &sample.ShipSpot{} }, want: "QUIET"},
	} {
		if got := c.group(t); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// waiting is a session of the queue on host.
type waiting struct {
	host, name string
	spot       sample.ShipSpot
	mod        func(*sample.Session)
}

// shipRows builds the list of ws, given in the order at, and is the rows of
// SHIP.
func shipRows(ws []waiting, at []int) []Row {
	var hosts []HostState
	for _, i := range at {
		w := ws[i]
		x := sample.Session{Name: w.name, SessionID: w.host + w.name, PID: 5_000_001 + i, Status: "idle", Idle: time.Minute}
		w.spot.State = mergeq.In
		if w.spot.Repo == "" {
			w.spot.Repo = "o/web"
		}
		if w.spot.Number == 0 {
			w.spot.Number = 1000 + i
		}
		x.Ship = &w.spot
		if w.mod != nil {
			w.mod(&x)
		}
		h := slices.IndexFunc(hosts, func(h HostState) bool { return h.Name == w.host })
		if h < 0 {
			h, hosts = len(hosts), append(hosts, HostState{Name: w.host})
		}
		hosts[h].State.Sessions = append(hosts[h].State.Sessions, x)
	}
	slices.SortFunc(hosts, func(a, b HostState) int { return strings.Compare(b.Name, a.Name) }) // desk first
	rows, _ := Build(Input{Hosts: hosts})
	return slices.DeleteFunc(rows, func(r Row) bool { return r.Group != Ship })
}

func names(rows []Row) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Session.Name)
	}
	return strings.Join(out, " ")
}

// ordered checks that ws come out in the order given, however they go in.
func ordered(t *testing.T, name string, ws []waiting) {
	t.Helper()
	var want []string
	for _, w := range ws {
		want = append(want, w.name)
	}
	for range 40 {
		at := rand.Perm(len(ws))
		if got := names(shipRows(ws, at)); got != strings.Join(want, " ") {
			t.Errorf("%s, given as %v: %s, want %s", name, at, got, strings.Join(want, " "))
			return
		}
	}
}

func can(mod func(*sample.ShipSpot)) sample.ShipSpot {
	p := sample.ShipSpot{Can: true, Ready: t0}
	if mod != nil {
		mod(&p)
	}
	return p
}

func TestShipOrder(t *testing.T) {
	late := sample.ShipSpot{Behind: true, Ready: t0}
	ordered(t, "one row for each rule", []waiting{
		{host: "desk", name: "placed-draft", spot: sample.ShipSpot{Place: 3000}},
		{host: "desk", name: "placed", spot: can(func(p *sample.ShipSpot) { p.Place = 2000 })},
		{host: "desk", name: "base-of-a-stack", spot: func() sample.ShipSpot { p := late; p.On = 219; return p }()},
		{host: "desk", name: "ready-first", spot: can(nil)},
		{host: "desk", name: "ready-later", spot: can(func(p *sample.ShipSpot) { p.Ready = t0.Add(time.Hour) })},
		{host: "desk", name: "behind", spot: late},
		{host: "desk", name: "in-checks", spot: sample.ShipSpot{Number: 5}},
		{host: "desk", name: "deploys", spot: sample.ShipSpot{Going: true, Place: 9000}},
	})
	files := func(min int, fs ...string) sample.ShipSpot {
		return can(func(p *sample.ShipSpot) { p.Files, p.Ready = fs, t0.Add(time.Duration(min)*time.Minute) })
	}
	ordered(t, "the fewest shared files", []waiting{
		{host: "desk", name: "shares-none", spot: files(3, "d.go")},
		{host: "desk", name: "shares-one", spot: files(2, "a.go", "x.go", "y.go")},
		{host: "desk", name: "shares-two", spot: files(1, "a.go", "b.go")},
		{host: "desk", name: "in-checks", spot: sample.ShipSpot{Files: []string{"b.go"}}},
	})
	ordered(t, "files not read yet decide nothing", []waiting{
		{host: "desk", name: "first", spot: files(1, "a.go", "b.go")},
		{host: "desk", name: "second", spot: files(2, "a.go")},
		{host: "desk", name: "third", spot: files(3)},
	})
	// Files compare inside a repository only, and time between them: the
	// rows of web change places with each other, never with the one of api.
	web := func(p sample.ShipSpot) sample.ShipSpot { p.Repo = "o/web"; return p }
	ordered(t, "two repositories", []waiting{
		{host: "desk", name: "web-shares-one", spot: web(files(3, "a.go"))},
		{host: "desk", name: "api", spot: can(func(p *sample.ShipSpot) { p.Repo, p.Files, p.Ready = "o/api", []string{"a.go"}, t0.Add(2*time.Minute) })},
		{host: "desk", name: "web-shares-two", spot: web(files(1, "a.go", "b.go"))},
		{host: "desk", name: "web-in-checks", spot: web(sample.ShipSpot{Files: []string{"b.go", "a.go"}})},
	})
}

func TestShipOrderOverTwoHosts(t *testing.T) {
	ordered(t, "one order over two machines", []waiting{
		{host: "build-box", name: "a", spot: can(func(p *sample.ShipSpot) { p.Place = 9 })},
		{host: "desk", name: "b", spot: can(nil)},
		{host: "build-box", name: "c", spot: can(func(p *sample.ShipSpot) { p.Ready = t0.Add(time.Minute) })},
		{host: "desk", name: "d", spot: can(func(p *sample.ShipSpot) { p.Ready = t0.Add(time.Hour) })},
	})
}

// TestADragInWorkingDoesNotOrderShip: the place in another group and the
// use of a session say nothing of what merges first.
func TestADragInWorkingDoesNotOrderShip(t *testing.T) {
	ordered(t, "ready first", []waiting{
		{host: "desk", name: "first", spot: can(nil)},
		{host: "desk", name: "dragged", spot: can(func(p *sample.ShipSpot) { p.Ready = t0.Add(time.Hour) }),
			mod: func(x *sample.Session) { x.Place, x.Use = 9000, 50 }},
	})
}

func TestShipPlaces(t *testing.T) {
	ws := []waiting{
		{host: "desk", name: "draft", spot: sample.ShipSpot{Number: 9, Place: 9}},
		{host: "desk", name: "stack", spot: can(func(p *sample.ShipSpot) { p.Number, p.On = 214, 219 })},
		{host: "build-box", name: "api", spot: can(func(p *sample.ShipSpot) { p.Number, p.Repo = 7, "o/api" })},
		{host: "desk", name: "later", spot: can(func(p *sample.ShipSpot) { p.Number, p.Ready = 220, t0.Add(time.Hour) })},
		{host: "desk", name: "behind", spot: sample.ShipSpot{Number: 221, Behind: true, Ready: t0}},
		{host: "desk", name: "in-checks", spot: sample.ShipSpot{Number: 222}},
		{host: "desk", name: "deploys", spot: sample.ShipSpot{Number: 200, Going: true}},
	}
	rows := shipRows(ws, []int{6, 5, 4, 3, 2, 1, 0})
	places := ShipPlaces(append([]Row{{Group: Waits}}, rows...))
	for i, want := range []ShipPlace{
		{N: 1, Why: "your order", After: "stack"},
		{N: 2, First: true, Why: "#219 is built on it"},
		{N: 3, First: true, Why: "it was ready first"},
		{N: 4, After: "stack", Why: "it can merge now"},
		{N: 5, After: "stack", Why: "it is only behind"},
		{N: 6, After: "stack", Why: "it cannot merge yet"},
		{N: 7, After: "stack", Why: "its deploy runs"},
	} {
		if got := places[rows[i].Key]; got != want {
			t.Errorf("%s: %+v, want %+v", rows[i].Session.Name, got, want)
		}
	}
	if len(places) != len(rows) {
		t.Errorf("%d places for %d rows", len(places), len(rows))
	}
	alone := shipRows(ws[1:2], []int{0})
	if got := ShipPlaces(alone)[alone[0].Key]; got != (ShipPlace{N: 1, First: true, Why: "#219 is built on it"}) {
		t.Errorf("alone: %+v", got)
	}
}

// TestAChainMemberInShipStandsAlone: it leaves the block of its chain, as a
// held one does, and moves none of the others.
func TestAChainMemberInShipStandsAlone(t *testing.T) {
	doc := state.Doc{}
	var members []chains.Member
	for i, name := range []string{"a", "b", "c"} {
		x := sample.Session{Name: name, SessionID: name, PID: 5_000_001 + i, Status: "idle", Idle: time.Minute}
		if name == "b" {
			in(sample.ShipSpot{Number: 214, Can: true})(&x)
		}
		doc.Sessions = append(doc.Sessions, x)
		members = append(members, chains.Member{SessionID: name})
	}
	doc.Chains = &state.ChainsView{Chains: []chains.Chain{{ID: "c1", Name: "login", Members: members}}}
	rows, ix := Build(Input{Hosts: []HostState{{Name: "desk", State: proto.State{Doc: doc}}}})
	for _, r := range rows {
		want := map[string]Row{"a": {Group: Quiet, Chain: "c1"}, "b": {Group: Ship, Tag: "c1"}, "c": {Group: Quiet, Chain: "c1"}}[r.Session.Name]
		if r.Group != want.Group || r.Chain != want.Chain || r.Tag != want.Tag {
			t.Errorf("%s: %s, chain %q, tag %q", r.Session.Name, GroupNames[r.Group], r.Chain, r.Tag)
		}
	}
	if b, ok := ix.BlockOf(ChainKey{"desk", "c1"}); !ok || len(b.Members) != 2 || b.Steps != 3 {
		t.Errorf("the block: %+v %v", b, ok)
	}
}

// TestSettleHoldsTheNumbers: the numbers are of the rows as they are drawn.
func TestSettleHoldsTheNumbers(t *testing.T) {
	row := func(pid int, p sample.ShipSpot) Row {
		return Row{Key: Key{"desk", pid}, Group: Ship, Session: sample.Session{PID: pid, Ship: &p}}
	}
	a, b := row(1, can(nil)), row(2, can(nil))
	var st Settle
	st.Apply([]Row{a, b}, t0)
	drawn, wait := st.Apply([]Row{b, a}, at(time.Second))
	if wait == 0 || drawn[0].Key != a.Key || ShipPlaces(drawn)[a.Key].N != 1 || ShipPlaces(drawn)[b.Key].N != 2 {
		t.Errorf("a new order shows at once, or its numbers do: %v", order(drawn))
	}
	if drawn, _ = st.Apply([]Row{b, a}, at(5*time.Second)); drawn[0].Key != b.Key {
		t.Errorf("the new order never shows: %v", order(drawn))
	}
	// The person's own place, and a row that enters or leaves SHIP, are at once.
	placed := row(1, can(func(p *sample.ShipSpot) { p.Place = 5 }))
	if drawn, _ = st.Apply([]Row{placed, b}, at(6*time.Second)); drawn[0].Key != a.Key {
		t.Errorf("an own place waits: %v", order(drawn))
	}
	gone := b
	gone.Group = Quiet
	if drawn, _ = st.Apply([]Row{placed, gone}, at(7*time.Second)); drawn[1].Group != Quiet {
		t.Errorf("a row that left SHIP stays: %v", order(drawn))
	}
	if drawn, _ = st.Apply([]Row{placed, b}, at(8*time.Second)); drawn[1].Group != Ship {
		t.Errorf("a row that enters SHIP waits: %v", order(drawn))
	}
}

// TestAHeadInShipStandsAlone: a chain stoker's agent can drive a pull
// request too. It took its whole chain to SHIP, rows with no spot among
// them, and the list stopped the service.
func TestAHeadInShipStandsAlone(t *testing.T) {
	in := twoHosts(t)
	i := slices.IndexFunc(in.Hosts[0].State.Sessions, func(s sample.Session) bool { return s.Name == "stoker-s1" })
	if i < 0 {
		t.Fatal("no stoker agent on desk")
	}
	x := &in.Hosts[0].State.Sessions[i]
	x.Permits, x.Asks, x.Busy, x.Status = false, false, false, "idle"
	x.Ship = &sample.ShipSpot{State: mergeq.In, Number: 214, Can: true}
	in.Hosts[0].State.Queue = nil
	before, _ := Build(twoHosts(t))
	rows, _ := Build(in)
	if len(rows) != len(before) {
		t.Errorf("%d rows, want %d", len(rows), len(before))
	}
	for _, r := range rows {
		if (r.Group == Ship) != (r.Session.Ship != nil) {
			t.Errorf("%s is in %s", r.Session.Name, GroupNames[r.Group])
		}
	}
}

// TestAnOldReadingDoesNotBlock: a row that cannot merge now, as GitHub was
// not read there, is not the first of its repository.
func TestAnOldReadingDoesNotBlock(t *testing.T) {
	rows := shipRows([]waiting{
		{name: "stale", host: "build-box", spot: can(func(p *sample.ShipSpot) { p.Number, p.Old, p.Place = 214, t0, 10 })},
		{name: "fresh", host: "desk", spot: can(func(p *sample.ShipSpot) { p.Number = 219 })},
	}, []int{0, 1})
	at := ShipPlaces(rows)
	if got := names(rows); got != "stale fresh" {
		t.Fatal(got)
	}
	if at[rows[0].Key].First || !at[rows[1].Key].First || at[rows[1].Key].After != "" {
		t.Errorf("stale %+v, fresh %+v", at[rows[0].Key], at[rows[1].Key])
	}
}

// TestOnePullRequestSharesNothingWithItself: two machines can list the same
// one.
func TestOnePullRequestSharesNothingWithItself(t *testing.T) {
	files := func(n int, at time.Duration, fs ...string) sample.ShipSpot {
		return can(func(p *sample.ShipSpot) { p.Number, p.Files, p.Ready = n, fs, t0.Add(at) })
	}
	rows := shipRows([]waiting{
		{name: "here", host: "desk", spot: files(214, 0, "a.go", "b.go")},
		{name: "there", host: "build-box", spot: files(214, 0, "a.go", "b.go")},
		{name: "x", host: "desk", spot: files(219, time.Minute, "c.go")},
		{name: "y", host: "desk", spot: files(220, 2*time.Minute, "c.go")},
	}, []int{0, 1, 2, 3})
	if got := names(rows); got != "here there x y" {
		t.Error(got)
	}
}

// TestTheReasonIsTheRule: a row that another repository's row follows still
// says that its files put it there.
func TestTheReasonIsTheRule(t *testing.T) {
	files := func(repo string, n int, at time.Duration, fs ...string) sample.ShipSpot {
		return can(func(p *sample.ShipSpot) { p.Repo, p.Number, p.Files, p.Ready = repo, n, fs, t0.Add(at) })
	}
	rows := shipRows([]waiting{
		{name: "two", host: "desk", spot: files("o/web", 1, 0, "a.go", "b.go")},
		{name: "api", host: "desk", spot: files("o/api", 2, time.Minute, "z.go")},
		{name: "one", host: "desk", spot: files("o/web", 3, 2*time.Minute, "a.go")},
		{name: "last", host: "desk", spot: files("o/web", 4, 3*time.Minute, "b.go", "a.go", "c.go")},
	}, []int{0, 1, 2, 3})
	if got := names(rows); got != "one api two last" {
		t.Fatal(got)
	}
	at := ShipPlaces(rows)
	if why := at[rows[0].Key].Why; why != "it shares the fewest files" {
		t.Errorf("the first: %s", why)
	}
}
