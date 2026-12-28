package stoker

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

// Store keeps the mode in stoker.json and every step in stoker.jsonl, so
// both survive a restart of the console and of the service.
type Store struct {
	dir string
	// wmu is held from read to write of the mode, so two writers never
	// undo each other; mu guards the fields.
	wmu     sync.Mutex
	mu      sync.Mutex
	mode    Mode
	entries []Entry
}

// View is what the console draws: the mode and the steps of the last run.
type View struct {
	Mode
	Run []Entry `json:"run,omitempty"`
	// Unseen: the run has a step, or the card of its end, the builder
	// has not acked.
	Unseen bool `json:"unseen,omitempty"`
	// Recipes are the `# Recipe:` names of the ways file, for the launch
	// sheet's chips.
	Recipes []string `json:"recipes,omitempty"`
	// Agent is the stoker agent's command, and Start the exact tmux
	// command matchblox starts it with on its own server. Empty: no
	// stoker agent. Missing says why it cannot start (its command is not
	// on PATH).
	Agent   string `json:"agent,omitempty"`
	Start   string `json:"start,omitempty"`
	Missing string `json:"missing,omitempty"`
	// PaneUp: the stoker agent runs. Starting: matchblox started it, and
	// it is not ready yet. Ready: it rests, and an order may be typed.
	PaneUp   bool `json:"pane_up,omitempty"`
	Starting bool `json:"starting,omitempty"`
	Ready    bool `json:"ready,omitempty"`
}

// GoSince is when a step that waits for the person's go on pane began.
// The last entry of a go is its state.
func (v *View) GoSince(pane string) (time.Time, bool) {
	if v == nil || pane == "" {
		return time.Time{}, false
	}
	last := map[string]Entry{}
	for _, e := range v.Run {
		if e.Rule == "go" && e.Pane == pane && e.Needs != "" {
			last[e.Needs] = e
		}
	}
	var since time.Time
	waits := false
	for _, e := range last {
		if e.State == "waits" && (!waits || e.At.Before(since)) {
			since, waits = e.At, true
		}
	}
	return since, waits
}

// Dir holds stoker.json and stoker.jsonl.
func (s *Store) Dir() string { return s.dir }

const modeName = "stoker.json"

func (s *Store) logPath() string  { return filepath.Join(s.dir, "stoker.jsonl") }
func (s *Store) runsPath() string { return filepath.Join(s.dir, "stoker-runs.jsonl") }

// versioned is a stoker file of format 2: format 1 had no head, and its
// body is the same.
func versioned(dir, name string) statefile.File {
	return statefile.File{
		Dir: dir, Name: name, Format: 2,
		Steps: map[int]func([]byte) ([]byte, error){1: func(b []byte) ([]byte, error) { return b, nil }},
	}
}

// ReadMode reads stoker.json alone, as it is: cheap enough for every
// sample. It never migrates or writes, because the merge guard and setup
// read it beside the service; a newer file's run that is on counts as on.
// A missing file is the stoker that never ran.
func ReadMode(dir string) (Mode, error) {
	var m Mode
	b, err := os.ReadFile(filepath.Join(dir, modeName)) //nolint:gosec // our own state dir
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// maxLine bounds one line of stoker.jsonl; a longer line is not ours.
const maxLine = 1 << 20

// Open reads the files in dir, migrating an older stoker.json. Missing
// files are an empty store. A stoker.json that is newer or does not parse
// stays as it is, and the stoker is off; a log line that does not parse is
// skipped.
func Open(dir string) (*Store, error) {
	var m Mode
	if err := versioned(dir, modeName).Read(&m); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	s := &Store{dir: dir, mode: m}
	f, err := os.Open(s.logPath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		var e Entry
		if len(line) <= maxLine && json.Unmarshal(line, &e) == nil && e.ID != "" {
			s.merge(e)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	s.prune()
	return s, nil
}

func (s *Store) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

// Set writes the mode atomically.
func (s *Store) Set(m Mode) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.set(m)
}

// Update changes the mode from what it is now: fn sees the mode and
// returns the new one, or false to leave it. No other write lands between
// the read and the write.
func (s *Store) Update(fn func(Mode) (Mode, bool)) (Mode, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	was := s.Mode()
	m, ok := fn(was)
	if !ok {
		return was, nil
	}
	if err := s.set(m); err != nil {
		return m, err
	}
	if m.Card != nil && (was.Card == nil || !was.Card.Ended.Equal(m.Card.Ended) || !was.Card.Since.Equal(m.Card.Since)) {
		return m, s.keep(*m.Card)
	}
	return m, nil
}

// keep adds a run's card to stoker-runs.jsonl, so a new run never erases
// the one before it.
func (s *Store) keep(c Card) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.runsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	return errors.Join(werr, f.Close())
}

// Runs are the cards of every run that ended, oldest first. A line that
// does not parse is skipped.
func (s *Store) Runs() ([]Card, error) {
	f, err := os.Open(s.runsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Card
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxLine)
	for sc.Scan() {
		var c Card
		if json.Unmarshal(sc.Bytes(), &c) == nil && !c.Since.IsZero() {
			out = append(out, c)
		}
	}
	return out, sc.Err()
}

func (s *Store) set(m Mode) error {
	if err := versioned(s.dir, modeName).Write(m); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = m
	s.prune()
	return nil
}

// Append writes one line and adds it to the entries; a line with a known
// ID fills in the step it names.
func (s *Store) Append(e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.logPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if err := errors.Join(werr, f.Close()); err != nil {
		return err
	}
	s.merge(e)
	return nil
}

// merge adds e or fills in the entry with its ID. Hold s.mu.
func (s *Store) merge(e Entry) {
	for i := range s.entries {
		if s.entries[i].ID != e.ID {
			continue
		}
		x := &s.entries[i]
		if e.After != 0 {
			x.After = e.After
		}
		if e.Before != 0 && e.Result == "" {
			x.Before = e.Before // the count the compact itself reports
		}
		if e.Resume != "" {
			x.Resume = e.Resume
		}
		if !e.Back.IsZero() {
			x.Back = e.Back
		}
		return
	}
	if !e.At.IsZero() {
		s.entries = append(s.entries, e)
	}
}

// prune keeps the steps of the last run and of the last PerSession, which
// the plan needs. Hold s.mu.
func (s *Store) prune() {
	keep := s.mode.Since.Add(-PerSession)
	if s.mode.Since.IsZero() {
		keep = time.Now().Add(-PerSession)
	}
	out := s.entries[:0]
	for _, e := range s.entries {
		if !e.At.Before(keep) {
			out = append(out, e)
		}
	}
	s.entries = out
}

// Entries are the steps kept in memory, oldest first.
func (s *Store) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.entries...)
}

// Pending are the sent compacts whose result is still to be read back.
func (s *Store) Pending(now time.Time) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Entry
	for _, e := range s.entries {
		if e.Rule != RuleOrder && !e.Logged() && e.Result == Sent && e.Back.IsZero() && now.Sub(e.At) < ResumeWait {
			out = append(out, e)
		}
	}
	return out
}

func (s *Store) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{Mode: s.mode}
	if s.mode.Since.IsZero() {
		return v
	}
	// A card is news until it is folded, even with no step.
	v.Unseen = !s.mode.On && s.mode.Card != nil && s.mode.Acked.Before(s.mode.Ended)
	for _, e := range s.entries {
		if e.At.Before(s.mode.Since) {
			continue
		}
		v.Run = append(v.Run, e)
		if e.At.After(s.mode.Acked) || e.Back.After(s.mode.Acked) {
			v.Unseen = true
		}
	}
	return v
}
