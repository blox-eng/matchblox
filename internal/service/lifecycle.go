package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/remote"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/gitremote"
	"github.com/blox-eng/matchblox/internal/guard"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// A session's life from matchblox (#74): new starts an agent in a tmux
// session of its own, rename names its tmux session, its window and the
// agent alike, and kill ends the agent and closes its pane. Its worktree
// and its transcript stay.

// NewSessionID is the act that starts a session; its Text is a
// proto.NewSession.
const NewSessionID = "new:session"

// KillAnyway is the Text of a kill the builder confirmed a second time:
// the session works or waits for them.
const KillAnyway = "anyway"

// Startable are the agents matchblox starts, each with its way to take a
// name and a first message.
var Startable = []string{"claude", "codex", "opencode", sample.CursorAgent}

// cursorBins are the commands Cursor's CLI is installed as, the first one
// found the one a new session runs; `agent` only when it is Cursor's.
var cursorBins = []string{sample.CursorAgent, "agent"}

// agentBin is the command that starts agent here ("" when none is
// installed), agent itself but for Cursor's CLI.
func agentBin(agent string, look func(string) (string, error)) string {
	bins := []string{agent}
	if agent == sample.CursorAgent {
		bins = cursorBins
	}
	for _, b := range bins {
		path, err := look(b)
		if err != nil {
			continue
		}
		if b == "agent" && !cursorsAgent(path) {
			continue
		}
		return b
	}
	return ""
}

// cursorsAgent: the `agent` at path is Cursor's, a link into its installed
// versions. Other tools are called agent too.
func cursorsAgent(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	return err == nil && strings.Contains(filepath.ToSlash(real), "/cursor-agent/versions/")
}

// launchArgv is the agent's command, run as bin: Claude Code takes the
// session's name (--name, which its /rename changes later) and the first
// message as its prompt; Codex takes the prompt; Cursor takes it, after
// --trust when trust; OpenCode takes it with --prompt. extra goes right
// after bin.
func launchArgv(bin, agent, name, first string, trust bool, extra []string) []string {
	argv := append([]string{bin}, extra...)
	switch agent {
	case "claude":
		argv = append(argv, "--name", name)
	case "opencode":
		if first != "" {
			argv = append(argv, "--prompt")
		}
	case sample.CursorAgent:
		// The builder chose the directory: Cursor does not ask again
		// whether to trust it.
		if trust {
			argv = append(argv, "--trust")
		}
	}
	if first != "" {
		argv = append(argv, first)
	}
	return argv
}

// guardArgv is argv, an agent's own command for the session name, behind
// matchblox's redraw guard when the agent is Cursor: its CLI prints the
// whole chat again at each change of the terminal's width, and the guard
// shows the end of that only (#399). link is guardLink's; the guard runs on
// Linux and macOS. Any other agent or system, or no link: argv as it is.
func guardArgv(link, goos, agent, name string, argv []string) []string {
	if agent != sample.CursorAgent || link == "" || (goos != "linux" && goos != "darwin") {
		return argv
	}
	return slices.Concat([]string{"env", guard.SessionEnv + "=" + name, link, "guard", "--"}, argv)
}

// guardLink is the path the guard runs by: a link named guard.LinkName to
// this binary, beside the state file, made or pointed again here. tmux
// names a pane after its program, and the way back takes a pane named
// matchblox for a console: a guard under that name would get the home key
// typed into its agent. "" when the binary is not known or the link cannot
// be made: the agent then starts with no guard.
func (s *Service) guardLink() string {
	if s.Exe == "" || s.StatePath == "" {
		return ""
	}
	link := filepath.Join(filepath.Dir(s.StatePath), guard.LinkName)
	if to, err := os.Readlink(link); err == nil && to == s.Exe {
		return link
	}
	_ = os.Remove(link)
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return ""
	}
	if err := os.Symlink(s.Exe, link); err != nil {
		// Another launch made it in the same moment: that link serves too.
		if to, rerr := os.Readlink(link); rerr != nil || to != s.Exe {
			return ""
		}
	}
	return link
}

func (s *Service) runStep(argv []string) (string, error) {
	if s.TmuxOut != nil {
		return s.TmuxOut(argv)
	}
	out, err := exec.Command(argv[0], argv[1:]...).Output() //nolint:gosec // argv built here, never a shell string
	return string(out), err
}

// tmuxVersion is this machine's tmux for the hello, as tmux -V says it
// without "tmux ", or "none". It is the tmux a jump runs: the first in
// remote.HostPath, then PATH. Every hook says hello, so a version is read
// once a minute; "none" is read again at each hello, so a tmux installed
// since shows at once. The lock is not held while tmux runs.
func (s *Service) tmuxVersion() string {
	s.tmuxMu.Lock()
	if s.tmuxV != "" && time.Since(s.tmuxAt) < time.Minute {
		v := s.tmuxV
		s.tmuxMu.Unlock()
		return v
	}
	s.tmuxMu.Unlock()
	v := "none"
	if bin, ok := s.jumpTmux(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, bin, "-V").Output() //nolint:gosec // tmux of HostPath or PATH, a fixed argument
		cancel()
		if w := strings.TrimSpace(strings.TrimPrefix(string(out), "tmux ")); err == nil && w != "" {
			v = w
		}
	}
	if v != "none" {
		s.tmuxMu.Lock()
		s.tmuxV, s.tmuxAt = v, time.Now()
		s.tmuxMu.Unlock()
	}
	return v
}

// jumpTmux is the tmux a jump's shell finds: remote.HostPath goes before
// PATH there.
func (s *Service) jumpTmux() (string, bool) {
	look := s.LookPath
	if look == nil {
		look = exec.LookPath
	}
	home, _ := os.UserHomeDir()
	for _, dir := range strings.Split(strings.ReplaceAll(remote.HostPath, "$HOME", home), ":") {
		if !filepath.IsAbs(dir) {
			continue
		}
		if bin, err := look(filepath.Join(dir, "tmux")); err == nil {
			return bin, true
		}
	}
	bin, err := look("tmux")
	return bin, err == nil
}

