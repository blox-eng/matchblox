// Command matchblox is a terminal console for a machine that runs many AI
// coding agents: sessions by tmux pane, machine load, git, and what to do.
//
//	matchblox                 open the console (starts the service if needed)
//	matchblox <host>          open the console of a host in ~/.ssh/config
//	matchblox connect <host>  let this console reach a host (once; again to update it)
//	matchblox serve           run the service; --stdio speaks on stdin/stdout (--phone: as a phone)
//	matchblox status          print what the service knows as JSON (for agents)
//	matchblox status --text   the same, as a short summary
//	matchblox pair            show a code that pairs the iPhone app
//	matchblox devices         list the phones and laptops that open this host; devices rm <name> removes one
//	matchblox setup           every setup door at once: tmux, the hooks, the way back
//	matchblox update          replace this binary with the latest release, checked
//	matchblox version         print the version
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/actions"
	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/app"
	"github.com/blox-eng/matchblox/internal/askpass"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/demo"
	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/engage"
	"github.com/blox-eng/matchblox/internal/filestamp"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/guard"
	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/hosts"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/login"
	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/mux"
	"github.com/blox-eng/matchblox/internal/numbers"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/place"
	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/recovery"
	"github.com/blox-eng/matchblox/internal/remote"
	"github.com/blox-eng/matchblox/internal/retry"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
	"github.com/blox-eng/matchblox/internal/service"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/statefile"
	"github.com/blox-eng/matchblox/internal/stoker"
	"github.com/blox-eng/matchblox/internal/transport"
	selfupdate "github.com/blox-eng/matchblox/internal/update"
)

// version is stamped into a release build (-ldflags -X main.version=vX),
// which -X can do only to a constant. Any other build names the version Go
// gave it: the module version from go install, the commit in a checkout.
var version = "dev"

func init() {
	version = buildVersion(version, debug.ReadBuildInfo)
	statefile.Build = strings.TrimPrefix(version, "v")
}

func buildVersion(stamp string, read func() (*debug.BuildInfo, bool)) string {
	if stamp != "dev" {
		return stamp
	}
	if info, ok := read(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return stamp
}

// exeAt is the binary as this process started on it, looked at before
// anything else: a serve that waits long for the socket compares the binary
// with it, not with what is on disk when it takes over. Nil: not read.
var exeAt os.FileInfo

func main() {
	exeAt, _ = os.Stat(invokedPath(os.Args[0])) //nolint:gosec // only looks at the binary this process runs
	// MATCHBLOX_CPUPROFILE=file profiles this process, to keep its own cost
	// honest.
	if path := os.Getenv("MATCHBLOX_CPUPROFILE"); path != "" {
		if f, err := os.Create(path); err == nil { //nolint:gosec // the person names their own profile file
			_ = pprof.StartCPUProfile(f)
			defer pprof.StopCPUProfile()
		}
	}
	if err := run(os.Args[1:]); err != nil {
		pprof.StopCPUProfile()
		if errors.Is(err, errRestart) {
			os.Exit(exitRestart)
		}
		if errors.Is(err, errShown) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "matchblox:", err)
		holdOnError(err, os.Getenv, os.Stdin, os.Stderr)
		os.Exit(1)
	}
}

// holdOnError keeps an error on the screen in the home session: the console
// is its only command, so the pane would close before the person reads it.
func holdOnError(err error, env func(string) string, in io.Reader, out io.Writer) {
	if err == nil || env(panes.HomeEnv) != "1" {
		return
	}
	_, _ = fmt.Fprintln(out, "press Enter to close")
	_, _ = bufio.NewReader(in).ReadString('\n')
}

// configArg is the --config the person gave, passed on to a service the
// console starts.
var configArg string

