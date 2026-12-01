package numbers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/statefile"
)

func mem(id string) chains.Member {
	return chains.Member{SessionID: id, Pane: "%" + id, PID: 100, Start: 7}
}

func assign(t *testing.T, s *Store, ms ...chains.Member) []int {
	t.Helper()
	got, err := s.Assign(ms)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNumbersGoLowestFirst(t *testing.T) {
	s := open(t, t.TempDir())
	if got := assign(t, s, mem("a"), mem("b"), mem("c")); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("numbers = %v, want [1 2 3]", got)
	}
}

func TestANumberStaysWithItsSession(t *testing.T) {
	s := open(t, t.TempDir())
	assign(t, s, mem("a"), mem("b"), mem("c"))
	if got := assign(t, s, mem("a"), mem("c")); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("after b ends = %v, want [1 3]", got)
	}
	if got := assign(t, s, mem("a"), mem("c"), mem("d")); !slices.Equal(got, []int{1, 3, 2}) {
		t.Fatalf("after d starts = %v, want [1 3 2]", got)
	}
}

func TestNoNumberPastNine(t *testing.T) {
	s := open(t, t.TempDir())
	var ms []chains.Member
	for i := range 11 {
		ms = append(ms, mem(strconv.Itoa(i)))
	}
	want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 0, 0}
	if got := assign(t, s, ms...); !slices.Equal(got, want) {
		t.Fatalf("numbers = %v, want %v", got, want)
	}
}

func TestNumbersSurviveReopen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	assign(t, s, mem("a"), mem("b"), mem("c"))
	assign(t, s, mem("a"), mem("c"))
	again := open(t, dir)
	if got := assign(t, again, mem("c"), mem("a")); !slices.Equal(got, []int{3, 1}) {
		t.Fatalf("after reopen = %v, want [3 1]", got)
	}
}

func TestAClearedChatKeepsItsNumber(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	assign(t, s, mem("a"), mem("b"))
	cleared := mem("b")
	cleared.SessionID = "b2"
	if got := assign(t, s, mem("a"), cleared); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("after clear = %v, want [1 2]", got)
	}
	again := open(t, dir)
	cleared.Pane = "%moved"
	if got := assign(t, again, cleared, mem("a")); !slices.Equal(got, []int{2, 1}) {
		t.Fatalf("the new session id was not kept: %v, want [2 1]", got)
	}
}

func TestAltNumbersSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	assign(t, open(t, dir), mem("a"), mem("b"), mem("c"))
	if got := open(t, dir).Peek([]chains.Member{mem("a"), mem("b"), mem("c")}); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("after a restart = %v, want [1 2 3]", got)
	}
	if bad, _ := filepath.Glob(filepath.Join(dir, "*.bad-*")); len(bad) != 0 {
		t.Fatalf("moved aside: %v", bad)
	}
}

