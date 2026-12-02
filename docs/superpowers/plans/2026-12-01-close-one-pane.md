Spec: docs/superpowers/specs/2026-12-01-close-one-pane-design.md
Spec approved: 2026-12-01
Test command: go vet ./... && go test -timeout 18m $(go list ./... | grep -v '/internal/demo$')
Plan approved: 2026-12-01 by the owner
Next: builder:review

# Plan: a builder closes one agent's pane beside the list

## File map

- `internal/keycmd/keycmd.go` (change) — `ClosePrefix`, the APC that hands the console a pane id to close, and `ParseClose`.
- `internal/panes/beside.go` (change) — `CloseKeyArgv`: binds `prefix x`; in the console's window it hands the pane id to the console, elsewhere it runs the binding that was there before.
- `cmd/matchblox/main.go` (change) — `homeBinds` installs `CloseKeyArgv` next to `BesideKeysArgv`.
- `internal/app/beside.go` (change) — `closePane`: decides what a close does for each kind of pane, and runs it.
- `internal/app/model.go` (change) — routes the close APC to `closePane`.
- `internal/app/closepane_test.go` (new), `internal/panes/close_test.go` (new), `internal/panes/beside_tmux_test.go` (real tmux), `cmd/matchblox/homebinds_test.go`, `internal/keycmd/keycmd_test.go` (change) — the tests.
- `docs/keys.md`, `CHANGELOG.md`, `www/` (change) — the key for a builder.

## Task 1: the console reads a close request

- **Files:** `internal/keycmd/keycmd.go`, `internal/keycmd/keycmd_test.go`.
- **Test first:** `TestParseCloseReadsOnePaneID`: `ParseClose("\x1b_matchblox;close=%12\x1b\\")` gives `"%12", true`. `"…close=12"`, `"…close=%12;x"` and `"…close="` give `"", false`.
- **Run:** `go test ./internal/keycmd -run TestParseClose`. Before: does not build (`ParseClose` undefined). After: passes.
- **Do:** add `ClosePrefix = "\x1b_matchblox;close="` and `ParseClose(apc string) (pane string, ok bool)`. It accepts only `%` and digits.
- **Done when:** `TestParseCloseReadsOnePaneID` passes.
- **Commit:** `feat(keycmd): the console reads which pane to close`

## Task 2: prefix x hands the pane to the console, in its window only

- **Files:** `internal/panes/beside.go`, `internal/panes/beside_tmux_test.go`, `cmd/matchblox/main.go`, `cmd/matchblox/homebinds_test.go`.
- **Test first (real tmux, as the `ctrl+q` tests do):** `TestCloseKeyActsOnlyInTheConsolesWindow`: with `CloseKeyArgv` bound, `send-keys` of the prefix and `x` in a pane of the console's window makes the console pane receive `ClosePrefix` + that pane's id + `ESC \`, and no pane closes. The same keys in another window run tmux's own binding: its `confirm-before` prompt shows (`display -p '#{client_prompt}'` or the pane still exists until `y`). `TestCloseKeyKeepsTheBindingBefore`: a `prefix x` bound to `display-message before` before the install still runs in another window. A second install does not nest the matchblox binding in itself. `TestHomeBindsTakeOnlyAPaneID` lists the close key.
- **Run:** `go test ./internal/panes -run TestCloseKey` and `go test ./cmd/matchblox -run TestHomeBinds`. Before: does not build. After: passes.
- **Do:** `CloseKeyArgv(before string) []string`. `closeKeyBefore(list string) string` reads the output of `tmux list-keys -T prefix x` and gives the command after `x`, or "" when it is ours or absent. `homeBinds` reads that output once with `ownMux`, and appends `CloseKeyArgv(closeKeyBefore(out))`.
- **Done when:** the three tests pass.
- **Commit:** `feat(panes): prefix x in the console's window goes to matchblox`

## Task 3: a chain pane closes, and the others stay

- **Files:** `internal/app/beside.go`, `internal/app/model.go`, `internal/app/beside_test.go`.
- **Test first:** `TestPrefixXClosesOneChainPane`: a 4-member chain view (panes `%9 %21 %22 %23`); the close APC for `%22`. Asserts: `kill-pane -t %22` runs; `@matchblox_chain` is set to `%9 %21 %23`; `m.chain.on` has 3 members, and the closed member's `chainPlace` is -1; no `kill-session` and no `kill -TERM` runs. `TestPrefixXOnTheAgentPaneOfAChain`: the close of `%9` makes `%21` the agent pane (`@matchblox_beside %21`), kills `%9`, and the chain keeps 3.
- **Run:** `go test ./internal/app -run 'TestPrefixX'`. Before: fails, no `kill-pane`. After: passes.
- **Do:** in `Update`, `ParseClose` on the APC gives `closePaneCmd(pane)`. For a chain member, kill its pane, drop it from `m.chain`, and write `@matchblox_chain`. For the agent pane in a chain, `BesideArgv` names the next member's pane first, then kill. A chain of one member left ends as a plain agent pane (`m.chain = nil`, `@matchblox_chain` unset).
- **Done when:** both tests pass.
- **Commit:** `feat(app): prefix x closes one pane of the chain view`

## Task 4: the last view, an orphan pane, and the list

