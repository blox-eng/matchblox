package app

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"image/color"
	"io"
	"slices"
	"strconv"
	"strings"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

const (
	// reviewSendMax is the most bytes of one review message: under the
	// service's paste cap (proto.MaxPaste), with room.
	reviewSendMax = 15000
	// reviewWait is how many quarter-seconds the pane waits for the list to
	// take its word, and reviewSendWait for the service's answer to the
	// paste, before it says so and takes the keys back.
	reviewWait     = 12
	reviewSendWait = 20
	reviewField    = 500 // the most runes of one comment
	reviewGutterW  = 15  // the cursor, the comment mark, the old and the new number, the sign
	reviewSideMin  = 160 // the fewest columns that draw old and new side by side
	reviewBarCells = 5
)

// reviewPane is the state of `matchblox frame --kind=review`.
type reviewPane struct {
	spec      reviewSpec
	ready     bool   // the diff was read
	why       string // the sentence that says there is nothing to review
	diff      *reviewDiff
	at        int  // the file shown, or chosen in the file list
	cur       int  // the line the cursor is on
	filesView bool // a large diff: the file list shows
	side      bool // old and new side by side, from reviewSideMin columns
	comments  map[string]reviewComment
	field     *string // the comment being typed; nil when no field is open
	note      string
	done      bool // the list or the service has not answered yet
	ticks     int
	wait      int               // the ticks it waits for that answer
	sentID    string            // the act id of the paste in flight; "" when none
	n         int               // the comments in that paste
	pending   map[string]string // the review acts in flight: their prefix by act id
	confirm   *string           // what the owner types to discard the comments and push; nil when not asked
	sent      []review.Entry    // the sends of the branch at earlier heads
	to        *proto.ReviewFor  // the push an ok is for, as the service read it; nil until it answers
	older     []review.Comment  // unsent at older heads, their lines not found at this one
	saving    map[string]string // the comment acts in flight: the line's commentKey by act id
	unsaved   map[string]bool   // the comments the service refused to keep, by commentKey
	leaving   bool              // confirm asks to leave the unsaved comments, not to discard
}

// rkeys are the keys the review names in its words, each from its binding.
type rkeys struct{ esc, enter, add, move string }

func (m frameModel) rkeys() rkeys {
	return rkeys{
		esc:   m.keys.main.Back.Help().Key,
		enter: m.keys.side.Enter.Help().Key,
		add:   m.keys.board.Copy.Help().Key,
		move:  m.keys.main.Up.Help().Key,
	}
}

// leaves: esc, ctrl+q and ctrl+c all leave the review, as they leave the
// field.
func (m frameModel) leaves(k tea.KeyPressMsg) bool {
	return bkey.Matches(k, m.keys.main.Back, m.keys.side.Flip, m.keys.global.Quit)
}

// reviewHandFailed: tmux did not take the act.
type reviewHandFailed struct{}

