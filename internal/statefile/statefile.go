// Package statefile reads, migrates and writes one versioned state file.
// A file carries the format it is in and the build that wrote it. A build
// never writes over a file in a newer format or one that does not parse.
package statefile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Build names this build in each file it writes. main sets it.
var Build = "dev"

type Head struct {
	Format    int    `json:"format,omitempty"`
	WrittenBy string `json:"written_by,omitempty"`
}

type File struct {
	Dir, Name, Old string
	Format         int
	// Steps[n] turns a format n body into a format n+1 body.
	Steps map[int]func([]byte) ([]byte, error)

	write func(path string, b []byte) error
}

type NewerError struct {
	File          string
	Format, Known int
	By            string
}

func (e *NewerError) Error() string {
	return fmt.Sprintf("%s was written by matchblox %s (format %d, this build knows %d). Install %s again, or run `matchblox update`.",
		e.File, e.By, e.Format, e.Known, e.By)
}

type BrokenError struct{ File string }

func (e *BrokenError) Error() string {
	return e.File + " does not parse. Move it away, and matchblox starts it empty."
}

type GapError struct {
	File   string
	Format int
}

func (e *GapError) Error() string {
	return fmt.Sprintf("%s has format %d, and this build has no step from it", e.File, e.Format)
}

// Read decodes the file into v, migrating an older format first. A missing
// file gives an error that errors.Is matches with fs.ErrNotExist.
func (f File) Read(v any) error {
	src := f.Name
	b, err := os.ReadFile(filepath.Join(f.Dir, f.Name))
	if os.IsNotExist(err) && f.Old != "" {
		src = f.Old
		b, err = os.ReadFile(filepath.Join(f.Dir, f.Old))
	}
	if err != nil {
		return err
	}
	h, err := f.head(src, b)
	if err != nil {
		return err
	}
	if h.Format < f.Format {
		if b, err = f.migrate(src, h.Format, b); err != nil {
			return err
		}
	}
	return json.Unmarshal(b, v)
}

// Peek decodes the file into v as it is, and never writes: for a reader
// beside the writer, where a migration could put back what the writer just
// changed. It fits a file whose older bodies decode as the newest.
func (f File) Peek(v any) error {
	b, err := os.ReadFile(filepath.Join(f.Dir, f.Name))
	if err != nil {
		return err
	}
	if _, err := f.head(f.Name, b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Write stamps v with the format and this build, and writes it atomically.
// It refuses when the file on disk is newer or does not parse.
func (f File) Write(v any) error {
	if b, err := os.ReadFile(filepath.Join(f.Dir, f.Name)); err == nil {
		if _, err := f.head(f.Name, b); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if b, err = f.stamp(b); err != nil {
		return err
	}
	return f.put(f.Name, b)
}

// head reads the format of b: a file with no format, or one whose top level
// is not an object, is format 1.
func (f File) head(name string, b []byte) (Head, error) {
	if !json.Valid(b) {
		return Head{}, &BrokenError{File: name}
	}
	var h Head
	if trimmed := bytes.TrimSpace(b); len(trimmed) > 0 && trimmed[0] == '{' {
		if err := json.Unmarshal(b, &h); err != nil {
			return Head{}, &BrokenError{File: name}
		}
	}
	if h.Format == 0 {
		h.Format = 1
	}
	if h.Format > f.Format {
		return Head{}, &NewerError{File: name, Format: h.Format, Known: f.Format, By: h.WrittenBy}
	}
	return h, nil
}

// migrate keeps a copy of a file under its own name, runs the steps, writes
// the result and reads it back. A file under the old name is its own copy.
func (f File) migrate(src string, from int, b []byte) ([]byte, error) {
	for n := from; n < f.Format; n++ {
		if f.Steps[n] == nil {
			return nil, &GapError{File: src, Format: n}
		}
	}
	if src == f.Name {
		if err := f.put(f.Name+".v"+strconv.Itoa(from), b); err != nil {
			return nil, err
		}
	}
	for n := from; n < f.Format; n++ {
		var err error
		if b, err = f.Steps[n](b); err != nil {
			return nil, fmt.Errorf("%s: format %d to %d: %w", src, n, n+1, err)
		}
	}
	b, err := f.stamp(b)
	if err != nil {
		return nil, err
	}
	if err := f.put(f.Name, b); err != nil {
		return nil, err
	}
	back, err := os.ReadFile(filepath.Join(f.Dir, f.Name))
	if err != nil {
		return nil, err
	}
	if h, err := f.head(f.Name, back); err != nil || h.Format != f.Format {
		return nil, &BrokenError{File: f.Name}
	}
	return back, nil
}

func (f File) stamp(b []byte) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil || top == nil {
		return nil, fmt.Errorf("%s: the body is not a JSON object", f.Name)
	}
	top["format"], _ = json.Marshal(f.Format)
	top["written_by"], _ = json.Marshal(Build)
	return json.Marshal(top)
}

func (f File) put(name string, b []byte) error {
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(f.Dir, name)
	if f.write != nil {
		return f.write(path, b)
	}
	return writeAtomic(path, b)
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil { // a power loss must not leave an empty file
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
