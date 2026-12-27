package gitread_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/review"
)

// desk is a benign repository with most of what git has to say: branches,
// a merge, a rename, a binary file, a deletion, a mode change, staged,
// unstaged and untracked changes, a linked worktree, remote-tracking refs
// with reflogs, a symbolic origin/HEAD and names with a space and with
// letters outside ASCII.
type desk struct {
	dir, wt, first, gone string
}

func buildDesk(t *testing.T, f *fixture) desk {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(f.home, ".config", "git", "ignore"), "*.tmp\n")
	write(t, filepath.Join(f.home, ".gitconfig"), "[url \""+root+"/\"]\n\tinsteadOf = box:\n")
	f.git(root, "init", "-q", "--bare", "-b", "main", "origin.git")
	dir := filepath.Join(root, "desk")
	f.git(root, "init", "-q", "-b", "main", dir)
	lines := func(prefix string, n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			b.WriteString(prefix + " line " + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + "\n")
		}
		return b.String()
	}
	a := lines("a", 30)
	files := map[string]string{
		"a.txt": a, "old name.txt": lines("old", 12), "ünï.txt": "one\ntwo\n", "exec.sh": "#!/bin/sh\necho hi\n",
		"gone.txt": "bye\n", "keep/k.txt": "k\n", ".gitignore": "*.log\nignored-dir/\n", "bin.dat": "\x00\x01bin\n",
		"tail.txt": "no newline",
	}
	for name, body := range files {
		write(t, filepath.Join(dir, name), body)
	}
	d := desk{dir: dir, wt: filepath.Join(root, "desk-wt")}
	d.first = f.commit(dir, "first")
	f.git(dir, "remote", "add", "origin", filepath.Join(root, "origin.git"))
	f.git(dir, "remote", "add", "mirror", "box:origin.git")
	f.git(dir, "config", "remote.mirror.pushurl", "box:push.git")
	f.git(dir, "config", "core.hooksPath", "~/hooks")
	f.git(dir, "push", "-q", "-u", "origin", "main")
	f.git(dir, "remote", "set-head", "origin", "main")
	f.git(dir, "tag", "v1", d.first)

	f.git(dir, "checkout", "-q", "-b", "side")
	write(t, filepath.Join(dir, "keep", "k.txt"), "k\nside\n")
	f.commit(dir, "side work")
	f.git(dir, "checkout", "-q", "main")
	write(t, filepath.Join(dir, "a.txt"), strings.Replace(a, "a line xxxd", "a line main edit", 1))
	f.commit(dir, "main edit")
	f.git(dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	f.git(dir, "tag", "-a", "-m", "second", "v2")
	f.git(dir, "push", "-q", "origin", "main")

	f.git(dir, "checkout", "-q", "-b", "feature")
	a2, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	edited := strings.Replace(strings.Replace(string(a2), "a line xb", "a line feature top", 1), "a line xxxxz", "a line feature bottom", 1)
	write(t, filepath.Join(dir, "a.txt"), edited)
	f.git(dir, "mv", "old name.txt", "new name.txt")
	f.git(dir, "rm", "-q", "gone.txt")
	if err := os.Chmod(filepath.Join(dir, "exec.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "bin.dat"), "\x00\x02bin changed\n")
	write(t, filepath.Join(dir, "dir", "x.go"), "package x\n\nfunc X() {}\n")
	write(t, filepath.Join(dir, "tail.txt"), "no newline\nnow two")
	f.commit(dir, "feature work")
	write(t, filepath.Join(dir, "ünï.txt"), "one\ntwo\nthree\n")
	f.commit(dir, "feature more")
	f.git(dir, "push", "-q", "-u", "origin", "feature")
	f.git(dir, "fetch", "-q", "origin")
	write(t, filepath.Join(dir, "dir", "x.go"), "package x\n\nfunc X() {}\n\nfunc Y() {}\n")
	f.commit(dir, "feature ahead")
	f.git(dir, "worktree", "add", "-q", "-b", "wtb", d.wt, "main")

	write(t, filepath.Join(dir, "new name.txt"), lines("old", 12)+"staged\n")
	f.git(dir, "add", "new name.txt")
	write(t, filepath.Join(dir, "a.txt"), edited+"unstaged\n")
	if err := os.Remove(filepath.Join(dir, "keep", "k.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "untracked file.txt"), "u\n")
	write(t, filepath.Join(dir, "newdir", "n.txt"), "n\n")
	write(t, filepath.Join(dir, "x.log"), "ignored\n")
	write(t, filepath.Join(dir, "y.tmp"), "ignored globally\n")
	write(t, filepath.Join(dir, "ignored-dir", "f"), "ignored\n")
	d.gone = strings.Repeat("7", 40)
	return d
}

// safe are the flags that keep the real git's answer plain: no pager, no
// lock, no quoted path.
var safe = []string{"--no-pager", "--no-optional-locks", "-c", "core.quotePath=false"}

func TestSameBytesAsGit(t *testing.T) {
	f := newFixture(t)
	d := buildDesk(t, f)
	diffFlags := []string{"--no-color", "--no-ext-diff", "--no-textconv"}
	z := func(args ...string) []string { return append(append([]string{"diff"}, diffFlags...), args...) }
	for _, tc := range []struct {
		dir  string
		args []string
	}{
		{"", []string{"rev-parse", "--show-toplevel"}},
		{"keep", []string{"rev-parse", "--show-toplevel"}},
		{"wt", []string{"rev-parse", "--show-toplevel"}},
		{"", []string{"rev-parse", "--is-inside-work-tree"}},
		{"", []string{"rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir"}},
		{"wt", []string{"rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir"}},
		{"", []string{"rev-parse", "--path-format=absolute", "--git-common-dir"}},
		{"", []string{"rev-parse", "--git-common-dir"}},
		{"", []string{"rev-parse", "--git-dir"}},
		{"keep", []string{"rev-parse", "--git-common-dir"}},
		{"wt", []string{"rev-parse", "--git-common-dir"}},
		{"", []string{"rev-parse", "--abbrev-ref", "HEAD"}},
		{"", []string{"rev-parse", "HEAD", "--abbrev-ref", "HEAD"}},
		{"", []string{"rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}"}},
		{"", []string{"rev-parse", "--verify", "--end-of-options", "v2^{commit}"}},
		{"", []string{"rev-parse", "--verify", "-q", "refs/heads/main"}},
		{"", []string{"rev-parse", "--verify", "-q", "refs/remotes/origin/HEAD"}},
		{"", []string{"rev-list", "--count", "refs/heads/main..refs/remotes/origin/main"}},
		{"", []string{"rev-list", "--count", "--end-of-options", "main..feature"}},
		{"", []string{"rev-list", "--count", "--ignore-missing", "--end-of-options", "feature", d.gone, "^main"}},
		{"", []string{"rev-list", "--max-count=20000", "--ignore-missing", "--branches", "--tags", d.first, d.gone, "--not", "refs/remotes/origin/main"}},
		{"", []string{"rev-list", "--topo-order", "--max-count=50", "--ignore-missing", "feature", "--not", d.first}},
		{"", []string{"rev-list", "--topo-order", "--max-count=50", "--ignore-missing", "feature"}},
		{"", []string{"rev-list", "--max-count=1", "--ancestry-path", "--ignore-missing", "feature", "--not", "side"}},
		{"", []string{"rev-list", "--max-count=1", "--ancestry-path", "--ignore-missing", "side", "--not", "feature"}},
		{"", []string{"rev-list", "--max-parents=0", "HEAD"}},
		{"", []string{"log", "--reverse", "--format=%h%x00%s", "--end-of-options", "main..feature"}},
		{"", []string{"log", "--reverse", "--format=%h%x00%s", "--ignore-missing", "feature", "--not", d.first, "side"}},
		{"", []string{"log", "--reverse", "--format=%h%x00%s", "--end-of-options", "v1...side"}},
		{"", []string{"log", "-5", "--oneline"}},
		{"", []string{"reflog", "show", "--format=%H %gs", "--end-of-options", "refs/remotes/origin/feature"}},
		{"", []string{"reflog", "show", "--format=%H %gs", "--end-of-options", "refs/remotes/origin/main"}},
		{"", []string{"reflog", "show", "--format=%H", "-n", "500", "HEAD"}},
		{"", []string{"reflog", "-1", "--format=%gs", "HEAD"}},
		{"", []string{"for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/heads/", "refs/remotes/"}},
		{"", []string{"for-each-ref", "--count=1", "--format=%(refname)", "--contains", d.first, "refs/heads/", "refs/tags/"}},
		{"", []string{"for-each-ref", "--count=1", "--format=%(refname)", "--contains", "feature", "refs/heads/", "refs/tags/"}},
		{"", []string{"branch", "--format=%(refname:short)", "--merged", "refs/remotes/origin/main"}},
		{"", []string{"symbolic-ref", "--short", "-q", "HEAD"}},
		{"", []string{"symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"}},
		{"", []string{"symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"}},
		{"", []string{"symbolic-ref", "--short", "refs/remotes/origin/HEAD"}},
		{"", []string{"config", "--get", "remote.origin.url"}},
		{"", []string{"config", "--get", "branch.feature.merge"}},
		{"", []string{"config", "--get-all", "remote.origin.fetch"}},
		{"", []string{"config", "--path", "core.hooksPath"}},
		{"", []string{"remote", "-v"}},
		{"", []string{"remote", "get-url", "origin"}},
		{"", []string{"remote", "get-url", "mirror"}},
		{"", []string{"worktree", "list", "--porcelain"}},
		{"wt", []string{"worktree", "list", "--porcelain"}},
		{"", []string{"merge-base", "--end-of-options", "main", "feature"}},
		{"", []string{"merge-base", "--end-of-options", "side", "feature"}},
		{"", []string{"check-ref-format", "--branch", "feature/x"}},
		{"", []string{"status", "--porcelain=v1", "-z", "--no-renames"}},
		{"", []string{"status", "--porcelain=v1", "-z", "--untracked-files=normal", "--no-renames"}},
		{"", []string{"status", "--short", "--branch"}},
		{"keep", []string{"status", "--short", "--branch"}},
		{"wt", []string{"status", "--short", "--branch"}},
		{"", []string{"ls-files", "--others", "--exclude-standard", "-z", "--full-name", "--", ":/"}},
		{"keep", []string{"ls-files", "--others", "--exclude-standard", "-z", "--full-name", "--", ":/"}},
		{"", z("-M", "-z", "--name-status", "--end-of-options", "main...feature")},
		{"", z("-M", "-z", "--numstat", "--end-of-options", "main...feature")},
		{"", z("--numstat", "-z", "--no-renames", "--end-of-options", "main")},
		{"", []string{"diff", "--shortstat", "main", "feature"}},
		{"", []string{"diff", "--name-only", "main", "feature"}},
		{"", []string{"diff", "--stat"}},
		{"", []string{"diff", "--cached", "--stat"}},
		{"", z("--no-index", "-U3", "--", os.DevNull, "untracked file.txt")},
	} {
		name := tc.dir + ": " + strings.Join(tc.args, " ")
		dir := map[string]string{"": d.dir, "keep": filepath.Join(d.dir, "keep"), "wt": d.wt}[tc.dir]
		gitArgs := append(slices.Clone(safe), tc.args...)
		if tc.args[0] == "config" { // the safe flags set config
			gitArgs = tc.args
		}
		want, err := f.try(dir, gitArgs...)
		if err != nil && !slices.Contains(tc.args, "--no-index") {
			t.Fatalf("git %s: %v", name, err)
		}
		got, err := gitread.Run(context.Background(), dir, tc.args...)
		if err != nil {
			t.Errorf("gitread %s: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("gitread %s\n got: %q\nwant: %q", name, got, want)
		}
	}
}

func TestForEachRefWithLooseAndPackedNames(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"f": "first"})
	f.git(dir, "tag", "main")
	f.git(dir, "update-ref", "refs/remotes/origin/packed", "HEAD")
	f.git(dir, "branch", "origin/packed", "HEAD")
	f.git(dir, "pack-refs", "--all")
	f.git(dir, "update-ref", "refs/remotes/up/main", "HEAD")
	f.git(dir, "symbolic-ref", "refs/remotes/up/HEAD", "refs/remotes/up/main")
	f.git(dir, "branch", "up", "HEAD")
	write(t, filepath.Join(dir, ".git", "stray"), "not a ref")
	f.git(dir, "branch", "stray", "HEAD")
	write(t, filepath.Join(dir, "f"), "second")
	f.commit(dir, "new loose branch tip")
	f.git(dir, "branch", "feature-%(symref)", "HEAD")
	for _, format := range []string{"%(objectname) %(refname) %(symref)", "%(refname) %(refname:short) %(objectname)"} {
		args := []string{"for-each-ref", "--format=" + format}
		want := f.git(dir, args...)
		got, err := gitread.Run(t.Context(), dir, args...)
		if err != nil || string(got) != want {
			t.Errorf("format %q returned %q, %v; git returned %q", format, got, err, want)
		}
	}
}

// TestSameAnswerAsGit: a command whose answer is its exit status answers
// as git does.
func TestSameAnswerAsGit(t *testing.T) {
	f := newFixture(t)
	d := buildDesk(t, f)
	for _, args := range [][]string{
		{"merge-base", "--is-ancestor", "--end-of-options", "main", "feature"},
		{"merge-base", "--is-ancestor", "--end-of-options", "feature", "main"},
		{"cat-file", "-e", "--end-of-options", d.first + "^{commit}"},
		{"cat-file", "-e", "--end-of-options", d.gone + "^{commit}"},
		{"rev-parse", "--verify", "--quiet", "--end-of-options", d.gone + "^{commit}"},
		{"rev-parse", "--verify", "--quiet", "--end-of-options", "nothing^{commit}"},
		{"rev-parse", "--verify", "--quiet", "--end-of-options", "v2^{commit}"},
		{"diff", "--quiet", "--no-ext-diff", "--no-textconv", "--end-of-options", "main", "feature", "--", ":(literal)keep/k.txt"},
		{"diff", "--quiet", "--no-ext-diff", "--no-textconv", "--end-of-options", "main", "feature", "--", ":(literal)a.txt", ":(literal)gone.txt"},
		{"symbolic-ref", "--short", "-q", "HEAD"},
		{"config", "--get", "remote.nowhere.url"},
		{"check-ref-format", "--branch", "bad..name"},
		{"check-ref-format", "--branch", "-bad"},
		{"rev-parse", "--verify", "-q", "refs/heads/nothing"},
	} {
		_, gitErr := f.try(d.dir, append(slices.Clone(safe), args...)...)
		_, err := gitread.Run(context.Background(), d.dir, args...)
		if (err == nil) != (gitErr == nil) {
			t.Errorf("gitread %s: err %v, git's %v", strings.Join(args, " "), err, gitErr)
		}
	}
}

// TestNoTopLevelInsideTheGitFolder: inside a git folder there is no
// working tree, so git names no top level, and nor does the reader.
func TestNoTopLevelInsideTheGitFolder(t *testing.T) {
	f := newFixture(t)
	d := buildDesk(t, f)
	for _, dir := range []string{filepath.Join(d.dir, ".git"), filepath.Join(d.dir, ".git", "refs"), filepath.Join(d.dir, ".git", "worktrees", filepath.Base(d.wt))} {
		_, gitErr := f.try(dir, append(slices.Clone(safe), "rev-parse", "--show-toplevel")...)
		out, err := gitread.Run(context.Background(), dir, "rev-parse", "--show-toplevel")
		if gitErr == nil || err == nil {
			t.Errorf("rev-parse --show-toplevel in %s: gitread %q, %v; git's error %v", dir, out, err, gitErr)
		}
	}
}

// TestBrokenHeadIsNoRepository: a HEAD that names neither a ref nor a
// commit makes the folder no repository, to git and to the reader.
func TestBrokenHeadIsNoRepository(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	write(t, filepath.Join(dir, ".git", "HEAD"), "garbage\n")
	_, gitErr := f.try(dir, append(slices.Clone(safe), "rev-parse", "--git-dir")...)
	out, err := gitread.Run(context.Background(), dir, "rev-parse", "--git-dir")
	if gitErr == nil || err == nil {
		t.Errorf("rev-parse --git-dir: gitread %q, %v; git's error %v", out, err, gitErr)
	}
}

// TestRenameAgainstTheWorkingTree: a file moved and edited in the
// checkout, staged or not, is one rename, as git's -M finds it.
func TestRenameAgainstTheWorkingTree(t *testing.T) {
	f := newFixture(t)
	body := "one\ntwo\nthree\nfour\nfive\nsix\n"
	dir := f.repo(map[string]string{"notes.txt": body, "same.txt": "same\n", "other.txt": "other\n", "docs/guide/a.md": body})
	f.git(dir, "mv", "notes.txt", "list.txt")
	write(t, filepath.Join(dir, "list.txt"), body+"seven\n")
	f.git(dir, "mv", "same.txt", "moved.txt")
	f.git(dir, "mv", "docs/guide/a.md", "docs/guide/b.md")
	diff := []string{"--no-color", "--no-ext-diff", "--no-textconv", "-M"}
	for _, args := range [][]string{
		append(append([]string{"diff", "--numstat", "-z"}, diff...), "--end-of-options", "HEAD"),
		append(append([]string{"diff", "--name-status"}, diff...), "--end-of-options", "HEAD"),
		append(append([]string{"diff", "--cached", "--numstat"}, diff...), "--end-of-options", "HEAD"),
		{"diff", "--stat"},
		{"diff", "--cached", "--stat"},
		{"diff", "--shortstat", "HEAD"},
		append(append([]string{"diff", "-U3"}, diff...), "--end-of-options", "HEAD"),
	} {
		want, err := f.try(dir, append(slices.Clone(safe), args...)...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		got, err := gitread.Run(context.Background(), dir, args...)
		if err != nil {
			t.Errorf("gitread %v: %v", args, err)
			continue
		}
		if string(got) != want {
			t.Errorf("gitread %v\n got: %q\nwant: %q", args, got, want)
		}
	}
}

// TestSamePatchAsGit: a patch may split its hunks otherwise than git's
// histogram does, but parses to the same files and counts, and applies to
// the old side to give the new.
func TestSamePatchAsGit(t *testing.T) {
	f := newFixture(t)
	d := buildDesk(t, f)
	flags := []string{"--no-color", "--no-ext-diff", "--no-textconv"}
	for _, tc := range []struct {
		args     []string
		old, new string // revisions the sides are read from; "" is the working tree
		numstat  []string
	}{
		{
			args: append(append([]string{"-c", "core.quotePath=false", "diff"}, flags...), "--histogram", "-M", "--end-of-options", "main...feature"),
			old:  "main", new: "feature",
			numstat: append(append([]string{"diff", "--numstat", "-z"}, flags...), "-M", "--end-of-options", "main", "feature"),
		},
		{
			args: append(append([]string{"diff", "-U3"}, flags...), "--no-renames", "--end-of-options", "main"),
			old:  "main", new: "",
			numstat: append(append([]string{"diff", "--numstat", "-z"}, flags...), "--no-renames", "--end-of-options", "main"),
		},
		{
			args: append(append([]string{"diff", "-U3"}, flags...), "-M", "--end-of-options", "main", "feature", "--", ":(literal)a.txt", ":(literal)tail.txt"),
			old:  "main", new: "feature",
		},
		{
			args: append(append([]string{"diff", "-U3"}, flags...), "-M", "--end-of-options", d.first, "feature", "--", ":(literal)new name.txt", ":(literal)old name.txt"),
			old:  d.first, new: "feature",
		},
	} {
		name := strings.Join(tc.args, " ")
		want, err := f.try(d.dir, append(slices.Clone(safe), tc.args...)...)
		if err != nil {
			t.Fatalf("git %s: %v", name, err)
		}
		got, err := gitread.Run(context.Background(), d.dir, tc.args...)
		if err != nil {
			t.Fatalf("gitread %s: %v", name, err)
		}
		wantFiles, err := review.Parse([]byte(want))
		if err != nil {
			t.Fatal(err)
		}
		gotFiles, err := review.Parse(got)
		if err != nil {
			t.Fatalf("gitread %s: the patch does not parse: %v\n%s", name, err, got)
		}
		if len(gotFiles) != len(wantFiles) {
			t.Fatalf("gitread %s: %d files, git's %d\n%s", name, len(gotFiles), len(wantFiles), got)
		}
		for i, w := range wantFiles {
			g := gotFiles[i]
			if g.Old != w.Old || g.New != w.New || g.Status != w.Status || g.Binary != w.Binary || g.OldMode != w.OldMode || g.NewMode != w.NewMode || g.Added != w.Added || g.Removed != w.Removed {
				t.Errorf("gitread %s: file %d\n got %+v\nwant %+v", name, i, brief(g), brief(w))
			}
		}
		applies(t, f, d.dir, name, got, tc.old, tc.new)
		if tc.numstat != nil {
			counts, err := gitread.Run(context.Background(), d.dir, tc.numstat...)
			if err != nil {
				t.Fatal(err)
			}
			var lines []string
			for _, g := range gotFiles {
				if g.Binary {
					lines = append(lines, "-\t-")
				} else {
					lines = append(lines, strconv.Itoa(g.Added)+"\t"+strconv.Itoa(g.Removed))
				}
			}
			var have []string
			for rec := range strings.SplitSeq(strings.TrimSuffix(string(counts), "\x00"), "\x00") {
				if strings.Count(rec, "\t") == 2 {
					have = append(have, rec[:strings.LastIndex(rec, "\t")])
				}
			}
			if !slices.Equal(have, lines) {
				t.Errorf("numstat %q does not count the patch %q", have, lines)
			}
		}
	}
}

func brief(f review.File) review.File {
	f.Hunks = nil
	return f
}

// applies checks each text file of patch turns its old side into its new.
func applies(t *testing.T, f *fixture, dir, name string, patch []byte, old, new string) {
	t.Helper()
	files, _, err := gitdiff.Parse(bytes.NewReader(patch))
	if err != nil {
		t.Fatal(err)
	}
	read := func(rev, path string) []byte {
		if path == "" {
			return nil
		}
		if rev == "" {
			b, _ := os.ReadFile(filepath.Join(dir, path))
			return b
		}
		out, _ := f.try(dir, "cat-file", "blob", rev+":"+path)
		return []byte(out)
	}
	for _, file := range files {
		if file.IsBinary {
			continue
		}
		var out bytes.Buffer
		if err := gitdiff.Apply(&out, bytes.NewReader(read(old, file.OldName)), file); err != nil {
			t.Errorf("gitread %s: %s does not apply: %v", name, file.NewName, err)
			continue
		}
		if want := read(new, file.NewName); !bytes.Equal(out.Bytes(), want) {
			t.Errorf("gitread %s: %s applies to %q, want %q", name, file.NewName, out.Bytes(), want)
		}
	}
}

// TestWritesNothing: no read changes a file of the repository or its
// working tree, not even the index's stat cache, and leaves no lock.
func TestWritesNothing(t *testing.T) {
	f := newFixture(t)
	d := buildDesk(t, f)
	snapshot := func() map[string]string {
		m := map[string]string{}
		err := filepath.WalkDir(filepath.Dir(d.dir), func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := e.Info()
			if err != nil {
				return err
			}
			m[p] = fi.Mode().String() + " " + strconv.FormatInt(fi.Size(), 10) + " " + fi.ModTime().String()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	before := snapshot()
	for _, dir := range []string{d.dir, d.wt} {
		for _, args := range callerArgs("main", "feature") {
			_, _ = gitread.Run(context.Background(), dir, args...)
		}
	}
	after := snapshot()
	for p, v := range after {
		if before[p] != v {
			t.Errorf("%s changed: %s, was %q", p, v, before[p])
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("%s is gone", p)
		}
	}
}

// 80 files of about 87 KB, each moved and edited in the working tree: a
// rename search compares every pair, and reads each blob once, so the
// diff stays under the read cap and answers in time, finding git's
// renames.
func TestManyRenamesReadEachBlobOnce(t *testing.T) {
	f := newFixture(t)
	files := map[string]string{}
	body := func(i int) string {
		var b strings.Builder
		for l := range 2000 {
			b.WriteString("file " + strconv.Itoa(i) + " line " + strconv.Itoa(l) + " of some text to fill it out\n")
		}
		return b.String()
	}
	for i := range 80 {
		files["old/f"+strconv.Itoa(i)+".txt"] = body(i)
	}
	dir := f.repo(files)
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	for i := range 80 {
		name := "f" + strconv.Itoa(i) + ".txt"
		if err := os.Remove(filepath.Join(dir, "old", name)); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "new", name), body(i)+"one more line\n")
	}
	f.git(dir, "add", "-A")
	args := []string{"diff", "--numstat", "-z", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--end-of-options", base}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	start := time.Now()
	got, err := gitread.Run(ctx, dir, args...)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if took > 10*time.Second {
		t.Errorf("diff took %v", took)
	}
	if want := f.git(dir, args...); string(got) != want {
		t.Errorf("numstat differs from git's:\n%q\nwant\n%q", got[:min(len(got), 300)], want[:min(len(want), 300)])
	}
}
