// Package proto is the wire between the service and a console: one JSON
// envelope on each line, hello first from each side.
package proto

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/idle"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
)

// Version changes only when an older peer cannot read the messages.
const Version = 1

// MaxLine bounds one message, so a broken peer cannot grow our memory.
const MaxLine = 16 << 20

var ErrLineTooLong = errors.New("proto: message longer than 16 MiB")

type Kind string

const (
	KindHello    Kind = "hello"
	KindSnapshot Kind = "snapshot"
	KindEvent    Kind = "event"
	KindAct      Kind = "act"
	KindResult   Kind = "result"
	KindStoker   Kind = "stoker"
	KindError    Kind = "error"
	// KindScreen is the text of the pane a console watches.
	KindScreen Kind = "screen"
	// KindHook is the first and only message of `matchblox hook`: one
	// hooks.Event, sent after the service hello, with no hello back.
	KindHook Kind = "hook"
	// KindNews is the message of a hook that asks for its match's news,
	// after the service hello; the service answers with one KindNews that
	// holds a NewsReply. A hook that printed the news sends one more, with
	// no body, to say it heard it.
	KindNews Kind = "news"
	// KindRetry is the message of a PermissionDenied hook: one hooks.Event of
	// a call auto mode blocked, after the service hello. The service answers
	// with one KindRetry that holds a RetryReply (#609).
	KindRetry Kind = "retry"
	// KindPush is the message of a match's pre-push hook, after the
	// service hello: one PushAsk. The service judges the push as the
	// hook's process, which the kernel names, and answers with one
	// KindPush that holds a PushReply.
	KindPush Kind = "push"
	// KindCopy is a copy made in the service's tmux (a new paste buffer),
	// sent to each console: one Copy. A console that does not know the kind
	// skips it.
	KindCopy Kind = "copy"
	// KindHosts is the service's link to each other machine, sent to each
	// console whose hello asks for the List: one HostsState.
	KindHosts Kind = "hosts"
)

type HostsState struct {
	Hosts []HostLink `json:"hosts"`
}

// HostLink is the desk service's link to one machine of the hosts file.
// Hello is the machine's own hello; Lost, Redialing and Backoff say where
// a dropped link is in its redial.
type HostLink struct {
	Name      string        `json:"name"`
	Status    string        `json:"status"`
	Why       string        `json:"why,omitempty"`
	State     *State        `json:"state,omitempty"`
	Hello     *Hello        `json:"hello,omitempty"`
	Lost      bool          `json:"lost,omitempty"`
	Redialing bool          `json:"redialing,omitempty"`
	Backoff   time.Duration `json:"backoff,omitempty"`
}

// CopyBuffer names the paste buffer a console loads to put a copy on its
// screen, and starts each name it uses: a service sends no copy of it on.
const CopyBuffer = "matchblox-copy"

// Copy is the text of one tmux copy.
type Copy struct {
	Text string `json:"text"`
	// Host is the machine the copy was made on, on a copy the desk
	// relays; "": the service's own.
	Host string `json:"host,omitempty"`
}

type Envelope struct {
	Kind Kind            `json:"kind"`
	ID   string          `json:"id,omitempty"`
	Body json.RawMessage `json:"body,omitempty"`
}

