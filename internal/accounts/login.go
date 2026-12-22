package accounts

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// apiKeyLogin is the Email of a folder that signs in with an API key.
const apiKeyLogin = "API key"

// Login is who a folder is signed in as. The zero Login is no sign-in.
type Login struct {
	Email string `json:"email,omitempty"`
	Plan  string `json:"plan,omitempty"`
	// id names the account in its organization. It never leaves the process.
	id string
}

// Same tells whether l and o are one account in one organization. A login
// whose file names no account is the same as none.
func (l Login) Same(o Login) bool { return l.id != "" && l.id == o.id }

var claudePlans = map[string]string{"claude_max": "Max", "claude_pro": "Pro", "claude_team": "Team", "claude_enterprise": "Enterprise"}

var codexPlans = map[string]string{"free": "Free", "go": "Go", "plus": "Plus", "pro": "Pro", "team": "Team", "business": "Business", "enterprise": "Enterprise", "edu": "Edu"}

// IsPlan reports whether word is a plan a login can have: "Max", "Pro",
// never a team's name.
func IsPlan(word string) bool {
	for _, plans := range []map[string]string{claudePlans, codexPlans} {
		for _, p := range plans {
			if p == word {
				return true
			}
		}
	}
	return false
}

// LoginFile is the file that names the login of agent's folder ("" for the
// default), or "" for an agent whose login matchblox does not read.
func LoginFile(home, agent, folder string) string {
	switch canon(agent) {
	case "claude":
		return claudeConfig(home, folder)
	case "codex":
		if folder == "" {
			folder = DefaultDir(home, agent)
		}
		return filepath.Join(folder, "auth.json")
	}
	return ""
}

// claudeConfig is Claude Code's .claude.json: in the folder of an account,
// and beside ~/.claude for the default.
func claudeConfig(home, folder string) string {
	if folder == "" {
		folder = home
	}
	return filepath.Join(folder, ".claude.json")
}

// LoginOf is the login agent's folder holds ("" is the default folder). A
// folder with no sign-in gives the zero Login.
func LoginOf(home, agent, folder string) (Login, error) {
	path := LoginFile(home, agent, folder)
	if path == "" {
		return Login{}, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Login{}, nil
	}
	if err != nil {
		return Login{}, err
	}
	if canon(agent) == "codex" {
		return CodexLogin(b)
	}
	return ClaudeLogin(b)
}

// ClaudeLogin reads the login from a .claude.json. The file holds other
// secrets; they are not decoded.
func ClaudeLogin(b []byte) (Login, error) {
	var f struct {
		OAuth struct {
			Email   string `json:"emailAddress"`
			OrgType string `json:"organizationType"`
			Account string `json:"accountUuid"`
			Org     string `json:"organizationUuid"`
		} `json:"oauthAccount"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return Login{}, err
	}
	if f.OAuth.Email == "" {
		return Login{}, nil
	}
	return Login{Email: f.OAuth.Email, Plan: claudePlans[f.OAuth.OrgType], id: loginID(f.OAuth.Account, f.OAuth.Org)}, nil
}

// CodexLogin reads the login from an auth.json: a ChatGPT login from the
// claims of its id token (decoded, never verified or kept), or an API key.
func CodexLogin(b []byte) (Login, error) {
	var f struct {
		Mode   string          `json:"auth_mode"`
		Key    json.RawMessage `json:"OPENAI_API_KEY"`
		Tokens struct {
			ID string `json:"id_token"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return Login{}, err
	}
	if f.Mode != "apikey" {
		if l := claimsLogin(f.Tokens.ID); l.Email != "" {
			return l, nil
		}
	}
	if key := string(f.Key); f.Mode == "apikey" || key != "" && key != "null" && key != `""` {
		return Login{Email: apiKeyLogin}, nil
	}
	return Login{}, nil
}

// claimsLogin is the login a JWT's payload names.
func claimsLogin(jwt string) Login {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return Login{}
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return Login{}
	}
	var c struct {
		Email string `json:"email"`
		Auth  struct {
			Plan    string `json:"chatgpt_plan_type"`
			Account string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(b, &c) != nil {
		return Login{}
	}
	return Login{Email: c.Email, Plan: codexPlans[c.Auth.Plan], id: loginID(c.Email, c.Auth.Account)}
}

// loginID joins an account and its organization: "" when either is not named.
func loginID(account, org string) string {
	if account == "" || org == "" {
		return ""
	}
	return account + "\x00" + org
}
