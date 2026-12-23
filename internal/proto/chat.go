package proto

const (
	ChatSendAct         = "chat-send"
	ChatDestinationsAct = "chat-destinations"
	ChatHandoffAct      = "chat-handoff"
)

type ChatDestination struct {
	Agent   string `json:"agent"`
	Account string `json:"account"`
}

type ChatDestinations struct {
	Pane         string            `json:"pane"`
	Choices      []ChatDestination `json:"choices"`
	PullRequests []ChatPullRequest `json:"pull_requests,omitempty"`
}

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
}

// ChatResume opens a chat again after a reconnect. After is the last
// entry's At and ID as "<At>|<ID>".
type ChatResume struct {
	ID    string `json:"id"`
	Host  string `json:"host,omitempty"`
	N     int    `json:"n"`
	After string `json:"after"`
	// Messages is ChatOpen's.
	Messages bool `json:"messages,omitempty"`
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
}
