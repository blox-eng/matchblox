# A builder adds, signs in and swaps their agent accounts from the console

Date: 2026-12-21. Status: approved.
Issues: #570 (add), #569 (see and manage, console part), #650 (move a session), #719 (folder trust). Part of #55.

## Who, and the moment

A builder has about four accounts of their own and picks one by the work they do. They run many sessions from the console on Linux. An account's week runs out, or the work changes. They want to add an account, see which login each folder holds, and carry a conversation over.
Source: the owner, 2026-12-21.

## Why it matters

- Two account folders and the default held the same login, and nothing said so (measured on the owner's machine, 2026-12-21). One of the folders was named after another login.
- To sign a folder in again, the builder types `CLAUDE_CONFIG_DIR=… claude auth login`.
- To carry a conversation to another account, the builder has no way at all.

## The experience

### Accounts

Machine (`,` on the desk, `Tab` elsewhere) gets a row `accounts`. `Enter` opens the view, `Esc` comes back.

    ACCOUNTS · 4                                      this machine

    claude
    ▌ default   alice@home.example · Max    5h 10%  wk 19%   19 sessions
      work      alice@work.example · Max    5h  0%  wk  2%    7 sessions
      studio    alice@home.example · Max    same login as default
    codex
      default   alice@home.example · Pro    wk  0%  5h ago
      + add an account

    ⏎ sign in again · n add · c copy MCP servers · x remove · esc back

- Each row: the folder's name, the login it holds, its last usage with its age, and its live sessions.
- A folder with no login says `not signed in · ⏎ signs in`.
- Two folders of one agent with one login say so on the later row, in `warn`.
- A login with no reading says `no reading yet`, never 0%.

**Add (`n`, or the last row).** The builder picks the agent, types a name and picks the setup, with the words `N` uses today. The sign-in opens in a tmux session of its own, and the builder finishes it in the browser. The row says `signing in`, and `Enter` on it goes to that session, which shows the link too. The session closes when the sign-in ends, and the row then shows the login. A sign-in the builder stops leaves the folder `not signed in`. The view stays open, so the next account follows at once.

**Sign in again (`Enter`).** The same sign-in, on a folder that exists, `default` too. A box names the folder, its login now and how many live sessions use it, and runs on a typed `y`. When the new login is one another folder holds, the row says so at once.

**Remove (`x`).** Refused while a session runs on the account: `7 sessions run on work: move or end them first`. Else a typed `y` moves the folder to `~/.matchblox/removed/` and deletes its sign-in file. The conversations stay there. A second folder of that name gets the date behind it. `default` and a folder made by hand cannot be removed. A folder made by hand has a row while a session runs on it, as in `N` today.

**Copy MCP servers (`c`).** On a Claude Code account, `c` copies its MCP servers to the other Claude Code accounts, so the builder sets a server up once. The box says what each account gets, and runs on a typed `y`:

    Copy MCP servers from default
      work     2 servers · 8 sign-ins
      studio   nothing to add
      a copied sign-in can end when its server renews the other one: sign in to that server again

- It adds the servers of the builder's own list and of each folder, with their sign-ins. It never replaces or removes one that is there. A sign-in with no token in it counts as missing.
- The accounts' own logins are never read into another account.
- Live sessions see the new servers after a restart, and the notice says so.
- A new account that is not `empty` gets the default's servers and their sign-ins when it is made.
- `matchblox accounts copy-mcp <from> [<to>…]` does the same.

### Move a session

`A` gets an `account` line, and the agent line takes the session's own agent too.

    Switch agent · api
      agent     ‹ claude ›
      account   ‹ work ›   alice@work.example · wk 2%

- Same agent, another account: the conversation goes on. The `start` and extras lines go away, as nothing is handed over. The box says `move api to work: the same conversation goes on in %3`, and runs on a typed `y`.
- Another agent: as today, but on the account the line shows.
- `A` still opens on the first other agent, so today's keys do the same thing. With no other agent installed it opens on the session's own agent, on the first account with another login.
- A session of another agent than Claude Code does not offer its own agent. The command says `only Claude Code conversations move between accounts`.
- The moved session starts in the folder it was launched in, as Claude Code files the conversation under it.
- No record is written first, and no prompt is sent.
- A move or a pick in `A` does not change the account `N` opens on.
- A session that works or needs you takes a second `y`.
- `matchblox switch <who> --account work` does the same. `--agent` may be left out.

When it goes wrong, the notice says the fix. Before the old agent ends, nothing has moved:

- The session has no conversation yet: `api has no conversation to move: start a new one with N`.
- The target holds the same login: `work holds the same login as default: sign it in to another first`.
- The target is not signed in: `work is not signed in: sign in under Machine › accounts`.
- The conversation does not copy: `the conversation did not copy: <why>. api stays on default`.
- After the old agent ended, the last copy fails or the new agent ends within a few seconds: matchblox starts the conversation again in the same pane, on the account it came from, and says why.

**Folder trust (#719).** Before Claude Code starts on an account, matchblox adds to that account's `.claude.json` each folder the default login trusts (`projects.<path>.hasTrustDialogAccepted`). It only adds, in every setup, and it touches no other key. A default file that does not read changes nothing, and the log says why.

**One login** is one account in one organization: the account and organization ids of Claude Code's `.claude.json`, and the account id of Codex's sign-in. Two folders with one email in two organizations are two logins.

## Non-goals

- Rename. It would break the folder of live sessions and, on macOS, the sign-in. The login shown in the row does the job of a better name.
- Move of every session at once. A shell loop over `matchblox switch` does it.
- Choosing an account by itself when one runs out.
- Codex conversations: `A` moves Claude Code only. Codex accounts can be added, signed in again and removed.
- Grok Build accounts on Linux (#575), import of hand-made folders, a first-run step, Pocket and the Mac app.
- MCP servers of Codex: its accounts already share `config.toml` with the default, unless set up as `copy` or `empty`.
- Accounts of a peer host. The view is this machine's.

## Anti-goals

- A conversation is lost or cut, or two agents write the same one.
- An idle move sends a turn: a move alone uses no plan.
- A token or a sign-in link reaches a log, a notice, the state or a phone.
- A copy of MCP sign-ins replaces a sign-in that works, or carries an account's login.
- The words present accounts as a way around a limit. They are the builder's own accounts for their own work.

## Surfaces

- Credentials: the builder may now sign `default` in again from matchblox, on a typed `y`. Until now matchblox never wrote the default sign-in, and `docs/safety.md` says so: that line changes. matchblox runs the agent's own sign-in and never reads a token. It reads the login's email, plan and account id, and never sends the id to a client.
- MCP sign-ins: they are tokens, and the copy writes them into another account's sign-in file on this machine, mode 0600, by an atomic replace. Names and counts are shown, never a value. `design/0013` ruled out copies of a secret; the owner asked for this one.
- Deletion: remove deletes only the sign-in file; the rest moves.
- Process control: a move ends an agent. The pid and start guard of today's switch applies.

## Rulings

- 2026-12-21: build for the console first. Reason: it is the surface the owner uses daily. Decided by: the owner.
- 2026-12-21: moves are one session at a time. Reason: the command can be looped. Proposed in chat; the owner said yes.
- 2026-12-21: extend `A`. The other ways: a key of its own (a second way to switch), or one conversation folder shared by all accounts (it changes accounts that exist). Proposed in chat; the owner said yes.
- 2026-12-21: `accounts` is a row of Machine. Reason: the console has no settings screen, and Machine holds the machine's other parts. Proposed, not confirmed.

- 2026-12-21: copy MCP servers with their sign-ins, on a typed `y`. The other ways: the list only (each server still asks for a sign-in per account), or one shared sign-in file (it also holds the account's login). Reason: the owner wants no setup per account. Risk: a server that renews one copy can end the other; the box says so. Decided by: the owner for the copy; the sign-ins are the builder's reading of it.
- 2026-12-21: spec approved. Decided by: the owner.

## Facts (probed 2026-12-21, Claude Code 2.1.354, Linux)

- `claude --resume <id>` on another account folder says `No conversation found`. After a copy of `projects/<folder>/<id>.jsonl` to that account it continues the conversation. Tested with one short conversation in print mode.
- Account folders do not share `projects/`.
- `claude auth login` signs in without starting the agent. `codex login` does too.
- The usage store keys a reading by its login, so a login with no live session still has its last reading.

## Left to the builder

- The copy carries the conversation's file and the folder beside it, if there is one. It is made and checked before the old agent ends, and made complete in the pane after it ended, before the new agent starts. An older copy at the target is kept beside it, never overwritten.
- How the pane outlives an agent that ends at once, and how long the check waits (`recover` has such a wait).
- New code goes in new files where it can: another branch changes `service.go`, `actions.go` and `lifecycle.go` now.

## Calls to check

- Does a running session take a new sign-in without a restart? Not known. Recommendation: probe it, and until then say `live sessions may need a restart`. Cost if wrong: one needless restart.

## Done when

- From Accounts, a builder adds an account and signs in without typing an environment variable, and its row shows the login.
- Two folders with one login show it.
- `c` on an account gives a second account the servers and sign-ins it lacks, and changes none it has.
- A builder moves an idle Claude Code session to another login with `A`, and the agent's next answer knows the conversation.
- The same works with `matchblox switch <who> --account <name>`.
- In the console, any key but `y` changes nothing.
- An idle move sends no turn: the conversation's file has no new prompt.
- With a copy that fails, and with a new agent that ends at once, the session goes on where it was (tests with a fake agent).
- A move to a folder with the same login is refused.
- Sign in again on `default` changes the login its row shows.
- Remove is refused while a session runs, and else leaves the conversations in `~/.matchblox/removed/`.
- A move to an account that never opened a folder the default trusts shows no trust question.
- A move to a folder that is not signed in is refused, and the session still runs.
- `docs/keys.md` has the `accounts` row and the account line of `A`; `docs/agents.md` and `docs/safety.md` no longer say that matchblox never writes the default sign-in; `DESIGN.md` names the view; the landing page says a builder can move a session to another account.

The checks with two real logins are run by hand, with the owner. The rest are tests.

## Cold read

2026-12-21, one fresh reader: 1 blocker, 10 major, 4 nits. All are fixed in the text above, but one: the mock's rows leave usage out where a login repeats (declined, a nit). Second read: none, as the owner waited for the mockup. Changed after the read: Copy MCP servers.