func run(args []string) error {
	if askpassMode(args, os.Getenv) {
		return askpassMain(args[0])
	}
	if len(args) > 0 {
		switch args[0] {
		case "gate":
			return gateMain(args[1:])
		case "prepush":
			os.Exit(prepush(args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
		case "gitread":
			os.Exit(gitreadMain(args[1:], os.Stdout, os.Stderr))
		case "authorize":
			return authorize(args[1:])
		case "pair":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			return pairCmd(ctx, args[1:], os.Stdout, time.Now)
		case "devices":
			var pv pushView
			if len(args) == 1 { // the list; rm needs no sender
				cfg, _ := config.Load(config.Path()) // a broken config: the default, push on
				pv = livePushView(cfg.Push, defaultHostKey, transport.SocketPath())
			}
			return devicesCmd(args[1:], home(), pv, os.Stdout)
		case "push":
			return pushCmd(args[1:])
		case "connect":
			return liveConnect(args[1:])
		case "frame":
			path := transport.SocketPath()
			return app.RunFrame(args[1:], func() (transport.Conn, error) { return ensureService(path) })
		}
	}
	if len(args) > 0 && args[0] == "guard" {
		argv := args[1:]
		if len(argv) > 0 && argv[0] == "--" {
			argv = argv[1:]
		}
		if len(argv) == 0 {
			return errors.New("guard needs a command: matchblox guard -- <command>")
		}
		// The agent's own status is this process's: tmux and the service read it.
		os.Exit(guard.Main(argv, os.Getenv(guard.SessionEnv), os.Stdin, os.Stdout))
	}
	if len(args) == 2 && args[0] == accounts.MoveRun {
		os.Exit(accounts.RunMove(args[1])) // the agent's own status, as the guard's
	}
	if len(args) > 2 && args[0] == "hook" && args[1] == "statusline" && args[2] == "--cursor" {
		return cursorStatusLine(args[3:], os.Stdin, os.Stdout, os.Getenv, filepath.Dir(state.Path()), time.Now())
	}
	if len(args) > 1 && args[0] == "hook" && args[1] == "statusline" {
		cfg, _ := config.Load(config.Path())
		return statusLine(args[2:], os.Stdin, os.Stdout, os.Getenv, filepath.Dir(state.Path()), cfg, time.Now())
	}
	if len(args) > 1 && args[0] == "hook" && args[1] == "--cursor" {
		return hookCursor(os.Stdin, os.Stdout, transport.SocketPath(), spoolPath())
	}
	if len(args) > 0 && args[0] == "hook" {
		return hook(args[1:], os.Stdin, os.Stdout, transport.SocketPath(), spoolPath(), progressPrompt(args[1:]))
	}
	cmd, host, args, err := parseCommand(args)
	if err != nil {
		return err
	}
	fl, o := newFlags()
	if err := fl.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil // the help is the answer
	} else if err != nil {
		return err
	}
	cfgPath, interval, root, text, stdio, noMotion := o.cfgPath, o.interval, o.root, o.text, o.stdio, o.noMotion
	switch cmd {
	case "version":
		fmt.Println(version)
		return nil
	case "update":
		return updateCmd(os.Stdout)
	case "sessions", "ships", "usage", "agents":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		if cmd == "agents" && len(words) > 0 && words[0] == "explain" {
			return cliExplain(words[1:], os.Stdout, transport.SocketPath(), *o.file, *o.json)
		}
		return cliRead(cmd, os.Stdout, transport.SocketPath(), *o.json)
	case "accounts":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		if len(words) > 0 && words[0] == "copy-mcp" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			return cliCopyMCP(words[1:], home, os.Stdin, os.Stdout, isTerminal(os.Stdout) && os.Getenv("MATCHBLOX_CONTEXT") == "")
		}
		if len(words) > 0 {
			return fmt.Errorf("accounts takes no %q: matchblox accounts, or matchblox accounts copy-mcp <from> [<to>…]", words[0])
		}
		return cliRead(cmd, os.Stdout, transport.SocketPath(), *o.json)
	case "peek":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliPeek(words, *o.lines, os.Stdout, transport.SocketPath(), *o.json)
	case "chat":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliChat(words, filepath.Dir(state.Path()), os.Stdout, *o.json)
	case "send", "compact", "hold", "release":
		words, err := positionals(fl, args) // all of them: a -- before the first word holds too
		if err != nil {
			return err
		}
		return cliHand(cmd, words, *o.pick, *o.why, os.Stdin, os.Stdout, transport.SocketPath())
	case "read":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliReadMessage(words, os.Stdout, transport.SocketPath())
	case "chain", "unchain":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		if cmd == "unchain" {
			return cliUnchain(words, *o.all, os.Stdout, transport.SocketPath())
		}
		return cliChain(words, *o.off, *o.on, *o.json, os.Stdout, transport.SocketPath())
	case "recover":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliRecover(words, *o.all, *o.dir, *o.json, os.Stdout, transport.SocketPath())
	case "kill", "rename":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliLife(cmd, words, *o.anyway, os.Stdout, transport.SocketPath())
	case "merge":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliMerge(words, os.Stdout, transport.SocketPath())
	case "switch":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		so := switchOpts{anyway: *o.anyway, preview: *o.preview, noRefresh: *o.noRefresh}
		fl.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "agent":
				so.agent = *o.agent
			case "account":
				so.account = *o.account
			case "handoff":
				so.handoff = o.handoff
			case "extra":
				so.extra = *o.extra
			}
		})
		var jump func([]string) error
		if os.Getenv("TMUX") != "" {
			jump = func(argv []string) error { return exec.Command(argv[0], argv[1:]...).Run() } //nolint:gosec // tmux switch-client, built by cliSwitch
		}
		return cliSwitch(words, so, os.Stdout, transport.SocketPath(), jump)
	case "new":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliNew(words, newOpts{where: *o.where, agent: *o.agent, branch: *o.branch, name: *o.name, account: *o.account, setup: *o.setup, newAccount: *o.newAccount}, os.Stdout, transport.SocketPath())
	case "scan":
		words, err := positionals(fl, args)
		if err != nil {
			return err
		}
		return cliScan(words, os.Stdout, transport.SocketPath())
	case "stoker":
		words, err := positionals(fl, args) // all of them: a -- before the first word holds too
		if err != nil {
			return err
		}
		if len(words) > 0 && (words[0] == "new" || words[0] == "order") {
			return cliStokerNew(words, *o.chain, *o.goes, os.Stdout, transport.SocketPath())
		}
		if len(words) > 0 && words[0] == "when" {
			return cliWhen(words, whenOpts{ship: *o.ship, stage: *o.stage, rest: *o.rest, why: *o.why, drop: *o.drop, list: *o.list}, os.Stdout, transport.SocketPath())
		}
		return cliStoker(words, *o.state, *o.needs, *o.rule, *o.chain, os.Stdin, os.Stdout, transport.SocketPath())
	case "setup":
		cfg, _ := config.Load(*cfgPath) // a broken config still opens the doors, at the default line
		return setupDoors(*liveSetup(cfg.Sessions.CompactAt), os.Stdin, os.Stdout, runInTerminal)
	}
	fl.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			configArg = f.Value.String()
		}
	})
	if (cmd == "console" || cmd == "serve") && *root == "" {
		cores, mem := machineSize()
		firstRun(*cfgPath, cores, mem)
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("%s: %w", *cfgPath, err)
	}
	if *interval > 0 {
		cfg.Interval.Duration = *interval
	}

	if host != "" && *root != "" {
		return errors.New("a host and --fixtures do not go together")
	}
	if cmd == "console" && *root == "" && host == "" {
		// A phone that connects lands in the console's own tmux session, and
		// every pane has a way back to it. Fixtures (demos, the replay) run
		// in place. Before the nice below: a tmux server started here must
		// not run every agent at nice 19.
		if err := goHome(); err != nil {
			return err
		}
		var binds [][]string
		if os.Getenv("TMUX") != "" { // a console in place too: its hint names prefix m
			binds = append(binds, panes.HomeKeyArgv(), panes.FlipKeysArgv(), panes.JumpKeysArgv())
		}
		if os.Getenv(panes.HomeEnv) == "1" {
			binds = append(binds, homeBinds(os.Getenv("TMUX_PANE"), closeKeyBefore())...)
		}
		for _, argv := range binds {
			_ = exec.Command(argv[0], argv[1:]...).Run() //nolint:gosec // argv built by panes and remote, never a shell string
		}
	}

	if lowersPriority(cmd) {
		lowestPriority()
	}

	path := transport.SocketPath()
	switch cmd {
	case "serve":
		if *stdio {
			return serveStdio(path, os.Stdin, os.Stdout, *o.phone, *o.device)
		}
		return serve(path, exeAt, func() *service.Service {
			s := newService(cfg, *root)
			s.ConfigPath = *cfgPath
			return s
		})
	case "status":
		return status(os.Stdout, path, cfg, *root, *text)
	}
	return console(path, cfg, *root, *noMotion, host)
}

// askpassMode tells if ssh runs this binary as its SSH_ASKPASS: the
// console set MATCHBLOX_ASKPASS and its token, and the one argument is a
// prompt, not a word that run dispatches.
func askpassMode(args []string, env func(string) string) bool {
	return len(args) == 1 && env(askpass.EnvSocket) != "" && env(askpass.EnvToken) != "" &&
		!slices.Contains(commands, args[0]) && !slices.Contains([]string{"gate", "authorize", "push", "hook", "guard", accounts.MoveRun}, args[0])
}

// askpassMain prints the console's answer to the prompt for ssh, and
// nothing else on stdout. It reads no config and starts no service.
func askpassMain(prompt string) error {
	if err := askpass.Ask(os.Getenv, prompt, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox askpass:", err)
		return errShown // never holdOnError: ssh owns stdin
	}
	return nil
}

// commands are the commands a builder types. hook, authorize and gate run
// from a hook, an ssh forced command and a connect.
var commands = []string{"connect", "serve", "sessions", "ships", "agents", "chat", "status", "setup", "pair", "devices", "usage", "accounts", "update", "version", "send", "read", "compact", "hold", "release", "stoker", "peek", "new", "rename", "kill", "merge", "switch", "scan", "recover", "chain", "unchain"}

type flags struct {
	cfgPath, root         *string
	interval              *time.Duration
	text, stdio, noMotion *bool
	phone                 *bool
	device                *string
	json                  *bool
	pick, lines           *int
	why                   *string
	state, needs, rule    *string
	ship                  *int
	stage, rest, drop     *string
	list                  *bool
	anyway                *bool
	preview               *bool
	noRefresh             *bool
	where, agent, branch  *string
	name, handoff, extra  *string
	account, setup        *string
	newAccount            *bool
	all                   *bool
	dir                   *string
	off, on               *bool
	chain, goes           *string
	file                  *string
}

