package app

import (
	"encoding/json"
	"fmt"
	"image/color"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// reviewTmux is the console's tmux for the review tests. It keeps the
// window options the review writes and reads, and it records each call.
type reviewTmux struct {
	mu    sync.Mutex
	opts  map[string]string
	calls [][]string
}

func (r *reviewTmux) run(args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string(nil), args...))
	if r.opts == nil {
		r.opts = map[string]string{}
	}
	switch args[0] {
	case "set-option":
		unset := false
		var rest []string
		for i := 1; i < len(args); i++ {
			switch {
			case args[i] == "-t":
				i++
			case strings.HasPrefix(args[i], "-"):
				unset = unset || strings.Contains(args[i], "u")
			default:
				rest = append(rest, args[i])
			}
		}
		if len(rest) > 0 {
			switch {
			case unset:
				delete(r.opts, rest[0])
			case len(rest) > 1:
				r.opts[rest[0]] = rest[1]
			}
		}
	case "show-option":
		return r.opts[args[len(args)-1]] + "\n", nil
	case "display":
		target := ""
		for i, a := range args {
			if a == "-t" && i+1 < len(args) {
				target = args[i+1]
			}
		}
		switch args[len(args)-1] {
		case "#{pane_id}":
			return target + "\n", nil
		case "#{window_id}":
			if target == "%7" || target == "%8" { // the sessions' panes are in other windows
				return "@2\n", nil
			}
			return "@1\n", nil
		case "#{window_width} #{window_height}":
			return "160 40\n", nil
		case "#{pane_current_command}":
			return "tmux\n", nil
		}
	case "list-panes":
		return "%1\n", nil
	}
	return "", nil
}

func (r *reviewTmux) option(name string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.opts[name]
}

func (r *reviewTmux) lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// respawns are the argv of each respawn-pane, after the `--`.
func (r *reviewTmux) respawns() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out [][]string
	for _, c := range r.calls {
		if c[0] != "respawn-pane" {
			continue
		}
		if i := slices.Index(c, "--"); i >= 0 {
			out = append(out, c[i+1:])
		}
	}
	return out
}

// typed are the calls that put text or keys in a pane.
func (r *reviewTmux) typed() []string {
	var out []string
	for _, l := range r.lines() {
		if strings.HasPrefix(l, "send-keys") || strings.HasPrefix(l, "paste-buffer") || strings.HasPrefix(l, "load-buffer") {
			out = append(out, l)
		}
	}
	return out
}

func reviewGitIn(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...) //nolint:gosec // a test's own repository
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func reviewWrite(t testing.TB, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// reviewRepo is a repository on branch ux-pass, two files ahead of main:
// a.go changes (+5 −1) and b.go is new (+3).
func reviewRepo(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	reviewGitIn(t, dir, "init", "-q", "-b", "main")
	reviewWrite(t, dir, "a.go", "package a\n\nfunc A() int {\n\treturn 1\n}\n")
	reviewWrite(t, dir, "notes.txt", "one\ntwo\nthree\n")
	reviewGitIn(t, dir, "add", ".")
	reviewGitIn(t, dir, "commit", "-q", "-m", "base")
	reviewGitIn(t, dir, "checkout", "-q", "-b", "ux-pass")
	reviewWrite(t, dir, "a.go", "package a\n\nfunc A() int {\n\treturn 2\n}\n\nfunc B() int {\n\treturn 3\n}\n")
	reviewWrite(t, dir, "b.go", "package a\n\nconst X = 1\n")
	reviewGitIn(t, dir, "add", ".")
	reviewGitIn(t, dir, "commit", "-q", "-m", "work")
	return dir
}

// reviewDesk is the list, with ux-pass (%7) and other (%8) in it and the
// agent seat at %9, and the tmux they share.
type reviewDesk struct {
	tm   *reviewTmux
	home *fakeConn // the list's conn to the service
	pane *fakeConn // the review pane's own conn to the service
	m    Model
}

func newReviewDesk(t *testing.T, cwd, start string) *reviewDesk {
	t.Helper()
	tm, home := &reviewTmux{}, newFake()
	pane := newFake()
	var next tea.Model = New(Options{
		NoMotion: true, Conn: home, Now: func() time.Time { return demoAt }, Beside: true, Pane: "%1",
		Tmux: tm.run, Self: "/bin/matchblox", Socket: "/tmp/tmux-1000/default",
	})
	next, _ = next.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	st := hostState(
		sess(7, "ux-pass", "%7", func(s *sample.Session) { s.Cwd, s.SessionID = cwd, "s7" }),
		sess(8, "other", "%8", func(s *sample.Session) { s.Cwd, s.SessionID = t.TempDir(), "s8" }),
	)
	if start != "" {
		st.StartBranch = map[string]string{"ux-pass": start}
	}
	next, _ = next.Update(stateMsg(st))
	m := next.(Model)
	m.splashDone, m.deskFrame, m.beside = true, true, "%9"
	m.toList()
	return &reviewDesk{tm: tm, home: home, pane: pane, m: m}
}

// settle gives m the messages cmd makes, and the ones those make.
func reviewSettle(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range cmdMsgs(cmd) {
		next, c := m.Update(msg)
		m = reviewSettle(t, next.(Model), c)
	}
	return m
}

func (d *reviewDesk) choose(t *testing.T, name string) {
	t.Helper()
	d.m = chooseNamed(t, d.m, name)
}

// press presses k in the list.
func (d *reviewDesk) press(t *testing.T, k string) {
	t.Helper()
	next, cmd := key(d.m, k)
	d.m = reviewSettle(t, next.(Model), cmd)
}

// poll is one look of the list at its tmux, as its quarter-second does.
func (d *reviewDesk) poll(t *testing.T) {
	t.Helper()
	next, cmd := d.m.Update(d.m.watchDeskMode()())
	d.m = reviewSettle(t, next.(Model), cmd)
}

// pastes are the paste: acts the review pane sent to the service. The list
// sends none.
func (d *reviewDesk) pastes() []proto.Act {
	var out []proto.Act
	for _, a := range d.pane.allActs() {
		if strings.HasPrefix(a.RecID, proto.PastePrefix) {
			out = append(out, a)
		}
	}
	for _, a := range d.home.allActs() {
		if strings.HasPrefix(a.RecID, proto.PastePrefix) {
			panic("the list sent a paste: the review pane sends its own")
		}
	}
	return out
}

// answer is the service's answer to the review pane's last paste.
func (d *reviewDesk) answer(t *testing.T, f frameModel, r proto.Result) frameModel {
	t.Helper()
	d.pane.mu.Lock()
	var id string
	for _, e := range d.pane.sent {
		if e.Kind == proto.KindAct {
			var a proto.Act
			_ = json.Unmarshal(e.Body, &a)
			if strings.HasPrefix(a.RecID, proto.PastePrefix) {
				id = e.ID
			}
		}
	}
	d.pane.mu.Unlock()
	r.ActID = id
	next, cmd := f.Update(fromConn{d.pane, resultMsg(r)})
	return frameRun(t, next.(frameModel), cmd)
}

// frame is the review pane the list opened: built from the argv the list
// gave its respawn, as `matchblox frame` would be.
func (d *reviewDesk) frame(t *testing.T) frameModel {
	t.Helper()
	var argv []string
	for _, r := range d.tm.respawns() {
		if slices.Contains(r, "--kind=review") {
			argv = r
		}
	}
	if len(argv) < 3 {
		t.Fatalf("no review pane was started: %q", d.tm.lines())
	}
	pane := New(Options{NoMotion: true, Now: func() time.Time { return demoAt }, Pane: "%9", Tmux: d.tm.run, Conn: d.pane})
	f, err := reviewFrameFromArgv(pane, argv[2:])
	if err != nil {
		t.Fatal(err)
	}
	next, _ := f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f = next.(frameModel)
	return frameRun(t, f, f.reviewLoad())
}

// reviewMsgs runs cmd to its end, as the program does: git can take longer
// than cmdMsgs waits. A tick ends the run: the next tick is the test's own.
func reviewMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case nil, frameTick:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, reviewMsgs(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

func frameRun(t *testing.T, f frameModel, cmd tea.Cmd) frameModel {
	t.Helper()
	for _, msg := range reviewMsgs(cmd) {
		next, c := f.Update(msg)
		f = frameRun(t, next.(frameModel), c)
	}
	return f
}

func frameKey(t *testing.T, f frameModel, keys ...string) frameModel {
	t.Helper()
	for _, k := range keys {
		next, cmd := f.Update(keyPress(k))
		f = frameRun(t, next.(frameModel), cmd)
	}
	return f
}

func frameType(t *testing.T, f frameModel, text string) frameModel {
	t.Helper()
	for _, r := range text {
		f = frameKey(t, f, string(r))
	}
	return f
}

func frameText(f frameModel) string { return ansi.Strip(f.View().Content) }

// reviewTwoComments: a comment on a.go line 1 and one on b.go line 3.
func reviewTwoComments(t *testing.T, f frameModel) frameModel {
	t.Helper()
	f = frameKey(t, f, "c")
	f = frameType(t, f, "name this")
	f = frameKey(t, f, "enter", "]", "down", "down", "c")
	f = frameType(t, f, "why 1")
	return frameKey(t, f, "enter")
}

// A hostile test: D on ux-pass, a send, and the list's choice has moved to
// another session by then. The paste goes to ux-pass's pane and to no
// other: the target is what the review opened on, never what the list
// chooses at the send.
func TestReviewPasteHitsOnlyThatPane(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := reviewTwoComments(t, d.frame(t))
	f = frameKey(t, f, "enter")

	d.choose(t, "other") // the choice moves, as a refresh or a click would
	f = d.answer(t, f, proto.Result{})
	_ = f
	d.poll(t)

	pastes := d.pastes()
	if len(pastes) != 1 || pastes[0].RecID != proto.PastePrefix+"%7" {
		t.Fatalf("pastes %+v, want one to paste:%%7", pastes)
	}
	for _, a := range append(d.home.allActs(), d.pane.allActs()...) {
		if !strings.HasPrefix(a.RecID, "watch:") && (strings.Contains(a.RecID, "%8") || strings.Contains(a.RecID, "s8")) { // a watch only reads
			t.Fatalf("an act touched the other session: %+v", a)
		}
	}
	var gaveKeys bool
	for _, a := range d.home.allActs() {
		gaveKeys = gaveKeys || a.RecID == proto.KeysPrefix+"s7"
	}
	if !gaveKeys {
		t.Fatalf("the keys did not go to ux-pass: %+v", d.home.allActs())
	}
	for _, line := range d.tm.typed() {
		t.Fatalf("the console's tmux typed into a pane: %s", line)
	}
}

// A hostile test: a word that names another pane than the one the review
// opened on ends nothing and gives no keys, and the list sends no paste.
func TestReviewHandoffForAnotherPaneIsIgnored(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	raw, _ := json.Marshal(reviewAct{Act: "sent", Pane: "%8", N: 1})
	_, _ = d.tm.run("set-option", "-w", "-t", "%9", sample.ReviewOption, string(raw))
	d.poll(t)
	if got := d.pastes(); len(got) != 0 {
		t.Fatalf("a review went to a session it did not open on: %+v", got)
	}
	if d.m.reviewing == nil || len(d.tm.respawns()) != 1 {
		t.Fatal("a word for another pane ended the review")
	}
	for _, a := range d.home.allActs() {
		if strings.HasPrefix(a.RecID, proto.KeysPrefix) {
			t.Fatalf("keys given: %+v", a)
		}
	}
}

var reviewSGR = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// A hostile test: a file holds an OSC that sets the terminal title and a
// CSI that clears the screen. The review draws their bytes as visible text,
// never as control, and a terminal that reads the pane's bytes keeps its
// title.
func TestDiffEscapeStaysVisibleText(t *testing.T) {
	repo := reviewRepo(t)
	reviewWrite(t, repo, "esc.txt", "\033]0;pwned\007 hello\n\033[2Jx\n\u009bbad\n")
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "esc")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "]", "]") // a.go, b.go, esc.txt

	v := f.View()
	raw := v.Content
	plain := ansi.Strip(raw)
	for _, want := range []string{"^[]0;pwned^G hello", "^[[2Jx"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("the escape is not visible text: want %q in\n%s", want, plain)
		}
	}
	rest := reviewSGR.ReplaceAllString(raw, "")
	if i := strings.IndexFunc(rest, func(r rune) bool { return r < ' ' && r != '\n' || r == 0x7f || r >= 0x80 && r <= 0x9f }); i >= 0 {
		t.Fatalf("the view holds a control byte %q: %q", rest[i], rest)
	}
	if v.WindowTitle != "" {
		t.Fatalf("the view sets the window title %q", v.WindowTitle)
	}
}

