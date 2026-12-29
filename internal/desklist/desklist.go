// Package desklist holds the rules of the desk's list: the group of each
// session, the order inside a group, and the chains that draw together.
// The console and the phone list both build from it, so a session sits in
// the same group, in the same place, on both screens.
package desklist

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// The groups of the list, by what each session needs from the person
// (design/0006 §5.1), in their order. The console's list, its sidebar and
// the phone draw these and no other (owner, 2026-12-05).
const (
	Waits = iota
	Ship  // work that waits to merge, in the order it merges (#743)
	Working
	Quiet
	Held
)

var GroupNames = [...]string{"NEEDS YOU", "SHIP", "WORKING", "QUIET", "HELD"}

// HostState is the last state one host sent.
type HostState struct {
	Name  string      `json:"name"`
	State proto.State `json:"state"`
}

// Input is every host's state, in host order: the machine that builds the
// list first.
type Input struct {
	Hosts []HostState `json:"hosts"`
}

// Key is a session's identity across hosts: PIDs repeat on two hosts.
type Key struct {
	Host string
	PID  int
}

func KeyOf(s sample.Session) Key { return Key{s.Host, s.PID} }

// ChainKey is a chain on a host: chains live on one host.
type ChainKey struct{ Host, ID string }

// Row is one listed session. Host is "" for the machine that builds the
// list, else the host's name; Session.Host is always the host's name.
type Row struct {
	Host    string
	Key     Key
	Session sample.Session
	Group   int  // the group it is listed under: its own, or its chain's
	Asks    bool // a drawn menu, a permit or a question
	Head    bool // the head row of a chain: its stoker's agent
	// Headless: a head whose agent is gone; it has no pane.
	Headless bool
	Chain    string // the chain of a row drawn in its block
	// Tag is the chain of a row in a chain but drawn outside its block: a
	// held member, a head with no block, or the one member left.
	Tag string
}

// Block is a chain drawn as one block: two or more listed members that are
// not held and not in SHIP, waiting members counted. Members and Held (the
// ones that stand alone in either group) are in team order;
// Step is the place of the first listed member, 1-based, in all Steps.
type Block struct {
	Members []Key
	Held    []Key
	Waits   int
	Step    int
	Steps   int
}

// Index is what the chains say of the listed sessions.
type Index struct {
	Of      map[Key]ChainKey          // the chain a session is in; a chain of one is no chain
	Need    map[ChainKey]int          // the neediest group of the chain's listed matches
	Present map[ChainKey]int          // the matches the host has
	Shown   map[ChainKey]int          // the matches in the list
	Heads   map[Key]state.ChainStoker // the head rows: the chain stoker of each
	Repo    map[ChainKey]string       // the repo label of a chain with a head
	Spots   Spots                     // where each match is in the sessions of Input
	Blocks  map[ChainKey]Block        // the chains drawn as a block
}

// BlockOf is chain k's block, if it is drawn as one.
func (ix Index) BlockOf(k ChainKey) (Block, bool) {
	b, ok := ix.Blocks[k]
	return b, ok
}

// HeadRow is the chain stoker whose head row s is.
func (ix Index) HeadRow(s sample.Session) (state.ChainStoker, bool) {
	u, ok := ix.Heads[KeyOf(s)]
	return u, ok
}

// NeedGroup is the group a session is listed in: own, its group, or the
// neediest of its chain's matches in the list. A hold beats the chain, and
// so does the merge queue: a held session is in HELD and nowhere else
// (#683), and one in SHIP moves no other there.
func (ix Index) NeedGroup(s sample.Session, own int) int {
	if own == Held || own == Ship {
		return own
	}
	if k, ok := ix.Of[KeyOf(s)]; ok {
		if n, ok := ix.Need[k]; ok {
			return min(own, n)
		}
	}
	return own
}

// WaitOf is the queue row of a session that waits: by its pane, or by its
// id outside tmux, where no pane tells sessions apart.
func WaitOf(q []queue.Item, s sample.Session) (queue.Item, bool) {
	for _, it := range q {
		if it.Host != s.Host {
			continue
		}
		if s.Pane != "" && it.Pane == s.Pane || s.Pane == "" && s.SessionID != "" && it.SessionID == s.SessionID {
			return it, true
		}
	}
	return queue.Item{}, false
}

