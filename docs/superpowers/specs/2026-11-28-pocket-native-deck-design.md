# The owner sees which agent needs them and answers it from the phone in one look

Pocket draws its session list today as the matchblox console inside a terminal (`ios/Matchblox/ConsoleView.swift`, `matchblox console` over SSH, drawn by SwiftTerm). This spec makes the list, the cards that need you and a sidebar native iOS views. A session's own pane stays a real terminal with the belt, as today.

## Who, and the moment

The owner, away from the desk, phone in one hand. 8 to 15 agents run in tmux on 2 or more computers. A buzz says an agent waits. They want to see which agent, what it asks, and answer it, in a few seconds and with one thumb. Then they put the phone away.

Evidence: the owner, 2026-11-28: "the smoothness of a native list of sessions vs the current terminal way, we can keep the sessions own wrapper directly shown in terminal but the list and others is something worth exploring to have a native parity ui native to ios? like the home screen?" and "make sure the UI is super super sleek … a card stack … i want a sidebar in the app". Home (`MatchTray.swift`, `MatchBox.swift`) is already native.

## Why it matters

- Today an answer from the phone is: open the console, find the row in a 40-column list, open the pane, read it, type the digit. Estimated: 4 to 6 taps and 10 to 20 seconds per answer.
- The console list is a terminal grid at phone width. It scrolls by cells, has no inertia, no haptics and no Dynamic Type. Native home already shows how much smoother the rest of Pocket is.
- The structured facts already exist on the host. The service stream (`matchblox serve --stdio`, `internal/proto`) sends every session, its said line, its wait and the plan limits. Pocket never reads it; it reads the drawn cells instead.

## The experience

### The stack: "Needs you"

The stack is Pocket's first screen. Home's computers and usage move into the sidebar. A session needs the owner when it asks a question (`ask` with options), shows an approval menu (`permits`), or finished a turn the owner has not seen on this phone. A finished turn counts as seen when its card is snoozed, cleared or its pane is opened; the phone keeps that mark, the host does not.

```
┌──────────────────────────────┐
│ ☰   Needs you · 3         ≡  │
│                              │
│  ╭────────────────────────╮  │
│  │ ios-native-list · desk │  │
│  │ asks                   │  │
│  │ Which feed should the  │  │
│  │ list read?             │  │
│  │ [1 The stream]         │  │
│  │ [2 A new feed]         │  │
│  ╰────────────────────────╯  │
│   ╰──────────────────────╯   │
│    ╰────────────────────╯    │
│              ●               │  ← the match head
└──────────────────────────────┘
```

- The cards stack three deep. Each card under the top one is 4% smaller, 10 pt lower and 30% fainter.
- A card shows: the session name, the computer, what it waits for (asks, allow, done), the said line, and the options or the command.
- **A tap** on a card opens the session: the card arcs down into the match head, and the session's terminal pane slides up with the belt. This is today's `matchblox console --open <n>` view.
- **Swipe left** works like an iPhone notification: the card slides aside and shows three buttons, **Snooze**, **Answer** (**Open** on a finished turn) and **Clear**, with a light haptic. A tap on the card closes them.
  - **Snooze** hides the card for 15 minutes. The session shows under `Other sessions` as `Snoozed until 9:56`, then comes back as a card.
  - **Answer** opens the session, as a tap does.
  - **Clear** removes the card, as below.
- **A long swipe left** (past 300 pt) clears the card in one move, with a firm haptic.
- **Swipe right** does nothing. No swipe means yes or no.
- **Tap an option** to mark it. The card says `tap again to send`. A second tap on the same option sends it. A tap on another option moves the mark. This matches the desk, where the same digit twice sends.
- **An approval card** shows `wants approval` and the session's said line, and no buttons. A tap opens the pane, where the owner answers on the menu as today. Approvals are not answered on the card in this work.
- After a send, the card shows the chosen option and leaves the stack when the session moves on.
- Empty stack: one line in the middle, `Nothing needs you`, and the list one pull away.

### The list

