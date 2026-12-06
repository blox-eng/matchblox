package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/askpass"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/hosts"
	"github.com/blox-eng/matchblox/internal/login"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/pair"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/service"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/tmuxtest"
	"github.com/blox-eng/matchblox/internal/transport"
)

// realHost is a real sshd on 127.0.0.1 whose sessions run in a fake home,
// with this test binary as matchblox. ssh on PATH reads only its config.
type realHost struct{ dir, laptop, far, bin string }

func startSSHD(t *testing.T) realHost {
	t.Helper()
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		sshd = "/usr/sbin/sshd"
	}
	if _, err := os.Stat(sshd); err != nil || testing.Short() {
		t.Skip("no sshd here")
	}
	dir, err := os.MkdirTemp("/tmp", "mbs") // short, not macOS $TMPDIR: the far socket path must fit sun_path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	h := realHost{dir: dir, laptop: filepath.Join(dir, "laptop"), far: filepath.Join(dir, "far"), bin: filepath.Join(dir, "bin")}
	for _, d := range []string{h.laptop, filepath.Join(h.far, ".ssh"), filepath.Join(h.far, ".local", "bin"), h.bin, filepath.Join(dir, "run"), filepath.Join(dir, "lrun")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keygen := func(path, comment string) {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", comment, "-f", path).CombinedOutput(); err != nil { //nolint:gosec // test
			t.Skipf("ssh-keygen: %v %s", err, out)
		}
	}
	keygen(filepath.Join(dir, "hostkey"), "host")
	keygen(filepath.Join(dir, "builder"), "builder")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(filepath.Join(dir, "builder.pub"))
	hostPub, _ := os.ReadFile(filepath.Join(dir, "hostkey.pub"))
	files := map[string]string{
		"sshd_config": fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
HostKey %[2]s/hostkey
PidFile %[2]s/sshd.pid
AuthorizedKeysFile %[2]s/far/.ssh/authorized_keys
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
PermitUserRC no
AllowUsers %[3]s
SetEnv HOME=%[2]s/far XDG_RUNTIME_DIR=%[2]s/run XDG_STATE_HOME=%[2]s/far/state XDG_CONFIG_HOME=%[2]s/far/config TMUX_TMPDIR=%[2]s/run
`, port, dir, u.Username),
		"ssh_config":               fmt.Sprintf("Host ws-1\n  HostName 127.0.0.1\n  Port %d\n  User %s\n  IdentityFile %s/builder\n  UserKnownHostsFile %s/known_hosts\n", port, u.Username, dir, dir),
		"known_hosts":              fmt.Sprintf("[127.0.0.1]:%d %s\n", port, strings.Join(strings.Fields(string(hostPub))[:2], " ")),
		"far/.ssh/authorized_keys": string(pub),
		"bin/ssh":                  "#!/bin/sh\nexec " + mustLook(t, "ssh") + " -F " + dir + "/ssh_config \"$@\"\n",
		// The far side has the test binary as matchblox, under the wrapper's
		// own name (the gate line names the binary by its argv[0]), and a
		// curl whose install does nothing: no network in a test. Both sit in
		// ~/.local/bin, which ssh's own PATH does not have.
		"far/.local/bin/curl":      "#!/bin/sh\necho true\n",
		"far/.local/bin/matchblox": "#!/bin/bash\nIFS=$'\\x1f'; MATCHBLOX_TEST_ARGS=\"$*\" exec -a \"$0\" " + os.Args[0] + "\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil { //nolint:gosec // test files
			t.Fatal(err)
		}
	}
	if out, err := exec.Command(sshd, "-f", filepath.Join(dir, "sshd_config"), "-E", filepath.Join(dir, "sshd.log")).CombinedOutput(); err != nil { //nolint:gosec // test
		t.Skipf("sshd does not start here: %v %s", err, out)
	}
	t.Cleanup(func() {
		// The service the far side started outlives its stream; stop it.
		if pid := transport.Owner(filepath.Join(dir, "run", "matchblox", "matchblox.sock")); pid > 0 {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
		if b, err := os.ReadFile(filepath.Join(dir, "sshd.pid")); err == nil {
			var pid int
			if _, err := fmt.Sscan(string(b), &pid); err == nil && pid > 0 {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
		}
	})
	t.Setenv("PATH", h.bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(dir, "lrun"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(h.laptop, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h.laptop, "config"))
	time.Sleep(200 * time.Millisecond)
	return h
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("no %s here", name)
	}
	return p
}

// TestConnectAndGateOnARealSSHD connects a host with a real sshd, then
// tries what a stolen matchblox key would try.
func TestConnectAndGateOnARealSSHD(t *testing.T) {
	h := startSSHD(t)
	run := func(argv []string) error {
		c := exec.Command(argv[0], argv[1:]...) //nolint:gosec // test
		out, err := c.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}
	var out bytes.Buffer
	list := filepath.Join(h.laptop, "hosts")
	if err := connectHost(connectEnv{Home: h.laptop, Hosts: list, Run: run, Out: &out, Verify: verifyHost}, "ws-1"); err != nil {
		t.Fatalf("connect: %v\n%s", err, out.String())
	}
	if got := hosts.Read(list); len(got) != 1 || got[0] != "ws-1" {
		t.Fatalf("hosts %q", got)
	}
	key := remote.KeyPath(h.laptop)
	tg := remote.Target{Host: "ws-1", Key: key}
	for _, cmd := range []string{"", "id", "sh -c 'id'", "tmux attach-session", "tmux new-window -c / ';' attach-session",
		"claude", "matchblox serve --stdio; id"} {
		argv := tg.Argv()
		argv[len(argv)-1] = cmd
		c := exec.Command(argv[0], argv[1:]...) //nolint:gosec // test
		c.Stdin = strings.NewReader("")
		b, err := c.CombinedOutput()
		var ee *exec.ExitError
		if !strings.Contains(string(b), "refused") || !errors.As(err, &ee) || ee.ExitCode() != 126 {
			t.Errorf("%q with the matchblox key: %v\n%s", cmd, err, b)
		}
	}
}

// TestPairOnARealSSHD pairs a phone key through a one-time key, then checks
// what the phone key, a laptop key and an expired one-time key can do.
func TestPairOnARealSSHD(t *testing.T) {
	h := startSSHD(t)
	exe := filepath.Join(h.far, ".local", "bin", "matchblox")
	keygen := func(name, typ string) (priv, pub string) {
		priv = filepath.Join(h.dir, "key-"+name)
		args := []string{"-q", "-t", typ, "-N", "", "-C", name, "-f", priv}
		if typ == "ecdsa" {
			args = append(args, "-b", "256")
		}
		if out, err := exec.Command("ssh-keygen", args...).CombinedOutput(); err != nil { //nolint:gosec // test
			t.Fatalf("ssh-keygen %s: %v %s", name, err, out)
		}
		b, err := os.ReadFile(priv + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		return priv, strings.Join(strings.Fields(string(b))[:2], " ")
	}
	pairKey := func(name string, until time.Time) (priv string) {
		priv, pub := keygen(name, "ed25519")
		blob, err := base64.StdEncoding.DecodeString(strings.Fields(pub)[1])
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(blob)
		if err := setup.AddPairKey(h.far, exe, pub, hex.EncodeToString(sum[:])[:12], until); err != nil {
			t.Fatal(err)
		}
		return priv
	}
	ssh := func(key string, stdin string, cmd ...string) *exec.Cmd {
		args := append([]string{"-T", "-i", key, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes",
			"-o", "ControlMaster=no", "-o", "ControlPath=none", "--", "ws-1"}, cmd...)
		c := exec.Command("ssh", args...) //nolint:gosec // test
		c.Stdin = strings.NewReader(stdin)
		return c
	}
	exitCode := func(err error) int {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		return -1
	}

	phoneKey, phonePub := keygen("phone", "ecdsa")
	req, err := json.Marshal(pair.Request{Name: "iPhone", Key: phonePub})
	if err != nil {
		t.Fatal(err)
	}
	request := string(req) + "\n"

	oneTime := pairKey("onetime", time.Now().Add(5*time.Minute))
	out, err := ssh(oneTime, request, "ignored").Output()
	if err != nil || !strings.Contains(string(out), `"ok":true`) {
		t.Fatalf("pairing with the one-time key: %v\n%s", err, out)
	}

	out, err = ssh(oneTime, request, "ignored").CombinedOutput()
	if err == nil || strings.Contains(string(out), `"ok":true`) {
		t.Fatalf("the one-time key worked twice: %v\n%s", err, out)
	}

	out, err = ssh(phoneKey, "", "id").CombinedOutput()
	if exitCode(err) != 126 || !strings.Contains(string(out), "refused") {
		t.Errorf("phone key running id: %v\n%s", err, out)
	}

	svc := ssh(phoneKey, "", remote.ServeCommand)
	svc.Stdin = nil
	in, err := svc.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	outp, err := svc.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	c := transport.Stdio(outp, in)
	if got := hello(t, c); got.Version != proto.Version {
		t.Errorf("hello over the phone key %+v", got)
	}
	c.Close()
	_ = svc.Wait()

	laptopKey, laptopPub := keygen("laptop", "ed25519")
	if _, err := setup.Authorize(h.far, exe, laptopPub); err != nil {
		t.Fatal(err)
	}
	out, err = ssh(laptopKey, "", remote.ConsoleCommand).CombinedOutput()
	if exitCode(err) != 126 || !strings.Contains(string(out), "refused") {
		t.Errorf("laptop key asking for the console: %v\n%s", err, out)
	}

	t.Run("expired", func(t *testing.T) {
		if v, _ := exec.Command("ssh", "-V").CombinedOutput(); !sshHasExpiryTime(string(v)) {
			t.Skipf("OpenSSH older than 7.7 does not read expiry-time without Z in the system zone, and rejects the line: %s", v)
		}
		// OpenSSH 9.6 reads the time as standard time even while DST is on, so
		// a key can live an hour longer than written; two hours is expired
		// either way. matchblox pair removes the line itself when its time is up.
		expired := pairKey("expired", time.Now().Add(-2*time.Hour))
		out, err := ssh(expired, request, "ignored").CombinedOutput()
		if err == nil || strings.Contains(string(out), `"ok"`) {
			t.Errorf("an expired one-time key worked: %v\n%s", err, out)
		}
	})
}

// sshHasExpiryTime is whether this OpenSSH reads expiry-time="YYYYMMDDHHMM" in
// the system zone: from 7.7 (the Z suffix needs 9.1). Older sshd refuses the
// whole line as a bad option.
func sshHasExpiryTime(version string) bool {
	var major, minor int
	i := strings.Index(version, "OpenSSH_")
	if i < 0 {
		return false
	}
	if _, err := fmt.Sscanf(version[i:], "OpenSSH_%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 7 || (major == 7 && minor >= 7)
}

// TestMasterReusedOnRealSSHD logs in with a key locked by a passphrase. The
// passphrase goes through `matchblox askpass` (this test binary, through
// run) to the server, once; a second ssh reuses the master and asks
// nothing (design §3.4, §3.1).
func TestMasterReusedOnRealSSHD(t *testing.T) {
	h := startSSHD(t)
	locked := filepath.Join(h.dir, "locked")
	for _, ext := range []string{"", ".pub"} {
		b, err := os.ReadFile(filepath.Join(h.dir, "builder"+ext))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(locked+ext, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("ssh-keygen", "-q", "-p", "-P", "", "-N", "p4ss", "-f", locked).CombinedOutput(); err != nil { //nolint:gosec // test
		t.Fatalf("ssh-keygen -p: %v %s", err, out)
	}
	master, err := remote.EnsureMasterDir(filepath.Join(h.dir, "m"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := askpass.Listen(filepath.Dir(master))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.Program = filepath.Join(h.bin, "askpass")
	helper := "#!/bin/sh\nMATCHBLOX_TEST_ARGS=\"$1\" exec " + os.Args[0] + "\n"
	if err := os.WriteFile(srv.Program, []byte(helper), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	opts := append([]string{"-i", locked, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none"}, remote.MasterOpts(master)...)
	t.Cleanup(func() { _ = exec.Command("ssh", append(opts, "-O", "exit", "--", "ws-1")...).Run() }) //nolint:gosec // test
	// ssh starts the master in the background; it keeps a pipe open, so
	// its output goes to a file.
	ssh := func() (<-chan error, *os.File) {
		f, err := os.CreateTemp(h.dir, "out")
		if err != nil {
			t.Fatal(err)
		}
		c := exec.Command("ssh", append(opts, "--", "ws-1", "true")...) //nolint:gosec // test
		c.Env = append(os.Environ(), srv.Env("ws-1")...)
		c.Stdin, c.Stdout, c.Stderr = strings.NewReader(""), f, f
		done := make(chan error, 1)
		go func() { done <- c.Run() }()
		return done, f
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	first, out := ssh()
	p, answer, err := srv.Next(ctx)
	if err != nil {
		b, _ := os.ReadFile(out.Name())
		t.Fatalf("no prompt: %v\n%s", err, b)
	}
	if p.Host != "ws-1" || !strings.Contains(p.Text, "Enter passphrase for key") || p.Confirm {
		t.Fatalf("prompt %+v", p)
	}
	answer("p4ss", true)
	if err := <-first; err != nil {
		b, _ := os.ReadFile(out.Name())
		t.Fatalf("first ssh: %v\n%s", err, b)
	}

	asked := make(chan askpass.Prompt, 1)
	watch, stop := context.WithCancel(ctx)
	go func() {
		if p, answer, err := srv.Next(watch); err == nil {
			asked <- p
			answer("", false)
		}
	}()
	second, out := ssh()
	err = <-second
	stop()
	select {
	case p := <-asked:
		t.Fatalf("the second ssh asks %+v", p)
	default:
	}
	if err != nil {
		b, _ := os.ReadFile(out.Name())
		t.Fatalf("second ssh: %v\n%s", err, b)
	}
}

// TestHostKeyPromptOnRealSSHD: ssh's whole host-key message, with and
// without randomart, reaches the console as a yes/no prompt with its
// fingerprint, and a "no" stops the login.
func TestHostKeyPromptOnRealSSHD(t *testing.T) {
	h := startSSHD(t)
	srv, err := askpass.Listen(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.Program = filepath.Join(h.bin, "askpass")
	helper := "#!/bin/sh\nMATCHBLOX_TEST_ARGS=\"$1\" exec " + os.Args[0] + "\n"
	if err := os.WriteFile(srv.Program, []byte(helper), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	for _, visual := range []string{"no", "yes"} {
		known := filepath.Join(h.dir, "known-"+visual)
		c := exec.Command("ssh", "-o", "UserKnownHostsFile="+known, "-o", "StrictHostKeyChecking=ask", "-o", "VisualHostKey="+visual, //nolint:gosec // test
			"-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "IdentityAgent=none", "--", "ws-1", "true")
		c.Env = append(os.Environ(), srv.Env("ws-1")...)
		c.Stdin = strings.NewReader("")
		done := make(chan error, 1)
		go func() { done <- c.Run() }()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		p, answer, err := srv.Next(ctx)
		cancel()
		if err != nil {
			t.Fatalf("VisualHostKey=%s: no prompt: %v", visual, err)
		}
		answer("no", true)
		if !p.Confirm || !regexp.MustCompile(`(?m)^ED25519 key fingerprint is:? SHA256:[A-Za-z0-9+/]{43}\.?$`).MatchString(p.Text) ||
			!strings.HasSuffix(p.Text, "(yes/no/[fingerprint])? ") {
			t.Errorf("VisualHostKey=%s: prompt %+v", visual, p)
		}
		if visual == "yes" && !strings.Contains(p.Text, "+--[ED25519 256]--+") {
			t.Errorf("no randomart in %q", p.Text)
		}
		if err := <-done; err == nil {
			t.Errorf("VisualHostKey=%s: a no must stop the login", visual)
		}
	}
}

// TestInstallOnRealSSHD puts a key on a host through the builder's master,
// twice, into a home with no ~/.ssh: the key is there once, ~/.ssh is 0700
// and authorized_keys 0600, and the key logs in alone (design §3.3).
func TestInstallOnRealSSHD(t *testing.T) {
	h := startSSHD(t)
	master, err := remote.EnsureMasterDir(filepath.Join(h.dir, "m"))
	if err != nil {
		t.Fatal(err)
	}
	opts := remote.MasterOpts(master)
	t.Cleanup(func() { _ = exec.Command("ssh", append(opts, "-O", "exit", "--", "ws-1")...).Run() }) //nolint:gosec // test
	// ssh leaves the master in the background with its stderr: the output
	// goes to a file, so the run does not wait for the master.
	run := func(argv []string) {
		t.Helper()
		f, err := os.CreateTemp(h.dir, "out")
		if err != nil {
			t.Fatal(err)
		}
		c := exec.Command(argv[0], argv[1:]...) //nolint:gosec // test
		c.Stdin, c.Stdout, c.Stderr = strings.NewReader(""), f, f
		if err := c.Run(); err != nil {
			b, _ := os.ReadFile(f.Name())
			t.Fatalf("%q: %v\n%s", argv, err, b)
		}
	}
	run(append(append([]string{"ssh", "-o", "BatchMode=yes"}, opts...), "--", "ws-1", "true"))
	// The master is the builder's login now; the host's ~/.ssh goes, so the
	// install makes it.
	if err := os.RemoveAll(filepath.Join(h.far, ".ssh")); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(h.dir, "newkey")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "matchblox-login", "-f", key).CombinedOutput(); err != nil { //nolint:gosec // test
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(pub))
	argv, err := login.InstallArgv("ws-1", line, opts)
	if err != nil {
		t.Fatal(err)
	}
	run(argv)
	run(argv)
	b, err := os.ReadFile(filepath.Join(h.far, ".ssh", "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != line+"\n" {
		t.Fatalf("authorized_keys %q", b)
	}
	for path, want := range map[string]os.FileMode{filepath.Join(h.far, ".ssh"): 0o700, filepath.Join(h.far, ".ssh", "authorized_keys"): 0o600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %o", path, fi.Mode(), err, want)
		}
	}
	alone := func(k string) []string {
		return []string{"ssh", "-i", k, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes",
			"-o", "ControlMaster=no", "-o", "ControlPath=none", "--", "ws-1", "true"}
	}
	run(alone(key))

	// A file whose last line has no newline: that line and the key both
	// stay whole, and both log in.
	builder, err := os.ReadFile(filepath.Join(h.dir, "builder.pub"))
	if err != nil {
		t.Fatal(err)
	}
	old := strings.TrimSpace(string(builder))
	if err := os.WriteFile(filepath.Join(h.far, ".ssh", "authorized_keys"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run(argv)
	if b, _ := os.ReadFile(filepath.Join(h.far, ".ssh", "authorized_keys")); string(b) != old+"\n"+line+"\n" {
		t.Fatalf("authorized_keys after a file without its last newline: %q", b)
	}
	run(alone(key))
	run(alone(filepath.Join(h.dir, "builder")))
}

// paneHost is a real sshd whose far `serve --stdio` reaches a service in
// this test process, which lists one claude session in a pane of the
// test's own tmux server. HOME, every XDG dir and TMUX_TMPDIR point into
// the test's directories, so neither the service nor tmux reaches a real one.
type paneHost struct {
	realHost
	exe, tmuxServer, pane, id string
}

func startPaneHost(t *testing.T) paneHost {
	t.Helper()
	h := startSSHD(t)
	for k, v := range map[string]string{"HOME": h.laptop, "XDG_DATA_HOME": filepath.Join(h.laptop, "data"),
		"XDG_CACHE_HOME": filepath.Join(h.laptop, "cache"), "TMUX_TMPDIR": filepath.Join(h.dir, "ltmux")} {
		if err := os.MkdirAll(v, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(k, v)
	}
	// ssh from here runs as sshd runs the gate: outside tmux.
	for _, k := range []string{"TMUX", "TMUX_PANE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	server := tmuxtest.Server(t)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", server, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
		if err != nil {
			t.Fatalf("tmux %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "api", "-x", "80", "-y", "24", `printf 'MARKER-api\n'; PS1='$ ' exec sh`)
	pane := tmux("display-message", "-p", "-t", "api", "#{pane_id}")
	var pid int
	if _, err := fmt.Sscan(tmux("display-message", "-p", "-t", "api", "#{pane_pid}"), &pid); err != nil {
		t.Fatal(err)
	}
	x := sample.Session{Agent: "claude", Name: "api", Pane: mux.OnServer(pane, server), PID: pid, Target: "api:0.0"}

	s := service.New(config.Default(), nil, nil)
	s.SampleWith(func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{x}} })
	sock := filepath.Join(h.dir, "run", "matchblox", "matchblox.sock")
	l, err := transport.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go s.Serve(ctx, l) //nolint:errcheck // ends with the test
	t.Cleanup(func() {
		cancel()
		l.Close()
		// startSSHD's cleanup stops the socket's owner: here, this process.
		os.Remove(sock + ".lock")
	})
	for deadline := time.Now().Add(5 * time.Second); len(s.State().Sessions) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the service never sampled the pane")
		}
	}
	return paneHost{realHost: h, exe: filepath.Join(h.far, ".local", "bin", "matchblox"), tmuxServer: server, pane: pane, id: sample.PhoneID(x)}
}

func (h paneHost) tmux(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("tmux", append([]string{"-L", h.tmuxServer, "-f", os.DevNull}, args...)...).CombinedOutput() //nolint:gosec // test argv
	if err != nil {
		t.Fatalf("tmux %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (h paneHost) controlClients(t *testing.T) int {
	return strings.Count(h.tmux(t, "list-clients", "-F", "#{client_control_mode}"), "1")
}

// key makes a key pair and puts its line, with options, in the far
// authorized_keys; it gives the private key's path.
func (h paneHost) key(t *testing.T, name, typ, options string) string {
	t.Helper()
	priv := filepath.Join(h.dir, "key-"+name)
	if out, err := exec.Command("ssh-keygen", "-q", "-t", typ, "-N", "", "-C", name, "-f", priv).CombinedOutput(); err != nil { //nolint:gosec // test
		t.Fatalf("ssh-keygen %s: %v %s", name, err, out)
	}
	pub, err := os.ReadFile(priv + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(h.far, ".ssh", "authorized_keys"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s %s", options, pub); err != nil {
		t.Fatal(err)
	}
	return priv
}

// serveOver dials `matchblox serve --stdio` with key, as Pocket does, and
// gives the stream and every envelope read from it.
func (h paneHost) serveOver(t *testing.T, key string) (transport.Conn, <-chan proto.Envelope) {
	t.Helper()
	c := exec.Command("ssh", "-T", "-i", key, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes", //nolint:gosec // test
		"-o", "ControlMaster=no", "-o", "ControlPath=none", "--", "ws-1", remote.ServeCommand)
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	c.Stderr = &stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	conn := transport.Stdio(out, in)
	envs := make(chan proto.Envelope, 256)
	go func() {
		defer close(envs)
		for {
			env, err := conn.Recv()
			if err != nil {
				return
			}
			envs <- env
		}
	}()
	t.Cleanup(func() {
		conn.Close()
		if err := c.Wait(); err != nil && t.Failed() {
			t.Logf("ssh: %v\n%s", err, stderr.String())
		}
	})
	return conn, envs
}

// envelopeOf skips every envelope until one of kind with envelope id envID.
func envelopeOf(t *testing.T, envs <-chan proto.Envelope, kind proto.Kind, envID string) proto.Envelope {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-envs:
			if !ok {
				t.Fatalf("the stream ended before %s %q", kind, envID)
			}
			if env.Kind == kind && env.ID == envID {
				return env
			}
		case <-deadline:
			t.Fatalf("no %s %q within 5 s", kind, envID)
		}
	}
}

// phoneOpen says a phone's hello, checks the service's, and opens id as
// envelope o1; it gives the reply and how long it took. With listed, it
// first reads the snapshot that lists id: the service opens only what it
// listed to the phone.
func phoneOpen(t *testing.T, conn transport.Conn, envs <-chan proto.Envelope, id string, listed bool) (proto.PaneOpened, int, time.Duration) {
	t.Helper()
	if err := conn.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Client: proto.ClientPhone, Device: "ffffffffffff"}); err != nil {
		t.Fatal(err)
	}
	var h proto.Hello
	if err := json.Unmarshal(envelopeOf(t, envs, proto.KindHello, "").Body, &h); err != nil || !h.Panes {
		t.Fatalf("the service's hello %+v, %v: want panes", h, err)
	}
	if listed {
		envelopeOf(t, envs, proto.KindSnapshot, "")
	}
	at := time.Now()
	if err := conn.Send(proto.KindOpen, "o1", proto.PaneOpen{ID: id, Cols: 60, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	env := envelopeOf(t, envs, proto.KindOpened, "o1")
	took := time.Since(at)
	var got proto.PaneOpened
	if err := json.Unmarshal(env.Body, &got); err != nil {
		t.Fatal(err)
	}
	return got, len(env.Body), took
}

// TestALaptopKeyCannotOpenAPane: a laptop's key line streams the service
// but names no device, so an open claiming a phone is refused and starts
// no control client.
func TestALaptopKeyCannotOpenAPane(t *testing.T) {
	h := startPaneHost(t)
	laptop := h.key(t, "laptop", "ed25519", `restrict,command="'`+h.exe+`' gate"`)
	conn, envs := h.serveOver(t, laptop)
	got, _, _ := phoneOpen(t, conn, envs, h.id, false)
	if got.Code != proto.CodeRefused || got.Snapshot != nil || got.Stream != "" {
		t.Fatalf("a laptop key's open: %+v", got)
	}
	if n := h.controlClients(t); n != 0 {
		t.Fatalf("%d control clients on the pane's server", n)
	}
}

// TestAPhoneKeyOpensAPaneOnARealSSHD: a phone's key line opens the listed
// pane through sshd and the gate; the reply to the open is the snapshot,
// and keys typed on the stream reach the pane.
func TestAPhoneKeyOpensAPaneOnARealSSHD(t *testing.T) {
	h := startPaneHost(t)
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s within 5 s", what)
			}
		}
	}
	until("marker on the pane", func() bool { return strings.Contains(h.tmux(t, "capture-pane", "-p", "-t", h.pane), "MARKER-api") })
	phone := h.key(t, "phone", "ecdsa", `restrict,pty,command="'`+h.exe+`' gate phone 0123456789ab"`)
	conn, envs := h.serveOver(t, phone)

	got, size, took := phoneOpen(t, conn, envs, h.id, true)
	if got.Code != "" || got.Err != "" || got.Snapshot == nil || got.Stream == "" {
		t.Fatalf("opened %+v", got)
	}
	t.Logf("open to opened: %d ms, %d bytes", took.Milliseconds(), size)
	if !strings.Contains(got.Snapshot.Text, "MARKER-api") {
		t.Errorf("the snapshot lacks the pane's marker: %q", got.Snapshot.Text)
	}
	if took > time.Second || size > 64<<10 {
		t.Errorf("open to opened took %v and %d bytes; want at most 1 s and 64 KiB for an 80x24 pane", took, size)
	}

	if err := conn.Send(proto.KindInput, "i1", proto.PaneInput{Stream: got.Stream, Data: []byte("echo hi\r")}); err != nil {
		t.Fatal(err)
	}
	until("hi in the pane", func() bool {
		for _, line := range strings.Split(h.tmux(t, "capture-pane", "-p", "-t", h.pane), "\n") {
			if strings.TrimSpace(line) == "hi" {
				return true
			}
		}
		return false
	})

	// The stream gives the pane back, so no control client outlives the test.
	if err := conn.Send(proto.KindClose, "c1", proto.PaneClose{Stream: got.Stream}); err != nil {
		t.Fatal(err)
	}
	until("control client gone", func() bool { return h.controlClients(t) == 0 })
}
