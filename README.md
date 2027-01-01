<picture>
  <source media="(prefers-color-scheme: dark)" srcset="www/assets/matchblox-mark-dark.svg">
  <img alt="matchblox" src="www/assets/matchblox-mark-light.svg" width="72">
</picture>

# matchblox

**Light an idea. Keep it burning.**

[![CI](https://github.com/blox-eng/matchblox/actions/workflows/ci.yml/badge.svg)](https://github.com/blox-eng/matchblox/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](https://go.dev/dl/)
[![License: MIT](https://img.shields.io/badge/license-MIT-black.svg)](LICENSE)

<p>
<img src="www/demo/replay-desk.svg" width="74%" alt="The matchblox console on a desk, on a demo machine: the list of every match beside the chat of the chosen one. A tap opens the chat of flint-auth, a digit marks an answer from the agent's own options, the same digit sends it, and flint-auth moves into WORKING. g opens the room of the chain login">
<img src="www/demo/replay-phone.svg" width="24%" alt="The same console on a phone: the list first, a tap opens a chat, and the back mark goes back to the list. An answer marked and sent from the chat, and the room of one chain">
</p>

<p>
<img src="www/demo/stoker.svg" width="32%" alt="The stoker takes orders, on a phone on a demo machine: every quiet session says why, n asks how to run tonight with the gos you give, at 03:12 it works its own plan with a release waiting for your y and a trigger fired, the card in the morning, a new order by day, and the ways file">
</p>

One terminal console for every AI coding agent you run in tmux. It shows
which agent needs you, what loads the machine, the state of every git
checkout, and the one safe action that resolves each thing. It works on the
host, over SSH, and from a phone.

matchblox is the tmux control plane for agents — not another IDE.

Works with Claude Code, Codex, OpenCode, Grok Build (formerly Cursor), and any agent in tmux.

Measured on Linux (ws-1, 6.17.0-29-generic x86_64, 2026-11-24): idle
`matchblox serve` about 31 MiB RSS, local console about 25 MiB RSS
(`scripts/measure-footprint.sh`, socket owner). Machine in the console
names the same footprint.

**Docs: [docs.matchblox.com](https://docs.matchblox.com)**

**On your phone:** [Matchblox Pocket](https://testflight.apple.com/join/t2rtbjHz)
runs the console on iPhone and iPad — pair with one scan, get a buzz when a
session needs you, and answer from anywhere. In beta on TestFlight.


## Quick start

1. Install — with the script, Go, or Homebrew:

   ```sh
   curl -fsSL https://matchblox.sh | sh
   ```

   Read the script first at [matchblox.sh](https://matchblox.sh/install.sh).
   You get the release binary for your machine, its checksum checked and,
   with `gh` logged in, proof that CI built it from this repository. With
   Go, the same version builds from source:

   ```sh
   go install github.com/blox-eng/matchblox/cmd/matchblox@latest
   ```

   With Homebrew, on macOS or Linux:

   ```sh
   brew install blox-eng/tap/matchblox
   ```

   matchblox looks for a new release once a day and offers it as a setup step.
   `[update] mode` makes it install by itself, or never look: see
   [Update](https://docs.matchblox.com/config/#update).

2. Run `matchblox` outside tmux (the script starts it for you). Answer
   "Where do your agents run?", then open the setup steps (`! 1 setup` in the list's foot):
   tmux, the queue hooks, the way back.

3. In another terminal, start your agents in tmux, for example
   `tmux new -s app claude`. When an
   agent needs you, it goes into `NEEDS YOU`. In tmux, at 100 columns or
   more, the window is four panes: a header, the list, the agent's own
   pane, and a bar. Type in the agent, and `ctrl+q` flips the keys between
   the list and the agent. Under 100 columns the list sits beside the
   agent. `Ctrl+O` jumps fully into the pane, and `prefix m` comes back.

The full walk is [Get started](https://docs.matchblox.com/start/).

## What it shows

- **Every agent, one chat**: the list at the left puts each match in a
  group, `NEEDS YOU`, `SHIP`, `WORKING`, `IN BACKGROUND`, `QUIET` or `HELD`, with what needs you on
  top. A `✓` is a turn that ended. The header counts what needs you: `● 3 need you`. A match for each:
  `╿` struck when it needs you, `✦` burning while it works, `╵` burnt out
  at rest. Its row says what it asks, its pull request and its chain.
- **The agent beside the list**: in tmux, the right side is the agent's own
  pane. Typing there is typing into the agent, with its `/commands`,
  `@files` and menus. `↑↓` show each agent as you pass, `Enter` goes in, and `ctrl+q`
  flips the keys between the list and the agent. At 100 columns or more, in the home session, the window is four panes: a header, the list, the agent, and a bar. `?` opens the keys, `,` opens Machine, `t` opens a shell under the agent, and `D` reviews the change. `g` tiles up to
  4 of a chain's agents in the agent seat, and `G` opens the chain's room. The header and the bar stay. Under 100 columns, and on Pocket, the sidebar stays.
- **The chat**: where there is no tmux (the demo, or a console outside its
  home session), the chosen session's conversation and the options of its
  question, beside the list. Type in its line and `Enter` sends it. A
  paste goes in as one piece. A busy agent that takes no typed text gets
  the message when its turn ends. A digit marks an answer to the agent's
  menu, a permission prompt or a question, and the same digit sends it. `p` merges a pull
  request that waits for your merge, after a typed `y`. `g` shows one
  chain, and `s` one host.
- **Hosts**: `s` shows the next host, then all hosts. A host you hide
  leaves only all hosts: `s` still reaches it, and `h` shows it again.
- **Go straight in**: `Ctrl+O` goes into the agent's own tmux pane, on
  this host or another, and moves only your screen. `ctrl+a m` (your tmux
  prefix, then `m`) comes back, to the chat you left.
- **Switch the agent, keep the seat**: `A` runs another agent in the same
  pane (Claude Code, Codex, OpenCode or Grok Build) with the session's name,
  directory and pull request, on the account you last started that agent
  on, else on `default`. The new agent gets saved handover evidence and a
  guide to its workspace and neighboring matches. Codex launches include
  workspace trust and workspace-write network access.
  On a Claude Code session with another account, `A` opens on that choice:
  the same conversation goes on there, with nothing copied. A switch that
  cannot work says what to do before anything stops. `matchblox switch`
  does both from the shell.
- **Get your agents back after tmux dies**: while your agents run, the
  service records each one's conversation, tmux session, folder, branch
  and server. When the server dies, `matchblox recover` lists them, and
  `matchblox recover --all` reopens each conversation in its folder,
  waiting for you, with no duplicates.
- **More than one sign-in**: `N` starts Claude Code, Codex or Grok Build on an
  account, a folder beside your default sign-in, or makes a new one: like
  your default, an empty one, or a copy of it that is cloned and its own,
  and a start says what stays shared with the default. You
  finish the sign-in in the session. **accounts** on Machine lists them with
  the login each one holds and signs them in again. The accounts of an
  agent share one history, so each one resumes any conversation; a login is
  never shared. Each start brings the default's MCP servers to its account; their sign-ins come when you ask, with `c` in **accounts**. `N` opens on the agent and the
  account you last started. Grok Build accounts run on macOS only for now.
  [Accounts](https://docs.matchblox.com/agents/#accounts).
- **Start where you work**: `N` starts an agent in a tmux session of its
  own. Its `where` offers your repositories: after one yes, matchblox finds
  the Git checkouts in your home folder, on this host only, and keeps the
  list fresh, and says which folders it skipped. `matchblox scan` does it
  from the shell. The list shows each repo with its worktrees and `N live`,
  the ones in use first. Paste a git URL in `where` and N clones it, then
  starts the agent there.
- **Ships on their rows**: every pull request your sessions drive, from
  CI to live, said in words. One that waits for your merge
  merges with `p` and a typed `y`.
- **A night**: press `n` before you sleep. Each session that fills its
  context compacts itself and leaves one line on how to continue.
- **Orders for the stoker**: matchblox starts the stoker agent you choose
  out of sight, on a tmux server of its own. Say in your own words how to
  run the night ("merge them on green") and turn on the gos
  you give. It starts at once, keeps its own plan, follows [your ways
  file](https://docs.matchblox.com/ways/) and logs every step on a card.
  A merge, release or deploy you did not give waits on the card for your
  `y`, and what the stoker would wait for, matchblox fires itself.
- **Read from the screen's shape**: on a phone the list and the chat take
  turns; on a wider screen the chat is beside the list.
- **Machine**, the second tab: usage, **machine health**, **detached busy
  loops**, the stoker, **git** worktrees that are safe to remove, 24 hours
  of **history** and the tmux panes. The list's foot keeps the
  **tips** with their exact command.

More in [The console](https://docs.matchblox.com/console/).

## Keys

| Key | What it does |
|---|---|
Without tmux (the drawn chat, as in the demo), the keys go to the chat's
line or to the list. `Esc` moves them to the list, and `Enter` there moves
them back. On a desk in tmux there is no line: the keys go to the list or
to the agent's own pane, and `ctrl+q` flips them.

| Key | What it does |
|---|---|
| `Enter` | In the line, sends the text to the chosen session. In the list, goes back to the line. With the agent beside the list, shows the chosen agent and gives it the keys. |
| `↑`, `↓` | Chooses the session above or below. |
| A digit, 1 to 9 | In the drawn chat, with the line empty, marks an option of the chosen session's question. The same digit again sends it. |
| `Ctrl+O` | Goes into the chosen agent's pane. In tmux, `ctrl+q` flips the keys between the list and the agent's pane. |
| `p` | In the list, merges the pull request that waits for your merge. It runs only after a typed `y`. |
| `x` | In the list, kills the match. It runs only after a typed `y`. |
| `y` | In the list, gives the go a stoker step waits for. |
| `c` | In the list, copies what the agent said last. |
| `m` | In the list, opens the session's menu. |
| `g` | In the list, shows only the chain of the chosen session. `Esc` shows all. With the agent beside the list, it shows the chain's agents side by side, and `G` opens the chain's room. |
| `s` | In the list, shows the next host, then all hosts. |
| `N` | In the list, starts a new session: where, the agent, its account and a first message (none on a new account). |
| `A` | In the list, switches the chosen session to another agent, or a Claude Code session to another account, in the same pane. |
| `Tab` | On the sidebar, goes to Machine, or back. On the desk, it does nothing: `,` opens Machine. |
| `?` | On the desk, and on Pocket's belt, opens the keys over the list. |
| `,` | On the desk, and on Pocket's belt, opens Machine over the list. In the agent's pane, it types. |
| `t` | On the desk, and on Pocket's belt, opens a shell under the agent. In the agent's pane, it types. |
| `D` | On the desk, and on Pocket's belt, opens the review of the change in the agent seat. |
| `/` | In the list, searches it. |
| `f`, `n` | In the list, the stoker on or off; a night that ends in the morning. |
| `Ctrl+C` | Quits. The service keeps running. |

Every key: [Keys](https://docs.matchblox.com/keys/).

## From a phone

Set the startup snippet of your SSH app (Termius, for example) to
`matchblox`, or run `ssh -t ws-1 matchblox`. The list is the first
screen. Tap a row to open its chat, and `◂` to come back. With the agent
beside the list, a tap shows the agent full screen. Tap an option of
its question to mark it, and tap it again to send it. `m` in the list
opens the session's menu. In Matchblox Pocket a long-press opens it too,
and the keys of the chosen session are on the key belt's Board layout.
Tap `◂ matchblox` in the tmux status line (with `set -g mouse on`) to
come back from a pane, or press `prefix m`. See
[The phone](https://docs.matchblox.com/phone/).

## Safety

Read-only by default. Every action shows its exact command before it runs.
A destructive action needs its key (`x` kills, `p` merges) and then a typed
`y`, and checks its facts
again just before it runs. See [Safety](https://docs.matchblox.com/safety/)
and [SECURITY.md](SECURITY.md).

## Config

matchblox works without a config. The first run writes
`~/.config/matchblox/config.toml` with goals for this machine and the agents
it finds. Every known agent (Claude Code, Codex, OpenCode, Grok Build, Gemini,
aider, crush, qwen) is a session wherever it is installed; `agents` adds
others. Every key is in [config.example.toml](config.example.toml) and on
[Config](https://docs.matchblox.com/config/).

## Built on tmux

matchblox stands on [tmux](https://github.com/tmux/tmux), and takes its
model from it: a server that keeps running, and clients that attach from
any terminal. See [tmux, the engine](https://docs.matchblox.com/tmux/).

## Help

Questions: [Discord](https://discord.gg/tYxBUpGfX3). Bugs and ideas:
[GitHub issues](https://github.com/blox-eng/matchblox/issues).

## Design

[DESIGN.md](DESIGN.md) is how matchblox looks, moves and speaks: the match,
colour, motion, layout and copy. [design/](design/) holds the specs and plans.
[CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) ·
[CHANGELOG.md](CHANGELOG.md)

*Light the match. Keep it burning.*

[matchblox.com](https://matchblox.com) · MIT · From [Blox Engineering](https://bloxng.com)
