package mux

import (
	"bytes"
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// Pane is one pane on this multiplexer.
type Pane struct {
	ID, Target, Window, Command, Path, Socket, ServerPID, TTY, Jump, ServerStart string
	PID                                                                          int
	Dead                                                                         bool
	// DeadStatus and DeadSignal are how a dead pane's program ended: its
	// exit status, or the signal that killed it. tmux leaves the other
	// empty, read as 0. DeadUntold: tmux left both empty, as for a
	// program it has not reaped (a zombie).
	DeadStatus, DeadSignal int
	DeadUntold             bool
}

// JumpMark is the session option that marks a jump's session. List reports
// it and keeps the pane: the sampler decides which sessions to skip.
const JumpMark = "@matchblox-jump"

// PaneFormat is the list-panes -F format List parses. Fields are tab
// separated: today's pane format, then the pane's tty, whether it is dead,
// and its exit status and signal.
const PaneFormat = "#{pane_id}\t#{session_name}:#{window_index}.#{pane_index}\t#{window_name}\t#{pane_pid}\t#{pane_current_command}\t#{pane_current_path}\t#{socket_path}\t#{pid}\t#{" + JumpMark + "}\t#{start_time}\t#{pane_tty}\t#{pane_dead}\t#{pane_dead_status}\t#{pane_dead_signal}"

// List reads every pane on t's socket. No tmux, or a tmux that exits, is an
// empty list: the console still shows the machine. A pane tmux lists twice
// (a grouped session) stays twice, so a jump listed first cannot hide the
// pane's own session.
func (t Tmux) List() ([]Pane, error) { return t.list(false) }

// ListStrict is List for a caller that must tell "no pane" from "could not
// look": a tmux with no server, or no tmux at all, is an empty list, and any
// other failure (a timeout, a kill, a protocol mismatch, a permission
// error) is an error. Placement uses it: a pane it could not list is not a
// person's terminal.
func (t Tmux) ListStrict() ([]Pane, error) { return t.list(true) }

// list looks for tmux on PATH only when it runs tmux itself. A Run is a
// stand-in for tmux, and it may be a real exec that finds no tmux: that
// error is an empty list too.
func (t Tmux) list(strict bool) ([]Pane, error) {
	if t.Run == nil && t.look() != nil {
		return nil, nil
	}
	argv := append(t.listArgv(), "list-panes", "-a", "-F", PaneFormat)
	out, err := t.output(argv)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && (!strict || noServer(exit)) {
			return nil, nil
		}
		return nil, err
	}
	return parsePanes(out, t.Server), nil
}

// noServer tells if tmux exited because no server runs on the socket.
// A permission error on the socket is not this: ListStrict must not
// treat a denied socket as an empty machine.
func noServer(exit *exec.ExitError) bool {
	return bytes.Contains(exit.Stderr, []byte("no server running")) ||
		bytes.Contains(exit.Stderr, []byte("No such file or directory"))
}

func (t Tmux) look() error {
	look := t.LookPath
	if look == nil {
		look = exec.LookPath
	}
	_, err := look("tmux")
	return err
}

func (t Tmux) output(argv []string) (string, error) {
	if t.Run != nil {
		return t.Run(argv)
	}
	b, err := commandOutput(argv)
	return string(b), err
}

func parsePanes(out, server string) []Pane {
	var panes []Pane
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 14 {
			continue
		}
		pid, _ := strconv.Atoi(f[3])
		status, _ := strconv.Atoi(f[12])
		signal, _ := strconv.Atoi(f[13])
		panes = append(panes, Pane{
			ID: OnServer(f[0], server), Target: f[1], Window: f[2], PID: pid, Command: f[4], Path: f[5],
			Socket: f[6], ServerPID: f[7], Jump: f[8], ServerStart: f[9], TTY: f[10], Dead: f[11] == "1",
			DeadStatus: status, DeadSignal: signal, DeadUntold: f[11] == "1" && f[12] == "" && f[13] == "",
		})
	}
	return panes
}
