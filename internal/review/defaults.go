package review

import (
	"os"
	"path/filepath"
	"time"
)

// RemoteDefault is a remote's default branch and its commit as the
// service saw them at a match's first launch, before the agent ran. The
// scan measures the default branch from it, never from tracking refs the
// agent can move.
type RemoteDefault struct {
	Branch string    `json:"branch"`
	SHA    string    `json:"sha"`
	At     time.Time `json:"at"`
}

func repoDir(root, repo string) (string, error) {
	r, err := storeName(repo)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, r)
	return dir, os.MkdirAll(dir, 0o700)
}
