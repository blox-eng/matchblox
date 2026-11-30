package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/blox-eng/matchblox/internal/state"
)

// loadUsed reads the record of where sessions started, so the first
// snapshot carries it. It needs no scan consent: it is matchblox's own use.
func (s *Service) loadUsed() {
	var u state.Used
	if s.UsedPath != "" {
		u, _ = s.readUsed()
	}
	s.mu.Lock()
	s.used = u
	s.usedGen++
	s.mu.Unlock()
	s.broadcast()
}

// readUsed reads UsedPath, missing as empty. One that does not read stays
// where it is and is named on the doc; it tells if the file read.
func (s *Service) readUsed() (state.Used, bool) {
	u, err := state.ReadUsed(s.UsedPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.StoreOff("used", err)
		return state.Used{}, false
	}
	s.StoreOff("used", nil)
	return u, true
}

// addUsed records that sessions started in paths, now. While used.json is
// off, the file is read first: one repaired since is taken, not written over.
func (s *Service) addUsed(paths ...string) {
	s.usedMu.Lock()
	var file state.Used
	repaired := false
	if s.UsedPath != "" && s.storeIsOff("used") {
		file, repaired = s.readUsed()
	}
	s.mu.Lock()
	if repaired {
		s.used = file
	}
	u := s.used.Add(s.now(), paths...)
	s.used = u
	s.usedGen++
	s.mu.Unlock()
	if s.UsedPath != "" {
		// A write that fails goes to the service's log: the list only ranks.
		if err := state.WriteUsed(s.UsedPath, u); err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: used.json:", err)
			s.StoreOff("used", err)
		}
	}
	s.usedMu.Unlock()
	s.broadcast()
}
