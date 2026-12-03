// Package remote reaches the service of another host over SSH: the console
// there speaks the same wire as a local one, on the stdin and stdout of
// `matchblox serve --stdio`. It uses its own key, which the host lets start
// only `matchblox gate` (design/0005-remote-mode.md §3).
package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/blox-eng/matchblox/internal/keycmd"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/transport"
)

// Why a host cannot be reached; each one has its own fix.
var (
	ErrNotConnected   = errors.New("not connected")
	ErrNotInstalled   = errors.New("matchblox is not installed there")
	ErrHostKeyUnknown = errors.New("the host key is not known")
	ErrHostKeyChanged = errors.New("the host key changed")
)

// ServeCommand is what the console asks the host's gate to run.
const ServeCommand = "matchblox serve --stdio"

// ConsoleCommand is what a phone asks the host's gate to run.
const ConsoleCommand = "matchblox console"

// PushRegisterCommand is what a phone asks the host's gate to run to be
// pushed to: one request line in, one reply line out.
const PushRegisterCommand = "matchblox push register"

// PushAnswerCommand is what a phone asks the host's gate to run to answer a
// menu from a notification: one request line in, one reply line out.
const PushAnswerCommand = "matchblox push answer"

// install is the one install command, with no data in it. MATCHBLOX_NO_START
// keeps the script from starting a console inside this one.
const install = "curl -fsSL https://matchblox.sh | MATCHBLOX_NO_START=1 sh"

// KeyName is the matchblox key in ~/.ssh.
const KeyName = "matchblox_ed25519"

// KeyPath is the matchblox key of a home directory.
func KeyPath(home string) string { return filepath.Join(home, ".ssh", KeyName) }

var hostRE = regexp.MustCompile(`^[A-Za-z0-9_.@:%\[\]-]+$`)

// ValidHost is a name ssh reads as a host and never as an option.
func ValidHost(h string) bool { return hostRE.MatchString(h) && !strings.HasPrefix(h, "-") }

// Target is a host and the key that reaches its gate.
type Target struct{ Host, Key string }

// ssh is the locked-down ssh of the console: its own key and no other, no
// password prompt, a known host key only, nothing forwarded. ServerAlive: a
// dropped network ends the connection in 15 s instead of never.
func (t Target) ssh(tty string, cmd string) []string {
	return []string{"ssh", tty, "-i", t.Key,
		"-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes",
		"-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3",
		// Never share a connection with the builder's own ssh: a master
		// opened with their key would bypass the gate, and one opened with
		// this key would refuse their shell.
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		"--", t.Host, cmd}
}

// Argv joins this console to the host's service.
func (t Target) Argv() []string { return t.ssh("-T", ServeCommand) }

// HostPath is where a host keeps tmux, claude and matchblox when ssh's
// own PATH does not have them (a non-login shell; Homebrew on macOS).
const HostPath = "$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"

// onHost is the shell line that runs argv on the host as argv: one
// /bin/sh, which every login shell can start (fish and csh too), with
// HostPath in front.
func onHost(argv ...string) string {
	return Quote(append([]string{"/bin/sh", "-c", `PATH="` + HostPath + `:$PATH"; export PATH; exec "$@"`, "sh"}, argv...))
}

// TermArgv runs a command on the host in this terminal with the builder's
// own ssh login: a door's command is interactive, and the matchblox key
// never gets a terminal there. A jump has JumpSSH.
func TermArgv(host string, argv []string) []string {
	return append(termSSH(nil), host, onHost(argv...))
}

// termSSH is the builder's own ssh with a terminal and no forwarding, up to
// the host. master is the options of a shared connection, or nil.
func termSSH(master []string) []string {
	return append(append(append([]string{"ssh", "-t"}, master...), NoForward()...), "--")
}

