package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/memkill"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// memRecoverPrefix is the act of the list's b on a pane: memory recover
// off or on for its conversation.
const memRecoverPrefix = "memrecover:"

// logSkew is how much earlier than the sample's read a log record of the
// end may be stamped: the log and the sampler read different clocks.
const logSkew = 2 * time.Second

// killWindow is how long a kill counts toward max_per_hour, and how long
// a kill intent waits for its end.
const killWindow = time.Hour

// memState is what the service knows of the kills it recovers, by
// conversation. Under mu.
type memState struct {
	// busy are the conversations whose end matchblox reads or reopens
	// now: one at a time.
	busy map[string]bool
	// judged is the last end that matchblox read for each conversation:
	// it reads each end one time.
	judged map[string]string
	// judging are the entries whose end matchblox reads now, by
	// conversation id. A chain keeps their seat until the end reads calm.
	judging map[string]recovery.Entry
	// intents are the panes ("%4") and tmux sessions ("session web") that
	// matchblox ends itself, by when: such an end is calm.
	intents map[string]time.Time
	// due are the kills that wait for their delay and for memory.
	due map[string]memKill
	// rows are the states the doc publishes.
	rows map[string]state.Recovered
	// nudges are the conversations back after a kill, to nudge once at
	// their prompt.
	nudges map[string]memKill
	// noKernel is the host's one alert that the kernel log cannot be
	// read, from the first end that found it so, for the service's run.
	noKernel *sample.Alert
}

// memKill is one kill of the record's entry e: when, and what ("memory" or
// "crash").
type memKill struct {
	e   recovery.Entry
	at  time.Time
	why string
}

// intend records, before the step runs, that matchblox ends what key names
// (a pane, or "session <name>"): that end is calm, whatever a log says
// later. undo drops it when the step did not run.
func (s *Service) intend(key string) (undo func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem.intents == nil {
		s.mem.intents = map[string]time.Time{}
	}
	s.mem.intents[key] = s.now()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.mem.intents, key)
	}
}

// memEnded hands each end to a worker that reads why it ended, never the
// sample loop. panes are the sample's: a dead one tells how its agent ended.
func (s *Service) memEnded(ended []recovery.Entry, panes []sample.Pane) {
	for _, e := range ended {
		key := conversation(e.Agent, e.ConversationID)
		end := fmt.Sprintf("%s %s %d %d", e.Pane, e.ServerPID, e.PID, e.Started.UnixNano())
		var p sample.Pane
		if i := slices.IndexFunc(panes, func(p sample.Pane) bool {
			return p.Dead && p.ID == e.Pane && p.Socket == e.Socket && p.Server == e.ServerPID
		}); i >= 0 {
			p = panes[i]
		}
		s.mu.Lock()
		if s.mem.busy[key] || s.mem.judged[key] == end {
			s.mu.Unlock()
			continue
		}
		if s.mem.busy == nil {
			s.mem.busy, s.mem.judged, s.mem.judging = map[string]bool{}, map[string]string{}, map[string]recovery.Entry{}
		}
		s.mem.judged[key] = end
		// A new end proves that what recover reopened died: the
		// conversation is not live any more.
		delete(s.reopened, key)
		delete(s.unconfirmed, key)
		if s.intendedLocked(e) {
			s.mu.Unlock()
			continue
		}
		s.mem.busy[key], s.mem.judging[e.ConversationID] = true, e
		s.mu.Unlock()
		s.memWG.Add(1)
		go func() {
			defer s.memWG.Done()
			s.judge(context.Background(), key, e, p)
			s.mu.Lock()
			delete(s.mem.busy, key)
			delete(s.mem.judging, e.ConversationID)
			s.mu.Unlock()
		}()
	}
}

