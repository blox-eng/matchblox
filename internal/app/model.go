// Package app is the console: a Bubble Tea program that keeps a copy of the
// state the service sends and draws it. It does not read the machine; it
// asks the service to act, and runs only the steps that move its own
// terminal.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/filestamp"
	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/release"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/transport"
)

// installCmd updates matchblox on the side that is older.
const installCmd = "curl -fsSL https://matchblox.sh | sh"

type Options struct {
	Conn transport.Conn
	// Redial connects again after the connection drops. Nil: no retry.
	Redial func() (transport.Conn, error)
	// Binary is the version in the console's hello.
	Binary string
	// CompactAt and CompactTokens colour context at the compact threshold.
	CompactAt     float64
	CompactTokens int
	// Demo, when set, is the demo host's line: what would leave the demo
	// answers with it in a toast and no command runs. The console shows
	// no stoker badge in its header, for the host's name to keep its room on
	// a phone.
	Demo string
	// Run executes one step that moves this terminal (Nav). Nil means exec.
	Run func(argv []string) error
	// Local: the service runs on this machine from the same install, so an
	// older one is replaced instead of asking the person to update it.
	Local bool
	// Owner is the pid of the local service, to name it when it does not
	// answer. Nil or 0: unknown.
	Owner func() int
	// Now is the clock for ages on the screen. Nil: time.Now. The replay
	// sets a fixed clock.
	Now func() time.Time
	// NoticeFor is how long a notice shows. Zero: noticeFor (2.5 s). The
	// demo's walks, which wait out each refusal, set a short one.
	NoticeFor time.Duration
	// NoMotion makes every motion an instant change.
	NoMotion bool
	// OutsideTmux: the console does not run in tmux, so going to a pane
	// attaches to it, and the console comes back when tmux detaches.
	OutsideTmux bool
	// Prefix is this machine's tmux prefix, the key of the way back from a
	// jump to a host. Nil or "": C-b.
	Prefix func() string
	// NoPrefixM: the console runs in tmux under another name than matchblox,
	// so tmux's prefix m does not reach it, and the way back it names is a tap.
	NoPrefixM bool
	// Home is the tmux session that holds the console, where the way back
	// lands. Nil or "": matchblox.
	Home func() string
	// LocalTmux is this machine's tmux version, as tmux -V says it without
	// "tmux ". "": unknown, and taken as new enough.
	LocalTmux string
	// JumpID names a jump's sessions. Nil: remote.NewJumpID.
	JumpID func() string
	// Check runs the login check (remote.CheckArgv) until ctx ends, gives
	// each line of its stderr to line as ssh prints it, and gives its
	// stderr and exit. Nil: ssh.
	Check func(ctx context.Context, argv []string, line func(string)) (stderr string, exit int)
	// MasterBase holds the ssh masters of the jumps, in MasterBase/ssh:
	// /tmp/matchblox-<uid>. "": no master, and each jump logs in again.
	MasterBase string
	// Ask gives the prompts of the ssh the console starts, for the ask
	// field. Nil: an ssh asks in the terminal, as NoAsk says once.
	Ask AskSource
	// NoAsk is why Ask is nil; "": it says nothing.
	NoAsk string
	// SSH runs an ssh of the builder's own login that the console starts
	// (a master's check, its open), with env added, until ctx ends, gives
	// each line of its stderr to line as ssh prints it, and gives its
	// stderr and exit. Nil: ssh, for 5 minutes at most.
	SSH func(ctx context.Context, argv, env []string, line func(string)) (stderr string, exit int)
	// Keys finds and sets up the builder's own key for the login to the
	// host (design §3.3). Nil: the console offers no key.
	Keys *Keys
	// Host is the host this console reaches over SSH; "" is this machine.
	// Its tmux moves and door commands run there, with the builder's own
	// ssh login.
	Host string
	// DialErr is why the first dial failed; the console starts with it.
	DialErr error
	// Peers are the other ticked hosts, in Hosts order.
	Peers []Peer
	// Self is this binary, which connects a host (`matchblox connect`).
	// SelfAt is the file at Self as this process started on it: R starts
	// the console again only on a binary installed over since. Nil: never.
	Self   string
	SelfAt os.FileInfo
	// Gen tells this console's redial messages from those of a console the
	// shell closed.
	Gen int
	// Layered: the console sits under the hosts layer, and esc with
	// nothing to cancel or clear goes back to it.
	Layered bool
	// StateDir keeps what the person did to the recommendations (dismissed,
	// folded). "": kept for this run only.
	StateDir string
	// Exec gives this terminal to argv until it exits. Nil: tea.ExecProcess.
	Exec func(argv []string, done func(error) tea.Msg) tea.Cmd
	// Pair writes and reads the pair page's one-time key on this machine.
	// Nil: this console cannot pair.
	Pair *PairHost
	// LastClient is the tty and the creation time of the client that was
	// active last in the home session. Nil: ask tmux. "" or an error: the
	// builder's.
	LastClient func() (tty string, created time.Time, err error)
	// Clients are the ttys of the clients of this console's tmux server, for
	// a focus that moves the phone's client. Nil: ask tmux.
	Clients func() ([]string, error)
	// Pane is the console's own tmux pane (TMUX_PANE); "" outside tmux.
	Pane string
	// HomeSession is the console's own tmux session, one per terminal; ""
	// outside its home session.
	HomeSession string
	// Beside: the console splits its tmux window and keeps the agent's pane
	// beside the list. Set only for the console of the home session.
	Beside bool
	// Socket is the path of the console's own tmux server socket, the first
	// field of $TMUX: the agent pane's view is a client of that server.
	Socket string
	// ClientList is tmux list-clients -F '#{client_activity} #{client_tty}
	// #{pane_id}': who shows the console, for the client a jump moves. Nil:
	// ask tmux.
	ClientList func() (string, error)
	// Clip copies text to the builder's clipboard. Nil: OSC 52 with the output.
	Clip func(text string)
	// Tmux runs a command of the console's own tmux and gives its output.
	// Nil: tmux. Outside tmux the console runs none.
	Tmux func(args ...string) (string, error)
	// Graphics says whether every terminal that shows the console draws
	// images, which they are, and whether any shows it (logos.Viewers).
	// Nil: never.
	Graphics func() (can bool, viewers string, watched bool)
	// Restart runs this binary again in place of the console, once the
	// program has ended. Nil: the console cannot start again.
	Restart func() error
}

type helloMsg proto.Hello
type stateMsg proto.State
type resultMsg proto.Result
type copyMsg proto.Copy
type lostMsg struct {
	err  error
	conn transport.Conn
}

// fromConn tags a message with the connection it came from: after a
// reconnect, messages from the old one are dropped.
type fromConn struct {
	conn transport.Conn
	msg  tea.Msg
}

// The redial messages carry the generation of the console that asked:
// after the shell opens another console, a late one is dropped.
type redialMsg struct{ gen int }

// silentMsg fires when a connection gave no state in silentAfter.
type silentMsg struct{ conn transport.Conn }
type redialFailed struct {
	err error
	gen int
}
type connMsg struct {
	conn transport.Conn
	gen  int
}
type ranMsg struct {
	cmd     string
	err     error
	jumped  string // the pane a jump went to
	host    string // the host of that pane; "" this console's
	tty     string // the client the jump moved; "" whichever tmux picked
	watched bool   // another client still shows the console
	alone   bool   // tmux listed the clients, and none but the moved one showed the console
}

// action waits for the person's confirm. A Nav action runs here; any other
// is sent to the service by name.
type action struct {
	label       string
	steps       [][]string
	destructive bool
	nav         bool
	attach      bool                        // the last step takes the terminal until it exits
	rec         string                      // the service's name for it
	which       string                      // primary | secondary
	text        string                      // what an answer types; a door's preview Sum
	batch       []wtKey                     // worktrees: one guarded act each, on its host
	say         string                      // what the confirm shows, when not the first step
	term        bool                        // the step takes this terminal (a door's command)
	pair        bool                        // the pair door: it opens the pair page, never a pending step
	door        string                      // the door it opens or closes
	remote      bool                        // steps[0] is the ssh argv that runs it on the host, checked
	connect     bool                        // it connects the host: install, update or authorize
	pane        string                      // a jump: the pane it goes to
	master      string                      // a jump: the master directory the console opens first; "" none
	undo        []string                    // a jump: ends what a failed steps[0] made; nil none
	local       func(Model) (Model, string) // it runs in this console; its string is the flash
	again       string                      // a kill or switch of a session that works or waits: what the second y's confirm says
	againText   string                      // the Text the second y sends ("": killAnyway)
	done        string                      // a switch: what the flash says when it ran
	agent       string                      // a start on a new account: the last agent once it ran
	paneAgent   string                      // a switch, and the jump after it: the agent the pane runs once the switch ran
	climb       *climb                      // a rung of the key ladder
	host        string                      // the host of the row it acts on; "": the home host, as a peer is never ""
	tty         string                      // a jump or a switch: the marked client that asked; "" unmarked
	asker       bool                        // a jump of this machine's tmux: it moves only its tty's client, else the desk's
	inPane      bool                        // a jump its tty's client asked for in an agent's pane: it need not show the console
	deskLocal   func(tty string) []string   // a host jump of an unmarked key: its local list for the desk's client
	beside      bool                        // it shows the session in the agent pane: steps[0] is the pane's command
	chain       []paneKey                   // a chain view: the member each of steps shows
	closing     bool                        // it closes the chain view and runs no step
	keep        string                      // a close: the member's pane that stays the agent pane; "" the agent pane
	preview     bool                        // a look as the list rests on a row: the keys stay with the list
	focus       bool                        // ⏎ on the session the agent pane shows: a view that still runs only gets the keys
}

// recRun is an act on a recommendation: the row shows its outcome.
type recRun struct {
	rec, act string // the rec, and the act id ("nav": run in the console)
	key      string // the key that runs it again
	out      string // what came of it; "" while it runs
	failed   bool
}

func (m Model) isRec(id string) bool {
	for _, r := range m.recs {
		if r.ID == id {
			return true
		}
	}
	return false
}

func (m *Model) startRec(a action, act string) {
	if a.rec == "" || !m.isRec(a.rec) {
		return
	}
	key := m.keys.main.Open.Help().Key
	if a.which == "secondary" {
		key = m.keys.main.Second.Help().Key
	}
	m.recRun = recRun{rec: a.rec, act: act, key: key}
}

// endRec turns the row of the act into its outcome.
func (m *Model) endRec(act string, r proto.Result) {
	if m.recRun.act != act || act == "" {
		return
	}
	again := " · " + m.recRun.key + " tries again"
	switch {
	case r.Err != "":
		m.recRun.out, m.recRun.failed = "failed: "+r.Err+again, true
	case len(r.Skipped) > 0:
		m.recRun.out, m.recRun.failed = "skipped: "+r.Skipped[len(r.Skipped)-1]+again, true
	default:
		m.recRun.out, m.recRun.failed = describe(r), false
	}
	m.recRun.act = ""
}

func (a action) String() string {
	if a.say != "" {
		return a.say
	}
	s := strings.Join(a.steps[0], " ")
	if n := len(a.steps); n > 1 {
		s += fmt.Sprintf("  (+%d more)", n-1)
	}
	return s
}

