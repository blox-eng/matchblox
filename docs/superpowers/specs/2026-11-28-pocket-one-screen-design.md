# The owner sees which agent needs them and answers it from the phone in one look

Pocket draws its session list today as the matchblox console inside a terminal (`ios/Matchblox/ConsoleView.swift`, `matchblox console` over SSH, drawn by SwiftTerm). This spec makes Pocket's first screen a native iOS view: the agents that need the owner, as notifications piled by chain, a sheet to answer, and a sidebar. A session's own pane stays a real terminal with the belt, as today.

## Who, and the moment

The owner, away from the desk, phone in one hand. 8 to 15 agents run in tmux on 2 or more computers. A buzz says an agent waits. They want to see which agent, what it asks, and answer it, in a few seconds and with one thumb. Then they put the phone away.

Evidence: the owner, 2026-11-28: "the smoothness of a native list of sessions vs the current terminal way, we can keep the sessions own wrapper directly shown in terminal but the list and others is something worth exploring to have a native parity ui native to ios? like the home screen?", "i want a sidebar in the app", and on the notification view: "it should be just like notification center with clear all, grouped by chain". Home (`MatchTray.swift`, `MatchBox.swift`) is already native.

## Why it matters

- Today an answer from the phone is: open the console, find the row in a 40-column list, open the pane, read it, type the digit. Estimated: 4 to 6 taps and 10 to 20 seconds per answer.
- The console list is a terminal grid at phone width. It scrolls by cells, has no inertia, no haptics and no Dynamic Type. Native home already shows how much smoother the rest of Pocket is.
- The structured facts already exist on the host. The service stream (`matchblox serve --stdio`, `internal/proto`) sends every session, its said line, its wait and the plan limits. Pocket never reads it; it reads the drawn cells instead.

## The experience

### One screen: "Needs you"

This is Pocket's first screen. Home's computers and usage move into the sidebar. A session is a **card** when it asks a question (`ask` with options), shows an approval menu (`permits`), or finished a turn the owner has not seen on this phone. A finished turn counts as seen when its session is opened; a cleared turn stays away until a newer turn; a snoozed card comes back after 15 minutes; the phone keeps that mark, the host does not.

```
 ☰  Needs you · 5      ● desk ● build-box
 [Chain] Repo  Computer                ✕
 pocket-native ②                       ✕
 ╭─────────────────────────────────────╮②
 │ ✻ MATCHBLOX · DESK              now │
 │ ios-native-list              [Asks] │
 │ How should the native list be fed?  │
 ╰─────────────────────────────────────╯
  ╰───────────────────────────────────╯
 No chain ①                            ✕
 ╭─────────────────────────────────────╮
 │ ❋ SITE · BUILD-BOX            4 min │
 │ docs-site                    [Done] │
 ╰─────────────────────────────────────╯
 Other sessions ④
 │ billing-fix · Working               │
                   ●   ← the match head
```

- The header says `Needs you · N` and shows each computer with a live, connecting or out-of-reach dot.
- **A card** looks like an iPhone notification: a rounded card on a blurred material, a header line (agent mark, repo · computer, age), the session name with its state chip (`Asks`, `Allow?`, `Done`), and two lines of the question or the said line.
- **Groups.** The cards sit in groups. A switch under the header groups them by **Chain** (always the default), **Repo** or **Computer**. A session in no chain goes under `No chain`. The group header shows the name and the count.
- **A pile.** A group with two or more cards is a real pile, as on the iPhone: the newest card on top, the next two tucked under it (each 11 pt lower and 5.5% narrower, their text hidden), and a count badge on the top card's corner. Cards past the third stay hidden in the pile. A tap on the pile slides the cards apart into a column, one after another; `Show less` slides them back under the top card.
- **Other sessions.** Under the groups, one line per session that is not a card: working, idle, held, out of limit, failed, snoozed (`Snoozed until 9:56`) and cleared, each with its state word. Every session the console lists is either a card or in `Other sessions`. A tap opens its session.
- **Empty.** With no cards, the screen says `Nothing needs you` and how many sessions work, with `Other sessions` below.

### The sheet: answer in two taps

- **A tap on a card** raises a sheet to about half the screen. It shows the card's header, the question or said line, the last lines of output, and **Open session ▸**.
- For a question, the sheet lists the options. The first tap on an option marks it and says `tap again to send`; a second tap on the same option sends it, with a firm haptic, and the card leaves its pile. A tap on another option moves the mark. This matches the desk, where the same digit twice sends.
- For an approval, the sheet has no answer buttons. It says `Approvals are answered in the session, where the full command shows.`
- For a finished turn, the sheet shows what the session said.
- A swipe down on the sheet, or a tap outside it, closes it and leaves the owner on the same card.
- **Open session ▸** slides the session's terminal pane up with the belt. This is today's `matchblox console --open <n>` view. `‹` returns to the screen.

