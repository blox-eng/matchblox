// Package sample turns /proc, tmux and agent session files into Snapshots.
// A Sampler keeps the previous counters so rates (CPU, network, disk) are
// deltas between two calls; it is not safe for concurrent use.
package sample

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/said"
)

// Exited is an agent process that exited and waits for its parent to
// reap it.
type Exited struct {
	PID        int    `json:"pid"`
	Parent     int    `json:"parent"`
	ParentComm string `json:"parent_comm"`
}

// Session is one agent process and the pane that owns it.
type Session struct {
	// Host is the host the console read the session from: set by the
	// console, never sent.
	Host string `json:"-"`
	// Number is the session's 1 to 9 for a jump, kept while it lives; 0:
	// none. The service sets it.
	Number int `json:"number,omitempty"`
	// Use is how much the person uses the session, as its host publishes
	// it (internal/engage): the list's order inside a group. 0: no use, or
	// a host that does not count it.
	Use float64 `json:"use,omitempty"`
	// Place is the person's own place for the session, as its host keeps
	// it (internal/place): higher first, ahead of use inside a group. 0:
	// not placed.
	Place float64 `json:"place,omitempty"`
	// Ship is the session's place in the merge queue; nil: none is kept.
	Ship   *ShipSpot `json:"ship_spot,omitempty"`
	PID    int       `json:"pid"`
	Start  uint64    `json:"start_ticks"` // /proc/<pid>/stat field 22: tells a reused pid apart
	Pane   string    `json:"pane"`
	Target string    `json:"target"`
	Tab    string    `json:"tab"` // tmux window name
	Name   string    `json:"name"`
	Agent  string    `json:"agent"` // the command it was found by: claude, codex, opencode, ...
	// Version is the agent's version, read from its install path or its
	// session file; VersionWhy says why it is empty.
	Version    string `json:"version,omitempty"`
	VersionWhy string `json:"version_why,omitempty"`
	// Account is a short label of the login it runs under ("a@b.c · Max",
	// "API key"), never a credential.
	Account string `json:"account,omitempty"`
	// AccountDir is the config folder of a session that does not run on the
	// default one: a matchblox account folder, or one made by hand. It tells
	// two accounts apart before either has a name.
	AccountDir string `json:"account_dir,omitempty"`
	// EnvAPIKey: the agent's environment holds an API key (its value is
	// never kept). Only the service reads it: a key from the shell is one
	// matchblox recover cannot give again.
	EnvAPIKey bool `json:"-"`
	// SigningIn is true while a session on an account folder has no login yet.
	SigningIn bool `json:"signing_in,omitempty"`
	// Provider serves the model: anthropic, openai, bedrock, vertex, or an
	// OpenCode provider id. The console shows it as a mark.
	Provider  string `json:"provider,omitempty"`
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	// Work is the folder a switch starts the next agent in, and WorkRefused
	// why the record's Workspace line was not taken. The service sets them
	// once it has checked the record; until then Work is "" and Cwd stands.
	Work        string `json:"work,omitempty"`
	WorkRefused string `json:"work_refused,omitempty"`
	// Record is what the match's Form 2 task record misses, as the service
	// checked it at the agent's last rest: "record: no Next step".
	Record string `json:"record,omitempty"`
	Busy   bool   `json:"busy"`
	Status string `json:"status"` // as the agent reports it: busy, idle, ...
	// Reported: Status is the agent's own report (Claude Code's session
	// file, the OpenCode plugin's), not a guess from its pane. WaitingFor is
	// why a waiting agent waits, in its words: "permission prompt", "input
	// needed", "permission", "question", ...
	Reported   bool   `json:"reported,omitempty"`
	WaitingFor string `json:"waiting_for,omitempty"`
	// StatusAt is when the agent's report last changed its status: a
	// reported wait began then, the same at every sample.
	StatusAt time.Time `json:"status_at,omitzero"`
	// Retry is the attempt of a call OpenCode retries, and RetryAt when its
	// next try starts.
	Retry      int           `json:"retry,omitempty"`
	RetryAt    time.Time     `json:"retry_at,omitzero"`
	Idle       time.Duration `json:"idle_ns"`
	Started    time.Time     `json:"started"`
	Model      string        `json:"model,omitempty"`
	Context    string        `json:"context"` // known | fresh (no turn since start or clear) | unknown (no session file)
	Tokens     int           `json:"tokens"`
	Window     int           `json:"window"`
	ContextPct float64       `json:"context_pct"`
	Burn30m    int           `json:"burn_30m_tokens"`
	CPU        float64       `json:"cpu_pct"` // whole process tree, 100 = one core
	Procs      int           `json:"procs"`
	// Tree are the pids under the agent's process in this sample: a
	// kernel memory kill may name one of them.
	Tree []int  `json:"-"`
	Do   string `json:"do,omitempty"` // compact | clear
	Why  string `json:"why,omitempty"`
	// Progress is the bar the agent drew in its last reply with text.
	Progress *Progress `json:"progress,omitempty"`
	// LastLine and Asks are read from the pane of an agent without an
	// adapter: what it said last, and whether that asks the person.
	LastLine string `json:"last_line,omitempty"`
	Asks     bool   `json:"asks,omitempty"`
	// Permits: an approval menu, where Enter takes the selected choice.
	Permits bool `json:"permits,omitempty"`
	// UnknownScreen: its hook waits for a permission and no rule reads a
	// menu on its screen. The service sets it.
	UnknownScreen bool `json:"unknown_screen,omitempty"`
	// MenuUnread: its hook waits for a permission and no rule reads a menu
	// on its screen yet. No digit goes to it, from the hook's first second;
	// UnknownScreen follows after the grace time. The service sets it.
	MenuUnread bool `json:"menu_unread,omitempty"`
	// Wait is the kind of answer a drawn menu waits for (approval or plan),
	// and WaitTool the tool an approval asks about.
	Wait     string `json:"wait,omitempty"`
	WaitTool string `json:"wait_tool,omitempty"`
	// Said is the current turn's newest reply with text, plain, its end
	// kept up to a bound; Ask is the question tool's call it waits on
	// (Claude Code).
	Said     string    `json:"said,omitempty"`
	Ask      *said.Ask `json:"ask,omitempty"`
	FromPane bool      `json:"from_pane,omitempty"` // busy and idle were read from the pane
	// Out: the plan's limit stops the session until here (its turn was
	// refused, or its account's window is spent); zero when it can work.
	Out time.Time `json:"out,omitzero"`
	// OutWindow names the window that ran out: 5h or wk; empty when no
	// refusal or reading names it.
	OutWindow string `json:"out_window,omitempty"`
	// Failed: the last turn ended on an API error or a failed tool call,
	// and the model said nothing after it; the error's first line.
	Failed string `json:"failed,omitempty"`
	// Agents and Shells are the background work a session left running
	// when its turn ended: the subagents Claude Code counted then, and the
	// shells its Bash tool still runs.
	Agents int       `json:"agents,omitempty"`
	Parent *ProcRef  `json:"parent,omitempty"` // the process that started this one: set on children only
	Via    string    `json:"via,omitempty"`    // process | env: how the link was proven
	Shells []Shell   `json:"shells,omitempty"`
	turnAt time.Time // the newest real turn of the transcript
	plan   string    // the plan its plan tool waits to have approved
	outAt  time.Time // when the refusal that set Out was written
	// TurnEnded is when the transcript's newest turn ended; zero while it
	// runs. The service reads it, it never leaves the host.
	TurnEnded time.Time `json:"-"`
	// View is the session's chat or terminal view; "": it has no chat. The
	// service sets it from the session's seat.
	View string `json:"view,omitempty"`
	// Prompt is the menu the agent draws now, read from its pane, or the
	// question tool's call it waits on; Mode is its permission mode, read
	// from its footer, else from its transcript. "": not known.
	Prompt *said.Prompt `json:"prompt,omitempty"`
	Mode   string       `json:"mode,omitempty"`
	// Next is the mode picked while the turn ran, which the service
	// switches to at the turn's end; ModeFailed, why that switch did not
	// run. The service sets both.
	Next       string `json:"next,omitempty"`
	ModeFailed string `json:"mode_failed,omitempty"`
	// Transcript is a verified Claude Code or Codex session file, read back
	// by the service after a step or for handover. It stays on the host.
	Transcript string `json:"-"`
	// MatchContext is the private launch brief inherited by the process.
	// It stays on the host and is never published to consoles.
	MatchContext string `json:"-"`
}

// Shell is a shell an agent's Bash tool runs in the background.
type Shell struct {
	PID   int    `json:"pid"`
	Start uint64 `json:"start_ticks"` // tells a reused pid apart
	// Group: the shell leads its own process group, so ending the group ends
	// the command it runs too.
	Group   bool      `json:"group,omitempty"`
	Started time.Time `json:"started"`
	Command string    `json:"command"` // as the agent wrote it
}

