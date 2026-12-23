package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
)

const chainNeedsMatch = "chain needs a match: run it from an agent's pane"

// memberOf is the only way to make a Member: a hand-made one that lacks the
// session id would be Same as the session yet keep another inbox.
func memberOf(x sample.Session) chains.Member {
	return chains.Member{SessionID: x.SessionID, Pane: x.Pane, PID: x.PID, Start: x.Start}
}

// chainAct runs a chain: act. From an agent's pane: chain:<pane> joins
// the team of that match, or forms one with it; chain:@<team> joins a team
// by name; chain:- leaves the only team, chain:-@<team> that team and
// chain:-* every team; chain:off and chain:on. From the console only:
// chain:out:<pane>@<team> takes that match out of that team. From the
// console or a shell: chain:rename:<team>=<name> renames that team. A stoker's
// pane does none.
func (s *Service) chainAct(ctx context.Context, a proto.Act) proto.Result {
	if _, stokerPane := s.unitOf(a); stokerPane {
		return refuseText(noStokerChain)
	}
	res, changed := s.changeChains(strings.TrimPrefix(a.RecID, proto.ChainPrefix), a)
	s.followChains(ctx)
	if changed {
		s.broadcast()
	}
	return res
}

const noStokerChain = "a stoker joins no chain"

// onStokerServer tells if pane is on the stokers' tmux server. It takes
// no lock, so callers may hold mu.
func (s *Service) onStokerServer(pane string) bool {
	server, _ := sample.SplitPane(pane)
	return s.StokerServer != "" && server == s.StokerServer
}

// offText is the refusal for a match that is off.
func offText(name string) string {
	return name + " is off: it takes no chains. It can run: matchblox chain --on"
}

// runOne is the refusal that lists one command per team, as matchblox
// never picks a team itself.
func runOne(lead, verb string, teams []chains.Chain, more ...string) string {
	lines := []string{lead + ". Run one:"}
	for _, c := range teams {
		lines = append(lines, "  matchblox "+verb+" "+c.Name)
	}
	for _, m := range more {
		lines = append(lines, "  "+m)
	}
	return strings.Join(lines, "\n")
}

// andList is "a", "a and b", or "a, b and c".
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func teamNames(cs []chains.Chain) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func (s *Service) changeChains(arg string, a proto.Act) (res proto.Result, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.chainsLocked()
	if s.refreshChainsLocked(st) { // the act finds a cleared chat by its new id
		changed = true
		s.cur.Chains = chainsView(st, s.waiting)
		if err := s.saveChainsLocked(); err != nil {
			return proto.Result{Err: "chains: " + err.Error()}, true
		}
	}
	before := slices.Clone(st.Chains)
	var did bool
	if out, ok := strings.CutPrefix(arg, "out:"); ok {
		res, did = s.takeOutLocked(st, out, a)
	} else if names, ok := strings.CutPrefix(arg, "rename:"); ok {
		res, did = s.renameLocked(st, names, a)
	} else {
		from, ok := s.sessionAtLocked(a.From)
		if !ok {
			return refuseText(chainNeedsMatch), changed
		}
		res, did = s.chainFromLocked(st, arg, from, a)
	}
	if !did {
		return res, changed
	}
	s.noteChainsLocked(before)
	s.cur.Chains = chainsView(st, s.waiting)
	if err := s.saveChainsLocked(); err != nil {
		res.Err = "chains: " + err.Error()
	}
	return res, true
}

