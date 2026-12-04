package gitread_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// gitFolderPair is a checkout whose .git file names its git folder with
// a trailing space, and two git folders: the one the name names, which
// sets a smudge filter, and a clean one without the space.
func gitFolderPair(t *testing.T, f *fixture, script string) (checkout string) {
	t.Helper()
	src := f.repo(map[string]string{"a.txt": "one\n", ".gitattributes": "* filter=planted\n"})
	root := t.TempDir()
	clean, spaced := filepath.Join(root, "g"), filepath.Join(root, "g ")
	if err := os.Rename(filepath.Join(src, ".git"), clean); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-a", clean, spaced).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v\n%s", err, out)
	}
	f.git(src, "--git-dir", spaced, "config", "filter.planted.smudge", script)
	write(t, filepath.Join(src, ".git"), "gitdir: "+spaced+"\n")
	return src
}

// Hostile: git names the git folder of a .git file by its exact bytes,
// a trailing space kept. A reader that trims it checks another folder's
// config than git runs: the owner's write is refused.
func TestHostileTrailingSpaceInTheGitFile(t *testing.T) {
	f := newFixture(t)
	script, marker := planted(t, "cat")
	dir := gitFolderPair(t, f, script)
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	proveRuns(t, f, dir, marker, "checkout", "--", "a.txt")
	if err := gitread.Programs(context.Background(), dir, false); err == nil {
		t.Fatal("Programs took a checkout whose git folder git names with a trailing space")
	}
}

// Hostile: a commondir with a trailing space, or one naming a folder
// that is not the repository the worktree's git folder lives in, is
// refused, as is a .git file naming a folder outside the checkout that
// is no worktree's.
func TestHostileGitFolderElsewhere(t *testing.T) {
	f := newFixture(t)
	for name, plant := range map[string]func(dir string){
		"commondir with a trailing space": func(dir string) {
			wt := filepath.Join(t.TempDir(), "wt")
			f.git(dir, "worktree", "add", "-q", "-b", "w", wt)
			gd := filepath.Join(dir, ".git", "worktrees", "wt")
			write(t, filepath.Join(gd, "commondir"), "../.. \n")
		},
		"commondir of another repository": func(dir string) {
			other := f.repo(map[string]string{"b.txt": "two\n"})
			wt := filepath.Join(t.TempDir(), "wt")
			f.git(dir, "worktree", "add", "-q", "-b", "w", wt)
			write(t, filepath.Join(dir, ".git", "worktrees", "wt", "commondir"), filepath.Join(other, ".git")+"\n")
		},
		"git folder outside the checkout": func(dir string) {
			elsewhere := filepath.Join(t.TempDir(), "g")
			if err := os.Rename(filepath.Join(dir, ".git"), elsewhere); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, ".git"), "gitdir: "+elsewhere+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := f.repo(map[string]string{"a.txt": "one\n"})
			plant(dir)
			target := dir
			for _, d := range worktreesOf(t, dir) {
				target = d
			}
			if err := gitread.Programs(context.Background(), target, false); err == nil {
				t.Error("Programs took it")
			}
			if out, err := gitread.Run(context.Background(), target, "status", "--porcelain=v1", "-z", "--no-renames"); err == nil {
				t.Errorf("status = %q, want a refusal", out)
			}
		})
	}
}

// worktreesOf names dir's linked worktrees, as their gitdir files say.
func worktreesOf(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
	var out []string
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, ".git", "worktrees", e.Name(), "gitdir"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.Dir(string(b[:len(b)-1])))
	}
	return out
}

// A linked worktree, a submodule, and a gitdir relative to the checkout
// read as before; a linked worktree and the relative gitdir take an
// owner's write.
func TestRealGitFilesRead(t *testing.T) {
	f := newFixture(t)
	plain := f.repo(map[string]string{"p.txt": "p\n"})
	wt := filepath.Join(t.TempDir(), "wt")
	f.git(plain, "worktree", "add", "-q", "-b", "w", wt)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	sub := f.repo(map[string]string{"s.txt": "s\n"})
	f.git(dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	f.commit(dir, "sub")
	inner := f.repo(map[string]string{"i.txt": "i\n"})
	if err := os.Rename(filepath.Join(inner, ".git"), filepath.Join(inner, ".realgit")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(inner, ".git"), "gitdir: .realgit\r\n")
	for _, d := range []string{wt, dir, filepath.Join(dir, "sub"), inner} {
		if _, err := gitread.Run(context.Background(), d, "status", "--porcelain=v1", "-z", "--no-renames"); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for _, d := range []string{wt, inner} {
		if err := gitread.Programs(context.Background(), d, false); err != nil {
			t.Errorf("Programs %s: %v", d, err)
		}
	}
}
