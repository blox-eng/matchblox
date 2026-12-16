package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/tmuxtest"

	"github.com/blox-eng/matchblox/internal/askpass"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/service"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/statefile"
	"github.com/blox-eng/matchblox/internal/transport"

	"github.com/blox-eng/matchblox/internal/testhome"
)

// TestMain lets a test start this binary as `matchblox <args>`.
func TestMain(m *testing.M) {
	if args := os.Getenv("MATCHBLOX_TEST_ARGS"); args != "" {
		if err := run(strings.Split(args, "\x1f")); err != nil {
			if errors.Is(err, errRestart) {
				os.Exit(exitRestart)
			}
			if !errors.Is(err, errShown) {
				fmt.Fprintln(os.Stderr, "matchblox:", err) // as main says it
			}
			os.Exit(1)
		}
		os.Exit(0)
	}
	// The replay draws the demo clock's times, never this machine's zone.
	time.Local = time.UTC
	// Pair tests stay off this machine's tailscale and sshd.
	setup.SetPairProbe(setup.PairProbe{LookPath: func(string) (string, error) { return "", errors.New("not found") }})
	os.Exit(testhome.Run(m))
}

func fixtures(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../testdata/machine")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// isolate points the socket and state at fresh short directories.
func isolate(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "mb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	return transport.SocketPath()
}

func hello(t *testing.T, c transport.Conn) proto.Hello {
	t.Helper()
	if err := c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version}); err != nil {
		t.Fatal(err)
	}
	env, err := c.Recv()
	if err != nil || env.Kind != proto.KindHello {
		t.Fatalf("hello: %+v, %v", env, err)
	}
	var h proto.Hello
	_ = json.Unmarshal(env.Body, &h)
	return h
}

func TestConsoleStartsService(t *testing.T) {
	path := isolate(t)
	if _, err := transport.Dial(path, 100*time.Millisecond); err == nil {
		t.Fatal("a service already runs on the fresh socket")
	}
	var child *exec.Cmd
	spawnService = func() error {
		child = exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "MATCHBLOX_TEST_ARGS=serve\x1f--fixtures\x1f"+fixtures(t))
		detach(child)
		return child.Start()
	}
	t.Cleanup(func() {
		if child != nil && child.Process != nil {
			child.Process.Kill()
			child.Wait()
		}
	})
	c, err := ensureService(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if h := hello(t, c); h.Version != proto.Version {
		t.Fatalf("hello %+v", h)
	}
	// A second console finds the running service and starts nothing.
	spawnService = func() error { t.Fatal("started a second service"); return nil }
	c2, err := ensureService(path)
	if err != nil {
		t.Fatal(err)
	}
	c2.Close()
}

func TestEnsureServiceGivesUpWithTheFix(t *testing.T) {
	path := isolate(t)
	spawnService = func() error { return nil } // starts nothing
	start := time.Now()
	_, err := ensureService(path)
	if err == nil || !strings.Contains(err.Error(), "matchblox serve") {
		t.Fatalf("err %v, want the command to run", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("gave up after %v, want about 2 s", d)
	}
}

// The user unit starts serve again only after a nonzero exit: a binary
// replaced with one that does not run, or a removed socket, says so; a
// second serve, or a binary removed with nothing in its place
// (uninstalled), exits 0.
func TestServeAsksForARestart(t *testing.T) {
	t.Setenv(unitEnv, "1")
	old := execFn
	execFn = func(string, []string, []string) error { t.Error("serve ran a binary that does not run"); return nil }
	t.Cleanup(func() { execFn = old })
	for _, tc := range []struct {
		name    string
		after   func(exe, sock string) error
		restart bool
	}{
		{"replaced", func(exe, _ string) error { return os.WriteFile(exe, []byte("v2, longer"), 0o600) }, true},
		{"socket gone", func(_, sock string) error { return os.Remove(sock) }, true},
		{"uninstalled", func(exe, _ string) error { return os.Remove(exe) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolate(t)
			exe := filepath.Join(t.TempDir(), "matchblox")
			if err := os.WriteFile(exe, []byte("v1"), 0o600); err != nil {
				t.Fatal(err)
			}
			s := newService(config.Default(), fixtures(t))
			s.Exe, s.ExeEvery = exe, 10*time.Millisecond
			done := make(chan error, 1)
			go func() { done <- serve(path, nil, func() *service.Service { return s }) }()
			deadline := time.Now().Add(waitLimit)
			for {
				c, err := transport.Dial(path, 100*time.Millisecond)
				if err == nil {
					c.Close()
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(err)
				}
				time.Sleep(10 * time.Millisecond)
			}
			// A change before the watch's first look is the binary it knows.
			select {
			case <-s.Watching():
			case <-time.After(waitLimit):
				t.Fatal("the watch did not start")
			}
			if err := tc.after(exe, path); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if errors.Is(err, errRestart) != tc.restart || !tc.restart && err != nil {
					t.Fatalf("serve returned %v, want a restart: %v", err, tc.restart)
				}
			case <-time.After(waitLimit):
				t.Fatal("serve kept running")
			}
		})
	}
	t.Run("already runs", func(t *testing.T) {
		path := isolate(t)
		serveInProcess(t, path)
		if err := serve(path, nil, func() *service.Service { return newService(config.Default(), fixtures(t)) }); err != nil {
			t.Fatalf("serve returned %v, want nil", err)
		}
	})
}