// chainFromLocked runs a chain act of the match from, and tells if it
// changed the chains. Callers hold mu.
func (s *Service) chainFromLocked(st *chains.Store, arg string, from sample.Session, a proto.Act) (proto.Result, bool) {
	me := memberOf(from)
	teams := st.TeamsOf(me)
	switch {
	case arg == "-":
		switch len(teams) {
		case 0:
			return proto.Result{Note: "not in a chain"}, false
		case 1:
			st.LeaveTeam(me, teams[0].Name)
			return proto.Result{Note: "left " + teams[0].Name}, true
		}
		return refuseText(runOne("you are in "+andList(teamNames(teams)), "unchain", teams, "matchblox unchain --all")), false
	case arg == "-*":
		if len(teams) == 0 {
			return proto.Result{Note: "not in a chain"}, false
		}
		st.Leave(me)
		return proto.Result{Note: "left " + andList(teamNames(teams))}, true
	case strings.HasPrefix(arg, "-@"):
		team := strings.TrimPrefix(arg, "-@")
		if !st.LeaveTeam(me, team) {
			return proto.Result{Note: "not in " + team}, false
		}
		return proto.Result{Note: "left " + team}, true
	case arg == "off":
		st.SetOff(me, true)
		return proto.Result{Note: "off: no notices, and no chains"}, true
	case arg == "on":
		st.SetOff(me, false)
		return proto.Result{Note: "on"}, true
	case strings.HasPrefix(arg, "@"):
		team := strings.TrimPrefix(arg, "@")
		if _, ok := st.Team(team); !ok {
			return refuseText("no chain is named " + team), false
		}
		return s.joinedLocked(st, from, team, func() (chains.Chain, error) { return st.Join(me, team) })
	}
	if s.sampleMissedLocked() { // its target may be one the sample did not read
		return refuseText("not now: matchblox could not read the sessions; try again"), false
	}
	if s.onStokerServer(arg) {
		return refuseText(noStokerChain), false
	}
	to, ok := s.sessionAtLocked(arg)
	if !ok {
		return refuseText("no agent session in " + arg + " any more"), false
	}
	switch theirs := st.TeamsOf(memberOf(to)); len(theirs) {
	case 0:
		repo, why := s.chainable(st, from, to)
		if why != "" {
			return refuseText(why), false
		}
		return s.joinedLocked(st, from, from.Name, func() (chains.Chain, error) {
			return st.Form(me, memberOf(to), from.Name, repo)
		})
	case 1:
		return s.joinedLocked(st, from, theirs[0].Name, func() (chains.Chain, error) { return st.Join(me, theirs[0].Name) })
	default:
		return refuseText(runOne(fmt.Sprintf("%s is in %d chains", to.Name, len(theirs)), "chain", theirs)), false
	}
}

// joinedLocked runs join, by which from joins or forms team, and tells the
// other members and the consoles. Callers hold mu.
func (s *Service) joinedLocked(st *chains.Store, from sample.Session, team string, join func() (chains.Chain, error)) (proto.Result, bool) {
	c, err := join()
	switch {
	case errors.Is(err, chains.ErrIn):
		return proto.Result{Note: "already in " + team}, false
	case errors.Is(err, chains.ErrOff):
		return refuseText(offText(from.Name)), false
	case err != nil:
		return refuseText(err.Error()), false
	}
	me, now := memberOf(from), s.now()
	for _, o := range c.Members {
		if !o.Same(me) {
			st.Post(o, "[matchblox] "+from.Name+" joined the chain"+s.elsewhereLocked(me, o), now)
		}
	}
	st.Spark(c.ID, now)
	return proto.Result{Note: fmt.Sprintf("joined %s: %d matches. To leave it, run: matchblox unchain %s", c.Name, len(c.Members), c.Name)}, true
}

// takeOutLocked takes the match in pane out of team: out is <pane>@<team>.
// Only the person at the console may. Callers hold mu.
func (s *Service) takeOutLocked(st *chains.Store, out string, a proto.Act) (proto.Result, bool) {
	if _, agent := s.sessionAtLocked(a.From); !a.Console || agent {
		return refuseText("only the person at the console takes a match out of a chain"), false
	}
	pane, team, _ := strings.Cut(out, "@")
	c, ok := st.Team(team)
	if !ok {
		return refuseText("no chain is named " + team), false
	}
	at := func(m chains.Member) bool { return m.Pane == pane }
	// The pane id of a member that waits for recover is stale: the console
	// names that member by its session id.
	if sid, ok := strings.CutPrefix(pane, "sid:"); ok {
		at = func(m chains.Member) bool { return sid != "" && m.SessionID == sid }
	}
	// After a lost server, a member that waits for recover may keep a pane id
	// the new server gave a live match: the live one is meant.
	i := slices.IndexFunc(c.Members, func(m chains.Member) bool { _, ok := s.sessionOfLocked(m); return at(m) && ok })
	if i < 0 {
		i = slices.IndexFunc(c.Members, at)
	}
	if i < 0 {
		return refuseText("no match in " + pane + " is in " + team), false
	}
	m, name := c.Members[i], pane
	if x, ok := s.sessionOfLocked(m); ok {
		name = x.Name
	} else if n, ok := s.waitNames[m.SessionID]; ok && m.SessionID != "" {
		name = n
	}
	st.LeaveTeam(m, team)
	st.Post(m, "[matchblox] the owner took you out of "+team, s.now())
	return proto.Result{Note: "took " + name + " out of " + team}, true
}

