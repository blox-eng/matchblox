# Engagement order inside each group Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Inside each group of the desk's list, the sessions the owner uses most come first, on the console, Pocket and the Mac app, and no screen reorders for use while the owner uses it.

**Architecture:** Each host's service counts the owner's use of its own sessions in a new `internal/engage` store (decayed score, saved in the state dir), settles it into a published `Use` number on each `sample.Session` (10 min, 1.5x per session), and `desklist.Build` sorts by `Use` inside a group. Each screen holds its drawn order for in-group moves while in use: `desklist.Hold` on the console, `ListHold` in MatchbloxKit for Pocket and the Mac app.

**Tech Stack:** Go (service, desklist, console), Swift/SwiftUI (MatchbloxKit, Pocket, Mac app).

**Spec:** `docs/superpowers/specs/2026-12-08-engagement-order-design.md`

**Test command (Go):** `env HOME=$(mktemp -d) XDG_CONFIG_HOME=$(mktemp -d) XDG_STATE_HOME=$(mktemp -d) XDG_DATA_HOME=$(mktemp -d) XDG_RUNTIME_DIR=$(mktemp -d) TMUX_TMPDIR=$(mktemp -d) go test $(go list ./... | grep -v '/internal/demo$')`
**Test command (Swift):** CI only (`ios` workflow) on a pushed `build/engagement-order` branch: `swift test` in `ios/MatchbloxKit`, then the app builds.

## Global Constraints

- Weights: a send 3, a look 1, each active minute (tmux focus or stream input) 1.
- Half-life 2 hours. A session unseen for 24 hours is dropped from the record.
- Published score recomputed at most every 10 minutes; it changes only when the live score is ≥ 1.5x or ≤ 1/1.5 of the published one.
- Save at most once a minute and at stop; written atomically via `internal/statefile`.
- Screen hold: in-group moves wait while in use and 5 s after; moves between groups never wait.
- Groups, their order and their rules do not change. Ties and unused sessions keep `needOrder`.
- Tmux focus counts only for a non-piped client whose `client_activity` is within the last 60 s; the console's own pane never counts.
- Only the person's acts count (`a.Console` or `a.Phone != ""`); an agent's send never counts. A relayed act or open counts on the host that owns the session, once.
- A re-open with `Resume` does not count.
- No new phone message, no use shown in the list, no setting.
- Public repo: no private names; deny-list scan before each commit. Signed Conventional Commits.

## Review Focus

1. A broken or newer `engage` file: the service starts, logs one line through `StoreOff("engage", err)`, and orders by need (Task 1 test `TestOpenBrokenFileIsAnError` + Task 5 wiring).
2. Two sessions with near scores across two hosts: no swap back and forth over an hour of alternating use (Task 2 `TestNearScoresDoNotShake`).
3. A session that asks while the screen holds: it moves into Needs you at once (Task 4 `TestHoldLetsAGroupChangeThrough`).
4. Typing by an agent (`send:` from a match) and a relayed act counted twice (desk and host) (Task 5 `TestAnAgentsSendIsNoUse`, `TestARelayedActCountsOnItsHostOnly`).
5. A pane left focused overnight with no keys does not climb (Task 5 `TestStaleFocusIsNoUse`).

---

## File map

- `internal/engage/engage.go` (create): the use record: add, active minute, decay, settle, prune, save/load.
- `internal/engage/engage_test.go` (create): its tests.
- `internal/sample/sampler.go` (change): `Session.Use float64 json:"use,omitempty"`.
- `internal/sample/tmux.go` (change): `FocusedPanes(now time.Time) []string`.
- `internal/desklist/desklist.go` (change): `Use` first inside a group; chain score; `Hold`.
- `internal/desklist/hold.go` (create): `Hold`.
- `internal/service/use.go` (create): the service's use hooks and `useLocked`.
- `internal/service/actions.go`, `panes.go`, `service.go` (change): call the hooks.
- `cmd/matchblox/main.go` (change): open the store.
- `internal/app/lists.go`, `internal/app/model.go` (change): the console's hold.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ListHold.swift` (create) + `Tests/MatchbloxKitTests/ListHoldTests.swift` (create).
- `ios/Matchblox/NeedsYouModel.swift`, `NeedsYouView.swift`, `ios/MatchbloxMac/MacListView.swift` (change): hold while in use, animate the release.
- `docs/` user doc for the list, `CHANGELOG.md`, `www/` (change).

