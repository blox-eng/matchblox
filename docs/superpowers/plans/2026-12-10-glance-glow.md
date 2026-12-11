# Glance B and the glow Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The lock screen, the island, the Smart Stack and CarPlay show every
session as one dot (red and yellow glowing) and the 5 h limit as one named bar
per subscription; the burning match is gone.

**Architecture:** The desk already sends every session's dot and every
account's windows in the Live Activity's content state; it only raises the dot
cap from 24 to 75. MatchbloxKit's `IslandLook` gains the bars and the glow as
plain values and loses the limit match. The widget views in
`ios/MatchbloxIsland/SessionsFace.swift` draw them.

**Tech Stack:** Go (desk push), Swift/SwiftUI/WidgetKit (MatchbloxKit, the
MatchbloxIsland extension).

**Spec:** `docs/superpowers/specs/2026-12-10-glance-list-notify-design.md`,
part 1 (Glance). Order of work item 2.

## Global Constraints

- Approach B, owner 2026-12-10: no setting brings the match back.
- Lock screen and expanded island: 9 pt dots, up to 3 rows (about 75 dots),
  past that `+N`. Compact island: 10 dots as today.
- Glow on `.waits` (60 %) and `.works` (48 %), about 1.1× the dot's size;
  quiet, ended and limit-stopped dots stay flat.
- Bar row: the subscription's name, a 3 pt bar of the used share, the percent
  and the reset time (`work 72% · 17:40`). 90 % or more turns red. The
  expanded island fits two on one line; a third goes to `+1`.
- Layout top to bottom: dots, bars, then `LineView` (and `Answer`/`Open` on
  the expanded island), as today.
- The Usage face (`UsageFace.swift`) does not change.
- A limit that stopped the agents still shows `Back at 17:00` and blue dots.
- The Live Activity body stays under the 3072-byte budget of
  `TestTheIslandsLiveActivityStaysWellUnder4KB` (measured: 2037 bytes at 75
  dots).
- Public text: no private names, hosts, users or paths; use `desk`,
  `build-box`, `alice`. Changelog headline ≤ 7 words.
- Swift is proven only by CI on a pushed `build/*` branch; Go tests run
  locally under the isolated env file.

## Calls (made while planning; the executor keeps them)

- The app's loading screen keeps its 2 × 12 grid: `wideDots` and
  `dotsPerRow` stay for it and the Smart Stack; the glance gets its own
  `glanceDots = 75` and `glancePerRow = 25`.
- Smart Stack and CarPlay: their 12 dots, then one bar line with at most one
  bar and `+N` (the face is too small for more).
- A bar's subscription is the account's name from `IslandNames.account(n)`,
  the same name the Usage face shows. Only accounts with a `5h` window get a
  bar, in the desk's order. A spent window (100 % while work still runs)
  shows as 100 %, red.
- Bar colours: the fill is `Tokens.muted`, red is `IslandLook.Dot.waits`'s
  colour, the track is `Tokens.hair`.

## Review Focus

1. No account has a 5 h window (an API-key plan, or an old desk with no
   accounts). Expect no bar row and no gap; the dots and the line stay.
2. More sessions than 75. Expect every wait still shown and `+N` muted at
   the end, as the desk caps them.
3. An old app on a new desk gets 75 dots. Expect it to show its own 24 and
   `+N`, with no crash.
4. A reset time on another day (a window that resets past midnight). Expect
   the weekday, `Fri 01:10`, not a bare time that reads as today.
5. Reduce Motion and the glow. Expect the glow to be still and drawn anyway:
   it is a halo, not motion.

---

### Task 1: The desk sends up to 75 dots

**Files:**
- Modify: `internal/push/payload.go:46-48`
- Test: `internal/push/island_test.go` (`TestTheIslandsLiveActivityStaysWellUnder4KB`, `TestIslandDotsKeepEveryWaitPastTheCap`)

**Interfaces:**
- Produces: `push.MaxDots = 75`. The content state's `dots` carries up to 75 letters; `more` counts the rest.

- [ ] **Step 1: Make the size test reach the new cap.** In
  `TestTheIslandsLiveActivityStaysWellUnder4KB`, change `for i := range 40`
  to `for i := range 80`, and assert `len(cs.Dots) == 75` instead of
  `MaxDots`. In `TestIslandDotsKeepEveryWaitPastTheCap` the literals assume
  24: make the first input `strings.Repeat("b", 77) + "iwdw"` (81 dots, more
  6), and the session loop `range 81` with `got.Burn != 81` and
  `got.Dots != strings.Repeat("b", 75)`, so the test pins 75, not the
  constant.
- [ ] **Step 2: Run it and watch it fail.**
  Run: `go test ./internal/push -run 'TestTheIslandsLiveActivity|TestIslandDots' -count=1` (with the isolated env).
  Expected: both FAIL: `not the largest: dots 24`, and `dots "bbb…" more 57`.
- [ ] **Step 3: Set `const MaxDots = 75`** and change its comment to say
  three rows of 25 on the lock screen and the expanded island.
