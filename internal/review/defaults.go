package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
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

// defaultsFile holds the record of a repository: "%" is escaped in every
// store's name, so no branch's store is called this.
const defaultsFile = "remotes%.json"

// RecordDefaults keeps each remote's default, by url, for repo under root,
// for a remote that has no record yet: a record is never overwritten, as a
// later launch reads a checkout the agent may have moved.
func RecordDefaults(root, repo string, d map[string]RemoteDefault) error {
	if len(d) == 0 {
		return nil
	}
	dir, err := repoDir(root, repo)
	if err != nil {
		return err
	}
	f, err := filelock.Lock(filepath.Join(dir, ".lock"))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	kept, err := readDefaults(dir)
	if err != nil {
		return err
	}
	for url, rd := range d {
		if _, ok := kept[url]; ok || url == "" || rd.Branch == "" || rd.SHA == "" {
			continue
		}
		rd.At = time.Now().UTC()
		kept[url] = rd
	}
	b, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, defaultsFile))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

// Defaults is what RecordDefaults kept for repo, by remote url.
func Defaults(root, repo string) (map[string]RemoteDefault, error) {
	dir, err := repoDir(root, repo)
	if err != nil {
		return nil, err
	}
	return readDefaults(dir)
}

func repoDir(root, repo string) (string, error) {
	r, err := storeName(repo)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, r)
	return dir, os.MkdirAll(dir, 0o700)
}

func readDefaults(dir string) (map[string]RemoteDefault, error) {
	kept := map[string]RemoteDefault{}
	b, err := os.ReadFile(filepath.Join(dir, defaultsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return kept, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &kept); err != nil {
		return nil, fmt.Errorf("review: %s does not parse: %w", defaultsFile, err)
	}
	return kept, nil
}

// startedFile marks a repository the review has watched: its branches with
// no record were kept as they were then, and from then on are judged.
const startedFile = "started%.json"

// Started: the review has watched repo under root before.
func Started(root, repo string) bool {
	dir, err := repoDir(root, repo)
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, startedFile))
	return err == nil
}

// MarkStarted keeps that the review watches repo under root from now.
func MarkStarted(root, repo string) error {
	dir, err := repoDir(root, repo)
	if err != nil {
		return err
	}
	b, err := json.Marshal(struct {
		At time.Time `json:"at"`
	}{time.Now().UTC()})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, startedFile), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // our own state dir
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
