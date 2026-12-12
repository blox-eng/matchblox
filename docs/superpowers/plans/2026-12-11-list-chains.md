# Chains and Rows in the Pocket List Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pocket's list draws a chain as the console draws it, a held member shows only in HELD with a muted line in its chain's place, and the rows become cards, lines and folds.

**Architecture:** PR 3 of the five in the spec's order of work. One rule in `desklist` decides what a chain block is: two or more members that are not held, waiting members included. `desklist` also owns the block's step. The console and the phone list both read that rule. `phoneList` sends the block facts in new `PhoneSession` and `PhoneChain` fields. A pure MatchbloxKit function turns the rows into list lines, so a unit test covers the layout. `NeedsYouView` draws those lines.

**Tech Stack:** Go 1.27 (desklist, service, app), Swift 6 / SwiftUI (MatchbloxKit, Pocket, Mac app).

**Spec:** `docs/superpowers/specs/2026-12-10-glance-list-notify-design.md`, sections "2. List" and "Rulings"; Tasks 6–9: `docs/superpowers/specs/2026-12-12-calm-list-design.md`.

## Global Constraints

- The order is the desk's: no new order (#656 owns it).
- No change to the console TUI's look, beyond the held ruling: a held member shows only in HELD, tagged with its chain, and its chain shows a muted line in its place ("Held until 14:00 · below").
- Counting: a block needs two or more members that are not held. `step N of M` counts every step of the chain. With one member left, the row is a plain row tagged `≋ <chain>`, with the muted held line under it. A held head goes to HELD like any member; the head line stays with the chain.
- The head line carries, as `chainHead` draws it: name, step, match count, `+ N wait`, and a headless head with no members.
- The desk fills the phone fields from the same `desklist` rows the TUI draws, never from `doc.Chains` order. The old `chain` name field stays for old apps.
- Needs-you rows are cards. Working rows are one line. Quiet and ended fold into one line each (`15 quiet`, `6 ended`), which opens on a tap. "Ended" means the QUIET rows whose dot is `d`. The desk still sends four groups.
- Public text never names private hosts, people or other products. Examples use `desk`, `build-box`, `alice`.
- Each Pocket PR merges only after the owner approves its TestFlight build.
- Changelog headline: 7 words or fewer. Landing page: 480 words or fewer (`TestTheLandingIsShort`).

## Rulings made while planning

- 2026-12-11: the card's second line is `machine · repo`, not `machine · branch`. The phone gets no session branch today (`state.StartBranch` is only the branch the session started from). Cost if wrong: the card names the repo, not the branch, until a later PR sends the branch.
- 2026-12-11: the card's ask line uses the words the desk already sends: the question; else `Asks you to approve a tool` for a permit; else the last said line. "Wants to run make migrate" needs the tool's command, which PR 4 (notification fields) adds. Cost if wrong: until PR 4, a permit card says less than the mockup.
- 2026-12-11: the step's lead member is the chain's first listed member that is not held, in the desk's order. `desklist` owns this, and the console's `chainHead` reads it too. Before, the console picked the most urgent member by its own sort. The two picks differ only when use reorders members inside a chain. Cost if wrong: a console head line can show a different step than before, in that case.

## Review Focus

1. A chain whose only members that are not held are on another computer than the head: blocks are per host (`ChainKey{Host, ID}`). Pocket must not merge two hosts' chains with the same id. The `testTwoHostsWithOneChainIDStayTwoBlocks` test pins this (Task 4).
2. A chain with one member and one or more waiting members is still a block (members plus waits ≥ 2). The `TestAMemberAndAWaitMakeABlock` test pins this (Task 1).
3. An old desk that sends no `chain_id`: Pocket must draw plain rows, as today, never an empty block. The `testAnOldDeskDrawsPlainRows` test pins this (Task 4).
4. A held member whose hold has no end time: the held line reads `Held · below`, with no "until". The `testAHeldLineWithNoEndSaysHeld` test pins this (Task 4).
6. A drag that crosses into another group: the row stays in its own group (`.onMove` per section), and nothing is sent (Task 8).
7. A settle wait that ends with no new tick: the phone and the console still redraw (the service's `time.AfterFunc`, the console's `tea.Tick`) (Task 6).
5. A fold with zero rows draws nothing: an empty group takes no space. The `testNoQuietRowsMeansNoFold` test pins this (Task 4).

