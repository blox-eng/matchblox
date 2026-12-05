package service

import (
	"context"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// A step that auto mode blocks gets one retry in manual mode, where the
// builder answers it as a normal prompt; then the pane goes back to auto
// mode (#609). Keys go only to a pane of the builder's own tmux server,
// never while a person types in it, and never through bypass permissions.

// autoOffLine is what the Needs-you item of a pane stuck out of auto mode
// says: the footer it reads now, and the fix.
func autoOffLine(mode string) string {
	now := "no mode"
	if mode != "" {
		now = said.ModeFooter(mode)
	}
	return "Auto mode did not come back after a retry: the footer reads " + now +
		". Press Shift+Tab in this pane until it reads auto mode on."
}

var (
	// retryDeadline bounds one switch: its presses and its reads. The hook
	// waits retryTimeout, a little longer, so a reply and its give-up both
	// reach it.
	retryDeadline = 2500 * time.Millisecond
	// modePoll is how often a switch reads the footer after a press.
	modePoll = 50 * time.Millisecond
)

// autoOffRecheck is how often the footers of panes stuck out of auto mode
// are read again, while there is one.
const autoOffRecheck = 10 * time.Second

// maxModePresses is the most Shift+Tab presses one switch sends. Claude
// Code's cycle has 4 modes; a fifth one can join it.
const maxModePresses = 6

// openRetry is the one retry a pane has open.
type openRetry struct {
	session, hash string
	at            time.Time
}

// stuckPane is a pane a restore left out of auto mode: its session, and
// the mode matchblox left it in.
type stuckPane struct{ session, mode string }

// retryState is what the retries of the builder's panes hold. Its own
// lock: a switch takes up to retryDeadline and must not hold s.mu.
type retryState struct {
	mu       sync.Mutex
	open     map[string]openRetry       // pane -> its open retry
	retried  map[string]map[string]bool // session -> the hashes retried in its turn
	stuck    map[string]stuckPane       // panes out of auto mode, with an auto-off item
	ticking  bool                       // a recheck of the stuck panes is due
	pressing map[string]bool            // panes a switch sends keys to now: one switch a pane
	every    time.Duration              // the recheck's interval: autoOffRecheck when 0
}

// PermissionDenied takes a call that auto mode blocked: it switches the
// pane to manual mode and says if the agent may retry the call. A block
// while the pane has a retry open closes that retry and gets none.
func (s *Service) PermissionDenied(ctx context.Context, ev hooks.Event) bool {
	if !s.builderPane(ev) {
		return false
	}
	if _, open := s.openRetry(ev.Pane); open {
		s.closeRetry(ctx, ev.Pane)
		return false
	}
	if s.wasRetried(ev.SessionID, ev.InputHash) || !s.keysWelcome(ev.Pane) || s.paneMode(ev.Pane) != said.ModeAuto {
		return false
	}
	if !s.switchMode(ctx, ev.Pane, said.ModeManual) {
		s.restoreAuto(ctx, ev.SessionID, ev.Pane)
		return false
	}
	r := &s.retry
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open == nil {
		r.open, r.retried = map[string]openRetry{}, map[string]map[string]bool{}
	}
	r.open[ev.Pane] = openRetry{session: ev.SessionID, hash: ev.InputHash, at: s.now()}
	if r.retried[ev.SessionID] == nil {
		r.retried[ev.SessionID] = map[string]bool{}
	}
	r.retried[ev.SessionID][ev.InputHash] = true
	return true
}

// retryEvent takes every hook event. The end of the retried call, or of
// the turn, closes the pane's retry; a Stop starts a new turn, in which a
// call blocked before may be retried again; any event of a stuck pane
// reads its footer again. The keys go in the background: Hook must not
// wait for them.
func (s *Service) retryEvent(ev hooks.Event) {
	r := &s.retry
	r.mu.Lock()
	if ev.Name == "Stop" {
		delete(r.retried, ev.SessionID)
	}
	open, ok := r.open[ev.Pane]
	ends := ok && (ev.Name == "Stop" || (ev.Name == "PostToolUse" || ev.Name == "PostToolUseFailure") && ev.InputHash == open.hash)
	_, isStuck := r.stuck[ev.Pane]
	r.mu.Unlock()
	if ends {
		go s.closeRetry(context.Background(), ev.Pane)
	}
	if isStuck {
		go s.recheckAutoOff()
	}
}

// closeRetry closes the pane's open retry and brings the pane back to
// auto mode.
func (s *Service) closeRetry(ctx context.Context, pane string) {
	r := &s.retry
	r.mu.Lock()
	open, ok := r.open[pane]
	delete(r.open, pane)
	r.mu.Unlock()
	if ok {
		s.restoreAuto(ctx, open.session, pane)
	}
}

// restoreAuto brings the pane back to auto mode, or puts the session's
// auto-off item in the queue.
func (s *Service) restoreAuto(ctx context.Context, session, pane string) {
	if s.switchMode(ctx, pane, said.ModeAuto) {
		return
	}
	mode := s.paneMode(pane)
	s.mu.Lock()
	s.queue.SetAutoOff(session, pane, autoOffLine(mode), s.now())
	s.mergeQueue()
	s.mu.Unlock()
	s.broadcast()
	r := &s.retry
	r.mu.Lock()
	if r.stuck == nil {
		r.stuck = map[string]stuckPane{}
	}
	if mode == "" {
		mode = said.ModeManual // a prompt hides the footer: the retry left manual mode
	}
	r.stuck[pane] = stuckPane{session: session, mode: mode}
	r.mu.Unlock()
	s.armAutoOff()
}

// armAutoOff starts the next recheck of the stuck panes, unless one is due.
func (s *Service) armAutoOff() {
	r := &s.retry
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ticking || len(r.stuck) == 0 {
		return
	}
	r.ticking = true
	every := r.every
	if every == 0 {
		every = autoOffRecheck
	}
	time.AfterFunc(every, func() {
		r.mu.Lock()
		r.ticking = false
		r.mu.Unlock()
		s.recheckAutoOff()
		s.armAutoOff()
	})
}

// recheckAutoOff reads the footer of each stuck pane again. A pane in auto
// mode loses its item. A pane whose footer reads another mode than the one
// matchblox left was set by a person: matchblox lets it be and drops the
// item. A pane that still reads matchblox's mode is pressed back to auto,
// only while its session is idle: between turns no prompt can open under
// the keys.
func (s *Service) recheckAutoOff() {
	r := &s.retry
	r.mu.Lock()
	stuck := make(map[string]stuckPane, len(r.stuck))
	for pane, sp := range r.stuck {
		stuck[pane] = sp
	}
	r.mu.Unlock()
	var done []string
	for pane, sp := range stuck {
		screen, ok := s.mux().Screens([]string{pane})[pane]
		mode := said.Mode(screen)
		switch {
		case !ok: // the pane is gone: the queue drops its session
		case mode == said.ModeAuto:
		case mode != "" && mode != sp.mode:
		case mode == sp.mode && s.idleIn(pane) && s.switchMode(context.Background(), pane, said.ModeAuto):
		default:
			continue // a prompt, a turn, or a person: the next recheck
		}
		r.mu.Lock()
		delete(r.stuck, pane)
		r.mu.Unlock()
		if ok {
			done = append(done, sp.session)
		}
	}
	if len(done) == 0 {
		return
	}
	s.mu.Lock()
	for _, session := range done {
		s.queue.ClearAutoOff(session)
	}
	s.mergeQueue()
	s.mu.Unlock()
	s.broadcast()
}

// idleIn tells if the sampler sees the session in pane idle, with no
// approval menu: no turn runs that could open a prompt.
func (s *Service) idleIn(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.cur.Sessions {
		if ss.Pane == pane {
			return ss.Status == "idle" && !ss.Busy && !ss.Permits
		}
	}
	return false
}

func (s *Service) openRetry(pane string) (openRetry, bool) {
	r := &s.retry
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.open[pane]
	return o, ok
}

func (s *Service) wasRetried(session, hash string) bool {
	r := &s.retry
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.retried[session][hash]
}

// builderPane tells if the event's pane is a tmux pane of the builder's
// own server: pane ids repeat across servers, and keys go by id.
func (s *Service) builderPane(ev hooks.Event) bool {
	if ev.Pane == "" || ev.Socket != sample.SocketPath("default") {
		return false
	}
	server, _ := sample.SplitPane(ev.Pane)
	return server == ""
}

// keysWelcome tells if keys may reach the pane now: it is not in copy mode
// and no person typed in it lately (peerWait's checks, not its busy one:
// a pane at a block is always busy).
func (s *Service) keysWelcome(pane string) bool {
	if mode, err := s.mux().InMode(pane); err != nil || mode {
		return false
	}
	at := s.mux().TypedAt(pane)
	return at.IsZero() || s.now().Sub(at) >= personTypes
}

// safeToPress tells if a Shift+Tab in the pane changes only its mode: no
// person types in it, it is not in copy mode, and it shows no prompt or
// question, where Shift+Tab picks an answer ("Yes, and always allow").
func (s *Service) safeToPress(pane string) bool {
	if !s.keysWelcome(pane) {
		return false
	}
	screen, ok := s.mux().Screens([]string{pane})[pane]
	if !ok {
		return false
	}
	_, kind := said.Screen(screen)
	return kind != said.Permits && kind != said.Asks
}

func (s *Service) paneMode(pane string) string {
	screen, ok := s.mux().Screens([]string{pane})[pane]
	if !ok {
		return ""
	}
	return said.Mode(screen)
}

// switchMode presses Shift+Tab in the pane until its footer reads want,
// within maxModePresses and retryDeadline. A footer that reads bypass
// permissions on the way stops a switch to any mode but auto.
func (s *Service) switchMode(ctx context.Context, pane, want string) bool {
	r := &s.retry
	r.mu.Lock()
	if r.pressing[pane] {
		r.mu.Unlock()
		return false
	}
	if r.pressing == nil {
		r.pressing = map[string]bool{}
	}
	r.pressing[pane] = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pressing, pane)
		r.mu.Unlock()
	}()
	deadline := time.Now().Add(retryDeadline)
	mode := s.paneMode(pane)
	for range maxModePresses {
		if mode == want {
			return true
		}
		if mode == said.ModeBypass && want != said.ModeAuto {
			return false
		}
		if !s.safeToPress(pane) {
			return false
		}
		res := s.Actions.Do(context.WithoutCancel(ctx), advice.Action{Label: "auto mode retry", Steps: [][]string{s.mux().Keys(pane, "BTab")}}, "")
		if res.Err != "" || len(res.Ran) == 0 {
			return false
		}
		was := mode
		for mode == was && time.Now().Before(deadline) {
			time.Sleep(modePoll)
			mode = s.paneMode(pane)
		}
		if mode == was {
			return false
		}
	}
	return mode == want
}
