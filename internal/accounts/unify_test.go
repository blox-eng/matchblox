package accounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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

// Of two files that differ, the account's is the one a session ran on.
func TestShareConversationKeepsTheAccountsOfTwoThatDiffer(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\nthe home's\n")
	write(t, at, "one\nthe account's, and longer\n")
	write(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl"), "the home's side\n")
	write(t, filepath.Join(f, "projects", "p", "c1", "a.jsonl"), "the account's side\n")
	err := ShareConversation(home, f, "p", "c1")
	aside := replaced(t, f, filepath.Join("differs", "projects", "p", "c1.jsonl"))
	if !errors.Is(err, ErrBothKept) || !strings.Contains(err.Error(), to) || !strings.Contains(err.Error(), aside) {
		t.Fatalf("err = %v, want both names", err)
	}
	if got := read(t, to); got != "one\nthe account's, and longer\n" {
		t.Errorf("the id reads %q", got)
	}
	if got := read(t, aside); got != "one\nthe home's\n" {
		t.Errorf("the home's older file = %q", got)
	}
	if got := read(t, filepath.Join(def, "projects", "p", "c1", "a.jsonl")); got != "the account's side\n" {
		t.Errorf("the side file reads %q", got)
	}
	if got := read(t, replaced(t, f, filepath.Join("differs", "projects", "p", "c1", "a.jsonl"))); got != "the home's side\n" {
		t.Errorf("the home's older side file = %q", got)
	}
	if got, err := os.Readlink(at); err != nil || got != to {
		t.Errorf("the old place: link = %q, %v", got, err)
	}
	if err := ShareConversation(home, f, "p", "c1"); err != nil {
		t.Errorf("again: %v", err)
	}
}

// The home holds an older file of the id that went another way: the new
// account resumes what the session wrote.
func TestASwitchResumesTheFileItsSessionRanOn(t *testing.T) {
	m, _ := moveOf(t, "true")
	const ran, older = "A\nB\nlive-1\nlive-2\nlive-3\n", "A\nB\nold-agent-tail\n"
	put(t, filepath.Join(m.From, "projects", m.Project, conv+".jsonl"), ran)
	put(t, inHome(m), older)
	err := m.share()
	if !errors.Is(err, ErrBothKept) {
		t.Fatalf("share: %v", err)
	}
	if got := read(t, filepath.Join(m.To, "projects", m.Project, conv+".jsonl")); got != ran {
		t.Errorf("the new account resumes %q, want the file of the old account %q", got, ran)
	}
	aside := replaced(t, m.From, filepath.Join("differs", "projects", m.Project, conv+".jsonl"))
	if got := read(t, aside); got != older {
		t.Errorf("the home's older file = %q", got)
	}
	if !strings.Contains(err.Error(), inHome(m)) || !strings.Contains(err.Error(), aside) {
		t.Errorf("err = %v, want both names", err)
	}
}

// A session that ran on the home's file goes on with it: the copy the new
// account kept from before gives way.
func TestLinkKeepsTheHomesFile(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	at := filepath.Join(f, "projects", "p", "c1.jsonl")
	to := filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, to, "one\nthe home's\n")
	write(t, at, "one\nthe account's own, and longer\n")
	err := LinkConversation(home, f, "p", "c1")
	aside := replaced(t, f, filepath.Join("differs", "projects", "p", "c1.jsonl"))
	if !errors.Is(err, ErrBothKept) || !strings.Contains(err.Error(), to) || !strings.Contains(err.Error(), aside) {
		t.Fatalf("err = %v, want both names", err)
	}
	if got, err := os.Readlink(at); err != nil || got != to {
		t.Errorf("the account's place: link = %q, %v", got, err)
	}
	if got := read(t, at); got != "one\nthe home's\n" {
		t.Errorf("the id reads %q", got)
	}
	if got := read(t, aside); got != "one\nthe account's own, and longer\n" {
		t.Errorf("the account's own copy = %q", got)
	}
}

