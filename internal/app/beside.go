package app

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
)

// Beside mode: the console's tmux window holds the list and the agent
// beside it, and on a desk of 100 columns a header and a bar. The console
// draws the list only; tmux draws the agent.

// besideMsg is the agent pane the split opened, or why it did not.
type besideMsg struct {
	pane   string
	err    error
	notice string // first-start desk notice; "" when silent
	framed bool   // the four-pane frame opened or was adopted
}

// besideSizeMsg is the window's size, as the window changed.
type besideSizeMsg struct{ w, h int }

var paneID = regexp.MustCompile(`^%\d+$`)

// hexOf is c as a tmux colour.
func hexOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// besideCmd splits the window once, at the start.
func (m Model) besideCmd() tea.Cmd {
	run, mx := m.tmuxRun(), m.multiplexer()
	if !m.opt.Beside || run == nil {
		return nil
	}
	console, accent, self := m.opt.Pane, hexOf(m.st.theme.Accent), m.opt.Self
	pocket, framed := m.onPocket(), m.deskFrame
	return func() tea.Msg {
		w, _ := windowSize(run, console)
		return openDesk(mx, run, deskOpen{
			console: console, accent: accent, self: self,
			listW: listWide, windowW: w, pocket: pocket, framed: framed,
		})
	}
}

// splitBeside opens the agent pane beside the console's, listW columns
// left to the list, and names it in the window.
func splitBeside(mx mux.Mux, run func(args ...string) (string, error), console, accent string, listW, windowW int) (string, error) {
	pane, err := mx.Beside(console, remote.BesidePercent(listW, windowW), remote.BesideShell())
	if err != nil {
		return "", err
	}
	if _, err := run(remote.BesideArgv(console, pane, accent)[1:]...); err != nil {
		return "", err
	}
	return pane, nil
}

// keptPane is the agent pane an earlier console left in this window, when it
// still exists; a console that restarts keeps it. "" when there is none.
func keptPane(run func(args ...string) (string, error), console string) string {
	out, err := run("show-option", "-wqv", "-t", console, sample.BesideOption)
	pane := strings.TrimSpace(out)
	if err != nil || !livePane(run, pane) {
		return ""
	}
	return pane
}

// livePane: tmux does not say that pane is gone. A tmux that does not
// answer in time (a busy machine) says nothing: the pane counts as live,
// because a second agent pane split beside a live one stays with no
// console to close it.
func livePane(run func(args ...string) (string, error), pane string) bool {
	if !paneID.MatchString(pane) {
		return false
	}
	if got, err := run("display", "-p", "-t", pane, "#{pane_id}"); err == nil && strings.TrimSpace(got) == pane {
		return true
	}
	all, err := run("list-panes", "-a", "-F", "#{pane_id}")
	return err != nil || slices.Contains(strings.Fields(all), pane)
}

// windowSize is the console window's width and height; 0 for what tmux
// does not say.
func windowSize(run func(args ...string) (string, error), pane string) (w, h int) {
	out, err := run("display", "-p", "-t", pane, "#{window_width} #{window_height}")
	if err != nil {
		return 0, 0
	}
	f := strings.Fields(out)
	if len(f) > 0 {
		w, _ = strconv.Atoi(f[0])
	}
	if len(f) > 1 {
		h, _ = strconv.Atoi(f[1])
	}
	return w, h
}

// sizeCmd follows the window: the pane in use zoomed where the agent would
// be too narrow beside the list, else both, the list at its width.
func (m Model) sizeCmd(paneW int) tea.Cmd {
	run := m.tmuxRun()
	if m.beside == "" || run == nil {
		return nil
	}
	console, framed := m.opt.Pane, m.deskFrame
	return func() tea.Msg {
		w, h := windowSize(run, console)
		if w == 0 {
			w = paneW
		}
		if m.boxZoom || m.lendsWindow() && !m.onePaneAt(w, h) { // the box or the animation keeps the window
			return besideSizeMsg{w, h}
		}
		if m.onePaneAt(w, h) {
			_, _ = run(remote.ZoomArgv(inUse(run, console), true)[1:]...)
			return besideSizeMsg{w, h}
		}
		// A resize ends a zoom, so it runs only where the window is not one.
		_, _ = run(remote.ZoomArgv(console, false)[1:]...)
		_, _ = run(remote.ListWidthArgv(console, m.listWidth(w, h))[1:]...)
		if framed {
			keepFrameRows(run, console)
		}
		return besideSizeMsg{w, h}
	}
}

// boxOpen: a box asks over the screen, centred: a consent, the launch
// sheet, a form or the ssh prompt. The row menu is not one: it stays by
// its row.
func (m Model) boxOpen() bool {
	return m.consenting() || m.sheet != nil || m.form != nil || m.asking()
}