// usageText heads --help: every command, one line each, then the flags.
const usageText = `Usage: matchblox [command] [flags]

Commands:
  matchblox                        open the console (starts the service if needed)
  matchblox <host>                 open the console of a host in ~/.ssh/config
  matchblox connect <host>         let this console reach a host
  matchblox serve                  run the service
  matchblox status                 what the service knows, as JSON (--text: a summary)
  matchblox setup                  every setup door at once: tmux, the hooks, the way back
  matchblox pair                   a one-time QR code that pairs the iPhone app
  matchblox devices [rm <name>]    the phones and laptops that open this host
  matchblox update                 get the latest release, its checksum and build checked
  matchblox version                print the version
  matchblox sessions               every session, one line a row (--json)
  matchblox ships                  the pull requests the sessions drive (--json)
  matchblox usage                  each account's plan windows (--json)
  matchblox accounts               each account and the login it holds (--json)
  matchblox accounts copy-mcp <from> [<to>…]  give accounts the MCP servers and sign-ins they lack
  matchblox agents                 each agent, its version and its unknown screens (--json)
  matchblox agents explain <who>   which screen rule read a session, to report it (--file, --json)
  matchblox peek <who>             what a session said last and what it asks (--lines, --json)
  matchblox chat <name>            a session's chat, as the apps show it (--json)
  matchblox send <who> "<text>"    type a line and Enter into a session (--pick n answers its question)
  matchblox send <who> -           send standard input: from an agent's pane, up to 32,000 characters
  matchblox read <id>              a message another agent sent, whole
  matchblox compact <who>          compact a Claude Code session at rest
  matchblox hold <who> --why "…"   finish this step, then stop and wait
  matchblox release <who>          let a held session carry on
  matchblox new ["<first message>"]  start an agent in a tmux session of its own (--where, --agent, --branch, --name, --account)
  matchblox rename <who> <name>    name a session, its tmux session and its agent alike
  matchblox kill <who>             end a session: its agent and its pane (--anyway while it works)
  matchblox merge <who>            merge the pull request of a session that waits for your merge
  matchblox chain <who>|<chain>    join the chain of a match, or a chain by its name
  matchblox chain                  list your chains (--json)
  matchblox chain rename <chain> <name>  give a chain a name of your own (in a shell, not an agent's pane)
  matchblox unchain [<chain>]      leave your chain, or the one named (--all: every chain)
  matchblox chain --off|--on       take no chains and no notices, or take them again
  matchblox switch <who> --account <name>  go on with the same conversation on another account
  matchblox switch <who> --agent <name>  run another agent in a session's pane (--extra, --handoff, --no-refresh, --anyway while it works)
  matchblox recover [<name>…]      the agents a lost tmux server ran, and what reopens (--all reopens each, --dir a moved folder, --json)
  matchblox scan [<folder>…|off]   find the Git repositories here for N, now and every 30 minutes (off: stop and forget)
  matchblox stoker plan|step       the stoker agent's plan and steps, for its card
  matchblox stoker when …          a trigger matchblox fires itself (--ship n --stage s, or --rest who)
  matchblox stoker quit            end the stoker agent and its own tmux session (--chain <who>: the stoker of one chain)
  matchblox stoker new --chain <who> ["<order>"]  start a stoker for one chain (--go: from the host stoker only)
  matchblox stoker order <chain> "<text>"  give a chain's stoker an order, or start one (--go: from the host stoker only)

<who> is a pane (%3), a target (app:1.1) or a name.

Flags:
`

func newFlags() (*flag.FlagSet, flags) {
	fl := flag.NewFlagSet("matchblox", flag.ContinueOnError)
	fl.Usage = func() {
		_, _ = io.WriteString(fl.Output(), usageText)
		fl.PrintDefaults()
	}
	return fl, flags{
		cfgPath:    fl.String("config", config.Path(), "machine goals (TOML); a missing file means defaults"),
		interval:   fl.Duration("interval", 0, "sampling interval (default from config, else 2s)"),
		root:       fl.String("fixtures", "", "read proc/, sys/, home/ and tmux-panes.txt from this directory instead of the live machine"),
		text:       fl.Bool("text", false, "status: print a summary instead of JSON"),
		stdio:      fl.Bool("stdio", false, "serve: speak on stdin and stdout, joined to the local service"),
		phone:      fl.Bool("phone", false, "serve --stdio: the client is a phone, whatever its hello says (a phone key's gate sets it)"),
		device:     fl.String("device", "", "serve --stdio --phone: the phone's device, whatever its hello says (the gate sets it from the key line)"),
		json:       fl.Bool("json", false, "sessions, ships, usage, agents, peek, recover, chain: print JSON instead of text"),
		pick:       fl.Int("pick", 0, "send: answer the question the session asks with this option (from 1)"),
		lines:      fl.Int("lines", 20, "peek: the last lines of what the session said (0: all)"),
		why:        fl.String("why", "", "hold, stoker when … hold: why the session is held"),
		state:      fl.String("state", "", "stoker step: doing, done, failed or waits"),
		needs:      fl.String("needs", "", "stoker step: the go a waiting step needs from you (merge:#<n>, release, deploy); none for a step that waits on an event"),
		rule:       fl.String("rule", "", "stoker step 0: the standing rule the step is for"),
		ship:       fl.Int("ship", 0, "stoker when: the pull request whose stage fires the trigger"),
		stage:      fl.String("stage", "", "stoker when --ship: ci, green, merged, live or red (CI failed)"),
		rest:       fl.String("rest", "", "stoker when: the session whose turn's end fires the trigger"),
		drop:       fl.String("drop", "", "stoker when: drop the trigger with this id"),
		list:       fl.Bool("list", false, "stoker when: print the run's triggers"),
		anyway:     fl.Bool("anyway", false, "kill, switch: act on a session that works or needs you"),
		where:      fl.String("where", "", "new: the directory, or the repository of --branch (default: here)"),
		agent:      fl.String("agent", "claude", "new, switch: the agent to start: claude, codex, opencode or cursor-agent"),
		handoff:    fl.String("handoff", "", "switch: the new agent's task (default: continue from captured handover evidence; empty: no task)"),
		extra:      fl.String("extra", "", "switch: your instructions for this switch, after the default handoff; they win over the handover"),
		preview:    fl.Bool("preview", false, "switch: read the handover evidence without replacing the agent"),
		noRefresh:  fl.Bool("no-refresh", false, "switch: do not ask an idle agent to write its task record first"),
		branch:     fl.String("branch", "", "new: first add a worktree for this new branch, beside the repository"),
		name:       fl.String("name", "", "new: the name of the session, its tmux session and its agent (default: the directory's)"),
		account:    fl.String("account", "", "new, switch: the account of the agent to start on (new: default, the default sign-in)"),
		newAccount: fl.Bool("new-account", false, "new: make the --account, and sign in to it in the session"),
		setup:      fl.String("setup", "", "new --new-account: like-default (default), copy or empty"),
		all:        fl.Bool("all", false, "recover: reopen each conversation that can reopen; unchain: leave every chain"),
		dir:        fl.String("dir", "", "recover <name>: the new place of the session's folder"),
		off:        fl.Bool("off", false, "chain: take no chains and no notices"),
		on:         fl.Bool("on", false, "chain: take chains and notices again"),
		chain:      fl.String("chain", "", "stoker new and quit: the chain, by any member's name, a pane or the chain's id"),
		goes:       fl.String("go", "", "stoker new and order: the gos the chain stoker has: merges, releases, deploys, kills (default: none, or the host stoker's own)"),
		file:       fl.String("file", "", "agents explain: read a saved screen instead of a session's pane"),
		noMotion:   fl.Bool("no-motion", os.Getenv("NO_MOTION") == "1", "every motion is an instant change (also NO_MOTION=1)"),
	}
}

// parseCommand splits the command from its flags. A first argument that is
// not a command or a flag is a host: `matchblox ws-1` opens its console.
func parseCommand(args []string) (cmd, host string, rest []string, err error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "console", "", args, nil
	}
	if slices.Contains(commands, args[0]) || args[0] == "authorize" || args[0] == "gate" {
		return args[0], "", args[1:], nil
	}
	if !remote.ValidHost(args[0]) {
		return "", "", nil, fmt.Errorf("%q is not a command or a host; the commands are %s", args[0], strings.Join(commands, ", "))
	}
	return "console", args[0], args[1:], nil
}

// homeBinds are the tmux settings of a console in its home session. The
// console's mark and size take its own pane, from the environment, only
// when it is a tmux pane id. closeBefore is the builder's own binding of
// prefix x, which still runs outside the console's window
// (panes.CloseKeyBefore).
func homeBinds(pane, closeBefore string) [][]string {
	var binds [][]string
	if remote.PaneID(pane) {
		binds = append(binds, panes.HomeMarkArgv(pane), panes.ConsoleMarkArgv(pane), panes.SizeArgv(pane))
	}
	return append(binds, panes.CommandKeysArgv(), panes.MarkKeyArgv(), panes.BeltKeyArgv(), panes.TapKeysArgv(), panes.ViewerHookArgv(), panes.BesideKeysArgv(), panes.CloseKeyArgv(closeBefore), panes.BesideHookArgv(), remote.ViewHookArgv())
}

// closeKeyBefore reads the binding of prefix x now, for panes.CloseKeyBefore.
// list-keys fails on an unbound x, and gives "".
func closeKeyBefore() string {
	tmux := mux.Command("")
	keys, _ := exec.Command(tmux[0], append(tmux[1:], "list-keys", "-T", "prefix", "x")...).Output()               //nolint:gosec // fixed argv
	kept, _ := exec.Command(tmux[0], append(tmux[1:], "show-option", "-gqv", panes.CloseBeforeOption)...).Output() //nolint:gosec // fixed argv
	return panes.CloseKeyBefore(string(keys), strings.TrimSpace(string(kept)))
}

