# The sessions the owner works in come first in each group

Issue: #656

## Who, and the moment

The owner runs many agent sessions on two machines. They switch between sessions all day, from the console in tmux, from Pocket and from the Mac app. Each group of the list (Needs you, Working, Quiet, Held) is in need order today, so the few sessions they work in sit between ones they have not touched for days. They look for their working set at every switch.

Evidence: #656, the owner's rulings of 2026-12-07.

## Why it matters

A switch costs a scan of the whole group instead of a glance at its top rows. With 20 or more sessions, the owner scans past most of them several times an hour (estimated, not measured).

## The experience

1. The owner types into a session through the morning. Within minutes, not seconds, it climbs to the top of its group, on every screen.
2. While the owner reads or uses a list (the pointer is over it, or a row is selected and in use), that screen does not reorder for use.
3. When the owner looks away (the pointer leaves the list, the app goes to the background, or 5 s pass with no input on that screen), the waiting moves slide in with a short animation. No row jumps.
4. A session that starts asking lands in Needs you at once, frozen screen or not: that is news. Group changes animate too.
5. Yesterday's busy session fades by the next morning; a session used all day ranks above one touched once a minute ago.

When it goes wrong:

- A host sends no use (an older matchblox). Its sessions rank as unused, after the used ones, in today's order. Nothing breaks.
- The use record is lost or unreadable. The order falls back to today's need order and builds again from new use. The service logs one line.

## What counts as use

Each host counts the use of its own sessions, where the use reaches it:

- **Typing:** anything the owner sends into the session: every console act that types into a pane (answer, message, paste, pick, choose, keys: `paneActs` in `internal/service/hands.go`), an answer from a notification (`internal/push`), and pane-stream input from Pocket or the Mac app, relayed or direct. One act counts once. Pane-stream input arrives as raw keys: a message that holds a Return (CR) counts as one send; other keys count as active minutes, like focus.
- **Looking:** a pane stream opened on the session, from Pocket or the Mac app (a selection opens one). A re-open on reconnect (an open with a resume point) does not count.
- **Active minutes on a stream:** each minute in which an open stream sent input counts like a minute of tmux focus. So an hour of work in the Mac app weighs the same as an hour in tmux.
- **Focus in tmux:** each sample, the pane each attached terminal shows, when that terminal had a key in the last minute (`client_activity`). Keys typed straight into a pane never reach matchblox; focus time stands for them. A terminal left on one pane overnight does not count: it has no activity. The console's own pane is not a session and does not count.

## The score

- Each event adds a weight to the session's score: a send 3, a look 1, each active minute (tmux focus or stream input) 1 (the builder may tune the weights; the ratios are the ruling).
- The score decays with a half-life of 2 hours. Use all day outweighs one touch now; last night's use is near zero by the morning.
- The score belongs to the session id (else the pane), so a renamed or moved pane keeps it.
- The host keeps the scores in its state directory and saves them at most once a minute and at stop, so a restart keeps them. A session gone for 24 hours is dropped.

## The order

- The groups keep their order and their rules. Use orders the sessions **inside** a group, in every group, Needs you too (the owner, 2026-12-07).
- Ties, and sessions with no use, go by today's need order: the oldest wait first in Needs you, the newest activity first in Quiet and Held, then name, then host.
- **The order settles on the host.** The host publishes each session's settled score (a number, comparable across hosts: every host uses the same formula) in its state. At most every 10 minutes the host recomputes; a session's published score changes only when its live score is at least 1.5 times, or at most 1/1.5 of, the published one. The margin is per session, so it holds across hosts and groups alike: a published score moves only in clear steps, at most every 10 minutes, and two near sessions cannot swap back and forth. Every list built from the states (the console, its sidebar, the phone list, the Mac app) gets the same order with no clock of its own.
- `desklist.Build` takes the published score as the first key inside a group (higher first), before `needOrder`. It stays a pure function of the hosts' states.
- **Chains:** a chain sits by the highest score of its listed matches; the head row takes that score. Ranking happens before `together()`, which keeps a chain's rows together at that place.

## Screens freeze while in use

The desk owns one order. Each screen only waits to show it:

- **Console list and sidebar:** while a row is selected and the person pressed a key in the list in the last 5 s, the console keeps its drawn order for moves inside a group. Then it draws the new order.
- **Pocket and the Mac app:** while the list is touched or under the pointer, and for 5 s after, the app keeps its drawn order for moves inside a group. Then it animates to the new order. On iPhone, the slide-in list holds while it is open.
- A move between groups never waits.

## Non-goals

- No setting to turn the order off, no pins, no manual reorder.
- No use shown in the list (no counts, no heat marks).
- No change to the groups, their order or their rules.
- No use sent off the owner's machines.

## Anti-goals

- A row moves under the pointer or the selection for use (the owner, 2026-12-07).
- A session that needs the owner sinks below Working because it is rarely used (the owner, 2026-12-07).
- Two screens show a different order for more than a few seconds.
- The order shakes: two sessions with near scores swap back and forth.

## Surfaces

No sensitive surface touched in a new way. Checked: personal data (the record holds session ids and numbers, no text the owner typed), auth and pairing (no new message from a phone; use comes from messages the host already serves), command execution (none), file writes (one state file in the existing state directory, written atomically like the others).

## Approaches

- **A. The host settles the order (rare, clear moves).** All screens inherit it with no client work. A move can still land while the owner reads.
- **B. Live order, each screen freezes.** Responsive, but the list keeps shifting, and screens disagree often.
- **C. Both: the host settles, the screens also freeze while in use.** Picked by the owner, 2026-12-08, as the best UX: the order under the eye never moves for use, and the screens agree within seconds.

## Rulings

- 2026-12-08, the builder check's answers (calls by the builder, not the owner): published score with per-session 1.5x hysteresis, not a position; every act that types into a pane counts as a send; stream input counts a send per Return, else active minutes; reconnect re-opens don't count; a chain ranks by its most-used match.

- 2026-12-07: order inside each group; groups stay; typing, looking and focus count; frequency, not only recency; held sessions at the foot. Decided by: the owner (#656).
- 2026-12-08: approach C. Decided by: the owner.
- 2026-12-08: weights 3 / 1 / 1 per minute, half-life 2 h, recompute every 10 min, pass margin 1.5x, screen hold 5 s. Proposed by the builder in the approved design; the owner approved the design.
- 2026-12-08: design approved. Decided by: the owner.

## Left to the builder

- The record's file name and format, and the field name in the session's state.
- How the console detects "in use" exactly, within the 5 s rule.
- The animation curve on Pocket and the Mac app (follow the apps' existing list animation).

## Done when

- On two machines, the session the owner typed in most today sits first in its group, on the console, Pocket and the Mac app alike.
- A session that starts asking lands in Needs you at once, whatever its use.
- With a row selected and in use, an hour of use elsewhere moves no row on that screen until the owner looks away.
- After a service restart, the order is the same as before it.
- A pane focused overnight with no keys does not climb.

## Cold read

2026-12-08: a fresh reader (builder check) raised five questions: cross-host rank values, which acts count as typing, what one stream send is, whether an open stream earns over time, where chains land. All five settled above as builder calls; none needed the owner.
