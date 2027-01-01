package accounts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rawAt is the bytes a JSON file holds under key, as they are written.
func rawAt(t *testing.T, path, key string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var o map[string]json.RawMessage
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	return o[key]
}

// The home's files hold a login, keys and tokens beside the MCP servers.
// None of them reaches an account, and the account's own login stays.
func TestSyncConfigNeverCarriesTheLogin(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"alice@home.example","accountUuid":"a1","accessToken":"home-token"},
		"primaryApiKey":"sk-home-key","customApiKeyResponses":{"approved":["home-approved"]},"userID":"home-user","refreshToken":"home-refresh",
		"mcpServers":{"issues":{"type":"http","url":"https://issues.example/mcp"}},
		"projects":{"/src/api":{"hasTrustDialogAccepted":true,"oauthAccount":{"emailAddress":"alice@home.example"},"apiKey":"sk-home-folder"}}}`)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"home-login","refreshToken":"home-login-r"},
		"mcpOAuth":{"issues|1":{"serverName":"issues","accessToken":"i-new"}}}`)
	config, signIns := filepath.Join(to, ".claude.json"), filepath.Join(to, ".credentials.json")
	login, token := rawAt(t, config, "oauthAccount"), rawAt(t, signIns, "claudeAiOauth")

	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	if at(readBack(t, config), "mcpServers", "issues") == nil || at(readBack(t, config), "projects", "/src/api", "hasTrustDialogAccepted") != true {
		t.Fatal("nothing came along: the test proves nothing")
	}
	if now := rawAt(t, config, "oauthAccount"); !bytes.Equal(now, login) {
		t.Errorf("the account's login changed: %s, was %s", now, login)
	}
	if now := rawAt(t, signIns, "claudeAiOauth"); !bytes.Equal(now, token) {
		t.Errorf("the account's token changed: %s, was %s", now, token)
	}
	for _, f := range []string{config, signIns} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, theirs := range []string{"alice@home.example", "home-token", "sk-home-key", "home-approved", "home-user", "home-refresh", "sk-home-folder", "home-login"} {
			if strings.Contains(string(b), theirs) {
				t.Errorf("%s holds %q of the home's login", filepath.Base(f), theirs)
			}
		}
	}
	cfg := readBack(t, config)
	for _, key := range []string{"primaryApiKey", "customApiKeyResponses", "userID", "refreshToken"} {
		if cfg[key] != nil {
			t.Errorf("the account got the home's %s", key)
		}
	}
}

// A start never brings a sign-in: it is a token, and comes only when the
// person asks (CopySignIns).
func TestAStartCopiesNoSignIn(t *testing.T) {
	home, to := twoAccounts(t)
	signIns := filepath.Join(to, ".credentials.json")
	put(t, signIns, `{"claudeAiOauth":{"accessToken":"work-login"}}`)
	for range 2 { // the second start finds the server there
		if err := SyncConfig(home, to); err != nil {
			t.Fatal(err)
		}
		if at(readBack(t, filepath.Join(to, ".claude.json")), "mcpServers", "issues") == nil {
			t.Fatal("the server did not come along: the test proves nothing")
		}
		if b, _ := os.ReadFile(signIns); string(b) != `{"claudeAiOauth":{"accessToken":"work-login"}}` {
			t.Fatalf("a start changed the account's sign-in file: %s", b)
		}
	}
}

func TestSyncConfigAddsServersAndTrust(t *testing.T) {
	home, to := twoAccounts(t)
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	cfg := readBack(t, filepath.Join(to, ".claude.json"))
	if at(cfg, "mcpServers", "issues", "url") != "https://issues.example/mcp" || at(cfg, "projects", "/src/api", "mcpServers", "db", "command") != "db-mcp" {
		t.Errorf("servers = %v", cfg)
	}
	if at(cfg, "mcpServers", "docs", "url") != "https://docs.work.example/mcp" {
		t.Error("a server that was there was replaced")
	}
	sameSignIns(t, to)
	if at(cfg, "projects", "/src/api", "hasTrustDialogAccepted") != true || at(cfg, "projects", "/src/site") != nil {
		t.Errorf("trust = %v", at(cfg, "projects"))
	}
	if at(cfg, "projects", "/src/api", "allowedTools") == nil {
		t.Error("the account's own keys of a folder are gone")
	}
	before, err := os.ReadFile(filepath.Join(to, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(to, ".claude.json")); !bytes.Equal(after, before) {
		t.Error("a second sync with nothing new wrote the file")
	}
}

func TestSyncConfigOfABrokenFileChangesNothing(t *testing.T) {
	broken := map[string]string{
		".claude.json":                     `{"mcpServers":{"issues":{}},"projects":`,
		".claude.json with a broken trust": `{"mcpServers":{"issues":{}},"projects":{"/src/api":7}}`,
	}
	for name, text := range broken {
		home, to := twoAccounts(t)
		put(t, filepath.Join(home, filepath.FromSlash(strings.Fields(name)[0])), text)
		if err := SyncConfig(home, to); err == nil {
			t.Errorf("%s: a broken file gave no error", name)
		}
		if b, _ := os.ReadFile(filepath.Join(to, ".claude.json")); string(b) != toConfig {
			t.Errorf("%s: the account's config changed", name)
		}
		if b, _ := os.ReadFile(filepath.Join(to, ".credentials.json")); string(b) != toSignIns {
			t.Errorf("%s: the account's sign-ins changed", name)
		}
	}
}

// A start does not read the home's sign-in file: one that is broken stops
// nothing.
func TestSyncConfigNeverReadsTheHomesSignIns(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), `{"mcpOAuth":`)
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	if at(readBack(t, filepath.Join(to, ".claude.json")), "mcpServers", "issues") == nil {
		t.Error("the server did not come along")
	}
	sameSignIns(t, to)
}

// A home with no file has nothing to bring: no error, and nothing written.
func TestSyncConfigOfAMissingFileChangesNothing(t *testing.T) {
	home, to := twoAccounts(t)
	for _, f := range []string{".claude.json", filepath.Join(".claude", ".credentials.json")} {
		if err := os.Remove(filepath.Join(home, f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(to, ".claude.json")); string(b) != toConfig {
		t.Error("the account's config changed")
	}
	if b, _ := os.ReadFile(filepath.Join(to, ".credentials.json")); string(b) != toSignIns {
		t.Error("the account's sign-ins changed")
	}
}
