//go:build !ios

package service

import (
	"github.com/shirou/gopsutil/v4/process"

	"github.com/blox-eng/matchblox/internal/procfs"
)

// parentOf is the parent pid of pid: from /proc, else from the system.
func parentOf(pid int) (int, bool) {
	if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok {
		return p.PPID, true
	}
	p, err := process.NewProcess(int32(pid)) //nolint:gosec // a pid fits in int32
	if err != nil {
		return 0, false
	}
	pp, err := p.Ppid()
	if err != nil {
		return 0, false
	}
	return int(pp), true
}

// startOf is when pid started: clock ticks after boot from /proc, else
// the system's create time. A pid another process takes later has another.
func startOf(pid int) (uint64, bool) {
	if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok {
		return p.StartTime, true
	}
	p, err := process.NewProcess(int32(pid)) //nolint:gosec // a pid fits in int32
	if err != nil {
		return 0, false
	}
	ms, err := p.CreateTime()
	if err != nil || ms <= 0 {
		return 0, false
	}
	return uint64(ms), true
}

// cwdOf is the folder pid works in, as the system names it: /proc on
// Linux, proc_pidinfo on macOS.
func cwdOf(pid int) (string, bool) {
	p, err := process.NewProcess(int32(pid)) //nolint:gosec // a pid fits in int32
	if err != nil {
		return "", false
	}
	cwd, err := p.Cwd()
	return cwd, err == nil && cwd != ""
}