func TestDHidesTheAgentView(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	rs := d.tm.respawns()
	if len(rs) != 1 {
		t.Fatalf("respawns %q, want the review in the agent seat", rs)
	}
	line := strings.Join(rs[0], " ")
	if rs[0][0] != "/bin/matchblox" || !strings.HasPrefix(line, "/bin/matchblox frame --kind=review") || !strings.Contains(line, "--session ux-pass") {
		t.Fatalf("the agent seat runs %q, want matchblox frame --kind=review --session ux-pass", line)
	}
	if strings.Contains(line, "tmux") || strings.Contains(line, "env -u") {
		t.Fatalf("the agent seat still runs the agent view: %q", line)
	}
	if !slices.Contains(d.tm.lines(), "respawn-pane -k -t %9 -- "+line) {
		t.Fatalf("not the beside pane %%9: %q", d.tm.lines())
	}
	if got := d.tm.option(sample.ModeOption); got != "REVIEW" {
		t.Fatalf("mode %q, want REVIEW", got)
	}
	if !slices.Contains(d.tm.lines(), "select-pane -Z -t %9") {
		t.Fatalf("the review does not have the keys: %q", d.tm.lines())
	}
	if !strings.Contains(line, "--base main") {
		t.Fatalf("the start branch is not handed over: %q", line)
	}
}

func TestReviewHeadAndFiles(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	text := frameText(f)
	if !strings.Contains(text, "ux-pass · diff against main · 2 files +8 −1") || !strings.Contains(text, "esc chat") {
		t.Fatalf("head:\n%s", text)
	}
	if !strings.Contains(text, "a.go") || !strings.Contains(text, "return 2") {
		t.Fatalf("no first file in\n%s", text)
	}
	f = frameKey(t, f, "]")
	if text = frameText(f); !strings.Contains(text, "b.go") || !strings.Contains(text, "const X = 1") {
		t.Fatalf("] did not show b.go:\n%s", text)
	}
	f = frameKey(t, f, "[")
	if text = frameText(f); !strings.Contains(text, "a.go") {
		t.Fatalf("[ did not go back:\n%s", text)
	}
}

func TestTwoCommentsSendOnePaste(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)

	f = frameKey(t, f, "c")
	if got := d.tm.option(sample.ModeOption); got != "COMMENT" {
		t.Fatalf("mode %q, want COMMENT", got)
	}
	if text := frameText(f); !strings.Contains(text, "›  ⏎ add · esc cancel") {
		t.Fatalf("no comment field in\n%s", text)
	}
	f = frameType(t, f, "name this")
	f = frameKey(t, f, "enter")
	if got := d.tm.option(sample.ModeOption); got != "REVIEW" {
		t.Fatalf("mode %q, want REVIEW again", got)
	}
	if text := frameText(f); !strings.Contains(text, "✎") || !strings.Contains(text, "name this") {
		t.Fatalf("the comment is not on its line:\n%s", text)
	}
	f = frameKey(t, f, "]", "down", "down", "c")
	f = frameType(t, f, "why 1")
	f = frameKey(t, f, "enter")
	if len(d.pastes()) != 0 {
		t.Fatal("a comment sent a message")
	}
	f = frameKey(t, f, "enter") // no field open: send
	if d.tm.option(sample.ReviewOption) != "" {
		t.Fatal("the send wrote the tmux option before the service answered")
	}

	pastes := d.pastes()
	if len(pastes) != 1 {
		t.Fatalf("pastes %+v, want one", pastes)
	}
	p := pastes[0]
	if p.RecID != proto.PastePrefix+"%7" || p.Confirm != "y" {
		t.Fatalf("paste act %+v", p)
	}
	for _, want := range []string{"a.go:1", "package a", "name this", "b.go:3", "const X = 1", "why 1"} {
		if !strings.Contains(p.Text, want) {
			t.Fatalf("the message lacks %q:\n%s", want, p.Text)
		}
	}
	if strings.Count(p.Text, "a.go:") != 1 || strings.Count(p.Text, "b.go:") != 1 {
		t.Fatalf("each comment once:\n%s", p.Text)
	}

	f = d.answer(t, f, proto.Result{})
	_ = f
	if sent := d.actsOn(proto.ReviewSentPrefix); len(sent) != 1 || sent[0].RecID != proto.ReviewSentPrefix+"%7" {
		t.Fatalf("the kept comments were not marked sent: %+v", sent)
	} else if in := reviewOf(t, sent[0]); len(in.Sent) != 2 || in.Sent[0].Text != "name this" {
		t.Fatalf("the act names %+v, want the two it pasted", in.Sent)
	}
	d.poll(t)
	if got := d.m.flash; got != "sent a review of 2 comments to ux-pass · now in WORKING" {
		t.Fatalf("said %q", got)
	}
	rs := d.tm.respawns()
	if len(rs) != 2 || !strings.Contains(strings.Join(rs[1], " "), "env -u TMUX tmux") || !strings.Contains(strings.Join(rs[1], " "), "%7") {
		t.Fatalf("respawns %q, want ViewArgv of %%7 last", rs)
	}
	if got := d.tm.option(sample.ModeOption); got != "LIST" {
		t.Fatalf("mode %q, want LIST", got)
	}
	if lines := d.tm.lines(); !slices.Contains(lines, "select-pane -Z -t %1") {
		t.Fatalf("the keys did not go to the list: %q", lines)
	}
	var gaveKeys bool
	for _, a := range d.home.allActs() {
		gaveKeys = gaveKeys || a.RecID == proto.KeysPrefix+"s7" && a.Text == ""
	}
	if !gaveKeys {
		t.Fatalf("the send did not count as giving the keys: %+v", d.home.allActs())
	}
	if d.m.reviewing != nil {
		t.Fatal("the review is still open")
	}
	if d.tm.option(sample.ReviewOption) != "" {
		t.Fatal("the word to the list stays in the tmux options")
	}
}

func TestASecondCommentOnTheSameLineReplacesIt(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	f = frameKey(t, f, "c")
	f = frameType(t, f, "first")
	f = frameKey(t, f, "enter", "c")
	f = frameType(t, f, "second")
	f = frameKey(t, f, "enter")
	if text := frameText(f); strings.Contains(text, "first") || !strings.Contains(text, "second") {
		t.Fatalf("the second c did not replace the first:\n%s", text)
	}
	_ = frameKey(t, f, "enter")
	p := d.pastes()
	if len(p) != 1 || strings.Contains(p[0].Text, "first") || !strings.Contains(p[0].Text, "second") || strings.Count(p[0].Text, "a.go:1") != 1 {
		t.Fatalf("pastes %+v", p)
	}
}

func TestEscOnTheFieldCancelsOnlyTheComment(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	for _, k := range []string{"esc", "ctrl+q"} {
		f := d.frame(t)
		f = frameKey(t, f, "c")
		f = frameType(t, f, "never mind")
		f = frameKey(t, f, k)
		if text := frameText(f); strings.Contains(text, "never mind") || strings.Contains(text, "⏎ add · esc cancel") {
			t.Fatalf("%s left the comment:\n%s", k, text)
		}
		if got := d.tm.option(sample.ModeOption); got != "REVIEW" {
			t.Fatalf("%s: mode %q, want REVIEW", k, got)
		}
		if got := d.tm.option(sample.ReviewOption); got != "" {
			t.Fatalf("%s on the field left the review: %q", k, got)
		}
	}
}

func TestEnterWithNoCommentSendsNothing(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "enter")
	if text := frameText(f); !strings.Contains(text, "no comments yet") {
		t.Fatalf("no word on an empty send:\n%s", text)
	}
	d.poll(t)
	if len(d.pastes()) != 0 {
		t.Fatal("an empty review was sent")
	}
}

func TestEscLeavesReview(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+q"} {
		t.Run(k, func(t *testing.T) {
			d := newReviewDesk(t, reviewRepo(t), "main")
			d.choose(t, "ux-pass")
			d.press(t, "D")
			_ = frameKey(t, d.frame(t), k)
			d.poll(t)
			rs := d.tm.respawns()
			if len(rs) != 2 || !strings.Contains(strings.Join(rs[1], " "), "env -u TMUX tmux") || !strings.Contains(strings.Join(rs[1], " "), "%7") {
				t.Fatalf("respawns %q, want ViewArgv of %%7 last", rs)
			}
			if got := d.tm.option(sample.ModeOption); got != "LIST" {
				t.Fatalf("mode %q, want LIST", got)
			}
			if !slices.Contains(d.tm.lines(), "select-pane -Z -t %1") {
				t.Fatalf("the keys did not go to the list: %q", d.tm.lines())
			}
			if len(d.pastes()) != 0 || d.m.reviewing != nil {
				t.Fatalf("pastes %+v, reviewing %v", d.pastes(), d.m.reviewing)
			}
			if d.tm.option(sample.ReviewOption) != "" {
				t.Fatal("the act stays in the options")
			}
		})
	}
}

