package gitread_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// Each test plants a program the way an agent can, proves the real git
// runs it, then reads the repository with every caller's argv and finds
// that nothing ran.

func TestHostileSignatureProgram(t *testing.T) {
	for _, tc := range []struct{ name, format, block string }{
		{"openpgp", "openpgp", "PGP SIGNATURE"},
		{"ssh", "ssh", "SSH SIGNATURE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			dir := f.repo(map[string]string{"a.txt": "one\n"})
			base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
			tree := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD^{tree}"))
			body := "tree " + tree + "\nparent " + base + "\n" +
				"author alice <alice@example.com> 1700000000 +0000\n" +
				"committer alice <alice@example.com> 1700000000 +0000\n" +
				"gpgsig -----BEGIN " + tc.block + "-----\n U1NIU0lH\n -----END " + tc.block + "-----\n\nsigned\n"
			raw := filepath.Join(t.TempDir(), "commit")
			write(t, raw, body)
			head := strings.TrimSpace(f.git(dir, "hash-object", "-t", "commit", "-w", raw))
			f.git(dir, "update-ref", "refs/heads/main", head)
			script, marker := planted(t, "exit 1")
			signers := filepath.Join(t.TempDir(), "allowed")
			write(t, signers, "")
			for k, v := range map[string]string{
				"log.showSignature": "true", "gpg.format": tc.format, "gpg.program": script,
				"gpg.ssh.program": script, "gpg.ssh.allowedSignersFile": signers,
			} {
				f.git(dir, "config", k, v)
			}
			proveRuns(t, f, dir, marker, "log", "-1")
			outs := readAll(t, dir, marker, base, head)
			if got := outs["log --reverse --format=%h%x00%s --end-of-options "+base+".."+head]; got != head[:7]+"\x00signed\n" {
				t.Errorf("log = %q, want the signed commit", got)
			}
		})
	}
}

func TestHostileReplaceRef(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "a.txt"), "real\n")
	real := f.commit(dir, "real")
	f.git(dir, "checkout", "-q", "-b", "other", base)
	write(t, filepath.Join(dir, "a.txt"), "stand-in\n")
	standIn := f.commit(dir, "stand-in")
	f.git(dir, "checkout", "-q", "main")
	f.git(dir, "replace", real, standIn)
	if got, _ := f.try(dir, "log", "-1", "--format=%s", "main"); got != "stand-in\n" {
		t.Fatalf("git without the flags reads %q: the replace ref is not planted", got)
	}
	outs := readAll(t, dir, filepath.Join(t.TempDir(), "never"), base, "main")
	if got := outs["log --reverse --format=%h%x00%s --end-of-options "+base+"..main"]; got != real[:7]+"\x00real\n" {
		t.Errorf("log = %q, want the real commit", got)
	}
	if got := outs["rev-parse --verify --quiet --end-of-options main^{commit}"]; got != real+"\n" {
		t.Errorf("rev-parse = %q, want %s", got, real)
	}
	diff := outs["diff -U3 --no-color --no-ext-diff --no-textconv -M --end-of-options "+base+" main"]
	if !strings.Contains(diff, "+real\n") || strings.Contains(diff, "stand-in") {
		t.Errorf("diff shows the stand-in:\n%s", diff)
	}
}

func TestHostileGraft(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "a.txt"), "two\n")
	f.commit(dir, "two")
	write(t, filepath.Join(dir, "a.txt"), "three\n")
	head := f.commit(dir, "three")
	write(t, filepath.Join(dir, ".git", "info", "grafts"), head+"\n")
	if got, _ := f.try(dir, "rev-list", "--count", "HEAD"); got != "1\n" {
		t.Fatalf("git without the flags counts %q: the graft is not planted", got)
	}
	outs := readAll(t, dir, filepath.Join(t.TempDir(), "never"), base, head)
	if got := outs["rev-list --count --end-of-options "+base+".."+head]; got != "2\n" {
		t.Errorf("rev-list --count = %q, want 2: the graft cut the history", got)
	}
	if got := outs["merge-base --end-of-options "+base+" "+head]; got != base+"\n" {
		t.Errorf("merge-base = %q, want %s", got, base)
	}
}

