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
	"maps"
	"net/url"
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
// from which checkout, to which remote, and whether it waits.
type PushRecord struct {
	Owner  Owner     `json:"owner"`
	Dir    string    `json:"dir"`
	URL    string    `json:"url,omitempty"` // the remote it went to, "" from v0.75 or before
	Branch string    `json:"branch"`
	Head   string    `json:"head"`
	Held   bool      `json:"held,omitempty"`
	Over   string    `json:"over,omitempty"` // what the remote had of the branch then, "" none
	Base   string    `json:"base,omitempty"` // the commit its judgment measured from, "" none
	At     time.Time `json:"at"`
	MAC    string    `json:"mac"`
}

const (
	keyFile        = "key"
	passesRecord   = "passes.json"
	pushesRecord   = "pushes.json"
	defaultsRecord = "defaults.json"
	startsRecord   = "starts.json"
	dismissRecord  = "dismissed.json"
	prsRecord      = "prs.json"
	// prsKept is how many answers of the forge are kept.
	prsKept = 2000
	// dismissedKept is how many dismissed cards are kept.
	dismissedKept = 500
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

// migratedMark is the file whose presence says the records of the review
// stores under a reviews root moved here.
const migratedMark = "migrated"

// Migrate moves what a service and a hook of v0.74 or before kept in the
// review stores under root into these records, once: the passes, the
// remotes' defaults and the marks of a review's start, and it signs the
// approvals kept there. A store the agent could write is read at the
// upgrade only: the mark is written before any store is read, so a move
// that fails partway is never run again. An entry the records cannot take
// is skipped, and the error names it.
func (r *Records) Migrate(root string) error {
	mark := filepath.Join(r.dir, migratedMark)
	if _, err := os.Stat(mark); err == nil {
		return nil
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		return err
	}
	repos, err := filepath.Glob(filepath.Join(root, "*"))
	if err != nil {
		return err
	}
	var errs []error
	for _, dir := range repos {
		if repo, err := url.PathUnescape(filepath.Base(dir)); err == nil {
			errs = append(errs, r.migrateRepo(dir, repo)...)
		}
	}
	return errors.Join(errs...)
}

// migrateRepo moves the records of repo's stores in dir. An entry that
// does not move is skipped; its error is returned.
func (r *Records) migrateRepo(dir, repo string) []error {
	var errs []error
	if _, err := os.Stat(filepath.Join(dir, "started%.json")); err == nil {
		errs = append(errs, r.MarkStarted(repo))
	}
	if b, err := os.ReadFile(filepath.Join(dir, "remotes%.json")); err == nil { //nolint:gosec // a store under the service's reviews root
		var d map[string]RemoteDefault
		if json.Unmarshal(b, &d) == nil {
			errs = append(errs, r.RecordDefaults(d))
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return append(errs, err)
	}
	for _, f := range files {
		branch, err := url.PathUnescape(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil || strings.HasSuffix(f, "%.json") {
			continue
		}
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
				errs = append(errs, r.AddPass(Pass{URL: key[:i], Ref: key[i+1:], Head: p.Head, At: p.At}))
			}
		}
		if s, err := Open(filepath.Dir(dir), repo, branch); err == nil {
			errs = append(errs, s.sealAll(r))
		}
	}
	return errs
}

// Stamp changes when a record is written.
func (r *Records) Stamp() string {
	stamp := ""
	for _, name := range []string{passesRecord, pushesRecord, defaultsRecord, dismissRecord} {
		if fi, err := os.Stat(filepath.Join(r.dir, name)); err == nil {
			stamp += fmt.Sprintf("%d:%d;", fi.ModTime().UnixNano(), fi.Size())
		} else {
			stamp += "-;"
		}
	}
	return stamp
}

// defaultRecord is a remote's default, by its url, signed.
type defaultRecord struct {
	URL string `json:"url"`
	RemoteDefault
	MAC string `json:"mac"`
}

// startRecord marks a repository the review has watched: its branches
// with no record were kept as they were then, and from then on are
// judged.
type startRecord struct {
	Repo string    `json:"repo"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac"`
}

func (r *Records) defaults() ([]defaultRecord, error) {
	return readSigned(r, defaultsRecord, func(d defaultRecord) string { return d.MAC }, func(d defaultRecord) defaultRecord {
		d.MAC = ""
		d.MAC = r.mac(d)
		return d
	})
}

func (r *Records) starts() ([]startRecord, error) {
	return readSigned(r, startsRecord, func(x startRecord) string { return x.MAC }, func(x startRecord) startRecord {
		x.MAC = ""
		x.MAC = r.mac(x)
		return x
	})
}

// RecordDefaults keeps each remote's default, by url, for a remote that
// has no record yet: a record is never overwritten, as a later launch
// reads a checkout the agent may have moved.
func (r *Records) RecordDefaults(d map[string]RemoteDefault) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.defaults()
	if err != nil {
		all = nil
	}
	n := len(all)
	for _, url := range slices.Sorted(maps.Keys(d)) {
		rd := d[url]
		if url == "" || rd.Branch == "" || rd.SHA == "" || slices.ContainsFunc(all, func(o defaultRecord) bool { return o.URL == url }) {
			continue
		}
		rd.At = time.Now().UTC()
		rec := defaultRecord{URL: url, RemoteDefault: rd}
		rec.MAC = r.mac(rec)
		all = append(all, rec)
	}
	if len(all) == n {
		return nil
	}
	return r.write(defaultsRecord, all)
}

