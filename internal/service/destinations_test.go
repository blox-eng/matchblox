package service

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

const (
	homeLogin = "alice@home.example · Max"
	workLogin = "alice@work.example · Max"
	sideLogin = "alice@side.example · Max"
)

// destinationsTest is moveTest's rig with spare, a third Claude Code
// account on the default's login, and work, an account of Codex.
func destinationsTest(t *testing.T) (s *Service, home, work, spare string) {
	t.Helper()
	s, _, home, work = moveTest(t)
	spare = prepared(t, home, "claude", "spare")
	signedIn(t, filepath.Join(spare, ".claude.json"), "alice@home.example", "a1")
	prepared(t, home, "codex", "work")
	s.publish(moveSnap(), func(state.Doc) {})
	return s, home, work, spare
}

// sideAccount is a fourth Claude Code account, side, on its own login.
func sideAccount(t *testing.T, home string) string {
	t.Helper()
	side := prepared(t, home, "claude", "side")
	signedIn(t, filepath.Join(side, ".claude.json"), "alice@side.example", "a3")
	return side
}

// destinationsOf is the desk's answer for the session in pane.
func destinationsOf(t *testing.T, s *Service, pane, text string) (proto.ChatDestinations, string) {
	t.Helper()
	x, ok := s.sessionAt(pane)
	if !ok {
		t.Fatalf("no session in %s", pane)
	}
	res := s.chatAct(t.Context(), &client{relay: true}, "", proto.Act{
		ID: sample.PhoneID(x), RecID: proto.ChatDestinationsAct, Person: true, Text: text,
	})
	var d proto.ChatDestinations
	if err := json.Unmarshal(res.Body, &d); err != nil || res.Err != "" {
		t.Fatalf("destinations of %s: %q, %v", pane, res.Err, err)
	}
	return d, string(res.Body)
}

func choice(t *testing.T, d proto.ChatDestinations, agent, account string) proto.ChatDestination {
	t.Helper()
	for _, c := range d.Choices {
		if c.Agent == agent && c.Account == account {
			return c
		}
	}
	t.Fatalf("no row %s %s in %+v", agent, account, d.Choices)
	return proto.ChatDestination{}
}

func weekOf(meters []proto.PhoneMeter) (proto.PhoneMeter, bool) {
	i := slices.IndexFunc(meters, func(m proto.PhoneMeter) bool { return m.Window == "wk" })
	if i < 0 {
		return proto.PhoneMeter{}, false
	}
	return meters[i], true
}

// weekReading is a reading of login's week on the folder dir, taken at.
func weekReading(login, dir string, at time.Time, pct float64) limits.Account {
	return limits.Account{Provider: "anthropic", Account: login, Dir: dir, State: limits.Measured, At: at,
		Windows: []limits.Window{{UsedPct: pct, Minutes: limits.WeekMinutes, ResetsAt: night0.Add(48 * time.Hour)}}}
}

func TestFullDestinationsNameEveryAccount(t *testing.T) {
	s, _, _, _ := destinationsTest(t)
	d, _ := destinationsOf(t, s, "%1", proto.ChatFull)

	if d.Now == nil || d.Now.Agent != "claude" || d.Now.Account != "default" || d.Now.Login != homeLogin {
		t.Fatalf("now = %+v", d.Now)
	}
	if d.State != "rests" {
		t.Errorf("state = %q, want rests", d.State)
	}
	var claude []string
	for _, c := range d.Choices {
		if c.Agent == "claude" {
			claude = append(claude, c.Account)
		}
	}
	if !slices.Equal(claude, []string{"spare", "work"}) {
		t.Fatalf("the Claude Code rows = %q, want spare and work, as Accounts lists them", claude)
	}
	if c := choice(t, d, "claude", "work"); !c.Keeps || c.No != "" || c.Login != workLogin {
		t.Errorf("work = %+v", c)
	}
	if c := choice(t, d, "claude", "spare"); c.No != "Same login as default. The limits are the same." || c.Fix != "Sign spare in to another login: Machine › Accounts." || c.Login != homeLogin {
		t.Errorf("spare = %+v", c)
	}
	for _, account := range []string{"default", "work"} {
		if c := choice(t, d, "codex", account); c.Keeps {
			t.Errorf("codex %s keeps the conversation: %+v", account, c)
		}
	}
	if c := choice(t, d, sample.CursorAgent, "default"); c.Login != "" || c.No != "" || c.Keeps {
		t.Errorf("an agent with no accounts = %+v", c)
	}

	// From Codex, no row keeps the conversation and no row is Codex.
	d, _ = destinationsOf(t, s, "%3", proto.ChatFull)
	if d.Now == nil || d.Now.Agent != "codex" || d.Now.Account != "default" {
		t.Fatalf("now of the Codex session = %+v", d.Now)
	}
	for _, c := range d.Choices {
		if c.Agent == "codex" || c.Keeps {
			t.Errorf("from Codex: %+v", c)
		}
	}
	if c := choice(t, d, "claude", "spare"); c.No != "" {
		t.Errorf("spare from Codex = %+v", c)
	}
}