// No session says which of two is live: the one written last is.
func TestUnifyKeepsTheNewerOfTwoThatDiffer(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	old, late := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		home, account string
		homeAt, at    time.Time
	}{
		"account-newer": {"one\nthe home's, and longer\n", "one\nthe account's\n", old, late},
		"home-newer":    {"one\nthe home's\n", "one\nthe account's, and longer\n", late, old},
		"one-time":      {"one\nthe home's\n", "one\nthe account's, and longer\n", old, old},
	} {
		for path, f := range map[string]struct {
			body string
			at   time.Time
		}{filepath.Join(def, "projects", "p", name+".jsonl"): {c.home, c.homeAt}, filepath.Join(f, "projects", "p", name+".jsonl"): {c.account, c.at}} {
			write(t, path, f.body)
			if err := os.Chtimes(path, f.at, f.at); err != nil {
				t.Fatal(err)
			}
		}
	}
	err := Unify(home, "claude", f)
	if !errors.Is(err, ErrBothKept) {
		t.Fatalf("err = %v", err)
	}
	for name, want := range map[string]struct{ id, aside string }{
		"account-newer": {"one\nthe account's\n", "one\nthe home's, and longer\n"},
		"home-newer":    {"one\nthe home's\n", "one\nthe account's, and longer\n"},
		"one-time":      {"one\nthe account's, and longer\n", "one\nthe home's\n"},
	} {
		at := filepath.Join(def, "projects", "p", name+".jsonl")
		aside := replaced(t, f, filepath.Join("differs", "projects", "p", name+".jsonl"))
		if got := read(t, at); got != want.id {
			t.Errorf("%s reads %q, want %q", name, got, want.id)
		}
		if got := read(t, aside); got != want.aside {
			t.Errorf("%s: the other = %q, want %q", name, got, want.aside)
		}
		if !strings.Contains(err.Error(), at) || !strings.Contains(err.Error(), aside) {
			t.Errorf("%s: err = %v, want both names", name, err)
		}
	}
	if !Joined(home, "claude", f) {
		t.Error("two files that differ held the account back")
	}
}

