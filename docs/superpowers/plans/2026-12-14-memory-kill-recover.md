Spec: https://github.com/blox-eng/matchblox/issues/664 (needs #565, fixed in the same PR)
Spec approved: 2026-12-14
Test command: scripts/validate.sh (per task: go test ./internal/<pkg>/... -run <Test>)
Plan approved: 2026-12-14 by owner
Next: builder:build

# A session the OS kills for memory comes back on its own

**Who and when.** A builder runs many agent sessions on one host and is away from the desk. The OS kills one agent for memory. Today the agent stops until the builder comes back. After this change, matchblox opens the same conversation again within seconds, in the same pane when the pane is still there, and tells the builder once.

**Rulings.**
- 2026-12-14: spec approved. Decided by: owner ("fix both in one PR"). The spec is issue #664 as written. #565 is its first part.
- 2026-12-14: the cause is read only when a session ends, never on a timer. Why: CONTRIBUTING caps the idle service at 1 % of one core.
- 2026-12-14: an end whose cause matchblox cannot read is not recovered, and its row says why and the fix. Why: tenet 7. A guess could bring back a session that the builder ended.

**Non-goals** (from #664): no recover of a session the builder ended; no kill or pause of other sessions to free memory; no change to systemd-oomd limits; no recover after server loss or reboot (#215, #92); no restore across harnesses (#509).

## File map

- `internal/mux/list.go` (change): `PaneFormat` also reads `#{pane_dead_status}` and `#{pane_dead_signal}`. `mux.Pane` gets `DeadStatus` and `DeadSignal`. `parsePanes` requires exactly 14 fields (it requires exactly 12 today, `list.go:94`).
- `internal/sample/tmux.go` (change): `sample.Pane` carries `Dead`, `DeadStatus` and `DeadSignal`. `TmuxPanesOn`, `PaneFormat` and `ParsePanes` keep them.
- `internal/recovery/recovery.go` (change): an `Entry` keeps the agent `PID`, its cgroup `Unit`, `Dead`, and `Killed` (when the OS killed it for memory). `Update` keeps a dead pane's entry and returns the entries that ended in this sample.
- `internal/recovery/history.go` (change): `RecordedID(configDir, pid)` reads `sessionId` from `<configDir>/sessions/<pid>.json`.
- `internal/memkill/memkill.go` (create): finds whether the OS killed one ended agent for memory. It reads the systemd journal, the kernel log or the macOS unified log through an injected runner. It does not import `sample`, `service` or `app`.
- `internal/memkill/memkill_test.go` (create): parser tests on fixture lines.
- `testdata/memkill/` (create): fixture log lines with generic names (`desk`, pids that the tests choose).
- `internal/config/config.go` (change): the `[recover]` section, its defaults and its checks.
- `config.example.toml` (change): the `[recover]` section, commented, with the defaults.
- `internal/service/recover.go` (change): `recordable` passes dead panes and the agent pid and unit. `recoverRow` respawns a dead pane in place.
- `internal/service/memkill.go` (create): the service loop. It handles each end, asks `memkill` for the cause, counts kills, waits for `delay` and for memory, and recovers. It also publishes the state and keeps the per-session switch.
- `internal/state/state.go` (change): `Doc.Recovered`, one entry for each recovered or waiting conversation: name, pane, count, last kill time and state (`back`, `waiting for memory`, `off`, `cause unknown`).
- `internal/push/sender.go` (change): one buzz for each recovery, like `reviewBuzz`.
- `cmd/matchblox/cli.go` (change): `sessions --json` gets `recovered`. The text line gets ` r<n>`.
- `internal/app/keys.go`, `model.go`, `sidekeys.go`, `keysheet.go` (change): key `b` on a list row turns memory recover off and on for that session.
- `internal/service/actions.go`, `hands.go` (change): the act `memrecover:<pane>`.
- `docs/console.md`, `docs/keys.md`, `CHANGELOG.md`, `www/` (change): the docs, the changelog and the landing page.

## Tasks

### Task 1: the sampler sees a dead pane

- **Files:** `internal/mux/list.go`, `internal/sample/tmux.go`, their tests.
- **Test first:**
  - `TestParsePanesReadsDead` (`internal/sample`): a line that ends in `\t1\t\t9` parses as `Dead: true, DeadStatus: 0 (none), DeadSignal: 9`. A line that ends in `\t1\t3\t` parses as `DeadStatus: 3, DeadSignal: 0`. An old line with 10 fields parses as `Dead: false`.
  - `TestMuxParsePanesExact14` (`internal/mux`): a window name with a tab gives 15 fields and the line is refused, as the 12-field rule refuses it today (learning `mux-parsepanes-exact-12`).
  - `TestTmuxPanesOnSeesADeadPane` (real tmux, `tmuxtest.Server`): `set -g remain-on-exit failed`, a pane runs `sh -c 'kill -9 $$'`. `TmuxPanesOn` lists it with `Dead` set, `DeadSignal` 9 and no `DeadStatus`. Measured on tmux 3.4 on 2026-12-14: `dead=1 st= sig=9`.
- **Run:** `go test ./internal/sample/ ./internal/mux/ -run 'Dead'`. Before: it fails to compile (no field). After: it passes.
- **Do:** append `#{pane_dead_status}\t#{pane_dead_signal}` to `mux.PaneFormat`. An empty value parses as 0. Write `Dead`, `DeadStatus` and `DeadSignal` in `TmuxPanesOn`, and append them to `sample.PaneFormat`. `sample.ParsePanes` reads 13 fields and accepts 10.
- **Done when:** both tests pass, and `go test ./internal/...` is green.
- **Commit:** `feat(sample): a pane whose agent died shows as dead, with its exit status`

### Task 2: a dead pane keeps its place in the recovery record (#565)

- **Files:** `internal/recovery/recovery.go`, `recovery_test.go`, `internal/service/recover.go`, `recover_test.go`.
- **Test first:**
  - `TestADeadPaneKeepsItsAgent`: `Update([a], alive)`, then `Update(nil, dead={a's key}, alive)`. The record holds `a` with `Dead: true`, also after a reopen of the file.
  - `TestAQuitAgentLeavesTheRecord` stays as it is and passes. A pane that is gone (not dead) still leaves.
  - `TestUpdateReturnsWhatEnded`: the second `Update` returns `[a]` once. A third `Update` with the same state returns nothing.
  - `TestRecordableKeepsPIDAndUnit` (service): a session with PID 4242 and cgroup unit `tmux-spawn-1.scope` makes an entry with both.
  - `TestRecoverFindsADeadPaneOnALiveServer` (service): publish `web`, then publish a snapshot where pane `%4` is dead on the same server. `matchblox recover web` has a row `ready`, not "no session web in the recovery record". This is the done-when line of #565.
- **Run:** `go test ./internal/recovery/ ./internal/service/ -run 'Dead|Ended|Recordable'`. Before: it fails. After: it passes.
- **Do:**
  - `Entry` gets `PID int`, `Unit string`, `Dead bool` and `Killed time.Time` (all `omitempty`).
  - `Update(live []Entry, dead map[string]bool, alive map[string]string, now time.Time) (ended []Entry, err error)`. `dead` is the set of entry keys whose pane is dead.
  - An entry not live on a live server stays when its key is in `dead`, or when it has `Killed` set. Otherwise it leaves, as today.
  - `ended` is each entry that was live in the last `Update` and is not live now, while its server still runs.
  - `recordable` also returns the dead set. It reads the unit from the session's cgroup (`procfs.FS.Cgroup(pid)`, the last path part).
  - The service keeps the `ended` list for Task 6.
  - Chains: `waitingLocked` also counts a `Dead` or `Killed` entry as "waits for recover" (`chains.go:543`). Add a test that a chain member in a dead pane shows as waiting.
- **Done when:** the five tests and the chain test pass. The old recovery tests are green.
- **Commit:** `fix(recover): a pane killed under memory pressure stays in the recovery record (#565)`

### Task 3: recover opens a dead pane again in place

- **Files:** `internal/service/recover.go`, `recover_test.go`, `recover_tmux_test.go`.
- **Test first:**
  - `TestRecoverRespawnsADeadPane`: a dead entry `web` in `%4`. `recover web` runs one `respawn-pane -k -t %4 -c <dir> … claude --resume x1` and no `new-session`. The row is `reopened`, `As: web`.
  - `TestRecoverDoesNotRespawnALivePane` (guard): the pane is live again when the step runs (`TmuxOut` says `pane_dead` 0). Recover runs no respawn, and the row says that the pane runs something again.
  - `TestRecoverEndsASessionWhoseAgentIsDead` stays and passes. It covers the agent that recover started and that died at once. That path still never respawns.
  - Real tmux `TestRecoverRespawnsTheSamePane`: `remain-on-exit failed`. The fake agent is killed with `kill -9`. After the publish and the recover, the same pane id runs the fake agent with `--resume x1`.
- **Run:** `go test ./internal/service/ -run 'Respawn'`. Before: it fails (new-session runs). After: it passes.
- **Do:** in `recoverRow`, when `e.Dead` and the pane is still listed and dead, and `same_pane` is true (the CLI recover always uses true): build `mux.Respawn(pane, dir, env, launch)`, which is the guarded step. Just before the step runs, check again through `ListStrict` (never `List`, which reads a tmux error as no panes: learning `mux-list-failopen-after-start`) that the pane is still dead and has the same id (CONTRIBUTING: "a guard that is checked again just before it runs"). Also check that no live process holds the conversation (`recovery.OpenIn`, `recover.go:369`), so that two copies of one `--resume` never run (herdr `resume.rs:194`, orca `saved-resume-admission.ts:48`). Otherwise use the path of today, with `freeName`.
- **Done when:** the four tests pass.
- **Commit:** `feat(recover): a dead agent pane opens its conversation again in the same pane`

### Task 4: resume the conversation that the agent itself recorded

- **Files:** `internal/recovery/history.go`, `history_test.go`, `internal/service/recover.go`.
- **Test first:**
  - `TestRecordedID`: `<dir>/sessions/4242.json` holds `{"sessionId":"x2"}`, so it returns `x2`. A missing file, a broken file or an empty id returns `""`.
  - Hostile: `pid` is 0 or negative. It reads no file (no `sessions/0.json` or `-1.json`).
  - `TestRecoverUsesTheRecordedID` (service): the entry has `x1` and PID 4242. `sessions/4242.json` says `x2`. The resume argv has `x2`.
  - `TestAClearMovesTheRecordToTheNewID`: `Update` with `x1`, then the same pane with `x2`. The record holds `x2` only. This is the `/clear` done-when line.
- **Run:** `go test ./internal/recovery/ ./internal/service/ -run 'Recorded|Clear'`. Before: it fails. After: it passes.
- **Do:** `RecordedID(configDir string, pid int) string`. It reuses the `registryEntry` shape. `recoverRow` uses it when `e.PID > 0` and it returns an id that is not empty. Otherwise it uses `e.ConversationID`. Claude only; codex and cursor keep `ConversationID`.
- **Done when:** the four tests pass.
- **Commit:** `fix(recover): resume the conversation id that the agent recorded, also after /clear`

### Task 5: matchblox tells a memory kill from a calm end

- **Files:** `internal/memkill/memkill.go`, `memkill_test.go`, `testdata/memkill/*`.
- **Test first** (all on fixture text through an injected `Run func(ctx, argv) ([]byte, error)`):
  - `TestOomdScopeKill`: the user journal JSON has a record with `USER_UNIT=tmux-spawn-1.scope`, `SYSLOG_IDENTIFIER=systemd`, `MESSAGE_ID=d9b373ed55a64feb8242e02dbe79a49c` and the message `Failed with result 'oom-kill'.` at 01:39. `Cause(End{Unit: "tmux-spawn-1.scope", PID: 4242, Since, Until})` returns `Kill{At: 01:39, By: "systemd-oomd"}, true`. The fixture shape is copied from a real record on this host (2026-12-14 01:02, names made generic).
  - `TestOomdKilledInUnit`: a record with `MESSAGE_ID=d989611b15e44c9dbf31e3c81256e4ed`, `systemd-oomd killed 3 process(es) in this unit.` for the unit. It matches.
  - Hostile `TestAnEchoedLineIsNotAKill`: a record from `SYSLOG_IDENTIFIER=python3` whose message quotes the oom-kill line for the unit (a watcher script writes such echoes on the host of #664). It does not match. Only records from the systemd manager count.
  - `TestUnitFromStartedRecord`: the entry has no unit (the cgroup read failed). The record `Started tmux-spawn-1.scope - tmux child pane 4242 launched by process 99.` gives the unit for PID 4242. Then the kill matches.
  - `TestKernelOOM`: a kernel line `Out of memory: Killed process 4242 (claude)` matches PID 4242. A line for a child pid listed in `End.Children` also matches.
  - `TestMacJetsam`: a unified log line with a jetsam or memorystatus kill for pid 4242 matches.
  - Hostile `TestNearMissesDoNotMatch`: pid `42420` or `424` does not match `4242`. Unit `tmux-spawn-10.scope` does not match `tmux-spawn-1.scope`. A line outside `Since..Until` does not match.
  - `TestNoLogIsUnknown`: the runner fails (no journalctl, or permission denied). `Cause` returns `ErrUnreadable` with a fix line ("add your user to the systemd-journal group" or "run `sudo sysctl kernel.dmesg_restrict=0`"), never `false, nil`.
  - `TestCalmEndHasNoKill`: the logs have no line for this end. It returns `false, nil`.
- **Run:** `go test ./internal/memkill/`. Before: the package does not exist. After: it passes.
- **Do:** `Cause(ctx, End) (Kill, bool, error)`, with a 3 s bound. On Linux: `journalctl --user -q -o json --no-pager --since @<s> --until @<u> -u <unit>` (with no unit: the same without `-u`, filtered to the `Started … tmux child pane <pid>` record first). Parse JSON and match `SYSLOG_IDENTIFIER=systemd` plus the two `MESSAGE_ID`s, never free text. Then `journalctl -k -q -o json …` for the kernel lines (`_TRANSPORT=kernel`). The cgroup counter `memory.events oom_kill` is not used: systemd-oomd kills do not raise it (orca `linux-oom-kill-reader.ts`, and measured 0 on this host after two oomd kills). Without journalctl: `dmesg`. On macOS: `log show --style compact --start … --end … --predicate 'eventMessage CONTAINS "jetsam" OR eventMessage CONTAINS "memorystatus"'`. Argv lists only. No shell string is built from data. Words match exactly (`\bpid\b`, the full unit name).
- **Done when:** the seven tests pass. `arch_test.go` is green.
- **Commit:** `feat(memkill): read whether the OS killed an agent for memory`

### Task 6: the `[recover]` settings

- **Files:** `internal/config/config.go`, `config_test.go`, `config.example.toml`.
- **Test first:**
  - `TestExampleLoads`: add `c.Recover == Default().Recover`.
  - `TestRecoverDefaults`: `auto=true`, `causes=["oom"]`, `max_per_hour=3`, `wait_for_memory=85`, `delay=10s`, `same_pane=true`, `nudge=""`, `skip=[]`.
  - `TestRecoverRejects`: `max_per_hour = 0`, `wait_for_memory = 0` or `101`, and `causes = ["oops"]`. Each fails with `recover.<key>: <what is allowed>`.
- **Run:** `go test ./internal/config/`. Before: it fails. After: it passes.
- **Do:** add `Recover` with `toml:"recover"`, its defaults in `Default()`, and its checks in `Load`. `config.example.toml` gets the section from #664, commented.
- **Done when:** the three tests pass.
- **Commit:** `feat(config): a [recover] section sets how matchblox recovers a memory kill`

### Task 7: matchblox recovers a memory kill on its own

- **Files:** `internal/service/memkill.go`, `memkill_test.go`, `service.go`, `lifecycle.go`.
- **Test first** (fake clock, fake memkill runner, `recoverTest` setup):
  - `TestMemoryKillOfADeadPaneComesBack`: publish `web`, then a dead `%4`. The runner returns an `oom-kill` line. After `delay` and one more publish, one `respawn-pane` for `%4` with `--resume` has run. `Doc.Recovered["web"]` is `{Count: 1, State: back}`.
  - `TestMemoryKillOfAGonePaneComesBack`: the pane is gone. A `new-session -s web` runs in the same folder (`web-2` when `web` is taken).
  - `TestCalmEndsStayEnded`: exit 0 (the pane is gone and no log line), exit 130 (Ctrl+C), `matchblox kill`, the console's `Q` (quit it) and `kill-session`. No recover runs. For `matchblox kill` and `Q`, the runner is not even called: the service records the kill intent before the step runs, and the intent wins over any later evidence (herdr `kill_intent_wins_over_holder_loss`).
  - `TestNoRecoverWhileTheHostStops`: `systemctl is-system-running` says `stopping`, or the user manager stops. An end in that state is calm (orca `server-pane-exit.ts:30-37`).
  - `TestOneRecoveryPerKill`: the same end reaches the worker twice (two samples, or a dead pane, then gone). One recovery runs.
  - `TestCrashCause`: `causes=["oom","crash"]`. A pane dead by signal 9 or 15 with no OOM record, or with exit status other than 0 and 130, is recovered as a crash. With `causes=["oom"]` it is not (orca `user-quit-exit-status.ts:1-5`: 0 and 130 are the person's own ends).
  - `TestFourKillsInOneHour`: four kills of `web` in 50 minutes give three recoveries. Then `State: off` and no fourth step.
  - `TestWaitsForMemory`: memory use is 91 % (`MemAvail/MemTotal` in the snapshot). The state is `waiting for memory` and no step runs. At 80 % the step runs.
  - `TestAutoOffOnlyMarks`: `auto=false`. The state is `marked` and no step runs. `matchblox recover web` still works.
  - `TestSkipNamesStay`: `skip=["web"]`. No step runs.
  - `TestUnknownCauseSaysSo`: the runner returns `ErrUnreadable`. The state is `cause unknown`, its text carries the fix, and no step runs.
  - `TestRecoverKeepsHoldAndChain`: a held, chained `web` comes back held and in its chain (`holds.Rebind`, and the chain's member moves to the new pane when the pane id changes).
  - `TestNudge`: `nudge` is set. One line with the kill time is sent when the sampler first shows the recovered agent waiting at its prompt, never on a timer and never twice. While a dialog shows, it waits (orca `orca-runtime-terminal-worker-restart-resume.ts:40-59`, herdr `templates.rs:133`). It is empty by default, so nothing is sent. The example line in the docs reads: `matchblox opened this conversation again: the OS killed it for memory at 01:39. Check whether your last step finished. Do not repeat it if it did.`
- **Run:** `go test ./internal/service/ -run 'Memory|Calm|Kills|Waits|AutoOff|Skip|Unknown|KeepsHold|Nudge'`. Before: it fails. After: it passes.
- **Do:**
  - After `Recovery.Update`, hand each ended entry to a worker goroutine (not the sample loop). The worker runs one lookup per conversation at a time (single flight). It calls `memkill.Cause` with `Since = last Seen`, `Until = now + 2s`.
  - On a kill, set `Killed` on the entry, record the kill time in a per-conversation list (a `statefile`, kept for 1 hour), and pick the state.
  - Each sample checks due entries: `Killed + delay <= now`, memory below `wait_for_memory`, `auto`, not skipped, not off, and fewer than `max_per_hour` kills. Then it runs the Task 3 path (`same_pane` from the config).
  - `Service.kill` adds the pane to a set of calm ends, checked before the cause lookup.
- **Done when:** the ten tests pass, and `go test -race ./internal/service/` is green.
- **Commit:** `feat(recover): a session the OS kills for memory comes back on its own (#664)`

### Task 8: the builder hears about it once

- **Files:** `internal/state/state.go`, `internal/service/memkill.go`, `internal/push/sender.go`, `sender_test.go`, `cmd/matchblox/cli.go`, `cli_test.go`, `internal/app/panels.go`.
- **Test first:**
  - `TestRecoveryIsOneAlert`: one recovery adds one alert with key `memkill:<conversation>:<n>` and title `web was killed for memory at 01:39 and is back (r1)`. The alert hook runs once, and the next sample does not run it again.
  - `TestRecoveryIsOneBuzz`: `OnDoc` with that recovery sends one buzz with the same line. A second `OnDoc` sends none.
  - `TestStateLines` (exact copy):
    - off: `web was killed for memory 3 times in 1 hour. Recover is off for it: matchblox recover web brings it back.`
    - waiting: `web was killed for memory at 01:39. Memory use is 91 %: recover waits until it is below 85 %.`
    - unknown: `web ended at 01:39 and matchblox cannot read why: <fix>.`
  - `TestSessionsJSONHasRecovered`: `sessions --json` gives `"recovered": 1` for `web`, and the text line ends in ` r1`. `status` JSON carries `recovered`.
- **Run:** `go test ./internal/push/ ./internal/service/ ./cmd/matchblox/ -run 'Recovery|StateLines|Recovered'`. Before: it fails. After: it passes.
- **Do:** publish `Doc.Recovered`. Append its alerts to `doc.Alerts` in `publish`, so that the alert panel and the alert hook take them as they are. Add `memkillBuzz` in the push sender, modelled on `reviewBuzz` (dedupe by key, the same pace). Add `recovered` to `sessionJSON` and the text line.
- **Done when:** the four tests pass.
- **Commit:** `feat(recover): one alert, one row and one push for each memory recovery`

### Task 9: one session's switch in the console

- **Files:** `internal/app/keys.go`, `model.go`, `sidekeys.go`, `keysheet.go`, `internal/service/actions.go`, `hands.go`, `memkill.go`, `docs/keys.md`.
- **Test first:**
  - `TestKeymapsHaveNoCollisions` and the keys docs test stay green with the new `b` binding. The docs test fails before `docs/keys.md` has the row.
  - `TestMemRecoverToggle` (service): the act `memrecover:%4` turns recover off for `web`'s conversation and keeps that across a service restart. A second act turns it on. A kill of `web` while off gives `State: off` and no step.
  - `TestBTogglesTheRow` (app): `b` on `web`'s row sends `memrecover:%4`, and the row shows the off mark.
- **Run:** `go test ./internal/app/ ./internal/service/ -run 'Keymaps|Docs|MemRecover|BToggles'`. Before: it fails. After: it passes.
- **Do:** bind `MemRecover: bind(ks("b"), "b", "memory recover")` in the main list layer (`b` is free there). Mirror the park flow (`z`): `m.expect`, the act prefix in `hands.go`, and a store keyed by conversation, which `Rebind` moves with the session. Add a `docs/keys.md` row: "`b`: In the list, turns automatic memory recover off or on for this session."
- **Done when:** the four tests pass.
- **Commit:** `feat(console): b turns memory recover off or on for one session`

### Task 10: docs, changelog and the landing page

- **Files:** `docs/console.md` (the recover section, about line 696), `CHANGELOG.md`, `www/`.
- **Test first:** the check is `.github/scripts/landing-guard.sh` and `.github/scripts/changelog-guard.sh`. The `mkdocs` build has no broken anchor.
- **Run:** `.github/scripts/changelog-guard.sh origin/main` fails before the entry and passes after.
- **Do:**
  - `docs/console.md`: a "When the OS kills an agent for memory" part. It covers what matchblox reads, what it recovers, the settings, the states and the fix of each state.
  - `CHANGELOG.md` under `[Unreleased]`:
    - `### Added`: `- **A memory kill comes back on its own.** ... (#664).`
    - `### Fixed`: `- **A pane killed for memory stays in matchblox recover.** ... (#565).`
  - `www/`: one calm line where the landing page names recover. Plain ASD-STE100.
  - Grep the staged diff against `~/.config/builder/denylist.txt` and the private-name list.
- **Done when:** both guards pass and `mkdocs build --strict` is clean.
- **Commit:** `docs: matchblox recovers a memory kill, and the docs and landing say how`

### Task 11: review the whole change

- Load `builder:review` on the branch against `origin/main`. The spec is #664 and #565. The test command is `scripts/validate.sh`, plus `go test -race ./internal/service/ ./internal/recovery/ ./internal/memkill/`.
- **Done when:** no Critical or Important finding is open, and validate prints `OK`.

## Lens findings

- **Engineering:**
  - The idle cost must stay under 1 % of a core, so the log is read only on an end and never polled. This changed Task 7 (the worker goroutine and the `Since..Until` window).
  - The PID match must be exact. Added the hostile near-miss test to Task 5.
- **Engineering:** an automatic respawn is a destructive step with no typed yes. No change to the gate, because #664 asks for no person in the loop. The guard is the re-check just before the step (Task 3), and `auto = false` turns it off. This is listed under Calls.
- **Engineering:** `TestRecoverEndsASessionWhoseAgentIsDead` forbids a respawn. No conflict, because that test covers the agent that recover itself started. Task 3 keeps it green and scopes the respawn to the record's own dead pane.
- **Design:** "one row in the list". A killed session has no process, so it has no list row. Task 8 puts it in the alert panel, which already exists and is one row per event. The recovered session's own row carries ` r1`. Changed Task 8.
- **Design:** the loop-stop text in #664 says "r recover now", but `r` is rename in the list. Task 8 says `matchblox recover web brings it back` instead, which works because Task 2 keeps the entry. This is listed under Calls.
- **Design:** an unreadable log is a state with its fix (Task 5 and Task 8), never a silent "no kill".
- **Architecture:** `memkill` reads the machine, so `app` must not import it (`TestArchBoundaries`). It must also not build tmux argv (`TestPaneActsNameNoTmux`). The respawn goes through `mux.Respawn`. No change needed.

## Cold read

I read the plan from the top as a builder with no context.
- Task 2 changes `Update`'s signature. Every caller is `service.go:905` and the recovery tests. Task 2 names both.
- Task 7 needs memory figures. `snap.Machine.MemTotal/MemAvail` exist (`sampler.go:184`). Named.

No gap was found that changes a task.

## Spec check

| Spec line (#664 done-when, #565) | Task |
|---|---|
| #565: a dead pane on a live server stays in `matchblox recover` | Task 2: `TestRecoverFindsADeadPaneOnALiveServer` |
| SIGKILL plus an `oom-kill` journal line: recovered within delay plus one sample, for a dead pane and for a removed pane | Task 5 plus Task 7: `TestMemoryKillOfADeadPaneComesBack`, `TestMemoryKillOfAGonePaneComesBack` |
| exit 0, `matchblox kill` and `kill-session` are not recovered | Task 7: `TestCalmEndsStayEnded` |
| four kills in one hour give three recoveries, then the row with the action | Task 7: `TestFourKillsInOneHour`, and Task 8: `TestStateLines` |
| `/clear`, then a kill, recovers the new id | Task 4: `TestAClearMovesTheRecordToTheNewID`, `TestRecoverUsesTheRecordedID` |
| `auto = false` marks and does not recover | Task 7: `TestAutoOffOnlyMarks` |
| `docs/config.md` lists each key, and `config.example.toml` has the section | Task 6 plus Task 10 (`docs/config.md` embeds the example) |
| one row, one alert and one push for each recovery; the count in status and in `sessions --json` | Task 8 |
| `wait_for_memory`, `delay`, `same_pane`, `nudge` and `skip` work | Task 7: `TestWaitsForMemory`, `TestNudge`, `TestSkipNamesStay`; Task 3 |
| the console switch for one session | Task 9 |
| keep chains, holds and the account | Task 7: `TestRecoverKeepsHoldAndChain`; Task 3 (account env from the entry) |
| non-goal: a calm end stays ended | Task 7: `TestCalmEndsStayEnded` |
| non-goal: no choice of a victim, and no oomd limits change | nothing in the file map kills or configures. Task 11 review checks it |

## Changes during build

- Task 5: the Started record is read with --until only (it is written when the pane opens); an empty kernel journal is checked with a probe and reads as unreadable; the Started lookup reads newest-first with -g; a timeout is its own error; the Started lookup is bounded by the pane start time and skipped without it (2026-12-14).
- Task 5, from a live run on the real journal: `journalctl -g` exits 1 when nothing matches, which reads as no record, not as an unreadable log. From the security review: a record counts only when journald's own fields say it comes from the user manager (`_COMM=systemd`, `_SYSTEMD_USER_UNIT=init.scope`), because any program can log `SYSLOG_IDENTIFIER=systemd`. A macOS jetsam record counts only from `processImagePath /kernel` (2026-12-14).
- Task 7: a chained member's leave waits until its end is judged; the console's Q needs no kill intent (it quits only stoker agents, which the record never holds); a recover that fails has its own state, failed (2026-12-14).
- Task 9: the switch is stored per conversation and moves with the pane; a kill with recover off or marked still gives one alert (2026-12-14).
- Review round 1 (2026-12-14): six findings fixed: a new end clears recover's reopened mark, and a live answer is never a failure with no why; a row that waits on the builder clears once its conversation runs or the record lets it go; an unreadable kernel log is one host alert and a quit stays calm; b's switch follows only the same process; the sampler's pids under the agent reach the kernel kill match; the nudge and the respawn re-check use the resumed id.
- Review round 2 (2026-12-14): the log window starts at the last process read that saw the agent, less 2 s, and a back row goes when what came back ends calmly; a zombie or the entry's own dead pid never holds a conversation, and a dead pane with no status and no signal is not a quit; b's switch moves to the id recover resumes after a /clear.
- Review round 3 (2026-12-14): an agent recover starts goes into the record as live at once, so a kill before any sample shows it is judged and counted (within the settle too); a pid that runs always holds its conversation, and only a pid that does not run (a zombie on Linux) is forgiven.

## Calls

- I treat issue #664 as the approved spec, with no separate spec file, because the owner said "fix both in one PR" and the issue already has its done-when lines and non-goals.
- The loop-stop row gives `matchblox recover <name>`, not "r recover now", because `r` is rename in the list.
- The automatic respawn runs with no typed yes, because #664 asks for no person in the loop. The guard is the pane re-check, and `auto = false` turns it off.

## Eng review 2026-12-14 (plan-eng-review, against herdr and orca)

Target: this plan. Prior art read: herdrdev/herdr and herdrdev/herdr-core (Apache-2.0) and stablyai/orca (MIT) as of 2026-12-14. Ideas only: no code is copied.

**What the others do.**
- herdr-core keeps each terminal in a holder process. It records `exit_code`, `signal` and `reason`, and restarts a "kept" terminal that died by a signal. It backs off 1.5 s to 60 s with no cap. It has no OOM attribution. A SIGKILL of the first process drops its resume record, so a typical kernel OOM kill does not resume (`terminals.rs:360`, test `resume.rs:252`).
- orca tells a person's quit (exit 0 or 130, SessionEnd `prompt_input_exit` or `logout`) from a kill. It keeps the resume record after a kill, but resumes only on the next cold restore, never right after the kill. Its OOM readers feed crash reports only. It nudges only when the input box is ready.
- Neither reads the oomd journal or jetsam. Neither caps restarts per hour. #664 goes further than both.

**Findings applied as corrections** (each makes the approved behaviour true; no behaviour change):
- F1 [P1] (9/10) measured: tmux 3.4 gives an empty `#{pane_dead_status}` and `pane_dead_signal=9` for a SIGKILL. Task 1 read status only. Task 1 now reads the signal too.
- F2 [P1] (9/10) `internal/mux/list.go:94` `if len(f) != 12`. A new field breaks every pane line. Task 1 now moves the rule to 14 fields and keeps it exact.
- F3 [P1] (9/10) measured: the journal on this host holds the oom-kill lines twice, once from `systemd[1573]` and once echoed by a watcher script (`python3[1390616]`). A text match would read the echo. Task 5 now matches the JSON fields `SYSLOG_IDENTIFIER=systemd`, `USER_UNIT` and the `MESSAGE_ID`, with a hostile echo test.
- F4 [P2] (8/10) measured: memory.events `oom_kill` stayed 0 after two oomd kills, and orca notes the same. Task 5 does not use the counter.
- F5 [P1] (8/10) a calm end the plan missed: the console's `Q`, Ctrl+C (exit 130) and a host shutdown. Task 7 now records the kill intent first (herdr `kill_intent_wins_over_holder_loss`) and treats a stopping host as calm (orca `server-pane-exit.ts:30`).
- F6 [P1] (8/10) one end can reach the worker twice (dead, then gone). Task 7 now runs one lookup per conversation at a time, with `TestOneRecoveryPerKill`. Task 3 checks that no live process holds the conversation before it resumes.
- F7 [P2] (8/10) learning `mux-list-failopen-after-start`: the re-check before the respawn must use `ListStrict`. Task 3 says so.
- F8 [P2] (7/10) a nudge on a timer can land in a dialog. Task 7 now sends it when the sampler shows the agent waiting at its prompt.
- F9 [P2] (7/10) `causes = ["crash"]` had no exact rule. Task 7 now uses: a signal, or an exit status other than 0 and 130 (orca `user-quit-exit-status.ts`).
- Prior learning applied: `mux-parsepanes-exact-12` (confidence 8/10, from 2026-11-26). Prior learning applied: `mux-list-failopen-after-start` (confidence 9/10, from 2026-11-26). Prior learning applied: `two-stores-one-state-file` (confidence 9/10, from 2026-11-29): Task 7's kill list and Task 9's switch get their own new file names. Grep the state dir names in every `Open` before you add them.

## Decision ledger

### R1: the file arrangement (complexity gate: about 20 files, 2 new units)
State: approved: Original (D1, owner 2026-12-14). Accepted scope: memkill package + service/memkill.go as in the file map.
### R2: the console switch `b` for one session
State: approved: Keep (D2, owner 2026-12-14). Accepted scope: Task 9 unchanged.
### R3: where the session id comes from
State: approved: Pid file (D3, owner 2026-12-14). Accepted scope: Task 4 unchanged. A SessionStart hook is not in scope.
### R4: a divider line in the pane before the resume (herdr `kept.rs:30`)
State: approved: Skip (D4, owner 2026-12-14). Accepted scope: no pane line; the alert, the push and r1 tell the builder.

Approval readiness: PASS (R1-R4: D1-D4, owner answers 2026-12-14; F1-F9 are corrections of approved behaviour).

## Review body

**Scope Challenge.** Scope accepted as-is (D1 Original, D2 Keep). About 20 files change, and there are 2 new units (`internal/memkill`, `internal/service/memkill.go`) [estimated: file map count]. What already exists: `recovery.Store` and `recoverRow` (the reopen path), `recovery.OpenIn` (the duplicate guard), `mux.Respawn` (the in-place respawn), `procfs.Meminfo` (the memory gate), `sample.Alert` with the alert hook, `reviewBuzz` (the push pattern), and the park flow `z` (the switch pattern). The plan reuses each one.
REALITY: premise-table pass 3 measured claims (tmux signal, journal fields, memory.events 0); unverified=1 (macOS `log show` predicate, no Mac here) internal/memkill (proposed)
REALITY: already-done pass no merged PR touches recover after #446 (2026-11-21) internal/service/recover.go
REALITY: surface-check finding `pane_dead_status` is empty after SIGKILL, so Task 1 also reads `pane_dead_signal` internal/mux/list.go:24
REALITY: binding-decisions pass D1-D4 recorded in the Decision ledger above
REALITY: numbers pass "1 % of one core" comes from CONTRIBUTING; reads happen only when a session ends [measured: none needed]
REALITY: deferred-asks pass every #664 ask maps to a task; "r recover now" changes to `matchblox recover <name>` (Calls)
REALITY: pr-count pass one PR, as the owner asked

**1. Architecture.** F3 and F6 are architecture findings (a log source you can trust, and one flight per conversation). The flow:

```
sample ─▶ recordable ─▶ Recovery.Update ──ended──▶ memkill worker (one per conversation)
                          │ keeps Dead/Killed           │ journal JSON (USER_UNIT, MESSAGE_ID) | kernel | log show
                          ▼                             ▼
                       recover.v2.json            Kill? ─no─▶ calm (kill intent, exit 0/130, host stopping)
                                                    │yes
                                     delay ▶ memory < wait_for_memory ▶ max_per_hour ▶ auto, skip, b-switch
                                                    ▼
                               dead pane: respawn-pane (ListStrict re-check, OpenIn)   gone: new-session (freeName)
                                                    ▼
                                 Doc.Recovered ▶ alert row + alert hook ▶ push buzz ▶ r1 ▶ nudge when ready
```

Failure modes:
- The journal cannot be read. The state is `cause unknown`, with the fix, and nothing is recovered.
- The oomd kills the tmux server itself. That is the lost-server path (#215), which this plan leaves as it is.
- The resume fails at once. The existing settle check kills it and says why. It counts toward `max_per_hour`.

Failure modes: 0 critical gaps flagged.

**2. Code quality.** F2 and F7 (the exact field count, and `ListStrict`). No shared-code extraction is proposed. `memkill` is new and has one caller.

**3. Tests.**

```
CODE PATHS                                         USER FLOWS
[+] mux/sample pane parse                           [+] Agent killed for memory, builder away
  ├── [PLANNED ★★★] dead + signal, exact 14 (T1)     ├── [PLANNED ★★★] dead pane comes back (T7) [→E2E real tmux T3]
[+] recovery.Update                                  ├── [PLANNED ★★★] gone pane comes back (T7)
  ├── [PLANNED ★★★] dead kept, gone leaves (T2)      └── [PLANNED ★★ ] alert + push once (T8)
[+] memkill.Cause                                   [+] Builder ends it
  ├── [PLANNED ★★★] oomd, kernel, mac, echo, near-miss, unreadable (T5)   └── [PLANNED ★★★] exit 0/130, kill, Q, kill-session, host stop (T7)
[+] service loop                                    [+] Loop
  └── [PLANNED ★★★] delay, memory, max/h, auto, skip, single flight, crash (T7)  └── [PLANNED ★★★] 4 kills, 3 recoveries, off row (T7, T8)
COVERAGE: 9/9 planned paths have a planned test | GAPS: 0 (macOS log show is fixture-only)
```

Regression contracts (CRITICAL): `TestAQuitAgentLeavesTheRecord` and `TestRecoverEndsASessionWhoseAgentIsDead` stay green (Tasks 2 and 3). Tests to retire: none.

**4. Performance.** The log is read only when a session ends, with a 3 s bound per read and one flight per conversation. The memory gate reads `snap.Machine`, which the sampler already has. Idle cost: no new timer [estimated]. No issues found.

**Outside voice.** Codex timed out at 300 s. The native fallback had no report within five minutes, and I stopped it. That leaves no outside coverage. This is missing coverage, not a pass.

**NOT in scope.** A Claude SessionStart hook for the id (D3). A divider line in the pane (D4). Per-agent RSS warnings, and `ManagedOOMPreference`/`OOMPolicy` changes (non-goal: no oomd limits; herdr warns that `ManagedOOMPreference` floods the user manager). Keeping the agent's original CLI flags on resume (recover does not keep them today, #215 behaviour).

## GSTACK REVIEW REPORT

| Review | Trigger | Why | Runs | Status | Findings |
|--------|---------|-----|------|--------|----------|
| CEO Review | `/plan-ceo-review` | Scope & strategy | 0 | — | — |
| Outside Review | codex (plan-eng-review outside voice) | Independent 2nd opinion | 1 | unavailable | codex timeout; native fallback no report in 5 min |
| Eng Review | `/plan-eng-review` | Architecture & tests (required) | 1 | ISSUES OPEN (all mapped to tasks) | 9 issues, 0 critical gaps |
| Design Review | `/plan-design-review` | UI/UX gaps | 0 | — | — |
| DX Review | `/plan-devex-review` | Developer experience gaps | 0 | — | — |

- **OUTSIDE COVERAGE:** codex, plan-review, unavailable (timeout at 300 s). Claude Plan fallback, unavailable (no report in five minutes, stopped). No outside findings.
- **VERDICT:** Eng review is done, and its 9 findings are folded into Tasks 1, 3, 5 and 7. No review is CLEAR: eng review required (status issues_open, every finding mapped).

NO UNRESOLVED DECISIONS
