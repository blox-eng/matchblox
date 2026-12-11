# Hold the match and talk to the stoker: implementation plan (#692, part 1 of #682)

Spec: design/0022-stoker-voice.md
Spec approved: 2026-12-11
Test command: swift test --package-path ios/MatchbloxKit && make -C ios build && make -C ios mac
Plan approved: 2026-12-11 by owner
Next: builder:build

**Goal:** one PR. Pocket gets a Stoker screen: the match head with four states, hold to speak, and a spoken answer built from Pocket's live state.

**Where tests run.** The test command needs macOS and Xcode 26. This build machine has neither. The kit's pure files are also compiled and tested here on Linux with a local Swift 6 toolchain (Task 0), so each kit task gets its failing and passing run before CI. The app's SwiftUI and AVFoundation code is proven by CI's `make -C ios build` only. CI runs on the PR (`ios.yml`, `macos-15`).

## Global constraints

- Copy, verbatim from the spec:
  - Home row: `Talk to the stoker`
  - Needs you line: `A session needs you`
  - Fallback answer: `I can tell you who waits, your limits and your sessions. Orders come next.`
  - No machine: `I can't reach your machines right now.`
  - No on-device speech: `Talking to the stoker needs iOS 26. It listens on the iPhone only.`
  - Denied: `Allow the microphone and speech in Settings to talk to the stoker.`
- The microphone runs only between press and release. Every exit path (release, cancel, background, error) stops the audio engine and ends the recognition request.
- `SFSpeechAudioBufferRecognitionRequest.requiresOnDeviceRecognition = true`, always. No fallback to server recognition.
- The kit stays pure: no UIKit, SwiftUI, AVFoundation or Speech in `MatchbloxKit`.
- The belt's `HeadLayer`, `HeadDriver` and `HeadFeel` do not change.
- Public repo: no private names, hosts or paths in any file, commit or PR text. Grep the staged diff against the deny-list before each commit.

## File map

- `design/0022-stoker-voice.md` (create) — the spec.
- `design/0023-stoker-voice-plan.md` (create) — this plan.
- `DESIGN.md` (change) — §4 names the stoker's head; §9 lists the Stoker row on home.
- `ios/MatchbloxKit/Sources/MatchbloxKit/StokerFace.swift` (create) — the four states, their transitions and the haptic of each transition.
- `ios/MatchbloxKit/Sources/MatchbloxKit/StokerFlame.swift` (create) — the motion numbers: base flame size, breath scale and period per state, and the word pulse while speaking.
- `ios/MatchbloxKit/Sources/MatchbloxKit/StokerAnswer.swift` (create) — turns a heard question and the live `PhoneState`s into the spoken answer.
- `ios/MatchbloxKit/Sources/MatchbloxKit/StokerListen.swift` (create) — decides whether the stoker may listen: permissions and on-device support.
- `ios/MatchbloxKit/Sources/MatchbloxKit/Opening.swift` (change) — `Route.stoker`.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/StokerFaceTests.swift`, `StokerFlameTests.swift`, `StokerAnswerTests.swift`, `StokerListenTests.swift` (create) — their tests.
- `ios/Shared/StokerHead.swift` (create) — the SwiftUI head: two pictures and one motion per state.
- `ios/Shared/Stoker.xcassets` (create) — `stoker-sphere` and `stoker-flame`, PNG at 1x, 2x, 3x.
- `design/stoker/sphere.svg`, `design/stoker/flame.svg` (create) — the sources the two pictures are baked from.
- `ios/Matchblox/StokerVoice.swift` (create) — microphone, on-device recognition, the system voice; publishes the face, the heard line and the answer.
- `ios/Matchblox/StokerView.swift` (create) — the Stoker screen: head, hold gesture, lines, the Settings button.
- `ios/Matchblox/HostsView.swift` (change) — the `Talk to the stoker` row.
- `ios/Matchblox/MatchbloxApp.swift` (change) — routes `.stoker` to `StokerView`.
- `ios/project.yml` (change) — iOS `NSMicrophoneUsageDescription` and `NSSpeechRecognitionUsageDescription`; `Shared/StokerHead.swift` and `Shared/Stoker.xcassets` in the iOS target.
- `docs/stoker.md`, `docs/phone.md`, `docs/privacy.md` (change) — how to talk to the stoker; the microphone and speech stay on the phone.
- `CHANGELOG.md` (change) — one line under `## [Unreleased]`.

