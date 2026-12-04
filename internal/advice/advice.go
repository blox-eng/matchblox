// Package advice ranks what to do next. Every recommendation carries the
// evidence that triggered it and an action that resolves it; a finding with
// nothing to do about it is an alert, not a recommendation.
package advice

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/sample"
)

type Action struct {
	Label       string     `json:"label"`
	Steps       [][]string `json:"steps"` // run in order
	Destructive bool       `json:"destructive"`
	// Nav moves the person's own terminal to a pane or a directory. The
	// console runs it; every other step runs on the service host.
	Nav bool `json:"nav,omitempty"`
	// Guards[i], when present, must still hold right before Steps[i] runs:
	// the evidence can be minutes old. A guard that fails stops the action:
	// no step after it runs, since the keys of a sequence only mean what
	// the person read in order.
	Guards []Guard `json:"guards,omitempty"`
	// Each: every step stands alone (a batch of removals, each with its
	// own guard), so a step whose guard fails is skipped and the rest run.
	Each bool `json:"each,omitempty"`
}

// Guard is a fact a step depends on, re-checked when it runs.
type Guard struct {
	PID        int    `json:"pid,omitempty"`         // this pid is still the process
	StartTicks uint64 `json:"start_ticks,omitempty"` // that started at this time
	Worktree   string `json:"worktree,omitempty"`    // has no changes and no process inside
	Checkout   string `json:"checkout,omitempty"`    // its config names no program git would run there
	IdlePane   string `json:"idle_pane,omitempty"`   // the agent in this pane is still idle
	RestPane   string `json:"rest_pane,omitempty"`   // no turn runs here: idle, or only its subagents work
	AnswerPane string `json:"answer_pane,omitempty"` // the agent here still waits, and not at a permission prompt
	// MessagePane: agent MessagePID is still the one here, and it neither
	// asks with the question tool nor waits at a permission prompt.
	MessagePane string `json:"message_pane,omitempty"`
	MessagePID  int    `json:"message_pid,omitempty"`
	// AskPane: the agent here still waits on the question tool's call AskID.
	AskPane string `json:"ask_pane,omitempty"`
	AskID   string `json:"ask_id,omitempty"`
	// Page (from 1): the pane, captured now, shows the call's menu on this
	// page: question Page, or the review page after the last question.
	Page int `json:"page,omitempty"`
	// StokePane: the pane, read again, shows no menu, no question and no
	// draft, and nothing in the queue waits there. Typed: the draft is the
	// step's own command, which starts with Typed.
	StokePane string `json:"stoke_pane,omitempty"`
	Typed     string `json:"typed,omitempty"`
	// PeerLine: the step types a chain-mate's line. StokePane's checks hold,
	// but a session that waits for you may take it: the line wakes it.
	PeerLine bool `json:"peer_line,omitempty"`
}

type Rec struct {
	// ID names the rec across samples, so a console can ask the service to
	// act on it: a hash of the title and every step of both actions, so an
	// act never runs a step the person was not shown.
	ID       string  `json:"id"`
	Level    string  `json:"level"` // crit | warn | info
	Title    string  `json:"title"`
	Evidence string  `json:"evidence"`
	Primary  *Action `json:"primary,omitempty"`   // Enter
	Second   *Action `json:"secondary,omitempty"` // x
	score    float64
}

// Thresholds for the git findings.
const (
	pollingCores    = 0.5 // agents' git use worth a look
	sharedDirty     = 200 // dirty paths in a checkout two or more sessions share
	behindWorthPull = 1
)

func one(argv ...string) [][]string { return [][]string{argv} }

// sendKeys types keys into pane, on the tmux server the pane is on.
func sendKeys(pane string, keys ...string) []string {
	return mux.Tmux{}.Keys(pane, keys...)
}

// lane is whether pane is one of the builder's lanes. The stoker's own
// server is not: the console refuses a jump there, and the header carries
// the stoker's waits.
func lane(pane string) bool {
	server, _ := sample.SplitPane(pane)
	return pane != "" && server == ""
}

// LongShell is how long a background shell of an idle session runs before
// it is worth a look: a wait loop that matches itself never ends.
const LongShell = time.Hour

