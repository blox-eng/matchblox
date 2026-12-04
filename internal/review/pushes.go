package review

import (
	"context"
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
// the hook's own process line, the checkout it pushed from, and the branch
// and head it sent. The service gives the review to the sampled pane whose
// process is in that line: never to what the agent's environment says.
type Push struct {
	Procs  []int     `json:"procs,omitempty"` // the hook's pid, its parent's, and so on up to init
	NS     string    `json:"ns,omitempty"`    // the pid namespace Procs are in: "" where none is known
	Dir    string    `json:"dir"`
	Branch string    `json:"branch"`
	Head   string    `json:"head,omitempty"`
	At     time.Time `json:"at"`
}

// Pusher is this process as a push's pusher: its process line, in its pid
// namespace.
func Pusher() Push { return Push{Procs: Ancestry(), NS: PidNamespace()} }

// maxPushesPerBranch is how many heads pushed from one checkout and
// branch are kept.
const maxPushesPerBranch = 4

// pushesFile holds this host's pushes, at the reviews root: "%" is escaped
// in every repository's folder name, so none is called this.
const pushesFile = "pushes%.json"

// RecordPush keeps p as the last push of its head from its checkout and
// branch, with the newest few other heads of that checkout and branch.
func RecordPush(ctx context.Context, root string, p Push) error {
	return editPushes(ctx, root, func(ps []Push) []Push {
		ps = append(slices.DeleteFunc(ps, func(o Push) bool { return o.Dir == p.Dir && o.Branch == p.Branch && o.Head == p.Head }), p)
		n := 0
		for i := len(ps) - 1; i >= 0; i-- {
			if o := ps[i]; o.Dir == p.Dir && o.Branch == p.Branch {
				if n++; n > maxPushesPerBranch {
					ps = slices.Delete(ps, i, i+1)
				}
			}
		}
		return ps
	})
}

// ForgetPushes drops the pushes forget names.
func ForgetPushes(ctx context.Context, root string, forget func(Push) bool) error {
	return editPushes(ctx, root, func(ps []Push) []Push { return slices.DeleteFunc(ps, forget) })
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
		return nil, &badPushes{err}
	}
	return ps, nil
}

// badPushes: the pushes file does not parse. The next record moves it
// aside to pushes%.json.bad.
type badPushes struct{ err error }

func (e *badPushes) Error() string {
	return fmt.Sprintf("review: %s does not parse, and the next push moves it to %s.bad: %v", pushesFile, pushesFile, e.err)
}

func (e *badPushes) Unwrap() error { return e.err }

// lockPushes takes the pushes lock, trying again until ctx is done.
func lockPushes(ctx context.Context, root string) (*os.File, error) {
	for {
		f, err := filelock.TryLock(filepath.Join(root, ".pushes.lock"))
		if !errors.Is(err, filelock.ErrLocked) {
			return f, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("review: the pushes are locked: %w", ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func editPushes(ctx context.Context, root string, edit func([]Push) []Push) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	f, err := lockPushes(ctx, root)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	ps, err := Pushes(root)
	var bad *badPushes
	if errors.As(err, &bad) { // keep it aside and start again: a bad file must not stop every record
		if err := os.Rename(filepath.Join(root, pushesFile), filepath.Join(root, pushesFile+".bad")); err != nil {
			return err
		}
		ps, err = nil, nil
	}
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
