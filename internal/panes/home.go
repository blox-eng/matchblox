package panes

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/sample"
)

// Home is the tmux session the console lives in, so a phone that connects
// lands in it and every pane has one way back to it.
const Home = "matchblox"

// HomeOption marks a tmux session as a console's own: each terminal has one.
// Every guard reads it, never the session's name.
const HomeOption = "@matchblox_home"

// atHome is true in a console's own session. The first console's name
// counts too: a console an older matchblox started has no mark.
const atHome = "#{||:#{" + HomeOption + "},#{==:#{session_name}," + Home + "}}"

// onHome is the argv that runs args on the console's tmux server.
func onHome(args ...string) []string { return append(mux.Command(""), args...) }

// HomeMarkArgv marks the session of the console's pane as a console's own.
func HomeMarkArgv(pane string) []string {
	return onHome("set-option", "-t", pane, HomeOption, "1")
}

// ConsolePaneOption marks the pane a console runs in. A pane option dies
// with its pane: a session whose console exited, or a shell that took its
// name, has no pane with it.
const ConsolePaneOption = "@matchblox_console"

// ConsoleMarkArgv marks pane as the one its console runs in.
func ConsoleMarkArgv(pane string) []string {
	return onHome("set-option", "-p", "-t", pane, ConsolePaneOption, "1")
}

// ConsoleRunsArgv lists the console mark of each pane of session.
func ConsoleRunsArgv(session string) []string {
	return onHome("list-panes", "-s", "-t", "="+session, "-F", "#{"+ConsolePaneOption+"}")
}

// ConsoleRuns reads ConsoleRunsArgv's listing: a pane of the session runs
// its console.
func ConsoleRuns(listing string) bool {
	return slices.Contains(strings.Fields(listing), "1")
}

// HomeArgv is the command that runs the console in its own tmux session,
// name (HomeSession): -A attaches when the session is already there. Inside
// tmux, or without tmux, it is nil and the console runs in place. -u keeps
// the client UTF-8: an ssh session with no locale, such as the phone's,
// would else see every glyph of the console as "_".
func HomeArgv(inTmux, haveTmux bool, name string, self []string) []string {
	if inTmux || !haveTmux || len(self) == 0 {
		return nil
	}
	return append(append(mux.Command("", "-u"), "new-session", "-A", "-s", name, "-e", HomeEnv+"=1"), self...)
}

// HomeSwitchArgv is the command for a console typed in a tmux pane outside
// its home session: it starts the home session when it is not there (exists
// false), then moves client, the terminal that shows the pane, to it. With
// no client, or no binary, it is nil and the console runs in place.
func HomeSwitchArgv(name string, self []string, exists bool, client string) []string {
	if client == "" || len(self) == 0 {
		return nil
	}
	argv := mux.Command("", "-u")
	if !exists {
		argv = append(append(append(argv, "new-session", "-d", "-s", name, "-e", HomeEnv+"=1"), self...), ";")
	}
	return append(argv, "switch-client", "-c", client, "-t", name)
}

// ConsoleEnv names the console session a new console runs in, when the
// gate picked it already: the phone's open names the same one (#486).
const ConsoleEnv = "MATCHBLOX_CONSOLE"

// HomeSession is the session a new console runs in, from the terminals each
// session has: the first console's while no terminal shows it; else
// matchblox-<n>, the first that no session has, so each terminal, the
// phone's too, has a console of its own.
func HomeSession(attached map[string]int) string {
	if attached[Home] == 0 {
		return Home
	}
	for n := 2; ; n++ {
		if name := Home + "-" + strconv.Itoa(n); attached[name] == 0 {
			if _, taken := attached[name]; !taken {
				return name
			}
		}
	}
}

// HomeListArgv lists each session, then each terminal with its session and
// the console that session went into an agent from, for HomeSession. It
// reads the clients, not #{session_attached}: a pane stream's reader is no
// terminal and counts 0.
func HomeListArgv() []string {
	return onHome("list-sessions", "-F", "#{session_name}\t0",
		";", "list-clients", "-F", "#{client_session}\t#{?"+mux.PipedClient+",0,1}\t#{"+sample.BackOption+"}")
}

// ParseHomeList reads HomeListArgv's listing: the terminals of each
// session, where a terminal in an agent's session counts for the console
// it went in from, as it comes back there.
func ParseHomeList(listing string) map[string]int {
	attached := map[string]int{}
	for _, line := range strings.Split(listing, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), "\t", 3)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.Atoi(f[1])
		attached[f[0]] += n
		if len(f) == 3 && f[2] != "" {
			attached[f[2]] += n
		}
	}
	return attached
}

