package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

func ember() sample.Session {
	return sample.Session{PID: 11, Start: 5, Pane: "%4", Name: "ember", SessionID: "s2", Status: "idle"}
}

func ash() sample.Session {
	return sample.Session{PID: 21, Start: 7, Pane: "%7", Name: "ash", SessionID: "s7", Status: "idle"}
}

// phoneRig is a desk running desk's sessions and build-box running box's,
// linked as relayRig links them. The desk keeps holds and records what
// its actions ran; its clock runs off by skew.
type phoneRig struct {
	*relay
	deskRan     *ran
	boxRan      *ran
	deskScreens *captureOf
	skew        atomic.Int64
	// dialErr, when set, fails each dial of build-box from then on.
	dialErr atomic.Pointer[error]
}

// failDials fails each next dial of build-box with err.
func (p *phoneRig) failDials(err error) { p.dialErr.Store(&err) }

type ran struct {
	mu   sync.Mutex
	argv [][]string
}

func (r *ran) run(argv []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.argv = append(r.argv, argv)
	return nil
}

func (r *ran) all() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.argv)
}

func newPhoneRig(t *testing.T, desk []sample.Session, box ...sample.Session) *phoneRig {
	t.Helper()
	p := &phoneRig{relay: &relay{screens: &captureOf{screens: map[string]string{}}}, deskRan: &ran{}, boxRan: &ran{},
		deskScreens: &captureOf{screens: map[string]string{}}}
	r := p.relay
	for _, s := range box {
		r.screens.screens[s.Pane] = idleScreen
	}
	r.box, _ = holdsTest(t, box...)
	r.box.Host = "build-box"
	r.box.Capture = r.screens.capture
	r.box.Actions.Run = p.boxRan.run
	r.box.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: box} }
	boxCtx := run(t, r.box)

	r.desk, _ = holdsTest(t, desk...)
	r.desk.Host = "desk"
	r.desk.Home = t.TempDir()
	r.desk.Actions.Run = p.deskRan.run
	for _, s := range desk {
		p.deskScreens.screens[s.Pane] = idleScreen
	}
	r.desk.Capture = p.deskScreens.capture
	r.desk.Now = func() time.Time { return time.Now().Add(time.Duration(p.skew.Load())) }
	r.desk.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: desk} }
	r.desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(r.desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.desk.DialHost = func(_ context.Context, host string) (transport.Conn, error) {
		if host != "build-box" {
			t.Errorf("dialed %q", host)
		}
		if err := p.dialErr.Load(); err != nil {
			return nil, *err
		}
		a, b := net.Pipe()
		boxEnd := transport.NewConn(b)
		r.mu.Lock()
		r.links = append(r.links, boxEnd)
		r.mu.Unlock()
		go r.box.Handle(boxCtx, boxEnd) //nolint:errcheck // ends with the test
		return transport.NewConn(a), nil
	}
	r.ctx = run(t, r.desk)
	eventually(t, "build-box live", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "live" && st[0].State != nil
	})
	return p
}

// phoneReader is a paired phone on the desk: it keeps what the desk sends.
type phoneReader struct {
	c         transport.Conn
	mu        sync.Mutex
	snapshots []proto.PhoneState
	results   map[string]proto.Result
	opened    map[string]proto.PaneOpened
	envs      []proto.Envelope
}

func phoneOn(t *testing.T, s *Service) *phoneReader {
	t.Helper()
	return readPhone(helloOver(t, s, 0, proto.Hello{Client: proto.ClientPhone, Device: phone}))
}

func readPhone(c transport.Conn) *phoneReader {
	p := &phoneReader{c: c, results: map[string]proto.Result{}, opened: map[string]proto.PaneOpened{}}
	go func() {
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			p.mu.Lock()
			switch env.Kind {
			case proto.KindSnapshot:
				var st proto.PhoneState
				if json.Unmarshal(env.Body, &st) == nil {
					p.snapshots = append(p.snapshots, st)
				}
			case proto.KindResult:
				var res proto.Result
				if json.Unmarshal(env.Body, &res) == nil {
					p.results[env.ID] = res
				}
			case proto.KindOpened:
				var o proto.PaneOpened
				if json.Unmarshal(env.Body, &o) == nil {
					p.opened[env.ID] = o
				}
			default:
				p.envs = append(p.envs, env)
			}
			p.mu.Unlock()
		}
	}()
	return p
}

// sees waits until a snapshot lists the session id on host.
func (p *phoneReader) sees(t *testing.T, host, id string) {
	t.Helper()
	eventually(t, host+" lists "+id, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, st := range p.snapshots {
			if slices.ContainsFunc(st.Sessions, func(s proto.PhoneSession) bool { return s.Host == host && s.ID == id }) {
				return true
			}
		}
		return false
	})
}

