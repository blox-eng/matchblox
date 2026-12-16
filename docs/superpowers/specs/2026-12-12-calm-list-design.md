# A calm list you can arrange

Approved by the owner, 2026-12-12. Part of PR 3 (chains in the list), because
chains help only when the list stays where the person put it.

## Why

The person lives in the session list. Today it moves under them:

- sessions jump between groups and places while they work;
- they cannot put a session where they want it;
- on a wide screen a tap opens a session but the sidebar stays, and
  the empty pane explains what to do.

## Goals

1. **A tap opens and folds.** On a wide Pocket (iPad) and in the Mac app, a
   tap on a session that asks nothing opens it and folds the sidebar away.
   ☰ brings it back. A tap on a session that asks opens it with its answer
   and keeps the sidebar, so the person can go on to the next one. A narrow
   Pocket (iPhone) does not change.
2. **No explanation text.** The Mac's empty pane says only "Select a
   session".
3. **Drag to reorder.** Drag a row in the Mac app. (The owner, 2026-12-13:
   Pocket keeps hold-to-open and has no drag; a hold that dragged broke
   it. Pocket shows the order the Mac sets.)
   The desk keeps one manual order; the console, Pocket and the Mac follow
   it. Inside a group the manual order leads, then the person's use, then
   need. A chain drags as one block and keeps its members' order.
4. **A calm order.**
   - A session that moves into Needs you moves at once: that is the alert.
   - A new or a gone session changes the list at once.
   - Every other change of place (out of Needs you, working ↔ idle, use)
     waits until the order has been still for 3 seconds. Each new change
     starts the 3 seconds again.
   - Output never moves a row; only a change of state and the person's
     sends count.

## Non-goals

- No list-wide "Manual mode" switch. The manual order and the Needs you
  lift work together: a session that asks goes up, and goes back to its
  place when it no longer asks.
- No drag on a narrow Pocket in this PR's first cut beyond what the system
  list gives; no console drag (the console follows the order).
- No freeze while the pointer is over the list.

## Approaches

- **Settle in each app (orca's way: a 3 s settle in the renderer).** Each
  screen could show a different order for 3 seconds. Not picked.
- **Settle on the desk, in `desklist` (picked).** One `Settle` state next to
  `desklist.Build`: every screen that builds the list (the console, the
  phone list, the island) shows the same order.
- **Freeze while the list has focus.** Orca found it unneeded; the 3 s
  settle covers it. Not picked.

## Decided

- Each session's place lives with it on its own host, next to state.json,
  as its use does; the desk merges hosts, so every screen sees one order.
  A session with no place sorts after the placed ones of its group, by use.
- A drop sends one act to the session's host: its new place, a number
  between its new neighbours' places.
- The person's own drag shows at once, with no wait.
- The settle window is 3 seconds (orca's `SORT_SETTLE_MS = 3_000`).

## Left to the builder

- The file format of the order store, and how a stale key (a session that
  is gone) is dropped.
- How the phone list and the island get a rebuild when a settle window ends
  with no new tick.