// unjudgedLocked are the entries whose end is not read yet, by
// conversation id: those the worker reads now, and those the last sample
// no longer shows on a server that still runs, before the record lets
// them go. An end matchblox made itself is read already. A chain keeps
// their seat until the end reads calm. Callers hold mu.
func (s *Service) unjudgedLocked(entries []recovery.Entry, alive map[string]string) map[string]recovery.Entry {
	out := maps.Clone(s.mem.judging)
	if out == nil {
		out = map[string]recovery.Entry{}
	}
	panes := map[string]bool{}
	for _, p := range s.cur.Panes {
		panes[p.ID] = true
	}
	for _, e := range entries {
		_, quit := s.mem.intents[e.Pane]
		_, ended := s.mem.intents["session "+e.Session]
		if !e.Lost(alive) && !panes[e.Pane] && !quit && !ended {
			out[e.ConversationID] = e
		}
	}
	return out
}

// intendedLocked tells if matchblox ended e's pane or tmux session itself,
// and forgets intents older than killWindow. Callers hold mu.
func (s *Service) intendedLocked(e recovery.Entry) bool {
	calm := false
	for _, k := range []string{e.Pane, "session " + e.Session} {
		if _, ok := s.mem.intents[k]; ok {
			calm = true
			delete(s.mem.intents, k)
		}
	}
	for k, at := range s.mem.intents {
		if s.now().Sub(at) >= killWindow {
			delete(s.mem.intents, k)
		}
	}
	return calm
}

// judge reads why e's agent ended. A kill is counted and waits for its
// delay; a calm end stays ended. p is its dead pane (zero: the pane is
// gone).
func (s *Service) judge(ctx context.Context, key string, e recovery.Entry, p sample.Pane) {
	if s.hostStopping(ctx) {
		return
	}
	cfg := s.RecoverConf
	kill, oom, err := s.MemKill.Cause(ctx, memkill.End{Unit: e.Unit, PID: e.PID, Children: e.Children, Started: e.Started, Since: e.AliveAt().Add(-logSkew), Until: s.now().Add(2 * time.Second)})
	// 0 and 130 (Ctrl+C) are the person's own ends.
	crash := p.Dead && (p.DeadSignal != 0 || p.DeadStatus != 0 && p.DeadStatus != 130)
	// tmux gave no status and no signal (an agent it has not reaped): how
	// it ended is not known, so it is no quit.
	untold := p.Dead && p.DeadUntold
	k := memKill{e: e, at: kill.At, why: "memory"}
	var u *memkill.Unreadable
	noKernel := errors.Is(err, memkill.ErrNoKernelLog) && errors.As(err, &u)
	if noKernel {
		s.noKernelLog(u.Fix)
	}
	switch {
	case oom && slices.Contains(cfg.Causes, "oom"):
	case crash && slices.Contains(cfg.Causes, "crash"):
		k.at, k.why = s.now(), "crash"
	case noKernel && p.DeadSignal == 0 && !untold:
		// The user journal was read: only a kernel kill could hide, and a
		// kernel kill is a signal. A gone pane or an exit status is a quit,
		// and the host's one alert says what matchblox cannot read.
		s.endedCalm(key)
		return
	case err != nil && (crash || untold || !p.Dead): // a quit (0, 130) needs no log
		e.Unjudged = true
		if s.Recovery != nil {
			if kerr := s.Recovery.Keep(e); kerr != nil {
				err = fmt.Errorf("%w (recovery record: %w)", err, kerr)
			}
		}
		s.setRow(key, e, func(r *state.Recovered) {
			r.State, r.Why, r.Killed = state.RecoverUnknown, err.Error(), s.now() // when it ended
			r.Line = memLine(*r, "", 0, 0)
		})
		return
	default:
		s.endedCalm(key)
		return
	}
	if s.Recovery != nil {
		e.Killed = k.at
		if err := s.Recovery.Keep(e); err != nil {
			s.setRow(key, e, func(r *state.Recovered) {
				r.State, r.Why, r.Killed = state.RecoverFailed, "recovery record: "+err.Error(), k.at
				r.Line = memLine(*r, k.what(), 0, 0)
			})
			return
		}
	}
	n, err := s.kills().Add(e.ConversationID, k.at, s.now())
	s.setRow(key, e, func(r *state.Recovered) {
		r.Killed = k.at
		switch {
		case err != nil:
			r.State, r.Why = state.RecoverFailed, "kill log: "+err.Error()
			r.Line = memLine(*r, k.what(), 0, 0)
		case !cfg.Auto || slices.Contains(cfg.Skip, e.Session):
			r.State, r.Why = state.RecoverMarked, "matchblox recover "+e.Session+" brings it back"
			r.Line = memLine(*r, k.what(), 0, 0)
		case s.recoverSwitchedOff(key):
			r.State, r.Why, r.Switched = state.RecoverOff, switchedOffWhy(e.Session), true
			r.Line = memLine(*r, k.what(), 0, 0)
		case n > cfg.MaxPerHour:
			r.State, r.Why = state.RecoverOff, fmt.Sprintf("%d kills in 1 hour: matchblox recover %s brings it back", n, e.Session)
			r.Line = memLine(*r, k.what(), n, 0)
		default: // the row and its line stay as they are until it reopens
			if s.mem.due == nil {
				s.mem.due = map[string]memKill{}
			}
			s.mem.due[key] = k
		}
	})
}

