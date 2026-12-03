package panes

import (
	"strconv"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/mux"
)

// FlipKey goes between a session and its chain's room; NextKey walks the
// chain's matches, then its stoker. No agent uses them (the key check,
// spec § The flip), and every pane that is not an agent's gets them as typed.
const (
	FlipKey = "M-s"
	NextKey = "M-n"
)

// FlipElsewhere is what prefix s says on a pane with no agent matchblox
// samples.
const FlipElsewhere = "prefix s flips from an agent's pane to its chain's room"

// MatchOption marks an agent pane the service samples (mux.MatchOption).
const MatchOption = "@matchblox_match"

// handOff is what the flip key does in a marked pane, as a tmux command
// list: take the client to the console as the way back does (goTo), and
// hand the console of the session it is in now the kind, the client's tty
// and the pane it pressed in, as one APC.
func handOff(kind string) string {
	return expanded(wayBack+" ; "+handIn("#{==:#{session_name},#{client_session}}", keycmd.FlipPrefix(kind), fromHere), toHere, consoleOf, fromHere, clientFrom)
}

// jumpOff is what ⌥ and a digit do in a marked pane, with digitHere for the
// digit: it hands the console the digit, the tty and the pane as handOff
// does, but leaves the client where it is. The console moves it, or types
// the key back for a phone, which has no ⌥ and sent Esc then the digit. The
// console is the one goTo finds when it has a console pane, else the first
// console. With no console pane in either, the key goes on to the pane as
// typed.
var jumpOff = func() string {
	to := "#{&&:#{==:#{session_name}," + toHere + "}," + atHome + "}"
	pick := "#{?" + aConsolePaneIn(to) + "," + toHere + "," + Home + "}"
	either := aConsolePaneIn("#{||:" + to + ",#{==:#{session_name}," + Home + "}}")
	return filled(`if-shell -F "#{!=:`+either+`,}" { `+handIn("#{==:#{session_name},"+pick+"}", keycmd.FlipPrefix("jump"), digitHere+" "+fromHere)+
		` } { send-keys M-`+digitHere+` }`, toHere, consoleOf, fromHere, clientFrom)
}()

// jumpOption holds jumpOff for every client alike; each ⌥ and digit expands
// it in its own client's context, with its digit.
const jumpOption = "@matchblox_jumpoff"

// digitHere is the digit of jumpOff.
const digitHere = "<n>"

// aConsolePaneIn is not empty while a session where the format in is true
// has a pane handIn sends to.
func aConsolePaneIn(in string) string {
	return "#{S:#{?" + in + ",#{W:#{P:#{?" + isConsolePane + ",1,}}},}}"
}

// handIn sends prefix, text and ESC \ to each console pane of the sessions
// where the format in is true.
func handIn(in, prefix, text string) string {
	return `run-shell -C "#{S:#{?` + in + `,#{W:#{P:#{?` + isConsolePane +
		`,send-keys -t #{pane_id} -H ` + hexKeys(prefix) +
		` ; send-keys -t #{pane_id} -l '` + text + `' ; send-keys -t #{pane_id} -H 1b 5c ; ,}}},}}"`
}

// FlipKeysArgv binds ⌥s and ⌥n, and the phone's flip and next buttons
// (user keys), on the console's tmux server. In a pane the service marked
// as an agent's they go to the console (handOff); in any other pane the
// key goes on as typed, so a shell or an editor keeps it, and at the
// console it is the console's own key.
func FlipKeysArgv() []string {
	argv := mux.Command("")
	for _, k := range []struct {
		key, kind, apc, prefix, elsewhere string
		slot                              int
	}{
		{FlipKey, "flip", keycmd.FlipAPC(""), "s", FlipElsewhere, keycmd.FlipSlot},
		{NextKey, "next", keycmd.NextAPC(""), "", "", keycmd.NextSlot}, // prefix n stays tmux's next window
	} {
		slot := strconv.Itoa(k.slot)
		bind := []string{"if-shell", "-F", "#{" + MatchOption + "}", handOff(k.kind), "send-keys " + k.key}
		if len(argv) > 1 {
			argv = append(argv, ";")
		}
		argv = append(argv, "set-option", "-s", "user-keys["+slot+"]", k.apc,
			";", "bind-key", "-n", k.key)
		argv = append(argv, bind...)
		argv = append(append(argv, ";", "bind-key", "-n", "User"+slot), bind...)
		if k.prefix == "" {
			continue
		}
		// The prefix key is the fallback for a terminal that does not send
		// Option as Meta. Elsewhere than an agent's pane or the console it
		// says where it works, and types nothing.
		prefix := []string{"if-shell", "-F", "#{" + MatchOption + "}", handOff(k.kind),
			`if-shell -F "` + runsConsole + `" "send-keys ` + k.key + `" "display-message '` + k.elsewhere + `'"`}
		argv = append(append(argv, ";", "bind-key", k.prefix), prefix...)
	}
	// tmux's own prefix s, the session tree, moves to prefix S.
	return append(argv, ";", "bind-key", "S", "choose-tree", "-Zs")
}

// JumpKeysArgv binds ⌥1 … ⌥9, beside FlipKeysArgv: one command would be
// too long for tmux. In a marked pane each goes straight to that session's
// pane (jumpOff, kept once in jumpOption); in any other pane it goes on as
// typed.
func JumpKeysArgv() []string {
	argv := append(mux.Command(""), "set-option", "-g", jumpOption, jumpOff)
	for n := 1; n <= 9; n++ {
		key := "M-" + strconv.Itoa(n)
		argv = append(argv, ";", "bind-key", "-n", key, "if-shell", "-F", "#{"+MatchOption+"}",
			`run-shell -C "#{E;s/`+digitHere+`/`+strconv.Itoa(n)+`/:`+jumpOption+`}"`, "send-keys "+key)
	}
	return argv
}
