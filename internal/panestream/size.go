package panestream

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/blox-eng/matchblox/internal/mux"
)

// The size a phone can ask of a window.
const (
	minCols, maxCols = 20, 500
	minRows, maxRows = 5, 200
)

// onPocket ends each status format of a window the phone holds.
const onPocket = "#[default] on Pocket"

// Sizer is the size rule: while a phone shows a pane, its window takes the
// phone's size, shows that pane alone (the newest stream's), and says
// "on Pocket" on the desk; the last stream to leave gives it all back.
type Sizer struct {
	mu    sync.Mutex
	takes map[window][]string // the pane of each take of a window, newest last
}

type window struct{ server, id string }

func NewSizer() *Sizer {
	return &Sizer{takes: map[window][]string{}}
}

// Holds tells if a stream holds window on server, so its mark stays.
func (z *Sizer) Holds(server, id string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return len(z.takes[window{server, id}]) > 0
}

// Take sizes pane's window to cols x rows, held to what a phone shows, and
// zooms pane in it. The first take of a window marks it with all it
// changes.
func (z *Sizer) Take(ctx context.Context, c *Ctl, pane string, cols, rows int) error {
	cols, rows = min(max(cols, minCols), maxCols), min(max(rows, minRows), maxRows)
	resize := []string{"resize-window", "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows), "-t"}
	z.mu.Lock()
	defer z.mu.Unlock()
	got, err := c.do(ctx, false, [][]string{
		{"display-message", "-p", "-t", pane, "#{window_id}\t#{window_width}\t#{window_height}\t#{window_zoomed_flag}\t#{window_panes}\t#{window_layout}"},
		{"list-panes", "-t", pane, "-F", "#{pane_active}#{pane_id}"},
		{"show-options", "-wqv", "-t", pane, "window-size"},
		{"show-options", "-wqv", "-t", pane, "window-status-format"},
		{"show-options", "-wqv", "-t", pane, "window-status-current-format"},
		{"show-options", "-gwqv", "window-status-format"},
		{"show-options", "-gwqv", "window-status-current-format"},
	})
	if err != nil {
		return err
	}
	f := strings.Split(strings.TrimSuffix(got[0], "\n"), "\t")
	if len(f) != 6 {
		return fmt.Errorf("tmux window of %s: %q", pane, got[0])
	}
	id, w := f[0], window{c.server, f[0]}
	active := activeOf(got[1])
	zoom := zoomOn(pane, f[3] == "1", active, f[4])
	if len(z.takes[w]) > 0 {
		if _, err := c.do(ctx, false, append(zoom, append(resize, id))); err != nil {
			return err
		}
		z.takes[w] = append(z.takes[w], pane)
		return nil
	}
	p := mux.Pocket{
		WindowSize: line(got[2]),
		Fmt:        line(got[3]),
		CurFmt:     line(got[4]),
		Zoomed:     f[3] == "1",
		Layout:     f[5],
		Active:     active,
	}
	p.Cols, _ = strconv.Atoi(f[1])
	p.Rows, _ = strconv.Atoi(f[2])
	mark, err := json.Marshal(p)
	if err != nil {
		return err
	}
	fmts := [2]string{p.Fmt, p.CurFmt}
	for i, global := range [2]string{line(got[5]), line(got[6])} {
		if fmts[i] == "" {
			fmts[i] = global
		}
	}
	cmds := append([][]string{{"set-option", "-w", "-t", id, mux.PocketMark, string(mark)}}, zoom...)
	cmds = append(cmds,
		[]string{"set-option", "-w", "-t", id, "window-status-format", fmts[0] + onPocket},
		[]string{"set-option", "-w", "-t", id, "window-status-current-format", fmts[1] + onPocket},
		append(resize, id))
	if _, err := c.do(ctx, false, cmds); err != nil {
		_ = mux.Tmux{Server: c.server}.RestorePocket(id, string(mark))
		return err
	}
	z.takes[w] = []string{pane}
	return nil
}

// Give ends one take of pane. The window then shows the pane of the newest
// take left; the last gives the window back.
func (z *Sizer) Give(c *Ctl, pane string) error {
	z.mu.Lock()
	defer z.mu.Unlock()
	for w, panes := range z.takes {
		i := slices.Index(panes, pane)
		if w.server != c.server || i < 0 {
			continue
		}
		panes = slices.Delete(panes, i, i+1)
		if len(panes) > 0 {
			z.takes[w] = panes
			return zoomAgain(c.server, panes[len(panes)-1])
		}
		delete(z.takes, w)
		m := mux.Tmux{Server: c.server}
		marked, err := m.PocketWindows()
		if err != nil {
			return err
		}
		for _, x := range marked {
			if x.Window == w.id {
				return m.RestorePocket(w.id, x.Mark)
			}
		}
		return nil
	}
	return nil
}

// zoomOn are the commands that show pane alone in its window of panes
// panes. tmux's resize-pane -Z toggles, so a window zoomed on another
// pane unzooms first.
func zoomOn(pane string, zoomed bool, active, panes string) [][]string {
	switch {
	case panes == "1" || zoomed && active == pane:
		return nil
	case zoomed:
		return [][]string{{"resize-pane", "-Z", "-t", active}, {"resize-pane", "-Z", "-t", pane}}
	default:
		return [][]string{{"resize-pane", "-Z", "-t", pane}}
	}
}

// zoomAgain shows pane alone in its window again, through tmux itself: the
// stream that held the window last may have ended its control client.
func zoomAgain(server, pane string) error {
	argv := append(mux.Command(server), "display-message", "-p", "-t", pane, "#{window_zoomed_flag}\t#{window_panes}", ";",
		"list-panes", "-t", pane, "-F", "#{pane_active}#{pane_id}")
	out, err := exec.Command(argv[0], argv[1:]...).Output() //nolint:gosec // argv built here, never a shell string
	if err != nil {
		return fmt.Errorf("tmux window of %s: %w", pane, err)
	}
	head, rest, _ := strings.Cut(string(out), "\n")
	zoomed, panes, _ := strings.Cut(head, "\t")
	argv = mux.Command(server)
	for _, cmd := range zoomOn(pane, zoomed == "1", activeOf(rest), panes) {
		argv = append(append(argv, cmd...), ";")
	}
	if len(argv) == len(mux.Command(server)) {
		return nil
	}
	if out, err := exec.Command(argv[0], argv[1:len(argv)-1]...).CombinedOutput(); err != nil { //nolint:gosec // argv built here, never a shell string
		return fmt.Errorf("tmux resize-pane -Z -t %s: %w: %s", pane, err, out)
	}
	return nil
}

// activeOf is the active pane of list-panes' "#{pane_active}#{pane_id}".
func activeOf(lines string) string {
	for l := range strings.Lines(lines) {
		if active, ok := strings.CutPrefix(strings.TrimSuffix(l, "\n"), "1"); ok {
			return active
		}
	}
	return ""
}

// line is a one-line reply without its line end.
func line(reply string) string { return strings.TrimSuffix(reply, "\n") }
