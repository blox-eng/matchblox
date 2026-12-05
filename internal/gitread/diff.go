package gitread

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/mattn/go-runewidth"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// pair is one file of a diff; a nil side is a file added or deleted.
type pair struct {
	oldPath, newPath string
	from, to         *file
	score            int // a rename's similarity, in percent
}

// sortPath is where git lists p: by its new name, or its old when deleted.
func (p pair) sortPath() string {
	if p.to == nil {
		return p.oldPath
	}
	return p.newPath
}

// pathspec keeps the paths ":(literal)" pathspecs name, relative to the
// folder asked about; ":/" and none keep all.
type pathspec []string

func (r *repo) pathspec(specs []string) (pathspec, error) {
	prefix, _ := filepath.Rel(r.top, r.cwd)
	prefix = filepath.ToSlash(prefix)
	var ps pathspec
	for _, s := range specs {
		switch lit, ok := strings.CutPrefix(s, ":(literal)"); {
		case s == ":/":
			return nil, nil
		case !ok:
			return nil, unsupported("a pathspec without :(literal)")
		default:
			p := path.Clean(path.Join(prefix, lit))
			if p == ".." || strings.HasPrefix(p, "../") {
				return nil, errors.New("gitread: a pathspec outside the repository")
			}
			ps = append(ps, p)
		}
	}
	return ps, nil
}

func (ps pathspec) keeps(p string) bool {
	if len(ps) == 0 {
		return true
	}
	for _, s := range ps {
		if s == "." || p == s || strings.HasPrefix(p, s+"/") {
			return true
		}
	}
	return false
}

// treePairs are the files that differ from commit a to commit b, renames
// found among those ps keeps.
func (r *repo) treePairs(a, b plumbing.Hash, ps pathspec, renames bool) ([]pair, error) {
	tree := func(h plumbing.Hash) (*object.Tree, error) {
		c, err := r.commit(h)
		if err != nil {
			return nil, err
		}
		return c.Tree()
	}
	ta, err := tree(a)
	if err != nil {
		return nil, err
	}
	tb, err := tree(b)
	if err != nil {
		return nil, err
	}
	changes, err := object.DiffTreeWithOptions(r.ctx, ta, tb, &object.DiffTreeOptions{})
	if err != nil {
		return nil, err
	}
	changes = slices.DeleteFunc(changes, func(c *object.Change) bool {
		return !ps.keeps(c.From.Name) && !ps.keeps(c.To.Name)
	})
	if renames {
		if changes, err = object.DetectRenames(changes, &object.DiffTreeOptions{DetectRenames: true, RenameScore: 50, RenameLimit: 1000}); err != nil {
			return nil, err
		}
	}
	var out []pair
	for _, c := range changes {
		p := pair{oldPath: c.From.Name, newPath: c.To.Name}
		if c.From.Name != "" {
			p.from = &file{mode: c.From.TreeEntry.Mode, hash: c.From.TreeEntry.Hash}
		} else {
			p.oldPath = c.To.Name
		}
		if c.To.Name != "" {
			p.to = &file{mode: c.To.TreeEntry.Mode, hash: c.To.TreeEntry.Hash}
		} else {
			p.newPath = c.From.Name
		}
		if p.from != nil && p.to != nil && p.oldPath != p.newPath {
			if p.score, err = r.similarity(p); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(x, y pair) int { return strings.Compare(x.sortPath(), y.sortPath()) })
	return out, nil
}

// side is one side of a diff by path, read on demand.
type side struct {
	paths []string
	get   func(p string) (*file, error)
}

func mapSide(m map[string]file) side {
	s := side{get: func(p string) (*file, error) {
		if f, ok := m[p]; ok {
			return &f, nil
		}
		return nil, nil
	}}
	for p := range m {
		s.paths = append(s.paths, p)
	}
	return s
}

// worktreeSide is the working tree's tracked files, as the index names
// them; same is the commit's files, to trust an entry's stat data.
func (w *worktree) side(same map[string]file) side {
	entries := w.stage0()
	s := side{get: func(p string) (*file, error) {
		e := entries[p]
		if e == nil {
			return nil, nil
		}
		if f, ok := same[p]; ok && f.hash == e.Hash && f.mode == e.Mode {
			if fi, err := w.root.Lstat(p); err == nil && !w.underLink(p) && w.statClean(e, fi) {
				return &f, nil
			}
		}
		f, ok, err := w.read(p, e)
		if err != nil || !ok {
			return nil, err
		}
		return &f, nil
	}}
	for p := range entries {
		s.paths = append(s.paths, p)
	}
	return s
}

// indexSide is the index's files of no conflict.
func (w *worktree) indexSide() side {
	m := map[string]file{}
	for p, e := range w.stage0() {
		if !e.IntentToAdd {
			m[p] = file{mode: e.Mode, hash: e.Hash}
		}
	}
	return mapSide(m)
}

// sidePairs are the files that differ from a to b, renames found when
// asked.
func (r *repo) sidePairs(a, b side, ps pathspec, renames bool) ([]pair, error) {
	paths := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(a.paths), b.paths...))))
	var out []pair
	for _, p := range paths {
		if !ps.keeps(p) {
			continue
		}
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		from, err := a.get(p)
		if err != nil {
			return nil, err
		}
		to, err := b.get(p)
		if err != nil {
			return nil, err
		}
		if from == nil && to == nil || from != nil && to != nil && from.hash == to.hash && from.mode == to.mode {
			continue
		}
		out = append(out, pair{oldPath: p, newPath: p, from: from, to: to})
	}
	if !renames {
		return out, nil
	}
	return r.findRenames(out)
}

