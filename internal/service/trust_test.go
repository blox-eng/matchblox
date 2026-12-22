package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/gitread/gitreadtest"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// trusts tells if Claude Code's config in folder trusts root.
func trusts(t *testing.T, folder, root string) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(folder, ".claude.json"))
	if err != nil {
		return false
	}
	var c struct {
		Projects map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c.Projects[root].Trusted
}

func TestAStartTrustsTheFolderThePersonChose(t *testing.T) {
	s, _, home := accountTest(t)
	work := prepared(t, home, "claude", "work")
	on, side := realPath(t.TempDir()), realPath(t.TempDir())
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: on, Agent: "claude", Name: "one"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if !trusts(t, home, realPath(s.matchContextRoot())) {
		t.Error("Claude Code asks about the match's own brief at each start")
	}
	if !trusts(t, home, on) {
		t.Error("a start on the default does not trust its folder")
	}
	if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: side, Agent: "claude", Name: "two", Account: "work"})); res.Err != "" {
		t.Fatal(res.Err)
	}
	if !trusts(t, work, side) || trusts(t, home, side) {
		t.Error("a start on an account trusts its folder there, and only there")
	}
}

// Hostile: each of these would trust a folder nobody chose, for good.
func TestAStartTrustsNoFolderNobodyChose(t *testing.T) {
	s, _, home := accountTest(t)
	s.publish(lifeSnap(false), func(state.Doc) {})
	start := func(where, name string, change func(*proto.Act, *proto.NewSession)) string {
		n := proto.NewSession{Where: where, Agent: "claude", Name: name}
		a := newAct(t, n)
		change(&a, &n)
		b, _ := json.Marshal(n)
		a.Text = string(b)
		if res := s.act(t.Context(), a); res.Err != "" && a.Console {
			t.Fatalf("%s: %s", name, res.Err)
		}
		return realPath(where)
	}
	for name, change := range map[string]func(*proto.Act, *proto.NewSession){
		"by-agent": func(a *proto.Act, _ *proto.NewSession) { a.From, a.FromPlaced, a.Console = "%1", true, false },
		"console":  func(a *proto.Act, _ *proto.NewSession) { a.From, a.FromPlaced = "%1", true },
		"relayed":  func(a *proto.Act, _ *proto.NewSession) { a.FromKnown = true },
		"unplaced": func(a *proto.Act, _ *proto.NewSession) { a.From, a.FromPlaced, a.Console = "", false, false },
		"cloned":   func(_ *proto.Act, n *proto.NewSession) { n.Cloned = true },
		"codex":    func(_ *proto.Act, n *proto.NewSession) { n.Agent = "codex" },
	} {
		if root := start(t.TempDir(), name, change); trusts(t, home, root) {
			t.Errorf("%s: the folder is trusted", name)
		}
		_ = os.Remove(filepath.Join(home, ".claude.json"))
	}
	if root := start(home, "at-home", func(*proto.Act, *proto.NewSession) {}); trusts(t, home, root) {
		t.Error("a start in the home folder trusts every folder under it")
	}
}

func TestTrustRootIsTheMainCheckout(t *testing.T) {
	repo := realPath(t.TempDir())
	gitreadtest.Git(t, repo, "init", "-q")
	gitreadtest.Git(t, repo, "commit", "-q", "--allow-empty", "-m", "one")
	tree := filepath.Join(realPath(t.TempDir()), "tree")
	gitreadtest.Git(t, repo, "worktree", "add", "-q", tree)
	sub, plain := filepath.Join(repo, "a"), realPath(t.TempDir())
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{repo: repo, sub: repo, tree: repo, plain: plain} {
		if got := trustRoot(t.Context(), dir); got != want {
			t.Errorf("trustRoot(%s) = %s, want %s", dir, got, want)
		}
	}
}

func TestAMoveTakesTheTrustOfItsAccountAlong(t *testing.T) {
	for _, trusted := range []bool{true, false} {
		s, _, home, work := moveTest(t)
		side := prepared(t, home, "claude", "side") // not the default: ShareTrust copies that one's
		signedIn(t, filepath.Join(side, ".claude.json"), "alice@side.example", "a3")
		writeTest(t, filepath.Join(side, "projects", "-work-app", moveID+".jsonl"), "one\n")
		if trusted {
			if err := accounts.TrustFolders(home, side, "/work/app"); err != nil {
				t.Fatal(err)
			}
		}
		snap := moveSnap()
		snap.Sessions[0].AccountDir = side
		s.publish(snap, func(state.Doc) {})
		if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" {
			t.Fatal(res.Err)
		}
		if got := trusts(t, work, "/work/app"); got != trusted {
			t.Errorf("trusted there %v, trusted after the move %v", trusted, got)
		}
	}
}

func TestSwitchTrusts(t *testing.T) {
	s, _, _ := accountTest(t)
	here, other := realPath(t.TempDir()), realPath(t.TempDir())
	x := sample.Session{Agent: "codex", Cwd: here}
	if !s.switchTrusts(t.Context(), x, here) {
		t.Error("a switch from Codex asks again")
	}
	if s.switchTrusts(t.Context(), x, other) {
		t.Error("a record that names another project is trusted")
	}
	x.Permits = true
	if s.switchTrusts(t.Context(), x, here) {
		t.Error("a switch skips the question Codex asks now")
	}
}

func TestTrustableIsOneProject(t *testing.T) {
	s, _, home := accountTest(t)
	open := t.TempDir()
	if err := os.Chmod(open, 0o777); err != nil { //nolint:gosec // the folder under test
		t.Fatal(err)
	}
	for _, root := range []string{"/", "/tmp", realPath(home), filepath.Dir(realPath(home)), open} {
		if s.trustable(root) {
			t.Errorf("%s is trusted", root)
		}
	}
	if !s.trustable(t.TempDir()) {
		t.Error("a folder of one's own is not trusted")
	}
}