func TestOldAltNumbersMigrateAndStay(t *testing.T) {
	dir := t.TempDir()
	old, err := json.Marshal([]entry{{Member: mem("a"), Number: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alt-numbers.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := open(t, dir).Peek([]chains.Member{mem("a")}); !slices.Equal(got, []int{4}) {
		t.Fatalf("numbers = %v, want [4]", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "alt-numbers.v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var head statefile.Head
	if err := json.Unmarshal(b, &head); err != nil || head.Format != 2 {
		t.Fatalf("alt-numbers.v2.json head = %+v, %v; want format 2", head, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "alt-numbers.json")); err != nil || string(b) != string(old) {
		t.Fatalf("alt-numbers.json changed: %q, %v", b, err)
	}
}

func TestABrokenAltNumbersFileTurnsNumbersOff(t *testing.T) {
	dir := t.TempDir()
	body := []byte("{not json")
	if err := os.WriteFile(filepath.Join(dir, "alt-numbers.v2.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(dir)
	var broken *statefile.BrokenError
	if !errors.As(err, &broken) {
		t.Fatalf("Open = %v, want a BrokenError", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "alt-numbers.v2.json")); err != nil || string(b) != string(body) {
		t.Fatalf("alt-numbers.v2.json changed: %q, %v", b, err)
	}
	if bad, _ := filepath.Glob(filepath.Join(dir, "*.bad-*")); len(bad) != 0 {
		t.Fatalf("moved aside: %v", bad)
	}
}

// TestThePushNumbersStayWhole: numbers.json belongs to push. Before #552 this
// store read it too, moved it aside and push numbered from 1 again.
func TestThePushNumbersStayWhole(t *testing.T) {
	dir := t.TempDir()
	pushed := []byte(`{"next_session":159,"next_account":3,"sessions":{"s1":158},"accounts":{}}`)
	if err := os.WriteFile(filepath.Join(dir, "numbers.json"), pushed, 0o600); err != nil {
		t.Fatal(err)
	}
	assign(t, open(t, dir), mem("a"))
	if got := assign(t, open(t, dir), mem("b"), mem("a")); !slices.Equal(got, []int{2, 1}) {
		t.Fatalf("numbers after a restart = %v, want [2 1]", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "numbers.json")); err != nil || string(b) != string(pushed) {
		t.Fatalf("numbers.json changed: %q, %v", b, err)
	}
	if bad, _ := filepath.Glob(filepath.Join(dir, "*.bad-*")); len(bad) != 0 {
		t.Fatalf("moved aside: %v", bad)
	}
}

// TestItsOwnOldFileIsTakenOver: a build before #552 kept these numbers in
// numbers.json. The first start after it moves them to their own file.
func TestItsOwnOldFileIsTakenOver(t *testing.T) {
	dir := t.TempDir()
	old, err := json.Marshal([]entry{{Member: mem("a"), Number: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "numbers.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := assign(t, open(t, dir), mem("a")); !slices.Equal(got, []int{4}) {
		t.Fatalf("numbers = %v, want [4]", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "numbers.json")); !os.IsNotExist(err) {
		t.Fatalf("numbers.json is still there for push to misread: %v", err)
	}
}

// TestPushOpensAfterTheTakeOver: push reads numbers.json next, as main does.
func TestPushOpensAfterTheTakeOver(t *testing.T) {
	dir := t.TempDir()
	for _, old := range []string{`[{"session_id":"a","number":4}]`, `null`} {
		if err := os.WriteFile(filepath.Join(dir, "numbers.json"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		open(t, dir)
		if _, err := push.OpenNumbers(dir); err != nil {
			t.Fatalf("push after taking over %s: %v", old, err)
		}
	}
}

// TestAnOldBuildsFileIsTakenOverAgain: a build before #552 runs once after
// this one and writes its numbers to numbers.json again. They move to
// alt-numbers.json, out of push's way; this build keeps reading its v2 file.
func TestAnOldBuildsFileIsTakenOverAgain(t *testing.T) {
	dir := t.TempDir()
	assign(t, open(t, dir), mem("a"))
	old, err := json.Marshal([]entry{{Member: mem("a"), Number: 6}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "numbers.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := assign(t, open(t, dir), mem("a")); !slices.Equal(got, []int{1}) {
		t.Fatalf("numbers = %v, want [1]", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "numbers.json")); !os.IsNotExist(err) {
		t.Fatalf("numbers.json is still there for push to misread: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "alt-numbers.json")); err != nil || string(b) != string(old) {
		t.Fatalf("alt-numbers.json = %q, %v; want the old build's numbers", b, err)
	}
}

// TestTwoSessionsWithOneIDKeepTheirNumbers: a resumed chat in a second pane
// reports the first one's session id. Each keeps its own number when the
// list re-sorts.
func TestTwoSessionsWithOneIDKeepTheirNumbers(t *testing.T) {
	s := open(t, t.TempDir())
	a := chains.Member{SessionID: "X", Pane: "%1", PID: 10, Start: 1}
	b := chains.Member{SessionID: "X", Pane: "%2", PID: 20, Start: 2}
	c := chains.Member{SessionID: "Y", Pane: "%3", PID: 30, Start: 3}
	if got := assign(t, s, a, c, b); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("order a, c, b = %v, want [1 2 3]", got)
	}
	if got := assign(t, s, b, a, c); !slices.Equal(got, []int{3, 1, 2}) {
		t.Fatalf("order b, a, c = %v, want [3 1 2]", got)
	}
}