// NavAllowed is what a tmux move may be: the console runs it on one key and
// the gate runs it for the matchblox key, so neither runs anything but the
// moves advice builds, in exactly that shape. tmux runs a trailing argument
// of new-window as a shell command, splits commands on ";", and
// format-expands a start directory (#() runs a shell command). So: four
// arguments, a pane id as the target, and an absolute directory without "#"
// or ";".
func NavAllowed(argv []string) bool {
	if len(argv) != 4 || argv[0] != "tmux" {
		return false
	}
	target := argv[3]
	switch argv[1] {
	case "switch-client", "select-window", "select-pane", "attach-session":
		return argv[2] == "-t" && PaneID(target)
	case "new-window":
		return argv[2] == "-c" && filepath.IsAbs(target) && !strings.ContainsAny(target, "#;")
	}
	return false
}

// StokerPopup opens the host stoker's own tmux session (on the server
// server, tmux -L) in a popup over the console: the builder answers the
// stoker's prompts there, and detaching (prefix d) closes it.
func StokerPopup(server string) []string { return StokerPopupOf(server, "stoker") }

// StokerPopupOf is StokerPopup on the tmux session of any stoker of the
// family: stoker, or stoker-<id> for a chain's.
func StokerPopupOf(server, session string) []string {
	return []string{"tmux", "display-popup", "-E", "-w", "90%", "-h", "90%", "tmux -L " + server + " attach -t " + session}
}

var (
	serverRE  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	stokersRE = regexp.MustCompile(`^stoker(-s[1-9][0-9]*)?$`)
)

// PopupAllowed is what the console's popup may be: exactly StokerPopupOf
// a server name a shell reads as one word and a stoker's session.
// display-popup runs its last argument through a shell.
func PopupAllowed(argv []string) bool {
	if len(argv) != 8 {
		return false
	}
	rest, ok := strings.CutPrefix(argv[7], "tmux -L ")
	server, session, ok2 := strings.Cut(rest, " attach -t ")
	return ok && ok2 && serverRE.MatchString(server) && stokersRE.MatchString(session) && slices.Equal(argv, StokerPopupOf(server, session))
}

