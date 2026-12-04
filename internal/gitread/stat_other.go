//go:build !linux && !darwin

package gitread

import (
	"io/fs"
	"time"
)

// statOf has no inode or change time here: mtime and size decide.
func statOf(fs.FileInfo) (ino uint64, ctime time.Time, ok bool) { return 0, time.Time{}, false }
