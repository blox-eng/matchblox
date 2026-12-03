package service

import (
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/mux/muxtest"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
)

// fakeWindows is a tmux that lists the windows of listed with their sized
// mark, none with a pocket mark, and notes each argv it is asked to run.
type fakeWindows struct {
	mu     sync.Mutex
	ran    [][]string
	listed string // what list-windows prints
}

func newFakeWindows() *fakeWindows { return &fakeWindows{} }

func (f *fakeWindows) tmux(argv []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, slices.Clone(argv))
	if slices.Contains(argv, "#{window_id}\t#{"+mux.SizedMark+"}") {
		return f.listed, nil
	}
	return "", nil
}

// steps are the argv the fake ran since the last call.
func (f *fakeWindows) steps() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.ran
	f.ran = nil
	return out
}

// until waits for ok, at most waitLimit.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s in %v", what, waitLimit)
		}
	}
}

// A service that starts puts back each window a service before it left
// sized: on the builder's server and on matchblox's own.
func TestStartPutsBackWindowsLeftSized(t *testing.T) {
	s := newTest(t, time.Hour)
	s.StokerServer = "matchblox-test"
	f := newFakeWindows()
	f.listed = "@1\t- 120x40\n@2\t\n@3\tlatest 80x24\n"
	s.TmuxOut = f.tmux
	s.restoreSized()
	list := func(tmux ...string) []string {
		return append(tmux, "list-windows", "-a", "-F", "#{window_id}\t#{@matchblox-sized}")
	}
	restore := func(window, prev string, tmux ...string) []string {
		return append(tmux, "set-option", "-w", "-t", window, "window-size", prev, ";", "set-option", "-w", "-u", "-t", window, "@matchblox-sized")
	}
	unset := func(window string, tmux ...string) []string {
		return append(tmux, "set-option", "-w", "-u", "-t", window, "window-size", ";", "set-option", "-w", "-u", "-t", window, "@matchblox-sized")
	}
	pockets := func(tmux ...string) []string {
		return append(tmux, "list-windows", "-a", "-F", "#{window_id}\t#{@matchblox-pocket}")
	}
	on := []string{"tmux", "-L", "matchblox-test"}
	want := [][]string{
		list("tmux"), unset("@1", "tmux"), restore("@3", "latest", "tmux"),
		list(on...), unset("@1", on...), restore("@3", "latest", on...),
		pockets("tmux"), pockets(on...),
	}
	if got := f.steps(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("ran %q\nwant %q", got, want)
	}
}

// With a multiplexer set, a start puts back the windows it lists.
func TestStartPutsBackWindowsOfTheMux(t *testing.T) {
	s := newTest(t, time.Hour)
	f := &muxtest.Fake{Sized: []mux.SizedWindow{{Window: "@1", Mark: "- 120x40"}, {Window: "@3", Mark: "latest 80x24"}}}
	s.Mux = f
	s.restoreSized()
	want := []mux.SizedWindow{{Window: "@1", Mark: "- 120x40"}, {Window: "@3", Mark: "latest 80x24"}}
	if got := f.Restored(); !slices.Equal(got, want) {
		t.Fatalf("restored %v, want %v", got, want)
	}
}

// A server that is not there has nothing sized: a start restores nothing.
func TestStartRestoresNothingWithNoServer(t *testing.T) {
	s := newTest(t, time.Hour)
	f := &muxtest.Fake{}
	s.Mux = f
	s.restoreSized()
	if got := f.Restored(); len(got) != 0 {
		t.Fatalf("restored %v with no server", got)
	}
}