- Pull down on the stack past 90 pt, or tap `≡`, and the stack spreads into the list of every session. Pull down past the top of the list by 70 pt and it gathers back into the stack.
- The expanded view works like the iPhone's Notification Center. The cards that need the owner sit in groups. A switch at the top groups them by **Chain** (always the default), **Repo** or **Computer**. A session in no chain goes under `No chain`.
- A group with two or more cards is a real pile, as on the iPhone: the newest card on top, the next two cards tucked under it (each 11 pt lower and 5.5% narrower, their text hidden), and a count badge on the top card's corner. The group header shows the same count. A tap on the pile slides the cards apart into a column, one after another; `Show less` slides them back under the top card. Cards past the third stay hidden in the pile.
- `✕` on a group header turns into `Clear`; a second tap clears the group. `✕` at the top turns into `Clear all`; a second tap clears every card. A swipe far left on one card (past 150 pt) clears that card. The cards slide out one after another with a firm haptic, and a toast says `Cleared 3. Nothing was answered.`
- Clearing never answers and never types a key. A cleared session leaves the stack and the groups, and shows under `Other sessions` with its state word. It comes back as a card when it asks something new or finishes another turn.
- `Other sessions` lists every session that is not a card: working, idle, held, out of limit, failed, and cleared, each with its state word. Every session the console lists is either a card or in `Other sessions`.
- A row looks like an iPhone notification: a rounded card on a blurred material, a header line (agent mark, repo · computer, age), the session name with its state chip, and two lines of the said line or the question. A tap opens the session's pane.
- The spread works like the iPhone's notification stack: the cards fan out from the stack one after another (about 30 ms apart, on the settle spring), with a light haptic when the pull commits. Gathering folds them back in reverse order.
- While the owner scrolls, a card that slides under the title shrinks (to 93%) and fades, and a soft haptic marks each card that passes the top.
- A new ask that arrives while Pocket is open drops in from the top as a banner with a firm haptic, waits 1.5 s, then lands on top of the stack.

### The sidebar

`☰`, or a swipe in from the left edge, slides the main view right (78% across, scaled to 94%) and shows:

- **Computers**: each paired computer, live or asleep, with the last time it was seen.
- **Spaces**: the repos, with the count of sessions in each. The host sends each session's repo name (the base name of its git top level), never its folder path. A tap filters the stack and the list.
- **Chains**: each chain and its members.
- **Usage**: each account's meters, as home shows them.
- **Pocket**: the head and belt settings, and pair a computer (both exist today).

### Look and motion

- Colours are Pocket's tokens (`ios/Matchblox/Tokens.swift`): night background, warm text, the accent on marks. No new colours.
- Cards are flat: hairline edge, no texture. Only the match head has depth.
- Motion: a card arrives in 0.45 s on a fast-out curve, settles on a spring (response 0.55, damping 0.85), and leaves in 0.55 s. Sheets open in 0.35 s. A card swipe commits past 90 pt or on a flick over 600 pt/s.
- Reduce Motion: every move is a 0.2 s ease, with no arc.
- Haptics, through `sensoryFeedback`: light on a mark and when a pull or a swipe passes its commit point, soft on each card that scrolls past the top, firm on a send and on a new ask's banner. Reduce Motion keeps the haptics and drops the fan and the shrink. Every tap target is 44 pt or more. Dynamic Type sizes the text.

### When it goes wrong

| Situation | What the owner sees | The fix |
|---|---|---|
| A computer sleeps or the stream drops | Its cards stay, dimmed, with `desk is asleep · seen 4 min ago`. A send is refused before it leaves the phone. | Pocket reconnects by itself; the line goes when the stream is back. |
| The question is gone before the send lands | The card says `This question is gone. ios-native-list now says: …` and nothing is typed. | The owner reads the new card, or opens the pane. |
| The send fails | The card keeps the mark and says why in plain words, e.g. `desk refused the answer: the session is held`. | The owner taps again, or opens the pane. |
| A computer runs a matchblox without the phone stream | The service's hello back has no `phone` mark, so Pocket closes the stream, shows the console as today, and one line: `Update matchblox on desk for the native list`. | Update on that computer. |

### The 10 heuristics

