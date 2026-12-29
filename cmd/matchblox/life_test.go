package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

func TestKillAndRenameNameThePane(t *testing.T) {
	a, err := lifeAct(cliDoc(), "kill", []string{"api"}, false, "%9")
	if err != nil || a.RecID != "kill:%3" || a.Text != "" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err = lifeAct(cliDoc(), "kill", []string{"%4"}, true, ""); err != nil || a.Text != "anyway" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err = lifeAct(cliDoc(), "rename", []string{"api", "ships-flake"}, false, ""); err != nil || a.RecID != "rename:%3" || a.Text != "ships-flake" {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestKillAndRenameRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		cmd   string
		words []string
		want  string
	}{
		"kill nobody":   {"kill", nil, "kill needs a session: matchblox kill <who>"},
		"kill two":      {"kill", []string{"api", "web"}, "kill takes one session"},
		"rename bare":   {"rename", []string{"api"}, "rename needs a name: matchblox rename <who> <name>"},
		"rename spaces": {"rename", []string{"api", "a", "b"}, "a name is one word"},
		"rename bad":    {"rename", []string{"api", "a.b"}, "a name is letters, digits"},
		"unknown":       {"kill", []string{"nope"}, "no session named nope"},
	} {
		if _, err := lifeAct(cliDoc(), c.cmd, c.words, false, ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// mergeDoc is cliDoc with api's ship of the given kind and merge argv.
func mergeDoc(kind string, merge []string) state.Doc {
	d := cliDoc()
	d.Ships = &ships.Report{Ships: []ships.Ship{{Repo: "o/r", Number: 4556, Stage: ships.StageGreen, Kind: kind, Merge: merge, Session: ships.SessionRef{Pane: "%3"}}}}
	return d
}

var prMerge = []string{"gh", "pr", "merge", "4556", "--squash", "-R", "o/r"}

// TestMergeActRefusals: the CLI merge is a tool an agent calls. Only a ship
// that waits for you and holds the merge argv Ships read becomes an act.
func TestMergeActRefusals(t *testing.T) {
	const none = "no ship of api waits for a merge"
	for name, c := range map[string]struct {
		doc   state.Doc
		words []string
		want  string
	}{
		"no who":                {cliDoc(), nil, "merge needs a session: matchblox merge <who>"},
		"two words":             {mergeDoc(ships.WaitsForYou, prMerge), []string{"api", "web"}, "merge takes one session"},
		"unknown who":           {mergeDoc(ships.WaitsForYou, prMerge), []string{"nope"}, "no session named nope"},
		"session with no ship":  {mergeDoc(ships.WaitsForYou, prMerge), []string{"%4"}, "no ship of web waits for a merge"},
		"no ships report":       {state.Doc{Sessions: cliDoc().Sessions}, []string{"api"}, none},
		"stuck, empty merge":    {mergeDoc(ships.Stuck, nil), []string{"api"}, none},
		"stuck, with merge":     {mergeDoc(ships.Stuck, prMerge), []string{"api"}, none},
		"waits, empty merge":    {mergeDoc(ships.WaitsForYou, nil), []string{"api"}, none},
		"waits, empty argv":     {mergeDoc(ships.WaitsForYou, []string{}), []string{"api"}, none},
		"running, with merge":   {mergeDoc(ships.Running, prMerge), []string{"api"}, none},
		"done, with merge":      {mergeDoc(ships.Done, prMerge), []string{"api"}, none},
		"unknown, with merge":   {mergeDoc(ships.Unknown, prMerge), []string{"api"}, none},
		"cliDoc ship, no merge": {cliDoc(), []string{"api"}, none},
	} {
		a, err := mergeAct(c.doc, c.words, "%9")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if a.RecID != "" || a.Confirm != "" {
			t.Errorf("%s: a refusal still built an act: %+v", name, a)
		}
	}
}

// TestMergeActDoesNotInventArgv: a ship that waits but holds no merge argv
// is refused. The CLI never makes up a gh pr merge line.
func TestMergeActDoesNotInventArgv(t *testing.T) {
	a, err := mergeAct(mergeDoc(ships.WaitsForYou, nil), []string{"api"}, "")
	if err == nil {
		t.Fatalf("built %+v from a ship with no merge argv", a)
	}
	if a.RecID != "" || a.Text != "" {
		t.Fatalf("act on error: %+v", a)
	}
}

func TestMergeActNamesTheShip(t *testing.T) {
	a, err := mergeAct(mergeDoc(ships.WaitsForYou, prMerge), []string{"api"}, "%9")
	if err != nil || a.RecID != "ship:o/r#4556" || a.Which != "secondary" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
}

// TestCLIMergeRefusesBeforeTheService: cliDoc's ship holds no merge argv, so
// the CLI refuses on its own words and sends no act.
func TestCLIMergeRefusesBeforeTheService(t *testing.T) {
	var buf bytes.Buffer
	err := cliMerge([]string{"api"}, &buf, switchService(t, proto.Result{Ran: [][]string{{"gh", "pr", "merge"}}}))
	if err == nil || err.Error() != "no ship of api waits for a merge" || buf.Len() != 0 {
		t.Fatalf("%v %q", err, buf.String())
	}
}

func TestNewTakesWhereAgentAndFirstMessage(t *testing.T) {
	a, err := newSessionAct([]string{"work", "on", "#88"}, newOpts{where: "/src/api", agent: "codex", branch: "feat/88", name: "n88"}, "%9", "/home/u")
	if err != nil || a.RecID != "new:session" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	var n proto.NewSession
	if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
		t.Fatal(err)
	}
	if n != (proto.NewSession{Where: "/src/api", Agent: "codex", Branch: "feat/88", Name: "n88", First: "work on #88"}) {
		t.Fatalf("%+v", n)
	}
	// Bare, it starts Claude Code here.
	if a, err = newSessionAct(nil, newOpts{}, "", "/home/u/src"); err != nil {
		t.Fatal(err)
	}
	var bare proto.NewSession
	if err := json.Unmarshal([]byte(a.Text), &bare); err != nil || bare != (proto.NewSession{Where: "/home/u/src", Agent: "claude"}) {
		t.Fatalf("%+v %v", bare, err)
	}
	// A relative --where is from here.
	if a, err = newSessionAct(nil, newOpts{where: "api"}, "", "/home/u/src"); err != nil || !strings.Contains(a.Text, `"where":"/home/u/src/api"`) {
		t.Fatalf("%s %v", a.Text, err)
	}
}

func TestSwitchNamesThePaneAndTheAgent(t *testing.T) {
	decode := func(a proto.Act) proto.SwitchAgent {
		t.Helper()
		var sw proto.SwitchAgent
		if err := json.Unmarshal([]byte(a.Text), &sw); err != nil {
			t.Fatal(err)
		}
		return sw
	}
	a, err := switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex"}, "%9")
	if err != nil || a.RecID != "switch:%3" || a.Confirm != "y" || a.From != "%9" {
		t.Fatalf("%+v %v", a, err)
	}
	if sw := decode(a); sw != (proto.SwitchAgent{Agent: "codex", Handoff: proto.DefaultHandoff}) {
		t.Fatalf("%+v", sw)
	}
	doc := cliDoc()
	doc.Accounts = map[string][]string{"codex": {"default", "team"}}
	for last, want := range map[string]string{"team": "team", "": "default", "gone": "default"} {
		doc.LastAccount = map[string]string{"codex": last}
		if a, err = switchAct(doc, []string{"api"}, switchOpts{agent: "codex"}, ""); err != nil || decode(a).Account != want {
			t.Fatalf("last %q: %+v %v, want account %q", last, a, err, want)
		}
	}
	none := ""
	if a, err = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", handoff: &none}, ""); err != nil || decode(a).Handoff != "" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", anyway: true}, ""); err != nil || !decode(a).Anyway {
		t.Fatalf("%+v %v", a, err)
	}
	// --extra adds to the service's switch prompt, as the console's extra field.
	if a, err = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", extra: "keep CSV only"}, ""); err != nil || decode(a).Handoff != proto.Handoff("keep CSV only") {
		t.Fatalf("%+v %v", a, err)
	}
	long := strings.Repeat("a", proto.ExtraLimit()+1)
	if _, err = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", extra: long}, ""); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("the extras are longer than %d characters", proto.ExtraLimit())) {
		t.Fatalf("too-long --extra: %v", err)
	}
	// A flag conflict is said before the service is asked anything.
	noSock := filepath.Join(t.TempDir(), "no.sock")
	for _, h := range []string{"x", ""} { // "" is --handoff "": no task
		if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex", extra: "y", handoff: &h}, io.Discard, noSock, nil); err == nil || !strings.HasPrefix(err.Error(), "--extra adds to the default handoff") {
			t.Fatalf("--extra with --handoff %q and no service: %v", h, err)
		}
	}
	if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex", extra: "y", preview: true}, io.Discard, noSock, nil); err == nil || err.Error() != "--preview reads the evidence and sends nothing: drop --extra" {
		t.Fatalf("--extra with --preview and no service: %v", err)
	}
	if err := (switchOpts{agent: "codex", extra: "  ", preview: true}).check(); err != nil {
		t.Fatalf("blank --extra with --preview: %v", err)
	}
	// The flag reaches the switch through the CLI's own parsing.
	if err := run([]string{"switch", "api", "--agent", "codex", "--extra", "x", "--handoff", "y"}); err == nil || !strings.HasPrefix(err.Error(), "--extra adds to the default handoff") {
		t.Fatalf("matchblox switch --extra --handoff: %v", err)
	}
	custom := "only explain the test"
	if _, err = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", extra: "x", handoff: &custom}, ""); err == nil || err.Error() != "--extra adds to the default handoff, which --handoff replaces: give one of them" {
		t.Fatalf("both flags: %v", err)
	}
}

