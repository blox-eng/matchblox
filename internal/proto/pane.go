package proto

import "time"

// The pane stream: a phone opens one listed session by its phone id and
// gets its screen, then its output, over the phone's service connection.
const (
	KindOpen   Kind = "open"
	KindOpened Kind = "opened"
	KindOutput Kind = "output"
	KindInput  Kind = "input"
	KindSize   Kind = "size"
	KindClose  Kind = "close"
	KindEnded  Kind = "ended"
	KindPing   Kind = "ping"
	KindPong   Kind = "pong"
)

const (
	// SnapshotLines bounds the scrollback a snapshot carries off the computer.
	SnapshotLines = 2000
	MaxInput      = 4096
	// PaneSilence: a phone with a stream that says nothing this long is dropped.
	PaneSilence = 15 * time.Second
	// PaneGrace: a dropped link's streams wait this long, so the window is
	// back within 30 s of the drop.
	PaneGrace = 15 * time.Second
)

const (
	CodeGone    = "gone"
	CodeNoTmux  = "notmux"
	CodeTmux    = "tmux"
	CodeRefused = "refused"
	CodeFull    = "full"
	// CodeNotListed: the desk never listed this id on that host, or knows
	// no such host. A listed id that went away is CodeGone.
	CodeNotListed = "notlisted"
	// CodeOld: the far machine's matchblox has no chat.
	CodeOld = "old"
)

type PaneOpen struct {
	ID string `json:"id"`
	// Host is the machine the desk relays the open to; "": the desk.
	Host   string      `json:"host,omitempty"`
	Cols   int         `json:"cols"`
	Rows   int         `json:"rows"`
	Resume *PaneResume `json:"resume,omitempty"`
}

type PaneResume struct {
	Stream string `json:"stream"`
	Seq    uint64 `json:"seq"`
}

type PaneOpened struct {
	Stream   string        `json:"stream"`
	Err      string        `json:"err"`
	Code     string        `json:"code"`
	Resumed  bool          `json:"resumed"`
	Snapshot *PaneSnapshot `json:"snapshot,omitempty"`
}

type PaneSnapshot struct {
	Seq          uint64 `json:"seq"`
	Cols         int    `json:"cols"`
	Rows         int    `json:"rows"`
	CursorX      int    `json:"cursor_x"`
	CursorY      int    `json:"cursor_y"`
	Alt          bool   `json:"alt"`
	CursorOn     bool   `json:"cursor_on"`
	KeypadCursor bool   `json:"keypad_cursor"`
	Keypad       bool   `json:"keypad"`
	ScrollUpper  int    `json:"scroll_upper"`
	ScrollLower  int    `json:"scroll_lower"`
	// The mouse modes the pane's program turned on (DECSET 1000, 1002,
	// 1003, 1006). A phone sends a full-screen agent wheel events only
	// when it reads the mouse; an older host leaves them false.
	MouseStandard bool   `json:"mouse_standard"`
	MouseButton   bool   `json:"mouse_button"`
	MouseAny      bool   `json:"mouse_any"`
	MouseSGR      bool   `json:"mouse_sgr"`
	Text          string `json:"text"`
}

type PaneOutput struct {
	Stream string        `json:"stream"`
	Seq    uint64        `json:"seq"`
	Data   []byte        `json:"data"`
	Reset  *PaneSnapshot `json:"reset,omitempty"`
}

type PaneInput struct {
	Stream string `json:"stream"`
	Data   []byte `json:"data"`
}

type PaneSize struct {
	Stream string `json:"stream"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
}

type PaneClose struct {
	Stream string `json:"stream"`
}

type PaneEnded struct {
	Stream string `json:"stream"`
	Why    string `json:"why"`
}
