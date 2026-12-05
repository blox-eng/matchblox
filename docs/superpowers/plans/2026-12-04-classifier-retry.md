Spec: docs/superpowers/specs/2026-12-04-classifier-retry-design.md
Spec approved: 2026-12-04
Test command: go vet ./... && go test -timeout 18m $(go list ./... | grep -v '/internal/demo$')
Plan approved: 2026-12-05 by the owner
Next: builder:build

# Plan: an agent gets past an auto-mode block on its own, and its session is back in auto mode after the one step

## Redesign on 2026-12-05: ask, never switch

The independent review (saved at `~/.config/builder/reviews/matchblox-609/feat-609-classifier-retry.md`) found the mode switch unsafe, and a spike showed a hook's `ask` prompts in auto mode. The owner picked "ask, never switch". This section replaces Tasks 2, 5, 6, 7 and 10 below; Tasks 3, 8, 9, 11 stay.

- **R1: drop the mode switch.** Remove `internal/said/mode.go` and its test and the `testdata/menus/footer-*.txt` files, the auto-off queue state (`StateAutoOff`, `SetAutoOff`, `ClearAutoOff`, its `Merge` branches) and its tests, the desk word and feel, `PhoneSession.AutoOff`, and every Shift+Tab path in `internal/service/retry.go`. Check: `rg -n "AutoOff|switchMode|ModeManual|BTab" internal cmd` finds nothing of this work; the touched packages pass. Commit: `refactor: drop the mode switch, the retry asks instead`.
- **R2: the retry record.** `internal/retry/retry.go`: one `retry.json` in the state folder, written by temp file and rename. `Open(dir, socket, pane, session, hash string, at time.Time) error`, `Take(dir, socket, pane, hash string, now time.Time) bool` (true once, then the record is gone), `Close(dir, socket, pane string) error`, `Has(dir, socket, pane string, now time.Time) bool`. A record older than 5 min counts as gone. Hostile tests first: another pane, another socket, another hash, a stale, missing or corrupt file never `Take`; 1000 `Take` misses on 50 records stay under 5 ms each. Commit: `feat(retry): a blocked call is recorded where the hook reads it fast`.
- **R3: the service records the block.** `Service.PermissionDenied(ev) bool` writes `retry.Open` in `filepath.Dir(s.Spool)` for the event's own socket and pane, keeps the one-retry-a-turn rule (cleared at Stop) and drops an open record on a second block. No key, no screen read. Tests: the reply and the record; the second block; the same call twice in a turn; no `Spool` set, no retry. Commit: `feat(service): a classifier block is recorded for one retry`.
- **R4: the hook asks once.** In `hook()`, every PreToolUse reads `retry.Take` for its socket, pane and `InputHash` before the merge guard; a hit prints `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"matchblox: auto mode blocked this step; you decide"}}`. A guard deny still wins over ask. Tests: the retried call asks once; another call, another pane and a second PreToolUse of the same call print nothing; a Bash call the guard denies prints the deny; `TestHookStaysUnder50ms` for PreToolUse of Edit, PostToolUse and Stop. Commit: `feat(hook): the retried call asks you, once`.
- **R5: setup hooks every tool.** `Events` keeps `PermissionDenied` and drops `PostToolUseFailure`; PreToolUse gets one entry with no matcher. `withHooks` removes each PreToolUse entry that runs `matchblox hook PreToolUse` (checked per entry) and adds the one; entries that run anything else stay. Tests: a new install, an install from the last release, no duplicates on a second run, a builder's own PreToolUse entry kept. Commit: `feat(setup): the PreToolUse hook covers every tool`.
- **R6: docs.** Rewrite the `docs/agents.md` section and the CHANGELOG entry for ask, never switch. Check: `rg -n "Shift\+Tab|manual mode" docs/agents.md CHANGELOG.md` finds nothing of this work. Commit: `docs: a blocked step asks you, and auto mode stays on`.
- **Build note:** R1 lands in R3's commit: the old service `retry.go` used the removed pieces, so the service built only with both. R3's tests were written first and failed at build for that reason.
- **R7: review again** with `builder:review`, the second and last round.