// noRenameChain refuses a rename from an agent's pane: the chain's name
// is the owner's.
const noRenameChain = "only the person names a chain: run matchblox chain rename in a shell, not in an agent's pane"

// renameLocked gives the chain old the name new, from names "old=new". The
// person does it, at the console or in a shell; each member hears the new
// name and how to leave. Callers hold mu.
func (s *Service) renameLocked(st *chains.Store, names string, a proto.Act) (proto.Result, bool) {
	if _, agent := s.sessionAtLocked(a.From); agent || !a.Console && !a.FromPlaced { // an unplaced sender may be an agent
		return refuseText(noRenameChain), false
	}
	old, name, _ := strings.Cut(names, "=")
	if err := proto.CheckName(name); err != nil {
		return refuseText(err.Error()), false
	}
	if err := st.Rename(old, name); err != nil {
		return refuseText(err.Error()), false
	}
	if old == name {
		return proto.Result{Note: "the chain is named " + name + " already"}, false
	}
	c, _ := st.Team(name)
	for _, m := range c.Members {
		st.Post(m, "[matchblox] the owner renamed your chain "+old+" to "+name+". To leave it, run: matchblox unchain "+name, s.now())
	}
	return proto.Result{Note: "renamed " + old + " to " + name}, true
}

// chainable is the repo of from, "" for none, or why from and to cannot
// chain. A chain is one host; its matches may work in any repo, or none.
// Callers hold mu.
func (s *Service) chainable(st *chains.Store, from, to sample.Session) (repo, why string) {
	switch {
	case memberOf(from).Same(memberOf(to)):
		return "", "a match cannot chain with itself"
	case to.Host != from.Host:
		return "", to.Name + " is on another host: a chain is one host"
	}
	for _, x := range []sample.Session{from, to} {
		if slices.ContainsFunc(st.Off, memberOf(x).Same) {
			return "", offText(x.Name)
		}
	}
	repo, _, _ = gitscan.RepoOf(s.cur.Git, from.Cwd)
	return repo, ""
}