// shellRecs name the background shells a resting session left running for
// LongShell or more, and offer to end each one.
func shellRecs(snap sample.Snapshot) []Rec {
	var out []Rec
	for _, s := range snap.Sessions {
		if !s.Resting() || !lane(s.Pane) {
			continue
		}
		for _, sh := range s.Shells {
			ran := snap.At.Sub(sh.Started)
			if sh.Started.IsZero() || ran < LongShell {
				continue
			}
			r := Rec{
				Level: "warn", score: 400 + ran.Hours(),
				Title:    fmt.Sprintf("End a background shell of %s (%s) that has run %s", s.Name, s.Pane, sample.Human(ran)),
				Evidence: fmt.Sprintf("pid %d, started %s, no turn runs: %s", sh.PID, sh.Started.Local().Format("Jan 2 15:04"), sh.Command),
				Primary:  &Action{Label: "jump to the session", Nav: true, Steps: one(mux.Tmux{}.SwitchClient(s.Pane)...)},
			}
			// The command runs under the shell: only ending the shell's own
			// process group ends it too. A shell that shares a group is ended
			// from its session.
			if sh.Group {
				r.Second = &Action{Label: "end it", Steps: one("kill", "--", "-"+strconv.Itoa(sh.PID)), Destructive: true,
					Guards: []Guard{{PID: sh.PID, StartTicks: sh.Start}}}
			} else {
				r.Evidence += " (it shares a process group: end it from its session)"
			}
			out = append(out, r)
		}
	}
	return out
}