// IdlePane is a pane that hosts no agent.
type IdlePane struct {
	Pane    string `json:"pane"`
	Target  string `json:"target"`
	Command string `json:"command"`
	Path    string `json:"path"`
}

type Machine struct {
	CPU        float64             `json:"cpu_pct"` // 0-100 over all cores
	Cores      []float64           `json:"cores_pct"`
	Load       [3]float64          `json:"load"`
	MemTotal   uint64              `json:"mem_total"`
	MemAvail   uint64              `json:"mem_available"`
	SwapUsed   uint64              `json:"swap_used"`
	PSI        procfs.PSI          `json:"psi"`
	NetRx      float64             `json:"net_rx_bps"`
	NetTx      float64             `json:"net_tx_bps"`
	DiskRead   float64             `json:"disk_read_bps"`
	DiskWrite  float64             `json:"disk_write_bps"`
	Latency    time.Duration       `json:"latency_ns"`
	LatencyErr string              `json:"latency_error,omitempty"`
	TempC      float64             `json:"temp_c"`
	Power      []procfs.PowerLimit `json:"power_limits"`
	GPUs       []GPU               `json:"gpus"`
	Disks      []Disk              `json:"disks,omitempty"`
	// SelfRSS is this process's resident set (serve), in bytes. Zero when
	// /proc/<pid>/stat is missing: older consoles and fixtures omit it.
	SelfRSS uint64 `json:"self_rss_bytes,omitempty"`
	// Booted is zero when the host cannot read its boot time.
	Booted time.Time `json:"booted,omitzero"`
	// IOWait counts the processes in state D at the last scan. Nil: the
	// process table was not read, or the peer predates the field.
	IOWait *int `json:"io_wait,omitempty"`
}

type Snapshot struct {
	At time.Time `json:"at"`
	// Read is when the process table that Sessions come from was read: a
	// sample between two reads reuses the last one.
	Read     time.Time `json:"-"`
	Machine  Machine   `json:"machine"`
	Sessions []Session `json:"sessions"`
	// Children are agents another agent started, each under its Parent. They
	// are shown, never acted on: no key, queue item or stoker step reaches one.
	Children  []Session  `json:"children,omitempty"`
	IdlePanes []IdlePane `json:"idle_panes"`
	Orphans   []Orphan   `json:"orphans"`
	Top       []ProcRow  `json:"top"`
	// Heavy is the process tree that adds the most load, nil when none does.
	Heavy *Tree `json:"heavy,omitempty"`
	// Exited are agents that exited and that their parent has not reaped
	// (zombies): not sessions, listed so the person sees why they stay.
	Exited     []Exited     `json:"exited,omitempty"`
	Containers []Container  `json:"containers"`
	Groups     []GroupShare `json:"groups"`
	GitPolling []GitPolling `json:"git_polling"`
	Alerts     []Alert      `json:"alerts"`
	Errors     []string     `json:"errors,omitempty"`
	// Limits are the plan limits of each account a session runs under.
	Limits []limits.Account `json:"limits"`
	// Panes are every tmux pane, with the pid tmux started in it: the
	// service tells by them which pane a process runs in. Not sent.
	Panes []Pane `json:"-"`
}

// StatusAgents is a session whose turn ended with subagents still working:
// busy to the person, since their results start its next turn by itself.
const StatusAgents = "agents"

// The statuses an agent reports itself, besides busy and idle: Claude
// Code's turn ended and its background shells or agents run (shell), it
// waits for the person (waiting); OpenCode retries a failed call (retry).
const (
	StatusShell   = "shell"
	StatusWaiting = "waiting"
	StatusRetry   = "retry"
)

// ReportsWork: the agent's own report says it works, so no question from
// its transcript or the hooks' queue is new.
func (s Session) ReportsWork() bool { return s.Reported && s.Works() }

// ReportsWait: the agent's own report says it waits for the person.
func (s Session) ReportsWait() bool { return s.Reported && s.Status == StatusWaiting }

// AtMenu: the pane draws an approval menu that waits for the person. It
// beats a report of work: Claude Code can report busy at a PreToolUse
// hook's confirmation menu. A pane-read agent's menu counts once its pane
// holds still.
func (s Session) AtMenu() bool { return s.Permits && (s.Reported || s.Status == "idle") }

// TmuxSession is the name of the tmux session the pane belongs to.
func (s Session) TmuxSession() string {
	name, _, _ := strings.Cut(s.Target, ":")
	return name
}

// Resting tells if no turn runs: the session is idle, or works only through
// its subagents. The stoker acts at a rest.
func (s Session) Resting() bool {
	return s.Status == "idle" && !s.Busy || s.Status == StatusAgents
}

// Works tells if a turn runs, or the subagents or shells it left do: what
// a kill confirms twice. Unlike Resting, it holds for an agent with no
// status of its own (Codex, OpenCode), whose Busy comes from its pane.
func (s Session) Works() bool {
	return s.Busy || s.Status == StatusAgents || s.Status == StatusShell
}

// Stopped tells if the plan's limit stops a session the builder would pick
// up now: idle (not cold or stale) and out.
func (s Session) Stopped() bool { return !s.Out.IsZero() && s.Age() == "idle" }

// Full is when a session's context should compact: at Pct of its window,
// or at Tokens, whichever comes first. A 1M window rarely reaches a
// percentage; zero Tokens is the percentage alone.
type Full struct {
	Pct    float64
	Tokens int
}

func (f Full) Reached(s Session) bool {
	return s.Tokens > 0 && (f.Pct > 0 && s.ContextPct >= f.Pct || f.Tokens > 0 && s.Tokens >= f.Tokens)
}

// String is the threshold as the console writes it: "85% or 350k".
func (f Full) String() string {
	if f.Tokens <= 0 {
		return pct(f.Pct)
	}
	return pct(f.Pct) + " or " + Kilo(f.Tokens)
}

// Kilo writes a token count in thousands: 350k, 1.2M.
func Kilo(n int) string {
	if n >= 1_000_000 {
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	}
	return strconv.Itoa((n+500)/1000) + "k"
}

// Rules decide the per-session suggestion.
type Rules struct {
	CompactAt     float64       // context percent at which a busy session should compact
	CompactTokens int           // or this many context tokens, whichever comes first; 0: the percentage alone
	ClearIdle     time.Duration // idle this long with ClearMinPct context: clear
	ClearMinPct   float64
	ClearStale    time.Duration // idle this long: clear regardless of context
	Windows       map[string]int
}

// RulesOf reads the rules from the config.
func RulesOf(cfg config.Config) Rules {
	return Rules{
		CompactAt:     cfg.Sessions.CompactAt,
		CompactTokens: cfg.Sessions.CompactTokens,
		ClearIdle:     cfg.Sessions.ClearIdle.Duration,
		ClearMinPct:   cfg.Sessions.ClearMinPct,
		ClearStale:    cfg.Sessions.ClearStale.Duration,
		Windows:       cfg.Sessions.Windows,
	}
}

// Full is the rules' compact threshold.
func (r Rules) Full() Full { return Full{r.CompactAt, r.CompactTokens} }

var DefaultRules = Rules{
	CompactAt:     85,
	CompactTokens: 350_000,
	ClearIdle:     30 * time.Minute,
	ClearMinPct:   20,
	ClearStale:    24 * time.Hour,
}