func fromAdvice(r advice.Rec, which string) *action {
	a := r.Primary
	if which == "secondary" {
		a = r.Second
	}
	if a == nil || len(a.Steps) == 0 {
		return nil
	}
	return &action{label: a.Label, steps: a.Steps, destructive: a.Destructive, nav: a.Nav, rec: r.ID, which: which}
}

type Model struct {
	recPrefs  recPrefs  // dismissed recommendations
	viewPrefs viewPrefs // the board's views, for a phone and for a desk
	opt       Options
	conn      transport.Conn
	peers     []link // the other hosts, hidden ones too, in Hosts order; copied on write
	// hiddenHosts are the hosts the builder hid, by name: all hosts leaves
	// them out, and the header counts them (R6). This machine, the home,
	// is among them only while the console shows another host first.
	hiddenHosts []string
	// homeHiddenByOpen: this machine is in hiddenHosts only because the
	// console opened alone on another host; the person hid nothing there.
	homeHiddenByOpen bool
	// reopening names the rows the last reopen asked for, by conversation:
	// the reopened agent may show live before recover answers.
	reopening   map[string]string
	st          styles
	width       int
	height      int
	tallW       int // the width the tallest height was seen at
	tallH       int // the tallest height seen at tallW: the screen's shape
	snap        sample.Snapshot
	push        string   // the push sender's line for the Machine tab, or ""
	off         []string // the state files that are off, for the Machine tab
	have        bool
	at          time.Time     // the last stateMsg
	gap         time.Duration // between the last two states on conn, 0: not known
	git         *proto.GitReport
	recs        []advice.Rec
	sideAt      paneKey // the session the list chooses; zero is the first one drawn
	queue       []queue.Item
	doors       []doors.Door // the open doors, above the sessions
	stoker      *proto.StokerView
	stokers     []state.ChainStoker // the chain stokers, for the head rows of their chains
	doorPick    string              // the selected door
	doorAt      int                 // its row, for the door after it when it folds
	previewTop  int                 // the first line of a door's diff on screen
	paneSel     int
	screen      proto.Screen       // the last capture of the watched pane
	watching    string             // the pane the service sends, or ""
	watchHost   string             // the host of watching: a pane id names a pane on one host only
	watchHeld   string             // the pane of watchHost the service refused, until its next snapshot
	changes     map[paneKey]change // a match change that plays once
	animating   bool
	hist        history.Series
	selPID      int
	selHost     string // the host of selPID: PIDs repeat across hosts
	orphanPID   int
	recPick     string // the selected recommendation, above the sessions
	blockedPick int    // the blocked host's row picked in Sessions, from 1; 0 is none
	chose       bool   // a session was picked; before, the first that waits is
	gitSel      int
	shipReport  *proto.Ships
	allShips    []proto.Ship // every host's ships, as merge joins them
	tab         int
	pending     *action
	flash       string
	history     *series
	quitting    bool
	host        proto.Hello
	mismatch    bool
	blocked     error                // why the host cannot be reached, until the builder acts
	logins      map[string]hostLogin // the builder's own ssh login to each host; copied on write
	lost        bool
	backoff     time.Duration
	redialing   bool
	answered    bool // a state came on the current connection
	silent      bool // a remote home connected and gave no state in silentAfter
	replaced    bool
	acts        int
	recRun      recRun // the last act on a recommendation, and what came of it
	dark        bool
	logos       bool   // USAGE draws the providers' logos
	gfxKey      string // the viewers and background the logos went to
	viewers     string // the viewers the agent signal went to
	gfxBusy     bool   // a question about who shows the console waits
	gfxAsks     int    // questions asked, for the tests
	splashAt    time.Time
	splashDone  bool
	armed       string // the step a second tap runs: what the first tap showed
	// held is what the builder pressed or tapped while the stoker was in
	// charge: it runs once they answer the take-over question. heldOn is
	// the host it acts on, whose stoker the question is about (R14).
	// touched is the last key that kept each host's stoker resting; it is
	// copied on write.
	held      func(Model) (tea.Model, tea.Cmd)
	heldOn    string
	keysOut   keysOut   // the keys the stand-in sends, one at a time
	standIn   bool      // the demo's stand-in for a pane: it forwards the keys to the demo's world
	backArmed time.Time // when ctrl+a, the first key of the stand-in's way back, was pressed; zero: not armed
	touched   map[string]time.Time
	all       lists // what every host sent, merged; queue, recs and snap hold the drawn copies
	// known is the last link the service sent of each other host, with
	// its last state: a peer added later starts from it.
	known map[string]proto.HostLink
	// goneActs are the act ids lost with their host's link: each already
	// said it has no answer, so the service's late word of it is dropped.
	goneActs     map[string]bool
	homeAll      lists  // what the home host sent
	filter       string // the search of the open tab
	searching    bool   // the search line takes the keys
	holds        []proto.Hold
	memRecovered map[string]state.Recovered
	memOff       map[string]bool
	keysAt       map[string]time.Time  // this owner's last give of the keys, by session id
	turnEnded    map[paneKey]time.Time // when this console saw the pane's agent go from work to rest
	gave         map[paneKey]time.Time // when this console gave the pane the keys: a session with no id has no KeysAt
	reviewing    *reviewOn             // the review that has the agent seat, nil: none
	homeStart    map[string]string     // the branch each session of this host started from, by name
	reviewNote   string                // the scan's one line for the foot: the review starts quiet
	homeReviews  []review.Summary      // this host's matches whose push waits, or went out unreviewed
	homeUnheld   map[string]string     // why the push of this host's match is not held, by name
	homeRules    []review.Proposal     // this host's rules the owner's like comments ask for
	rulePlace    map[string]int        // the place picked on each rule card, by its id; copied on write
	chains       *state.ChainsView
	chainIx      desklist.Index                      // worked out in refresh
	drawn        []desklist.Row                      // the list as refresh last drew it
	shipAt       map[desklist.Key]desklist.ShipPlace // the turns in SHIP, of drawn
	listKeyAt    time.Time                           // the last key in the sessions list
	listSettle   desklist.Settle                     // the list's order waits until it is still
	settleWait   time.Duration                       // how long until the settled order may change
	settleArmed  bool                                // a settleMsg is on its way
	room         *room                               // the chain room on screen; nil when none
	reasons      map[string]proto.IdleReason
	agents       []string                          // the agents a new session can start on the host
	renames      map[string]string                 // the names sessions take at their next rest, by pane
	accounts     map[string][]string               // the accounts each agent can start on: default first
	skipped      map[string][]accounts.Skip        // the folders the service did not list, per agent
	lastAccount  map[string]string                 // the account last started, per agent
	signIns      map[string]string                 // how a new account's sign-in goes, by pane: "by hand" when matchblox gave up driving it
	found        *proto.Found                      // the host's repositories and the scan's consent; nil: the service scans nothing
	scanLater    bool                              // the scan question was closed or answered at this console
	scanAct      string                            // the act of the box's yes, for its result
	form         *form                             // the open New session, Rename, Switch agent or scan folders form; nil none
	standingSaid []string                          // the standing errors said once, by standingKey
	saying       []toast                           // the toasts the console shows now, newest first (#450)
	pendingActs  map[string]pendingAct             // the kills, renames and parks sent and not yet in a sample, by act id (#211)
	jumpAfter    switchSent                        // a switch sent: the pane to jump to when it runs, its new agent, for the client that asked
	startAfter   struct{ act, agent, done string } // a start on a new account sent: its agent, the last once it runs, and what it says then
	lastAgent    string                            // the agent this console last started
	keptAgent    string                            // the agent last started, as the service keeps it
	paneSort     sortBy
	picked       map[wtKey]bool // worktrees x removes
	batch        *batch
	showExited   bool // e: the exited agents, one by one
	// stokerSel is the selected row of the STOKER tab, stokerShown the row
	// whose command it shows, ackSent when the steps were last marked seen.
	stokerSel    int
	stokerShown  string
	ackSent      time.Time
	sheet        *sheet       // the launch sheet, while it is open
	stokerServer string       // the tmux server (-L) the stoker agent runs on; "" none
	devices      []PairDevice // the keys that open this host, read when the Machine tab opens
	devErr       error        // why the keys could not be read
	devPick      string       // the selected device row: its fingerprint, or devPlus
	// hostPicked: a host row of Machine is selected, hostPick its host;
	// machineHostPicked: a row of the machines region, machineHost its
	// host; viewPick: a view row, by its name. machineJumped: ⏎ on a
	// machine row moved Machine's window to machineJump's section, until
	// the next key.
	hostPicked        bool
	hostPick          string
	machineHostPicked bool
	machineHost       string
	machineJumped     bool
	machineJump       string
	viewPick          string
	pair              *pairPage  // the pair page, while it shows
	pairPolling       bool       // a poll of the pair page is on its way
	pairOffers        *pairWaits // the offers of a key that still run: the end of the program waits for them
	keys              keymaps    // the keys of every layer, as data

	// scanAsk is the scan question, open at this console; nil none.
	// scanAskUntil ends its quiet; scanUp: it was on top at the last
	// message, so one that shows it again starts the quiet.
	scanAsk      *scanAsk
	scanAskUntil time.Time
	scanUp       bool
	// updateView is the service's update view: the release this host runs.
	updateView *state.UpdateView
	// newer says the local service runs a newer release than this console;
	// R starts the console again on it when startsAgain. updateAct is the
	// act id of the update door's install, updateTag its release and
	// selfAt this console's binary when it was sent. restarting: the
	// program ends to start again.
	newer       string
	startsAgain bool
	updateAct   string
	updateTag   string
	selfAt      os.FileInfo
	restarting  bool
	// hostAct is the act id of the update of a host on Hosts, hostActOn
	// that host. behindSaid is the notice of a remote home's newer
	// release, said once.
	hostAct, hostActOn string
	behindSaid         string
	// used is where matchblox started sessions; wrepos the known repos,
	// for N's where list: built when what it reads changes (wfrom), not
	// at each snapshot or draw.
	used   proto.Used
	wrepos []whereRepo
	wfrom  []string
	// clones are the clones the service runs and the ones that ended in
	// the last minute (#176).
	clones []proto.Clone
	// refreshes are the record refreshes the home service waits for,
	// each before its switch.
	refreshes []proto.Refresh
	// waitTicking: a tick of the record wait's clock is due.
	waitTicking bool
	// stopAfter are the clone:starts esc came before: each clone stops
	// when the service takes its start. stopQuiet are the clone:stops
	// with no answer yet, whose answer says nothing.
	stopAfter []cloneStop
	stopQuiet []cloneStop
	focusAt   time.Time // the At of the last focus this console acted on

	// ask is the ssh prompt open in the console; nil none. askQueue are
	// the prompts that wait for the field, first first. askCtx lives as
	// long as the console: it ends the wait for prompts.
	ask      *askField
	askQueue []askMsg
	keyFor   string // the host whose ladder makes a new key; its prompts name this machine
	askCtx   context.Context
	askStop  context.CancelFunc

	// marked is the client the tmux binding named for the next input
	// event; askedBy is the client of the event being handled, "" unmarked.
	marked clientMark
	// belt is what Pocket's belt was told (board=), and who answered.
	belt beltSaid
	// away: a jump left no screen on the console, so it watches no pane
	// until a screen shows it again or the person acts there.
	away    bool
	askedBy string

	// shown is the frame View drew last, shared by every copy of this
	// Model: a tap and a wheel tick find what they hit in it.
	shown *shownFrame
	// side is one build of the list's groups while a frame draws, or a
	// step that changes nothing they are built from runs; nil elsewhere,
	// where each read builds them.
	side *sideMemo

	// boardChain and boardHost narrow the list to one chain and one host,
	// each by its name; "" shows all. space narrows to one repo; "" is all.
	boardChain, boardHost, space string
	spaceMenu                    *spaceMenu
	// menu is the session's menu while it is open. sawRelease: the terminal
	// reported the release of a press, so a press held is a long press.
	menu       *boardMenu
	sawRelease bool
	longPress  longPress
	// copyCode is the code the copy check copied, while it waits for its
	// paste. dragFrom, dragTo: a drag over the board's text, from
	// the press to the pointer; dragTo is nil until it is a drag.
	copyCode         string
	dragFrom, dragTo *point
	// dragLines is the frame at the press, which the drag copies from, and
	// dragWithin the cells of a row it may cover: its column's. tapLater
	// is a press whose tap waits for its release. boardDoor is the setup
	// step the setup place names.
	dragLines  []string
	dragWithin [2]int
	tapLater   *point
	boardDoor  int
	// boardDoorsOf names the doors boardDoor counts in.
	boardDoorsOf string
	// peekAt is when the peek last started, and peekAsk the question
	// (Ask.ID) its card drew then, on the card peekPane. peekNew: a new
	// question on the same card started it.
	peekAt   time.Time
	peekAsk  string
	peekPane paneKey
	peekNew  bool
	// peekReached: at the last message a digit reached the chosen card.
	peekReached bool
	// peekArmed is the option a first digit marked, at peekArmedAt; a mark
	// from before the peek started holds no more.
	peekArmed   int
	peekArmedAt time.Time
	// peekSent is the option sent to the question peekSentAsk in the pane
	// peekSentPane: the digits of its card are dead until the question
	// changes.
	peekSent                  int
	peekSentAsk, peekSentPane string
	// peekSentAct is the act that carried that answer to a peer: its
	// refusal gives the digits back.
	peekSentAct string
	// noticeText shows in the board's notice row until noticeUntil.
	noticeText  string
	noticeNext  string // the notice that shows when this one ends
	noticeUntil time.Time
	// goArmed is the card whose go a first tap armed; a second tap gives it.
	goArmed paneKey
	// tapping: the key in hand is a tap on Pocket's belt (beltTap).
	tapping bool
	// goArmedTap is the go armed when the tap now running began: every tap
	// disarms, and only a tap on that card's go gives it.
	goArmedTap paneKey
	// drafts are the words typed to a chain's stoker in its room when the
	// room closed; the room shows them again when it opens.
	drafts map[chainKey]string
	// keysIn is where the keys of the list and the chat go. lines are the words typed in the chat's
	// line, each for the session it was typed for, and lineNote what one
	// line says of its text. lineActs are the messages the service has not
	// answered yet, by act id.
	keysIn   sideFocus
	lines    map[paneKey]string
	lineNote lineNote
	lineActs map[string]lineSent
	// lineHeld is the one message each busy session waits to get.
	lineHeld map[paneKey]heldMsg
	// sideWas is the list's order at the last message, and sideName the
	// chosen session's name then: what follows a chosen session that ends.
	sideWas  []paneKey
	sideName string
	// listOff is the owner's choice to hide the list, kept while listSet
	// and while the screen keeps the shape it was made on (listOne: one
	// pane or two); else the screen's start state holds. sideFold are the
	// groups folded to their heads. sidePlace is what shows in the chat's
	// place, sideTip the tip chosen there, and sideHost the host whose
	// trouble shows there. footAt is the part of the
	// list's foot the arrows chose (1 the first; 0 none). sideIn is the
	// session ctrl+o went into.
	listOff, listSet, listOne bool
	footAt                    int
	barFoot                   []barPart // the bar: the parts of the foot it shows
	footSaid                  string    // the list: the parts it last gave the bar
	sideFold                  map[foldKey]bool
	rowOpen                   paneKey // the row that shows its lines, besides the chosen view
	sidePlace                 sidePlace
	sideTip                   int
	sideHost                  string // the host whose trouble the host place shows
	sideIn                    paneKey
	beside                    string            // the agent pane's id; "" before the split, and where it failed
	deskFrame                 bool              // Doc.DeskFrame: the first-start notice has been shown
	frameKind                 string            // header|bar|review when this process is a desk frame; "" the list
	agentKeys                 bool              // on the desk, a pane other than the list has the keys
	barMode                   string            // @matchblox_mode: LIST, AGENT, …, or CONFIRM, KEYS, a tab, and the question
	keySheet                  *keySheet         // the keys sheet over the list; nil while it is closed
	cogSheet                  *cogSheet         // Machine over the list; nil while it is closed
	accountSheet              *accountSheet     // the accounts over the screen; nil while it is closed
	folderLogins              []state.Login     // the home host's accounts; nil: its service lists none
	shellAsks                 int               // times the list asked for the shell
	shells                    map[string]string // shellKey(host, agent pane) -> the shell pane under it
	shellSeen                 map[string]bool   // host+pane already asked; a refresh does not ask twice
	shellAsking               map[string]bool   // the hosts with a look for shell panes under way
	shellLive                 map[string]bool   // this tmux's panes at the last poll; nil before it
	winW, winH                int               // the window's size in beside mode; 0: not read yet
	boxZoom                   bool              // a box or an animation has the window: the list's pane is zoomed for it
	boxBack                   []string          // the agent pane's screen, drawn dim behind the box
	showing                   bool              // a choice runs in the agent pane
	closing                   bool              // a prefix x waits for tmux
	showNext                  *action           // the choice made while one ran: it runs next
	besideShows               paneKey           // the session the agent pane shows; zero when none or a chain view
	previewSeq                int               // the list's latest move: only its preview runs
	viewed                    map[string]bool   // the peers whose view the builder let run in this run: their rows preview
	chain                     *chainView        // the chain view beside the list; nil while one agent shows
}