// reviewFrameFromArgv builds the review pane from the flags after `frame`.
func reviewFrameFromArgv(m Model, args []string) (frameModel, error) {
	fs := flag.NewFlagSet("frame", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	kind := fs.String("kind", "", "")
	spec := reviewSpec{}
	fs.StringVar(&spec.name, "session", "", "")
	fs.StringVar(&spec.host, "host", "", "")
	fs.StringVar(&spec.pane, "pane", "", "")
	fs.StringVar(&spec.dir, "dir", "", "")
	fs.StringVar(&spec.base, "base", "", "")
	fs.StringVar(&spec.branch, "branch", "", "")
	fs.StringVar(&spec.head, "head", "", "")
	fs.StringVar(&spec.from, "from", "", "")
	fs.BoolVar(&spec.held, "held", false, "")
	if err := fs.Parse(args); err != nil {
		return frameModel{}, err
	}
	if *kind != "review" || spec.name == "" || spec.pane == "" {
		return frameModel{}, fmt.Errorf("frame --kind=review needs --session and --pane")
	}
	f := newFrame("review", m)
	f.rev = &reviewPane{spec: spec, comments: map[string]reviewComment{}}
	return f, nil
}

// reviewLoad reads the diff off the update loop.
func (m frameModel) reviewLoad() tea.Cmd {
	spec := m.rev.spec
	return func() tea.Msg { return loadReview(spec) }
}

func (m frameModel) reviewMode(mode string) tea.Cmd {
	run, pane := m.tmuxRun(), m.opt.Pane
	if run == nil {
		return nil
	}
	return func() tea.Msg {
		writeMode(run, pane, mode)
		return nil
	}
}

// reviewTake is what the review pane does with its own messages.
func (m *frameModel) reviewTake(msg tea.Msg) (tea.Cmd, bool) {
	r := m.rev
	switch msg := msg.(type) {
	case reviewLoaded:
		r.ready, r.why, r.diff = true, msg.why, msg.diff
		if msg.diff != nil {
			r.at, r.filesView = 0, msg.diff.big
			r.cur = r.firstLine()
			return m.reviewSendAct(proto.ReviewCommentsPrefix, proto.ReviewAct{}), true
		}
	case reviewFileLoaded:
		if r.diff == nil || msg.at >= len(r.diff.files) {
			return nil, true
		}
		if msg.why != "" {
			r.note = msg.why
			return nil, true
		}
		r.diff.files[msg.at] = msg.file
		if msg.at == r.at {
			r.cur = r.firstLine()
		}
	case fromConn:
		res, ok := msg.msg.(resultMsg)
		if !ok || msg.conn != m.conn {
			return nil, false // the console's own messages: Model takes them
		}
		id := proto.Result(res).ActID
		if r.sentID != "" && id == r.sentID {
			return m.reviewSentResult(proto.Result(res)), true
		}
		prefix, mine := r.pending[id]
		if !mine {
			return nil, false
		}
		delete(r.pending, id)
		if key, ok := r.saving[id]; ok {
			delete(r.saving, id)
			if _, here := r.comments[key]; here && res.Err != "" {
				if r.unsaved == nil {
					r.unsaved = map[string]bool{}
				}
				r.unsaved[key] = true
			} else {
				delete(r.unsaved, key)
			}
		}
		return m.reviewAnswer(prefix, proto.Result(res)), true
	case reviewHandFailed:
		r.done = false
		r.note = "the list was not told: tmux refused. " + m.rkeys().esc + " tries again"
	default:
		return nil, false
	}
	return nil, true
}

// reviewSentResult is the service's answer to the paste. A refusal stays
// in the pane, with its comments, and says why. Else the pane tells the list,
// which gives the keys and restores the agent view.
func (m *frameModel) reviewSentResult(res proto.Result) tea.Cmd {
	r := m.rev
	r.sentID = ""
	if why := cmp.Or(res.Err, lastOf(res.Skipped)); why != "" {
		r.done = false
		r.note = "not sent: " + reviewClip(reviewVisible(why), 200)
		return nil
	}
	var pasted []review.Comment
	for _, c := range r.sorted() {
		pasted = append(pasted, *c.kept())
	}
	sent := m.reviewSendAct(proto.ReviewSentPrefix, proto.ReviewAct{Sent: pasted}) // these comments are sent now
	_, hand := m.reviewHand(reviewAct{Act: "sent", Host: r.spec.host, Pane: r.spec.pane, N: r.n})
	return func() tea.Msg { // the mark goes out before the list ends the pane
		var lost tea.Msg
		if sent != nil {
			lost = sent()
		}
		if hand != nil {
			if failed := hand(); failed != nil {
				return failed
			}
		}
		return lost
	}
}

// reviewKeeps: the service keeps this review's comments and ok: a review
// of this machine, read at a commit, with a conn to the service.
func (m *frameModel) reviewKeeps() bool {
	r := m.rev
	return m.conn != nil && r.spec.host == "" && r.diff != nil && r.diff.head != ""
}

// reviewKeep sends the comment c on line key to the service to keep, and
// remembers which line the answer is for.
func (m *frameModel) reviewKeep(key string, c reviewComment, was *review.Comment) tea.Cmd {
	r := m.rev
	id, cmd := m.reviewSendID(proto.ReviewCommentPrefix, proto.ReviewAct{Comment: c.kept(), Was: was})
	if cmd == nil {
		return nil
	}
	if r.saving == nil {
		r.saving = map[string]string{}
	}
	r.saving[id] = key
	return cmd
}

// reviewSendAct sends a review act on the pane's own conn, at the head and
// in the folder the review read, on the card's branch; nil when the service keeps nothing of
// this review.
func (m *frameModel) reviewSendAct(prefix string, in proto.ReviewAct) tea.Cmd {
	_, cmd := m.reviewSendID(prefix, in)
	return cmd
}

// reviewSendID is reviewSendAct, with the act's id.
func (m *frameModel) reviewSendID(prefix string, in proto.ReviewAct) (string, tea.Cmd) {
	r := m.rev
	if !m.reviewKeeps() {
		return "", nil
	}
	in.Head, in.Dir = r.diff.head, r.spec.dir
	if r.to != nil {
		in.ReviewFor = *r.to
	}
	in.Branch = cmp.Or(r.spec.branch, in.Branch) // the card's: the service acts on it
	raw, err := json.Marshal(in)
	if err != nil {
		return "", nil
	}
	id, cmd := m.sendOn(m.conn, proto.Act{RecID: prefix + r.spec.pane, Text: string(raw)})
	if r.pending == nil {
		r.pending = map[string]string{}
	}
	r.pending[id] = prefix
	return id, cmd
}

// reviewDismiss asks the service to drop the held push's card for good:
// the push still waits.
func (m *frameModel) reviewDismiss() tea.Cmd {
	r := m.rev
	raw, err := json.Marshal(proto.ReviewAct{Head: r.spec.head, Dir: r.spec.dir, Branch: r.spec.branch})
	if err != nil {
		return nil
	}
	id, cmd := m.sendOn(m.conn, proto.Act{RecID: proto.ReviewDismissPrefix + r.spec.pane, Text: string(raw)})
	if r.pending == nil {
		r.pending = map[string]string{}
	}
	r.pending[id] = proto.ReviewDismissPrefix
	return cmd
}

// reviewAnswer is the service's answer to a review act.
func (m *frameModel) reviewAnswer(prefix string, res proto.Result) tea.Cmd {
	r := m.rev
	why := reviewClip(reviewVisible(res.Err), 200)
	switch prefix {
	case proto.ReviewCommentsPrefix:
		var kept proto.ReviewComments
		if res.Err != "" || json.Unmarshal(res.Body, &kept) != nil {
			r.note = "the kept comments did not read: " + cmp.Or(why, "the answer does not read")
			return nil
		}
		for _, c := range kept.Unsent {
			key := storedKey(c)
			if _, here := r.comments[key]; !here && c.Head == r.diff.head {
				r.comments[key] = reviewComment{path: c.File, old: c.Old, line: c.Line, end: c.End, removed: c.Side == "old", src: c.Code, text: c.Text}
			}
		}
		r.sent, r.to, r.older = kept.Sent, kept.For, nil
		var moves []tea.Cmd
		for _, c := range kept.Older {
			key, rc, found := r.anchor(c)
			if _, here := r.comments[key]; !found || here {
				r.older = append(r.older, c)
				continue
			}
			r.comments[key] = rc
			moves = append(moves, m.reviewKeep(key, rc, &c))
		}
		return tea.Batch(moves...)
	case proto.ReviewCommentPrefix:
		if res.Err != "" {
			r.note = "the comment is here only: " + why
		}
	case proto.ReviewDismissPrefix:
		r.note = "dismissed · the push still waits for an ok"
		if res.Err != "" {
			r.note = "not dismissed: " + why
		}
	case proto.ReviewDiscardPrefix:
		if res.Err != "" {
			r.note = "the comments stay: " + why
			return nil
		}
		clear(r.comments)
		clear(r.unsaved)
		r.older = nil
		return m.reviewSendAct(proto.ReviewOKPrefix, proto.ReviewAct{})
	case proto.ReviewOKPrefix:
		switch {
		case res.Err != "":
			r.note = "not ok to push: " + why
		case res.Note != "":
			r.note = reviewClip(reviewVisible(res.Note), 200)
		default:
			r.note = "ok to push " + reviewShort(r.diff.head)
			if r.to != nil {
				r.note += " to " + reviewVisible(r.to.Branch) + " on " + reviewVisible(r.to.Remote)
			}
			if n := r.diff.dirty; n > 0 {
				stay := " stay out of it"
				if n == 1 {
					stay = " stays out of it"
				}
				r.note += " · " + plural(n, "file") + " not committed" + stay
			}
		}
	}
	return nil
}

// anchor finds the line of c, kept unsent at an older head, in this
// head's diff: the line of its file and side with its text, or the lines
// of its range, the nearest to its old number.
func (r *reviewPane) anchor(c review.Comment) (string, reviewComment, bool) {
	for _, f := range r.diff.files {
		if f.path != c.File || !f.loaded {
			continue
		}
		best, gap := -1, 0
		code := []string{c.Code}
		if c.End > c.Line {
			code = strings.Split(c.Code, "\n")
		}
		for i, l := range f.lines {
			if !l.commentable() || (l.kind == '-') != (c.Side == "old") || !runsAt(f.lines[i:], code) {
				continue
			}
			if d := abs(l.number() - c.Line); best < 0 || d < gap {
				best, gap = i, d
			}
		}
		if best < 0 {
			break
		}
		l := f.lines[best]
		rc := reviewComment{path: f.path, old: f.old, line: l.number(), removed: l.kind == '-', src: c.Code, text: c.Text}
		if len(code) > 1 {
			rc.end = rc.line + len(code) - 1
		}
		return commentKey(f.path, l), rc, true
	}
	return "", reviewComment{}, false
}

// runsAt: code is the text of lines from the first on, on its side, with
// no line number left out.
func runsAt(lines []reviewLine, code []string) bool {
	first := lines[0]
	n := 0
	for _, l := range lines {
		if !l.commentable() || (l.kind == '-') != (first.kind == '-') {
			continue
		}
		if l.text != code[n] || l.number() != first.number()+n {
			return false
		}
		if n++; n == len(code) {
			return true
		}
	}
	return false
}

// storedKey is the commentKey of a kept comment.
func storedKey(c review.Comment) string {
	if c.Side == "old" {
		return commentKey(c.File, reviewLine{kind: '-', old: c.Line})
	}
	return commentKey(c.File, reviewLine{kind: '+', new: c.Line})
}

// kept is c as the service keeps it.
func (c reviewComment) kept() *review.Comment {
	side := "new"
	if c.removed {
		side = "old"
	}
	return &review.Comment{File: c.path, Old: c.old, Line: c.line, End: c.end, Side: side, Code: c.src, Text: c.text}
}

func reviewShort(sha string) string { return sha[:min(7, len(sha))] }

func lastOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

// reviewTick is one quarter-second of the pane: it counts the wait for the
// list's restore or the service's answer.
func (m frameModel) reviewTick() tea.Cmd {
	r := m.rev
	if r == nil || !r.done {
		return nil
	}
	if r.ticks++; r.ticks > r.wait {
		r.done, r.sentID = false, ""
		if r.n > 0 && r.wait == reviewSendWait {
			r.note = "the service did not answer: the review may not be sent. " + m.rkeys().esc + " leaves, " + m.rkeys().enter + " sends again"
			return nil
		}
		r.note = "the list did not answer. " + m.rkeys().esc + " tries again"
	}
	return nil
}

func (r *reviewPane) file() *reviewFile {
	if r.diff == nil || r.at < 0 || r.at >= len(r.diff.files) {
		return nil
	}
	return &r.diff.files[r.at]
}

// firstLine is the first line of source of the file shown: the cursor
// starts there.
func (r *reviewPane) firstLine() int {
	if f := r.file(); f != nil {
		if i := slices.IndexFunc(f.lines, reviewLine.commentable); i >= 0 {
			return i
		}
	}
	return 0
}

// commentKey names a line of a file: its number after the change, or
// "-" and its number before for a line the diff takes away.
func commentKey(path string, l reviewLine) string {
	if l.kind == '-' {
		return path + "\x00-" + strconv.Itoa(l.old)
	}
	return path + "\x00+" + strconv.Itoa(l.new)
}

// sorted are the comments in the order of the files, then of the lines.
func (r *reviewPane) sorted() []reviewComment {
	var out []reviewComment
	for _, f := range r.diff.files {
		var in []reviewComment
		for _, c := range r.comments {
			if c.path == f.path {
				in = append(in, c)
			}
		}
		slices.SortFunc(in, func(a, b reviewComment) int {
			if a.line != b.line {
				return a.line - b.line
			}
			if a.removed != b.removed {
				if a.removed {
					return -1
				}
				return 1
			}
			return 0
		})
		out = append(out, in...)
	}
	return out
}

func (m frameModel) reviewKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.rev
	if r == nil || r.done {
		return m, nil
	}
	if r.field != nil {
		return m.fieldKey(k)
	}
	if r.confirm != nil {
		return m.confirmKey(k)
	}
	r.note = ""
	if m.leaves(k) {
		if len(r.unsaved) > 0 {
			typed := ""
			r.confirm, r.leaving = &typed, true
			return m, nil
		}
		return m.reviewHand(reviewAct{Act: "leave"})
	}
	if r.spec.held && bkey.Matches(k, m.keys.review.Dismiss) {
		if r.spec.host != "" {
			r.note = "not dismissed: " + hostName(r.spec.host) + " is another machine: this pane reaches only this machine's service"
			return m, nil
		}
		return m, m.reviewDismiss()
	}
	f := r.file()
	if !r.ready || f == nil {
		return m, nil
	}
	mk, bk, rk := m.keys.main, m.keys.board, m.keys.review
	page := max(m.height-5, 1)
	switch {
	case bkey.Matches(k, rk.NextHunk):
		return m, r.hunk(1)
	case bkey.Matches(k, rk.PrevHunk):
		return m, r.hunk(-1)
	case bkey.Matches(k, rk.Viewed):
		f.viewed = !f.viewed
		return m, nil
	case bkey.Matches(k, rk.Side):
		if !r.side && m.width < reviewSideMin {
			r.note = "side by side needs " + strconv.Itoa(reviewSideMin) + " columns"
			return m, nil
		}
		r.side = !r.side
		return m, nil
	case bkey.Matches(k, rk.OK):
		return m.reviewOK()
	case bkey.Matches(k, rk.Files) && r.diff.big:
		r.filesView = true
		return m, nil
	case bkey.Matches(k, mk.Up):
		return m, r.move(-1)
	case bkey.Matches(k, mk.Down):
		return m, r.move(1)
	case bkey.Matches(k, m.keys.desk.PageUp):
		return m, r.move(-page)
	case bkey.Matches(k, m.keys.desk.PageDown):
		return m, r.move(page)
	case bkey.Matches(k, bk.SpaceNext):
		return m, r.step(1, r.spec)
	case bkey.Matches(k, bk.SpacePrev):
		return m, r.step(-1, r.spec)
	case bkey.Matches(k, bk.Copy):
		return m.openField()
	case bkey.Matches(k, m.keys.side.Enter):
		if r.filesView {
			r.filesView = false
			return m, r.open(r.spec)
		}
		return m.reviewSend()
	}
	return m, nil
}

