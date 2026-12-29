// Package mergeq keeps which sessions wait to merge: who is in the queue,
// who the person took out, and the order they gave it by hand. It reads
// the ships of a session and calls no program.
package mergeq

import (
	"cmp"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// The states of a spot.
const (
	In     = "in"     // the session waits in the queue
	Failed = "failed" // a pull request of it needs the person
)

// Forget drops a session gone this long from the record.
const Forget = 24 * time.Hour

// record is what the queue keeps of one session.
type record struct {
	// For is the pull request the session is in the queue for, Out the ones
	// the person took out of it.
	For string   `json:"for,omitempty"`
	Out []string `json:"out,omitempty"`
	// Spot is the last one, read at At: a restart shows it until GitHub is
	// read again.
	Spot sample.ShipSpot `json:"spot,omitzero"`
	At   time.Time       `json:"at,omitzero"`
	Seen time.Time       `json:"seen"` // the last time the session was present
}

// Store keeps mergeq.v1.json in a directory. An empty dir keeps the record
// in memory.
type Store struct {
	dir    string
	mu     sync.Mutex
	got    map[string]record
	dirty  bool
	opened bool // no sample came since the file was read
}

type file struct {
	statefile.Head
	Sessions map[string]record `json:"sessions"`
}

func (s *Store) file() statefile.File {
	return statefile.File{Dir: s.dir, Name: "mergeq.v1.json", Format: 1}
}

// Open reads mergeq.v1.json. A missing file is an empty record. A newer or
// broken one is an error and stays as it is.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, got: map[string]record{}}
	if dir == "" {
		return s, nil
	}
	var f file
	if err := s.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if f.Sessions != nil {
		s.got, s.opened = f.Sessions, true
	}
	return s, nil
}

func idOf(sh ships.Ship) string {
	return strings.ToLower(sh.Repo) + "#" + strconv.Itoa(sh.Number)
}

// Put puts the session key in the queue for its pull request sh, ready or
// not.
func (s *Store) Put(key string, sh ships.Ship, now time.Time) {
	r := record{For: idOf(sh), At: now, Seen: now}
	r.Spot = spotOf(sh)
	s.set(key, r)
}

// Take takes the session key out of the queue. It stays out for sh and for
// each other one of its ships own that could take its turn now, also after a
// push; a pull request that gets ready later brings it in again.
func (s *Store) Take(key string, sh ships.Ship, own []ships.Ship, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.got[key].Out)
	for _, o := range append([]ships.Ship{sh}, own...) {
		id := idOf(o)
		if (id == idOf(sh) || takesTurn(o)) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	s.got[key], s.dirty = record{Out: out, At: now, Seen: now}, true
}

// takesTurn: sh brings its session into the queue by itself.
func takesTurn(sh ships.Ship) bool { return ships.Ready(sh) || sh.OnlyBehind }

func (s *Store) set(key string, r record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got[key] = r
	s.dirty = true
}

// SetPlace puts the session key at place p of the queue, the person's own
// order. False: it is not in the queue.
func (s *Store) SetPlace(key string, p float64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.got[key]
	if !ok || r.For == "" {
		return false
	}
	r.Spot.Place = p
	s.got[key], s.dirty = r, true
	return true
}

// Spot steps the record of session key with its ships own, among all the
// ships of the host, and is its spot now. read is false while GitHub was
// not read since the service started: the last spot then stays, and is
// old; a session with no record has none.
func (s *Store) Spot(key string, own, all []ships.Ship, read bool, now time.Time) *sample.ShipSpot {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, had := s.got[key]
	if !read {
		if !had {
			return nil
		}
		p := r.Spot
		if p.Old.IsZero() {
			p.Old = r.At
		}
		return &p
	}
	next := step(r, own, all, now)
	if !had && next.For == "" {
		return &next.Spot // nothing to keep
	}
	was := r
	was.At, was.Seen = next.At, next.Seen
	s.got[key], s.dirty = next, s.dirty || !reflect.DeepEqual(was, next)
	p := next.Spot
	return &p
}

// step is r after a reading of the session's ships. The session is in the
// queue for one pull request. It stays while that one is open, deploys or
// failed to; a ready one takes its turn at any time.
func step(r record, own, all []ships.Ship, now time.Time) record {
	last := r.Spot
	open, broken := 0, (*ships.Ship)(nil)
	var mine *ships.Ship // the one the session is in the queue for
	var rest []ships.Ship
	for i, sh := range own {
		if sh.Stage < ships.StageMerged && sh.Kind != ships.Done {
			open++
		}
		if broken == nil && needsPerson(sh) {
			broken = &own[i]
		}
		if slices.Contains(r.Out, idOf(sh)) {
			continue
		}
		rest = append(rest, sh)
		if idOf(sh) == r.For && sh.Kind != ships.Done {
			mine = &own[i]
		}
	}
	next, any := ships.Next(rest)
	switch {
	case any && takesTurn(next):
		r.For = idOf(next)
	case mine == nil && r.For != "" && nobodys(all, r.For): // its agent starts again
		r.At, r.Seen = now, now
		return r
	case mine == nil:
		r.For = ""
	case mine.Stage >= ships.StageMerged:
		next = *mine
	}

	r.At, r.Seen, r.Spot = now, now, sample.ShipSpot{}
	if r.For == "" && broken == nil {
		r.Spot.Open = open
		return r
	}
	if r.For == "" && !any {
		next = *broken
	}
	p := spotOf(next)
	p.Open, p.On = open, ships.BuiltOn(all, next)
	if p.Can || p.Behind {
		p.Ready = now
		if (last.Can || last.Behind) && last.Number == p.Number && last.Repo == p.Repo && !last.Ready.IsZero() {
			p.Ready = last.Ready
		}
	}
	if r.For != "" {
		p.Place = last.Place
	}
	if broken != nil {
		p.State, p.Was = Failed, r.For != ""
	}
	r.Spot = p
	return r
}

// nobodys: the pull request id is still in flight, and no session drives it
// now.
func nobodys(all []ships.Ship, id string) bool {
	return slices.ContainsFunc(all, func(sh ships.Ship) bool {
		return idOf(sh) == id && sh.Kind != ships.Done && sh.Session.ID == "" && sh.Session.Pane == ""
	})
}

func spotOf(sh ships.Ship) sample.ShipSpot {
	return sample.ShipSpot{
		State: In, Repo: sh.Repo, Number: sh.Number, Word: cmp.Or(sh.Beside, sh.Word), Head: sh.Head, Old: sh.Old, Files: sh.Files,
		Can: ships.Ready(sh), Behind: sh.OnlyBehind, Going: sh.Stage >= ships.StageMerged && sh.Word == "deploying",
	}
}

// needsPerson tells a pull request that will not move by itself. It goes
// by the word: an old reading keeps the word and not the kind.
func needsPerson(sh ships.Ship) bool {
	switch sh.Word {
	case "ci failed", "conflicts", "changes", "retarget", "no deploy":
		return true
	}
	return sh.Changes
}

// Prune marks the present keys seen at now and forgets a session gone for
// Forget, not counting the time that the service did not run.
func (s *Store) Prune(present []string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		s.opened = false
		for k, r := range s.got {
			r.Seen = now
			s.got[k] = r
		}
	}
	for _, k := range present {
		if r, ok := s.got[k]; ok && now.After(r.Seen) {
			r.Seen = now
			s.got[k] = r
		}
	}
	for k, r := range s.got {
		if now.Sub(r.Seen) > Forget {
			delete(s.got, k)
			s.dirty = true
		}
	}
}

// Save writes the record when a session's changed. Times alone do not
// write.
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
