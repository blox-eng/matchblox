package panes

import (
	"cmp"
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

// CloseBeforeOption keeps the command prefix x had before matchblox bound
// it, so a second console start does not take matchblox's own binding as
// the builder's.
const CloseBeforeOption = "@matchblox_close_before"

const closeKeyDefault = `confirm-before -p "kill-pane #P? (y/n)" kill-pane`

var closeKeyLine = regexp.MustCompile(`-T\s+prefix\s+x\s+(.+)$`)

// CloseKeyBefore is the command prefix x runs outside the console's
// window: the binding of `tmux list-keys -T prefix x` (keys), or kept
// (CloseBeforeOption) where that binding is matchblox's own, or tmux's.
func CloseKeyBefore(keys, kept string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(keys), "\n")
	if strings.Contains(line, hexKeys(keycmd.ClosePrefix)) {
		return cmp.Or(kept, closeKeyDefault)
	}
	if m := closeKeyLine.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	return closeKeyDefault
}

// CloseKeyArgv binds prefix x. In a window that names its console it hands
// the console the id of the pane with the keys, and tmux closes nothing:
// the console knows which panes are its own. Elsewhere it runs before.
func CloseKeyArgv(before string) []string {
	guard := "#{&&:" + atHome + ",#{" + sample.ConsoleOption + "}}"
	hand := "run-shell -C 'send-keys -t " + handTarget + " -H " + hexKeys(keycmd.ClosePrefix) +
		" ; send-keys -t " + handTarget + " -l #{pane_id} ; send-keys -t " + handTarget + " -H 1b 5c'"
	return onHome("set-option", "-g", CloseBeforeOption, before,
		";", "bind-key", "-T", "prefix", "x", "if-shell", "-F", guard, hand, before)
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