// hunk moves the cursor to the first line of the next hunk (d 1) or of
// the hunk before (d -1) in the file shown.
func (r *reviewPane) hunk(d int) tea.Cmd {
	f := r.file()
	if r.filesView || f == nil {
		return nil
	}
	first := func(at int) int { // the first line of the hunk whose head is at
		for i := at + 1; i < len(f.lines); i++ {
			if f.lines[i].commentable() {
				return i
			}
		}
		return -1
	}
	to := -1
	for i, l := range f.lines {
		if l.kind != '@' {
			continue
		}
		at := first(i)
		switch {
		case at < 0:
		case d > 0 && at > r.cur:
			r.cur = at
			return nil
		case d < 0 && at < r.cur:
			to = at
		}
	}
	if to >= 0 {
		r.cur = to
	}
	return nil
}

// reviewOK is y: the head is ok to push. Comments not sent are discarded
// first, when the owner types yes.
func (m frameModel) reviewOK() (tea.Model, tea.Cmd) {
	r, k := m.rev, m.rkeys()
	switch {
	case r.spec.host != "":
		r.note = "not ok: " + hostName(r.spec.host) + " is another machine: this pane reaches only this machine's service. " + k.esc + " leaves"
		return m, nil
	case m.conn == nil:
		r.note = "not ok: no service · " + k.esc + " leaves"
		return m, nil
	case r.diff.head == "":
		r.note = "not ok: " + reviewVisible(r.spec.name) + " has no commit to push"
		return m, nil
	case r.to != nil && r.to.Fetch:
		r.note = "fetch first, then review"
		return m, nil
	case len(r.comments)+len(r.older) > 0:
		typed := ""
		r.confirm = &typed
		return m, nil
	}
	return m, m.reviewSendAct(proto.ReviewOKPrefix, proto.ReviewAct{})
}

