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
5. A pane left focused overnight with no keys does not climb (Task 5 `TestActivePanesSkipsStaleAndPipedClients`).

---

## File map

- `internal/engage/engage.go` (create): the use record: add, active minute, decay, settle, prune, save/load.
- `internal/engage/engage_test.go` (create): its tests.
- `internal/sample/sampler.go` (change): `Session.Use float64 json:"use,omitempty"`.
- `internal/mux/mux.go`, `tmux.go`, `muxtest/fake.go` (change): `ActivePanes(within)` beside `TypedAt`.
- `internal/proto/proto.go`, `internal/service/relay.go` (change): `Act.Person` on a forwarded person act.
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

**Files:** Create `internal/service/use.go`, `internal/service/use_test.go`; modify `internal/service/service.go` (field `Use *engage.Store`, call `s.useLocked()` after `s.numberLocked(...)`, `Save(time.Time{})` at stop), `actions.go` (in `act`, after the act returns a Result with an empty `Err`: R3), `relay.go` (set `a.Person` on a forwarded person act: R1), `internal/proto/proto.go` (`Act.Person bool \`json:"person,omitempty"\``: R1), `panes.go` (`paneInput`, and the local open in `paneOpen` when `req.Resume == nil`), `internal/mux/mux.go`, `internal/mux/tmux.go`, `internal/mux/muxtest/fake.go` (`ActivePanes`: R2), `cmd/matchblox/main.go` (open, `StoreOff("engage", err)` on error).