func TestSwitchRefusals(t *testing.T) {
	doc := cliDoc()
	doc.Sessions = append(doc.Sessions, sample.Session{Name: "ghost", SessionID: "s6"})
	for name, c := range map[string]struct {
		words []string
		o     switchOpts
		want  string
	}{
		"nobody":   {nil, switchOpts{agent: "codex"}, "switch needs a session: matchblox switch <who> --agent <name>"},
		"no agent": {[]string{"api"}, switchOpts{}, "switch needs an agent or an account: --agent claude, codex, opencode or cursor-agent, or --account <name>"},
		"two":      {[]string{"api", "web"}, switchOpts{agent: "codex"}, "switch takes one session: matchblox switch <who> --agent <name>"},
		"unknown":  {[]string{"nope"}, switchOpts{agent: "codex"}, "no session named nope"},
		"no pane":  {[]string{"ghost"}, switchOpts{agent: "codex"}, "ghost is outside tmux: nothing to switch"},
	} {
		if _, err := switchAct(doc, c.words, c.o, ""); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// switchService serves cliDoc and answers every act with res.
func switchService(t *testing.T, res proto.Result) string {
	t.Helper()
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				c := transport.NewConn(nc)
				defer c.Close()
				_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
				_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc()})
				for {
					env, err := c.Recv()
					if err != nil {
						return
					}
					if env.Kind == proto.KindAct {
						r := res
						r.ActID = env.ID
						_ = c.Send(proto.KindResult, env.ID, r)
					}
				}
			}()
		}
	}()
	return sock
}

