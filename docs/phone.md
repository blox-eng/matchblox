# The phone

On a phone, the console is the control pane: you connect to it, not to
tmux. You see who waits, the context of each session and the load. You go
into a pane and back without tmux keys.

## Needs you

Pocket opens on **Needs you**: one list of every session on the computer
you paired and on each machine it reaches. It is the desk's own list, in
the desk's own order. You answer or open each session from this one
screen.

```
 ● desk   ● build-box   All                           ⚙
 5h 42% · week 18%
 NEEDS YOU 2
   ✻ api-fix   desk · 4 min        Run the migrations?
   ✻ docs      build-box · 1 min   Allow the edit?
 SHIP 2
   1 ✻ kindle-web      desk · 1 h       #214 merge?
   2 ✻ ember-billing   desk · 3 h       #219 behind
 WORKING 3
 QUIET 4
 HELD 1
```

- The groups are the console's: `NEEDS YOU`, `SHIP`, `WORKING`, `QUIET` and
  `HELD`, with the same order inside each group and the same chain heads:
  your own order first, then the sessions you use most (see
  [The list](console.md#the-list)). Rows wait until the list has been
  still for 3 seconds before they move, so working sessions do not
  shuffle it; a session that starts asking moves up at once.
- **`SHIP`** is the work that waits to merge, with a number for its turn. Its
  rows are in no count of what needs you, on the island too. See
  [The merge queue](ships.md#the-merge-queue). An app or a host older than
  `SHIP` shows the groups it knows: a ready merge is then in `NEEDS YOU`, and
  in `QUIET` after a day.
- **Your own order** comes from the Mac app: drag a session there, and
  Pocket shows it in the same place. In Pocket, a hold on a row still
  opens its session.
- **A chain** is a block: a head line, `≋ hearth · step 1 of 3 · 2`, and
  its sessions under it, linked by `├` and `└`. A held session of the
  chain sits in `HELD` and leaves a faint line in the block, `Held until
  23:30 · below`. A chain with one session left is a plain row with its
  chain's tag.
- **`QUIET` folds** into one line each for sessions at rest and sessions
  whose turn ended: `3 quiet`, `1 ended`. Tap a line to open it.
  While your finger is on the list, its rows keep their places; they
  slide to the new order five seconds after you let go.
  The desk builds the list once, for its console and for the phone, so a
  session sits in the same group on both. See [The list](console.md#the-list).
- A row shows its agent's mark, its name, its machine and age
  (`build-box · 1 min`), and what it asks or last said. A held row says
  until when, such as `Held until 14:30`.
- A change that waits for your review is a row of `NEEDS YOU`, right after
  its session, with its commits, files and why. A push that changes no file
  but rewrites history also counts the commits it drops: the review's
  `drops` field, which an older Pocket ignores. A tap opens the review. See
  [Review before the push](review.md).
- Each review opens exactly its own change, also when two sessions share a
  checkout or an agent pushed from a worktree. A review the agent pushed
  past says so, and one that left the list says it is done: neither opens
  another change.
- A branch the agent pushed and you did not approve yet is a quiet row
  right under its session, in any group: `Ready for review · 3 commits ·
  2 files · +14 −3`, or `Rewrites history · drops 2 commits · …`. It adds
  no count, no buzz and no badge, and blocks nothing. A tap opens its
  change; `approve` sends the agent the review ok line after Face ID, and
  the row goes. A review of a checkout no live session is in sends no row:
  it waits on the desk until a session starts there.
- A group with no session draws nothing. With no session at all, the list
  says `No sessions`.
- Pocket keeps no marks of its own. A session leaves `NEEDS YOU` when the
  desk says so.
- One Face ID prompt opens every paired computer. If you cancel it, the
  screen says `Face ID did not unlock. Tap Try again.` Tap `Try again` to
  ask once more for all of them.

### Every machine through the desk

The phone pairs with one computer, here `desk`. Every machine in desk's
hosts file (the hosts you added with `matchblox connect`, see
[Remote hosts](remote.md)) shows through it. It is one hop: Pocket shows
desk's sessions and those of each machine desk lists, not the machines
those machines reach. Desk carries everything between the phone and
`build-box`: the list, the panes, your answers and acts, and the buzz of
each wait. The phone holds no key to `build-box`, and desk's ssh key never
reaches the phone.

- A machine that you also paired directly shows once, through desk.
  Settings (`⚙`) then says `build-box now comes through desk`, with
  `Remove the direct pairing`. It asks first: `remove` or `keep`.
- Pocket hands a machine to desk only when desk vouches for the host key
  you paired with, and desk lists the same sessions as `build-box` itself.
  Until then, the direct pairing shows `build-box`, and desk's rows for it
  stay hidden.
- The console's own views (hidden hosts, `s`, the search) stay on the
  console. They never change the phone's list.

### Machine chips

The chips sit at the top: one for each machine, then `All`. Pocket opens
on `All`.

- A chip's dot says whether its machine is reachable now.
- A tap on a machine's chip shows only its rows, and its limits under the
  chips: `5h 42% · week 18%`. `All` shows every machine, with the limits
  of the computer you paired.
- Two machines with one name read `build-box via laptop` on the chip of
  the one that comes through `laptop`.
- `⚙` at the right opens Settings: your computers, pairing, Live Activity,
  text size and `Raw console`.

### Tap or hold a row

- A tap on a row whose agent asks (a question, a menu, a permission) opens
  the answer sheet.
- A tap on any other row opens its session straight away. See
  [Open a session](#open-a-session).
- A long press always opens the session, also on a row that asks.
- A chain head with no pane opens nothing. Pocket says
  `This chain runs without a pane`.

### Answer in two taps

- The sheet shows the question or the last words, the last lines of
  output, and `Open session ▸`.
- For a question, the sheet lists the options. Tap an option to mark it:
  the sheet says `tap again to send`. Tap the same option again to send
  it. A tap on another option moves the mark. The answer goes to the
  row's own machine, through desk for `build-box`.
- For an approval, the sheet has no answer buttons. Approvals are answered
  in the session, where the full command shows. Tap `Open session ▸`.
- If the question changed before your answer landed, the sheet says
  `This question is gone.` and what the session asks now. Nothing is
  typed.
- If the session's pane does not show the question (it is scrolled, or in
  copy mode), the sheet says `The pane does not show the question now;
  nothing was typed. Tap again to send.` The mark stays.
- If the computer refuses the answer, the sheet says why and keeps the
  mark. Tap again to send again.
- Swipe the sheet down, or tap outside it, to close it.

### Swipe to hold, snooze or kill

Swipe a row, as in Mail. Each swipe acts on the row's own machine, so the
console shows the same result.

- **Swipe right: `Hold`.** A full swipe holds. The row moves to `HELD`, and
  `Held` shows with `Undo` for 5 s. On a held row, the right swipe is
  `Let go`.
- **Swipe left: `15 min`, `Snooze` and `Kill`.** A full swipe snoozes for
  15 min. `Snooze` offers `15 min`, `1 h` and `Until it asks again`. A
  snooze is a hold that lifts itself: the row waits in `HELD`, then goes
  back to its group, and a row that asks then buzzes. `Snoozed 15 min`
  shows with `Undo` for 5 s.
- **`Kill` is never a full swipe.** It always asks, such as
  `Kill api-fix on build-box?`, with a red `Kill` and `Cancel`.
- A swipe never answers and never types a key. If the session ended
  meanwhile, Pocket says `That session ended`.
- A chain head with no pane has no swipes. VoiceOver offers the same acts
  in its actions.

### When a machine is out of reach or out of date

- When the computer you paired sleeps or its connection drops, Pocket
  tries again as the console does: 1, 2, 4, 8 s apart, then every 10 s,
  for as long as it is open. For the first 20 s the computer says
  `connecting` and its rows stay as they are. After that its chip's dot
  turns grey, and its rows stay, dimmed, with a line such as
  `Can't reach desk yet · seen 4 min ago`. Pocket sends no answer to a
  computer that is not connected. The rows come back to life with no tap
  when the computer answers.
- When desk cannot reach `build-box`, its chip's dot turns grey. Under
  `All` its rows go, and one line says
  `build-box: not reachable — desk tries again`. On `build-box`'s chip the
  line adds desk's reason, such as `host key changed: check it on desk`.
  An unreachable machine never shows as an empty list.
- Pocket stops trying only for what you must fix, and says the fix with
  `Try again`: a new host key (`desk has a new host key. Run matchblox pair
  on desk again.`), a key the computer refuses, or a computer it never
  reached (`Can't reach desk. Open it to check its address, then tap
  Try again.`).
- A desk that runs an older matchblox sends no list of other machines.
  Pocket shows `Update matchblox on desk to see every machine`, above the
  sessions that desk still sends.
- A computer far older than Pocket gets
  `Update matchblox on desk for the native list`. When Pocket is the older
  side, the line says `Update Pocket for the native list of desk`. Pocket
  never opens the console in its place. With `Raw console` on, tap the
  line to open that computer's console.

## Open a session

A tap on a row that asks nothing, a long press on any row,
`Open session ▸`, a buzz or the island opens that session's own pane, with its screen and up to 2000
lines of its history already drawn. No list, no console and no cover come
first. Pocket names the session by its phone id, so a session past 9, or
one with no number, opens the same way. One session is open at a time: a
new one closes the one before.

- **The top bar** has the sidebar button, the session's name and its
  computer, such as `api desk`. While the pane takes a moment, a line
  says `Opening api on desk…`.
- **The list:** on an iPhone, the session fills the screen. Tap the
  sidebar button, or swipe in from the left edge, and Needs you slides in
  over it. Tap another row to switch, or tap the dimmed edge to put the
  list away. On an iPad, Needs you is a sidebar at the left: a tap on a
  session that asks nothing opens it and folds the sidebar away, and the
  sidebar button brings it back. A session that asks keeps the sidebar
  beside its answer. The Mac app does the same.
- Open the matchbox tray and tap `BOX` to go home; the keyboard goes
  down with it.
- **Scroll** with your finger, as in any iOS app: the swipe coasts, and it
  goes back through the pane's history. The match head on the belt
  scrolls too, and a pinch makes the text bigger or smaller. Typing brings
  the pane back to its bottom.
- **Select and copy:** press and hold on a word to select it, and drag with
  the same finger to select more. Drag a handle to adjust it. When you
  lift, the menu offers Copy, `Open link` for a link in the selection, and
  Paste. At the very left edge of the screen the swipe back wins, as in
  Safari and Mail: hold a little further in, then drag the start handle to
  the line's first letter.
- **Links:** tap a link. The phone offers `Open in Safari`, `Copy link` and
  `Cancel`, as in the console. A tap never clicks in the agent.
- **Type:** tap the keyboard icon on the handle row. The pane shrinks above
  the keyboard and the belt, and the agent draws its input line in the rows
  left, so what you type stays in view. Keys, the belt and the match head
  reach this session only.
- **The key row:** the belt rests on `◂ ↑ ↓ ⏎ Esc ^C`, so interrupting an
  agent is one tap. `Tab` and the rest of Steer come one page on. See
  [The key belt](#the-key-belt).
- **Lock and return:** away from Pocket, the pane is hidden, so the app
  switcher shows none of it. Pocket keeps its link for 30 s in the
  background, then hangs up. When you come back, the same session shows,
  caught up with what you missed, with no blank frame. Face ID asks again
  only after 5 minutes away.
- **A dropped link:** the screen keeps its last frame, dimmed, with
  `Can't reach desk · trying again` and `Try again`. No key is sent while
  it is dimmed. Pocket tries again by itself, and the screen comes back
  live when the link does.
- **A session that ends** goes back to Needs you, with a line such as
  `api ended on desk`.
- **When it cannot open,** the screen says why and what to do, in place of
  the pane, with `Try again`:
  `api runs outside tmux on desk. Run it inside tmux to open it here.`,
  `Pocket holds 8 sessions on desk. An unused one closes within 30 s; then tap Try again.`,
  `Can't open api on desk: <the computer's reason>. Tap Try again.`, or a
  line that names what to update:
  `Update matchblox on desk to open sessions in Pocket`,
  `Update tmux on desk to 3.2 or later to open sessions in Pocket`, or,
  for a computer newer than Pocket,
  `Update Pocket to open sessions on desk`. The computer needs matchblox
  0.74.0 or later and tmux 3.2 or later.

### A session on another machine

A `build-box` session opens like a `desk` session: the same screen, belt
and back key. Desk carries its pane, keys and copies.

- The top bar and the opening and ended lines name `build-box`. The lines
  about the phone's own link (`Can't reach desk`, the 8-session cap)
  name desk.
- When desk loses `build-box` while it is open, the screen dims under
  `build-box dropped — reconnecting`. It comes back live with no tap when
  desk reaches `build-box` again.
- When desk ends the stream for good, the screen says desk's words, with
  `Try again`: `build-box is not in this desk's hosts`, or
  `build-box is not reachable:` and the reason.
- A session or machine that desk did not list for this phone does not
  open. The screen says `That session is not on this list`.
- An older matchblox on `build-box` says
  `Update matchblox on build-box to open sessions in Pocket`.

### On the desk

The phone never moves the desk's terminal. While the phone shows a pane,
that agent's window takes the phone's size, shows that pane alone (a split
window zooms it), and the window's tmux status line ends with `on Pocket`.
When the phone leaves the session, or within 30 s after its link drops,
the window gets back its size, its zoom and the pane that was active.

### Raw console

`Raw console` in Settings (`⚙`) turns on the old way: a computer opens the
matchblox console on its list, and you drive it with the belt. A computer
in Settings, a row, a buzz and the island each open that computer's
console on its list; pick the row and press Return, as on the
desk. The session screen never shows in this mode.

It is off by default. Off, no screen shows the console, and a computer in
Settings opens Needs you. Turn it off while a console is open under
Settings, and that console closes. Pocket
never switches between the two by itself.

## The matchblox app

**Matchblox Pocket** — the matchblox app for iPhone and iPad — is in beta on
TestFlight: [join First Strikers](https://testflight.apple.com/join/t2rtbjHz).
Install the TestFlight app, open the link, and it installs. You can also build
it yourself on a Mac with Xcode: see
[ios/README.md](https://github.com/blox-eng/matchblox/blob/main/ios/README.md).
Without the app, use [Without the app](#without-the-app).

The app pairs with one scan. It needs no account and no password. Build
the app again with each release that changes the pair link: an older app
cannot read the new code.

1. On the host, open the console and choose the door "Pair a device", or
   `+ pair a device` under `DEVICES` on the Machine tab. Or run:

   ```sh
   matchblox pair
   ```

   matchblox shows a box with a QR code on its label. The code works once.
   It expires after 5 minutes. `c` copies the link. `esc` stops, and the
   code no longer works.
2. In the app, point the camera at the code. The scan is the consent: there
   is no form and no Pair button. The box on the phone catches the code and
   opens, at the same time as the box on the host. The app names the device
   after the phone: `iPhone` or `iPad`. A second one is `iPad 2`.
3. The console of the host slides in. On the host, the page says that the
   device is in, then what it did first.

If the camera cannot read the code, copy the link with `c` on the host, and
tap `Paste` in the app. The Camera app also opens the link.

A host can have a name that the phone cannot reach, such as its name on
your home network. Run `matchblox pair --address <host>`. The console pairs
on port 22. If sshd listens on another port, run `matchblox pair --port <n>`.
If the app says `Can't reach <host>.`,
type the address that the device can reach, then tap `Try again`.

The host stops before it shows a code if sshd cannot use the one-time key.
It says so, with the fix, when Tailscale SSH answers on the address that
the code names, or when it can read that sshd uses a different
`AuthorizedKeysFile` than `~/.ssh/authorized_keys` (`sshd -T`, or the global
line in `/etc/ssh/sshd_config`). Turn Tailscale SSH off, or run
`matchblox pair --address <host>` with an address that OpenSSH serves. Or
set `AuthorizedKeysFile` to `%h/.ssh/authorized_keys`, reload sshd, then
pair again. In the console, Enter only helps after `tailscale set
--ssh=false`; for `--address`, quit and run `matchblox pair` in a terminal.
If Tailscale SSH still answers, the app says that the host refused this
connection (with Try again for another address), not that it did not answer.

Pairing is not the whole story. With Tailscale SSH still on
(`tailscale debug prefs` shows `"RunSSH": true`), a connection to the
host's MagicDNS name or Tailscale IP on port 22 is answered by
tailscaled, not OpenSSH. Permanent laptop and phone keys in
`~/.ssh/authorized_keys` — including their `restrict` option and
ForcedCommand (`matchblox gate …`) — are ignored on that path. Anyone
Tailscale SSH admits gets what that policy allows, not the gate. Turn it
off with
`tailscale set --ssh=false`, or connect on an address and port that
OpenSSH serves (`matchblox pair --address` / `--port`, or the same in the
app). A Tailscale ACL can limit what Tailscale SSH allows; it does not
run ForcedCommand. `matchblox serve`, `matchblox status`, and
`matchblox setup` warn when Tailscale SSH is on.

If the app says "This code was used or expired", open Pair a device on the
host again, or run `matchblox pair` again, and scan the new code.

When a device pairs, the host shows its name and fingerprint. If it is not
yours, remove it at once: press `x` on it in `DEVICES`, or run
`matchblox devices rm <fingerprint>`.

A device sees `DEVICES` in its console but cannot pair or remove: it says
`Pair from the host's own terminal.` or `Remove devices from the host's own
terminal.`

### Use the app

- Each time the app opens, Face ID or the passcode unlocks the key. The key
  stays in the Secure Enclave of the device. Each host has its own key.
- With no host, home opens: pair a host or try the demo. With a host,
  the app opens on [Needs you](#needs-you). `⚙` there opens home, the
  Settings that list the hosts. Tap a host to open Needs you (its
  console, with `Raw console` on), or `+ pair a host` to add one. From a live console, pull the drawer and
  tap `BOX` (or tap `Hosts` on the cover) to open home. `‹ host` returns
  to that console.
  Home also holds Live Activity, text size, privacy and sponsor.
- If the app says `Can't reach <host>.` and `New address?`, type the
  address that the device can reach, then tap `Try again`. The pairing
  stays.
- If the app says that the host has a new host key, the app does not
  connect. Check that the change is yours, then run `matchblox pair` on the
  host and scan the new code. A host key that does not match at pairing
  gets the same message, and the app shows the Address field: the address
  reaches another machine.
- When you quit the console, the app says that the console ended. Tap
  `Open again` to open it, or `Hosts` to go to the list.
- The console opens on the list. Tap a row to open its chat, and `◂` to
  come back. Tap an option of its question to mark it, and tap it again to
  send it. Long-press a row for its menu. See
  [The list](console.md#the-list).
- Inside tmux, the console may have the agent's own pane beside the list.
  On a phone one pane shows at a time: a tap on a row shows the agent
  full screen, and `◂` goes back to the list. The phone and the desk share
  one view, so a choice on the phone changes the right side of the desk.
  See [Keys](keys.md#the-agent-beside-the-list).
- While the console shows Sessions or Machine, the key belt is on its
  Board layout. Home is `◂`, then the keys of the chosen session
  (`1 answer`, `p merge`, `y go`), then `↑ ↓ ⏎`. The rest of the belt has
  `c copy reply` first, then `⌃o expand` and the list's keys: `s hosts`,
  `g chain`, `/`, `m menu`, `z park`, `N new`, `⇥ machine`, `x kill`,
  `?` keys, `,` machine, `t` shell and `D` diff. With a short card,
  `c copy reply` shows at rest. These keys act on
  the chosen session while you write in its line too. A letter you type
  on the keyboard types. While the line holds text, a digit types, so the
  digits are dim, and in the line `↑ ↓` are dim too. A key that does not
  apply is dim and sends nothing. In a pane, the belt goes back to the
  layout it had there.
- A tap on the belt is its own signal, and it names its phone. So with a
  desk and Pocket on one console, the belt's taps still act. On a phone,
  `Esc` then a quick letter types the letter in the line. `⌥` and a
  letter types it too: `⌥s` does not open the room there. A tap on
  `y go` does not give the go. The first tap arms it: a notice says what
  the go does, for example `y again gives the go: merge #4556`. Tap `y`
  again to give the go. Any other key or tap disarms it. While the
  consent box shows, the belt is `◂`, `y runs` and `esc cancels`: a tap
  on a row is never consent.
- **Text size:** pinch the terminal, or tap − or + on the `text` line of
  home. The size goes from 9 to 24 pt, and the phone keeps it for every
  host. The host gets the new columns and rows.
- **Back to the bottom:** after a swipe scrolls an agent's pane up, a `↓`
  button shows at the bottom right. Tap it to go back to the live output:
  tmux leaves its copy mode. A key you type hides it too.
- **Copy the last reply:** tap `c copy reply` on the Board layout. The
  console copies the chosen session's last message, whole, and the phone
  says `Copied`. The phone takes a copy from the host only in the 3 s after
  that tap or a key you type, and only up to 1 MB. The copy stays on this
  device.
- **Links:** tap a link in the terminal. The phone shows the link with
  `Open in Safari`, `Copy link` and `Cancel`. Only an http or https link
  opens; any other link can only be copied. A tap off a link clicks as
  before. An agent draws a long link over several lines: a tap on any of
  them gives the whole link.
- **Select a link:** press and hold, then drag over text that holds a
  link. `Open link` shows at the bottom left while the selection holds
  one; a tap on it offers the whole link, as a tap on the link does. Text
  around the link, and a list beside the pane, stay out of it.
- A swipe on a host in the list removes the host and its key from the
  device. It does not remove the key on the host. Run
  `matchblox devices rm <name>` on the host for that.

### Try a demo

Only a phone with no host offers the demo: home shows `try the demo` under
pair, and the scan shows `Try a demo`. Once a real host is paired, the demo is
gone and no screen offers it again. The demo's own scan turns on no
camera and asks for no permission. On a fresh install, home opens first;
`try the demo` works with or without the camera. Then the app saves a host
called `demo`.

The demo opens on Needs you, with the sessions of two made-up machines,
desk and build-box, both through desk. An answer there makes its session
work, and a swipe holds, snoozes or kills as on a real desk. Tap a session
to open its pane: what you type there shows on its prompt. With
`Raw console` on, tap desk in Settings for the console demo.

The console demo runs the real console on a made-up machine inside the app. It needs no
network and starts fresh each time it opens. The list opens with
flint-auth first in `NEEDS YOU`. Tap it to open its chat, with the options of
its question. Tap an option to mark it, then tap it again to send it.
flint-auth moves into `WORKING`. When
that agent finishes, a sheet says
`Your agents wait the same way.` It shows the line
`curl -fsSL https://matchblox.sh | sh` with `Copy`, and these buttons:

- `Send to my computer` opens the share sheet with the line and the link to get
  started.
- `Pair a host` goes to the pairing screen.
- `Keep looking` closes the sheet.

A tap on the demo does not raise the keyboard. The key belt's keyboard button
does. A layout you pick in the demo is not saved. If you quit the console, the
ended screen offers `Open again`, `Pair a host`, the line and `Send to my
computer`.

The phone cannot go into tmux, connect to another host, pair a device, update,
merge, make a worktree, clone, or send `^C` in the demo. The demo answers
`This is a demo. Install matchblox to do that.` Pairing a real host removes
`demo`, and the demo never shows beside a real host.

### Remove a device

To remove a device, press `x` on it in `DEVICES` on the Machine tab, and
type `y`. Or run `matchblox devices` on the host. It lists each phone and
laptop that opens the host. Then run:

```sh
matchblox devices rm <name>
```

You can give the fingerprint instead of the name. See
[Remote hosts](remote.md#see-and-remove-the-devices-of-a-host).

## Talk to the stoker

The match sits at the bottom of Needs you, the list Pocket opens to: a small
dark sphere with one flame inside.

- Hold the match and ask. Let go to send. The microphone runs only while your
  finger is down.
- A panel rises over the list. The stoker answers aloud, and your words and
  its answer show in the panel. Tap the panel to close it. It answers
  three questions from what the phone already shows:
  - "Who waits for me?" names the sessions that need you.
  - "How are my limits?" names your busiest window and when it resets.
  - "How are my sessions?" counts them on your machines.
- When a session needs you, the match stays at rest and the phone taps
  twice. The list above already shows which one.
- Orders by voice come next. Until then, the stoker says what it can answer.

Speech becomes text on your iPhone and never leaves it. This needs iOS 26.
See [Privacy](privacy.md).

## The buzz and the island

With the app closed, the phone buzzes when an agent waits, and a Live
Activity (the island) shows your sessions on every machine and your limit.
It needs iOS 18, and the host must run `matchblox serve`: the door "Keep
matchblox running" in `matchblox setup` keeps it running with no console
open. The door is done once the unit runs; while a console's service holds
the socket, the unit's one waits and takes over when it stops. The app
registers with the host each time it opens, after Face ID or the passcode.
Nothing connects to a host from the background.

- **The buzz:** a new wait, when a session asks for a permission or a
  choice, or a finished turn. It plays a short pinch hiss. At most one buzz
  each 30 s for each machine; a wait goes before a finished turn. A wait
  on `build-box` buzzes through desk and names `build-box`; an answer from
  the buzz goes back to it through desk.
- **The island:** the Dynamic Island, the lock screen, the Watch Smart
  Stack and CarPlay show two things. One dot for each session, in the
  desk's order, on every machine: it waits for you (red), works (yellow),
  rests, finished its turn, or a limit stopped it (blue). Red and yellow
  dots glow. The lock screen, the expanded island, the Smart Stack and
  CarPlay show the dots across the full width, in up to two rows: as many
  as fit, then `+N`. A screen too short for two rows of dots or accounts,
  such as a small Watch, shows one row of each. Past what fits, the waits get the places first, then
  the sessions that work, then the finished ones, then the idle ones;
  the dots shown keep the desk's order. And one bar for each subscription's 5 h
  window, with its name, the share used and when it resets, such as
  `work 72% · 17:40`; a bar turns red from 90 %. The expanded island fits
  two bars, then `+N`. The lock screen shows two bars a line, and one
  session less that needs you for each line of bars. The Smart Stack and
  CarPlay show one bar. When a limit stops the agents, the line says when
  they come back, such as `Back at 19:50`.
  The compact island adds `╿ N` beside the camera when N sessions need
  you, else `✦ N` when N work. The expanded island and the lock screen add
  the next session that needs you, with its machine and what it wants
  (`asks to run a command`, `asks you a question`, `finished its turn`,
  `waits for your review`). A new wait, done or out goes at once. The
  Usage face moves when a window changes by 2 % or more, or resets, at
  most each 5 minutes. A wait breaks through the Usage face for 60 s.
- **A tap goes to the next session that needs you,** on any machine:
  after Face ID, the app opens the answer sheet of a session that asks,
  else its pane (see [Open a session](#open-a-session)). After an answer,
  the island moves on to the next one. A second tap on the same buzz
  opens it again. One with no session opens Needs you. If the session has
  ended, Needs you says so, such as `api ended on desk`. With
  `Raw console` on, the tap opens that computer's console on its list.
- **A tap goes back to the console:** with `Raw console` on and that host's
  console open behind the island, a tap brings the console back. The screen
  stays while the app connects again, with a thin line that breathes over
  the top, and keys you type then go once it is back. The app keeps trying
  for as long as it is open, 1, 2, 4, 8 s apart and then every 10 s; a
  connection that drops comes back the same way. With no screen yet, the
  match strikes for each try. After 20 s the screen says
  `Can't reach <host> yet. Trying again.`, and the cover adds
  `Change address`. Only a changed host key, a refused key or a host never
  reached opens the Reach screen. Face ID asks again only after 5 minutes
  away.
- **The setting:** the `Live Activity` row in Settings (real hosts only). The
  `show` line under it picks `sessions`, `usage` or `auto` with one tap.
  `Follow` is the one host that has the island (the host opened last). `Show`
  is `Sessions`, `Usage` or `Auto (Usage while the stoker runs)`. `Buzz` is
  on or off for each host. A host out of reach keeps its old setting until
  the next connect.
- **If the app could not register,** the Live Activity screen says why under
  the host, with the time and the fix, for example `Not registered: no APNs
  device token — allow notifications for matchblox in Settings`. The line
  goes when a registration with that host succeeds. A host the app never
  tried has no line.
- **If a push fails,** the Machine tab says `push: <why>`. If the island
  needs the app, it says `island: open matchblox on the phone to renew`.
- **`[push] off = true`** in the config stops the sender: no buzz, no island
  update, and the host never connects to the relay. A phone can still
  register: the host keeps its registration and sends nothing.
- **`matchblox devices`** shows `buzz on` or `buzz off`, and `island yes` or
  `island no` (yes when the phone registered its island with this host),
  next to each phone. A phone that registered for the buzz shows
  `buzz off ([push] off)` or `buzz off (no host key)` when the host sends
  nothing. The push line of the running service, if any, follows the list.

### What leaves the host in clear

The host sends to the relay, and the relay to Apple. An update to a Live
Activity cannot be encrypted, so it holds only:

- numbers: counts, session and account numbers, and percents;
- states and progress;
- times: when the newest wait began (`wait_at`), when a window resets, and
  when an account runs out (`out Fri ~20:00`); and the stale date that Apple
  keeps with an update, which is the end of the 60 s break-through;
- whether the stoker runs;
- window short names: `5h`, `wk`, `mo`;
- `host`: 8 characters of the fingerprint of the host key;
- a machine's tag, on a row of another machine the desk lists: that
  machine's own 8 characters, or, from an older matchblox, 8 hex characters
  of a hash of its name keyed by the desk's host key;
- phone ids: for each session, 12 hex characters of a hash of its pane,
  process and start time.

No session name, machine name, account name, provider, path or text is in
an update. The phone maps each tag back to its machine from the names the
desk sends it when it registers.

**The buzz has one sealed blob.** It is a line of the host's label, the
session's name and a state word, with the last line of what the agent said,
cut to 120 characters. The host seals it to the notification key of that
phone (HPKE), and only the app's Notification Service Extension can open it.
The relay and Apple see only ciphertext, the session number, its phone id
and `host`; on a wait the desk relays from another machine, `host` is that
machine's and `via` the desk's, and the machine's name is in the sealed
blob. The
alert that Apple shows before the extension runs says only `matchblox`, with
a sound; the start of an island has the title and the body `matchblox`.

The phone shows the opened line when it is unlocked, and on the lock screen
too when Show Previews is Always. With the default, When Unlocked, a locked
phone shows `An agent waits` instead. To keep the line off the lock screen,
set Settings > Notifications > matchblox > Show Previews to When Unlocked or
Never.

The app turns a number into a name on the phone, from the names the host
sends back when the app registers, over ssh (`session 12` and `account 3`
where it knows none). The relay stores
nothing and logs no payload. A state is under 2 KB.

## Without the app

matchblox must be on the host, and the setup step "Add the way back" must
be done.

**Termius**: edit the host, and set its startup snippet to:

```sh
matchblox
```

**Any SSH app or terminal**:

```sh
ssh -t ws-1 matchblox
```

If ssh does not find matchblox, use its full path: `~/.local/bin/matchblox`,
or `~/go/bin/matchblox` after `go install`.

Outside tmux, `matchblox` attaches to the tmux session `matchblox`, or
starts it. A second phone or laptop attaches to the same session.

## Go into an agent

`Ctrl+O` goes into the agent's own tmux pane, and moves only the phone.

1. Tap an agent's row to open its chat: the chat shows the question the
   agent asks and its last words. Then press `Ctrl+O`, or tap `⌃o` on the
   key belt, to go into its pane.
2. On a host the stoker drives, the console asks `take over?` first. A
   session with no pane says `<name> runs outside tmux: no pane to go into`.
3. Type in the pane. The belt's keys (`Esc`, `Ctrl`, arrows, `Tab`, the
   prefix) reach the agent unchanged.
4. To come back, tap `◂` on the belt, tap `◂ matchblox` in the tmux status
   line, or press `prefix m`. The console then shows the chat you left.

With the agent beside the list, a tap on a row already shows its pane,
full screen on a phone. `◂` on the belt goes back to the list. `ctrl+q`
flips the keys on a hardware keyboard, and the belt has no key for it.
`g` on a chain's row shows up to 4 members' panes in one view, and `G`
opens the chain's room.

The demo has no tmux. There `Ctrl+O` opens a full-screen stand-in for the
pane, and the belt answers it: at a question the key line says `type 2 to
answer`. The stand-in closes when the screen is too short to show the
question.

### The key belt

The app's key bar is a belt. It is one row of keys across the full width
of the screen. It turns without end: after the last key comes the first
key again. A key that reaches a side of the phone folds round it and goes
behind the phone. Drag the belt with one finger. It slows after you lift
and stops with a key at the left side.

- **Home.** Each layout opens at home. At home, `◂` is at the left, and
  `↑` `↓` `⏎` are at the right (each is two cells wide). On a session's
  Steer, home is `◂ ↑ ↓ ⏎ Esc ^C`, one cell each, so interrupting an agent
  is one tap.
- **Beside the list.** When the agent's pane shows beside the list, `◂`
  goes back to the list, and `⏎` shows the chosen agent. The belt has no
  `ctrl+q`: on the phone the way back to the list is `◂` or a tap on it.
- **A key sends when you lift.** A touch that moves 8 pt or more is a
  drag. A drag never presses a key.
- **The feel.** The phone gives one tick each time the belt passes halfway between two stops. Home gives a firmer click.
- **Size.** Each key is at least 44 pt tall. A one-cell key is at
  least 44 pt wide. The terminal turns off autocorrect, suggestions, smart
  quotes, smart dashes and auto capitalisation. So they never change a key
  you send.

- `◂` goes back. In a tmux pane it goes to the console. In the demo's
  stand-in it goes to the list.
- `^C` interrupts. `^C` twice stops Claude Code. A second `^C` within 1 s
  is held, and the key line says so.
- `⇞` and `⇟` send `PgUp` and `PgDn` (`ESC [ 5 ~` and `ESC [ 6 ~`). In a
  pane you went into on a host, the jump table of the host starts tmux copy
  mode one page up, and moves it one page. In a local pane they go to the
  agent.

The row above the belt is the handle row. It shows the name of the layout
(on Commands, the mark of the agent too), the grip, and a ghost keyboard
icon. A tap on the keyboard icon shows or hides the system keyboard. While
the keyboard is on screen, the icon is bright. The belt and the handle row
stay above the keyboard, or at the foot of the screen while the keyboard is
down. The keyboard icon never opens the tray.

#### Layouts and the matchbox tray

Tap the grip or the name, or pull up on the handle row, to open the
matchbox tray. Pull down to close it. Five matches lie in the tray, one for
each layout:

| Layout | Keys |
|---|---|
| Steer (the default) | `◂ ↑ ↓ ⏎ Esc ^C ⇞ ⇟`; in a session, `◂ ↑ ↓ ⏎ Esc ^C` rest on the screen, one cell each |
| Commands | `◂ ↑ ↓ ⏎`, then the commands of the agent you are in |
| tmux | `◂ ↑ ↓ ⏎ ⇞ ⇟ Tab ⇧Tab ^B` |
| Mine | The keys you chose |
| Board | `◂`, the chosen session's keys, `↑ ↓ ⏎`, then the list's keys |

The match of the layout in use burns. Tap another match: it strikes, and
the match you leave goes out. The tray closes 0.9 s after your tap. The
next time it opens, every match is new, and the one in use burns. The
screen does not change size while the tray is open. The app keeps the
layout you chose, and opens on it the next time. Board follows the console:
the app is on Board while the console shows Sessions or Machine, as
Commands follows the agent of the pane you are in.

#### Command keys

The Commands layout follows the agent whose pane you are in. Each command
key has the mark of its agent. The keys light in the pane of a known agent,
and a key types its command there, for example `/compact`, with no Return:
you send it. The console marks the panes of the agents it knows, and a key
types only into a pane marked as an agent of the command's kind. In any
other pane the keys are dim and type nothing. See [the keys](keys.md).

#### Mine

Tap `EDIT MINE` on the tray floor. The sheet lists all keys in groups. Tap
a key to add it to Mine, or to take it off. Drag a key to move it. `◂`
always stays: the sheet says `◂ always stays: it is the way back`. Mine is
one set for the device, for all hosts. It stays when you quit the app.

The Ctrl group starts with `Ctrl`. Add it to Mine to type any ctrl key. Tap
`Ctrl` and it stays lit. The next letter you type goes with ctrl, and `Ctrl`
goes dark. Tap it again to let it go. The pane gets ctrl with `b d e f g k l
n p r t u v w x y`, and with `a` and `c`. It sends no `ctrl+z`, which would
stop the agent, and no `ctrl+s` or `ctrl+q`, which stop and start the terminal.

The Console group has the console's own keys: `c copy reply`, `⌃o expand`,
`s hosts`, `g chain`, `/`, `m menu`, `z park`, `N new`, `⇥ machine`,
`x kill`, `?`, `,`, `t` and `D`. On Mine they act where Board's keys act: in the console. In an
agent's pane they are dim and send nothing.

#### The match head

<svg class="match-head" width="40" height="40" viewBox="0 0 40 40" role="img" aria-label="The match head"><defs><radialGradient id="match-head-shade" cx="0.33" cy="0.33" r="0.75"><stop offset="0" style="stop-color:#fff;stop-opacity:.25"/><stop offset="0.6" style="stop-color:var(--t-match-head,#C2452D)"/><stop offset="1" style="stop-color:var(--t-match-ember,#9C5A46)"/></radialGradient><clipPath id="match-head-ball"><circle cx="20" cy="20" r="17"/></clipPath></defs><circle cx="20" cy="20" r="17" style="fill:var(--t-match-head,#C2452D)"/><circle cx="20" cy="20" r="17" fill="url(#match-head-shade)"/><g clip-path="url(#match-head-ball)" fill="#000"><circle cx="7.1" cy="17.9" r="0.49" fill-opacity="0.21"/><circle cx="23.6" cy="4.6" r="0.30" fill-opacity="0.07"/><circle cx="11.5" cy="28.9" r="0.48" fill-opacity="0.23"/><circle cx="17.8" cy="4.4" r="0.33" fill-opacity="0.08"/><circle cx="18.8" cy="18.8" r="0.71" fill-opacity="0.35"/><circle cx="13.8" cy="12.0" r="0.49" fill-opacity="0.27"/><circle cx="17.1" cy="34.6" r="0.36" fill-opacity="0.14"/><circle cx="21.3" cy="29.0" r="0.56" fill-opacity="0.29"/><circle cx="29.9" cy="24.0" r="0.52" fill-opacity="0.26"/><circle cx="15.3" cy="5.1" r="0.31" fill-opacity="0.09"/><circle cx="23.5" cy="31.6" r="0.63" fill-opacity="0.23"/><circle cx="11.1" cy="31.9" r="0.47" fill-opacity="0.14"/><circle cx="4.9" cy="21.9" r="0.44" fill-opacity="0.11"/><circle cx="16.9" cy="12.0" r="0.53" fill-opacity="0.30"/><circle cx="17.2" cy="34.1" r="0.45" fill-opacity="0.16"/><circle cx="7.5" cy="10.5" r="0.34" fill-opacity="0.08"/><circle cx="4.6" cy="17.4" r="0.42" fill-opacity="0.09"/><circle cx="14.2" cy="12.7" r="0.69" fill-opacity="0.29"/><circle cx="7.6" cy="11.6" r="0.50" fill-opacity="0.13"/><circle cx="21.1" cy="34.8" r="0.43" fill-opacity="0.14"/></g><circle cx="20" cy="20" r="17" fill="none" stroke="#000" stroke-opacity=".6"/></svg>

The Scroll group has one key, the match head. Add it to Mine, and roll it
with your thumb to scroll, as a trackball:

- Roll down for older lines, and up for newer lines. Each notch, 10 pt of
  roll, scrolls and taps once.
- A slow roll moves 1 line a notch. A faster roll moves more, up to 10
  lines a notch. The taps come closer together as you roll faster, up to 30
  a second; past that each notch moves more lines.
- The head heats as it turns: cold red, ember, then amber. Roll it too fast
  and it strikes: it lights, with one hard tap. It cools within a second.
- A flick keeps it turning with slower taps. A touch stops it, with one
  soft, dull tap, and sends nothing: tap again for Enter.
- Tap the head for Enter. You feel two firm taps and the rim flashes. Only a
  short tap on a still head counts: a tap right after a roll, or one that
  moves, sends nothing.
- At the end of the lines it bumps once and stops. In a tmux pane the app
  knows the bottom, not the top: the head turns on at the top, and tmux
  stays there.
- On a screen with no history that does not read the mouse, the handle row
  says `nothing scrolls here · this program has no scrollback`.
- A sideways roll turns the head and scrolls nothing.
- With VoiceOver, the head is "Match head": swipe up or down on it to
  scroll a page, and double-tap it to send Enter.

In a chat, press and hold on a word to select it, and drag with the
same finger to select more. Drag either blue handle to adjust the selection;
a magnifying lens shows the text under your finger. When you lift it, the menu offers Copy,
`Open link` for a link in the selection, and Paste. The hold leaves the
keyboard where it is; a tap ends the selection.

A belt key after a scroll in a tmux pane first brings the pane back to its
bottom, so the key reaches the agent, not tmux's copy mode. `Esc` there only
brings the pane back: it does not reach the agent, where it would interrupt.
A key, or typing, stops a flick of the head.

A vertical swipe scrolls the console and a tmux pane. In the console's
list, a swipe chooses the session above or below. In the chat, a swipe
scrolls the chat back through the pane's history, and the chosen session
stays. A chat with no screen to scroll says so. The lines move with
your finger: one line for each line of travel. In a tmux pane each wheel
step scrolls 5 lines, so the app sends one step for each 5 lines of travel.
Swipe down for older lines, and up for newer lines. Each step ticks, in the
console and in a pane. Rest your finger for a quarter of a second, then
move it, and the match head comes under it (see The match head). A flick carries on for
at most 0.5 s, and scrolls the same lines in the console and in a pane.
To select text, touch and hold, then tap Select and drag. Where the
program does not read the mouse, the terminal scrolls its own history.

## Go to an agent's pane and back

`Ctrl+O`, or `⌃o` on the key belt, goes into the agent's pane. In Panes,
a tap on a row goes into it the same way.

To come back in the matchblox app, tap `◂` on the belt, swipe in from
the left edge, tap `◂ matchblox` at the left of the tmux status line, or
press ⌘M or ctrl+M on a hardware keyboard. All of them work whatever your tmux prefix
is, and none needs the tmux mouse.

In another SSH app, tap `◂ matchblox`, or press `prefix m` (the tmux prefix,
then m). There the tap needs the tmux mouse on: press `m` in the preview of
"Add the way back" to turn it on with it, or add `set -g mouse on` to your
tmux config. Without it, use `prefix m`.

The console then shows the chat you left. The iOS app marks its own Return and taps, so a
jump moves only the phone.

## Switch an agent from the phone

Press `A` in the list, or tap `A` on the key line, to open Switch
agent. Tap the agent you want, then
`Enter`; the plan rises in a box above the key line. A typed `y` runs it (a
tap is never consent). The new agent starts in the same pane with the same name, on the account you last
started that agent on, and the console jumps to it.
See [`A` in Keys](keys.md).

### A chat by turn

A session's chat reads by turn: your message, one line for the work, then
the agent's answer.

- **The work line** says how long the turn took and how many steps it ran,
  for example `Worked 2m 14s · 9 steps`. A failed step shows on the line:
  `· 1 failed`. Tap the line to see each step, under the minute it ran in.
  While the agent works, the line says `Working` and the steps stay open.
- **Never folded:** a plan, a question, and what the agent said just
  before them. When the agent waits on you for its next step, that step
  and what it said before it stay in sight too.
- **Changed files:** a turn that changed files ends with `Changed 3 files`.
  On Pocket, a tap opens the review of the session's change. The count is
  the turn's own. The review shows the whole change of the session. On the
  Mac, and for a session on another machine, the line is text.
- **Since you looked:** when you come back to a chat and whole turns came
  since, a line marks where you were, for example `New since you looked · 2 turns · 41 min`. The app
  keeps the id of the last entry you saw, never its text.
- **Context:** the head shows how full the agent's context is, for example
  `context 72%`, when its machine knows it.

A host older than v0.98.0 sends no times and no context level. The work
line then says `9 steps`, and the head shows no context.

### The session's sidebar

In a session's chat, the details button at the top opens the sidebar. It
has three sections: Agent, Change and Ship.

- **Agent** names the agent and its account, the login and the limits,
  for example `5h 25% · week 84%`. `Hand off` opens the hand off sheet.
- **Change** names the branch, the branch the diff is against, the files
  with `+n −n`, and the comments you keep for the head. A session with no
  change says `No change on fix/retry`. When the host cannot read the
  change, the section says why. With no answer from the host, `Try again`
  asks once more. A host older than the app says
  `Update matchblox on this host to see the change`.
- **Ship** names each pull request of the session and its checks. A failed
  check starts with `✗`. Pull requests of more than one repository say
  which each is of. It also says the session's place in
  [`SHIP`](ships.md#the-merge-queue) and why. `Add to SHIP` puts the session
  in, and `Take out of SHIP` takes it out.

The one gold button is the next act, and other acts are plain buttons. It is
the first of these that there is: send your comments, send the failure, merge,
review. `Review 3 files` opens the review of
the session's change, also with no card in Needs you. With comments kept,
`Send 2 comments to hearth-api` opens the review on Finish, where Face ID
sends them. When the agent does not take the review, for example because
it asks you something, the app says so and the comments stay. When the
session ended and another one runs in its pane, the review is refused. A session on another machine gets no gold button, and the
section says where to review. On a detached HEAD it says
`Check out a branch to review`. The Mac shows the sections
with no review.

`Merge #214` shows when the session is the first of its repository that can
merge now. It opens a sheet with the repository, the title, the branch it
merges into, the commit and what tested it. Face ID, or Touch ID on the Mac,
confirms it, and the computer merges exactly that commit:

- After a push, it merges nothing: `#214 changed since you looked. Open it
  again, then merge.`
- When GitHub refuses, the sheet shows GitHub's own words.
- With no answer, from the computer or from GitHub, it says `No answer from
  desk. Check #214 before you try again.` and offers no second merge.
- Where GitHub has a merge queue of its own, it goes in there, and the sheet
  says `In GitHub's queue: #214 merges there.`
- After a retarget to another branch, it merges nothing either.
- A session that can merge and is not first says `Merges after kindle-web`.
  One on another machine says `Merge it on build-box`.
- One that is only behind says `Update its branch, then merge`: its link opens
  the pull request on GitHub.
- A session of the queue that stands in another group says what brings it
  back, such as `Back in SHIP when it rests`.

`Send the failure to hearth-api` sends the agent the name of the failed
check, its link and the end of its log, marked as data. matchblox takes out
the secrets it knows by their form. A form that it does not know can
stay. The same failure goes once, until the next push or the next run of the
check. The end of a log does not always hold the line that failed: the
agent has the link for the rest.

A review you send shows in the chat as one card: `Review · 2 comments`,
what it is against, and each comment with its lines. The agent's answer
follows it. A review you type yourself stays your own line.

### Hand off in the app

In a session's chat, the chip beside the message line shows the agent's
icon and its account, for example `work`. Tap it to open the hand off
sheet.

- **Pick who carries the session on.** The first group is the same agent on
  another account: it keeps the conversation. The second group is another
  agent: it starts from the task record. Each row shows its limits and the
  time of the reading. The line of the account that runs now says
  `runs out` with a time when its week ends before its reset. A row that
  cannot help takes no pick and says why, for example
  `Same login as work. The limits are the same.`
- **Read what happens.** Under the rows, the sheet says each step in plain
  words, for example `The conversation is copied to personal.` The one gold
  button names the pick: `Continue on personal` or
  `Hand off to Codex · work`. No tap on a row hands off.
- **A session that works** offers `After this turn` and `Now`, and the
  button reads `Hand off after this turn` for the first.
  After this turn, the agent ends its turn first. Now stops it in the
  middle of the turn, and it writes no new task record.
- **A session that asks** takes no hand off: the sheet says to answer it
  first, and `Show the question` goes to it.
- **A note** of one line goes to another agent, up to 333 characters. A
  move to another account takes none.
- **While it runs**, a card in the chat shows the steps, and the row in the
  list keeps its place. `Do not hand off` drops a hand off that waits for
  the turn's end. `Hand off now` stops the wait.
- **When the new agent does not start**, the card says so with the last
  lines of the pane. While the old agent still runs, it offers the same
  pick again or `Open terminal`. With no agent in the pane, it offers
  `Start <agent> again` or `Open terminal`: start the old agent, then hand
  off again. A move that fails goes back to the old account, and the card
  says so.
- **When a week runs low**, a card in the chat names the account with the
  most room that keeps the conversation, and `Continue on <account>` opens
  the sheet on it. `Not now` puts the card away until the week resets.

A host of an older version gives the app only agent names. The sheet then
says `Update matchblox on <host> to see accounts and limits.`

### What the host answers to the app

The app's hand off asks the host, not the console. A host of this version
answers with more, to an app that asks for it:

- **The choices** are every account the host knows of each other agent
  that has accounts (Claude Code and Codex), each with its login and its
  limits, and one row for any other agent. Another account of the running
  agent is offered for Claude Code only: a Codex session gets no Codex
  row. An account that no session runs on shows its last reading and the
  time of it. A row that cannot help says why and takes no hand off: `Same
  login as work. The limits are the same.` or `Not signed in.`
- **A hand off** answers at once and runs under one record. The list shows
  one row for the session with the record's step: the task record is
  written, the old agent stops, the new agent starts. A move to another
  Claude Code account keeps the conversation: the old agent stops, the
  conversation is copied, the agent starts.
- **After this turn or now.** A hand off of a working session waits for the
  turn's end, and `chat-handoff-cancel` drops it. `now` stops the turn.
- **A note** of one line, at most 333 characters, goes to another agent,
  after the handoff. A move to another account carries none: the
  conversation goes with it.
- **A start that fails** shows the last lines of the pane, which stays
  for that. `chat-restart` starts the old agent again with its
  conversation, in a pane where nothing runs. When a command still runs
  there, it says so: stop it in the terminal first. A move that fails goes back to the old account by itself.
  A failed hand off stays in the list for one hour, while the service
  runs, or until you put it away. It goes too when an agent shows in the
  pane after all.
- **A phone that is removed** ends its hand offs that have not replaced
  the agent yet.

The host refuses a hand off of a session that asks, a pick of the same
login, a note that is too long, and a note on a move. An older app gets
the answers of before.

## The phone layout

A phone is read by its shape at the tallest height seen at its width, so
the keyboard coming and going never changes the layout. In Matchblox
Pocket held upright, and on any screen under 73 columns, Sessions shows
the list or the chat, one at a time: the list
first. A tap on a row opens its chat, and `◂` comes back.

Machine shows `MACHINES · N`, usage and the machine. `MACHINES · N` has
one row for each host, trouble first. A narrow screen folds each row and
the lines under it. Nothing is cut. A second tap on a row moves Machine
to that host's section. See [Machine](console.md#machine).

The key line is at the bottom: an SSH app that shrinks the terminal for
its keyboard keeps it above the keys. A tap on a key presses it. In
Matchblox Pocket the key belt takes its place.

With a small font that makes the screen 73 columns or more in landscape,
the list and the chat show side by side. See
[Shapes](console.md#shapes).

Every key is on the key bar of an SSH app: letters, digits, arrows, `Enter`
and `Esc`. The matchblox app adds its key belt. See [Keys](keys.md).

## The hosts on the phone

The phone sees what its desk reaches. If you connected `ws-1` to `ws-2`,
a phone paired with `ws-1` shows `ws-2`'s sessions on Needs you, one hop
deep, and acts on them through `ws-1`. See
[Every machine through the desk](#every-machine-through-the-desk).
matchblox sets up no key between hosts, so a phone never sees a host that
its desk cannot open.

In the raw console, each host you pair has its own console, as before.
See [Use the app](#use-the-app).
