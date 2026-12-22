package accounts

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func claudeLogin(email, account, org string) string {
	return `{"oauthAccount":{"emailAddress":"` + email + `","accountUuid":"` + account + `","organizationUuid":"` + org + `","organizationType":"claude_max"}}`
}

func TestLoginOf(t *testing.T) {
	home := t.TempDir()
	work, studio, bare, broken := Folder(home, "claude", "work"), Folder(home, "claude", "studio"), Folder(home, "claude", "bare"), Folder(home, "claude", "broken")
	put(t, filepath.Join(work, ".claude.json"), claudeLogin("alice@work.example", "a1", "o1"))
	put(t, filepath.Join(studio, ".claude.json"), claudeLogin("alice@work.example", "a1", "o2"))
	put(t, filepath.Join(broken, ".claude.json"), `{"oauthAccount":`)

	l, err := LoginOf(home, "claude", work)
	if err != nil || l.Email != "alice@work.example" || l.Plan != "Max" {
		t.Fatalf("work = %+v, %v", l, err)
	}
	other, err := LoginOf(home, "claude", studio)
	if err != nil || l.Same(other) {
		t.Errorf("one email in two organizations is one login: %+v %+v, %v", l, other, err)
	}
	if again, _ := LoginOf(home, "claude", work); !l.Same(again) {
		t.Error("a login is not the same as itself")
	}
	none, err := LoginOf(home, "claude", bare)
	if err != nil || none != (Login{}) || none.Same(none) {
		t.Errorf("no sign-in = %+v, %v; two folders with none are not one login", none, err)
	}
	if _, err := LoginOf(home, "claude", broken); err == nil {
		t.Error("a broken file gave no error")
	}
}

func TestLoginOfDefaultReadsTheHome(t *testing.T) {
	home := t.TempDir()
	put(t, filepath.Join(home, ".claude.json"), claudeLogin("alice@home.example", "a1", "o1"))
	put(t, filepath.Join(home, ".claude", ".claude.json"), claudeLogin("wrong@home.example", "a2", "o1"))
	if l, err := LoginOf(home, "claude", ""); err != nil || l.Email != "alice@home.example" {
		t.Errorf("default = %+v, %v", l, err)
	}
}

func TestLoginOfCodex(t *testing.T) {
	home := t.TempDir()
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"alice@work.example","https://api.openai.com/auth":{"chatgpt_plan_type":"pro","chatgpt_account_id":"acc1"}}`))
	put(t, filepath.Join(home, ".codex", "auth.json"), `{"auth_mode":"chatgpt","tokens":{"id_token":"h.`+claims+`.s","refresh_token":"secret-refresh"}}`)
	l, err := LoginOf(home, "codex", "")
	if err != nil || l.Email != "alice@work.example" || l.Plan != "Pro" || !l.Same(l) {
		t.Fatalf("codex = %+v, %v", l, err)
	}
	put(t, filepath.Join(home, ".codex", "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"secret-key"}`)
	if l, err = LoginOf(home, "codex", ""); err != nil || l.Email != "API key" || l.Same(l) {
		t.Errorf("an API key = %+v, %v", l, err)
	}
}

func TestALoginNeverShowsItsID(t *testing.T) {
	home := t.TempDir()
	put(t, filepath.Join(home, ".claude.json"), claudeLogin("alice@home.example", "secret-account", "secret-org"))
	l, err := LoginOf(home, "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(l)
	if err != nil || strings.Contains(string(b), "secret") {
		t.Errorf("the JSON of a login = %s, %v", b, err)
	}
}
