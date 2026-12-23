package service

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/actions"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
)

// messagesPruneEvery is how often old messages are removed.
const messagesPruneEvery = time.Hour

// readMessage gives the text of message id to its receiver, its sender and
// the person. Anyone else hears what it would for an id that is not there.
// The service finds an agent by the caller's pid: a pane it only claims
// reads nothing, and neither does an agent that no sample listed yet. Its receiver's first read tells its sender.
func (s *Service) readMessage(a proto.Act, id string) proto.Result {
	s.moveMessages() // a chat cleared just now reads its own by its new id
	line := s.lineAbove(a.Caller)
	x, agent := s.sessionAt(a.From)
	agent = agent && a.FromKnown && s.leads(x, line)
	m, err := s.Messages.Get(id)
	if err != nil && !errors.Is(err, messages.ErrNone) {
		fmt.Fprintf(os.Stderr, "matchblox: message %s: %v\n", id, err)
	}
	receiver := agent && m.To.Same(memberOf(x))
	sender := agent && m.From.Same(memberOf(x))
	if err != nil || !receiver && !sender && (!s.byPerson(a) || !line.persons) {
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

// callerLine is a caller's process and its parents. agent: one of them runs
// an agent, or one cannot be read. persons: the service can tell that none
// does.
type callerLine struct {
	pids           []int
	agent, persons bool
}

// lineAbove reads the line of pid now: a sample may not list a new agent
// yet. A line that cannot be read to its first process may hide an agent, and
// so may one that lacks the process that leads its terminal, or whose leader
// lost what started it: a person's shell has tmux, sshd or a terminal's window
// above it. pid 0 is the service's own.
func (s *Service) lineAbove(pid int) callerLine {
	if pid == 0 {
		return callerLine{persons: true}
	}
	host := s.host()
	var line callerLine
	leader, above := 0, "" // above is what started leader
	for cur, hops := pid, 0; cur > 1; hops++ {
		p, ok := host.Proc(cur)
		if !ok || hops == 64 {
			line.agent = true
			return line
		}
		if cur == pid {
			if leader = p.SID; leader == 0 {
				leader = leaderOf(pid)
			}
		}
		if n := len(line.pids); n > 0 && line.pids[n-1] == leader {
			above = p.Comm
		}
		line.pids = append(line.pids, cur)
		line.agent = line.agent || sample.RunsAgent(s.agents, p.Comm, host.Argv(cur))
		cur = p.PPID
	}
	line.persons = !line.agent && above != "" && above != "systemd" // init and systemd take over what is left
	return line
}

// leads tells if x is the agent that the caller of line runs below, or one
// that still runs and whose tree the caller left: another agent may have
// started in its pane since the sample.
func (s *Service) leads(x sample.Session, line callerLine) bool {
	if slices.Contains(line.pids, x.PID) {
		return true
	}
	p, ok := s.host().Proc(x.PID)
	return !line.agent && ok && p.StartTime == x.Start
}

func (s *Service) host() procfs.Host {
	if s.procs != nil {
		return s.procs
	}
	return actions.NewHost()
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

// readMessageMembers reads which sessions the stored messages name, once: a
// prune reads them again.
func (s *Service) readMessageMembers() {
	s.mu.Lock()
	known := s.messageMembers != nil
	s.mu.Unlock()
	if known {
		return
	}
	s.messageFiles.Lock()
	defer s.messageFiles.Unlock()
	s.readMembers()
}

// readMembers is readMessageMembers for a caller that holds messageFiles.
func (s *Service) readMembers() {
	ms, err := s.Messages.Members()
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: messages:", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messageMembers = map[chains.Member]bool{}
	for _, m := range ms {
		if now, ok := s.messageMoves[m]; ok { // renamed during the read
			m = now
		}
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
	s.writeMoves()
}

// writeMoves is moveMessages for a caller that holds messageFiles.
func (s *Service) writeMoves() {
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

func (s *Service) isListed(m chains.Member) bool {
	_, ok := s.sessionOf(m)
	return ok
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
	s.pruneRun.start(func() {
		live := func(m chains.Member) bool {
			return slices.ContainsFunc(sessions, func(x sample.Session) bool { return memberOf(x).Same(m) }) ||
				m.SessionID != "" && slices.ContainsFunc(recorded, func(e recovery.Entry) bool { return e.ConversationID == m.SessionID }) ||
				s.isListed(m) // by a name it got since the sample
		}
		s.messageFiles.Lock()
		defer s.messageFiles.Unlock()
		s.writeMoves()
		if err := s.Messages.Prune(now, live); err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: messages:", err)
		}
		s.readMembers() // some are named no more
	})
}
