package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// accountAct runs an act of the Accounts view. act lets only the person at a
// console send it.
func (s *Service) accountAct(ctx context.Context, a proto.Act) proto.Result {
	var n proto.AccountAct
	if err := json.Unmarshal([]byte(a.Text), &n); err != nil {
		return refuseText("the account does not read: " + err.Error())
	}
	if !slices.ContainsFunc(managed, func(m struct{ agent, provider string }) bool { return m.agent == n.Agent }) {
		return refuseText(n.Agent + " has no accounts here: claude and codex have")
	}
	if a.Confirm != "y" {
		return refuseText("needs confirm")
	}
	switch a.RecID {
	case proto.AccountAdd:
		return s.addAccount(ctx, n)
	case proto.AccountSignIn:
		acct, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.Name})
		if err != nil {
			return refuseUnlessRead(err)
		}
		return s.signIn(ctx, n, acct)
	case proto.AccountRemove:
		return s.removeAccount(n)
	case proto.AccountMCPSignIns:
		return s.copySignIns(n)
	}
	return refuseText("no such act: " + a.RecID)
}

// signIn opens the agent's own sign-in of an account (nil: the default) in
// a tmux session of its own, which ends with it.
func (s *Service) signIn(ctx context.Context, n proto.AccountAct, acct *onAccount) proto.Result {
	bin := s.agentBin(n.Agent)
	if bin == "" {
		return refuseText(n.Agent + " is not installed here")
	}
	name := signInSession(n.Agent, n.Name)
	if _, open := s.tmuxSessions("")[name]; open {
		return refuseText(fmt.Sprintf("%s signs in already, in the tmux session %s", n.Name, name))
	}
	argv := accounts.SignInArgv(n.Agent, bin, acct.folderOrEmpty())
	act := advice.Action{Label: "sign in " + n.Name, Destructive: true,
		Steps: s.mux().Start(mux.Start{Name: name, Dir: s.home(), Detached: true, Argv: argv})}
	res := s.Actions.Do(ctx, act, "y")
	if res.Err == "" && len(res.Ran) > 0 {
		res.Note = fmt.Sprintf("%s signs in: finish in your browser", n.Name)
		s.sampleSoon()
	}
	return res
}

// addAccount makes an account's folder, set up as a new session's is, and
// opens its sign-in. A Claude Code account that shares a setup starts with
// the default's MCP servers and its trusted folders.
func (s *Service) addAccount(ctx context.Context, n proto.AccountAct) proto.Result {
	acct, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.Name, NewAccount: true, Setup: n.Setup})
	if err != nil {
		return refuseUnlessRead(err)
	}
	unlock, err := s.holdAccount(n.Agent, acct)
	if err != nil {
		return refuseUnlessRead(err)
	}
	defer unlock()
	_, err = os.Lstat(acct.folder)
	made := errors.Is(err, fs.ErrNotExist)
	rep, err := accounts.Prepare(s.home(), n.Agent, acct.folder, acct.mode)
	if err != nil {
		s.unmake(made, acct.folder)
		return proto.Result{Err: err.Error()}
	}
	notes := prepareNotes(acct, rep, nil)
	if n.Agent == "claude" && acct.mode != accounts.Empty {
		if err := accounts.ShareFirstRun(s.home(), acct.folder); err != nil {
			notes = append(notes, proto.NotCopied+"the first run: "+err.Error())
		}
	}
	notes = append(notes, s.syncAccount(n.Agent, acct)...)
	res := s.signIn(ctx, n, acct)
	if res.Err != "" || len(res.Ran) == 0 {
		s.unmake(made, acct.folder)
		return res
	}
	res.Skipped = append(res.Skipped, notes...)
	return res
}

// syncAccount brings the default's MCP servers and trusted folders into a
// Claude Code account before a start on it. A folder made by hand stays as
// it is, and so does an empty account until a session starts on it.
func (s *Service) syncAccount(agent string, acct *onAccount) []string {
	if acct == nil || acct.hand || acct.fresh && acct.mode == accounts.Empty {
		return nil
	}
	return s.syncConfig(agent, acct.folder)
}

// syncConfig is syncAccount for the folder a session runs on. A default
// config that does not read stops no start: the account stays as it is, and
// the note and one line of the standard error say so.
func (s *Service) syncConfig(agent, folder string) []string {
	if agent != "claude" || !accounts.Under(accounts.Root(s.home()), folder) {
		return nil
	}
	if err := accounts.SyncConfig(s.home(), folder); err != nil {
		fmt.Fprintf(os.Stderr, "matchblox: the MCP servers and trusted folders did not reach %s: %q\n", folder, err.Error())
		return []string{proto.NotCopied + "MCP servers and folder trust: " + err.Error()}
	}
	return nil
}