func New(opt Options) Model {
	if opt.CompactAt <= 0 {
		opt.CompactAt, opt.CompactTokens = sample.DefaultRules.CompactAt, sample.DefaultRules.CompactTokens
	}
	if opt.Demo != "" {
		opt = closeTheMachine(opt)
	}
	if opt.Run == nil {
		opt.Run = run
	}
	if opt.Binary == "" {
		opt.Binary = "dev"
	}
	m := Model{opt: opt, conn: opt.Conn, st: newStyles(true), dark: true, width: 100, height: 30, history: newSeries(60),
		recPrefs: loadRecPrefs(opt.StateDir), viewPrefs: loadViewPrefs(opt.StateDir), keys: defaultKeys(), peers: links(opt.Peers), shown: &shownFrame{},
		turnEnded: map[paneKey]time.Time{}, gave: map[paneKey]time.Time{}}
	m.splashAt = m.now()
	if opt.Ask != nil {
		m.askCtx, m.askStop = context.WithCancel(context.Background())
	}
	return m
}

// run executes a Nav step: it only moves this terminal, so a short bound
// is enough.
func run(argv []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, argv[0], argv[1:]...).Run() //nolint:gosec // argv from the service's advice, never a shell string
}

// silentAfter is how long a connected service may stay silent before the
// console says so and how to fix it.
const silentAfter = 3 * time.Second

func (m Model) Init() tea.Cmd {
	peers := m.besideCmd()
	if err := m.opt.DialErr; err != nil && m.conn == nil {
		return tea.Batch(tea.RequestBackgroundColor, func() tea.Msg { return lostMsg{err: err} }, m.splashCmd(), m.waitAsk(), peers, m.modePollLoop())
	}
	return tea.Batch(tea.RequestBackgroundColor, m.hello(), m.recv(), m.watchSilence(), m.splashCmd(), m.graphicsTick(0), m.waitAsk(), peers, m.modePollLoop())
}

func (m Model) watchSilence() tea.Cmd {
	c := m.conn
	return tea.Tick(silentAfter, func(time.Time) tea.Msg { return silentMsg{c} })
}

func (m Model) hello() tea.Cmd { return helloOn(m.conn, m.opt.Binary) }

func helloOn(c transport.Conn, bin string) tea.Cmd {
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		if err := c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Binary: bin, Client: proto.ClientConsole, Reads: []string{"review"}, List: true}); err != nil {
			return lostMsg{err, c}
		}
		return nil
	}
}

// recv reads one message. Each handled message asks for the next, so one
// read is in flight at a time.
func (m Model) recv() tea.Cmd { return recvOn(m.conn) }

func recvOn(c transport.Conn) tea.Cmd {
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		for {
			env, err := c.Recv()
			if err != nil {
				return lostMsg{err, c}
			}
			switch env.Kind {
			case proto.KindHello:
				var h proto.Hello
				if json.Unmarshal(env.Body, &h) == nil {
					return fromConn{c, helloMsg(h)}
				}
			case proto.KindSnapshot:
				var st proto.State
				if json.Unmarshal(env.Body, &st) == nil {
					return fromConn{c, stateMsg(st)}
				}
			case proto.KindResult:
				var r proto.Result
				if json.Unmarshal(env.Body, &r) == nil {
					return fromConn{c, resultMsg(r)}
				}
			case proto.KindScreen:
				var sc proto.Screen
				if json.Unmarshal(env.Body, &sc) == nil {
					return fromConn{c, screenMsg(sc)}
				}
			case proto.KindCopy:
				var cp proto.Copy
				if json.Unmarshal(env.Body, &cp) == nil {
					return fromConn{c, copyMsg(cp)}
				}
			case proto.KindHosts:
				var hs proto.HostsState
				if json.Unmarshal(env.Body, &hs) == nil {
					return fromConn{c, hostsMsg(hs)}
				}
			}
		}
	}
}

// send sends a to the home host: the acts that are no row's (doors, the
// scan, clones, recommendations, pairing) stay the home host's.
func (m *Model) send(a proto.Act) tea.Cmd { return m.sendTo(m.opt.Host, a) }

// sendTo sends a to host: the home host on its own conn, a peer through
// sendPeer. A host that is not ticked, or a peer with no conn, gets
// nothing: the caller asked refusal first.
func (m *Model) sendTo(host string, a proto.Act) tea.Cmd {
	_, cmd := m.sendToID(host, a)
	return cmd
}

// sendToID is sendTo, with the act's id: "" when nothing went.
func (m *Model) sendToID(host string, a proto.Act) (string, tea.Cmd) {
	if host == m.opt.Host {
		return m.sendOn(m.conn, a)
	}
	i := m.peerAt(host)
	if i < 0 || m.conn == nil {
		return "", nil
	}
	return m.sendPeerID(i, a)
}

// hostOf is the host a runs on: its row's, else the home host.
func (m Model) hostOf(a action) string { return cmp.Or(a.host, m.opt.Host) }