func Build(snap sample.Snapshot, git *gitscan.Report) []Rec {
	var out []Rec

	for _, o := range snap.Orphans {
		where := "no pane"
		if o.Pane != "" {
			where = "from pane " + o.Pane
			if o.PaneAlive {
				where += " (" + o.Target + ")"
			} else {
				where += ", now closed"
			}
		}
		r := Rec{
			Level: "crit", score: 1000 + o.CPU,
			Title:    fmt.Sprintf("Kill detached busy loop %d (%s)", o.PID, o.Comm),
			Evidence: fmt.Sprintf("%.0f%% CPU for %s, parent %s, %s: %s", o.CPU, sample.Human(o.HotFor), o.Parent, where, o.Cmdline),
			Second: &Action{Label: "kill", Steps: one(o.Kill...), Destructive: true,
				Guards: []Guard{{PID: o.PID, StartTicks: o.Start}}},
		}
		if o.PaneAlive && lane(o.Pane) {
			r.Primary = &Action{Label: "jump to its pane", Nav: true, Steps: one(mux.Tmux{}.SwitchClient(o.Pane)...)}
		}
		out = append(out, r)
	}

	for _, s := range snap.Sessions {
		if s.Do == "" || !lane(s.Pane) {
			continue
		}
		r := Rec{
			Level:    "warn",
			Title:    fmt.Sprintf("%s %s (%s)", capital(s.Do), s.Name, s.Pane),
			Evidence: s.Why,
			Primary:  &Action{Label: "jump to the session", Nav: true, Steps: one(mux.Tmux{}.SwitchClient(s.Pane)...)},
			score:    500 + s.ContextPct,
		}
		if s.Do == "clear" {
			r.Level, r.score = "info", 100+s.ContextPct
		}
		// Type only into a session that says it is idle: a busy one would
		// queue the command, and an Enter at a permission prompt would answer it.
		if s.Status == "idle" {
			r.Second = &Action{
				Label:       "send /" + s.Do,
				Steps:       one(sendKeys(s.Pane, "/"+s.Do, "Enter")...),
				Destructive: true,
				Guards:      []Guard{{IdlePane: s.Pane}},
			}
		}
		out = append(out, r)
	}

	out = append(out, shellRecs(snap)...)
	out = append(out, limitRecs(snap)...)
	out = append(out, alertRecs(snap)...)
	out = append(out, gitRecs(snap, git)...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	for i := range out {
		out[i].ID = recID(out[i])
	}
	return out
}

// limitRecs names, for each account whose week will not last, the session
// of that account that burns the most, else the one with the biggest
// context: a compact makes each of its turns cheaper. Without a session
// that is not cold there is nothing to act on, and no rec.
func limitRecs(snap sample.Snapshot) []Rec {
	var out []Rec
	for _, a := range snap.Limits {
		if a.Forecast == nil || a.Forecast.Lasts {
			continue
		}
		var hot *sample.Session
		for i, s := range snap.Sessions {
			// A cold session burns nothing: a compact there saves no week.
			if s.Provider != a.Provider || s.Account != a.Account || !lane(s.Pane) || s.Idle >= sample.ColdAfter {
				continue
			}
			if hot == nil || s.Burn30m > hot.Burn30m || (s.Burn30m == hot.Burn30m && s.Tokens > hot.Tokens) {
				hot = &snap.Sessions[i]
			}
		}
		if hot == nil {
			continue
		}
		left := ""
		for _, u := range a.Uses(snap.At) {
			if u.Name == "wk" {
				left = fmt.Sprintf(": %.0f%% of the week used", u.Pct)
				if u.Pct >= 100 {
					hot = nil // a spent week waits for its reset: a compact saves nothing
				}
			}
		}
		if hot == nil {
			continue
		}
		// The forecast moves each sample; the title, and so the id, does not.
		r := Rec{
			Level: "warn", score: 650,
			Title:    "The week runs short: compact " + hot.Name,
			Evidence: fmt.Sprintf("out %s · %s%s · %s", limits.When(a.Forecast.Out, snap.At, "~"), a.Account, left, cost(*hot)),
			Primary:  &Action{Label: "jump to the session", Nav: true, Steps: one(mux.Tmux{}.SwitchClient(hot.Pane)...)},
		}
		// Type only into an idle session, as the compact rec does.
		if hot.Status == "idle" {
			r.Second = &Action{Label: "send /compact", Steps: one(sendKeys(hot.Pane, "/compact", "Enter")...),
				Destructive: true, Guards: []Guard{{IdlePane: hot.Pane}}}
		}
		out = append(out, r)
	}
	return out
}

// cost says why a session is the one to compact.
func cost(s sample.Session) string {
	if s.Burn30m > 0 {
		return fmt.Sprintf("%s burns %dk tokens in 30 min, context %dk", s.Name, s.Burn30m/1000, s.Tokens/1000)
	}
	return fmt.Sprintf("%s holds the biggest context, %dk", s.Name, s.Tokens/1000)
}

// swapMargin is the RAM that must stay free after swap is read back in.
const swapMargin = 2 << 30

// alertRecs turns alerts that have a fix into recommendations.
func alertRecs(snap sample.Snapshot) []Rec {
	var out []Rec
	m := snap.Machine
	for _, a := range snap.Alerts {
		switch a.Key {
		case "swap-stuck":
			// Reading swap back needs room for all of it plus a margin.
			if m.MemAvail < m.SwapUsed+swapMargin {
				continue
			}
			out = append(out, Rec{
				Level: "info", score: 120,
				Title:    "Move swap back into RAM",
				Evidence: a.Evidence + "; the RAM is free, swapped pages make the next access slow",
				Second: &Action{
					Label:       "swapoff and swapon in a new window (sudo asks there)",
					Steps:       one(mux.Tmux{}.NewWindow("swap", "", "sudo", "sh", "-c", "swapoff -a && swapon -a")...),
					Destructive: true,
				},
			})
		case "load1", "psi-cpu":
			if len(snap.Top) == 0 {
				continue
			}
			top := snap.Top[0]
			pane, ok := strings.CutPrefix(top.Owner, "pane ")
			if !ok || !lane(pane) {
				continue
			}
			out = append(out, Rec{
				Level: "warn", score: 450 + top.CPU/10,
				Title:    fmt.Sprintf("Look at %s in pane %s", top.Comm, pane),
				Evidence: fmt.Sprintf("%s; the biggest CPU user is %s (pid %d) at %.0f%%", a.Evidence, top.Comm, top.PID, top.CPU),
				Primary:  &Action{Label: "jump to its pane", Nav: true, Steps: one(mux.Tmux{}.SwitchClient(pane)...)},
			})
		}
	}
	return out
}

func gitRecs(snap sample.Snapshot, git *gitscan.Report) []Rec {
	var out []Rec
	polling := map[string]float64{}
	for _, p := range snap.GitPolling {
		polling[p.Checkout] = p.Cores
	}
	if git == nil {
		for _, p := range snap.GitPolling {
			if p.Cores >= pollingCores {
				out = append(out, pollingRec(p.Checkout, p.Cores, -1, 0))
			}
		}
		return out
	}
	for _, repo := range git.Repos {
		var safe []gitscan.Worktree
		for i, wt := range repo.Worktrees {
			if wt.Safe {
				safe = append(safe, wt)
			}
			cores := polling[wt.Path]
			if cores >= pollingCores || (wt.Sessions >= 2 && wt.Dirty >= sharedDirty) {
				out = append(out, pollingRec(wt.Path, cores, wt.Dirty, wt.Sessions))
			}
			if i == 0 && wt.Branch == repo.Main && repo.Behind >= behindWorthPull && wt.Sessions > 0 {
				out = append(out, Rec{
					Level: "info", score: 200 + float64(repo.Behind),
					Title:    fmt.Sprintf("Update %s in %s", repo.Main, filepath.Base(repo.Path)),
					Evidence: fmt.Sprintf("%s is %d commits behind its remote and %d sessions work on it", repo.Main, repo.Behind, wt.Sessions),
					// It changes a checkout agents work in, whose config is the
					// agent's: the guard refuses one that names a program, and
					// hooks, the file monitor and any transport but https and
					// ssh are off. The runner never lets git ask for
					// credentials and stops it after two minutes.
					Second: &Action{Label: "fast-forward", Destructive: true, Guards: []Guard{{Checkout: wt.Path}}, Steps: one(
						"git", "-c", "core.hooksPath="+os.DevNull, "-c", "core.fsmonitor=false",
						"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
						"-C", wt.Path, "pull", "--ff-only")},
				})
			}
		}
		if len(safe) > 0 {
			steps := make([][]string, len(safe))
			guards := make([]Guard, len(safe))
			for i, wt := range safe {
				steps[i], guards[i] = wt.Remove, Guard{Worktree: wt.Path}
			}
			title := fmt.Sprintf("Remove %d merged worktrees of %s", len(safe), filepath.Base(repo.Path))
			ev := "their branches merged, they have no tracked or untracked changes and no process works inside (each is checked again right before its removal); ignored files such as build output go with them"
			if len(safe) == 1 {
				title = "Remove 1 merged worktree of " + filepath.Base(repo.Path)
				ev = "its branch merged, it has no tracked or untracked changes and no process works inside (it is checked again right before its removal); ignored files such as build output go with it"
			}
			total := fmt.Sprintf("%d worktrees in total", len(repo.Worktrees))
			if len(repo.Worktrees) == 1 {
				total = "1 worktree in total"
			}
			out = append(out, Rec{
				Level: "info", score: 150 + float64(len(safe)),
				Title:    title,
				Evidence: ev + "; branches and commits stay; " + total,
				Second:   &Action{Label: "remove " + strconv.Itoa(len(safe)), Steps: steps, Destructive: true, Guards: guards, Each: true},
			})
		}
	}
	return out
}

func pollingRec(checkout string, cores float64, dirty, sessions int) Rec {
	ev := fmt.Sprintf("agents spend about %.1f cores running git here", cores)
	if dirty >= 0 {
		ev += fmt.Sprintf("; %d dirty paths", dirty)
	}
	if sessions > 0 {
		ev += fmt.Sprintf("; %d sessions share it", sessions)
	}
	return Rec{
		Level: "warn", score: 400 + 100*cores + float64(dirty)/100,
		Title:    "Clean up " + checkout,
		Evidence: ev + ". Every agent's git status walks the whole dirty tree.",
		Primary:  &Action{Label: "open a shell there", Nav: true, Steps: one(mux.Tmux{}.NewWindow("", checkout)...)},
	}
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func recID(r Rec) string {
	h := sha256.New()
	h.Write([]byte(r.Title))
	for _, a := range []*Action{r.Primary, r.Second} {
		h.Write([]byte{1})
		if a == nil {
			continue
		}
		for _, step := range a.Steps {
			h.Write([]byte{0})
			h.Write([]byte(strings.Join(step, "\x00")))
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