func (s *Service) isDir(path string) bool {
	if s.IsDir != nil {
		return s.IsDir(path)
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// tmuxSessions are the names of the tmux sessions on server, and how many
// windows each holds, as the last sample listed every pane.
func (s *Service) tmuxSessions(server string) map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	windows := map[string]map[string]bool{}
	for _, p := range s.cur.Panes {
		if sv, _ := sample.SplitPane(p.ID); sv != server {
			continue
		}
		sess, rest, _ := strings.Cut(p.Target, ":")
		win, _, _ := strings.Cut(rest, ".")
		if windows[sess] == nil {
			windows[sess] = map[string]bool{}
		}
		windows[sess][win] = true
	}
	out := make(map[string]int, len(windows))
	for name, w := range windows {
		out[name] = len(w)
	}
	return out
}

// paneOfSession is the first pane of the session name on the builder's
// server, "" when the multiplexer lists none. An error is not "none": the
// caller must not treat a failed list as a missing session.
func (s *Service) paneOfSession(name string) (string, error) {
	listed, err := s.mux().ListStrict()
	if err != nil {
		return "", err
	}
	for _, p := range listed {
		if session, _, _ := strings.Cut(p.Target, ":"); session == name {
			return p.ID, nil
		}
	}
	return "", nil
}

func taken(name string) error {
	return fmt.Errorf("a tmux session is named %s already: choose another name", name)
}

// waitsOn tells if the session waits for the builder: a question or a
// permission prompt, by its hooks or its pane.
func (s *Service) waitsOn(pane string, x sample.Session) bool {
	if x.Ask != nil || x.Permits {
		return true
	}
	it, ok := s.queued(pane)
	return ok && stoker.Waits(it)
}

// kill ends the agent in pane and closes the pane: kill-pane hangs it up,
// and a TERM follows for an agent that outlived its pane. Both steps are
// guarded by the agent's pid and start time, so a pid reused since is
// never signalled. The builder confirms a second time (KillAnyway) for a
// session that works or waits. The stoker kills only a session at rest
// that you did not park, and only with the order's kills go or your y.
func (s *Service) kill(ctx context.Context, pane string, a proto.Act) proto.Result {
	if a.Confirm != "y" {
		return proto.Result{Err: "needs confirm"}
	}
	if s.switching(pane) {
		return proto.Result{Err: switchingAlready}
	}
	if _, own := s.unitOf(proto.Act{From: pane}); own {
		return proto.Result{Err: "the stoker is not killed here: Q on Machine › stoker quits it"}
	}
	x, ok := s.sessionAt(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	word := ""
	switch {
	case s.waitsOn(pane, x):
		word = "needs you"
	case x.Works():
		word = "works"
	}
	if u, agent := s.agentsUnit(a); agent {
		if u == nil {
			return proto.Result{Err: stokersOwn}
		}
		if word != "" {
			return proto.Result{Err: x.Name + " " + word + ": the stoker kills only a session at rest"}
		}
		if h, held := s.heldIn(pane, x); held && h.By == holds.ByYou {
			return proto.Result{Err: "parked by you: the stoker leaves it alone"}
		}
		if !s.killGo(u, a.From, pane) {
			s.askKill(u, a.From, pane, x)
			return proto.Result{Err: "the kill waits for the builder's go: it is on the card, y gives it"}
		}
	} else if word != "" && a.Text != KillAnyway {
		return proto.Result{Err: x.Name + " " + word + ": y again kills it mid-turn"}
	}
	// Before the step: the end it makes is calm, whatever a log says later.
	undo := s.intend(pane)
	release := s.holdPane(pane)
	res := s.Actions.Do(ctx, KillAction(pane, x), "y")
	release()
	if len(res.Ran) == 0 {
		undo()
	}
	if len(res.Ran) > 0 {
		res.Skipped = nil // the agent went with its pane: no TERM was needed
		s.renames.drop(pane)
	}
	return res
}

// KillAction is what kill runs: both steps guarded by the agent's pid
// and start time.
func KillAction(pane string, x sample.Session) advice.Action {
	steps := proto.KillSteps(pane, x.PID)
	g := advice.Guard{PID: x.PID, StartTicks: x.Start}
	guards := make([]advice.Guard, len(steps))
	for i := range guards {
		guards[i] = g
	}
	return advice.Action{Label: "kill", Steps: steps, Guards: guards, Destructive: true, Each: true}
}

// killGo tells if the stoker's kill of pane may go: the order gave kills,
// or the builder's y gave the go for this one, which it uses up.
func (s *Service) killGo(u *stokerUnit, from, pane string) bool {
	ok := false
	_ = s.updateDriven(u, func(d *stoker.Driven, grants []string) bool {
		if slices.Contains(grants, "kill") {
			ok = true
			return false
		}
		need := "kill:" + pane
		i := slices.Index(d.Steps[from], need)
		if i < 0 {
			return false
		}
		d.Steps[from], ok = slices.Delete(d.Steps[from], i, i+1), true
		return true
	})
	return ok
}

// askKill puts the kill of unit u's stoker on its card as a step that
// waits for the builder's y, once while it waits.
func (s *Service) askKill(u *stokerUnit, from, pane string, x sample.Session) {
	if u == nil {
		return
	}
	who := "stoker"
	if _, own := s.unitOf(proto.Act{From: from}); !own {
		if y, ok := s.sessionAt(from); ok {
			who = y.Name
		}
	}
	now := s.now()
	need := "kill:" + pane
	want := "matchblox kill " + x.Name
	e := stoker.Entry{
		ID: "go@" + now.UTC().Format(time.RFC3339Nano) + "/" + need, At: now, Session: x.SessionID, Name: who, Pane: from,
		Rule: stoker.RuleGo, State: stoker.StepWaits, Needs: need, Want: want, Argv: [][]string{{want}},
		Text: who + " wants to kill " + x.Name,
	}
	if stoker.LastGo(u.store.View().Run, e).State == stoker.StepWaits {
		return
	}
	if u.store.Append(e) == nil {
		s.refreshStoker()
	}
}

// switchAgent starts another agent in the session's place, its name, cwd
// and pane: one respawn-pane -k ends the agent there and starts the new
// one in the same pane, guarded by the old agent's pid and start time. It
// never closes the pane, and the new agent is named as the old one was
// (seatWindow, and Claude's --name), on the account it was last started on
// (switchAccount), its env on the command; the switch does not change that
// choice. A hold on the seat waits for the new agent's
// session id and moves to it (Rebind), and so does the match's place in
// its chain, its requests and its inbox (chains.Move); a guard that stops
// the switch, or a respawn that fails, puts them back as they were. The builder takes the seat
// back from the stoker, which drives it no more, and the old agent's
// queue state goes with it. Like kill, a session that works or waits
// takes a second confirm (Anyway).
func (s *Service) switchAgent(ctx context.Context, pane string, a proto.Act) proto.Result {
	release, refusal := s.claimSwitch(pane, nil)
	if refusal != "" {
		return refuseText(refusal)
	}
	defer release()
	return s.switchAgentSteps(ctx, pane, a, nil, nil, nil)
}

// switchAgentSteps is switchAgent for a hand off that shows its steps:
// step, when not nil, gets each of 1 to 3 as it begins. To another agent:
// 1 before the record refresh, 2 before the respawn, 3 once it ran. To
// another account: 1 before the respawn, 2 and 3 once the agent is up on
// it. allow, when not nil, is asked right before the respawn: its
// error refuses the switch, and the old agent runs on. stopped, when not
// nil, belongs to a record that keeps the pane, and runs for a move that
// failed after the old agent ended: no agent runs in the pane. The caller
// holds the pane's claim (claimSwitch) until it returns. Once the switch
// is past its first checks, its start, each step and its end or failure
// are a line of the standard error each.
func (s *Service) switchAgentSteps(ctx context.Context, pane string, a proto.Act, step func(int), allow func() error, stopped func()) (res proto.Result) {
	if step == nil {
		step = func(int) {}
	}
	if allow == nil {
		allow = func() error { return nil }
	}
	if a.Confirm != "y" {
		return refuseText("needs confirm")
	}
	if s.switching(pane) {
		return refuseText(switchingAlready)
	}
	var n proto.SwitchAgent
	if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
		return refuseText("the switch does not read: " + err.Error())
	}
	if n.Agent == "cursor" {
		n.Agent = sample.CursorAgent
	}
	x, ok := s.sessionAt(pane)
	_, own := s.unitOf(proto.Act{From: pane})
	move := ok && n.On != "" && x.Agent == n.Agent
	switch {
	case ok && n.ExpectedPID != 0 && (n.ExpectedPID != x.PID || n.ExpectedStart != x.Start):
		return refuseText("the session changed since this switch read it: switch again")
	case ok && x.Agent == n.Agent && !move:
		return refuseText(x.Name + " runs " + n.Agent + " already")
	case !slices.Contains(Startable, n.Agent):
		return refuseText(n.Agent + " is not an agent matchblox starts: claude, codex, opencode or cursor-agent")
	case s.agentBin(n.Agent) == "":
		return refuseText(n.Agent + " is not installed here")
	case !ok:
		return refuseText("no agent session in " + pane + " any more")
	case own:
		return refuseText("the stoker's session keeps its agent")
	case s.agentsPane(a):
		return refuseText("the stoker does not switch agents: the builder does")
	}
	if n.Handoff != "" {
		if err := proto.CheckFirst(n.Handoff, "the handoff"); err != nil {
			return refuse(err)
		}
	}
	if x.Cwd == "" {
		return refuseText(hiddenFolder(x.Name))
	}
	if move {
		// Claude Code keeps a conversation under the folder it was launched
		// in: the move starts there, and hands nothing over.
		n.Handoff, n.ExpectedFolder = "", ""
		_, acct, err := s.pickedAccount(n)
		if err == nil {
			err = s.checkMove(x, n.On, acct)
		}
		if err != nil {
			return refuseUnlessRead(err)
		}
	} else if work, _ := s.switchFolder(ctx, x); !s.isDir(work) {
		return refuseText("no directory " + work)
	}
	word := ""
	switch {
	case s.waitsOn(pane, x):
		word = "needs you"
	case x.Works():
		word = "works"
	}
	if word != "" && !n.Anyway {
		return refuseText(x.Name + " " + word + ": y again switches it mid-turn")
	}
	log := func(what string) { handoffLog(x, n.Agent, cmp.Or(n.On, n.Account), what) }
	log("starts")
	defer func() {
		if res.Err != "" {
			log("failed: " + res.Err)
		} else {
			log("done")
		}
	}()
	shown := step
	step = func(n int) {
		log(fmt.Sprintf("step %d", n))
		shown(n)
	}
	if !move {
		step(1)
	}
	// The refresh waits before the account is held: a wait of minutes would
	// hold up every start on that account.
	refresh, end, unmark, err := s.refreshRecord(ctx, x, n, word)
	if err != nil {
		return refuse(err)
	}
	defer unmark()
	// The refresh may have moved the record: the new agent starts where it
	// says now, and only where the sender's confirm named.
	work, workRefused := x.Cwd, ""
	if !move {
		work, workRefused = s.switchFolder(ctx, x)
	}
	switch {
	case n.ExpectedFolder != "" && work != n.ExpectedFolder:
		// The console showed a cached answer: the next merge asks Git again.
		s.works.forget(s.managedRecord(x))
		return refuseText("the workspace changed to " + work + ": switch again")
	case !s.isDir(work):
		return refuseText("no directory " + work)
	}
	start := x
	start.Cwd = work
	// The account is held before the hold moves: a switch it refuses
	// leaves the seat as it was.
	login, acct, err := s.pickedAccount(n)
	if err != nil {
		return refuseUnlessRead(err)
	}
	if n.Account != "" && login != n.Account {
		return refuseText(fmt.Sprintf("the last %s account is now %s: switch again", n.Agent, login))
	}
	var notes []string
	if acct != nil {
		unlock, err := s.holdAccount(n.Agent, acct)
		if err != nil {
			return refuseUnlessRead(err)
		}
		defer unlock()
		if acct.again {
			// It switches on the account as it is when that fails.
			rep, err := accounts.Prepare(s.home(), n.Agent, acct.folder, acct.mode)
			notes = prepareNotes(acct, rep, err)
		}
		notes = append(notes, s.syncAccount(n.Agent, acct)...)
	}
	if refresh != "" {
		notes = append(notes, refresh)
	}
	var argv []string
	var bundle string
	if !move {
		if argv, bundle, err = s.matchLaunch(ctx, n.Agent, x.Name, work, "", n.Handoff, true, acct, &start, refresh); err != nil {
			return refuse(err)
		}
	}
	// The capture takes time: a turn the latest state shows started during
	// it still takes the second y, and a new session there is not the one
	// the builder chose. A refresh the limit or a switch now cut short may
	// still run its own turn.
	cur, ok := s.sessionAt(pane)
	if !ok || cur.PID != x.PID || cur.Start != x.Start {
		_ = os.RemoveAll(bundle) // no match starts from it
		return refuseText("the session changed while this switch read it: switch again")
	}
	inTurn := s.waitsOn(pane, cur) || cur.Works()
	if end != refreshCut && word == "" && !n.Anyway && inTurn {
		_ = os.RemoveAll(bundle)
		if end == refreshTurnEnded {
			return refuseText(x.Name + " took your prompt while it wrote its record: switch again")
		}
		return refuseText(x.Name + " started a turn while this switch read it: switch again")
	}
	var from int64
	if move {
		// This read is the one the respawn acts on. A prompt that waits is
		// cut like a turn: what it asked for did not run.
		if argv, bundle, from, err = s.moveLaunch(x, login, acct, inTurn, stopped != nil && s.KeepPane != nil); err != nil {
			return refuse(err)
		}
	}
	if acct != nil && !move {
		argv = slices.Concat(accounts.EnvArgv(n.Agent, acct.folder, false), argv)
	}
	chosen := s.byPerson(a) && s.folderChosen(ctx, x, work)
	if chosen && !move {
		_ = s.markChosen(bundle, trustRoot(ctx, work)) // with none, a later switch asks once
	}
	h, held := s.heldIn(pane, x)
	if held {
		moving := h
		moving.Rebind = true
		if err := s.Holds.Set(moving); err != nil {
			return proto.Result{Err: err.Error()}
		}
	}
	trustNotes, untrust := s.trustClaude(ctx, n.Agent, work, chosen, acct)
	notes = append(notes, trustNotes...)
	release := s.holdPane(pane)
	act := SwitchAction(pane, start, s.seatWindow(pane, x), argv)
	s.mu.Lock()
	old := s.queue.HookedIn(pane)
	// Before the respawn: a sample of the pane with no agent in it must
	// not take the match for gone.
	if err := s.moveChainsLocked(x, true); err != nil {
		notes = append(notes, "chains: "+err.Error())
	}
	// The seat's next agent: the sample that sees it run fills it in.
	if s.Segments != nil && s.Segments.Switch(pane, x.PID, segments.Segment{Agent: n.Agent, Login: login, From: from}, s.now()) {
		if err := s.Segments.Save(); err != nil {
			notes = append(notes, "segments: "+err.Error())
		}
	}
	s.mu.Unlock()
	barred := allow()
	switch {
	case barred != nil:
		res = refuse(barred) // what follows puts the seat back as it was
		_ = os.RemoveAll(bundle)
	case move:
		step(1)
		res = s.Actions.Do(ctx, act, "y")
	default:
		step(2)
		res = s.Actions.Do(ctx, act, "y")
	}
	release()
	if res.Err != "" || len(res.Ran) < len(act.Steps) {
		untrust()
		s.mu.Lock()
		if err := s.moveChainsLocked(x, false); err != nil {
			res.Err = strings.TrimPrefix(res.Err+"; chains: "+err.Error(), "; ")
		}
		if s.Segments != nil {
			s.Segments.Unswitch(pane, x.PID)
			if err := s.Segments.Save(); err != nil {
				res.Err = strings.TrimPrefix(res.Err+"; segments: "+err.Error(), "; ")
			}
		}
		s.mu.Unlock()
		switch {
		case res.Err == "":
			// A guard stopped a step, maybe after the rename ran: the old
			// agent still runs, and the switch did not happen.
			res.Err = strings.Join(res.Skipped, "; ")
			res.Skipped = nil
			res.Refused = len(res.Ran) == 0
		case barred != nil:
		case len(res.Ran) == len(act.Steps)-1:
			res.Err += ": the pane may have no agent now"
		}
		if held {
			if err := s.Holds.Set(h); err != nil {
				res.Err = strings.TrimPrefix(res.Err+"; "+err.Error(), "; ")
			}
		}
		return res
	}
	if !move {
		step(3)
	}
	res.Skipped = append(res.Skipped, notes...)
	res.StartedIn, res.WorkRefused = work, workRefused
	s.undrive(pane)
	s.renames.drop(pane)
	s.mu.Lock()
	s.chainsLocked().Restamp(memberOf(x), s.now()) // the new agent has its 2 minutes from the respawn
	s.queue.Forget(old, s.now())
	s.cur.Queue = s.queue.Items()
	s.mu.Unlock()
	if move {
		why, note, failed := s.moved(ctx, bundle, x.Name, login, func() { step(2); step(3) })
		res.Err = why
		if note != "" {
			log(note)
			res.Skipped = append(res.Skipped, note)
		}
		if failed {
			untrust()
			if stopped != nil {
				stopped()
			}
		}
	}
	s.sampleSoon()
	return res
}

// handoffLog writes one line of x's hand off to agent on account ("": the
// one it was last started on) to the standard error, which the user unit
// keeps in its journal. A name and a reason come from a session: none may
// end the line or draw on the terminal that shows the log.
func handoffLog(x sample.Session, agent, account, what string) {
	to := agent
	if account != "" {
		to += " on " + account
	}
	fmt.Fprintf(os.Stderr, "matchblox: hand off %s (%s) to %s: %s\n", logWord(x.Name), logWord(x.Pane), logWord(to), logWord(what))
}

// hiddenFolder is the refusal of a switch whose session shows matchblox
// no folder to start the next agent in.
func hiddenFolder(name string) string {
	return "matchblox cannot read the folder " + name + " works in: kill it and start the agent with matchblox new --where <folder>"
}

// switchAccount is the account a switch starts agent on, and its label as
// the clients are given it: the state's LastAccount, from the accounts as
// they are now. That is the one agent was last started on when it is
// listed and a start takes it (a hand-made folder under the spelling the
// list shows), else default with a nil account. What a confirm shows is
// what runs. It never makes an account.
func (s *Service) switchAccount(agent string) (string, *onAccount) {
	if !slices.Contains(accountAgents, agent) {
		return "default", nil
	}
	s.mu.Lock()
	sessions := s.sampled
	s.mu.Unlock()
	known, _ := s.knownAccounts(sessions)
	label, ok := s.lastListed(known)[agent]
	if !ok || label == "default" {
		return "default", nil
	}
	acct, err := s.account(proto.NewSession{Agent: agent, Account: label})
	if err != nil || acct == nil || acct.fresh {
		return "default", nil
	}
	return label, acct
}

// seatWindow is the name the seat's window takes before a switch, so the
// new agent is named as the old one was: "" when tmux names the new agent
// so already. A window tmux names after its command gives way to the tmux
// session's name, and a window someone named keeps its name, as does one
// the seat shares with another pane.
func (s *Service) seatWindow(pane string, x sample.Session) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.cur.Panes, func(p sample.Pane) bool { return p.ID == pane })
	if i < 0 {
		return ""
	}
	p := s.cur.Panes[i]
	session, _, _ := strings.Cut(p.Target, ":")
	if x.Name == "" || x.Name == session || sample.WindowNamed(p, x.Agent) {
		return ""
	}
	server, _ := sample.SplitPane(pane)
	window := windowOf(p.Target)
	for _, o := range s.cur.Panes {
		if o.ID == pane {
			continue
		}
		if srv, _ := sample.SplitPane(o.ID); srv == server && windowOf(o.Target) == window {
			return ""
		}
	}
	return x.Name
}

