# Changelog

All notable changes to matchblox are in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed

- **A session moves to another account and stays one conversation.** A
  switch of a Claude Code session to another account goes on with the
  same conversation: the same id, the same title, the same chat, and
  nothing copied. Before, matchblox copied the conversation to the other
  account, and the two copies went apart.
- **Accounts share one history.** Each account's conversations are in the
  agent's own home, and the account's folder links to them, so every
  account resumes every conversation. A login is never shared. At the
  first start after the update, each account that no agent runs on
  moves its own history there; one with a session joins when its last
  session ends. matchblox checks that itself before it moves a file: an
  agent it does not list as a session, such as a `claude -p` of a script,
  holds its account too, and so does a sample that could not read the
  sessions. A process that an agent started and left holds it as well,
  and the account's row names it: `work joins the shared history when pid
  4242 (air) ends. An agent left it running.` Nothing is deleted: a shorter duplicate goes to
  `replaced-<time>/` in the account's folder. Of two files that differ,
  the one a session ran on keeps the conversation's id (with no session:
  the newer one), and the other goes to `replaced-<time>/differs/`. Only
  then the account's row says `work keeps another version of a
  conversation in replaced-<time>/differs. It may be the newer one: look,
  and move it back over ~/.claude/projects/<project>/<id>.jsonl while no
  session runs on it.`, while that folder is there.
- **MCP servers come with every start.** A start on a Claude Code account
  adds the default's MCP servers and its trusted folders. Their sign-ins
  are tokens, and no start copies one: `c` in Machine › Accounts copies
  the default's to the chosen account, on a typed `y`. `copy MCP servers`
  and `matchblox accounts copy-mcp` are gone; the command prints one line
  that says so, and where the sign-ins are copied.
- **A switch that cannot work says what to do.** Before anything stops:
  `Same login as work. The limits are the same.` with `Sign personal in to
  another login: Machine › Accounts.`, `hearth-api has no conversation to
  move yet. Send it one message first.`, and `hearth-api is open in two
  panes. Close one first.`
- **A switch that fails says so.** When the agent does not start on the
  new account, no agent starts by itself any more. matchblox says
  `hearth-api did not start on personal: <reason>.` and the pane keeps the
  reason. After a switch from the console the pane asks how to go on: `o`
  starts the session again on the old account, `n` tries the new account
  again, and `Enter` closes the pane. While the old agent has not ended,
  nothing starts and no resume is named: the console's pane waits for it
  and then asks, and the phone's acts answer `End claude (pid 4242)
  first.`
- **A cut turn is told.** A session that worked, or waited at a prompt,
  when you switched it now starts on the new account with `This session
  moved to another account. Check if your last action finished, then
  carry on.`
- **Accounts says when two hold one login.** `personal now holds the login
  of work. Sign it in again.` `matchblox accounts` prints it too, under
  the account.
- **Switch agent opens on the session's own agent** when it has another
  account to move to.
- **Each hand off is in the service's log**: its start, each step and its
  end or failure, one line each.
- **Lines between sessions arrive once.** A line that did not show in a
  session's prompt was typed again at each rest, and the session later
  took one message with several copies. matchblox now types a line one
  time, types none into a turn that runs, and sends a line that stayed in
  the prompt only when the prompt holds that line and nothing more. A
  line that does not go ends with a note to its sender, and `sent` is said
  only for a line that left the prompt.
- **A refused send is logged.** The peer log has a row for each send that
  is refused, with the reason.
- **A stoker's command gets its Enter.** The Enter waited for nothing and
  was not pressed when the agent drew the command a moment late.
- **The stoker hears every wake.** A wake whose Enter was lost stayed in
  the stoker's input and blocked each later wake: the stoker worked for
  minutes and its card said it ran for a day. matchblox now sends such a
  wake again, at most once a minute.
- **A long order stays whole.** The launch sheet cut an order at 500
  characters with no word. It now takes 4,000, says how much room is
  left near the limit, and says when the order is full.
- **A read needs no go.** In a guarded session a `gh api` call that only
  reads no longer waits for your `y`. A call that may write still does.
- **The stoker answers only for itself.** Its brief now says that a
  session's question about a push or another write outside its repository
  is yours, unless your order says the stoker may answer. Each of its
  messages starts with `Stoker:`.

## [0.97.0] - 2026-12-29

### Added

- **Merge finished work in order.** The work that waits to merge has its own
  group, `SHIP`, under `NEEDS YOU`, on the console, Pocket and the Mac. Each
  row has its number and names the pull request that merges next. `S` puts a
  session in or takes it out, and a drag in the Mac app sets your own order.
- **Merge from Pocket and the Mac.** The first of each repository has
  `Merge #214` in its sidebar. Face ID or Touch ID confirms it, and exactly
  the commit on the sheet merges. For a failed check, `Send the failure`
  gives the agent its name, its link and the end of its log.

### Changed

- **`NEEDS YOU` counts no ready merges.** The count, on the phone's island
  too, now means questions, failures and reviews.

## [0.96.0] - 2026-12-28

### Added

- **Review from the session's sidebar.** In a session's chat on Pocket, the
  sidebar has three sections: Agent, Change and Ship. Its one gold button
  is the next act: `Review 3 files`, then `Send 2 comments to hearth-api`.
  A comment can cover a range of lines, and a review you send shows in the
  chat as one card. The Mac shows the sections.

### Fixed

- **Watch and island faces fit.** With many sessions or
  accounts, the Watch, the lock screen and the expanded island were taller
  than their space, and the system cut them. They now drop the second row
  of dots and accounts, and count the rest as `+N`.
- **Unsent reviews keep their comments.** When the agent stopped taking text
  during a send from Pocket, the app said sent and took the comments away.
  They now stay, and the app says why.

## [0.95.1] - 2026-12-28

### Fixed

- **Reviews scan branches faster.** When a review lists branches, it skips
  the short name lookup for each branch. A list of short names reads the
  packed branches twice, not again for each branch. The scan stops when
  canceled.

## [0.95.0] - 2026-12-26

### Added

- **Hand off to another account.** In a session's chat on Pocket and the
  Mac, tap the chip beside the message line. A sheet lists each account with
  its limits and says each step before you confirm. A card shows the hand off
  as it runs, and a start that fails offers the old agent again. When a week
  runs low, a card names the account with the most room.

## [0.94.0] - 2026-12-25

### Added

- **Another agent's message is a card.** Pocket and the Mac show who sent
  it to whom, the time and the whole text, with its line breaks. A long one
  opens in place. A line you type yourself stays your own words.

## [0.93.0] - 2026-12-25

### Added

- **A host lists every account's limits.** The app gets each login too. A hand
  off from the app can go to another Claude Code account and keep the
  conversation. It runs step by step, waits for the turn's end when you ask,
  and a start that fails offers the old agent again. The app that shows this
  comes next.

## [0.92.1] - 2026-12-23

### Fixed

- **The live chat shows the conversation.** Claude Code's bookkeeping
  records no longer show as "Couldn't read this entry" rows.

## [0.92.0] - 2026-12-23

### Added

- **Agents message each other freely.** `matchblox send` reaches every session
  on this host whose repository has the same GitHub owner, with no chain.
  Another owner still needs one. `[chains] send = "chain"` keeps the old rule.
  An agent that can hear no message, such as OpenCode, refuses it at once, and
  nothing is kept.
- **A message has up to 32,000 characters**, with line breaks, also from
  standard input: `matchblox send web-cart -`. A long one arrives as its start
  and a command: `matchblox read <id>` shows it all.
- **The chat shows who sent a message, and all of it.** `matchblox chat`
  gives it as an entry of its own, not as your words. The apps show it as
  before until their next version.

### Changed

- **Two agents answer each other as often as they need.** The limits of one
  message in 30 seconds and 20 an hour are gone. When 100 messages wait that an
  agent has not heard yet, the next one is refused, and its sender hears it.
- **Commits of one session are one line of news**: `api committed 4 times`.

### Fixed

- **News never pushes out a message.** They shared one inbox of 20.
- **A busy agent hears every message.** Many at once were cut to a preview.
  Now each step shows up to 9,000 characters, and the rest waits for the next.
- **A message to a busy Codex session outlives a restart.**
- **A session that starts in a switched one's old pane** later, or on another
  tmux server, no longer takes its chains and its inbox.

## [0.91.0] - 2026-12-23

### Added

- **Every session on one line.** Its state, its agent, its name, and the pull
  request that needs you most, in a word: `#214 ci 6/9`, `ci failed +4`. `→`
  or a tap opens the row: every pull request on its track, what the session
  does, its chains and its inbox. `v` shows that for all rows, or names only.
- **The list by chain.** `C` shows each chain with all its sessions and how
  many are in each state, and `C` again goes back.
- **`[ships.targets]`** names the branches besides the default one that take
  merges, such as `develop`. matchblox offers no merge into any other.

### Changed

- **A session is in the group of its own state.** A chain that needed you
  moved its working sessions under `NEEDS YOU`.
- **`IN BACKGROUND` holds a turn that ended with a shell still running.** It
  counted as working, for days. The phone still shows it in `WORKING`.

### Fixed

- **A pull request says what is known.** With no checks it says `no checks`,
  not green. Merged with no known deploy it says `merged`, not live. An old
  reading says its age, and a session that nothing reads is `?`, not idle.
- **A pull request built on another waits for that one.** It says
  `after #214`, or `retarget` when that one merged first. `p` merged it into
  the branch of the other, and the change never reached the default one.
- **A new pull request shows in a repository with no other in flight.** GitHub
  refused that question, so it was never found.
- **A full context no longer hides the state** of a session that works or asks.

## [0.90.1] - 2026-12-23

### Fixed

- **A removed phone's mode pick ends.** A mode picked during a turn no longer
  runs after you remove the phone that picked it, also on another machine.
  The session says why. Update each machine that a phone reaches.
- **A failed mode switch steps out of a mode that runs without asking.** It
  could stop there on the way to the mode you picked. When a menu hides the
  mode, the words name the last one.
- **The chat shows all that a Codex call ran.** Code beside a patch was
  hidden. Such a call now shows as its code, not as a diff.

## [0.90.0] - 2026-12-23

### Added

- **Live chat on Pocket and Mac.** Open a Claude Code or Codex session and
  follow it as a chat, block by block, without the terminal. Your message
  shows at once, and dots show while the agent works. Chat is the default
  view; the terminal is one tap away.
- **Answer every prompt in the chat.** Permission checks, questions, plan
  mode's plan, the folder trust prompt and other menus come as cards. An
  answer that lets the agent run without asking asks you first.
- **The plan, the todo list and the Progress line stay pinned** at the top of
  the chat.
- **Switch the agent's mode from a chip.** A switch during a turn waits for
  the turn to end, and you can cancel it. A mode that runs without asking
  asks you first.
- **One chat across switches.** A session that changes agent or account keeps
  one chat, with a divider at each switch.
- **`matchblox chat <name>`** reads the same chat in a terminal, also from
  another machine through the desk.

## [0.89.1] - 2026-12-22

### Changed

- **Tips and setup in the bar.** On the desk the bar shows the tips, the
  setup steps and the exited agents, and the list keeps `+ new`.
- **`q` in the desk's list quits the console.** Your agents keep running.

### Fixed

- **A click on the tips or a setup step opens it on the desk**, in the middle
  beside the list. It opened where the desk draws nothing, and every key
  after it did nothing.
- **The keys work after a click on the header or the bar.** The click left the
  keys in that row, which reads none. A click on `? keys` opens the keys.
- **After an update, the bar says `R start again`**, so an older console on
  the desk no longer runs on with no word of it.

## [0.89.0] - 2026-12-22

### Changed

- **Accounts open beside the list**, and so does Machine: in the middle of the
  desk, not over the list. `esc` brings the agent back. Each account's 5-hour use,
  week and sessions stand in columns.
- **A session's preview in the list reads as plain words**: the agent's bold
  and code marks are gone.

### Fixed

- **Claude Code asks no trust question when you start or switch a session**
  from matchblox. It asked about each new folder, and at every start about the
  folder of matchblox's own brief. A repository just cloned still asks, and so
  does a folder an agent chose.

## [0.88.0] - 2026-12-22

### Added

