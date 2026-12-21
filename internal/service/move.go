package service

import (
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

// moveReport is how long a move waits for its pane to say that it went back
// to the account it came from.
const moveReport = 3 * time.Second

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
		return fmt.Errorf("%s holds the same login as %s: sign it in to another first", name, from)
	}
	if path, _ := recovery.History("claude", s.claudeFolder(x.AccountDir), x.SessionID); x.SessionID == "" || path == "" {
		return fmt.Errorf("%s has no conversation to move: start a new one with N", x.Name)
	}
	return nil
}

// moveLaunch copies x's conversation to acct and gives the command its pane
// runs in the old agent's place: it goes on with the conversation there,
// with the match's own brief and record, and sends no prompt. report is
// the file that command writes when it went back.
func (s *Service) moveLaunch(x sample.Session, name string, acct *onAccount) (argv []string, report string, err error) {
	exe := s.guardLink()
	if exe == "" {
		return nil, "", errors.New("matchblox cannot find its own program to run the move")
	}
	m := accounts.Move{Conversation: x.SessionID, FromName: s.accountName(x.AccountDir), ToName: name,
		From: s.claudeFolder(x.AccountDir), To: s.claudeFolder(acct.folderOrEmpty())}
	if err := accounts.CopyConversation(m.From, m.To, m.Conversation, s.now()); err != nil {
		return nil, "", fmt.Errorf("the conversation did not copy: %w. %s stays on %s", err, x.Name, m.FromName)
	}
	resume := append([]string{s.agentBin("claude"), "--resume", x.SessionID}, "--name", x.Name)
	var env []string
	if record := s.managedRecord(x); record != "" {
		bundle := filepath.Dir(record)
		resume = append(resume, "--add-dir", bundle, "--append-system-prompt", matchBootstrap(bundle))
		env = append(env, matchContextEnv+"="+filepath.Join(bundle, "awareness.md"))
		hold, unheld := s.holdEnv(bundle)
		env = append(env, hold...)
		s.setUnheld(x.Name, unheld)
	}
	on := func(folder string) []string {
		argv := []string{"env", "-u", "CLAUDE_CONFIG_DIR"}
		if folder != "" {
			argv = accounts.EnvArgv("claude", folder, false)
		}
		return slices.Concat(argv, env, resume)
	}
	m.New, m.Old = on(acct.folderOrEmpty()), on(x.AccountDir)

	root := s.matchContextRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, "", err
	}
	dir, err := os.MkdirTemp(root, "move-")
	if err != nil {
		return nil, "", err
	}
	m.Report = filepath.Join(dir, "report")
	spec := filepath.Join(dir, "move.json")
	if err := m.Save(spec); err != nil {
		return nil, "", errors.Join(err, os.RemoveAll(dir))
	}
	return []string{exe, accounts.MoveRun, spec}, m.Report, nil
}

// moved waits a moment for the pane's word that the move went back, and is
// what it says: "" when the agent runs on the new account.
func (s *Service) moved(ctx context.Context, report string) string {
	wait := moveReport
	if s.settle > 0 {
		wait = s.settle
	}
	end := time.NewTimer(wait)
	defer end.Stop()
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	read := func() string {
		b, err := os.ReadFile(report)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	for {
		select {
		case <-ctx.Done():
			return read()
		case <-end.C:
			return read()
		case <-look.C:
			if why := read(); why != "" {
				return why
			}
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