// The serve a user unit starts waits for the socket instead of leaving with
// exit 0, so the unit stays up and serves once the console's serve stops.
func TestServeOfTheUnitWaitsForTheSocket(t *testing.T) {
	path := isolate(t)
	old := socketWait
	socketWait = 20 * time.Millisecond
	t.Cleanup(func() { socketWait = old })
	t.Setenv(unitEnv, "1")
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	first := make(chan error, 1)
	go func() { first <- newService(config.Default(), fixtures(t)).Serve(ctx, l) }()

	// The state (numbers, holds, the stoker) is read once the socket is
	// this serve's: the other serve changes it while this one waits.
	built := make(chan struct{}, 1)
	mk := func() *service.Service {
		built <- struct{}{}
		s := newService(config.Default(), fixtures(t))
		s.ExeEvery = 10 * time.Millisecond
		return s
	}
	done := make(chan error, 1)
	go func() { done <- serve(path, nil, mk) }()
	select {
	case err := <-done:
		t.Fatalf("the unit's serve left with %v while the socket was in use", err)
	case <-built:
		t.Fatal("the unit's serve read its state while another serve owned the socket")
	case <-time.After(200 * time.Millisecond):
	}
	if os.Getenv(unitEnv) != "" {
		t.Error("what serve starts inherits " + unitEnv)
	}
	cancel()
	<-first
	deadline := time.Now().Add(waitLimit)
	for {
		if c, err := transport.Dial(path, 100*time.Millisecond); err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the unit's serve did not take the socket over")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, errRestart) {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(waitLimit):
		t.Fatal("serve kept running")
	}
}

// waitLimit bounds a wait for something that happens on its own (a serve
// that stops, a socket that answers): long, so a loaded runner never trips it.
const waitLimit = 10 * time.Second

// TestServeOfTheUnitStopsForAnInstallWhileItWaits: a binary installed while
// the unit's serve waits for the socket ends the other serve, and the
// unit's, running the old code, must not take the new binary for its own:
// it stops for a restart once it has the socket.
func TestServeOfTheUnitStopsForAnInstallWhileItWaits(t *testing.T) {
	path := isolate(t)
	old, oldSelf := socketWait, selfPath
	socketWait = 20 * time.Millisecond
	t.Cleanup(func() { socketWait, selfPath = old, oldSelf })
	t.Setenv(unitEnv, "1")
	exe := filepath.Join(t.TempDir(), "matchblox")
	if err := os.WriteFile(exe, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	selfPath = func() string { return exe }
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	first := make(chan error, 1)
	go func() { first <- newService(config.Default(), fixtures(t)).Serve(ctx, l) }()
	// The binary as the unit's process started on it.
	at, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- serve(path, at, func() *service.Service {
			s := newService(config.Default(), fixtures(t))
			s.Exe, s.ExeEvery = exe, 10*time.Millisecond
			return s
		})
	}()
	if err := os.WriteFile(exe, []byte("v2, a new install"), 0o600); err != nil {
		t.Fatal(err)
	}
	cancel() // the install ends the other serve
	<-first
	select {
	case err := <-done:
		if !errors.Is(err, errRestart) {
			t.Fatalf("serve returned %v, want a restart", err)
		}
	case <-time.After(waitLimit):
		t.Fatal("the unit's serve runs the old code on, after the install")
	}
}

// TestServeOfTheUnitStopsForAnInstallWhileTheOtherServes: a console's
// serve updates by running the new binary in its own place, so it keeps
// the socket. The unit's serve, waiting, must not run the old code on for
// ever (2026-11-21: a unit's serve ran a deleted binary for two days): it
// stops for the unit to start the new one, while the other still serves.
func TestServeOfTheUnitStopsForAnInstallWhileTheOtherServes(t *testing.T) {
	path := isolate(t)
	old, oldSelf := socketWait, selfPath
	socketWait = 20 * time.Millisecond
	t.Cleanup(func() { socketWait, selfPath = old, oldSelf })
	t.Setenv(unitEnv, "1")
	exe := filepath.Join(t.TempDir(), "matchblox")
	if err := os.WriteFile(exe, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	selfPath = func() string { return exe }
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = newService(config.Default(), fixtures(t)).Serve(ctx, l) }()
	at, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- serve(path, at, func() *service.Service {
			t.Error("the unit's serve built its service while another serve owned the socket")
			return newService(config.Default(), fixtures(t))
		})
	}()
	installOver(t, exe, path)
	select {
	case err := <-done:
		if !errors.Is(err, errRestart) {
			t.Fatalf("serve returned %v, want a restart", err)
		}
	case <-time.After(waitLimit):
		t.Fatal("the unit's serve waits on in the old code, after the install")
	}
}

