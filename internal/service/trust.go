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
// matches' own briefs, which each start adds, and dir when chosen. This
// trust stays on disk, so it comes right before the start, and undo takes
// dir's back when the start fails.
func (s *Service) trustClaude(ctx context.Context, agent, dir string, chosen bool, acct *onAccount) (notes []string, undo func()) {
	undo = func() {}
	if agent != "claude" {
		return nil, undo
	}
	briefs, folder := realPath(s.matchContextRoot()), acct.folderOrEmpty()
	roots := []string{briefs}
	if chosen {
		if root := trustRoot(ctx, dir); s.trustable(root) {
			roots = append(roots, root)
		}
	}
	added, err := accounts.TrustFolders(s.home(), folder, roots...)
	if err != nil {
		return []string{proto.NotCopied + "folder trust: " + err.Error()}, undo
	}
	return nil, func() {
		for _, root := range added {
			if root != briefs {
				_ = accounts.UntrustFolder(s.home(), folder, root) // the start's own error is the one to say
			}
		}
	}
}

// trustable: trust of root covers one project of this user. Not the home
// folder or one above it, and not a folder others own or all can write to,
// as /tmp: trust there covers folders nobody chose.
func (s *Service) trustable(root string) bool {
	fi, err := os.Stat(root)
	return err == nil && fi.Mode().Perm()&0o002 == 0 && ownFile(fi) && !under(realPath(s.home()), root)
}

// chosenMark is the file that names the project a person chose for the match
// of bundle. With none, a clone's or an agent's start or a match from before the
// mark, Claude Code asks. It is not in bundle: the agent writes there.
func (s *Service) chosenMark(bundle string) string {
	return filepath.Join(filepath.Dir(s.matchContextRoot()), "folders-chosen", filepath.Base(bundle))
}

func (s *Service) markChosen(bundle, root string) error {
	mark := s.chosenMark(bundle)
	if err := os.MkdirAll(filepath.Dir(mark), 0o700); err != nil {
		return err
	}
	return os.WriteFile(mark, []byte(root), 0o600)
}

// folderChosen tells if a switch of x that goes on in work may trust it:
// work is in the project x runs in, as an agent's record names work, and a
// person chose that project, at x's start or in Claude Code's own question.
func (s *Service) folderChosen(ctx context.Context, x sample.Session, work string) bool {
	root := trustRoot(ctx, x.Cwd)
	if trustRoot(ctx, work) != root {
		return false
	}
	if x.Agent == "claude" {
		ok, err := accounts.Trusts(s.home(), x.AccountDir, root)
		return ok && err == nil
	}
	record := s.managedRecord(x)
	if record == "" {
		return false
	}
	b, err := os.ReadFile(s.chosenMark(filepath.Dir(record)))
	return err == nil && string(b) == root // another session can name this record as its own
}

// byPerson: the act came from a phone, or from a console, a pane or a
// terminal the service knows and no agent has. Another process may be an
// agent's, whatever it says it is. It stops a mistake, not a hostile agent:
// an agent runs as the person's own user, and can open the state folder.
func (s *Service) byPerson(a proto.Act) bool {
	return a.Phone != "" || !a.Unplaced && !s.hidesAgent(a) && !s.agentsPane(a) && (a.Console || a.FromPlaced)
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