### Swipes

- **Swipe left on a card** works like an iPhone notification: the card slides aside and shows **Snooze**, **Answer** (**Open** on a finished turn) and **Clear**, with a light haptic. A tap on the card closes them.
  - **Snooze** hides the card for 15 minutes. The session shows under `Other sessions` as `Snoozed until 9:56`, then comes back as a card.
  - **Answer** opens the card's sheet. **Open** opens the session.
  - **Clear** removes the card.
- **Swipe left on a folded pile** shows **Snooze**, **Show** and **Clear** for the whole group. **Show** opens the pile.
- **A long swipe left** (past 290 pt) clears in one move, with a firm haptic.
- **Swipe right** does nothing. No swipe means yes or no.
- **Clear.** `✕` on a group header turns into `Clear`; a second tap clears the group. `✕` beside the switch turns into `Clear all`; a second tap clears every card. Cleared cards slide out one after another, and a toast says `Cleared 3. Nothing was answered.`
- Clearing and snoozing never answer and never type a key. A cleared session comes back as a card when it asks something new or finishes another turn.

### The match head

The head stays at the bottom of the screen, as the one-thumb control.

- **Push** it up or down: a highlight steps from stop to stop, with a soft haptic per step. A folded pile is one stop; an open pile is one stop per card; each line of `Other sessions` is a stop. The list scrolls to keep the highlight in view.
- **Tap**: opens the highlighted card's sheet, or the highlighted pile.
- **Hold** (0.5 s): opens the highlighted session's pane, with a firm haptic.

### A new ask

A new card that arrives while Pocket is open drops in from the top as a banner with a firm haptic, waits 1.5 s, then lands on top of its group's pile.

### The sidebar

`☰`, or a swipe in from the left edge, slides the screen right (78% across, scaled to 94%) and shows:

- **Computers**: each paired computer, live, connecting or out of reach, with the last time it was seen.
- **Spaces**: the repos, with the count of sessions in each. The host sends each session's repo name (the base name of its git top level), never its folder path. A tap filters the screen.
- **Chains**: each chain and its count of sessions.
- **Usage**: each account's meters, as home shows them.
- **Pocket**: the head and belt settings, and pair a computer (both exist today).

### Look and motion

- Colours are Pocket's tokens (`ios/Matchblox/Tokens.swift`): night background, warm text, the accent on the highlight and marks. No new colours.
- Cards are flat: hairline edge, blurred material, no texture. Only the match head has depth.
- Motion: piles open and close on a spring (response 0.5, damping 0.85), with the cards 30 ms apart. Sheets open in 0.35 s. A swipe commits past 60 pt (actions) or 290 pt (clear).
- While the owner scrolls, a card that slides under the switch shrinks (to 93%) and fades, and a soft haptic marks each one that passes the top.
- Reduce Motion: every move is a 0.2 s ease, with no stagger or shrink. The haptics stay.
- Haptics, through `sensoryFeedback`: light on opening a sheet or pile, on a swipe's commit point, and on marking an option; soft on each head step and each card that scrolls past; firm on a send, a clear, a head hold and a new ask's banner.
- Every tap target is 44 pt or more. Dynamic Type sizes the text.

### When it goes wrong

| Situation | What the owner sees | The fix |
|---|---|---|
| A computer sleeps or the stream drops | For 20 s nothing changes but the word `connecting`. Then its dot turns grey; its cards stay, dimmed, with `Can't reach desk yet · seen 4 min ago`. A send is refused before it leaves the phone. | Pocket tries again as the console does (1, 2, 4, 8, then every 10 s) while it is open; the line goes when the stream is back. |
| The host key changed, the key is refused, or the computer was never reached | The feed stops with the console's words and the fix, such as `desk has a new host key. Run matchblox pair on desk again.`, and `Try again`. | The owner pairs again or fixes the address in the console, then taps `Try again`. |
| The question is gone before the send lands | The sheet says `This question is gone. ios-native-list now says: …` and nothing is typed. | The owner reads the new card, or opens the session. |
| The pane hides the question (scrolled, copy mode) | The sheet says `The pane does not show the question now; nothing was typed. Tap again to send.` and keeps the mark. | The owner taps again once the pane shows it, or opens the session. |
| The send fails | The sheet keeps the mark and says why in plain words, e.g. `desk refused the answer: the session is held`. | The owner taps again, or opens the session. |
| A computer runs a matchblox without the phone stream | The service's hello back has no `phone` mark, so Pocket closes the stream, shows the console as today, and one line: `Update matchblox on desk for the native list`. | Update on that computer. |

### The 10 heuristics