// HoldOf is the hold on a session: by its id, or by its pane outside
// tmux's reach of ids.
func HoldOf(hs []proto.Hold, s sample.Session) (proto.Hold, bool) {
	for _, h := range hs {
		if s.SessionID != "" && h.SessionID == s.SessionID || s.SessionID == "" && s.Pane != "" && h.Pane == s.Pane {
			return h, true
		}
	}
	return proto.Hold{}, false
}

// GroupOf is the group of a session: held, head (a head row) and it, its
// queue row when waits, are what its host says of it. One that waits since
// yesterday is cold, not waiting; one the plan's limit stops can do nothing
// now. A spot in the merge queue goes before both.
func GroupOf(s sample.Session, held, head bool, it queue.Item, waits bool) int {
	if held {
		return Held
	}
	if s.AtMenu() || head && (s.Asks || s.Permits) { // a drawn menu, or a chain stoker's agent at one
		return Waits
	}
	asks := s.ReportsWait() || s.Asks || s.Permits || waits && (it.State == queue.StatePermission || it.State == queue.StateQuestion && !it.Reminder)
	if g, ok := SpotGroup(s, asks); ok {
		return g
	}
	switch {
	case s.Works():
		return Working
	case s.Age() != "idle" || s.Stopped():
		return Quiet
	case waits || s.ReportsWait():
		return Waits
	case len(s.Shells) > 0:
		return Working
	}
	return Quiet
}

// Asks tells if a session asks the person something: a drawn menu, a
// permit, an agent's own question, or an adapter's question.
func Asks(s sample.Session) bool { return s.AtMenu() || s.Permits || s.Asks || s.Ask != nil }

// IsStoker tells a session of the stoker's own tmux server.
func IsStoker(server string, s sample.Session) bool { return server != "" && s.Server() == server }

// TeamsOf are the teams s is in, in the order they formed: it draws in the
// first one's fuse.
func TeamsOf(cv *state.ChainsView, s sample.Session) []chains.Chain {
	if cv == nil {
		return nil
	}
	me := MemberOf(s)
	var out []chains.Chain
	for _, c := range cv.Chains {
		if slices.ContainsFunc(c.Members, me.Same) {
			out = append(out, c)
		}
	}
	return out
}

// MemberOf is a session as the chains name it.
func MemberOf(s sample.Session) chains.Member {
	return chains.Member{SessionID: s.SessionID, Pane: s.Pane, PID: s.PID, Start: s.Start}
}

// Alive tells if a chain stoker heads its chain: its run is on, or its
// agent runs or starts.
func Alive(u state.ChainStoker) bool {
	v := u.View
	return v.On || v.PaneUp || v.Starting
}

// HeadOf is the chain stoker that heads chain id's fuse among a host's
// stokers. An ended unit, or one that rests with no agent, heads nothing.
func HeadOf(us []state.ChainStoker, id string) (state.ChainStoker, bool) {
	for i := len(us) - 1; i >= 0; i-- {
		if u := us[i]; u.Chain == id && Alive(u) {
			return u, true
		}
	}
	return state.ChainStoker{}, false
}

// AgentOf is the session of chain stoker id's agent on host, whose stoker
// server is server: tmux session stoker-<id> on it.
func AgentOf(ss []sample.Session, host, server, id string) (sample.Session, bool) {
	for _, s := range ss {
		if s.Host == host && IsStoker(server, s) && s.TmuxSession() == sample.StokerSession+"-"+id {
			return s, true
		}
	}
	return sample.Session{}, false
}

// Headless is the head row of a chain stoker whose run is on and whose
// agent is gone: no pane, and a PID no process has.
func Headless(host, id string) sample.Session {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "s"))
	return sample.Session{Host: host, Name: sample.StokerSession, PID: -1 - n, Status: "idle"}
}

// RepoOf is the repository a session works in: the checkout its directory
// is in, else the directory's own name.
func RepoOf(git *proto.GitReport, s sample.Session) string {
	if repo, _, ok := proto.RepoOf(git, s.Cwd); ok {
		return filepath.Base(repo)
	}
	if s.Cwd == "" {
		return "no directory"
	}
	return filepath.Base(s.Cwd)
}