// installOver writes a new binary over exe, as an install does.
func installOver(t *testing.T, exe, _ string) {
	if err := os.WriteFile(exe, []byte("v2, a new install"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// replaceAct is a newer console's service:replace: the binary stays.
func replaceAct(t *testing.T, _, sock string) {
	c, err := transport.Dial(sock, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version}); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(proto.KindAct, "r", proto.Act{RecID: "service:replace"}); err != nil {
		t.Fatal(err)
	}
	for {
		env, err := c.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind == proto.KindResult && env.ID == "r" {
			return
		}
	}
}

// replaceServed runs serve on a binary of mode, stops it with stop, and
// returns the binary, the binaries execFn was asked to run, the environment
// of the last one, and what serve returned. At each exec the socket is free
// for the new process to listen on.
func replaceServed(t *testing.T, mode os.FileMode, execErr error, stop func(t *testing.T, exe, sock string)) (exe string, execs, env []string, err error) {
	t.Helper()
	path := isolate(t)
	exe = filepath.Join(t.TempDir(), "matchblox")
	if err := os.WriteFile(exe, []byte("v1"), mode); err != nil {
		t.Fatal(err)
	}
	old := execFn
	execFn = func(argv0 string, argv, envv []string) error {
		execs, env = append(execs, argv0), envv
		if !slices.Equal(argv, os.Args) {
			t.Errorf("exec %v, want this process's arguments %v", argv, os.Args)
		}
		l, err := transport.Listen(path)
		if err != nil {
			t.Errorf("the new binary cannot listen on the socket: %v", err)
		} else {
			l.Close()
		}
		return execErr
	}
	t.Cleanup(func() { execFn = old })
	at, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	s := newService(config.Default(), fixtures(t))
	s.Exe, s.ExeEvery = exe, 10*time.Millisecond
	done := make(chan error, 1)
	go func() { done <- serve(path, at, func() *service.Service { return s }) }()
	select {
	case <-s.Watching():
	case <-time.After(waitLimit):
		t.Fatal("the watch did not start")
	}
	stop(t, exe, path)
	select {
	case err = <-done:
	case <-time.After(waitLimit):
		t.Fatal("serve kept running")
	}
	return exe, execs, env, err
}

// TestReplacedServiceRunsAgainWithoutAUnit: no unit starts the new binary,
// so the service runs it in its own place.
func TestReplacedServiceRunsAgainWithoutAUnit(t *testing.T) {
	t.Setenv(unitEnv, "")
	exe, execs, _, err := replaceServed(t, 0o700, nil, installOver)
	if err != nil || !slices.Equal(execs, []string{exe}) {
		t.Fatalf("serve returned %v, ran %v, want %s once", err, execs, exe)
	}
}

// TestAServiceAConsoleReplacesExits: a newer console's replace leaves the
// binary as it was; the console starts the next serve.
func TestAServiceAConsoleReplacesExits(t *testing.T) {
	t.Setenv(unitEnv, "")
	if _, execs, _, err := replaceServed(t, 0o700, nil, replaceAct); !errors.Is(err, errRestart) || len(execs) != 0 {
		t.Fatalf("serve returned %v, ran %v", err, execs)
	}
}

// TestReplacedServiceUnderAUnitRunsAgainInPlace: under the unit too, the
// service runs the new binary in its own place. Its pid stays, so systemd
// sees no exit and ends none of the tmux servers the service started. The
// new serve is the unit's again.
func TestReplacedServiceUnderAUnitRunsAgainInPlace(t *testing.T) {
	t.Setenv(unitEnv, "1")
	exe, execs, env, err := replaceServed(t, 0o700, nil, installOver)
	if err != nil || !slices.Equal(execs, []string{exe}) {
		t.Fatalf("serve returned %v, ran %v, want %s once", err, execs, exe)
	}
	if !slices.Contains(env, unitEnv+"=1") {
		t.Fatalf("the new serve does not know it is the unit's: %v", env)
	}
}

// TestFailedExecFallsBackToExit: a binary that does not run is never run,
// and an exec that fails exits for a restart as before, with a unit or
// without one.
func TestFailedExecFallsBackToExit(t *testing.T) {
	for _, unit := range []string{"", "1"} {
		t.Setenv(unitEnv, unit)
		if _, execs, _, err := replaceServed(t, 0o700, errors.New("exec format error"), installOver); !errors.Is(err, errRestart) || len(execs) != 1 {
			t.Fatalf("unit %q, a failed exec: serve returned %v, ran %v", unit, err, execs)
		}
		if _, execs, _, err := replaceServed(t, 0o600, nil, installOver); !errors.Is(err, errRestart) || len(execs) != 0 {
			t.Fatalf("unit %q, a binary that does not run: serve returned %v, ran %v", unit, err, execs)
		}
	}
}

func serveInProcess(t *testing.T, path string) {
	t.Helper()
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := newService(config.Default(), fixtures(t))
	go s.Serve(ctx, l)
}

func TestStatusReadsService(t *testing.T) {
	path := isolate(t)
	serveInProcess(t, path)
	var out bytes.Buffer
	if err := status(&out, path, config.Default(), "", true); err != nil {
		t.Fatal(err)
	}
	// Only the fixture machine has this session; the live machine does not.
	if !strings.Contains(out.String(), "app-feature") {
		t.Fatalf("status did not read the service:\n%s", out.String())
	}
}

// TestStatusWarnsOfTheStokersPaneKey: matchblox starts the stoker agent
// itself, and a config that still names [stoker] pane is told so.
func TestStatusWarnsOfTheStokersPaneKey(t *testing.T) {
	path := isolate(t)
	serveInProcess(t, path)
	cfg := config.Default()
	cfg.Stoker.PaneSet = true
	var out bytes.Buffer
	if err := status(&out, path, cfg, "", true); err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(out.String(), "\n"); first != stokerPaneGone {
		t.Fatalf("status said:\n%s", out.String())
	}
	out.Reset()
	if err := status(&out, path, config.Default(), "", true); err != nil || strings.Contains(out.String(), stokerPaneGone) {
		t.Fatalf("a config without the key was warned: %v\n%s", err, out.String())
	}
}

func TestServeStdioRelaysToService(t *testing.T) {
	path := isolate(t)
	serveInProcess(t, path)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go serveStdio(path, inR, outW, false, "") //nolint:errcheck // ends with the test
	c := transport.Stdio(outR, inW)
	defer c.Close()
	if h := hello(t, c); h.Version != proto.Version {
		t.Fatalf("hello over stdio %+v", h)
	}
}

func TestServiceStartsOutsideAnyWorktree(t *testing.T) {
	isolate(t)
	link := filepath.Join(t.TempDir(), "matchblox")
	if err := os.Symlink(os.Args[0], link); err != nil {
		t.Fatal(err)
	}
	defer func(a string) { os.Args[0] = a }(os.Args[0])
	os.Args[0] = link
	c, closeLog, err := serviceCmd()
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	if c.Dir != "/" {
		t.Fatalf("the service would keep the console's cwd %q, which pins that worktree as in use", c.Dir)
	}
	if c.SysProcAttr == nil {
		t.Fatal("the service is not detached")
	}
	if c.Args[1] != "serve" {
		t.Fatalf("argv %v", c.Args)
	}
	if c.Path != link {
		t.Fatalf("the service starts as %q, not the invoked link %q: it would watch a file an upgrade never changes", c.Path, link)
	}
}

func TestInvokedPathKeepsTheLink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "matchblox-0.1.0"), filepath.Join(dir, "matchblox")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if got := invokedPath(link); got != link {
		t.Fatalf("by path: got %q, want the link %q", got, link)
	}
	t.Setenv("PATH", dir)
	if got := invokedPath("matchblox"); got != link {
		t.Fatalf("by name: got %q, want the link %q", got, link)
	}
}

