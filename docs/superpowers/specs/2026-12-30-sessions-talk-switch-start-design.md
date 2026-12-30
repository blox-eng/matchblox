# A builder's sessions talk, switch account and start, and each failure says why

## Who, and the moment

The builder runs many sessions on one machine and leaves for hours. A
stoker and the sessions send each other lines. The builder comes back, or
looks from the iPhone, and wants to do three things: read what the
sessions told each other, move a session to an account with fresh limits,
and start a new session from the phone.

The builder's words, 2026-12-30: "when they message each other including
the stoker sometimes the messages land in the input; lots of times codex
sessions are not able to talk to claude sessions; switching between
claude accounts didn't work when I tried it, nothing happens, simply the
old session remains, the new one doesn't appear; I cannot start new
sessions from the iOS app at all."

Evidence: the peer log and the agents' transcripts of this machine, the
state file, and the code at v0.97.0. Read on 2026-12-30.

## Why it matters

- **Lines pile up in the input.** Measured, peer log since 2026-12-28:
  of 27 lines typed at a session's rest, 6 went and 21 did not. Each of
  the 21 stayed in the prompt. Three sessions later took one message that
  held 3 to 5 copies of the same line, one of them 10 hours late.
- **A session cannot tell that its line did not go.** Measured: a send
  that is typed and then cleared is logged as "queued". A refused send
  writes no log line.
- **A switch that changes nothing looks broken.** Measured: all three
  Claude accounts of this machine hold one login. matchblox refuses each
  switch between them, on purpose. The app's row gives the reason
  but no next step, and it is no button; the hand off writes no log line.
- **No session starts from the phone.** Measured from the code: the app
  has no control for it, and the host refuses the act from a phone. The
  only way is a key inside the raw console, which is off by default.

## The experience

### A line between sessions

1. A session or the stoker sends a line. A session that rests and has an
   empty prompt gets it typed and sent, as today.
2. A session that works gets the line at its next step or its next rest,
   as today.
3. New: matchblox types a line at most once. A line that it typed
   leaves the inbox: no hook and no later rest carries it a second time.
4. New: when the line does not show in the prompt, or Enter does not go,
   matchblox keeps it as "typed, not sent" for that pane and types
   nothing else there. At each of the next three rests it reads the
   prompt and the session's transcript:
   - the transcript holds the line as a message: it is done;
   - the prompt holds exactly the line: matchblox presses Enter;
   - the prompt holds other words too: it presses nothing.
5. New: after the third rest, or when the session ends, the sender gets
   one note: `hearth-api may not have your line: its prompt did not take
   it. Read its answer, or send the line again.` What stays in the prompt
   is one line, never a pile.
6. New: the sender hears the truth when the send returns. `sent` means
   that the line showed in the prompt and Enter went. Any other line says
   `waits for hearth-api: <why>`.
7. New: the peer log has a row for each send, also for a refusal, with
   the reason. One command shows the last sends that did not go.

### Codex and Claude

A Codex session sends to a Claude session and gets the answer back. The
answer and the note "got your line" reach a Codex session when it rests,
by the same rule as above: typed once, and Enter only when the line
shows. A send that matchblox refuses because it cannot tell which session
sends says so: `matchblox cannot tell which session sends this. Run it
inside the session's pane.`

### A switch to another account

The design follows the account code of Orca (MIT), read from its source
on 2026-12-30. Orca's parts are named in Rulings.

1. An account is one private folder for each login, as today. New: the
   folder holds only what is private to the login. Everything else is a
   link into the agent's own home, so every account sees the same
   conversations, skills, commands, plugins and MCP servers.
   - Claude Code: the login, `.claude.json` and the `sessions` folder
     stay private. The conversations and the work folders are links into
     `~/.claude`. `settings.json` is merged without its login keys, and
     the MCP servers and the trusted folders of `.claude.json` are copied
     in.
   - Codex: the login, the logs, the sockets and the secrets stay
     private. `sessions` and the other history folders, the skills and
     the prompts are links into `~/.codex`. `config.toml` is merged at
     each start.
   - OpenCode: an account is a private data folder, given to the process
     by its data and state variables.
   - An agent with one login only (Cursor, Gemini and others) shows no
     account choice.
2. The builder never copies MCP servers or a conversation between
   accounts again. `Copy configs` leaves the Accounts screen.
3. A switch of a session stops its agent and starts it again in the same
   pane, in the other account's folder, with the agent's own resume of
   the same conversation. Nothing is copied. A session that works is
   asked first: `After this turn` or `Now`, as today.
4. When `Now` cuts a turn, the new agent gets one line: `This session
   moved to another account. Check if your last action finished, then
   carry on.`