// TestFullDestinationsOfACodexSession: only Claude Code moves between its
// accounts, so a Codex session is offered no other Codex account, though
// the host knows two. docs/phone.md says the same.
func TestFullDestinationsOfACodexSession(t *testing.T) {
	s, _, _, _ := destinationsTest(t)
	d, _ := destinationsOf(t, s, "%3", proto.ChatFull)
	var rows []string
	for _, c := range d.Choices {
		rows = append(rows, c.Agent+"/"+c.Account)
	}
	want := []string{"claude/default", "claude/spare", "claude/work", sample.CursorAgent + "/default"}
	if !slices.Equal(rows, want) {
		t.Fatalf("the rows of a Codex session = %q, want %q", rows, want)
	}
	logins := 0
	for _, l := range s.State().Logins {
		if l.Agent == "codex" {
			logins++
		}
	}
	if logins != 2 {
		t.Fatalf("the host knows %d Codex accounts, want 2", logins)
	}
}

func TestDestinationsWithoutFullAreAsToday(t *testing.T) {
	s, _, _, _ := destinationsTest(t)
	d, body := destinationsOf(t, s, "%1", "")
	want := `{"pane":"%1","choices":[{"agent":"codex","account":"default"},{"agent":"` + sample.CursorAgent + `","account":"default"}]}`
	if body != want {
		t.Fatalf("the answer = %s\nwant %s", body, want)
	}
	if d.Now != nil || d.State != "" {
		t.Fatalf("now %+v, state %q", d.Now, d.State)
	}
}

func TestAPhoneThatIsNotPairedGetsNoLogin(t *testing.T) {
	s, home, _, _ := destinationsTest(t)
	pairPocket(t, home)
	x, _ := s.sessionAt("%1")
	act := proto.Act{ID: sample.PhoneID(x), RecID: proto.ChatDestinationsAct, Text: proto.ChatFull}

	if _, body := destinationsOf(t, s, "%1", proto.ChatFull); !strings.Contains(body, "alice@home.example") {
		t.Fatalf("the desk's answer names no login: %s", body)
	}
	stranger := s.chatAct(t.Context(), &client{phone: true}, "ba9876543210", act)
	if stranger.Err != notPaired || stranger.Body != nil {
		t.Fatalf("an unpaired device: %q, body %s", stranger.Err, stranger.Body)
	}
	unlisted := s.chatAct(t.Context(), &client{phone: true}, pocketDevice, act)
	if unlisted.Err != notOnList || unlisted.Body != nil {
		t.Fatalf("an id that was never listed: %q, body %s", unlisted.Err, unlisted.Body)
	}
}

func TestARowThatIsNotSignedInSaysTheFix(t *testing.T) {
	s, home, _, _ := destinationsTest(t)
	prepared(t, home, "claude", "side")
	s.publish(moveSnap(), func(state.Doc) {})
	d, _ := destinationsOf(t, s, "%1", proto.ChatFull)

	c := choice(t, d, "claude", "side")
	if c.No != "Not signed in." || c.Fix != "Sign in: Machine › Accounts." || c.Login != "" {
		t.Fatalf("side = %+v", c)
	}
	if c := choice(t, d, "codex", "work"); c.No != "Not signed in." || c.Fix != "Sign in: Machine › Accounts." {
		t.Errorf("codex work = %+v", c)
	}
	if c := choice(t, d, sample.CursorAgent, "default"); c.No != "" || c.Fix != "" {
		t.Errorf("an agent whose login is not read = %+v", c)
	}
	if c := choice(t, d, "claude", "work"); c.No != "" || c.Fix != "" {
		t.Errorf("work = %+v", c)
	}
}

