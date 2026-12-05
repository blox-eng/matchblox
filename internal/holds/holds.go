// Package holds keeps the sessions nothing may type into: parked by the
// builder, or held by the stoker.
package holds

import (
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

const (
	ByYou    = "you"
	ByStoker = "stoker"
)

// GoneFor is how long a hold outlives its session's absence from the snapshot.
const GoneFor = 24 * time.Hour

// Hold follows the session, not the pane: a new agent in the pane is free.
// An explicit switch keeps it on the pane instead (Rebind).
type Hold struct {
	SessionID string    `json:"session_id"`
	Pane      string    `json:"pane"`
	Name      string    `json:"name"`
	By        string    `json:"by"` // you | stoker
	Why       string    `json:"why,omitempty"`
	Rebind    bool      `json:"rebind,omitempty"` // switched: the pane's until a new session id shows there
	At        time.Time `json:"at"`
	// A snooze: the hold lifts itself at Until, or once the session asks
	// again. Neither: it stays until it is let go.
	Until     time.Time `json:"until,omitzero"`
	UntilAsks bool      `json:"until_asks,omitempty"`
}

// Store keeps holds.v2.json in a directory. An empty dir keeps them in
// memory.
type Store struct {
	dir  string
	mu   sync.Mutex
	by   map[string]Hold
	seen map[string]time.Time // when the session was last in a snapshot; not persisted
	// quiet are the UntilAsks holds whose session Expire saw asking
	// nothing: its next ask lifts the hold. Not persisted.
	quiet map[string]bool
}

type holdsFile struct {
	statefile.Head
	Holds []Hold `json:"holds"`
}

func (s *Store) file() statefile.File {
	return statefile.File{
		Dir: s.dir, Name: "holds.v2.json", Old: "holds.json", Format: 2,
		Steps: map[int]func([]byte) ([]byte, error){1: wrapHolds},
	}
}

func wrapHolds(b []byte) ([]byte, error) {
	var f holdsFile
	if err := json.Unmarshal(b, &f.Holds); err != nil {
		return nil, err
	}
	return json.Marshal(f)
}

// Open reads holds.v2.json, or migrates holds.json into it. A missing file
// is no holds. A newer or broken one is an error and stays.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, by: map[string]Hold{}, seen: map[string]time.Time{}, quiet: map[string]bool{}}
	if dir == "" {
		return s, nil
	}
	var f holdsFile
	if err := s.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	now := time.Now()
	for _, h := range f.Holds {
		if h.SessionID != "" {
			s.by[h.SessionID] = h
			s.seen[h.SessionID] = now
		}
	}
	return s, nil
}

// Set holds the session, replacing a hold it had.
func (s *Store) Set(h Hold) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.SessionID == "" {
		return errors.New("holds: a hold needs a session id")
	}
	was, had := s.by[h.SessionID]
	s.by[h.SessionID] = h
	delete(s.quiet, h.SessionID) // a new snooze waits for an ask after it
	if _, ok := s.seen[h.SessionID]; !ok {
		s.seen[h.SessionID] = time.Now()
	}
	if err := s.save(); err != nil {
		if had {
			s.by[h.SessionID] = was
		} else {
			delete(s.by, h.SessionID)
		}
		return err
	}
	return nil
}

// Release removes the hold and returns it.
func (s *Store) Release(sessionID string) (Hold, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.by[sessionID]
	if !ok {
		return Hold{}, false, nil
	}
	delete(s.by, sessionID)
	if err := s.save(); err != nil {
		s.by[sessionID] = h
		return Hold{}, false, err
	}
	delete(s.quiet, sessionID)
	return h, true, nil
}

func (s *Store) Of(sessionID string) (Hold, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.by[sessionID]
	return h, ok
}

// Pending is the Rebind hold on the pane.
func (s *Store) Pending(pane string) (Hold, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending(pane)
}

func (s *Store) pending(pane string) (Hold, bool) {
	for _, h := range s.by {
		if h.Rebind && h.Pane == pane {
			return h, true
		}
	}
	return Hold{}, false
}

// Rebind moves the pane's Rebind hold to the session now in it. It reports
// whether it moved.
func (s *Store) Rebind(pane, sessionID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.pending(pane)
	if !ok || sessionID == "" || sessionID == h.SessionID {
		return false, nil
	}
	old := h.SessionID
	wasSeen, hadSeen := s.seen[old]
	delete(s.by, old)
	delete(s.seen, old)
	h.SessionID, h.Rebind = sessionID, false
	s.by[sessionID] = h
	s.seen[sessionID] = time.Now()
	if err := s.save(); err != nil {
		delete(s.by, sessionID)
		delete(s.seen, sessionID)
		h.SessionID, h.Rebind = old, true
		s.by[old] = h
		if hadSeen {
			s.seen[old] = wasSeen
		}
		return false, err
	}
	return true, nil
}

// List is every hold, oldest first.
func (s *Store) List() []Hold {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

func (s *Store) list() []Hold {
	out := make([]Hold, 0, len(s.by))
	for _, h := range s.by {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.Before(out[j].At)
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out
}

// Held is the session ids held, for the stoker's plan.
func (s *Store) Held() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := make(map[string]bool, len(s.by))
	for id := range s.by {
		m[id] = true
	}
	return m
}

// Prune notes which sessions the snapshot holds and drops a hold whose
// session has been gone for GoneFor.
func (s *Store) Prune(present map[string]bool, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dropped := false
	for id := range s.by {
		switch {
		case present[id]:
			s.seen[id] = now
		case now.Sub(s.seen[id]) >= GoneFor:
			delete(s.by, id)
			delete(s.seen, id)
			delete(s.quiet, id)
			dropped = true
		}
	}
	if !dropped {
		return nil
	}
	return s.save()
}

// Expire lifts each hold past its Until, and each UntilAsks hold whose
// session asks again: asks says it asks now, after Expire saw it ask
// nothing since the hold. It returns the holds it lifted.
func (s *Store) Expire(now time.Time, asks func(Hold) bool) ([]Hold, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var lifted []Hold
	for id, h := range s.by {
		switch {
		case !h.Until.IsZero() && !now.Before(h.Until):
		case h.UntilAsks && asks(h):
			if !s.quiet[id] {
				continue // the ask it was snoozed on
			}
		case h.UntilAsks:
			s.quiet[id] = true
			continue
		default:
			continue
		}
		lifted = append(lifted, h)
	}
	if len(lifted) == 0 {
		return nil, nil
	}
	for _, h := range lifted {
		delete(s.by, h.SessionID)
	}
	if err := s.save(); err != nil {
		for _, h := range lifted {
			s.by[h.SessionID] = h
		}
		return nil, err
	}
	for _, h := range lifted {
		delete(s.quiet, h.SessionID)
	}
	return lifted, nil
}

// save writes holds.v2.json. Callers hold mu.
func (s *Store) save() error {
	if s.dir == "" {
		return nil
	}
	return s.file().Write(holdsFile{Holds: s.list()})
}