func TestSwitchJumpsOnlyAfterItRan(t *testing.T) {
	var jumped [][]string
	jump := func(argv []string) error { jumped = append(jumped, argv); return nil }
	o := switchOpts{agent: "codex"}

	var buf bytes.Buffer
	sock := switchService(t, proto.Result{Ran: [][]string{{"tmux", "respawn-pane"}}})
	if err := cliSwitch([]string{"api"}, o, &buf, sock, jump); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "switched api to codex\n" || len(jumped) != 1 || !slices.Equal(jumped[0], []string{"tmux", "switch-client", "-t", "%3"}) {
		t.Fatalf("%q %v", buf.String(), jumped)
	}

	buf.Reset()
	if err := cliSwitch([]string{"api"}, o, &buf, sock, nil); err != nil || buf.String() != "switched api to codex\n" {
		t.Fatalf("%q %v", buf.String(), err)
	}

	jumped = nil
	sock = switchService(t, proto.Result{Err: "api works: y again switches it mid-turn", Refused: true})
	err := cliSwitch([]string{"api"}, o, &buf, sock, jump)
	if err == nil || err.Error() != "switch api: refused: api works: y again switches it mid-turn" || jumped != nil {
		t.Fatalf("%v %v", err, jumped)
	}

	buf.Reset()
	sock = switchService(t, proto.Result{Ran: [][]string{{"tmux"}}})
	failing := func([]string) error { return errors.New("no client") }
	if err := cliSwitch([]string{"api"}, o, &buf, sock, failing); err != nil || !strings.Contains(buf.String(), "switched, but not jumped: no client") {
		t.Fatalf("%q %v", buf.String(), err)
	}
}

