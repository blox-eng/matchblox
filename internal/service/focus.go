package service

import (
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/state"
)

// focusFor is how long a focus stays in the doc. The phone's console
// connects only after the gate sent the act, so the focus outlives one
// broadcast; a console that opens later than this does not move.
var focusFor = 10 * time.Second

// focusPrefix starts the act that opens a session on the consoles: a tap on
// the island or a buzz runs `matchblox console --open <n>` through the gate,
// a tap on a card `matchblox console --open <id>`.
const focusPrefix = "focus:"

// FocusAct is the act that focuses the session of target: an island number,
// or a phone id (proto.PhoneID) for a session the numbers left out.
func FocusAct(target string) string { return focusPrefix + target }

// focus puts the session of the act's number or phone id in the doc, with its pane, the
// tmux client to move there (Act.Text, the phone's tty) and the console
// that moves it (Act.Session, the phone's own), or
// Gone when its session ended or the number was never given. It
// changes nothing else, and the stoker goes on resting.
func (s *Service) focus(a proto.Act) proto.Result {
	v := strings.TrimPrefix(a.RecID, focusPrefix)
	byID := proto.IsPhoneID(v)
	n, err := strconv.Atoi(v)
	if !byID && (err != nil || n < 1 || strconv.Itoa(n) != v) {
		return proto.Result{Err: "the session number does not read: " + v}
	}
	if _, ok := s.sessionAt(a.From); ok {
		return proto.Result{Err: notTheBuilders}
	}
	if !byID && s.PushNumbers == nil {
		// No numbers (push could not open numbers.json): nothing to resolve.
		// Saying "That session ended." of a session that may well run would
		// be wrong, so the consoles just open where they are.
		return proto.Result{}
	}
	f := &state.Focus{At: s.now()}
	if remote.ClientTTY(a.Text) {
		f.Client = a.Text // the phone's tty, which the gate read from SSH_TTY
	}
	if remote.ConsoleSession(a.Session) {
		f.Console = a.Session
	}
	var id string
	known := false
	if !byID {
		id, known = s.PushNumbers.SessionOf(n)
	}
	found := false
	s.mu.Lock()
	for _, x := range s.cur.Sessions {
		if byID && proto.PhoneID(x) == v || known && x.SessionID == id {
			// An agent whose session id is not read yet has its pane.
			f.SessionID, f.Pane, found = x.SessionID, x.Pane, true
		}
	}
	if found && f.SessionID == "" && f.Pane == "" {
		// Outside tmux with no session id yet: no console can open or name it.
		s.mu.Unlock()
		return proto.Result{}
	}
	f.Gone = !found
	s.cur.Focus = f
	s.mu.Unlock()
	s.broadcast()
	return proto.Result{}
}

// expireFocus takes a focus older than focusFor out of the doc. Hold s.mu.
func (s *Service) expireFocus(now time.Time) {
	if f := s.cur.Focus; f != nil && now.Sub(f.At) >= focusFor {
		s.cur.Focus = nil
	}
}
