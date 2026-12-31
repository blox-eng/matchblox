package accounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// snapshot is every entry under root: a file with its bytes, a link with
// where it points, a folder.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			got[path] = "folder"
		case d.Type()&fs.ModeSymlink != 0:
			to, err := os.Readlink(path)
			got[path] = "link " + to
			return err
		default:
			b, err := os.ReadFile(path)
			got[path] = "file " + string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// unchanged fails with each entry that differs between two snapshots.
func unchanged(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for path, was := range before {
		if is, ok := after[path]; !ok || is != was {
			t.Errorf("%s: %s was %q, is %q", what, path, was, is)
		}
	}
	for path, is := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s: %s is new: %q", what, path, is)
		}
	}
}

// replaced is the one file an account keeps under replaced-<time> at rel.
func replaced(t *testing.T, folder, rel string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(folder, "replaced-*", rel))
	if err != nil || len(found) != 1 {
		t.Fatalf("replaced %s = %v, %v", rel, found, err)
	}
	return found[0]
}

func TestShareConversationRefusesAPathOutOfTheFolder(t *testing.T) {
	home := t.TempDir()
	fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(f, ".credentials.json"), "login")
	write(t, filepath.Join(f, "x.jsonl"), "beside projects")
	write(t, filepath.Join(f, "projects", "x.jsonl"), "above the project")
	write(t, filepath.Join(f, "projects", "p", "a", "b.jsonl"), "below the project")
	write(t, filepath.Join(f, "projects", "p", ".jsonl"), "no id")
	write(t, filepath.Join(f, "projects", "p", "..jsonl"), "a dot")
	link(t, filepath.Join(f, ".credentials.json"), filepath.Join(f, "projects", "p", "login.jsonl"))
	link(t, "../../.credentials.json", filepath.Join(f, "projects", "p", "near.jsonl"))
	before := snapshot(t, home)
	for _, c := range []struct{ project, id string }{
		{"p", "../x"}, {"p", "a/b"}, {"p", `a\b`}, {"p", ""}, {"p", "."}, {"p", ".."},
		{"..", "x"}, {"", "x"}, {".", "x"}, {"p/a", "b"}, {"../projects/p", "login"},
		{"p", "login"}, {"p", "near"},
	} {
		if err := ShareConversation(home, f, c.project, c.id); err == nil {
			t.Errorf("share %q %q: no refusal", c.project, c.id)
		}
		if err := LinkConversation(home, f, c.project, c.id); err == nil {
			t.Errorf("link %q %q: no refusal", c.project, c.id)
		}
	}
	unchanged(t, "a refusal changed the files", before, snapshot(t, home))
}

func TestShareConversationNeverFollowsALinkOut(t *testing.T) {
	t.Run("the projects folder is a link elsewhere", func(t *testing.T) {
		home := t.TempDir()
		fakeClaude(t, home)
		f := Folder(home, "claude", "work")
		write(t, filepath.Join(home, "elsewhere", "p", "c1.jsonl"), "one\n")
		link(t, filepath.Join(home, "elsewhere"), filepath.Join(f, "projects"))
		before := snapshot(t, home)
		if err := ShareConversation(home, f, "p", "c1"); err == nil {
			t.Error("no refusal")
		}
		if err := LinkConversation(home, f, "p", "s"); err == nil {
			t.Error("link: no refusal")
		}
		unchanged(t, "a refusal changed the files", before, snapshot(t, home))
	})
	t.Run("the project is a link", func(t *testing.T) {
		home := t.TempDir()
		fakeClaude(t, home)
		f := Folder(home, "claude", "work")
		write(t, filepath.Join(home, "elsewhere", "c1.jsonl"), "one\n")
		link(t, filepath.Join(home, "elsewhere"), filepath.Join(f, "projects", "p"))
		before := snapshot(t, home)
		if err := ShareConversation(home, f, "p", "c1"); err == nil {
			t.Error("no refusal")
		}
		if err := LinkConversation(home, f, "p", "s"); err == nil {
			t.Error("link: no refusal")
		}
		unchanged(t, "a refusal changed the files", before, snapshot(t, home))
	})
	t.Run("the side folder is a link", func(t *testing.T) {
		home := t.TempDir()
		fakeClaude(t, home)
		f := Folder(home, "claude", "work")
		write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
		write(t, filepath.Join(home, "elsewhere", "secret"), "x")
		link(t, filepath.Join(home, "elsewhere"), filepath.Join(f, "projects", "p", "c1"))
		before := snapshot(t, home)
		if err := ShareConversation(home, f, "p", "c1"); err == nil {
			t.Error("no refusal")
		}
		unchanged(t, "a refusal changed the files", before, snapshot(t, home))
	})
	t.Run("a link inside the side folder stays in the account", func(t *testing.T) {
		home := t.TempDir()
		def := fakeClaude(t, home)
		f := Folder(home, "claude", "work")
		write(t, filepath.Join(f, ".credentials.json"), "login")
		write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
		write(t, filepath.Join(f, "projects", "p", "c1", "tool", "out.txt"), "result")
		link(t, filepath.Join(f, ".credentials.json"), filepath.Join(f, "projects", "p", "c1", "tool", "login"))
		if err := ShareConversation(home, f, "p", "c1"); err != nil {
			t.Fatal(err)
		}
		if got := read(t, filepath.Join(def, "projects", "p", "c1", "tool", "out.txt")); got != "result" {
			t.Errorf("the side file in the home = %q", got)
		}
		for path, what := range snapshot(t, def) {
			if strings.HasPrefix(what, "link ") {
				t.Errorf("the home got a link: %s %s", path, what)
			}
		}
		kept := replaced(t, f, filepath.Join("projects", "p", "c1", "tool", "login"))
		if to, err := os.Readlink(kept); err != nil || to != filepath.Join(f, ".credentials.json") {
			t.Errorf("the link that stayed = %q, %v", to, err)
		}
		if got := read(t, filepath.Join(f, ".credentials.json")); got != "login" {
			t.Errorf("the login = %q", got)
		}
	})
}

