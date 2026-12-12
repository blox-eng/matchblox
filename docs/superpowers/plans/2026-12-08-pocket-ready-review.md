Spec: GitHub issue #618 (feat(pocket): open and approve branches ready for review)
Spec approved: 2026-12-08 (owner rulings in the issue dated 2026-12-05; owner: "lets build it here")
Test command: swift test --package-path ios/MatchbloxKit (CI job `ios`; no Swift toolchain on this host) + UI tests (CI job `UI test on a simulator`)
Plan approved: 2026-12-08 by owner ("lgtm"; order: #658 first, then #618 on a draft PR)
Next: builder:build

# Pocket: open and approve a branch ready for review

The owner sees each branch an agent pushed and wants reviewed, as one quiet row under the
session that pushed it. A tap opens the branch's change; approve sends `review ok` to the agent.

## What the code does today

- The desk already sends `state: "ready"` cards to the phone (#619, in v0.79.2), with `branch`,
  `head`, `base`, `commits`, `files`, `added`, `removed`, `drops`.
- `ReviewSnapshot.waiting` keeps only `waits` and `pushed-unreviewed`. Every consumer (home's
  NEEDS YOU rows, the session banner) reads `waiting`, so a ready card is dropped. This is why
  Pocket has no way into a review today.
- `ReviewEntry` already reads a card by `branch` + `head`, draws `base..head` (`card.range`), and
  the finish screen already sends `review-ok:` with the `ReviewFor` the comments read gave.
- The finish words assume a held push: "ok to push", Face ID reason "Push <name>.", footer
  "The agent pushes on the review ok line." All wrong for a branch already on the remote.
- `RowText.review` (app target, untested) says "Waits for your review" for any card.
- The tray's `EDIT MINE` stamp shows on every layout except in the demo
  (`BeltView.isDemo → trayModel.mineEditable`), also on the Review layout, where Mine is dead.

## Depends on

- #658 (the desk sends other sessions' branches, and unreadable branches as "ready"). Until it
  merges, this list would show those wrong rows. Merge #658 first; #618 merges after it.

## File map

- `ios/MatchbloxKit/Sources/MatchbloxKit/ReviewWire.swift` (change) — `ReviewSnapshot.ready`; `ReviewCard.line`, the row's words (moved from the app's `RowText.review`).
- `ios/MatchbloxKit/Sources/MatchbloxKit/DeskList.swift` (change) — `DeskList.under`: ready rows placed right after their own session's row, in any group.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ReviewFinish.swift` (change) — the finish words and Face ID reason for a ready card.
- `ios/MatchbloxKit/Sources/MatchbloxKit/MatchTray.swift` (change) — `MatchTray.editsMine(demo:layout:)`.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/{ReviewWireTests,DeskListTests,ReviewFinishTests,ReviewHostileTests}.swift` (change) — the tests.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/MatchTrayTests.swift` (change or create) — the EDIT MINE test.
- `ios/Matchblox/NeedsYouModel.swift` (change) — home's groups carry ready rows.
- `ios/Matchblox/NeedsYouView.swift` (change) — a quiet look for a ready row; `RowText.review` goes (Kit owns the words).
- `ios/Matchblox/ReviewScreens.swift` (change) — the finish footer reads `ReviewFinish.okNote`.
- `ios/Matchblox/BeltView.swift` (change) — the tray asks `MatchTray.editsMine` on each layout change.
- `ios/Matchblox/DemoPhoneStream.swift` (change) — `-demoReady`: two ready cards on desk, one a rewrite.
- `ios/MatchbloxUITests/NeedsYouTests.swift` (change) — the UI test of the quiet row.
- `CHANGELOG.md`, `docs/phone.md` (change) — what the owner can now do.

## Tasks

### Task 1: the phone keeps ready cards

**Files:** `ReviewWire.swift`, `ReviewWireTests.swift`
**Test first:** `testReadyKeepsReadyCardsInDeskOrder`: a snapshot of `waits` (docs), `ready` (docs, branch a), `ready` (api, branch b), `ready` (docs, branch c) → `ready` is [a, b, c], one per branch, in order. `testWaitingLeavesReadyOut`: the same snapshot's `waiting` is [docs waits] only, so buzz, badge and NEEDS YOU stay as they are.
**Run:** `swift test --package-path ios/MatchbloxKit --filter ReviewWireTests` — before: does not compile (`ready` missing); after: passes.
**Do:** add `public var ready: [ReviewCard]`: the cards with `state == "ready"`, unique by `id` + `branch`, in snapshot order. `waiting` is unchanged.
**Done when:** both tests pass.
**Commit:** `feat(ios): the phone keeps the branches ready for review`

### Task 2: a ready card's row says what it is

**Files:** `ReviewWire.swift`, `ReviewWireTests.swift`, `NeedsYouView.swift`
**Test first:** `testCardLine`: waits, 2 files +14 −3 → `Waits for your review · 2 files · +14 −3`; pushed-unreviewed → `Pushed with no review · …` (today's words, kept); ready, 3 commits, 2 files → `Ready for review · 3 commits · 2 files · +14 −3`; ready with drops 2 → `Rewrites history · drops 2 commits · 2 files · +14 −3`; drops 1 → `drops 1 commit`.
**Run:** `--filter ReviewWireTests/testCardLine` — before: does not compile; after: passes.
**Do:** move `RowText.review` to `ReviewCard.line` in Kit, add the ready and rewrite cases; the view calls `card.line`.
**Done when:** `testCardLine` passes; `RowText.review` is gone.
**Commit:** `feat(ios): a ready branch's row says it is ready, and what a rewrite drops`

### Task 3: ready rows sit under their own session

**Files:** `DeskList.swift`, `DeskListTests.swift`
**Test first:** `testReadyGoesRightAfterItsSession`: rows [api (own), docs (own), web (not own, same id as a card)], ready [docs-a, docs-b, web-c, gone-d] → [api, docs, docs-a, docs-b, web]. A card on a row that is not own, or on no row, shows nowhere, as on the desk (`readyOf` matches the session's own pane). `testNoReadyLeavesRowsAsTheyAre`.
**Run:** `--filter DeskListTests` — before: does not compile; after: passes.
**Do:** `DeskList.under(_ rows:, ready:, session:) -> [Entry<Review>]`, same shape as `needsYou`, without the "top" leftovers.
**Done when:** both tests pass, and today's `needsYou` tests still pass.
**Commit:** `feat(ios): a branch ready for review sits under the session that pushed it`

### Task 4: home shows the quiet rows

**Files:** `NeedsYouModel.swift`, `NeedsYouView.swift`, `DemoPhoneStream.swift`, `NeedsYouTests.swift` (UI)
**Test first (UI):** `testAReadyBranchIsAQuietRowUnderItsSession`, launch `-demoReady` (docs: ready `docs-quick-start`; api-fix: ready rewrite, drops 2): `ready-docs-docs-quick-start` sits right after `row-desk-docs`; its label reads `docs, Ready for review · …`; the NEEDS YOU header label equals the one of a plain launch (no count added); no REVIEW group; a tap opens the review cover (`review-files` or the read's loading line exists).
**Run:** CI `UI test on a simulator` — before: the row does not exist; after: passes. `testAReviewIsARowOfNeedsYou` still passes.
**Do:** `Link.reviews.ready` maps to `Review`s on the chip's machines (as `reviews`). In `buildSections`, every group's rows go through `DeskList.under` with that link's ready reviews, after NEEDS YOU's own `needsYou` placing. `Section.count` already skips a review right after its own session. The row: the `±` mark in `Theme.faint`, the name in `Theme.muted`, identifier `ready-<name>-<branch>`, hint "Opens the review". No buzz, no island change: both read `waiting`.
**Done when:** the UI test passes in CI and the old review UI test still passes.
**Commit:** `feat(ios): home lists each branch ready for review, quietly`

### Task 5: approve, not push

Surface: authentication (the approve act behind Face ID)
**Files:** `ReviewFinish.swift`, `ReviewFinishTests.swift`, `ReviewHostileTests.swift`, `ReviewScreens.swift`
**Test first (hostile first):** `testReadyOkSendsTheReadsPushForUnchanged`: a ready card, a comments read whose `pushFor` has `over == head`; a stub host that records acts → the `review-ok:` act's `ReviewFor` equals the read's byte for byte, and the stub check ran before any act. `testReadyOkWithNoPushForIsRefused`: the read gave no `pushFor` → `.refused("docs changed · review it again")`, no act sent, no Face ID asked. Then `testReadyWords`: `okLabel` = `approve`; with 2 comments `discard 2 comments and approve`; the check's reason = `Approve docs-quick-start.`; `okNote` = `Face ID comes next. docs gets the review ok line.`; `canDismiss` false. A `waits` card keeps today's words.
**Run:** `--filter 'ReviewFinishTests|ReviewHostileTests'` — before: the word tests fail (`ok to push`); the hostile tests pass today or fail only where the ready path differs; after: all pass.
**Do:** `okLabel`, the check reason and a new `okNote` branch on `card.state == "ready"`. The finish view shows `okNote` in place of its fixed footer. The act itself does not change.
**Done when:** the three tests pass; existing finish tests pass.
**Commit:** `feat(ios): approving a ready branch says approve, not push`

### Task 6: no EDIT MINE in review

**Files:** `MatchTray.swift` (Kit), `MatchTrayTests.swift`, `BeltView.swift`
**Test first:** `testEditsMineOutsideReviewOnly`: `editsMine(demo: false, layout: .review)` false; `.mine` true; `demo: true` false on every layout.
**Run:** `--filter MatchTrayTests` — before: does not compile; after: passes.
**Do:** add the function; `BeltView` sets `trayModel.mineEditable` from it in `isDemo`'s and `layout`'s `didSet`.
**Done when:** the test passes.
**Commit:** `fix(ios): the review belt hides the EDIT MINE stamp`

### Task 7: say it

**Files:** `CHANGELOG.md` (Unreleased, headline ≤ 7 words), `docs/phone.md`, `www/` or the PR's `Landing page: unchanged because …` line
**Check:** grep that `docs/phone.md` names the ready row; run `.github/scripts/landing-guard.sh "<title>" <body-file> origin/main`; the landing test `TestTheLandingIsShort` passes.
**Commit:** `docs: Pocket lists the branches ready for review`

### Task 8: review the whole change

Load `builder:review` with this plan, issue #618 and the test command. The hostile tests of Task 5 and the existing `ReviewHostileTests` pass in CI. Grep the diff against the deny-list.
**Done when:** no open Critical or Important finding, and no open check on the authentication surface.

## Lens findings

- Engineering: no Swift toolchain here; every red/green is a CI run. Change: each task is pushed as its own commit to a draft PR, and the plan's "before" result is the CI log of the test commit alone. Push to a draft PR needs the owner's yes.
- Engineering: `waiting` keeps its meaning, so the island, buzz and NEEDS YOU count cannot change by accident. No change beyond Task 1's second test.
- Engineering: a ready card on another machine's session: the desk refuses a review sent from another machine (`internal/app/review.go`), but Pocket sends through the card's own host link. No change, because #619's e2e test covers a phone open and ok per host.
- Design: quiet = muted row, no accent, no count, no buzz (ruling 2026-12-05). The row still names the next act: tap opens.
- Design: a session with many ready branches gets one row each. The desk folds them into "N branches ready for review". No change for now, because the issue asks one row per branch; noted under Calls.
- Architecture: one owner per fact: the desk decides which branches are ready (#658 fixes it there); the phone only places and draws. No new wire field.

## Changes during build

- 2026-12-09: the branch starts from `build/engagement-order` (#656, PR #676), which also edits `NeedsYouModel.swift` and `NeedsYouView.swift`; agreed with its builder.
- 2026-12-09: no Swift toolchain on this host, and MatchbloxKit imports CryptoKit, so it cannot build in a Linux container. The red runs are one CI run: a first commit holds every task's tests, then each task's code is its own commit.
- 2026-12-09: Task 3: `DeskList.under` takes NEEDS YOU's entries, not bare rows, and `Entry` gains `case ready`: a ready branch then follows its session's held push, and the model tells a ready row from a held one.
- 2026-12-09: Task 2: `RowText` lives in `RowText.swift`, not `NeedsYouView.swift`.
- 2026-12-09: Task 5: the approve's done line says `<branch> approved · <name> gets the review ok line`, not "ok to push sent"; the stubs record each check's reason.
- 2026-12-09: Task 4: `ReviewNote` gets the identifier `review-note`, so the UI test sees the review open in the demo.

## Cold read

Not cold-read: the plan follows an issue the owner wrote and ruled on; the review in Task 8 reads the diff fresh.

## Calls

- Ready cards whose session is not on the list show nowhere, as on the desk.
- The session screen's banner stays for held pushes only; a ready branch is reached from home.
- One row per ready branch, not the desk's folded "N branches" line.

## Spec check

| Spec line | Task |
|---|---|
| A ready branch shows as one quiet row on Pocket | Task 1, Task 3, Task 4 |
| … and opens its base..head diff | Task 4 (tap opens the cover; `card.range` already drawn) |
| `y` approves it, and the row clears | Task 5 (approve act); the row clears when the desk's next snapshot drops the approved card |
| A rewrite card shows the drops line | Task 2 |
| EDIT MINE does not show in review | Task 6 |
| Ruling: no buzz, not in NEEDS YOU, no badge | Task 1 (`waiting` unchanged), Task 4 (count unchanged, UI test) |
| Ruling: review belt keeps its 4 keys | no change to `ReviewBelt.keys`; Task 6 touches only the tray |
