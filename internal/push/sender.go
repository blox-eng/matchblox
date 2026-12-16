package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
)

// The rates, from design 0010 §3.6.
const (
	buzzEvery     = 30 * time.Second
	breakThrough  = 60 * time.Second // a wait breaks through the Usage face
	progressEvery = 3 * time.Minute
	usageEvery    = 5 * time.Minute
	usageStep     = 2 // whole percent
	// restartAfter is when an activity is started again: 30 minutes before
	// the 8 hours iOS keeps one.
	restartAfter = 8*time.Hour - 30*time.Minute
	// menuDraw is how long a buzz waits for the menu its permission hook
	// fired before: a hook comes first, and an unread menu has no answer.
	menuDraw = 5 * time.Second
	// retryAfter is how long a start that failed for another reason than a
	// dead token, or a channel update that failed, waits before the same is
	// tried again.
	retryAfter = time.Minute
)

// RenewStatus is the status when the phone's push-to-start token is dead.
const RenewStatus = "island: open matchblox on the phone to renew"

// Phones are the registrations the host keeps.
type Phones interface {
	List() []Registration
}

// Sender watches the service's docs and sends the buzz and the island's
// updates through the relay, at the rates of design 0010. Each event is sent
// once with a timeout and dropped when it fails; nothing is queued.
type Sender struct {
	// HostLabel is the host's short name the buzz line starts with.
	HostLabel string
	// Timeout is how long one send may take; zero is DefaultTimeout.
	Timeout time.Duration
	// Answers mints the answer to the menu that session waits at, for the
	// paired device only; ok is false when it offers none. Nil: no buzz
	// carries an answer.
	Answers func(sessionID, device string) (Answer, bool)
	// HostAnswers mints, on this machine, the answer to the menu a session
	// of host waits at, as Answers does for its own. Nil: no buzz of
	// another machine carries an answer.
	HostAnswers func(host, sessionID, device string) (Answer, bool)
	// Machines are the other machines the desk reaches now, with their
	// last states, in hosts-file order: the island leads with the desk's
	// list over all of them. Nil: this machine's list alone.
	Machines func() []desklist.HostState

	relay  Relay
	phones Phones
	n      *Numbers
	dir    string // where starts.v2.json keeps the good starts across restarts
	hostFP string
	tagKey []byte // keys MachineTag, kept in dir
	now    func() time.Time

	in chan state.Doc
	// hostIn holds each host's newest doc, and hostKick wakes the worker
	// for them.
	hostMu   sync.Mutex
	hostIn   map[string]hostDoc
	host8s   map[string]string // each host's trusted Host8 by name, as OnHost last had it
	hostKick chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	once     sync.Once
	done     chan struct{}

	mu     sync.Mutex
	status string // push: <why>, or ""
	renew  bool
	starts error // why starts.v2.json did not read or write, or nil

	// Only the worker touches what follows.
	pace        buzzPace             // this machine's buzzes
	hostPace    map[string]*buzzPace // each host's, by name
	reviewHeads map[reviewOf]string  // the head each review buzzed at
	memkillKeys map[string]string    // the alert key each memory recovery buzzed at, by conversation
	last        *ContentState        // the last state sent to the island
	pctAt       time.Time
	usageAt     time.Time
	started     map[string]time.Time // push-to-start token -> last good start, kept in starts.v2.json
	tried       map[string]time.Time // push-to-start token -> last failed start
	dead        map[string]bool      // push-to-start tokens the relay answered 410
	follows     map[string]string    // device -> its push-to-start token at the last doc, "" for none
	failed      *ContentState        // the state whose channel update failed last, until one goes
	failAt      time.Time
}

// NewSender starts the sender's one worker; Close stops it. dir is the state
// dir: starts.v2.json there keeps when each island started, so a restart of
// the service does not start a second one.
func NewSender(r Relay, p Phones, n *Numbers, dir, hostFP string, now func() time.Time) *Sender {
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec // Close calls cancel
	started, err := loadStarts(dir)
	s := &Sender{relay: r, phones: p, n: n, dir: dir, hostFP: hostFP, tagKey: loadTagKey(dir), now: now,
		in: make(chan state.Doc, 1), hostIn: map[string]hostDoc{}, host8s: map[string]string{}, hostKick: make(chan struct{}, 1), hostPace: map[string]*buzzPace{}, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		started: started, starts: err, tried: map[string]time.Time{}, dead: map[string]bool{}, follows: map[string]string{}}
	go s.run()
	return s
}

