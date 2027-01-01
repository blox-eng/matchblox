// Package service owns every loop, the state and the event stream. Consoles
// connect to it and draw what it sends; one service samples the machine
// once, however many consoles watch.
package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/blox-eng/matchblox/internal/actions"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/chat"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/engage"
	"github.com/blox-eng/matchblox/internal/filestamp"
	"github.com/blox-eng/matchblox/internal/gitremote"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/idle"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/memkill"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/messages"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/numbers"
	"github.com/blox-eng/matchblox/internal/panestream"
	"github.com/blox-eng/matchblox/internal/place"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
	"github.com/blox-eng/matchblox/internal/transport"
)

// GitSource scans the repositories the given session directories belong to.
type GitSource func(sessionCwds []string) gitscan.Report

// ShipsSource reads the pull requests the sessions drive: their
// transcripts' new bytes, and GitHub when a poll is due. ctx ends with the
// service: a scan in flight stops with it.
type ShipsSource func(ctx context.Context, sessions []sample.Session, git *gitscan.Report) ships.Report

// shipsEvery is how often the transcripts are read for new evidence; the
// source reads GitHub at its own, slower cadence.
const shipsEvery = 15 * time.Second

// ErrReplaced means the binary on disk changed. The service stops so that
// the next console starts the new one.
var ErrReplaced = errors.New("service: replaced by a newer binary")

// ErrSocketGone means the socket file was removed or replaced. A console
// that cannot find this service starts another, so this one stops.
var ErrSocketGone = errors.New("service: the socket file is gone")

var errRequestPanicked = errors.New("service: a request stopped on an error")

