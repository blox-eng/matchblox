# Agents

matchblox finds every agent that runs in a tmux pane. Start each agent in
a tmux session. Each command gives the console row under it.

**Claude Code**

```sh
tmux new -s app claude
```
```
✦ busy         app        app:1.1   ██████░░░░  62%
```

**Codex**

```sh
tmux new -s api codex
```
```
╿ asks   1m    api        api:1.1   █████░░░░░  55%   ❋ you@example.com · Plus
```

**OpenCode**

```sh
tmux new -s web opencode
```
```
✦ busy         web        web:1.1   ███░░░░░░░  32%   ▣ API key
```

OpenCode tells matchblox its state through a plugin. The setup step "Add
the OpenCode plugin" writes `matchblox.ts` into OpenCode's global plugin
folder: `~/.config/opencode/plugins/`, or `$XDG_CONFIG_HOME/opencode/plugins/`.
Each OpenCode then writes its state to
`~/.local/state/matchblox/opencode/<pid>.json`: it works, it retries, or a
permission or a question waits for your answer. Without the plugin, matchblox reads
its pane. Delete the file to stop it.

**Grok Build (formerly Cursor)**

```sh
tmux new -s app agent
```
```
╿ asks   1m    app        app:1.1   █░░░░░░░░░   6%   ⬢ you@example.com · Acme
```

Cursor's CLI counts whether you start it as `agent` or `cursor-agent`.
matchblox starts it with `--trust`, so its first turn does not wait on
the trust prompt; Grok Build
then trusts the workspace's own config (its rules and MCP servers)
without asking. A folder just cloned from a git URL is not one you
chose: there Grok Build asks first. A checkout already there is trusted.

**Any other agent**, for example aider

```sh
tmux new -s docs aider
```
```
╿ done   4m    docs       docs:1.1        —
```

matchblox knows claude, codex, opencode, gemini, cursor-agent, aider,
crush and qwen. Each one is a session wherever it is installed, before
matchblox's first run or after it. Add any other agent to `agents` in the
[config](config.md) by its command. The Codex app's `codex app-server`
processes are no session.

An agent that keeps no name of its own (all but Claude Code) is named as
its tmux window, which `r` renames, or as its tmux session while tmux names
the window after the command.

## A match knows its surroundings

A match is an agent session. Every session that matchblox starts through
`new` or `switch` receives a private environment brief. The brief identifies
its workspace and explains how to find current peer state with
`matchblox sessions --json` and `matchblox peek <who> --json`.
It tells the match to check for overlapping work in a shared checkout.
The brief grants no control over other matches. The existing service guards
still apply.

`MATCHBLOX_CONTEXT` points to the brief. A `handover.md` task record sits
beside it. The match receives instructions to keep that record current at
meaningful milestones. After compaction, it can read the same files again.
Claude Code, Codex and Grok Build receive access to their own context directory.
OpenCode uses its configured external-directory permissions for record edits.
An empty task or a sign-in-only launch starts no model task.

Files live under `matches/` beside the service's state file, normally
`~/.local/state/matchblox/`. Each launch has its own private directory.
Directories use mode 0700 and files use mode 0600. Context stays on the host.
The handover preview goes only to the console or CLI that requests it.
matchblox retains these files across restarts and does not delete them
automatically. Repository and account-wide instruction files stay unchanged.

Launch adapters use Claude Code's appended system instructions, Codex's
additional developer instructions, a Grok Build plugin rule, and OpenCode's
inline instruction-file configuration. Existing user task text stays intact.
Existing OpenCode inline settings and Codex developer instructions remain
part of the launch configuration.

### Chains

Two matches on one host can chain, and then hear each other's news. They can
work in one repo, in two repos, or in a folder that is in no repo. A match
that works in a repo with another hears of it once, between its steps:

```text
[matchblox] api also works in matchblox, on feat/send.
  To hear from it, run: matchblox chain api
```

