// Package chains holds the teams of matches that hear each other, and an
// inbox of news for each match. A match may be in several teams; each team
// hears only itself. It is pure data; the service decides when to join,
// prune and post.
package chains

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/statefile"
)

// The limits of an inbox. News and messages count apart: past NewsMax the
// oldest news goes, and at MessagesMax the next message is refused.
const (
	NewsMax     = 20
	MessagesMax = 100
)

// The refusals of Form and Join.
var (
	ErrOff  = errors.New("a match that is off takes no chains")
	ErrSelf = errors.New("a match cannot chain with itself")
	ErrIn   = errors.New("already in the chain")
)

// Member is one match. A session id names it when both sides have one; else
// its pane, pid and start do.
type Member struct {
	SessionID string `json:"session_id,omitempty"`
	Pane      string `json:"pane,omitempty"`
	PID       int    `json:"pid,omitempty"`
	Start     uint64 `json:"start,omitempty"`
}

// Same tells if o is the same match.
func (m Member) Same(o Member) bool {
	if m.SessionID != "" && o.SessionID != "" {
		return m.SessionID == o.SessionID
	}
	return m.Pane == o.Pane && m.PID == o.PID && m.Start == o.Start
}

func (m Member) key() string {
	if m.SessionID != "" {
		return m.SessionID
	}
	return fmt.Sprintf("%s/%d/%d", m.Pane, m.PID, m.Start)
}

// Chain is a team: matches on one host that all hear each other, in any
// repo. Name is the name of the match that started it, kept when that match
// leaves, until the owner renames the chain; "" in a store an older build
// saved, until the service names it.
// Repo is the repo of the match that formed it, "" for none, and does not
// follow later moves. Spark is when the chain last got news worth showing.
type Chain struct {
	ID      string    `json:"id"`
	Name    string    `json:"name,omitempty"`
	Repo    string    `json:"repo"`
	Members []Member  `json:"members"`
	Spark   time.Time `json:"spark,omitzero"`
}

// Item is one piece of news in an inbox, or a line a match sent: From is
// its sender, the zero Member for news. News of one Kind and Of is summed up
// when it is heard; with no Kind it stays a line of its own. Subject is a
// commit's. Owner is the GitHub owner a sent line's two matches shared, ""
// for none: a line with one needs no team. ID is a sent line's stored
// message, and Tries how often it was typed and did not show. seq is the
// order it was posted in.
type Item struct {
	At      time.Time `json:"at"`
	Text    string    `json:"text"`
	From    Member    `json:"from,omitzero"`
	Kind    string    `json:"kind,omitempty"`
	Of      Source    `json:"of,omitzero"`
	Subject string    `json:"subject,omitempty"`
	Owner   string    `json:"owner,omitempty"`
	// FromDir and ToDir are the folders the two worked in then.
	FromDir string `json:"from_dir,omitempty"`
	ToDir   string `json:"to_dir,omitempty"`
	ID      string `json:"id,omitempty"`
	Tries   int    `json:"tries,omitempty"`
	seq     uint64
}

// The kinds of news that are summed up, in the words of their line.
const (
	KindCommit = "committed"
	KindFinish = "finished"
)

// Source is the match that news is about, as its line names it: Where is
// " (in web)" when it works in another repo than the one that hears it.
type Source struct {
	Member
	Name  string `json:"name,omitempty"`
	Where string `json:"where,omitempty"`
}

func (it Item) isNews() bool { return it.From == (Member{}) }

// Why a sent line was lost before its match heard it, as its sender hears it.
const (
	LostUnchained = "you are no longer chained"
	LostOff       = "it takes no messages now"
	LostGone      = "it is gone"
)

// Lost is a sent line its match will not hear: To is the match.
type Lost struct {
	To   Member
	Item Item
	Why  string
}

// Left is a member that dropped out of a chain. Moving: it left while a
// switch waited for its new agent.
type Left struct {
	Who    Member
	Chain  string
	Moving bool
}