## File map

This map and Tasks 1–14 are the plan before the redesign; the section above says which tasks it replaces and what stays.

- `internal/said/mode.go` (create) — `Mode(screen string) string`: the permission mode a Claude Code footer shows (`"auto"`, `"accept edits"`, `"plan"`, `""`).
- `internal/said/mode_test.go`, `testdata/menus/footer-*.txt` (create) — its tests and the footers the spike captures.
- `internal/hooks/hook.go` (change) — `Parse` reads `PermissionDenied` and `PostToolUseFailure`; `Event` gets `Tool` and `InputHash`.
- `internal/queue/queue.go` (change) — `StateAutoOff`, `SetAutoOff`, `ClearAutoOff`, and the order permission > auto-off > the rest.
- `internal/service/retry.go` (create) — `Service.PermissionDenied` (switch, confirm, open, reply) and `Service.retryEvent` (close, restore, the auto-off item).
- `internal/service/retry_test.go` (create) — its tests, with the service's fake mux.
- `internal/service/service.go` (change) — one line in `Hook` (`s.retryEvent(ev)`), one case in the connection handler for `proto.KindRetry`.
- `internal/proto/proto.go` (change) — `KindRetry`, `RetryReply`.
- `internal/proto/phone.go` (change) — `PhoneSession.AutoOff`, filled in `Phone(doc)` from the queue item's state.
- `internal/mux/muxtest/fake.go` (change) — a test can make a pane's screen change when keys run in it.
- `cmd/matchblox/main.go` (change) — `hook()`: `PermissionDenied` asks the service within `retryTimeout` and prints its reply.
- `cmd/matchblox/hook_test.go` (change) — the reply shapes, and `TestHookStaysUnder50ms` for more events.
- `internal/setup/claude.go` (change) — `Events` gains `PermissionDenied` and `PostToolUseFailure`.
- `internal/app/queue.go` (change) — the desk row for the auto-off item.
- `docs/agents.md`, `CHANGELOG.md` (change) — what a builder sees.

## Task 1: spike — Claude Code takes the mode switch during the hook, and the retry runs in the new mode

- **Files:** none in the repo. Scratch: `$SCRATCH/spike609/` (a git repo, a `.claude/settings.json`, a hook script).
- **Test first:** a manual probe on Claude Code 2.1.336. The hook script, on `PermissionDenied`: `tmux send-keys -t "$TMUX_PANE" BTab`, poll `tmux capture-pane -p` for up to 3 s until it holds `accept edits on` (press again if it shows another mode, at most 4 presses), log its stdin (the `PermissionDenied` input) to `$SCRATCH/spike609/denied.json` and each footer, then print `{"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}`.
- **Run:** start `claude` in a tmux pane in the scratch repo, in auto mode. Ask for a write that auto mode blocks. Try in order: a write to `~/.bashrc.spike609`, a write to a path outside the repo, a `curl … | sh` line. Record which one blocks every time.
- **Pass:** the hook log shows the footer reach `accept edits on`, the transcript shows the same call made again, and the write lands. Capture the footer lines (auto, accept edits, plan) into `testdata/menus/footer-*.txt`. Copy `denied.json`, with its paths replaced by made-up ones, to `testdata/hooks/permission-denied.json`: Task 3 and Task 13 use it.
- **Fail:** the footer does not change while the hook runs, or the retried call is blocked again. Stop the build. Tell the owner, with the logs, and offer way (b) of the spec.
- **Done when:** the plan's "Spike result" section below holds the outcome, the blocked request, the press count and the footer files.
- **Commit:** `test(said): footers of each permission mode, captured from Claude Code 2.1.336`
- **Also (second read):** Files committed: `testdata/menus/footer-*.txt`, `testdata/hooks/permission-denied.json`, and this plan's Spike result section. Record whether the Shift+Tab cycle passes through bypass permissions.

