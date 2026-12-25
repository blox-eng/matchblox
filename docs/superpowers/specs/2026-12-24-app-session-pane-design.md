# The app's session pane: hand off, review, ship and chat

Owner approval of the design, as drawn: 2026-12-24.

## Who, and the moment

A builder runs several agents and is away from the desk. On the phone, or
at the Mac, one session needs a decision:

- Its account runs out soon. Who carries the work on?
- It changed code. Is the change good? What must it fix?
- Its pull request is ready, or its check failed. What merges next?
- It worked for an hour. What happened?

Today the app answers each of these only in part. The hand off offers one
account for each agent and shows no limit. The review opens only from a
card on home. The chat is a flat list of rows. There is no merge queue.

## Goals

1. The builder picks the agent and the account that carry a session on,
   and sees each account's login and limits first.
2. The builder reads a session's change, comments on its lines, and sends
   the whole review to an agent, from the session itself.
3. The builder sees where a session's pull request stands and what
   resolves it.
4. The builder reads a long conversation by turn, and writes to a working
   agent without waiting.

## Non-goals

- No new agent support. Claude Code, Codex, OpenCode and Grok Build, as
  today.
- A conversation moves between accounts only for Claude Code, as
  `matchblox switch --account` does today. Other agents start from the
  task record.
- matchblox does not write a review. The comments are the builder's.
- No model picker, no effort slider, no image notes, no rows for
  sub-agents.

## Anti-goals

- A hand off that starts with one tap and no confirm.
- An account offered as a way out when it holds the same login, so the
  same limits.
- A state with no action: a hand off that waits for ever, a session with
  no agent and no way to start one.
- A second gold button in one view.
- A word for the agent that is not its session's name or its agent's name.

## The rules of the design

These come from `DESIGN.md`. Each screen is judged against them.

- An action names the session: `Send 2 comments to hearth-api`.
- One accent in a view: the next act. A sign in colour marks an event:
  `╿` needs the builder, `✦` works, `✗` failed, `!` warns.
- A diff is lit: new code in ember, old code in ash (`DESIGN.md` §2.3).
- Limits read as the app writes them now: `5h 25% · week 84%`.
- "After this turn" and "Now" mean the same for a mode, a hand off and a
  message.

## The parts, in the order they ship

Each part is one release. Each has its own plan.

### 1. Hand off

- **The sheet.** It opens from the chip by the input (`✳ work ⌄`), from
  the sidebar, and from `/handoff`. Nothing starts before the button at
  its foot.
- **Now.** The first row is the running agent and account, with its
  limits and, when the week runs short, when it runs out.
- **Choices, in two groups.** "Claude Code on another account · keeps the
  conversation" and "Another agent · starts from the task record". Each
  row has the agent's mark, `Agent · account`, the login, the limits and
  one meter.
- **A row that cannot help says why.** The same login as now: "Same login
  as work. The limits are the same." Not signed in: "Not signed in. Sign
  in: Machine › Accounts." These rows take no pick.
- **What happens.** Three numbered lines under the choices, for the pick.
- **A note.** For another agent, one optional line. It goes after the
  default handoff, as `--extra` does.
- **While the agent works.** "After this turn" (the default) or "Now".
- **While the agent asks.** The button reads "Show the question". No hand
  off starts.
- **It runs.** A card in the chat shows the three steps. The input is
  off, and the draft is kept.
- **It arrives.** A line in the chat: `Claude Code · work → Codex · work
  · 14:02`.
- **It fails.** The card shows the host's own words, says that no agent
  runs, and offers "Start Claude Code again", "Try Codex again" and "Open
  terminal".
- **Before the limit.** When an account will run out before its window
  resets, the chat shows one card: `work runs out Thu ~16:00`, and
  "Continue on personal" for the account with the most room on another
  login. "By itself next time" is drawn, off, and is part 7.

### 2. The sidebar and the review, on the iPhone

- The sidebar has three sections: **Agent** (account, login, limits,
  Hand off), **Change** (branch, state, files, comments kept) and
  **Ship** (the pull request and its state).
