// Package keycmd is the one table of agent slash commands. The console and the
// iOS app read the same JSON (linked at testdata/keys/commands.json).
package keycmd

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/blox-eng/matchblox/internal/sample"
)

type Command struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Agent string `json:"agent"`
	Mark  string `json:"mark"`
	Run   string `json:"run"` // "compact" or "type"
	Text  string `json:"text"`
	Slot  int    `json:"slot"`
}

//go:embed commands.json
var raw []byte

var table = func() []Command {
	var cs []Command
	if err := json.Unmarshal(raw, &cs); err != nil {
		panic("keycmd: commands.json: " + err.Error())
	}
	return cs
}()

func All() []Command { return append([]Command(nil), table...) }

func ForAgent(agent string) []Command {
	var out []Command
	for _, c := range table {
		if c.Agent == agent {
			out = append(out, c)
		}
	}
	return out
}

func Sequence(id string) string { return "\x1b_matchblox;cmd=" + id + "\x1b\\" }

func AgentSignal(agent string) string { return "\x1b_matchblox;agent=" + agent + "\x1b\\" }

// PaneSignal tells the app which tmux pane agent runs in.
func PaneSignal(agent, pane string) string { return AgentSignal(agent + ";pane=" + pane) }

// MarksSignal is the console's announce that it reads the marker.
func MarksSignal() string { return AgentSignal(";marks") }

// BoardSignal tells the app the board's keys for its belt: keys is the
// console's value (beltValue in internal/app), "" when the board is gone.
func BoardSignal(keys string) string { return "\x1b_matchblox;board=" + keys + "\x1b\\" }

const (
	// MarkKey is what the app sends before a Return or a press, so tmux
	// hands the console the tty of the client that sent it.
	MarkKey = "\x1b_matchblox;mark\x1b\\"
	// MarkSlot is MarkKey's user-keys slot (900 is home, 901-914 commands).
	MarkSlot = 950
	// MarkedPrefix is what the binding hands the console, then the tty, then ESC \.
	MarkedPrefix = "\x1b_matchblox;from="
	// ViewerKey is what tmux hands the console when a terminal comes to
	// show it: the console then announces the marks (MarksSignal) at once.
	ViewerKey = "\x1b_matchblox;viewer\x1b\\"
	// BeltKey is the app's answer to each board= value it takes while its
	// belt shows the Board layout: the console then draws no key line.
	BeltKey = "\x1b_matchblox;belt\x1b\\"
	// BeltSlot is BeltKey's user-keys slot.
	BeltSlot = 951
	// BeltFromPrefix is what BeltKey's binding hands the console, then the
	// tty of the client that answered, then ESC \.
	BeltFromPrefix = "\x1b_matchblox;belt="
	// TapSlot is the user-keys slot of the first of TapKeys; each next key
	// takes the next slot.
	TapSlot = 952
	// TappedPrefix is what a tap's binding hands the console, then the key,
	// ";", the tty of the client that tapped, then ESC \.
	TappedPrefix = "\x1b_matchblox;tapped="
	// ClosePrefix is what prefix x in the console's window hands the
	// console, then the id of the pane that had the keys, then ESC \.
	ClosePrefix = "\x1b_matchblox;close="
)

// TapKeys are the act keys of the app's belt. A tap on one sends TapKey,
// which no keyboard sends, so it never reads as a typed letter or as an
// Esc then a letter.
var TapKeys = []string{"p", "y", "s", "g", "/", "m", "c", "z", "N", "x", "?", ",", "t", "D", "a", "n"}

// TapKey is what the app sends for a tap on the belt's act key key.
func TapKey(key string) string { return "\x1b_matchblox;tap=" + key + "\x1b\\" }

// ParseTapped reads what a tap's binding hands the console: the key and
// the tty of the client that tapped.
func ParseTapped(apc string) (key, tty string, ok bool) {
	body, ok := strings.CutPrefix(apc, TappedPrefix)
	if !ok {
		return "", "", false
	}
	if body, ok = strings.CutSuffix(body, "\x1b\\"); !ok {
		return "", "", false
	}
	key, tty, ok = strings.Cut(body, ";")
	return key, tty, ok && key != "" && tty != ""
}

// ParseClose reads what prefix x hands the console: a tmux pane id as tmux
// writes it. tmux reads %01 as %1, so a leading 0 is refused: the console
// tells its own panes apart by the id's text.
func ParseClose(apc string) (pane string, ok bool) {
	body, ok := strings.CutPrefix(apc, ClosePrefix)
	if !ok {
		return "", false
	}
	if body, ok = strings.CutSuffix(body, "\x1b\\"); !ok {
		return "", false
	}
	digits, ok := strings.CutPrefix(body, "%")
	if !ok || digits == "" || strings.Trim(digits, "0123456789") != "" || len(digits) > 1 && digits[0] == '0' {
		return "", false
	}
	return body, true
}

// OtherAgent is the agent signal's id for a pane whose agent has no
// commands: the app keeps its command keys dim there.
const OtherAgent = "other"

// AgentOf is the table's id of the agent a session runs.
func AgentOf(agent string) string {
	if agent == sample.CursorAgent {
		return "cursor"
	}
	return agent
}