// renameLimit is the most deleted or added files whose content the
// search for renames compares, as git's diff.renameLimit bounds it.
const renameLimit = 1000

// findRenames joins a deleted file and an added one into a rename: the
// same content first, then the most alike when they keep half or more,
// as git's -M does.
func (r *repo) findRenames(pairs []pair) ([]pair, error) {
	var gone, added []int
	for i, p := range pairs {
		switch {
		case p.to == nil && p.from.mode != filemode.Submodule:
			gone = append(gone, i)
		case p.from == nil && p.to.mode != filemode.Submodule:
			added = append(added, i)
		}
	}
	if len(gone) == 0 || len(added) == 0 {
		return pairs, nil
	}
	taken := map[int]bool{}
	join := func(g, a, score int) {
		pairs[a].oldPath, pairs[a].from, pairs[a].score = pairs[g].oldPath, pairs[g].from, score
		taken[g], taken[a] = true, true
	}
	for _, a := range added {
		for _, g := range gone {
			if !taken[g] && pairs[g].from.hash == pairs[a].to.hash {
				join(g, a, 100)
				break
			}
		}
	}
	if len(gone) <= renameLimit && len(added) <= renameLimit {
		for _, a := range added {
			best, score := -1, 49
			for _, g := range gone {
				if taken[g] || taken[a] {
					continue
				}
				if err := r.ctx.Err(); err != nil {
					return nil, err
				}
				n, err := r.similarity(pair{from: pairs[g].from, to: pairs[a].to})
				if err != nil {
					return nil, err
				}
				if n > score {
					best, score = g, n
				}
			}
			if best >= 0 {
				join(best, a, score)
			}
		}
	}
	out := make([]pair, 0, len(pairs))
	for i, p := range pairs {
		if !taken[i] || p.to != nil {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y pair) int { return strings.Compare(x.sortPath(), y.sortPath()) })
	return out, nil
}

