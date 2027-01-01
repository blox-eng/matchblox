# The Mac

The Mac app is the console in a native window: the same list, the same
order, every machine. Tap a key and speak, and your words go into the
prompt of the session you selected. It is in private testing on
TestFlight for now.

```
 ┌───────────────────────┬──────────────────────────────────────┐
 │ NEEDS YOU 2           │                                      │
 │ ● api-fix   desk      │   the selected session's own pane;   │
 │ ● docs      build-box │   your keys go to the agent          │
 │ WORKING 3             │                                      │
 │ QUIET 4               │                                      │
 │ HELD 1                │   ( Listening…  ⌥Space to stop )     │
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
  `HELD`, in the desk's order: the sessions you use most first. An empty
  group shows nothing.
- While the pointer is over the list, or you move the selection, its rows
  keep their places. They slide to the new order five seconds later.
- With more than one machine, a chip picks one machine or all.
- ↑ and ↓ move the selection. The selected session opens on the right.
- **⌘F** searches the sessions by name, repo, machine, agent or chain, and
  those in `SHIP` by pull request (`#214`). Each word you type must match.
- Right-click a session to **Hold** it, **Snooze** it or **Kill** it.
  A held session waits quietly in `HELD` at the bottom, also when it
  asks; **Let go** brings it back. Kill asks first.
- A session that asks a question shows its options. **Open session**
  opens its pane.

## Voice

The pane is the one place you type. Voice types there too.

Tap **⌥Space** while the window is in front, speak, and tap it again.
Your words go into the selected session's prompt, as if you typed them.
Nothing presses Return: read them, change them, and send them yourself.

- **Esc** while you speak drops the words.
- Another selection drops them too, so words never reach a session you
  did not speak to.
- A session that asks a question gets no words. The line under the pane
  says so: answer it first, then speak.
- Line breaks and control keys in the words become spaces: speech never
  presses a key by itself.

Speech turns into text on your Mac. The first use may download Apple's
speech model for your language; after that, voice works offline.

The first tap asks for the microphone and for speech recognition. If you
said no, the line names the fix: System Settings › Privacy & Security ›
Microphone and Speech Recognition, then turn on matchblox.
