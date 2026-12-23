// Package config loads the per-machine goals. The file is local and never
// part of the repository: thresholds describe one machine, not the tool.
package config

import (
	"errors"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"

	"github.com/blox-eng/matchblox/internal/limits"
)

// Duration reads "30s", "2m", "24h" from TOML.
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	d.Duration = v
	return err
}

type Config struct {
	Interval      Duration `toml:"interval"`
	Agents        []string `toml:"agents"`
	LatencyTarget string   `toml:"latency_target"`
	Sessions      Sessions `toml:"sessions"`
	Alerts        Alerts   `toml:"alerts"`
	Orphans       Orphans  `toml:"orphans"`
	Groups        []Group  `toml:"groups"`
	Git           Git      `toml:"git"`
	History       History  `toml:"history"`
	Hooks         Hooks    `toml:"hooks"`
	Stoker        Stoker   `toml:"stoker"`
	Limits        Limits   `toml:"limits"`
	Ships         Ships    `toml:"ships"`
	Push          Push     `toml:"push"`
	Chains        Chains   `toml:"chains"`
	Update        Update   `toml:"update"`
	Review        Review   `toml:"review"`
	Recover       Recover  `toml:"recover"`
}

const (
	UpdateOffer = "offer"
	UpdateAuto  = "auto"
	UpdateOff   = "off"
)

// Update is what the host does about a newer release.
type Update struct {
	Mode string `toml:"mode"` // "offer" (default), "auto" or "off"
}

// ModeOr is the mode, "offer" when the file names none.
func (u Update) ModeOr() string {
	if u.Mode == "" {
		return UpdateOffer
	}
	return u.Mode
}

// Review says when a match's push waits for the owner to read it.
type Review struct {
	Gate  string                `toml:"gate"`  // "off", "sensitive" (default), "careful" or "every"
	Repos map[string]RepoReview `toml:"repos"` // by "owner/name"
	// Surfaces are path globs by label. A label named here replaces that
	// label's default globs; the other labels keep theirs.
	Surfaces map[string][]string `toml:"surfaces"`
	// Learn is whether a sent review's comments go to the agent CLI to
	// propose rules: "auto" (default) or "off".
	Learn string `toml:"learn"`
}

const (
	LearnAuto = "auto"
	LearnOff  = "off"
)

// LearnOr is the learn mode, "auto" when the file names none.
func (r Review) LearnOr() string {
	if r.Learn == "" {
		return LearnAuto
	}
	return r.Learn
}

// RepoReview is one repository's own stop.
type RepoReview struct {
	Gate string `toml:"gate"`
}

// StopFor is the repository's own gate, else the one gate. A key names
// the repository in any case, as GitHub does; one in the same case wins.
func (r Review) StopFor(repo string) string {
	if g := r.Repos[repo].Gate; g != "" {
		return g
	}
	keys := slices.Sorted(maps.Keys(r.Repos))
	for _, k := range keys {
		if g := r.Repos[k].Gate; g != "" && strings.EqualFold(k, repo) {
			return g
		}
	}
	return r.Gate
}

// SurfacesOrDefault is the default surfaces with the file's labels laid over.
func (r Review) SurfacesOrDefault() map[string][]string {
	s := make(map[string][]string, len(defaultSurfaces)+len(r.Surfaces))
	for label, globs := range defaultSurfaces {
		s[label] = slices.Clone(globs)
	}
	for label, globs := range r.Surfaces {
		s[label] = slices.Clone(globs)
	}
	return s
}

var defaultSurfaces = map[string][]string{
	"auth":          {"**/auth/**", "**/login/**", "**/session*", "**/session*/**"},
	"money":         {"**/billing/**", "**/payment*/**"},
	"uploads":       {"**/upload*/**"},
	"webhooks":      {"**/webhook*/**"},
	"secrets":       {"**/.env*", "**/*secret*", "**/*secret*/**", "**/*.pem", "**/*.key"},
	"ci":            {".github/workflows/**", ".gitlab-ci.yml", ".circleci/**"},
	"agent-tools":   {"**/.claude/**", "AGENTS.md", "CLAUDE.md", "**/hooks/**"},
	"personal-data": {"**/users/**", "**/people/**"},
	"migrations":    {"**/migrations/**", "**/*.sql"},
	"lockfiles":     {"go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock"},
}

