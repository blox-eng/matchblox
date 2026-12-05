//go:build !ios

package service

import (
	"math"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/blox-eng/matchblox/internal/procfs"
)

// parentOf is the parent pid of pid: from /proc, else from the system.
func parentOf(pid int) (int, bool) {
	if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok {
		return p.PPID, true
	}
	p, err := sysProcess(pid)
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
	p, err := sysProcess(pid)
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
	p, err := sysProcess(pid)
	if err != nil {
		return "", false
	}
	cwd, err := p.Cwd()
	return cwd, err == nil && cwd != ""
}

// sysProcess is pid as the system knows it. A pid out of int32's range names no process.
func sysProcess(pid int) (*process.Process, error) {
	if pid <= 0 || pid > math.MaxInt32 {
		return nil, process.ErrorProcessNotRunning
	}
	return process.NewProcess(int32(pid))
}