func TestAStaleReadingCarriesItsTime(t *testing.T) {
	s, home, work, _ := destinationsTest(t)
	sideAccount(t, home)
	s.LimitsLog = &limits.Store{Path: filepath.Join(t.TempDir(), "limits.jsonl")}
	read := time.Date(night0.Year(), night0.Month(), night0.Day(), 20, 37, 0, 0, time.UTC).AddDate(0, 0, -1)

	snap := moveSnap()
	snap.Limits = []limits.Account{weekReading(homeLogin, "", night0, 19), weekReading(workLogin, work, read, 30)}
	s.publish(snap, func(state.Doc) {})
	// work's session ended: its reading is the last one kept.
	later := moveSnap()
	later.Limits = snap.Limits[:1]
	s.publish(later, func(state.Doc) {})
	d, _ := destinationsOf(t, s, "%1", proto.ChatFull)

	c := choice(t, d, "claude", "work")
	if wk, ok := weekOf(c.Meters); !ok || wk.Percent != 30 || wk.Account != "work" || !c.AsOf.Equal(read) {
		t.Fatalf("work = %+v, want week 30%% as of %v", c, read)
	}
	if c := choice(t, d, "claude", "side"); len(c.Meters) != 0 || !c.AsOf.IsZero() {
		t.Errorf("side, never read = %+v", c)
	}
	if d.Now == nil {
		t.Fatal("no now")
	}
	if wk, ok := weekOf(d.Now.Meters); !ok || wk.Percent != 19 || !d.Now.AsOf.IsZero() {
		t.Errorf("now = %+v, want live week 19%%", d.Now)
	}
}

func TestTheMostRoomIsOnAnotherLogin(t *testing.T) {
	s, home, work, spare := destinationsTest(t)
	side := sideAccount(t, home)
	now := weekReading(homeLogin, "", night0, 84)
	out := now.Windows[0].ResetsAt.Add(-24 * time.Hour)
	now.Forecast = &limits.Outlook{Out: out}
	snap := moveSnap()
	snap.Limits = []limits.Account{
		now, weekReading(workLogin, work, night0, 30),
		weekReading(sideLogin, side, night0, 10), weekReading(homeLogin, spare, night0, 0),
	}
	s.publish(snap, func(state.Doc) {})
	d, _ := destinationsOf(t, s, "%1", proto.ChatFull)

	if d.Now == nil {
		t.Fatal("no now")
	}
	if wk, ok := weekOf(d.Now.Meters); !ok || wk.Percent != 84 || !wk.Out.Equal(out) {
		t.Fatalf("now = %+v, want week 84%% out at %v", d.Now, out)
	}
	if c := choice(t, d, "claude", "side"); !c.Most || c.No != "" {
		t.Errorf("side = %+v, want the most room", c)
	}
	if c := choice(t, d, "claude", "work"); c.Most {
		t.Errorf("work = %+v", c)
	}
	c := choice(t, d, "claude", "spare")
	if wk, ok := weekOf(c.Meters); !ok || wk.Percent != 0 || c.Most || c.No == "" {
		t.Errorf("spare = %+v, want week 0%%, a reason and never the most room", c)
	}
	for _, c := range d.Choices {
		if c.Most && !c.Keeps {
			t.Errorf("the most room is on a row that drops the conversation: %+v", c)
		}
	}
}

func TestDestinationsSayWorksAndAsks(t *testing.T) {
	s, _, _, _ := destinationsTest(t)
	if d, _ := destinationsOf(t, s, "%2", proto.ChatFull); d.State != "works" {
		t.Errorf("a busy session: %q, want works", d.State)
	}
	snap := moveSnap()
	snap.Sessions[0].Permits = true
	s.publish(snap, func(state.Doc) {})
	if d, _ := destinationsOf(t, s, "%1", proto.ChatFull); d.State != "asks" {
		t.Errorf("a session with a pending permission: %q, want asks", d.State)
	}
}
