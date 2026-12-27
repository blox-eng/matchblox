# Plan: the sidebar and the review from the session (part 2 of the session pane)

Spec: docs/superpowers/specs/2026-12-24-app-session-pane-design.md
Spec approved: 2026-12-24
Test command: go test ./... (Go, in the isolated test env); the Swift tests run only in CI: the `ios` workflow (`swift test`, app and Mac builds) and the `ios-demo` workflow (`make -C ios uitest`)
Plan approved: 2026-12-27 by owner
Next: builder:build

Issue: #757. Part 1 (the hand off) is merged: #761 (host), #764 (app).

**Goal:** in a session's chat on the iPhone, the builder opens the sidebar,
sees the session's agent, its change and its pull request in three
sections, and the one gold button is the next act: `Review 3 files`, then
`Send 2 comments to hearth-api`. The review opens for any session with a
change. A comment can cover a range of lines. After the send, the chat
shows the review as one card of the builder's.

**Architecture:** the app's acts grow, as in part 1 (approach 1 of the
spec).

- `chat-destinations` (full) gains `change`: branch, base, head, files,
  added, removed and the comments kept. The host reads it with git, as the
  review read does.
- The review read already works with no card (`reviews.go:1336`): the app
  opens it with `head: ""`. No new review act.
- A comment gains `end`, the last line of a range. The host checks it.
- A sent review becomes a `review` entry in the chat, as a message from
  another agent became a `message` entry (`SentLines.Entries`). The app
  asks for it with `reviews: true`, so an app of today keeps its `user`
  row.

**One pull request.** The host fields are additive (`omitempty`) and the
app reads them as optional, so the order inside the PR does not matter.

## Global constraints

- An action names the session: `Send 2 comments to hearth-api`, never "the
  agent".
- One gold button in a view. Signs: `╿` asks, `✦` works, `✗` failed, `!`
  warns. Limits read `5h 25% · week 84%`. Copy in ASD-STE100.
- Public repository: demo names only (`hearth-api`, `work`,
  `alice@work.example`). Grep each staged diff against the deny-list.
