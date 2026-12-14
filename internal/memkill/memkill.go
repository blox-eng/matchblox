// Package memkill reads whether the OS killed an ended agent for memory:
// systemd-oomd and the kernel OOM killer on Linux, jetsam on macOS. It reads
// the logs only when asked about one end, never on a timer.
package memkill

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// bound is how long one Cause waits for all its log reads.
const bound = 3 * time.Second

// systemd catalog ids: a unit started, systemd-oomd killed processes in a
// unit, and a unit failed (UNIT_RESULT says why).
const (
	startedID    = "39f53479d3a045ac8e11786248231fbf"
	oomdKilledID = "d989611b15e44c9dbf31e3c81256e4ed"
	unitFailedID = "d9b373ed55a64feb8242e02dbe79a49c"
)

var ErrUnreadable = errors.New("the system log cannot be read")

// ErrNoKernelLog is the kernel log read empty after the user journal was
// read: the user may not read it, and no other log failed.
var ErrNoKernelLog = errors.New("the kernel log cannot be read")

// Unreadable is ErrUnreadable with the log that failed and the step that
// makes it readable. Kernel: it is ErrNoKernelLog too.
type Unreadable struct {
	Log    string
	Fix    string
	Err    error
	Kernel bool
}

func (u *Unreadable) Error() string {
	return fmt.Sprintf("%v: %s: %v. Fix: %s", ErrUnreadable, u.Log, u.Err, u.Fix)
}

func (u *Unreadable) Is(target error) bool {
	return target == ErrUnreadable || u.Kernel && target == ErrNoKernelLog
}

func (u *Unreadable) Unwrap() error { return u.Err }

// End is one agent that ended: its pid, its children's pids, its systemd
// unit ("" when unknown), when its process started (zero when unknown) and
// the window in which it ended.
type End struct {
	Unit         string
	PID          int
	Children     []int
	Started      time.Time
	Since, Until time.Time
}

// Kill is when and by what the OS killed the agent for memory.
type Kill struct {
	At time.Time
	By string
}

// Reader reads the host's logs. GOOS is the host's OS ("": runtime.GOOS).
// Run runs one command and returns its stdout (nil: exec).
type Reader struct {
	GOOS string
	Run  func(ctx context.Context, argv []string) ([]byte, error)
}

// Cause reports whether the OS killed e's agent for memory. A log it cannot
// read is an error that wraps ErrUnreadable, never "no kill".
func (r Reader) Cause(ctx context.Context, e End) (Kill, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	if r.Run == nil {
		r.Run = func(ctx context.Context, argv []string) ([]byte, error) {
			return exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
		}
	}
	if r.GOOS == "" {
		r.GOOS = runtime.GOOS
	}
	pids := append([]int{e.PID}, e.Children...)
	switch r.GOOS {
	case "linux":
		return r.linux(ctx, e, pids)
	case "darwin":
		return r.mac(ctx, e, pids)
	}
	return Kill{}, false, &Unreadable{Log: r.GOOS, Err: errors.ErrUnsupported, Fix: "matchblox reads memory kills on Linux and macOS only"}
}

const timeoutFix = "run `journalctl --user --verify`, or check that the journal is not on a slow disk; matchblox recovers nothing until it can read why the session ended"

const journalFix = "add your user to the systemd-journal group (sudo usermod -aG systemd-journal <you>), then log in again"

var (
	startedRe = regexp.MustCompile(`^Started (\S+\.scope) - tmux child pane (\d+) launched by process \d+\.$`)
	killedRe  = regexp.MustCompile(`(?:^|: )Killed process (\d+) \(`)
	oomPIDRe  = regexp.MustCompile(`^oom-kill:.*[,:]pid=(\d+)(?:,|$)`)
	macPIDRe  = regexp.MustCompile(`\bpid (\d+)\b`)
)