// An agent lists and resumes what a projects folder holds: the file that
// gave way is never there.
func TestNoOddNameIsLeftInProjects(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	from, to, idle := Folder(home, "claude", "work"), Folder(home, "claude", "personal"), Folder(home, "claude", "spare")
	for _, dir := range []string{def, from, to, idle} {
		for _, id := range []string{"c1", "c2"} {
			write(t, filepath.Join(dir, "projects", "p", id+".jsonl"), "of "+dir+"\n")
			write(t, filepath.Join(dir, "projects", "p", id, "a.jsonl"), "side of "+dir+"\n")
		}
	}
	m := Move{Conversation: "c1", Home: home, Project: "p", From: from, To: to}
	if err := m.share(); !errors.Is(err, ErrBothKept) {
		t.Fatalf("share: %v", err)
	}
	for _, f := range []string{from, to, idle} {
		if err := Unify(home, "claude", f); !errors.Is(err, ErrBothKept) {
			t.Fatalf("unify %s: %v", f, err)
		}
	}
	known := []string{"projects", "p", "c1", "c2", "c1.jsonl", "c2.jsonl", "a.jsonl", "s.jsonl"}
	for _, dir := range []string{def, from, to, idle} {
		for path := range snapshot(t, filepath.Join(dir, "projects")+string(filepath.Separator)) {
			if !slices.Contains(known, filepath.Base(path)) {
				t.Errorf("a projects folder holds %s", path)
			}
		}
	}
	for _, f := range []string{from, to, idle} {
		// The share and the join can fall into two seconds, and so two folders.
		if in, files := CopiesThatDiffer(f); !strings.HasPrefix(in, "replaced-") || filepath.Base(in) != "differs" || len(files) == 0 {
			t.Errorf("the copies that differ of %s = %q, %q", f, in, files)
		}
	}
	if got, _ := CopiesThatDiffer(def); got != "" {
		t.Errorf("the home holds %q", got)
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

func TestUnifyLeavesAFolderWithALinkOut(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(f, ".credentials.json"), "login")
	write(t, filepath.Join(f, ".claude.json"), "{}")
	write(t, filepath.Join(f, "sessions", strconv.Itoa(endedPID(t))+".json"), "{}")
	write(t, filepath.Join(home, "elsewhere", "p", "c1.jsonl"), "one\n")
	link(t, filepath.Join(home, "elsewhere"), filepath.Join(f, "projects"))
	link(t, filepath.Join(home, "nowhere"), filepath.Join(f, "plans"))
	link(t, filepath.Join(f, ".credentials.json"), filepath.Join(f, "history.jsonl"))
	write(t, filepath.Join(f, "todos", "t.json"), "todo")
	link(t, filepath.Join(f, ".credentials.json"), filepath.Join(f, "todos", "login.json"))
	link(t, filepath.Join(home, "elsewhere"), filepath.Join(f, "todos", "out"))
	before := snapshot(t, filepath.Join(home, "elsewhere"))

	err := Unify(home, "claude", f)
	for _, n := range []string{"projects", "plans", "history.jsonl"} {
		at := filepath.Join(f, n)
		if err == nil || !strings.Contains(err.Error(), at) {
			t.Errorf("%s: the error does not name it: %v", n, err)
		}
	}
	for at, to := range map[string]string{"projects": filepath.Join(home, "elsewhere"), "plans": filepath.Join(home, "nowhere"),
		"history.jsonl": filepath.Join(f, ".credentials.json")} {
		if got, _ := os.Readlink(filepath.Join(f, at)); got != to {
			t.Errorf("%s: link = %q, want it left at %q", at, got, to)
		}
	}
	unchanged(t, "a link out was followed", before, snapshot(t, filepath.Join(home, "elsewhere")))
	if got := read(t, filepath.Join(f, ".credentials.json")); got != "login" || isLink(filepath.Join(f, ".credentials.json")) {
		t.Errorf("the login = %q", got)
	}
	for path, what := range snapshot(t, def) {
		if strings.HasPrefix(what, "link ") || strings.Contains(what, "login") {
			t.Errorf("the home got %s: %s", path, what)
		}
	}
	// What can join does: the rest of the account is not held back.
	if got, err := os.Readlink(filepath.Join(f, "todos")); err != nil || got != filepath.Join(def, "todos") {
		t.Errorf("todos: link = %q, %v", got, err)
	}
	if got := read(t, filepath.Join(def, "todos", "t.json")); got != "todo" {
		t.Errorf("the todo in the home = %q", got)
	}
	for _, n := range []string{"login.json", "out"} {
		if !isLink(replaced(t, f, filepath.Join("todos", n))) {
			t.Errorf("the link todos/%s did not stay in the account as a link", n)
		}
	}
	for _, n := range private["claude"] {
		if isLink(filepath.Join(f, n)) || !exists(filepath.Join(f, n)) {
			t.Errorf("%s of the account changed", n)
		}
	}
	if Joined(home, "claude", f) {
		t.Error("an account with a link out counts as joined")
	}

	g := filepath.Join(home, "linked")
	link(t, f, g)
	if err := Unify(home, "claude", g); err == nil {
		t.Error("an account folder that is a link: no refusal")
	}
	if err := Unify(home, "opencode", f); err == nil {
		t.Error("an agent with no accounts: no refusal")
	}
}

func TestUnifyMovesTheHistoryAndLinks(t *testing.T) {
	for _, mode := range []Mode{LikeDefault, Copy, Empty} {
		home := t.TempDir()
		def := fakeClaude(t, home)
		write(t, filepath.Join(def, "history.jsonl"), "typed at home")
		f := Folder(home, "claude", "work")
		write(t, filepath.Join(f, ".credentials.json"), "login")
		write(t, filepath.Join(f, "sessions", strconv.Itoa(endedPID(t))+".json"), "{}")
		write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
		write(t, filepath.Join(f, "projects", "p", "c1", "subagents", "a.jsonl"), "sub\n")
		write(t, filepath.Join(f, "projects", "q", "c2.jsonl"), "two\n")
		write(t, filepath.Join(f, "history.jsonl"), "typed here\nand here\n")
		write(t, filepath.Join(f, "plans", "a.md"), "plan")
		if _, err := Prepare(home, "claude", f, mode); err != nil {
			t.Fatal(err)
		}
		if Joined(home, "claude", f) {
			t.Fatalf("%s: joined before the move", mode)
		}
		if err := Unify(home, "claude", f); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		for path, want := range map[string]string{
			"projects/p/c1.jsonl": "one\n", "projects/p/c1/subagents/a.jsonl": "sub\n", "projects/q/c2.jsonl": "two\n",
			"projects/p/s.jsonl": "x", "plans/a.md": "plan", "history.jsonl": "typed at home\ntyped here\nand here\n",
		} {
			if got := read(t, filepath.Join(def, path)); got != want {
				t.Errorf("%s: %s in the home = %q, want %q", mode, path, got, want)
			}
		}
		for _, n := range history["claude"] {
			if got, err := os.Readlink(filepath.Join(f, n)); err != nil || got != filepath.Join(def, n) {
				t.Errorf("%s: %s: link = %q, %v", mode, n, got, err)
			}
		}
		if !Joined(home, "claude", f) {
			t.Errorf("%s: not joined after the move", mode)
		}
		if got := read(t, replaced(t, f, "history.jsonl")); got != "typed here\nand here\n" {
			t.Errorf("%s: the account's typed lines are kept as %q", mode, got)
		}
		for _, n := range private["claude"] {
			if n != ".claude.json" && (isLink(filepath.Join(f, n)) || !exists(filepath.Join(f, n))) {
				t.Errorf("%s: %s of the account changed", mode, n)
			}
			if n != ".claude.json" && exists(filepath.Join(def, n)) {
				t.Errorf("%s: %s went into the home", mode, n)
			}
		}
	}
}

func TestUnifyUsesTheRulesOfOneConversation(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	for name, c := range map[string]struct{ home, account string }{
		"longer": {"one\n", "one\ntwo\n"}, "shorter": {"one\ntwo\n", "one\n"}, "same": {"one\n", "one\n"},
		"differs": {"one\nthe home's\n", "one\nthe account's\n"},
	} {
		write(t, filepath.Join(def, "projects", "p", name+".jsonl"), c.home)
		write(t, filepath.Join(f, "projects", "p", name+".jsonl"), c.account)
	}
	err := Unify(home, "claude", f)
	differs := filepath.Join(def, "projects", "p", "differs.jsonl")
	aside := replaced(t, f, filepath.Join("differs", "projects", "p", "differs.jsonl"))
	if !errors.Is(err, ErrBothKept) || !strings.Contains(err.Error(), differs) || !strings.Contains(err.Error(), aside) {
		t.Fatalf("err = %v, want both names", err)
	}
	for path, want := range map[string]string{"longer.jsonl": "one\ntwo\n", "shorter.jsonl": "one\ntwo\n", "same.jsonl": "one\n"} {
		if got := read(t, filepath.Join(def, "projects", "p", path)); got != want {
			t.Errorf("%s in the home = %q, want %q", path, got, want)
		}
	}
	if got := []string{read(t, differs), read(t, aside)}; !slices.Contains(got, "one\nthe home's\n") || !slices.Contains(got, "one\nthe account's\n") {
		t.Errorf("the two that differ = %q", got)
	}
	for _, n := range []string{"longer", "shorter", "same"} {
		if got := read(t, replaced(t, f, filepath.Join("projects", "p", n+".jsonl"))); got != "one\n" {
			t.Errorf("replaced %s = %q", n, got)
		}
	}
	if !Joined(home, "claude", f) {
		t.Error("two files that differ held the account back")
	}
}

// What the home holds whole needs no look: only a copy that differs does.
func TestOnlyACopyThatDiffersIsSetApart(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(def, "history.jsonl"), "typed at home\n")
	write(t, filepath.Join(f, "history.jsonl"), "typed here\n")
	write(t, filepath.Join(def, "projects", "p", "c1.jsonl"), "one\ntwo\n")
	write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
	if err := Unify(home, "claude", f); err != nil {
		t.Fatal(err)
	}
	replaced(t, f, "history.jsonl")
	replaced(t, f, filepath.Join("projects", "p", "c1.jsonl"))
	if got, _ := CopiesThatDiffer(f); got != "" {
		t.Errorf("a join of plain history sets apart %q", got)
	}
}

