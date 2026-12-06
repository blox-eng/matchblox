// Package testhome keeps a test binary off the builder's own folders and
// tmux server.
package testhome

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// Run runs the tests with HOME at a new empty folder and without the
// agents' config folder variables, so code that falls back to the home
// folder (os.UserHomeDir) or to an agent's default folder writes nothing
// of the builder's: not ~/.matchblox, ~/.claude, ~/.codex or ~/.cursor.
// It also clears $TMUX and $TMUX_PANE and sets $TMUX_TMPDIR to a new empty
// folder, so a tmux that a test runs with no socket reaches no server of the
// builder's. It returns the exit code for os.Exit.
func Run(m *testing.M) int {
	for _, root := range []string{os.TempDir(), "/tmp"} {
		sweep(root, time.Now())
	}
	dir, err := os.MkdirTemp("", "matchblox-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	defer removeAll(dir)
	if err := hold(dir); err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	keepGoCaches()
	if err := os.Setenv("HOME", dir); err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "CURSOR_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		_ = os.Unsetenv(v)
	}
	// A tmux with no socket goes to the server $TMUX names, or else to the
	// default server in $TMUX_TMPDIR: the builder's, with every agent in it
	// (#215). A test and its subprocesses get neither.
	tmuxDir := os.Getenv("TMUX_TMPDIR")
	if tmuxDir == "" {
		tmuxDir = "/tmp"
	}
	BuildersTmux = []string{filepath.Join(tmuxDir, fmt.Sprintf("tmux-%d", os.Getuid()), "default")}
	if sock := socketOf(os.Getenv("TMUX")); sock != "" {
		BuildersTmux = append(BuildersTmux, sock)
	}
	own, err := os.MkdirTemp("/tmp", "mbt") // short, not macOS $TMPDIR: a socket path in it must fit sun_path
	if err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	defer func() { endServers(own); removeAll(own) }()
	if err := hold(own); err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	if err := os.Setenv("TMUX_TMPDIR", own); err != nil {
		fmt.Fprintln(os.Stderr, "testhome:", err)
		return 1
	}
	_ = os.Unsetenv("TMUX")
	_ = os.Unsetenv("TMUX_PANE")
	return m.Run()
}

// BuildersTmux are the sockets of the builder's tmux servers that Run
// keeps the tests off: the default one, and the one $TMUX named. Only a
// test that reads the builder's session names uses them, with tmux -S.
var BuildersTmux []string

// endServers ends each tmux server whose socket is in dir: one that a test
// left. With its socket removed, no tmux could reach it any more.
func endServers(dir string) {
	socks, _ := filepath.Glob(filepath.Join(dir, "tmux-*", "*"))
	for _, sock := range socks {
		_ = exec.Command("tmux", "-S", sock, "kill-server").Run() //nolint:gosec // a socket of this test binary's own folder
	}
}

// socketOf is the socket path in a $TMUX value: socket,pid,session. The
// path itself can hold a comma.
func socketOf(tmux string) string {
	i := strings.LastIndex(tmux, ",")
	if i < 0 {
		return ""
	}
	j := strings.LastIndex(tmux[:i], ",")
	if j < 0 {
		return ""
	}
	return tmux[:j]
}

// runLock is the file in a run's folders that the run holds locked until
// it ends. The kernel drops the lock however the run ends, also in another
// pid namespace, so a free lock means the run is gone.
const runLock = ".run"

// held keeps the run's locks reachable: the finalizer of a lost *os.File
// closes it, and that lets the lock go while the run still runs.
var held []*os.File

// hold locks dir's runLock for the rest of the run. It locks a new file
// and then renames it, so a sweep never finds the runLock unlocked while
// the run starts. The process's end lets the lock go.
func hold(dir string) error {
	f, err := filelock.Lock(filepath.Join(dir, runLock+".new"))
	if err != nil {
		return err
	}
	held = append(held, f)
	return os.Rename(f.Name(), filepath.Join(dir, runLock))
}

// sweep ends what runs that were killed, timed out or panicked left in
// root: they skip their deferred cleanup, so their tmux servers stay on and
// hold a pty each (#587). A folder goes when its run's lock is free. One
// from before the lock goes after a day.
func sweep(root string, now time.Time) {
	for _, prefix := range []string{"mbt", "matchblox-home-"} {
		dirs, _ := filepath.Glob(filepath.Join(root, prefix+"*"))
		for _, dir := range dirs {
			if ended(dir, strings.TrimPrefix(filepath.Base(dir), prefix), now) {
				endServers(dir)
				removeAll(dir)
			}
		}
	}
}

// ended tells if the run that made dir is gone. Only a folder of this user
// whose name is the prefix and MkdirTemp's digits counts.
func ended(dir, digits string, now time.Time) bool {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || !mine(fi) || digits == "" || strings.Trim(digits, "0123456789") != "" {
		return false
	}
	lock := filepath.Join(dir, runLock)
	if _, err := os.Lstat(lock); err != nil {
		return now.Sub(fi.ModTime()) > 24*time.Hour
	}
	f, err := filelock.TryLock(lock)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// mine tells if this user owns fi.
func mine(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// keepGoCaches pins the go tool's caches to the builder's own before HOME
// moves. Under the test HOME, each run that ran go filled a module cache
// and a build cache of its own, and their read-only files kept the HOME
// from being removed.
func keepGoCaches() {
	for _, v := range []string{"GOMODCACHE", "GOCACHE"} {
		if os.Getenv(v) != "" {
			continue
		}
		if out, err := exec.Command("go", "env", v).Output(); err == nil && len(strings.TrimSpace(string(out))) > 0 {
			_ = os.Setenv(v, strings.TrimSpace(string(out)))
		}
	}
}

// removeAll removes dir, also what the go tool made read-only in it.
func removeAll(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700) //nolint:gosec // a test's own folder, to remove it
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}
