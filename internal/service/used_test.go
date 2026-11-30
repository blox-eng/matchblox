package service

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

func readUsed(t *testing.T, path string) state.Used {
	t.Helper()
	u, err := state.ReadUsed(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("used.json: %v", err)
	}
	return u
}

func usedPaths(u state.Used) []string {
	var out []string
	for _, r := range u.Repos {
		out = append(out, r.Path)
	}
	return out
}

func TestNewSessionRecordsWhereItStarted(t *testing.T) {
	s, _ := lifeTest(t)
	s.UsedPath = filepath.Join(t.TempDir(), "used.json")
	api := filepath.Join(t.TempDir(), "api")
	if err := os.Mkdir(api, 0o700); err != nil {
		t.Fatal(err)
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: api + "/", Agent: "claude", Name: "fresh"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if got := usedPaths(readUsed(t, s.UsedPath)); !slices.Equal(got, []string{api}) {
		t.Fatalf("used.json %q", got)
	}
	st, _ := s.stateFor(&client{})
	if st.Used == nil || !slices.Equal(usedPaths(*st.Used), []string{api}) {
		t.Fatalf("snapshot %+v", st.Used)
	}
	// a refused one adds nothing
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: filepath.Join(api, "nope"), Agent: "claude", Name: "x"})); res.Err == "" {
		t.Fatal("not refused")
	}
	if got := usedPaths(readUsed(t, s.UsedPath)); !slices.Equal(got, []string{api}) {
		t.Fatalf("used.json after a refusal %q", got)
	}
}

func TestNewSessionWithABranchRecordsRepoAndWorktree(t *testing.T) {
	s, _ := lifeTest(t)
	s.UsedPath = filepath.Join(t.TempDir(), "used.json")
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(tmp, "api")
	for _, c := range [][]string{{"init", "-q", repo}, {"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", c...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", err, out)
		}
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: repo, Branch: "feat/1-x", Agent: "claude"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	wt := filepath.Join(tmp, "api-feat-1-x")
	got := usedPaths(readUsed(t, s.UsedPath))
	if len(got) != 2 || !slices.Contains(got, repo) || !slices.Contains(got, wt) {
		t.Fatalf("used.json %q", got)
	}
}

func TestUsedIsSentOnceThenOnChange(t *testing.T) {
	s, _ := lifeTest(t)
	s.UsedPath = filepath.Join(t.TempDir(), "used.json")
	s.loadUsed()
	cl := &client{}
	if st, _ := s.stateFor(cl); st.Used == nil {
		t.Fatal("the first snapshot has no Used")
	}
	if st, _ := s.stateFor(cl); st.Used != nil {
		t.Fatalf("unchanged, but sent: %+v", st.Used)
	}
	s.addUsed("/src/api")
	st, _ := s.stateFor(cl)
	if st.Used == nil || !slices.Equal(usedPaths(*st.Used), []string{"/src/api"}) {
		t.Fatalf("after addUsed: %+v", st.Used)
	}
}

func TestUsedNeedsNoScanConsent(t *testing.T) {
	s, _ := lifeTest(t)
	s.Find = nil
	s.ConsentPath = filepath.Join(t.TempDir(), "scan.json")
	if err := state.WriteConsent(s.ConsentPath, state.Consent{Answer: "no"}); err != nil {
		t.Fatal(err)
	}
	s.UsedPath = filepath.Join(t.TempDir(), "used.json")
	if err := state.WriteUsed(s.UsedPath, state.Used{}.Add(s.now(), "/src/old")); err != nil {
		t.Fatal(err)
	}
	s.loadUsed()
	s.addUsed("/src/new")
	st, _ := s.stateFor(&client{})
	if st.Used == nil || !slices.Equal(usedPaths(*st.Used), []string{"/src/new", "/src/old"}) {
		t.Fatalf("%+v", st.Used)
	}
	if got := usedPaths(readUsed(t, s.UsedPath)); len(got) != 2 {
		t.Fatalf("used.json %q", got)
	}
}

// A used.json that does not read keeps its bytes, nothing is moved aside,
// and the list in memory still ranks.
func TestABrokenUsedFileIsNotWrittenOver(t *testing.T) {
	s, _ := cloneTest(t)
	if err := os.WriteFile(s.UsedPath, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.loadUsed()
	s.addUsed("/a")
	if b, _ := os.ReadFile(s.UsedPath); string(b) != "{nope" {
		t.Fatalf("used.json = %q, want it kept", b)
	}
	if _, err := os.Stat(s.UsedPath + ".broken"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("used.json.broken: %v, want none", err)
	}
	st, _ := s.stateFor(&client{})
	if st.Used == nil || !slices.Equal(usedPaths(*st.Used), []string{"/a"}) {
		t.Fatalf("used in memory %+v", st.Used)
	}
	want := []string{"used: used.json does not parse. Move it away, and matchblox starts it empty."}
	if off := s.offLines(); !slices.Equal(off, want) {
		t.Fatalf("off = %q, want %q", off, want)
	}
}

// A used.json repaired in place is read again: its places are kept, the
// ones held in memory while it was off are not written over them.
func TestARepairedUsedFileIsReadAgain(t *testing.T) {
	s, _ := cloneTest(t)
	if err := os.WriteFile(s.UsedPath, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.loadUsed()
	s.addUsed("/a")
	fixed := `{"repos":[{"path":"/src/old","at":"2026-11-30T09:00:00Z"}]}`
	if err := os.WriteFile(s.UsedPath, []byte(fixed), 0o600); err != nil {
		t.Fatal(err)
	}
	s.addUsed("/b")
	if got := usedPaths(readUsed(t, s.UsedPath)); !slices.Equal(got, []string{"/b", "/src/old"}) {
		t.Fatalf("used.json %q, want /b then /src/old", got)
	}
	if off := s.offLines(); len(off) != 0 {
		t.Fatalf("off = %q, want none", off)
	}
}