- The one gold button is the next act: `Review 3 files`, then `Send 2
  comments to hearth-api`.
- The review opens for any session with a change, not only for a card
  that waits. It is the review of today: one hunk a screen, a tap on a
  line, the comment under the line.
- A comment can be on a range: a tap on a second line of the hunk.
- Finish lists the comments with their lines. Send asks Face ID, as
  today. The review then shows in the chat as one card of the builder's.

### 3. The chat

- **Turns.** A turn is the builder's message, one line for the work
  (`Worked 2m 14s · 9 steps`), and the answer. The line opens the steps:
  each with its time, its changed lines, and a failure in place.
- **Changed files.** A turn that changed files ends with `Changed 3
  files`, which opens the review.
- **Coming back.** `New since you looked · 2 turns · 41 min`.
- **The input.** Two rows: the text; then `+`, the agent chip, the mode
  chip, the microphone and send.
- **While it works.** A message waits "After this turn", in a list over
  the input, with "Now" and remove on each. A hold on send sends now.
- **`@`** names a file, a pull request or a session. A named session gets
  the message too, as `matchblox send` does.
- **`/`** lists matchblox's acts (`/handoff`, `/review`, `/ship`,
  `/compact`, `/hold`) and the agent's own commands.
- **Turns of a session.** A list of every turn with its outcome, and a
  search.
- **Context.** `context 72%` in the head.
- A message from another agent is a card with its sender (the entry of
  v0.92.0).

### 4. SHIP

Issue #743, with what the sidebar adds: "Add to SHIP", the place in the
queue and why, and `Merge #412` with Face ID when the session is first
and green. A failed check shows its line and `Send the failure to
hearth-api`.

### 5. Rounds

- After a send, the agent's next commit opens "Round 2": each comment
  with what became of it. `✓ Changed`, with the change at its lines, or
  `╿ Not changed`, with the agent's answer. "Resolve" or "Still open" on
  each. What changed with no comment is listed last.
- A review can go to another session of the repository, or to a new one.
- Comments of reviewers on GitHub can join the builder's review.

### 6. The review on the Mac

Issue #639: the sections and the review beside the chat, with keys.

### 7. Later, each with its own design

"Go back to here", "Fork from here", and the continue by itself.

## Part 1 in detail

Part 1 has the sheet, the chip that opens it, the states and the card
before the limit. The button of today's sidebar opens the sheet too. The
view is shared, so the Mac gets the sheet as well. `/handoff` comes with
part 3.

### The steps

- **To another agent:** 1 the session writes its task record (up to 3
  minutes, as today; "Hand off now" skips the wait), 2 the old agent
  stops, 3 the new agent starts.
- **To another account:** 1 the old agent stops, 2 the conversation is
  copied, 3 the agent starts on the new account. No task record.
- A hand off that waits for the turn's end is step 0. The chip reads
  "after this turn", and a tap on it offers "Do not hand off".

### What the host gives

An app that knows this part says so in its ask (`full`), as `messages`
does for the chat. Without it the host answers as today, so an older app
never draws a row it cannot pick.

`chat-destinations` answers with more:

- `now`: the agent, the account, its login, its limits, and `out`, the
  time the week runs out (`limits.Outlook.Out`), when that is before the
  reset.
- `state`: `rests`, `works` or `asks`.
- Each choice: `agent`, `account`, `login`, `meters`, `as_of`, `keeps`
  (the conversation stays), and `no`, the reason the row takes no pick,
  with its fix.
- Every account the host knows for an agent, not only the last one
  listed.
- Limits are live only for an account a session runs on. Another account
  shows its last reading with its time (`as of Mon 20:37`), or "Limits
  not read". A login is read for Claude Code and Codex. Another agent's
  row has no login line, and only a Claude Code or Codex row can say "Not
  signed in".

`chat-handoff` takes more:

- `note`: one line of at most 333 characters, the limit of `--extra`.
- `when`: `after` or `now`. `after` on a working session waits for the
  turn's end, as a mode pick does, and ends with the phone's pairing.
  `now` on a working session is the switch of today that stops the turn,
  and it does not wait for the task record.
- The running agent with another account: the move of `matchblox switch
  --account`. Today the act refuses the same agent.

`chat-handoff-cancel` drops a hand off that waits.

### A hand off that the list can show

The list holds only running agents, and a session's id names its
process. A hand off outlives the process, so the host keeps one record
for each pane in a hand off: the session's name, the old and the new
agent and account, the step, and an error.

- While the record lives, the list has one row for the pane, under the
  record's own id, and the app follows that id.
- The new agent is up when the sampler sees it in the pane. The record
  ends, and the row is the new session's.
- The hand off failed when the pane's command ended, or no agent is seen
  60 seconds after step 3 began. The error holds the last lines of the
  pane's screen: the host's own words.
- A move that fails starts the old agent again by itself, as today. Its
  card says "It went back to work." and offers "Try personal again" and
  "Open terminal". Only when that fails too does the pane hold no agent.
- `chat-restart` takes the record's id and starts the old agent again
  with its conversation. It is refused while an agent runs in the pane.

### The card before the limit

- A meter the phone gets carries `out` when the account runs out before
  its week resets.
- The chat of a session on that account shows the card once for each
  forecast. "Not now" hides it until the forecast changes.
- "The most room" is the lowest use of the week, on another login, for
  an account that keeps the conversation. With none, the card offers
  "Other choices" only.

### What the host refuses

- A pick with the same login as now: "the same login: the limits are the
  same".
- A session that asks: the refusal of today.
- A note of more than 333 characters, with the limit.
- A phone that is not paired, or a session not on its list: as today.

### What leaves the host

The login of each account goes to a paired phone, as the limits do. The
privacy page says so.

### Done when

- A test asks for the destinations of a Claude Code session on a host
  with three Claude accounts, two of one login. With `full` it gets all
  three: one with `keeps`, one with `no` for the same login. Without
  `full` it gets the answer of today.
- A test hands a resting Claude Code session to another account. The
  conversation is there, and the list shows the move's steps 1 to 3 in
  order under one id.
- A test hands a resting session to another agent. The list shows that
  kind's steps 1 to 3.
- A test hands off with `when: after` while the session works. The list
  shows step 0 and nothing else changes. `chat-handoff-cancel` drops it.
  In a second run the turn ends and the hand off runs.
- A test hands off a session that asks. It is refused, and the session
  is as it was.
- A test makes the new agent's command end. The list shows the error
  with the pane's last lines, and `chat-restart` starts the old agent
  again. A second test lets 60 seconds pass with no agent, on a clock the
  test owns.
- A test makes a move fail. The old agent runs again, and the record
  says that it went back.
- A test sends a note of 334 characters. It is refused with the limit.
- A test gives an account an `out` before its reset. The meter carries
  it, and the pick with the most room is on another login.
- The app's tests draw the sheet for each state, a stale reading and a
  row with no limits. The simulator test hands off, cancels a hand off
  that waits, and recovers from a failed start.

## Approaches

1. **Grow the acts the app has** (picked). `chat-destinations` and
   `chat-handoff` gain fields, and the service reuses `switchAgent` and
   the move. An old app ignores the new fields; a new app on an old host
   shows the old picker and says the host needs an update.
2. **A new hand off protocol with its own stream.** Progress would come
   as events. It is cleaner, and it is a second way to do what the phone
   list does already.
3. **The app calls the console's acts** (`switch:`, `move`). No new
   service code, and the phone would need rights that only the console
   has now.

## Left to the builder of each part

The exact field names, the Swift view names, and the motion, inside
`DESIGN.md` §5.

## Rulings

- 2026-12-24: spec approved. Decided by: owner.
- 2026-12-24: part 1 ships as two pull requests, the host and then the
  app. Decided by: the builder, because an app of today keeps its answers.