// fakeService answers every console with hello and one snapshot taken at.
func fakeService(t *testing.T, path string, at time.Time) {
	t.Helper()
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			c := transport.NewConn(nc)
			_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
			st := proto.State{}
			st.At = at
			_ = c.Send(proto.KindSnapshot, "", st)
		}
	}()
}

func TestStatusRefusesAStuckService(t *testing.T) {
	path := isolate(t)
	fakeService(t, path, time.Now().Add(-time.Hour))
	if _, ok := fromService(path, staleAfter); ok {
		t.Fatal("an hour-old snapshot from a stuck sample loop was taken as current")
	}
	path2 := filepath.Join(filepath.Dir(path), "fresh.sock")
	fakeService(t, path2, time.Now())
	if _, ok := fromService(path2, staleAfter); !ok {
		t.Fatal("a fresh snapshot was refused")
	}
}

// A fixture tree is not this machine: its recs name panes and pids that
// exist here too, so a fixture service must run nothing.
func TestFixtureServiceRunsNothing(t *testing.T) {
	s := newService(config.Default(), fixtures(t))
	marker := filepath.Join(t.TempDir(), "ran")
	if err := s.Actions.Run([]string{"touch", marker}); err == nil {
		t.Fatal("a fixture step reported success")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a fixture step ran on the live machine")
	}
}