func validStop(gate string) error {
	switch gate {
	case "off", "sensitive", "careful", "every":
		return nil
	}
	return errors.New(`is "` + gate + `": use off, sensitive, careful or every`)
}

// Recover says what matchblox does when an agent's session ends because the
// OS killed it.
type Recover struct {
	Auto bool `toml:"auto"` // false: mark the session, and recover only on a request
	// Causes are the ends that recover: "oom" (the OS killed it for memory)
	// and "crash" (a signal, or an exit status other than 0 and 130).
	Causes        []string `toml:"causes"`
	MaxPerHour    int      `toml:"max_per_hour"`    // recoveries of one session in one hour; then recover is off for it
	WaitForMemory int      `toml:"wait_for_memory"` // percent of memory in use; recover waits until use is below it
	Delay         Duration `toml:"delay"`           // the wait after the kill
	SamePane      bool     `toml:"same_pane"`       // open the dead pane again, not a new session
	Nudge         string   `toml:"nudge"`           // a line typed to the agent once it is back; empty: none
	Skip          []string `toml:"skip"`            // session names that never recover on their own
}

// Chains are the matches on one host, in any repo, that hear from each other.
type Chains struct {
	Notice bool   `toml:"notice"` // the same-repo line between its steps
	Send   string `toml:"send"`   // who send reaches: "owner" (default), "chain" or "off"
}

// Push sends the buzz and the island to the phones through the relay.
type Push struct {
	Relay string `toml:"relay"` // the relay's base URL
	// Off: no sender, and the host never opens a connection to the relay.
	Off bool `toml:"off"`
}

// Ships follows the pull requests sessions drive through CI to live.
type Ships struct {
	// Deploy names the workflows that deploy a repository, by "owner/name".
	// A repository not named is live when every run on its merge commit is
	// done and one has deploy, release or publish in its name.
	Deploy map[string][]string `toml:"deploy"`
	// Targets names the branches besides the default one that take merges, by
	// "owner/name": a merge into any other is never offered.
	Targets map[string][]string `toml:"targets"`
}

// Limits shape the forecast of each account's week.
type Limits struct {
	QuietHours string   `toml:"quiet_hours"` // "23:00-08:00": hours you do not usually work
	QuietDays  []string `toml:"quiet_days"`  // ["Sat", "Sun"]
	// CursorUsage reads Cursor's plan usage from Cursor's API. The default
	// login's token comes from Cursor auth files on every OS (and the macOS
	// Keychain as a fallback); an account's token comes from its auth.json.
	// Off by default.
	CursorUsage bool `toml:"cursor_usage"`
	// Quiet is QuietHours and QuietDays, read by Load.
	Quiet limits.Quiet `toml:"-"`
}

// Stoker compacts full sessions while the builder is away.
type Stoker struct {
	NightEnds string `toml:"night_ends"` // "07:00": n runs the stoker until then
	// Agent is the command matchblox starts the stoker agent with, on its
	// own tmux server: claude, codex, opencode or cursor-agent.
	Agent string `toml:"agent"`
	// PaneSet: the file still has the pane key of before matchblox started
	// the agent itself. It is ignored, and status says so.
	PaneSet bool `toml:"-"`
	// MaxSteps is how many messages the stoker agent may send in one run.
	MaxSteps int `toml:"max_steps"`
	// MaxChains is how many chain stokers the family runs at once.
	MaxChains int `toml:"max_chains"`
}

// Hooks run a command when something happens. The command is an argv list,
// never a shell string; the event's title and evidence are appended as two
// more arguments.
type Hooks struct {
	Alert []string `toml:"alert"` // on each new alert, e.g. ["notify-send", "matchblox"]
}

