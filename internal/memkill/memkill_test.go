package memkill

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const fixtures = "../../testdata/memkill"

var (
	since  = time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	until  = time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	killAt = time.UnixMicro(1797212340123456)
	// paneAt is when tmux-spawn-1.scope started pane 4242 in the fixtures.
	paneAt = time.Unix(1797199200, 0)
)

func (e End) from(at time.Time) End { e.Started = at; return e }

// logs is a fake host: which fixture file each log read prints. An empty
// name prints nothing; errs names what a command fails with. probe is
// what the kernel readability probe prints ("": a readable kernel log,
// "-": nothing).
type logs struct {
	user, started, kernel, mac, probe string
	errs                              map[string]error
	calls                             [][]string
}

func (l *logs) run(t *testing.T) func(context.Context, []string) ([]byte, error) {
	return func(ctx context.Context, argv []string) ([]byte, error) {
		l.calls = append(l.calls, argv)
		if err := l.errs[argv[0]]; err != nil {
			return nil, err
		}
		var name string
		switch {
		case argv[0] == "log":
			name = l.mac
		case slices.Contains(argv, "-k") && slices.Contains(argv, "-n"):
			name = cmp.Or(l.probe, "kernel.json")
		case slices.Contains(argv, "-k"):
			name = l.kernel
		case slices.Contains(argv, "MESSAGE_ID="+startedID):
			name = l.started
		default:
			name = l.user
		}
		if name == "" || name == "-" {
			if slices.Contains(argv, "-g") {
				return nil, noMatch(t) // journalctl -g exits 1 when nothing matches
			}
			return nil, nil
		}
		b, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return b, nil
	}
}

// noMatch is the error journalctl -g gives when nothing matches: exit
// status 1 and no output (measured on systemd 255).
func noMatch(t *testing.T) error {
	err := exec.Command("false").Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 {
		t.Fatalf("false gave %v, want exit status 1", err)
	}
	return err
}

func linux(t *testing.T, l *logs) Reader { return Reader{GOOS: "linux", Run: l.run(t)} }

func end(unit string, pid int) End {
	return End{Unit: unit, PID: pid, Since: since, Until: until}
}

func mustKill(t *testing.T, r Reader, e End) Kill {
	t.Helper()
	k, ok, err := r.Cause(context.Background(), e)
	if err != nil || !ok {
		t.Fatalf("Cause(%+v) = %+v, %v, %v; want a kill", e, k, ok, err)
	}
	return k
}

func mustCalm(t *testing.T, r Reader, e End) {
	t.Helper()
	k, ok, err := r.Cause(context.Background(), e)
	if err != nil || ok {
		t.Fatalf("Cause(%+v) = %+v, %v, %v; want no kill", e, k, ok, err)
	}
}

func TestAnEchoedLineIsNotAKill(t *testing.T) {
	mustCalm(t, linux(t, &logs{user: "echo.json"}), end("tmux-spawn-1.scope", 4242))
}

// TestAForgedIdentifierIsNotAKill: any program can log SYSLOG_IDENTIFIER
// systemd. Only fields journald sets itself (_COMM, _SYSTEMD_USER_UNIT)
// name the user manager, so a forged record is no kill.
func TestAForgedIdentifierIsNotAKill(t *testing.T) {
	mustCalm(t, linux(t, &logs{user: "forged.json"}), end("tmux-spawn-1.scope", 4242))
}

func TestNearMissesDoNotMatch(t *testing.T) {
	t.Run("pid", func(t *testing.T) {
		mustCalm(t, linux(t, &logs{kernel: "kernel-near.json"}), end("", 4242))
		mustCalm(t, linux(t, &logs{kernel: "kernel-near.json"}), end("tmux-spawn-1.scope", 4242))
	})
	t.Run("unit", func(t *testing.T) {
		mustCalm(t, linux(t, &logs{user: "near-unit.json"}), end("tmux-spawn-1.scope", 4242))
	})
	t.Run("started pid", func(t *testing.T) {
		// tmux-spawn-10.scope started pane 42420, and it was killed: not 4242's.
		mustCalm(t, linux(t, &logs{started: "started.json", user: "near-unit.json"}), end("", 424).from(paneAt))
	})
	t.Run("window", func(t *testing.T) {
		e := end("tmux-spawn-1.scope", 4242)
		e.Since, e.Until = killAt.Add(time.Second), killAt.Add(time.Hour)
		mustCalm(t, linux(t, &logs{user: "oomd-failed.json", kernel: "kernel.json"}), e)
		e.Since, e.Until = killAt.Add(-time.Hour), killAt.Add(-time.Second)
		mustCalm(t, linux(t, &logs{user: "oomd-failed.json", kernel: "kernel.json"}), e)
	})
	t.Run("mac pid", func(t *testing.T) {
		r := Reader{GOOS: "darwin", Run: (&logs{mac: "mac.ndjson"}).run(t)}
		mustCalm(t, r, end("", 424))
		mustCalm(t, r, end("", 2420))
	})
}

