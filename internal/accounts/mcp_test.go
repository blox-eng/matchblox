package accounts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fromConfig = `{"oauthAccount":{"emailAddress":"alice@home.example","accountUuid":"a1"},
		"mcpServers":{"issues":{"type":"http","url":"https://issues.example/mcp"},"docs":{"type":"http","url":"https://docs.example/mcp"}},
		"projects":{"/src/api":{"mcpServers":{"db":{"command":"db-mcp"}},"hasTrustDialogAccepted":true},"/src/site":{"history":[1]}}}`
	fromSignIns = `{"claudeAiOauth":{"accessToken":"home-login"},"mcpOAuth":{
		"issues|1":{"serverName":"issues","accessToken":"i-new","refreshToken":"i-new-r"},
		"docs|1":{"serverName":"docs","accessToken":"d-new"},
		"empty|1":{"serverName":"empty","accessToken":""}}}`
	toConfig = `{"oauthAccount":{"emailAddress":"alice@work.example","accountUuid":"a2"},
		"mcpServers":{"docs":{"type":"http","url":"https://docs.work.example/mcp"}},
		"bigNumber":12345678901234567890,"projects":{"/src/api":{"allowedTools":["Bash"]}}}`
	toSignIns = `{"claudeAiOauth":{"accessToken":"work-login"},"other":{"kept":true},"mcpOAuth":{
		"issues|1":{"serverName":"issues","accessToken":""},
		"docs|1":{"serverName":"docs","accessToken":"d-old"}}}`
)

func twoAccounts(t *testing.T) (home, to string) {
	t.Helper()
	home = t.TempDir()
	to = Folder(home, "claude", "work")
	put(t, filepath.Join(home, ".claude.json"), fromConfig)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), fromSignIns)
	put(t, filepath.Join(to, ".claude.json"), toConfig)
	put(t, filepath.Join(to, ".credentials.json"), toSignIns)
	return home, to
}

func readBack(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func at(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// sameSignIns fails when the account's sign-in file is not the one
// twoAccounts wrote.
func sameSignIns(t *testing.T, to string) {
	t.Helper()
	if b, _ := os.ReadFile(filepath.Join(to, ".credentials.json")); string(b) != toSignIns {
		t.Errorf("the account's sign-ins changed: %s", b)
	}
}

func TestCopyServersAddsWhatIsMissing(t *testing.T) {
	home, to := twoAccounts(t)
	if n, err := copyServers(home, to); err != nil || n != 2 {
		t.Fatalf("copy = %d, %v, want 2", n, err)
	}
	cfg := readBack(t, filepath.Join(to, ".claude.json"))
	if at(cfg, "mcpServers", "issues", "url") != "https://issues.example/mcp" || at(cfg, "projects", "/src/api", "mcpServers", "db", "command") != "db-mcp" {
		t.Errorf("servers = %v", cfg)
	}
	sameSignIns(t, to)
	if n, err := copyServers(home, to); err != nil || n != 0 {
		t.Errorf("a second copy = %d, %v, want nothing", n, err)
	}
}

func TestCopyServersKeepsWhatIsThere(t *testing.T) {
	home, to := twoAccounts(t)
	if _, err := copyServers(home, to); err != nil {
		t.Fatal(err)
	}
	cfg := readBack(t, filepath.Join(to, ".claude.json"))
	if at(cfg, "mcpServers", "docs", "url") != "https://docs.work.example/mcp" {
		t.Error("a server that was there was replaced")
	}
	if at(cfg, "projects", "/src/api", "allowedTools") == nil || at(cfg, "projects", "/src/api", "hasTrustDialogAccepted") != nil || at(cfg, "projects", "/src/site") != nil {
		t.Errorf("more than servers changed in the folders: %v", at(cfg, "projects"))
	}
}

// A sign-in is a token for one server: an account that does not have the
// server gets no token for it.
func TestCopySignInsAddsOnlyForServersTheAccountHas(t *testing.T) {
	home, to := twoAccounts(t)
	if n, err := CopySignIns(home, to); err != nil || n != 0 {
		t.Fatalf("copy to an account with no issues server = %d, %v, want nothing", n, err)
	}
	sameSignIns(t, to)
	if _, err := copyServers(home, to); err != nil {
		t.Fatal(err)
	}
	if n, err := CopySignIns(home, to); err != nil || n != 1 {
		t.Fatalf("copy = %d, %v, want the sign-in of issues", n, err)
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "mcpOAuth", "issues|1", "accessToken") != "i-new" {
		t.Error("the sign-in with no token was not filled")
	}
	if n, err := CopySignIns(home, to); err != nil || n != 0 {
		t.Errorf("a second copy = %d, %v, want nothing", n, err)
	}
}

func TestCopySignInsNeverReplacesOneThatWorks(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".claude.json"), fromConfig) // the same servers at the same addresses
	if n, err := CopySignIns(home, to); err != nil || n != 1 {
		t.Fatalf("copy = %d, %v, want the sign-in of issues only", n, err)
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "mcpOAuth", "docs|1", "accessToken") != "d-old" {
		t.Error("a sign-in that works was replaced")
	}
}

