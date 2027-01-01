package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

// writeAccounts prints a line for each account: the login it holds, its
// last reading and its sessions. What an account has to say is a line of
// its own under it.
func writeAccounts(w io.Writer, doc state.Doc, asJSON bool) error {
	if doc.Logins == nil {
		return errors.New("the service is older than this command: run matchblox update, then start it again")
	}
	if asJSON {
		return writeJSON(w, doc.Logins)
	}
	for _, l := range doc.Logins {
		line := fmt.Sprintf("%-7s %-12s", l.Agent, l.Name)
		switch {
		case l.SignIn != "":
			line += " signing in, in the tmux session " + l.SignIn
		case l.Err != "":
			line += " not read: " + l.Err
		case l.Login == "":
			line += " not signed in"
		default:
			line += fmt.Sprintf(" %-32s", l.Login)
			for _, u := range (limits.Account{Windows: l.Windows}).Uses(doc.At) {
				line += fmt.Sprintf("  %s %.0f%%", u.Name, u.Pct)
			}
			if len(l.Windows) == 0 {
				line += "  no reading yet"
			}
		}
		switch {
		case l.Live == 1:
			line += "  1 session"
		case l.Live > 1:
			line += fmt.Sprintf("  %d sessions", l.Live)
		}
		if l.Same != "" && l.SignIn == "" {
			line += "\n  " + proto.HoldsLoginOf(l.Name, l.Same)
		}
		if l.Note != "" {
			line += "\n  " + l.Note
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// cliCopyMCPGone answers the command that copied MCP servers between
// accounts, so a script that still calls it does not break. It copies no
// sign-in: that takes a typed y at a console.
func cliCopyMCPGone(out io.Writer) error {
	_, err := fmt.Fprintln(out, "MCP servers come with every start now. Sign-ins: Machine › Accounts, c.")
	return err
}