// fixtureHello serves one console from a fixture service and returns its hello.
func fixtureHello(t *testing.T, root string) proto.Hello {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := newService(config.Default(), root)
	a, b := net.Pipe()
	go s.Handle(ctx, transport.NewConn(b)) //nolint:errcheck // ends with the test
	c := transport.NewConn(a)
	t.Cleanup(func() { c.Close() })
	sent := make(chan error, 1)
	go func() { sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version}) }()
	env, err := c.Recv()
	if err != nil || env.Kind != proto.KindHello {
		t.Fatalf("first message %+v, %v", env, err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	var h proto.Hello
	_ = json.Unmarshal(env.Body, &h)
	return h
}

func TestFixtureHostName(t *testing.T) {
	if h := fixtureHello(t, fixtures(t)); h.Host != "ws-1" {
		t.Fatalf("host %q, want ws-1 from the fixture", h.Host)
	}
	if h := fixtureHello(t, t.TempDir()); h.Host != "fixtures" {
		t.Fatalf("host %q, want fixtures when the fixture has no hostname file", h.Host)
	}
}

func setupEnv(t *testing.T) setup.Env {
	t.Helper()
	home := t.TempDir()
	return setup.Env{GOOS: "linux", Home: home, Exe: "/bin/matchblox", StateDir: filepath.Join(home, "state"),
		Getenv: func(string) string { return "" },
		LookPath: func(name string) (string, error) {
			if name == "claude" || name == "tmux" {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		Source: func(string) error { return nil },
		Run:    func([]string) error { return nil }} // no real launchctl or systemctl
}

func TestSetupCommandOpensWhatTheBuilderTypes(t *testing.T) {
	e := setupEnv(t)
	var out strings.Builder
	var ran [][]string
	err := setupDoors(e, strings.NewReader("y\n\n\nn\n\n"), &out, func(argv []string) error { ran = append(ran, argv); return nil })
	if err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"✓ Install tmux", "Add the queue hooks", "+    \"Stop\": [", "wrote " + filepath.Join(e.Home, ".claude", "settings.json"), "Add the way back", "Open a guide session", "uses your tokens"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(e.Home, ".claude", "settings.json")); !strings.Contains(string(b), "/bin/matchblox hook Stop") {
		t.Errorf("hooks not written:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(e.Home, ".tmux.conf")); err == nil {
		t.Error("Enter wrote the way back")
	}
	if ran != nil {
		t.Errorf("ran %q on n", ran)
	}
}

func TestSetupCommandShowsClosedDoors(t *testing.T) {
	e := setupEnv(t)
	if err := setup.Close(e, doors.Guide); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	var ran [][]string
	if err := setupDoors(e, strings.NewReader("\n\n\n\n\ny\n"), &out, func(argv []string) error { ran = append(ran, argv); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || ran[0][0] != "claude" {
		t.Fatalf("ran %q:\n%s", ran, out.String())
	}
}

func TestFirstRunWritesTheConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "matchblox", "config.toml")
	firstRun(p, 16, 64<<30)
	cfg, err := config.Load(p)
	if err != nil || cfg.Alerts.Load1Over != 16 {
		t.Fatalf("config %+v, %v", cfg.Alerts, err)
	}
}

func TestFirstArgThatIsNoCommandIsAHost(t *testing.T) {
	for _, c := range []struct {
		args      []string
		cmd, host string
		rest      []string
		wantErr   bool
	}{
		{nil, "console", "", nil, false},
		{[]string{"--no-motion"}, "console", "", []string{"--no-motion"}, false},
		{[]string{"serve", "--stdio"}, "serve", "", []string{"--stdio"}, false},
		{[]string{"ws-1"}, "console", "ws-1", nil, false},
		{[]string{"ws-1", "--no-motion"}, "console", "ws-1", []string{"--no-motion"}, false},
		{[]string{"me@build.example.com"}, "console", "me@build.example.com", nil, false},
		{[]string{"ws;1"}, "", "", nil, true},
	} {
		cmd, host, rest, err := parseCommand(c.args)
		if (err != nil) != c.wantErr || cmd != c.cmd || host != c.host || strings.Join(rest, " ") != strings.Join(c.rest, " ") {
			t.Errorf("parseCommand(%q) = %q %q %q %v", c.args, cmd, host, rest, err)
		}
	}
}

func TestAskpassModeOnlyForAPrompt(t *testing.T) {
	set := func(k string) string {
		switch k {
		case askpass.EnvSocket:
			return "/tmp/s"
		case askpass.EnvToken:
			return "t"
		}
		return ""
	}
	noToken := func(k string) string {
		if k == askpass.EnvSocket {
			return "/tmp/s"
		}
		return ""
	}
	for _, c := range []struct {
		args []string
		env  func(string) string
		want bool
	}{
		{[]string{"Password: "}, set, true},
		{[]string{"Enter passphrase for key '/k': "}, set, true},
		{[]string{"Password: "}, os.Getenv, false},
		{[]string{"Password: "}, noToken, false},
		{[]string{"ws-1"}, noToken, false},
		{nil, set, false},
		{[]string{"Password:", "x"}, set, false},
		{[]string{"version"}, set, false},
		{[]string{"serve"}, set, false},
		{[]string{"gate"}, set, false},
		{[]string{"authorize"}, set, false},
		{[]string{"hook"}, set, false},
		{[]string{"push"}, set, false},
	} {
		if got := askpassMode(c.args, c.env); got != c.want {
			t.Errorf("askpassMode(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}

// TestRunWithoutTokenIsNoAskpass: a shell that has only MATCHBLOX_ASKPASS
// runs `matchblox <host>` as usual. "ws;1" is refused before anything
// starts, so the error shows which way run went.
func TestRunWithoutTokenIsNoAskpass(t *testing.T) {
	t.Setenv(askpass.EnvSocket, "/tmp/none")
	t.Setenv(askpass.EnvToken, "")
	// Not a slice literal: gosec then flags gate.go args[1] (G602).
	if err := run(strings.Fields("ws;1")); err == nil || errors.Is(err, errShown) || !strings.Contains(err.Error(), "not a command or a host") {
		t.Fatalf("run took the askpass way: %v", err)
	}
}

// fakeRemote puts an ssh on PATH whose far side is this test binary, as
// `matchblox serve --stdio` on an isolated host.
func fakeRemote(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	far := filepath.Join(dir, "far")
	if err := os.Mkdir(far, 0o700); err != nil {
		t.Fatal(err)
	}
	ssh := "#!/bin/sh\nwhile [ $# -gt 0 ]; do case \"$1\" in -o|-i) shift 2;; --) shift; break;; -*) shift;; *) break;; esac; done\nshift\nexec sh -c \"$*\"\n"
	mb := "#!/bin/sh\nMATCHBLOX_TEST_ARGS=\"$(printf '%s\\037%s' \"$1\" \"$2\")\" exec " + os.Args[0] + "\n"
	for name, body := range map[string]string{filepath.Join(dir, "ssh"): ssh, filepath.Join(far, "matchblox"): mb} {
		if err := os.WriteFile(name, []byte(body), 0o700); err != nil { //nolint:gosec // a test script
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+far+":"+os.Getenv("PATH"))
}

func TestRemoteReachesTheHostService(t *testing.T) {
	path := isolate(t)
	serveInProcess(t, path)
	fakeRemote(t)
	key := filepath.Join(t.TempDir(), remote.KeyName)
	if err := os.WriteFile(key, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := remote.Connect(context.Background(), remote.Target{Host: "ws-1", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if h := hello(t, c); h.Version != proto.Version {
		t.Fatalf("hello over ssh %+v", h)
	}
	for {
		env, err := c.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind == proto.KindSnapshot {
			return
		}
	}
}

// TestAgentLookPathFindsTheAgentsOwnDirs: the service can be the first to
// run, with a small PATH; the agents' own install dirs are searched too.
func TestAgentLookPathFindsTheAgentsOwnDirs(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".opencode", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	look := agentLookPath(home)
	if p, err := look("opencode"); err != nil || p != filepath.Join(dir, "opencode") {
		t.Fatalf("opencode: %q, %v", p, err)
	}
	if _, err := look("no-such-agent-x7"); err == nil {
		t.Fatal("found an agent that is not there")
	}
}

// The night door is a key in the console, not a file: setup points to it
// and asks nothing.
func TestSetupCommandPointsTheNightToTheConsole(t *testing.T) {
	e := setupEnv(t)
	var out strings.Builder
	if err := setupDoors(e, strings.NewReader("\n\n\n\n\ny\n"), &out, func([]string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	night := got[strings.Index(got, "Try a night"):strings.Index(got, "Write your ways")]
	if strings.Contains(got, "no door") || strings.Contains(night, "y opens it") || !strings.Contains(night, "press n in the console") {
		t.Fatalf("setup:\n%s", got)
	}
}

func TestSetupCommandAsksForTheMouseAfterTheWayBack(t *testing.T) {
	for _, c := range []struct {
		answers string
		on      bool
	}{{"\n\n\ny\ny\n", true}, {"\n\n\ny\n\n", false}} {
		e := setupEnv(t)
		var out strings.Builder
		if err := setupDoors(e, strings.NewReader(c.answers), &out, func([]string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(e.Home, ".tmux.conf"))
		if err != nil || !strings.Contains(string(b), "=matchblox") {
			t.Fatalf("%q: way back not written (%v):\n%s", c.answers, err, out.String())
		}
		if on := strings.Contains(string(b), "set -g mouse on"); on != c.on {
			t.Fatalf("%q: mouse on = %v:\n%s", c.answers, on, out.String())
		}
		if !strings.Contains(out.String(), "+set -g mouse on") {
			t.Fatalf("%q: the mouse line is not shown before the question:\n%s", c.answers, out.String())
		}
	}
}

// TestHelpListsTheCommands: F10, --help names every command a builder or
// an agent types, one line each, before the flags.
func TestHelpListsTheCommands(t *testing.T) {
	fl, _ := newFlags()
	var buf strings.Builder
	fl.SetOutput(&buf)
	if err := fl.Parse([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("--help: %v", err)
	}
	out := buf.String()
	cmds, flags := strings.Index(out, "Commands:"), strings.Index(out, "Flags:")
	if cmds < 0 || flags < cmds {
		t.Fatalf("help:\n%s", out)
	}
	for _, c := range commands {
		if !strings.Contains(out[cmds:flags], "\n  matchblox "+c+" ") {
			t.Errorf("help does not list %s:\n%s", c, out)
		}
	}
	if !strings.Contains(out[flags:], "-json") {
		t.Errorf("help lost its flags:\n%s", out)
	}
}

// TestMergeIsACommand: the CLI twin of `p` on the board is a command, so
// help lists it and the docs must show it.
func TestMergeIsACommand(t *testing.T) {
	if !slices.Contains(commands, "merge") {
		t.Fatalf("merge is not in commands: %v", commands)
	}
}

// The pair door is a page in the console, not a file: setup points to it
// and asks nothing.
func TestSetupSaysHowToPair(t *testing.T) {
	e := setupEnv(t)
	var out strings.Builder
	if err := setupDoors(e, strings.NewReader("\n\n\n\n\ny\n"), &out, func([]string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	pair := got[strings.Index(got, "Pair a device"):strings.Index(got, "Keep matchblox running")]
	if strings.Contains(pair, "y opens it") || !strings.Contains(pair, "press Enter on it in the console, or run matchblox pair") {
		t.Fatalf("setup:\n%s", got)
	}
}

// TestCursorUsageReadsDefaultOnEveryGOOS: the default login is read on every
// OS (auth files; Keychain only as a darwin fallback source). Accounts are
// read from their folder auth.json on every OS too.
func TestCursorUsageReadsDefaultOnEveryGOOS(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		u := cursorUsage(goos)
		if !u.Reads("") {
			t.Errorf("%s: default not read, want read", goos)
		}
		if !u.Reads("/home/u/.matchblox/accounts/cursor-agent/work") {
			t.Errorf("%s: an account is not read", goos)
		}
	}
}

// TestKeychainNotFoundIsNoLogin: security's exit status 44 (no such item)
// is a missing login; any other failure is not.
func TestKeychainNotFoundIsNoLogin(t *testing.T) {
	notFound := exec.Command("sh", "-c", "exit 44").Run()
	if err := keychainErr(notFound); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("exit 44: %v, want os.ErrNotExist", err)
	}
	denied := exec.Command("sh", "-c", "exit 51").Run()
	if err := keychainErr(denied); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("exit 51: %v, want an error that is not os.ErrNotExist", err)
	}
	if err := keychainErr(nil); err != nil {
		t.Errorf("no error: %v, want nil", err)
	}
}

// TestConsoleAsk: one prompt socket per console run, in the checked base;
// none, with why, without a base or with one it cannot use.
func TestConsoleAsk(t *testing.T) {
	base, err := os.MkdirTemp("/tmp", "mb") // short: macOS $TMPDIR is too long for sun_path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	ask, closeAsk, why := consoleAsk(base, "/opt/bin/matchblox")
	if ask == nil || why != "" {
		t.Fatalf("no socket: %q", why)
	}
	if !slices.Contains(ask.Env("ws-1"), "SSH_ASKPASS=/opt/bin/matchblox") {
		t.Errorf("the helper is not the matchblox that runs, as run: %q", ask.Env("ws-1"))
	}
	sock := ""
	for _, kv := range ask.Env("ws-1") {
		if v, ok := strings.CutPrefix(kv, "MATCHBLOX_ASKPASS="); ok {
			sock = v
		}
	}
	if !strings.HasPrefix(sock, base+string(os.PathSeparator)) {
		t.Fatalf("the socket %q is not in %s", sock, base)
	}
	closeAsk()
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("the socket outlived the run")
	}
	if ask, _, why := consoleAsk("", ""); ask != nil || why == "" {
		t.Fatalf("no base: %v %q", ask, why)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ask, _, why := consoleAsk(file, ""); ask != nil || why == "" {
		t.Fatalf("a base that is a file: %v %q", ask, why)
	}
}

// TestLocalTmuxHomeIsLive: the way back goes to the session of the
// console's own pane as it is at the jump: renamed since the console
// started, and whatever session another client looks at.
func TestLocalTmuxHomeIsLive(t *testing.T) {
	name := tmuxtest.Server(t)
	tm := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-L", name}, args...)...).Output() //nolint:gosec // a test's own socket name
		if err != nil {
			t.Fatalf("tmux %q: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	tm("-f", "/dev/null", "new-session", "-d", "-s", "console", "sleep", "60")
	tm("new-session", "-d", "-s", "other", "sleep", "60")
	pane := tm("list-panes", "-t", "=console:", "-F", "#{pane_id}")
	t.Setenv("TMUX", sample.SocketPath(name)+",1,0")
	t.Setenv("TMUX_PANE", pane)
	_, home, _ := localTmux()
	if got := home(); got != "console" {
		t.Fatalf("home %q", got)
	}
	tm("rename-session", "-t", "=console", "work")
	if got := home(); got != "work" {
		t.Fatalf("home after a rename %q", got)
	}
}

// TestFixturesRunNoTmuxOnPaste: a fixture's service puts no paste into this
// machine's tmux: nothing runs on this machine, stdin included.
func TestFixturesRunNoTmuxOnPaste(t *testing.T) {
	s := newService(config.Default(), fixtures(t))
	if s.TmuxIn == nil {
		t.Fatal("the fixtures leave TmuxIn to exec")
	}
	if err := s.TmuxIn([]string{"tmux", "load-buffer", "-"}, "x"); err == nil {
		t.Fatal("a fixture's paste reached tmux")
	}
}

// A store read only at start, whose file does not parse, says to restart
// once the file is moved away: until then the store stays off. A newer file
// keeps its words, since its fix (install again, or update) restarts.
func TestAStoreReadOnlyAtStartSaysRestart(t *testing.T) {
	statefile.Build = "test"
	dir := t.TempDir()
	for _, name := range []string{"stoker.json", "holds.v2.json", "alt-numbers.v2.json", "recover.v2.json", "engage.v1.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{nope"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stderr bytes.Buffer
	openStores(&service.Service{}, dir, &stderr)
	want := "matchblox: the stoker is off: stoker.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n" +
		"matchblox: parking is off: holds.v2.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n" +
		"matchblox: session numbers are off: alt-numbers.v2.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n" +
		"matchblox: the recovery record is off: recover.v2.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n" +
		"matchblox: the order by use is off: engage.v1.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n"
	if stderr.String() != want {
		t.Fatalf("stderr\n%s\nwant\n%s", stderr.String(), want)
	}

	newer := t.TempDir()
	if err := os.WriteFile(filepath.Join(newer, "holds.v2.json"), []byte(`{"format":3,"written_by":"0.72.0","holds":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	openStores(&service.Service{}, newer, &stderr)
	if want := "matchblox: parking is off: holds.v2.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`.\n"; stderr.String() != want {
		t.Fatalf("stderr %q, want %q", stderr.String(), want)
	}
}

// TestABrokenSegmentFileIsReportedAndKept: a seats file that does not parse
// stays as it is; the service runs with the agents' own names and says why.
func TestABrokenSegmentFileIsReportedAndKept(t *testing.T) {
	statefile.Build = "test"
	dir := t.TempDir()
	path := filepath.Join(dir, "segments.v1.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &service.Service{}
	var stderr bytes.Buffer
	openStores(s, dir, &stderr)
	want := "matchblox: session names follow the agents: segments.v1.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n"
	if !strings.Contains(stderr.String(), want) {
		t.Fatalf("stderr %q lacks %q", stderr.String(), want)
	}
	if s.Segments != nil {
		t.Fatal("seats are on with a broken file")
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Fatalf("file = %q, want it untouched", b)
	}
}

// TestBrokenHoldsAndRecoveryStayAndSayWhy: a holds or recovery file that
// does not parse stays where it is; the service runs without parking or
// the record, and says so with the file's words.
func TestBrokenHoldsAndRecoveryStayAndSayWhy(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"holds.v2.json", "recover.v2.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{nope"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &service.Service{}
	var stderr bytes.Buffer
	openStores(s, dir, &stderr)
	for _, want := range []string{
		"matchblox: parking is off: holds.v2.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n",
		"matchblox: the recovery record is off: recover.v2.json does not parse. Move it away, and matchblox starts it empty. Then restart the service.\n",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q lacks %q", stderr.String(), want)
		}
	}
	if s.Holds != nil || s.Recovery != nil {
		t.Fatal("parking or the recovery record is on with a broken file")
	}
	if bad, _ := filepath.Glob(filepath.Join(dir, "*.bad-*")); len(bad) != 0 {
		t.Fatalf("files moved aside: %v", bad)
	}
}

// A laptop key's stream is not a phone's, whatever its hello says: a hello
// that claims a paired phone opens no pane.
func TestALaptopStreamClaimingAPhoneOpensNoPane(t *testing.T) {
	path := isolate(t)
	serveInProcess(t, path)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go serveStdio(path, inR, outW, false, "") //nolint:errcheck // ends with the test
	c := transport.Stdio(outR, inW)
	defer c.Close()
	if err := c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientPhone, Device: "0123456789ab"}); err != nil {
		t.Fatal(err)
	}
	if env, err := c.Recv(); err != nil || env.Kind != proto.KindHello {
		t.Fatalf("hello: %+v, %v", env, err)
	}
	if err := c.Send(proto.KindOpen, "o1", proto.PaneOpen{ID: "abcdef012345", Cols: 40, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	for {
		env, err := c.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind != proto.KindOpened {
			continue
		}
		var o proto.PaneOpened
		if err := json.Unmarshal(env.Body, &o); err != nil || env.ID != "o1" || o.Code != proto.CodeRefused || o.Stream != "" {
			t.Fatalf("open from a laptop key = %s %+v, %v; want refused", env.ID, o, err)
		}
		return
	}
}

// matchblox status says which reviews wait and why: it asks the service for
// them, which sends them only to a client that reads them.
func TestStatusListsTheReviews(t *testing.T) {
	path := isolate(t)
	l, err := transport.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	card := review.Summary{Session: "api-fix", Pane: "%4", Repo: "acme/app", Branch: "feature", Head: "3f9a2c1",
		Commits: 2, Files: 1, Why: []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}}, State: "waits"}
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			c := transport.NewConn(nc)
			env, err := c.Recv()
			var h proto.Hello
			if err != nil || json.Unmarshal(env.Body, &h) != nil {
				continue
			}
			_ = c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version})
			st := proto.State{}
			st.At = time.Now()
			if h.ReadsReview() {
				st.Reviews = []review.Summary{card}
			}
			_ = c.Send(proto.KindSnapshot, "", st)
		}
	}()
	var out bytes.Buffer
	if err := status(&out, path, config.Default(), "", false); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Reviews []review.Summary `json:"reviews"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Reviews) != 1 || !reflect.DeepEqual(doc.Reviews[0], card) {
		t.Fatalf("status JSON reviews = %+v, want %+v", doc.Reviews, card)
	}
	out.Reset()
	if err := status(&out, path, config.Default(), "", true); err != nil {
		t.Fatal(err)
	}
	if want := "review: api-fix (%4) feature 3f9a2c1 waits: ci"; !strings.Contains(out.String(), want) {
		t.Fatalf("status text has no line %q:\n%s", want, out.String())
	}
}