// content is f's bytes: a submodule's is the line git shows for it. A
// blob or file past maxBlob is errUnread, never read. A blob is read and
// counted once per command, however many renames compare it.
func (r *repo) content(f *file) ([]byte, error) {
	switch {
	case f == nil:
		return nil, nil
	case f.unread:
		return nil, errUnread
	case f.data != nil:
		return f.data, nil
	case f.mode == filemode.Submodule:
		return []byte("Subproject commit " + f.hash.String() + "\n"), nil
	case f.hash == emptyBlob:
		return nil, nil
	}
	if b, ok := r.blobs[f.hash]; ok {
		return b, nil
	}
	size, err := r.st.EncodedObjectSize(f.hash)
	if err != nil {
		return nil, fmt.Errorf("gitread: cannot read blob %s: %w", f.hash, err)
	}
	if size > maxBlob {
		f.unread, f.size = true, size
		return nil, errUnread
	}
	if err := r.take(size); err != nil {
		return nil, err
	}
	o, err := r.st.EncodedObject(plumbing.BlobObject, f.hash)
	if err != nil {
		return nil, fmt.Errorf("gitread: cannot read blob %s: %w", f.hash, err)
	}
	rd, err := o.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()
	b, err := io.ReadAll(rd)
	if err == nil {
		r.blobs[f.hash] = b
	}
	return b, err
}

var emptyBlob = plumbing.ComputeHash(plumbing.BlobObject, nil)

func isBinary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

// line is one line of a line diff: ' ', '-' or '+', and its text with its
// newline, if it has one.
type line struct {
	op   byte
	text string
}

// lineDiff is the line diff of a and b, coarser past budget.
func lineDiff(a, b []byte, budget time.Duration) []line {
	var out []line
	for _, d := range diff.DoWithTimeout(string(a), string(b), budget) {
		op := map[diffmatchpatch.Operation]byte{diffmatchpatch.DiffEqual: ' ', diffmatchpatch.DiffDelete: '-', diffmatchpatch.DiffInsert: '+'}[d.Type]
		for t := d.Text; t != ""; {
			i := strings.IndexByte(t, '\n') + 1
			if i == 0 {
				i = len(t)
			}
			out = append(out, line{op, t[:i]})
			t = t[i:]
		}
	}
	return out
}

// counted is a pair with its contents read and its lines counted.
type counted struct {
	pair
	old, new     []byte
	lines        []line
	binary       bool
	added, freed int // lines added and deleted; bytes when binary
}

func (r *repo) count(p pair) (counted, error) {
	c := counted{pair: p}
	old, oerr := r.content(p.from)
	new, nerr := r.content(p.to)
	if errors.Is(oerr, errUnread) || errors.Is(nerr, errUnread) { // shown as git shows a big file
		c.binary = true
		c.added, c.freed = r.size(p.to, new), r.size(p.from, old)
		return c, nil
	}
	if err := cmp.Or(oerr, nerr); err != nil {
		return c, err
	}
	c.old, c.new = old, new
	if c.binary = isBinary(c.old) || isBinary(c.new); c.binary {
		c.added, c.freed = len(c.new), len(c.old)
		return c, nil
	}
	c.lines = lineDiff(c.old, c.new, r.budget())
	for _, l := range c.lines {
		switch l.op {
		case '+':
			c.added++
		case '-':
			c.freed++
		}
	}
	return c, nil
}

// similarity is the share of the larger side of a rename that both sides
// keep, counted as git counts it: each side cut in chunks at a line's end
// or every 64 bytes, a CR before LF left out, and the bytes of the chunks
// both have. It takes time in proportion to the files, not their product.
func (r *repo) similarity(p pair) (int, error) {
	if p.from.hash == p.to.hash && !p.from.unread && !p.to.unread {
		return 100, nil
	}
	old, err := r.chunks(p.from)
	if errors.Is(err, errUnread) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	new, err := r.chunks(p.to)
	if errors.Is(err, errUnread) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if len(new.count) < len(old.count) {
		old, new = new, old
	}
	kept := 0
	for c, n := range old.count {
		kept += min(n, new.count[c])
	}
	return kept * 100 / max(old.size, new.size, 1), nil
}

// chunked is a file cut as similarity cuts it: the bytes of each chunk,
// and the file's size.
type chunked struct {
	count map[string]int
	size  int
}

