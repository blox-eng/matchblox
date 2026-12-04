package gitread

import (
	"errors"
	"io"
	"os"
	"time"
)

// Limits of one read: no file of the repository is taken whole past
// them, so a checkout an agent writes cannot fill the service's memory or
// hold its reads.
const (
	// maxBlob is the largest blob or working-tree file a diff reads: a
	// larger one is binary, too large to show, as git takes a big file.
	// A larger object also streams from disk when it is checked.
	maxBlob = 32 << 20
	// maxRead is the most a command reads of blobs and files in all.
	maxRead = 256 << 20
	// maxFile is the largest file of the git folder or an ignore list
	// read: a config, a ref log, a HEAD.
	maxFile = 8 << 20
	// diffTime bounds one line diff when the context sets no deadline:
	// past it, the diff is coarser, never wrong.
	diffTime = 5 * time.Second
)

var (
	// errUnread is a file not read: too large, or no regular file.
	errUnread  = errors.New("gitread: a file too large to show, or no regular file")
	errTooMuch = errors.New("gitread: refused: the command would read too much")
)

// upTo reads the regular file f an open gives, at most limit bytes. It is
// opened without blocking, so a FIFO put there returns at once; a FIFO, a
// device or a larger file is errUnread.
func upTo(limit int64) func(f *os.File, err error) ([]byte, error) {
	return func(f *os.File, err error) ([]byte, error) { return readRegular(f, err, limit) }
}

func readRegular(f *os.File, err error, limit int64) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return nil, errUnread
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errUnread
	}
	return b, err
}

// readSmall reads the file at path as readRegular does, up to maxFile.
func readSmall(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|nonBlock, 0) //nolint:gosec // a file of the repository read
	return readRegular(f, err, maxFile)
}

// regularOrNone tells that each of paths is a regular file or absent: go-git
// opens them with no care for a FIFO, which would block.
func regularOrNone(paths ...string) bool {
	for _, p := range paths {
		fi, err := os.Lstat(p)
		if err == nil && !fi.Mode().IsRegular() {
			return false
		}
	}
	return true
}