func TestHostileSubmoduleDiff(t *testing.T) {
	f := newFixture(t)
	sub := f.repo(map[string]string{"f": "one\n", ".gitattributes": "* diff=evil\n"})
	top := f.repo(map[string]string{"x": "x\n"})
	base := strings.TrimSpace(f.git(top, "rev-parse", "HEAD"))
	f.git(top, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	head := f.commit(top, "add sub")
	script, marker := planted(t, `cat "$1"`)
	in := filepath.Join(top, "sub")
	f.git(in, "config", "diff.evil.textconv", script)
	f.git(in, "config", "diff.evil.command", script)
	write(t, filepath.Join(in, "f"), "two\n")
	f.commit(in, "sub moves")
	write(t, filepath.Join(in, "f"), "three\n")
	f.git(top, "config", "diff.submodule", "diff")
	proveRuns(t, f, top, marker, "diff")
	outs := readAll(t, top, marker, base, head)
	if got := outs["diff -U3 --no-color --no-ext-diff --no-textconv -M --end-of-options "+base+" "+head]; !strings.Contains(got, "+Subproject commit ") {
		t.Errorf("diff does not show the submodule's commit:\n%s", got)
	}
	if got := outs["status --porcelain=v1 -z --no-renames"]; got != " M sub\x00" {
		t.Errorf("status = %q, want the moved submodule", got)
	}
}

func TestHostilePartialClone(t *testing.T) {
	for _, tc := range []struct{ name, url, uploadpack string }{
		{"upload-pack", "", "planted"},
		{"ext url", "ext", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			src := f.repo(map[string]string{"a.txt": "one\n"})
			dir := filepath.Join(t.TempDir(), "pc")
			f.git(filepath.Dir(dir), "clone", "-q", src, dir)
			base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
			script, marker := planted(t, "exit 1")
			url := src
			if tc.url == "ext" {
				url = "ext::sh " + script
			}
			for _, kv := range [][2]string{
				{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "evil"},
				{"remote.evil.url", url}, {"remote.evil.promisor", "true"},
				{"remote.evil.partialclonefilter", "blob:none"},
				{"protocol.ext.allow", "always"}, {"protocol.file.allow", "always"},
			} {
				f.git(dir, "config", kv[0], kv[1])
			}
			if tc.uploadpack != "" {
				f.git(dir, "config", "remote.evil.uploadpack", script)
			}
			proveRuns(t, f, dir, marker, "cat-file", "-e", strings.Repeat("1", 40))
			for args, out := range readAll(t, dir, marker, base, "HEAD") {
				if !strings.Contains(out, "error: gitread: refused") {
					t.Errorf("gitread %s = %q, want a refusal", args, out)
				}
			}
		})
	}
}

func TestHostileFilter(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n", ".gitattributes": "* filter=x\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "a.txt"), "two\n")
	head := f.commit(dir, "two")
	script, marker := planted(t, "cat")
	for _, k := range []string{"filter.x.clean", "filter.x.smudge", "filter.x.process"} {
		f.git(dir, "config", k, script)
	}
	// The same size as "two\n": git status then reads the file, so it runs
	// the clean filter. A new size reads as changed from stat alone, and the
	// filter ran only when the index was racily clean (flaked on macOS CI).
	write(t, filepath.Join(dir, "a.txt"), "six\n")
	proveRuns(t, f, dir, marker, "status")
	outs := readAll(t, dir, marker, base, head)
	if got := outs["status --porcelain=v1 -z --no-renames"]; got != " M a.txt\x00" {
		t.Errorf("status = %q, want the changed file", got)
	}
	if got := outs["diff -U3 --no-color --no-ext-diff --no-textconv -M --end-of-options "+base]; !strings.Contains(got, "-one\n+six\n") {
		t.Errorf("diff against the working tree:\n%s", got)
	}
}

func TestHostileTextconv(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n", ".gitattributes": "* diff=x\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "a.txt"), "two\n")
	head := f.commit(dir, "two")
	script, marker := planted(t, `cat "$1"`)
	f.git(dir, "config", "diff.x.textconv", script)
	write(t, filepath.Join(dir, "a.txt"), "three\n")
	write(t, filepath.Join(dir, "new.txt"), "new\n")
	proveRuns(t, f, dir, marker, "diff", base, head)
	outs := readAll(t, dir, marker, base, head)
	if got := outs["diff -U3 --no-color --no-ext-diff --no-textconv -M --end-of-options "+base+" "+head]; !strings.Contains(got, "-one\n+two\n") {
		t.Errorf("diff:\n%s", got)
	}
	out, err := gitread.Run(context.Background(), dir, "diff", "--no-index", "-U3", "--no-color", "--no-ext-diff", "--no-textconv", "--", os.DevNull, "new.txt")
	if ran(marker) {
		t.Fatal("diff --no-index ran the planted program")
	}
	if err != nil || !strings.Contains(string(out), "+new\n") {
		t.Errorf("diff --no-index = %q, %v", out, err)
	}
}

func TestHostileFsmonitor(t *testing.T) {
	f := newFixture(t)
	dir := f.repo(map[string]string{"a.txt": "one\n"})
	base := strings.TrimSpace(f.git(dir, "rev-parse", "HEAD"))
	write(t, filepath.Join(dir, "a.txt"), "two\n")
	head := f.commit(dir, "two")
	script, marker := planted(t, "exit 1")
	f.git(dir, "config", "core.fsmonitor", script)
	write(t, filepath.Join(dir, "a.txt"), "three\n")
	proveRuns(t, f, dir, marker, "status")
	outs := readAll(t, dir, marker, base, head)
	if got := outs["status --porcelain=v1 -z --no-renames"]; got != " M a.txt\x00" {
		t.Errorf("status = %q, want the changed file", got)
	}
}
