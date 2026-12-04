// Package queue is the list of sessions that wait for the person, oldest
// first. Hook events are the truth; a session that never sent one is
// guessed from what the sampler reads, and marked as estimated.
package queue

import (
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

const (
	StatePermission = "permission" // asks for permission
	StateQuestion   = "question"   // waits for input
	StateFinished   = "finished"   // finished its turn
	// StateAutoOff: matchblox left auto mode for a retry and could not
	// bring it back. It comes after a permission prompt and before the rest.
	StateAutoOff = "auto_off"
)

type Item struct {
	// Host is the host the console read the item from: set by the console,
	// never sent.
	Host      string    `json:"-"`
	SessionID string    `json:"session_id"`
	Pane      string    `json:"pane"`
	Target    string    `json:"target"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	Since     time.Time `json:"since"`
	LastLine  string    `json:"last_line,omitempty"`
	Estimated bool      `json:"estimated,omitempty"`
	// FromPane: an agent without hooks, read from its pane. It waits when
	// it is idle and its last lines ask; that can be later than a hook.
	FromPane bool `json:"from_pane,omitempty"`
	// Reminder: the question is Claude Code's idle_prompt after a turn that
	// asked nothing. It waits for the person, but nothing asks.
	Reminder bool `json:"reminder,omitempty"`
}

// UnseenGrace is how long a hooked session the sampler does not see yet
// keeps its events: the sampler can lag behind a hook.
const UnseenGrace = 30 * time.Second

// BusyAfter is how long after a wait starts a sample that says busy is
// news: a hook is merged at once with the last sample, read while its turn
// ran, and a turn's end takes a moment to reach the transcript.
const BusyAfter = 5 * time.Second

// working tells if a session works after its wait started (since; zero for
// a wait already hidden for work): its own turn, or the subagents it left.
// A pane that changes (a status line's clock) is no proof of work.
func working(s sample.Session, since, now time.Time) bool {
	return s.Busy && !s.FromPane && (since.IsZero() || now.Sub(since) >= BusyAfter)
}

// AskLife is how long a question tool's call from a hook is kept with no
// hook that ends it: a session that died mid-menu sends none.
const AskLife = 24 * time.Hour

// hookAsk is the question tool's call a PreToolUse hook announced.
type hookAsk struct {
	ask said.Ask
	at  time.Time
}

// Queue is not safe for concurrent use; the service holds its lock.
type Queue struct {
	hooked  map[string]hooks.Event // session id -> last event, for each session that sent one
	waiting map[string]Item        // session id -> item, from hooks
	seen    map[string]time.Time   // session id -> last time a hook or the sampler showed it
	asks    map[string]hookAsk     // session id -> the question tool's call its menu waits on
	// Cursor's Stop and Reply of a turn come in either order: the last
	// Reply, and the turn of the last Stop, of each session.
	replies map[string]hooks.Event
	stopped map[string]string
	forgot  map[string]time.Time // session id -> when its pane was forgotten
	talks   map[string]*talk     // session id -> its recent turns
	autoOff map[string]Item      // session id -> its auto-off item, set by the service
	items   []Item
}

func New() *Queue {
	return &Queue{hooked: map[string]hooks.Event{}, waiting: map[string]Item{}, seen: map[string]time.Time{}, asks: map[string]hookAsk{},
		replies: map[string]hooks.Event{}, stopped: map[string]string{},
		forgot: map[string]time.Time{}, talks: map[string]*talk{}, autoOff: map[string]Item{}}
}

// Apply takes one hook event. Call Merge after it to update Items.
func (q *Queue) Apply(ev hooks.Event) {
	if ev.SessionID == "" {
		return
	}
	if _, gone := q.forgot[ev.SessionID]; gone {
		return
	}
	q.hear(ev)
	if ev.Name == hooks.Reply {
		// Never stale: it is stamped by its own process, at the same time
		// as its Stop.
		q.replies[ev.SessionID] = ev
		q.reply(ev.SessionID)
		return
	}
	prev, known := q.hooked[ev.SessionID]
	if known && ev.At.Before(prev.At) {
		return // a spooled event older than what the queue knows
	}
	if ev.Pane == "" {
		ev.Pane = prev.Pane
	}
	q.hooked[ev.SessionID] = ev
	if ev.At.After(q.seen[ev.SessionID]) {
		q.seen[ev.SessionID] = ev.At
	}
	it, was := q.waiting[ev.SessionID]
	set := func(state, line string) {
		if !was {
			it = Item{SessionID: ev.SessionID, Since: ev.At}
		}
		if it.Since.IsZero() {
			it.Since = ev.At // the wait was hidden while the session worked
		}
		it.State, it.Pane, it.Reminder = state, ev.Pane, false
		if line != "" {
			it.LastLine = line
		}
		if it.Name == "" && ev.Cwd != "" {
			it.Name = filepath.Base(ev.Cwd)
		}
		q.waiting[ev.SessionID] = it
	}
	switch ev.Name {
	case "PreToolUse":
		if ev.Ask != nil {
			q.asks[ev.SessionID] = hookAsk{ask: *ev.Ask, at: ev.At}
		}
	case "PostToolUse":
		if a, ok := q.asks[ev.SessionID]; ok && a.ask.ID == ev.ToolUseID {
			delete(q.asks, ev.SessionID)
		}
	case "UserPromptSubmit", "Stop", "SessionStart", "SessionEnd":
		delete(q.asks, ev.SessionID) // the menu was answered or left
	}
	switch ev.Name {
	case "Notification":
		switch ev.Kind {
		case hooks.KindPermission:
			set(StatePermission, ev.Message)
		case hooks.KindIdlePrompt:
			line := ""
			if !was || it.LastLine == "" {
				line = ev.Message
			}
			asked := was && (it.State == StatePermission || it.State == StateQuestion && !it.Reminder)
			set(StateQuestion, line)
			it.Reminder = !asked
			q.waiting[ev.SessionID] = it
		}
	case "Stop":
		if ev.Asks {
			set(StateQuestion, ev.Message)
		} else {
			set(StateFinished, ev.Message)
		}
		if ev.Turn != "" {
			q.stopped[ev.SessionID] = ev.Turn
			q.reply(ev.SessionID)
		}
	case "PostToolUse":
		// A tool ran: the person allowed it in the pane.
		if was && it.State == StatePermission {
			delete(q.waiting, ev.SessionID)
		}
	case "UserPromptSubmit", "SessionStart", "SessionEnd":
		if ev.Name == "SessionEnd" {
			delete(q.autoOff, ev.SessionID)
		}
		// An ended session stays hooked until the sampler stops seeing it,
		// so it is never guessed back into the queue.
		delete(q.waiting, ev.SessionID)
	}
}

// Waits tells if the hooks say the session waits for the person: a
// permission, or a question that is not a reminder.
func (q *Queue) Waits(id string) bool {
	it, ok := q.waiting[id]
	return ok && (it.State == StatePermission || it.State == StateQuestion && !it.Reminder)
}

// reply fills a finished wait with its turn's Reply, once both are in.
func (q *Queue) reply(id string) {
	r, ok := q.replies[id]
	it, was := q.waiting[id]
	if !ok || !was || it.State != StateFinished || r.Turn == "" || q.stopped[id] != r.Turn {
		return
	}
	if r.Asks {
		it.State = StateQuestion
	}
	if r.Message != "" {
		it.LastLine = r.Message
	}
	q.waiting[id] = it
	delete(q.replies, id)
}

// HookedIn is the ids of the hooked sessions whose last event names pane.
func (q *Queue) HookedIn(pane string) []string {
	var ids []string
	for id, ev := range q.hooked {
		if ev.Pane == pane {
			ids = append(ids, id)
		}
	}
	return ids
}

// Newest is the hooked session in pane whose last event is the newest:
// a pane can keep the hooks of an agent that left it.
func (q *Queue) Newest(pane string) (id string, ok bool) {
	var at time.Time
	for sid, ev := range q.hooked {
		if ev.Pane == pane && (!ok || ev.At.After(at) || ev.At.Equal(at) && sid < id) {
			id, at, ok = sid, ev.At, true
		}
	}
	return id, ok
}

// StopAfter tells if the newest hooked session in pane last sent a Stop,
// after t: its turn ended then, and no prompt came since.
func (q *Queue) StopAfter(pane string, t time.Time) bool {
	id, ok := q.Newest(pane)
	ev := q.hooked[id]
	return ok && ev.Name == "Stop" && ev.At.After(t)
}

// Forget drops the hooked sessions ids, and the events they send from now
// on: a switch's old agent is gone from its pane, and its late hooks must
// not speak for the new one. The ids are taken (HookedIn) before the
// switch, so a new agent that hooks in at once is not forgotten with them.
func (q *Queue) Forget(ids []string, now time.Time) {
	for _, id := range ids {
		delete(q.hooked, id)
		delete(q.waiting, id)
		delete(q.seen, id)
		delete(q.asks, id)
		delete(q.replies, id)
		delete(q.stopped, id)
		delete(q.talks, id)
		delete(q.autoOff, id)
		q.forgot[id] = now
	}
}

// Pane is the pane of a hooked session, "" when none is known.
func (q *Queue) Pane(id string) string {
	return q.hooked[id].Pane
}

// Merge joins the queue with the sessions the sampler sees: it fills the
// pane and name, drops sessions that are gone, and guesses the sessions
// that never sent a hook event.
func (q *Queue) Merge(sessions []sample.Session, now time.Time) {
	byPane := map[string]string{} // pane -> hooked session id
	for id, ev := range q.hooked {
		q.byNewer(byPane, ev.Pane, id)
	}
	seen := map[string]bool{}
	var items []Item
	for _, s := range sessions {
		id := q.join(s, byPane)
		if id != "" {
			seen[id] = true
			q.seen[id] = now
			if a, ok := q.asks[id]; ok && s.TurnEnded.After(a.at) {
				// A turn ends only once its menu is gone: answered, or left
				// with Esc, which sends no hook.
				delete(q.asks, id)
			}
			if s.AtMenu() {
				// No hook may tell a drawn menu: Cursor sends none, and Claude
				// Code can report busy at a hook's confirmation menu.
				items = append(items, menuWait(id, s, q.waiting[id], now))
				continue
			}
			if it, ok := q.autoOff[id]; ok && !q.asksPermission(id, s, now) {
				// The mode is wrong whatever the session does: shown while it
				// works too. Only a permission prompt comes first.
				it.Pane, it.Target, it.Name = s.Pane, s.Target, s.Name
				items = append(items, it)
				continue
			}
			if it, ok := q.waiting[id]; ok {
				it.Pane, it.Target, it.Name = s.Pane, s.Target, s.Name
				if s.ReportsWork() {
					// A live report beats an old guess: an agent that says it
					// works asks nothing and waits for nothing, whatever its
					// last hook said. An ask is back, from when it began, if
					// the work ends with it still open; a finished turn waits
					// from the end of the work.
					if it.State == StateFinished || it.Reminder {
						it.Since = time.Time{}
					}
					q.waiting[id] = it
					continue
				}
				if s.ReportsWait() && (it.State == StateFinished || it.Reminder) {
					// A turn its background work started asks, and no hook
					// fires for it: the agent's own report is the ask.
					q.waiting[id] = it
					items = append(items, reportedWait(id, s, now))
					continue
				}
				if working(s, it.Since, now) && (it.State == StateFinished || it.Reminder) {
					// A turn that ended asking nothing does not wait while the
					// session works: its subagents, or the turn their results
					// start with no prompt. It is back once the work ends,
					// waiting since then.
					it.Since = time.Time{}
					q.waiting[id] = it
					continue
				}
				if it.Since.IsZero() {
					it.Since = now
				}
				q.waiting[id] = it
				items = append(items, it)
			} else if s.ReportsWait() {
				items = append(items, reportedWait(id, s, now))
			}
			continue
		}
		if s.Reported && s.AtMenu() {
			items = append(items, menuWait(s.SessionID, s, Item{}, now))
			continue
		}
		if it, ok := q.autoOff[s.SessionID]; ok && s.SessionID != "" && !s.Permits && !q.asksPermission(s.SessionID, s, now) {
			it.Pane, it.Target, it.Name = s.Pane, s.Target, s.Name
			items = append(items, it)
			continue
		}
		if s.ReportsWait() {
			items = append(items, reportedWait(s.SessionID, s, now))
			continue
		}
		if s.Status == "idle" && !s.Busy {
			state := StateFinished
			switch {
			case s.Permits:
				state = StatePermission // answered in its pane: a typed line would approve it
			case s.Asks:
				state = StateQuestion
			}
			items = append(items, Item{
				SessionID: s.SessionID, Pane: s.Pane, Target: s.Target, Name: s.Name,
				State: state, Since: now.Add(-s.Idle), LastLine: s.LastLine, Estimated: true, FromPane: s.FromPane,
			})
		}
	}
	for id := range q.hooked {
		if !seen[id] && now.Sub(q.seen[id]) > UnseenGrace {
			delete(q.hooked, id)
			delete(q.waiting, id)
			delete(q.seen, id)
			delete(q.asks, id)
			delete(q.replies, id)
			delete(q.stopped, id)
			delete(q.talks, id)
			delete(q.autoOff, id)
		}
	}
	for id, it := range q.autoOff {
		// A session that sent no hook is not in q.hooked: its entry goes
		// once the sampler has lost it for UnseenGrace.
		if _, hooked := q.hooked[id]; !hooked && !slices.ContainsFunc(sessions, func(s sample.Session) bool { return s.SessionID == id }) &&
			now.Sub(it.Since) > UnseenGrace {
			delete(q.autoOff, id)
		}
	}
	for id, at := range q.forgot {
		if now.Sub(at) > UnseenGrace {
			delete(q.forgot, id)
		}
	}
	for id, r := range q.replies {
		if _, ok := q.hooked[id]; !ok && now.Sub(r.At) > UnseenGrace {
			delete(q.replies, id)
			delete(q.talks, id)
		}
	}
	for id, t := range q.talks {
		// A talk fed only by Reply events has no hooked session to go with.
		if _, ok := q.hooked[id]; !ok && now.Sub(t.at) > UnseenGrace {
			delete(q.talks, id)
		}
	}
	for id, a := range q.asks {
		if now.Sub(a.at) > AskLife {
			delete(q.asks, id)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].Since.Equal(items[j].Since) {
			return items[i].Since.Before(items[j].Since)
		}
		return items[i].Name < items[j].Name
	})
	q.items = items
}

// SetAutoOff puts the session's auto-off item in the queue, with line as
// its last line. It stays until ClearAutoOff, SessionEnd or Forget, or until
// the sampler loses the session.
func (q *Queue) SetAutoOff(id, pane, line string, since time.Time) {
	q.autoOff[id] = Item{SessionID: id, Pane: pane, State: StateAutoOff, Since: since, LastLine: line}
}

// ClearAutoOff drops the session's auto-off item.
func (q *Queue) ClearAutoOff(id string) { delete(q.autoOff, id) }

// asksPermission tells if a session waits on a permission prompt: by its
// hooks, or by its own report.
func (q *Queue) asksPermission(id string, s sample.Session, now time.Time) bool {
	if it, ok := q.waiting[id]; ok && it.State == StatePermission {
		return true
	}
	return s.ReportsWait() && reportedWait(id, s, now).State == StatePermission
}

// permissionsFor are the reasons a report gives for a wait that is a
// permission: Claude Code's own list, and OpenCode's plugin's word. Any
// other reason is a question.
var permissionsFor = []string{"permission prompt", "sandbox request", "worker request", "goal proposal", "permission"}

// reportedWait is the ask of a session whose own report says it waits: it
// holds with no hook, so a restart loses no wait.
func reportedWait(id string, s sample.Session, now time.Time) Item {
	state := StateQuestion
	if slices.Contains(permissionsFor, s.WaitingFor) {
		state = StatePermission
	}
	since := s.StatusAt // the report's own time: the same at every merge
	if since.IsZero() {
		since = now.Add(-s.Idle)
	}
	return Item{SessionID: id, Pane: s.Pane, Target: s.Target, Name: s.Name, State: state, Since: since, LastLine: s.LastLine}
}

// menuWait is the permission wait of a session whose pane draws an
// approval menu. It starts when the hooks' permission started, else when
// the report changed, else when the pane went still: the same at every
// merge.
func menuWait(id string, s sample.Session, hooked Item, now time.Time) Item {
	since := s.StatusAt
	if hooked.State == StatePermission && !hooked.Since.IsZero() {
		since = hooked.Since
	}
	if since.IsZero() {
		since = now.Add(-s.Idle)
	}
	return Item{SessionID: id, Pane: s.Pane, Target: s.Target, Name: s.Name, State: StatePermission, Since: since,
		LastLine: s.LastLine, FromPane: s.FromPane}
}

// byNewer puts id in byPane for pane unless a hooked session that spoke
// later has it: a pane can send two sessions' events (a Cursor that runs
// `agent -p` in its shell), and the one that spoke last is the pane's, the
// same on every merge.
func (q *Queue) byNewer(byPane map[string]string, pane, id string) {
	if pane == "" {
		return
	}
	if old, ok := byPane[pane]; ok {
		if a, b := q.hooked[old].At, q.hooked[id].At; a.After(b) || a.Equal(b) && old > id {
			return
		}
	}
	byPane[pane] = id
}

// join is the hooked session a sampled one is: by its session id, else by
// its pane. An event of another agent's hooks (Cursor's) joins only a
// session of that agent: its hooks are global, and an `agent -p` in another
// agent's pane sends its events from that pane too.
func (q *Queue) join(s sample.Session, byPane map[string]string) string {
	if _, ok := q.hooked[s.SessionID]; ok && s.SessionID != "" {
		return s.SessionID
	}
	id := byPane[s.Pane]
	if a := q.hooked[id].Agent; a != "" && a != s.Agent {
		return ""
	}
	return id
}

func (q *Queue) Items() []Item { return append([]Item(nil), q.items...) }

// WithJoined fills the session id of a sampled session that has none, from
// the hooked chat that joins it by pane. Cursor has no session file: its
// hooks name the chat, and park needs that id. sessions is not changed: a
// changed list is a copy.
func (q *Queue) WithJoined(sessions []sample.Session) []sample.Session {
	byPane := map[string]string{}
	for id, ev := range q.hooked {
		q.byNewer(byPane, ev.Pane, id)
	}
	out, copied := sessions, false
	for i, s := range sessions {
		if s.SessionID != "" {
			continue
		}
		id := q.join(s, byPane)
		if id == "" {
			continue
		}
		if !copied {
			out, copied = append([]sample.Session(nil), sessions...), true
		}
		out[i].SessionID = id
	}
	return out
}

// WithAsks is sessions with the question tool's call each one waits on.
// The transcript's call stays when the hooks know none or the same one. A
// hook's call fills a session whose transcript shows none, as in auto mode,
// where Claude Code writes the call only once it is answered; when the two
// differ the hook's is the newer, sent before the menu draws. sessions is
// not changed: a changed list is a copy.
func (q *Queue) WithAsks(sessions []sample.Session) []sample.Session {
	if len(q.asks) == 0 {
		return sessions
	}
	byPane := map[string]string{} // pane -> session id with a call
	for id := range q.asks {
		q.byNewer(byPane, q.hooked[id].Pane, id)
	}
	out, copied := sessions, false
	for i, s := range sessions {
		id := q.join(s, byPane)
		a, ok := q.asks[id]
		if !ok || s.Ask != nil && s.Ask.ID == a.ask.ID {
			continue
		}
		if !copied {
			out, copied = append([]sample.Session(nil), sessions...), true
		}
		ask := a.ask
		out[i].Ask = &ask
	}
	return out
}