// copySignIns adds the default's MCP sign-ins to a Claude Code account,
// for the servers it has. Only this act brings a sign-in: no start does.
func (s *Service) copySignIns(n proto.AccountAct) proto.Result {
	if n.Agent != "claude" {
		return refuseText(n.Agent + " accounts share the default's config: pick a Claude Code account")
	}
	acct, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.Name})
	switch {
	case err != nil:
		return refuseUnlessRead(err)
	case acct == nil:
		return refuseText("default is where the sign-ins come from: pick another account")
	case acct.hand:
		return refuseText(n.Name + " is a folder you made: sign in to its MCP servers from a session on it")
	}
	unlock, err := s.holdAccount(n.Agent, acct)
	if errors.Is(err, errBusy) {
		return refuseText("a start holds " + n.Name + ": press c again when it ends")
	}
	if err != nil {
		return refuseUnlessRead(err)
	}
	defer unlock()
	added, err := accounts.CopySignIns(s.home(), acct.folder)
	switch {
	case err != nil:
		return proto.Result{Err: err.Error()}
	case added == 0 && s.goos() == "darwin":
		return proto.Result{Note: "no MCP sign-in copied: a Mac keeps them in the Keychain, which matchblox does not read. Sign in to each server from a session on " + n.Name + "."}
	case added == 0:
		return proto.Result{Note: "no MCP sign-in copied: the default has none that " + n.Name + " lacks for its servers"}
	}
	it := "it"
	if added > 1 {
		it = "them"
	}
	return proto.Result{Note: fmt.Sprintf("%d MCP %s copied to %s: its sessions see %s after a restart. A server that renews one copy can end the other: sign in to that server again then.",
		added, plural(added, "sign-in"), n.Name, it)}
}

func (s *Service) removeAccount(n proto.AccountAct) proto.Result {
	acct, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.Name})
	switch {
	case err != nil:
		return refuseUnlessRead(err)
	case acct == nil:
		return refuseText("default is the sign-in you already have: it stays")
	case acct.hand:
		return refuseText(n.Name + " is a folder you made: delete it yourself")
	}
	unlock, err := s.holdAccount(n.Agent, acct)
	if err != nil {
		return refuseUnlessRead(err)
	}
	defer unlock()
	if live := s.liveOn(n.Agent, acct.folder); live > 0 {
		say := fmt.Sprintf("%d sessions run on %s", live, n.Name)
		if live == 1 {
			say = "1 session runs on " + n.Name
		}
		return refuseText(say + ": move or end them first")
	}
	if name := signInSession(n.Agent, n.Name); s.tmuxSessions("")[name] > 0 {
		return refuseText(fmt.Sprintf("%s signs in now, in the tmux session %s: end that first", n.Name, name))
	}
	// A joined account's folder holds links only.
	joined := accounts.Joined(s.home(), n.Agent, acct.folder)
	to, err := accounts.Remove(s.home(), n.Agent, n.Name, s.now())
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.sampleSoon()
	note := fmt.Sprintf("%s is removed: its conversations are in %s", n.Name, s.folderLabel(to))
	if joined {
		note = fmt.Sprintf("%s is removed: its conversations stay in %s", n.Name, s.folderLabel(accounts.DefaultDir(s.home(), n.Agent)))
	}
	if n.Agent == "claude" && s.goos() == "darwin" {
		note += "; its sign-in stays in the Keychain, as " + accounts.KeychainItem(acct.folder) + ": delete it there"
	}
	return proto.Result{Note: note}
}

// liveOn is how many sessions and their children run on an account's folder.
func (s *Service) liveOn(agent, folder string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, x := range slices.Concat(s.sampled, s.cur.Children) {
		if x.Agent == agent && x.AccountDir == folder {
			n++
		}
	}
	return n
}

// joinAgainAfter is how long an account that an agent the sample does not
// list held waits for the next look.
const joinAgainAfter = 30 * time.Second

// unifyWhenIdle moves the history of each account no agent runs on into
// the agent's home: at the service's start, when the last session on an
// account folder ended, and again a while after an agent that is no
// session held one. A sample that did not read its sessions shows none,
// and is no word on any of that: it changes nothing here. The move runs
// out of the sample loop, and stops no start on another account; a start
// on the account it moves is refused until it is done (holdForJoin).
func (s *Service) unifyWhenIdle(first bool) {
	s.mu.Lock()
	missed := s.sampleMissedLocked()
	live := map[string]bool{}
	for _, x := range slices.Concat(s.sampled, s.cur.Children) {
		if x.AccountDir != "" {
			live[x.Agent+"\x00"+x.AccountDir] = true
		}
	}
	s.mu.Unlock()
	if missed {
		return
	}
	s.joinMu.Lock()
	again := !s.joinAgain.IsZero() && !s.now().Before(s.joinAgain)
	s.joinMu.Unlock()
	ended := first || s.joinLive == nil || again // nil: the start's own run is still owed
	for on := range s.joinLive {
		ended = ended || !live[on]
	}
	if ended && s.joinRun.busy.Load() {
		return // joinLive keeps the session that ended: the next sample asks again
	}
	s.joinLive = live
	if ended {
		s.joinRun.start(s.unifyAccounts)
	}
}

