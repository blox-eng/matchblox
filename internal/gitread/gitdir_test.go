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
// refused.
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

// Hostile: git resolves a .git file's path as the file system does, a
// link first and its ".." after it; a reader that cleans the text first
// reads another folder. Here lnk/../realgit is evil/realgit to git, which
// sets a smudge filter, and a clean realgit beside lnk to a cleaner.
func TestHostileLinkThenDotDotInTheGitFile(t *testing.T) {
	f := newFixture(t)
	script, marker := planted(t, "cat")
	dir := f.repo(map[string]string{"a.txt": "one\n", ".gitattributes": "* filter=planted\n"})
	evil := filepath.Join(filepath.Dir(dir), "evil")
	if err := os.MkdirAll(filepath.Join(evil, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-a", filepath.Join(dir, ".git"), filepath.Join(dir, "realgit")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v\n%s", err, out)
	}
	if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(evil, "realgit")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../evil/sub", filepath.Join(dir, "lnk")); err != nil {
		t.Fatal(err)
	}
	f.git(dir, "--git-dir", filepath.Join(evil, "realgit"), "config", "filter.planted.smudge", script)
	write(t, filepath.Join(dir, ".git"), "gitdir: lnk/../realgit\n")
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	proveRuns(t, f, dir, marker, "checkout", "--", "a.txt")

	want := f.git(dir, "rev-parse", "--path-format=absolute", "--git-dir")
	got, err := gitread.Run(context.Background(), dir, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil || string(got) != want {
		t.Errorf("git folder = %q, %v; git reads %q", got, err, want)
	}
	if err := gitread.Programs(context.Background(), dir, false); err == nil {
		t.Error("Programs took a checkout whose git folder, as git reads it, sets a filter")
	}
}

// A worktree's commondir is resolved as git resolves it too: lnk/../..
// with lnk the git folder itself is the repository's .git, not the
// worktrees folder the cleaned text names.
func TestALinkInTheCommondirReadsAsGitReadsIt(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	wt := filepath.Join(t.TempDir(), "wt")
	f.git(dir, "worktree", "add", "-q", "-b", "w", wt)
	gd := filepath.Join(dir, ".git", "worktrees", "wt")
	if err := os.Symlink(".", filepath.Join(gd, "lnk")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(gd, "commondir"), "lnk/../..\n")
	want := f.git(wt, "rev-parse", "--path-format=absolute", "--git-common-dir")
	got, err := gitread.Run(context.Background(), wt, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || string(got) != want {
		t.Errorf("common folder = %q, %v; git reads %q", got, err, want)
	}
}

// Layouts git reads whose git folder is outside the checkout read too,
// as git reads them, and take an owner's write: a worktree of a bare
// repository, a .bare folder beside a .git file, a clone with a separate
// git folder, and a submodule of a linked worktree.
func TestGitFoldersElsewhereGitReadsRead(t *testing.T) {
	f := newFixture(t)
	src := f.repo(map[string]string{"a.txt": "one\n"})
	sub := f.repo(map[string]string{"s.txt": "s\n"})
	f.git(src, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sm")
	f.commit(src, "sm")
	root := t.TempDir()

	f.git(root, "clone", "-q", "--bare", src, "repo.git")
	bareWT := filepath.Join(root, "wt-bare")
	f.git(filepath.Join(root, "repo.git"), "worktree", "add", "-q", bareWT, "main")

	proj := filepath.Join(root, "proj")
	f.git(root, "clone", "-q", "--bare", src, filepath.Join(proj, ".bare"))
	write(t, filepath.Join(proj, ".git"), "gitdir: ./.bare\n")
	dotBare := filepath.Join(proj, "main")
	f.git(proj, "worktree", "add", "-q", dotBare, "main")

	sep := filepath.Join(root, "sep")
	f.git(root, "clone", "-q", "--separate-git-dir", filepath.Join(root, "sepgit"), src, sep)

	linked := filepath.Join(root, "wt2")
	f.git(src, "worktree", "add", "-q", linked, "-b", "w2")
	f.git(linked, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "-q")
	smInLinked := filepath.Join(linked, "sm")

	for name, dir := range map[string]string{
		"worktree of a bare repository": bareWT, ".bare layout": dotBare,
		"separate git folder": sep, "submodule of a linked worktree": smInLinked,
	} {
		t.Run(name, func(t *testing.T) {
			write(t, filepath.Join(dir, "new.txt"), "new\n")
			for _, args := range [][]string{
				{"status", "--porcelain=v1", "-z", "--untracked-files=normal", "--no-renames"},
				{"rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir"},
				{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "HEAD"},
			} {
				want := f.git(dir, args...)
				got, err := gitread.Run(context.Background(), dir, args...)
				if err != nil || string(got) != want {
					t.Errorf("%v = %q, %v; git says %q", args, got, err, want)
				}
			}
			if err := gitread.Programs(context.Background(), dir, false); err != nil {
				t.Errorf("Programs: %v", err)
			}
		})
	}
}

// Hostile: a checkout's .git file names a git folder nothing ties to it:
// another checkout's own .git, another checkout's worktree folder, whose
// back-link names that checkout, its own .git with a commondir naming
// another repository, or a module of a superproject the
// checkout is not in. The checkout would read, and git
// would write, as the other repository: both are refused.
func TestHostileGitFolderOfAnotherCheckout(t *testing.T) {
	f := newFixture(t)
	for name, plant := range map[string]func(a, b string){
		"another checkout's .git": func(a, b string) {
			if err := os.RemoveAll(filepath.Join(a, ".git")); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(a, ".git"), "gitdir: "+filepath.Join(b, ".git")+"\n")
		},
		"another checkout's worktree": func(a, b string) {
			wt := filepath.Join(t.TempDir(), "wt")
			f.git(b, "worktree", "add", "-q", "-b", "w", wt)
			if err := os.RemoveAll(filepath.Join(a, ".git")); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(a, ".git"), "gitdir: "+filepath.Join(b, ".git", "worktrees", "wt")+"\n")
		},
		"a .git folder whose commondir names another repository": func(a, b string) {
			write(t, filepath.Join(a, ".git", "commondir"), filepath.Join(b, ".git")+"\n")
		},
		"a module of a superproject that does not hold it": func(a, b string) {
			sub := f.repo(map[string]string{"s.txt": "s\n"})
			f.git(b, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sm")
			if err := os.RemoveAll(filepath.Join(a, ".git")); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(a, ".git"), "gitdir: "+filepath.Join(b, ".git", "modules", "sm")+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := f.repo(map[string]string{"a.txt": "one\n"})
			b := f.repo(map[string]string{"b.txt": "two\n"})
			plant(a, b)
			if err := gitread.Programs(context.Background(), a, false); err == nil {
				t.Error("Programs took it")
			}
			if out, err := gitread.Run(context.Background(), a, "rev-parse", "--path-format=absolute", "--git-dir"); err == nil {
				t.Errorf("git folder = %q, want a refusal", out)
			}
		})
	}
}