// confirmKey takes the keys while the owner types yes: yes discards the
// comments, then approves; anything else keeps them.
func (m frameModel) confirmKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.rev
	switch {
	case m.leaves(k):
		r.confirm, r.leaving = nil, false
		return m, nil
	case bkey.Matches(k, m.keys.side.Erase):
		if rs := []rune(*r.confirm); len(rs) > 0 {
			*r.confirm = string(rs[:len(rs)-1])
		}
		return m, nil
	case bkey.Matches(k, m.keys.side.Enter):
		typed, leaving := strings.TrimSpace(*r.confirm), r.leaving
		r.confirm, r.leaving = nil, false
		switch {
		case leaving && typed == "yes":
			return m.reviewHand(reviewAct{Act: "leave"})
		case leaving:
			r.note = "the review stays open with its comments"
			return m, nil
		case typed != "yes":
			r.note = "the comments stay · nothing is ok to push"
			return m, nil
		}
		return m, m.reviewSendAct(proto.ReviewDiscardPrefix, proto.ReviewAct{Typed: typed})
	}
	if k.Text != "" && len([]rune(*r.confirm)) < 10 {
		*r.confirm += reviewVisible(k.Text)
	}
	return m, nil
}

// move moves the cursor, or the choice in the file list.
func (r *reviewPane) move(d int) tea.Cmd {
	if r.filesView {
		r.at = min(max(r.at+d, 0), len(r.diff.files)-1)
		return nil
	}
	if f := r.file(); f != nil {
		r.cur = min(max(r.cur+d, 0), max(len(f.lines)-1, 0))
	}
	return nil
}

// step goes to the next or the previous file. A file of a large diff reads
// when it opens.
func (r *reviewPane) step(d int, spec reviewSpec) tea.Cmd {
	if r.filesView {
		return r.move(d)
	}
	at := r.at + d
	if at < 0 || at >= len(r.diff.files) {
		return nil
	}
	r.at = at
	return r.open(spec)
}

