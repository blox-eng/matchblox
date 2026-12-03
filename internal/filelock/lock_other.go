//go:build !unix

// Package filelock takes exclusive file locks where flock exists.
package filelock

import (
	"errors"
	"os"
)

// ErrLocked means another holder has the lock.
var ErrLocked = errors.New("filelock: held by another")

// TryLock locks nothing where flock does not exist.
func TryLock(string) (*os.File, error) { return nil, nil }

// Lock locks nothing where flock does not exist.
func Lock(string) (*os.File, error) { return nil, nil }
