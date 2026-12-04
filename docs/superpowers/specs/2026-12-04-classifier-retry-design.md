# A step auto mode blocks comes to the builder as one question, and the session is back in auto mode after it

Issue: #609

## Who, and the moment

A builder runs several Claude Code sessions in auto mode from matchblox, and walks away from the desk. In one session, the auto-mode classifier blocks one tool call: an edit or a shell command. The agent gives up on that step or works around it. The builder learns of it only when they read the transcript.

Evidence: the owner's request on 2026-12-04: "if autoclassifier blocks some edit or stuff matchblox auto switches mode tell it to retry then switches back to auto". This session met the block itself on 2026-12-04: auto mode gave no verdict on a read-only Bash call, and the call had to be sent again by hand.

## Why it matters

Today the builder opens the pane, presses Shift+Tab to leave auto mode, tells the agent to retry, then presses Shift+Tab until the footer reads `auto mode on` again. The last step is easy to forget, and a session that stays in accept edits loses the classifier for the rest of its run. Cost: one trip to the pane for each block, and a lost step when nobody is at the desk (estimated, not measured).

## What Claude Code gives (2.1.336, read from its hook help)

- Event `PermissionDenied`: "After auto mode denies a tool call". Input JSON: `tool_name`, `tool_input`, `tool_use_id`, `reason`, plus the common hook fields (`session_id`, `transcript_path`, `cwd`, and `agent_id` inside a subagent).
- Reply: `{"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}` tells the model it may make the call again. The help says "auto mode checks it again". Whether that check uses the mode that is on at that time is not documented: the first call to check proves it.
- Footer strings (2.1.337): `⏵⏵ auto mode on`, `⏸ manual mode on`, `⏵⏵ accept edits on`, `⏸ plan mode on`. Shift+Tab cycles them in that order (the plan's Spike result).

## The experience

1. Auto mode blocks a tool call in a session that matchblox watches in tmux.
2. Claude Code sends `PermissionDenied`. matchblox switches that pane to manual mode and reads the footer until it shows `manual mode on`. A retry is now open for that pane.
3. matchblox replies `retry: true`. The agent makes the call again in the same turn. Nothing is typed into the builder's prompt line.
4. The retried call shows a normal permission prompt, which reaches Needs you like any other prompt. The builder answers it there.
5. The retry closes, and matchblox switches the pane back until the footer shows `auto mode on`, at the first of these: the retried call ends (PostToolUse or PostToolUseFailure of a call whose tool name and input hash match the blocked call), the turn ends (Stop), or another `PermissionDenied` comes from the pane. That second denial gets no retry: the agent sees it as it does today.
6. While a retry is open, manual mode itself asks for every other edit and command in that pane. If the builder declines the retried call, the agent's next calls ask too, until the turn ends and the pane goes back to auto mode.

One block gives at most one retry: a block of a call with the same tool name and input hash, in the same turn (until Stop), gets no second retry. A block inside a subagent is handled the same way, because the mode belongs to the whole session.

When it goes wrong:

- The footer never shows `manual mode on` within the time limit. matchblox replies with no retry and switches the pane back to auto mode. The agent sees the block as it does today.
- The footer never shows `auto mode on`, after a retry or after a failed switch. A Needs-you item for that session, with its own state (a `permission` item of the session comes before it; it comes before a `finished` item), says: "Auto mode did not come back after a retry. Press Shift+Tab in this pane until the footer reads auto mode on." Its one action jumps to the pane. matchblox reads that pane's footer at each later hook event of the pane and every 10 s while the item lasts (the plan, 2026-12-05), and drops the item when it reads `auto mode on`.
- The session runs outside tmux, or the builder types in that pane or has it in copy mode (the typed-text check `TypedAt` and the copy-mode check from `internal/service/peersend.go`; not its busy check, because the pane is always busy here). matchblox sends no keys and replies with no retry. The agent sees the block as it does today.

## Non-goals

- matchblox never switches a session to bypass permissions or don't-ask, and never answers a permission prompt by itself.
- No retry for Cursor: its auto-review prompts instead of blocking, and matchblox already queues prompts.
- Codex and opencode get support in this work only if the test shows that they block. Otherwise #609 records what they do.
- No phone action. This work adds the field on the desk's session row only; the Pocket work draws it.
- No setting to turn this off.

## Anti-goals (failure even if it works)

- A session stays out of auto mode after the retry, and nobody is told.
- A tool call runs with neither auto mode's check nor a question to the builder.
- One block leads to more than one retry.
- Keys reach a pane that is not the blocked session's, or keys change text the builder types.
- A hook event other than `PermissionDenied` gets slower than the 50 ms that `matchblox hook` keeps today (`TestHookStaysUnder50ms`).

## Surfaces

- An agent's tools: matchblox loosens the agent's permission mode for one tool call. The harm is an edit or a command that runs with no check from auto mode and no question to the builder, beyond the one retried call. Its anti-goals are the first three above.
- No other sensitive surface touched. Checked: authentication, money, uploads, webhooks, secrets, CI, personal data. From `PermissionDenied`, the hook sends the tool name, a scrubbed command for Bash (as a Bash PreToolUse sends today) and a hash of the tool name and full input for the match. No file path and no other part of `tool_input` leaves the hook process.

## Rulings

- 2026-12-04 — The retry mode is accept edits, not bypass — because an edit is the common block, and a shell command in accept edits still asks the builder. — the owner. Replaced on 2026-12-05, below.
- 2026-12-05 — The retry mode is manual, not accept edits — because the spike showed that every edit auto mode blocks is outside the working folder, so accept edits asks for it as manual mode does; manual mode also asks for every other edit while the retry is open, with no extra hook. — the owner.
- 2026-12-04 — Claude Code is built now. Codex and opencode are tested for a real block; one that blocks joins this work, and one that does not is recorded in #609 with the reason. Cursor needs nothing — because only Claude Code has a classifier that blocks and a hook for it (checked on Claude Code 2.1.336, Cursor 2026.12.01, Codex 0.172). — the owner.
- 2026-12-04 — Ways: (a) inside the `PermissionDenied` hook: switch, confirm, reply `retry: true`, same turn; (b) after the turn: on Stop, switch and type "retry" into the prompt, which adds a turn and can change text the builder types; (c) a Needs-you card the builder taps, which is not automatic. Pick: (a) — no typed text, and the retry happens before the agent works around the block. — the owner.
- 2026-12-04 — "Auto mode not restored" is a new `queue.Item` state. It shares nothing with #604's review cards — because #604 is in review and its held card is review-specific (mbdiffs, 2026-12-04). — proposed, approved with the spec.
- 2026-12-04 — The phone gets the item as a field on the desk's session row (`proto.PhoneSession`); matchbloxpocket draws it — because the phone renders the desk's list and keeps no rules of its own (matchbloxpocket, 2026-12-04). — proposed, approved with the spec.
- 2026-12-04 — The second read's nine recommendations are applied — because the owner approved them with the spec. — the owner.
- 2026-12-04 — Withdrawn on 2026-12-05 with the switch to manual mode: other tool calls during an open retry get `ask`, which needs the PreToolUse matcher to cover every tool, not only the question tool and Bash — because otherwise a parallel or a following edit runs in accept edits unseen. — proposed, approved with the spec.

- 2026-12-04: spec approved. Decided by: the owner.

## Left to the builder

- How the hook process waits for the service: a longer time limit for `PermissionDenied` only, and its value.
- How many Shift+Tab presses to send, and how to read the footer between them.
- Where the open retry for a pane is kept (the service's memory is enough: no hook reads it).
- How `matchblox setup` adds `PermissionDenied` and `PostToolUseFailure` to the hook events, and how an existing install gets it.
- The name of the new queue state and of the phone field. Tell matchbloxpocket the field name.

## Calls to check

- Does Claude Code take Shift+Tab while a `PermissionDenied` hook runs, and does the retried call use the new mode? Recommendation: prove it with a spike on 2.1.336 before any other task — because the whole way (a) rests on it. Cost if wrong: switch to way (b) and ask the owner again.
- The time limit for the `PermissionDenied` hook. Recommendation: 3 s — because a denial is rare, and a footer redraw takes well under a second (estimated). Cost if wrong: too short, and the switch fails often; too long, and a stuck service holds the agent for that long.
- A PreToolUse hook on every tool call: withdrawn on 2026-12-05, because manual mode asks for every other call itself.
- Does Codex 0.172 with `--approve-for-me` block, or prompt, when its review says no? Recommendation: test it in a scratch repo during the build — because the owner asked for its equivalent. Cost if wrong: Codex builders keep the dead end.
- opencode is not installed on this machine. Recommendation: record in #609 that it is not checked, and why — because installing it only to test is outside this work. Cost if wrong: one more issue later.

## Done when

- [ ] A test feeds a recorded `PermissionDenied` input for a pane whose fake footer moves to `manual mode on`: the reply has `retry: true`, and after the retried call's PostToolUse the keys bring the footer back to `auto mode on`.
- [ ] A test with a fake footer that never returns to `auto mode on` shows the new Needs-you item. When the footer later reads `auto mode on`, the item is gone.
- [ ] A test sends two blocks of the same call in one turn: only the first gets `retry: true`.
- [ ] `TestHookStaysUnder50ms`, extended to PostToolUse and Stop, passes for each of them.
- [ ] A live walk on Claude Code 2.1.336: the walk sends `testdata/hooks/permission-denied.json` through `matchblox hook PermissionDenied` to a live pane in auto mode (the spike found no block on demand). The footer goes to `manual mode on`, then back to `auto mode on` after the next call ends.
- [ ] #609 records what Codex and opencode do when their review says no.

## Cold read

Cold read: 2026-12-04, 1 fresh reader. Blocker 1, major 8, nit 4. Fixed 13, contested 0, for the person 0, declined 0. Second read: 9 left (major 6, nit 3). The owner approved each recommendation on 2026-12-04, and they are applied above:

1. Major — matching "same tool name and input" needs the full `tool_input`, which Surfaces keeps in the hook. Recommendation: the hook keeps a hash of tool name + full input; only the hash leaves the hook process.
2. Major — `peerWait` (peersend.go) also refuses a busy pane, and the pane is always busy here. Recommendation: reuse only its typed-text check (`TypedAt`) and the copy-mode check.
3. Major — `Queue.waiting` holds one item per session. Recommendation: a `permission` item wins over the new item, and the new item wins over `finished`.
4. Major — a second `PermissionDenied` while a retry is open. Recommendation: it gets no retry; matchblox switches back to auto and the agent sees the block.
5. Major — who draws the phone field. Recommendation: this build adds the desk field only; the Pocket work draws it.
6. Major — `TestHookStaysUnder50ms` times only Bash PreToolUse. Recommendation: extend it to PreToolUse of Edit, PostToolUse and Stop.
7. Nit — Surfaces misstates today: the hook sends no file path today. Recommendation: say "the hook sends a scrubbed command for Bash and a hash for the match, and no file path".
8. Nit — no reproducible block for the live walk. Recommendation: the walk falls back to a recorded `PermissionDenied` input sent through `matchblox hook` to a live pane.
9. Nit — "screen sample" is not named. Recommendation: point to the sampler in `internal/sample`.
