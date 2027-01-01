package app

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/proto"
)

// The console's keys, as data: one keymap per layer, one bkey.Binding per
// act. A binding's help key and text are what the footer shows today; a
// few texts are tuned to the footer's wording, and a draw site may pass its
// own label.

// bind is a binding of one act: its keys, and the help key and label.
func bind(keys []string, helpKey, desc string) bkey.Binding {
	return bkey.NewBinding(bkey.WithKeys(keys...), bkey.WithHelp(helpKey, desc))
}

func ks(k ...string) []string { return k }

type keymaps struct {
	global   globalKeys
	main     mainKeys
	form     formKeys
	view     viewKeymap
	sheet    sheetKeys
	room     roomKeys
	search   searchKeys
	pair     pairKeys
	takeOver takeOverKeys
	confirm  confirmKeys
	scan     scanKeys
	ask      askKeys
	board    boardKeys
	side     sideKeys
	desk     deskKeys
	review   reviewKeys
	rule     ruleKeys
	accounts accountKeys
}

type shellKeymaps struct {
	shell  shellKeys
	typing shellTypingKeys
}

// shadowsMain are the keys a modal layer shares with mainKeys on purpose:
// the layer is on top, so its key wins. A new overlap fails
// TestKeymapsHaveNoCollisions until it is added here.
var shadowsMain = map[string]map[string]bool{
	"form":     {"esc": true, "enter": true, "tab": true, "shift+tab": true, "up": true, "down": true, "space": true},
	"sheet":    {"esc": true, "enter": true, "tab": true, "space": true},
	"room":     {"esc": true, "enter": true, "y": true},
	"search":   {"esc": true, "enter": true},
	"pair":     {"c": true, "esc": true, "enter": true},
	"takeOver": {"y": true, "n": true},
	"confirm":  {"y": true, "enter": true, "up": true, "k": true, "down": true, "j": true},
	"scan":     {"y": true, "n": true, "esc": true},
	"ask":      {"esc": true, "enter": true, "c": true},
	"board":    {"c": true, "s": true, "a": true, "n": true},
	"side":     {"enter": true, "esc": true, "up": true, "down": true},
	"accounts": {"a": true, "n": true, "c": true},
	"review":   {"n": true, "s": true, "y": true, "f": true, "d": true},
}

