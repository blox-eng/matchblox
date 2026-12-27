package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/state"
)

// reviewsEvery is how often the scan looks at each match's checkout. A
// checkout whose git files did not change costs a few stats, no git.
const reviewsEvery = 5 * time.Second

// reviewPool is how many matches the scan reads at once.
const reviewPool = 4

// pushKept is how long a push is kept.
const pushKept = 14 * 24 * time.Hour

// reviewMatchTimeout bounds the git of one match: a slow one gives its own
// "cannot-read" and leaves the others be.
var reviewMatchTimeout = 10 * time.Second

// reviewScan is what the last scan read. Only the scan touches it.
type reviewScan struct {
	cfgStamp string
	cfg      config.Review
	cfgErr   error                    // the config does not parse: no match is judged
	seen     map[string]reviewSeen    // by checkout folder
	props    map[string]repoProposals // by repository
	pushErr  string                   // why the pushes did not read, as last logged
	bad      int                      // the records that do not verify, as last logged
}

// reviewSeen is one match as the last scan found it. The scan runs git
// for it again only when stamp changes: a stat of the git files a commit,
// a push or a fetch touches, of its stores and of the config.
type reviewSeen struct {
	dir, gitDir, commonDir string
	gitStamp, stamp        string // stamp "": decide again next scan
	repo                   string
	remotes                map[string][]string          // push urls by remote name
	views                  map[string]review.RemoteView // what each remote answered, by its records' url
	silent                 []string                     // the records' urls of remotes that never answered
	torn                   []string                     // the records' urls another spelling of which answered otherwise
	sums                   []review.Summary
	prev                   []review.Summary // the read's sums before this one
	quiet                  []string         // remote refs this read kept as they were
}