func TestShareConversationMovesItOnce(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	write(t, at, "one\ntwo\n")
	write(t, filepath.Join(f, "projects", "p", "c1", "subagents", "a.jsonl"), "sub\n")
	write(t, filepath.Join(f, "projects", "p", "other.jsonl"), "another\n")
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	for range 2 {
		if err := ShareConversation(home, f, "p", "c1"); err != nil {
			t.Fatal(err)
		}
		if isLink(to) || read(t, to) != "one\ntwo\n" {
			t.Errorf("the conversation in the home = %q", read(t, to))
		}
		if got, err := os.Readlink(at); err != nil || got != to {
			t.Errorf("the old place: link = %q, %v", got, err)
		}
		side := filepath.Join(def, "projects", "p", "c1")
		if isLink(side) || read(t, filepath.Join(side, "subagents", "a.jsonl")) != "sub\n" {
			t.Error("the side folder is not in the home")
		}
		if got, err := os.Readlink(filepath.Join(f, "projects", "p", "c1")); err != nil || got != side {
			t.Errorf("the old side folder: link = %q, %v", got, err)
		}
	}
	if isLink(filepath.Join(f, "projects", "p", "other.jsonl")) || exists(filepath.Join(def, "projects", "p", "other.jsonl")) {
		t.Error("another conversation moved too")
	}
	if found, _ := filepath.Glob(filepath.Join(f, "replaced-*")); len(found) != 0 {
		t.Errorf("a move with nothing in its way kept %v", found)
	}
	if fi, err := os.Stat(filepath.Join(def, "projects", "p", "c1")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the side folder in the home: %v, %v", fi, err)
	}
}

func TestShareConversationIsDoneWhenItIsALink(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	if _, err := Prepare(home, "claude", f, LikeDefault); err != nil {
		t.Fatal(err)
	}
	g := Folder(home, "claude", "personal")
	link(t, filepath.Join(def, "projects", "p", "s.jsonl"), filepath.Join(g, "projects", "p", "s.jsonl"))
	before := snapshot(t, home)
	if err := ShareConversation(home, f, "p", "s"); err != nil {
		t.Errorf("projects is the home's: %v", err)
	}
	if err := ShareConversation(home, g, "p", "s"); err != nil {
		t.Errorf("the conversation is a link: %v", err)
	}
	unchanged(t, "a done share changed the files", before, snapshot(t, home))
	if err := ShareConversation(home, g, "p", "none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a conversation the account lacks: %v", err)
	}
}

func TestShareConversationKeepsTheLongerOfTwoThatAgree(t *testing.T) {
	for _, c := range []struct{ name, home, account string }{
		{"the account went on", "one\n", "one\ntwo\n"},
		{"the home went on", "one\ntwo\n", "one\n"},
		{"the same", "one\n", "one\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			def := fakeClaude(t, home)
			f := Folder(home, "claude", "work")
			at := filepath.Join(f, "projects", "p", "c1.jsonl")
			to := filepath.Join(def, "projects", "p", "c1.jsonl")
			write(t, to, c.home)
			write(t, at, c.account)
			write(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl"), c.home)
			write(t, filepath.Join(f, "projects", "p", "c1", "a.jsonl"), c.account)
			if err := ShareConversation(home, f, "p", "c1"); err != nil {
				t.Fatal(err)
			}
			long, short := c.home, c.account
			if len(c.account) > len(c.home) {
				long, short = c.account, c.home
			}
			if got := read(t, to); isLink(to) || got != long {
				t.Errorf("the home keeps %q, want %q", got, long)
			}
			if got, err := os.Readlink(at); err != nil || got != to {
				t.Errorf("the old place: link = %q, %v", got, err)
			}
			if got := read(t, replaced(t, f, filepath.Join("projects", "p", "c1.jsonl"))); got != short {
				t.Errorf("replaced holds %q, want %q", got, short)
			}
			if got := read(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl")); got != long {
				t.Errorf("the side file in the home = %q, want %q", got, long)
			}
			if got := read(t, replaced(t, f, filepath.Join("projects", "p", "c1", "a.jsonl"))); got != short {
				t.Errorf("the replaced side file = %q, want %q", got, short)
			}
		})
	}
}

