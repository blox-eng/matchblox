Spec: docs/superpowers/specs/2026-12-24-app-session-pane-design.md
Spec approved: 2026-12-24
Test command: go test ./... (Go); the Swift tests run only in CI: the `ios` workflow (`swift test --package-path ios/MatchbloxKit`, app and Mac builds) and the `ios-demo` workflow (`make -C ios uitest`)
Plan approved: 2026-12-28 by owner
Next: builder:build

# Plan: a builder reads a chat by turn (part 3 of the session pane, slice 1)

Issue: #758. Parts 1 and 2 are #756 and #757.

**Goal:** a session worked for an hour. The builder opens its chat on the
iPhone or the Mac and reads it turn by turn: the message, one line for the
work (`Worked 2m 14s · 9 steps`) that opens the steps, and the answer. A
turn that changed files ends with `Changed 3 files`. A line marks what is
new since the last visit. The head says `context 72%`.

**Part 3 ships as three releases** (ruling of the builder, 2026-12-28,
because one release would hold eight features and one review):

1. This plan: read by turn.
2. Write while the agent works: the waiting list with "Now" and remove,
   the hold on send, `@` and `/`.
3. The list of every turn, with its search.

**Architecture:** the host adds two optional fields, and the app groups
the entries it already gets. No new act.

- `proto.ChatEntry` gains `time`. Every decoder stamps every entry, not
  only a user entry.
- `proto.PhoneSession` gains `context_pct`, from `sample.Session`.
- The app builds turns in MatchbloxKit, with tests. The views draw a turn
  with the rows they have (`ChatRow`, `ChatEntryRow`, `ChatFold`).
- An app of today ignores both fields. This app on a host of today shows
  `9 steps` with no time, and no context.

**One pull request.** It starts after #768 merges: both change
`ChatTranscriptView.swift`, `ChatEntryRow.swift` and `ChatDemoView.swift`.

## Global constraints

- Signs: `╿` asks, `✦` works, `✗` failed, `!` warns. One gold button in a
  view: none of the new lines is gold. Copy in ASD-STE100.
- The app stores no entry text (`testEntriesAreNeverStored`). The last
  visit is one entry id.
- Public repository: demo names only (`hearth-api`, `work`). Grep each
  staged diff against the deny-list.
