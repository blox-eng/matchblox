package panestream

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// TestSnapshotHoldsAtMost2000LinesOfHistory: a snapshot leaves the
// computer, so a secret printed long ago in a pane stays behind.
func TestSnapshotHoldsAtMost2000LinesOfHistory(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "hold", "cat")
	tmux("set-option", "-g", "history-limit", "10000")
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "printf 'TOKEN=first-line-secret\\n'; seq 2 5000; sleep 60")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	waitUntil(t, "seq's end", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "5000") })

	snap, err := Snapshot(t.Context(), open(t, server, pane), pane)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snap.Text, "TOKEN=") {
		t.Error("the snapshot holds the first line, past 2000 lines of history")
	}
	if !strings.Contains(snap.Text, "5000\n") {
		t.Errorf("the snapshot lacks the last line: %q", tail(snap.Text))
	}
	if n := strings.Count(snap.Text, "\n"); n > proto.SnapshotLines+snap.Rows {
		t.Errorf("the snapshot has %d lines, want at most %d", n, proto.SnapshotLines+snap.Rows)
	}
}

func TestSnapshotThenOutputIsInOrder(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	c := open(t, server, pane)

	snap, err := Snapshot(t.Context(), c, pane)
	if err != nil {
		t.Fatal(err)
	}
	tmux("send-keys", "-t", pane, "-l", "after")
	if got := collect(c, 2*time.Second, func(s string) bool { return strings.Contains(s, "after") }); !strings.Contains(got, "after") {
		t.Fatalf("no output after the snapshot: %q", got)
	}
	if strings.Contains(snap.Text, "after") {
		t.Error("the snapshot holds output printed after it")
	}
}

// TestSnapshotCutsAtTheCaptureEnd: output read before the capture's end is
// in the capture; sent on as well, the phone would draw it twice.
func TestSnapshotCutsAtTheCaptureEnd(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	c := open(t, server, pane)
	tmux("send-keys", "-t", pane, "-l", "early")
	waitUntil(t, "early on the screen", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "early") })

	snap, err := Snapshot(t.Context(), c, pane)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.Text, "early") {
		t.Fatalf("the snapshot lacks early: %q", snap.Text)
	}
	tmux("send-keys", "-t", pane, "-l", "late")
	got := collect(c, 2*time.Second, func(s string) bool { return strings.Contains(s, "late") })
	if strings.Contains(got, "early") {
		t.Errorf("output already in the snapshot came on: %q", got)
	}
	if !strings.Contains(got, "late") {
		t.Errorf("no output after the snapshot: %q", got)
	}
}

// TestSnapshotCarriesTheModes: the phone's terminal starts in the modes
// the pane is in, so keys and the cursor act as on the desk.
func TestSnapshotCarriesTheModes(t *testing.T) {
	cases := []struct {
		name, seq string
		ok        func(proto.PaneSnapshot) bool
	}{
		{"cursor hidden", `\033[?25l`, func(s proto.PaneSnapshot) bool { return !s.CursorOn }},
		{"keypad cursor", `\033[?1h`, func(s proto.PaneSnapshot) bool { return s.KeypadCursor }},
		{"keypad", `\033=`, func(s proto.PaneSnapshot) bool { return s.Keypad }},
		{"scroll region", `\033[3;10r`, func(s proto.PaneSnapshot) bool { return s.ScrollUpper == 2 && s.ScrollLower == 9 }},
		{"alternate screen", `\033[?1049h`, func(s proto.PaneSnapshot) bool { return s.Alt }},
	}
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pane := tmux("new-window", "-P", "-F", "#{pane_id}", "-t", "work", "printf '"+tc.seq+"ready'; sleep 60")
			waitUntil(t, "ready", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "ready") })
			snap, err := Snapshot(t.Context(), open(t, server, pane), pane)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.ok(snap) {
				t.Errorf("%+v", snap)
			}
		})
	}
}