// startsFile is the good starts by push-to-start token, as the SHA-256 of the
// token in hex: the file needs no token to say a start happened.
type startsFile struct {
	statefile.Head
	Starts map[string]time.Time `json:"starts"`
}

// startsStore is starts.v2.json. An older build keeps its own starts.json,
// a bare map, which format 1 wraps.
func startsStore(dir string) statefile.File {
	return statefile.File{Dir: dir, Name: "starts.v2.json", Old: "starts.json", Format: 2,
		Steps: map[int]func([]byte) ([]byte, error){
			1: func(b []byte) ([]byte, error) {
				return json.Marshal(struct {
					Starts json.RawMessage `json:"starts"`
				}{b})
			},
		}}
}

func startKey(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// loadStarts reads starts.v2.json, or an older build's starts.json. A file
// that is missing or does not read is no start: at worst an island starts
// once more. The error says why it did not read.
func loadStarts(dir string) (map[string]time.Time, error) {
	var f startsFile
	err := startsStore(dir).Read(&f)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]time.Time{}, nil
	}
	if err != nil || f.Starts == nil {
		return map[string]time.Time{}, err
	}
	return f.Starts, nil
}

// saveStarts writes the starts that still count (within 8 hours); the worker
// calls it.
func (s *Sender) saveStarts(now time.Time) {
	for k, at := range s.started {
		if now.Sub(at) >= 8*time.Hour {
			delete(s.started, k)
		}
	}
	err := startsStore(s.dir).Write(startsFile{Starts: s.started})
	s.mu.Lock()
	s.starts = err
	s.mu.Unlock()
}

// StartsErr is why starts.v2.json did not read or write, or nil.
func (s *Sender) StartsErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.starts
}

// OnDoc hands a doc to the worker and never blocks: the one slot keeps the
// newest doc, so a slow relay drops docs and never stalls the caller.
func (s *Sender) OnDoc(doc state.Doc) {
	for {
		select {
		case s.in <- doc:
			return
		default:
		}
		select {
		case <-s.in: // drop the older doc
		default:
		}
	}
}

// Close stops the worker and abandons a send in flight.
func (s *Sender) Close() {
	s.once.Do(s.cancel)
	<-s.done
}

// Status is "" or the one line the Machine tab shows: a new number that
// could not be written down as `push: numbers: <why>` (nothing that needs
// it is sent), else the last failure as `push: <why>`, cleared by a success
// or once no phone wants a buzz or the island, or else the renewal copy while
// the phone's push-to-start token is dead.
func (s *Sender) Status() string {
	if err := s.n.Err(); err != nil {
		return "push: numbers: " + err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status != "" {
		return s.status
	}
	if s.renew {
		return RenewStatus
	}
	return ""
}

func (s *Sender) run() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case d := <-s.in:
			s.handle(d)
		case <-s.hostKick:
			s.hostMu.Lock()
			docs := s.hostIn
			s.hostIn = map[string]hostDoc{}
			s.hostMu.Unlock()
			for name, d := range docs {
				s.handleHost(name, d.host8, d.doc)
			}
		}
	}
}

// hostDoc is a host's newest doc and its Host8.
type hostDoc struct {
	host8 string
	doc   state.Doc
}

// OnHost hands the worker st, the newest state of host name, whose own
// pushes are tagged host8; it never blocks, and keeps each host's newest.
// The worker buzzes its new waits as OnDoc's, named name.
func (s *Sender) OnHost(name, host8 string, st proto.State) {
	s.hostMu.Lock()
	s.hostIn[name] = hostDoc{host8: host8, doc: st.Doc}
	s.host8s[name] = host8
	s.hostMu.Unlock()
	select {
	case s.hostKick <- struct{}{}:
	default:
	}
}

// Tag is the tag the island and a buzz name host name by (MachineTag):
// its trusted Host8 as OnHost last had it, else its keyed hash.
func (s *Sender) Tag(name string) string {
	s.hostMu.Lock()
	host8 := s.host8s[name]
	s.hostMu.Unlock()
	return MachineTag(name, host8, s.tagKey)
}

