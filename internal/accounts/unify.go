package accounts

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// ErrBothKept: the account and the home each held a file of one name, and
// neither goes on from the other. The move is done: one keeps the name in
// the home, the other is under <folder>/replaced-<time>/differs/, and the
// error names both.
var ErrBothKept = errors.New("both are kept")

// keeps says which of two files that differ keeps its name in the home.
type keeps int

const (
	keepNewer   keeps = iota // no session says which one is live
	keepAccount              // a session ran on the account's
	keepHome                 // a session ran on the home's
)

// rename is moveNew, so a test can stand in for a second file system.
var rename = moveNew

// hardLink is os.Link, so a test can stand in for a file system that has
// no hard links.
var hardLink = os.Link

// moveNew gives the file src the name dst, which nothing has. It never
// replaces: a dst that something made since the caller looked stays, and
// so does src. What it leaves at dst is a file.
func moveNew(src, dst string) error {
	if err := hardLink(src, dst); err != nil {
		return renameNew(src, dst, err)
	}
	if fi, err := os.Lstat(dst); err != nil || !fi.Mode().IsRegular() {
		return errors.Join(fmt.Errorf("%s is no file: it stays", src), err, os.Remove(dst))
	}
	return os.Remove(src)
}

// noHardLinks are the answers of a file system that makes no second name
// of a file: FAT, a VM's shared folder, some network mounts.
var noHardLinks = []error{syscall.EPERM, syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS}

// renameNew is moveNew where the link failed with why. Only a file on a
// file system with no hard links is renamed, after one more look at dst:
// the caller's hold on the account covers the instant in between.
func renameNew(src, dst string, why error) error {
	if !slices.ContainsFunc(noHardLinks, func(no error) bool { return errors.Is(why, no) }) {
		return why
	}
	if fi, err := os.Lstat(src); err != nil || !fi.Mode().IsRegular() {
		return why
	}
	if _, err := os.Lstat(dst); err == nil {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: syscall.EEXIST}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(src, dst)
}

// ShareConversation moves the Claude Code conversation id of project from
// the account folder into the agent's home, with the folder beside it, and
// leaves a link at each old place. It is done already when the account's
// projects or the conversation is a link into the home. Nothing is
// deleted: of two files that agree the longer stays in the home and the
// shorter goes to <folder>/replaced-<time>/. Of two that differ the
// account's keeps the id, as the file a session ran on, and the home's
// goes to replaced-<time> too (ErrBothKept). No agent may run on the
// conversation.
func ShareConversation(home, folder, project, id string) error {
	return shareConversation(home, folder, project, id, keepAccount)
}

func shareConversation(home, folder, project, id string, keep keeps) error {
	if !plain(project) || !ConversationID(id) {
		return fmt.Errorf("%q in %q is no conversation", id, project)
	}
	def := filepath.Join(DefaultDir(home, "claude"), "projects")
	own := filepath.Join(folder, "projects")
	if done, err := linksTo(own, def); err != nil || done {
		return err
	}
	if err := realDir(filepath.Join(own, project)); err != nil {
		return err
	}
	file, to := filepath.Join(own, project, id+".jsonl"), filepath.Join(def, project, id+".jsonl")
	side, toSide := filepath.Join(own, project, id), filepath.Join(def, project, id)

	// Both are checked before either moves: a refusal changes nothing.
	fi, err := os.Lstat(file)
	if err != nil {
		return err
	}
	if done, err := linksTo(file, to); err != nil || done {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", file)
	}
	sideDone, err := linksTo(side, toSide)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	hasSide := err == nil && !sideDone
	if hasSide {
		if err := realDir(side); err != nil {
			return err
		}
	}

	m := mover{aside: asideOf(folder), keep: keep}
	rel := filepath.Join("projects", project)
	var kept error
	if hasSide {
		if err := m.tree(side, toSide, filepath.Join(rel, id)); errors.Is(err, ErrBothKept) {
			kept = err
		} else if err != nil {
			return err
		}
		if err := os.Symlink(toSide, side); err != nil {
			return err
		}
	}
	// The conversation goes last: with it in the home, all of it is there.
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := m.file(file, to, filepath.Join(rel, id+".jsonl")); errors.Is(err, ErrBothKept) {
		kept = errors.Join(kept, err)
	} else if err != nil {
		return err
	}
	return errors.Join(kept, os.Symlink(to, file))
}

