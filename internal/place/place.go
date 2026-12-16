// Package place keeps the order the person gives sessions by hand: each
// session's place, a number, higher first. A drop in Pocket or the Mac app
// sets the place of one session, between its new neighbours' places.
package place

import (
	"errors"
	"io/fs"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

// Forget drops a session gone this long from the record.
const Forget = 24 * time.Hour

type entry struct {
	Place float64   `json:"place"`
	Seen  time.Time `json:"seen"` // the last time the session was present
}

// Store keeps place.v1.json in a directory. An empty dir keeps the record
// in memory.
type Store struct {
	dir   string
	mu    sync.Mutex
	got   map[string]entry
	dirty bool
}

type file struct {
	statefile.Head
	Sessions map[string]entry `json:"sessions"`
}

func (s *Store) file() statefile.File {
	return statefile.File{Dir: s.dir, Name: "place.v1.json", Format: 1}
}

// Open reads place.v1.json. A missing file is an empty record. A newer or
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

// Set puts the session key at place p.
func (s *Store) Set(key string, p float64, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got[key] = entry{Place: p, Seen: now}
	s.dirty = true
}

// Published is each key's place, in keys' order: 0 for none.
func (s *Store) Published(keys []string) []float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]float64, len(keys))
	for i, k := range keys {
		out[i] = s.got[k].Place
	}
	return out
}

// Prune marks the present keys seen at now and forgets a session gone for
// Forget.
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

// Save writes the record when a place changed or a session was forgotten.
// Seen times alone do not write.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !s.dirty {
		return nil
	}
	if err := s.file().Write(file{Sessions: s.got}); err != nil {
		return err
	}
	s.dirty = false
	return nil
}
