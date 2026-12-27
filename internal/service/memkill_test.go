package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/memkill"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// memLog is a fake system log and systemctl: the kernel logs an OOM kill
// for each pid in kills.
type memLog struct {
	mu       sync.Mutex
	kills    map[int]time.Time
	fail     error  // every journal read fails with it
	stopping string // "system" or "user": that manager stops
	reads    int    // journal reads
	noKernel bool   // the kernel log reads empty, as for a user outside systemd-journal
}

func (l *memLog) kill(pid int, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kills[pid] = at
}

func (l *memLog) journalReads() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reads
}

func (l *memLog) run(_ context.Context, argv []string) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if argv[0] == "systemctl" {
		if user := slices.Contains(argv, "--user"); l.stopping == "user" && user || l.stopping == "system" && !user {
			return []byte("stopping\n"), nil
		}
		return []byte("running\n"), nil
	}
	l.reads++
	if l.fail != nil {
		return nil, l.fail
	}
	if !slices.Contains(argv, "-k") || l.noKernel {
		return nil, nil // the user journal: no unit, no record
	}
	var b strings.Builder
	b.WriteString(`{"_TRANSPORT":"kernel","MESSAGE":"Linux version 6","__REALTIME_TIMESTAMP":"1"}` + "\n")
	for pid, at := range l.kills {
		fmt.Fprintf(&b, `{"_TRANSPORT":"kernel","MESSAGE":"Out of memory: Killed process %d (claude)","__REALTIME_TIMESTAMP":"%d"}`+"\n", pid, at.UnixMicro())
	}
	return []byte(b.String()), nil
}

// deadPID is past the most pids Linux and macOS give: a small one can be a
// real process of the machine, and then recover rightly refuses.
const deadPID = 5_000_001

// memTest is recoverTest with a fake log, a clock, and web, a claude agent
// in %4 on the builder's server, sampled live.
func memTest(t *testing.T) (*Service, *[][]string, *memLog, *fakeClock, sample.Session) {
	t.Helper()
	s, ran := recoverTest(t)
	log := &memLog{kills: map[int]time.Time{}}
	clk := &fakeClock{at: time.Date(2026, 12, 14, 1, 39, 0, 0, time.Local)}
	s.MemKill = memkill.Reader{GOOS: "linux", Run: log.run}
	s.Now = clk.now
	s.Cgroup = func(int) string { return "" }
	web := agentIn(t, s, "claude", "c1", "web", "%4")
	web.PID, web.Start, web.Started = deadPID, 1, clk.now().Add(-time.Hour)
	publishOn(s, "100", web)
	return s, ran, log, clk, web
}

// paneComesBack lists %4 dead until a respawn-pane step runs, then live.
func paneComesBack(s *Service) {
	var mu sync.Mutex
	respawned := false
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		mu.Lock()
		respawned = respawned || slices.Contains(argv, "respawn-pane")
		mu.Unlock()
		return run(argv)
	}
	s.TmuxOut = func([]string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return paneLine("%4", "web:1.0", 1, "/dev/pts/4", !respawned), nil
	}
}

// deadAs samples %4 dead with that status and signal, and memory as m.
func deadAs(s *Service, status, signal int, m sample.Machine) {
	deadTo(s, status, signal, m, func(state.Doc) {})
}

// deadTo is deadAs, with rec recording the doc.
func deadTo(s *Service, status, signal int, m sample.Machine, rec func(state.Doc)) {
	panes := []sample.Pane{{ID: "%4", Target: "web:1.0", Socket: recSock, Server: "100", ServerStart: "1100", Dead: true, DeadStatus: status, DeadSignal: signal}}
	s.publish(sample.Snapshot{At: s.now(), Panes: panes, Machine: m}, rec)
	memWait(s)
}

func memWait(s *Service) { s.memWG.Wait() }

// oomIn: the OS kills web's agent for memory now, and tmux keeps %4.
func oomIn(s *Service, log *memLog, clk *fakeClock, web sample.Session) {
	log.kill(web.PID, clk.now())
	deadAs(s, 0, 9, sample.Machine{})
}

// afterDelay: the delay passes, and a sample still shows %4 dead.
func afterDelay(s *Service, clk *fakeClock) {
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	deadAs(s, 0, 9, sample.Machine{})
}

// reopens are the steps that reopen a conversation in ran.
func reopens(ran [][]string) int { return len(respawnCalls(ran)) + newSessionCalls(ran) }

func rowOf(s *Service, id string) state.Recovered {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.Recovered[id]
}

// TestMemoryKillOfADeadPaneComesBack: the OS kills web for memory, and tmux
// keeps %4. After the delay, the conversation opens again in %4. The
// samples read no memory size, and that does not hold it.
func TestMemoryKillOfADeadPaneComesBack(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	oomIn(s, log, clk, web)
	if n := reopens(*ran); n != 0 {
		t.Fatalf("recovered before the delay: %q", *ran)
	}
	afterDelay(s, clk)
	steps := respawnCalls(*ran)
	if len(steps) != 1 || !slices.Contains(steps[0], "%4") || !slices.Equal(steps[0][len(steps[0])-2:], []string{"--resume", "c1"}) {
		t.Fatalf("respawn steps %q, want one in %%4 that resumes c1", steps)
	}
	if r := rowOf(s, "c1"); r.Count != 1 || r.State != state.RecoverBack || r.Name != "web" || !r.Killed.Equal(clk.now().Add(-s.RecoverConf.Delay.Duration-time.Second)) {
		t.Fatalf("row %+v, want web back once", r)
	}
}