// Spots finds a chain's member in a list of sessions without a walk of
// every session for each member: the first index of each match, by its
// session id, and by its pane, pid and start with or without one.
type Spots struct {
	bySID     map[[2]string]int
	byPPS     map[ppsSpot]int
	byPPSOnly map[ppsSpot]int // the sessions with no session id
}

type ppsSpot struct {
	host, pane string
	pid        int
	start      uint64
}

func spotsOf(ss []sample.Session, stoker func(sample.Session) bool) Spots {
	sp := Spots{bySID: map[[2]string]int{}, byPPS: map[ppsSpot]int{}, byPPSOnly: map[ppsSpot]int{}}
	first := func(to map[ppsSpot]int, k ppsSpot, i int) {
		if _, ok := to[k]; !ok {
			to[k] = i
		}
	}
	for i, s := range ss {
		if stoker(s) {
			continue
		}
		pps := ppsSpot{s.Host, s.Pane, s.PID, s.Start}
		first(sp.byPPS, pps, i)
		if s.SessionID == "" {
			first(sp.byPPSOnly, pps, i)
		} else if _, ok := sp.bySID[[2]string{s.Host, s.SessionID}]; !ok {
			sp.bySID[[2]string{s.Host, s.SessionID}] = i
		}
	}
	return sp
}

// Spot is the first index of the session on host that mb names, as
// Member.Same matches; -1 for none.
func (sp Spots) Spot(host string, mb chains.Member) int {
	pps := ppsSpot{host, mb.Pane, mb.PID, mb.Start}
	if mb.SessionID == "" {
		if i, ok := sp.byPPS[pps]; ok {
			return i
		}
		return -1
	}
	at := -1
	if i, ok := sp.bySID[[2]string{host, mb.SessionID}]; ok {
		at = i
	}
	if i, ok := sp.byPPSOnly[pps]; ok && (at < 0 || i < at) {
		at = i
	}
	return at
}

// list is one Build: the input's lookups by host, and the index as it
// grows.
type list struct {
	in    Input
	at    map[string]int // a host's place in Input.Hosts
	queue []queue.Item
	all   []sample.Session
	ix    Index
	free  map[ChainKey]int // a chain's listed matches that are not held, and its waits
}

func (l *list) held(s sample.Session) bool {
	_, held := HoldOf(l.host(s.Host).Holds, s)
	return held
}

// alone: s is drawn outside its chain's block, held or in SHIP.
func (l *list) alone(s sample.Session) bool { return l.held(s) || l.groupOf(s) == Ship }

// waitsOf are the members of c on host that wait for recover.
func (l *list) waitsOf(host string, c chains.Chain) []chains.Member {
	cv := l.host(host).Chains
	if cv == nil {
		return nil
	}
	var out []chains.Member
	for _, mb := range c.Members {
		if slices.ContainsFunc(cv.Mates, func(v state.MateView) bool { return v.Wait != nil && v.Member.Same(mb) }) {
			out = append(out, mb)
		}
	}
	return out
}

func (l *list) host(name string) *proto.State { return &l.in.Hosts[l.at[name]].State }

func (l *list) isStoker(s sample.Session) bool { return IsStoker(l.host(s.Host).StokerServer, s) }

func (l *list) teamsOf(s sample.Session) []chains.Chain { return TeamsOf(l.host(s.Host).Chains, s) }

func (l *list) groupOf(s sample.Session) int {
	_, held := HoldOf(l.host(s.Host).Holds, s)
	_, head := l.ix.HeadRow(s)
	it, waits := WaitOf(l.queue, s)
	return GroupOf(s, held, head, it, waits)
}

func (l *list) needGroup(s sample.Session) int { return l.ix.NeedGroup(s, l.groupOf(s)) }