// chunks is f cut for similarity, once per command.
func (r *repo) chunks(f *file) (chunked, error) {
	if c, ok := r.chunked[f]; ok {
		return c, nil
	}
	b, err := r.content(f)
	if err != nil {
		return chunked{}, err
	}
	c := chunked{count: map[string]int{}, size: len(b)}
	text := !isBinary(b)
	for len(b) > 0 {
		n := min(len(b), 64)
		if i := bytes.IndexByte(b[:n], '\n'); i >= 0 {
			n = i + 1
		}
		chunk := b[:n]
		if text && n >= 2 && chunk[n-1] == '\n' && chunk[n-2] == '\r' {
			chunk = append(chunk[:n-2:n-2], '\n')
		}
		c.count[string(chunk)] += len(chunk)
		b = b[n:]
	}
	r.chunked[f] = c
	return c, nil
}

// size is f's size in bytes, data what was read of it.
func (r *repo) size(f *file, data []byte) int {
	switch {
	case f == nil:
		return 0
	case f.unread:
		return int(f.size)
	}
	return len(data)
}

// budget is how long one line diff may take: until the context ends,
// else diffTime.
func (r *repo) budget() time.Duration {
	if d, ok := r.ctx.Deadline(); ok {
		return max(time.Until(d), time.Millisecond)
	}
	return diffTime
}

// typeChanged: the two sides are of other kinds, as a file and a link.
func (p pair) typeChanged() bool {
	kind := func(m filemode.FileMode) filemode.FileMode {
		if m == filemode.Executable {
			return filemode.Regular
		}
		return m
	}
	return p.from != nil && p.to != nil && kind(p.from.mode) != kind(p.to.mode)
}

// writePatch writes c as git diff's patch.
func writePatch(w *bytes.Buffer, c counted) {
	if c.typeChanged() {
		del, add := c, c
		del.to, del.new, add.from, add.old = nil, nil, nil, nil
		del.lines, add.lines = lineDiff(c.old, nil, diffTime), lineDiff(nil, c.new, diffTime)
		writePatch(w, del)
		writePatch(w, add)
		return
	}
	a, b := quote("a/"+c.oldPath, false), quote("b/"+c.newPath, false)
	fmt.Fprintf(w, "diff --git %s %s\n", a, b)
	switch {
	case c.from == nil:
		fmt.Fprintf(w, "new file mode %06o\n", uint32(c.to.mode))
	case c.to == nil:
		fmt.Fprintf(w, "deleted file mode %06o\n", uint32(c.from.mode))
	case c.from.mode != c.to.mode:
		fmt.Fprintf(w, "old mode %06o\nnew mode %06o\n", uint32(c.from.mode), uint32(c.to.mode))
	}
	if c.from != nil && c.to != nil && c.oldPath != c.newPath {
		fmt.Fprintf(w, "similarity index %d%%\nrename from %s\nrename to %s\n", c.score, quote(c.oldPath, false), quote(c.newPath, false))
	}
	var fromHash, toHash plumbing.Hash
	if c.from != nil {
		fromHash = c.from.hash
	}
	if c.to != nil {
		toHash = c.to.hash
	}
	if fromHash == toHash {
		return
	}
	fmt.Fprintf(w, "index %s..%s", abbrev(fromHash), abbrev(toHash))
	if c.from != nil && c.to != nil && c.from.mode == c.to.mode {
		fmt.Fprintf(w, " %06o", uint32(c.to.mode))
	}
	w.WriteString("\n")
	label := func(name string, f *file, raw string) string {
		if f == nil {
			return "/dev/null"
		}
		if strings.Contains(raw, " ") {
			return name + "\t"
		}
		return name
	}
	la, lb := label(a, c.from, c.oldPath), label(b, c.to, c.newPath)
	if c.binary {
		fmt.Fprintf(w, "Binary files %s and %s differ\n", strings.TrimSuffix(la, "\t"), strings.TrimSuffix(lb, "\t"))
		return
	}
	if len(c.lines) == 0 {
		return
	}
	fmt.Fprintf(w, "--- %s\n+++ %s\n", la, lb)
	writeHunks(w, c.lines)
}