// lendsWindow: the list's pane takes the whole window, so that what it
// shows centres in the window, not in the sidebar: a box, Machine or the
// accounts, what a part of the foot opened, the start screen, or the
// pairing page's knock and opening.
func (m Model) lendsWindow() bool {
	return m.boxOpen() || m.deskPlace() || m.cogSheet != nil || m.accountSheet != nil || m.splashing() || m.pair.owns()
}

// deskPlace: the tips, a setup step, a host's trouble or the room is open,
// and the agent has a pane of its own in the chat's place.
func (m Model) deskPlace() bool {
	return m.beside != "" && m.sidePlace != placeChat && m.sideActive()
}

// boxBackMsg is the agent pane's screen as the box opened.
type boxBackMsg []string

// boxZoomed lends the window to a box, or to an animation, beside the
// agent: the list's pane zooms, and the box centres over the whole window,
// not in the list's columns. The agent's screen shows dim beside the list
// behind a box. As the box closes, the window goes back to both panes.
func (m Model) boxZoomed() (Model, tea.Cmd) {
	run := m.tmuxRun()
	if m.beside == "" || run == nil || m.lendsWindow() == m.boxZoom {
		return m, nil
	}
	if !m.boxZoom && m.winW > 0 && m.onePaneAt(m.winW, m.winH) { // one pane has the window already
		return m, nil
	}
	m.boxZoom = !m.boxZoom
	if !m.boxZoom {
		m.boxBack = nil
		return m, m.sizeCmd(m.width)
	}
	console, agent := m.opt.Pane, m.beside
	return m, func() tea.Msg {
		out, _ := run(remote.CaptureArgv(agent)[1:]...)
		_, _ = run(remote.ZoomArgv(console, true)[1:]...)
		return boxBackMsg(strings.Split(out, "\n"))
	}
}

// agentBack is the agent's screen behind a box, w by h from the body's
// first row, dim.
func (m Model) agentBack(w, h int) []string {
	out := make([]string, h)
	for i := range out {
		l := ""
		if r := i + 3; r < len(m.boxBack) { // the body starts under the header, the tabs and a hairline
			l = ansi.Truncate(ansi.Strip(m.boxBack[r]), w, "")
		}
		out[i] = m.st.faint.Render(l + strings.Repeat(" ", w-lipgloss.Width(l)))
	}
	return out
}

// inUse is the pane of the console's window that has the keys; the
// console when tmux does not say.
func inUse(run func(args ...string) (string, error), console string) string {
	out, err := run("list-panes", "-t", console, "-F", "#{?pane_active,#{pane_id},}")
	if pane := strings.TrimSpace(out); err == nil && paneID.MatchString(pane) {
		return pane
	}
	return console
}

// listWidth is the list pane's width in a window of w by h.
func (m Model) listWidth(w, h int) int {
	if layout(w, m.windowRows(h)) == Wide {
		return listWide
	}
	return listMedium
}

// onePaneAt: a window of w by h shows one pane at a time. The window's shape
// decides, never the list pane's: beside the list that pane is a narrow
// part of the window, upright on any screen, and a zoom would change it.
func (m Model) onePaneAt(w, h int) bool {
	rows := m.windowRows(h)
	return w-listMedium-1 < chatMin || m.onPocket() && (portrait(w, rows) || layout(w, rows) == Narrow)
}

// windowRows is h, or the list pane's rows where tmux did not say: the two
// are as tall, side by side.
func (m Model) windowRows(h int) int {
	if h > 0 {
		return h
	}
	return m.shapeRows()
}

// besideMode: the agent has a pane beside the list, or the console makes
// one at its start.
func (m Model) besideMode() bool {
	return m.beside != "" || m.opt.Beside && m.tmuxRun() != nil
}

// shownMsg is the end of a choice: the agent pane it used, and why the
// view did not start.
type shownMsg struct {
	agent      string // the agent pane, made again where it was gone
	host, pane string // the session shown
	name       string
	err        error
	chain      *chainView // the chain view it opened
	chainOff   bool       // it closed the window's chain view
	skipped    []string   // the members a chain view left out: in the console's own window
	preview    bool       // a look: the keys stayed with the list
	focused    bool       // ⏎ on the session shown: no view started
	ended      bool       // focused, but the view had ended: it shows again
}

// giveKeys records that the owner gave this session the keys. The service
// writes KeysAt; the console only sends keys:<session-id>.
func (m *Model) giveKeys(s sample.Session) tea.Cmd {
	m.noteGave(s)
	if s.SessionID == "" {
		return nil
	}
	return m.sendTo(s.Host, proto.Act{RecID: proto.KeysPrefix + s.SessionID})
}

