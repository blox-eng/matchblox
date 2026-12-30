package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/clone"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/review"
)

// githubWorld is a main world on main whose origin the service takes for
// github.com/acme/app, and whose gh answers answer, counting its asks.
func githubWorld(t *testing.T, answer func(args []string) ([]byte, error)) (*scanWorld, *atomic.Int32) {
	t.Helper()
	w := mainWorld(t)
	var asks atomic.Int32
	w.s.forgeRepo = func(url string) (string, error) {
		if url != w.remote {
			return "", fmt.Errorf("asked of %s", url)
		}
		return "acme/app", nil
	}
	w.s.forgeRun = func(_ context.Context, args ...string) ([]byte, error) {
		asks.Add(1)
		return answer(args)
	}
	w.git(w.repo, "checkout", "-q", "main")
	return w, &asks
}

// A scan world's origin can name GitHub. The scan then asks gh in the
// background, and a real gh wrote its device-id into the test's home while
// the test's cleanup removed it: "directory not empty", now and then in CI.
func TestAScanWorldRunsNoRealGh(t *testing.T) {
	w := mainWorld(t)
	bin := t.TempDir()
	ran := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n: > '"+ran+"'\necho '[]'\n"), 0o700); err != nil { //nolint:gosec // a test's own program
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, when := range []string{"new", "restarted"} {
		head := w.git(w.repo, "rev-parse", "HEAD")
		if _, why := w.s.mergedPR(mustRecords(t, w.s), "https://github.com/alice/desk.git", "main", head); why != forgeChecking {
			t.Fatalf("%s: control: the forge is not asked: %q", when, why)
		}
		w.settle()
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("%s: the scan world ran the gh on PATH", when)
		}
		w.restart()
	}
}

// pulls is gh's answer for commits/<sha>/pulls: one pull request into
// base, merged or not, with that merge commit and head.
func pulls(base, merged, mergeSHA, headSHA string) []byte {
	at := "null"
	if merged != "" {
		at = fmt.Sprintf("%q", merged)
	}
	return fmt.Appendf(nil, `[{"number":7,"state":"closed","merged_at":%s,"merge_commit_sha":%q,"base":{"ref":%q},"head":{"sha":%q,"ref":"fix"}}]`, at, mergeSHA, base, headSHA)
}

// The owner's ruling: a head that reached the default branch through a
// merged pull request was reviewed there. No card, and the next push is
// measured from it, as from a pass. gh is asked once per head.
func TestAMergedPullRequestIsNoCard(t *testing.T) {
	var head string
	w, asks := githubWorld(t, func(args []string) ([]byte, error) {
		if !strings.HasSuffix(args[len(args)-1], "repos/acme/app/commits/"+head+"/pulls") {
			return nil, fmt.Errorf("asked %q", args)
		}
		return pulls("main", "2026-12-04T10:00:00Z", head, strings.Repeat("b", 40)), nil
	})
	head = w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scanSettled(); len(got) != 0 {
		t.Fatalf("Reviews = %+v, want none for a merged pull request", got)
	}
	if !w.passed("refs/heads/main", head) {
		t.Fatal("the merged head is no pass: later pushes are not measured from it")
	}
	w.restart()
	w.s.forgeRepo = func(string) (string, error) { return "acme/app", nil }
	w.s.forgeRun = func(context.Context, ...string) ([]byte, error) { asks.Add(1); return nil, errors.New("asked again") }
	if got := w.scanSettled(); len(got) != 0 || asks.Load() != 1 {
		t.Fatalf("Reviews = %+v after %d asks, want none after one", got, asks.Load())
	}
}

// A head pushed straight to main, with no pull request, is a card.
func TestADirectPushIsACard(t *testing.T) {
	w, _ := githubWorld(t, func([]string) ([]byte, error) { return []byte("[]\n"), nil })
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	if got := w.scanSettled(); !pushedUnreviewed(got, "main", head) || got[0].Note != "" {
		t.Fatalf("Reviews = %+v, want main pushed without review at %s", got, head[:7])
	}
}