type Service struct {
	// Actions runs confirmed steps. New sets Check and Idle.
	Actions actions.Runner
	retry   retryState // the retries of blocked calls (#609)
	// StatePath gets the state file for `status` without a socket. Empty: none.
	StatePath string
	// HistoryLog gets one row every history.Every. Empty: none.
	HistoryLog string
	// HistorySources are other CSV files to chart.
	HistorySources []string
	// AlertHook runs with the title and evidence of each new alert.
	AlertHook []string
	// Binary is the version in the hello.
	Binary string
	// Host is the host name in the hello. Empty: os.Hostname().
	Host string
	// Spool holds the hook events sent while no service ran; Run reads and
	// empties it at start. Empty: none.
	Spool string
	// Exe is the path matchblox was started by, checked every ExeEvery with
	// the socket file; Serve stops when either changes. Empty Exe: no check.
	Exe      string
	ExeEvery time.Duration
	// HoldExe is the matchblox a match's hook forwarders run. Empty: Exe.
	HoldExe string
	// ExeAt is Exe as the process started on it. Nil: the watch's first look
	// stands for it, so a binary replaced before that look is the one it
	// knows.
	ExeAt os.FileInfo
	// watching closes once Serve's watch has taken its first look at Exe
	// and the socket (Watching).
	watching     chan struct{}
	watchingOnce sync.Once
	// runDone closes when the Run that Serve started returns.
	runDone chan struct{}
	// Home is the builder's home directory, where the accounts live. Empty:
	// os.UserHomeDir().
	Home string
	// phoneKey keys the phone tokens of this host; phoneToken makes it once.
	phoneKey     []byte
	phoneKeyOnce sync.Once
	// GOOS is the system the codex socket check is for. Empty: runtime.GOOS.
	GOOS string
	// Setup is the machine the doors are for. Nil: no doors (fixtures).
	Setup *setup.Env
	// Stoker keeps the stoker mode and its steps. Nil: no stoker.
	Stoker *stoker.Store
	// Holds are the parked and stoker-held sessions. Nil: none kept.
	Holds *holds.Store
	// Numbers gives each session its number. Nil: no numbers.
	Numbers *numbers.Store
	// Use is the record of the person's use of each session: the list's
	// order inside a group. Nil: no use is counted.
	Use *engage.Store
	// Place keeps the person's own order of sessions; nil: the order by
	// hand is off.
	Place *place.Store
	// ShipsSoon has the next reading of the ships ask GitHub again; nil: it
	// asks when its own time comes.
	ShipsSoon func()
	// GHLog reads the log of a GitHub Actions job of repo; nil: none is
	// read.
	GHLog func(ctx context.Context, repo string, job int64) ([]byte, error)
	// MergeQ keeps which sessions wait to merge; nil: no queue is kept.
	MergeQ *mergeq.Store
	// Segments keeps each session's matchblox name and its run of agents;
	// nil: names follow the agents.
	Segments *segments.Store
	// Recovery is the record of the agents on the builder's tmux server,
	// for matchblox recover (#215). Nil: none kept.
	Recovery *recovery.Store
	// Cgroup reads a process's cgroup path, for the unit an entry of
	// Recovery keeps. Nil: /proc.
	Cgroup func(pid int) string
	// MemKill reads why an agent ended, and its Run runs systemctl too.
	// Zero: the host's logs.
	MemKill memkill.Reader
	// RecoverConf says how an agent the OS killed comes back ([recover]).
	RecoverConf config.Recover
	// Kills are the memory kills of each conversation in the last hour.
	// Nil: kept in memory.
	Kills *KillLog
	// MemOff are the conversations whose memory recover the builder turned
	// off with b. Nil: kept in memory once b is pressed.
	MemOff *MemOff
	// NightEnds is when a night turns the stoker off ("07:00").
	NightEnds string
	// StokerServer is the tmux server (-L) matchblox keeps the stoker agent
	// on, in the session sample.StokerSession: an act sent from one of its
	// panes is the stoker's. Empty: no stoker agent (fixtures).
	StokerServer string
	// StokerAgent is the command the stoker agent runs ([stoker] agent).
	StokerAgent string
	// LookPath finds a command on PATH. Nil: exec.LookPath.
	LookPath func(string) (string, error)
	// ConfigPath is the config file the service was started with: the
	// review scan, learn and each match's hold read it. Empty:
	// config.Path().
	ConfigPath string
	// LearnRun runs the agent CLI headless, with stdin, for the rules a
	// sent review proposes (RunHeadless). Nil: no rule is learned.
	LearnRun    func(ctx context.Context, argv []string, stdin []byte) ([]byte, error)
	learnLog    io.Writer                                                 // where a failed learn is logged. Nil: stderr
	reviewLog   io.Writer                                                 // where a review card that appears or clears is logged. Nil: stderr
	reviewGone  func(dir string) bool                                     // whether no checkout is at dir. Nil: the folder is not on disk
	procStart   func(pid int) (uint64, bool)                              // when pid started. Nil: startOf
	procCwd     func(pid int) (string, bool)                              // the folder pid works in. Nil: cwdOf
	ttyInTmux   func(pid int) bool                                        // whether tmux started pid's terminal's session. Nil: tmuxLeads on /proc
	procs       procfs.Host                                               // reads the processes of a caller. Nil: actions.NewHost
	agents      []string                                                  // the process names of agents
	reviewRecs  recordsOpen                                               // the signed records of passes and pushes
	remotes     remoteHeads                                               // what each remote had when the service last asked it
	remoteEvery time.Duration                                             // how often a remote is asked. 0: remoteEvery
	forgeRun    func(ctx context.Context, args ...string) ([]byte, error) // runs gh for the review. nil: gh itself
	forgeRepo   func(url string) (string, error)                          // the GitHub owner/name of a remote url. nil: githubRepo
	sshG        func(ctx context.Context, args ...string) ([]byte, error) // runs ssh -G for a host alias. nil: ssh itself
	forge       forgeAsks                                                 // when each head's pull requests are asked again
	pushAsks    askSlots                                                  // a slot per push the service judges at once
	remoteWait  time.Duration                                             // how long a push's ask of its remote may take. 0: remoteAskTimeout
	learner     learner                                                   // when each repository last asked the model
	learning    sync.WaitGroup                                            // the asks in flight
	// Ways is the builder's ways file: every brief names it, and its
	// recipes are the launch sheet's chips. Empty: none.
	Ways string
	// OrderSteps is how many messages the stoker agent may send in a run.
	OrderSteps int
	// MaxChains is how many chain stokers may run at once ([stoker]
	// max_chains).
	MaxChains int
	// PeerPane is the tmux pane a CLI that connected runs in, by its pid
	// ("" outside every pane). An act's From is ignored where it is known.
	PeerPane func(pid int) string
	// TTYPane is the tmux pane whose terminal is the controlling terminal
	// of pid ("" for none): the pane of an agent's process that PeerPane
	// cannot place. ok is false when pid has no terminal or it cannot be
	// read. Nil: no terminal is ever read.
	TTYPane func(pid int) (pane string, ok bool)
	// Capture reads the text of panes on the host, for the stoker's guard,
	// with its styles: the guard tells Claude Code's grey suggestion from a
	// draft a person typed.
	Capture func(panes []string) map[string]string
	// KeepPane makes a pane stay when its command ends, or not: a hand
	// off's new agent that ends at once leaves its words on the screen.
	// Nil: no pane is kept.
	KeepPane func(pane string, on bool) error
	// Mux is the multiplexer chains and sends reach panes through. Nil:
	// tmux, through TmuxOut and Capture.
	Mux mux.Mux
	// ScreenOf reads a pane's live screen for a console's view, and if its
	// agent draws on the alternate screen. Nil: Capture, as text, as the
	// demo, the fixtures and the tests have it; only a real tmux sets it.
	ScreenOf func(pane string) (text string, alt, ok bool)
	// PaneMouse tells if the program in a pane reads the mouse in SGR form,
	// and the pane's size. Nil: never.
	PaneMouse func(pane string) (cols, rows int, ok bool)
	// KeysToWorld lets keys: acts reach a pane. Only the demo's World takes
	// them: a person's keys go to an agent in its own pane (#334).
	KeysToWorld bool
	// MarkMatches puts the flip key's mark on the agent panes it samples.
	// Only the real service: a fixture's pane ids name this machine's
	// own panes.
	MarkMatches bool
	// PaneHistory is how many lines of history a pane holds, and its
	// height; CaptureBack reads the pane back lines up from its live
	// screen, with its styles. Nil: a console scrolls no history.
	PaneHistory func(pane string) (history, rows int, ok bool)
	CaptureBack func(pane string, back, rows int) (string, bool)
	// TmuxOut runs a tmux command and returns what it prints: the pane of
	// a session matchblox started. Nil: exec.
	TmuxOut func(argv []string) (string, error)
	// TmuxIn runs a tmux command with stdin: the text of a paste. Nil: exec.
	TmuxIn func(argv []string, stdin string) error
	// IsDir tells if a new session's directory is there. Nil: os.Stat.
	IsDir func(path string) bool
	// WorktreeStep is the step that adds a worktree for a new session's
	// branch, and that worktree. Nil: git reads the repository.
	WorktreeStep func(ctx context.Context, dir, branch string) ([]string, string, error)
	// MatchGit answers a handover's read-only git commands. Nil: git.
	MatchGit func(ctx context.Context, dir string, args ...string) (string, error)
	// WorkGit answers the workspace check's read-only git commands. Nil: git.
	WorkGit func(ctx context.Context, dir string, args ...string) (string, error)
	// ReviewGit answers the review scan's read-only git commands, whose
	// diff can be long. Nil: git.
	ReviewGit gitscan.Runner
	// remoteFileOK lets the service ask a remote that is a local
	// repository: only a test's, whose remotes are folders.
	remoteFileOK bool
	// Activity is the builder's last key in any tmux client: it keeps a
	// stoker that rests resting while they work in a pane.
	Activity func() time.Time
	logins   loginCache // only the sample loop reads it
	// LimitsLog keeps each account's limit readings. Nil: none kept.
	LimitsLog *limits.Store
	// Now is the service's clock for the stoker and the queue. Nil: time.Now.
	Now func() time.Time
	// Ships follows the pull requests sessions drive. Nil: no ships.
	Ships ShipsSource
	// ShipsEvery is how often Ships runs. Zero: shipsEvery.
	ShipsEvery time.Duration
	// Find scans the host from roots, after a yes, never touching skip.
	// named are the roots the builder picked, as walked: one that is no
	// folder is said. Nil: no scan, and no Found sent (fixtures).
	Find func(ctx context.Context, roots []string, skip, named map[string]bool) gitscan.Result
	// Missing is the folders among roots that are not there, looked up
	// within a bound: a yes that picks one fails before it is recorded.
	// Nil: none missing.
	Missing func(roots []string) []string
	// ScanRoots are a scan's roots for the ones picked (empty: the
	// defaults). Nil: the picked ones.
	ScanRoots func(picked []string) []string
	// ConsentPath and ReposPath keep the answer and the last scan. Empty:
	// kept in memory only.
	ConsentPath, ReposPath string
	// UsedPath keeps where sessions started. Empty: kept in memory only.
	UsedPath string
	// CloneRoot is where a clone goes ([git] clone_root), absolute.
	// Empty: no clones.
	CloneRoot string
	// GitRemote is the remote a checkout is compared at ([git] remote).
	// Empty: origin.
	GitRemote string
	// PushNumbers are the island's numbers of sessions and accounts; the
	// names act names them. Nil: it names nothing.
	PushNumbers *push.Numbers
	// Push sends the buzz and the island of each published doc. Nil: none
	// ([push] off, or a fixture).
	Push *push.Sender
	// PushOff is the Machine tab's push line while Push is nil because push
	// could not start (`push: <why>`); "" when it is off by choice.
	PushOff string
	// Chains are the chains of this host, under mu. Nil: loaded from
	// ChainsPath at first use.
	Chains *chains.Store
	// ChainsPath is where Chains are saved. Empty: they live in memory only.
	ChainsPath string
	// ChainsNotice tells each match of the others in its repo ([chains]
	// notice).
	ChainsNotice bool
	// ChainsSend is who matchblox send reaches from an agent's pane
	// ([chains] send): "owner" (the sessions of its GitHub owner, and its
	// chain), "chain", or "off" for no one.
	ChainsSend string
	// Messages are the texts agents sent each other, whole.
	Messages messages.Store
	// PeerLog gets one JSON line for each peer send: who, to whom, when,
	// and the text's length and sha256, never the text. Empty: none.
	PeerLog  string
	sentOnce sync.Once
	sent     *SentLines // through sentLines

	reviewSends reviewSends
	// Git runs a read-only git command in dir: the HEADs of chained
	// worktrees. Nil: git, with a short timeout.
	Git func(dir string, args ...string) (string, error)
	// Update finds and installs releases. Nil: no update view at all (a
	// fixture, or an updater that could not start).
	Update UpdateSource
	// UpdateMode is [update] mode: "offer", "auto" or "off".
	UpdateMode string
	// UpdatePath keeps the latest release found and when it was first seen.
	// Empty: kept in memory only.
	UpdatePath string
	// HostsPath is the hosts file: Run links each machine in it through
	// DialHost. Either empty: no links.
	HostsPath string
	DialHost  func(ctx context.Context, host string) (transport.Conn, error)
	// KnownKeys are the host key fingerprints ssh accepts for host: of
	// what a host's hello claims, a phone is sent only these. Nil: none.
	KnownKeys func(ctx context.Context, host string) []string
	// HostKeyFiles are this machine's SSH host public keys: the hello
	// names their fingerprints, and Host8 is the ed25519 key's. Nil:
	// /etc/ssh/ssh_host_*_key.pub.
	HostKeyFiles func() []string
	// links are the HostLinks Run started, under mu. Nil: none.
	links *HostLinks
	// viewers numbers the consoles, for the host links.
	viewers atomic.Uint64

	// alone is when the last console closed; zero while one is open. A new
	// service starts alone.
	alone time.Time

	reviewScan reviewScan

	interval time.Duration
	gitEvery time.Duration
	full     sample.Full
	sample   func() sample.Snapshot
	git      GitSource

	tmuxMu sync.Mutex
	tmuxV  string // the hello's tmux, read at tmuxAt
	tmuxAt time.Time

	// recovering runs one recover act at a time; reopened is when each
	// conversation it reopened started, until a sample shows it.
	// unconfirmed is a start whose pane list still errors: the next recover
	// of that conversation lists As and does not Start again.
	recovering  sync.Mutex
	reopened    map[string]reopenedAt
	unconfirmed map[string]unconfirmedAt
	// units is the cgroup unit of each agent process, read once while it
	// runs. Under mu.
	units map[procAt]string
	// mem is the state of the memory kills recover brings back (memkill.go).
	mem   memState
	memWG sync.WaitGroup
	// settle is how long recover waits before it checks that each agent it
	// reopened still runs (0: recoverSettle).
	settle time.Duration
	// listPause is how long recover waits between ListStrict errors
	// (0: recoverListPause).
	listPause time.Duration

	// requests are the Requests this service wrote, by match bundle. The
	// agent writes its record, so a switch carries a Request only from here.
	requestsMu sync.Mutex
	requests   map[string]string

	// off are the stores that are off, by name: StoreOff's lines.
	offMu sync.Mutex
	off   map[string]string

	// tickets are the phone's answer tickets, by id: memory only.
	ticketMu sync.Mutex
	tickets  map[string]ticket
	// listed are the phone ids the phones were listed, by host ("": this
	// machine), and when last: a phone opens and acts on these only.
	listedMu sync.Mutex
	listed   map[string]map[string]time.Time
	ticketN  uint64

	mu sync.Mutex
	// listSettle keeps the phones' order still while sessions work;
	// settleArmed: a wake to send it again is on its way. All under mu.
	// merging are the merges from a phone, by mergeKey, with when each
	// ended: zero while it runs. shipsNow wakes the ships loop.
	merging  map[string]time.Time
	shipsNow chan struct{}
	// failSent is the last failure each session got, by its pull request.
	failSent map[string]string
	// shipSettle and shipRows are the order of the apps that draw SHIP,
	// and its rows as they drew it last.
	listSettle  desklist.Settle
	shipSettle  desklist.Settle
	shipRows    []desklist.Row
	settleArmed bool
	cur         state.Doc
	// sampled are the sessions as the sampler read them; cur.Sessions adds
	// the question tool's calls the hooks announced.
	sampled []sample.Session
	// seatNames is each session's seat name, which a join between samples
	// (mergeQueue) puts back over the agents' own names.
	seatNames map[seatKey]string
	// seatViews is each session's view the builder chose and its seat keeps.
	seatViews map[seatKey]string
	// flipMarked are the panes markMatches marked. Sample loop only.
	flipMarked map[string]bool
	have       bool
	hist       history.Series
	queue      *queue.Queue
	clients    map[*client]struct{}
	gitKick    chan struct{}
	shipKick   chan struct{}
	// sampleKick asks the sample loop for a sample now: a session started
	// here shows without waiting for the tick.
	sampleKick chan struct{}
	stop       context.CancelCauseFunc

	acts acts
	ways waysCache
	// works are the work folders of the task records, filled by workLoop.
	works workCache
	// records are the task record checks published at each session's last
	// rest, by session id: a /clear starts afresh.
	records map[string]recordSeen
	// fam are the stokers: the host, then one for each chain that has one.
	fam stokerFamily
	// sentAt is when a command or a compact last went to a pane, by pane:
	// until restLatch after it, the pane is not at rest (latchRest).
	sentAt map[string]time.Time
	// refreshes are the panes in a record refresh before a switch.
	refreshes map[string]*refreshRun
	gen       uint64 // counts door writes, so an older sample keeps its hands off
	// panes holds a *sync.Mutex per pane: the keys of one act to a pane
	// never interleave with another's.
	panes sync.Map
	// grantMu makes each y one check and one go: two consoles pressing it
	// at once on one step give one go.
	grantMu sync.Mutex
	// left are the lines typed into a pane that did not go, by pane.
	left map[string]leftLine
	// peers are the panes a peer's line types into now.
	peers  peerSends
	owners repoOwners
	// renames are the renames that wait for their session's rest, by pane.
	renames renameState
	// heads are the HEADs of the worktrees that hold a chained match, by
	// worktree; chainWaits the sessions whose wait was news. Under mu.
	heads      map[string]head
	chainWaits map[string]bool
	// headReads count the hook reads of a worktree's HEAD in flight: its
	// head stays while one runs. Under mu.
	headReads map[string]int
	// unread are the permission waits whose menu no rule reads, by pane.
	// Under mu.
	unread map[string]unreadWait
	// headRun reads the HEADs of chained worktrees, restRun types the lines
	// that wait for a rest: each one run at a time, out of the sample loop.
	headRun, restRun lone
	// moveRun writes the new names of stored messages' sessions.
	moveRun lone
	// joinRun moves the history of the accounts no agent runs on into the
	// agent's home. joinLive are the account folders sessions ran on when
	// it last started, nil before its first run: only the sample loop
	// reads it. joinNotes are what the accounts that did not join say, by
	// folder, and joinAgain is when to look again at one that an agent no
	// sample lists held (zero: none). Under joinMu.
	joinRun   lone
	joinLive  map[string]bool
	joinMu    sync.Mutex
	joinNotes map[string]string
	joinAgain time.Time
	// moving are the moves whose pane may still share its conversation, by
	// their folder. Under joinMu.
	moving map[string]underWay
	// pruneRun removes old messages, last at prunedAt. Under mu.
	pruneRun lone
	prunedAt time.Time
	// messageMembers are the sessions the stored messages name, nil before
	// they are read, and messageMoves the new names of some, which the files
	// do not have yet. Under mu.
	messageMembers map[chains.Member]bool
	messageMoves   map[chains.Member]chains.Member
	// messageFiles is held while a stored message is added or changed, and
	// taken before mu. The sample loop never waits for it but once, at the start.
	messageFiles sync.Mutex
	// nextModes are the mode switches picked while a turn ran, by pane:
	// restRun runs each at its turn's end. Under mu.
	nextModes map[string]nextMode
	// handoffs are the hand offs a phone began, by pane, and handoffSeen
	// gets each change of one (tests keep them). switches are the panes a
	// switch runs in, a console's or a hand off's (claimSwitch). Under mu.
	handoffs    map[string]*handoffRun
	handoffSeen func(proto.HandoffRecord)
	switches    map[string]bool
	// life is Run's context: what a phone began goes on after its act
	// answered. Nil before Run. Under mu.
	life context.Context
	// farPhones are the phones of this desk that picked a mode on another
	// host. Under mu.
	farPhones map[farPhone]bool
	// typingActs are the acts that type into a pane now: Serve lets them
	// finish before it returns.
	typingActs inFlight
	// noticed are the branches of each pair at its last notice. Under mu.
	noticed map[pair][2]string
	// chainLife are the ids of the teams that ended, for followChains.
	// Under mu.
	chainLife []string
	// heldNotices are what a delivery holds until its hook says it heard
	// it: no other hook is told them meanwhile. Under mu.
	heldNotices map[pair]bool
	// cleared are the session ids of chained matches that a /clear started
	// afresh: each hears once who it is chained with. heldCleared are the
	// ones a delivery holds.
	cleared, heldCleared map[string]bool
	// unnamed are the agents a switch started that show no session id
	// yet: each joins cleared once its id shows. Under mu.
	unnamed map[chains.Member]bool
	// mateNames is the last name of the chained match in each live pane,
	// for the news that it left once its session is gone. Under mu.
	mateNames map[string]string
	// waitNames is the name of each match that waits for recover, by its
	// session id: the recovery record's, so it outlives a restart and a
	// reused pane id. Under mu.
	waitNames map[string]string
	// startSeen are the names in the doc's StartBranch that a sample has
	// shown live: the branch goes when the session does. Under mu.
	startSeen map[string]bool
	// waiting is each chain member that waits for recover, by its session
	// id, as the doc shows it. Under mu.
	waiting map[string]state.WaitView
	// found goes to each console when foundGen passes the one it has.
	found     gitscan.Found
	foundGen  uint64
	foundKick chan struct{}
	// used is where sessions started; it goes to each console when usedGen
	// passes the one it has. usedMu orders the writes of its file.
	used    state.Used
	usedGen uint64
	usedMu  sync.Mutex
	// scanReqs are the yeses that wait for foundLoop, the only walker;
	// scanEnd closes when it ends.
	scanReqs chan scanReq
	scanEnd  chan struct{}
	// hung are the folders that did not answer a walk, and when: the
	// walks of the next 6 hours skip them. foundLoop's alone.
	hung map[string]time.Time
	// rootsResolved is where each root, as written, last resolved to,
	// so a root that hangs in its lookup keeps the repos found where it
	// led. foundLoop's alone, and not persisted: after a restart, a root
	// that hangs on its first lookup has none.
	rootsResolved map[string]string
	// nos counts the noes, so a walk knows a no came while it ran even
	// when a yes for the same roots came after it.
	nos uint64
	// consentMu orders the answer and the cache, so a no is never
	// followed by a scan's write.
	consentMu sync.Mutex
	// clones are the clones that run or ended in the last minute, by
	// target, under mu.
	clones map[string]*cloneJob
	// cloneSeq is the id of the last clone started, under mu: each clone
	// has its own, so a console tells it from an earlier one there.
	cloneSeq int64
	// cloneRand picks free names, under cloneMu. Nil: seeded from the time.
	cloneRand *rand.Rand
	cloneMu   sync.Mutex
	// cloneRun clones (tests). Nil: clone.Run.
	cloneRun func(ctx context.Context, r gitremote.Remote, target string, progress func(pct int)) error
	// cloneRemote reads a typed URL (tests). Nil: gitremote.Parse.
	cloneRemote func(text string) (gitremote.Remote, bool)
	// protocol is gh's git_protocol, asked once.
	protoOnce sync.Once
	protocol  string
	// signIns are the notes on a new account's sign-in, by pane.
	signIns signInState
	// accountLocks hold an account folder from its check to its start, by
	// folder: two starts of one new account make it once.
	accountLocks sync.Map
	// joining are the account folders the join holds, by folder.
	joining sync.Map
	// lastAccounts are the accounts the builder last started, per agent, and
	// the agent they last started.
	lastAccounts lastAccountState
	// readDir reads an accounts folder; nil is os.ReadDir. Tests count it.
	readDir func(string) ([]os.DirEntry, error)
	// known is the last list of accounts, kept while its sources hold.
	knownMu sync.Mutex
	known   knownCache
	// signInWait and signInEvery are how long the sign-in driver waits for
	// the agent's screens and how often it looks. Zero: 20 s and 500 ms.
	signInWait, signInEvery time.Duration
	// updates is the update file as last read or written, under updateMu,
	// which orders its writes. updateTicks wakes the update loop (tests).
	// Nil: a ticker of updateTick.
	updates     state.UpdateFile
	updateMu    sync.Mutex
	updateTicks <-chan time.Time
	// expireTicks wakes the loop that lifts snoozes (tests). Nil: a
	// ticker of expireEvery.
	expireTicks <-chan time.Time
	// loadedAt is when loadUpdate read the file: an install recorded
	// before it is one an earlier service made. Under updateMu.
	loadedAt time.Time
	// installing is true while an install runs, and after a good one until
	// the service stops: one install at a time, and no clone that the
	// restart would cut off. installed is the release a good install put
	// on disk, under updateMu.
	installing atomic.Bool
	installed  string

	// sizer holds the windows phones show, and gives them back.
	sizer *panestream.Sizer
	// resizeWindow sizes a stream's window (tests slow it).
	resizeWindow func(ctx context.Context, c *panestream.Ctl, pane string, cols, rows int) error
	// openCtl starts a pane stream's control client (tests count them).
	openCtl func(ctx context.Context, server, pane string) (*panestream.Ctl, error)
	// streams are the open pane streams of every phone, by id.
	streamMu sync.Mutex
	streams  map[string]*paneStream
	relayed  map[string]*relayStream
	// chats are the open chat streams of every phone, by id, and
	// relayChats the ones of other machines they show through the desk.
	chats      map[string]*chatStream
	relayChats map[string]*relayChat
	// chatSeq numbers the chat opens.
	chatSeq uint64
	// chatCounts are the unknown transcript records the chats followed.
	chatCounts chat.Counts
	// relayOpening counts each phone's relayed opens that wait on their
	// host: each holds a slot of its cap.
	relayOpening map[string]int
	// afterFunc runs f after d, until its stop: a phone's silence and a
	// parked stream's grace (tests move their own clock).
	afterFunc func(d time.Duration, f func()) (stop func() bool)
}