// sendOn sends a on c with the next act id. One counter serves every host,
// so an act id names one act in the console.
func (m *Model) sendOn(c transport.Conn, a proto.Act) (string, tea.Cmd) {
	m.acts++
	id := "a" + strconv.Itoa(m.acts)
	return id, func() tea.Msg {
		if err := c.Send(proto.KindAct, id, a); err != nil {
			return lostMsg{err, c}
		}
		return nil
	}
}

// settleMsg redraws the list when its settle wait ends.
type settleMsg struct{}

// Update is handle, then one timer for the list's settle wait, if it waits.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.handle(msg)
	mm, ok := next.(Model)
	if !ok || mm.settleWait <= 0 || mm.settleArmed {
		return next, cmd
	}
	mm.settleArmed = true
	return mm, tea.Batch(cmd, tea.Tick(mm.settleWait, func(time.Time) tea.Msg { return settleMsg{} }))
}

func (m Model) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(settleMsg); ok {
		m.settleArmed = false
		m.refresh()
		return m, nil
	}
	if apc, ok := msg.(uv.UnknownApcEvent); ok {
		if tty, ok := strings.CutPrefix(string(apc), keycmd.MarkedPrefix); ok {
			if tty, ok = strings.CutSuffix(tty, "\x1b\\"); ok && remote.ClientTTY(tty) {
				m.marked = clientMark{tty, m.now()}
			}
			return m, nil
		}
		if tty, ok := strings.CutPrefix(string(apc), keycmd.BeltFromPrefix); ok { // the app's belt took the board's keys
			if tty, ok = strings.CutSuffix(tty, "\x1b\\"); ok && remote.ClientTTY(tty) {
				m.belt = m.heardFrom(tty)
			}
			return m, nil
		}
		if key, tty, ok := keycmd.ParseTapped(string(apc)); ok && remote.ClientTTY(tty) {
			return m.beltTap(key, tty)
		}
		if pane, ok := keycmd.ParseClose(string(apc)); ok {
			return m.closePane(pane)
		}
		if string(apc) == keycmd.ViewerKey {
			m.away = false // a terminal came to show the console
			// It may be a desk: the app answers again once the viewers are known.
			var ask, belt tea.Cmd
			m, ask = m.waitViewers()
			m, belt = m.tellBelt(true)
			return m, tea.Batch(sayAgent(keycmd.MarksSignal(), m.opt), belt, ask, m.watchCmd())
		}
		if string(apc) == homeKey {
			m.away = false
		}
	}
	m = m.scanShows()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
		m.askedBy, m.marked, m.away = m.marked.spend(m.now()), clientMark{}, false
		if _, click := msg.(tea.MouseClickMsg); !click { // a tap ends it once it knows what it hit
			m.machineJumped = false
		}
		m = m.dragDropped(msg)
		if c, ok := msg.(tea.MouseClickMsg); ok && len(m.sayingNow()) > 0 {
			if sc := m.draw(max(m.width, minWidth)); c.Y >= sc.sayY0 && c.Y < sc.sayY1 && c.X >= sc.sayX0 {
				m.saying = nil // a tap on the toasts ends them: the rows under them are hidden
				return m, nil
			}
		}
		if _, wheel := msg.(tea.MouseWheelMsg); m.held == nil && !wheel {
			m.saying = nil // a key ends what was said before it (#450)
			if m.boardShown() {
				m.flash = "" // a key ends the last thing said
			}
		}
	default:
		m.askedBy = ""
	}
	var anchor roomRow
	if _, input := msg.(tea.KeyPressMsg); !input && m.room != nil { // the rows may move under the cursor
		if rows := m.roomRows(m.room.k); m.room.at >= 0 && m.room.at < len(rows) {
			anchor = rows[m.room.at]
		}
	}
	next, cmd := m.update(msg)
	if nm, ok := next.(Model); ok {
		nm = nm.keepRoomRow(m.room, anchor)
		var held tea.Cmd
		nm, held = nm.heldRelease()
		cmd = tea.Batch(cmd, held)
		nm.side = &sideMemo{}                                                                     // the steps after the message read the list and change nothing it is built from
		nm = nm.scanShows().keepView().inDemo().standingNews().sideKeep().chatMarkOn().onChoice() // what reads Sessions' selection reads the board's choice
		again := nm.beltPoll(msg)
		nm, belt := nm.tellBelt(again)
		var zoom tea.Cmd
		nm, zoom = nm.boxZoomed()
		cmd = tea.Batch(cmd, belt, zoom, nm.publishFoot())
		if watch := nm.watchCmd(); watch != nil {
			cmd = tea.Batch(cmd, watch)
		}
		nm.side = nil
		next = nm
	}
	return next, cmd
}