// When gh cannot be asked the card shows, and says why: never a silent
// pass.
func TestAForgeThatCannotBeAskedSaysWhy(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		note string
	}{
		{"no gh", exec.ErrNotFound, "gh is not installed"},
		{"signed out", errors.New("To get started with GitHub CLI, please run:  gh auth login"), "gh is not signed in"},
		{"api error", errors.New("HTTP 502"), "gh could not ask GitHub"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := githubWorld(t, func([]string) ([]byte, error) { return nil, c.err })
			head := w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
			if got := w.scanSettled(); !pushedUnreviewed(got, "main", head) || !strings.Contains(got[0].Note, c.note) {
				t.Fatalf("Reviews = %+v, want main's card, its note saying %q", got, c.note)
			}
		})
	}
}

// Hostile: an answer that does not name the head exactly, or that does
// not read, clears no card.
func TestAForgedPullRequestAnswerClearsNothing(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer func(head string) []byte
	}{
		{"not merged", func(h string) []byte { return pulls("main", "", h, h) }},
		{"into another branch", func(h string) []byte { return pulls("release", "2026-12-04T10:00:00Z", h, h) }},
		{"a short sha", func(h string) []byte { return pulls("main", "2026-12-04T10:00:00Z", h[:7], h[:7]) }},
		{"upper case", func(h string) []byte {
			return pulls("main", "2026-12-04T10:00:00Z", strings.ToUpper(h), strings.ToUpper(h))
		}},
		{"another sha", func(string) []byte {
			return pulls("main", "2026-12-04T10:00:00Z", strings.Repeat("c", 40), strings.Repeat("c", 40))
		}},
		{"an object", func(h string) []byte {
			return fmt.Appendf(nil, `{"merged_at":"x","merge_commit_sha":%q,"base":{"ref":"main"}}`, h)
		}},
		{"not json", func(h string) []byte { return []byte("merged " + h) }},
		{"two answers", func(h string) []byte { return append(pulls("main", "x", h, h), pulls("main", "x", h, h)...) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var head string
			w, _ := githubWorld(t, func([]string) ([]byte, error) { return c.answer(head), nil })
			head = w.commit(".github/workflows/x.yml")
			w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
			if got := w.scanSettled(); !pushedUnreviewed(got, "main", head) {
				t.Fatalf("Reviews = %+v, want main's card to stay", got)
			}
		})
	}
}