// ClientsArgv lists each terminal of the server by its client's process,
// with the session it shows and that session's way back, for Orphaned.
func ClientsArgv() []string {
	return onHome("list-clients", "-F", "#{client_pid}\t#{client_session}\t#{"+sample.BackOption+"}")
}

// Orphaned tells, from a ClientsArgv listing, if the console of the session
// name has lost its terminal: each terminal seen in that session, or in an
// agent's session whose way back is that console (seen, which it updates),
// has left the server. A terminal that only looks at another session still
// has it. A terminal is its client's process: a new terminal can take a
// closed one's tty. The first console is never orphaned: it waits for the
// next terminal, as before.
func Orphaned(name string, seen map[string]bool, listing string) bool {
	if name == Home {
		return false
	}
	here := false
	for _, line := range strings.Split(listing, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), "\t", 3)
		if len(f) < 2 {
			continue
		}
		if f[1] == name || len(f) == 3 && f[2] == name {
			seen[f[0]] = true
		}
		here = here || seen[f[0]]
	}
	return len(seen) > 0 && !here
}

// SizeArgv makes the window of the console's pane take the size of the
// device used last, so a phone that rotates, or a laptop that attaches,
// resizes the shared console.
func SizeArgv(pane string) []string {
	return onHome("set-option", "-w", "-t", pane, "window-size", "latest")
}

// HomeKey is what the app sends to go back to the console: an APC string,
// which no keyboard types, so the key takes nothing from the apps in the
// panes and works whatever the prefix is.
const HomeKey = "\x1b_matchblox\x1b\\"

// homeUserKey is the user-keys slot of HomeKey: far from 0, where the
// person's own user keys start.
const homeUserKey = "900"

// runsConsole is true on a tmux pane that runs a console, in any session. A
// console under another name is not one to tmux (NamedConsole).
const runsConsole = "#{==:#{pane_current_command}," + Home + "}"

// runsList is runsConsole on any pane but the desk's header and bar, which
// run matchblox as frames: they are not the console and drop the home key.
const runsList = "#{&&:" + runsConsole + "," + notFramePane + "}"

// isConsolePane is runsList, or the pane the window names as its console
// (@matchblox_console): an agent beside the list runs a nested tmux, so the
// console is found by that option when the agent pane has the keys.
const isConsolePane = "#{||:" + runsList + ",#{==:#{pane_id},#{" + sample.ConsoleOption + "}}}"

// notFramePane is true on any pane but the desk's header and bar.
const notFramePane = "#{&&:#{!=:#{pane_id},#{" + sample.HeaderOption + "}},#{!=:#{pane_id},#{" + sample.BarOption + "}}}"

// goHome is the way back, as the words of a tmux if-shell: on a console's pane
// the key goes on to that console, whole, so the console reads it itself; a
// pane in copy mode leaves it first, as copy mode would read the key's bytes
// as its own commands. From any other pane it is goTo.
var goHome = [3]string{
	runsList,
	`if-shell -F "#{pane_in_mode}" "send-keys -X cancel" ; send-keys -H ` + hexKeys(HomeKey),
	goTo,
}

// goTo takes the client to its own console: the console of the session it
// is in, or of the session it went into an agent from (sample.BackOption); with
// neither, or when that console has ended, to the first console's session.
// It goes on to the console's pane there, as another window may be the one
// on screen. With no such session, it goes to a console run in place in a
// pane of any other session (#354). With no console at all, it says how to
// open one, not tmux's bare "can't find session".
var goTo = expanded(wayBack, toHere, consoleOf)

// wayBack is goTo's commands, with toHere for its console's name.
const wayBack = `if-shell -F "` + toAlive + `" { run-shell -C "` + jumpTo + `" } { ` +
	`if-shell -F "` + homeExists + `" { switch-client -t =` + Home + " ; run-shell -C -t =" + Home + `: "#{W:#{P:#{?` + isConsolePane +
	`,select-window -t #{window_id} ; select-pane -Z -t #{pane_id} ; ,}}}" } { if-shell -F "` + consoleExists +
	`" { run-shell -C "#{S:#{W:#{P:#{?` + runsList + `,switch-client -t #{pane_id} ; ,}}}}" } { display-message "` + NoHome + `" } } }`

// expanded runs cmds through one run-shell -C, which expands each token of
// fill (pairs of a token and a format) in the context of the client that
// pressed, and leaves every other format of cmds to the commands it runs. A
// format in a session's loop reads that session's options, never the
// client's, and a server option would be shared by two clients pressing at
// once: so each client's own values reach its commands as text.
func expanded(cmds string, fill ...string) string {
	return `run-shell -C "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(filled(cmds, fill...)) + `"`
}

// filled is cmds as a format that gives cmds back, each token of fill
// replaced by what its format gives.
func filled(cmds string, fill ...string) string {
	return strings.NewReplacer(append([]string{"#", "##"}, fill...)...).Replace(cmds)
}

