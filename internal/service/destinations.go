package service

import (
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// destinations are the choices of a hand off of x: one account for each
// other agent. full: every account the host knows, with its login and its
// limits, what x runs on now, and why a row takes no pick. A row of x's own
// agent is a move, which only Claude Code has.
func (s *Service) destinations(x sample.Session, full bool) proto.ChatDestinations {
	d := proto.ChatDestinations{Pane: x.Pane, Choices: []proto.ChatDestination{}}
	if !full {
		for _, agent := range s.startable() {
			if agent == x.Agent {
				continue
			}
			account, _ := s.switchAccount(agent)
			d.Choices = append(d.Choices, proto.ChatDestination{Agent: agent, Account: account})
		}
		return d
	}
	s.mu.Lock()
	logins, live := slices.Clone(s.cur.Logins), slices.Clone(s.cur.Limits)
	s.mu.Unlock()

	now := proto.ChatDestination{Agent: x.Agent, Account: s.accountName(x.AccountDir)}
	if i := slices.IndexFunc(logins, func(r state.Login) bool { return r.Agent == x.Agent && r.Dir == x.AccountDir }); i >= 0 {
		now.Login = logins[i].Login
		now.Meters, now.AsOf = s.destinationMeters(logins[i], live)
	}
	d.Now, d.State = &now, "rests"
	switch {
	case s.waitsOn(x.Pane, x):
		d.State = "asks"
	case x.Works():
		d.State = "works"
	}

	for _, agent := range s.startable() {
		move := agent == x.Agent
		if move && agent != "claude" {
			continue
		}
		read := false
		for _, r := range logins {
			if r.Agent != agent {
				continue
			}
			read = true
			if move && r.Dir == x.AccountDir {
				continue
			}
			c := proto.ChatDestination{Agent: agent, Account: r.Name, Login: r.Login, Keeps: move}
			c.Meters, c.AsOf = s.destinationMeters(r, live)
			c.No, c.Fix = s.noPick(x, r, now.Account, move)
			d.Choices = append(d.Choices, c)
		}
		if !read && !move {
			account, _ := s.switchAccount(agent)
			d.Choices = append(d.Choices, proto.ChatDestination{Agent: agent, Account: account})
		}
	}

	most, room := -1, 0.0
	for i, c := range d.Choices {
		wk := slices.IndexFunc(c.Meters, func(m proto.PhoneMeter) bool { return m.Window == "wk" })
		if c.Keeps && c.No == "" && wk >= 0 && (most < 0 || c.Meters[wk].Percent < room) {
			most, room = i, c.Meters[wk].Percent
		}
	}
	if most >= 0 {
		d.Choices[most].Most = true
	}
	return d
}

// destinationMeters are the limits of r's account: live from the reading
// of a session on its folder, with no time, else its login's last reading
// and when that was taken.
func (s *Service) destinationMeters(r state.Login, live []limits.Account) (meters []proto.PhoneMeter, asOf time.Time) {
	for _, a := range live {
		if a.Dir == r.Dir && a.Account == r.Login && len(a.Windows) > 0 && slices.ContainsFunc(managed, func(m struct{ agent, provider string }) bool {
			return m.agent == r.Agent && m.provider == a.Provider
		}) {
			return proto.MetersOf(a, r.Name, s.now()), time.Time{}
		}
	}
	if len(r.Windows) == 0 {
		return nil, time.Time{}
	}
	return proto.MetersOf(limits.Account{Windows: r.Windows}, r.Name, s.now()), r.At
}

// noPick is why the account r takes no hand off of x, and the fix when one
// is known: "" for a row that can be picked. move: r is an account of x's
// own agent, so the conversation goes with it.
func (s *Service) noPick(x sample.Session, r state.Login, from string, move bool) (no, fix string) {
	if r.Login == "" && r.Err == "" {
		return "Not signed in.", "Sign in: Machine › Accounts."
	}
	if !move {
		return "", ""
	}
	// The email does not tell two logins apart: the account's id does.
	was, _ := accounts.LoginOf(s.home(), x.Agent, x.AccountDir)
	if next, err := accounts.LoginOf(s.home(), r.Agent, r.Dir); err == nil && next.Same(was) {
		return "Same login as " + from + ". The limits are the same.", ""
	}
	acct, err := s.account(proto.NewSession{Agent: r.Agent, Account: r.Name})
	if err == nil {
		err = s.checkMove(x, r.Name, acct)
	}
	if err != nil {
		return err.Error(), ""
	}
	return "", ""
}
