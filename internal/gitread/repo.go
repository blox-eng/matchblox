package gitread

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-git/gcfg"
	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

// repo is one open repository, read for one command.
type repo struct {
	ctx     context.Context
	cwd     string // the folder asked about
	top     string // its worktree's root
	gitDir  string // the worktree's git folder
	common  string // the folder its worktrees share
	st      *verified
	local   config // the repository's config, and its worktree's
	all     config // the user's, then the repository's
	shallow map[plumbing.Hash]bool
	commits map[plumbing.Hash]*object.Commit
	blobs   map[plumbing.Hash][]byte // blobs read, kept for the command
	chunked map[*file]chunked        // files cut for similarity
	read    int64                    // bytes of blobs and files read so far
	names   map[string]bool          // every ref under refs/, listed once for short
	noNames bool                     // the listing failed: ask for each name
}

// take counts n more bytes read, past maxRead an error, and is the
// context's error once it ends: every loop of a read calls it.
func (r *repo) take(n int64) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if r.read += n; r.read > maxRead {
		return errTooMuch
	}
	return nil
}

var errNotRepo = errors.New("gitread: not a git repository")

// ErrNoRepo is the answer for a folder with no .git in it or above it.
var ErrNoRepo = fmt.Errorf("%w, and in none", errNotRepo)

// open finds the repository dir is in and opens it, refused when it needs
// what the reader does not do.
func open(ctx context.Context, dir string) (*repo, error) {
	cwd, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	r := &repo{ctx: ctx, cwd: cwd, commits: map[plumbing.Hash]*object.Commit{}, blobs: map[plumbing.Hash][]byte{}, chunked: map[*file]chunked{}}
	if r.top, r.gitDir, err = discover(cwd); err != nil {
		return nil, err
	}
	if !validHead(r.gitDir) {
		return nil, errNotRepo
	}
	if r.common, err = commonDir(r.gitDir); err != nil {
		return nil, err
	}
	if !placed(r.top, r.gitDir, r.common) {
		return nil, errors.New("gitread: refused: nothing ties the checkout's git folder to it")
	}
	if r.local, err = readConfig(filepath.Join(r.common, "config")); err != nil {
		return nil, err
	}
	if b, _ := r.local.bool("extensions.worktreeconfig"); b {
		wt, err := readConfig(filepath.Join(r.gitDir, "config.worktree"))
		if err != nil {
			return nil, err
		}
		r.local = append(r.local, wt...)
	}
	if err := refuse(r.local); err != nil {
		return nil, err
	}
	if wt, ok := r.local.get("core.worktree"); ok {
		if real, err := resolve(r.gitDir, wt); err != nil || real != r.top {
			return nil, errors.New("gitread: refused: the repository has its working tree elsewhere")
		}
	}
	if _, err := os.Lstat(filepath.Join(r.common, "objects", "info", "alternates")); err == nil {
		return nil, errors.New("gitread: refused: the repository borrows objects from another")
	}
	r.all = append(userConfig(), r.local...)
	fs := dotgit.NewRepositoryFilesystem(regularFS{osfs.New(r.gitDir), ctx}, regularFS{osfs.New(r.common), ctx})
	st := filesystem.NewStorageWithOptions(fs, cache.NewObjectLRUDefault(), filesystem.Options{LargeObjectThreshold: maxBlob})
	r.st = &verified{Storage: st, ok: map[plumbing.Hash]bool{}}
	shallow, err := r.st.Shallow()
	if err != nil {
		return nil, err
	}
	r.shallow = map[plumbing.Hash]bool{}
	for _, h := range shallow {
		r.shallow[h] = true
	}
	return r, nil
}

// errDamaged is an object whose bytes do not hash to its name: a broken
// file, or one written to stand in for another.
var errDamaged = errors.New("gitread: this repository has a damaged object · fetch again")

// verified reads objects that hash to their names, each checked once.
type verified struct {
	*filesystem.Storage
	ok map[plumbing.Hash]bool
}

func (v *verified) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := v.Storage.EncodedObject(t, h)
	if err != nil || v.ok[h] {
		return o, err
	}
	rd, err := o.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()
	sum := plumbing.NewHasher(o.Type(), o.Size())
	if n, err := io.Copy(sum, rd); err != nil || n != o.Size() || sum.Sum() != h {
		return nil, errDamaged
	}
	v.ok[h] = true
	return o, nil
}

// validHead tells if gitDir's HEAD names a ref or a commit, without
// which git takes the folder for no repository.
func validHead(gitDir string) bool {
	b, err := readSmall(filepath.Join(gitDir, "HEAD"))
	head := strings.TrimSpace(string(b))
	if ref, ok := strings.CutPrefix(head, "ref:"); ok {
		return err == nil && strings.HasPrefix(strings.TrimSpace(ref), "refs/")
	}
	return err == nil && len(head) == 40 && isHex(head)
}