func TestNewWhereURLIsSentAsIs(t *testing.T) {
	where := func(o, here string) string {
		t.Helper()
		a, err := newSessionAct(nil, newOpts{where: o}, "", here)
		if err != nil {
			t.Fatal(err)
		}
		var n proto.NewSession
		if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
			t.Fatal(err)
		}
		return n.Where
	}
	here := t.TempDir()
	for _, url := range []string{"https://github.com/o/r", "git@github.com:o/r.git", "ssh://git@h/o/r", "gh:o/r"} {
		if got := where(url, here); got != url {
			t.Fatalf("url %q: %q", url, got)
		}
	}
	// what gitremote refuses is no URL: it is a path here, and never cloned
	for _, bad := range []string{"http://github.com/o/r", "file:///etc", "https://u:tok@github.com/o/r", "https://tok@github.com/o/r", "ext::sh -c x"} {
		if got := where(bad, here); got != filepath.Join(here, bad) {
			t.Fatalf("%q was sent as %q", bad, got)
		}
	}
	// a bare o/r is a path, there or not: a typo never clones
	if got := where("o/r", here); got != filepath.Join(here, "o", "r") {
		t.Fatalf("no folder: %q", got)
	}
	if got := where("src/api", here); got != filepath.Join(here, "src", "api") {
		t.Fatalf("src/api: %q", got)
	}
	if got := where("api", here); got != filepath.Join(here, "api") {
		t.Fatalf("path: %q", got)
	}
}

// A URL's new says what the clone came to, and is no refusal.
func TestNewSaysTheClone(t *testing.T) {
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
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
		c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Ran: [][]string{{"tmux", "new-session"}}, Note: "cloned o/r into ~/src/r"})
	}()
	var buf bytes.Buffer
	if err := cliNew(nil, newOpts{where: "gh:o/r"}, &buf, sock); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "cloning o/r…\ncloned o/r into ~/src/r\ntmux new-session\n"; got != want {
		t.Fatalf("said %q, want %q", got, want)
	}
}

func TestSwitchPreviewPrintsEvidenceWithoutJumping(t *testing.T) {
	var buf bytes.Buffer
	sock := switchService(t, proto.Result{Preview: "Goal: keep CSV. Next: verify exports."})
	err := cliSwitch([]string{"api"}, switchOpts{agent: "codex", preview: true}, &buf, sock, func([]string) error { t.Fatal("preview jumps to another pane"); return nil })
	if err != nil || !strings.Contains(buf.String(), "Goal: keep CSV") || strings.Contains(buf.String(), "switched api") {
		t.Fatalf("preview %q %v", buf.String(), err)
	}
}

func TestNewTakesAnAccount(t *testing.T) {
	a, err := newSessionAct(nil, newOpts{where: "/work/app", agent: "codex", account: "work"}, "", "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	var n proto.NewSession
	if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
		t.Fatal(err)
	}
	if n != (proto.NewSession{Where: "/work/app", Agent: "codex", Account: "work"}) {
		t.Fatalf("%+v", n)
	}
	// A new account is set up like the default unless --setup says otherwise.
	a, err = newSessionAct(nil, newOpts{where: "/work/app", account: "work", newAccount: true}, "", "/home/u")
	if err != nil || !strings.Contains(a.Text, `"new_account":true`) || !strings.Contains(a.Text, `"setup":"like-default"`) {
		t.Fatalf("%s %v", a.Text, err)
	}
	a, err = newSessionAct(nil, newOpts{account: "work", newAccount: true, setup: "copy"}, "", "/home/u")
	if err != nil || !strings.Contains(a.Text, `"setup":"copy"`) {
		t.Fatalf("%s %v", a.Text, err)
	}
}

func TestNewAccountNeedsAName(t *testing.T) {
	_, err := newSessionAct(nil, newOpts{newAccount: true}, "", "/home/u")
	if err == nil || !strings.Contains(err.Error(), "--new-account needs --account") {
		t.Fatalf("%v", err)
	}
}

func TestSetupNeedsNewAccount(t *testing.T) {
	_, err := newSessionAct(nil, newOpts{account: "work", setup: "copy"}, "", "/home/u")
	if err == nil || !strings.Contains(err.Error(), "--setup needs --new-account") {
		t.Fatalf("%v", err)
	}
	_, err = newSessionAct(nil, newOpts{account: "work", newAccount: true, setup: "bogus"}, "", "/home/u")
	if err == nil || !strings.Contains(err.Error(), "like-default, copy or empty") {
		t.Fatalf("%v", err)
	}
}