func New(cfg config.Config, smp *sample.Sampler, git GitSource) *Service {
	sizer := panestream.NewSizer()
	s := &Service{
		Binary:    "dev",
		ExeEvery:  time.Minute,
		interval:  cfg.Interval.Duration,
		gitEvery:  cfg.Git.Interval.Duration,
		git:       git,
		agents:    setup.Agents(cfg.Agents),
		clients:   map[*client]struct{}{},
		gitKick:   make(chan struct{}, 1),
		shipKick:  make(chan struct{}, 1),
		foundKick: make(chan struct{}, 1),
		scanReqs:  make(chan scanReq, 64),
		scanEnd:   make(chan struct{}),

		sampleKick:   make(chan struct{}, 1),
		queue:        queue.New(),
		shipsNow:     make(chan struct{}, 1),
		works:        workCache{asks: make(chan workKey, 64)},
		sizer:        sizer,
		resizeWindow: sizer.Resize,
		openCtl:      panestream.Open,
		streams:      map[string]*paneStream{},
		relayed:      map[string]*relayStream{},
		chats:        map[string]*chatStream{},
		relayChats:   map[string]*relayChat{},
		afterFunc:    func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop },

		NightEnds:   cfg.Stoker.NightEnds,
		StokerAgent: cfg.Stoker.Agent,
		OrderSteps:  cfg.Stoker.MaxSteps,
		MaxChains:   cfg.Stoker.MaxChains,
		full:        sample.Full{Pct: cfg.Sessions.CompactAt, Tokens: cfg.Sessions.CompactTokens},

		ChainsNotice: cfg.Chains.Notice,
		ChainsSend:   cfg.Chains.Send,
		UpdateMode:   cfg.Update.ModeOr(),
		RecoverConf:  cfg.Recover,
	}
	if s.interval <= 0 {
		s.interval = 2 * time.Second
	}
	if s.gitEvery <= 0 {
		s.gitEvery = 5 * time.Minute
	}
	if smp != nil {
		s.sample = smp.Sample
	}
	s.Capture, s.PaneMouse = sample.CapturePanesStyled, sample.PaneMouse
	s.KeepPane = func(pane string, on bool) error {
		_, err := s.runStep(mux.Tmux{}.KeepOnExit(pane, on))
		return err
	}
	s.PaneHistory, s.CaptureBack = sample.PaneHistory, sample.CaptureBackStyled
	s.PeerPane, s.TTYPane = s.paneOfPeer, s.paneOfTTY
	s.Activity = sample.ClientActivity
	s.alone = s.now()
	s.Actions = actions.Runner{Check: actions.CheckGuard, Idle: s.idle, Resting: s.resting, Answerable: s.answerable, Messageable: s.messageable, Asking: s.asking, Menu: s.menu, Stokable: s.stokable, PeerStokable: s.peerStokable}
	return s
}

