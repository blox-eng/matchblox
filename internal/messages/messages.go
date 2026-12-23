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
}

// Store is the folder of messages. Add makes it.
type Store struct{ Dir string }

// validID is checked before an id becomes part of a path.
var validID = regexp.MustCompile(`^m[a-z2-7]{6}$`)

func newID() string { return "m" + strings.ToLower(rand.Text()[:6]) }

func (s Store) file(id string) statefile.File {
	return statefile.File{Dir: s.Dir, Name: id + ".json", Format: 1}
}

// Add stores m under a new id and returns the id.
func (s Store) Add(m Message) (string, error) {
	if s.Dir == "" {
		return "", errors.New("this service has no folder for messages")
	}
	if !utf8.ValidString(m.Text) { // JSON would change it
		return "", errors.New("the message is not valid UTF-8")
	}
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

// Get is the message id names, or ErrNone.
func (s Store) Get(id string) (Message, error) {
	if !validID.MatchString(id) {
		return Message{}, ErrNone
	}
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

// Unread is how many messages to has not read. A file that does not read
// counts for nobody.
func (s Store) Unread(to chains.Member) int {
	n := 0
	_ = s.each(func(m Message) error {
		if m.To.Same(to) && m.ReadAt.IsZero() {
			n++
		}
		return nil
	})
	return n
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
// receiver are both gone. live tells if a session is still here. A file that
// does not read stays, and is in the error.
func (s Store) Prune(now time.Time, live func(chains.Member) bool) error {
	return s.each(func(m Message) error {
		old := !m.ReadAt.IsZero() && now.Sub(m.ReadAt) >= Keep
		if !old && (live(m.From) || live(m.To)) {
			return nil
		}
		return s.Remove(m.ID)
	})
}

// Members are the sessions that sent or got a message here, each once.
func (s Store) Members() ([]chains.Member, error) {
	seen := map[chains.Member]bool{}
	err := s.each(func(m Message) error {
		seen[m.From], seen[m.To] = true, true
		return nil
	})
	return slices.Collect(maps.Keys(seen)), err
}

// Rename names each session that is a key of now by its value, in every
// message.
func (s Store) Rename(now map[chains.Member]chains.Member) error {
	return s.each(func(m Message) error {
		from, sent := now[m.From]
		to, got := now[m.To]
		if sent {
			m.From = from
		}
		if got {
			m.To = to
		}
		if !sent && !got {
			return nil
		}
		return s.file(m.ID).Write(m)
	})
}

// each calls do with every message, and returns the errors of all.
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
		m, err := s.Get(id)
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
