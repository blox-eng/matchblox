package panes

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/sample"
)

// BesideKey flips between the list and the agent beside it. Only the
// console's window takes it; anywhere else it types as usual.
const BesideKey = "C-q"

// flipBeside is the flip, as a tmux command list for run-shell -C, which
// expands the options first. On the console's pane it sends C-q to
// matchblox; on any other pane it goes to the console. -Z keeps a zoomed
// window zoomed, so the phone stays one pane. In REVIEW and COMMENT the
// agent seat runs the review, where C-q is esc: it goes to the seat.
const flipBeside = `#{?#{&&:#{==:#{pane_id},#{` + sample.BesideOption + `}},#{||:#{==:#{` + sample.ModeOption + `},REVIEW},#{==:#{` + sample.ModeOption + `},COMMENT}}},` +
	`send-keys -t #{` + sample.BesideOption + `} ` + BesideKey + `,` +
	`#{?#{==:#{pane_id},#{` + sample.ConsoleOption + `}},` +
	`send-keys -t #{` + sample.ConsoleOption + `} ` + BesideKey + `,` +
	`select-pane -Z -t #{` + sample.ConsoleOption + `}}}`

// ShellFlipArgv binds t in the view session's key table. On the shell pane
// it selects the agent. On any other pane it types t. It is not a root
// binding, so an agent pane still receives t. writeDesk also writes AGENT
// on the console pane named by @matchblox_desk. That pane is this machine's
// only: a peer's tmux must not be given it, because pane ids repeat.
func ShellFlipArgv(table string, writeDesk bool) []string {
	act := "run-shell -C 'select-pane -t #{" + sample.ShellAgentOption + "}'"
	if writeDesk {
		act = "run-shell -C 'select-pane -t #{" + sample.ShellAgentOption + "} ; set-option -w -t #{" + sample.ShellDeskOption + "} " + sample.ModeOption + " AGENT'"
	}
	return onHome("bind-key", "-T", table, "t", "if-shell", "-F", "#{"+sample.ShellOption+"}", act, "send-keys -l t")
}

// BesideKeysArgv binds BesideKey on the console's tmux server, in the
// console's session and in windows that have an agent beside the list.
func BesideKeysArgv() []string {
	guard := "#{&&:" + atHome + ",#{" + sample.BesideOption + "}}"
	return onHome("bind-key", "-n", BesideKey, "if-shell", "-F", guard, "run-shell -C '"+flipBeside+"'", "send-keys "+BesideKey)
}

// CloseBeforeOption keeps the line `tmux list-keys -T prefix x` gave before
// matchblox bound it, so a second console start does not take matchblox's
// own binding as the builder's.
const CloseBeforeOption = "@matchblox_close_before"

// closeKeyLine is a list-keys line for prefix x: its repeat flag, then the
// command. tmux writes the line's command separators as `\;`.
var closeKeyLine = regexp.MustCompile(`^bind-key\s+(-r\s+)?-T\s+prefix\s+x\s+(.+)$`)

// CloseKeyBefore is the builder's own list-keys line for prefix x: keys, or
// kept (CloseBeforeOption) where keys is matchblox's binding. It is ""
// where x had no binding: then prefix x does nothing outside the console's
// window, as before.
func CloseKeyBefore(keys, kept string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(keys), "\n")
	if strings.Contains(line, hexKeys(keycmd.ClosePrefix)) {
		line = kept
	}
	if strings.Contains(line, hexKeys(keycmd.ClosePrefix)) || !closeKeyLine.MatchString(line) {
		return ""
	}
	return line
}

// CloseKeyArgv binds prefix x. In a window that names its console it hands
// the console the id of the pane with the keys, and tmux closes nothing:
// the console knows which panes are its own. Elsewhere it runs the command
// of before (CloseKeyBefore), with its repeat flag.
func CloseKeyArgv(before string) []string {
	guard := "#{&&:" + atHome + ",#{" + sample.ConsoleOption + "}}"
	hand := "run-shell -C 'send-keys -t " + handTarget + " -H " + hexKeys(keycmd.ClosePrefix) +
		" ; send-keys -t " + handTarget + " -l #{pane_id} ; send-keys -t " + handTarget + " -H 1b 5c'"
	bind := []string{"bind-key"}
	act := []string{"if-shell", "-F", guard, hand}
	if m := closeKeyLine.FindStringSubmatch(before); m != nil {
		if m[1] != "" {
			bind = append(bind, "-r")
		}
		// One argument of if-shell is one command list: its separator is ;.
		act = append(act, strings.ReplaceAll(strings.TrimSpace(m[2]), ` \; `, " ; "))
	}
	bind = append(append(bind, "-T", "prefix", "x"), act...)
	return onHome(append([]string{"set-option", "-g", CloseBeforeOption, before, ";"}, bind...)...)
}

// endBeside, in a window whose console pane was #{hook_pane}, forgets the
// agent pane and a chain view's panes, and kills them. Only the consoles'
// sessions are read, so a window it shares with a grouped session is ended
// once: a second kill-pane of a pane gone would stop the list. The options
// go first: tmux expands the whole list before it runs it, and the last
// kill-pane ends the window, where a set-option after it would fail. With
// no client, tmux keeps that error and shows it over the next console.
const endBeside = `#{S:#{?` + atHome + `,#{W:#{?#{==:#{` + sample.ConsoleOption + `},#{hook_pane}},` +
	`set-option -wu -t #{window_id} ` + sample.BesideOption + ` ; set-option -wu -t #{window_id} ` + sample.ChainOption +
	` ; set-option -wu -t #{window_id} ` + sample.HeaderOption + ` ; set-option -wu -t #{window_id} ` + sample.BarOption +
	` ; set-option -wu -t #{window_id} ` + sample.ModeOption +
	` ; set-option -wu -t #{window_id} ` + sample.ReviewOption +
	` ; set-option -wu -t #{window_id} ` + sample.ConsoleOption + ` ; ` +
	`#{P:#{?#{||:#{==:#{pane_id},#{` + sample.BesideOption + `}},#{||:#{==:#{pane_id},#{` + sample.HeaderOption + `}},#{||:#{==:#{pane_id},#{` + sample.BarOption + `}},#{m:* #{pane_id} *, #{` + sample.ChainOption + `} }}}},kill-pane -t #{pane_id} ; ,}},}},}}`

// BesideHookArgv ends the agent pane with the console's, however the console
// ended (a crash too), so the next matchblox attaches to no agent without a
// list. tmux runs only global hooks for a pane that is gone (3.4: the pane
// and its window are no target any more), so the hooks are global and find
// the window by its console. A respawn of the console pane (-k) and the
// console's own restart, which runs the binary in its place, end no pane:
// the agent pane stays for the console to adopt. pane-died is the same end
// under remain-on-exit. The hooks use MarkKey's slot.
func BesideHookArgv() []string {
	slot := strconv.Itoa(keycmd.MarkSlot)
	hook := `run-shell -C "` + endBeside + `"`
	return onHome("set-hook", "-g", "pane-exited["+slot+"]", hook,
		";", "set-hook", "-g", "pane-died["+slot+"]", hook)
}
