# Chat decoders, and switching from everywhere

Date: 2026-12-16. Status: approved by the owner on 2026-12-16 ("lgtm"). Changed by the owner on 2026-12-17: see Rulings.
Issues: #650 (a session moves to a login with room), #718 (a session keeps its matchblox name), #722 (the decoders and the live chat).

## Why

The chat views on Pocket are glitchy. They cut the conversation out of the agent's screen, and a screen is a picture, not a record. Lines wrap, scroll away and repaint. The agents already write the real record: Claude Code and Codex keep every turn in a JSONL transcript. matchblox should read that record.

The builder also wants to move a running conversation: from Claude to Codex, and from one login of an agent to another. Today only the desk can switch agents, a switch renames the session, and no surface can move a session to another login. The builder has two Claude logins on one desk and no way to move between them.

## The person and the moment

A builder looks at a session on the phone, away from the desk. The builder wants to read what the agent said and did, in order, with nothing cut or repeated. When a login runs out, or another agent suits the task better, the builder switches it from wherever they are, and the conversation goes on in the same place.

## Goals

1. A decoder per agent turns the agent's own transcript into chat entries. Wave 1: Claude Code and Codex.
2. Pocket and the Mac show those entries in an opt-in chat view. The terminal stays the default view.
3. Each session keeps an ordered list of its segments (agent, login, session id). The chat reads them in order, with a divider at each switch.
4. matchblox owns the session name. A switch keeps it (#718).
5. The builder switches agent and login from the desk, Pocket and the Mac. A login switch resumes the same conversation (#650).

## Non-goals

- Grok Build (cursor-agent) and OpenCode decoders. They come in wave 2. Grok Build writes no transcript; its decoder will read hook events.
- A chat view on the desk. The desk's middle pane is the agent itself. One chat surface per screen.
- Busy, idle and question state from the decoders. Hooks and the screen keep that job.
- An entry database. The transcript is the log.
- A weekly check against new CLI versions (the owner chose saved fixtures only).
- Changes to the desk chat panel (`internal/app/chat.go`).

## Anti-goals

- A chat view that silently drops, reorders or repeats an entry. Every record the decoder cannot read shows as a faint row and is counted.
- Chat text in push payloads, notifications, logs or app storage.
- Private paths, host names or user text in the public repo's fixtures.
- An automatic fallback from chat to the console. The builder picks the view.
- OSC 7501 or any other terminal protocol for agent state. matchblox reads with its own parser.

## Constraints

- Public repo. Fixtures are recorded in a throwaway HOME against a scratch repo. A test runs the deny-list and a secret scan over `testdata/transcripts` and fails on a hit.
- A transcript can be hundreds of megabytes (`internal/sample/agent.go:186`). No read of a whole file.
- Older Pocket and Mac builds must keep working: they get no chat frames.
- The chat stream uses the paired pane channel, the same one as the screen stream (`internal/proto/pane.go`).
- Swift builds and tests run only in CI, on a pushed `build/*` branch.

## Approaches

The open-source agent IDE Orca reads agent transcripts the same way, and the owner asked to follow its choices where they fit. Where this doc follows Orca, it says so.

1. **Decoder per agent on a shared pipeline (picked).** Each agent gets a small decoder: record in, entries out. The existing finders in `internal/sample` locate the file. One shared pipeline does tailing, ordering, rotation, segments and the stream. New agents add a decoder and a fixture; the pipeline does not change.
2. **One full adapter per agent.** Each agent owns its tail, its order and its stream. Simple to start, but four copies of the hard parts (rotation, resume, cut records) drift apart.
3. **Rules in data files.** Field paths per agent in a config file. Agent formats nest content blocks and tool results; a rule language for that becomes a parser with worse errors.

The owner picked 1 with the smaller arrangement: one Go package, a closed switch on agent kind, no plug-in registry.

## Design

### 1. The package `internal/chat`

```
 claude jsonl ─┐                       ┌─ internal/chat ─────────────────────────────┐
 codex rollout ┼─ finder (sample) ────▶│ tail: 64 KiB backward reads, follow, rotation│
               │                       │ decoder per agent (closed switch)            │
 segments ─────┴─ (state folder) ─────▶│ entry: id, offset, kind, text (capped)       │
 (agent, login, session id, name)      │ unknown → faint row; > 2 MB → cut entry      │
                                       └───────────────┬─────────────────────────────┘
                                                       │ chat stream (hello flag ReadChat)
                                  open / resume{id,offset} / append / replace / older
                                                       ▼
                           Pocket (40 entries)     Mac (300 entries)     matchblox chat
```

Files: `entry.go` (the entry type), `tail.go` (backward read, follow, rotation), `segments.go` (the segment list), `claude.go`, `codex.go`, and a conformance test. The finders stay in `internal/sample`; the decoders do not copy them. The usage sampler keeps its own narrow structs: it reads usage only, and sharing the decoder's structs would tie usage to chat. (Builder's call; revisit if a third reader appears.)

**Decoder.** `Decode(record []byte, offset int64) []Entry`. A record is one JSONL line for wave 1. The input is a record and not a file line, so wave 2's hook-fed Grok Build decoder fits the same shape.

**Entry.**

| Field | Meaning |
|---|---|
| `ID` | The record's own id (Claude `uuid`, Codex item id) plus the content block index. Without an id: `path:offset` (Orca). |
| `Offset` | Byte offset of the record in its file. Order is file order, then block index. |
| `Segment` | Which segment the entry belongs to. |
| `Kind` | user, assistant, thinking, tool call, tool result, diff, question, divider, unknown, cut. |
| `Text` | Display text, capped at 16 KB per entry. |
| `Extra` | Kind-specific fields (tool name, file path, exit code). |

Claude writes one assistant message over several lines that share `message.id`, one line per content block. Codex logs the same text as an `event_msg` and as a `response_item`. The Codex decoder reads one of the two streams. Both facts are checked on the recorded fixtures before the decoders rely on them.

**Records over 2 MB** become a cut entry: the first 16 KB and `cut: <size>`. Orca drops them; matchblox never drops a record without a mark.

**Unknown records** become a faint row, counted per agent and CLI version.

**A partial last line** waits for its newline.

### 2. Opening and following a chat (Orca)

- **Open.** Read backward from the end of the file in 64 KiB chunks until there are N+1 entries. N = 40 on Pocket, 300 on the Mac. The extra entry tells the app that older entries exist.
- **Older.** The app asks for entries before the offset of the oldest one it shows.
- **Follow.** Watch the file and poll. Send new entries to the app in batches every 100 ms (estimated), so a streaming reply is not one frame per line.
- **Resume.** On reconnect the app sends its last `{id, offset}`. If the service finds that entry in a fresh tail, it sends what follows. Else it sends a new tail.
- **Rotation.** A file is replaced or rewritten when its device and inode change, when it shrinks below the last offset, or when the 64 bytes before the last offset change. The service then sends a `replace` frame with a fresh tail.
- **Memory.** No entry store. Per open chat, the service keeps the window it sent and the offsets.

### 3. The chat stream

New frames beside `PaneOpen` / `PaneResume` / `PaneOutput`, in the same shape: `ChatOpen{pane, n}`, `ChatResume{pane, id, offset}`, `ChatOlder{pane, before}`, and the service's `ChatEntries{pane, entries, more, replace}`.

- Only an app whose hello carries `ReadChat` gets chat frames, like `ReadReview` (`internal/proto/phone.go`).
- Sessions on other machines work too (owner, 2026-12-16). The desk passes chat frames through, as it passes the screen stream (`internal/service/relaypanes.go`). A machine on an older matchblox has no chat: the app shows its terminal with one line that says the machine needs an update.
- Entries travel only on the paired pane channel and live only in app memory. They are never in push payloads, notifications, logs or on disk. A test checks that push payloads carry no entry text.

### 4. Segments and the matchblox name

Each session keeps a list of its segments in the state folder: agent, login folder, session id, start time, and the matchblox name. At most 256 segments; the oldest go first. matchblox has no database; this is one small file per session beside the other state files.

- A switch of agent or login adds a segment. The chat shows a divider with a stable id: "Switched from Claude to Codex", or "Claude · work → personal" for a login switch. (Orca shows no divider for a login switch; the owner asked for one.)
- The chat reads the segments in order. The text handoff between agents stays the existing `switchAgent` handoff.
- If the segment file cannot be read, the chat shows the current segment and a faint "earlier history unavailable" row, and the service logs why.
- **Name (#718).** The shown name is the segment list's name. The agent's own name (Claude's session name, the tmux window) names a session until the builder renames it, and only from the process the session began with: an agent switched in never renames it (ruling 2026-12-17, so a /rename typed inside the agent still shows). A rename in matchblox wins over the agent's name and survives a switch and a service restart. Today `internal/sample/sampler.go:1476` copies Claude's name over it.

### 5. Switching from everywhere

**Agent switch.** It exists on the desk (`switchAgent`, `internal/service/lifecycle.go:400`). It gets a segment and keeps the name. Pocket and the Mac get the same action, with the same confirm rules: a session that works or waits asks again.

**Login switch (#650, Orca).** The same pane restarts the same agent on another login and resumes the same conversation: `CLAUDE_CONFIG_DIR=<folder> claude --resume <id>`, or `CODEX_HOME=<folder> codex resume <id>`.

This works only if both logins see the same conversations. Today each account keeps its own `projects` (Claude) and `sessions` (Codex): the `shared` list in `internal/accounts/prepare.go` links setup and caches, not history. The change, as Orca does it:

- Claude shares `projects`, `todos`, `tasks`, `plans` and `transcripts` with the default folder, beside the entries already shared. `sessions` stays per login. `history.jsonl` is merged into the default's.
- Codex shares `sessions`, `archived_sessions` and `history.jsonl`.
- Sharing `projects` also shares each project's Claude memory (`projects/<path>/memory/`) between logins. That is wanted: the logins belong to one builder, on the same repos, and setup (`CLAUDE.md`, settings, skills) is shared already. (Builder's call.)
- A new account links them when it is set up. An existing account is migrated once: its entries are merged into the default's, then the account's folder is replaced by a link. A file on both sides with the same bytes is kept once. A file on both sides with different bytes keeps the default's copy at its path, and the account's copy moves beside it as `<name>.from-<account>`. Nothing is deleted. The migration is idempotent and has a test on a temp HOME. (Builder's call.)
- The migration runs when a login is added, and before the first login switch that needs it. It runs only while no agent runs on that login: a running agent writes through open files into the old folder. Else the switch stops and names the sessions to end first. (Builder's call.)
- Removing an account keeps the shared history.
- `own_test.go` keeps the list honest against the CLI versions it names.

Switch rules (Orca): an idle session switches at once. A session that works asks first, with "don't ask again", stored on the desk so every surface follows it. Credentials stay per login. This replaces the typed `y` in #650: the owner chose Orca's way on 2026-12-16, after #650 was written. The agent switch keeps its own confirm rules.

**Where.**

| Surface | Agent switch | Login switch | Chat / terminal view |
|---|---|---|---|
| Desk | yes (exists) | yes (new) | no: the pane is the agent |
| Pocket | yes (new) | yes (new) | one-tap toggle |
| Mac | yes (new) | yes (new) | one-tap toggle |

**Login in the row (#650, owner 2026-12-16).** Each session row on the desk, Pocket and the Mac shows its login. A session out of its window shows when the window comes back and which login has room, with "Move to <login>" as its action. This needs each login's usage in the session list; the usage readers in `internal/limits` already have it per login.

**Which agents.** The login switch covers Claude Code and Codex. Grok Build's login switch waits for wave 2 with its decoder; until then its sessions show no login switch. OpenCode has no logins in matchblox. (Owner, 2026-12-16.)

**View toggle (Orca).** Chat and terminal are two views of the same running agent. The choice is per session, stored on the desk so Pocket and the Mac agree, and changes nothing in the agent. Default: terminal.

### 6. Commands

- `matchblox chat <session> [--json]` prints a session's entries as the apps would get them, and the unknown count per agent and CLI version. It proves the decoders with no app.
- `matchblox agents` shows the unknown count.

### 7. Tests

- Conformance: every decoder against every recorded fixture, with golden entries. Fixtures per CLI version.
- A recording script: a throwaway HOME, a scratch repo, fixed prompts that cover text, tool calls, diffs, a question and a subagent.
- Fixture guard: the deny-list and a secret scan over `testdata/transcripts`; fails on a hit, and fails when it finds no fixtures.
- `FuzzDecode` per decoder: no panic on truncated or garbage records.
- Tail: a partial last line waits; 40 and 300 windows; older pages by offset; a file larger than the window.
- Resume: a found id replays after it; a missing id sends a new tail; a rotated file sends `replace`.
- Segments: Claude → Codex → Claude keeps order and dividers, and survives a service restart. A login switch adds a divider.
- Name: kept after an agent switch and back, after a login switch, after a rename, and after a restart (#718).
- Old hello gets no chat frames. Push payloads carry no entry text.
- Over-size record becomes a cut entry. Unknown record becomes a faint row and a count.
- History sharing: set-up and migration on a temp HOME, twice, with files on both sides; nothing lost.
- Login switch: resume across two folders finds the conversation. A Grok Build session offers no login switch.
- Row: a session out of its window names when it comes back and the login with room; with no other login, it names only the time.
- Relay: chat frames reach a session on another machine through the desk; an older machine gets the terminal and the update line.
- Swift (CI): the chat view draws entries; the terminal is the default; the toggle keeps the agent running.

### 8. When chat becomes the default

Only when all three hold: every conformance test passes, `matchblox agents` on the owner's desk shows zero unknown records for 7 days of real use, and the owner approves a TestFlight build with chat on. The terminal stays one tap away.

## Delivery

Three pull requests, in this order. (Builder's call: the owner asked for one PR for the decoder wave; the switching work has its own issues and does not need the decoders.)

1. **Names and segments** (#718): the segment file, the name rule, dividers recorded on switch. Small, and the other two build on it.
2. **Login switch everywhere** (#650): shared history and migration, the login switch on the desk, agent and login switch on Pocket and the Mac, the login and "which login has room" in each row.
3. **Chat decoders, wave 1**: `internal/chat`, the chat stream, `matchblox chat`, the Pocket and Mac chat views and the view toggle.

## Rulings

- 2026-12-16: spec approved. Decided by: owner ("lgtm").
- 2026-12-17: PR 3 (chat decoders) ships before PR 2 (#650). Decided by: owner ("otherwise i keep going back to the terminal always").
- 2026-12-17: chat is the default view for Claude Code and Codex sessions on Pocket and the Mac, and the terminal is one tap away. This replaces §5's "Default: terminal" and §8. Decided by: owner.
- 2026-12-17: PR 3 adds three things. A sent message shows at once as "sending" until the transcript has it, with Retry when the send fails. Dots blink while the session works. New entries stream in without a reload. Decided by: owner, after the TestFlight 0.9.43 first look.
- 2026-12-17: streaming follows Orca's terminal-agent chat, block by block from the transcript. Orca's word-by-word headless mode is a later design, not this spec. Decided by: owner ("whatever orca.dev does").
- 2026-12-19: the chat handles every prompt the agent puts to the person, inline and instant: permission checks, questions of each sort (one or several, single or multi choice, typed answers), the plan, switching between modes (each mode with its own look and behaviour), and other prompts such as the folder trust prompt and menus. Animations and transitions are crafted, and respect Reduce Motion. Decided by: owner ("all of them should be nicely handled, instant, animations and transitions must be artisan"). Scope: added to PR 3 as new tasks in the plan.
- 2026-12-19: "the plan" means all three: plan mode's plan (a card with the agent's own approve options), the todo or task list (a pinned card that ticks off live), and matchblox's "Progress [███░░] step" line (a slim bar pinned at the top). Modes switch from a coloured chip by the input with a menu of the modes; matchblox presses Shift+Tab in the pane until the agent shows the chosen mode. Decided by: owner (question answers).
- 2026-12-21: a phone answers any option of a permission prompt or menu from the chat, through a one-use ticket per phone and menu that rides in that phone's snapshot. The ticket is bound to the menu's exact text (its sign) and the agent's process. A replayed, stale or changed-menu pick is refused. Mode switches to plan or default take one tap. Accept edits, auto and bypass ask "Runs without asking. Switch?" first, and the service refuses them without that confirm. Decided by: owner (question answers), after a security review flagged phone-widened permissions.
- 2026-12-21: a mode switch picked while the agent works is queued and runs when its turn ends. The chip shows the queued mode with "after this turn". The latest pick replaces a queued one; picking the running mode cancels it. A widening mode still needs its confirm when it is picked, never again when it runs. An idle agent switches at once. This follows Orca's structured chats ("applies from your next message"); Orca's terminal key presses at once, which the owner did not want. Decided by: owner ("queue the switch and switch once it ends its turn").
- 2026-12-22: a card option that lets the agent run without asking asks first, as the mode chip does: "Runs without asking. Send?". Such options are accept edits, bypass permissions and auto ("Yes, and auto-accept edits", "Yes, and bypass permissions"), "don't ask again" and "allow all … during this session". The service refuses them from a phone without the confirm. Every other option stays one tap. Decided by: owner ("confirm like the chip").

## Left to the builder

- The segment file's name and its key (the session's stable key that holds and match chains already use).
- Frame field names, inside the shapes above.
- The faint-row and divider look on Pocket and the Mac, inside the app's existing design.
- The exact 100 ms batching, if a measurement shows a better value.