type Hello struct {
	Version int    `json:"version"`
	Binary  string `json:"binary"`
	Host    string `json:"host"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	// Client is what says hello to the service: ClientConsole, ClientPhone,
	// or ClientCLI for a matchblox command. Empty: a command.
	Client string `json:"client,omitempty"`
	// Device is the paired phone's id, for a ClientPhone hello.
	Device string `json:"device,omitempty"`
	// Tmux is the service's tmux version, as tmux -V says it without
	// "tmux ", or "none". "": an older service, which does not say.
	Tmux string `json:"tmux,omitempty"`
	// Phone, in the service's hello: it serves a phone PhoneState and
	// pick: acts only. False: an older service, which sends State.
	Phone bool `json:"phone,omitempty"`
	// Panes, in the service's hello: it streams an agent's pane to a
	// phone. False: an older service; Pocket says to update matchblox.
	Panes bool `json:"panes,omitempty"`
	// Reads names what a client can show beyond the base state: ReadReview
	// for a console or a phone that draws the review card in NEEDS YOU.
	// A client that does not name it gets no review in its snapshots.
	Reads []string `json:"reads,omitempty"`
	// List, in a console's hello: it reads every machine from the
	// service's KindHosts and dials none itself. In the service's hello:
	// a phone's snapshot is the desk's own list of every machine.
	List bool `json:"list,omitempty"`
	// HostKeys are the SHA256 fingerprints of the service's own SSH host
	// keys, and Host8 the id its pushes carry.
	HostKeys []string `json:"host_keys,omitempty"`
	Host8    string   `json:"host8,omitempty"`
	// Relay, in a console's hello: the desk's service links to this one
	// for its list.
	Relay bool `json:"relay,omitempty"`
}

// ReadReview, in a hello's Reads: the client shows reviews.
const ReadReview = "review"

// ReadsReview: the client that said h shows reviews.
func (h Hello) ReadsReview() bool { return slices.Contains(h.Reads, ReadReview) }

// ReadChat, in a hello's Reads: the client opens chat streams.
const ReadChat = "chat"

// ReadsChat: the client that said h opens chat streams.
func (h Hello) ReadsChat() bool { return slices.Contains(h.Reads, ReadChat) }

// ReadShip, in a hello's Reads: the client draws the group SHIP. One that
// does not name it gets the groups that were before the merge queue.
const ReadShip = "ship"

// ReadsShip: the client that said h draws the group SHIP.
func (h Hello) ReadsShip() bool { return slices.Contains(h.Reads, ReadShip) }

// QuestionChanged refuses an answer to a menu that is not the one the
// owner saw: the console, Pocket and a notification all say it.
const QuestionChanged = "The question changed. Open the match to see it."

// The kinds of client in a hello. Only a console is a person at the keys;
// a phone answers a question, or a menu with the ticket its notification
// carried.
const (
	ClientConsole = "console"
	ClientCLI     = "cli"
)

// State is what the console draws. History is set only in the first
// snapshot to each console; later snapshots leave it nil and the console
// extends it from each sample.
type State struct {
	state.Doc
	History *history.Series `json:"history,omitempty"`
	// Found is set in the first snapshot to each console and when it
	// changes; nil: as the last one. A service with no scan never sets it.
	Found *Found `json:"found,omitempty"`
	// Used is where sessions started: set as Found is.
	Used *Used `json:"used,omitempty"`
	// Clones are the clones the service runs, and the ones that ended
	// in the last minute: in every snapshot while any is listed.
	Clones []Clone `json:"clones,omitempty"`
	// Refreshes are the record waits before a switch: in every snapshot
	// while any runs.
	Refreshes []Refresh `json:"refreshes,omitempty"`
}

// RefreshLimit is how long a switch waits for an idle agent's task record.
const RefreshLimit = 3 * time.Minute

// Refresh is an idle agent's record refresh, before a switch, in Pane.
type Refresh struct {
	Pane  string    `json:"pane"`
	Name  string    `json:"name"`
	Agent string    `json:"agent"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
}

type Event struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Pane string `json:"pane,omitempty"`
}

// Act asks the service to run an action it built itself. The console names
// the action; it never sends argv.
type Act struct {
	RecID   string `json:"rec_id"`
	Which   string `json:"which"`             // "primary" | "secondary"
	Confirm string `json:"confirm,omitempty"` // "y" for a destructive action
	// Text is what the person typed for an "answer:<pane>" act.
	Text string `json:"text,omitempty"`
	// Session is the console session a "focus:<n>" act opens on: the
	// phone's own, which the gate picked.
	Session string `json:"session,omitempty"`
	// From is the tmux pane the act was typed in ($TMUX_PANE of the CLI).
	// Where the service knows the caller's pid, it finds the pane itself
	// and this is ignored.
	From string `json:"from,omitempty"`
	// Seen is when the console last saw the screen it acts on.
	Seen time.Time `json:"seen,omitempty"`
	// PID is the agent the console saw in the pane a "keys:" act names.
	PID int `json:"pid,omitempty"`
	// Start is that agent's process start, which tells a reused pid apart.
	Start uint64 `json:"start,omitempty"`
	// Ticket is the one-use answer ticket a phone's choose: act carries.
	Ticket string `json:"ticket,omitempty"`
	// Host is the machine the desk relays the act to; "": the desk.
	Host string `json:"host,omitempty"`
	// Person, on an act a desk relays, says the person took it there, at
	// its console or a phone. A host trusts it only from a desk's link.
	Person bool `json:"person,omitempty"`
	// ID is the phone id (PhoneSession.ID) of the row a phone's park:,
	// snooze: or kill: acts on: the act goes only while that session is
	// the one in the pane.
	ID string `json:"id,omitempty"`
	// Viewer, on an act the desk relays, names the desk's console it came
	// for: a desk's link holds one watch per console, and each screen
	// says whose it is.
	Viewer string `json:"viewer,omitempty"`
	// Phone is the paired device the act came from. The service sets it
	// from the hello; it never comes over the wire.
	Phone string `json:"-"`
	// Console: the act came from a console, a person at the keys. The
	// service sets it from the hello; it never comes over the wire.
	Console bool `json:"-"`
	// FromKnown: the service found From itself, by the caller's pid, so
	// the act cannot name another pane as its own. It never comes over
	// the wire.
	FromKnown bool `json:"-"`
	// FromPlaced: the service knows who sends the act, a match's pane or
	// the person: by the caller's pane or terminal, or a console's hello,
	// or because the service makes the act itself. A send that is not
	// placed is refused. It never comes over the wire.
	FromPlaced bool `json:"-"`
	// Caller is the caller's process, 0 for the service's own. It never
	// comes over the wire.
	Caller int `json:"-"`
	// Unplaced: the caller is a process in no pane and no terminal the
	// service knows, whatever it says it is. FromPlaced takes a console at
	// its word; this does not. It never comes over the wire.
	Unplaced bool `json:"-"`
	// Brief: the service starts a session with its own brief as the
	// first message (a rule's match). It never comes over the wire.
	Brief bool `json:"-"`
}