func TestAReviewTheServiceRefusesKeepsItsComments(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := reviewTwoComments(t, d.frame(t))
	f = frameKey(t, f, "enter")
	f = d.answer(t, f, proto.Result{Err: "ux-pass is working: wait for its turn"})
	if d.m.reviewing == nil || len(d.tm.respawns()) != 1 {
		t.Fatalf("a refused send ended the review: respawns %q", d.tm.respawns())
	}
	text := frameText(f)
	if !strings.Contains(text, "not sent: ux-pass is working: wait for its turn") || !strings.Contains(text, "why 1") {
		t.Fatalf("the review lost its comments or the reason:\n%s", text)
	}
	if got := d.tm.option(sample.ModeOption); got != "REVIEW" {
		t.Fatalf("mode %q, want REVIEW", got)
	}
	// send again
	f = frameKey(t, f, "enter")
	_ = f
	if p := d.pastes(); len(p) != 2 || !strings.Contains(p[1].Text, "name this") || !strings.Contains(p[1].Text, "why 1") {
		t.Fatalf("pastes %+v, want the second send with both comments", p)
	}
}

func TestAReviewTheListNeverTakesUnfreezes(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "esc")
	for range 20 {
		next, _ := f.Update(frameTick{})
		f = next.(frameModel)
	}
	if text := frameText(f); !strings.Contains(text, "the list did not answer") {
		t.Fatalf("a review nobody answers is a dead end:\n%s", text)
	}
}

// A hostile test: the service never answers the paste. The pane says so, and
// the owner can send again or leave.
func TestAReviewTheServiceNeverAnswersUnfreezes(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, reviewTwoComments(t, d.frame(t)), "enter")
	for range 30 {
		next, _ := f.Update(frameTick{})
		f = next.(frameModel)
	}
	if text := frameText(f); !strings.Contains(text, "the service did not answer") || !strings.Contains(text, "why 1") {
		t.Fatalf("a paste nobody answers is a dead end:\n%s", text)
	}
	_ = frameKey(t, f, "enter")
	if p := d.pastes(); len(p) != 2 {
		t.Fatalf("pastes %d, want a second send", len(p))
	}
}

// The pane reaches only this machine's service: a session on a peer says so
// and nothing is sent or written.
func TestReviewSendForAPeerSaysSo(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	pane := New(Options{NoMotion: true, Pane: "%9", Tmux: d.tm.run, Conn: d.pane})
	f, err := reviewFrameFromArgv(pane, []string{"--kind=review", "--session", "ux-pass", "--host", "gpu-1", "--pane", "%7", "--dir", "/wt", "--base", "main"})
	if err != nil {
		t.Fatal(err)
	}
	next, _ := f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f = next.(frameModel)
	diff := &reviewDiff{against: "main", files: []reviewFile{{path: "a.go", add: 1, loaded: true, lines: []reviewLine{{kind: '+', text: "x", new: 1}}}}}
	f = frameRun(t, f, func() tea.Msg { return reviewLoaded{diff: diff} })
	f = frameKey(t, f, "c")
	f = frameType(t, f, "hm")
	f = frameKey(t, f, "enter", "enter")
	if text := frameText(f); !strings.Contains(text, "not sent: gpu-1 is another machine") {
		t.Fatalf("no word on a peer:\n%s", text)
	}
	if len(d.pane.allActs()) != 0 || d.tm.option(sample.ReviewOption) != "" {
		t.Fatalf("acts %+v, option %q", d.pane.allActs(), d.tm.option(sample.ReviewOption))
	}
}

func TestReviewNoGitFolder(t *testing.T) {
	d := newReviewDesk(t, t.TempDir(), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	if text := frameText(d.frame(t)); !strings.Contains(text, "No changes to review: ux-pass has no git folder.") {
		t.Fatalf("no git folder:\n%s", text)
	}
}

func TestReviewNoChanges(t *testing.T) {
	repo := t.TempDir()
	reviewGitIn(t, repo, "init", "-q", "-b", "main")
	reviewWrite(t, repo, "a.go", "package a\n")
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "base")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	if text := frameText(f); !strings.Contains(text, "ux-pass has no changes against main.") {
		t.Fatalf("no changes:\n%s", text)
	}
	_ = frameKey(t, f, "c", "enter")
	if len(d.pastes()) != 0 {
		t.Fatal("an empty review sent")
	}
}

func TestReviewBaseGone(t *testing.T) {
	repo := reviewRepo(t)
	reviewGitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	reviewGitIn(t, repo, "branch", "-D", "main")
	prev := reviewGit
	reviewGit = func(_, dir string, args ...string) (string, error) { return prev("", dir, args...) }
	t.Cleanup(func() { reviewGit = prev })
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	text := frameText(d.frame(t))
	if !strings.Contains(text, "The diff shows against origin/main.") || !strings.Contains(text, "main is gone on ") {
		t.Fatalf("base gone:\n%s", text)
	}
}

func TestReviewBaseGoneNamesTheHost(t *testing.T) {
	repo := reviewRepo(t)
	reviewGitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	reviewGitIn(t, repo, "branch", "-D", "main")
	prev := reviewGit
	reviewGit = func(_, dir string, args ...string) (string, error) { return prev("", dir, args...) }
	t.Cleanup(func() { reviewGit = prev })
	pane := New(Options{NoMotion: true, Pane: "%9", Tmux: (&reviewTmux{}).run})
	f, err := reviewFrameFromArgv(pane, []string{"--kind=review", "--session", "ux-pass", "--host", "ws-1", "--pane", "%7", "--dir", repo, "--base", "main"})
	if err != nil {
		t.Fatal(err)
	}
	next, _ := f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f = frameRun(t, next.(frameModel), nil)
	f = frameRun(t, f, f.reviewLoad())
	if text := frameText(f); !strings.Contains(text, "The diff shows against origin/main. main is gone on ws-1.") {
		t.Fatalf("base gone:\n%s", text)
	}
}

func TestReviewBaseGoneKeepsTheFallbackOnALongHost(t *testing.T) {
	repo := reviewRepo(t)
	reviewGitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	reviewGitIn(t, repo, "branch", "-D", "main")
	prev := reviewGit
	reviewGit = func(_, dir string, args ...string) (string, error) { return prev("", dir, args...) }
	t.Cleanup(func() { reviewGit = prev })
	host := strings.Repeat("n", 80) + ".local"
	pane := New(Options{NoMotion: true, Pane: "%9", Tmux: (&reviewTmux{}).run})
	f, err := reviewFrameFromArgv(pane, []string{"--kind=review", "--session", "ux-pass", "--host", host, "--pane", "%7", "--dir", repo, "--base", "main"})
	if err != nil {
		t.Fatal(err)
	}
	next, _ := f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f = frameRun(t, next.(frameModel), nil)
	f = frameRun(t, f, f.reviewLoad())
	text := frameText(f)
	if !strings.Contains(text, "The diff shows against origin/main.") || !strings.Contains(text, "main is gone on ") {
		t.Fatalf("long host ate the fallback:\n%s", text)
	}
}

func TestReviewBaseFallsBack(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, repo string)
		want  string
	}{
		{"origin/HEAD", func(t *testing.T, repo string) {
			reviewGitIn(t, repo, "update-ref", "refs/remotes/origin/trunk", "main")
			reviewGitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		}, "diff against origin/trunk"},
		{"main", func(*testing.T, string) {}, "diff against main"},
		{"master", func(t *testing.T, repo string) { reviewGitIn(t, repo, "branch", "-m", "main", "master") }, "diff against master"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := reviewRepo(t)
			c.setup(t, repo)
			d := newReviewDesk(t, repo, "") // no recorded start branch
			d.choose(t, "ux-pass")
			d.press(t, "D")
			if text := frameText(d.frame(t)); !strings.Contains(text, c.want) || strings.Contains(text, "is gone on") {
				t.Fatalf("want %q in\n%s", c.want, text)
			}
		})
	}
}

func TestReviewTooLargeListsTheFiles(t *testing.T) {
	repo := reviewRepo(t)
	var big strings.Builder
	for i := 1; i <= 4001; i++ {
		big.WriteString("big line number " + strings.Repeat("x", i%7) + "\n")
	}
	reviewWrite(t, repo, "big.txt", big.String())
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "big")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	text := frameText(f)
	for _, want := range []string{"a.go", "b.go", "big.txt", "3 files"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in the file list:\n%s", want, text)
		}
	}
	if strings.Contains(text, "return 2") || strings.Contains(text, "big line number") {
		t.Fatalf("a file shows before it is opened:\n%s", text)
	}
	f = frameKey(t, f, "down", "enter")
	if text = frameText(f); !strings.Contains(text, "const X = 1") || strings.Contains(text, "big line number") {
		t.Fatalf("enter did not open b.go on its own:\n%s", text)
	}
	if len(d.pastes()) != 0 || d.tm.option(sample.ReviewOption) != "" {
		t.Fatal("enter in the file list sent")
	}
}

func TestReviewTooLargeOpensTheBigFileOnItsOwn(t *testing.T) {
	repo := reviewRepo(t)
	var big strings.Builder
	for i := 1; i <= 4001; i++ {
		big.WriteString("big line number\n")
	}
	reviewWrite(t, repo, "big.txt", big.String())
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "big")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "down", "down", "enter")
	text := frameText(f)
	if !strings.Contains(text, "big line number") || !strings.Contains(text, "big.txt") {
		t.Fatalf("the big file did not open:\n%s", text)
	}
	if !strings.Contains(text, "first 4000 lines") {
		t.Fatalf("a cut file does not say so:\n%s", text)
	}
}