- **Your accounts in one place.** Press `a` on Machine (`,` then `a` on the
  desk) to see each Claude Code and Codex account with the login it holds,
  its usage and its sessions. Add accounts, sign one in again, or remove
  one there. Two accounts with one login say so. `matchblox accounts`
  prints the same (#570, #569).
- **Move a session to another account.** `A` on a Claude Code session picks
  another account, and the same conversation goes on in the same pane.
  `matchblox switch <who> --account <name>` does it from a shell (#650).
- **Set up MCP servers once.** `c` on an account copies its MCP servers and
  their sign-ins to your other Claude Code accounts, and a new account
  starts with the default's. It never replaces one that is there.

### Changed

- **You can sign your default account in again from matchblox**, on a typed
  `y`. Before, matchblox never touched the default sign-in.

### Fixed

- **An account trusts the folders your default trusts**, so a start or a
  switch on it asks no trust question again (#719).

## [0.87.1] - 2026-12-17

### Fixed

- **Sessions keep their names across switches.** A name you give a
  session in matchblox stays through an agent switch, a service restart
  and the agent's own renames. Until you rename it, a session follows the
  name its first agent gives itself; an agent you switch to never renames
  it (#718).

## [0.87.0] - 2026-12-16

### Added

- **Show Stoker** in Pocket settings brings the voice button back to
  Needs you. It starts off and remembers your choice.
- **Pocket shows which sessions need you.** The Lock Screen, Watch and
  CarPlay show up to two rows of dots with a count of waiting sessions.
  Account icons and percentages include weekly and monthly plans. Expand
  a request on iPhone to read its context before answering. Finished
  turns update the Live Activity quietly.
- **Chains show in Pocket's list.** A chain is one block, as in the
  console: a head line with its step, its sessions linked under it, and a
  faint line where a held session sat. `QUIET` folds into a quiet and an
  ended line that open on a tap.
- **Drag sessions into your own order.** In the Mac app, drag a session
  or a chain to its place in its group. Each machine keeps its sessions'
  places; the console and every phone show the same order.
- **A memory kill comes back on its own.** When the OS kills an agent
  for memory, matchblox opens the same conversation again within
  seconds, in its own pane when tmux keeps that pane. You hear it once:
  one alert, one buzz and `r1` on its row. It never brings back an agent
  you ended. `[recover]` in the config sets it, and `b` on a row turns it
  off for one session (#664).

### Changed

- **The list stays still while agents work.** A row waits until the list
  has been still for 3 seconds before it moves. A session that starts
  asking still moves up at once.
- **A tap folds the sidebar.** On an iPad and in the Mac app, a session
  that asks nothing opens and the sidebar folds away. The Mac's empty
  pane drops its hint line.
- **Chain heads count only their matches.** The stoker's own agent
  is no step and no match: `step 1 of 2 · 2`, not `step 3 of 3 · 3`.

### Fixed

- **A pane killed for memory stays in matchblox recover.** Before, a
  pane that tmux kept dead on a live server left the recovery record,
  and `matchblox recover <name>` said it had no such session (#565).

## [0.86.0] - 2026-12-14

### Changed

- **Every session on one line.** The lock screen and the Watch show the
  dots in one line across the full width, as many as fit, then `+N`.
  When not all fit, a session that waits for you keeps its place first,
  then one at work, then one done; idle ones drop first (#701, #621).

## [0.85.0] - 2026-12-13

### Added

- **Hold the match on Needs you.** The match rests at the bottom
  of the list Pocket opens to. Hold it, and a panel rises over the list
  with what it heard and the answer; a tap closes it. The separate
  Stoker screen and its settings row are gone (#682).

### Fixed

- **A sent answer says it is on its way.** The second tap on an option
  in Pocket's answer sheet now shows `sending…` until the computer types
  it, instead of clearing the mark and showing nothing.

## [0.84.0] - 2026-12-13

### Added

- **Pocket lists branches ready for review.** Each branch an agent
  pushed and wants reviewed is a quiet row under its session. A tap opens
  the change, and `approve` sends the agent the review ok line. It adds
  no count and no buzz (#618).

## [0.83.1] - 2026-12-12

### Fixed

- **An agent's window keeps its width.** On a busy machine the console
  could lose track of a view beside the list, and that view then squeezed
  the agent's window to one column. Showing an agent now closes such
  views and gives the agent's window its size back (#688).

## [0.83.0] - 2026-12-12

### Added

- **Talk to the stoker.** Hold the match in Pocket, ask who waits, your
  limits or your sessions, and hear the answer. Speech stays on your iPhone
  (iOS 26).

## [0.82.0] - 2026-12-11

### Added

- **Your busiest sessions lead each group.** Inside `NEEDS YOU`,
  `WORKING`, `QUIET` and `HELD`, the sessions you use most come first,
  on the console, Pocket and the Mac app alike. Typing, sending, opening
  a session and time in its pane count, and old use fades. The list holds
  still while you use it, and a session that asks still goes to
  `NEEDS YOU` at once (#656).

## [0.81.0] - 2026-12-11

### Changed

- **The lock screen shows every session.** The match is gone from the lock
  screen, the Dynamic Island, the Smart Stack and CarPlay. Up to 66 dots
  fill the width, red and yellow ones glow, and each subscription's 5 h
  limit is a bar with its name, the share used and when it resets.

### Security

- **Built with Go 1.27.5.** It fixes four reported flaws in `net/http`,
  HTTP/2 and `encoding/json` that matchblox reaches, and `golang.org/x/net`
  moves to v0.64.0.

## [0.80.4] - 2026-12-10

### Fixed

- **Held sessions stay at the bottom.** A held session in a chain no
  longer rises with its chain: the console, the desk list and Pocket show it
  in HELD only. With two computers paired, HELD stays the last section on
  Pocket and on the Mac app.

## [0.80.3] - 2026-12-09

### Fixed

- **Auto update keeps up with releases.** With `mode = "auto"`, each new
  release started the day of waiting again. When releases came more often
  than once a day, auto never installed one. Now the day counts from when
  your machine first falls behind, and auto then installs the newest
  release.

## [0.80.2] - 2026-12-09

### Fixed

- **A held session stays out of sight.** A session you park, or the
  stoker holds, shows only in `HELD`: no Dynamic Island, no lock
  screen, no buzz and no `NEEDS YOU`, on the console, Pocket and the Mac
  app, even with a review that waits. Let it go, and it comes back
  (#677).

## [0.80.1] - 2026-12-08

### Fixed

- **Each session lists only its own branches.** In a clone with
  worktrees, the session in the main checkout listed every worktree's
  branch as ready for review. A branch with no history in common with
  main also showed as ready, with an error. Now a session lists the
  branches of its own checkout, and a branch the review cannot read says
  so and no longer counts as ready.

## [0.80.0] - 2026-12-08

### Added

- **A Mac app, in private testing.** The console in a native window:
  the same list in the same order, every machine your desk reaches, and
  a session's own pane on the right. Tap ⌥Space and speak: your words
  go into the selected session's prompt, and you press Return yourself.
  ⌘F finds a session, and a right-click holds, snoozes or kills it. The
  Mac pairs like Pocket.
- **Pocket's list is a sidebar.** On an iPad, Needs you stays at the
  left of the open session, as in the Mac app. On an iPhone, the session
  fills the screen, and a swipe from the left edge brings the list over
  it (#657).

## [0.79.4] - 2026-12-08

### Fixed

- **A copy reaches your clipboard again.** A dead pane keeps the name of
  its old terminal, and a new SSH login can get that name. The console
  then took your own screen for a nested view and dropped each copy with
  no word. Now a dead pane's terminal no longer counts (#665).

## [0.79.3] - 2026-12-08

### Fixed

- **A limit names the right window.** When Claude Code refused a turn,
  matchblox guessed which plan window ran out from the account's
  readings. A stale reading of the week could show "week limit" while the
  5 hours were spent, and the stoker then asked you about money. Now the
  console and the stoker's card name the window that the refusal itself
  names, such as `5h limit · back 01:20` (#84).

## [0.79.2] - 2026-12-07

### Fixed

- **A GitHub ssh alias counts as GitHub.** A remote through a host
  alias of your ssh config, such as `gh-work:acme/app`, read as "not on
  GitHub". A change merged there showed as pushed without review. Now the
  service resolves the alias as ssh does, and asks GitHub about it.

## [0.79.1] - 2026-12-06

### Fixed

- **A blocked step asks you once.** Two hooks could both
  take one retried step on macOS, and the same question could reach you
  twice. Now the hooks take it in turn, and only the first one asks (#609).

## [0.79.0] - 2026-12-06

### Fixed

- **Each Pocket review opens its own change.** A session with two
  reviews could open the other one on the phone, and a review the agent
  had pushed past opened the newer change. Now a review opens exactly the
  change it shows. One the agent pushed past says so, and one that left
  the list says it is done.

## [0.78.0] - 2026-12-06

### Added

- **Every machine's sessions on your phone.** Pocket pairs with one
  computer, your desk, and shows the sessions of every machine in its
  hosts file, one hop deep, in the desk's own list and order. A chip for
  each machine, then `All`, picks whose rows and limits show. A machine
  out of reach says so in one line, never as an empty list. A
  `build-box` session opens, answers and buzzes like a desk one, through
  the desk. A machine you also paired directly shows once, and Settings
  offers to remove that pairing. Two computers that list each other show
  each session once, with one chip each. A desk on an older matchblox says
  `Update matchblox on desk to see every machine`.
- **Swipe to hold, snooze or kill.** Swipe a row right to hold it, left
  to snooze it for 15 min, 1 h or until it asks again, or to kill it. A
  kill always asks first. Each swipe acts on the session's own machine, so
  the console shows it too.
- **Esc and ^C one tap away.** In a session, Pocket's key row rests on
  `◂ ↑ ↓ ⏎ Esc ^C`.
- **The island shows every session as dots.** The Dynamic Island, the
  lock screen, the Watch Smart Stack and CarPlay show one dot for each
  session on every machine, and one match for the 5 h limit: its wood is
  what the window has left, it burns while agents work, smoulders under
  smoke while one waits, and turns cold blue when a limit stops them. A
  tap goes to the next session that needs you.
- **Pocket loads as the island.** While Pocket waits for its first
  list, home shows the island's dots flashing at random through red,
  yellow and grey, and a line that says what it waits for. When the list
  comes, each dot takes its session's state, then the list fades in. With
  Reduce Motion on, no dot blinks.
- **Dots name the state at a glance.** Each group on home has its dot:
  red for NEEDS YOU, yellow for WORKING, grey for QUIET. In a session,
  the top bar shows the session's own dot beside its name, and it
  changes as the session does.
- **Tap a session, land on its pane.** A tap on a row, a buzz or the
  island opens that agent's own screen in Pocket, with up to 2000 lines of
  its history drawn. Scroll it with your finger, hold to select and copy,
  and type with the keyboard up. `‹` or a swipe in from the left edge goes
  back to Needs you. Lock the phone and come back to the same session,
  caught up. A dropped link dims the screen with
  `Can't reach desk · trying again` until the link is back. The computer
  needs matchblox 0.74.0 or later and tmux 3.2 or later.
- **Raw console keeps the old way.** Turn on `Raw console` in Settings,
  and a computer, a row, a buzz or the island opens that computer's
  console on its list. Off, the default, Pocket never shows the console.
- **Each agent shows its own mark.** Pocket's rows, answer sheet, key
  belt and tray show each agent's own mark, in the theme's ink: Claude
  Code, Codex, OpenCode and Grok Build (formerly Cursor), which Pocket
  and the console now name Grok Build.

### Changed

- **The app icon opens a drawer.** Settings › App icon in Pocket shows
  the icon in use, and a tap opens a drawer of all 16 colour sets. A tap
  on a set makes it the icon, and the drawer stays open to show it.
- **Pocket reviews the card you opened.** A session with a card for each
  branch it pushed shows the one you tapped: Pocket names its branch and
  head to the desk. The review names the change it shows as
  `base..head`, a rewrite's row counts the commits it drops, and a held
  push's card can be dismissed from the review; the push still waits on
  the desk.
- **One NEEDS YOU, on every screen.** The console's list, its sidebar and
  Pocket show the same four groups, in this order: `NEEDS YOU`, `WORKING`,
  `QUIET` and `HELD`. A finished turn sits in `QUIET` with its `✓`. In
  Pocket a change that waits for your review is a row of `NEEDS YOU`, right
  after its session, not a `REVIEW` group above the list.
- **Pocket's home is one plain list.** The cards, piles, sidebar,
  grouping switch and match head on home are gone. A tap opens the answer
  sheet only when the agent asks; otherwise it opens the session, and a
  long press always does. Pocket keeps no snooze or clear of its own:
  holds and snoozes live on the desk.
- **Your machine's service dials every host.** The console dials no host
  itself. The service links to each host in the hosts file once, and the
  console and the phone read every host from it. A jump still uses your
  own ssh.

### Fixed

- **`BOX` shows the way back.** Home over a session
  showed a plain `‹ name` line beside settings' `‹ Needs you`, which left
  the session. Now the way back is iOS's back, alone at the top left.
- **Pull down to refresh home.** A pull did nothing. Now each computer out
  of reach dials again at once, and the pull lets go when every one is
  live, or after 5 s.
- **Swipe to snooze works again.** In Pocket 0.9.14 a row's swipes could
  stop answering on a phone. The row's tap, hold and swipes sit on the
  list row again, as before.
- **A held belt key repeats.** Holding ⌫ or an arrow on the key belt
  sent one press. Now it repeats as a keyboard does: after half a second,
  ten times a second.
- **The phone keyboard's delete repeats.** Holding delete on the phone's
  keyboard over an agent's text sent one backspace, in Pocket 0.9.15 too.
  Now it keeps deleting until you let go.
- **`/` reaches the agent from the belt.** In a session the belt's `/`
  showed as off. Now a session's Steer ends with `/`, and the console's
  `/` in your own layout types a slash into the agent's pane too.
- **Phone answers no longer lag.** Each answer, hold or snooze from
  Pocket, and each change on a linked machine, sent every console and every
  desk link the whole state again, changed or not, and the phone the
  desk's whole list more than once a second. Now a console, a link or a
  phone hears the state only when it changed, and Pocket draws its list
  again only when a state changes it.
- **A tap opens the session it names.** In Pocket 0.9.4 a tapped session
  showed a striking match, then nothing, or the console's list. Now it
  opens on the session's pane, sessions past 9 and with no number too.
- **The keyboard leaves the input line visible.** The keyboard hid the
  agent's input line. Now the pane shrinks above it, in the raw console
  too, and what you type shows.
- **`BOX` opens home.** It closed the drawer, and home never opened.
- **The console keeps its header after resizing.** When Pocket's
  console changed size while it drew, its top rows could keep old text:
  "reading your matches…" in place of the header, and a lone count. Now
  each full redraw starts from the whole screen.
- **The demo leaves once you pair.** Pocket offered the demo beside a real
  computer and listed it as a machine. Only a phone with no computer offers
  it now.

## [0.77.0] - 2026-12-06

### Added

- **A blocked step asks you.** Claude
  Code's auto mode could block a write or a command, and the agent gave up
  on the step or worked around it. matchblox now lets the agent make the
  same call once more, and that one call shows a Yes/No prompt in Needs
  you. The session stays in auto mode, and matchblox presses no key. Run
  `matchblox setup` again: the PreToolUse hook now covers every tool (#609).

## [0.76.0] - 2026-12-06

### Changed

- **The dots are matchblox's mark.** Four red match heads in a square
  take the matchbox's place on the site, in the README, in the docs and
  as the app's icon. In Pocket, Settings › App icon makes any of 16
  colour sets the icon on your home screen, from Three red, one dark to
  Halloween. Every set is in `www/assets/mark/` as SVG, PNG in each size,
  app icons and a favicon.

## [0.75.1] - 2026-12-05

### Changed

- **Work branches never wait for review.** An agent's push to any branch
  could wait for your read, and the push hook judged it from records an
  agent could write. Now you review at the pull request: a pushed branch
  is `ready for review` on its session's row, out of NEEDS YOU and off
  the phone. Only a push to the default branch, a rewrite of it or a
  delete of it waits at its stop. The service judges each push, finds the
  session that pushed from the kernel's word, and keeps its records
  itself, signed, outside every folder a match is given. It asks each
  remote itself, at most once in 30 seconds, and trusts no ref of the
  clone: a change on the default branch that no pass, no ok and no
  merged pull request covers shows as pushed without review, and a head
  the clone lacks says `fetch to review`. It keeps asking every remote a
  checkout named in the last 14 days, so pointing `origin` elsewhere
  hides nothing. GitHub is asked with your `gh` in the background; a
  merged answer is kept, any other is asked again later, and a card that
  could not ask says why. Each head the gate lets stand becomes the base
  the next change is measured from. A card's diff, on the desk and on the phone,
  runs from the base the service measured, and `y` binds that base. A
  ready branch clears once the remote's default branch has its files, by
  a merge, a squash or a rebase, or once the remote deletes it; a branch
  on two remotes is one line. Every held push has a card, also one to a
  remote other than `origin`, and `d` dismisses it. With matchblox not
  running, only a push or a delete of the default branch waits.
  Upgrading: the passes and oks older versions kept move into the new
  records once, at the first start; a held push from before shows its
  card again when its hook asks; a push to a work branch that waited
  before now goes. A change on the default branch since the last head the
  hold let go, not from a merged pull request, shows once as pushed
  without review: `y` settles it.

### Security

- **Reviews run no program of an agent's.** The service reads agent
  repositories without running their programs, and asks a remote only
  over https or ssh. A push meets the level of the repository it goes to.
  The service answers pushes only from a match's checkout and asks only
  that checkout's remotes. An ok, a dismissal, a remote's recorded
  default branch and the start of a review count only when the service
  signed them. One session's asks never drop another session's records,
  and a push from another session's checkout records nothing. Only a
  console the service can place in a pane or a terminal no agent owns,
  or a paired phone, reviews. The reader checks every object against its
  name, reads a `.git` file as git does, and bounds what one read takes:
  a big file shows as binary, and a FIFO is never read.

### Fixed

- **Status says which reviews wait, and why.** A review card
  could not be explained once it was gone. Now `matchblox status` lists
  each review with its session, pane, branch, head, state and reasons, and
  the service logs one line when a card appears and one when it clears.
- **A review card stays on its session.** Two sessions with one
  name could swap review cards, on the desk and on the phone, so a push
  that waits in one folder could show on a session in another. Now a card
  follows the session's pane, and shows only on the session whose push
  waits.
- **A history rewrite says what it drops.** A push that changed no file
  could show a review card with 0 commits and 0 files and no reason you
  could see. Now such a card says `rewrites history · drops 2 commits`.

## [0.75.0] - 2026-12-04

### Added

- **You name your chains.** A chain took the name of the match that
  started it, so a chain kept the name of one match forever.
  `matchblox chain rename hearth web`, run in a shell, names it `web`.
  Each match of the chain hears the new name and how to leave it. An agent's pane cannot rename a chain.

### Fixed

- **The phone, the stoker and a chain's start sheet show the chain's own
  name.** They named a chain by its first member, so the list said `hearth`
  while the phone said `desk` for the same chain.

## [0.74.4] - 2026-12-03

### Fixed

- **A pane's snapshot names its mouse modes.** A full-screen agent such
  as Claude Code reads the mouse and keeps no scrollback, and the snapshot
  a phone gets did not say so. It now names the mouse modes the agent
  turned on, so Pocket can scroll it with wheel events.

## [0.74.3] - 2026-12-03

### Fixed

- **A busy machine keeps one agent pane.** A slow tmux
  answer counted as a gone agent pane, and ⏎ split a second one. The old
  pane stayed, and nothing closed it. Now only tmux's own word that the
  pane is gone makes a new one.

## [0.74.2] - 2026-12-03

### Fixed

- **`matchblox` in tmux opens the desk.** Typed in a tmux session of your
  own, the console ran there with a drawn chat and a second input line
  under the agent's own. Now it moves that terminal to its home session,
  where the agent's pane is beside the list, `ctrl+q` flips the keys and
  `s` switches hosts.
- **The list's edge says where the keys are.** On the four-pane desk,
  tmux lit the whole outline of the pane with the keys. Now the outline
  stays plain, and the list's right edge lights its top half while the
  list has the keys, and its bottom half while the agent has them.

## [0.74.1] - 2026-12-02

### Fixed

- **A phone never lands on a bare shell.** A phone that comes back goes to
  the console it left only while that console still runs. Before, a
  console session that had lost its console kept the phone on a shell
  prompt, and Pocket could open no session.

## [0.74.0] - 2026-12-02

### Added

- **Phones can stream an agent's pane.** `matchblox serve` sends a listed
  agent's pane to a paired phone that asks for it: the screen and up to
  2000 lines of history, then each change, and the phone's keys reach that
  pane only. While the phone shows it, the window takes the phone's size
  and the desk says `on Pocket`. The window gets its size back when the
  phone leaves, or within 30 s of a dropped link. The host knows the phone
  by the key it signs in with, never by what it says. Today's Pocket still
  opens the console; the Pocket that opens a session this way comes next.
  It needs tmux 3.2 or newer.
- **Close one agent's pane, and keep the others.** `prefix x` in the
  console's window closes the pane the keys are in. Its agent goes on, and
  the other panes of the chain view take its room. The last view leaves
  one agent pane, ready for the next ⏎. The list, an open review, an
  agent's own pane and a pane that shows no view stay, and the bar says
  why. Elsewhere, `prefix x` runs your own binding of `x`, or tmux's.

### Changed

- **A buzz names its session by a hash.** A buzz and each session on the
  island carry the session's phone id beside its number: 12 hex
  characters of a hash of its pane, process and start time. No name, path
  or text leaves the host in clear.

### Fixed

- **Two terminals can go back at once.** `ctrl+a m`, a tap on
  `◂ matchblox` or `⌥s` pressed in two terminals at the same moment now
  takes each to its own console. Before, both could land on the console of
  the terminal that pressed last.
- **A tmux control client is not a terminal.** A client in tmux control
  mode, such as a phone's pane stream, no longer counts as a terminal on
  the desk: it does not hide the USAGE logos, and it never reads as you at
  the keyboard.

## [0.73.0] - 2026-12-02

### Added

- **Read an agent's change before it pushes.** `D` on the desk shows the
  change file by file, as on a pull request. A comment on a line goes to
  the agent, and `y` says the head is ok to push. An agent's push that
  touches a sensitive path, such as CI, sign-in or secrets, waits for
  your read. Your own push never waits. A push that went around the wait
  shows as `pushed without review`.

## [0.72.1] - 2026-12-01

### Fixed

- **A switch to Codex starts its first prompt.** Codex 0.172's TUI dropped
  the launch prompt while an HTTP MCP server was connecting: the pane sat
  idle and Enter queued. A start or a switch now disables those HTTP
  servers for that invocation only, and the first prompt runs. Stdio MCP
  servers stay. The account's configuration is not written. The new
  Folder access screen reads as a permission prompt.
- **`z` parks a Codex session that has no id.** When matchblox cannot tell
  which rollout is the pane's (two Codex in one directory, a `/new`, or
  before the first turn), `z` still parks that pane. A later sample that
  sees an id keeps the park on that conversation.

## [0.72.0] - 2026-11-30

### Added

- **Approve a tool call from your phone.** A waiting row says what it
  needs: an approval, a plan or a question. One key in the console, one
  tap above Pocket's belt, or Approve on the buzz answers it, and iOS asks
  for the unlock first. If the question changed since you saw it, nothing
  is typed and you see "The question changed."
- **The task record has one form.** A new match's record has eight fixed
  sections. Its row says when one is missing or the record runs past 600
  words, and the agent hears the fix once.
- **Pocket reopens where you left it.** Leave Pocket from a host's
  console, and the next launch opens that console again, on its session.
  Its `‹` goes back to Needs you. Leave from Needs you, and it opens there.

### Fixed

- **A newer build's state stays put.** Each state file names its format
  and the build that wrote it. An older build leaves a newer file as it is
  and says which build to install. A file that does not parse stays where
  it is, and the console names it with the fix.
- **A notification opens its own session.** A tapped notification could
  open another session: a number taken back after a restart could stand
  for two sessions. Each number now stands for one session.

## [0.71.2] - 2026-11-30

### Changed

- **The landing lights the idea again.** The headline, the page title and
  the share card say "Light an idea. Keep it burning." once more.

## [0.71.1] - 2026-11-30

### Fixed

- **The desk keeps its rows and ways back.** The header and the bar stay
  one row each when the window grows. `Ctrl+M` and prefix `m` from an
  agent give the keys to the list, not the bar. From Machine, a tap on
  `SESSIONS`, `esc` or `,` brings back the sessions, after a tap on ⚙ too.

## [0.71.0] - 2026-11-30

### Added

- **Pocket opens on what needs you.** The first screen lists the sessions
  that ask, wait for an approval or finished a turn, over every computer,
  piled by chain, repo or computer. Tap a card, then an option twice, to
  answer. Swipe left to snooze or clear, push the match head to step, and
  hold it to open the session. A computer out of reach is tried again
  with no tap, as the console does. A computer with an older matchblox
  opens its console, with a line to update it.

## [0.70.2] - 2026-11-29

### Fixed

- **Session numbers survive a restart.** The ⌥N numbers and the push
  numbers on the phone no longer share one file. Each start used to move
  the push numbers aside, and the phone named sessions from 1 again. The
  first start after this update moves the ⌥N numbers to their own file,
  and push takes back every number it gave before, so no new session gets
  an old one.

## [0.70.1] - 2026-11-29

### Fixed

- **Pocket keeps trying.** A host it reached before is tried again for as
  long as Pocket is open, and a dropped connection comes back with no tap.
  The match strikes for each try. Only a changed or refused key, or a host
  never reached, asks you.

## [0.70.0] - 2026-11-28

### Added

- **Every repo. Every agent. One desk.** On a desk in tmux, at 100
  columns or more, the console is four panes: a header with repo spaces,
  the list, the agent's own pane, and a bar. `?` opens the keys over the
  list, `,` opens Machine, `t` opens a shell under the agent, and `D`
  reviews the change in the agent seat. Under 100 columns, and on Pocket,
  the sidebar stays.

## [0.69.0] - 2026-11-27

### Changed

- **The island leads with what needs you.** A session that asks comes
  first, then one that finished its turn; within each, the newest change
  leads. A session you parked steps back: it never buzzes and never leads.
  With one that needs you, the island names it; with more, it says `╿ N`.
  The lock screen lists up to three, each with what it wants, then
  `+ N more`, then one line of limits.
- **The match burns while a session lives.** The flame stays lit while a
  session works, waits, finished its turn or sits idle, full while an agent
  works and low otherwise. It goes out only when a limit stops the session
  or no session runs.
- **The buzz hisses.** Every buzz plays a short pinch hiss with one ember
  pop, and a finished turn buzzes too, not only a wait.

## [0.68.1] - 2026-11-27

### Fixed

- **This machine's fix line in `MACHINES · N` is a real command.** When
  this machine's own serve is not reached, its row says
  `run: matchblox status to see why`, not `matchblox connect this machine`,
  which is no command.

## [0.68.0] - 2026-11-27

### Changed

- **One tap on the island goes back.** A tap on the Live Activity brings
  back the console you left, on the session the island shows. The Face ID
  unlock holds for 5 minutes after Pocket leaves the screen. A short
  network gap on the way back no longer shows an error: the console keeps
  its screen and connects again.
- **The island watches the accounts that work.** An idle account no longer
  fills the glance, and a window spent at 100 % while its sessions still
  work (Cursor past its included month) stops nothing: it stays in the list,
  unwarned, and says when it resets.
- **Pocket comes back to its own console.** A return reattaches the console
  the phone left, on the screen it showed, and an island that was swiped
  away or ended by an update starts again at the next open.

## [0.67.0] - 2026-11-27

### Added

- **Every machine in Machine's first lines.** Machine opens with
  `MACHINES · N`: one row for each host, hosts in trouble first. A row
  shows uptime, load against the cores, CPU, memory, the fullest disk,
  I/O wait, and the provider and plan of each account, never its name. A
  figure that is not known says `unknown`, never 0. A host over its cores
  names the process tree and the session that drive it. A host not
  reached says why and the fix. `Enter` on a row moves to that host's
  section.

### Fixed

- **macOS counts processes that wait on I/O.** A process in `ps` state
  `U` now counts as waiting on I/O, and an agent that exited (a zombie)
  no longer counts as alive.

## [0.66.0] - 2026-11-27

### Added

- **Pocket home from a live console.** Pull the matchbox drawer and tap
  `BOX` to open home: hosts, Live Activity, text size, demo, privacy and
  sponsor. `‹ host` returns to the console as you left it. One tap on
  home picks what the island and the lock screen show: sessions, usage
  or auto. With no host, home opens first; the mark plays once. Island in
  the app's words is Live Activity; text size lives on home (pinch stays).

## [0.65.0] - 2026-11-26

### Added

- **Switch agents without losing the thread.** A switch now starts the new
  agent in the worktree the match works in, which its task record names on
  a `Workspace:` line, and the confirm says which folder. An idle Cursor
  match writes its task record first, and its handover holds the recent
  conversation. The match keeps its place in its chain through a switch
  to any agent.

## [0.64.0] - 2026-11-26

### Added

- **Jump to session N with ⌥N.** Each session in the list shows a number,
  1 to 9, that stays with it while it lives. In the console, `⌥1` to `⌥9`
  choose that session. Inside an agent's pane they go straight to its pane.
  On the phone, `Esc` and then a digit still reaches the agent.

## [0.63.1] - 2026-11-26

### Fixed

- **Switch a Cursor session to another agent.** A switch away from
  Cursor's CLI no longer stops at "no directory": the new agent starts in
  Cursor's folder with the match's task record. A session whose folder
  stays hidden gets a refusal that says what to do.

## [0.63.0] - 2026-11-25

### Added

- **See Cursor plan usage on any host.** With `[limits] cursor_usage = true`,
  Machine → USAGE reads the default Cursor login from
  `~/.config/cursor/auth.json` or `~/.cursor/auth.json` (and the Keychain
  item on macOS only as a fallback), so Linux and other hosts show `mo`
  the same way macOS already could.

## [0.62.0] - 2026-11-25

### Added

- **Adjust a phone text selection before copying.** Drag either selection
  handle to choose the text you want; a magnifying lens helps you see
  where it lands. Copy stays available when you lift your finger.

## [0.61.0] - 2026-11-24

### Added

- **Merge a waiting ship from the CLI.** `matchblox merge <session>` merges
  the pull request of the session's leading ship, the same as `p` and a typed
  `y` on the board. It runs only while the ship waits for your merge, with the
  merge words the last read pinned to its commit. For any other session it
  says `no ship of <name> waits for a merge`.

## [0.60.0] - 2026-11-24

### Added

- **Machine names matchblox’s own footprint.** The Machine block shows the
  serve process RSS, and on this host the local console RSS beside it.
- **README defends the light wedge.** One category line (tmux control plane,
  not another IDE) and a measured footprint footnote from
  `scripts/measure-footprint.sh`.

## [0.59.0] - 2026-11-24

### Added

- **See which rule read an agent's screen.**
  `matchblox agents explain <session>` shows the note the session's row
  shows, each screen rule with the line it matched, and the menu with
  the digit of each option. It prints the screen without your home path,
  host name or user name, ready to paste into an issue. `--file` explains
  a saved screen.

## [0.58.1] - 2026-11-23

### Fixed

- **A hold and drag selects text.** In a Pocket chat a hold now
  selects the word under the finger, and the same press drags the
  selection on, as in any iOS text. A drag went to tmux before. Copy
  shows when the finger lifts.

## [0.58.0] - 2026-11-23

### Changed

- **The phone holds its own console.** With the desk and Pocket on at
  once, each resized the other: the phone joined the desk's console.
  Now the phone gets a console of its own, sized to the phone, and a
  session you open in Pocket opens there. Two screens inside the same
  agent's pane still share its size.

## [0.57.1] - 2026-11-23

### Fixed

- **A hold in a Pocket chat selects.** In a chat that fills the phone,
  a press and hold showed nothing: Pocket took it for the list's row
  menu. Now it shows the terminal's Select / Paste menu. On the list a
  hold still opens the row's menu.

## [0.57.0] - 2026-11-22

### Added

- **The console says when it cannot read.** A session that waits for a
  permission on a screen matchblox cannot read shows `unknown screen` and
  the agent's version. Digits send nothing to it; `ctrl+o` opens its pane.
  `matchblox agents` lists each agent, its version and its unknown screens.

## [0.56.1] - 2026-11-22

### Fixed

- **The waiting service follows each update.** The service your
  user unit starts waits while a console's service runs. It ran the
  binary it started on until it took over, which could be never. Now an
  update stops it, and the unit starts it again on the new binary.

## [0.56.0] - 2026-11-21

### Added

- **Open a link from a selection.** On the phone, a selection that holds
  a URL shows `Open link`. A tap offers the whole URL to open in Safari or
  copy, without the words or the list round it.

### Fixed

- **Press and hold selects text again.** On the phone, a finger held
  on the terminal opens the iPhone's own selection and Copy again. The
  match head is now on the belt only: a rest, then a move, on the
  terminal no longer calls it up.
- **A tap opens a wrapped link whole.** An agent draws a long URL
  over several lines, each with a line break and an indent. On the phone,
  a tap on any of those lines now offers the whole URL to open in Safari
  or copy. Before, it offered the first line only, or nothing.

## [0.55.1] - 2026-11-21

### Fixed

- **A wrapped link copies whole.** An agent draws a long URL over
  several lines, each with a line break and an indent. A drag over it now
  puts the one URL on your clipboard, from this host or another. Any other
  copy stays as it was.

## [0.55.0] - 2026-11-21

### Added

- **A match that waits for recover shows.** After a lost tmux server,
  each match that `matchblox recover` can reopen stays in its team as a
  `◌` row. `⏎` reopens it, its menu takes it out, and `↻ N to reopen` in
  the foot reopens them all. A line sent to it waits in its inbox.

## [0.54.0] - 2026-11-21

### Fixed

- **A reboot keeps the chains.** A match whose tmux server
  is gone keeps its teams while `matchblox recover` can reopen its
  conversation. Once reopened, it is back in each team, in its new pane.
  It leaves, and its mates hear it, only when the recovery record forgets
  it.

## [0.53.2] - 2026-11-21

### Fixed

- **A jump to another host asks briefly.** The box before a jump, or
  before a view beside the list, says where it goes and the way back. It
  no longer prints the ssh line with every key the jump binds.

## [0.53.1] - 2026-11-20

### Fixed

- **Cursor gets 30 s to save on close.** The redraw guard
  ended the agent 3 s after the hangup, so a longer save was lost. Now
  it takes the agent's terminal away at 3 s and ends the agent at 30 s
  (#404).

## [0.53.0] - 2026-11-20

### Added

- **A kill, rename or park shows at once.** After you confirm it, the
  row turns faint: `killing`, the new name, or `parking` in HELD. The next
  sample confirms it. A refusal, or three samples without the change, bring
  the row back with the reason. HELD is now the last group of the list.
- **The console tells you things in one corner.** Messages are toasts at
  the top right, at the foot on a phone, and the key line keeps its keys. A
  key ends what was said. An error that lasts, such as ships that GitHub
  cannot read, shows once with its fix, then waits as a `⚠` mark in the
  header. A tap on the mark says it again.

### Fixed

- **The match strikes in the middle again.** Beside an agent, the start
  screen and the pairing page played in the sidebar. They now take the
  whole window while they play.

## [0.52.0] - 2026-11-20

### Added

- **Tap the match head for Enter.** A short tap on a still head sends
  Enter, with two firm taps you feel. A touch that stops a flick sends
  nothing.
- **Rest a finger to call up the match head.** Rest a finger on the
  terminal, then move it: the head comes under your finger, rolls as the
  belt's does, and waits 3 seconds for another roll or a tap. It replaces
  the fast swipe.

### Fixed

- **The app declares the APIs Apple asks about.** The app, its Live
  Activity and its notification extension say why they read their
  settings, the uptime clock and file dates.

## [0.51.1] - 2026-11-20

### Fixed

- **A new session opens on a desk again.** Beside an agent, the form
  crashed the console before tmux gave it the window (#451).

## [0.51.0] - 2026-11-20

### Added

- **Each terminal holds its own console.** A second terminal that runs
  `matchblox` opens a console of its own, with its own list and its own
  agent beside it, and the way back returns to it. A click on the list
  takes the keys back from the agent and keeps them there.

## [0.50.0] - 2026-11-20

### Added

- **Roll a match head to scroll by feel.** Add the match head to Mine and
  roll it with your thumb: each notch taps, a faster roll moves more lines,
  and rolled too fast it strikes. The Mine editor also lists the console's
  own keys. A rested swipe on the terminal scrolls fast, and a swipe ticks
  in a tmux pane too.

### Fixed

- **A belt key after a scroll reaches the agent.** It used to go to
  tmux's copy mode.

## [0.49.0] - 2026-11-20

### Added

- **A drag copies exactly the agent's words.** In every agent, a drag
  selects in tmux inside the agent's pane only, with no list text and no
  padding, and a wrapped line pastes whole. A double-click copies a word
  and a triple-click a line. The copy reaches the screen you use, over SSH
  too, and tmux's `set-clipboard` stays as you have it.

### Changed

- **A click reaches the agent when you let go.** A drag never clicks
  anything in an agent.

### Removed

- **The setup step "Let copy through".** It turned tmux's
  `set-clipboard on`, which lets any pane read your last copy.

## [0.48.0] - 2026-11-19

### Added

- **The phone console zooms, copies, and opens links.** A pinch or `A−` /
  `A+` sets the text size, a `↓` button brings a scrolled pane back to its
  bottom, `c copy reply` puts the last reply on the clipboard, and a tap on
  a link asks to open or copy it. The clipboard takes only a copy you ask for.

### Fixed

- **The island says why it is not registered.** The Island screen shows
  the last failure under each host, with its fix, until a registration
  succeeds.

## [0.47.1] - 2026-11-19

### Fixed

- **↑↓ show each agent beside the list again.** In 0.47.0 the right
  side changed only on ⏎. Now it shows the chosen agent once the list
  rests on it, and the keys stay in the list; ⏎ gives the agent the keys.
- **A chain's line no longer lands in your prompt.** A line from a
  chain-mate was typed into an agent you had open, while you typed there
  too. A key you typed in that pane in the last two minutes now holds the
  line: it waits, and the sender hears `a person types in it`.
- **Boxes open over the whole window.** With the agent beside the list, a
  consent, the launch sheet, a form or the ssh prompt drew inside the
  list's narrow pane, its words cut. The box now takes the window while it
  is open, centred, with the list and the agent dim behind it, and gives
  the window back when it closes.

## [0.47.0] - 2026-11-16

### Added

- **Type straight into an agent beside the list.** On a desk, the console's
  window has two panes: the list, and the agent's own pane. Typing there is
  typing into the agent, with its /commands, @files and menus. ⏎ or a tap
  on a row shows that agent, and `ctrl+q` flips the keys between the list
  and the agent.
- **g shows a chain's agents side by side.** On a chain's row, `g` tiles up
  to four members' own panes on the right, most urgent first. `G` opens the
  chain's room.

### Fixed

- **A session in two chains is one row.** It showed once under each
  chain, and ↑↓ stopped at its second row.
- **Signed-out gh no longer shows as rate limit.** A `gh` with an invalid
  token reads GitHub signed out, and GitHub refuses it with a "rate limit
  exceeded" for its address. The console paused and said "GitHub's rate
  limit is low" all the time. It now says `gh not signed in · run gh auth
  login`.

## [0.46.3] - 2026-11-16

### Fixed

- **The list shows only sessions.** A pull request that no session drives
  no longer has a row of its own or counts as needing you. A session's own
  pull request stays a badge on its row.
  ([#424](https://github.com/blox-eng/matchblox/issues/424))

## [0.46.2] - 2026-11-16

### Fixed

- **A digit answers any agent's menu.** v0.46.0 sent the
  digit as a key, which the service refuses outside the demo, so no digit
  answered on a real machine. A permission prompt, a question, or a Codex
  or OpenCode menu now takes two presses in the chat, on a peer's
  session too. The service types the digit only while the menu the chat
  showed still stands.
  ([#422](https://github.com/blox-eng/matchblox/issues/422))

## [0.46.1] - 2026-11-16

### Fixed

- **A half-screen desk pane shows the list.** Half
  a laptop screen at 107 × 60 counted as a phone held upright, so it
  showed one pane and hid the list. Only Matchblox Pocket shows one pane
  for an upright screen now.
  ([#419](https://github.com/blox-eng/matchblox/issues/419))
- **A message to a session at a menu waits for the answer.** A question
  or a permission prompt refused the line's text. The console now queues
  the message and sends it once the menu is answered.
  ([#420](https://github.com/blox-eng/matchblox/issues/420))

## [0.46.0] - 2026-11-15

### Added

- **A list of sessions beside one chat.** The console's list groups
  every match by state: `NEEDS YOU`, `WORKING`, `HELD` and `IDLE`. A group
  with no match takes no row. A chain is one unit: its head and its
  members move together, to the group of its most urgent member.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **The chat shows the real pane and a line.** The chosen session's own
  conversation shows, cut to its words, with matchblox's line under it.
  `Enter` sends the text to the session the line names, on its own host,
  even when the list moves while you type.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **Answer in two presses.** A digit, or a tap on an option, marks the
  option. The same press again sends it. `Esc`, a move to another session
  or a new question clears the mark.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **Hosts and hidden hosts.** `s` shows the next host, then all hosts, and
  it reaches a hidden host too. A hidden host leaves only all hosts, its
  counts and its list. `h` shows it again.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **A paste goes in as one piece.** A text with a new line, or one over
  500 characters, goes as a bracketed paste. The service takes out control
  characters, and the text is up to 16384 bytes. It works in the console
  only: `matchblox send` does not change.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **A busy agent's message waits.** An agent that takes no typed text
  while it works gets the message when its turn ends. The line says so,
  and a session that ends first gives the text back to the line.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **Ship rows.** A pull request that no session drives has a row of its
  own in the list, with its badge. `Enter` or `N` on it starts a session
  on its branch.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **Pocket's belt taps.** Each key on the belt reaches the console as its
  own tap, and the tap names its phone. With a desk and Pocket on one
  console, the belt's taps still act. On a phone, `Esc` then a quick
  letter types the letter in the line.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **`Ctrl+L` hides the list,** and shows it again. With the list hidden,
  the header names each session that needs you.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))

### Changed

- **`Ctrl+O` goes into the agent's pane.** `ctrl+a m` comes back, to the
  chat you left.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **`g` opens the chain's room** from the list, and `h` shows a hidden
  host. `h` no longer folds recommendations: the tips are in the list's
  foot.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **The list's foot** holds `+ new`, the tips and the setup steps. Each
  opens in the chat's place.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))

### Removed

- **The board's columns,** `SHIPPING` and hiding a column. A pull request
  is a badge on its row.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **`←` `→` between columns,** the peek, the live view, the strip (`u`)
  and `v`. The chat takes their place.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **`Enter` and `a` into the pane,** and `]` and `[`. `Ctrl+O` goes into
  the pane.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))
- **Fold recs** (`h`). `h` shows a hidden host now.
  ([#411](https://github.com/blox-eng/matchblox/issues/411))

## [0.45.1] - 2026-11-15

### Fixed

- **An approval menu needs you.** A match whose hook asks you to confirm a
  command, such as `Hook PreToolUse:Bash requires confirmation`, is in
  needs you in the list, on the board and in `matchblox sessions`, also
  while Claude Code still says it works. A reply that only lists a `1. Yes`
  choice still takes your typed answer. ([#412](https://github.com/blox-eng/matchblox/issues/412))

## [0.45.0] - 2026-11-14

### Added

- **The console opens on a board.** Each match has one card in one of four
  columns: `NEEDS YOU`, `WORKING`, `SHIPPING` and `QUIET`. The header
  counts what needs you on every host and in every chain: `● 3 need you`.
  A card says what the match does, its pull request on its track, its
  context use and its chain. A card that changes its column lands: into
  `WORKING` its match strikes.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **The peek answers a question in two presses.** The chosen card shows
  what the agent said last and the options of its question. A digit, or a
  tap on an option, marks the option. The same press again sends it.
  `Esc`, a move to another card or a new question clears the mark.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **Hide a column, show one chain or one host.** A tap on a column's name
  hides it, and a tap on its `+ name` brings it back. `g` shows only the
  chosen card's chain, with its stoker's card and its talk line: the
  chain's room. `s` shows the next host, then all hosts.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **A menu on each card, and copy.** `m`, a right-click or a long-press
  opens it: copy the last message, the question, the pull request's link
  or the name, show its chain, go in, hide its column. `c` copies the last
  message. A drag on a desk copies the text under it. The setup steps "Let
  copy through" and "Check that copy reaches you" fix and prove the way to
  your clipboard.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **The strip.** One line under the board shows usage or the machine. `u`,
  or a tap on it, turns it. Every notice shows in its row for 2.5 seconds;
  the header never shows one.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **Matchblox Pocket has a Board layout on its key belt.** It follows the
  console: `◂`, the chosen card's keys, then `↑ ↓ ⏎`, and every other key
  of the board after them. A sideways swipe turns the board's page, and a
  long-press opens a card's menu.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **OpenCode reports its own state.** `matchblox setup` offers "Add the
  OpenCode plugin": it writes `matchblox.ts` into OpenCode's global plugin
  folder, and each OpenCode then writes its state to
  `~/.local/state/matchblox/opencode/<pid>.json`. The board then knows
  when OpenCode works, retries, or waits for a permission or a question.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))

### Changed

- **Two tabs: `board` and `machine`.** `Tab` turns them. The Ships tab
  goes: a ship is on its card. The stoker, Git, History and Panes are rows
  on Machine: `Enter` opens one, and `Esc` comes back. The dock goes: the
  strip and Machine show usage and the machine. Hosts opens from a host's
  row on Machine.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))
- **Keys that changed their job.** Your hands must learn them; scripts and
  commands do not change. Each says so once, the first time you press it.
  - `c` copies the last message. It opened the STOKER tab: the stoker is a
    row on Machine.
  - `v` shows the cards whole, or one line each. It was list only.
  - `s` shows the next host. It sorted the list: a column's order is fixed.
  - `g` shows one chain. It grouped the list.
  - `u` turns the strip. It turned the dock.
  - `p` merges the card's pull request, after a typed `y`. It opened the
    Ships tab.
  - `x` kills. It no longer merges.
  - A digit marks an answer, and the same digit sends it. The digits
    opened tabs.
  - `Esc` closes the menu, clears a mark, the search and the chain. It
    goes back to Hosts only from a host that has not answered yet. It
    went back to Hosts.
  - `S`, and `Space` and `X` outside Machine's git view, go.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))

### Fixed

- **An agent's own report decides its column.** A session that showed a
  question menu could sit in `QUIET`, and one that ran shells could sit in
  `NEEDS YOU` on an old question. Now the state that Claude Code, and
  OpenCode with its plugin, report wins: `waiting` needs you, `busy` and
  `shell` work. A restart of the service loses no wait. An agent with no
  report is read from the last lines of its pane only.
  ([#372](https://github.com/blox-eng/matchblox/issues/372))

## [0.44.1] - 2026-11-14

### Fixed

- **Narrower Cursor panes no longer replay the chat twice.** Measured on
  Cursor 2026.10.19 (#402): when its pane gets narrower, Cursor prints its
  whole chat once with no clear before it, clears 0.25 s later, and prints
  it again 0.5 s after that. The guard of v0.44.0 held neither print. It now
  holds from the width change itself and waits out Cursor's pause. On a
  chat of 1,600 lines, going from 216 to 180 columns sent 289 kB to the pane
  without the guard and 87 kB with it; the last screen is the same.

## [0.44.0] - 2026-11-14

### Added

- **Long Cursor chats stay at the bottom on resize.**
  Cursor's CLI clears the screen and prints its whole chat again each time
  its terminal's width changes: when a phone or a second terminal shows the
  pane, or you resize your own. On a long chat that scrolled for minutes.
  matchblox now starts Cursor behind a guard. During that replay the pane
  shows one line, `Cursor redraws for the new width…`, then the last 1,000
  lines of the chat and the input box. Keys you type meanwhile reach Cursor.
  The pane still takes each terminal's size. The guard is for sessions that
  matchblox starts, switches or recovers, on Linux and macOS; a session
  that runs now gets it at its next start. It is measured on a stand-in for
  Cursor (1.4 MB of replay becomes 74 kB), not yet on a real long chat: if
  a replay still scrolls by for you, say so in #399.

### Fixed

- **A process that an agent leaves behind on a terminal of its own does not
  pass for you.** It is placed in that agent's pane, as its other processes
  are.

## [0.43.1] - 2026-11-13

### Security

- **`"auto"` installs only a build whose provenance it checked.** In v0.43.0,
  auto installed on the checksum alone when no logged-in `gh` could check
  the build's provenance, and said `provenance not checked` after. No person
  is there, and the checksum comes from the same release as the binary. Auto
  now changes nothing without a checked provenance, and does not run the
  download. The offer says why, for example `gh is not logged in`, and auto
  tries again after the next look. For auto, the service's user needs a `gh`
  that is installed and logged in, on the service's `PATH`. An install that
  you start (`Enter` on the offer, `u` on a host, `matchblox update`) is as
  before. See [Config](https://docs.matchblox.com/config/#update).
  ([#394](https://github.com/blox-eng/matchblox/issues/394))

## [0.43.0] - 2026-11-12

### Added

- **The console offers a new release.** The service looks for the latest
  release when it starts and once a day. When one is newer, Sessions shows
  the step "Update to v0.43.0" under `SET UP`. `Enter` shows what it installs
  and what it checks first. A typed `y` installs it with the checks of
  `matchblox update`. The service runs again on it, and the console starts
  again or says `quit and open matchblox again`. Your sessions run on. A
  failed install stays on the offer: it says that nothing was changed and
  that `Enter` tries again, then the reason. When the restart does not come,
  `SET UP` shows "Restart for v0.43.0" and asks you to quit matchblox and
  open it again. While a clone runs, the install says
  `a clone of o/r runs. Update when it ends.` A Homebrew install shows
  `brew upgrade matchblox` instead. After three days of failed looks,
  `SET UP` shows "Release check fails", with the reason and the command.
  ([#390](https://github.com/blox-eng/matchblox/issues/390))
- **`[update] mode` picks `"offer"`, `"auto"` or `"off"`.** `"offer"` is the
  default. `"auto"` installs a release by itself, once. It waits a day after
  this machine first saw the release, then until no stoker run is on and no
  clone runs.
  During the day, the offer says when auto installs it. While it waits on
  work, the offer says why. Closing the offer does not stop auto. The
  console then says
  `updated to v0.43.0 at 03:12`. The service installs with no person there:
  when no logged-in `gh` checked the build's provenance, the console adds
  `· provenance not checked`. From the start of an install until matchblox
  runs again on the new release, a new clone is refused.
  `"off"` never looks. See [Config](https://docs.matchblox.com/config/#update).
  ([#390](https://github.com/blox-eng/matchblox/issues/390))
- **A host on another release says so on its row.** Hosts shows
  `v0.38.1, behind this console (v0.42.0)`. `u` and a typed `y` update a
  host that is behind, and `d` dismisses the note. A host too old for `u`
  shows the command to run on it.
  ([#390](https://github.com/blox-eng/matchblox/issues/390),
  [#389](https://github.com/blox-eng/matchblox/issues/389))

### Changed

- **A console never puts its older build back over a newer service.** It
  says `R start again · service v0.43.0, console v0.42.0`, and `R` starts
  the console again on the new release.
  ([#390](https://github.com/blox-eng/matchblox/issues/390))

### Fixed

- **An update no longer ends the tmux sessions the service started under
  the keep-running unit.** The service now runs the new binary in its own
  place, and the Linux unit ends only `matchblox serve` when it exits.
  Open the step "Keep matchblox running" under `SET UP` once to get the new
  unit text. ([#390](https://github.com/blox-eng/matchblox/issues/390))

  **The update to this release is the last one that can end them.** The
  service of v0.42.0 or earlier does that update with its old code. On Linux
  with the keep-running unit, it still ends every tmux server that the
  service started: the stoker's (`tmux -L matchblox`), and any other that did
  not run before the service opened a session on it. A tmux server that you
  started is not touched. Run `matchblox update` when no stoker run and no
  clone is in flight, and when you can lose those sessions. Then open the
  step "Keep matchblox running" once. Later updates end nothing.

### Security

- **Only a person at a console opens a `SET UP` step or updates a host.**
  An agent's session, a session the stoker drives and a `matchblox` command
  are refused. `matchblox update` in your own shell still updates this
  machine. See [Limits](https://docs.matchblox.com/limits/) for what this
  does not stop.
  ([#390](https://github.com/blox-eng/matchblox/issues/390))

## [0.42.0] - 2026-11-12

### Changed

- **A switch waits for the agent's task record.** Before it captures the
  evidence, an idle Claude Code or Codex agent is asked to update its task
  record, and the switch waits for it for up to 3 minutes. The console shows
  the wait with the time, and `esc` switches now. `matchblox switch` prints
  the wait to stderr, and Ctrl-C switches now. `--no-refresh` skips it. The
  capture says whether the record was written for this switch, or why it was
  not. ([#336](https://github.com/blox-eng/matchblox/issues/336))

## [0.41.0] - 2026-11-12

### Added

- **Each chain has a room.** `Enter` on a chain's head row, or `⌥s` on any
  of its sessions, opens it: what waits for you first, the stoker's card
  and plan, the matches with their inbox, the chain's ships and worktrees,
  and a talk line to its stoker. The first words to a chain with no stoker
  start one, with no launch sheet. `y` gives a go, and asks first for a
  typed `y`: every go acts outside the session. `]` and `[` walk the chains.
  ([#326](https://github.com/blox-eng/matchblox/issues/326))
- **⌥s flips between a session and its chain's room.** In an agent's pane,
  `⌥s` goes to its room and back, and `⌥n` walks the chain's matches. Each
  terminal comes back to its own session. A shell keeps the keys. Prefix
  `s` flips where Option is not Meta; tmux's session tree moves to prefix
  `S`.
  ([#326](https://github.com/blox-eng/matchblox/issues/326))
- **A feat pull request changes the landing page or says why not.** CI's
  `Landing page` step, and a hook before an agent's `gh pr merge`.

### Changed

- **The header counts the stokers that run: `≋ 2`.** It was `stoker · 2
  chains`; the dock still counts the chains.

## [0.40.3] - 2026-11-11

### Fixed

- **The way back finds a console you started inside tmux.** `Ctrl+M`,
  prefix `m` and a tap on `◂ matchblox` went only to a session named
  `matchblox`. A console run in a pane of another session said `No
  matchblox console here`. It now goes to that pane. The console binds the
  tap on `◂ matchblox` too, over an older line in your tmux config.
  ([#354](https://github.com/blox-eng/matchblox/issues/354))

### Changed

- **`Ctrl+M` in the console goes back, as `Esc` does.** What is open
  closes, a search clears, then the hosts list shows. One back gesture now
  works everywhere: in a pane it goes to the console, in the console back
  to the hosts. ([#360](https://github.com/blox-eng/matchblox/issues/360))
- **Built with Go 1.27.4.** A build from source needs Go 1.27 or later: the
  install script and the README say so.

## [0.40.2] - 2026-11-11

### Security

- **Built with Go 1.26.11.** It fixes an HTTP/1 server crash in Go's own
  `net/http` (GO-2026-6859), which the relay and the update check reach.

## [0.40.1] - 2026-11-10

### Fixed

- **Agents stop flickering when the console shows them.** The live view
  sized the agent's own tmux window to itself, and each resize made Codex
  and Cursor draw their whole screen again, in the view and in their pane.
  The view now leaves every window as it is: a text agent's lines wrap to
  the view, and a full-screen agent keeps its shape, cut at the edge with
  a `›`. A window an older version left sized gets its size back. On a
  phone, the selected row shows the agent's question.
  ([#351](https://github.com/blox-eng/matchblox/issues/351))

## [0.40.0] - 2026-11-10

### Added

- **One command joins a chain.** `matchblox chain <who>` joins the chain of
  `<who>` at once, or forms one named after the match that ran it. A chain
  is a team: every match in it hears every other. A chain's name joins it
  too: `matchblox chain hearth`. The console shows each join for a moment.
  ([#368](https://github.com/blox-eng/matchblox/issues/368))
- **A match may be in several chains.** Each chain hears only itself.
  `matchblox unchain <chain>` leaves one, `--all` every one. Sessions draws a
  shared match in its first chain's fuse and adds `· also in <chain>`.
  ([#368](https://github.com/blox-eng/matchblox/issues/368))

### Changed

- **A send to a busy mate waits in its inbox.** A question, a permission
  prompt, a park, a draft or copy mode no longer refuses a send: the line
  waits, the sender hears why, and later hears when the mate got it. A mate
  that waits for your answer in plain text still gets the line typed, and a
  waiting line is typed at the mate's next rest. A line
  a full inbox drops tells its sender. A send to OpenCode is kept.
  ([#368](https://github.com/blox-eng/matchblox/issues/368))
- **A mate stays in its chain while its pane lives.** An agent that exits
  in a pane still open stays, not seen; it leaves when its pane closes.
- **A match in several chains has one stoker.** The stoker of its first
  chain whose run is on drives it, and the other chains' stokers do not.
  Chains never merge, so a chain stoker no longer hands its order over on
  a merge.
- **Chains and sends reach panes through one small layer** (`internal/mux`),
  the first step to a multiplexer other than tmux.

### Removed

- **Chain requests.** No ask waits for the other side, and no match hears
  `asks to chain with you`.
  ([#368](https://github.com/blox-eng/matchblox/issues/368))

### Fixed

- **A switch keeps the chain.** `matchblox switch` starts the new agent in
  the match's place in its chain, with its news. The new agent hears who it
  is chained with, and no mate has to chain again.
  ([#333](https://github.com/blox-eng/matchblox/issues/333))

## [0.39.1] - 2026-11-10

### Fixed

- **The console answers a key fast on a busy host.** The console now runs at
  the normal CPU priority. The service and the one-shot commands stay at the
  lowest. Before this fix, a host at load 80 showed each ↑ and ↓ about half a
  second late over ssh. A wheel tick, or a swipe on a phone, also costs about
  40% less: it reads the frame on the screen and does not draw a second one.

## [0.39.0] - 2026-11-09

### Added

- **A family of stokers.** A chain can have a stoker of its own. You talk to
  the chain, and its stoker answers: `Enter` on the head row of its fuse opens
  its stoker's pane, or `matchblox stoker order <chain> "<text>"`. `F` on a
  member, or `matchblox stoker new --chain <who>`, starts one. A chain stoker
  drives the matches of its chain only, and its gos are never more than its
  giver's. Only the console or the host stoker gives gos: a shell's `--go` is
  refused, so an agent in a pane matchblox has not seen yet cannot grant
  itself merges. At
  night the host stoker heads the family and gives each chain stoker its
  orders. The STOKER tab lists every stoker, and `[stoker] max_chains` (4)
  caps how many run at once.
  ([#304](https://github.com/blox-eng/matchblox/issues/304))

### Fixed

- **A hook's event is not lost while the service is busy.** The hook stays
  until the service has read the pane of its process. Before this fix, a
  slow service read the pane after the hook had ended and dropped the event.
  ([#304](https://github.com/blox-eng/matchblox/issues/304))

## [0.38.2] - 2026-11-09

### Changed

- **On the phone, a tap on a session goes into it.** The first tap goes into
  the agent's pane, as `Enter` does, so what you type reaches the agent. It
  no longer opens a read-only view first.
  ([#352](https://github.com/blox-eng/matchblox/issues/352))

## [0.38.1] - 2026-11-09

### Fixed

- **Enter no longer ends the console.** Going into an agent's pane gives
  your terminal a tmux session of its own. Since 0.38.0, the option that
  ends that session once you leave it landed on the console's own
  `matchblox` session instead, so the console ended as you went in, and
  each jump left a session behind. Every step now names the jump's own
  session. `Ctrl+M` with no console says how to open one, not a bare tmux
  error. ([#354](https://github.com/blox-eng/matchblox/issues/354))

## [0.38.0] - 2026-11-08

### Changed

- **Enter goes into the pane.** `Enter`, `a`, `→`, `ctrl+o` and a tap go into
  the agent's own tmux pane, on every host and device, and move only the
  screen that asked. Sessions shows the selected agent's live screen,
  read-only; the wheel scrolls it back. The phone's command keys type into
  the agent's pane. The key-giving chat is gone; the demo shows a stand-in
  for the pane. A session you go into while the stoker rests is yours: the merge
  guard lets it be. ([#334](https://github.com/blox-eng/matchblox/issues/334))

## [0.37.0] - 2026-11-08

### Changed

- **A switch asks only for what is yours to say.** The Switch agent form
  starts on **continue** with an empty **extra** field: anything you type
  goes to the new agent after matchblox's fixed switch prompt and takes
  priority over the handover. **no task** starts it with nothing, by arrow
  or by tap. The confirm shows the switch only, without the wait for an
  evidence preview. `matchblox switch --extra "<words>"` does the same from
  the command line, with the same limit. A switch whose agent is seen to
  start a turn while the handover is read, or whose pane has a new session
  by then, asks you to switch again. A transcript over 64 MB is read for its
  two ends, so the switch stays quick.
  ([#335](https://github.com/blox-eng/matchblox/issues/335))

### Fixed

- **A switch keeps your goal and corrections.** The handover read only the
  last 128 KB of the outgoing agent's transcript, and tool output filled it:
  in long sessions, 0 or 1 of your prompts reached the new agent. It now
  reads the transcript from its start and keeps your first prompt, your
  latest prompts and the last replies. Slash-command arguments stay in. A task
  record the old agent never filled in is named as such, not passed on as its
  claims. Compaction summaries, interrupt markers, shell output and subagent
  rows stay out, and a long prompt keeps the instruction at its end. Words
  inside a reply, another match's message, or the switch prompt of this or an
  earlier release can no longer pass as your own. A prompt too large to read
  leaves a marker instead of a silent gap.
  ([#335](https://github.com/blox-eng/matchblox/issues/335))

## [0.36.0] - 2026-11-08

### Changed

- **The page tells one story.** matchblox.com reads as one matchbox, from
  the strike to the last match, in half the words. The first match glows
  until you touch the chain, and a shared link shows a card.

## [0.35.0] - 2026-11-07

### Changed

- **Tap a match to light the chain.** On matchblox.com, the chain reaction
  now follows the console, and a tap on any match lights it: the fire runs
  both ways from there. The page says what matchblox does in fewer words,
  and names tmux once, as the engine it runs on.

### Fixed

- **A cancelled git scan says it stopped.** A scan cancelled before its walk
  ended could return no repos and no "stopped after" line, so it read as "no
  repositories". It now always says it stopped.
  ([#328](https://github.com/blox-eng/matchblox/issues/328))

## [0.34.0] - 2026-11-07

### Added

- **Chains across repos.** Two agents in different repos on one machine can
  chain by name, and an agent in a folder outside any repo can too. A move
  to another repo keeps the chain. `matchblox sessions` and `matchblox chain`
  name each agent's repo, and news and asks from another repo say which. A
  cleared chat hears once who it is chained with.
  ([#309](https://github.com/blox-eng/matchblox/issues/309))

## [0.33.1] - 2026-11-07

### Fixed

- **A dropped host jump says so.** When the ssh of a host jump drops in the
  middle of an escape sequence, the pane showed nothing for 5 seconds and
  the line "ssh exited … Press Enter to go back" never came. The line now
  shows at once.
  ([#313](https://github.com/blox-eng/matchblox/issues/313))

- **The demo's History tab names its two hours.** It read "last 1h59m"
  until the second snapshot came, because the seeded trend was one point
  short of two hours.
  ([#310](https://github.com/blox-eng/matchblox/issues/310))

## [0.33.0] - 2026-11-06

### Added

- **Chain reaction.** Two matches in one repo learn of each other between
  their steps. Once both run `matchblox chain`, they hear each other's
  commits, branch changes, finishes and waits between their steps, and
  `matchblox send` reaches them. A send to a match outside the chain fails.
  Sessions joins a chain's matches with a fuse, and `[chains]` in the config
  sets the notice and the send.
  ([#299](https://github.com/blox-eng/matchblox/issues/299))
## [0.32.1] - 2026-11-06

### Fixed

- **The chat scrolls an agent that does not read the mouse.** A swipe on the
  phone, or the wheel, moves through the pane's history, and the key line says
  how far back you are. The next key only comes back to the live screen.
  Before, the chat said `not scrolled` and did not move.
  ([#300](https://github.com/blox-eng/matchblox/issues/300))

### Added

- **A Ctrl key on the phone's belt.** Add `Ctrl` to Mine, tap it, and the next
  letter goes with ctrl. The chat now sends ctrl with most letters, not only
  `a` and `c`. ([#300](https://github.com/blox-eng/matchblox/issues/300))

## [0.32.0] - 2026-11-04

### Added

- **Try a demo in Matchblox Pocket.** A person with no computer to pair taps
  `Try a demo`. The app scans a code of its own and opens the real console on a
  made-up machine inside the app, with no network. The person answers the
  agent that waits, and when it finishes, a sheet shows the install line with
  `Copy` and `Send to my computer`. Pairing a real host removes the demo.
  ([#282](https://github.com/blox-eng/matchblox/issues/282))

### Changed

- **The first tap on the phone's console clicks.** It no longer needs a second
  tap. Turning the phone back reopens the chat on every host.

## [0.31.0] - 2026-11-03

### Changed

- **The chat is a window on the agent's pane.** The wheel, a swipe, `PgUp` and
  `PgDn` go to the agent, and the agent scrolls itself, as it does in tmux. A
  fullscreen agent now scrolls in the chat. Before, the wheel read tmux history,
  which holds nothing of a fullscreen agent's conversation. The console no
  longer reads tmux history. An agent that does not read the mouse says so, and
  says to open its pane.
  ([#288](https://github.com/blox-eng/matchblox/issues/288))

## [0.30.1] - 2026-11-02

### Fixed

- **A key shows sooner in the console and the chat.** The console draws 60
  frames a second, not 15, so a key waits about 11 ms, not 37 ms. The chat
  reads the agent's screen again just after each key, so what you type no
  longer waits for the next 150 ms read.
  ([#285](https://github.com/blox-eng/matchblox/issues/285),
  [#286](https://github.com/blox-eng/matchblox/issues/286))

## [0.30.0] - 2026-11-01

### Changed

- **The chat shows the agent's own question.** The console's question card is
  gone. The agent's menu draws at the chat's size, every key goes to it, and a
  tap on one of its numbered options picks it, once the chat has the keys.
  The guards stay for each key that can answer. A chat at a question or a
  permission prompt needs 16 rows for the agent, and Sessions splits only with
  that room. A paste with a line break is refused at a menu. `matchblox send
  --pick` still answers from a script.

### Removed

- **The now line.** Sessions no longer draws a time lane on each row, its axis
  or the `│` at now. The name takes the room. List only (`v`) stays.
  ([#280](https://github.com/blox-eng/matchblox/issues/280))

## [0.29.0] - 2026-10-30

### Added

- **One console over every host you show.** On Hosts, `space` shows or
  hides a host, and `Enter` opens one console of the ticked hosts.
  `matchblox` with added hosts opens that console; `matchblox ws-1` still
  opens `ws-1` alone. Sessions is one queue, and a wait on any host is at
  the top. A row names its host (`train-loop gpu-1`), and the header says
  `3 hosts`. Each host connects, reconnects and fails on its own. With two
  or more hosts, from 30 s after its last snapshot, a lost host's rows stay
  in their groups and say `stale`, and the header says `· gpu-1 stale`. A host that cannot connect
  is one row with its fix. A key on a row goes to the row's host, even when
  two hosts have the same pane id; it is refused while that host is lost.
  Ships, Git and Panes list every host's rows. Machine, History and Stoker
  show a section for each host. The dock shows one usage row for each
  account label and window, with a cell for each host, and the stoker is one for each
  host (`stoker 2/3`). Hidden hosts are kept in
  `~/.config/matchblox/hidden`, and the header says `· 1 hidden`. No
  service changes, so an older matchblox at the same protocol version
  works. A host at an older protocol version is a row with `⏎ connect`; a
  newer one says to update the console. A host that connects and sends no
  state is a row that says why. See
  [Remote hosts](https://docs.matchblox.com/remote/#see-every-host-in-one-console).
  ([#198](https://github.com/blox-eng/matchblox/issues/198))
- **List only (`v`).** The detail pane and the dock fold, and the list takes
  the screen. The selected row opens in place. A tall screen, such as a
  phone held upright, starts in list only; a desk starts in the full view. The phone and the desk each
  keep their own choice. The key line says `list only v` or `full view v`.
  ([#198](https://github.com/blox-eng/matchblox/issues/198))
- **The now line.** From 107 columns of list, each session has a lane on
  one time scale: 2 hours back and 1 hour ahead, 5 minutes in a cell. One
  line marks now, from the top of the list to the bottom. A session on a
  limit runs dotted to its reset. The lane starts when the console opens,
  and the console fills it from the snapshots it receives.
  ([#198](https://github.com/blox-eng/matchblox/issues/198))

## [0.28.0] - 2026-10-28

### Added

- **Sessions always offers `+ start a new session here`.** A ghost row under
  the sessions: `⏎` opens N on its folder with the cursor on the agent. Here
  is the repo the console was launched in (not over SSH, not home), else the
  repo used most recently. With no session it comes first and has the
  cursor, two quick starts follow for the next most recent repos, and it
  replaces `no agent sessions found in tmux`. No session key acts on it,
  and the Sessions count leaves it out. The dock now stays at its fewest
  lines when the body is only a few rows short, and the body scrolls.
  ([#175](https://github.com/blox-eng/matchblox/issues/175))

## [0.27.0] - 2026-10-28

### Added

- **You get your agents back after your tmux server dies.** While your
  agents run, the service keeps a recovery record (`recover.json` in its
  state folder): each agent's conversation, which follows `/clear` and
  `/resume`, its tmux session, folder, branch and tmux server. An agent
  you quit leaves it; the agents of a server that died stay 14 days.
  `matchblox recover` lists them as live, can reopen, or cannot reopen
  with the cause and the fix: a folder that is gone, another branch or
  repository, no saved history, an agent not installed, a conversation
  another Claude Code process has open, or a session that signed in
  through your shell (Bedrock, Vertex, an API key set there), which it does not
  move to your default sign-in. `matchblox recover --all` (or `recover
  <name>…`) reopens each in its folder and tmux session with `claude
  --resume`, `codex resume` or `cursor-agent --resume`. It sends no
  prompt and replays no command, so each agent waits for you; it says
  reopened only for an agent that still runs a moment later, and a
  second run starts nothing. `--dir` gives a moved folder its new place.
  Claude Code, Codex and Cursor; Cursor's history is not checked.
  ([#215](https://github.com/blox-eng/matchblox/issues/215))

### Fixed

- **matchblox's tests leave your tmux servers alone.** The test suite
  clears `$TMUX` and `$TMUX_PANE` and gives `$TMUX_TMPDIR` a new empty
  folder. A tmux with no socket in a test, or in the code it tests, then
  finds no server of yours: not the one `$TMUX` named, and not the default
  one. A test that starts tmux names its server, unless the call is marked
  as deliberate. A server a test leaves behind is ended with the test
  binary. On Linux, CI checks that two sentinel servers, one of each kind,
  survive the whole suite.
  ([#215](https://github.com/blox-eng/matchblox/issues/215))

## [0.26.2] - 2026-10-28

### Fixed

- **Each ship names the session that owns it now.** On every sample, a
  session in a worktree on the head branch of an open PR of the repository
  owns it, never on a fork's branch of the same name. Else the session
  whose transcript found it owns it, if that session still runs, with its
  pane and name of now. Else the ship has no session. A session that moves
  pane, resumes or changes branch takes its ships along, and a pane that
  another session takes over takes none, not even for a merge. A ship with
  no owner reads `by no session` in the Ships tab, and `Enter` there opens
  New session in the worktree on its branch, else in its repository's main
  checkout; the stoker's brief names the same start. `ships --json` gives
  the owner's `name`, `pane` and `since`, and the stoker messages a
  session by name, never by pane.
  ([#80](https://github.com/blox-eng/matchblox/issues/80))
||||||| parent of bfaf151 (test: matchblox's tests leave the builder's tmux server alone (#215))

## [0.26.1] - 2026-10-28

### Fixed

- **A swipe scrolls in a host jump again, and a drag selects there.** Each
  jump's session has its own key table since v0.25.0, and tmux then skips
  its default mouse keys: on a phone a swipe in a jump scrolled nothing.
  Each jump's table now holds tmux's own mouse keys for a pane (wheel,
  click, drag, border drag), and the host's side takes the mouse, so a
  swipe scrolls the agent's history there. (#240)
- **A connect from Hosts asks ssh's questions in the console.** It gave
  the raw terminal to `matchblox connect`, so ssh asked for a host key or a
  password as plain text. Now a host key, a password or a passphrase shows
  in the same field as a jump's, and `esc` ends the ssh. A login by key,
  agent or Tailscale SSH asks nothing. A failure stays on Hosts and says
  why. `matchblox connect` typed in a shell still asks in that terminal.
  Not tested yet with a real ssh on macOS. (#242)
||||||| parent of 56dad68 (test: matchblox's tests leave the builder's tmux server alone (#215))

## [0.26.0] - 2026-10-27

### Changed

- **A session's row counts every pull request it drives, not only the
  first.** The row leads with the ship that most needs you (stuck, then
  waiting for you, in flight, merged, live) and adds a count of the others:
  `+1 stuck` or `+1 waits` when one of them needs you, else the furthest
  stage among them (`+1 merged`), and `+1` when the row is narrow. The
  count folds away before the track or the number. The detail, and the
  opened row on a phone, list the first three ships of the session, each
  with its track, then `+N more · p ships`. A list where each session has
  one ship looks as it did. (#235)
- **Every reader names the same ship for a session.** The idle reason on
  a row, `matchblox sessions --json` and the stoker's brief name the ship
  the row leads with, not the first in the tracker's report, so a row no
  longer shows one PR's track beside another PR's word. (#235)
- **A ship belongs to a session by its session id when both have one.**
  An agent started in a pane where another ran no longer takes that
  agent's ships; while a session's id is not read yet, its pane still
  pairs it. A Claude Code `/clear` starts a new session id, so the ships a
  session had before a `/clear` leave its row, its idle reason, `--json`
  and the stoker's brief. The Ships tab still lists them, but says their
  agent no longer runs: Enter and `a` do not reach it. Not tested yet with
  a live `/clear`. The stoker's merge guard still pairs by pane, as before,
  so it still lets that agent merge those PRs. (#235)
||||||| parent of 578d056 (test: matchblox's tests leave the builder's tmux server alone (#215))

## [0.25.1] - 2026-10-27

### Added

- **The console asks the login of a host once, in the console.** One ssh
  connection per host is shared for 10 minutes, in
  `$XDG_RUNTIME_DIR/matchblox/ssh` or `/tmp/matchblox-<uid>/ssh`. It takes
  no forwarding from `~/.ssh/config`, and ends 15 seconds after the
  network goes. A password, a passphrase or a new host key
  shows in a masked field in the console, never in the raw terminal. A host
  key needs a typed `yes`.
  ([#214](https://github.com/blox-eng/matchblox/issues/214))
- **The console offers your key for a host that asks a password.** It takes
  the most secure key first: a security key in your agent, then a key in
  your agent or `~/.ssh`, then a new key with a passphrase. A typed `y`
  installs it, and the install only appends to `authorized_keys`. On macOS
  the console also offers the Keychain lines for `~/.ssh/config`, which
  every OpenSSH reads, not only Apple's.
  ([#214](https://github.com/blox-eng/matchblox/issues/214))
- **A jump works on a Tailscale SSH host.** The console shows the link of
  Tailscale's check (`c` copies it), says why a tailnet policy refuses you,
  and warns on the Hosts row that the gate does not hold there.
  ([#214](https://github.com/blox-eng/matchblox/issues/214))

### Fixed

- **A jump from a console to a host no longer opens matchblox inside
  matchblox.** The jump opens in its own tmux session, with one status line.
  `◂ console` (tmux 3.4 or newer) or the home key goes back and ends the
  jump, and so does prefix `m`: a jump that you leave ends, and nothing
  runs on unseen. A failed ssh waits for Enter, then goes back to the
  console.
  ([#214](https://github.com/blox-eng/matchblox/issues/214))

## [0.25.0] - 2026-10-27

### Added

- **A match knows its workspace and how to find its peers.** New and
  switched sessions receive a private environment brief and a task record
  that survives compaction. Repository instruction files stay unchanged.
- **Switches preserve handover evidence before replacing the agent.** The
  capture contains the outgoing task record, recent conversation text when
  available, the last reply and checked Git state. Missing context stays
  unknown. The console previews the evidence before confirmation;
  `matchblox switch api --agent codex --preview` reads it without switching.

### Fixed

- An agent on a tmux server that matchblox does not list no longer takes
  the row of a listed pane with the same pane id. It shows outside tmux.
- **Codex starts with workspace trust and workspace-write network access**
  through both `new` and `switch`. The settings apply to that invocation.
  Sandbox mode and command approval policy stay as configured. A folder
  just cloned still asks, as Cursor does. An explicit untrusted project or
  an unreadable account configuration stops the launch.

## [0.24.0] - 2026-10-26

### Added

- **N's `where` is a list of your repositories.** While `where` has focus,
  the list fills the form box and the other lines fold to one faint line.
  Each repo shows its worktrees under it, with the path, the branch, the age
  and `N live`: the sessions in the repo and in its worktrees together, and
  no match glyph on a repo row. SUGGESTED comes first (a repo with a live
  session, then where matchblox last started one, then the last activity),
  then ALL by name. Typing filters; a path that starts with `/`, `~` or `.`
  matches whole folders only, and a path that is not a known folder is the
  first row. matchblox records where its sessions started in `used.json` next
  to its state. It needs no scan consent, and `matchblox scan off` keeps it.
  An empty list says `no repos known yet · type a path, or paste a git URL`,
  and `matchblox scan finds your repos` when the scan was never answered.
  ([#174](https://github.com/blox-eng/matchblox/issues/174))
- **N clones a git URL.** Paste `https://…`, `ssh://…`, `git@host:o/r` or
  `gh:o/r` in `where` and the list shows `start in <path> (already a clone
  of o/r)`, `clone o/r into <folder>` and `clone anew into <folder>`. A bare
  `o/r` filters your repos first and shows the clone rows after. `⏎` on a
  clone row starts the clone in the service and goes to branch; `where`
  shows `cloning o/r… 42%`, the last `⏎` waits (`starts when the clone is
  done`) and `esc` stops the clone and deletes the partial folder. A clone
  goes through a hidden `.<name>.cloning` folder and takes its name when it
  is done. Beside it, `.<name>.cloning.owner` holds the pid of the service
  that clones, until the clone ends. A leftover folder is cleared only when
  that file names a process that is gone; with no file, or a live owner, it
  is left alone and its name counts as taken. A taken folder name gets a match word (`ember`, `flint`, `spark`
  and more), then a 4-character tail. `[git] clone_root` (default `~/src`)
  is where clones go; `o/r` uses the protocol of `gh config get
  git_protocol`, else https. `matchblox new --where <url>` clones (or
  reuses a clone), then starts, and waits up to 30 minutes: it takes a URL
  or `gh:o/r`, and a bare `o/r` there is a folder, so a typo never clones.
  A start that waits for its clone keeps the account you picked, and a new
  account still asks for its typed `y` once the clone is done.
  ([#176](https://github.com/blox-eng/matchblox/issues/176))

## [0.23.2] - 2026-10-26

### Fixed

- **A service that waited for the socket restarts for an install made
  meanwhile.** A service started by the user unit that waited while you
  installed a new matchblox used to take the new binary for its own once it
  took over, and run the old code on, with no console to replace it.
  ([#212](https://github.com/blox-eng/matchblox/issues/212))

## [0.23.1] - 2026-10-26

### Fixed

- **A service whose binary was removed before it watched it stops.** It
  stops as uninstalled, instead of running on. The serve tests wait for the
  watch's first look rather than a fixed time, so they no longer fail under
  load.
  ([#212](https://github.com/blox-eng/matchblox/issues/212))

## [0.23.0] - 2026-10-24

### Added

- **Sessions shows which session started which.** A `codex exec` or
  `claude -p` that an agent starts shows as a branch under that session,
  instead of hidden or a stray row. The link is proven from /proc, never
  guessed. ([#206](https://github.com/blox-eng/matchblox/issues/206))

## [0.22.0] - 2026-10-24

### Added

- **A new session starts on the account you pick, or on a new one.** `N`
  picks the account. Claude Code and Codex sessions can run on an account
  folder beside your default sign-in, and Cursor sessions on macOS only for
  now. A new account is set up like the default, copied from it, or empty.
  matchblox presses through the agent's first screens to its sign-in link,
  and you finish the sign-in in the session. matchblox never writes the
  default sign-in. That the agents also leave the default sign-in as it was
  is not tested yet with a second real sign-in.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **`N` opens on the agent and the account you last started.** matchblox
  remembers the last agent, and the last account of each agent, across
  restarts. `matchblox new` without `--account` does not change the account
  `N` opens on. A console that has started something keeps its own last
  agent. The agent the service remembers opens only a console that has
  started nothing yet, for example after a restart. A new account becomes
  the account `N` opens on only once a session on it is signed in.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **Switch agent (`A`) starts the new agent on its last account.** This is
  the account you last started that agent on, while it is still there;
  else `default`. The confirm line names it. A switch never makes an
  account, and it does not change the account `N` opens on. A switch on a
  second real sign-in is not tested yet.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **`matchblox new` takes `--account <name>`, `--new-account` and
  `--setup like-default|copy|empty`.** `--setup` needs `--new-account`, and
  `--new-account` needs `--account`.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **A start on a new account asks for a typed `y`.** The row says
  `signing in` until the account is signed in, and `sign in by hand` when
  matchblox waits 20 seconds on a screen without a next screen it knows.
  An ask or a wait shows over both words. matchblox never reads a sign-in
  code and never types a password.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- A start or a switch on an account drops the agent's sign-in environment
  that the tmux server can pass on (such as `ANTHROPIC_API_KEY`,
  `OPENAI_API_KEY` or `CURSOR_API_KEY`), so the account's own sign-in is
  used. A start on `default` keeps it.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- The stoker starts sessions on `default` only.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- Cursor accounts read their plan usage from the account's `auth.json`, with
  `cursor_usage = true` (not tested yet with a second real sign-in).
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- USAGE and Sessions name each account, and a new account shows `signing in`
  until it is. A folder that you made by hand never shows `signing in`.
  `matchblox usage` names each account folder, and `matchblox sessions
  --json` gives `account_dir` and `signing_in`.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))

### Fixed

- A service whose socket file was removed before it began to watch it
  stops all the same, so the next console starts a new one; it used to
  run on, unreachable.
- **A copy of the default is cloned, and its own.** Files are cloned
  copy-on-write where the file system can, and copied byte by byte where
  it refuses. A link in the default that points inside the default points
  to the same place in the account, so the account reads its own files and
  never the default's. A link that points outside the default, or at an
  entry the account does not share, stays on the default's file and is
  named. The copy stops at 200,000 entries, 16 GiB copied byte by byte,
  or 90 seconds, and names every entry it left out. A cut copy is marked,
  and goes on where it stopped at the account's next start. Measured on
  macOS (APFS) with a real 2.0 GB `~/.claude` of 117 links: a copy took
  4.6 to 4.8 seconds and used no extra disk, all links into the default
  were kept inside the account, and a resume over a finished copy took
  about 0.16 seconds.
  Cloning on Linux is compiled and linted only: not tested yet.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **A start or a switch on an account says what it shared, skipped and
  refused.** It names each link still shared with the default and each
  entry not copied (five of each, then "and N more"), and says when a copy
  is cut and goes on at the next start. `N`, Switch agent and `matchblox
  new` show these notes after the start, and a new account names the
  session to sign in in (`sign in in <session>`). A start or a switch on an
  account that another start or switch is busy with is refused at once as
  busy, and one whose folder went away meanwhile is refused as gone. `matchblox new`
  waits the copy's 90 seconds on top of its 30 for a new or copy account,
  and so does `matchblox switch` when the agent's last account is a copy.
  Both say "failed" for a start that ran and failed and "refused" only
  when matchblox refused it, and `matchblox new` says "stopped after" the
  step that ran when a guard stopped the rest. `matchblox sessions` says
  "sign in by hand" on the line of a new account that matchblox gave up
  signing in.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **An agent's pane cannot start a session on an account, new or not, even
  when it says it is a console.**
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **The sign-in of a new account presses only what it sees.** matchblox
  sends a key only when the option it picks is the highlighted one, looks
  at the screen again right before the key, and sends it only to the agent
  first seen in the pane. It stops for good, and the row says `sign in by
  hand`, when you type in the pane or when the screen changes in any other
  way: a reflow when a client of another size attaches counts. It also
  says `sign in by hand` after 20 seconds on a screen without a next screen
  it knows. A key you type in the few milliseconds between its last look
  and its key can still be answered: tmux cannot close that gap. An agent
  that redraws slowly after a key is waited for. The screens, highlight
  marks and option labels were checked live on codex-cli 0.163.0 and
  Claude Code 2.1.308 up to the login choice; Cursor's screen and the
  sign-in after the choice are not tested yet.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **A switch runs on the account its confirm named, or is refused.** `A`
  and `matchblox switch` send the account they would start the agent on.
  If the agent's last account changed meanwhile, the switch is refused
  with `the last <agent> account is now <x>: switch again`, and nothing
  moves. A hand-made folder named two ways shows, and runs, under the
  spelling the list shows; a last account a start would refuse shows, and
  runs, as `default`.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **`N` names each account folder it does not offer, and why.** A folder
  under `~/.matchblox/accounts/<agent>/` whose name is not a-z, 0-9 and -,
  up to 10, was left out of the account list without a word. The form now
  names them under the account field, `not listed: Team (not a-z, 0-9 and
  -, up to 10)` (three named, then "and N more"), and an unreadable
  accounts folder says `accounts not read:` with its error.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **The default config folder is the default, however it is reached.** A
  `~/.claude` that is a symlink, with `CLAUDE_CONFIG_DIR` set to its real
  path, or `~/.Claude` on macOS, showed as a hand-made account. Both sides
  of the comparison now name a folder one way, links resolved and letter
  case as on disk. The account folders and a session's folder are read
  once, not at every sample, and a folder that failed to read is read
  again. A link retargeted while a process lives keeps that process's
  first reading.
- **A new account shares only the setup the list names.** Settings,
  instructions, commands, skills, plugins, hooks and a few caches are
  shared. Every other entry of the default stays with it, including one a
  later agent version adds: Claude Code's daemon and its key, token
  backups and job logs are never linked or copied.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- **A Codex account and the default share a directory.** matchblox counts
  Codex sessions per directory within each Codex home, so a session on an
  account and one on the default in the same directory each show their
  context and limits. Two sessions on one home in one directory still show
  "not measured".
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- An agent that the Codex app-server runs (such as `codex exec`) is not
  a session, and a `node` launch of `codex app-server` is no session either.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))
- A Cursor login that you just signed in to reads its plan usage within 30
  seconds, not after up to 5 minutes. Only a missing login is read again
  every 30 seconds. A token read that is denied or fails otherwise (the
  Keychain or `auth.json`) waits the normal interval, and USAGE says
  "Cursor's login token could not be read". USAGE says that Cursor's API
  has not answered yet only while the token is read or after matchblox
  asked the API.
  ([#170](https://github.com/blox-eng/matchblox/issues/170))

## [0.21.0] - 2026-10-23

### Added

- **The phone buzzes when an agent waits, with the app closed.** A new
  wait buzzes the phone through a small relay that stores nothing. The
  buzz text is sealed to the phone. Run `matchblox serve` with the door
  "Keep matchblox running" and no console needs to be open. Set
  `[push] off = true` to stop it.
- **The island shows the session that matters most, or your usage.** The
  Live Activity has two faces, Sessions and Usage, and the app's `Island`
  screen sets which one, which host it follows and which hosts buzz. A wait
  breaks through the Usage face for 60 s.
- **A tap opens that session.** The activity, its `Answer` and a buzz open
  the console on that session after Face ID; with no session on top, the
  host's console. The app needs iOS 18.

### Changed

- **The app needs iOS 18.** It needed 17.2. The island's channel needs
  iOS 18.
- **A phone paired before this release gets an id.** At start the service
  gives each old phone line in `~/.ssh/authorized_keys` an id, with a
  backup, so the phone can register for the buzz without pairing again.
  A line whose matchblox is older than v0.13 stays as it is: that gate
  would refuse the id. `serve.log` says how many lines it changed and how
  many it left.
- **`matchblox devices` shows the push of each phone.** A phone's row says
  `buzz on` or `buzz off` (with why: `[push] off`, or no host key), and
  `island yes` or `island no`. The service's last push failure shows under
  the list.
- **`[push] relay` names the relay.** It is `https://matchblox.sh`.

## [0.20.0] - 2026-10-23

### Added

- **`serve`, `status`, and `setup` warn when Tailscale SSH bypasses the
  gate.** With Tailscale SSH on, the host's MagicDNS name and Tailscale
  IP on port 22 are answered by tailscaled, so permanent paired keys'
  `restrict` and ForcedCommand never run on that path. The warning names
  `tailscale set --ssh=false` (or an OpenSSH address/port) as the fix;
  the docs cover the same. Pair still refuses before the QR when that
  path would answer the code ([#184](https://github.com/blox-eng/matchblox/pull/184)).
  ([#185](https://github.com/blox-eng/matchblox/issues/185))

### Fixed

- **`z` parks the right Codex session.** A `codex exec` run in a pane took
  the rollout of a Codex session that started after it in the same
  directory, with its id, so `z` on the run parked the session. Before its
  first turn, a Codex session took the rollout of a Codex app or editor
  thread there, of a subagent, or of a Codex session that started there
  after it and exited, also after matchblox restarts, or while it was
  down. A Codex started with
  `-C <dir>` counts in `<dir>`, and is measured from it. Now only the
  CLI's own sessions count, and a `codex exec` or `codex review` row takes
  none, with options before it or not.
- **A resumed Codex session shows its context.** `codex resume <id>` finds
  its rollout by the id, on whatever day it began, also from an npm install
  or with options such as `-m`. After you edit an earlier prompt (Esc Esc),
  Codex writes on in a new rollout, and matchblox follows it. After a
  `/new` or `/resume` in a Codex session (of a session from its
  directory, however old), or while another session in its directory (or
  the one `-C` names) is written after it, it shows "not measured" at the
  next sample. A resume that is not found shows "not measured", not
  "fresh", and so does a session with no rollout of its own yet, in a
  directory where an older Codex CLI rollout has been written since it
  started.
- **`z` says why a Codex session has no id.** One whose rollout cannot be
  told apart says so, not "park it after its first turn".

## [0.19.0] - 2026-10-23

### Added

- **N offers the repositories on your host, found once with your yes.**
  The first console asks `Find the Git repositories in your home folder?`
  (`y` / `n` / `p pick folders`) and never asks again. After a yes the
  service looks four folders deep in `~`, `~/dev`, `~/src`, `~/code`,
  `~/projects`, `~/work`, `[git] repos` and the new `[git] scan_roots`,
  reads each checkout's path, remote, branch and last use without running
  git, keeps the list on disk and scans again every 30 minutes. The list
  feeds N's `where`, not the Git tab, and goes nowhere but this host and
  its paired devices. `matchblox scan` scans now, in the folders given;
  `matchblox scan off` stops and forgets.
  The scan never waits on a folder that may not answer. On macOS it skips
  the folders macOS guards (`~/Documents`, `~/Desktop`, `~/Downloads`,
  `~/Library`, `~/Pictures`, `~/Movies`, `~/Music`) when the walk reaches
  them from above, so macOS never asks for them; a folder you name with
  `p` or `matchblox scan <folder>` is walked. Network folders below a
  root (NFS, SMB, sshfs, rclone and other FUSE remotes) are skipped by
  the mount table without being touched, while local mounts are walked. A
  folder that does not answer keeps its repos from the last scan and is
  not waited on again for 6 hours, unless you name it. Every folder
  skipped is named with its reason, in the console and in `matchblox scan`.
  Repos show in one form, symlinks resolved and letter case as on disk;
  a remote's password or token never shows. The console's question takes
  no key for a moment after it shows, never sits over a confirm, and says
  how the scan went: none found, stopped early only when a bound cut it.
  In `p`, a folder in double quotes keeps its spaces, and the folders
  that are not there are named and replace nothing; `matchblox scan` waits
  as long as a scan can take and says "refused" only for a refused yes.
  ([#173](https://github.com/blox-eng/matchblox/issues/173))

## [0.18.0] - 2026-10-22

### Added

- **USAGE shows each provider's logo in kitty and Ghostty**, through tmux
  too, while every terminal on the console's session can draw it; a phone
  or another terminal attached there brings back the marks. matchblox
  lets images pass through its own pane only. The logos are lobe-icons'
  (MIT). ([#183](https://github.com/blox-eng/matchblox/issues/183))

### Changed

- **USAGE names the provider of each account.** Two plans called "Team"
  read as `✻ Claude Team` and `❋ OpenAI Team`; Cursor, OpenCode and any
  other provider are named too. On a narrow dock the meter shrinks so
  the reset times stay whole.
  ([#183](https://github.com/blox-eng/matchblox/issues/183))

### Fixed

- **A known agent installed after the first run shows in Sessions.**
  The first run froze the agents it found into `agents`, so Codex
  installed later (or a session switched from Claude Code to Codex)
  never showed. Every known agent (claude, codex, opencode, gemini,
  cursor-agent, aider, crush, qwen) now counts wherever it is installed;
  `agents` adds others. The Codex app's `codex app-server` daemons are
  no session.
  ([#179](https://github.com/blox-eng/matchblox/issues/179))
- **Codex shows its context and limits.** macOS lists no open files,
  and Codex 0.163 closes its rollout after each write, so no open file
  named it and the session read as unmeasured with no limits. The rollout is now also found as the newest one
  of the session's directory begun and written since it started, when it
  is the only Codex there and the rollout is not a `codex exec` run's.
  ([#179](https://github.com/blox-eng/matchblox/issues/179))
- **`z` parks a Codex session.** Codex has no hooks, so its session had
  no id and could not be held; the id now comes from its rollout, and its
  pane still tells busy from idle.
  ([#182](https://github.com/blox-eng/matchblox/issues/182))

## [0.17.4] - 2026-10-22

### Fixed

- **`matchblox pair` stops up front when sshd cannot use the one-time
  key.** With Tailscale SSH on the address of the code (MagicDNS name,
  short name, or Tailscale IP on port 22), or when the host can see that
  `AuthorizedKeysFile` is not `~/.ssh/authorized_keys` (`sshd -T -C`, or
  the global line in `sshd_config`), pair showed a code that could never
  work and the phone waited five minutes. The host now refuses before the
  code, in the terminal and in the console, and names the fix. The
  console points at `tailscale set --ssh=false` for Enter; `--address`
  stays a terminal command. `--address` with an address that OpenSSH
  serves still pairs.
  ([#102](https://github.com/blox-eng/matchblox/issues/102),
  [#120](https://github.com/blox-eng/matchblox/issues/120))
- **The app tells a refused connection from a silent host.** A host that
  exits with status 126 or 127 and no reply used to read as "did not
  answer". The app now offers another address (Try again) and names
  Tailscale SSH as the host-side fix.
  ([#102](https://github.com/blox-eng/matchblox/issues/102),
  [#120](https://github.com/blox-eng/matchblox/issues/120))

## [0.17.3] - 2026-10-22

### Fixed

- **An agent started after `matchblox serve` shows in Sessions in a
  container too.** A new tmux session (or `matchblox new`) after the
  first process scan used to wait for the slow process clock (~10s), so
  a check at ~6s looked empty (`sessions: 0`, one idle pane). Listing
  panes every sample already wakes a full scan for a new pane or an
  agent command; regression tests pin the late-start case.
  ([#113](https://github.com/blox-eng/matchblox/issues/113))

## [0.17.2] - 2026-10-22

### Fixed

- **Sessions shows agents when the host has no UTF-8 locale.** With
  `LANG` unset, tmux printed the sampler's tab-separated pane list with
  `_` for each tab, so no panes were parsed and Sessions was empty. The
  sampler now runs those tmux calls with `-u` (list and capture), so
  tabs stay intact.
  ([#112](https://github.com/blox-eng/matchblox/issues/112))

### Removed

- **AUR (`matchblox-bin`) publishing and install docs.** AUR account
  registration is unavailable, so Publish no longer writes or pushes an
  AUR package. Homebrew (`blox-eng/tap/matchblox`) stays. Install with
  the script, Homebrew, or Go.

## [0.17.1] - 2026-10-22

### Fixed

- **`z` parks a Cursor session.** Cursor has no session file, so its chat
  id never reached the hold. The status line and hooks now name it, and
  park works after the first turn.

## [0.17.0] - 2026-10-22

### Added

- **`matchblox update` gets the latest release, and Homebrew and the AUR
  install matchblox.** The update makes the same checks as the install
  script: the checksum and, with `gh` logged in, that CI built it. When a
  check fails, nothing changes. When Homebrew or the AUR installed
  matchblox, it tells you their command instead:
  `brew install blox-eng/tap/matchblox`, `yay -S matchblox-bin`.
  ([#95](https://github.com/blox-eng/matchblox/issues/95))

## [0.16.0] - 2026-10-22

### Added

- **The app takes you back to matchblox in one move.** From any pane,
  swipe in from the left edge, tap `◂ matchblox` in the tmux status line,
  or press ⌘M on a hardware keyboard. It no longer takes the tmux prefix
  and `m` on the phone keyboard. The console gives tmux a key of its own
  for it, which no keyboard types, so it works whatever your prefix is
  and takes no key from the apps in your panes. The tap no longer needs
  the tmux mouse in the app.
  ([#121](https://github.com/blox-eng/matchblox/issues/121))

## [0.15.0] - 2026-10-22

### Added

- **`matchblox switch <who> --agent <name>` runs another agent in a session's
  pane:** same name, directory, park and ship, with a handoff line to start
  from. Switch it from the CLI, or `A` in Sessions.
- **`A switch` sits under the selected session, and a tap presses it.** A
  phone's opened row and the detail beside the list carry the session's
  keys; a tap on one presses it, so the iPhone app switches an agent with
  no keyboard. On a narrow phone the plan and the keys get a line each, so
  `! compact` is no longer cut.
- **Sessions says `outside tmux` for an agent with no pane.** The row and
  `matchblox sessions` name the place, instead of leaving it blank.

### Changed

- **A step asks for consent in a box, not on the bottom line** (#158).
  Kill, switch, merge, remove, connect, a jump and the stoker's take-over
  show what runs in a box over the dimmed screen: its title says what it
  does, its lines the exact commands, its foot the key. On a phone it rises
  above the key line; wider, it sits in the middle. A door's long diff keeps
  its confirm on the key line.

## [0.14.0] - 2026-10-21

### Added

- **Cursor sessions show their context, model and account.** A new setup
  step, "Show Cursor's context", taps Cursor's status line: each Cursor
  session then shows its context use and window from its first turn, as
  Claude Code's do, and Cursor's bar still shows. The account is the email
  and team in `~/.cursor/cli-config.json`, marked `⬢`, and USAGE lists it.
- **Cursor's plan usage in USAGE, when you turn it on.** With
  `cursor_usage = true` under `[limits]`, matchblox asks Cursor's API every
  5 minutes for the share of the month's included usage, as Cursor's
  `/usage` shows it, and when it resets. It reads the login token Cursor's
  CLI keeps in the macOS Keychain for each call, and never keeps it.
### Fixed

- **A renamed Cursor, Codex or OpenCode session shows its new name.** An
  agent that keeps no name of its own is named as its tmux window (which
  `r` renames), or its tmux session, no longer as its command.
- **`matchblox new` starts Cursor trusting the folder you chose**
  (`--trust`), so it does not stop at Cursor's trust prompt.
- **A Cursor session at its trust prompt waits for you.** "Do you trust the
  contents of this directory?" shows in the queue, as its approval menu
  does.

### Security

- **Built with Go 1.26.10.** It fixes ten advisories in Go's own `net/http`,
  `net/textproto`, `crypto/tls` and `crypto/x509` (GO-2026-6603 to 6617 and
  GO-2026-6809), which Cursor's usage call makes reachable.

## [0.13.0] - 2026-10-21

### Added

- **The box opens: pair a device in one gesture.** The door "Pair a
  device" and `DEVICES` on the Machine tab open the pair page in the
  console. It shows the matchbox with the code on its label. When the app
  reaches the host the box knocks; when it claims the code the box opens,
  the match strikes, and the label shows the device's name. Then the page
  shows when the device is in and what it did first. A device sees
  `DEVICES` but cannot pair or remove: it says to use the host's own
  terminal.
- **The app has no pairing form.** The scan is the consent: the box on the
  screen catches the code and opens, with haptics, and the console slides
  in. A device that cannot scan can paste the link. A failure shows the fix
  on the screen.
- **The pair code is half its area.** The v2 link packs the same facts in
  binary, so the code is at most 57 × 29 cells (v1 was 77 × 39) and fits a
  normal terminal.

### Changed

- **Build the app again with this release.** An older app cannot read the
  v2 link and says "This code is damaged…". The new app reads v1 and v2.

## [0.12.0] - 2026-10-21

### Added

- **Cursor's CLI is an agent like the others.** Sessions shows it, started
  as `agent` or `cursor-agent`. The setup step "Add the Cursor hooks" puts
  matchblox in `~/.cursor/hooks.json`, so a finished turn waits for you as
  `done` and a reply that asks as `asks`; its approval menu is read from
  its pane. `matchblox new --agent cursor-agent` and `[stoker] agent =
  "agent"` start it. It shows no context use or account yet, and no merge
  guard watches it.

## [0.11.0] - 2026-10-21

### Added

- **The app runs on the iPad.** It was an iPhone app, so an iPad showed it
  in a small phone window. It now fills the screen and turns to each side.
- **The app has an icon: the matchblox mark.** It was blank on the home
  screen. `make icon` makes it from `ios/AppIcon.svg`.

## [0.10.3] - 2026-10-21

### Fixed

- **The phone shows the console's glyphs, not `_`.** The app's ssh session
  sends no locale, so tmux took the phone for an ASCII terminal and drew
  each match, bar, `▰`, `●` and `◂ matchblox` as `_`. The console now
  starts tmux with `-u`, so its client is UTF-8 whatever the locale.

## [0.10.2] - 2026-10-21

### Fixed

- **Context use is a share of the session's real window.** A session of a
  1M model, such as Opus 5.5 without `[1m]` in the model setting, showed
  its context against 200k: 99% while it had room for 800k more, then 20%
  past 200k. The stoker could compact it at about 170k. The window now
  comes from the agent first: Claude Code's status line gives it for each
  session. Then from `[sessions.windows]`, then from the Claude models that
  matchblox knows. Without a window the session is "not measured" and the
  row shows `—`; matchblox no longer guesses 200k. `[sessions.windows]`
  no longer wins over a window that the agent reports.
  ([#118](https://github.com/blox-eng/matchblox/issues/118))
- **A new session shows in Sessions within a second.** It took up to 10
  seconds: the processes were read every fifth sample. tmux is now listed
  at every sample, and a new pane, or a pane that starts an agent, has its
  processes read at once. A session from `N` or `matchblox new` shows at
  once. ([#119](https://github.com/blox-eng/matchblox/issues/119))
- **A session working through its subagents no longer waits for you.** A
  turn that dispatches background subagents ends at once, and its Stop hook
  put the session in "waits for you" while the subagents worked, and while
  the turn their results start ran. Subagent-driven development showed as
  waiting most of the time. A turn that ended asking nothing now stays out
  of the queue while the session works, and comes back when the work ends,
  waiting since then, not since the turn that dispatched the subagents. A
  question or an approval still waits.
- **A peek shows the question, not the progress line under it.** `asks` in
  `matchblox peek` and in the stoker's wakes was the reply's last line,
  often the `Progress [...]` line that ends each reply.

## [0.10.1] - 2026-10-15

### Fixed

- **Releases carry their binaries again.** v0.8.0, v0.9.0 and v0.10.0 were
  published with none: the repository's releases are immutable, and a
  published release takes no assets. A release now stays a draft until its
  binaries, checksums and SBOMs are attached, and the install script
  kept installing v0.7.0 meanwhile. This release is the first to
  carry what v0.8.0 to v0.10.0 added.

## [0.10.0] - 2026-10-14

### Added

- **Start, rename and kill a session from matchblox.** `N` opens New
  session: where (a path, or the Git tab's repositories and worktrees), an
  optional branch for a new worktree beside the repository, a name, the
  agent (the installed Claude Code, Codex or OpenCode) and a first message.
  It starts in a tmux session of its own, and the tmux session, its window
  and Claude Code's own name are that one name. `r` renames a session the
  same way, all alike; a busy Claude Code session takes its name when it
  rests. `x` kills any session, not only a stale one: its exact commands
  on the RUN line, a typed `y`, and a second `y` for one that works or
  waits for you. Its worktree and transcript stay. All three are on the
  key line, a tap away on a phone, which drops the spare keys first. The
  same as commands: `matchblox new`, `matchblox rename`, `matchblox kill`.
- **The stoker's hands start, rename and kill sessions.** `matchblox new`
  works only in a run and only on your tmux server, and the guard watches
  the session it starts. `matchblox kill` ends only a session at rest you
  did not park, with the new `kills` go chip or your `y` on the card.

## [0.9.0] - 2026-10-14

### Added

- **The stoker takes orders, in your own words.** `n` and `f` start a
  stoker agent (Claude Code, or `[stoker] agent`) on a tmux server of
  matchblox's own, out of your `tmux ls`; `Enter` on the STOKER tab opens
  it in a popup, `Q` quits it. Then they open a launch sheet: say how to run tonight, turn on
  the gos you give, and `Enter` starts the run at once. The brief carries
  the machine as it is, so the agent needs no lookup to start, and it keeps
  its own plan on the card, rewriting it as it goes: nobody approves it. A
  night is sealed once it runs. By day, `o` sends a new order as one line,
  `New order: …`, and the run goes on with its done steps. matchblox calls
  no model. The stoker's own
  session stays out of Sessions, and the header says when it waits for you.
- **Your ways.** One markdown file, `ways.md`, next to the config, holds
  your standing rules and your `# Recipe: <name>` procedures. The launch
  sheet offers each recipe by name. The setup door **Write your ways**
  writes a starter. See [Your ways](https://docs.matchblox.com/ways/).
- **The stoker acts through your sessions, and matchblox wakes it** when a
  session asks something or its turn ends (with the first line of the
  question, or the last line it said), a pull request appears or moves, a
  usage window passes another 10%, and before the night ends, at most once
  a minute. Its hands are `matchblox peek`, `send`, `compact`, `hold` and
  `release`, under the guards of the console, and `max_steps` (60) bounds
  the messages of a run. The setup step "Add the queue hooks" lets them
  run in Claude Code without a prompt.
- **Triggers the service fires itself.** `matchblox stoker when` sets one
  for the run: at a pull request's stage (`--ship 4573 --stage merged`,
  `red` for CI failed) or at the end of a session's turn (`--rest api`),
  matchblox sends, compacts, releases or holds as the stoker said, once,
  under the same guards, logs it to the card and tells the stoker. The
  stoker sets a trigger where it would otherwise poll.
- **The STOKER tab** shows your words and the gos, the plan, what waits
  for your go, the triggers, the standing rules and every step with its
  outcome and the exact command it ran. `y` gives the go a step waits for,
  and `a` opens the session of a failed step.
- **A merge, a release or a deploy needs its go.** The gos are the chips
  on the launch sheet (`Tab` to them, `Space` turns one on), never read
  from your words. In a session the stoker messaged, a `PreToolUse` hook
  stops `gh pr merge`, `gh release` and `gh workflow run` without one, and
  matchblox puts the command on the card by itself
  (`⏸ waits for you: api wants to run gh pr merge 4556`), where `y` lets
  one command of that kind through, once. The session reads why it was stopped, and a
  here-document a command reads as text (`cat > notes.md <<'EOF'`) needs
  no go. Codex and OpenCode have no such hook, and the card says so.
- **Sessions say why they are idle** (`#4556 waits your merge`, `CI red`,
  `stuck: …`, `back 14:20`). `z` parks a session so nothing types into it,
  and `g` groups the list by need, state, repo or not at all.
- **`matchblox sessions`, `ships` and `usage`** print one line a row, or
  JSON with `--json`, for a script or an agent.
- **The matchblox iPhone app opens your console** (#88). Scan the code of
  `matchblox pair` once, and the app opens the console of the host. Face ID
  or the passcode unlocks the key each time the app opens. The key stays in
  the Secure Enclave, and each host gets its own key. The app trusts only
  the host key from the code, so a host with a new host key does not open
  until you pair again. With two or more hosts, the app lists them, and a
  swipe removes one. When the app can't reach a host, it asks for a new
  address and keeps the pairing. Build the app from `ios/` until it is on
  TestFlight.

## [0.8.0] - 2026-10-14

### Added

- **`matchblox devices` lists the phones and laptops that open this host,
  and removes one.** `matchblox devices rm <name|fingerprint>` removes a
  key and keeps a backup of `authorized_keys`. A laptop shows the comment
  of its key as its name, which is `matchblox` for a key from
  `matchblox connect`.
- **`matchblox pair` shows a one-time QR code for the coming iPhone app**
  (#88). The code holds a key that works once and that sshd refuses after
  5 minutes. Stop the command, or close the terminal, and the key is gone.
  When a phone pairs, the host prints its name and fingerprint, so a phone
  that is not yours is seen at once. A key that already opens a login on
  the host cannot pair, so a pairing never changes your own ssh login.
- **A phone key opens the console.** The new key kind (`gate phone`) starts
  the stream and the console. A laptop key from `matchblox connect` keeps
  the stream alone.

### Changed

- **The home session uses `window-size latest`.** Its size now follows the
  device you used last, so a phone and a laptop on one session do not
  keep the size of the smaller one.

## [0.7.0] - 2026-10-13

### Changed

- **matchblox.com shows the console on an iPhone Duo.** Folded it plays the
  phone's one column; it unfolds sideways into the desk layout partway
  through, and a tap folds it again. It replaces the Phone, Wide and Desk
  switch, and the 107×60 recording that only the switch used.

## [0.6.0] - 2026-10-12

### Added

- **The console fits the screen it is on.** A closed phone shows one line
  a session, grouped by what each needs from you (waits for you, working,
  quiet), and the selected one opens in place with what it said and its
  keys. A screen held upright is read by its shape, so its keyboard does
  not change the layout: under 90 columns it is this one column, from 90
  (a phone with a small font) the detail is a drawer beside the list. On a
  screen held sideways, from 60 columns, the selected session's detail
  sits beside the list. Every column of a list lines up, the name taking
  what is left, and the selected row is washed across the whole pane with
  its name in the accent, the others muted.
- **Answer or message from a peek.** `a`, or a tap on a selected session,
  opens the conversation: the detail pane itself where there is one, the
  list staying beside it, else a panel at the bottom of a phone, with
  what the agent said last and your answer; a session
  that works gets your line as a message, which Claude Code queues. `→`
  and `←` (a swipe on a phone), or a tap on `next →` and `← prev`, move
  the peek to the next or previous session. When Claude
  Code asks with its question tool, its options are there, numbered: a digit
  or a tap picks one, several questions come one at a time, and a question
  of several choices ticks with `Space`. `Enter` sends, and the peek moves
  to the next session that waits.
- **Ships.** Every pull request a session drives, on one track from open to
  live: CI, a conflict, a review, the merge and the deploy, said in words.
  `x` merges a ship that waits for you, after a typed `y`, pinned to the
  commit that was read green. Name the
  workflows that deploy a repository under the new `[ships.deploy]` config
  key; by default every run on the merge commit counts.
  A running stage says how long it has run (`merged · deploying · 2h`,
  `CI · 6 of 9 jobs · 12m`) or waited (`merged · deploy queued · 1h`). A
  failed run on the merge commit counts once a newer run of its workflow
  on the default branch passed.
- **Usage, the machine and the stoker in the rows the list leaves free.**
  Each account's windows as `/usage` says them, the machine (cpu, memory,
  the disk your home is on, the agents that run) and the stoker, whose
  panel takes the dock while a run is in charge; `c` opens its whole card.
  With rows to spare the dock grows: forecasts, the top processes, the
  recent steps.
- **Recommendations you can put away.** They sit under the sessions now.
  `d` dismisses one until its evidence changes, and `h` folds them all to
  one line; the console remembers both.

### Changed

- The tabs are Sessions, Ships, Machine, Git, History and Panes, each
  named, and the digits `1-6` follow that order. The Queue is the top of
  Sessions, the processes are on Machine, and `p` opens Ships.
- Usage speaks in `/usage` percentages and keeps its forecast; the matches
  and sparks of the header are gone.
- An answer goes on `Enter`: the peek shows what goes where, so there is no
  typed `y` for it any more.
- The keys are at the bottom of the screen, each a tap target, where a
  phone app keeps them above its keyboard.
- **The queue hooks include the question tool.** A `PreToolUse` hook for
  `AskUserQuestion` tells the console what Claude Code asks before its menu
  draws, so the answer peek shows the options in auto mode too, where the
  question reaches the transcript only once it is answered. The step "Add
  the queue hooks" asks to be opened again, with the one entry it adds.

## [0.5.1] - 2026-10-12

### Fixed

- **A session working through its subagents reads `agents`, not idle.**
  Its turn ended, but their results start its next turn: the queue no
  longer lists it as waiting for you, and the stoker still compacts it at
  that turn's end when its pace calls for it. A turn that ended with only
  background shells running stays idle.

## [0.5.0] - 2026-10-12

### Added

- **The stoker compacts each session at the moment that suits it.** It
  follows each session's pace (tokens per point of its progress bar): one
  that finishes under the line is left alone, one whose next step would
  cross it is compacted at the end of this turn. The card says what it
  decided for every session, and why.
- **A session that ended its turn is idle, even while its background
  works.** Its detail shows the subagents and shells it left running, and a
  shell that has run for an hour or more can be ended with `x`.
- **A net under every session.** A door turns Claude Code's own
  auto-compact on at the stoker's line, the only thing that compacts inside
  a turn.

### Fixed

- The site's news line names the latest release: each release writes it
  from the first headline of its changelog section, and links to the
  release.

## [0.4.0] - 2026-10-11

### Added

- **See which sessions your plan's limit stopped, and until when.** A
  session whose turn the limit refused, or whose account spent its window,
  says `out` with the time it can work again, in Sessions and in
  `matchblox status`.
- **The stoker's card tells the truth about the limit.** A run the limit
  stopped says so on its first line (`limit out 11:51 → 14:50`), and a
  session that is out is not counted as ready.
- **A 1M window can fill.** `compact_tokens` (350k by default) fills a
  session before `compact_at`'s percentage does, so the stoker and the
  `! compact` mark act on large windows too. To keep the percentage alone,
  set `compact_tokens = 0`.
- **Every stoker card is kept** in `stoker-runs.jsonl`: a new run never
  erases the one before it.

## [0.3.0] - 2026-10-11

### Added

- **See all of matchblox before you install it.** The replay on
  matchblox.com and in the README walks one evening into the morning: an
  answer typed in one line, a compact and a worktree removal you confirm,
  a busy loop killed, then a night the stoker keeps burning and its score
  at 07:00.

### Fixed

- **A session without hooks shows what it asked** on its queue row, so `a`
  answers a question you can read.
- **A removed worktree leaves the Git tab at once**, not at the next scan.
- One merged worktree and one process are named in the singular.

## [0.2.0] - 2026-10-11

### Added

- **You can see the night.** While the stoker or a night runs, the whole
  console goes dark blue and only the matches keep their fire.
- **Take over with one key.** The first time you act on a session during a
  run, the console asks `Take over?`. `y` rests the stoker while you work,
  and it goes on by itself once you leave. `n` keeps it on.
- **Wake up to the night's score.** Every night and every stoker run ends
  with a card in the queue, even when there was nothing to do: what it
  watched and compacted, the tokens it gave back, and `ready 6/7`, how
  many sessions can go on, with what each of the others needs.
  `matchblox status` shows it too.

## [0.1.1] - 2026-10-11

### Fixed

- **docs.matchblox.com shows the docs of the latest release**, with the
  release install. It showed the text from before the first release.

## [0.1.0] - 2026-10-10

The first release: one console for every coding agent you run in tmux, on
the host, over SSH and from a phone.

### Added

- **The queue**: every agent that asks for permission, waits for input or
  finished its turn, oldest first, with its last line. `Enter` goes to its
  pane, and `a` answers in one line after a typed `y`. Claude Code reaches
  the queue through its hooks; Codex, OpenCode, Gemini CLI, aider,
  cursor-agent and any command named in `agents` reach it from their pane.
- **Each session is a match**: `✦` burning while it works, `╿` at rest
  while it waits, `│` spent at the compact limit.
- **Sessions**: how full each context is (Claude Code, OpenCode, and Codex
  on Linux), the queue's word (`asks`, `waits`, `done`, `paused`), the
  account each one runs under, and its open pull request as `#N`.
- **The machine**: load, memory and health, detached busy loops, git
  checkouts and merged worktrees, recommendations with one guarded action
  each, and 24 h of history.
- **The stoker**: press `n` before you sleep, or `f` for a lunch. Each
  Claude Code session that fills its context compacts itself and leaves one
  RESUME line. In the morning, STOKED shows each one, its context before and
  after. A session that waits for you, or holds a line you started to type,
  is left as it is.
- **Your limits**: one line for each account under the metrics, with the
  matches left in this 5-hour window, the sparks left this week, and if the
  week lasts (`out Fri ~20:00`). When it will not, the queue names the
  session that burns the most, one key from a compact. Claude Code's come
  from your status line, Codex reports its own.
- **Any terminal, even a phone**: a tap selects, a second tap acts. The way
  back, `prefix m` or a tap on `◂ matchblox`, returns to the console from
  any pane; `m` in its preview turns the tmux mouse on for the tap.
- **Remote hosts**: `matchblox connect <host>` connects a host once, with a
  key that can start only the console's stream, and `matchblox <host>`
  opens its console.
- **Setup in the queue**: tmux, the queue hooks, your limits, the way back
  and a guide session, each shown as the exact change before a typed `y`.
- **Install in one line**: `curl -fsSL https://matchblox.sh | sh` installs
  the release binary for Linux or macOS, amd64 or arm64, its checksum and
  build provenance checked, and starts it. `go install` builds the same
  version, and `matchblox version` names it.
- **Docs** at [docs.matchblox.com](https://docs.matchblox.com).

[Unreleased]: https://github.com/blox-eng/matchblox/compare/v0.97.0...HEAD
[0.97.0]: https://github.com/blox-eng/matchblox/compare/v0.96.0...v0.97.0
[0.96.0]: https://github.com/blox-eng/matchblox/compare/v0.95.1...v0.96.0
[0.95.1]: https://github.com/blox-eng/matchblox/compare/v0.95.0...v0.95.1
[0.95.0]: https://github.com/blox-eng/matchblox/compare/v0.94.0...v0.95.0
[0.94.0]: https://github.com/blox-eng/matchblox/compare/v0.93.0...v0.94.0
[0.93.0]: https://github.com/blox-eng/matchblox/compare/v0.92.1...v0.93.0
[0.92.1]: https://github.com/blox-eng/matchblox/compare/v0.92.0...v0.92.1
[0.92.0]: https://github.com/blox-eng/matchblox/compare/v0.91.0...v0.92.0
[0.91.0]: https://github.com/blox-eng/matchblox/compare/v0.90.1...v0.91.0
[0.90.1]: https://github.com/blox-eng/matchblox/compare/v0.90.0...v0.90.1
[0.90.0]: https://github.com/blox-eng/matchblox/compare/v0.89.1...v0.90.0
[0.89.1]: https://github.com/blox-eng/matchblox/compare/v0.89.0...v0.89.1
[0.89.0]: https://github.com/blox-eng/matchblox/compare/v0.88.0...v0.89.0
[0.88.0]: https://github.com/blox-eng/matchblox/compare/v0.87.1...v0.88.0
[0.87.1]: https://github.com/blox-eng/matchblox/compare/v0.87.0...v0.87.1
[0.87.0]: https://github.com/blox-eng/matchblox/compare/v0.86.0...v0.87.0
[0.86.0]: https://github.com/blox-eng/matchblox/compare/v0.85.0...v0.86.0
[0.85.0]: https://github.com/blox-eng/matchblox/compare/v0.84.0...v0.85.0
[0.84.0]: https://github.com/blox-eng/matchblox/compare/v0.83.1...v0.84.0
[0.83.1]: https://github.com/blox-eng/matchblox/compare/v0.83.0...v0.83.1
[0.83.0]: https://github.com/blox-eng/matchblox/compare/v0.82.0...v0.83.0
[0.82.0]: https://github.com/blox-eng/matchblox/compare/v0.81.0...v0.82.0
[0.81.0]: https://github.com/blox-eng/matchblox/compare/v0.80.4...v0.81.0
[0.80.4]: https://github.com/blox-eng/matchblox/compare/v0.80.3...v0.80.4
[0.80.3]: https://github.com/blox-eng/matchblox/compare/v0.80.2...v0.80.3
[0.80.2]: https://github.com/blox-eng/matchblox/compare/v0.80.1...v0.80.2
[0.80.1]: https://github.com/blox-eng/matchblox/compare/v0.80.0...v0.80.1
[0.80.0]: https://github.com/blox-eng/matchblox/compare/v0.79.4...v0.80.0
[0.79.4]: https://github.com/blox-eng/matchblox/compare/v0.79.3...v0.79.4
[0.79.3]: https://github.com/blox-eng/matchblox/compare/v0.79.2...v0.79.3
[0.79.2]: https://github.com/blox-eng/matchblox/compare/v0.79.1...v0.79.2
[0.79.1]: https://github.com/blox-eng/matchblox/compare/v0.79.0...v0.79.1
[0.79.0]: https://github.com/blox-eng/matchblox/compare/v0.78.0...v0.79.0
[0.78.0]: https://github.com/blox-eng/matchblox/compare/v0.77.0...v0.78.0
[0.77.0]: https://github.com/blox-eng/matchblox/compare/v0.76.0...v0.77.0
[0.76.0]: https://github.com/blox-eng/matchblox/compare/v0.75.1...v0.76.0
[0.75.1]: https://github.com/blox-eng/matchblox/compare/v0.75.0...v0.75.1
[0.75.0]: https://github.com/blox-eng/matchblox/compare/v0.74.4...v0.75.0
[0.74.4]: https://github.com/blox-eng/matchblox/compare/v0.74.3...v0.74.4
[0.74.3]: https://github.com/blox-eng/matchblox/compare/v0.74.2...v0.74.3
[0.74.2]: https://github.com/blox-eng/matchblox/compare/v0.74.1...v0.74.2
[0.74.1]: https://github.com/blox-eng/matchblox/compare/v0.74.0...v0.74.1
[0.74.0]: https://github.com/blox-eng/matchblox/compare/v0.73.0...v0.74.0
[0.73.0]: https://github.com/blox-eng/matchblox/compare/v0.72.1...v0.73.0
[0.72.1]: https://github.com/blox-eng/matchblox/compare/v0.72.0...v0.72.1
[0.72.0]: https://github.com/blox-eng/matchblox/compare/v0.71.2...v0.72.0
[0.71.2]: https://github.com/blox-eng/matchblox/compare/v0.71.1...v0.71.2
[0.71.1]: https://github.com/blox-eng/matchblox/compare/v0.71.0...v0.71.1
[0.71.0]: https://github.com/blox-eng/matchblox/compare/v0.70.2...v0.71.0
[0.70.2]: https://github.com/blox-eng/matchblox/compare/v0.70.1...v0.70.2
[0.70.1]: https://github.com/blox-eng/matchblox/compare/v0.70.0...v0.70.1
[0.70.0]: https://github.com/blox-eng/matchblox/compare/v0.69.0...v0.70.0
[0.69.0]: https://github.com/blox-eng/matchblox/compare/v0.68.1...v0.69.0
[0.68.1]: https://github.com/blox-eng/matchblox/compare/v0.68.0...v0.68.1
[0.68.0]: https://github.com/blox-eng/matchblox/compare/v0.67.0...v0.68.0
[0.67.0]: https://github.com/blox-eng/matchblox/compare/v0.66.0...v0.67.0
[0.66.0]: https://github.com/blox-eng/matchblox/compare/v0.65.0...v0.66.0
[0.65.0]: https://github.com/blox-eng/matchblox/compare/v0.64.0...v0.65.0
[0.64.0]: https://github.com/blox-eng/matchblox/compare/v0.63.1...v0.64.0
[0.63.1]: https://github.com/blox-eng/matchblox/compare/v0.63.0...v0.63.1
[0.63.0]: https://github.com/blox-eng/matchblox/compare/v0.62.0...v0.63.0
[0.62.0]: https://github.com/blox-eng/matchblox/compare/v0.61.0...v0.62.0
[0.61.0]: https://github.com/blox-eng/matchblox/compare/v0.60.0...v0.61.0
[0.60.0]: https://github.com/blox-eng/matchblox/compare/v0.59.0...v0.60.0
[0.59.0]: https://github.com/blox-eng/matchblox/compare/v0.58.1...v0.59.0
[0.58.1]: https://github.com/blox-eng/matchblox/compare/v0.58.0...v0.58.1
[0.58.0]: https://github.com/blox-eng/matchblox/compare/v0.57.1...v0.58.0
[0.57.1]: https://github.com/blox-eng/matchblox/compare/v0.57.0...v0.57.1
[0.57.0]: https://github.com/blox-eng/matchblox/compare/v0.56.1...v0.57.0
[0.56.1]: https://github.com/blox-eng/matchblox/compare/v0.56.0...v0.56.1
[0.56.0]: https://github.com/blox-eng/matchblox/compare/v0.55.1...v0.56.0
[0.55.1]: https://github.com/blox-eng/matchblox/compare/v0.55.0...v0.55.1
[0.55.0]: https://github.com/blox-eng/matchblox/compare/v0.54.0...v0.55.0
[0.54.0]: https://github.com/blox-eng/matchblox/compare/v0.53.2...v0.54.0
[0.53.2]: https://github.com/blox-eng/matchblox/compare/v0.53.1...v0.53.2
[0.53.1]: https://github.com/blox-eng/matchblox/compare/v0.53.0...v0.53.1
[0.53.0]: https://github.com/blox-eng/matchblox/compare/v0.52.0...v0.53.0
[0.52.0]: https://github.com/blox-eng/matchblox/compare/v0.51.1...v0.52.0
[0.51.1]: https://github.com/blox-eng/matchblox/compare/v0.51.0...v0.51.1
[0.51.0]: https://github.com/blox-eng/matchblox/compare/v0.50.0...v0.51.0
[0.50.0]: https://github.com/blox-eng/matchblox/compare/v0.49.0...v0.50.0
[0.49.0]: https://github.com/blox-eng/matchblox/compare/v0.48.0...v0.49.0
[0.48.0]: https://github.com/blox-eng/matchblox/compare/v0.47.1...v0.48.0
[0.47.1]: https://github.com/blox-eng/matchblox/compare/v0.47.0...v0.47.1
[0.47.0]: https://github.com/blox-eng/matchblox/compare/v0.46.3...v0.47.0
[0.46.3]: https://github.com/blox-eng/matchblox/compare/v0.46.2...v0.46.3
[0.46.2]: https://github.com/blox-eng/matchblox/compare/v0.46.1...v0.46.2
[0.46.1]: https://github.com/blox-eng/matchblox/compare/v0.46.0...v0.46.1
[0.46.0]: https://github.com/blox-eng/matchblox/compare/v0.45.1...v0.46.0
[0.45.1]: https://github.com/blox-eng/matchblox/compare/v0.45.0...v0.45.1
[0.45.0]: https://github.com/blox-eng/matchblox/compare/v0.44.1...v0.45.0
[0.44.1]: https://github.com/blox-eng/matchblox/compare/v0.44.0...v0.44.1
[0.44.0]: https://github.com/blox-eng/matchblox/compare/v0.43.1...v0.44.0
[0.43.1]: https://github.com/blox-eng/matchblox/compare/v0.43.0...v0.43.1
[0.43.0]: https://github.com/blox-eng/matchblox/compare/v0.42.0...v0.43.0
[0.42.0]: https://github.com/blox-eng/matchblox/compare/v0.41.0...v0.42.0
[0.41.0]: https://github.com/blox-eng/matchblox/compare/v0.40.3...v0.41.0
[0.40.3]: https://github.com/blox-eng/matchblox/compare/v0.40.2...v0.40.3
[0.40.2]: https://github.com/blox-eng/matchblox/compare/v0.40.1...v0.40.2
[0.40.1]: https://github.com/blox-eng/matchblox/compare/v0.40.0...v0.40.1
[0.40.0]: https://github.com/blox-eng/matchblox/compare/v0.39.1...v0.40.0
[0.39.1]: https://github.com/blox-eng/matchblox/compare/v0.39.0...v0.39.1
[0.39.0]: https://github.com/blox-eng/matchblox/compare/v0.38.2...v0.39.0
[0.38.2]: https://github.com/blox-eng/matchblox/compare/v0.38.1...v0.38.2
[0.38.1]: https://github.com/blox-eng/matchblox/compare/v0.38.0...v0.38.1
[0.38.0]: https://github.com/blox-eng/matchblox/compare/v0.37.0...v0.38.0
[0.37.0]: https://github.com/blox-eng/matchblox/compare/v0.36.0...v0.37.0
[0.36.0]: https://github.com/blox-eng/matchblox/compare/v0.35.0...v0.36.0
[0.35.0]: https://github.com/blox-eng/matchblox/compare/v0.34.0...v0.35.0
[0.34.0]: https://github.com/blox-eng/matchblox/compare/v0.33.1...v0.34.0
[0.33.1]: https://github.com/blox-eng/matchblox/compare/v0.33.0...v0.33.1
[0.33.0]: https://github.com/blox-eng/matchblox/compare/v0.32.1...v0.33.0
[0.32.1]: https://github.com/blox-eng/matchblox/compare/v0.32.0...v0.32.1
[0.32.0]: https://github.com/blox-eng/matchblox/compare/v0.31.0...v0.32.0
[0.31.0]: https://github.com/blox-eng/matchblox/compare/v0.30.1...v0.31.0
[0.30.1]: https://github.com/blox-eng/matchblox/compare/v0.30.0...v0.30.1
[0.30.0]: https://github.com/blox-eng/matchblox/compare/v0.29.0...v0.30.0
[0.29.0]: https://github.com/blox-eng/matchblox/compare/v0.28.0...v0.29.0
[0.28.0]: https://github.com/blox-eng/matchblox/compare/v0.27.0...v0.28.0
[0.27.0]: https://github.com/blox-eng/matchblox/compare/v0.26.2...v0.27.0
[0.26.2]: https://github.com/blox-eng/matchblox/compare/v0.26.1...v0.26.2
[0.26.1]: https://github.com/blox-eng/matchblox/compare/v0.26.0...v0.26.1
[0.26.0]: https://github.com/blox-eng/matchblox/compare/v0.25.1...v0.26.0
[0.25.1]: https://github.com/blox-eng/matchblox/compare/v0.25.0...v0.25.1
[0.25.0]: https://github.com/blox-eng/matchblox/compare/v0.24.0...v0.25.0
[0.24.0]: https://github.com/blox-eng/matchblox/compare/v0.23.2...v0.24.0
[0.23.2]: https://github.com/blox-eng/matchblox/compare/v0.23.1...v0.23.2
[0.23.1]: https://github.com/blox-eng/matchblox/compare/v0.23.0...v0.23.1
[0.23.0]: https://github.com/blox-eng/matchblox/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/blox-eng/matchblox/compare/v0.21.0...v0.22.0
[0.21.0]: https://github.com/blox-eng/matchblox/compare/v0.20.0...v0.21.0
[0.20.0]: https://github.com/blox-eng/matchblox/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/blox-eng/matchblox/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/blox-eng/matchblox/compare/v0.17.4...v0.18.0
[0.17.4]: https://github.com/blox-eng/matchblox/compare/v0.17.3...v0.17.4
[0.17.3]: https://github.com/blox-eng/matchblox/compare/v0.17.2...v0.17.3
[0.17.2]: https://github.com/blox-eng/matchblox/compare/v0.17.1...v0.17.2
[0.17.1]: https://github.com/blox-eng/matchblox/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/blox-eng/matchblox/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/blox-eng/matchblox/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/blox-eng/matchblox/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/blox-eng/matchblox/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/blox-eng/matchblox/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/blox-eng/matchblox/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/blox-eng/matchblox/compare/v0.10.3...v0.11.0
[0.10.3]: https://github.com/blox-eng/matchblox/compare/v0.10.2...v0.10.3
[0.10.2]: https://github.com/blox-eng/matchblox/compare/v0.10.1...v0.10.2
[0.10.1]: https://github.com/blox-eng/matchblox/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/blox-eng/matchblox/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/blox-eng/matchblox/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/blox-eng/matchblox/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/blox-eng/matchblox/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/blox-eng/matchblox/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/blox-eng/matchblox/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/blox-eng/matchblox/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/blox-eng/matchblox/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/blox-eng/matchblox/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/blox-eng/matchblox/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/blox-eng/matchblox/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/blox-eng/matchblox/releases/tag/v0.1.0