// Move is a switch that starts another agent in From's pane: the new agent
// takes From's place when it shows there. At is when its wait began, Since
// when the switch did, and Server the tmux server of the pane, "" when it is
// not known: another server gives the same pane id again.
type Move struct {
	From   Member    `json:"from"`
	At     time.Time `json:"at"`
	Since  time.Time `json:"since,omitzero"`
	Server string    `json:"server,omitempty"`
}

// Store is every chain of a host. The exported fields and the inboxes are
// saved: a line waits for a match that waits for recover, which may take
// days and service restarts.
type Store struct {
	Chains []Chain  `json:"chains,omitempty"`
	Off    []Member `json:"off,omitempty"`
	Moves  []Move   `json:"moves,omitempty"`
	// Unseen is when each member whose pane lives but shows no agent was
	// first missed, by its key.
	Unseen map[string]time.Time `json:"unseen,omitempty"`

	inbox map[string][]Item
	// boxOf is whose each inbox is: a match in no team has no other place
	// that names its pane.
	boxOf   map[string]Member
	dropped map[string]int
	lost    []Lost
	posted  uint64
	// renamed is the key each refreshed member had before, to the member it
	// is now: news given back under an old name reaches the match.
	renamed map[string]Member
	// wrote is what Save last wrote, and where: a Save with nothing new
	// writes nothing.
	wrote, wroteTo string
}

func (s *Store) isOff(m Member) bool {
	return slices.ContainsFunc(s.Off, m.Same)
}

func (s *Store) teamIndex(name string) int {
	return slices.IndexFunc(s.Chains, func(c Chain) bool { return c.Name == name })
}

// Form makes a new team of a and b, named name, or name-2, name-3 when this
// host has a team of that name already.
func (s *Store) Form(a, b Member, name, repo string) (Chain, error) {
	switch {
	case a.Same(b):
		return Chain{}, ErrSelf
	case s.isOff(a) || s.isOff(b):
		return Chain{}, ErrOff
	}
	c := Chain{ID: s.newID(a), Name: s.FreeName(name), Repo: repo, Members: []Member{a, b}}
	s.Chains = append(s.Chains, c)
	return c, nil
}

// FreeName is name, or name-2, name-3 when a team has it.
func (s *Store) FreeName(name string) string {
	free := name
	for n := 2; s.teamIndex(free) >= 0; n++ {
		free = name + "-" + strconv.Itoa(n)
	}
	return free
}

// Rename gives the team named team the name name. A name another team
// has is refused: the owner picks the name, so no -2 is added.
func (s *Store) Rename(team, name string) error {
	i := s.teamIndex(team)
	switch {
	case i < 0:
		return fmt.Errorf("no chain is named %s", team)
	case team == name:
		return nil
	case s.teamIndex(name) >= 0:
		return fmt.Errorf("a chain is named %s already", name)
	}
	s.Chains[i].Name = name
	return nil
}

// Join adds m to the team named team. ErrIn comes with the team.
func (s *Store) Join(m Member, team string) (Chain, error) {
	i := s.teamIndex(team)
	if i < 0 {
		return Chain{}, fmt.Errorf("no chain is named %s", team)
	}
	return s.joinAt(m, i)
}

func (s *Store) joinAt(m Member, i int) (Chain, error) {
	switch {
	case slices.ContainsFunc(s.Chains[i].Members, m.Same):
		return s.Chains[i], ErrIn
	case s.isOff(m):
		return Chain{}, ErrOff
	}
	c := &s.Chains[i]
	c.Members = append(slices.Clone(c.Members), m)
	return *c, nil
}

// LeaveTeam takes m out of the team named team; a team of one ends. It
// tells if m was in it.
func (s *Store) LeaveTeam(m Member, team string) bool {
	i := s.teamIndex(team)
	if i < 0 || !slices.ContainsFunc(s.Chains[i].Members, m.Same) {
		return false
	}
	s.leaveAt(m, i)
	return true
}

