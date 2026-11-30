package statefile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Build = "test"
	os.Exit(m.Run())
}

type doc struct {
	A int `json:"a"`
}

type list struct {
	Items []int `json:"items"`
}

func identity(b []byte) ([]byte, error) { return b, nil }

func wrapItems(b []byte) ([]byte, error) {
	var items []int
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	return json.Marshal(list{Items: items})
}

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestNoFormatIsFormat1(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"a":1}`)
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: identity}}
	var v doc
	if err := f.Read(&v); err != nil {
		t.Fatal(err)
	}
	if v.A != 1 {
		t.Errorf("a = %d, want 1", v.A)
	}
	if got := get(t, dir, "x.json.v1"); got != `{"a":1}` {
		t.Errorf("x.json.v1 = %q, want the old bytes", got)
	}
	if got := get(t, dir, "x.json"); !strings.Contains(got, `"format":2,"written_by":"test"`) {
		t.Errorf("x.json = %q, want format 2 written by test", got)
	}
}

func TestAnArrayFileIsFormat1(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `[1,2]`)
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: wrapItems}}
	var v list
	if err := f.Read(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Items) != 2 || v.Items[0] != 1 || v.Items[1] != 2 {
		t.Errorf("items = %v, want [1 2]", v.Items)
	}
	if got := get(t, dir, "x.json.v1"); got != `[1,2]` {
		t.Errorf("x.json.v1 = %q, want the old bytes", got)
	}
}

func TestANewerFormatIsNeverWritten(t *testing.T) {
	dir := t.TempDir()
	body := `{"format":3,"written_by":"0.72.0"}`
	put(t, dir, "x.json", body)
	path := filepath.Join(dir, "x.json")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: identity}}

	var v doc
	err := f.Read(&v)
	var newer *NewerError
	if !errors.As(err, &newer) {
		t.Fatalf("Read = %v, want *NewerError", err)
	}
	want := "x.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`."
	if err.Error() != want {
		t.Errorf("Error() = %q\nwant      %q", err.Error(), want)
	}
	if err := f.Write(doc{A: 5}); err == nil || err.Error() != want {
		t.Errorf("Write = %v, want %q", err, want)
	}

	if got := get(t, dir, "x.json"); got != body {
		t.Errorf("x.json = %q, want it unchanged", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Errorf("mod time = %v, want %v", info.ModTime(), old)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("dir holds %v, want only x.json", got)
	}
}

func TestABrokenFileStays(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{nope`)
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: identity}}
	var v doc
	err := f.Read(&v)
	var broken *BrokenError
	if !errors.As(err, &broken) {
		t.Fatalf("Read = %v, want *BrokenError", err)
	}
	if want := "x.json does not parse. Move it away, and matchblox starts it empty."; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	if got := get(t, dir, "x.json"); got != `{nope` {
		t.Errorf("x.json = %q, want it unchanged", got)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("dir holds %v, want only x.json", got)
	}
}

func TestWriteRefusesABrokenFile(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{nope`)
	f := File{Dir: dir, Name: "x.json", Format: 2}
	var broken *BrokenError
	if err := f.Write(doc{A: 1}); !errors.As(err, &broken) {
		t.Fatalf("Write = %v, want *BrokenError", err)
	}
	if got := get(t, dir, "x.json"); got != `{nope` {
		t.Errorf("x.json = %q, want it unchanged", got)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("dir holds %v, want only x.json", got)
	}
}

func TestAFailedMigrationKeepsTheOldFile(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"a":1}`)
	fail := errors.New("step failed")
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){
		1: func([]byte) ([]byte, error) { return nil, fail },
	}}
	var v doc
	if err := f.Read(&v); !errors.Is(err, fail) {
		t.Fatalf("Read = %v, want the step's error", err)
	}
	if got := get(t, dir, "x.json"); got != `{"a":1}` {
		t.Errorf("x.json = %q, want the old bytes", got)
	}
	if got := get(t, dir, "x.json.v1"); got != `{"a":1}` {
		t.Errorf("x.json.v1 = %q, want the old bytes", got)
	}
}

func TestAMigrationReadsItsFileBack(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"a":1}`)
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: identity}}
	f.write = func(path string, b []byte) error {
		if filepath.Base(path) == "x.json" {
			b = b[:len(b)/2]
		}
		return writeAtomic(path, b)
	}
	var v doc
	var broken *BrokenError
	if err := f.Read(&v); !errors.As(err, &broken) {
		t.Fatalf("Read = %v, want *BrokenError", err)
	}
	if got := get(t, dir, "x.json.v1"); got != `{"a":1}` {
		t.Errorf("x.json.v1 = %q, want the old bytes", got)
	}
}