// reviewsLoop keeps Doc.Reviews. A service with no binary writes no hooks,
// so no push of its matches waits.
func (s *Service) reviewsLoop(ctx context.Context) {
	if s.Exe == "" {
		return
	}
	t := time.NewTicker(reviewsEvery)
	defer t.Stop()
	for {
		s.scanReviews(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scanReviews decides, for each match in a checkout, whether its push
// waits and whether a remote has a head of it that skipped the hold, with
// the hold's own decision, and publishes what it finds.
func (s *Service) scanReviews(ctx context.Context) {
	run := s.reviewGit()
	sc := &s.reviewScan
	if stamp := fileStamp(s.configPath()); stamp != sc.cfgStamp || sc.seen == nil {
		cfg, err := config.Load(s.configPath())
		sc.cfgStamp, sc.cfg, sc.cfgErr = stamp, cfg.Review, err
	}
	sessions := s.reviewSessions()
	owners, err := s.reviewOwners() // records that cannot be read own nothing: each review goes to a session in its checkout
	if msg := fmt.Sprint(err); err != nil && msg != sc.pushErr {
		_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox:", msg)
	}
	sc.pushErr = ""
	if err != nil {
		sc.pushErr = fmt.Sprint(err)
	}
	type job struct {
		dir    string
		pushed bool // a push was recorded from dir; else it is a session's start folder
		last   reviewSeen
		next   reviewSeen
	}
	var jobs []*job
	var gone []string
	byDir := map[string]*job{}
	add := func(dir string, pushed bool) {
		if byDir[dir] == nil {
			byDir[dir] = &job{dir: dir, pushed: pushed, last: sc.seen[dir]}
			jobs = append(jobs, byDir[dir])
		}
	}
	for _, p := range owners.pushes {
		switch {
		case slices.Contains(gone, p.Dir):
		case s.checkoutGone(p.Dir): // before git, which may read a checkout above it
			gone = append(gone, p.Dir)
		default:
			add(p.Dir, true)
		}
	}
	for _, x := range sessions {
		if x.Name != "" && x.Cwd != "" {
			add(x.Cwd, false)
		}
	}
	var wg sync.WaitGroup
	pool := make(chan struct{}, reviewPool)
	for _, j := range jobs {
		wg.Add(1)
		pool <- struct{}{}
		go func() {
			defer func() { <-pool; wg.Done() }()
			j.next = s.reviewOf(ctx, run, j.dir, j.last)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // cut short: what each match says is unknown, not cannot-read
	}
	seen := make(map[string]reviewSeen, len(jobs))
	var cos []*checkout
	byGit := map[string]*checkout{}
	for _, j := range jobs { // the recorded checkouts first: a push names the top of its checkout
		seen[j.dir] = j.next
		key := j.next.gitDir
		switch {
		case j.pushed && key == "" && len(j.next.sums) == 0:
			gone = append(gone, j.dir) // no checkout there any more
			continue
		case key == "" && len(j.next.sums) == 0:
			continue // no checkout: nothing to push
		case key == "":
			key = j.dir // git cannot read it: its card says so
		}
		c := byGit[key]
		if c == nil {
			c = &checkout{dir: j.dir, commonDir: j.next.commonDir, sums: j.next.sums, quiet: j.next.quiet}
			byGit[key] = c
			cos = append(cos, c)
		}
		for _, x := range sessions {
			if x.Cwd == j.dir && x.Name != "" {
				c.started = append(c.started, x)
			}
		}
	}
	stale := map[string]bool{} // by MAC, which each record has its own
	for _, p := range owners.pushes {
		if slices.Contains(gone, p.Dir) || s.now().Sub(p.At) > pushKept {
			stale[p.MAC] = true
		}
	}
	if len(stale) > 0 {
		s.forgetPushes(func(p review.PushRecord) bool { return stale[p.MAC] })
	}
	// The worktrees of one repository share its refs, so each reads the same
	// remote head: its card shows once, in a checkout a live session owns
	// first, then in the one that pushed it.
	type cardKey struct{ commonDir, branch, head string }
	holder := map[cardKey]*checkout{}
	rank := func(c *checkout, r review.Summary) int {
		n := owners.pushedFrom(c.dir, r)
		if _, owned := owners.of(c, r.Branch, r.Head); owned {
			n += 10
		}
		return n
	}
	for _, c := range cos {
		for _, r := range c.sums {
			k := cardKey{c.commonDir, r.Branch, r.Head}
			if h, ok := holder[k]; c.commonDir != "" && (!ok || rank(c, r) > rank(h, r)) {
				holder[k] = c
			}
		}
	}
	type card struct {
		r  review.Summary
		at time.Time // when the push that owns it was made: zero for an owner by folder
	}
	var cards []card
	var quiet []string
	var order []proposalFrom
	for _, c := range cos {
		slices.SortStableFunc(c.started, func(a, b sample.Session) int { return cmp.Compare(a.Pane, b.Pane) })
		for _, r := range c.sums {
			if h, ok := holder[cardKey{c.commonDir, r.Branch, r.Head}]; ok && h != c {
				continue
			}
			x, at, ok := owners.owner(c, r.Branch, r.Head)
			if !ok && r.State != "cannot-read" && !owners.pushed(c.dir, r.Branch, r.Head) {
				continue // no agent works here: the owner's own commits are no card
			}
			r.Session, r.Pane, r.Folder, r.Dir = x.Name, x.Pane, "", c.dir
			if !ok {
				r.Folder = c.dir // on the desk only: the phone gets no card no session owns
			}
			cards = append(cards, card{r, at})
		}
		quiet = append(quiet, c.quiet...)
		if x, ok := owners.of(c, "", ""); ok { // a rule starts only where a session lives
			order = append(order, proposalFrom{key: c.dir, name: x.Name, pane: x.Pane})
		}
	}
	// A session's cards go newest push first, then those of its folder:
	// CardOf, which the desk and the phone open, takes the first.
	slices.SortStableFunc(cards, func(a, b card) int { return b.at.Compare(a.at) })
	sums := make([]review.Summary, len(cards))
	for i, c := range cards {
		sums[i] = c.r
	}
	sc.seen = seen
	if records, err := s.reviewRecords(); err == nil && records.Bad() != sc.bad {
		if sc.bad = records.Bad(); sc.bad > 0 {
			_, _ = fmt.Fprintf(s.reviewLogger(), "matchblox: review: records in %s that fail their check are not read: %d\n", records.Dir(), sc.bad)
		}
	}
	props := s.proposalsOf(order, seen)
	note := ""
	if slices.Sort(quiet); len(quiet) > 0 {
		note = fmt.Sprintf("review watches %d pushed branches from today", len(slices.Compact(quiet)))
	}
	s.mu.Lock()
	was := s.cur.Reviews
	same := reflect.DeepEqual(was, sums) && s.cur.ReviewNote == note && reflect.DeepEqual(s.cur.Proposals, props)
	s.cur.Reviews, s.cur.ReviewNote, s.cur.Proposals = sums, note, props
	s.mu.Unlock()
	if !same {
		s.logReviews(was, sums)
		s.broadcast()
	}
}

// reviewOwners tells whose a review is (of): the pushes the service
// recorded, and the live session that made each, by its index.
type reviewOwners struct {
	pushes []review.PushRecord    // oldest first
	live   map[int]sample.Session // by index in pushes: the owner, while it lives
}

// reviewOwners are the pushes recorded and their live owners. A record
// whose owner is gone, or whose pid another process took since, has none.
func (s *Service) reviewOwners() (reviewOwners, error) {
	o := reviewOwners{live: map[int]sample.Session{}}
	records, err := s.reviewRecords()
	if err != nil {
		return o, err
	}
	if o.pushes, err = records.Pushes(); err != nil {
		return o, err
	}
	sessions := s.reviewSessions()
	s.mu.Lock()
	panes := slices.Clone(s.cur.Panes)
	s.mu.Unlock()
	starts := map[int]uint64{}
	startOf := func(pid int) uint64 {
		if v, ok := starts[pid]; ok {
			return v
		}
		v, _ := s.startOf(pid)
		starts[pid] = v
		return v
	}
	for i, p := range o.pushes {
		if x, ok := liveOwner(p.Owner, sessions, panes, startOf); ok {
			o.live[i] = x
		}
	}
	return o, nil
}

// liveOwner is the live session ow names: in its pane, whose shell is
// still ow's pid, or outside tmux by its name and pid; either while that
// pid's process started when ow's did.
func liveOwner(ow review.Owner, sessions []sample.Session, panes []sample.Pane, startOf func(int) uint64) (sample.Session, bool) {
	if ow.PID <= 0 || ow.Pane == "" && ow.Session == "" {
		return sample.Session{}, false
	}
	for _, x := range sessions {
		switch {
		case ow.Pane != "":
			i := slices.IndexFunc(panes, func(p sample.Pane) bool { return p.ID == ow.Pane })
			if x.Pane != ow.Pane || i < 0 || panes[i].PID != ow.PID {
				continue
			}
		case x.Pane != "" || x.Name != ow.Session || x.PID != ow.PID:
			continue
		}
		if startOf(ow.PID) == ow.Start {
			return x, true
		}
	}
	return sample.Session{}, false
}

// same: a and b are one session, by pane, or by name outside tmux.
func same(a, b sample.Session) bool {
	if a.Pane != "" || b.Pane != "" {
		return a.Pane == b.Pane
	}
	return a.Name != "" && a.Name == b.Name
}

// newest is the last push of x, and when x last pushed from dir ("": none).
func (o reviewOwners) newest(x sample.Session) (review.PushRecord, bool) {
	for i := len(o.pushes) - 1; i >= 0; i-- {
		if y, ok := o.live[i]; ok && same(x, y) {
			return o.pushes[i], true
		}
	}
	return review.PushRecord{}, false
}

// pushedAt is when x last pushed from dir, zero for never.
func (o reviewOwners) pushedAt(x sample.Session, dir string) time.Time {
	for i := len(o.pushes) - 1; i >= 0; i-- {
		if y, ok := o.live[i]; ok && same(x, y) && o.pushes[i].Dir == dir {
			return o.pushes[i].At
		}
	}
	return time.Time{}
}

// checkout is one checkout the scan read: the folder a push was recorded
// from, else the first start folder in it, and the live sessions that
// started in it or in a folder below it.
type checkout struct {
	dir       string
	commonDir string // the repository's git folder, which its worktrees share
	sums      []review.Summary
	quiet     []string
	started   []sample.Session // by pane
}

// pushed: an agent's push from dir named head of branch.
func (o reviewOwners) pushed(dir, branch, head string) bool {
	return slices.ContainsFunc(o.pushes, func(p review.PushRecord) bool { return p.Dir == dir && p.Branch == branch && p.Head == head })
}

// pushedFrom is how near a push from dir comes to r: 2 for its head, 1
// for its branch, 0 for none.
func (o reviewOwners) pushedFrom(dir string, r review.Summary) int {
	n := 0
	for _, p := range o.pushes {
		switch {
		case p.Dir != dir:
		case p.Head == r.Head:
			return 2
		case p.Branch == r.Branch:
			n = 1
		}
	}
	return n
}

// of is the owner of the review of branch and head in c ("": any), in the
// spec's order: the live session that pushed that head from c first (a
// later ask about the head by another process moves nothing); else the
// one that pushed that branch from c, the latest first; else a live
// session started in c or below it, or whose newest push is from c, the
// one that pushed from c last first. None: the review is no session's.
func (o reviewOwners) of(c *checkout, branch, head string) (sample.Session, bool) {
	x, _, ok := o.owner(c, branch, head)
	return x, ok
}

// owner is of, and when the push from c that found it was made: zero for
// an owner found by its folder.
func (o reviewOwners) owner(c *checkout, branch, head string) (x sample.Session, pushed time.Time, ok bool) {
	for i, p := range o.pushes {
		if x, ok := o.live[i]; ok && p.Dir == c.dir && head != "" && p.Head == head {
			return x, p.At, true
		}
	}
	for i := len(o.pushes) - 1; i >= 0; i-- {
		if x, ok := o.live[i]; ok && o.pushes[i].Dir == c.dir && branch != "" && o.pushes[i].Branch == branch {
			return x, o.pushes[i].At, true
		}
	}
	in := slices.Clone(c.started)
	for i, x := range o.live {
		if p, _ := o.newest(x); p.Dir == c.dir && o.pushes[i].Dir == c.dir && !slices.ContainsFunc(in, func(y sample.Session) bool { return same(x, y) }) {
			in = append(in, x)
		}
	}
	var at time.Time
	for i, y := range in {
		if t := o.pushedAt(y, c.dir); i == 0 || t.After(at) {
			x, at = y, t
		}
	}
	return x, time.Time{}, len(in) > 0
}

// checkoutOf is where x's review is read and acted on: the folder of its
// card (review.CardOf), else the folder it started in. The desk opens
// the same one.
func (s *Service) checkoutOf(x sample.Session) string {
	s.mu.Lock()
	r, ok := review.CardOf(s.cur.Reviews, x.Pane, x.Name)
	s.mu.Unlock()
	if ok && r.Dir != "" {
		return r.Dir
	}
	return realPath(x.Cwd)
}

// forgetPushes drops the pushes forget names.
func (s *Service) forgetPushes(forget func(review.PushRecord) bool) {
	records, err := s.reviewRecords()
	if err == nil {
		err = records.ForgetPushes(forget)
	}
	if err != nil {
		_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox: review: cannot forget the pushes of deleted checkouts and closed sessions:", err)
	}
}

// checkoutGone: no folder is at dir, a checkout a push was recorded from.
func (s *Service) checkoutGone(dir string) bool {
	if s.reviewGone != nil {
		return s.reviewGone(dir)
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

// reviewLogger is where the scan logs: reviewLog, else stderr.
func (s *Service) reviewLogger() io.Writer {
	if s.reviewLog != nil {
		return s.reviewLog
	}
	return os.Stderr
}

// logReviews logs each card of now that was not in was, and each card of
// was that is gone: what a phone or a desk showed can be told afterwards.
func (s *Service) logReviews(was, now []review.Summary) {
	w := s.reviewLogger()
	lines := func(sums []review.Summary) []string {
		out := make([]string, len(sums))
		for i, r := range sums {
			out[i] = r.Line()
		}
		return out
	}
	before, after := lines(was), lines(now)
	for i, l := range before {
		if !slices.Contains(after, l) {
			_, _ = fmt.Fprintf(w, "matchblox: review: %s clears\n", was[i].Card())
		}
	}
	for _, l := range after {
		if !slices.Contains(before, l) {
			_, _ = fmt.Fprintf(w, "matchblox: review: %s\n", l)
		}
	}
}

// reviewOf reads the match name in dir again when its stamp changed.
func (s *Service) reviewOf(ctx context.Context, run gitscan.Runner, dir string, last reviewSeen) reviewSeen {
	ctx, cancel := context.WithTimeout(ctx, reviewMatchTimeout)
	defer cancel()
	next := reviewSeen{dir: dir}
	cannot := func(err error) reviewSeen {
		next.stamp = ""
		next.sums = []review.Summary{{Repo: next.repo, State: "cannot-read", Note: err.Error()}}
		return next
	}
	if last.dir == dir && last.gitDir != "" {
		next.gitDir, next.commonDir = last.gitDir, last.commonDir
	} else {
		out, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
		if ctx.Err() != nil {
			return cannot(ctx.Err())
		}
		dirs := strings.Fields(string(out))
		if err != nil || len(dirs) != 2 {
			if !hasGitAbove(dir) {
				return next // no checkout: nothing to push
			}
			if err == nil {
				err = fmt.Errorf("git answered %q", out)
			}
			return cannot(fmt.Errorf("git cannot read the checkout: %w", err))
		}
		next.gitDir, next.commonDir = dirs[0], dirs[1]
	}
	next.gitStamp = refsStamp(next.gitDir, next.commonDir)
	if next.gitStamp == last.gitStamp && last.remotes != nil {
		next.repo, next.remotes = last.repo, last.remotes
	} else {
		next.repo = review.RepoKey(ctx, run, dir)
		remotes, err := pushURLs(ctx, run, dir)
		if err != nil {
			if ctx.Err() != nil {
				return cannot(ctx.Err())
			}
			return cannot(err)
		}
		next.remotes = remotes
	}
	records, err := s.reviewRecords()
	if err != nil {
		if len(next.remotes) == 0 {
			return next
		}
		return cannot(fmt.Errorf("the review cannot open its records: %w", err))
	}
	asks, err := s.remoteAsks(records, next.commonDir, next.remotes)
	if err != nil {
		return cannot(err)
	}
	if len(asks) == 0 {
		return next // no remote, nor one it named before: nothing to push to
	}
	if err := s.reviewScan.cfgErr; err != nil {
		return cannot(fmt.Errorf("config.toml does not parse: %w", err))
	}
	next.views = map[string]review.RemoteView{}
	for _, key := range sortedKeys(asks) {
		v, ok := s.remoteView(ctx, dir, asks[key][0].name, asks[key][0].url)
		known := records.Answered(key)
		for _, other := range asks[key][1:] { // the config's other spellings of the repository
			w, answered := s.remoteView(ctx, dir, other.name, other.url)
			switch {
			case !answered:
			case !ok && !known: // the recorded URL never answered: nothing it holds is hidden
				v, ok = w, true
			case !ok || w.DefaultBranch != v.DefaultBranch || w.DefaultSHA() != v.DefaultSHA():
				next.torn = append(next.torn, key)
			}
		}
		if ok {
			next.views[key] = v
		} else {
			next.silent = append(next.silent, key)
		}
	}
	next.stamp = next.gitStamp + review.StoresStamp(s.reviewsRoot(), next.repo) + records.Stamp() + viewsStamp(next.views) +
		strings.Join(next.silent, " ") + "|" + strings.Join(next.torn, " ") + s.reviewScan.cfgStamp + s.forge.stamp(s.now())
	if next.stamp == last.stamp {
		next.sums = last.sums
		return next
	}
	next.prev = last.sums
	sums, quiet, err := s.judgeMatch(ctx, run, dir, next, records)
	if err != nil {
		return cannot(err)
	}
	next.sums, next.quiet = sums, quiet
	// read it again next scan; a line that waits for a fetch is read again
	// when the clone's refs change, which the stamp sees
	if slices.ContainsFunc(next.sums, func(r review.Summary) bool {
		return r.State == "cannot-read" || r.State == "ready" && r.Note != "" && !strings.HasPrefix(r.Note, "fetch ")
	}) {
		next.stamp = ""
	}
	return next
}

// remoteAsk is a remote the scan asks: its name, and the URL asked.
type remoteAsk struct{ name, url string }

// remoteAsks are the remotes the scan asks for the checkout of common, by
// the URL the records keep each under: every push URL its config names
// now, and each it named before, which an agent may have pointed
// elsewhere or removed. The first ask of each is that URL itself; then
// each other spelling the config names of the same repository.
func (s *Service) remoteAsks(records *review.Records, common string, remotes map[string][]string) (map[string][]remoteAsk, error) {
	var now []string
	for _, name := range sortedKeys(remotes) {
		now = append(now, remotes[name]...)
	}
	if err := records.SeeRemotes(common, now, s.now()); err != nil {
		return nil, fmt.Errorf("the review cannot keep the checkout's remotes: %w", err)
	}
	asks := map[string][]remoteAsk{}
	for _, name := range sortedKeys(remotes) {
		for _, url := range remotes[name] {
			key := records.Canonical(url)
			if len(asks[key]) == 0 {
				asks[key] = []remoteAsk{{"the remote", key}}
			}
			if url == key {
				asks[key][0].name = name
			} else if !slices.ContainsFunc(asks[key], func(a remoteAsk) bool { return a.url == url }) {
				asks[key] = append(asks[key], remoteAsk{name, url})
			}
		}
	}
	for _, url := range records.KnownRemotes(common, s.now()) {
		if key := records.Canonical(url); len(asks[key]) == 0 {
			asks[key] = []remoteAsk{{"the remote", key}}
		}
	}
	return asks, nil
}

// canonURL is the URL the records keep url's repository under.
func (s *Service) canonURL(url string) string {
	records, err := s.reviewRecords()
	if err != nil {
		return url
	}
	return records.Canonical(url)
}

// viewsStamp changes when what a remote of views has does.
func viewsStamp(views map[string]review.RemoteView) string {
	var b strings.Builder
	for _, name := range sortedKeys(views) {
		v := views[name]
		fmt.Fprintf(&b, "%s %s %s", name, v.URL, v.DefaultBranch)
		for _, h := range sortedKeys(v.Heads) {
			fmt.Fprintf(&b, " %s=%s", h, v.Heads[h])
		}
		b.WriteString(";")
	}
	return b.String()
}

// hasGitAbove: dir or a folder above it has a .git, so a git that cannot
// read it is a broken checkout, not none.
func hasGitAbove(dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// pushURLs is the push urls of each remote of the checkout in dir: a
// remote may push to several.
func pushURLs(ctx context.Context, run gitscan.Runner, dir string) (map[string][]string, error) {
	out, err := run(ctx, dir, "remote", "-v")
	if err != nil {
		return nil, fmt.Errorf("git cannot list the remotes: %w", err)
	}
	urls := map[string][]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		if u, isPush := strings.CutSuffix(rest, " (push)"); ok && isPush && name != "" && !slices.Contains(urls[name], u) {
			urls[name] = append(urls[name], u)
		}
	}
	return urls, nil
}

// remoteOfURL is the name of the remote in urls that pushes to url, ""
// none.
func remoteOfURL(urls map[string][]string, url string) string {
	for _, name := range sortedKeys(urls) {
		if slices.Contains(urls[name], url) {
			return name
		}
	}
	return ""
}

// reviewRef is one ref of one remote the scan judges.
type reviewRef struct {
	branch, ref, sha string // branch: the review it is read in
}

// judgeMatch judges what each remote of the match has, as the service
// asked it (remoteView), never as the clone's refs say: the head of its
// default branch when no pass or approval covers it, each branch of the
// match's work there, and each push the hold held. A remote that never
// answered is judged by nothing but its held pushes.
//
// The default branch's head is measured from the passes of the hold,
// else from what the remote had when the service first knew it: the
// record made at a session's launch or at the scan's first answer.
//
// The first read of a repository starts quiet (the owner's ruling,
// 2026-12-01): a remote ref whose review has no record at all was pushed
// before the review, and its head is kept as a pass, not judged. quiet
// names those refs. From then on every ref is judged.
func (s *Service) judgeMatch(ctx context.Context, run gitscan.Runner, dir string, m reviewSeen, records *review.Records) (sums []review.Summary, quiet []string, err error) {
	local, _, err := refViews(ctx, run, dir, nil)
	if err != nil {
		return nil, nil, err
	}
	// A branch another worktree of the clone has out is that worktree's
	// work, not this checkout's (#658): every worktree's branch is a local
	// branch of the one clone.
	theirs, err := otherWorktrees(ctx, run, dir)
	if err != nil {
		return nil, nil, err
	}
	for b := range theirs {
		delete(local, b)
	}
	pushes, err := records.Pushes()
	if err != nil {
		return nil, nil, err
	}
	defaults := records.Defaults()
	views := map[string]review.RemoteView{} // by push url: what it answered
	for url, v := range m.views {
		if v.DefaultBranch == "" {
			v.DefaultBranch = defaults[v.URL].Branch
		}
		for _, b := range []string{"main", "master"} {
			if v.DefaultBranch == "" && v.Heads[b] != "" {
				v.DefaultBranch = b
			}
		}
		if sha := v.DefaultSHA(); sha != "" && defaults[v.URL].SHA == "" {
			first := map[string]review.RemoteDefault{v.URL: {Branch: v.DefaultBranch, SHA: sha}}
			if err := records.RecordDefaults(first); err != nil {
				return nil, nil, err
			}
			defaults[v.URL] = first[v.URL]
		}
		views[url] = v
	}
	cfg := s.reviewScan.cfg
	nameOf := func(key string) string { // the remote of the config the records keep under key
		for _, name := range sortedKeys(m.remotes) {
			if slices.ContainsFunc(m.remotes[name], func(u string) bool { return records.Canonical(u) == key }) {
				return name
			}
		}
		return "the remote"
	}
	// lacks is why the clone cannot read sha, which the service never
	// fetches: "" when it has it.
	lacks := func(sha string) string {
		if _, err := run(ctx, dir, "cat-file", "-e", "--end-of-options", sha+"^{commit}"); err != nil {
			return "fetch first: this clone lacks " + sha[:min(7, len(sha))]
		}
		return ""
	}
	// add lists sum, a card of in. A head pushed without review that came
	// through a merged pull request is none.
	add := func(sum review.Summary, in review.JudgeInput, state string) {
		if state == "pushed-unreviewed" {
			merged, why := s.mergedPR(records, in.Remote.URL, in.Branch, in.SHA)
			if merged {
				return
			}
			sum.Note = strings.Join(slices.DeleteFunc([]string{sum.Note, why}, func(n string) bool { return n == "" }), " · ")
		}
		sums = append(sums, sum)
	}
	// judge lists in.SHA when it waits, or when it cannot be judged.
	judge := func(in review.JudgeInput, state string) error {
		in.Repo = repoOf(in.Remote.URL, m.repo)
		in.Stop, in.Surfaces = cfg.StopFor(in.Repo), cfg.SurfacesOrDefault()
		cannot := func(err error) error {
			sums = append(sums, review.Summary{Repo: in.Repo, Branch: in.Branch, Head: in.SHA, State: "cannot-read", Note: err.Error()})
			return nil
		}
		if why := lacks(in.SHA); why != "" {
			switch {
			case state != "pushed-unreviewed": // a held push's head is the clone's own
				add(review.Summary{Repo: in.Repo, Branch: in.Branch, Head: in.SHA, State: state, Note: why, URL: in.Remote.URL, Over: in.RemoteSHA}, in, state)
			case in.Stop != "off": // nothing to judge it by until the clone has it; a merged pull request needs only the sha
				add(review.Summary{Repo: in.Repo, Branch: in.Branch, Head: in.SHA, State: state, URL: in.Remote.URL, Over: in.RemoteSHA,
					Note: "fetch to review: this clone lacks " + in.SHA[:min(7, len(in.SHA))]}, in, state)
			}
			return nil
		}
		store, err := review.Open(s.reviewsRoot(), in.Repo, in.Branch)
		if err != nil {
			return cannot(err)
		}
		store.SealedBy(records)
		in.Store, in.Passes = store, records.Passes(in.Remote.URL, in.Ref)
		j, err := review.Judge(ctx, run, dir, in)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			return cannot(err)
		case (j.Done || !j.Verdict.Waits) && state == "pushed-unreviewed":
			// the remote's head is settled: the next change is measured from it
			if err := records.AddPass(review.Pass{URL: in.Remote.URL, Ref: in.Ref, Head: in.SHA}); err != nil {
				return cannot(err)
			}
			return nil
		case j.Done || !j.Verdict.Waits:
			return nil
		}
		sum := review.SummaryOf("", "", j.Review, j.Verdict, state)
		sum.URL, sum.Over = in.Remote.URL, in.RemoteSHA
		add(sum, in, state)
		return nil
	}
	// ready lists a work branch's head when no ok or pass covers it: the
	// branch against its base, as its pull request reads, waiting for
	// nothing. At gate off nothing is read.
	ready := func(in review.JudgeInput) error {
		in.Repo = repoOf(in.Remote.URL, m.repo)
		if cfg.StopFor(in.Repo) == "off" {
			return nil
		}
		store, err := review.Open(s.reviewsRoot(), in.Repo, in.Branch)
		if err == nil {
			in.Store, in.Passes = store.SealedBy(records), records.Passes(in.Remote.URL, in.Ref)
		}
		var j review.Judgment
		if why := lacks(in.SHA); err == nil && why != "" {
			err = errors.New(why)
		}
		if err == nil {
			j, err = review.Ready(ctx, run, dir, in)
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, review.ErrUnseen) && slices.ContainsFunc(m.prev, func(p review.Summary) bool {
			return p.State == "ready" && p.Note == "" && p.Branch == in.Branch && p.Head == in.SHA
		}):
			// only the remote's default moved, which the clone lacks: the line keeps what it said
			i := slices.IndexFunc(m.prev, func(p review.Summary) bool {
				return p.State == "ready" && p.Note == "" && p.Branch == in.Branch && p.Head == in.SHA
			})
			sums = append(sums, m.prev[i])
		case errors.Is(err, review.ErrNoHistory):
			return nil // no change against the default branch to review (#658)
		case err != nil:
			// a work branch blocks nothing: what cannot be read of it is no
			// NEEDS YOU, only its quiet line (the owner's ruling)
			sums = append(sums, review.Summary{Repo: in.Repo, Branch: in.Branch, Head: in.SHA, State: "ready", Note: err.Error()})
		case !j.Done:
			sum := review.SummaryOf("", "", j.Review, review.Verdict{}, "ready")
			sum.URL, sum.Over = in.Remote.URL, in.RemoteSHA
			sums = append(sums, sum)
		}
		return nil
	}
	var trusted []string // what the remotes had first: no commit of the match's
	for _, v := range views {
		if sha := defaults[v.URL].SHA; sha != "" {
			trusted = append(trusted, sha)
		}
	}
	mine, err := madeHere(ctx, run, dir, trusted, local)
	if err != nil {
		return nil, nil, err
	}
	pushedHere := func(branch string) bool {
		return slices.ContainsFunc(pushes, func(p review.PushRecord) bool { return p.Dir == dir && p.Branch == branch })
	}
	// A review starts once per checkout and per repository a remote is: a
	// remote the agent adds or points elsewhere starts nothing quiet again.
	checkoutStarted := records.Started(m.commonDir)
	var urls []string // origin's first: a branch on two remotes is one line; then those the config dropped
	for _, name := range sortedKeys(m.remotes) {
		for _, url := range m.remotes[name] {
			if key := records.Canonical(url); views[key].URL != "" && !slices.Contains(urls, key) {
				if name == "origin" {
					urls = append([]string{key}, urls...)
				} else {
					urls = append(urls, key)
				}
			}
		}
	}
	for _, key := range sortedKeys(views) {
		if !slices.Contains(urls, key) {
			urls = append(urls, key)
		}
	}
	// A remote that answered before and answers no more, or that another
	// spelling of it answers otherwise, could hide what reached its default
	// branch: its card says it cannot be read.
	for _, key := range m.silent {
		if d := defaults[key]; d.Branch != "" && records.Answered(key) {
			sums = append(sums, review.Summary{Repo: repoOf(key, m.repo), Branch: d.Branch, State: "cannot-read", URL: key,
				Note: "matchblox cannot read " + nameOf(key) + ", which answered before · check the remote"})
		}
	}
	for _, key := range m.torn {
		branch := cmp.Or(views[key].DefaultBranch, defaults[key].Branch, "main")
		sums = append(sums, review.Summary{Repo: repoOf(key, m.repo), Branch: branch, State: "cannot-read", URL: key,
			Note: "matchblox cannot read " + nameOf(key) + ": another spelling of it answers otherwise · check the remote"})
	}
	readied := map[string]bool{} // by branch and head
	for _, url := range urls {
		v := views[url]
		started := checkoutStarted || records.Started(repoOf(v.URL, m.repo))
		for _, b := range sortedKeys(v.Heads) {
			w := reviewRef{branch: b, ref: "refs/heads/" + b, sha: v.Heads[b]}
			isDefault := b == v.DefaultBranch
			switch {
			case !isDefault && (local[b] == "" && !mine[w.sha] && !pushedHere(b) || readied[b+" "+w.sha]):
				continue // no branch of the match's work, or one read on another remote
			case isDefault && (w.sha == defaults[v.URL].SHA || records.Passed(v.URL, w.ref, w.sha)):
				continue // what the remote had before the agent ran, or what the hold let go
			}
			if !started {
				kept, err := s.startQuiet(repoOf(v.URL, m.repo), v.URL, w, records)
				if err != nil {
					return nil, nil, err
				}
				if kept {
					quiet = append(quiet, m.repo+" "+v.URL+" "+w.ref)
					continue
				}
			}
			in := review.JudgeInput{SHA: w.sha, Branch: b, Ref: w.ref, RemoteSHA: w.sha, Remote: v, Held: s.remotes.held(v.URL)}
			if !isDefault {
				readied[b+" "+w.sha] = true
				if err := ready(in); err != nil {
					return nil, nil, err
				}
				continue
			}
			in.Remote.Heads = maps.Clone(v.Heads)
			in.Remote.Heads[b] = defaults[v.URL].SHA // measured from what it had first
			if err := judge(in, "pushed-unreviewed"); err != nil {
				return nil, nil, err
			}
		}
	}
	// Review is at the push (the owner's ruling): a commit never pushed is
	// no card. A push the gate held has its card at the head it held, read
	// against the remote it went to, while it is the newest push of its
	// branch there and that remote has what it had then: a newer push, or
	// the remote moving on, drops it.
	ownRemote := "origin"
	if _, ok := m.remotes[ownRemote]; !ok && len(m.remotes) > 0 {
		ownRemote = sortedKeys(m.remotes)[0]
	}
	ownURL := ""
	if us := m.remotes[ownRemote]; len(us) > 0 {
		ownURL = records.Canonical(us[0])
	}
	shown := map[string]bool{} // by branch and url
	for i := len(pushes) - 1; i >= 0; i-- {
		p := pushes[i]
		url := records.Canonical(cmp.Or(p.URL, ownURL)) // v0.75 and before kept no url
		if p.Dir != dir || p.Head == "" || shown[p.Branch+" "+url] {
			continue
		}
		shown[p.Branch+" "+url] = true
		if !p.Held {
			continue
		}
		v, answered := views[url]
		if !answered {
			v, answered = s.remoteView(ctx, dir, nameOf(url), url)
		}
		remoteSHA := v.Heads[p.Branch]
		if !answered { // the remote cannot be asked: measured from what it had first, the card stays as it was
			d, ok := defaults[url]
			if !ok {
				continue
			}
			v, remoteSHA = review.RemoteView{Name: nameOf(url), URL: url, DefaultBranch: d.Branch, Heads: map[string]string{d.Branch: d.SHA}}, p.Over
		}
		if remoteSHA == p.Head || remoteSHA != p.Over || records.Dismissed(url, "refs/heads/"+p.Branch, p.Head, p.Over, p.At) {
			continue
		}
		in := review.JudgeInput{SHA: p.Head, Branch: p.Branch, Ref: "refs/heads/" + p.Branch, RemoteSHA: remoteSHA, Remote: v, Held: s.remotes.held(v.URL)}
		if p.Head == zeroSHA { // a delete the gate held: nothing to read, only the owner's ok
			repo := repoOf(url, m.repo)
			store, err := review.Open(s.reviewsRoot(), repo, p.Branch)
			if err == nil && store.SealedBy(records).ApprovedFor(p.Head, review.Target{URL: url, Ref: in.Ref, Over: remoteSHA}) {
				continue
			}
			sums = append(sums, review.Summary{Repo: repo, Branch: p.Branch, Head: p.Head, State: "waits", Note: "deletes " + p.Branch,
				Why: []review.Reason{{Label: "history"}}, URL: url, Over: remoteSHA})
			continue
		}
		if err := judge(in, "waits"); err != nil {
			return nil, nil, err
		}
	}
	for _, v := range views {
		if err := records.MarkStarted(repoOf(v.URL, m.repo)); err != nil {
			return nil, nil, err
		}
	}
	if err := records.MarkStarted(m.commonDir); err != nil {
		return nil, nil, err
	}
	return sums, quiet, nil
}

// repoOf names the repository at url, else fallback: the level, the
// review stores and the cards are of the repository a remote is.
func repoOf(url, fallback string) string {
	if key := review.RepoKeyOf(url); key != "" {
		return key
	}
	return fallback
}

// startQuiet keeps w's head as a pass when its review has no record at
// all: a branch pushed before the review.
func (s *Service) startQuiet(repo, url string, w reviewRef, records *review.Records) (bool, error) {
	store, err := review.Open(s.reviewsRoot(), repo, w.branch)
	if err != nil {
		return false, err
	}
	store.SealedBy(records)
	if empty, err := store.Empty(); err != nil || !empty || records.LastPass(url, w.ref) != "" {
		return false, err
	}
	if err := records.AddPass(review.Pass{URL: url, Ref: w.ref, Head: w.sha}); err != nil {
		return false, err
	}
	fmt.Fprintf(os.Stderr, "matchblox: review: %s %s starts quiet at %s, pushed before the review\n", repo, w.ref, w.sha[:min(7, len(w.sha))])
	return true, nil
}

// refViews is the local branches of the checkout in dir, and what it last
// saw of each remote: its remote-tracking refs, with no network. A
// remote's default branch is the one <remote>/HEAD names, else main, else
// master.
func refViews(ctx context.Context, run gitscan.Runner, dir string, urls map[string]string) (map[string]string, map[string]review.RemoteView, error) {
	views := map[string]review.RemoteView{}
	for name, url := range urls {
		views[name] = review.RemoteView{Name: name, URL: url, Heads: map[string]string{}}
	}
	local := map[string]string{}
	out, err := run(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/heads/", "refs/remotes/")
	if err != nil {
		return nil, nil, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		hash, ref, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		ref, symref, _ := strings.Cut(ref, " ")
		if b, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			local[b] = hash
			continue
		}
		rest, ok := strings.CutPrefix(ref, "refs/remotes/")
		if !ok {
			continue
		}
		for name, v := range views { // a remote's name may hold a slash
			b, ok := strings.CutPrefix(rest, name+"/")
			switch {
			case !ok:
			case b == "HEAD" && symref != "":
				v.DefaultBranch, _ = strings.CutPrefix(symref, "refs/remotes/"+name+"/")
			case b != "HEAD":
				v.Heads[b] = hash
			}
			views[name] = v
		}
	}
	for name, v := range views {
		for _, b := range []string{"main", "master"} {
			if v.DefaultBranch == "" && v.Heads[b] != "" {
				v.DefaultBranch = b
			}
		}
		views[name] = v
	}
	return local, views, nil
}

// otherWorktrees is the branches the clone's other worktrees have out:
// every worktree but the one of dir.
func otherWorktrees(ctx context.Context, run gitscan.Runner, dir string) (map[string]bool, error) {
	top, err := run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("git cannot name the checkout: %w", err)
	}
	here := filepath.Clean(strings.TrimSpace(string(top)))
	out, err := run(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git cannot list the worktrees: %w", err)
	}
	theirs := map[string]bool{}
	for block := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n\n") {
		var path, branch string
		for line := range strings.SplitSeq(block, "\n") {
			if p, ok := strings.CutPrefix(line, "worktree "); ok {
				path = filepath.Clean(p)
			}
			if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				branch = b
			}
		}
		if branch != "" && path != here {
			theirs[branch] = true
		}
	}
	return theirs, nil
}

// madeHere is the commits the match made: reachable from its local
// branches (ours: not those another worktree has out) and tags or from
// its HEAD's reflog, and from no trusted commit.
func madeHere(ctx context.Context, run gitscan.Runner, dir string, trusted []string, ours map[string]string) (map[string]bool, error) {
	args := []string{"rev-list", "--max-count=20000", "--ignore-missing", "--tags"}
	for _, b := range sortedKeys(ours) {
		args = append(args, "refs/heads/"+b)
	}
	if out, err := run(ctx, dir, "reflog", "show", "--format=%H", "-n", "500", "HEAD"); err == nil {
		args = append(args, slices.Compact(strings.Fields(string(out)))...)
	}
	args = append(append(args, "--not"), trusted...)
	out, err := run(ctx, dir, args...)
	if err != nil {
		return nil, fmt.Errorf("git cannot list the match's commits: %w", err)
	}
	mine := map[string]bool{}
	for _, sha := range strings.Fields(string(out)) {
		mine[sha] = true
	}
	return mine, nil
}

// remoteDefaultsOf is, by push url, the default branch of each remote of
// the checkout in dir and its commit, as the clone has them now.
func (s *Service) remoteDefaultsOf(ctx context.Context, dir string) map[string]review.RemoteDefault {
	run := s.reviewGit()
	urls, err := pushURLs(ctx, run, dir)
	if err != nil {
		return nil
	}
	first := map[string]string{}
	for name, us := range urls {
		first[name] = us[0]
	}
	_, views, err := refViews(ctx, run, dir, first)
	if err != nil {
		return nil
	}
	d := map[string]review.RemoteDefault{}
	for name, v := range views {
		if sha := v.DefaultSHA(); sha != "" {
			for _, url := range urls[name] {
				d[url] = review.RemoteDefault{Branch: v.DefaultBranch, SHA: sha}
			}
		}
	}
	return d
}

// recordRemoteDefaults keeps d, read before the agent ran, as what the
// scan measures each remote's default branch from.
func (s *Service) recordRemoteDefaults(d map[string]review.RemoteDefault) {
	if len(d) == 0 {
		return
	}
	records, err := s.reviewRecords()
	if err == nil {
		canon := make(map[string]review.RemoteDefault, len(d))
		for url, rd := range d {
			canon[records.Canonical(url)] = rd
		}
		err = records.RecordDefaults(canon)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: review: cannot keep the remotes' default branches:", err)
	}
}

// configPath is the config file the service reads: ConfigPath, else the
// default.
func (s *Service) configPath() string {
	path := s.ConfigPath
	if path == "" {
		path = config.Path()
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// reviewGit runs the scan's git: ReviewGit, else scanGit.
func (s *Service) reviewGit() gitscan.Runner {
	if s.ReviewGit != nil {
		return s.ReviewGit
	}
	return scanGit
}

// scanGit reads a match's checkout, whose config the agent writes,
// in-process: no program it names runs and no remote is asked.
func scanGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	out, err := gitread.Run(ctx, dir, args...)
	if len(out) > review.MaxDiff {
		return nil, gitscan.ErrTooLarge
	}
	return out, err
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// refsStamp changes when a ref, a reflog, HEAD or the config of the
// checkout changes: a stat of each file under refs and logs.
func refsStamp(gitDir, commonDir string) string {
	h := fnv.New64a()
	for _, p := range []string{
		filepath.Join(gitDir, "HEAD"), filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(commonDir, "packed-refs"), filepath.Join(commonDir, "config"),
	} {
		_, _ = fmt.Fprintf(h, "%s=%s;", p, fileStamp(p))
	}
	for _, root := range []string{filepath.Join(commonDir, "refs"), filepath.Join(commonDir, "logs", "refs")} {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				_, _ = fmt.Fprintf(h, "%s=%s;", p, fileStamp(p))
			}
			return nil
		})
	}
	return fmt.Sprintf("%x;", h.Sum64())
}