// SampleWith makes f the sampler of a service made with a nil one, before
// Serve: a test seam for tests outside this package.
func (s *Service) SampleWith(f func() sample.Snapshot) { s.sample = f }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// State is the latest state, without history.
func (s *Service) State() proto.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.State{Doc: s.cur}
}

// Serve runs the loops and accepts consoles until ctx ends or the binary
// on disk changes.
func (s *Service) Serve(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	s.mu.Lock()
	s.stop = cancel
	s.mu.Unlock()
	runDone := make(chan struct{})
	s.mu.Lock()
	s.runDone = runDone
	s.mu.Unlock()
	s.restoreSized() // a service before this one may have ended with windows sized
	go func() { s.Run(ctx); close(runDone) }()
	sock := ""
	if a, ok := l.Addr().(*net.UnixAddr); ok {
		sock = a.Name
	}
	go s.watch(ctx, cancel, sock)
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				cancel(err)
				return
			}
			pid, ok := transport.PeerPID(nc)
			if !ok || pid <= 0 {
				pid = unknownPeer
			}
			go s.HandlePeer(ctx, transport.NewConn(nc), pid) //nolint:errcheck // a console that leaves is not an error
		}
	}()
	<-ctx.Done()
	l.Close()
	s.stopClones(cloneStopWait) // a clone cut off removes its partial folder first
	// The sample loop can still be writing its first state file when the
	// socket disappears during startup. Finish it before Serve returns.
	<-runDone
	// A line typing at rest finishes, or an exit between its keys and its
	// Enter leaves it as the mate's draft; a HEAD read ends within git's
	// timeout.
	s.restRun.wait()
	s.headRun.wait()
	s.pruneRun.wait()
	s.moveRun.wait()
	s.joinRun.wait()
	s.memWG.Wait()
	if !s.typingActs.wait(typingWait) {
		fmt.Fprintln(os.Stderr, "matchblox: an act still typed into a pane after", typingWait, "and was cut off")
	}
	if err := context.Cause(ctx); errors.Is(err, ErrReplaced) || errors.Is(err, ErrSocketGone) {
		return err
	}
	return ctx.Err()
}

// watch stops the service when the binary it was started by changes (an
// install over it, or a link repointed to a new version) or when its
// socket file is removed or replaced.
func (s *Service) watch(ctx context.Context, stop context.CancelCauseFunc, sock string) {
	exe, socket := filestamp.Of(s.Exe), filestamp.Of(sock)
	if s.ExeAt != nil && s.Exe != "" {
		was := exe
		exe = s.ExeAt
		if was == nil || filestamp.Changed(exe, s.Exe) {
			// Installed over or removed since the process started, as while
			// a unit's serve waits for the socket: not this process's code.
			s.watchingOnce.Do(func() { close(s.watchingChan()) })
			stop(ErrReplaced)
			return
		}
	}
	s.watchingOnce.Do(func() { close(s.watchingChan()) })
	// Removed between the listen and this first look: gone all the same,
	// or no later look would ever tell. A binary gone is uninstalled.
	switch {
	case s.Exe != "" && exe == nil:
		stop(ErrReplaced)
		return
	case sock != "" && socket == nil:
		stop(ErrSocketGone)
		return
	}
	t := time.NewTicker(s.ExeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			switch {
			case filestamp.Changed(exe, s.Exe):
				stop(ErrReplaced)
				return
			case filestamp.Changed(socket, sock):
				stop(ErrSocketGone)
				return
			}
		}
	}
}

// Watching closes once Serve's watch has taken its first look at the
// binary and the socket: a change after it is seen. Without ExeAt, a binary
// replaced before that look is the one the watch knows; with it, a change
// since the process started is seen too.
func (s *Service) Watching() <-chan struct{} { return s.watchingChan() }

