package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/review"
)

// A file of the diff over reviewMaxLines lines or reviewMaxBytes bytes is
// too large to draw at once: the review lists its files, and each opens on
// its own.
const (
	reviewMaxLines = 4000
	reviewMaxBytes = 400 << 10
	reviewGitMax   = 32 << 20 // the most bytes read from one answer of git
)

var errReviewBig = errors.New("git's answer is too large")

// reviewGit reads git args in dir on the host that owns the session and
// returns the answer: "" is this machine, in-process, else that peer's
// matchblox over ssh. A test replaces it. An error never carries what was
// read: it can quote a line of a file.
var reviewGit = func(host, dir string, args ...string) (string, error) {
	var out []byte
	var err error
	if host != "" {
		var s string
		s, err = hostRun(peerGitArgv(host, dir, args))
		out = []byte(s)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err = gitread.Run(ctx, dir, args...)
	}
	var exit *exec.ExitError
	switch {
	case err != nil && host != "" && errors.As(err, &exit) && exit.ExitCode() != 255 && !strings.Contains(string(exit.Stderr), "matchblox gitread:"):
		// it answered, but not as matchblox's gitread does: one older than it
		return "", fmt.Errorf("matchblox on %s cannot read a checkout · update matchblox on %s", host, host)
	case err != nil:
		return "", fmt.Errorf("git %s did not succeed", args[0])
	case len(out) > reviewGitMax:
		return "", errReviewBig
	}
	return string(out), nil
}

// peerGitArgv is ssh that has matchblox on host, as the builder's own
// login, read git args in dir and print the answer. A peer whose
// matchblox has no gitread does not answer.
func peerGitArgv(host, dir string, args []string) []string {
	read := slices.Concat([]string{"matchblox", "gitread", "-C", dir, "--"}, args)
	script := remote.Quote(append([]string{"/bin/sh", "-c", `PATH="` + remote.HostPath + `:$PATH"; export PATH; exec "$@"`, "sh"}, read...))
	argv := append([]string{"ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8"}, remote.NoForward()...)
	return append(argv, "--", host, script)
}

// reviewLine is a line of a file's diff, as the review draws it. kind is
// '@' for a hunk head, '+', '-' or ' ' for a line of source, and 'm' for a
// note that is no line of source. text is visible text: never a byte a
// terminal reads as control.
type reviewLine struct {
	kind     byte
	text     string
	old, new int
	marks    []review.Span // the changed words, in text
}

// commentable: a line of source, where c opens a comment.
func (l reviewLine) commentable() bool { return l.kind == '+' || l.kind == '-' || l.kind == ' ' }

// number is the line's number a comment names: before the change for a
// line the diff takes away, after it for any other.
func (l reviewLine) number() int {
	if l.kind == '-' {
		return l.old
	}
	return l.new
}

// reviewFile is one file of the diff. loaded: lines are its diff. A file of
// a diff too large to show at once loads when it opens. cut: only its first
// reviewMaxLines lines are kept.
type reviewFile struct {
	path     string
	old      string // the name before a rename or a copy
	add, del int
	binary   bool
	loaded   bool
	cut      bool
	untrack  bool // a new file that git does not track yet
	viewed   bool
	lines    []reviewLine
}

// name is the file as the review names it: old → new for a rename.
func (f reviewFile) name() string {
	if f.old != "" && f.old != f.path {
		return f.old + " → " + f.path
	}
	return f.path
}

// reviewDiff is the session's diff against a base. mergeBase is the commit
// the files were diffed with, head the session's commit, dirty its count of
// uncommitted files. big: the files list, and each opens on its own.
type reviewDiff struct {
	against, note string
	mergeBase     string
	head          string
	dirty         int
	commits       []review.Commit // oldest first
	files         []reviewFile
	big           bool
}

func (d *reviewDiff) totals() (add, del int) {
	for _, f := range d.files {
		add, del = add+f.add, del+f.del
	}
	return add, del
}