func defaultKeys() keymaps {
	return keymaps{
		global: globalKeys{Quit: bind(ks("ctrl+c"), "ctrl+c", "quit")},
		main: mainKeys{
			Stoker:     bind(ks("c"), "c", "stoker"),
			Quit:       bind(ks("q"), "q", "quit"), // ctrl+c is global.Quit
			NextTab:    bind(ks("tab"), "tab", "next"),
			PrevTab:    bind(ks("shift+tab"), "shift+tab", "back"),
			Search:     bind(ks("/"), "/", "find"),
			Back:       bind(ks("esc"), "esc", "clear"),
			Sort:       bind(ks("s"), "s", "sort"),
			Park:       bind(ks("z"), "z", "park"),
			MemRecover: bind(ks("b"), "b", "memory recover"),
			Mark:       bind(ks("space", " "), "␣", "mark"),
			Exited:     bind(ks("e"), "e", "show exited"),
			MarkSafe:   bind(ks("X", "shift+x"), "X", "all safe"),
			QuitAgent:  bind(ks("Q", "shift+q"), "Q", "quit it"),
			Up:         bind(ks("up", "k"), "↑↓", "move"),
			Down:       bind(ks("down", "j"), "↑↓", "move"),
			Open:       bind(ks("enter"), "⏎", "open"),
			Second:     bind(ks("x"), "x", "close"),
			New:        bind(ks("N", "shift+n"), "N", "new"),
			Switch:     bind(ks("A", "shift+a"), "A", "switch"),
			Grant:      bind(ks("y"), "y", "give the go"),
			Dismiss:    bind(ks("d"), "d", "dismiss"),
			Stoke:      bind(ks("f"), "f", "stoker"),
			StokeChain: bind(ks("F", "shift+f"), "F", "stoke chain"),
			Night:      bind(ks("n"), "n", "stop night"),
			Order:      bind(ks("o"), "o", "new order"),
			Rename:     bind(ks("r"), "r", "rename"),
			StartAgain: bind(ks("R", "shift+r"), "R", "start again"),
			Jump:       bind(ks("ctrl+o"), "ctrl+o", "go in"),
			WasInto:    bind(ks("a"), "a", ""), // ctrl+o goes in now: a says so once
		},
		form: formKeys{
			Close: bind(ks("esc"), "esc", ""),
			Enter: bind(ks("enter"), "⏎", "start"),
			Next:  bind(ks("tab"), "tab", "next"),
			Prev:  bind(ks("shift+tab"), "shift+tab", "back"),
			Down:  bind(ks("down"), "↑↓", "move"),
			Up:    bind(ks("up"), "↑↓", "move"),
			Left:  bind(ks("left"), "←→", "pick"),
			Right: bind(ks("right", "space"), "←→", "pick"),
			Erase: bind(ks("backspace"), "⌫", "erase"),
		},
		view: viewKeymap{
			Back:    bind(ks("ctrl+a"), "ctrl+a m", "back"),
			BackEnd: bind(ks("m"), "m", "back"),
		},
		sheet: sheetKeys{
			Send:  bind(ks("enter"), "⏎", "send"),
			Close: bind(ks("esc"), "esc", ""),
			Chips: bind(ks("tab"), "tab", "chips"),
			Left:  bind(ks("left"), "←→", "pick"),
			Right: bind(ks("right"), "←→", "pick"),
			Tick:  bind(ks("space"), "space", "toggle"),
			Erase: bind(ks("backspace"), "⌫", "erase"),
		},
		room: roomKeys{
			Open:  bind(ks("enter"), "⏎", ""),
			Give:  bind(ks("y"), "y", "give"),
			Back:  bind(ks("esc"), "esc", "back"),
			Erase: bind(ks("backspace"), "⌫", "erase"),
			Flip:  bind(ks("alt+s"), "⌥s", "room"),
			Walk:  bind(ks("alt+n"), "⌥n", "next match"),
		},
		search: searchKeys{
			Clear: bind(ks("esc"), "esc", "clear"),
			Keep:  bind(ks("enter"), "⏎", "keep"),
			Erase: bind(ks("backspace"), "⌫", "erase"),
		},
		pair: pairKeys{
			Copy:  bind(ks("c"), "c", "copies the link"),
			Close: bind(ks("esc"), "esc", "stops"),
			Again: bind(ks("enter"), "Enter", "tries again"),
		},
		confirm: confirmKeys{
			Yes:        bind(ks("y"), "y", "run"),
			Enter:      bind(ks("enter"), "⏎", "run"),
			Also:       bind(ks("m"), "m", "tick it"),
			ScrollDown: bind(ks("down", "j"), "↓", "the rest"),
			ScrollUp:   bind(ks("up", "k"), "↑", "back"),
		},
		takeOver: takeOverKeys{
			Rest: bind(ks("y"), "y", "rest"),
			Keep: bind(ks("n"), "n", "keep"),
		},
		scan: scanKeys{
			Find:  bind(ks("y"), "y", "find"),
			Never: bind(ks("n"), "n", "never"),
			Pick:  bind(ks("p"), "p", "pick folders"),
			Later: bind(ks("esc"), "esc", "later"),
		},
		ask: askKeys{
			Send:   bind(ks("enter"), "⏎", "send"),
			Cancel: bind(ks("esc"), "esc", "cancel the ssh"),
			Erase:  bind(ks("backspace"), "⌫", "erase"),
			Copy:   bind(ks("c"), "c", "copy the link"),
		},
		board: boardKeys{
			Copy:      bind(ks("c"), "c", "copy"),
			Chain:     bind(ks("g"), "g", "chain"),
			Room:      bind(ks("G", "shift+g"), "G", "room"), // beside the list only: g shows the chain there
			Host:      bind(ks("s"), "s", "hosts"),
			Menu:      bind(ks("m"), "m", "menu"),
			Merge:     bind(ks("p"), "p", "merge"),
			Ship:      bind(ks("S", "shift+s"), "S", "SHIP"),
			SpacePrev: bind(ks("["), "[", "prev space"),
			SpaceNext: bind(ks("]"), "]", "next space"),
			Approve:   bind(ks("a"), "a", "approve"),
			Reject:    bind(ks("n"), "n", "reject"),
		},
		side: sideKeys{
			Enter:    bind(ks("enter"), "⏎", "send"),
			Erase:    bind(ks("backspace"), "⌫", "erase"),
			Leave:    bind(ks("esc"), "esc", "list"),
			Up:       bind(ks("up"), "↑↓", "choose"),
			Down:     bind(ks("down"), "↑↓", "choose"),
			Unhide:   bind(ks("h"), "h", "show the host"),
			List:     bind(ks("left"), "◂", "list"),
			HideList: bind(ks("ctrl+l"), "ctrl+l", "list"),
			Jump:     bind(ks("alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7", "alt+8", "alt+9"), "⌥1-9", "jump"),
			Flip:     bind(ks("ctrl+q"), "ctrl+q", "agent"),
			OpenRow:  bind(ks("right"), "→", "more"),
			View:     bind(ks("v"), "v", "view"),
			ByChain:  bind(ks("C", "shift+c"), "C", "by chain"),
		},
		review: reviewKeys{
			NextHunk: bind(ks("n"), "n", "next hunk"),
			PrevHunk: bind(ks("p"), "p", "previous hunk"),
			Viewed:   bind(ks("v"), "v", "viewed"),
			Side:     bind(ks("s"), "s", "side by side"),
			OK:       bind(ks("y"), "y", "ok to push"),
			Files:    bind(ks("f"), "f", "file list"),
			Dismiss:  bind(ks("d"), "d", "dismiss a held push's card"),
		},
		// desk names the keys the sheet lists that no other layer owns.
		// bindings() is the four the belt and the docs name. The shell's
		// ctrl+d and the review's page keys stay off it.
		desk: deskKeys{
			Question: bind(ks("?"), "?", "keys"),
			Cog:      bind(ks(","), ",", "machine"),
			Shell:    bind(ks("t"), "t", "shell"),
			Diff:     bind(ks("D", "shift+d"), "D", "diff"),
			ShellEnd: bind(ks("ctrl+d"), "ctrl+d", "end"),
			PageUp:   bind(ks("pgup"), "pgup", "page up"),
			PageDown: bind(ks("pgdown"), "pgdown", "page down"),
		},
		rule: ruleKeys{
			Place: bind(ks("1", "2", "3"), "1 2 3", "place"),
			Yes:   bind(ks("y"), "y", "start it"),
			No:    bind(ks("n"), "n", "drop it"),
		},
		accounts: accountKeys{
			Open: bind(ks("a"), "a", "accounts"),
			Add:  bind(ks("n"), "n", "add"),
			Copy: bind(ks("c"), "c", "copy MCP sign-ins"),
		},
	}
}