// Build lists every host's sessions, the stoker's own agents left out, in
// groups and in need order, each chain's matches together under its head.
func Build(in Input) ([]Row, Index) {
	l := &list{in: in, at: map[string]int{}}
	for i, h := range in.Hosts {
		if _, seen := l.at[h.Name]; !seen {
			l.at[h.Name] = i
		}
		for _, s := range h.State.Sessions {
			s.Host = h.Name
			l.all = append(l.all, s)
		}
		for _, it := range h.State.Queue {
			it.Host = h.Name
			l.queue = append(l.queue, it)
		}
	}
	// The stoker's own agent is not a lane: its waits show in the header.
	sessions := slices.DeleteFunc(slices.Clone(l.all), l.isStoker)
	need, since := map[Key]int{}, map[Key]time.Time{}
	for _, s := range sessions {
		need[KeyOf(s)] = l.groupOf(s)
		if it, ok := WaitOf(l.queue, s); ok {
			since[KeyOf(s)] = it.Since
		}
	}
	l.indexChains(sessions) // a chain's group is its neediest match's in the list
	sessions = l.addHeads(sessions, need, since)
	rank := l.groupRanks(sessions, need)
	use, place := l.useOf(sessions), l.placeOf(sessions)
	slices.SortStableFunc(sessions, func(a, b sample.Session) int {
		if c := rank[KeyOf(a)] - rank[KeyOf(b)]; c != 0 {
			return c // the groups keep their order; the order works inside them
		}
		// The person's own place leads inside a group, then their use: a
		// chain by its highest placed and its most used match, and inside a
		// chain each match by its own use.
		if c := cmp.Or(cmp.Compare(place(b), place(a)), cmp.Compare(use(b), use(a)), cmp.Compare(b.Use, a.Use)); c != 0 {
			return c
		}
		return needOrder(a, b, need, since, func(h string) int { return l.at[h] })
	})
	sessions = l.together(sessions)
	rows := make([]Row, 0, len(sessions))
	for _, s := range sessions {
		r := Row{Host: s.Host, Key: KeyOf(s), Session: s, Group: l.needGroup(s), Asks: Asks(s)}
		if l.at[s.Host] == 0 {
			r.Host = ""
		}
		if _, r.Head = l.ix.HeadRow(s); r.Head {
			r.Headless = s.PID < 0
		}
		if k, ok := l.ix.Of[r.Key]; ok {
			r.Chain = k.ID
		} else {
			r.Tag = l.tagOf(s)
		}
		rows = append(rows, r)
	}
	l.ix.Blocks = l.blocks(rows)
	if i := slices.IndexFunc(rows, inShip); i >= 0 {
		n := i
		for n < len(rows) && inShip(rows[n]) {
			n++
		}
		shipOrder(rows[i:n], func(h string) int { return l.at[h] })
	}
	return rows, l.ix
}

func inShip(r Row) bool { return r.Group == Ship }

// tagOf is the chain of a row drawn outside a block: a head's, else the
// first of its teams with another match here, held or not.
func (l *list) tagOf(s sample.Session) string {
	if u, ok := l.ix.HeadRow(s); ok {
		return u.Chain
	}
	for _, c := range l.teamsOf(s) {
		if l.ix.Present[ChainKey{s.Host, c.ID}] > 1 {
			return c.ID
		}
	}
	return ""
}

// blocks are the chains of rows drawn as a block, their members in team
// order and the step of the first listed member: its place among every
// step of the chain, held and waiting members counted.
func (l *list) blocks(rows []Row) map[ChainKey]Block {
	out := map[ChainKey]Block{}
	first := map[ChainKey]Key{}
	for _, r := range rows {
		if r.Chain == "" || r.Head {
			continue
		}
		k := ChainKey{r.Session.Host, r.Chain}
		if _, ok := first[k]; !ok {
			first[k] = r.Key
		}
	}
	for k := range l.ix.Need {
		c, ok := l.chainOf(k)
		if !ok {
			continue
		}
		waits := l.waitsOf(k.Host, c)
		b := Block{Waits: len(waits)}
		named := map[Key]bool{}
		before, step := 0, 0
		for _, mb := range c.Members {
			if slices.ContainsFunc(waits, mb.Same) {
				before++
				continue
			}
			for _, r := range rows {
				if r.Head || r.Session.Host != k.Host || !mb.Same(MemberOf(r.Session)) || named[r.Key] {
					continue
				}
				switch {
				case r.Chain == k.ID:
					b.Members = append(b.Members, r.Key)
					if r.Key == first[k] {
						step = len(b.Members) + before
					}
				case r.Tag == k.ID && (r.Group == Held || r.Group == Ship): // a member that stands alone is a step too
					b.Held = append(b.Held, r.Key)
					before++
				default:
					continue
				}
				named[r.Key] = true
			}
		}
		for _, r := range rows { // a listed match the team does not name comes after all
			if !r.Head && r.Chain == k.ID && r.Session.Host == k.Host && !named[r.Key] {
				b.Members = append(b.Members, r.Key)
				if r.Key == first[k] {
					step = len(b.Members) + before
				}
			}
		}
		if len(b.Members)+b.Waits < 2 {
			continue
		}
		b.Step, b.Steps = step, len(b.Members)+len(b.Held)+b.Waits
		out[k] = b
	}
	return out
}

