// Package segments keeps one seat per session: its place in a pane over
// time, the name matchblox shows for it, and the run of agents and logins
// it went through.
package segments

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

const (
	MaxSegments = 256
	Forget      = 30 * 24 * time.Hour
	// PendingFor is how long a switch's pending segment waits for its
	// agent. One older belongs to a switch whose agent never ran.
	PendingFor = 10 * time.Minute
	// SeenEvery is how often a seat's last sighting alone reaches the
	// file, so that a restart forgets it Forget after it was last seen.
	SeenEvery = 24 * time.Hour
)

// Segment is one agent run in a seat. PID 0 marks a pending segment: a
// switch asked for it and no sample has seen it run yet.
type Segment struct {
	Agent     string    `json:"agent"`
	Login     string    `json:"login,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	PID       int       `json:"pid,omitempty"`
	Start     time.Time `json:"start"`
	// Transcript is the agent's session file. A segment saved before
	// matchblox kept it has none.
	Transcript string `json:"transcript,omitempty"`
	// From is where the segment's own lines start in Transcript: a move to
	// another account goes on in the same conversation, and its first From
	// bytes are the segment before's. 0: the whole file.
	From int64 `json:"from,omitempty"`
}

// NamedBy values: who gave a seat its name.
const (
	ByAgent   = "agent"
	ByBuilder = "builder"
)

type Seat struct {
	Name string `json:"name,omitempty"`
	// NamedBy is ByAgent until the builder renames the seat, then ByBuilder.
	NamedBy  string    `json:"named_by"`
	Pane     string    `json:"pane"`
	Segments []Segment `json:"segments"`
	Seen     time.Time `json:"seen"`
	// Began is the process the seat began with. Its oldest segments go
	// past MaxSegments; a file from before it has none.
	Began int `json:"began,omitempty"`
	// View is the builder's chat or terminal view; "": the default.
	View  string    `json:"view,omitempty"`
	saved time.Time // Seen as the file holds it
}

// Obs is one session as a sample sees it.
type Obs struct {
	Pane, Agent, Login, SessionID, Name, Transcript string
	PID                                             int
}

// Store keeps segments.v1.json in a directory. An empty dir keeps the
// record in memory.
type Store struct {
	dir   string
	mu    sync.Mutex
	seats []*Seat
	dirty bool
}

type file struct {
	statefile.Head
	Seats map[string]*Seat `json:"seats"`
}

func (s *Store) file() statefile.File {
	return statefile.File{Dir: s.dir, Name: "segments.v1.json", Format: 1}
}

// Open reads segments.v1.json. A missing file is an empty record. A newer
// or broken one is an error and stays as it is.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir}
	if dir == "" {
		return s, nil
	}
	var f file
	if err := s.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, st := range f.Seats {
		if st != nil && len(st.Segments) > 0 {
			st.saved = st.Seen
			s.seats = append(s.seats, st)
		}
	}
	return s, nil
}

// Observe finds or makes the seat of one sampled session and returns it.
func (s *Store) Observe(o Obs, now time.Time) Seat {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.match(o, now)
	if o.Name != "" && o.Name != st.Name && (st.Name == "" || follows(st, o)) {
		st.Name = o.Name
		s.dirty = true
	}
	last := &st.Segments[len(st.Segments)-1]
	// A pending segment waits for its own agent's login and transcript.
	if last.PID == o.PID && last.Login == "" && o.Login != "" {
		last.Login = o.Login
		s.dirty = true
	}
	if last.PID == o.PID && o.Transcript != "" && o.Transcript != last.Transcript {
		last.Transcript = o.Transcript
		s.dirty = true
	}
	if st.Pane != o.Pane {
		st.Pane = o.Pane
		s.dirty = true
	}
	st.Seen = now
	if !st.saved.IsZero() && now.Sub(st.saved) > SeenEvery {
		s.dirty = true
	}
	return copySeat(st)
}

// follows says the agent's own name still names the seat: the builder has
// not renamed it, and o is the process the seat began with. A fresh agent
// is first seen under a stand-in (its tmux window or session); a switched-in
// agent never renames the seat. A sample with no chat id may carry only the
// stand-in, as a Claude Code that exits leaves before its process does.
func follows(st *Seat, o Obs) bool {
	return st.NamedBy == ByAgent && began(st) == o.PID && o.SessionID != ""
}

func began(st *Seat) int {
	if st.Began != 0 {
		return st.Began
	}
	return st.Segments[0].PID
}

func (s *Store) match(o Obs, now time.Time) *Seat {
	if o.SessionID != "" {
		for _, st := range s.seats {
			// Newest first: a chat that came back is its latest segment.
			for i := len(st.Segments) - 1; i >= 0; i-- {
				g := st.Segments[i]
				if g.SessionID != o.SessionID {
					continue
				}
				if stillRuns(st, o) {
					return st
				}
				switch {
				case s.awaits(st, o, now):
					s.fill(&st.Segments[len(st.Segments)-1], o)
				case i != len(st.Segments)-1 && !switchedFrom(st, i, o):
					s.add(st, o, now)
				case g.PID != o.PID:
					st.Segments[i].PID = o.PID
					s.dirty = true
				}
				return st
			}
		}
	}
	if st := s.inPane(o.Pane, o.PID); st != nil {
		if stillRuns(st, o) {
			return st
		}
		if s.awaits(st, o, now) {
			s.fill(&st.Segments[len(st.Segments)-1], o)
			return st
		}
		last := &st.Segments[len(st.Segments)-1]
		switch {
		case last.PID == o.PID && (last.SessionID == "" || o.SessionID == ""):
			if o.SessionID != "" {
				last.SessionID = o.SessionID
				s.dirty = true
			}
			return st
		case last.PID == o.PID:
			// The same process opened a new conversation (Claude's /clear).
			s.add(st, o, now)
			return st
		}
	}
	st := &Seat{Name: o.Name, NamedBy: ByAgent, Pane: o.Pane, Began: o.PID}
	s.add(st, o, now)
	s.seats = append(s.seats, st)
	return st
}

// switchedFrom says o is the process of segment i, and a switch has since
// filled a later segment with another process: the old agent on its way
// out, seen in the same sample as the new one. A return is a new process,
// or the same one with no switch since (Claude's /resume).
func switchedFrom(st *Seat, i int, o Obs) bool {
	if st.Segments[i].PID != o.PID {
		return false
	}
	for _, g := range st.Segments[i+1:] {
		if g.PID != 0 && g.PID != o.PID {
			return true
		}
	}
	return false
}

// stillRuns says o is the agent a switch is replacing: the seat waits for
// the new one, and a sample may still see the old one.
func stillRuns(st *Seat, o Obs) bool {
	n := len(st.Segments)
	return n > 1 && st.Segments[n-1].PID == 0 && st.Segments[n-2].PID == o.PID
}

// awaits says the seat's pending segment waits for o. A pending segment
// for another agent, or one older than PendingFor, is dropped: its switch
// never ran an agent that a sample saw.
func (s *Store) awaits(st *Seat, o Obs, now time.Time) bool {
	n := len(st.Segments)
	last := st.Segments[n-1]
	if last.PID != 0 || n < 2 {
		return false
	}
	if last.Agent == o.Agent && now.Sub(last.Start) <= PendingFor {
		return true
	}
	st.Segments = st.Segments[:n-1]
	s.dirty = true
	return false
}

// fill gives a pending segment the agent a sample saw. The sampled login
// wins over the switch's label: one form for every segment.
func (s *Store) fill(g *Segment, o Obs) {
	g.PID, g.SessionID = o.PID, o.SessionID
	if o.Login != "" {
		g.Login = o.Login
	}
	s.dirty = true
}

func (s *Store) add(st *Seat, o Obs, now time.Time) {
	s.push(st, Segment{Agent: o.Agent, Login: o.Login, SessionID: o.SessionID, PID: o.PID, Start: now})
}

func (s *Store) push(st *Seat, g Segment) {
	st.Segments = append(st.Segments, g)
	if n := len(st.Segments) - MaxSegments; n > 0 {
		st.Segments = append([]Segment(nil), st.Segments[n:]...)
	}
	s.dirty = true
}

// inPane is the pane's seat whose process is pid, else the one waiting for
// a switch's agent, else the seat seen last in the pane: the one running
// there now. A pane can hold two agents, as a Claude Code stopped with
// Ctrl-Z and a Cursor started in its shell.
func (s *Store) inPane(pane string, pid int) *Seat {
	var got, pending, last *Seat
	newer := func(st, than *Seat) bool { return than == nil || !st.Seen.Before(than.Seen) }
	for _, st := range s.seats {
		if st.Pane != pane {
			continue
		}
		if newer(st, last) {
			last = st
		}
		if st.Segments[len(st.Segments)-1].PID == 0 && newer(st, pending) {
			pending = st
		}
		if pid != 0 && runs(st) == pid && newer(st, got) {
			got = st
		}
	}
	switch {
	case got != nil:
		return got
	case pending != nil:
		return pending
	}
	return last
}

// runs is the process of the seat's agent: while a switch is pending, the
// agent it replaces.
func runs(st *Seat) int {
	n := len(st.Segments)
	if st.Segments[n-1].PID == 0 && n > 1 {
		return st.Segments[n-2].PID
	}
	return st.Segments[n-1].PID
}

// Seat is the seat of process pid in pane: the one seen last, as a pane
// can hold one agent stopped and another running.
func (s *Store) Seat(pane string, pid int) (Seat, bool) {
	return s.find(func(st *Seat) bool { return st.Pane == pane && runs(st) == pid })
}

// Named is the seat seen last with the name.
func (s *Store) Named(name string) (Seat, bool) {
	return s.find(func(st *Seat) bool { return st.Name == name })
}

func (s *Store) find(match func(*Seat) bool) (Seat, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var got *Seat
	for _, st := range s.seats {
		if match(st) && (got == nil || !st.Seen.Before(got.Seen)) {
			got = st
		}
	}
	if got == nil {
		return Seat{}, false
	}
	return copySeat(got), true
}

// Switch adds a pending segment to the seat of process pid in pane. It is
// false when the pane has no seat.
func (s *Store) Switch(pane string, pid int, g Segment, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.inPane(pane, pid)
	if st == nil {
		return false
	}
	g.PID, g.SessionID = 0, ""
	if g.Start.IsZero() {
		g.Start = now
	}
	s.push(st, g)
	st.Seen = now
	return true
}

// Unswitch drops the pending segment a failed switch of process pid left
// in pane.
func (s *Store) Unswitch(pane string, pid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.inPane(pane, pid)
	if st == nil || len(st.Segments) < 2 || st.Segments[len(st.Segments)-1].PID != 0 {
		return
	}
	st.Segments = st.Segments[:len(st.Segments)-1]
	s.dirty = true
}

// Rename gives the seat of process pid in pane the builder's name. It is
// false when the pane has no seat.
func (s *Store) Rename(pane string, pid int, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.inPane(pane, pid)
	if st == nil {
		return false
	}
	st.Name, st.NamedBy = name, ByBuilder
	s.dirty = true
	return true
}

// SetView keeps the builder's view on the seat of process pid in pane. It
// is false when the pane has no seat.
func (s *Store) SetView(pane string, pid int, view string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.inPane(pane, pid)
	if st == nil {
		return false
	}
	st.View = view
	s.dirty = true
	return true
}

// Prune forgets a seat not seen for Forget.
func (s *Store) Prune(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.seats[:0]
	for _, st := range s.seats {
		if now.Sub(st.Seen) > Forget {
			s.dirty = true
			continue
		}
		kept = append(kept, st)
	}
	s.seats = kept
}

// Save writes the record when a seat changed or was forgotten. Seen times
// alone write once every SeenEvery.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !s.dirty {
		return nil
	}
	f := file{Seats: make(map[string]*Seat, len(s.seats))}
	for _, st := range s.seats {
		f.Seats[key(st)] = st
	}
	if err := s.file().Write(f); err != nil {
		return err
	}
	for _, st := range s.seats {
		st.saved = st.Seen
	}
	s.dirty = false
	return nil
}

func key(st *Seat) string {
	g := st.Segments[0]
	if g.SessionID != "" {
		return g.SessionID
	}
	return fmt.Sprintf("pane:%s:%d:%d", st.Pane, g.PID, g.Start.UnixNano())
}

func copySeat(st *Seat) Seat {
	c := *st
	c.Segments = append([]Segment(nil), st.Segments...)
	return c
}