// WatchPrefix starts an act that names the pane a console watches; with no
// pane after it, the console watches none. An older console's Text "up:<n>"
// is ignored: the screen is always the live one.
const WatchPrefix = "watch:"

// KeysPrefix starts an act that sends one key to the pane after it. Text is
// a key name of KeyNames, or LitPrefix and the text to type.
const KeysPrefix = "keys:"

// HostUpdateAct asks a host's service to look for the latest release and
// install it, with a typed y. A service older than the act does not know it.
const HostUpdateAct = "update:host"

// IntoPrefix starts the act a console sends when the person went into the
// pane after it while the host's stoker rests: they took the session over.
const IntoPrefix = "into:"

// ChainPrefix starts an act from an agent's pane that asks to chain with the
// agent in the pane after it. After it, "-" leaves the chain, "off" refuses
// chains and "on" takes them again.
const ChainPrefix = "chain:"

// ReadPrefix starts an act that asks for the text of the stored message whose
// id is after it. It reads; it needs no typed y.
const ReadPrefix = "message-read:"

// LitPrefix starts the text of a keys: act that types the text after it:
// at most MaxLit bytes, with no control character.
const (
	LitPrefix = "lit:"
	MaxLit    = 200
)

// KeyNames are the tmux keys a keys: act may press by name.
var KeyNames = append([]string{"Up", "Down", "Left", "Right", "Enter", "Tab", "BTab", "Escape", "C-c", "C-a", "BSpace", "PPage", "NPage"}, ctrlNames()...)

// CtrlKeys are the letters a chat sends with ctrl, as C-<letter>, beyond
// C-a and C-c. Left out: ctrl+z, which stops the agent; ctrl+s and ctrl+q,
// which stop and start the terminal; ctrl+h, i, j and m, which are
// Backspace, Tab and Enter; and ctrl+o, the console's own.
const CtrlKeys = "bdefgklnprtuvwxy"

func ctrlNames() []string {
	var out []string
	for _, l := range CtrlKeys {
		out = append(out, "C-"+string(l))
	}
	return out
}

// WheelUp and WheelDown are the text of a keys: act that turns the mouse
// wheel in the pane. An agent that reads the mouse scrolls itself; for one
// that does not, the service shows the console the pane's history.
const (
	WheelUp   = "WheelUp"
	WheelDown = "WheelDown"
)

// PickPrefix starts an act that answers the question tool in the pane
// after it; its text is the said.Answer.
const PickPrefix = "pick:"

// ChoosePrefix starts an act that picks an option of the menu the pane
// after it draws. Its text is the option's number (1 to 9), the option's
// whole text and menu.Sign of the screen the console read, NUL between
// them: the service types the number only while its own read of the pane
// gives the same text and signature. Only a console sends it.
const ChoosePrefix = "choose:"

// PastePrefix starts an act that pastes its text into the pane after it as
// one bracketed paste, then presses Enter: a text with a newline, or longer
// than a message. The service takes out the control characters but \n and
// \t, and refuses a text of more than MaxPaste bytes.
const (
	PastePrefix = "paste:"
	MaxPaste    = 16384
)