type Sessions struct {
	CompactAt float64 `toml:"compact_at"`
	// CompactTokens fills a session at this many context tokens, whichever
	// comes first with CompactAt, when the stoker has no pace for it (no
	// progress bar): a 1M window rarely reaches 85%. 0: off.
	CompactTokens int            `toml:"compact_tokens"`
	ClearIdle     Duration       `toml:"clear_idle"`
	ClearMinPct   float64        `toml:"clear_min_pct"`
	ClearStale    Duration       `toml:"clear_stale"`
	Windows       map[string]int `toml:"windows"` // model prefix -> context tokens
	// ProgressPrompt asks each new agent session for a progress bar at the
	// end of each reply, which the console shows.
	ProgressPrompt bool `toml:"progress_prompt"`
}

// Alerts: a zero threshold is off. "For" durations make an alert wait until
// the condition has held that long, so a spike does not page anyone.
type Alerts struct {
	TempOverC               float64  `toml:"temp_over_c"`
	Load1Over               float64  `toml:"load1_over"`
	Load1For                Duration `toml:"load1_for"`
	PSICPUOver              float64  `toml:"psi_cpu_over"`
	PSICPUFor               Duration `toml:"psi_cpu_for"`
	MemAvailableUnderGB     float64  `toml:"mem_available_under_gb"`
	SwapOverGB              float64  `toml:"swap_over_gb"`
	SwapWhenAvailableOverGB float64  `toml:"swap_when_available_over_gb"`
	// PowerLimitsW are the expected package limits in watts, long term then
	// short term. Empty: alert when a limit changes from its value at startup.
	PowerLimitsW []float64 `toml:"power_limits_w"`
}

// Orphans are processes re-parented to init or a user service manager that
// keep burning CPU: leaked test fixtures, forgotten loops.
type Orphans struct {
	CPUOver  float64  `toml:"cpu_over"` // percent of one core
	For      Duration `toml:"for"`
	MinAge   Duration `toml:"min_age"`
	Commands []string `toml:"commands"` // empty: any command
}

// Group sums the CPU of containers whose name matches a pattern.
type Group struct {
	Name      string `toml:"name"`
	Container string `toml:"container"` // regular expression on the container name
	re        *regexp.Regexp
}

func (g Group) Match(name string) bool { return g.re != nil && g.re.MatchString(name) }

type Git struct {
	Repos []string `toml:"repos"` // checkouts to watch besides the ones sessions use
	// ScanRoots are more folders to find repositories in, after a yes.
	ScanRoots []string `toml:"scan_roots"`
	Interval  Duration `toml:"interval"`
	Main      string   `toml:"main"`   // default branch name; empty: what the remote's HEAD names
	Remote    string   `toml:"remote"` // remote to compare against
	// CloneRoot is the folder a clone goes into: <clone_root>/<repo>.
	CloneRoot string `toml:"clone_root"`
}

type History struct {
	Log    string `toml:"log"`    // append-only CSV the console writes; "-" disables
	Source string `toml:"source"` // extra CSV with a ts column to chart (another logger)
}

func Default() Config {
	return Config{
		Interval: Duration{2 * time.Second},
		Agents:   []string{"claude"},
		Sessions: Sessions{
			CompactAt:      85,
			CompactTokens:  350_000,
			ClearIdle:      Duration{30 * time.Minute},
			ClearMinPct:    20,
			ClearStale:     Duration{24 * time.Hour},
			ProgressPrompt: true,
		},
		Alerts: Alerts{
			TempOverC: 95,
			Load1For:  Duration{2 * time.Minute},
			PSICPUFor: Duration{2 * time.Minute},
		},
		Orphans: Orphans{
			CPUOver:  80,
			For:      Duration{30 * time.Second},
			MinAge:   Duration{2 * time.Minute},
			Commands: []string{"sh", "bash", "zsh", "dash", "fish"},
		},
		Git:    Git{Interval: Duration{5 * time.Minute}, Remote: "origin", CloneRoot: "~/src"},
		Stoker: Stoker{NightEnds: "07:00", MaxSteps: 60, MaxChains: 4, Agent: "claude"},
		Limits: Limits{QuietHours: "23:00-08:00", QuietDays: []string{"Sat", "Sun"}, Quiet: defaultQuiet},
		Push:   Push{Relay: "https://matchblox.sh"},
		Chains: Chains{Notice: true, Send: "owner"},
		Review: Review{Gate: "sensitive"},
		Recover: Recover{
			Auto:          true,
			Causes:        []string{"oom"},
			MaxPerHour:    3,
			WaitForMemory: 85,
			Delay:         Duration{10 * time.Second},
			SamePane:      true,
			Skip:          []string{},
		},
	}
}