// fileStamp changes when the file at path changes; "-" when it is not there.
func fileStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}

// noReview refuses a review act that is not the owner's, at a console or
// on a paired phone.
const noReview = "only you review, at a console"

// notPaired refuses a review act of a phone whose key line is gone.
const notPaired = "this phone is not paired with this host any more · pair it again"

// pairedPhone: id is the id of a phone key line the gate still lets in.
// The gate passes the id of the key line a phone came in by.
func (s *Service) pairedPhone(id string) bool {
	return setup.PairedPhone(s.home(), id)
}

// movedCard says why the phone's card of x on branch opens nothing: the
// session pushed past it, or it left the list (approved, dismissed, its
// pull request merged).
func (s *Service) movedCard(x sample.Session, branch string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if branch != "" && slices.ContainsFunc(s.cur.Reviews, func(r review.Summary) bool { return r.Of(x.Pane, x.Name) && r.Branch == branch }) {
		return x.Name + " pushed a newer commit to " + branch + " · open it again"
	}
	return "this review is done · it left the list"
}

// reviewActOf is the review act recID names, and its pane.
func reviewActOf(recID string) (prefix, pane string, ok bool) {
	for _, p := range []string{proto.ReviewPrefix, proto.ReviewSendPrefix, proto.ReviewCommentPrefix, proto.ReviewCommentsPrefix, proto.ReviewOKPrefix, proto.ReviewDiscardPrefix, proto.ReviewSentPrefix, proto.ReviewDismissPrefix} {
		if pane, ok := strings.CutPrefix(recID, p); ok {
			return p, pane, true
		}
	}
	return "", "", false
}