// open shows the chosen file, reading it first where the diff is large.
func (r *reviewPane) open(spec reviewSpec) tea.Cmd {
	f := r.file()
	r.cur = 0
	if f == nil {
		return nil
	}
	if f.loaded {
		r.cur = r.firstLine()
		return nil
	}
	at, mb, file := r.at, r.diff.mergeBase, *f
	return func() tea.Msg { return loadReviewFile(spec, mb, at, file) }
}

// openField opens the one-line field on the line of the cursor.
func (m frameModel) openField() (tea.Model, tea.Cmd) {
	r, k := m.rev, m.rkeys()
	f := r.file()
	if r.filesView || f == nil || r.cur >= len(f.lines) || !f.lines[r.cur].commentable() {
		r.note = k.add + " comments a line of code: " + k.move + " choose one"
		return m, nil
	}
	empty := ""
	r.field = &empty
	return m, m.reviewMode("COMMENT")
}

func (m frameModel) fieldKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.rev
	f := r.file()
	switch {
	case m.leaves(k):
		r.field = nil
		return m, m.reviewMode("REVIEW")
	case bkey.Matches(k, m.keys.side.Erase):
		if rs := []rune(*r.field); len(rs) > 0 {
			*r.field = string(rs[:len(rs)-1])
		}
		return m, nil
	case bkey.Matches(k, m.keys.side.Enter):
		text := strings.TrimSpace(*r.field)
		r.field = nil
		var keep tea.Cmd
		if f != nil && r.cur < len(f.lines) {
			l := f.lines[r.cur]
			key := commentKey(f.path, l)
			c := reviewComment{path: f.path, old: f.old, line: l.number(), removed: l.kind == '-', src: l.text, text: text}
			if was, ok := r.comments[key]; ok && was.end != 0 { // a range from the phone keeps its lines
				c.end, c.src = was.end, was.src
			}
			if text == "" {
				delete(r.comments, key) // an empty comment takes the line's comment away
				delete(r.unsaved, key)
			} else {
				r.comments[key] = c
			}
			keep = m.reviewKeep(key, c, nil)
		}
		return m, tea.Batch(m.reviewMode("REVIEW"), keep)
	}
	if k.Text != "" && len([]rune(*r.field)) < reviewField {
		*r.field += reviewVisible(k.Text)
	}
	return m, nil
}

// reviewSend sends the one message itself: the paste: act on the pane's
// conn to the service, to the pane the review opened on. The text goes to
// the service and nowhere else: no tmux option, no log.
func (m frameModel) reviewSend() (tea.Model, tea.Cmd) {
	r, k := m.rev, m.rkeys()
	switch {
	case r.diff == nil || len(r.comments) == 0:
		r.note = "no comments yet · " + k.add + " comments a line"
		return m, nil
	case r.spec.host != "":
		r.note = "not sent: " + hostName(r.spec.host) + " is another machine: this pane reaches only this machine's service. " + k.esc + " leaves"
		return m, nil
	case m.conn == nil:
		r.note = "not sent: no service · " + k.esc + " leaves, " + k.enter + " tries again"
		return m, nil
	}
	cs := r.sorted()
	text := reviewText(r.spec.name, r.diff.against, cs)
	if len(text) > reviewSendMax {
		r.note = "the review is " + strconv.Itoa(len(text)) + " bytes: the most is " + strconv.Itoa(reviewSendMax) + " · " + k.add + " then " + k.enter + " with nothing typed takes a line's comment away"
		return m, nil
	}
	id, cmd := m.sendOn(m.conn, proto.Act{RecID: proto.PastePrefix + r.spec.pane, Text: text, Confirm: "y"})
	r.sentID, r.n, r.done, r.ticks, r.wait = id, len(cs), true, 0, reviewSendWait
	return m, cmd
}

// reviewHand writes the word to the window option the list looks at:
// leave, or sent and a count. Never review text. The list clears it as soon
// as it reads it.
func (m frameModel) reviewHand(a reviewAct) (tea.Model, tea.Cmd) {
	r, k := m.rev, m.rkeys()
	run, pane := m.tmuxRun(), m.opt.Pane
	raw, err := json.Marshal(a)
	if run == nil || err != nil {
		r.note = "the list was not told: no tmux here. " + k.esc + " tries again"
		return m, nil
	}
	r.done, r.ticks, r.wait = true, 0, reviewWait
	return m, func() tea.Msg {
		if _, err := run("set-option", "-w", "-t", pane, sample.ReviewOption, string(raw)); err != nil {
			return reviewHandFailed{}
		}
		return nil
	}
}

// brow is a row of the file view: a line of the diff, the comment under
// it, or the open field.
type brow struct {
	line, right int
	kind        byte // 'l', 'c' or 'f'
}

func (m frameModel) reviewView() tea.View {
	w, h := max(m.width, 20), max(m.height, 6)
	rows := m.reviewRows(w, h)
	for i := range rows {
		rows[i] = fit(rows[i], w)
	}
	v := tea.NewView(strings.Join(rows, "\n"))
	v.AltScreen = true
	return v
}

func (m frameModel) reviewHead(w int, left string) string {
	return spread(" "+left, m.st.muted.Render(m.rkeys().esc+" chat")+" ", w)
}

func (m frameModel) reviewRows(w, h int) []string {
	r := m.rev
	name := reviewVisible(r.spec.name)
	var rows []string
	switch {
	case !r.ready:
		rows = []string{m.reviewHead(w, m.st.text.Render(name)+m.st.muted.Render(" · review")), "", " " + m.st.muted.Render("reading the diff…")}
	case r.diff == nil:
		rows = []string{
			m.reviewHead(w, m.st.text.Render(name)+m.st.muted.Render(" · review")), "",
			" " + m.st.text.Render(reviewVisible(r.why)),
			" " + m.st.muted.Render(m.rkeys().esc+" goes back to the chat"),
		}
	default:
		return m.reviewDiffRows(w, h, name)
	}
	return rows
}

