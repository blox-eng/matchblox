package review

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Records are the passes and pushes only the service writes, in a folder
// of its own state that no match is given. Each record carries an HMAC with
// the service's key: a record any other hand wrote is not read.
type Records struct {
	mu  sync.Mutex
	dir string
	key []byte
	bad map[string]int // by file: the records of its last read that did not verify
}

// Pass is a head the hold let go to ref on the remote at url: where the
// next push to that ref is measured from. It is no approval.
type Pass struct {
	URL  string    `json:"url"`
	Ref  string    `json:"ref"`
	Head string    `json:"head"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac"`
}

// Owner is the session a push came from, as the service found it from the
// kernel's pid of the hook: its pane, else its name when it runs outside
// tmux, and the pid it was found by with that process's start, so a pid
// taken again by another process owns nothing.
type Owner struct {
	Pane    string `json:"pane,omitempty"`
	Session string `json:"session,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Start   uint64 `json:"start,omitempty"`
}

// PushRecord is one branch of one push the service judged: who pushed it,
// from which checkout, and whether it waits.
type PushRecord struct {
	Owner  Owner     `json:"owner"`
	Dir    string    `json:"dir"`
	Branch string    `json:"branch"`
	Head   string    `json:"head"`
	Held   bool      `json:"held,omitempty"`
	At     time.Time `json:"at"`
	MAC    string    `json:"mac"`
}

const (
	keyFile      = "key"
	passesRecord = "passes.json"
	pushesRecord = "pushes.json"
	// passesPerRef is how many passes are kept per remote and ref.
	passesPerRef = 100
	// pushesPerBranch is how many heads are kept per checkout and branch.
	pushesPerBranch = 4
	// pushesPerOwner is how many pushes are kept per owner.
	pushesPerOwner = 100
	// maxPushes is how many pushes are kept in all.
	maxPushes = 500
)

// OpenRecords opens the records in dir, making the folder and its key on
// the first open.
func OpenRecords(dir string) (*Records, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	key, err := recordsKey(filepath.Join(dir, keyFile))
	if err != nil {
		return nil, err
	}
	return &Records{dir: dir, key: key, bad: map[string]int{}}, nil
}

func recordsKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path) //nolint:gosec // the service's own state
	if errors.Is(err, fs.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // the service's own state
		if errors.Is(err, fs.ErrExist) {
			return recordsKey(path) // another open made it first
		}
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key)
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("review: %s holds no key", path)
	}
	return key, nil
}

func (r *Records) mac(v any) string {
	b, _ := json.Marshal(v)
	h := hmac.New(sha256.New, r.key)
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

func (r *Records) signPass(p Pass) Pass {
	p.MAC = ""
	p.MAC = r.mac(p)
	return p
}

func (r *Records) signPush(p PushRecord) PushRecord {
	p.MAC = ""
	p.MAC = r.mac(p)
	return p
}

// Bad is how many records the last reads found that do not verify.
func (r *Records) Bad() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, b := range r.bad {
		n += b
	}
	return n
}

// readSigned reads the records of name that verify; sign gives a record
// as it would be signed.
func readSigned[T any](r *Records, name string, macOf func(T) string, sign func(T) T) ([]T, error) {
	b, err := os.ReadFile(filepath.Join(r.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		r.bad[name] = 0
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []T
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("review: %s does not parse: %w", name, err)
	}
	var out []T
	for _, x := range all {
		if hmac.Equal([]byte(macOf(x)), []byte(macOf(sign(x)))) {
			out = append(out, x)
		}
	}
	r.bad[name] = len(all) - len(out)
	return out, nil
}

func (r *Records) write(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(r.dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(r.dir, name))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func (r *Records) passes() ([]Pass, error) {
	return readSigned(r, passesRecord, func(p Pass) string { return p.MAC }, r.signPass)
}

// AddPass keeps p, as the newest pass of its remote and ref.
func (r *Records) AddPass(p Pass) error {
	if p.URL == "" || p.Ref == "" || p.Head == "" {
		return errors.New("review: a pass needs its remote, ref and head")
	}
	if p.At.IsZero() {
		p.At = time.Now().UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.passes()
	if err != nil {
		all = nil // a file that does not parse is no record: start again
	}
	same := func(o Pass) bool { return o.URL == p.URL && o.Ref == p.Ref }
	all = append(slices.DeleteFunc(all, func(o Pass) bool { return same(o) && o.Head == p.Head }), r.signPass(p))
	for n, i := 0, len(all)-1; i >= 0; i-- {
		if same(all[i]) {
			if n++; n > passesPerRef {
				all = slices.Delete(all, i, i+1)
			}
		}
	}
	return r.write(passesRecord, all)
}

// Passes are the heads passed to ref on the remote at url, oldest first.
func (r *Records) Passes(url, ref string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.passes()
	var out []string
	for _, p := range all {
		if p.URL == url && p.Ref == ref {
			out = append(out, p.Head)
		}
	}
	return out
}

// Passed: the hold let head go to ref on the remote at url.
func (r *Records) Passed(url, ref, head string) bool {
	return slices.Contains(r.Passes(url, ref), head)
}

// LastPass is the head last passed to ref on the remote at url, "" none.
func (r *Records) LastPass(url, ref string) string {
	ps := r.Passes(url, ref)
	if len(ps) == 0 {
		return ""
	}
	return ps[len(ps)-1]
}

func (r *Records) pushes() ([]PushRecord, error) {
	return readSigned(r, pushesRecord, func(p PushRecord) string { return p.MAC }, r.signPush)
}

// RecordPush keeps p as its owner's last push of its head from its
// checkout and branch, beside other owners' records. An owner keeps its
// newest few records of a checkout and branch, and its newest records in
// all: one owner's pushes never push out another's.
func (r *Records) RecordPush(p PushRecord) error {
	if p.At.IsZero() {
		p.At = time.Now().UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.pushes()
	if err != nil {
		all = nil
	}
	same := func(o PushRecord) bool { return o.Dir == p.Dir && o.Branch == p.Branch && o.Owner == p.Owner }
	all = append(slices.DeleteFunc(all, func(o PushRecord) bool { return same(o) && o.Head == p.Head }), r.signPush(p))
	keepNewest(&all, same, pushesPerBranch)
	keepNewest(&all, func(o PushRecord) bool { return o.Owner == p.Owner }, pushesPerOwner)
	for len(all) > maxPushes { // the oldest of the owner that keeps the most goes
		count := map[Owner]int{}
		for _, o := range all {
			count[o.Owner]++
		}
		most := slices.MaxFunc(all, func(a, b PushRecord) int { return count[a.Owner] - count[b.Owner] }).Owner
		i := slices.IndexFunc(all, func(o PushRecord) bool { return o.Owner == most })
		all = slices.Delete(all, i, i+1)
	}
	return r.write(pushesRecord, all)
}

// keepNewest drops the oldest records of all that of names, past n.
func keepNewest(all *[]PushRecord, of func(PushRecord) bool, n int) {
	for kept, i := 0, len(*all)-1; i >= 0; i-- {
		if of((*all)[i]) {
			if kept++; kept > n {
				*all = slices.Delete(*all, i, i+1)
			}
		}
	}
}

// Pushes are the pushes kept, oldest first.
func (r *Records) Pushes() ([]PushRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pushes()
}

// ForgetPushes drops the pushes forget names.
func (r *Records) ForgetPushes(forget func(PushRecord) bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.pushes()
	if err != nil {
		return err
	}
	return r.write(pushesRecord, slices.DeleteFunc(all, forget))
}

// Dir is the folder of the records.
func (r *Records) Dir() string { return r.dir }

// migratedMark is the file whose presence says the passes of the review
// stores under a reviews root moved here.
const migratedMark = "migrated"

// MigratePasses moves the passes a hook of v0.74 or before kept in the
// review stores under root into these records, once: a store the agent
// could write is read at the upgrade only.
func (r *Records) MigratePasses(root string) error {
	mark := filepath.Join(r.dir, migratedMark)
	if _, err := os.Stat(mark); err == nil {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(root, "*", "*.json"))
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // a store under the service's reviews root
		if err != nil {
			continue
		}
		var old struct {
			Passes map[string][]struct {
				Head string    `json:"head"`
				At   time.Time `json:"at"`
			} `json:"passes"`
		}
		if json.Unmarshal(b, &old) != nil {
			continue
		}
		for key, passes := range old.Passes {
			i := strings.LastIndexByte(key, ' ')
			if i < 0 {
				continue
			}
			for _, p := range passes {
				if err := r.AddPass(Pass{URL: key[:i], Ref: key[i+1:], Head: p.Head, At: p.At}); err != nil {
					return err
				}
			}
		}
	}
	return os.WriteFile(mark, nil, 0o600)
}

// Stamp changes when a record is written.
func (r *Records) Stamp() string {
	stamp := ""
	for _, name := range []string{passesRecord, pushesRecord} {
		if fi, err := os.Stat(filepath.Join(r.dir, name)); err == nil {
			stamp += fmt.Sprintf("%d:%d;", fi.ModTime().UnixNano(), fi.Size())
		} else {
			stamp += "-;"
		}
	}
	return stamp
}