// reviewAct serves the review pane's act, or Pocket's, on the session in
// pane: only while the pane holds the session in the folder the review
// read, at the head it read. The comments and the ok go to the review's
// store. A phone (a.Phone) names the folder and the remote by their
// PhoneToken: neither leaves the host.
func (s *Service) reviewAct(ctx context.Context, a proto.Act, prefix, pane string) proto.Result {
	phone := a.Phone != ""
	dirOf := func(dir string) string {
		if phone {
			return s.phoneToken(filepath.Clean(dir))
		}
		return filepath.Clean(dir)
	}
	x, ok := s.sessionAt(pane)
	if !ok {
		return proto.Result{Err: "no agent session in " + pane + " any more"}
	}
	var in proto.ReviewAct // the read names no card: it reads CardOf's
	parsed := json.Unmarshal([]byte(a.Text), &in) == nil
	if in.Session != "" {
		if y, ok := s.sessionOfPhoneID(in.Session); !ok || y.Pane != x.Pane || y.PID != x.PID {
			return proto.Result{Err: "the session of this review ended · open the chat again"}
		}
	}
	s.mu.Lock()
	card, carded := review.CardAt(s.cur.Reviews, x.Pane, x.Name, in.Branch, in.Head)
	s.mu.Unlock()
	if carded && card.Dir != "" { // as checkoutOf, of the card the act names
		x.Cwd = card.Dir
	}
	if x.Cwd == "" { // its real path is the service's own folder
		return proto.Result{Err: "the folder of " + x.Name + " is not known"}
	}
	x.Cwd = realPath(x.Cwd)
	ctx, cancel := context.WithTimeout(ctx, reviewMatchTimeout)
	defer cancel()
	run := s.reviewGit()
	git := func(args ...string) (string, error) {
		out, err := run(ctx, x.Cwd, args...)
		return strings.TrimSpace(string(out)), err
	}
	// The review is of the card's head and branch, which need not be
	// checked out; a session with no card is reviewed at its HEAD.
	head, branch := card.Head, card.Branch
	if !carded {
		var err error
		if head, err = git("rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}"); err != nil {
			return proto.Result{Err: "git cannot read the head of " + x.Name}
		}
		branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
	}
	if !carded {
		card = review.Summary{}
	}
	if prefix == proto.ReviewPrefix {
		drawn := carded && head == in.Head && (in.Branch == "" || branch == in.Branch)
		if phone && in.Head != "" && !drawn {
			return proto.Result{Err: s.movedCard(x, in.Branch)} // never another card's change
		}
		return s.reviewRead(ctx, run, git, x, dirOf(x.Cwd), head, branch, card.Base)
	}
	if !parsed || in.Head == "" || in.Dir == "" {
		return proto.Result{Err: "the review act does not read"}
	}
	if phone && in.Dir != dirOf(x.Cwd) || !phone && realPath(in.Dir) != dirOf(x.Cwd) {
		return proto.Result{Err: x.Name + " is not in the folder this review read · open the review again"}
	}
	if head != in.Head {
		return proto.Result{Err: x.Name + " has a newer commit · review it first"}
	}
	if branch == "" {
		return proto.Result{Err: x.Name + " is on no branch: a review is kept per branch"}
	}
	changed := proto.Result{Err: x.Name + " changed branch · review it again"}
	if in.Branch != "" && in.Branch != branch {
		return changed
	}
	repo := s.reviewRepo(ctx, run, git, x, card, branch)
	store, err := review.Open(s.reviewsRoot(), repo, branch)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	records, err := s.reviewRecords()
	if err != nil {
		return proto.Result{Err: "the review cannot open its records: " + err.Error()}
	}
	store.SealedBy(records) // an ok is the service's own, signed
	switch prefix {
	case proto.ReviewDismissPrefix:
		if !carded || card.State != "waits" || card.Head != in.Head || card.URL == "" {
			return proto.Result{Err: "only the card of a held push is dismissed"}
		}
		return errResult(records.Dismiss(review.Dismissal{URL: card.URL, Ref: "refs/heads/" + branch, Head: head, Over: card.Over}))
	case proto.ReviewCommentPrefix:
		c := in.Comment
		if c == nil || c.File == "" || c.Line < 1 || c.Side != "old" && c.Side != "new" {
			return proto.Result{Err: "the comment names no line"}
		}
		if c.End == c.Line {
			c.End = 0
		}
		if c.End != 0 && (c.End < c.Line || c.End-c.Line >= review.MaxRange) {
			return proto.Result{Err: fmt.Sprintf("the comment's lines do not read: %d to %d", c.Line, c.End)}
		}
		c.Head, c.At = head, s.now().UTC()
		if in.Was != nil {
			return errResult(store.Move(*in.Was, *c))
		}
		return errResult(store.Comment(*c))
	case proto.ReviewCommentsPrefix:
		body := proto.ReviewComments{Unsent: store.Unsent(head), Older: store.Older(head)}
		if to, err := s.reviewFor(ctx, git, x, card, branch); err == nil {
			if phone {
				to = s.phoneFor(to)
			}
			body.For = &to
		}
		for _, e := range store.History() {
			if e.Kind == "send" && e.Branch == branch && e.Head != head {
				body.Sent = append(body.Sent, e)
			}
		}
		raw, err := json.Marshal(body)
		if err != nil {
			return proto.Result{Err: err.Error()}
		}
		return proto.Result{Body: raw}
	case proto.ReviewDiscardPrefix:
		return errResult(store.Discard(in.Typed))
	case proto.ReviewSendPrefix:
		res := s.reviewSend(ctx, git, x, store, head, card.Base)
		if res.Err == "" {
			s.learnAfterSend(repo)
		}
		return res
	case proto.ReviewSentPrefix:
		if len(in.Sent) > 0 { // what the console pasted, not what came since
			cs := slices.DeleteFunc(store.Unsent(head), func(c review.Comment) bool { return !slices.ContainsFunc(in.Sent, c.SameText) })
			if len(cs) == 0 {
				return proto.Result{}
			}
			if err := store.SentPaste(review.Entry{Head: head, Comments: cs}); err != nil {
				return proto.Result{Err: err.Error()}
			}
			s.learnAfterSend(repo)
			return proto.Result{}
		}
		if err := store.Sent(head); errors.Is(err, review.ErrNothingToSend) {
			return proto.Result{}
		} else if err != nil {
			return proto.Result{Err: err.Error()}
		}
		s.learnAfterSend(repo)
		return proto.Result{}
	}
	to, err := s.reviewFor(ctx, git, x, card, branch)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	seen := to
	if phone {
		seen = s.phoneFor(to)
	}
	if in.ReviewFor != seen {
		return changed
	}
	if to.Fetch {
		return proto.Result{Err: fetchFirst}
	}
	from := "desk"
	if phone {
		from = "pocket"
	}
	return s.reviewOK(ctx, x, store, head, to, from)
}

