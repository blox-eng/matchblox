package proto

// ChatReadAct reads the recent conversation of the listed session in Act.ID.
const ChatReadAct = "chat-read"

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
