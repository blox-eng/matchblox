// Package state is the snapshot file a running console leaves behind so an
// agent can read the same facts without sampling again.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/idle"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/statefile"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// Login is one account folder of an agent and the login it holds.
type Login struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`          // as Accounts lists it
	Dir   string `json:"dir,omitempty"` // empty: the default
	// Login is the email and the plan. Empty: not signed in.
	Login string `json:"login,omitempty"`
	// Same is the earlier account of the agent that holds the same login.
	Same string `json:"same,omitempty"`
	Live int    `json:"live,omitempty"` // the sessions that run on it
	// SignIn is the tmux session a sign-in of it is open in.
	SignIn string `json:"sign_in,omitempty"`
	Err    string `json:"err,omitempty"` // why the login did not read
	// Note is what the account's history waits for, or why it did not join
	// the agent's home. Empty: it is shared.
	Note string `json:"note,omitempty"`
	// Windows are the login's last reading, taken At. Nil: none yet.
	At      time.Time       `json:"at,omitzero"`
	Windows []limits.Window `json:"windows,omitempty"`
}

// Handoff is one pane's hand off from the app: to another agent, or to
// another account of the same agent.
type Handoff struct {
	// ID is 12 hex digits, as a listed session's.
	ID   string     `json:"id"`
	Pane string     `json:"pane"`
	Name string     `json:"name"`
	From HandoffEnd `json:"from"`
	To   HandoffEnd `json:"to"`
	// Kind is agent or account.
	Kind string `json:"kind"`
	// Step is 0 while it waits for the turn's end, then 1 to 3. Kind agent:
	// 1 the task record is written, 2 the old agent stops, 3 the new agent
	// starts. Kind account: 1 the old agent stops, 2 the conversation is
	// shared, 3 the agent starts.
	Step int    `json:"step"`
	Err  string `json:"err,omitempty"`
	// Lines are the pane's last lines, at most 6.
	Lines []string `json:"lines,omitempty"`
	// Back: a move that went back, so the old agent runs. Only an older
	// host sets it: a move that fails starts no agent now.
	Back bool      `json:"back,omitempty"`
	At   time.Time `json:"at"`
}

// HandoffEnd is one end of a hand off: an agent on an account.
type HandoffEnd struct {
	Agent   string `json:"agent"`
	Account string `json:"account"`
}

// Doc is everything the console knows at one moment.
type Doc struct {
	sample.Snapshot
	Git             *gitscan.Report `json:"git,omitempty"`
	Recommendations []advice.Rec    `json:"recommendations"`
	Queue           []queue.Item    `json:"queue"`
	// Doors are the setup steps of the machine; the console shows the open ones.
	Doors []doors.Door `json:"doors,omitempty"`
	// Stoker is the stoker mode and the steps of its last run. Nil: the
	// service keeps no stoker.
	Stoker *stoker.View `json:"stoker,omitempty"`
	// Stokers are the chain stokers, by id, an ended one too: its card is
	// read in the morning. Nil: the family has no chain stoker.
	Stokers []ChainStoker `json:"stokers,omitempty"`
	// Ships are the pull requests sessions drive. Nil: the service reads
	// none (no git, or a fixture).
	Ships *ships.Report `json:"ships,omitempty"`
	// Holds are the sessions nothing types into: parked, or held by the stoker.
	Holds []holds.Hold `json:"holds,omitempty"`
	// Reasons say why each quiet session is idle, by its pane.
	Reasons map[string]idle.Reason `json:"reasons,omitempty"`
	// StokerServer is the tmux server (-L) matchblox keeps the stoker
	// agent on: a session whose pane is on it is the stoker's. Empty: none.
	StokerServer string `json:"stoker_server,omitempty"`
	// Agents are the agents a new session can start on this host: the
	// installed ones of claude, codex, opencode and cursor-agent.
	Agents []string `json:"agents,omitempty"`
	// Accounts are the accounts each agent can start on: "default" first, then
	// the folders under matchblox's root, then the hand-made folders live
	// sessions run on (by path, "~/" for one under home). Agents without
	// accounts have no entry.
	Accounts map[string][]string `json:"accounts,omitempty"`
	// Logins are the accounts of Claude Code and Codex, each with the login
	// its folder holds: the rows of the Accounts view. Nil: a service older
	// than the view.
	Logins []Login `json:"logins,omitempty"`
	// AccountsSkipped are, per agent, the folders under matchblox's root that
	// Accounts does not list, each with why: a name that fails the rule, or
	// the root itself when it cannot be read. The new-session form says so.
	AccountsSkipped map[string][]accounts.Skip `json:"accounts_skipped,omitempty"`
	// LastAccount is, per agent, the account the builder last started, as
	// listed in Accounts ("default" included): the new-session form opens on
	// it. An account no longer listed is not sent.
	LastAccount map[string]string `json:"last_account,omitempty"`
	// LastAgent is the agent the builder last started a session on, from a
	// console or the CLI: the new-session form opens on it. Sent only when it
	// is in Agents.
	LastAgent string `json:"last_agent,omitempty"`
	// Renames are the names sessions take at their next rest, by pane.
	Renames map[string]string `json:"renames,omitempty"`
	// Handoffs are the hand offs a phone began that have not ended, by
	// pane: each outlives the process it began on.
	Handoffs []Handoff `json:"handoffs,omitempty"`
	// Focus is the session a tap on the island or a buzz opened on a phone,
	// for a short while after: each console acts on it once, by its At.
	// Nil: none.
	Focus *Focus `json:"focus,omitempty"`
	// Push is the push sender's one line for the Machine tab: `push: <why>`
	// after a failed send, or the island's renewal. Empty: all is well, or
	// no sender ([push] off).
	Push string `json:"push,omitempty"`
	// Off are the state files the service does not read or write, sorted:
	// `<store>: <why>`, for the Machine tab and `matchblox status`.
	Off []string `json:"off,omitempty"`
	// SignIns say, by pane (or by tmux session name when its pane was not
	// found), how the sign-in of a new account goes: "by hand" when
	// matchblox gave up driving it.
	SignIns map[string]string `json:"sign_ins,omitempty"`
	// Chains are the teams of this host and their members. Nil: none.
	Chains *ChainsView `json:"chains,omitempty"`
	// Update is what the service knows of a newer release. A console reads
	// its presence as "this host knows the update act". Nil: a build that
	// is not a release, or a service older than the update.
	Update *UpdateView `json:"update,omitempty"`
	// DeskFrame: the four-pane desk has opened once, so the first-start
	// notice does not show again.
	DeskFrame bool `json:"desk_frame,omitempty"`
	// KeysAt is when this owner last gave each session the keys, keyed by
	// session id. Only the service writes it.
	KeysAt map[string]time.Time `json:"keys_at,omitempty"`
	// StartBranch is the branch a session started from, by its name:
	// `git rev-parse --abbrev-ref HEAD` in its folder at Start. The review
	// (D) diffs against it. A session started in a new worktree, or by
	// hand, has none: the review falls back to the host's default branch.
	StartBranch map[string]string `json:"start_branch,omitempty"`
	// Reviews are the matches whose push waits for the owner, and those
	// that pushed a head that waited without an approval. The diff's text
	// is not here: a console asks for it.
	Reviews []review.Summary `json:"reviews,omitempty"`
	// ReviewNote is one muted line for the list's foot, from the scan that
	// started watching branches pushed before the review; "" after it.
	ReviewNote string `json:"review_note,omitempty"`
	// Proposals are the rules the owner's like review comments ask for,
	// each waiting for a y or an n.
	Proposals []review.Proposal `json:"proposals,omitempty"`
	// Unheld is why the push of a match matchblox launched is not held,
	// by session name: its hold could not arm.
	Unheld map[string]string `json:"unheld,omitempty"`
	// Recovered are the conversations the OS killed and matchblox recovers
	// on its own, by conversation id.
	Recovered map[string]Recovered `json:"recovered,omitempty"`
	// RecoverOff are the conversations whose memory recover the builder
	// turned off with b, by conversation id.
	RecoverOff map[string]bool `json:"recover_off,omitempty"`
}

// The states of a Recovered.
const (
	RecoverBack    = "back"               // it opened again, Count times
	RecoverWaiting = "waiting for memory" // Why says how much is in use
	RecoverOff     = "off"                // too many kills in one hour, or b turned it off
	RecoverMarked  = "marked"             // auto is off, or the session is skipped
	RecoverUnknown = "cause unknown"      // Why is the error and its fix
	RecoverFailed  = "failed"             // the reopen failed: Why says why
)

// Recovered is one conversation the OS killed: its tmux session and pane,
// how often it came back, the last kill (for a cause unknown, when it
// ended) and its state.
type Recovered struct {
	Name   string    `json:"name"`
	Pane   string    `json:"pane"`
	Count  int       `json:"count"`
	Killed time.Time `json:"killed,omitzero"`
	State  string    `json:"state"`
	Why    string    `json:"why,omitempty"`
	// Line is what the builder hears of it: its alert, and its buzz unless
	// the builder turned its recover off.
	Line string `json:"line,omitempty"`
	// Switched: State is off because b turned recover off for it.
	Switched bool `json:"switched,omitempty"`
}

// AlertKey is the key of r's alert, of conversation id: one for each
// recovery and one for each other state, so each alerts once.
func (r Recovered) AlertKey(id string) string {
	if r.State == RecoverBack {
		return "memkill:" + id + ":" + strconv.Itoa(r.Count)
	}
	return "memkill:" + id + ":" + strings.ReplaceAll(r.State, " ", "-")
}

// UpdateView is the [update] mode, this build's release and the latest one
// found. Err is why the last look failed; Latest stays the last one found.
// Managed is the command of the package manager that installed matchblox.
type UpdateView struct {
	Mode      string        `json:"mode"`
	Current   string        `json:"current"`
	Latest    string        `json:"latest,omitempty"`
	CheckedAt time.Time     `json:"checked_at,omitzero"`
	FirstSeen time.Time     `json:"first_seen,omitzero"`
	Err       string        `json:"err,omitempty"`
	Managed   string        `json:"managed,omitempty"`
	Last      *UpdateRecord `json:"last,omitempty"`
	// Waiting is why mode auto waits to install a release that is due.
	Waiting string `json:"waiting,omitempty"`
	// Restart: the last install put the latest release on disk, but this
	// service started on the old one. It says so, with the fix.
	Restart string `json:"restart,omitempty"`
}

// UpdateRecord is the last install: from which release to which, what it
// checked, and why it failed.
type UpdateRecord struct {
	From       string    `json:"from,omitempty"`
	To         string    `json:"to,omitempty"`
	At         time.Time `json:"at,omitzero"`
	Checksum   bool      `json:"checksum,omitempty"`
	Provenance bool      `json:"provenance,omitempty"`
	Err        string    `json:"err,omitempty"`
}

// ChainsView is what consoles and the CLI see of the chains.
type ChainsView struct {
	Chains []chains.Chain `json:"chains,omitempty"`
	// Mates is each member of any team once: its inbox and when it was
	// first missed while its pane lives.
	Mates []MateView `json:"mates,omitempty"`
}

// MateView is what the room shows of one member: Inbox items wait, Full
// when some were dropped, Unseen when its pane lives but shows no agent
// (zero: seen), and Wait when its tmux server is gone and it waits for
// recover (nil: it does not wait).
type MateView struct {
	Member chains.Member `json:"member"`
	Inbox  int           `json:"inbox,omitempty"`
	Full   bool          `json:"full,omitempty"`
	Unseen time.Time     `json:"unseen,omitzero"`
	Wait   *WaitView     `json:"wait,omitempty"`
}

// WaitView is a member that waits for recover: the name its mates knew, its
// agent and conversation, when the recovery record last saw it (Since),
// when the record forgets it (Forget), and why it waits (Why).
type WaitView struct {
	Name         string    `json:"name"`
	Agent        string    `json:"agent"`
	Conversation string    `json:"conversation"`
	Since        time.Time `json:"since"`
	Forget       time.Time `json:"forget"`
	Why          string    `json:"why,omitempty"`
}

// Why a member waits for recover. "" is a tmux server that stopped: an
// older service sends no why.
const (
	WaitKilled  = "killed"  // the OS killed its agent for memory
	WaitStopped = "stopped" // its agent stopped, and its pane stays on a live server
)

// Focus is the session to open: its pane, or Gone when its number's
// session ended.
type Focus struct {
	SessionID string `json:"session_id,omitempty"`
	Pane      string `json:"pane,omitempty"`
	Client    string `json:"client,omitempty"`
	// Console is the console session that takes the focus, the phone's
	// own; "" (an older gate) is the first console's.
	Console string    `json:"console,omitempty"`
	Gone    bool      `json:"gone,omitempty"`
	At      time.Time `json:"at"`
}

// Path is $XDG_STATE_HOME/matchblox/state.json, defaulting to ~/.local/state.
func Path() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "matchblox", "state.json")
}

// Write replaces the file atomically so a reader never sees half a snapshot.
// It refuses a file from a newer build and one that does not parse.
func Write(path string, doc Doc) error { return versioned(path).Write(doc) }

// versioned is a file of format 2: format 1 had no head, and its body is
// the same.
func versioned(path string) statefile.File {
	return statefile.File{
		Dir: filepath.Dir(path), Name: filepath.Base(path), Format: 2,
		Steps: map[int]func([]byte) ([]byte, error){1: func(b []byte) ([]byte, error) { return b, nil }},
	}
}

// writeJSON replaces path atomically with v, readable by its owner only.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func Read(path string) (Doc, error) {
	var doc Doc
	b, err := os.ReadFile(path)
	if err != nil {
		return doc, err
	}
	return doc, json.Unmarshal(b, &doc)
}

// ChainStoker is the view of one chain's stoker, with the chain's id and
// name.
type ChainStoker struct {
	ID    string      `json:"id"`
	Chain string      `json:"chain"`
	Name  string      `json:"name"`
	View  stoker.View `json:"view"`
}