// phoneFor is to as a phone sees it: the remote's url, which can hold a
// token or a path, by its phone token.
func (s *Service) phoneFor(to proto.ReviewFor) proto.ReviewFor {
	to.URL = s.phoneToken(to.URL)
	return to
}

// phoneKeyFile holds the host's phone token secret, in the matchblox state.
const phoneKeyFile = "phone-token.key"

// phoneToken is v's proto.PhoneToken under the host's secret: 32 random
// bytes made once and kept owner-only. A host that cannot keep it uses a
// secret of this run: the phone reads the review again after a restart.
func (s *Service) phoneToken(v string) string {
	s.phoneKeyOnce.Do(func() {
		path := s.StatePath
		if path == "" {
			path = state.Path()
		}
		key, err := phoneKey(filepath.Join(filepath.Dir(path), phoneKeyFile))
		if err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: phone token key:", err)
			key = make([]byte, 32)
			_, _ = rand.Read(key)
		}
		s.phoneKey = key
	})
	return proto.PhoneToken(s.phoneKey, v)
}

// phoneKey reads the 32-byte secret at path, or makes it there, 0600.
func phoneKey(path string) ([]byte, error) {
	if key, err := os.ReadFile(path); err == nil && len(key) == 32 {
		return key, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		if key, err := os.ReadFile(path); err == nil && len(key) == 32 {
			return key, nil // another run made it first
		}
		return nil, fmt.Errorf("%s is not a key: remove it and matchblox makes a new one", path)
	}
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(key); err != nil {
		return nil, errors.Join(err, f.Close(), os.Remove(path))
	}
	return key, f.Close()
}