- **Files:** `internal/app/beside.go`, `internal/app/beside_test.go`.
- **Test first:** `TestPrefixXOnTheLastViewLeavesTheHint`: no chain; the close of `%9` runs `respawn-pane -k -t %9 -- /bin/sh -c <BesideShell>`, kills nothing, and `m.besideShows` is empty. The next ⏎ respawns into `%9` with no `split-window`. `TestPrefixXClosesAnOrphanPane`: the close of `%30` (in the console's window, not named) runs `kill-pane -t %30` only. `TestPrefixXOnTheListClosesNothing`: the close of the console, header and bar panes runs no `kill-pane` and no `respawn-pane`, and the notice is "The list stays open. Ctrl+C in the list quits matchblox."
- **Run:** `go test ./internal/app -run 'TestPrefixX'`. Before: the three fail. After: all pass.
- **Do:** extend `closePaneCmd`: the agent pane with no chain respawns `remote.BesideShell()`; a pane in the console's window that matchblox does not name is killed; the console, `@matchblox_header` and `@matchblox_bar` give the notice. A pane outside the console's window gives no action (the binding's guard keeps it out; this is the second check).
- **Done when:** the three tests pass.
- **Commit:** `feat(app): prefix x keeps the list and leaves one agent pane`

## Task 5: the docs and the landing page

- **Files:** `docs/keys.md`, `CHANGELOG.md`, `www/` or the PR body.
- **Test first:** no test sees prose. Check: `rg -n 'prefix x' docs/keys.md` finds nothing before and one row in "The chain view beside the list" after.
- **Do:** add the `prefix x` row to the chord table. Add an `### Added` entry under `## [Unreleased]`. Run `.github/scripts/landing-guard.sh "<title>" <body-file> origin/main`; edit `www/` when the page lists chain-view keys, else write `Landing page: unchanged because <reason>` in the PR body.
- **Done when:** the check finds the row; the landing guard passes.
- **Commit:** `docs: prefix x closes one pane beside the list`

## Task 6: review

- Load `builder:review` with this plan, the spec and the test command. Also use the running product: open a chain view of 4 and press `prefix x` in each kind of pane.

## Changes during build

- Task 2: `CloseKeyBefore(keys, kept)` also reads `@matchblox_close_before`, and `CloseKeyArgv` writes it. Reason: a second console start reads matchblox's own binding from `list-keys`, and the builder's binding was lost. A pure test, `TestCloseKeyBeforeReadsTheBinding` (`internal/panes/close_test.go`), runs on every OS; the real-tmux tests build on Linux only. `homeBinds` takes `closeBefore`, read once by `closeKeyBefore` in `main.go`.
- Tasks 3 and 4: the function is `closePane`, not `closePaneCmd`, and its tests are in `internal/app/closepane_test.go`, not `beside_test.go`. Reason: the close returns a model and a command, as the other key handlers in `beside.go` do; the new file keeps the close tests together.

## Changes during review (2026-12-02)

The rulings are the person's answers at the review's first question.

- prefix x closes a view only. A view is a pane whose `#{pane_start_command}` holds `remote.ViewMark`. An agent's pane, the builder's own split (also an `ssh` or a `tmux`), the list, an open review and an opening view stay, and the bar says why. Reason: tmux asked y/n before matchblox took `x`; a close with no question must never lose work.
- The list changes after tmux closes the pane, and one close runs at a time (`m.closing`). Reason: a model that changed first kept a pane tmux did not close, and two quick closes wrote a dead pane to `@matchblox_chain`.
- A chain of one closes as the last view. Reason: it panicked.
- `@matchblox_close_before` keeps the builder's whole `list-keys` line, so `-r` and a `\;` list stay, and an unbound `x` stays unbound outside the console's window.
- The landing page is unchanged. Reason: the page is at its 480-word cap (`TestTheLandingIsShort`).
- Out of scope, a follow-up issue: the list before the agent pane opens or from a grouped session, and a restarted console's kept chain.

## Lens findings

- Scope: the APC hand-off and the `atConsole` guard exist (`BeltKeyArgv`, `TapKeysArgv`). Reused; no new mechanism. 9 files, no new module.
- Failure in production: the console is busy or slow, and the APC waits. No change, because the pane closes when the console reads it, and nothing else acts on it.
- Failure in production: a builder rebinds `x` after matchblox starts. No change, because the next console start reads the binding again.
- Regression: `ctrl+q` flip, `g` and `Esc` close of the chain view. Kept by the existing beside tests; Task 3 adds none to them.
- Performance: one `list-keys` at console start; one tmux command list per press.
- Design: the refusal notice rates 8: it says what stays and how to quit. The last-view hint rates 9: it is the start text the builder knows.

## Spec check

| Spec line | Task |
|---|---|
| 2×2 view: one pane closes, three stay, the agent goes on | Task 3: a chain pane closes, and the others stay |
| The last view leaves the start text; next ⏎ makes no split | Task 4: the last view, an orphan pane, and the list |
| The list's pane closes nothing; the bar says how to quit | Task 4 |
| An orphan view pane closes | Task 4 |
| Another tmux window asks tmux's own y/n | Task 2: prefix x hands the pane to the console, in its window only |
| `docs/keys.md` names the key | Task 5: the docs and the landing page |
| Anti-goal: the key ends an agent or its session | Task 3 (no `kill-session`, no `kill -TERM`) |
| Anti-goal: the list's pane closes | Task 4 |
| Anti-goal: matchblox acts in another window | Task 2 |
| Anti-goal: a `▸` on a member no pane shows | Task 3 (`chainPlace` is -1) |