// A switch shares a conversation while the join is at work on its folder:
// what the join listed as a file, or as a folder, is a link into the home
// by the time it gets there. It never goes into the home, and nothing of
// the home goes out for it.
func TestTheJoinMovesNoLinkIntoTheHome(t *testing.T) {
	for _, c := range []string{"the share inside the join", "the join inside the share"} {
		t.Run(c, func(t *testing.T) {
			home := t.TempDir()
			def := fakeClaude(t, home)
			from, to := Folder(home, "claude", "work"), Folder(home, "claude", "personal")
			write(t, filepath.Join(from, "projects", "p", "c0.jsonl"), "zero\n")
			write(t, filepath.Join(from, "projects", "p", "c1.jsonl"), "A\nB\n")
			write(t, filepath.Join(from, "projects", "p", "c1", "a.jsonl"), "side\n")
			write(t, filepath.Join(from, "projects", "p", "c2.jsonl"), "two\n")
			if err := os.MkdirAll(filepath.Join(to, "projects"), 0o700); err != nil {
				t.Fatal(err)
			}
			m := Move{Conversation: "c1", Home: home, Project: "p", From: from, To: to}
			once := false
			if c == "the share inside the join" {
				setFor(t, &rename, func(a, b string) error {
					err := os.Rename(a, b)
					if !once && filepath.Base(a) == "c0.jsonl" {
						once = true
						if err := m.share(); err != nil {
							t.Errorf("the share: %v", err)
						}
					}
					return err
				})
				if err := Unify(home, "claude", from); err != nil {
					t.Errorf("the join: %v", err)
				}
			} else {
				setFor(t, &rename, func(a, b string) error {
					if !once && filepath.Base(a) == "c1.jsonl" {
						once = true
						if err := Unify(home, "claude", from); err != nil {
							t.Errorf("the join: %v", err)
						}
					}
					return os.Rename(a, b)
				})
				_ = m.share() // it may fail: the join took its file
			}
			if !once {
				t.Fatal("the two never met")
			}
			for rel, want := range map[string]string{"c0.jsonl": "zero\n", "c1.jsonl": "A\nB\n", "c2.jsonl": "two\n", filepath.Join("c1", "a.jsonl"): "side\n"} {
				at := filepath.Join(def, "projects", "p", rel)
				if fi, err := os.Lstat(at); err != nil || !fi.Mode().IsRegular() {
					t.Errorf("%s in the home is no file: %v, %v", rel, fi, err)
				} else if got := read(t, at); got != want {
					t.Errorf("%s in the home = %q, want %q", rel, got, want)
				}
			}
			if fi, err := os.Lstat(filepath.Join(def, "projects", "p", "c1")); err != nil || !fi.IsDir() {
				t.Errorf("the side folder in the home: %v, %v", fi, err)
			}
			if !Joined(home, "claude", from) {
				t.Error("the account did not join")
			}
			if got, _ := CopiesThatDiffer(from); got != "" {
				t.Errorf("one conversation is set apart as two that differ: %q", got)
			}
		})
	}
}

