package gitread_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// Hostile: a commit adds a 200 MB file of one repeated line, and the
// working tree changes it again. Every read returns, and none takes the
// file into memory: git's own big-file handling shows it as binary.
func TestHostileHugeBlob(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"f": "a\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "f"), strings.Repeat("a\n", 100<<20))
	head := f.commit(dir, "huge")
	write(t, filepath.Join(dir, "f"), strings.Repeat("b\n", 100<<20))

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for _, args := range [][]string{
		{"diff", "-U3", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--end-of-options", base, head},
		{"diff", "--numstat", "-z", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--end-of-options", base},
		{"diff", "--stat"},
		{"status", "--porcelain=v1", "-z", "--no-renames"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		out, err := gitread.Run(ctx, dir, args...)
		cancel()
		if err != nil {
			t.Errorf("%s: %v", strings.Join(args, " "), err)
		}
		if args[0] == "diff" && args[1] == "-U3" && !bytes.Contains(out, []byte("Binary files")) {
			t.Errorf("diff = %.200q, want it shown as binary", out)
		}
	}
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 150<<20 {
		t.Errorf("the reads allocated %d MiB, want under 150", grew>>20)
	}
}

// Hostile: a tracked file is replaced by a FIFO no one writes. Status
// returns at once and says the file changed; nothing reads it.
func TestHostileFIFOInTheWorkingTree(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"f": "a\n", "g": "b\n"})
	if err := os.Remove(filepath.Join(dir, "f")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "f"), 0o644); err != nil {
		t.Skip("no FIFO here:", err)
	}
	for _, args := range [][]string{
		{"status", "--porcelain=v1", "-z", "--no-renames"},
		{"diff", "--stat"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		start := time.Now()
		out, err := gitread.Run(ctx, dir, args...)
		cancel()
		if took := time.Since(start); took > 3*time.Second || err != nil {
			t.Fatalf("%s took %v: %v", args[0], took, err)
		}
		if !bytes.Contains(out, []byte("f")) {
			t.Errorf("%s = %q, want f changed", args[0], out)
		}
	}
}

// Hostile: a new file of the working tree is a FIFO, or a link out of
// the checkout. The --no-index diff of a new file reads neither.
func TestHostileNoIndexStaysInTheCheckout(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "a\n"})
	secret := filepath.Join(t.TempDir(), "secret")
	write(t, secret, "the owner's\n")
	if err := os.Symlink(secret, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(dir, "outdir")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fifo", "outdir/secret", secret} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, err := gitread.Run(ctx, dir, "diff", "--no-index", "-U3", "--no-color", "--", os.DevNull, name)
		cancel()
		if err == nil || bytes.Contains(out, []byte("the owner's")) {
			t.Errorf("%s: %q, %v; want a refusal", name, out, err)
		}
	}
	out, err := gitread.Run(context.Background(), dir, "diff", "--no-index", "-U3", "--no-color", "--", os.DevNull, "out")
	if err != nil || bytes.Contains(out, []byte("the owner's")) {
		t.Errorf("a link: %q, %v; want the link's target name only", out, err)
	}
}

// Run turns a panic of a read into an error.
func TestRunRecoversAPanic(t *testing.T) {
	gitread.PanicForTest(t)
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "a\n"})
	if _, err := gitread.Run(context.Background(), dir, "panic"); err == nil {
		t.Fatal("a panicking read returned no error")
	}
}

// Hostile: a loose ref or a loose object of the git folder is a FIFO no
// one writes. Each read returns at once, and no read is left blocked:
// the goroutines stay as many across 20 runs.
func TestHostileFIFOInTheGitFolder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fifo  func(f *fixture, dir string) string
		reads [][]string
	}{
		{"loose ref", func(_ *fixture, dir string) string {
			return filepath.Join(dir, ".git", "refs", "heads", "trap")
		}, [][]string{{"for-each-ref", "--format=%(refname)"}, {"rev-parse", "--verify", "--quiet", "trap"}}},
		{"loose object", func(f *fixture, dir string) string {
			head := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
			return filepath.Join(dir, ".git", "objects", head[:2], head[2:])
		}, [][]string{{"log", "-1", "--format=%s"}, {"rev-parse", "--verify", "--quiet", "HEAD^{commit}"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			dir := f.repo(map[string]string{"a.txt": "a\n"})
			path := tc.fifo(f, dir)
			_ = os.Remove(path)
			if err := syscall.Mkfifo(path, 0o644); err != nil {
				t.Skip("no FIFO here:", err)
			}
			t.Cleanup(func() { // ends a read the reader left blocked
				for range 50 {
					w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
					if err != nil {
						return
					}
					_ = w.Close()
				}
			})
			before := runtime.NumGoroutine()
			for range 20 {
				for _, args := range tc.reads {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					start := time.Now()
					_, _ = gitread.Run(ctx, dir, args...)
					cancel()
					if took := time.Since(start); took > 500*time.Millisecond {
						t.Fatalf("%v took %v", args, took)
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
			if after := runtime.NumGoroutine(); after > before+2 {
				t.Errorf("goroutines %d before, %d after: a read is left blocked", before, after)
			}
		})
	}
}
