# Safety

matchblox runs commands on your machine for you. These rules hold for every
command.

- It reads, and does nothing to your agents, processes or checkouts by
  itself. Every action starts from a key. Two run on their own once you
  start them: [the stoker](stoker.md)'s compacts and the messages of a
  stoker agent you started (`n`, `f`), each logged with its command, and
  `[hooks] alert`, which runs the command you name on each alert.
- Every action shows its exact command before it runs, in a box that asks
  for its key: on a phone above the key line, wider in the middle. A tap
  cancels it; only a typed key runs it.
- `Enter` never runs a destructive action. That needs `x`, then a typed
  `y`. The stoker's compact and the messages of its agent are the steps that
  run without it: `n` or `f`, and the order you send with `Enter`, are your
  yes. A merge, a release or a deploy in a session the stoker messaged
  needs its chip on the launch sheet, or your `y` on its card or on the stoker's view.
- Each step checks its facts again just before it runs: the same process
  and start time, a worktree still clean and unused, a session still idle,
  a pane with no prompt, question or draft.
  If a fact changed, the step does not run.
- Two consoles that confirm the same action run it once.
- Each step is a list of arguments, never a shell string built from data.
- matchblox runs as you, at the lowest CPU priority. It opens no network
  port. The service socket is in a directory that only you can open.
- It sends no pane text to a model.
- It reads no agent's login token, with one exception you turn on:
  `[limits] cursor_usage = true` reads a Cursor login token every 5
  minutes while a Grok Build (formerly Cursor) session runs. Only a missing login is read again
  every 30 seconds: no Keychain item, no `auth.json` (or one half written), or no token in it. A
  read that is denied or fails otherwise waits the normal 5 minutes. For
  the default login, that is the first usable `accessToken` from
  `$XDG_CONFIG_HOME/cursor/auth.json` or `~/.config/cursor/auth.json`, then
  `~/.cursor/auth.json`, then on macOS only the Keychain item
  `cursor-access-token`. For a Grok Build account, that is `accessToken` in
  `<folder>/home/.cursor/auth.json` only: this is not tested yet with a second
  real sign-in. matchblox reads the token when a call is due and sends it
  to Cursor's API only, for the plan usage Grok Build's own `/usage` shows. It
  drops the token after that call, and never writes or shows it.
- It never types a password and never reads a sign-in code from a pane.
  On a new account it presses only the keys of the agent's first screens.
  You finish the sign-in. The default sign-in changes in one way only: you
  open **accounts**, press `⏎` on `default` and type `y`. The agent's own
  sign-in command then writes it, not matchblox.
- Each start on a Claude Code account adds what the default has and the
  account lacks: the MCP servers and the trusted folders of `.claude.json`.
  It never replaces a server, never copies the login of an account, and
  never writes the default's files. A default file that does not read
  stops no start: the account stays as it is, and the service's log says
  so.
- No start copies an MCP server's sign-in, which is a token. You copy the
  default's to an account yourself: `c` in **accounts** and a typed `y`.
  Only a console on the machine itself does it: an agent's pane, the
  stoker and a phone are refused. The sign-ins go from the default's
  `.credentials.json` to the account's on this machine, mode 0600, and
  only for a server the account has at the same address. It never replaces
  a sign-in that works and never copies a login. A copied sign-in can end
  when its server renews the other copy: sign in to that server again.
  Claude Code writes the same files while it runs. matchblox reads a file
  again right before it replaces it, but a write of a running session in
  that same moment can be lost.
- The accounts of an agent share one history, under the agent's own home:
  `projects`, `history.jsonl`, `plans`, `todos` and `tasks` of `~/.claude`,
  and `sessions`, `archived_sessions` and `history.jsonl` of `~/.codex`. An
  account's folder holds links to them. So every account of an agent can
  read every conversation of that agent on this machine, and a switch to
  another account copies and moves nothing.
- A login is never shared. `.credentials.json`, `.claude.json` and
  `auth.json` are real files in each account's folder, never a link and
  never a copy of another account's: a login that two folders held would
  end for one of them when the other renews it. An MCP server's own
  sign-in is not a login: it is copied only when you ask, as above, and the
  copy can end when its server renews the other one.
- On the first start after the update, each account that no agent runs
  on moves its own history into the agent's home and gets the links; an
  account with a session waits until its last session ends. Right before
  it moves a file, matchblox reads the account's `sessions` folder for a
  running Claude Code and, on Linux, the environment of your own processes
  (`/proc/<pid>/environ`) for one that names the account in
  `CLAUDE_CONFIG_DIR` or `CODEX_HOME`. It reads the whole environment of
  each of your own processes for that, keeps one value in memory for the
  comparison, and writes or sends none of it. The row of a held account
  shows the pid and the short name of the process that holds it. Under such a process, or after a sample that could not
  read the sessions, nothing moves. Nothing is deleted. Of two files of one conversation where one is the start of the
  other, the shorter goes to `replaced-<time>/` in the account's folder.
  Of two files that differ, the one a session ran on keeps its name in
  the home (with no session: the newer one), and the other goes to
  `replaced-<time>/differs/`. A link inside an account's history is not
  followed: it goes to `replaced-<time>/` too. matchblox never deletes a
  `replaced-<time>` folder: the account's row names its `differs` folder
  until you do.
- A switch to another account tells Claude Code to continue a conversation
  that another login started (`CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1`), for
  that one resume only, because you asked for the switch. A conversation id
  that is no plain id reaches no file and no command.
- Each switch and hand off is in the service's log: its start, each step
  and its end or failure, one line each. A session's name in it loses every
  character that ends a line or draws on a terminal.
- To name an account's login, matchblox reads the email, the plan and the
  account ids from `.claude.json` or `auth.json`. The ids never leave the
  service.
- Only you add, sign in or remove an account, at a console of that machine.
  An agent, the stoker, a phone and another host are refused. An agent also
  moves no session to an account from its own pane. A process that left its
  pane and terminal looks like the console of another machine, which may.
- When you start or switch a session to Claude Code, matchblox records that you
  trust its folder, as Yes on Claude Code's own question does: see
  [folder trust](agents.md#claude-code-folder-trust). It does so for no
  repository it just cloned and no folder an agent chose.
- A start or a switch on an account drops the agent's sign-in environment
  (tokens and API keys, listed in [Agents](agents.md)), so the account's
  own sign-in is used and not one the tmux server passes on.
- A setup step that edits a file (`~/.claude/settings.json`,
  `~/.tmux.conf`) shows the exact change first and keeps a backup.
- A remote host's stream uses its own key. That key can start only the
  stream, with a strict host key check and nothing forwarded.
- A phone key can go to every agent pane, so it has your power. The Secure
  Enclave and Face ID protect it. Remove a lost phone with
  `matchblox devices rm`.

To report a security problem, see
[SECURITY.md](https://github.com/blox-eng/matchblox/blob/main/SECURITY.md).
