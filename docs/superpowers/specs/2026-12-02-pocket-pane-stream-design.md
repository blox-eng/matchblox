# The owner taps a session on Pocket and is in it at once, the same way every time

Part 1 of 2. Part 2 is the native chat of a session; it gets its own spec.

## Who, and the moment

The owner, away from the desk, phone in hand. A buzz, the island or a card on Needs you says an agent waits. The owner taps it to read the agent's screen and type an answer, then goes back to Needs you, locks the phone, and later comes back to the same screen.

Evidence: TestFlight 0.9.4, 2026-12-02. The owner: "every session i tapped tries to open the list i see the matchbox with the match trying to load as animation then nothing". Also: the keyboard hides the agent's input line, and `BOX` closes the drawer but home never opens. A fake phone on the computer reproduced the tap: the console moved the phone into the agent's pane 1 s after it attached, and the phone got none of the signals Pocket waits for (`internal/app/model.go` `focusJump`).

## Why it matters

- A tap does not open the session. The owner cannot answer an agent from the phone, which is Pocket's job (measured: every tap in the 0.9.4 test).
- One tap passes six processes that coordinate by timers: the service keeps the focus 10 s (`internal/service/focus.go` `focusFor`), the console polls for the phone's terminal for 10 s (`focusWait`), Pocket, on the unmerged branch of PR #563, waits 15 s for an in-band escape code that tmux passes only with passthrough on and tmux 3.3+ (`Opening.answerWait`, `NoAnswer`, `HostSight.answers` on that branch), then counts down and retries for 2 minutes. No step confirms to the one before it. Each new fix so far moved the race; it did not remove it.
- Pocket opens a new SSH connection per screen (`MatchbloxKit/SSHSession.swift`); the Needs you feed outlives its screen (`ios/Matchblox/NeedsYouModel.swift`). A dead link can look live.
- Pocket shows the console TUI when it cannot open a session. The owner hates the mix: "the whole mix and fallback mode I hate it".

## The experience

### Native mode (the default)

1. **Open.** The owner taps a card, a buzz or the island. Each names the session by its phone id (`proto.PhoneID`, 12 hex digits, in the feed and in the buzz); a number is only a label. The session screen opens on that agent's pane, with its last screen and scrollback already drawn. Target: the first frame within 1 s on a live connection. No list, no console, no cover with a striking match.
2. **Read.** The owner scrolls back with native iOS scrolling and momentum, through the pane's scrollback: the last 2000 lines (see Calls to check). A long press selects text across the scrollback and offers Copy.
3. **Type.** The keyboard rises. The pane area shrinks above the keyboard and the belt; the agent's input line stays in view. Keys, the belt and the match head reach the pane.
4. **Leave.** `‹` returns to where the owner came from: Needs you for a card, a buzz or the island; home for a session opened from home. `BOX` opens home. Swipe-back works as on any iOS screen. A second tap on the same buzz opens the same session again.
5. **Lock and return.** The owner locks the phone and opens it later. The same session shows. Face ID asks again after the unlock grace, as today. Behind the unlock, the screen catches up with what the owner missed, so the unlocked screen is current, with no blank frame.
6. **On the desk.** The phone never moves the desk's terminal. The size rule is a call for the owner (Calls to check); the recommendation: while the phone shows a pane, that agent's window takes the phone's size and the desk's tmux status line names it `on Pocket`; when the phone leaves, or 30 s after its link drops, the window returns to the size it had.

### Raw console mode (a home setting)

The owner turns on `Raw console` at home. Pocket then works the old way: a computer opens the matchblox console TUI, and the owner drives it with the belt. A tap on a buzz, the island or a card opens that computer's console on its list; the owner picks the row and presses Return, as on the desk. Raw mode keeps no tap-to-pane machinery: no focus act, no jump, no timers. Needs you, the buzz and the island stay as they are. Native mode never shows the console TUI; raw mode never shows the native session screen.

### When it goes wrong

| Situation | What the owner sees | The fix in the words |
|---|---|---|
| The session ended before the tap | Needs you, with the line `<session> ended on <computer>`, for example `api ended on desk` | none needed |
| The computer is out of reach | The session screen keeps the last screen, dimmed, with `Can't reach desk · trying again` and a `Try again` button | Pocket retries by itself and comes back live when the link returns |
| The link drops while open | Same as above, within 20 s of the drop | as above |
| matchblox on the computer is too old to stream panes: its phone hello does not announce pane streams | `Update matchblox on desk to open sessions in Pocket`. Raw console mode still works. | the line names it |
| tmux on the computer is too old | `Update tmux on desk to 3.2 or later to open sessions in Pocket` | the line names it |
| Face ID fails | the unlock screen, as today | as today |

## Non-goals

- No native chat transcript. That is part 2.
- No new transport: no relay, no WebSocket, no LAN server. Pocket stays on SSH to each computer's gate.
- No change to how the desk console draws its list, or to what Enter on a desk row does, except the way back if the owner takes that call.
- No session start, kill, rename or merge from the phone.
- No Android, watch or iPad-only layout.
- No automatic fallback from native to the TUI, ever.