// showChosen shows the session the list chooses in the agent pane.
func (m Model) showChosen() (tea.Model, tea.Cmd) {
	s, ok := m.sideChosen()
	switch {
	case ok && m.chainPlace(s) >= 0:
		return m, tea.Batch(m.giveKeys(s), m.selectPane(m.chain.panes[m.chainPlace(s)]))
	case !ok && m.chosenSide().waits():
		return m, m.notice(m.noRowWhy())
	case !ok:
		return m, m.notice("no session to show · " + m.keys.main.New.Help().Key + " starts one")
	case s.Pane == "":
		said := m.sayError(noPane(s.Name))
		return m, said
	case m.besideShows == m.shownKey(s.Host, s.Pane) && !m.showing:
		name := m.besideName(m.besideShows.host, s.Pane)
		next, cmd := m.startShow(action{label: "show " + name, beside: true, focus: true, pane: s.Pane, host: m.besideShows.host})
		return next, tea.Batch(m.giveKeys(s), cmd)
	}
	keys := m.giveKeys(s)
	next, cmd := m.showBeside(s.Host, s.Pane)
	return next, tea.Batch(keys, cmd)
}

// shownKey is the key m.besideShows has for host's pane.
func (m Model) shownKey(host, pane string) paneKey {
	return paneKey{cmp.Or(host, m.opt.Host), pane}
}

// previewRest is how long the list rests on a row before the agent pane
// shows it: a run of ↑↓ shows only the row it stops on.
var previewRest = 150 * time.Millisecond

// previewMsg is the end of a rest after the list's move seq.
type previewMsg struct{ seq int }

// previewSoon shows the chosen session once the list rests.
func (m *Model) previewSoon() tea.Cmd {
	if !m.besideMode() {
		return nil
	}
	m.previewSeq++
	seq := m.previewSeq
	return tea.Tick(previewRest, func(time.Time) tea.Msg { return previewMsg{seq} })
}

// look shows the session the list rests on in the agent pane, and the
// keys stay with the list. A look never asks: a host whose stoker asks to
// take over, and a peer the builder did not yet let a view run on, show it
// on ⏎ only. One pane and a chain view show no look either.
func (m Model) look(msg previewMsg) (tea.Model, tea.Cmd) {
	s, ok := m.sideChosen()
	host := cmp.Or(s.Host, m.opt.Host)
	if m.reviewing != nil { // a review has the agent seat: a look never takes it
		return m, nil
	}
	if msg.seq != m.previewSeq || !ok || s.Pane == "" || m.chain != nil || !m.besideMode() ||
		m.onePaneAt(m.winW, m.winH) || m.besideShows == m.shownKey(host, s.Pane) || m.takeOverOn(host) ||
		host != "" && !m.viewed[host] {
		return m, nil
	}
	name := m.besideName(host, s.Pane)
	return m.viewsOn(&action{label: "show " + name, beside: true, preview: true, pane: s.Pane, host: host}, name, []string{s.Pane})
}

// viewing: pane runs a view still, its tmux client or its ssh; an ended
// view waits in its shell for a key.
func viewing(mx mux.Mux, run func(args ...string) (string, error), pane string) bool {
	out, err := run("display", "-p", "-t", pane, "#{pane_current_command}")
	cmd := strings.TrimSpace(out)
	return err == nil && (cmd == mx.ViewCmd() || cmd == "ssh")
}

// showBeside is goIntoAsking for the agent pane: on a host the stoker
// drives the take-over question comes first, and a peer's consent box.
func (m Model) showBeside(host, pane string) (tea.Model, tea.Cmd) {
	if h := cmp.Or(host, m.opt.Host); m.takeOverOn(h) {
		m.held, m.heldOn, m.flash = func(m Model) (tea.Model, tea.Cmd) { return m.besideOn(host, pane) }, h, ""
		return m, nil
	}
	return m.besideOn(host, pane)
}

// besideOn runs the view of host's pane in the agent pane: this machine's
// at once, a peer's after its consent box.
func (m Model) besideOn(host, pane string) (tea.Model, tea.Cmd) {
	host = cmp.Or(host, m.opt.Host)
	name := m.besideName(host, pane)
	return m.viewsOn(&action{label: "show " + name, beside: true, pane: pane, host: host}, name, []string{pane})
}

