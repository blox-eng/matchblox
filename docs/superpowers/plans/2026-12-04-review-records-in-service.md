Spec: docs/superpowers/specs/2026-12-04-review-records-in-service-design.md
Spec approved: 2026-12-04
Test command: go vet ./... && go test -race ./...
Plan approved: yes (owner approved spec + build, 2026-12-04)
Next: builder:build

# Review records belong to the service (#604, part 2)

The hook stops deciding and writing. It asks the service, which reads who
pushed from the kernel, judges the push, and keeps the pass and the push in
signed records of its own. Work branches never wait; a pushed work branch
gets one "ready for review" card. Only a change that lands on the default
branch waits, at the stop level.

## File map

- `internal/review/records.go` (create) — the service's signed records: passes and pushes, HMAC per record, the key, bounds, the v0.74 pass migration.
- `internal/review/records_test.go` (create) — its tests, forged records included.
- `internal/review/store.go` (change) — passes leave the store; `Empty` speaks of approvals and comments only.
- `internal/review/judge.go` (change) — `JudgeInput.Passes` replaces the store's passes; `Ready` judges a work branch against its base.
- `internal/review/gate.go` (change) — a default-branch change with nothing to read still meets its level.
- `internal/review/pushes.go`, `ancestry_*.go` (delete) — the hook no longer records anything.
- `internal/review/summary.go` (change) — state `ready`; `CardOf` puts it last; `NeedsOwner` leaves it out.
- `internal/review/remote.go` (create) — `AskRemote`, moved out of the hook so the hook and the service share it.
- `internal/proto/proto.go` (change) — `KindPush`, `PushAsk`, `PushReply`.
- `internal/service/push.go` (create) — the push act: owner from the peer pid, the judgment, the records.
- `internal/service/pushact_test.go` (create) — its tests (`push_test.go` already holds the phone push sender's).
- `internal/service/parent.go`, `parent_ios.go` (change) — `startOf(pid)`: a process's start, for pid reuse.
- `internal/service/reviews.go` (change) — the scan reads the signed records; ownership rules 1-4; ready cards; held cards of a branch not checked out; reads use the card's head.
- `internal/service/proposals.go` (change) — a proposal starts only from a checkout with a live owner.
- `internal/service/matchcontext.go` (change) — the match env loses `MATCHBLOX_REVIEWS`.
- `internal/service/service.go` (change) — `HandlePeer` answers `KindPush`; the records open at start, with the migration.
- `cmd/matchblox/prepush.go` (change) — the hook asks the service; with no service only a default-branch push waits.
- `cmd/matchblox/prepush_test.go` (change) — end to end through a real service on a test socket.
- `internal/app/review.go`, `reviewdiff.go`, `reviewpane.go` (change) — the desk reads the card's head; no card: the session's folder.
- `internal/app/siderow.go`, `sideunowned.go`, `sidelist.go` (change) — the ready line; no-session rows: full path, no key hint, no "· 0" count.
- `internal/proto/phone.go` (change) — ready cards go to the phone; ownerless ones never; sessions outside tmux by name.
- `docs/review.md`, `docs/phone.md`, `CHANGELOG.md` (change) — the new model and the upgrade note.

## Tasks

### Task 1: the service keeps signed records

- **Files:** `internal/review/records.go`, `internal/review/records_test.go`.
- **Test first:** `TestARecordWithAWrongMACIsIgnored` writes a pass and a push through `Records`, then edits the file by hand: a changed head, a record with no MAC, a record copied from another key. `Passes`/`Pushes` return only the first, untouched records, and `Bad()` counts the rest. `TestTheKeyIsMadeOnceAndPrivate`: the key file is 0600, and a second `OpenRecords` reads the same key. `TestPushesAreBounded`: 600 pushes from 600 folders keep the newest 500; 6 heads of one folder and branch keep 4.
- **Run:** `go test ./internal/review -run 'Record|Key|Bounded'` fails (no `OpenRecords`), then passes.
- **Do:** `OpenRecords(dir)` makes dir 0700 and `key` (32 random bytes, 0600) once. `Pass{URL, Ref, Head, At, MAC}` and `PushRecord{Owner, Dir, Branch, Head, Held, At, MAC}`, `Owner{Pane, Session, PID, Start}`. Each record's MAC is HMAC-SHA256 of its JSON with an empty MAC. `AddPass`, `Passes(url, ref)` (heads, oldest first, 100 per ref), `Passed`, `LastPass`, `HasPass(url, ref)`, `RecordPush`, `Pushes`, `ForgetPushes`. One mutex per `Records`; writes go through a temp file and a rename.
- **Done when:** the three tests pass.
- **Commit:** `feat(review): the service keeps passes and pushes in signed records`

### Task 2: a default-branch change with nothing to read meets its level

- **Files:** `internal/review/gate.go`, `internal/review/gate_test.go`.
- **Test first:** `TestNothingToReadOnTheDefaultBranchStillMeetsItsLevel`: `Decide` with no files, no commits and `ToDefault` waits with `default-branch` at careful and every, and goes at sensitive.
- **Run:** fails (the early return lets it go), then passes.
- **Do:** the early return applies only to a push that is not to the default branch; otherwise `Decide` goes on to its levels with no files.
- **Done when:** the test and `TestNothingToReadDoesNotWait` pass.
- **Commit:** `fix(review): a default-branch push with nothing to read still meets its level`

### Task 3: the service judges each push; only the default branch waits

- **Files:** `internal/proto/proto.go`, `internal/review/remote.go`, `judge.go`, `store.go`, `records.go`, `internal/service/push.go`, `pushact_test.go`, `service.go`, `reviews.go`, `matchcontext.go`, `cmd/matchblox/prepush.go`, `prepush_test.go`.
- **Test first:** in `prepush_test.go`, `hookWorld` serves a real `service.Service` on a socket under its own `XDG_RUNTIME_DIR`. `TestAWorkBranchPushNeverWaits` pushes a CI change to `feat` at `every`: it goes. `TestHoldStopsAMatchPush` pushes the CI change to `main` and waits with `push waits: review waits in NEEDS YOU · why: ci · head …`. `TestNoServiceOnlyTheDefaultBranchWaits`: with no socket, `feat` goes and `main` waits with `push waits: matchblox is not running · start it, then push again`. `TestAForgedPassIsNoPass` (service): a pass the agent writes into the store file or the records file leaves the remote head `pushed-unreviewed`. `TestOldPassesMoveOnce`: a v0.74 store with passes migrates into signed records once; a pass added to the store after that is ignored. The other hold tests move their gated pushes to `main`.
- **Run:** `go test ./cmd/matchblox -run Hold` and `go test ./internal/service -run 'Push|Pass'` fail, then pass.
- **Do:** `proto.KindPush` with `PushAsk{Dir, Remote, URL, Refs}` and `PushReply{Why}`. The hook sends it (60 s) and prints `Why`; on no answer it asks the remote itself and waits only for a line to the remote's default branch (unknown: waits, "fetch it" as today). `Service.pushAct(ctx, pid, ask)` takes the hold's code from the hook: a line to `refs/heads/<default>` is judged as before with `JudgeInput.Passes` from the records; every other line goes. Passes of the lines that went are signed into the records. `Store` loses `Passes`, `Pass`, `Passed`, `LastPass`; the scan (`startQuiet`, `trackingLog`, `reviewFor`) reads and writes the records. `MigratePasses(reviewsRoot, records)` runs once at the first scan, marked by `migrated` in the records folder. The match env loses `MATCHBLOX_REVIEWS`.
- **Done when:** the named tests and the moved hold tests pass.
- **Commit:** `feat(review): the service judges each push, and only the default branch waits`

### Task 4: the service records who pushed; ownership rules 1-4

- **Files:** `internal/review/records.go`, `pushes.go` (delete), `ancestry_*.go` (delete), `internal/service/push.go`, `parent.go`, `parent_ios.go`, `reviews.go`, `service.go`, `reviews_test.go`, `cmd/matchblox/prepush.go`, `prepush_test.go`.
- **Test first (service, end to end through `HandlePeer` with a pid):** `TestAForgedPushRecordMovesNoCard` (a push record written by hand, or with a wrong MAC, owns nothing); `TestTwoSessionsInOneCheckoutEachOwnTheirPush`; `TestWorktreesEachOwnTheirPush`; `TestASessionStartedInASubfolderOwnsTheCheckout`; `TestALiveSessionInACheckoutIsNeverNoSession` (its newest push elsewhere); `TestATieGoesToTheOneThatPushedThereLast`; `TestAReusedPidOwnsNothing` (same pane and pid, another start); `TestAClosedPaneLeavesTheStartedSession`; `TestATmuxRestartOwnsNothing`; `TestASandboxPidIsTheHostPid` (the peer pid the kernel gives walks to the pane); `TestASessionOutsideTmuxKeepsItsCardByName`; `TestADuplicateCardGoesToTheOwnedWorktree`.
- **Run:** `go test ./internal/service -run 'Forged|Owns|Owner|Tie|Reused|Closed|Restart|Sandbox|OutsideTmux|Worktree'` fails, then passes.
- **Do:** `pushAct` resolves the owner from the peer pid: `PeerPane(pid)` and the sampled pane's shell pid with `startOf`, else a session outside tmux whose pid is in the peer's ancestry, by name. It records each branch line (`Held` when it waits). The scan reads the signed pushes; a record is live only while its pane (or named session) has the same pid with the same start. `of` follows the spec's order: the pusher of the head; of the branch from this checkout; a live session started in this checkout or below it, or whose newest push is here, the latest pusher first; else no session. A head seen in several worktrees goes to the one whose owner is live first, then the one that pushed it. Records of gone checkouts, and those 14 days old with no live owner, are forgotten. The hook's `recordPush`, `Pusher`, `Ancestry`, `PidNamespace`, `reviewNS` and the `ServerStart`/socket matching go.
- **Done when:** the named tests and the existing ownership tests (rewritten to the records) pass.
- **Commit:** `feat(review): the service records who pushed, from the kernel's word`

### Task 5: a pushed work branch has one ready-for-review card

- **Files:** `internal/review/judge.go`, `judge_test.go`, `summary.go`, `internal/service/reviews.go`, `reviews_test.go`, `internal/app/siderow.go`, `sidestate.go`, `internal/proto/phone.go`, `internal/push/*` (tests only).
- **Test first:** `TestReadyCoversTheBranchAgainstItsBase` (review, real git): feat two commits on main reads 2 commits and its files; an approval of the head covers it; a later push that changes only those files stays covered; one that adds a file is not; a pass (quiet start, migration) covers as an approval does. Service: `TestAPushedWorkBranchShowsReady`; `TestAWorkBranchHeadNeverWaits` (local head, no card); `TestReadyIsNotNeedsYou` (desk group, phone card with state `ready`, no buzz).
- **Run:** fails, then passes.
- **Do:** `review.Ready(ctx, run, dir, in)` measures in.SHA from its merge base with the default branch, and is `Done` when an approved or passed ancestor covers it with no new file. The scan judges the remote heads of work branches with `Ready` (state `ready`) and the default branch with `Judge`; the local head is judged only on the default branch. `NeedsOwner` leaves `ready` out; `CardOf` returns it last. The desk row shows `ready for review · 2 commits · 3 files +40 −2`; `D` opens it; `y` approves it. The phone gets it with `state: "ready"`; no buzz.
- **Done when:** the tests pass.
- **Commit:** `feat(review): a pushed work branch has one ready-for-review card`

### Task 6: every read and act uses the card; a held branch not checked out has a card

- **Files:** `internal/service/reviews.go`, `reviews_test.go`, `internal/review/summary.go`, `internal/app/review.go`, `reviewdiff.go`, `reviewpane.go`, `review_test.go`.
- **Test first:** `TestAHeldPushOfABranchNotCheckedOutHasACard` (recorded held head of `main` from a checkout on `feat`); `TestTheCardIsReadAtItsHead` (service read and the desk's `loadReview` diff base..card head, not the checkout's HEAD); `TestADeskActOnASessionWithNoCard` (newest push elsewhere: the act in its start folder goes); `TestAPhoneErrorNamesNoFolder`.
- **Run:** fails, then passes.
- **Do:** the scan judges each held record of a branch the checkout is not on, at its head (`waits`). `reviewRead` and the acts take the head from the card (else the folder's HEAD); the act's freshness check compares with that head. `checkoutOf` is the card's folder, else the start folder, the same folder the desk sends. The desk passes `--head` when the card has one: `loadReview` diffs base..head with no working-tree files. A phone's errors say "the session", never a folder.
- **Done when:** the tests pass.
- **Commit:** `fix(review): reads and acts follow the card, also for a branch not checked out`

### Task 7: ownerless checkouts stay quiet; proposals need a live owner

- **Files:** `internal/service/reviews.go`, `proposals.go`, `reviews_test.go`, `proposals_test.go`, `internal/app/sideunowned.go`, `sidelist.go`, `sidereview_test.go`.
- **Test first:** `TestTheOwnersOwnPushInAnOwnerlessCheckoutShowsNothing`; `TestANoSessionRowHasTheFullPath` (desk row and status; the phone gets none); `TestANoSessionRowHasNoKeyHint`; `TestNoSessionRowsShowNoZeroCount`; `TestAProposalStartsOnlyWhereAnOwnerLives`.
- **Run:** fails, then passes.
- **Do:** an ownerless checkout keeps only the cards a record names (its dir, branch and head). `Folder` holds the full path. The row says `pushed without review · head 3f9a2c1` with no key, and the group header has no number when it holds only no-session rows. `proposalsOf` skips a checkout with no live owner.
- **Done when:** the tests pass.
- **Commit:** `fix(review): a checkout with no session shows only agents' pushes, by full path`

### Task 8: docs and changelog

- **Files:** `docs/review.md`, `docs/phone.md`, `CHANGELOG.md`.
- **Test first:** none: the docs. `TestDocsAndChangelog`-style guards that exist run in the suite.
- **Do:** review.md: work branches never wait; the ready card; only the default branch waits at a level; the service decides and records; no service. phone.md: the `ready` state. CHANGELOG [Unreleased]: one entry, headline of 7 words or fewer, with the upgrade note (old passes move once; work branches no longer wait). Replace the branch's earlier review entries that this rework supersedes.
- **Done when:** `go test ./...` passes and the deny-list grep is clean.
- **Commit:** `docs: work branches never wait, and the service keeps the review records`

### Task 9: review

- Run `builder:review` on the branch against `origin/main`, with this spec and `go vet ./... && go test -race ./...`.
- **Done when:** no Critical or Important finding is open.

## Lens findings

- Scope: the hook's judging code moves to the service rather than being rewritten (`hold.ref`, `askRemote`): reuse. `PeerPane`/`paneOfPID`/`parentOf` already walk a pid's ancestry to a pane: reused, so the service never trusts a pid line from the agent.
- Scope: 2 new parts (records, push act). The file count is high because old code is deleted (pushes, ancestry), which the spec asks.
- Architecture: one owner per fact. The service owns passes and pushes (records); the store keeps the owner's own acts (approvals, comments). No change to approvals, because the spec limits signing to passes and pushes; noted under Calls.
- Failure in production: the hook cannot reach the socket (sandbox). Task 3: work branch goes, default branch waits with the start-it line. Tested.
- Failure: the records file holds a forged or torn record. Task 1: ignored, counted, logged once (Task 3 wires the log). Tested.
- Failure: the key file is deleted. A new key is made; every record reads as bad and is ignored once; the default branch is measured from its remote again. No change, because it needs a deliberate delete.
- Failure: a pid is reused by another process after a pane closes. Task 4 (start time). Tested.
- Regression: the 30 hold tests keep the gate's behaviour on the default branch (Task 3 moves them). The scan's existing tests keep pushed-unreviewed and cannot-read on the default branch.
- Performance: the push act runs the same git as the hook did, once per push. The scan adds one `Ready` read per pushed work branch, cached by the same stamp as today.
- Design: every state of the card the person meets: ready (row line, phone), waits (default branch), pushed without review (default branch), cannot read, no session (full path, no key). Rated 8: the ready line names its counts; a 10 would show it without choosing the row, which the row's line does.
- Design: the no-service message says what to do: "start it, then push again".
- Architecture lens (a tool for an agent: the push act): it acts only on the caller's own pid; nothing in the request names a pane. A forged request can only obtain a pass the gate itself grants.

## Cold read

Read cold against the spec: each done-when line maps below; each round-4 item has a task. Not cold-read by a second reader: an unattended run.

## Calls

- The hook's request is a message kind (`KindPush`), like the hook's news ask, not an act of a console: it needs no hello and no pane field.
- A ready card covers any pushed work branch at every stop level but `off`; it is not in NEEDS YOU and does not buzz. A pass (quiet start, migrated) covers a head as an approval does, so the upgrade is quiet.
- Reads use the card's head commit, which is what `refs/heads/<branch>` held when it was pushed; never the checkout's HEAD.
- With no card, the desk and the service both act in the session's start folder.
- Approvals stay in the store, unsigned (spec scope).
- Tags never wait (they do not land on the default branch).

## Spec map

| Spec line | Task |
|---|---|
| A forged pass file gives no pass | Task 3: TestAForgedPassIsNoPass |
| A forged push record gives no card | Task 4: TestAForgedPushRecordMovesNoCard |
| Two sessions in one checkout | Task 4 |
| Worktrees | Task 4 |
| A subfolder start | Task 4 |
| A branch not checked out | Task 6 |
| A sandbox in its own pid namespace | Task 4: TestASandboxPidIsTheHostPid |
| A reused pid | Task 4 |
| A closed pane | Task 4 |
| A tmux restart | Task 4 |
| The service down | Task 3 |
| An upgrade from v0.74 | Task 3: TestOldPassesMoveOnce |
| Work branches never wait; ready card | Tasks 3, 5 |
| Levels gate only the default branch | Tasks 2, 3 |
| Desk act on a session with no card | Task 6 |
| Proposals from a live owner | Task 7 |
| Ties to an owned checkout | Task 4 |
| No dead D hint, no NEEDS YOU · 0 | Task 7 |
| Owner's own commits don't nag | Task 7 |
| Full path, desk only | Task 7 |
| Outside tmux by name | Task 4 |
| No folder in phone Err | Task 6 |
| Bounded pushes | Task 1 |
| Namespace vs the pane | Task 4 (the kernel's pid; the namespace field goes) |
| Empty-change early return | Task 2 |
| Review round 5 clean | Task 9 |

## Changes during build

- Task 2: the branch's own tests `TestGateNothingToReadWaitsOnlyForHistory` and `TestNothingToReadDoesNotWait` pinned the old early return; they now hold it off the default branch only.
- Task 3: the hook stops writing `pushes%.json` here, not in Task 4: its record needed `MATCHBLOX_REVIEWS`, which this task drops. Until Task 4 the scan gives cards by start folder only. The hook tests of that record (`TestHoldRecordsTheProcessLineAndTheCheckout`, `TestHoldSaysWhenItCannotNoteThePush`) go with it; Task 4 tests the service's record.
- Task 3: the service never fetches into a checkout and runs `ls-remote` outside it (a sandboxed agent's `.git/config` must not run commands as the service). The hook, as the agent, brings the remote's default branch into the clone before it asks. `JudgeInput.Fetch` goes.
- Task 3: hook tests that pinned gated work-branch pushes now push to `main`. Dropped: `TestHoldGatesTagPush`, `TestHoldNewRefIsMeasuredFromTheRemote`, `TestHoldOtherRefsWait` (tags, new work branches and other refs go: `TestAWorkBranchPushNeverWaits`), `TestHoldOkOverNothingIsNoRewriteOk` (needs a deleted default branch; the "over nothing" case of `TestHoldApprovedRewriteOverWhatItReplaces` keeps the rule), `TestHoldSeesAPushThatSkippedIt` (a `--no-verify` push to the default branch is what the remote has; the scan's card shows it: `TestScanSeesAPushToTheDefaultBranch`).
- Task 3: added `TestABadRecordIsLoggedOnce` for the once-only log of records that fail their check.
- Task 4: a session can own cards in several checkouts (rules 1-3 hold each); its cards go newest push first, then those of its start folder, so `CardOf` opens the one it pushed last. `TestOnePaneTwoCheckoutsOneCard` became `TestOnePaneTwoCheckoutsTwoCards`, and `TestAReviewFollowsThePush` now wants the main checkout's card on a session started there, not "no session" (the round-4 finding).
- Task 4: the spec's two-sessions test is the existing `TestASharedCheckoutsCardIsThePanesThatPushedItsHead`, worktrees `TestAReviewFollowsThePush`, a closed pane `TestADeadOrNoPaneLeavesTheReviewUnowned`, the tie `TestAnUnownedCardGoesToTheSessionThatPushedThere`, all on signed records now. Added `TestTheServiceRecordsAHeldPush` and the hook's end-to-end `TestTheServiceRecordsTheCheckoutOfAPush`. Dropped `TestAPushIsThePanesItsHookRanUnder` (no pid line or namespace is recorded any more) and `TestTheScanDoesNotWaitOnThePushesLock` (no file lock: only the service writes).
- Task 5: the scripted git's origin now names the match's branch as its default (recorded at launch, as a launch does), so the fixtures' local commits are a default-branch change that waits; its `merge-base --is-ancestor` answers like git. The real-git scan tests that pinned a gated work branch moved to `main` (`mainWorld`) or now expect the `ready` card.
- Task 5: found while moving them: the scan judged origin's default head even when it is what was recorded before the agent ran, which with Task 2's rule waited at `careful` for nothing. The scan now skips a trusted head. A head a fetch brought covers a ready card as it does a gate's measure (`TestOwnersPushOnTheMatchBranchIsNoCard`).
- Task 5: added `TestAnOkOfAPushedHeadSaysNoPush`: `y` on a branch already pushed tells the agent `review ok · 3f9a2c1`, not `push`.
- Task 6: reading the card's head makes the "check out <branch> there" refusal needless: `review.OffBranch` and its tests (`TestACardOfAnotherBranchSaysToCheckItOut`, `TestAReviewOfAnotherBranchSaysToCheckItOut`) go, which also takes the folder name out of the phone's errors. `TestTheReviewOpensWhereThePushWas` pinned the no-card fallback to the newest push's folder; it now opens a pushed card's folder, and a session with no card opens its start folder (`TestADeskActOnASessionWithNoCard`).
- Task 7: an ownerless checkout keeps a card only when a recorded push named its branch and head; `TestADeadOrNoPaneLeavesTheReviewUnowned` now records the heads its agents pushed. Added `TestASessionOutsideTmuxGetsItsCardOnThePhone`: the phone filtered cards by pane, which dropped a session outside tmux; it now drops only a card no session owns.
- Round 6 (C1): one place for the options of a git read in an agent's checkout, `internal/gitsafe` (the desk may not import `gitscan`); every service and desk git read uses it: signature checks and their programs off, beside the pager, monitor, hooks and external diff. `TestTheServicesGitRunsNoSignatureProgram`. The push act answers only a checkout a live session's repository lists as a worktree, or one a push was recorded from: `TestAPushFromAFolderOfNoMatchIsRefused`; `TestTheServiceRecordsTheCheckoutOfAPush` now wants a bare clone of no match refused, and the hook world records its checkout.
- Round 6 (C2): `--no-replace-objects`, `GIT_NO_REPLACE_OBJECTS=1` and `GIT_GRAFT_FILE=/dev/null` on the same reads (git 2.43 honours grafts under `--no-replace-objects`). `TestAReplaceRefHidesNothingFromTheService`, `TestGraftsHideNoCommitFromTheService`, `TestTheDeskShowsTheCommitNotItsReplacement`.
- Round 6 (I1): the level, the store and a card's repository come from the URL pushed to (`review.RepoKeyOf`), in the push act and per remote in the scan; a desk act writes to its card's repository. `TestTheLevelIsOfTheURLPushedTo`.
- Round 6 (I2): a push is recorded only of a commit the checkout has on a branch or tag; records are bounded per owner (`pushesPerOwner`), and past `maxPushes` the owner with the most gives way. `TestOneOwnerNeverEvictsAnother`, `TestAnAskOfACommitNoBranchHasRecordsNothing`; `TestPushesAreBounded` now pins the per-owner bound.
- Round 6 (I3): approvals carry the records' MAC over repository, branch and head (`Store.SealedBy`); remotes' defaults and start marks move into the signed records (`defaults.json`, `starts.json`), keyed by URL, repository and checkout; `MigratePasses` became `Migrate`, which also moves the old `remotes%.json` and `started%.json` and signs old approvals once. `review.RecordDefaults/Defaults/Started/MarkStarted` go. A review starts quiet only when neither the checkout nor the remote's repository started. `TestAForgedApprovalIsNone`, `TestForgedDefaultsAndStartsAreNotRead`, `TestOldStoresMoveOnce`, `TestAForgedApprovalFileGrantsNothing`.
- Round 6 (S1): `review.CardAt` picks the card an act names by head and branch. `TestAnActOnAReadyBranchActsOnThatBranch`.
- Round 6 (S2): `Ready` is done when the default branch has each of the branch's files as the branch has them; the push act keeps what each remote had (`remoteSeen`), and a branch it lacks has no ready card. `TestASquashMergedBranchIsNoCard`, `TestADeletedRemoteBranchIsNoCard`. The round-5 "not fixed" squash note is fixed.
- Round 6 (S3): `PushRecord.Over` keeps what the remote had; a held card shows only while it is its branch's newest push with a head, and the remote still has `Over`. Records age after 14 days, live owner or not (`TestAPushOfAClosedPaneAgesOut` became `TestAPushAgesOut`). `TestAHeldHeadTheAgentDropsClears`, `TestAHeldHeadTheRemoteMovesPastClears`.
- Round 6 (rulings): no local-head judgment (the scripted-git fixtures now hold a held push, or a landed change, per match; the real-git tests ask the service as the hook does, `scanWorld.held`): `TestAnUnpushedCommitOnMainIsNoCard`. An unreadable work branch is a `ready` line with a Note: `TestAnUnreadableReadyBranchIsAQuietLine`, `TestScanThatCannotReadSaysSo` and `TestScanUnreadableRemoteHeadLeavesTheLocalOne` updated. A remote with no known default reads every branch as a work branch: `TestAWorkBranchIsNeverJudgedAsTheDefault`. A rebase with no new file keeps the ok: `TestARebaseWithNoNewFileKeepsTheOk`. The no-service hook guards main/master and lets a work branch go: `TestNoServiceGuardsMainAndMaster`, `TestHoldRemoteUnreachableWaits` updated. A delete of the default branch waits: `TestDeletingTheDefaultBranchWaits`. The push act asks only the checkout's push URLs: `TestTheServiceAsksOnlyACheckoutsRemotes`; at most `pushAsksAtOnce` (4) at once: `TestPushAsksPastTheBoundFailClosedOnTheDefaultBranch`. Records that fail to open are tried again: `TestRecordsThatFailToOpenAreTriedAgain`.
- Round 7 (A1): `internal/gitread.Run` answers the callers' closed argv set in-process with go-git, in git's bytes; anything else is `gitread: unsupported`, never a run of git. It refuses a partial clone, a promisor remote, sha256, format version 2+ and any unknown extension, and honours `extensions.worktreeConfig`. Accepted differences: Myers hunks, not histogram (files, counts and applied text agree); no renames against the working tree or the index (a rename there is a delete and an add); its own rename score; 7-digit abbreviations; a submodule's status is its HEAD only; no system config or includes. Tests: `TestHostileSignatureProgram`, `TestHostileReplaceRef`, `TestHostileGraft`, `TestHostileSubmoduleDiff`, `TestHostilePartialClone`, `TestHostileFilter`, `TestHostileTextconv`, `TestHostileFsmonitor` (each proves the real git runs the plant first), `TestRefuse`, `TestUnsupported`, `TestSameBytesAsGit`, `TestSameAnswerAsGit`, `TestSamePatchAsGit`, `TestWritesNothing`. No caller switched yet (A2).
- Round 7 (A2 service): the scan, the review read, the push act, the workspace check, chain news, the match context and the new-worktree checks read through `gitread.Run` (`scanGit`, `workGit`, `readOnlyGit`); `scanGit` maps an answer over `review.MaxDiff` to `gitscan.ErrTooLarge`. The reader now refuses `rev-parse --show-toplevel` inside a git folder and takes a folder with a broken HEAD for no repository, as git does (`TestNoTopLevelInsideTheGitFolder`, `TestBrokenHeadIsNoRepository`). It takes no `^`/`~` suffix: two tests now name the parent by its sha. Plants shared by every caller's test live in `internal/gitread/gitreadtest`. Tests: `TestScanRunsNoSubmoduleDiffProgram`, `TestScanRefusesAPartialClone`, `TestReviewReadRunsNoProgramOfTheCheckout`, `TestMatchContextRunsNoFilter`, `TestChainNewsRunsNoDiffProgram`.
- Round 7 (A2 scan): `gitscan.Git` is gone; the live scan (worktree status), ships (`remote get-url`) and the remove guard (`VerifyRemovable`) read through `gitread.Run`. A scan of 18 worktrees (one repository, two in sessions) takes about 270 ms in-process; it runs every 5 minutes or on a rescan, so no cache. The pre-push hook keeps the git binary (`agentGit`, no safety flags): it runs as the agent in its own clone, and it asks the remote and fetches, which the reader does not. Test: `TestScanRunsNoProgramOfTheCheckout` (clean filter ran before; the file monitor was already off by flag).
- Round 7 (A2 recovery): `recovery.ReadCheckout` reads through `gitread.Run`. Its commands (rev-parse, symbolic-ref, config, rev-list of commits) run no program under the old flags either, and a partial clone does not fetch a missing commit for a walk, so `TestReadCheckoutRunsNoFileMonitor` pins behaviour rather than reproducing an attack. In-process reads would have lost what a killed git gave: `gitread.Run` now returns when its context ends even while a read of the file system blocks, as on a dead mount (`TestRunReturnsWhenTheContextEnds`, a FIFO for HEAD), so gitWait still bounds the sample.
- Round 7 (A2 desk): the desk reads a checkout of this machine through `gitread.Run` and a peer's through `matchblox gitread -C <dir> -- <args>` over ssh (hidden, like `prepush`; an error is `git <cmd> did not succeed`, never what was read). A peer whose matchblox predates it does not answer, so its review says git did not answer. The exit-1 handling of `diff --no-index` and the streaming cap are gone (the reader answers nil and a patch; the cap is a length check). The desk's review of a checkout needs renames against the working tree, so the reader now finds them there too (exact first, then 50% alike, at most 1000 files a side) and shows them in `--stat` and `--numstat` as git does (`{a => b}`): `TestRenameAgainstTheWorkingTree`, a differential test. docs/review.md says the review opens on this machine only, so no peer note was added. Tests: `TestReviewOfTheCheckoutRunsNoProgram` (filter ran before), `TestPeerReviewRunsMatchbloxGitread`, `TestGitreadRunsNoProgramOfTheCheckout`.
- Round 7 (A2 writes): the writes the owner asks for keep the git binary with the repository's hooks off: `worktree add` (lifecycle) and the scan's `worktree remove` argv get `-c core.hooksPath=/dev/null -c core.fsmonitor=false`; a clone gets `-c core.hooksPath=/dev/null` (a fresh clone has no hook of the agent's, only the owner's templates). Not closed: a smudge filter the repository config names still runs when `worktree add` checks out, and `worktree remove` runs a status in the worktree that can run its clean filter; no `-c` turns every filter off. Tests: `TestWorktreeAddRunsNoHook` (the post-checkout hook ran before), `TestRunTurnsAskpassOff` now also pins the clone's hook flag.
- Round 7 (A2 gitsafe): `internal/gitsafe` is gone. The service's `ls-remote` runs from its records folder with `-c protocol.ext.allow=never` and its own env (no repository is read, so the read flags said nothing there). The reader takes one global option now, `-c core.quotePath=false`, which the review still passes; any other is `unsupported`. The differential tests give the real git only `--no-pager --no-optional-locks -c core.quotePath=false`. The hostile tests of each caller pin the behaviour the flags pinned.
- Round 7 (A2 fast-forward): the advice's `git pull --ff-only`, a write the owner asks for in a checkout agents work in, runs with `-c core.hooksPath=/dev/null -c core.fsmonitor=false` too (`TestFastForwardRunsNoHook`: the post-merge hook ran before). Not closed: the checkout's own transport config (core.sshCommand, a remote's uploadpack) still applies to that fetch.
- Round 7 (ls-remote): the service's own `ls-remote` asks an agent-chosen URL, so it keeps defence in depth in `remoteGit`: `--no-replace-objects`, hooks and file monitor off, `GIT_NO_REPLACE_OBJECTS=1` with the GIT_* scrub, the ceiling and no prompt, and only https and ssh (`protocol.allow=never`): a local path or file:// URL, whose upload-pack reads a repository the agent made, `ext::` and any `<helper>::` URL are refused. Credential helpers are left on: they are the owner's auth for a private remote. Tests whose origin is a folder set the unexported `remoteFileOK` (scanWorld). Test: `TestRemoteGitAsksOnlyRealTransports` (before: the local path and file:// URL were asked, and a `planted::` helper on the PATH ran).
- Round 7 (owner writes): option (b). `gitread.Programs(ctx, dir, fetch)` reads the repository's own config (and its worktree's) and refuses one that names a filter, an include, a URL rewrite, a credential helper, gpg, a merge or diff program, core.sshCommand/gitProxy/askPass/editor/pager, a protocol setting, a remote's upload-pack/receive-pack/vcs/promisor or a submodule update; a write that fetches also needs each remote URL to be https, ssh or host:path. The fast-forward carries a `Guard{Checkout}` (fetch) and runs with only https and ssh allowed; a worktree removal's guard and `worktreeStep` check it without the URL rule (neither fetches). Each refusal says to do it by hand. Left: the clone (the owner's URL, no agent config yet), recovery and the match context (reads only, now in-process). Tests: `TestFastForwardRunsNoProgramOfTheCheckout` (smudge filter, upload-pack, ext remote all ran before), `TestFastForwardOfAPlainCheckout` (also pins the post-merge hook; its origin reaches the folder through the owner's insteadOf), `TestWorktreeAddRefusesAProgramOfTheConfig` (the smudge filter ran before), `TestWorktreeRemovalRefusesAProgramOfTheConfig`, `TestProgramsOfTheConfig`.
- Round 7 (owner writes, allowlist): the gate of an owner's write is an allowlist, not a denylist (a denylist missed `core.alternateRefsCommand` and a `core.worktree` elsewhere: both ran before, `TestFastForwardRunsNoProgramOfTheCheckout`). `gitread.Programs` takes only core.bare/repositoryformatversion/filemode/ignorecase/logallrefupdates/precomposeunicode/symlinks, remote.*.url/pushurl/fetch, branch.*.remote/merge, user.name/email and extensions.worktreeconfig, and a git folder inside its common folder; anything else is refused with the setting's name. The reader itself now refuses alternates and a `core.worktree` that is not the folder holding `.git` (a submodule's own is), so it never reads another folder (`TestReaderStaysInTheRepository`). Left for a later task: the fast-forward still runs `git pull` in the checkout once the gate passes; the coordinator's design (fetch into a service-owned bare repo, then fast-forward with go-git, so no git reads the agent's config) is not built. Worktree add and removal keep the gated git: go-git cannot add or remove a linked worktree.
- Round 7 (crash): the push act takes only lines of four fields with whole shas (`wellFormed`); any other line makes the push wait with a sentence that quotes none of it, and no sha in `push.go` is cut unchecked. `HandlePeer` recovers a panic: that connection closes, and the log gets one line naming no part of the request. `TestAMalformedLineWaitsAndCrashesNothing`, `TestAPanickingRequestLeavesTheServiceAnswering`.
- Round 7 (migrate): `Records.Migrate` writes its mark before it reads an old store, so a move that fails partway never runs again; an entry the records cannot take is skipped and named in the error the service logs. `TestAFailedMoveNeverRunsAgain`, `TestABadOldEntryLeavesTheGoodOnesMoved`.
- Round 7 (slots): the push act's slots are per owner, as `pushOwner` names it from the peer pid (the unnamed owner is one): at most `pushAsksPerOwner` = 2 of `pushAsksAtOnce` = 4. Its ask of the remote has its own `remoteAskTimeout` of 10 s inside the 50 s judgment. `TestOneOwnerHoldingItsAsksBlocksNoOther`, `TestARemoteThatNeverAnswersTimesOut`.
- Round 7 (socket): the hook says matchblox is not running only when the socket or its folder is missing (`fs.ErrNotExist`); any other failure to ask (refused, permission denied, a folder that fails its check) says it cannot reach matchblox, a sandbox may block its socket. Only default-branch lines wait either way. `TestHoldTellsNotRunningFromUnreachable`, `TestNoServiceOnlyTheDefaultBranchWaits`.
- Round 7 (B1 remote): the scan reads each remote as the service's own `ls-remote` answered it (`remoteView`), asked at most once per 30 s per URL; the push act's ask refreshes that answer, with the work branches its lines push. A remote that does not answer is read from its last answer; one that never answered is judged by nothing but the held pushes, measured from its recorded default. The clone's remote-tracking refs and reflogs decide nothing: `trackingLog` and the fetch rule (`JudgeInput.Seen`) are gone. A default-branch head is measured from the hold's passes and oks, else from what the remote had when the service first knew it (the launch record, else the scan's first answer, recorded then). A pass is held once an answer of the service showed it (`remoteHeads.held`, in memory). Work branches are still found by the clone's local branches and commits (`madeHere`) and by the push records: that only ever adds a quiet line. `AskRemote` takes any hex object name (the scripted tests answer short names). Tests: `TestTrackingRefsTheAgentWritesMoveNoCard`, `TestAForgedMergeKeepsTheReadyLine`, `TestABranchTheRemoteDeletedClears`, `TestTheRemoteIsAskedOnceIn30Seconds`. Changed to the new rule: `TestFetchedMainIsNoCard` → `TestOthersPushToMainIsACard` and `TestBehindMainIsNoCard` → `TestTheClonesMainMovesNoCard` (the remote does not say who pushed: a ci change on main no pass or ok covers is a card); `TestFetchThenPushShowsOnlyTheMatchsChange` → `TestFetchThenPushMeasuresFromTheLastPass` (a fetch moves no base); `TestOwnersPushOnTheMatchBranchIsNoCard` → `TestOwnersPushOnTheMatchBranchNeedsNoOne` (a ready line, no NEEDS YOU); `TestScanReadsAgainWhenTheDefaultMoves` (main's new head is pushed without review); `TestScanThatCannotReadSaysSo` (the remote's default head is missing from the clone, not its tracking ref); `TestAWorkBranchIsNeverJudgedAsTheDefault` (the remote's HEAD names trunk, record or not). The scripted git answers `ls-remote` from its checkout, and its service asks each time (`remoteEvery`), as each scripted checkout has a remote of its own under one URL.
- Round 7 (B4 base): each card carries the base its judgment measured from (`Summary.Base`, from `Review.Base`), the URL it asked and what that remote had (`URL`, `Over`, kept off the wire); the phone's card carries the base too (`PhoneReview.Base`). A held push's signed record keeps the URL it went to and that base (`PushRecord.URL`, `.Base`). The desk (`reviewSpec.from`, `--from`) and the phone's read show exactly base..head of a card, and say "fetch first" when the clone lacks the base; the paste of comments names that base. An ok binds the base (`Target.Base`, `ReviewFor.Base`): a card's ok takes the card's URL, what the remote had and its base; an ok with no card binds the base its read showed. `Judge` and `Ready` count an ok of the head itself only over its base (an ok from v0.75 or before has none and counts as before); the head's own ok is no longer a mark of its own base. The hold passes the same held heads the scan does, so both measure from one base. Tests: `TestAnOkBindsTheBaseItWasGivenOver` (review), `TestTheBaseIsTheRemotesNotTheClones`, `TestAHeldPushKeepsItsURLAndBase` (service), `TestTheDeskReadsFromTheCardsBase` (app), `TestPhoneReviewsNameNoPath` (proto, now with the base). Changed: `TestScanMarksAWaitingReview` lists the card's new fields.
- Round 7 (B5 fetch first): the service never fetches into an agent's clone. A card whose head the clone lacks keeps its state and says "fetch first: this clone lacks <sha>" (a pushed-unreviewed head others pushed, say); a work branch's line says so too, and so do a missing remote default (`ErrUnseen`) and a missing remote head of a rewrite. `TestACommitTheCloneLacksSaysFetchFirst` (the clone still lacks the commit after the scan).
- Round 7 (B7 held cards): a held push's card is read against the URL its record names (a record of v0.75 or before, with none, against the checkout's own remote), newest per branch and URL, so a held push to another remote has its card; an ok on it binds that URL. A held delete of the default branch is recorded (`Head` all zeros, `Over` what the remote had) and has a card, "deletes main", while the remote still has `Over`; the owner's ok of it (`Store.ApprovedFor`, the zero head for that URL, ref and remote head) lets the same delete go, and the agent hears "review ok · delete main". With no records the hold reads no ok of a delete. `TestEveryHeldPushHasACard` (to another remote; a rewrite of a main the clone's tracking ref missed, which reads right since B1; a delete of main).
- Round 7 (B8 dismiss): a held card clears when a newer push of its branch to the same remote is recorded or that remote moves off `Over` (since B1, from the remote's own answer). The owner dismisses a held card with `d` in the review pane, shown and taken only on a held card (`reviewSpec.held`, `--held`; `d` is the desk's dismiss word, so the review layer shadows main's `d`). The act, `review-dismiss:`, takes the review acts' gate: the owner at a console or a paired phone; a match's own act, and the hook socket's push path, never reach it. It writes a signed `Dismissal` (url, ref, head, what the remote had) into the service's records, so the card stays gone after a restart; it lets nothing go, and the push still waits. `TestTheOwnerDismissesAHeldCard` (service), `TestDDismissesOnlyAHeldCard` (app); `TestKeymapsHaveNoCollisions` takes the shadow.
- Round 7 (B9 one line): a branch the match pushed at one head to several remotes is one ready line, origin's first (`readied`, by branch and head). `TestABranchOnTwoRemotesIsOneLine`.
- Round 7 (B10 fork ok): a card's ok binds the card's URL (since B4). An ok with no card on a branch whose config names no push remote is for the URL its newest recorded push went to (`pushedTo`), and its review store is that URL's repository, as the scan reads it, so the ok clears the line. `TestAnOkOfAForkBranchClearsIt`.
- Round 7 (B11 push urls): `pushURLs` keeps every push URL of a remote (`remote.<x>.pushurl` set more than once), and the push act takes any of them as the checkout's (`remoteOfURL`); the scan asks and reads each push URL on its own (views by URL), and a remote's recorded default holds for each of its URLs. `TestEachPushURLOfARemoteIsItsOwn` (the push to the first of two push URLs waited before).
- Round 7 (B8 peer): `d` on a peer's held card sends nothing: the review pane reaches only this machine's service, where the same pane id names another session; the note says so. `TestDOnAPeersCardStaysHere`.

## Review round 5 fixes

- Critical, `TestRemoteGitReadsNoPlantedRepo`: the service's `ls-remote` ran in the temp folder and read a planted repository's config; it runs in its records folder under `GIT_CEILING_DIRECTORIES`.
- Important, `TestAWorkBranchGoesWhenTheServiceCannotAskTheRemote`, `TestTheFirstPushToAnEmptyRemoteGoes`: a failed ask, a remote with no HEAD, a broken config or records that do not open hold only a line to a guarded branch.
- Coordinator's security finding, `TestACloneCannotNameAnotherDefault`: the guarded branches are the remote's default, else the service's record, else main and master; the clone's remote-tracking refs only add one.
- Minor, `TestALaterAskOfTheSameHeadMovesNoCard`: a head's card goes to the first live session that pushed it.
- Not fixed (Minor, noted): a squash-merged branch whose tracking ref was not pruned keeps its ready card until the owner approves it or the ref is pruned.

## Owner ruling for the desk (2026-12-04, relayed by the coordinator)

A work-branch card is "ready for review": not in NEEDS YOU, not counted. A session with several shows one quiet line, `N branches ready for review`; `D` lists its branches. NEEDS YOU keeps a change that reached the default branch without review and a held default-branch push. The phone gets only the NEEDS YOU kinds (ready cards no longer go to it; the wire keeps its fields). Tests: `TestThreeReadyBranchesAreOneQuietLine`, `TestAnUnreviewedDefaultBranchIsOneNeedsYouRow`, `TestDListsTheBranchesReadyForReview`, `TestThePhoneGetsNoReadyCard` (replaces `TestPhoneGetsAReadyCard`).
- Round 7 (caller): the push act speaks for a checkout only to a caller whose working folder, as the kernel names it from the peer pid (`cwdOf`: gopsutil, which reads `/proc` on Linux and `proc_pidinfo` with `PROC_PIDVNODEPATHINFO` on macOS), is the ask's folder or within it, after `EvalSymlinks` on both. Any other caller gets `plainPush`: its default-branch lines wait with a sentence that names no session, its other lines go, and nothing is recorded. `plainPush` also replaces `busyPush`. Tests: `TestAnAskFromAnotherFolderClaimsNothing` (a real process in another folder), `TestCallerInTheCheckout`. macOS is unproven here.
- Round 7 (work-branch): `matchCheckout`'s refusal now answers with `plainPush`: only a default-branch line waits; a work branch from a folder no session lists goes. Decision: such a push is not recorded (the brief said "recorded with no owner"): recording runs git in that folder (`onBranch`, `rev-parse`), which the refusal exists to avoid, and a recorded folder would pass `matchCheckout` from then on. Tests: `TestAWorkBranchFromAnUnlistedFolderGoes` (a clone elsewhere, a repository nested in the match's, a clone beside a start folder that is no repository), `TestAPushFromAFolderOfNoMatchIsRefused`, `TestTheServiceRecordsTheCheckoutOfAPush` (a bare clone: to main waits, a work branch goes).
- Round 7 (D-list): `D` on a session whose card waits (or cannot be read, or was pushed without review) while other branches are ready lists that card first, labelled with its state, then the ready branches; `docs/review.md` says so. Test: `TestDListsTheReadyBranchesUnderAWaitingCard`.
- Round 7 (act-branch): every desk review act carries the card's branch (`reviewSendID` sets `Branch` from the review's card, also before the read answers), and the service's `CardAt(head, branch)` acts on that card; the service needed no change. Tests: `TestReviewActsNameTheCardsBranch` (app: two branches ready at one head, the read and the ok name the chosen one), `TestAnOkLandsOnTheBranchItNames` (service). Pocket's acts are not changed here.
- Round 7 (upgrade): chose "the hook re-asks cleanly". v0.75 and before kept no record of a held push (the card came from the checkout's own head), so there is nothing to move; after the upgrade the agent's next push asks the service, which holds it and records it, and the card is back. A held push this version recorded keeps its card across a restart: the signed records and their key stay in the records folder, and every field added to a push record is `omitempty`, so an older record verifies. No code change. Test: `TestAHeldCardOutlivesARestart` (a new service on the same records folder keeps the card; with the push's record gone, as from v0.75, no card until the hook asks again, which holds it). It passed when written.