func (s *Service) watchingChan() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watching == nil {
		s.watching = make(chan struct{})
	}
	return s.watching
}

// replace stops Serve so that the console that asked starts its own,
// newer binary. The result goes out first.
func (s *Service) replace() {
	s.mu.Lock()
	stop := s.stop
	s.mu.Unlock()
	if stop != nil {
		time.AfterFunc(100*time.Millisecond, func() { stop(ErrReplaced) })
	}
}

// Run samples every interval and scans git every gitEvery until ctx ends.
// Call it once: it is the only sample loop of the service.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	if len(s.clients) == 0 {
		s.alone = s.now() // Now is set by now
	}
	s.life = ctx
	s.mu.Unlock()
	rec := s.recorder()
	if err := s.loadFamily(); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: a chain stoker did not load:", err)
	}
	s.loadFound()
	s.loadUsed()
	s.giveKeptPanesBack() // before the first sample writes the state file anew
	if s.Exe != "" {
		// The matches launched before run the forwarders by this binary now.
		if err := review.WriteHooks(s.hooksRoot(), s.Exe); err != nil {
			fmt.Fprintln(os.Stderr, "matchblox: the match hooks were not written:", err)
		}
	}
	s.loadUpdate()
	go s.updateLoop(ctx)
	go s.gitLoop(ctx)
	go s.shipsLoop(ctx)
	go s.foundLoop(ctx)
	go s.copyLoop(ctx)
	go s.workLoop(ctx)
	go s.reviewsLoop(ctx)
	go s.expireLoop(ctx)
	go s.farPhonesLoop(ctx)
	go s.saveChatCounts(ctx, chatCountsEvery)
	s.startLinks(ctx)
	s.loadHistory()
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for first := true; ; first = false {
		s.readSpool()
		s.publish(s.sample(), rec)
		s.unifyWhenIdle(first)
		s.watchHandoffs(s.now())
		if first {
			s.restorePockets() // the first sample names every server an agent runs on
		}
		s.followChains(ctx)
		s.renameAtRest(ctx)
		s.stoke(ctx, s.now())
		s.deliverBriefs(ctx)
		now := s.now()
		s.restRun.start(func() { s.restWork(ctx, now) })
		if first {
			s.rescanGit()
			s.shipKick <- struct{}{}
			s.kickFound()
		}
		select {
		case <-ctx.Done():
			if s.Use != nil {
				if err := s.Use.Save(time.Time{}); err != nil {
					fmt.Fprintln(os.Stderr, "matchblox: the use record was not saved:", err)
				}
			}
			return
		case <-t.C:
		case <-s.sampleKick:
		}
	}
}

// restWork is what waits for a session's rest. A hand off goes first: the
// old agent takes no mode and no line then, since both skip a pane in a
// hand off. A queued mode switch goes before a line: the line starts a
// turn, and the mode applies to it.
func (s *Service) restWork(ctx context.Context, now time.Time) {
	s.handoffsAtRest(ctx)
	s.switchModesAtRest(ctx)
	s.deliverAtRest(now)
}

func (s *Service) publish(snap sample.Snapshot, rec func(state.Doc)) {
	if s.LimitsLog != nil { // only the sample loop calls publish
		if err := s.LimitsLog.Append(snap.Limits, snap.At); err != nil {
			snap.Errors = append(snap.Errors, "limits: "+err.Error())
		}
	}
	gen := s.doorsGen()
	ds := s.doors()
	var view *stoker.View
	if u := s.hostUnit(); u != nil {
		view = s.stokerView(u, snap.Sessions)
	}
	stokers := s.chainStokers(snap.Sessions)
	known, skipped := s.knownAccounts(snap.Sessions)
	logins := s.loginRows(snap, known)
	s.lastAccounts.signedIn(lastAccountsPath(s.StatePath), snap.Sessions)
	last := s.lastListed(known)
	lastAgent := s.lastAccounts.lastAgent(lastAccountsPath(s.StatePath))
	active := s.activePanes()
	s.readMessageMembers()
	s.mu.Lock()
	s.setDoors(gen, ds)
	prev := s.cur.Sessions
	if s.have { // the first sample has no rates yet
		s.hist.Append(history.FromSnapshot(snap))
	}
	s.cur.Snapshot, s.sampled, s.have = snap, snap.Sessions, true
	s.cur.Agents, s.cur.Renames = s.startable(), s.renames.names()
	s.cur.Accounts, s.cur.AccountsSkipped, s.cur.Logins = known, skipped, logins
	s.cur.LastAccount = last
	s.cur.LastAgent = ""
	if slices.Contains(s.cur.Agents, lastAgent) { // an agent no longer installed is not sent
		s.cur.LastAgent = lastAgent
	}
	here := make(map[string]bool, len(snap.Panes))
	for _, p := range snap.Panes {
		here[p.ID] = true
		if name, _, ok := strings.Cut(p.Target, ":"); ok {
			here[name] = true
		}
	}
	s.cur.SignIns = s.signIns.keep(here)
	if view != nil {
		s.cur.Stoker = view
	}
	s.cur.Stokers = stokers
	s.cur.Recommendations = advice.Build(snap, s.cur.Git)
	// Join hooks before holds: Cursor has no session file, so its id comes
	// from the hooked chat, and prune must see that id as present.
	s.mergeQueue()
	if s.Holds != nil {
		present := make(map[string]bool, len(s.cur.Sessions))
		for _, x := range s.cur.Sessions {
			if x.SessionID != "" {
				present[x.SessionID] = true
			} else if x.Pane != "" {
				present[parkPendingID(x.Pane)] = true
			}
			if x.Pane == "" {
				continue
			}
			if _, err := s.Holds.Rebind(x.Pane, x.SessionID); err != nil {
				s.cur.Errors = append(s.cur.Errors, "holds: "+err.Error())
			}
		}
		if err := s.Holds.Prune(present, s.now()); err != nil {
			s.cur.Errors = append(s.cur.Errors, "holds: "+err.Error())
		}
		if _, err := s.Holds.Expire(s.now(), asksOf(s.cur.Sessions)); err != nil {
			s.cur.Errors = append(s.cur.Errors, "holds: "+err.Error())
		}
		s.cur.Holds = s.Holds.List()
	}
	if s.MemOff != nil {
		for _, x := range s.cur.Sessions {
			if err := s.MemOff.Rebind(x); err != nil {
				s.cur.Errors = append(s.cur.Errors, "memory recover switches: "+err.Error())
			}
		}
		s.cur.RecoverOff = s.MemOff.IDs()
	}
	if s.Numbers != nil {
		s.numberLocked(s.sampleMissedLocked())
	}
	if s.Use != nil {
		s.useLocked(active)
	}
	if s.Segments != nil {
		s.seatsLocked()
	}
	if s.Place != nil {
		s.placesLocked()
	}
	s.applyNextModesLocked()
	s.applyHandoffsLocked()
	joined, err := s.joinNewLocked(s.now())
	if err != nil {
		s.cur.Errors = append(s.cur.Errors, "chains: "+err.Error())
	}
	if err := s.pruneChainsLocked(s.now(), prev); err != nil {
		s.cur.Errors = append(s.cur.Errors, "chains: "+err.Error())
	}
	s.cur.Chains = chainsView(s.Chains, s.waiting)
	var live []recovery.Entry
	var dead map[string]bool
	var alive map[string]string
	if s.Recovery != nil {
		live, dead, alive = recordable(s.cur.Sessions, snap.Panes, s.unitsLocked(s.cur.Sessions))
		read := cmp.Or(snap.Read, snap.At)
		for i := range live {
			live[i].Alive = read
		}
	}
	s.expireFocus(s.now())
	s.cur.Push = s.PushOff
	if s.Push != nil {
		s.StoreOff("starts", s.Push.StartsErr())
		s.cur.Push = s.Push.Status() // the last send's: this doc's goes after
	}
	s.cur.Off = s.offLines()
	doc := s.cur
	s.mu.Unlock()
	s.moveRun.start(s.moveMessages)
	s.endUnlisted()
	s.joinedOut(joined)
	s.markMatches(snap.Sessions)
	if s.Recovery != nil {
		// Out of the lock: it reads the checkout of a new agent's folder.
		ended, err := s.Recovery.Update(live, dead, alive, s.now())
		if err != nil {
			doc.Errors = append(slices.Clip(doc.Errors), "recovery record: "+err.Error())
		}
		s.memEnded(ended, snap.Panes)
		s.memSample(snap)
		s.mu.Lock()
		doc.Recovered, doc.Alerts = s.cur.Recovered, s.cur.Alerts
		s.mu.Unlock()
	}
	rec(doc)
	if s.Push != nil {
		// Every tick, changed or not: a change the rates held goes out on
		// the first tick after its wait. OnDoc never blocks.
		s.Push.OnDoc(doc)
	}
	now := s.now()
	s.pruneMessages(now) // after the record's update: it names who may come back
	s.headRun.start(func() { s.chainHeads(now) })
	s.broadcast()
}

