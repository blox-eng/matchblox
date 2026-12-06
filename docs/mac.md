# The Mac

The Mac app is the console in a native window: the same list, the same
order, every machine. Hold a key and speak, and your words go to the
session you selected. It is in private testing on TestFlight for now.

```
 ┌───────────────────────┬──────────────────────────────────────┐
 │ NEEDS YOU 2           │                                      │
 │ ● api-fix   desk      │   the selected session's own pane;   │
 │ ● docs      build-box │   your keys go to the agent          │
 │ WORKING 3             │                                      │
 │ QUIET 4 · HELD 1      ├──────────────────────────────────────┤
 │                       │ 🎙 Hold ⌥Space to speak to api-fix    │
 └───────────────────────┴──────────────────────────────────────┘
```

## Pair

The Mac pairs like [the phone](phone.md): on the machine, run
`matchblox pair` and paste its link into the app. Pair with your desk, and
the window shows the sessions of every machine the desk reaches.

The Mac can also pair with itself, when its own sessions run on it. It
reaches itself over SSH, so turn on **Remote Login** first: System
Settings › General › Sharing. The pairing screen says so when the link
names this Mac.

## The list

- The groups are the console's: `NEEDS YOU`, `WORKING`, `QUIET` and
  `HELD`, in the desk's order. An empty group shows nothing.
- With more than one machine, a chip picks one machine or all.
- ↑ and ↓ move the selection. The selected session opens on the right.
- A session that asks a question shows its options. **Open session**
  opens its pane.

## Voice

Hold **⌥Space** while the window is in front, speak, and let go. Your
words show in the line under the pane, and nothing is sent yet.

- **Return** types the words into the selected session and presses
  Return for it.
- **Esc** drops them.
- Another selection drops them too, so words never reach a session you
  did not speak to.
- Line breaks and control keys in the words become spaces: speech never
  presses a key by itself.

Speech turns into text on your Mac. The first use may download Apple's
speech model for your language; after that, voice works offline.

The first hold asks for the microphone and for speech recognition. If you
said no, the line names the fix: System Settings › Privacy & Security ›
Microphone and Speech Recognition, then turn on matchblox.