- macOS runs `internal/service` near its time limit (#745): a new test
  waits on a clock or a channel it owns, never a sleep of seconds.
- The Mac shares `ChatTranscriptView` (`MacWindow.swift:191`). The Mac gets
  the three sections, but the review on the Mac is part 6 (#639): the Mac
  passes no review opener, so its Change section shows no gold button.
- Keep from part 1: `ChatTranscriptView` and `ChatDemoView` read the sheet
  state at the top of `body` (`let _ = sheetShown; let _ = sheet == nil`).
  Without it a sheet does not open while the agent rests.
- A changelog headline is at most 6 words, or the release docs PR fails
  the landing limit.

## File map

- `internal/proto/chat.go` (change): `ChatChange` and `ChatDestinations.Change`; `ChatOpen.Reviews`, `ChatResume.Reviews`.
- `internal/service/chatread.go` (change): `ChatDestinationsAct` fills `Change` in a full answer.
- `internal/service/chatchange.go` (create): `changeOf(ctx, x)` reads branch, base, head and `git diff --numstat` of a session, and the kept comments.
- `internal/service/chatchange_test.go` (create): its tests.
- `internal/review/store.go` (change): `Comment.End`; `sameLine` compares the range; `Entry.Paste`, the SHA-256 of the pasted text.
- `internal/review/store_test.go` (change): range and paste tests.
- `internal/service/reviews.go` (change): the comment act checks `end`; `reviewText` writes `file:12-15`; `reviewSend` records the paste hash.
- `internal/service/reviewpocket_test.go` (change): range send and hostile range tests.
- `internal/service/chatreview.go` (create): `reviewEntries` turns the pasted review in the transcript into a `review` entry.
- `internal/service/chatreview_test.go` (create): its tests.
- `internal/service/chatstream.go` (change): keeps `reviews: req.Reviews`, and runs `reviewEntries` after `sentEntries`.
- `internal/chat/entry.go` (or where `KindMessage` is) (change): `KindReview = "review"`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatTranscript.swift` (change): `ChatChange`, `ChatDestinations.change`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatWire.swift` (change): `reviews: Bool?` on `ChatOpen`, `ChatResume`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneStream.swift` (change): opens chats with `reviews: true`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/SessionSidebar.swift` (create): `SessionSidebarModel`: the three sections' words and the one next act.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ReviewWire.swift` (change): `ReviewComment.end`, `place` as `file:12-15`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ReviewNav.swift` (change): a second tap in the hunk makes a range.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatText.swift` (change): `reviewHeader(extra)`.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/SessionSidebarTests.swift` (create), `ReviewNavTests.swift`, `ReviewWireTests.swift`, `ChatWireTests.swift`, `ChatTextTests.swift` (change): the kit tests.
- `ios/Shared/ChatTranscriptView.swift` (change): the sidebar body draws the three sections from `SessionSidebarModel`; it takes an optional `openReview`.
- `ios/Shared/ChatEntryRow.swift` (change): `case "review"` draws `ChatReviewCard`.
- `ios/Matchblox/ReviewEntry.swift` (change): `ReviewEntry` opens from a session (pane, name) with no card.
- `ios/Matchblox/ReviewScreens.swift` (change): the line rows show a range; Finish shows `file:12-15`.
- `ios/Matchblox/SessionView.swift` (change): passes `openReview` to the chat.
- `ios/Shared/ChatDemoView.swift`, `ios/Matchblox/DemoPhoneStream.swift` (change): the demo's change, comments and sent review.
- `ios/MatchbloxUITests/SessionTests.swift` (change): the sidebar's sections and the gold button.
- `CHANGELOG.md`, `docs/` page of the app's chat (change): the words for the builder.

## Tasks

### Task 1: the destinations say what a session changed

- **Files:** `internal/proto/chat.go`, `internal/service/chatchange.go`, `internal/service/chatchange_test.go`, `internal/service/chatread.go`.
- **Test first:** `TestDestinationsNameTheChange`: a temp repo with `main`, a branch `fix/retry` with one commit that adds 3 lines to `a.go` and removes 1 from `b.go`; a session on it. A full `chat-destinations` answers `change: {branch: "fix/retry", base: <short main>, head: <sha>, files: 2, added: 3, removed: 1, comments: 0}`. `TestDestinationsOfASessionWithNoChange`: the same session on `main` with no commit answers `files: 0`. `TestDestinationsNotFullHaveNoChange`: a not-full answer has no `change` (an app of today reads nothing new). `TestChangeCountsTheKeptComments`: after one comment act, `comments: 1`.
- **Run:** `go test ./internal/service -run 'TestDestinations|TestChange'`. Before: fails to compile (`Change` undefined). After: passes.
- **Do:** `ChatChange{Branch, Base, Head string; Files, Added, Removed, Comments int}` with json `branch, base, head, files, added, removed, comments`. `changeOf(ctx, x)` uses `s.reviewGit()` and `s.reviewBase(git, x)` as `reviewAct` does; `git diff --numstat <base>...HEAD`; binary files count as a file with 0 lines; the kept comments are `len(store.Unsent(head))` of `review.Open(repo, branch)`. A git error leaves `Change` nil, never a zero change (tenet 7). Bound the git calls by the act's context.
- **Done when:** the four tests pass.
- **Commit:** `feat(service): the chat destinations say what a session changed`

### Task 2: a comment covers a range of lines

- **Files:** `internal/review/store.go`, `internal/review/store_test.go`, `internal/service/reviews.go`, `internal/service/reviewpocket_test.go`.
- **Surface:** input from the phone that the host pastes into an agent's pane.
- **Test first (hostile, first):** `TestARangeThatDoesNotReadIsRefused`: comment acts with `end: 3, line: 9` (end before line), `end: 10_000` on a 20-line hunk, `end` with `side: "old"` while `line` is new, and `end: -1` are each refused with a reason, and the store keeps nothing. Then `TestARangeKeepsOneComment`: a comment on 12–15 and then on 12–15 again keeps one; a comment on 12 alone and one on 12–15 keep two. `TestReviewTextNamesTheRange`: `reviewText` writes `a.go:12-15`; a single line is still `a.go:12`. `TestPocketSendsARange` in `reviewpocket_test.go`: the paste holds `a.go:12-15`.
- **Run:** `go test ./internal/review ./internal/service -run 'Range|ReviewText|PocketSends'`. Before: fails (`End` undefined). After: passes.
- **Do:** `Comment.End int` (json `end,omitempty`; 0 means one line). `sameLine` compares file, side, line and end. The comment act refuses an end that is not 0 and is below `line`, or past the last line of the hunk that holds `line` on the same side (read from the diff the act already checks the line against). `reviewText` writes `line-end` when `end > line`.
- **Done when:** the four tests pass and the old review tests pass unchanged.
- **Commit:** `feat(review): a comment covers a range of lines`

### Task 3: a sent review is one card in the chat

- **Files:** `internal/review/store.go`, `internal/service/reviews.go`, `internal/chat/<entry file>`, `internal/proto/chat.go`, `internal/service/chatreview.go`, `internal/service/chatreview_test.go`, `internal/service/chatstream.go`.
- **Test first:** `TestASentReviewIsACard`: a send of 2 comments records `Entry.Paste`; a transcript with a user entry of that exact text, 10 s after the send, opened with `reviews: true`, gives one entry of kind `review`, with extra `against`, `comments: "2"`, `files` (comma list), `head`, `time`, and the text unchanged. `TestATypedReviewStaysTheBuildersLine`: the same text with no send in the history stays `user`. `TestAnOldAppGetsTheLine`: the same transcript opened without `reviews` stays `user`. `TestAReviewSentLongAgoIsNotMatched`: the entry 2 min after the send stays `user` (the `sentWithin` of messages).
- **Run:** `go test ./internal/service -run 'Review.*Card|TypedReview|OldAppGetsTheLine|LongAgo'`. Before: fails to compile. After: passes.
- **Do:** `Entry.Paste` (json `paste,omitempty`) is the hex SHA-256 of the pasted text; `reviewSend` passes it to `store.Sent`. `chat.KindReview = "review"`. `ChatOpen.Reviews`, `ChatResume.Reviews` (json `reviews,omitempty`); `chatStream` keeps it as `messages` is kept. `reviewEntries(st, es)` runs only when `st.reviews`; for a `user` entry that starts with `Review of `, it hashes the text and finds a `send` entry of the session's repo and branch with that hash, within `sentWithin` of its `At`. It reads the store once a stream open, not once an entry.
- **Done when:** the four tests pass.
- **Commit:** `feat(chat): a review sent from the app is one card in the chat`

### Task 4: the kit reads the change, the range and the review card

- **Files:** `ChatTranscript.swift`, `ChatWire.swift`, `PhoneStream.swift`, `ReviewWire.swift`, `ChatText.swift`, and their tests.
- **Test first:** `ChatWireTests.testDestinationsReadTheChange` (the JSON of Task 1 decodes; a body with no `change` decodes to nil). `testChatAsksForReviews` (`reviews` is in the encoded open and resume). `ReviewWireTests.testARangeComment`: `end: 15` round-trips and `place` is `a.go:12-15`; `end` 0 or absent is `a.go:12`. `ChatTextTests.testAReviewCardHeader`: extra `comments: "2"`, `against: "a1b2c3d"` gives `Review · 2 comments`; `comments: "1"` gives `Review · 1 comment`.
- **Run:** CI `ios` workflow (`swift test`). Before: does not compile. After: passes.
- **Do:** the fields as optional, as `messages` in #762. `ChatText.reviewHeader(_ extra:)`.
- **Done when:** the kit tests pass in CI.
- **Commit:** `feat(kit): the app reads a session's change, a range and a sent review`

### Task 5: the sidebar's model names the one next act

- **Files:** `SessionSidebar.swift`, `SessionSidebarTests.swift`.
- **Test first:** `testTheNextActIsTheReview`: change with 3 files, 0 comments, session `hearth-api` gives next act `Review 3 files`. `testTheNextActIsTheSend`: 2 comments gives `Send 2 comments to hearth-api` (1: `Send 1 comment to hearth-api`). `testNoChangeNoAct`: 0 files and 0 comments gives no act and the Change section says `No change on fix/retry` (no branch: `No branch`). `testNoReviewerNoAct`: with `canReview: false` (the Mac) the act is nil, so no gold button, and Change says `Review on the iPhone · or the console`. `testAChangeThatDidNotRead`: destinations from a new host with `change` nil and `state` set say `Could not read the change` and give no act. `testOneGoldButton`: over every case above, at most one act. `testTheAgentSection`: the `now` destination gives the account, the login and `5h 25% · week 84%`; `as_of` 3 min ago adds `3 min ago`. `testTheShipSection`: a PR gives `#412 Retry timeouts only` and its status; a failed one starts with `✗`; none gives `No pull request`. `testAnOldHost`: destinations with no `change` say `Update matchblox on this host to see the change`.
- **Run:** CI `swift test`. Before: does not compile. After: passes.
- **Do:** `SessionSidebarModel(name:, destinations:, canReview:)` with `agent`, `change`, `ship` sections (each a title and lines) and `next: NextAct?` (`.review(files)` or `.send(comments)`, with its words).
- **Done when:** the kit tests pass in CI.
- **Commit:** `feat(kit): the session sidebar names its one next act`

### Task 6: the sidebar draws Agent, Change and Ship, and opens the review

- **Files:** `ios/Shared/ChatTranscriptView.swift`, `ios/Matchblox/ReviewEntry.swift`, `ios/Matchblox/SessionView.swift`, `ios/Shared/ChatDemoView.swift`, `ios/Matchblox/DemoPhoneStream.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `SessionTests.testTheSidebarShowsItsThreeSections`: open the demo chat, tap `chat-context`; the sidebar has `Agent`, `Change` and `Ship`, the button `Review 3 files`, and a tap on it opens the review (`review-hunk` exists). The old assertion on the text "Pull requests" changes to `Ship`.
- **Run:** CI `ios-demo` `ui` job. Before: fails (no `Change`). After: passes.
- **Do:** the sidebar body draws `SessionSidebarModel`; the Hand off button stays in Agent (not gold when a next act exists); the gold button is `next`. `ChatTranscriptView` takes `openReview: ((pane, name) -> Void)?`; the iPhone passes one that presents `ReviewEntry(session:)`, which reads with `head: ""`; the Mac passes nil. After a send, the sidebar reads the destinations again, so the button turns back to `Review N files` or goes. The review cards list of today stays under Change as "Earlier reviews".
- **Done when:** the UI test passes in CI and the Mac builds.
- **Commit:** `feat(app): the session sidebar shows Agent, Change and Ship, and opens the review`

### Task 7: a second tap in a hunk makes a range

- **Files:** `ReviewNav.swift`, `ReviewNavTests.swift`, `ios/Matchblox/ReviewScreens.swift`.
- **Test first:** `testASecondTapMakesARange`: tap line 12, then 15, in the same hunk and side: the anchor is 12–15. `testASecondTapOnTheOtherSideStartsAgain`: tap new 12, then old 9: the anchor is old 9 alone. `testATapAboveMakesTheRangeFromThere`: 15 then 12 gives 12–15. `testATapOnTheChosenLineDropsTheRange`: 12–15, then 12: the anchor is 12 alone.
- **Run:** CI `swift test`. Before: fails. After: passes.
- **Do:** `ReviewNav.tap(line:)` extends the chosen line to a range when one is chosen and the comment field is empty; the rows of the range are lit; Finish lists `a.go:12-15`.
- **Done when:** the kit tests pass in CI.
- **Commit:** `feat(app): a comment in the review covers a range of lines`

### Task 8: the review card in the chat

- **Files:** `ios/Shared/ChatEntryRow.swift`, `ios/Shared/ChatDemoView.swift`.
- **Test first:** `ChatDemoTests.testTheDemoHasASentReview`: the demo transcript holds one `review` entry. The card itself is checked by the `ui` job: `SessionTests.testASentReviewIsACard` finds `chat-review-card` with `Review · 2 comments`.
- **Run:** CI. Before: fails. After: passes.
- **Do:** `ChatReviewCard`, the same frame as `ChatMessageCard` (#762): header `Review · 2 comments`, `against a1b2c3d`, the time, the comment list (each `file:line` and text, six lines then "Show all"). It is the builder's card: aligned as the builder's line. The agent's reply after it starts a turn.
- **Done when:** both tests pass in CI.
- **Commit:** `feat(app): a sent review is one card in the chat`

### Task 9: the docs and the changelog

- **Files:** `CHANGELOG.md`, the docs page of the app's chat and review.
- **Check:** a search for "Pull requests" in the docs of the sidebar finds it before and not after; the changelog has the line under `### Added`.
- **Commit:** `docs: the session sidebar and the review from the session`

### Task 10: review and ship

Load `builder:review` on the branch against `origin/main`, with this plan, the spec and the test command. Fix each Critical and Important finding test-first. Then `builder:ship`: each push, the PR, the merge and the TestFlight runs wait for the owner's yes. The PR body says `Landing page: unchanged because …` or changes `www/`.

## Spec lines and their tasks

| Spec line (part 2) | Task |
|---|---|
| The sidebar has three sections: Agent, Change and Ship | Task 5, Task 6 |
| Agent: account, login, limits, Hand off | Task 5 (`testTheAgentSection`), Task 6 |
| Change: branch, state, files, comments kept | Task 1, Task 5 |
| Ship: the pull request and its state | Task 5 (`testTheShipSection`), Task 6 |
| The one gold button is the next act: `Review 3 files`, then `Send 2 comments to hearth-api` | Task 5, Task 6 |
| The review opens for any session with a change, not only for a card | Task 6 (`ReviewEntry(session:)`, read with `head: ""`) |
| A comment can be on a range: a tap on a second line of the hunk | Task 2, Task 7 |
| Finish lists the comments with their lines | Task 7 |
| Send asks Face ID, as today | unchanged `ReviewFinish.send`; `ReviewFinishTests` keeps it |
| The review then shows in the chat as one card of the builder's | Task 3, Task 8 |
| Anti-goal: a second gold button in one view | Task 5 (`testOneGoldButton`), Task 6 |
| Anti-goal: a word for the agent that is not its session's name | Task 5 (`Send 2 comments to hearth-api`) |
| Anti-goal: a state with no action | Task 5 (`testAnOldHost` names the fix; no change says so) |

## Lens findings

- Engineering: the change is read on each sidebar open, with git. A session in a huge repo makes the open slow. → Task 1 bounds git by the act's context and returns no `change` on timeout, which the sidebar shows as "could not read the change" with no act. Added to Task 1 and Task 5.
- Engineering: a range in the pasted text changes what agents read (`a.go:12-15`). No change, because a range is the common form agents already read.
- Design: the Hand off button and the next act are both buttons in one view. → Hand off is a plain button; only the next act is gold (Task 6).
- Design: on the Mac, a Change section with a count but no way to review is a dead end. → The Mac shows `Review on the iPhone · or the console` under Change until part 6. Added to Task 5 (`canReview: false` words).
- Architecture: a new act versus a field on `chat-destinations`. → A field: approach 1 of the spec; an old app ignores it, a new app on an old host says to update (Task 5 `testAnOldHost`).
- Architecture: the review card matches the paste by hash, as messages do; a review typed by hand with the same words is not in the history, so it stays the builder's line (Task 3 `TestATypedReviewStaysTheBuildersLine`).

## Cold read

Not cold-read: written in this session from the code map; the build's first step checks each named function and file (build §2.1).

## Calls

- One pull request for host and app, not two as in part 1: every new field is optional on both sides.
- The Mac gets the sections but no review (part 6).
- `reviews: true` is a flag of its own, not `messages`: the TestFlight app of #762 sends `messages: true` and draws no `review` kind.

## Changes during build

- 2026-12-27, Task 1: `ChatDestinations` gains `change_error` beside `change`. Without it the app cannot tell a change git did not read (Task 5 `testAChangeThatDidNotRead`) from an old host (`testAnOldHost`). Added `TestDestinationsOfAChangeThatDoesNotRead`. `Base` is the name the diff is against (`main`), as the review read's `against`. The change is of the session's card when it has one, as a review opened with `head: ""` reads it. The repository key of the review moves to `reviewRepo`, shared by the review act and `changeOf`.
- 2026-12-27, Task 2: the comment act does not check a line against the diff (the plan said it did), so the range checks are on the comment alone: `end` 0, or above `line` and less than `review.MaxRange` (500) lines on. An `end` equal to `line` is kept as one line. The case "end on the other side" cannot be sent: a comment has one `side`. `sameLine` compares `End`, so a move (`was`) from the app must send the old `end`: Task 4 and Task 7 keep `end` in `was`.
- 2026-12-27, Task 5: the Agent section uses the hand off sheet's words for limits (`5h 25% · week 84%`, `as of Mon 20:37` for an old reading), not a new `3 min ago`: one form per thing. `testOneGoldButton` is cut: `next` is one optional act, so the test could not fail; the type holds the rule. The model takes `agent` too, for the Agent line before the destinations come. Its lines carry a tone and a link, so the view draws a failed check in red and a pull request as a link.
- 2026-12-27, Task 6: no `ReviewEntry(session:)`. The review screens already take a card and read later acts from the read's head, so the sidebar opens `ReviewEntry` with `ReviewCard.session(...)`: no head and no state, so the read names no head and Finish approves no branch. The UI test plays in the demo, which draws `ChatDemoView`, so both chat views draw one shared `SessionSidebarSections` (added to both targets in `project.yml`). The opened review is found as the NEEDS YOU test finds it (`review-note`, `review-range` or `review-line`): the demo's host answers no review read. `ChatPullRequest` gains a public init for the demo. The "Reading review activity" spinner and "No review activity" line go: the earlier review cards show under "Earlier reviews" only when there are some.
- 2026-12-27, Task 7: `tap(line:)` takes the field's `draft`, since the nav does not hold the text. A range is a new comment's only: an open edit of a kept comment, or words in the field, keep today's tap. `comment(atLine:)` finds the comment that starts on the line (its text shows once), and the new `isMarked(line:)` marks each row a range covers. The code of a ranged comment is its rows on its side, one a line. Added `testATapWithWordsInTheFieldMakesNoRange` and `testAKeptRangeMarksItsRows`.
- 2026-12-27, after Task 7 (security check of the Task 6 commit): a review act names no machine, so for a session the desk relays from another machine the desk would read and paste into its own pane of that number. The iPhone opens the review only for a session on the host it reaches (`machine` empty, `computer == via`); elsewhere the Change section says `Review on the console of build-box`. `canReview: Bool` becomes `reviewer: .here | .elsewhere(line)`. And a review in a full screen cover sat above the session's privacy cover: `ReviewEntry` covers itself while the app is not active, for every place that opens it. Added `testTheAppSwitcherSeesNoReview`. Not done: the read names no head, so the host reads whatever session the pane holds; the review screen names that session, and every later act goes to the same pane.
- 2026-12-27, Task 8: no new card view. `ChatMessageCard` draws both kinds, with the review's header, icon, `against` line, and set in from the left as the builder's lines are: one frame for one form. The card shows `ChatText.reviewBody`, the text without its first line, which the header says. The demo's entries are `ChatDemo.Entry`, not `ChatEntry`, so the demo gains `.review(extra:text:)` and the agent's answer after it. Added `testAReviewCardBody`.
- 2026-12-27, found while writing the docs (Task 9): `Send 2 comments to hearth-api` opened the review on its files, so the act's words were not what it did. The send now opens the review on Finish, through the place a review keeps for the box (`ReviewBox.places`), at the head the sidebar read; a newer head opens on the files, as a kept place does. Added `testTheSendOpensOnFinish`.
- 2026-12-27, review round 1 (saved review, verdict "ready with fixes"): a comment is one a first line again, on the host and the phone. An edit or delete that names no `end` (the console, an old app) reaches the range that starts on that line, and an edit keeps its `end`. `TestARangeKeepsOneComment` changes with it: a comment on the first line with no end edits the range. The review read says `ranges: true`; on an older host a second tap makes no range. The review opens only for `machine == ""`. No act on a detached HEAD. A folder with no repository has no change, not a warning. `printed` keeps spaces and joiners. The change has its own 3 s budget. The paste's first line counts its comments again (`plural` gives the word only, a bug from before this branch). The landing page says Pocket reviews changes.
- 2026-12-27, after review round 1 (security check): `printed` is deny-by-default again. It keeps a tab, what prints, spaces and the zero width joiners; a tag character, a zero width space, a control, a line break or a bidi character shows as <U+XXXX>. Added `TestReviewTextShowsInvisibleCharacters`.
- 2026-12-27, security check of c74182a8: variation selectors (which can carry hidden bytes), default-ignorable characters and the braille blank show as <U+XXXX>. A joiner stays only alone between two visible characters, and U+FE0E/U+FE0F only once after a visible one, as emoji are made. Added `TestReviewTextShowsHiddenSelectorsAndBlanks`.
- 2026-12-27, review round 2 (verdict "ready to merge", three Minor): a joiner after an emoji selector stays (🏳️‍🌈, ❤️‍🔥); a detached HEAD says `Check out a branch to review`; the landing page claims review on Pocket only.
- 2026-12-28, review of PR #768 (specialists, an adversarial pass and an outside review). Host: a paste that a guard skipped was kept as sent, so `reviewSend` reads `Skipped`; `SentPaste` moves only the comments it pasted; one send runs at a time; a send is a card from before its paste, is one entry, and may reach the transcript up to a day late (a busy agent takes it when its turn ends). `files` and `head` go from the card's extras (nothing read them) and `against` comes from the send. The change says a folder, a card or a repository it cannot read, and names no path. An act of a review opened from a chat carries `session`, and the host refuses another session in the pane. Ranges: the console keeps, moves and sends them whole; code is clipped by whole lines and keeps its blank ones.
- 2026-12-28, same review. App: the send act's Finish reads its comments (it stayed on `reading the comments…`); a tap never makes a range over a kept comment, and any row of a kept range opens it; the text of a range stands under its last line. The sidebar says `Reading the change…` and offers `Try again`; `Earlier reviews` is `Pushes to review`, since its cards wait now; a listed change opens its own card, so Finish approves a ready branch.
- 2026-12-28, owner's report, in this PR by the owner's choice: the Watch Smart Stack, the lock screen and the expanded island were cut. Each face now takes the fullest layout under its height (`FitsUnder`, `IslandLook.lockHeight`, `expandedHeight`, `smallHeight`). The heights of the old faces are estimates from the font sizes: up to about 113 points on the Watch, which gives 69.5 to 81.5.
- 2026-12-28, second review of the fixes: every earlier defect is closed. Fixed after it: a paste names the process that was checked; an ok the agent did not take says so; the newest send matches first; a send waits only for its own pane; the console's `review-sent` names what it pasted (`sent`), so a comment kept meanwhile stays; the small face has three account cells, and the expanded Usage face drops its button before its bars. A test wrote a made-up key file into the source tree: it is gone, and `pairPocket` refuses an empty home.