// settles waits until the desk sends p no snapshot for a while: the last
// one listed its rows.
func (p *phoneReader) settles(t *testing.T) {
	t.Helper()
	count := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.snapshots)
	}
	n, quiet := count(), 0
	eventually(t, "the snapshots settle", func() bool {
		time.Sleep(20 * time.Millisecond)
		if m := count(); m != n {
			n, quiet = m, 0
			return false
		}
		quiet++
		return quiet >= 10
	})
}

func (p *phoneReader) act(t *testing.T, id string, a proto.Act) proto.Result {
	t.Helper()
	if err := p.c.Send(proto.KindAct, id, a); err != nil {
		t.Fatal(err)
	}
	var res proto.Result
	eventually(t, "the result of "+id, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		var ok bool
		res, ok = p.results[id]
		return ok
	})
	return res
}

func (p *phoneReader) open(t *testing.T, id string, o proto.PaneOpen) proto.PaneOpened {
	t.Helper()
	if err := p.c.Send(proto.KindOpen, id, o); err != nil {
		t.Fatal(err)
	}
	var got proto.PaneOpened
	eventually(t, "the opened of "+id, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		var ok bool
		got, ok = p.opened[id]
		return ok
	})
	return got
}

// heldOn is the holds of s's sessions by id.
func heldOn(s *Service) map[string]holds.Hold {
	out := map[string]holds.Hold{}
	for _, h := range s.State().Holds {
		out[h.SessionID] = h
	}
	return out
}

func TestPhoneOpensOnlyListedSessions(t *testing.T) {
	r := newPhoneRig(t, nil, flint(), ember())
	p := phoneOn(t, r.desk)
	fid, eid := sample.PhoneID(flint()), sample.PhoneID(ember())
	p.sees(t, "build-box", fid)
	p.sees(t, "build-box", eid)

	never := sample.PhoneID(sample.Session{Pane: "%9", PID: 77, Start: 1})
	for i, o := range []proto.PaneOpen{
		{ID: never, Host: "build-box", Cols: 40, Rows: 20},
		{ID: fid, Host: "evil", Cols: 40, Rows: 20},
		{ID: fid, Host: "-oProxyCommand=x", Cols: 40, Rows: 20},
		{ID: "../../etc", Host: "build-box", Cols: 40, Rows: 20},
	} {
		if got := p.open(t, "o"+string(rune('a'+i)), o); got.Code != proto.CodeNotListed || got.Stream != "" || got.Snapshot != nil {
			t.Errorf("open %+v: %+v, want notlisted", o, got)
		}
	}
	if n := r.dials(); n != 1 {
		t.Fatalf("the desk dialed %d times, want its one link", n)
	}

	// ember ends on build-box: listed, and gone.
	r.box.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{flint()}}, func(state.Doc) {})
	eventually(t, "the desk sees ember end", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].State != nil && len(st[0].State.Sessions) == 1
	})
	if got := p.open(t, "gone", proto.PaneOpen{ID: eid, Host: "build-box", Cols: 40, Rows: 20}); got.Code != proto.CodeGone {
		t.Fatalf("a listed id that ended: %+v, want gone", got)
	}
	// A day on, the desk listed ember too long ago.
	r.skew.Store(int64(24*time.Hour + time.Minute))
	if got := p.open(t, "old", proto.PaneOpen{ID: eid, Host: "build-box", Cols: 40, Rows: 20}); got.Code != proto.CodeNotListed {
		t.Fatalf("an id listed over 24 h ago: %+v, want notlisted", got)
	}
}

