package push

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/sample"
)

func openNumbers(t *testing.T, dir string) *Numbers {
	t.Helper()
	n, err := OpenNumbers(dir)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestASessionKeepsItsNumber(t *testing.T) {
	dir := t.TempDir()
	n := openNumbers(t, dir)
	a, b := n.Session("a"), n.Session("b")
	if a != 1 || b != 2 {
		t.Fatalf("numbers = %d, %d; want 1, 2", a, b)
	}
	if n.Session("a") != a {
		t.Fatal("same id, new number")
	}
	n2 := openNumbers(t, dir)
	if got := n2.Session("a"); got != a {
		t.Fatalf("after reopen a = %d, want %d", got, a)
	}
	if got := n2.Session("c"); got != 3 {
		t.Fatalf("after reopen c = %d, want 3", got)
	}
	if id, ok := n2.SessionOf(2); !ok || id != "b" {
		t.Fatalf("SessionOf(2) = %q, %v", id, ok)
	}
	if _, ok := n2.SessionOf(99); ok {
		t.Fatal("SessionOf(99) found")
	}
}

func TestANumberIsNeverUsedAgain(t *testing.T) {
	dir := t.TempDir()
	n := openNumbers(t, dir)
	if n.Session("a") != 1 {
		t.Fatal("a is not 1")
	}
	if n.Session("b") != 2 {
		t.Fatal("b is not 2")
	}
	if n.Session("a") != 1 {
		t.Fatal("a changed")
	}
	// After a restart, a session that ends and a new one in its pane: the
	// new one gets a new number, and the old one keeps its own.
	n = openNumbers(t, dir)
	if got := n.Session("c"); got != 3 {
		t.Fatalf("after reopen c = %d, want 3", got)
	}
	if n.Session("a") != 1 || n.Session("b") != 2 {
		t.Fatal("a number moved on reopen")
	}
}

// A number that cannot be written down is not handed out: after a restart
// it would go to another session.
func TestANumberThatCannotBeSavedIsNotGiven(t *testing.T) {
	dir := t.TempDir()
	n := openNumbers(t, dir)
	if n.Session("a") != 1 {
		t.Fatal("a is not 1")
	}
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	n.dir = filepath.Join(blocked, "sub") // MkdirAll fails under a file
	if got := n.Session("b"); got != 0 {
		t.Fatalf("unsaved b = %d, want 0", got)
	}
	if got := n.Account("anthropic", "x"); got != 0 {
		t.Fatalf("unsaved account = %d, want 0", got)
	}
	if n.Err() == nil {
		t.Fatal("no error after a failed save")
	}
	if n.Session("a") != 1 {
		t.Fatal("a known number is still given")
	}
	ss, _, _ := n.Names([]sample.Session{{SessionID: "a", Name: "api"}, {SessionID: "b", Name: "web"}}, nil, nil)
	if len(ss) != 1 || ss[1] != "api" {
		t.Fatalf("names with a failed save = %v", ss)
	}
	n.dir = dir
	if got := n.Session("b"); got != 2 {
		t.Fatalf("b after the disk mends = %d, want 2", got)
	}
	if n.Err() != nil {
		t.Fatalf("error after a good save: %v", n.Err())
	}
	if got := openNumbers(t, dir).Session("b"); got != 2 {
		t.Fatalf("b after reopen = %d, want 2", got)
	}
}

func TestAccountsAreNumberedOnTheirOwn(t *testing.T) {
	dir := t.TempDir()
	n := openNumbers(t, dir)
	s := n.Session("a")
	x := n.Account("anthropic", "a@b.c · Max")
	y := n.Account("openai", "")
	if s != 1 || x != 1 || y != 2 {
		t.Fatalf("session %d, accounts %d, %d", s, x, y)
	}
	if n.Account("anthropic", "a@b.c · Max") != 1 {
		t.Fatal("account changed")
	}
	if openNumbers(t, dir).Account("openai", "") != 2 {
		t.Fatal("account lost on reopen")
	}
}

// Every current session and account has a number and a name, given or not
// before: the phone learns them all at one register.
func TestNamesNumberEveryCurrentSessionAndAccount(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	n.Session("gone")
	live := n.Session("live")
	acc := n.Account("anthropic", "a@b.c · Max")
	n.Account("openai", "x")
	ss, as, _ := n.Names(
		[]sample.Session{{SessionID: "live", Name: "api"}, {SessionID: "new", Name: "web"}, {SessionID: ""}},
		[]limits.Account{{Provider: "anthropic", Account: "a@b.c · Max"}, {Provider: "openai", Account: "y"}},
		nil,
	)
	if len(ss) != 2 || ss[live] != "api" || ss[n.Session("new")] != "web" || n.Session("new") != 3 {
		t.Fatalf("sessions = %v", ss)
	}
	if len(as) != 2 || as[acc] != "anthropic a@b.c · Max" || as[n.Account("openai", "y")] != "openai y" {
		t.Fatalf("accounts = %v", as)
	}
}

// A numbers file that does not parse keeps push off: starting again at 1
// would hand old numbers to new sessions.
func TestANumbersFileThatDoesNotParseIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, "{nope"); err != nil {
		t.Fatal(err)
	}
	if n, err := OpenNumbers(dir); err == nil || n != nil {
		t.Fatalf("OpenNumbers = %v, %v; want an error", n, err)
	}
}

