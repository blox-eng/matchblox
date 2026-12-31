package accounts

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// endedPID is the pid of a process that has ended.
func endedPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// An agent the service does not list as a session still writes its
// conversation by path: its own registry says that it runs.
func TestUnifyRefusesAFolderALiveAgentHolds(t *testing.T) {
	home := t.TempDir()
	fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
	write(t, filepath.Join(f, "history.jsonl"), "typed\n")
	registry := filepath.Join(f, "sessions", strconv.Itoa(os.Getpid())+".json")
	write(t, registry, fmt.Sprintf(`{"pid":%d,"sessionId":"c1","startedAt":%d}`, os.Getpid(), time.Now().UnixMilli()))
	before, homeBefore := snapshot(t, f), snapshot(t, filepath.Join(home, ".claude"))

	err := Unify(home, "claude", f)
	if !errors.Is(err, ErrAgentRuns) {
		t.Fatalf("err = %v, want ErrAgentRuns", err)
	}
	unchanged(t, "the account under a live agent", before, snapshot(t, f))
	unchanged(t, "the home under a live agent", homeBefore, snapshot(t, filepath.Join(home, ".claude")))
	if Joined(home, "claude", f) {
		t.Error("joined under a live agent")
	}

	if err := os.Remove(registry); err != nil {
		t.Fatal(err)
	}
	if err := Unify(home, "claude", f); err != nil || !Joined(home, "claude", f) {
		t.Errorf("with the agent ended: %v, joined %v", err, Joined(home, "claude", f))
	}
}

// A registry file outlives a killed agent, and its pid can be another
// process by now: neither holds the folder.
func TestUnifyTakesAnEndedAgentsFileForNone(t *testing.T) {
	home := t.TempDir()
	fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
	write(t, filepath.Join(f, "sessions", strconv.Itoa(endedPID(t))+".json"), `{"sessionId":"c0","startedAt":1}`)
	write(t, filepath.Join(f, "sessions", "notes.json"), "{}")
	if runtime.GOOS == "linux" { // the start of a process is read from /proc
		long := time.Now().Add(-240 * time.Hour).UnixMilli()
		write(t, filepath.Join(f, "sessions", strconv.Itoa(os.Getpid())+".json"), fmt.Sprintf(`{"sessionId":"c1","startedAt":%d}`, long))
	}
	if err := Unify(home, "claude", f); err != nil || !Joined(home, "claude", f) {
		t.Errorf("err = %v, joined %v", err, Joined(home, "claude", f))
	}
}