func TestPhoneActsStayInTheAllowList(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash()}, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	p.sees(t, "desk", sample.PhoneID(ash()))

	for i, a := range []proto.Act{
		{RecID: proto.KeysPrefix + "%3", Text: "Enter", Confirm: "y", Host: "build-box"},
		{RecID: proto.WatchPrefix + "%3", Host: "build-box"},
		{RecID: proto.WatchPrefix, Viewer: "v1", Host: "build-box"}, // relay-forget
		{RecID: redialPrefix + "build-box"},
		{RecID: redialPrefix + "build-box", Host: "build-box"},
		{RecID: "release:%3", Host: "build-box"},
		{RecID: "release-all", Host: "build-box"},
		{RecID: "message:%3", Text: "go on", Confirm: "y", Host: "build-box"},
		{RecID: proto.PastePrefix + "%3", Text: "rm -rf /", Confirm: "y", Host: "build-box"},
		{RecID: "stoker:start", Host: "build-box"},
		{RecID: "door:update", Host: "build-box"},
		{RecID: menuPrefix + "%3", Host: "build-box"},
		{RecID: proto.KeysPrefix + "%7", Text: "Enter", Confirm: "y"},
		{RecID: proto.WatchPrefix + "%7"},
		{RecID: "release:%7"},
		{RecID: menuPrefix + "%7"},
	} {
		if res := p.act(t, "r"+string(rune('a'+i)), a); res.Err != phoneOnlyPicks {
			t.Errorf("%s on %q: %+v, want the phone's refusal", a.RecID, a.Host, res)
		}
	}

	for i, a := range []proto.Act{
		{RecID: "park:%9", Text: "on", Host: "build-box"},
		{RecID: "park:%3", Text: "on", Host: "evil"},
		{RecID: "park:%3", Text: "on", Host: "-oProxyCommand=x"},
		{RecID: "snooze:%9", Text: "15m", Host: "build-box"},
		{RecID: "kill:%9", Confirm: "y", Text: KillAnyway, Host: "build-box"},
		{RecID: "park:%3", Text: "on"}, // %3 is build-box's, not the desk's
		{RecID: "kill:%8", Confirm: "y"},
	} {
		if res := p.act(t, "n"+string(rune('a'+i)), a); res.Err != notOnList {
			t.Errorf("%s on %q: %+v, want not on the list", a.RecID, a.Host, res)
		}
	}
	if n := r.dials(); n != 1 {
		t.Fatalf("the desk dialed %d times, want its one link", n)
	}
	if h := heldOn(r.box); len(h) != 0 {
		t.Fatalf("refused acts held %+v on build-box", h)
	}
	if h := heldOn(r.desk); len(h) != 0 {
		t.Fatalf("refused acts held %+v on the desk", h)
	}
	if got := append(r.boxRan.all(), r.deskRan.all()...); len(got) != 0 {
		t.Fatalf("refused acts ran %q", got)
	}

	if res := p.act(t, "p", proto.Act{RecID: "park:%3", Text: "on", Host: "build-box", ID: sample.PhoneID(flint())}); res.Err != "" {
		t.Fatalf("a phone's hold on build-box: %+v", res)
	}
	if h, ok := heldOn(r.box)["s1"]; !ok || h.By != holds.ByYou {
		t.Fatalf("build-box holds %+v", heldOn(r.box))
	}
	if res := p.act(t, "s", proto.Act{RecID: "snooze:%3", Text: "15m", Host: "build-box", ID: sample.PhoneID(flint())}); res.Err != "" {
		t.Fatalf("a phone's snooze on build-box: %+v", res)
	}
	if h := heldOn(r.box)["s1"]; h.Until.IsZero() {
		t.Fatalf("the snooze has no end: %+v", h)
	}
	if res := p.act(t, "k", proto.Act{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())}); res.Err != "" {
		t.Fatalf("a phone's kill on build-box: %+v", res)
	}
	if got := r.boxRan.all(); len(got) == 0 {
		t.Fatal("the kill ran nothing on build-box")
	}

	if res := p.act(t, "lp", proto.Act{RecID: "park:%7", Text: "on", ID: sample.PhoneID(ash())}); res.Err != "" {
		t.Fatalf("a phone's hold on the desk: %+v", res)
	}
	if _, ok := heldOn(r.desk)["s7"]; !ok {
		t.Fatalf("the desk holds %+v", heldOn(r.desk))
	}
	if res := p.act(t, "ls", proto.Act{RecID: "snooze:%7", Text: "1h", ID: sample.PhoneID(ash())}); res.Err != "" {
		t.Fatalf("a phone's snooze on the desk: %+v", res)
	}
	if res := p.act(t, "lk", proto.Act{RecID: "kill:%7", Confirm: "y", ID: sample.PhoneID(ash())}); res.Err != "" {
		t.Fatalf("a phone's kill on the desk: %+v", res)
	}
	if got := r.deskRan.all(); len(got) == 0 {
		t.Fatal("the kill ran nothing on the desk")
	}
}

// An unpaired phone acts on no other machine.
func TestPhoneUnpairedActsOnNoOtherMachine(t *testing.T) {
	r := newPhoneRig(t, nil, flint())
	p := readPhone(connectAs(t, r.ctx, r.desk, proto.ClientPhone))
	if res := p.act(t, "p", proto.Act{RecID: "park:%3", Text: "on", Host: "build-box"}); res.Err != phoneOnlyPicks {
		t.Fatalf("an unpaired phone's hold on build-box: %+v", res)
	}
	if h := heldOn(r.box); len(h) != 0 {
		t.Fatalf("build-box holds %+v", h)
	}
}

