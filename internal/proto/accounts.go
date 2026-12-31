package proto

import "github.com/blox-eng/matchblox/internal/accounts"

// The acts of the Accounts view. Only the person at a console sends them,
// each with an AccountAct as its Text.
const (
	AccountPrefix  = "account:"
	AccountAdd     = AccountPrefix + "add"
	AccountSignIn  = AccountPrefix + "signin"
	AccountRemove  = AccountPrefix + "remove"
	AccountCopyMCP = AccountPrefix + "copy-mcp"
)

// JoinsLater is the line of an account that still keeps a history of its
// own while a session runs on it: it joins by itself.
func JoinsLater(name string) string {
	return name + " joins the shared history when its sessions end."
}

// AccountAct names the account an act is about. Setup is how a new one
// starts (accounts.Mode).
type AccountAct struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`
	Setup string `json:"setup,omitempty"`
}

// MCPCopy is what a copy of MCP servers adds to the account Name: the Body
// of an AccountCopyMCP's result, one for each other account. With no y the
// act only counts.
type MCPCopy struct {
	Name string `json:"name"`
	accounts.MCPCount
}