func TestNewAccountTakesNoFirstMessage(t *testing.T) {
	_, err := newSessionAct([]string{"fix", "it"}, newOpts{account: "work", newAccount: true}, "", "/home/u")
	if err == nil || !strings.Contains(err.Error(), "without a first message") {
		t.Fatalf("%v", err)
	}
}

// TestNewThatRanThoughLinksFailedSucceeds: a start whose shared entries did
// not all link ran: the command succeeds and prints the note.
func TestNewThatRanThoughLinksFailedSucceeds(t *testing.T) {
	var buf bytes.Buffer
	note := proto.NotLinked + "open /home/u/.claude: permission denied"
	if err := newOutcome(&buf, proto.Result{Ran: [][]string{{"tmux", "new-session"}}, Skipped: []string{note}}, false); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "tmux new-session\n"+note+"\n" {
		t.Fatalf("%q", buf.String())
	}
	if err := newOutcome(&buf, proto.Result{Skipped: []string{"tmux: a guard stopped it"}}, false); err == nil {
		t.Fatal("any other skip is a refusal")
	}
}

// TestSwitchThatRanThoughLinksFailedSaysSo: a switch whose account's new
// shared entries did not all link ran: it says so after it switched.
func TestSwitchThatRanThoughLinksFailedSaysSo(t *testing.T) {
	var buf bytes.Buffer
	note := proto.NotLinked + "open /home/u/.codex: permission denied"
	sock := switchService(t, proto.Result{Ran: [][]string{{"tmux", "respawn-pane"}}, Skipped: []string{note}})
	if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex"}, &buf, sock, nil); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "switched api to codex\n"+note+"\n" {
		t.Fatalf("%q", buf.String())
	}
}

// newStart is the result of a start of session w2 on a new account.
func newStart(skipped ...string) proto.Result {
	return proto.Result{Ran: [][]string{{"tmux", "new-session", "-d", "-s", "w2", "-n", "w2", "-c", "/work/app", "env", "codex"}}, Skipped: skipped}
}

// TestCLINewAccountFailureIsNotRefused: a start that ran and failed reads
// failed; only the service's refusal reads refused.
func TestCLINewAccountFailureIsNotRefused(t *testing.T) {
	o := newOpts{agent: "codex", account: "w2", newAccount: true}
	for _, c := range []struct {
		res  proto.Result
		want string
	}{
		{proto.Result{Err: "open /home/u/.codex/config.toml: permission denied"}, "new: failed: open /home/u/.codex/config.toml: permission denied"},
		{proto.Result{Err: "tmux new-session: exit status 1", Ran: [][]string{{"git"}}}, "new: failed: tmux new-session: exit status 1"},
		{proto.Result{Err: "the codex account w2 is busy with another start: start it when that ends", Refused: true}, "new: refused: the codex account w2 is busy with another start: start it when that ends"},
		{proto.Result{Skipped: []string{"a guard stopped it"}}, "new: refused: a guard stopped it"},
	} {
		var buf bytes.Buffer
		if err := cliNew(nil, o, &buf, switchService(t, c.res)); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v, want %q", c.res, err, c.want)
		}
	}
}

// TestCLINewAccountSaysWhereToSignIn: a started new account names its
// session to sign in in, after the notes of what it shared and skipped.
func TestCLINewAccountSaysWhereToSignIn(t *testing.T) {
	shared := proto.StillShared + "/home/u/.matchblox/accounts/codex/w2/rules -> /etc/rules: outside the default"
	var buf bytes.Buffer
	if err := cliNew(nil, newOpts{agent: "codex", account: "w2", newAccount: true}, &buf, switchService(t, newStart(shared, proto.CopyGoesOn))); err != nil {
		t.Fatal(err)
	}
	want := "tmux new-session -d -s w2 -n w2 -c /work/app env codex\n" + shared + "\n" + proto.CopyGoesOn + "\nsign in in w2\n"
	if buf.String() != want {
		t.Fatalf("%q, want %q", buf.String(), want)
	}
	// A start on an account that is there signs in already.
	buf.Reset()
	if err := cliNew(nil, newOpts{agent: "codex", account: "w2"}, &buf, switchService(t, newStart())); err != nil || strings.Contains(buf.String(), "sign in") {
		t.Fatalf("%q %v", buf.String(), err)
	}
}

