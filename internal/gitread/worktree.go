package gitread

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// file is what one side of a diff has at a path. data is nil until read.
type file struct {
	mode filemode.FileMode
	hash plumbing.Hash
	data []byte
	// unread: too large to read, or no regular file; size is its size
	unread bool
	size   int64
}

// treeFiles are the files of commit's tree by path; none for the zero hash.
func (r *repo) treeFiles(commit plumbing.Hash) (map[string]file, error) {
	out := map[string]file{}
	if commit.IsZero() {
		return out, nil
	}
	c, err := r.commit(commit)
	if err != nil {
		return nil, err
	}
	var walk func(h plumbing.Hash, prefix string) error
	walk = func(h plumbing.Hash, prefix string) error {
		if err := r.take(0); err != nil {
			return err
		}
		t, err := object.GetTree(r.st, h)
		if err != nil {
			return err
		}
		for _, e := range t.Entries {
			if e.Mode == filemode.Dir {
				if err := walk(e.Hash, prefix+e.Name+"/"); err != nil {
					return err
				}
				continue
			}
			out[prefix+e.Name] = file{mode: e.Mode, hash: e.Hash}
		}
		return nil
	}
	return out, walk(c.TreeHash, "")
}

// worktree reads the checkout's files by the index, never through a
// symbolic link to a folder, and trusts an entry's stat data as git does.
type worktree struct {
	r        *repo
	idx      *index.Index
	root     *os.Root
	stamp    time.Time       // the index file's mtime: entries as new are racy
	linked   map[string]bool // folders that are, or are under, a symbolic link
	fileMode bool
}

func (r *repo) worktree() (*worktree, error) {
	idx, err := r.st.Index()
	if err != nil {
		return nil, errors.New("gitread: cannot read the index")
	}
	root, err := os.OpenRoot(r.top)
	if err != nil {
		return nil, err
	}
	w := &worktree{r: r, idx: idx, root: root, linked: map[string]bool{}, fileMode: true}
	if fi, err := os.Stat(filepath.Join(r.gitDir, "index")); err == nil {
		w.stamp = fi.ModTime()
	}
	if b, ok := r.local.bool("core.filemode"); ok {
		w.fileMode = b
	}
	return w, nil
}

func (w *worktree) close() { _ = w.root.Close() }

// stage0 are the index's entries of no conflict, by path: stage 0, as
// go-git decodes it, not its index.Merged.
func (w *worktree) stage0() map[string]*index.Entry {
	out := map[string]*index.Entry{}
	for _, e := range w.idx.Entries {
		if e.Stage == 0 {
			out[e.Name] = e
		}
	}
	return out
}

// underLink: a folder of p is a symbolic link, which git reads no file
// through.
func (w *worktree) underLink(p string) bool {
	dir := path.Dir(p)
	if dir == "." {
		return false
	}
	if v, ok := w.linked[dir]; ok {
		return v
	}
	fi, err := w.root.Lstat(dir)
	v := w.underLink(dir) || err == nil && fi.Mode()&fs.ModeSymlink != 0
	w.linked[dir] = v
	return v
}

// read is the working tree's file at p, for its index entry e; ok is
// false when there is none.
func (w *worktree) read(p string, e *index.Entry) (f file, ok bool, err error) {
	if err := w.r.take(0); err != nil {
		return f, false, err
	}
	if w.underLink(p) {
		return f, false, nil
	}
	fi, err := w.root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return f, false, nil
	}
	if err != nil {
		return f, false, err
	}
	switch {
	case e != nil && e.Mode == filemode.Submodule:
		if !fi.IsDir() {
			return f, false, nil
		}
		return file{mode: filemode.Submodule, hash: w.submoduleHead(p, e.Hash)}, true, nil
	case fi.IsDir():
		return f, false, nil
	case fi.Mode()&fs.ModeSymlink != 0:
		f.mode = filemode.Symlink
	case !fi.Mode().IsRegular(): // a FIFO, a device: changed, never read
		return file{mode: filemode.Regular, unread: true}, true, nil
	case fi.Mode()&0o111 != 0:
		f.mode = filemode.Executable
	default:
		f.mode = filemode.Regular
	}
	if !w.fileMode && e != nil && f.mode != filemode.Symlink && e.Mode != filemode.Symlink {
		f.mode = e.Mode
	}
	if e != nil && f.mode == e.Mode && w.statClean(e, fi) {
		f.hash = e.Hash
		return f, true, nil
	}
	if f.mode == filemode.Symlink {
		target, err := w.root.Readlink(p)
		if err != nil {
			return f, false, err
		}
		f.data = []byte(target)
	} else {
		if fi.Size() > maxBlob {
			f.unread, f.size = true, fi.Size()
			return f, true, nil
		}
		if err := w.r.take(fi.Size()); err != nil {
			return f, false, err
		}
		f.data, err = upTo(maxBlob)(w.root.OpenFile(p, os.O_RDONLY|nonBlock, 0))
		if errors.Is(err, errUnread) { // it changed while read
			return file{mode: f.mode, unread: true, size: fi.Size()}, true, nil
		}
		if err != nil {
			return f, false, err
		}
	}
	f.hash = plumbing.ComputeHash(plumbing.BlobObject, f.data)
	return f, true, nil
}