---

### Task 1: The use record

**Files:** Create `internal/engage/engage.go`, `internal/engage/engage_test.go`.

**Interfaces:**
- Produces:
  - `const Send, Look, Minute = 3.0, 1.0, 1.0`; `const HalfLife = 2 * time.Hour`; `const Forget = 24 * time.Hour`
  - `func Open(dir string) (*Store, error)`: `dir == ""` keeps it in memory; file `engage.v1.json`, `statefile.File{Dir, Name: "engage.v1.json", Format: 1}`; a missing file is empty; broken or newer is an error.
  - `func (s *Store) Add(key string, w float64, now time.Time)`
  - `func (s *Store) Active(key string, now time.Time)`: adds `Minute` at most once per wall-clock minute per key.
  - `func (s *Store) Score(key string, now time.Time) float64`: the decayed live score.
  - `func (s *Store) Save(now time.Time) error`: writes when the last write is ≥ 1 min old or `now` is zero (stop).
  - `func (s *Store) Prune(present []string, now time.Time)`: drops keys absent from `present` and unseen for `Forget`.

Each entry keeps `{Score float64, At time.Time, Minute time.Time, Seen time.Time, Pub float64, PubAt time.Time}`; decay on read and on add: `score * 2^(-(now-At)/HalfLife)`.

- [ ] **Step 1: Write the failing tests**

```go
func TestUseAllDayBeatsOneTouchNow(t *testing.T) // 8h of Active each minute on "a" ending 1 min ago vs Add("b", Send, now): Score(a) > Score(b)
func TestScoreHalvesInTwoHours(t *testing.T)      // Add 4 at t0; Score at t0+2h == 2 (±1e-9)
func TestActiveCountsOncePerMinute(t *testing.T)  // Active x3 in one minute == 1
func TestSaveAndOpenKeepScores(t *testing.T)      // Add, Save(time.Time{}), Open same dir: Score equal
func TestSaveWaitsAMinute(t *testing.T)           // Save(now) then Add then Save(now+30s): file unchanged; Save(now+61s): changed
func TestPruneForgetsAfterADay(t *testing.T)      // unseen 25h and absent: gone; present: kept
func TestOpenBrokenFileIsAnError(t *testing.T)    // "{" in engage.v1.json: Open errors, file stays
```

- [ ] **Step 2: Run, expect FAIL** — `go test ./internal/engage/` → `undefined: Open`.
- [ ] **Step 3: Implement** the interface above, `sync.Mutex` around the map, like `internal/numbers`.
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(engage): a decayed record of the owner's use of each session`

### Task 2: Settle the published score

**Files:** Modify `internal/engage/engage.go`, `engage_test.go`.

**Interfaces:**
- Produces: `const Settle = 10 * time.Minute`; `const Margin = 1.5`; `func (s *Store) Published(keys []string, now time.Time) []float64`: per key, if `now - PubAt ≥ Settle` and the live score is `≥ Pub*Margin` or `≤ Pub/Margin` (or `Pub == 0` and live > 0, or live < 0.05 → publish 0), set `Pub = live, PubAt = now`. Returns `Pub` per key, in order. `Pub`/`PubAt` are saved with the entry.

- [ ] **Step 1: Failing tests**