func TestPhoneKillNeedsItsConfirm(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash()}, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	p.sees(t, "desk", sample.PhoneID(ash()))

	for i, a := range []proto.Act{
		{RecID: "kill:%3", Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "kill:%3", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "kill:%3", Confirm: "yes", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "kill:%7", ID: sample.PhoneID(ash())},
	} {
		if res := p.act(t, "c"+string(rune('a'+i)), a); res.Err != "needs confirm" {
			t.Errorf("%+v: %+v, want needs confirm", a, res)
		}
	}
	// flint works on build-box: its kill also needs anyway.
	if res := p.act(t, "w", proto.Act{RecID: "kill:%3", Confirm: "y", Host: "build-box", ID: sample.PhoneID(flint())}); res.Err != "flint works: y again kills it mid-turn" {
		t.Fatalf("a kill of a working session: %+v", res)
	}
	if got := append(r.boxRan.all(), r.deskRan.all()...); len(got) != 0 {
		t.Fatalf("an unconfirmed kill ran %q", got)
	}
	if res := p.act(t, "k", proto.Act{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())}); res.Err != "" || len(r.boxRan.all()) == 0 {
		t.Fatalf("the confirmed kill: %+v, ran %q", res, r.boxRan.all())
	}
}

func TestPhoneParkTwiceStaysHeld(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash()}, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	p.sees(t, "desk", sample.PhoneID(ash()))

	for _, c := range []struct {
		host, pane string
		on         *Service
		id, row    string
	}{{"build-box", "%3", r.box, "s1", sample.PhoneID(flint())}, {"", "%7", r.desk, "s7", sample.PhoneID(ash())}} {
		park := func(id, text string) proto.Result {
			return p.act(t, c.pane+id, proto.Act{RecID: "park:" + c.pane, Text: text, Host: c.host, ID: c.row})
		}
		for _, id := range []string{"on1", "on2"} {
			if res := park(id, "on"); res.Err != "" {
				t.Fatalf("%s park on: %+v", c.pane, res)
			}
			if _, ok := heldOn(c.on)[c.id]; !ok {
				t.Fatalf("%s: a second park on let it go", c.pane)
			}
		}
		for _, id := range []string{"off1", "off2"} {
			if res := park(id, "off"); res.Err != "" {
				t.Fatalf("%s park off: %+v", c.pane, res)
			}
			if _, ok := heldOn(c.on)[c.id]; ok {
				t.Fatalf("%s: park off holds it", c.pane)
			}
		}
		for _, text := range []string{"", "toggle"} {
			if res := park("t"+text, text); res.Err != phoneParkText {
				t.Fatalf("%s: a phone's park with text %q: %+v", c.pane, text, res)
			}
		}
		if _, ok := heldOn(c.on)[c.id]; ok {
			t.Fatalf("%s: a refused park holds it", c.pane)
		}
	}

	console := read(connectAs(t, r.ctx, r.desk, proto.ClientConsole))
	for i, want := range []bool{true, false} {
		if res := console.actWith(t, "c"+string(rune('0'+i)), proto.Act{RecID: "park:%3", Host: "build-box"}); res.Err != "" {
			t.Fatalf("a console's park: %+v", res)
		}
		if _, held := heldOn(r.box)["s1"]; held != want {
			t.Fatalf("a console's park %d: held %v, want %v", i+1, held, want)
		}
	}
}