// reviewLoaded is the end of reading the diff: the diff, or the sentence
// that says why there is none.
type reviewLoaded struct {
	diff *reviewDiff
	why  string
}

// reviewFileLoaded is a file of a large diff, read when it opened.
type reviewFileLoaded struct {
	at   int
	file reviewFile
	why  string
}

// reviewHostLabel is how a sentence names the host git ran on.
func reviewHostLabel(host string) string {
	if host != "" {
		return hostName(host)
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		return name
	}
	return "this machine"
}

var diffFlags = []string{"--no-color", "--no-ext-diff", "--no-textconv"}

// trackedFlags diff the tracked files: a renamed file is one file.
var trackedFlags = append(slices.Clone(diffFlags), "-M")

// loadReview reads the diff of the session: of its card's head when it
// has one, else of its checkout with the files git does not track yet.
// Its sentence when there is none to review, and the whole diff unless it
// is too large.
func loadReview(spec reviewSpec) reviewLoaded {
	git := func(args ...string) (string, error) { return reviewGit(spec.host, spec.dir, args...) }
	noGit := reviewLoaded{why: "No changes to review: " + spec.name + " has no git folder."}
	if spec.dir == "" {
		return noGit
	}
	if out, err := git("rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(out) != "true" {
		return noGit
	}
	head := spec.head
	if head == "" {
		head = "HEAD"
	}
	var d *reviewDiff
	if spec.from != "" { // the card's base: exactly from..head, as the service measured it
		if _, err := git("cat-file", "-e", "--end-of-options", spec.from+"^{commit}"); err != nil {
			return reviewLoaded{why: "fetch first: " + spec.name + "'s clone lacks " + spec.from[:min(7, len(spec.from))] + ", the remote's base of this review."}
		}
		d = &reviewDiff{against: spec.from[:min(7, len(spec.from))], mergeBase: spec.from}
	} else {
		against, sha, gone := review.Base(git, spec.base)
		if sha == "" {
			return reviewLoaded{why: "No changes to review: " + spec.name + " has no base branch to compare with (main, master or origin/HEAD)."}
		}
		d = &reviewDiff{against: against, mergeBase: sha}
		if gone {
			d.note = "The diff shows against " + against + ". " + spec.base + " is gone on " + reviewHostLabel(spec.host) + "."
		}
		if out, err := git("merge-base", "--end-of-options", sha, head); err == nil && strings.TrimSpace(out) != "" {
			d.mergeBase = strings.TrimSpace(out)
		}
	}
	if out, err := git("rev-parse", "--verify", "--end-of-options", head+"^{commit}"); err == nil {
		d.head = strings.TrimSpace(out)
	}
	if out, err := git("log", "--reverse", "--format=%h%x00%s", "--end-of-options", d.mergeBase+".."+head); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
			if hash, subject, ok := strings.Cut(line, "\x00"); ok {
				d.commits = append(d.commits, review.Commit{Hash: hash, Subject: subject})
			}
		}
	}
	var fresh []reviewFile
	if spec.head == "" { // the checkout: its changes not committed count too
		if out, err := git("status", "--porcelain=v1", "-z", "--no-renames"); err == nil {
			d.dirty = strings.Count(out, "\x00")
		}
		var freshNote string
		if fresh, freshNote = reviewUntracked(spec); freshNote != "" {
			d.note = strings.TrimSpace(d.note + " " + freshNote)
		}
	}
	out, err := git(append([]string{"diff", "--numstat", "-z"}, append(slices.Clone(trackedFlags), spec.span(d.mergeBase)...)...)...)
	if err != nil {
		return reviewLoaded{why: "review did not open: git did not answer."}
	}
	d.files = parseNumstat(out)
	if len(d.files) == 0 && len(fresh) == 0 {
		return reviewLoaded{why: spec.name + " has no changes against " + d.against + "."}
	}
	for _, f := range d.files {
		d.big = d.big || f.add+f.del > reviewMaxLines
	}
	// The new files come after the tracked ones, and are read already: the
	// tracked files' sections are matched with the numstat before they join.
	done := func() reviewLoaded {
		d.files = append(d.files, fresh...)
		return reviewLoaded{diff: d}
	}
	if d.big {
		return done()
	}
	full, err := git(append([]string{"diff", "-U3"}, append(slices.Clone(trackedFlags), spec.span(d.mergeBase)...)...)...)
	if err != nil {
		d.big = true // too large, or unreadable as a whole: each file opens on its own
		return done()
	}
	parsed, err := review.Parse([]byte(full))
	if err != nil || len(parsed) != len(d.files) {
		d.big = true
		return done()
	}
	for i, p := range parsed {
		var size int
		d.files[i], size = reviewFileOf(p)
		if size > reviewMaxBytes || len(d.files[i].lines) > reviewMaxLines {
			d.big = true
		}
	}
	if d.big {
		for i := range d.files {
			d.files[i].lines, d.files[i].loaded = nil, false
		}
	}
	return done()
}

