package proto

// The acts of the Accounts view. Only the person at a console sends them,
// each with an AccountAct as its Text.
const (
	AccountPrefix = "account:"
	AccountAdd    = AccountPrefix + "add"
	AccountSignIn = AccountPrefix + "signin"
	AccountRemove = AccountPrefix + "remove"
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

// HoldsLoginOf is the line of the account name whose folder holds the
// login of the earlier account first: a sign-in inside one of its sessions
// put it there.
func HoldsLoginOf(name, first string) string {
	return name + " now holds the login of " + first + ". Sign it in again."
}