// The review's git runs on the host that owns the session.
func TestReviewGitRunsOnThePeer(t *testing.T) {
	var ran [][]string
	prev := hostRun
	hostRun = func(argv []string) (string, error) {
		ran = append(ran, append([]string(nil), argv...))
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { hostRun = prev })
	pane := New(Options{NoMotion: true, Pane: "%9", Tmux: (&reviewTmux{}).run})
	f, err := reviewFrameFromArgv(pane, []string{"--kind=review", "--session", "ux-pass", "--host", "gpu-1", "--pane", "%7", "--dir", "/wt/ux-pass", "--base", "main"})
	if err != nil {
		t.Fatal(err)
	}
	next, _ := f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	f = frameRun(t, next.(frameModel), nil)
	f = frameRun(t, f, f.reviewLoad())
	if len(ran) == 0 {
		t.Fatal("git did not run on gpu-1")
	}
	for _, argv := range ran {
		line := strings.Join(argv, " ")
		if argv[0] != "ssh" || !strings.Contains(line, "gpu-1") || !strings.Contains(line, "git") || !strings.Contains(line, "/wt/ux-pass") {
			t.Fatalf("not git on gpu-1 in /wt/ux-pass: %q", argv)
		}
	}
	if text := frameText(f); !strings.Contains(text, "No changes to review: ux-pass has no git folder.") {
		t.Fatalf("no word:\n%s", text)
	}
}

func TestReviewNotReachedHostDoesNotOpen(t *testing.T) {
	home := newFake()
	tm := &reviewTmux{}
	var next tea.Model = New(Options{
		NoMotion: true, Conn: home, Now: func() time.Time { return demoAt },
		Peers: []Peer{{Host: "gpu-1"}}, Beside: true, Pane: "%1", Tmux: tm.run, Self: "/bin/matchblox", Socket: "/tmp/tmux-1000/default",
	})
	next, _ = next.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	next, _ = next.Update(stateMsg(hostState()))
	ux := hostState(sess(7, "ux-pass", "%7", func(s *sample.Session) { s.Cwd = "/wt/ux-pass" }))
	next, _ = next.Update(linkState("gpu-1", ux))
	m := next.(Model)
	m.splashDone, m.deskFrame, m.beside = true, true, "%9"
	m.toList()
	m.peers[m.peerAt("gpu-1")].lost = true
	for _, s := range m.all.sessions {
		if s.Name == "ux-pass" {
			m.chooseRow(s)
		}
	}
	m = pressOn(m, "D")
	if m.noticeText != "review did not open: gpu-1 is not reached. esc back to the list" && !strings.Contains(m.flash, "gpu-1 is not reached") {
		t.Fatalf("notice %q flash %q", m.noticeText, m.flash)
	}
	if len(tm.respawns()) != 0 {
		t.Fatalf("the seat was taken: %q", tm.respawns())
	}
}

func TestReviewOnAReachedPeerNamesTheHostAndDoesNotOpen(t *testing.T) {
	home := newFake()
	tm := &reviewTmux{}
	var next tea.Model = New(Options{
		NoMotion: true, Conn: home, Now: func() time.Time { return demoAt },
		Peers: []Peer{{Host: "gpu-1"}}, Beside: true, Pane: "%1", Tmux: tm.run, Self: "/bin/matchblox", Socket: "/tmp/tmux-1000/default",
	})
	next, _ = next.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	next, _ = next.Update(stateMsg(hostState()))
	ux := hostState(sess(7, "ux-pass", "%7", func(s *sample.Session) { s.Cwd = "/wt/ux-pass" }))
	next, _ = next.Update(linkState("gpu-1", ux))
	m := next.(Model)
	m.splashDone, m.deskFrame, m.beside = true, true, "%9"
	m.toList()
	for _, s := range m.all.sessions {
		if s.Name == "ux-pass" {
			m.chooseRow(s)
		}
	}
	m = pressOn(m, "D")
	if !strings.Contains(m.noticeText+m.flash, "review did not open: gpu-1 is another machine") {
		t.Fatalf("notice %q flash %q, want one that names gpu-1", m.noticeText, m.flash)
	}
	if m.reviewing != nil || tm.option(sample.ModeOption) == "REVIEW" {
		t.Fatal("a review the owner cannot send was opened")
	}
	if len(tm.respawns()) != 0 {
		t.Fatalf("the seat was taken: %q", tm.respawns())
	}
}

func TestReviewNeedsASession(t *testing.T) {
	m := boardShot(t, hostState(), 160, 40, func(m *Model) { m.deskFrame = true; m.beside = "%9" })
	m = pressOn(m, "D")
	if m.noticeText == "" {
		t.Fatal("D with no session said nothing")
	}
}

func TestTheKeysSheetRunsD(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "?")
	for _, r := range "diff" {
		d.press(t, string(r))
	}
	d.press(t, "enter")
	if rs := d.tm.respawns(); len(rs) != 1 || !slices.Contains(rs[0], "--kind=review") {
		t.Fatalf("respawns %q, want the review", rs)
	}
}

func TestTheListDoesNotPreviewOverAReview(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	next, cmd := d.m.Update(previewMsg{seq: d.m.previewSeq})
	d.m = reviewSettle(t, next.(Model), cmd)
	if rs := d.tm.respawns(); len(rs) != 1 {
		t.Fatalf("a look took the seat from the review: %q", rs)
	}
}

func TestDOnAChainViewSaysSo(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.m.chain = &chainView{on: []paneKey{{"", "%7"}, {"", "%8"}}, panes: []string{"%9", "%10"}}
	d.choose(t, "ux-pass")
	d.press(t, "D")
	if len(d.tm.respawns()) != 0 || !strings.Contains(d.m.noticeText+d.m.flash, "chain") {
		t.Fatalf("respawns %q notice %q", d.tm.respawns(), d.m.noticeText)
	}
}

// The review's comments, the file text and the paste go to the service and
// to nothing else: a tmux window option is readable by every process of the
// same user, so no call of tmux carries them.
func TestReviewSendKeepsTextOutOfTmuxOptions(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := reviewTwoComments(t, d.frame(t))
	f = frameKey(t, f, "enter")
	f = d.answer(t, f, proto.Result{})
	_ = f
	d.poll(t)
	if len(d.pastes()) != 1 {
		t.Fatal("the review did not reach the service")
	}
	for _, line := range d.tm.lines() {
		for _, secret := range []string{"name this", "why 1", "package a", "const X", "a.go:1", "b.go:3"} {
			if strings.Contains(line, secret) {
				t.Fatalf("tmux was handed the review's text (%q): %s", secret, line)
			}
		}
	}
	if d.tm.option("@matchblox_review_reply") != "" {
		t.Fatal("the reply option is back")
	}
}

// TestReviewShowsUntrackedFile: an agent's new file that it never added to
// git is part of its work. The review lists it, counts it, labels it new,
// and takes a comment on its line (review of 2026-11-27, Important 3).
func TestReviewShowsUntrackedFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		repo func(t testing.TB) string
		head string
	}{
		{"only new files", func(t testing.TB) string {
			repo := t.TempDir()
			reviewGitIn(t, repo, "init", "-q", "-b", "main")
			reviewWrite(t, repo, "a.go", "package a\n")
			reviewGitIn(t, repo, "add", ".")
			reviewGitIn(t, repo, "commit", "-q", "-m", "base")
			return repo
		}, "1 file +3 −0"},
		{"mixed with tracked changes", reviewRepo, "3 files +11 −1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := tc.repo(t)
			reviewWrite(t, repo, "router.go", "package a\n\nconst R = 1\n")
			reviewWrite(t, repo, "ignored.txt", "not the agent's work\n")
			reviewWrite(t, repo, ".git/info/exclude", "ignored.txt\n")
			d := newReviewDesk(t, repo, "main")
			d.choose(t, "ux-pass")
			d.press(t, "D")
			f := d.frame(t)
			text := frameText(f)
			if strings.Contains(text, "has no changes") || !strings.Contains(text, tc.head) {
				t.Fatalf("head %q not in\n%s", tc.head, text)
			}
			if strings.Contains(text, "ignored.txt") {
				t.Fatalf("an ignored file is in the review:\n%s", text)
			}
			f = frameKey(t, f, "]", "]") // the last file is the new one
			if tc.name == "only new files" {
				f = frameKey(t, f, "[")
			}
			text = frameText(f)
			if !strings.Contains(text, "router.go") || !strings.Contains(text, "new") || !strings.Contains(text, "const R = 1") {
				t.Fatalf("router.go is not shown as new:\n%s", text)
			}
			f = frameKey(t, f, "down", "down", "down", "c")
			f = frameType(t, f, "name R")
			_ = frameKey(t, f, "enter", "enter")
			pastes := d.pastes()
			if len(pastes) != 1 || !strings.Contains(pastes[0].Text, "router.go:3") || !strings.Contains(pastes[0].Text, "name R") {
				t.Fatalf("the comment on the new file did not send: %+v", pastes)
			}
		})
	}
}

// A renamed file with edits is one file, old → new, with its hunks.
func TestReviewShowsARename(t *testing.T) {
	repo := reviewRepo(t)
	reviewGitIn(t, repo, "mv", "notes.txt", "list.txt")
	reviewWrite(t, repo, "list.txt", "one\ntwo\nthree\nfour\n")
	reviewGitIn(t, repo, "commit", "-q", "-am", "rename")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	if text := frameText(f); !strings.Contains(text, "3 files +9 −1") {
		t.Fatalf("the rename is not one file:\n%s", text)
	}
	f = frameKey(t, f, "]", "]")
	if text := frameText(f); !strings.Contains(text, "notes.txt → list.txt") || !strings.Contains(text, "four") {
		t.Fatalf("the rename does not show old → new and its hunk:\n%s", text)
	}
}

func TestReviewQuotedPath(t *testing.T) {
	repo := reviewRepo(t)
	reviewWrite(t, repo, "café.go", "package a\n")
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "café")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "]", "]")
	if text := frameText(f); !strings.Contains(text, "café.go") || strings.Contains(text, `caf\303\251`) {
		t.Fatalf("café.go is not shown by its name:\n%s", text)
	}
}