// A link that takes the file's place right before its move gets no name
// in the home, and stays where it is.
func TestANewNameIsNeverALink(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, filepath.Join(dir, "real"), "one\n")
	if err := os.Symlink(filepath.Join(dir, "real"), src); err != nil {
		t.Fatal(err)
	}
	err := moveNew(src, dst)
	if isLink(dst) {
		t.Errorf("the new name is a link: %v", err)
	}
	if err != nil && !isLink(src) {
		t.Errorf("the move failed and its link is gone: %v", err)
	}
	write(t, dst, "kept\n")
	if err := moveNew(filepath.Join(dir, "real"), dst); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a move to a name that is taken: %v", err)
	}
	if got := read(t, dst); got != "kept\n" {
		t.Errorf("the file that had the name = %q", got)
	}
}

// The pane of a console's switch shares the conversation in the instant
// between the join's look at its file and the join's move of it: the join
// finds the home's file there and puts nothing over it.
func TestTheJoinNeverPutsALinkOverAFileOfTheHome(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	from, to := Folder(home, "claude", "work"), Folder(home, "claude", "personal")
	write(t, filepath.Join(from, "projects", "p", "c0.jsonl"), "zero\n")
	write(t, filepath.Join(from, "projects", "p", "c1.jsonl"), "A\nB\n")
	write(t, filepath.Join(from, "projects", "p", "c2.jsonl"), "two\n")
	if err := os.MkdirAll(filepath.Join(to, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	m := Move{Conversation: "c1", Home: home, Project: "p", From: from, To: to}
	once, real := false, rename
	setFor(t, &rename, func(a, b string) error {
		if !once && filepath.Base(a) == "c1.jsonl" {
			once = true
			if err := m.share(); err != nil {
				t.Errorf("the share: %v", err)
			}
		}
		return real(a, b)
	})
	_ = Unify(home, "claude", from) // it may fail: the share took its file
	if !once {
		t.Fatal("the two never met")
	}
	at := filepath.Join(def, "projects", "p", "c1.jsonl")
	if fi, err := os.Lstat(at); err != nil {
		t.Fatal(err)
	} else if !fi.Mode().IsRegular() {
		t.Fatalf("c1.jsonl in the home is no file: %v", fi.Mode())
	}
	if got := read(t, at); got != "A\nB\n" {
		t.Errorf("c1.jsonl in the home = %q", got)
	}
}

// FAT, a VM's shared folder and some network mounts make no second name of
// a file: the join still moves the history there.
func TestAMoveWhereNoHardLinkIsAllowedStillMoves(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	from := Folder(home, "claude", "work")
	write(t, filepath.Join(from, "projects", "p", "c1.jsonl"), "A\nB\n")
	setFor(t, &hardLink, func(a, b string) error {
		return &os.LinkError{Op: "link", Old: a, New: b, Err: syscall.EPERM}
	})
	if err := Unify(home, "claude", from); err != nil {
		t.Fatal(err)
	}
	if !Joined(home, "claude", from) {
		t.Error("not joined")
	}
	if got := read(t, filepath.Join(def, "projects", "p", "c1.jsonl")); got != "A\nB\n" {
		t.Errorf("c1.jsonl in the home = %q", got)
	}
}

// Without a hard link the move still never replaces: a file that took the
// name in the home since the join looked keeps it.
func TestAMoveWhereNoHardLinkIsAllowedNeverReplaces(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	from := Folder(home, "claude", "work")
	own, at := filepath.Join(from, "projects", "p", "c1.jsonl"), filepath.Join(def, "projects", "p", "c1.jsonl")
	write(t, own, "A\nB\n")
	setFor(t, &hardLink, func(a, b string) error {
		if a == own {
			write(t, b, "the home's\n")
		}
		return &os.LinkError{Op: "link", Old: a, New: b, Err: syscall.EPERM}
	})
	if err := Unify(home, "claude", from); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Unify = %v, want that the name is taken", err)
	}
	if got := read(t, at); got != "the home's\n" {
		t.Errorf("c1.jsonl in the home = %q", got)
	}
	if got := read(t, own); got != "A\nB\n" {
		t.Errorf("c1.jsonl of the account = %q", got)
	}
}

func TestUnifyRunsAgainSafely(t *testing.T) {
	home := t.TempDir()
	def := fakeClaude(t, home)
	f := Folder(home, "claude", "work")
	write(t, filepath.Join(f, "projects", "p", "c1.jsonl"), "one\n")
	write(t, filepath.Join(f, "history.jsonl"), "typed here\n")
	if err := Unify(home, "claude", f); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, home)
	if err := Unify(home, "claude", f); err != nil {
		t.Fatal(err)
	}
	unchanged(t, "a second run", before, snapshot(t, home))

	// A run that was cut after it added the typed lines adds them once.
	g := Folder(home, "claude", "personal")
	write(t, filepath.Join(g, "history.jsonl"), "typed here\n")
	if err := Unify(home, "claude", g); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(def, "history.jsonl")); got != "typed here\n" {
		t.Errorf("the home's typed lines = %q", got)
	}

	// An account that shared one conversation before keeps no second file.
	h := Folder(home, "claude", "spare")
	write(t, filepath.Join(h, "projects", "p", "c2.jsonl"), "two\n")
	write(t, filepath.Join(h, "projects", "p", "c3.jsonl"), "three\n")
	if err := ShareConversation(home, h, "p", "c2"); err != nil {
		t.Fatal(err)
	}
	if err := Unify(home, "claude", h); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"c2": "two\n", "c3": "three\n"} {
		at := filepath.Join(def, "projects", "p", id+".jsonl")
		if got := read(t, at); isLink(at) || got != want {
			t.Errorf("%s in the home = %q", id, got)
		}
	}
	if !Joined(home, "claude", h) {
		t.Error("not joined")
	}
}