// inGitDir tells if the folder asked about is in a git folder, where
// there is no working tree.
func (r *repo) inGitDir() bool {
	for _, d := range []string{r.gitDir, r.common} {
		if r.cwd == d || strings.HasPrefix(r.cwd, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// discover walks up from dir to the folder that holds .git.
func discover(dir string) (top, gitDir string, err error) {
	for p := dir; ; p = filepath.Dir(p) {
		dot := filepath.Join(p, ".git")
		fi, err := os.Stat(dot)
		switch {
		case err == nil && fi.IsDir():
			gitDir, err := filepath.EvalSymlinks(dot)
			return p, gitDir, err
		case err == nil:
			b, err := readSmall(dot)
			if err != nil {
				return "", "", err
			}
			rest, ok := strings.CutPrefix(string(b), "gitdir: ")
			if !ok {
				return "", "", errNotRepo
			}
			target, err := pathIn(rest)
			if err != nil {
				return "", "", err
			}
			if gitDir, err = resolve(p, target); err != nil {
				return "", "", errNotRepo
			}
			return p, gitDir, nil
		case !errors.Is(err, os.ErrNotExist):
			return "", "", err
		}
		if filepath.Dir(p) == p {
			return "", "", ErrNoRepo
		}
	}
}

// pathIn is the path a .git file or a commondir names, read as git reads
// it: every byte but the CRs and LFs at its end. A path that still starts
// or ends with white space, or holds a line break, is refused: git takes
// the space as part of the name, which a reader that trims misreads.
func pathIn(b string) (string, error) {
	p := strings.TrimRight(b, "\r\n")
	if p == "" {
		return "", errNotRepo
	}
	if strings.TrimSpace(p) != p || strings.ContainsAny(p, "\r\n") {
		return "", errors.New("gitread: refused: the repository names its git folder with white space at an end")
	}
	return p, nil
}

// commonDir is the folder gitDir's worktrees share: the one its commondir
// file names, relative to gitDir, else gitDir itself.
func commonDir(gitDir string) (string, error) {
	b, err := readSmall(filepath.Join(gitDir, "commondir"))
	if errors.Is(err, os.ErrNotExist) {
		return gitDir, nil
	}
	if err != nil {
		return "", err
	}
	p, err := pathIn(string(b))
	if err != nil {
		return "", err
	}
	if p, err = resolve(gitDir, p); err != nil {
		return "", errNotRepo
	}
	return p, nil
}

// resolve is the path name gives relative to base, as git resolves a .git
// file's, a commondir's or core.worktree's: each link followed where it
// stands, so a ".." after a link leaves the link's target, not its text.
func resolve(base, name string) (string, error) {
	if !filepath.IsAbs(name) {
		name = base + string(filepath.Separator) + name
	}
	return filepath.EvalSymlinks(name)
}

// placed tells if the git folder is the checkout's, on the evidence git
// leaves, all paths resolved: its own .git; a linked worktree's, whose
// commondir holds it at worktrees/<name> and whose gitdir names this
// checkout's .git; a submodule's, under the .git/modules of a
// superproject, or of its linked worktree, that holds the checkout; or a
// git folder a .git file names that is no checkout's own .git, no
// worktree's and no module's (a .bare layout, --separate-git-dir), whose
// core.worktree open checks is the checkout.
func placed(top, gitDir, common string) bool {
	if common != gitDir {
		return filepath.Join(common, "worktrees", filepath.Base(gitDir)) == gitDir && worktreeTop(gitDir) == top
	}
	if gitDir == filepath.Join(top, ".git") {
		return true
	}
	for d := gitDir; filepath.Dir(d) != d; d = filepath.Dir(d) {
		if filepath.Base(filepath.Dir(d)) != "modules" {
			continue
		}
		super := filepath.Dir(filepath.Dir(d))
		superTop := ""
		switch {
		case filepath.Base(super) == ".git":
			superTop = filepath.Dir(super)
		case filepath.Base(filepath.Dir(super)) == "worktrees":
			superTop = worktreeTop(super)
		default:
			continue
		}
		return superTop != "" && superTop != top && within(superTop, top)
	}
	return filepath.Base(gitDir) != ".git" && filepath.Base(filepath.Dir(gitDir)) != "worktrees"
}

// worktreeTop is the checkout a linked worktree's git folder belongs to,
// as its gitdir file names that checkout's .git; "" when it names none.
func worktreeTop(gitDir string) string {
	b, err := readSmall(filepath.Join(gitDir, "gitdir"))
	if err != nil {
		return ""
	}
	p, err := pathIn(string(b))
	if err != nil {
		return ""
	}
	if p, err = resolve(gitDir, p); err != nil || filepath.Base(p) != ".git" {
		return ""
	}
	return filepath.Dir(p)
}

// within tells if path is dir or inside it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// refuse is an error when the repository's config asks for what the reader
// does not do: a lazy fetch of missing objects, a format or an extension
// it does not know, or sha256. It names no value from the config.
func refuse(c config) error {
	refused := func(why string) error { return errors.New("gitread: refused: the repository " + why) }
	if v, ok := c.get("core.repositoryformatversion"); ok {
		if n, err := strconv.Atoi(v); err != nil || n > 1 {
			return refused("has a format version the reader does not know")
		}
	}
	for _, kv := range c {
		section, rest, _ := strings.Cut(kv.key, ".")
		switch {
		case section == "extensions" && rest == "objectformat":
			if !strings.EqualFold(kv.value, "sha1") {
				return refused("hashes its objects with other than sha1")
			}
		case section == "extensions" && rest == "partialclone":
			return refused("is a partial clone, whose missing objects git fetches")
		case section == "extensions" && rest != "worktreeconfig":
			return refused("needs an extension the reader does not know")
		case section == "remote" && strings.HasSuffix(rest, ".promisor") && isTrue(kv.value, kv.blank):
			return refused("has a promisor remote, from which git fetches missing objects")
		}
	}
	return nil
}

// config is a git config, in the order of its files and lines. A key is
// its section and name in lower case, around its subsection as written.
type config []configValue

type configValue struct {
	key, value string
	blank      bool // the key has no "=": a true boolean
}

// readConfig reads the config file at path; none is an empty config.
func readConfig(path string) (config, error) {
	b, err := readSmall(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c config
	err = gcfg.ReadWithCallback(bytes.NewReader(b), func(section, sub, key, value string, blank bool) error {
		if key == "" {
			return nil
		}
		k := strings.ToLower(section)
		if sub != "" {
			k += "." + sub
		}
		c = append(c, configValue{key: k + "." + strings.ToLower(key), value: value, blank: blank})
		return nil
	})
	if err != nil {
		return nil, errors.New("gitread: cannot read the config of the repository")
	}
	return c, nil
}

// userConfig is the user's own config files, as git reads them before the
// repository's. One it cannot read is left out.
func userConfig() config {
	home, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	var c config
	for _, p := range []string{filepath.Join(xdg, "git", "config"), filepath.Join(home, ".gitconfig")} {
		if more, err := readConfig(p); err == nil {
			c = append(c, more...)
		}
	}
	return c
}

// normKey is key as config keys are kept.
func normKey(key string) string {
	i, j := strings.Index(key, "."), strings.LastIndex(key, ".")
	if i < 0 {
		return strings.ToLower(key)
	}
	return strings.ToLower(key[:i]) + key[i:j] + strings.ToLower(key[j:])
}

func (c config) getAll(key string) []string {
	key = normKey(key)
	var out []string
	for _, kv := range c {
		if kv.key == key {
			out = append(out, kv.value)
		}
	}
	return out
}

func (c config) get(key string) (string, bool) {
	all := c.getAll(key)
	if len(all) == 0 {
		return "", false
	}
	return all[len(all)-1], true
}

func (c config) bool(key string) (bool, bool) {
	key = normKey(key)
	for i := len(c) - 1; i >= 0; i-- {
		if c[i].key == key {
			return isTrue(c[i].value, c[i].blank), true
		}
	}
	return false, false
}

func isTrue(v string, blank bool) bool {
	switch strings.ToLower(v) {
	case "true", "yes", "on", "1":
		return true
	}
	return blank
}

// ruleFormats are git's rules for the full name of a short ref name.
var ruleFormats = []string{"%s", "refs/%s", "refs/tags/%s", "refs/heads/%s", "refs/remotes/%s", "refs/remotes/%s/HEAD"}

// ref is the commit-or-other object name resolves to as a ref, by git's
// rules for a short name.
func (r *repo) ref(name string) (plumbing.Hash, bool) {
	if !validRefName(name, true) && name != "HEAD" {
		return plumbing.ZeroHash, false
	}
	for _, f := range ruleFormats {
		if ref, err := r.resolveRef(plumbing.ReferenceName(fmt.Sprintf(f, name))); err == nil {
			return ref.Hash(), true
		}
	}
	return plumbing.ZeroHash, false
}

// resolveRef follows a symbolic ref to the ref it names.
func (r *repo) resolveRef(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	for range 10 {
		ref, err := r.st.Reference(name)
		if err != nil {
			return nil, err
		}
		if ref.Type() != plumbing.SymbolicReference {
			return ref, nil
		}
		name = ref.Target()
	}
	return nil, errors.New("gitread: a symbolic ref loops")
}

// errUnknown is a revision that names nothing.
var errUnknown = errors.New("gitread: unknown revision")

// rev is the object spec names: a full hash, or a ref, with ^{commit} to
// peel it to its commit.
func (r *repo) rev(spec string) (plumbing.Hash, error) {
	name, peel := strings.CutSuffix(spec, "^{commit}")
	if name == "@" {
		name = "HEAD"
	}
	var h plumbing.Hash
	if len(name) == 40 && isHex(name) {
		h = plumbing.NewHash(name)
		if r.st.HasEncodedObject(h) != nil {
			return h, errUnknown
		}
	} else if found, ok := r.ref(name); ok {
		h = found
	} else {
		return h, errUnknown
	}
	if peel {
		return r.peel(h)
	}
	return h, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// peel is the commit h is or a tag of it points to.
func (r *repo) peel(h plumbing.Hash) (plumbing.Hash, error) {
	for range 10 {
		o, err := r.st.EncodedObject(plumbing.AnyObject, h)
		if err != nil {
			return h, errUnknown
		}
		switch o.Type() {
		case plumbing.CommitObject:
			return h, nil
		case plumbing.TagObject:
			t, err := object.DecodeTag(r.st, o)
			if err != nil {
				return h, err
			}
			h = t.Target
		default:
			return h, errors.New("gitread: not a commit")
		}
	}
	return h, errors.New("gitread: a tag chain too long")
}

// short is ref's shortest name that names no other ref: strict checks
// every rule, as git does when ambiguous refs warn, else only the rules
// before the one that matched.
func (r *repo) short(ref string, strict bool) string {
	for i := len(ruleFormats) - 1; i > 0; i-- {
		pre, suf, _ := strings.Cut(ruleFormats[i], "%s")
		s, ok := strings.CutPrefix(ref, pre)
		if !ok {
			continue
		}
		if s, ok = strings.CutSuffix(s, suf); !ok || s == "" {
			continue
		}
		ambiguous := false
		for j := range ruleFormats {
			if j == i || !strict && j > i {
				continue
			}
			if r.exists(fmt.Sprintf(ruleFormats[j], s)) {
				ambiguous = true
				break
			}
		}
		if !ambiguous {
			return s
		}
	}
	return ref
}

// exists says whether a ref has this full name. go-git reads all of
// packed-refs for each name it finds no loose file for, so one listing
// answers for every name under refs/, and a name outside refs/, which git
// never packs, is asked for only when its file is there.
func (r *repo) exists(name string) bool {
	if strings.HasPrefix(name, "refs/") {
		if r.names == nil && !r.noNames {
			r.names, r.noNames = r.refNames()
		}
		if !r.noNames {
			return r.names[name]
		}
	} else if _, err := r.st.Filesystem().Stat(name); err != nil {
		return false
	}
	_, err := r.st.Reference(plumbing.ReferenceName(name))
	return err == nil
}

func (r *repo) refNames() (names map[string]bool, failed bool) {
	iter, err := r.st.IterReferences()
	if err != nil {
		return nil, true
	}
	names = map[string]bool{}
	err = iter.ForEach(func(ref *plumbing.Reference) error {
		names[ref.Name().String()] = true
		return r.ctx.Err()
	})
	return names, err != nil
}

// commit is the commit h, read once.
func (r *repo) commit(h plumbing.Hash) (*object.Commit, error) {
	if c, ok := r.commits[h]; ok {
		return c, nil
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	c, err := object.GetCommit(r.st, h)
	if err != nil {
		return nil, fmt.Errorf("gitread: cannot read commit %s: %w", h, err)
	}
	r.commits[h] = c
	return c, nil
}

// parents are c's parents, none past the edge of a shallow clone. No
// graft or replace ref changes them.
func (r *repo) parents(c *object.Commit) []plumbing.Hash {
	if r.shallow[c.Hash] {
		return nil
	}
	return c.ParentHashes
}

// head is the ref HEAD names, "" when it is detached.
func (r *repo) head() (target string, hash plumbing.Hash, err error) {
	ref, err := r.st.Reference(plumbing.HEAD)
	if err != nil {
		return "", hash, err
	}
	if ref.Type() != plumbing.SymbolicReference {
		return "", ref.Hash(), nil
	}
	if to, err := r.resolveRef(ref.Target()); err == nil {
		hash = to.Hash()
	}
	return ref.Target().String(), hash, nil
}

func abbrev(h plumbing.Hash) string { return h.String()[:7] }