// PaneID is a tmux pane id such as %12.
func PaneID(s string) bool {
	if len(s) < 2 || s[0] != '%' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

var pubKeyRE = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/]+={0,2}( [A-Za-z0-9@._-]+)?$`)

// ValidPubKey is one ed25519 public key line, and nothing a shell reads.
func ValidPubKey(k string) bool { return pubKeyRE.MatchString(k) }

var deviceKeyRE = regexp.MustCompile(`^ecdsa-sha2-nistp256 ([A-Za-z0-9+/]+={0,2})( [A-Za-z0-9@._-]+)?$`)

// ValidDeviceKey is one P-256 public key line of a phone (its Secure
// Enclave key), and nothing a shell reads.
func ValidDeviceKey(k string) bool {
	m := deviceKeyRE.FindStringSubmatch(k)
	if m == nil {
		return false
	}
	blob, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		return false
	}
	var fields [3][]byte
	for i := range fields {
		if len(blob) < 4 {
			return false
		}
		n := int(binary.BigEndian.Uint32(blob))
		if n > len(blob)-4 {
			return false
		}
		fields[i], blob = blob[4:4+n], blob[4+n:]
	}
	return len(blob) == 0 && string(fields[0]) == "ecdsa-sha2-nistp256" &&
		string(fields[1]) == "nistp256" && len(fields[2]) == 65 && fields[2][0] == 0x04
}

var userKeyRE = regexp.MustCompile(`^(ssh-ed25519|sk-ssh-ed25519@openssh\.com|ecdsa-sha2-nistp(256|384|521)|sk-ecdsa-sha2-nistp256@openssh\.com|ssh-rsa) ([A-Za-z0-9+/]+={0,2})( [A-Za-z0-9@._-]+)?$`)

// ValidUserKey is one public key line of the builder's own login, whose
// blob names its type, and nothing a shell reads.
func ValidUserKey(k string) bool {
	m := userKeyRE.FindStringSubmatch(k)
	if m == nil {
		return false
	}
	blob, err := base64.StdEncoding.DecodeString(m[3])
	if err != nil || len(blob) < 4 {
		return false
	}
	n := int(binary.BigEndian.Uint32(blob))
	return n <= len(blob)-4 && string(blob[4:4+n]) == m[1]
}

// Bootstrap is the command that connects a host, run with the builder's own
// ssh login: the verified install (always: an older matchblox does not know
// authorize, and would start its console instead), then authorize, which
// lets the matchblox key start the gate. The key is an argument, never part
// of the script.
func Bootstrap(pubKey string) (string, error) {
	if !ValidPubKey(pubKey) {
		return "", errors.New("not an ed25519 public key")
	}
	script := `PATH="` + HostPath + `:$PATH"; export PATH; ` + install + ` || exit 1; matchblox authorize "$1"`
	return Quote([]string{"/bin/sh", "-c", script, "sh", pubKey}), nil
}

// Classify names why ssh ended, from its exit and its stderr; nil when no
// known cause fits.
func Classify(stderr string, exit int) error {
	switch {
	case strings.Contains(stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return ErrHostKeyChanged
	case strings.Contains(stderr, "Host key verification failed"):
		return ErrHostKeyUnknown
	case strings.Contains(stderr, "Permission denied"):
		return ErrNotConnected
	case exit == 127 || strings.Contains(stderr, "matchblox: command not found") || strings.Contains(stderr, "matchblox: not found"):
		return ErrNotInstalled
	}
	return nil
}

// Quote is argv as a shell reads it: a word with a space, a quote or a
// shell character gets single quotes.
func Quote(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = a
		if a == "" || strings.ContainsAny(a, unsafe+"'\\") {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(q, " ")
}

// Line is argv as the person would type it, and can paste: the command an
// ssh argv runs on the host stays one word, in double quotes when nothing
// in it would expand there.
func Line(argv []string) string {
	n := len(argv) - 1
	if n < 1 || argv[0] != "ssh" {
		return Quote(argv)
	}
	last := argv[n]
	head := Quote(argv[:n])
	if len(argv) > 5 && argv[2] == "-i" && slices.Contains(argv, "IdentitiesOnly=yes") {
		// The console's own ssh: its key and fixed options (Target.ssh)
		// fold to "…".
		return "ssh … " + Quote([]string{argv[n-1]}) + " " + last
	}
	if w, err := Split(last); err == nil && len(w) > 4 && last == onHost(w[4:]...) {
		// A command on the host (TermArgv): the options and the /bin/sh
		// around it fold to "…".
		return "ssh … " + Quote([]string{argv[n-1]}) + " " + Quote(w[4:])
	}
	if Quote([]string{last}) != last && !strings.ContainsAny(last, "\"$`\\!") {
		last = `"` + last + `"`
	} else {
		last = Quote([]string{last})
	}
	return head + " " + last
}

// Split reads back a line that Quote wrote: plain words and single-quoted
// words, one space between them. Anything a shell would expand or join is
// an error, never a guess: the gate runs only what it can read exactly.
func Split(line string) ([]string, error) {
	var out []string
	for i := 0; i < len(line); {
		var w strings.Builder
		quoted := false
		for i < len(line) && line[i] != ' ' {
			switch c := line[i]; {
			case c == '\'':
				j := strings.IndexByte(line[i+1:], '\'')
				if j < 0 {
					return nil, errors.New("an unclosed quote")
				}
				w.WriteString(line[i+1 : i+1+j])
				i, quoted = i+j+2, true
			case c == '\\':
				if strings.HasPrefix(line[i:], `\''`) {
					w.WriteByte('\'')
					i += 2
					continue
				}
				return nil, errors.New("a backslash outside quotes")
			case strings.IndexByte(unsafe, c) >= 0:
				return nil, fmt.Errorf("%q outside quotes", c)
			default:
				w.WriteByte(c)
				i++
			}
		}
		if w.Len() == 0 && !quoted {
			return nil, errors.New("two spaces")
		}
		out = append(out, w.String())
		if i < len(line) {
			i++ // the space
			if i == len(line) {
				return nil, errors.New("a trailing space")
			}
		}
	}
	return out, nil
}