// reviewFreshMax is the most new files the review reads: a folder of
// build output that the owner never ignored must not start a process for
// each file.
const reviewFreshMax = 200

// reviewUntracked reads the files that git does not track and does not
// ignore: the agent's new files that it has not added yet. Each is read in
// full with `git diff --no-index`, which is read-only. note says what was
// left out; it is never silent.
func reviewUntracked(spec reviewSpec) (files []reviewFile, note string) {
	git := func(args ...string) (string, error) { return reviewGit(spec.host, spec.dir, args...) }
	out, err := git("ls-files", "--others", "--exclude-standard", "-z", "--full-name", "--", ":/")
	if err != nil {
		return nil, "New files that git does not track could not be listed."
	}
	var paths []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" && !strings.HasSuffix(p, "/") { // a nested repository lists as its folder
			paths = append(paths, p)
		}
	}
	left := 0
	if len(paths) > reviewFreshMax {
		left, paths = len(paths)-reviewFreshMax, paths[:reviewFreshMax]
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSpace(top) == "" {
		return nil, "New files that git does not track could not be read."
	}
	root := strings.TrimSpace(top)
	for _, p := range paths {
		f := reviewFile{path: p, untrack: true, loaded: true}
		text, err := reviewGit(spec.host, root, append([]string{"diff", "--no-index", "-U3"}, append(slices.Clone(diffFlags), "--", "/dev/null", p)...)...)
		switch {
		case errors.Is(err, errReviewBig):
			f.lines, f.cut = []reviewLine{{kind: 'm', text: "this file is too large to show"}}, true
		case err != nil:
			f.lines = []reviewLine{{kind: 'm', text: "git did not answer for this file"}}
		default:
			parsed, err := review.Parse([]byte(text))
			if err != nil || len(parsed) != 1 {
				f.lines = []reviewLine{{kind: 'm', text: "git did not answer for this file"}}
				break
			}
			model, _ := reviewFileOf(parsed[0])
			f.lines, f.binary, f.add = model.lines, model.binary, model.add
			if len(f.lines) > reviewMaxLines {
				f.lines, f.cut = f.lines[:reviewMaxLines], true
			}
		}
		files = append(files, f)
	}
	if left > 0 {
		note = fmt.Sprintf("%d more new files are not shown.", left)
	}
	return files, note
}

// span is what a diff of spec reads from base: to the card's head, else
// to the checkout's files.
func (spec reviewSpec) span(base string) []string {
	if spec.head == "" {
		return []string{"--end-of-options", base}
	}
	return []string{"--end-of-options", base, spec.head}
}

