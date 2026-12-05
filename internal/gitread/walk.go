package gitread

import (
	"container/heap"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// byDate is a queue of commits, newest first, the first queued first
// among equals: git's walk order.
type byDate struct {
	items []dated
	seq   int
}

type dated struct {
	c   *object.Commit
	seq int
}

func (q *byDate) Len() int { return len(q.items) }
func (q *byDate) Less(i, j int) bool {
	a, b := q.items[i], q.items[j]
	if !a.c.Committer.When.Equal(b.c.Committer.When) {
		return a.c.Committer.When.After(b.c.Committer.When)
	}
	return a.seq < b.seq
}
func (q *byDate) Swap(i, j int) { q.items[i], q.items[j] = q.items[j], q.items[i] }
func (q *byDate) Push(x any)    { q.items = append(q.items, x.(dated)) }
func (q *byDate) Pop() any {
	last := q.items[len(q.items)-1]
	q.items = q.items[:len(q.items)-1]
	return last
}
func (q *byDate) put(c *object.Commit) {
	q.seq++
	heap.Push(q, dated{c, q.seq})
}
func (q *byDate) get() *object.Commit { return heap.Pop(q).(dated).c }

// walk is a revision walk: the commits reachable from pos and from no
// commit of neg, in git's order.
type walk struct {
	pos, neg []plumbing.Hash
	max      int // 0: no limit
	topo     bool
	ancestry bool
	roots    bool // only commits without parents
	reverse  bool
}

// revs reads args as git's revisions: a rev, ^rev, a..b, a...b, --not,
// --branches and --tags. With ignoreMissing a rev that names nothing is
// left out.
func (r *repo) revs(w *walk, args []string, ignoreMissing bool) error {
	not := false
	add := func(spec string, negative bool) error {
		h, err := r.rev(spec)
		if err == nil {
			h, err = r.peel(h)
		}
		switch {
		case err != nil && ignoreMissing:
			return nil
		case err != nil:
			return err
		case negative != not:
			w.neg = append(w.neg, h)
		default:
			w.pos = append(w.pos, h)
		}
		return nil
	}
	orHead := func(s string) string {
		if s == "" {
			return "HEAD"
		}
		return s
	}
	for _, a := range args {
		switch {
		case a == "--not":
			not = !not
		case a == "--branches" || a == "--tags":
			prefix := map[string]string{"--branches": "refs/heads/", "--tags": "refs/tags/"}[a]
			refs, err := r.refs(prefix)
			if err != nil {
				return err
			}
			for _, ref := range refs {
				if h, err := r.peel(ref.hash); err == nil {
					if not {
						w.neg = append(w.neg, h)
					} else {
						w.pos = append(w.pos, h)
					}
				}
			}
		case strings.Contains(a, "..."):
			x, y, _ := strings.Cut(a, "...")
			hx, errx := r.rev(orHead(x))
			hy, erry := r.rev(orHead(y))
			if errx != nil || erry != nil {
				if ignoreMissing {
					continue
				}
				return errUnknown
			}
			if err := add(orHead(x), false); err != nil {
				return err
			}
			if err := add(orHead(y), false); err != nil {
				return err
			}
			bases, err := r.mergeBases(hx, hy)
			if err != nil {
				return err
			}
			if not {
				w.pos = append(w.pos, bases...)
			} else {
				w.neg = append(w.neg, bases...)
			}
		case strings.Contains(a, ".."):
			x, y, _ := strings.Cut(a, "..")
			if err := add(orHead(x), true); err != nil {
				return err
			}
			if err := add(orHead(y), false); err != nil {
				return err
			}
		case strings.HasPrefix(a, "^"):
			if err := add(a[1:], true); err != nil {
				return err
			}
		case strings.HasPrefix(a, "-"):
			return unsupported(a)
		default:
			if err := add(a, false); err != nil {
				return err
			}
		}
	}
	return nil
}

const (
	seen = 1 << iota
	uninteresting
	done
)

// run walks w as git's limited walk does: by date, until every commit
// left to read is one neg reaches.
func (r *repo) run(w walk) ([]*object.Commit, error) {
	mark := map[plumbing.Hash]uint8{}
	q := &byDate{}
	add := func(h plumbing.Hash, unint bool) error {
		if m := mark[h]; m&seen != 0 {
			if unint && m&uninteresting == 0 {
				return r.markUninteresting(mark, h)
			}
			return nil
		}
		c, err := r.commit(h)
		if err != nil {
			if unint {
				return nil // a commit the boundary lacks
			}
			return err
		}
		mark[h] = seen
		if unint {
			mark[h] |= uninteresting
		}
		q.put(c)
		return nil
	}
	for _, h := range w.neg {
		if err := add(h, true); err != nil {
			return nil, err
		}
	}
	for _, h := range w.pos {
		if err := add(h, false); err != nil {
			return nil, err
		}
	}
	early := len(w.neg) == 0 && !w.topo && !w.ancestry && !w.roots && !w.reverse && w.max > 0
	var out []*object.Commit
	slop := 5
	for q.Len() > 0 {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		c := q.get()
		unint := mark[c.Hash]&uninteresting != 0
		mark[c.Hash] |= done
		for _, p := range r.parents(c) {
			if err := add(p, unint); err != nil {
				return nil, err
			}
		}
		if unint {
			if r.stillInteresting(q, mark, c) {
				slop = 5
			} else if slop--; slop == 0 {
				break
			}
			continue
		}
		out = append(out, c)
		if early && len(out) == w.max {
			break
		}
	}
	out = slices.DeleteFunc(out, func(c *object.Commit) bool { return mark[c.Hash]&uninteresting != 0 })
	if w.ancestry {
		out = r.ancestryPath(out, w.neg)
	}
	if w.roots {
		out = slices.DeleteFunc(out, func(c *object.Commit) bool { return len(r.parents(c)) > 0 })
	}
	if w.topo {
		out = r.topoSort(out)
	}
	if w.max > 0 && len(out) > w.max {
		out = out[:w.max]
	}
	if w.reverse {
		slices.Reverse(out)
	}
	return out, nil
}

// stillInteresting: the walk must go on after the uninteresting c, as some
// commit left is interesting or newer than c.
func (r *repo) stillInteresting(q *byDate, mark map[plumbing.Hash]uint8, c *object.Commit) bool {
	if q.Len() > 0 && !c.Committer.When.After(q.items[0].c.Committer.When) {
		return true
	}
	for _, it := range q.items {
		if mark[it.c.Hash]&uninteresting == 0 {
			return true
		}
	}
	return false
}

// markUninteresting marks h and what it reaches that the walk has read.
func (r *repo) markUninteresting(mark map[plumbing.Hash]uint8, h plumbing.Hash) error {
	stack := []plumbing.Hash{h}
	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		m := mark[h]
		if m&seen == 0 || m&uninteresting != 0 {
			continue
		}
		mark[h] = m | uninteresting
		if m&done != 0 {
			c, err := r.commit(h)
			if err != nil {
				return err
			}
			stack = append(stack, r.parents(c)...)
		}
	}
	return nil
}