// goHome replaces this process with `tmux new-session -A -s matchblox
// matchblox …` outside tmux, or with matchblox-<n> when a terminal shows
// the first console already (panes.HomeSession). It returns only when the
// console runs in place.
func goHome() error {
	tmux, err := exec.LookPath("tmux")
	self := invokedPath(os.Args[0])
	if self == "" {
		return nil
	}
	inTmux, args, name := os.Getenv("TMUX") != "", append([]string{self}, os.Args[1:]...), homeName()
	argv := panes.HomeArgv(inTmux, err == nil, name, args)
	if inTmux && err == nil && os.Getenv(panes.HomeEnv) != "1" {
		// Typed in a pane outside the home session: the desk opens only
		// there, so the terminal goes to it rather than a drawn chat in place.
		on := mux.Command("")
		exists := exec.Command(on[0], append(on[1:], "has-session", "-t", "="+name)...).Run() == nil                                         //nolint:gosec // fixed argv
		client, _ := exec.Command(on[0], append(on[1:], "display-message", "-p", "-t", os.Getenv("TMUX_PANE"), "#{client_tty}")...).Output() //nolint:gosec // fixed argv
		argv = panes.HomeSwitchArgv(name, args, exists, strings.TrimSpace(string(client)))
	}
	if argv == nil {
		return nil
	}
	return execve(tmux, argv, os.Environ())
}

// homeName is the console session a new console runs in: the one the gate
// picked (panes.ConsoleEnv), else the next free one (panes.HomeSession).
func homeName() string {
	if name := os.Getenv(panes.ConsoleEnv); remote.ConsoleSession(name) {
		return name
	}
	return nextConsole()
}

// homeListing is tmux's listing of sessions for homeName: "" with no tmux
// or no server. Tests replace it.
var homeListing = func() string {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		return ""
	}
	out, _ := exec.Command(tmux, panes.HomeListArgv()[1:]...).Output()
	return string(out)
}

// consoleRuns reports whether a pane of the session still runs its
// console (panes.ConsoleRuns). Tests replace it.
var consoleRuns = func(session string) bool {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		return false
	}
	out, _ := exec.Command(tmux, panes.ConsoleRunsArgv(session)[1:]...).Output() //nolint:gosec // fixed argv; the name is a console's
	return panes.ConsoleRuns(string(out))
}

// hookTimeout bounds the whole delivery, the event and the ask for news
// together, so `matchblox hook` stops in less than 50 ms with the service
// up, down or stuck.
var hookTimeout = 30 * time.Millisecond // a var: a test scales it above a runner's jitter

// retryTimeout bounds a PermissionDenied hook's wait for the service's
// answer: the agent waits on the hook, not the builder (#609).
const retryTimeout = 3 * time.Second

// hookDeny is Claude Code's PreToolUse answer that refuses the tool call,
// with why: one of the stoker's Deny reasons.
func hookDeny(reason string) map[string]any {
	return map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason,
	}}
}

// hookAsk is Claude Code's PreToolUse answer that makes a call ask the
// builder, even in auto mode and over an allow rule.
var hookAsk = map[string]any{"hookSpecificOutput": map[string]string{
	"hookEventName": "PreToolUse", "permissionDecision": "ask",
	"permissionDecisionReason": "matchblox: auto mode blocked this step; you decide",
}}

// hook delivers one agent hook event to the service, or to the spool when
// no service answers. It returns nil on every path: a hook that fails must
// not disturb the agent.
func hook(args []string, stdin io.Reader, out io.Writer, sock, spool string, progress bool) error {
	start := time.Now()
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	ev, err := hooks.Parse(stdin, name, os.Getenv)
	if err != nil {
		return nil
	}
	if ev.Name == "PermissionDenied" {
		// Never spooled: a block the service does not hear gets no retry.
		askRetry(out, sock, ev)
		return nil
	}
	if ev.Name == "PreToolUse" && ev.Ask == nil {
		// The guard reads the line the shell runs: the scrubbed one is for
		// the spool and the service only.
		ev.Guards = stoker.Guards(ev.Raw)
		// The spool lives in the state dir, beside driven.json.
		if why := stoker.DenyFamily(filepath.Dir(spool), ev.Socket, ev.Pane, ev.Guards); why != "" {
			ev.Denied = true
			_ = json.NewEncoder(out).Encode(hookDeny(why))
		} else if ev.Pane != "" && retry.Take(filepath.Dir(spool), ev.Socket, ev.Pane, ev.InputHash, time.Now()) {
			// The call auto mode blocked comes back: it asks the builder (#609).
			encode(out, hookAsk)
		}
		if len(ev.Guards) == 0 {
			return nil // a tool call the service has no use for
		}
	}
	up := transport.Notify(sock, hookTimeout, proto.KindHook, ev) == nil
	if !up {
		_ = hooks.Append(spool, ev)
	}
	if progress && ev.Name == "SessionStart" && ev.Pane != "" { // a session in tmux: what the console watches
		// Claude Code adds what a SessionStart hook prints to the session's
		// context; the console reads the bar back from the transcript.
		_, _ = fmt.Fprintln(out, hooks.ProgressPrompt)
	}
	if up {
		printNews(out, sock, ev, hookTimeout-time.Since(start))
	}
	return nil
}

// askRetry asks the service for the retry of a blocked call, and prints
// Claude Code's PermissionDenied answer when it gives one.
func askRetry(out io.Writer, sock string, ev hooks.Event) {
	var r proto.RetryReply
	if transport.Ask(sock, retryTimeout, proto.KindRetry, ev, &r) != nil || !r.Retry {
		return
	}
	type retry struct {
		HookEventName string `json:"hookEventName"`
		Retry         bool   `json:"retry"`
	}
	encode(out, map[string]retry{"hookSpecificOutput": {HookEventName: "PermissionDenied", Retry: true}})
}

// printNews asks the service for the news of ev's match and prints it the
// way Claude Code adds it to the session's context: plain lines at the start
// of a turn, additionalContext after a tool call. Out of time, it prints
// nothing.
func printNews(out io.Writer, sock string, ev hooks.Event, left time.Duration) {
	switch ev.Name {
	case "UserPromptSubmit", "SessionStart", "PostToolUse":
	default:
		return
	}
	askNews(sock, ev, left, func(text string) {
		if ev.Name != "PostToolUse" {
			_, _ = fmt.Fprintln(out, text)
			return
		}
		type added struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		}
		encode(out, map[string]added{"hookSpecificOutput": {HookEventName: ev.Name, AdditionalContext: text}})
	})
}

// askNews asks for the news of ev's match within left and, when there is
// some, shows it, then tells the service it was heard: news the service
// hears nothing of goes back to the inbox. A subagent's tool call asks for
// nothing, as what it prints reaches the subagent, not the match.
func askNews(sock string, ev hooks.Event, left time.Duration, show func(text string)) {
	if ev.Pane == "" || ev.AgentID != "" {
		return
	}
	var r proto.NewsReply
	_ = transport.AskHeard(sock, left, proto.KindNews, proto.News{Pane: ev.Pane, Socket: ev.Socket, SessionID: ev.SessionID, Event: ev.Name}, &r, func() bool {
		if r.Text == "" {
			return false
		}
		show(r.Text)
		return true
	})
}

func encode(out io.Writer, v any) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// hookCursor delivers one event of Cursor's hooks (`matchblox hook
// --cursor`; the event is in the payload), as hook does. It prints the
// news only as sessionStart's and postToolUse's additional_context: Cursor
// reads what every hook prints, and a stop hook's followup_message would
// start a turn.
func hookCursor(stdin io.Reader, out io.Writer, sock, spool string) error {
	start := time.Now()
	ev, err := hooks.ParseCursor(stdin, os.Getenv)
	if err != nil {
		return nil
	}
	if transport.Notify(sock, hookTimeout, proto.KindHook, ev) != nil {
		_ = hooks.Append(spool, ev)
		return nil
	}
	if ev.Name != "SessionStart" && ev.Name != "PostToolUse" {
		return nil
	}
	askNews(sock, ev, hookTimeout-time.Since(start), func(text string) {
		encode(out, map[string]string{"additional_context": text})
	})
	return nil
}

