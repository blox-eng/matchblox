package gitread

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// errNo is git's plain no: an exit status of 1 with nothing to print.
var errNo = errors.New("gitread: no")

// ErrNoRemote is the answer for a remote the repository does not have.
var ErrNoRemote = errors.New("gitread: no such remote")

// refInfo is one ref: its name, the object it resolves to, and the ref a
// symbolic one names.
type refInfo struct {
	name, symref string
	hash         plumbing.Hash
}

// refs are the refs under each prefix (all when none), sorted by name. A
// symbolic ref that names nothing is left out, as git leaves it.
func (r *repo) refs(prefixes ...string) ([]refInfo, error) {
	iter, err := r.st.IterReferences()
	if err != nil {
		return nil, err
	}
	var out []refInfo
	err = iter.ForEach(func(ref *plumbing.Reference) error {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		name := ref.Name().String()
		if !strings.HasPrefix(name, "refs/") || len(prefixes) > 0 && !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			return nil
		}
		info := refInfo{name: name, hash: ref.Hash()}
		if ref.Type() == plumbing.SymbolicReference {
			to, err := r.resolveRef(ref.Name())
			if err != nil {
				return nil
			}
			info.symref, info.hash = ref.Target().String(), to.Hash()
		}
		out = append(out, info)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b refInfo) int { return strings.Compare(a.name, b.name) })
	return slices.CompactFunc(out, func(a, b refInfo) bool { return a.name == b.name }), r.ctx.Err()
}

func revParse(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "--verify", "--quiet", "-q", flagValue, "--path-format", flagPos,
		[]string{"--show-toplevel", "--is-inside-work-tree", "--git-dir", "--git-common-dir", "--abbrev-ref"}))
	if err != nil {
		return err
	}
	absolute := f.on["--path-format"] == "absolute"
	if v, ok := f.on["--path-format"]; ok && v != "absolute" {
		return unsupported("--path-format=" + v)
	}
	if f.has("--verify") {
		if len(f.pos) != 1 {
			return errors.New("gitread: rev-parse --verify needs one revision")
		}
		h, err := r.rev(f.pos[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(out, h)
		return nil
	}
	abbrevRef := false
	for _, a := range f.pos {
		switch a {
		case "--show-toplevel":
			if r.inGitDir() {
				return errors.New("gitread: inside a git folder there is no working tree")
			}
			fmt.Fprintln(out, r.top)
		case "--is-inside-work-tree":
			fmt.Fprintln(out, !r.inGitDir())
		case "--git-dir":
			switch {
			case absolute || r.cwd != r.top || r.gitDir != filepath.Join(r.top, ".git"):
				fmt.Fprintln(out, r.gitDir)
			default:
				fmt.Fprintln(out, ".git")
			}
		case "--git-common-dir":
			rel, err := filepath.Rel(r.cwd, r.common)
			if absolute || err != nil || r.common != filepath.Join(r.top, ".git") {
				rel = r.common
			}
			fmt.Fprintln(out, rel)
		case "--abbrev-ref":
			abbrevRef = true
		default:
			if !abbrevRef {
				h, err := r.rev(a)
				if err != nil {
					return err
				}
				fmt.Fprintln(out, h)
				continue
			}
			name := a
			if a == "HEAD" || a == "@" {
				target, h, err := r.head()
				switch {
				case err != nil || h.IsZero():
					return errUnknown
				case target == "":
					fmt.Fprintln(out, "HEAD")
					continue
				}
				name = target
			} else if _, err := r.rev(a); err != nil {
				return err
			} else if !strings.HasPrefix(a, "refs/") {
				fmt.Fprintln(out, a)
				continue
			}
			fmt.Fprintln(out, r.short(name, true))
		}
	}
	return nil
}

// walkFlags are the flags rev-list and log share.
var walkFlags = []any{flagBool, "--ignore-missing", "--topo-order", "--ancestry-path", "--reverse",
	flagValue, []string{"--max-count", "-n", "--max-parents"}, flagPos, []string{"--not", "--branches", "--tags"}}

func (r *repo) walkOf(f flags) (walk, error) {
	var w walk
	for _, k := range []string{"--max-count", "-n"} {
		if v, ok := f.on[k]; ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return w, unsupported(k + " " + v)
			}
			w.max = n
		}
	}
	if v, ok := f.on["--max-parents"]; ok {
		if v != "0" {
			return w, unsupported("--max-parents=" + v)
		}
		w.roots = true
	}
	w.topo, w.ancestry, w.reverse = f.has("--topo-order"), f.has("--ancestry-path"), f.has("--reverse")
	if len(f.paths) > 0 {
		return w, unsupported("a path limit")
	}
	return w, r.revs(&w, f.pos, f.has("--ignore-missing"))
}

func revListCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(append(slices.Clone(walkFlags), flagBool, "--count")...))
	if err != nil {
		return err
	}
	w, err := r.walkOf(f)
	if err != nil {
		return err
	}
	list, err := r.run(w)
	if err != nil {
		return err
	}
	if f.has("--count") {
		fmt.Fprintln(out, len(list))
		return nil
	}
	for _, c := range list {
		fmt.Fprintln(out, c.Hash)
	}
	return nil
}

func logCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(append(slices.Clone(walkFlags), flagBool, "--oneline", flagValue, "--format")...))
	if err != nil {
		return err
	}
	format, ok := f.on["--format"]
	switch {
	case f.has("--oneline") && !ok:
		format = "%h %s"
	case !ok:
		return unsupported("log without --format or --oneline")
	}
	w, err := r.walkOf(f)
	if err != nil {
		return err
	}
	if len(w.pos) == 0 && len(f.pos) == 0 {
		h, err := r.rev("HEAD^{commit}")
		if err != nil {
			return err
		}
		w.pos = append(w.pos, h)
	}
	list, err := r.run(w)
	if err != nil {
		return err
	}
	for _, c := range list {
		line, err := expand(format, c, "")
		if err != nil {
			return err
		}
		out.WriteString(line + "\n")
	}
	return nil
}

// expand fills a --format of %H, %h, %s, %gs and %x00.
func expand(format string, c *object.Commit, reflogSubject string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			b.WriteByte(format[i])
			continue
		}
		rest := format[i+1:]
		switch {
		case strings.HasPrefix(rest, "H"):
			b.WriteString(c.Hash.String())
		case strings.HasPrefix(rest, "h"):
			b.WriteString(abbrev(c.Hash))
		case strings.HasPrefix(rest, "s"):
			b.WriteString(subject(c.Message))
		case strings.HasPrefix(rest, "gs"):
			b.WriteString(reflogSubject)
			i++
		case strings.HasPrefix(rest, "x00"):
			b.WriteByte(0)
			i += 2
		default:
			return "", unsupported("format " + format)
		}
		i++
	}
	return b.String(), nil
}

// subject is a message's first paragraph, its lines joined by spaces.
func subject(msg string) string {
	var lines []string
	for l := range strings.SplitSeq(strings.TrimLeft(msg, "\n"), "\n") {
		l = strings.TrimRight(l, " \t\r\n\v\f")
		if l == "" {
			break
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, " ")
}

// reflog is ref's reflog, newest first: each entry's new hash and message.
func (r *repo) reflog(ref string) ([][2]string, error) {
	dir := r.common
	if !strings.HasPrefix(ref, "refs/") {
		dir = r.gitDir
	}
	if !validRefName(ref, true) {
		return nil, errUnknown
	}
	b, err := readSmall(filepath.Join(dir, "logs", filepath.FromSlash(ref)))
	if err != nil {
		return nil, errUnknown
	}
	var out [][2]string
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		head, msg, _ := strings.Cut(s.Text(), "\t")
		fields := strings.Fields(head)
		if len(fields) < 2 || len(fields[1]) != 40 {
			continue
		}
		out = append(out, [2]string{fields[1], msg})
	}
	slices.Reverse(out)
	return out, nil
}

func reflogCmd(r *repo, out *bytes.Buffer, args []string) error {
	if len(args) > 0 && args[0] == "show" {
		args = args[1:]
	}
	f, err := parse(args, spec(flagValue, "--format", "-n"))
	if err != nil {
		return err
	}
	if len(f.pos) != 1 || len(f.paths) > 0 {
		return unsupported("reflog of other than one ref")
	}
	ref := f.pos[0]
	if ref != "HEAD" && !strings.HasPrefix(ref, "refs/") {
		return unsupported("reflog of a short ref name")
	}
	entries, err := r.reflog(ref)
	if err != nil {
		return err
	}
	max := len(entries)
	if v, ok := f.on["-n"]; ok {
		if max, err = strconv.Atoi(v); err != nil {
			return unsupported("-n " + v)
		}
	}
	format, ok := f.on["--format"]
	if !ok {
		return unsupported("reflog without --format")
	}
	for _, e := range entries[:min(max, len(entries))] {
		h := plumbing.NewHash(e[0])
		c := &object.Commit{Hash: h}
		if strings.Contains(format, "%s") || strings.Contains(format, "%h") {
			if c, err = r.commit(h); err != nil {
				return err
			}
		}
		line, err := expand(format, c, e[1])
		if err != nil {
			return err
		}
		out.WriteString(line + "\n")
	}
	return nil
}