// ancestryPath keeps the commits of list that descend from a commit of
// bottoms.
func (r *repo) ancestryPath(list []*object.Commit, bottoms []plumbing.Hash) []*object.Commit {
	in := map[plumbing.Hash]*object.Commit{}
	for _, c := range list {
		in[c.Hash] = c
	}
	bottom := map[plumbing.Hash]bool{}
	for _, b := range bottoms {
		bottom[b] = true
	}
	on := map[plumbing.Hash]bool{}
	var descends func(c *object.Commit) bool
	descends = func(c *object.Commit) bool {
		if v, ok := on[c.Hash]; ok {
			return v
		}
		on[c.Hash] = false
		for _, p := range r.parents(c) {
			if bottom[p] || in[p] != nil && descends(in[p]) {
				on[c.Hash] = true
				break
			}
		}
		return on[c.Hash]
	}
	return slices.DeleteFunc(list, func(c *object.Commit) bool { return !descends(c) })
}

// topoSort orders list as git's --topo-order does: no parent before its
// child, each line of history kept together.
func (r *repo) topoSort(list []*object.Commit) []*object.Commit {
	in := map[plumbing.Hash]int{}
	byHash := map[plumbing.Hash]*object.Commit{}
	for _, c := range list {
		in[c.Hash] = 1
		byHash[c.Hash] = c
	}
	for _, c := range list {
		for _, p := range r.parents(c) {
			if in[p] > 0 {
				in[p]++
			}
		}
	}
	var stack []*object.Commit
	for i := len(list) - 1; i >= 0; i-- {
		if in[list[i].Hash] == 1 {
			stack = append(stack, list[i])
		}
	}
	out := make([]*object.Commit, 0, len(list))
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, p := range r.parents(c) {
			if in[p] == 0 {
				continue
			}
			if in[p]--; in[p] == 1 {
				stack = append(stack, byHash[p])
			}
		}
		in[c.Hash] = 0
		out = append(out, c)
	}
	return out
}

