package demo

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/service"
	"github.com/blox-eng/matchblox/internal/transport"
)

// TestANewSessionWritesNothingOutsideTheCopy starts a session as the console's
// N does, with the person's home and state in an empty folder, and only a fake
// agent on PATH, so that no real command can run.
func TestANewSessionWritesNothingOutsideTheCopy(t *testing.T) {
	outside := t.TempDir()
	for _, env := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(env, filepath.Join(outside, strings.ToLower(env)))
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable, for LookPath
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", t.TempDir())

	root, _ := startASession(t)

	panes, err := os.ReadFile(filepath.Join(root, "tmux-panes.txt"))
	if err != nil || !strings.Contains(string(panes), "\tclaude\t/work/flint-auth") {
		t.Errorf("the new session is not in the copy's tmux panes (%v):\n%s", err, panes)
	}

	_ = filepath.WalkDir(outside, func(p string, _ fs.DirEntry, err error) error {
		if err == nil && p != outside {
			t.Errorf("the demo wrote outside its copy: %s", p)
		}
		return nil
	})
}

// TestADemoMatchIsHeld: a session the demo starts has its push held, as on a
// real machine, so no row says "push not held".
func TestADemoMatchIsHeld(t *testing.T) {
	for _, env := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(env, t.TempDir())
	}
	t.Setenv("TMPDIR", t.TempDir())
	_, svc := startASession(t)
	if unheld := svc.State().Unheld; len(unheld) != 0 {
		t.Fatalf("a demo match says push not held: %v", unheld)
	}
}

// TestAServiceOfTheDemoClonesNothing: the console never asks, and a service
// with no clone_root refuses both a clone's plan and its start.
func TestAServiceOfTheDemoClonesNothing(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	root, err := copyTree("../../testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	_, svc, err := newService(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if svc.CloneRoot != "" {
		t.Fatalf("the demo's service clones into %s", svc.CloneRoot)
	}
}

// TestDemoServiceRunsNoTmuxOnPaste: a paste from the console reaches the
// world's refusal, never this machine's tmux server: the text goes to
// tmux on stdin, and the demo refuses that seam as it refuses TmuxOut.
func TestDemoServiceRunsNoTmuxOnPaste(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	root, err := copyTree("../../testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	_, svc, err := newService(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if svc.TmuxIn == nil {
		t.Fatal("the demo leaves TmuxIn to exec")
	}
	if err := svc.TmuxIn([]string{"tmux", "load-buffer", "-"}, "x"); err == nil || err.Error() != Refusal {
		t.Fatalf("TmuxIn: %v, want the refusal line", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go svc.Run(ctx)
	a, b := net.Pipe()
	go func() { _ = svc.Handle(ctx, transport.NewConn(b)) }()
	c := transport.NewConn(a)
	defer func() { _ = c.Close() }()
	sent := make(chan error, 1)
	go func() {
		sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientConsole})
	}()
	if _, err := c.Recv(); err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(svc.State().Sessions) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the demo never sampled")
		}
	}
	pane := ""
	for _, x := range svc.State().Sessions {
		if x.Ask == nil && !x.Permits && x.Agent == "claude" {
			pane = x.Pane
			break
		}
	}
	go func() {
		sent <- c.Send(proto.KindAct, "1", proto.Act{RecID: proto.PastePrefix + pane, Confirm: "y", Text: "one\ntwo"})
	}()
	for {
		env, err := c.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind != proto.KindResult || env.ID != "1" {
			continue
		}
		var r proto.Result
		if err := json.Unmarshal(env.Body, &r); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Err, Refusal) || len(r.Ran) != 0 {
			t.Fatalf("paste to %s: %+v, want the refusal line", pane, r)
		}
		break
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
}

// startASession starts a session in a copy of the fixture machine, as the
// console's N does, and returns the copy and its service.
func startASession(t *testing.T) (string, *service.Service) {
	t.Helper()
	root, err := copyTree("../../testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, b := net.Pipe()
	_, svc, err := newService(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = svc.Handle(ctx, transport.NewConn(b)) }()
	c := transport.NewConn(a)
	defer func() { _ = c.Close() }()

	// net.Pipe has no buffer: read the service's hello while sending ours.
	sent := make(chan error, 1)
	go func() { sent <- c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version}) }()
	if _, err := c.Recv(); err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(proto.NewSession{Where: "/work/flint-auth", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		sent <- c.Send(proto.KindAct, "1", proto.Act{RecID: "new:session", Confirm: "y", Text: string(text)})
	}()
	for {
		env, err := c.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if env.Kind != proto.KindResult || env.ID != "1" {
			continue
		}
		var r proto.Result
		if err := json.Unmarshal(env.Body, &r); err != nil {
			t.Fatal(err)
		}
		if r.Err != "" {
			t.Errorf("the session did not start, so this proves little: %+v", r)
		}
		break
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	return root, svc
}

// The demo is no machine of the person's: its hello names none of this
// machine's SSH host keys.
func TestTheDemoHelloNamesNoHostKeys(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	root, err := copyTree("../../testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	_, svc, err := newService(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	go func() { _ = svc.Handle(t.Context(), transport.NewConn(b)) }()
	c := transport.NewConn(a)
	defer func() { _ = c.Close() }()
	env, err := c.Recv()
	if err != nil {
		t.Fatal(err)
	}
	var h proto.Hello
	if err := json.Unmarshal(env.Body, &h); err != nil {
		t.Fatal(err)
	}
	if len(h.HostKeys) != 0 || h.Host8 != "" {
		t.Fatalf("the demo's hello names host keys %q, host8 %q", h.HostKeys, h.Host8)
	}
}