// The review acts name the pane of the session reviewed after the colon;
// their Text is a ReviewAct. Only the owner sends them, at a console or on
// a paired phone. A read (review:, no Text) answers the change itself in
// a ReviewRead; a comment keeps or, with no text, takes away the comment
// on a line; comments reads the unsent comments and the earlier sends; ok
// approves the head for a push and tells the agent; discard drops the
// unsent comments; send pastes the unsent comments to the agent and moves
// them to the history; sent moves them to the history after the desk's
// own paste went; dismiss drops the card of a held push for good, and the
// push still waits.
const (
	ReviewPrefix         = "review:"
	ReviewSendPrefix     = "review-send:"
	ReviewCommentPrefix  = "review-comment:"
	ReviewCommentsPrefix = "review-comments:"
	ReviewOKPrefix       = "review-ok:"
	ReviewDiscardPrefix  = "review-discard:"
	ReviewSentPrefix     = "review-sent:"
	ReviewDismissPrefix  = "review-dismiss:"
)

// The proposal acts answer a rule proposal, named after the colon, as the
// review acts do: only the owner, at a console or on a paired phone. A
// yes's Text is the place picked, "1" (an AGENTS.md line, the default),
// "2" (a guard) or "3" (a gate trigger): it starts a match on branch
// rule/<slug> that puts the rule there. A no drops the proposal.
const (
	ProposalYesPrefix = "proposal-yes:"
	ProposalNoPrefix  = "proposal-no:"
)

// ReviewAct is the Text of a review act: the head the review read and the
// folder it read it in, and once the read answered, the push the review
// showed. The service acts only while all of them are the session's now.
type ReviewAct struct {
	Head    string          `json:"head"`
	Dir     string          `json:"dir"`
	Comment *review.Comment `json:"comment,omitempty"`
	Typed   string          `json:"typed,omitempty"` // discard: what the owner typed to confirm
	// Sent: the comments the console pasted, for review-sent; none from an
	// old one, which marks every comment at the head.
	Sent []review.Comment `json:"sent,omitempty"`
	// Session: the phone id of the session the review was opened on, "" from
	// a card or an old app. Another session in its pane is refused.
	Session string `json:"session,omitempty"`
	// Was: a comment kept unsent at an older head that Comment, its line
	// found again at this head, takes the place of.
	Was *review.Comment `json:"was,omitempty"`
	ReviewFor
}

// ReviewFor is the push an ok is for: the branch checked out, its push
// remote and that remote's url, the remote head the push goes over, ""
// none, and the commit the read measured the change from, Base. Fetch: the
// remote has the branch, by the clone's upstream, and the clone knows no
// head of it to go over.
type ReviewFor struct {
	Branch string `json:"branch,omitempty"`
	Remote string `json:"remote,omitempty"`
	URL    string `json:"url,omitempty"`
	Over   string `json:"over,omitempty"`
	Base   string `json:"base,omitempty"`
	Fetch  bool   `json:"fetch,omitempty"`
}

// ReviewRead is the Body of a review: read: the change a push of the
// branch would send, against the branch the session started from, and the
// Dir every later act on it names. To a phone Dir and the For of a
// review-comments read are tokens, not the folder and the remote's url:
// they leave the host only as hashes.
type ReviewRead struct {
	Dir     string        `json:"dir"`
	Against string        `json:"against"`
	Review  review.Review `json:"review"`
	// Ranges: the host keeps a comment on a range of lines (Comment.End).
	Ranges bool `json:"ranges,omitempty"`
}

// ReviewComments is the Body of a review-comments read: the comments at
// the head not sent yet, those of the branch's older heads not sent
// either, the sends of the branch at earlier heads, and the push an ok
// would be for.
type ReviewComments struct {
	Unsent []review.Comment `json:"unsent,omitempty"`
	Older  []review.Comment `json:"older,omitempty"`
	Sent   []review.Entry   `json:"sent,omitempty"`
	For    *ReviewFor       `json:"for,omitempty"`
}

// PlacePrefix starts an act that puts the pane after it at the person's
// own place in the list: Text is the place, a number above 0, higher
// first.
const PlacePrefix = "place:"

// MergePrefix starts a phone's act that merges the pull request of the
// session in the pane after it, the first of its repository in SHIP: Text
// is a ShipMerge, Confirm "y". No other client sends it.
const MergePrefix = "merge:"

// SendFailurePrefix starts a phone's act that sends the failed check of the
// session in the pane after it to that session, with the end of its log;
// Confirm "y". No other client sends it.
const SendFailurePrefix = "send-failure:"

// ShipMerge is what the person confirmed: the pull request, the branch it
// goes into and the head commit they saw. Nothing merges at another one.
type ShipMerge struct {
	Number int    `json:"number"`
	Repo   string `json:"repo"`
	Base   string `json:"base"`
	Head   string `json:"head"`
}

