package service

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func signedIn(t *testing.T, path, email, account string) {
	t.Helper()
	writeTest(t, path, `{"oauthAccount":{"emailAddress":"`+email+`","accountUuid":"`+account+`","organizationUuid":"secret-org","organizationType":"claude_max"}}`)
}

func loginRow(t *testing.T, s *Service, agent, name string) state.Login {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.cur.Logins {
		if r.Agent == agent && r.Name == name {
			return r
		}
	}
	t.Fatalf("no row %s %s in %+v", agent, name, s.cur.Logins)
	return state.Login{}
}

func TestLoginRows(t *testing.T) {
	s, _, home := accountTest(t)
	s.LimitsLog = &limits.Store{Path: filepath.Join(t.TempDir(), "limits.jsonl")}
	signedIn(t, filepath.Join(home, ".claude.json"), "alice@home.example", "secret-a1")
	work, studio := prepared(t, home, "claude", "work"), prepared(t, home, "claude", "studio")
	prepared(t, home, "claude", "bare")
	signedIn(t, filepath.Join(work, ".claude.json"), "alice@work.example", "secret-a2")
	signedIn(t, filepath.Join(studio, ".claude.json"), "alice@home.example", "secret-a1")

	week := func(pct float64) []limits.Window {
		return []limits.Window{{UsedPct: pct, Minutes: 10080, ResetsAt: night0.Add(24 * time.Hour)}}
	}
	reading := func(who, dir string, at time.Time, pct float64) limits.Account {
		return limits.Account{Provider: "anthropic", Account: who + " · Max", Dir: dir, State: limits.Measured, At: at, Windows: week(pct)}
	}
	snap := lifeSnap(false)
	snap.Sessions[0].AccountDir = work
	snap.Limits = []limits.Account{reading("alice@home.example", "", night0, 19), reading("alice@work.example", work, night0, 2)}
	s.publish(snap, func(state.Doc) {})

	// work's session ends: its row keeps the last reading and its time.
	later := lifeSnap(false)
	later.At = night0.Add(time.Hour)
	later.Limits = snap.Limits[:1]
	s.publish(later, func(state.Doc) {})

	if r := loginRow(t, s, "claude", "default"); r.Login != "alice@home.example · Max" || r.Live != 2 || r.Same != "" || len(r.Windows) != 1 || r.Windows[0].UsedPct != 19 {
		t.Errorf("default = %+v", r)
	}
	if r := loginRow(t, s, "claude", "work"); r.Login != "alice@work.example · Max" || r.Live != 0 || len(r.Windows) != 1 || r.Windows[0].UsedPct != 2 || !r.At.Equal(night0) {
		t.Errorf("work = %+v", r)
	}
	if r := loginRow(t, s, "claude", "studio"); r.Same != "default" {
		t.Errorf("studio = %+v, want the same login as default", r)
	}
	if r := loginRow(t, s, "claude", "bare"); r.Login != "" || r.Windows != nil || r.Same != "" {
		t.Errorf("bare = %+v", r)
	}
	if r := loginRow(t, s, "codex", "default"); r.Live != 1 {
		t.Errorf("codex = %+v", r)
	}
	b, err := json.Marshal(s.cur.Logins)
	if err != nil || strings.Contains(string(b), "secret") {
		t.Errorf("the rows carry an id: %s %v", b, err)
	}
}

func TestLoginRowsShowASignInAndABrokenFile(t *testing.T) {
	s, _, home := accountTest(t)
	prepared(t, home, "claude", "work")
	writeTest(t, filepath.Join(accounts.Folder(home, "claude", "broken"), ".claude.json"), `{`)
	snap := lifeSnap(false)
	snap.Panes = append(snap.Panes, sample.Pane{ID: "%8", Target: signInSession("claude", "work") + ":1.1"})
	s.publish(snap, func(state.Doc) {})
	if r := loginRow(t, s, "claude", "work"); r.SignIn != "signin-work" {
		t.Errorf("work = %+v, want its sign-in session", r)
	}
	if r := loginRow(t, s, "claude", "broken"); r.Err == "" {
		t.Errorf("broken = %+v, want its error", r)
	}
}