func TestASecondMigrationOverwritesTheCopy(t *testing.T) {
	dir := t.TempDir()
	f := File{Dir: dir, Name: "x.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: identity}}
	for _, body := range []string{`{"a":1}`, `{"a":2}`} {
		put(t, dir, "x.json", body)
		var v doc
		if err := f.Read(&v); err != nil {
			t.Fatal(err)
		}
	}
	if got := get(t, dir, "x.json.v1"); got != `{"a":2}` {
		t.Errorf("x.json.v1 = %q, want the second old file", got)
	}
}

func TestAMissingStepIsAGap(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"a":1}`)
	f := File{Dir: dir, Name: "x.json", Format: 2}
	var v doc
	err := f.Read(&v)
	var gap *GapError
	if !errors.As(err, &gap) {
		t.Fatalf("Read = %v, want *GapError", err)
	}
	if want := "x.json has format 1, and this build has no step from it"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	if got := get(t, dir, "x.json"); got != `{"a":1}` {
		t.Errorf("x.json = %q, want the old bytes", got)
	}
}

func TestAnOldNameMovesToANewName(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "h.json", `[1,2]`)
	f := File{Dir: dir, Name: "h.v2.json", Old: "h.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: wrapItems}}
	var v list
	if err := f.Read(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Items) != 2 {
		t.Errorf("items = %v, want [1 2]", v.Items)
	}
	if got := get(t, dir, "h.json"); got != `[1,2]` {
		t.Errorf("h.json = %q, want it unchanged", got)
	}
	if got := get(t, dir, "h.v2.json"); !strings.Contains(got, `"format":2`) {
		t.Errorf("h.v2.json = %q, want format 2", got)
	}
	for _, n := range names(t, dir) {
		if strings.Contains(n, ".v1") {
			t.Errorf("dir holds %s, want no copy: the old file is the copy", n)
		}
	}
}

func TestTheNewNameWins(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "h.json", `{nope`)
	put(t, dir, "h.v2.json", `{"format":2,"written_by":"test","items":[7]}`)
	f := File{Dir: dir, Name: "h.v2.json", Old: "h.json", Format: 2, Steps: map[int]func([]byte) ([]byte, error){1: wrapItems}}
	var v list
	if err := f.Read(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Items) != 1 || v.Items[0] != 7 {
		t.Errorf("items = %v, want [7]", v.Items)
	}
}

func TestWriteChecksTheDiskFirst(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"format":2,"written_by":"test","a":1}`)
	f := File{Dir: dir, Name: "x.json", Format: 2}
	var v doc
	if err := f.Read(&v); err != nil {
		t.Fatal(err)
	}
	newer := `{"format":3,"written_by":"0.72.0","a":9}`
	put(t, dir, "x.json", newer)
	var ne *NewerError
	if err := f.Write(doc{A: 2}); !errors.As(err, &ne) {
		t.Fatalf("Write = %v, want *NewerError", err)
	}
	if got := get(t, dir, "x.json"); got != newer {
		t.Errorf("x.json = %q, want the newer bytes", got)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("dir holds %v, want only x.json", got)
	}
}

func TestWriteStampsTheHead(t *testing.T) {
	dir := t.TempDir()
	f := File{Dir: dir, Name: "x.json", Format: 2}
	if err := f.Write(doc{A: 3}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Head
		A int `json:"a"`
	}
	b := get(t, dir, "x.json")
	if err := json.Unmarshal([]byte(b), &got); err != nil {
		t.Fatal(err)
	}
	if got.Format != 2 || got.WrittenBy != "test" || got.A != 3 {
		t.Errorf("x.json = %s, want format 2, written by test, a 3", b)
	}
	info, err := os.Stat(filepath.Join(dir, "x.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("mode = %o, want 600", perm)
	}
}

func TestAMissingFileIsNotExist(t *testing.T) {
	f := File{Dir: t.TempDir(), Name: "x.v2.json", Old: "x.json", Format: 2}
	var v doc
	if err := f.Read(&v); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read = %v, want fs.ErrNotExist", err)
	}
}

func TestPeekNeverWrites(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x.json", `{"a":1}`)
	f := File{Dir: dir, Name: "x.json", Format: 2}
	var v doc
	if err := f.Peek(&v); err != nil || v.A != 1 {
		t.Fatalf("Peek: %+v, %v", v, err)
	}
	if got := names(t, dir); len(got) != 1 || get(t, dir, "x.json") != `{"a":1}` {
		t.Fatalf("Peek wrote: %v", got)
	}
	put(t, dir, "x.json", `{"format":3,"written_by":"0.72.0","a":2}`)
	var newer *NewerError
	if err := f.Peek(&v); !errors.As(err, &newer) {
		t.Fatalf("a newer file: %v", err)
	}
	put(t, dir, "x.json", `{nope`)
	var broken *BrokenError
	if err := f.Peek(&v); !errors.As(err, &broken) {
		t.Fatalf("a broken file: %v", err)
	}
	if err := (File{Dir: dir, Name: "y.json", Format: 2}).Peek(&v); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing file: %v", err)
	}
}