// viewsOn runs a with a view of each of a.host's panes, what naming them
// in a refusal: this machine's at once, a peer's after one consent box for
// all of them.
func (m Model) viewsOn(a *action, what string, panes []string) (tea.Model, tea.Cmd) {
	host := a.host
	if host != "" {
		b, steps := a, [][]string(nil)
		for _, pane := range panes {
			_, ssh, next := m.peerJump(remote.Jump{Host: host, Pane: pane, View: true}, a)
			if ssh == nil && a.preview {
				return m, nil
			}
			if ssh == nil {
				return m.runInto(next)
			}
			b = next
			steps = append(steps, remote.PeerViewArgv(m.besideName(host, pane), ssh))
		}
		// In words: a view's ssh line holds every key it binds on the host.
		b.steps, b.say, b.nav, b.remote = steps, "Show "+what+" from "+host+": ssh "+host+" shows it beside the list", true, true
		if a.preview {
			return m.startShow(*b)
		}
		return m.runInto(b)
	}
	if m.opt.Socket == "" {
		said := m.sayError(what + " is not shown: the console does not know its tmux socket ($TMUX names none); " + m.keys.main.Jump.Help().Key + " opens it")
		return m, said
	}
	for _, pane := range panes {
		name := m.besideName(host, pane)
		j := remote.Jump{Pane: pane, Prefix: m.prefix(), ID: m.jumpID(), Outer: true}
		if !remote.ViewAllowed(j, name, m.opt.Socket) {
			said := m.sayError("refused: " + name + " is not shown: its pane, its name or the tmux socket " + m.opt.Socket + " is not one a view takes")
			return m, said
		}
		a.steps = append(a.steps, remote.ViewArgv(j, name, m.opt.Socket))
	}
	return m.runInto(a)
}

// besideName is the name the list shows for host's pane; the pane id when the
// list has none, or a name a view cannot print.
func (m Model) besideName(host, pane string) string {
	for _, s := range m.all.sessions {
		if name := m.cardName(s); cmp.Or(s.Host, m.opt.Host) == host && s.Pane == pane && remote.ViewNameAllowed(name) {
			return name
		}
	}
	return pane
}

// startShow runs a choice in the agent pane, one at a time: a choice made
// while one runs waits, and a later one takes its place.
func (m Model) startShow(a action) (Model, tea.Cmd) {
	m.reviewing = nil           // the seat shows an agent view again: a review is over
	if m.showing || m.closing { // a close acts on the panes a show respawns
		m.showNext = &a
		return m, nil
	}
	cmd := m.besideRun(a)
	m.showing = cmd != nil
	return m, cmd
}

// errOwnWindow: the chosen pane is in the console's window, and a view of
// it would show the view itself.
var errOwnWindow = errors.New("in the console's own window")

// sameWindow: tmux has pane in the console's window.
func sameWindow(run func(args ...string) (string, error), console, pane string) bool {
	here, err := run("display", "-p", "-t", console, "#{window_id}")
	if err != nil {
		return false
	}
	there, err := run("display", "-p", "-t", pane, "#{window_id}")
	return err == nil && strings.TrimSpace(there) == strings.TrimSpace(here)
}

// besideRun respawns the agent pane with a's view off the update loop, and
// gives it the keys. Where the agent pane is gone it is made again first.
// Where one pane shows, the agent's is zoomed. A chain view it replaces
// closes first; a chain's views split the agent pane.
func (m Model) besideRun(a action) tea.Cmd {
	run, mx := m.tmuxRun(), m.multiplexer()
	if a.focus && run != nil {
		agent := m.beside
		return func() tea.Msg {
			msg := shownMsg{agent: agent, host: a.host, pane: a.pane, name: m.besideName(a.host, a.pane), focused: true}
			if !viewing(mx, run, agent) {
				msg.ended = true
				return msg
			}
			if _, err := run("select-pane", "-Z", "-t", agent); err != nil {
				msg.err = err
			}
			return msg
		}
	}
	if run == nil || !a.closing && (len(a.steps) == 0 || len(a.steps) > 1 && len(a.chain) != len(a.steps)) {
		return nil
	}
	console, accent, agent, winW, winH, name := m.opt.Pane, hexOf(m.st.theme.Accent), m.beside, m.winW, m.winH, m.besideName(a.host, a.pane)
	names := make([]string, len(a.chain))
	for i, k := range a.chain {
		names[i] = m.besideName(a.host, k.pane)
	}
	return func() tea.Msg {
		msg := shownMsg{agent: agent, host: a.host, pane: a.pane, name: name, preview: a.preview}
		if a.closing {
			endChain(run, console, cmp.Or(a.keep, agent))
			msg.chainOff = true
			if a.keep != "" && a.keep != agent {
				if _, err := run(remote.BesideArgv(console, a.keep, accent)[1:]...); err != nil {
					msg.err = err
					return msg
				}
				msg.agent = a.keep
			}
			closeStrays(run, console)
			return msg
		}
		steps, on := a.steps, a.chain
		if !a.remote && len(on) > 0 {
			steps, on = nil, nil
			for i, k := range a.chain {
				if sameWindow(run, console, k.pane) {
					msg.skipped = append(msg.skipped, names[i])
					continue
				}
				steps, on = append(steps, a.steps[i]), append(on, k)
			}
			if len(on) == 0 {
				msg.err = errOwnWindow
				return msg
			}
		} else if !a.remote && sameWindow(run, console, a.pane) {
			msg.err = errOwnWindow
			return msg
		}
		w, h := windowSize(run, console)
		if w == 0 {
			w, h = winW, winH
		}
		if !livePane(run, agent) {
			pane, err := splitBeside(mx, run, console, accent, m.listWidth(w, h), w)
			if err != nil {
				msg.err = fmt.Errorf("the agent pane did not open: %w", err)
				return msg
			}
			msg.agent = pane
		}
		msg.chainOff = endChain(run, console, msg.agent)
		closeStrays(run, console)
		if len(on) > 0 {
			chain, err := showChain(run, msg.agent, steps, on)
			if err != nil {
				msg.chainOff = endChain(run, console, msg.agent) || msg.chainOff
				msg.err = err
				return msg
			}
			msg.chain = chain
		} else if _, err := run(append([]string{"respawn-pane", "-k", "-t", msg.agent, "--"}, steps[0]...)...); err != nil {
			msg.err = err
			return msg
		}
		if a.preview {
			return msg
		}
		writeMode(run, console, "AGENT")
		// -Z keeps a zoom: a zoomed list hands it to the agent.
		if _, err := run("select-pane", "-Z", "-t", msg.agent); err != nil {
			msg.err = err
			return msg
		}
		if m.onePaneAt(w, h) {
			_, _ = run(remote.ZoomArgv(msg.agent, true)[1:]...)
		}
		return msg
	}
}

