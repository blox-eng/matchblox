package gitread_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// TestRefuse: a repository the reader cannot read whole is refused before
// any read, and the refusal quotes nothing from its config.
func TestRefuse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config [][2]string
		init   []string
	}{
		{name: "partial clone", config: [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "secret-remote"}}},
		{name: "promisor remote", config: [][2]string{{"remote.secret-remote.url", "/nowhere"}, {"remote.secret-remote.promisor", "true"}}},
		{name: "unknown extension", config: [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.secretThing", "secret-value"}}},
		{name: "format version 2", config: [][2]string{{"core.repositoryformatversion", "2"}}},
		{name: "sha256", init: []string{"--object-format=sha256"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			dir := filepath.Join(t.TempDir(), "desk")
			f.git(filepath.Dir(dir), append([]string{"init", "-q", "-b", "main"}, append(tc.init, dir)...)...)
			write(t, filepath.Join(dir, "a.txt"), "one\n")
			f.commit(dir, "first")
			for _, kv := range tc.config {
				f.git(dir, "config", kv[0], kv[1])
			}
			for _, args := range [][]string{{"rev-parse", "--show-toplevel"}, {"status", "--porcelain=v1", "-z"}, {"log", "-5", "--oneline"}} {
				out, err := gitread.Run(context.Background(), dir, args...)
				if err == nil || !strings.Contains(err.Error(), "gitread: refused") {
					t.Fatalf("gitread %s = %q, %v; want a refusal", strings.Join(args, " "), out, err)
				}
				if strings.Contains(err.Error(), "secret") {
					t.Errorf("the refusal quotes the config: %v", err)
				}
			}
		})
	}
}

func TestUnsupported(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	for _, args := range [][]string{
		{"fetch", "origin"},
		{"push"},
		{"-c", "core.fsmonitor=/bin/true", "status"},
		{"-c", "diff.x.textconv=cat", "diff"},
		{"-C", "/", "status"},
		{"log", "--show-signature"},
		{"diff", "--ext-diff"},
		{"diff", "--textconv"},
		{"status", "--ignored"},
	} {
		if out, err := gitread.Run(context.Background(), dir, args...); err == nil || !strings.Contains(err.Error(), "gitread: unsupported") {
			t.Errorf("gitread %s = %q, %v; want unsupported", strings.Join(args, " "), out, err)
		}
	}
}

// TestRunReturnsWhenTheContextEnds: a read that blocks, as on a dead
// network mount, gives way when the context ends, as a killed git does.
func TestRunReturnsWhenTheContextEnds(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	head := filepath.Join(dir, ".git", "HEAD")
	if err := os.Remove(head); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(head, 0o600); err != nil {
		t.Skip("no fifo here:", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := gitread.Run(ctx, dir, "rev-parse", "--show-toplevel")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Run = %v, want the context's end", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run still blocks after its context ended")
	}
	// the blocked read ends when the fifo is opened for writing
	if w, err := os.OpenFile(head, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		_ = w.Close()
	}
}
