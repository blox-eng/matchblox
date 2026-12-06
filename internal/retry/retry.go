// Package retry keeps the one call of each pane that auto mode blocked and
// matchblox let the agent retry (#609). The service records it; the
// PreToolUse hook takes it, once, to make that call ask the builder. Each
// pane has its own small file in the state folder, beside driven.json, so
// the hook reads it within its budget and two hooks never take one record.
package retry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// MaxOpen is how long a record waits for its retry: one nobody takes is
// gone after it.
const MaxOpen = 5 * time.Minute

// Record is a blocked call of one pane: its session, the hash of its tool
// and input (hooks.Event.InputHash), and when it was blocked. It holds no
// part of the input.
type Record struct {
	Session string    `json:"session"`
	Hash    string    `json:"hash"`
	At      time.Time `json:"at"`
}

// path is the record file of the pane on the tmux server at socket.
func path(dir, socket, pane string) string {
	sum := sha256.Sum256([]byte(socket + "\x00" + pane))
	return filepath.Join(dir, "retry-"+hex.EncodeToString(sum[:8])+".json")
}

// Open records the pane's blocked call, in place of any record it had.
func Open(dir, socket, pane, session, hash string, at time.Time) error {
	b, err := json.Marshal(Record{Session: session, Hash: hash, At: at})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".retry-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path(dir, socket, pane))
}

func read(dir, socket, pane string, now time.Time) (Record, bool) {
	b, err := os.ReadFile(path(dir, socket, pane))
	if err != nil {
		return Record{}, false
	}
	var r Record
	if json.Unmarshal(b, &r) != nil || r.Hash == "" || now.Sub(r.At) > MaxOpen {
		return Record{}, false
	}
	return r, true
}

// Has tells if the pane has a record that waits for its retry.
func Has(dir, socket, pane string, now time.Time) bool {
	_, ok := read(dir, socket, pane, now)
	return ok
}

// Take tells if the call with hash is the pane's recorded call, and then
// drops the record: true once. Two hooks take it in turn under one lock, and
// the second finds it gone: a remove alone is no claim, as two removes of one
// path both succeeded on macOS.
func Take(dir, socket, pane, hash string, now time.Time) bool {
	if !matches(dir, socket, pane, hash, now) {
		return false
	}
	lock, err := filelock.Lock(filepath.Join(dir, "retry.lock"))
	if err != nil {
		return false
	}
	if lock != nil {
		defer func() { _ = lock.Close() }() // closing drops the lock
	}
	return matches(dir, socket, pane, hash, now) && remove(path(dir, socket, pane)) == nil
}

// remove is os.Remove; a test makes it succeed twice, as on macOS.
var remove = os.Remove

func matches(dir, socket, pane, hash string, now time.Time) bool {
	r, ok := read(dir, socket, pane, now)
	return ok && hash != "" && r.Hash == hash
}

// Close drops the pane's record; a missing one is no error.
func Close(dir, socket, pane string) error {
	if err := os.Remove(path(dir, socket, pane)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