func (m frameModel) reviewDiffRows(w, h int, name string) []string {
	r, d := m.rev, m.rev.diff
	add, del := d.totals()
	left := m.st.text.Render(name) + m.st.muted.Render(" · diff against ") + m.st.text.Render(reviewVisible(d.against)) +
		m.st.muted.Render(" · "+plural(len(d.files), "file")+" ") + m.litCounts(lipgloss.NewStyle(), add, del)
	rows := []string{m.reviewHead(w, left)}
	f := r.file()
	for _, n := range m.reviewNotes() {
		for _, line := range wrapPlain(n, max(w-1, 4)) {
			rows = append(rows, " "+m.st.warn.Render(line))
		}
	}
	rows = append(rows, m.reviewSentRows(w)...)
	if r.filesView {
		rows = append(rows, " "+m.st.muted.Render("these files open one at a time: they are large"))
	} else if f != nil {
		pos := m.st.muted.Render(fmt.Sprintf("  %d/%d", r.at+1, len(d.files)))
		fresh := ""
		if f.untrack {
			fresh = m.st.muted.Render(" new")
		}
		if f.viewed {
			fresh += m.st.muted.Render(" ✓ viewed")
		}
		rows = append(rows, " "+m.st.text.Bold(true).Render(reviewVisible(f.name()))+fresh+"  "+m.litCounts(lipgloss.NewStyle(), f.add, f.del)+pos)
	}
	room := max(h-len(rows)-1, 1)
	var body []string
	switch {
	case r.filesView:
		body = m.reviewFileList(w, room)
	case f != nil && !f.loaded:
		body = []string{" " + m.st.muted.Render("reading this file…")}
	case f != nil:
		body = m.reviewLines(f, w, room)
	}
	rows = append(rows, body...)
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	return append(rows[:h-1], m.reviewFoot(w))
}

// reviewSentMax is the most rows the earlier sends take under the head.
const reviewSentMax = 6

// reviewSentRows are the comments not sent at earlier heads whose lines
// this head does not have, then those sent, newest send first, each under
// the head it was made or sent at.
func (m frameModel) reviewSentRows(w int) []string {
	var rows []string
	comment := func(c review.Comment) string {
		where := reviewComment{path: c.File, old: c.Old, line: c.Line, end: c.End, removed: c.Side == "old"}.where()
		return m.st.faint.Render(fit("   "+reviewVisible(where)+" · "+reviewClip(reviewVisible(c.Text), 200), w))
	}
	for i, c := range m.rev.older {
		if len(rows) >= reviewSentMax {
			break
		}
		if i == 0 || m.rev.older[i-1].Head != c.Head {
			n := 0
			for _, o := range m.rev.older {
				if o.Head == c.Head {
					n++
				}
			}
			rows = append(rows, " "+m.st.warn.Render("unsent at "+reviewVisible(reviewShort(c.Head))+" · "+plural(n, "comment")))
		}
		if len(rows) < reviewSentMax {
			rows = append(rows, comment(c))
		}
	}
	for i := len(m.rev.sent) - 1; i >= 0 && len(rows) < reviewSentMax; i-- {
		e := m.rev.sent[i]
		rows = append(rows, " "+m.st.muted.Render("sent at "+reviewVisible(reviewShort(e.Head))+" · "+plural(len(e.Comments), "comment")))
		for _, c := range e.Comments {
			if len(rows) >= reviewSentMax {
				break
			}
			rows = append(rows, comment(c))
		}
	}
	return rows
}

// reviewNotes are the lines under the head: the base that is gone, and a
// file that is cut.
func (m frameModel) reviewNotes() []string {
	r := m.rev
	var out []string
	if r.diff.note != "" {
		out = append(out, reviewVisible(r.diff.note))
	}
	if f := r.file(); f != nil && f.cut && !r.filesView && f.loaded && len(f.lines) > 1 {
		out = append(out, "showing the first "+strconv.Itoa(reviewMaxLines)+" lines of "+reviewClip(reviewVisible(f.name()), 60))
	}
	return out
}

// litCounts are +add −del, in the ember sign and the ash sign, on base.
func (m frameModel) litCounts(base lipgloss.Style, add, del int) string {
	lit := m.st.lit
	return base.Foreground(lit.Sign).Render("+"+strconv.Itoa(add)) + base.Foreground(lit.AshSign).Render(" −"+strconv.Itoa(del))
}

// litBar is a file's change in reviewBarCells cells: added in the ember
// sign, removed in ash, as many cells as lines up to all of them.
func (m frameModel) litBar(base lipgloss.Style, add, del int) string {
	total := add + del
	filled := min(total, reviewBarCells)
	a := 0
	if total > 0 {
		a = (filled*add*2 + total) / (total * 2) // rounded
	}
	cell := func(c color.Color, n int) string { return base.Foreground(c).Render(strings.Repeat("■", n)) }
	return cell(m.st.lit.Sign, a) + cell(m.st.lit.AshSign, filled-a) + cell(m.st.theme.Hair, reviewBarCells-filled)
}

// fileMark is ✎ for a file with a comment, ✓ for one viewed, else ○.
func (r *reviewPane) fileMark(f reviewFile) string {
	for _, c := range r.comments {
		if c.path == f.path {
			return "✎"
		}
	}
	if f.viewed {
		return "✓"
	}
	return "○"
}