// showChain runs the chain's views in agent and the panes split from it,
// one member of on each.
func showChain(run func(args ...string) (string, error), agent string, views [][]string, on []paneKey) (*chainView, error) {
	out, err := run(remote.ChainArgv(agent, views)[1:]...)
	if err != nil {
		return nil, err
	}
	c := &chainView{on: on, panes: make([]string, len(on))}
	c.panes[0] = agent
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		i, pane, _ := strings.Cut(l, " ")
		if n, err := strconv.Atoi(i); err == nil && n > 0 && n < len(on) && paneID.MatchString(pane) {
			c.panes[n] = pane
		}
	}
	if slices.Contains(c.panes, "") {
		return nil, fmt.Errorf("tmux answered %q", out)
	}
	return c, nil
}

// endChain kills the panes of the window's chain view but keep, and
// forgets the view. It tells whether there was one.
func endChain(run func(args ...string) (string, error), console, keep string) bool {
	out, err := run("show-option", "-wqv", "-t", console, sample.ChainOption)
	panes := strings.Fields(out)
	if err != nil || len(panes) == 0 {
		return false
	}
	for _, p := range panes {
		if p != keep && paneID.MatchString(p) {
			_, _ = run("kill-pane", "-t", p)
		}
	}
	_, _ = run("set-option", "-wu", "-t", console, sample.ChainOption)
	return true
}

// closeStrays closes each view and placeholder pane in the console's window
// that the window no longer names: a tmux command that ran past its time
// on a busy machine leaves one behind (#688). A stray view's nested client
// keeps sizing its agent's window to its pane, down to one column, so each
// window a stray showed gets the size of its own clients back. An agent's
// pane runs neither script, so it never closes here. When tmux does not
// say which panes the window names, nothing closes.
func closeStrays(run func(args ...string) (string, error), console string) {
	named, err := run("display", "-p", "-t", console, "#{"+sample.BesideOption+"} #{"+sample.ChainOption+"} #{"+sample.HeaderOption+"} #{"+sample.BarOption+"}")
	if err != nil {
		return
	}
	keep := append(strings.Fields(named), console)
	panes, err := run("list-panes", "-t", console, "-F", "#{pane_id}\t#{pane_tty}\t#{pane_start_command}")
	if err != nil {
		return
	}
	clients, _ := run("list-clients", "-F", "#{client_tty}\t#{window_id}")
	var windows []string
	for _, line := range strings.Split(strings.TrimSpace(panes), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) < 3 || slices.Contains(keep, f[0]) || !strings.Contains(f[2], remote.ViewMark) && !strings.Contains(f[2], remote.BesideMark) {
			continue
		}
		for _, c := range strings.Split(clients, "\n") {
			if tty, win, ok := strings.Cut(strings.TrimSpace(c), "\t"); ok && tty == f[1] && !slices.Contains(windows, win) {
				windows = append(windows, win)
			}
		}
		_, _ = run("kill-pane", "-t", f[0])
	}
	for _, win := range windows {
		refit(run, win)
	}
}

