# The console as a native Mac window, with voice into a session

Issue: #250. Status: approved by the owner, 2026-12-06.

## Intent

The owner works at a Mac. Today the console (the TUI) runs in a terminal,
and Pocket runs on the phone. The first Mac app is the console as a native
window: the same list, the same order, as simple as Pocket. The one thing it
adds is voice: hold a key, speak, and the words go to the session or match
you have selected.

The why, in the owner's words: "same as my TUI for my mvp, simple as
matchblox pocket", with voice "speech to text into the match or session" as
the main benefit "on top of being a non terminal app".

## What the person sees

```
┌ matchblox ───────────────────────────── [all · desk · build-box] ┐
│ NEEDS YOU 3          │                                           │
│ ● api-fix   desk     │   (the selected session's pane, live;     │
│ ● question  build-box│    keys go to the agent)                  │
│ WORKING 4            │                                           │
│ ● review    build-box│                                           │
│ QUIET 2  ·  HELD 1   │  ─────────────────────────────────────── │
│                      │  🎙 hold ⌥Space to speak into api-fix     │
└──────────────────────┴───────────────────────────────────────────┘
```

- **The list** is the desk's one list: NEEDS YOU, WORKING, QUIET, HELD, in
  the console's order, every machine the desk reaches. A chip picks one
  machine or all. An empty group draws nothing.
- **A click** on a row that asks something shows its answer controls (the
  same options Pocket shows). A click on any other row opens its pane on the
  right. Keys typed in the pane go to the agent.
- **Voice:** hold the voice key, speak, release. The words show in the
  voice line at the bottom, under the pane. Enter types them into the
  selected session's input and presses Enter; Esc drops them. For a selected
  match that asks, the words fill the answer's text field instead. No
  spoken word reaches an agent before the person's Enter, so a word can
  never pick a menu option by itself.
- While recording, the bottom line shows that it listens and to which
  session. When speech is off or not allowed, the line says why and how to
  turn it on (System Settings › Privacy › Microphone / Speech Recognition).

## Goals

- The console's list and behaviour, in a native window, on the owner's Mac.
- Voice into the selected session or match, on-device, no network.
- Light: starts in under 1 s; under 100 MB of memory with 40 sessions
  (measure both).

## Non-goals (version 1)

- No menu-bar item, no Dock badge, no notifications. They come after v1.
- No new console or service features beyond what the app needs to read.
- No spoken replies, no conversation mode, no wake word.
- No Mac App Store or Developer ID release yet. The owner installs builds
  from **TestFlight for Mac** until they decide they like it (owner,
  2026-12-06).
- No Mac without a local service: viewing a remote desk by pairing, as
  Pocket does, comes after v1.
- No Windows or Linux app. No Mac Catalyst.

## Anti-goals (failure even if it works)

- Voice sends text the person did not see: spoken words reach the agent
  without the person's Enter.
- Speech leaves the Mac: any transcription over the network.
- The app computes its own groups or order, and so drifts from the console.
- Two chat surfaces for one session on one screen.
- It feels like an iPhone app on a Mac: touch-sized controls, no keyboard
  path for list moves, select and answer.

## Constraints

- Native SwiftUI, AppKit where SwiftUI falls short (the terminal view).
- Reuse `MatchbloxKit` (it already declares macOS 14) and SwiftTerm.
- **The Mac is a host, like any machine that runs the console** (owner,
  2026-12-06: "its either a host itself or it can also connect to other
  devices, like any tui matchblox"). The app talks only to the matchblox
  service on the same Mac, over its local socket
  (`internal/transport/socket.go`), with no pairing. That service already
  dials the other machines and relays their sessions, as it does for the
  console, so the app shows them too. The app never dials another machine.
- All data comes from that service, by the messages Pocket already reads
  (the one list, panes, answers). The service today serves them only to a
  paired phone (`internal/service/panes.go`, `phoneanswer.go`); the plan
  adds a local-app client kind that the service trusts like the console
  (same user, local socket). It gets no pushes and no device entry.
- With no service running on the Mac, the window says so and names the
  fix (install matchblox and run `matchblox setup`), never an empty list.
- Speech: Apple's on-device speech framework, macOS 26 (owner's call by
  accepting the recommendation, 2026-12-06). The app's minimum is therefore
  macOS 26.
- This Linux host cannot build macOS: CI's macOS runner builds the app,
  runs the tests that need no microphone, and uploads to TestFlight with
  the same App Store Connect setup as the iPhone app. Voice is tested by
  the owner on their Mac. If no macOS 26 runner exists, CI builds with the
  macOS 26 SDK and runs the speech-free tests only (builder's call).
- Public repo: no private names in code, fixtures or docs.

## Approaches

| Way | Trade-off | Decision |
|---|---|---|
| Native Mac target (SwiftUI + AppKit) in `ios/project.yml`, reusing MatchbloxKit | Feels like a Mac app; new screens to write | **Picked by the owner, 2026-12-06** |
| Mac Catalyst of Pocket | Fastest; feels like an iPad app, odd keyboard | Rejected: works against #250's "native" |
| Menu-bar item first | Smallest; no pane, no voice target | Rejected: the owner wants the console first |

Voice engine:

| Way | Trade-off | Decision |
|---|---|---|
| Apple on-device speech (macOS 26) | No model to ship, light, instant; macOS 26 only | **Picked** (recommendation accepted) |
| WhisperKit (the engine of the Hex app) | Slightly better on jargon; ~100 MB+ model in memory breaks the target | Rejected for v1 |
| Rely on the Hex app pasting into a text field | No code; needs a focused field, no session targeting | Works anyway as a fallback; not the feature |

## Left to the builder

- The voice key. Recommendation: hold ⌥Space; the person can change it.
- Which Pocket view code moves into MatchbloxKit to be shared, and which the
  Mac rewrites.
- Window size, split ratio, fonts: follow the console's look (`DESIGN.md`).
- Keyboard map for the list: follow the console's keys.

## Calls made while writing (check these)

- Voice shows a one-line preview and waits for Enter (reviewer's menu-key
  risk). It is a preview of dictation, not a second chat surface.
- The Mac gets its own local client kind in the service, not a fake phone.
- CI tests exclude voice; the owner tests voice on the Mac.

## Done when

- On the owner's Mac, with matchblox running there, the window lists the
  same sessions in the same groups and order as `matchblox` in a terminal
  beside it, including the other machines that service reaches.
- With the service stopped, the window says so and names the fix.
- A click on a waiting row answers it; the console shows it answered.
- A click on another row shows its live pane; typing reaches the agent.
- Holding the voice key and saying "run the tests" shows "run the tests" in
  the voice line; Enter sends it to the selected session; Esc drops it.
- The app installs from TestFlight on the Mac.
- With the network off, voice still works.
- Start time and memory with 40 sessions are measured and written in the PR.
