package app

import "github.com/blox-eng/matchblox/internal/accounts"

// MCPRisk is what a copy of MCP sign-ins says before its y.
const MCPRisk = "a copied sign-in can end when its server renews the other one: sign in to that server again"

// MCPWords says what a copy of MCP servers adds.
func MCPWords(n accounts.MCPCount) string {
	switch {
	case n == accounts.MCPCount{}:
		return "nothing to add"
	case n.SignIns == 0:
		return plural(n.Servers, "server")
	case n.Servers == 0:
		return plural(n.SignIns, "sign-in")
	}
	return plural(n.Servers, "server") + " · " + plural(n.SignIns, "sign-in")
}
