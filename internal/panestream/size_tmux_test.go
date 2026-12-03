package panestream

import (
	"context"
	"io"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// TestTakeClampsTheSize: the phone names the size, so a size past any
// screen or under one line is held to what a phone shows.
func TestTakeClampsTheSize(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	c := open(t, server, pane)
	if err := NewSizer().Take(t.Context(), c, pane, 100000, 0); err != nil {
		t.Fatal(err)
	}
	if got := tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}"); got != "500x5" {
		t.Fatalf("the window is %s, want 500x5", got)
	}
}

// desk is a session "work" on its own server with a desk client of 200x50,
// a stream's control client, and tmux on that server.
func desk(t *testing.T) (server string, tmux func(...string) string) {
	t.Helper()
	server = tmuxtest.Server(t)
	tmux = tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	in := tmuxtest.Control(t, server, "work")
	if _, err := io.WriteString(in, "refresh-client -C 200x50\n"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "desk size", func() bool {
		return tmux("display-message", "-p", "-t", "work", "#{window_width}x#{window_height}") == "200x50"
	})
	return server, tmux
}

func TestTakeAndGive(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	tmux("set-option", "-w", "-t", "work", "window-status-format", "#I:#W")
	global := tmux("show-options", "-gwqv", "window-status-current-format")
	c := open(t, server, pane)
	z := NewSizer()
	if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
		t.Fatal(err)
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	local := func(name string) string { return tmux("show-options", "-wqv", "-t", "work", name) }
	if got := size(); got != "40x20" {
		t.Errorf("the window is %s, want 40x20", got)
	}
	if got := local("window-status-format"); got != "#I:#W#[default] on Pocket" {
		t.Errorf("window-status-format %q", got)
	}
	if got := local("window-status-current-format"); got != global+"#[default] on Pocket" {
		t.Errorf("window-status-current-format %q, want the global %q on Pocket", got, global)
	}
	if local(mux.PocketMark) == "" {
		t.Error("no mark")
	}

	if err := z.Give(t.Context(), c, pane); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the desk size", func() bool { return size() == "200x50" })
	if got := local("window-status-format"); got != "#I:#W" {
		t.Errorf("window-status-format %q, want #I:#W again", got)
	}
	if got := local("window-status-current-format"); got != "" {
		t.Errorf("window-status-current-format %q, want unset again", got)
	}
	if got := local("window-size"); got != "" {
		t.Errorf("window-size %q, want unset again", got)
	}
	if got := local(mux.PocketMark); got != "" {
		t.Errorf("mark %q left", got)
	}
}

func TestTwoStreamsGiveOnTheLast(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	a, b := open(t, server, pane), open(t, server, pane)
	z := NewSizer()
	for _, c := range []*Ctl{a, b} {
		if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
			t.Fatal(err)
		}
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	if err := z.Give(t.Context(), a, pane); err != nil {
		t.Fatal(err)
	}
	if got := size(); got != "40x20" {
		t.Fatalf("after the first give the window is %s, want 40x20", got)
	}
	if err := z.Give(t.Context(), b, pane); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the desk size", func() bool { return size() == "200x50" })
}

// split gives the desk a console beside the agent, an uneven split, with
// the console's pane active, as a builder has it.
func split(t *testing.T, tmux func(...string) string) (agent, console string) {
	t.Helper()
	agent = tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	console = tmux("split-window", "-h", "-P", "-F", "#{pane_id}", "-t", agent, "cat")
	tmux("split-window", "-v", "-t", console, "cat")
	tmux("resize-pane", "-t", agent, "-x", "37")
	tmux("select-pane", "-t", console)
	return agent, console
}

// TestTakeZoomsASplitWindow: the phone shows the agent's pane alone; the
// desk gets its window back as it was (the owner, D2).
func TestTakeZoomsASplitWindow(t *testing.T) {
	server, tmux := desk(t)
	agent, console := split(t, tmux)
	state := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{window_layout}")
	}
	before := state()
	c := open(t, server, agent)
	z := NewSizer()
	if err := z.Take(t.Context(), c, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	if got := tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id}"); got != "1 "+agent {
		t.Fatalf("zoomed and active %q, want the agent's pane %s zoomed", got, agent)
	}
	if err := z.Give(t.Context(), c, agent); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Fatalf("after give %q, want %q (the console %s active)", got, before, console)
	}
}