// QueuePrefix starts an act that puts the session in the pane after it in
// the merge queue (Text on) or takes it out (off). QueuePlacePrefix gives
// it a place there, the person's own order: Text is a number above 0,
// higher first.
const (
	QueuePrefix      = "queue:"
	QueuePlacePrefix = "queue-place:"
)

// SwitchNowPrefix starts an act that switches the pane after it at once,
// with no record refresh first.
const SwitchNowPrefix = "switchnow:"

// Screen is one capture of the watched pane. Gone: the pane is not there.
type Screen struct {
	Pane string    `json:"pane"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Gone bool      `json:"gone,omitempty"`
	// Err says the pane could not be read this time; the session is still
	// there, and Text is empty.
	Err string `json:"err,omitempty"`
	// Alt: the agent draws on the alternate screen, a full-screen program
	// whose lines are laid out for its pane's width. Else its lines are
	// text, joined where the pane wrapped them.
	Alt bool `json:"alt,omitempty"`
	// Back is how many lines back in the pane's history the screen is, for
	// an agent that does not read the mouse; 0 is the live screen.
	Back int `json:"back,omitempty"`
	// Host is the machine whose pane it is, on a screen the desk relays;
	// "": the service's own.
	Host string `json:"host,omitempty"`
	// Viewer is the desk's console a relay link's screen is for.
	Viewer string `json:"viewer,omitempty"`
}

type Result struct {
	ActID   string     `json:"act_id"`
	Ran     [][]string `json:"ran,omitempty"`
	Skipped []string   `json:"skipped,omitempty"`
	Err     string     `json:"err,omitempty"`
	// Preview is the read-only switch evidence that switch --preview prints.
	Preview string `json:"preview,omitempty"`
	// Scan is how a scan:yes's scan went.
	Scan *ScanSummary `json:"scan,omitempty"`
	// Clone is a clone:plan's plan.
	Clone *ClonePlan `json:"clone,omitempty"`
	// CloneID is the id of the clone a clone:start started.
	CloneID int64 `json:"clone_id,omitempty"`
	// Note is a line the builder reads, not a refusal: what a URL in
	// new:session came to, or that a clone:stop came after the clone was
	// done.
	Note string `json:"note,omitempty"`
	// Text answers a message-read: act: the message as it was sent.
	Text string `json:"text,omitempty"`
	// Names answers the names act: what each number of the island is
	// called now.
	Names *Names `json:"names,omitempty"`
	// Refused: the service refused the act before it ran anything (a
	// check, a busy or gone account). An Err without it is a failure of
	// something that ran, or of a file that did not read. Only a
	// new:session and a switch:<pane> set it.
	Refused bool `json:"refused,omitempty"`
	// Recover is a recover act's answer: each entry of the recovery record,
	// and what recover found or did with it.
	Recover []Recovered `json:"recover,omitempty"`
	// StartedIn is the folder a switch started the new agent in.
	StartedIn string `json:"started_in,omitempty"`
	// WorkRefused is why a switch did not start in the folder its record
	// named, and started in StartedIn instead.
	WorkRefused string `json:"work_refused,omitempty"`
	// Body is the answer of an act that reads: a review-comments read's
	// ReviewComments.
	Body json.RawMessage `json:"body,omitempty"`
}

// Recover is the Text of a "recover" act: reopen the conversations of the
// recovery record that no agent runs now (#215). All reopens each one that
// can; Names reopens those of these tmux sessions; Conversations reopens
// those of these conversation ids, and no other entry of their tmux
// sessions. None: a preview, which changes nothing. Dirs is the new folder
// of a session whose folder moved, by its name.
type Recover struct {
	All           bool              `json:"all,omitempty"`
	Names         []string          `json:"names,omitempty"`
	Conversations []string          `json:"conversations,omitempty"`
	Dirs          map[string]string `json:"dirs,omitempty"`
}

// The states of a Recovered.
const (
	RecoverLive     = "live"     // an agent runs the conversation now
	RecoverReady    = "ready"    // it can reopen
	RecoverReopened = "reopened" // it reopened, in As
	RecoverCannot   = "cannot"   // it cannot reopen: Why says why and the fix
)

// Recovered is one entry of the recovery record: its tmux session, agent,
// conversation and folder, and its state. Why is the cause and the fix of
// a cannot, or a note.
type Recovered struct {
	Name         string `json:"name"`
	Agent        string `json:"agent"`
	Conversation string `json:"conversation"`
	Dir          string `json:"dir"`
	State        string `json:"state"`
	Why          string `json:"why,omitempty"`
	As           string `json:"as,omitempty"`
}

// ClonePlan is where a clone of a URL goes, found offline. Target is
// <clone_root>/<repo>, or a free name when something else is there; Taken
// says what: "another repo", "not a repo", "a file" or "being cloned" ("" when
// free or the same repo). Have are the checkouts of the same remote, <clone_root>/<repo>
// first when it is one; then Fresh is a free name to clone anew into.
type ClonePlan struct {
	Repo   string   `json:"repo"` // owner/repo
	URL    string   `json:"url"`
	Target string   `json:"target"`
	Taken  string   `json:"taken,omitempty"`
	Have   []string `json:"have,omitempty"`
	Fresh  string   `json:"fresh,omitempty"`
}

// CloneStart is the Text of a "clone:start" act: clone URL into Target.
// Token is the console's own for this start: the clone's record carries
// it, so a console that lost the answer knows its clone from another's.
type CloneStart struct {
	URL    string `json:"url"`
	Target string `json:"target"`
	Token  string `json:"token,omitempty"`
}

// CloneStop is the Text of a "clone:stop" act: stop the clone ID into
// Target. A stop whose ID is not the clone's that runs there stops
// nothing. A bare Target, from an older console, stops the clone there.
type CloneStop struct {
	Target string `json:"target"`
	ID     int64  `json:"id,omitempty"`
}

// Clone is one clone the service runs or ran.
type Clone struct {
	// ID tells this clone from an earlier one into the same Target.
	ID     int64  `json:"id,omitempty"`
	Target string `json:"target"`
	Repo   string `json:"repo"`
	Pct    int    `json:"pct"` // -1: no percent yet
	Err    string `json:"err,omitempty"`
	Done   bool   `json:"done,omitempty"`
	Token  string `json:"token,omitempty"` // its clone:start's, if any
}

// Names are the session and account names by their island numbers.
type Names struct {
	Sessions map[int]string `json:"sessions"`
	Accounts map[int]string `json:"accounts"`
	Chains   map[int]string `json:"chains,omitempty"`
	// Machines map the tag a push names each other machine by to its name.
	Machines map[string]string `json:"machines,omitempty"`
}

// The notes of a start or a switch that ran: each is one skip of its
// Result, and the act ran all the same (StartNotes).
const (
	// NotLinked starts the note of a like-default account whose new shared
	// entries did not all link.
	NotLinked = "some shared entries did not link: "
	// StillShared starts the note of a link a copy left on the default's
	// file, and why.
	StillShared = "still shared with the default: "
	// NotCopied starts the note of an entry of the default a copy left
	// out, and why.
	NotCopied = "not copied: "
	// CopyGoesOn is the note of a copy that has not ended.
	CopyGoesOn = "the copy is not complete: it goes on at the next start"
	// BothKept ends the note of a switch to another account that found two
	// files of the conversation that differ: one keeps the id, and the
	// other is in the account's replaced-<time> folder.
	BothKept = "both are kept"
	// RecordWritten is the note of a switch whose agent wrote its task
	// record for it.
	RecordWritten = "record written for this switch"
	// NotRefreshed starts the note of a switch that went on without a
	// fresh task record, and why.
	NotRefreshed = "not refreshed: "
)

// noteMax is how many entries Notes names before it counts the rest.
const noteMax = 5

// Notes is one note per item, each after prefix: the first five, then one
// that says how many more there are.
func Notes(prefix string, items []string) []string {
	var out []string
	for i, it := range items {
		if i == noteMax {
			return append(out, fmt.Sprintf("%sand %d more", prefix, len(items)-noteMax))
		}
		out = append(out, prefix+it)
	}
	return out
}

// StartNotes are the skips of r when r has no error and every skip is a
// note of a start on an account (NotLinked, StillShared, NotCopied,
// CopyGoesOn), of a switch's record (RecordWritten, NotRefreshed) or of a
// switch's conversation (BothKept): the act ran all the same.
func StartNotes(r Result) ([]string, bool) {
	if r.Err != "" || len(r.Skipped) == 0 {
		return nil, false
	}
	for _, k := range r.Skipped {
		if !isStartNote(k) {
			return nil, false
		}
	}
	return slices.Clone(r.Skipped), true
}

func isStartNote(k string) bool {
	if k == CopyGoesOn || k == RecordWritten {
		return true
	}
	for _, p := range []string{NotLinked, StillShared, NotCopied, NotRefreshed} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return strings.HasSuffix(k, BothKept)
}

// News asks for the news of the match in Pane, at the hook Event.
type News struct {
	Pane string `json:"pane"`
	// Socket is the tmux server of Pane ($TMUX's socket), as in a hook event.
	Socket    string `json:"socket,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Event     string `json:"event,omitempty"`
}