// reviewReadMaxLines bounds a file a review: read sends whole; a longer
// one goes as TooLarge, without its hunks. reviewReadMaxBody bounds the
// read's JSON, well under the 16 MiB line of the phone's stream.
const (
	reviewReadMaxLines = 4000
	reviewReadMaxBody  = 4 << 20
)

// reviewRepo is the repository the review of x on branch is kept for: the
// card's remote, else the repository the push goes to, as the scan reads it.
func (s *Service) reviewRepo(ctx context.Context, run gitscan.Runner, git func(...string) (string, error), x sample.Session, card review.Summary, branch string) string {
	if card.Repo != "" {
		return card.Repo
	}
	repo := review.RepoKey(ctx, run, x.Cwd)
	if to, err := s.reviewFor(ctx, git, x, card, branch); err == nil {
		repo = repoOf(to.URL, repo)
	}
	return repo
}

// reviewTooLarge is the read's note when some file went without its hunks
// or some file or commit is not listed.
const reviewTooLarge = "the change is too large to send whole · open files one by one"

// reviewBase is the commit a review of x diffs against: the branch x
// started from, else the host's default branch. note says when that
// branch is gone.
func (s *Service) reviewBase(git func(...string) (string, error), x sample.Session) (against, sha, note string) {
	s.mu.Lock()
	recorded := s.cur.StartBranch[x.Name]
	s.mu.Unlock()
	against, sha, gone := review.Base(git, recorded)
	if gone && sha != "" {
		note = "The diff shows against " + against + ". " + recorded + " is gone."
	}
	return against, sha, note
}

