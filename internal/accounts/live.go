package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/recovery"
)

// ErrAgentRuns: an agent runs on the account folder. Nothing moved.
var ErrAgentRuns = errors.New("an agent runs on it")

// HeldError is ErrAgentRuns with the processes that hold the folder.
type HeldError struct {
	Folder string
	PID    int    // the first of them
	Comm   string // its short name as the system gives it: the process chose it, so clean it before it is shown
	More   int    // how many others hold it
	// Agent tells that an agent is among them: a Claude Code its own
	// registry names, or a process with the agent's name. False: they only
	// name the folder in their environment, and an agent may have started
	// and left them.
	Agent bool
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("%s (pid %d): %s", e.Folder, e.PID, ErrAgentRuns)
}

func (e *HeldError) Unwrap() error { return ErrAgentRuns }

// configKey is the variable that names an agent's config folder.
var configKey = map[string]string{"claude": "CLAUDE_CONFIG_DIR", "codex": "CODEX_HOME"}

// held is nil when no process can write the history of the account
// folder, else who can: each Claude Code that its own registry names, and
// each process whose environment names the folder. It asks the machine,
// not a sample: an agent with no terminal is no session of any sample.
func held(agent, folder string) *HeldError {
	var pids []int
	if agent == "claude" {
		pids = registered(folder)
	}
	agents := len(pids)
	for _, pid := range namedInEnv(configKey[agent], folder) {
		if !slices.Contains(pids, pid) {
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		return nil
	}
	slices.Sort(pids[agents:])
	comm := func(pid int) string {
		p, _ := procfs.FS{Root: "/proc"}.Proc(pid) // no /proc: no name
		return p.Comm
	}
	// Codex has no registry, and neither has every Claude Code: one that
	// runs by itself is known by its name.
	itself := agents > 0 || slices.ContainsFunc(pids, func(pid int) bool { return comm(pid) == agent })
	return &HeldError{Folder: folder, PID: pids[0], Comm: comm(pids[0]), More: len(pids) - 1, Agent: itself}
}

// registrySlack is how much earlier than its process an agent may say it
// started: clocks round.
const registrySlack = 30 * time.Second

// registered are the pids of the running Claude Codes with a file in
// <folder>/sessions. A killed agent leaves its file, and another process
// can have its pid by now: where the file says when its agent started and
// /proc says when the process did, a process that began later is not it.
func registered(folder string) []int {
	files, _ := filepath.Glob(filepath.Join(folder, "sessions", "*.json"))
	proc := procfs.FS{Root: "/proc"}
	var pids []int
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil || pid <= 0 || !recovery.Running(pid) {
			continue
		}
		var e struct {
			StartedAt int64 `json:"startedAt"` // Unix ms
		}
		if b, err := os.ReadFile(f); err == nil { //nolint:gosec // the agent's own registry
			_ = json.Unmarshal(b, &e) // a file that does not read says no time: the pid alone decides
		}
		p, ok := proc.Proc(pid)
		if up := proc.Uptime(); ok && up != 0 && e.StartedAt != 0 {
			began := time.Now().Add(-time.Duration((up - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
			if time.UnixMilli(e.StartedAt).Before(began.Add(-registrySlack)) {
				continue
			}
		}
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	return pids
}