// NewsReply is the text the hook prints. Empty: nothing new.
// RetryReply says if the agent may make a blocked call again: the service
// has switched its pane to manual mode, where the call asks the builder.
type RetryReply struct {
	Retry bool `json:"retry,omitempty"`
}

type NewsReply struct {
	Text string `json:"text,omitempty"`
}

// PushAsk is a push a match's pre-push hook asks about: the checkout it
// runs in, the remote's name and url, and git's pre-push lines (local ref
// and commit, remote ref and commit).
type PushAsk struct {
	Dir    string `json:"dir"`
	Remote string `json:"remote"`
	URL    string `json:"url"`
	Refs   string `json:"refs"`
}

// PushReply is why the push waits, "" when it goes.
type PushReply struct {
	Why string `json:"why,omitempty"`
}

type Error struct {
	Text string `json:"text"`
}

// Encode writes one message and its newline in a single Write, so two
// goroutines that share a lock never interleave half lines.
func Encode(w io.Writer, kind Kind, id string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	line, err := json.Marshal(Envelope{Kind: kind, ID: id, Body: raw})
	if err != nil {
		return err
	}
	_, err = w.Write(append(line, '\n'))
	return err
}

// Decode reads one message. A line over MaxLine is an error, not a stall.
func Decode(r *bufio.Reader) (Envelope, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > MaxLine {
			return Envelope{}, ErrLineTooLong
		}
		line = append(line, chunk...)
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if errors.Is(err, io.EOF) && len(bytes.TrimSpace(line)) > 0 {
				return Envelope{}, io.ErrUnexpectedEOF
			}
			return Envelope{}, err
		}
	}
	var env Envelope
	if err := json.Unmarshal(line, &env); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