func (r Reader) linux(ctx context.Context, e End, pids []int) (Kill, bool, error) {
	journal := []string{"journalctl", "-q", "-o", "json", "--no-pager"}
	until := "@" + strconv.FormatInt(e.Until.Add(time.Second-1).Unix(), 10)
	window := []string{"--since", "@" + strconv.FormatInt(e.Since.Unix(), 10), "--until", until}
	unit := e.Unit
	if unit == "" && e.PID > 0 && !e.Started.IsZero() {
		// systemd writes the Started record when the pane opens, long
		// before the end. A search of the whole journal takes longer than
		// the bound, so this search reads only the seconds around the
		// start. With no record, the unit stays unknown. The space after
		// the pid stops a match of pid 424 with 4242.
		at := e.Started.Unix()
		recs, err := r.journal(ctx, slices.Concat(journal, []string{"--user", "--reverse", "-n", "1",
			"--since", "@" + strconv.FormatInt(at-5, 10), "--until", "@" + strconv.FormatInt(at+5, 10),
			"_COMM=systemd", "_SYSTEMD_USER_UNIT=init.scope", "MESSAGE_ID=" + startedID, "-g", "tmux child pane " + strconv.Itoa(e.PID) + " "}))
		if errors.Is(err, exec.ErrNotFound) {
			return r.dmesg(ctx, e, pids)
		}
		if err != nil {
			return Kill{}, false, err
		}
		for _, rec := range recs {
			if m := startedRe.FindStringSubmatch(rec["MESSAGE"]); fromManager(rec) && m != nil && hasPID([]int{e.PID}, m[2]) {
				unit = m[1]
			}
		}
	}
	if unit != "" {
		recs, err := r.journal(ctx, slices.Concat(journal, []string{"--user"}, window, []string{"-u", unit}))
		if errors.Is(err, exec.ErrNotFound) {
			return r.dmesg(ctx, e, pids)
		}
		if err != nil {
			return Kill{}, false, err
		}
		for _, rec := range recs {
			if !fromManager(rec) || rec["USER_UNIT"] != unit || !in(e, rec.at()) {
				continue
			}
			failed := rec["MESSAGE_ID"] == unitFailedID &&
				(rec["UNIT_RESULT"] == "oom-kill" || strings.HasSuffix(rec["MESSAGE"], "Failed with result 'oom-kill'."))
			if failed || rec["MESSAGE_ID"] == oomdKilledID {
				return Kill{At: rec.at(), By: "systemd-oomd"}, true, nil
			}
		}
	}
	recs, err := r.journal(ctx, slices.Concat(journal, []string{"-k"}, window))
	if errors.Is(err, exec.ErrNotFound) {
		return r.dmesg(ctx, e, pids)
	}
	if err != nil {
		return Kill{}, false, err
	}
	for _, rec := range recs {
		if rec["_TRANSPORT"] == "kernel" && in(e, rec.at()) && kernelKill(rec["MESSAGE"], pids) {
			return Kill{At: rec.at(), By: "kernel"}, true, nil
		}
	}
	if len(recs) == 0 {
		// A user outside the systemd-journal group reads an empty kernel
		// log with exit 0. Since boot a readable one is never empty.
		probe := []string{"journalctl", "-k", "-q", "-o", "json", "-n", "1", "--no-pager"}
		latest, err := r.journal(ctx, probe)
		if err != nil {
			return Kill{}, false, err
		}
		if len(latest) == 0 {
			return Kill{}, false, &Unreadable{Log: strings.Join(probe, " "), Err: errors.New("no kernel records"), Fix: journalFix, Kernel: true}
		}
	}
	return Kill{}, false, nil
}

// record is one journal entry. It has no field that is not a string
// (binary data).
type record map[string]string

