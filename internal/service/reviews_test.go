package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// fakeMatch is one match's checkout as a scripted git answers it.
type fakeMatch struct {
	head, branch, remote, mergeBase string // remote "": origin has no such branch
	gitDir                          string // a real folder: the scan stats its files
}

// scriptedGit answers the scan's git calls for checkouts by folder and counts
// each command by its name.
type scriptedGit struct {
	mu      sync.Mutex
	matches map[string]*fakeMatch
	calls   map[string]int
}

func newScriptedGit() *scriptedGit {
	return &scriptedGit{matches: map[string]*fakeMatch{}, calls: map[string]int{}}
}

func (g *scriptedGit) set(dir string, change func(*fakeMatch)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := g.matches[dir]
	change(m)
	// as git does: a moved head or remote head writes the HEAD log
	f, err := os.OpenFile(filepath.Join(m.gitDir, "logs", "HEAD"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString(m.head + " " + m.remote + "\n")
		_ = f.Close()
	}
}

// fakeGitDir is a git folder whose HEAD names branch.
func fakeGitDir(tb testing.TB, branch string) string {
	tb.Helper()
	dir := tb.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		tb.Fatal(err)
	}
	for name, text := range map[string]string{"HEAD": "ref: refs/heads/" + branch + "\n", "logs/HEAD": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return dir
}

func (g *scriptedGit) count(cmd string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls[cmd]
}

func (g *scriptedGit) run(_ context.Context, dir string, args ...string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.matches[dir]
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	g.calls[args[0]]++
	last := args[len(args)-1]
	switch args[0] {
	case "rev-parse":
		switch last {
		case "--git-common-dir":
			return []byte(m.gitDir + "\n" + m.gitDir + "\n"), nil
		case "HEAD^{commit}", m.head + "^{commit}":
			return []byte(m.head + "\n"), nil
		case "refs/remotes/origin/" + m.branch + "^{commit}":
			if m.remote != "" {
				return []byte(m.remote + "\n"), nil
			}
		}
		return nil, errors.New("unknown revision")
	case "symbolic-ref":
		if last == "refs/remotes/origin/HEAD" {
			return []byte("origin/main\n"), nil
		}
		return []byte(m.branch + "\n"), nil
	case "remote":
		if last == "-v" {
			return []byte("origin\tgit@example.com:acme/app.git (fetch)\norigin\tgit@example.com:acme/app.git (push)\n"), nil
		}
		return []byte("git@example.com:acme/app.git\n"), nil
	case "reflog", "ls-remote":
		return nil, nil
	case "merge-base":
		return []byte(m.mergeBase + "\n"), nil
	case "rev-list":
		if slices.Contains(args, "--branches") { // the commits the match made
			return []byte(m.head + "\n" + m.remote + "\n"), nil
		}
		return []byte("0\n"), nil
	case "cat-file":
		return nil, nil
	case "for-each-ref":
		refs := m.head + " refs/heads/" + m.branch + " \n0b1c2d3 refs/remotes/origin/HEAD refs/remotes/origin/main\n0b1c2d3 refs/remotes/origin/main \n"
		if m.remote != "" {
			refs += m.remote + " refs/remotes/origin/" + m.branch + " \n"
		}
		return []byte(refs), nil
	case "diff":
		return []byte(fakeDiff), nil
	case "log":
		return []byte("aaa1111\x00one\nbbb2222\x00two\nccc3333\x00three\n"), nil
	}
	return nil, fmt.Errorf("unexpected git %q", args)
}

// fakeDiff changes a CI workflow and three Go files: 212 lines added, 38
// removed. Each line's text says "diff-line-text".
var fakeDiff = fileDiff(".github/workflows/test.yml", 12, 2) +
	fileDiff("internal/x/a.go", 100, 20) +
	fileDiff("internal/x/b.go", 50, 10) +
	fileDiff("internal/x/c.go", 50, 6)

func fileDiff(path string, added, removed int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n", path, path, path, path, removed, added)
	for i := range removed {
		fmt.Fprintf(&b, "-old diff-line-text %d\n", i)
	}
	for i := range added {
		fmt.Fprintf(&b, "+new diff-line-text %d\n", i)
	}
	return b.String()
}

// reviewTest is a service whose sessions are n matches, each on branch
// feature in its own checkout, with a head origin does not have yet.
func reviewTest(tb testing.TB, n int) (*Service, *scriptedGit) {
	tb.Helper()
	s := New(config.Default(), nil, func([]string) gitscan.Report { return gitReport })
	s.StatePath = filepath.Join(tb.TempDir(), "state.json")
	g := newScriptedGit()
	s.ReviewGit = g.run
	var sessions []sample.Session
	for i := range n {
		dir := fmt.Sprintf("/work/m%d", i)
		g.matches[dir] = &fakeMatch{head: "3f9a2c1", branch: "feature", mergeBase: "0b1c2d3", gitDir: fakeGitDir(tb, "feature")}
		sessions = append(sessions, sample.Session{Name: fmt.Sprintf("m%d", i), Pane: fmt.Sprintf("%%%d", i), Cwd: dir})
	}
	s.mu.Lock()
	s.cur.Sessions = sessions
	s.mu.Unlock()
	return s, g
}

func TestScanMarksAWaitingReview(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	want := []review.Summary{{
		Session: "m0", Repo: "acme/app", Branch: "feature", Head: "3f9a2c1",
		Commits: 3, Files: 4, Added: 212, Removed: 38,
		Why:   []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}},
		State: "waits",
	}}
	if got := s.State().Reviews; !reflect.DeepEqual(got, want) {
		t.Fatalf("Reviews = %+v\nwant %+v", got, want)
	}
}

