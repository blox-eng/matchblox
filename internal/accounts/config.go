package accounts

// SyncConfig brings what the home's Claude Code config holds into an
// account: its MCP servers and its trusted folders. It only adds what the
// account lacks, and reads no login and no sign-in into it: a sign-in comes
// when the person asks (CopySignIns). A home file that does not read
// changes nothing in the account.
func SyncConfig(home, folder string) error {
	if _, err := copyServers(home, folder); err != nil {
		return err
	}
	return ShareTrust(home, folder)
}
