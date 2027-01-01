package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/accounts"
)

// leftOver starts a process that names folder as Claude Code's config
// folder, as a dev server that an agent started and left does. end ends it.
func leftOver(t *testing.T, folder string, argv ...string) (pid int, end func()) {
	t.Helper()
	return holder(t, "CLAUDE_CONFIG_DIR="+folder, argv...)
}

// holder starts a process with env, which names an account folder. end ends
// it.
func holder(t *testing.T, env string, argv ...string) (pid int, end func()) {
	t.Helper()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), env)
	in, err := cmd.StdinPipe() // held open: a process that reads it stays
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	end = func() {
		if !ended {
			ended = true
			_ = in.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}
	t.Cleanup(end)
	return cmd.Process.Pid, end
}

// A process an agent started and left holds its account, and is no session
// whose end the person could wait for: the row names it.
func TestAHelperThatHoldsAnAccountIsNamed(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "work")
	pid, end := leftOver(t, folder, "sleep", "60")
	sampleOn(s, true)
	if accounts.Joined(home, "claude", folder) {
		t.Fatal("joined under a process that names the folder")
	}
	want := fmt.Sprintf("work joins the shared history when pid %d (sleep) ends. An agent left it running.", pid)
	if got := noteOf(t, s, "work"); got != want {
		t.Errorf("note = %q, want %q", got, want)
	}

	pids, ends := []int{pid}, []func(){end}
	for range 3 {
		p, e := leftOver(t, folder, "sleep", "60")
		pids, ends = append(pids, p), append(ends, e)
	}
	later(s)
	sampleOn(s, false)
	want = fmt.Sprintf("work joins the shared history when pid %d (sleep) and 3 more end. An agent left them running.", slices.Min(pids))
	if got := noteOf(t, s, "work"); got != want {
		t.Errorf("with four: note = %q, want %q", got, want)
	}

	for _, e := range ends {
		e()
	}
	later(s)
	sampleOn(s, false)
	if !accounts.Joined(home, "claude", folder) {
		t.Error("not joined after they ended")
	}
	if note := noteOf(t, s, "work"); note != "" {
		t.Errorf("a joined account still says %q", note)
	}
}

// A Codex with no terminal, such as a `codex exec` of a script, is no
// session of a sample and no process an agent left: its row names it, and
// does not tell the person that it will not end by itself. Neither does
// the row of a Codex that runs beside a process it started.
func TestACodexWithNoSessionIsNotCalledLeft(t *testing.T) {
	s, _, home := accountTest(t)
	folder := accounts.Folder(home, "codex", "work")
	writeTest(t, filepath.Join(folder, "sessions", "2026", "r.jsonl"), "one\n")
	codex := filepath.Join(t.TempDir(), "codex")
	writeTest(t, codex, "#!/bin/sh\nread line\n")
	if err := os.Chmod(codex, 0o700); err != nil {
		t.Fatal(err)
	}
	note := func() string {
		t.Helper()
		for _, l := range s.State().Logins {
			if l.Agent == "codex" && l.Name == "work" {
				return l.Note
			}
		}
		t.Fatal("no row of work")
		return ""
	}
	pid, end := holder(t, "CODEX_HOME="+folder, codex)
	sampleOn(s, true)
	if accounts.Joined(home, "codex", folder) {
		t.Fatal("joined under a Codex that runs on the folder")
	}
	if got := note(); !strings.Contains(got, fmt.Sprintf("pid %d (codex)", pid)) || strings.Contains(got, "An agent left") {
		t.Errorf("note = %q", got)
	}
	end()

	helper, _ := holder(t, "CODEX_HOME="+folder, "sleep", "60")
	pid, _ = holder(t, "CODEX_HOME="+folder, codex)
	later(s)
	sampleOn(s, false)
	if got := note(); !strings.Contains(got, fmt.Sprintf("pid %d (", min(helper, pid))) || strings.Contains(got, "An agent left") {
		t.Errorf("beside a process it started: note = %q", got)
	}
}

// A process names itself: its name reaches a row and a terminal as plain
// text only.
func TestAHoldersNameStaysPlain(t *testing.T) {
	s, _, home := accountTest(t)
	folder := ownHistory(t, home, "claude", "work")
	script := filepath.Join(t.TempDir(), "ev\x1b[31mil\a")
	writeTest(t, script, "#!/bin/sh\nread line\n")
	if err := os.Chmod(script, 0o700); err != nil {
		t.Fatal(err)
	}
	pid, _ := leftOver(t, folder, script)
	sampleOn(s, true)
	got := noteOf(t, s, "work")
	if want := fmt.Sprintf("work joins the shared history when pid %d (ev[31mil) ends. An agent left it running.", pid); got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "\x1b\a\n\r") {
		t.Errorf("the note carries a control character: %q", got)
	}
}