func TestScanDiffsOnlyOnNewHead(t *testing.T) {
	s, g := reviewTest(t, 1)
	s.scanReviews(t.Context())
	s.scanReviews(t.Context())
	if n := g.count("diff"); n != 1 {
		t.Fatalf("git diff ran %d times for one head, want 1", n)
	}
	if n := g.count("rev-parse"); n < 2 {
		t.Fatalf("rev-parse ran %d times in two scans", n)
	}
	g.set("/work/m0", func(m *fakeMatch) { m.head = "4e5f6a7" })
	s.scanReviews(t.Context())
	if n := g.count("diff"); n != 2 {
		t.Fatalf("git diff ran %d times after a new head, want 2", n)
	}
}

func TestPushedWithoutReview(t *testing.T) {
	s, g := reviewTest(t, 1)
	s.scanReviews(t.Context())
	g.set("/work/m0", func(m *fakeMatch) { m.remote = m.head })
	s.scanReviews(t.Context())
	got := s.State().Reviews
	if len(got) != 1 || got[0].State != "pushed-unreviewed" || got[0].Head != "3f9a2c1" {
		t.Fatalf("Reviews = %+v, want one pushed-unreviewed at 3f9a2c1", got)
	}
}

func TestApprovedIsNotListed(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	if len(s.State().Reviews) != 1 {
		t.Fatalf("Reviews = %+v, want one that waits", s.State().Reviews)
	}
	st, err := review.Open(s.reviewsRoot(), "acme/app", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Approve("3f9a2c1", "desk", review.Target{URL: "git@example.com:acme/app.git", Ref: "refs/heads/feature"}); err != nil {
		t.Fatal(err)
	}
	s.scanReviews(t.Context())
	if got := s.State().Reviews; len(got) != 0 {
		t.Fatalf("Reviews = %+v after the approval, want none", got)
	}
}

func TestNoDiffTextInState(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	reviews := s.State().Reviews
	if len(reviews) == 0 {
		t.Fatal("no review listed")
	}
	b, err := json.Marshal(reviews)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "diff-line-text") {
		t.Fatalf("the state holds diff text: %s", b)
	}
}

func BenchmarkScan50(b *testing.B) {
	s, _ := reviewTest(b, 50)
	ctx := context.Background()
	s.scanReviews(ctx)
	for b.Loop() {
		s.scanReviews(ctx)
	}
}

// The scan reads matches four at a time, not one after another.
func TestScanReadsMatchesTogether(t *testing.T) {
	s, g := reviewTest(t, 8)
	var mu sync.Mutex
	now, most := 0, 0
	s.ReviewGit = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		return g.run(ctx, dir, args...)
	}
	s.scanReviews(t.Context())
	if most < 2 || most > 4 {
		t.Fatalf("at most %d matches read at once, want 2 to 4", most)
	}
	if got := len(s.State().Reviews); got != 8 {
		t.Fatalf("%d reviews, want 8", got)
	}
}

// Hostile: a scan cut short by its context publishes nothing: what was
// listed stays listed.
func TestScanCancelledPublishesNothing(t *testing.T) {
	s, _ := reviewTest(t, 1)
	s.scanReviews(t.Context())
	before := s.State().Reviews
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.reviewScan.seen = nil // read again
	s.scanReviews(ctx)
	if got := s.State().Reviews; !reflect.DeepEqual(got, before) {
		t.Fatalf("Reviews = %+v after a cancelled scan, want %+v", got, before)
	}
}
