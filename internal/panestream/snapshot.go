package panestream

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
)

// snapshotWait bounds a snapshot: it is on the way a phone opens a pane, and
// a tmux that stalls must not hang it.
const snapshotWait = 2 * time.Second

const modes = "#{cursor_x},#{cursor_y},#{alternate_on},#{pane_width},#{pane_height}," +
	"#{cursor_flag},#{keypad_cursor_flag},#{keypad_flag},#{scroll_region_upper},#{scroll_region_lower}," +
	"#{mouse_standard_flag},#{mouse_button_flag},#{mouse_any_flag},#{mouse_sgr_flag}"

// Snapshot gives pane's screen, its modes and at most proto.SnapshotLines of
// its history, read on one command line so the cursor matches the text.
// Output read before the capture's end is in it, so it never comes on c's
// Output; what follows does. The service sets Seq.
func Snapshot(ctx context.Context, c *Ctl, pane string) (proto.PaneSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotWait)
	defer cancel()
	var s proto.PaneSnapshot
	replies, err := c.runCut(ctx,
		[]string{"display-message", "-p", "-t", pane, modes},
		[]string{"capture-pane", "-p", "-e", "-t", pane, "-S", "-" + strconv.Itoa(proto.SnapshotLines)})
	if err != nil {
		return s, err
	}
	n, err := ints(strings.TrimSpace(replies[0]), 14)
	if err != nil {
		return s, fmt.Errorf("tmux pane modes %q: %w", replies[0], err)
	}
	s.CursorX, s.CursorY, s.Alt, s.Cols, s.Rows = n[0], n[1], n[2] == 1, n[3], n[4]
	s.CursorOn, s.KeypadCursor, s.Keypad = n[5] == 1, n[6] == 1, n[7] == 1
	s.ScrollUpper, s.ScrollLower = n[8], n[9]
	s.MouseStandard, s.MouseButton, s.MouseAny, s.MouseSGR = n[10] == 1, n[11] == 1, n[12] == 1, n[13] == 1
	s.Text = replies[1]
	return s, nil
}

func ints(s string, want int) ([]int, error) {
	fields := strings.Split(s, ",")
	if len(fields) != want {
		return nil, fmt.Errorf("%d fields, want %d", len(fields), want)
	}
	n := make([]int, want)
	for i, f := range fields {
		v, err := strconv.Atoi(f)
		if err != nil {
			return nil, err
		}
		n[i] = v
	}
	return n, nil
}