---

### Task 1: One block rule and the block's step in desklist

**Files:**
- Modify: `internal/desklist/desklist.go` (`Row`, `Index`, `indexChains`, `Build`)
- Test: `internal/desklist/desklist_test.go`, fixtures in `testdata/desklist/` as needed

**Interfaces:**
- Produces:
  - `Row.Tag string`: the chain id of a row that is in a chain but not drawn inside its block. This is a held member, or the one member left. It is empty otherwise. `Row.Chain` stays the id of a row inside a block.
  - `type Block struct { Members []Key; Held []Key; Waits, Step, Steps int }`. `Members` are the listed members that are not held, in team order. `Held` are the held members, in team order. `Waits` counts the members that wait for recover. `Step` is 1-based. `Steps` is `len(Members)+len(Held)+Waits`.
  - `Index.Blocks map[ChainKey]Block`: one entry for each chain with `len(Members)+Waits >= 2`.
  - `func (ix Index) BlockOf(k ChainKey) (Block, bool)`.

- [ ] **Step 1: Write the failing tests** in `desklist_test.go`, using the existing `twoHosts`, `withUse` and `groupsOf` helpers:
  - `TestAHeldMemberLeavesALoneRowTagged`: hold `chain-b`. The `chain-a` row has `Chain == ""` and `Tag == "<chain id>"`, and `ix.Blocks` has no entry for the chain. The held `chain-b` row is in HELD with `Tag` set.
  - `TestTwoFreeMembersMakeABlockWithTheHeldOneListed`: with a third member held, `Blocks[k].Members` has 2 entries, `Held` has 1, and `Steps == 3`.
  - `TestAMemberAndAWaitMakeABlock`: one listed member and one waiting mate (`ChainsView.Mates` with `Wait`). The block exists, with `Waits == 1`.
  - `TestTheStepIsTheFirstListedFreeMember`: three members in team order a, b, c, and the desk lists b first. `Step == 2`. With one wait ahead of b in team order, `Step == 3`.
  - `TestAHeldHeadKeepsTheHeadLine`: hold the head row. It is in HELD, and `Blocks[k]` still exists for its members.

- [ ] **Step 2: Run them to see them fail**

Run: `set -a; . <iso.env>; set +a; go test ./internal/desklist/ -run 'Held|Block|Step|Wait' -v`
Expected: FAIL to compile (`Tag`, `Blocks`, `Block` undefined).

- [ ] **Step 3: Implement.** In `indexChains`, count `present` only over sessions that are not held. A held member is then never in `ix.Of`, so `NeedGroup` keeps it in HELD without a special case. Count waits from the host's `ChainsView.Mates` (`Wait != nil`), as `app.waitsOf` does. Build `Blocks` after `Build` sorts the rows, so `Step` can use the first listed free member. `Step` is that member's index in team order + 1 + the waits before it in team order, the same arithmetic as `app.aheadOf`. Set `Row.Tag` for held members and for a lone free member: the first of `TeamsOf` that has another member, held or free.

- [ ] **Step 4: Run the package tests**

Run: `go test ./internal/desklist/ ./internal/app/ ./internal/service/`
Expected: desklist PASS. If app or service fail on the old held lifting, fix them in Tasks 2 and 3, not here. Write down which tests fail.

- [ ] **Step 5: Commit** `feat(desklist): one rule for a chain block and its step`

### Task 2: The console reads the block rule

**Files:**
- Modify: `internal/app/sidelist.go` (`buildSideGroups`, `sideUnit.step`), `internal/app/siderow.go` (`chainHead`, the row draw)
- Test: `internal/app/siderow_test.go`, `internal/app/sidelist_test.go`

**Interfaces:**
- Consumes: `Index.BlockOf`, `Row.Tag`, `Block.Step`, `Block.Steps` (Task 1).
- Produces: `sideUnit.held []sample.Session`, the held members drawn as a muted line in the unit.