// endedCalm drops the back row of conversation key: what came back ended
// calmly since, so "is back" is not true any more.
func (s *Service) endedCalm(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem.rows[key].State == state.RecoverBack {
		delete(s.mem.rows, key)
		s.publishRowsLocked()
	}
}

// noKernelLog puts the host's one alert that the kernel log cannot be
// read, with fix, on the doc: once for the service's run.
func (s *Service) noKernelLog(fix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem.noKernel != nil {
		return
	}
	s.mem.noKernel = &sample.Alert{
		Key: "memkill:host:kernel-log", Level: "warn", Since: s.now(),
		Title: "matchblox cannot read the kernel log, so it cannot tell a kernel memory kill from a quit: " + strings.TrimSuffix(fix, ".") + ".",
	}
	s.publishRowsLocked()
}

// setRow changes the row of conversation key under mu, and puts the rows
// on the doc.
func (s *Service) setRow(key string, e recovery.Entry, f func(*state.Recovered)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mem.rows == nil {
		s.mem.rows = map[string]state.Recovered{}
	}
	r := s.mem.rows[key]
	r.Name, r.Pane, r.Switched = e.Session, e.Pane, false
	f(&r)
	s.mem.rows[key] = r
	s.publishRowsLocked()
}

// publishRowsLocked puts the rows on the doc, by conversation id, and
// their lines with the alerts. A recovery's alert goes after killWindow.
// Callers hold mu.
func (s *Service) publishRowsLocked() {
	s.cur.Recovered = nil
	var lines []sample.Alert
	for key, r := range s.mem.rows {
		if r.State == "" {
			continue // a kill in its delay
		}
		if s.cur.Recovered == nil {
			s.cur.Recovered = map[string]state.Recovered{}
		}
		_, id, _ := strings.Cut(key, "\x00")
		s.cur.Recovered[id] = r
		if r.Line != "" && (r.State != state.RecoverBack || s.now().Sub(r.Killed) < killWindow) {
			lines = append(lines, sample.Alert{Key: r.AlertKey(id), Level: "warn", Title: r.Line, Since: r.Killed})
		}
	}
	if s.mem.noKernel != nil {
		lines = append(lines, *s.mem.noKernel)
	}
	slices.SortFunc(lines, func(a, b sample.Alert) int { return strings.Compare(a.Key, b.Key) })
	alerts := slices.DeleteFunc(slices.Clone(s.cur.Alerts), func(a sample.Alert) bool { return strings.HasPrefix(a.Key, "memkill:") })
	s.cur.Alerts = append(alerts, lines...)
}

