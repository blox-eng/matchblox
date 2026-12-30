package proto

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func TestPhoneLeavesOutPathsAndProcesses(t *testing.T) {
	var doc state.Doc
	doc.At = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	doc.Sessions = []sample.Session{{
		Number:     1,
		Pane:       "%1",
		Name:       "api",
		Agent:      "claude",
		SessionID:  "s1",
		Cwd:        "/home/alice/secret-client/api",
		Work:       "/home/alice/secret-client/api",
		AccountDir: "/home/alice/.claude-max",
		Target:     "secret-client:1.0",
		Shells:     []sample.Shell{{PID: 7, Command: "tail -f /home/alice/log"}},
	}, {Number: 2, Pane: "%2", Name: "notes", Agent: "codex", Cwd: "/home/alice"}}
	doc.Top = []sample.ProcRow{{}}
	doc.Containers = []sample.Container{{}}
	doc.IdlePanes = []sample.IdlePane{{Pane: "%9", Path: "/home/alice/notes"}}
	doc.Errors = []string{"/home/alice/x"}
	doc.Git = &gitscan.Report{}
	doc.Limits = []limits.Account{{
		Provider: "anthropic", Account: "Max", Dir: "/home/alice/.claude-max",
		Windows: []limits.Window{{UsedPct: 40, Minutes: 300, ResetsAt: doc.At.Add(time.Hour)}},
	}}
	doc.Chains = &state.ChainsView{Chains: []chains.Chain{{
		ID: "c1", Name: "api", Repo: "/home/alice/secret-client/api",
		Members: []chains.Member{{SessionID: "s1", Pane: "%1"}},
	}}}

	b, err := json.Marshal(Phone(doc, "desk"))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"alice", "secret-client", ".claude-max", `"top"`, `"containers"`, `"git"`} {
		if strings.Contains(string(b), leak) {
			t.Errorf("phone state holds %s: %s", leak, b)
		}
	}
}