// progressPrompt reads the config only for SessionStart, the one event that
// prints the bar: the other hooks stay as fast as they were.
func progressPrompt(args []string) bool {
	if len(args) == 0 || args[0] != "SessionStart" {
		return false
	}
	cfg, err := config.Load(config.Path())
	return err == nil && cfg.Sessions.ProgressPrompt
}

func spoolPath() string { return filepath.Join(filepath.Dir(state.Path()), "spool.jsonl") }

// consoleFPS is the console's frame rate. A key waits for the next frame:
// 15 frames showed a key 37 ms late on average and 60 shows it 11 ms late,
// for 0.3% more of one core when idle (#285).
const consoleFPS = 60

func console(path string, cfg config.Config, root string, noMotion bool, host string) error {
	restart, err := runConsole(path, cfg, root, noMotion, host)
	if err != nil || restart == nil {
		return err
	}
	// Once every defer of the run is done: the pair code is gone, and the
	// prompt socket and the pane's passthrough are as they were.
	return restart()
}

// consoleSession is the name of the console's own tmux session, the
// session of its pane; "" when tmux does not say one.
func consoleSession(pane string) string {
	out, err := mux.Tmux{}.Output(context.Background(), "display-message", "-p", "-t", pane, "#{session_name}")
	if name := strings.TrimSpace(out); err == nil && remote.ConsoleSession(name) {
		return name
	}
	return ""
}

// runConsole runs the console until it ends, and returns what starts it
// again when it ended for that.
func runConsole(path string, cfg config.Config, root string, noMotion bool, host string) (func() error, error) {
	base := app.Options{Binary: version, CompactAt: cfg.Sessions.CompactAt, CompactTokens: cfg.Sessions.CompactTokens, NoMotion: noMotion,
		OutsideTmux: os.Getenv("TMUX") == "", Pane: os.Getenv("TMUX_PANE"), Self: invokedPath(os.Args[0]), SelfAt: exeAt, StateDir: filepath.Dir(state.Path())}
	if !base.OutsideTmux {
		base.Prefix, base.Home, base.LocalTmux = localTmux()
		base.NoPrefixM = !panes.NamedConsole(os.Args[0])
	}
	if runtime.GOOS != "windows" {
		// The ssh masters of the jumps and the prompt socket: a short,
		// private path, so their sockets fit and no other user's are used.
		base.MasterBase = remote.MasterBase(os.Getenv("XDG_RUNTIME_DIR"), "/tmp", os.Getuid())
	}
	home, _ := os.UserHomeDir()
	base.Beside = !base.OutsideTmux && os.Getenv(panes.HomeEnv) == "1" && root == "" && host == ""
	base.Socket, _, _ = strings.Cut(os.Getenv("TMUX"), ",")
	if os.Getenv(panes.HomeEnv) == "1" && base.Pane != "" {
		base.HomeSession = consoleSession(base.Pane)
	}
	base.Pair = consolePair(home, base.Self, defaultHostKey, setup.PairAddress)
	restore := func() {}
	if root == "" {
		base.Graphics, restore = consoleGraphics()
	}
	defer restore() // the pane's own passthrough, once the console ends
	if root != "" {
		// Fixtures: a service in this process, for demos and tests.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s := newService(cfg, root)
		a, b := net.Pipe()
		go s.Run(ctx)
		go s.Handle(ctx, transport.NewConn(b)) //nolint:errcheck // ends with the console
		base.Conn = transport.NewConn(a)
		defer base.Conn.Close()
		final, err := tea.NewProgram(app.New(base), tea.WithFPS(consoleFPS)).Run()
		if m, ok := final.(app.Model); ok {
			m.ClosePair() // however the program ended, its pair code goes with it
		}
		return nil, err
	}
	base.Restart = func() error { return startAgain(base.Self) }
	ask, closeAsk, why := consoleAsk(base.MasterBase, base.Self)
	defer closeAsk()
	base.Ask, base.NoAsk = ask, why
	base.Keys = consoleKeys(home)
	list, hidden := hosts.Path(), hosts.HiddenPath()
	asked := filepath.Join(filepath.Dir(state.Path()), "asked-where")
	sh := app.NewShell(app.ShellOptions{
		Base:          base,
		Hosts:         func() []string { return hosts.Read(list) },
		SSHHosts:      func() []string { return hosts.SSHHosts(home) },
		Open:          func(string) app.Options { return openHost(path) },
		Remove:        func(h string) error { return hosts.Remove(list, h) },
		Hidden:        func() []string { return hosts.Hidden(hidden) },
		Hide:          func(h string) error { return hosts.Hide(hidden, h) },
		Show:          func(h string) error { return hosts.Show(hidden, h) },
		Start:         host, // matchblox ws-1 opens ws-1 alone; "" the ticked hosts (R8)
		FirstRun:      !fileExists(asked) && !fileExists(list),
		Answered:      func() { _ = os.MkdirAll(filepath.Dir(asked), 0o700); _ = os.WriteFile(asked, nil, 0o600) },
		TailscaleGate: setup.TailscaleGateMessage,
	})
	p := tea.NewProgram(sh, tea.WithFPS(consoleFPS))
	if base.HomeSession != "" && base.HomeSession != panes.Home {
		stop := make(chan struct{})
		defer close(stop)
		go watchOrphan(base.HomeSession, listSessions, p.Quit, orphanEvery, stop)
	}
	final, err := p.Run()
	s, ok := final.(app.Shell)
	if !ok {
		return nil, err
	}
	s.Close()
	if err != nil {
		return nil, err
	}
	return s.Restart, nil
}

// startAgain runs self, this console's binary, in place of this process.
func startAgain(self string) error {
	if self == "" {
		var err error
		if self, err = os.Executable(); err != nil {
			return fmt.Errorf("start the console again: %w", err)
		}
	}
	if err := runAgain(self, os.Environ()); err != nil {
		return fmt.Errorf("start the console again: %w", err)
	}
	return nil
}

// consoleAsk is the prompt socket of this console run (design §3.4), in
// the masters' base, which it checks first. Nil, with why, when there is
// none: an ssh then asks in the terminal. A refused base says nothing
// here: the console says why at the host's open.
func consoleAsk(base, self string) (app.AskSource, func(), string) {
	if base == "" {
		return nil, func() {}, "this system has no private directory for the prompt socket"
	}
	if _, err := remote.EnsureMasterDir(base); err != nil {
		return nil, func() {}, "the prompt socket: " + err.Error()
	}
	s, err := askpass.Listen(base)
	if err != nil {
		return nil, func() {}, "the prompt socket: " + err.Error()
	}
	if self != "" {
		s.Program = self // the path as run: a package's link stays, its versioned target goes at an upgrade
	}
	return s, func() { _ = s.Close() }, ""
}

// consoleKeys is the key ladder's side on this machine (design §3.3): the
// agent's keys and ~/.ssh, and on macOS the Keychain door.
func consoleKeys(home string) *app.Keys {
	k := &app.Keys{GOOS: runtime.GOOS, Step: func() login.Step { return login.Ladder(login.AgentKeys(), filepath.Join(home, ".ssh")) }}
	if runtime.GOOS == "darwin" {
		k.Keychain = func(host string) doors.Door { return setup.SSHKeychainDoor(home, host) }
		k.OpenKeychain = func(host, seen string) (string, error) { return setup.AddSSHKeychain(home, host, seen) }
	}
	return k
}

// openHost opens this machine's service for the shell, started when
// needed. It dials no other host: the service reaches each one and sends
// the console what it knows of them. A service that cannot be reached yet
// still opens: the console says why and offers the fix.
func openHost(path string) app.Options {
	c, err := ensureService(path)
	return app.Options{Conn: c, DialErr: err, Local: true,
		Redial: func() (transport.Conn, error) { return ensureService(path) },
		Owner:  func() int { return transport.Owner(path) }}
}