// StokerReadBack is how long the service reads back the result of a compact.
const StokerReadBack = stoker.ResumeWait

// The console draws git data without importing the scanner, the ships
// without importing their tracker, and the stoker's steps without
// importing the stoker.
type (
	GitReport   = gitscan.Report
	Worktree    = gitscan.Worktree
	PR          = gitscan.PR
	Found       = gitscan.Found
	Used        = state.Used
	Use         = state.Use
	ScanSummary = gitscan.Summary
	Checkout    = gitscan.Checkout
	Ships       = ships.Report
	Ship        = ships.Ship
	ShipStage   = ships.Stage
	ShipSession = ships.SessionRef
	StokerView  = stoker.View
	StokerMode  = stoker.Mode
	StokerEntry = stoker.Entry
	StokerCard  = stoker.Card
	StokerMiss  = stoker.Miss
	StokerLapse = stoker.Lapse
	// StokerChainCard is a chain stoker's night on the host's morning card.
	StokerChainCard = stoker.ChainCard
	StokerOrder     = stoker.Order
	StokerPlan      = stoker.PlanStep
	StokerSaid      = stoker.Said
	// StokerTrigger is a `matchblox stoker when` that has not fired.
	StokerTrigger = stoker.Trigger
	// StokerUnguard is a plan's session no merge guard watches.
	StokerUnguard = stoker.Unguard
	Hold          = holds.Hold
	IdleReason    = idle.Reason
	// Focus is the session a tap on the island or a buzz opens.
	Focus = state.Focus
)

// RepoOf is gitscan.RepoOf: the console finds a session's checkout as the
// service does.
func RepoOf(r *GitReport, cwd string) (repoPath, worktreePath string, ok bool) {
	return gitscan.RepoOf(r, cwd)
}

// ShipsOf is ships.Of: the console finds a session's ships as the
// service, the CLI and the stoker do.
func ShipsOf(all []Ship, pane, id string) []Ship { return ships.Of(all, pane, id) }

// LeadingShip is ships.Leading, and MergingShip ships.Merging: a row, the
// CLI, the service and the stoker name one pull request.
func LeadingShip(all []Ship, x sample.Session) (Ship, bool) { return ships.Leading(all, x) }
func MergingShip(all []Ship, x sample.Session) (Ship, bool) { return ships.Merging(all, x) }

// ShipDrives is ships.Drives.
func ShipDrives(sh Ship, pane, id string) bool { return ships.Drives(sh, pane, id) }