// Only a github.com remote names a repository gh is asked about, and only
// by owner and name.
func TestGithubRepo(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(cfg, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{sshG: realSSH(t, cfg)}
	for url, want := range map[string]string{
		"https://github.com/acme/app.git":           "acme/app",
		"git@github.com:acme/app.git":               "acme/app",
		"ssh://git@github.com/acme/app":             "acme/app",
		"ssh://git@ssh.github.com:443/acme/app.git": "acme/app",
		"https://GitHub.com/Acme/App/":              "acme/app",
		"ssh://bob@github.com/acme/app":             "",
		"https://github.com.evil.io/a/b.git":        "",
		"https://gitlab.com/acme/app.git":           "",
		"git@github.com:acme/../x.git":              "",
		"https://github.com/acme/app/extra":         "",
		"file:///srv/github.com/acme/app":           "",
		"/srv/acme/app.git":                         "",
	} {
		if got, err := s.githubRepo(url); got != want || (want == "") != (err != nil) {
			t.Errorf("githubRepo(%q) = %q, %v, want %q", url, got, err, want)
		}
	}
}

// gh runs from the service's records folder with only the environment it
// needs: a match's settings in the service's environment reach it not.
func TestGhRunsFromTheRecordsWithAScrubbedEnv(t *testing.T) {
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	if err := os.MkdirAll(s.recordsRoot(), 0o700); err != nil {
		t.Fatal(err)
	}
	bin, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n{ pwd; env; } > '"+seen+"'\necho '[]'\n"), 0o700); err != nil { //nolint:gosec // a test's own program
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_DIR", "/planted")
	t.Setenv("GH_REPO", "evil/repo")
	if _, err := s.gh(t.Context(), "api", "x"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if wd, _ := filepath.EvalSymlinks(s.recordsRoot()); !strings.HasPrefix(got, wd+"\n") && !strings.HasPrefix(got, s.recordsRoot()+"\n") {
		t.Fatalf("gh ran in %q, want the records folder", strings.SplitN(got, "\n", 2)[0])
	}
	if strings.Contains(got, "GIT_DIR") || strings.Contains(got, "GH_REPO") {
		t.Fatalf("gh got the service's other settings:\n%s", got)
	}
}

// A "not merged" answer is not kept for good: the pull request may merge
// later. It is asked again after a minute, then after two, doubling to an
// hour; once it is merged, the card clears.
func TestANotMergedAnswerIsAskedAgainLater(t *testing.T) {
	var head string
	var merged atomic.Bool
	w, asks := githubWorld(t, func([]string) ([]byte, error) {
		if merged.Load() {
			return pulls("main", "2026-12-04T10:00:00Z", head, head), nil
		}
		return pulls("main", "", head, head), nil
	})
	now := time.Now()
	w.s.Now = func() time.Time { return now }
	head = w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	for _, step := range []struct {
		after time.Duration
		asks  int32
	}{{0, 1}, {30 * time.Second, 1}, {31 * time.Second, 2}, {time.Minute, 2}, {time.Minute + time.Second, 3}} {
		now = now.Add(step.after)
		if got := w.scanSettled(); !pushedUnreviewed(got, "main", head) || asks.Load() != step.asks {
			t.Fatalf("+%v: Reviews = %+v after %d asks, want the card after %d", step.after, got, asks.Load(), step.asks)
		}
	}
	if _, known := mustRecords(t, w.s).PR(w.remote, "main", head); known {
		t.Fatal("a not-merged answer is kept in the records")
	}
	merged.Store(true)
	now = now.Add(4*time.Minute + time.Second)
	if got := w.scanSettled(); len(got) != 0 {
		t.Fatalf("Reviews = %+v once the pull request merged, want none", got)
	}
}

// settle waits until no ask of the forge runs.
func (w *scanWorld) settle() {
	w.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for w.s.forge.busy() {
		if time.Now().After(deadline) {
			w.t.Fatal("an ask of the forge never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// gh that answers slowly holds no scan: the card shows at once, saying
// GitHub is being asked, and clears at the scan after the answer.
func TestASlowForgeHoldsNoScan(t *testing.T) {
	release := make(chan struct{})
	var head string
	w, _ := githubWorld(t, func([]string) ([]byte, error) {
		<-release
		return pulls("main", "2026-12-04T10:00:00Z", head, head), nil
	})
	head = w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	start := time.Now()
	got := w.scan()
	if took := time.Since(start); took > 5*time.Second || !pushedUnreviewed(got, "main", head) || !strings.Contains(got[0].Note, "checking GitHub") {
		t.Fatalf("Reviews = %+v after %v, want the card at once, checking GitHub", got, took)
	}
	close(release)
	w.settle()
	if got := w.scan(); len(got) != 0 {
		t.Fatalf("Reviews = %+v after GitHub answered merged, want none", got)
	}
}

// GitHub's rate limit is respected: no ask for a quarter of an hour.
func TestARateLimitedForgeWaits(t *testing.T) {
	w, asks := githubWorld(t, func([]string) ([]byte, error) {
		return nil, errors.New("HTTP 403: API rate limit exceeded for user ID 1")
	})
	now := time.Now()
	w.s.Now = func() time.Time { return now }
	head := w.commit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.scan()
	w.settle()
	got := w.scan()
	if !pushedUnreviewed(got, "main", head) || !strings.Contains(got[0].Note, "rate limit") {
		t.Fatalf("Reviews = %+v, want the card, saying GitHub's rate limit", got)
	}
	now = now.Add(10 * time.Minute)
	w.scan()
	w.settle()
	if asks.Load() != 1 {
		t.Fatalf("asked %d times in 10 minutes of a rate limit, want 1", asks.Load())
	}
	now = now.Add(6 * time.Minute)
	w.scan()
	w.settle()
	if asks.Load() != 2 {
		t.Fatalf("asked %d times after 16 minutes, want 2", asks.Load())
	}
}

// scanSettled scans, lets the asks of the forge it started end, and scans
// again: what the card says once GitHub answered.
func (w *scanWorld) scanSettled() []review.Summary {
	w.t.Helper()
	w.scan()
	w.settle()
	return w.scan()
}

// realSSH runs the real ssh -G with only cfg as its config: neither the
// owner's nor the machine's.
func realSSH(t *testing.T, cfg string) func(context.Context, ...string) ([]byte, error) {
	t.Helper()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, "ssh", append([]string{"-F", cfg}, args...)...).Output()
	}
}

// An ssh host alias of the owner's ssh config that reaches GitHub names
// the repository behind it.
func TestAnSSHAliasOfGitHubNamesItsRepository(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(cfg, []byte("Host gh-work\n  HostName github.com\n  User git\n"+
		"Host gh443\n  HostName ssh.github.com\n  Port 443\n  User git\n"+
		"Host elsewhere\n  HostName git.example.com\n  User git\n"+
		"Host nouser\n  HostName github.com\n  User bob\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{sshG: realSSH(t, cfg)}
	for _, c := range []struct{ url, want, err string }{
		{"git@github.com:Acme/App.git", "acme/app", ""},
		{"gh-work:Acme/App.git", "acme/app", ""},
		{"git@gh-work:acme/app", "acme/app", ""},
		{"ssh://gh-work/acme/app.git", "acme/app", ""},
		{"ssh://git@gh443/acme/app.git", "acme/app", ""},
		{"elsewhere:acme/app.git", "", "elsewhere reaches git@git.example.com:22"},
		{"nouser:acme/app.git", "", "nouser reaches bob@github.com:22"},
		{"nosuchalias:acme/app.git", "", "not on GitHub"},
	} {
		got, err := s.githubRepo(c.url)
		if got != c.want || (err == nil) != (c.want != "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("githubRepo(%q) = %q, %v, want %q (%s)", c.url, got, err, c.want, c.err)
		}
	}
}

// Hostile: a remote whose host, user, port or path would reach ssh as an
// option, or that git reads otherwise than url.Parse, never runs ssh.
func TestAHostileRemoteNeverRunsSSH(t *testing.T) {
	var ran []string
	s := &Service{sshG: func(_ context.Context, args ...string) ([]byte, error) {
		ran = append(ran, strings.Join(args, " "))
		return []byte("hostname github.com\nuser git\nport 22\n"), nil
	}}
	for _, url := range []string{
		"-oProxyCommand=touch$IFS/tmp/x:acme/app",
		"-Fgh-work:acme/app",
		"ssh://-oProxyCommand=x/acme/app",
		"-lgit@gh-work:acme/app",
		"ssh://gh-work:-1/acme/app",
		"ssh://gh-work:22x/acme/app",
		"gh%h:acme/app",
		"gh-work:ac%6De/app",
		"gh-work:acme/app#/../x",
		"gh-work:acme/app?x",
		"gh-work:acme/../x",
		"https://gh-work/acme/app.git",
		"/srv/git/app.git",
	} {
		if got, err := s.githubRepo(url); got != "" || err == nil {
			t.Errorf("githubRepo(%q) = %q, %v, want a refusal", url, got, err)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("ssh ran: %q", ran)
	}
}

// mergedPRSettled asks mergedPR, waits for the forge, and asks again.
func mergedPRSettled(t *testing.T, s *Service, url, head string) (bool, string) {
	t.Helper()
	recs, err := s.reviewRecords()
	if err != nil {
		t.Fatal(err)
	}
	s.mergedPR(recs, url, "main", head)
	for deadline := time.Now().Add(5 * time.Second); s.forge.busy(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the forge never settled")
		}
	}
	return s.mergedPR(recs, url, "main", head)
}

func aliasService(t *testing.T, ssh func(context.Context, ...string) ([]byte, error)) *Service {
	t.Helper()
	s := New(config.Default(), nil, nil)
	s.StatePath = filepath.Join(t.TempDir(), "state.json")
	if err := os.MkdirAll(s.recordsRoot(), 0o700); err != nil {
		t.Fatal(err)
	}
	s.sshG = ssh
	return s
}

// A change merged on GitHub through a remote by an ssh alias is a merged
// pull request, as by github.com itself.
func TestAnAliasRemoteMergedOnGitHubIsMerged(t *testing.T) {
	head := strings.Repeat("c", 40)
	s := aliasService(t, func(context.Context, ...string) ([]byte, error) {
		return []byte("hostname github.com\nuser git\nport 22\n"), nil
	})
	s.forgeRun = func(_ context.Context, args ...string) ([]byte, error) {
		if args[len(args)-1] != "repos/acme/app/commits/"+head+"/pulls" {
			return nil, fmt.Errorf("asked %q", args)
		}
		return pulls("main", "2026-12-06T10:00:00Z", head, strings.Repeat("d", 40)), nil
	}
	if merged, why := mergedPRSettled(t, s, "gh-work:Acme/App.git", head); !merged {
		t.Fatalf("mergedPR = false, %q, want merged", why)
	}
}

// An alias that cannot be read, or that reaches another host, says so on
// its card: never a bare "not on GitHub".
func TestAnAliasThatIsNotGitHubSaysWhy(t *testing.T) {
	head := strings.Repeat("c", 40)
	for _, c := range []struct {
		name string
		ssh  func(context.Context, ...string) ([]byte, error)
		note string
	}{
		{"ssh fails", func(context.Context, ...string) ([]byte, error) { return nil, exec.ErrNotFound }, "the ssh alias gh-work could not be read"},
		{"elsewhere", func(context.Context, ...string) ([]byte, error) {
			return []byte("hostname git.example.com\nuser git\nport 22\n"), nil
		}, "not on GitHub: gh-work reaches git@git.example.com:22"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := aliasService(t, c.ssh)
			s.forgeRun = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("gh asked") }
			if merged, why := mergedPRSettled(t, s, "gh-work:acme/app", head); merged || !strings.Contains(why, c.note) {
				t.Fatalf("mergedPR = %v, %q, want a note saying %q", merged, why, c.note)
			}
		})
	}
}

// A Match exec of the owner's ssh config that outlasts aliasTimeout is
// stopped with ssh: nothing it started keeps running.
func TestASlowAliasLeavesNothingRunning(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	dir := t.TempDir()
	pidFile, cfg := filepath.Join(dir, "pid"), filepath.Join(dir, "config")
	if err := os.WriteFile(cfg, []byte("Match exec \"echo $$ > "+pidFile+"; exec sleep 60\"\n  HostName github.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{sshG: func(ctx context.Context, args ...string) ([]byte, error) {
		return runSSH(ctx, append([]string{"-F", cfg}, args...)...)
	}}
	start := time.Now()
	if _, err := s.githubRepo("gh-work:acme/app"); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("githubRepo = %v, want a read that timed out", err)
	}
	if took := time.Since(start); took > aliasTimeout+3*time.Second {
		t.Fatalf("githubRepo took %v, want about %v", took, aliasTimeout)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	for deadline := time.Now().Add(2 * time.Second); clone.Alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
			t.Fatalf("the Match exec (pid %d) still runs", pid)
		}
	}
}