// paneRE is a tmux pane id, as tmux sets TMUX_PANE.
var paneRE = regexp.MustCompile(`^%[0-9]+$`)

// localTmux reads this machine's tmux for the jumps to a host: its prefix
// and version once, the session that holds the console at each jump. A
// read that fails gives "", and the console takes the default.
func localTmux() (prefix, home func() string, version string) {
	read := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		out, err := mux.Tmux{}.Output(ctx, args...)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(out)
	}
	p := read("show-options", "-gv", "prefix")
	// The home is the session of the console's own pane at the jump: it may
	// be renamed since, and without -t tmux names the session another
	// client looks at.
	pane := os.Getenv("TMUX_PANE")
	home = func() string {
		if !paneRE.MatchString(pane) {
			return ""
		}
		return read("display-message", "-p", "-t", pane, "#{session_name}")
	}
	return func() string { return p }, home, strings.TrimPrefix(read("-V"), "tmux ")
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// newService builds the service for this machine, or for a fixture tree
// (no git, nothing written).
func newService(cfg config.Config, root string) *service.Service {
	var git service.GitSource
	if root == "" {
		git = gitSource(cfg)
	}
	s := service.New(cfg, newSampler(cfg, root), git)
	s.Binary = version
	if root != "" {
		s.Host = demo.Host(root)
		// The fixture's panes and pids exist on this machine too.
		s.Actions.Run = func([]string) error { return errors.New("fixtures: nothing runs on this machine") }
		s.TmuxIn = func([]string, string) error { return errors.New("fixtures: nothing runs on this machine") }
		return s
	}
	s.Actions.Run = func(argv []string) error { return actions.Exec(context.Background(), argv) }
	s.StokerServer = sample.StokerServer
	s.MarkMatches = true
	s.ScreenOf = sample.CaptureScreen
	s.StatePath = state.Path()
	s.Spool = spoolPath()
	s.AlertHook = cfg.Hooks.Alert
	s.HistorySources = []string{cfg.History.Source}
	switch cfg.History.Log {
	case "":
		s.HistoryLog = history.DefaultLog()
	case "-":
	default:
		s.HistoryLog = cfg.History.Log
	}
	s.Exe = invokedPath(os.Args[0])
	// A phone paired before ids gets one, so it can register for pushes.
	// stderr is serve.log when the console starts the service.
	if n, skipped, err := setup.UpgradePhoneLines(home(), s.Exe); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: phone lines:", err)
	} else {
		if n > 0 {
			fmt.Fprintf(os.Stderr, "matchblox: upgraded %d phone lines\n", n)
		}
		if skipped > 0 {
			fmt.Fprintf(os.Stderr, "matchblox: left %d phone lines as they are: their matchblox is older than v0.13, whose gate takes no id\n", skipped)
		}
	}
	s.Setup = liveSetup(cfg.Sessions.CompactAt)
	s.Ways = config.WaysPath()
	s.LimitsLog = &limits.Store{Path: filepath.Join(filepath.Dir(s.StatePath), "limits.jsonl")}
	s.ChainsPath = filepath.Join(filepath.Dir(s.StatePath), "chains.json")
	s.Messages.Dir = filepath.Join(filepath.Dir(s.StatePath), "messages")
	s.PeerLog = filepath.Join(filepath.Dir(s.StatePath), "peers.jsonl")
	s.LearnRun = service.RunHeadless
	openStores(s, filepath.Dir(s.StatePath), os.Stderr)
	s.Ships, s.ShipsSoon = shipsSource(cfg, filepath.Dir(s.StatePath))
	s.GHLog = func(ctx context.Context, repo string, job int64) ([]byte, error) {
		return ships.GH(ctx, "api", fmt.Sprintf("repos/%s/actions/jobs/%d/logs", repo, job))
	}
	if home, err := os.UserHomeDir(); err == nil {
		opts := scanOpts(cfg, home)
		s.Find = func(ctx context.Context, roots []string, skip, named map[string]bool) gitscan.Result {
			o := opts
			o.Skip, o.Named = skip, named
			return gitscan.Find(ctx, roots, o)
		}
		s.Missing = opts.Missing
		s.ScanRoots = func(picked []string) []string {
			return gitscan.ScanRoots(home, picked, cfg.Git.Repos, cfg.Git.ScanRoots)
		}
		s.ConsentPath, s.ReposPath = state.ScanPath(), state.ReposPath()
	}
	s.UsedPath = state.UsedPath()
	s.UpdatePath = state.UpdatePath()
	if u, err := selfupdate.New(version, io.Discard); err == nil {
		s.Update = u
	} else {
		fmt.Fprintln(os.Stderr, "matchblox: the update check is off:", err)
	}
	if cfg.Git.CloneRoot != "" {
		s.CloneRoot = service.ExpandHome(cfg.Git.CloneRoot)
	}
	s.GitRemote = cfg.Git.Remote
	wirePush(s, cfg.Push, home(), filepath.Dir(s.StatePath), defaultHostKey)
	key := remote.KeyPath(home())
	s.HostsPath = hosts.Path()
	s.DialHost = func(ctx context.Context, host string) (transport.Conn, error) {
		return remote.Connect(ctx, remote.Target{Host: host, Key: key})
	}
	s.KnownKeys = remote.KnownKeys
	return s
}

// invokedPath is the path matchblox was started by, links kept: Homebrew
// and nix upgrade by repointing a link, and the resolved file never changes.
func invokedPath(arg0 string) string {
	p := arg0
	if !strings.ContainsRune(arg0, filepath.Separator) {
		found, err := exec.LookPath(arg0)
		if err != nil {
			return ""
		}
		p = found
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	return abs
}

// errRestart: serve stopped for a new one, and said why. main exits with
// exitRestart (EX_TEMPFAIL), and the user unit starts serve again only after
// a nonzero exit; exit 0 is a signal or "the service already runs".
var errRestart = errors.New("serve: stopped for a new one")

const exitRestart = 75

func gone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// unitEnv is set on the serve a user unit starts (setup's keep-running
// door). That serve waits for a socket in use instead of leaving with exit
// 0: the unit stays up, and takes over when the other serve stops.
const unitEnv = "MATCHBLOX_UNIT"

// socketWait is how often the unit's serve tries the socket again.
var socketWait = time.Second

// selfPath is the binary this process was started by, as an install replaces it.
var selfPath = func() string { return invokedPath(os.Args[0]) }

// serve runs the service on the socket until a signal, or until the binary
// on disk is installed over (serve runs the new one in its place) or the
// socket removed (the user unit or the next console starts a new one).
//
// mk builds the service once the socket is this serve's: a unit's serve may
// wait long for it, and the state it reads (numbers, holds, the stoker) is
// the other serve's until then.
func serve(path string, exeAt os.FileInfo, mk func() *service.Service) error {
	unit := os.Getenv(unitEnv) != ""
	_ = os.Unsetenv(unitEnv) // what serve starts is not the unit's serve
	again, err := serveOn(path, exeAt, mk, unit)
	if again == "" {
		return err
	}
	// This process becomes the new binary, now that the socket, its lock and
	// the push sender are let go. Under the unit too: its pid stays, so
	// systemd sees no exit and ends no tmux server this serve started.
	env := os.Environ()
	if unit {
		env = append(env, unitEnv+"=1")
	}
	if err := runAgain(again, env); err != nil {
		fmt.Fprintln(os.Stderr, "matchblox: the new binary did not start:", err)
		return errRestart
	}
	return nil
}

// runAgain runs exe in place of this process, with its arguments and env.
// A file that cannot run is never run.
func runAgain(exe string, env []string) error {
	fi, err := os.Stat(exe)
	if err != nil {
		return err
	}
	if fi.IsDir() || fi.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("%s is not executable", exe)
	}
	pprof.StopCPUProfile()
	return execFn(exe, os.Args, env)
}