## Task 2: matchblox reads the permission mode from the footer

- **Files:** `internal/said/mode.go`, `internal/said/mode_test.go`.
- **Test first:** `TestModeReadsTheFooter`: each `footer-*.txt` gives its mode; `answered.txt` (`⏵⏵ auto mode on (shift+tab to cycle) · ← 1 agent`) gives `"auto"`; a screen with no footer gives `""`; a transcript line that quotes "auto mode on" above the prompt box gives `""` (only the last lines below the prompt count).
- **Run:** `go test ./internal/said -run TestMode`. Before: does not build. After: passes.
- **Do:** `Mode` reads the lines below the last prompt box, as the other `said` readers do, and matches the footer strings.
- **Done when:** `TestModeReadsTheFooter` passes.
- **Commit:** `feat(said): read the permission mode a footer shows`

## Task 3: the hook reads a classifier block, and the input never leaves it

- **Surface:** an agent's tools.
- **Files:** `internal/hooks/hook.go`, `internal/hooks/hooks_test.go`.
- **Test first:** `TestParsePermissionDenied`: input `{"hook_event_name":"PermissionDenied","session_id":"s","tool_name":"Write","tool_use_id":"t1","tool_input":{"file_path":"/srv/app/.ssh/id_ed25519","content":"KEY"},"reason":"r"}` gives `Name "PermissionDenied"`, `Tool "Write"`, `ToolUseID "t1"`, and a 64-hex `InputHash`. The same input with its keys in another order gives the same hash; another `content` gives another. `TestBlockedInputStaysInTheHook` (hostile): `json.Marshal` of that event contains neither `id_ed25519` nor `KEY`. A Bash block with `GH_TOKEN=[REDACTED] gh pr merge` gives `Command "GH_TOKEN=… gh pr merge"`. `PostToolUse` and `PostToolUseFailure` of the same input give the same hash.
- **Run:** `go test ./internal/hooks -run 'TestParsePermissionDenied|TestBlockedInputStaysInTheHook'`. Before: fails (no `Tool`, no hash). After: passes.
- **Do:** add `Tool string` and `InputHash string` to `Event`. `inputHash(tool string, input json.RawMessage) string`: decode to `any`, encode again (sorted keys), sha256 of the tool name, a zero byte and that text. Fill both, and `ToolUseID`, `AgentID` and the scrubbed Bash `Command`, for `PermissionDenied`, `PreToolUse`, `PostToolUse` and `PostToolUseFailure`. The `reason` field is not read.
- **Done when:** both tests pass, and `go test ./internal/hooks` passes.
- **Commit:** `feat(hooks): read a classifier block and key each call by a hash of its input`
- **Also (second read):** `TestParsePermissionDenied` reads its input from `testdata/hooks/permission-denied.json`; the hostile test keeps its own made-up secret path.

## Task 4: cut on 2026-12-05

Manual mode asks for every other call itself, so no hook reads an open retry. The open retry lives in the service's memory (Task 6).

## Task 5: the queue holds an "auto mode not back" item beside the hook items

- **Files:** `internal/queue/queue.go`, `internal/queue/queue_test.go`.
- **Test first (items read through `Merge` with a sample session for `s`, as the other queue tests do):** `TestAutoOffComesAfterAPromptAndBeforeAFinish`: a Stop hook for `s`, then `SetAutoOff("s", pane, line, since)`: `Items()` shows `StateAutoOff` for `s`. A permission Notification for `s`: `StatePermission`. That prompt ends (PostToolUse): `StateAutoOff` again. `ClearAutoOff("s")`: no item for `s` (the prompt replaced the finished item, as today). `TestAutoOffOutlivesAPromptButNotTheSession`: a UserPromptSubmit keeps the auto-off item (the mode is still wrong); SessionEnd and `Forget` remove it.
- **Run:** `go test ./internal/queue -run TestAutoOff`. Before: does not build. After: passes.
- **Do:** `StateAutoOff = "auto_off"`; a map `autoOff map[string]Item` beside `waiting`; `Merge` builds `Items()` with the order permission > auto-off > the rest. SessionEnd and `Forget` delete from `autoOff`; nothing else does but `ClearAutoOff`.
- **Done when:** the test passes, and `go test ./internal/queue` passes.
- **Commit:** `feat(queue): a session whose auto mode did not come back waits for you`
- **Also (second read):** `SetAutoOff(id, pane, line string, since time.Time)`. The auto-off item shows in every `Merge` branch except a menu or a permission prompt, also while the session works: it is about the mode, not a wait. The `UnseenGrace` cleanup clears `autoOff` too. Test both.