func (s *Store) leaveAt(m Member, i int) {
	c := &s.Chains[i]
	c.Members = slices.DeleteFunc(slices.Clone(c.Members), m.Same)
	if len(c.Members) < 2 {
		s.Chains = slices.Delete(s.Chains, i, i+1)
	}
	k := m.key()
	if len(s.inbox[k]) == 0 {
		return
	}
	s.inbox[k] = slices.DeleteFunc(s.inbox[k], func(it Item) bool {
		if it.isNews() || it.Owner != "" {
			return false
		}
		if _, shared := s.Shared(m, it.From); shared {
			return false
		}
		s.lost = append(s.lost, Lost{To: m, Item: it, Why: LostUnchained})
		return true
	})
	if len(s.inbox[k]) == 0 {
		s.empty(k)
	}
}

func (s *Store) empty(k string) {
	delete(s.inbox, k)
	delete(s.boxOf, k)
}

func (s *Store) newID(first Member) string {
	for n := 1; ; n++ {
		id := first.Pane + "#" + strconv.Itoa(n)
		if !slices.ContainsFunc(s.Chains, func(c Chain) bool { return c.ID == id }) {
			return id
		}
	}
}

// Leave takes m out of every team and drops its news. A line that needs no
// team stays.
func (s *Store) Leave(m Member) {
	k := m.key()
	var kept, rest []Item
	for _, it := range s.inbox[k] {
		if it.Owner != "" {
			kept = append(kept, it)
		} else {
			rest = append(rest, it)
		}
	}
	if len(kept) > 0 {
		s.inbox[k] = rest
	}
	s.leave(m, LostUnchained)
	s.put(m, kept, 0, false)
}

// leave takes m out of every team, and drops its inbox, each sent line of it
// lost for why: the ids of the teams it was in.
func (s *Store) leave(m Member, why string) (ids []string) {
	for _, it := range s.inbox[m.key()] {
		if !it.isNews() {
			s.lost = append(s.lost, Lost{To: m, Item: it, Why: why})
		}
	}
	s.empty(m.key())
	delete(s.dropped, m.key())
	for i := len(s.Chains) - 1; i >= 0; i-- {
		if slices.ContainsFunc(s.Chains[i].Members, m.Same) {
			ids = append(ids, s.Chains[i].ID)
			s.leaveAt(m, i)
		}
	}
	slices.Reverse(ids)
	return ids
}

// JoinID adds m to the team chainID with no ask: a session a chain's stoker
// started. A member of the team joins it again as a no-op. It fails when m
// is off or the team is gone.
func (s *Store) JoinID(chainID string, m Member) error {
	i := slices.IndexFunc(s.Chains, func(c Chain) bool { return c.ID == chainID })
	if i < 0 {
		return fmt.Errorf("chain %s is gone", chainID)
	}
	if _, err := s.joinAt(m, i); err != nil && !errors.Is(err, ErrIn) {
		return err
	}
	return nil
}

// SetOff makes m refuse chains (off leaves its chain too), or accept them again.
func (s *Store) SetOff(m Member, off bool) {
	if !off {
		s.Off = slices.DeleteFunc(s.Off, m.Same)
		return
	}
	s.leave(m, LostOff)
	if !s.isOff(m) {
		s.Off = append(s.Off, m)
	}
}

// Move records that a switch starts another agent in m's pane, on the tmux
// server named, at now. Also
// for a match that nothing here names: its stored messages move with it.
func (s *Store) Move(m Member, server string, now time.Time) {
	s.Stay(m)
	s.Moves = append(s.Moves, Move{From: m, At: now, Since: now, Server: server})
}

// Stay drops the move of m: its switch did not happen, or its new agent
// took its place.
func (s *Store) Stay(m Member) {
	s.Moves = slices.DeleteFunc(s.Moves, func(mv Move) bool { return mv.From.Same(m) })
}