// TestNewWaitDerivesFromCopyLimit: a start that may copy waits the copy's
// time limit on top of an act's; any other start an act's.
func TestNewWaitDerivesFromCopyLimit(t *testing.T) {
	home := t.TempDir()
	long := accounts.CopyLimit.Time + actWait
	copyAcct := accounts.Folder(home, "codex", "cp")
	if err := os.MkdirAll(copyAcct, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copyAcct, accounts.SetupFile), []byte("copy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.Prepare(home, "codex", accounts.Folder(home, "codex", "ld"), accounts.LikeDefault); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		o    newOpts
		want time.Duration
	}{
		{newOpts{agent: "codex", account: "nw", newAccount: true}, long},
		{newOpts{account: "nw", newAccount: true}, long},
		{newOpts{agent: "codex", account: "cp"}, long},
		{newOpts{agent: "codex", account: "ld"}, actWait},
		{newOpts{agent: "codex"}, actWait},
		{newOpts{agent: "codex", account: "~/.codex-old"}, actWait},
	} {
		if got := newWait(c.o, home); got != c.want {
			t.Errorf("%+v: %v, want %v", c.o, got, c.want)
		}
	}
}

// A git URL waits for its clone as long as cloneWait; a path, bare o/r
// and a refused URL wait as any start does.
func TestNewWaitForWaitsForAClone(t *testing.T) {
	home := t.TempDir()
	for _, c := range []struct {
		o    newOpts
		want time.Duration
	}{
		{newOpts{where: "https://github.com/o/r"}, cloneWait},
		{newOpts{where: "gh:o/r"}, cloneWait},
		{newOpts{where: "git@github.com:o/r.git"}, cloneWait},
		{newOpts{where: "https://github.com/o/r", newAccount: true}, max(cloneWait, accounts.CopyLimit.Time+actWait)},
		{newOpts{where: "/src/app"}, actWait},
		{newOpts{where: "o/r"}, actWait},
		{newOpts{where: "https://tok@github.com/o/r"}, actWait},
		{newOpts{}, actWait},
	} {
		if got := newWaitFor(c.o, home); got != c.want {
			t.Errorf("%+v: %v, want %v", c.o, got, c.want)
		}
	}
}

// TestCLISwitchFailureIsNotRefused: a switch that ran and failed reads
// failed; only the service's refusal reads refused.
func TestCLISwitchFailureIsNotRefused(t *testing.T) {
	for _, c := range []struct {
		res  proto.Result
		want string
	}{
		{proto.Result{Err: "tmux respawn-pane: exit status 1", Ran: [][]string{{"tmux", "rename-window"}}}, "switch api: failed: tmux respawn-pane: exit status 1"},
		{proto.Result{Err: "api runs codex already", Refused: true}, "switch api: refused: api runs codex already"},
	} {
		var buf bytes.Buffer
		if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex"}, &buf, switchService(t, c.res), nil); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v, want %q", c.res, err, c.want)
		}
	}
}

// TestSwitchWaitDerivesFromCopyLimit: a switch to an agent whose last
// account is a copy account may go on with its copy, and waits for it.
func TestSwitchWaitDerivesFromCopyLimit(t *testing.T) {
	home := t.TempDir()
	cp := accounts.Folder(home, "codex", "cp")
	if err := os.MkdirAll(cp, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp, accounts.SetupFile), []byte("copy\nincomplete\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := cliDoc()
	d.LastAccount = map[string]string{"codex": "cp", "claude": "default"}
	for agent, want := range map[string]time.Duration{"codex": accounts.CopyLimit.Time + actWait + proto.RefreshLimit, "claude": actWait + proto.RefreshLimit, "opencode": actWait + proto.RefreshLimit} {
		if got := switchWait(d, agent, home); got != want {
			t.Errorf("%s: %v, want %v", agent, got, want)
		}
	}
}

// TestCLINewStoppedAfterAStepSaysSo: a start a guard stopped after a step
// ran is neither refused nor failed: it says what ran.
func TestCLINewStoppedAfterAStepSaysSo(t *testing.T) {
	res := proto.Result{Ran: [][]string{{"git", "worktree", "add"}}, Skipped: []string{"tmux: a guard stopped it"}}
	var buf bytes.Buffer
	err := cliNew(nil, newOpts{agent: "codex"}, &buf, switchService(t, res))
	if want := "new: stopped after git worktree add: tmux: a guard stopped it"; err == nil || err.Error() != want {
		t.Fatalf("%v, want %q", err, want)
	}
}

func TestSwitchTakesNoRefresh(t *testing.T) {
	a, err := switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex", noRefresh: true}, "")
	var sw proto.SwitchAgent
	if err != nil || json.Unmarshal([]byte(a.Text), &sw) != nil || !sw.NoRefresh {
		t.Fatalf("--no-refresh: %+v %v", a, err)
	}
	if a, _ = switchAct(cliDoc(), []string{"api"}, switchOpts{agent: "codex"}, ""); strings.Contains(a.Text, "no_refresh") {
		t.Fatalf("a switch without --no-refresh asks to skip: %s", a.Text)
	}

	var buf bytes.Buffer
	sock := switchService(t, proto.Result{Preview: "Goal: keep CSV."})
	err = cliSwitch([]string{"api"}, switchOpts{agent: "codex", preview: true, noRefresh: true}, &buf, sock, nil)
	if err != nil || buf.String() != "Goal: keep CSV.\n" {
		t.Fatalf("--preview --no-refresh: %q %v", buf.String(), err)
	}
}

func TestSwitchWaitsForTheRefresh(t *testing.T) {
	home := t.TempDir()
	if got, want := switchWait(cliDoc(), "codex", home), newWait(newOpts{agent: "codex"}, home)+3*time.Minute; got < want {
		t.Fatalf("switch waits %v, want at least %v", got, want)
	}
}

func TestSwitchPrintsTheRefreshNote(t *testing.T) {
	for _, note := range []string{proto.RecordWritten, proto.NotRefreshed + "the refresh timed out after 3:00"} {
		var buf bytes.Buffer
		sock := switchService(t, proto.Result{Ran: [][]string{{"tmux", "respawn-pane"}}, Skipped: []string{note}})
		if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex"}, &buf, sock, nil); err != nil {
			t.Fatal(err)
		}
		if want := "switched api to codex\n" + note + "\n"; buf.String() != want {
			t.Fatalf("%q, want %q", buf.String(), want)
		}
	}
}

