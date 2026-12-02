//go:build unix

// Package filelock takes exclusive locks that the kernel drops when the
// process dies, so a crash never leaves a lock behind.
package filelock

import (
	"errors"
	"os"
	"syscall"
)

// ErrLocked means another holder has the lock.
var ErrLocked = errors.New("filelock: held by another")

// TryLock takes the lock at path, or fails at once with ErrLocked.
func TryLock(path string) (*os.File, error) {
	return lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
}

// Lock takes the lock at path, waiting for a holder to let go.
func Lock(path string) (*os.File, error) {
	return lock(path, syscall.LOCK_EX)
}

func lock(path string, how int) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // our own state dir
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil { //nolint:gosec // fd fits int
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = ErrLocked
		}
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}
