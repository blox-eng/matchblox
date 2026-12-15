// Package push holds what the host sends the phone through the relay: the
// content state of the Live Activity, the buzz, and the phone's registration.
// A payload holds only numbers, states, times, percents, phone ids and
// machine tags. It names a session by its number (a label) and its phone id
// (a hash), and a machine by its tag (MachineTag), never by name; no machine
// or account name, provider, path or text. The testdata/push fixtures are
// read by the Swift tests too.
package push

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
)

// ContentState is what the Live Activity shows. Host is the Host8 tag of the
// host, so the widget can show nothing for a host it does not follow.
type ContentState struct {
	Host   string    `json:"host"`
	Burn   int       `json:"burn"`
	Wait   int       `json:"wait"`
	WaitAt time.Time `json:"wait_at,omitzero"` // when the newest wait began; zero if none
	Top    *Top      `json:"top,omitempty"`
	// Needs are the sessions that wait for the person, at most MaxNeeds:
	// asks before a finished turn, the newest change first. Need counts them all.
	Needs        []Need       `json:"needs,omitempty"`
	Need         int          `json:"need,omitempty"`
	Accounts     []AccountUse `json:"accounts"`
	MoreAccounts int          `json:"more_accounts,omitempty"`
	Stoker       bool         `json:"stoker"`
	// Chain is the chain that needs the owner most, by number; nil when
	// the neediest session is in no chain, and the island shows it alone.
	Chain *TopChain `json:"chain,omitempty"`
	// Dots are the sessions of the desk's list in its order, one letter
	// each: w waits, b works, i idle, d done, o out (a limit stopped it).
	// At most MaxDots, the slots going waits first (capDotsTo); More counts
	// the rest.
	Dots string `json:"dots,omitempty"`
	More int    `json:"more,omitempty"`
	// Back is when the first session a limit stopped comes back; zero
	// when none is stopped.
	Back time.Time `json:"back,omitzero"`
}

// MaxDots is how many sessions the island's dots carry, still well under
// the 4 KB of a Live Activity. The phone and small faces show up to two rows.
const MaxDots = 66

// MaxNeeds is how many sessions that need the person the lock screen names.
const MaxNeeds = 3

// Need is a session that waits for the person, by number and phone id. Kind
// is command (a permission), question, done (its turn finished) or review
// (its push waits for the owner's review, went out unreviewed or cannot be
// read).
type Need struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	// Host is the tag of the machine the desk lists it on; "" for the
	// desk's own.
	Host string `json:"host,omitempty"`
}

// Top is the session the island leads with, by number and phone id.
// TopChain is a chain on the island: its number (Numbers.Chain), what it
// needs (asks, waits, burns or quiet), its stoker's plan steps done of
// all, and the chain stokers that run on the host.
type TopChain struct {
	N       int    `json:"n"`
	State   string `json:"state"`
	Done    int    `json:"done"`
	Steps   int    `json:"steps"`
	Stokers int    `json:"stokers"`
}

type Top struct {
	N     int       `json:"n"`
	State string    `json:"state"` // burns, waits, done, out or idle
	Pct   int       `json:"pct"`   // 0..100, in steps of 5
	Out   time.Time `json:"out,omitzero"`
	ID    string    `json:"id,omitempty"`
	// Host is the tag of the machine the desk lists it on; "" for the
	// desk's own.
	Host string `json:"host,omitempty"`
	// Asks: a drawn menu, a permit or a question, which the phone's
	// answer sheet takes; a tap on any other opens the session.
	Asks bool `json:"asks,omitempty"`
}

// AccountUse is one account's windows, by number.
type AccountUse struct {
	N       int         `json:"n"`
	Windows []WindowUse `json:"windows"`
	Lasts   bool        `json:"lasts"`
	RunsOut time.Time   `json:"runs_out,omitzero"`
	Idle    bool        `json:"idle,omitempty"` // no session works for it now: it does not lead the glance
}

// WindowUse is one usage window: Name is a short duration such as 5h, wk or mo.
type WindowUse struct {
	Name   string    `json:"name"`
	Pct    int       `json:"pct"`
	Resets time.Time `json:"resets,omitzero"`
	// Spent: at 100 % while a session of the account still works (extra or
	// on-demand usage), so it stops nothing and does not lead the glance.
	Spent bool `json:"spent,omitempty"`
}