// scanShows starts the box's quiet when it is on top and was not: asked
// just now, or a layer over it closed, or the start screen ended.
func (m Model) scanShows() Model {
	up := m.scanShown()
	if up && !m.scanUp {
		m = m.armScan()
	}
	m.scanUp = up
	return m
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case copyMsg:
		next, cmd := m.tookCopy(msg.Text, msg.Host)
		return next, tea.Batch(cmd, next.recv())
	case hostsMsg:
		next, cmd := m.hostsFrom(msg)
		return next, tea.Batch(cmd, next.recv())
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		m.st = newStyles(m.dark)
	case splashMsg:
		if m.splashing() {
			return m, m.splashCmd()
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.tallW != msg.Width {
			m.tallW, m.tallH = msg.Width, 0
		}
		m.tallH = max(m.tallH, msg.Height)
		return m, m.sizeCmd(msg.Width)
	case shellLookupMsg:
		m.shellLooked(msg)
		return m, nil
	case shellMsg:
		if msg.err != nil {
			return m, m.notice("not opened: " + msg.err.Error())
		}
		if m.shells == nil {
			m.shells = map[string]string{}
		}
		key := shellKey(msg.host, msg.agent)
		m.shells[key] = msg.pane
		if m.shellLive != nil && (msg.host == "" || msg.host == m.opt.Host) {
			m.shellLive[msg.pane] = true
		}
		if m.shellSeen == nil {
			m.shellSeen = map[string]bool{}
		}
		m.shellSeen[key] = true
		m.barMode = "SHELL"
		return m, nil
	case besideMsg:
		var look tea.Cmd
		if msg.framed {
			m.deskFrame = true
			look = m.rememberShells(m.opt.Host, m.homeAll.sessions)
		}
		if msg.notice != "" {
			m.notice(msg.notice)
		}
		if msg.err != nil {
			text := msg.err.Error()
			if !strings.HasPrefix(text, "the desk frame did not open:") {
				text = "the agent pane did not open: " + text
			}
			said := m.sayError(text)
			if msg.pane != "" {
				m.beside = msg.pane
			}
			return m, tea.Batch(said, look)
		}
		m.beside = msg.pane
		return m, tea.Batch(m.sizeCmd(m.width), look)
	case besideSizeMsg:
		m.winW, m.winH = msg.w, msg.h
	case closedMsg:
		return m.closed(msg)
	case deskPollMsg:
		next := m.modePollLoop()
		if !m.deskFrame || m.frameKind != "" {
			return m, next
		}
		return m, tea.Batch(m.watchDeskMode(), next)
	case deskModeMsg:
		m.barMode, m.agentKeys = msg.mode, !msg.list
		if msg.live != nil {
			m.shellLive = msg.live
		}
		var cog tea.Cmd
		if msg.cog != "" {
			cog = m.takeCog(msg.cog)
		}
		if msg.review != "" { // the review pane has the keys, so the list pane is not current here
			next, rev := m.takeReview(msg.review)
			return next, tea.Batch(cog, rev)
		}
		if !msg.list {
			return m, cog
		}
		return m, tea.Batch(m.syncListMode(), cog)
	case reviewMsg:
		return m.reviewOpened(msg)
	case boxBackMsg:
		if !m.boxZoom { // the box closed before its zoom landed: give the window back after it
			return m, m.sizeCmd(m.width)
		}
		m.boxBack = msg
	case shownMsg:
		return m.besideShown(msg)
	case previewMsg:
		return m.look(msg)
	case jumpMsg:
		return m.jumpFromDesk(msg)
	case fromConn:
		if msg.conn != m.conn {
			return m, nil
		}
		return m.update(msg.msg)
	case uv.UnknownApcEvent:
		if next, cmd, ok := m.flipAPC(string(msg)); ok {
			return next, cmd
		}
		switch {
		case string(msg) != homeKey:
			return m, nil
		case m.standIn:
			return m.leaveStandIn(), nil
		}
		// Elsewhere the home key goes back as Esc does: what is open
		// closes, a filter clears, then the hosts show (#360).
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	case noticeMsg:
		return m, m.noticeEnded() // the frame drops it, or the next one shows
	case screenMsg:
		return m.screenFrom(cmp.Or(msg.Host, m.opt.Host), msg), m.recv()
	case peerMsg:
		return m.peerUpdate(msg)
	case staleMsg:
		return m, nil // a lost host turns stale: the frame draws it
	case helloMsg:
		m.host = proto.Hello(msg)
		m.host.Tmux = remote.HostTmux(m.host.Tmux)
		if m.olderLocal() {
			// The old service exits; the redial starts this binary.
			m.replaced = true
			m.say(fmt.Sprintf("replacing the service %s with %s…", m.host.Binary, m.opt.Binary))
			return m, tea.Batch(m.send(proto.Act{RecID: "service:replace"}), m.recv())
		}
		m.newer, m.startsAgain = "", false
		if m.newerLocal() {
			// The key first: a phone cuts the end of the line.
			m.startsAgain = m.opt.Restart != nil && filestamp.Changed(m.opt.SelfAt, m.opt.Self)
			again := "quit and reopen"
			if m.startsAgain {
				again = m.keys.main.StartAgain.Help().Key + " start again"
			}
			m.newer = fmt.Sprintf("%s · service %s, console %s", again, m.host.Binary, m.opt.Binary)
		}
		m.mismatch = m.host.Version != proto.Version
		if m.mismatch {
			return m, nil
		}
		next, check := m.checkLogin(m.opt.Host)
		return next, tea.Batch(next.recv(), check)
	case loginMsg:
		return m.loggedIn(msg)
	case urlMsg:
		return m.linkShown(msg)
	case masterMsg:
		return m.masterOpened(msg)
	case stepMsg:
		return m.foundStep(msg)
	case keyMadeMsg:
		return m.keyMade(msg)
	case installedMsg:
		return m.installed(msg)
	case askMsg:
		return m.asked(msg)
	case askGoneMsg:
		return m.askGone(msg)
	case stateMsg:
		first := !m.have
		if m.watchHost == m.opt.Host {
			m.watchHeld = ""
		}
		st := proto.State(msg)
		m.noteChanges(m.opt.Host, st.Sessions, st.Chains) // before the state: a card's column before the change
		m.noteTurnEnds(m.opt.Host, m.homeAll.sessions, !first, st.Sessions)
		var feel tea.Cmd
		if f := feelOf(m.queue, st.Queue); f != "" && !first {
			feel = sayAgent(f, m.opt)
		}
		m.queue = st.Queue
		toast := m.stokerNews(st.Stoker)
		if joined := m.joinNews(st.Chains, st.Sessions); joined != "" {
			toast = joined
		}
		m.stoker, m.stokerServer, m.stokers = st.Stoker, st.StokerServer, st.Stokers
		m.doors, m.updateView = m.shownDoors(st.Doors), st.Update
		if n := m.behindNotice(); n != "" && n != m.behindSaid {
			m.behindSaid = n // once for each release: a key clears it
			m.say(n)
		}
		if news, key := m.updateNews(); news != "" {
			m.recPrefs.Updated = key
			m.say(news)
			_ = m.recPrefs.save(m.opt.StateDir) // not kept: the next console says it again
		}
		m.gap = 0
		if m.answered {
			m.gap = m.now().Sub(m.at)
		}
		m.snap, m.git, m.recs, m.have, m.answered, m.silent, m.at = st.Snapshot, st.Git, st.Recommendations, true, true, false, m.now()
		m.shipReport = st.Ships
		m.holds, m.reasons, m.chains = st.Holds, st.Reasons, st.Chains
		m.memRecovered, m.memOff = st.Recovered, st.RecoverOff
		m.takeKeysAt(m.homeAll.sessions, st)
		m.homeStart, m.reviewNote, m.homeReviews, m.homeRules = st.StartBranch, st.ReviewNote, st.Reviews, st.Proposals
		m.homeUnheld = st.Unheld
		m.agents, m.renames, m.accounts, m.signIns = st.Agents, st.Renames, st.Accounts, st.SignIns
		m.skipped, m.folderLogins = st.AccountsSkipped, st.Logins
		m.lastAccount, m.keptAgent = st.LastAccount, st.LastAgent
		m.deskFrame = m.deskFrame || st.DeskFrame
		m.applySpaceOption()
		cogAct := m.applyCogOption()
		if st.Found != nil {
			m.found = st.Found
			switch {
			case st.Found.Consent != "":
				m.scanAsk = nil // answered, here or at another console
			case !m.scanLater && m.scanAsk == nil:
				m.scanAsk = &scanAsk{}
			}
		}
		if st.Used != nil {
			m.used = *st.Used
		}
		m.homeAll = lists{queue: st.Queue, recs: st.Recommendations, sessions: st.Sessions, orphans: st.Orphans, children: st.Children}
		look := m.rememberShells(m.opt.Host, st.Sessions)
		if from := m.whereFrom(m.opt.Host); st.Found != nil || st.Used != nil || !slices.Equal(from, m.wfrom) {
			m.wrepos, m.wfrom = m.whereRepos(m.opt.Host), from
		}
		m.clones, m.refreshes = st.Clones, st.Refreshes
		m.push, m.off = st.Push, st.Off
		var again, started tea.Cmd
		if m.lost { // the clone acts' answers went with the connection
			again = m.cloneAgain()
		}
		if m.form != nil && m.form.cloning != "" {
			started = m.cloneNews()
		}
		if m.form != nil && m.form.whereList() && !m.form.cloneList() {
			f := *m.form
			m.form = &f
			sel := m.whereSelected().path()
			m.refreshWhere(&f, sel)
		}
		if m.recRun.rec != "" && m.recRun.act == "" && !m.isRec(m.recRun.rec) {
			m.recRun = recRun{} // its rec is gone: a later one with the same id starts fresh
		}
		m.merge()
		m.settle(m.opt.Host)
		if m.lost {
			m.lost, m.backoff, m.flash = false, 0, ""
		}
		m.history.push(m.snap.Machine)
		switch {
		case st.History != nil:
			m.hist = *st.History
		case !first:
			m.hist.Append(history.FromSnapshot(m.snap))
		}
		m.keepSelection()
		m, focus := m.takeFocus(st.Focus)
		var news, order tea.Cmd
		if toast != "" && !first {
			news = m.say(toast)
		}
		m, order = m.queuedOrder(m.opt.Host)
		var talk tea.Cmd
		m, talk = m.roomQueued(m.opt.Host)
		tick := m.waitTick()
		return m, tea.Batch(m.recv(), m.animate(), news, order, talk, feel, focus, again, started, tick, cogAct, look)
	case graphicsMsg:
		return m.graphics(msg)
	case graphicsTickMsg:
		return m.askGraphics(msg)
	case doorRanMsg:
		return m.doorRan(msg)
	case pairOfferMsg:
		return m.offered(msg)
	case pairPollMsg:
		return m.pairPolled()
	case pairFrameMsg:
		if m.pairMoving() {
			return m, pairFrame()
		}
	case animMsg:
		m.animating = false
		return m, m.animate()
	case waitTickMsg:
		m.waitTicking = false
		tick := m.waitTick()
		return m, tick
	case sayEndsMsg:
		m.sayEnded()
	case planTickMsg:
		return m.planTick(msg)
	case resultMsg:
		if strings.HasPrefix(msg.ActID, keyActID) {
			var note tea.Cmd
			why := msg.Err
			if why == "" && len(msg.Skipped) > 0 { // a guard skipped the key: it did not go
				why = msg.Skipped[len(msg.Skipped)-1]
			}
			switch {
			case why != "" && m.boardShown() && !m.viewFull(): // the stand-in says it on its own key line
				if msg.ActID == keyActID+m.peekSentPane { // the answer was not sent: its card takes digits again
					m.peekSent, m.peekSentAsk, m.peekSentPane = 0, "", ""
				}
				note = m.notice(why)
			case why != "":
				m.sayError(why)
			}
			next := m.nextKey()
			return m, tea.Batch(m.recv(), next, note)
		}
		if mm, ok := m.watchRefused(m.watchHost, proto.Result(msg)); ok {
			return mm, mm.recv()
		}
		if m.goneActs[msg.ActID] {
			m.goneActs = maps.Clone(m.goneActs)
			delete(m.goneActs, msg.ActID)
			return m, m.recv()
		}
		if i := m.peerOfAct(msg.ActID); i >= 0 {
			mm, cmd := m.peerResult(i, proto.Result(msg))
			return mm, tea.Batch(mm.recv(), cmd)
		}
		mm, cmd := m.result(proto.Result(msg))
		return mm, tea.Batch(mm.recv(), cmd)
	case lostMsg:
		if m.mismatch || m.quitting || m.redialing || (msg.conn != nil && msg.conn != m.conn) {
			return m, nil
		}
		if m.conn != nil {
			_ = m.conn.Close()
		}
		first := !m.lost
		m.lost, m.silent = true, false
		m = m.roomLost(m.opt.Host).lineLost(m.opt.Host)
		m, notConfirmed := m.actsLost(m.opt.Host)
		if blocking(msg.err) {
			// Trying again cannot help: connecting the host can.
			m.blocked, m.flash = msg.err, ""
			m, peersLost := m.peersLost(msg.err)
			if notConfirmed != "" { // its screen says how to connect; the act's fate is said too
				said := m.sayError(notConfirmed)
				return m, tea.Batch(said, peersLost)
			}
			return m, peersLost
		}
		// Two or more hosts: a short loss shows nothing, as a peer's;
		// from staleAfter the rows and the key line say so.
		var lost []string
		if m.hostCount() == 1 {
			lost = append(lost, "connection lost: "+msg.err.Error())
		}
		if notConfirmed != "" {
			lost = append(lost, notConfirmed)
		}
		if m.batch != nil {
			// Their results went with the connection; a peer's still come.
			var home []string
			for id := range m.batch.ids {
				if !slices.ContainsFunc(m.peers, func(l link) bool { return slices.Contains(l.acts, id) }) {
					home = append(home, id)
				}
			}
			if len(home) == len(m.batch.ids) {
				lost = append(lost, fmt.Sprintf("%d removals have no answer, %s on Git rescans", len(home), m.keys.main.Rename.Help().Key))
				m.batch = nil
			} else {
				m.batchLost(m.nameOf(m.opt.Host), home)
			}
		}
		// The other hosts came through the service: their acts in flight
		// went with it too.
		m, peersLost := m.peersLost(errors.New("the service ended"))
		stale := peersLost
		if first {
			stale = tea.Batch(peersLost, m.staleTick(m.at))
		}
		said := strings.Join(lost, "; ")
		if m.opt.Redial == nil {
			cmd := tea.Batch(stale, m.sayError(said))
			return m, cmd
		}
		m.redialing = true
		m.backoff = redialAfter(m.backoff)
		if m.hostCount() == 1 {
			said += "; trying again in " + m.backoff.String()
		}
		gen := m.opt.Gen
		cmd := tea.Batch(stale, m.sayError(said), tea.Tick(m.backoff, func(time.Time) tea.Msg { return redialMsg{gen} }))
		return m, cmd
	case redialMsg:
		if msg.gen != m.opt.Gen || !m.redialing || m.quitting {
			return m, nil // a tick from a console that was closed
		}
		redial, gen := m.opt.Redial, m.opt.Gen
		return m, func() tea.Msg {
			c, err := redial()
			if err != nil {
				return redialFailed{err, gen}
			}
			return connMsg{c, gen}
		}
	case silentMsg:
		if msg.conn != m.conn || m.answered || m.mismatch {
			return m, nil
		}
		if m.opt.Host != "" {
			m.silent = true
			said := m.sayError(m.opt.Host + " does not answer: run ssh " + m.opt.Host + " matchblox status to see why")
			return m, said
		}
		pid := 0
		if m.opt.Owner != nil {
			pid = m.opt.Owner()
		}
		if pid > 0 {
			m.sayError(fmt.Sprintf("the service (pid %d) does not answer: kill %d, then start matchblox again", pid, pid))
		} else {
			m.sayError("the service does not answer: stop `matchblox serve`, then start matchblox again")
		}
		return m, nil
	case redialFailed:
		if msg.gen != m.opt.Gen {
			return m, nil
		}
		m.redialing = false
		return m.Update(lostMsg{err: msg.err})
	case connectedMsg:
		return m.connected(msg)
	case connMsg:
		if msg.gen != m.opt.Gen || m.quitting {
			_ = msg.conn.Close() // the console that dialed it is gone
			return m, nil
		}
		if m.hostCount() == 1 || m.stale(m.opt.Host) {
			m.say("connected again") // a short loss of two or more hosts showed nothing: its end shows nothing
		}
		m.conn, m.redialing, m.answered, m.silent = msg.conn, false, false, false
		return m, tea.Batch(m.hello(), m.recv(), m.watchSilence())
	case ranMsg:
		if msg.err != nil {
			m.endRec("nav", proto.Result{Err: msg.cmd + ": " + msg.err.Error()})
		} else {
			m.endRec("nav", proto.Result{Ran: [][]string{strings.Fields(msg.cmd)}})
		}
		if errors.Is(msg.err, errNotAttached) || errors.Is(msg.err, errNoClient) {
			said := m.sayError(msg.err.Error())
			return m, said
		}
		if msg.err != nil {
			said := m.sayError("failed: " + msg.cmd + ": " + msg.err.Error())
			return m, said
		}
		var took tea.Cmd
		if msg.jumped != "" {
			m = m.pairJumped(msg.tty, msg.jumped)
			if !m.opt.OutsideTmux { // outside, confirm told the host as the attach began
				took = m.tookOver(cmp.Or(msg.host, m.opt.Host), msg.jumped)
				m.away = msg.alone
			}
		}
		toast := m.say("ran: " + msg.cmd)
		return m, tea.Batch(took, toast)
	case tea.PasteMsg:
		// The ssh prompt, the form and the chat's line take a paste.
		if m.ask != nil {
			return m.askPaste(msg.Content), nil
		}
		if m.focus(tea.KeyPressMsg{}) == layerForm {
			return m.formPaste(msg.Content)
		}
		if m.copyCode != "" && m.boardShown() { // the check's answer, never an agent's
			return m.copyPasted(msg.Content)
		}
		if m.sideActive() && m.focus(tea.KeyPressMsg{}) == layerMain {
			return m.sidePaste(msg.Content)
		}
		return m, nil
	case tea.MouseClickMsg:
		m, touch := m.touchRest()
		next, cmd := m.tap(msg.Mouse())
		return next, tea.Batch(touch, cmd)
	case tea.MouseWheelMsg:
		m, touch := m.touchRest()
		next, cmd := m.wheel(msg.Mouse())
		return next, tea.Batch(touch, cmd)
	case tea.MouseReleaseMsg, tea.MouseMotionMsg, longPressMsg:
		return m.pointer(msg)
	case tea.KeyPressMsg:
		if m.splashing() {
			m.splashDone = true // any key stops the start screen, and does nothing else
			return m, nil
		}
		m.armed = "" // a key between two taps: the next tap shows again
		if m.tab == tabSessions && m.inList() {
			m.listKeyAt = m.now()
		}
		var touch tea.Cmd
		m = m.onChoice() // the touch and the layers act on what the board chose
		// f and n are stoker acts themselves: a touch sent with them would
		// race them on the service.
		if m.pair != nil || m.sheet != nil || m.form != nil || m.searching || m.standIn || !bkey.Matches(msg, m.keys.main.Stoke, m.keys.main.Night) {
			m, touch = m.touchRest()
		}
		f := m.focus(msg)
		armed := m.backArmed
		m.backArmed = time.Time{}
		if m.standIn && f == layerMain && m.viewBacks(msg, armed) {
			return m.leaveStandIn(), touch
		}
		// ctrl+c quits from every layer but a question, where any key but
		// its answers cancels, and the stand-in, which sends it to the agent.
		standIn := m.standIn && f == layerMain
		if f != layerAsk && f != layerHeld && f != layerPending && !standIn && bkey.Matches(msg, m.keys.global.Quit) {
			next, cmd := m.quit()
			if f == layerMain {
				next, cmd = stokerSeen(next, cmd) // as every key of the tabs
			}
			return next, tea.Batch(touch, cmd)
		}
		next, cmd := m.press(f, msg)
		if nm, ok := next.(Model); ok {
			cmd = tea.Batch(cmd, nm.syncDeskMode())
			next = nm
		}
		return next, tea.Batch(touch, cmd)
	}
	return m, nil
}

