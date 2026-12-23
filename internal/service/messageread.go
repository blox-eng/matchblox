package service

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
)

// messagesPruneEvery is how often old messages are removed.
const messagesPruneEvery = time.Hour

// readMessage gives the text of message id to its receiver, its sender and
// the person. Anyone else hears what it would for an id that is not there.
// The service finds an agent by the caller's pid: a pane it only claims
// reads nothing. Its receiver's first read tells its sender.
func (s *Service) readMessage(a proto.Act, id string) proto.Result {
	s.moveMessages() // a chat cleared just now reads its own by its new id
	x, agent := s.sessionAt(a.From)
	m, err := s.Messages.Get(id)
	if err != nil && !errors.Is(err, messages.ErrNone) {
		fmt.Fprintf(os.Stderr, "matchblox: message %s: %v\n", id, err)
	}
	receiver := agent && a.FromKnown && m.To.Same(memberOf(x))
	sender := agent && a.FromKnown && m.From.Same(memberOf(x))
	if err != nil || !receiver && !sender && !s.byPerson(a) {
		return proto.Result{Err: messages.ErrNone.Error()}
	}
	if receiver && m.ReadAt.IsZero() {
		now := s.now()
		s.markRead(id, now)
		s.mu.Lock()
		s.chainsLocked().Post(m.From, fmt.Sprintf("[matchblox] %s read your message %s (%s)", x.Name, id, now.Format("15:04")), now)
		s.saveTakenLocked()
		s.mu.Unlock()
	}
	return proto.Result{Text: m.Text}
}

// markRead marks the message id as read at at. messageFiles keeps it from
// a rename of the same file.
func (s *Service) markRead(id string, at time.Time) {
	s.messageFiles.Lock()
	defer s.messageFiles.Unlock()
	if err := s.Messages.MarkRead(id, at); err != nil {
		fmt.Fprintf(os.Stderr, "matchblox: message %s: %v\n", id, err)
	}
}

// readMessageMembers reads which sessions the stored messages name, once.
func (s *Service) readMessageMembers() {
	s.messageFiles.Lock()
	defer s.messageFiles.Unlock()
	s.mu.Lock()
	known := s.messageMembers != nil
	s.mu.Unlock()
	if known {
		return
	}
	ms, err := s.Messages.Members()
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: messages:", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messageMembers = map[chains.Member]bool{}
	for _, m := range ms {
		s.messageMembers[m] = true
	}
}

// renameMessagesLocked notes the sessions that stored messages name and cur
// names otherwise now, as chains.Store.Refresh renames them. moveMessages
// writes them, out of mu. Callers hold mu.
func (s *Service) renameMessagesLocked(cur func(chains.Member) (chains.Member, bool)) {
	for _, m := range slices.Collect(maps.Keys(s.messageMembers)) {
		n, ok := cur(m)
		if !ok || n == m {
			continue
		}
		delete(s.messageMembers, m)
		s.messageMembers[n] = true
		if s.messageMoves == nil {
			s.messageMoves = map[chains.Member]chains.Member{}
		}
		for old, now := range s.messageMoves {
			if now == m { // renamed twice before the files were
				s.messageMoves[old] = n
			}
		}
		s.messageMoves[m] = n
	}
}

// moveMessages writes the new names renameMessagesLocked noted.
func (s *Service) moveMessages() {
	s.messageFiles.Lock()
	defer s.messageFiles.Unlock()
	s.mu.Lock()
	moves := s.messageMoves
	s.messageMoves = nil
	s.mu.Unlock()
	if len(moves) == 0 {
		return
	}
	if err := s.Messages.Rename(moves); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: messages:", err)
	}
}

// pruneMessages starts the removal of old messages when the last was
// messagesPruneEvery ago. Call it after a sample.
func (s *Service) pruneMessages(now time.Time) {
	s.mu.Lock()
	due := now.Sub(s.prunedAt) >= messagesPruneEvery && !s.sampleMissedLocked()
	if due {
		s.prunedAt = now
	}
	sessions := s.cur.Sessions
	s.mu.Unlock()
	if !due {
		return
	}
	var recorded []recovery.Entry
	if s.Recovery != nil {
		recorded = s.Recovery.List()
	}
	store := s.Messages
	s.pruneRun.start(func() {
		live := func(m chains.Member) bool {
			return slices.ContainsFunc(sessions, func(x sample.Session) bool { return memberOf(x).Same(m) }) ||
				m.SessionID != "" && slices.ContainsFunc(recorded, func(e recovery.Entry) bool { return e.ConversationID == m.SessionID })
		}
		s.messageFiles.Lock()
		err := store.Prune(now, live)
		s.messageFiles.Unlock()
		if err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: messages:", err)
		}
		s.mu.Lock()
		s.messageMembers = nil // read again: some are named no more
		s.mu.Unlock()
	})
}