## Tasks

### Task 0: a local Swift toolchain for the kit's new files

- **Files:** none in the repo.
- **Do:** install Swift 6 for Linux under `~/.local` with `swiftly` (no root). Add a scratch script (outside the repo) that compiles the new `Stoker*.swift` kit files and their tests with `swiftc` and runs them. The new files import only Foundation, so they build on Linux; the rest of the kit (Network, NIO, UserNotifications) does not and is not compiled.
- **Run:** `swift --version` → prints `Swift version 6.x`.
- **Done when:** the scratch script compiles an empty test and prints `0 failures`.
- **Commit:** none.

### Task 1: DESIGN.md names the stoker's head

- **Files:** `DESIGN.md`, `design/0022-stoker-voice.md`, `design/0023-stoker-voice-plan.md`.
- **Test first:** a search. `rg -n "stoker's head" DESIGN.md` → no match before.
- **Do:**
  - §4 rule 6 gains: "The stoker's voice has one face: the match head, a dark sphere with one flame inside (design/0022). It stands for the stoker, never for a session, and appears only on the Stoker screen."
  - §4 gains the four-state table from the spec, under "The stoker's head".
  - §9 lists `Talk to the stoker` as a home row.
- **Run:** the same search → matches in §4 and §9.
- **Done when:** both matches exist, and §4 rule 2 ("A match means one agent session") still reads as before.
- **Commit:** `docs: the stoker's head is its own face, never a session's match (#692)`

### Task 2: the four states and their haptics

- **Files:** `StokerFace.swift`, `StokerFaceTests.swift`.
- **Test first:**
  - `testPressListensAndTicks`: from `.rest`, `press()` → `.listen`, feel `.tick`.
  - `testReleaseWithWordsWorks`: from `.listen`, `release(heard: "who waits")` → `.work`, feel `.none`.
  - `testReleaseWithNoWordsRestsQuietly`: `release(heard: "  ")` → `.rest`, no answer is asked for.
  - `testAnswerSpeaksThenRests`: `.work` → `answered` → `.speak`; `spoke` → `.rest`, feel `.pulse`.
  - `testPressWhileSpeakingCutsIn`: `.speak` → `press()` → `.listen` (the voice stops, see Task 7).
  - `testNeedsYouNeverGrowsTheFlame`: with `needsYou = true`, the shown state in rest is `.rest`, the line is `A session needs you`, and the transition into needs-you feels `.twoTaps`.
- **Run:** the scratch script → fails: `cannot find 'StokerFace' in scope`. After → `6 tests, 0 failures`.
- **Do:** `public struct StokerFace` with `state: State` (`rest, listen, work, speak`), `needsYou: Bool`, mutating `press()`, `release(heard:) -> Bool` (true when an answer is wanted), `answered()`, `spoke()`, `cancel()`, and `feel(from:to:needsYouChanged:) -> Feel` (`none, tick, pulse, twoTaps`). `line: String?` gives `A session needs you` only at rest with `needsYou`.
- **Done when:** the six tests pass.
- **Commit:** `feat(pocket): the stoker's head has four states and a haptic for each (#692)`

### Task 3: one motion per state

- **Files:** `StokerFlame.swift`, `StokerFlameTests.swift`.
- **Test first:**
  - `testBaseSizes`: rest 0 (no flame), listen 0.5, work 0.72, speak 0.9.
  - `testOneMotionEach`: listen breathes 1.00→1.04 over 3.0 s; work 1.00→1.07 over 1.6 s; rest moves the ember only (0.55→1.0 over 4.2 s); speak has no loop.
  - `testWordPulseIsBounded`: `wordPulse(length: 0)` = 1.0, `wordPulse(length: 40)` ≤ 1.14, never below 1.0.
  - `testReduceMotionStopsEverything`: `motion(for:, reduceMotion: true)` returns no animation for every state; the base size stays.
- **Run:** scratch script → fails (`StokerFlame` missing); after → passes.
- **Do:** `public enum StokerFlame` with `size(_:)`, `motion(for:reduceMotion:) -> Motion?` (`Motion` = from, to, period, which part moves: flame or ember), and `wordPulse(length:)`: scale `1 + min(0.14, 0.02 + Double(length) * 0.004)`.
- **Done when:** the four tests pass. The numbers are the canvas's numbers.
- **Commit:** `feat(pocket): the flame moves once per state, and not at all with Reduce Motion (#692)`

