package review

import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// ErrNothingToSend means the head has no unsent comments.
var ErrNothingToSend = errors.New("review: no unsent comments")

// MaxRange is the most lines one comment covers.
const MaxRange = 500

// Comment is one remark on one line of a change, or on the lines Line to
// End of one side.
type Comment struct {
	File string    `json:"file"`
	Old  string    `json:"old,omitempty"` // the file's name before a rename
	Line int       `json:"line"`
	End  int       `json:"end,omitempty"` // 0: the one line
	Side string    `json:"side"`          // "old" or "new"
	Code string    `json:"code"`          // the source line
	Text string    `json:"text"`
	Head string    `json:"head"`
	At   time.Time `json:"at"`
}

// Entry is one send or one approval in a repository's history.
type Entry struct {
	Repo     string    `json:"repo"`
	Branch   string    `json:"branch"`
	Head     string    `json:"head"`
	Files    []string  `json:"files,omitempty"`
	Comments []Comment `json:"comments,omitempty"`
	Kind     string    `json:"kind"` // "send" or "ok"
	// Paste is the hex SHA-256 of the text a send pasted, trimmed, and
	// Against what that text names its change against.
	Paste   string    `json:"paste,omitempty"`
	Against string    `json:"against,omitempty"`
	At      time.Time `json:"at"`
}

// Store keeps the approvals and comments of one repository and branch
// outside any match, so a relaunched match, the desk, Pocket and the push
// hook all read the same record. Each process opens its own Store; a file
// lock per repository orders their writes.
type Store struct {
	repo, branch string
	dir, file    string
	seal         *Records // nil: every approval is read
}

type kept struct {
	Base      string              `json:"base,omitempty"`
	Approvals map[string]approval `json:"approvals,omitempty"`
	Comments  []Comment           `json:"comments,omitempty"`
}

type approval struct {
	From string    `json:"from"`
	For  Target    `json:"for"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac,omitempty"` // the seal's, of the approval in its store
	// PreBase: an ok with no base that the upgrade signed, given before
	// oks carried one; on the default branch only such an ok counts over
	// any base
	PreBase bool `json:"prebase,omitempty"`
}

// sealOf is a's MAC under s's seal: of the repository, the branch and the
// head it is kept at too, so no copy of it counts anywhere else.
func (s *Store) sealOf(head string, a approval) string {
	a.MAC = ""
	return s.seal.mac(struct {
		Repo, Branch, Head string
		Approval           approval
	}{s.repo, s.branch, head, a})
}

// Open opens the store of repo and branch under root, the service's
// reviews folder.
func Open(root, repo, branch string) (*Store, error) {
	r, err := storeName(repo)
	if err != nil {
		return nil, err
	}
	b, err := storeName(branch)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, r)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{repo: repo, branch: branch, dir: dir, file: filepath.Join(dir, b+".json")}
	if _, err := s.read(); err != nil {
		return nil, err
	}
	return s, nil
}

// storeName is name as one file name. A name with an empty, "." or ".."
// part is refused: it is no repository or branch, and it could leave root.
func storeName(name string) (string, error) {
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("review: %q is not a repository or branch name", name)
		}
	}
	return url.PathEscape(name), nil
}

// SetBase keeps base as the branch the change is measured against, unless
// one is kept already.
func (s *Store) SetBase(base string) error {
	return s.update(func(k *kept) (bool, *Entry, error) {
		if k.Base != "" {
			return false, nil, nil
		}
		k.Base = base
		return true, nil, nil
	})
}

func (s *Store) Base() string {
	k, _ := s.locked()
	return k.Base
}

// Comment keeps c unsent at its head, in the place of the line's comment
// at that head. A comment with no text takes the line's comment away.
func (s *Store) Comment(c Comment) error {
	if c.Head == "" {
		return errors.New("review: a comment needs its head")
	}
	return s.update(func(k *kept) (bool, *Entry, error) {
		return k.comment(c), nil, nil
	})
}

// Move keeps c, the comment was made at an older head, at c's head, and
// takes was away, in one write. A was no longer kept moves nothing.
func (s *Store) Move(was, c Comment) error {
	if c.Head == "" || c.Text == "" || was.Head == c.Head {
		return errors.New("review: a comment moves to a newer head, with its text")
	}
	return s.update(func(k *kept) (bool, *Entry, error) {
		i := slices.IndexFunc(k.Comments, was.sameLine)
		if i < 0 {
			return false, nil, nil
		}
		if kept := k.Comments[i]; c.End == 0 && kept.End != 0 { // a move that names no end keeps the range's
			c.End, c.Code = c.Line+kept.End-kept.Line, kept.Code
		}
		k.Comments = slices.Delete(k.Comments, i, i+1)
		k.comment(c)
		return true, nil, nil
	})
}