// Restamp starts the wait of m's move again at now: the switch's respawn ran.
func (s *Store) Restamp(m Member, now time.Time) {
	if i := slices.IndexFunc(s.Moves, func(mv Move) bool { return mv.From.Same(m) }); i >= 0 {
		s.Moves[i].At = now
	}
}

// Moving is the move of m that waits for its new agent.
func (s *Store) Moving(m Member) (Move, bool) {
	i := slices.IndexFunc(s.Moves, func(mv Move) bool { return mv.From.Same(m) })
	if i < 0 {
		return Move{}, false
	}
	return s.Moves[i], true
}

// Refresh rewrites each member that cur names otherwise now, as a match
// whose session id changed, in the chains, the off list and the inboxes, with
// the senders of their lines. It tells if any changed.
func (s *Store) Refresh(cur func(Member) (Member, bool)) (changed bool) {
	renew := func(m *Member) {
		n, ok := cur(*m)
		if !ok || n == *m {
			return
		}
		if old, now := m.key(), n.key(); old != now {
			items, dropped := s.inbox[old], s.dropped[old]
			s.empty(old)
			delete(s.dropped, old)
			s.put(n, items, dropped, true)
			if at, ok := s.Unseen[old]; ok {
				delete(s.Unseen, old)
				s.Unseen[now] = at
			}
			if s.renamed == nil {
				s.renamed = map[string]Member{}
			}
			s.renamed[old] = n
		}
		*m, changed = n, true
	}
	for i := range s.Chains {
		for j := range s.Chains[i].Members {
			renew(&s.Chains[i].Members[j])
		}
	}
	for i := range s.Off {
		renew(&s.Off[i])
	}
	for _, k := range slices.Sorted(maps.Keys(s.boxOf)) {
		if m, ok := s.boxOf[k]; ok { // else renewed by now
			if renew(&m); m.key() == k {
				s.boxOf[k] = m
			}
		}
	}
	for _, items := range s.inbox {
		for i := range items {
			if !items[i].isNews() {
				renew(&items[i].From)
			}
		}
	}
	return changed
}

// Prune drops members that are gone, from every team they are in, the off
// marks of gone matches, teams of one, and the moves of a gone match nothing
// names any more. live tells if a match is still here. left has one entry
// for each team a gone member was in.
func (s *Store) Prune(live func(Member) bool, now time.Time) (left []Left) {
	var gone []Member
	for _, c := range s.Chains {
		for _, m := range c.Members {
			if !live(m) && !slices.ContainsFunc(gone, m.Same) {
				gone = append(gone, m)
			}
		}
	}
	for _, m := range gone {
		_, moving := s.Moving(m)
		why := LostGone
		if moving {
			why = LostUnchained // its pane lives, with no agent of this match
		}
		for _, id := range s.leave(m, why) {
			left = append(left, Left{Who: m, Chain: id, Moving: moving})
		}
	}
	for k, m := range s.boxOf {
		if !s.names(k) && !live(m) {
			s.leave(m, LostGone)
		}
	}
	for k := range s.dropped {
		if m := memberOfKey(k); s.boxOf[k] == (Member{}) && !s.names(k) && !live(m) {
			delete(s.dropped, k)
		}
	}
	s.Off = slices.DeleteFunc(s.Off, func(m Member) bool { return !live(m) })
	for _, mv := range slices.Clone(s.Moves) { // live may drop a move itself
		if !s.holds(mv.From.key()) && !live(mv.From) {
			s.Stay(mv.From)
		}
	}
	maps.DeleteFunc(s.renamed, func(_ string, now Member) bool { return !s.holds(now.key()) })
	maps.DeleteFunc(s.Unseen, func(k string, _ time.Time) bool { return !s.holds(k) })
	return left
}

// holds tells if any chain, off mark or inbox still names the key k.
func (s *Store) holds(k string) bool {
	return s.names(k) || len(s.inbox[k]) > 0 || s.dropped[k] > 0
}