// handleHost buzzes the new waits of host name's doc; the worker calls it.
func (s *Sender) handleHost(name, host8 string, doc state.Doc) {
	p := s.hostPace[name]
	if p == nil {
		p = &buzzPace{}
		s.hostPace[name] = p
	}
	o := origin{label: name, host8: host8, name: name, via: Host8(s.hostFP), pace: p}
	if s.HostAnswers != nil {
		o.answer = func(sessionID, device string) (Answer, bool) { return s.HostAnswers(name, sessionID, device) }
	}
	s.buzzFrom(o, doc, s.phones.List(), s.now())
}

// handle applies the rules to one doc; the worker calls it.
func (s *Sender) handle(doc state.Doc) {
	now := s.now()
	regs := s.phones.List()
	if !wants(regs) {
		s.clear() // nothing is sent: an old failure says nothing now
	}
	s.forgetEnded(regs, now)
	s.buzzFrom(origin{label: s.HostLabel, host8: Host8(s.hostFP), pace: &s.pace, answer: s.Answers}, doc, regs, now)
	s.reviewBuzz(doc, regs, now)
	s.memkillBuzz(doc, regs, now)
	s.island(doc, regs, now)
	renew := false
	for _, r := range regs {
		if r.Island != nil && s.dead[r.Island.StartToken] {
			renew = true
		}
	}
	s.mu.Lock()
	s.renew = renew
	s.mu.Unlock()
}

// wants says some phone wants a buzz or the island.
func wants(regs []Registration) bool {
	for _, r := range regs {
		if r.Buzz && r.DeviceToken != "" || r.Island != nil {
			return true
		}
	}
	return false
}

// BuzzSound is the sound of every buzz, in the app's bundle: a short pinch
// hiss and one ember pop (owner, 2026-11-27). A phone without it plays the
// default sound.
const BuzzSound = "pinch-ember.wav"

// freshFinish reports whether it is a turn that a hook saw finish just now. A
// finish guessed from a pane's look comes and goes with sampler noise, and one
// from before the service started is not news: neither buzzes.
func freshFinish(it queue.Item, now time.Time) bool {
	return it.State == queue.StateFinished && !it.Estimated && now.Sub(it.Since) <= 2*buzzEvery
}

// buzzFirst reports whether a goes before b in one buzz: a wait before a
// finished turn, else the newer one.
func buzzFirst(a, b queue.Item) bool {
	if waits(a) != waits(b) {
		return waits(a)
	}
	return a.Since.After(b.Since)
}

// buzzBody is the APNs alert of a buzz. The alert names nothing; the Notification
// Service Extension (mutable-content) opens buzz.sealed with the notify key and
// shows the line. buzz.host, buzz.n and buzz.id are in clear so a tap opens the
// session even when the extension cannot open the sealed part.
//
//	{"aps":{"alert":{"body":"matchblox"},"sound":"pinch-ember.wav","mutable-content":1},
//	 "buzz":{"host":"f10f7812","n":3,"id":"<phone id>","sealed":"<base64 enc‖ciphertext>"}}
type buzzBody struct {
	APS struct {
		Alert struct {
			Body string `json:"body"`
		} `json:"alert"`
		Sound   string `json:"sound"`
		Mutable int    `json:"mutable-content"`
	} `json:"aps"`
	Buzz Buzz `json:"buzz"`
}

// buzzPace is one machine's last buzz: the waits and finishes it saw, by
// session and kind, and when it went.
type buzzPace struct {
	set map[string]bool
	at  time.Time
}

// origin is the machine a buzz is about: this one, or a host the desk
// links, with name its name, which goes only sealed, and via this
// machine's Host8.
type origin struct {
	label, host8, name, via string
	pace                    *buzzPace
	answer                  func(sessionID, device string) (Answer, bool)
}

