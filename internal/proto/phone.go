package proto

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// ClientPhone is Pocket's native screen: it reads PhoneState, never State.
const ClientPhone = "phone"

// PhoneState is what a phone draws of one host: no folder path, process,
// container or git report leaves the host in it.
type PhoneState struct {
	// OpensByID says the host's gate opens a session by its id
	// (`matchblox console --open <id>`), so a phone can open one that has no
	// number. A host from before it opens only numbers.
	OpensByID bool           `json:"opens_by_id"`
	Host      string         `json:"host"`
	At        time.Time      `json:"at"`
	Sessions  []PhoneSession `json:"sessions"`
	Chains    []PhoneChain   `json:"chains,omitempty"`
	Meters    []PhoneMeter   `json:"meters,omitempty"`
}

// PhoneSession is one session as a card or a line of Other sessions.
// Word is the console's state word; TurnEnd is when a session that is not
// busy last changed its status, so the phone tells an unseen finished turn.
type PhoneSession struct {
	// ID names the agent's process for as long as it runs. It keeps cards
	// apart where the pane and the number do not: outside tmux, past 9.
	ID       string    `json:"id"`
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
	p := PhoneState{OpensByID: true, Host: host, At: doc.At, Sessions: []PhoneSession{}}
	for _, s := range doc.Sessions {
		ps := PhoneSession{
			ID:       PhoneID(s),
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
			n := 0
			for _, s := range doc.Sessions {
				if inChain(c, s) {
					n++
				}
			}
			p.Chains = append(p.Chains, PhoneChain{Name: chainName(doc, c), Count: n})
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

// PhoneID is a hash, so the phone never learns the process id.
func PhoneID(s sample.Session) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s/%d/%d", s.Pane, s.PID, s.Start))
	return hex.EncodeToString(sum[:6])
}

// IsPhoneID reports whether v has the form of a PhoneID: 12 lowercase hex
// digits.
func IsPhoneID(v string) bool {
	if len(v) != 12 {
		return false
	}
	for _, c := range v {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// phoneRepo is the base name of the checkout cwd is in. Outside a
// checkout it is empty: a folder's base name can be the user's login.
func phoneRepo(doc state.Doc, cwd string) string {
	if repo, _, ok := RepoOf(doc.Git, cwd); ok {
		return filepath.Base(repo)
	}
	return ""
}

// phoneChain is the name of the chain s is a member of.
func phoneChain(doc state.Doc, s sample.Session) string {
	if doc.Chains == nil {
		return ""
	}
	for _, c := range doc.Chains.Chains {
		if inChain(c, s) {
			return chainName(doc, c)
		}
	}
	return ""
}

// chainName names c as the service and the desk do: by its first member
// that has a session name, else by its id.
func chainName(doc state.Doc, c chains.Chain) string {
	for _, m := range c.Members {
		for _, s := range doc.Sessions {
			if s.Name != "" && memberOf(s).Same(m) {
				return s.Name
			}
		}
	}
	return c.ID
}

func inChain(c chains.Chain, s sample.Session) bool {
	return slices.ContainsFunc(c.Members, memberOf(s).Same)
}

func memberOf(s sample.Session) chains.Member {
	return chains.Member{SessionID: s.SessionID, Pane: s.Pane, PID: s.PID, Start: s.Start}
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