### Task 4: answers from Pocket's live state

- **Files:** `StokerAnswer.swift`, `StokerAnswerTests.swift`.
- **Test first** (each builds `PhoneState` fixtures with the kit's existing initialisers):
  - `testWhoWaitsNamesTheWaiting`: two sessions with `asks` → `Two sessions wait for you: api-tests and release.`
  - `testWhoWaitsCapsAtThree`: five waiting → names three, then `and 2 more.`
  - `testNobodyWaits`: none waiting, one live machine → `Nobody waits for you.`
  - `testLimitsNameTheBusiestWindow`: meters 30 % week, 72 % 5h resetting 16:00 → `Your busiest window is the 5-hour one at 72 %. It resets at 16:00.` (time in the phone's locale and time zone).
  - `testSessionsCount`: 9 sessions on 3 hosts, 4 busy, 2 asking → `9 sessions on 3 machines. 4 work, 2 wait for you, 3 rest.`
  - `testNoMachineNeverInventsAZero`: empty state list → `I can't reach your machines right now.` for each of the three questions.
  - `testUnknownQuestion`: `what's the weather` → the fallback line.
  - `testHostileSessionName`: a session named with a newline, a control character and 300 characters → the spoken name has no control characters and is cut to 40 characters with `…`.
  - `testQuestionWordsMatchLoosely`: `who's waiting`, `does anyone need me`, `any waits` → the waits answer; `limits`, `how much is left`, `usage` → the limits answer.
- **Run:** scratch script → fails (`StokerAnswer` missing); after → passes.
- **Do:** `public enum StokerAnswer { public static func answer(to question: String, states: [PhoneState], now: Date, locale: Locale, timeZone: TimeZone) -> String }`. Pick the intent by keyword sets (waits, limits, sessions); else the fallback. Waiting = `session.asks || session.ask != nil`. Busiest window = highest `percent` over all `meters`, window names mapped `5h` → `5-hour`, `7d`/`week` → `weekly`. Names go through `spoken(_:)`: drop control characters, collapse spaces, cut at 40.
- **Done when:** the nine tests pass.
- **Commit:** `feat(pocket): the stoker answers who waits, your limits and your sessions from live state (#692)`

### Task 5: the stoker listens only on the device

- **Surface:** microphone and speech (personal data).
- **Files:** `StokerListen.swift`, `StokerListenTests.swift`.
- **Test first** (hostile input first):
  - `testNoOnDeviceSpeechRefusesToListen`: `decide(mic: .granted, speech: .granted, onDevice: false)` → `.refuse("Talking to the stoker needs iOS 26. It listens on the iPhone only.")`. It never returns `.listen` when `onDevice` is false, for every permission combination (looped).
  - `testDeniedShowsSettings`: mic `.denied` or speech `.denied` → `.settings("Allow the microphone and speech in Settings to talk to the stoker.")`.
  - `testUndecidedAsks`: either `.undetermined` → `.ask`.
  - `testAllGrantedListens`: both granted, on-device → `.listen`.
- **Run:** scratch script → fails; after → `4 tests, 0 failures`.
- **Do:** `public enum StokerListen { case listen, ask, settings(String), refuse(String); static func decide(mic:speech:onDevice:) }` with a kit-side `Permission` enum (`granted, denied, undetermined`), so the kit imports no Speech.
- **Done when:** the four tests pass, the loop included.
- **Commit:** `feat(pocket): the stoker listens only when speech stays on the iPhone (#692)`

### Task 6: the route

- **Files:** `Opening.swift`, `ios/MatchbloxKit/Tests/MatchbloxKitTests/OpeningTests.swift` (existing file if present; else add the test to the file that tests `Opening.first`).
- **Test first:** `testStokerIsNeverKeptAsTheOpeningPlace`: with last place `.stoker`, `Opening.first` returns `.needsYou`. A voice screen must not open by itself.
- **Run:** CI only (`Opening` pulls in kit types that need macOS) → fails to compile before (`.stoker` missing); passes after.
- **Do:** add `case stoker` to `Route`; make `LastPlace` skip it, as it does for screens that are not places.
- **Done when:** the test passes in CI's `swift test`.
- **Commit:** `feat(pocket): a route to the Stoker screen that never reopens by itself (#692)`

### Task 7: the pictures and the head

- **Files:** `design/stoker/sphere.svg`, `design/stoker/flame.svg`, `ios/Shared/Stoker.xcassets`, `ios/Shared/StokerHead.swift`, `ios/project.yml`.
- **Test first:** a check. `make -C ios build` in CI fails before only if the head references a missing asset; locally, `python3 -I` reads each PNG and asserts its size (300/600/900 px for the sphere, the same for the flame) and that the corner pixels are transparent.
- **Do:**
  - Bake both SVGs to PNG at 1x, 2x and 3x with headless Chrome (transparent background), as the canvas did.
  - `StokerHead(face: StokerFace, wordLength: Int, reduceMotion: Bool)`: the sphere picture; an ember radial glow whose opacity follows `StokerFlame.motion` at rest; the flame picture scaled by `StokerFlame.size` with one `withAnimation(.easeInOut.repeatForever)` breath; while speaking, `wordPulse` springs on each new word; the sphere picture again at 0.28 over the flame. `accessibilityLabel` names the state ("The stoker is listening").
  - `project.yml`: add `Shared/StokerHead.swift` and `Shared/Stoker.xcassets` to the iOS target, as `Shared/Match.swift` is listed.
- **Run:** the PNG check → passes; CI `make -C ios build` → passes.
- **Done when:** both pass.
- **Commit:** `feat(pocket): the stoker's head is two pictures and one motion (#692)`

### Task 8: the voice

- **Surface:** microphone and speech.
- **Files:** `ios/Matchblox/StokerVoice.swift`, `ios/project.yml`.
- **Test first:** no unit target exists for app code. The logic it calls is tested in Tasks 2, 4 and 5. The check here is a search plus the CI build:
  - `rg -n "requiresOnDeviceRecognition = true" ios/Matchblox/StokerVoice.swift` → one match.
  - `rg -n "requiresOnDeviceRecognition = false|supportsOnDeviceRecognition == false.*listen" ios/` → no match.
  - Every `audioEngine.start` has a matching `stopListening()` on release, cancel, `scenePhase != .active` and recognition error: `rg -c "stopListening\(\)"` ≥ 4.
- **Do:** `@MainActor @Observable final class StokerVoice`:
  - `face: StokerFace`, `heard: String`, `answer: String`, `wordLength: Int`, `blocked: StokerListen?`.
  - `press()`: `StokerListen.decide` first; `.listen` → `AVAudioSession` `.record` (`.measurement`), an `AVAudioEngine` input tap into an `SFSpeechAudioBufferRecognitionRequest` with `requiresOnDeviceRecognition = true` and `shouldReportPartialResults = true`; haptic via `Haptics`.
  - `release()`: `stopListening()`, then `StokerAnswer.answer` over the live states, then `AVSpeechSynthesizer` with the system voice; `speechSynthesizer(_:willSpeakRangeOfSpeechString:)` sets `wordLength`; `didFinish` → `spoke()`.
  - `press()` while speaking stops the synthesizer at once (`.immediate`).
  - Haptics: `.tick` → `Haptics.strike()`, `.pulse` → a soft `UIImpactFeedbackGenerator(.soft)`, `.twoTaps` → two `.rigid` impacts 120 ms apart.
  - `project.yml` iOS Info: `NSMicrophoneUsageDescription: "matchblox listens only while you hold the match. Speech stays on your iPhone."`, `NSSpeechRecognitionUsageDescription: "Your words become text on your iPhone, to ask the stoker. Nothing leaves the phone."`
- **Run:** the three searches → as stated; CI `make -C ios build` → passes.
- **Done when:** the searches and the CI build pass.
- **Commit:** `feat(pocket): hold the match to speak, and the stoker answers aloud (#692)`

### Task 9: the Stoker screen and the home row

- **Files:** `StokerView.swift`, `HostsView.swift`, `MatchbloxApp.swift`.
- **Test first:** a search plus CI. `rg -n "Talk to the stoker" ios/Matchblox/HostsView.swift` → no match before, one after; CI build passes.
- **Do:**
  - `StokerView(model: NeedsYouModel, onBack:)`: the head in the middle; a `DragGesture(minimumDistance: 0)` on it, `onChanged` first time → `press()`, `onEnded` → `release()`; the state word and hint under it; the heard line, then the answer; `blocked == .settings` shows its line and a `Open Settings` button (`UIApplication.openSettingsURLString`); `.refuse` shows its line only. `needsYou` comes from the model's sections (any waiting row).
  - `HostsView`: a region `STOKER` with the row `Talk to the stoker    ›`, shown when a real host is paired, like the Live Activity row; a new `onStoker` callback.
  - `MatchbloxApp`: `.stoker` → `StokerView` in both route switches (at the `.island` cases).
- **Run:** the search → one match; CI build → passes.
- **Done when:** both pass.
- **Commit:** `feat(pocket): a Stoker screen, opened from home (#692)`

### Task 10: docs and changelog

- **Files:** `docs/stoker.md`, `docs/phone.md`, `docs/privacy.md`, `CHANGELOG.md`.
- **Test first:** a search. `rg -n "microphone" docs/privacy.md` → no match before.
- **Do:**
  - `docs/stoker.md` and `docs/phone.md`: a section "Talk to the stoker": hold, ask, the three questions, what comes next.
  - `docs/privacy.md` "What stays on your device": the microphone runs only while you hold the match; speech becomes text on the iPhone; nothing is recorded or sent.
  - `CHANGELOG.md` under `## [Unreleased]` → `### Added`: `**Talk to the stoker.** Hold the match in Pocket, ask who waits, your limits or your sessions, and hear the answer. Speech stays on your iPhone.`
- **Run:** the search → matches after. `mkdocs build --strict` if the repo's docs job runs it.
- **Done when:** the search matches and the docs build passes.
- **Commit:** `docs: talk to the stoker in Pocket, and the microphone stays on the phone (#692)`

### Task 11: review

- **Do:** load `builder:review` on the branch, with this plan, the spec and the test command. The security pass covers the microphone and speech surface.
- **Done when:** no open Critical or Important finding, and CI's iOS job is green on the PR.

## Lens findings

- **Engineering:** app code has no unit target, so every decision that can be wrong lives in the kit (Tasks 2–5) and is tested twice (Linux locally, macOS in CI). The app files only wire those decisions to Apple frameworks. Changed: added Task 5 so the on-device rule is a tested decision, not a line buried in the app.
- **Engineering:** `Opening.swift` compiles only on macOS (kit dependencies), so Task 6 is proven in CI only. No change, because the test is small and the route is one case.
- **Design:** a voice screen that reopened on launch would start a microphone flow by surprise. Changed: Task 6's test keeps `.stoker` out of the kept place.
- **Design:** the needs-you signal must not reuse the flame (a bigger flame reads as alarm and as "more work"). Task 2's `testNeedsYouNeverGrowsTheFlame` holds it.
- **Design:** every blocked state names its fix: denied → Settings button; no on-device speech → one honest line (there is no in-app fix; Apple decides which phones do it). No change.
- **Architecture:** no new API, no server change, no data store. The answer reads the `PhoneState` the phone already streams. No change.
- **Privacy:** the PR adds the first microphone use on iOS. Changed: Task 8 adds the two usage strings and Task 10 updates the privacy policy in the same PR, because App Review reads both.

## Spec check

| Spec line | Task |
|---|---|
| 1. Home row opens the Stoker screen | Task 9: the Stoker screen and the home row; Task 6: the route |
| 2. Hold to listen, release sends, mic off when the finger is up | Task 2 (press/release), Task 8 (stopListening on every exit) |
| 3. Four states, one motion each, still with Reduce Motion | Task 3: one motion per state; Task 7: the head |
| 4. Needs you = ember + line + two taps | Task 2: `testNeedsYouNeverGrowsTheFlame` |
| 5. Three questions from live state; the honest line otherwise | Task 4: answers from Pocket's live state |
| 6. No machine → the line, never a zero | Task 4: `testNoMachineNeverInventsAZero` |
| 7. On-device recognition only | Task 5 (decision), Task 8 (`requiresOnDeviceRecognition = true`) |
| 8. Denied permission → line + Settings button | Task 5 (decision), Task 9 (button) |
| 9. DESIGN.md names the stoker's head | Task 1 |
| Not in this: no orders, belt unchanged, no Mac or CarPlay screen | Global constraints (belt untouched); no task adds an order path or a Mac/CarPlay view |

## Cold read

Not cold-read yet: this plan goes to the owner first. Run before the gate if the owner changes it.

## Calls

- Answers come from live state instead of a stub, because a stub is a dead end on a released app.
- The kit's new files are tested on Linux with a local toolchain, because the only other proof is a CI round trip per task.
- The pictures are baked PNG at 1x–3x in an asset catalog, not WebP, because asset catalogs thin PNG per device.

## Changes during build

- Task 2: each `StokerFace` method returns its own `Feel` (and `release` returns `Release(wantsAnswer:feel:)`), and `setNeedsYou(_:)` returns `.twoTaps` only when a session starts to wait. This replaces the separate `feel(from:to:needsYouChanged:)`, because one call per event cannot drift from the state it changes. Added `testCancelStopsListeningWithoutAnAnswer` for `cancel()`.
- Task 4: "waits for you" reads the desk's own group (`NEEDS YOU`, `DeskList.needsYou`), and falls back to `asks || ask != nil` only for an older desk that sends no group, because the desk already owns that fact. Sessions listed by two links count once (host + key). Limits read every machine's meters (`PhoneState.meters` and each `PhoneHost.meters`); the server names the windows `5h` and `wk`. A desk with no meters says `Your machines report no limits right now.`, because a missing number must not read as a zero. Added `testOneWaits`, `testAnOlderDeskStillCountsAnAsk`, `testTheSameSessionFromTwoLinksCountsOnce`, `testLimitsReadEveryMachine`, `testNoMeterIsNotAZero` and `testOneSessionOneMachine`.
- Task 6 runs after Task 8, with Task 9: a new `Route` case breaks the app's exhaustive switches (`MatchbloxApp.swift`, `Router.swift`) until `StokerView` exists, so the route lands with the screen and every commit builds. `LastPlace.remember` already ignores routes it does not keep, so `.stoker` is never the opening place by construction; the test still proves it.
- Task 7: the filters in `design/stoker/sphere.svg` render differently per pixel density (3x lost the shading, 1x was glossy). All three scales come from the 2x bake, the density the canvas was approved at: 3x by Lanczos upscale, 1x by downscale. Motion is drawn from the clock (`TimelineView`, 30 fps cap), as DESIGN.md §4 rule 4 asks, instead of `withAnimation(.repeatForever)`.
- Task 8: Pocket listens with the Mac's on-device transcriber (`Listening`, `SpeechAnalyzer` + `SpeechTranscriber`), moved from `MatchbloxMac/MacVoice.swift` to `ios/Shared/Listening.swift` and compiled by both apps, instead of a second listener on `SFSpeechRecognizer`. One way to turn speech into text, and that way never uses the network. It needs iOS 26, so `StokerListen`'s refusal reads `Talking to the stoker needs iOS 26. It listens on the iPhone only.` (spec and test changed with it). `VoiceError` names the device (`Mac` or `iPhone`). The Task 8 checks become: no `SFSpeechAudioBufferRecognitionRequest` or `recognitionTask` anywhere in `ios/` (no recognizer that can use a server), and `stopListening()` on press, release, cancel and failure. A start failure shows `The microphone didn't start: <why>.` (new copy, so a failed hold is not silent). The two new haptics live in `Haptics` (`soft()`, `twoTaps()`).
- Tasks 6 and 9 land in one commit (the route alone breaks the app's switches). The Stoker screen opens as a layer over a live console or session, like the Live Activity screen, so `‹` finds them as they were (`Router.Layer.stoker`, `testTheStokerOpensOverASessionAndBackFindsIt`); from home alone it is a route of its own. `StokerAnswer.someoneWaits(in:)` (tested) drives the needs-you line with the same rule as the answer. The screen reads only links whose phase is `.live`: a dropped link's last state is not counted.
- Review fixes: the hold is a `@GestureState`, which resets when the system cancels a touch, so its change releases and the microphone never outlives the finger (`onEnded` does not run on a cancelled gesture). `Listening.recorded` says whether the microphone ran; a hold that ended while the speech model still got ready shows `The speech model is getting ready. Hold the match again in a moment.` instead of going quiet. A second review round: only a hold that had to fetch the model says so (`Listening.downloading`); a tap too short to reach the microphone says `Hold the match while you talk, then let go.` The end of an answer drops the audio session only when the face went from speak to rest, so a hold that began in the same instant keeps it.