func forEachRef(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagValue, "--format", "--count", "--contains"))
	if err != nil {
		return err
	}
	refs, err := r.refs(f.pos...)
	if err != nil {
		return err
	}
	count := len(refs)
	if v, ok := f.on["--count"]; ok {
		if count, err = strconv.Atoi(v); err != nil {
			return unsupported("--count " + v)
		}
	}
	var contains plumbing.Hash
	if v, ok := f.on["--contains"]; ok {
		if contains, err = r.rev(v + "^{commit}"); err != nil {
			return err
		}
	}
	format, ok := f.on["--format"]
	if !ok {
		return unsupported("for-each-ref without --format")
	}
	for _, ref := range refs {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if count == 0 {
			break
		}
		if !contains.IsZero() {
			h, err := r.peel(ref.hash)
			if err != nil {
				continue
			}
			if ok, err := r.isAncestor(contains, h); err != nil {
				return err
			} else if !ok {
				continue
			}
		}
		if err := r.writeRef(out, format, ref); err != nil {
			return err
		}
		count--
	}
	return r.ctx.Err()
}

// A ref name can itself contain a format atom such as %(symref).
func (r *repo) writeRef(out *bytes.Buffer, format string, ref refInfo) error {
	for rest := format; rest != ""; {
		text, after, found := strings.Cut(rest, "%(")
		out.WriteString(text)
		if !found {
			break
		}
		atom, tail, closed := strings.Cut(after, ")")
		if !closed {
			return unsupported("format " + format)
		}
		switch atom {
		case "objectname":
			out.WriteString(ref.hash.String())
		case "refname":
			out.WriteString(ref.name)
		case "refname:short":
			out.WriteString(r.short(ref.name, true))
		case "symref":
			out.WriteString(ref.symref)
		default:
			return unsupported("format " + format)
		}
		rest = tail
	}
	out.WriteByte('\n')
	return nil
}

// branchCmd answers git branch --format=%(refname:short) --merged <rev>.
func branchCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagValue, "--format", "--merged"))
	if err != nil {
		return err
	}
	if f.on["--format"] != "%(refname:short)" || !f.has("--merged") || len(f.pos) > 0 {
		return unsupported("branch other than --format=%(refname:short) --merged")
	}
	into, err := r.rev(f.on["--merged"] + "^{commit}")
	if err != nil {
		return err
	}
	merged := func(h plumbing.Hash) (bool, error) {
		h, err := r.peel(h)
		if err != nil {
			return false, nil
		}
		return r.isAncestor(h, into)
	}
	if target, h, err := r.head(); err == nil && target == "" {
		if ok, err := merged(h); err != nil {
			return err
		} else if ok {
			fmt.Fprintf(out, "(HEAD detached at %s)\n", abbrev(h))
		}
	}
	refs, err := r.refs("refs/heads/")
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if ok, err := merged(ref.hash); err != nil {
			return err
		} else if ok {
			fmt.Fprintln(out, r.short(ref.name, true))
		}
	}
	return nil
}

func symbolicRef(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "--short", "--quiet", "-q"))
	if err != nil {
		return err
	}
	if len(f.pos) != 1 {
		return unsupported("symbolic-ref other than a read of one ref")
	}
	ref, err := r.st.Reference(plumbing.ReferenceName(f.pos[0]))
	if err != nil || ref.Type() != plumbing.SymbolicReference {
		return errNo
	}
	target := ref.Target().String()
	if f.has("--short") {
		target = r.short(target, false)
	}
	fmt.Fprintln(out, target)
	return nil
}

func configCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "--get", "--get-all", "--path"))
	if err != nil {
		return err
	}
	if len(f.pos) != 1 || len(f.paths) > 0 {
		return unsupported("config other than a read of one key")
	}
	values := r.all.getAll(f.pos[0])
	if len(values) == 0 {
		return errNo
	}
	if !f.has("--get-all") {
		values = values[len(values)-1:]
	}
	for _, v := range values {
		if f.has("--path") {
			v = expandHome(v)
		}
		fmt.Fprintln(out, v)
	}
	return nil
}