- [ ] **Step 1: Write the failing tests:**
  - `TestALoneMemberIsAPlainRowTagged`: the row renders `≋ <chain>` after its name, with no head line.
  - `TestAHeldMemberLeavesAMutedLineInItsChain`: the block renders the line `Held until 14:00 · below` (or `Held · below` with no end time) as its last link. The held row in HELD renders `≋ <chain>`.
  - `TestTheHeadLineReadsTheDesksStep`: `chainHead` shows `step 2 of 3 · 2` for the fixture in Task 1's step test.

- [ ] **Step 2: Run them to see them fail.** Run `go test ./internal/app/ -run 'Lone|Muted|DesksStep' -v`. Expected: FAIL.

- [ ] **Step 3: Implement.** A unit is a block only when `BlockOf` says so. Otherwise its one free member is a plain unit with the tag. `step()` returns `Block.Step` and `Block.Steps`. The held line is faint ink, in place of the member, in the block's group. The HELD row gets the same faint `≋ <chain>` tag.

- [ ] **Step 4: Run** `go test ./internal/app/ ./internal/desklist/`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(console): a held member leaves a muted line in its chain`

### Task 3: The desk sends the block facts to the phone

**Files:**
- Modify: `internal/proto/phone.go` (`PhoneSession`, `PhoneChain`), `internal/service/phonelist.go`
- Test: `internal/service/phonelist_test.go`, `internal/proto/phone_test.go`

**Interfaces:**
- Consumes: `Row.Chain`, `Row.Tag`, `Row.Head`, `Index.Blocks` (Task 1).
- Produces (JSON):
  - `PhoneSession.ChainID string` (`chain_id,omitempty`): the row's `Chain`, else its `Tag`.
  - `PhoneSession.Head bool` (`head,omitempty`).
  - `PhoneSession.InBlock bool` (`in_block,omitempty`): true when `Row.Chain != ""`.
  - `PhoneChain` gains `ID` (`id`), `Host` (`host`), `Step` (`step`), `Steps` (`steps`), `Waits` (`waits,omitempty`). `Name` and `Count` stay. `Count` is `len(Members)`.
  - `PhoneState.Chains` lists exactly the desk's blocks, in the order their first row comes.

- [ ] **Step 1: Write the failing tests** in `phonelist_test.go`, with the existing `phoneList(proto.PhoneHost{Name: "desk"}, d, nil)` probe:
  - `TestPhoneListSendsTheBlockAndItsStep`: two free members. Both rows have `ChainID`, `InBlock`, and one `PhoneChain` with `ID`, `Host == "desk"`, `Step`, `Steps`.
  - `TestPhoneListTagsTheHeldAndTheLoneMember`: hold one of two members. No `PhoneChain` is sent. Both rows have `ChainID` and `InBlock == false`. The held row's `Group` is `HELD`.
  - `TestPhoneListKeepsTheOldChainName`: `Chain` (the name) is still set on member rows.

- [ ] **Step 2: Run them to see them fail.** Run `go test ./internal/service/ -run PhoneList -v`. Expected: FAIL to compile.

- [ ] **Step 3: Implement** in `phoneList`. Fill the fields from `rows` and `ix` after `desklist.Build`. Build `p.Chains` from `ix.Blocks`, not from `proto.Phone`'s `doc.Chains`. Keep `proto.Phone` filling `Chain` (the name) for the island and old apps.

- [ ] **Step 4: Run** `go test ./internal/proto/ ./internal/service/ ./internal/push/`, then the whole suite under the isolated env. Expected: PASS. Measure the Live Activity payload test's size against its budget, and write down the bytes.

- [ ] **Step 5: Commit** `feat(service): the phone list carries each chain block`

### Task 4: MatchbloxKit lays out the list lines

**Files:**
- Modify: `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneState.swift` (decode the new fields; old payloads decode as before)
- Create: `ios/MatchbloxKit/Sources/MatchbloxKit/ListLines.swift`
- Test: `ios/MatchbloxKit/Tests/MatchbloxKitTests/ListLinesTests.swift`

**Interfaces:**
- Consumes: the JSON fields from Task 3.
- Produces:
  ```swift
  public enum ListLine: Equatable, Sendable {
      case row(PhoneSession)                       // a card, a line, or a plain tagged row
      case chainHead(PhoneChain)
      case member(PhoneSession, last: Bool)        // ├ or └
      case heldLine(name: String, until: Date?, last: Bool)
      case fold(kind: Fold, count: Int)            // .quiet or .ended, closed
  }
  public enum Fold: String, Sendable { case quiet, ended }
  public enum ListLines {
      public static func lines(group: String, rows: [PhoneSession], chains: [PhoneChain],
                               held: [PhoneSession], open: Set<Fold>) -> [ListLine]
  }
  ```
  `held` holds the HELD rows of the same desk, so a block can draw the held line of a member that sits in HELD.

- [ ] **Step 1: Write the failing tests:**
  - `testABlockDrawsItsHeadAndLinks`: a block of two members gives `[.chainHead, .member(a, last: false), .member(b, last: true)]`.
  - `testAHeldMemberIsAMutedLineInItsBlock`: a block of two free members and one held gives a `.heldLine` with `last: true` after the members.
  - `testALoneMemberIsAPlainRowThenItsHeldLine`: `[.row(a), .heldLine(...)]`.
  - `testTwoHostsWithOneChainIDStayTwoBlocks`.
  - `testAnOldDeskDrawsPlainRows`: no `chain_id` gives only `.row`.
  - `testAHeldLineWithNoEndSaysHeld`: `until == nil`.
  - `testQuietSplitsIntoQuietAndEndedFolds`: rows with dot `d` count as ended. When closed, the result is `[.fold(.quiet, n), .fold(.ended, m)]`. When `open` has `.quiet`, the quiet rows follow their fold line.
  - `testNoQuietRowsMeansNoFold`.

- [ ] **Step 2: RED.** It cannot run on Linux. The tests name `ListLines`, which does not exist yet. CI on the pushed branch is the proof: write it down as a ruling, as in PR 2.

- [ ] **Step 3: Implement** `ListLines.lines`. It is pure, with no SwiftUI.

- [ ] **Step 4: Push** `build/list-chains`. The `ios` CI job runs the MatchbloxKit tests. Expected: PASS.

- [ ] **Step 5: Commit** `feat(pocket): lay out chain blocks and folds in the list`

### Task 5: Pocket and the Mac app draw the lines

**Files:**
- Modify: `ios/Matchblox/NeedsYouModel.swift` (`Section` carries `[ListLine]`-based items, and the folds that are open), `ios/Matchblox/NeedsYouView.swift` (draw each `ListLine`), `ios/Matchblox/RowText.swift` (`askLine`)
- Test: `ios/MatchbloxUITests` (the existing list UI test: a fixture block and a fold tap)

**Interfaces:**
- Consumes: `ListLines.lines`, `ListLine`, `Fold` (Task 4).
- Produces: `RowText.askLine(_ s: PhoneSession) -> String`. It gives the question; else `Asks you to approve a tool` when `permits`; else the last said line.

- [ ] **Step 1: Write the failing UI test:** the demo list shows `≋` and `step` in one row, a `15 quiet` fold, and its rows after a tap on the fold. Use identifiers: `chain-<host>-<id>`, `fold-quiet`, `fold-ended`, `held-line-<name>`.
- [ ] **Step 2: RED** comes through CI, as in Task 4.
- [ ] **Step 3: Implement the drawing:**
  - Needs-you card: the glowing `DotView` (glow from PR 2), the name, `askLine`, then `host · repo` muted.
  - Working rows: one line.
  - Block: the head line, then `├`/`└` members in faint ink.
  - Held line: muted.
  - Folds: one line, which opens on a tap, with `.animation(.snappy)`.
  - The swipes, the tap, the hold and VoiceOver stay on every session row, as today.
- [ ] **Step 4: Push.** The `ios`, the UI test on a simulator, and `Test (macos-latest)` pass.
- [ ] **Step 5: Commit** `feat(pocket): cards, chain blocks and folds in the list`

### Task 6: The list settles for 3 seconds

Spec: `docs/superpowers/specs/2026-12-12-calm-list-design.md` §4. `engage` already holds a published use for `Settle = 10 * time.Minute`, so the jumps are group moves; this task settles them.

**Files:**
- Create: `internal/desklist/settle.go`, `internal/desklist/settle_test.go`
- Modify: `internal/app/lists.go:183` (the model keeps one `desklist.Settle`), `internal/service/phonelist.go:56` and `internal/service/service.go` (the service keeps one `Settle` and republishes the phone state when its wait ends)

**Interfaces:**
- Produces: `const SettleFor = 3 * time.Second`; `type Settle struct{...}`; `func (st *Settle) Apply(rows []Row, now time.Time) (out []Row, wait time.Duration)`. `out` is the order to draw; `wait > 0` means "call again after wait, the order may change". The zero `Settle` is ready.

Rules, in this order:
1. First call, a key added or gone, a row whose `Group` becomes `Waits`, or a row whose `Chain`, `Tag` or `Session.Place` changed: take the new order now.
2. Else, if the new order of keys or groups differs from the shown one: show the shown order (each row's fresh data, but its shown `Group`, so it stays under its header) until the order has been still for `SettleFor`; each new difference starts the wait again.
3. Else: take the new rows.

- [ ] **Step 1: Write the failing tests** in `settle_test.go`:
  - `TestAMoveIntoNeedsYouIsAtOnce`: a row goes Working → Waits; `Apply` returns it under Waits at once, `wait == 0`.
  - `TestAMoveOutOfNeedsYouWaitsThreeSeconds`: Waits → Working at t; at t+1s it is still under Waits and `wait == 2*time.Second`; at t+3s it is under Working.
  - `TestEachChangeStartsTheWaitAgain`: changes at t and t+2s; at t+4s the old order still shows; at t+5s the new one.
  - `TestANewSessionShowsAtOnce`: a new key shows in the first call that has it.
  - `TestAPlaceChangeIsAtOnce`: a row's `Session.Place` changes; the new order shows at once.
- [ ] **Step 2: Run** `go test ./internal/desklist -run 'Settle|AtOnce|Waits|Wait'`. Expected: FAIL, `Settle` undefined.
- [ ] **Step 3: Implement `Settle.Apply`.** Wire it: the console calls it after `desklist.Build` and schedules a `tea.Tick(wait, …)` rebuild when `wait > 0`; the service calls it in `phoneList`'s caller and arms one `time.AfterFunc(wait, …)` that republishes. The island reads rows as built: it draws Needs you only, which never waits.
- [ ] **Step 4: Run** `go test ./internal/desklist ./internal/app ./internal/service`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(desklist): the list settles for 3 seconds before rows move`