1. Visibility of status: each card names its computer and its wait; a dimmed card says the computer is asleep and since when.
2. Match with the real world: the words are the desk's words (asks, allow, done), and the card actions are the iPhone's (Snooze, Clear).
3. User control: Snooze hides a card for 15 minutes without sending; a mark is undone by tapping another option; `Clear` asks for a second tap; a cleared session stays reachable under `Other sessions`.
4. Consistency: tap twice to send, as the desk's digit twice; the pane is the same terminal and belt as today.
5. Error prevention: no swipe answers, and swipe right does nothing. An answer always takes two taps on the same option. Approvals stay in the pane, where the full command shows.
6. Recognition over recall: the options and the command are on the card; nothing needs a digit from memory.
7. Flexibility: swipes for speed, buttons and the list for the same actions, grouping by chain, repo or computer, the pane for everything else.
8. Minimal design: the stack shows only what needs the owner; the rest is one pull away.
9. Recover from errors: each failure says what happened and what to do, in plain words.
10. Help: the empty state and the first-run stack say the gestures in one line each.

## Non-goals

- No native chat transcript. The session's pane stays a terminal.
- No new host feed (`matchblox watch --json`) and no CLI command table in this work. That is a separate spec.
- No session start, kill, rename or merge from the native views. The pane and the desk keep those.
- No Android, no watch app, no new Live Activity.
- No change to the desk console.

## Anti-goals (failure even if it works)

- A swipe, a scroll or a stray tap sends an answer or approves a command.
- An answer reaches a question other than the one on the card (the session moved on, and the old option is typed into the new question).
- The phone receives folder paths, process lists, containers or git reports that it does not show.
- A phone's stream runs an act other than `pick:` (a kill, a paste, keys, a menu choice), or gets console rights.
- A dimmed card from a sleeping computer looks live, or a lost stream shows an empty stack instead of "asleep".
- The native list drops a session that the console shows.

## Surfaces

- **Authentication** — the phone's key line runs the service stream. The harm: the trim or the act limits depend on what the phone claims. The gate chooses phone mode from the key line, never from the request. Anti-goal: "A phone's stream runs an act other than `pick:` …"
- **Personal data** — said lines, session names, folder paths and process lists leave the host. The harm: more of it reaches the phone than the phone shows. Anti-goal: "The phone receives folder paths, process lists …".
- **An agent's tools** — an answer or an approval from the phone makes the agent run a command. The harm: a mistaken or stale approval. Anti-goals: the stray swipe and the moved-on question.

## Rulings

- 2026-11-28 — The list, the stack, the sidebar and home are native; a session's own pane stays the terminal with the belt. — because the smoothness lives in the list, and the pane needs cell fidelity. — the owner.
- 2026-11-28 — Feed: Pocket reads the existing service stream, `matchblox serve --stdio`, in a phone mode that sends only what the native views show. Ways considered: (1) the existing stream with a phone trim: no new protocol, one source of facts for desk and phone, but the trim is new host code; (2) a new read-only `matchblox watch --json` with answers as `matchblox send --pick`: narrow and versioned, but a second stream to keep in step; (3) parse the console's drawn cells: no host change, but fragile and no smoother. Picked: (1). — the owner.
- 2026-11-28 — Today the gate maps `matchblox serve --stdio` to `serve --stdio` for every key line and drops the mode (`cmd/matchblox/gate.go:122`). In phone mode it maps it to `serve --stdio --phone` instead. With `--phone`, the relay says hello as a new client kind, `phone` (`proto.ClientPhone`), whatever the phone sends, and the service answers with a `phone` mark in its hello. A phone client gets no console rights, and the service accepts only `pick:` acts from it. Opening a pane stays the existing SSH command `matchblox console --open <n>`. — because a phone must not widen its own access by what it asks. — proposed, not confirmed.
- 2026-11-28 — Approval menus are not answered on the card in this work; the card opens the pane. — because the service has no approval command text or options in the stream (`Permits` is a bool), `choose:` needs a signed screen the phone never reads, and a stale approval is the costliest mistake. — proposed, not confirmed.
- 2026-11-28 — The stack replaces home as Pocket's first screen; home's computers and usage move into the sidebar. — because the owner opens Pocket to answer, and one first screen is simpler than two. — proposed, not confirmed.
- 2026-11-28 — No swipe means yes or no. A tap opens; a swipe left shows Snooze, Answer and Clear, as on an iPhone notification; a long swipe left clears; a swipe right does nothing. An answer is two taps on the same option. — because left and right swipes read as approve and decline, and a stray swipe must never answer for the owner. — the owner.
- 2026-11-28 — Pocket opens on the stack when something needs the owner, and shows `Nothing needs you` when nothing does. — the owner.
- 2026-11-28 — The expanded view groups by chain by default, always. — because a chain is the unit of work the owner thinks in. — the owner.
- 2026-11-28 — The look borrows no source name: the stack, motion and numbers above are Pocket's own design. — the owner.