// reviewRead answers a review: read: the change of branch at head, as
// Pocket draws it: from base, a card's, else from the branch x started
// from.
func (s *Service) reviewRead(ctx context.Context, run gitscan.Runner, git func(...string) (string, error), x sample.Session, dir, head, branch, base string) proto.Result {
	against, sha, note := s.reviewBase(git, x)
	if base != "" {
		if _, err := git("cat-file", "-e", "--end-of-options", base+"^{commit}"); err != nil {
			return proto.Result{Err: fetchFirst + ": " + x.Name + "'s clone lacks " + base[:min(7, len(base))]}
		}
		against, sha, note = base[:min(7, len(base))], base, ""
	}
	if sha == "" {
		return proto.Result{Err: "No changes to review: " + x.Name + " has no base branch to compare with (main, master or origin/HEAD)."}
	}
	if _, err := git("cat-file", "-e", "--end-of-options", head+"^{commit}"); review.IsSHA(head) && err != nil {
		return proto.Result{Err: fetchFirst + ": " + x.Name + "'s clone lacks " + head[:7]}
	}
	r, err := review.LoadAt(ctx, run, x.Cwd, sha, head)
	if err != nil {
		return proto.Result{Err: "No changes to review: git cannot read " + x.Name + "."}
	}
	r.Session, r.Branch, r.Note = x.Name, branch, note
	raw, err := fitReviewRead(proto.ReviewRead{Dir: dir, Against: against, Review: r, Ranges: true}, reviewReadMaxBody)
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	return proto.Result{Body: raw}
}

// fitReviewRead is read as JSON of max bytes at most. Files go whole in
// their order until the next would pass max; the rest go by their counts,
// TooLarge. Files and commits that do not fit even so are left out. Any of
// it puts reviewTooLarge in the note.
func fitReviewRead(read proto.ReviewRead, max int) ([]byte, error) {
	files, commits := read.Review.Files, read.Review.Commits
	cut := false
	lean := make([]review.File, len(files))
	for i, f := range files {
		lean[i] = f
		if len(f.Hunks) > 0 {
			lean[i].Hunks, lean[i].TooLarge = nil, true
		}
	}
	read.Review.Note = strings.Join(slices.DeleteFunc([]string{read.Review.Note, reviewTooLarge}, func(s string) bool { return s == "" }), " · ")
	read.Review.Files, read.Review.Commits = []review.File{}, []review.Commit{}
	envelope, err := json.Marshal(read)
	if err != nil {
		return nil, err
	}
	used := len(envelope)
	sizeOf := func(v any) (int, error) {
		b, err := json.Marshal(v)
		return len(b) + 1, err // and its comma
	}
	for _, c := range commits {
		n, err := sizeOf(c)
		if err != nil {
			return nil, err
		}
		if used+n > max/8 {
			cut = true
			break
		}
		read.Review.Commits = append(read.Review.Commits, c)
		used += n
	}
	leanSize := make([]int, 0, len(lean))
	for _, f := range lean {
		n, err := sizeOf(f)
		if err != nil {
			return nil, err
		}
		if used+n > max {
			cut = true
			break
		}
		leanSize = append(leanSize, n)
		used += n
	}
	read.Review.Files = lean[:len(leanSize)]
	whole := true
	for i := range read.Review.Files {
		f := files[i]
		if !whole || len(f.Hunks) == 0 {
			continue
		}
		lines := 0
		for _, h := range f.Hunks {
			lines += len(h.Lines)
		}
		n, err := sizeOf(f)
		if err != nil {
			return nil, err
		}
		if lines > reviewReadMaxLines {
			continue
		}
		if used-leanSize[i]+n > max {
			whole = false
			continue
		}
		read.Review.Files[i] = f
		used += n - leanSize[i]
	}
	if whole && !cut && !slices.ContainsFunc(read.Review.Files, func(f review.File) bool { return f.TooLarge }) {
		read.Review.Note = strings.TrimSuffix(strings.TrimSuffix(read.Review.Note, reviewTooLarge), " · ")
	}
	return json.Marshal(read)
}

// reviewSend pastes the comments kept unsent at head to x's agent, as the
// desk's review does, and moves them to the history once the paste went.
// base is the card's, "" none. A paste that did not go whole keeps them.
func (s *Service) reviewSend(ctx context.Context, git func(...string) (string, error), x sample.Session, store *review.Store, head, base string) proto.Result {
	defer s.reviewSends.lock(x.Pane)() // a second send at the same time finds nothing to send
	if ctx.Err() != nil {
		return proto.Result{Err: "another send to " + x.Name + " took too long · try again"}
	}
	cs := store.Unsent(head)
	if len(cs) == 0 {
		return proto.Result{Err: "no comments to send"}
	}
	against, _, _ := s.reviewBase(git, x)
	if base != "" {
		against = base[:min(7, len(base))]
	}
	text := reviewText(x.Name, against, cs)
	if len(text) > proto.MaxPaste {
		return proto.Result{Err: fmt.Sprintf("the review is %d bytes: the most is %d", len(text), proto.MaxPaste)}
	}
	s.typingActs.add()
	defer s.typingActs.done()
	send := review.Entry{Kind: "send", Head: head, Comments: cs, Paste: lineSum(text), Against: against, At: s.now().UTC()}
	defer s.reviewSends.began(send)() // the chat can show the line before the history has it
	res := refusedStep(s.paste(ctx, x.Pane, proto.Act{RecID: proto.PastePrefix + x.Pane, Confirm: "y", Text: text, PID: x.PID, Start: x.Start}))
	if res.Err != "" {
		if len(res.Ran) > 0 {
			res.Err = "the review is in the prompt of " + x.Name + ", not entered: " + res.Err
		}
		return res
	}
	if err := store.SentPaste(send); err != nil {
		return proto.Result{Note: fmt.Sprintf("%d %s", len(cs), plural(len(cs), "comment")) + " went to " + x.Name + " · the history did not keep them: " + err.Error()}
	}
	return proto.Result{}
}

