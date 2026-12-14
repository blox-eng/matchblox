package recovery

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRecordedID: the agent's own registry file for its pid names the
// conversation it has open now. A missing or broken file, an empty id, a
// pid that is no process and an id that is not a plain id give "".
func TestRecordedID(t *testing.T) {
	dir := t.TempDir()
	sessions := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(sessions, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("4242.json", `{"sessionId":"x2"}`)
	write("4243.json", `{"sessionId":`)
	write("4244.json", `{"sessionId":""}`)
	write("0.json", `{"sessionId":"zero"}`)
	write("-1.json", `{"sessionId":"minus"}`)
	hostile := []string{"../x2", "a/b", "x 2", "x\t2", "x\n2", "x\x002", "x\x1b2", "-x2", "--dangerously-skip-permissions", strings.Repeat("a", 129)}
	for i, id := range hostile {
		b, _ := json.Marshal(map[string]string{"sessionId": id})
		write(strconv.Itoa(5000+i)+".json", string(b))
	}
	if got := RecordedID(dir, 4242); got != "x2" {
		t.Fatalf("RecordedID(4242) = %q, want x2", got)
	}
	if got := RecordedID(dir, 4245); got != "" {
		t.Fatalf("a missing file gives %q", got)
	}
	if got := RecordedID(dir, 4243); got != "" {
		t.Fatalf("a broken file gives %q", got)
	}
	if got := RecordedID(dir, 4244); got != "" {
		t.Fatalf("an empty id gives %q", got)
	}
	for _, pid := range []int{0, -1} {
		if got := RecordedID(dir, pid); got != "" {
			t.Fatalf("pid %d reads a file: %q", pid, got)
		}
	}
	for i, id := range hostile {
		if got := RecordedID(dir, 5000+i); got != "" {
			t.Fatalf("id %q gives %q, want it ignored", id, got)
		}
	}
	write("6000.json", `{"sessionId":"`+strings.Repeat("a", 128)+`"}`)
	if got := RecordedID(dir, 6000); len(got) != 128 {
		t.Fatalf("a 128-character id gives %q", got)
	}
}

// TestAClearMovesTheRecordToTheNewID: /clear gives the same pane a new
// conversation id. The record holds the new id only.
func TestAClearMovesTheRecordToTheNewID(t *testing.T) {
	s := open(t, t.TempDir())
	alive := map[string]string{"/tmp/tmux-501/default": "100@1"}
	must(t, update(s, []Entry{live("x1")}, alive, t0))
	must(t, update(s, []Entry{live("x2")}, alive, t0.Add(time.Second)))
	if got := ids(s); got != "x2" {
		t.Fatalf("after /clear the record holds %q, want x2", got)
	}
}

// TestOpenInIgnoresAZombie: the registry of a process that exited but was
// not reaped (a zombie, as tmux can leave a killed agent) names the
// conversation. No running process has it open.
func TestOpenInIgnoresAZombie(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Wait() })
	pid := cmd.Process.Pid
	stat := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		b, err := os.ReadFile(stat)
		if err == nil && strings.Contains(string(b), ") Z ") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("pid %d is no zombie: %s %v", pid, b, err)
		}
	}
	dir := t.TempDir()
	sessions := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessions, strconv.Itoa(pid)+".json"), []byte(`{"sessionId":"x1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := OpenIn("claude", dir, "x1"); got != 0 {
		t.Fatalf("OpenIn = %d, want 0 for the zombie %d", got, pid)
	}
}

// TestOpenInExceptStillSeesALiveHolder: only a pid that does not run is
// forgiven. A live process with the conversation open still holds it,
// also when it is the agent pid of a dead pane (recoverRow asks for it).
func TestOpenInExceptStillSeesALiveHolder(t *testing.T) {
	dir := t.TempDir()
	sessions := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	pid := os.Getpid()
	if err := os.WriteFile(filepath.Join(sessions, strconv.Itoa(pid)+".json"), []byte(`{"sessionId":"x1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := OpenIn("claude", dir, "x1"); got != pid {
		t.Fatalf("OpenIn = %d, want the live holder %d", got, pid)
	}
}