// refit gives win the size of the clients that show it, where nothing set
// its window-size. resize-window sets window-size to manual, so the same
// command list unsets it: a timeout between two calls would leave it set for
// good. A window a phone or a copy sized keeps its own.
func refit(run func(args ...string) (string, error), win string) {
	if size, err := run("show-options", "-wqv", "-t", win, "window-size"); err != nil || strings.TrimSpace(size) != "" {
		return
	}
	_, _ = run("resize-window", "-A", "-t", win, ";", "set-option", "-wu", "-t", win, "window-size")
}

// besideShown takes the end of a choice: the agent pane stays current, and a
// view that did not start says why.
func (m Model) besideShown(msg shownMsg) (tea.Model, tea.Cmd) {
	if msg.agent != "" {
		m.beside = msg.agent
	}
	if msg.chainOff {
		m.chain = nil
	}
	if msg.chain != nil {
		m.chain = msg.chain
	}
	m.showing = false
	switch {
	case msg.ended:
		m.besideShows = paneKey{}
	case msg.focused:
	case msg.err != nil || msg.chainOff && msg.chain == nil:
		m.besideShows = paneKey{}
	case msg.chain != nil:
		m.besideShows = paneKey{}
	default:
		m.besideShows = m.shownKey(msg.host, msg.pane)
	}
	if next := m.showNext; next != nil { // this choice is not the latest: it says nothing
		m.showNext = nil
		return m.startShow(*next)
	}
	if msg.ended {
		return m.showBeside(msg.host, msg.pane)
	}
	switch {
	case errors.Is(msg.err, errOwnWindow):
		said := m.say(msg.name + " is in the console's own window: " + m.keys.main.Jump.Help().Key + " opens it")
		return m, said
	case msg.err != nil:
		said := m.sayError(msg.name + " is not shown: " + msg.err.Error())
		return m, said
	case len(msg.skipped) > 0:
		m.sayError("not shown, in the console's own window: " + strings.Join(msg.skipped, ", "))
	}
	if msg.preview {
		return m, nil
	}
	if msg.chain == nil {
		return m, m.tookOver(msg.host, msg.pane)
	}
	var took []tea.Cmd
	for _, k := range msg.chain.on {
		took = append(took, m.tookOver(msg.host, k.pane))
	}
	return m, tea.Batch(took...)
}

// chainMost is the most members a chain view shows: 4 leave each agent
// 60 × 15 or more on a 16-inch laptop.
const chainMost = 4

// chainView is a chain's members on screen beside the list: on[i] shows in
// panes[i], and panes[0] is the agent pane.
type chainView struct {
	on    []paneKey
	panes []string
}

// chainPlace is the place of s in the chain view; -1 where it is not on
// screen.
func (m Model) chainPlace(s sample.Session) int {
	if m.chain == nil || !m.besideMode() {
		return -1
	}
	return slices.Index(m.chain.on, paneOf(s))
}

// chainToggle is g beside the list: it opens the chosen row's chain view,
// or closes the one open.
func (m Model) chainToggle(s sample.Session, ok bool) (tea.Model, tea.Cmd) {
	if m.chain != nil {
		return m.closeChainBeside()
	}
	k, in := m.chainKeyOf(s)
	switch {
	case !ok:
		return m, m.notice(m.noRowWhy())
	case !in || k.isOne():
		return m, m.notice(s.Name + " is in no chain")
	}
	return m.chainBeside(k)
}

// chainBeside shows up to chainMost members of chain k that run in tmux,
// in the list's order, one pane each beside the list.
func (m Model) chainBeside(k chainKey) (tea.Model, tea.Cmd) {
	at := map[paneKey]sample.Session{}
	for _, s := range m.sideSessions() {
		at[paneOf(s)] = s
	}
	var on []paneKey
	for _, p := range m.sideOrder() {
		s, ok := at[p]
		if in, member := m.chainKeyOf(s); ok && member && in == k && s.Pane != "" && len(on) < chainMost {
			on = append(on, p)
		}
	}
	name := m.chainLabel(k)
	if len(on) == 0 {
		said := m.sayError(name + " is not shown: no member runs in tmux")
		return m, said
	}
	if h := cmp.Or(k.host, m.opt.Host); m.takeOverOn(h) {
		m.held, m.heldOn, m.flash = func(m Model) (tea.Model, tea.Cmd) { return m.chainOn(k.host, name, on) }, h, ""
		return m, nil
	}
	return m.chainOn(k.host, name, on)
}