type Sampler struct {
	FS   procfs.Host
	Sys  procfs.Sys
	Home string
	// HomeAs is Home as the processes name it in their HOME; empty: Home.
	// A fixture tree sets it: its processes name a made-up path.
	HomeAs string

	Tmux func() ([]byte, error)
	// Stoker is the tmux server matchblox keeps the stoker agent on: its
	// panes are listed too, each id carrying the server (OnServer), and
	// StokerTmux lists them (nil: TmuxPanesOn(Stoker)). Empty: none.
	Stoker     string
	StokerTmux func() ([]byte, error)
	// Capture returns the visible text of each pane, by pane id. It reads
	// only the panes of agents without an adapter.
	Capture       func(panes []string) map[string]string
	GPU           func() ([]byte, error) // nil: no GPUs
	Disks         func() []Disk          // nil: no disks
	Docker        func() ([]byte, error) // nil: no containers
	Cfg           config.Config
	Agents        []string // process names that are agent sessions
	Rules         Rules
	LatencyTarget string // host:port, empty disables
	// OwnEntries compares each ~/.claude/sessions/<pid>.json with its
	// process's start time (see ownReport). On the live machine only: a
	// fixture tree has fixed uptimes and a real clock.
	OwnEntries bool
	// ProcEvery is how often the process table, tmux and sessions are
	// re-read. Reading every /proc/<pid>/stat is most of a sample's cost, so
	// it runs slower than the cheap machine counters. Zero: every sample.
	ProcEvery time.Duration
	Now       func() time.Time
	// LimitsDir is where the status-line tap keeps each Claude Code config
	// directory's limits. Empty: none are read.
	LimitsDir string
	// CursorUsage reads Cursor's plan usage from its API ([limits]
	// cursor_usage), for each login: the default's and each account's. Nil:
	// not read.
	CursorUsage *limits.CursorUsages
	// CodexSeenFile keeps the Codex sessions seen in each directory
	// across a restart. Empty: kept in memory only.
	CodexSeenFile string
	// CodexSeenReadOnly reads CodexSeenFile and never writes it: a
	// one-shot status read beside the service.
	CodexSeenReadOnly bool

	agents *agentReader
	panes  map[procKey]string // environ is read once per process
	names  map[procKey]agentRef
	// codexSeen are the Codex sessions seen in each place (codexPlace), by when
	// each started: one that exited still owns the rollout it left.
	codexSeen map[string]map[procKey]time.Time
	// codexUntil is the last sample before this sampler started, from
	// CodexSeenFile: what started in Codex since went unseen. Zero: unknown.
	codexUntil time.Time
	codexFirst time.Time          // this sampler's first sample
	codexSaved time.Time          // when CodexSeenFile was last written
	screens    map[procKey]screen // last pane text of agents without an adapter
	prevAt     time.Time
	procAt     time.Time
	prevProc   map[int]procfs.Proc
	last       Snapshot // sessions and panes from the last process scan
	prevCPU    procfs.CPUTimes
	prevCore   []procfs.CPUTimes
	prevNet    [2]uint64
	prevDisk   [2]uint64
	latAt      time.Time
	lat        time.Duration
	latErr     string
	burn       map[string][]tokenPoint
	burnLive   map[string]bool  // burn keys measured in this scan
	longCtx    map[procKey]bool // processes started with a 1M model setting
	envs       map[procKey]agentEnv
	tags       map[procKey]folderTag // the account folder of each process, found once
	accounts   *accounts
	opencode   *opencodeReader

	owners     map[procKey]string
	hotSince   map[procKey]time.Time
	condSince  map[string]time.Time
	powerBase  map[string]float64
	gpuAt      time.Time
	gpus       []GPU
	dockerAt   time.Time
	containers []containerRef
	prevCgroup map[string]uint64
	toplevel   map[string]string
	sensors    []string            // temperature files, found once
	power      []procfs.PowerLimit // read on the scan cadence
	polls      []pollPoint
	ioWait     *int // processes in state D at the last scan; nil: not read
}

// procKey tells a reused PID apart from the process that had it before.
type procKey struct {
	pid   int
	start uint64
}

type tokenPoint struct {
	at     time.Time
	tokens int
}

func (s *Sampler) init() {
	if s.agents == nil {
		s.agents = newAgentReader()
		s.envs = map[procKey]agentEnv{}
		s.tags = map[procKey]folderTag{}
		s.accounts = newAccounts()
		s.opencode = newOpencodeReader()
		s.panes = map[procKey]string{}
		s.names = map[procKey]agentRef{}
		s.codexSeen, s.codexUntil = loadCodexSeen(s.CodexSeenFile)
		s.burn = map[string][]tokenPoint{}
		s.burnLive = map[string]bool{}
		s.longCtx = map[procKey]bool{}
		s.owners = map[procKey]string{}
		s.toplevel = map[string]string{}
		if s.Cfg.Interval.Duration == 0 && s.Cfg.Orphans.CPUOver == 0 {
			s.Cfg = config.Default() // an unset config, not a partly set one
		}
		if s.Rules.CompactAt == 0 {
			s.Rules = DefaultRules
		}
		if s.Now == nil {
			s.Now = time.Now
		}
		if s.Tmux == nil {
			s.Tmux = TmuxPanes
		}
		if s.StokerTmux == nil && s.Stoker != "" {
			s.StokerTmux = func() ([]byte, error) { return TmuxPanesOn(s.Stoker) }
		}
		if s.Capture == nil {
			s.Capture = CapturePanes
		}
		s.screens = map[procKey]screen{}
		if len(s.Agents) == 0 {
			s.Agents = []string{"claude"}
		}
	}
}

func (s *Sampler) Sample() Snapshot {
	s.init()
	now := s.Now()
	snap := Snapshot{At: now}
	s.sampleMachine(&snap, seconds(s.prevAt, now))
	snap.Machine.GPUs = s.sampleGPUs(now)
	s.prevAt = now

	if s.procAt.IsZero() || now.Sub(s.procAt) >= s.ProcEvery || s.panesChanged() {
		s.scan(now)
	}
	l := s.last
	snap.Read = s.procAt
	snap.Sessions, snap.Children, snap.IdlePanes, snap.Orphans, snap.Top, snap.Exited = l.Sessions, l.Children, l.IdlePanes, l.Orphans, l.Top, l.Exited
	snap.Heavy = l.Heavy
	snap.Containers, snap.Groups, snap.GitPolling, snap.Limits, snap.Panes = l.Containers, l.Groups, l.GitPolling, l.Limits, l.Panes
	snap.Errors = append(snap.Errors, l.Errors...)
	snap.Machine.IOWait = s.ioWait
	s.alerts(&snap, now)
	return snap
}

// panesChanged lists tmux, which is cheap, between two scans: a pane the
// last scan did not see, or a pane that now runs an agent, needs a scan at
// once. A new session then shows within a sample, not within ProcEvery
// (#119, and #113's late agent after serve in a container).
func (s *Sampler) panesChanged() bool {
	out, err := s.Tmux()
	if err != nil {
		return false
	}
	seen := make(map[string]string, len(s.last.Panes))
	for _, p := range s.last.Panes {
		seen[p.ID] = p.Command
	}
	for _, p := range ParsePanes(out) {
		if cmd, ok := seen[p.ID]; !ok || cmd != p.Command && s.isAgent(p.Command) {
			return true
		}
	}
	return false
}

// scan reads the process table, tmux and containers: the expensive half of a
// sample, run every ProcEvery and when the panes change.
func (s *Sampler) scan(now time.Time) {
	dt := seconds(s.procAt, now)
	var l Snapshot
	s.power = s.Sys.PowerLimits()
	procs, procErr := s.FS.Procs()
	if procErr != nil {
		l.Errors = append(l.Errors, "proc: "+procErr.Error())
	}
	out, err := s.Tmux()
	if err != nil {
		l.Errors = append(l.Errors, "tmux: "+err.Error())
	}
	panes := ParsePanes(out)
	all := panes
	if s.Stoker != "" {
		// No server is no error: matchblox starts it when the builder
		// launches the stoker.
		b, _ := s.StokerTmux()
		own := ParsePanes(b)
		for i := range own {
			own[i].ID = OnServer(own[i].ID, s.Stoker)
		}
		all = append(slices.Clip(panes), own...)
	}
	l.Panes = all
	s.sampleSessions(&l, all, procs, dt, now)
	l.Containers, l.Groups = s.sampleContainers(now, dt, len(s.prevCore))
	s.sampleProcs(&l, procs, panes, dt, now)
	if procErr != nil {
		s.ioWait = nil
	}
	l.GitPolling = s.samplePolling(procs, now)
	for key := range s.owners {
		if p, ok := procs[key.pid]; !ok || p.StartTime != key.start {
			delete(s.owners, key)
		}
	}
	for key := range s.names {
		if p, ok := procs[key.pid]; !ok || p.StartTime != key.start {
			delete(s.names, key)
		}
	}
	s.procAt, s.prevProc, s.last = now, procs, l
}

func seconds(prev, now time.Time) float64 {
	if prev.IsZero() || !now.After(prev) {
		return 0
	}
	return now.Sub(prev).Seconds()
}

func (s *Sampler) sampleMachine(snap *Snapshot, dt float64) {
	m := &snap.Machine
	if all, cores, err := s.FS.Stat(); err == nil {
		m.CPU = busyPct(s.prevCPU, all)
		m.Cores = make([]float64, len(cores))
		for i, c := range cores {
			if i < len(s.prevCore) {
				m.Cores[i] = busyPct(s.prevCore[i], c)
			}
		}
		s.prevCPU, s.prevCore = all, cores
	}
	m.Load, _ = s.FS.Loadavg()
	if mem, err := s.FS.Meminfo(); err == nil {
		m.MemTotal, m.MemAvail = mem.Total, mem.Available
		m.SwapUsed = mem.SwapTotal - mem.SwapFree
	}
	m.PSI = s.FS.Pressure()
	if rx, tx, err := s.FS.NetBytes(); err == nil {
		if dt > 0 {
			m.NetRx, m.NetTx = rate(s.prevNet[0], rx, dt), rate(s.prevNet[1], tx, dt)
		}
		s.prevNet = [2]uint64{rx, tx}
	}
	if r, w, err := s.FS.DiskBytes(); err == nil {
		if dt > 0 {
			m.DiskRead, m.DiskWrite = rate(s.prevDisk[0], r, dt), rate(s.prevDisk[1], w, dt)
		}
		s.prevDisk = [2]uint64{r, w}
	}
	s.sampleLatency()
	m.Latency, m.LatencyErr = s.lat, s.latErr
	if s.sensors == nil {
		s.sensors = s.Sys.TempSensors()
	}
	m.TempC = procfs.ReadTemp(s.sensors)
	m.Power = s.power
	if s.Disks != nil {
		m.Disks = s.Disks()
	}
	if p, ok := s.FS.Proc(os.Getpid()); ok {
		m.SelfRSS = p.RSS
	}
	if t, err := s.FS.Booted(); err == nil {
		m.Booted = t
	} else if !errors.Is(err, errors.ErrUnsupported) {
		snap.Errors = append(snap.Errors, "boot time: "+err.Error())
	}
}