// Buzz is the event that makes the phone buzz. Sealed is the HPKE enc followed
// by the ciphertext, so the relay cannot read it; a wait the desk relays
// names its machine only in there.
type Buzz struct {
	Host   string `json:"host"`
	N      int    `json:"n"`
	ID     string `json:"id,omitempty"`
	Sealed []byte `json:"sealed"`
	// Via is the desk's own Host8 on a wait it relays: the phone opens and
	// answers it through Via. "" for the machine's own.
	Via string `json:"via,omitempty"`
}

// RegisterRequest is what the phone sends a host to be pushed to. Grants maps
// "<kind>:<target>" (device:<token>, start:<token>, channel:<id>) to the
// grant the relay checks, as Sender.send looks it up; NotifyKey is the X25519
// public key the buzz is sealed to. Answers: the app can answer a menu from
// the notification, so an approval's buzz seals the Answer with the line.
type RegisterRequest struct {
	DeviceToken string            `json:"device_token"`
	Grants      map[string]string `json:"grants"`
	NotifyKey   []byte            `json:"notify_key"`
	Buzz        bool              `json:"buzz"`
	Answers     bool              `json:"answers,omitempty"`
	Island      *IslandReg        `json:"island,omitempty"`
	// Reads, as a hello's: "review" for an app that shows a review's buzz.
	// An older app gets none.
	Reads []string `json:"reads,omitempty"`
}

// IslandReg is what the host needs to start and update the Live Activity.
type IslandReg struct {
	StartToken string `json:"start_token"`
	Channel    string `json:"channel"`
	// Ended: at this open the phone had no island of this host (swiped
	// away, or a new build installed). The host starts one at once.
	Ended bool `json:"ended,omitempty"`
}

// Registration is a request the host keeps, with the id of the phone's
// device line (setup.ValidPairID) and when it came. It lives here, not in
// setup: setup imports push, and push never imports setup.
type Registration struct {
	Device string `json:"device"`
	RegisterRequest
	At time.Time `json:"at"`
}

// RegisterReply answers a registration: the numbers the host keeps, each with
// the tag the island shows it by.
type RegisterReply struct {
	OK       bool           `json:"ok"`
	Error    string         `json:"error,omitempty"`
	Sessions map[int]string `json:"sessions"`
	Accounts map[int]string `json:"accounts"`
	Chains   map[int]string `json:"chains,omitempty"`
	// Machines are the machines the island and a buzz name by tag, tag to
	// name.
	Machines map[string]string `json:"machines,omitempty"`
}

// Host8 is the first 8 hex characters of the SHA-256 in a fingerprint
// "SHA256:<base64>", lowercase; "" if it is not one.
func Host8(fingerprint string) string {
	b64, ok := strings.CutPrefix(fingerprint, "SHA256:")
	if !ok {
		return ""
	}
	sum, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "="))
	if err != nil || len(sum) < 4 {
		return ""
	}
	return hex.EncodeToString(sum[:4])
}

// MachineTag is how a payload names a machine the desk reaches: its trusted
// Host8, or, for an older matchblox that names none, 8 hex characters of
// the HMAC-SHA256 of its name keyed by key, a secret the desk alone keeps:
// its host key fingerprint is public, so a short tag keyed by it gives a
// name away to a dictionary. A hosts-file name may be user@address: the
// relay and Apple see only the tag. The desk's names reply maps each tag
// back to its name for the phone.
func MachineTag(name, host8 string, key []byte) string {
	if host8 != "" {
		return host8
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(name))
	return hex.EncodeToString(m.Sum(nil)[:4])
}

// Answer is what the phone needs to answer the menu a buzz names: the
// agent's pane and process, the menu's signature, the two picks it offers
// and the one-use ticket. It travels only inside the sealed buzz.
type Answer struct {
	Preview string `json:"preview,omitempty"` // signed menu context, removed before sealing the picks
	Pane    string `json:"pane"`
	PID     int    `json:"pid"`
	Start   uint64 `json:"start"`
	Sign    string `json:"sign"`
	Approve Pick   `json:"approve"`
	Reject  Pick   `json:"reject"`
	Ticket  string `json:"ticket"`
}

// Pick is option N of a menu, whose text is Text, or, with N 0, Esc.
type Pick struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}