// memSample runs at each sample: a kill past its delay comes back when
// memory allows, and a conversation back from a kill gets its nudge when
// it first waits at its prompt. A row that waits on the builder goes once
// its conversation runs again or the recovery record lets it go; a back
// row keeps its alert for killWindow.
func (s *Service) memSample(snap sample.Snapshot) {
	cfg := s.RecoverConf
	now := s.now()
	m := snap.Machine
	type ready struct {
		x sample.Session
		k memKill
	}
	var back []memKill
	var idle []ready
	held := map[string]bool{}
	if s.Recovery != nil {
		for _, e := range s.Recovery.List() {
			held[conversation(e.Agent, e.ConversationID)] = true
		}
	}
	runs := map[string]bool{}
	for _, x := range slices.Concat(snap.Sessions, snap.Children) {
		if x.SessionID != "" {
			runs[conversation(x.Agent, x.SessionID)] = true
		}
	}
	s.mu.Lock()
	for key, r := range s.mem.rows {
		if r.State == state.RecoverBack || s.mem.busy[key] {
			continue
		}
		if runs[key] || r.State != "" && !held[key] {
			delete(s.mem.rows, key)
			delete(s.mem.due, key)
		}
	}
	for key, k := range s.mem.due {
		if now.Before(k.at.Add(cfg.Delay.Duration)) || s.mem.busy[key] {
			continue
		}
		// When matchblox cannot read the memory size (no meminfo), it
		// does not stop the recovery.
		if m.MemTotal > 0 {
			if used := 100 - int(m.MemAvail*100/m.MemTotal); used >= cfg.WaitForMemory {
				r := s.mem.rows[key]
				r.State, r.Why = state.RecoverWaiting, fmt.Sprintf("%d %% of memory is in use: it waits for less than %d %%", used, cfg.WaitForMemory)
				r.Line = memLine(r, k.what(), used, cfg.WaitForMemory)
				s.mem.rows[key] = r
				continue
			}
		}
		delete(s.mem.due, key)
		if s.recoverSwitchedOff(key) { // b turned it off in its delay
			r := s.mem.rows[key]
			r.State, r.Why, r.Switched = state.RecoverOff, switchedOffWhy(k.e.Session), true
			r.Line = memLine(r, k.what(), 0, 0)
			s.mem.rows[key] = r
			continue
		}
		s.mem.busy[key] = true
		back = append(back, k)
	}
	for key, k := range s.mem.nudges {
		i := slices.IndexFunc(snap.Sessions, func(x sample.Session) bool { return conversation(x.Agent, x.SessionID) == key })
		if i >= 0 && snap.Sessions[i].Status == "idle" {
			idle = append(idle, ready{snap.Sessions[i], k})
		}
	}
	s.publishRowsLocked()
	s.mu.Unlock()
	for _, k := range back {
		s.memWG.Add(1)
		go func() {
			defer s.memWG.Done()
			s.bringBack(context.Background(), k)
		}()
	}
	for _, r := range idle {
		if s.waitsOn(r.x.Pane, r.x) || r.x.Asks {
			continue // a dialog shows: the nudge waits for the prompt
		}
		key := conversation(r.x.Agent, r.x.SessionID)
		s.mu.Lock()
		_, due := s.mem.nudges[key]
		delete(s.mem.nudges, key)
		s.mu.Unlock()
		if !due {
			continue
		}
		s.memWG.Add(1)
		go func() {
			defer s.memWG.Done()
			s.nudge(context.Background(), r.x, r.k)
		}()
	}
}

// recoverSwitchedOff tells if the builder turned memory recover off for
// conversation key with b. Callers hold mu.
func (s *Service) recoverSwitchedOff(key string) bool {
	_, id, _ := strings.Cut(key, "\x00")
	return s.MemOff != nil && s.MemOff.Off(id)
}

// switchedOffWhy is the Why of a kill whose recover b turned off.
func switchedOffWhy(name string) string {
	return "b turned memory recover off for it: matchblox recover " + name + " brings it back"
}