func TestPhoneSessionFields(t *testing.T) {
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	ended := at.Add(-2 * time.Minute)
	var doc state.Doc
	doc.At = at
	doc.Git = &gitscan.Report{Repos: []gitscan.Repo{{Path: "/srv/work/api"}}}
	doc.Sessions = []sample.Session{
		{
			Number: 1, Pane: "%1", Name: "asks", Agent: "claude", SessionID: "s1",
			Cwd: "/srv/work/api/internal", StatusAt: ended,
			Said: "one\ntwo\nthree\nfour",
			Ask: &said.Ask{ID: "toolu_1", Questions: []said.Question{{
				Question: "Which way?",
				Options:  []said.Option{{Label: "Left", Description: "the short way"}, {Label: "Right"}},
			}}},
		},
		{Number: 2, Pane: "%2", Name: "allow", Agent: "codex", SessionID: "s2", Cwd: "/srv/work/web", Permits: true},
		{Number: 3, Pane: "%3", Name: "works", Agent: "claude", SessionID: "s3", Cwd: "/srv/work/api", Busy: true, StatusAt: ended},
		{Number: 4, Pane: "%4", Name: "rests", Agent: "claude", Cwd: "/srv/work/api", StatusAt: ended},
	}
	doc.Limits = []limits.Account{{
		Provider: "anthropic", Account: "alice · Max", Dir: "/srv/accounts/max",
		Windows: []limits.Window{{UsedPct: 40, Minutes: 300, ResetsAt: at.Add(time.Hour)}},
	}}
	doc.Chains = &state.ChainsView{Chains: []chains.Chain{{
		ID: "c1", Name: "build",
		Members: []chains.Member{{Pane: "%4"}, {SessionID: "gone", Pane: "%3"}},
	}}}

	p := Phone(doc, "build-box")
	if p.Host != "build-box" || !p.At.Equal(at) {
		t.Errorf("host, at = %q, %v", p.Host, p.At)
	}
	if len(p.Sessions) != 4 {
		t.Fatalf("sessions = %d, want 4", len(p.Sessions))
	}
	ask, allow, works, rests := p.Sessions[0], p.Sessions[1], p.Sessions[2], p.Sessions[3]

	if ask.Number != 1 || ask.Pane != "%1" || ask.Name != "asks" || ask.Agent != "claude" || ask.Host != "build-box" {
		t.Errorf("ask header = %+v", ask)
	}
	if ask.Repo != "api" {
		t.Errorf("repo from git = %q, want api", ask.Repo)
	}
	if allow.Repo != "" {
		t.Errorf("repo outside a checkout = %q, want empty", allow.Repo)
	}
	if ask.Ask == nil || ask.Ask.ID != "toolu_1" || len(ask.Ask.Questions[0].Options) != 2 ||
		ask.Ask.Questions[0].Options[0].Description != "the short way" {
		t.Errorf("ask = %+v", ask.Ask)
	}
	if strings.Join(ask.Said, "|") != "two|three|four" {
		t.Errorf("said = %q, want the last 3 lines", ask.Said)
	}
	if !ask.StatusAt.Equal(ended) || !ask.TurnEnd.Equal(ended) {
		t.Errorf("status_at, turn_end = %v, %v", ask.StatusAt, ask.TurnEnd)
	}
	if !allow.Permits {
		t.Error("permits lost")
	}
	if !works.Busy || works.Word != "busy" || !works.TurnEnd.IsZero() {
		t.Errorf("busy session = %+v", works)
	}
	if works.Chain != "" {
		t.Errorf("a member with another session id is in chain %q", works.Chain)
	}
	if rests.Word != "idle" || rests.Chain != "build" {
		t.Errorf("idle member = word %q chain %q", rests.Word, rests.Chain)
	}
	if len(p.Chains) != 1 || p.Chains[0] != (PhoneChain{Name: "build", Count: 1}) {
		t.Errorf("chains = %+v", p.Chains)
	}
	want := PhoneMeter{Account: "alice · Max", Window: "5h", Percent: 40, Resets: at.Add(time.Hour)}
	if len(p.Meters) != 1 || p.Meters[0] != want {
		t.Errorf("meters = %+v, want %+v", p.Meters, want)
	}

	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"id"`, `"host"`, `"at"`, `"sessions"`, `"chains"`, `"meters"`, `"number"`, `"pane"`, `"name"`,
		`"agent"`, `"repo"`, `"chain"`, `"word"`, `"busy"`, `"permits"`, `"ask"`, `"said"`, `"status_at"`, `"turn_end"`,
		`"count"`, `"account"`, `"window"`, `"percent"`, `"resets"`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("phone state has no %s: %s", key, b)
		}
	}
}

func TestPhoneWord(t *testing.T) {
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	var doc state.Doc
	doc.Holds = []Hold{{SessionID: "s1", Pane: "%1"}}
	for _, c := range []struct {
		s    sample.Session
		want string
	}{
		{sample.Session{SessionID: "s1", Pane: "%1", Busy: true}, "held"},
		{sample.Session{SessionID: "s2", Busy: true, Retry: 2}, "retry"},
		{sample.Session{SessionID: "s2", Busy: true, Out: at}, "busy"},
		{sample.Session{SessionID: "s2", Out: at, Failed: "429"}, "out"},
		{sample.Session{SessionID: "s2", Failed: "API error"}, "failed"},
		{sample.Session{SessionID: "s2"}, "idle"},
	} {
		if got := phoneWord(doc, c.s); got != c.want {
			t.Errorf("%+v: word %q, want %q", c.s, got, c.want)
		}
	}
}

// A session outside any checkout gets no repo: its folder's base name can
// be the user's login (the home folder).
func TestPhoneRepoOutsideACheckoutIsEmpty(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Pane: "%1", Name: "notes", Cwd: "/home/alice"}}
	if got := Phone(doc, "desk").Sessions[0].Repo; got != "" {
		t.Errorf("repo = %q, want empty", got)
	}
}

// The phone names a chain as the desk and the service do: by its own name
// (one-way chains, D1), else by its first member that has a session name
// (a store an older build saved), else by its id.
func TestPhoneChainIsNamedByItsOwnName(t *testing.T) {
	for stored, want := range map[string]string{"hearth": "hearth", "": "lead"} {
		var doc state.Doc
		doc.Sessions = []sample.Session{
			{Pane: "%1", Name: "helper", SessionID: "s1"},
			{Pane: "%2", Name: "lead", SessionID: "s2"},
		}
		doc.Chains = &state.ChainsView{Chains: []chains.Chain{{
			ID: "c1", Name: stored,
			Members: []chains.Member{{SessionID: "s9"}, {SessionID: "s2"}, {SessionID: "s1"}},
		}}}
		st := Phone(doc, "desk")
		for _, s := range st.Sessions {
			if s.Chain != want {
				t.Errorf("stored %q, %s: chain = %q, want %s", stored, s.Name, s.Chain, want)
			}
		}
		if len(st.Chains) != 1 || st.Chains[0].Name != want || st.Chains[0].Count != 2 {
			t.Errorf("stored %q: chains = %+v, want %s with 2", stored, st.Chains, want)
		}
	}
}

var update = flag.Bool("update", false, "write the vectors in testdata/phone from the hand-built values")

// phoneVector is what Pocket reads; internal/service writes it from the
// desk list's fixture (TestPhoneGoldenMatchesTheVector).
const phoneVector = "../../testdata/phone/demo.json"

// TestPhoneVectorIsWhatProtoWrites: every key and value of the vector is
// one PhoneState writes, in its order and spelling.
func TestPhoneVectorIsWhatProtoWrites(t *testing.T) {
	want, err := os.ReadFile(phoneVector)
	if err != nil {
		t.Fatal(err)
	}
	var states []PhoneState
	if err := json.Unmarshal(want, &states); err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if got = append(got, '\n'); !bytes.Equal(got, want) {
		t.Errorf("PhoneState writes %s otherwise:\n%s", phoneVector, got)
	}
}

// TestPhoneSessionsOutsideTmuxHaveDistinctIDs: past 9 agents the host gives
// no number, and every agent outside tmux is named claude, so only the id
// keeps their cards and marks apart. It names the process, never shows it.
func TestPhoneSessionsOutsideTmuxHaveDistinctIDs(t *testing.T) {
	var doc state.Doc
	for i := range 12 {
		doc.Sessions = append(doc.Sessions, sample.Session{Name: "claude", Agent: "claude", PID: 4100 + i, Start: 88000 + uint64(i)})
	}
	p := Phone(doc, "desk")
	ids := map[string]bool{}
	for i, s := range p.Sessions {
		if s.ID == "" || strings.Contains(s.ID, fmt.Sprint(4100+i)) || strings.Contains(s.ID, fmt.Sprint(88000+i)) {
			t.Errorf("id %q is empty or shows the process", s.ID)
		}
		ids[s.ID] = true
	}
	if len(ids) != 12 {
		t.Errorf("ids = %d distinct, want 12", len(ids))
	}
	if again := Phone(doc, "desk"); again.Sessions[3].ID != p.Sessions[3].ID {
		t.Errorf("id changed between snapshots: %q, %q", p.Sessions[3].ID, again.Sessions[3].ID)
	}
}

func TestIsPhoneID(t *testing.T) {
	if !IsPhoneID("a1b2c3d4e5f6") {
		t.Error("a1b2c3d4e5f6 is not a phone id")
	}
	for _, v := range []string{"A1B2C3D4E5F6", "a1b2c3d4e5f", "a1b2c3d4e5f60", "../../etc/pa", "%3", ""} {
		if IsPhoneID(v) {
			t.Errorf("%q is a phone id", v)
		}
	}
}

// TestPhoneStateNamesHostsAndGroups: the desk's list names each row's
// machine, group and hold end, and each machine's reach, and an old list
// that has none of them carries none of their keys.
func TestPhoneStateNamesHostsAndGroups(t *testing.T) {
	held := time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)
	want := PhoneState{
		Host: "desk",
		At:   time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		Sessions: []PhoneSession{
			{ID: "b2c3d4e5f6a1", Pane: "%4", Name: "api", Agent: "claude", Host: "build-box", Word: "waits", Group: "WAITS", Asks: true},
			{ID: "c3d4e5f6a1b2", Pane: "%2", Name: "docs", Agent: "claude", Host: "desk", Word: "idle", Group: "HELD", HeldUntil: held},
			{ID: "d4e5f6a1b2c3", Pane: "%5", Name: "chain", Agent: "claude", Host: "desk", Word: "idle", Group: "READY", Headless: true},
		},
		Hosts: []PhoneHost{
			{Name: "desk", HostKeys: []string{"SHA256:desk"}, Host8: "d35k0001", Reachable: true,
				Meters: []PhoneMeter{{Account: "work", Window: "5h", Percent: 40}}},
			{Name: "build-box", HostKeys: []string{"SHA256:bb-ed", "SHA256:bb-rsa"}, Host8: "b0x00001", Why: "ssh: connect timed out"},
		},
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"group":"WAITS"`, `"asks":true`, `"held_until":"2026-12-03T10:15:00Z"`, `"headless":true`,
		`"hosts":[`, `"host_keys":["SHA256:desk"]`, `"host8":"d35k0001"`, `"reachable":true`, `"why":"ssh: connect timed out"`} {
		if !bytes.Contains(b, []byte(k)) {
			t.Errorf("list lacks %s: %s", k, b)
		}
	}
	var got PhoneState
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}

	old, err := json.Marshal(PhoneState{Sessions: []PhoneSession{{ID: "a1b2c3d4e5f6"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"group", "asks", "headless", "held_until", "hosts"} {
		if bytes.Contains(old, []byte(`"`+k+`"`)) {
			t.Errorf("an old list carries %q: %s", k, old)
		}
	}
}

func TestAMeterCarriesOutWhenTheWeekRunsShort(t *testing.T) {
	at := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	reset := at.Add(5 * 24 * time.Hour)
	out := reset.Add(-2 * 24 * time.Hour)
	week := func(pct float64) []limits.Window {
		return []limits.Window{
			{UsedPct: 25, Minutes: 300, ResetsAt: at.Add(time.Hour)},
			{UsedPct: pct, Minutes: limits.WeekMinutes, ResetsAt: reset},
		}
	}
	doc := state.Doc{}
	doc.At = at
	doc.Limits = []limits.Account{
		{Provider: "anthropic", Account: "work", Windows: week(84), Forecast: &limits.Outlook{Out: out}},
		{Provider: "anthropic", Account: "personal", Windows: week(10), Forecast: &limits.Outlook{Lasts: true}},
		{Provider: "anthropic", Account: "late", Windows: week(50), Forecast: &limits.Outlook{Out: reset.Add(time.Hour)}},
		{Provider: "anthropic", Account: "none", Windows: week(50)},
	}
	got := map[string]time.Time{}
	for _, m := range Phone(doc, "ws-1").Meters {
		got[m.Account+" "+m.Window] = m.Out
	}
	if len(got) != 8 {
		t.Fatalf("meters = %v, want 8", got)
	}
	for key, o := range got {
		if key == "work wk" {
			if !o.Equal(out) {
				t.Errorf("%s out = %v, want %v", key, o, out)
			}
		} else if !o.IsZero() {
			t.Errorf("%s out = %v, want none", key, o)
		}
	}
}

func TestTheListKeepsOneRowAndOneIdThroughAHandOff(t *testing.T) {
	old := sample.Session{Number: 1, Pane: "%1", Name: "work", Agent: "claude", PID: 101, Start: 7}
	next := sample.Session{Number: 1, Pane: "%1", Name: "work", Agent: "codex", PID: 202, Start: 9}
	other := sample.Session{Number: 2, Pane: "%2", Name: "notes", Agent: "claude", PID: 102, Start: 7}
	record := state.Handoff{
		ID: "0123456789ab", Pane: "%1", Name: "work", Kind: HandoffAgent, Step: 1,
		From: HandoffEnd{Agent: "claude", Account: "default"}, To: HandoffEnd{Agent: "codex", Account: "work"},
	}
	// rowOf is the one row of %1.
	rowOf := func(t *testing.T, doc state.Doc) PhoneSession {
		t.Helper()
		var rows []PhoneSession
		for _, s := range Phone(doc, "desk").Sessions {
			if s.Pane == "%1" {
				rows = append(rows, s)
			}
		}
		if len(rows) != 1 {
			t.Fatalf("%d rows for the pane, want 1: %+v", len(rows), rows)
		}
		return rows[0]
	}

	t.Run("the old agent still runs", func(t *testing.T) {
		row := rowOf(t, state.Doc{Sessions: []sample.Session{old, other}, Handoffs: []state.Handoff{record}})
		if row.ID != record.ID || row.Handoff == nil || !reflect.DeepEqual(*row.Handoff, record) || row.Agent != "claude" {
			t.Fatalf("the row = %+v, hand off %+v", row, row.Handoff)
		}
	})
	t.Run("no agent in the pane", func(t *testing.T) {
		record := record
		record.Step = 3
		doc := state.Doc{Sessions: []sample.Session{other}, Handoffs: []state.Handoff{record}}
		row := rowOf(t, doc)
		if row.ID != record.ID || row.Handoff == nil || row.Handoff.Step != 3 ||
			row.Name != "work" || row.Agent != "codex" || row.Word != "hands off" || row.Host != "desk" {
			t.Fatalf("the row = %+v, hand off %+v", row, row.Handoff)
		}
		if got := Phone(doc, "desk").Sessions; len(got) != 2 || got[0].ID != sample.PhoneID(other) || got[0].Handoff != nil {
			t.Fatalf("the other pane's row changed: %+v", got)
		}
	})
	t.Run("the new agent runs", func(t *testing.T) {
		row := rowOf(t, state.Doc{Sessions: []sample.Session{next, other}})
		if row.ID != sample.PhoneID(next) || row.Handoff != nil || row.Agent != "codex" {
			t.Fatalf("the row = %+v", row)
		}
	})
	b, err := json.Marshal(Phone(state.Doc{Sessions: []sample.Session{next}}, "desk"))
	if err != nil || strings.Contains(string(b), "handoff") {
		t.Fatalf("a row with no hand off names one: %s, %v", b, err)
	}
}

func TestAPhoneSessionCarriesItsContext(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{
		{Number: 1, Pane: "%1", Name: "api", Agent: "claude", Context: "known", ContextPct: 72.4},
		{Number: 2, Pane: "%2", Name: "web", Agent: "claude", Context: "fresh", ContextPct: 3},
		{Number: 3, Pane: "%3", Name: "docs", Agent: "codex", Context: "unknown", ContextPct: 9},
	}
	p := Phone(doc, "desk")
	if got := p.Sessions[0].ContextPct; got != 72.4 {
		t.Errorf("a known context is %v, want 72.4", got)
	}
	for _, s := range p.Sessions[1:] {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if s.ContextPct != 0 || strings.Contains(string(b), "context_pct") {
			t.Errorf("%s has no known context, and its row is %s", s.Name, b)
		}
	}
}