// sameLine: one comment a first line. A range's end is not part of it, so
// the console and an old app, which send no end, reach a range by its line.
func (c Comment) sameLine(o Comment) bool {
	return o.Head == c.Head && o.File == c.File && o.Line == c.Line && o.Side == c.Side
}

// comment keeps c as Comment does, and reports whether k changed.
func (k *kept) comment(c Comment) bool {
	i := slices.IndexFunc(k.Comments, c.sameLine)
	switch {
	case i < 0 && c.Text == "":
		return false
	case i < 0:
		k.Comments = append(k.Comments, c)
	case c.Text == "":
		k.Comments = slices.Delete(k.Comments, i, i+1)
	default:
		if was := k.Comments[i]; c.End == 0 && was.End != 0 { // an edit that names no end keeps the range's
			c.End, c.Code = was.End, was.Code
		}
		k.Comments[i] = c
	}
	return true
}

// Unsent is the comments made at head and not yet sent.
func (s *Store) Unsent(head string) []Comment {
	k, _ := s.locked()
	var out []Comment
	for _, c := range k.Comments {
		if c.Head == head {
			out = append(out, c)
		}
	}
	return out
}

// Older is the comments made at heads other than head and not yet sent.
func (s *Store) Older(head string) []Comment {
	k, _ := s.locked()
	var out []Comment
	for _, c := range k.Comments {
		if c.Head != head {
			out = append(out, c)
		}
	}
	return out
}

// Sent moves the unsent comments of head into the history, sent at head.
func (s *Store) Sent(head string) error {
	return s.update(func(k *kept) (bool, *Entry, error) {
		var sent, rest []Comment
		for _, c := range k.Comments {
			if c.Head == head {
				sent = append(sent, c)
			} else {
				rest = append(rest, c)
			}
		}
		if len(sent) == 0 {
			return false, nil, ErrNothingToSend
		}
		k.Comments = rest
		return true, &Entry{Head: head, Files: filesOf(sent), Comments: sent, Kind: "send"}, nil
	})
}

// SentPaste keeps e, a send of e.Comments, in the history and takes those
// comments from the unsent ones. One kept or changed since stays unsent:
// the agent did not get it.
func (s *Store) SentPaste(e Entry) error {
	return s.update(func(k *kept) (bool, *Entry, error) {
		k.Comments = slices.DeleteFunc(k.Comments, func(c Comment) bool { return slices.ContainsFunc(e.Comments, c.equal) })
		e.Kind, e.Files = "send", filesOf(e.Comments)
		return true, &e, nil
	})
}

// SameText: o is c's line with c's words.
func (c Comment) SameText(o Comment) bool {
	return o.File == c.File && o.Line == c.Line && o.Side == c.Side && o.Text == c.Text
}

func (c Comment) equal(o Comment) bool {
	same := c.At.Equal(o.At)
	c.At, o.At = time.Time{}, time.Time{}
	return same && c == o
}

func filesOf(cs []Comment) []string {
	var files []string
	for _, c := range cs {
		if !slices.Contains(files, c.File) {
			files = append(files, c.File)
		}
	}
	return files
}

// ClipCode is code cut to about n characters: a long line is cut, and of
// more lines the first ones stay whole, then how many are left out.
func ClipCode(code string, n int) string {
	lines, used := strings.Split(code, "\n"), 0
	for i, line := range lines {
		r := []rune(line)
		if i == 0 && len(r) > n {
			lines[0] = string(r[:n]) + "…"
		}
		if used += len(r); i > 0 && used > n {
			more := "lines"
			if len(lines)-i == 1 {
				more = "line"
			}
			return strings.Join(lines[:i], "\n") + fmt.Sprintf("\n… %d more %s", len(lines)-i, more)
		}
	}
	return strings.Join(lines, "\n")
}

// Target is the remote ref an ok is given for: the remote's url, the ref
// and the head the ref had then, Over, "" none, and the commit the change
// was read from, Base. An ok counts for that remote and ref only, and for
// the head measured from Base only; one with no Base, from v0.75 or
// before, from any.
type Target struct {
	URL  string `json:"url"`
	Ref  string `json:"ref"`
	Over string `json:"over,omitempty"`
	Base string `json:"base,omitempty"`
}

