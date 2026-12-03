package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// Push is one push the pre-push hold judged, whether it waited or went:
// the pane it ran in ("" outside tmux), the checkout it pushed from, and
// the branch and head it sent. The review of that checkout and branch
// belongs to the pane that pushed last.
type Push struct {
	Pane   string    `json:"pane,omitempty"`
	Dir    string    `json:"dir"`
	Branch string    `json:"branch"`
	Head   string    `json:"head,omitempty"`
	At     time.Time `json:"at"`
}

// pushesFile holds this host's pushes, at the reviews root: "%" is escaped
// in every repository's folder name, so none is called this.
const pushesFile = "pushes%.json"

// RecordPush keeps p as the last push from its checkout and branch.
func RecordPush(root string, p Push) error {
	return editPushes(root, func(ps []Push) []Push {
		ps = slices.DeleteFunc(ps, func(o Push) bool { return o.Dir == p.Dir && o.Branch == p.Branch })
		return append(ps, p)
	})
}

// ForgetPushes drops the pushes from the checkouts in dirs.
func ForgetPushes(root string, dirs []string) error {
	if len(dirs) == 0 {
		return nil
	}
	return editPushes(root, func(ps []Push) []Push {
		return slices.DeleteFunc(ps, func(p Push) bool { return slices.Contains(dirs, p.Dir) })
	})
}

// Pushes are the pushes kept under root, oldest first.
func Pushes(root string) ([]Push, error) {
	b, err := os.ReadFile(filepath.Join(root, pushesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []Push
	if err := json.Unmarshal(b, &ps); err != nil {
		return nil, fmt.Errorf("review: %s does not parse: %w", pushesFile, err)
	}
	return ps, nil
}

func editPushes(root string, edit func([]Push) []Push) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	f, err := filelock.Lock(filepath.Join(root, ".pushes.lock"))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	ps, err := Pushes(root)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(edit(ps), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(root, pushesFile))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}
