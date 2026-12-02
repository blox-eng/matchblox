package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

var ruleComments = []string{
	"Skipped with no word. Say which file and why.",
	"This fails silently — say which file failed and why.",
	"No message when the file is skipped: name the file and the reason.",
}

// proposalWorld is a scan world whose match m0 runs claude in the
// repository, three like comments sent in its reviews, an AGENTS.md in
// the checkout and a config.toml; the model proposed the rule after a
// send, and the scan shows it.
func proposalWorld(t *testing.T) (*scanWorld, review.Proposal) {
	t.Helper()
	w := newScanWorld(t, "main")
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "m0", Pane: "%0", Cwd: w.repo, Agent: "claude", SessionID: "s0"}}
	w.s.mu.Unlock()
	st := w.store("feat")
	for i, text := range ruleComments {
		head := "head" + string(rune('a'+i))
		if err := st.Comment(review.Comment{File: "internal/sync/run.go", Line: 10 + i, Side: "new", Code: "return nil", Text: text, Head: head}); err != nil {
			t.Fatal(err)
		}
		if err := st.Sent(head); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(w.repo, "AGENTS.md"), []byte("# Agents\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(config.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), []byte("[review]\ngate = \"sensitive\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.s.LookPath = func(cmd string) (string, error) { return "/usr/bin/" + cmd, nil }
	w.s.LearnRun = (&fakeModel{out: envelope(threeIDs)}).run
	w.s.learnLog = &syncBuffer{}
	w.learnNow(review.RepoKey(t.Context(), gitscan.Git, w.repo))
	w.scan()
	ps := w.s.State().Proposals
	if len(ps) != 1 {
		t.Fatalf("the scan proposes %+v, want one rule", ps)
	}
	if ps[0].Session != "m0" {
		t.Fatalf("the proposal names session %q, want m0", ps[0].Session)
	}
	return w, ps[0]
}

// files are the bytes of every file the owner keeps: the review stores
// and history of the repository, config.toml and the checkout's AGENTS.md.
func (w *scanWorld) files() map[string]string {
	w.t.Helper()
	out := map[string]string{}
	for _, p := range []string{config.Path(), filepath.Join(w.repo, "AGENTS.md")} {
		b, err := os.ReadFile(p)
		if err != nil {
			w.t.Fatal(err)
		}
		out[p] = string(b)
	}
	err := filepath.WalkDir(w.s.reviewsRoot(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// changed is the files of after that are not in before byte for byte.
func changed(before, after map[string]string) []string {
	var out []string
	for p, b := range after {
		if was, ok := before[p]; !ok || was != b {
			out = append(out, filepath.Base(p))
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			out = append(out, filepath.Base(p)+" (gone)")
		}
	}
	slices.Sort(out)
	return out
}

func (w *scanWorld) proposalAct(prefix, id, text string) proto.Result {
	w.t.Helper()
	return w.s.act(w.t.Context(), proto.Act{RecID: prefix + id, Text: text, Console: true, FromPlaced: true})
}

// TestNoLeavesAllAsItWas: n writes only a dismissal of the cluster; the
// comments, the history, the config and AGENTS.md are as they were, and
// the next scan proposes it no more.
func TestNoLeavesAllAsItWas(t *testing.T) {
	w, p := proposalWorld(t)
	before := w.files()
	if res := w.proposalAct(proto.ProposalNoPrefix, p.ID, ""); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := changed(before, w.files()); !slices.Equal(got, []string{"proposals.json"}) {
		t.Fatalf("n changed %q, want only proposals.json", got)
	}
	w.scan()
	if ps := w.s.State().Proposals; len(ps) != 0 {
		t.Fatalf("the next scan proposes %+v again", ps)
	}
	if res := w.proposalAct(proto.ProposalNoPrefix, p.ID, ""); res.Err == "" {
		t.Fatal("a second n on a dropped proposal: no error")
	}
}

// TestYesStartsAMatch: y sends today's new:session act, on branch
// rule/<slug>, with a first message that names the rule, the three
// comments and the place picked; it keeps only that the rule was taken.
func TestYesStartsAMatch(t *testing.T) {
	w, p := proposalWorld(t)
	w.s.Mux = &muxtest.Fake{}
	w.s.LookPath = func(cmd string) (string, error) { return "/usr/bin/" + cmd, nil }
	var branches []string
	w.s.WorktreeStep = func(_ context.Context, dir, branch string) ([]string, string, error) {
		branches = append(branches, branch)
		return []string{"git", "-C", dir, "worktree", "add", branch}, dir, nil
	}
	var ran [][]string
	w.s.Actions.Run = func(argv []string) error { ran = append(ran, argv); return nil }
	before := w.files()
	if res := w.proposalAct(proto.ProposalYesPrefix, p.ID, "2"); res.Err != "" {
		t.Fatal(res.Err)
	}
	if !slices.Equal(branches, []string{"rule/" + p.Slug}) || p.Slug == "" {
		t.Fatalf("the new session's branches %q, want rule/%s", branches, p.Slug)
	}
	var start string
	for _, argv := range ran {
		if len(argv) > 1 && argv[0] == "fake" && argv[1] == "start" {
			start = strings.Join(argv, " ")
		}
	}
	if start == "" {
		t.Fatalf("no session started: ran %q", ran)
	}
	for _, want := range append([]string{strings.TrimSuffix(p.Rule, "."), "a lint rule or a test"}, ruleComments...) {
		if !strings.Contains(start, want) {
			t.Errorf("the first message does not name %q: %s", want, start)
		}
	}
	// Any match's start records the remote's default branch, for the gate.
	if got := changed(before, w.files()); !slices.Equal(slices.DeleteFunc(got, func(f string) bool { return f == "remotes%.json" }), []string{"proposals.json"}) {
		t.Fatalf("y changed %q, want only proposals.json", got)
	}
	w.scan()
	if ps := w.s.State().Proposals; len(ps) != 0 {
		t.Fatalf("a rule taken is proposed again: %+v", ps)
	}
}

// A proposal act is the owner's: never from a match's pane, nor from a
// client that is no console or phone.
func TestProposalActsAreTheOwners(t *testing.T) {
	w, p := proposalWorld(t)
	for _, a := range []proto.Act{
		{RecID: proto.ProposalNoPrefix + p.ID},
		{RecID: proto.ProposalNoPrefix + p.ID, Console: true, From: "%0", FromPlaced: true},
	} {
		if res := w.s.act(t.Context(), a); res.Err != noReview {
			t.Errorf("%+v: %q, want %q", a, res.Err, noReview)
		}
	}
	if ps := w.s.State().Proposals; len(ps) != 1 {
		t.Fatalf("a refused act dropped the proposal: %+v", ps)
	}
}

// The proposal reaches Pocket's state for a phone that reads reviews,
// with the rule and the comments' words, and no repository or path.
func TestProposalReachesPocket(t *testing.T) {
	w, p := proposalWorld(t)
	w.s.mu.Lock()
	w.s.have = true
	w.s.mu.Unlock()
	if st, _ := w.s.phoneStateFor(false); len(st.Proposals) != 0 {
		t.Fatalf("a phone that does not read reviews gets %+v", st.Proposals)
	}
	st, ok := w.s.phoneStateFor(true)
	if !ok || len(st.Proposals) != 1 {
		t.Fatalf("the phone gets %+v", st.Proposals)
	}
	got := st.Proposals[0]
	if got.ID != p.ID || got.Rule != p.Rule || !slices.Equal(got.Comments, ruleComments) {
		t.Fatalf("the phone's proposal %+v", got)
	}
	if raw := fmtJSON(t, got); strings.Contains(raw, p.Repo) || strings.Contains(raw, "run.go") || strings.Contains(raw, w.repo) {
		t.Fatalf("the phone's proposal names the repository or a path: %s", raw)
	}
}

func fmtJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