**Interfaces:**
- Consumes: Task 1–2 `Store`; Task 3 `Session.Use`.
- Produces:
  - `func useKey(x sample.Session) string`: `SessionID`, else `Pane`.
  - `func (s *Service) used(pane string, w float64)` and `func (s *Service) activeIn(pane string)`: look up the session at `pane` (`s.sessionAt`) and record; nil store is a no-op.
  - `func (s *Service) useLocked()`: for each session (stoker's own skipped, as `numberLocked`): `Focused` panes → `Active`; `Prune`; `Published` into `Session.Use`; `Save(now)` (an error goes to `s.cur.Errors` as `"engage: "+err`).
  - `mux.Mux.ActivePanes(within time.Duration) []string` (R2): beside `TypedAt` in `internal/mux/tmux.go`, sharing its `list-clients -F "#{?PipedClient,,#{client_activity} #{pane_id}}"` parse; panes whose activity is within `within`; `useLocked` calls `s.mux().ActivePanes(time.Minute)`. The console's pane is left out by `useLocked` (no session sits there). `muxtest.Fake` implements it.
- Rules: in `act`, count when `typesInto(a)`, the act's Result has no `Err` (R3), and either `a.Console || a.Phone != ""` on this host, or `a.Person` on an act that came over a desk's relay link (R1). The desk sets `a.Person` in `relay.go` when it forwards an act with `Console` or `Phone`, and does not count it itself; `Person` from any other client is ignored. Pane-stream input: `Send` when `in.Data` holds `'\r'`, else `activeIn`. A local, non-resume open: `Look`. A relayed open on the desk (forwarded) counts nothing.

- [ ] **Step 1: Failing tests** (`muxtest.Fake`, in-memory store, the existing service test helpers)

```go
func TestAnAnswerCountsAsASend(t *testing.T)          // console answer: act: Score == engage.Send
func TestAnAgentsSendIsNoUse(t *testing.T)            // send act from a placed match, not Console/Phone: Score 0
func TestStreamReturnIsASendKeysAreMinutes(t *testing.T) // input "l": 1; input "ok\r": +3
func TestAResumedOpenIsNoLook(t *testing.T)
func TestARelayedActCountsOnItsHostOnly(t *testing.T) // desk forwards to build-box: desk store empty
func TestARelayedPersonActCountsOnItsHost(t *testing.T) // act with Person over a desk's relay link: Score == engage.Send on build-box
func TestAnAgentsRelayedSendIsNoUse(t *testing.T)       // relayed send without Person, and Person from a non-relay client: Score 0
func TestARefusedAnswerIsNoUse(t *testing.T)            // answer: to a pane that no longer waits: Result.Err set, Score 0
func TestFocusCountsAMinute(t *testing.T)             // muxtest.Fake ActivePanes returns the pane: Score 1 after one sample
func TestActivePanesSkipsStaleAndPipedClients(t *testing.T) // internal/mux: activity 2 min old, and a piped client: not listed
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
- Produces (MatchbloxKit, R4): `public struct ListHold.Clock { public mutating func touched(at: Date); public func holds(at: Date) -> Bool }`: holds until `rest` after the last touch.
- `NeedsYouModel`: `func touched()` calls `clock.touched(at: .now)` and schedules one wake at the clock's end; while `clock.holds(at: .now)` the model applies `ListHold.order` to `sections` against its kept `shownOrder`; at the wake it publishes the desk's order inside `withAnimation(.snappy)`.

- [ ] **Step 1: Failing tests** (`ListHoldTests.swift`): `testHoldKeepsTheDrawnOrderInAGroup`, `testHoldLetsAGroupChangeThrough`, `testHoldPlacesANewRow`, `testHoldDropsAGoneRow`, with the same cases as Task 4. Clock (R4): `testHeldJustBeforeFiveSeconds` (touch at t, holds at t+4.9 s), `testReleasedAtFiveSeconds` (not at t+5 s), `testATouchRestartsTheHold` (touch at t+3 s: holds at t+7 s).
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
| Done: overnight focus does not climb | 5 (`TestActivePanesSkipsStaleAndPipedClients`) |
| Anti-goal: order shakes | 2 |

## Plan review (plan-eng-review, 2026-12-08)

Target: this plan, `docs/superpowers/plans/2026-12-08-engagement-order.md`, with its spec.

Scope record: feature answers: none asked (no cut proposed); structure: A, Original arrangement (D1, owner, 2026-12-08); accepted scope: the 9 tasks as written; pending remedies: R1, R2, R3.

Scope Challenge findings:
1. [P1] (confidence: 8/10) internal/service/relay.go:107 `a.Host, a.From, a.Viewer = "", "", viewer` and internal/proto/proto.go:240 `Console bool \`json:"-"\``: a person's act the desk relays reaches the other machine with `Console` false and `Phone` empty. Task 5's rule (`a.Console || a.Phone != ""`) counts nothing there, so typing into a second machine's sessions never ranks them. The done-when line "on two machines" fails.
2. [P2] (confidence: 9/10) internal/mux/tmux.go:107-110 `func (t Tmux) TypedAt(pane string)` already reads `#{client_activity} #{pane_id}` of every non-piped client, behind `mux.Mux` with a fake in `internal/mux/muxtest/fake.go:108`. Task 5's new `sample.FocusedPanes` and the `s.Focused` hook duplicate it and add a seam only tests need.
3. [P2] (confidence: 7/10) Task 5 counts an act "after the placement checks pass", before it runs: a refused act (an answer to a pane that no longer waits, `TestAnswerRefusesPaneNotWaiting`) would count as use.
4. Checked, no finding: `engage.v1.json` collides with no other store (`rg engage internal cmd` finds none). Prior learning applied: two-stores-one-state-file (confidence 9/10, from 2026-11-29).

## Decision ledger

### R1: How a relayed act counts on the machine that owns the session
Finding: 1, P1, 8/10, internal/service/relay.go:107, reviewer: plan-eng-review (this session)
Plan baseline: Task 5 rule "count when typesInto(a) && (a.Console || a.Phone != "") and the act runs on this host"; spec line "A relayed act or open counts on the host that owns the session, once."
Runtime evidence: relay.go:107 clears Host/From/Viewer and sends the Act; proto.go:240 `Console` is never on the wire; service.go:1578 sets Console only for a console client. A relayed act arrives with Console=false, Phone="". peersend.go relays agents' sends too, so "came over a relay link" alone is not "the person's".
Comparison grid:
| Choice | Current | A | B |
|---|---|---|---|
| R1 relayed act counting | counts nothing (gap) | desk marks the act `Person: true` when it forwards a Console/Phone act; the host trusts the mark only from a desk's relay link | desk counts the use itself and sends it to the host in a new message |
| R2 tmux activity reader | pending | pending | pending |
| R3 count on success | pending | pending | pending |
Question D2:
D2 — How should typing relayed to your second machine count?
Project/branch/task: spec/engagement-order, plan Task 5 (#656).
ELI10: When you type into a session that lives on your other machine, the desk forwards your text to that machine. On the way it drops the mark that says "a person sent this", because that mark never travels over the wire. The other machine then can't tell your text from an agent's message, so the plan's rule counts nothing, and your second machine's sessions never climb.
Stakes if we pick wrong: the done-when line "on two machines" fails; the second machine's busiest session stays buried.
Recommendation: A because one field on an existing message fixes it, and trust stays with the authenticated desk link.
Completeness: A=10/10, B=8/10
Pros / cons:
A) Desk marks person acts (recommended)
  ✅ One omitempty field on proto.Act; older hosts ignore it and simply count nothing, as today
  ✅ The host trusts the mark only from a desk's relay link, so an agent can never forge use
  ❌ A protocol field to keep forever, and one more relay test to maintain
B) Desk sends a use message
  ✅ Hosts need no trust rule: the desk decides what counts as use
  ❌ A new message kind both ways, plus ordering against the act it describes
  ❌ The desk must know the remote session key, which today only the host knows
