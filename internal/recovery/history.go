package recovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/blox-eng/matchblox/internal/procfs"
)

// History is the saved history of the agent's conversation id in its
// config folder: a Claude Code transcript or a Codex rollout that is not
// empty. checked is false for an agent whose history matchblox does not
// read (Cursor): then path says nothing.
func History(agent, configDir, id string) (path string, checked bool) {
	var pattern string
	switch agent {
	case "claude":
		pattern = filepath.Join(configDir, "projects", "*", id+".jsonl")
	case "codex":
		pattern = filepath.Join(configDir, "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl")
	default:
		return "", false
	}
	found, _ := filepath.Glob(pattern)
	for _, p := range found {
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p, true
		}
	}
	return "", true
}

// OpenIn is the pid of a running Claude Code that has the conversation id
// open, as its registry in the config folder says: 0 when none, and for
// other agents, whose lock matchblox does not read. A pid holds it only
// while it runs: a killed agent's registry outlives it, and a zombie does
// not run (see running). A dead pane proves nothing: its agent may run on.
func OpenIn(agent, configDir, id string) int {
	if agent != "claude" {
		return 0
	}
	files, _ := filepath.Glob(filepath.Join(configDir, "sessions", "*.json"))
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil || pid <= 0 {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // the agent's own registry
		if err != nil {
			continue
		}
		var e registryEntry
		if json.Unmarshal(b, &e) != nil || e.SessionID != id {
			continue
		}
		if running(pid) {
			return pid
		}
	}
	return 0
}

// running tells if process pid runs. On Linux, /proc tells a zombie (Z) or
// a dying process (X) apart, which signal 0 still reaches. With no /proc
// (macOS) only signal 0 answers: a zombie there runs until it is reaped.
func running(pid int) bool {
	if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok {
		return p.State != 'Z' && p.State != 'X'
	}
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

// registryEntry is the file Claude Code keeps per process at
// <config dir>/sessions/<pid>.json: only the field recover reads.
type registryEntry struct {
	SessionID string `json:"sessionId"`
}

// RecordedID is the conversation id that the Claude Code of process pid
// recorded last in its registry in the config folder: after /clear it is
// not the id the last sample saw. "" when there is none, or when it is not
// a plain id, because it becomes an argument of claude --resume.
func RecordedID(configDir string, pid int) string {
	if pid <= 0 {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(configDir, "sessions", strconv.Itoa(pid)+".json")) //nolint:gosec // the agent's own registry
	if err != nil {
		return ""
	}
	var e registryEntry
	if json.Unmarshal(b, &e) != nil || !plainID(e.SessionID) {
		return ""
	}
	return e.SessionID
}

func plainID(id string) bool {
	if id == "" || len(id) > 128 || id[0] == '-' {
		return false
	}
	return !strings.ContainsFunc(id, func(r rune) bool {
		return r == '/' || r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r) || r > unicode.MaxASCII
	})
}