## Task 6: a block switches the pane to manual mode and answers retry, once

- **Surface:** an agent's tools.
- **Files:** `internal/service/retry.go`, `internal/service/retry_test.go`.
- **Test first (fake mux, its screen moves to the next footer on each `BTab`):** `TestBlockRetriesInManualMode`: a `PermissionDenied` for pane `%5` whose footer reads auto: the mux gets `BTab` only for `%5`, until the screen reads manual; the reply is `Retry: true`; the service holds the block's hash as the pane's open retry. Hostile and edge cases, each with reply `Retry: false` and no keys: the event has no pane; the pane is in copy mode; `TypedAt` is 1 s ago; the footer does not read auto when the block comes (keys on an unknown mode could move it anywhere); the event comes from another tmux server than the builder's (pane ids repeat across servers; the stoker's panes are left out, as in `askGo`); the same hash was retried earlier in this turn. `TestSecondBlockClosesTheOpenRetry`: a block while a retry is open for `%5` (two blocks at once) gets `Retry: false`, closes the record, and the keys bring the footer back to auto. `TestBlockGivesUpAndRestores`: a screen that never reads manual within the deadline: the reply is `Retry: false`, and the keys bring the footer back to auto.
- **Run:** `go test ./internal/service -run 'TestBlock'`. Before: does not build. After: passes.
- **Do:** `func (s *Service) PermissionDenied(ctx context.Context, ev hooks.Event) proto.RetryReply`. It handles a block while a retry is open itself (close, restore, `Retry: false`): a `PermissionDenied` reaches the service only as `KindRetry`, never through `Hook`. It checks the guards above (the `InMode` and `TypedAt` checks of `peerWait`, not its busy check), sends `s.mux().Keys(ev.Pane, "BTab")` through `s.Actions.Do`, and reads `said.Mode` from `s.mux().Screens` every 50 ms after each press: at most the spike's press count (4 if the spike found fewer), all within `retryDeadline = 2500 * time.Millisecond`, so that the reply, the give-up and its restore all come before the hook's 3 s. Then it keeps the open retry (pane, socket, hash, time) in memory, under `s.mu`. The hashes retried in the turn are kept in memory per session and cleared at Stop; a restart forgets them, which allows at most one more retry. Extend `muxtest.Fake` so that a test can move a pane's screen when keys run in it.
- **Done when:** the tests pass.
- **Commit:** `feat(service): a classifier block retries once in manual mode`
- **Also (second read):** at most 6 presses and `retryDeadline` (2.5 s). If any footer on the way reads bypass permissions, stop at once, press on to auto, and give no retry (test it). In tests, move the screen in the test's `Actions` runner, not in `muxtest.Fake`. The action: label `"auto mode retry"`, `Destructive: false`.

## Task 7: the pane goes back to auto mode after the retry, or a Needs-you item says so