5. The session keeps its matchblox name, its place and its chat. Claude
   Code may copy a conversation that goes on under another login: a new
   id, and a title made of a prompt and `(Branch)`. So matchblox reads
   the conversation's title before the stop and gives it to the new
   agent, follows the new id, and shows one conversation, not two.
   (Proposed 2026-12-31 after the finding under Calls to check; the
   approved text said that matchblox passes no name. Not confirmed.)
   An account whose folder holds another login than the one it was
   signed in to says so in Accounts: `personal now holds the login of
   work. Sign it in again.`
6. A switch that cannot work says why before anything stops:
   - `Same login as work. The limits are the same.` with the fix `Sign
     personal in to another login: Machine › Accounts.`
   - `hearth-api has no conversation to move yet. Send it one message
     first.`
   - `hearth-api is open in two panes. Close one first.`
7. A switch that fails after the stop does not go back in silence: the
   row says `hearth-api did not start on personal: <reason>.` with
   `Start it again on work` and `Try personal again`.
8. In the TUI, Switch agent on a session opens on the session's own agent
   when another account of that agent exists.
9. Each hand off writes its start, each step and its end or failure on
   the service's standard error, which the user unit keeps in its
   journal.
10. A machine that has account folders of today is moved once, at the
    first start after the update: each folder's own conversations go
    into the agent's home, then the links are made. Nothing is deleted;
    a file that exists in both places keeps both, the folder's copy with
    the account's name added.

### A new session from the phone

1. The session list of the iPhone and the Mac has `New session`.
2. The sheet offers what the host knows: the folders of its sessions and
   of its scan, the agents that are installed, and the accounts of each
   agent. The builder picks one of each and may write a first message.
3. The button names it: `Start Claude in hearth-api`. It is the one gold
   button of the sheet.
4. The session appears in the list and the app opens its chat.
5. When it goes wrong, the sheet says why and what to do:
   - `build-box knows no folder yet. Start one session there in the
     console first.`
   - `Claude is not installed on build-box.`
   - `work is not signed in. Sign it in: Machine › Accounts.`
   - `This phone is no longer paired with build-box.`
   - `Claude did not start in hearth-api: <the host's reason>.`
6. A host before this release offers nothing: the app shows no `New
   session` for it.

## Non-goals

- A new way to carry a line. The inbox, the hook and the typing stay.
- A switch between two accounts with one login. It changes no limit.
- A switch by itself when a limit is reached. Orca has it; it is a later
  part with its own design.
- A token that matchblox stores or refreshes. The agent keeps its own
  login in its folder, and matchblox never reads it into its state.
- Accounts for an agent that keeps one login only.
- From the phone: a typed path, a clone of a git address, a new account,
  a branch or a worktree name. The console does these.

## Anti-goals (failure even if it works)

- One line reaches a session two times, or as a pile.
- A sender reads `sent` for a line that the session did not take.
- Enter goes on a prompt that holds words that a person typed.
- A phone starts an agent in a folder that the host did not offer, or
  with a first message that runs as an option of the agent.
- A phone that is no longer paired starts a session.
- A refusal with no next step: a grey row, a dead button, a silent act.
- A conversation that one account can read and another cannot, or two
  copies of one conversation that differ.
- The move of today's folders loses a conversation, a setting or a login.
- A login, or a file that holds one, becomes a link that another account
  reads.

## Surfaces

- Remote input into an agent (a line typed and sent into a pane) — a line
  sent twice, or Enter on a person's own words. Its anti-goals are above.
- Remote start of a process (a phone starts an agent on the host) — code
  runs in a folder or with words that the host did not check. Its
  anti-goals are above.
- Credentials (account folders and logins) — a login is shared between
  accounts by a link, or leaves the host; the advice names an account by
  its name only.
- The builder's files (the move of today's account folders) — a
  conversation or a setting is lost or overwritten.

## Rulings

- 2026-12-30 — Three ways for a line that does not show: (a) clear it
  and type it again, as today; (b) type once, then only read the prompt
  and press Enter or give up; (c) never type, the hook alone carries
  lines. Pick: (b), because the clear is the step that fails and the pile
  is its cost, and (c) leaves Codex with no way to hear. — Decided by: the
  owner, 2026-12-30.
- 2026-12-30 — Three ways to start from the phone: (a) turn the raw
  console on by default; (b) a native sheet that picks from the host's
  list; (c) a free form like the TUI's. Pick: (b), because a list the
  host made is what it can check, and a phone is a remote device. —
  Decided by: the owner, 2026-12-30.
- 2026-12-30 — The work ships as three pull requests: the lines (a fix),
  the switch (a fix), the start (a feature, which changes the landing page). Because each can be reviewed
  and released alone, and the lines are the most urgent. — Decided by: the
  owner, 2026-12-30.