// TestLayoutRoundTripShrunkWhileZoomed: tmux refits an uneven split by
// its own sums on the way back; the kept layout puts it back.
func TestLayoutRoundTripShrunkWhileZoomed(t *testing.T) {
	server, tmux := desk(t)
	agent, _ := split(t, tmux)
	layout := func() string { return tmux("display-message", "-p", "-t", "work", "#{window_layout}") }
	before := layout()
	c := open(t, server, agent)
	z := NewSizer()
	if err := z.Take(t.Context(), c, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	if err := z.Give(t.Context(), c, agent); err != nil {
		t.Fatal(err)
	}
	if got := layout(); got != before {
		t.Fatalf("layout %q, want %q", got, before)
	}
}

// TestAZoomedWindowStaysZoomed: select-layout unzooms a window, so one
// the desk had zoomed comes back zoomed, on its own active pane.
func TestAZoomedWindowStaysZoomed(t *testing.T) {
	server, tmux := desk(t)
	agent, console := split(t, tmux)
	tmux("resize-pane", "-Z", "-t", console)
	state := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{window_layout}")
	}
	before := state()
	c := open(t, server, agent)
	z := NewSizer()
	if err := z.Take(t.Context(), c, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	if err := z.Give(t.Context(), c, agent); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Fatalf("after give %q, want %q", got, before)
	}
}

// TestTheNewestTakeIsZoomed: two streams on two panes of one window; the
// pane of the newest shows alone, at the phone's size, and the window
// goes back to the older one's pane, then to the desk.
func TestTheNewestTakeIsZoomed(t *testing.T) {
	server, tmux := desk(t)
	agent, console := split(t, tmux)
	state := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{window_layout}")
	}
	shows := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{pane_width}x#{pane_height}")
	}
	before := state()
	a, b := open(t, server, agent), open(t, server, console)
	z := NewSizer()
	if err := z.Take(t.Context(), a, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	if err := z.Take(t.Context(), b, console, 40, 20); err != nil {
		t.Fatal(err)
	}
	if got := shows(); got != "1 "+console+" 40x20" {
		t.Fatalf("after the second take %q, want the console %s zoomed at 40x20", got, console)
	}
	if err := z.Give(t.Context(), b, console); err != nil {
		t.Fatal(err)
	}
	if got := shows(); got != "1 "+agent+" 40x20" {
		t.Fatalf("after its give %q, want the agent %s zoomed at 40x20 again", got, agent)
	}
	if err := z.Give(t.Context(), a, agent); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Fatalf("after the last give %q, want %q", got, before)
	}
}

// TestTakeZoomsOverTheDesksZoom: a window the desk zoomed on another pane
// shows the streamed pane; the desk's zoom comes back on its own pane.
func TestTakeZoomsOverTheDesksZoom(t *testing.T) {
	server, tmux := desk(t)
	agent, console := split(t, tmux)
	tmux("resize-pane", "-Z", "-t", console)
	state := func() string {
		return tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{window_layout}")
	}
	before := state()
	c := open(t, server, agent)
	z := NewSizer()
	if err := z.Take(t.Context(), c, agent, 40, 20); err != nil {
		t.Fatal(err)
	}
	if got := tmux("display-message", "-p", "-t", "work", "#{window_zoomed_flag} #{pane_id} #{pane_width}x#{pane_height}"); got != "1 "+agent+" 40x20" {
		t.Fatalf("after the take %q, want the agent %s zoomed at 40x20", got, agent)
	}
	if err := z.Give(t.Context(), c, agent); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Fatalf("after give %q, want %q", got, before)
	}
}

// TestResizeThenOneGiveGivesItBack: the phone's new size is no new take,
// so the one Give of its stream still gives the window back.
func TestResizeThenOneGiveGivesItBack(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	c := open(t, server, pane)
	z := NewSizer()
	if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
		t.Fatal(err)
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	for _, s := range [][2]int{{50, 30}, {60, 1000}} {
		if err := z.Resize(t.Context(), c, pane, s[0], s[1]); err != nil {
			t.Fatal(err)
		}
	}
	if got := size(); got != "60x200" {
		t.Errorf("after the resizes the window is %s, want 60x200", got)
	}

	if err := z.Give(t.Context(), c, pane); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the desk size", func() bool { return size() == "200x50" })
	if got := tmux("show-options", "-wqv", "-t", "work", mux.PocketMark); got != "" {
		t.Errorf("the mark stays after the one Give: %q", got)
	}
}

