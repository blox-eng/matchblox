package accounts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/recovery"
)

// ErrAgentRuns: an agent runs on the account folder. Nothing moved.
var ErrAgentRuns = errors.New("an agent runs on it")

// configKey is the variable that names an agent's config folder.
var configKey = map[string]string{"claude": "CLAUDE_CONFIG_DIR", "codex": "CODEX_HOME"}

// liveAgent is the pid of a process that can write the history of the
// account folder, 0 for none: a Claude Code that its own registry names,
// or a process whose environment names the folder. It asks the machine,
// not a sample: an agent with no terminal is no session of any sample.
func liveAgent(agent, folder string) int {
	if agent == "claude" {
		if pid := registered(folder); pid != 0 {
			return pid
		}
	}
	return namedInEnv(configKey[agent], folder)
}

// registrySlack is how much earlier than its process an agent may say it
// started: clocks round.
const registrySlack = 30 * time.Second

// registered is the pid of a running Claude Code with a file in
// <folder>/sessions. A killed agent leaves its file, and another process
// can have its pid by now: where the file says when its agent started and
// /proc says when the process did, a process that began later is not it.
func registered(folder string) int {
	files, _ := filepath.Glob(filepath.Join(folder, "sessions", "*.json"))
	proc := procfs.FS{Root: "/proc"}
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
		return pid
	}
	return 0
}
