// Package messages keeps the messages agents send each other: one file a
// message, for the person's own user alone. It is pure storage; the service
// decides who may send and who may read.
package messages

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// Keep is how long a message stays after it was read.
const Keep = 14 * 24 * time.Hour

// ErrNone is the answer for an id that names no message, or is no id.
var ErrNone = errors.New("no message has this id")

// Message is one message. FromName and ToName are the sessions' names when
// it was sent. ReadAt is when its receiver first read it, zero before.
type Message struct {
	ID       string        `json:"id"`
	At       time.Time     `json:"at"`
	From     chains.Member `json:"from"`
	FromName string        `json:"from_name,omitempty"`
	To       chains.Member `json:"to"`
	ToName   string        `json:"to_name,omitempty"`
	Text     string        `json:"text"`
	ReadAt   time.Time     `json:"read_at,omitzero"`
	// Renames is how many renames there were when From and To were written:
	// the later ones apply to them. RenameSet is the names.json it counts in.
	Renames   int    `json:"renames,omitempty"`
	RenameSet string `json:"rename_set,omitempty"`
}

// renames is names.json: each rename of sessions, oldest first. Gone counts
// the ones no message needs any more, which are left out. Set tells this file
// from one the person moved away: a count in that one means nothing here.
type renames struct {
	Set  string          `json:"set,omitempty"`
	Gone int             `json:"gone,omitempty"`
	List [][]renamedPair `json:"list"`
}

type renamedPair struct {
	From chains.Member `json:"from"`
	To   chains.Member `json:"to"`
}

func (r renames) count() int { return r.Gone + len(r.List) }

// since is how many renames there were when m was written: all of List is
// later for a message that counts in another file.
func (r renames) since(m Message) int {
	if m.RenameSet != r.Set {
		return r.Gone
	}
	return min(max(m.Renames, r.Gone), r.count())
}

// apply names m's sessions as they are named now.
func (r renames) apply(m *Message) {
	for _, pairs := range r.List[r.since(*m)-r.Gone:] {
		from, to := m.From, m.To
		for _, p := range pairs {
			if from == p.From {
				m.From = p.To
			}
			if to == p.From {
				m.To = p.To
			}
		}
	}
	m.Renames, m.RenameSet = r.count(), r.Set
}

// Store is the folder of messages. Add makes it.
type Store struct{ Dir string }

// validID is checked before an id becomes part of a path.
var validID = regexp.MustCompile(`^m[a-z2-7]{6}$`)

func newID() string { return "m" + strings.ToLower(rand.Text()[:6]) }

func (s Store) file(id string) statefile.File {
	return statefile.File{Dir: s.Dir, Name: id + ".json", Format: 1}
}

func (s Store) names() statefile.File {
	return statefile.File{Dir: s.Dir, Name: "names.json", Format: 1}
}

func (s Store) renames() (renames, error) {
	var r renames
	err := s.names().Read(&r)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return r, err
}

// Add stores m under a new id and returns the id. Not while a Rename runs.
func (s Store) Add(m Message) (string, error) {
	if s.Dir == "" {
		return "", errors.New("this service has no folder for messages")
	}
	if !utf8.ValidString(m.Text) { // JSON would change it
		return "", errors.New("the message is not valid UTF-8")
	}
	r, err := s.renames()
	if err != nil {
		return "", err
	}
	m.Renames, m.RenameSet = r.count(), r.Set
	for {
		m.ID = newID()
		_, err := os.Lstat(filepath.Join(s.Dir, m.ID+".json"))
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if err := s.file(m.ID).Write(m); err != nil {
		return "", err
	}
	return m.ID, nil
}

// Get is the message id names, or ErrNone. Its sessions have the names they
// have now.
func (s Store) Get(id string) (Message, error) {
	if !validID.MatchString(id) {
		return Message{}, ErrNone
	}
	r, err := s.renames() // before the message: Prune drops what no message needs
	if err != nil {
		return Message{}, err
	}
	m, err := s.read(id)
	if err != nil {
		return Message{}, err
	}
	r.apply(&m)
	return m, nil
}

// read is the message id names as its file has it.
func (s Store) read(id string) (Message, error) {
	var m Message
	err := s.file(id).Read(&m)
	if errors.Is(err, fs.ErrNotExist) {
		return Message{}, ErrNone
	}
	if err != nil {
		return Message{}, err
	}
	m.ID = id // Prune removes by it: the file's name counts, not its body
	return m, nil
}

// MarkRead notes that the receiver of id read it at at. The first read stays.
func (s Store) MarkRead(id string, at time.Time) error {
	m, err := s.Get(id)
	if err != nil || !m.ReadAt.IsZero() {
		return err
	}
	m.ReadAt = at
	return s.file(id).Write(m)
}

// Remove removes the message id names, if there is one.
func (s Store) Remove(id string) error {
	if !validID.MatchString(id) {
		return ErrNone
	}
	err := os.Remove(filepath.Join(s.Dir, id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Prune removes each message read Keep ago, and each whose sender and
// receiver are both gone, then the renames no message needs. live tells if a
// session is still here. A file that does not read stays, and is in the error.
func (s Store) Prune(now time.Time, live func(chains.Member) bool) error {
	r, err := s.renames()
	if err != nil {
		return err
	}
	oldest := r.count()
	err = s.each(func(m Message) error {
		written := r.since(m)
		r.apply(&m)
		old := !m.ReadAt.IsZero() && now.Sub(m.ReadAt) >= Keep
		if !old && (live(m.From) || live(m.To)) {
			oldest = min(oldest, written)
			return nil
		}
		return s.Remove(m.ID)
	})
	if err != nil || oldest <= r.Gone { // a file that did not read may need them all
		return err
	}
	return s.names().Write(renames{Set: r.Set, Gone: oldest, List: r.List[oldest-r.Gone:]})
}

// Members are the sessions that sent or got a message here, each once.
func (s Store) Members() ([]chains.Member, error) {
	r, err := s.renames()
	if err != nil {
		return nil, err
	}
	seen := map[chains.Member]bool{}
	err = s.each(func(m Message) error {
		r.apply(&m)
		seen[m.From], seen[m.To] = true, true
		return nil
	})
	return slices.Collect(maps.Keys(seen)), err
}

// Rename names each session that is a key of now by its value, in every
// message stored so far. It writes one file, however many messages there are.
func (s Store) Rename(now map[chains.Member]chains.Member) error {
	r, err := s.renames()
	if err != nil {
		return err
	}
	var pairs []renamedPair
	for from, to := range now {
		pairs = append(pairs, renamedPair{from, to})
	}
	if r.Set == "" {
		r.Set = newID()
	}
	r.List = append(r.List, pairs)
	return s.names().Write(r)
}

// each calls do with every message as its file has it, and returns the errors of all.
func (s Store) each(do func(Message) error) error {
	files, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !validID.MatchString(id) {
			continue
		}
		m, err := s.read(id)
		if errors.Is(err, ErrNone) { // removed since the folder was read
			continue
		}
		if err == nil {
			err = do(m)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
