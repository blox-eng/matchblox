package service

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// pair is a match that was told of another in its repo.
type pair struct{ to, of chains.Member }

// delivery is the news of one hook's ask: its text, and what it took from
// the store and would mark as told, held until the hook says it heard it.
type delivery struct {
	text    string
	me      chains.Member
	taken   chains.Taken
	notices map[pair][2]string
	cleared string // the session id told its chain after a /clear
	record  struct {
		session string
		sum     [32]byte
	}
}

// newsHeardWait is how long the service holds news a hook took before it
// gives it back, unheard.
var newsHeardWait = 200 * time.Millisecond

// newsMax is the most of one news text, in UTF-16 units, as Claude Code
// counts: it shows an agent only the start of a hook's text over 10,000. The
// rest is for what the hook prints with it.
const newsMax = 9000

func newsLen(text string) (n int) {
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

// inboxNews is the oldest of t, as many as fit in room and at least one, and
// their block. later is what did not fit.
func inboxNews(t chains.Taken, room int) (block string, now chains.Taken, later []chains.Item) {
	for n := 1; n <= len(t.Items); n++ {
		part := chains.Taken{Items: t.Items[:n:n], Dropped: t.Dropped}
		b := "[matchblox] since your last turn:\n  " + strings.Join(part.Texts(), "\n  ")
		if n > 1 && newsLen(b) > room {
			return block, now, t.Items[n-1:]
		}
		block, now = b, part
	}
	return block, now, nil
}

// news is what the match in n.Pane has not heard yet, in blocks: its inbox,
// its task record's fix, then the same-repo matches it can chain with. It
// takes from the inbox what fits in newsMax, and leaves the rest for the next
// ask; heard marks what it took as told, unheard gives it back.
func (s *Service) news(n proto.News) delivery {
	s.mu.Lock()
	x, ok := s.sessionAtLocked(n.Pane)
	if !ok {
		s.mu.Unlock()
		return delivery{}
	}
	d := delivery{me: memberOf(x), taken: s.chainsLocked().Take(memberOf(x))}
	s.mu.Unlock()
	// Out of mu: it may run git.
	var lost []chains.Lost
	var waits []chains.Item
	d.taken.Items = slices.DeleteFunc(d.taken.Items, func(it chains.Item) bool {
		if it.From == (chains.Member{}) {
			return false
		}
		no := s.mayStillReach(it, x)
		switch {
		case no.unread:
			waits = append(waits, it)
		case no.late != "":
			lost = append(lost, chains.Lost{To: d.me, Item: it, Why: no.late})
		}
		return no.late != ""
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.chainsLocked()
	for _, l := range lost {
		st.Lose(l.To, l.Item, l.Why)
	}
	var blocks []string
	if line := s.clearedLocked(st, x); line != "" {
		d.cleared = x.SessionID
		blocks = append(blocks, line)
	}
	// Codex runs no hooks, so it never asks for news: the row's flag is all
	// it shows.
	id, task := cmp.Or(x.SessionID, x.Pane), ""
	if r := s.records[id]; r.flag != "" && !r.told && !r.held {
		d.record.session, d.record.sum = id, r.sum
		task = "[matchblox] your task " + r.flag + ". " + r.fix
	}
	inbox, now, later := inboxNews(d.taken, newsMax-newsLen(strings.Join(blocks, "")+task))
	d.taken = now
	st.GiveBack(d.me, chains.Taken{Items: append(waits, later...)})
	for _, b := range []string{inbox, task} {
		if b != "" {
			blocks = append(blocks, b)
		}
	}
	if !slices.ContainsFunc(st.Off, d.me.Same) && s.ChainsNotice {
		var notices []string
		notices, d.notices = s.noticesLocked(st, x, newsMax-newsLen(strings.Join(blocks, "\n\n")))
		blocks = append(blocks, notices...)
	}
	d.text = strings.Join(blocks, "\n\n")
	s.holdLocked(d, true)
	return d
}

// holdLocked marks d's notices as held by a delivery, or no longer.
// Callers hold mu.
func (s *Service) holdLocked(d delivery, held bool) {
	if s.heldNotices == nil {
		s.heldNotices = map[pair]bool{}
	}
	for p := range d.notices {
		if held {
			s.heldNotices[p] = true
		} else {
			delete(s.heldNotices, p)
		}
	}
	if d.cleared != "" {
		if held {
			if s.heldCleared == nil {
				s.heldCleared = map[string]bool{}
			}
			s.heldCleared[d.cleared] = true
		} else {
			delete(s.heldCleared, d.cleared)
		}
	}
	if r, ok := s.records[d.record.session]; ok && r.sum == d.record.sum {
		r.held = held
		s.records[d.record.session] = r
	}
}

// heard marks d's notices as told, and tells the sender of each line in
// it that its match got it.
func (s *Service) heard(d delivery) {
	now := s.now()
	for _, it := range d.taken.Items {
		s.arrived(it.ID, now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdLocked(d, false)
	s.toldSendersLocked(d)
	delete(s.cleared, d.cleared)
	if r, ok := s.records[d.record.session]; ok && r.sum == d.record.sum {
		r.told = true
		s.records[d.record.session] = r
	}
	for p, b := range d.notices {
		if s.noticed == nil {
			s.noticed = map[pair][2]string{}
		}
		s.noticed[p] = b
	}
	s.saveTakenLocked()
}

// saveTakenLocked saves the chains once a match took its inbox: a restart
// before the next sample's save would give the match its lines again.
// Callers hold mu.
func (s *Service) saveTakenLocked() {
	if err := s.saveChainsLocked(); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: chains.json:", err)
	}
}

// unheard gives d's news back to the front of its inbox, and its requests
// and notices back to the next hook.
func (s *Service) unheard(d delivery) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdLocked(d, false)
	s.chainsLocked().GiveBack(d.me, d.taken)
}

// clearedLocked is the line that tells x, whose chat a /clear started
// afresh, who it is chained with: once, "" when there is nothing to tell.
// Callers hold mu.
func (s *Service) clearedLocked(st *chains.Store, x sample.Session) string {
	if !s.cleared[x.SessionID] || s.heldCleared[x.SessionID] {
		return ""
	}
	var names []string
	for _, m := range st.Mates(memberOf(x)) {
		if y, ok := s.sessionOfLocked(m); ok {
			names = append(names, y.Name)
		}
	}
	if len(names) == 0 {
		delete(s.cleared, x.SessionID)
		return ""
	}
	slices.Sort(names)
	return "[matchblox] you are chained with " + strings.Join(names, ", ") + ". To leave, run: matchblox unchain"
}

// noticesLocked tells x of each match in its repo it is not chained with: once per pair, again after either changes
// branch. It returns the lines that fit in room, and the branches of each
// pair they tell. Callers hold mu.
func (s *Service) noticesLocked(st *chains.Store, x sample.Session, room int) ([]string, map[pair][2]string) {
	maps.DeleteFunc(s.noticed, func(p pair, _ [2]string) bool {
		_, to := s.sessionOfLocked(p.to)
		_, of := s.sessionOfLocked(p.of)
		return !to || !of
	})
	repo, wt, ok := gitscan.RepoOf(s.cur.Git, x.Cwd)
	if !ok {
		return nil, nil
	}
	me := memberOf(x)
	mates := st.Mates(me)
	var out []string
	told := map[pair][2]string{}
	for _, y := range s.cur.Sessions {
		other := memberOf(y)
		yRepo, yWt, ok := gitscan.RepoOf(s.cur.Git, y.Cwd)
		if !ok || yRepo != repo || y.Host != x.Host || other.Same(me) || slices.ContainsFunc(mates, other.Same) ||
			slices.ContainsFunc(st.Off, other.Same) {
			continue
		}
		p, branches := pair{me, other}, [2]string{s.branchLocked(wt), s.branchLocked(yWt)}
		if was, ok := s.noticed[p]; ok && was == branches || s.heldNotices[p] {
			continue
		}
		on := branches[1]
		if on == "" || on == "HEAD" {
			on = "a detached HEAD"
		}
		line := fmt.Sprintf("[matchblox] %s also works in %s, on %s.\n  To hear from it, run: matchblox chain %s",
			y.Name, filepath.Base(repo), on, y.Name)
		if room -= newsLen(line) + 2; room < 0 { // 2: the empty line before it
			break
		}
		told[p] = branches
		out = append(out, line)
	}
	return out, told
}

// branchLocked is wt's branch: the last HEAD read of a chained worktree,
// else the git scan's. "" or "HEAD": detached. Callers hold mu.
func (s *Service) branchLocked(wt string) string {
	if h, ok := s.heads[wt]; ok {
		return h.branch
	}
	if s.cur.Git != nil {
		for _, r := range s.cur.Git.Repos {
			for _, w := range r.Worktrees {
				if w.Path == wt {
					return w.Branch
				}
			}
		}
	}
	return ""
}

// toldSendersLocked tells the sender of each line d took that its match
// heard it, and sparks the team they share. Callers hold mu.
func (s *Service) toldSendersLocked(d delivery) {
	st, now := s.chainsLocked(), s.now()
	name := d.me.Pane
	if x, ok := s.sessionOfLocked(d.me); ok {
		name = x.Name
	}
	for _, it := range d.taken.Items {
		if it.From == (chains.Member{}) {
			continue
		}
		st.Post(it.From, gotYourLine(name, "heard", now), now)
		if c, ok := st.Shared(it.From, d.me); ok {
			st.Spark(c.ID, now)
		}
	}
}