// unifyAccounts joins every account under the root that still keeps a
// history of its own, and keeps what each one that did not join says.
func (s *Service) unifyAccounts() {
	home := s.home()
	notes := map[string]string{}
	var again time.Time
	for _, m := range managed {
		names, _, err := accounts.List(home, m.agent)
		if err != nil {
			fmt.Fprintf(os.Stderr, "matchblox: the %s accounts did not join the shared history: %q\n", m.agent, err.Error())
			continue
		}
		for _, name := range names {
			folder := accounts.Folder(home, m.agent, name)
			if accounts.Joined(home, m.agent, folder) {
				continue
			}
			note, held := s.unify(m.agent, name, folder)
			if note != "" {
				notes[folder] = note
			}
			if held {
				again = s.now().Add(joinAgainAfter)
			}
		}
	}
	s.joinMu.Lock()
	changed := !maps.Equal(s.joinNotes, notes)
	s.joinNotes, s.joinAgain = notes, again
	s.joinMu.Unlock()
	if changed {
		s.sampleSoon() // the rows say it now
	}
}

// unify joins one account, and gives what it says when it did not, or
// when it joined with two files that differ: each reason is a line on the
// standard error too. held tells that the account waits for something no
// sample shows the end of: the old agent of a switch, a move whose pane
// has not said what came of it, a start that holds the folder, or an agent
// that is no session.
func (s *Service) unify(agent, name, folder string) (note string, held bool) {
	if s.liveOn(agent, folder) > 0 {
		return proto.JoinsLater(name), false
	}
	// An old agent that did not end is named: the person has to end it.
	if pid, moving := s.moveUnderWay(folder); pid > 0 {
		return proto.JoinsWhenEnds(name, pid, "", 0, false), true
	} else if moving || s.oldAgentOn(agent, folder) {
		return proto.JoinsLater(name), true
	}
	unlock, err := s.holdForJoin(agent, &onAccount{name: name, folder: folder})
	if err != nil {
		return proto.JoinsLater(name), true // a start is on its way to it
	}
	defer unlock()
	err = accounts.Unify(s.home(), agent, folder)
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, accounts.ErrAgentRuns):
		// No session of the sample runs on it (liveOn): what holds it has
		// to be named, or the person waits for an end that never comes.
		var by *accounts.HeldError
		if errors.As(err, &by) {
			return proto.JoinsWhenEnds(name, by.PID, logWord(by.Comm), by.More, !by.Agent), true
		}
		return proto.JoinsLater(name), true
	}
	why := leaves(err)
	for _, w := range why {
		fmt.Fprintf(os.Stderr, "matchblox: the %s account %s and the shared history: %q\n", agent, name, w) // whole, on one line
	}
	if accounts.Joined(s.home(), agent, folder) {
		return logWord(name + " joined the shared history. " + why[0]), false
	}
	return logWord(name + " did not join the shared history: " + why[0]), false
}

// holdForJoin is holdAccount for the join: a start that finds the folder
// held is told so, not that another start has it.
func (s *Service) holdForJoin(agent string, acct *onAccount) (func(), error) {
	unlock, err := s.holdAccount(agent, acct)
	if err != nil {
		return nil, err
	}
	s.joining.Store(acct.folder, true)
	return func() {
		s.joining.Delete(acct.folder)
		unlock()
	}, nil
}

// oldAgentOn tells whether the old agent of a hand off's record still runs
// on the account folder: its pane has the move by now, so it is no session
// of the sample, and it still writes the end of its turn.
func (s *Service) oldAgentOn(agent, folder string) bool {
	s.mu.Lock()
	var olds []sample.Session
	for _, run := range s.handoffs {
		if run.old.Agent == agent && run.old.AccountDir == folder {
			olds = append(olds, run.old)
		}
	}
	s.mu.Unlock()
	return slices.ContainsFunc(olds, s.runsStill)
}

// runsStill tells whether the agent a sample saw as x has not ended: its
// pid runs, and began when x did (0: not known).
func (s *Service) runsStill(x sample.Session) bool {
	if x.PID <= 0 {
		return false
	}
	p, ok := s.host().Proc(x.PID)
	return ok && p.State != 'Z' && p.State != 'X' && (x.Start == 0 || p.StartTime == x.Start)
}

// sampleSoon asks for a sample now.
func (s *Service) sampleSoon() {
	select {
	case s.sampleKick <- struct{}{}:
	default: // one is asked for already
	}
}