// NewSession is the Text of a "new:session" act: start an agent in a tmux
// session of its own on the builder's server. Branch, when set, first
// adds a worktree for it next to the repository in Where. Name is the
// tmux session's, its window's and the agent's; empty, it is the
// directory's. First is the agent's first message. Account is the
// account the agent starts on: empty or "default" is the sign-in the
// builder has. NewAccount makes the account first, set up as Setup says
// (like-default, copy or empty; empty is like-default), and the session
// starts without First: the builder signs in there. Cloned says the
// folder in Where is a clone made for this session: Cursor asks before it
// trusts it. It can only take trust away.
type NewSession struct {
	Where      string `json:"where"`
	Branch     string `json:"branch,omitempty"`
	Name       string `json:"name,omitempty"`
	Agent      string `json:"agent"`
	First      string `json:"first,omitempty"`
	Account    string `json:"account,omitempty"`
	NewAccount bool   `json:"new_account,omitempty"`
	Setup      string `json:"setup,omitempty"`
	Cloned     bool   `json:"cloned,omitempty"`
	// Brief: First is the service's own brief, which CheckBrief bounds,
	// not a typed first message. The service sets it from the act's
	// Brief; it never comes over the wire.
	Brief bool `json:"-"`
}

// SwitchAgent is the Text of a "switch:<pane>" act: start Agent in the
// pane in place of the one there, with Handoff as its first message.
// Clients fill Handoff with Handoff(extras) to continue from the handover,
// with a custom line (the CLI's --handoff), or empty for no first message.
// Anyway is the second confirm of a session that works or waits.
type SwitchAgent struct {
	Agent   string `json:"agent"`
	Handoff string `json:"handoff,omitempty"`
	Anyway  bool   `json:"anyway,omitempty"`
	// ExpectedPID/Start bind consent to the process shown by the client.
	// Older clients omit them and retain the existing service-side guard.
	ExpectedPID   int    `json:"expected_pid,omitempty"`
	ExpectedStart uint64 `json:"expected_start,omitempty"`
	// Account is the account the sender's confirm named for Agent ("default"
	// included). The service refuses the switch when it would pick another
	// now. Empty, from an older client, takes whichever it picks.
	Account string `json:"account,omitempty"`
	// On is the account the builder picked. With the agent the session runs,
	// the session moves: the same conversation goes on there. Empty, from
	// an older client, starts Agent on its last account.
	On string `json:"on,omitempty"`
	// NoRefresh skips the record refresh before the switch. Empty, from an
	// older client, keeps the refresh.
	NoRefresh bool `json:"no_refresh,omitempty"`
	// ExpectedFolder is the folder the sender's confirm named. The service
	// refuses the switch when it would start elsewhere now. Empty, from an
	// older client, starts wherever the record says.
	ExpectedFolder string `json:"expected_folder,omitempty"`
}

// DefaultHandoff selects an evidence capture and the service's fixed switch
// prompt. Handoff adds the builder's extras to it. Any other handoff stays
// the builder's exact text; empty starts no turn.
const DefaultHandoff = "Continue from the saved handover: check the goal, latest user direction, progress, decisions, verification and next action against the current tree."

// handoffExtras joins extras to DefaultHandoff. A service that predates
// extras takes the whole line as a custom handoff, which still reads well.
const handoffExtras = " The builder adds: "

// Handoff is the handoff of a switch that continues from the handover, with
// the builder's extra instructions for it, if any.
func Handoff(extra string) string {
	if extra = strings.TrimSpace(extra); extra != "" {
		return DefaultHandoff + handoffExtras + extra
	}
	return DefaultHandoff
}

// ExtraLimit is how many characters of extras fit after DefaultHandoff in
// one first message.
func ExtraLimit() int {
	return panes.MaxAnswer - utf8.RuneCountInString(DefaultHandoff+handoffExtras)
}

// CheckExtra refuses extras that do not fit one first message, naming the
// extras' own limit, or that break a first message's other rules.
func CheckExtra(extra string) error {
	extra = strings.TrimSpace(extra)
	if !utf8.ValidString(extra) {
		return errors.New("the extras are not valid text: retype them")
	}
	if n := ExtraLimit(); utf8.RuneCountInString(extra) > n {
		return fmt.Errorf("the extras are longer than %d characters", n)
	}
	return CheckFirst(Handoff(extra), "the extras")
}

// HandoffExtra reports whether h continues from the handover, and its extras.
func HandoffExtra(h string) (extra string, ok bool) {
	if h == DefaultHandoff {
		return "", true
	}
	extra, ok = strings.CutPrefix(h, DefaultHandoff+handoffExtras)
	return strings.TrimSpace(extra), ok
}