// chainOf is chain k as its host's chains name it.
func (l *list) chainOf(k ChainKey) (chains.Chain, bool) {
	cv := l.host(k.Host).Chains
	if cv == nil {
		return chains.Chain{}, false
	}
	i := slices.IndexFunc(cv.Chains, func(c chains.Chain) bool { return c.ID == k.ID })
	if i < 0 {
		return chains.Chain{}, false
	}
	return cv.Chains[i], true
}

// indexChains works out which sessions are chained, and how needy their
// chains are, from the listed sessions. A chain is a block when two or more
// of its matches are listed and stand in no group alone, waiting members
// counted: a held match is a row of HELD and nowhere else (#683), and one
// that waits to merge a row of SHIP.
func (l *list) indexChains(listed []sample.Session) {
	ix := Index{Of: map[Key]ChainKey{}}
	present := map[ChainKey]int{}
	l.free = map[ChainKey]int{}
	for _, s := range listed {
		held := l.alone(s)
		for _, c := range l.teamsOf(s) { // a match in two teams is present in both
			k := ChainKey{s.Host, c.ID}
			present[k]++
			if !held {
				if _, seen := l.free[k]; !seen {
					l.free[k] = len(l.waitsOf(s.Host, c))
				}
				l.free[k]++
			}
		}
	}
	// A match draws in the first of its teams that is a block here.
	for _, s := range listed {
		if l.alone(s) {
			continue
		}
		for _, c := range l.teamsOf(s) {
			if k := (ChainKey{s.Host, c.ID}); l.free[k] > 1 {
				ix.Of[KeyOf(s)] = k
				break
			}
		}
	}
	ix.Present, ix.Need, ix.Shown = present, map[ChainKey]int{}, map[ChainKey]int{}
	for _, s := range listed {
		if k, ok := ix.Of[KeyOf(s)]; ok {
			g := l.groupOf(s)
			if n, seen := ix.Need[k]; !seen || g < n {
				ix.Need[k] = g
			}
			ix.Shown[k]++
			for _, c := range l.teamsOf(s) { // shown under its first team, not hidden from the others
				if o := (ChainKey{s.Host, c.ID}); o != k && ix.Present[o] > 1 {
					ix.Shown[o]++
				}
			}
		}
	}
	ix.Spots = spotsOf(l.all, l.isStoker)
	l.ix = ix
}

// useOf is the use a session is listed by: its own, or its chain's, the
// most any listed match of the chain has. A head row has none of its own.
func (l *list) useOf(ss []sample.Session) func(sample.Session) float64 {
	return l.byChain(ss, func(s sample.Session) float64 { return s.Use })
}

// placeOf is the place a session is listed by: its own, or its chain's,
// the highest any listed match of the chain has.
func (l *list) placeOf(ss []sample.Session) func(sample.Session) float64 {
	return l.byChain(ss, func(s sample.Session) float64 { return s.Place })
}

// byChain is v of a session, or for a chain's match the most v of any
// listed match of its chain.
func (l *list) byChain(ss []sample.Session, v func(sample.Session) float64) func(sample.Session) float64 {
	chain := map[ChainKey]float64{}
	for _, s := range ss {
		if k, ok := l.ix.Of[KeyOf(s)]; ok {
			chain[k] = max(chain[k], v(s))
		}
	}
	return func(s sample.Session) float64 {
		if k, ok := l.ix.Of[KeyOf(s)]; ok {
			return chain[k]
		}
		return v(s)
	}
}