It hears of that pair again only after one of them changes branch.
`[chains] notice = false` in the [config](config.md#chains) turns the line
off. No line tells a match of an agent in another repo. To chain across
repos, find the name in `matchblox sessions`, which names the repo of each
agent (`in web`), and run `matchblox chain <who>`.

A chain is a team: every match in it hears every other. One command joins.

- `matchblox chain <who>` joins the chain of `<who>` at once. When `<who>`
  is in no chain, the two form one, named after the match that ran the
  command. `<who>` is a name or a pane, as in `matchblox peek`, or a chain's
  name: `matchblox chain hearth` joins hearth. A name that is both a
  chain's and a match's joins the chain. The answer reads `joined hearth: 3
  matches. To leave it, run: matchblox unchain hearth`. Each mate hears
  `[matchblox] <name> joined the chain` at its next step.
- When `<who>` is in two or more chains, matchblox picks none. It answers
  with one command per chain:

  ```
  web-cart is in 2 chains. Run one:
    matchblox chain hearth
    matchblox chain web
  ```

- `matchblox chain` lists each chain of the match, with the repo of each
  mate. `--json` prints `chains`, each with its `name` and its `members`
  (`name`, `pane` and `repo`).
- `matchblox unchain` leaves the match's only chain. `matchblox unchain
  <chain>` leaves that chain, and `--all` leaves every chain. In two chains,
  a bare `unchain` lists the three commands instead.
- `matchblox chain --off` leaves every chain and takes no chains and no
  notices. Nobody can join it then: `<who> is off: it takes no chains. It
  can run: matchblox chain --on`. `--on` takes them again.

A match may be in several chains. Each chain hears only itself: a match in
hearth and web passes nothing from one to the other. A chain keeps its name
when the match that started it leaves. A clash among the chains of a host
adds `-2`, `-3`. A chain of one ends. The stoker joins no chain.

Only the person renames a chain: `matchblox chain rename hearth home`, in a
shell. An agent's pane is refused. A name another chain has is refused,
and so is a name that is not letters, digits, dashes and underscores.
Each match of the chain hears `[matchblox] the owner renamed your chain
hearth to home. To leave it, run: matchblox unchain home`. The console, the
phone and the stoker show the new name.

Every match of a chain is on one host. A match stays in its chain when it
moves to another repo. While its pane lives but shows no agent, it stays,
`not seen` since its first miss. It leaves when its pane closes, when it
runs `matchblox unchain`, when it turns chains off, or when the person at
the console takes it out. The match taken out hears `[matchblox] the owner
took you out of hearth`, and can join again with one command. A sample that
could not read the panes changes nothing.

A `/clear` starts a new conversation in the same pane, and the chain keeps
it. Its next step starts with one line: `[matchblox] you are chained with
api, docs. To leave, run: matchblox unchain`. A `matchblox switch` keeps the
chain too: the new agent takes the match's place and its news, and hears
the same line.

Chain-mates hear each other's commits, branch changes, finishes, waits for
the person and messages. The hook prints what is new under
`[matchblox] since your last turn:`. A line from a chain-mate in another repo
ends with the repo: `web-cart committed 1 file in api.go (in web)`, or
`(in no repo matchblox knows)`: a folder outside every repo matchblox scans.
Two repos with one name are told apart by their parent folder: `(in work/api)`. A
match in no repo hears its chain-mates' commits, and posts
none of its own: matchblox reads commits from a worktree. Several commits of one match are one line: `api committed 4 times, last "fix
the token check"`. A match keeps at most 20 lines of news. Past
that the oldest go, and a line counts them. News never pushes out a message. The hook never makes the agent
wait: when the service does not answer in 30 ms, it prints nothing, and the
news waits for the next time. A tool call inside a subagent hears nothing:
the news waits for the match's own.

`matchblox send <who> "<text>"` from a match reaches every match on this host
whose repository has the same GitHub owner. It needs no chain. A match whose
agent can hear no message, such as OpenCode, refuses it at once. A match of
another owner, or one in no GitHub repository, needs one: the send fails with
the reason and the command that helps: `matchblox chain <who>`. The owner is the one in the
repository's `origin`. The line carries the tag `[from <name> <pane>]`, which
matchblox writes from the pane it found itself.

A message has up to 32,000 characters, with line breaks. `matchblox send
<who> -` reads it from standard input, without the line break at its end. One line of up to 400 characters
arrives whole. A longer one arrives as its start and a command:

```text
[from api %36] <the first 200 characters>… · 3,214 characters · matchblox read m7f3abc shows it all
```

`matchblox read <id>` prints a message whole, to its receiver, its sender and
you. Anyone else hears `no message has this id`. The sender hears of the
first read. This stops a mistake, not a hostile agent: an agent runs as your
own user, and can open matchblox's files. A message goes 14 days after it was
read, or once both its matches are gone.

`matchblox chat <who>` shows a message as an entry of its own, with its sender
and its whole text, not as your words. With `--json` its kind is `message`. An
app that does not draw one yet shows the line the match got. A message that a Claude Code match heard between
its steps is not in its chat: only one typed into its prompt is.

A send works like an inbox: the mate's state never refuses it. A mate at
rest with an empty prompt gets the line typed, and the sender hears `sent`.
That holds while the mate waits for your answer in plain text too: the line
wakes it. Any other mate keeps the line, and the sender hears why it waits:
`queued for web-cart: it asks a question now. It gets the line at its next
rest.` A question menu or a permission prompt holds the line, as text typed
there would answer it; so do a park, a draft, copy mode and work in
progress. So does a person: a key typed in the mate's pane in the last two
minutes keeps the line out of the prompt (`a person types in it`). None
refuses it. At the mate's next rest with an empty prompt
the line is typed, one a sample; a Claude Code mate that takes a step first
hears it then. A line waits as long as the mate's pane lives. Once a line
that waited lands, its sender hears, at its next step, `[matchblox]
web-cart got your line (typed 14:02)` or `(heard 14:02)`. A line sent at
once gets no second notice.

A mate whose tmux server stopped stays in its chain and waits for
`matchblox recover`. `matchblox send kindle-web "<text>"` still reaches it
by its name. The line waits in its inbox, and the sender hears
`kindle-web waits for recover: your line waits in its inbox (1 now)`. The
line arrives after recover reopens the match, also when the service
restarted in between. When the recovery record
forgets the match first, its mates hear `kindle-web left the chain`.

Two matches may answer each other as often as they need. A match holds up to
100 messages that wait: its agent has not heard them yet. One that was typed or
heard no longer counts, also when nobody ran `matchblox read` for its whole
text. The next is refused: `not sent: web-cart has
100 unread messages. Send again once it has read them.` A match that works
hears up to 9,000 characters at each step, the oldest messages first, and the
rest at its next steps. The sender of each hears `got your line` only once the
match heard that one. No message is dropped
in silence. When one that waited may no longer go, its sender hears why, such
as `web-cart did not get your line: it is gone`.

`[chains] send = "chain"` in the [config](config.md#chains) lets a match reach
its chain only, and `"off"` no one. `matchblox chain --off` in a match takes no
messages.

A send from a terminal, a tmux pane or the console goes as before. A send
from a process with neither a pane nor a terminal (a cron job, a service, a
`setsid` or `nohup` process) is refused with `not sent: matchblox cannot
tell who sends this. Send from a terminal, a tmux pane or the console.` An
answer or a pick from one is refused with `not answered: matchblox cannot
tell who answers this. Answer from a terminal, a tmux pane or the
console.` On systems where the service cannot read who is on
its socket, every send, answer and pick from the command line is refused,
the console's still go, and no hook hears news. A send from a match the
stoker drives goes as a stoker step: it counts and drives as the stoker's
own, and the rules above do not apply.

A message gives no control over the match that gets it. It answers no question
and no permission prompt, and every service guard still applies.

A chain can have a stoker of its own. You talk to the chain, and its stoker
answers: the talk line of the chain's room (`g` on a session of the chain),
or `matchblox stoker order <chain> "<text>"` from a shell. That stoker drives
the matches of its chain only. `F` on a member of a chain with no stoker
starts one, and so does `matchblox stoker new --chain <who>`. See
[A family of stokers](stoker.md#a-family-of-stokers).

What each agent gets:

- **Claude Code** hears the news at the start of a turn and after each tool
  call. A message typed at rest wakes it.
- **Codex** runs no matchblox hook, so it hears no news and no notice. A
  message is typed into its prompt at rest; one sent while it works is
  typed once it rests.

A line is typed one time. matchblox types none into a session whose turn
runs, also when the turn began seconds ago. A line that does not show in
the prompt, or whose Enter does not go, stays where it is: it is not typed
again, and no other line is typed there. The sender hears `waits for
<who>: its prompt did not take the line yet. You hear when it goes.`

While the session rests, matchblox reads its transcript and its prompt
three times, five seconds apart. A line that the session took is done. A
prompt that holds the line, and nothing more, gets its Enter. Words that a
person added keep the Enter away. After the third time the sender hears
`<who> may not have your line: its prompt did not take it. Read its
answer, or send the line again.` The line may still be in the prompt, so
no line is typed there until a turn ran in that session, or until a
prompt that showed the line reads empty. A sender whose line queues behind
it hears `It gets the line after its next turn.` A session with no
transcript to read counts as having taken a line that was in its prompt
once a turn ran and the prompt is empty. A restart of the
service forgets such a line: it stays in the prompt, and no note comes.

The peer log has a row for each send, also for one that is refused, with
the reason.
- **OpenCode** can chain and shows on the fuse, but takes no typed line: a
  typed line can send its draft. It hears no news either, so a send to it is
  refused at once and nothing is kept: `not sent, and not kept: oc runs
  opencode, which takes no messages from other agents yet`. The same goes for
  every agent not in this list, such as Gemini.
- **Grok Build** hears the news when its session starts and after each tool
  call. It hears nothing when a prompt is sent: that hook cannot add text to
  the turn. matchblox types nothing into it, so a message to it waits for its
  next tool call: `queued for <who>: it takes no typed lines. It hears the
  line at its next step.`

## Codex launch settings

Both `matchblox new --agent codex` and `matchblox switch api --agent codex`
set `projects.<workspace>.trust_level="trusted"` and
`sandbox_workspace_write.network_access=true` for that invocation.
The workspace path resolves through symlinks. New worktrees use their own
path. A folder that `new` just cloned gets no trust setting: Codex asks, as
Grok Build does. The selected account supplies its configuration and credentials.

matchblox preserves the sandbox mode and command approval policy. Network
access applies when the selected sandbox is `workspace-write`.
Codex 0.172's TUI drops the first prompt while an HTTP MCP server is
connecting, so the pane sits idle and Enter queues. A start or a switch
therefore disables each HTTP `mcp_servers` entry for that invocation
(`-c mcp_servers.<name>.enabled=false`). Stdio servers stay as they are. It
does not write that to the account's configuration. Codex still starts its
built-in `codex_apps` server. Run Codex outside matchblox when a session
must use those HTTP servers.
Codex runs a launch with `-c` settings in embedded mode, without its shared
background server, and shows a startup warning that says so.
An explicit untrusted project setting stops the launch with the config path
to review. An unreadable or invalid Codex configuration also stops the launch
before the current agent is replaced. matchblox never writes these settings
to the account's configuration or bypasses hook trust.

## Claude Code folder trust

Claude Code has no flag that trusts a folder: it keeps your answer in
`projects.<folder>.hasTrustDialogAccepted` of the account's `.claude.json`.
When you start or switch a session to Claude Code, matchblox records that
answer for the folder you chose, on the account the session runs on, before
Claude Code starts. The folder is the repository's main checkout, so its
worktrees are covered too. This trust stays until you remove it from that file.

matchblox also records it for `matches/` in its own state folder, which holds
the brief each session reads.

Claude Code still asks about:

- a repository that `new` just cloned
- your home folder and those above it
- a folder that another user owns, or that every user can write to
- a folder where an agent, a process with no pane or terminal, or the console
  of another machine started the session, or a rule's match runs

A switch to Claude Code keeps to the same list, and to the project the session
runs in. When the session ran another agent and matchblox has no word that you
chose its folder, Claude Code asks once. A start or a switch that fails takes
the trust back. A new pane that an agent opens looks like yours, so a start
there counts as yours.

Trust is not permission: matchblox changes no permission mode, and Claude Code
asks before a command as it did.

## Handover evidence

A switch that continues captures the outgoing match's task record,
the conversation from a verified Claude Code or Codex transcript, the last
sampled reply, pending question, available pane text, and Git status, recent
commits and diff statistics. Grok Build and OpenCode use their managed task
records and pane evidence when no verified transcript path is available.

The conversation excerpt keeps your first prompt, which usually states the
goal, the last three replies, and then as many of your latest prompts as fit
in 48,000 bytes. A marker counts the messages it leaves out. A long prompt
keeps its start and its end, where the instruction after a pasted log sits.
A prompt over 1 MB, such as one with a large pasted image, shows as
`[a prompt too large to read]`. Tool output, skill text, compaction
summaries, subagent notifications, interrupt markers, shell output and
subagent rows never enter it. A slash command keeps its arguments, and a
setting command such as `/model opus` never counts as the goal. Each turn's
text sits two columns in, so words inside a reply can never pass as a turn
of their own.

A message another match sent with `matchblox send` keeps its
`[from <name> <pane>]` tag and shows under
`message from another match (not the user)`, never as yours, and never
counts as the goal. A first message matchblox sent at an earlier switch,
from this release or from v0.25.0 on, shows as `[matchblox switch prompt]`,
with `; its extras then: "…"` when that switch had extras: it is history,
never the goal or today's priority. Only the whole fixed prompt counts, so
your own words that start the same way stay yours. A transcript longer than
64 MB is read for its first 8 MB and its last 56 MB, and the excerpt says how
much of the middle it skips.

A task record that still holds only the launch template is reported as never
written. Its launch message stays a quoted claim, and an earlier switch's
line shows as the same switch mark. The receiving match then rebuilds the
goal from the conversation. When the outgoing match's bundle holds a
`capture.md`, which a switch into it leaves, the capture names it as
evidence to check: the outgoing match can write there too.
The capture names missing sources and does not infer a goal from changed files.
Old replies and task records remain claims to check against the working tree.

The receiving match starts with a fixed switch prompt from the service: read
the repository instructions and the capture, check each claim against the
tree, then do the next step. Your extra instructions for the switch follow it
and take priority over the handover. On the command line, `--handoff` gives a
custom first message that keeps your exact text, and an empty one starts no
task and captures no handover. Match awareness still applies.

### Task record refresh

Before the capture, an idle Claude Code or Codex agent with a verified
transcript and a managed task record is asked to update its record. matchblox
types one fixed line into its pane, names no other agent, and waits up to
3 minutes for the turn to end. The console shows `◐ claude writes its task
record 0:42` and `esc switches now`, then `switching now` once esc is
pressed; every other console shows `writes its record` on the row. On the
command line, `matchblox switch` prints `<name> writes its task record
first; Ctrl-C switches now` to stderr, and Ctrl-C switches now, from the
evidence. `--no-refresh` skips the request.

The capture says which record it carries: `written for this switch`, or
`not refreshed: <reason>`. The reasons are `<name> works` or `<name> waits
for you` (only with `--anyway`), `out of usage until <HH:MM>`, `<agent> gives
no turn end` (Grok Build, OpenCode, or Claude Code and Codex without a verified
transcript), `no managed task record`, `skipped with --no-refresh`,
`the request did not reach <name>: <why>`, `switched now` (esc or Ctrl-C),
`the refresh timed out after 3:00`, and `it ended its turn without writing
the record`. A switch with `--anyway` on a busy or waiting agent does not
refresh, and neither does a start with **no task**. While the wait runs, other
input to that pane is refused. The request in a transcript shows as
`[matchblox refresh request]`; the agent's reply stays.

The console's confirm shows the switch only.
`matchblox switch api --agent codex --preview` shows the full current capture
without switching. The actual switch captures again just before replacement.
A failed save leaves the outgoing agent running. A process that changes since
the client selected it needs a new switch confirmation.

## Context use

Claude Code, Codex and OpenCode show their context use, read from the
agent's own files: the transcript, the rollout, the session storage.
Grok Build gives it to its status line: open the setup step "Show Grok Build's
context" from the list's foot, or run `matchblox setup`, and each Grok Build session shows its
context, model and window from its first turn. A status line of your own
keeps running inside it; without one, the line shows what Grok Build's bar
showed (`Auto · 5.7%`). Before the first turn a session is "fresh".

Codex writes its context and limits to its rollout, a file under
`sessions` in `CODEX_HOME` (`~/.codex`). matchblox reads the rollout the
session holds open. When it holds none open, and always on macOS, the
rollout is the one in Codex's directory (the one `-C` names, else the
pane's) that began and was written since the session started. The rollout also gives the session its id,
so `z` parks that conversation. When no rollout can be told apart, `z`
still parks the pane, and a later sample that sees an id keeps the park
on that conversation. Only the CLI's own sessions count: not a `codex exec`
run's, a thread of the Codex app or an editor, nor a subagent's.
`codex resume <id>` finds its rollout by the id. When no open file names the rollout, these
show `—` and "not measured", and have no id:

- two Codex sessions in one directory with the same `CODEX_HOME` (one on
  an account and one on the default are told apart);
- a session after its `/new` or `/resume`;
- a session that had no turn yet when another Codex session started in
  its directory, one that has exited since;
- a session whose first turn came while matchblox was not running;
- a session resumed without its id (`codex resume --last`, the picker).

A session shows "not measured" while another session in its directory
writes after it.

A `codex exec` run you start in a pane shows in the list, and takes no
other session's rollout. One that another agent starts does not show.

The context use is a share of the session's window. matchblox uses the
first window it finds, in this order:

1. The window the agent reports for the session. Codex and OpenCode report
   it in their files. Claude Code gives it to its status line: open the
   setup step "Show your limits" from the list's foot, or run `matchblox setup`, and each
   session reports its window from its first turn.
2. `[sessions.windows]` in the [config](config.md), by model-name prefix.
3. The window of a Claude model that matchblox knows, such as 1M for
   `claude-opus-5-5`. A model setting that ends in `[1m]` gives 1M.

When none of them gives a window, matchblox does not guess one. The row
shows no context. The line under the chat's head says "no window known",
with what to do. The stoker then compacts the session at `compact_tokens`
only, never at a percentage.

## The account

matchblox reads the account of each session: the provider's mark, then
the email and plan, or "API key". Only those two fields are read from the
agent's auth files; no token reaches the console.
Grok Build's is the email and team its CLI keeps in `~/.cursor/cli-config.json`
(`⬢ you@example.com · Acme`), or in `<folder>/cfg/cli-config.json` for an
account, and USAGE lists the account. Its plan usage,
the share of the month's included usage as Grok Build's `/usage` shows it,
needs `cursor_usage = true` under `[limits]`: matchblox then asks Grok Build's
API with the default login's token from
`$XDG_CONFIG_HOME/cursor/auth.json` or `~/.config/cursor/auth.json`, then
`~/.cursor/auth.json`, then on macOS only the Keychain item
`cursor-access-token` (see [Safety](safety.md)). Each Grok Build account's
usage reads that account's `<folder>/home/.cursor/auth.json` only (see
[Limits](limits.md)). This is not tested yet with a second real sign-in.

## Accounts

Claude Code, Codex and Grok Build can run on more than one sign-in at a time.
Each extra sign-in is an account. The sign-in you already have is the
account `default`. It changes only when you sign it in again. OpenCode has no accounts.
Grok Build accounts run on macOS only for now: on Linux, Grok Build keeps its
sign-in under `~/.config`, which the account's `HOME` links.

Start a session on an account with `N` (the account line) or
`matchblox new --account work`. Make an account with `+ new account` in
`N`, or with `matchblox new --account work --new-account`. Add
`--setup like-default|copy|empty` to pick its setup. The default is
`like-default`. `--setup` needs `--new-account`, and `--new-account` needs
`--account`.

`N` opens on the agent you last started, and the account line on the
account you last started for that agent. If there is none, or the account
is gone, it opens on `default`. matchblox remembers both across restarts.
A new account becomes the last account only when matchblox sees a session
on it that is signed in. Until then, `N` and Switch agent use the account
from before.
`matchblox new` without `--account` starts on `default` and does not change
the account `N` opens on. A console that has started something keeps its
own last agent. The agent the service remembers, which a CLI start can
change, opens only a console that has started nothing yet, for example
after a restart.

### See and manage them

**accounts** on Machine lists each account of Claude Code and Codex with the
login it holds, its last usage and its live sessions. On the desk, press `,`
and then `a`; else press `Tab`, and `⏎` on the row, or `a`. `matchblox
accounts` prints the same.

A row says the one thing to do about its account, and `matchblox accounts`
prints it under the account:

- `personal now holds the login of work. Sign it in again.` Two accounts
  hold one login, so they share one set of limits. A `/login` inside a
  session of an account does this: it writes the new login into that
  account's folder. Press `⏎` on the account to sign it in to its own.
- `personal joins the shared history when its sessions end.` The account
  still keeps conversations of its own, from before
  [one history](#one-history). Nothing is to do: it joins by itself. The
  line also shows while the old agent of a switch still ends its turn.
- `personal joins the shared history when pid 4242 (air) ends. An agent
  left it running.` No session runs on the account, but a process of
  yours still names its folder: a dev server or a watcher that an agent
  started and that outlived it. It does not end by itself. Look at the
  name before you end it: `ps -p 4242 -o args=` shows what it runs. Then
  end it (`kill 4242`) and the account joins within 30 seconds. With
  several, the line names the first and how many more. Without the second
  sentence, an agent itself is among them: one with no terminal, such as
  a `claude -p` or a `codex exec` of a script. It ends by itself, and
  there is nothing to kill. One agent does not: the old agent of a
  [switch](#switch-and-move) that said it `has not ended`. Both
  accounts of that switch show the line with its pid. `kill 4242` ends
  it, and the accounts join about two minutes later.

| Key | What it does |
|---|---|
| `⏎` | Signs the account in, or in again, `default` too, on a typed `y`. The agent's own sign-in opens in a tmux session `signin-<name>`, which ends with it. On an account that signs in now, `⏎` goes to that session. Sessions that run on the account may need a restart. |
| `n` | Adds an account: its agent, a name and a setup. The list stays open for the next one. |
| `c` | Copies the default's MCP sign-ins to the account, on a typed `y`: one for each server the account has and is not signed in to. The answer says how many came: `1 MCP sign-in copied to work`, or `no MCP sign-in copied: the default has none that work lacks for its servers`. Codex accounts share the default's config and have none to copy. |
| `x` | Removes the account, on a typed `y`. Its sign-in file is deleted, and the rest moves to `~/.matchblox/removed/<agent>/<name>`. Its conversations stay in the agent's home (`~/.claude`, `~/.codex`), and the answer says so: `work is removed: its conversations stay in ~/.claude`. Only an account that never joined [one history](#one-history) takes its conversations along. An account that a session runs on stays. |

Each start on a Claude Code account brings what the default has and the
account lacks: the MCP servers and the trusted folders. It adds only, and
never the login or a sign-in. A new `empty` account gets them from its
second start, and a folder you made by hand stays as it is. Each start also
trusts [the folder you start in](#claude-code-folder-trust).

An MCP server's sign-in is a token, so no start copies it. `c` on the
account copies the default's, on a typed `y`, or you sign in to the server
from a session on the account. A copied sign-in can end when its server
renews the other copy. Sign in to that server again then. On macOS, Claude
Code keeps its sign-ins in the Keychain, which matchblox does not read: `c`
copies none there, and an account you remove leaves its sign-in there:
matchblox names the item to delete.

### Switch and move

Switch agent (`A`, or `matchblox switch`) starts the new agent on the
account you last started that agent on, while it is still there; else on
`default`. With two or more accounts, the account line picks another. In
the console, the confirm line names the account. A switch never makes an
account, and does not change the account `N` opens on.

To move a Claude Code session to another account, press `A` and pick the
account, or run `matchblox switch api --account work`. On a Claude Code
session with another account to go to, `A` opens on `claude`. The same
conversation goes on in the same pane, in the folder it was launched in,
with the same id and the title Claude Code gave it. Nothing is copied: the
accounts share [one history](#one-history), and Claude Code is told to
continue the conversation under the other login without its question.
matchblox waits for the old agent to end, so the last words of a turn come
along.

A session at rest gets no prompt. A session that works, or waits at a
question or a permission prompt, takes a second `y`; the switch then cuts
it, and the new agent's first message is `This session moved to another
account. Check if your last action finished, then carry on.`

A switch that cannot work says what to do, before anything stops:

| It says | Do this |
|---|---|
| `Same login as work. The limits are the same.` | Sign the other account in to another login: Machine › Accounts. |
| `hearth-api has no conversation to move yet.` | Send it one message first. |
| `hearth-api is open in two panes.` | Close one first. |
| `hearth-api has a conversation id that matchblox does not read.` | Start a new session for it. |
| `personal is not signed in` | Sign in under Machine › accounts. |

A switch can still fail after the old agent ended: the new agent ends at
once, or the conversation does not reach the other account. Then no agent
starts by itself. matchblox says `hearth-api did not start on personal:
<reason>.` From the console, the session's pane shows the reason and asks
how to go on: type `o` and `Enter` to start the session again on the
account it came from, `n` and `Enter` to try the new account again, or
`Enter` alone to close the pane. The pane waits for your answer, and asks
again when the agent you picked ends at once too. Under the reason the
pane says how to go on by hand: `go on with: claude --resume <id>` when
the conversation is in the agent's home, or `the conversation is still on
work` when it never left the old account.

When the old agent has not ended, the pane offers no start and names no
resume, which would be a second agent on the conversation: end that agent
first. From the console, the pane names its pid (`kill 4242 ends it`) and
waits for it, as long as that takes. Once it has ended, the pane shares
the conversation, says how to go on by hand, and asks the same `o`, `n`
or `Enter`. `Enter` alone closes the pane while it waits too; other keys
start nothing. From the phone app, the pane stays with the reason on it and the
session stays on the app's list, where you start it again on the old
account. While the old agent still runs, the app's acts answer `End claude
(pid 4242) first.` The record stays for one hour while the service runs,
or until an agent runs in the pane.

The service writes each switch and hand off to its log, one line each for
its start, each step and its end or failure. The log is `journalctl --user
-u matchblox` when the Linux user unit runs the service, else `serve.log`
beside the state file.

A moved session starts with your settings; flags it was started with, such
as `--model`, are not kept. Codex conversations do not move yet. A move
between two real logins is not tested yet.

### One history

The accounts of an agent share one history, in the agent's own home:
`projects`, `history.jsonl`, `plans`, `todos` and `tasks` of `~/.claude`,
and `sessions`, `archived_sessions` and `history.jsonl` of `~/.codex`. In
an account's folder each of these is a link to the home's, in every setup.
So the agent's own resume finds every conversation from any account, and
a switch has nothing to copy.

A login is never shared: `.credentials.json`, `.claude.json` and
`auth.json` stay in the account's folder.

An account made before this keeps its own conversations until no agent
runs on it. Then, at the service's start or when its last session ends,
matchblox moves them into the agent's home and leaves the links. It moves
nothing under an agent that could write a file:

- A sample that could not read tmux or the processes says nothing about
  an account. The move waits for the next one that could.
- The old agent of a switch holds its account until it has ended, and a
  switch holds both of its accounts until its pane has said what came of
  it, and for as long as that old agent runs. A link that a switch left
  in an account is never moved into the home: it goes to
  `replaced-<time>/`. A file that comes into the home never replaces one
  that is there.
- Right before the move, matchblox looks for a running Claude Code that
  the account's `sessions` folder names and, on Linux, for a process of
  yours whose `CLAUDE_CONFIG_DIR` or `CODEX_HOME` names the account. On
  macOS only the `sessions` folder is read, so a Codex with no terminal
  is not seen there. An account that is held is looked at again every 30
  seconds.

Nothing is deleted:

- Of two files of one conversation where one is the start of the other, the
  longer one is kept in the home. The shorter one goes to
  `replaced-<time>/` in the account's folder.
- Of two files that differ, one keeps the conversation's id in the home:
  in a switch the one the session ran on, else the newer one. The other
  goes to `replaced-<time>/differs/` in the account's folder, never into
  a `projects` folder, so no agent lists or resumes it.

What else `replaced-<time>/` holds is whole in the home: the shorter
duplicates, and the account's own `history.jsonl`, whose lines went
behind the home's. Only a copy that differs may hold something the home
does not. While an account's folder holds a `replaced-<time>/differs`
folder, its row in Accounts and in `matchblox accounts` says `work keeps
another version of a conversation in replaced-<time>/differs. It may be
the newer one: look, and move it back over
~/.claude/projects/<project>/<id>.jsonl while no session runs on it.`
With no session to say which file is live, the file times decide, and a
restore from a backup or a sync tool changes them: so the copy can be the
one you want. To put it back, move it over the file the row names, and
move that one away first if you want to keep it too. With several files
the row gives their number and the folder: each belongs at the same path
under `~/.claude`. Delete the `differs` folder when you are done, and
the line goes. matchblox never deletes it.

Where an account lives:

- Each account is a folder, `~/.matchblox/accounts/<agent>/<name>`, with
  mode 0700. `<agent>` is `claude`, `codex` or `cursor-agent`.
- A name is 1 to 10 characters: lowercase letters, digits and dashes.
  `default` is not a folder. Codex keeps a socket in the folder, and a
  socket path has a length cap: with a long home path, use a shorter name.
- Remove an account with `x` in **accounts**.
- A Claude Code or Codex folder you made by hand, such as
  `~/.claude-work`, is listed while a session of that agent runs on it.
  matchblox never makes such a folder, and its row never says
  `signing in`. A Grok Build folder counts as an
  account only under `~/.matchblox/accounts/cursor-agent`.
- On a Codex folder you made by hand, matchblox does not add
  `-c cli_auth_credentials_store="file"`: the folder can keep its sign-in
  in the keyring.

The setup of a new account:

- **like default** links the default's setup into the account (the lists
  below). Every account shares one setup.
- **copy of default** copies that setup once. The account can then
  change on its own. Settings can hold tokens: the copies stay on this
  machine, in the account folder. A copy takes seconds, and on APFS files
  are cloned copy-on-write, so they use no extra disk; where the file
  system refuses to clone, a file is copied byte by byte. A link in the
  default that points inside the default points to the same place in the
  account, so the account reads its own files. A link that points
  outside the default, or at an entry the lists below do not name, stays
  on the default's file and is named. The copy stops at 200,000 entries,
  16 GiB copied byte by byte, or 90 seconds, and names each entry it left
  out. A cut copy is marked, and goes on where it stopped at the account's
  next start. Cloning is tested on macOS only; on Linux it is not tested
  yet.
- **empty** shares no setup. The agent starts as on its first run.

Every setup shares the [history](#one-history).

Of the default's setup, matchblox shares only these entries:

- Claude Code: `settings.json`, `CLAUDE.md`, `commands`, `agents`,
  `skills`, `plugins`, `hooks`, `output-styles`, `keybindings.json`, and
  the caches `.last-cleanup`, `cache`, `file-history`, `paste-cache`,
  `session-env` and `shell-snapshots`.
- Codex: `config.toml`, `AGENTS.md`, `prompts`, `rules`, `skills`,
  `plugins`, and the caches `.sandbox_migration`, `cache`,
  `mcp-oauth-locks`, `models_cache.json`, `shell_snapshots`,
  `thread-writer-locks`, `tmp`, `tui-thread-reference-capabilities` and
  `version.json`.
- Grok Build, in `home/.cursor`: `hooks.json`, `mcp.json`, `plugins` and
  `skills-cursor`.

Every other entry but the history stays per account: sign-ins and their
backups, Claude Code's `sessions`, the agent's state and daemons, Codex's
`installation_id` (the accounts do not share one Codex install id). An
entry that a later version of an agent adds stays per account too, until
the list names it. The lists are checked against the folders of Claude
Code 2.1.308, codex-cli 0.163.0 and Cursor 2026.10.19.

Each account folder also has `.matchblox-setup`, one line with its setup.
At each start of a `like-default` account, matchblox links the entries the
default got since. It never replaces or removes an entry. When a link
fails, the session starts all the same, and the result says "some shared
entries did not link" with what failed. A copy account
goes on with a cut copy at its start and is otherwise left as it is, and an
empty account stays as it is. A folder with no `.matchblox-setup` is
`like-default`.

User scope MCP servers sit in `~/.claude.json`, which matchblox does not
share, as it holds the login. Each start adds the servers of that file to
the account's own.

Grok Build runs an account with a `HOME` of its own. That `HOME` links the
entries of your real `HOME`, except `.cursor` and `.matchblox`, so git,
ssh, gh and your shell work as usual. matchblox starts an account with
`AGENT_CLI_CREDENTIAL_STORE=file`, so Grok Build keeps the sign-in in a file
and not in the Keychain entry of your default login. This is not tested
yet with a second real sign-in. Never set `CURSOR_API_KEY` for an account:
it replaces the account's sign-in with the key's.

A start or a switch on an account drops the sign-in environment that the
tmux server can pass on, so the account's own sign-in is used:

- Claude Code: `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY` and
  `ANTHROPIC_AUTH_TOKEN`.
- Codex: `CODEX_API_KEY`, `CODEX_ACCESS_TOKEN` and `OPENAI_API_KEY`.
- Grok Build: `CURSOR_API_KEY` and `CURSOR_AUTH_TOKEN`.

A start on `default` keeps them.

Codex: each account's sessions read their logs and limits from that
account's home, never from the default's. The app-server process (`codex
app-server`) is not a session: the list does not show it. An agent that
the app-server runs (such as `codex exec`) is not a session either.

A start or a switch on an account says what happened: each link still
shared with the default and each entry not copied are named (five of each,
then "and N more"), and so is a copy that is cut and goes on at the next
start. A start or a switch on an account that another start or switch is
busy with is refused at once (`the <agent> account <name> is busy with
another start: start it when that ends`), and so is one whose folder went
away meanwhile. While an account's history moves into the agent's home
([one history](#one-history)), a start on it is refused with `work joins
the shared history now. Start it again in a moment.` A session in an agent's pane cannot start a session on an
account, even as a console.
When a switch's confirm named an account and the agent's last account
changed meanwhile, the switch is refused and nothing moves.

A new account starts in a session where you sign in. matchblox presses
through the first screens of the agent to its sign-in link: for Claude
Code, the theme and the login method; for Codex, the device code; for
Grok Build, any key. It presses a key only when the option the key picks is
the highlighted one, looks at the screen again right before the key, and
sends it only to the agent it first saw in the pane. It stops for good when
you type in the pane, and when the screen changes in any other way: a
reflow when a client of another size attaches counts. You finish the
sign-in in the session. Until then the row says `signing in`. If matchblox
waits 20 seconds on a screen without a next screen it knows, cannot find
the pane, or stopped because you typed, the row says `sign in by hand`.
These screens were checked on codex-cli 0.163.0 and Claude Code 2.1.308
up to the login choice; Grok Build's screen and the sign-in after the choice
are not tested yet. A key you type between its last look and its key can
still be answered: tmux cannot close that gap. An ask or a wait of the
session shows over both words. matchblox never reads a sign-in code from the pane and never types a password. If a
new account does not start, matchblox removes the folder it made for it.

`N` names each account folder it leaves out of the account list and why
(`not listed: Team (not a-z, 0-9 and -, up to 10)`; three named, then
"and N more"), and says `accounts not read:` when the accounts folder
cannot be read. A default folder reached by a link or in another letter
case is the default, not an account.

In the console, a start on a new account asks for a typed `y`, and a start
on an account that exists runs on `Enter`. `matchblox new` sends the
confirm itself, waits as long as a copy can take, and says `sign in in
<session>` for a new account. It says "refused" when matchblox refused the
start, "failed" when it ran and failed, and "stopped after" the step that
ran when a guard stopped the rest. `matchblox sessions` says "sign in by
hand" on the line of a new account matchblox gave up signing in.

## How an agent tells that it waits

Claude Code tells its waits through hooks: the setup step "Add the queue
hooks" adds them. One of them, `PreToolUse`, runs for every tool. For the question tool
(`AskUserQuestion`), hands the console the question and its options before
the menu draws: in auto mode Claude Code writes the question to its
transcript only once it is answered, so the hook is how the console and `matchblox peek` know the question. For `Bash`, it is the stoker's merge
guard: in a session the stoker drove, it stops `gh pr merge`, `gh release`
and `gh workflow run` unless the chip on the launch sheet gave the go, or
you gave it with `y` on the card or on the stoker's view. The same step adds permission rules
(`Bash(matchblox sessions:*)`, `ships`, `usage`, `send`, `compact`, `hold`,
`release`, `stoker` and `peek`), so the stoker's hands run without a
prompt. The rules are in your user settings, so every Claude Code session
may call these commands without a prompt. The service refuses a `send`,
`compact`, `hold` or `release` typed in a pane that hosts an agent and is
neither the stoker's nor one the stoker drives (`only the stoker and the
sessions it drives act from an agent's pane: this one is neither`). Your
own shell runs no agent, so the commands work there. `peek` and the
other reads work from any pane. An install from before these hooks or
rules shows the step again, with the entries it adds. OpenCode with its
plugin reports its own state. Every other agent is read from its pane: busy
while the pane changes, waiting when it is idle and its last lines ask.
Only the last lines count, never the older lines above them.

Grok Build tells its turns through its own hooks: the setup step "Add the
Grok Build hooks" adds `matchblox hook --cursor` to `~/.cursor/hooks.json`, for
`sessionStart`, `sessionEnd`, `beforeSubmitPrompt`, `stop`,
`afterAgentResponse` and `postToolUse`, and for nothing else: Grok Build
ignores the whole file, without a word, when one event in it is one it
does not take. A turn that ends needs you as `done`, or `asks` when its
reply (from `afterAgentResponse`) ends on a question; one you stop with Esc
does not. No Grok Build hook fires when its approval menu
(`Run this command?`) draws, so that wait is read from its pane. The hooks
are global, so an `agent -p` you run counts only in a pane where Grok Build
runs.

An approval menu (Codex, OpenCode, Grok Build) shows as `asks`. Answer it in its pane,
where `Enter` takes the selected choice.

Each day, CI runs the latest release of Claude Code, Codex and OpenCode
against a stand-in model. The stand-in asks for one shell command, so each
agent draws its own approval menu, and CI reads that screen with matchblox's
own rules: Claude Code's as a menu whose options run 1 to n, Yes first and
No last, because matchblox answers it with a digit; Codex's and OpenCode's
as a session that waits (`asks`). A screen that does not read opens an
issue labelled `canary`, with the agent's version and its screen. Such an
issue means that matchblox cannot read that version yet: until the release
with the fix, a builder on that Claude Code version sees `unknown screen` on
a waiting session, and one on that Codex or OpenCode version sees the
session not as `asks`; either answers it in its pane. The issue closes
when a later run reads that screen again. GitHub stops a scheduled run
after 60 days with no activity in the repository. Grok Build is not in the
canary, because its agent needs a signed-in account.

## A step auto mode blocks

In auto mode, Claude Code's classifier can block a tool call: a write
outside the working folder, or a command. Claude Code then sends the
`PermissionDenied` hook, and matchblox turns the block into one question
for you:

1. matchblox records the blocked call (its tool and a hash of its input)
   and tells the agent it may make the call again.
2. When the agent makes the same call, matchblox's `PreToolUse` hook
   answers `ask`. Claude Code shows a Yes/No prompt with the reason
   "matchblox: auto mode blocked this step; you decide". It waits in Needs
   you, and you answer it there or in the pane.

The session stays in auto mode the whole time: matchblox presses no key
and changes no permission mode. The prompt offers no "always allow", and
an allow rule in your settings does not skip it. One block gets one retry
in its turn. A second block while the retry is open gets none. A call the
agent changes is not the recorded one, so auto mode judges it as usual. A
record nobody takes ends after 5 minutes. Only the agent that runs in the
pane can ask for its retry.

The setup step "Add the queue hooks" adds `PermissionDenied`, and makes the
`PreToolUse` hook run for every tool. An install from before shows the step
again: it folds the question-tool and Bash entries into the one entry.
Cursor's auto-review asks instead of blocking, so it needs none of this.
Codex and OpenCode are not covered yet.

See [Limits](limits.md) for what is not measured yet.