// TestARelayedChooseIsCheckedOnTheDesk: the desk mints the ticket of a
// build-box menu for the phone; the phone's choose: with it is checked on
// the desk, then sent on with a console's trust. A ticket answers once,
// on its own machine.
func TestRelayedChooseIsCheckedOnTheDesk(t *testing.T) {
	x := flintAuth()
	x.Permits, x.Busy, x.Status, x.Agent = true, false, "waiting", "claude"
	// The desk runs its own menu in its own %3.
	own := x
	own.PID, own.SessionID = 99, "d3"
	r := newPhoneRig(t, []sample.Session{own}, x)
	for _, f := range []*captureOf{r.screens, r.deskScreens} {
		f.mu.Lock()
		f.screens["%3"] = chooseScreen
		f.mu.Unlock()
	}
	was := chooseSettle
	chooseSettle = 50 * time.Millisecond
	t.Cleanup(func() { chooseSettle = was })
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(x))
	p.sees(t, "desk", sample.PhoneID(own))

	ans, ok := r.desk.MintHostAnswer("build-box", x.SessionID, phone)
	if !ok || ans.Pane != "%3" || ans.Approve.Text != "Yes" || len(ans.Ticket) != 32 {
		t.Fatalf("the desk's answer for build-box: %+v, %v", ans, ok)
	}
	a := phoneAct(ans, ans.Approve, "")
	a.Phone, a.FromPlaced = "", false

	local := a
	local.PID = own.PID
	if res := p.act(t, "local", local); res.Err == "" || len(r.deskRan.all()) != 0 {
		t.Fatalf("build-box's ticket on the desk's %%3: %+v, ran %q", res, r.deskRan.all())
	}
	// The ticket died when it was shown.
	a.Host = "build-box"
	if res := p.act(t, "used", a); res.Err == "" || len(r.boxRan.all()) != 0 {
		t.Fatalf("a shown ticket: %+v, ran %q", res, r.boxRan.all())
	}

	ans, _ = r.desk.MintHostAnswer("build-box", x.SessionID, phone)
	a = phoneAct(ans, ans.Approve, "")
	a.Phone, a.FromPlaced, a.Host = "", false, "build-box"
	forged := a
	forged.Text = strings.Replace(a.Text, "1\x00Yes", "2\x00Yes, and don't ask again for go test commands", 1)
	if res := p.act(t, "forged", forged); res.Err == "" || len(r.boxRan.all()) != 0 {
		t.Fatalf("a pick the ticket does not name: %+v, ran %q", res, r.boxRan.all())
	}

	ans, _ = r.desk.MintHostAnswer("build-box", x.SessionID, phone)
	a = phoneAct(ans, ans.Approve, "")
	a.Phone, a.FromPlaced, a.Host = "", false, "build-box"
	res := p.act(t, "ok", a)
	if want := []string{"tmux", "send-keys", "-t", "%3", "-l", "--", "1"}; res.Err != "" || len(r.boxRan.all()) != 1 || !slices.Equal(r.boxRan.all()[0], want) {
		t.Fatalf("the ticketed choose on build-box: %+v, ran %q", res, r.boxRan.all())
	}
}

// TestARelayedWideningOptionNeedsThePhonesConfirm: the desk judges the
// phone's own confirm before it relays with a console's: an option that
// lets the agent run without asking reaches build-box only confirmed, and
// the refusal keeps the ticket.
func TestARelayedWideningOptionNeedsThePhonesConfirm(t *testing.T) {
	x := flintAuth()
	x.Permits, x.Busy, x.Status, x.Agent = true, false, "waiting", "claude"
	r := newPhoneRig(t, nil, x)
	pairPocket(t, r.desk.Home) // a snapshot's ticket answers only a phone still paired
	for _, f := range []*captureOf{r.screens, r.deskScreens} {
		f.mu.Lock()
		f.screens["%3"] = chooseScreen
		f.mu.Unlock()
	}
	was := chooseSettle
	chooseSettle = 50 * time.Millisecond
	t.Cleanup(func() { chooseSettle = was })
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(x))

	ans, ok := r.desk.MintHostAnswer("build-box", x.SessionID, phone)
	if !ok {
		t.Fatal("no answer for build-box's menu")
	}
	a := proto.Act{
		RecID: proto.ChoosePrefix + ans.Pane, Host: "build-box",
		Ticket: r.desk.menuTicket("build-box", ans.Pane, ans.PID, ans.Start, ans.Sign, phone),
		Text:   "2\x00Yes, and don't ask again for go test commands\x00" + ans.Sign,
	}
	if res := p.act(t, "bare", a); res.Err != widensUnconfirmed || len(r.boxRan.all()) != 0 {
		t.Fatalf("a relayed widening option with no confirm: %+v, ran %q", res, r.boxRan.all())
	}
	a.Confirm = "y"
	res := p.act(t, "confirmed", a)
	if want := []string{"tmux", "send-keys", "-t", "%3", "-l", "--", "2"}; res.Err != "" || len(r.boxRan.all()) != 1 || !slices.Equal(r.boxRan.all()[0], want) {
		t.Fatalf("the confirmed retry on build-box: %+v, ran %q", res, r.boxRan.all())
	}
}

