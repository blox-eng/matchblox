package gitread

import (
	"io/fs"
	"syscall"
	"time"
)

func statOf(fi fs.FileInfo) (ino uint64, ctime time.Time, ok bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, time.Time{}, false
	}
	return st.Ino, time.Unix(st.Ctimespec.Unix()), true
}
