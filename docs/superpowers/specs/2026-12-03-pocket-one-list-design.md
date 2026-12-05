# From the phone, the owner sees every machine's sessions in the desk's own list and order

## Who, and the moment

The owner of two computers, away from both. In this example the computers are `desk`, which the phone is paired with, and `build-box`, which `desk` reaches over SSH. The owner holds the phone and wants to know which agent needs them, on which machine. Then they want to answer it or open it with one tap.

Evidence: the owner's own report on TestFlight 0.9.8 and 0.9.9, 2026-12-03.
- "I see the build-box host limits and such but none of its sessions and no way to switch."
- "Needs you, held etc. sorting and grouping is not feature par with the TUI."
- "Sidebar and main pane are a bit redundant as they display the same thing."
- "Tapping a session opens a drawer, I think that's only useful if it asks something."
- "One tap switch between machines."
- "The ball at the bottom is kind of useless."

## Why it matters

- Today the phone shows none of `build-box`'s sessions. To see them, the owner must walk to `desk` (measured: 0 of `build-box`'s sessions show in Pocket 0.9.9).
- The phone sorts with its own rules (`ios/Matchblox/NeedsYouModel.swift`). The desk sorts with others (`internal/app/sessions.go`, `groupOf`). The same agent sits in a different group on each screen, so the owner cannot trust either one.
- Home shows the computers, the spaces and the chains twice: in the sidebar and in the main pane. Every tap goes through a sheet, even when the agent asks nothing. That is one extra tap per open (measured: 2 taps to open a session today).

## The experience

Home is one screen with one list.

```
 ● desk   ○ build-box   All                    ⚙
 5h 42% · week 18%                     (limits of the chosen machine)
 ────────────────────────────────────────────────
 WAITS FOR YOU 2
   api-fix     desk        "Run the migrations?"
   docs        build-box   "Allow the edit?"
 WORKING 3
   pocket      desk        editing 4 files
 QUIET 4
 HELD 1
```

1. **The list.** Pocket opens on the desk's list. It has the same groups as the desk console: WAITS FOR YOU, WORKING, QUIET and HELD. It has the same order inside each group, and the same chain heads. Each row names its machine. An empty group draws nothing.
   - "Every machine" means each machine in `desk`'s hosts config. The console's view filters (hidden hosts, the `s` host view, the search, a `ws-1` narrowed set) stay console-only. They never change the phone's list.
   - The review and proposal cards, the banner and the answers from a notification stay as they are today.
   - The phone keeps no marks of its own: no snooze, no clear, no "opened". A session leaves WAITS FOR YOU when the desk says so.
2. **Machine chips.** The chips sit at the top: one per machine, then `All`. A tap on a machine chip shows only that machine's rows and that machine's limits. A tap on `All` shows every machine; the limits line then shows the paired machine's. Each chip's dot shows if that machine is reachable.
3. **A tap on a row.**
   - The row's agent asks something: it shows a menu, asks a permission, or asks a question (`AtMenu`, `Permits` or `Ask` in the desk's data). The answer sheet opens. A row in WAITS FOR YOU that asks nothing, such as a turn that ended, opens the session.
   - Otherwise: the session opens straight away.
   - A long press always opens the session, also on a row that asks.
   - A chain head with no pane (a headless head) opens nothing. A tap shows "This chain runs without a pane".
4. **Swipes on a row**, as in Mail. Each one is an act on the row's machine, so the desk console shows the same result.
   - Swipe right: **Hold**. A full swipe holds. The row moves to HELD, and "Held · Undo" shows for 5 s.
   - Swipe left: **Snooze** and **Kill**. A full swipe snoozes for 15 min.
   - **Snooze** offers 15 min, 1 h and "Until it asks again". It is a hold that lifts itself. When it lifts, the row goes back to its group, and a row that asks sends a notification. Holds have no end time today (`internal/holds/holds.go`), so the hold gets one.
   - **Kill** is never a full swipe. It asks "Kill api-fix on build-box?" with a red Kill button and Cancel. It ends the agent through the desk's existing act.
5. **A `build-box` session.** It opens like a `desk` session: the same screen, belt and back key. `desk` carries everything between the phone and `build-box`: the pane, the answers from the answer sheet, and the notifications of `build-box`'s waits.
   - A machine that is also paired directly with the phone shows once, through `desk`. Settings shows "build-box now comes through desk — Remove the direct pairing".
6. **The Live Activity** (the Dynamic Island and the lock screen) follows the same list for every machine. It shows how many rows wait for you on all machines, and the first one: its name, its machine and what it asks. A tap opens that session, or its answer sheet when it asks. After an answer, the island moves to the next row that waits. With nothing waiting, it shows the working count and the limits, quietly.
7. **⚙** holds the settings, pairing, and the raw console option. The raw console is a home setting and is never automatic.

Home has no sidebar, no grouping switcher and no step ball (the head, `HeadControl`, at the bottom of home). The session screen keeps its own head, which scrolls the agent.

When it goes wrong:

- **`build-box` cannot be reached.** Its chip shows a grey dot. Under `All`, its rows go away and one line shows: "build-box: not reachable — desk tries again". Its chip shows the same line, plus the reason `desk` gives, such as "host key changed: check it on desk".
- **A `build-box` session drops while open.** The session screen shows "build-box dropped — reconnecting" and reconnects through `desk`. If the session has ended, it says "This session ended" and ◂ goes back.
- **The phone asks for a session or machine that `desk` did not list.** `desk` refuses it with its own code, not "ended". The phone shows "That session is not on this list".
- **`desk` runs an older matchblox that sends no list.** Pocket shows "Update matchblox on desk to see every machine", above the sessions that `desk` still sends.

## Non-goals

- No direct pairing of the phone with `build-box`. Every machine reaches the phone through the paired machine.
- No grouping, sorting or "asks something" rule computed on the phone.
- No repo filter and no space filter on home.
- No new desk console screens. The console shows the same list as today, now built from the service's links and the shared code.
- No change to the session screen beyond opening a remote session.

## Anti-goals (failure even if it works)

- The phone and the desk show the same session in different groups, or in a different order.
- A tap on a row that asks something sends input without the owner seeing the question.
- A swipe kills an agent with no confirmation.
- The phone can open a pane or a machine that `desk` does not list for it. That includes a crafted id or host name.
- `desk`'s SSH key, a password or a host key reaches the phone.
- An unreachable machine shows an empty list or zero sessions, with no word that it cannot be reached.
- Home on a phone with 40 sessions on two machines scrolls with a stutter.

## Surfaces