func (m frameModel) reviewFileList(w, room int) []string {
	r := m.rev
	top := min(max(r.at-room/2, 0), max(len(r.diff.files)-room, 0))
	var out []string
	for i := top; i < len(r.diff.files) && len(out) < room; i++ {
		f := r.diff.files[i]
		pointer, base := " ", lipgloss.NewStyle()
		if i == r.at {
			pointer, base = "▸", m.st.selected
		}
		counts, bar := m.litCounts(base, f.add, f.del), m.litBar(base, f.add, f.del)
		if f.binary {
			counts, bar = base.Foreground(m.st.theme.Muted).Render("binary"), base.Render(strings.Repeat(" ", reviewBarCells))
		}
		if f.untrack {
			counts = base.Foreground(m.st.theme.Muted).Render("new ") + counts
		}
		right := counts + base.Render("  ") + bar
		left := " " + pointer + " " + r.fileMark(f) + " "
		path := ansi.Truncate(reviewVisible(f.name()), max(w-lipgloss.Width(left)-lipgloss.Width(right)-2, 4), "…")
		gap := max(w-lipgloss.Width(left)-lipgloss.Width(path)-lipgloss.Width(right)-1, 1)
		end := strings.Repeat(" ", max(w-lipgloss.Width(left)-lipgloss.Width(path)-gap-lipgloss.Width(right), 0))
		out = append(out, base.Foreground(m.st.theme.Text).Render(left+path+strings.Repeat(" ", gap))+right+base.Render(end))
	}
	if len(r.diff.commits) > 0 && len(out)+1 < room {
		out = append(out, "")
		for _, c := range r.diff.commits {
			if len(out) >= room {
				break
			}
			out = append(out, "   "+m.st.faint.Render(reviewVisible(c.Hash))+" "+m.st.text.Render(reviewVisible(c.Subject)))
		}
	}
	return out
}

// reviewLines draws the lines of f around the cursor, with the comments
// under their lines and the field under the cursor: old and new side by
// side when that is on and the pane is wide enough.
func (m frameModel) reviewLines(f *reviewFile, w, room int) []string {
	r := m.rev
	side := r.side && w >= reviewSideMin
	rows, curRow := r.rowsOf(f, side)
	lex := lexers.Match(f.path)
	top := min(max(curRow-room/2, 0), max(len(rows)-room, 0))
	var out []string
	for _, b := range rows[top:min(top+room, len(rows))] {
		switch b.kind {
		case 'c':
			c := r.comments[commentKey(f.path, f.lines[b.line])]
			out = append(out, m.st.accent.Render(fit(strings.Repeat(" ", reviewGutterW-4)+"✎ "+reviewClip(reviewVisible(c.text), max(w-reviewGutterW, 4)), w)))
		case 'f':
			k := m.rkeys()
			text := reviewVisible(*r.field)
			if text != "" {
				text += "  "
			}
			out = append(out, m.st.text.Render(strings.Repeat(" ", reviewGutterW-4)+"›  "+text)+m.st.muted.Render(k.enter+" add · "+k.esc+" cancel"))
		case 'l':
			l := f.lines[max(b.line, b.right)]
			if side && b.line == b.right && l.commentable() || !side || !l.commentable() && b.line == b.right {
				if !side || !l.commentable() {
					out = append(out, m.reviewLine(f, max(b.line, b.right), w, lex))
					continue
				}
			}
			hw := (w - 1) / 2
			out = append(out, m.reviewHalf(f, b.line, true, hw, lex)+" "+m.reviewHalf(f, b.right, false, w-hw-1, lex))
		}
	}
	return out
}

// rowsOf are the rows of f's view and the row of the cursor. Unified, a
// row is one line; side by side, a row is a line before (line) and a line
// after (right), -1 for none.
func (r *reviewPane) rowsOf(f *reviewFile, side bool) (rows []brow, cur int) {
	for _, p := range linePairs(f.lines, side) {
		rows = append(rows, p)
		at := []int{p.line}
		if p.right != p.line {
			at = append(at, p.right)
		}
		if slices.Contains(at, r.cur) {
			cur = len(rows) - 1
		}
		for _, i := range at {
			if i < 0 {
				continue
			}
			if _, ok := r.comments[commentKey(f.path, f.lines[i])]; ok && f.lines[i].commentable() {
				rows = append(rows, brow{line: i, kind: 'c'})
			}
		}
		if r.field != nil && slices.Contains(at, r.cur) {
			rows = append(rows, brow{line: r.cur, kind: 'f'})
			cur = len(rows) - 1
		}
	}
	return rows, cur
}

// linePairs are the rows of lines. Side by side, each run of removed lines
// pairs in order with the run of added lines after it.
func linePairs(lines []reviewLine, side bool) []brow {
	var out []brow
	for i := 0; i < len(lines); {
		if !side || !lines[i].commentable() || lines[i].kind == ' ' {
			out = append(out, brow{line: i, right: i, kind: 'l'})
			i++
			continue
		}
		j := i
		for j < len(lines) && lines[j].kind == '-' {
			j++
		}
		k := j
		for k < len(lines) && lines[k].kind == '+' {
			k++
		}
		for n := range max(j-i, k-j) {
			b := brow{line: -1, right: -1, kind: 'l'}
			if i+n < j {
				b.line = i + n
			}
			if j+n < k {
				b.right = j + n
			}
			out = append(out, b)
		}
		i = k
	}
	return out
}

// reviewLine draws line i of f across the pane: a hunk head, a note, or a
// line of source with its two numbers.
func (m frameModel) reviewLine(f *reviewFile, i, w int, lex chroma.Lexer) string {
	l, cursor := f.lines[i], i == m.rev.cur
	if l.kind == '@' || l.kind == 'm' {
		style := m.st.muted
		if l.kind == '@' {
			style = lipgloss.NewStyle().Foreground(m.st.lit.Hunk).Background(m.st.lit.HunkRow)
		}
		text := strings.Repeat(" ", reviewGutterW-2) + l.text
		if cursor {
			text = " ▸" + text[2:]
		}
		return style.Render(fit(text, w))
	}
	return m.litSource(f, i, reviewNum(l.old)+" "+reviewNum(l.new), w, lex)
}

// reviewHalf draws line i of f in one half of side by side: old is the
// left half, with the numbers before the change. i < 0 is an empty half.
func (m frameModel) reviewHalf(f *reviewFile, i int, old bool, w int, lex chroma.Lexer) string {
	if i < 0 {
		return strings.Repeat(" ", w)
	}
	num := f.lines[i].new
	if old {
		num = f.lines[i].old
	}
	return m.litSource(f, i, reviewNum(num), w, lex)
}

