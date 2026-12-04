package review

import (
	"os"

	"github.com/blox-eng/matchblox/internal/procfs"
)

// maxAncestry bounds the walk up a process line.
const maxAncestry = 64

// Ancestry is this process's pid, its parent's, and so on up to init,
// which it leaves out.
func Ancestry() []int {
	fs := procfs.FS{Root: "/proc"}
	var line []int
	for pid := os.Getpid(); pid > 1 && len(line) < maxAncestry; {
		line = append(line, pid)
		p, ok := fs.Proc(pid)
		if !ok {
			break
		}
		pid = p.PPID
	}
	return line
}

// PidNamespace names this process's pid namespace: a sandbox with a
// namespace of its own numbers its processes apart from the host's.
func PidNamespace() string {
	ns, _ := os.Readlink("/proc/self/ns/pid")
	return ns
}