// A sign-in for a server of the same name at another address is not the
// target's: its token never goes there.
func TestCopySignInsLeavesASignInOfAnotherAddress(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":{}}`)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), `{"mcpOAuth":{"docs|1":{"serverName":"docs","serverUrl":"https://docs.example/mcp","accessToken":"d-new"}}}`)
	if n, err := CopySignIns(home, to); err != nil || n != 0 {
		t.Fatalf("copy = %d, %v, want nothing", n, err)
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "mcpOAuth", "docs|1") != nil {
		t.Error("the sign-in of docs.example went to an account whose docs is docs.work.example")
	}
}

// A sign-in that names no address goes by the servers' own: docs is another
// server in the target.
func TestCopySignInsLeavesASignInWithNoAddressForAnotherServer(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":{}}`)
	if _, err := copyServers(home, to); err != nil {
		t.Fatal(err)
	}
	if n, err := CopySignIns(home, to); err != nil || n != 1 {
		t.Fatalf("copy = %d, %v, want the sign-in of issues only", n, err)
	}
	creds := readBack(t, filepath.Join(to, ".credentials.json"))
	if at(creds, "mcpOAuth", "docs|1") != nil || at(creds, "mcpOAuth", "issues|1") == nil {
		t.Errorf("sign-ins = %v", at(creds, "mcpOAuth"))
	}
}

// The home's sign-in file holds its login beside the MCP sign-ins. Only
// the second ever reaches an account.
func TestCopySignInsNeverCarriesTheLogin(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"home-login","refreshToken":"home-login-r"},
		"mcpOAuth":{"issues|1":{"serverName":"issues","accessToken":"i-new"}}}`)
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	login := rawAt(t, filepath.Join(to, ".credentials.json"), "claudeAiOauth")
	if n, err := CopySignIns(home, to); err != nil || n != 1 {
		t.Fatalf("copy = %d, %v: nothing came along, the test proves nothing", n, err)
	}
	for _, f := range []string{".claude.json", ".credentials.json"} {
		b, err := os.ReadFile(filepath.Join(to, f))
		if err != nil || strings.Contains(string(b), "home-login") || strings.Contains(string(b), "alice@home.example") {
			t.Errorf("%s carries the home's login (%v)", f, err)
		}
	}
	if now := rawAt(t, filepath.Join(to, ".credentials.json"), "claudeAiOauth"); !bytes.Equal(now, login) {
		t.Errorf("the account's login changed: %s, was %s", now, login)
	}
}

func TestCopiesKeepUnknownKeysAndMode(t *testing.T) {
	home, to := twoAccounts(t)
	if err := SyncConfig(home, to); err != nil {
		t.Fatal(err)
	}
	if n, err := CopySignIns(home, to); err != nil || n != 1 {
		t.Fatalf("copy = %d, %v", n, err)
	}
	b, err := os.ReadFile(filepath.Join(to, ".claude.json"))
	if err != nil || !strings.Contains(string(b), "12345678901234567890") {
		t.Errorf("a large number changed (%v)", err)
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "other", "kept") != true {
		t.Error("an unknown key is gone")
	}
	for _, f := range []string{".claude.json", ".credentials.json"} {
		if fi, err := os.Stat(filepath.Join(to, f)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, %v", f, fi.Mode(), err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(to, ".*tmp*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestCopySignInsOfABrokenFileChangesNothing(t *testing.T) {
	for name, broken := range map[string]func(home, to string) string{
		"the account's": func(_, to string) string { return filepath.Join(to, ".credentials.json") },
		"the home's":    func(home, _ string) string { return filepath.Join(home, ".claude", ".credentials.json") },
	} {
		home, to := twoAccounts(t)
		put(t, filepath.Join(to, ".claude.json"), fromConfig)
		put(t, broken(home, to), `{"mcpOAuth":`)
		was, err := os.ReadFile(filepath.Join(to, ".credentials.json"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := CopySignIns(home, to); err == nil {
			t.Errorf("%s broken file gave no error", name)
		}
		if b, _ := os.ReadFile(filepath.Join(to, ".credentials.json")); !bytes.Equal(b, was) {
			t.Errorf("%s broken file: the account's sign-ins were written", name)
		}
	}
}

func TestCopiesToANewAccount(t *testing.T) {
	home, _ := twoAccounts(t)
	to := Folder(home, "claude", "new")
	if err := os.MkdirAll(to, 0o700); err != nil {
		t.Fatal(err)
	}
	if n, err := copyServers(home, to); err != nil || n != 3 {
		t.Fatalf("servers = %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(to, ".credentials.json")); !os.IsNotExist(err) {
		t.Errorf("the servers came with a sign-in file: %v", err)
	}
	if n, err := CopySignIns(home, to); err != nil || n != 2 {
		t.Fatalf("sign-ins = %d, %v", n, err)
	}
	if at(readBack(t, filepath.Join(to, ".claude.json")), "oauthAccount") != nil || at(readBack(t, filepath.Join(to, ".credentials.json")), "claudeAiOauth") != nil {
		t.Error("the new account got a login")
	}
}

func TestCopiesIntoAFileOfNull(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".claude.json"), "null")
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":null}`)
	if n, err := copyServers(home, to); err != nil || n != 3 {
		t.Errorf("servers = %d, %v", n, err)
	}
	if n, err := CopySignIns(home, to); err != nil || n != 2 {
		t.Errorf("sign-ins = %d, %v", n, err)
	}
}