// writeHunks writes lines as unified hunks with 3 lines of context, each
// headed by the last line before it that starts as a function would.
func writeHunks(w *bytes.Buffer, lines []line) {
	const ctx = 3
	var oldLines []string
	for _, l := range lines {
		if l.op != '+' {
			oldLines = append(oldLines, l.text)
		}
	}
	oldAt, newAt := make([]int, len(lines)+1), make([]int, len(lines)+1)
	for i, l := range lines {
		oldAt[i+1], newAt[i+1] = oldAt[i], newAt[i]
		if l.op != '+' {
			oldAt[i+1]++
		}
		if l.op != '-' {
			newAt[i+1]++
		}
	}
	for i := 0; i < len(lines); {
		if lines[i].op == ' ' {
			i++
			continue
		}
		start := max(i-ctx, 0)
		end := i // one past the last change
		for j := i; j < len(lines); j++ {
			if lines[j].op != ' ' {
				end = j + 1
			} else if j-end >= 2*ctx {
				break
			}
		}
		stop := min(end+ctx, len(lines))
		oldN, newN := oldAt[stop]-oldAt[start], newAt[stop]-newAt[start]
		fmt.Fprintf(w, "@@ -%s +%s @@", hunkRange(oldAt[start], oldN), hunkRange(newAt[start], newN))
		if fn := funcName(oldLines, oldAt[start]); fn != "" {
			w.WriteString(" " + fn)
		}
		w.WriteString("\n")
		for _, l := range lines[start:stop] {
			w.WriteByte(l.op)
			w.WriteString(l.text)
			if !strings.HasSuffix(l.text, "\n") {
				w.WriteString("\n\\ No newline at end of file\n")
			}
		}
		i = stop
	}
}

func hunkRange(before, n int) string {
	switch n {
	case 0:
		return fmt.Sprintf("%d,0", before)
	case 1:
		return fmt.Sprintf("%d", before+1)
	}
	return fmt.Sprintf("%d,%d", before+1, n)
}

// funcName is git's default function line before old line at: one that
// starts with a letter, "_" or "$", cut to 80 bytes.
func funcName(old []string, at int) string {
	for i := at - 1; i >= 0; i-- {
		l := old[i]
		if l == "" {
			continue
		}
		if c := l[0]; c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			return strings.TrimRight(l[:min(len(l), 80)], " \t\n\r\v\f")
		}
	}
	return ""
}

