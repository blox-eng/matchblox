package proto

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// ClientPhone is Pocket's native screen: it reads PhoneState, never State.
const ClientPhone = "phone"

// PhoneState is what a phone draws of one host: no folder path, process,
// container or git report leaves the host in it.
type PhoneState struct {
	Host     string         `json:"host"`
	At       time.Time      `json:"at"`
	Sessions []PhoneSession `json:"sessions"`
	Chains   []PhoneChain   `json:"chains,omitempty"`
	Meters   []PhoneMeter   `json:"meters,omitempty"`
}

// PhoneSession is one session as a card or a line of Other sessions.
// Word is the console's state word; TurnEnd is when a session that is not
// busy last changed its status, so the phone tells an unseen finished turn.
type PhoneSession struct {
	Number   int       `json:"number,omitempty"`
	Pane     string    `json:"pane"`
	Name     string    `json:"name"`
	Agent    string    `json:"agent"`
	Host     string    `json:"host"`
	Repo     string    `json:"repo"`
	Chain    string    `json:"chain,omitempty"`
	Word     string    `json:"word"`
	Busy     bool      `json:"busy"`
	Permits  bool      `json:"permits,omitempty"`
	Ask      *said.Ask `json:"ask,omitempty"`
	Said     []string  `json:"said,omitempty"`
	StatusAt time.Time `json:"status_at,omitzero"`
	TurnEnd  time.Time `json:"turn_end,omitzero"`
}

type PhoneChain struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// PhoneMeter is one window of one account's plan limits.
type PhoneMeter struct {
	Account string    `json:"account"`
	Window  string    `json:"window"`
	Percent float64   `json:"percent"`
	Resets  time.Time `json:"resets,omitzero"`
}

// phoneSaid bounds the said lines a card shows.
const phoneSaid = 3

// Phone trims doc to what the phone shows. host names the computer, since
// a session's own Host is never sent.
func Phone(doc state.Doc, host string) PhoneState {
	p := PhoneState{Host: host, At: doc.At, Sessions: []PhoneSession{}}
	for _, s := range doc.Sessions {
		ps := PhoneSession{
			Number:   s.Number,
			Pane:     s.Pane,
			Name:     s.Name,
			Agent:    s.Agent,
			Host:     host,
			Repo:     phoneRepo(doc, s.Cwd),
			Chain:    phoneChain(doc, s),
			Word:     phoneWord(doc, s),
			Busy:     s.Busy,
			Permits:  s.Permits,
			Ask:      s.Ask,
			Said:     lastLines(s.Said, s.LastLine),
			StatusAt: s.StatusAt,
		}
		if !s.Busy {
			ps.TurnEnd = s.StatusAt
		}
		p.Sessions = append(p.Sessions, ps)
	}
	if doc.Chains != nil {
		for _, c := range doc.Chains.Chains {
			p.Chains = append(p.Chains, PhoneChain{Name: chainLabel(c.Name, c.ID), Count: len(c.Members)})
		}
	}
	for _, a := range doc.Limits {
		label := a.Account
		if label == "" {
			label = a.Provider
		}
		for _, u := range a.Uses(doc.At) {
			p.Meters = append(p.Meters, PhoneMeter{Account: label, Window: u.Name, Percent: u.Pct, Resets: u.Resets})
		}
	}
	return p
}

// phoneRepo is the base name of the checkout cwd is in, else of cwd: the
// phone gets a name, never the path.
func phoneRepo(doc state.Doc, cwd string) string {
	if repo, _, ok := RepoOf(doc.Git, cwd); ok {
		return filepath.Base(repo)
	}
	if cwd == "" {
		return ""
	}
	return filepath.Base(cwd)
}

// phoneChain is the chain s is a member of: by session id when the member
// has one, else by pane.
func phoneChain(doc state.Doc, s sample.Session) string {
	if doc.Chains == nil {
		return ""
	}
	for _, c := range doc.Chains.Chains {
		for _, m := range c.Members {
			if m.SessionID != "" && m.SessionID == s.SessionID || m.SessionID == "" && m.Pane == s.Pane {
				return chainLabel(c.Name, c.ID)
			}
		}
	}
	return ""
}

func chainLabel(name, id string) string {
	if name == "" {
		return id
	}
	return name
}

func phoneWord(doc state.Doc, s sample.Session) string {
	for _, h := range doc.Holds {
		if s.SessionID != "" && h.SessionID == s.SessionID || s.SessionID == "" && s.Pane != "" && h.Pane == s.Pane {
			return "held"
		}
	}
	switch {
	case s.Retry > 0:
		return "retry"
	case s.Busy:
		return "busy"
	case !s.Out.IsZero():
		return "out"
	case s.Failed != "":
		return "failed"
	}
	return "idle"
}

// lastLines is the end of what the session said, or of its pane's last
// line for an agent without an adapter.
func lastLines(said, lastLine string) []string {
	if said == "" {
		said = lastLine
	}
	if said == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(said, "\n"), "\n")
	return lines[max(0, len(lines)-phoneSaid):]
}