// The changed words of a line reach the pane, on the visible text: a tab
// draws as four spaces, so the mark moves with it.
func TestReviewMarksChangedWords(t *testing.T) {
	repo := t.TempDir()
	reviewGitIn(t, repo, "init", "-q", "-b", "main")
	reviewWrite(t, repo, "e.go", "package a\n\nfunc E() error {\n\tif err != nil { return nil, err }\n}\n")
	reviewGitIn(t, repo, "add", ".")
	reviewGitIn(t, repo, "commit", "-q", "-m", "base")
	reviewGitIn(t, repo, "checkout", "-q", "-b", "ux-pass")
	reviewWrite(t, repo, "e.go", "package a\n\nfunc E() error {\n\tif err != nil {\n}\n")
	reviewGitIn(t, repo, "commit", "-q", "-am", "work")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	var removed, added *reviewLine
	for i, l := range f.rev.diff.files[0].lines {
		switch l.kind {
		case '-':
			removed = &f.rev.diff.files[0].lines[i]
		case '+':
			added = &f.rev.diff.files[0].lines[i]
		}
	}
	if removed == nil || added == nil {
		t.Fatalf("no changed pair in %+v", f.rev.diff.files[0].lines)
	}
	var words []string
	for _, s := range removed.marks {
		words = append(words, removed.text[s.From:s.To])
	}
	if !slices.Equal(words, []string{"return nil, err }"}) {
		t.Fatalf("removed line %q marks %q, want [return nil, err }]", removed.text, words)
	}
	if len(added.marks) != 0 {
		t.Fatalf("added line marks %v, want none", added.marks)
	}
}

// A removed line of a renamed file is a line of the old file: its number
// counts there, so the comment names the old file.
func TestCommentOnRemovedLineOfRenamedFileNamesTheOldFile(t *testing.T) {
	repo := reviewRepo(t)
	reviewGitIn(t, repo, "mv", "notes.txt", "list.txt")
	reviewWrite(t, repo, "list.txt", "one\nthree\n")
	reviewGitIn(t, repo, "commit", "-q", "-am", "rename")
	d := newReviewDesk(t, repo, "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := frameKey(t, d.frame(t), "]", "]")
	if fl := f.rev.file(); fl == nil || fl.old != "notes.txt" || fl.path != "list.txt" {
		t.Fatalf("not on the rename: %+v", fl)
	}
	for i := 0; f.rev.file().lines[f.rev.cur].kind != '-'; i++ {
		if i > 10 {
			t.Fatalf("no removed line in %+v", f.rev.file().lines)
		}
		f = frameKey(t, f, "down")
	}
	f = frameKey(t, f, "c")
	f = frameType(t, f, "why gone")
	f = frameKey(t, f, "enter", "enter")
	pastes := d.pastes()
	if len(pastes) != 1 {
		t.Fatalf("pastes %+v, want one", pastes)
	}
	if text := pastes[0].Text; !strings.Contains(text, "notes.txt:2 (a removed line)") || strings.Contains(text, "list.txt:2") {
		t.Fatalf("the comment does not name notes.txt:2:\n%s", text)
	}
}

// litFrame is the review pane on testdata/review/<name>.diff at w×h, its
// files read as loadReview reads them, the cursor on the first hunk's head.
func litFrame(t *testing.T, name string, w, h int) frameModel {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "review", name+".diff"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := review.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	d := &reviewDiff{against: "main"}
	for _, p := range parsed {
		rf, _ := reviewFileOf(p)
		d.files = append(d.files, rf)
	}
	f := newFrame("review", New(Options{NoMotion: true, Now: func() time.Time { return demoAt }, Pane: "%9"}))
	f.rev = &reviewPane{spec: reviewSpec{name: "ux-pass", pane: "%7"}, comments: map[string]reviewComment{}, ready: true, diff: d}
	next, _ := f.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(frameModel)
}

// reviewGolden checks the frame's text against testdata/review/<file>.txt;
// -update writes it. The colours are the tests' own checks.
func reviewGolden(t *testing.T, f frameModel, file string) {
	t.Helper()
	lines := strings.Split(frameText(f), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", "review", file+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v: run go test ./internal/app -run 'TestReview' -update", err)
	}
	if got != string(want) {
		t.Errorf("%s is out of date: run go test ./internal/app -run 'TestReview' -update\nwant:\n%s\ngot:\n%s", path, want, got)
	}
}

// litRow is the drawn row whose text holds every one of words.
func litRow(t *testing.T, f frameModel, words ...string) string {
	t.Helper()
	for _, row := range strings.Split(f.View().Content, "\n") {
		plain := ansi.Strip(row)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(plain, w) }) {
			return row
		}
	}
	t.Fatalf("no row holds %q in\n%s", words, frameText(f))
	return ""
}

// litStyle is the SGR parameters in force where word first starts in row,
// outside an escape.
func litStyle(t *testing.T, row, word string) string {
	t.Helper()
	for off := 0; ; {
		j := strings.Index(row[off:], word)
		if j < 0 {
			t.Fatalf("%q is not drawn whole in %q", word, row)
		}
		i := off + j
		if e := strings.LastIndex(row[:i], "\x1b["); e >= 0 && !strings.Contains(row[e:i], "m") {
			off = i + 1 // inside an escape
			continue
		}
		seqs := reviewSGR.FindAllString(row[:i], -1)
		if len(seqs) == 0 {
			return ""
		}
		return strings.TrimSuffix(strings.TrimPrefix(seqs[len(seqs)-1], "\x1b["), "m")
	}
}

