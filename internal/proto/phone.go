package proto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/review"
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
	// Reviews are the review cards, only to a phone whose hello reads
	// ReadReview.
	Reviews []PhoneReview `json:"reviews,omitempty"`
	// Proposals are the rule cards, only to a phone whose hello reads
	// ReadReview.
	Proposals []PhoneProposal `json:"proposals,omitempty"`
	// Hosts are the desk's machines in its host order, home first.
	Hosts []PhoneHost `json:"hosts,omitempty"`
}

// PhoneHost is one machine of the desk's list. HostKeys are the SHA256
// fingerprints of its SSH host keys, so a phone paired to it directly
// shows it once; Host8 is the id its pushes carry. Why says what keeps an
// unreachable machine off the list.
type PhoneHost struct {
	Name      string        `json:"name"`
	HostKeys  []string      `json:"host_keys,omitempty"`
	Host8     string        `json:"host8,omitempty"`
	Reachable bool          `json:"reachable"`
	Why       string        `json:"why,omitempty"`
	Meters    []PhoneMeter  `json:"meters,omitempty"`
	Machine   *PhoneMachine `json:"machine,omitempty"`
}

// PhoneMachine is the numeric subset of the host's footer. It omits paths.
type PhoneMachine struct {
	Load     float64  `json:"load"`
	Cores    int      `json:"cores"`
	CPU      float64  `json:"cpu"`
	MemUsed  uint64   `json:"mem_used"`
	MemTotal uint64   `json:"mem_total"`
	Disk     *float64 `json:"disk,omitempty"`
}

// PhoneProposal is a rule card: the rule and the words of the three
// comments it comes from. No repository, file or code leaves the host in
// it. The phone answers it with ProposalYesPrefix or ProposalNoPrefix and
// the ID.
type PhoneProposal struct {
	ID       string   `json:"id"`
	Rule     string   `json:"rule"`
	Slug     string   `json:"slug"`
	Comments []string `json:"comments"`
}

// PhoneProposals are the rule cards of doc.
func PhoneProposals(doc state.Doc) []PhoneProposal {
	var out []PhoneProposal
	for _, p := range doc.Proposals {
		pp := PhoneProposal{ID: p.ID, Rule: p.Rule, Slug: p.Slug}
		for _, c := range p.Comments {
			pp.Comments = append(pp.Comments, c.Text)
		}
		out = append(out, pp)
	}
	return out
}