// quote is p as git writes a path it may quote: in double quotes with C
// escapes when it holds a control character, a quote or a backslash, or a
// space when space is set. Bytes outside ASCII stay, as core.quotePath=false
// has them.
func quote(p string, space bool) string {
	need := false
	for i := 0; i < len(p) && !need; i++ {
		c := p[i]
		need = c < 0x20 || c == 0x7f || c == '"' || c == '\\' || space && c == ' '
	}
	if !need {
		return p
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case '\a':
			b.WriteString(`\a`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\v':
			b.WriteString(`\v`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&b, `\%03o`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// diffCmd answers git diff: between two commits (a..b, a...b, a b), a
// commit and the working tree, the index and the working tree, or HEAD
// and the index (--cached).
func diffCmd(r *repo, out *bytes.Buffer, args []string) error {
	f, err := parse(args, spec(flagBool, []string{"-z", "-M", "--cached", "--quiet", "--numstat", "--name-status", "--name-only", "--shortstat", "--stat", "--no-renames"}, flagNoop, append(slices.Clone(noops), "-U3")))
	if err != nil {
		return err
	}
	ps, err := r.pathspec(f.paths)
	if err != nil {
		return err
	}
	var pairs []pair
	var commits []plumbing.Hash
	for _, s := range f.pos {
		x, y, three := strings.Cut(s, "...")
		if !three {
			x, y, _ = strings.Cut(s, "..")
		}
		if x == s {
			h, err := r.rev(s)
			if err != nil {
				return err
			}
			if h, err = r.peel(h); err != nil {
				return err
			}
			commits = append(commits, h)
			continue
		}
		hx, err := r.rev(cmp.Or(x, "HEAD") + "^{commit}")
		if err != nil {
			return err
		}
		hy, err := r.rev(cmp.Or(y, "HEAD") + "^{commit}")
		if err != nil {
			return err
		}
		if three {
			bases, err := r.mergeBases(hx, hy)
			if err != nil || len(bases) == 0 {
				return errors.New("gitread: no merge base")
			}
			hx = bases[0]
		}
		commits = append(commits, hx, hy)
	}
	switch {
	case len(commits) == 2 && !f.has("--cached", "--stat"):
		pairs, err = r.treePairs(commits[0], commits[1], ps, !f.has("--no-renames"))
	case len(commits) <= 1:
		w, werr := r.worktree()
		if werr != nil {
			return werr
		}
		defer w.close()
		switch {
		case f.has("--cached"):
			head := plumbing.ZeroHash
			if len(commits) == 1 {
				head = commits[0]
			} else if _, h, err := r.head(); err == nil {
				head = h
			}
			files, ferr := r.treeFiles(head)
			if ferr != nil {
				return ferr
			}
			pairs, err = r.sidePairs(mapSide(files), w.indexSide(), ps, !f.has("--no-renames"))
		case len(commits) == 1:
			files, ferr := r.treeFiles(commits[0])
			if ferr != nil {
				return ferr
			}
			pairs, err = r.sidePairs(mapSide(files), w.side(files), ps, !f.has("--no-renames"))
		default:
			idx := map[string]file{}
			for p, e := range w.stage0() {
				idx[p] = file{mode: e.Mode, hash: e.Hash}
			}
			pairs, err = r.sidePairs(w.indexSide(), w.side(idx), ps, !f.has("--no-renames"))
		}
	default:
		return unsupported("diff of these revisions")
	}
	if err != nil {
		return err
	}
	if f.has("--quiet") {
		if len(pairs) > 0 {
			return errDiffer
		}
		return nil
	}
	if f.has("--name-only") {
		for _, p := range pairs {
			out.WriteString(quote(p.sortPath(), false) + "\n")
		}
		return nil
	}
	if f.has("--name-status") {
		for _, p := range pairs {
			writeNameStatus(out, p, f.has("-z"))
		}
		return nil
	}
	cs := make([]counted, 0, len(pairs))
	for _, p := range pairs {
		c, err := r.count(p)
		if err != nil {
			return err
		}
		cs = append(cs, c)
	}
	switch {
	case f.has("--numstat"):
		for _, c := range cs {
			writeNumstat(out, c, f.has("-z"))
		}
	case f.has("--shortstat"):
		writeSummary(out, cs)
	case f.has("--stat"):
		writeStat(out, cs)
	default:
		for _, c := range cs {
			writePatch(out, c)
		}
	}
	return nil
}

// errDiffer is diff --quiet's answer when the sides differ.
var errDiffer = errors.New("gitread: the sides differ")

func writeNameStatus(w *bytes.Buffer, p pair, z bool) {
	status := "M"
	switch {
	case p.from == nil:
		status = "A"
	case p.to == nil:
		status = "D"
	case p.oldPath != p.newPath:
		status = fmt.Sprintf("R%03d", p.score)
	case p.typeChanged():
		status = "T"
	}
	names := []string{p.sortPath()}
	if status[0] == 'R' {
		names = []string{p.oldPath, p.newPath}
	}
	if z {
		w.WriteString(status + "\x00" + strings.Join(names, "\x00") + "\x00")
		return
	}
	for i := range names {
		names[i] = quote(names[i], false)
	}
	w.WriteString(status + "\t" + strings.Join(names, "\t") + "\n")
}

func writeNumstat(w *bytes.Buffer, c counted, z bool) {
	counts := fmt.Sprintf("%d\t%d\t", c.added, c.freed)
	if c.binary {
		counts = "-\t-\t"
	}
	renamed := c.from != nil && c.to != nil && c.oldPath != c.newPath
	switch {
	case z && renamed:
		w.WriteString(counts + "\x00" + c.oldPath + "\x00" + c.newPath + "\x00")
	case z:
		w.WriteString(counts + c.sortPath() + "\x00")
	default:
		w.WriteString(counts + statName(c) + "\n")
	}
}

// writeSummary writes git's line of files, insertions and deletions.
func writeSummary(w *bytes.Buffer, cs []counted) {
	if len(cs) == 0 {
		return
	}
	adds, dels := 0, 0
	for _, c := range cs {
		if !c.binary {
			adds += c.added
			dels += c.freed
		}
	}
	fmt.Fprintf(w, " %d file%s changed", len(cs), plural(len(cs)))
	if adds > 0 || dels == 0 {
		fmt.Fprintf(w, ", %d insertion%s(+)", adds, plural(adds))
	}
	if dels > 0 || adds == 0 {
		fmt.Fprintf(w, ", %d deletion%s(-)", dels, plural(dels))
	}
	w.WriteString("\n")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// writeStat writes git diff --stat as git does when its output is no
// terminal: 80 columns.
// statName is c's name in a stat: a rename shows old => new, its common
// folders once, as {old => new} between them.
func statName(c counted) string {
	if c.from == nil || c.to == nil || c.oldPath == c.newPath {
		return quote(c.sortPath(), false)
	}
	a, b := c.oldPath, c.newPath
	if qa, qb := quote(a, false), quote(b, false); qa != a || qb != b {
		return qa + " => " + qb
	}
	at := func(s string, i int) byte { // git reads the string's end as a NUL
		if i == len(s) {
			return 0
		}
		return s[i]
	}
	pfx := 0
	for i := 0; i < len(a) && i < len(b) && a[i] == b[i]; i++ {
		if a[i] == '/' {
			pfx = i + 1
		}
	}
	sfx, adjust := 0, 0
	if pfx > 0 {
		adjust = 1
	}
	for i, j := len(a), len(b); pfx-adjust <= i && pfx-adjust <= j && at(a, i) == at(b, j); i, j = i-1, j-1 {
		if at(a, i) == '/' {
			sfx = len(a) - i
		}
	}
	aMid, bMid := max(len(a)-pfx-sfx, 0), max(len(b)-pfx-sfx, 0)
	mid := a[pfx:pfx+aMid] + " => " + b[pfx:pfx+bMid]
	if pfx+sfx == 0 {
		return mid
	}
	return a[:pfx] + "{" + mid + "}" + a[len(a)-sfx:]
}

func writeStat(w *bytes.Buffer, cs []counted) {
	if len(cs) == 0 {
		return
	}
	const width = 80
	maxLen, maxChange, numberWidth, binWidth := 0, 0, 0, 0
	for _, c := range cs {
		maxLen = max(maxLen, runewidth.StringWidth(statName(c)))
		if c.binary {
			binWidth = max(binWidth, 14+len(fmt.Sprint(c.added))+len(fmt.Sprint(c.freed)))
			numberWidth = 3
			continue
		}
		maxChange = max(maxChange, c.added+c.freed)
	}
	numberWidth = max(numberWidth, len(fmt.Sprint(maxChange)))
	graphWidth := maxChange
	if maxChange+4 <= binWidth {
		graphWidth = binWidth - 4
	}
	nameWidth := maxLen
	if nameWidth+numberWidth+6+graphWidth > width {
		if graphWidth > width*3/8-numberWidth-6 {
			graphWidth = max(width*3/8-numberWidth-6, 6)
		}
		if nameWidth > width-numberWidth-6-graphWidth {
			nameWidth = width - numberWidth - 6 - graphWidth
		} else {
			graphWidth = width - numberWidth - 6 - nameWidth
		}
	}
	for _, c := range cs {
		name, prefix := statName(c), ""
		if runewidth.StringWidth(name) > nameWidth {
			prefix = "..."
			keep := max(nameWidth-3, 0)
			for runewidth.StringWidth(name) > keep {
				_, size := utf8.DecodeRuneInString(name)
				name = name[size:]
			}
			if i := strings.IndexByte(name, '/'); i >= 0 {
				name = name[i:]
			}
		}
		pad := max(nameWidth-len(prefix)-runewidth.StringWidth(name), 0)
		if c.binary {
			fmt.Fprintf(w, " %s%s%*s | %*s", prefix, name, pad, "", numberWidth, "Bin")
			if c.added == 0 && c.freed == 0 {
				w.WriteString("\n")
				continue
			}
			fmt.Fprintf(w, " %d -> %d bytes\n", c.freed, c.added)
			continue
		}
		add, del := c.added, c.freed
		if graphWidth <= maxChange {
			total := scale(add+del, graphWidth, maxChange)
			if total < 2 && add > 0 && del > 0 {
				total = 2
			}
			if add < del {
				add = scale(add, graphWidth, maxChange)
				del = total - add
			} else {
				del = scale(del, graphWidth, maxChange)
				add = total - del
			}
		}
		space := ""
		if c.added+c.freed > 0 {
			space = " "
		}
		fmt.Fprintf(w, " %s%s%*s | %*d%s%s%s\n", prefix, name, pad, "", numberWidth, c.added+c.freed, space, strings.Repeat("+", add), strings.Repeat("-", del))
	}
	writeSummary(w, cs)
}

func scale(n, width, maxChange int) int {
	if n == 0 {
		return 0
	}
	return 1 + n*(width-1)/maxChange
}

// noIndex answers git diff --no-index -- /dev/null <path>: the patch of a
// new file, which git answers with exit status 1; here no error. The path
// is read inside dir only, never through a link out of it, and only a
// regular file is read: one past maxBlob is shown as a big binary file.
func noIndex(ctx context.Context, out *bytes.Buffer, dir string, args []string) error {
	f, err := parse(args, spec(flagBool, "--no-index", flagNoop, append(slices.Clone(noops), "-U3")))
	if err != nil {
		return err
	}
	if len(f.pos) != 0 || len(f.paths) != 2 || f.paths[0] != os.DevNull {
		return unsupported("diff --no-index other than of a new file")
	}
	name := f.paths[1]
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	fi, err := root.Lstat(name)
	if err != nil {
		return err
	}
	to := &file{mode: filemode.Regular}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := root.Readlink(name)
		if err != nil {
			return err
		}
		to.mode, to.data = filemode.Symlink, []byte(target)
	case !fi.Mode().IsRegular():
		return unsupported("diff --no-index of other than a file")
	case fi.Size() > maxBlob:
		to.unread, to.size = true, fi.Size()
	default:
		if fi.Mode()&0o111 != 0 {
			to.mode = filemode.Executable
		}
		if to.data, err = upTo(maxBlob)(root.OpenFile(name, os.O_RDONLY|nonBlock, 0)); err != nil {
			return err
		}
	}
	if !to.unread {
		to.hash = plumbing.ComputeHash(plumbing.BlobObject, to.data)
	}
	name = filepath.ToSlash(name)
	c := counted{pair: pair{oldPath: name, newPath: name, to: to}, new: to.data}
	switch {
	case to.unread:
		c.binary, c.added = true, int(to.size)
	case isBinary(to.data):
		c.binary = true
	default:
		budget := diffTime
		if d, ok := ctx.Deadline(); ok {
			budget = max(time.Until(d), time.Millisecond)
		}
		c.lines = lineDiff(nil, to.data, budget)
	}
	writePatch(out, c)
	return nil
}
