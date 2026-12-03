// Package tmuxtest gives tests tmux servers of their own: a socket name
// no builder uses, and a cleanup that ends the server and removes its
// socket, so no test leaves one behind.
package tmuxtest

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
)

var n atomic.Int64

// Server is the socket name (tmux -L) of a server for this test alone.
// The test starts it; when the test ends it is killed and its socket
// removed. Without tmux the test is skipped.
func Server(t testing.TB) string {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	name := fmt.Sprintf("matchblox-test-%d-%d", os.Getpid(), n.Add(1))
	t.Cleanup(func() {
		if left := controlClients(name, 2*time.Second); left != "" {
			t.Errorf("a control client of %s outlived its test:\n%s", name, left)
		}
		_ = exec.Command("tmux", "-L", name, "kill-server").Run() //nolint:gosec // a test's own socket name
		_ = os.Remove(sample.SocketPath(name))
		if stray := outsideTmuxTmpdir(name); stray != "" {
			_ = exec.Command("tmux", "-S", stray, "kill-server").Run() //nolint:gosec // a test's own socket path
			_ = os.Remove(stray)
			t.Errorf("%s started at %s, outside $TMUX_TMPDIR, so its cleanup could not reach it: keep TMUX_TMPDIR in the env of each tmux the test runs", name, stray)
		}
	})
	return name
}

// outsideTmuxTmpdir is the socket of server in tmux's default folder when
// $TMUX_TMPDIR names another folder and that socket exists. A tmux run with
// an env that dropped $TMUX_TMPDIR starts its server there, where the
// cleanup's tmux -L never looks: each run of the app tests once left 19
// servers alive, and a day of runs left 296.
func outsideTmuxTmpdir(server string) string {
	dir := "/tmp"
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	sock := filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), server)
	if sock == sample.SocketPath(server) {
		return ""
	}
	if _, err := os.Stat(sock); err != nil {
		return ""
	}
	return sock
}

// controlClients gives the tmux -C processes of server still running
// after wait, one per line.
func controlClients(server string, wait time.Duration) string {
	for end := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		out, _ := exec.Command("ps", "-Ao", "pid=,args=").Output()
		var left []string
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line+" ", " -L "+server+" ") && strings.Contains(line, " -C ") {
				left = append(left, strings.TrimSpace(line))
			}
		}
		if len(left) == 0 || time.Now().After(end) {
			return strings.Join(left, "\n")
		}
	}
}

// Control attaches a control-mode client (tmux -C) to target on server for
// the rest of the test, with attach-session's flags (the pane stream's are
// "-f", "ignore-size"), and gives the writer of its commands. It returns
// once tmux has attached it.
func Control(t testing.TB, server, target string, flags ...string) io.Writer {
	t.Helper()
	cmd := exec.Command("tmux", append([]string{"-L", server, "-C", "attach-session", "-t", target}, flags...)...) //nolint:gosec // a test's own socket and target
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	attached := make(chan struct{})
	go func() {
		lines, told := bufio.NewScanner(out), false
		for lines.Scan() {
			if !told && strings.HasPrefix(lines.Text(), "%end ") {
				close(attached)
				told = true
			}
		}
	}()
	select {
	case <-attached:
	case <-time.After(5 * time.Second):
		t.Fatalf("tmux -C attach-session -t %s did not attach", target)
	}
	return in
}

// ControlTerminal attaches a person's control-mode terminal to target on
// server for the rest of the test: tmux -CC on a tty of its own, as
// iTerm2's tmux integration runs it. It returns once tmux lists it, and
// gives its tty.
func ControlTerminal(t testing.TB, server, target string) string {
	t.Helper()
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script is not installed")
	}
	attach := []string{"tmux", "-L", server, "-CC", "attach-session", "-t", target}
	args := []string{"-qc", strings.Join(attach, " "), os.DevNull}
	if runtime.GOOS == "darwin" {
		args = append([]string{"-q", os.DevNull}, attach...)
	}
	cmd := exec.Command("script", args...)     //nolint:gosec // a test's own socket and target
	if _, err := cmd.StdinPipe(); err != nil { // an EOF would end the client
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		out, _ := exec.Command("tmux", "-L", server, "list-clients", "-F", "#{client_control_mode} #{client_tty}").Output() //nolint:gosec // a test's own socket
		for line := range strings.Lines(string(out)) {
			if tty, ok := strings.CutPrefix(strings.TrimSpace(line), "1 "); ok {
				return tty
			}
		}
	}
	t.Fatalf("tmux -CC attach-session -t %s did not attach", target)
	return ""
}
