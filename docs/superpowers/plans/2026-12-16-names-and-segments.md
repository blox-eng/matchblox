# Names and segments (PR 1 of 3) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A session keeps its matchblox name across an agent switch, a rename and a service restart, and each session records its ordered segments (agent, login, session id) for the later chat dividers (#718).

**Architecture:** A new package `internal/segments` keeps one record per seat (a session's place in a pane over time) in `segments.v1.json` through `internal/statefile`. After each sample the service matches every session to its seat and shows the seat's name. `switchAgent` adds a pending segment that the next sample fills in. A builder rename writes the seat's name.

**Plan approved:** yes (2026-12-16, by the builder; built natively in one session)

**Test command:** `set -a; . <iso.env>; set +a; go test ./...`

**Tech Stack:** Go, `internal/statefile`, existing service tests (`internal/service/*_test.go`, fake mux).

**Spec:** `docs/superpowers/specs/2026-12-16-chat-decoders-design.md`, section 4 ("Segments and the matchblox name") and Delivery item 1.

## Global Constraints

- At most 256 segments per seat; the oldest go first.
- matchblox has no database: one state file beside the others, written with `statefile` (never over a newer or broken file).
- "The agent's own name (Claude's session name, the tmux window) only names a session that has none. A rename in matchblox wins over the agent's name and survives a switch and a service restart."
- "If the segment file cannot be read, ... the service logs why." It never overwrites that file.
- Public repo: no private names, hosts, users or home paths in code, tests or commits; deny-list grep before each commit.
- Signed Conventional Commits, never `--no-verify`, each ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Go tests run isolated: `set -a; . <iso.env>; set +a` before `go test`.

## Review Focus

1. A new, unrelated agent started by hand in a pane where a switched-away session lived: it must get its own seat and its own name, not inherit the old one. (Task 1 test `TestANewAgentInAnOldPaneGetsItsOwnSeat`.)
2. A Claude session that is renamed by Claude itself later (its session file name changes): the shown name must stay. (Task 2 test `TestTheAgentsLaterNameDoesNotReplaceTheSeatName`.)
3. A switch that fails after the pending segment is written: no orphan segment may attach to the old agent. (Task 4 test `TestAFailedSwitchAddsNoSegment`.)
4. A broken `segments.v1.json`: the service runs, shows agent names, reports the error, and leaves the file as it was. (Task 2 test `TestABrokenSegmentFileIsReportedAndKept`.)
5. A rename sent while the session works is deferred (`renameAtRest`): the name must land in the seat when it runs, not when it was asked. (Task 3 test `TestADeferredRenameNamesTheSeatWhenItRuns`.)

---

### Task 1: The `segments` store

**Files:**
- Create: `internal/segments/segments.go`
- Test: `internal/segments/segments_test.go` (with a `TestMain` that calls `testhome.Run`, as `internal/state/main_test.go` does)

**Interfaces:**
- Produces:
  - `type Segment struct { Agent, Login, SessionID string; PID int; Start time.Time }` (JSON: `agent, login, session_id, pid, start`)
  - `type Seat struct { Name string; NamedBy string; Pane string; Segments []Segment; Seen time.Time }`; `NamedBy` is `"agent"` or `"builder"`.
  - `type Obs struct { Pane, Agent, Login, SessionID, Name string; PID int }`
  - `const MaxSegments = 256`, `const Forget = 30 * 24 * time.Hour`
  - `func Open(dir string) (*Store, error)`; empty dir keeps the record in memory; missing file = empty; newer or broken = error (from `statefile`).
  - `func (s *Store) Observe(o Obs, now time.Time) Seat` — find or make the seat, fill a pending segment, seed the name; returns the seat.
  - `func (s *Store) Switch(pane string, seg Segment, now time.Time) bool` — append `seg` (PID 0, SessionID "") to the seat whose last segment runs in `pane`; false when the pane has no seat.
  - `func (s *Store) Unswitch(pane string)` — drop a trailing pending segment (PID 0) of the pane's seat.
  - `func (s *Store) Rename(pane, name string) bool` — set `Name`, `NamedBy = "builder"` on the pane's current seat.
  - `func (s *Store) Prune(now time.Time)` — drop seats not seen for `Forget`.
  - `func (s *Store) Save() error` — write `segments.v1.json` (Format 1) when dirty.

Matching rule in `Observe` (in this order):
1. A seat with a segment whose `SessionID` equals `o.SessionID` (non-empty). If it is not the last segment, the agent came back to an old conversation: append a new segment with this id.
2. A seat with `Pane == o.Pane` whose last segment is pending (`PID == 0`): fill its `PID`, `SessionID`, `Login`.
3. A seat with `Pane == o.Pane` whose last segment has `PID == o.PID` and empty `SessionID` (an agent with no id).
4. Else a new seat; `Name = o.Name`, `NamedBy = "agent"`.

A seat with `Name == ""` takes `o.Name` when it is non-empty. `Login` of the last segment fills from `o.Login` when empty. `Seen = now`, `Pane = o.Pane` on every match.

- [ ] **Step 1: Write the failing tests**

```go
func TestAFirstSightSeedsTheNameFromTheAgent(t *testing.T)       // Observe{Pane:"%1",Agent:"claude",SessionID:"a",Name:"fix-login",PID:10} → Seat.Name=="fix-login", NamedBy=="agent", 1 segment
func TestASwitchAddsAPendingSegmentTheNextSightFills(t *testing.T) // Observe a; Switch("%1",{Agent:"codex",Login:"default"}) true; Observe{Pane:"%1",Agent:"codex",SessionID:"b",Name:"codex",PID:11} → Name "fix-login", Segments agents [claude codex], ids [a b]
func TestBackToAnOldConversationAppendsASegment(t *testing.T)    // a → switch → b → Observe SessionID "a" again → agents [claude codex claude]
func TestANewAgentInAnOldPaneGetsItsOwnSeat(t *testing.T)        // seat on %1 with pid 10 id a; Observe{Pane:"%1",Agent:"codex",SessionID:"z",PID:99,Name:"other"} with no Switch → Name "other", the first seat unchanged
func TestABuilderRenameWinsAndTheAgentNameDoesNot(t *testing.T)  // Rename("%1","auth") → later Observe with Name "something-else" → "auth", NamedBy "builder"
func TestSegmentsCapAt256(t *testing.T)                            // 300 switch/observe rounds after the first sight (301 segments made) → len==256, the first kept is the 46th made
func TestTheRecordSurvivesReopen(t *testing.T)                    // Save, Open(dir) again → same Seat by Observe of session id b
func TestPruneDropsSeatsUnseenFor30Days(t *testing.T)             // seen at t0; Prune(t0+31d) → Observe makes a new seat (NamedBy agent, name from obs)
func TestUnswitchDropsOnlyAPendingSegment(t *testing.T)            // Switch then Unswitch → 1 segment; Unswitch on a filled segment → unchanged
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/segments/`
Expected: FAIL to build (`undefined: Open`).

- [ ] **Step 3: Implement `internal/segments/segments.go`**

Model `Open`, `Save` and the dirty flag on `internal/place/place.go`. Key seats in the file by the first segment's `SessionID`, else `"pane:<pane>:<pid>"` of the first segment. A package comment says what a seat is, in one sentence.

- [ ] **Step 4: Run them to verify they pass**

Run: `go test ./internal/segments/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/segments
git commit -S -m "feat(segments): a seat keeps its name and its agent segments"
```

### Task 2: The service shows the seat's name

**Files:**
- Create: `internal/service/names.go`
- Modify: `internal/service/service.go` (field `Segments *segments.Store` beside `Place`; call `s.namesLocked()` just before `s.placesLocked()` at the block around line 921)
- Modify: `cmd/matchblox/main.go` (open the store beside `place.Open`, line 1611; on error keep `s.Segments` nil and keep the error for `s.cur.Errors`)
- Test: `internal/service/names_test.go`

**Interfaces:**
- Consumes: Task 1's `Store.Observe`, `Prune`, `Save`, `Obs`.
- Produces: `func (s *Service) namesLocked()` — for each `s.cur.Sessions[i]` build `Obs{Pane, Agent, Account, SessionID, Name, PID}`, set `Sessions[i].Name = seat.Name` when non-empty; then `Prune` and `Save`; a save error goes to `s.cur.Errors` as `"segments: " + err`. Also `s.segmentsErr string`: the open error, added to `s.cur.Errors` on each sample as `"segments: <err>: names follow the agents until the file is fixed"`.

- [ ] **Step 1: Write the failing tests**

```go
func TestTheAgentsLaterNameDoesNotReplaceTheSeatName(t *testing.T) // sample claude Name "fix-login"; next sample same id with Name "claude-generated-title" → doc shows "fix-login"
func TestTheNameSurvivesAServiceRestart(t *testing.T)               // service 1 samples and saves; service 2 on the same state dir, sample with Name "other" → "fix-login"
func TestABrokenSegmentFileIsReportedAndKept(t *testing.T)          // write "{" to segments.v1.json; start; doc Errors contains "segments:"; names are the agents'; file bytes still "{"
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/service/ -run 'TestTheAgentsLaterName|TestTheNameSurvives|TestABrokenSegmentFile'`
Expected: FAIL (names follow the agent; no `segments:` error).

- [ ] **Step 3: Implement `namesLocked` and the wiring**

- [ ] **Step 4: Run them, then the package**

Run: `go test ./internal/service/ ./cmd/matchblox/`
Expected: `ok` for both.

- [ ] **Step 5: Commit**

```bash
git add internal/service/names.go internal/service/names_test.go internal/service/service.go cmd/matchblox/main.go
git commit -S -m "fix(service): a session shows its matchblox name, not the agent's latest"
```

### Task 3: A rename names the seat

**Files:**
- Modify: `internal/service/lifecycle.go` (`doRename`: after `s.Actions.Do` returns with `Err == ""`, call `s.Segments.Rename(pane, name)` under `s.mu`, `Save`, and set the doc's name for that pane at once, as `placeAt` does)
- Test: `internal/service/names_test.go`

**Interfaces:**
- Consumes: Task 1's `Store.Rename`, `Save`.

- [ ] **Step 1: Write the failing tests**

```go
func TestARenameNamesTheSeat(t *testing.T)                   // rename %1 to "auth" → seat Name "auth", NamedBy "builder"; next sample with agent Name "fix-login" → doc "auth"
func TestADeferredRenameNamesTheSeatWhenItRuns(t *testing.T) // session works; rename asked → seat unchanged; session rests; renameAtRest → seat "auth"
func TestARefusedRenameLeavesTheSeat(t *testing.T)          // the rename action fails (guard) → seat Name unchanged
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/service/ -run 'Rename.*Seat'`
Expected: FAIL.

- [ ] **Step 3: Implement in `doRename`**

- [ ] **Step 4: Run them, then the package**

Run: `go test ./internal/service/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/service/lifecycle.go internal/service/names_test.go
git commit -S -m "fix(service): a rename in matchblox names the session for good"
```

### Task 4: A switch adds a segment

**Files:**
- Modify: `internal/service/lifecycle.go` (`switchAgent`: just before the respawn, `s.Segments.Switch(pane, segments.Segment{Agent: n.Agent, Login: now, Start: s.now()}, s.now())` where `now` is the `switchAccount` label; on every failure return after that point, `s.Segments.Unswitch(pane)`; `Save` on both paths)
- Test: `internal/service/lifecycle_test.go`

**Interfaces:**
- Consumes: Task 1's `Switch`, `Unswitch`, `Save`; Task 2's `namesLocked`.
- Produces for PR 3: consecutive segments with different `Agent` (or, in PR 2, different `Login`) are the divider points.

- [ ] **Step 1: Write the failing tests**

```go
func TestASwitchKeepsTheNameAndAddsASegment(t *testing.T) // claude "fix-login" → switch to codex → sample codex in %1 named "codex" → doc "fix-login"; seat agents [claude codex], login of codex = "default"
func TestASwitchAndBackKeepsOrder(t *testing.T)           // claude → codex → claude (new id) → agents [claude codex claude], name kept
func TestAFailedSwitchAddsNoSegment(t *testing.T)         // respawn step fails (fake mux error) → seat has 1 segment
func TestASwitchSurvivesARestart(t *testing.T)            // switch, save, new service on the same dir, sample codex → name kept, 2 segments
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/service/ -run 'TestASwitch|TestAFailedSwitch'`
Expected: FAIL (doc shows "codex"; 1 segment).

- [ ] **Step 3: Implement in `switchAgent`**

- [ ] **Step 4: Run them, then all Go tests**

Run: `go test ./...`
Expected: `ok` for every package. Name any failure, ours or not, in the ledger.

- [ ] **Step 5: Commit**

```bash
git add internal/service/lifecycle.go internal/service/lifecycle_test.go
git commit -S -m "fix(service): an agent switch keeps the session's name"
```

### Task 5: Changelog and review

**Files:**
- Modify: `CHANGELOG.md` (Unreleased, a headline of at most 6 words, e.g. "Sessions keep their names across switches")

- [ ] **Step 1: Add the changelog line; run the docs check**

Run: `go test ./internal/docscheck/`
Expected: `ok`.

- [ ] **Step 2: Deny-list grep the branch diff**

Run: `git diff origin/main... | grep -iEf <strict.txt> | grep -viE "blox-eng/matchblox|com\.blox\.matchblox" | wc -l`
Expected: `0`.

- [ ] **Step 3: Commit**

```bash
git add CHANGELOG.md
git commit -S -m "docs: changelog names kept across switches"
```

- [ ] **Step 4: Whole-branch review**

Run the final review of the executing skill (a fresh reviewer on the branch diff from `origin/main`), with this plan's Review Focus. Fix Critical and Important findings test-first. The PR is a `fix`, so the landing-page guard does not apply.

## Not in this plan

- The sort order by hand (`useKey` in `internal/service/use.go`) is keyed by session id, so it also resets on an agent switch. Moving it to the seat key is a follow-up; it changes `place.v1.json` keys.
- Login switch and its divider: PR 2 (#650). Chat dividers on screen: PR 3.

## Changes during build

- 2026-12-16, Task 1: Matching rule 3 also covers the same process with a new session id (Claude's `/clear`). The seat stays and gets a new segment. Without this, a `/clear` dropped the matchblox name. Test: `TestANewConversationInTheSameProcessKeepsTheSeat`.
- 2026-12-16, Task 1: Matching rule 1 fills the seat's pending segment when a switch resumes an old conversation, instead of leaving the pending segment and adding another. Found by `TestBackToAnOldConversationAppendsASegment`.
- 2026-12-16, Task 1: Added `TestAnAgentWithNoIDKeepsItsSeatByProcess` for rule 3.
- 2026-12-16, Task 2: `internal/service/names.go` and `names_test.go` already exist (the phone's names act). The seat code is `seats.go` and `seats_test.go`, and the method is `seatsLocked`.
- 2026-12-16, Task 2: A broken `segments.v1.json` goes through `openStores` and `StoreOff("segments", …)`, as every other store does. It shows in the doc's `Off` lines, not in `Errors`, and stderr says "session names follow the agents". The test moved to `cmd/matchblox/main_test.go`. No `segmentsErr` field.
- 2026-12-16, Task 2: Added `TestWithNoSeatsTheNamesAreTheAgents`: with the store off, names follow the agents as before.
- 2026-12-16, Task 3: The tests live in `seats_test.go` (see Task 2). The seat write and the at-once name are `nameSeat`, called by `doRename` after a rename that ran.
- 2026-12-16, Task 4: A pending segment takes the sampled login label when the sample has one, so every segment uses one form. The switch's `switchAccount` label stays only when the sample has none. Test: `TestTheSampledLoginReplacesTheSwitchLabel`.
- 2026-12-16, Task 4: A sample of the old agent between the switch and the respawn leaves the pending segment alone (`stillRuns`). Without this, the old agent filled it and the new agent got a seat of its own. Test: `TestTheOldAgentSeenMidSwitchLeavesThePendingSegment`.
- 2026-12-16, Task 4: The tests live in `seats_test.go`. `TestAFailedSwitchAddsNoSegment` covers a failed respawn and a guard that stops the switch.
- 2026-12-17, review fix: A hook event re-joins sessions from the sampler's copy between samples (`mergeQueue`), which brought the agents' names back. The service keeps `seatNames` (pane → name), and `mergeQueue`, `seatsLocked` and `nameSeat` put it back. `seatsLocked` reads the sampler's copy, so a new agent in a named pane still offers its own name. Tests: `TestAHookKeepsTheSeatName`, `TestAHookAfterARenameKeepsIt`, `TestANewAgentInANamedPaneTakesItsOwnName`.
- 2026-12-17, review fix: A pending segment takes only its own agent, within `PendingFor` (10 minutes); otherwise it is dropped. A sample with no session id from the same process changes nothing. Tests: `TestAStalePendingSegmentIsNotInherited`, `TestAPendingSegmentTakesOnlyItsAgent`, `TestASampleWithoutTheIDAddsNoSegment`.
- 2026-12-17, review round 2 fix: `seatsLocked` takes names from the sampler's copy and session ids from the joined sessions, so a Cursor chat id that only a hook names reaches its seat. Test: `TestAJoinedChatIDIsRecorded`.
- 2026-12-17, decision (builder, "lgtm"): a per-launch token in the new agent's environment that its hooks and the sampler read back replaces `PendingFor` and closes the reused-pid finding. It ships in PR 2 (#650), not here. Open Minor findings 4, 5 and 7 wait for it.
- 2026-12-17, review round 3 fix: `WithJoined` fills an id only from a hooked chat of the session's own agent. Claude Code's hooks name no agent, so an agent started by hand where a Claude Code quit took the quit chat's id. Test: `TestAHandStartedAgentInAQuitClaudesPaneTakesNoChatID`.
- 2026-12-17, review round 3 fix: `seatsLocked` reads each session's id from `WithJoined` over the sampler's copy, index by index, and not from a pane map. Two sessions in one pane kept swapping ids. Test: `TestTwoSessionsInOnePaneKeepTheirOwnIDs`. Finding 10 (an `agent -p` inside a Cursor flips its chat id) waits for the PR 2 token.
- 2026-12-17, review round 4 fix: a sample with no session id takes the pane's seat whose process it is before the seat seen last, so a Cursor beside a Claude Code stopped with Ctrl-Z keeps one seat and no longer adds one per sample. Test: `TestTwoSessionsInOnePaneKeepTheirOwnIDs` (three samples, two seats).
- 2026-12-17, review round 4 fix: `WithJoined` builds its pane map only from hooks that name an agent, so a Claude Code that spoke later in the pane no longer hides a Cursor's own chat. Test: `TestACursorKeepsItsChatWhenAClaudeInItsPaneSpokeLater`.
- 2026-12-17, pre-landing review fix: rule 1 matches the newest segment with a chat id, so a chat that comes back adds one segment, not one per sample. Test: `TestAResumedOlderChatAddsOneSegment`.
- 2026-12-17, pre-landing review fix: `Rename`, `Switch` and `Unswitch` take the pid of the session acted on; `inPane` matches a seat by the process it runs (the old one while a switch is pending), then a seat waiting for a switch, then the one seen last. Test: `TestARenameAndASwitchTakeTheSeatOfTheirProcess`.
- 2026-12-17, pre-landing review fix: `seatNames` is keyed by pane and pid, so two sessions in one pane show their own names. Test: `TestTwoSessionsInOnePaneKeepTheirOwnNames`.
- 2026-12-17, pre-landing review fix: `nameSeat` shows a name only when `Rename` stored it. Test: `TestARenameWithNoSeatShowsNoNameItCannotKeep`.
- 2026-12-17, pre-landing review fix: a seat's `Seen` reaches the file once every `SeenEvery` (a day), so a restart forgets a seat 30 days after it was last seen. Test: `TestARestartKeepsASeatSeenLately`.
- 2026-12-17, ruling (builder, "Follow until renamed"): a seat named by an agent takes later names from the process it began with, until the builder renames it; a switched-in agent never renames it. Replaces "an agent's name only names a seat that has none", which kept a tmux stand-in name for good. `NamedBy` uses `ByAgent`/`ByBuilder`. Tests: `TestAnAgentNamedSeatFollowsItsAgentUntilRenamed`, `TestTheAgentsLaterNameFollowsUntilRenamed`.
- 2026-12-17, ruling (builder, "Fix now"): `WithJoined` skips a chat whose last event is its session end, so a Cursor relaunched in the pane takes no ended chat. A crash with no end event waits for the PR 2 token. Test: `TestARelaunchedCursorTakesNoEndedChat`.
- 2026-12-17, second /review fix (builder, "Fix all"): the name rule follows a name only when it comes with a chat id, so a tmux stand-in from a Claude Code that exits during a switch never renames the seat. Test: `TestAStandInNameNeverRenamesTheSeat`.
- 2026-12-17, second /review fix: a seat keeps the process it began with in `Began`, because the trim past `MaxSegments` drops the oldest segment. A file from before it falls back to the oldest segment. Test: `TestTheFirstAgentStillNamesTheSeatAfterOldSegmentsGo`.
- 2026-12-17, second /review fix: `WithJoined` picks the pane's newest chat first and gives no id when it ended, so a relaunched Cursor takes no older chat that left the pane. Test: `TestARelaunchedCursorTakesNoEndedChat` (now with an older chat).