// result ends the act r answers. The caller reads the next message of the
// conn r came on.
func (m Model) result(r proto.Result) (Model, tea.Cmd) {
	if mm, ok := m.accountResult(r); ok {
		return mm, nil
	}
	m.endRec(r.ActID, r)
	if m.settleResult(r) {
		return m, nil
	}
	if mm, cmd, ok := m.lineResult(r); ok {
		return mm, cmd
	}
	if mm, cmd, ok := m.answerResult(r); ok {
		return mm, cmd
	}
	if mm, ok := m.started(r); ok {
		return mm, nil
	}
	if mm, cmd, ok := m.formResult(r); ok {
		return mm, cmd
	}
	if mm, ok := m.scanResult(r); ok {
		return mm, nil
	}
	if mm, cmd, ok := m.roomResult(r); ok {
		return mm, cmd
	}
	if len(r.Recover) > 0 {
		return m, m.notice(m.recovered(r.Recover))
	}
	if mm, ok := m.sheetResult(r); ok {
		if r.Err == "" && mm.sheet == nil {
			toast := mm.say("the order is on")
			return mm, toast
		}
		return mm, nil
	}
	if r.ActID != "" && r.ActID == m.jumpAfter.act {
		return m.switched(r)
	}
	mm, cmd, ok := m.updated(r)
	if ok {
		return mm, cmd
	}
	m = mm // a failed install lets go of its act
	if r.ActID != "" && r.ActID == m.hostAct {
		say := m.say
		if r.Err != "" {
			say = m.sayError
		}
		said := say(m.hostUpdated(r))
		m.hostAct = ""
		return m, said
	}
	if m.tally(r) {
		return m, nil
	}
	if text := describe(r); text != "" && r.Err == "" && len(r.Skipped) == 0 {
		toast := m.say(tilde(text))
		return m, toast
	} else if text != "" && r.Err != "" {
		said := m.sayError(tilde(text))
		return m, said
	} else if text != "" {
		said := m.say(tilde(text))
		return m, said
	}
	return m, nil
}

// recoverID is the service's act that reopens the conversations of the
// recovery record (service.RecoverID).
const recoverID = "recover"

// recovered is the notice of a recover act's rows: what recover did with
// each one, by the name of the list's row that waits with its
// conversation (recover's own name is the record's tmux session). A row
// that cannot reopen gives recover's own why, which names the fix.
func (m Model) recovered(rows []proto.Recovered) string {
	named := maps.Clone(m.reopening)
	if named == nil {
		named = map[string]string{}
	}
	_, waits := m.waitingByHost()
	for _, ws := range waits {
		for _, w := range ws {
			named[w.Conversation] = w.Name
		}
	}
	var said []string
	for _, r := range rows {
		name := cmp.Or(named[r.Conversation], r.Name)
		switch r.State {
		case proto.RecoverReopened:
			said = append(said, name+" reopened")
		case proto.RecoverCannot:
			said = append(said, name+" not reopened: "+r.Why)
		default:
			said = append(said, name+" is "+r.State)
		}
	}
	return strings.Join(said, " · ")
}

// focusWait is how long a focus waits for the phone's tmux client to
// attach: the gate sends the act before it runs the console.
var focusWait = 10 * time.Second

// focusGone is what a focus on a session that ended says.
const focusGone = "That session ended."

// takeFocus opens the session a tap on the island or a buzz asked for, once
// for each focus the service sends, on Sessions: its pane on the phone's own
// tmux client. A form, sheet, pair page or take-over keeps the keys: what the
// person types there is not thrown away, nor sent to another agent. Only
// the console the focus names takes it, the phone's own (#486); a focus
// that names none (an older gate's) is the first console's.
func (m Model) takeFocus(f *proto.Focus) (Model, tea.Cmd) {
	if f == nil || f.At.Equal(m.focusAt) || m.consoleSession() != cmp.Or(f.Console, "matchblox") {
		return m, nil
	}
	m.focusAt = f.At
	var s sample.Session
	found := false
	for _, x := range m.snap.Sessions {
		if x.Host != m.opt.Host {
			continue // the focus is the home host's
		}
		if f.SessionID != "" && x.SessionID == f.SessionID || f.SessionID == "" && f.Pane != "" && x.Pane == f.Pane {
			s, found = x, true
			break
		}
	}
	busy := m.pair.owns() || m.sheet != nil || m.form != nil || m.held != nil
	if f.Gone || !found {
		if !busy {
			m.setTab(tabSessions)
			m.pending = nil
		}
		said := m.say(focusGone)
		return m, said
	}
	if busy {
		return m, nil
	}
	m.setTab(tabSessions)
	m.pending = nil
	m.doorPick, m.recPick, m.blockedPick, m.chose, m.selPID, m.selHost = "", "", 0, true, s.PID, s.Host
	if m.boardShown() {
		m.chooseRow(s)
	}
	if s.Pane == "" {
		return m, nil // outside tmux: no pane to open
	}
	// Only the phone's client moves, into a session of its own (FocusArgv),
	// and only on this console's own tmux: a console of another host (over
	// ssh) or outside tmux never moves a terminal for a tap on the phone.
	if m.opt.Host != "" || m.opt.OutsideTmux || !remote.ClientTTY(f.Client) {
		return m, nil
	}
	return m, m.focusJump(f.Client, s.Pane)
}

// consoleSession is the console's own tmux session: the way back from an
// agent this console opens comes to it. A console with none known (one run
// in place) names the first console's, as the way back did before.
func (m Model) consoleSession() string { return cmp.Or(m.opt.HomeSession, "matchblox") }

// clients is how this console reads the clients of its tmux server.
func (m Model) clients() func() ([]string, error) {
	if m.opt.Clients != nil {
		return m.opt.Clients
	}
	return tmuxClients
}

// tmuxClients are the ttys of the clients of this console's tmux server.
func tmuxClients() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := mux.Tmux{}.Output(ctx, "list-clients", "-F", "#{client_tty}")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// focusJump waits up to focusWait for the client on tty to attach to this
// console's tmux, then moves it to pane. As every jump of this machine's
// tmux, it names the pane's agent first, once the client is there to hear
// it. A client that never comes is not this console's: nothing moves.
func (m Model) focusJump(tty, pane string) tea.Cmd {
	clients, read, run := m.clients(), m.readClients(), m.opt.Run
	agent := m.agentOfPane(pane)
	say, mark, at, back := sayAgent(keycmd.PaneSignal(agent, pane), m.opt), paneMark(pane, agent), m.now(), m.consoleSession()
	return func() tea.Msg {
		argv := remote.FocusArgv(tty, pane, at, back)
		if !remote.FocusAllowed(argv) {
			return nil
		}
		for deadline := time.Now().Add(focusWait); ; time.Sleep(100 * time.Millisecond) {
			if ttys, err := clients(); err == nil && slices.Contains(ttys, tty) {
				break
			}
			if time.Now().After(deadline) {
				return nil
			}
		}
		jump := func() tea.Msg {
			if mark != nil {
				_ = run(mark) // the mark only names the agent: the jump goes without it
			}
			// The toast names the move, not the session the phone gets for it.
			err := run(argv)
			cs, _ := read()
			return ranMsg{cmd: "tmux switch-client -c " + tty + " -t " + pane, err: err, jumped: pane, tty: tty, watched: err == nil && othersHere(cs, tty), alone: err == nil && cs != nil && !othersHere(cs, tty)}
		}
		return tea.Sequence(say, jump)()
	}
}

// olderLocal tells if the local service should give way to this console:
// an older wire, or another build, unless the service runs a newer
// release. Once only, so two consoles of two versions do not replace each
// other forever.
func (m Model) olderLocal() bool {
	if !m.opt.Local || m.replaced || m.opt.Redial == nil {
		return false
	}
	return m.host.Version < proto.Version || (m.opt.Binary != "dev" && m.host.Binary != m.opt.Binary && !m.newerLocal())
}

// newerLocal tells if the local service runs a newer release than this
// console: the console starts again on it, and never puts its own back.
func (m Model) newerLocal() bool {
	return m.opt.Local && releases(m.host.Binary, m.opt.Binary) && release.Compare(m.host.Binary, m.opt.Binary) > 0
}

// releases tells if both builds are releases: a build from a checkout
// (dev, or the version Go made up for a commit) has no place in the order.
func releases(a, b string) bool {
	isRelease := func(v string) bool { return release.IsRelease(v) && !release.IsPseudo(v) }
	return isRelease(a) && isRelease(b)
}