// names tells if any chain or off mark names the key k.
func (s *Store) names(k string) bool {
	named := func(m Member) bool { return m.key() == k }
	return slices.ContainsFunc(s.Chains, func(c Chain) bool { return slices.ContainsFunc(c.Members, named) }) ||
		slices.ContainsFunc(s.Off, named)
}

// memberOfKey is the member that key k names: its session id, or its pane,
// pid and start.
func memberOfKey(k string) Member {
	pane, rest, ok := strings.Cut(k, "/")
	if !ok {
		return Member{SessionID: k}
	}
	pid, start, _ := strings.Cut(rest, "/")
	m := Member{Pane: pane}
	m.PID, _ = strconv.Atoi(pid)
	m.Start, _ = strconv.ParseUint(start, 10, 64)
	return m
}

// MarkUnseen notes that m's pane lives but shows no agent at now; the
// first miss stays.
func (s *Store) MarkUnseen(m Member, now time.Time) {
	if _, ok := s.Unseen[m.key()]; ok {
		return
	}
	if s.Unseen == nil {
		s.Unseen = map[string]time.Time{}
	}
	s.Unseen[m.key()] = now
}

// MarkSeen notes that m shows again.
func (s *Store) MarkSeen(m Member) {
	delete(s.Unseen, m.key())
}

// UnseenSince is when m was first missed, while its pane lives.
func (s *Store) UnseenSince(m Member) (time.Time, bool) {
	at, ok := s.Unseen[m.key()]
	return at, ok
}

// TeamsOf are the teams m is in, in the order they formed.
func (s *Store) TeamsOf(m Member) []Chain {
	var out []Chain
	for _, c := range s.Chains {
		if slices.ContainsFunc(c.Members, m.Same) {
			out = append(out, c)
		}
	}
	return out
}

// Team is the team named name.
func (s *Store) Team(name string) (Chain, bool) {
	if i := s.teamIndex(name); i >= 0 {
		return s.Chains[i], true
	}
	return Chain{}, false
}

// Shared is the first team that holds both a and b.
func (s *Store) Shared(a, b Member) (Chain, bool) {
	for _, c := range s.TeamsOf(a) {
		if slices.ContainsFunc(c.Members, b.Same) {
			return c, true
		}
	}
	return Chain{}, false
}

// Mates are the other members of every team m is in, each once.
func (s *Store) Mates(m Member) []Member {
	var out []Member
	for _, c := range s.TeamsOf(m) {
		for _, o := range c.Members {
			if !o.Same(m) && !slices.ContainsFunc(out, o.Same) {
				out = append(out, o)
			}
		}
	}
	return out
}

// Spark marks the chain as having news worth showing at now.
func (s *Store) Spark(chainID string, now time.Time) {
	for i := range s.Chains {
		if s.Chains[i].ID == chainID {
			s.Chains[i].Spark = now
		}
	}
}

// Post puts news in to's inbox. Past NewsMax the oldest is dropped and counted.
func (s *Store) Post(to Member, text string, now time.Time) {
	s.PostNews(to, Item{At: now, Text: text})
}

// PostNews is Post for news that may be summed up. Its Text is the line it
// makes alone, which an older matchblox shows too.
func (s *Store) PostNews(to Member, it Item) { s.post(to, it) }

// PostLine puts a line that it.From sent in to's inbox. When to has
// MessagesMax lines it has not heard, it gives a FullError and drops nothing.
func (s *Store) PostLine(to Member, it Item) error {
	unread := 0
	for _, it := range s.inbox[to.key()] {
		if !it.isNews() {
			unread++
		}
	}
	if unread >= MessagesMax {
		return &FullError{To: to, Unread: unread}
	}
	s.post(to, it)
	return nil
}

func (s *Store) post(to Member, it Item) {
	s.posted++
	it.seq = s.posted
	s.put(to, []Item{it}, 0, false)
}