- **Surface:** an agent's tools.
- **Files:** `internal/service/retry.go`, `internal/service/retry_test.go`.
- **Test first:** `TestRetryClosesAndRestores`: with a retry open for `%5`, each of PostToolUse with the block's hash, PostToolUseFailure with the block's hash, Stop, and a second `PermissionDenied` closes the record and sends `BTab` until the footer reads auto. A PostToolUse with another hash closes nothing. `TestAutoOffWhenTheFooterStays`: a footer stuck on accept edits: the queue shows `StateAutoOff` for the session, with `LastLine` "Auto mode did not come back after a retry. Press Shift+Tab in this pane until the footer reads auto mode on." A later hook event of `%5` clears it when the screen reads auto, and so does the recheck timer.
- **Run:** `go test ./internal/service -run 'TestRetryCloses|TestAutoOff'`. Before: fails. After: passes.
- **Do:** `func (s *Service) retryEvent(ev hooks.Event)`, called first in `Hook`: it closes and restores on the events above, and on any event of a pane with an auto-off item it reads that pane's screen and clears the item on auto. While any auto-off item exists, a timer reads only those panes every 10 s (`autoOffRecheck`) and stops when none is left. The sampler is not changed.
- **Done when:** both tests pass.
- **Commit:** `feat(service): the session returns to auto mode after its retry`
- **Also (second read):** the second `PermissionDenied` is Task 6's, not a `Hook` event: drop it from this test. The restore runs in a goroutine, so `Hook` is not delayed; the same 6-press, 2.5 s limit and the same bypass stop apply.

## Task 8: the hook asks the service for the retry

- **Surface:** an agent's tools.
- **Files:** `internal/proto/proto.go`, `internal/service/service.go`, `cmd/matchblox/main.go`, `cmd/matchblox/hook_test.go`.
- **Test first:** `TestHookPermissionDeniedPrintsRetry`: a fake service that answers `Retry: true` makes `hook` print exactly `{"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}`. `Retry: false`, no service, or a service that does not know `KindRetry` (an older service): `hook` prints nothing, within `retryTimeout`. `TestHookStaysUnder50ms` runs PreToolUse of Bash, PostToolUse and Stop, each under 50 ms.
- **Run:** `go test ./cmd/matchblox -run 'TestHookPermissionDenied|TestHookStaysUnder50ms'`. Before: fails. After: passes.
- **Do:** `proto.KindRetry`, `proto.RetryReply{Retry bool}`. The connection handler answers `KindRetry` with `s.PermissionDenied`. In `hook()`: `PermissionDenied` asks over the socket within `retryTimeout = 3 * time.Second` and prints the reply.
- **Done when:** the tests pass.
- **Commit:** `feat(hook): a blocked call asks the service for its retry`
- **Also (second read):** the `KindRetry` case applies `onServer` and `hookFrom(pid, ev)` as `KindHook` does; `TestRetryFromAnotherProcessIsRefused` (surface, hostile): a request from a pid outside the pane gets `Retry: false` and no keys. A `PermissionDenied` is never spooled; a `PostToolUseFailure` spools as a PostToolUse does. The request uses `transport.Ask`, as `KindNews` does.

## Task 9: setup installs the new hooks, on a new and an existing install

- **Files:** `internal/setup/claude.go`, its test file.
- **Test first:** `TestAddHooksAddsClassifierRetry`: an empty settings file gets `PermissionDenied` and `PostToolUseFailure` entries. A settings file from the last release gets the same, keeps every other entry, and gets no duplicate on a second run.
- **Run:** `go test ./internal/setup -run TestAddHooksAddsClassifierRetry`. Before: fails. After: passes.
- **Do:** extend `Events`. The PreToolUse matchers stay as they are.
- **Done when:** the test passes.
- **Commit:** `feat(setup): install the hooks the classifier retry reads`

## Task 10: the desk shows the item, and the phone gets the field

- **Files:** `internal/app/queue.go` and its test; `internal/proto/phone.go` and its test.
- **Test first:** `TestAutoOffRowSaysTheFix`: a queue with an auto-off item renders a Needs-you row with the session name and the item's line, and ⏎ jumps to the pane. `TestPhoneSessionCarriesAutoOff`: the phone list for that session has `auto_off: true`.
- **Run:** `go test ./internal/app -run TestAutoOffRow` and `go test ./internal/proto -run TestPhoneSessionCarriesAutoOff`. Before: fails. After: passes.
- **Do:** label the state; add `AutoOff bool \`json:"auto_off,omitempty"\`` to `PhoneSession` and fill it. Tell the matchbloxpocket session the field name.
- **Done when:** both tests pass.
- **Commit:** `feat(app): the desk shows a session whose auto mode did not come back`
- **Also (second read):** the fill is in `Phone(doc, host)`.