// TestMemoryKillOfAGonePaneComesBack: the pane went with the agent. The
// conversation opens again in a new session web, in its folder.
func TestMemoryKillOfAGonePaneComesBack(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	log.kill(web.PID, clk.now())
	publishOn(s, "100")
	memWait(s)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	publishOn(s, "100")
	memWait(s)
	var start []string
	for _, argv := range *ran {
		if slices.Contains(argv, "new-session") {
			start = argv
		}
	}
	i := slices.Index(start, "-s")
	if newSessionCalls(*ran) != 1 || i < 0 || start[i+1] != "web" || !slices.Contains(start, web.Cwd) {
		t.Fatalf("ran %q, want one new-session -s web in %s", *ran, web.Cwd)
	}
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || r.Count != 1 {
		t.Fatalf("row %+v, want back", r)
	}
}

// TestCalmEndsStayEnded: the builder's own ends never come back. A kill
// matchblox runs is calm before any log is read.
func TestCalmEndsStayEnded(t *testing.T) {
	cases := []struct {
		name  string
		end   func(s *Service, log *memLog, clk *fakeClock, web sample.Session)
		reads bool // the log is read
	}{
		{"exit 0", func(s *Service, _ *memLog, _ *fakeClock, _ sample.Session) { publishOn(s, "100") }, true},
		{"exit 130", func(s *Service, _ *memLog, _ *fakeClock, _ sample.Session) { deadAs(s, 130, 0, sample.Machine{}) }, true},
		{"matchblox kill", func(s *Service, log *memLog, clk *fakeClock, web sample.Session) {
			if res := s.act(t.Context(), proto.Act{RecID: "kill:%4", Confirm: "y"}); res.Err != "" {
				t.Fatalf("kill: %s", res.Err)
			}
			log.kill(web.PID, clk.now()) // evidence after the kill does not count
			publishOn(s, "100")
		}, false},
		{"recover's kill-session", func(s *Service, log *memLog, clk *fakeClock, web sample.Session) {
			row := proto.Recovered{Name: "web", Agent: "claude", Conversation: "c1", Dir: web.Cwd, As: "web"}
			s.finishListed(&row, []mux.Pane{{ID: "%4", Target: "web:1.0", Dead: true}}, startedAs{cmd: "claude"})
			log.kill(web.PID, clk.now())
			publishOn(s, "100")
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ran, log, clk, web := memTest(t)
			paneComesBack(s)
			c.end(s, log, clk, web)
			memWait(s)
			if got := log.journalReads() > 0; got != c.reads {
				t.Fatalf("the log was read: %v, want %v", got, c.reads)
			}
			clk.add(time.Minute)
			publishOn(s, "100")
			memWait(s)
			if n := reopens(*ran); n != 0 {
				t.Fatalf("a calm end came back: %q", *ran)
			}
			if r, ok := s.State().Recovered["c1"]; ok {
				t.Fatalf("row %+v, want none", r)
			}
		})
	}
}

// TestNoRecoverWhileTheHostStops: an end while the host or the user's
// manager shuts down is calm.
func TestNoRecoverWhileTheHostStops(t *testing.T) {
	for _, which := range []string{"system", "user"} {
		t.Run(which, func(t *testing.T) {
			s, ran, log, clk, web := memTest(t)
			paneComesBack(s)
			log.stopping = which
			oomIn(s, log, clk, web)
			afterDelay(s, clk)
			if n := reopens(*ran); n != 0 {
				t.Fatalf("recovered while the %s stops: %q", which, *ran)
			}
		})
	}
}

// TestOneRecoveryPerKill: one end reaches the worker twice, and then its
// pane closes. One recovery runs.
func TestOneRecoveryPerKill(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	oomIn(s, log, clk, web)
	var ended []recovery.Entry
	for _, e := range s.Recovery.List() {
		if e.Session == "web" {
			ended = append(ended, e)
		}
	}
	s.mu.Lock()
	panes := s.cur.Panes
	s.mu.Unlock()
	s.memEnded(ended, panes)
	memWait(s)
	publishOn(s, "100") // the dead pane closed
	memWait(s)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	publishOn(s, "100")
	memWait(s)
	publishOn(s, "100")
	memWait(s)
	if n := reopens(*ran); n != 1 {
		t.Fatalf("%d reopens, want 1: %q", n, *ran)
	}
	if r := rowOf(s, "c1"); r.Count != 1 {
		t.Fatalf("row %+v, want count 1", r)
	}
}