// memRecover turns memory recover off or on for the conversation in pane:
// the act of the list's b.
func (s *Service) memRecover(pane string) proto.Result {
	x, ok := s.sessionAt(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	if x.SessionID == "" {
		return proto.Result{Err: x.Name + " has no conversation yet, so memory recover cannot reopen it: send it a prompt, then press b again"}
	}
	s.mu.Lock()
	if s.MemOff == nil {
		s.MemOff = &MemOff{}
	}
	off := s.MemOff
	s.mu.Unlock()
	if err := off.Toggle(x); err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.mu.Lock()
	s.cur.RecoverOff = off.IDs()
	s.mu.Unlock()
	s.broadcast()
	return proto.Result{}
}

// bringBack reopens k's conversation as matchblox recover does, in its
// dead pane when same_pane is on. When a sample shows the conversation
// running, someone brought it back first, and the row goes. When it only
// counts as live because recover reopened it within reopenedFor, it tries
// again at the next sample.
func (s *Service) bringBack(ctx context.Context, k memKill) {
	key := conversation(k.e.Agent, k.e.ConversationID)
	res := s.reopen(ctx, proto.Recover{Conversations: []string{k.e.ConversationID}}, true, s.RecoverConf.SamePane)
	st, why, id := reopenedAs(res, k.e.Agent)
	// A /clear just before the end makes recover resume the id the agent
	// recorded last: the nudge and the running check follow that one.
	resumed := conversation(k.e.Agent, id)
	if st == proto.RecoverLive {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.mem.busy, key)
		if slices.ContainsFunc(s.cur.Sessions, func(x sample.Session) bool { return conversation(x.Agent, x.SessionID) == resumed }) {
			delete(s.mem.rows, key)
			s.publishRowsLocked()
		} else {
			s.mem.due[key] = k
		}
		return
	}
	s.setRow(key, k.e, func(r *state.Recovered) {
		r.State, r.Why = st, why
		if st == state.RecoverBack {
			r.Count++
			if s.RecoverConf.Nudge != "" {
				if s.mem.nudges == nil {
					s.mem.nudges = map[string]memKill{}
				}
				s.mem.nudges[resumed] = k
			}
		}
		r.Line = memLine(*r, k.what(), 0, 0)
		delete(s.mem.busy, key)
	})
}

// reopenedAs is the row state of agent's conversation after a reopen
// answered res, its Why, and the conversation id recover resumed. A
// failure always says why. proto.RecoverLive: an agent runs it already, or
// recover reopened it within reopenedFor.
func reopenedAs(res proto.Result, agent string) (st, why, id string) {
	i := slices.IndexFunc(res.Recover, func(r proto.Recovered) bool { return r.Agent == agent })
	switch {
	case res.Err != "":
		return state.RecoverFailed, res.Err, ""
	case i < 0:
		return state.RecoverFailed, "the recovery record no longer holds it", ""
	}
	switch r := res.Recover[i]; {
	case r.State == proto.RecoverReopened:
		return state.RecoverBack, "", r.Conversation
	case r.State == proto.RecoverLive:
		return proto.RecoverLive, "", r.Conversation
	case r.Why == "":
		return state.RecoverFailed, "recover answered " + r.State + ": run matchblox recover " + r.Name, r.Conversation
	default:
		return state.RecoverFailed, r.Why, r.Conversation
	}
}

// nudge types the nudge line, with the kill's time, into x's pane: the
// message guard holds, so it never answers a prompt.
func (s *Service) nudge(ctx context.Context, x sample.Session, k memKill) {
	at := k.at.Local().Format("15:04")
	line := fmt.Sprintf("matchblox opened this conversation again: the OS killed it for memory at %s. %s", at, s.RecoverConf.Nudge)
	if k.why == "crash" {
		line = fmt.Sprintf("matchblox opened this conversation again: it crashed at %s. %s", at, s.RecoverConf.Nudge)
	}
	release := s.holdPane(x.Pane)
	defer release()
	_ = s.Actions.Do(ctx, messageAction(x.Pane, x, line), "y")
}