Net: a one-field mark on the forwarded act beats a new message for the same fact.
Header: Relayed use
Options:
A) Desk marks person acts (recommended)
Add `Person bool json:"person,omitempty"` to proto.Act; relay.go sets it when the forwarded act has Console or Phone; the host counts it only when the act came over a desk's relay link. Test: TestARelayedPersonActCountsOnItsHost, TestAnAgentsRelayedSendIsNoUse. Human ~3 h / CC ~15 min.
B) Desk sends a use message
New KindUse from desk to host naming pane and weight, sent after a forwarded person act succeeds. Tests for both ends and ordering. Human ~1 day / CC ~45 min.
State: approved
Actual answer: A) Desk marks person acts (D2, owner, 2026-12-08)
Accepted scope: Add `Person bool json:"person,omitempty"` to proto.Act; relay.go sets it when the forwarded act has Console or Phone; the host counts it only when the act came over a desk's relay link. Tests TestARelayedPersonActCountsOnItsHost, TestAnAgentsRelayedSendIsNoUse in Task 5.
History: none

### R2: Where the tmux focus reading lives
Finding: 2, P2, 9/10, internal/mux/tmux.go:107, reviewer: plan-eng-review (this session)
Plan baseline: Task 5 adds `sample.FocusedPanes(now)` in internal/sample/tmux.go and a `Service.Focused` func field for tests.
Runtime evidence: `mux.Tmux.TypedAt(pane)` (tmux.go:107) already runs `list-clients -F "#{?PipedClient,,#{client_activity} #{pane_id}}"`; `mux.Mux` declares it (mux.go:38) and `muxtest.Fake` implements it (fake.go:108). The service reaches tmux through `s.mux()`.
Comparison grid:
| Choice | Current | A | B |
|---|---|---|---|
| R1 relayed act counting | approved: desk marks person acts (D2) | same | same |
| R2 tmux activity reader | plan: new sample.FocusedPanes + Service.Focused hook | new `ActivePanes(within time.Duration) []string` on mux.Mux beside TypedAt, sharing its parse; muxtest.Fake gets it; no Service.Focused field | keep the plan |
| R3 count on success | pending | pending | pending |
Question D3:
D3 — Read tmux focus through the existing tmux layer?
Project/branch/task: spec/engagement-order, plan Task 5 (#656).
ELI10: To count minutes you spend in a tmux pane, the service must ask tmux which pane each of your terminals shows and when you last pressed a key. The code already asks exactly that question for another feature, through a layer that tests can fake. The plan writes a second copy elsewhere and adds a hook only tests use.
Stakes if we pick wrong: two copies of the same tmux query drift apart; a fix to one (say, piped clients) misses the other.
Recommendation: A because it reuses a proven reader and the fake tests already rely on.
Completeness: A=10/10, B=7/10
Pros / cons:
A) Reuse the tmux layer (recommended)
  ✅ One parse of list-clients output, shared with TypedAt, so both stay correct together
  ✅ Tests use the existing muxtest fake instead of a test-only Service field
  ❌ Adds one method to the mux.Mux interface, so every implementation must grow it
