package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// object is a JSON object whose values stay as they were written.
type object map[string]json.RawMessage

// in is the object under key: empty when there is none.
func (o object) in(key string) (object, error) {
	raw, ok := o[key]
	if !ok || string(raw) == "null" {
		return object{}, nil
	}
	v := object{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func (o object) set(key string, v object) error {
	raw, err := encode(v)
	if err != nil {
		return err
	}
	o[key] = raw
	return nil
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

// readObject is the JSON object of the file at path and its bytes: an empty
// one when there is no file.
func readObject(path string) (object, []byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return object{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	o := object{}
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	if o == nil { // the file holds null
		o = object{}
	}
	return o, b, nil
}

// changeTries is how often changeObject merges again into a file its agent
// wrote meanwhile.
const changeTries = 3

// changeObject gives the JSON object of the file at path to change, and
// replaces the file when change says it did something. An agent that runs
// writes the same file: one that changed since the read is read again.
func changeObject(path string, change func(object) (bool, error)) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // the file a link names, never the link
	}
	for range changeTries {
		o, was, err := readObject(path)
		if err != nil {
			return err
		}
		did, err := change(o)
		if err != nil || !did {
			return err
		}
		b, err := encode(o)
		if err != nil {
			return err
		}
		done, err := replaceIf(path, was, b)
		if err != nil || done {
			return err
		}
	}
	return fmt.Errorf("%s changes all the time: try again when its sessions rest", path)
}

// replaceIf puts b at path (mode 0600) in one step, when the file still
// holds was.
func replaceIf(path string, was, b []byte) (bool, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".matchblox-tmp-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already after the rename
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return false, err
	}
	now, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if !bytes.Equal(now, was) {
		return false, nil
	}
	return true, os.Rename(tmp.Name(), path)
}
