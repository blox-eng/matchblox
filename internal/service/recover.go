package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
)

// RecoverID is the act that previews or reopens the conversations of the
// recovery record; its Text is a proto.Recover.
const RecoverID = "recover"

// recoverable are the agents recover reopens, each by its resume flag.
var recoverable = []string{"claude", "codex", sample.CursorAgent}

// recoverSettle is how long an agent recover started must run before recover
// says it reopened: one that exits at once took its tmux session with it.
const recoverSettle = 1500 * time.Millisecond

// recoverListTries is how many ListStrict calls recover makes after Start
// when the list errors. recoverListPause is the wait between those errors.
const (
	recoverListTries    = 3
	recoverListPause    = 400 * time.Millisecond
	recoverListRetryWhy = "Recover didn’t hear back · ⏎ retry"
)

// reopenedFor is how long a reopened conversation counts as live before a
// sample shows its agent: a second recover in that time starts nothing.
const reopenedFor = time.Minute

// resumeArgs is what agent takes after its binary to open conversation id
// again, with no prompt: it waits for the builder.
func resumeArgs(agent, id string) []string {
	if agent == "codex" {
		return []string{"resume", id}
	}
	return []string{"--resume", id} // claude, cursor-agent
}

// conversation keys a conversation across the record and the sessions.
func conversation(agent, id string) string { return agent + "\x00" + id }

// recordable are the agents of the builder's server that recover can
// reopen, as recovery entries, the keys of its dead panes, and the
// identity of each server sampled, by its socket. An agent with no
// conversation id yet has nothing to reopen. unit is the cgroup unit of an
// agent (nil: none).
func recordable(sessions []sample.Session, ps []sample.Pane, unit func(sample.Session) string) (live []recovery.Entry, dead map[string]bool, alive map[string]string) {
	alive, dead = map[string]string{}, map[string]bool{}
	byID := map[string]sample.Pane{}
	for _, p := range ps {
		if server, _ := sample.SplitPane(p.ID); server != "" || p.Socket == "" {
			continue
		}
		alive[p.Socket] = recovery.Server(p.Server, p.ServerStart)
		byID[p.ID] = p
		if p.Dead {
			dead[recovery.Key(p.Socket, alive[p.Socket], p.ID)] = true
		}
	}
	for _, x := range sessions {
		p, ok := byID[x.Pane]
		if !ok || x.SessionID == "" || !slices.Contains(recoverable, x.Agent) {
			continue
		}
		e := recovery.Entry{
			Agent: x.Agent, ConversationID: x.SessionID, Session: x.TmuxSession(), Pane: x.Pane,
			Cwd: x.Cwd, AccountDir: x.AccountDir, Provider: x.Provider, APIKey: x.EnvAPIKey,
			Socket: p.Socket, ServerPID: p.Server, ServerStart: p.ServerStart, PID: x.PID, Started: x.Started,
			Children: x.Tree,
		}
		if unit != nil {
			e.Unit = unit(x)
		}
		live = append(live, e)
	}
	return live, dead, alive
}

// procAt is one process: its pid and its start, which tell a reused pid
// apart.
type procAt struct {
	pid   int
	start uint64
}

// unitsLocked is the cgroup unit of each session's agent: the last part of
// its cgroup path. Each process's cgroup is read once while it runs.
// Callers hold mu.
func (s *Service) unitsLocked(sessions []sample.Session) func(sample.Session) string {
	cgroup := s.Cgroup
	if cgroup == nil {
		cgroup = procfs.FS{Root: "/proc"}.Cgroup
	}
	units := make(map[procAt]string, len(sessions))
	for _, x := range sessions {
		k := procAt{x.PID, x.Start}
		u, ok := s.units[k]
		if !ok && x.PID > 0 {
			if p := cgroup(x.PID); p != "" {
				u = path.Base(p)
			}
		}
		units[k] = u
	}
	s.units = units
	return func(x sample.Session) string { return units[procAt{x.PID, x.Start}] }
}

// recover answers a recover act: each entry of the record (or of the named
// sessions or conversations) and its state. With All, Names or
// Conversations it reopens the entries that
// can, each in a tmux session of its own on the builder's server, and says
// reopened only for an agent that still runs after recoverSettle. It runs
// no git command that changes anything, and starts no turn.
func (s *Service) recover(ctx context.Context, a proto.Act) proto.Result {
	if s.Recovery == nil {
		return refuseText("matchblox keeps no recovery record: its state folder did not open (serve.log says why)")
	}
	var r proto.Recover
	if a.Text != "" {
		if err := json.Unmarshal([]byte(a.Text), &r); err != nil {
			return refuseText("recover: " + err.Error())
		}
	}
	reopen := r.All || len(r.Names) > 0 || len(r.Conversations) > 0
	if _, ok := s.sessionAt(a.From); ok && reopen {
		return proto.Result{Err: notTheBuilders}
	}
	return s.reopen(ctx, r, reopen, true)
}