func TestShareConversationKeepsBothThatDiffer(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\nthe home's\n")
	write(t, at, "one\nthe account's, and longer\n")
	err := ShareConversation(home, f, "p", "c1")
	named := filepath.Join(def, "projects", "p", "c1.work.jsonl")
	if !errors.Is(err, ErrBothKept) || !strings.Contains(err.Error(), to) || !strings.Contains(err.Error(), named) {
		t.Fatalf("err = %v, want both names", err)
	}
	if got := read(t, to); got != "one\nthe home's\n" {
		t.Errorf("the home's = %q", got)
	}
	if got := read(t, named); got != "one\nthe account's, and longer\n" {
		t.Errorf("the account's = %q", got)
	}
	if got, err := os.Readlink(at); err != nil || got != to {
		t.Errorf("the old place: link = %q, %v", got, err)
	}
	if err := ShareConversation(home, f, "p", "c1"); err != nil {
		t.Errorf("again: %v", err)
	}
}

func TestShareConversationAcrossFileSystems(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\n")
	write(t, at, "one\ntwo\n")
	write(t, filepath.Join(f, "projects", "p", "c1", "a.jsonl"), "sub\n")
	setFor(t, &rename, func(from, to string) error {
		if strings.HasPrefix(from, def) != strings.HasPrefix(to, def) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	})
	if err := ShareConversation(home, f, "p", "c1"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, to); isLink(to) || got != "one\ntwo\n" {
		t.Errorf("the home keeps %q", got)
	}
	if got := read(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl")); got != "sub\n" {
		t.Errorf("the side file in the home = %q", got)
	}
	if got, err := os.Readlink(at); err != nil || got != to {
		t.Errorf("the old place: link = %q, %v", got, err)
	}
	var kept []string
	for path, what := range snapshot(t, f) {
		if strings.Contains(path, "replaced-") && strings.HasPrefix(what, "file ") {
			kept = append(kept, what)
		}
	}
	for _, want := range []string{"file one\n", "file one\ntwo\n", "file sub\n"} {
		n := 0
		for _, k := range kept {
			if k == want {
				n++
			}
		}
		if n != 1 {
			t.Errorf("replaced holds %q %d times: %q", want, n, kept)
		}
	}
	for path := range snapshot(t, def) {
		if strings.Contains(filepath.Base(path), ".matchblox-tmp-") {
			t.Errorf("a part of a copy stayed: %s", path)
		}
	}
}

func TestLinkConversationIntoAnAccount(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\ntwo\n")
	write(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl"), "sub\n")

	f := Folder(home, "claude", "personal")
	write(t, filepath.Join(f, "projects", "q", "own.jsonl"), "the account's own\n")
	for range 2 {
		if err := LinkConversation(home, f, "p", "c1"); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(f, "projects", "p", "c1.jsonl")); err != nil || got != to {
			t.Errorf("link = %q, %v", got, err)
		}
		if got, err := os.Readlink(filepath.Join(f, "projects", "p", "c1")); err != nil || got != filepath.Join(def, "projects", "p", "c1") {
			t.Errorf("side link = %q, %v", got, err)
		}
	}
	if isLink(filepath.Join(f, "projects")) || read(t, filepath.Join(f, "projects", "q", "own.jsonl")) != "the account's own\n" {
		t.Error("the account's own projects changed")
	}
	if err := LinkConversation(home, f, "p", "none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a conversation the home lacks: %v", err)
	}

	own := Folder(home, "claude", "spare")
	write(t, filepath.Join(own, "projects", "p", "c1", "a.jsonl"), "the account's\n")
	if err := LinkConversation(home, own, "p", "c1"); err == nil || isLink(filepath.Join(own, "projects", "p", "c1")) {
		t.Errorf("a side folder of the account's own: err = %v", err)
	}

	shared := Folder(home, "claude", "work")
	if _, err := Prepare(home, "claude", shared, LikeDefault); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, home)
	if err := LinkConversation(home, shared, "p", "c1"); err != nil {
		t.Errorf("projects is the home's: %v", err)
	}
	unchanged(t, "a done link changed the files", before, snapshot(t, home))
}

// An older switch copied the conversation into the target: its copy must
// not stay beside the home's.
func TestLinkConversationSharesTheTargetsOwnCopy(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\ntwo\n")
	f := Folder(home, "claude", "personal")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	write(t, at, "one\n")
	if err := LinkConversation(home, f, "p", "c1"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(at); err != nil || got != to {
		t.Errorf("link = %q, %v", got, err)
	}
	if got := read(t, to); got != "one\ntwo\n" {
		t.Errorf("the home keeps %q", got)
	}
	if got := read(t, replaced(t, f, filepath.Join("projects", "p", "c1.jsonl"))); got != "one\n" {
		t.Errorf("replaced holds %q", got)
	}
}
