package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
)

// claudeFolder is a Claude Code account's config folder, dir as a session
// has it: "" for the default.
func (s *Service) claudeFolder(dir string) string {
	if dir == "" {
		return accounts.DefaultDir(s.home(), "claude")
	}
	return dir
}

// accountName is the name of the folder a session runs on, as Accounts
// lists it.
func (s *Service) accountName(dir string) string {
	switch {
	case dir == "":
		return "default"
	case accounts.Under(accounts.Root(s.home()), dir):
		return accounts.Name(dir)
	}
	return s.folderLabel(dir)
}

// checkMove refuses a move of x to acct (nil: the default) that cannot go
// on with the same conversation on another login.
func (s *Service) checkMove(x sample.Session, name string, acct *onAccount) error {
	to, from := acct.folderOrEmpty(), s.accountName(x.AccountDir)
	switch {
	case x.Agent != "claude":
		return errors.New("only Claude Code conversations move between accounts")
	case to == x.AccountDir:
		return fmt.Errorf("%s is on %s already", x.Name, from)
	case x.EnvAPIKey || x.Provider == "bedrock" || x.Provider == "vertex":
		return fmt.Errorf("%s signs in through its shell's environment, not an account: it stays", x.Name)
	}
	now, err := accounts.LoginOf(s.home(), "claude", x.AccountDir)
	if err != nil {
		return err
	}
	next, err := accounts.LoginOf(s.home(), "claude", to)
	switch {
	case err != nil:
		return err
	case next.Email == "":
		return fmt.Errorf("%s is not signed in: sign in under Machine › accounts", name)
	case next.Same(now):
		no, fix := sameLoginWords(from, name)
		return errors.New(no + " " + fix)
	}
	none := errors.New(x.Name + " has no conversation to move yet. Send it one message first.")
	switch {
	case x.SessionID == "":
		return none
	case !accounts.ConversationID(x.SessionID):
		// Before it names a file or reaches the agent's command.
		return errors.New(x.Name + " has a conversation id that matchblox does not read. Start a new session for it.")
	}
	if path, _ := recovery.History("claude", s.claudeFolder(x.AccountDir), x.SessionID); path == "" {
		return none
	}
	s.mu.Lock()
	twice := slices.ContainsFunc(s.cur.Sessions, func(o sample.Session) bool {
		return o.Agent == x.Agent && o.SessionID == x.SessionID && o.Pane != x.Pane
	})
	s.mu.Unlock()
	if twice {
		// Two agents would write one conversation from two accounts.
		return errors.New(x.Name + " is open in two panes. Close one first.")
	}
	return nil
}

// sameLoginWords are why a session on the account from does not move to
// the account name, which holds from's login, and what to do about it.
func sameLoginWords(from, name string) (no, fix string) {
	return "Same login as " + from + ". The limits are the same.", "Sign " + name + " in to another login: Machine › Accounts."
}

// quietSwitch tells Claude Code to go on with a conversation that another
// login started, and not to ask. It is set on the move's one resume only:
// the builder asked for this switch.
const quietSwitch = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1"

// cutLine is what an agent is told when the switch cut its turn. It is the
// one prompt a move sends, and holds nothing of the session.
const cutLine = "This session moved to another account. Check if your last action finished, then carry on."

// moveLaunch gives the command x's pane runs in the old agent's place: it
// shares the conversation and goes on with it on acct, with the match's own
// brief and record. It sends no prompt but cutLine, when the switch cut a
// turn. Nothing is copied. dir is the move's own folder, where that command
// says what came of it. from is how much of the conversation the old agent
// wrote: the chat reads the new agent's lines from there, in the same file.
// stays: a record keeps the pane when the command ends, so a move that
// fails waits for no key there. Both accounts are held from the join until
// moved has the move's word and x has ended (moveBegins).
func (s *Service) moveLaunch(x sample.Session, name string, acct *onAccount, cut, stays bool) (argv []string, dir string, from int64, err error) {
	exe := s.guardLink()
	if exe == "" {
		return nil, "", 0, errors.New("matchblox cannot find its own program to run the move")
	}
	to := acct.folderOrEmpty()
	m := accounts.Move{Conversation: x.SessionID, Home: s.home(), FromName: s.accountName(x.AccountDir), ToName: name,
		From: s.claudeFolder(x.AccountDir), To: s.claudeFolder(to), OldPID: x.PID, OldStart: x.Start, Stays: stays}
	path, _ := recovery.History("claude", m.From, x.SessionID)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "", 0, fmt.Errorf("the conversation does not read: %w. %s stays on %s", err, x.Name, m.FromName)
	}
	m.Project = filepath.Base(filepath.Dir(path))
	// Up to its last whole line: the old agent may be writing the next one.
	from = int64(bytes.LastIndexByte(b, '\n') + 1)
	resume := []string{s.agentBin("claude"), "--resume", x.SessionID}
	env, bundle := s.matchKeeps(x)
	if bundle != "" {
		resume = append(resume, "--add-dir", bundle, "--append-system-prompt", matchBootstrap(bundle))
	}
	on := func(folder string) []string {
		if folder == "" {
			return []string{"env", "-u", "CLAUDE_CONFIG_DIR"}
		}
		return accounts.EnvArgv("claude", folder, false)
	}
	start := on(to)
	if to == "" {
		// A token in the pane's environment is another login than the
		// default's own, which checkMove compared.
		start = append(start, "-u", "CLAUDE_CODE_OAUTH_TOKEN")
	}
	m.New = slices.Concat(start, []string{quietSwitch}, env, resume)
	m.Old = slices.Concat(on(x.AccountDir), env, resume)
	if cut {
		m.New = append(m.New, cutLine)
	}

	root := s.matchContextRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, "", 0, err
	}
	dir, err = os.MkdirTemp(root, "move-")
	if err != nil {
		return nil, "", 0, err
	}
	m.Report, m.Up = moveSays(dir)
	spec := filepath.Join(dir, "move.json")
	if err := m.Save(spec); err != nil {
		return nil, "", 0, errors.Join(err, os.RemoveAll(dir))
	}
	s.moveBegins(dir, x, filepath.Clean(m.From), filepath.Clean(m.To))
	return []string{exe, accounts.MoveRun, spec}, dir, from, nil
}

