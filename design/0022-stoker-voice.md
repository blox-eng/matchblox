# #692 (part 1 of #682): Hold the match and talk to the stoker on the iPhone

Design canvas (approved 2026-12-11): the match head with one flame inside, four states, one motion each.

## Who, and the moment

The builder is away from the keyboard: in the kitchen, on a walk, with full hands. Agent sessions run on the machines at home. The builder wants to know one thing fast: does anybody wait for me, and how much of my limits is left? Today this needs the phone, a thumb and reading.

This part gives Pocket a face and a voice for the stoker. The builder holds the match, asks, lets go, and hears a short answer. The answer comes from what Pocket already knows. Orders, the Mac and the car come in later parts of #682.

## What the builder sees and does

### The match

The match sits at the bottom of **Needs you**, the list Pocket opens to: a small match head (64 pt), a dark, matte sphere with a flame inside it. Holding it raises a panel over the list with the larger head (140 pt), the state word, what was heard and the answer. A tap on the panel at rest closes it. (Until 2026-12-13 this was its own screen behind a row on the settings home.)

| State | What the head shows | Haptic |
|---|---|---|
| At rest | A dim ember glows slowly. | one soft pulse when it comes back to rest |
| Listening | A small flame breathes slowly. | a sharp tick when the hold starts |
| Working | A steady flame pulses. | none |
| Speaking | The flame moves with each spoken word. | none |

- Each state has exactly one motion. With Reduce Motion on, nothing moves; the state still shows by the flame's size.
- **A session needs you** is not a bigger flame. The head stays at rest and the phone taps twice. The list above the match already names the session, so no line repeats it.
- The sphere and the flame are two pictures. No live lighting runs on the phone.

### Ask

- Hold the match. The microphone is on only while the finger is down. Lift the finger to send.
- What the builder said shows as one line under the head. Then the stoker answers in one or two spoken sentences, with the same words on the screen.
- The stoker answers three questions from what Pocket already shows:
  - **Who waits?** "Two sessions wait for you: api-tests and release." Over three, it names three and says how many more.
  - **My limits?** "Your busiest window is the 5-hour one at 72 %. It resets at 16:00."
  - **How are my sessions?** "9 sessions on 3 machines. 4 work, 2 wait for you, 3 rest."
- Any other question gets: `I can tell you who waits, your limits and your sessions. Orders come next.`
- A hold with no words returns to rest and says nothing.
- With no machine reachable, the stoker says `I can't reach your machines right now.` It never answers with a zero it does not know.

### Privacy

- Speech becomes text on the iPhone, with the same on-device transcriber as the Mac's voice key. It needs iOS 26; on an older iOS the stoker says `Talking to the stoker needs iOS 26. It listens on the iPhone only.` and does not listen. Audio never leaves the phone.
- The answer speaks with the system voice.
- The first hold asks for the microphone and speech permissions. A denial shows `Allow the microphone and speech in Settings to talk to the stoker.` with a button that opens Settings.

## Not in this

- No orders. The server refuses orders that come from a phone (`phoneOnlyPicks`); opening that path is the next part of #682.
- No change to the belt's scroll wheel. It keeps its own head for now (the owner, 2026-12-11: "Separate wheels for MVP").
- No Mac and no CarPlay screen. The head is written so the Mac can use it later.
- No always-on microphone, no wake word, no cloud speech.

## Done when

1. Needs you has the match at its bottom; holding it opens the panel over the list. Settings has no Stoker row.
2. Holding the match starts listening; letting go sends what was heard. The microphone is off whenever the finger is up.
3. The head shows the four states with one motion each, and is still with Reduce Motion.
4. "A session needs you" shows as the ember, the line and two taps, never as a bigger flame.
5. The three questions get answers built from Pocket's live state; any other question gets the honest line.
6. No reachable machine gives `I can't reach your machines right now.`, never a zero.
7. Speech recognition runs on the device only; when it can't, the stoker says so and does not listen.
8. A denied permission shows the line and the Settings button.
9. DESIGN.md names the stoker's head, so "a match means one session" stays true.

## Rulings

- 2026-12-11: spec approved. Decided by: owner.
- 2026-12-11: one issue covers this part, written neutrally. Decided by: owner.
- 2026-12-11: the belt's scroll wheel keeps its own head for this part. Decided by: owner.
- 2026-12-11: answers come from Pocket's live state, not a stub, because the phone can't send orders yet and a stub would be a dead end. Decided by: builder agent, as a call.
- 2026-12-13: the match moves from its own screen (behind a settings row) to a bottom dock on Needs you, because asking took three steps and the answer is fastest one hold from the list. Decided by: owner, after using 0.9.34.
- 2026-12-13: the dock drops the `A session needs you` line and keeps the two taps, because the list above already names the session. Decided by: builder agent, as a call.