// reopen is recover past its checks of who asks: with reopen it reopens
// the entries r names, and with samePane an agent whose pane tmux kept
// dead opens again in that pane.
func (s *Service) reopen(ctx context.Context, r proto.Recover, reopen, samePane bool) proto.Result {
	s.recovering.Lock()
	defer s.recovering.Unlock()
	entries := s.Recovery.List()
	var unknown []string
	for _, n := range r.Names {
		if !slices.ContainsFunc(entries, func(e recovery.Entry) bool { return e.Session == n }) {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		return refuseText(fmt.Sprintf("no session %s in the recovery record: matchblox recover lists them", strings.Join(unknown, ", ")))
	}
	for _, id := range r.Conversations {
		if !slices.ContainsFunc(entries, func(e recovery.Entry) bool { return e.ConversationID == id }) {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return refuseText(fmt.Sprintf("no conversation %s in the recovery record: matchblox recover lists them", strings.Join(unknown, ", ")))
	}
	live, taken := s.recoverLive()
	var rows []proto.Recovered
	started := map[int]startedAs{} // row → what it started, to check it runs
	for _, e := range entries {
		if len(r.Names) > 0 && !slices.Contains(r.Names, e.Session) ||
			len(r.Conversations) > 0 && !slices.Contains(r.Conversations, e.ConversationID) {
			continue
		}
		key := conversation(e.Agent, e.ConversationID)
		s.mu.Lock()
		u, confirming := s.unconfirmed[key]
		if confirming && live[key] {
			delete(s.unconfirmed, key)
			confirming = false
		}
		s.mu.Unlock()
		if confirming {
			row := proto.Recovered{
				Name: e.Session, Agent: e.Agent, Conversation: e.ConversationID,
				Dir: u.dir, As: u.as, State: proto.RecoverCannot, Why: recoverListRetryWhy,
			}
			if reopen {
				listed, err := s.listPanes(ctx)
				if err != nil {
					row.State, row.Why = proto.RecoverCannot, recoverListRetryWhy
				} else {
					s.finishListed(&row, listed, u.startedAs)
				}
			}
			rows = append(rows, row)
			continue
		}
		row, argv, st := s.recoverRow(e, r.Dirs[e.Session], live, taken, samePane)
		if st.pane != "" && reopen {
			if why, gone := s.respawnHolds(ctx, e, row.Conversation); gone {
				row, argv, st = s.recoverRow(e, r.Dirs[e.Session], live, taken, false)
			} else if why != "" {
				row.State, row.Why, argv = proto.RecoverCannot, why, nil
			}
		}
		if argv != nil && reopen {
			if res := s.Actions.Do(ctx, advice.Action{Label: "recover " + e.Session, Steps: [][]string{argv}}, "y"); res.Err != "" {
				row.State, row.Why = proto.RecoverCannot, "tmux did not start it ("+res.Err+"): run matchblox recover "+e.Session+" again"
			} else {
				taken[row.As] = true
				live[conversation(row.Agent, row.Conversation)] = true
				started[len(rows)] = st
				if err := s.moveSwitch(e.ConversationID, row.Conversation); err != nil {
					row.Why = "memory recover switch: " + err.Error()
				}
			}
		}
		rows = append(rows, row)
	}
	if len(started) > 0 {
		s.settled(ctx, rows, started)
	}
	return proto.Result{Recover: rows}
}

// reopenedAt is when recover reopened a conversation, and its tmux session.
type reopenedAt struct {
	at time.Time
	as string
}

// startedAs is what recover started for a row: the agent command, for the
// exited-at-once Why, the pane it respawned ("" for a new session), the
// entry it reopens, and when it started it.
type startedAs struct {
	cmd, pane string
	e         recovery.Entry
	at        time.Time
}

// unconfirmedAt is a start whose pane list still errors. Confirm lists as
// and dir.
type unconfirmedAt struct {
	startedAs
	as, dir string
}

// recoverLive are the conversations that run now (or that recover reopened
// within reopenedFor), and the tmux session names taken on the builder's
// server.
func (s *Service) recoverLive() (live, taken map[string]bool) {
	live, taken = map[string]bool{}, map[string]bool{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range slices.Concat(s.cur.Sessions, s.cur.Children) {
		if x.SessionID != "" {
			live[conversation(x.Agent, x.SessionID)] = true
		}
	}
	for _, p := range s.cur.Panes {
		if server, _ := sample.SplitPane(p.ID); server == "" {
			name, _, _ := strings.Cut(p.Target, ":")
			taken[name] = true
		}
	}
	for c, r := range s.reopened {
		// A sample shows it, or it is old, or a sample after its start has
		// no session of its name: its agent exited after recover looked.
		if live[c] || s.now().Sub(r.at) >= reopenedFor || s.cur.At.After(r.at) && !taken[r.as] {
			delete(s.reopened, c)
			continue
		}
		live[c] = true
	}
	return live, taken
}

// listPanes lists panes, retrying a ListStrict error up to recoverListTries
// times. An empty list with no error is not retried.
func (s *Service) listPanes(ctx context.Context) ([]mux.Pane, error) {
	pause := s.listPause
	if pause == 0 {
		pause = recoverListPause
	}
	var last error
	for i := 0; i < recoverListTries; i++ {
		listed, err := s.mux().ListStrict()
		if err == nil {
			return listed, nil
		}
		last = err
		if i == recoverListTries-1 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, last
		case <-time.After(pause):
		}
	}
	return nil, last
}

// settled waits recoverSettle, then says reopened for each started row
// whose tmux session still runs, and cannot for one whose agent exited.
func (s *Service) settled(ctx context.Context, rows []proto.Recovered, started map[int]startedAs) {
	wait := s.settle
	if wait == 0 {
		wait = recoverSettle
	}
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	}
	s.mu.Lock()
	if s.reopened == nil {
		s.reopened = map[string]reopenedAt{}
	}
	s.mu.Unlock()
	listed, err := s.listPanes(ctx)
	if err != nil {
		s.mu.Lock()
		if s.unconfirmed == nil {
			s.unconfirmed = map[string]unconfirmedAt{}
		}
		for i, st := range started {
			row := &rows[i]
			row.State, row.Why = proto.RecoverCannot, recoverListRetryWhy
			s.unconfirmed[conversation(row.Agent, row.Conversation)] = unconfirmedAt{startedAs: st, as: row.As, dir: row.Dir}
		}
		s.mu.Unlock()
		return
	}
	for i, st := range started {
		s.finishListed(&rows[i], listed, st)
	}
}

// finishListed sets reopened when session row.As (or the pane st
// respawned) still runs in listed, and cannot when it does not. A dead
// session recover started is killed; a respawned pane is the builder's and
// stays. An unconfirmed start of that conversation is cleared.
func (s *Service) finishListed(row *proto.Recovered, listed []mux.Pane, st startedAs) {
	alive, there := sessionRunsOf(listed, row.As)
	if st.pane != "" {
		alive = slices.ContainsFunc(listed, func(p mux.Pane) bool { return p.ID == st.pane && !p.Dead })
	}
	key := conversation(row.Agent, row.Conversation)
	s.recordReopened(*row, listed, st)
	if !alive {
		if there && st.pane == "" {
			undo := s.intend("session " + row.As)
			if _, err := s.runStep(s.mux().KillSession(row.As)); err != nil {
				undo()
			}
		}
		row.State, row.Why = proto.RecoverCannot, fmt.Sprintf("%s exited at once: run cd %s && %s to see why", row.Agent, row.Dir, st.cmd)
		s.mu.Lock()
		delete(s.unconfirmed, key)
		s.mu.Unlock()
		return
	}
	row.State = proto.RecoverReopened
	if row.Why == recoverListRetryWhy {
		row.Why = ""
	}
	s.mu.Lock()
	if s.reopened == nil {
		s.reopened = map[string]reopenedAt{}
	}
	s.reopened[key] = reopenedAt{s.now(), row.As}
	delete(s.unconfirmed, key)
	s.mu.Unlock()
}

// recordReopened puts the agent that recover started for row into the
// record, as live in its pane: when it ends before a sample shows it, as
// the OS can kill it again at once, the next sample reports that end and
// it is judged, also when it exited within the settle. A new session whose
// pane is already gone, or whose server tmux did not name, cannot be keyed
// and is not recorded.
func (s *Service) recordReopened(row proto.Recovered, listed []mux.Pane, st startedAs) {
	if s.Recovery == nil {
		return
	}
	e := st.e
	i := slices.IndexFunc(listed, func(p mux.Pane) bool {
		session, _, _ := strings.Cut(p.Target, ":")
		return st.pane != "" && p.ID == st.pane || st.pane == "" && session == row.As
	})
	switch {
	case i < 0:
		return
	case st.pane == "": // a new session: on the builder's server now
		p := listed[i]
		if p.Socket == "" || p.ServerPID == "" {
			return
		}
		e.Socket, e.ServerPID, e.ServerStart = p.Socket, p.ServerPID, p.ServerStart
	}
	p := listed[i]
	e.Session, e.ConversationID, e.Pane, e.Cwd = row.As, row.Conversation, p.ID, row.Dir
	// The pane's process is the agent (tmux execs the argv): the next
	// sample fills its start and unit.
	e.PID, e.Started, e.Unit, e.Children = p.PID, time.Time{}, "", nil
	e.Dead, e.Killed, e.Unjudged = false, time.Time{}, false
	e.Seen, e.Alive = s.now(), st.at
	if err := s.Recovery.Reopened(e); err != nil {
		s.mu.Lock()
		s.cur.Errors = append(s.cur.Errors, "recovery record: "+err.Error())
		s.mu.Unlock()
	}
}

// recoverRow is the state of entry e, the argv that reopens it when it can
// (nil when it cannot), and what that argv starts. moved is the folder the
// builder gave for it with --dir. With samePane, an agent whose pane the
// last sample still shows dead opens again in that pane.
func (s *Service) recoverRow(e recovery.Entry, moved string, live, taken map[string]bool, samePane bool) (proto.Recovered, []string, startedAs) {
	config := e.AccountDir
	if config == "" {
		config = accounts.DefaultDir(s.home(), e.Agent)
	}
	if e.Agent == "claude" {
		if id := recovery.RecordedID(config, e.PID); id != "" {
			e.ConversationID = id
		}
	}
	row := proto.Recovered{Name: e.Session, Agent: e.Agent, Conversation: e.ConversationID, Dir: e.Cwd}
	cannot := func(format string, args ...any) (proto.Recovered, []string, startedAs) {
		row.State, row.Why = proto.RecoverCannot, fmt.Sprintf(format, args...)
		return row, nil, startedAs{}
	}
	if live[conversation(e.Agent, e.ConversationID)] {
		row.State = proto.RecoverLive
		return row, nil, startedAs{}
	}
	if moved != "" {
		if !filepath.IsAbs(moved) {
			return cannot("--dir %s is not a full path: give the folder from /", moved)
		}
		row.Dir = moved
	}
	resume := strings.Join(slices.Concat([]string{e.Agent}, resumeArgs(e.Agent, e.ConversationID)), " ")
	switch {
	case e.Provider == "bedrock" || e.Provider == "vertex":
		return cannot("it ran on %s through your shell's environment, which matchblox does not keep: run cd %s && %s in that shell", e.Provider, row.Dir, resume)
	case e.APIKey:
		return cannot("it ran on an API key, which matchblox does not keep: run cd %s && %s where that key is set", row.Dir, resume)
	}
	bin := s.agentBin(e.Agent)
	if bin == "" {
		return cannot("%s is not installed here: install it, then run matchblox recover again", e.Agent)
	}
	if st, err := os.Stat(row.Dir); err != nil || !st.IsDir() {
		return cannot("the folder %s is gone: run matchblox recover %s --dir <its new place>", row.Dir, e.Session)
	}
	if moved != "" && e.Repo != "" && e.Ident == "" {
		return cannot("matchblox cannot tell that %s is the same repository as %s (it had no origin and no commit): run cd %s && %s", row.Dir, e.Repo, row.Dir, resume)
	}
	if e.Unread && moved != "" {
		return cannot("git never answered for %s while it ran, so matchblox cannot check that %s is the same repository: run cd %s && %s", e.Cwd, row.Dir, row.Dir, resume)
	}
	if e.Repo != "" {
		c := s.Recovery.CheckoutOf(row.Dir)
		switch {
		case c.Unread:
			return cannot("git did not answer for %s in time: run matchblox recover again", row.Dir)
		case c.Root == "":
			return cannot("%s is no git checkout now: run matchblox recover %s --dir <the checkout of %s>", row.Dir, e.Session, orNone(e.Branch))
		case e.Ident != "" && c.Ident != e.Ident:
			return cannot("%s is another repository than %s: run matchblox recover %s --dir <a checkout of %s>", row.Dir, e.Repo, e.Session, e.Repo)
		case c.Branch != e.Branch:
			return cannot("%s is on branch %s now, not %s: check out %s there, then run matchblox recover again", row.Dir, orNone(c.Branch), orNone(e.Branch), orNone(e.Branch))
		}
	}
	path, checked := recovery.History(e.Agent, config, e.ConversationID)
	switch {
	case !checked:
		row.Why = "history not checked: matchblox does not read Grok Build's history"
	case path == "":
		return cannot("no saved history of conversation %s in %s: run matchblox new --where %s for a new session", e.ConversationID, config, row.Dir)
	}
	// The agent's own pid in a dead pane is no holder: tmux may keep it
	// as a zombie, and its registry outlives a kill.
	dead := 0
	if e.Dead {
		dead = e.PID
	}
	if pid := recovery.OpenIn(e.Agent, config, e.ConversationID, dead); pid > 0 {
		return cannot("conversation %s is open in another process (pid %d): quit it there, then run matchblox recover again", e.ConversationID, pid)
	}
	inPlace := samePane && e.Dead && s.sampledDead(e)
	row.State, row.As = proto.RecoverReady, freeName(e.Session, taken)
	if inPlace {
		row.As = e.Session
	}
	var launch []string
	agent := []string{bin}
	if e.AccountDir != "" {
		launch = accounts.EnvArgv(e.Agent, e.AccountDir, false)
		if strings.HasPrefix(e.AccountDir, accounts.Root(s.home())+string(filepath.Separator)) {
			agent = append(agent, accounts.Args(e.Agent)...) // a hand-made folder may sign in by the keyring
		}
	}
	agent = append(agent, resumeArgs(e.Agent, e.ConversationID)...)
	launch = append(launch, guardArgv(s.guardLink(), s.goos(), e.Agent, row.As, agent)...)
	st := startedAs{cmd: strings.Join(agent, " "), e: e, at: s.now()}
	if inPlace {
		st.pane = e.Pane
		return row, s.mux().Respawn(e.Pane, row.Dir, nil, launch)[0], st
	}
	start := s.mux().Start(mux.Start{Name: row.As, Dir: row.Dir, Detached: true, Argv: launch})
	return row, start[0], st
}

// sampledDead tells if the last sample shows e's pane dead, on e's server.
func (s *Service) sampledDead(e recovery.Entry) bool {
	server := recovery.Server(e.ServerPID, e.ServerStart)
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.cur.Panes, func(p sample.Pane) bool {
		return p.Dead && p.ID == e.Pane && p.Socket == e.Socket && recovery.Server(p.Server, p.ServerStart) == server
	})
}