func (e End) with(children ...int) End { e.Children = children; return e }

func TestNoLogIsUnknown(t *testing.T) {
	denied := errors.New("exit status 1")
	for _, c := range []struct {
		name, goos, fix string
		errs            map[string]error
	}{
		{"journal denied", "linux", "systemd-journal", map[string]error{"journalctl": denied}},
		{"no journalctl, dmesg denied", "linux", "dmesg_restrict", map[string]error{
			"journalctl": &exec.Error{Name: "journalctl", Err: exec.ErrNotFound}, "dmesg": denied}},
		{"mac", "darwin", "log show", map[string]error{"log": errors.New("exit status 64")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Reader{GOOS: c.goos, Run: (&logs{errs: c.errs}).run(t)}
			k, ok, err := r.Cause(context.Background(), end("tmux-spawn-1.scope", 4242))
			if !errors.Is(err, ErrUnreadable) {
				t.Fatalf("Cause = %+v, %v, %v; want ErrUnreadable", k, ok, err)
			}
			if ok {
				t.Error("an unreadable log reports a kill")
			}
			if errors.Is(err, ErrNoKernelLog) {
				t.Error("a log that failed to read is not the empty kernel log")
			}
			var u *Unreadable
			if !errors.As(err, &u) || !strings.Contains(u.Fix, c.fix) {
				t.Errorf("fix line = %q, want it to name %q", u.Fix, c.fix)
			}
		})
	}
}

func TestOomdScopeKill(t *testing.T) {
	k := mustKill(t, linux(t, &logs{user: "oomd-failed.json"}), end("tmux-spawn-1.scope", 4242))
	if !k.At.Equal(killAt) || k.By != "systemd-oomd" {
		t.Errorf("kill = %+v, want At %v By systemd-oomd", k, killAt)
	}
}

func TestOomdKilledInUnit(t *testing.T) {
	k := mustKill(t, linux(t, &logs{user: "oomd-killed.json"}), end("tmux-spawn-1.scope", 4242))
	if k.By != "systemd-oomd" {
		t.Errorf("By = %q", k.By)
	}
}

func TestUnitFromStartedRecord(t *testing.T) {
	l := &logs{started: "started.json", user: "oomd-failed.json"}
	mustKill(t, linux(t, l), end("", 4242).from(paneAt))
	var unitRead bool
	for _, argv := range l.calls {
		if i := slices.Index(argv, "-u"); i >= 0 && argv[i+1] == "tmux-spawn-1.scope" {
			unitRead = true
		}
	}
	if !unitRead {
		t.Errorf("no journal read for the started unit: %q", l.calls)
	}
}

func TestKernelOOM(t *testing.T) {
	k := mustKill(t, linux(t, &logs{kernel: "kernel.json"}), end("tmux-spawn-1.scope", 4242))
	if !k.At.Equal(time.UnixMicro(1797212340500000)) || k.By != "kernel" {
		t.Errorf("kill = %+v", k)
	}
	mustKill(t, linux(t, &logs{kernel: "kernel.json"}), end("", 1).with(5151))
}

func TestMacJetsam(t *testing.T) {
	r := Reader{GOOS: "darwin", Run: (&logs{mac: "mac.ndjson"}).run(t)}
	k := mustKill(t, r, end("", 4242))
	if !k.At.Equal(killAt) || k.By != "jetsam" {
		t.Errorf("kill = %+v", k)
	}
}

// TestMacJetsamFromAUserProcessIsNotAKill: only the kernel's own record
// counts. A user process can write the same words to the unified log.
func TestMacJetsamFromAUserProcessIsNotAKill(t *testing.T) {
	mustCalm(t, Reader{GOOS: "darwin", Run: (&logs{mac: "mac-user.ndjson"}).run(t)}, end("", 4242))
}

func TestCalmEndHasNoKill(t *testing.T) {
	mustCalm(t, linux(t, &logs{started: "started.json", user: "calm.json"}), end("tmux-spawn-1.scope", 4242))
	mustCalm(t, linux(t, &logs{started: "started.json", user: "calm.json"}), end("", 4242).from(paneAt))
}

