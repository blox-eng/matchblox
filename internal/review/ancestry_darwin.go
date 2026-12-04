//go:build !ios

package review

import (
	"os"

	"golang.org/x/sys/unix"
)

// maxAncestry bounds the walk up a process line.
const maxAncestry = 64

// Ancestry is this process's pid, its parent's, and so on up to launchd,
// which it leaves out.
func Ancestry() []int {
	var line []int
	for pid := os.Getpid(); pid > 1 && len(line) < maxAncestry; {
		line = append(line, pid)
		k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil {
			break
		}
		pid = int(k.Eproc.Ppid)
	}
	return line
}

// PidNamespace is "": macOS has no pid namespaces.
func PidNamespace() string { return "" }
