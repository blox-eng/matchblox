package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/idle"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
	"github.com/blox-eng/matchblox/internal/transport"
)

func cliDoc() state.Doc {
	var d state.Doc
	d.At = time.Now()
	d.Sessions = []sample.Session{
		{Pane: "%3", Target: "app:1.1", Name: "api", SessionID: "s3", Status: "idle", ContextPct: 41, Account: "a@b.c · Max", Progress: &sample.Progress{Pct: 60}},
		{Pane: "%4", Target: "app:1.2", Name: "web", SessionID: "s4", Status: "busy", Busy: true},
		{Pane: "%5", Target: "app:2.1", Name: "web", SessionID: "s5", Status: "idle", Asks: true},
	}
	d.Reasons = map[string]idle.Reason{"%3": {Word: "#4556 waits your merge", Tone: "warn"}}
	d.Holds = []holds.Hold{{Pane: "%3", SessionID: "s3", By: "stoker"}}
	d.Ships = &ships.Report{Ships: []ships.Ship{{Repo: "o/r", Number: 4556, Stage: ships.StageGreen, Kind: ships.WaitsForYou, Note: "green", Session: ships.SessionRef{Pane: "%3"}}}}
	return d
}

func TestSessionsJSONCarriesReasonAndHold(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSessions(&buf, cliDoc(), true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	r := rows[0]
	if r["reason"] != "#4556 waits your merge" || r["held"] != true || r["word"] != "idle" || r["pane"] != "%3" || r["context_pct"] != 41.0 || r["plan_pct"] != 60.0 {
		t.Fatalf("row %v", r)
	}
	ship, _ := r["ship"].(map[string]any)
	if ship["number"] != 4556.0 || ship["stage"] != "green" || ship["repo"] != "o/r" {
		t.Fatalf("ship %v", r["ship"])
	}
	if rows[1]["ship"] != nil || rows[1]["held"] != false || rows[1]["word"] != "busy" || rows[2]["word"] != "asks" {
		t.Fatalf("rows %v", rows[1:])
	}
	if r["stoker"] != false || rows[0]["stoker"] != false {
		t.Fatalf("stoker flag %v", r["stoker"])
	}
}

// TestSessionsJSONOpencodeStatus (owner, 2026-11-13: "Allow them"): an
// OpenCode with the plugin says waiting or retry in status, as it reports
// it; word says what it does.
func TestSessionsJSONOpencodeStatus(t *testing.T) {
	var d state.Doc
	d.Sessions = []sample.Session{
		{Name: "wick-mobile", Pane: "%7", Agent: "opencode", Status: "retry", Busy: true, Reported: true, Retry: 2},
		{Name: "ember-billing", Pane: "%8", Agent: "opencode", Status: "waiting", Reported: true, WaitingFor: "permission"},
	}
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	got := map[string][2]any{}
	for _, r := range rows {
		got[r["name"].(string)] = [2]any{r["status"], r["word"]}
	}
	if got["wick-mobile"] != [2]any{"retry", "busy"} || got["ember-billing"] != [2]any{"waiting", "asks"} {
		t.Errorf("status and word: %v", got)
	}
}

func TestSessionsJSONMarksTheStokerPane(t *testing.T) {
	d := cliDoc()
	d.StokerServer = "mbtest"
	// The stoker's %9 is on its own server; the builder's %9 is not it.
	d.Sessions = append(d.Sessions, sample.Session{Pane: "%9@mbtest", Target: "stoker:1.1", Name: "boss"},
		sample.Session{Pane: "%9", Target: "stoker:1.1", Name: "mine"})
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if want := r["pane"] == "%9@mbtest"; r["stoker"] != want {
			t.Fatalf("%v: stoker %v", r["pane"], r["stoker"])
		}
	}
}

func TestResolveByPaneTargetName(t *testing.T) {
	d := cliDoc()
	for who, pane := range map[string]string{"%3": "%3", "app:1.2": "%4", "api": "%3"} {
		s, err := resolve(d, who)
		if err != nil || s.Pane != pane {
			t.Errorf("%s: %v %v", who, s.Pane, err)
		}
	}
}

func TestResolveRefusesAmbiguousName(t *testing.T) {
	_, err := resolve(cliDoc(), "web")
	if err == nil || err.Error() != "web is 2 sessions: %4, %5; name the pane" {
		t.Fatalf("%v", err)
	}
	if _, err := resolve(cliDoc(), "nope"); err == nil || err.Error() != "no session named nope" {
		t.Fatalf("%v", err)
	}
}

func TestCLINeedsAFreshService(t *testing.T) {
	path := isolate(t)
	if _, err := readDoc(path, staleAfter); err == nil || err.Error() != "matchblox is not running: matchblox serve" {
		t.Fatalf("no service: %v", err)
	}
	if err := state.Write(state.Path(), cliDoc()); err != nil {
		t.Fatal(err)
	}
	if d, err := readDoc(path, staleAfter); err != nil || len(d.Sessions) != 3 {
		t.Fatalf("state file: %v", err)
	}
	old := cliDoc()
	old.At = time.Now().Add(-time.Minute)
	if err := state.Write(state.Path(), old); err != nil {
		t.Fatal(err)
	}
	if _, err := readDoc(path, staleAfter); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("stale: %v", err)
	}
	fresh := filepath.Join(filepath.Dir(path), "fresh.sock")
	fakeService(t, fresh, time.Now())
	if _, err := readDoc(fresh, staleAfter); err != nil {
		t.Fatal(err)
	}
}

func TestShipsAndUsageText(t *testing.T) {
	var buf bytes.Buffer
	if err := writeShips(&buf, cliDoc(), false); err != nil || !strings.Contains(buf.String(), "o/r#4556") || !strings.Contains(buf.String(), "green") {
		t.Fatalf("%v %q", err, buf.String())
	}
	buf.Reset()
	if err := writeSessions(&buf, cliDoc(), false); err != nil || strings.Count(buf.String(), "\n") != 3 {
		t.Fatalf("%v %q", err, buf.String())
	}
	buf.Reset()
	if err := writeUsage(&buf, cliDoc(), true); err != nil || strings.TrimSpace(buf.String()) != "null" && !strings.HasPrefix(buf.String(), "[") {
		t.Fatalf("%v %q", err, buf.String())
	}
}

func TestAHoldFollowsTheSessionNotThePane(t *testing.T) {
	d := cliDoc()
	d.Sessions[0].SessionID = "fresh-agent"
	if heldBy(d, d.Sessions[0]) {
		t.Fatal("a new agent in a parked pane was shown as held")
	}
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil || rows[0]["held"] != false {
		t.Fatalf("%v %v", err, rows)
	}
}

func TestSendNamesThePaneAndTheSender(t *testing.T) {
	a, err := handAct(cliDoc(), "send", []string{"api", "fix", "the", "build"}, 0, "", "%9")
	if err != nil || a.RecID != "message:%3" || a.Text != "fix the build" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	for cmd, want := range map[string]string{"compact": "compact:%3", "release": "release:%3"} {
		if a, err := handAct(cliDoc(), cmd, []string{"%3"}, 0, "", ""); err != nil || a.RecID != want || a.Text != "" {
			t.Fatalf("%s: %+v %v", cmd, a, err)
		}
	}
	a, err = handAct(cliDoc(), "hold", []string{"api"}, 0, "not priority", "")
	if err != nil || a.RecID != "hold:%3" || a.Text != "not priority" {
		t.Fatalf("%+v %v", a, err)
	}
}