// pruneChainsLocked keeps up the members whose session id changed in their
// pane, keeps a member whose pane lives but shows no agent (unseen since its
// first miss), keeps a member whose tmux server is gone while recover can
// reopen its conversation (#391), drops a member whose pane is gone or shows
// another agent that no switch started, tells the mates of a match
// that left, and saves on a change. prev are the sessions
// of the sample before, which name a match that is gone. Callers hold mu.
func (s *Service) pruneChainsLocked(now time.Time, prev []sample.Session) error {
	st := s.chainsLocked()
	s.tellLostLocked(st, prev, now)
	if s.sampleMissedLocked() {
		return nil // every match would look gone
	}
	s.refreshChainsLocked(st)
	before := slices.Clone(st.Chains)
	panes := map[string]bool{}
	for _, p := range s.cur.Panes {
		panes[p.ID] = true
	}
	if s.mateNames == nil {
		s.mateNames = map[string]string{}
	}
	for _, x := range slices.Concat(prev, s.cur.Sessions) {
		if len(st.TeamsOf(memberOf(x))) > 0 {
			s.mateNames[x.Pane] = x.Name
		}
	}
	var waiting map[string]recovery.Entry // read once, at the first member with no session
	var alive map[string]string
	if s.waitNames == nil {
		s.waitNames = map[string]string{}
	}
	kept := map[string]state.WaitView{}
	live := func(m chains.Member) bool {
		if x, ok := s.sessionOfLocked(m); ok {
			st.MarkSeen(m)
			s.mateNames[m.Pane] = x.Name
			return true
		}
		if waiting == nil && m.SessionID != "" {
			waiting, alive = s.waitingLocked()
		}
		if e, ok := waiting[m.SessionID]; ok && m.SessionID != "" {
			// Its pane went with its server, or its agent ended; recover
			// reopens it. Its pane id may name another agent on a new
			// server: no switch ends there, and no old unseen mark stays.
			st.Stay(m)
			st.MarkSeen(m)
			if _, had := s.waitNames[m.SessionID]; !had {
				// The name its mates knew, from the sample before the loss;
				// after a restart, its tmux session's from the record.
				name := e.Session
				if i := slices.IndexFunc(prev, func(x sample.Session) bool { return memberOf(x).Same(m) }); i >= 0 {
					name = prev[i].Name
				}
				s.waitNames[m.SessionID] = name // its mates hear it if it leaves
			}
			kept[m.SessionID] = state.WaitView{
				Name: s.waitNames[m.SessionID], Agent: e.Agent, Conversation: e.ConversationID,
				Since: e.Seen, Forget: e.Seen.Add(recovery.ExpireAfter), Why: waitWhy(e, alive),
			}
			return true
		}
		if !panes[m.Pane] {
			return false
		}
		_, other := s.sessionAtLocked(m.Pane)
		mv, moving := st.Moving(m)
		switch {
		case other:
			if _, ok := s.switchedToLocked(st, m); !ok {
				return false // another agent runs in its pane: it is not this match
			}
		case moving && now.Sub(mv.At) > moveLandsIn:
			return false // the switch started no agent
		}
		st.MarkUnseen(m, now)
		return true
	}
	left := st.Prune(live, now)
	s.tellLostLocked(st, prev, now) // before the save below: the store does not keep what it lost
	s.waiting = kept
	defer maps.DeleteFunc(s.mateNames, func(pane, _ string) bool { return !panes[pane] })
	defer maps.DeleteFunc(s.waitNames, func(id, _ string) bool { _, ok := waiting[id]; return !ok })
	maps.DeleteFunc(s.cleared, func(id string, _ bool) bool {
		return !slices.ContainsFunc(s.cur.Sessions, func(x sample.Session) bool { return x.SessionID == id })
	})
	maps.DeleteFunc(s.unnamed, func(m chains.Member, _ bool) bool {
		return !slices.ContainsFunc(s.cur.Sessions, func(x sample.Session) bool { return memberOf(x) == m })
	})
	s.noteChainsLocked(before)
	for _, l := range left {
		text := s.leftText(l, prev, panes)
		for _, c := range before {
			if c.ID != l.Chain {
				continue
			}
			for _, m := range c.Members {
				if !slices.ContainsFunc(left, func(o chains.Left) bool { return o.Who.Same(m) }) {
					st.Post(m, text, now)
				}
			}
		}
	}
	return s.saveChainsLocked() // also an inbox that changed: it writes only a change
}

// refreshChainsLocked renames each stored member whose pane, pid and start
// a session holds now under another id (a cleared chat), and tells if any
// changed, and moves a member that recover reopened to its new pane by its
// session id. A chained member that a clear renamed is told its chain at its
// next news. A sample that read no id keeps the one stored, so a clear seen
// through it is still a clear. A partial session list renames no one
// wrongly. Callers hold mu.
func (s *Service) refreshChainsLocked(st *chains.Store) bool {
	renamed := s.refreshMembersLocked(st)
	return s.nameTeamsLocked(st) || renamed
}

// nameTeamsLocked names each team an older build saved with no name, after
// its first member that has a session now, and tells if any got one.
// Callers hold mu.
func (s *Service) nameTeamsLocked(st *chains.Store) (named bool) {
	for i := range st.Chains {
		if st.Chains[i].Name != "" {
			continue
		}
		for _, m := range st.Chains[i].Members {
			if x, ok := s.sessionOfLocked(m); ok {
				st.Chains[i].Name, named = st.FreeName(x.Name), true
				break
			}
		}
	}
	return named
}