- macOS runs `internal/service` near its time limit (#745): no test sleeps.
- Keep from part 1: `ChatTranscriptView` and `ChatDemoView` read the sheet
  state at the top of `body`.
- A changelog headline is at most 6 words.
- `internal/chat` belongs to the decoders session: tell it before Task 1.
- This machine has no Swift. Each Swift task is compiled and tested first
  by the `ios` workflow on the pull request: push after Task 2 with the
  owner's yes, then fix what the compiler finds.

## Review focus

1. **A window that starts inside a turn.** The first entries have no
   message before them. They are one turn with no opener, and the older
   page joins them to their message. Test in Task 3.
2. **Times that lie.** An entry with no time, a time before its message, or
   a host of today. The line shows `9 steps` and never a negative or zero
   time. Test in Task 3.
3. **A hidden anchor.** The older page scrolls to an entry id that is now
   inside a closed fold. The view scrolls to its turn. Test in Task 3
   (`turn(holding:)`), check in Task 5.
4. **A prompt or a failed step inside a closed fold.** A turn with a plan,
   a question or a failed step must not hide it. Tests in Task 3.
5. **The last visit points at an entry outside the window.** No line, and
   never a line that counts every turn as new. Test in Task 4.

## File map

- `internal/chat/entry.go` (change): `stamp` stamps every kind; `Wire` sends `Time`.
- `internal/chat/entry_test.go` (change or create): its tests.
- `internal/proto/chat.go` (change): `ChatEntry.Time`.
- `internal/proto/phone.go` (change): `PhoneSession.ContextPct`.
- `internal/service/phone.go` or where a `PhoneSession` is built (change): fills `ContextPct`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatWire.swift` (change): `ChatEntry.time`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneState.swift` (change): `PhoneSession.contextPct`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatTurn.swift` (create): turns from entries, the work line's words, the line of the last visit.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/ChatTurnTests.swift` (create): its tests.
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatDemo.swift` (change): one demo turn with steps.
- `ios/Shared/ChatTurnView.swift` (create): one turn: opener rows, the work line and its steps, the answer, `Changed 3 files`.
- `ios/Shared/ChatTranscriptView.swift` (change): draws turns; keeps the last visit; the Mac head's context.
- `ios/Shared/ChatDemoView.swift` (change): draws the demo turn with `ChatTurnView`.
- `ios/Matchblox/SessionView.swift` (change): `context 72%` in the caption.
- `ios/project.yml` (change): lists `ChatTurnView.swift` for both apps.
- `ios/MatchbloxUITests/SessionTests.swift` (change): the fold and the changed files line.
- `docs/phone.md`, `www/index.html`, `CHANGELOG.md` (change): what the builder can now do.

## Tasks

### Task 1: the host sends each entry's time

**Files:** `internal/chat/entry.go`, its test, `internal/proto/chat.go`.

**Test first:** in package `chat`:

- `TestEveryEntryCarriesItsTime`: a Claude record of type `assistant` with
  `"timestamp":"2026-12-28T10:00:05Z"` and one `tool_use` block decodes to
  an entry whose `Time` is that instant. The same for a Codex
  `function_call` item.
- `TestWireSendsTheTime`: `Wire` of that entry marshals with
  `"time":"2026-12-28T10:00:05Z"`; an entry with a zero `Time` marshals
  with no `time` key.

**Run:** `go test ./internal/chat ./internal/proto ./internal/service`.
Before: both fail (zero time, no key). After: pass, and the message and
review tests of `internal/service` still pass: they read `Time` of user
entries only.

**Do:**

- `proto.ChatEntry` gains `Time time.Time` with `json:"time,omitzero"`.
- `Entry.stamp` drops its `Kind == KindUser` test. `Entry.Time` loses
  `json:"-"` and its comment says the apps get it.
- `Wire` copies `Time`.

**Done when:** the two tests pass and `go test ./...` passes.

**Commit:** `feat(chat): an entry carries the time of its record`

### Task 2: the host sends a session's context level

**Files:** `internal/proto/phone.go`, the builder of `PhoneSession`
(find it: `rg -n 'proto.PhoneSession\{' internal/service`), its test.

**Test first:** next to the existing test of that builder,
`TestAPhoneSessionCarriesItsContext`: a `sample.Session` with
`Context: "known"`, `ContextPct: 72.4` gives `ContextPct == 72.4`; one with
`Context: "fresh"` or `"unknown"` gives 0, and the JSON has no
`context_pct` key.

**Run:** `go test ./internal/service ./internal/proto`. Before: does not
compile (no field). After: pass.

**Do:** `PhoneSession.ContextPct float64` with
`json:"context_pct,omitempty"`, filled only when `Context == "known"`.

**Done when:** the test passes; the frame an app of today reads is
unchanged for a session with no known context.

**Commit:** `feat(phone): a session row carries its context level`

### Task 3: turns from entries

**Files:** `ChatWire.swift`, `ChatTurn.swift`, `ChatTurnTests.swift`.

**Interface (produces):**

```swift
extension ChatEntry { public var time: Date? }   // decoded from "time", nil when absent

public struct ChatTurn: Identifiable, Equatable, Sendable {
    public let id: String            // the id of its first entry
    public let opener: [ChatEntry]   // user, message, review; empty when the window starts inside the turn
    public let work: [ChatEntry]     // what the line folds
    public let open: [ChatEntry]     // never folded: plan, question, unknown, cut, and a divider
    public let answer: [ChatEntry]   // the assistant entries after the last step
    public let steps: Int            // tool and diff entries in work
    public let failed: Int           // steps whose result, or own extra, has "error"
    public let changed: [String]     // the paths of diff steps that did not fail, each once, in order
    public let seconds: Int?         // first entry's time to last entry's time; nil when either is missing or the span is under 1
    public let running: Bool

    public static func turns(_ entries: [ChatEntry], working: Bool) -> [ChatTurn]
    public static func turn(holding id: String, in turns: [ChatTurn]) -> ChatTurn?
    public func line(now: Date) -> String?
    public var changedLine: String?
}
```

Rules:

- A turn starts at a `user`, `message` or `review` entry that follows an
  entry of another kind, and at the first entry. Openers in a row are one
  turn's opener.
- `todo` entries are dropped, as `ChatRow.rows` drops them.
- `answer` is the run of `assistant` entries at the turn's end. An
  `assistant` entry before a later step stays in `work`.
- A `divider` is a turn of its own, in `open`.
- Only the last turn can be `running`, and only when `working` is true.
- `line(now:)`: nil when `work` is empty. Else `Worked 2m 14s · 9 steps`;
  with failures `Worked 2m 14s · 9 steps · 1 failed`; with no time
  `9 steps`; with no steps `Worked 12s`; one step is `1 step`. A running
  turn reads `Working 2m 14s · 9 steps`, its time from the first entry's
  time to `now`. Times: `41s`, `2m 14s`, `1h 03m`.
- `changedLine`: nil when `changed` is empty, else `Changed 1 file` or
  `Changed 3 files`.

**Test first** (`ChatTurnTests`, XCTest; entries built as
`ChatFeedTests.entry` builds them, with a time):

- `testATurnIsTheMessageTheWorkAndTheAnswer`: user, thinking, tool, result,
  assistant("interim"), diff, assistant("done") gives one turn: 1 opener,
  `answer` is `["done"]`, `steps == 2`, `work` holds "interim".
- `testTheLineSaysTheTimeAndTheSteps`: first entry at 10:00:00, last at
  10:02:14, 9 steps: `line(now:)` is `Worked 2m 14s · 9 steps`.
- `testAFailedStepIsCounted`: a result with `extra["error"]` for one call:
  `· 1 failed`.
- `testNoTimeGivesTheStepsAlone`: entries with no `time`: `9 steps`.
- `testATimeBeforeTheMessageGivesNoTime`: last entry earlier than the
  first: `seconds == nil`, the line is `9 steps`.
- `testAWindowThatStartsInsideATurn`: tool, assistant, user, assistant
  gives two turns; the first has no opener and `id` of the tool entry.
- `testAPlanAndAQuestionAreNeverFolded`: user, tool, plan, question: both
  are in `open`, not in `work`.
- `testChangedFilesAreEachCountedOnce`: diffs of `a.go`, `a.go`, `b.go`
  and a failed diff of `c.go`: `changed == ["a.go", "b.go"]`,
  `changedLine == "Changed 2 files"`.
- `testOnlyTheLastTurnRuns`: two turns, `working: true`: only the second
  is `running`, and its line starts `Working`.
- `testTheTurnThatHoldsAnEntry`: `turn(holding:)` finds the turn of an
  entry in `work`, and of a result's id.
- `testAnEntryDecodesItsTime`: JSON with and without `"time"`.

**Run:** the `ios` workflow (`swift test`). Before: the file does not
compile. After: pass.

**Done when:** the eleven tests pass in CI.

**Commit:** `feat(app): turns from a chat's entries`

### Task 4: the line of the last visit

**Files:** `ChatTurn.swift`, `ChatTurnTests.swift`.

**Interface (produces):**

```swift
public struct ChatNewLine: Equatable, Sendable {
    public let after: String   // the id of the last turn the builder saw
    public let text: String    // "New since you looked · 2 turns · 41 min"
    public init?(seen: String?, turns: [ChatTurn], now: Date)
}
```

Rules: `seen` is an entry id. Nil when `seen` is nil, when no turn holds
it, or when it is in the last turn. Else the turns after its turn are new:
`New since you looked · 1 turn` or `· 2 turns`, then `· 41 min` from the
first new entry's time to the last entry's time, in minutes rounded down,
left out under 1 minute or with no time; from 60 minutes `1h 03m`.

**Test first:**

- `testTwoNewTurns`: seen in turn 1 of 3, new entries 41 minutes apart:
  `New since you looked · 2 turns · 41 min`, `after` is turn 1's id.
- `testNothingNew`: seen in the last turn: nil.
- `testASeenEntryOutsideTheWindow`: `seen` is no entry here: nil.
- `testNoTimeGivesTheTurnsAlone`: `New since you looked · 1 turn`.

**Run:** the `ios` workflow. Before: no type. After: pass.

**Done when:** the four tests pass in CI.

**Commit:** `feat(app): a line for what is new since the last visit`

### Task 5: the chat draws turns

**Files:** `ChatTurnView.swift` (create), `ChatTranscriptView.swift`,
`ios/project.yml`.

**Consumes:** Task 3 and 4; `ChatRow.rows`, `ChatEntryRow`, `openReview`
and `openSessionReview` of part 2.

**Test first:** no unit test can see a SwiftUI layout. The checks are the
UI tests of Task 7, written in the same push, and the build of both apps.

**Do:**

- `ChatTurnView(turn:agent:editLabel:planWaits:now:onChanged:)` draws, in
  order: the opener rows; the work line; the `open` rows; the answer rows;
  the changed line.
  - The work line is a button, `chat-work-line`, with the sign `✦` while
    the turn runs and `✗` when `failed > 0`. A tap opens the steps:
    `ChatRow.rows(turn.work)` drawn with `ChatEntryRow`, each with its
    clock time (`10:02`) when it has one. Its state is the view's own.
  - A running turn starts open. A turn with a failed step starts closed:
    the line says the failure.
  - The changed line is `chat-changed-files`. With `onChanged` it is a
    button that opens the session's review
    (`openSessionReview(.review(files:))`); with none (the Mac, another
    machine) it is text.
- `messages(_:)` in `ChatTranscriptView` loops over
  `ChatTurn.turns(feed.entries, working: feed.working)`, each with
  `.id(turn.id)`. What was drawn after a row by entry id (an answered
  prompt, the arrival line) is drawn after the turn that holds the id
  (`ChatTurn.turn(holding:)`).
- The older page scrolls to `ChatTurn.turn(holding: anchor)?.id`.
- The last visit: `@AppStorage`-style key
  `chat-seen|<core.name>|<machine>|<session id>`, value the id of the last
  entry. Read once when the chat shows, to build `ChatNewLine`; the line,
  `chat-new-line`, is drawn after the turn `after` and stays for the
  visit. Written when the chat follows the latest entry and when it
  closes.
- The Mac head (`contextVisibility == nil`): `context 72%` leads the
  `HStack`, from `core.chatSession(id:)?.contextPct`, hidden when nil.
- `project.yml`: `ChatTurnView.swift` in both lists.

**Run:** the `ios` workflow builds the app and the Mac app. Before: the
new file is not in the project. After: both build.

**Done when:** both apps build in CI and Task 7's tests pass.

**Commit:** `feat(app): the chat reads by turn`

### Task 6: `context 72%` on the iPhone

**Files:** `PhoneState.swift`, `SessionView.swift`, its caller,
`PhoneStateTests.swift`.

**Test first:** `testASessionDecodesItsContext`: a session JSON with
`"context_pct": 72.4` gives `contextPct == 72.4`; with none, nil.

**Do:** `PhoneSession.contextPct: Double?`. `SessionView` gains
`context: Int?`, passed where `dot` is passed. The caption under the name
reads `<computer> · context 72%`, identifier `chat-context-level`; with
nil, the computer alone. It shows in the chat and in the terminal.

**Run:** the `ios` workflow. Before: no field. After: pass.

**Done when:** the test passes and the app builds.

**Commit:** `feat(app): a session's context level in its head`

### Task 7: the demo turn and the UI tests

**Files:** `ChatDemo.swift`, `ChatDemoView.swift`, `SessionTests.swift`.

**Do:**

- `ChatDemo.Entry` gains `.turn(ChatTurn)`. The demo's first exchange
  becomes one: the message `Fix the retry loop. …`, work of nine steps
  over 2m 14s with diffs of three files, and the answer it has now.
- `ChatDemoView.row` draws it with `ChatTurnView`, `onChanged` set to the
  demo's review opener of part 2.

**Test first** (`SessionTests`):

- `testATurnFoldsItsWork`: open the chat demo; `chat-work-line` reads
  `Worked 2m 14s · 9 steps`; the first step's text does not exist; tap the
  line; it exists.
- `testChangedFilesOpenTheReview`: `chat-changed-files` reads
  `Changed 3 files`; tap it; the review's first screen shows.

**Run:** the `ios-demo` workflow (`make -C ios uitest`). Before: no such
elements. After: both pass, and the 85 tests of today pass.

**Done when:** the suite passes in CI.

**Commit:** `test(app): a turn folds its work in the demo`

### Task 8: say what the builder can now do

**Files:** `docs/phone.md`, `www/index.html`, `CHANGELOG.md`.

**Do:**

- `docs/phone.md`: a section `### A chat by turn`: the work line and what
  it opens, `Changed 3 files`, the line of the last visit, `context 72%`,
  and that a host before this release gives steps with no time.
- `www/index.html`: one line, `Read an hour of work by turn.`, and the
  page stays under 480 words (`go test ./cmd/matchblox -run
  TestTheLandingIsShort`).
- `CHANGELOG.md`, under Unreleased, Added: `**Read a chat by turn.**` and
  three sentences.

**Run:** `.github/scripts/landing-guard.sh`, `changelog-guard.sh`, the
landing test. Before: the feat PR has no landing change. After: pass.

**Done when:** the three guards pass.

**Commit:** `docs(app): a chat by turn`

### Task 9: review

Load `builder:review` on the whole change with this plan, the spec and
the test command. Then `builder:ship`: each push, the pull request and
the merge wait for the owner's yes.

## Changes during build

- Task 1: `Entry.Time` keeps `json:"-"`. The conformance test marshals
  entries and compares them with the goldens, so a new key would change
  every golden. `Wire` sends the time, which is what the apps read.
- Task 2: the builder of a `PhoneSession` is `proto.Phone`, so the test is
  in `internal/proto/phone_test.go`, not in `internal/service`.
- After Task 1, the automated security check of the commit found that a
  record's time with an offset of 24 hours parses and then fails to
  marshal, which cost the chat its whole frame. Fixed test-first in its own
  commit: `stamp` keeps a time in UTC, and a year JSON cannot write is no
  time.
- Tasks 3 and 4 are one commit: they share their two files.
- Task 3: a turn with no opener has no time, because the window does not
  hold its start. The answer run passes over a plan or a question, so the
  words before a question are not folded; `tail` keeps `open` and `answer`
  in the agent's order. The result of a todo call has no row, as in
  `ChatRow.rows`. A step failed when its `error` is `true`, as
  `ChatEntryRow` reads it.
- Task 5: a turn's rows are rows of the chat's own lazy stack, not one
  block, so a long turn stays lazy. The older page scrolls to the entry,
  and to its turn's work line when a fold hides it. The last visit is in
  `ChatSeen` (Kit, tested): one list of the newest 200 chats under one
  key, so the store does not grow with every session. It is written while
  the chat follows the latest entry, and not on close: an entry the person
  scrolled away from is not seen. An open step shows its clock time when
  the minute changes, not on every step.
- Task 6 is committed before Task 5: the Mac head reads its field.
- Task 7: the demo turn takes the place of the demo's first two messages.
- Task 8: the landing has 479 of 480 words. The line is
  `Chat by turn and switch agents on Pocket and Mac.`, in place of the
  sentence before it.

## Lens findings

- **Engineering: two row builders.** `ChatRow.rows` (Shared, no test) and
  a new builder would both group entries. Changed the plan: `ChatTurn`
  only cuts entries into turns, and the steps are still drawn through
  `ChatRow.rows`. No second pairing of calls and results.
- **Engineering: the demo is a second chat.** It does not use `ChatFeed`.
  Changed the plan: the demo holds a real `ChatTurn` and draws it with the
  real `ChatTurnView` (Task 7), so the UI tests run the shipped view.
- **Engineering: per-turn changed files.** `ChatChange` is the whole
  branch. Changed the plan: the line counts the turn's own diff steps, and
  opens the session's review, which shows the whole change. The docs say
  so.
- **Design: a fold can hide what needs the builder.** Changed the plan: a
  plan, a question, an unknown entry and a cut are never folded, and a
  failure shows on the closed line (Task 3, Task 5).
- **Design: one accent.** No change, because none of the new lines is a
  gold button; the sidebar keeps the one next act.
- **Design: the running turn.** Changed the plan: it starts open and reads
  `Working`, so the builder who watches loses nothing they see today.
- **Architecture: old and new.** No change, because both fields are
  optional on both sides (Task 1, 2, 3, 6 test the absent case).

## Cold read

Not cold-read: the owner reads this plan next, and no fresh reader ran.

## Spec lines and their tasks

| Spec line (part 3) | Task |
|---|---|
| A turn is the message, one line for the work, and the answer | Task 3, Task 5 |
| The line opens the steps: each with its time, and a failure in place | Task 1, Task 5, Task 7 |
| A step's changed lines | Task 5: the diff step's own text, as today |
| A turn that changed files ends with `Changed 3 files`, which opens the review | Task 3, Task 5, Task 7 |
| `New since you looked · 2 turns · 41 min` | Task 4, Task 5 |
| `context 72%` in the head | Task 2, Task 5, Task 6 |
| A message from another agent is a card with its sender | Task 3: a `message` entry opens a turn, drawn as today |
| The input; while it works; `@`; `/` | Slice 2, its own plan |
| Turns of a session, with a search | Slice 3, its own plan |
| Anti-goal: a state with no action | Task 3 and 5: nothing that asks is folded |
| Anti-goal: a second gold button in one view | Task 5: no new gold |