// TestSendReadsStandardInput: "-" alone sends what comes on standard input,
// as it is but for the line break at its end.
func TestSendReadsStandardInput(t *testing.T) {
	text := "does this touch the table?\n\n\tyes: \"orders\" - and more"
	words, err := sendWords([]string{"api", "-"}, strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	a, err := handAct(cliDoc(), "send", words, 0, "", "%9")
	if err != nil || a.RecID != "message:%3" || a.Text != text {
		t.Fatalf("%+v %v", a, err)
	}
	// A pipe ends its text with a line break, and the person's own send is one line.
	for in, want := range map[string]string{"hi\n": "hi", "hi\r\n": "hi", "hi\n\n": "hi\n", "hi\r": "hi\r", "\nhi": "\nhi"} {
		if got, err := sendWords([]string{"api", "-"}, strings.NewReader(in)); err != nil || got[1] != want {
			t.Errorf("%q goes as %q, %v; want %q", in, got, err, want)
		}
	}
	for name, words := range map[string][]string{"words": {"api", "a", "-", "b"}, "no words": {"api"}} {
		if got, err := sendWords(words, strings.NewReader(text)); err != nil || !slices.Equal(got, words) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for name, in := range map[string]string{"UTF-8": "half a rune \xf0\x9f", "too long": strings.Repeat("x", maxStdin+1)} {
		if _, err := sendWords([]string{"api", "-"}, strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReadPrintsTheTextAlone(t *testing.T) {
	sock := isolate(t)
	t.Setenv("TMUX_PANE", "%7")
	text := "line one\nline two, with no end"
	got := actService(t, sock, proto.Result{Text: text})
	var out bytes.Buffer
	if err := cliReadMessage([]string{"m7f3abc"}, &out, sock); err != nil || out.String() != text {
		t.Fatalf("printed %q, %v", out.String(), err)
	}
	if a := <-got; a.RecID != proto.ReadPrefix+"m7f3abc" || a.From != "%7" {
		t.Fatalf("asked %+v", a)
	}
	out.Reset()
	sock2 := filepath.Join(filepath.Dir(sock), "two.sock")
	actService(t, sock2, proto.Result{Err: "no message has this id"})
	if err := cliReadMessage([]string{"maaaaaa"}, &out, sock2); err == nil || err.Error() != "read maaaaaa: no message has this id" || out.Len() != 0 {
		t.Fatalf("printed %q, %v", out.String(), err)
	}
	for _, words := range [][]string{nil, {"a", "b"}} {
		if err := cliReadMessage(words, &out, sock); err == nil || !strings.Contains(err.Error(), "matchblox read <id>") {
			t.Errorf("read %q: %v", words, err)
		}
	}
}

func TestHandRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		cmd   string
		words []string
		pick  int
		why   string
		want  string
	}{
		"no session":  {"send", nil, 0, "", "send needs a session"},
		"no words":    {"send", []string{"api"}, 0, "", "send needs words"},
		"both":        {"send", []string{"api", "x"}, 1, "", "words or --pick, not both"},
		"hold no why": {"hold", []string{"api"}, 0, "", "hold needs its reason"},
		"two named":   {"send", []string{"web", "x"}, 0, "", "web is 2 sessions: %4, %5; name the pane"},
		"unknown":     {"compact", []string{"nope"}, 0, "", "no session named nope"},
		"no question": {"send", []string{"api"}, 1, "", "api asks no question"},
	} {
		if _, err := handAct(cliDoc(), c.cmd, c.words, c.pick, c.why, ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestSendPickRoutesToPick(t *testing.T) {
	d := cliDoc()
	d.Sessions[0].Ask = &said.Ask{ID: "toolu_1", Questions: []said.Question{{Question: "Which?", Options: []said.Option{{Label: "a"}, {Label: "b"}}}}}
	a, err := handAct(d, "send", []string{"api"}, 2, "", "%9")
	if err != nil || a.RecID != "pick:%3" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	var ans said.Answer
	if err := json.Unmarshal([]byte(a.Text), &ans); err != nil || ans.ID != "toolu_1" || len(ans.Choices) != 1 || len(ans.Choices[0].Picks) != 1 || ans.Choices[0].Picks[0] != 2 {
		t.Fatalf("answer %+v %v", ans, err)
	}
	if _, err := handAct(d, "send", []string{"api"}, 3, "", ""); err == nil || !strings.Contains(err.Error(), "offers 2 options, not 3") {
		t.Fatalf("option 3: %v", err)
	}
	d.Sessions[0].Ask.Questions = append(d.Sessions[0].Ask.Questions, said.Question{Question: "And?"})
	if _, err := handAct(d, "send", []string{"api"}, 1, "", ""); err == nil || !strings.Contains(err.Error(), "asks 2 questions") {
		t.Fatalf("two questions: %v", err)
	}
}

func TestPositionalsAcceptFlagsAnywhere(t *testing.T) {
	for _, args := range [][]string{{"api", "--pick", "2"}, {"--pick", "2", "api"}, {"api", "--pick=2"}} {
		fl, o := newFlags()
		words, err := positionals(fl, args)
		if err != nil || len(words) != 1 || words[0] != "api" || *o.pick != 2 {
			t.Fatalf("%q: %q pick %d %v", args, words, *o.pick, err)
		}
	}
	fl, o := newFlags()
	words, err := positionals(fl, []string{"api", "--why", "not priority"})
	if err != nil || len(words) != 1 || *o.why != "not priority" {
		t.Fatalf("%q why %q %v", words, *o.why, err)
	}
}

func TestPositionalsKeepWordsThatLookLikeFlags(t *testing.T) {
	for _, tc := range []struct {
		args, want []string
		pick       int
		state      string
	}{
		{[]string{"api", "-1 is wrong"}, []string{"api", "-1 is wrong"}, 0, ""},
		{[]string{"api", "-", "--x"}, []string{"api", "-", "--x"}, 0, ""},
		{[]string{"api", "--", "--pick", "2"}, []string{"api", "--pick", "2"}, 0, ""},
		{[]string{"--", "api", "--why"}, []string{"api", "--why"}, 0, ""},
		{[]string{"3", "--state", "done", "merged", "--", "--state", "x"}, []string{"3", "merged", "--state", "x"}, 0, "done"},
		{[]string{"api", "--pick", "2", "--", "-2"}, []string{"api", "-2"}, 2, ""},
	} {
		fl, o := newFlags()
		words, err := positionals(fl, tc.args)
		if err != nil || !slices.Equal(words, tc.want) || *o.pick != tc.pick || *o.state != tc.state {
			t.Errorf("%q: %q pick %d state %q %v", tc.args, words, *o.pick, *o.state, err)
		}
	}
	fl, _ := newFlags()
	if _, err := positionals(fl, []string{"api", "--why"}); err == nil {
		t.Fatal("a flag with no value went through")
	}
}

func TestReportResultSaysWhyOnStderr(t *testing.T) {
	var buf bytes.Buffer
	if err := reportResult(&buf, proto.Result{Err: "the stoker rests: a person works"}); err == nil || err.Error() != "the stoker rests: a person works" {
		t.Fatalf("err %v", err)
	}
	if err := reportResult(&buf, proto.Result{Skipped: []string{"tmux send-keys: the pane has text you typed"}}); err == nil {
		t.Fatal("a skipped step is not a success")
	}
	if err := reportResult(&buf, proto.Result{Ran: [][]string{{"tmux", "send-keys"}}}); err != nil || buf.String() != "tmux send-keys\n" {
		t.Fatalf("%q %v", buf.String(), err)
	}
	if err := reportResult(io.Discard, proto.Result{Ran: [][]string{{"tmux"}}, Note: "cloned o/r into ~/src/r"}); err != nil {
		t.Fatalf("a note is no refusal: %v", err)
	}
}

func TestDoActWaitsForItsResult(t *testing.T) {
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan proto.Act, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		c := transport.NewConn(nc)
		defer c.Close()
		c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
		if env, err := c.Recv(); err != nil || env.Kind != proto.KindHello {
			return
		}
		c.Send(proto.KindSnapshot, "", proto.State{})
		env, err := c.Recv()
		if err != nil || env.Kind != proto.KindAct {
			return
		}
		var a proto.Act
		json.Unmarshal(env.Body, &a)
		got <- a
		c.Send(proto.KindSnapshot, "", proto.State{})
		c.Send(proto.KindResult, "other", proto.Result{Err: "not mine"})
		c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Ran: [][]string{{"tmux"}}})
	}()
	res, err := doAct(sock, proto.Act{RecID: "message:%3", Text: "hi", From: "%9"})
	if err != nil || len(res.Ran) != 1 || res.Err != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if a := <-got; a.RecID != "message:%3" || a.From != "%9" || a.Text != "hi" {
		t.Fatalf("act %+v", a)
	}
}

func TestDoActWithoutAServiceSaysSo(t *testing.T) {
	if _, err := doAct(isolate(t), proto.Act{}); !errors.Is(err, errNotRunning) {
		t.Fatalf("err %v", err)
	}
}

func TestPlanStdinParse(t *testing.T) {
	// asks: and grant:, which older briefs asked for, read and are left
	// out: the goes are the builder's chips.
	in := "1. work: merge #1 on green\n\n2. app:1.2: rebase on main: then push\n  asks: merge\ngrant: merge:#4556\n"
	p, err := readPlan(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := stoker.PlanText{
		Steps: []stoker.PlanStep{{N: 1, Session: "work", Text: "merge #1 on green"}, {N: 2, Session: "app:1.2", Text: "rebase on main: then push"}},
	}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("plan %+v, want %+v", p, want)
	}
	for _, bad := range []string{"merge them\n", "1 work: x\n", "x. work: y\n", "1. work\n", "1. : x\n", "1. work: \n", "grant: merge\n", ""} {
		if _, err := readPlan(strings.NewReader(bad)); err == nil {
			t.Errorf("%q reads", bad)
		}
	}
	a, err := stokerCmdAct([]string{"plan"}, "", "", "", strings.NewReader(in), "%9")
	if err != nil {
		t.Fatal(err)
	}
	var got stoker.PlanText
	if a.RecID != "stoker:plan" || a.From != "%9" || json.Unmarshal([]byte(a.Text), &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("act %+v", a)
	}
}

func TestStokerStepAct(t *testing.T) {
	if cmd, host, _, err := parseCommand([]string{"stoker", "step", "1"}); cmd != "stoker" || host != "" || err != nil {
		t.Fatalf("matchblox stoker: cmd %q host %q err %v", cmd, host, err)
	}
	a, err := stokerCmdAct([]string{"step", "2", "green,", "waits"}, "waits", "merge:#4556", "", nil, "%9")
	if err != nil {
		t.Fatal(err)
	}
	var e stoker.Entry
	if a.RecID != "stoker:step" || a.From != "%9" || json.Unmarshal([]byte(a.Text), &e) != nil ||
		e.Step != 2 || e.State != "waits" || e.Needs != "merge:#4556" || e.Text != "green, waits" {
		t.Fatalf("act %+v entry %+v", a, e)
	}
	a, err = stokerCmdAct([]string{"step", "0", "compacted", "web"}, "done", "", "compact on PR", nil, "%9")
	if err != nil || json.Unmarshal([]byte(a.Text), &e) != nil || e.Rule != "compact on PR" {
		t.Fatalf("rule step: %v %+v", err, e)
	}
	for _, words := range [][]string{nil, {"go"}, {"step"}, {"step", "x", "y"}, {"step", "1"}} {
		if _, err := stokerCmdAct(words, "done", "", "", nil, "%9"); err == nil {
			t.Errorf("%q makes an act", words)
		}
	}
	if _, err := stokerCmdAct([]string{"step", "1", "x"}, "", "", "", nil, "%9"); err == nil {
		t.Error("a step with no --state makes an act")
	}
}

// TestStokerQuitAct: matchblox stoker quit ends the stoker agent; the
// person typed it, so it carries their y.
func TestStokerQuitAct(t *testing.T) {
	a, err := stokerCmdAct([]string{"quit"}, "", "", "", nil, "")
	if err != nil || a.RecID != "stoker:quit" || a.Confirm != "y" || a.Text != "" {
		t.Fatalf("act %+v, %v", a, err)
	}
	if _, err := stokerCmdAct([]string{"quit", "now"}, "", "", "", nil, ""); err == nil {
		t.Fatal("quit takes no words")
	}
	if got := stokerDone([]string{"quit"}, "", ""); got != "the stoker agent and its tmux session are ended" {
		t.Fatalf("said %q", got)
	}
}

// TestBriefNamesEveryCommand holds the brief to the binary: every command
// the stoker's hands use is a command, and the brief names each one.
func TestBriefNamesEveryCommand(t *testing.T) {
	b := stoker.Brief(stoker.Order{ID: "o-1", Words: "x"}, "/w/ways.md", stoker.Hands, stoker.Board{})
	hands := slices.Concat(readCommands, handCommands, stokerCommands)
	for _, c := range hands {
		if first := strings.Fields(c)[0]; !slices.Contains(commands, first) {
			t.Errorf("%q is not in commands", first)
		}
		if !strings.Contains(b, "`matchblox "+c) {
			t.Errorf("the brief does not name `matchblox %s`", c)
		}
	}
	for _, c := range commands {
		if !slices.ContainsFunc(hands, func(h string) bool { return strings.Fields(h)[0] == c }) && !slices.Contains([]string{"connect", "serve", "status", "setup", "pair", "devices", "update", "version", "agents", "chat", "switch", "scan", "recover", "chain", "unchain", "merge", "accounts", "read"}, c) {
			t.Errorf("%s is a new command the stoker's hands do not list", c)
		}
	}
}

// TestPeekPrintsWhatTheSessionSaidAndAsks: F3, `matchblox peek` reads
// what the console's peek shows, read-only.
func TestPeekPrintsWhatTheSessionSaidAndAsks(t *testing.T) {
	d := cliDoc()
	d.Sessions[0].Said = "one\ntwo\nthree\nIs #4556 ready to merge?"
	d.Sessions[0].Ask = &said.Ask{ID: "t", Questions: []said.Question{{Question: "Merge #4556?", Options: []said.Option{{Label: "yes"}, {Label: "no"}}}}}
	var buf bytes.Buffer
	if err := writePeek(&buf, d, "api", 2, false); err != nil {
		t.Fatal(err)
	}
	want := "api %3 asks: Merge #4556?\n  1. yes\n  2. no\nsaid:\n  three\n  Is #4556 ready to merge?\n"
	if buf.String() != want {
		t.Fatalf("peek printed\n%s\nwant\n%s", buf.String(), want)
	}
	buf.Reset()
	if err := writePeek(&buf, d, "%3", 0, true); err != nil {
		t.Fatal(err)
	}
	var got stoker.Peek
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || got.Asks != "Merge #4556?" || got.Said != d.Sessions[0].Said || len(got.Questions) != 1 {
		t.Fatalf("peek --json: %+v, %v\n%s", got, err, buf.String())
	}
	buf.Reset()
	if err := writePeek(&buf, d, "web", 20, false); err == nil || !strings.Contains(err.Error(), "name the pane") {
		t.Fatalf("an ambiguous name: %v", err)
	}
	if err := writePeek(&buf, d, "%4", 20, false); err != nil || buf.String() != "web %4 · busy\nsaid: nothing yet\n" {
		t.Fatalf("a session that said nothing: %q, %v", buf.String(), err)
	}
}

// TestDoActTellsWhetherTheActWent: F4, a service that drops the line after
// the act went leaves it unknown; one that drops it before, not sent.
func TestDoActTellsWhetherTheActWent(t *testing.T) {
	for _, readAct := range []bool{false, true} {
		sock := isolate(t)
		l, err := transport.Listen(sock)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			c := transport.NewConn(nc)
			defer c.Close()
			if !readAct {
				_, _ = c.Recv() // the client's hello, then the line drops
				return
			}
			c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
			for {
				env, err := c.Recv()
				if err != nil || env.Kind == proto.KindAct {
					return
				}
			}
		}()
		_, err = doAct(sock, proto.Act{RecID: "message:%3", Text: "hi"})
		l.Close()
		if want := map[bool]error{false: errNotSent, true: errNoResult}[readAct]; !errors.Is(err, want) {
			t.Fatalf("read the act %v: %v, want %v", readAct, err, want)
		}
	}
}

// TestSendSaysWhatHappened: F4, the output names the command and says
// typed, refused with why, not typed, or not known.
func TestSendSaysWhatHappened(t *testing.T) {
	ran := proto.Result{Ran: [][]string{{"tmux", "send-keys", "-t", "%3", "-l", "run the tests"}, {"tmux", "send-keys", "-t", "%3", "Enter"}}}
	for _, c := range []struct {
		res       proto.Result
		err       error
		out, fail string
	}{
		{ran, nil, "send api: typed\ntmux send-keys -t %3 -l run the tests\ntmux send-keys -t %3 Enter\n", ""},
		{proto.Result{Ran: ran.Ran[1:], Note: "sent"}, nil, "send api: typed\ntmux send-keys -t %3 Enter\n", ""},
		{proto.Result{Ran: ran.Ran[1:], Note: "sent. 1 control character was left out."}, nil, "send api: typed\nsent. 1 control character was left out.\ntmux send-keys -t %3 Enter\n", ""},
		{proto.Result{Err: "api asks a question: answer it with --pick"}, nil, "", "send api: refused: api asks a question: answer it with --pick"},
		{proto.Result{Skipped: []string{"the pane has text you typed"}}, nil, "", "send api: refused: the pane has text you typed"},
		{proto.Result{}, errNotSent, "", "send api: not typed: the service did not answer"},
		// Ruling AW (M2): the text went and the Enter did not.
		{proto.Result{Ran: ran.Ran[:1], Skipped: []string{"api waits at a permission prompt"}}, nil, "", "send api: typed, not sent (Enter not pressed): api waits at a permission prompt"},
		{proto.Result{Ran: ran.Ran[:1], Err: "exit status 1"}, nil, "", "send api: typed, not sent (Enter not pressed): exit status 1"},
		{proto.Result{}, errNotRunning, "", "send api: not typed: matchblox is not running: matchblox serve"},
		{proto.Result{}, errNoResult, "", "send api: not known whether it was typed: peek api before you send again"},
	} {
		var buf bytes.Buffer
		err := handOutcome(&buf, "send", "api", c.res, c.err)
		if buf.String() != c.out || (err == nil) != (c.fail == "") || err != nil && err.Error() != c.fail {
			t.Errorf("%+v %v: printed %q, err %v", c.res, c.err, buf.String(), err)
		}
	}
	var buf bytes.Buffer
	if err := handOutcome(&buf, "hold", "api", proto.Result{}, errNoResult); err == nil || err.Error() != "hold api: not known whether it ran: peek api before you try again" {
		t.Fatalf("hold: %v", err)
	}
	// A peek shows a pane, not a pull request: a merge that timed out points to ships.
	if err := handOutcome(&buf, "merge", "api", proto.Result{}, errNoResult); err == nil || err.Error() != "merge api: not known whether it merged: matchblox ships shows it" {
		t.Fatalf("merge: %v", err)
	}
}

// TestTheWordOfAShellIsNotNoAgent: F8, Claude Code's registry says
// "shell" for a session at rest whose background shell still runs. The
// stoker read it as no agent in the pane; the word says what it is.
func TestTheWordOfAShellIsNotNoAgent(t *testing.T) {
	for s, want := range map[*sample.Session]string{
		{Status: "shell"}:             "background",
		{Status: "busy", Busy: true}:  "busy",
		{Status: "idle"}:              "idle",
		{Status: ""}:                  "idle",
		{Status: "agents"}:            "agents",
		{Status: "shell", Asks: true}: "asks",
		// An agent's own report wins, as on the board (owner, 2026-11-13).
		{Status: "waiting", Reported: true, WaitingFor: "permission prompt"}: "asks",
		{Status: "busy", Busy: true, Reported: true, Asks: true}:             "busy",
		{Status: "shell", Reported: true, Asks: true}:                        "background",
	} {
		if got := stoker.Word(*s); got != want {
			t.Errorf("status %q: word %q, want %q", s.Status, got, want)
		}
	}
}

// TestStokerCommandsSayWhatTheyDid: F9, a logged step says so in one line,
// as the plan does.
func TestStokerCommandsSayWhatTheyDid(t *testing.T) {
	for _, c := range []struct {
		words       []string
		state, rule string
		want        string
	}{
		{[]string{"plan"}, "", "", "the plan is on the card"},
		{[]string{"step", "2", "green"}, "waits", "", "step 2 logged: waits"},
		{[]string{"step", "0", "compacted api"}, "done", "compact on PR", `step 0 logged: done (rule "compact on PR")`},
	} {
		if got := stokerDone(c.words, c.state, c.rule); got != c.want {
			t.Errorf("%q: %q, want %q", c.words, got, c.want)
		}
	}
}

func TestWhenParse(t *testing.T) {
	for _, c := range []struct {
		words []string
		o     whenOpts
		want  string
	}{
		{[]string{"when", "send", "Billed", "rebase", "on", "main"}, whenOpts{ship: 4573, stage: "merged"},
			`{"ship":4573,"stage":"merged","do":"send","who":"Billed","text":"rebase on main"}`},
		{[]string{"when", "hold", "work"}, whenOpts{rest: "work", why: "not priority"},
			`{"rest":"work","do":"hold","who":"work","text":"not priority"}`},
		{[]string{"when", "compact", "work"}, whenOpts{rest: "work"},
			`{"rest":"work","do":"compact","who":"work"}`},
		{[]string{"when"}, whenOpts{drop: "t2"}, `{"drop":"t2"}`},
	} {
		a, err := whenCmdAct(c.words, c.o, "%9")
		if err != nil {
			t.Fatalf("%q: %v", c.words, err)
		}
		if a.RecID != "stoker:when" || a.From != "%9" || a.Text != c.want {
			t.Errorf("%q: %+v, want %s", c.words, a, c.want)
		}
	}
	for _, c := range []struct {
		words []string
		o     whenOpts
	}{
		{[]string{"when"}, whenOpts{rest: "w"}},                               // no hand
		{[]string{"when", "merge", "w"}, whenOpts{rest: "w"}},                 // no such hand
		{[]string{"when", "send", "w"}, whenOpts{rest: "w"}},                  // no text
		{[]string{"when", "compact", "w"}, whenOpts{}},                        // no event
		{[]string{"when", "compact", "w"}, whenOpts{ship: 3}},                 // no stage
		{[]string{"when", "compact", "w", "x"}, whenOpts{rest: "w"}},          // words after the session
		{[]string{"when", "send", "w", "x"}, whenOpts{rest: "w", drop: "t1"}}, // a drop is alone
	} {
		if _, err := whenCmdAct(c.words, c.o, "%9"); err == nil {
			t.Errorf("%q %+v makes an act", c.words, c.o)
		}
	}
}

func TestWhenListPrintsTheRunsTriggers(t *testing.T) {
	d := cliDoc()
	var b strings.Builder
	if err := writeTriggers(&b, d); err != nil || b.String() != "no trigger waits\n" {
		t.Fatalf("%v %q", err, b.String())
	}
	d.Stoker = &stoker.View{Mode: stoker.Mode{On: true, Triggers: []stoker.Trigger{
		{ID: "t1", Ship: 4573, Stage: "merged", Do: "send", Who: "Billed", Text: "rebase on main"},
		{ID: "t3", Rest: "work", Do: "compact", Who: "work"},
	}}}
	b.Reset()
	if err := writeTriggers(&b, d); err != nil {
		t.Fatal(err)
	}
	if want := "t1  when #4573 merged → send Billed: rebase on main\nt3  when work rests → compact work\n"; b.String() != want {
		t.Fatalf("%q, want %q", b.String(), want)
	}
}

func TestSessionsNameTheRepoOfEachRow(t *testing.T) {
	d := chainDoc()
	var text, js bytes.Buffer
	if err := writeSessions(&text, d, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(text.String()), "\n")
	if !strings.Contains(lines[0], "  in api") || !strings.Contains(lines[1], "  in web") || strings.Contains(lines[3], "  in ") {
		t.Fatalf("lines %q", lines)
	}
	if err := writeSessions(&js, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Name, Repo string }
	if err := json.Unmarshal(js.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0].Repo != "api" || rows[1].Repo != "web" || rows[3].Repo != "" || !strings.Contains(js.String(), `"repo": ""`) {
		t.Fatalf("rows %+v", rows)
	}
}

func TestSessionsLineMarksOutsideTmux(t *testing.T) {
	d := cliDoc()
	d.Sessions = []sample.Session{{Name: "loose", Status: "idle"}}
	var text, js bytes.Buffer
	if err := writeSessions(&text, d, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "outside tmux") {
		t.Fatalf("line %q", text.String())
	}
	if err := writeSessions(&js, d, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js.String(), `"target": ""`) {
		t.Fatalf("json %s", js.String())
	}
}

func TestUsageTextNamesTheAccount(t *testing.T) {
	d := cliDoc()
	d.Limits = []limits.Account{
		{Provider: "anthropic", Account: "you@example.com · Max"},
		{Provider: "anthropic", Account: "you@example.com · Max", Dir: "/home/u/.matchblox/accounts/claude/work"},
		{Provider: "openai", Dir: "/home/u/codex-team"},
	}
	var buf bytes.Buffer
	if err := writeUsage(&buf, d, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("%q", buf.String())
	}
	for i, want := range []string{"you@example.com · Max", "work", "codex-team"} {
		if f := strings.Fields(lines[i]); len(f) < 2 || !strings.HasPrefix(strings.TrimSpace(lines[i][len(f[0]):]), want) {
			t.Errorf("line %d %q does not name %q", i, lines[i], want)
		}
	}
	if strings.Contains(lines[1], "you@example.com") {
		t.Errorf("the account line %q names the default's login", lines[1])
	}
}

func TestSessionsJSONNamesTheAccountFolder(t *testing.T) {
	d := cliDoc()
	d.Sessions[0].AccountDir = "/home/u/.matchblox/accounts/claude/work"
	d.Sessions[0].SigningIn = true
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if rows[0]["account_dir"] != "/home/u/.matchblox/accounts/claude/work" || rows[0]["signing_in"] != true {
		t.Fatalf("row %v", rows[0])
	}
	if rows[1]["account_dir"] != "" || rows[1]["signing_in"] != false {
		t.Fatalf("a default row %v", rows[1])
	}
}

// TestSessionsLineSaysSignInByHand: a new account matchblox gave up
// signing in says so on its line, by pane or by its tmux session's name.
func TestSessionsLineSaysSignInByHand(t *testing.T) {
	d := cliDoc()
	d.Sessions[1].SigningIn = true
	d.Sessions[2].SigningIn = true
	d.SignIns = map[string]string{"%4": "by hand"}
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(buf.String(), "\n")
	if !strings.HasSuffix(lines[1], "  sign in by hand") || strings.Contains(lines[0]+lines[2], "sign in by hand") {
		t.Fatalf("%q", buf.String())
	}
	d.SignIns = map[string]string{"app": "by hand"}
	buf.Reset()
	if err := writeSessions(&buf, d, false); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "sign in by hand") != 2 {
		t.Fatalf("by session name: %q", buf.String())
	}
}

func TestSessionsPrintsChildrenUnderTheirParent(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{PID: 200, Start: 1, Name: "app", Pane: "%1", Target: "app:1.1"}}
	doc.Children = []sample.Session{
		{PID: 221, Start: 2, Agent: "codex", Name: "codex exec", Via: "process", Parent: &sample.ProcRef{PID: 200, Start: 1}},
		{PID: 230, Start: 3, Agent: "claude", Name: "claude -p", Via: "env", Parent: &sample.ProcRef{PID: 221, Start: 2}},
		{PID: 240, Start: 4, Agent: "opencode", Name: "opencode run", Via: "process", Parent: &sample.ProcRef{PID: 200, Start: 1}},
	}
	var b strings.Builder
	if err := writeSessions(&b, doc, false); err != nil {
		t.Fatal(err)
	}
	if want := "\n     ├─ codex exec (via process)\n     │ └─ claude -p (via env)\n     └─ opencode run (via process)\n"; !strings.Contains(b.String(), want) {
		t.Fatalf("want %q in\n%s", want, b.String())
	}
	b.Reset()
	if err := writeSessions(&b, doc, true); err != nil {
		t.Fatal(err)
	}
	var rows []sessionJSON
	if err := json.Unmarshal([]byte(b.String()), &rows); err != nil {
		t.Fatal(err)
	}
	want := []childJSON{{Name: "codex exec", Agent: "codex", Via: "process", PID: 221, Children: []childJSON{{Name: "claude -p", Agent: "claude", Via: "env", PID: 230}}}, {Name: "opencode run", Agent: "opencode", Via: "process", PID: 240}}
	if len(rows) != 1 || !reflect.DeepEqual(rows[0].Children, want) {
		t.Fatalf("json\n%s", b.String())
	}
	if strings.Contains(b.String(), `"children": null`) {
		t.Fatalf("empty children must be omitted\n%s", b.String())
	}
}

