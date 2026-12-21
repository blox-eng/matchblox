package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/app"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/state"
)

// writeAccounts prints a line for each account: the login it holds, its
// last reading and its sessions.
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
		if l.Same != "" {
			line += "  same login as " + l.Same
		}
		switch {
		case l.Live == 1:
			line += "  1 session"
		case l.Live > 1:
			line += fmt.Sprintf("  %d sessions", l.Live)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// cliCopyMCP is `matchblox accounts copy-mcp <from> [<to>…]`: it says what
// each account gets, and copies on a typed y. It works on the files itself,
// and only at a terminal: no agent answers for the person.
func cliCopyMCP(words []string, home string, in io.Reader, out io.Writer, terminal bool) error {
	const usage = "matchblox accounts copy-mcp <from> [<to>…]"
	if len(words) == 0 {
		return errors.New("copy-mcp needs an account to copy from: " + usage)
	}
	have, _, err := accounts.List(home, "claude")
	if err != nil {
		return err
	}
	all := append([]string{"default"}, have...)
	from, to := words[0], words[1:]
	if len(to) == 0 {
		to = slices.DeleteFunc(slices.Clone(all), func(n string) bool { return n == from })
	}
	for _, name := range words {
		if !slices.Contains(all, name) {
			return fmt.Errorf("no claude account %s: %s", name, strings.Join(all, ", "))
		}
	}
	if slices.Contains(to, from) {
		return errors.New("copy-mcp copies to another account: " + usage)
	}
	if !terminal {
		return errors.New("copy-mcp copies sign-ins: run it in a terminal of your own, not an agent's, and answer it there")
	}
	folder := func(name string) string {
		if name == "default" {
			return ""
		}
		return accounts.Folder(home, "claude", name)
	}
	var gets []string
	for _, name := range to {
		n, err := accounts.PlanMCP(home, folder(from), folder(name))
		if err != nil {
			return err
		}
		if n != (accounts.MCPCount{}) {
			gets = append(gets, name)
		}
		if _, err := fmt.Fprintf(out, "  %-12s %s\n", name, app.MCPWords(n)); err != nil {
			return err
		}
	}
	if len(gets) == 0 {
		return nil
	}
	if _, err := fmt.Fprintf(out, "%s\ncopy from %s? y: ", app.MCPRisk, from); err != nil {
		return err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimSpace(answer) != "y" {
		_, err := fmt.Fprintln(out, "nothing copied")
		return err
	}
	for _, name := range gets {
		if _, err := accounts.CopyMCP(home, folder(from), folder(name)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	_, err = fmt.Fprintln(out, "copied to "+strings.Join(gets, ", ")+": live sessions see the servers after a restart")
	return err
}
