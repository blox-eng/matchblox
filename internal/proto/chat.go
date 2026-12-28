package proto

import (
	"time"

	"github.com/blox-eng/matchblox/internal/state"
)

const (
	ChatSendAct         = "chat-send"
	ChatDestinationsAct = "chat-destinations"
	ChatHandoffAct      = "chat-handoff"
)

// ChatHandoffCancelAct drops the hand off whose record id is in Act.ID:
// one that waits for the turn's end, or one that failed.
const ChatHandoffCancelAct = "chat-handoff-cancel"

// ChatRestartAct starts the old agent again, with its conversation, in the
// pane of the failed hand off whose record id is in Act.ID.
const ChatRestartAct = "chat-restart"

// ChatFull is the Act.Text of chat-destinations from an app that reads
// every account, its login and its limits. Without it the answer names one
// account an agent.
const ChatFull = "full"

// ChatDestination is one choice of a hand off: an agent on an account.
// Only a full answer holds more than the two.
type ChatDestination struct {
	Agent   string `json:"agent"`
	Account string `json:"account"`
	// Login is the email and the plan, as state.Login.Login.
	Login  string       `json:"login,omitempty"`
	Meters []PhoneMeter `json:"meters,omitempty"`
	// AsOf is when the meters were read. Zero: they are live.
	AsOf time.Time `json:"as_of,omitzero"`
	// Keeps: the conversation stays.
	Keeps bool `json:"keeps,omitempty"`
	// Most: the most room in its week, of the choices that keep the
	// conversation.
	Most bool `json:"most,omitempty"`
	// No is why the row takes no pick, and Fix what to do about it.
	No  string `json:"no,omitempty"`
	Fix string `json:"fix,omitempty"`
}

type ChatDestinations struct {
	Pane         string            `json:"pane"`
	Choices      []ChatDestination `json:"choices"`
	PullRequests []ChatPullRequest `json:"pull_requests,omitempty"`
	// Now is what the session runs on, and State is rests, works or asks:
	// only in a full answer.
	Now   *ChatDestination `json:"now,omitempty"`
	State string           `json:"state,omitempty"`
	// Change is what the session changed, only in a full answer.
	// ChangeError says why a full answer has no Change.
	Change      *ChatChange `json:"change,omitempty"`
	ChangeError string      `json:"change_error,omitempty"`
}

// ChatChange is a session's change: its branch at Head against Base, the
// branch the review diffs against, and the review comments kept for Head.
type ChatChange struct {
	Branch   string `json:"branch"`
	Base     string `json:"base"`
	Head     string `json:"head"`
	Files    int    `json:"files"`
	Added    int    `json:"added"`
	Removed  int    `json:"removed"`
	Comments int    `json:"comments"`
}

// ChatHandoff is chat-handoff's Act.Text. Note is one line for the new
// agent, after the handoff. When is after (this turn) or now; "" from an
// app of today, whose act answers when the switch is over.
type ChatHandoff struct {
	Agent   string `json:"agent"`
	Account string `json:"account"`
	Note    string `json:"note,omitempty"`
	When    string `json:"when,omitempty"`
}

// The times of ChatHandoff.When.
const (
	HandoffAfter = "after"
	HandoffNow   = "now"
)

// The kinds of a HandoffRecord.
const (
	HandoffAgent   = "agent"
	HandoffAccount = "account"
)

// HandoffRecord is one pane's hand off, in state.Doc.Handoffs. Handoff is
// the first message of a switch, so the record has this name.
type HandoffRecord = state.Handoff

// HandoffEnd is one end of a hand off: an agent on an account.
type HandoffEnd = state.HandoffEnd

type ChatPullRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Status string `json:"status"`
	Failed string `json:"failed,omitempty"`
}

// ChatViewAct keeps the chat or terminal view, in Act.Text, for the listed
// session in Act.ID.
const ChatViewAct = "chat-view"

// ModePrefix starts the act that switches the agent in the pane after it,
// the listed session in Act.ID, to the mode in Act.Text: a name of
// PhoneSession.Mode. The service presses Shift+Tab until the pane shows it.
const ModePrefix = "mode:"

// ModeRevokedAct is a desk's word to a host that the phone in Act.Text is
// no longer paired: the modes it queued there do not run. On a mode act a
// desk relays, Act.Which names the phone.
const ModeRevokedAct = "mode-revoked"

// The views of a session with a chat: PhoneSession.View and ChatViewAct's text.
const (
	ViewChat     = "chat"
	ViewTerminal = "terminal"
)

// The chat stream: a phone whose hello reads ReadChat opens one listed
// session's chat and gets its entries over the phone's service connection.
const (
	KindChatOpen    Kind = "chat-open"
	KindChatResume  Kind = "chat-resume"
	KindChatOlder   Kind = "chat-older"
	KindChatClose   Kind = "chat-close"
	KindChatEntries Kind = "chat-entries"
)

// ChatOpen asks for the newest N entries of the listed session ID.
type ChatOpen struct {
	ID string `json:"id"`
	// Host is the machine the desk relays the open to; "": the desk.
	Host string `json:"host,omitempty"`
	N    int    `json:"n"`
	// Messages: the client draws a "message" entry, with its sender. Without
	// it such a line comes as the "user" entry it was before.
	Messages bool `json:"messages,omitempty"`
	// Reviews: the client draws a "review" entry, a review the app sent.
	// Without it the review comes as the "user" entry it was before.
	Reviews bool `json:"reviews,omitempty"`
}

// ChatResume opens a chat again after a reconnect. After is the last
// entry's At and ID as "<At>|<ID>".
type ChatResume struct {
	ID    string `json:"id"`
	Host  string `json:"host,omitempty"`
	N     int    `json:"n"`
	After string `json:"after"`
	// Messages and Reviews are ChatOpen's.
	Messages bool `json:"messages,omitempty"`
	Reviews  bool `json:"reviews,omitempty"`
}

// ChatOlder asks for N entries before the At in Before.
type ChatOlder struct {
	Stream string `json:"stream"`
	Before string `json:"before"`
	N      int    `json:"n"`
}

type ChatClose struct {
	Stream string `json:"stream"`
}

// ChatEntries is the service's reply to an open, a resume or an older page,
// and each batch it follows. The first reply names the Stream. Replace: the
// entries take the window's place. Older: they go before it. More: older
// entries exist.
type ChatEntries struct {
	Stream  string      `json:"stream"`
	Entries []ChatEntry `json:"entries"`
	More    bool        `json:"more,omitempty"`
	Replace bool        `json:"replace,omitempty"`
	Older   bool        `json:"older,omitempty"`
	Code    string      `json:"code,omitempty"`
	Err     string      `json:"err,omitempty"`
}

// ChatEntry is one row of the chat. At is opaque: the app sends it back.
type ChatEntry struct {
	ID      string            `json:"id"`
	At      string            `json:"at"`
	Kind    string            `json:"kind"`
	Text    string            `json:"text"`
	Extra   map[string]string `json:"extra,omitempty"`
	Segment int               `json:"segment"`
	// Time is when the agent wrote the entry. Zero: the record does not say.
	Time time.Time `json:"time,omitzero"`
}