// KeyNames is each key of the console's keymaps, once: what a walk of every key
// presses.
func KeyNames() []string {
	k := defaultKeys()
	var names []string
	for _, layer := range [][]bkey.Binding{k.global.bindings(), k.main.bindings(), k.form.bindings(), k.view.bindings(),
		k.sheet.bindings(), k.room.bindings(), k.search.bindings(), k.pair.bindings(), k.takeOver.bindings(), k.confirm.bindings(),
		k.scan.bindings(), k.ask.bindings()} {
		for _, b := range layer {
			names = append(names, b.Keys()...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func defaultShellKeys() shellKeymaps {
	return shellKeymaps{
		shell: shellKeys{
			Quit:      bind(ks("q"), "q", "quit"),
			Up:        bind(ks("up", "k"), "↑↓", "select"),
			Down:      bind(ks("down", "j"), "↑↓", "select"),
			Back:      bind(ks("esc"), "esc", "back"),
			Remove:    bind(ks("x"), "x", "remove"),
			Open:      bind(ks("enter"), "⏎", "open"),
			Tick:      bind(ks("space"), "space", "show/hide"),
			Connect:   bind(ks("c"), "c", "connect"),
			Update:    bind(ks("u"), "u", "update"),
			Dismiss:   bind(ks("d"), "d", "dismiss"),
			Yes:       bind(ks("y"), "y", "run"),
			Interrupt: bind(ks("ctrl+c"), "ctrl+c", "quit"),
		},
		typing: shellTypingKeys{
			Cancel:  bind(ks("esc"), "esc", "cancel"),
			Connect: bind(ks("enter"), "⏎", "connect"),
			Erase:   bind(ks("backspace"), "⌫", "erase"),
		},
	}
}

// globalKeys work in every layer.
type globalKeys struct{ Quit bkey.Binding }

func (k globalKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Quit} }

// mainKeys are the console's own keys: the tabs, with nothing on top.
type mainKeys struct {
	Stoker, Quit, NextTab, PrevTab, Search, Back, Sort      bkey.Binding
	Park, Mark, Exited, MarkSafe, QuitAgent, Up, Down, Open bkey.Binding
	Second, New, Switch, Grant, Dismiss                     bkey.Binding
	Stoke, StokeChain, Night, Order, Rename, Jump, WasInto  bkey.Binding
	StartAgain, MemRecover                                  bkey.Binding
}

func (k mainKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Stoker, k.Quit, k.NextTab, k.PrevTab, k.Search, k.Back, k.Sort,
		k.Park, k.Mark, k.Exited, k.MarkSafe, k.QuitAgent, k.Up, k.Down, k.Open,
		k.Second, k.New, k.Switch, k.Grant, k.Dismiss,
		k.Stoke, k.StokeChain, k.Night, k.Order, k.Rename, k.Jump, k.WasInto, k.StartAgain, k.MemRecover}
}

// formKeys are the new-session, switch and rename form. Down and Up go to
// the next and the previous field, and move in where's list when it is
// open.
type formKeys struct{ Close, Enter, Next, Prev, Down, Up, Left, Right, Erase bkey.Binding }

func (k formKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Close, k.Enter, k.Next, k.Prev, k.Down, k.Up, k.Left, k.Right, k.Erase}
}

// viewKeymap are the demo stand-in's own keys: ctrl+a, then m within a
// second (viewBackWait), goes back to Sessions. Every other key goes to the
// agent's pane in the demo's world.
type viewKeymap struct{ Back, BackEnd bkey.Binding }

func (k viewKeymap) bindings() []bkey.Binding {
	return []bkey.Binding{k.Back, k.BackEnd}
}

// sheetKeys are the stoker's order sheet.
type sheetKeys struct{ Send, Close, Chips, Left, Right, Tick, Erase bkey.Binding }

func (k sheetKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Send, k.Close, k.Chips, k.Left, k.Right, k.Tick, k.Erase}
}