B) Keep the plan
  ✅ No change to the mux.Mux interface or its fake
  ❌ A second copy of the same tmux query in internal/sample, free to drift
  ❌ A Service.Focused field that exists only so tests can swap it
Net: one shared reader behind the existing seam beats a copy plus a test-only hook.
Header: Focus reader
Options:
A) Reuse the tmux layer (recommended)
Add `ActivePanes(within time.Duration) []string` to mux.Mux, beside TypedAt in internal/mux/tmux.go, sharing its list-clients parse; implement it in muxtest.Fake; useLocked calls s.mux().ActivePanes(time.Minute). Drop sample.FocusedPanes and Service.Focused. Tests: TestActivePanesSkipsStaleAndPipedClients (mux), TestFocusCountsAMinute via the fake. Human ~2 h / CC ~10 min.
B) Keep the plan
sample.FocusedPanes in internal/sample/tmux.go and a Service.Focused func field, as Task 5 says. Human ~2 h / CC ~10 min.
State: approved
Actual answer: A) Reuse the tmux layer (D3, owner, 2026-12-08)
Accepted scope: Add `ActivePanes(within time.Duration) []string` to mux.Mux beside TypedAt, sharing its list-clients parse; implement it in muxtest.Fake; useLocked calls s.mux().ActivePanes(time.Minute); drop sample.FocusedPanes and Service.Focused. Tests TestActivePanesSkipsStaleAndPipedClients, TestFocusCountsAMinute.
History: none

### R3: When an act counts as use
Finding: 3, P2, 7/10, plan Task 5 "count when ... after the placement checks pass", reviewer: plan-eng-review (this session)
Plan baseline: Task 5 counts in `act` after the placement checks, before the act runs.
Runtime evidence: `act` (internal/service/actions.go:129) returns refusals after the placement checks too, e.g. an answer to a pane that no longer waits (service_test.go:804 TestAnswerRefusesPaneNotWaiting) or a refused kill.
Comparison grid:
| Choice | Current | A | B |
|---|---|---|---|
| R1 relayed act counting | approved (D2) | same | same |
| R2 tmux activity reader | approved (D3) | same | same |
| R3 count on success | plan: count before the act runs | count only when the act's Result has no Err | keep the plan |
Question D4:
D4 — Count an act only when it went through?
Project/branch/task: spec/engagement-order, plan Task 5 (#656).
ELI10: The plan counts your answer or message as use before matchblox has sent it. Some acts are then refused, for example an answer to a session that stopped waiting a second earlier. Those would still push the session up the list, though nothing reached it.
Stakes if we pick wrong: a session you failed to reach climbs; small, but the order then lies about what you did.
Recommendation: A because use should mean the text arrived; the change is one check on the result.
Completeness: A=10/10, B=8/10
Pros / cons:
A) Count only on success (recommended)
  ✅ The order reflects text that actually reached the session, never a refused try
  ✅ One check on the Result the act already returns; no new state
  ❌ A slow act counts a moment later than it was typed, which nobody can see
B) Keep the plan
  ✅ Counts at the moment the person acts, before any wait for the pane
  ❌ Refused answers, kills and messages raise a session that never got them
Net: count what happened, not what was tried; the cost is one line.
Header: Count when
Options:
A) Count only on success (recommended)
In act, record use after the act returns a Result with an empty Err. Test: TestARefusedAnswerIsNoUse (answer to a pane that no longer waits: Score 0). Human ~30 min / CC ~5 min.
B) Keep the plan
Count after the placement checks, before the act runs, as Task 5 says. Human ~30 min / CC ~5 min.
State: approved
Actual answer: A) Count only on success (D4, owner, 2026-12-08)
Accepted scope: In act, record use after the act returns a Result with an empty Err. Test TestARefusedAnswerIsNoUse.
History: none