// hostStopping tells if the host or the user's systemd manager shuts
// down: an agent that ends then ends with the host.
func (s *Service) hostStopping(ctx context.Context) bool {
	goos := s.MemKill.GOOS
	if goos == "" {
		goos = s.goos()
	}
	if goos != "linux" {
		return false
	}
	run := s.MemKill.Run
	if run == nil {
		run = func(ctx context.Context, argv []string) ([]byte, error) {
			return exec.CommandContext(ctx, argv[0], argv[1:]...).Output() //nolint:gosec // argv built here
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, argv := range [][]string{{"systemctl", "is-system-running"}, {"systemctl", "--user", "is-system-running"}} {
		// It exits non-zero in every state but running, and still prints it.
		out, _ := run(ctx, argv)
		if strings.TrimSpace(string(out)) == "stopping" {
			return true
		}
	}
	return false
}

func (s *Service) kills() *KillLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Kills == nil {
		s.Kills = &KillLog{}
	}
	return s.Kills
}

// KillLog keeps the memory kills of each conversation for killWindow, in
// a file of its own in matchblox's state folder.
type KillLog struct {
	dir string
	mu  sync.Mutex
	by  map[string][]time.Time
}

type killFile struct {
	statefile.Head
	Kills map[string][]time.Time `json:"kills"`
}

func (l *KillLog) file() statefile.File {
	return statefile.File{Dir: l.dir, Name: "memkills.v1.json", Format: 1}
}

// OpenKills reads the kill log in dir. A missing file is an empty log. An
// empty dir keeps it in memory.
func OpenKills(dir string) (*KillLog, error) {
	l := &KillLog{dir: dir}
	if dir == "" {
		return l, nil
	}
	var f killFile
	if err := l.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	l.by = f.Kills
	return l, nil
}

// Add records a kill of conversation id at at, and returns its kills within
// killWindow of now, this one too.
func (l *KillLog) Add(id string, at, now time.Time) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil {
		l.by = map[string][]time.Time{}
	}
	l.by[id] = append(l.by[id], at)
	for k, ts := range l.by {
		if ts = slices.DeleteFunc(ts, func(t time.Time) bool { return now.Sub(t) >= killWindow }); len(ts) > 0 {
			l.by[k] = ts
		} else {
			delete(l.by, k)
		}
	}
	n := len(l.by[id])
	if l.dir == "" {
		return n, nil
	}
	return n, l.file().Write(killFile{Kills: maps.Clone(l.by)})
}

// memLine is what the builder hears of r: its alert and its buzz. what is
// how it ended ("was killed for memory" or "crashed"), n the kills in one
// hour (off) or the percent of memory in use (waiting), and below the
// wait_for_memory percent.
func memLine(r state.Recovered, what string, n, below int) string {
	at := r.Killed.Local().Format("15:04")
	switch r.State {
	case state.RecoverBack:
		return fmt.Sprintf("%s %s at %s and is back (r%d)", r.Name, what, at, r.Count)
	case state.RecoverMarked:
		return fmt.Sprintf("%s %s at %s. matchblox does not recover it on its own: matchblox recover %s brings it back.", r.Name, what, at, r.Name)
	case state.RecoverOff:
		if r.Switched {
			return fmt.Sprintf("%s %s at %s. Recover is off for it: matchblox recover %s brings it back.", r.Name, what, at, r.Name)
		}
		return fmt.Sprintf("%s %s %d times in 1 hour. Recover is off for it: matchblox recover %s brings it back.", r.Name, what, n, r.Name)
	case state.RecoverWaiting:
		return fmt.Sprintf("%s %s at %s. Memory use is %d %%: recover waits until it is below %d %%.", r.Name, what, at, n, below)
	case state.RecoverUnknown:
		return fmt.Sprintf("%s ended at %s and matchblox cannot read why: %s.", r.Name, at, strings.TrimSuffix(r.Why, "."))
	case state.RecoverFailed:
		return fmt.Sprintf("%s %s at %s and could not come back: %s.", r.Name, what, at, strings.TrimSuffix(r.Why, "."))
	}
	return ""
}

// what is how k's agent ended, as memLine says it.
func (k memKill) what() string {
	if k.why == "crash" {
		return "crashed"
	}
	return "was killed for memory"
}