// buzzFrom sends one buzz when a session of o starts to wait or finishes
// its turn, at most each 30 s per machine; one held back by the 30 s goes
// with the next doc after it. An approval's or a plan's buzz waits up to
// 5 s for its menu to draw, and seals the answer to it for each phone that
// registered Answers. Its collapse id is o's Host8 and the pane's hash, so
// the same wait buzzed by the machine itself shows once.
func (s *Sender) buzzFrom(o origin, doc state.Doc, regs []Registration, now time.Time) {
	set := map[string]bool{}
	var fresh *queue.Item
	parked := heldIDs(doc)
	notifyFinishes := slices.ContainsFunc(regs, func(r Registration) bool {
		return r.Buzz && r.DeviceToken != "" && !slices.Contains(r.Reads, "preview")
	})
	for i, it := range doc.Queue {
		if it.SessionID == "" || parked[it.SessionID] || !waits(it) && (!notifyFinishes || !freshFinish(it, now)) {
			continue
		}
		// By session and kind: a finish that turns into a question buzzes again.
		key := it.SessionID + "|" + strconv.FormatBool(waits(it))
		set[key] = true
		if !o.pace.set[key] && (fresh == nil || buzzFirst(it, *fresh)) {
			fresh = &doc.Queue[i]
		}
	}
	if fresh == nil {
		o.pace.set = set // only ends: nothing to buzz about
		return
	}
	if !o.pace.at.IsZero() && now.Sub(o.pace.at) < buzzEvery {
		return
	}
	num := s.n.Session(fresh.SessionID)
	if num == 0 {
		return // no number kept for it yet: the wait goes with a later doc
	}
	x := sessionOf(doc, fresh.SessionID)
	if x.MenuUnread && now.Sub(fresh.Since) < menuDraw {
		return // the next doc carries the drawn menu's answer
	}
	o.pace.at, o.pace.set = now, set
	line := BuzzLine(o.label, *fresh, doc.Chains)
	answerable := o.answer != nil && waits(*fresh) && !x.MenuUnread &&
		(x.Wait == said.Approval.String() || x.Wait == said.Plan.String())
	b := Buzz{Host: o.host8, N: num, ID: sample.PhoneID(x), Via: o.via}
	for _, r := range regs {
		if !r.Buzz || r.DeviceToken == "" {
			continue
		}
		preview := slices.Contains(r.Reads, "preview")
		if preview && !waits(*fresh) {
			continue // the Live Activity reports completed turns
		}
		var answer *Answer
		var context string
		if answerable && r.Answers {
			if a, ok := o.answer(fresh.SessionID, r.Device); ok {
				context, a.Preview = a.Preview, ""
				answer = &a
			}
		}
		plain := sealedLine(line, o.name, answer)
		if preview {
			plain = previewLine(line, o.name, answer, context, x, *fresh, doc.Chains)
		}
		s.sendBuzz(r, b, collapseID(o.host8, x.Pane), plain)
	}
}

// sendBuzz seals plain to r's notify key and sends it as the buzz b, with
// collapse as its collapse id.
func (s *Sender) sendBuzz(r Registration, b Buzz, collapse string, plain []byte) {
	sealed, err := Seal(r.NotifyKey, plain)
	if err != nil {
		s.fail("notify key")
		return
	}
	var body buzzBody
	body.APS.Alert.Body, body.APS.Sound, body.APS.Mutable = "matchblox", BuzzSound, 1
	b.Sealed = sealed
	body.Buzz = b
	pl, _ := json.Marshal(body)
	_ = s.send(r, Event{Target: r.DeviceToken, Kind: "device", PushType: "alert", Priority: 10, Payload: pl, CollapseID: collapse})
}

// collapseID is the collapse id of a buzz on pane of the machine host8:
// host8 and 16 hex characters of the pane's SHA-256, as a pane id names
// its tmux server, which the relay and Apple must not read. A machine with
// no Host8 the desk trusts gets none: a bare pane would fold two machines'
// waits into one.
func collapseID(host8, pane string) string {
	if host8 == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(pane))
	return host8 + hex.EncodeToString(sum[:8])
}