// searchKeys are the search line. Every printable key is text.
type searchKeys struct{ Clear, Keep, Erase bkey.Binding }

func (k searchKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Clear, k.Keep, k.Erase} }

// pairKeys are the pair page.
type pairKeys struct{ Copy, Close, Again bkey.Binding }

func (k pairKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Copy, k.Close, k.Again} }

// takeOverKeys answer "take over?": y rests the stoker, n keeps it on.
type takeOverKeys struct{ Rest, Keep bkey.Binding }

func (k takeOverKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Rest, k.Keep} }

// scanKeys answer "Find the Git repositories in your home folder?".
type scanKeys struct{ Find, Never, Pick, Later bkey.Binding }

func (k scanKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Find, k.Never, k.Pick, k.Later} }

// askKeys answer an ssh prompt. Every other key is text for its field.
type askKeys struct{ Send, Cancel, Erase, Copy bkey.Binding }

func (k askKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Send, k.Cancel, k.Erase, k.Copy} }

// boardKeys are the list's own keys, over mainKeys while the Sessions tab
// shows: ↑ ↓ ⏎ x y esc and the rest keep their mainKeys bindings.
type boardKeys struct {
	Copy, Chain, Room, Host, Menu, Merge, Ship, SpacePrev, SpaceNext, Approve, Reject bkey.Binding
}

func (k boardKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Copy, k.Chain, k.Room, k.Host, k.Menu, k.Merge, k.Ship, k.SpacePrev, k.SpaceNext, k.Approve, k.Reject}
}

// sideKeys are the chat's line and the list beside it. In the line every
// printable key is text; only the arrows choose, and only with the line
// empty. In the list ⏎ goes back to the line, and the board's keys act on
// the chosen session. List comes back to the list from a chat that has the
// screen; HideList hides or shows the list, from either place. Jump
// chooses the session with that number on the chosen session's host.
type sideKeys struct {
	Enter, Erase, Leave, Up, Down, Unhide, List, HideList, Jump, Flip, OpenRow, View, ByChain bkey.Binding
}

// reviewKeys are the review pane's own: n and p go from hunk to hunk, v
// marks the file viewed, s draws old and new side by side, y says the head
// is ok to push, f goes back to a large diff's file list, and d dismisses
// the card of a held push.
type reviewKeys struct{ NextHunk, PrevHunk, Viewed, Side, OK, Files, Dismiss bkey.Binding }

func (k reviewKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.NextHunk, k.PrevHunk, k.Viewed, k.Side, k.OK, k.Files, k.Dismiss}
}

type ruleKeys struct{ Place, Yes, No bkey.Binding }

// deskKeys are the desk keys no other layer owns: ? opens the keys sheet,
// , opens Machine, t asks for the shell, D is the diff, and ctrl+d
// belongs to the shell.
type deskKeys struct{ Question, Cog, Shell, Diff, ShellEnd, PageUp, PageDown bkey.Binding }

func (k deskKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Question, k.Cog, k.Shell, k.Diff}
}