### Task 7: The person's own order

Spec §3. The place lives with the session on its own host, as `Use` does (`internal/engage`), so every screen that merges hosts sees one order.

**Files:**
- Create: `internal/place/place.go`, `internal/place/place_test.go` (a store: session key → place, saved as `place.json` next to state.json with `statefile`, sessions gone for `engage.Forget` dropped)
- Modify: `internal/sample/sampler.go` (`Place float64 \`json:"place,omitempty"\``, next to `Use`), `internal/service/use.go` (publish `Place` where `Use` is published), `internal/service/actions.go:264,324` and `internal/service/hands.go:18` (the act `place:<pane>`, text = the place as a decimal, is the person's own, like `park:`), `internal/desklist/desklist.go:381-392` (sort)

**Interfaces:**
- Produces: `place.Store` with `Set(key string, p float64)`, `Published(keys []string) []float64`, `Prune(keys []string, now time.Time)`, `Save() error`; `sample.Session.Place`; the act `proto.PlacePrefix = "place:"`.
- Sort inside a group: a placed session (Place > 0) before an unplaced one; placed ones by Place, higher first; then use, then need, as today. A chain's place is its highest member's place (as `useOf` does for use).

- [ ] **Step 1: Write the failing tests:**
  - `place_test.go`: `TestASetPlaceIsPublished`, `TestAGoneSessionIsForgotten`.
  - `desklist_test.go`: `TestAPlacedSessionLeadsItsGroup` (an unused placed session above a used unplaced one), `TestAPlacedSessionThatAsksStillGoesUp` (placed in Working, asks → under Waits; stops asking → back to its place), `TestAChainTakesItsHighestPlace`.
  - `service` (actions test): `TestAPlaceActSetsThePlace` (a phone act `place:%1` text `2500` → the session publishes `Place == 2500`), `TestAPlaceActWithNoNumberIsRefused` (text `abc` → `res.Err` names the fix).
- [ ] **Step 2: Run** `go test ./internal/place ./internal/desklist ./internal/service -run 'Place'`. Expected: FAIL.
- [ ] **Step 3: Implement** the store, the field, the act and the sort.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(desk): the person puts sessions in their own order`

### Task 8: Drag to reorder in Pocket and the Mac app

**Files:**
- Modify: `ios/MatchbloxKit/Sources/MatchbloxKit/PickMark.swift` (`PhoneAct.place(_ s:, at:)`), `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneState.swift` (decode `place`), `ios/Matchblox/NeedsYouView.swift`, `ios/MatchbloxMac/MacListView.swift`
- Create: `ios/MatchbloxKit/Sources/MatchbloxKit/Places.swift`, `ios/MatchbloxKit/Tests/MatchbloxKitTests/PlacesTests.swift`

**Interfaces:**
- Produces: `public enum Places { public static func between(above: Double?, below: Double?) -> Double }`: no neighbours → `1000`; only below → `below + 1000`; only above → `above / 2`; both → the midpoint. `PhoneAct.place(s, at:)` = `PhoneAct(recID: "place:" + s.pane, text: <at, no exponent>, confirm: "", id: s.id)`.
- A drop moves a row only inside its group (List `.onMove` per section). A chain block moves as one: the act goes to the block's lead member.

- [ ] **Step 1: Write the failing tests** `PlacesTests`: `testTheFirstPlaceIsAThousand`, `testATopDropGoesAboveTheFirst`, `testABottomDropHalvesTheLast`, `testADropBetweenTakesTheMidpoint`, `testAPlaceActCarriesTheNumber` (`text == "2500"`), `testAnOldDeskSendsNoPlace` (missing `place` decodes as 0).
- [ ] **Step 2–4:** implement; push; CI `ios` and `Test (macos-latest)` pass.
- [ ] **Step 5: Commit** `feat(pocket): drag a session to its place`

### Task 9: A tap opens and folds; no hint text

**Files:**
- Modify: `ios/Matchblox/MatchbloxApp.swift:248` (`onSession`: on a wide screen set `folded = true`), `ios/MatchbloxMac/MacWindow.swift:51,83-95,122-133` (a `columnVisibility` binding: `open(row)` sets `.detailOnly`; a row that asks keeps `.all`; the empty pane drops "Type in its pane, or tap ⌥Space to speak")
- Test: `ios/MatchbloxUITests` (`testATapOnAQuietRowFoldsTheList` on an iPad simulator; `testATapOnARowThatAsksKeepsTheList`)

- [ ] **Step 1:** Write the UI tests. **Step 2–4:** implement; push; CI passes.
- [ ] **Step 5: Commit** `feat(pocket): a tap opens the session and folds the list`

### Task 10: Docs, landing, changelog

**Files:**
- Modify: `docs/phone.md` (the list section), `CHANGELOG.md` (Unreleased → Changed: "**Chains show in Pocket's list.**"), `www/index.html` only if it stays ≤ 480 words; otherwise the PR body has `Landing page: unchanged because …`.

- [ ] **Step 1:** Write the docs. Run `go test ./cmd/matchblox -run TestTheLandingIsShort` and `.github/scripts/landing-guard.sh "<title>" <body> origin/main`. Expected: PASS.
- [ ] **Step 2:** Scan the private names over the branch diff. Expected: grep exit 1.
- [ ] **Step 3: Commit** `docs: Pocket draws chains, cards and folds`

### Task 11: Final review and TestFlight

- [ ] One fresh reviewer, on the most capable model, reads the whole branch with this plan's Review Focus.
- [ ] Fix Critical and Important findings with RED→GREEN and a green suite.
- [ ] Upload TestFlight: Pocket and Mac from `build/list-chains`. Open the PR ready for review. The merge waits for the owner's yes on the build.