func (s *Service) refreshMembersLocked(st *chains.Store) bool {
	cur := func(m chains.Member) (chains.Member, bool) {
		if x, ok := s.switchedToLocked(st, m); ok {
			n := memberOf(x)
			if n.SessionID == "" {
				// It is told its chain once its id shows.
				if s.unnamed == nil {
					s.unnamed = map[chains.Member]bool{}
				}
				s.unnamed[n] = true
			} else {
				s.markClearedLocked(st, m, n)
			}
			return n, true
		}
		for _, x := range s.cur.Sessions {
			if x.Pane != "" && x.Pane == m.Pane && x.PID == m.PID && x.Start == m.Start {
				n := memberOf(x)
				if n.SessionID == "" {
					n.SessionID = m.SessionID
				}
				if m.SessionID != "" || s.unnamed[m] && n.SessionID != "" {
					delete(s.unnamed, m)
					s.markClearedLocked(st, m, n)
				}
				return n, true
			}
		}
		if m.SessionID != "" {
			// Reopened by recover: the same conversation in a new pane.
			if x, ok := s.sessionOfLocked(m); ok {
				return memberOf(x), true
			}
		}
		return chains.Member{}, false
	}
	renamed := st.Refresh(cur)
	if s.messageMembers == nil {
		return renamed // not read yet: a switch's move waits for them
	}
	s.renameMessagesLocked(cur)
	for _, mv := range slices.Clone(st.Moves) {
		if _, ok := s.switchedToLocked(st, mv.From); ok {
			st.Stay(mv.From)
			renamed = true
		}
	}
	return renamed
}

// moveChainsLocked records that a switch starts another agent in x's pane,
// or, with on false, that it did not, and saves on a change. Callers hold mu.
func (s *Service) moveChainsLocked(x sample.Session, on bool) error {
	st, m := s.chainsLocked(), memberOf(x)
	if on {
		st.Move(m, s.serverOfLocked(m.Pane), s.now())
	} else {
		st.Stay(m)
	}
	return s.saveChainsLocked() // it writes only a change
}

// markClearedLocked marks n, a new chat in m's place, to be told its chain at
// its next news. Callers hold mu.
func (s *Service) markClearedLocked(st *chains.Store, m, n chains.Member) {
	if len(st.TeamsOf(m)) == 0 || n.SessionID == m.SessionID {
		return
	}
	if s.cleared == nil {
		s.cleared = map[string]bool{}
	}
	s.cleared[n.SessionID] = true
}

// moveLandsIn is how long a switch's respawn has to show an agent in its
// pane; a move with none after it ends as a leave.
const moveLandsIn = 2 * time.Minute

// switchedToLocked is the agent a switch started in m's pane, once it
// shows there with another pid or start, with or without a session id.
// Callers hold mu.
func (s *Service) switchedToLocked(st *chains.Store, m chains.Member) (sample.Session, bool) {
	mv, ok := st.Moving(m)
	if !ok {
		return sample.Session{}, false
	}
	x, ok := s.sessionAtLocked(m.Pane)
	if !ok || x.PID == m.PID && x.Start == m.Start {
		return sample.Session{}, false
	}
	// Pane ids come again, and a person may start an agent there later: only
	// one that started in the switch's time is its agent.
	started := x.Started
	if started.IsZero() { // its agent does not say: a sample sees it soon after
		started = s.now()
	}
	if started.Before(mv.Since) || started.Sub(mv.At) > moveLandsIn || mv.Server != "" && mv.Server != s.serverOfLocked(m.Pane) {
		return sample.Session{}, false
	}
	return x, true
}

// serverOfLocked is the tmux server that pane is on, "" when the sample does
// not say. Callers hold mu.
func (s *Service) serverOfLocked(pane string) string {
	for _, p := range s.cur.Panes {
		if p.ID == pane && p.Server != "" {
			return recovery.Server(p.Server, p.ServerStart)
		}
	}
	return ""
}

// nameLocked is the name of m, which may be gone since the sample prev:
// its pane when nothing knows it. Callers hold mu.
func (s *Service) nameLocked(m chains.Member, prev []sample.Session) string {
	if x, ok := s.sessionOfLocked(m); ok {
		return x.Name
	}
	if i := slices.IndexFunc(prev, func(x sample.Session) bool { return memberOf(x).Same(m) }); i >= 0 {
		return prev[i].Name
	}
	if n, ok := s.waitNames[m.SessionID]; ok && m.SessionID != "" {
		return n // its pane id may name another agent now
	}
	return cmp.Or(s.mateNames[m.Pane], m.Pane)
}

