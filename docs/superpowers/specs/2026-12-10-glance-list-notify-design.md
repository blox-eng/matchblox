# Glance, list, chains and notifications on Pocket

Status: draft for the owner's approval, 2026-12-10.

## Why

The owner glances at the phone to learn where every session roughly stands.
Today the lock screen and the island spend their width on a match that burns
for one 5 h window, chosen out of sight, and show only 24 dots. In the app the
list hides chains and lets held sessions float up. A buzz is one run-on line.
The owner wants all of it "super nice", in the focused way: one clear signal
per surface, nothing that competes with it.

## Goals

1. **Glance.** The lock screen and the expanded island show every session as
   one dot, red and yellow dots glowing, in the desk's order (busiest first
   once #656 lands). The 5 h limit shows as one thin, named bar per
   subscription.
2. **List.** Pocket's list draws chains as the TUI draws them, and a held
   session shows only in HELD, at the bottom, on every paired computer.
3. **Notifications.** A buzz has a title, a subtitle and a body in words;
   only asks interrupt; finished turns stop buzzing.
4. **Previews.** The last lines of a session show where the owner decides:
   when a row is pressed and held, in an expanded notification, and in an
   in-app banner.

## Non-goals

- No setting to bring the match back (owner, 2026-12-10: "B for sure").
- No new list order. The order is the desk's; #656 owns it.
- No live screen in a notification. It carries a snapshot.
- No change to the console TUI's look, beyond the held ruling below.
- Notification text on the Mac app: later, with #643.

## Anti-goals

- A dot whose colour means two things.
- A notification that says less than the list row it stands for.
- A buzz for something the owner need not act on.

## Rulings

- 2026-12-10, owner: approach B. The match retires from the lock screen,
  the island, the Smart Stack and CarPlay. One bar per subscription takes its
  place. Why: the match shows the fullest 5 h window of the subscriptions at
  work, so it jumps between subscriptions with nothing to say which one.
- 2026-12-10, owner ("lgtm" on the mockups): a held chain member shows only
  in HELD, tagged with its chain. Its chain shows a muted line in its place
  ("Held until 14:00 · below"). This restates the #677 ruling for chains.
  The desk list and the TUI follow it too, so the two never disagree.
- 2026-12-10, owner ("lgtm"): one preview, drawn the same in the list, the
  expanded notification and the in-app banner.

## The design

### 1. Glance (lock screen, island, Smart Stack, CarPlay)

- Dots take the full width. Lock screen and expanded island: 9 pt dots,
  as many rows as the sessions need, up to 3 rows (about 75 dots); past
  that `+N`. Compact island: 10 dots as today (the camera cutout limits it).
- Glow: `.waits` and `.works` get a halo of about 1.1× the dot's size at
  60 % (red) and 48 % (yellow). Quiet, ended and limit-stopped dots stay flat.
  The value is tuned on the device; the mockup's glow slider set the start.
- Limit bars: one row per subscription that has a 5 h window: its name, a
  3 pt bar of the used share, the percent and the reset time
  (`work 72% · 17:40`). A bar at 90 % or more turns red. The expanded
  island fits two subscriptions on one line; a third goes to `+1`.
- Layout, top to bottom: dots, limit bars, then today's line of who needs
  you next with its machine (`LineView`), and on the expanded island today's
  `Answer`/`Open` button. Those stay as they are. *(Call.)*
- The Usage face (`UsageFace.swift`, chosen in Island settings) stays as it
  is: out of scope. *(Call.)*
- What `LimitMatchView`, `LimitBurn`, `limitMatch`, `limitSmokes` and
  `limitMotion` drew goes. A limit that stopped the agents still shows as
  today's `Back at 17:00` line and its blue dots.

### 2. List

- **Chains.** A chain of two or more present matches is drawn as one block:
  a head line `≋ <chain> · step 2 of 3 · 3 matches`, then its members, each
  with `├`, the last with `└`, as `chainHead` and `linkOf` draw them in the
  TUI. The block sits in the group of its neediest member (desk rule,
  unchanged).