## Anti-goals (failure even if it works)

- A key typed on the phone reaches a session other than the one on screen.
- The phone shows a stale screen as live: an old frame without the dimmed "can't reach" state.
- The console TUI appears while raw console mode is off.
- The phone moves the desk's terminal, resizes the agent's window without the `on Pocket` line, or leaves it at the phone's size after it leaves.
- The phone receives the output of a pane that matchblox does not list as an agent session, or more scrollback than the cap.
- A tap lands on the list, a blank screen or a spinner with no way out.

## Surfaces

- **Authentication** — the phone's key line now streams pane output and sends keys over the service connection, without a shell. The harm: a phone key gains more than it has today (any pane, a shell, other acts). Anti-goals: "a pane that matchblox does not list", "a key reaches another session". The gate keeps choosing phone mode from the key line, never from the request.
- **Personal data** — pane output and scrollback leave the computer. The harm: more of it leaves than the owner opened. Anti-goal: "more scrollback than the cap".
- **Secrets** — scrollback can hold tokens an agent printed. The harm: the snapshot sends old screens the owner never scrolls to. Anti-goal: the scrollback cap; the phone keeps no pane text on disk.
- **An agent's tools** — a key from the phone makes the agent act. The harm: a key lands in the wrong session. Anti-goal: "a key reaches another session".

## Rulings