// TestSessionsSurvivesALoopInTheStateFile: a child listed twice, once
// under its own child, as only a hand-edited file can hold, prints and ends.
func TestSessionsSurvivesALoopInTheStateFile(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{PID: 200, Start: 1, Name: "app"}}
	doc.Children = []sample.Session{
		{PID: 221, Start: 2, Name: "a", Parent: &sample.ProcRef{PID: 200, Start: 1}},
		{PID: 222, Start: 3, Name: "b", Parent: &sample.ProcRef{PID: 221, Start: 2}},
		{PID: 221, Start: 2, Name: "a", Parent: &sample.ProcRef{PID: 222, Start: 3}},
	}
	var b strings.Builder
	if err := writeSessions(&b, doc, true); err != nil {
		t.Fatal(err)
	}
}

// sessions --json names the ship the console's row leads with: a stuck one
// before one that waits for your merge.
func TestSessionsJSONNamesTheShipTheRowLeadsWith(t *testing.T) {
	d := cliDoc()
	d.Ships.Ships = append(d.Ships.Ships, ships.Ship{Repo: "o/r", Number: 4557, Stage: ships.StageCI, Kind: ships.Stuck, Note: "conflicts with main", Session: ships.SessionRef{Pane: "%3"}})
	for _, r := range sessionRows(d) {
		if r.Pane == "%3" && (r.Ship == nil || r.Ship.Number != 4557) {
			t.Fatalf("api's ship: %+v, want the stuck #4557", r.Ship)
		}
	}
}

