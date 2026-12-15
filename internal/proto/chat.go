package proto

// ChatReadAct reads the recent conversation of the listed session in Act.ID.
const (
	ChatReadAct         = "chat-read"
	ChatSendAct         = "chat-send"
	ChatDestinationsAct = "chat-destinations"
	ChatHandoffAct      = "chat-handoff"
)

type ChatDestination struct {
	Agent   string `json:"agent"`
	Account string `json:"account"`
}

type ChatDestinations struct {
	Pane    string            `json:"pane"`
	Choices []ChatDestination `json:"choices"`
}

// ChatRead is a bounded snapshot of the current agent's conversation.
type ChatRead struct {
	Agent     string        `json:"agent"`
	Messages  []ChatMessage `json:"messages"`
	Truncated bool          `json:"truncated,omitempty"`
}

// ChatMessage is one visible message in the transcript.
type ChatMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}