// TestCrashCause: with "crash" in causes, a pane dead by a signal or by an
// exit status other than 0 and 130 comes back with no OOM record.
func TestCrashCause(t *testing.T) {
	cases := []struct {
		name           string
		causes         []string
		status, signal int
		back           bool
	}{
		{"signal 9", []string{"oom", "crash"}, 0, 9, true},
		{"signal 15", []string{"oom", "crash"}, 0, 15, true},
		{"status 1", []string{"oom", "crash"}, 1, 0, true},
		{"status 0", []string{"oom", "crash"}, 0, 0, false},
		{"status 130", []string{"oom", "crash"}, 130, 0, false},
		{"signal 9, oom only", []string{"oom"}, 0, 9, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ran, _, clk, _ := memTest(t)
			paneComesBack(s)
			s.RecoverConf.Causes = c.causes
			deadAs(s, c.status, c.signal, sample.Machine{})
			clk.add(s.RecoverConf.Delay.Duration + time.Second)
			deadAs(s, c.status, c.signal, sample.Machine{})
			if back := len(respawnCalls(*ran)) == 1; back != c.back {
				t.Fatalf("back %v, want %v: %q", back, c.back, *ran)
			}
		})
	}
}

// TestFourKillsInOneHour: four kills of web in 50 minutes give three
// recoveries; the fourth turns recover off for web.
func TestFourKillsInOneHour(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	for i := range 4 {
		if i > 0 {
			clk.add(15 * time.Minute)
			web.PID, web.Start = 5000+i, uint64(i+1)
			publishOn(s, "100", web) // it runs again
		}
		paneComesBack(s)
		oomIn(s, log, clk, web)
		afterDelay(s, clk)
	}
	if n := len(respawnCalls(*ran)); n != 3 {
		t.Fatalf("%d recoveries, want 3", n)
	}
	if r := rowOf(s, "c1"); r.State != state.RecoverOff || r.Count != 3 || !strings.Contains(r.Why, "4 kills in 1 hour") {
		t.Fatalf("row %+v, want off after 3", r)
	}
}

// TestWaitsForMemory: at 91 % of memory in use recover waits; at 80 % it
// runs.
func TestWaitsForMemory(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	oomIn(s, log, clk, web)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	deadAs(s, 0, 9, sample.Machine{MemTotal: 100, MemAvail: 9})
	if r := rowOf(s, "c1"); r.State != state.RecoverWaiting || !strings.Contains(r.Why, "91 %") || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want waiting at 91 %%", r, *ran)
	}
	deadAs(s, 0, 9, sample.Machine{MemTotal: 100, MemAvail: 20})
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || len(respawnCalls(*ran)) != 1 {
		t.Fatalf("row %+v, ran %q: want back at 80 %%", r, *ran)
	}
}

// TestAutoOffOnlyMarks: with auto off the row is marked and nothing runs,
// and matchblox recover web still brings it back.
func TestAutoOffOnlyMarks(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	s.RecoverConf.Auto = false
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverMarked || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want marked", r, *ran)
	}
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("recover web: %+v", r)
	}
}

// TestSkipNamesStay: a skipped session is marked and does not come back.
func TestSkipNamesStay(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	s.RecoverConf.Skip = []string{"web"}
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverMarked || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want marked", r, *ran)
	}
}

// TestUnknownCauseSaysSo: the log cannot be read. The row says so with the
// fix, and nothing runs.
func TestUnknownCauseSaysSo(t *testing.T) {
	s, ran, log, clk, _ := memTest(t)
	log.fail = errors.New("permission denied")
	publishOn(s, "100")
	memWait(s)
	clk.add(time.Minute)
	publishOn(s, "100")
	memWait(s)
	if r := rowOf(s, "c1"); r.State != state.RecoverUnknown || !strings.Contains(r.Why, "systemd-journal") || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want cause unknown with the fix", r, *ran)
	}
}

// TestRecoverKeepsHoldAndChain: web is parked and chained with api. With
// same_pane off it comes back in a new pane: still parked, and its chain's
// member moves to the new pane.
func TestRecoverKeepsHoldAndChain(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	s.RecoverConf.SamePane = false
	hs, err := holds.Open("")
	must(t, err)
	s.Holds = hs
	api := agentIn(t, s, "claude", "c2", "api", "%5")
	publishOn(s, "100", web, api)
	if res := chainFrom(t, s, "%4", proto.ChainPrefix+"%5"); res.Err != "" {
		t.Fatalf("chain: %+v", res)
	}
	if res := s.park("%4", ""); res.Err != "" {
		t.Fatalf("park: %+v", res)
	}
	publishOn(s, "100", web, api)
	log.kill(web.PID, clk.now())
	deadOn(s, "%4", api)
	memWait(s)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	deadOn(s, "%4", api)
	memWait(s)
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || newSessionCalls(*ran) != 1 {
		t.Fatalf("row %+v, ran %q: want back in a new session", r, *ran)
	}
	back := reopened(web, "%42", 6000)
	back.Target = "web-2:1.0"
	deadOn(s, "%4", back, api)
	memWait(s)
	if h, held := s.heldIn("%42", back); !held || h.By != holds.ByYou {
		t.Fatalf("web is not parked after it came back: %+v", s.Holds.List())
	}
	if got := teamOf(t, s); !slices.Contains(got, "%42") || !slices.Contains(got, "%5") {
		t.Fatalf("the team = %q, want %%42 and %%5", got)
	}
}