// An old matchblox on build-box answers a relayed open as it answers any
// console's: refused.
func TestRelayedOpenOnAnOldRemoteSaysUpdate(t *testing.T) {
	desk, _ := holdsTest(t)
	desk.Host = "desk"
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	x := flint()
	desk.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		a, b := net.Pipe()
		go oldRemote(ctx, transport.NewConn(b), x)
		return transport.NewConn(a), nil
	}
	ctx := run(t, desk)
	eventually(t, "build-box live", func() bool {
		st := desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status == "live" && st[0].State != nil
	})
	p := readPhone(helloOver(t, desk, 0, proto.Hello{Client: proto.ClientPhone, Device: phone}))
	_ = ctx
	p.sees(t, "build-box", sample.PhoneID(x))
	got := p.open(t, "o", proto.PaneOpen{ID: sample.PhoneID(x), Host: "build-box", Cols: 40, Rows: 20})
	if got.Stream != "" || got.Err != "Update matchblox on build-box to open its sessions" {
		t.Fatalf("an open on an old build-box: %+v", got)
	}
}

// oldRemote is a service that knows no relayed pane: it lists x and
// refuses every open, as a release before them does.
func oldRemote(ctx context.Context, c transport.Conn, x sample.Session) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Host: "build-box"}) != nil {
		return
	}
	if _, err := c.Recv(); err != nil {
		return
	}
	var d state.Doc
	d.At, d.Sessions = time.Now(), []sample.Session{x}
	if c.Send(proto.KindSnapshot, "", proto.State{Doc: d}) != nil {
		return
	}
	for {
		env, err := c.Recv()
		if err != nil {
			return
		}
		if env.Kind == proto.KindOpen {
			_ = c.Send(proto.KindOpened, env.ID, proto.PaneOpened{Code: proto.CodeRefused})
		}
	}
}

// A ticket names its machine: desk and build-box run the same pane, pid
// and start, and build-box's ticket answers nothing on the desk.
func TestABuildBoxTicketAnswersNothingOnTheDesk(t *testing.T) {
	x := flintAuth()
	x.Permits, x.Busy, x.Status, x.Agent = true, false, "waiting", "claude"
	r := newPhoneRig(t, []sample.Session{x}, x)
	for _, f := range []*captureOf{r.screens, r.deskScreens} {
		f.mu.Lock()
		f.screens["%3"] = chooseScreen
		f.mu.Unlock()
	}
	was := chooseSettle
	chooseSettle = 50 * time.Millisecond
	t.Cleanup(func() { chooseSettle = was })
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(x))
	p.sees(t, "desk", sample.PhoneID(x))

	ans, ok := r.desk.MintHostAnswer("build-box", x.SessionID, phone)
	if !ok || ans.Pane != "%3" || ans.PID != x.PID || ans.Start != x.Start {
		t.Fatalf("the desk's answer for build-box: %+v, %v", ans, ok)
	}
	a := phoneAct(ans, ans.Approve, "")
	a.Phone, a.FromPlaced = "", false
	if res := p.act(t, "here", a); res.Err == "" || len(r.deskRan.all()) != 0 || len(r.boxRan.all()) != 0 {
		t.Fatalf("build-box's ticket on the desk's own %%3: %+v, desk ran %q, build-box ran %q", res, r.deskRan.all(), r.boxRan.all())
	}
}

// Only a desk's link reads a menu's picks with no ticket: a console that
// is no desk's link gets nothing to answer with.
func TestOnlyADesksLinkReadsAMenu(t *testing.T) {
	x := flintAuth()
	x.Permits, x.Busy, x.Status, x.Agent = true, false, "waiting", "claude"
	s, _ := holdsTest(t, x)
	f := &captureOf{screens: map[string]string{"%3": chooseScreen}}
	s.Capture = f.capture
	s.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{x}} }
	ctx := run(t, s)

	console := read(connectAs(t, ctx, s, proto.ClientConsole))
	if res := console.actWith(t, "c", proto.Act{RecID: menuPrefix + "%3"}); res.Err != "only a desk's link reads a menu this way" || len(res.Body) != 0 {
		t.Fatalf("a console's menu: %+v", res)
	}
	link := read(helloOver(t, s, 0, proto.Hello{Client: proto.ClientConsole, Relay: true, Host: "desk"}))
	if res := link.actWith(t, "l", proto.Act{RecID: menuPrefix + "%3"}); res.Err != "" || !strings.Contains(string(res.Body), `"Yes"`) {
		t.Fatalf("a desk's link's menu: %+v", res)
	}
}