// readSpool applies the hook events that missed the service: at start, and
// on each tick for a hook that timed out under load. The queue drops an
// event older than what it knows.
func (s *Service) readSpool() {
	if s.Spool == "" {
		return
	}
	var evs []hooks.Event
	sock := s.stokerSocket()
	s.mu.Lock()
	_ = hooks.Replay(s.Spool, func(ev hooks.Event) { // a spool we cannot read loses old waits, not the service
		ev = s.onServer(ev, sock)
		s.queue.Apply(ev)
		evs = append(evs, ev)
	})
	s.mu.Unlock()
	// A step's go that a spooled call used is used: as if the hook had
	// reached the service.
	for _, ev := range evs {
		s.useGrants(ev)
		s.askGo(ev)
	}
}

// Hook takes one event from an agent hook and updates the queue at once,
// without waiting for the next sample.
func (s *Service) Hook(ev hooks.Event) {
	s.retryEvent(ev)
	s.useGrants(ev)
	s.askGo(ev)
	s.mu.Lock()
	s.queue.Apply(ev)
	if s.have {
		s.mergeQueue()
	}
	s.mu.Unlock()
	s.chainNews(ev)
	s.broadcast()
}

// numberLocked sets each session's number, the stoker's own left out. A
// sample that missed shows the kept numbers and changes none. Hold s.mu.
func (s *Service) numberLocked(missed bool) {
	var members []chains.Member
	var at []int
	for i, x := range s.cur.Sessions {
		if s.onStokerServer(x.Pane) {
			continue
		}
		members = append(members, memberOf(x))
		at = append(at, i)
	}
	var nums []int
	if missed {
		nums = s.Numbers.Peek(members)
	} else {
		var err error
		if nums, err = s.Numbers.Assign(members); err != nil {
			s.cur.Errors = append(s.cur.Errors, "numbers: "+err.Error())
		}
	}
	for j, i := range at {
		s.cur.Sessions[i].Number = nums[j]
	}
}

// mergeQueue joins the queue with the current sessions. Hold s.mu.
func (s *Service) mergeQueue() {
	now := s.cur.At
	if now.IsZero() {
		now = s.now()
	}
	s.queue.Merge(s.sampled, now)
	s.cur.Sessions = s.queue.WithJoined(s.queue.WithAsks(s.sampled))
	s.applySeatsLocked()
	s.cur.Queue = s.queue.Items()
	s.cur.StokerServer = s.StokerServer
	s.markUnread(now)
	s.spotsLocked()
	s.setReasons() // by the spots
	s.setWorks()
	s.pruneStartBranch()
}

// setReasons says why each session at rest is idle. The ship of a session is
// the one its row leads with (ships.Leading). Hold s.mu.
func (s *Service) setReasons() {
	now := s.cur.At
	if now.IsZero() {
		now = s.now()
	}
	var reasons map[string]idle.Reason
	for _, sess := range s.cur.Sessions {
		if sess.Pane == "" {
			continue
		}
		asking := false
		for _, it := range s.cur.Queue {
			if it.Pane == sess.Pane && (it.State == queue.StatePermission || it.State == queue.StateQuestion && !it.Reminder) {
				asking = true
			}
		}
		r := idle.Of(sess, asking, s.shipOf(sess), s.cur.Limits, now)
		if r == (idle.Reason{}) {
			continue
		}
		if reasons == nil {
			reasons = map[string]idle.Reason{}
		}
		reasons[sess.Pane] = r
	}
	s.cur.Reasons = reasons
}

// shipOf is the ship a session drives that its row leads with, as the
// console finds it (ships.Leading). Hold s.mu.
func (s *Service) shipOf(sess sample.Session) *ships.Ship {
	if s.cur.Ships == nil {
		return nil
	}
	if sh, ok := ships.Leading(s.cur.Ships.Ships, sess); ok {
		return &sh
	}
	return nil
}

// rescanGit asks the git loop for a scan now; a scan already asked for
// absorbs it.
func (s *Service) rescanGit() {
	select {
	case s.gitKick <- struct{}{}:
	default:
	}
}

func (s *Service) gitLoop(ctx context.Context) {
	if s.git == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-s.gitKick:
	}
	t := time.NewTicker(s.gitEvery)
	defer t.Stop()
	for {
		s.mu.Lock()
		var cwds []string
		for _, ss := range s.cur.Sessions {
			cwds = append(cwds, ss.Cwd)
		}
		s.mu.Unlock()
		r := s.git(cwds)
		s.mu.Lock()
		s.cur.Git = &r
		s.cur.Recommendations = advice.Build(s.cur.Snapshot, s.cur.Git)
		s.mu.Unlock()
		s.broadcast()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.gitKick:
		}
	}
}

// shipsLoop starts after the first sample, which finds the sessions and
// their transcripts, and runs every shipsEvery.
func (s *Service) shipsLoop(ctx context.Context) {
	if s.Ships == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-s.shipKick:
	}
	every := shipsEvery
	if s.ShipsEvery > 0 {
		every = s.ShipsEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.mu.Lock()
		sessions, git := append([]sample.Session(nil), s.cur.Sessions...), s.cur.Git
		s.mu.Unlock()
		r := s.Ships(ctx, sessions, git)
		s.StoreOff("ships", r.Off)
		s.setShips(r)
		s.syncDriven() // a merge:@<session> go covers the PRs the poll found
		s.broadcast()
		select {
		case <-ctx.Done():
			return
		case <-s.shipsNow:
		case <-t.C:
		}
	}
}

func (s *Service) loadHistory() {
	var loaded history.Series
	if paths := append(append([]string{}, s.HistorySources...), s.HistoryLog); s.HistoryLog != "" || len(s.HistorySources) > 0 {
		loaded, _ = history.Load(s.now(), paths...)
	}
	s.mu.Lock()
	s.hist = loaded
	s.mu.Unlock()
}

// idle is the guard of /compact and /clear: the agent reports itself
// idle. A session in the queue can sit at a permission prompt, where the
// Enter of the step would answer it, so the queue does not count.
func (s *Service) idle(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.cur.Sessions {
		if ss.Pane == pane {
			return ss.Status == "idle"
		}
	}
	return false
}

// resting tells if no turn runs in the pane: idle, or only its subagents
// work.
// latchRest keeps pane from rest until a sample taken restLatch from now:
// a command or a compact just went there.
func (s *Service) latchRest(pane string) {
	at := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sentAt == nil {
		s.sentAt = map[string]time.Time{}
	}
	s.sentAt[pane] = at
}

// restLatch is how long after a command or a compact its pane is not at
// rest, whatever the samples say: the sample from before the agent began
// the turn still shows the rest.
const restLatch = 5 * time.Second

func (s *Service) resting(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.sentAt[pane]; ok {
		if !s.cur.At.After(at.Add(restLatch)) {
			return false
		}
		delete(s.sentAt, pane)
	}
	for _, ss := range s.cur.Sessions {
		if ss.Pane == pane {
			return ss.Resting()
		}
	}
	return false
}

// client is one console. kick holds at most one wake-up, so a slow console
// gets the latest state and never makes the loops wait.
type client struct {
	c    transport.Conn
	kick chan struct{}
	// console: the hello said a console. from is where its process runs:
	// a copy goes to it only while that is no agent's pane (aConsole).
	console bool
	// phone: the hello said a phone. It gets PhoneState and may only pick
	// and review.
	phone bool
	// reviews: the hello reads reviews. Else its snapshots hold none.
	reviews bool
	// ship: the hello reads SHIP.
	ship bool
	// chat: the hello reads chat. Else it opens no chat stream.
	chat bool
	// device: a phone's paired id, from its gate's key line.
	device string
	from   proto.Act
	// watch is the pane this console streams; screenKick wakes watchLoop
	// before its next tick.
	watch      atomic.Pointer[watched]
	screenKick chan struct{}
	histSent   bool
	foundGen   uint64
	usedGen    uint64
	// sent is the hash of the last state it was sent: a kick that
	// changes nothing it would get sends it nothing.
	sent [sha256.Size]byte
	// streams are the pane streams this connection opened, by id, and
	// relays the ones of other machines it shows through the desk.
	streams map[string]*paneStream
	relays  map[string]*relayStream
	// list: the console reads every machine from KindHosts; hostsSeen is
	// what it was sent of them.
	list      bool
	hostsSeen hostsSeen
	// viewer names this console on the desk's host links, and out sends
	// it what they show.
	viewer string
	out    *outbox
	// relay: the client is a desk's link. Each of the desk's consoles
	// that watches here is one of its viewers, with its own watch.
	relay   bool
	viewMu  sync.Mutex
	viewers map[string]view
}

