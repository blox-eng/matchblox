package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// armSignatureCheck sets the checkout's config to check each commit's
// signature with a program that leaves marker, and is marker.
func (w *scanWorld) armSignatureCheck() string {
	w.t.Helper()
	marker := filepath.Join(w.t.TempDir(), "ran")
	script := filepath.Join(w.t.TempDir(), "sig.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a test's own helper
		w.t.Fatal(err)
	}
	for _, kv := range [][2]string{{"log.showSignature", "true"}, {"gpg.program", script}, {"gpg.ssh.program", script}, {"gpg.x509.program", script}} {
		w.git(w.repo, "config", kv[0], kv[1])
	}
	return marker
}

// signedCommit commits name on the branch checked out as a commit that
// carries a signature, and is its sha.
func (w *scanWorld) signedCommit(name string) string {
	w.t.Helper()
	w.commit(name)
	tree := w.git(w.repo, "rev-parse", "HEAD^{tree}")
	parent := w.git(w.repo, "rev-parse", "HEAD^")
	body := "tree " + tree + "\nparent " + parent +
		"\nauthor t <t@t> 1700000000 +0000\ncommitter t <t@t> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----\n\nsigned " + name + "\n"
	cmd := exec.Command("git", "hash-object", "-t", "commit", "-w", "--stdin") //nolint:gosec // the test's own git
	cmd.Dir, cmd.Stdin = w.repo, strings.NewReader(body)
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatal(err)
	}
	sha := strings.TrimSpace(string(out))
	w.git(w.repo, "reset", "-q", "--hard", sha)
	return sha
}

// Hostile: the agent's config checks commit signatures with a program of
// its own, and a commit carries a signature. Neither the scan, nor the
// push act, nor the review's read runs that program as the service.
func TestTheServicesGitRunsNoSignatureProgram(t *testing.T) {
	w := mainWorld(t)
	w.git(w.repo, "checkout", "-q", "main")
	head := w.signedCommit(".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.s.PeerPane = func(int) string { return "" }
	marker := w.armSignatureCheck()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the test's own setup ran the program")
	}
	w.scan()
	_ = pushOver(t, w.s, 4242, w.askOf("main", head))
	if _, err := review.LoadAt(t.Context(), scanGit, w.repo, head+"^", head); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the service's git ran the checkout's signature program")
	}
}

// Hostile: a process asks the service about a push from a folder no match
// works in. The service reads nothing there and refuses.
func TestAPushFromAFolderOfNoMatchIsRefused(t *testing.T) {
	w := newScanWorld(t, "main")
	w.s.PeerPane = func(int) string { return "" }
	planted := filepath.Join(t.TempDir(), "planted")
	w.git(filepath.Dir(planted), "clone", "-q", w.remote, planted)
	head := w.git(planted, "rev-parse", "HEAD")
	ask := proto.PushAsk{Dir: planted, Remote: "origin", URL: w.remote,
		Refs: "refs/heads/feat " + head + " refs/heads/feat " + strings.Repeat("0", 40) + "\n"}
	if why := pushOver(t, w.s, 4242, ask); !strings.Contains(why, "no match") {
		t.Fatalf("got %q, want a refusal: no match works in %s", why, planted)
	}
	ps, err := kept(w.s)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(ps, func(p review.PushRecord) bool { return p.Dir == planted }) {
		t.Fatalf("pushes %+v: a folder of no match is recorded", ps)
	}
	if why := pushOver(t, w.s, 4242, w.askOf("feat", w.commit("notes.txt"))); why != "" {
		t.Fatalf("a push from the match's checkout waits: %q", why)
	}
}