// MemOff keeps the conversations whose memory recover the builder turned
// off with b, with the pane and the agent process each was in, in a file
// of its own in matchblox's state folder.
type MemOff struct {
	dir string
	mu  sync.Mutex
	by  map[string]offIn // by conversation id
}

// offIn is where a switched-off conversation runs: its pane, and its
// agent's pid and start, which tell a /clear (the same process) from a new
// agent in the pane.
type offIn struct {
	Pane  string `json:"pane"`
	PID   int    `json:"pid"`
	Start uint64 `json:"start_ticks"`
}

func offOf(x sample.Session) offIn { return offIn{x.Pane, x.PID, x.Start} }

type memOffFile struct {
	statefile.Head
	Off map[string]offIn `json:"off"`
}

func (o *MemOff) file() statefile.File {
	return statefile.File{Dir: o.dir, Name: "memrecover-off.v1.json", Format: 1}
}

// OpenMemOff reads the switches in dir. A missing file is none. An empty
// dir keeps them in memory.
func OpenMemOff(dir string) (*MemOff, error) {
	o := &MemOff{dir: dir}
	if dir == "" {
		return o, nil
	}
	var f memOffFile
	if err := o.file().Read(&f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	o.by = f.Off
	return o, nil
}

// Off tells if memory recover is off for conversation id.
func (o *MemOff) Off(id string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, off := o.by[id]
	return off
}

// IDs are the conversations whose recover is off; nil when none.
func (o *MemOff) IDs() map[string]bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	var ids map[string]bool
	for id := range o.by {
		if ids == nil {
			ids = map[string]bool{}
		}
		ids[id] = true
	}
	return ids
}

// Toggle turns recover off for x's conversation, or on again.
func (o *MemOff) Toggle(x sample.Session) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	was := maps.Clone(o.by)
	if _, off := o.by[x.SessionID]; off {
		delete(o.by, x.SessionID)
	} else {
		if o.by == nil {
			o.by = map[string]offIn{}
		}
		o.by[x.SessionID] = offOf(x)
	}
	if err := o.save(); err != nil {
		o.by = was
		return err
	}
	return nil
}

// moveSwitch moves b's switch from conversation from to to: recover
// resumed to, the id the agent recorded after a /clear that no sample saw.
func (s *Service) moveSwitch(from, to string) error {
	s.mu.Lock()
	off := s.MemOff
	s.mu.Unlock()
	if off == nil || from == to {
		return nil
	}
	return off.Move(from, to)
}

// Move moves the switch of conversation from, when it is off, to to.
func (o *MemOff) Move(from, to string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	at, off := o.by[from]
	if !off {
		return nil
	}
	was := maps.Clone(o.by)
	delete(o.by, from)
	o.by[to] = at
	if err := o.save(); err != nil {
		o.by = was
		return err
	}
	return nil
}

// Rebind keeps the switches with the session x of a sample. Its
// conversation's switch moves with it to a new pane or process (a
// recover). A switch of another conversation in x's pane moves to x's only
// when x is the same process (a /clear gives it a new id); a new agent in
// the pane drops it.
func (o *MemOff) Rebind(x sample.Session) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if x.SessionID == "" || x.Pane == "" {
		return nil
	}
	was := maps.Clone(o.by)
	now := offOf(x)
	if at, off := o.by[x.SessionID]; off {
		if at == now {
			return nil
		}
		o.by[x.SessionID] = now
	} else {
		old := ""
		for k, at := range o.by {
			if at.Pane == x.Pane {
				old = k
			}
		}
		if old == "" {
			return nil
		}
		if o.by[old] == now {
			o.by[x.SessionID] = now
		}
		delete(o.by, old)
	}
	if err := o.save(); err != nil {
		o.by = was
		return err
	}
	return nil
}

func (o *MemOff) save() error {
	if o.dir == "" {
		return nil
	}
	return o.file().Write(memOffFile{Off: maps.Clone(o.by)})
}