// leftText is the news of l: the match is gone, or its switch started no
// agent in its pane, which still lives. Callers hold mu.
func (s *Service) leftText(l chains.Left, prev []sample.Session, panes map[string]bool) string {
	name := s.nameLocked(l.Who, prev)
	if _, agent := s.sessionAtLocked(l.Who.Pane); l.Moving && panes[l.Who.Pane] && !agent {
		return name + " left the chain: the switch started no agent"
	}
	return name + " left the chain"
}

// waitingLocked are the record entries of the conversations from a tmux
// server that no longer runs, or whose agent died, the OS killed, or
// ended for a cause not read yet, by conversation id, and the server of
// each socket the last sample read. A lost server is not a leave: recover
// can reopen each one, so its match keeps its teams until the record
// forgets it (#391). Callers hold mu.
func (s *Service) waitingLocked() (waiting map[string]recovery.Entry, alive map[string]string) {
	waiting = map[string]recovery.Entry{}
	if s.Recovery == nil {
		return waiting, nil
	}
	_, _, alive = recordable(nil, s.cur.Panes, nil)
	entries := s.Recovery.List()
	for _, e := range entries {
		if e.Lost(alive) || e.Dead || !e.Killed.IsZero() || e.Unjudged {
			waiting[e.ConversationID] = e
		}
	}
	maps.Copy(waiting, s.unjudgedLocked(entries, alive))
	return waiting, alive
}

// waitWhy is why e waits for recover, given the server of each socket.
func waitWhy(e recovery.Entry, alive map[string]string) string {
	switch {
	case !e.Killed.IsZero():
		return state.WaitKilled
	case e.Lost(alive):
		return ""
	default:
		return state.WaitStopped
	}
}

// sampleMissedLocked tells if the last sample did not read its sessions.
// Callers hold mu.
func (s *Service) sampleMissedLocked() bool {
	return slices.ContainsFunc(s.cur.Errors, func(e string) bool {
		return strings.HasPrefix(e, "tmux: ") || strings.HasPrefix(e, "proc: ")
	})
}

// chainsLocked is the store, read from ChainsPath at first use. A file that
// does not read stays where it is and is named on the doc; the chains live
// in memory until the file reads again. Callers hold mu.
func (s *Service) chainsLocked() *chains.Store {
	if s.Chains == nil || s.storeIsOff("chains") {
		s.readChainsLocked()
	}
	return s.Chains
}

// readChainsLocked reads ChainsPath, and takes its store only when it reads.
// It tells if it did. Callers hold mu.
func (s *Service) readChainsLocked() bool {
	if s.ChainsPath == "" {
		s.Chains = &chains.Store{}
		return true
	}
	st, err := chains.Load(s.ChainsPath)
	if err != nil {
		if s.Chains == nil {
			fmt.Fprintln(os.Stderr, "matchblox: chains.json did not read, so chains start empty:", err)
			s.Chains = st
		}
		s.StoreOff("chains", err)
		return false
	}
	s.Chains = st
	s.StoreOff("chains", nil)
	return true
}

// saveChainsLocked never writes a store that is off: the file it would
// replace may read again by now.
func (s *Service) saveChainsLocked() error {
	if s.ChainsPath == "" {
		return nil
	}
	if s.storeIsOff("chains") {
		if s.readChainsLocked() {
			return errors.New("chains.json reads again and holds its own chains: run that once more")
		}
	}
	return s.Chains.Save(s.ChainsPath) // off: an unchanged store skips, a changed one statefile refuses
}

// chainsView copies what the doc shows, so a later change to the store does
// not reach a doc already sent. Nil: no chain.
func chainsView(st *chains.Store, waiting map[string]state.WaitView) *state.ChainsView {
	if len(st.Chains) == 0 {
		return nil
	}
	v := &state.ChainsView{Chains: slices.Clone(st.Chains)}
	for i := range v.Chains {
		v.Chains[i].Members = slices.Clone(v.Chains[i].Members)
		for _, m := range v.Chains[i].Members {
			if slices.ContainsFunc(v.Mates, func(o state.MateView) bool { return o.Member.Same(m) }) {
				continue
			}
			mv := state.MateView{Member: m}
			mv.Inbox, mv.Full = st.InboxCount(m)
			mv.Unseen, _ = st.UnseenSince(m)
			if w, ok := waiting[m.SessionID]; ok && m.SessionID != "" {
				mv.Wait = &w
			}
			v.Mates = append(v.Mates, mv)
		}
	}
	return v
}

