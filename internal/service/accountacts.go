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
	"strings"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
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
	if a.RecID == proto.AccountCopyMCP { // with no y it counts
		return s.copyMCP(n, a.Confirm == "y")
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
// the default's MCP servers, their sign-ins and its trusted folders.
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
		if _, err := accounts.CopyMCP(s.home(), "", acct.folder); err != nil {
			notes = append(notes, proto.NotCopied+"MCP servers: "+err.Error())
		}
		if err := accounts.ShareFirstRun(s.home(), acct.folder); err != nil {
			notes = append(notes, proto.NotCopied+"the first run: "+err.Error())
		}
	}
	notes = append(notes, s.shareTrust(n.Agent, acct)...)
	res := s.signIn(ctx, n, acct)
	if res.Err != "" || len(res.Ran) == 0 {
		s.unmake(made, acct.folder)
		return res
	}
	res.Skipped = append(res.Skipped, notes...)
	return res
}

// shareTrust gives a Claude Code account the folders the default trusts, so
// a start on it does not ask again. A folder made by hand stays as it is,
// and so does an empty account until a session starts on it.
func (s *Service) shareTrust(agent string, acct *onAccount) []string {
	if agent != "claude" || acct == nil || acct.hand || acct.fresh && acct.mode == accounts.Empty {
		return nil
	}
	if err := accounts.ShareTrust(s.home(), acct.folder); err != nil {
		return []string{proto.NotCopied + "folder trust: " + err.Error()}
	}
	return nil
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
	to, err := accounts.Remove(s.home(), n.Agent, n.Name, s.now())
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.sampleSoon()
	note := fmt.Sprintf("%s is removed: its conversations are in %s", n.Name, s.folderLabel(to))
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

// unifyWhenIdle moves the history of each account no agent runs on into
// the agent's home: at the service's start, and when the last session on
// an account folder ended. It runs out of the sample loop, and stops no
// start: a start on an account waits for its folder, not for the others.
func (s *Service) unifyWhenIdle(first bool) {
	s.mu.Lock()
	live := map[string]bool{}
	for _, x := range slices.Concat(s.sampled, s.cur.Children) {
		if x.AccountDir != "" {
			live[x.Agent+"\x00"+x.AccountDir] = true
		}
	}
	s.mu.Unlock()
	ended := first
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
			if note := s.unify(m.agent, name, folder); note != "" {
				notes[folder] = note
			}
		}
	}
	s.joinMu.Lock()
	changed := !maps.Equal(s.joinNotes, notes)
	s.joinNotes = notes
	s.joinMu.Unlock()
	if changed {
		s.sampleSoon() // the rows say it now
	}
}

// unify joins one account, and gives what it says when it did not, or
// when it joined with two files that differ: each reason is a line on the
// standard error too.
func (s *Service) unify(agent, name, folder string) string {
	if s.liveOn(agent, folder) > 0 {
		return proto.JoinsLater(name)
	}
	unlock, err := s.holdAccount(agent, &onAccount{name: name, folder: folder})
	if err != nil {
		return proto.JoinsLater(name) // a start is on its way to it
	}
	defer unlock()
	_, err = accounts.Unify(s.home(), agent, folder, name)
	if err == nil {
		return ""
	}
	why := leaves(err)
	for _, w := range why {
		fmt.Fprintf(os.Stderr, "matchblox: the %s account %s and the shared history: %q\n", agent, name, w) // whole, on one line
	}
	if accounts.Joined(s.home(), agent, folder) {
		return logWord(name + " joined the shared history. " + why[0])
	}
	return logWord(name + " did not join the shared history: " + why[0])
}

// copyMCP adds the MCP servers of a Claude Code account, and their
// sign-ins, to each other one, or counts what that would add.
func (s *Service) copyMCP(n proto.AccountAct, write bool) proto.Result {
	if n.Agent != "claude" {
		return refuseText("only the MCP servers of Claude Code are copied: codex accounts share the default's config")
	}
	if _, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.Name}); err != nil {
		return refuseUnlessRead(err)
	}
	s.mu.Lock()
	known := s.cur.Accounts[n.Agent]
	s.mu.Unlock()
	run := accounts.PlanMCP
	if write {
		run = accounts.CopyMCP
	}
	have, _, err := accounts.List(s.home(), n.Agent)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	names := append([]string{"default"}, have...)
	for _, name := range known {
		if handLabel(name) {
			names = append(names, name)
		}
	}
	copies := []proto.MCPCopy{}
	var failed []string
	for _, name := range names {
		if name == n.Name {
			continue
		}
		added, err := run(s.home(), s.accountDir(n.Agent, n.Name), s.accountDir(n.Agent, name))
		if err != nil {
			failed = append(failed, name+": "+err.Error())
			continue
		}
		copies = append(copies, proto.MCPCopy{Name: name, MCPCount: added})
	}
	body, err := json.Marshal(copies)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	res := proto.Result{Body: body, Err: strings.Join(failed, "; ")}
	if write && res.Err == "" {
		res.Note = "MCP servers copied from " + n.Name + ": live sessions see them after a restart"
	}
	return res
}

// sampleSoon asks for a sample now.
func (s *Service) sampleSoon() {
	select {
	case s.sampleKick <- struct{}{}:
	default: // one is asked for already
	}
}
