package accounts

import (
	"os"
	"strconv"
	"syscall"

	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/recovery"
)

// namedInEnv are the pids of the running processes of this user, other
// than this one, whose environment sets key to folder.
func namedInEnv(key, folder string) []int {
	es, err := os.ReadDir("/proc")
	if err != nil || key == "" {
		return nil
	}
	var pids []int
	proc := procfs.FS{Root: "/proc"}
	uid, self := os.Getuid(), os.Getpid()
	for _, e := range es {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // it ended since
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != uid {
			continue
		}
		if v, ok := proc.Environ(pid, key); ok && v != "" && SameDir(v, folder) && recovery.Running(pid) {
			pids = append(pids, pid)
		}
	}
	return pids
}