// The tokens of expanded: the client's console (consoleOf), and its tty and
// the pane it pressed in (clientFrom).
const (
	toHere     = "<to>"
	fromHere   = "<from>"
	clientFrom = "#{client_tty} #{pane_id}"
)

// consoleOf is the name of the client's own console's session: its own
// session at a console, else the one it went into an agent from
// (sample.BackOption). expanded puts it in commands as text, so a name that
// is not a plain word goes to the first console: tmux never reads it
// (m/r does not expand it) as a format, a command or the end of a word.
const consoleOf = "#{?#{m/r:^[-_A-Za-z0-9]+$," + ownOrBack + "}," + ownOrBack + "," + Home + "}"

const ownOrBack = "#{?" + atHome + ",#{session_name},#{" + sample.BackOption + "}}"

// toAlive is "1" while the console toHere has its session.
const toAlive = "#{S:#{?#{&&:#{==:#{session_name}," + toHere + "}," + atHome + "},1,}}"

// jumpTo switches the client to the session toHere and selects its
// console's pane there.
const jumpTo = "#{S:#{?#{==:#{session_name}," + toHere + "},switch-client -t #{session_id} ; #{W:#{P:#{?" + isConsolePane +
	",select-window -t #{window_id} ; select-pane -Z -t #{pane_id} ; ,}}},}}"

// homeExists is "1" while the tmux server has the console's session.
const homeExists = "#{S:#{?#{==:#{session_name}," + Home + "},1,}}"

// consoleExists is not empty while a pane of any session runs a console.
const consoleExists = "#{S:#{W:#{P:#{?" + runsList + ",1,}}}}"

// NoHome is what the way back says when no pane runs a console.
const NoHome = "No matchblox console here: run matchblox in a shell to open one"

// NamedConsole tells if a console started as arg0 is one to tmux: if not, the
// way back's test fails on its own pane.
func NamedConsole(arg0 string) bool { return filepath.Base(arg0) == Home }

// HomeKeyArgv makes HomeKey a key of the tmux server, binds it and prefix m
// to goHome, and a tap on "◂ matchblox" in the status line to goTo. It wins
// over the person's tmux config, an older way back included, until that
// config is sourced again. A client attached already gets it at once.
func HomeKeyArgv() []string {
	ifHome := []string{"if-shell", "-F", goHome[0], goHome[1], goHome[2]}
	argv := onHome("set-option", "-s", "user-keys["+homeUserKey+"]", HomeKey,
		";", "bind-key", "-n", "User"+homeUserKey)
	argv = append(append(argv, ifHome...), ";", "bind-key", "m")
	argv = append(argv, ifHome...)
	return append(argv, ";", "bind-key", "-n", "MouseDown1Status", "if-shell", "-F", statusTap, goTo, "select-window -t =")
}

// CommandKeysArgv makes each command key of the phone a key of the tmux
// server, in user-keys slots from 901 up (keycmd's table). In a pane the
// console marked as an agent of the command's kind (@matchblox_agent) the
// key types the command's text there, with no Return: the builder sends
// it. Anywhere else the key does nothing, so a shell or another agent never
// reads it as typing.
func CommandKeysArgv() []string {
	argv := mux.Command("")
	for _, c := range keycmd.All() {
		slot, seq := strconv.Itoa(c.Slot), keycmd.Sequence(c.ID)
		if len(argv) > 1 {
			argv = append(argv, ";")
		}
		argv = append(argv, "set-option", "-s", "user-keys["+slot+"]", seq,
			";", "bind-key", "-n", "User"+slot, "if-shell", "-F", "#{==:#{@matchblox_agent},"+c.Agent+"}", "send-keys -l "+c.Text)
	}
	return argv
}

// atConsole is true for a client in the console's session, on a pane the
// console runs in, or on any pane of a window that names its console
// (@matchblox_console): the agent pane beside the list too.
const atConsole = "#{&&:" + atHome + ",#{||:" + runsConsole + ",#{" + sample.ConsoleOption + "}}}"

// handTarget is the pane the key hands go to: the window's console when it
// names one, else the active pane.
const handTarget = "#{?" + sample.ConsoleOption + ",#{" + sample.ConsoleOption + "},#{pane_id}}"