// reopen is what a console that cannot start again asks of the person.
const reopen = "quit and open matchblox again"

// updated takes the result of this console's own update: a good install
// over this console's binary starts it again; otherwise the person does.
func (m Model) updated(r proto.Result) (Model, tea.Cmd, bool) {
	if r.ActID == "" || r.ActID != m.updateAct {
		return m, nil, false
	}
	tag, selfAt := m.updateTag, m.selfAt
	m.updateAct, m.updateTag, m.selfAt = "", "", nil
	if r.Err != "" || len(r.Ran) == 0 {
		return m, nil, false
	}
	if m.opt.Restart != nil && filestamp.Changed(selfAt, m.opt.Self) {
		mm, cmd := m.startAgain()
		return mm, cmd, true
	}
	m.say("updated to " + tag + " · " + reopen)
	return m, nil, true
}

// startAgain ends the program so that main runs this binary again
// (Restart), on a terminal Bubble Tea has given back.
func (m Model) startAgain() (Model, tea.Cmd) {
	if m.opt.Restart == nil {
		return m, nil
	}
	next, cmd := m.quit()
	nm := next.(Model)
	nm.restarting = true
	return nm, cmd
}

// Restart runs this binary again when the console ended to start again;
// otherwise it does nothing.
func (m Model) Restart() error {
	if !m.restarting || m.opt.Restart == nil {
		return nil
	}
	return m.opt.Restart()
}

func describe(r proto.Result) string {
	var parts []string
	if len(r.Ran) > 0 {
		cmd := strings.Join(r.Ran[0], " ")
		if n := len(r.Ran); n > 1 {
			cmd += fmt.Sprintf("  (+%d more)", n-1)
		}
		parts = append(parts, "ran: "+cmd)
	}
	if len(r.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("skipped %d: %s", len(r.Skipped), r.Skipped[len(r.Skipped)-1]))
	}
	if r.Err != "" {
		parts = append(parts, "failed: "+r.Err)
	}
	return strings.Join(parts, "; ")
}

// keyed is a key a tap on a key hint presses: it reaches the layers under
// the overlays, as a key does.
func (m Model) keyed(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m = m.onChoice()
	return m.press(m.under(k), k)
}

// press gives k to the layer f, the one focus chose. A layer under the
// overlays marks the stoker's steps seen when the tab shows them.
func (m Model) press(f layerID, k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if !bkey.Matches(k, m.keys.main.Grant) {
		m.goArmed = paneKey{} // any other key disarms an armed go
	}
	var next tea.Model = m
	var cmd tea.Cmd
	switch f {
	case layerAsk:
		next, cmd = m.askKey(k)
	case layerPair:
		next, cmd = m.pairKey(k)
	case layerPairStripEsc:
		next = m.closePairPage("")
	case layerSheet:
		next, cmd = m.sheetKey(k)
	case layerForm:
		next, cmd = m.formKey(k)
	case layerSearch:
		next, cmd = m.search(k)
	case layerHeld:
		next, cmd = m.answerTakeOver(k)
	case layerAccounts:
		next, cmd = m.accountsKey(k)
	case layerScan:
		next, cmd = m.answerScan(k)
	case layerTakeOver:
		m.held, m.heldOn = m.hold(k)
		m.flash = ""
		next = m
	case layerPreview:
		next, _ = m.scrollPreview(k)
	case layerBlocked:
		next, cmd = m.unblock()
	case layerPending:
		next, cmd = m.pendingKey(k)
	case layerMain:
		if m.keySheet != nil {
			next, cmd = m.keySheetKey(k)
			break
		}
		if m.cogSheet != nil {
			next, cmd = m.cogSheetKey(k)
			break
		}
		var took bool
		if next, cmd, took = m.sideKey(k); !took {
			next, cmd = m.key(k)
		}
	}
	if f.underOverlays() {
		return stokerSeen(next, cmd)
	}
	return next, cmd
}

// stokerSeen is a key's result, with the stoker's steps seen when the tab shows them.
func stokerSeen(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	if nm, ok := next.(Model); ok {
		nm, ack := nm.seeStoker()
		return nm, tea.Batch(cmd, ack)
	}
	return next, cmd
}

// unblock is ⏎ on a host that is blocked or speaks another version: a
// changed host key tries again, anything else shows the connect.
func (m Model) unblock() (tea.Model, tea.Cmd) {
	if errors.Is(m.blocked, remote.ErrHostKeyChanged) {
		return m.tryAgain()
	}
	m.pending = m.connectAction()
	return m, nil
}

// pendingKey answers the action that waits: y runs it, ⏎ a safe one, and
// any other key cancels.
func (m Model) pendingKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	a := *m.pending
	m.pending = nil
	yes := bkey.Matches(k, m.keys.confirm.Yes)
	if a.climb != nil && !yes {
		return m.declined(*a.climb, bkey.Matches(k, m.keys.main.Back))
	}
	if yes && a.again != "" {
		// It works or waits for you: one more y, said plainly.
		a.say, a.again, a.text = a.again, "", killAnyway
		if a.againText != "" {
			a.text = a.againText
		}
		m.pending = &a
		return m, nil
	}
	// A destructive action needs a typed y; Enter alone is not consent.
	if yes || (bkey.Matches(k, m.keys.confirm.Enter) && !a.destructive) {
		return m.confirm(a)
	}
	said := m.say("cancelled: " + a.String())
	return m, said
}

// key is k on the tabs, with nothing on top.
func (m Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	mk := m.keys.main
	if bkey.Matches(k, mk.Back) && m.waiting() {
		return m, m.switchNow()
	}
	if m.standIn {
		return m.standInKey(k)
	}
	if m.tab == tabStoker && bkey.Matches(k, mk.WasInto) { // a went into a failed step's session
		return m, m.once("into", mk.Jump.Help().Key+" goes into a failed step's session now.", "")
	}
	if m.room != nil && m.boardShown() && !bkey.Matches(k, mk.NextTab, mk.PrevTab) { // off the board the room only filters it
		m.flash = ""
		return m.roomKey(k)
	}
	m.flash = ""
	if s, ok := m.selectedSession(); ok && bkey.Matches(k, mk.Second, mk.Rename, mk.Switch, mk.Park, mk.MemRecover) {
		if u, head := m.headRow(s); head { // its agent is the stoker's, not a session of the builder's
			said := m.sayError("the stoker of chain " + u.Name + " is no session: " + m.quitStokerWhere())
			return m, said
		}
	}
	switch {
	case bkey.Matches(k, mk.StartAgain) && m.newer != "" && m.startsAgain:
		return m.startAgain()
	case bkey.Matches(k, mk.Stoker):
		return m.openStoker(), nil
	case bkey.Matches(k, mk.Quit):
		return m.quit()
	case bkey.Matches(k, mk.NextTab, mk.PrevTab):
		if m.deskFrame { // the four-pane desk has no Machine tab
			return m, nil
		}
		step := 1
		if bkey.Matches(k, mk.PrevTab) {
			step = len(tabNames) - 1
		}
		m.setTab((m.openTab() + step) % len(tabNames))
	case bkey.Matches(k, mk.Search):
		m.searching, m.filter = true, ""
		m.refresh()
	case bkey.Matches(k, mk.Back):
		if m.filter != "" {
			m.filter = ""
			m.refresh()
		} else if m.opt.Layered && !m.shows() { // no host answered: the way back; else esc stays
			return m, func() tea.Msg { return layerMsg{} }
		} else {
			m = m.backToMachine() // a view of Machine: back to its row
		}
	case bkey.Matches(k, mk.Sort):
		if m.tab == tabPanes {
			m.sortOn((m.paneSort.col + 1) % len(paneCols))
		}
	case bkey.Matches(k, mk.Park):
		if s, ok := m.selectedSession(); ok {
			if s.Pane == "" {
				m.sayError(s.Name + " is outside tmux: nothing to park")
				break
			}
			if why := m.refusal(s.Host); why != "" {
				m.sayError(why)
				break
			}
			_, held := m.holdOf(s)
			id, cmd := m.sendToID(s.Host, proto.Act{RecID: "park:" + s.Pane})
			m.expect(id, actPark, s, "", !held)
			return m.pairActed(action{rec: "park:" + s.Pane, host: s.Host}), cmd
		}
	case bkey.Matches(k, mk.MemRecover):
		if s, ok := m.selectedSession(); ok {
			if s.Pane == "" {
				m.sayError(s.Name + " is outside tmux: matchblox does not recover it")
				break
			}
			if why := m.refusal(s.Host); why != "" {
				m.sayError(why)
				break
			}
			rec := "memrecover:" + s.Pane
			id, cmd := m.sendToID(s.Host, proto.Act{RecID: rec})
			m.expect(id, actMemRecover, s, "", !m.recoverOff(s))
			return m.pairActed(action{rec: rec, host: s.Host}), cmd
		}
	case bkey.Matches(k, m.keys.accounts.Open) && m.tab == tabMachine:
		return m.openAccounts(), nil
	case bkey.Matches(k, mk.Mark):
		if m.tab == tabGit {
			m.mark()
		}
	case bkey.Matches(k, mk.Exited):
		if m.tab == tabSessions {
			m.showExited = !m.showExited
		}
	case bkey.Matches(k, mk.MarkSafe):
		if m.tab == tabGit {
			m.markAllSafe()
		}
	case bkey.Matches(k, mk.QuitAgent):
		if u, ok := m.selectedUnit(); ok && m.tab == tabStoker {
			return m.quitUnit(u)
		}
		if m.tab == tabStoker {
			return m.quitAgent()
		}
	case bkey.Matches(k, mk.Up):
		m.move(-1)
	case bkey.Matches(k, mk.Down):
		m.move(1)
	case bkey.Matches(k, mk.Open):
		switch m.tab {
		case tabStoker:
			if r, ok := m.stokerSelected(); ok && r.kind == rowAgent {
				return m.openAgent()
			}
			if u, ok := m.selectedUnit(); ok {
				return m.openUnit(u)
			}
			m.showCommand()
			return m, nil
		}
		if b, ok := m.selectedBlocked(); ok {
			return m.unblockHost(b)
		}
		if _, ok := m.selectedHostRow(); ok && m.tab == tabMachine {
			return m.openHosts()
		}
		if v, ok := m.selectedMachineView(); ok && m.tab == tabMachine {
			return m.openView(v), nil
		}
		if h, ok := m.selectedMachine(); ok && m.tab == tabMachine {
			return m.enterMachine(h), nil
		}
		if s, ok := m.selectedSession(); ok {
			if u, head := m.headRow(s); head { // a chain's head opens its room
				return m.openRoom(chainKey{s.Host, u.Chain}), nil
			}
		}
		if s, ok := m.selectedSession(); ok && s.Host == m.opt.Host {
			return m.intoSelected()
		}
		if a := m.primary(); a != nil && a.pair {
			return m.openPairDoor()
		}
		m.pending, m.previewTop = m.primary(), 0
		m.refuse()
	case bkey.Matches(k, mk.Second):
		m.pending = m.secondary()
		m.refuse()
	case bkey.Matches(k, mk.New):
		return m.openNew()
	case bkey.Matches(k, mk.Switch):
		if m.tab == tabSessions {
			return m.openSwitch()
		}
	case bkey.Matches(k, mk.Grant):
		if m.tab == tabStoker {
			return m.grantStep()
		}
	case bkey.Matches(k, mk.Jump):
		if m.tab == tabStoker {
			return m.stokerInto()
		}
		if s, ok := m.selectedSession(); ok {
			if u, head := m.headRow(s); head {
				return m.headAct(s, u)
			}
		}
		return m.intoSelected()
	case bkey.Matches(k, mk.StokeChain):
		if m.tab == tabSessions {
			return m.stokeChain()
		}
	case bkey.Matches(k, mk.Dismiss):
		if m.tab == tabSessions {
			m.dismissRec()
		}
	case bkey.Matches(k, mk.Stoke):
		return m.stokerKey(false)
	case bkey.Matches(k, mk.Night):
		return m.stokerKey(true)
	case bkey.Matches(k, mk.Order):
		return m.orderKey()
	case bkey.Matches(k, m.keys.room.Flip):
		return m.flipHere()
	case bkey.Matches(k, mk.Rename):
		if m.tab == tabSessions {
			return m.openRename()
		}
		if m.tab == tabGit {
			return m.rescan()
		}
	}
	return m, nil
}