// A link that is not live gives no sessions, though it keeps its last
// state for the console: a phone's act on it waits for the next link.
func TestALostLinkListsNoSessionsToAct(t *testing.T) {
	r := newPhoneRig(t, nil, flint())
	fid := sample.PhoneID(flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", fid)
	r.failDials(errors.New("ssh: connect to host build-box port 22: Connection refused"))
	r.drop()
	eventually(t, "build-box lost", func() bool {
		st := r.desk.hostsState().Hosts
		return len(st) == 1 && st[0].Status != "live" && st[0].State != nil
	})
	if res := p.act(t, "p", proto.Act{RecID: "park:%3", Text: "on", Host: "build-box", ID: fid}); res.Err != "build-box is not reachable now" {
		t.Fatalf("a hold on a lost build-box: %+v", res)
	}
}

// flintAgain is a new session in flint's pane after flint ended.
func flintAgain() sample.Session {
	return sample.Session{PID: 31, Start: 40, Pane: "%3", Name: "flint-2", SessionID: "s31", Status: "idle"}
}

// ashAgain is a new session in ash's pane after ash ended.
func ashAgain() sample.Session {
	return sample.Session{PID: 41, Start: 50, Pane: "%7", Name: "ash-2", SessionID: "s41", Status: "idle"}
}

// staleRig lists flint on build-box and ash on the desk to a phone, then
// ends both: a new session starts in each pane, and the phone's rows are
// stale.
func staleRig(t *testing.T) (*phoneRig, *phoneReader) {
	t.Helper()
	r := newPhoneRig(t, []sample.Session{ash()}, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	p.sees(t, "desk", sample.PhoneID(ash()))
	r.screens.mu.Lock()
	r.screens.screens["%3"] = idleScreen
	r.screens.mu.Unlock()
	r.box.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{flintAgain()}}, func(state.Doc) {})
	r.desk.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{ashAgain()}}, func(state.Doc) {})
	p.sees(t, "build-box", sample.PhoneID(flintAgain()))
	p.sees(t, "desk", sample.PhoneID(ashAgain()))
	return r, p
}

// A phone's confirmed kill names the session of its row: a new session in
// the same pane is not killed, on the desk or on build-box.
func TestAStaleRowKillsNoNewSession(t *testing.T) {
	r, p := staleRig(t)
	for i, a := range []proto.Act{
		{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "kill:%7", Confirm: "y", Text: KillAnyway, ID: sample.PhoneID(ash())},
	} {
		if res := p.act(t, "k"+string(rune('a'+i)), a); res.Err != sessionEnded {
			t.Errorf("a stale row's kill %s on %q: %+v, want %q", a.RecID, a.Host, res, sessionEnded)
		}
	}
	if got := append(r.boxRan.all(), r.deskRan.all()...); len(got) != 0 {
		t.Fatalf("a stale row's kill ran %q", got)
	}

	// A desk whose view of build-box lags sends the agent it saw: build-box
	// checks it against the session in the pane now.
	link := read(helloOver(t, r.box, 0, proto.Hello{Client: proto.ClientConsole, Relay: true, Host: "desk"}))
	stale := proto.Act{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, PID: flint().PID, Start: flint().Start}
	if res := link.actWith(t, "lag", stale); res.Err != sessionEnded || len(r.boxRan.all()) != 0 {
		t.Fatalf("a relayed kill of the agent that ended: %+v, ran %q", res, r.boxRan.all())
	}

	// The rows of the new sessions kill them.
	if res := p.act(t, "new", proto.Act{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flintAgain())}); res.Err != "" || len(r.boxRan.all()) == 0 {
		t.Fatalf("the new row's kill: %+v, ran %q", res, r.boxRan.all())
	}
}

// A phone's hold and snooze name the session of their row too.
func TestAStaleRowParksNoNewSession(t *testing.T) {
	r, p := staleRig(t)
	for i, a := range []proto.Act{
		{RecID: "park:%3", Text: "on", Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "snooze:%3", Text: "15m", Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "park:%7", Text: "on", ID: sample.PhoneID(ash())},
		{RecID: "snooze:%7", Text: "1h", ID: sample.PhoneID(ash())},
	} {
		if res := p.act(t, "p"+string(rune('a'+i)), a); res.Err != sessionEnded {
			t.Errorf("a stale row's %s on %q: %+v, want %q", a.RecID, a.Host, res, sessionEnded)
		}
	}
	link := read(helloOver(t, r.box, 0, proto.Hello{Client: proto.ClientConsole, Relay: true, Host: "desk"}))
	for i, a := range []proto.Act{
		{RecID: "park:%3", Text: "on", PID: flint().PID, Start: flint().Start},
		{RecID: "snooze:%3", Text: "15m", PID: flint().PID, Start: flint().Start},
	} {
		if res := link.actWith(t, "lag"+string(rune('a'+i)), a); res.Err != sessionEnded {
			t.Errorf("a relayed %s of the agent that ended: %+v", a.RecID, res)
		}
	}
	if h := heldOn(r.box); len(h) != 0 {
		t.Fatalf("a stale row held %+v on build-box", h)
	}
	if h := heldOn(r.desk); len(h) != 0 {
		t.Fatalf("a stale row held %+v on the desk", h)
	}
}