func sgrFg(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func sgrBg(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

// sgrHas tells if the SGR parameters p turn on attribute a (1 bold, 9 struck).
func sgrHas(p, a string) bool {
	ps := strings.Split(p, ";")
	for i := 0; i < len(ps); i++ {
		switch {
		case (ps[i] == "38" || ps[i] == "48") && i+1 < len(ps) && ps[i+1] == "2":
			i += 4 // a colour: 38;2;r;g;b
		case ps[i] == a:
			return true
		}
	}
	return false
}

func wantStyle(t *testing.T, row, word string, parts ...string) {
	t.Helper()
	p := litStyle(t, row, word)
	for _, part := range parts {
		if part == "1" || part == "9" {
			if !sgrHas(p, part) {
				t.Errorf("%q is drawn %q, want attribute %s", word, p, part)
			}
			continue
		}
		if !strings.Contains(p, part) {
			t.Errorf("%q is drawn %q, want %q", word, p, part)
		}
	}
}

// The file list: each file with +n −n, a five-cell stat bar and its mark
// (○ not viewed, ✓ viewed, ✎ has a comment), then the commits.
func TestReviewFileListBars(t *testing.T) {
	f := litFrame(t, "files", 120, 16)
	f.rev.filesView = true
	f.rev.diff.files[1].viewed = true
	f.rev.comments[commentKey("docs/limits.md", reviewLine{kind: '+', new: 3})] = reviewComment{path: "docs/limits.md", line: 3, text: "say which login"}
	f.rev.diff.commits = []review.Commit{
		{Hash: "3f9a2c1", Subject: "feat(limits): ordered Cursor token sources"},
		{Hash: "8b0e4d2", Subject: "docs: Cursor plan usage from any login"},
	}
	reviewGolden(t, f, "files-120x16")
	lit := darkLit
	sources := litRow(t, f, "○", "limits/sources.go", "+4 −3")
	wantStyle(t, sources, "■■■", sgrFg(lit.Sign))
	wantStyle(t, sources, "−3", sgrFg(lit.AshSign))
	litRow(t, f, "✓", "limits/cursor.go", "+4 −0")
	litRow(t, f, "✎", "docs/limits.md", "+1 −1")
	text := frameText(f)
	if c := strings.Index(text, "3f9a2c1 feat(limits): ordered Cursor token sources"); c < strings.Index(text, "docs/limits.md") || !strings.Contains(text, "8b0e4d2 docs: Cursor plan usage from any login") {
		t.Fatalf("the commits do not follow the files:\n%s", text)
	}

	d := newReviewDesk(t, reviewRepo(t), "main")
	d.choose(t, "ux-pass")
	d.press(t, "D")
	if cs := d.frame(t).rev.diff.commits; len(cs) != 1 || cs[0].Subject != "work" || cs[0].Hash == "" {
		t.Fatalf("the review read the commits %+v, want the one commit work", cs)
	}
}

// The spec's hunk, lit: two gutters, new code an ember row with a
// flame-amber +, old code ash with −, changed words bold flame-core on the
// word wash or struck ash, syntax in the cool tones, and an unchanged run
// folded.
func TestReviewDrawsLit(t *testing.T) {
	f := litFrame(t, "sources", 120, 30)
	f.rev.cur = 0
	reviewGolden(t, f, "sources-120x30")
	lit := darkLit
	text := frameText(f)
	if !regexp.MustCompile(`(?m)^ +8 +8 +type Source struct \{ *$`).MatchString(text) {
		t.Fatalf("a line of context has not its two numbers:\n%s", text)
	}
	if !strings.Contains(text, "⋯ 23 unchanged lines · func readSources(home string, paths []string) []Source {") {
		t.Fatalf("the unchanged run is not folded:\n%s", text)
	}
	hunk := litRow(t, f, "⋯ 23 unchanged lines")
	wantStyle(t, hunk, "⋯", sgrFg(lit.Hunk), sgrBg(lit.HunkRow))

	added := litRow(t, f, "+", "Path string")
	wantStyle(t, added, "+", sgrFg(lit.Sign), sgrBg(lit.Row))
	wantStyle(t, added, "9", sgrFg(lit.Num), sgrBg(lit.Gutter))
	wantStyle(t, added, "Path", "1", sgrFg(lit.Word), sgrBg(lit.Wash))
	wantStyle(t, added, "string", sgrBg(lit.Row))

	removed := litRow(t, f, "−", "Name string")
	wantStyle(t, removed, "−", sgrFg(lit.AshSign), sgrBg(lit.AshRow))
	wantStyle(t, removed, "9", sgrFg(lit.AshNum), sgrBg(lit.AshGutter))
	wantStyle(t, removed, "N", "9", sgrFg(lit.AshWord), sgrBg(lit.AshWash)) // lipgloss strikes rune by rune
	wantStyle(t, removed, " string", sgrFg(lit.AshText), sgrBg(lit.AshRow))

	wantStyle(t, litRow(t, f, "type Source struct"), "type", sgrFg(lit.Keyword))
	wantStyle(t, litRow(t, f, "// A missing file"), "// A missing file", sgrFg(lit.Comment), sgrBg(lit.Row))
	wantStyle(t, litRow(t, f, "Join(home, p)"), "ReadFile", sgrFg(lit.Func))

	cursor := frameKey(t, litFrame(t, "files", 120, 30), "]")
	wantStyle(t, litRow(t, cursor, "const cursorHome"), `".cursor"`, sgrFg(lit.String))
}

// Side by side from 160 columns: old left, new right, and nothing on the
// side a one-sided line is absent from.
func TestReviewSideBySide(t *testing.T) {
	f := litFrame(t, "sources", 160, 30)
	f.rev.cur, f.rev.side = 0, true
	reviewGolden(t, f, "sources-side-160x30")
	pair := ansi.Strip(litRow(t, f, "Name string", "Path string"))
	if n, p := strings.Index(pair, "Name string"), strings.Index(pair, "Path string"); n > p || len([]rune(pair[:p])) < 80 {
		t.Fatalf("old is not left of new: %q", pair)
	}
	one := []rune(ansi.Strip(litRow(t, f, "// A missing file")))
	if left := strings.TrimSpace(string(one[:80])); left != "" {
		t.Fatalf("a line only the new side has draws %q on the old side", left)
	}

	narrow := litFrame(t, "sources", 159, 30)
	narrow.rev.cur, narrow.rev.side = 0, true
	for _, row := range strings.Split(frameText(narrow), "\n") {
		if strings.Contains(row, "Name string") && strings.Contains(row, "Path string") {
			t.Fatalf("side by side under 160 columns: %q", row)
		}
	}
}

// litTokens are the lit colours of one theme, by field name.
func litTokens(l litColours) map[string]color.Color {
	out := map[string]color.Color{}
	v := reflect.ValueOf(l)
	for i := range v.NumField() {
		out[v.Type().Field(i).Name] = v.Field(i).Interface().(color.Color)
	}
	return out
}

// TestLitTokensHaveOneOwner: theme.go is the one place a lit colour is
// written; every other file of the package names the token.
func TestLitTokensHaveOneOwner(t *testing.T) {
	var hexes []string
	for _, l := range []litColours{darkLit, lightLit} {
		for _, c := range litTokens(l) {
			hexes = append(hexes, hex(c)[1:])
		}
	}
	err := filepath.WalkDir(".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || path == "theme.go" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		up := strings.ToUpper(string(b))
		for _, h := range hexes {
			if strings.Contains(up, h) {
				t.Errorf("%s writes the lit colour #%s: name its token in theme.go", path, h)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLitContrast: each text token on the row it is drawn on reaches 4.5:1,
// in the dark and the light theme.
func TestLitContrast(t *testing.T) {
	for _, dark := range []bool{true, false} {
		lit, tk := litOf(dark), Tokens(dark)
		for _, p := range []struct {
			fg, bg string
			on     color.Color
		}{
			{"Num", "Gutter", lit.Gutter}, {"Sign", "Row", lit.Row}, {"Word", "Wash", lit.Wash},
			{"Text", "Row", lit.Row}, {"Keyword", "Row", lit.Row}, {"String", "Row", lit.Row}, {"Func", "Row", lit.Row}, {"Comment", "Row", lit.Row},
			{"AshNum", "AshGutter", lit.AshGutter}, {"AshSign", "AshRow", lit.AshRow}, {"AshText", "AshRow", lit.AshRow}, {"AshWord", "AshWash", lit.AshWash},
			{"Hunk", "HunkRow", lit.HunkRow},
			{"Text", "bg", tk["bg"]}, {"Keyword", "bg", tk["bg"]}, {"String", "bg", tk["bg"]}, {"Func", "bg", tk["bg"]}, {"Comment", "bg", tk["bg"]},
		} {
			fg := tk["fg"]
			if p.fg != "Text" {
				fg = litTokens(lit)[p.fg]
			}
			if r := contrast(fg, p.on); r < 4.5 {
				t.Errorf("dark=%v: %s %s on %s %s is %.2f:1, want 4.5:1", dark, p.fg, hex(fg), p.bg, hex(p.on), r)
			}
		}
	}
}

// contrast is the WCAG 2 contrast ratio of a and b.
func contrast(a, b color.Color) float64 {
	lum := func(c color.Color) float64 {
		r, g, bl, _ := c.RGBA()
		ch := func(v uint32) float64 {
			x := float64(v>>8) / 255
			if x <= 0.03928 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(bl)
	}
	la, lb := lum(a), lum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// actsOn are the acts the review pane sent whose rec id starts with prefix.
func (d *reviewDesk) actsOn(prefix string) []proto.Act {
	var out []proto.Act
	for _, a := range d.pane.allActs() {
		if strings.HasPrefix(a.RecID, prefix) {
			out = append(out, a)
		}
	}
	return out
}

// answerLast is the service's answer to the review pane's last act whose
// rec id starts with prefix.
func (d *reviewDesk) answerLast(t *testing.T, f frameModel, prefix string, r proto.Result) frameModel {
	t.Helper()
	d.pane.mu.Lock()
	id := ""
	for _, e := range d.pane.sent {
		var a proto.Act
		if e.Kind == proto.KindAct && json.Unmarshal(e.Body, &a) == nil && strings.HasPrefix(a.RecID, prefix) {
			id = e.ID
		}
	}
	d.pane.mu.Unlock()
	if id == "" {
		t.Fatalf("the review pane sent no %s act: %+v", prefix, d.pane.allActs())
	}
	r.ActID = id
	next, cmd := f.Update(fromConn{d.pane, resultMsg(r)})
	return frameRun(t, next.(frameModel), cmd)
}

// reviewOf is the ReviewAct an act carries.
func reviewOf(t *testing.T, a proto.Act) proto.ReviewAct {
	t.Helper()
	var in proto.ReviewAct
	if err := json.Unmarshal([]byte(a.Text), &in); err != nil {
		t.Fatalf("%s: %v", a.Text, err)
	}
	return in
}

// openedReview is D on ux-pass in dir, its pane, and the read of the kept
// comments answered with body.
func openedReview(t *testing.T, d *reviewDesk, body proto.ReviewComments) frameModel {
	t.Helper()
	d.choose(t, "ux-pass")
	d.press(t, "D")
	f := d.frame(t)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return d.answerLast(t, f, proto.ReviewCommentsPrefix, proto.Result{Body: raw})
}

func TestReviewNewKeys(t *testing.T) {
	f := litFrame(t, "sources", 120, 30)
	var hunks []int
	for i, l := range f.rev.file().lines {
		if l.kind == '@' {
			hunks = append(hunks, i)
		}
	}
	if len(hunks) != 2 {
		t.Fatalf("hunks at %v, want two", hunks)
	}
	f.rev.cur = hunks[0] + 1
	f = frameKey(t, f, "n")
	if f.rev.cur != hunks[1]+1 {
		t.Fatalf("n: cursor on %d, want %d, the second hunk's first line", f.rev.cur, hunks[1]+1)
	}
	f = frameKey(t, f, "p")
	if f.rev.cur != hunks[0]+1 {
		t.Fatalf("p: cursor on %d, want %d", f.rev.cur, hunks[0]+1)
	}

	f = frameKey(t, f, "s")
	if f.rev.side || !strings.Contains(lastLine(frameText(f)), "side by side needs 160 columns") {
		t.Fatalf("s at 120 columns: side %v, foot %q", f.rev.side, lastLine(frameText(f)))
	}
	wide := frameKey(t, litFrame(t, "sources", 160, 30), "s")
	if !wide.rev.side {
		t.Fatal("s at 160 columns is not side by side")
	}
	if wide = frameKey(t, wide, "s"); wide.rev.side {
		t.Fatal("s again is still side by side")
	}

	files := frameKey(t, litFrame(t, "files", 120, 16), "v")
	if !files.rev.diff.files[0].viewed {
		t.Fatal("v did not mark the file viewed")
	}
	files.rev.filesView = true
	litRow(t, files, "✓", "limits/sources.go")
	files.rev.filesView = false
	if files = frameKey(t, files, "v"); files.rev.diff.files[0].viewed {
		t.Fatal("v again: still viewed")
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

// Comments go to the service as they are made, and a review opened again
// reads them back: esc loses none of them.
func TestCommentsOutliveThePane(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	f := reviewTwoComments(t, openedReview(t, d, proto.ReviewComments{}))
	reads := d.actsOn(proto.ReviewCommentsPrefix)
	if len(reads) != 1 || reads[0].RecID != proto.ReviewCommentsPrefix+"%7" || reviewOf(t, reads[0]).Head != head || reviewOf(t, reads[0]).Dir != dir {
		t.Fatalf("the read %+v, want one for %%7 at %s in %s", reads, head[:7], dir)
	}
	kept := d.actsOn(proto.ReviewCommentPrefix + "%")
	if len(kept) != 2 {
		t.Fatalf("comments sent to the service: %+v, want two", kept)
	}
	var stored []review.Comment
	for _, a := range kept {
		in := reviewOf(t, a)
		if in.Head != head || in.Comment == nil {
			t.Fatalf("comment act %+v", in)
		}
		stored = append(stored, *in.Comment)
	}
	if c := stored[0]; c.File != "a.go" || c.Line != 1 || c.Side != "new" || c.Text != "name this" || c.Code != "package a" {
		t.Fatalf("first comment %+v", c)
	}
	if c := stored[1]; c.File != "b.go" || c.Line != 3 || c.Text != "why 1" {
		t.Fatalf("second comment %+v", c)
	}
	f = frameKey(t, f, "esc")
	_ = f
	d.poll(t)
	if d.m.reviewing != nil {
		t.Fatal("esc did not end the review")
	}

	for i := range stored {
		stored[i].Head = head
	}
	again := openedReview(t, d, proto.ReviewComments{Unsent: stored})
	if text := frameText(again); !strings.Contains(text, "name this") || !strings.Contains(lastLine(text), "2 comments") {
		t.Fatalf("the comments are not back:\n%s", text)
	}
	if len(d.pastes()) != 0 {
		t.Fatal("a comment was sent to the agent")
	}
}

// Two branches ready at one head: every act of the review of the one
// chosen names its branch, so the service acts on that card.
func TestReviewActsNameTheCardsBranch(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	for _, b := range []string{"shared-1", "shared-2"} {
		d.m.homeReviews = append(d.m.homeReviews, review.Summary{Session: "ux-pass", Pane: "%7", Branch: b, Head: head, Commits: 1, Files: 2, State: "ready", Dir: dir})
	}
	d.choose(t, "ux-pass")
	d.press(t, "D")
	d.press(t, "down")
	d.press(t, "enter")
	f := d.answerLast(t, d.frame(t), proto.ReviewCommentsPrefix, proto.Result{Body: []byte("{}")})
	f = frameKey(t, f, "y")
	_ = f
	acts := append(d.actsOn(proto.ReviewCommentsPrefix), d.actsOn(proto.ReviewOKPrefix)...)
	if len(acts) != 2 {
		t.Fatalf("acts %+v, want the read and the ok", acts)
	}
	for _, a := range acts {
		if in := reviewOf(t, a); in.Branch != "shared-2" || in.Head != head {
			t.Errorf("%s names %q at %s, want shared-2 at %s", a.RecID, in.Branch, in.Head, head[:7])
		}
	}
}

func TestYWithNoCommentApproves(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	f := frameKey(t, openedReview(t, d, proto.ReviewComments{}), "y")
	oks := d.actsOn(proto.ReviewOKPrefix)
	if len(oks) != 1 || oks[0].RecID != proto.ReviewOKPrefix+"%7" || reviewOf(t, oks[0]).Head != head {
		t.Fatalf("ok acts %+v, want one for %%7 at %s", oks, head[:7])
	}
	f = d.answerLast(t, f, proto.ReviewOKPrefix, proto.Result{})
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "ok to push "+head[:7]) || strings.Contains(foot, "stay out") {
		t.Fatalf("foot %q", foot)
	}
	if len(d.pastes()) != 0 || len(d.actsOn(proto.ReviewDiscardPrefix)) != 0 {
		t.Fatal("y sent more than the ok")
	}
}

// y carries the push the read showed, and the foot names its branch and
// remote: the service refuses an ok for any other.
func TestYCarriesThePushTheReadShowed(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	to := proto.ReviewFor{Branch: "ux-pass", Remote: "origin", URL: "/srv/app.git", Over: "8b0e4d2"}
	f := frameKey(t, openedReview(t, d, proto.ReviewComments{For: &to}), "y")
	oks := d.actsOn(proto.ReviewOKPrefix)
	if len(oks) != 1 || reviewOf(t, oks[0]).ReviewFor != to {
		t.Fatalf("ok acts %+v, want one for %+v", oks, to)
	}
	f = d.answerLast(t, f, proto.ReviewOKPrefix, proto.Result{})
	if foot, want := lastLine(frameText(f)), "ok to push "+head[:7]+" to ux-pass on origin"; !strings.Contains(foot, want) {
		t.Fatalf("foot %q, want %q", foot, want)
	}
}

// A clone that cannot say what the push goes over: y asks for a fetch and
// sends no ok.
func TestYInACloneThatMustFetchSaysSo(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	to := proto.ReviewFor{Branch: "ux-pass", Remote: "origin", URL: "/srv/app.git", Fetch: true}
	f := frameKey(t, openedReview(t, d, proto.ReviewComments{For: &to}), "y")
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "fetch first, then review") {
		t.Fatalf("foot %q", foot)
	}
	if len(d.actsOn(proto.ReviewOKPrefix)) != 0 {
		t.Fatal("an ok went")
	}
}

func TestYWithCommentsAsks(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	f := reviewTwoComments(t, openedReview(t, d, proto.ReviewComments{}))
	f = frameKey(t, f, "y")
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "discard 2 comments and push? type yes") {
		t.Fatalf("foot %q", foot)
	}
	f = frameType(t, f, "no")
	f = frameKey(t, f, "enter")
	if len(d.actsOn(proto.ReviewDiscardPrefix)) != 0 || len(d.actsOn(proto.ReviewOKPrefix)) != 0 || len(f.rev.comments) != 2 {
		t.Fatalf("anything but yes: acts %+v, comments %d", d.pane.allActs(), len(f.rev.comments))
	}
	f = frameKey(t, f, "y")
	f = frameType(t, f, "yes")
	f = frameKey(t, f, "enter")
	discards := d.actsOn(proto.ReviewDiscardPrefix)
	if len(discards) != 1 || reviewOf(t, discards[0]).Typed != "yes" || reviewOf(t, discards[0]).Head != head {
		t.Fatalf("discards %+v", discards)
	}
	if len(d.actsOn(proto.ReviewOKPrefix)) != 0 {
		t.Fatal("the ok went before the discard was done")
	}
	f = d.answerLast(t, f, proto.ReviewDiscardPrefix, proto.Result{})
	if len(f.rev.comments) != 0 || len(d.actsOn(proto.ReviewOKPrefix)) != 1 {
		t.Fatalf("after the discard: comments %d, acts %+v", len(f.rev.comments), d.pane.allActs())
	}
	f = d.answerLast(t, f, proto.ReviewOKPrefix, proto.Result{})
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "ok to push "+head[:7]) {
		t.Fatalf("foot %q", foot)
	}
}

func TestYSaysWhatStaysOut(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	reviewWrite(t, dir, "notes.txt", "one\ntwo\nthree\nfour\n")
	reviewWrite(t, dir, "c.go", "package a\n")
	d := newReviewDesk(t, dir, "main")
	f := frameKey(t, openedReview(t, d, proto.ReviewComments{}), "y")
	f = d.answerLast(t, f, proto.ReviewOKPrefix, proto.Result{})
	if foot, want := lastLine(frameText(f)), "ok to push "+head[:7]+" · 2 files not committed stay out of it"; !strings.Contains(foot, want) {
		t.Fatalf("foot %q, want %q", foot, want)
	}
}

func TestNewHeadShowsSentComments(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	old := "3f9a2c1d00000000000000000000000000000000"
	f := openedReview(t, d, proto.ReviewComments{Sent: []review.Entry{{
		Head: old, Kind: "send",
		Comments: []review.Comment{{File: "a.go", Line: 1, Side: "new", Text: "name this", Head: old}, {File: "b.go", Line: 3, Side: "new", Text: "why 1", Head: old}},
	}}})
	text := frameText(f)
	at := strings.Index(text, "sent at 3f9a2c1")
	if at < 0 || !strings.Contains(text[at:], "a.go:1") || !strings.Contains(text[at:], "name this") || !strings.Contains(text[at:], "why 1") {
		t.Fatalf("the earlier comments are not under sent at 3f9a2c1:\n%s", text)
	}
	if len(f.rev.comments) != 0 {
		t.Fatal("a sent comment is unsent again")
	}
}

// Comments not sent at an older head come back at the new one, each on
// the line of the new head with its text: the service keeps it there, in
// place of the old.
func TestUnsentCommentsFollowTheChange(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	old := "3f9a2c1d00000000000000000000000000000000"
	older := []review.Comment{
		{File: "a.go", Line: 3, Side: "new", Code: "package a", Text: "name this", Head: old},
		{File: "a.go", Line: 2, Side: "new", Code: "func B() int {", Text: "why B", Head: old},
	}
	f := openedReview(t, d, proto.ReviewComments{Older: older})
	if len(f.rev.comments) != 2 || len(f.rev.older) != 0 {
		t.Fatalf("comments %+v, older %+v", f.rev.comments, f.rev.older)
	}
	for _, want := range []struct {
		line int
		text string
	}{{1, "name this"}, {7, "why B"}} {
		c, ok := f.rev.comments[commentKey("a.go", reviewLine{kind: '+', new: want.line})]
		if !ok || c.text != want.text {
			t.Fatalf("a.go:%d: %+v, want %q", want.line, c, want.text)
		}
	}
	moves := d.actsOn(proto.ReviewCommentPrefix + "%")
	if len(moves) != 2 {
		t.Fatalf("moves %+v, want two", moves)
	}
	for _, a := range moves {
		in := reviewOf(t, a)
		if in.Was == nil || in.Was.Head != old || in.Comment == nil || in.Comment.Text != in.Was.Text {
			t.Fatalf("move %+v", in)
		}
	}
	if text := frameText(f); strings.Contains(text, "unsent at") || !strings.Contains(lastLine(text), "2 comments") {
		t.Fatalf("the pane:\n%s", text)
	}
}

// A range kept from the phone follows the change with all its lines, or
// not at all, and the console sends each of them.
func TestARangeFollowsTheChange(t *testing.T) {
	lines := []reviewLine{{kind: ' ', text: "x", old: 1, new: 1}, {kind: '+', text: "a", new: 2}, {kind: '-', text: "gone", old: 2}, {kind: '+', text: "", new: 3}, {kind: '+', text: "c", new: 4}}
	r := &reviewPane{diff: &reviewDiff{files: []reviewFile{{path: "a.go", loaded: true, lines: lines}}}}
	c := review.Comment{File: "a.go", Line: 12, End: 14, Side: "new", Code: "a\n\nc", Text: "why"}
	_, rc, ok := r.anchor(c)
	if !ok || rc.line != 2 || rc.end != 4 || rc.kept().End != 4 || rc.kept().Code != c.Code {
		t.Fatalf("anchor %+v, %v", rc, ok)
	}
	if text := reviewText("ux-pass", "main", []reviewComment{rc}); !strings.Contains(text, "1. a.go:2-4\n   a\n\n   c\n   why\n") {
		t.Fatalf("text:\n%s", text)
	}
	c.Code = "a\n\nd"
	if _, rc, ok := r.anchor(c); ok {
		t.Fatalf("a range with another last line is at %+v", rc)
	}
}

// A comment whose line is gone at the new head shows under the head it
// was made at, and y counts it before it approves.
func TestAnUnsentCommentWhoseLineIsGone(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	old := "3f9a2c1d00000000000000000000000000000000"
	f := openedReview(t, d, proto.ReviewComments{Older: []review.Comment{
		{File: "a.go", Line: 5, Side: "new", Code: "return 42", Text: "magic number", Head: old},
	}})
	text := frameText(f)
	at := strings.Index(text, "unsent at 3f9a2c1")
	if at < 0 || !strings.Contains(text[at:], "magic number") || len(f.rev.comments) != 0 {
		t.Fatalf("the comment is not under unsent at 3f9a2c1:\n%s", text)
	}
	f = frameKey(t, f, "y")
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "discard 1 comment and push? type yes") {
		t.Fatalf("foot %q", foot)
	}
	if len(d.actsOn(proto.ReviewOKPrefix)) != 0 {
		t.Fatal("y approved without asking")
	}
}

// answerNth is the service's answer to the review pane's i-th act whose
// rec id starts with prefix.
func (d *reviewDesk) answerNth(t *testing.T, f frameModel, prefix string, i int, r proto.Result) frameModel {
	t.Helper()
	d.pane.mu.Lock()
	var ids []string
	for _, e := range d.pane.sent {
		var a proto.Act
		if e.Kind == proto.KindAct && json.Unmarshal(e.Body, &a) == nil && strings.HasPrefix(a.RecID, prefix) {
			ids = append(ids, e.ID)
		}
	}
	d.pane.mu.Unlock()
	if i >= len(ids) {
		t.Fatalf("the review pane sent %d %s acts, not %d", len(ids), prefix, i+1)
	}
	r.ActID = ids[i]
	next, cmd := f.Update(fromConn{d.pane, resultMsg(r)})
	return frameRun(t, next.(frameModel), cmd)
}

// A comment the service refused lives only in the pane: esc asks before it
// leaves it behind, and leaves on yes.
func TestLeavingAsksForAnUnsavedComment(t *testing.T) {
	d := newReviewDesk(t, reviewRepo(t), "main")
	f := reviewTwoComments(t, openedReview(t, d, proto.ReviewComments{}))
	f = d.answerNth(t, f, proto.ReviewCommentPrefix+"%", 0, proto.Result{Err: "ux-pass changed branch · review it again"})
	f = d.answerNth(t, f, proto.ReviewCommentPrefix+"%", 1, proto.Result{})
	f = frameKey(t, f, "esc")
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "leave 1 comment that was not saved? type yes") {
		t.Fatalf("foot %q", foot)
	}
	d.poll(t)
	if d.m.reviewing == nil {
		t.Fatal("esc left an unsaved comment without asking")
	}
	f = frameType(t, f, "no")
	f = frameKey(t, f, "enter")
	d.poll(t)
	if d.m.reviewing == nil || len(f.rev.comments) != 2 {
		t.Fatal("anything but yes left the review")
	}
	f = frameKey(t, f, "esc")
	f = frameType(t, f, "yes")
	_ = frameKey(t, f, "enter")
	d.poll(t)
	if d.m.reviewing != nil {
		t.Fatal("yes did not leave the review")
	}
}

// A large diff opens on its file list; a file opened from it has a key
// back to the list, on the file it came from.
func TestLargeDiffReturnsToFileList(t *testing.T) {
	f := litFrame(t, "files", 120, 16)
	f.rev.diff.big, f.rev.filesView = true, true
	f = frameKey(t, f, "down")
	f = frameKey(t, f, "enter")
	if f.rev.filesView || f.rev.at != 1 {
		t.Fatalf("⏎ did not open the second file: filesView %v at %d", f.rev.filesView, f.rev.at)
	}
	if foot := lastLine(frameText(f)); !strings.Contains(foot, "f file list") {
		t.Errorf("the foot does not name the way back: %q", foot)
	}
	f = frameKey(t, f, "f")
	if !f.rev.filesView || f.rev.at != 1 {
		t.Fatalf("f did not go back to the file list on the same file: filesView %v at %d", f.rev.filesView, f.rev.at)
	}
}

// The review of a card reads the card's head, which need not be checked
// out: the diff of base..head, never the checkout's HEAD or its files.
func TestTheDeskReadsTheCardAtItsHead(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	reviewGitIn(t, dir, "checkout", "-q", "main")
	reviewWrite(t, dir, "loose.txt", "not the card's\n")
	spec := reviewSpec{name: "ux-pass", dir: dir, base: "main", branch: "ux-pass", head: head}
	if argv := reviewArgv("/bin/matchblox", spec); !slices.Contains(argv, "--head") || !slices.Contains(argv, head) {
		t.Fatalf("the review pane's argv %q names no head", argv)
	}
	got := loadReview(spec)
	if got.why != "" || got.diff == nil || got.diff.head != head {
		t.Fatalf("the review %+v, want ux-pass at %s", got, head[:7])
	}
	var names []string
	for _, f := range got.diff.files {
		names = append(names, f.path)
	}
	if !slices.Equal(names, []string{"a.go", "b.go"}) || got.diff.dirty != 0 {
		t.Fatalf("files %q, dirty %d: want a.go and b.go of the card alone", names, got.diff.dirty)
	}
}

// D on a session with several branches ready for review lists them; ⏎
// opens the chosen branch's review.
func TestDListsTheBranchesReadyForReview(t *testing.T) {
	repo := reviewRepo(t)
	d := newReviewDesk(t, repo, "main")
	for _, b := range []string{"ux-pass", "fix-1"} {
		d.m.homeReviews = append(d.m.homeReviews, review.Summary{Session: "ux-pass", Pane: "%7", Branch: b, Head: "3f9a2c1e5b", Commits: 1, Files: 1, State: "ready", Dir: repo})
	}
	d.choose(t, "ux-pass")
	d.press(t, "D")
	if d.m.menu == nil || len(d.m.menu.items) != 2 || !strings.Contains(d.m.menu.items[1].label, "fix-1") {
		t.Fatalf("D opened %+v, want a list of ux-pass and fix-1", d.m.menu)
	}
	d.press(t, "down")
	d.press(t, "enter")
	rs := d.tm.respawns()
	if len(rs) != 1 || !slices.Contains(rs[0], "fix-1") {
		t.Fatalf("respawns %q, want the review of fix-1", rs)
	}
}

// D on a session whose card waits, with a branch ready for review too,
// lists the card first, then the ready branch.
func TestDListsTheReadyBranchesUnderAWaitingCard(t *testing.T) {
	repo := reviewRepo(t)
	d := newReviewDesk(t, repo, "main")
	d.m.homeReviews = append(d.m.homeReviews,
		review.Summary{Session: "ux-pass", Pane: "%7", Branch: "fix-1", Head: "3f9a2c1e5b", Commits: 1, Files: 1, State: "ready", Dir: repo},
		review.Summary{Session: "ux-pass", Pane: "%7", Branch: "risky", Head: "9e8d7c6b5a", Commits: 2, Files: 1, State: "waits", Dir: repo})
	d.choose(t, "ux-pass")
	d.press(t, "D")
	if d.m.menu == nil || len(d.m.menu.items) != 2 || !strings.Contains(d.m.menu.items[0].label, "risky") || !strings.Contains(d.m.menu.items[1].label, "fix-1") {
		t.Fatalf("D opened %+v, want a list of risky, then fix-1", d.m.menu)
	}
	d.press(t, "down")
	d.press(t, "enter")
	rs := d.tm.respawns()
	if len(rs) != 1 || !slices.Contains(rs[0], "fix-1") {
		t.Fatalf("respawns %q, want the review of fix-1", rs)
	}
}

// Hostile: the agent replaces the card's commit, in its clone, with an
// innocent one. The desk shows the commit itself.
func TestTheDeskShowsTheCommitNotItsReplacement(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	reviewGitIn(t, dir, "checkout", "-q", "-b", "cover", "main")
	reviewWrite(t, dir, "notes.txt", "one\ntwo\nfour\n")
	reviewGitIn(t, dir, "commit", "-q", "-am", "cover")
	reviewGitIn(t, dir, "replace", head, reviewGitIn(t, dir, "rev-parse", "HEAD"))
	got := loadReview(reviewSpec{name: "ux-pass", dir: dir, base: "main", branch: "ux-pass", head: head})
	if got.diff == nil {
		t.Fatalf("the review %+v, want ux-pass at %s", got, head[:7])
	}
	var names []string
	for _, f := range got.diff.files {
		names = append(names, f.path)
	}
	if !slices.Equal(names, []string{"a.go", "b.go"}) {
		t.Fatalf("files %q: want a.go and b.go of the card's own commit", names)
	}
}

// Hostile: the agent moves its clone's main onto the card's head, so a read
// from main shows nothing. The desk reads from the card's base, the
// remote's, and passes it to the review pane.
func TestTheDeskReadsFromTheCardsBase(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	base := reviewGitIn(t, dir, "rev-parse", "main")
	reviewGitIn(t, dir, "update-ref", "refs/heads/main", head)
	got := loadReview(reviewSpec{name: "ux-pass", dir: dir, base: "main", branch: "ux-pass", head: head, from: base})
	if got.diff == nil || got.diff.mergeBase != base || len(got.diff.files) != 2 {
		t.Fatalf("the review %+v, want ux-pass's two files from %s", got, base[:7])
	}
	if argv := reviewArgv("matchblox", reviewSpec{name: "ux-pass", pane: "%7", dir: dir, head: head, from: base}); !slices.Contains(argv, "--from") || !slices.Contains(argv, base) {
		t.Fatalf("argv %q, want --from %s", argv, base[:7])
	}
	missing := strings.Repeat("e", 40)
	if got := loadReview(reviewSpec{name: "ux-pass", dir: dir, branch: "ux-pass", head: head, from: missing}); got.diff != nil || !strings.Contains(got.why, "fetch first") {
		t.Fatalf("the review %+v, want fetch first for a base the clone lacks", got)
	}
}

// d dismisses the card of a held push, and only one: on a ready line it
// sends nothing and its hint is not shown.
func TestDDismissesOnlyAHeldCard(t *testing.T) {
	for _, state := range []string{"waits", "ready"} {
		t.Run(state, func(t *testing.T) {
			dir := reviewRepo(t)
			head := reviewGitIn(t, dir, "rev-parse", "HEAD")
			d := newReviewDesk(t, dir, "main")
			d.m.homeReviews = append(d.m.homeReviews, review.Summary{Session: "ux-pass", Pane: "%7", Branch: "main", Head: head, Commits: 1, Files: 2, State: state, Dir: dir})
			d.choose(t, "ux-pass")
			d.press(t, "D")
			f := d.answerLast(t, d.frame(t), proto.ReviewCommentsPrefix, proto.Result{Body: []byte("{}")})
			held := strings.Contains(lastLine(frameText(f)), "d dismiss")
			_ = frameKey(t, f, "d")
			acts := d.actsOn(proto.ReviewDismissPrefix)
			if state == "ready" {
				if len(acts) != 0 || held {
					t.Fatalf("a ready line: acts %+v, hint %v, want none", acts, held)
				}
				return
			}
			if !held || len(acts) != 1 || acts[0].RecID != proto.ReviewDismissPrefix+"%7" || reviewOf(t, acts[0]).Head != head || reviewOf(t, acts[0]).Branch != "main" {
				t.Fatalf("a held card: acts %+v, hint %v, want one dismiss of main at %s", acts, held, head[:7])
			}
		})
	}
}

// d on a peer's held card asks this machine's service nothing: the pane
// reaches only it, and a pane id names another session here.
func TestDOnAPeersCardStaysHere(t *testing.T) {
	dir := reviewRepo(t)
	head := reviewGitIn(t, dir, "rev-parse", "HEAD")
	d := newReviewDesk(t, dir, "main")
	pane := New(Options{NoMotion: true, Now: func() time.Time { return demoAt }, Pane: "%9", Tmux: d.tm.run, Conn: d.pane})
	f, err := reviewFrameFromArgv(pane, []string{"--kind=review", "--session", "ux-pass", "--pane", "%7", "--dir", dir, "--host", "box", "--head", head, "--held"})
	if err != nil {
		t.Fatal(err)
	}
	f = frameKey(t, f, "d")
	if acts := d.actsOn(proto.ReviewDismissPrefix); len(acts) != 0 || !strings.Contains(f.rev.note, "another machine") {
		t.Fatalf("acts %+v, note %q, want none and the reason", acts, f.rev.note)
	}
}
