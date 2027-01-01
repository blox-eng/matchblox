package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// managed are the agents the Accounts view has, and the provider their
// limits are under.
var managed = []struct{ agent, provider string }{{"claude", "anthropic"}, {"codex", "openai"}}

// loginCache is the login of each file that names one, read again when the
// file changes.
type loginCache map[string]loginRead

type loginRead struct {
	size  int64
	at    time.Time
	login accounts.Login
	err   error
}

func (s *Service) loginOf(agent, dir string) (accounts.Login, error) {
	path := accounts.LoginFile(s.home(), agent, dir)
	fi, err := os.Stat(path)
	if err != nil {
		delete(s.logins, path)
		return accounts.LoginOf(s.home(), agent, dir)
	}
	if r, ok := s.logins[path]; ok && r.size == fi.Size() && r.at.Equal(fi.ModTime()) {
		return r.login, r.err
	}
	if s.logins == nil {
		s.logins = loginCache{}
	}
	l, err := accounts.LoginOf(s.home(), agent, dir)
	s.logins[path] = loginRead{size: fi.Size(), at: fi.ModTime(), login: l, err: err}
	return l, err
}

// loginRows are the accounts known lists, each with its login, its last
// reading and its live sessions.
func (s *Service) loginRows(snap sample.Snapshot, known map[string][]string) []state.Login {
	open := map[string]bool{}
	for _, p := range snap.Panes {
		if server, _ := sample.SplitPane(p.ID); server == "" {
			name, _, _ := strings.Cut(p.Target, ":")
			open[name] = true
		}
	}
	var out []state.Login
	for _, m := range managed {
		type held struct {
			name  string
			login accounts.Login
		}
		var before []held
		for _, name := range known[m.agent] {
			row := state.Login{Agent: m.agent, Name: name, Dir: s.accountDir(m.agent, name)}
			l, err := s.loginOf(m.agent, row.Dir)
			if err != nil {
				row.Err = err.Error()
			}
			row.Login = sample.LoginLabel(l)
			if i := slices.IndexFunc(before, func(h held) bool { return h.login.Same(l) }); i >= 0 {
				row.Same = before[i].name
			}
			before = append(before, held{name, l})
			for _, x := range snap.Sessions {
				if x.Agent == m.agent && x.AccountDir == row.Dir {
					row.Live++
				}
			}
			if in := signInSession(m.agent, name); open[in] {
				row.SignIn = in
			}
			row.At, row.Windows = s.lastReading(snap.Limits, m.provider, row)
			s.joinMu.Lock()
			row.Note = s.joinNotes[row.Dir]
			s.joinMu.Unlock()
			if in, files := accounts.CopiesThatDiffer(row.Dir); row.Note == "" && len(files) > 0 {
				over := accounts.DefaultDir(s.home(), m.agent)
				if len(files) == 1 {
					over = filepath.Join(over, files[0])
				}
				// The names come from disk.
				row.Note = proto.KeepsAnotherVersion(name, logWord(filepath.ToSlash(in)), len(files), logWord(s.folderLabel(over)))
			}
			out = append(out, row)
		}
	}
	return out
}

// lastReading is the newest reading of the row's login: a live session's on
// the row's folder, else the one the store kept.
func (s *Service) lastReading(live []limits.Account, provider string, row state.Login) (time.Time, []limits.Window) {
	if row.Login == "" {
		return time.Time{}, nil
	}
	for _, a := range live {
		if a.Provider == provider && a.Account == row.Login && a.Dir == row.Dir && len(a.Windows) > 0 {
			return a.At, a.Windows
		}
	}
	if s.LimitsLog != nil {
		if r, ok := s.LimitsLog.Last(provider, row.Login); ok {
			return r.At, r.Windows
		}
	}
	return time.Time{}, nil
}

// accountDir is the folder of an account as Accounts lists it: "" for the
// default.
func (s *Service) accountDir(agent, name string) string {
	switch {
	case name == "default":
		return ""
	case handLabel(name):
		return s.labelPath(name)
	}
	return accounts.Folder(s.home(), agent, name)
}

// signInSession is the tmux session an account signs in in.
func signInSession(agent, name string) string {
	if handLabel(name) {
		name = filepath.Base(name)
	}
	if agent != "claude" {
		name = agent + "-" + name
	}
	return "signin-" + proto.NameOf(name)
}