- authentication — the phone opens panes on a machine it never paired with. It does so only through `desk`'s pairing, and only for what `desk` lists. Anti-goal: "The phone can open a pane or a machine that `desk` does not list for it."
- secrets — `desk` uses its own SSH access to reach `build-box`. Anti-goal: "`desk`'s SSH key, a password or a host key reaches the phone."
- an agent's tools — keys from the phone reach an agent on another machine. Anti-goal: "A tap on a row that asks something sends input without the owner seeing the question."
- Checked and not touched: money, uploads, webhooks, CI, personal data (no new data leaves the owner's own machines).

## Rulings

- 2026-12-03 — Other machines reach Pocket through the paired desk, never by pairing the phone with them — because the owner wants one pairing ("i also want the relay not direct pair of pocket to it"). — the owner.
- 2026-12-03 — Two ways were shown. A: the desk's service builds the grouped, ordered list of every machine and relays the panes, and Pocket only draws it. B: Pocket ports the desk's grouping rules to Swift, and the desk relays only the panes. The owner picked A: "one source rules them all" — because two copies of the rules drift, and that drift is today's bug. — the owner.
- 2026-12-03 — Home drops the sidebar, the grouping switcher and the step ball, and gets machine chips and ⚙ — because the sidebar repeats the main pane, and the owner calls the ball "kind of useless". — the owner.
- 2026-12-03 — A tap opens the answer sheet only when the agent asks something. Otherwise it opens the session — because the owner said the drawer is "only useful if it asks something". — the owner.
- 2026-12-03 — All at once: the desk's service is the only dialer of the other machines. The console's own links (acts, chat watch, jumps, the host-key prompt) move onto the service in this work, and the console dials none itself — because "one source rules them all" means one dialer per machine. Two ways were shown: staged (the console keeps its links for now) or all at once. — the owner.
- 2026-12-03 — Swipes in: right holds, left snoozes or kills; snooze is a hold with an end time; kill always confirms. — because a swipe replaces the phone's own snooze with a desk-owned one. — the owner.
- 2026-12-03 — The Live Activity follows the desk's list of every machine. Its first row is the list's first WAITS FOR YOU row, and a tap jumps there. — because the owner wants the island and the lock screen to "jump into the next that needs me", as sleek as home. — the owner.
- 2026-12-03 — The phone drops its own snooze, clear and "opened" marks. Pocket opens on `All`. — the owner.
- 2026-12-03: spec approved. Decided by: the owner.
- 2026-12-04 — One hop: the phone sees the paired machine and the machines in its hosts file, nothing deeper — because two machines can list each other, and each session must show once. — the owner.
- 2026-12-04 — The left swipe keeps three buttons: 15 min (the full swipe), Snooze (15 min, 1 h, until it asks again) and Kill (never a full swipe, always asks) — because one iOS swipe button cannot both act on a full swipe and open a menu on a tap. — the owner.
- 2026-12-04 — A session's key row shows Esc and ^C at rest, beside ◂ ↑ ↓ ⏎, so interrupting an agent is one tap — because they sat one swipe away and the owner wants them at hand. — the owner.
- 2026-12-04 — A direct pairing gives way to a desk only when the desk's rows for that machine match what the machine itself lists, not on the host key alone — because a desk taken over could otherwise hide a machine's real rows behind made-up ones. Two ways were shown: accept as a known limit, or cross-check. — the owner.
- 2026-12-05 — The island, the lock screen, the Watch Smart Stack and CarPlay show two things only: one dot per session (desk's order; waits, works, idle, done, stopped by a limit) and one match lying down for the 5 h limit, burning down as it is spent and blue when a limit stops the agents. The compact island adds `╿ N` or `✦ N` beside the camera; the expanded island and the lock screen add the next session that needs the owner, with its machine. Cut: the match as one session's progress, standing matches, limit words, counts inside the expanded island and lock screen, a style setting. Ways shown: the match as the top session, the match as the limit, a box of matches, a match with a row of heads; the owner picked dots plus the limit match ("looking awesome lock it in") — because the length of one match said nothing clear with many sessions. — the owner.
- 2026-12-05 — One group, one word: NEEDS YOU, at the top, everywhere (the console's list, its sidebar, the phone, the island). Waiting reviews are rows inside NEEDS YOU, in desk order, not a REVIEW group above it. The console's list and sidebar share one set of groups: NEEDS YOU · WORKING · QUIET · HELD (DONE and IDLE fold into QUIET), built once by the desk. The island's ╿ N counts the same rows — because WAITS FOR YOU, NEEDS YOU and REVIEW named one thing three ways. — the owner.
- 2026-12-05 — The island faces and the loop fix ship together in TestFlight 0.9.13. — the owner.
- 2026-12-02 — The raw console is a home setting only, never a fallback. — the owner (earlier ruling, kept).
- 2026-12-05 — The Cursor agent is shown as Grok Build (its new name since 2026-11-30); the agent id `cursor` stays. — the owner.

## Left to the builder

- Where the shared grouping code lives. One Go package, used by both the console and the service.
- The wire shape of the list and of the relayed pane messages, kept in `testdata/phone` vectors that Go and Swift both read.
- How the service dials and redials `build-box`, and with which backoff.
- The chip layout when there are more than three machines.

## Calls to check

- Does the desk console also get the one-tap machine filter? Recommendation: no change in this work; the console keeps its `s` hosts key — because this spec is about the phone. Cost if wrong: a follow-up.

## Done when

- [ ] With `desk` paired and `build-box` reachable from `desk`, Pocket lists `build-box`'s sessions, each named "build-box".
- [ ] For the same moment, the desk console and Pocket show every session in the same group and order. A Go test proves it: one fixture of two machines goes through the shared list code, and the console's rows and the phone's list come out in the same order. Swift reads the same fixture from `testdata/phone`.
- [ ] A tap on the `build-box` chip shows only `build-box`'s rows and its limits. A tap on `All` shows both machines.
- [ ] A tap on a row that asks opens the answer sheet. A tap on a working row opens the session.
- [ ] A `build-box` session opens, takes typed keys, scrolls with the ball, and ◂ returns home.
- [ ] With `build-box` off, its chip goes grey, and home shows "build-box: not reachable — desk tries again".
- [ ] Home shows no sidebar, no grouping switcher and no step ball.
- [ ] A full right swipe holds a row; the desk console shows it in HELD. Undo puts it back.
- [ ] Snooze 15 min holds a row; after 15 min it is back in its group on both screens.
- [ ] Kill asks first. Cancel leaves the agent running. Kill ends it, and the row leaves both screens.
- [ ] With a question waiting on build-box and nothing on desk, the island names that session and "build-box"; a tap opens its answer sheet; after the answer, the island shows the next waiting row or the quiet face.
- [ ] With the console open, no second SSH link to `build-box` exists (`ss` on `desk` shows one).
- [ ] A phone that sends an id or host that `desk` did not list gets "That session is not on this list", and no pane opens.
- [ ] Home with 40 sessions on two machines scrolls with no dropped frames on an iPhone 13 (Instruments, Animation Hitches: none over 33 ms).

## Cold read

Cold read: 2026-12-03, 1 fresh reader. Blocker 0, major 8, nit 5. Fixed 11, contested 0, for the person 2, declined 0. Changed after the read: The experience, Non-goals, Anti-goals, Rulings, Calls to check, Done when (the owner's answers). Second read: 10 left (blocker 1, major 5, nit 4), sent to the owner with the request for approval:
- Blocker: the service dialing the machines pulls in the console's own links (acts, chat watch, jumps, host-key prompt). That sets the scope.
- Major: the phone's rules live mostly in `ios/MatchbloxKit/Sources/MatchbloxKit/Cards.swift`, too.
- Major: how a direct pairing matches a host in `desk`'s config, for the dedupe.
- Major: how a relayed open names its host, and whether `CodeRefused` serves as "not on this list".
- Major: no done-when lines for relayed notifications, the older-desk notice, long press, the headless head, the direct-pairing notice, or reconnect.
- Major: the host order and the wait times the service uses for "same order".
- Nits: the `ws-1` term; what the Swift fixture test asserts; the 40-session check needs a device; `Asks` vs `Ask`.

For the person: the phone's own marks (Calls to check, first item), and the chip chosen at launch (Calls to check, second item).