// windowOf is the session:window of a pane's session:window.pane target.
func windowOf(target string) string {
	if i := strings.LastIndex(target, "."); i >= 0 {
		return target[:i]
	}
	return target
}

// SwitchAction is what switchAgent runs: one respawn-pane, after naming
// the window when window is set, each guarded by the old agent's pid and
// start time.
func SwitchAction(pane string, x sample.Session, window string, argv []string) advice.Action {
	m := mux.Tmux{}
	guard := advice.Guard{PID: x.PID, StartTicks: x.Start}
	a := advice.Action{Label: "switch", Destructive: true}
	if window != "" {
		a.Steps = append(a.Steps, m.Rename(pane, window)...)
		a.Guards = append(a.Guards, guard)
	}
	a.Steps = append(a.Steps, m.Respawn(pane, x.Cwd, nil, argv)...)
	a.Guards = append(a.Guards, guard)
	return a
}

// renameState keeps the renames that wait for their session's rest.
type renameState struct {
	mu   sync.Mutex
	wait map[string]pendingRename
}

type pendingRename struct {
	name string
	pid  int
}

func (r *renameState) set(pane string, p pendingRename) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.wait == nil {
		r.wait = map[string]pendingRename{}
	}
	r.wait[pane] = p
}

func (r *renameState) drop(pane string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.wait, pane)
}