// ReviewBuzz is the sealed plaintext of a review's buzz: the session by
// number, the change's counts and the gate's labels. No path, line, head
// or repository: the change itself goes only over the phone's connection.
type ReviewBuzz struct {
	Kind    string   `json:"kind"` // "review"
	N       int      `json:"n"`
	Commits int      `json:"commits"`
	Files   int      `json:"files"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Why     []string `json:"why,omitempty"`
	Drops   int      `json:"drops,omitempty"` // of a rewrite: the commits it takes off the remote
}

// reviewOf is a review a buzz went for: its session and its branch.
type reviewOf struct{ session, branch string }

// reviewBuzz buzzes for a new head whose push waits for a review, to each
// phone that reads reviews, at most each buzzEvery with every other buzz:
// heads held back go as the newest when the window opens. A session the
// owner parked does not buzz, and a review that went out unreviewed or
// cannot be read does not either: it waits in NEEDS YOU.
func (s *Sender) reviewBuzz(doc state.Doc, regs []Registration, now time.Time) {
	if s.reviewHeads == nil {
		s.reviewHeads = map[reviewOf]string{}
	}
	live := map[string]bool{}
	for _, x := range doc.Sessions {
		live[x.SessionID] = x.SessionID != ""
	}
	for k := range s.reviewHeads {
		if !live[k.session] {
			delete(s.reviewHeads, k)
		}
	}
	parked := heldIDs(doc)
	var phones []Registration
	for _, reg := range regs {
		if reg.Buzz && reg.DeviceToken != "" && slices.Contains(reg.Reads, "review") {
			phones = append(phones, reg)
		}
	}
	for _, r := range doc.Reviews {
		id := ""
		if i := slices.IndexFunc(doc.Sessions, func(x sample.Session) bool { return x.SessionID != "" && r.Of(x.Pane, x.Name) }); i >= 0 {
			id = doc.Sessions[i].SessionID
		}
		k := reviewOf{id, r.Branch} // two reviews of one session never take turns
		if r.State != "waits" || r.Head == "" || id == "" || parked[id] || s.reviewHeads[k] == r.Head {
			continue
		}
		if len(phones) == 0 {
			s.reviewHeads[k] = r.Head // no phone reads it: nothing to send, now or later
			continue
		}
		if !s.pace.at.IsZero() && now.Sub(s.pace.at) < buzzEvery {
			return // the head the window opens on goes then
		}
		num := s.n.Session(id)
		if num == 0 {
			continue // no number kept for it yet: it goes with a later doc
		}
		s.reviewHeads[k], s.pace.at = r.Head, now
		b := ReviewBuzz{Kind: "review", N: num, Commits: r.Commits, Files: r.Files, Added: r.Added, Removed: r.Removed, Drops: r.Drops}
		for _, w := range r.Why {
			b.Why = append(b.Why, w.Label)
		}
		plain, _ := json.Marshal(b) // strings and numbers only: it cannot fail
		x := sessionOf(doc, id)
		host8 := Host8(s.hostFP)
		for _, reg := range phones {
			s.sendBuzz(reg, Buzz{Host: host8, N: num, ID: sample.PhoneID(x)}, collapseID(host8, x.Pane+"/review"), plain)
		}
	}
}

// memkillBuzz buzzes once with the line of each memory recovery, and of a
// conversation whose recover turned off or failed, at most each buzzEvery
// with every other buzz: one held back goes when the window opens. A wait
// for memory, a cause matchblox cannot read and a recover the builder
// turned off stay on the console.
func (s *Sender) memkillBuzz(doc state.Doc, regs []Registration, now time.Time) {
	if s.memkillKeys == nil {
		s.memkillKeys = map[string]string{}
	}
	for id := range s.memkillKeys {
		if _, ok := doc.Recovered[id]; !ok {
			delete(s.memkillKeys, id)
		}
	}
	var phones []Registration
	for _, reg := range regs {
		if reg.Buzz && reg.DeviceToken != "" {
			phones = append(phones, reg)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(doc.Recovered)) {
		r := doc.Recovered[id]
		key := r.AlertKey(id)
		if r.Line == "" || r.Switched || !slices.Contains([]string{state.RecoverBack, state.RecoverOff, state.RecoverFailed}, r.State) || s.memkillKeys[id] == key {
			continue
		}
		if len(phones) == 0 {
			s.memkillKeys[id] = key // no phone buzzes: nothing to send, now or later
			continue
		}
		if !s.pace.at.IsZero() && now.Sub(s.pace.at) < buzzEvery {
			return
		}
		num := s.n.Session(id)
		if num == 0 {
			continue // no number kept for it yet: it goes with a later doc
		}
		s.memkillKeys[id], s.pace.at = key, now
		host8 := Host8(s.hostFP)
		b := Buzz{Host: host8, N: num, ID: sample.PhoneID(sessionOf(doc, id))}
		for _, reg := range phones {
			s.sendBuzz(reg, b, collapseID(host8, r.Pane+"/memkill"), sealedLine(s.HostLabel+" · "+r.Line, "", nil))
		}
	}
}

func sessionOf(doc state.Doc, id string) sample.Session {
	for _, x := range doc.Sessions {
		if x.SessionID == id {
			return x
		}
	}
	return sample.Session{}
}

// liveBody is the APNs liveactivity body. An update:
//
//	{"aps":{"timestamp":1792594800,"event":"update","content-state":{...}}}
//
// A push-to-start adds the attributes and the channel the new activity
// subscribes to, and an alert that names nothing (iOS wants one on a start):
//
//	{"aps":{"timestamp":...,"event":"start","content-state":{...},
//	 "attributes-type":"IslandAttributes","attributes":{"host":"f10f7812"},
//	 "input-push-channel":"<channel id>","alert":{"title":"matchblox","body":"matchblox"}}}
type liveBody struct {
	APS liveAPS `json:"aps"`
}

type liveAPS struct {
	Timestamp      int64             `json:"timestamp"`
	Event          string            `json:"event"`
	State          ContentState      `json:"content-state"`
	AttributesType string            `json:"attributes-type,omitempty"`
	Attributes     *islandAttributes `json:"attributes,omitempty"`
	Channel        string            `json:"input-push-channel,omitempty"`
	Alert          *startAlert       `json:"alert,omitempty"`
	// StaleDate is the end of a wait's 60 s break-through through the Usage
	// face, while it is ahead: iOS draws the activity again then.
	StaleDate int64 `json:"stale-date,omitempty"`
}

// staleDate is the Unix time a wait stops breaking through, or 0.
func staleDate(cs ContentState, now time.Time) int64 {
	if cs.WaitAt.IsZero() {
		return 0
	}
	end := cs.WaitAt.Add(breakThrough)
	if !end.After(now) {
		return 0
	}
	return end.Unix()
}

type islandAttributes struct {
	Host string `json:"host"`
}

type startAlert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// forgetEnded forgets the start of a phone that said its island ended after
// it, and the starts of a phone whose island came, went or
// changed its token since the last doc: the app ends this host's activity when
// Follow moves to another host, so following back needs a new start.
func (s *Sender) forgetEnded(regs []Registration, now time.Time) {
	follows := make(map[string]string, len(regs))
	forgot := false
	for _, r := range regs {
		tok := ""
		if r.Island != nil {
			tok = r.Island.StartToken
		}
		follows[r.Device] = tok
		// A start older than the phone's word that its island ended is gone.
		if r.Island != nil && r.Island.Ended && tok != "" {
			if at, ok := s.started[startKey(tok)]; ok && at.Before(r.At) {
				delete(s.started, startKey(tok))
				forgot = true
			}
		}
		prev, seen := s.follows[r.Device]
		if !seen || prev == tok {
			continue
		}
		for _, t := range []string{prev, tok} {
			if t == "" {
				continue
			}
			if _, ok := s.started[startKey(t)]; ok {
				delete(s.started, startKey(t))
				forgot = true
			}
			delete(s.tried, t)
		}
	}
	s.follows = follows
	if forgot {
		s.saveStarts(now)
	}
}

// island starts the activity of each following phone that has none, or whose
// activity nears its 8 hours, and sends the updates that are due to the
// channel.
func (s *Sender) island(doc state.Doc, regs []Registration, now time.Time) {
	var follow []Registration
	for _, r := range regs {
		if r.Island != nil {
			follow = append(follow, r)
		}
	}
	if len(follow) == 0 {
		return
	}
	var machines []desklist.HostState
	if s.Machines != nil {
		machines = s.Machines()
	}
	cs := Island(doc, machines, s.Tag, s.hostFP, s.n, now)
	noReviews := doc
	noReviews.Reviews = nil
	older := Island(noReviews, machines, s.Tag, s.hostFP, s.n, now) // for an app that reads no reviews
	if !numbered(cs) || !numbered(older) {
		return // a number that could not be written down: Status says so
	}
	prio, due := s.due(cs, now)
	if due && s.failed != nil && now.Sub(s.failAt) < retryAfter && !changed(s.failed, cs) {
		due = false // the same state failed within the minute: no retry each doc
	}
	// The baseline (last, pctAt, usageAt) moves only when this state reached
	// every following phone's activity: by a channel update (it goes to each
	// channel when due), or by a good start of each. A failed start, or the
	// start of one phone, must not swallow a change another phone waits for;
	// nor must a failed channel update.
	updated, failed, startedAll := false, false, true
	channels := map[string]bool{}
	for _, r := range follow {
		tok, ch := r.Island.StartToken, r.Island.Channel
		st := older
		if slices.Contains(r.Reads, "review") {
			st = cs
		}
		if !s.needStart(tok, now) {
			startedAll = false
		} else {
			b := liveBody{APS: liveAPS{Timestamp: now.Unix(), Event: "start", State: st,
				AttributesType: "IslandAttributes", Attributes: &islandAttributes{Host: cs.Host},
				Channel: ch, Alert: &startAlert{Title: "matchblox", Body: "matchblox"}, StaleDate: staleDate(st, now)}}
			pl, _ := json.Marshal(b)
			err := s.send(r, Event{Target: tok, Kind: "start", PushType: "liveactivity", Priority: 10, Payload: pl})
			var re *RelayError
			switch {
			case err == nil:
				s.started[startKey(tok)] = now.Round(0) // wall clock: a sleep stops the monotonic one
				s.saveStarts(now)
				delete(s.tried, tok)
				continue // the start carried this state
			case errors.As(err, &re) && re.Code == http.StatusGone:
				s.dead[tok] = true
				s.clear() // the renewal says it, not push: relay 410
			default:
				s.tried[tok] = now.Round(0)
			}
			startedAll = false
		}
		if !due || ch == "" || channels[ch] {
			continue
		}
		channels[ch] = true
		pl, _ := json.Marshal(liveBody{APS: liveAPS{Timestamp: now.Unix(), Event: "update", State: st, StaleDate: staleDate(st, now)}})
		// A refused update counts as gone, as before the retry: Status says it,
		// and the next change tries the channel again.
		if err := s.send(r, Event{Target: ch, Kind: "channel", PushType: "liveactivity", Priority: prio, Payload: pl}); err != nil && passing(err) {
			failed = true
		} else {
			updated = true
		}
	}
	if failed {
		s.failed, s.failAt = &cs, now
		return
	}
	if !updated && !startedAll {
		return
	}
	s.failed = nil
	if s.last == nil {
		s.pctAt, s.usageAt = now, now
	} else {
		if pctOf(s.last) != pctOf(&cs) {
			s.pctAt = now
		}
		if s.last.MoreAccounts != cs.MoreAccounts || usageMoved(s.last.Accounts, cs.Accounts) {
			s.usageAt = now
		}
	}
	s.last = &cs
}

// numbered says each session and account in cs has its number: 0 is one
// that numbers.json could not keep.
func numbered(cs ContentState) bool {
	if cs.Top != nil && cs.Top.N == 0 {
		return false
	}
	for _, a := range cs.Accounts {
		if a.N == 0 {
			return false
		}
	}
	return true
}

// needStart says whether to push-to-start with tok: never started, or
// started 7 h 30 ago; not a dead token, and not within a minute of a failure.
func (s *Sender) needStart(tok string, now time.Time) bool {
	if tok == "" || s.dead[tok] {
		return false
	}
	if at, ok := s.tried[tok]; ok && now.Sub(at) < retryAfter {
		return false
	}
	at, ok := s.started[startKey(tok)]
	return !ok || now.Sub(at) >= restartAfter
}

// due says whether cs goes to the channel now, and at which priority: a
// change of the top session or its state, of a count, a dot, or the stoker at once
// (a session that only began to burn low, as it asks nothing of the person);
// progress each 3 minutes; usage each 5 minutes, low.
func (s *Sender) due(cs ContentState, now time.Time) (int, bool) {
	l := s.last
	if l == nil {
		return 10, true
	}
	if changed(l, cs) {
		if began(l, cs) {
			return 5, true
		}
		return 10, true
	}
	if pctOf(l) != pctOf(&cs) && now.Sub(s.pctAt) >= progressEvery {
		return 10, true
	}
	if (l.MoreAccounts != cs.MoreAccounts || usageMoved(l.Accounts, cs.Accounts)) && now.Sub(s.usageAt) >= usageEvery {
		return 5, true
	}
	return 0, false
}

// changed says cs goes at once after l: the top session or its state, a wait
// or burn more or less, a wait that begins anew, a dot, or the stoker.
func changed(l *ContentState, cs ContentState) bool {
	return (l.Top == nil) != (cs.Top == nil) || cs.Top != nil && (l.Top.N != cs.Top.N || l.Top.State != cs.Top.State) ||
		cs.Wait != l.Wait || cs.Burn != l.Burn || cs.WaitAt.After(l.WaitAt) || cs.Stoker != l.Stoker ||
		cs.Need != l.Need || !slices.Equal(cs.Needs, l.Needs) || cs.Dots != l.Dots || cs.More != l.More || !cs.Back.Equal(l.Back)
}

// began says the only change from l to cs is more sessions that burn.
func began(l *ContentState, cs ContentState) bool {
	was := *l
	was.Burn = cs.Burn
	if cs.Burn > l.Burn {
		was.Dots = cs.Dots // a dot that began to burn
	}
	return cs.Burn > l.Burn && !changed(&was, cs)
}

func pctOf(cs *ContentState) int {
	if cs.Top == nil {
		return -1
	}
	return cs.Top.Pct
}

// usageMoved: an account or a window came or went, a window's whole percent
// moved by 2 or more, a window reset, or an account's forecast flipped.
func usageMoved(old, cur []AccountUse) bool {
	if len(old) != len(cur) {
		return true
	}
	for i := range cur {
		o, c := old[i], cur[i]
		if o.N != c.N || o.Lasts != c.Lasts || o.Idle != c.Idle || len(o.Windows) != len(c.Windows) {
			return true
		}
		for j := range c.Windows {
			ow, cw := o.Windows[j], c.Windows[j]
			if ow.Name != cw.Name || ow.Spent != cw.Spent || abs(ow.Pct-cw.Pct) >= usageStep {
				return true
			}
			if !ow.Resets.IsZero() && (cw.Resets.IsZero() || cw.Resets.Sub(ow.Resets) > time.Minute) {
				return true // the window reset
			}
		}
	}
	return false
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// send gives e its grant and sends it with the timeout. A relay that ignores
// the context is abandoned at the timeout, so the worker never stalls.
func (s *Sender) send(r Registration, e Event) error {
	e.Grant = r.Grants[e.Kind+":"+e.Target]
	if e.Grant == "" {
		s.fail("no grant")
		return errNoGrant
	}
	t := s.Timeout
	if t <= 0 {
		t = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(s.ctx, t)
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- s.relay.Send(ctx, e) }()
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err == nil {
		s.clear()
	} else {
		s.fail(why(err))
	}
	return err
}

var errNoGrant = errors.New("no grant")

// passing says a failed send may go through when tried again: a timeout, a
// network error, a 429 or a 5xx. No grant, or a 4xx, stays.
func passing(err error) bool {
	var re *RelayError
	if errors.Is(err, errNoGrant) {
		return false
	}
	return !errors.As(err, &re) || re.Code == http.StatusTooManyRequests || re.Code >= 500
}

// why is the short reason of a failed send.
func why(err error) string {
	var re *RelayError
	var ne net.Error
	switch {
	case errors.As(err, &re):
		return re.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "stopped"
	default:
		return "relay unreachable"
	}
}

func (s *Sender) fail(why string) {
	s.mu.Lock()
	s.status = "push: " + why
	s.mu.Unlock()
}

func (s *Sender) clear() {
	s.mu.Lock()
	s.status = ""
	s.mu.Unlock()
}

// heldIDs are the ids of doc's held sessions, whoever holds them: they buzz
// no phone (owner, 2026-12-09).
func heldIDs(doc state.Doc) map[string]bool {
	held := map[string]bool{}
	for _, h := range doc.Holds {
		if h.SessionID != "" {
			held[h.SessionID] = true
		}
	}
	return held
}