// addHeads puts the head row of each chain in ss into ss, its need into
// the chain's and its group's rank and wait into need and since.
func (l *list) addHeads(ss []sample.Session, need map[Key]int, since map[Key]time.Time) []sample.Session {
	ix := &l.ix
	ix.Heads, ix.Repo = map[Key]state.ChainStoker{}, map[ChainKey]string{}
	var keys []ChainKey
	for k, n := range ix.Present { // a chain with its matches all held keeps its head
		if n > 1 {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b ChainKey) int { return cmp.Or(cmp.Compare(a.Host, b.Host), cmp.Compare(a.ID, b.ID)) })
	for _, k := range keys {
		h := l.host(k.Host)
		u, ok := HeadOf(h.Stokers, k.ID)
		if !ok {
			continue
		}
		for _, s := range ss {
			if ko, ok := ix.Of[KeyOf(s)]; ok && ko == k {
				// The console has always named a chain's repo from the
				// building machine's checkouts.
				ix.Repo[k] = RepoOf(l.in.Hosts[0].State.Git, s)
				break
			}
		}
		s, alive := AgentOf(l.all, k.Host, h.StokerServer, u.ID)
		if !alive {
			s = Headless(k.Host, u.ID)
		}
		r := KeyOf(s)
		ix.Heads[r] = u
		g := l.groupOf(s)
		need[r] = g
		if it, ok := WaitOf(l.queue, s); ok {
			since[r] = it.Since
		}
		if _, block := ix.Need[k]; block && g != Held && g != Ship { // a head with no block is a row of its own
			ix.Of[r] = k
			ix.Need[k] = min(ix.Need[k], g)
		}
		ss = append(ss, s)
	}
	return ss
}

// groupRanks is the place of each session's group in the list: the
// groups' own order.
func (l *list) groupRanks(sessions []sample.Session, need map[Key]int) map[Key]int {
	first := map[string]int{}
	for _, s := range sessions {
		g := GroupNames[l.needGroup(s)]
		if n, ok := first[g]; !ok || need[KeyOf(s)] < n {
			first[g] = need[KeyOf(s)]
		}
	}
	labels := slices.SortedFunc(maps.Keys(first), func(a, b string) int {
		if c := first[a] - first[b]; c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	rank := map[Key]int{}
	for _, s := range sessions {
		rank[KeyOf(s)] = slices.Index(labels, GroupNames[l.needGroup(s)])
	}
	return rank
}

// needOrder orders two sessions inside a group: who waits for the person,
// the oldest wait first; who works; then the quiet ones, the newest first:
// the oldest sink to the bottom. group holds the group of each session,
// since when it waits; a tie goes by name, then by host in hostOrder.
func needOrder(a, b sample.Session, group map[Key]int, since map[Key]time.Time, hostOrder func(string) int) int {
	ga := group[KeyOf(a)]
	c := ga - group[KeyOf(b)]
	switch {
	case c != 0:
	case ga == Waits:
		c = since[KeyOf(a)].Compare(since[KeyOf(b)])
	case ga == Quiet, ga == Held:
		c = cmp.Compare(a.Idle, b.Idle)
	}
	if c == 0 {
		c = strings.Compare(a.Name, b.Name)
	}
	if c == 0 {
		c = hostOrder(a.Host) - hostOrder(b.Host)
	}
	if c == 0 {
		c = a.PID - b.PID
	}
	return c
}

// together moves each chain's matches in a group next to the first of
// them, in need order, so its fuse is whole.
func (l *list) together(ss []sample.Session) []sample.Session {
	type block struct {
		k     ChainKey
		group int
	}
	out := make([]sample.Session, 0, len(ss))
	done := map[block]bool{}
	for _, s := range ss {
		k, ok := l.ix.Of[KeyOf(s)]
		if !ok {
			out = append(out, s)
			continue
		}
		b := block{k, l.needGroup(s)}
		if done[b] {
			continue
		}
		done[b] = true
		var mates []sample.Session
		for _, o := range ss {
			if ko, ok := l.ix.Of[KeyOf(o)]; ok && ko == k && l.needGroup(o) == b.group {
				mates = append(mates, o)
			}
		}
		slices.SortStableFunc(mates, func(a, b sample.Session) int {
			_, ha := l.ix.HeadRow(a)
			_, hb := l.ix.HeadRow(b)
			switch { // the head leads its chain
			case ha && !hb:
				return -1
			case hb && !ha:
				return 1
			}
			return l.groupOf(a) - l.groupOf(b)
		})
		out = append(out, mates...)
	}
	return out
}