// respawnHolds checks again, right before the respawn of e's pane, that the
// pane is still dead and that no process holds conversation id, the one the
// respawn resumes (after a /clear, not e's own). why says
// what stops the respawn; gone is true when the pane closed, and a new
// session can take the conversation instead.
func (s *Service) respawnHolds(ctx context.Context, e recovery.Entry, id string) (why string, gone bool) {
	listed, err := s.listPanes(ctx)
	if err != nil {
		return recoverListRetryWhy, false
	}
	i := slices.IndexFunc(listed, func(p mux.Pane) bool { return p.ID == e.Pane })
	switch {
	case i < 0:
		return "", true
	case !listed[i].Dead:
		return fmt.Sprintf("%s runs something again since matchblox looked, so recover left it alone: switch to %s to see what runs there", e.Pane, e.Pane), false
	}
	config := e.AccountDir
	if config == "" {
		config = accounts.DefaultDir(s.home(), e.Agent)
	}
	if pid := recovery.OpenIn(e.Agent, config, id, e.PID); pid > 0 { // the pane is dead: its agent is no holder
		return fmt.Sprintf("conversation %s is open in another process (pid %d): quit it there, then run matchblox recover again", id, pid), false
	}
	return "", false
}

// sessionRunsOf tells if session name has a pane that is not dead in listed,
// and if listed names the session at all.
func sessionRunsOf(listed []mux.Pane, name string) (alive, there bool) {
	for _, p := range listed {
		if session, _, _ := strings.Cut(p.Target, ":"); session == name {
			there = true
			alive = alive || !p.Dead
		}
	}
	return alive, there
}

// freeName is name, or name-2, name-3, … when a tmux session has it.
func freeName(name string, taken map[string]bool) string {
	free := name
	for i := 2; taken[free]; i++ {
		free = fmt.Sprintf("%s-%d", name, i)
	}
	return free
}

func orNone(branch string) string {
	if branch == "" {
		return "(no branch)"
	}
	return branch
}