func TestAnEmptyKernelLogIsUnreadable(t *testing.T) {
	r := linux(t, &logs{user: "calm.json", probe: "-"})
	_, ok, err := r.Cause(context.Background(), end("tmux-spawn-1.scope", 4242))
	var u *Unreadable
	if ok || !errors.Is(err, ErrUnreadable) || !errors.Is(err, ErrNoKernelLog) || !errors.As(err, &u) {
		t.Fatalf("Cause = %v, %v; want ErrNoKernelLog", ok, err)
	}
	if want := "add your user to the systemd-journal group (sudo usermod -aG systemd-journal <you>), then log in again"; u.Fix != want {
		t.Errorf("fix = %q, want %q", u.Fix, want)
	}
}

func TestAnEmptyWindowInAReadableKernelLogIsCalm(t *testing.T) {
	l := &logs{user: "calm.json"}
	mustCalm(t, linux(t, l), end("tmux-spawn-1.scope", 4242))
	var probed bool
	for _, argv := range l.calls {
		if slices.Equal(argv, []string{"journalctl", "-k", "-q", "-o", "json", "-n", "1", "--no-pager"}) {
			probed = true
		}
	}
	if !probed {
		t.Errorf("no readability probe: %q", l.calls)
	}
}

func TestStartedLookupReadsNewestFirst(t *testing.T) {
	l := &logs{started: "started.json", user: "oomd-failed.json"}
	mustKill(t, linux(t, l), end("", 4242).from(paneAt))
	for _, argv := range l.calls {
		if !slices.Contains(argv, "MESSAGE_ID="+startedID) {
			continue
		}
		g := slices.Index(argv, "-g")
		n := slices.Index(argv, "-n")
		if !slices.Contains(argv, "--reverse") || n < 0 || argv[n+1] != "1" || g < 0 || argv[g+1] != "tmux child pane 4242 " {
			t.Errorf("started lookup %q: want --reverse, -n 1 and -g 'tmux child pane 4242 '", argv)
		}
		return
	}
	t.Fatalf("no started lookup: %q", l.calls)
}

func TestATimeoutSaysSo(t *testing.T) {
	block := func(ctx context.Context, argv []string) ([]byte, error) {
		<-ctx.Done()
		return nil, errors.New("signal: killed")
	}
	for _, e := range []End{end("", 4242), end("tmux-spawn-1.scope", 4242)} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		_, ok, err := Reader{GOOS: "linux", Run: block}.Cause(ctx, e)
		cancel()
		if ok || !errors.Is(err, ErrUnreadable) {
			t.Fatalf("Cause = %v, %v; want ErrUnreadable", ok, err)
		}
		if msg := err.Error(); !strings.Contains(msg, "did not answer within 3s") || strings.Contains(msg, "systemd-journal group") {
			t.Errorf("error = %q, want the timeout and not the journal group", msg)
		}
	}
}

func TestNoStartedTimeSkipsTheLookup(t *testing.T) {
	l := &logs{started: "started.json", user: "oomd-failed.json"}
	mustCalm(t, linux(t, l), end("", 4242))
	for _, argv := range l.calls {
		if slices.Contains(argv, "MESSAGE_ID="+startedID) {
			t.Errorf("a Started lookup with no start time: %q", argv)
		}
	}
}

func TestStartedLookupIsBoundedByStart(t *testing.T) {
	l := &logs{started: "started.json", user: "oomd-failed.json"}
	mustKill(t, linux(t, l), end("", 4242).from(paneAt))
	for _, argv := range l.calls {
		if !slices.Contains(argv, "MESSAGE_ID="+startedID) {
			continue
		}
		since, until := slices.Index(argv, "--since"), slices.Index(argv, "--until")
		if since < 0 || until < 0 || argv[since+1] != "@1797199195" || argv[until+1] != "@1797199205" {
			t.Errorf("started lookup %q: want --since @1797199195 --until @1797199205", argv)
		}
		return
	}
	t.Fatalf("no started lookup: %q", l.calls)
}

func TestAMissingStartedRecordIsNotUnreadable(t *testing.T) {
	l := &logs{kernel: "kernel.json"}
	mustCalm(t, linux(t, l), end("", 9999).from(paneAt))
	if !slices.ContainsFunc(l.calls, func(argv []string) bool { return slices.Contains(argv, "-k") }) {
		t.Errorf("no kernel read after a missing Started record: %q", l.calls)
	}
}