// TestNudge: the nudge goes once, with the kill time, when web first waits
// at its prompt after it came back: not while it works, not into a dialog.
func TestNudge(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	s.RecoverConf.Nudge = "Check whether your last step finished."
	killed := clk.now()
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	typed := func() [][]string {
		var out [][]string
		for _, argv := range *ran {
			if slices.Contains(argv, "-l") {
				out = append(out, argv)
			}
		}
		return out
	}
	back := web
	back.PID, back.Start = 6000, 9
	back.Status = "busy"
	publishOn(s, "100", back)
	memWait(s)
	back.Status, back.Permits = "idle", true
	publishOn(s, "100", back)
	memWait(s)
	if got := typed(); len(got) != 0 {
		t.Fatalf("typed %q while it worked or a dialog showed", got)
	}
	back.Permits = false
	publishOn(s, "100", back)
	memWait(s)
	publishOn(s, "100", back)
	memWait(s)
	got := typed()
	if len(got) != 1 {
		t.Fatalf("typed %q, want one line", got)
	}
	line := got[0][len(got[0])-1]
	if !strings.Contains(line, killed.Format("15:04")) || !strings.HasSuffix(line, s.RecoverConf.Nudge) {
		t.Fatalf("line %q, want the kill time and the nudge", line)
	}
}

// TestNoNudgeByDefault: with no nudge set nothing is typed.
func TestNoNudgeByDefault(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	back := web
	back.PID, back.Start = 6000, 9
	publishOn(s, "100", back)
	memWait(s)
	for _, argv := range *ran {
		if slices.Contains(argv, "-l") {
			t.Fatalf("typed %q", argv)
		}
	}
}

// TestRecoveryIsOneAlert: one recovery is one alert, and the alert hook
// runs for it once: the next sample does not run it again.
func TestRecoveryIsOneAlert(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	paneComesBack(s)
	out := filepath.Join(t.TempDir(), "hook")
	s.AlertHook = []string{"sh", "-c", `printf '%s\n' "$1" >> "$0"`, out}
	var last state.Doc
	rec := s.recorder()
	sampled := func() {
		deadTo(s, 0, 9, sample.Machine{}, func(d state.Doc) { last = d; rec(d) })
	}
	log.kill(web.PID, clk.now())
	sampled()
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	sampled() // the recovery runs
	sampled() // its doc carries the alert
	const want = "web was killed for memory at 01:39 and is back (r1)"
	i := slices.IndexFunc(last.Alerts, func(a sample.Alert) bool { return a.Key == "memkill:c1:1" })
	if i < 0 || last.Alerts[i].Title != want {
		t.Fatalf("alerts %+v, want memkill:c1:1 %q", last.Alerts, want)
	}
	hooked := func() []string {
		b, _ := os.ReadFile(out)
		return strings.Fields(strings.ReplaceAll(string(b), " ", "_"))
	}
	for end := time.Now().Add(5 * time.Second); len(hooked()) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	sampled()
	sampled()
	time.Sleep(200 * time.Millisecond)
	if got := hooked(); len(got) != 1 || got[0] != strings.ReplaceAll(want, " ", "_") {
		t.Fatalf("the hook ran with %q, want once with %q", got, want)
	}
}

// TestStateLines: the line the builder hears of each state.
func TestStateLines(t *testing.T) {
	at := time.Date(2026, 12, 14, 1, 39, 0, 0, time.Local)
	r := func(st, why string) state.Recovered {
		return state.Recovered{Name: "web", Pane: "%4", Count: 1, Killed: at, State: st, Why: why}
	}
	switched := r(state.RecoverOff, "")
	switched.Switched = true
	for _, c := range []struct {
		r    state.Recovered
		n    int
		want string
	}{
		{r(state.RecoverBack, ""), 0, "web was killed for memory at 01:39 and is back (r1)"},
		{r(state.RecoverOff, ""), 3, "web was killed for memory 3 times in 1 hour. Recover is off for it: matchblox recover web brings it back."},
		{r(state.RecoverWaiting, ""), 91, "web was killed for memory at 01:39. Memory use is 91 %: recover waits until it is below 85 %."},
		{r(state.RecoverUnknown, "the systemd journal cannot be read: add yourself to systemd-journal."), 0,
			"web ended at 01:39 and matchblox cannot read why: the systemd journal cannot be read: add yourself to systemd-journal."},
		{r(state.RecoverFailed, "tmux said no"), 0, "web was killed for memory at 01:39 and could not come back: tmux said no."},
		{r(state.RecoverMarked, ""), 0, "web was killed for memory at 01:39. matchblox does not recover it on its own: matchblox recover web brings it back."},
		{switched, 0, "web was killed for memory at 01:39. Recover is off for it: matchblox recover web brings it back."},
	} {
		if got := memLine(c.r, "was killed for memory", c.n, 85); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.r.State, got, c.want)
		}
	}
	if got := memLine(r(state.RecoverBack, ""), "crashed", 0, 85); got != "web crashed at 01:39 and is back (r1)" {
		t.Errorf("a crash: %q", got)
	}
}