1. Visibility of status: each card names its computer and its wait; the header dots and dimmed cards say which computer is out of reach and since when.
2. Match with the real world: the desk's words (asks, allow, done), and the iPhone's notification actions (Snooze, Clear).
3. User control: the sheet closes with a swipe down; Snooze and Clear send nothing; `Clear` asks for a second tap; a cleared session stays reachable under `Other sessions`.
4. Consistency: tap twice to send, as the desk's digit twice; the pane is the same terminal and belt as today; piles behave like iPhone notification groups.
5. Error prevention: no swipe answers, and swipe right does nothing. An answer always takes two taps on the same option. Approvals stay in the pane, where the full command shows.
6. Recognition over recall: the options are written out in the sheet; the badge says how many cards a pile holds.
7. Flexibility: swipes for speed, the match head for one thumb, grouping by chain, repo or computer, the pane for everything else.
8. Minimal design: only what needs the owner is a card; the rest is one line under `Other sessions`.
9. Recover from errors: each failure says what happened and what to do, in plain words.
10. Help: the empty state and the head's `push · tap · hold` label say the gestures in one line each.

## Non-goals

- No native chat transcript. The session's pane stays a terminal.
- No new host feed (`matchblox watch --json`) and no CLI command table in this work. That is a separate spec.
- No session start, kill, rename or merge from the native views. The pane and the desk keep those.
- No answering approvals outside the pane.
- No Android, no watch app, no new Live Activity, no iPad-only layout (iPad shows the same one column).
- No change to the desk console.

## Anti-goals (failure even if it works)

- A swipe, a scroll, a head push or a stray tap sends an answer or approves a command.
- An answer reaches a question other than the one in the sheet (the session moved on, and the old option is typed into the new question).
- The phone receives folder paths, process lists, containers or git reports that it does not show.
- A phone's stream runs an act other than `pick:` (a kill, a paste, keys, a menu choice), or gets console rights.
- A dimmed card from a sleeping computer looks live, or a lost stream shows `Nothing needs you` instead of "can't reach".
- The screen drops a session that the console shows.

## Surfaces

- **Authentication** — the phone's key line runs the service stream. The harm: the trim or the act limits depend on what the phone claims. The gate chooses phone mode from the key line, never from the request. Anti-goal: "A phone's stream runs an act other than `pick:` …"
- **Personal data** — said lines, session names, folder paths and process lists leave the host. The harm: more of it reaches the phone than the phone shows. Anti-goal: "The phone receives folder paths, process lists …".
- **An agent's tools** — an answer from the phone makes the agent act. The harm: a mistaken or stale answer. Anti-goals: the stray swipe and the moved-on question.

## Rulings

- 2026-11-28 — The first screen, the sheet and the sidebar are native; a session's own pane stays the terminal with the belt. — because the smoothness lives in the list, and the pane needs cell fidelity. — the owner.
- 2026-11-28 — Feed: Pocket reads the existing service stream, `matchblox serve --stdio`, in a phone mode that sends only what the native views show. Ways considered: (1) the existing stream with a phone trim: no new protocol, one source of facts for desk and phone, but the trim is new host code; (2) a new read-only `matchblox watch --json` with answers as `matchblox send --pick`: narrow and versioned, but a second stream to keep in step; (3) parse the console's drawn cells: no host change, but fragile and no smoother. Picked: (1). — the owner.
- 2026-11-28 — Today the gate maps `matchblox serve --stdio` to `serve --stdio` for every key line and drops the mode (`cmd/matchblox/gate.go:122`). In phone mode it maps it to `serve --stdio --phone` instead. With `--phone`, the relay says hello as a new client kind, `phone` (`proto.ClientPhone`), whatever the phone sends, and the service answers with a `phone` mark in its hello. A phone client gets no console rights, and the service accepts only `pick:` acts from it. Opening a pane stays the existing SSH command `matchblox console --open <n>`. — because a phone must not widen its own access by what it asks. — the owner, 2026-11-29 ("lets build it").
- 2026-11-28 — Approvals are not answered outside the pane; the sheet opens the session. — because the stream has no approval command text or options (`Permits` is a bool), `choose:` needs a signed screen the phone never reads, and a stale approval is the costliest mistake. — the owner, 2026-11-29.
- 2026-11-28 — No swipe means yes or no. A swipe left shows Snooze, Answer and Clear, as on an iPhone notification; a long swipe left clears; a swipe right does nothing. An answer is two taps on the same option. — because left and right swipes read as approve and decline, and a stray swipe must never answer for the owner. — the owner.
- 2026-11-28 — Cards group by chain by default, always. — because a chain is the unit of work the owner thinks in. — the owner.
- 2026-11-29 — One screen and one kind of card: the notification piles replace the big card stack and the stack-to-list pull. Home's computers and usage move into the sidebar. — because two views of the same cards did the same job twice. — the owner ("now the bigger cards view is useless").
- 2026-11-29 — A tap on a card opens a half-height sheet with the question and options, not the card in place and not the pane. Ways considered: (1) a sheet: the list stays still and the sheet has room for 4 to 5 options and output; (2) the card grows in place: no new layer, but the cards below jump; (3) a tap opens the pane, answers only in the pane: fewest parts, but no quick answer. Picked: (1), as in another mobile agent app, where a request opens its own page. — the owner.
- 2026-11-29 — The match head steps a highlight through the cards: push moves, tap opens the sheet, hold opens the session. — because it is Pocket's one-thumb control everywhere. — the owner.
- 2026-11-28 — The look borrows no source name: the piles, motion and numbers above are Pocket's own design. — the owner.
- 2026-11-29: spec approved. Decided by: the owner.
- 2026-11-29: Needs you tries a computer again by the console's keep-trying rule (`QuietRetry`), with its words, in place of "asleep" and a 30 s back-off. Reason: the owner asked that the console's retry fix be handled the same way on the native screen. Decided by: the owner.