// matchKeeps is what a match's agent keeps when matchblox starts it again
// in its pane: env, the variables that name its brief and hold its pushes
// for the review, and bundle, the folder of its brief and record. Both are
// empty for a session matchblox keeps no record of.
func (s *Service) matchKeeps(x sample.Session) (env []string, bundle string) {
	record := s.managedRecord(x)
	if record == "" {
		return nil, ""
	}
	bundle = filepath.Dir(record)
	env = []string{matchContextEnv + "=" + filepath.Join(bundle, "awareness.md")}
	hold, unheld := s.holdEnv(bundle)
	s.setUnheld(x.Name, unheld)
	return append(env, hold...), bundle
}

// moveSays are the files in a move's folder that its pane writes: why the
// agent did not start, or that it is up on the new account.
func moveSays(dir string) (report, up string) {
	return filepath.Join(dir, "report"), filepath.Join(dir, "up")
}

// moved waits for the word of the move in dir, and is why it did not go
// through: "" when the agent is up on the new account, with what the move
// has to add in note. failed: the move says that no agent started, and
// none runs in the pane; with no word in time, the agent may still come up
// there. up runs once the move says the agent is up.
func (s *Service) moved(ctx context.Context, dir, name, to string, up func()) (why, note string, failed bool) {
	defer s.moveOver(dir)
	limit := accounts.MoveLimit
	if s.settle > 0 {
		limit = s.settle
	}
	end := time.NewTimer(limit)
	defer end.Stop()
	look := time.NewTicker(50 * time.Millisecond)
	defer look.Stop()
	report, mark := moveSays(dir)
	for {
		if b, err := os.ReadFile(report); err == nil && len(b) > 0 {
			_ = os.RemoveAll(dir)
			return name + " did not start on " + to + ": " + strings.TrimSuffix(strings.TrimSpace(string(b)), ".") + ".", "", true
		}
		if b, err := os.ReadFile(mark); err == nil {
			up()
			_ = os.RemoveAll(dir)
			return "", strings.TrimSpace(string(b)), false
		}
		select {
		case <-ctx.Done():
			return name + " has not said if it runs on " + to + ": look at its pane", "", false
		case <-end.C:
			return name + " has not said if it runs on " + to + ": look at its pane", "", false
		case <-look.C:
		}
	}
}

// pickedAccount is the account a switch names itself (SwitchAgent.On), else
// the one its agent was last started on.
func (s *Service) pickedAccount(n proto.SwitchAgent) (string, *onAccount, error) {
	if n.On == "" {
		label, acct := s.switchAccount(n.Agent)
		return label, acct, nil
	}
	if !slices.Contains(accountAgents, n.Agent) {
		return "", nil, fmt.Errorf("%s has no accounts", n.Agent)
	}
	acct, err := s.account(proto.NewSession{Agent: n.Agent, Account: n.On})
	return n.On, acct, err
}

// moveHolds is how long a move that says nothing holds its accounts from
// the join: by then its pane has shared the conversation, or will not. A
// pane that waits for its old agent shares when that has ended, and is
// held for as long after it.
const moveHolds = 2 * accounts.MoveLimit

// underWay is a move whose pane may still share its conversation.
type underWay struct {
	folders []string
	until   time.Time
	// old is the agent the move took the pane from.
	old sample.Session
	// said: the pane has said what came of the move, and only old's end is
	// waited for.
	said bool
}

// moveBegins holds the config folders of the move in dir from the join:
// its pane shares the conversation once the old agent has ended, when no
// sample shows a session on either account. moveOver ends it, unless old
// still runs; a move that is never over holds them for moveHolds.
func (s *Service) moveBegins(dir string, old sample.Session, folders ...string) {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	if s.moving == nil {
		s.moving = map[string]underWay{}
	}
	s.moving[dir] = underWay{folders: folders, until: s.now().Add(moveHolds), old: old}
}

// moveOver lets go of the accounts of the move in dir. While its old agent
// runs they stay held: a console's pane says that first and shares the
// conversation when that agent has ended, however late.
func (s *Service) moveOver(dir string) {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	m, ok := s.moving[dir]
	if !ok || !s.runsStill(m.old) {
		delete(s.moving, dir)
		return
	}
	m.said = true
	s.moving[dir] = m
}

// moveUnderWay tells whether a move from or to the config folder may still
// share its conversation: it has not said what came of it, or its old
// agent ended less than moveHolds ago. waitsFor is the pid of that agent
// when the move said that it has not ended and it still runs (0: no such).
func (s *Service) moveUnderWay(folder string) (waitsFor int, held bool) {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	now := s.now()
	for dir, m := range s.moving {
		stuck := m.said && s.runsStill(m.old)
		if stuck {
			m.until = now.Add(moveHolds)
			s.moving[dir] = m
		}
		if !now.Before(m.until) {
			delete(s.moving, dir)
			continue
		}
		if !slices.Contains(m.folders, filepath.Clean(folder)) {
			continue
		}
		if stuck {
			return m.old.PID, true
		}
		held = true
	}
	return 0, held
}