- 2026-12-02 — Pocket opens a session as a stream of that pane, requested by its id and answered once, over one SSH connection per computer; the console TUI leaves the tap path. Ways considered: (1) an SSH channel per session that runs a tmux client attached to the pane: small and proven, but the phone stays a tmux client (it resizes the desk's window, scrolls in tmux copy mode, blinks on every return); (2) the computer reads the pane through tmux control mode and streams it to Pocket with a snapshot and resume: native scrolling and selection, instant open, no blink, no desk resize, but a larger build; (3) keep the console and add a handshake before its jump: smallest, keeps every timer. Picked (2) — because the goal is the best experience and completeness, and only (2) makes scrolling, selection and return native. — the owner.
- 2026-12-02 — Two clean modes: native (default) and `Raw console` (a home setting) that works the old way. Island and buzz work in both. No automatic fallback between them. — because a silent switch made every bug look like "it opened the list". — the owner.
- 2026-12-02 — The native chat is part 2, a separate spec. — the owner.
- 2026-12-02 — The open bugs of TestFlight 0.9.4 are fixed in this work: the tap, the list, the keyboard, `BOX`. — the owner.
- 2026-12-02 — The five calls below are taken as recommended: the phone takes the window's size with `on Pocket` on the desk and the size returns on leave or 30 s after a drop; 2000 lines of scrollback; a per-session way back on the desk; buzzes and the island carry the phone id and numbers are labels; the tap-path parts of #556 and #563 close unmerged and their other fixes move here. — the owner.
- 2026-12-02 — Raw console opens the console on its list; the owner picks the row. — the owner.
- 2026-12-02: spec approved. Decided by: the owner.
- 2026-12-02 — Learned from a public open-source agent IDE, by its design only, no code: attach by id with one reply that carries a snapshot; resumable streams; one logical connection per host that resubscribes after a reconnect; probe and redial at once on foreground; the push payload carries the target and a tap is an idempotent route update. — proposed, not confirmed.

## Left to the builder

- The wire: how pane frames ride the phone's service connection (`serve --stdio`, phone mode, `internal/proto`), their encoding, and the stream ids. One SSH connection per computer is fixed; the channel layout inside it is not.
- How the computer reads panes: tmux control mode (`tmux -C`), one control client per computer or per stream, and flow control (`pause-after`, tmux 3.2+).
- The snapshot: `capture-pane -e -p` with history, cursor and modes, and how Pocket feeds it to SwiftTerm.
- Resume: sequence numbers and what "too old" means.
- Pocket's connection owner (one per computer, an actor), its retry schedule, the liveness probe and the background grace.
- The router: one owner of the route and of the layers over it. `route`, `over`, `fromNeedsYou`, `jump` and `linkOpens` in `ios/Matchblox/MatchbloxApp.swift` become one state.
- How the pane area follows the keyboard (`UIKeyboardLayoutGuide` or SwiftUI keyboard avoidance), as long as the input line stays in view.
- What code goes: the phone path of `focus:` (`internal/service/focus.go`), `takeFocus`/`focusJump` for phones, `gate`'s `--open`, Pocket's cover answer wait (`HostSight` answers, `NoAnswer`, `answerWait`), `OpenTarget`, `AgentSignalFilter` outside raw mode, and the automatic fallback to the console (`Opening.fallback`, `fallbackLine`, `NeedsYouModel.onFallback`). Each removal names its replacement in the plan.
- Where exactly `on Pocket` shows on the desk, if the owner takes the size rule, as long as the desk's tmux status line shows it for that window.

## Calls to check

- Who sets the pane's size while the phone shows it? Recommendation: the phone takes the window's size while it shows the pane, the desk sees `on Pocket` in that window, and the size returns when the phone leaves, or 30 s after its link drops (the 30 s matches Pocket's background grace). — because an agent's TUI drawn for 240 columns cannot be reflowed to a phone, and the owner opens a session on the phone when away from the desk. Cost if wrong: an owner at the desk who also opens the session on the phone sees the desk window shrink while the phone is on it.
- PRs #556 and #563 (unmerged, waiting on TestFlight 0.9.4) fix the old tap path with a cover, an answer wait and a target kept per session. This work replaces that path. Recommendation: close their tap-path parts unmerged and carry their other fixes into this work: the demo leaving once a computer is paired, a retry reopening the tapped session, Needs you opening a session past the ninth. — because merging them adds code this work deletes. Cost if wrong: those fixes wait for this work instead of shipping now.
- How much scrollback does a snapshot carry? Recommendation: the last 2000 lines. — because it covers a long agent turn and bounds what leaves the computer. Cost if wrong: too little and the owner misses context; too much and an open is slow on a weak link.
- The desk's way back: replace the server-wide `@matchblox_to` (`internal/panes/home.go` `goTo`) with the per-session `@matchblox_back` that `FocusArgv` already writes? Recommendation: yes, in this work. — because two terminals pressing back at once can race today, and the owner asked for the desk to be as sound as the phone. Cost if wrong: a small extra on the desk side.
- One store for session numbers: the feed's numbers come from `Service.Numbers` (`internal/numbers`, 1 to 9) and a buzz by number resolves through `Service.PushNumbers` (`internal/push/numbers.go`); the two can disagree. Recommendation: buzzes and the island carry the phone id; numbers stay labels from `internal/numbers` only, and `PushNumbers` keeps only names. — because a buzz by number must open what the card shows. Cost if wrong: a buzz opens the wrong session.

## Done when

- [ ] On TestFlight over Wi-Fi, a tap on a Needs you card opens that agent's pane with its screen drawn within 1 s (by eye, or the open's time in Pocket's connection log), ten taps in a row on ten sessions, including sessions past 9 and sessions with no number.
- [ ] A tap on a buzz and a tap on the island open the same session as the card does; a second tap on the same buzz opens it again.
- [ ] The keyboard up: the agent's input line stays in view, and typed text appears in it.
- [ ] `BOX` from a session opened from Needs you opens home; `‹` returns to Needs you; swipe-back returns to Needs you.
- [ ] Scroll back 500 lines with momentum; select a line from that far back and copy it.
- [ ] Lock the phone 5 minutes while an agent writes; unlock: the screen shows the new output with no blank frame.
- [ ] Airplane mode on while a session is open: within 20 s it shows `Can't reach desk · trying again` over the dimmed last screen; airplane mode off: it is live again within 5 s with no tap.
- [ ] With the session open on the phone, the desk shows `on Pocket` in that window; after `‹` on the phone, or 30 s after the phone's link drops, the window is back at its desk size.
- [ ] `Raw console` on: every tap opens the console TUI on its list. Off: no path shows the console TUI.
- [ ] A computer with matchblox v0.72.0 shows `Update matchblox on desk to open sessions in Pocket`, and raw console mode still works on it.
- [ ] A key typed on the phone appears only in the session on screen (a test sends keys to two sessions in turn).
- [ ] A test in the repository opens a pane the way sshd runs the gate (a phone key line, outside tmux, not under an agent's pane) and gets the pane's snapshot as its first reply.

## Cold read

Changed after the read: Rulings (the owner's approval and calls), one Done when line (raw console), at the owner's direction.

Cold read: 2026-12-02, 1 fresh reader. Blocker 3, major 7, nit 6. Fixed 15, contested 0, for the person 0, declined 1. Second read: 12 left.

Declined: line 14 and the tmux minimum, "3.3 for passthrough vs 3.2 as the new minimum is unexplained": 3.3 belongs to the old path this work removes; the nit changes nothing a builder does.

Left from the second read, for the owner (not fixed, as the second read gets no reader):
- Major: the experience says buzzes and the island carry the phone id, but `internal/push/payload.go` carries numbers only and its comment rules out more; carrying the id is still a call.
- Major: "the 30 s matches Pocket's background grace": no 30 s grace exists today (`UnlockGrace` is 300 s); the background grace is left to the builder.
- Major: how the computer learns the phone's link dropped, and what "the size it had" means when a desk client resizes the window meanwhile.
- Major: Raw console says the console opens on its list; the done-when line says "with the row chosen". The experience is the intent: on its list.
- Major: `proto.PhoneID` is unexported today (`phoneID` in `internal/proto/phone.go`); the service must map an id back to a pane.
- Nits: what "`PushNumbers` keeps only names" leaves in it; `OpenTarget` lives only on the #563 branch; "six processes" are not named; a 5-minute lock equals the 300 s unlock grace; the "connection log" timing and the two-session key test name no layer; two lines assume the size call; tmux 3.2 support has never been run.
