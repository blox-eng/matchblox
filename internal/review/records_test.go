package review

import (
	"bytes"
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

// The passes, approvals, remotes' defaults and start marks a v0.74
// service and hook kept in the review stores move into the signed records
// once, at the first open after the upgrade. One written into a store
// after that is not read.
func TestOldStoresMoveOnce(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "acme%2Fapp")
	store := filepath.Join(repo, "main.json")
	old := `{"approvals":{"bbb":{"from":"desk","for":{"url":"u","ref":"refs/heads/main"}}},"passes":{"u refs/heads/main":[{"head":"aaa","at":"2026-12-01T00:00:00Z"}]}}`
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"main.json": old, "remotes%.json": `{"u":{"branch":"main","sha":"aaa"}}`, "started%.json": `{}`} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(t.TempDir(), "records")
	r := openRecords(t, dir)
	if err := r.Migrate(root); err != nil {
		t.Fatal(err)
	}
	sealed, err := Open(root, "acme/app", "main")
	if err != nil || !sealed.SealedBy(r).Approved("bbb") {
		t.Fatalf("the store lost its approval: %v", err)
	}
	if !r.Passed("u", "refs/heads/main", "aaa") || r.Defaults()["u"].SHA != "aaa" || !r.Started("acme/app") {
		t.Fatalf("passed %v, defaults %+v, started %v: the old records did not move", r.Passes("u", "refs/heads/main"), r.Defaults(), r.Started("acme/app"))
	}
	later := strings.Replace(strings.Replace(old, `"head":"aaa"`, `"head":"ccc"`, 1), `"bbb"`, `"ddd"`, 1)
	if err := os.WriteFile(store, []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "acme%2Fother")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "started%.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = openRecords(t, dir)
	if err := r.Migrate(root); err != nil {
		t.Fatal(err)
	}
	if r.Passed("u", "refs/heads/main", "ccc") || !r.Passed("u", "refs/heads/main", "aaa") || r.Started("acme/other") {
		t.Fatalf("after a second start: passes %v, acme/other started %v, want only aaa and no start", r.Passes("u", "refs/heads/main"), r.Started("acme/other"))
	}
	s, err := Open(root, "acme/app", "main")
	if err != nil {
		t.Fatal(err)
	}
	if s.SealedBy(r); s.Approved("ddd") {
		t.Fatal("an approval written after the move counts")
	}
}

// oldStore writes text as the v0.74 store of acme/app's main under root.
func oldStore(t *testing.T, root, text string) {
	t.Helper()
	repo := filepath.Join(root, "acme%2Fapp")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A store entry the records cannot take is skipped; the good ones move.
func TestABadOldEntryLeavesTheGoodOnesMoved(t *testing.T) {
	root := t.TempDir()
	oldStore(t, root, `{"passes":{"u refs/heads/main":[{"head":""},{"head":"aaa"}]}}`)
	r := openRecords(t, t.TempDir())
	if err := r.Migrate(root); err == nil {
		t.Fatal("the bad entry is not reported")
	}
	if !r.Passed("u", "refs/heads/main", "aaa") {
		t.Fatalf("passes %v, want aaa moved past the bad entry", r.Passes("u", "refs/heads/main"))
	}
}

// Hostile: a move that failed partway is never run again, so a pass an
// agent plants in the old store afterwards is never signed.
func TestAFailedMoveNeverRunsAgain(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	oldStore(t, root, `{"passes":{"u refs/heads/main":[{"head":""}]}}`)
	if err := openRecords(t, dir).Migrate(root); err == nil {
		t.Fatal("the bad entry is not reported")
	}
	oldStore(t, root, `{"passes":{"u refs/heads/main":[{"head":"ccc"}]}}`)
	r := openRecords(t, dir)
	if err := r.Migrate(root); err != nil {
		t.Fatal(err)
	}
	if r.Passed("u", "refs/heads/main", "ccc") {
		t.Fatal("a pass planted after a failed move is signed")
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

// Hostile: an approval written into a review store by any other hand
// than the service's is no approval to a store the records seal.
func TestAForgedApprovalIsNone(t *testing.T) {
	root := t.TempDir()
	r := openRecords(t, t.TempDir())
	to := Target{URL: "u", Ref: "refs/heads/main"}
	forged, err := Open(root, "o/r", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := forged.Approve("h1", "desk", to); err != nil {
		t.Fatal(err)
	}
	sealed, err := Open(root, "o/r", "main")
	if err != nil {
		t.Fatal(err)
	}
	sealed.SealedBy(r)
	if sealed.Approved("h1") {
		t.Fatal("an approval the records did not sign counts")
	}
	if empty, err := sealed.Empty(); err != nil || !empty {
		t.Fatalf("Empty = %v, %v: a forged approval fills the store", empty, err)
	}
	if err := sealed.Approve("h2", "desk", to); err != nil {
		t.Fatal(err)
	}
	if !sealed.Approved("h2") {
		t.Fatal("the service's own approval does not count")
	}
	other, err := Open(root, "o/r2", "main")
	if err != nil {
		t.Fatal(err)
	}
	copyStore(t, sealed, other)
	if other.SealedBy(r).Approved("h2") {
		t.Fatal("an approval copied to another repository's store counts")
	}
}

func copyStore(t *testing.T, from, to *Store) {
	t.Helper()
	b, err := os.ReadFile(from.file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to.file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Hostile: a record of a remote's default is kept once; a later launch,
// from a checkout the agent may have moved, does not overwrite it.
func TestRecordedDefaultIsNeverOverwritten(t *testing.T) {
	r := openRecords(t, t.TempDir())
	if err := r.RecordDefaults(map[string]RemoteDefault{"u": {Branch: "main", SHA: "aaa"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordDefaults(map[string]RemoteDefault{"u": {Branch: "trunk", SHA: "bbb"}, "v": {Branch: "main", SHA: "ccc"}}); err != nil {
		t.Fatal(err)
	}
	got := r.Defaults()
	if got["u"].Branch != "main" || got["u"].SHA != "aaa" || got["v"].SHA != "ccc" {
		t.Fatalf("Defaults = %+v, want u kept at main aaa and v added", got)
	}
}

// Hostile: a remote's default and the start of a repository's review
// written by hand into the records are not read.
func TestForgedDefaultsAndStartsAreNotRead(t *testing.T) {
	dir := t.TempDir()
	r := openRecords(t, dir)
	if err := r.RecordDefaults(map[string]RemoteDefault{"u": {Branch: "main", SHA: "aaa"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.MarkStarted("o/r"); err != nil {
		t.Fatal(err)
	}
	if !r.Started("o/r") || r.Started("o/other") || r.Defaults()["u"].SHA != "aaa" {
		t.Fatalf("Started %v, Defaults %+v: the service's own records do not read", r.Started("o/r"), r.Defaults())
	}
	for _, name := range []string{defaultsRecord, startsRecord} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		b = bytes.ReplaceAll(bytes.ReplaceAll(b, []byte(`"aaa"`), []byte(`"bbb"`)), []byte(`"o/r"`), []byte(`"o/x"`))
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r.Started("o/x") || r.Defaults()["u"].SHA != "" {
		t.Fatalf("Started %v, Defaults %+v: an edited record is read", r.Started("o/x"), r.Defaults())
	}
}