const (
	parent1 = 1 << iota
	parent2
	stale
	result
)

// paint marks what a and each of others reach, as git's merge base search
// does, and is the commits both reach first.
func (r *repo) paint(a plumbing.Hash, others ...plumbing.Hash) (map[plumbing.Hash]uint8, []*object.Commit, error) {
	mark := map[plumbing.Hash]uint8{}
	q := &byDate{}
	ca, err := r.commit(a)
	if err != nil {
		return nil, nil, err
	}
	mark[a] |= parent1
	q.put(ca)
	for _, o := range others {
		co, err := r.commit(o)
		if err != nil {
			return nil, nil, err
		}
		if mark[o]&parent2 == 0 {
			mark[o] |= parent2
			q.put(co)
		}
	}
	var found []*object.Commit
	nonStale := func() bool {
		for _, it := range q.items {
			if mark[it.c.Hash]&stale == 0 {
				return true
			}
		}
		return false
	}
	for nonStale() {
		if err := r.ctx.Err(); err != nil {
			return nil, nil, err
		}
		c := q.get()
		flags := mark[c.Hash] & (parent1 | parent2 | stale)
		if flags == parent1|parent2 {
			if mark[c.Hash]&result == 0 {
				mark[c.Hash] |= result
				found = append(found, c)
			}
			flags |= stale
		}
		for _, p := range r.parents(c) {
			if mark[p]&flags == flags {
				continue
			}
			pc, err := r.commit(p)
			if err != nil {
				return nil, nil, err
			}
			mark[p] |= flags
			q.put(pc)
		}
	}
	return mark, found, nil
}

// mergeBases are the best common ancestors of a and b, newest first.
func (r *repo) mergeBases(a, b plumbing.Hash) ([]plumbing.Hash, error) {
	if a == b {
		return []plumbing.Hash{a}, nil
	}
	mark, found, err := r.paint(a, b)
	if err != nil {
		return nil, err
	}
	var bases []*object.Commit
	for _, c := range found {
		if mark[c.Hash]&stale == 0 {
			bases = append(bases, c)
		}
	}
	slices.SortStableFunc(bases, func(x, y *object.Commit) int { return y.Committer.When.Compare(x.Committer.When) })
	var out []plumbing.Hash
	for i, c := range bases {
		redundant := false
		for j, o := range bases {
			if i != j && !redundant {
				if ok, err := r.isAncestor(c.Hash, o.Hash); err != nil {
					return nil, err
				} else if ok {
					redundant = true
				}
			}
		}
		if !redundant {
			out = append(out, c.Hash)
		}
	}
	return out, nil
}

// isAncestor: a is b or reachable from it.
func (r *repo) isAncestor(a, b plumbing.Hash) (bool, error) {
	if a == b {
		return true, nil
	}
	mark, _, err := r.paint(a, b)
	if err != nil {
		return false, err
	}
	return mark[a]&parent2 != 0, nil
}