// loadReviewFile reads one file of a large diff.
func loadReviewFile(spec reviewSpec, mergeBase string, at int, f reviewFile) reviewFileLoaded {
	paths := []string{":(literal)" + f.path}
	if f.old != "" && f.old != f.path {
		paths = append(paths, ":(literal)"+f.old)
	}
	out, err := reviewGit(spec.host, spec.dir, append([]string{"diff", "-U3"}, append(slices.Clone(trackedFlags), append(spec.span(mergeBase), append([]string{"--"}, paths...)...)...)...)...)
	switch {
	case errors.Is(err, errReviewBig):
		f.lines, f.loaded, f.cut = []reviewLine{{kind: 'm', text: "this file's diff is too large to show"}}, true, true
		return reviewFileLoaded{at: at, file: f}
	case err != nil:
		return reviewFileLoaded{at: at, file: f, why: "git did not answer for that file"}
	}
	parsed, err := review.Parse([]byte(out))
	if err != nil || len(parsed) != 1 {
		return reviewFileLoaded{at: at, file: f, why: "git did not answer for that file"}
	}
	model, _ := reviewFileOf(parsed[0])
	f.lines, f.binary, f.loaded = model.lines, model.binary, true
	if len(f.lines) > reviewMaxLines {
		f.lines, f.cut = f.lines[:reviewMaxLines], true
	}
	return reviewFileLoaded{at: at, file: f}
}

// parseNumstat reads `git diff --numstat -z -M`: add TAB del TAB path NUL,
// or for a rename add TAB del TAB NUL old NUL new NUL. A binary file counts
// "-".
func parseNumstat(out string) []reviewFile {
	var files []reviewFile
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		parts := strings.SplitN(recs[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		f := reviewFile{path: parts[2]}
		if f.path == "" && i+2 < len(recs) {
			f.old, f.path = recs[i+1], recs[i+2]
			i += 2
		}
		if f.path == "" {
			continue
		}
		if parts[0] == "-" || parts[1] == "-" {
			f.binary = true
		} else {
			f.add, _ = strconv.Atoi(parts[0])
			f.del, _ = strconv.Atoi(parts[1])
		}
		files = append(files, f)
	}
	return files
}

// reviewFileOf is a file of the model as the review draws it, loaded, and
// the bytes of its lines. The lines are visible text.
func reviewFileOf(m review.File) (f reviewFile, size int) {
	f = reviewFile{path: m.New, add: m.Added, del: m.Removed, binary: m.Binary, loaded: true}
	if f.path == "" {
		f.path = m.Old
	}
	if m.Status == "renamed" || m.Status == "copied" {
		f.old = m.Old
	}
	if m.Binary {
		f.lines = append(f.lines, reviewLine{kind: 'm', text: "binary file"})
	}
	kinds := map[string]byte{"add": '+', "del": '-', "ctx": ' '}
	next := 1 // the first old line after the hunks so far
	for _, h := range m.Hunks {
		olds, _ := hunkCounts(h)
		start := h.OldStart
		if olds == 0 {
			start++ // a hunk that only adds starts after its old line
		}
		f.lines = append(f.lines, reviewLine{kind: '@', text: reviewVisible(hunkHead(h, start-next))})
		next = start + olds
		for _, l := range h.Lines {
			text, marks := reviewVisibleMarks(l.Text, l.Marks)
			f.lines = append(f.lines, reviewLine{kind: kinds[l.Kind], text: text, old: l.Old, new: l.New, marks: marks})
			size += len(l.Text) + 1
			if l.NoEOL {
				f.lines = append(f.lines, reviewLine{kind: 'm', text: `\ No newline at end of file`})
			}
		}
	}
	if len(f.lines) == 0 {
		f.lines = []reviewLine{{kind: 'm', text: "no lines changed (a mode change or an empty file)"}}
	}
	return f, size
}

// hunkHead is the head the review draws over h: the unchanged lines folded
// above it and its function, or git's @@ line when nothing is folded.
func hunkHead(h review.Hunk, unchanged int) string {
	if unchanged <= 0 {
		return hunkHeadText(h)
	}
	head := "⋯ " + plural(unchanged, "unchanged line")
	if fn := strings.TrimSpace(h.Func); fn != "" {
		head += " · " + fn
	}
	return head
}

// hunkCounts are the lines h spans before and after the change.
func hunkCounts(h review.Hunk) (olds, news int) {
	for _, l := range h.Lines {
		if l.Kind != "add" {
			olds++
		}
		if l.Kind != "del" {
			news++
		}
	}
	return olds, news
}

// hunkHeadText is the @@ line git printed for h.
func hunkHeadText(h review.Hunk) string {
	olds, news := hunkCounts(h)
	span := func(start, n int) string {
		if n == 1 {
			return strconv.Itoa(start)
		}
		return strconv.Itoa(start) + "," + strconv.Itoa(n)
	}
	return strings.TrimSpace("@@ -" + span(h.OldStart, olds) + " +" + span(h.NewStart, news) + " @@ " + h.Func)
}

// reviewVisible is s with every byte a terminal could read as control
// shown as text: ESC is ^[, another C0 key is ^ and its letter, DEL is ^?,
// a C1 character or an invisible one is <U+XXXX>, a byte that is no UTF-8
// is <XX>. Nothing is dropped: the reader sees what the file holds.
func reviewVisible(s string) string {
	text, _ := reviewVisibleMarks(s, nil)
	return text
}

// reviewVisibleMarks is reviewVisible(s), and marks, byte ranges of s, moved
// to the same characters of the visible text.
func reviewVisibleMarks(s string, marks []review.Span) (string, []review.Span) {
	var b strings.Builder
	var at []int // at[i] is where byte i of s starts in the visible text
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if marks != nil {
			for range n {
				at = append(at, b.Len())
			}
		}
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, "<%02X>", s[i])
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20:
			b.WriteByte('^')
			b.WriteByte(byte(r) + 0x40)
		case r == 0x7f:
			b.WriteString("^?")
		case !unicode.IsPrint(r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
		i += n
	}
	if marks == nil {
		return b.String(), nil
	}
	at = append(at, b.Len())
	moved := make([]review.Span, 0, len(marks))
	for _, m := range marks {
		if 0 <= m.From && m.From < m.To && m.To <= len(s) {
			moved = append(moved, review.Span{From: at[m.From], To: at[m.To]})
		}
	}
	return b.String(), moved
}