// LinkConversation gives an account whose projects folder is its own a
// link to the conversation id of project in the agent's home, and to the
// folder beside it. A copy the account holds from an older switch is
// shared first, so one conversation is never two files: when it differs
// from the home's, the home's keeps the id and the account's own goes to
// <folder>/replaced-<time>/ (ErrBothKept).
func LinkConversation(home, folder, project, id string) error {
	if !plain(project) || !ConversationID(id) {
		return fmt.Errorf("%q in %q is no conversation", id, project)
	}
	def := filepath.Join(DefaultDir(home, "claude"), "projects")
	own := filepath.Join(folder, "projects")
	if done, err := linksTo(own, def); err != nil || done {
		return err
	}
	to := filepath.Join(def, project, id+".jsonl")
	if fi, err := os.Lstat(to); err != nil {
		return err
	} else if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", to)
	}
	dir := filepath.Join(own, project)
	if err := realDir(dir); errors.Is(err, fs.ErrNotExist) {
		err = os.Mkdir(dir, 0o700)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var kept error
	if _, err := os.Lstat(filepath.Join(dir, id+".jsonl")); err == nil {
		kept = shareConversation(home, folder, project, id, keepHome)
		if kept != nil && !errors.Is(kept, ErrBothKept) {
			return kept
		}
	}
	for _, name := range []string{id, id + ".jsonl"} {
		at, to := filepath.Join(dir, name), filepath.Join(def, project, name)
		if _, err := os.Lstat(to); err != nil {
			continue // no folder beside this conversation
		}
		done, err := linksTo(at, to)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			err = os.Symlink(to, at)
		case err == nil && !done:
			err = fmt.Errorf("%s is the account's own: it stays as it is", at)
		}
		if err != nil {
			return err
		}
	}
	return kept
}