// statClean: the file is as e last saw it, by git's stat data, and was
// not changed in the second the index was written.
func (w *worktree) statClean(e *index.Entry, fi fs.FileInfo) bool {
	if !fi.ModTime().Equal(e.ModifiedAt) || uint32(fi.Size()) != e.Size || !e.ModifiedAt.Before(w.stamp) {
		return false
	}
	if ino, ctime, ok := statOf(fi); ok && (uint32(ino) != e.Inode || !ctime.Equal(e.CreatedAt)) {
		return false
	}
	return true
}

// submoduleHead is the commit the submodule at p has checked out; recorded
// when it cannot be read, as git takes a submodule it cannot read.
func (w *worktree) submoduleHead(p string, recorded plumbing.Hash) plumbing.Hash {
	dir := filepath.Join(w.r.top, filepath.FromSlash(p))
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return recorded
	}
	sub, err := open(w.r.ctx, dir)
	if err != nil || sub.top != dir {
		return recorded
	}
	if _, h, err := sub.head(); err == nil && !h.IsZero() {
		return h
	}
	return recorded
}

// ignores are the rules git hides an untracked path by, below those of
// each folder's .gitignore.
func (w *worktree) ignores() []gitignore.Pattern {
	var ps []gitignore.Pattern
	excludes, ok := w.r.all.get("core.excludesfile")
	if ok {
		excludes = expandHome(excludes)
	} else {
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" {
			home, _ := os.UserHomeDir()
			xdg = filepath.Join(home, ".config")
		}
		excludes = filepath.Join(xdg, "git", "ignore")
	}
	if b, err := readSmall(excludes); err == nil {
		ps = append(ps, patterns(b, nil)...)
	}
	if b, err := readSmall(filepath.Join(w.r.common, "info", "exclude")); err == nil {
		ps = append(ps, patterns(b, nil)...)
	}
	return ps
}

func patterns(b []byte, domain []string) []gitignore.Pattern {
	var ps []gitignore.Pattern
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		line := strings.TrimSuffix(s.Text(), "\r")
		if line != "" && !strings.HasPrefix(line, "#") && strings.TrimSpace(line) != "" {
			ps = append(ps, gitignore.ParsePattern(line, domain))
		}
	}
	return ps
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, rest)
	}
	return p
}

// untracked are the paths of the working tree no index entry has and no
// rule ignores, sorted. With dirs, a folder of only such paths is one
// "folder/", shown when it holds a file; a folder with its own .git is
// always one.
func (w *worktree) untracked(dirs bool) ([]string, error) {
	tracked, trackedDirs := map[string]bool{}, map[string]bool{}
	for _, e := range w.idx.Entries {
		tracked[e.Name] = true
		for d := path.Dir(e.Name); d != "."; d = path.Dir(d) {
			trackedDirs[d] = true
		}
	}
	var out []string
	var walk func(dir string, ps []gitignore.Pattern, inTracked bool, found func(string) bool) (bool, error)
	walk = func(dir string, ps []gitignore.Pattern, inTracked bool, found func(string) bool) (bool, error) {
		if err := w.r.ctx.Err(); err != nil {
			return false, err
		}
		var domain []string
		if dir != "" {
			domain = strings.Split(strings.TrimSuffix(dir, "/"), "/")
		}
		if fi, err := w.root.Lstat(dir + ".gitignore"); err == nil && fi.Mode().IsRegular() {
			if b, err := upTo(maxFile)(w.root.OpenFile(dir+".gitignore", os.O_RDONLY|nonBlock, 0)); err == nil {
				ps = append(slices.Clip(ps), patterns(b, domain)...)
			}
		}
		m := gitignore.NewMatcher(ps)
		name := "."
		if dir != "" {
			name = strings.TrimSuffix(dir, "/")
		}
		d, err := w.root.OpenFile(name, os.O_RDONLY|nonBlock, 0)
		if err != nil {
			return false, nil
		}
		entries, err := d.ReadDir(-1)
		_ = d.Close()
		if err != nil {
			return false, nil
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, e := range entries {
			name := e.Name()
			p := dir + name
			if name == ".git" || inTracked && tracked[p] {
				continue
			}
			parts := append(slices.Clip(domain), name)
			switch {
			case e.IsDir() && m.Match(parts, true):
			case e.IsDir() && inTracked && trackedDirs[p]:
				if stop, err := walk(p+"/", ps, true, found); stop || err != nil {
					return stop, err
				}
			case e.IsDir():
				if _, err := w.root.Lstat(p + "/.git"); err == nil {
					if found(p + "/") {
						return true, nil
					}
					continue
				}
				if !dirs {
					if stop, err := walk(p+"/", ps, false, found); stop || err != nil {
						return stop, err
					}
					continue
				}
				any, err := walk(p+"/", ps, false, func(string) bool { return true })
				if err != nil {
					return false, err
				}
				if any && found(p+"/") {
					return true, nil
				}
			default:
				if m.Match(parts, false) {
					continue
				}
				if found(p) {
					return true, nil
				}
			}
		}
		return false, nil
	}
	_, err := walk("", w.ignores(), true, func(p string) bool {
		out = append(out, p)
		return false
	})
	slices.Sort(out)
	return out, err
}