// elsewhereLocked is what a line from from to to adds when they work in
// different repos: " (in <repo>)", or " (in no repo matchblox knows)". "" when they share
// one, or either is gone. Callers hold mu.
func (s *Service) elsewhereLocked(from, to chains.Member) string {
	x, okFrom := s.sessionOfLocked(from)
	y, okTo := s.sessionOfLocked(to)
	if !okFrom || !okTo {
		return ""
	}
	repo, _, _ := gitscan.RepoOf(s.cur.Git, x.Cwd)
	if other, _, _ := gitscan.RepoOf(s.cur.Git, y.Cwd); repo == other {
		return ""
	}
	if repo == "" {
		return " (in no repo matchblox knows)"
	}
	return " (in " + gitscan.Name(s.cur.Git, repo) + ")"
}

func (s *Service) sessionOfLocked(m chains.Member) (sample.Session, bool) {
	for _, x := range s.cur.Sessions {
		if memberOf(x).Same(m) {
			return x, true
		}
	}
	return sample.Session{}, false
}

// tellLostLocked tells the sender of each line lost since the last sample
// why its match will not hear it: once for each match it sent to. Callers
// hold mu.
func (s *Service) tellLostLocked(st *chains.Store, prev []sample.Session, now time.Time) {
	type pair struct {
		from, to chains.Member
		why      string
	}
	told := map[pair]bool{}
	for _, l := range st.TakeLost() {
		p := pair{l.Item.From, l.To, l.Why}
		if told[p] {
			continue
		}
		told[p] = true
		name := s.nameLocked(p.to, prev)
		if name == p.to.Pane { // gone for longer than a sample, or since before a restart
			if m, err := s.Messages.Get(l.Item.ID); err == nil {
				name = cmp.Or(m.ToName, name)
			}
		}
		st.Post(p.from, didNotGet(name, p.why), now)
	}
}

// awaitJoin marks the session that chain unit u started in pane, in the
// tmux session name, to join u's chain once a sample finds it there. No
// pane: nothing tells the session, and it joins nothing.
func (s *Service) awaitJoin(u *stokerUnit, pane, name string) {
	if u == nil || s.chainIDOf(u) == "" || pane == "" {
		return
	}
	s.mu.Lock()
	u.joins = append(u.joins, &pendingJoin{pane: pane, name: name, at: s.now()})
	s.mu.Unlock()
}

// joinNewLocked puts each session a chain unit started in its chain, once
// the sample finds its agent in the pane the start made, in the tmux
// session of its name and in the chain's repo. A pane that is gone, or now
// holds another session or another agent, is let go, and so is one not
// found within stokerStartsIn. It saves on a join. Callers hold mu, and
// call joinedOut once they let it go: the joins are the units a session
// joined, and the lines what each failed join says on its unit's card.
func (s *Service) joinNewLocked(now time.Time) (out joins, err error) {
	if s.cur.Git == nil || s.sampleMissedLocked() {
		return out, nil
	}
	st := s.chainsLocked()
	for _, u := range s.family() {
		u.joins = slices.DeleteFunc(u.joins, func(j *pendingJoin) bool {
			late := now.Sub(j.at) >= stokerStartsIn
			if s.cur.At.Before(j.at) {
				return late // a sample from before the start
			}
			p := slices.IndexFunc(s.cur.Panes, func(p sample.Pane) bool { return p.ID == j.pane })
			if p < 0 {
				return true // gone
			}
			if name, _, _ := strings.Cut(s.cur.Panes[p].Target, ":"); name != j.name {
				return true // the pane moved to another session
			}
			i := slices.IndexFunc(s.cur.Sessions, func(x sample.Session) bool { return x.Pane == j.pane })
			if i < 0 {
				return late
			}
			x := s.cur.Sessions[i]
			switch {
			case x.TmuxSession() != j.name:
				return true
			case j.sessionID == "":
				j.sessionID = x.SessionID
			case x.SessionID != j.sessionID:
				return true // another agent runs there now
			}
			c, ok := chainByID(st, s.chainIDOf(u))
			if ok {
				if repo, _, _ := gitscan.RepoOf(s.cur.Git, x.Cwd); repo != c.Repo {
					return late
				}
			}
			if err := st.JoinID(s.chainIDOf(u), memberOf(x)); err != nil {
				text := fmt.Sprintf("%s did not join chain %s: %s", x.Name, chainName(c, s.cur.Sessions), err)
				if !ok {
					text = fmt.Sprintf("%s did not join chain %s: %s", x.Name, s.chainIDOf(u), err)
				}
				out.lines = append(out.lines, unitLine{u, familyLine(now, text)})
				return true
			}
			if !slices.Contains(out.units, u) {
				out.units = append(out.units, u)
			}
			return true
		})
	}
	if len(out.units) == 0 {
		return out, nil
	}
	return out, s.saveChainsLocked()
}