func TestASnapshotOf2000StyledLinesIsUnder1MiB(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "hold", "cat")
	tmux("set-option", "-g", "history-limit", "10000")
	tmux("new-session", "-d", "-s", "work", "-x", "120", "-y", "40",
		`i=0; while [ $i -lt 2100 ]; do printf '\033[3%dm%04d \033[1;4%dmagent output, styled\033[0m %s\n' $((i%8)) $i $(((i+3)%8)) "the quick brown fox jumps over the lazy dog"; i=$((i+1)); done; echo done; sleep 60`)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	for end := time.Now().Add(10 * time.Second); !strings.Contains(tmux("capture-pane", "-p", "-t", pane), "done"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the lines were not printed within 10 s")
		}
	}

	c := open(t, server, pane)
	start := time.Now()
	snap, err := Snapshot(t.Context(), c, pane)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := proto.Encode(&b, proto.KindOpened, "", proto.PaneOpened{Stream: "s1", Snapshot: &snap}); err != nil {
		t.Fatal(err)
	}
	t.Logf("opened: %d bytes, %d lines, %v", b.Len(), strings.Count(snap.Text, "\n"), time.Since(start))
	if b.Len() >= 1<<20 {
		t.Errorf("opened is %d bytes, want under 1 MiB", b.Len())
	}
}

func TestSnapshotCarriesTheCursor(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "sh -c 'printf ab; sleep 60'")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	waitUntil(t, "ab", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "ab") })

	snap, err := Snapshot(t.Context(), open(t, server, pane), pane)
	if err != nil {
		t.Fatal(err)
	}
	if snap.CursorX != 2 || snap.CursorY != 0 || snap.Cols != 80 || snap.Rows != 24 {
		t.Errorf("cursor %d,%d in %dx%d; want 2,0 in 80x24", snap.CursorX, snap.CursorY, snap.Cols, snap.Rows)
	}
}

func tail(s string) string {
	if len(s) > 200 {
		return s[len(s)-200:]
	}
	return s
}

// TestSnapshotCursorMatchesItsText: a pane that writes nonstop moves its
// cursor between two commands, so the phone would draw the cursor on a
// line it no longer is on. The cursor ends its line, or a read that stops
// between the pty's \r and \n leaves it at column 0 of a whole line.
func TestSnapshotCursorMatchesItsText(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24",
		`awk 'BEGIN { for (i = 0; ; i++) { printf "\n%d:", i; for (j = 0; j < i % 60; j++) printf "x"; fflush() } }'`)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	waitUntil(t, "a full screen", func() bool { return strings.Count(tmux("capture-pane", "-p", "-t", pane), ":") >= 23 })
	c := open(t, server, pane)

	for run := range 20 {
		snap, err := Snapshot(t.Context(), c, pane)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(snap.Text, "\n"), "\n")
		if len(lines) < snap.Rows {
			t.Fatalf("run %d: %d lines, under the screen's %d", run, len(lines), snap.Rows)
		}
		row := lines[len(lines)-snap.Rows+snap.CursorY]
		if len(row) != snap.CursorX && (snap.CursorX != 0 || !whole(row)) {
			t.Fatalf("run %d: the cursor is at column %d of row %d, which holds %q", run, snap.CursorX, snap.CursorY, row)
		}
	}
}

// whole tells that row is a full line "i:" and i%60 x's of the writer above.
func whole(row string) bool {
	n, xs, ok := strings.Cut(row, ":")
	i, err := strconv.Atoi(n)
	return ok && err == nil && xs == strings.Repeat("x", i%60)
}

// TestSnapshotCarriesTheMouseModes: a full-screen agent such as Claude Code
// takes the mouse and has no scrollback; the phone scrolls it with wheel
// events only when the snapshot says the agent reads the mouse.
func TestSnapshotCarriesTheMouseModes(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := tmuxOn(t, server)
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", `printf '\033[?1049h\033[?1003h\033[?1006hfull'; sleep 60`)
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	waitUntil(t, "the agent's screen", func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", pane), "full") })

	snap, err := Snapshot(t.Context(), open(t, server, pane), pane)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Alt || !snap.MouseAny || !snap.MouseSGR || snap.MouseStandard || snap.MouseButton {
		t.Fatalf("alt %v, mouse standard %v button %v any %v sgr %v; want alt, any and sgr", snap.Alt, snap.MouseStandard, snap.MouseButton, snap.MouseAny, snap.MouseSGR)
	}

	tmux("new-session", "-d", "-s", "plain", "-x", "80", "-y", "24", "cat")
	plain := tmux("display-message", "-p", "-t", "plain", "#{pane_id}")
	snap, err = Snapshot(t.Context(), open(t, server, plain), plain)
	if err != nil {
		t.Fatal(err)
	}
	if snap.MouseStandard || snap.MouseButton || snap.MouseAny || snap.MouseSGR {
		t.Fatalf("a pane that reads no mouse says it does: %+v", snap)
	}
}