// reviewNum is a line number in four cells; blank on the side the line is
// absent from.
func reviewNum(n int) string {
	if n == 0 {
		return "    "
	}
	return fmt.Sprintf("%4d", n)
}

// litSource draws line i of f in w cells: the gutter with the cursor, the
// comment mark and nums, then the sign and the code, lit.
func (m frameModel) litSource(f *reviewFile, i int, nums string, w int, lex chroma.Lexer) string {
	r, l, lit := m.rev, f.lines[i], m.st.lit
	mark, note := " ", " "
	if i == r.cur {
		mark = "▸"
	}
	if r.comments[commentKey(f.path, l)].text != "" {
		note = "✎"
	}
	gutter := mark + note + " " + nums + " "
	sign := map[byte]string{'+': "+", '-': "−", ' ': " "}[l.kind]
	if i == r.cur {
		return m.st.selected.Render(fit(gutter+sign+" "+l.text, w))
	}
	text := lipgloss.NewStyle().Foreground(m.st.theme.Text)
	gut, row, signs, word := m.st.faint, text, text, text
	tones := make([]color.Color, len(l.text))
	switch l.kind {
	case '+':
		gut = lipgloss.NewStyle().Foreground(lit.Num).Background(lit.Gutter)
		row = text.Background(lit.Row)
		signs = row.Foreground(lit.Sign)
		word = lipgloss.NewStyle().Bold(true).Foreground(lit.Word).Background(lit.Wash)
		tones = m.reviewTones(lex, l.text)
	case '-':
		gut = lipgloss.NewStyle().Foreground(lit.AshNum).Background(lit.AshGutter)
		row = lipgloss.NewStyle().Foreground(lit.AshText).Background(lit.AshRow)
		signs = row.Foreground(lit.AshSign)
		word = lipgloss.NewStyle().Strikethrough(true).Foreground(lit.AshWord).Background(lit.AshWash)
	default:
		tones = m.reviewTones(lex, l.text)
	}
	room := max(w-lipgloss.Width(gutter), 0)
	code := ansi.Truncate(signs.Render(sign+" ")+litRuns(l.text, tones, l.marks, row, word), room, "…")
	return gut.Render(gutter) + code + row.Render(strings.Repeat(" ", max(room-lipgloss.Width(code), 0)))
}

// reviewTones is the syntax colour of each byte of text, nil for the
// text's own colour. The lexer only measures text: what is drawn is text.
func (m frameModel) reviewTones(lex chroma.Lexer, text string) []color.Color {
	tones := make([]color.Color, len(text))
	if lex == nil {
		return tones
	}
	it, err := lex.Tokenise(nil, text)
	if err != nil {
		return tones
	}
	at := 0
	for tok := it(); tok != chroma.EOF && at < len(text); tok = it() {
		v := tok.Value[:min(len(tok.Value), len(text)-at)]
		if text[at:at+len(v)] != v {
			break
		}
		for n := range len(v) {
			tones[at+n] = m.st.tone(tok.Type)
		}
		at += len(v)
	}
	return tones
}

// litRuns draws text in runs: a changed word in word, else its syntax tone
// on row.
func litRuns(text string, tones []color.Color, marks []review.Span, row, word lipgloss.Style) string {
	marked := func(i int) bool {
		return slices.ContainsFunc(marks, func(s review.Span) bool { return s.From <= i && i < s.To })
	}
	same := func(a, b int) bool { return marked(a) == marked(b) && (marked(a) || tones[a] == tones[b]) }
	var b strings.Builder
	for start, i := 0, 1; start < len(text); i++ {
		if i < len(text) && same(start, i) {
			continue
		}
		style := row
		switch {
		case marked(start):
			style = word
		case tones[start] != nil:
			style = row.Foreground(tones[start])
		}
		b.WriteString(style.Render(text[start:i]))
		start = i
	}
	return b.String()
}

func (m frameModel) reviewFoot(w int) string {
	r, k := m.rev, m.rkeys()
	next, prev := m.keys.board.SpaceNext.Help().Key, m.keys.board.SpacePrev.Help().Key
	switch {
	case r.note != "":
		return " " + m.st.warn.Render(r.note)
	case r.done:
		return " " + m.st.muted.Render("handing the review to the list…")
	case r.confirm != nil && r.leaving:
		were := " that were not saved"
		if len(r.unsaved) == 1 {
			were = " that was not saved"
		}
		return " " + m.st.warn.Render("leave "+plural(len(r.unsaved), "comment")+were+"? type yes") + m.st.text.Render(" › "+*r.confirm)
	case r.confirm != nil:
		return " " + m.st.warn.Render("discard "+plural(len(r.comments)+len(r.older), "comment")+" and push? type yes") + m.st.text.Render(" › "+*r.confirm)
	case r.field != nil:
		return " " + m.st.muted.Render("a comment for this line · "+k.enter+" with nothing typed takes the line's comment away")
	case r.filesView:
		return " " + m.st.muted.Render(k.enter+" opens a file · "+k.move+" choose")
	}
	list := ""
	if r.diff != nil && r.diff.big {
		list = " · " + m.keys.review.Files.Help().Key + " file list"
	}
	if r.spec.held {
		list += " · " + m.keys.review.Dismiss.Help().Key + " dismiss"
	}
	if len(r.comments) == 0 {
		return " " + m.st.muted.Render(k.add+" comments a line · "+next+" "+prev+" files"+list+" · "+k.move+" lines")
	}
	return " " + m.st.muted.Render(plural(len(r.comments), "comment")+" · "+k.enter+" sends them to "+reviewClip(reviewVisible(r.spec.name), 40)+" · "+k.add+" comment · "+next+" "+prev+" files"+list)
}
