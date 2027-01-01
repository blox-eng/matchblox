package proto

import "strconv"

// The acts of the Accounts view. Only the person at a console sends them,
// each with an AccountAct as its Text.
const (
	AccountPrefix     = "account:"
	AccountAdd        = AccountPrefix + "add"
	AccountSignIn     = AccountPrefix + "signin"
	AccountRemove     = AccountPrefix + "remove"
	AccountMCPSignIns = AccountPrefix + "mcp-signins"
)

// JoinsLater is the line of an account that still keeps a history of its
// own while a session runs on it: it joins by itself.
func JoinsLater(name string) string {
	return name + " joins the shared history when its sessions end."
}

// JoinsWhenEnds is the line of an account whose own history waits for a
// process no session shows: pid, named comm ("": not known), and more
// others. left tells that it is no agent itself, so an agent started it
// and left it: it does not end by itself. comm is plain text already.
func JoinsWhenEnds(name string, pid int, comm string, more int, left bool) string {
	who := "pid " + strconv.Itoa(pid)
	if comm != "" {
		who += " (" + comm + ")"
	}
	ends, it := " ends.", "it"
	if more > 0 {
		who += " and " + strconv.Itoa(more) + " more"
		ends, it = " end.", "them"
	}
	line := name + " joins the shared history when " + who + ends
	if left {
		line += " An agent left " + it + " running."
	}
	return line
}

// JoinsNow refuses a start on an account whose history moves into the
// agent's home right now.
func JoinsNow(name string) string {
	return name + " joins the shared history now. Start it again in a moment."
}

// KeepsAnotherVersion is the line of an account whose folder holds in, a
// replaced-<time>/differs folder with n files that differ from the ones
// that kept their names in the shared history. The file times chose which
// one stayed, and they can be wrong. over is where the one file belongs,
// and for several the agent's home.
func KeepsAnotherVersion(name, in string, n int, over string) string {
	if n == 1 {
		return name + " keeps another version of a conversation in " + in +
			". It may be the newer one: look, and move it back over " + over + " while no session runs on it."
	}
	return name + " keeps another version of " + strconv.Itoa(n) + " files in " + in +
		". Some may be the newer ones: look, and move those back over the same paths in " + over + " while no session runs on them."
}

// AccountAct names the account an act is about. Setup is how a new one
// starts (accounts.Mode).
type AccountAct struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`
	Setup string `json:"setup,omitempty"`
}

// HoldsLoginOf is the line of the account name whose folder holds the
// login of the earlier account first: a sign-in inside one of its sessions
// put it there.
func HoldsLoginOf(name, first string) string {
	return name + " now holds the login of " + first + ". Sign it in again."
}