// unsafe are the bytes Quote never leaves outside quotes.
const unsafe = " \t\n\"$`;&|<>()*?#~{}[]!="

// Connect starts ssh and speaks on its stdin and stdout. It returns once ssh
// runs; a host that cannot be reached shows on the first Recv, with the
// cause ssh gave. Without the matchblox key the host is not connected.
func Connect(ctx context.Context, t Target) (transport.Conn, error) {
	if !ValidHost(t.Host) {
		return nil, fmt.Errorf("%q is not a host name", t.Host)
	}
	if _, err := os.Stat(t.Key); err != nil {
		return nil, ErrNotConnected
	}
	argv := t.Argv()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv, the host checked by ValidHost
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c := &conn{cmd: cmd}
	cmd.Stderr = &c.stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c.Conn = transport.Stdio(out, in)
	return c, nil
}

type conn struct {
	transport.Conn
	cmd    *exec.Cmd
	stderr lockedBuffer
	once   sync.Once
	err    error
	spoke  atomic.Bool // the far side sent a message
}

// Recv names why ssh ended instead of a bare EOF.
func (c *conn) Recv() (proto.Envelope, error) {
	env, err := c.Conn.Recv()
	if err != nil {
		return env, c.exit(err)
	}
	c.spoke.Store(true)
	return env, nil
}

func (c *conn) Close() error {
	_ = c.Conn.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.exit(nil)
	return nil
}

// exit waits for ssh once and keeps why it ended.
func (c *conn) exit(readErr error) error {
	c.once.Do(func() {
		werr := c.cmd.Wait()
		code := 0
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			code = ee.ExitCode()
		}
		stderr := strings.TrimSpace(c.stderr.String())
		if c.spoke.Load() && code != 255 {
			// Once the far side spoke, what it wrote first (a first run's
			// note) is not why it ended; ssh's own failures exit 255.
			stderr = ""
		}
		switch err := Classify(stderr, code); {
		case err != nil:
			c.err = err
		case stderr != "":
			c.err = errors.New(lastLine(stderr))
		case code > 0:
			c.err = fmt.Errorf("ssh exited %d", code)
		case werr != nil:
			c.err = werr
		case readErr != nil:
			c.err = readErr
		default:
			c.err = errors.New("ssh ended")
		}
	})
	return c.err
}

func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

// lockedBuffer is ssh's stderr: exec writes it while Recv may read it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() > 64<<10 {
		l.b.Reset() // only the last lines matter
	}
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

var ttyRE = regexp.MustCompile(`^/dev/[A-Za-z0-9_/-]{1,32}$`)

// ClientTTY tells if tty is the name of a terminal device, as SSH_TTY and
// tmux's client_tty give it: the client a focus moves.
func ClientTTY(tty string) bool { return ttyRE.MatchString(tty) }

// FocusArgv moves the tmux client on tty to pane: Enter, a tap on the island
// or a buzz opens the session's pane on that terminal, and on no other. A
// switch to a pane changes its session's window for every client on that
// session, so the terminal gets a session of its own, grouped with the
// pane's one and named for the moment at, and goes there. The session ends
// once the terminal leaves it. Every step names that session: a bare
// set-option would land on the session of the pane tmux runs from, the
// console's own, and end the console when the terminal leaves it (#354).
// The session names back, the console's session it came from, so the way
// back goes to that console (sample.BackOption).
func FocusArgv(tty, pane string, at time.Time, back string) []string {
	name := focusPrefix + strconv.FormatInt(at.UnixNano(), 10)
	return []string{"tmux", "new-session", "-d", "-t", pane, "-s", name,
		";", "set-option", "-t", name, "destroy-unattached", "on",
		";", "set-option", "-t", name, sample.BackOption, back,
		";", "switch-client", "-c", tty, "-t", pane}
}