// TestResizeOfAnOlderTakeDoesNothing: two streams show one pane; only the
// newest take's size is the window's, so a late size of the older stream
// moves nothing.
func TestResizeOfAnOlderTakeDoesNothing(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	older, newer := open(t, server, pane), open(t, server, pane)
	z := NewSizer()
	for _, c := range []*Ctl{older, newer} {
		if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
			t.Fatal(err)
		}
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	if err := z.Resize(t.Context(), older, pane, 50, 30); err != nil {
		t.Fatal(err)
	}
	if got := size(); got != "40x20" {
		t.Errorf("the older take's size moved the window to %s", got)
	}
	if err := z.Resize(t.Context(), newer, pane, 60, 30); err != nil {
		t.Fatal(err)
	}
	if got := size(); got != "60x30" {
		t.Errorf("the newest take's size: the window is %s, want 60x30", got)
	}
}

// TestATakeAfterAFailedGiveKeepsTheDesksMark: a give on a stalled server
// loses its take but leaves the window marked; a take of that window
// before the next start keeps the desk's mark, so the next give gives the
// desk its window back.
func TestATakeAfterAFailedGiveKeepsTheDesksMark(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	tmux("set-option", "-w", "-t", "work", "window-status-format", "#I:#W")
	c := open(t, server, pane)
	z := NewSizer()
	if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(tmux("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	resume := func() { _ = syscall.Kill(pid, syscall.SIGCONT) }
	t.Cleanup(resume)
	stalled, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := z.Give(stalled, c, pane); err == nil {
		t.Fatal("a give on a stalled server gave the window back")
	}
	resume()

	if err := z.Take(t.Context(), c, pane, 40, 20); err != nil {
		t.Fatal(err)
	}
	if err := z.Give(t.Context(), c, pane); err != nil {
		t.Fatal(err)
	}
	size := func() string { return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") }
	local := func(name string) string { return tmux("show-options", "-wqv", "-t", "work", name) }
	waitUntil(t, "the desk size", func() bool { return size() == "200x50" })
	if got := local("window-size"); got != "" {
		t.Errorf("window-size %q, want unset again", got)
	}
	if got := local("window-status-format"); got != "#I:#W" {
		t.Errorf("window-status-format %q, want #I:#W again", got)
	}
	if got := local("window-status-current-format"); got != "" {
		t.Errorf("window-status-current-format %q, want unset again", got)
	}
	if got := local(mux.PocketMark); got != "" {
		t.Errorf("mark %q left", got)
	}
}

// elsewhere is a Ctl's command writer that sends its writes past the
// first to another client: tmux runs them, and the Ctl never gets their
// replies.
type elsewhere struct {
	io.Writer
	other  io.Writer
	writes int
}

func (e *elsewhere) Write(b []byte) (int, error) {
	if e.writes++; e.writes > 1 {
		return e.other.Write(b)
	}
	return e.Writer.Write(b)
}

// TestATakeThatRunsOutOfTimeGivesTheWindowBack: tmux marks and sizes the
// window but its replies do not come before ctx ends; the take still gives
// the window back.
func TestATakeThatRunsOutOfTimeGivesTheWindowBack(t *testing.T) {
	server, tmux := desk(t)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	c := open(t, server, pane)
	c.in = &elsewhere{Writer: c.in, other: tmuxtest.Control(t, server, "work", "-f", "ignore-size")}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := NewSizer().Take(ctx, c, pane, 40, 20); err == nil {
		t.Fatal("a take with no replies did not fail")
	}
	waitUntil(t, "the desk size", func() bool {
		return tmux("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}") == "200x50"
	})
	if got := tmux("show-options", "-wqv", "-t", "work", mux.PocketMark); got != "" {
		t.Errorf("mark %q left", got)
	}
}