// FullError refuses a line to a match with too many unread ones.
type FullError struct {
	To     Member
	Unread int
}

func (e *FullError) Error() string {
	return fmt.Sprintf("%s has %d unread messages", cmp.Or(e.To.Pane, e.To.SessionID), e.Unread)
}

// Lose marks a line to that its match will not hear, for why.
func (s *Store) Lose(to Member, it Item, why string) {
	s.lost = append(s.lost, Lost{To: to, Item: it, Why: why})
}

// HasLine tells if m's inbox holds a line a match sent.
func (s *Store) HasLine(m Member) bool {
	return slices.ContainsFunc(s.inbox[m.key()], func(it Item) bool { return !it.isNews() })
}

// Lines are the lines matches sent that wait in m's inbox, oldest first.
func (s *Store) Lines(m Member) []Item {
	return slices.DeleteFunc(slices.Clone(s.inbox[m.key()]), Item.isNews)
}

// TakeLine takes line, one of Lines, from m's inbox. It tells if it was there
// still.
func (s *Store) TakeLine(m Member, line Item) bool {
	k := m.key()
	i := slices.IndexFunc(s.inbox[k], func(it Item) bool { return it.seq == line.seq })
	if i < 0 {
		return false
	}
	s.inbox[k] = slices.Delete(slices.Clone(s.inbox[k]), i, i+1)
	if len(s.inbox[k]) == 0 {
		s.empty(k)
	}
	return true
}

// TakeLost empties the sent lines lost since it last ran.
func (s *Store) TakeLost() []Lost {
	l := s.lost
	s.lost = nil
	return l
}

// InboxCount is how many items m's inbox holds, and if any were dropped
// since m last took it.
func (s *Store) InboxCount(m Member) (n int, full bool) {
	k := m.key()
	return len(s.inbox[k]), s.dropped[k] > 0
}

// put adds items to m's inbox in the order they were posted when back
// (given back after what came since), with dropped more dropped. Past
// NewsMax the oldest news goes and is counted; a sent line always stays.
func (s *Store) put(m Member, items []Item, dropped int, back bool) {
	if s.inbox == nil {
		s.inbox, s.boxOf, s.dropped = map[string][]Item{}, map[string]Member{}, map[string]int{}
	}
	k := m.key()
	items = append(slices.Clone(s.inbox[k]), items...)
	if back {
		slices.SortStableFunc(items, func(a, b Item) int { return cmp.Compare(a.seq, b.seq) })
	}
	over := -NewsMax
	for _, it := range items {
		if it.isNews() {
			over++
		}
	}
	items = slices.DeleteFunc(items, func(it Item) bool {
		if over <= 0 || !it.isNews() {
			return false
		}
		over--
		dropped++
		return true
	})
	if len(items) > 0 {
		s.inbox[k], s.boxOf[k] = items, m
	}
	if dropped > 0 {
		s.dropped[k] += dropped
	}
}

// Taken is what Take emptied from an inbox: its items, and how many were
// dropped before them.
type Taken struct {
	Items   []Item
	Dropped int
}

// Texts are the texts of t's items, with a last one that counts the dropped.
// News of one kind and source is one text, in the place of the newest.
func (t Taken) Texts() []string {
	type group struct {
		kind string
		of   Source
	}
	count, seen := map[group]int{}, map[group]int{}
	for _, it := range t.Items {
		count[group{it.Kind, it.Of}]++
	}
	var out []string
	for _, it := range t.Items {
		g := group{it.Kind, it.Of}
		if it.Kind == "" || count[g] == 1 {
			out = append(out, it.Text)
			continue
		}
		if seen[g]++; seen[g] < count[g] {
			continue
		}
		text := fmt.Sprintf("%s %s %d times", it.Of.Name, it.Kind, count[g])
		if it.Subject != "" {
			text += fmt.Sprintf(", last %q", it.Subject) // quoted: it can end no line
		}
		out = append(out, text+it.Of.Where)
	}
	if t.Dropped > 0 && len(out) > 0 {
		out = append(out, fmt.Sprintf("and %d more", t.Dropped))
	}
	return out
}