func chainDoc() state.Doc {
	d := cliDoc()
	d.Chains = &state.ChainsView{
		Chains: []chains.Chain{{ID: "c1", Name: "api", Repo: "o/r", Members: []chains.Member{{Pane: "%3"}, {Pane: "%4"}}}},
	}
	d.Sessions = append(d.Sessions, sample.Session{Pane: "%9", Name: "docs", Cwd: "/tmp/notes"})
	d.Sessions[0].Cwd, d.Sessions[1].Cwd = "/dev/api/cmd", "/dev/web"
	d.Git = &gitscan.Report{Repos: []gitscan.Repo{
		{Path: "/dev/api", Worktrees: []gitscan.Worktree{{Path: "/dev/api"}}},
		{Path: "/dev/web", Worktrees: []gitscan.Worktree{{Path: "/dev/web"}}},
	}}
	return d
}

// chainService answers the snapshot with doc and each act with the note.
func chainService(t *testing.T, path string, doc state.Doc, note, errText string) <-chan proto.Act {
	t.Helper()
	acts, _ := chainServiceCounting(t, path, doc, note, errText)
	return acts
}

// chainServiceCounting is chainService that also counts the snapshots it
// gives: one for each connection that says hello.
func chainServiceCounting(t *testing.T, path string, doc state.Doc, note, errText string) (<-chan proto.Act, *atomic.Int32) {
	t.Helper()
	snapshots := new(atomic.Int32)
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	acts := make(chan proto.Act, 4)
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				c := transport.NewConn(nc)
				defer c.Close()
				c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
				for {
					env, err := c.Recv()
					if err != nil {
						return
					}
					switch env.Kind {
					case proto.KindHello:
						snapshots.Add(1)
						c.Send(proto.KindSnapshot, "", proto.State{Doc: doc})
					case proto.KindAct:
						var a proto.Act
						json.Unmarshal(env.Body, &a)
						acts <- a
						c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Note: note, Err: errText})
					}
				}
			}()
		}
	}()
	return acts, snapshots
}