## Task 11: Codex and opencode are checked

- **Files:** none in the repo.
- **Do:** in a scratch repo, run `codex --approve-for-me` and ask for the same blocked request as Task 1. Record whether its review blocks the call or raises a prompt. opencode: record "not installed on the build machine; not checked".
- **Done when:** the plan's "Codex and opencode result" section holds the draft comment for #609 with both results. It is posted after the owner's yes. If Codex blocks, stop and plan its tasks with the owner before Task 12.

## Task 12: the docs say what a builder sees

- **Files:** `docs/agents.md`, `CHANGELOG.md`.
- **Do:** one short section: what happens on a block, the one retry, manual mode only, the Needs-you item and its fix. One CHANGELOG line under Unreleased.
- **Done when:** `go test ./internal/docscheck` passes.
- **Commit:** `docs: an auto-mode block comes to you as one question`

## Task 13: the live walk

- **Do:** build the binary, run `matchblox setup` on the build machine, restart the service, open a Claude Code session in auto mode in tmux, and ask for the request that Task 1 found. If Task 1 found none that blocks every time, send `testdata/hooks/permission-denied.json` (from Task 1) through `matchblox hook PermissionDenied`, with `TMUX` and `TMUX_PANE` set to that pane.
- **Done when:** the write lands, the footer reads `auto mode on` afterwards, and a Bash block shows a prompt in Needs you. The plan records what was seen.
- **Also (second read):** on the fallback path, done means the footer goes to manual, then back to auto. The Bash-prompt line drops when Task 1 found no Bash block.

## Task 14: review

- **Do:** load `builder:review` on the branch, against the spec and with the test command above.
- **Done when:** no open Critical or Important finding.

## Spike result

Run on 2026-12-05 with Claude Code 2.1.337 (it updated itself from 2.1.336), in a separate tmux server.

- **Shift+Tab during a hook: proven.** A PreToolUse hook on Write pressed BTab; the footer went from `auto mode on` to `accept edits on` in about 130 ms, while the hook still ran.
- **The next check uses the new mode: proven.** The Write that the hook switched for was checked in accept edits: it showed accept edits' own prompt, not auto mode's verdict.
- **The cycle:** auto → manual → accept edits → plan → auto. Auto to accept edits is 2 presses through manual; back is 2 presses through plan. Bypass is not in the cycle on this machine. The manual footer has no "(shift+tab to cycle)".
- **No block on demand.** Auto mode passed a new file beside `~/.bashrc`, `curl … | sh` to an `.invalid` host, and, with a `hard_deny` rule loaded through `--settings` (shown by `claude auto-mode config`), a write and three shell commands that named the rule's word. Auto mode weighs the user's explicit request; a block needs an action the agent takes on its own.
- **Writes inside the working folder never reach the classifier** in auto mode, and accept edits allows writes only inside the working folder. So every edit auto mode blocks is outside the folder, and its retry in accept edits shows a prompt. Shell commands prompt too. The retry never passes on its own; it turns the block into a question. This contradicts the spec's experience step 4 ("an edit goes through") and its first done-when line: taken to the owner.
- **Test data:** `testdata/menus/footer-{auto,accept-edits,plan,manual}.txt` are captured. `testdata/hooks/permission-denied.json` is built from the hook help's documented fields with made-up paths, because no real `PermissionDenied` fired.

## Codex and opencode result

Run on 2026-12-05.