// serveOn is serve, told whether the unit runs it. A binary installed over
// is again: the binary to run in its place.
func serveOn(path string, exeAt os.FileInfo, mk func() *service.Service, unit bool) (again string, err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	l, err := transport.Listen(path)
	if errors.Is(err, transport.ErrInUse) {
		fmt.Fprintf(os.Stderr, "matchblox: the service already runs on %s (pid %d)\n", path, transport.Owner(path))
		if !unit {
			return "", nil
		}
		fmt.Fprintln(os.Stderr, "matchblox: started by the user unit: waiting to take over")
		for errors.Is(err, transport.ErrInUse) {
			select {
			case <-ctx.Done():
				return "", nil
			case <-time.After(socketWait):
			}
			if filestamp.Changed(exeAt, selfPath()) {
				// The other serve updates in its own place and keeps the socket:
				// waiting on would run this old code for ever.
				fmt.Fprintln(os.Stderr, "matchblox: a newer binary is installed: stopping for the unit to start it")
				return "", errRestart
			}
			l, err = transport.Listen(path)
		}
	}
	if err != nil {
		return "", err
	}
	warnTailscaleSSHGate(os.Stderr)
	s := mk()
	if exeAt != nil && s.Exe != "" {
		s.ExeAt = exeAt // the binary this process runs, not the one on disk now
	}
	if s.Push != nil {
		defer s.Push.Close()
	}
	err = s.Serve(ctx, l)
	switch {
	case errors.Is(err, service.ErrReplaced) && gone(s.Exe):
		// Removed with nothing in its place: uninstalled. A restart would only
		// fail to start, again and again.
		fmt.Fprintln(os.Stderr, "matchblox: stopping, the binary is gone")
		return "", nil
	case errors.Is(err, service.ErrReplaced) && filestamp.Changed(exeAt, s.Exe):
		// Installed over: the binary on disk is not this process's. A console's
		// replace leaves it as it was, and the console starts the next serve.
		fmt.Fprintln(os.Stderr, "matchblox: replaced by a newer binary: starting it")
		return s.Exe, nil
	case errors.Is(err, service.ErrReplaced) || errors.Is(err, service.ErrSocketGone):
		fmt.Fprintln(os.Stderr, "matchblox: stopping,", strings.TrimPrefix(err.Error(), "service: "))
		return "", errRestart
	case errors.Is(err, context.Canceled):
		return "", nil
	}
	return "", err
}

// serveStdio joins stdin and stdout to the local service, starting it if
// needed. Remote mode runs it over SSH; a phone key's gate runs it with
// phone set and the key line's device.
func serveStdio(path string, in io.Reader, out io.Writer, phone bool, device string) error {
	c, err := ensureService(path)
	if err != nil {
		return err
	}
	if phone {
		return phoneRelay(transport.Stdio(in, out), c, device)
	}
	transport.Pipe(noDevice{transport.Stdio(in, out)}, c)
	return nil
}

// noDevice is a laptop key's stream: a hello on it names no paired device,
// so it never passes for a phone the key line did not pair.
type noDevice struct{ transport.Conn }

func (c noDevice) Recv() (proto.Envelope, error) {
	env, err := c.Conn.Recv()
	if err != nil || env.Kind != proto.KindHello {
		return env, err
	}
	var h proto.Hello
	if err := json.Unmarshal(env.Body, &h); err != nil {
		return proto.Envelope{}, fmt.Errorf("a hello: %w", err)
	}
	h.Device = ""
	env.Body, err = json.Marshal(h)
	return env, err
}

// phoneRelay joins a phone to the service as a phone, whatever the phone
// says it is: its first envelope must be a hello, which reaches the service
// with the client phone and the key line's device, never the phone's own.
// The service's own hello goes to the phone at once, since the phone waits
// for it before it says hello. It ends, and closes both, when either side
// ends.
func phoneRelay(phone, service transport.Conn, device string) error {
	var once sync.Once
	stop := func() { once.Do(func() { _ = phone.Close(); _ = service.Close() }) }
	defer stop()
	down := make(chan struct{})
	go func() {
		defer close(down)
		defer stop()
		forward(phone, service)
	}()
	env, err := phone.Recv()
	if err != nil {
		return fmt.Errorf("the phone left before its hello: %w", err)
	}
	if env.Kind != proto.KindHello {
		return fmt.Errorf("a phone's stream starts with a hello, not %q", env.Kind)
	}
	var h proto.Hello
	if err := json.Unmarshal(env.Body, &h); err != nil {
		return fmt.Errorf("the phone's hello: %w", err)
	}
	h.Client = proto.ClientPhone
	h.Device = device
	if err := service.Send(proto.KindHello, env.ID, h); err != nil {
		return err
	}
	forward(service, phone)
	stop()
	<-down
	return nil
}

// forward copies envelopes from src to dst until either fails.
func forward(dst, src transport.Conn) {
	for {
		env, err := src.Recv()
		if err != nil {
			return
		}
		if err := dst.Send(env.Kind, env.ID, env.Body); err != nil {
			return
		}
	}
}

// ensureService connects to the local service, or starts it detached and
// connects within 2 s.
func ensureService(path string) (transport.Conn, error) {
	if c, err := transport.Dial(path, 200*time.Millisecond); err == nil {
		return c, nil
	}
	if err := spawnService(); err != nil {
		return nil, fmt.Errorf("start the service: %w", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := transport.Dial(path, 200*time.Millisecond); err == nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, fmt.Errorf("the service did not start on %s; run `matchblox serve` to see why", path)
}

// spawnService starts `matchblox serve` in its own session, so it keeps
// running when the console and its terminal close.
var spawnService = func() error {
	c, closeLog, err := serviceCmd()
	if err != nil {
		return err
	}
	defer closeLog()
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// serviceCmd is the detached `matchblox serve`. It runs from / so that it
// never holds a worktree open, and writes to serve.log next to the state
// file.
func serviceCmd() (*exec.Cmd, func(), error) {
	// Start it by the path we were started by, so that it watches the link
	// an upgrade repoints.
	exe := invokedPath(os.Args[0])
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return nil, nil, err
		}
	}
	args := []string{"serve"}
	if configArg != "" {
		args = append(args, "--config", configArg)
	}
	c := exec.Command(exe, args...) //nolint:gosec // our own binary
	c.Dir = "/"
	// The service outlives this console: it watches the default tmux server,
	// not the one this console happens to run in.
	c.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=")
	})
	closeLog := func() {}
	logPath := filepath.Join(filepath.Dir(state.Path()), "serve.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err == nil {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil { //nolint:gosec // our own state dir
			c.Stdout, c.Stderr = f, f
			// The child holds its own descriptor; a failed close of ours
			// loses nothing it writes, but say so.
			closeLog = func() {
				if err := f.Close(); err != nil {
					fmt.Fprintln(os.Stderr, "matchblox: serve.log:", err)
				}
			}
		}
	}
	detach(c)
	return c, closeLog, nil
}

// staleAfter is the age at which status treats the state file as left by
// a service that no longer runs.
const staleAfter = 15 * time.Second

func gitSource(cfg config.Config) service.GitSource {
	scanner := &gitscan.Scanner{Git: gitread.Run, Merged: gitscan.GHMerged, Open: gitscan.GHOpen, RecheckIdle: 2 * time.Hour}
	return func(sessionCwds []string) gitscan.Report {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		in := gitscan.Input{
			SessionCwds: sessionCwds,
			ProcessCwds: actions.ProcessCwds(),
			Extra:       cfg.Git.Repos,
			Main:        cfg.Git.Main,
			Remote:      cfg.Git.Remote,
		}
		return scanner.Scan(ctx, in)
	}
}
func shipsSource(cfg config.Config, dir string) (read service.ShipsSource, soon func()) {
	t := &ships.Tracker{Dir: dir, GH: ships.GH, Git: gitread.Run, Remote: cfg.Git.Remote, Deploy: cfg.Ships.Deploy, Targets: cfg.Ships.Targets}
	return func(ctx context.Context, sessions []sample.Session, git *gitscan.Report) ships.Report {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return t.Scan(ctx, ships.Input{Sessions: sessions, Git: git})
	}, t.Soon
}