// TestAWatchNeverSizesTheAgentsWindow runs a console's watch on a tmux
// server of the test's own: the agent's window keeps its size and sets no
// window-size, so the agent never redraws for the view (#351). The screen
// says if the agent draws on the alternate screen. A start puts back a
// window an older service left sized.
func TestAWatchNeverSizesTheAgentsWindow(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", "/dev/null"}, args...)...).CombinedOutput() //nolint:gosec // the test's own server
		if err != nil {
			t.Fatalf("tmux %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "text", "-x", "120", "-y", "40", "printf 'a text agent'; sleep 300")
	tmux("new-session", "-d", "-s", "full", "-x", "120", "-y", "40", `printf '\033[?1049ha full-screen agent'; sleep 300`)
	text := sample.OnServer(tmux("display-message", "-p", "-t", "text", "#{pane_id}"), server)
	full := sample.OnServer(tmux("display-message", "-p", "-t", "full", "#{pane_id}"), server)
	s, _, ctx := watchTest(t, map[string]string{text: "", full: ""})
	s.Capture, s.ScreenOf = sample.CapturePanesStyled, sample.CaptureScreen
	r := read(connectAs(t, ctx, s, proto.ClientConsole))
	r.actWith(t, "w", proto.Act{RecID: proto.WatchPrefix + text})
	r.screenThat(t, func(sc proto.Screen) bool {
		return sc.Pane == text && strings.Contains(sc.Text, "a text agent") && !sc.Alt
	})
	r.actWith(t, "w2", proto.Act{RecID: proto.WatchPrefix + full})
	r.screenThat(t, func(sc proto.Screen) bool {
		return sc.Pane == full && strings.Contains(sc.Text, "a full-screen agent") && sc.Alt
	})
	time.Sleep(1500 * time.Millisecond) // past any dwell an older console waited
	for _, name := range []string{"text", "full"} {
		if got := tmux("display-message", "-p", "-t", name, "#{window_width}x#{window_height}"); got != "120x40" {
			t.Errorf("%s's window is %s, want 120x40 as the agent had it", name, got)
		}
		if got := tmux("show-options", "-w", "-v", "-t", name, "window-size"); got != "" {
			t.Errorf("%s's window-size is %q, want none of its own", name, got)
		}
	}

	tmux("set-option", "-w", "-t", "text", "window-size", "manual", ";", "set-option", "-w", "-t", "text", mux.SizedMark, "latest 120x40")
	again := newTest(t, time.Hour)
	again.StokerServer = server
	again.restoreSized()
	if got := tmux("show-options", "-w", "-v", "-t", "text", "window-size"); got != "latest" {
		t.Fatalf("window-size %q after a start, want latest", got)
	}
	if got := tmux("display-message", "-p", "-t", "text", "#{"+mux.SizedMark+"}"); got != "" {
		t.Fatalf("mark %q left after a start", got)
	}
}

// TestRestoreCoversEveryServer: a phone can hold a window on any server an
// agent runs on, so a start gives back the windows of each server its
// first sample names, not only the builder's and the stoker's.
func TestRestoreCoversEveryServer(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", "/dev/null"}, args...)...).CombinedOutput() //nolint:gosec // the test's own server
		if err != nil {
			t.Fatalf("tmux %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	layout := tmux("display-message", "-p", "-t", "work", "#{window_layout}")
	tmux("resize-window", "-t", "work", "-x", "40", "-y", "20")
	tmux("set-option", "-w", "-t", "work", mux.PocketMark, `{"window_size":"","cols":80,"rows":24,"layout":"`+layout+`","active":"`+pane+`"}`)

	s := newTest(t, time.Hour)
	s.sample = func() sample.Snapshot {
		return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{{Agent: "claude", PID: 41, Pane: sample.OnServer(pane, server), Name: "api", Status: "idle"}}}
	}
	run(t, s)
	until(t, "the mark gone", func() bool { return tmux("show-options", "-wqv", "-t", "work", mux.PocketMark) == "" })
	if got := tmux("show-options", "-wqv", "-t", "work", "window-size"); got != "" {
		t.Errorf("window-size %q, want unset again", got)
	}
}

// TestRestoreLeavesAHeldWindow: a phone can take a window between the
// service's start and its first sample; the restore then leaves it held.
func TestRestoreLeavesAHeldWindow(t *testing.T) {
	server := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", "/dev/null"}, args...)...).CombinedOutput() //nolint:gosec // the test's own server
		if err != nil {
			t.Fatalf("tmux %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "cat")
	pane := tmux("display-message", "-p", "-t", "work", "#{pane_id}")
	s := newTest(t, time.Hour)
	c, err := panestream.Open(t.Context(), server, pane)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if err := s.sizer.Take(t.Context(), c, pane, 40, 20); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.sampled = []sample.Session{{Agent: "claude", PID: 41, Pane: sample.OnServer(pane, server), Name: "api"}}
	s.mu.Unlock()
	s.restorePockets()
	if tmux("show-options", "-wqv", "-t", "work", mux.PocketMark) == "" {
		t.Error("the restore dropped the mark of a held window")
	}
	if got := tmux("display-message", "-p", "-t", "work", "#{window_width}x#{window_height}"); got != "40x20" {
		t.Errorf("the held window is %s, want 40x20", got)
	}
}