- [ ] **Step 4: Run the push package.**
  Run: `go test ./internal/push -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(push): the island carries up to 75 dots`.

### Task 2: IslandLook draws bars and the glow, and forgets the match

**Files:**
- Modify: `ios/MatchbloxKit/Sources/MatchbloxKit/IslandLook.swift`
- Test: `ios/MatchbloxKit/Tests/MatchbloxKitTests/IslandLookTests.swift`

**Interfaces:**
- Consumes: `IslandState.accounts: [AccountUse]` (`n`, `windows` of `WindowUse` `name`/`pct`/`resets`/`spent`), `IslandNames.account(_:)`, `IslandLook.when(_:now:zone:approx:)`.
- Produces:
  - `IslandLook.glanceDots = 75`, `IslandLook.glancePerRow = 25`
  - `struct IslandLook.LimitBar: Equatable, Sendable { var account: Int; var pct: Int; var resets: Date?; var hot: Bool }`
  - `static func limitBars(_ s: IslandState) -> [LimitBar]`
  - `static func barsShown(_ s: IslandState, max: Int) -> (bars: [LimitBar], more: Int)`
  - `static func barText(_ b: LimitBar, names: IslandNames, now: Date, zone: TimeZone = .current) -> String`
  - `static let barsExpanded = 2`, `static let barsSmall = 1` (lock screen shows all: the desk caps accounts at 4)
  - `static func glow(_ d: Dot) -> Double?`: `0.60` for `.waits`, `0.48` for `.works`, nil else; `static let glowSpread = 1.1` (halo size over dot size).
  - Removed: `LimitMatch`, `limitMatch`, `fiveHours`, `LimitBurn`, `limitBurn`, `limitSmokes`, `LimitMotion`, `limitMotion`. `stopped`, `backAt`, `back`, `Match`, `TopState`, `lit` stay (the line and the app's tray use them).

- [ ] **Step 1: Write the failing tests** (replace the four match tests
  `testTheMatchIsWhatIsLeftOfTheFiveHours`,
  `testTheHeadIsLitWhileWorkRunsUnlitWhenQuietAndBlueWhenALimitStops`,
  `testTheMatchBurnsAsTheOldOneDid`,
  `testEachLookMovesItsOwnWayAndReduceMotionStillsIt`; keep the `stopped`
  asserts in a test of their own):

```swift
func testEachSubscriptionWithAFiveHourWindowHasABar() {
    var s = state("bi", burn: 1)
    s.accounts = [account(1, 72, resets: noon), account(2, 40, name: "wk"), account(3, 91)]
    XCTAssertEqual(IslandLook.limitBars(s), [.init(account: 1, pct: 72, resets: noon, hot: false),
                                             .init(account: 3, pct: 91, resets: nil, hot: true)])
    s.accounts = []
    XCTAssertEqual(IslandLook.limitBars(s), [], "no window: no bar")
}

func testABarAtNinetyIsRedAndASpentOneIsFull() {
    var s = state("b", burn: 1)
    var spent = WindowUse(name: "5h", pct: 100); spent.spent = true
    s.accounts = [account(1, 89), account(2, 90), AccountUse(n: 3, windows: [spent], lasts: false)]
    XCTAssertEqual(IslandLook.limitBars(s).map(\.hot), [false, true, true])
    XCTAssertEqual(IslandLook.limitBars(s).last?.pct, 100)
}

func testTheBarSaysItsNamePercentAndReset() {
    let b = IslandLook.LimitBar(account: 1, pct: 72, resets: noon.addingTimeInterval(5 * 3600 + 40 * 60), hot: false)
    XCTAssertEqual(IslandLook.barText(b, names: names, now: noon, zone: utc), "Max 72% · 17:40")
    let late = IslandLook.LimitBar(account: 1, pct: 72, resets: noon.addingTimeInterval(13 * 3600 + 10 * 60), hot: false)
    XCTAssertEqual(IslandLook.barText(late, names: names, now: noon, zone: utc), "Max 72% · Sat 01:10")
    XCTAssertEqual(IslandLook.barText(.init(account: 9, pct: 5, resets: nil, hot: false), names: names, now: noon, zone: utc), "account 9 5%")
}

func testTheExpandedIslandShowsTwoBarsThenMore() {
    var s = state("b", burn: 1)
    s.accounts = [account(1, 10), account(2, 20), account(3, 30)]
    let shown = IslandLook.barsShown(s, max: IslandLook.barsExpanded)
    XCTAssertEqual(shown.bars.map(\.account), [1, 2])
    XCTAssertEqual(shown.more, 1)
}

func testTheGlanceReadsThreeRowsOfTwentyFive() {
    XCTAssertEqual(IslandLook.dotRows(Array(repeating: .idle, count: 75), perRow: IslandLook.glancePerRow).map(\.count), [25, 25, 25])
    let s = state(String(repeating: "b", count: 75), more: 9)
    XCTAssertEqual(IslandLook.dotsShown(s, max: IslandLook.glanceDots).more, 9, "the desk's cap shows as +9")
}

func testRedAndYellowGlowAndTheRestAreFlat() {
    XCTAssertEqual(IslandLook.glow(.waits), 0.60)
    XCTAssertEqual(IslandLook.glow(.works), 0.48)
    for d in [IslandLook.Dot.idle, .done, .out] { XCTAssertNil(IslandLook.glow(d)) }
}
```

  `noon` is a fixed `Date` on a Friday at 12:00 UTC, added beside `utc`
  (e.g. `Date(timeIntervalSince1970: 1_796_990_400)`, 2026-12-11 12:00 UTC,
  a Friday). Account 1 is `Max` in the test's `names`.
- [ ] **Step 2: RED.** Swift does not build here; the tests name symbols that
  do not exist yet, so CI fails to compile them. Ledger this as the RED ruling
  (as in PR 1) and go on.
- [ ] **Step 3: Implement the Produces block in `IslandLook.swift`.** Replace
  the `// MARK: the limit match` section with `// MARK: the limit bars`.
  `barText` is `"<name> <pct>%"` plus `" · " + when(resets, approx: false)`
  when a reset is known. Replace the header comment of `IslandLook` ("one
  match lying down") with the bars.
- [ ] **Step 4: Commit** `feat(pocket): the glance shows one bar per subscription`.
  Green is proven in Task 3's CI run, with the views that use it.

### Task 3: The faces draw full-width dots, bars and the glow

**Files:**
- Modify: `ios/MatchbloxIsland/SessionsFace.swift` (all four faces; delete `LimitMatchView`; add `LimitBars`)
- Modify: `ios/Shared/Dots.swift` (`DotView`'s shadow from `IslandLook.glow`)
- Modify: `ios/MatchbloxIsland/IslandPreviews.swift:63` (comment: no match)
- Modify: `docs/phone.md:486-495`, `www/index.html:262`, `CHANGELOG.md` (Unreleased → Changed)

**Interfaces:**
- Consumes: everything Task 2 produces; `IslandModel.now`.

- [ ] **Step 1: `DotView`** draws its shadow only when `IslandLook.glow(dot)`
  is non-nil: `color: dot.colour.opacity(glow)`, `radius: size * IslandLook.glowSpread / 2`.
  Remove the `glows` property if nothing else uses it.
- [ ] **Step 2: `LimitBars` view** (in `SessionsFace.swift`): given
  `bars`, `more`, `names`, `now`, `perLine` (1 on the lock screen, 2 on the
  expanded island, 1 on small) draws each bar as a muted text
  `barText(...)` above a 3 pt capsule track (`Tokens.hair`) filled to `pct`
  (`Tokens.muted`, or `IslandLook.Dot.waits.colour` when `hot`), then
  `IslandLook.moreText(more)` muted. With no bars it draws nothing.
- [ ] **Step 3: The faces.** `SessionsLock` and `SessionsExpanded`: dots
  `DotRows(dots:, more:, size: 9, perRow: IslandLook.glancePerRow)` from
  `dotsShown(m.state, max: IslandLook.glanceDots)` across the full width,
  then `LimitBars` (lock: all bars, one per line; expanded:
  `barsShown(max: barsExpanded)` on one line), then the line as today.
  `SessionsSmall`: its 12 dots, then `LimitBars` with
  `barsShown(max: barsSmall)`, then its line. Delete `LimitMatchView`.
  Update the file's header comment.
- [ ] **Step 4: Docs.** `docs/phone.md`: replace "And one match lying down
  for the 5 h limit: it burns down … such as `Back at 19:50`." with: one
  bar per subscription for its 5 h window, with its name, percent and reset
  time (`work 72% · 17:40`), red from 90 %; red and yellow dots glow; up to
  75 dots, then `+N`; a limit that stops the agents turns their dots blue
  and the line says when they come back (`Back at 19:50`). `www/index.html`
  "The buzz" card: add that the lock screen shows every session as one dot
  and each subscription's 5 h limit as one bar. `CHANGELOG.md` Unreleased →
  Changed: `**The lock screen shows every session.**` then one sentence:
  the match is gone; up to 75 dots fill the width, red and yellow glow, and
  each subscription's 5 h limit is a named bar.
- [ ] **Step 5: Private-name scan, then commit**
  `feat(pocket): every session and every limit at a glance`.
- [ ] **Step 6: Prove it.** Run the full Go suite under the isolated env
  (Expected: every package `ok`). Push `build/glance-glow`; open the draft
  PR; wait for `ios` (MatchbloxKit tests and the app and widget build).
  Expected: green, with Task 2's tests run and passing.
- [ ] **Step 7: Final review** (one fresh reviewer, whole branch), fix
  Critical/Important with a failing test first, then TestFlight
  (`ios-release.yml`, `platform=ios` and `mac`) from `build/glance-glow`.
  The PR merges only after the owner approves that build.