// refuse drops the pending act when its host cannot take it, and says why.
func (m *Model) refuse() {
	a := m.pending
	if a == nil || a.rec == "" || a.nav || a.remote || a.term || a.local != nil {
		return
	}
	if why := m.refusal(m.hostOf(*a)); why != "" {
		m.pending = nil
		m.sayError(why)
	}
}

// confirm runs an action the person consented to: a Nav step here, any
// other on the service. Inside tmux a jump tells its host that the person
// took the session over once it went (ranMsg). Outside, the attach returns
// only when they leave the pane, so the host hears it as the jump starts.
func (m Model) confirm(a action) (tea.Model, tea.Cmd) {
	if !a.nav || a.pane == "" || !m.opt.OutsideTmux {
		return m.confirmed(a)
	}
	took := m.tookOver(m.hostOf(a), a.pane)
	next, cmd := m.confirmed(a)
	return next, tea.Batch(took, cmd)
}

func (m Model) confirmed(a action) (tea.Model, tea.Cmd) {
	if m.opt.Demo != "" && a.leavesTheDemo() {
		said := m.say(m.opt.Demo)
		return m, said
	}
	if a.climb != nil {
		return m.climbed(*a.climb)
	}
	if a.local != nil {
		next, msg := a.local(m)
		next.say(msg)
		return next, nil
	}
	if a.remote {
		if a.nav {
			return m.jumpAfterLogin(a)
		}
		return m.onHost(a)
	}
	host := m.hostOf(a)
	if (a.nav || a.attach) && host != "" {
		// A tmux move of a host names the host's panes: here it would move
		// this machine's tmux. Only a jump (remote) goes there.
		said := m.sayError("refused: a tmux move on " + host + " never runs on this machine")
		return m, said
	}
	if len(a.batch) > 0 {
		if why := m.batchRefusal(a); why != "" {
			said := m.sayError(why)
			return m, said
		}
		return m.sendBatch(a)
	}
	if a.attach {
		return m, m.attach(a)
	}
	if a.term {
		return m.runDoor(a)
	}
	if a.nav {
		m.startRec(a, "nav")
		return m, m.signalled(a, m.intoCmd(a))
	}
	if why := m.refusal(host); why != "" {
		said := m.sayError(why)
		return m, said
	}
	if host == m.opt.Host && (m.conn == nil || m.lost) {
		said := m.sayError("not sent, no connection: " + a.String())
		return m, said
	}
	confirm := ""
	if a.destructive {
		confirm = "y"
	}
	m.say("sent: " + a.String())
	id, cmd := m.sendToID(host, proto.Act{RecID: a.rec, Which: a.which, Confirm: confirm, Text: a.text})
	m.startRec(a, "a"+strconv.Itoa(m.acts))
	if pane, ok := strings.CutPrefix(a.rec, "kill:"); ok {
		if s, ok := m.sessionAt(host, pane); ok {
			m.expect(id, actKill, s, "", false)
		}
	}
	if pane, ok := strings.CutPrefix(a.rec, "switch:"); ok {
		m.jumpAfter = switchSent{act: "a" + strconv.Itoa(m.acts), host: a.host, pane: pane, done: a.done, tty: a.tty, agent: a.paneAgent}
	}
	if a.rec == "door:"+doors.Update && a.which == "primary" && m.opt.Local && host == m.opt.Host {
		m.updateAct, m.updateTag, m.selfAt = "a"+strconv.Itoa(m.acts), a.text, filestamp.Of(m.opt.Self)
	}
	if a.agent != "" {
		m.startAfter.act, m.startAfter.agent, m.startAfter.done = "a"+strconv.Itoa(m.acts), a.agent, a.done
	}
	return m.pairActed(a), cmd
}

// started takes the result of a start on a new account: one that ran sets
// the last agent and says where to sign in, with the notes of what its
// account shared or skipped; one that did not leaves the last agent as it
// was and goes on to the result's usual words (false).
func (m Model) started(r proto.Result) (Model, bool) {
	if r.ActID == "" || r.ActID != m.startAfter.act {
		return m, false
	}
	a := m.startAfter
	m.startAfter.act, m.startAfter.agent, m.startAfter.done = "", "", ""
	notes, ran := proto.StartNotes(r)
	if r.Err != "" || len(r.Ran) == 0 || len(r.Skipped) > 0 && !ran {
		return m, false
	}
	m.lastAgent = a.agent
	said := a.done
	if len(notes) > 0 {
		said += "; " + strings.Join(notes, "; ")
	}
	m.say(said)
	return m, true
}

// switchSent is a switch this console sent: the pane to jump to when it
// runs, and whether esc sent its switch now.
type switchSent struct {
	act, host, pane, done, tty, agent string
	now                               bool
}

// switched takes the result of a switch: one that ran jumps to its pane,
// one that did not says why.
func (m Model) switched(r proto.Result) (Model, tea.Cmd) {
	j := m.jumpAfter
	m.jumpAfter = switchSent{}
	// A switch with notes on what its account shared or skipped ran.
	notes, ran := proto.StartNotes(r)
	switch {
	case r.Err != "":
		said := m.sayError(tilde(r.Err))
		return m, said
	case len(r.Skipped) > 0 && !ran:
		said := m.sayError(tilde(r.Skipped[len(r.Skipped)-1]))
		return m, said
	}
	m.flash = ""
	if r.StartedIn != "" {
		j.done += " in " + r.StartedIn
	}
	if m.opt.Demo != "" { // the switch ran: only the jump into its pane cannot
		said := m.say(j.done)
		return m, said
	}
	m.askedBy = j.tty // the jump moves the client that asked for the switch
	a := m.forHost(j.host, m.jumpOn(j.host, j.pane))
	a.paneAgent = j.agent
	next, jump := m.confirm(*a)
	nm := next.(Model)
	say := []string{j.done}
	if ran {
		say = append(say, notes...)
	}
	if nm.flash != "" { // the jump refused, or waits for its host's login
		say = append(say, nm.flash)
	}
	nm.say(strings.Join(say, "; "))
	return nm, jump
}

var errNavRefused = errors.New("refused: only tmux switch-client, new-window and the stoker's popup run in the console")

func runNav(a action, run func([]string) error) ranMsg {
	for _, step := range a.steps {
		if !remote.NavAllowed(step) && !remote.PopupAllowed(step) {
			return ranMsg{cmd: strings.Join(step, " "), err: errNavRefused}
		}
	}
	for _, step := range a.steps {
		if err := run(step); err != nil {
			return ranMsg{cmd: strings.Join(step, " "), err: err}
		}
	}
	return ranMsg{cmd: a.String(), jumped: a.pane}
}

// jump goes to a pane: inside tmux the client switches to it; outside, the
// console gives the terminal to `tmux attach` and comes back after it.
func (m Model) jump(pane string) *action {
	mx := m.multiplexer()
	if m.opt.OutsideTmux {
		return &action{label: "attach", nav: true, attach: true, pane: pane,
			steps: append(mx.Focus(pane), mx.Attach(pane))}
	}
	return &action{label: "jump", nav: true, pane: pane, tty: m.askedBy, asker: true, steps: [][]string{mx.SwitchClient(pane)}}
}

// jumpOn is jump to a pane of host.
func (m Model) jumpOn(host, pane string) *action {
	a := m.jump(pane)
	a.host = host
	return a
}

// attach runs the moves, then gives the terminal to the last step.
func (m Model) attach(a action) tea.Cmd {
	for _, step := range a.steps {
		if !remote.NavAllowed(step) {
			return func() tea.Msg {
				return ranMsg{cmd: strings.Join(step, " "), err: fmt.Errorf("refused: only tmux moves run in the console")}
			}
		}
	}
	moves, last := a.steps[:len(a.steps)-1], a.steps[len(a.steps)-1]
	if r := runNav(action{steps: moves}, m.opt.Run); r.err != nil {
		return func() tea.Msg { return r }
	}
	return m.exec(last, func(err error) tea.Msg { // argv checked by remote.NavAllowed
		return ranMsg{cmd: strings.Join(last, " "), err: err, jumped: a.pane}
	})
}

func clampMove(i, d, n int) int { return min(max(i+d, 0), max(n-1, 0)) }

func (m *Model) move(d int) {
	if n := m.rowCount(); n > 0 {
		m.selectRow(clampMove(m.rowIndex(), d, n))
	}
}

// selIndex is the selected session: the one picked, followed by its PID
// across re-sorts; before one is picked, the first that waits.
func (m Model) selIndex() int {
	if !m.chose {
		if i := m.firstWaiting(); i >= 0 {
			return i
		}
	}
	for i, s := range m.snap.Sessions {
		if s.PID == m.selPID && s.Host == m.selHost {
			return i
		}
	}
	return 0
}

func (m Model) selected() (sample.Session, bool) {
	if len(m.snap.Sessions) == 0 {
		return sample.Session{}, false
	}
	return m.snap.Sessions[m.selIndex()], true
}

// keepSelection follows the selected session by host and PID across re-sorts.
func (m *Model) keepSelection() {
	if s, ok := m.selected(); ok {
		m.selPID, m.selHost = s.PID, s.Host
	}
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion // a tap on a phone selects and acts
	return v
}

// nextAfter chooses, after the stand-in of the selected session's pane,
// the next session that waits, else the next idle one. A jump into a real
// pane keeps the choice: the key line says the way back to its chat.
func (m Model) nextAfter(pane string) Model {
	if s, ok := m.selectedSession(); !ok || s.Pane != pane {
		return m
	}
	ss := m.snap.Sessions
	at := m.selIndex()
	for _, want := range []func(sample.Session) bool{
		func(s sample.Session) bool { return m.groupOf(s) == groupWaits },
		func(s sample.Session) bool { return s.Age() == "idle" },
	} {
		for k := 1; k < len(ss); k++ {
			if s := ss[(at+k)%len(ss)]; want(s) {
				m.blockedPick, m.chose, m.selPID, m.selHost = 0, true, s.PID, s.Host
				if m.sideActive() {
					m.chooseRow(s)
				}
				return m
			}
		}
	}
	return m
}
