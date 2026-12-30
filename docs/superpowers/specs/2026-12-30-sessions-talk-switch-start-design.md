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
  switch between them, on purpose. The app shows a grey row with no
  advice; the hand off writes no log line.
- **No session starts from the phone.** Measured from the code: the app
  has no control for it, and the host refuses the act from a phone. The
  only way is a key inside the raw console, which is off by default.

## The experience

### A line between sessions

1. A session or the stoker sends a line. A session that rests and has an
   empty prompt gets it typed and sent, as today.
2. A session that works gets the line at its next step or its next rest,
   as today.
3. New: matchblox types a line at most once. When the line does not show
   in the prompt, or Enter does not go, matchblox does not type it again.
   It reads the prompt at the next rests: if the line is still there, it
   presses Enter for it; if the session took it, it is done.
4. New: a line that never goes ends with a note to its sender:
   `hearth-api did not get your line: its prompt did not take it. Send it
   again.` The line that stays in the prompt is one line, never a pile.
5. New: the sender hears the truth at once. `sent` means the session took
   it. A line that waits says `waits for hearth-api: <why>`.
6. New: the peer log has a row for each send, also for a refusal, with
   the reason. `matchblox doctor` (or the log's own command) shows the
   last failures.

### Codex and Claude

A Codex session sends to a Claude session and gets the answer back. The
answer and the note "got your line" reach a Codex session when it rests,
by the same rule as above: typed once, and Enter only when the line
shows. A send that matchblox refuses because it cannot tell which session
sends says so: `matchblox cannot tell which session sends this. Run it
inside the session's pane.`

### A switch to another account

1. Hand off, on the iPhone, the Mac and in the TUI, lists each account.
2. An account with the same login as the running one shows:
   `Same login as work: the limits are the same. Sign personal in to
   another login: Machine › Accounts.` The row opens Accounts where the
   surface has it.
3. In the TUI, Switch agent on a session opens on the session's own agent
   when another account of that agent exists, so the account choice shows
   first.
4. Each hand off writes its start, each step and its end or failure in
   the service log.
5. When the accounts hold different logins, the switch works as designed
   today: the old agent stops, the new one starts in the same pane with
   the conversation, and the row keeps its place.

### A new session from the phone

1. The session list of the iPhone and the Mac has `New session`.
2. The sheet offers what the host knows: the folders of its sessions and
   of its scan, the agents that are installed, and the accounts of each
   agent. The builder picks one of each and may write a first message.
3. The button names it: `Start Claude in hearth-api`. It is the one gold
   button of the sheet.
4. The session appears in the list and the app opens its chat.
5. When it goes wrong, the sheet says why and what to do:
   - `build-box found no folder yet. Start one session there in the
     console, or allow the scan: Machine › Folders.`
   - `Claude is not installed on build-box.`
   - `work is not signed in. Sign it in: Machine › Accounts.`
   - `This phone is no longer paired with build-box.`
   - `Claude did not start in hearth-api: <the host's reason>.`
6. A host before this release offers nothing: the app shows no `New
   session` for it.

## Non-goals

- A new way to carry a line. The inbox, the hook and the typing stay.
- A switch between two accounts with one login. It changes no limit.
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

## Surfaces

- Remote input into an agent (a line typed and sent into a pane) — a line
  sent twice, or Enter on a person's own words. Its anti-goals are above.
- Remote start of a process (a phone starts an agent on the host) — code
  runs in a folder or with words that the host did not check. Its
  anti-goals are above.
- Credentials (account folders and logins) — the advice names an account
  by its name only; no token and no login id leaves the host.

## Rulings

- 2026-12-30 — Three ways for a line that does not show: (a) clear it
  and type it again, as today; (b) type once, then only read the prompt
  and press Enter or give up; (c) never type, the hook alone carries
  lines. Pick: (b), because the clear is the step that fails and the pile
  is its cost, and (c) leaves Codex with no way to hear. — proposed, not
  confirmed.
- 2026-12-30 — Three ways to start from the phone: (a) turn the raw
  console on by default; (b) a native sheet that picks from the host's
  list; (c) a free form like the TUI's. Pick: (b), because a list the
  host made is what it can check, and a phone is a remote device. —
  proposed, not confirmed.
- 2026-12-30 — The work ships as three pull requests: the lines (a fix),
  the switch (a fix), the start (a feature). Because each can be reviewed
  and released alone, and the lines are the most urgent. — proposed, not
  confirmed.
- 2026-12-30 — The owner asks for these fixes as a slice, to be specified
  and then continued. Decided by: the owner.

## Left to the builder

- The wire names, the log's fields and the Swift view names.
- How the service knows that a sample is newer than its last Enter.
- Where `New session` sits in the list, inside `DESIGN.md`.

## Calls to check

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
- Two service processes run on this machine. Measured 2026-12-30: the
  one that the user unit started on 2026-12-29 only waits ("the service
  already runs … waiting to take over") and types nothing. The one that
  holds the socket started before the last update, outside the unit, and
  never stopped for the newer binary. So this machine may run an older
  service than the one installed. Recommendation: the builder of the
  lines finds why a service outside the unit does not stop for a newer
  binary, and fixes it in the same pull request; the owner restarts the
  service by hand before the done-when checks. Cost if wrong: fixes that
  are released do not run here.
- Does a session started from a phone trust its folder as one started in
  the console does? Recommendation: yes, only for a folder from the
  host's list. Cost if wrong: the agent asks its trust question in a pane
  that the phone user must open.

## Done when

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
      moves the session, and the service log shows its steps.
- [ ] On the iPhone, `New session` starts Claude in a listed folder and
      the chat opens. A phone that was unpaired gets the refusal.

## Cold read

Not cold-read yet: the reader runs before the approval is asked.