func (rec record) at() time.Time {
	us, err := strconv.ParseInt(rec["__REALTIME_TIMESTAMP"], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMicro(us)
}

// run runs argv. A read that the bound stops is a different Unreadable,
// because its fix is not the fix of a permission problem.
func (r Reader) run(ctx context.Context, argv []string) ([]byte, error) {
	out, err := r.Run(ctx, argv)
	if err != nil && ctx.Err() != nil {
		return nil, &Unreadable{Log: strings.Join(argv, " "), Err: fmt.Errorf("the system log did not answer within %v: %w", bound, ctx.Err()), Fix: timeoutFix}
	}
	return out, err
}

func (r Reader) journal(ctx context.Context, argv []string) ([]record, error) {
	out, err := r.run(ctx, argv)
	var u *Unreadable
	if errors.Is(err, exec.ErrNotFound) || errors.As(err, &u) {
		return nil, err
	}
	// journalctl -g exits 1 with no output when nothing matches.
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 && slices.Contains(argv, "-g") {
		return nil, nil
	}
	if err != nil {
		return nil, &Unreadable{Log: strings.Join(argv, " "), Err: err, Fix: journalFix}
	}
	var recs []record
	for line := range bytes.Lines(out) {
		var raw map[string]any
		if json.Unmarshal(line, &raw) != nil {
			continue
		}
		rec := record{}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				rec[k] = s
			}
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

// dmesg reads the kernel ring buffer on a host with no journalctl.
func (r Reader) dmesg(ctx context.Context, e End, pids []int) (Kill, bool, error) {
	argv := []string{"dmesg", "--time-format", "iso"}
	out, err := r.run(ctx, argv)
	var u *Unreadable
	if errors.As(err, &u) {
		return Kill{}, false, err
	}
	if err != nil {
		return Kill{}, false, &Unreadable{Log: strings.Join(argv, " "), Err: err, Fix: "run `sudo sysctl kernel.dmesg_restrict=0`"}
	}
	for line := range bytes.Lines(out) {
		stamp, msg, ok := strings.Cut(strings.TrimSpace(string(line)), " ")
		at, err := time.Parse("2006-01-02T15:04:05,000000-07:00", stamp)
		if ok && err == nil && in(e, at) && kernelKill(msg, pids) {
			return Kill{At: at, By: "kernel"}, true, nil
		}
	}
	return Kill{}, false, nil
}

// mac reads jetsam kills from the unified log. Nobody examined the record
// shape on a real Mac: the fixture uses the words of the documentation.
func (r Reader) mac(ctx context.Context, e End, pids []int) (Kill, bool, error) {
	const layout = "2006-01-02 15:04:05"
	argv := []string{"log", "show", "--style", "ndjson",
		"--start", e.Since.Local().Format(layout), "--end", e.Until.Add(time.Second).Local().Format(layout),
		"--predicate", `processImagePath == "/kernel" AND (eventMessage CONTAINS "jetsam" OR eventMessage CONTAINS "memorystatus")`}
	out, err := r.run(ctx, argv)
	var u *Unreadable
	if errors.As(err, &u) {
		return Kill{}, false, err
	}
	if err != nil {
		return Kill{}, false, &Unreadable{Log: "log show", Err: err, Fix: "run `log show --last 1m` in a terminal to see why the unified log cannot be read"}
	}
	for line := range bytes.Lines(out) {
		var ev struct{ Timestamp, EventMessage, ProcessImagePath string }
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		at, err := time.Parse("2006-01-02 15:04:05.000000-0700", ev.Timestamp)
		msg := ev.EventMessage
		m := macPIDRe.FindStringSubmatch(msg)
		// A user process can log the same words: only the kernel's record counts.
		if err == nil && ev.ProcessImagePath == "/kernel" && in(e, at) && m != nil && hasPID(pids, m[1]) &&
			(strings.Contains(msg, "jetsam") || strings.Contains(msg, "memorystatus")) {
			return Kill{At: at, By: "jetsam"}, true, nil
		}
	}
	return Kill{}, false, nil
}

// fromManager tells a record of the user's systemd manager. journald sets
// _COMM and _SYSTEMD_USER_UNIT itself. SYSLOG_IDENTIFIER is the sender's
// own word: a watcher script echoes these lines, and any program can forge it.
func fromManager(rec record) bool {
	return rec["_COMM"] == "systemd" && rec["_SYSTEMD_USER_UNIT"] == "init.scope"
}

func kernelKill(msg string, pids []int) bool {
	if m := killedRe.FindStringSubmatch(msg); m != nil && hasPID(pids, m[1]) {
		return true
	}
	m := oomPIDRe.FindStringSubmatch(msg)
	return m != nil && hasPID(pids, m[1])
}

// hasPID matches a whole pid read from a log, never a prefix or a suffix.
func hasPID(pids []int, s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0 && slices.Contains(pids, n)
}

func in(e End, at time.Time) bool {
	return !at.IsZero() && !at.Before(e.Since) && !at.After(e.Until)
}