var defaultQuiet, _ = limits.ParseQuiet("23:00-08:00", []string{"Sat", "Sun"})

// Path is $XDG_CONFIG_HOME/matchblox/config.toml, defaulting to ~/.config.
func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "matchblox", "config.toml")
}

// WaysPath is the builder's ways file, next to config.toml.
func WaysPath() string { return filepath.Join(filepath.Dir(Path()), "ways.md") }

// Load overlays the file on the defaults. A missing file is not an error.
func Load(path string) (Config, error) {
	c := Default()
	md, err := toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	c.Stoker.PaneSet = md.IsDefined("stoker", "pane")
	if c.Limits.Quiet, err = limits.ParseQuiet(c.Limits.QuietHours, c.Limits.QuietDays); err != nil {
		return c, errors.New("limits.quiet_hours or quiet_days: " + err.Error())
	}
	if !c.Push.Off && !safeRelay(c.Push.Relay) {
		return c, errors.New("push.relay: " + c.Push.Relay + " is not https (plain http only to this machine)")
	}
	if !slices.Contains([]string{"owner", "chain", "off"}, c.Chains.Send) {
		return c, errors.New(`chains.send: "` + c.Chains.Send + `" is not "owner", "chain" or "off"`)
	}
	if m := c.Update.ModeOr(); m != UpdateOffer && m != UpdateAuto && m != UpdateOff {
		return c, errors.New(`update.mode: "` + m + `" is not "offer", "auto" or "off"`)
	}
	if m := c.Review.LearnOr(); m != LearnAuto && m != LearnOff {
		return c, errors.New(`review.learn: "` + m + `" is not "auto" or "off"`)
	}
	if err := validStop(c.Review.Gate); err != nil {
		return c, errors.New("review.gate " + err.Error())
	}
	for repo, r := range c.Review.Repos {
		if err := validStop(r.Gate); r.Gate != "" && err != nil {
			return c, errors.New(`review.repos."` + repo + `".gate ` + err.Error())
		}
	}
	if err := c.Recover.valid(); err != nil {
		return c, err
	}
	for i := range c.Groups {
		re, err := regexp.Compile(c.Groups[i].Container)
		if err != nil {
			return c, errors.New("groups." + c.Groups[i].Name + ": " + err.Error())
		}
		c.Groups[i].re = re
	}
	return c, nil
}

func (r Recover) valid() error {
	for _, cause := range r.Causes {
		if cause != "oom" && cause != "crash" {
			return errors.New(`recover.causes: "` + cause + `" is not "oom" or "crash"`)
		}
	}
	if r.MaxPerHour < 1 {
		return errors.New("recover.max_per_hour: " + strconv.Itoa(r.MaxPerHour) + " is less than 1: use 1 or more")
	}
	if r.WaitForMemory < 1 || r.WaitForMemory > 100 {
		return errors.New("recover.wait_for_memory: " + strconv.Itoa(r.WaitForMemory) + " is not a percent from 1 to 100")
	}
	if r.Delay.Duration < 0 {
		return errors.New("recover.delay: " + r.Delay.String() + ` is less than 0: use "0s" or more`)
	}
	if strings.ContainsFunc(r.Nudge, unicode.IsControl) {
		return errors.New("recover.nudge: has a control character or a new line: write one line of plain text")
	}
	return nil
}

// safeRelay says whether the relay may get device tokens and grants: https,
// or plain http to a loopback address, as a relay on this machine is. Empty is
// the default relay.
func safeRelay(relay string) bool {
	if relay == "" {
		return true
	}
	u, err := url.Parse(relay)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		if u.Hostname() == "localhost" {
			return true
		}
		ip := net.ParseIP(u.Hostname())
		return ip != nil && ip.IsLoopback()
	}
	return false
}
