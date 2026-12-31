package service

import (
	"encoding/json"
	"errors"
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
		"rule":     func(a *proto.Act, _ *proto.NewSession) { a.Brief = true },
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
		s.IsDir = nil
		dir := realPath(t.TempDir())
		side := prepared(t, home, "claude", "side") // not the default: ShareTrust copies that one's
		signedIn(t, filepath.Join(side, ".claude.json"), "alice@side.example", "a3")
		writeTest(t, filepath.Join(side, "projects", "-work-app", moveID+".jsonl"), "one\n")
		if trusted {
			if _, err := accounts.TrustFolders(home, side, dir); err != nil {
				t.Fatal(err)
			}
		}
		snap := moveSnap()
		snap.Sessions[0].AccountDir, snap.Sessions[0].Cwd = side, dir
		s.publish(snap, func(state.Doc) {})
		if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "" {
			t.Fatal(res.Err)
		}
		if got := trusts(t, work, dir); got != trusted {
			t.Errorf("trusted there %v, trusted after the move %v", trusted, got)
		}
	}
}

// codexIn publishes the match %1 as a Codex session in dir, with the brief
// of its start when bundle names one.
func codexIn(s *Service, dir, bundle string) sample.Session {
	snap := lifeSnap(false)
	x := &snap.Sessions[0]
	x.Agent, x.Cwd = "codex", dir
	if bundle != "" {
		x.MatchContext = filepath.Join(bundle, "awareness.md")
	}
	s.publish(snap, func(state.Doc) {})
	return *x
}

func TestASwitchDoesNotTrustAFreshClone(t *testing.T) {
	for _, cloned := range []bool{true, false} {
		s, _, home := accountTest(t)
		dir := realPath(t.TempDir())
		if res := s.act(t.Context(), newAct(t, proto.NewSession{Where: dir, Agent: "codex", Name: "one", Cloned: cloned})); res.Err != "" {
			t.Fatal(res.Err)
		}
		made, _ := filepath.Glob(filepath.Join(s.matchContextRoot(), "match-*"))
		if len(made) != 1 {
			t.Fatalf("briefs %q", made)
		}
		codexIn(s, dir, made[0])
		if res := s.act(t.Context(), switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"})); res.Err != "" {
			t.Fatal(res.Err)
		}
		if got := trusts(t, home, dir); got == cloned {
			t.Errorf("cloned %v: trusted %v after a switch to Claude Code", cloned, got)
		}
	}
}

func TestFolderChosen(t *testing.T) {
	s, _, _ := accountTest(t)
	here, other := realPath(t.TempDir()), realPath(t.TempDir())
	bundle := filepath.Join(s.matchContextRoot(), "match-1")
	writeTest(t, filepath.Join(bundle, "awareness.md"), "brief")
	x := codexIn(s, here, bundle)
	if s.folderChosen(t.Context(), x, here) || s.folderChosen(t.Context(), codexIn(s, here, ""), here) {
		t.Error("a match with no word of who chose its folder is trusted")
	}
	if err := s.markChosen(bundle, here); err != nil {
		t.Fatal(err)
	}
	x.Permits = true // an approval of a command, not of the folder
	if !s.folderChosen(t.Context(), x, here) {
		t.Error("a switch from Codex in a folder the person chose asks again")
	}
	if s.folderChosen(t.Context(), codexIn(s, other, bundle), other) {
		t.Error("a session in another project borrows the mark")
	}
	if s.folderChosen(t.Context(), x, other) {
		t.Error("a record that names another project is trusted")
	}
}

func TestAFailedStartOrSwitchLeavesNoTrust(t *testing.T) {
	s, _, home := accountTest(t)
	dir := realPath(t.TempDir())
	bundle := filepath.Join(s.matchContextRoot(), "match-1")
	writeTest(t, filepath.Join(bundle, "awareness.md"), "brief")
	if err := s.markChosen(bundle, dir); err != nil {
		t.Fatal(err)
	}
	if x := codexIn(s, dir, bundle); !s.folderChosen(t.Context(), x, dir) {
		t.Fatal("the switch would leave no trust anyway")
	}
	s.Actions.Run = func([]string) error { return errors.New("no tmux") }
	for _, a := range []proto.Act{
		newAct(t, proto.NewSession{Where: dir, Agent: "claude", Name: "one"}),
		switchAct(t, "%1", proto.SwitchAgent{Agent: "claude"}),
	} {
		if res := s.act(t.Context(), a); res.Err == "" || trusts(t, home, dir) {
			t.Errorf("%s: err %q, trusted %v", a.RecID, res.Err, trusts(t, home, dir))
		}
	}
}

// A process that left its pane and terminal says it is a console.
func TestAnUnplacedConsoleTrustsNoFolder(t *testing.T) {
	for pid, want := range map[int]bool{777: false, 300: true} {
		s, _, home := accountTest(t)
		s.PeerPane = func(pid int) string { return map[int]string{300: "%4"}[pid] }
		s.TTYPane = func(int) (string, bool) { return "", false }
		dir := realPath(t.TempDir())
		a := newAct(t, proto.NewSession{Where: dir, Agent: "claude", Name: "one"})
		a.Console, a.Person = false, true
		if res := actOver(t, s, pid, proto.ClientConsole, a); res.Err != "" {
			t.Fatal(res.Err)
		}
		if got := trusts(t, home, dir); got != want {
			t.Errorf("pid %d: trusted %v, want %v", pid, got, want)
		}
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

// The agent writes in its brief's folder: nothing it leaves or removes there
// makes its folder the person's choice.
func TestAnAgentCannotMarkItsFolderChosen(t *testing.T) {
	s, _, _ := accountTest(t)
	bundle, dir := filepath.Join(s.matchContextRoot(), "match-1"), realPath(t.TempDir())
	writeTest(t, filepath.Join(bundle, "awareness.md"), "brief")
	if mark := s.chosenMark(bundle); under(mark, s.matchContextRoot()) {
		t.Errorf("the mark %s is where the agent writes", mark)
	}
	if s.folderChosen(t.Context(), codexIn(s, dir, bundle), dir) {
		t.Error("a match with no mark counts as chosen")
	}
}

func TestAMoveThatFailsLeavesNoTrust(t *testing.T) {
	s, _, home, work := moveTest(t)
	s.IsDir = nil
	paneWord = func(m accounts.Move) (string, string) { return m.Report, "claude ended at once (exit 1)" }
	dir := realPath(t.TempDir())
	side := prepared(t, home, "claude", "side")
	signedIn(t, filepath.Join(side, ".claude.json"), "alice@side.example", "a3")
	writeTest(t, filepath.Join(side, "projects", "-work-app", moveID+".jsonl"), "one\n")
	if _, err := accounts.TrustFolders(home, side, dir); err != nil {
		t.Fatal(err)
	}
	snap := moveSnap()
	snap.Sessions[0].AccountDir, snap.Sessions[0].Cwd = side, dir
	s.publish(snap, func(state.Doc) {})
	if res := s.act(t.Context(), moveTo(t, "%1", "work")); res.Err != "work did not start on work: claude ended at once (exit 1)." || trusts(t, work, dir) {
		t.Errorf("err %q, trusted %v", res.Err, trusts(t, work, dir))
	}
}