func writeFile(dir, s string) error {
	return os.WriteFile(filepath.Join(dir, "numbers.json"), []byte(s), 0o600)
}

// TestNumbersMovedAsideComeBack: builds before #552 moved numbers.json aside
// and push numbered from 1 again. Each number given before still counts.
func TestNumbersMovedAsideComeBack(t *testing.T) {
	dir := t.TempDir()
	put := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("numbers.json", `{"next_session":5,"next_account":2,"sessions":{"s9":4},"accounts":{"a\u0000x":1}}`)
	put("numbers.json.bad-20261126T213030", `{"next_session":159,"next_account":3,"sessions":{"s1":158,"s9":7},"accounts":{"a\u0000y":2}}`)
	put("numbers.json.bad-20261127T130004", `[{"session_id":"z","number":1}]`)
	n := openNumbers(t, dir)
	if got := n.Session("s1"); got != 158 {
		t.Fatalf("s1 = %d, want 158 from the moved file", got)
	}
	if got := n.Session("s9"); got != 4 {
		t.Fatalf("s9 = %d, want 4: the current file wins", got)
	}
	if got := n.Session("new"); got != 159 {
		t.Fatalf("new = %d, want 159", got)
	}
	if got := n.Account("a", "z"); got != 3 {
		t.Fatalf("new account = %d, want 3", got)
	}
	if again := openNumbers(t, dir); again.Session("new") != 159 || again.Session("later") != 160 {
		t.Fatal("the recovered numbers were not kept")
	}
	if bad, _ := filepath.Glob(filepath.Join(dir, "numbers.json.bad-2026112[6]*")); len(bad) != 0 {
		t.Fatalf("a recovered file is still waiting: %v", bad)
	}
	if _, err := os.Stat(filepath.Join(dir, "numbers.json.bad-20261127T130004")); err != nil {
		t.Fatalf("a file of the other store was touched: %v", err)
	}
}

func TestNumbersWithNoVersionKeepTheirValues(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, `{"next_session":159,"next_account":1,"sessions":{"a":158},"accounts":{}}`); err != nil {
		t.Fatal(err)
	}
	n := openNumbers(t, dir)
	if got := n.Session("a"); got != 158 {
		t.Fatalf("a = %d, want 158", got)
	}
	if got := n.Session("b"); got != 159 {
		t.Fatalf("b = %d, want 159", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "numbers.json.v1")); err != nil {
		t.Fatalf("no copy of the old file: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "numbers.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"format":2`) {
		t.Fatalf("numbers.json = %s, want format 2", b)
	}
}

// A guard: an old numbers.json that migrates still takes back the numbers of
// the files that builds before #552 moved aside.
func TestRecoverStillTakesBackBadFiles(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, `{"next_session":2,"sessions":{"a":1}}`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "numbers.json.bad-20261126T213030"), []byte(`{"next_session":159,"sessions":{"s1":158}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n := openNumbers(t, dir)
	if got := n.Session("s1"); got != 158 {
		t.Fatalf("s1 = %d, want 158 from the moved file", got)
	}
	if got := n.Session("a"); got != 1 {
		t.Fatalf("a = %d, want 1", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "numbers.json.recovered-20261126T213030")); err != nil {
		t.Fatalf("the moved file was not taken back: %v", err)
	}
}

// A moved-aside file numbered from 1 again, so its numbers collide with the
// ones numbers.json gave since. A number taken back for a second session
// opened the wrong session from the phone.
func TestRecoverNeverGivesOneNumberToTwoSessions(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, `{"next_session":2,"sessions":{"a":1},"next_account":2,"accounts":{"x\u0000":1}}`); err != nil {
		t.Fatal(err)
	}
	moved := `{"next_session":159,"sessions":{"b":1,"c":158},"next_account":2,"accounts":{"y\u0000":1}}`
	if err := os.WriteFile(filepath.Join(dir, "numbers.json.bad-20261126T213030"), []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	n := openNumbers(t, dir)
	if id, _ := n.SessionOf(1); id != "a" {
		t.Fatalf("number 1 opens %q, want a", id)
	}
	if got := n.Session("c"); got != 158 {
		t.Fatalf("c = %d, want 158 from the moved file", got)
	}
	if got := n.Session("b"); got == 1 || got == 158 {
		t.Fatalf("b = %d, a number another session holds", got)
	}
	if got := n.Account("y", ""); got == 1 {
		t.Fatalf("account y = 1, the number account x holds")
	}
}

// A file that already gives one number to several sessions gives it to none:
// the phone cannot know which one the number meant.
func TestASharedNumberOpensNoSession(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, `{"next_session":6,"sessions":{"a":4,"b":4,"c":5}}`); err != nil {
		t.Fatal(err)
	}
	n := openNumbers(t, dir)
	if id, ok := n.SessionOf(4); ok {
		t.Fatalf("number 4 opens %q, want no session", id)
	}
	if got := n.Session("c"); got != 5 {
		t.Fatalf("c = %d, want 5", got)
	}
	if got := n.Session("a"); got < 6 {
		t.Fatalf("a = %d, want a new number", got)
	}
}