// sampleLatency measures a TCP connect at most every 10 s: no root and no
// ICMP needed, and it reflects what a git push or an API call will feel.
func (s *Sampler) sampleLatency() {
	if s.LatencyTarget == "" || s.Now().Sub(s.latAt) < 10*time.Second {
		return
	}
	s.latAt = s.Now()
	start := time.Now()
	c, err := net.DialTimeout("tcp", s.LatencyTarget, 2*time.Second)
	if err != nil {
		s.lat, s.latErr = 0, err.Error()
		return
	}
	_ = c.Close()
	s.lat, s.latErr = time.Since(start), ""
}

func busyPct(prev, cur procfs.CPUTimes) float64 {
	if prev.Total == 0 || cur.Total <= prev.Total {
		return 0
	}
	return 100 * float64(cur.Busy-prev.Busy) / float64(cur.Total-prev.Total)
}

func rate(prev, cur uint64, dt float64) float64 {
	if prev == 0 || cur < prev {
		return 0
	}
	return float64(cur-prev) / dt
}

func (s *Sampler) sampleSessions(snap *Snapshot, panes []Pane, procs map[int]procfs.Proc, dt float64, now time.Time) {
	children := map[int][]int{}
	for pid, p := range procs {
		children[p.PPID] = append(children[p.PPID], pid)
	}
	byID := map[string]Pane{}
	byPID := map[int]Pane{}
	for _, p := range panes {
		byID[p.ID] = p
		byPID[p.PID] = p
	}

	hosting := map[string]bool{}
	alive := map[procKey]bool{}
	var fromPane []int // sessions without an adapter: read from their pane
	var atMenu []int   // sessions that tell their own state: read for an approval menu only
	// The socket and pid of the builder's tmux server and of the
	// stoker's, as listed: an agent's TMUX names one of them.
	var server, stokers Pane
	for _, p := range panes {
		switch sv, _ := SplitPane(p.ID); {
		case sv == "" && server.ID == "":
			server = p
		case sv != "" && stokers.ID == "":
			stokers = p
		}
	}
	if stokers.Socket == "" && s.Stoker != "" {
		stokers.Socket = SocketPath(s.Stoker)
	}
	uptime := s.FS.Uptime()
	lims := limitSources{}
	// OpenCode does not say which session a process shows: two in one
	// directory cannot be told apart.
	opencodeIn := map[string]int{}
	// Nor does a Codex that holds no rollout open: with two in a
	// directory of one Codex home, its rollout is either's.
	codexIn := map[string]int{}
	seenChanged := false
	for pid, p := range procs {
		// An `opencode run` that another agent started counts too: it
		// writes a session in the same directory.
		if s.agentName(pid, p) == "opencode" && p.State != 'Z' && p.State != 'X' {
			if pp, ok := procs[p.PPID]; !ok || s.agentName(p.PPID, pp) != "opencode" {
				opencodeIn[s.FS.Cwd(pid)]++
			}
		}
		// Only sessions count: not a `codex exec` or an mcp-server that
		// another agent runs, nor one of Codex's own non-interactive modes.
		if s.agentName(pid, p) == "codex" && p.State != 'Z' && p.State != 'X' && !s.underAgent(p, procs) && !codexBatch(codexArgv(s.FS.Argv(pid))) {
			if pp, ok := procs[p.PPID]; !ok || s.agentName(p.PPID, pp) != "codex" {
				argv := codexArgv(s.FS.Argv(pid))
				k := procKey{pid, p.StartTime}
				place := codexPlace(codexWorkDir(argv, s.FS.Cwd(pid)), s.accountDir("codex", s.envOf(pid, k)))
				codexIn[place]++
				if codexInteractive(argv) {
					if s.codexSeen[place] == nil {
						s.codexSeen[place] = map[procKey]time.Time{}
					}
					if _, ok := s.codexSeen[place][k]; !ok {
						s.codexSeen[place][k] = now.Add(-time.Duration((uptime - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
						seenChanged = true
					}
				}
			}
		}
	}
	for dir, seen := range s.codexSeen { // a month is long enough to remember
		for k, at := range seen {
			if at.Before(now.AddDate(0, -1, 0)) {
				delete(seen, k)
				seenChanged = true
			}
		}
		if len(seen) == 0 {
			delete(s.codexSeen, dir)
		}
	}
	if s.codexFirst.IsZero() {
		s.codexFirst = now
	}
	// The last sample is saved too, every 10 seconds at most: what starts
	// in Codex while matchblox is down goes unseen.
	if (seenChanged || now.Sub(s.codexSaved) >= 10*time.Second) && s.CodexSeenFile != "" && !s.CodexSeenReadOnly {
		_ = saveCodexSeen(s.CodexSeenFile, s.codexSeen, now) // unsaved: forgotten at a restart, as before
		s.codexSaved = now
	}
	for pid, p := range procs {
		ref := s.agentRef(pid, p)
		agent := ref.name
		if agent == "" {
			continue
		}
		if p.State == 'Z' || p.State == 'X' {
			snap.Exited = append(snap.Exited, Exited{PID: pid, Parent: p.PPID, ParentComm: procs[p.PPID].Comm})
			continue
		}
		key := procKey{pid, p.StartTime}
		// An agent another agent started (a `codex exec` or `claude -p` in
		// its shell) is its child, never a session of its pane.
		switch r, parent, via := s.roleOf(pid, p, procs, byPID); r {
		case roleNone:
			continue
		case roleSame:
			alive[key] = true
			continue
		case roleChild:
			if c, ok := s.child(pid, p, agent, procs[parent], via, procs, children, dt, uptime, now); ok {
				snap.Children = append(snap.Children, c)
			}
			continue
		}
		alive[key] = true
		paneID, ok := s.panes[key]
		if !ok {
			paneID = s.ownerPane(pid, key, procs, byPID, server, stokers)
			if paneID != "" { // a server listed late still finds it
				s.panes[key] = paneID
			}
		}
		pane := byID[paneID]
		hosting[paneID] = true

		cpu, tree := s.treeCPU(pid, procs, children, dt)
		_, cwd := s.readableAs(pid)
		sess := Session{
			PID: pid, Start: p.StartTime, Pane: paneID, Target: pane.Target, Tab: pane.Window, Cwd: cwd,
			Agent: agent, Version: ref.version, VersionWhy: ref.versionWhy, CPU: cpu, Procs: len(tree) + 1, Tree: tree, Context: "unknown",
		}
		env := s.envOf(pid, key)
		sess.MatchContext = env.matchContext
		switch agent {
		case "claude":
			sess.Account, sess.Provider = s.accounts.claudeAccount(env), claudeProvider(env)
			sess.EnvAPIKey = env.apiKey
			s.tag(&sess, agent, env)
			s.claudeSession(&sess, pid, p, key, env, uptime, now)
			if sess.Resting() || sess.Status == StatusShell {
				sess.Shells = s.backgroundShells(pid, procs, children, uptime, now)
			}
			if env.cloud == "" && env.claudeDir != "" {
				var r *limits.Reading
				if s.LimitsDir != "" {
					r, _ = limits.ReadTap(s.LimitsDir, s.asProcess(env.claudeDir))
				}
				lims.add(sess, limits.SourceClaude, r)
				// A turn after the reading says this session still works:
				// extra usage, or a reading the reset has not reached. A
				// refusal after the reading that names its window is newer
				// than the reading: it stands (#84).
				refused := sess.OutWindow != "" && sess.outAt.After(r.At)
				if out, window := r.Out(now); out.After(sess.Out) && !sess.turnAt.After(r.At) && !refused {
					sess.Out, sess.OutWindow = out, window
				}
				switch {
				case r != nil:
				case sess.SigningIn:
					lims.fix(sess, limitsSigningIn)
				case sess.AccountDir != "":
					// The door edits the default settings: name the one this
					// session reads.
					lims.fix(sess, "run CLAUDE_CONFIG_DIR="+s.asProcess(env.claudeDir)+" matchblox setup")
				}
			}
		case "codex":
			sess.Account, sess.Provider = s.accounts.codexAccount(env), "openai"
			sess.EnvAPIKey = env.apiKey
			s.tag(&sess, agent, env)
			path, read := s.codexRollout(pid, children)
			argv := codexArgv(s.FS.Argv(pid))
			batch := codexBatch(argv) // a `codex exec` row: no session of the directory
			resume := codexResume(argv)
			started := now.Add(-time.Duration((uptime - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
			if id := codexResumeID(argv); path == "" && id != "" && env.codexHome != "" {
				path = s.agents.codexResumed(env.codexHome, id, now)
				// Codex works where the session was, or where -C says, not
				// always in the process's own directory.
				cwds := []string{sess.Cwd, s.agents.metaOf(path).cwd, codexCd(argv, sess.Cwd)}
				if k, ok := statKey(path); ok && (sess.Cwd == "" || s.agents.codexDisplaced(env.codexHome, cwds, id, k.mtime, started, now)) {
					path = "" // a /new, or a session beside it, written since: not measured
				}
			}
			// fresh: no rollout of its own yet, by its open files or, when
			// they say nothing, by its directory. A resumed session has one.
			dir := codexWorkDir(argv, sess.Cwd) // where Codex works: -C, else the shell's
			place := codexPlace(dir, sess.AccountDir)
			fresh := read && !batch && !resume && (dir == "" || codexIn[place] == 1)
			// A resume's own rollout began before it: one the directory
			// shows is another's, or its /new.
			if path == "" && !batch && !resume && dir != "" && codexIn[place] == 1 && env.codexHome != "" {
				var ambiguous bool
				path, ambiguous = s.agents.codexInDir(env.codexHome, dir, started, now)
				fresh = !ambiguous
				// A session that started here after this one and exited
				// owns any rollout begun since it started.
				if at, ok := s.codexNeighbour(place, key, started); ok && path != "" {
					if began := s.agents.metaOf(path).began; began.IsZero() || !began.Before(at) {
						path, fresh = "", false
					}
				}
				// A rollout begun while matchblox was down, for a session
				// that ran through it, may be a neighbour's it never saw.
				if began := s.agents.metaOf(path).began; path != "" && !s.codexUntil.IsZero() && started.Before(s.codexFirst) &&
					began.After(s.codexUntil) && began.After(started) && began.Before(s.codexFirst) {
					path, fresh = "", false
				}
				// A /resume in the TUI, or a /new, writes another session
				// after its own.
				if k, ok := statKey(path); ok && s.agents.codexDisplaced(env.codexHome, []string{dir}, s.agents.metaOf(path).id, k.mtime, started, now) {
					path, fresh = "", false
				}
			}
			sess.Context = "unmeasured"
			if fresh || path != "" {
				sess.Context = "fresh"
			}
			var lim *limits.Reading
			if path != "" {
				sess.Transcript = path
				meta := s.agents.metaOf(path)
				sess.SessionID = meta.id // z parks it by this id
				if versionSegment.MatchString(meta.version) {
					sess.Version, sess.VersionWhy = meta.version, ""
				}
				var u Usage
				var found codexFound
				switch u, lim, found = s.agents.codexUsage(path); found {
				case codexMeasured:
					s.measured(&sess, u, "codex:"+path, now)
				case codexNotInTail:
					sess.Context = "unmeasured"
				}
			}
			lims.add(sess, limits.SourceCodex, lim)
		case CursorAgent:
			sess.Account, sess.Provider = s.accounts.cursorAccount(env), "cursor"
			sess.EnvAPIKey = env.apiKey
			s.tag(&sess, agent, env)
			sess.Context = "unmeasured"
			tmux, _ := s.FS.Environ(pid, "TMUX")
			socket, _, _ := strings.Cut(tmux, ",")
			started := now.Add(-time.Duration((uptime - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
			// A reading from before the process started is an earlier
			// session's in the same pane.
			if r, ok := limits.ReadCursor(s.LimitsDir, socket, paneID); ok && s.LimitsDir != "" && !r.At.Before(started) {
				sess.SessionID, sess.Context = r.SessionID, "fresh"
				if r.Window > 0 {
					s.measured(&sess, Usage{Model: r.Model, Tokens: r.Tokens, Window: r.Window, At: r.At}, "cursor:"+r.SessionID, now)
				} else {
					sess.Model = label(r.Model)
				}
			}
			// Each login has its own month: an account never gets the
			// default's reading.
			var usage *limits.Reading
			reads := s.CursorUsage != nil && s.CursorUsage.Reads(sess.AccountDir)
			if reads {
				usage = s.CursorUsage.Reading(sess.AccountDir, now)
			}
			lims.add(sess, limits.SourceCursor, usage)
			// With Cursor's usage off, no hint: the limits would not show.
			// A read that found no token made no call: nothing has to
			// answer, and the token is read again every 30 s. A read that
			// failed otherwise made no call either. A read still running, or
			// a call, waits for Cursor's API.
			switch {
			case reads && sess.SigningIn:
				lims.fix(sess, limitsSigningIn)
			case reads && s.CursorUsage.SignedOut(sess.AccountDir):
				lims.fix(sess, cursorSignedOut)
			case reads && s.CursorUsage.ReadFailed(sess.AccountDir):
				lims.fix(sess, cursorUnreadable)
			case reads:
				lims.fix(sess, cursorNotAnswered)
			}
		case "opencode":
			sess.Context = "unmeasured"
			if s.LimitsDir != "" {
				if rep, ok := s.opencode.report(filepath.Join(s.LimitsDir, "opencode"), pid); ok && s.ownReport(rep.StartedAt, p, uptime, now) {
					reportOpencode(&sess, rep, now)
				}
			}
			if opencodeIn[sess.Cwd] != 1 {
				break
			}
			started := now.Add(-time.Duration((uptime - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
			data := filepath.Join(env.dataHome, "opencode")
			if env.dataHome == "" {
				break
			}
			switch oc, n := s.opencode.session(data, sess.Cwd, started.UnixMilli()); n {
			case 0:
				sess.Context = "fresh" // its first session is written at the first prompt
			case 1:
				sess.Context = "fresh"
				if u, provider, ok := s.opencode.usage(data, env.cacheHome, oc.ID); ok {
					sess.Account, sess.Provider = s.accounts.opencodeAccount(env, provider), label(provider)
					s.measured(&sess, u, "opencode:"+oc.ID, now)
					lims.add(sess, limits.SourceOpenCode, nil)
				}
			}
		default:
			sess.Context = "unmeasured"
		}
		if sess.Name == "" {
			sess.Name = tmuxName(pane, agent)
		}
		// Codex has a session id but no hooks: only its pane tells busy.
		switch {
		case paneID == "":
		case sess.SessionID == "" || agent == "codex":
			fromPane = append(fromPane, len(snap.Sessions))
		default:
			atMenu = append(atMenu, len(snap.Sessions))
		}
		sess.Do, sess.Why = s.Rules.suggest(sess)
		snap.Sessions = append(snap.Sessions, sess)
	}
	s.readPanes(snap.Sessions, fromPane, now)
	s.readMenus(snap.Sessions, atMenu)
	snap.Children = linkChildren(snap.Sessions, snap.Children)
	snap.Limits = lims.build(now, s.Cfg.Limits.Quiet)
	for key := range s.envs {
		if !alive[key] {
			delete(s.envs, key)
		}
	}
	for key := range s.tags {
		if !alive[key] {
			delete(s.tags, key)
		}
	}
	for key := range s.panes {
		if !alive[key] {
			delete(s.panes, key)
		}
	}
	for key := range s.longCtx {
		if !alive[key] {
			delete(s.longCtx, key)
		}
	}
	s.opencode.pruneReports(alive)
	for key := range s.screens {
		if !alive[key] {
			delete(s.screens, key)
		}
	}
	seen := map[string]bool{}
	for _, x := range snap.Sessions {
		seen[x.SessionID] = true
	}
	for id := range s.burn {
		if !s.burnLive[id] {
			delete(s.burn, id)
		}
	}
	clear(s.burnLive)
	for _, p := range panes {
		// The stoker's server is matchblox's own: none of its panes is
		// the builder's to use.
		if sv, _ := SplitPane(p.ID); !hosting[p.ID] && sv == "" {
			snap.IdlePanes = append(snap.IdlePanes, IdlePane{p.ID, p.Target, p.Command, p.Path})
		}
	}
	sort.Slice(snap.Exited, func(i, j int) bool { return snap.Exited[i].PID < snap.Exited[j].PID })
	sort.Slice(snap.Sessions, func(i, j int) bool {
		a, b := snap.Sessions[i], snap.Sessions[j]
		if a.ContextPct != b.ContextPct {
			return a.ContextPct > b.ContextPct
		}
		return a.Pane < b.Pane
	})
}

// cursorNotAnswered is the fix of Cursor's limits while its token is read,
// or after a call to its API that gave no reading yet.
const cursorNotAnswered = "Grok Build's API has not answered yet"

// cursorSignedOut is the fix of Cursor's limits once a read found no login token:
// matchblox reads it again every 30 s.
const cursorSignedOut = "no Grok Build login token read yet"

// cursorUnreadable is the fix of Cursor's limits once a read of its login
// token ended in an error other than a missing login (a denied Keychain): no
// call was made, and the token is read again after the interval.
const cursorUnreadable = "Grok Build's login token could not be read"

// agentName is the configured agent a process runs, or "". An agent looks
// different in /proc depending on how it was installed: a native binary or
// a Python entry point has the agent's process name; a node agent started
// by a wrapper keeps the name in argv[0] while its process name is node's
// "MainThread"; an npm script runs as `node <path>/<agent>`. Cursor's
// `agent` launcher is node with the launcher's path in argv[0] and Cursor's
// index.js after it. The argv half is read once per process and kept while
// its process name stays the same. Codex's app-server daemon is not a
// session: it runs no conversation of its own.
func (s *Sampler) agentName(pid int, p procfs.Proc) string {
	return s.agentRef(pid, p).name
}

// agentRef is what agentName reads of a process: the agent it runs, and
// whether it is Codex's app-server daemon.
func (s *Sampler) agentRef(pid int, p procfs.Proc) agentRef {
	key := procKey{pid, p.StartTime}
	if c, ok := s.names[key]; ok && c.comm == p.Comm {
		return c
	}
	name, daemon := "", false
	argv := s.FS.Argv(pid)
	if s.isAgent(p.Comm) {
		name = p.Comm
		if name == "codex" && codexDaemon(argv, 0) {
			name, daemon = "", true
		}
	} else if len(argv) > 0 {
		cmd, at := program(argv)
		switch {
		case s.isAgent(cmd):
			name = cmd
		case s.isAgent(CursorAgent) && cursorLauncher(argv):
			name = CursorAgent
		}
		if name == CursorAgent && cursorPrint(argv) {
			name = ""
		}
		if name == "codex" && codexDaemon(argv, at) {
			name, daemon = "", true
		}
	}
	ref := agentRef{comm: p.Comm, name: name, daemon: daemon}
	if name != "" {
		exe, _ := s.FS.Exe(pid) // none: the argv alone
		ref.version, ref.versionWhy = versionOf(name, exe, argv)
	}
	s.names[key] = ref
	return ref
}

// program is the name of the program argv runs, and its place in argv: the
// script when an interpreter runs one, "" when that has none.
func program(argv []string) (name string, at int) {
	name = filepath.Base(argv[0])
	if !interpreter(name) {
		return name, 0
	}
	for i, a := range argv[1:] {
		if !strings.HasPrefix(a, "-") {
			return filepath.Base(a), i + 1
		}
	}
	return "", 0
}

// RunsAgent tells if a process named comm that runs argv is one of agents,
// in any form: also a print run and a daemon, which are no sessions.
func RunsAgent(agents []string, comm string, argv []string) bool {
	if slices.Contains(agents, comm) {
		return true
	}
	if len(argv) == 0 {
		return false
	}
	name, _ := program(argv)
	return slices.Contains(agents, name) ||
		slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, "/cursor-agent/versions/") })
}

type agentRef struct {
	comm, name          string
	daemon              bool // Codex's app-server daemon
	version, versionWhy string
}

// WindowNamed: p's window has a name of its own, not the one tmux gives it
// after the command it runs.
func WindowNamed(p Pane, agent string) bool {
	w := p.Window
	return w != "" && w != p.Command && w != filepath.Base(p.Command) && w != agent
}

// tmuxName names an agent that keeps no name of its own as its tmux window,
// which a rename sets; a window tmux named after the command it runs gives
// way to the session's name, and no pane to the agent's.
func tmuxName(p Pane, agent string) string {
	if WindowNamed(p, agent) {
		return p.Window
	}
	if session, _, ok := strings.Cut(p.Target, ":"); ok && session != "" {
		return session
	}
	return agent
}

// CursorAgent is Cursor's CLI, by the command its installer adds beside
// `agent`.
const CursorAgent = "cursor-agent"

// cursorPrint: argv is a print run of Cursor's CLI (-p), a script's, with
// no one at it: no session.
func cursorPrint(argv []string) bool {
	for _, a := range argv[1:] {
		if a == "-p" || a == "--print" || strings.HasPrefix(a, "--print=") {
			return true
		}
	}
	return false
}

// codexPlace is where Codex sessions can take each other's rollout: their
// directory within one Codex home. The default home's is the directory
// alone, as codexSeen files from before accounts keep it.
func codexPlace(dir, accountDir string) string {
	if accountDir == "" {
		return dir
	}
	return accountDir + "\x00" + dir
}

// codexNeighbour is when the first Codex session started in place after the
// one of key did, now exited (a live one is counted in codexIn): a
// rollout begun there since is maybe its.
func (s *Sampler) codexNeighbour(place string, key procKey, started time.Time) (first time.Time, ok bool) {
	for k, at := range s.codexSeen[place] {
		if k != key && !at.Before(started) && (!ok || at.Before(first)) {
			first, ok = at, true
		}
	}
	return first, ok
}

// codexBatch: argv runs Codex without a person at it, a subcommand that
// is no session of its own.
func codexBatch(argv []string) bool {
	w := codexWords(argv)
	if len(w) == 0 {
		return false
	}
	switch w[0] {
	case "exec", "e", "review", "mcp-server", "mcp", "app-server", "proto":
		return true
	}
	return false
}

// cursorLauncher: argv runs Cursor's CLI, whatever its argv[0]. Its
// worker-server runs the same script and is no session: it outlives the
// `agent -p` that started it.
func cursorLauncher(argv []string) bool {
	cursor := false
	for _, a := range argv[1:] {
		if a == "worker-server" {
			return false
		}
		if strings.HasSuffix(a, "/index.js") && strings.Contains(a, "/cursor-agent/versions/") {
			cursor = true
		}
	}
	return cursor
}

// codexDaemon: argv runs Codex's app-server daemon, the argument after the
// command at argv[at] is "app-server".
func codexDaemon(argv []string, at int) bool {
	return len(argv) > at+1 && argv[at+1] == "app-server"
}

// interpreter tells a program that runs an agent's script: its argv[0] is
// the interpreter and the agent is the first argument that is not a flag.
func interpreter(cmd string) bool {
	switch cmd {
	case "node", "nodejs", "bun", "deno", "ruby", "perl":
		return true
	}
	return strings.HasPrefix(cmd, "python")
}

// readableAs is the process to read pid's folder and environment from,
// and that folder. An agent that makes itself non-dumpable (Cursor's CLI)
// hides both: its nearest ancestor that shows a folder started it there,
// with the environment it inherited. The walk ends at the pane's own
// process, the child of the tmux server. pid is kept, with "", when none
// shows one.
func (s *Sampler) readableAs(pid int) (int, string) {
	if cwd := s.FS.Cwd(pid); cwd != "" {
		return pid, cwd
	}
	for cur, hops := pid, 0; hops < maxHops; hops++ {
		p, ok := s.FS.Proc(cur)
		if !ok || p.PPID <= 1 {
			break
		}
		if up, ok := s.FS.Proc(p.PPID); !ok || strings.HasPrefix(up.Comm, "tmux") {
			break // cur is the pane's own process
		}
		cur = p.PPID
		if cwd := s.FS.Cwd(cur); cwd != "" {
			return cur, cwd
		}
	}
	return pid, ""
}

// screen is what an agent's pane showed, and since when.
type screen struct {
	text    string
	changed time.Time
}

// readPanes fills the sessions that have no adapter from their panes: busy
// while the pane changes (every agent animates while it works), idle since
// the last change, and what the agent said last. A pane seen for the first
// time has no state yet. An agent that reports its own state takes only
// what it said last.
func (s *Sampler) readPanes(sessions []Session, idx []int, now time.Time) {
	if len(idx) == 0 {
		return
	}
	ids := make([]string, len(idx))
	for i, j := range idx {
		ids[i] = sessions[j].Pane
	}
	text := s.Capture(ids)
	for _, j := range idx {
		sess := &sessions[j]
		t, ok := text[sess.Pane]
		if !ok {
			continue
		}
		var kind said.Kind
		sess.LastLine, kind = said.Screen(t)
		sess.Wait, sess.WaitTool = waitOf(t)
		readPrompt(sess, t)
		if sess.Reported {
			continue // the agent's own report says if it works or what it waits for
		}
		key := procKey{sess.PID, sess.Start}
		prev, seen := s.screens[key]
		switch {
		case !seen:
			s.screens[key] = screen{t, now}
		case t != prev.text:
			s.screens[key] = screen{t, now}
			sess.Busy, sess.Status = true, "busy"
		default:
			sess.Status, sess.Idle = "idle", now.Sub(prev.changed).Truncate(time.Second)
		}
		sess.FromPane = true
		sess.Asks, sess.Permits = kind == said.Asks, kind == said.Permits
	}
}

// readMenus reads the panes of the sessions that tell their own state, for
// a drawn approval menu only: no hook or report may tell one. Claude Code
// reports busy at a PreToolUse hook's confirmation menu. The menu's
// question is the line to show.
func (s *Sampler) readMenus(sessions []Session, idx []int) {
	if len(idx) == 0 {
		return
	}
	ids := make([]string, len(idx))
	for i, j := range idx {
		ids[i] = sessions[j].Pane
	}
	text := s.Capture(ids)
	for _, j := range idx {
		sess := &sessions[j]
		if line, ok := said.Menu(text[sess.Pane]); ok {
			sess.Permits, sess.LastLine = true, line
		}
		sess.Wait, sess.WaitTool = waitOf(text[sess.Pane])
		if t, ok := text[sess.Pane]; ok {
			readPrompt(sess, t)
		}
	}
}

// readPrompt reads what sess asks the person from its screen: the question
// tool's call it waits on, else the menu it draws, with the plan a plan
// menu asks to approve. The mode its footer shows wins over its
// transcript's.
func readPrompt(sess *Session, screen string) {
	switch p := said.PromptOf(screen, sess.Agent); {
	case sess.Ask != nil:
		sess.Prompt = &said.Prompt{Kind: said.PromptQuestion, Questions: sess.Ask.Questions, Ask: sess.Ask.ID, Typed: true}
	case p != nil && p.Kind == said.PromptPlan:
		p.Plan = sess.plan
		sess.Prompt = p
	default:
		sess.Prompt = p
	}
	if m := said.Mode(screen, sess.Agent); m != "" {
		sess.Mode = m
	}
}

func waitOf(screen string) (string, string) {
	w, tool := said.WaitOf(screen)
	return w.String(), tool
}

func (s *Sampler) isAgent(name string) bool {
	for _, a := range s.Agents {
		if name == a {
			return true
		}
	}
	return false
}

// ownerPane prefers the pane the agent recorded in its session file, then
// TMUX_PANE from its environment (both survive re-parenting), and falls back
// to walking up to a pane's shell. Pane ids repeat across tmux servers: an
// agent whose TMUX names another server takes only a pane it descends from,
// and one of the stoker's server (stokers) takes its pane there, with the
// server in its id. An agent below a tmux server short of a listed pane runs
// on a server matchblox does not list: its pane ids are that server's, so
// it takes none, whatever its environment claims.
func (s *Sampler) ownerPane(pid int, key procKey, procs map[int]procfs.Proc, byPID map[int]Pane, server, stokers Pane) string {
	ours, on := true, ""
	walked, foreign := "", false
	for cur, hops := pid, 0; cur > 1 && hops < maxHops; hops++ {
		if p, ok := byPID[cur]; ok {
			walked = p.ID
			break
		}
		q, ok := procs[cur]
		if !ok {
			break
		}
		if cur != pid && strings.HasPrefix(q.Comm, "tmux") {
			foreign = true
			break
		}
		cur = q.PPID
	}
	// TMUX is "<socket>,<server pid>,<session>": an agent can outlive its
	// server, and a new server can take the same socket path.
	if v, ok := s.FS.Environ(pid, "TMUX"); ok {
		sock, rest, _ := strings.Cut(v, ",")
		spid, _, _ := strings.Cut(rest, ",")
		switch {
		case stokers.Socket != "" && sock == stokers.Socket:
			ours = stokers.Server == "" || spid == stokers.Server
			on = s.Stoker
		case server.Socket != "":
			ours = sock == server.Socket && (server.Server == "" || spid == server.Server)
		}
	}
	if foreign && on == "" {
		return ""
	}
	if dir := s.envOf(pid, key).claudeDir; dir != "" && ours {
		if e, ok := s.agents.entry(dir, pid); ok && e.Tmux != "" {
			if i := strings.LastIndexByte(e.Tmux, '.'); i >= 0 && strings.HasPrefix(e.Tmux[i+1:], "%") {
				return OnServer(e.Tmux[i+1:], on)
			}
		}
	}
	if v, ok := s.FS.Environ(pid, "TMUX_PANE"); ok && ours {
		return OnServer(v, on)
	}
	return walked
}

// treeCPU is the CPU of root's process tree, and the pids under root.
func (s *Sampler) treeCPU(root int, procs map[int]procfs.Proc, children map[int][]int, dt float64) (float64, []int) {
	var ticks uint64
	var tree []int
	stack := []int{root}
	for len(stack) > 0 {
		pid := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		p := procs[pid]
		if pid != root {
			tree = append(tree, pid)
		}
		if prev, ok := s.prevProc[pid]; ok && prev.StartTime == p.StartTime && p.Ticks >= prev.Ticks {
			ticks += p.Ticks - prev.Ticks
		}
		stack = append(stack, children[pid]...)
	}
	if dt == 0 {
		return 0, tree
	}
	return 100 * float64(ticks) / procfs.ClockTicks / dt, tree
}

func (s *Sampler) homeAs() string {
	if s.HomeAs != "" {
		return s.HomeAs
	}
	return s.Home
}

// backgroundShells are the shells Claude Code's Bash tool started under the
// agent and still runs: its children that source a shell snapshot.
func (s *Sampler) backgroundShells(pid int, procs map[int]procfs.Proc, children map[int][]int, uptime float64, now time.Time) []Shell {
	var out []Shell
	for _, c := range children[pid] {
		cmd := s.FS.Cmdline(c)
		if !strings.Contains(cmd, "/shell-snapshots/snapshot-") {
			continue
		}
		sh := Shell{PID: c, Start: procs[c].StartTime, Group: procs[c].PGRP == c, Command: shellCommand(cmd)}
		if uptime > 0 {
			sh.Started = now.Add(-time.Duration((uptime - float64(procs[c].StartTime)/procfs.ClockTicks) * float64(time.Second)))
		}
		out = append(out, sh)
	}
	slices.SortFunc(out, func(a, b Shell) int { return a.Started.Compare(b.Started) })
	return out
}

// shellCommand is the command inside the Bash tool's wrapper:
// `source <snapshot> ... && eval '<command>' < /dev/null && pwd -P >| <file>`.
func shellCommand(cmdline string) string {
	_, body, ok := strings.Cut(cmdline, "eval '")
	if !ok {
		return cmdline
	}
	for _, tail := range []string{"' < /dev/null", "' && pwd -P"} {
		if i := strings.LastIndex(body, tail); i >= 0 {
			body = body[:i]
			break
		}
	}
	return strings.ReplaceAll(body, `'"'"'`, "'")
}

// claudeSession reads the session file Claude Code keeps for the process
// and the end of its transcript, in the process's config directory.
func (s *Sampler) claudeSession(sess *Session, pid int, p procfs.Proc, key procKey, env agentEnv, uptime float64, now time.Time) {
	if env.claudeDir == "" {
		return
	}
	e, ok := s.agents.entry(env.claudeDir, pid)
	if !ok || !s.ownReport(e.StartedAt, p, uptime, now) {
		return
	}
	sess.Name, sess.SessionID = e.Name, e.SessionID
	sess.Busy, sess.Status, sess.Reported = e.Status == "busy", e.Status, e.Status != ""
	if e.Status == StatusWaiting {
		sess.WaitingFor = e.WaitingFor
	}
	if e.StartedAt > 0 {
		sess.Started = time.UnixMilli(e.StartedAt)
	}
	if e.StatusUpdatedAt > 0 {
		sess.StatusAt = time.UnixMilli(e.StatusUpdatedAt)
	}
	if !sess.Busy && e.StatusUpdatedAt > 0 {
		sess.Idle = now.Sub(time.UnixMilli(e.StatusUpdatedAt)).Truncate(time.Second)
	}
	sess.Context = "fresh"
	u, ok := s.agents.usageOf(env.claudeDir, e.SessionID, e.Cwd)
	if !ok {
		return
	}
	sess.Progress, sess.LastLine, sess.Asks, sess.turnAt = u.Progress, u.LastLine, u.Asks, u.At
	sess.Said, sess.Ask, sess.TurnEnded, sess.Failed = u.Said, u.Ask, u.Ended, u.Failed
	sess.plan, sess.Mode = u.Plan, u.Mode
	if !u.Ended.IsZero() && sess.Busy {
		// Claude Code's registry says busy while background work runs; the
		// transcript says whether a turn does. A subagent still working
		// starts the next turn by itself: the session works through it. A
		// shell does not. An idle registry says no work runs, whatever the
		// turn's end counted then.
		sess.Agents = u.Background
		sess.Status = StatusAgents
		if u.Background == 0 {
			sess.Busy, sess.Status = false, "idle"
		}
		sess.Idle = now.Sub(u.Ended).Truncate(time.Second)
	}
	if u.Out.After(now) {
		sess.Out, sess.OutWindow, sess.outAt = u.Out, u.OutWindow, u.outAt
	}
	sess.Transcript = s.agents.transcript(env.claudeDir, e.SessionID, e.Cwd)
	if s.LimitsDir != "" {
		u.Window = limits.SessionWindow(s.LimitsDir, e.SessionID)
	}
	if u.Window == 0 {
		long, ok := s.longCtx[key]
		if !ok {
			get := func(k string) (string, bool) { return s.FS.Environ(pid, k) }
			long = longContext(modelSetting(s.FS.Cmdline(pid), get, e.Cwd, env.claudeDir))
			s.longCtx[key] = long
		}
		if long {
			u.Window = 1_000_000
		}
	}
	s.measured(sess, u, e.SessionID, now)
}

// measured sets the context use against the window of the session (see
// window). Without a window it is not measured, never a guess.
func (s *Sampler) measured(sess *Session, u Usage, burnKey string, now time.Time) {
	sess.Model, sess.Tokens, sess.Window = label(u.Model), u.Tokens, s.window(u)
	if sess.Window <= 0 {
		sess.Context = "unmeasured"
		return
	}
	sess.Context = "known"
	sess.ContextPct = 100 * float64(u.Tokens) / float64(sess.Window)
	sess.Burn30m = s.trackBurn(burnKey, now, u.Tokens)
	s.burnLive[burnKey] = true
}

// underAgent: p runs below another agent, or below Codex's app-server
// daemon, whose `codex exec` in a shell is its own work.
func (s *Sampler) underAgent(p procfs.Proc, procs map[int]procfs.Proc) bool {
	for cur, hops := p.PPID, 0; cur > 1 && hops < 64; hops++ {
		pp, ok := procs[cur]
		if !ok {
			return false
		}
		if ref := s.agentRef(cur, pp); ref.name != "" || ref.daemon {
			return true
		}
		cur = pp.PPID
	}
	return false
}

// trackBurn returns how many tokens the session's context grew in the last
// 30 minutes, keeping at most one point a minute.
func (s *Sampler) trackBurn(id string, now time.Time, tokens int) int {
	pts := s.burn[id]
	if n := len(pts); n > 0 && now.Sub(pts[n-1].at) < time.Minute {
		pts[n-1] = tokenPoint{now, tokens}
	} else {
		pts = append(pts, tokenPoint{now, tokens})
	}
	for len(pts) > 1 && now.Sub(pts[1].at) >= 30*time.Minute {
		pts = pts[1:]
	}
	s.burn[id] = pts
	return max(tokens-pts[0].tokens, 0)
}

// suggest: a session left idle while holding context should be cleared;
// one near its window should compact before its next turn hits the limit,
// unless the plan's limit stops it (a compact needs the model).
func (r Rules) suggest(s Session) (do, why string) {
	switch {
	case s.Tokens == 0:
		return "", ""
	case !s.Busy && s.Idle >= r.ClearStale:
		return "clear", "idle " + Human(s.Idle) + " (clear after " + Human(r.ClearStale) + ")"
	case !s.Busy && s.Idle >= r.ClearIdle && s.ContextPct >= r.ClearMinPct:
		return "clear", "idle " + Human(s.Idle) + " holding " + pct(s.ContextPct) + " context"
	case r.Full().Reached(s) && s.Out.IsZero():
		return "compact", "context " + Kilo(s.Tokens) + " · " + pct(s.ContextPct) + " (compact at " + r.Full().String() + ")"
	}
	return "", ""
}

func pct(f float64) string { return strconv.Itoa(int(f+0.5)) + "%" }

// Human renders a duration as its two largest units, dropping a zero
// second unit: 2h14m, 6d2h, 1d, 41m, 3s.
func Human(d time.Duration) string {
	d = d.Truncate(time.Second)
	two := func(a time.Duration, ua string, b time.Duration, ub string) string {
		out := strconv.Itoa(int(a)) + ua
		if b > 0 {
			out += strconv.Itoa(int(b)) + ub
		}
		return out
	}
	day := 24 * time.Hour
	switch {
	case d >= day:
		return two(d/day, "d", d%day/time.Hour, "h")
	case d >= time.Hour:
		return two(d/time.Hour, "h", d%time.Hour/time.Minute, "m")
	case d >= time.Minute:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	return strconv.Itoa(int(d/time.Second)) + "s"
}

// registrySlack is how much earlier than its process an agent may say it
// started: the agent writes its file after the process starts, and clocks
// round.
const registrySlack = 30 * time.Second

// ownReport tells if a report by pid, one that says it started at
// startedAt (Unix ms), belongs to this process. An agent that died without
// removing ~/.claude/sessions/<pid>.json (or its OpenCode plugin's report)
// leaves its status there, and a new process with the same pid must not
// take it: the console would show a fresh agent as stale and offer to end
// it.
func (s *Sampler) ownReport(startedAt int64, p procfs.Proc, uptime float64, now time.Time) bool {
	if !s.OwnEntries || startedAt == 0 || uptime == 0 {
		return true // nothing to compare: the file is the only evidence
	}
	started := now.Add(-time.Duration((uptime - float64(p.StartTime)/procfs.ClockTicks) * float64(time.Second)))
	return !time.UnixMilli(startedAt).Before(started.Add(-registrySlack))
}

// reportOpencode takes an OpenCode's state from its plugin's report: it
// decides over the pane, which still gives what the agent said last.
func reportOpencode(sess *Session, rep opencodeReport, now time.Time) {
	sess.Reported, sess.Status = true, rep.Status
	sess.Busy = rep.Status == "busy" || rep.Status == StatusRetry
	switch rep.Status {
	case StatusWaiting:
		sess.WaitingFor = rep.WaitingFor
	case StatusRetry:
		sess.Retry, sess.RetryAt = rep.Attempt, time.UnixMilli(rep.Next)
	}
	if rep.StatusUpdatedAt > 0 {
		sess.StatusAt = time.UnixMilli(rep.StatusUpdatedAt)
	}
	if !sess.Busy && rep.StatusUpdatedAt > 0 {
		sess.Idle = now.Sub(time.UnixMilli(rep.StatusUpdatedAt)).Truncate(time.Second)
	}
}

// How long a session sits idle before its state word ages.
const (
	ColdAfter  = 24 * time.Hour
	StaleAfter = 7 * 24 * time.Hour
)

// Age is the state word of a session: busy, or idle, cold and stale as
// its idle time grows.
func (s Session) Age() string {
	switch {
	case s.Busy:
		return "busy"
	case s.Idle >= StaleAfter:
		return "stale"
	case s.Idle >= ColdAfter:
		return "cold"
	}
	return "idle"
}

// limitSources gathers the newest reading of each account the sessions run
// under.
type limitSources map[[3]string]*limitSource

type limitSource struct {
	provider, account, dir, source string
	r                              *limits.Reading
	fix                            string // replaces the source's fix while there is no reading
}

func (l limitSources) fix(s Session, fix string) {
	if x, ok := l[[3]string{s.Provider, s.Account, s.AccountDir}]; ok && x.r == nil {
		x.fix = fix
	}
}

// add counts a session's account. An API key has no plan limits: no line.
func (l limitSources) add(s Session, source string, r *limits.Reading) {
	if s.Account == "API key" {
		return
	}
	k := [3]string{s.Provider, s.Account, s.AccountDir}
	cur, ok := l[k]
	if !ok {
		l[k] = &limitSource{provider: s.Provider, account: s.Account, dir: s.AccountDir, source: source, r: r}
		return
	}
	if r != nil && (cur.r == nil || r.At.After(cur.r.At)) {
		cur.r, cur.source = r, source
	}
}

func (l limitSources) build(now time.Time, q limits.Quiet) []limits.Account {
	out := make([]limits.Account, 0, len(l))
	for _, x := range l {
		a := limits.Build(x.provider, x.account, x.source, x.r, now, q)
		a.Dir = x.dir
		if a.State == limits.Unmeasured && x.fix != "" && x.account != "API key" {
			a.Fix = x.fix
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		if out[i].Account != out[j].Account {
			return out[i].Account < out[j].Account
		}
		return out[i].Dir < out[j].Dir
	})
	return out
}

// asProcess names a path under Home as the agent processes name it: the
// status-line tap runs inside them.
func (s *Sampler) asProcess(path string) string {
	if s.HomeAs == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, s.Home); ok {
		return s.HomeAs + rest
	}
	return path
}