// PhoneReview is a session's review card: its push waits ("waits"), a
// remote has a head of it no one reviewed ("pushed-unreviewed"), its
// checkout cannot be read ("cannot-read"), or a branch it pushed is ready
// for review and blocks nothing ("ready"). Why are the gate's labels.
type PhoneReview struct {
	ID      string   `json:"id"`
	Number  int      `json:"number,omitempty"`
	Pane    string   `json:"pane"`
	Name    string   `json:"name"`
	Branch  string   `json:"branch,omitempty"`
	Head    string   `json:"head,omitempty"`
	Base    string   `json:"base,omitempty"` // the commit the change is read from: base..head
	State   string   `json:"state"`
	Commits int      `json:"commits"`
	Files   int      `json:"files"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Why     []string `json:"why,omitempty"`
	Drops   int      `json:"drops,omitempty"` // of a rewrite: the commits it takes off the remote
}

// PhoneReviews are the review cards of doc's sessions: those that need
// the owner, and the quiet "ready" ones. No path, note or repository
// leaves the host in them, nor a review no session owns. They go in
// review.CardOf's order, so a read that names no card opens a session's
// first card that needs the owner.
func PhoneReviews(doc state.Doc) []PhoneReview {
	var out []PhoneReview
	for _, r := range doc.Reviews {
		shown := review.NeedsOwner(r.State) || r.Ready()
		if r.Session == "" || !shown {
			continue
		}
		i := slices.IndexFunc(doc.Sessions, func(s sample.Session) bool { return r.Of(s.Pane, s.Name) })
		if i < 0 {
			continue
		}
		s := doc.Sessions[i]
		if Held(doc, s) {
			continue
		}
		pr := PhoneReview{ID: RowID(doc, s), Number: s.Number, Pane: s.Pane, Name: s.Name, Branch: r.Branch, Head: r.Head, Base: r.Base,
			State: r.State, Commits: r.Commits, Files: r.Files, Added: r.Added, Removed: r.Removed, Drops: r.Drops}
		for _, w := range r.Why {
			pr.Why = append(pr.Why, w.Label)
		}
		out = append(out, pr)
	}
	slices.SortStableFunc(out, func(a, b PhoneReview) int { return review.CardRank(a.State) - review.CardRank(b.State) })
	return out
}

// PhoneToken stands for a folder or a remote's url on the phone: the
// phone names it back, and the host compares the token of its own. key is
// the host's own secret, so a guessed path or url cannot be checked.
func PhoneToken(key []byte, s string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(s))
	return "t:" + hex.EncodeToString(mac.Sum(nil)[:12])
}

// PhoneSession is one session as a card or a line of Other sessions.
// Word is the console's state word; TurnEnd is when a session that is not
// busy last changed its status, so the phone tells an unseen finished turn.
type PhoneSession struct {
	// ID names the agent's process for as long as it runs. It keeps cards
	// apart where the pane and the number do not: outside tmux, past 9. In
	// a hand off it is the record's id.
	ID     string `json:"id"`
	Number int    `json:"number,omitempty"`
	Pane   string `json:"pane"`
	Name   string `json:"name"`
	Agent  string `json:"agent"`
	Host   string `json:"host"`
	Repo   string `json:"repo"`
	Chain  string `json:"chain,omitempty"`
	// ChainID is the id of the session's chain on its host: the block it
	// is drawn in, else the chain its tag names. InBlock: drawn in the
	// block. Head: the chain's head row, its stoker's agent.
	ChainID string `json:"chain_id,omitempty"`
	InBlock bool   `json:"in_block,omitempty"`
	Head    bool   `json:"head,omitempty"`
	// Place is the person's own place for the session, higher first; 0:
	// not placed. A drag sets a place between its new neighbours'.
	Place float64 `json:"place,omitempty"`
	// Ship is the row's place in SHIP; nil in another group.
	Ship     *PhoneShip `json:"ship,omitempty"`
	Word     string     `json:"word"`
	Busy     bool       `json:"busy"`
	Permits  bool       `json:"permits,omitempty"`
	Ask      *said.Ask  `json:"ask,omitempty"`
	Said     []string   `json:"said,omitempty"`
	StatusAt time.Time  `json:"status_at,omitzero"`
	TurnEnd  time.Time  `json:"turn_end,omitzero"`
	// Group is the desk's group of the row. The desk sends rows in group
	// order; the phone starts a group where it changes.
	Group string `json:"group,omitempty"`
	// Asks: a menu, a permit or a question waits for the owner.
	Asks     bool `json:"asks,omitempty"`
	Headless bool `json:"headless,omitempty"`
	// Dot is the row's island dot: w waits for the owner, d finished its
	// turn, b works, i quiet or held, o stopped by a limit.
	Dot string `json:"dot,omitempty"`
	// HeldUntil is when a snoozed hold lifts itself; zero: held until
	// released, or not held.
	HeldUntil time.Time `json:"held_until,omitzero"`
	// View is the session's chat or terminal view; "": it has no chat.
	View string `json:"view,omitempty"`
	// Prompt is what the agent asks the person now; Mode is its permission
	// mode, a name ModePrefix's act takes. Older apps ignore both.
	Prompt *said.Prompt `json:"prompt,omitempty"`
	Mode   string       `json:"mode,omitempty"`
	// Next is the mode a pick made while the turn ran switches to when it
	// ends; ModeFailed, why the last such switch did not run.
	Next       string `json:"next,omitempty"`
	ModeFailed string `json:"mode_failed,omitempty"`
	// Handoff is the pane's hand off while it lives. The row has its ID
	// then, and keeps it when the agent in the pane changes.
	Handoff *HandoffRecord `json:"handoff,omitempty"`
	// ContextPct is how full the agent's context is, 0 to 100. 0: not
	// known, or no turn since the start or a clear.
	ContextPct float64 `json:"context_pct,omitempty"`
}

// PhoneShip is a row of the group SHIP: its number from the top, and the
// pull request that merges next.
type PhoneShip struct {
	N      int    `json:"n"`
	Number int    `json:"number"`
	Word   string `json:"word"`
	Open   int    `json:"open,omitempty"` // the session's open pull requests
	Can    bool   `json:"can,omitempty"`  // it can merge
	// First: the first of its repository that can merge.
	First bool `json:"first,omitempty"`
	// Place is the person's own place in SHIP, higher first; 0: none.
	Place float64 `json:"place,omitempty"`
	// Old is when GitHub was read, set only when that is too long ago to
	// merge on.
	Old time.Time `json:"old,omitzero"`
}

type PhoneChain struct {
	Name string `json:"name"`
	// Count is the block's listed members that are not held.
	Count int `json:"count"`
	// ID and Host name the chain: ids repeat on two hosts. Step is the
	// place of the block's first listed member, 1-based, in all Steps;
	// Waits are its members not started yet.
	ID    string `json:"id,omitempty"`
	Host  string `json:"host,omitempty"`
	Step  int    `json:"step,omitempty"`
	Steps int    `json:"steps,omitempty"`
	Waits int    `json:"waits,omitempty"`
}

// PhoneMeter is one window of one account's plan limits.
type PhoneMeter struct {
	Account string    `json:"account"`
	Window  string    `json:"window"`
	Percent float64   `json:"percent"`
	Resets  time.Time `json:"resets,omitzero"`
	// Out is when the account runs out, on its week's meter, when that is
	// before the week resets.
	Out time.Time `json:"out,omitzero"`
}

// MetersOf are a's windows as the phone shows them, under label.
func MetersOf(a limits.Account, label string, at time.Time) []PhoneMeter {
	var out []PhoneMeter
	for _, u := range a.Uses(at) {
		m := PhoneMeter{Account: label, Window: u.Name, Percent: u.Pct, Resets: u.Resets}
		if f := a.Forecast; f != nil && !f.Lasts && u.Name == "wk" && f.Out.Before(u.Resets) {
			m.Out = f.Out
		}
		out = append(out, m)
	}
	return out
}

// phoneSaid bounds the said lines a card shows.
const phoneSaid = 3

// Phone trims doc to what the phone shows. host names the computer, since
// a session's own Host is never sent.
func Phone(doc state.Doc, host string) PhoneState {
	p := PhoneState{Host: host, At: doc.At, Sessions: []PhoneSession{}}
	for _, s := range doc.Sessions {
		ps := PhoneSession{
			ID:         RowID(doc, s),
			Number:     s.Number,
			Pane:       s.Pane,
			Name:       s.Name,
			Agent:      s.Agent,
			Host:       host,
			Repo:       phoneRepo(doc, s.Cwd),
			Chain:      phoneChain(doc, s),
			Word:       phoneWord(doc, s),
			Busy:       s.Busy,
			Permits:    s.Permits,
			Ask:        s.Ask,
			Said:       lastLines(s.Said, s.LastLine),
			StatusAt:   s.StatusAt,
			Place:      s.Place,
			View:       s.View,
			Prompt:     s.Prompt,
			Mode:       s.Mode,
			Next:       s.Next,
			ModeFailed: s.ModeFailed,
		}
		if !s.Busy {
			ps.TurnEnd = s.StatusAt
		}
		if s.Context == "known" {
			ps.ContextPct = s.ContextPct
		}
		if h, ok := handoffOf(doc, s.Pane); ok {
			ps.Handoff = &h
		}
		p.Sessions = append(p.Sessions, ps)
	}
	// A hand off whose pane holds no agent now keeps the pane's row.
	for _, h := range doc.Handoffs {
		if slices.ContainsFunc(doc.Sessions, func(s sample.Session) bool { return s.Pane == h.Pane }) {
			continue
		}
		p.Sessions = append(p.Sessions, PhoneSession{
			ID: h.ID, Pane: h.Pane, Name: h.Name, Agent: h.To.Agent, Host: host, Word: HandsOff, Handoff: &h,
		})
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
		p.Meters = append(p.Meters, MetersOf(a, label, doc.At)...)
	}
	return p
}

// HandsOff is the word of a row whose pane holds no agent in a hand off.
const HandsOff = "hands off"

// handoffOf is the hand off of pane.
func handoffOf(doc state.Doc, pane string) (HandoffRecord, bool) {
	if pane == "" {
		return HandoffRecord{}, false
	}
	for _, h := range doc.Handoffs {
		if h.Pane == pane {
			return h, true
		}
	}
	return HandoffRecord{}, false
}

// RowID is the id of s's row on a phone: its pane's hand off's while one
// lives, so the row keeps its id when the agent changes, else the id of
// its process.
func RowID(doc state.Doc, s sample.Session) string {
	if h, ok := handoffOf(doc, s.Pane); ok {
		return h.ID
	}
	return sample.PhoneID(s)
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

// chainName names c as the service and the desk do: by its own name, else
// by its first member that has a session name, else by its id.
func chainName(doc state.Doc, c chains.Chain) string {
	if c.Name != "" {
		return c.Name
	}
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

// Held tells if s is held, by the person or the stoker: by its id, or by
// its pane outside tmux's reach of ids. A held session shows only in HELD:
// in no island, lock screen, buzz or NEEDS YOU (owner, 2026-12-09).
func Held(doc state.Doc, s sample.Session) bool {
	return slices.ContainsFunc(doc.Holds, func(h holds.Hold) bool {
		return s.SessionID != "" && h.SessionID == s.SessionID || s.SessionID == "" && s.Pane != "" && h.Pane == s.Pane
	})
}

func phoneWord(doc state.Doc, s sample.Session) string {
	if Held(doc, s) {
		return "held"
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
