package gitread

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

type observePackedRefs struct {
	billy.Filesystem
	opened func()
}

func (fs observePackedRefs) Open(name string) (billy.File, error) {
	f, err := fs.Filesystem.Open(name)
	if err == nil && name == "packed-refs" {
		fs.opened()
	}
	return f, err
}

func TestPackedRefScan(t *testing.T) {
	dir := t.TempDir()
	meta := filepath.Join(dir, ".git")
	if err := os.Mkdir(meta, 0o700); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 40)
	for name, content := range map[string]string{
		"HEAD":        "ref: refs/heads/main\n",
		"packed-refs": hash + " refs/heads/main\n" + hash + " refs/remotes/origin/main\n",
	} {
		if err := os.WriteFile(filepath.Join(meta, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	openRepo := func(t *testing.T, ctx context.Context, opened func()) *repo {
		t.Helper()
		r, err := open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		r.st.Storage = filesystem.NewStorage(observePackedRefs{r.st.Filesystem(), opened}, cache.NewObjectLRUDefault())
		return r
	}

	t.Run("full names scan packed refs once", func(t *testing.T) {
		opens := 0
		r := openRepo(t, t.Context(), func() { opens++ })
		var out bytes.Buffer
		if err := forEachRef(r, &out, []string{"--format=%(objectname) %(refname) %(symref)", "refs/heads/", "refs/remotes/"}); err != nil {
			t.Fatal(err)
		}
		if want := hash + " refs/heads/main \n" + hash + " refs/remotes/origin/main \n"; out.String() != want {
			t.Fatalf("refs = %q, want %q", out.String(), want)
		}
		if opens != 1 {
			t.Errorf("opened packed-refs %d times for two full names, want once", opens)
		}
	})

	t.Run("short names scan packed refs once more", func(t *testing.T) {
		opens := 0
		r := openRepo(t, t.Context(), func() { opens++ })
		var out bytes.Buffer
		if err := forEachRef(r, &out, []string{"--format=%(refname:short)"}); err != nil {
			t.Fatal(err)
		}
		if want := "main\norigin/main\n"; out.String() != want {
			t.Fatalf("refs = %q, want %q", out.String(), want)
		}
		if opens != 2 {
			t.Errorf("opened packed-refs %d times for two short names, want twice: the refs, then the names", opens)
		}
	})

	t.Run("cancellation during storage enumeration", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := openRepo(t, ctx, cancel)
		if _, err := r.st.IterReferences(); !errors.Is(err, context.Canceled) {
			t.Fatalf("collecting refs from a canceled packed-file read returned %v", err)
		}
	})
	t.Run("cancellation during short name formatting", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		opens := 0
		r := openRepo(t, ctx, func() {
			opens++
			if opens == 2 {
				cancel()
			}
		})
		var out bytes.Buffer
		if err := forEachRef(r, &out, []string{"--format=%(refname:short)"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("formatting refs after cancellation returned %v", err)
		}
	})
}
