# A builder adds, signs in and swaps their agent accounts from the console

Date: 2026-12-21. Status: proposed.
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

    ⏎ sign in again · n add · x remove · esc back

- Each row: the folder's name, the login it holds, its last usage with its age, and its live sessions.
- A folder with no login says `not signed in · ⏎ signs in`.
- Two folders of one agent with one login say so on the later row, in `warn`.
- A login with no reading says `no reading yet`, never 0%.

**Add (`n`, or the last row).** The builder picks the agent, types a name and picks the setup, with the words `N` uses today. The sign-in opens in a tmux session of its own, and the builder finishes it in the browser. The row then shows the login. The view stays open, so the next account follows at once.

**Sign in again (`Enter`).** The same sign-in, on a folder that exists, `default` too. A box names the folder, its login now and how many live sessions use it, and runs on a typed `y`. When the new login is one another folder holds, the row says so at once.

**Remove (`x`).** Refused while a session runs on the account: `7 sessions run on work: move or end them first`. Else a typed `y` moves the folder to `~/.matchblox/removed/` and deletes its sign-in file. The conversations stay there. `default` cannot be removed.

### Move a session

`A` gets an `account` line, and the agent line takes the session's own agent too.

    Switch agent · api
      agent     ‹ claude ›
      account   ‹ work ›   alice@work.example · wk 2%

- Same agent, another account: the conversation goes on. The `start` and extras lines go away, as nothing is handed over. The box says `move api to work: the same conversation goes on in %3`, and runs on a typed `y`.
- Another agent: as today, but on the account the line shows.
- `A` still opens on the first other agent, so today's keys do the same thing.
- A session that works or needs you takes a second `y`.
- `matchblox switch <who> --account work` does the same. `--agent` may be left out.

When it goes wrong, nothing moves and the notice says the fix:

- The session has no conversation yet: `api has no conversation to move: start a new one with N`.
- The target holds the same login: `work holds the same login as default: sign it in to another first`.
- The target is not signed in: `work is not signed in: sign in under Machine › accounts`.
- The conversation does not copy: `the conversation did not copy: <why>. api stays on default`.
- The agent ends at once after the move: matchblox starts the conversation again on the account it came from, and says so.

A folder the default login trusts is trusted on every account (#719).

## Non-goals

- Rename. It would break the folder of live sessions and, on macOS, the sign-in. The login shown in the row does the job of a better name.
- Move of every session at once. A shell loop over `matchblox switch` does it.
- Choosing an account by itself when one runs out.
- Codex conversations: `A` moves Claude Code only. Codex accounts can be added, signed in again and removed.
- Grok Build accounts on Linux (#575), import of hand-made folders, a first-run step, Pocket and the Mac app.
- Accounts of a peer host. The view is this machine's.

## Anti-goals

- A conversation is lost or cut, or two agents write the same one.
- An idle move sends a turn: a move alone uses no plan.
- A token or a sign-in link reaches a log, a notice, the state or a phone.
- The words present accounts as a way around a limit. They are the builder's own accounts for their own work.

## Surfaces

- Credentials: matchblox runs the agent's own sign-in and never reads a token. It reads the login's email, plan and account id, and never sends the id to a client.
- Deletion: remove deletes only the sign-in file; the rest moves.
- Process control: a move ends an agent. The pid and start guard of today's switch applies.

## Rulings

- 2026-12-21: build for the console first. Reason: it is the surface the owner uses daily. Decided by: the owner.
- 2026-12-21: moves are one session at a time. Reason: the command can be looped. Proposed in chat; the owner said yes.
- 2026-12-21: extend `A`. The other ways: a key of its own (a second way to switch), or one conversation folder shared by all accounts (it changes accounts that exist). Proposed in chat; the owner said yes.
- 2026-12-21: `accounts` is a row of Machine. Reason: the console has no settings screen, and Machine holds the machine's other parts. Proposed, not confirmed.

## Facts (probed 2026-12-21, Claude Code 2.1.354, Linux)

- `claude --resume <id>` on another account folder says `No conversation found`. After a copy of `projects/<folder>/<id>.jsonl` to that account it continues the conversation. Tested with one short conversation in print mode.
- Account folders do not share `projects/`.
- `claude auth login` signs in without starting the agent. `codex login` does too.
- The usage store keys a reading by its login, so a login with no live session still has its last reading.

## Left to the builder

- The copy carries the conversation's file and the folder beside it, if there is one. The last copy is made after the old agent ended, and an older copy at the target is kept beside it, never overwritten.
- New code goes in new files where it can: another branch changes `service.go`, `actions.go` and `lifecycle.go` now.

## Calls to check

- Does a running session take a new sign-in without a restart? Not known. Recommendation: probe it, and until then say `live sessions may need a restart`. Cost if wrong: one needless restart.

## Done when

- From Accounts, a builder adds an account and signs in without typing an environment variable, and its row shows the login.
- Two folders with one login show it.
- A builder moves an idle Claude Code session to another login with `A`, and the agent's next answer knows the conversation.
- The same works with `matchblox switch <who> --account <name>`.
- With no `y`, nothing changes.
- A move to a folder that is not signed in is refused, and the session still runs.
- The landing page, `docs/keys.md`, `docs/agents.md` and `DESIGN.md` say the same.