// A row the desk listed over 24 h ago acts on nothing, though its session
// still runs; nor does an answer in a pane whose session was listed then.
func TestARowListedLongAgoActsOnNothing(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash()}, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	p.sees(t, "desk", sample.PhoneID(ash()))
	p.settles(t)
	r.skew.Store(int64(24*time.Hour + time.Minute))
	for i, a := range []proto.Act{
		{RecID: "park:%3", Text: "on", Host: "build-box", ID: sample.PhoneID(flint())},
		{RecID: "park:%7", Text: "on", ID: sample.PhoneID(ash())},
		{RecID: proto.PickPrefix + "%3", Text: "1", Host: "build-box"},
	} {
		if res := p.act(t, "o"+string(rune('a'+i)), a); res.Err != notOnList {
			t.Errorf("%s on %q listed a day ago: %+v, want not on the list", a.RecID, a.Host, res)
		}
	}
	if len(heldOn(r.box))+len(heldOn(r.desk)) != 0 || len(r.boxRan.all()) != 0 {
		t.Fatalf("a row listed a day ago held %+v %+v, ran %q", heldOn(r.box), heldOn(r.desk), r.boxRan.all())
	}
}

// The desk sends the agent its row named: when build-box's new session is
// not in the desk's view yet, build-box itself refuses the kill.
func TestALaggingDeskKillsNoNewSession(t *testing.T) {
	r := newPhoneRig(t, nil, flint())
	p := phoneOn(t, r.desk)
	p.sees(t, "build-box", sample.PhoneID(flint()))
	r.box.mu.Lock()
	r.box.cur.Sessions = []sample.Session{flintAgain()} // sampled, not sent yet
	r.box.mu.Unlock()
	a := proto.Act{RecID: "kill:%3", Confirm: "y", Text: KillAnyway, Host: "build-box", ID: sample.PhoneID(flint())}
	if res := p.act(t, "k", a); res.Err != sessionEnded || len(r.boxRan.all()) != 0 {
		t.Fatalf("a kill the desk passed on a stale view: %+v, ran %q", res, r.boxRan.all())
	}
}

// On the desk itself too: an id never listed is not on the list, and a
// listed one that ended is gone.
func TestPhoneOpensOnlyListedSessionsHere(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash(), ember()})
	p := phoneOn(t, r.desk)
	aid := sample.PhoneID(ash())
	p.sees(t, "desk", aid)
	p.sees(t, "desk", sample.PhoneID(ember()))

	never := sample.PhoneID(sample.Session{Pane: "%9", PID: 77, Start: 1})
	for i, o := range []proto.PaneOpen{
		{ID: never, Cols: 40, Rows: 20},
		{ID: never, Host: "desk", Cols: 40, Rows: 20},
	} {
		if got := p.open(t, "n"+string(rune('a'+i)), o); got.Code != proto.CodeNotListed || got.Stream != "" {
			t.Errorf("open %+v: %+v, want notlisted", o, got)
		}
	}
	r.desk.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{ember()}}, func(state.Doc) {})
	eventually(t, "the desk sees ash end", func() bool {
		_, ok := r.desk.sessionAt("%7")
		return !ok
	})
	if got := p.open(t, "gone", proto.PaneOpen{ID: aid, Cols: 40, Rows: 20}); got.Code != proto.CodeGone {
		t.Fatalf("a listed id that ended: %+v, want gone", got)
	}
}

// A listed session that ended is gone on a desk with no tmux too: the open
// names the ended session before it asks about tmux (macOS CI, 2026-12-06).
func TestAnEndedSessionIsGoneWithoutTmux(t *testing.T) {
	r := newPhoneRig(t, []sample.Session{ash(), ember()})
	r.desk.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	p := phoneOn(t, r.desk)
	aid := sample.PhoneID(ash())
	p.sees(t, "desk", aid)
	r.desk.publish(sample.Snapshot{At: time.Now(), Sessions: []sample.Session{ember()}}, func(state.Doc) {})
	eventually(t, "the desk sees ash end", func() bool {
		_, ok := r.desk.sessionAt("%7")
		return !ok
	})
	if got := p.open(t, "gone", proto.PaneOpen{ID: aid, Cols: 40, Rows: 20}); got.Code != proto.CodeGone {
		t.Fatalf("an ended session on a desk with no tmux: %+v, want gone", got)
	}
}