// Take empties m's inbox and returns what it held.
func (s *Store) Take(m Member) Taken {
	k := m.key()
	t := Taken{Items: s.inbox[k], Dropped: s.dropped[k]}
	s.empty(k)
	delete(s.dropped, k)
	return t
}

// GiveBack puts what Take emptied back in m's inbox, in the order it was
// posted: before what came since.
func (s *Store) GiveBack(m Member, t Taken) {
	if len(t.Items) == 0 {
		return
	}
	for range s.renamed { // no more steps than names: two could name each other
		now, ok := s.renamed[m.key()]
		if !ok {
			break
		}
		m = now
	}
	s.put(m, t.Items, t.Dropped, true)
}

// saved is the Store as chains.json holds it. A file with no inbox (saved
// before inboxes were) loads with empty ones; an older matchblox ignores
// the inbox of a newer file. InboxOf is not in a file from before it was: an
// inbox's key names its match there.
type saved struct {
	statefile.Head
	*plainStore
	Inbox   map[string][]Item `json:"inbox,omitempty"`
	InboxOf map[string]Member `json:"inbox_of,omitempty"`
	Dropped map[string]int    `json:"dropped,omitempty"`
}

type plainStore Store // Store's fields, with no MarshalJSON

const format = 2

func file(path string) statefile.File {
	return statefile.File{
		Dir: filepath.Dir(path), Name: filepath.Base(path), Format: format,
		Steps: map[int]func([]byte) ([]byte, error){1: resave},
	}
}

// resave turns format 1 into 2: the same body, less what this build drops.
func resave(b []byte) ([]byte, error) {
	var s Store
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return json.Marshal(&s)
}

// MarshalJSON saves the exported fields and the inboxes.
func (s *Store) MarshalJSON() ([]byte, error) {
	return json.Marshal(saved{statefile.Head{Format: format, WrittenBy: statefile.Build}, (*plainStore)(s), s.inbox, s.boxOf, s.dropped})
}

// UnmarshalJSON loads what MarshalJSON saved. Each item is numbered again
// in the order its inbox holds it, which is the order it was posted in.
func (s *Store) UnmarshalJSON(b []byte) error {
	v := saved{plainStore: (*plainStore)(s)}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	s.inbox, s.dropped = v.Inbox, v.Dropped
	if s.inbox == nil {
		s.inbox = map[string][]Item{}
	}
	if s.dropped == nil {
		s.dropped = map[string]int{}
	}
	s.boxOf = map[string]Member{}
	for k := range s.inbox {
		if m, ok := v.InboxOf[k]; ok && m.key() == k {
			s.boxOf[k] = m
		} else {
			s.boxOf[k] = memberOfKey(k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.inbox)) {
		for i := range s.inbox[k] {
			s.posted++
			s.inbox[k][i].seq = s.posted
		}
	}
	return nil
}

// Load reads path, migrating an older format. A missing file is an empty
// store, which Save does not write there. A file that is newer or does not
// read gives its error and an empty store; Save writes that store only once
// it changes, and statefile refuses while the file is newer or broken. Save
// writes to path only what differs from what Load read.
func Load(path string) (*Store, error) {
	s := &Store{}
	err := file(path).Read(s)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		s = &Store{}
	}
	b, merr := json.Marshal(s)
	if merr != nil {
		return nil, merr
	}
	s.wrote, s.wroteTo = string(b), path
	return s, err
}

// Save replaces path atomically, when the store changed since it last
// wrote there.
func (s *Store) Save(path string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if path == s.wroteTo && string(b) == s.wrote {
		return nil
	}
	if err := file(path).Write(json.RawMessage(b)); err != nil {
		return err
	}
	s.wrote, s.wroteTo = string(b), path
	return nil
}