// chainOn runs the chain view of host's members on.
func (m Model) chainOn(host, name string, on []paneKey) (tea.Model, tea.Cmd) {
	host = cmp.Or(host, m.opt.Host)
	panes := make([]string, len(on))
	for i, k := range on {
		panes[i] = k.pane
	}
	return m.viewsOn(&action{label: "show " + name, beside: true, pane: panes[0], host: host, chain: on}, name, panes)
}

// closeChainBeside closes the chain view: one agent pane shows again, the
// chosen row's. A member on screen keeps its pane; another row shows as ⏎
// shows it.
func (m Model) closeChainBeside() (tea.Model, tea.Cmd) {
	a := action{label: "close the chain view", beside: true, closing: true}
	if s, ok := m.sideChosen(); ok {
		switch i := m.chainPlace(s); {
		case i > 0:
			a.keep = m.chain.panes[i]
		case i < 0 && s.Pane != "":
			return m.showChosen()
		}
	}
	return m.startShow(a)
}

// What prefix x says where it closes nothing.
const (
	listStays   = "The list stays open. Ctrl+C in the list quits matchblox."
	noView      = "This pane shows no agent's view, so it stays. tmux's kill-pane closes it."
	notHere     = "That pane is not in the console's window. Nothing closed."
	viewOpens   = "A view is opening, so nothing closed. Try again when it shows."
	closing     = "A pane is closing, so nothing else closed. Try again when it is closed."
	noBeside    = "This console shows no agent pane beside the list. Nothing closed."
	noShow      = "The agent pane shows no agent yet. Nothing closed."
	reviewWaits = "review did not open: a pane is closing. Try again when it is closed."
)

// reviewStays is what prefix x on the review's pane says: the review holds
// comments not yet sent.
func (m Model) reviewStays() string {
	return "The review stays open. " + m.keys.main.Back.Help().Key + " in the review leaves it."
}

// closedMsg is the end of a prefix x. done is the list's side of the
// close, once tmux closed the pane; said is why nothing closed.
type closedMsg struct {
	done func(*Model)
	said string
	err  error
}

// closePane is prefix x on pane in the console's window: it closes that
// view and no agent. A chain keeps its other views; its agent pane goes to
// the next member. The agent pane of one view, or of a chain of one, shows
// the start text again. A pane that shows no view stays.
func (m Model) closePane(pane string) (tea.Model, tea.Cmd) {
	run := m.tmuxRun()
	switch {
	case run == nil || !m.besideMode():
		return m, m.notice(noBeside)
	case pane == m.opt.Pane:
		return m, m.notice(listStays)
	case m.reviewing != nil && pane == m.beside:
		return m, m.notice(m.reviewStays())
	case m.showing || m.showNext != nil: // the view's end would name the pane again
		return m, m.notice(viewOpens)
	case m.closing: // each close writes the chain it saw
		return m, m.notice(closing)
	}
	console, accent := m.opt.Pane, hexOf(m.st.theme.Accent)
	if i := m.chainPaneAt(pane); i >= 0 && len(m.chain.panes) > 1 {
		on := slices.Delete(slices.Clone(m.chain.on), i, i+1)
		panes := slices.Delete(slices.Clone(m.chain.panes), i, i+1)
		var before, undo [][]string
		if i == 0 {
			before = [][]string{remote.BesideArgv(console, panes[0], accent)[1:]}
			undo = [][]string{remote.BesideArgv(console, pane, accent)[1:]}
		}
		after := []string{"set-option", "-w", "-t", console, sample.ChainOption, strings.Join(panes, " ")}
		if len(on) == 1 {
			after = []string{"set-option", "-wu", "-t", console, sample.ChainOption}
		}
		m.closing = true
		return m, closeRun(run, before, []string{"kill-pane", "-t", pane}, after, undo, func(m *Model) {
			if i == 0 {
				m.beside = panes[0]
			}
			if len(on) == 1 {
				m.chain, m.besideShows = nil, m.shownKey(on[0].host, on[0].pane)
			} else {
				m.chain = &chainView{on: on, panes: panes}
			}
		})
	}
	if pane == m.beside {
		var after []string
		if m.chain != nil {
			after = []string{"set-option", "-wu", "-t", console, sample.ChainOption}
		}
		respawn := append([]string{"respawn-pane", "-k", "-t", pane, "--"}, remote.BesideShell()...)
		m.closing = true
		closing := closeRun(run, nil, respawn, after, nil, func(m *Model) {
			m.chain, m.besideShows = nil, paneKey{}
		})
		if m.chain != nil || m.besideShows != (paneKey{}) {
			return m, closing
		}
		return m, func() tea.Msg { // a restarted list does not know the view it kept
			start, err := run("display", "-p", "-t", pane, "#{pane_start_command}")
			if err != nil {
				return closedMsg{err: err}
			}
			if !strings.Contains(start, remote.ViewMark) {
				return closedMsg{said: noShow}
			}
			return closing()
		}
	}
	if name := m.agentNamedIn(pane); name != "" {
		return m, m.notice(name + " runs in this pane, so it stays. Only a view closes.")
	}
	m.closing = true
	return m, func() tea.Msg {
		for _, name := range []string{sample.HeaderOption, sample.BarOption} {
			out, err := run("show-option", "-wqv", "-t", console, name)
			if err != nil {
				return closedMsg{err: err}
			}
			if strings.TrimSpace(out) == pane {
				return closedMsg{said: listStays}
			}
		}
		if !sameWindow(run, console, pane) {
			return closedMsg{said: notHere}
		}
		start, err := run("display", "-p", "-t", pane, "#{pane_start_command}")
		if err != nil {
			return closedMsg{err: err}
		}
		if !strings.Contains(start, remote.ViewMark) { // a builder's own ssh or tmux is no view
			return closedMsg{said: noView}
		}
		if _, err := run("kill-pane", "-t", pane); err != nil {
			return closedMsg{err: err}
		}
		return closedMsg{done: func(*Model) {}}
	}
}