// TestMemRecoverToggle: b's act turns memory recover off for web's
// conversation, and a restart keeps it; the act again turns it on. A kill
// while it is off gives the state off and no step. A pane with no
// conversation is refused with what to do.
func TestMemRecoverToggle(t *testing.T) {
	dir := t.TempDir()
	toggle := func(s *Service, pane string) proto.Result {
		return s.act(context.Background(), proto.Act{RecID: "memrecover:" + pane, Console: true})
	}
	off := func(s *Service) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur.RecoverOff["c1"]
	}
	s, _, _, _, _ := memTest(t)
	var err error
	if s.MemOff, err = OpenMemOff(dir); err != nil {
		t.Fatal(err)
	}
	if res := toggle(s, "%4"); res.Err != "" || !off(s) {
		t.Fatalf("first b: %+v, off %v: want off", res, off(s))
	}

	s, ran, log, clk, web := memTest(t) // a restart
	if s.MemOff, err = OpenMemOff(dir); err != nil {
		t.Fatal(err)
	}
	if !s.MemOff.Off("c1") {
		t.Fatal("the restart lost the switch")
	}
	if res := toggle(s, "%4"); res.Err != "" || off(s) {
		t.Fatalf("second b: %+v, off %v: want on", res, off(s))
	}
	if res := toggle(s, "%4"); res.Err != "" || !off(s) {
		t.Fatalf("third b: %+v, off %v: want off", res, off(s))
	}
	paneComesBack(s)
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverOff || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want off and no step", r, *ran)
	}

	fresh := agentIn(t, s, "claude", "", "new", "%5")
	publishOn(s, "100", web, fresh)
	if res := toggle(s, "%5"); !strings.Contains(res.Err, "new has no conversation yet") || !strings.Contains(res.Err, "press b again") {
		t.Fatalf("b on a pane with no conversation: %+v", res)
	}
}

// TestMemOffFollowsAClear: a /clear gives web's pane a new conversation id,
// and b's switch moves to it, also after a restart.
func TestMemOffFollowsAClear(t *testing.T) {
	dir := t.TempDir()
	s, _, _, _, web := memTest(t)
	var err error
	if s.MemOff, err = OpenMemOff(dir); err != nil {
		t.Fatal(err)
	}
	if res := s.act(context.Background(), proto.Act{RecID: "memrecover:%4", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	web.SessionID = "c2"
	publishOn(s, "100", web)
	again, err := OpenMemOff(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Off("c2") || again.Off("c1") {
		t.Fatalf("switches %v after the /clear, want c2 only", again.IDs())
	}
}

// TestRecoverOffStillAlerts: a kill whose recover is off (auto off, or b's
// switch) runs the alert hook once with its line, and nothing reopens it.
func TestRecoverOffStillAlerts(t *testing.T) {
	for _, c := range []struct {
		name string
		off  func(*Service)
		want string
	}{
		{"auto off", func(s *Service) { s.RecoverConf.Auto = false },
			"web was killed for memory at 01:39. matchblox does not recover it on its own: matchblox recover web brings it back."},
		{"b", func(s *Service) {
			s.act(context.Background(), proto.Act{RecID: "memrecover:%4", Console: true})
		}, "web was killed for memory at 01:39. Recover is off for it: matchblox recover web brings it back."},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, ran, log, clk, web := memTest(t)
			paneComesBack(s)
			c.off(s)
			out := filepath.Join(t.TempDir(), "hook")
			s.AlertHook = []string{"sh", "-c", `printf '%s\n' "$1" >> "$0"`, out}
			var last state.Doc
			rec := s.recorder()
			sampled := func() {
				deadTo(s, 0, 9, sample.Machine{}, func(d state.Doc) { last = d; rec(d) })
			}
			log.kill(web.PID, clk.now())
			sampled()
			clk.add(s.RecoverConf.Delay.Duration + time.Second)
			sampled()
			sampled()
			if i := slices.IndexFunc(last.Alerts, func(a sample.Alert) bool { return a.Title == c.want }); i < 0 {
				t.Fatalf("alerts %+v, want %q", last.Alerts, c.want)
			}
			hooked := func() []string {
				b, _ := os.ReadFile(out)
				return strings.Split(strings.TrimSpace(string(b)), "\n")
			}
			for end := time.Now().Add(5 * time.Second); hooked()[0] == "" && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			sampled()
			sampled()
			time.Sleep(200 * time.Millisecond)
			if got := hooked(); len(got) != 1 || got[0] != c.want {
				t.Fatalf("the hook ran with %q, want once with %q", got, c.want)
			}
			if reopens(*ran) != 0 {
				t.Fatalf("ran %q: recover is off", *ran)
			}
		})
	}
}

// paneDies lists %4 dead until a respawn-pane step runs, then live until
// die: the agent in it ends again. The agent of the nth respawn is pid
// 5999+n.
func paneDies(s *Service) (die func()) {
	var mu sync.Mutex
	dead, respawns := true, 0
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		mu.Lock()
		if slices.Contains(argv, "respawn-pane") {
			dead = false
			respawns++
		}
		mu.Unlock()
		return run(argv)
	}
	s.TmuxOut = func([]string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return paneLine("%4", "web:1.0", 5999+respawns, "/dev/pts/4", dead), nil
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		dead = true
	}
}

// backIn: web runs again in %4 after a recovery, as pid 6000.
func backIn(s *Service, web sample.Session) sample.Session {
	back := web
	back.PID, back.Start = 6000, 9
	publishOn(s, "100", back)
	memWait(s)
	return back
}