func TestUnifyOfACodexAccount(t *testing.T) {
	home := t.TempDir()
	def := DefaultDir(home, "codex")
	write(t, filepath.Join(def, "sessions", "2026", "12", "30", "rollout-a.jsonl"), "a\n")
	f := Folder(home, "codex", "work")
	write(t, filepath.Join(f, "auth.json"), "login")
	write(t, filepath.Join(f, "sessions", "2026", "12", "30", "rollout-b.jsonl"), "b\n")
	write(t, filepath.Join(f, "sessions", "2026", "12", "31", "rollout-c.jsonl"), "c\n")
	write(t, filepath.Join(f, "archived_sessions", "rollout-d.jsonl"), "d\n")
	write(t, filepath.Join(f, "history.jsonl"), "typed here\n")
	if err := Unify(home, "codex", f); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"sessions/2026/12/30/rollout-a.jsonl": "a\n", "sessions/2026/12/30/rollout-b.jsonl": "b\n",
		"sessions/2026/12/31/rollout-c.jsonl": "c\n", "archived_sessions/rollout-d.jsonl": "d\n", "history.jsonl": "typed here\n",
	} {
		if got := read(t, filepath.Join(def, path)); got != want {
			t.Errorf("%s in the home = %q, want %q", path, got, want)
		}
	}
	for _, n := range history["codex"] {
		if got, err := os.Readlink(filepath.Join(f, n)); err != nil || got != filepath.Join(def, n) {
			t.Errorf("%s: link = %q, %v", n, got, err)
		}
	}
	if got := read(t, filepath.Join(f, "auth.json")); got != "login" || isLink(filepath.Join(f, "auth.json")) || exists(filepath.Join(def, "auth.json")) {
		t.Errorf("the login = %q", got)
	}
}