### R4: How the 5 s release on Pocket and the Mac app is proven
Finding: 5 (Test review), P2, 8/10, plan Task 7 `func touched()` "restarts a 5 s timer" in NeedsYouModel, reviewer: plan-eng-review (this session)
Plan baseline: Task 7 tests only `ListHold.order` (the reorder rule); the timer that decides when the hold ends lives in NeedsYouModel with no test. ios/ has no unit-test target for the app (only MatchbloxKit tests and MatchbloxUITests).
Runtime evidence: `ls ios` shows MatchbloxKit/Tests and MatchbloxUITests only; NeedsYouModel.swift is in the app target (project.yml:125).
Comparison grid:
| Choice | Current | A | B | C |
|---|---|---|---|---|
| R1–R3 | approved (D2–D4) | same | same | same |
| R4 release timing proof | none | the rule "holding until 5 s after the last touch" lives in MatchbloxKit as `ListHold.Clock` (`touched(at:)`, `holds(at:) -> Bool`), unit-tested; the model only asks it | a UI test in MatchbloxUITests drives the demo list, touches, waits 5 s, checks the order | no automated test; checked by hand on TestFlight |
Question D5:
D5 — How do we prove Pocket and the Mac app let go after 5 seconds?
Project/branch/task: spec/engagement-order, plan Task 7 (#656).
ELI10: The plan tests the rule that keeps rows still, but not the clock that ends the hold. If the clock never fires, your Pocket list would freeze forever; if it fires early, rows move under your thumb. Today only the shared Swift library has unit tests, and the app's list model has none.
Stakes if we pick wrong: a list that never updates, or one that jumps while you touch it, ships unnoticed.
Recommendation: A because a pure clock in the tested library proves both edges in milliseconds, with no UI test flake.
Completeness: A=9/10, B=8/10, C=4/10
Pros / cons:
A) Clock in the library (recommended)
  ✅ Unit tests pin both edges: held at 4.9 s, released at 5 s, restarted by a new touch
  ✅ Pocket and the Mac app share one clock, so they cannot drift apart
  ❌ The view wiring (hover, touch) that calls touched() stays untested
B) UI test
  ✅ Proves the whole path from a real touch to the reordered list on screen
  ❌ A 5 s wait in UI tests is slow, and timing tests flake on CI runners
C) Check by hand
  ✅ No new test code; you see it on TestFlight
  ❌ A regression later ships silently; nobody re-checks by hand each release
Net: put the clock where tests are cheap; leave the thin view wiring to TestFlight.
Header: Hold timer
Options:
A) Clock in the library (recommended)
Add `ListHold.Clock` in MatchbloxKit (`touched(at: Date)`, `holds(at: Date) -> Bool`, rest 5 s); NeedsYouModel asks it. Tests testHeldJustBeforeFiveSeconds, testReleasedAtFiveSeconds, testATouchRestartsTheHold in ListHoldTests.swift. Human ~2 h / CC ~10 min.
B) UI test
MatchbloxUITests: open the demo list, touch it, change the order behind it, wait 5 s, assert the new order. Human ~1 day / CC ~40 min.
C) Check by hand
No automated proof; a TestFlight check list line in the PR. Human ~10 min / CC ~0.
State: approved
Actual answer: A) Clock in the library (D5, owner, 2026-12-08)
Accepted scope: Add `ListHold.Clock` in MatchbloxKit (`touched(at: Date)`, `holds(at: Date) -> Bool`, rest 5 s); NeedsYouModel asks it. Tests testHeldJustBeforeFiveSeconds, testReleasedAtFiveSeconds, testATouchRestartsTheHold in ListHoldTests.swift.
History: none

Approval readiness: PASS (R1–R4 approved by D2–D5; every accepted scope is in Tasks 5 and 7; no choice pending).

## Review sections

**Scope Challenge:** scope accepted as-is (D1: original arrangement). Findings 1–3 resolved by R1–R3; finding 4 checked clean.

**1. Architecture.** No further issues found. Flow:

```
 console act ─┐                      desk relay.go (sets Act.Person) ──► other host act()
 phone act  ──┼─► act() ── Result ok? ──► used(pane, Send) ─┐
 stream in  ──┼─► paneInput ── '\r'? Send : activeIn ───────┤
 stream open ─┘   (no Resume) ─────────────► used(Look) ────┤
 tmux focus ───► mux.ActivePanes(1m) per sample ─► Active ──┤
                                                            ▼
                         engage.Store (decay 2h, 24h forget, save ≤1/min)
                                                            │ Published (10 min, 1.5x)
                                                            ▼
              sample.Session.Use ──► state ──► desklist.Build (Use, then needOrder)
                                                │
                     console: Hold (5 s after a key) │ phone list ──► Pocket/Mac: ListHold + Clock
```
Production failure per path: a broken record file → StoreOff("engage") and need order (Task 5 test); a dead relay link → the act fails, nothing counts (R3); tmux gone → ActivePanes empty, no focus use.