// TestASecondKillWithinAMinuteComesBack: the OS kills web again 30 s after
// it came back. It comes back again, and its row counts 2.
func TestASecondKillWithinAMinuteComesBack(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	die := paneDies(s)
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	back := backIn(s, web)
	clk.add(30 * time.Second)
	die()
	oomIn(s, log, clk, back)
	afterDelay(s, clk)
	if n := len(respawnCalls(*ran)); n != 2 {
		t.Fatalf("%d respawns, want 2: %q", n, *ran)
	}
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || r.Count != 2 {
		t.Fatalf("row %+v, want back twice", r)
	}
}

// TestRecoverRightAfterAutoRecoverReopensADeadPane: 20 s after web came
// back, its agent ends again and tmux keeps %4 dead. matchblox recover web
// reopens it: the dead pane is not live.
func TestRecoverRightAfterAutoRecoverReopensADeadPane(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	die := paneDies(s)
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	backIn(s, web)
	clk.add(20 * time.Second)
	die()
	deadAs(s, 0, 15, sample.Machine{})
	if r := rowOf(s, "c1"); r.State == state.RecoverBack {
		t.Fatalf("row %+v: back over a dead pane", r)
	}
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("recover web: %+v, want reopened", r)
	}
}

// TestEveryFailedLineSaysWhy: whatever a reopen answers, a failed row has
// a Why, so its line never ends in ": .".
func TestEveryFailedLineSaysWhy(t *testing.T) {
	for _, res := range []proto.Result{
		{Err: "tmux is gone"},
		{},
		{Recover: []proto.Recovered{{Agent: "claude", State: proto.RecoverCannot}}},
		{Recover: []proto.Recovered{{Agent: "claude", State: proto.RecoverCannot, Why: "the folder is gone"}}},
		{Recover: []proto.Recovered{{Agent: "claude", State: proto.RecoverReady}}},
		{Recover: []proto.Recovered{{Agent: "claude", State: proto.RecoverLive}}},
		{Recover: []proto.Recovered{{Agent: "claude", State: proto.RecoverReopened}}},
	} {
		st, why, _ := reopenedAs(res, "claude")
		if st == state.RecoverFailed && why == "" {
			t.Errorf("%+v: failed with no why", res)
		}
		r := state.Recovered{Name: "web", State: st, Why: why}
		if line := memLine(r, "was killed for memory", 0, 0); strings.HasSuffix(line, ": .") {
			t.Errorf("%+v: line %q", res, line)
		}
	}
}

// memAlerts are the doc's alerts of conversation id.
func memAlerts(s *Service, id string) []sample.Alert {
	var out []sample.Alert
	for _, a := range s.State().Alerts {
		if strings.HasPrefix(a.Key, "memkill:"+id+":") {
			out = append(out, a)
		}
	}
	return out
}

// TestAnOffRowClearsWhenTheSessionRunsAgain: b turned recover off for web,
// and the OS killed it. The builder runs matchblox recover web, and the
// next sample shows it running: the off row and its alert go.
func TestAnOffRowClearsWhenTheSessionRunsAgain(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	paneDies(s)
	if res := s.act(context.Background(), proto.Act{RecID: "memrecover:%4", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverOff || len(memAlerts(s, "c1")) != 1 {
		t.Fatalf("row %+v, alerts %+v: want off", r, memAlerts(s, "c1"))
	}
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("recover web: %+v", r)
	}
	backIn(s, web)
	if r, ok := s.State().Recovered["c1"]; ok || len(memAlerts(s, "c1")) != 0 {
		t.Fatalf("row %+v, alerts %+v: want none once it runs", r, memAlerts(s, "c1"))
	}
}

// TestAFailedRowClearsWhenTheSessionRunsAgain: tmux did not start web
// again. The builder runs matchblox recover web, and the next sample shows
// it running: the failed row and its alert go.
func TestAFailedRowClearsWhenTheSessionRunsAgain(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	paneDies(s)
	run := s.Actions.Run
	failed := false
	s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "respawn-pane") && !failed {
			failed = true
			return errors.New("no server")
		}
		return run(argv)
	}
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverFailed || len(memAlerts(s, "c1")) != 1 {
		t.Fatalf("row %+v, alerts %+v: want failed", r, memAlerts(s, "c1"))
	}
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("recover web: %+v", r)
	}
	backIn(s, web)
	if r, ok := s.State().Recovered["c1"]; ok || len(memAlerts(s, "c1")) != 0 {
		t.Fatalf("row %+v, alerts %+v: want none once it runs", r, memAlerts(s, "c1"))
	}
}

