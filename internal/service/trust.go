package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// trustClaude records what Claude Code would ask about as it starts in dir
// on acct (nil: the default), as it has no flag for it: the folder of the
// matches' own briefs, which each start adds, and dir. dir only when a
// person chose it: an agent's start leaves that question, as this trust
// stays on disk. chosen is false for a folder just cloned.
func (s *Service) trustClaude(ctx context.Context, a proto.Act, agent, dir string, chosen bool, acct *onAccount) []string {
	if agent != "claude" {
		return nil
	}
	briefs := s.matchContextRoot()
	if err := os.MkdirAll(briefs, 0o700); err != nil {
		return nil // the launch says why
	}
	roots := []string{realPath(briefs)}
	if chosen && s.byPerson(a) {
		if root := trustRoot(ctx, dir); s.trustable(root) {
			roots = append(roots, root)
		}
	}
	if err := accounts.TrustFolders(s.home(), acct.folderOrEmpty(), roots...); err != nil {
		return []string{proto.NotCopied + "folder trust: " + err.Error()}
	}
	return nil
}

// trustable: trust of root covers one project. Not the home folder or one
// above it, and not a folder others can write to, as /tmp: trust there
// covers folders nobody chose.
func (s *Service) trustable(root string) bool {
	fi, err := os.Stat(root)
	return !under(realPath(s.home()), root) && (err != nil || fi.Mode().Perm()&0o002 == 0)
}

// switchTrusts tells if a switch of x that goes on in work may trust it:
// work is in the project x runs in, as an agent's record names work, and
// x's agent got past the trust question there. Claude Code's answer is on
// its account; any other agent must not sit at a question now.
func (s *Service) switchTrusts(ctx context.Context, x sample.Session, work string) bool {
	root := trustRoot(ctx, x.Cwd)
	if trustRoot(ctx, work) != root {
		return false
	}
	if x.Agent != "claude" {
		return !x.Permits
	}
	ok, err := accounts.Trusts(s.home(), x.AccountDir, root)
	return ok && err == nil
}

// byPerson: the act came from a console, a phone, or a pane with no agent.
// A process the service cannot place may be an agent's.
func (s *Service) byPerson(a proto.Act) bool {
	return !s.hidesAgent(a) && !s.agentsPane(a) && (a.Console || a.Phone != "" || a.FromPlaced)
}

// trustRoot is the path Claude Code keeps dir's trust under: the main
// checkout of its repository, for each worktree too, else dir itself.
func trustRoot(ctx context.Context, dir string) string {
	dir = realPath(dir)
	if common, err := gitread.Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		if real := realPath(strings.TrimSpace(string(common))); filepath.Base(real) == ".git" {
			return filepath.Dir(real)
		}
	}
	if top, err := gitread.Run(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		return realPath(strings.TrimSpace(string(top))) // a submodule, or a worktree of a bare repository
	}
	return dir
}