// refreshService answers a switch with a snapshot that shows its record
// refresh, then waits for the result until a switchnow act comes in.
func refreshService(t *testing.T, got chan<- proto.Act) string {
	t.Helper()
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		c := transport.NewConn(nc)
		defer c.Close()
		_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
		_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc()})
		var switchID string
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			if env.Kind != proto.KindAct {
				continue
			}
			var a proto.Act
			_ = json.Unmarshal(env.Body, &a)
			if strings.HasPrefix(a.RecID, proto.SwitchNowPrefix) {
				got <- a
				_ = c.Send(proto.KindResult, env.ID, proto.Result{Ran: [][]string{{"switch now"}}})
				_ = c.Send(proto.KindResult, switchID, proto.Result{ActID: switchID, Ran: [][]string{{"respawn-pane"}}, Skipped: []string{proto.NotRefreshed + "switched now"}})
				continue
			}
			switchID = env.ID
			_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc(), Refreshes: []proto.Refresh{{Pane: "%3", Name: "api", Agent: "claude"}}})
			_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc(), Refreshes: []proto.Refresh{{Pane: "%3", Name: "api", Agent: "claude"}}})
		}
	}()
	return sock
}

func TestSwitchTellsWhileTheRecordIsWrittenAndCtrlCSwitchesNow(t *testing.T) {
	got := make(chan proto.Act, 4)
	sock := refreshService(t, got)
	var stderr lockedBuffer
	interrupt := make(chan os.Signal, 2)
	armed, disarmed := 0, 0
	watch := &actWatch{pane: "%3", w: &stderr, interrupt: interrupt, arm: func() { armed++; interrupt <- os.Interrupt; interrupt <- os.Interrupt }, disarm: func() { disarmed++ }}
	a := proto.Act{RecID: "switch:%3", Confirm: "y", From: "%9"}
	res, err := doActWatching(sock, a, 5*time.Second, watch)
	if err != nil || len(res.Ran) != 1 || res.Ran[0][0] != "respawn-pane" {
		t.Fatalf("%+v %v", res, err)
	}
	if want := "api writes its task record first; Ctrl-C switches now\n"; stderr.String() != want {
		t.Fatalf("stderr %q, want %q", stderr.String(), want)
	}
	if armed != 1 || disarmed != 1 {
		t.Fatalf("armed %d times, disarmed %d", armed, disarmed)
	}
	if n := proto.SwitchNowPrefix + "%3"; len(got) != 1 || (<-got) != (proto.Act{RecID: n, From: "%9"}) {
		t.Fatalf("switchnow acts: %d", len(got))
	}
}

