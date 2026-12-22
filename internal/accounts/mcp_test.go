package accounts

import (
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

func TestCopyMCPAddsWhatIsMissing(t *testing.T) {
	home, to := twoAccounts(t)
	want := MCPCount{Servers: 2, SignIns: 1}
	if n, err := PlanMCP(home, "", to); err != nil || n != want {
		t.Fatalf("plan = %+v, %v, want %+v", n, err, want)
	}
	if at(readBack(t, filepath.Join(to, ".claude.json")), "mcpServers", "issues") != nil {
		t.Fatal("the plan wrote")
	}
	if n, err := CopyMCP(home, "", to); err != nil || n != want {
		t.Fatalf("copy = %+v, %v, want %+v", n, err, want)
	}
	cfg, creds := readBack(t, filepath.Join(to, ".claude.json")), readBack(t, filepath.Join(to, ".credentials.json"))
	if at(cfg, "mcpServers", "issues", "url") != "https://issues.example/mcp" || at(cfg, "projects", "/src/api", "mcpServers", "db", "command") != "db-mcp" {
		t.Errorf("servers = %v", cfg)
	}
	if at(creds, "mcpOAuth", "issues|1", "accessToken") != "i-new" {
		t.Error("the sign-in with no token was not filled")
	}
	if n, err := CopyMCP(home, "", to); err != nil || n != (MCPCount{}) {
		t.Errorf("a second copy = %+v, %v, want nothing", n, err)
	}
}

func TestCopyMCPKeepsWhatIsThere(t *testing.T) {
	home, to := twoAccounts(t)
	if _, err := CopyMCP(home, "", to); err != nil {
		t.Fatal(err)
	}
	cfg, creds := readBack(t, filepath.Join(to, ".claude.json")), readBack(t, filepath.Join(to, ".credentials.json"))
	if at(cfg, "mcpServers", "docs", "url") != "https://docs.work.example/mcp" {
		t.Error("a server that was there was replaced")
	}
	if at(creds, "mcpOAuth", "docs|1", "accessToken") != "d-old" {
		t.Error("a sign-in that works was replaced")
	}
	if at(cfg, "projects", "/src/api", "allowedTools") == nil || at(cfg, "projects", "/src/api", "hasTrustDialogAccepted") != nil || at(cfg, "projects", "/src/site") != nil {
		t.Errorf("more than servers changed in the folders: %v", at(cfg, "projects"))
	}
}

// A sign-in for a server of the same name at another address is not the
// target's: its token never goes there.
func TestCopyMCPLeavesASignInOfAnotherAddress(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":{}}`)
	put(t, filepath.Join(home, ".claude", ".credentials.json"), `{"mcpOAuth":{"docs|1":{"serverName":"docs","serverUrl":"https://docs.example/mcp","accessToken":"d-new"}}}`)
	if _, err := CopyMCP(home, "", to); err != nil {
		t.Fatal(err)
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "mcpOAuth", "docs|1") != nil {
		t.Error("the sign-in of docs.example went to an account whose docs is docs.work.example")
	}
}

// A sign-in that names no address goes by the servers' own: docs is another
// server in the target.
func TestCopyMCPLeavesASignInWithNoAddressForAnotherServer(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":{}}`)
	if n, err := CopyMCP(home, "", to); err != nil || n.SignIns != 1 {
		t.Fatalf("copy = %+v, %v, want the sign-in of issues only", n, err)
	}
	creds := readBack(t, filepath.Join(to, ".credentials.json"))
	if at(creds, "mcpOAuth", "docs|1") != nil || at(creds, "mcpOAuth", "issues|1") == nil {
		t.Errorf("sign-ins = %v", at(creds, "mcpOAuth"))
	}
}

func TestCopyMCPNeverCarriesTheLogin(t *testing.T) {
	home, to := twoAccounts(t)
	if _, err := CopyMCP(home, "", to); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".claude.json", ".credentials.json"} {
		b, err := os.ReadFile(filepath.Join(to, f))
		if err != nil || strings.Contains(string(b), "home-login") || strings.Contains(string(b), "alice@home.example") {
			t.Errorf("%s carries the other login (%v)", f, err)
		}
	}
	if at(readBack(t, filepath.Join(to, ".credentials.json")), "claudeAiOauth", "accessToken") != "work-login" {
		t.Error("the account lost its login")
	}
}

func TestCopyMCPKeepsUnknownKeysAndMode(t *testing.T) {
	home, to := twoAccounts(t)
	if _, err := CopyMCP(home, "", to); err != nil {
		t.Fatal(err)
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

func TestCopyMCPBrokenTargetChangesNothing(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":`)
	if _, err := CopyMCP(home, "", to); err == nil {
		t.Fatal("a broken file gave no error")
	}
	if b, _ := os.ReadFile(filepath.Join(to, ".claude.json")); string(b) != toConfig {
		t.Error("the config changed though the copy failed")
	}
	if b, _ := os.ReadFile(filepath.Join(to, ".credentials.json")); string(b) != `{"mcpOAuth":` {
		t.Error("the broken file was written")
	}
}

func TestCopyMCPToANewAccount(t *testing.T) {
	home, _ := twoAccounts(t)
	to := Folder(home, "claude", "new")
	if err := os.MkdirAll(to, 0o700); err != nil {
		t.Fatal(err)
	}
	if n, err := CopyMCP(home, "", to); err != nil || n != (MCPCount{Servers: 3, SignIns: 2}) {
		t.Fatalf("copy = %+v, %v", n, err)
	}
	if at(readBack(t, filepath.Join(to, ".claude.json")), "oauthAccount") != nil {
		t.Error("the new account got a login")
	}
}

func TestCopyMCPIntoAFileOfNull(t *testing.T) {
	home, to := twoAccounts(t)
	put(t, filepath.Join(to, ".claude.json"), "null")
	put(t, filepath.Join(to, ".credentials.json"), `{"mcpOAuth":null}`)
	if n, err := CopyMCP(home, "", to); err != nil || n != (MCPCount{Servers: 3, SignIns: 2}) {
		t.Errorf("copy = %+v, %v", n, err)
	}
}