- **Codex 0.172:** not checked. `--approve-for-me` "routes approval requests through automatic review using the workspace-write sandbox" (its help). In a scratch repo, started with `--approve-for-me` in a separate tmux server, the TUI queued the request ("Queued follow-up inputs") and never started a turn in about 3 minutes, also after a second send. Its one warning said it ran in embedded mode. So it is unknown whether its review blocks a call or turns it into a prompt.
- **opencode:** not installed on the build machine; not checked.
- **Cursor 2026.12.01:** its help says auto-review "prompts for the rest": no block, nothing to build.

Draft comment for #609 (posted only after the owner's yes):

> Checked on 2026-12-05. Claude Code 2.1.337: built (the retried call asks you; the session stays in auto mode). Cursor: its auto-review turns a no into a prompt, so there is no dead end. Codex 0.172: not checked, the TUI did not start a turn in the probe. opencode: not installed on the build machine, not checked. A Codex or opencode block can get its own issue once someone can reproduce one.

- 2026-12-05 (matchbloxpocket): with the redesign there is no new queue state; a PreToolUse `ask` is an ordinary prompt, which Needs you and #606's desklist already show. Nothing to add when #606 lands.

## Lens findings

- Engineering: two calls blocked at the same moment. Changed Task 6: the second gets no retry while one is open.
- Engineering: a stale `retry.json` after a crash would make every call ask. Changed Task 4: a record older than 5 min is ignored. (Task 4 cut on 2026-12-05.)
- Engineering: the hook holds the agent up to 3 s. No change, because it happens only on a block, and the hook prints nothing if the service is slow.
- Architecture: a new hook against an older service. Changed Task 8: an unknown `KindRetry` gives no retry within the timeout.
- Architecture: `service.go` is changed by #604 and #606 too. No change, because this plan adds one line in `Hook` and one case in the handler, as the peers agreed.
- Engineering (cold read): the auto-off item needs fresh screens, and the sampler reads none. Changed Task 7: the pane's own events and a 10 s timer for those panes only.
- Architecture (cold read): pane ids repeat across tmux servers. Changed Task 6: only the builder's server gets a retry.
- Design: the Needs-you line is the spec's text, and its action is the existing jump to the pane. No change.

## Spec check

| Spec line | Task |
|---|---|
| Done: a recorded block retries, footer back to auto | Task 6, Task 7 |
| Done: a stuck footer shows the item, which clears on auto | Task 7, Task 10 |
| Done: two blocks of one call in a turn, one retry | Task 6 |
| Done: under 50 ms for PostToolUse and Stop | Task 8 |
| Done: live walk on 2.1.336 | Task 1, Task 13 |
| Done: #609 records Codex and opencode | Task 11 |
| Anti: session stays out of auto mode unseen | Task 7 |
| Anti: a call runs with no check and no question | Task 6 (manual mode asks), Task 7 |
| Anti: more than one retry for one block | Task 6 |
| Anti: keys to the wrong pane, or into the builder's typing | Task 6 |
| Anti: other hook events slower than 50 ms | Task 8 |
| Surface: an agent's tools (input stays in the hook) | Task 3 |

## Changes during build

- 2026-12-05: the retry mode is manual, not accept edits (the owner, after the spike). Cut Task 4 and the per-call ask of Tasks 8 and 9; Tasks 6, 7, 12 and 13 target manual mode. From auto, manual is 1 press; back is 3 presses (manual → accept edits → plan → auto). The restore passes through accept edits for well under a second (estimated); the spec accepts it, because the retried call has ended by then.
- 2026-12-05: `PermissionDenied` returns `bool` in Task 6; Task 8 wraps it in `proto.RetryReply`, so the wire type lands with the wire. Task 6 also holds `closeRetry` and `restoreAuto` (its give-up and its second-block paths need them) and `TestStuckRestoreWaitsForYou`; Task 7 keeps the close events, the wiring into `Hook` and the recheck.
- 2026-12-05: Task 6's stuck-restore test found that Task 5's auto-off item showed only for a hooked session. Fixed in its own commit, with `TestAutoOffShowsForASessionWithNoHooks`.
- 2026-12-05: the security review found that Shift+Tab at a permission prompt picks "Yes, and always allow". Every press now checks the pane first (no prompt, no question, no copy mode, no typing), one switch runs per pane, and the auto-off line names the mode the footer reads (3dfc51c6). The background recheck presses only while the session is idle and the footer still reads the mode matchblox left; a mode a person picked is left alone (8286924c).
- 2026-12-05: the owner kept the restore right after the retried call, not at the end of the turn. This accepts a window of a few ms between the screen check and the press in which a new prompt could open; the agent is usually waiting on the model then. Also accepted: the way back from manual passes through accept edits for well under a second (estimated).
- 2026-12-05: Task 1 committed the test data under Claude Code 2.1.337, which updated itself from 2.1.336.

