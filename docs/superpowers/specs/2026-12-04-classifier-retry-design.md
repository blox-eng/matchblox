# A step auto mode blocks comes to the builder as one question, and the session never leaves auto mode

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

1. Auto mode blocks a tool call in a session that matchblox watches.
2. Claude Code sends `PermissionDenied`. matchblox records the blocked call (its tool and a hash of its input) for that pane, and replies `retry: true`.
3. The agent makes the same call again. matchblox's PreToolUse hook sees the recorded call and answers `ask`, once.
4. Claude Code shows a Yes/No permission prompt for that one call, with matchblox's reason. It reaches Needs you like any other prompt. The builder answers it there or in the pane.
5. The session stays in auto mode the whole time. matchblox presses no key in the pane.

One block gives at most one retry: a block of a call with the same tool and input hash, in the same turn (until Stop), gets no second retry. A block while the pane has a retry open gets none, and drops the open one.

When it goes wrong:

- No service answers within the hook's time limit, or the event is not from the pane's own agent. matchblox replies with no retry. The agent sees the block as it does today.
- The agent retries with another input. The hash does not match, so the hook does not ask, and auto mode judges the new call as usual. A record nobody takes ends after 5 minutes.

## Non-goals

- matchblox never changes a session's permission mode, presses no key in its pane, and never answers a permission prompt.
- No retry for Cursor: its auto-review prompts instead of blocking, and matchblox already queues prompts.
- Codex and opencode are not built in this work; #609 records what was checked.
- No new desk row or phone field: the prompt is an ordinary prompt.
- No setting to turn this off.

## Anti-goals (failure even if it works)

- A call auto mode blocked runs with no question to the builder.
- Any call but the retried one is changed: asked when it would not be, or run when it would be asked.
- One block leads to more than one retry.
- A process other than the pane's own agent makes matchblox ask or record anything.
- A hook event other than `PermissionDenied` gets slower than the 50 ms that `matchblox hook` keeps today.

## Surfaces

- An agent's tools: matchblox lets an agent make a blocked call again, and turns that one call into a prompt. The harm is a blocked call that runs unasked, or a forged event that makes matchblox act for another pane. Its anti-goals are the first four above. The retry record lives in the state folder beside `driven.json`, holds no input, only a hash.
- No other sensitive surface touched. Checked: authentication, money, uploads, webhooks, secrets, CI, personal data. From `PermissionDenied`, the hook sends the tool name, a scrubbed command for Bash (as a Bash PreToolUse sends today) and a hash of the tool name and full input for the match. No file path and no other part of `tool_input` leaves the hook process.

## Rulings

- 2026-12-04 — The retry mode is accept edits, not bypass — because an edit is the common block, and a shell command in accept edits still asks the builder. — the owner. Replaced on 2026-12-05, below.
- 2026-12-05 — The retry mode is manual, not accept edits (replaced the same day, below) — because the spike showed that every edit auto mode blocks is outside the working folder, so accept edits asks for it as manual mode does; manual mode also asks for every other edit while the retry is open, with no extra hook. — the owner.
- 2026-12-04 — Claude Code is built now. Codex and opencode are tested for a real block; one that blocks joins this work, and one that does not is recorded in #609 with the reason. Cursor needs nothing — because only Claude Code has a classifier that blocks and a hook for it (checked on Claude Code 2.1.336, Cursor 2026.12.01, Codex 0.172). — the owner.
- 2026-12-04 — Ways: (a) inside the `PermissionDenied` hook: switch, confirm, reply `retry: true`, same turn; (b) after the turn: on Stop, switch and type "retry" into the prompt, which adds a turn and can change text the builder types; (c) a Needs-you card the builder taps, which is not automatic. Pick: (a) — no typed text, and the retry happens before the agent works around the block. — the owner.
- 2026-12-04 — "Auto mode not restored" is a new `queue.Item` state. It shares nothing with #604's review cards — because #604 is in review and its held card is review-specific (mbdiffs, 2026-12-04). — proposed, approved with the spec.
- 2026-12-04 — The phone gets the item as a field on the desk's session row (`proto.PhoneSession`); matchbloxpocket draws it — because the phone renders the desk's list and keeps no rules of its own (matchbloxpocket, 2026-12-04). — proposed, approved with the spec.
- 2026-12-04 — The second read's nine recommendations are applied — because the owner approved them with the spec. — the owner.
- 2026-12-04 — Withdrawn on 2026-12-05 with the switch to manual mode: other tool calls during an open retry get `ask`, which needs the PreToolUse matcher to cover every tool, not only the question tool and Bash — because otherwise a parallel or a following edit runs in accept edits unseen. — proposed, approved with the spec.

- 2026-12-04: spec approved. Decided by: the owner.

- 2026-12-05 — The session never leaves auto mode: matchblox's PreToolUse hook answers `ask` for the one retried call — because the independent review found that manual mode applies the builder's allow rules again (the blocked call could run unasked) and that the way back could pass through bypass; and a spike on Claude Code 2.1.337 showed that a hook's `ask` gives a Yes/No prompt in auto mode, also over a matching allow rule. Ways: (a) ask, never switch; (b) keep switching and add the per-call ask; (c) stop #609. Pick: (a). — the owner.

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

- [ ] A test feeds `testdata/hooks/permission-denied.json` to the service: the reply has `retry: true`, and the next PreToolUse of the same call prints `"permissionDecision":"ask"` once; a second PreToolUse of it prints nothing.
- [ ] A test sends two blocks of the same call in one turn: only the first gets `retry: true`.
- [ ] A PreToolUse of another call, or of another pane, prints no `ask`.
- [ ] A retry request from a process outside the pane gets no retry and records nothing.
- [ ] `TestHookStaysUnder50ms`, extended to PreToolUse of Edit, PostToolUse and Stop, passes for each.
- [ ] A live walk on Claude Code: the recorded input sent through `matchblox hook PermissionDenied` in a live pane, then the same call, shows a Yes/No prompt in Needs you, and the footer reads `auto mode on` throughout.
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