// closeRun runs a close off the update loop: before names the panes that
// stay, act closes the pane, after writes the window's chain. Where act
// fails, undo puts back what before changed, and the list keeps the pane.
func closeRun(run func(args ...string) (string, error), before [][]string, act, after []string, undo [][]string, done func(*Model)) tea.Cmd {
	return func() tea.Msg {
		for _, step := range before {
			if _, err := run(step...); err != nil {
				return closedMsg{err: err}
			}
		}
		if _, err := run(act...); err != nil {
			for _, step := range undo {
				_, _ = run(step...)
			}
			return closedMsg{err: err}
		}
		if after != nil {
			if _, err := run(after...); err != nil {
				return closedMsg{done: done, err: fmt.Errorf("tmux did not keep the window's chain: %w", err)}
			}
		}
		return closedMsg{done: done}
	}
}

// agentNamedIn is the name of this machine's agent that runs in pane, or "".
func (m Model) agentNamedIn(pane string) string {
	for _, s := range m.all.sessions {
		if s.Pane == pane && (s.Host == "" || s.Host == m.opt.Host) {
			return s.Name
		}
	}
	return ""
}

// chainPaneAt is pane's place in the chain view; -1 where it shows none.
func (m Model) chainPaneAt(pane string) int {
	if m.chain == nil {
		return -1
	}
	return slices.Index(m.chain.panes, pane)
}

// closed takes the end of a prefix x. tmux unzooms a window as its zoomed
// pane closes, so the window's shape is set again.
// A show chosen during the close runs after it.
func (m Model) closed(msg closedMsg) (tea.Model, tea.Cmd) {
	m.closing = false
	var said, size tea.Cmd
	switch {
	case msg.done == nil && msg.err != nil:
		said = m.sayError("the pane did not close: " + msg.err.Error())
	case msg.done == nil:
		said = m.notice(msg.said)
	default:
		msg.done(&m)
		if msg.err != nil {
			said = m.sayError("the pane closed, but " + msg.err.Error())
		}
		size = m.sizeCmd(m.width)
	}
	var show tea.Cmd
	if next := m.showNext; next != nil && !m.showing {
		m.showNext = nil
		m, show = m.startShow(*next)
	}
	return m, tea.Batch(said, size, show)
}

// selectPane gives pane the keys.
func (m Model) selectPane(pane string) tea.Cmd {
	run := m.tmuxRun()
	if run == nil {
		return nil
	}
	return func() tea.Msg {
		_, _ = run("select-pane", "-Z", "-t", pane)
		return nil
	}
}

// endBeside ends the agent pane and a chain view's with the console, so the
// next matchblox attaches to the list, not to an agent with none. tmux's
// hook (panes.BesideHookArgv) does the same when the console crashes.
func endBeside(o Options) {
	run := Model{opt: o}.tmuxRun()
	if !o.Beside || run == nil {
		return
	}
	agent := keptPane(run, o.Pane)
	header := liveOption(run, o.Pane, sample.HeaderOption)
	bar := liveOption(run, o.Pane, sample.BarOption)
	endChain(run, o.Pane, agent)
	for _, pane := range []string{agent, header, bar} {
		if pane != "" {
			_, _ = run("kill-pane", "-t", pane)
		}
	}
	for _, opt := range []string{sample.BesideOption, sample.ConsoleOption, sample.HeaderOption, sample.BarOption, sample.ModeOption, sample.SpaceOption, sample.CogOption, sample.FootOption, sample.ReviewOption} {
		_, _ = run("set-option", "-wu", "-t", o.Pane, opt)
	}
}
