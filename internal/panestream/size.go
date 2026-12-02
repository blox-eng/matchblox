package panestream

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
)

// The size a phone can ask of a window.
const (
	minCols, maxCols = 20, 500
	minRows, maxRows = 5, 200
)

// restoreTime bounds a take's give-back once its own time ran out.
const restoreTime = 2 * time.Second

// onPocket ends each status format of a window the phone holds.
const onPocket = "#[default] on Pocket"

// Sizer is the size rule: while a phone shows a pane, its window takes the
// phone's size, shows that pane alone (the newest stream's), and says
// "on Pocket" on the desk; the last stream to leave gives it all back.
// Its tmux commands run one at a time per server, outside mu: a stalled
// server holds up only its own.
type Sizer struct {
	mu    sync.Mutex
	takes map[window][]take        // each take of a window, newest last
	turns map[string]chan struct{} // per server, held while its commands run
}

type window struct{ server, id string }

// take is one stream's hold on a window: its pane, through its own client.
type take struct {
	pane string
	c    *Ctl
}

func NewSizer() *Sizer {
	return &Sizer{takes: map[window][]take{}, turns: map[string]chan struct{}{}}
}

// turn waits for server's turn until ctx ends; done gives it up.
func (z *Sizer) turn(ctx context.Context, server string) (done func(), err error) {
	z.mu.Lock()
	t, ok := z.turns[server]
	if !ok {
		t = make(chan struct{}, 1)
		z.turns[server] = t
	}
	z.mu.Unlock()
	select {
	case t <- struct{}{}:
		return func() { <-t }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Holds tells if a stream holds window on server, so its mark stays.
func (z *Sizer) Holds(server, id string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return len(z.takes[window{server, id}]) > 0
}

// Take sizes pane's window to cols x rows, held to what a phone shows, and
// zooms pane in it. The first take of a window marks it with all it
// changes, unless a give that ran out of time left the desk's mark on it.
func (z *Sizer) Take(ctx context.Context, c *Ctl, pane string, cols, rows int) error {
	resize := resizeTo(cols, rows)
	done, err := z.turn(ctx, c.server)
	if err != nil {
		return err
	}
	defer done()
	got, err := c.do(ctx, false, [][]string{
		{"display-message", "-p", "-t", pane, "#{window_id}\t#{window_width}\t#{window_height}\t#{window_zoomed_flag}\t#{window_panes}\t#{window_layout}"},
		{"list-panes", "-t", pane, "-F", "#{pane_active}#{pane_id}"},
		{"show-options", "-wqv", "-t", pane, "window-size"},
		{"show-options", "-wqv", "-t", pane, "window-status-format"},
		{"show-options", "-wqv", "-t", pane, "window-status-current-format"},
		{"show-options", "-gwqv", "window-status-format"},
		{"show-options", "-gwqv", "window-status-current-format"},
		{"show-options", "-wqv", "-t", pane, mux.PocketMark},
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
	z.mu.Lock()
	held := len(z.takes[w]) > 0
	z.mu.Unlock()
	if held {
		if _, err := c.do(ctx, false, append(zoom, append(resize, id))); err != nil {
			return err
		}
		z.mu.Lock()
		z.takes[w] = append(z.takes[w], take{pane, c})
		z.mu.Unlock()
		return nil
	}
	var p mux.Pocket
	var cmds [][]string
	mark := line(got[7])
	if mark == "" {
		p = mux.Pocket{
			WindowSize: line(got[2]),
			Fmt:        line(got[3]),
			CurFmt:     line(got[4]),
			Zoomed:     f[3] == "1",
			Layout:     f[5],
			Active:     active,
		}
		p.Cols, _ = strconv.Atoi(f[1])
		p.Rows, _ = strconv.Atoi(f[2])
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		mark = string(b)
		cmds = [][]string{{"set-option", "-w", "-t", id, mux.PocketMark, mark}}
	} else if err := json.Unmarshal([]byte(mark), &p); err != nil {
		return fmt.Errorf("pocket mark of %s: %w", id, err)
	}
	fmts := [2]string{p.Fmt, p.CurFmt}
	for i, global := range [2]string{line(got[5]), line(got[6])} {
		if fmts[i] == "" {
			fmts[i] = global
		}
	}
	cmds = append(cmds, zoom...)
	cmds = append(cmds,
		[]string{"set-option", "-w", "-t", id, "window-status-format", fmts[0] + onPocket},
		[]string{"set-option", "-w", "-t", id, "window-status-current-format", fmts[1] + onPocket},
		append(resize, id))
	z.mu.Lock()
	z.takes[w] = []take{{pane, c}} // held from the mark on, so no restore undoes it
	z.mu.Unlock()
	if _, err := c.do(ctx, false, cmds); err != nil {
		z.mu.Lock()
		delete(z.takes, w)
		z.mu.Unlock()
		restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTime)
		defer cancel()
		_ = tmuxUntil(restore, c.server).RestorePocket(id, mark)
		return err
	}
	return nil
}

// Resize sizes pane's window to cols x rows, held to what a phone shows,
// while the take of pane through c is the window's newest: the window
// has the newest stream's size. It takes nothing more.
func (z *Sizer) Resize(ctx context.Context, c *Ctl, pane string, cols, rows int) error {
	done, err := z.turn(ctx, c.server)
	if err != nil {
		return err
	}
	defer done()
	if id, ok := z.newest(c, pane); ok {
		_, err := c.Run(ctx, append(resizeTo(cols, rows), id)...)
		return err
	}
	return nil
}

// newest gives the window whose newest take is pane's through c.
func (z *Sizer) newest(c *Ctl, pane string) (string, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	for w, takes := range z.takes {
		if w.server == c.server && takes[len(takes)-1] == (take{pane, c}) {
			return w.id, true
		}
	}
	return "", false
}

// resizeTo is resize-window to cols x rows held to what a phone shows,
// short of its target.
func resizeTo(cols, rows int) []string {
	cols, rows = min(max(cols, minCols), maxCols), min(max(rows, minRows), maxRows)
	return []string{"resize-window", "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows), "-t"}
}

// Give ends one take of pane. The window then shows the pane of the newest
// take left; the last gives the window back. A server that gives no turn
// before ctx ends still loses the take, and keeps the window's mark for
// the next start.
func (z *Sizer) Give(ctx context.Context, c *Ctl, pane string) error {
	done, err := z.turn(ctx, c.server)
	if err != nil {
		z.drop(c, pane)
		return err
	}
	defer done()
	w, next, ok := z.drop(c, pane)
	switch {
	case !ok:
		return nil
	case next != "":
		return zoomAgain(ctx, c.server, next)
	}
	m := tmuxUntil(ctx, c.server)
	marked, err := m.PocketWindows()
	if err != nil {
		return err
	}
	for _, x := range marked {
		if x.Window == w {
			return m.RestorePocket(w, x.Mark)
		}
	}
	return nil
}

// drop ends the take of pane through c: it gives the take's window and
// the pane of the newest take left there, "" when none is.
func (z *Sizer) drop(c *Ctl, pane string) (id, next string, ok bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	for w, takes := range z.takes {
		i := slices.Index(takes, take{pane, c})
		if w.server != c.server || i < 0 {
			continue
		}
		takes = slices.Delete(takes, i, i+1)
		if len(takes) == 0 {
			delete(z.takes, w)
			return w.id, "", true
		}
		z.takes[w] = takes
		return w.id, takes[len(takes)-1].pane, true
	}
	return "", "", false
}

// tmuxUntil runs tmux on server, each command ended at ctx's end.
func tmuxUntil(ctx context.Context, server string) mux.Tmux {
	return mux.Tmux{Server: server, Run: func(argv []string) (string, error) {
		out, err := commandUntil(ctx, argv).Output()
		return string(out), err
	}}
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
func zoomAgain(ctx context.Context, server, pane string) error {
	argv := append(mux.Command(server), "display-message", "-p", "-t", pane, "#{window_zoomed_flag}\t#{window_panes}", ";",
		"list-panes", "-t", pane, "-F", "#{pane_active}#{pane_id}")
	out, err := commandUntil(ctx, argv).Output()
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
	if out, err := commandUntil(ctx, argv[:len(argv)-1]).CombinedOutput(); err != nil {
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