// reviewComment is a comment on a line of source. removed: the line is one
// the diff takes away, and line is its number before, in old when the file
// had another name.
type reviewComment struct {
	path    string
	old     string
	line    int
	end     int // the last line of a range kept from the phone, 0 none
	removed bool
	src     string
	text    string
}

func (c reviewComment) where() string {
	lines := strconv.Itoa(c.line)
	if c.end > c.line {
		lines += "-" + strconv.Itoa(c.end)
	}
	if c.removed {
		path := c.path
		if c.old != "" {
			path = c.old
		}
		if c.end > c.line {
			return path + ":" + lines + " (removed lines)"
		}
		return path + ":" + lines + " (a removed line)"
	}
	return c.path + ":" + lines
}

// reviewText is the message the review sends: each comment with its
// file:line, the line of source, and the words. All of it is visible text.
func reviewText(name, against string, comments []reviewComment) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "Review of %s against %s: %s.\n", reviewVisible(name), reviewVisible(against), plural(len(comments), "comment"))
	for i, c := range comments {
		fmt.Fprintf(&b, "\n%d. %s\n   %s\n   %s\n", i+1, reviewVisible(c.where()), c.code(), reviewClip(reviewVisible(c.text), 500))
	}
	return b.String()
}

// code is the source under c, each line of a range visible and indented.
func (c reviewComment) code() string {
	if c.end <= c.line {
		return reviewClip(reviewVisible(c.src), 300)
	}
	lines := strings.Split(review.ClipCode(c.src, 300), "\n")
	for i, l := range lines {
		if lines[i] = reviewVisible(l); i > 0 && l != "" {
			lines[i] = "   " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func reviewClip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