// TestUnreadableKernelLogIsOneHostRow: the kernel log reads empty and the
// user journal has no record. web and api quit and their panes close: one
// alert for the host says so, and neither stays in matchblox recover.
func TestUnreadableKernelLogIsOneHostRow(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	log.noKernel = true
	api := agentIn(t, s, "claude", "c2", "api", "%5")
	publishOn(s, "100", web, api)
	publishOn(s, "100", api) // web quits
	memWait(s)
	clk.add(time.Minute)
	publishOn(s, "100") // api quits
	memWait(s)
	publishOn(s, "100")
	memWait(s)
	var alerts []sample.Alert
	for _, a := range s.State().Alerts {
		if strings.HasPrefix(a.Key, "memkill:") {
			alerts = append(alerts, a)
		}
	}
	const want = "matchblox cannot read the kernel log, so it cannot tell a kernel memory kill from a quit: "
	if len(alerts) != 1 || !strings.HasPrefix(alerts[0].Title, want) || !strings.Contains(alerts[0].Title, "systemd-journal") {
		t.Fatalf("alerts %+v, want one host alert %q…", alerts, want)
	}
	if rs := s.State().Recovered; len(rs) != 0 {
		t.Fatalf("rows %+v, want none", rs)
	}
	for _, e := range s.Recovery.List() {
		if e.Unjudged {
			t.Fatalf("entry %+v kept unjudged", e)
		}
	}
	got := rows(recoverAct(t, s, proto.Recover{}, ""))
	for _, name := range []string{"web", "api"} {
		if r, ok := got[name]; ok {
			t.Fatalf("recover lists %s: %+v", name, r)
		}
	}
	if reopens(*ran) != 0 {
		t.Fatalf("ran %q", *ran)
	}
}

// TestUnreadableKernelLogKeepsASignalInDoubt: with the kernel log
// unreadable, a pane tmux keeps dead by a signal is real doubt: cause
// unknown, with the fix.
func TestUnreadableKernelLogKeepsASignalInDoubt(t *testing.T) {
	s, ran, log, _, _ := memTest(t)
	log.noKernel = true
	deadAs(s, 0, 9, sample.Machine{})
	if r := rowOf(s, "c1"); r.State != state.RecoverUnknown || !strings.Contains(r.Why, "systemd-journal") || reopens(*ran) != 0 {
		t.Fatalf("row %+v, ran %q: want cause unknown with the fix", r, *ran)
	}
}