// remoteURLs are a remote's fetch and push urls, rewritten by the
// url.<base>.insteadOf and pushInsteadOf rules as git rewrites them.
func (r *repo) remoteURLs(name string) (fetch, push []string) {
	rewrite := func(url, kind string) (string, bool) {
		best, to := 0, ""
		for _, kv := range r.all {
			base, ok := strings.CutSuffix(kv.key, "."+kind)
			if !ok || !strings.HasPrefix(base, "url.") {
				continue
			}
			if strings.HasPrefix(url, kv.value) && len(kv.value) > best {
				best, to = len(kv.value), strings.TrimPrefix(base, "url.")+url[len(kv.value):]
			}
		}
		return to, best > 0
	}
	for _, u := range r.all.getAll("remote." + name + ".url") {
		if to, ok := rewrite(u, "insteadof"); ok {
			fetch = append(fetch, to)
		} else {
			fetch = append(fetch, u)
		}
		if to, ok := rewrite(u, "pushinsteadof"); ok {
			push = append(push, to)
		}
	}
	for _, u := range r.all.getAll("remote." + name + ".pushurl") {
		if to, ok := rewrite(u, "insteadof"); ok {
			u = to
		}
		push = append(push, u)
	}
	if len(push) == 0 {
		push = fetch
	}
	return fetch, push
}

// remotes are the names of the remotes the config has, sorted.
func (r *repo) remotes() []string {
	var names []string
	for _, kv := range r.all {
		if rest, ok := strings.CutPrefix(kv.key, "remote."); ok {
			if name, ok := strings.CutSuffix(rest, ".url"); ok && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func remoteCmd(r *repo, out *bytes.Buffer, args []string) error {
	switch {
	case len(args) == 1 && args[0] == "-v":
		for _, name := range r.remotes() {
			fetch, push := r.remoteURLs(name)
			if len(fetch) > 0 {
				fmt.Fprintf(out, "%s\t%s (fetch)\n", name, fetch[0])
			}
			for _, u := range push {
				fmt.Fprintf(out, "%s\t%s (push)\n", name, u)
			}
		}
		return nil
	case len(args) == 2 && args[0] == "get-url":
		fetch, _ := r.remoteURLs(args[1])
		if len(fetch) == 0 {
			return ErrNoRemote
		}
		fmt.Fprintln(out, fetch[0])
		return nil
	}
	return unsupported("remote other than -v or get-url")
}

// worktreeCmd answers git worktree list --porcelain.
func worktreeCmd(r *repo, out *bytes.Buffer, args []string) error {
	if !slices.Equal(args, []string{"list", "--porcelain"}) {
		return unsupported("worktree other than list --porcelain")
	}
	head := func(gitDir string) string {
		b, err := readSmall(filepath.Join(gitDir, "HEAD"))
		if err != nil {
			return "HEAD " + plumbing.ZeroHash.String() + "\n"
		}
		s := strings.TrimSpace(string(b))
		if target, ok := strings.CutPrefix(s, "ref: "); ok {
			h := plumbing.ZeroHash
			if ref, err := r.resolveRef(plumbing.ReferenceName(target)); err == nil {
				h = ref.Hash()
			}
			return "HEAD " + h.String() + "\nbranch " + target + "\n"
		}
		return "HEAD " + s + "\ndetached\n"
	}
	main := filepath.Dir(r.common)
	if real, err := filepath.EvalSymlinks(main); err == nil {
		main = real
	}
	fmt.Fprintf(out, "worktree %s\n%s\n", main, head(r.common))
	entries, err := os.ReadDir(filepath.Join(r.common, "worktrees"))
	if err != nil {
		return nil
	}
	for _, e := range entries {
		dir := filepath.Join(r.common, "worktrees", e.Name())
		b, err := readSmall(filepath.Join(dir, "gitdir"))
		if err != nil {
			continue
		}
		gitFile := strings.TrimSpace(string(b))
		fmt.Fprintf(out, "worktree %s\n%s", strings.TrimSuffix(gitFile, "/.git"), head(dir))
		if why, err := readSmall(filepath.Join(dir, "locked")); err == nil {
			fmt.Fprintln(out, strings.TrimSpace("locked "+strings.TrimSpace(string(why))))
		}
		if _, err := os.Stat(gitFile); err != nil {
			fmt.Fprintln(out, "prunable gitdir file points to non-existent location")
		}
		out.WriteString("\n")
	}
	return nil
}

func mergeBaseCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "--is-ancestor"))
	if err != nil {
		return err
	}
	if len(f.pos) != 2 || len(f.paths) > 0 {
		return unsupported("merge-base of other than two commits")
	}
	a, err := r.rev(f.pos[0] + "^{commit}")
	if err != nil {
		return err
	}
	b, err := r.rev(f.pos[1] + "^{commit}")
	if err != nil {
		return err
	}
	if f.has("--is-ancestor") {
		if ok, err := r.isAncestor(a, b); err != nil || !ok {
			return orErr(err, errNo)
		}
		return nil
	}
	bases, err := r.mergeBases(a, b)
	if err != nil || len(bases) == 0 {
		return orErr(err, errNo)
	}
	fmt.Fprintln(out, bases[0])
	return nil
}