- **Counting.** A held member is not present: a block needs two or more
  members that are not held. `step N of M` counts every step of the chain.
  With one member left the row is a plain row tagged `≋ <chain>`, with the
  muted held line under it. A held head goes to HELD like any member; the
  head line stays with the chain. *(Calls; the same rule in desklist, the
  TUI and Pocket.)*
- **What the head line carries.** As `chainHead` draws it: name, step,
  match count, `+ N wait` for members waiting to recover, and a headless
  head with no members. `PhoneChain` gains `id`, `step`, `steps` and
  `waits`. *(Call.)*
- **Data.** `PhoneSession` gains what the block needs and today's payload
  lacks: the chain's id, whether the row is the chain's head, and the step
  (`step` and `steps`). The desk fills them from the same `desklist` row the
  TUI draws, never from `doc.Chains` order. The old `Chain` name stays for
  old apps.
- **Held.** `desklist.NeedGroup` no longer lifts a held member into its
  chain's group: a held session is always in HELD. Fix: `phonelist.go:65`
  sends `NeedGroup`'s group, which is `min(Held, chain need)`.
- **Several computers.** Pocket merges sections in `DeskList.groupNames`
  order (NEEDS YOU, WORKING, QUIET, HELD), not in arrival order. The Mac
  list uses the same sections. Fix: `NeedsYouModel.add`.
- **Rows.** Needs-you rows are cards: the glowing dot, the session name, the
  ask in words ("Wants to run make migrate", "Asks you a question"), then
  `machine · branch` muted. Working rows are one line. Quiet and ended fold
  into one line each (`15 quiet`, `6 ended`) that opens on a tap. "Ended"
  is the QUIET rows whose dot is `d` (turn ended); the phone splits them,
  the desk sends four groups as today. *(Call.)* These row changes land in
  PR 3.

### 3. Notifications

- The sealed buzz carries fields, not one line: `title` (session name),
  `subtitle` (`chain · machine`, either may be missing), `body` (the ask in
  words: "Run this command?" plus the command, or the question's text), and
  the preview lines (part 4). The Notification Service Extension sets
  `title`, `subtitle` and `body`; an old desk that sends a bare line keeps
  working.
- `thread-id` is the session, so one session's buzzes stack together.
- What buzzes: a command approval, a question, a menu and a plan approval,
  as `time-sensitive`. A review buzz (`ReviewBuzz`) stays, as `active`, not
  time-sensitive. A finished turn that later asks buzzes then, as an ask.
  *(Call.)*
- A finished turn no longer buzzes; it updates the Live Activity.
- Approve and Decline stay on command asks, as today.

### 4. Previews

- **The lines.** The last 12 non-empty lines of the session's pane as plain
  text; the lines of the ask are marked so the phone colours them. The desk
  reads them when it sends the buzz: `capture-pane` for its own sessions,
  and over the existing link for a machine it relays (the link already
  streams panes to Pocket). The state doc does not carry pane text.
  *(Call.)*
- **List.** A press and hold on a row opens the native context menu with the
  preview above it, and Approve, Decline (for an ask), Open session and
  Hold until later. Its lines come from the pane stream Pocket already has.
- **Expanded notification.** A Notification Content Extension draws the
  sealed lines above Approve and Decline. The lines travel sealed in the
  buzz: the extension never connects to anything. The whole APNs payload
  stays under 4 KB; the desk cuts lines to fit.
- **In-app banner.** While Pocket is open on another screen, an ask slides
  in from the top: dot, `<session> asks`, the command, `Answer`. No sound.
  It leaves when the ask is answered anywhere.

## Order of work (one PR each)

1. Held always in HELD (#683), and section order with several computers (#684).
2. Glance: B and the glow.
3. Chains in the list, with the `PhoneSession` fields.
4. Notifications: fields, threads, only asks buzz.
5. Previews: list, expanded notification, in-app banner.

Each Pocket PR merges only after the owner approves its TestFlight build.

## Left to the builder

- Exact glow radius and opacity on a device.
- Which of the `IslandLook` match tests become bar tests.
- The banner's animation.
- How the desk cuts preview lines to fit 4 KB.