func (r *renameState) all() map[string]pendingRename {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]pendingRename, len(r.wait))
	for k, v := range r.wait {
		out[k] = v
	}
	return out
}

// names are the names that wait, by pane. Nil: none.
func (r *renameState) names() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.wait) == 0 {
		return nil
	}
	out := make(map[string]string, len(r.wait))
	for pane, p := range r.wait {
		out[pane] = p.name
	}
	return out
}

// agentBin is the command that starts agent on this machine.
func (s *Service) agentBin(agent string) string {
	look := s.LookPath
	if look == nil {
		look = exec.LookPath
	}
	return agentBin(agent, look)
}

// startable are the agents of Startable installed here.
func (s *Service) startable() []string {
	look := s.LookPath
	if look == nil {
		look = exec.LookPath
	}
	var out []string
	for _, a := range Startable {
		if agentBin(a, look) != "" {
			out = append(out, a)
		}
	}
	return out
}

// rename names the session in pane: its window, its tmux session when the
// agent is that session's one window, and a Claude Code agent with
// /rename, so all of them read the same. Claude Code takes /rename only
// at rest, so a busy one is renamed, both sides at once, when it rests.
func (s *Service) rename(ctx context.Context, pane string, a proto.Act) proto.Result {
	name := strings.TrimSpace(a.Text)
	if err := proto.CheckName(name); err != nil {
		return proto.Result{Err: err.Error()}
	}
	if _, own := s.unitOf(proto.Act{From: pane}); own {
		return proto.Result{Err: "the stoker's session keeps its name"}
	}
	x, ok := s.sessionAt(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	server, _ := sample.SplitPane(pane)
	if _, in := s.tmuxSessions(server)[name]; in && name != x.TmuxSession() {
		return proto.Result{Err: taken(name).Error()}
	}
	if x.Agent == "claude" && (!s.resting(pane) || s.waitsOn(pane, x)) {
		s.renames.set(pane, pendingRename{name: name, pid: x.PID})
		s.mu.Lock()
		s.cur.Renames = s.renames.names()
		s.mu.Unlock()
		s.broadcast()
		return proto.Result{Skipped: []string{x.Name + " renames when it rests"}}
	}
	s.renames.drop(pane)
	return s.doRename(ctx, pane, x, name)
}

func (s *Service) doRename(ctx context.Context, pane string, x sample.Session, name string) proto.Result {
	server, _ := sample.SplitPane(pane)
	one := s.tmuxSessions(server)[x.TmuxSession()] == 1
	release := s.holdPane(pane)
	defer release()
	res := s.Actions.Do(ctx, RenameAction(pane, x, name, one), "y")
	if res.Err == "" && s.Segments != nil {
		s.nameSeat(pane, x.PID, name)
	}
	return res
}

// nameSeat gives the seat of process pid in pane the builder's name and shows it at once.
func (s *Service) nameSeat(pane string, pid int, name string) {
	s.mu.Lock()
	if !s.Segments.Rename(pane, pid, name) {
		s.mu.Unlock()
		return
	}
	if s.seatNames == nil {
		s.seatNames = map[seatKey]string{}
	}
	s.seatNames[seatKey{pane, pid}] = name
	s.applySeatsLocked()
	if err := s.Segments.Save(); err != nil {
		s.cur.Errors = append(s.cur.Errors, "segments: "+err.Error())
	}
	s.mu.Unlock()
	s.broadcast()
}

// RenameAction is what rename runs: the agent's /rename first, guarded
// as a message at rest, so a guard that stops it leaves tmux as it was.
func RenameAction(pane string, x sample.Session, name string, one bool) advice.Action {
	a := advice.Action{Label: "rename", Destructive: true, Steps: panes.RenameSteps(pane, x.Agent, name, one)}
	if x.Agent == "claude" {
		g := advice.Guard{MessagePane: pane, MessagePID: x.PID, RestPane: pane}
		a.Guards = []advice.Guard{g, g}
	}
	return a
}

// renameAtRest runs the renames whose session rests now. One whose agent
// is gone or replaced is dropped.
func (s *Service) renameAtRest(ctx context.Context) {
	for pane, p := range s.renames.all() {
		x, ok := s.sessionAt(pane)
		switch {
		case !ok || x.PID != p.pid:
			s.renames.drop(pane)
		case s.resting(pane) && !s.waitsOn(pane, x):
			s.renames.drop(pane)
			s.doRename(ctx, pane, x, p.name)
		}
	}
}

// connKey holds, in an act's context, the context that ends when the
// act's connection closes: only a git URL's clone takes it.
type connKey struct{}

// newSession starts an agent in a tmux session of its own on the
// builder's server, never the stoker's: the session, its window and the
// agent share one name. With a branch it first adds a worktree for it
// next to the repository, branched from origin's default branch (or HEAD)
// and tracking nothing, so a bare push never goes to main. The stoker
// starts sessions only in a run, each a message toward max_steps, and the
// session it starts is one it drives from its first second. A git URL in
// Where is cloned first (act refuses it from an agent's pane), or the
// clone the builder has is used: Note says which.
func (s *Service) newSession(ctx context.Context, a proto.Act) proto.Result {
	n, err := readNew(a.Text)
	if err != nil {
		return refuse(err)
	}
	n.Brief = a.Brief
	if s.agentsPane(a) && (n.NewAccount || n.Account != "" && n.Account != "default") {
		return refuse(errors.New("the stoker starts on default only"))
	}
	note, cloned := "", n.Cloned
	kept := "" // said with a refusal after the clone: the clone stays
	if r, ok := s.whereRemote(n.Where); ok {
		// What is refused anyway is refused before a clone, not after.
		if _, err := s.checkNew(n); err != nil {
			return refuseUnlessRead(err)
		}
		cctx := ctx
		if c, ok := ctx.Value(connKey{}).(context.Context); ok {
			cctx = c
		}
		dir, line, fresh, msg := s.cloneForNew(cctx, r)
		if msg != "" {
			return proto.Result{Err: msg}
		}
		n.Where, note, cloned = dir, line, fresh
		if fresh {
			kept = fmt.Sprintf("%s is cloned into %s", r.Slug(), tildeIn(dir))
		}
	}
	where := n.Where // newSteps expands a leading ~ in its own copy
	if rest, ok := cutHome(where); ok {
		where = filepath.Join(s.home(), rest)
	}
	steps, name, dir, acct, err := s.newSteps(ctx, n)
	if err != nil {
		return withKept(refuseUnlessRead(err), kept)
	}
	act := advice.Action{Label: "new session"}
	var launch []string
	first := n.First
	if acct != nil {
		launch = accounts.EnvArgv(n.Agent, acct.folder, acct.fresh)
		if acct.fresh {
			// The builder signs in in the session: no first message.
			first = ""
			act.Label = newAccountLabel(n.Agent, acct.name, string(acct.mode))
			act.Destructive = true
		}
	}
	// A folder just cloned, here or by the console for this session, is
	// not one the builder chose: Cursor asks whether to trust it. A
	// checkout already there is trusted, as N's Have rows are.
	launch = slices.Concat(launch, launchArgv(s.agentBin(n.Agent), n.Agent, name, first, !cloned, accountArgs(n.Agent, acct)))
	steps = append(steps, s.mux().Start(mux.Start{Name: name, Dir: dir, Detached: true, Argv: launch})...)
	act.Steps = steps
	// made: this call makes the folder, and takes it away when the start
	// fails, so a retry finds no account.
	made := false
	if acct != nil {
		unlock, err := s.holdAccount(n.Agent, acct)
		if err != nil {
			return withKept(refuseUnlessRead(err), kept)
		}
		defer unlock()
	}
	chosen := !cloned && !a.Brief && s.byPerson(a) // a rule's match runs where its proposal says
	var shared []string                            // what of the trust did not come along
	// Only a confirmed act makes a folder: a dry plan leaves the disk as it
	// was. A like-default account gets what the default gained since; when
	// that fails, it starts as it is. What a copy left shared or out, and
	// whether it ended, goes in the result as notes.
	var notes []string
	switch {
	case acct != nil && acct.fresh && a.Confirm == "y":
		_, err := os.Lstat(acct.folder)
		made = errors.Is(err, fs.ErrNotExist)
		rep, err := accounts.Prepare(s.home(), n.Agent, acct.folder, acct.mode)
		if err != nil {
			s.unmake(made, acct.folder)
			return proto.Result{Err: err.Error()}
		}
		notes = prepareNotes(acct, rep, nil)
	case acct != nil && acct.again:
		rep, err := accounts.Prepare(s.home(), n.Agent, acct.folder, acct.mode)
		notes = prepareNotes(acct, rep, err)
	}
	if a.Confirm == "y" {
		shared = s.syncAccount(n.Agent, acct)
		notes = append(notes, shared...)
		prepared, bundle, err := s.matchLaunch(ctx, n.Agent, name, dir, n.Branch, first, !cloned, acct, nil, "")
		if err != nil {
			s.unmake(made, acct.folderOrEmpty())
			return withKept(refuse(err), kept)
		}
		if chosen {
			_ = s.markChosen(bundle, trustRoot(ctx, cmp.Or(where, dir))) // with none, a later switch asks once
		}
		if acct != nil {
			prepared = slices.Concat(accounts.EnvArgv(n.Agent, acct.folder, acct.fresh), prepared)
		}
		steps[len(steps)-1] = s.mux().Start(mux.Start{Name: name, Dir: dir, Detached: true, Argv: prepared})[0]
		act.Steps = steps
	}
	// The branch the session starts from, read before the agent can change
	// it. A new worktree has the new branch checked out: the review diffs
	// that against the host's default branch, which the worktree came from.
	startBranch := ""
	var defaults map[string]review.RemoteDefault
	if a.Confirm == "y" {
		if n.Branch == "" {
			startBranch = s.startBranchOf(ctx, dir)
		}
		from := dir // a new worktree is not there yet: its repository has the same refs
		if !s.isDir(from) {
			from = n.Where
			if rest, ok := cutHome(from); ok {
				from = filepath.Join(s.home(), rest)
			}
		}
		defaults = s.remoteDefaultsOf(ctx, from)
	}
	untrust := func() {}
	if a.Confirm == "y" && len(shared) == 0 { // one note is enough for one file
		var trustNotes []string
		trustNotes, untrust = s.trustClaude(ctx, n.Agent, cmp.Or(where, dir), chosen, acct)
		notes = append(notes, trustNotes...)
	}
	res := s.Actions.Do(ctx, act, a.Confirm)
	if note != "" && res.Err == "" {
		res.Note = note
	}
	if res.Err != "" || len(res.Ran) < len(steps) {
		untrust()
		s.unmake(made, acct.folderOrEmpty())
		return res
	}
	res.Skipped = append(res.Skipped, notes...)
	s.recordStartBranch(ctx, name, dir, startBranch)
	s.recordRemoteDefaults(defaults)
	var pane string
	var listErr error
	if s.agentsPane(a) || (acct != nil && acct.fresh) {
		pane, listErr = s.paneOfSession(name)
	}
	if u, agent := s.agentsUnit(a); agent {
		s.recordNew(u, pane, name, res.Ran)
		s.awaitJoin(u, pane, name)
	} else {
		s.rememberStart(n, acct) // the stoker's starts are not the builder's choice
	}
	switch {
	case acct == nil || !acct.fresh:
	case pane != "":
		go s.driveSignIn(ctx, pane, n.Agent, name)
	case listErr != nil:
		// The session may be up; a failed list is not "no pane".
	default:
		// No pane to drive: the builder signs in by hand, told by the
		// session's name.
		s.signIns.set(name, SignInByHand)
		s.noteSignIn()
	}
	s.addUsed(where, dir) // dir is the worktree, if a branch asked for one
	select {
	case s.sampleKick <- struct{}{}:
	default: // a sample is asked for already
	}
	return res
}

// withKept adds, to the error of res, that a clone it came after is there.
func withKept(res proto.Result, kept string) proto.Result {
	if res.Err != "" && kept != "" {
		res.Err += " (" + kept + ")"
	}
	return res
}

// readNew reads new:session's Text; "cursor" is Cursor's CLI.
func readNew(text string) (proto.NewSession, error) {
	var n proto.NewSession
	if err := json.Unmarshal([]byte(text), &n); err != nil {
		return n, errors.New("the new session does not read: " + err.Error())
	}
	if n.Agent == "cursor" {
		n.Agent = sample.CursorAgent
	}
	return n, nil
}

// whereRemote reads Where as a git URL: never a full path or one from ~,
// and never a bare o/r, which is a path. The console clones the shorthand
// through clone:plan and clone:start, not here.
func (s *Service) whereRemote(where string) (gitremote.Remote, bool) {
	t := strings.TrimSpace(where)
	if t == "" || filepath.IsAbs(t) || strings.HasPrefix(t, "~") || !gitremote.Explicit(t) {
		return gitremote.Remote{}, false
	}
	return s.remoteOf(t)
}

// newClones tells if a new:session's Text asks for a clone.
func (s *Service) newClones(text string) bool {
	n, err := readNew(text)
	if err != nil {
		return false
	}
	_, ok := s.whereRemote(n.Where)
	return ok
}

// checkNew checks what a new session asks for that needs no folder: the
// agent, its account, the first message and a name given. It returns the
// account (nil: the default sign-in).
func (s *Service) checkNew(n proto.NewSession) (*onAccount, error) {
	look := s.LookPath
	if look == nil {
		look = exec.LookPath
	}
	if !slices.Contains(Startable, n.Agent) {
		return nil, fmt.Errorf("%s is not an agent matchblox starts: claude, codex, opencode or cursor-agent", n.Agent)
	}
	acct, err := s.account(n)
	if err != nil {
		return nil, err
	}
	if agentBin(n.Agent, look) == "" {
		return nil, fmt.Errorf("%s is not installed here", n.Agent)
	}
	if n.First != "" && n.Brief {
		if err := proto.CheckBrief(n.First); err != nil {
			return nil, err
		}
	} else if n.First != "" {
		if err := proto.CheckFirst(n.First, "the first message"); errors.Is(err, proto.ErrDash) {
			return nil, errors.New("a first message does not start with -")
		} else if err != nil {
			return nil, err
		}
	}
	if n.Name != "" {
		if err := s.checkName(n.Name); err != nil {
			return nil, err
		}
	}
	return acct, nil
}

// checkName refuses a bad name, or one a tmux session has.
func (s *Service) checkName(name string) error {
	if err := proto.CheckName(name); err != nil {
		return err
	}
	if _, in := s.tmuxSessions("")[name]; in {
		return taken(name)
	}
	return nil
}

// newSteps checks a new session and builds the worktree's step, if any.
// It returns the session's name, the directory it starts in and its
// account.
func (s *Service) newSteps(ctx context.Context, n proto.NewSession) (steps [][]string, name, dir string, acct *onAccount, err error) {
	if acct, err = s.checkNew(n); err != nil {
		return nil, "", "", nil, err
	}
	if rest, ok := cutHome(n.Where); ok {
		n.Where = filepath.Join(s.home(), rest)
	}
	if !filepath.IsAbs(n.Where) {
		return nil, "", "", nil, errors.New("a new session starts in a full path")
	}
	dir = filepath.Clean(n.Where)
	if !s.isDir(dir) {
		return nil, "", "", nil, fmt.Errorf("no directory %s", dir)
	}
	if n.Branch != "" {
		add := s.WorktreeStep
		if add == nil {
			add = worktreeStep
		}
		step, wt, err := add(ctx, dir, n.Branch)
		if err != nil {
			return nil, "", "", nil, err
		}
		steps, dir = append(steps, step), wt
	}
	name = n.Name
	if name == "" {
		name = proto.NameOf(filepath.Base(dir))
		if err := s.checkName(name); err != nil {
			return nil, "", "", nil, err
		}
	}
	return steps, name, dir, acct, nil
}

// onAccount is the account a new session starts on: its folder, whether it
// is made now, and how it is set up. again: an existing like-default
// account, or a copy that did not end, that is prepared again before it
// starts.
type onAccount struct {
	name, folder string
	fresh, again bool
	hand         bool // a hand-made folder a live session runs on
	mode         accounts.Mode
}

// errBusy, errGone and errThere are holdAccount's refusals.
var (
	errBusy  = errors.New("busy with another start")
	errGone  = errors.New("gone")
	errThere = errors.New("there already")
)

// holdAccount holds acct's folder until the returned func is called. It
// never waits: a folder another start or switch holds, from its setup
// through tmux, is refused at once as busy, and one whose history joins
// the agent's home right now with words of its own. Under the
// hold it checks the account again, as the check before may be old: a new
// account another start made since is there already, and an account that
// was there and is gone since (a new account whose start failed took it
// away) is refused. A hand-made folder is checked by its live session
// only, as account does.
func (s *Service) holdAccount(agent string, acct *onAccount) (func(), error) {
	m, _ := s.accountLocks.LoadOrStore(acct.folder, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	if !mu.TryLock() {
		if _, joins := s.joining.Load(acct.folder); joins {
			return nil, errors.New(proto.JoinsNow(acct.name))
		}
		return nil, fmt.Errorf("the %s account %s is %w: start it when that ends", agent, acct.name, errBusy)
	}
	if acct.hand {
		return mu.Unlock, nil // checked by its live session, not on disk
	}
	have, _, err := accounts.List(s.home(), agent)
	switch there := slices.Contains(have, acct.name); {
	case err != nil:
	case acct.fresh && there:
		err = alreadyThere(agent, acct.name)
	case !acct.fresh && !there:
		err = fmt.Errorf("the %s account %s is %w", agent, acct.name, errGone)
	}
	if err != nil {
		mu.Unlock()
		return nil, err
	}
	return mu.Unlock, nil
}

// refuse is the result of a start or a switch the service refused:
// nothing ran.
func refuse(err error) proto.Result {
	return proto.Result{Err: err.Error(), Refused: true}
}

func refuseText(why string) proto.Result { return refuse(errors.New(why)) }

// refuseUnlessRead refuses for err, unless err is a file that did not read
// (the accounts folder): that is a failure, not a refusal.
func refuseUnlessRead(err error) proto.Result {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return proto.Result{Err: err.Error()}
	}
	return refuse(err)
}

// leaves are the errors err joins, each on its own; err itself when it
// joins none.
func leaves(err error) []string {
	j, ok := err.(interface{ Unwrap() []error }) //nolint:errorlint // a join's own errors, not a wrapped one
	if !ok {
		return []string{strings.ReplaceAll(err.Error(), "\n", "; ")}
	}
	var out []string
	for _, e := range j.Unwrap() {
		if e != nil {
			out = append(out, leaves(e)...)
		}
	}
	return out
}

// prepareNotes are the notes of a start on acct whose Prepare gave rep and
// err: each link a copy left on the default, each entry it left out, five
// of each at most, what failed, and whether the copy has not ended.
func prepareNotes(acct *onAccount, rep accounts.Report, err error) []string {
	notes := proto.Notes(proto.StillShared, rep.Shared)
	skipped := make([]string, 0, len(rep.Skipped))
	for _, k := range rep.Skipped {
		skipped = append(skipped, k.Path+": "+k.Why)
	}
	notes = append(notes, proto.Notes(proto.NotCopied, skipped)...)
	if err != nil {
		prefix := proto.NotLinked
		if acct.mode == accounts.Copy {
			prefix = proto.NotCopied
		}
		notes = append(notes, proto.Notes(prefix, leaves(err))...)
	}
	if acct.mode == accounts.Copy && accounts.Incomplete(acct.folder) {
		notes = append(notes, proto.CopyGoesOn)
	}
	return notes
}

// alreadyThere refuses a new account whose folder is there.
func alreadyThere(agent, name string) error {
	return fmt.Errorf("the %s account %s is %w: start on it", agent, name, errThere)
}

func (a *onAccount) folderOrEmpty() string {
	if a == nil {
		return ""
	}
	return a.folder
}

// unmake takes away the folder of a new account that did not start, when
// this call made it.
func (s *Service) unmake(made bool, folder string) {
	if made && folder != "" {
		_ = os.RemoveAll(folder) // links go, never what they point to
	}
}

// accountArgs is what the agent takes after its binary on acct. A
// hand-made folder takes none: it may keep its sign-in in the keyring.
func accountArgs(agent string, acct *onAccount) []string {
	if acct == nil || acct.hand {
		return nil
	}
	return accounts.Args(agent)
}

// newAccountLabel is what the console's confirm shows for a new account.
func newAccountLabel(agent, name, setup string) string {
	return fmt.Sprintf("new %s account %q, %s: sign in in the session", agent, name, setup)
}

// accountAgents are the agents that have accounts.
var accountAgents = []string{"claude", "codex", sample.CursorAgent}

// knownAccounts lists, per agent with accounts, what a new session can pick:
// default, the folders under the root, then the hand-made folders live
// sessions run on, deduplicated. It also returns, per agent, the folders it
// left out and why; an agent with none has no entry. The answer is kept
// while the accounts folders' mtimes and the live sessions' folders are
// as they were, so a sample reads no folder.
func (s *Service) knownAccounts(sessions []sample.Session) (map[string][]string, map[string][]accounts.Skip) {
	home := s.home()
	root := accounts.Root(home)
	sig, fresh := s.accountsSig(home, sessions)
	s.knownMu.Lock()
	defer s.knownMu.Unlock()
	if s.known.sig == sig && s.known.out != nil && !fresh {
		return s.known.out, s.known.skipped
	}
	out := make(map[string][]string, len(accountAgents))
	var skipped map[string][]accounts.Skip
	failed := false // a chmod leaves the mtime: an error is read again
	for _, agent := range accountAgents {
		if agent == sample.CursorAgent && s.goos() != "darwin" {
			continue // Cursor accounts run on macOS only: no field
		}
		list := []string{"default"}
		have, skips, err := accounts.ListWith(s.readDirOrOS(), home, agent) // unreadable: default only, and named
		failed = failed || err != nil
		list = append(list, have...)
		if len(skips) > 0 {
			if skipped == nil {
				skipped = map[string][]accounts.Skip{}
			}
			skipped[agent] = skips
		}
		// A hand-made folder lists once, in the spelling first seen, whatever
		// links or letter case name it.
		var hand []string
		seen := map[string]bool{}
		for _, x := range sessions {
			if x.Agent != agent || x.AccountDir == "" || accounts.Under(root, x.AccountDir) {
				continue
			}
			if key := accounts.Resolved(x.AccountDir); !seen[key] {
				seen[key] = true
				hand = append(hand, s.folderLabel(x.AccountDir))
			}
		}
		slices.Sort(hand)
		for _, l := range hand {
			if !slices.Contains(list, l) {
				list = append(list, l)
			}
		}
		out[agent] = list
	}
	if !fresh && !failed {
		s.known.sig, s.known.out, s.known.skipped = sig, out, skipped
	}
	return out, skipped
}

// knownCache is the last answer of knownAccounts and what it was made from.
type knownCache struct {
	sig     string
	out     map[string][]string
	skipped map[string][]accounts.Skip
}

// recent is how long a folder's mtime may be too new to trust: a change
// within the clock's tick of a read leaves the same mtime.
const recent = 2 * time.Second

// accountsSig is what knownAccounts depends on without reading a folder:
// the mtime of each agent's accounts root, and the folders live sessions
// run on. fresh is true when a root changed within recent, so the answer
// must not be kept.
func (s *Service) accountsSig(home string, sessions []sample.Session) (sig string, fresh bool) {
	var b strings.Builder
	b.WriteString(home + "\x00" + s.goos())
	for _, agent := range accountAgents {
		b.WriteString("\x00" + agent + "=")
		fi, err := os.Stat(filepath.Join(accounts.Root(home), agent))
		if err != nil {
			b.WriteString(err.Error())
			continue
		}
		fmt.Fprint(&b, fi.ModTime().UnixNano())
		fresh = fresh || s.now().Sub(fi.ModTime()) < recent
	}
	var dirs []string
	for _, x := range sessions {
		if x.AccountDir != "" {
			dirs = append(dirs, x.Agent+"\x00"+x.AccountDir)
		}
	}
	slices.Sort(dirs)
	b.WriteString("\x00" + strings.Join(slices.Compact(dirs), "\x01"))
	return b.String(), fresh
}

// folderLabel is a hand-made folder as the console lists and sends it: with
// "~/" when under home, else its path.
func (s *Service) folderLabel(dir string) string {
	if rest, ok := strings.CutPrefix(dir, s.home()+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return dir
}

// liveFolder is the folder a hand-made account label, or its full path,
// names, when a live session of agent in the last snapshot runs on it.
func (s *Service) liveFolder(agent, label string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sampled {
		if x.Agent != agent || x.AccountDir == "" {
			continue
		}
		// The console sends the label; a shell sends the full path.
		if s.folderLabel(x.AccountDir) == label || filepath.IsAbs(label) && accounts.SameDir(label, x.AccountDir) {
			return x.AccountDir, true
		}
	}
	return "", false
}

func (s *Service) goos() string {
	if s.GOOS != "" {
		return s.GOOS
	}
	return runtime.GOOS
}

func (s *Service) home() string {
	if s.Home != "" {
		return s.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// account checks the account a new session asks for: nil is the builder's
// default sign-in. An account that is not there needs NewAccount, and a
// new one must not be there yet. Nothing is written.
func (s *Service) account(n proto.NewSession) (*onAccount, error) {
	if n.Account == "" || (n.Account == "default" && !n.NewAccount) {
		return nil, nil
	}
	if n.Agent == "opencode" {
		return nil, errors.New("opencode has no accounts")
	}
	goos := s.goos()
	if n.Agent == sample.CursorAgent && goos != "darwin" {
		// On Linux the account's HOME links ~/.config, where the default
		// keeps its sign-in.
		return nil, errors.New("Grok Build accounts run on macOS only for now") //nolint:staticcheck // Grok Build is a name
	}
	if handLabel(n.Account) {
		// A hand-made folder is never made here: only one a live session runs on.
		folder, ok := s.liveFolder(n.Agent, n.Account)
		if n.NewAccount || !ok {
			return nil, fmt.Errorf("no %s account %s", n.Agent, n.Account)
		}
		return &onAccount{name: n.Account, folder: folder, hand: true}, nil
	}
	home := s.home()
	if err := accounts.CheckName(n.Agent, n.Account, home, goos); err != nil {
		return nil, err
	}
	acct := &onAccount{name: n.Account, folder: accounts.Folder(home, n.Agent, n.Account), fresh: n.NewAccount}
	have, _, err := accounts.List(home, n.Agent)
	if err != nil {
		return nil, err
	}
	there := slices.Contains(have, n.Account)
	switch {
	case !n.NewAccount && !there:
		return nil, fmt.Errorf("no %s account %s: start it as a new account", n.Agent, n.Account)
	case n.NewAccount && there:
		return nil, alreadyThere(n.Agent, n.Account)
	case !n.NewAccount:
		switch setup := accounts.SetupOf(acct.folder); {
		case setup == accounts.LikeDefault:
			acct.again, acct.mode = true, accounts.LikeDefault
		case setup == accounts.Copy && accounts.Incomplete(acct.folder):
			// A copy that did not end goes on where it stopped.
			acct.again, acct.mode = true, accounts.Copy
		}
		return acct, nil
	}
	switch mode := accounts.Mode(n.Setup); mode {
	case "":
		acct.mode = accounts.LikeDefault
	case accounts.LikeDefault, accounts.Copy, accounts.Empty:
		acct.mode = mode
	default:
		return nil, fmt.Errorf("the setup %q is none of like-default, copy or empty", n.Setup)
	}
	return acct, nil
}

// worktreeStep adds a worktree for branch beside the repository dir is
// in: <repo>-<branch>, from origin's default branch, or HEAD with no
// origin.
func worktreeStep(ctx context.Context, dir, branch string) ([]string, string, error) {
	git := func(args ...string) (string, error) {
		out, err := gitread.Run(ctx, dir, args...)
		return strings.TrimSpace(string(out)), err
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil || root == "" {
		return nil, "", fmt.Errorf("a new worktree needs a git repository: %s is none", dir)
	}
	if _, err := git("check-ref-format", "--branch", branch); err != nil {
		return nil, "", fmt.Errorf("%s is no branch name", branch)
	}
	if _, err := git("rev-parse", "--verify", "-q", "refs/heads/"+branch); err == nil {
		return nil, "", fmt.Errorf("the branch %s is there already: start the session in its worktree", branch)
	}
	wt := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-"+proto.NameOf(branch))
	if _, err := os.Stat(wt); err == nil {
		return nil, "", fmt.Errorf("%s is there already", wt)
	}
	if err := gitread.Programs(ctx, root, false); err != nil {
		return nil, "", fmt.Errorf("git could run a program the config of %s names: add the worktree yourself (%w)", root, err)
	}
	base := "HEAD"
	if _, err := git("rev-parse", "--verify", "-q", "refs/remotes/origin/HEAD"); err == nil {
		base = "origin/HEAD"
	}
	// The repository's hooks and file monitor are the agent's: off.
	return []string{"git", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-C", root, "worktree", "add", "--no-track", "-b", branch, wt, base}, wt, nil
}

// recordNew keeps a session unit u's stoker started in the run: it counts
// as a message, and the unit drives its pane, so the guard watches it.
func (s *Service) recordNew(u *stokerUnit, pane, name string, ran [][]string) {
	if u == nil || pane == "" {
		return
	}
	now := s.now()
	_ = u.store.Append(stoker.Entry{
		ID: name + "@" + now.UTC().Format(time.RFC3339Nano), At: now,
		Name: name, Pane: pane, Rule: stoker.RuleOrder, Argv: ran, Result: stoker.Sent,
	})
	s.drive(u, pane)
	s.refreshStoker()
}

func (s *Service) readDirOrOS() func(string) ([]os.DirEntry, error) {
	if s.readDir != nil {
		return s.readDir
	}
	return os.ReadDir
}