func orErr(err, or error) error {
	if err != nil {
		return err
	}
	return or
}

// catFile answers git cat-file -e: no error when the object is there.
func catFile(r *repo, _ *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "-e"))
	if err != nil {
		return err
	}
	if !f.has("-e") || len(f.pos) != 1 {
		return unsupported("cat-file other than -e")
	}
	_, err = r.rev(f.pos[0])
	return err
}

// checkRefFormat answers git check-ref-format --branch.
func checkRefFormat(out *bytes.Buffer, args []string) error {
	if len(args) != 2 || args[0] != "--branch" {
		return unsupported("check-ref-format other than --branch")
	}
	name := args[1]
	if strings.HasPrefix(name, "-") || name == "HEAD" || !validRefName("refs/heads/"+name, false) {
		return errNo
	}
	fmt.Fprintln(out, name)
	return nil
}

// validRefName is git's check-ref-format, of a name with more than one
// level unless oneLevel.
func validRefName(name string, oneLevel bool) bool {
	if name == "" || name == "@" || strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") ||
		strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.Contains(name, "//") || strings.HasPrefix(name, "/") {
		return false
	}
	if !oneLevel && !strings.Contains(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	for _, c := range name {
		if c < 0x20 || c == 0x7f || strings.ContainsRune(" ~^:?*[\\", c) {
			return false
		}
	}
	return true
}

// status is each changed path's two letters, as git status has them: the
// index against HEAD, then the working tree against the index.
type statusLine struct {
	xy   string
	path string
}

func (r *repo) status(w *worktree) ([]statusLine, error) {
	_, headHash, _ := r.head()
	headFiles, err := r.treeFiles(headHash)
	if err != nil {
		return nil, err
	}
	stages := map[string]int{}
	var out []statusLine
	for _, e := range w.idx.Entries {
		if e.Stage != 0 {
			stages[e.Name] |= 1 << (e.Stage - 1)
		}
	}
	inIndex := map[string]bool{}
	for _, e := range w.idx.Entries {
		if inIndex[e.Name] {
			continue
		}
		inIndex[e.Name] = true
		if s := stages[e.Name]; s != 0 {
			out = append(out, statusLine{map[int]string{1: "DD", 2: "AU", 3: "UD", 4: "UA", 5: "DU", 6: "AA", 7: "UU"}[s], e.Name})
			continue
		}
		x, y := byte(' '), byte(' ')
		if h, ok := headFiles[e.Name]; !ok && !e.IntentToAdd {
			x = 'A'
		} else if ok && (h.hash != e.Hash || h.mode != e.Mode) {
			x = 'M'
		}
		switch f, ok, err := w.read(e.Name, e); {
		case err != nil:
			return nil, err
		case e.IntentToAdd:
			y = 'A'
		case e.SkipWorktree:
		case !ok:
			y = 'D'
		case (pair{from: &file{mode: e.Mode}, to: &f}).typeChanged():
			y = 'T'
		case f.hash != e.Hash || f.mode != e.Mode:
			y = 'M'
		}
		if x != ' ' || y != ' ' {
			out = append(out, statusLine{string([]byte{x, y}), e.Name})
		}
	}
	for p := range headFiles {
		if !inIndex[p] {
			out = append(out, statusLine{"D ", p})
		}
	}
	slices.SortFunc(out, func(a, b statusLine) int { return strings.Compare(a.path, b.path) })
	return out, nil
}

func statusCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "-z", "--no-renames", "--short", "--branch", flagValue, "--porcelain", "--untracked-files"))
	if err != nil {
		return err
	}
	porcelain := f.has("--porcelain")
	if v, ok := f.on["--porcelain"]; ok && v != "v1" || !porcelain && !f.has("--short") || len(f.pos)+len(f.paths) > 0 {
		return unsupported("status other than --porcelain=v1 or --short")
	}
	if v, ok := f.on["--untracked-files"]; ok && v != "normal" {
		return unsupported("--untracked-files=" + v)
	}
	w, err := r.worktree()
	if err != nil {
		return err
	}
	defer w.close()
	lines, err := r.status(w)
	if err != nil {
		return err
	}
	untracked, err := w.untracked(true)
	if err != nil {
		return err
	}
	for _, p := range untracked {
		lines = append(lines, statusLine{"??", p})
	}
	if f.has("--branch") {
		if err := r.branchLine(out); err != nil {
			return err
		}
	}
	end := "\n"
	if f.has("-z") {
		end = "\x00"
	}
	for _, l := range lines {
		p := l.path
		if !porcelain {
			p = quote(r.relative(p), true)
		} else if !f.has("-z") {
			p = quote(p, true)
		}
		out.WriteString(l.xy + " " + p + end)
	}
	return nil
}