// TestSwitchDoesNotFollowANewProcessInThePane: b turned recover off for
// web, which quit to the shell. The builder starts a new claude in %4: its
// conversation is not off, and the old switch goes.
func TestSwitchDoesNotFollowANewProcessInThePane(t *testing.T) {
	s, _, _, _, web := memTest(t)
	if res := s.act(context.Background(), proto.Act{RecID: "memrecover:%4", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	publishOn(s, "100")
	fresh := web
	fresh.PID, fresh.Start, fresh.SessionID = 7000, 5, "c9"
	publishOn(s, "100", fresh)
	if s.MemOff.Off("c9") || s.MemOff.Off("c1") {
		t.Fatalf("switches %v, want none after a new process in %%4", s.MemOff.IDs())
	}
}

// TestKernelKillOfAChildIsAKill: the kernel kills a child of web's agent
// for memory, and the agent ends with it. That is a memory kill: web comes
// back.
func TestKernelKillOfAChildIsAKill(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	web.Tree = []int{4300, 4301}
	publishOn(s, "100", web)
	log.kill(4301, clk.now())
	publishOn(s, "100")
	memWait(s)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	publishOn(s, "100")
	memWait(s)
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || newSessionCalls(*ran) != 1 {
		t.Fatalf("row %+v, ran %q: want back", r, *ran)
	}
}

// TestNudgeAfterClearReachesTheNewID: a /clear moved web from c1 to c2
// just before the OS killed it, and recover resumed c2. The nudge goes to
// c2 when it waits at its prompt.
func TestNudgeAfterClearReachesTheNewID(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	paneComesBack(s)
	s.RecoverConf.Nudge = "Check whether your last step finished."
	agentIn(t, s, "claude", "c2", "web", "%4")
	registry := filepath.Join(s.Home, ".claude", "sessions")
	must(t, os.MkdirAll(registry, 0o700))
	must(t, os.WriteFile(filepath.Join(registry, strconv.Itoa(deadPID)+".json"), []byte(`{"sessionId":"c2"}`), 0o600))
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if steps := respawnCalls(*ran); len(steps) != 1 || steps[0][len(steps[0])-1] != "c2" {
		t.Fatalf("respawn steps %q, want one that resumes c2", steps)
	}
	back := web
	back.PID, back.Start, back.SessionID = 6000, 9, "c2"
	publishOn(s, "100", back)
	memWait(s)
	publishOn(s, "100", back)
	memWait(s)
	var typed [][]string
	for _, argv := range *ran {
		if slices.Contains(argv, "-l") {
			typed = append(typed, argv)
		}
	}
	if len(typed) != 1 || !strings.HasSuffix(typed[0][len(typed[0])-1], s.RecoverConf.Nudge) {
		t.Fatalf("typed %q, want the nudge once", typed)
	}
}

// TestAKillBeforeTheSeenStampIsAKill: a sample read web's process 3 s
// before it was published, and the OS killed web 1 s before the publish:
// after the read, before the record stamped it seen. The kill counts, and
// web comes back.
func TestAKillBeforeTheSeenStampIsAKill(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	clk.add(2 * time.Minute) // the record stamps web seen again
	panes := []sample.Pane{{ID: "%4", Target: "web:1.0", Socket: recSock, Server: "100", ServerStart: "1100"}}
	s.publish(sample.Snapshot{At: clk.now().Add(-3 * time.Second), Sessions: []sample.Session{web}, Panes: panes}, func(state.Doc) {})
	memWait(s)
	log.kill(web.PID, clk.now().Add(-time.Second))
	publishOn(s, "100")
	memWait(s)
	clk.add(s.RecoverConf.Delay.Duration + time.Second)
	publishOn(s, "100")
	memWait(s)
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || newSessionCalls(*ran) != 1 {
		t.Fatalf("row %+v, ran %q: want back", r, *ran)
	}
}

// TestADeadPaneWithNoSignalIsNotACalmQuit: tmux keeps %4 dead and gives
// neither an exit status nor a signal, as for a killed agent it has not
// reaped. When the log cannot say why, that is cause unknown, not a quit.
func TestADeadPaneWithNoSignalIsNotACalmQuit(t *testing.T) {
	for _, c := range []struct {
		name string
		log  func(*memLog)
	}{
		{"kernel log empty", func(l *memLog) { l.noKernel = true }},
		{"journal denied", func(l *memLog) { l.fail = errors.New("permission denied") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, ran, log, _, _ := memTest(t)
			c.log(log)
			panes := []sample.Pane{{ID: "%4", Target: "web:1.0", Socket: recSock, Server: "100", ServerStart: "1100", Dead: true, DeadUntold: true}}
			s.publish(sample.Snapshot{At: s.now(), Panes: panes}, func(state.Doc) {})
			memWait(s)
			if r := rowOf(s, "c1"); r.State != state.RecoverUnknown || reopens(*ran) != 0 {
				t.Fatalf("row %+v, ran %q: want cause unknown", r, *ran)
			}
		})
	}
}

// TestSwitchSurvivesClearThenRecover: b turned recover off for web, a
// /clear moved it from c1 to c2 before a sample saw it, and the OS killed
// it. matchblox recover web resumes c2 in a new process: the switch stays
// with it.
func TestSwitchSurvivesClearThenRecover(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	paneDies(s)
	if res := s.act(context.Background(), proto.Act{RecID: "memrecover:%4", Console: true}); res.Err != "" {
		t.Fatal(res.Err)
	}
	agentIn(t, s, "claude", "c2", "web", "%4")
	registry := filepath.Join(s.Home, ".claude", "sessions")
	must(t, os.MkdirAll(registry, 0o700))
	must(t, os.WriteFile(filepath.Join(registry, strconv.Itoa(deadPID)+".json"), []byte(`{"sessionId":"c2"}`), 0o600))
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened || r.Conversation != "c2" {
		t.Fatalf("recover web: %+v, want c2 reopened", r)
	}
	back := web
	back.PID, back.Start, back.SessionID = 6000, 9, "c2"
	publishOn(s, "100", back)
	memWait(s)
	if !s.MemOff.Off("c2") {
		t.Fatalf("switches %v, want c2 off", s.MemOff.IDs())
	}
}

// TestAKillRightAfterARespawnIsJudged: web came back in %4 as pid 6000,
// and the OS killed it again before any sample showed it. The next sample
// finds %4 dead: the kill counts and web comes back again (r2). Then it
// ends by SIGTERM before a sample shows it: matchblox recover web reopens
// the dead pane, it does not answer live.
func TestAKillRightAfterARespawnIsJudged(t *testing.T) {
	s, ran, log, clk, web := memTest(t)
	die := paneDies(s)
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	die()
	log.kill(6000, clk.now())
	deadAs(s, 0, 9, sample.Machine{})
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverBack || r.Count != 2 || len(respawnCalls(*ran)) != 2 {
		t.Fatalf("row %+v, ran %q: want back twice", r, *ran)
	}
	clk.add(5 * time.Second)
	die()
	deadAs(s, 0, 15, sample.Machine{})
	if r := rowOf(s, "c1"); r.State == state.RecoverBack {
		t.Fatalf("row %+v: back over a dead pane", r)
	}
	if r := rows(recoverAct(t, s, proto.Recover{Names: []string{"web"}}, ""))["web"]; r.State != proto.RecoverReopened {
		t.Fatalf("recover web: %+v, want reopened", r)
	}
}

// TestAKillWithinTheSettleIsCounted: the OS kills web again before
// recover's settle check, so recover says it exited at once. The next
// sample judges that end: the kill counts toward max_per_hour.
func TestAKillWithinTheSettleIsCounted(t *testing.T) {
	s, _, log, clk, web := memTest(t)
	die := paneDies(s)
	run := s.Actions.Run
	s.Actions.Run = func(argv []string) error {
		err := run(argv)
		if slices.Contains(argv, "respawn-pane") {
			log.kill(6000, clk.now())
			die()
		}
		return err
	}
	oomIn(s, log, clk, web)
	afterDelay(s, clk)
	if r := rowOf(s, "c1"); r.State != state.RecoverFailed || !strings.Contains(r.Why, "exited at once") {
		t.Fatalf("row %+v, want failed: exited at once", r)
	}
	deadAs(s, 0, 9, sample.Machine{})
	s.Kills.mu.Lock()
	n := len(s.Kills.by["c1"])
	s.Kills.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d kills counted, want 2", n)
	}
}