## Left to the builder

- Where the trim lives (the service's send path or a proto helper), and its field list, within the anti-goals.
- How an answer names its question so a moved-on session refuses it (a question id, the said hash, or the `Seen` time that `proto.Act` already carries).
- The Swift types and decoder in `MatchbloxKit`, and how Pocket opens the second SSH channel beside the console.
- Reconnect timing and the age at which a card dims.
- The demo mode's sample sessions. The demo (`ios/Matchblox/DemoSession.swift`) draws the console in process today; it gets an in-process sample stream of the same `proto` messages, so App Review and the UI tests run the native views without a host.

## Calls to check

- Should Spaces use the desk's word and grouping from branch `feat/native-desk` (`internal/app/spaces.go`, not on main)? Recommendation: yes, and the host sends the repo name so the phone needs no path — because one word per idea. Cost if wrong: the owner learns two maps.
- Does the stack hold "done" turns, or only asks and approvals? Recommendation: hold them, until seen once on this phone — because a finished turn is what the owner checks most after a wait. Cost if wrong: the stack fills with cards that need no answer.
- Should approvals be answered on the card after all? Recommendation: not in this work (ruling above) — because the stream lacks the command text. Cost if wrong: one more open per approval.
- Should the stack replace home? Recommendation: yes (ruling above). Cost if wrong: the owner looks for home's computers in the wrong place.
- iPad: the same views in one column, or the list in the sidebar and the stack beside it? Recommendation: one column for this work — because the phone is the moment. Cost if wrong: an iPad follow-up.

## Done when

- [ ] In demo mode, with two sample sessions that ask, Pocket opens on a stack of two cards, and each card shows its question and options.
- [ ] A tap on a card opens that session's terminal pane with the belt. A swipe left shows Snooze, Answer and Clear; Snooze hides the card for 15 minutes; a long swipe left clears it; a swipe right does nothing. None of these types a key into the session.
- [ ] On a real host, tapping option 1 once marks it; tapping it again sends a `pick:` act; the session's pane then shows the answer.
- [ ] An approval card opens the pane on a tap and has no answer buttons on the card.
- [ ] When the question changes on the host between the mark and the send, the card says the question is gone and the session gets no key.
- [ ] Pulling down spreads the stack into the list of every session the console shows; pulling down at the list's top gathers it back.
- [ ] The sidebar shows each paired computer as live or asleep, the spaces with counts, the chains and the usage meters.
- [ ] With the host's network cut, its cards dim and say `asleep · seen …`, and a send is refused on the phone.
- [ ] On the host, `matchblox serve --stdio --phone` prints a stream that holds no folder path, process list, container or git report.
- [ ] A phone stream that sends a `kill:<pane>` act, or says hello as `console`, gets a refusal, and the session lives.
- [ ] Against a host whose matchblox has no phone mode, Pocket shows the console and the update line.
- [ ] Pulling down fans the cards out one after another with one light haptic; scrolling shrinks each card under the title with a soft haptic per card; a new ask drops in as a banner with a firm haptic and lands on the stack.
- [ ] The expanded view groups the cards by chain; the switch regroups them by repo and by computer; a two-card group shows as a pile with a `2` badge, its second card tucked under the first; a tap slides the cards apart and `Show less` slides them back.
- [ ] `✕` then `Clear` on a group, `✕` then `Clear all`, and a long left swipe on one card each remove cards with no key sent to any session; each cleared session shows under `Other sessions` with its state.
- [ ] With Reduce Motion on, every move is a short ease with no arc.

## Cold read

2026-11-28: cold read by one fresh reader: 1 Blocker, 9 Major, 4 Nit. Fixed: the gate hand-off (`--phone`, `ClientPhone`, the hello mark), the act allowlist (`pick:` only), the client kind, approvals (now open the pane), spaces without paths, where "seen" lives, the three list groups, the stack replacing home, the fallback test, the demo stream, `kill:<pane>`, the two thresholds, the capture command. Left: none.

Changed after the read: The list (notification look, fan, scroll shrink, arrival banner) and the haptics line, at the owner's request. Then the expanded view became Notification Center: groups by chain, repo or computer, Clear and Clear all, swipe to clear, and `Other sessions`.