func (s *Service) join(cl *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[cl] = struct{}{}
	if !cl.relay {
		s.alone = time.Time{}
	}
}

// leave notes when the last console closed: a stoker that rests goes on
// a little after. A desk's link is no person here: it leaves the machine
// alone.
func (s *Service) leave(cl *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.clients, cl)
	for c := range s.clients {
		if !c.relay {
			return
		}
	}
	if s.alone.IsZero() {
		s.alone = s.now()
	}
}

func (s *Service) broadcast() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for cl := range s.clients {
		select {
		case cl.kick <- struct{}{}:
		default:
		}
	}
}

// stateFor is the next snapshot for one console. The history goes once,
// in its first snapshot; what the scan found, then and when it changes.
// false: there is none yet, or it is the one the console last got.
func (s *Service) stateFor(cl *client) (proto.State, bool) {
	st, ok := s.stateOf(cl)
	if !ok {
		return proto.State{}, false
	}
	// A kick from a phone's act or a link's change sent every console and
	// link the same state again. The parts that go once, on a change, go
	// whenever they come; the rest is compared whole, out of s.mu: the doc
	// is a value no one changes in place.
	once := st.History != nil || st.Found != nil || st.Used != nil
	rest := st
	rest.History, rest.Found, rest.Used = nil, nil, nil
	if !cl.changed(rest) && !once {
		return proto.State{}, false
	}
	return st, true
}

// stateOf is the state for cl now, with the parts it has not had yet.
func (s *Service) stateOf(cl *client) (proto.State, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.have {
		return proto.State{}, false
	}
	st := proto.State{Doc: s.cur}
	if !cl.histSent {
		h := history.Series{Points: append([]history.Point(nil), s.hist.Points...)}
		st.History, cl.histSent = &h, true
	}
	if cl.foundGen != s.foundGen {
		f := s.found
		st.Found, cl.foundGen = &f, s.foundGen
	}
	if cl.usedGen != s.usedGen {
		u := state.Used{Repos: slices.Clone(s.used.Repos)}
		st.Used, cl.usedGen = &u, s.usedGen
	}
	st.Clones = s.cloneList()
	st.Refreshes = s.refreshList()
	if !cl.reviews {
		st.Reviews, st.ReviewNote, st.Proposals, st.Unheld = nil, "", nil, nil // an older console
	}
	return st, true
}

// changed says whether v differs from the state cl was last sent, and
// marks it sent: a phone on cellular hears only a change, as a console does
// in stateFor. Only cl's own send loop calls it.
func (cl *client) changed(v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return true
	}
	sum := sha256.Sum256(b)
	if sum == cl.sent {
		return false
	}
	cl.sent = sum
	return true
}

// phoneOnlyPicks refuses every act of a phone but pick:, choose: with the
// ticket its notification carried, the review acts and the proposal acts.
const phoneOnlyPicks = "a phone answers questions, and a menu by the ticket its notification carried; open the session for the rest"

// phoneReads is what a phone's hello says it can show beyond the list.
type phoneReads struct {
	reviews bool
	ship    bool // the group SHIP
}

// phoneStateFor is the next snapshot for a phone: the desk's own list of
// every machine, and the review cards when it reads them. keys and host8
// name this machine, as its hello does.
func (s *Service) phoneStateFor(reads phoneReads, keys []string, host8 string) (proto.PhoneState, bool) {
	links := s.hostsState().Hosts
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.have {
		return proto.PhoneState{}, false
	}
	self, settle, home := proto.PhoneHost{Name: s.hostName(), HostKeys: keys, Host8: host8}, &s.listSettle, s.cur
	if reads.ship {
		settle = &s.shipSettle
	} else {
		home, links = noShip(home), noShips(links)
	}
	p := phoneListSettled(self, home, links, func(rows []desklist.Row) []desklist.Row {
		rows = s.settleList(settle, rows)
		if reads.ship {
			s.shipRows = rows
		}
		return rows
	})
	if reads.reviews {
		p.Reviews = proto.PhoneReviews(s.cur)
		p.Proposals = proto.PhoneProposals(s.cur)
	}
	return p, true
}

// settleList is rows in the order the phones of st draw now (desklist.Settle),
// with one wake to send the order again when its wait ends. It runs under
// s.mu.
func (s *Service) settleList(st *desklist.Settle, rows []desklist.Row) []desklist.Row {
	out, wait := st.Apply(rows, s.now())
	if wait > 0 && !s.settleArmed {
		s.settleArmed = true
		time.AfterFunc(wait, func() {
			s.mu.Lock()
			s.settleArmed = false
			s.mu.Unlock()
			s.broadcast()
		})
	}
	return out
}

// hostName is the host name in the hello and the phone's state.
func (s *Service) hostName() string {
	if s.Host != "" {
		return s.Host
	}
	host, _ := os.Hostname()
	return host
}

// Handle serves one console until it leaves or ctx ends.
func (s *Service) Handle(ctx context.Context, c transport.Conn) error {
	return s.HandlePeer(ctx, c, 0)
}

// unknownPeer is the pid of a caller on the socket whose process the
// kernel did not name: never the person.
const unknownPeer = -1