// Defaults are the remotes' defaults RecordDefaults kept, by url.
func (r *Records) Defaults() map[string]RemoteDefault {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.defaults()
	d := make(map[string]RemoteDefault, len(all))
	for _, x := range all {
		d[x.URL] = x.RemoteDefault
	}
	return d
}

// Dismissal is the owner's word that the card of a held push of Head to
// Ref on the remote at URL, which had Over then, is gone for good. It lets
// nothing go.
type Dismissal struct {
	URL  string    `json:"url"`
	Ref  string    `json:"ref"`
	Head string    `json:"head"`
	Over string    `json:"over,omitempty"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac"`
}

func (r *Records) dismissed() ([]Dismissal, error) {
	return readSigned(r, dismissRecord, func(d Dismissal) string { return d.MAC }, func(d Dismissal) Dismissal {
		d.MAC = ""
		d.MAC = r.mac(d)
		return d
	})
}

// Dismiss keeps d, signed.
func (r *Records) Dismiss(d Dismissal) error {
	if d.URL == "" || d.Ref == "" || d.Head == "" {
		return errors.New("review: a dismissal needs its remote, ref and head")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.dismissed()
	if err != nil {
		all = nil
	}
	all = slices.DeleteFunc(all, func(o Dismissal) bool {
		return o.URL == d.URL && o.Ref == d.Ref && o.Head == d.Head && o.Over == d.Over
	})
	d.At = time.Now().UTC()
	d.MAC = ""
	d.MAC = r.mac(d)
	all = append(all, d)
	return r.write(dismissRecord, all[max(0, len(all)-dismissedKept):])
}

// Dismissed: the owner dismissed the card of head to ref at url, over
// over, after the push of it made at pushed: a push asked again since has
// its card back.
func (r *Records) Dismissed(url, ref, head, over string, pushed time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.dismissed()
	return slices.ContainsFunc(all, func(d Dismissal) bool {
		return d.URL == url && d.Ref == ref && d.Head == head && d.Over == over && d.At.After(pushed)
	})
}

// PRAnswer is the forge's word on a head of a remote's default branch:
// whether it came there through a merged pull request into Branch.
type PRAnswer struct {
	URL    string    `json:"url"`
	Branch string    `json:"branch"`
	Head   string    `json:"head"`
	Merged bool      `json:"merged,omitempty"`
	At     time.Time `json:"at"`
	MAC    string    `json:"mac"`
}

func (r *Records) prs() ([]PRAnswer, error) {
	return readSigned(r, prsRecord, func(a PRAnswer) string { return a.MAC }, func(a PRAnswer) PRAnswer {
		a.MAC = ""
		a.MAC = r.mac(a)
		return a
	})
}

// RecordPR keeps a, signed, in the place of an older answer of its head.
func (r *Records) RecordPR(a PRAnswer) error {
	if a.URL == "" || a.Branch == "" || a.Head == "" {
		return errors.New("review: a forge's answer needs its remote, branch and head")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.prs()
	if err != nil {
		all = nil
	}
	all = slices.DeleteFunc(all, func(o PRAnswer) bool { return o.URL == a.URL && o.Branch == a.Branch && o.Head == a.Head })
	a.At = time.Now().UTC()
	a.MAC = ""
	a.MAC = r.mac(a)
	all = append(all, a)
	return r.write(prsRecord, all[max(0, len(all)-prsKept):])
}

// PR is the forge's kept answer on head of branch at url: merged, and
// whether there is one.
func (r *Records) PR(url, branch, head string) (merged, known bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.prs()
	i := slices.IndexFunc(all, func(a PRAnswer) bool { return a.URL == url && a.Branch == branch && a.Head == head })
	if i < 0 {
		return false, false
	}
	return all[i].Merged, true
}

// MarkStarted keeps that the review watches repo from now.
func (r *Records) MarkStarted(repo string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.starts()
	if err != nil {
		all = nil
	}
	if slices.ContainsFunc(all, func(x startRecord) bool { return x.Repo == repo }) {
		return nil
	}
	x := startRecord{Repo: repo, At: time.Now().UTC()}
	x.MAC = r.mac(x)
	return r.write(startsRecord, append(all, x))
}

// Started: the review has watched repo before.
func (r *Records) Started(repo string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.starts()
	return slices.ContainsFunc(all, func(x startRecord) bool { return x.Repo == repo })
}
