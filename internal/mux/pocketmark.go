package mux

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// PocketMark is the window option a pane stream sets on a window while the
// phone holds it: a Pocket as JSON, all the phone changed, so a service
// that dies mid-stream gives it back at its next start.
const PocketMark = "@matchblox-pocket"

// Pocket is a window as the desk had it before the phone took it. A
// window-local option it had none of is "".
type Pocket struct {
	WindowSize string `json:"window_size"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	Fmt        string `json:"fmt"`
	CurFmt     string `json:"cur_fmt"`
	Zoomed     bool   `json:"zoomed"`
	Layout     string `json:"layout"`
	Active     string `json:"active"`
}

// PocketWindows lists every window of the server with a PocketMark.
func (t Tmux) PocketWindows() ([]SizedWindow, error) {
	return t.markedWindows(PocketMark)
}

// RestorePocket gives a window back as its mark says: its window-size (and
// the size of a manual one; any other refits to its clients), its status
// formats, its layout (which unzooms it), its active pane and its zoom.
// The mark goes in a command of its own: tmux skips the rest of a line
// after one fails, as select-pane does on a pane that has gone.
func (t Tmux) RestorePocket(window, mark string) error {
	var p Pocket
	if err := json.Unmarshal([]byte(mark), &p); err != nil {
		_, _ = t.run(append(t.commandArgv(), "set-option", "-w", "-u", "-t", window, PocketMark))
		return fmt.Errorf("pocket mark of %s: %w", window, err)
	}
	argv := t.commandArgv()
	switch {
	case p.WindowSize == "manual" && p.Cols > 0 && p.Rows > 0 && p.Cols <= maxSize && p.Rows <= maxSize:
		argv = append(argv, "set-option", "-w", "-t", window, "window-size", "manual", ";",
			"resize-window", "-t", window, "-x", strconv.Itoa(p.Cols), "-y", strconv.Itoa(p.Rows), ";")
	case slices.Contains(windowSizes, p.WindowSize):
		argv = append(argv, "set-option", "-w", "-t", window, "window-size", p.WindowSize, ";")
	default:
		argv = append(argv, "set-option", "-w", "-u", "-t", window, "window-size", ";")
	}
	argv = append(argv, setOrUnset(window, "window-status-format", p.Fmt)...)
	argv = append(argv, setOrUnset(window, "window-status-current-format", p.CurFmt)...)
	if p.Layout != "" {
		argv = append(argv, "select-layout", "-t", window, p.Layout, ";")
	}
	if p.Active != "" {
		argv = append(argv, "select-pane", "-t", p.Active, ";")
		if p.Zoomed {
			argv = append(argv, "resize-pane", "-Z", "-t", p.Active, ";")
		}
	}
	_, err := t.run(argv[:len(argv)-1])
	if _, unmark := t.run(append(t.commandArgv(), "set-option", "-w", "-u", "-t", window, PocketMark)); err == nil {
		err = unmark
	}
	return err
}

func setOrUnset(window, option, value string) []string {
	if value == "" {
		return []string{"set-option", "-w", "-u", "-t", window, option, ";"}
	}
	return []string{"set-option", "-w", "-t", window, option, value, ";"}
}
