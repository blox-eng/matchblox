package accounts

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// signInFiles are the files that hold an account's sign-in, per agent.
var signInFiles = map[string][]string{
	"claude": {".credentials.json"},
	"codex":  {"auth.json"},
}

// KeychainItem is the item macOS keeps the sign-in of a Claude Code folder
// in.
func KeychainItem(folder string) string {
	return fmt.Sprintf("Claude Code-credentials-%x", sha256.Sum256([]byte(folder)))[:len("Claude Code-credentials-")+8]
}

// Remove takes the account name of agent away: its sign-in file is deleted, and
// the rest of the folder moves to ~/.matchblox/removed, where its
// conversations stay. It returns the folder's new place.
func Remove(home, agent, name string, now time.Time) (string, error) {
	agent = canon(agent)
	files, ok := signInFiles[agent]
	if !ok {
		return "", fmt.Errorf("matchblox removes no %s account", agent)
	}
	if name == "" || name == "default" || !nameRE.MatchString(name) {
		return "", fmt.Errorf("%q is no account to remove", name)
	}
	folder := Folder(home, agent, name)
	fi, err := os.Lstat(folder)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is a link, not an account folder: delete the link yourself", folder)
	}
	aside := filepath.Join(home, ".matchblox", "removed", agent)
	if err := os.MkdirAll(aside, 0o700); err != nil {
		return "", err
	}
	to, err := freeName(filepath.Join(aside, name), now)
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if err := os.Remove(filepath.Join(folder, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return to, os.Rename(folder, to)
}

// freeName is path when nothing is there, else path with the date behind
// it, and a number when that is taken too.
func freeName(path string, now time.Time) (string, error) {
	try := path
	for n := 1; n < 100; n++ {
		if _, err := os.Lstat(try); errors.Is(err, fs.ErrNotExist) {
			return try, nil
		} else if err != nil {
			return "", err
		}
		try = path + now.Format(".20060102-150405")
		if n > 1 {
			try += fmt.Sprintf(".%d", n)
		}
	}
	return "", fmt.Errorf("no free name for %s", path)
}
