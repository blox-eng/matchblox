// Package engage keeps a record of how the person uses each session: what
// they send it, when they open it, and the minutes they spend in it. The
// record fades, so a session used all day ranks above one touched once,
// and yesterday's use is near nothing by the morning.
package engage

import (
	"errors"
	"io/fs"
	"math"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

// The weight of each use: a send, a look, and one active minute.
const (
	Send   = 3.0
	Look   = 1.0
	Minute = 1.0
)

const (
	// HalfLife halves a score: use all day outweighs one touch now.
	HalfLife = 2 * time.Hour
	// Forget drops a session gone this long from the record.
	Forget = 24 * time.Hour
	// Settle is the least time between two changes of a published score.
	Settle = 10 * time.Minute
	// Margin is the step a live score must take from the published one
	// before the published one follows: up by Margin times, or down to
	// 1/Margin.
	Margin = 1.5
	// faint is a live score that publishes as no use.
	faint = 0.05
	// saveGap is the least time between two writes of the file.
	saveGap = time.Minute
)

type entry struct {
	Score  float64   `json:"score"`
	At     time.Time `json:"at"`              // when Score was last decayed
	Minute time.Time `json:"minute,omitzero"` // the last minute that counted
	Seen   time.Time `json:"seen"`            // the last time the session was present
	Pub    float64   `json:"pub,omitempty"`   // the published score
	PubAt  time.Time `json:"pub_at,omitzero"` // when Pub was set
}

// decayed is e's score at now.
func (e entry) decayed(now time.Time) float64 {
	if now.Before(e.At) {
		return e.Score
	}
	return e.Score * math.Exp2(-float64(now.Sub(e.At))/float64(HalfLife))
}

// Store keeps engage.v1.json in a directory. An empty dir keeps the
// record in memory.
type Store struct {
	dir     string
	mu      sync.Mutex
	got     map[string]entry
	savedAt time.Time
	dirty   bool
}

type file struct {
	statefile.Head
	Sessions map[string]entry `json:"sessions"`
}

func (s *Store) file() statefile.File {
	return statefile.File{Dir: s.dir, Name: "engage.v1.json", Format: 1}
}

// Open reads engage.v1.json. A missing file is an empty record. A newer or
// broken one is an error and stays as it is.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, got: map[string]entry{}}
	if dir == "" {
		return s, nil
	}
	var f file
	if err := s.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if f.Sessions != nil {
		s.got = f.Sessions
	}
	return s, nil
}

// Add counts w of use for the session key at now.
func (s *Store) Add(key string, w float64, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addLocked(key, w, now)
}

func (s *Store) addLocked(key string, w float64, now time.Time) entry {
	e := s.got[key]
	e.Score, e.At = e.decayed(now)+w, now
	if now.After(e.Seen) {
		e.Seen = now
	}
	s.got[key] = e
	s.dirty = true
	return e
}

// Active counts one active minute for key: at most once in each minute of
// the clock.
func (s *Store) Active(key string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := now.Truncate(time.Minute)
	if e, ok := s.got[key]; ok && e.Minute.Equal(m) {
		return
	}
	e := s.addLocked(key, Minute, now)
	e.Minute = m
	s.got[key] = e
}

// Score is the session's live score at now: 0 for a session with no use.
func (s *Store) Score(key string, now time.Time) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[key].decayed(now)
}

// Published is the published score of each key, in order: the number the
// list sorts by. It follows the live score only in clear steps (Margin),
// at most every Settle, so two sessions with near use do not swap places
// back and forth. A key with no use publishes 0.
func (s *Store) Published(keys []string, now time.Time) []float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]float64, len(keys))
	for i, k := range keys {
		e, ok := s.got[k]
		if !ok {
			continue
		}
		live := e.decayed(now)
		due := e.PubAt.IsZero() || now.Sub(e.PubAt) >= Settle
		if next := rungOf(live, e.Pub); due && next != e.Pub {
			e.Pub, e.PubAt = next, now
			s.got[k] = e
			s.dirty = true
		}
		out[i] = e.Pub
	}
	return out
}

// rungOf is the published score for live, given the published one: a
// step of a fixed ladder (powers of Margin), so two sessions with near use
// sit on the same step and keep their need order. It climbs as soon as
// live reaches a higher step, and falls only when live drops two steps
// below: a score that wavers at a step's edge does not move.
func rungOf(live, pub float64) float64 {
	if live < faint {
		return 0
	}
	step := math.Pow(Margin, math.Floor(math.Log(live)/math.Log(Margin)))
	if pub > 0 && step < pub && live >= pub/(Margin*Margin) {
		return pub
	}
	return step
}

// Prune marks the present sessions seen, and drops each other one unseen
// for Forget.
func (s *Store) Prune(present []string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range present {
		if e, ok := s.got[k]; ok && now.After(e.Seen) {
			e.Seen = now
			s.got[k] = e
		}
	}
	for k, e := range s.got {
		if now.Sub(e.Seen) > Forget {
			delete(s.got, k)
			s.dirty = true
		}
	}
}

// Save writes the record when it changed and the last write is a minute
// old. A zero now writes at once: the service stops.
func (s *Store) Save(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !s.dirty || !now.IsZero() && now.Sub(s.savedAt) < saveGap {
		return nil
	}
	if err := s.file().Write(file{Sessions: s.got}); err != nil {
		return err
	}
	s.dirty = false
	if !now.IsZero() {
		s.savedAt = now
	}
	return nil
}