// Approve says head is ok to push to target. from is "desk" or "pocket".
// Approving the same head for the same target again changes nothing.
func (s *Store) Approve(head, from string, target Target) error {
	if from != "desk" && from != "pocket" {
		return fmt.Errorf("review: an approval comes from desk or pocket, not %q", from)
	}
	if target.URL == "" || target.Ref == "" {
		return errors.New("review: an approval needs the remote and ref it is for")
	}
	return s.update(func(k *kept) (bool, *Entry, error) {
		if a, ok := k.Approvals[head]; ok && a.For == target {
			return false, nil, nil
		}
		if k.Approvals == nil {
			k.Approvals = map[string]approval{}
		}
		a := approval{From: from, For: target, At: time.Now().UTC()}
		if s.seal != nil {
			a.MAC = s.sealOf(head, a)
		}
		k.Approvals[head] = a
		return true, &Entry{Head: head, Kind: "ok"}, nil
	})
}

// ApprovedBy is where head's ok came from, "desk" or "pocket"; "" none.
func (s *Store) ApprovedBy(head string) string {
	k, _ := s.locked()
	return k.Approvals[head].From
}

// ApprovedFor: the owner approved head for target.
func (s *Store) ApprovedFor(head string, target Target) bool {
	k, _ := s.locked()
	a, ok := k.Approvals[head]
	return ok && a.For == target
}

func (s *Store) Approved(head string) bool {
	k, _ := s.locked()
	_, ok := k.Approvals[head]
	return ok
}

// Empty: the store has no approval and no comment.
func (s *Store) Empty() (bool, error) {
	k, err := s.locked()
	return len(k.Approvals) == 0 && len(k.Comments) == 0, err
}

// Discard drops the unsent comments, at every head. typed is what the
// owner typed to confirm; only "yes" discards.
func (s *Store) Discard(typed string) error {
	if typed != "yes" {
		return errors.New("review: type yes to discard the comments")
	}
	return s.update(func(k *kept) (bool, *Entry, error) {
		changed := len(k.Comments) > 0
		k.Comments = nil
		return changed, nil, nil
	})
}

// History is this repository's sends and approvals, oldest first, none
// when they cannot be read.
func (s *Store) History() []Entry {
	h, _ := s.ReadHistory()
	return h
}

// ReadHistory is History, with why it cannot be read. No file yet is an
// empty history. A line that does not parse, such as one cut short by a
// crash, is skipped.
func (s *Store) ReadHistory() ([]Entry, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	b, err := os.ReadFile(s.historyFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		var e Entry
		if json.Unmarshal(line, &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Store) historyFile() string { return filepath.Join(s.dir, "history.jsonl") }

func (s *Store) lock() (func(), error) {
	f, err := filelock.Lock(filepath.Join(s.dir, ".lock"))
	if err != nil {
		return nil, err
	}
	return func() {
		if f != nil {
			_ = f.Close()
		}
	}, nil
}

func (s *Store) locked() (kept, error) {
	unlock, err := s.lock()
	if err != nil {
		return kept{}, err
	}
	defer unlock()
	return s.read()
}

func (s *Store) read() (kept, error) {
	var k kept
	b, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return k, err
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return kept{}, fmt.Errorf("review: %s does not parse: %w", s.file, err)
	}
	if s.seal != nil {
		maps.DeleteFunc(k.Approvals, func(head string, a approval) bool {
			return !hmac.Equal([]byte(a.MAC), []byte(s.sealOf(head, a)))
		})
	}
	return k, nil
}

// update changes the kept record under the lock. change reports whether
// the record changed, and the history entry to add, if any.
func (s *Store) update(change func(*kept) (bool, *Entry, error)) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	k, err := s.read()
	if err != nil {
		return err
	}
	changed, e, err := change(&k)
	if err != nil || !changed {
		return err
	}
	if err := s.write(k); err != nil {
		return err
	}
	if e == nil {
		return nil
	}
	e.Repo, e.Branch = s.repo, s.branch
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	return s.appendHistory(*e)
}

func (s *Store) write(k kept) error {
	b, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), s.file)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func (s *Store) appendHistory(e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.historyFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // our own state dir
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

// SealedBy makes r the seal of s: s reads only the approvals r signed,
// and signs each one it keeps.
func (s *Store) SealedBy(r *Records) *Store {
	s.seal = r
	return s
}

// sealAll signs each approval s keeps with r, as they are: what a service
// of v0.74 or before approved counts after the upgrade.
func (s *Store) sealAll(r *Records) error {
	return s.update(func(k *kept) (bool, *Entry, error) {
		s.seal = r
		for head, a := range k.Approvals {
			a.PreBase = a.For.Base == ""
			a.MAC = s.sealOf(head, a)
			k.Approvals[head] = a
		}
		return len(k.Approvals) > 0, nil, nil
	})
}