- 2026-12-30 — Three ways to switch an account: (a) today's, a folder
  for each account and a copy of the conversation; (b) one shared folder
  and a long-lived token for each account in the session's environment;
  (c) Orca's own, a private folder for each login with links to one
  shared home, and a restart with the agent's resume. Pick: (c), for
  every agent that Orca does it for, because the code exists and works,
  the agent refreshes its own login, and the limits can be read; a token
  of (b) cannot read them. — Decided by: the owner ("follow the Orca
  pattern for the other harnesses as well").
- 2026-12-30 — From Orca's source: the list of Claude Code folders to
  link and files to keep private; Codex's own; the resume commands with
  no name; the inherited login token taken out of a session's
  environment; no stop of an agent that renews its login; the check that
  the old process is gone before the new one starts; the line for a cut
  turn. matchblox writes its own code for each; no text is copied. —
  the builder of the spec.
- 2026-12-30 — The owner asks for these fixes as a slice, to be specified
  and then continued. Decided by: the owner.

- 2026-12-30 — The two service processes of this machine are no cause.
  Measured: one holds the socket and runs v0.97.0 (it starts the newer
  binary in its own place, and the state file says so); the user unit's
  one only waits to take over and types nothing. — the builder of the
  spec.
- 2026-12-30: spec approved. Decided by: the owner.

## Left to the builder

- The wire names, the log's fields, the name of the command that shows
  the last failed sends, and the Swift view names.
- How the service knows that a sample is newer than its last Enter.
- Where `New session` sits in the list, inside `DESIGN.md`.

## Calls to check

- Found, 2026-12-31: the odd name is Claude Code's own, and `--name` is
  not its cause. Read on this machine: two sessions hit their weekly
  limit, the owner ran `/login` inside each, and Claude Code then made a
  copy of the conversation under a new id, with the title of a prompt and
  `(Branch)`. The first conversation was written under one login, the
  copy under the other. No conversation here ever went on under two
  logins. The same `/login` also wrote the new login into the account's
  folder, so both account folders now hold one login, and matchblox
  refuses every switch between them.
- Open: does `claude --resume <id>` in the folder of another login also
  make that copy? Recommendation: assume yes and build for it (item 5),
  then test with one throwaway session once an account is signed in to
  a second login. Cost if wrong: a name is passed that was not needed.
- Is a link for `projects` safe while two accounts run sessions in one
  folder of the builder's work? Orca does it. Recommendation: yes, and
  test two sessions on two accounts in one folder. Cost if wrong: the
  history is per account again, and the switch needs Orca's Codex way
  (link the one file before the resume).

- Why does Claude Code show no line that matchblox can read, and ignore
  the clear, in the seconds after a turn starts? Recommendation: do not
  wait for the answer; way (b) is right for any cause, and the new log
  rows will show it. Cost if wrong: lines still fail to go, but once, and
  with a note.
- Does Codex to Claude still fail at v0.97.0? No Codex session ran here
  since v0.95, and the old logs show only limits that are gone.
  Recommendation: ship the log rows and the sender's message first, then
  test with one live Codex session before the pull request merges. Cost
  if wrong: a cause that only a live run shows stays open; the issue
  stays open with the log to read.
- Does a session started from a phone trust its folder as one started in
  the console does? Recommendation: yes, only for a folder from the
  host's list. Cost if wrong: the agent asks its trust question in a pane
  that the phone user must open.

## Done when

The first six lines need the owner's machine and phone. The last one is
what the tests of each pull request show.

- [ ] On this machine, a stoker or a session sends 20 lines to sessions
      that work and rest in turn. The peer log shows each line typed at
      most once, and no session's transcript holds a line twice.
- [ ] A line that does not go leaves one note for its sender, and the
      sender's `matchblox send` never printed `sent` for it.
- [ ] A live Codex session and a Claude session exchange a line each way,
      and both transcripts show them.
- [ ] Hand off on the iPhone shows the same-login row with its advice,
      and the TUI's Switch agent opens on the account choice.
- [ ] With two accounts on different logins, a hand off from the iPhone
      and one from the TUI move a Claude session: the same conversation
      goes on, the matchblox name and the agent's title are as before,
      and the journal shows the steps.
- [ ] The same for a Codex session.
- [ ] An MCP server added on one account is there on the other at its
      next start, with no copy by hand.
- [ ] After the update, each conversation of each old account folder
      opens with its agent's resume from any account.
- [ ] On the iPhone, `New session` starts Claude in a listed folder and
      the chat opens. A phone that was unpaired gets the refusal.

- [ ] In the tests: a prompt that never shows the line is typed into one
      time over three rests; a refused send writes a log row; a sender
      that matchblox cannot place gets its message; the same-login row
      has a fix; a paired phone starts a session only in a listed folder,
      and an older host offers no `New session`.

## Cold read

Cold read 2026-12-30, one fresh reader: 1 blocker, 10 major, 2 nits.
Fixed: the line that leaves the inbox (blocker), the limit of three
rests and how "taken" is read, what `sent` means, the log command left
to the builder, the folder advice, where a hand off is logged, the
row's reason and fix, the landing page, and a done-when line for the
tests. Kept: the done-when lines that need the owner's machine, because
the bugs show only there. Changed after the read: A switch to another account, Non-goals,
Anti-goals, Surfaces, Rulings, Calls to check, Done when.