// HandlePeer serves one console or command whose process is pid: 0 for a
// console in this process, unknownPeer for one the kernel did not name. With pid known, the pane of each act is the one pid runs in,
// whatever the act says. A request that panics closes only its own
// connection; the log names no part of it.
func (s *Service) HandlePeer(ctx context.Context, c transport.Conn, pid int) (err error) {
	defer c.Close()
	defer func() {
		if p := recover(); p != nil {
			why := "an error"
			if re, ok := p.(runtime.Error); ok { // its words are matchblox's own
				why = re.Error()
			}
			_, _ = fmt.Fprintln(s.reviewLogger(), "matchblox: a request stopped on", why, "· its connection is closed")
			err = errRequestPanicked
		}
	}()
	closeConn := c.Close // c becomes a phoneConn below
	stop := context.AfterFunc(ctx, func() { _ = closeConn() })
	defer stop()

	keys, host8 := s.hostKeys()
	if err := c.Send(proto.KindHello, "", proto.Hello{
		Version: proto.Version, Binary: s.Binary, Host: s.hostName(), OS: runtime.GOOS, Arch: runtime.GOARCH, Tmux: s.tmuxVersion(),
		Phone: true, Panes: true, List: true, HostKeys: keys, Host8: host8, Reads: []string{proto.ReadChat},
	}); err != nil {
		return err
	}
	env, err := c.Recv()
	if err != nil {
		return err
	}
	if env.Kind == proto.KindHook {
		var ev hooks.Event
		if json.Unmarshal(env.Body, &ev) == nil {
			if ev = s.onServer(ev, s.stokerSocket()); pid <= 0 || s.hookFrom(pid, ev) {
				s.Hook(ev)
			}
		}
		return nil
	}
	if env.Kind == proto.KindRetry {
		// Only the pane's own agent gets a retry: a pid the service cannot
		// place gets none.
		// The record keeps the pane as its hook names it: the hook takes it
		// by that name.
		var ev hooks.Event
		var r proto.RetryReply
		if json.Unmarshal(env.Body, &ev) == nil {
			if on := s.onServer(ev, s.stokerSocket()); pid > 0 && s.hookFrom(pid, on) {
				r.Retry = s.PermissionDenied(ctx, ev)
			}
		}
		return c.Send(proto.KindRetry, "", r)
	}
	if env.Kind == proto.KindPush {
		reply := proto.PushReply{Why: "push waits: matchblox cannot read the push"}
		var ask proto.PushAsk
		if json.Unmarshal(env.Body, &ask) == nil {
			reply = s.pushAct(ctx, pid, ask)
		}
		return c.Send(proto.KindPush, "", reply)
	}
	if env.Kind == proto.KindNews {
		var n proto.News
		if json.Unmarshal(env.Body, &n) != nil {
			return nil
		}
		var d delivery
		ev := s.onServer(hooks.Event{Pane: n.Pane, SessionID: n.SessionID, Socket: n.Socket}, s.stokerSocket())
		if n.Pane = ev.Pane; pid > 0 && s.hookFrom(pid, ev) {
			d = s.news(n)
		}
		if err := c.Send(proto.KindNews, "", proto.NewsReply{Text: d.text}); err != nil || d.text == "" {
			s.unheard(d)
			return err
		}
		// The hook says it heard the news once it printed it; else the news
		// goes back for its next ask.
		t := time.AfterFunc(newsHeardWait, func() { c.Close() })
		ack, err := c.Recv()
		t.Stop()
		if err != nil || ack.Kind != proto.KindNews {
			s.unheard(d)
			return nil
		}
		s.heard(d)
		return nil
	}
	var h proto.Hello
	if env.Kind != proto.KindHello || json.Unmarshal(env.Body, &h) != nil {
		return c.Send(proto.KindError, "", proto.Error{Text: "the first message must be hello"})
	}
	if h.Version != proto.Version {
		return nil // the console has our hello and shows the fix
	}

	// The first wake-up goes in before the console joins: a broadcast
	// after the join fills kick, and a send then would wait for a reader
	// that starts below.
	var from proto.Act
	if pid > 0 {
		from.From, from.FromPlaced = s.callerPane(pid)
		from.FromKnown = true
	}
	phone := h.Client == proto.ClientPhone
	if phone {
		c = phoneConn{Conn: c, afterFunc: s.afterFunc}
	}
	connCtx, connDone := context.WithCancel(ctx)
	defer connDone() // a clone for this connection's act stops with it
	actCtx := context.WithValue(ctx, connKey{}, connCtx)
	console := h.Client == proto.ClientConsole
	cl := &client{c: c, kick: make(chan struct{}, 1), screenKick: make(chan struct{}, 1),
		console: console, phone: phone, reviews: h.ReadsReview(), chat: h.ReadsChat(), ship: h.ReadsShip(), device: h.Device, from: from,
		streams: map[string]*paneStream{}, relays: map[string]*relayStream{}, list: console && h.List, relay: console && h.Relay && !s.inAgentsPane(pid, from)}
	if console {
		cl.viewer, cl.out = "v"+strconv.FormatUint(s.viewers.Add(1), 10), newOutbox(connCtx, c)
	}
	cl.kick <- struct{}{}
	s.join(cl)
	defer s.endPicks(cl, "", deskGone) // after leave: no later pick of cl can run
	defer s.leave(cl)
	defer s.parkStreams(cl)
	defer s.parkRelayed(cl)
	// Its watches end after its connection: a watch a host takes as it
	// leaves is then kept by no one.
	defer func() { connDone(); s.forgetWatcher(cl) }()

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-cl.kick:
			}
			if phone {
				paired := s.pairedPhone(cl.device)
				st, ok := s.phoneStateFor(phoneReads{reviews: cl.reviews && paired, ship: cl.ship}, keys, host8)
				if !ok {
					continue
				}
				if paired {
					s.ticketPrompts(&st, cl.device)
				}
				if !cl.changed(st) {
					continue
				}
				s.noteListed(st)
				if c.Send(proto.KindSnapshot, "", st) != nil {
					c.Close()
					return
				}
				continue
			}
			if st, ok := s.stateFor(cl); ok {
				if c.Send(proto.KindSnapshot, "", st) != nil {
					c.Close()
					return
				}
			}
			if hs, ok := s.hostsFor(cl); ok && c.Send(proto.KindHosts, "", hs) != nil {
				c.Close()
				return
			}
		}
	}()

	if h.Client == proto.ClientConsole {
		go s.watchLoop(connCtx, cl)
	}
	for {
		silent := s.dropIfSilent(cl)
		env, err := c.Recv()
		silent()
		if err != nil {
			return nil
		}
		switch env.Kind {
		case proto.KindOpen, proto.KindInput, proto.KindSize, proto.KindClose, proto.KindPing:
			s.paneKind(ctx, connCtx, cl, h, pid, env)
			continue
		case proto.KindChatOpen, proto.KindChatResume, proto.KindChatOlder, proto.KindChatClose:
			s.chatKind(connCtx, cl, h, pid, env)
			continue
		}
		if env.Kind != proto.KindAct {
			continue
		}
		var a proto.Act
		if err := json.Unmarshal(env.Body, &a); err != nil {
			_ = c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Err: "bad act"})
			continue
		}
		placed := pid == 0 // a console in this process: no other caller reaches it
		if pid > 0 {
			a.From, a.FromPlaced = s.callerPane(pid)
			a.FromKnown, placed, a.Caller = true, a.FromPlaced, pid
		}
		switch {
		case a.RecID == proto.ChatSendAct, a.RecID == proto.ChatDestinationsAct, a.RecID == proto.ChatHandoffAct,
			a.RecID == proto.ChatHandoffCancelAct, a.RecID == proto.ChatRestartAct, a.RecID == proto.ChatRetryAct, a.RecID == proto.ChatViewAct,
			a.RecID == proto.ModeRevokedAct,
			strings.HasPrefix(a.RecID, proto.ModePrefix):
			go func(id string) {
				res := s.chatAct(connCtx, cl, s.phoneOf(h, pid, a), a)
				res.ActID = id
				_ = c.Send(proto.KindResult, id, res)
			}(env.ID)
			continue
		}
		if phone {
			a.Host = s.hostOf(a.Host) // the phone's rows name this machine too
			if _, _, listed := phonePaneActOf(a); listed {
				go func(id string) {
					res, _ := s.phoneListedAct(connCtx, s.phoneOf(h, pid, a), a)
					res.ActID = id
					_ = c.Send(proto.KindResult, id, res)
				}(env.ID)
				continue
			}
			if a.Host != "" {
				_ = c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Err: phoneOnlyPicks})
				continue
			}
			ticketed := strings.HasPrefix(a.RecID, proto.ChoosePrefix) && a.Ticket != ""
			_, _, reviews := reviewActOf(a.RecID)
			_, _, rules := proposalActOf(a.RecID)
			if !ticketed && !reviews && !rules && !strings.HasPrefix(a.RecID, proto.PickPrefix) {
				_ = c.Send(proto.KindResult, env.ID, proto.Result{ActID: env.ID, Err: phoneOnlyPicks})
				continue
			}
			// The gate's key line names the person, as a console's terminal
			// does; the pane it acts from is never the wire's.
			if pid <= 0 {
				a.From = ""
			}
			a.FromPlaced = true
		}
		if a.Host != "" {
			go func(id string) {
				a.Console = h.Client == proto.ClientConsole && (pid <= 0 || !s.agentsPane(a))
				res := s.relay(connCtx, cl, a)
				res.ActID = id
				_ = c.Send(proto.KindResult, id, res)
			}(env.ID)
			continue
		}
		if pane, ok := strings.CutPrefix(a.RecID, menuPrefix); ok {
			res := s.menuAct(cl, pane)
			res.ActID = env.ID
			_ = c.Send(proto.KindResult, env.ID, res)
			continue
		}
		if pane, ok := strings.CutPrefix(a.RecID, proto.WatchPrefix); ok {
			res := s.watchFrom(connCtx, cl, h.Client, a, pane)
			res.ActID = env.ID
			_ = c.Send(proto.KindResult, env.ID, res)
			continue
		}
		if pane, ok := strings.CutPrefix(a.RecID, proto.KeysPrefix); ok {
			res, handled := s.scrollKey(s.viewerOf(connCtx, cl, a.Viewer, false), h.Client, a, pane)
			dropUnwatched(cl, a.Viewer)
			if handled {
				res.ActID = env.ID
				_ = c.Send(proto.KindResult, env.ID, res)
				continue
			}
		}
		go func(id string) {
			// A console in a pane the stoker drove, or in the stoker's own,
			// is an agent that says it is one.
			a.Console = h.Client == proto.ClientConsole && (pid <= 0 || !s.agentsPane(a))
			if a.Console && !placed && (ownersAct(a.RecID) || strings.HasPrefix(a.RecID, proto.AccountPrefix)) {
				a.Console = false // a review, a rule or an account: only a caller with a pane or a terminal of no agent's
			}
			if a.Console && !placed && queuesOne(a.RecID) && (!cl.relay || !a.Person) {
				a.Console = false // likewise the merge queue, but for the person at a desk that links here
			}
			a.Phone = s.phoneOf(h, pid, a)
			a.Unplaced = !placed
			a.FromPlaced = a.FromPlaced || a.Console || a.Phone != ""
			res := s.act(actCtx, a)
			s.usedBy(a, res, cl.relay)
			res.ActID = id
			_ = c.Send(proto.KindResult, id, res)
		}(env.ID)
	}
}

// StoreOff names a store that is off on the doc: its feature stays off, and
// the service runs on. A nil err clears the name.
func (s *Service) StoreOff(name string, err error) {
	s.offMu.Lock()
	defer s.offMu.Unlock()
	if err == nil {
		delete(s.off, name)
		return
	}
	if s.off == nil {
		s.off = map[string]string{}
	}
	s.off[name] = name + ": " + err.Error()
}

func (s *Service) storeIsOff(name string) bool {
	s.offMu.Lock()
	defer s.offMu.Unlock()
	_, ok := s.off[name]
	return ok
}

func (s *Service) offLines() []string {
	s.offMu.Lock()
	defer s.offMu.Unlock()
	if len(s.off) == 0 {
		return nil
	}
	return slices.Sorted(maps.Values(s.off))
}