// ConsoleSession tells if name is the name of a console's own session:
// matchblox, or matchblox-<n> for each terminal after the first.
func ConsoleSession(name string) bool { return consoleName.MatchString(name) }

var consoleName = regexp.MustCompile(`^matchblox(-[0-9]{1,4})?$`)

// focusPrefix starts the name of a session FocusArgv makes.
const focusPrefix = "matchblox-in-"

var focusName = regexp.MustCompile(`^` + focusPrefix + `[0-9]{1,20}$`)

// FocusAllowed is exactly FocusArgv of a terminal device, a pane id and a
// moment. It is not a Nav step: the gate never runs it.
func FocusAllowed(argv []string) bool {
	tty, pane, ok := FocusOf(argv)
	return ok && ClientTTY(tty) && PaneID(pane)
}

// FocusOf is the terminal and the pane of a FocusArgv; ok is false for any
// other argv.
func FocusOf(argv []string) (tty, pane string, ok bool) {
	if len(argv) != 25 || !focusName.MatchString(argv[6]) || !ConsoleSession(argv[18]) {
		return "", "", false
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(argv[6], focusPrefix), 10, 64)
	if err != nil || !slices.Equal(argv, FocusArgv(argv[22], argv[4], time.Unix(0, n), argv[18])) {
		return "", "", false
	}
	return argv[22], argv[4], true
}

// AgentMarkArgv marks pane as running agent, in the pane option the
// console reads.
func AgentMarkArgv(pane, agent string) []string {
	return []string{"tmux", "set-option", "-p", "-t", pane, "@matchblox_agent", agent}
}

// AgentUnmarkArgv takes the agent mark off pane: its agent has no command
// keys, or none the console knows.
func AgentUnmarkArgv(pane string) []string {
	return []string{"tmux", "set-option", "-p", "-u", "-t", pane, "@matchblox_agent"}
}

// AgentUnmarkAllowed is exactly AgentUnmarkArgv of a pane id.
func AgentUnmarkAllowed(argv []string) bool {
	return len(argv) == 7 && PaneID(argv[5]) && slices.Equal(argv, AgentUnmarkArgv(argv[5]))
}

// AgentMarkAllowed is exactly AgentMarkArgv of a pane id and a known agent.
func AgentMarkAllowed(argv []string) bool {
	return len(argv) == 7 && PaneID(argv[4]) && len(keycmd.ForAgent(argv[6])) > 0 &&
		slices.Equal(argv, AgentMarkArgv(argv[4], argv[6]))
}

// The words a desk's link gives each reason a host is blocked; BlockedErr
// reads them back.
var blockedWords = []struct {
	err    error
	prefix string
}{
	{ErrHostKeyChanged, "host key changed: "},
	{ErrHostKeyUnknown, "new machine: "},
	{ErrNotInstalled, "matchblox is not installed: "},
	{ErrNotConnected, "not connected: "},
}

// BlockedWhy is what blocks host, and its fix on self, the desk. It never
// quotes err: what ssh says can name the key and its file.
func BlockedWhy(err error, host, self string) string {
	if errors.Is(err, ErrHostKeyChanged) {
		return blockedWords[0].prefix + "check it on " + self
	}
	connect := "run matchblox connect " + host + " on " + self
	for _, w := range blockedWords[1:] {
		if errors.Is(err, w.err) {
			return w.prefix + connect
		}
	}
	return blockedWords[len(blockedWords)-1].prefix + connect
}

// BlockedErr is the reason a why of BlockedWhy names, so a console draws
// a host its desk cannot reach as it draws one it could not dial itself.
func BlockedErr(why string) error {
	for _, w := range blockedWords {
		if strings.HasPrefix(why, w.prefix) {
			return w.err
		}
	}
	return ErrNotConnected
}
