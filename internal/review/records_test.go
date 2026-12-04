package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func openRecords(t *testing.T, dir string) *Records {
	t.Helper()
	r, err := OpenRecords(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// An agent that writes the records file by hand gets nothing from it: a
// record whose MAC does not match the service's key is not read.
func TestARecordWithAWrongMACIsIgnored(t *testing.T) {
	dir := t.TempDir()
	r := openRecords(t, dir)
	if err := r.AddPass(Pass{URL: "u", Ref: "refs/heads/main", Head: "aaa"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordPush(PushRecord{Owner: Owner{Pane: "%1", PID: 10, Start: 5}, Dir: "/w/a", Branch: "main", Head: "aaa"}); err != nil {
		t.Fatal(err)
	}
	other := openRecords(t, t.TempDir()) // another key
	if err := other.AddPass(Pass{URL: "u", Ref: "refs/heads/main", Head: "fff"}); err != nil {
		t.Fatal(err)
	}
	var mine, theirs []Pass
	readJSON(t, filepath.Join(dir, passesRecord), &mine)
	readJSON(t, filepath.Join(other.dir, passesRecord), &theirs)
	changed := mine[0]
	changed.Head = "bbb"
	bare := Pass{URL: "u", Ref: "refs/heads/main", Head: "ccc", At: time.Now()}
	writeJSON(t, filepath.Join(dir, passesRecord), append(mine, changed, bare, theirs[0]))
	var pushes []PushRecord
	readJSON(t, filepath.Join(dir, pushesRecord), &pushes)
	moved := pushes[0]
	moved.Owner.Pane = "%9"
	writeJSON(t, filepath.Join(dir, pushesRecord), append(pushes, moved, PushRecord{Owner: Owner{Pane: "%8"}, Dir: "/w/a", Branch: "main", Head: "ddd"}))

	r = openRecords(t, dir)
	if got := r.Passes("u", "refs/heads/main"); !slices.Equal(got, []string{"aaa"}) {
		t.Fatalf("passes %v, want only the signed aaa", got)
	}
	for _, head := range []string{"bbb", "ccc", "fff"} {
		if r.Passed("u", "refs/heads/main", head) {
			t.Fatalf("%s counts as passed", head)
		}
	}
	ps, err := r.Pushes()
	if err != nil || len(ps) != 1 || ps[0].Owner.Pane != "%1" {
		t.Fatalf("pushes %+v, %v: want only the signed one of %%1", ps, err)
	}
	if n := r.Bad(); n != 5 {
		t.Fatalf("bad records %d, want 5", n)
	}
}

// The key is made once, readable by its owner only, and kept.
func TestTheKeyIsMadeOnceAndPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "records")
	r := openRecords(t, dir)
	fi, err := os.Stat(filepath.Join(dir, keyFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key %v, %v: want a 0600 file", fi, err)
	}
	if err := r.AddPass(Pass{URL: "u", Ref: "refs/heads/main", Head: "aaa"}); err != nil {
		t.Fatal(err)
	}
	if again := openRecords(t, dir); !again.Passed("u", "refs/heads/main", "aaa") {
		t.Fatal("a second open reads another key")
	}
}

// The pushes are bounded: a few heads per checkout and branch, and the
// newest few hundred in all.
func TestPushesAreBounded(t *testing.T) {
	r := openRecords(t, t.TempDir())
	for i := range maxPushes + 100 {
		if err := r.RecordPush(PushRecord{Dir: fmt.Sprintf("/w/%d", i), Branch: "main", Head: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	ps, _ := r.Pushes()
	if len(ps) != pushesPerOwner || ps[0].Dir != fmt.Sprintf("/w/%d", maxPushes+100-pushesPerOwner) {
		t.Fatalf("%d pushes from %s, want the owner's newest %d", len(ps), ps[0].Dir, pushesPerOwner)
	}
	r = openRecords(t, t.TempDir())
	for i := range maxPushes + 100 {
		if err := r.RecordPush(PushRecord{Owner: Owner{Pane: fmt.Sprint("%", i), PID: i + 1}, Dir: fmt.Sprintf("/w/%d", i), Branch: "main", Head: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	if ps, _ = r.Pushes(); len(ps) != maxPushes || ps[0].Dir != "/w/100" {
		t.Fatalf("%d pushes from %s, want the newest %d", len(ps), ps[0].Dir, maxPushes)
	}
	r = openRecords(t, t.TempDir())
	for i := range pushesPerBranch + 2 {
		if err := r.RecordPush(PushRecord{Dir: "/w/a", Branch: "main", Head: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	ps, _ = r.Pushes()
	if len(ps) != pushesPerBranch || ps[0].Head != "2" {
		t.Fatalf("pushes %+v, want the newest %d heads", ps, pushesPerBranch)
	}
	if err := r.ForgetPushes(func(p PushRecord) bool { return p.Head == "3" }); err != nil {
		t.Fatal(err)
	}
	if ps, _ = r.Pushes(); len(ps) != pushesPerBranch-1 {
		t.Fatalf("pushes after a forget %+v", ps)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The passes a v0.74 hook kept in the review stores move into the signed
// records once, at the first open after the upgrade. A pass written into a
// store after that is not read.
func TestOldPassesMoveOnce(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, "acme%2Fapp", "main.json")
	old := `{"approvals":{"bbb":{"from":"desk","for":{"url":"u","ref":"refs/heads/main"}}},"passes":{"u refs/heads/main":[{"head":"aaa","at":"2026-12-01T00:00:00Z"}]}}`
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "records")
	r := openRecords(t, dir)
	if err := r.MigratePasses(root); err != nil {
		t.Fatal(err)
	}
	if !r.Passed("u", "refs/heads/main", "aaa") {
		t.Fatal("the old pass did not move")
	}
	later := strings.Replace(old, `"head":"aaa"`, `"head":"ccc"`, 1)
	if err := os.WriteFile(store, []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := openRecords(t, dir).MigratePasses(root); err != nil {
		t.Fatal(err)
	}
	if r := openRecords(t, dir); r.Passed("u", "refs/heads/main", "ccc") || !r.Passed("u", "refs/heads/main", "aaa") {
		t.Fatalf("passes after a second start: %v, want only aaa", r.Passes("u", "refs/heads/main"))
	}
	s, err := Open(root, "acme/app", "main")
	if err != nil || !s.Approved("bbb") {
		t.Fatalf("the store lost its approval: %v", err)
	}
}

// Hostile: one session asks about many pushes of the branch another
// session pushed, and about many folders. The other session's record
// stays: one owner's pushes never push out another's.
func TestOneOwnerNeverEvictsAnother(t *testing.T) {
	r := openRecords(t, t.TempDir())
	a, b := Owner{Pane: "%1", PID: 1, Start: 1}, Owner{Pane: "%2", PID: 2, Start: 1}
	if err := r.RecordPush(PushRecord{Owner: a, Dir: "/w/a", Branch: "feat", Head: "a1"}); err != nil {
		t.Fatal(err)
	}
	for i := range maxPushes + 100 {
		dir := "/w/a"
		if i >= 10 {
			dir = fmt.Sprintf("/w/%d", i)
		}
		if err := r.RecordPush(PushRecord{Owner: b, Dir: dir, Branch: "feat", Head: fmt.Sprint("b", i)}); err != nil {
			t.Fatal(err)
		}
	}
	ps, _ := r.Pushes()
	if !slices.ContainsFunc(ps, func(p PushRecord) bool { return p.Owner == a && p.Head == "a1" }) {
		t.Fatalf("%d pushes: a's push of feat is gone", len(ps))
	}
	if n := len(slices.DeleteFunc(ps, func(p PushRecord) bool { return p.Owner != b })); n > pushesPerOwner {
		t.Fatalf("b keeps %d pushes, want at most %d", n, pushesPerOwner)
	}
}