var conversationID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]*$`)

// ConversationID tells whether id can name a conversation: it comes from
// disk, and goes into a path and into the agent's command, where a dash in
// front would make it an option.
func ConversationID(id string) bool { return conversationID.MatchString(id) }

// plain tells whether name is one path element: a project or an id that
// comes from disk or from the wire never leaves its folder.
func plain(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

// realDir is nil when path is a folder and no link.
func realDir(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is no folder: it stays as it is", path)
	}
	return nil
}

// linksTo tells whether path is a link to want. A link to anything else is
// an error: it is never followed. An entry that is no link gives false.
func linksTo(path, want string) (bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		return false, nil
	}
	to, err := os.Readlink(path)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	if !SameDir(to, want) {
		return false, fmt.Errorf("%s is a link to %s, not to %s: it stays as it is", path, to, want)
	}
	return true, nil
}

// mover moves an account's files into the agent's home.
type mover struct {
	// aside is <folder>/replaced-<time>: what the home did not take, and
	// what it gave up.
	aside string
	keep  keeps
}

const asidePrefix = "replaced-"

func asideOf(folder string) string {
	return filepath.Join(folder, asidePrefix+now().Format("20060102-150405"))
}

// differsDir is the level of a replaced-<time> folder for a file that
// differs from the one that kept its name. The rest of that folder is
// whole in what the home keeps; only this may need a person's look.
const differsDir = "differs"

// CopiesThatDiffer is the first replaced-<time>/differs folder the account
// folder holds, below it, and its files, below their place in the agent's
// home: "" and none when the account holds no such folder.
func CopiesThatDiffer(folder string) (in string, files []string) {
	found, _ := filepath.Glob(filepath.Join(folder, asidePrefix+"*", differsDir)) // the pattern is well formed
	if len(found) == 0 {
		return "", nil
	}
	_ = filepath.WalkDir(found[0], func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(found[0], path)
			files = append(files, rel)
		}
		return nil // what does not read is not counted
	})
	in, _ = filepath.Rel(folder, found[0])
	return in, files
}

// tree moves the files of the account's folder src into the home's dst,
// each by the rule of file, and removes the folders it emptied. Only files
// and folders go into the home: a link, or any other entry, goes aside, so
// the home never gains a link, to something of the account or to itself. rel is src
// below the account folder.
func (m mover) tree(src, dst, rel string) error {
	es, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	var errs []error
	for _, e := range es {
		s, d, r := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), filepath.Join(rel, e.Name())
		// What it is now, not when the folder was listed: a switch may have
		// shared it since, and left a link into the home in its place.
		fi, err := os.Lstat(s)
		switch {
		case err != nil:
			errs = append(errs, err)
		case fi.IsDir():
			errs = append(errs, m.tree(s, d, r))
		case fi.Mode().IsRegular():
			errs = append(errs, m.file(s, d, r))
		default:
			_, err := m.putAside(s, r)
			errs = append(errs, err)
		}
	}
	err = errors.Join(errs...)
	// A folder that kept an entry after a failure is not empty, and stays.
	if rm := os.Remove(src); rm != nil && err == nil {
		err = rm
	}
	return err
}

// file moves the account's file src to dst in the home. When the home
// holds one already, one of the two goes aside: of two that agree (one is
// the start of the other) the shorter, of two that differ the one the
// mover does not keep, below differs, and then the error names both.
func (m mover) file(src, dst, rel string) error {
	// Read right before the move: a src that is no file by now (a link a
	// switch left) goes aside, and nothing of the home moves out for it.
	si, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !si.Mode().IsRegular() {
		_, err := m.putAside(src, rel)
		return err
	}
	di, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return m.move(src, dst, rel)
	}
	if err != nil {
		return err
	}
	if !di.Mode().IsRegular() {
		return fmt.Errorf("%s in the home is no file: %s stays", dst, src)
	}
	long, short := dst, src
	if si.Size() > di.Size() {
		long, short = src, dst
	}
	agree, err := startsWith(long, short)
	if err != nil {
		return err
	}
	comesIn := long == src
	if !agree {
		comesIn = m.keepsAccounts(si, di)
		rel = filepath.Join(differsDir, rel)
	}
	var aside string
	if comesIn {
		aside, err = m.takeOut(dst, rel)
		if err == nil {
			err = m.move(src, dst, rel)
		}
	} else {
		aside, err = m.putAside(src, rel)
	}
	if err != nil || agree {
		return err
	}
	return fmt.Errorf("%s and %s differ: %w", dst, aside, ErrBothKept)
}

// keepsAccounts tells whether, of two files that differ, the account's
// (si) keeps the name: with no session to say so the newer one does, and
// of two of one time the longer.
func (m mover) keepsAccounts(si, di fs.FileInfo) bool {
	switch m.keep {
	case keepAccount:
		return true
	case keepHome:
		return false
	}
	if !si.ModTime().Equal(di.ModTime()) {
		return si.ModTime().After(di.ModTime())
	}
	return si.Size() > di.Size()
}

// takeOut moves the home's file dst to rel under the replaced folder, and
// gives its new place. Across file systems dst stays until its copy is
// checked: the file that comes in then takes its place in one step.
func (m mover) takeOut(dst, rel string) (string, error) {
	to, err := m.asideName(rel)
	if err != nil {
		return "", err
	}
	if err := rename(dst, to); errors.Is(err, syscall.EXDEV) {
		return to, copyChecked(dst, to)
	} else if err != nil {
		return "", err
	}
	return to, nil
}

// move puts src at dst, which nothing has: a new name inside one file
// system, else a copy that is checked, after which src goes aside.
func (m mover) move(src, dst, rel string) error {
	err := rename(src, dst)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err := copyChecked(src, dst); err != nil {
		return err
	}
	_, err = m.putAside(src, rel)
	return err
}

// putAside moves src to rel under the mover's replaced folder, and gives
// its new place.
func (m mover) putAside(src, rel string) (string, error) {
	to, err := m.asideName(rel)
	if err != nil {
		return "", err
	}
	return to, os.Rename(src, to)
}

// asideName is a free name for rel under the replaced folder, its folder
// made.
func (m mover) asideName(rel string) (string, error) {
	to := filepath.Join(m.aside, rel)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	return freeName(to, now())
}

// startsWith tells whether the file long begins with all of the file
// short.
func startsWith(long, short string) (same bool, err error) {
	a, err := os.Open(long)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, a.Close()) }()
	b, err := os.Open(short)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	bufA, bufB := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, errB := io.ReadFull(b, bufB)
		if n > 0 {
			_, errA := io.ReadFull(a, bufA[:n])
			if errA == io.EOF || errA == io.ErrUnexpectedEOF || errA == nil && !bytes.Equal(bufA[:n], bufB[:n]) {
				return false, nil
			}
			if errA != nil {
				return false, errA
			}
		}
		switch errB {
		case nil:
		case io.EOF, io.ErrUnexpectedEOF:
			return true, nil
		default:
			return false, errB
		}
	}
}

// copyChecked copies the file from to to (mode 0600, the same time) in one
// step, after the copy on disk has the size and the hash of what was read.
func copyChecked(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), ".matchblox-tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already after the rename
	read := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, read), in)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	out, err := os.Open(tmp.Name())
	if err != nil {
		return err
	}
	wrote := sha256.New()
	got, err := io.Copy(wrote, out)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if got != n || n != fi.Size() || !bytes.Equal(read.Sum(nil), wrote.Sum(nil)) {
		return fmt.Errorf("the copy of %s is not the same as the file: an agent runs on it, or the disk fails", from)
	}
	if err := os.Chtimes(tmp.Name(), fi.ModTime(), fi.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), to)
}

// Unify moves the history an account folder still keeps as its own into
// the agent's home, each file by the rules of ShareConversation, and
// leaves a link for each history entry, as Prepare makes for a new
// account. Of two files that differ the newer keeps its name in the home.
// The lines the account typed go behind the home's. An entry
// that is a link to anything but its place in the home stays as it is:
// the error names it, and the others still join. A login is
// no history and is never touched. No agent may run on the account: while
// one does (held), nothing moves and the error is a HeldError, which is
// ErrAgentRuns.
func Unify(home, agent, folder string) error {
	agent = canon(agent)
	names, ok := history[agent]
	if !ok {
		return fmt.Errorf("%s has no shared history", agent)
	}
	if err := realDir(folder); err != nil {
		return err
	}
	if by := held(agent, folder); by != nil {
		return by
	}
	def := DefaultDir(home, agent)
	m := mover{aside: asideOf(folder), keep: keepNewer}
	var errs []error
	for _, n := range names {
		errs = append(errs, m.join(def, filepath.Join(folder, n), n))
	}
	return errors.Join(errs...)
}

// Joined tells whether every history entry of the account folder is a link
// to its place in the agent's home.
func Joined(home, agent, folder string) bool {
	agent = canon(agent)
	for _, n := range history[agent] {
		if done, _ := linksTo(filepath.Join(folder, n), filepath.Join(DefaultDir(home, agent), n)); !done {
			return false
		}
	}
	return true
}

// join moves the account's history entry at, named n, into def and leaves
// the link.
func (m mover) join(def, at, n string) error {
	to := filepath.Join(def, n)
	done, err := linksTo(at, to)
	own := err == nil
	if done || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := makeHistory(def, to); err != nil {
		return err
	}
	var kept error
	if own {
		fi, err := os.Lstat(at)
		switch isFile := filepath.Ext(n) != ""; {
		case err != nil:
			return err
		case !isFile && fi.IsDir():
			err = m.tree(at, to, n)
		case isFile && fi.Mode().IsRegular():
			err = m.lines(at, to, n)
		default:
			return fmt.Errorf("%s is not what %s is in the home: it stays as it is", at, n)
		}
		if err != nil && !errors.Is(err, ErrBothKept) {
			return err
		}
		kept = err
	}
	return errors.Join(kept, os.Symlink(to, at))
}

// lines puts the lines of the account's file src behind the home's dst,
// then src goes aside. Lines the home ends with already are not added
// again: a run that was cut between the two steps runs again safely.
func (m mover) lines(src, dst, rel string) error {
	add, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	have, err := os.ReadFile(dst)
	if err != nil {
		return err
	}
	if len(add) > 0 && !bytes.HasSuffix(have, add) {
		if len(have) > 0 && have[len(have)-1] != '\n' {
			add = append([]byte("\n"), add...)
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		_, err = f.Write(add)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	_, err = m.putAside(src, rel)
	return err
}