func (k sideKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Enter, k.Erase, k.Leave, k.Up, k.Down, k.Unhide, k.List, k.HideList, k.Jump, k.Flip, k.OpenRow, k.View, k.ByChain}
}

// shellKeys are the Hosts list. Update and Dismiss act on a host on
// another release than the console.
type shellKeys struct {
	Quit, Up, Down, Back, Remove, Open, Tick, Connect, Update, Dismiss, Yes, Interrupt bkey.Binding
}

func (k shellKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Quit, k.Up, k.Down, k.Back, k.Remove, k.Open, k.Tick, k.Connect, k.Update, k.Dismiss, k.Yes, k.Interrupt}
}

// shellTypingKeys are the host name line.
type shellTypingKeys struct{ Cancel, Connect, Erase bkey.Binding }

func (k shellTypingKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Cancel, k.Connect, k.Erase}
}

// confirmKeys answer a pending action and scroll its diff preview.
// accountKeys are the accounts sheet's own: Open is Machine's way to it.
// It moves, opens and removes with the main keys, and its form types with
// the form's.
type accountKeys struct{ Open, Add, Copy bkey.Binding }

func (k accountKeys) bindings() []bkey.Binding { return []bkey.Binding{k.Open, k.Add, k.Copy} }

type confirmKeys struct{ Yes, Enter, Also, ScrollDown, ScrollUp bkey.Binding }

func (k confirmKeys) bindings() []bkey.Binding {
	return []bkey.Binding{k.Yes, k.Enter, k.Also, k.ScrollDown, k.ScrollUp}
}

// keyNames are the keys the demo's stand-in sends by name, with every ctrl key of
// proto.CtrlKeys: the phone's belt has a Ctrl key for them (#300).
var keyNames = func() map[string]string {
	names := map[string]string{
		"up": "Up", "down": "Down", "left": "Left", "right": "Right", "enter": "Enter", "tab": "Tab",
		"shift+tab": "BTab", "esc": "Escape", "ctrl+c": "C-c", "ctrl+a": "C-a", "backspace": "BSpace", "pgup": "PPage", "pgdown": "NPage", "space": proto.LitPrefix + " ",
	}
	for _, l := range proto.CtrlKeys {
		names["ctrl+"+string(l)] = "C-" + string(l)
	}
	return names
}()

// tmuxKeyRE is a tmux key name as tmux prints one: modifiers, then one
// character or a word (Space, F12).
var tmuxKeyRE = regexp.MustCompile(`^((?:[CMS]-)*)([!-~]|[A-Za-z][A-Za-z0-9]+)$`)

// prefixName is a tmux prefix as the key line writes keys: C-a is ctrl+a. A
// prefix of None, or none that tmux would print, has no name.
func prefixName(prefix string) (string, bool) {
	match := tmuxKeyRE.FindStringSubmatch(prefix)
	if match == nil || prefix == "None" {
		return "", false
	}
	mods := strings.NewReplacer("C-", "ctrl+", "M-", "alt+", "S-", "shift+").Replace(match[1])
	if len(match[2]) > 1 {
		return mods + strings.ToLower(match[2]), true
	}
	return mods + match[2], true
}

// keyName is k as the service takes it: a key name, or proto.LitPrefix and the
// text it types. A key with no name and no text is not sent.
func keyName(k tea.KeyPressMsg) (text string, ok bool) {
	if name, ok := keyNames[k.String()]; ok {
		return name, true
	}
	if k.Mod&^tea.ModShift != 0 || k.Text == "" || strings.IndexFunc(k.Text, unicode.IsControl) >= 0 {
		return "", false
	}
	return proto.LitPrefix + k.Text, true
}

// keyPress is the key a tap presses.
func keyPress(k string) tea.KeyPressMsg {
	switch k {
	case "":
		return tea.KeyPressMsg{} // no key: it matches no binding
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	}
	if r := []rune(k); len(r) == 6 && k[:5] == "ctrl+" {
		return tea.KeyPressMsg{Code: r[5], Mod: tea.ModCtrl}
	}
	if r := []rune(k); len(r) == 5 && k[:4] == "alt+" {
		return tea.KeyPressMsg{Code: r[4], Mod: tea.ModAlt}
	}
	if r := []rune(k); len(r) == 7 && k[:6] == "shift+" {
		return tea.KeyPressMsg{Code: r[6], Mod: tea.ModShift}
	}
	r := []rune(k)
	return tea.KeyPressMsg{Code: r[0], Text: k}
}