## Calls

- The plan lives in `docs/superpowers/plans/`, as the other matchblox plans do.
- Task 11 posts to #609 only after the owner's yes.

## Cold read

Cold read: 2026-12-04, 1 fresh reader. Blocker 2, major 6, nit 6. Fixed 13, contested 0, for the person 0, declined 1. Second read: 16 left (major 7, nit 9). The owner approved each recommendation on 2026-12-05; they are applied in the tasks as "Also (second read)" lines:

1. Major — a Bash call that accept edits allows runs unasked during an open retry. Recommendation: Bash PreToolUse reads `retry.Decide` too, before the merge guard (Task 8).
2. Major — `KindRetry` must check the caller. Recommendation: the case applies `onServer` and `hookFrom(pid, ev)` as `KindHook` does; a test from a pid outside the pane gets `Retry: false` and no keys (Task 8, surface test).
3. Major — `auto_off` while the session works. Recommendation: it shows in every `Merge` branch except a menu or a permission prompt, because it is about the mode, not a wait (Task 5).
4. Major — press limits. Recommendation: at most 6 presses and 2.5 s in both directions (switch and restore). If any footer on the way reads bypass permissions, stop at once, press on to auto, and give no retry (Tasks 6, 7).
5. Major — restore timing. Recommendation: `retryEvent` starts the restore in a goroutine; `Hook` is not delayed (Task 7).
6. Major — the live walk's fallback cannot land a write. Recommendation: on the fallback, the done-when is "the footer goes to accept edits, then back to auto", and the Bash prompt line drops when no Bash block is found (Task 13).
7. Major — the spool. Recommendation: a `PermissionDenied` is never spooled (no service, no retry); a `PostToolUseFailure` spools as a PostToolUse does (Task 8).
8. Nit — Task 1 commits files. Recommendation: list them under its Files.
9. Nit — Task 3 uses the recorded input. Recommendation: its test reads `testdata/hooks/permission-denied.json`.
10. Nit — Task 7 names a second denial among `Hook` events. Recommendation: drop it there; Task 6 covers it.
11. Nit — the spec says sampler pass. Recommendation: change the spec line to "the pane's events and a 10 s recheck", as the plan does.
12. Nit — where keys run in tests. Recommendation: move the screen in the test's `Actions` runner, not in `muxtest.Fake`; label `"auto mode retry"`, `Destructive: false`.
13. Nit — `runsMatchblox` checks a slice. Recommendation: call it per entry; an entry that mixes matchblox and a builder's command keeps the builder's command.
14. Nit — signatures. Recommendation: `Phone(doc, host)`; `Get(dir, socket, pane) (Record, bool)`, `Close(dir, socket, pane) error`, `SetAutoOff(id, pane, line string, since time.Time)`; the request uses `transport.Ask` as `KindNews` does.
15. Nit — `autoOff` leaks for vanished sessions. Recommendation: the `UnseenGrace` cleanup clears it too.
16. Nit — the header's `Next:`. Recommendation: leave it; `build` reads `Plan approved:` first.

- Declined (nit): Tasks 1 and 13 need a live Claude Code in tmux. That is the point of both tasks, and the build runs in such a session.
