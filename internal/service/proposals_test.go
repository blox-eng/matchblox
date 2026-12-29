package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitread"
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
	return proposalWorldOf(t, ruleComments)
}

func proposalWorldOf(t *testing.T, comments []string) (*scanWorld, review.Proposal) {
	t.Helper()
	w := newScanWorld(t, "main")
	w.s.mu.Lock()
	w.s.cur.Sessions = []sample.Session{{Name: "m0", Pane: "%0", Cwd: w.repo, Agent: "claude", SessionID: "s0"}}
	w.s.mu.Unlock()
	st := w.store("feat")
	for i, text := range comments {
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
	w.learnNow(review.RepoKey(t.Context(), gitread.Run, w.repo))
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
	if st, _ := w.s.phoneStateFor(phoneReads{}, nil, ""); len(st.Proposals) != 0 {
		t.Fatalf("a phone that does not read reviews gets %+v", st.Proposals)
	}
	st, ok := w.s.phoneStateFor(phoneReads{reviews: true}, nil, "")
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

// The rule's first message names the rule and the place first, then each
// comment up to 140 characters, in 1200 characters at most, cut on whole
// characters.
func TestRuleBriefHasRoom(t *testing.T) {
	long := strings.Repeat("é—", 200)
	p := review.Proposal{Rule: "Say which file was skipped and why."}
	for range 4 {
		p.Comments = append(p.Comments, review.Comment{Text: long})
	}
	text := rulePrompt(p, 2)
	rule, place, first := strings.Index(text, "Say which file was skipped and why"), strings.Index(text, "a lint rule or a test"), strings.Index(text, "é—")
	if rule < 0 || place < rule || first < place {
		t.Fatalf("the rule and the place do not come first: %s", text)
	}
	cut := string([]rune(long)[:140])
	if strings.Count(text, cut) != 4 || strings.Contains(text, string([]rune(long)[:141])) {
		t.Fatalf("each comment is not cut at 140 characters: %s", text)
	}
	if n := utf8.RuneCountInString(text); n > 1200 || !utf8.ValidString(text) || proto.CheckBrief(text) != nil {
		t.Fatalf("%d characters, valid %v, %v", n, utf8.ValidString(text), proto.CheckBrief(text))
	}
	for range 10 {
		p.Comments = append(p.Comments, review.Comment{Text: long})
	}
	text = rulePrompt(p, 1)
	if n := utf8.RuneCountInString(text); n > 1200 || !strings.Contains(text, "more") {
		t.Fatalf("14 comments: %d characters, and it does not say more are left out: %s", n, text)
	}
	p.Comments = []review.Comment{{Text: "short one"}, {Text: "short two"}, {Text: "short three"}}
	if text := rulePrompt(p, 1); !strings.Contains(text, "short one") || !strings.Contains(text, "short three") || strings.Contains(text, "…") {
		t.Fatalf("short comments are cut: %s", text)
	}
}

// y starts the rule's match with a brief past a typed first message's
// 500 characters; a first message that long from a console is refused.
func TestYesTakesALongBrief(t *testing.T) {
	var comments []string
	for i := range 3 {
		comments = append(comments, fmt.Sprintf("%d %s", i, strings.Repeat("say which file failed and why ", 10)))
	}
	w, p := proposalWorldOf(t, comments)
	w.s.Mux = &muxtest.Fake{}
	w.s.WorktreeStep = func(_ context.Context, dir, branch string) ([]string, string, error) {
		return []string{"git", "-C", dir, "worktree", "add", branch}, dir, nil
	}
	var ran [][]string
	w.s.Actions.Run = func(argv []string) error { ran = append(ran, argv); return nil }
	if res := w.proposalAct(proto.ProposalYesPrefix, p.ID, "1"); res.Err != "" {
		t.Fatal(res.Err)
	}
	brief := rulePrompt(p, 1)
	if utf8.RuneCountInString(brief) <= 500 || !slices.ContainsFunc(ran, func(argv []string) bool { return slices.Contains(argv, brief) }) {
		t.Fatalf("the brief (%d characters) is not the first message: %q", utf8.RuneCountInString(brief), ran)
	}
	text, _ := json.Marshal(proto.NewSession{Where: w.repo, Agent: "claude", First: brief})
	if res := w.s.act(t.Context(), proto.Act{RecID: NewSessionID, Confirm: "y", Text: string(text), Console: true, FromPlaced: true}); res.Err == "" {
		t.Fatal("a console's first message past 500 characters is not refused")
	}
}

// y starts the rule's match in the checkout the proposal came from, the
// one its session pushed from, not the folder that session started in.
func TestYesStartsInTheProposalsCheckout(t *testing.T) {
	w, _ := proposalWorld(t)
	sub := filepath.Join(w.repo, "internal")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	w.s.mu.Lock()
	w.s.cur.Sessions[0].Cwd = sub
	w.s.mu.Unlock()
	w.scan()
	ps := w.s.State().Proposals
	if len(ps) != 1 {
		t.Fatalf("proposals %+v, want one", ps)
	}
	w.s.Mux = &muxtest.Fake{}
	var dirs []string
	w.s.WorktreeStep = func(_ context.Context, dir, branch string) ([]string, string, error) {
		dirs = append(dirs, dir)
		return []string{"git", "-C", dir, "worktree", "add", branch}, dir, nil
	}
	w.s.Actions.Run = func([]string) error { return nil }
	if res := w.proposalAct(proto.ProposalYesPrefix, ps[0].ID, "1"); res.Err != "" {
		t.Fatal(res.Err)
	}
	if !slices.Equal(dirs, []string{realPath(w.repo)}) {
		t.Fatalf("the rule's match started in %q, want %s", dirs, realPath(w.repo))
	}
}

// A rule starts only where a live session works: a checkout an agent
// pushed from, whose session has closed, proposes nothing.
func TestAProposalStartsOnlyWhereAnOwnerLives(t *testing.T) {
	w, _ := proposalWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions = nil
	w.s.mu.Unlock()
	if ps := w.scan(); len(w.s.State().Proposals) != 0 {
		t.Fatalf("proposals %+v with no live session (reviews %+v), want none", w.s.State().Proposals, ps)
	}
}