// reviewText is the paste of a review's comments, in the desk's words.
func reviewText(name, against string, cs []review.Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, reviewLead+"%s against %s: %d %s.\n", name, against, len(cs), plural(len(cs), "comment"))
	for i, c := range cs {
		where := printed(c.File) + ":" + fmt.Sprint(c.Line)
		if c.End > c.Line {
			where += "-" + fmt.Sprint(c.End)
		}
		if c.Side == "old" {
			where += " (removed)"
		}
		fmt.Fprintf(&b, "\n%d. %s\n   %s\n   %s\n", i+1, where, indented(review.ClipCode(c.Code, 300)), indented(clipRunes(strings.TrimSpace(c.Text), 500)))
	}
	return b.String()
}

// indented keeps each line of s under its comment, each break of any kind
// a new line, so no line of the code or the text reads as the next comment.
// A blank line stays blank.
func indented(s string) string {
	lines := strings.Split(lineBreaks.Replace(s), "\n")
	for i, line := range lines {
		if lines[i] = printed(line); i > 0 && line != "" {
			lines[i] = "   " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// printed is s with every character the reader cannot see shown as
// <U+XXXX>: what the agent reads is what the phone sent. It keeps a tab,
// what prints, and spaces. A joiner stays only alone between two visible
// characters, and an emoji's selector only once after one, as emoji are
// made; a control, a line break, a tag, any other selector, a character
// that turns text around or one that shows nothing shows as its code.
func printed(s string) string {
	rs := []rune(s)
	shown := func(i int) bool { // a character the reader sees
		if i < 0 || i >= len(rs) {
			return false
		}
		r := rs[i]
		return unicode.IsPrint(r) && r != '\u2800' &&
			!unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
	}
	var b strings.Builder
	for i, r := range rs {
		keep := r == '\t' || unicode.Is(unicode.Zs, r) || shown(i)
		switch r {
		case '\u200c', '\u200d':
			before := i - 1
			if before > 0 && (rs[before] == '\ufe0f' || rs[before] == '\ufe0e') && shown(before-1) {
				before-- // an emoji's selector, as in 🏳️‍🌈
			}
			keep = shown(before) && shown(i+1)
		case '\ufe0e', '\ufe0f':
			keep = shown(i - 1)
		}
		if keep {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "<U+%04X>", r)
		}
	}
	return b.String()
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// fetchFirst refuses an ok the clone cannot say what it goes over.
const fetchFirst = "fetch first, then review"

// reviewFor is the push an ok on branch is for now. Of a card: the remote
// the scan asked, what it had and the base it measured from. Else to its
// push remote, over the remote head the clone knows, which is what the
// hold's Judge looks for, from the base the read shows. A clone with no
// remote-tracking ref of the branch, single branch or shallow, goes over
// the head the hold last let go there; with none, and an upstream that
// says the remote has the branch, it fetches first.
func (s *Service) reviewFor(ctx context.Context, git func(...string) (string, error), x sample.Session, card review.Summary, branch string) (proto.ReviewFor, error) {
	remote := pushRemote(git, branch)
	if card.URL != "" {
		return proto.ReviewFor{Branch: branch, Remote: remote, URL: card.URL, Over: card.Over, Base: card.Base}, nil
	}
	urls, err := pushURLs(ctx, s.reviewGit(), x.Cwd)
	if err != nil {
		return proto.ReviewFor{}, err
	}
	url := ""
	if us := urls[remote]; len(us) > 0 {
		url = us[0]
	}
	if configuredRemote(git, branch) == "" { // no remote of its own: the one its last push went to
		url, remote = s.pushedTo(x.Cwd, branch, urls, url, remote)
	}
	if url == "" {
		return proto.ReviewFor{}, errors.New(x.Name + " has no remote to push " + branch + " to")
	}
	url = s.canonURL(url)
	ref := "refs/heads/" + branch
	to := proto.ReviewFor{Branch: branch, Remote: remote, URL: url}
	_, to.Base, _ = s.reviewBase(git, x)
	to.Over, _ = git("rev-parse", "--verify", "--quiet", "--end-of-options", "refs/remotes/"+remote+"/"+branch+"^{commit}")
	if to.Over != "" || tracks(git, remote, ref) {
		return to, nil // a fetch tracks the branch: the remote had none at the last one
	}
	records, err := s.reviewRecords()
	if err != nil {
		return proto.ReviewFor{}, err
	}
	to.Over = records.LastPass(url, ref)
	if to.Over == "" {
		up, _ := git("config", "--get", "branch."+branch+".merge")
		upRemote, _ := git("config", "--get", "branch."+branch+".remote")
		to.Fetch = up == ref && upRemote == remote
	}
	return to, nil
}

// tracks: a fetch of remote keeps a remote-tracking ref of ref.
func tracks(git func(...string) (string, error), remote, ref string) bool {
	specs, _ := git("config", "--get-all", "remote."+remote+".fetch")
	for spec := range strings.SplitSeq(specs, "\n") {
		src, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(spec), "+"), ":")
		if src == ref || src == "refs/heads/*" {
			return true
		}
	}
	return false
}

// reviewOK approves head for the push to, from the desk or pocket, and
// tells the agent in one line.
func (s *Service) reviewOK(ctx context.Context, x sample.Session, store *review.Store, head string, to proto.ReviewFor, from string) proto.Result {
	if n := len(store.Unsent(head)) + len(store.Older(head)); n > 0 {
		are := "are"
		if n == 1 {
			are = "is"
		}
		return proto.Result{Err: fmt.Sprintf("%d %s %s not sent · discard them first", n, plural(n, "comment"), are)}
	}
	if err := store.Approve(head, from, review.Target{URL: to.URL, Ref: "refs/heads/" + to.Branch, Over: to.Over, Base: to.Base}); err != nil {
		return proto.Result{Err: err.Error()}
	}
	s.typingActs.add()
	defer s.typingActs.done()
	short := head[:min(7, len(head))]
	text := "review ok · push " + short
	switch {
	case to.Over == head: // the remote has it: a branch ready for review
		text = "review ok · " + short
	case head == zeroSHA:
		text = "review ok · delete " + to.Branch
	}
	res := refusedStep(s.paste(ctx, x.Pane, proto.Act{RecID: proto.PastePrefix + x.Pane, Confirm: "y", Text: text, PID: x.PID, Start: x.Start}))
	if res.Err != "" {
		return proto.Result{Note: "ok to push " + short + " is kept · " + x.Name + " was not told: " + res.Err}
	}
	return res
}

// pushRemote is the remote git pushes branch to: its pushRemote, the
// pushDefault, its remote, else origin.
func pushRemote(git func(...string) (string, error), branch string) string {
	return cmp.Or(configuredRemote(git, branch), "origin")
}

// configuredRemote is the remote the config names for a push of branch:
// its pushRemote, the pushDefault, its remote; "" none.
func configuredRemote(git func(...string) (string, error), branch string) string {
	for _, key := range []string{"branch." + branch + ".pushRemote", "remote.pushDefault", "branch." + branch + ".remote"} {
		if out, err := git("config", "--get", key); err == nil && out != "" {
			return out
		}
	}
	return ""
}

// pushedTo is the url, and its remote's name in urls, that the newest
// recorded push of branch from dir went to; else url and remote.
func (s *Service) pushedTo(dir, branch string, urls map[string][]string, url, remote string) (string, string) {
	records, err := s.reviewRecords()
	if err != nil {
		return url, remote
	}
	ps, _ := records.Pushes()
	for i := len(ps) - 1; i >= 0; i-- {
		if p := ps[i]; p.Dir == dir && p.Branch == branch && p.URL != "" {
			for _, name := range sortedKeys(urls) {
				if slices.ContainsFunc(urls[name], func(u string) bool { return records.Canonical(u) == records.Canonical(p.URL) }) {
					return p.URL, name
				}
			}
		}
	}
	return url, remote
}

func errResult(err error) proto.Result {
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	return proto.Result{}
}
