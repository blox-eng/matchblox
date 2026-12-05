package push

import (
	"crypto/rand"
	"os"
	"path/filepath"
)

// tagKeyFile keeps, in the state dir, the desk's secret that keys the tag
// of a machine with no trusted Host8 (MachineTag).
const tagKeyFile = "tag.key"

// loadTagKey is dir's tag key, made at the first start. A dir that cannot
// keep one gets one for this run: the names reply maps its tags anew.
func loadTagKey(dir string) []byte {
	path := filepath.Join(dir, tagKeyFile)
	if b, err := os.ReadFile(path); dir != "" && err == nil && len(b) == 32 {
		return b
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand never returns an error: it crashes the program instead
	if dir != "" && os.MkdirAll(dir, 0o700) == nil {
		_ = writeTagKey(dir, path, key)
	}
	return key
}

func writeTagKey(dir, path string, key []byte) error {
	f, err := os.CreateTemp(dir, tagKeyFile+".*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(key); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