func TestChainPrintsTheAnswer(t *testing.T) {
	for _, note := range []string{"joined docs: 2 matches. To leave it, run: matchblox unchain docs", "already in api"} {
		sock := isolate(t)
		t.Setenv("TMUX_PANE", "%3")
		acts := chainService(t, sock, chainDoc(), note, "")
		var buf bytes.Buffer
		if err := cliChain([]string{"docs"}, false, false, false, &buf, sock); err != nil {
			t.Fatal(err)
		}
		if buf.String() != note+"\n" {
			t.Fatalf("printed %q, want %q", buf.String(), note)
		}
		if a := <-acts; a.RecID != "chain:%9" || a.From != "%3" {
			t.Fatalf("act %+v", a)
		}
	}
}

func TestChainRefusalIsAnError(t *testing.T) {
	sock := isolate(t)
	t.Setenv("TMUX_PANE", "%3")
	chainService(t, sock, chainDoc(), "", "docs is on another host: a chain is one host")
	err := cliChain([]string{"docs"}, false, false, false, io.Discard, sock)
	if err == nil || !strings.Contains(err.Error(), "docs is on another host") {
		t.Fatalf("err %v", err)
	}
}

func TestChainFlagsAndUsage(t *testing.T) {
	for name, c := range map[string]struct {
		words   []string
		off, on bool
		want    string
	}{
		"both":           {nil, true, true, "--off or --on, not both"},
		"off with a who": {[]string{"docs"}, true, false, "take no session"},
		"two whos":       {[]string{"docs", "web"}, false, false, "chain takes one session"},
	} {
		if _, err := chainAct(chainDoc(), c.words, c.off, c.on, "%3"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for flag, want := range map[string]string{"off": "chain:off", "on": "chain:on"} {
		a, err := chainAct(chainDoc(), nil, flag == "off", flag == "on", "%3")
		if err != nil || a.RecID != want || a.From != "%3" {
			t.Errorf("--%s: %+v %v", flag, a, err)
		}
	}
}

// TestChainSwitchesReadNoDoc: --off and --on name no session, so they do not
// ask the service for its state; a chain with a who or a list does.
func TestChainSwitchesReadNoDoc(t *testing.T) {
	for name, c := range map[string]struct {
		words   []string
		off, on bool
		reads   int32
	}{
		"off": {nil, true, false, 0}, "on": {nil, false, true, 0}, "who": {[]string{"docs"}, false, false, 1},
	} {
		sock := isolate(t)
		t.Setenv("TMUX_PANE", "%3")
		acts, snapshots := chainServiceCounting(t, sock, chainDoc(), "ok", "")
		if err := cliChain(c.words, c.off, c.on, false, io.Discard, sock); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		<-acts
		if got := snapshots.Load() - 1; got != c.reads { // the act's own connection takes one
			t.Errorf("%s: %d reads of the state, want %d", name, got, c.reads)
		}
	}
}

func TestWriteChainListsEachTeam(t *testing.T) {
	doc := chainDoc()
	doc.Chains.Chains = append(doc.Chains.Chains,
		chains.Chain{ID: "c2", Name: "docs", Members: []chains.Member{{Pane: "%9"}, {Pane: "%3"}}},
		chains.Chain{ID: "c3", Name: "other", Members: []chains.Member{{Pane: "%9"}, {Pane: "%4"}}})
	var buf bytes.Buffer
	if err := writeChain(&buf, doc, "%3", false); err != nil {
		t.Fatal(err)
	}
	if want := "api:\n  api %3 in api\n  web %4 in web\ndocs:\n  docs %9\n  api %3 in api\n"; buf.String() != want {
		t.Fatalf("got %q, want %q", buf.String(), want)
	}
	buf.Reset()
	if err := writeChain(&buf, doc, "%3", true); err != nil {
		t.Fatal(err)
	}
	want := `{"chains":[{"name":"api","members":[{"name":"api","pane":"%3","repo":"api"},{"name":"web","pane":"%4","repo":"web"}]},` +
		`{"name":"docs","members":[{"name":"docs","pane":"%9","repo":""},{"name":"api","pane":"%3","repo":"api"}]}]}`
	if strings.TrimSpace(buf.String()) != want {
		t.Fatalf("got %s", buf.String())
	}
	buf.Reset()
	if err := writeChain(&buf, state.Doc{}, "%3", true); err != nil || strings.TrimSpace(buf.String()) != `{"chains":[]}` {
		t.Fatalf("empty json: %q %v", buf.String(), err)
	}
	buf.Reset()
	if err := writeChain(&buf, state.Doc{}, "%3", false); err != nil || buf.String() != "not in a chain. To join one, run: matchblox chain <who>\n" {
		t.Fatalf("empty: %q %v", buf.String(), err)
	}
}

func TestChainNameJoinsTheTeamBeforeTheMatch(t *testing.T) {
	a, err := chainAct(chainDoc(), []string{"api"}, false, false, "%4")
	if err != nil || a.RecID != "chain:@api" {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestChainRenameNamesAChainFromAnyPane(t *testing.T) {
	a, err := chainAct(chainDoc(), []string{"rename", "api", "hearth"}, false, false, "")
	if err != nil || a.RecID != "chain:rename:api=hearth" {
		t.Fatalf("%+v %v", a, err)
	}
	for _, words := range [][]string{{"rename", "api"}, {"rename", "api", "two words"}, {"rename", "api", "a=b"}} {
		if _, err := chainAct(chainDoc(), words, false, false, ""); err == nil {
			t.Errorf("%q: no error", words)
		}
	}
}

func TestChainWhoBecomesPane(t *testing.T) {
	a, err := chainAct(chainDoc(), []string{"docs"}, false, false, "%3")
	if err != nil || a.RecID != "chain:%9" {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestUnchainWords(t *testing.T) {
	for name, c := range map[string]struct {
		words []string
		all   bool
		want  string
	}{
		"bare": {nil, false, "chain:-"}, "team": {[]string{"api"}, false, "chain:-@api"}, "all": {nil, true, "chain:-*"},
	} {
		a, err := unchainAct(c.words, c.all, "%3")
		if err != nil || a.RecID != c.want || a.From != "%3" {
			t.Errorf("%s: %+v %v", name, a, err)
		}
	}
	for name, c := range map[string]struct {
		words []string
		all   bool
	}{"two words": {[]string{"a", "b"}, false}, "team and all": {[]string{"a"}, true}} {
		if _, err := unchainAct(c.words, c.all, "%3"); err == nil || err.Error() != "unchain takes one chain: matchblox unchain [<chain>|--all]" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestChainListNeedsAPane(t *testing.T) {
	sock := isolate(t)
	t.Setenv("TMUX_PANE", "")
	chainService(t, sock, chainDoc(), "", "")
	err := cliChain(nil, false, false, false, io.Discard, sock)
	if err == nil || err.Error() != "chain needs a match: run it from an agent's pane" {
		t.Fatalf("err %v", err)
	}
}

func TestUnchain(t *testing.T) {
	sock := isolate(t)
	t.Setenv("TMUX_PANE", "%3")
	acts := chainService(t, sock, chainDoc(), "left api", "")
	var buf bytes.Buffer
	if err := cliUnchain(nil, false, &buf, sock); err != nil || buf.String() != "left api\n" {
		t.Fatalf("%q %v", buf.String(), err)
	}
	if a := <-acts; a.RecID != "chain:-" || a.From != "%3" {
		t.Fatalf("act %+v", a)
	}
	if err := cliUnchain([]string{"x", "y"}, false, io.Discard, sock); err == nil {
		t.Fatal("unchain took two words")
	}
}

func TestChainParsesItsFlags(t *testing.T) {
	fl, o := newFlags()
	words, err := positionals(fl, []string{"docs", "--off"})
	if err != nil || len(words) != 1 || !*o.off || *o.on {
		t.Fatalf("%q off %v on %v %v", words, *o.off, *o.on, err)
	}
	if _, _, rest, err := parseCommand([]string{"unchain"}); err != nil || len(rest) != 0 {
		t.Fatalf("unchain: %v", err)
	}
}

// TestCLIStokerQuitChain: matchblox stoker quit --chain <who> quits the
// stoker of one chain: the service finds it by who. With no --chain it
// quits the host stoker, as before.
func TestCLIStokerQuitChain(t *testing.T) {
	a, err := stokerQuitAct([]string{"quit"}, "api", "%7")
	if err != nil || a.RecID != "stoker:quit" || a.Confirm != "y" || a.From != "%7" || a.Text != "api" {
		t.Fatalf("act %+v, %v", a, err)
	}
	if a, err := stokerQuitAct([]string{"quit"}, "", ""); err != nil || a.Text != "" {
		t.Fatalf("no --chain: %+v, %v", a, err)
	}
	if _, err := stokerQuitAct([]string{"quit", "api"}, "", ""); err == nil {
		t.Fatal("quit takes no words")
	}
}

// TestCLIStokerNewParsesGo: matchblox stoker new --chain <who> gives the
// chain a stoker, with the gos of --go and the order's words. With no
// --go, it gives none.
func TestCLIStokerNewParsesGo(t *testing.T) {
	a, err := stokerNewAct([]string{"new", "merge", "on", "green"}, "api", "merges,kills", "%7")
	if err != nil {
		t.Fatal(err)
	}
	var ask struct {
		Chain  string   `json:"chain"`
		Words  string   `json:"words"`
		Grants []string `json:"grants"`
	}
	if a.RecID != "stoker:new" || a.Confirm != "y" || a.From != "%7" || json.Unmarshal([]byte(a.Text), &ask) != nil ||
		ask.Chain != "api" || ask.Words != "merge on green" || !slices.Equal(ask.Grants, []string{"merge", "kill"}) {
		t.Fatalf("act %+v ask %+v", a, ask)
	}
	a, err = stokerNewAct([]string{"new"}, "api", "", "")
	if err != nil || json.Unmarshal([]byte(a.Text), &ask) != nil || len(ask.Grants) != 0 || ask.Words != "" {
		t.Fatalf("no --go: %+v %v", ask, err)
	}
	if _, err := stokerNewAct([]string{"new"}, "", "", ""); err == nil {
		t.Error("new with no --chain makes an act")
	}
	if _, err := stokerNewAct([]string{"new"}, "api", "merges,pushes", ""); err == nil {
		t.Error("--go pushes makes an act")
	}
}

// TestCLIStokerOrder: matchblox stoker order <chain> [--go …] "<text>"
// gives a chain an order. With no --go it sends no goes at all: the
// service gives the host its own, and the person none.
func TestCLIStokerOrder(t *testing.T) {
	a, err := stokerOrderAct([]string{"order", "api", "merge", "on", "green"}, "merges,releases", "%7")
	if err != nil {
		t.Fatal(err)
	}
	var ask map[string]any
	if a.RecID != "stoker:order-chain" || a.Confirm != "y" || a.From != "%7" || json.Unmarshal([]byte(a.Text), &ask) != nil ||
		ask["chain"] != "api" || ask["words"] != "merge on green" || !reflect.DeepEqual(ask["grants"], []any{"merge", "release"}) {
		t.Fatalf("act %+v ask %+v", a, ask)
	}
	a, err = stokerOrderAct([]string{"order", "api", "go"}, "", "")
	ask = nil
	if err != nil || json.Unmarshal([]byte(a.Text), &ask) != nil {
		t.Fatalf("no --go: %v", err)
	}
	if _, in := ask["grants"]; in {
		t.Fatalf("no --go sends goes: %+v", ask)
	}
	for _, words := range [][]string{{"order"}, {"order", "api"}} {
		if _, err := stokerOrderAct(words, "", ""); err == nil {
			t.Errorf("%q makes an act", words)
		}
	}
	if _, err := stokerOrderAct([]string{"order", "api", "go"}, "pushes", ""); err == nil {
		t.Error("--go pushes makes an act")
	}
}

func TestSessionsJSONMarksChainStoker(t *testing.T) {
	d := cliDoc()
	d.StokerServer = "mbtest"
	d.Stokers = []state.ChainStoker{{ID: "s1", Chain: "c1", Name: "api"}}
	d.Sessions = append(d.Sessions,
		sample.Session{Pane: "%9@mbtest", Target: "stoker:1.1", Name: "boss"},
		sample.Session{Pane: "%8@mbtest", Target: "stoker-s1:1.1", Name: "stoker-s1"})
	var buf bytes.Buffer
	if err := writeSessions(&buf, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		switch r["pane"] {
		case "%8@mbtest":
			if r["stoker"] != true || r["stoker_id"] != "s1" || r["chain"] != "c1" {
				t.Fatalf("chain stoker row %v", r)
			}
		default:
			if _, ok := r["stoker_id"]; ok {
				t.Fatalf("%v: stoker_id", r)
			}
			if _, ok := r["chain"]; ok {
				t.Fatalf("%v: chain", r)
			}
		}
	}
}

func TestSessionsJSONUnchangedWithoutFamily(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSessions(&buf, cliDoc(), true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "stoker_id") || strings.Contains(buf.String(), `"chain"`) {
		t.Fatalf("family keys without a family: %s", buf.String())
	}
}

// TestSendCommandIsUnchanged: the paste act is the console's. matchblox
// send of a text of two lines is still a message: act, and the service's
// refusal of it reads as before (recorded before paste: came).
func TestSendCommandIsUnchanged(t *testing.T) {
	a, err := handAct(cliDoc(), "send", []string{"api", "fix the build\nthen run", "the e2e"}, 0, "", "%9")
	if err != nil || a.RecID != "message:%3" || a.Text != "fix the build\nthen run the e2e" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	var buf bytes.Buffer
	err = handOutcome(&buf, "send", "api", proto.Result{Err: "the message must be one line, without control keys"}, nil)
	if want := "send api: refused: the message must be one line, without control keys"; err == nil || err.Error() != want || buf.Len() != 0 {
		t.Fatalf("printed %q, err %v, want %q", buf.String(), err, want)
	}
}

// TestSendResolvesAWaitingMate: send names a mate that waits for recover by
// its name and reaches it by its session id. A live session wins the name,
// and other commands do not see a waiting mate.
func TestSendResolvesAWaitingMate(t *testing.T) {
	d := cliDoc()
	d.Chains = &state.ChainsView{Mates: []state.MateView{
		{Member: chains.Member{SessionID: "c-3"}, Wait: &state.WaitView{Name: "hearth-api", Conversation: "c-3"}},
		{Member: chains.Member{SessionID: "c-4"}, Wait: &state.WaitView{Name: "api", Conversation: "c-4"}},
	}}
	a, err := handAct(d, "send", []string{"hearth-api", "the fix is on main"}, 0, "", "%3")
	if err != nil || a.RecID != "message:sid:c-3" || a.Text != "the fix is on main" {
		t.Fatalf("waiting mate: %+v %v", a, err)
	}
	if a, err := handAct(d, "send", []string{"api", "hi"}, 0, "", "%9"); err != nil || a.RecID != "message:%3" {
		t.Fatalf("live session: %+v %v", a, err)
	}
	if _, err := handAct(d, "send", []string{"nope", "hi"}, 0, "", "%3"); err == nil || err.Error() != "no session named nope" {
		t.Fatalf("nope: %v", err)
	}
	if _, err := handAct(d, "hold", []string{"hearth-api"}, 0, "not now", ""); err == nil || err.Error() != "no session named hearth-api" {
		t.Fatalf("hold: %v", err)
	}
	var buf bytes.Buffer
	note := "hearth-api waits for recover: your line waits in its inbox (1 now)"
	if err := handOutcome(&buf, "send", "hearth-api", proto.Result{Note: note}, nil); err != nil || buf.String() != note+"\n" {
		t.Fatalf("printed %q, err %v", buf.String(), err)
	}
}

// TestSessionsJSONHasRecovered: a session matchblox recovered says how
// often, in sessions --json, on its line and in status's JSON.
func TestSessionsJSONHasRecovered(t *testing.T) {
	var d state.Doc
	d.Sessions = []sample.Session{{Name: "web", Pane: "%4", SessionID: "c1"}, {Name: "api", Pane: "%5", SessionID: "c2"}}
	d.Recovered = map[string]state.Recovered{"c1": {Name: "web", Pane: "%4", Count: 1, State: state.RecoverBack}}
	var b bytes.Buffer
	if err := writeSessions(&b, d, true); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(b.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if rows[0]["recovered"] != 1.0 || rows[1]["recovered"] != nil {
		t.Fatalf("rows %v, want recovered 1 for web alone", rows)
	}
	b.Reset()
	if err := writeSessions(&b, d, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if !strings.HasSuffix(lines[0], " r1") || strings.HasSuffix(lines[1], " r1") {
		t.Fatalf("%q, want web's line to end in r1", b.String())
	}
	st, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(st), `"recovered":{"c1":{"name":"web"`) {
		t.Fatalf("status JSON %s, want recovered", st)
	}
}
