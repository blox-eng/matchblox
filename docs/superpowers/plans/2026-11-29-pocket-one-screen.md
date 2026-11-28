# Plan: Pocket is one screen of agent notifications

Spec: docs/superpowers/specs/2026-11-28-pocket-one-screen-design.md
Spec approved: 2026-11-29
Test command: go test ./... (host); swift test --package-path ios/MatchbloxKit and make -C ios uitest run on macOS only: `ios` runs on a push of this branch, `ios-demo` runs on a pull request (a draft PR from this branch)
Plan approved: 2026-11-29 by the owner
Next: builder:build

## What exists today

- `matchblox serve --stdio` (`cmd/matchblox/main.go:1147`, `serveStdio`) pipes stdin and stdout to the local service with `transport.Pipe`, envelope by envelope.
- The gate maps `matchblox serve --stdio` to `serve --stdio` for every key line (`cmd/matchblox/gate.go:122`); the mode (`phone`) is dropped.
- The service sends its hello first, then reads the client's (`internal/service/service.go`, `Handle`). `h.Client == proto.ClientConsole` grants console rights (`cl.console`, `watchLoop`, `a.Console`). Every snapshot is `stateFor(cl)`: the whole `state.Doc` (paths, processes, containers, git).
- `pick:<pane>` (`internal/service/actions.go:571`) reads a `said.Answer` (`id` = the ask's tool-call id, `choices[].picks`), refuses when the pane no longer asks or `ask.Check` fails (another question), and runs as a destructive action that needs `Confirm: "y"`. So the moved-on-question guard exists; the phone only sends the `Ask.ID` it showed.
- The desk names a session's repo with `proto.RepoOf(git, cwd)` then `filepath.Base` (`internal/app/sessions.go:87`). Chains are `state.ChainsView.Chains[].Members[].Pane`.
- Pocket: `SSHSession.open(command:pty:)` returns `AsyncStream<Data>` (`ios/MatchbloxKit/Sources/MatchbloxKit/SSHSession.swift:37`); with `pty: nil` it carries the NDJSON stream. `OpenLink.command` builds `matchblox console --open <n>`. Routes live in `Opening.swift` and `MatchbloxApp.swift`; `.console(host, open:)` shows `ConsoleView`.
- The demo runs the console in process through `cmd/mbdemolib` (`MBDemo*`). Kit tests read shared vectors from `testdata/` (`Fixture.swift`, `testdata/pair/v1.json`).
- No Swift toolchain on the Linux build host. Kit tests and UI tests run in CI (`.github/workflows/ios.yml`, `ios-demo.yml`, macOS 15).

## File map

Host (Go):
- `internal/proto/phone.go` (create) — `ClientPhone`, `PhoneState`, `PhoneSession`, `PhoneMeter`, and `Phone(doc state.Doc) PhoneState`, the trim.
- `internal/proto/phone_test.go` (create) — the trim's tests, the hostile-path test and the golden vector check.
- `internal/proto/proto.go` (change) — `Hello.Phone bool` (`json:"phone,omitempty"`): the service says it speaks phone mode.
- `internal/service/service.go` (change) — a phone client: its snapshots are `proto.Phone`, no console rights, no watch loop, acts other than `pick:` refused.
- `internal/service/phone_test.go` (create) — the service's phone tests.
- `cmd/matchblox/main.go` (change) — `--phone` flag; `serveStdio(path, in, out, phone)` rewrites the first hello's `client` to `phone`.
- `cmd/matchblox/gate.go` (change) — phone mode maps `matchblox serve --stdio` to `serve --stdio --phone`.
- `cmd/matchblox/gate_test.go`, `cmd/matchblox/serve_test.go` (change or create) — the gate and relay tests.
- `testdata/phone/demo.json` (create) — two hosts' golden `PhoneState`: one vector for Go and Swift, and the demo's data.

Pocket (Swift):
- `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneState.swift` (create) — the `Codable` mirror of `proto.PhoneState`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/Cards.swift` (create) — which sessions are cards, their groups, piles, `Other sessions`, snooze, clear and seen marks. Pure.
- `ios/MatchbloxKit/Sources/MatchbloxKit/PickMark.swift` (create) — the two-tap mark and the `pick:` act it sends. Pure.
- `ios/MatchbloxKit/Sources/MatchbloxKit/HeadStops.swift` (create) — the match head's stops, step, tap and hold targets. Pure.
- `ios/MatchbloxKit/Sources/MatchbloxKit/PileLayout.swift` (create) — each card's offset, scale and visibility in a folded or open pile. Pure.
- `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneStream.swift` (create) — speaks `serve --stdio` over an `AsyncStream<Data>`: hello, snapshots, acts, results, the phone mark.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/{PhoneState,Cards,PickMark,HeadStops,PileLayout,PhoneStream}Tests.swift` (create) — their tests.
- `ios/Matchblox/NeedsYouView.swift` (create) — the one screen: header, switch, groups, piles, `Other sessions`, empty state, head.
- `ios/Matchblox/PileView.swift` (create) — one group's pile, drawn from `PileLayout`, with swipe actions.
- `ios/Matchblox/AnswerSheet.swift` (create) — the half-height sheet.
- `ios/Matchblox/SidebarView.swift` (create) — computers, spaces, chains, usage, Pocket.
- `ios/Matchblox/DemoPhoneStream.swift` (create) — the demo's stream: the bundled `testdata/phone/demo.json`, answers applied in process.
- `ios/Matchblox/MatchbloxApp.swift`, `ios/MatchbloxKit/Sources/MatchbloxKit/Opening.swift` (change) — a host opens on `NeedsYouView`; `Open session` routes to `.console(host, open: n)`; the fallback to the console.
- `ios/MatchbloxUITests/NeedsYouTests.swift` (create) — the done-when checks on the demo.
- `ios/project.yml` (change) — bundles `testdata/phone/demo.json` in the app.

Docs:
- `docs/phone.md` (change) — the new first screen, its gestures and the fallback.
- `www/` (change) — the landing line for Pocket's first screen (a feat PR updates `www/`).
- `CHANGELOG.md` (change) — the Unreleased entry.

## Tasks

### Task 1: the trim sends the phone only what it shows
Surface: personal data
- **Files:** `internal/proto/phone.go`, `internal/proto/phone_test.go`.
- **Test first:** `TestPhoneLeavesOutPathsAndProcesses` — the hostile input: a `state.Doc` whose session has `Cwd: "/home/alice/secret-client/api"`, `AccountDir: "/home/alice/.claude-max"`, a `Top` row, a container, a git report and `Errors: ["/home/alice/x"]`. Marshal `Phone(doc)`; assert the JSON holds none of `/home/alice`, `secret-client`, `.claude-max`, `"top"`, `"containers"`, `"git"`. Then `TestPhoneSessionFields` — a session that asks (`Ask` with id `toolu_1`, two options), one with `Permits`, one busy, one idle in a chain: assert each `PhoneSession` has `number`, `pane`, `name`, `agent`, `host`, `repo` (`api`, from `proto.RepoOf` or the base name), `chain` (the chain's name for a member pane, else empty), `busy`, `permits`, `ask` (id, questions, option labels and descriptions), `said` (the last 3 lines at most), `status_at`; and `PhoneState` has `host`, `at`, `sessions`, `chains` (name and count) and `meters` (account label, window, percent, resets).
- **Run:** `go test ./internal/proto -run Phone` — before: build fails, `Phone` undefined. After: passes.
- **Do:** define `ClientPhone = "phone"` and the types; `Phone(doc state.Doc, host string) PhoneState` copies only the listed fields (the host comes from the service, since `Session.Host` is not sent); each session also gets `word` (the state word the console shows: `busy`, `idle`, `held`, `out`, `failed`, `retry`, from `Busy`, `doc.Holds`, `Out`, `Failed`, `Retry`) and `turn_end` (`StatusAt` when not busy), so the phone can tell an unseen finished turn; a chain member matches by pane and session id (`chains.Member.SessionID` when set); `repo` uses `RepoOf(doc.Git, cwd)` then `filepath.Base`, or `filepath.Base(cwd)`, so no path leaves; the account label is the account's name, never its dir.
- **Done when:** both tests pass.
- **Commit:** `feat(proto): a phone state that carries no paths or processes`

### Task 2: one golden vector for Go and Swift
- **Files:** `internal/proto/phone_test.go`, `testdata/phone/demo.json`, `.github/workflows/ios.yml`, `.github/workflows/ios-demo.yml`.
- **Test first:** `TestPhoneGoldenMatchesTheVector` — builds two `state.Doc` values by hand in the test (no `internal/demo` import: that would be an import cycle), with a fixed clock (`2026-11-29T09:41:00Z`): host `desk` with `ios-native-list` (asks `toolu_1`, 3 options, chain `pocket-native`), `rate-limits` (permits, chain `billing-v2`), `pocket-belt` (finished turn, chain `pocket-native`), `billing-fix` (busy, chain `billing-v2`), `desk-frame` (busy, chain `pocket-native`), `old-spike` (held); host `build-box` with `docs-site` (finished turn, no chain), `invoice-pdf` (asks `toolu_9`, 2 options, chain `billing-v2`), `landing-copy` (busy). It marshals `[Phone(desk,"desk"), Phone(buildBox,"build-box")]` indented and compares with `testdata/phone/demo.json`; `-update` writes it. These are the mockup's sessions: 5 cards, 4 other sessions.
- **Run:** `go test ./internal/proto -run Golden` — before: fails, file missing. After `-update` once: passes, and passes again without the flag.
- **Do:** write the test and the file; add `testdata/phone/**` to the `paths` of `ios.yml` and `ios-demo.yml`.
- **Done when:** the test passes without `-update`.
- **Commit:** `test(proto): the phone state's shared vector`

### Task 3: the service treats a phone as a phone
Surface: authentication; an agent's tools
- **Files:** `internal/proto/proto.go`, `internal/service/service.go`, `internal/service/phone_test.go`.
- **Test first (hostile first):** `TestPhoneActsOtherThanPickAreRefused` — a client says hello with `client: "phone"` and sends `kill:%3`, `keys:%3` (`Enter`), `paste:%3`, `choose:%3`, `message:%3`, `watch:%3`; each `Result.Err` is `a phone answers questions only; open the session for the rest`, and the fake tmux saw no kill and no keys. Then `TestPhoneGetsPhoneSnapshots` — the snapshot body decodes as `PhoneState` and holds no `cwd` key. Then `TestServiceHelloSaysPhone` — the service's hello has `phone: true`. Then `TestPhonePickLands` — the pane asks `toolu_1` with one single-select question; the phone sends `pick:%3`, text `{"id":"toolu_1","choices":[{"picks":[1]}]}`, `Confirm: "y"`; the result has no error and the fake tmux got the keys for option 1 (this proves a phone pick is not refused as `unplacedAnswerer`). Then `TestPhonePickToAMovedOnQuestionTypesNothing` — the same act while the pane asks `toolu_2`; the result has an error and no key reached the pane.
- **Run:** `go test ./internal/service -run Phone` — before: fails (full doc sent, kill runs). After: passes.
- **Do:** `Hello.Phone`; the service's own hello sets it; in `Handle`, `phone := h.Client == proto.ClientPhone`; a phone client is never `console`, gets no `watchLoop`; its kicks send `proto.Phone(s.cur)` (in `stateFor`, by a `phone` flag on `client`); before the watch and keys branches, a phone act whose `RecID` lacks `proto.PickPrefix` is answered with the error above and not run; a phone `pick:` sets `a.FromPlaced = true` (the gate's key line names the person, as a console does), so `act` does not refuse it as `unplacedAnswerer`. The snapshot loop sends `proto.Phone(s.cur, s.Host)` for a phone client from a new `phoneStateFor(cl)` beside `stateFor`; `stateFor` stays as it is.
- **Done when:** the five tests pass and `go test ./internal/service` passes.
- **Commit:** `feat(service): a phone client gets its trimmed state and answers questions only`

### Task 4: the gate and the relay make a phone key a phone
Surface: authentication
- **Files:** `cmd/matchblox/gate.go`, `cmd/matchblox/main.go`, `cmd/matchblox/gate_test.go`, `cmd/matchblox/serve_test.go`.
- **Test first (hostile first):** `TestPhoneRelayRefusesAHookFirst` — a first envelope of kind `hook` (or `news`, or anything but `hello`) from the phone: the relay sends nothing to the service and returns an error. Then `TestPhoneRelayRewritesAConsoleHello` — `phoneRelay(phone, service transport.Conn)` over two `transport.NewConn` pipes (`net.Pipe`); stdin's first envelope is a hello with `client: "console"`; the fake service receives `client: "phone"`; later envelopes pass unchanged. Then `TestGatePhoneServeIsPhone` — `gateDecision("phone", id, "matchblox serve --stdio")` returns `["serve","--stdio","--phone"]`; mode `""` still returns `["serve","--stdio"]`.
- **Run:** `go test ./cmd/matchblox -run 'Phone'` — before: fails. After: passes.
- **Do:** add `--phone` (serve only); split out `phoneRelay(phone, service transport.Conn) error`: it reads the phone's first envelope, refuses any kind but `hello`, sets the hello's `Client` to `proto.ClientPhone`, sends it, then `transport.Pipe`s; `serveStdio(path, in, out, phone)` dials with `ensureService` and calls `phoneRelay` when phone, the raw `Pipe` otherwise; the gate case for phone mode returns the `--phone` argv.
- **Done when:** the three tests pass.
- **Commit:** `feat(gate): a phone key runs the service stream in phone mode`

### Task 5: Pocket reads the phone state
- **Files:** `PhoneState.swift`, `PhoneStateTests.swift`.
- **Test first:** `testDecodesTheSharedVector` — decodes `testdata/phone/demo.json` (via the existing `testdata(_:)` helper) and asserts the session count, one session's `ask.id` and options, and that a `chain` name is read.
- **Run:** CI `ios` job, `swift test --package-path ios/MatchbloxKit` — before: fails to compile. After: passes.
- **Do:** `Codable` structs with snake_case keys, every optional field optional.
- **Done when:** the test passes in CI.
- **Commit:** `feat(kit): decode the phone state`

### Task 6: which sessions are cards, and how they group
- **Files:** `Cards.swift`, `CardsTests.swift`.
- **Test first:** `testCardsAreAsksApprovalsAndUnseenTurns`; `testGroupsByChainByDefault` (no chain → `No chain`); `testGroupsByRepoAndComputer`; `testNewestCardOnTopOfItsPile`; `testEverySessionIsACardOrOther` (the anti-goal: for the vector, cards ∪ other = all sessions, no duplicates); `testSnoozeHidesFor15Minutes` (snoozed at 9:41 → in `other` as `Snoozed until 9:56`, a card again at 9:56); `testClearKeepsTheSessionInOther`; `testAClearedSessionReturnsWhenItAsksAgain` (new `ask.id`); `testATurnIsSeenAfterOpen`.
- **Run:** CI `ios` job — before: fails to compile. After: passes.
- **Do:** `struct Cards { init(state:, marks:, now:) ; cards; groups(by: Grouping) -> [Group]; other }` and `struct Marks` (seen turn time, snoozed-until, cleared ask id or turn time per pane), `Codable` so the app saves it per host.
- **Done when:** all tests pass in CI.
- **Commit:** `feat(kit): cards, piles and other sessions from the phone state`

### Task 7: two taps send, and only the question on screen
Surface: an agent's tools
- **Files:** `PickMark.swift`, `PickMarkTests.swift`.
- **Test first (hostile first):** `testOneTapSendsNothing`; `testATapOnAnotherOptionMovesTheMark`; `testTheSecondTapOnTheSameOptionSends` — returns an act `{rec_id: "pick:%3", text: {"id":"toolu_1","choices":[{"picks":[1]}]}, confirm: "y"}`; `testAMarkDiesWhenTheAskChanges` — the state's `ask.id` changes between taps; the second tap sends nothing and says `This question is gone. <name> now says: <said>`.
- **Run:** CI `ios` job — before: fails to compile. After: passes.
- **Do:** `struct PickMark { mutating func tap(option:, ask:) -> PickOutcome }`, outcomes `.marked`, `.send(Act)`, `.gone(String)`. Only an ask with one single-select question is answered in the sheet; `PickMark.answerable(ask)` is false for several questions or `multiSelect`, and `testSeveralQuestionsOpenTheSession` asserts it.
- **Done when:** all tests pass in CI.
- **Commit:** `feat(kit): an answer is two taps on the same option`

### Task 8: the pile's geometry
- **Files:** `PileLayout.swift`, `PileLayoutTests.swift`.
- **Test first:** `testFoldedPileTucksTwoCards` (heights 100, 80, 90 → offsets 0, 31, 32; scales 1, 0.945, 0.89; the 4th card hidden; total height 122); `testOpenPileStacksWithGap` (offsets 0, 108, 196 with gap 8).
- **Run:** CI `ios` job. Before: fails to compile. After: passes.
- **Do:** pure function from heights and `open` to `[CardPlace]` and the pile height (peek 11 pt, scale step 0.055).
- **Done when:** tests pass in CI.
- **Commit:** `feat(kit): the geometry of a folded and an open pile`

### Task 9: the match head's stops
- **Files:** `HeadStops.swift`, `HeadStopsTests.swift`.
- **Test first:** `testAFoldedPileIsOneStop`; `testAnOpenPileIsOneStopPerCard`; `testStepClampsAtTheEnds`; `testTapOnAPileOpensItAndOnACardOpensTheSheet`; `testHoldOpensTheSession` (a pile's hold opens its top card's session).
- **Run:** CI `ios` job. Before: fails to compile. After: passes.
- **Do:** `struct HeadStops { init(groups:, open:, other:); step(_:), tap() -> HeadAction, hold() -> HeadAction }`.
- **Done when:** tests pass in CI.
- **Commit:** `feat(kit): the match head steps through the cards`

### Task 10: the stream client and the fallback
- **Files:** `PhoneStream.swift`, `PhoneStreamTests.swift`.
- **Test first:** `testSendsAPhoneHelloAndReadsSnapshots` (feed a service hello with `phone: true` and `version` equal to `PhoneStream.version`; the client then writes `{"kind":"hello","body":{"version":<v>,"client":"phone"}}`; a snapshot line split across two `Data` chunks → one `PhoneState`); `testNoPhoneMarkMeansFallbackAndNoHello` (a service hello without `phone` → `.fallback`, the client writes nothing, so an old service never sends its full state, and the stream closes); `testAnotherVersionMeansFallback` (a service hello with another `version` → `.fallback(update:)`, no loop); `testAResultErrorReachesTheCaller` (act id `a1`, result `{act_id:"a1", err:"…"}` → the error text); `testAStreamEndMarksTheHostAsleep` (end → `.asleep(since:)`); `testARefusalOfAGoneQuestionReadsAsGone` (a result error starting `the session in` or naming another question → `.gone`, so the sheet says `This question is gone.`).
- **Run:** CI `ios` job. Before: fails to compile. After: passes.
- **Do:** an actor over `AsyncStream<Data>` and a write closure; NDJSON line splitting; envelopes `hello`, `snapshot`, `result`, `error`.
- **Done when:** tests pass in CI.
- **Commit:** `feat(kit): speak the service stream as a phone`

### Task 11: the one screen
- **Files:** `NeedsYouView.swift`, `PileView.swift`, `DemoPhoneStream.swift`, `project.yml`, `NeedsYouTests.swift`.
- **Test first (UI, demo):** `testOpensOnPilesByChain` — the title reads `Needs you · 5`, a group `ios-native-list` shows a `2` badge (ios-native-list and pocket-belt); `testPileOpensAndFolds` — tap the pile, two cards show; `Show less` folds; `testSwitchRegroups` — `Repo` shows the `billing` group; `testEverySessionShows` — each demo session name is a card or under `Other sessions`.
- **Run:** CI `ios-demo` job (`make -C ios uitest`). Before: fails (no such screen). After: passes.
- **Do:** SwiftUI list with `PileLayout`, blurred cards in `Theme` tokens, `sensoryFeedback` (light on open), the scroll shrink with a soft tick per passing card, Reduce Motion fallback; the demo stream reads the bundled vector.
- **Done when:** the four UI tests pass in CI.
- **Commit:** `feat(ios): Pocket opens on the agents that need you`

### Task 12: the sheet answers in two taps
Surface: an agent's tools
- **Files:** `AnswerSheet.swift`, `NeedsYouView.swift`, `DemoPhoneStream.swift`, `NeedsYouTests.swift`.
- **Test first (UI, demo):** `testOneTapMarksAndSendsNothing` — tap `ios-native-list`, tap option 1: `tap again to send` shows and the card stays; `testSecondTapSends` — tap option 1 again: the card leaves, `ios-native-list` is under `Other sessions`; `testApprovalSheetHasNoAnswerButtons` — `rate-limits` sheet shows `Approvals are answered in the session, where the full command shows.` and `Open session`; `testSwipeDownCloses`.
- **Run:** CI `ios-demo`. Before: fails. After: passes.
- **Do:** `.sheet` with `presentationDetents([.medium, .large])`, options from `PickMark`, `.gone` text shown in the sheet, `Open session ▸` routes to `.console(host, open: number)`; the demo stream applies a `pick:` by marking the session working.
- **Done when:** the four UI tests pass in CI.
- **Commit:** `feat(ios): a sheet answers a question in two taps`

### Task 13: swipe left, clear and clear all
- **Files:** `PileView.swift`, `NeedsYouView.swift`, `NeedsYouTests.swift`.
- **Test first (UI, demo):** `testSwipeLeftShowsSnoozeAnswerClear`; `testSnoozeMovesToOther` (`Snoozed until`); `testSwipeRightDoesNothing` (the card stays, no buttons); `testClearAllTakesTwoTaps` (first tap shows `Clear all`, cards stay; second tap: `Nothing needs you`); `testClearSendsNoKey` (the demo stream's act log stays empty after every clear and snooze).
- **Run:** CI `ios-demo`. Before: fails. After: passes.
- **Do:** a drag gesture per card and per folded pile: actions at 60 pt, clear at 290 pt, right drag rubber-bands back; group `✕` → `Clear`; top `✕` → `Clear all`; marks saved per host.
- **Done when:** the five UI tests pass in CI.
- **Commit:** `feat(ios): swipe left to snooze, answer or clear`

### Task 14: the match head, the banner and the sidebar
- **Files:** `NeedsYouView.swift`, `SidebarView.swift`, `MatchbloxApp.swift`, `NeedsYouTests.swift`.
- **Test first (UI, demo):** `testHeadStepsAndTapOpensTheSheet` (drag the head down twice; tap; the sheet of the highlighted card shows); `testHeadHoldOpensTheSession`; `testNewAskDropsInAsABanner` (the demo stream's launch argument `-demoNewAsk` adds `api-tests` after 1 s; its banner shows, then it is in the `rate-limits` group); `testSidebarShowsComputersSpacesChainsUsage`.
- **Run:** CI `ios-demo`. Before: fails. After: passes.
- **Do:** the head on the screen with `HeadStops` (push 24 pt per step, hold 0.5 s); the banner overlay; the sidebar (78% slide, 0.94 scale), home's computers and usage there.
- **Done when:** the four UI tests pass in CI.
- **Commit:** `feat(ios): the match head, a new ask's banner and the sidebar`

### Task 15: a real host, asleep or old
- **Files:** `MatchbloxApp.swift`, `Opening.swift`, `NeedsYouView.swift`, `OpeningTests.swift`.
- **Test first:** `testPairedHostsOpenOnNeedsYou` (Kit: `Opening.first` returns `.needsYou` for one or more hosts); `testFallbackRouteIsTheConsole` (Kit: a `.fallback` outcome routes to `.console(host, open: nil)` with the line `Update matchblox on <host> for the native list`); UI (demo, launch argument `-demoAsleep`): the header dot is grey, cards say `desk is asleep · seen`, and a second tap on an option shows `desk is asleep; the answer was not sent`.
- **Run:** CI `ios` and `ios-demo`. Before: fail. After: pass.
- **Do:** the `.needsYou` route over every paired host: one `PhoneStream` per host, their sessions merged on the one screen (the header dot per host, the Computer grouping by host); `PhoneStream` over `SSHSession.open(command: "matchblox serve --stdio", pty: nil)`; reconnect with `ReconnectDelay`; sends refused while asleep; fallback to the console.
- **Done when:** the tests pass in CI, and on the owner's phone against a real host a pick lands (the owner's check).
- **Commit:** `feat(ios): Pocket reads a real host and says when it sleeps`

### Task 16: docs, landing and changelog
- **Files:** `docs/phone.md`, `www/`, `CHANGELOG.md`.
- **Test first:** the check `rg -n 'Needs you' docs/phone.md www/` finds nothing before and the new section after; `.github/scripts/landing-guard.sh "feat(ios): Pocket opens on the agents that need you" <body> origin/main` passes; the private-terms hook passes on the diff.
- **Run:** the two commands before and after.
- **Do:** a first section in `docs/phone.md` (the screen, the sheet, swipes, the head, the fallback); one calm landing line in `www/`; an Unreleased entry of 7 words or fewer.
- **Done when:** the checks pass.
- **Commit:** `docs: Pocket's first screen in the phone guide and landing`

### Task 17: review
- Load `builder:review` with this plan, the spec and the test command. Fix each Critical and Important finding test-first; at most two rounds.

## Lens findings

- Scope: the host already has the stream, the pick act, its moved-on guard and `RepoOf`; no new protocol, endpoint or dependency. Cut a host-side "seen" store: the phone keeps the marks (spec). No change.
- Architecture: one owner per fact — the host owns sessions and asks (`PhoneState`), the phone owns its marks (`Marks`). The trim is the one place data leaves for the phone (Task 1). Production failure: the stream drops when the phone sleeps → Task 10 (`.asleep`) and Task 15 (dim, refuse). Changed: added the asleep UI test to Task 15.
- Tests: hostile inputs first in Tasks 1, 3, 4, 7. Every UI path has a demo UI test; the real-host pick is the owner's check because CI has no host. Added `testClearSendsNoKey` to Task 13 for the anti-goal.
- Regression: `serveStdio` for laptops (mode `""`) must stay a raw pipe — `TestGatePhoneServeIsPhone` keeps it; the console client's rights must not change — the existing service tests keep them; run the full `go test ./...` after Tasks 3 and 4. No change.
- Performance: one `Phone(doc)` per snapshot per phone client: a pass over 8 to 50 sessions. Safe. No change.
- Design, every state: empty (`Nothing needs you`, Task 6 and 13), loading (the first snapshot: the header says `Connecting to <host>…`; added to Task 15's Do), error (`gone`, `asleep`, `refused`, fallback: Tasks 7, 12, 15), success (the card leaves; Task 12). Words come from the spec and sit in the assertions.
- Architecture lens (a boundary and a tool for an agent): the phone mode is decided by the key line, not the request (Tasks 3, 4); acts are allow-listed by prefix; old clients see `phone` as an unknown hello field and ignore it; old services lack the mark, so the phone falls back (Task 10, 15). No change.

## Spec check

| Spec line | Task |
|---|---|
| Demo opens on `Needs you · 5`, piled by chain, `2` badge | Task 11 |
| Pile opens and folds; switch regroups | Task 11 |
| Sheet with options; two taps send `pick:` | Tasks 7, 12 |
| Approval sheet has no answer buttons | Task 12 |
| Moved-on question: sheet says gone, no key | Tasks 3, 7 |
| Swipe left actions, snooze, long swipe, swipe right nothing, Clear and Clear all, no key | Tasks 6, 13 |
| Every session is a card or under Other sessions | Tasks 6, 11 |
| Head steps, tap opens the sheet, hold opens the session | Tasks 9, 14 |
| New ask banner | Task 14 |
| Sidebar | Task 14 |
| Network cut: grey dot, dimmed cards, send refused | Tasks 10, 15 |
| `serve --stdio --phone` holds no path, process list, container or git | Tasks 1, 4 |
| Phone `kill:` or hello as console refused | Tasks 3, 4 |
| Old host: console and update line | Tasks 10, 15 |
| Reduce Motion: short ease, no stagger | Task 11 |
| Anti-goal: a swipe, scroll, head push or stray tap answers | Tasks 7, 13, 14 |
| Anti-goal: an answer reaches another question | Tasks 3, 7 |
| Anti-goal: the phone receives paths or processes | Task 1 |
| Anti-goal: a phone act other than `pick:` | Task 3 |
| Anti-goal: an asleep card looks live | Task 15 |
| Anti-goal: the screen drops a session | Task 6 |

## Changes during build

- Task 1 (after its check): `repo` is empty outside a checkout, because a folder's base name can be the user's login (`/home/alice` → `alice`); a chain is named as the service and the desk name it, by its first member with a session name, and its count is the sessions in it. Tests: `TestPhoneRepoOutsideACheckoutIsEmpty`, `TestPhoneChainIsNamedByItsFirstMember`, and `alice` in the hostile test's leak list.

- Task 2: chains are per host and named by their first member, so the vector's groups are `ios-native-list` (2 cards), `rate-limits` (1), `invoice-pdf` (1, build-box) and `No chain` (docs-site); the UI tests in Tasks 11 to 14 use these names, not the mockup's `pocket-native` and `billing-v2`.

- Task 3 (after its check): a phone's pick drops a `From` sent on the wire (`TestPhoneFromIsNotTakenFromTheWire`), so it never passes for an agent's or the stoker's pane.
- Task 4: `phoneRelay` forwards the service's messages from the start and holds back only the phone's side until its hello, because Pocket reads the service's hello (its `phone` mark) before it sends its own; the Task 4 wording (read first, then `Pipe`) would deadlock. It uses its own `forward` loop; laptop mode keeps `transport.Pipe`.

- Tasks 5 to 10 (built through CI; no Swift on the build host, so no failing run was seen before the code): `Marks` are per host (pane ids repeat across hosts) and `Cards.init(states:marks:now:timeZone:)` takes them by host; snooze does not mark a turn seen, so the card returns after 15 minutes (spec line fixed); `PickMark(session:)` with `tap(option:session:)` and an `.ignored` outcome; `HeadStops(index:)` keeps the highlight across updates; `PhoneStream` adds `.live(host:)`, `.fallback(update: .host | .pocket)` and `.result(actID:, .sent | .failed | .gone)`.

## Calls

- Haptics and Reduce Motion are the owner's phone check; UI tests cannot feel a haptic.
- `ios-demo` needs a pull request; a draft PR from this branch opens when Task 11 lands.

- iOS tasks are proven in CI only (no Swift on this host); pushes of this branch are needed after each iOS task.
- The real-host pick in Task 15 is the owner's phone check.
- The demo stream is a bundled vector, not the Go demo library, so the demo needs no new `MBDemo*` export.

## Cold read

2026-11-29: cold read by one fresh reader: 3 Blocker, 9 Major, 3 Nit. Fixed: a phone pick was refused as `unplacedAnswerer` (Task 3 sets `FromPlaced` and adds `TestPhonePickLands`); the relay passed a `hook` first envelope (Task 4 refuses all but hello, with a test); the golden vector imported `internal/demo` in a cycle and the demo world had none of the mockup's sessions (Task 2 builds two docs by hand with a fixed clock); `stateFor`'s shape (Task 3 adds `phoneStateFor`); `host`, `word`, `turn_end` (Task 1); multi-question asks open the session (Task 7); the phone's hello, version and old-host fallback send no hello first (Task 10); the relay's test seam `phoneRelay` (Task 4); `ios-demo` runs on a PR and both workflows' paths (header, Task 2); several hosts on one screen (Task 15); a service refusal reads as gone (Task 10). Nits: the spec's done-when line on a console hello means "is treated as a phone" — read with the ruling; haptics and Reduce Motion are checked by the owner on the phone (Calls); chain members match by session id when set (Task 1).