// joins is what joinNewLocked leaves to do out of mu.
type joins struct {
	units []*stokerUnit
	lines []unitLine
}

type unitLine struct {
	u *stokerUnit
	e stoker.Entry
}

// joinedOut writes the cards' lines of j, and hands each unit whose run
// is on the host's work on its new matches. It runs out of mu.
func (s *Service) joinedOut(j joins) {
	for _, l := range j.lines {
		_ = l.u.store.Append(l.e)
	}
	for _, u := range j.units {
		if u.store.Mode().On {
			s.handOver(u)
		}
	}
}

func chainByID(st *chains.Store, id string) (chains.Chain, bool) {
	i := slices.IndexFunc(st.Chains, func(c chains.Chain) bool { return c.ID == id })
	if i < 0 {
		return chains.Chain{}, false
	}
	return st.Chains[i], true
}

// noteChainsLocked queues for followChains each team of before that a
// change ended. Teams never merge. Callers hold mu.
func (s *Service) noteChainsLocked(before []chains.Chain) {
	st := s.chainsLocked()
	for _, c := range before {
		if !slices.ContainsFunc(st.Chains, func(o chains.Chain) bool { return o.ID == c.ID }) {
			s.chainLife = append(s.chainLife, c.ID)
		}
	}
}

// followChains stops the stoker of each team that ended since the last
// call: it says so on its card, its run ends and its agent quits. It runs
// out of mu.
func (s *Service) followChains(ctx context.Context) {
	s.mu.Lock()
	ended := s.chainLife
	s.chainLife = nil
	s.mu.Unlock()
	for _, id := range ended {
		if u := s.unitOfChain(id); u != nil {
			s.retire(ctx, u, "its chain ended", "its chain ended")
		}
	}
}

// retire stops chain unit u for good with text on its card: its link says
// it ended, each kill or go that waits for a y is dropped with why, its run
// ends and its agent quits. Its dir and card stay, for the morning card and
// the STOKER tab; the cap counts it no more, and no chain is its again.
func (s *Service) retire(ctx context.Context, u *stokerUnit, text, why string) {
	now := s.now()
	_ = u.store.Append(familyLine(now, text))
	if err := s.endLink(u); err != nil {
		_ = u.store.Append(familyLine(now, "its link did not change: "+err.Error()))
	}
	s.dropWaits(u, func(pane, _ string) (string, bool) {
		if x, ok := s.sessionAt(pane); ok && x.Name != "" {
			return x.Name, true
		}
		return pane, true
	}, why)
	if res := s.stokerAct(u, "off", now); res.Err != "" {
		_ = u.store.Append(familyLine(now, "its run did not end: "+res.Err))
	}
	if err := s.quitAgent(ctx, u); err != nil {
		_ = u.store.Append(familyLine(now, "its agent did not quit: "+err.Error()))
	}
}

// quitAgent ends chain unit u's agent and its tmux session, when it is
// there, with what waited to be typed into it or to join its chain.
func (s *Service) quitAgent(ctx context.Context, u *stokerUnit) error {
	if s.StokerServer == "" || !s.stokerThere(ctx, u) {
		return nil
	}
	if res := s.Actions.Do(ctx, advice.Action{Label: "quit the stoker", Steps: [][]string{s.stokerMux().KillSession(unitSession(u))}, Destructive: true}, "y"); res.Err != "" {
		return errors.New(res.Err)
	}
	s.mu.Lock()
	u.startedAt, u.brief, u.dropped, u.joins = time.Time{}, nil, nil, nil
	s.mu.Unlock()
	return nil
}