// MarkKeyArgv makes the app's marker key a key of the tmux server. At the
// console it hands the console the tty of the client that pressed, without
// typing anything into an agent pane; elsewhere it does nothing. run-shell -C
// expands #{client_tty} and #{pane_id} before the three send-keys run.
func MarkKeyArgv() []string {
	slot := strconv.Itoa(keycmd.MarkSlot)
	hand := "run-shell -C 'send-keys -t " + handTarget + " -H " + hexKeys(keycmd.MarkedPrefix) +
		" ; send-keys -t " + handTarget + " -l #{client_tty} ; send-keys -t " + handTarget + " -H 1b 5c'"
	return onHome("set-option", "-s", "user-keys["+slot+"]", keycmd.MarkKey,
		";", "bind-key", "-n", "User"+slot, "if-shell", "-F", atConsole, hand)
}

// BeltKeyArgv makes the app's answer to the board's keys a key of the tmux
// server. At the console it hands the console the tty of the client that
// answered, as MarkKeyArgv does; elsewhere it does nothing.
func BeltKeyArgv() []string {
	slot := strconv.Itoa(keycmd.BeltSlot)
	hand := "run-shell -C 'send-keys -t " + handTarget + " -H " + hexKeys(keycmd.BeltFromPrefix) +
		" ; send-keys -t " + handTarget + " -l #{client_tty} ; send-keys -t " + handTarget + " -H 1b 5c'"
	return onHome("set-option", "-s", "user-keys["+slot+"]", keycmd.BeltKey,
		";", "bind-key", "-n", "User"+slot, "if-shell", "-F", atConsole, hand)
}

// TapKeysArgv makes each act key of the app's belt a key of the tmux
// server, each in its own slot from keycmd.TapSlot. At the console it hands
// the console the key and the tty of the client that tapped, as
// BeltKeyArgv does; elsewhere it does nothing.
func TapKeysArgv() []string {
	argv := mux.Command("")
	for i, k := range keycmd.TapKeys {
		slot := strconv.Itoa(keycmd.TapSlot + i)
		hand := "run-shell -C 'send-keys -t " + handTarget + " -H " + hexKeys(keycmd.TappedPrefix+k+";") +
			" ; send-keys -t " + handTarget + " -l #{client_tty} ; send-keys -t " + handTarget + " -H 1b 5c'"
		if len(argv) > 1 {
			argv = append(argv, ";")
		}
		argv = append(argv, "set-option", "-s", "user-keys["+slot+"]", keycmd.TapKey(k),
			";", "bind-key", "-n", "User"+slot, "if-shell", "-F", atConsole, hand)
	}
	return argv
}

// ViewerHookArgv tells the console the moment a terminal attaches to it or
// switches to it, so the console announces the marks to that terminal then:
// tmux passes the announce only to the clients that show the pane when it is
// sent. Without it, the console's own 2 s check finds the new terminal, and a
// key before that is taken as the desk's. The hooks use MarkKey's slot.
func ViewerHookArgv() []string {
	slot := strconv.Itoa(keycmd.MarkSlot)
	hook := `if-shell -F '` + atConsole + `' "run-shell -C 'send-keys -t ` + handTarget + ` -H ` + hexKeys(keycmd.ViewerKey) + `'"`
	return onHome("set-hook", "-g", "client-attached["+slot+"]", hook,
		";", "set-hook", "-g", "client-session-changed["+slot+"]", hook)
}

// hexKeys is s as the hex bytes of tmux send-keys -H.
func hexKeys(s string) string {
	hex := make([]string, len(s))
	for i := range len(s) {
		hex[i] = fmt.Sprintf("%02x", s[i])
	}
	return strings.Join(hex, " ")
}

// HomeEnv is set in the home session: the console there is the session's
// only command, so on an error it waits for the person to read it.
const HomeEnv = mux.HomeEnv

// WayBack is the tmux config of the way back to the console: prefix m (goHome,
// as HomeKeyArgv binds it), and a tap on "◂ matchblox" in the status line.
// A tap on the label goes as goTo does. The label is added once, also when the config is sourced again.
// The default status-left-length (10) would cut the tap target off, so a
// shorter length grows to 40.
var WayBack = `# matchblox: the way back to the console
bind m if-shell -F '` + goHome[0] + `' '` + goHome[1] + `' '` + goHome[2] + `'
if -F "#{m:*range=user|matchblox*,#{status-left}}" "" "set -ga status-left '#[range=user|matchblox] ◂ matchblox #[norange]'"
if -F "#{<:#{status-left-length},40}" "set -g status-left-length 40"
bind -n MouseDown1Status if -F "` + statusTap + `" '` + goTo + `' "select-window -t ="
`

// statusTap is true for a tap on "◂ matchblox" in the status line.
const statusTap = "#{==:#{mouse_status_range}," + Home + "}"

// Mouse turns the tmux mouse on, so a tap on "◂ matchblox" works from a
// phone. It changes how every pane selects and scrolls, so the way back
// adds it only when the person asks.
const Mouse = `# matchblox: a tap on ◂ matchblox needs the mouse
set -g mouse on
`