```go
func TestPublishedWaitsTenMinutes(t *testing.T) // Pub set at t0; doubled use at t0+5m: unchanged; at t0+10m: new value
func TestPublishedNeedsAClearStep(t *testing.T) // live 1.4x Pub at t0+10m: unchanged; 1.6x: changed
func TestNearScoresDoNotShake(t *testing.T)     // a and b alternate one Send each 5 min for 1h; order of Published(a) vs Published(b) changes at most once
func TestPublishedSurvivesRestart(t *testing.T) // Published, Save(zero), Open: Published at same now returns equal values
func TestUnusedPublishesZero(t *testing.T)      // unknown key: 0
```

- [ ] **Step 2: Run, expect FAIL** (`undefined: (*Store).Published`).
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(engage): a published score that moves in clear steps`

### Task 3: The list orders by use inside each group

**Files:** Modify `internal/sample/sampler.go` (field), `internal/desklist/desklist.go`, `internal/desklist/desklist_test.go`.

**Interfaces:**
- Produces: `sample.Session.Use float64 \`json:"use,omitempty"\`` (the host's published score).
- In `Build`, the in-group comparator becomes `cmp.Compare(useOf(b), useOf(a))`, then `needOrder`. `useOf` is the chain's score for a chained row: the max `Use` of the chain's listed matches; a head row takes its chain's. Sorting stays before `l.together`.

- [ ] **Step 1: Failing tests** (in `desklist_test.go`, built with the existing test helpers there)

```go
func TestUseLeadsInsideAGroup(t *testing.T)           // two Quiet sessions, the older-idle one with Use 9: it is first
func TestUseNeverCrossesAGroup(t *testing.T)          // a Waits session Use 0, a Working one Use 50: Waits still first
func TestUseLeadsInsideNeedsYou(t *testing.T)         // two waits, the newer wait with Use 5: it is first
func TestNoUseKeepsNeedOrder(t *testing.T)            // all Use 0: order equals today's golden order
func TestAnOlderHostRanksAfterUsedOnes(t *testing.T)  // host b sends no Use: its Quiet session sits after host a's used one
func TestAChainSitsByItsMostUsedMatch(t *testing.T)   // chain of 2 (Use 0 and 7) vs a lone Use 3, same group: chain rows first, head first
```

- [ ] **Step 2: Run, expect FAIL** (order assertions).
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the full Go suite, expect PASS** (phone list and console goldens unchanged when Use is 0).
- [ ] **Step 5: Commit** `feat(desklist): order each group by the owner's use`

### Task 4: Hold a drawn order

**Files:** Create `internal/desklist/hold.go`, `internal/desklist/hold_test.go`.

**Interfaces:**
- Produces: `func Hold(shown, fresh []Row) []Row`: returns `fresh`'s rows. Inside each group, the rows that were in `shown` under the same group keep `shown`'s relative order and take the slots those rows hold in `fresh`; every other row (new, or changed group) keeps its `fresh` slot. A chain's rows stay together.

- [ ] **Step 1: Failing tests**

```go
func TestHoldKeepsTheDrawnOrderInAGroup(t *testing.T)  // shown [a b c], fresh [c a b] same group: [a b c]
func TestHoldLetsAGroupChangeThrough(t *testing.T)     // b moves Quiet→Waits in fresh: b at its fresh slot in Waits; a, c keep order
func TestHoldPlacesANewRowWhereFreshPutsIt(t *testing.T)
func TestHoldDropsAGoneRow(t *testing.T)
func TestHoldKeepsAChainTogether(t *testing.T)
```

- [ ] **Step 2: Run, expect FAIL** (`undefined: Hold`).
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(desklist): hold a drawn order while the person uses it`

### Task 5: The service counts use and publishes it

**Files:** Create `internal/service/use.go`, `internal/service/use_test.go`; modify `internal/service/service.go` (field `Use *engage.Store`, field `Focused func(time.Time) []string`, call `s.useLocked()` after `s.numberLocked(...)`, `Save(time.Time{})` at stop), `actions.go` (in `act`, after the placement checks pass), `panes.go` (`paneInput`, and the local open in `paneOpen` when `req.Resume == nil`), `internal/sample/tmux.go` (`FocusedPanes`), `cmd/matchblox/main.go` (open, `StoreOff("engage", err)` on error, `s.Focused = sample.FocusedPanes`).

**Interfaces:**
- Consumes: Task 1–2 `Store`; Task 3 `Session.Use`.
- Produces:
  - `func useKey(x sample.Session) string`: `SessionID`, else `Pane`.
  - `func (s *Service) used(pane string, w float64)` and `func (s *Service) activeIn(pane string)`: look up the session at `pane` (`s.sessionAt`) and record; nil store is a no-op.
  - `func (s *Service) useLocked()`: for each session (stoker's own skipped, as `numberLocked`): `Focused` panes → `Active`; `Prune`; `Published` into `Session.Use`; `Save(now)` (an error goes to `s.cur.Errors` as `"engage: "+err`).
  - `sample.FocusedPanes(now time.Time) []string`: `list-clients -F "#{?PipedClient,,#{client_activity} #{pane_id}}"`, panes whose activity is within 60 s of `now`; the console's pane is left out by `useLocked` (no session sits there).
- Rules: in `act`, count when `typesInto(a) && (a.Console || a.Phone != "")` and the act runs on this host (a relayed act is counted by the host it reaches, not by the desk that forwards it). Pane-stream input: `Send` when `in.Data` holds `'\r'`, else `activeIn`. A local, non-resume open: `Look`. A relayed open on the desk (forwarded) counts nothing.

- [ ] **Step 1: Failing tests** (fake `Focused`, in-memory store, the existing service test helpers)

```go
func TestAnAnswerCountsAsASend(t *testing.T)          // console answer: act: Score == engage.Send
func TestAnAgentsSendIsNoUse(t *testing.T)            // send act from a placed match, not Console/Phone: Score 0
func TestStreamReturnIsASendKeysAreMinutes(t *testing.T) // input "l": 1; input "ok\r": +3
func TestAResumedOpenIsNoLook(t *testing.T)
func TestARelayedActCountsOnItsHostOnly(t *testing.T) // desk forwards to build-box: desk store empty
func TestFocusCountsAMinute(t *testing.T)             // Focused returns the pane: Score 1 after one sample
func TestStaleFocusIsNoUse(t *testing.T)              // FocusedPanes with activity 2 min old returns nothing (sample test with a fake list-clients line)
func TestPublishedUseReachesTheSnapshot(t *testing.T) // after 10 min of focus samples: State().Sessions[i].Use > 0
func TestABrokenUseFileLeavesTheOrderToNeed(t *testing.T) // main wiring: StoreOff("engage") is reported, sessions have Use 0
```

- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the full Go suite, expect PASS.**
- [ ] **Step 5: Commit** `feat(service): count the owner's use of each session`

### Task 6: The console holds its list while in use

**Files:** Modify `internal/app/lists.go` (after `desklist.Build`), `internal/app/model.go` (fields `drawn []desklist.Row`, `listKeyAt time.Time`), the list's key handler (set `listKeyAt`); test in `internal/app/lists_test.go`.

**Interfaces:**
- Consumes: Task 4 `desklist.Hold`.
- Rule: when the sessions list has focus and `now - listKeyAt < 5s`, `rows = desklist.Hold(m.drawn, rows)`; always `m.drawn = rows`. A refresh at least 5 s after the last key draws the desk's order.

- [ ] **Step 1: Failing tests**

```go
func TestTheListHoldsWhileYouMoveInIt(t *testing.T) // key ↓ in the list, then a snapshot that swaps two Quiet rows by Use: order unchanged
func TestTheListMovesFiveSecondsLater(t *testing.T) // same, refresh at +5s: new order
func TestAnAskMovesThroughTheHold(t *testing.T)     // a row turns Waits during the hold: it shows in NEEDS YOU
```

- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the full Go suite, expect PASS.**
- [ ] **Step 5: Commit** `feat(console): the list holds still while you use it`

### Task 7: Pocket and the Mac app hold their list while in use

**Files:** Create `ios/MatchbloxKit/Sources/MatchbloxKit/ListHold.swift`, `ios/MatchbloxKit/Tests/MatchbloxKitTests/ListHoldTests.swift`; modify `ios/Matchblox/NeedsYouModel.swift` (`buildSections` result passes through the hold), `ios/Matchblox/NeedsYouView.swift` (Pocket: touch and scroll on the list, slide-in list open), `ios/MatchbloxMac/MacListView.swift` (Mac: `.onHover` on the list, selection key moves).

**Interfaces:**
- Produces (MatchbloxKit): `public struct ListHold { public static func order<ID: Hashable>(shown: [(group: String, ids: [ID])], fresh: [(group: String, ids: [ID])]) -> [(group: String, ids: [ID])] }`: same rule as Go `Hold`. `public static let rest: Duration = .seconds(5)`.
- `NeedsYouModel`: `var holding: Bool` (set by the views); `func touched()` sets holding and restarts a 5 s timer that clears it and publishes the desk's order inside `withAnimation(.snappy)`; the model keeps `shownOrder` and applies `ListHold.order` to `sections` while `holding`.

- [ ] **Step 1: Failing tests** (`ListHoldTests.swift`): `testHoldKeepsTheDrawnOrderInAGroup`, `testHoldLetsAGroupChangeThrough`, `testHoldPlacesANewRow`, `testHoldDropsAGoneRow`, with the same cases as Task 4.
- [ ] **Step 2: Push `build/engagement-order`, expect the `ios` workflow to FAIL** (`cannot find 'ListHold'`).
- [ ] **Step 3: Implement** `ListHold`, then the model and the two views.
- [ ] **Step 4: Push, expect `ios` and `ios-demo` PASS.**
- [ ] **Step 5: Commit** `feat(pocket): the list holds still while you use it, on iPhone, iPad and Mac`

### Task 8: Docs, changelog and landing

**Files:** the user doc that describes the list's groups (find with `rg -l "NEEDS YOU|Needs you" docs/`), `docs/phone.md`, `docs/mac.md`, `CHANGELOG.md` (Unreleased, Added: headline ≤ 7 words, e.g. "Your busiest sessions lead each group"), `www/` (one line where the page describes the list).

- [ ] **Step 1: Check before:** `rg -n "use|most" <doc>` shows no word on the in-group order.
- [ ] **Step 2: Write** the order rule, the hold, and what counts as use, in the docs' plain style; changelog entry; www line.
- [ ] **Step 3: Check after:** the same search finds the new lines; `.github/scripts/landing-guard.sh "feat: …" <body> origin/main` passes; deny-list scan clean.
- [ ] **Step 4: Commit** `docs: the list orders each group by your use`

### Task 9: Review the whole change

- [ ] Run `superpowers:requesting-code-review` (fresh reviewer, most capable model) on `origin/main..HEAD` with this plan, the spec and the Review Focus list; fix each Critical or Important finding test-first; run the full Go suite and confirm the iOS workflows are green.

## Spec coverage

| Spec line | Task |
|---|---|
| Typing, looking, focus count; weights; reconnect re-opens don't count | 1, 5 |
| Half-life 2 h; saved, kept over a restart; 24 h forget | 1, 2 |
| Settles on the host: 10 min, 1.5x, cross-host comparable | 2, 3 |
| Use first inside a group, every group; ties keep need order; older host after | 3 |
| Chains by their most-used match | 3 |
| Screens hold 5 s; group changes never wait | 4, 6, 7 |
| Broken record: need order, one log line | 1, 5 |
| Done: first in group on all screens | 3, 5, 7 (on two machines: manual check after TestFlight) |
| Done: asking lands in Needs you at once | 3, 4, 6 |
| Done: an hour of use elsewhere moves no row while in use | 6, 7 |
| Done: same order after restart | 2 |
| Done: overnight focus does not climb | 5 |
| Anti-goal: order shakes | 2 |