func TestSwitchWithNoRefreshSaysNothingToStderr(t *testing.T) {
	sock := switchService(t, proto.Result{Ran: [][]string{{"respawn-pane"}}})
	var stderr lockedBuffer
	watch := &actWatch{pane: "%3", w: &stderr, interrupt: make(chan os.Signal), arm: func() { t.Error("armed without a refresh") }, disarm: func() {}}
	if _, err := doActWatching(sock, proto.Act{RecID: "switch:%3", Confirm: "y"}, 5*time.Second, watch); err != nil || stderr.String() != "" {
		t.Fatalf("%q %v", stderr.String(), err)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestSwitchDisarmsWhenTheRecordWaitEnds: Ctrl-C keeps its default once the
// refresh row is gone, so it never sends a switchnow the service refuses.
func TestSwitchDisarmsWhenTheRecordWaitEnds(t *testing.T) {
	sock := isolate(t)
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	release := make(chan struct{})
	go func() {
		nc, err := l.Accept()
		if err != nil {
			return
		}
		c := transport.NewConn(nc)
		defer c.Close()
		_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
		for {
			env, err := c.Recv()
			if err != nil {
				return
			}
			if env.Kind != proto.KindAct {
				continue
			}
			_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc(), Refreshes: []proto.Refresh{{Pane: "%3", Name: "api"}}})
			_ = c.Send(proto.KindSnapshot, "", proto.State{Doc: cliDoc()})
			<-release
			_ = c.Send(proto.KindResult, env.ID, proto.Result{Ran: [][]string{{"respawn-pane"}}})
		}
	}()
	disarmed := make(chan struct{})
	watch := &actWatch{pane: "%3", w: io.Discard, interrupt: make(chan os.Signal), arm: func() {}, disarm: sync.OnceFunc(func() { close(disarmed) })}
	done := make(chan error, 1)
	go func() {
		_, err := doActWatching(sock, proto.Act{RecID: "switch:%3", Confirm: "y"}, 5*time.Second, watch)
		done <- err
	}()
	select {
	case <-disarmed:
	case <-time.After(3 * time.Second):
		t.Fatal("not disarmed after the refresh row went")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestCLISwitchPrintsTheFolder: a switch that ran says where the new agent
// started, and why not in the record's folder. The CLI shows no confirm and
// its doc can be older than the record, so it binds no folder.
func TestCLISwitchPrintsTheFolder(t *testing.T) {
	var buf bytes.Buffer
	refused := "/tmp is not a worktree of this repository: it starts in /r/main"
	sock := switchService(t, proto.Result{Ran: [][]string{{"tmux", "respawn-pane"}}, StartedIn: "/r/wt", WorkRefused: refused})
	if err := cliSwitch([]string{"api"}, switchOpts{agent: "codex"}, &buf, sock, nil); err != nil {
		t.Fatal(err)
	}
	if want := "switched api to codex\nstarted in /r/wt\n" + refused + "\n"; buf.String() != want {
		t.Errorf("printed %q; want %q", buf.String(), want)
	}

	doc := cliDoc()
	doc.Sessions[0].Work = "/r/wt"
	a, err := switchAct(doc, []string{"api"}, switchOpts{agent: "codex"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var sw proto.SwitchAgent
	if err := json.Unmarshal([]byte(a.Text), &sw); err != nil || sw.ExpectedFolder != "" {
		t.Errorf("ExpectedFolder %q (%v); want none", sw.ExpectedFolder, err)
	}
}

// TestMergeCommandNamesTheNext: matchblox merge acts on the pull request that
// the session's row names, not on the one that needs the person most.
func TestMergeCommandNamesTheNext(t *testing.T) {
	ref := ships.SessionRef{ID: "s1", Pane: "%1"}
	doc := state.Doc{Ships: &ships.Report{Ships: []ships.Ship{
		{Repo: "o/web", Number: 219, Session: ref, Kind: ships.Stuck, Word: "behind", OnlyBehind: true},
		{Repo: "o/web", Number: 214, Session: ref, Kind: ships.WaitsForYou, CanMerge: true, Merge: []string{"gh", "pr", "merge", "214"}},
	}}}
	doc.Sessions = []sample.Session{{Name: "kindle-web", Pane: "%1", SessionID: "s1", Ship: &sample.ShipSpot{State: "in", Repo: "o/web", Number: 214, Can: true}}}
	a, err := mergeAct(doc, []string{"kindle-web"}, "%9")
	if err != nil || a.RecID != "ship:o/web#214" {
		t.Errorf("%+v, %v", a, err)
	}
}