**2. Code quality.** Observation, no change proposed (confidence 5/10): a session counted under its pane before its hook id arrives starts a new key once the id arrives, so its first seconds of use are lost. Spec: "The score belongs to the session id (else the pane)". The cost is seconds of use; no remedy asked.

**3. Tests.** Go: `go test` (ci.yml:144); Swift: MatchbloxKit `swift test` in CI.

```
CODE PATHS                                          USER FLOWS
[+] internal/engage                                 [+] Busy session climbs
  ├── Add/Active/Score  [★★★ planned] T1               ├── [★★ planned] console order — T3, T6
  ├── Save/Open/broken  [★★★ planned] T1               ├── [★★ planned] Pocket/Mac order — desk-built, T3
  └── Published 10m/1.5x[★★★ planned] T2               └── [GAP→manual] on two machines end to end (TestFlight)
[+] desklist Build/Hold [★★★ planned] T3, T4        [+] Holding still
[+] service use hooks   [★★★ planned] T5 (+R1–R3)      ├── [★★★ planned] console 5 s — T6
[+] mux.ActivePanes     [★★★ planned] T5 (R2)          ├── [★★★ planned] Swift clock — T7 (R4)
[+] Swift ListHold/Clock[★★★ planned] T7               └── [GAP→manual] hover/touch wiring (TestFlight)
COVERAGE: 9/11 paths planned with tests | 2 manual (two-machine, view wiring)
```
Test plan artifact written to the gstack project folder (local). Tests made obsolete: none.

**4. Performance.** No issues found. Per sample: one extra `tmux list-clients` call, O(sessions) decay math, a file write at most once a minute under `s.mu` (as `numbers.Assign` does). The record is bounded by the 24 h forget.

**Outside voice:** unavailable. Codex timed out (exit 124); the Claude fallback gave no report within five minutes. Missing coverage, not a pass.

**NOT in scope:** use shown in the list; pins or manual order; a setting to turn the order off; any change to the groups.

**What already exists:** `desklist.Build`/`needOrder` (one list for every screen), `statefile` + `numbers.Store` (the store pattern), `mux.TypedAt` (client activity per pane), `typesInto`/`typedPane` (which acts type), `relay.go` (act forwarding).

**Failure modes:** 0 critical gaps. Silent-failure check: a broken record logs one line and the list falls back to need order; a host without Use sorts after used rows, visibly in need order.

**Worktree parallelization:** Lane A: Tasks 1→2→5 (engage, service). Lane B: Tasks 3→4→6 (desklist, console). Lane C: Task 7 (Swift), after Task 4's rule is fixed. Task 8 after all; Task 9 last. 3 lanes, 2 parallel at the start / 1 sequential tail.

## Implementation Tasks

The plan's Tasks 1–9 stand, with R1–R3 folded into Task 5 and R4 into Task 7.

**Completion summary:** Step 0 scope accepted as-is; Architecture 1 finding (R1); Code quality 2 findings (R2, R3) + 1 observation; Tests 1 gap resolved (R4), diagram written; Performance 0; NOT in scope written; What already exists written; TODOS.md updates: 0 items (no TODOS.md, nothing deferred); Failure modes: 0 critical gaps flagged; Outside voice unavailable; Parallelization: 3 lanes, 2 parallel / 1 sequential.

## GSTACK REVIEW REPORT

| Review | Trigger | Why | Runs | Status | Findings |
|---|---|---|---|---|---|
| Eng review | `/plan-eng-review` | plan before build | 1 | CLEAR | 4 found, 4 resolved (R1–R4), 0 critical gaps |
| Outside voice | default-on | second opinion | 1 | UNAVAILABLE | codex timeout; fallback no report in 5 min |

**OUTSIDE COVERAGE:** missing (unavailable), not a pass.

**VERDICT:** ENG CLEARED — ready to implement.

NO UNRESOLVED DECISIONS