func newSampler(cfg config.Config, root string) *sample.Sampler {
	if root != "" {
		return demo.Sampler(cfg, root)
	}
	smp := &sample.Sampler{
		Cfg: cfg,
		// Every known agent, installed at the first run or after it, then the
		// others the config adds (#179).
		Agents: setup.Agents(cfg.Agents),
		Rules:  sample.RulesOf(cfg),
	}
	smp.FS, smp.Sys = actions.NewHost(), procfs.Sys{Root: "/sys"}
	smp.Stoker = sample.StokerServer
	smp.Home, _ = os.UserHomeDir()
	smp.GPU, smp.Docker = sample.NvidiaSMI, sample.DockerPS
	smp.Disks = sample.Disks(smp.Home, "/")
	smp.LatencyTarget = cfg.LatencyTarget
	smp.ProcEvery = 5 * cfg.Interval.Duration
	smp.OwnEntries = true
	smp.LimitsDir = filepath.Dir(state.Path())
	smp.CodexSeenFile = filepath.Join(smp.LimitsDir, "codex-seen.json")
	if cfg.Limits.CursorUsage {
		smp.CursorUsage = cursorUsage(runtime.GOOS)
	}
	return smp
}

// cursorUsage reads Cursor's plan usage every 5 minutes. The default login
// tries auth files on every OS (~/.config/cursor/auth.json, ~/.cursor/auth.json);
// on darwin, the Keychain item cursor-access-token is a fallback. An account's
// token is only in the auth.json of its folder. A token is read for each call
// and sent to Cursor's API only.
func cursorUsage(goos string) *limits.CursorUsages {
	client := &http.Client{Timeout: 10 * time.Second}
	var keychain limits.TokenSource
	if goos == "darwin" {
		keychain = func(ctx context.Context) (string, error) {
			out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", "cursor-access-token", "-w").Output()
			return strings.TrimSpace(string(out)), keychainErr(err)
		}
	}
	home, _ := os.UserHomeDir()
	return &limits.CursorUsages{
		Every:   5 * time.Minute,
		Default: limits.DefaultCursorSources(home, goos, keychain),
		File:    limits.FileToken,
		Fetch: func(ctx context.Context, token string) ([]byte, error) {
			return limits.FetchCursorUsage(ctx, client, limits.CursorAPI, token)
		},
	}
}

// keychainNotFound is the exit status of security find-generic-password
// when the Keychain has no such item.
const keychainNotFound = 44

// keychainErr is a failed Keychain read as limits.CursorUsages reads it: no
// such item is a missing login, os.ErrNotExist; a denied or failed read is
// any other error.
func keychainErr(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == keychainNotFound {
		return fmt.Errorf("keychain: %w", os.ErrNotExist)
	}
	return err
}

// stokerPaneGone warns of a config that still names the stoker's pane.
const stokerPaneGone = "config: [stoker] pane is ignored: matchblox starts the stoker agent itself, on its own tmux server ([stoker] agent, default claude). Remove the line."

// warnTailscaleSSHGate tells builders when Tailscale SSH bypasses the gate
// on MagicDNS/:22. Probe failure is silence.
func warnTailscaleSSHGate(w io.Writer) {
	if setup.TailscaleSSHOn() {
		_, _ = fmt.Fprintln(w, "matchblox:", setup.TailscaleGateMessage)
	}
}

// status prints the service's state. Without a service it uses a fresh
// state file, and else samples on its own: two samples a second apart so
// rates are real, and one git scan.
func status(w io.Writer, path string, cfg config.Config, root string, text bool) error {
	warn := io.Writer(os.Stderr) // JSON on stdout stays JSON
	if text {
		warn = w
	}
	if cfg.Stoker.PaneSet {
		_, _ = fmt.Fprintln(warn, stokerPaneGone)
	}
	warnTailscaleSSHGate(warn)
	doc, ok := state.Doc{}, false
	maxAge := max(staleAfter, 3*cfg.Interval.Duration)
	if root == "" {
		doc, ok = fromService(path, maxAge)
	}
	if !ok && root == "" {
		if d, err := state.Read(state.Path()); err == nil && time.Since(d.At) <= maxAge {
			doc, ok = d, true
		}
	}
	if !ok {
		smp := newSampler(cfg, root)
		smp.ProcEvery = 0
		smp.CodexSeenReadOnly = true // the service keeps the file
		smp.Sample()
		time.Sleep(time.Second)
		doc = state.Doc{Snapshot: smp.Sample()}
		if root == "" {
			var cwds []string
			for _, s := range doc.Sessions {
				cwds = append(cwds, s.Cwd)
			}
			r := gitSource(cfg)(cwds)
			doc.Git = &r
		}
		doc.Recommendations = advice.Build(doc.Snapshot, doc.Git)
	}
	if text {
		_, err := fmt.Fprint(w, app.Summary(doc))
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// fromService reads the first snapshot from a running service. A snapshot
// older than maxAge means its sample loop is stuck: not current.
func fromService(path string, maxAge time.Duration) (state.Doc, bool) {
	c, err := transport.Dial(path, 200*time.Millisecond)
	if err != nil {
		return state.Doc{}, false
	}
	defer c.Close()
	timer := time.AfterFunc(3*time.Second, func() { c.Close() })
	defer timer.Stop()
	if c.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Binary: version, Reads: []string{proto.ReadReview}}) != nil {
		return state.Doc{}, false
	}
	for {
		env, err := c.Recv()
		if err != nil {
			return state.Doc{}, false
		}
		switch env.Kind {
		case proto.KindHello:
			var h proto.Hello
			if json.Unmarshal(env.Body, &h) != nil || h.Version != proto.Version {
				return state.Doc{}, false
			}
		case proto.KindSnapshot:
			var st proto.State
			if json.Unmarshal(env.Body, &st) != nil || time.Since(st.At) > maxAge {
				return state.Doc{}, false
			}
			return st.Doc, true
		}
	}
}

// openStores opens the stores kept in dir. One that does not open is off,
// and the service runs without it. They open only here, so a file that does
// not parse also says to restart once it is moved away.
func openStores(s *service.Service, dir string, stderr io.Writer) {
	if st, err := stoker.Open(dir); err == nil {
		s.Stoker = st
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the stoker is off:", err)
		s.StoreOff("stoker", err)
	}
	if h, err := holds.Open(dir); err == nil {
		s.Holds = h
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: parking is off:", err)
		s.StoreOff("holds", err)
	}
	// Before wirePush: Open moves an old build's numbers out of push's file.
	if n, err := numbers.Open(dir); err == nil {
		s.Numbers = n
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: session numbers are off:", err)
		s.StoreOff("alt-numbers", err)
	}
	if r, err := recovery.Open(dir); err == nil {
		s.Recovery = r
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the recovery record is off:", err)
		s.StoreOff("recover", err)
	}
	if k, err := service.OpenKills(dir); err == nil {
		s.Kills = k
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the memory kill log is off:", err)
		s.StoreOff("memkills", err)
	}
	if o, err := service.OpenMemOff(dir); err == nil {
		s.MemOff = o
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the memory recover switches are off:", err)
		s.StoreOff("memrecover-off", err)
	}
	if u, err := engage.Open(dir); err == nil {
		s.Use = u
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the order by use is off:", err)
		s.StoreOff("engage", err)
	}
	if p, err := place.Open(dir); err == nil {
		s.Place = p
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the order by hand is off:", err)
		s.StoreOff("place", err)
	}
	if q, err := mergeq.Open(dir); err == nil {
		s.MergeQ = q
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: the merge queue is off:", err)
		s.StoreOff("mergeq", err)
	}
	if g, err := segments.Open(dir); err == nil {
		s.Segments = g
	} else {
		err = restartAfter(err)
		_, _ = fmt.Fprintln(stderr, "matchblox: session names follow the agents:", err)
		s.StoreOff("segments", err)
	}
}

func restartAfter(err error) error {
	var broken *statefile.BrokenError
	if errors.As(err, &broken) {
		return restartError{err}
	}
	return err
}

type restartError struct{ error }

func (e restartError) Error() string { return e.error.Error() + " Then restart the service." }
func (e restartError) Unwrap() error { return e.error }
