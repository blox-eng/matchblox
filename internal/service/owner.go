package service

import (
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/gitremote"
)

// ownerFor is how long a folder's GitHub owner is kept before it is read
// again.
const ownerFor = time.Minute

// repoOwners are the GitHub owners last read, by folder.
type repoOwners struct {
	mu   sync.Mutex
	read map[string]ownerRead
}

type ownerRead struct {
	owner string
	at    time.Time
}

// repoOwner is the GitHub owner of the repository that cwd is in, by its
// remote origin: "" when it has none, or it cannot be read. It runs git, so
// callers must not hold mu.
func (s *Service) repoOwner(cwd string) string {
	if cwd == "" {
		return ""
	}
	now := s.now()
	s.owners.mu.Lock()
	r, ok := s.owners.read[cwd]
	s.owners.mu.Unlock()
	if ok && now.Sub(r.at) < ownerFor {
		return r.owner
	}
	url, err := s.readGit(cwd, "remote", "get-url", "origin")
	if err != nil {
		return "" // not kept: the next ask reads again
	}
	owner := githubOwner(url)
	s.owners.mu.Lock()
	defer s.owners.mu.Unlock()
	if s.owners.read == nil {
		s.owners.read = map[string]ownerRead{}
	}
	for dir, old := range s.owners.read {
		if now.Sub(old.at) >= ownerFor {
			delete(s.owners.read, dir)
		}
	}
	s.owners.read[cwd] = ownerRead{owner, now}
	return owner
}

// githubOwner is the owner that a remote on github.com names, in lower case
// as GitHub compares it: "" for any other remote. Only https and ssh URLs
// count: a bare "o/r" is a folder, and gh: a host of the person's own.
func githubOwner(url string) string {
	if strings.HasPrefix(strings.TrimSpace(url), "gh:") || !gitremote.Explicit(url) {
		return ""
	}
	r, ok := gitremote.Parse(url, "https")
	if !ok || !strings.EqualFold(r.Host, "github.com") || r.Port != "" || strings.Contains(r.Owner, "/") {
		return ""
	}
	return strings.ToLower(r.Owner)
}