## Left to the builder

- Where the trim lives (the service's send path or a proto helper), and its field list, within the anti-goals.
- How an answer names its question so a moved-on session refuses it (a question id, the said hash, or the `Seen` time that `proto.Act` already carries).
- The Swift types and decoder in `MatchbloxKit`, and how Pocket opens the stream's SSH channel beside the console.
- Reconnect timing and the age at which a card dims.
- The demo mode's sample sessions. The demo (`ios/Matchblox/DemoSession.swift`) draws the console in process today; it gets an in-process sample stream of the same `proto` messages, so App Review and the UI tests run the native screen without a host.

## Calls to check

- Should Spaces use the desk's word and grouping from the desk (`internal/app/spaces.go` on main since #544)? Recommendation: yes, and the host sends the repo name so the phone needs no path — because one word per idea. Cost if wrong: the owner learns two maps.
- Is a fixed 15-minute snooze right, or should Snooze offer a choice? Recommendation: fixed 15 minutes for this work — because one tap is the point. Cost if wrong: a small follow-up.

## Done when

- [ ] In demo mode, Pocket opens on `Needs you · 5` with the cards piled by chain; a two-card group shows as a pile with a `2` badge and its second card tucked under the first.
- [ ] A tap on a pile slides its cards apart; `Show less` slides them back. The switch regroups the cards by repo and by computer.
- [ ] A tap on a question card raises the sheet with its options; tapping option 1 once marks it; tapping it again sends a `pick:` act on a real host, and the session's pane then shows the answer.
- [ ] An approval card's sheet has no answer buttons and opens the session.
- [ ] When the question changes on the host between the mark and the send, the sheet says the question is gone and the session gets no key.
- [ ] A swipe left shows Snooze, Answer and Clear; Snooze moves the session to `Other sessions` for 15 minutes; a long swipe left clears; a swipe right does nothing; `✕` then `Clear` and `✕` then `Clear all` clear. None of these types a key into any session.
- [ ] Every session the console lists is either a card or under `Other sessions`.
- [ ] Pushing the match head steps the highlight with a soft haptic per step; a tap opens the highlighted card's sheet; a hold opens its session's pane with the belt.
- [ ] A new ask drops in as a banner with a firm haptic and lands on its pile.
- [ ] The sidebar shows each paired computer as live, connecting or out of reach, the spaces with counts, the chains and the usage meters.
- [ ] With the host's network cut, after 20 s its dot turns grey, its cards dim and say `Can't reach desk yet · seen …`, and a send is refused on the phone. With the network back, the cards come back with no tap.
- [ ] On the host, `matchblox serve --stdio --phone` prints a stream that holds no folder path, process list, container or git report.
- [ ] A phone stream that sends a `kill:<pane>` act, or says hello as `console`, gets a refusal, and the session lives.
- [ ] Against a host whose matchblox has no phone mode, Pocket shows the console and the update line.
- [ ] With Reduce Motion on, every move is a short ease with no stagger.

## Cold read

2026-11-28: cold read by one fresh reader: 1 Blocker, 9 Major, 4 Nit. Fixed: the gate hand-off (`--phone`, `ClientPhone`, the hello mark), the act allowlist (`pick:` only), the client kind, approvals (now open the pane), spaces without paths, where "seen" lives, the groups, the stack replacing home, the fallback test, the demo stream, `kill:<pane>`, the thresholds, the capture command. Left: none.

Changed after the read: The experience (one screen of notification piles, the sheet, swipes, the match head, the banner), Look and motion, the heuristics, Non-goals, Rulings, Calls to check and Done when, at the owner's direction on 2026-11-28 and 2026-11-29. The host side (feed, gate, trim, acts) is unchanged.