// relative is p, a path from the top, as a path from the folder asked about.
func (r *repo) relative(p string) string {
	rel, err := filepath.Rel(r.cwd, filepath.Join(r.top, filepath.FromSlash(p)))
	if err != nil {
		return p
	}
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(p, "/") {
		rel += "/"
	}
	return rel
}

// branchLine writes status --branch's "## " line: the branch, its upstream
// and how far apart they are.
func (r *repo) branchLine(out *bytes.Buffer) error {
	target, h, err := r.head()
	if err != nil {
		return err
	}
	branch, ok := strings.CutPrefix(target, "refs/heads/")
	switch {
	case target == "":
		out.WriteString("## HEAD (no branch)\n")
		return nil
	case h.IsZero():
		fmt.Fprintf(out, "## No commits yet on %s\n", branch)
		return nil
	case !ok:
		fmt.Fprintf(out, "## %s\n", target)
		return nil
	}
	up := r.upstream(branch)
	if up == "" {
		fmt.Fprintf(out, "## %s\n", branch)
		return nil
	}
	fmt.Fprintf(out, "## %s...%s", branch, r.short(up, false))
	uh, err := r.resolveRef(plumbing.ReferenceName(up))
	if err != nil {
		out.WriteString(" [gone]\n")
		return nil
	}
	count := func(pos, neg plumbing.Hash) (int, error) {
		list, err := r.run(walk{pos: []plumbing.Hash{pos}, neg: []plumbing.Hash{neg}})
		return len(list), err
	}
	ahead, err := count(h, uh.Hash())
	if err != nil {
		return err
	}
	behind, err := count(uh.Hash(), h)
	if err != nil {
		return err
	}
	var parts []string
	if ahead > 0 {
		parts = append(parts, fmt.Sprintf("ahead %d", ahead))
	}
	if behind > 0 {
		parts = append(parts, fmt.Sprintf("behind %d", behind))
	}
	if len(parts) > 0 {
		out.WriteString(" [" + strings.Join(parts, ", ") + "]")
	}
	out.WriteString("\n")
	return nil
}

// upstream is the ref branch's upstream is kept in, by its remote's
// fetch refspecs; "" when it has none.
func (r *repo) upstream(branch string) string {
	remote, _ := r.all.get("branch." + branch + ".remote")
	merge, _ := r.all.get("branch." + branch + ".merge")
	if remote == "" || merge == "" {
		return ""
	}
	if remote == "." {
		return merge
	}
	for _, spec := range r.all.getAll("remote." + remote + ".fetch") {
		src, dst, ok := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !ok {
			continue
		}
		if pre, suf, glob := strings.Cut(src, "*"); glob {
			if mid, ok := strings.CutPrefix(merge, pre); ok {
				if mid, ok = strings.CutSuffix(mid, suf); ok {
					return strings.Replace(dst, "*", mid, 1)
				}
			}
		} else if src == merge {
			return dst
		}
	}
	return ""
}

// lsFiles answers git ls-files --others --exclude-standard --full-name -z -- :/.
func lsFiles(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, "--others", "--exclude-standard", "-z", "--full-name"))
	if err != nil {
		return err
	}
	if !f.has("--others", "--exclude-standard", "-z", "--full-name") || len(f.on) != 4 || !slices.Equal(f.paths, []string{":/"}) || len(f.pos) > 0 {
		return unsupported("ls-files other than of the untracked files")
	}
	w, err := r.worktree()
	if err != nil {
		return err
	}
	defer w.close()
	paths, err := w.untracked(false)
	if err != nil {
		return err
	}
	for _, p := range paths {
		out.WriteString(p + "\x00")
	}
	return nil
}
