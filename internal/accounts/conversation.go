package accounts

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// ErrNoConversation: the account holds nothing of the conversation yet.
var ErrNoConversation = errors.New("no conversation")

var conversationRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// CopyConversation copies the Claude Code conversation id from one config
// folder to another, with the folder beside it, so the agent resumes it
// there, and gives how many bytes of the conversation it copied. An older
// copy at the target that holds something else is kept beside the new one.
func CopyConversation(from, to, id string, now time.Time) (int64, error) {
	if !conversationRE.MatchString(id) {
		return 0, fmt.Errorf("%q is no conversation id", id)
	}
	found, err := filepath.Glob(filepath.Join(from, "projects", "*", id+".jsonl"))
	if err != nil {
		return 0, err
	}
	if len(found) == 0 {
		return 0, ErrNoConversation
	}
	if len(found) > 1 {
		return 0, fmt.Errorf("the conversation is in %d folders of %s", len(found), from)
	}
	b, err := os.ReadFile(found[0])
	if err != nil {
		return 0, err
	}
	if len(b) == 0 {
		return 0, ErrNoConversation
	}
	dir := filepath.Join(to, "projects", filepath.Base(filepath.Dir(found[0])))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	beside := filepath.Join(filepath.Dir(found[0]), id)
	if err := copyBeside(beside, filepath.Join(dir, id)); err != nil {
		return 0, err
	}
	// The conversation goes last: with it there, all of it is there. Its size
	// ends at its last whole line: the old agent may be writing the next one.
	return int64(bytes.LastIndexByte(b, '\n') + 1), putConversation(filepath.Join(dir, id+".jsonl"), b, now)
}

// copyBeside copies the regular files of the folder a conversation keeps
// beside its file, when it has one. It leaves neither folder by a link.
func copyBeside(from, to string) (err error) {
	src, err := os.OpenRoot(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	dst, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dst.Close()) }()
	return fs.WalkDir(src.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return dst.MkdirAll(path, 0o700)
		case !d.Type().IsRegular():
			return nil
		}
		b, err := src.ReadFile(path)
		if err != nil {
			return err
		}
		return dst.WriteFile(path, b, 0o600)
	})
}

// putConversation puts b at path in one step. What is there is kept beside
// it unless b goes on from it.
func putConversation(path string, b []byte, now time.Time) error {
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case bytes.Equal(old, b):
		return nil
	case !bytes.HasPrefix(b, old):
		keep, err := freeName(path+now.Format(".20060102-150405"), now)
		if err != nil {
			return err
		}
		if err := os.WriteFile(keep, old, 0o600); err != nil {
			return err
		}
	}
	done, err := replaceIf(path, old, b)
	if err == nil && !done {
		err = fmt.Errorf("%s changed during the copy: an agent runs on it", path)
	}
	return err
}
