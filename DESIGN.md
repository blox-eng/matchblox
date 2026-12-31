# matchblox design

Status: binding (2026-10-07). Language: ASD-STE100. Code names stay as they
are.

This file is the one source for how matchblox looks, moves and speaks: in the
console, on matchblox.com and in the README. Where a design document
(`design/0001` §10, `design/0003` §4) gives other values, this file applies.
A change to a token, a glyph or a motion changes this file in the same pull
request.

## 1. Idea

matchblox keeps the fire burning. Each coding agent is a **match**. A match
burns while its agent works, rests while it waits for the person, and is
spent when its context is full. The builder's work is to keep the matches
burning: answer what waits, compact what is spent.

Four rules follow from the idea. Every screen is judged against them.

1. **The work of the system is silent. The act of the person has weight.**
   Only fire and a session that needs the person move. A confirmed action
   has a clear end.
2. **One meaning for each sign.** A glyph, a colour or a motion means one
   thing everywhere: in the console, on the site, in the README.
3. **No dead ends.** Each state that needs the person shows the one action
   that resolves it, in the same place. An error tells the fix.
4. **Calm by default.** A normal row is quiet. Colour is an event: only an
   exception gets a colour wash, and the accent appears once in each view.

## 2. Colour

Dark first. The light set applies when the terminal background is light (the
console asks the terminal) or the visitor picks light (the site).

### 2.1 Console tokens

The code is `internal/app/theme.go`. `app.Tokens(dark)` names each colour;
the replay maps every colour of a frame to its token, so a colour that is
not a token fails the replay test.

| Token | Dark | Light | Use |
|---|---|---|---|
| `bg` | `#0F0D0A` | `#F5F1E7` | ground |
| `fg` | `#EBE6DC` | `#1C1813` | text |
| `muted` | `#A69D8D` | `#5F5A4C` | secondary text |
| `faint` | `#776F60` | `#8A8170` | labels, units, a spent match |
| `hair` | `#2E2921` | `#DDD5C3` | hairlines |
| `accent` | `#C3A56A` | `#9A7B3F` | the active tab, the selection, the one primary action, a session that asks |
| `wash` | `#221D14` | `#ECE3CF` | the background of the selected row |
| `warn` | `#B98F44` | `#8A6420` | a warning |
| `neg` | `#B0563F` | `#9E4A34` | a failure, a destructive action, context at the compact limit |

The night (#45, owner 2026-10-11): while the stoker is in charge the whole
console wears the night. Every cell is painted on `night-bg` (a terminal has
no transparency: this is the ambient light), the text takes the night inks,
and only the fires keep their warmth: `accent`, `warn`, `neg`, the flames
and the match heads stay as they are. It is one palette in both themes, and
when the stoker rests the day comes back.

| Token | Night | Use |
|---|---|---|
| `night-bg` | `#0C1019` | the ground under every cell |
| `night-fg` `night-muted` `night-faint` | `#D9DCE3` `#8E96A8` `#636B7D` | text, as `fg` `muted` `faint` |
| `night-hair` | `#1F2636` | hairlines |
| `night-wash` | `#18202F` | the background of the selected row |
| `night` | `#7C8BB0` | the stoker word in the header and the rule under the tabs |

The match and the mark (§3, §4):

| Token | Dark | Light | Use |
|---|---|---|---|
| `flame` | `#E8822E` | `#E8822E` | the flame |
| `flame-amber` | `#F5A54A` | `#DF8E2C` | the flame, between its orange and its core |
| `flame-core` | `#FFD27A` | `#D69A2A` | the core of the flame, the flash of a strike |
| `match-head` | `#C2452D` | `#B23A24` | the head of a match at rest |
| `match-breath-1..3` | `#9E3A26` `#7A2F1F` `#572318` | `#BF5F4B` `#CD8372` `#DAA899` | the head as it breathes, toward the ground |
| `match-ember` | `#9C5A46` | `#9E5E4A` | a flame that dies, a head that burns away |
| `mark-top` `mark-left` `mark-right` | `#3A3328` `#1C1914` `#2A251D` | `#EFE9DC` `#CFC6AF` `#DED6C3` | the faces of the box |
| `mark-tray` `mark-striker` `mark-stick` | `#15120E` `#5A4128` `#C9A877` | `#C4BAA2` `#8C6A43` `#B8925B` | the drawer, the striker, the wood |

### 2.2 Site tokens

The site (`www/styles.css`) has its own text tokens for a page (`--bg`,
`--fg`, `--muted`, `--faint`, `--hair*`, `--primary`) and the console tokens
as `--t-<token>` for the replay. A replay span gets the class `fg-<token>` or
`bg-<token>`. To add a token: add it to `Tokens()`, to both `--t-` sets
(dark and light) and the class list in `styles.css`, and to the tables here.

### 2.3 Diff

The review draws a change lit: new code burns, old code is ash, and the
code itself is in cool tones. The code is `litColours` in
`internal/app/theme.go`, the one place a diff colour is written. A changed
word in new code is bold; in old code it is struck. Each text token reaches
4.5:1 on the row it is drawn on (`TestLitContrast`). The light values are
proposed: the owner picks them.

| Token | Dark | Light (proposed) | Use |
|---|---|---|---|
| `ember-row` | `#22180D` | `#FBEBD3` | the row of an added line |
| `ember-gutter` `ember-num` | `#2B1E0F` `#B98F44` | `#F5DFBE` `#7A5418` | its line numbers |
| `ember-sign` | `#F5A54A` | `#A0500C` | its `+`, added counts and stat cells |
| `ember-wash` `ember-word` | `#5A3510` `#FFD27A` | `#F3CB8E` `#5C2E00` | a changed word in it, bold |
| `ash-row` | `#17171A` | `#EDEBE6` | the row of a removed line |
| `ash-gutter` `ash-num` | `#1D1D21` `#8A8C96` | `#E4E2DC` `#5F5E66` | its line numbers |
| `ash-sign` | `#8E96A8` | `#5C6270` | its `−`, removed counts and stat cells |
| `ash-text` | `#8C8A88` | `#6A6661` | its code |
| `ash-wash` `ash-word` | `#2C2D33` `#9A9CA6` | `#DAD8D2` `#57565E` | a changed word in it, struck |
| `hunk-row` `hunk` | `#161A22` `#8E96A8` | `#E7EAF0` `#4F5870` | a hunk's head: `⋯ 23 unchanged lines · func …` |
| `syntax-keyword` | `#A9B6CC` | `#3E5478` | keywords and types |
| `syntax-string` | `#B9C79E` | `#4D6233` | strings |
| `syntax-function` | `#F2EADB` | `#2B2418` | function names |
| `syntax-comment` | `#9A907F` | `#6E6455` | comments |

## 3. The mark

The mark is the dots: four match heads in a 2 × 2 square, like the island's
dots. The mark itself is four red heads; fifteen more colour sets are the
app's other icons.

- **Geometry:** `viewBox="0 0 40 40"`; each head is a circle, `r="6"`, at
  (13,13) top-left, (27,13) top-right, (13,27) bottom-left and (27,27)
  bottom-right. Its fill is a radial gradient, `cx="50%" cy="42%" r="58%"`,
  with stops at 0, .55 and 1. A lit head blooms: a `feGaussianBlur` of
  `stdDeviation="1.8"` merged under it. An unlit head (black, white, ice)
  does not. A black head has a 1-unit ring, `#4a443b` on a dark ground and
  `#cbbfa9` on a light one; white and ice heads have the light ring on a
  light ground only.
- **Colours** (stops 0, .55, 1):

  | Head | 0 | .55 | 1 | Lit |
  |---|---|---|---|---|
  | red | `#ff8a5c` | `#e2603d` | `#b8432a` | yes |
  | amber | `#fff3c4` | `#ffd58a` | `#e0a24a` | yes |
  | black | `#3a332b` | `#1c1914` | `#0c0a08` | no |
  | blue | `#a9c2ff` | `#7c8bb0` | `#4d5a7c` | yes |
  | green | `#9fe3a6` | `#4caf6a` | `#2d7a45` | yes |
  | white | `#ffffff` | `#efe9dd` | `#c9c0ae` | no |
  | pink | `#ffc2d6` | `#f08aab` | `#c25a7d` | yes |
  | orange | `#ffc27a` | `#f28a2e` | `#b85c15` | yes |
  | gold | `#fff0b8` | `#e8c25a` | `#a8832a` | yes |
  | teal | `#a8efe6` | `#3fb5a8` | `#21786f` | yes |
  | violet | `#d6c4ff` | `#9a7be6` | `#6447b0` | yes |
  | ice | `#f2fbff` | `#bfe3f2` | `#86b6cc` | no |

- **Sets** (top-left, top-right, bottom-left, bottom-right): `four-red`
  Four red (red ×4), the mark; `one-dark` Three red, one dark (red, red,
  red, black); `one-lit` (red, amber, red, red); `two-and-two` (red, amber, amber, red);
  `ember` (black, black, black, red); `winter` (red, ice, ice, red);
  `holidays` (red, green, green, red); `night-blue` (blue, red, red, blue);
  `spring` (pink, green, green, pink); `summer` (orange, gold, gold,
  orange); `autumn` (orange, red, red, gold); `halloween` (orange, black,
  black, orange); `sea` (red, red, red, teal); `violet` (red, violet, red,
  red); `monochrome` (white ×4); `inverse` (black, red, black, black).
- **Files:** `internal/mark` is their one source. `go generate
  ./internal/mark` (or `make -C ios icon`) writes them, and its test fails
  when one is stale. Each set has a folder, `www/assets/mark/<set>/`:
  `mark.svg` follows the system's light or dark mode, `mark-dark.svg` and
  `mark-light.svg` are fixed, `mark-<dark|light>-<px>.png` come at 16, 32,
  48, 64, 128, 180, 192, 256, 512 and 1024, `icon-<px>.png` stand on the
  dark ground at 180, 192, 512 and 1024, and `favicon.ico` holds 16, 32 and
  48. The mark is also at `www/assets/matchblox-mark*.svg` and
  `www/favicon.ico`; the docs link to it. In the app's asset catalog,
  `AppIcon` is the mark, `AppIcon-<set>` are the alternates, and
  `icon-<set>` are the picker's previews; MatchbloxKit's
  `AppIconChoice.all` lists the sets.
- **Site:** the header draws the mark inline, and the page's theme strokes
  its rings. The strike canvas in the hero (`app.js`) keeps the matchbox:
  blocks fall into the box, the drawer opens, the match strikes and burns.
  In light mode it is daylight: the match lights only while the pointer is
  on it.
- **Pocket:** the app's icon is the mark. Settings › App icon shows every
  set; a tap makes it the icon.
- **Console start screen:** the hero's matchbox, drawn with half-blocks (two pixels
  in each cell), 40 × 24 pixels. Fall to 300 ms, open to 380 ms, strike to
  480 ms, stand to 560 ms. In a dark terminal the match burns; in a light
  terminal it stays unlit. Any key stops it. `--no-motion` or `NO_MOTION=1`
  shows the last frame only. The start screen stays while the console waits
  for the service.
- **Console header:** `▰ matchblox · <host>`. The `▰` is the accent.
- **The front-on box** (design/0009): the pair page and the app's pair
  screens draw the site's theme-switch box seen front-on: the sleeve, the
  striker along its top, the drawer that slides out to the right, and the
  match. It has the site's parts, poses and timings (§5). It is taller than
  the site's box, because it holds a square label. The label is paper, with
  the code on it: in a dark terminal light modules are `fg` and dark modules
  are `bg`; in a light terminal light modules are `bg` and dark modules are
  `fg`. After a claim the label turns to plain paper with the device's name
  in ink. The faces use `mark-*` and the striker uses `mark-striker`. In a
  dark terminal the match burns after the strike; in a light one it stays
  unlit. In the app the match head stays `match-head` after the strike, as
  on the site. This match is the logo, not an agent (§4 rule 2).

## 4. The match

The match is the element of matchblox. One cell, and the character is the
state. The code is `internal/app/match.go`.

| State | Glyph | Colour | Motion | Means |
|---|---|---|---|---|
| works | `✦` | `flame`, `flame-amber`, `flame-core` | flickers: a new colour each 200 ms; `✧` for one step in six | the agent works |
| asks | `╿` | `match-head` → `match-breath-1..3` | breathes: one slow breath each 2.4 s | the agent waits for an answer or a permission |
| done | `✓` | `match-ember` | still | the last turn ended after the owner last gave the keys |
| idle | `╵` | `faint` | still | the agent rests; the owner has given it the keys since the last turn |
| held | `╽` | `muted` | still | parked by the owner, or held by the stoker |
| spent | `│` | `faint` | still | the context is at or above the compact limit (`sessions.compact_tokens`, default 350k, or `sessions.compact_at`, default 85 %, whichever comes first) |

Order: a state comes first (owner, 2026-12-22, #737): a session that works or
asks with a full context shows its state, and its open row says `its context
is full`. Only one at rest is spent.
A session the plan's limit stops (`out`) keeps the at-rest glyph, or spent
when full; its word is `out` and the idle column holds its reset.

A change of state plays once:

| Change | Time | Frames |
|---|---|---|
| **The strike**: at rest → burning | 800 ms | `╿` `flame-core` (the head flashes, 200 ms) → `·` `flame-core` (a spark, 300 ms) → `✧` `flame-amber` (it grows, 300 ms) → burning |
| **Goes out**: burning → at rest | 400 ms | `✧` `flame-amber` → `✧` `match-ember` → at rest |
| **Burns away**: → spent | 600 ms | `╿` `match-ember` → `│` |

Rules:

1. The glyph never stands alone: the state word stays next to it
   (`✦ busy`, `╿ asks`, `✓ done`, `╵ idle`, `╽ held`, `│ burnt`).
2. A match means one agent session. Do not use it for anything else.
3. The console wakes only while something moves: a burning match, a match
   that asks, or a change that still plays. Then it draws 10 times a second;
   else it draws only on a new state or a key.
4. Motion comes from the clock, not from a frame count, so the same moment
   always draws the same frame (the replay depends on it).
5. With `--no-motion` or `NO_MOTION=1`: `✦` in `flame`, `╿` in
   `match-head`, `✓` in `match-ember`, `╵` and `╽` and `│` in `faint` or
   `muted`, no change plays.
6. `≋` means "has a stoker": a chain's room card and the header's count
   use it, in `muted`, and in the night's ink while that chain's stoker
   runs its order. It is never a match. The stoker's voice has one face:
   the stoker's head, a dark sphere with one flame inside (design/0022). It
   stands for the stoker, never for a session, and shows only at the
   bottom of Pocket's Needs you.
7. Every place that shows an agent uses this match: the board's cards, the
   queue, the replay, the site, STOKED (the stoker's run), the docs, and
   later the tmux status line. A new place uses the same glyphs and motions.
   A new state is a change to this section first.

### The stoker's head

The stoker's head is the face of the stoker's voice in Pocket. It is not a
match (rule 2): it never stands for a session. The sphere and the flame are
two pictures; each state has one motion, and none with Reduce Motion.

| State | The head shows | Motion | Haptic |
|---|---|---|---|
| at rest | a dim ember | the ember glows, 4.2 s | one soft pulse on coming back to rest |
| listening | a small flame | a slow breath, 3 s | a sharp tick when the hold starts |
| working | a steady flame | a pulse, 1.6 s | none |
| speaking | the flame | moves with each spoken word | none |

A session that needs the owner never grows the flame: the head stays at rest,
one line reads `A session needs you`, and the phone taps twice.

## 5. Motion

| Motion | Time | Use |
|---|---|---|
| Flicker | 200 ms a step | a burning match (§4) |
| Breath | 2.4 s | a match that asks (§4) |
| Strike | 800 ms | a session starts to work (§4) |
| Out | 400 ms | a session stops (§4) |
| Burn | 600 ms | a session reaches the compact limit (§4) |
| Fade | 140 ms | new values, menus |
| Rise | 180 ms | the consent box, toasts |
| Fall | 560 ms | the start screen (§3) |
| Stamp | 240 ms | a confirmed destructive action |
| Heal | 240 ms | a corrected figure shows "was X" |
| Pulse | 1.6 s | a value that is not measured yet |
| Land | 1.2 s | a card that changes its column (#372): into `WORKING` the strike plays and the name is `flame-core`; into any other column the going out plays and the card's lines sit on the `wash`, with no fire. The card does not travel across the screen |
| Knock | 240 ms | a device reached the pair page's code: the box moves one cell left and back, twice |
| Open | about 1 s | a device claimed the code: the drawer slides out (260 ms), the match comes out (280 ms), strikes (150 ms, ease-in) and stands (320 ms) while the drawer shuts (260 ms) |
| Lock | 180 ms | the app found a pair code: its outline moves to the corners of the code |

There are no spinners. `--no-motion` and `NO_MOTION=1` make every motion an
instant change; on the site, `prefers-reduced-motion` does the same. In the
app, iOS Reduce Motion does the same. The app holds the stood frame for
240 ms before the console slides in from the right (300 ms).

**Haptics** (the app): lock is a light impact, the strike is a rigid
impact, a stand is success, and a failure is error. Haptics play with
Reduce Motion. The match head on the belt taps each notch with one short
transient, sharper as it heats, never more than 30 a second; it strikes
with one hard transient and bumps once, heavy and dull, at an end. A tap
that sends Enter is two firm transients 60 ms apart, with a `flame-core`
ring at the rim for 140 ms, never the strike's glow. A touch that stops a
flick is one soft, dull transient and sends nothing. A swipe on the
terminal ticks each wheel step, at the same cap. With Reduce Motion
the head's speckles stand still; its heat colour still shows.

## 6. Console layout

> **2026-11-27, the desk:** at 100 columns or more, in the home session, and not on Pocket, the console is a four-pane desk. A header, the list, the agent's own pane, and a bar. Under 100 columns, and on Pocket, the console is today's sidebar, as [docs/console.md](docs/console.md) describes it: the list beside the chat, or one pane. It is not the board. The board is not the home. This ruling stands over the board ruling below.

- **The list** (owner, 2026-12-22, #737): a session is one line: its match,
  its agent's mark, its name, and the pull request that needs the owner most
  with `+n` for the others. `→` or a tap opens the row, `v` turns the whole
  list. Each session is in the group of its own state, never of its chain's:
  a chain that needed the owner moved its working members under `NEEDS YOU`.
  `C` groups by chain. `IN BACKGROUND` holds a turn that ended with a shell
  still running. A state that nothing reads is `?`, and an old reading says
  its age: the list never guesses. This replaces the list's rows and groups
  below where they differ.
- **The desk** (2026-11-27): the header is one row, with the repo spaces and `● N need you`. The list draws `NEEDS YOU`, `SHIP`, `WORKING`, `IN BACKGROUND`, `QUIET`, `HELD`; a turn that ended after the owner last gave the keys is in `QUIET`, with `✓`. The agent's pane is that agent's own tmux pane. `g` tiles the chain's agents in that seat. `G` opens the chain's room in the list. The header and the bar stay. The bar names the mode (`LIST`, `AGENT`, `SHELL`, `REVIEW`), the hosts, the plan and the stoker, then the parts of the list's foot (2026-12-22: setup, tips, exited, a newer release), and `? keys` at the right. The list's foot keeps `+ new`. `?` opens the keys over the list. `,` opens Machine over the list. `t` opens a shell under the agent. `D` reviews the change in the agent seat. `⇥` does nothing on the desk. On the sidebar it still opens Machine.

> **2026-11-10, the chain room (#326):** a chain opens into a room, as
> [docs/superpowers/specs/2026-11-07-chain-room-design.md](docs/superpowers/specs/2026-11-07-chain-room-design.md)
> says, with the changes of the board (#372, below): the room is the board
> narrowed to the chain, with the stoker's card above the columns and the
> talk line under them; its need line is `NEEDS YOU`, and its SHIPS and
> GIT lines are gone. ⌥s (prefix s) flips between an agent's pane and its
> room, ⌥n walks the chain's matches. The header counts the stokers that
> run, `≋ 2`. A go that merges, kills, force-pushes or removes goes
> through the consent box.

> **2026-11-10, the board (#372):** the console's home is a board, as
> [docs/superpowers/specs/2026-11-10-the-board-design.md](docs/superpowers/specs/2026-11-10-the-board-design.md)
> says. The tabs are `board · machine`; Sessions, Ships, the dock and the
> chain list are gone, and a chain's room is the board narrowed to the
> chain. Where this section and that spec differ, the spec stands.

- **Screen** (#372): top to bottom, the header, the tab row, a hairline,
  the body, the strip, a hairline and the key line. On the board the body
  is the setup doors (one line), the columns, then the ghost row and the
  recommendations (each one line when the columns need the rows).
- **Header:** one line. The mark, the name and the host on the left (a
  phone drops the host when it does not fit), then the host filter
  `all hosts ▾` when more than one host shows (a tap does what `s` does);
  on the right `● N need you` in the accent and the stoker word: `stoker
  off` in `faint`, `stoker` and `☾ night → 07:00` in the stoker's token,
  `stoker rests` in `muted`. `● N need you` counts every wait on every
  host and in every chain, whatever is hidden or filtered; a match the
  owner parked and a card of a host that is not reached are not counted.
  A review card is the exception: when a review waits, a push went out
  without review, or the review cannot read, a parked match shows in
  `NEEDS YOU`, and the count includes it.
  A tap on it shows `NEEDS YOU`, clears the chain and host filters and
  chooses the first wait. The header never shows a notice: a notice shows
  in the strip's row.
- **Tabs:** one row: `BOARD 15    machine`. The open tab is uppercase in
  the accent, the other lowercase in `faint`; the board carries its count,
  and Machine `!` in `neg` while a detached busy loop burns. `Tab` and
  `Shift+Tab` turn them, and a tap on a name opens it; the digits answer
  questions, never tabs. At the right of the row: the chain crumb
  (`chain login · 3   esc all`) and the hidden columns (`+ work 3`). The
  console opens on the board.
- **SHIP** (2026-12-29, replaces "no group for ships" of 2026-11-14): the
  work that waits to merge has its own group under `NEEDS YOU`, so
  `NEEDS YOU` and its count mean a question, a stoker's go, a review or a
  failure, never a merge that waits. Each row has
  its turn in bold `fg` before the agent's mark, never in the accent: every
  row has one. The session's own number stays at its left, in `faint`, as in
  every group, because `⌥1` … `⌥9` go to that one. A row names one pull
  request: the one that merges next, then `1 of 5` when more are open, in
  place of the `+n` of the other groups; the count goes before the pull
  request does when the row has no room. The turn never changes under the finger: a held list numbers
  its rows as drawn. The dot is the one of a finished turn. An empty `SHIP`
  does not show.
- **Columns:** `NEEDS YOU`, `SHIP`, `WORKING`, `QUIET`, left to right:
  a match is in the leftmost whose rule
  holds, and in exactly one. A parked match is in `QUIET` (`⏸ parked ·
  asks`). Order: `NEEDS YOU` the oldest wait first, `SHIP` by its merge
  order, `WORKING` by the session's start, `QUIET`
  the newest first; members of one chain in one column sit together. Each
  head is the name in `muted`, `· N` and `−` (a tap hides the column); the
  open column's name is `fg` bold. An empty `NEEDS YOU` says `nothing needs
  you` in `faint`; any other empty column shows `· 0`. Before the first
  state, the names with no counts and `reading your matches…` with the
  Pulse (§5), never a zero.
- **Where a lane comes from** (2026-11-12): an agent that reports its own
  state decides its column (Claude Code's `<config dir>/sessions/<pid>.json`;
  OpenCode's `<state dir>/opencode/<pid>.json`, which the plugin that
  `matchblox setup` installs writes). With a report, `busy` or `shell`
  beats an old ask; a stoker's go still needs the owner. No report: the
  live lines at the bottom of the pane decide, never the transcript above.
- **Card:** up to four lines, each cut with `…`, never wrapped. (1) `▌`
  when chosen, the match (§4), the name, `@host` when the board shows more
  than one host; at the right the harness mark in `muted` (`✻` Claude Code,
  `❋` Codex, `⬢` Cursor, `▣` OpenCode, `·` any other), then the wait. (2)
  The state word and what it says (`asks Which way do we fix the login?`,
  `green #4556 waits for your merge`); `retrying · attempt N` for an
  OpenCode retry. (3) The ship and its track (`#4551 ●━◉┄○┄○`) or the
  stoker's step (`≋ step 2 of 3`), then `ctx 62%` (`warn` from 70%, `neg`
  at the compact line); at the right the chain's stub `─╴login` in
  `faint`. Under 26 columns line 3 drops the stub, then a context under
  70%, then the track's undone stages from the right. (4) The keys, in
  `NEEDS YOU` and on the chosen card: `p merge #4556   ⏎ go in`. A card's
  mark names the agent; an account's mark names the provider of its plan.
  `v` switches verbose (lines 1–3, and 4 in `NEEDS YOU`) and one line
  (line 1; `NEEDS YOU` adds line 2); each screen keeps its own; a phone
  starts verbose in `NEEDS YOU` only. A column that does not fit ends in
  `↓ N more` and scrolls so the chosen card is whole. A card of a host that
  is not reached is `faint` with `as of 14:02` and takes no digit.
- **Peek:** the chosen card, always whole, on the `wash`: under line 3 the
  agent's last words in quotes (three lines at most) and its question's
  options, numbered (`1. Patch the token check`), each two lines at most;
  a chain mate adds `✉ N in its inbox`. From 152 columns the live view
  shows them and the card leaves them out. Arm, then send: the first digit
  or tap marks the option (`❯` in the accent, the option on the `wash`,
  the key line `1 again sends · esc clears`); the same press sends it;
  another digit moves the mark; `esc`, a move or a new question clears it.
  After the send the card says `sent 1 · waits for <name>` in `muted`, and
  the notice `sent 1 to <name> · now in WORKING`. The digits answer only a
  question with one choice given with its options; every other wait shows
  `⏎ go in`. For 400 ms after the peek lands, the console opens, or a tab
  or filter changes, a digit marks nothing. After an answer, a merge or a
  go, the first card of `NEEDS YOU` is chosen.
- **The accent on the board** (rule 4 of §1): the chosen card's `▌`, its
  state word and its keys, the `❯` of an armed option on it, `● N need
  you` and the open tab. Nothing else takes it. The state word of a
  waiting card that is not chosen is `fg` bold, and its keys are `muted`.
  The lit stubs of the chosen card's chain read `━╸login` in `fg`. Text
  under a drag is on the `wash`.
- **Hiding:** a tap on a column's name hides it; the others take its room
  in the same proportions (on Wide the live view takes it). A hidden column
  waits on the tab row as `+ work 3`; a tap shows it and chooses it. On a
  phone the hidden names are at the end of the page marks, and a tap on the
  open page's mark hides that page. With every column hidden the body says
  how to bring one back. Each screen keeps its own, in the state directory.
- **Chains:** `g`, a tap on a stub, or `⌥s` narrows the board to the
  chain: the chain's room, with the stoker's card above the columns
  (`≋ "<order>"`, the active step and one on each side, `y` gives a go)
  and the talk line under them (`› tell login's stoker…`). `]` `[` change
  the chain; `esc` shows all. On Narrow the stoker is a page of its own,
  first in the marks (`stoker NEEDS YOU 2 −  work 1 …`). The card's menu
  has `out of <chain>` only in its room. A match is never drawn twice.
  With the agent beside the list (see Chat), `g` on a chain's row, or a
  member's, tiles up to 4 members' own panes on the right instead, most
  urgent first (2: one above the other; 3 or 4: a 2×2 grid). A member on
  screen has `▸` in the list. A click gives a pane the keys, and tmux's
  prefix `z` zooms one. `g` again, or `esc` (after a search clears), closes
  the view. `G` opens the chain's room.
- **Hosts:** a host is a filter: `s`, or a tap on `all hosts ▾`, turns to
  the next host, then all. A host that is not reached keeps one line at
  the top of the board, `macbook: not reached since 14:02 · ⏎ try again`,
  and its cards stay `faint` with `as of`. Hosts, to add and remove a host,
  opens from a host's row on Machine (`⏎`, or a second tap); `esc` on the
  board never goes there.
- **Strip** (replaces the dock): one line above the key line's hairline.
  `u`, or a tap, turns it: usage (each account's 5-hour window and week),
  the machine (CPU and memory of the host in the filter; with all hosts,
  each host's CPU), hidden, usage again. Its right word names the next face
  (`machine ›`, `hide ›`) in `faint`. Each screen keeps its own. It turns
  itself to usage while a plan is within 10% of its limit, and to the
  machine while a detached busy loop burns, until the owner turns it.
- **Notices:** every toast, refusal and the age of the data show in the
  strip's row, in place of the strip, for 2.5 s; with the strip hidden the
  row shows for the notice only. A notice that does not fit wraps, up to
  three lines. Data older than the stale limit: `data is 40 s old · the
  service is slow`. A lost service: the board stays in the dimmed inks,
  with `no service · it redials`, and no key sends. A key that changed its
  job (`c`, `v`, `s`, `g`, `u`, `p`, `x` on a card whose ship waits, a
  digit) says so once ever: `c copies now. The stoker is on its card.`
- **Menu:** `m`, a right-click, or a long-press (480 ms, on a terminal
  that reports the release) opens a box at the pointer, the kind the forms
  are; on a phone it rises from the key line. `copy last message`, `copy
  the question`, `copy the link of #4556`, `copy its name`, `show only the
  chain login`, `go in`, `out of <chain>` (in its room), `hide <column>`;
  each only where it applies. No destructive line; `x` keeps its consent
  box.
- **Copy:** through the console's one `clip`: the host's, else OSC 52. A
  drag selects text in the accent on the `wash` and copies it on release
  (`copied 42 characters`). When the console's tmux drops the copy:
  `not copied: tmux drops it · tmux set -s set-clipboard on`, and the door
  "Let copy through". Until a paste of the code from the door "Check that
  copy reaches you" checks a screen, each copy says `copied: <what> · not
  checked here`.
- **Shapes on the board:** Narrow (portrait under 90 columns, or under 60):
  one column a page; the page marks `NEEDS YOU 4 −  ship 3  work 3  quiet
  5`, the open one in capitals. Medium (60 to 99, and portrait from 90):
  `NEEDS YOU`, `SHIP` and `WORKING` at 38, 20 and 20 of 80 columns,
  scaled; `QUIET` a one-line drawer under them that opens to six rows when
  the choice moves into it. Wide (100 and over): four columns at 36, 25,
  25 and 18 of 104, scaled up to 151 columns; from 152 the columns keep
  those widths and the chosen match's live view takes the rest at the right
  (at least 44 columns). `↑` from a column's first card chooses the line
  above (the host lines, the doors); `↓` from its last chooses the ghost
  row, then the recommendations.
- **Where the match plays on the board** (§5 Land): `NEEDS YOU`, the head
  of each match that asks breathes; `WORKING`, the flame flickers;
  `SHIP`, still, and a bright cell runs along a ship's track once when
  it passes a stage; `QUIET`, nothing, the head cooling with age
  (`match-head` idle, `match-ember` cold, `faint` stale, parked or held).
  A card that changes column lands where it lands; it never travels.
- **Key line on the board:** the chosen card's keys first, then `c`, `v`,
  `s`, `u`, then `←→` and `tab`; a key that does not fit leaves whole from
  the right. A narrow terminal that is not Pocket shows `c v s u` only.
  Pocket draws no key line: the keys are on the app's belt, layout Board
  (home `◂`, the card's keys in the accent with their word under them,
  `↑ ↓ ⏎`; the tail `c copy`, `m menu`, `g chain`, `v one line`, `s
  hosts`, `u strip`, `⇥ machine`, `x kill`, `←`, `→`, `]`, `[`, `/`,
  `z park`). Under the consent box the belt is `◂`, `y runs`, `esc
  cancels`. While the chosen card waits for an approval or a plan whose
  options matchblox knows, a strip of two flat keys sits above the belt:
  `Approve` in the accent and `Reject` in the stamp's ink, each with the
  stamp's edge (`BeltLook.stampEdge`), 44 pt high, side by side. One tap
  answers; the console's `a` and `n` do the same. Nielsen: the strip shows
  the wait as it is (visibility of status); it shows only for a known
  allow-once, never for "don't ask again", and the service still checks the
  screen (error prevention); the words are on the keys (recognition over
  recall); `Reject` is always beside `Approve` (user control).
- **Machine:** the other tab, a list of rows: `stoker`, `git`, `history`,
  `panes`, `accounts` (`⏎` opens the view over the body, `esc` comes back to its row),
  then usage, the machine, the detached busy loops (their rows, `⏎` and
  `x`), the top processes, `DEVICES`, and over several hosts a row for
  each host (`⏎` opens Hosts).
- **Accounts** (owner 2026-12-21, #650): `ACCOUNTS · N`, a sheet over the
  body, as the desk has no Machine tab. `a` opens it from Machine and from
  the desk's `,` sheet. On the desk both take the agent's place beside the
  list, their rows 100 columns wide at most (owner 2026-12-22). A row is the
  account's name, its login, then `5H`, `WEEK` and `SESSIONS` in columns,
  each number under the end of its head; a sheet too narrow for them puts the
  use on a second line. The one thing to know has its own line: `! same login
  as <name>` in `warn`, the age of a use no session keeps fresh. No
  reading says `no reading yet`, never a zero. Its questions run on a typed
  `y`, and what an act came to stays over the keys. A move is `A` with the
  session's own agent: the form keeps the account line only.
- **Regions:** a small uppercase label in `faint`, a hairline and space.
  Panels have no boxes.
- **Pull requests** (owner, 2026-10-08): the open pull request of an
  agent's worktree shows as `#N` on its card while no ship of the session
  is read (a ship wins). The git scan asks `gh` for the open ones
  of each repository; a fork's pull request never marks a branch of ours.
- **Ships** (design/0006 §8, #372): a ship is on the card of the session
  that drives it, line 3: `#4551 ●━●━◉┄○` with the note on line 2. Done
  stages `●` and `━` in `muted`; the current one `◉` in `warn` while it
  runs, in the accent when it waits for the merge, `✕` in `neg` when stuck,
  and `●` in the accent once live; the rest `○` and `┄` in `faint`. `p` on
  a card whose next ship (`SHIP`, above) waits for the merge asks `gh pr merge <n>
  --<method> -R <repo>` in the consent box and runs it after a typed `y`;
  on any other card it says `no ship of <name> waits for a merge`. `x`
  never merges. Why the ships may be behind (`paused · GitHub's rate limit
  is low, ships read again at 14:33`) shows in the strip's row.
- **Agent beside the list** (owner, 2026-11-16, replacing the drawn chat
  on a desk in tmux): the console's window has two panes, the list (40
  columns; 32 on a mid, tall screen) and the agent's own pane. The right
  pane is a live tmux view of the agent's pane, so typing there is typing
  into the agent: `/commands`, `@files`, `esc`, menus, the mouse wheel.
  `⏎` or a click or tap on a row shows that agent and gives it the keys;
  `↑` `↓` only move the choice. `ctrl+q` flips the keys between the list
  and the agent pane, in the console's window only; elsewhere it types.
  `ctrl+o`, prefix `m`, the `◂` tap and the home APC work as before. A
  take-over question and a peer's consent box come first; a peer's agent
  opens over ssh. When the agent ends, the pane says `<name> ended. ctrl+q:
  back to the list`; when it cannot be shown, it says why. On a narrow
  window, or Pocket upright, one pane shows at a time. Text typed in the
  list says `the agent pane takes text · ⏎ shows <name>`. A pane of the
  console's own window is never shown there. The drawn chat below stays in
  the demo, a console with no tmux, and a console outside its home session
  or started for a host.
- **Chat** (#261, owner 2026-10-29, replacing the peek of design/0006 §6):
  the chosen session's live screen, drawn inside the console. From 152
  columns it is the right side of the board; its frame title is
  `<name> · <state>`, in the accent while it has the keys. `⏎`, `a` and
  `→` (where `→` has no other use) or a click give it the keys; prefix `m`
  (#274: on any pane that runs `matchblox`, tmux hands that chat the home APC) or a click on the left gives them
  back, and a chat where tmux does not take `ctrl+a` takes `ctrl+a` then `m`
  within 1 s itself, with the `ctrl+a` sent to the agent at once; `ctrl+o` goes into the tmux pane.
  The key line then says `keys go to <name> · ctrl+a m back · ctrl+o into
  tmux`, with the real tmux prefix. Every other key goes to the agent, `esc` too, in order, one at a
  time, to the agent the chat showed (`not sent: <pane> runs a different
  agent now`). A paste goes as text, and CR, LF and CRLF become `Enter`.
  A pane that is gone says `That session ended.` and gives the keys back.
  A second `^C` to one agent within 1 s is held (`^C held: one went 0.6 s
  ago, ^C again stops the agent`; `one waits to go` when it is still
  queued), because two stop Claude Code. On Narrow, `⏎` or a tap on a row
  replaces the screen with the chat; its title row is `‹ board ·
  <name> · <state>`, and a tap on `‹ board`, the app's edge swipe, ⌘M or
  ctrl+M (the home APC), or `ctrl+a m` goes back. Only a console sends keys: `keys
  go only from a console`.
  At a **question or a permission prompt** the chat shows the agent's own
  menu, once (#276). Every key goes to it as it is. A tap on a numbered option
  of the menu at the bottom (the whole row, its wrapped lines too) sends its
  digit as a key under the same guards, and the row takes the selected wash
  until the next screen; no other row, and no other wait, sends anything. The click that gives the chat the keys presses nothing, and from the row that takes typed text the cursor goes `Up` first, as a digit there is text. The 400 ms quiet starts again on a question's next page. A chat at such a wait needs 16 rows (`menuLeast`), else
  the key line says it is too short and no key goes. The service refuses
  any key that can answer (all but `^C` and Backspace) for a question that
  started after the screen the console showed (`not sent: <name> asks
  something new — look again`); the console adds a second guard with the
  same words: for 400 ms after a new menu comes or the chat opens on a wait.
  A paste with a line break is refused at a menu. At night, the first key
  that sends something to an agent asks "take over?".
- **Key line** (owner, 2026-10-12, reversing 2026-10-08): the last line,
  under a hairline. The keys of the open tab and the chosen card, each a
  tap target (`⏎ go in   c copy   v one line   s hosts   u strip`), and
  "sampled N ago" on the right where it fits. It is
  also where the person acts: a tap shows `tap again: <command>`, and `/`
  the search. A phone app that shrinks the terminal for its keyboard keeps
  the bottom row above it.
- **Consent** (owner 2026-10-22, #158, reversing the key line's RUN of
  2026-10-12): a pending step, and the stoker's take-over, ask in a box
  over the dimmed screen, the kind the forms are. Its title is
  what the step does (`Kill spark-docs`, `neg` when it is destructive), its
  lines how (the exact commands, one each), its foot the key: `y run ─ any
  other key cancels`, or `⏎ run ─ esc cancels` for a move. On a phone it
  rises from the key line's hairline, under the thumb and above the
  keyboard; wider, it sits in the middle, no wider than what it says. The
  second `y` of a session that works or waits changes the same box. A tap
  anywhere cancels it: a tap is never consent. The key line under it is
  blank: the box says it all. Inside, a blank row over and under its
  words and two columns of indent past the frame's own; a step of
  several (`kill-pane`, then `kill -TERM`) takes a line each. A door's long diff keeps its
  confirm on the key line: the diff fills the body, and a box would hide
  what it asks about.
- **The scan question** (owner 2026-10-22, #173, design/0013): asked once
  per host, in the consent box, when nothing else is open. Title `Find the
  Git repositories in your home folder?` in the accent, then `they stay on
  this host and your paired devices` in `text` and the folders in `muted`;
  foot `y find ─ n never ─ p pick folders ─ esc later`. Only `y` and `n`
  are answers, kept by the service. `p` opens a one-field form, `folders`,
  the defaults in it; `esc` there goes back to the box. `esc`, any other
  key or a tap closes the box until the next console and records nothing.
  An answer at one console closes the box at every other. The repositories
  found feed N's `where` after Machine's git view's, never that view.
- **The where list** (#174, #176): layout C. While `where` has focus the
  list fills the form box and the other fields fold to one `faint` line,
  `then  branch · name · agent <agent> · first`. Labels `SUGGESTED` and
  `ALL · N · by name`; a row's cells are name, short path, branch (a worktree:
  its pull request), age and `N live`, with the worktrees under their repo.
  `N live` on a repo sums its worktrees' sessions. No match glyph (`✦ ╿ │`)
  on a repo row, no spinner: a clone shows `cloning o/r… 42%` on the where
  line. Clone rows read `start in <path> (already a clone of o/r)`, `clone
  o/r into <folder>` and `clone anew into <folder>`. Colours from the
  tokens only.
- **Widths:** the shape picks first. A cell is about twice as tall as it
  is wide, so a screen is portrait when rows × 2 ≥ columns. The shape goes
  by the tallest height seen at the width, so a keyboard that comes and
  goes never changes the layout. The board's three shapes are above
  ("Shapes on the board"). The other views of Machine keep their lists.
- **Selection:** the chosen card is on the `wash` across its column, every
  cell of it, with `▌` and its state word in the accent; every other
  card's name is `muted`, so the choice is the brightest thing on the
  board. At night the wash is `night-wash` and the accent stays. A list
  row of Machine's views is chosen the same way.
- **Keys:** each key is on a phone SSH key bar: digits, arrows, `Enter`,
  `Esc` and letters. No `Ctrl` combinations, except `ctrl+q` and `ctrl+o`,
  which a hardware keyboard has. `Enter` never runs a
  destructive step; that needs its key (`x` kills, `p` merges) and then a
  typed `y`.
- **Progress** (owner, 2026-10-08): the bar an agent draws in its last reply
  with text (`Progress [████░░░░] <step>`) shows as `▰▰▰▱▱ 75%`: on a desk
  row when no action is due, under the opened row on a phone (`plan 75%`),
  and with its step in the detail. The
  SessionStart hook asks each new session for that line
  (`progress_prompt`, on by default). The console never types it into a pane.
- **Age** (owner, 2026-10-08): an idle session is `idle`, then `cold` from
  one day, then `stale` from seven days. Under a day, a session that waits
  shows the word of its queue row: `asks`, `waits`, `done`, or `paused`
  when its turn ended with its progress bar under 100% and no question
  (owner, 2026-10-08). A turn that ends on a question waits; it is never
  `done`. A wait from before today is cold, in `QUIET`. On a stale session `x` and a typed `y` end the agent;
  on another session `x` says when it works. Agents that exited and wait
  for their parent (zombies) are one faint line under the board
  ("137 exited agents · e shows them"); `e` lists them with the parent that
  keeps them and the command that clears them. They never count as sessions.
- **Layers** (#23, as in k9s): Hosts sits above the console of one host.
  Hosts is `HOSTS · N`, one row each: `this machine`, each added host,
  `+ add a host`; the header says `▰ matchblox · hosts`. `Enter` opens a row.
  In a console, Hosts opens from a host's row on Machine; `esc` never
  leaves the board.
  `+ add a host` lists the hosts of `~/.ssh/config` and `type a host…`; the
  pick shows `matchblox connect <host>` and runs it after a typed `y`. The
  first run asks "Where do your agents run?" (`this machine`, `another
  machine`) once. A console of a host shows the host in the header, `stale`
  in `warn` while the connection is lost, and before its first state only
  the name, never zero figures. A host the console cannot reach says why and
  shows the connect (design/0005-remote-mode.md §3.5).
- **Doors** (#25): the setup steps sit above the columns under `SET UP · N`,
  one line while the columns need the rows,
  one row each: the title, then why in `muted` (a door that cannot open shows
  the fix in `warn`). On a phone only the selected door shows why. `Enter`
  shows the exact diff (`+` in the accent, `-` in `neg`) or the exact argv
  under the doors, and the key line names the door. A diff longer than
  the screen scrolls with `↑↓`, and `y` works only after its last line was
  on the screen. A door with a choice shows it above the diff, off:
  `[ ] m <label>`; `m` turns it on and the diff shows what it adds (the
  way back's tmux mouse, owner 2026-10-10). A typed `y` opens it,
  `x` and `y` close it. A door that is done folds away at once. `matchblox
  setup` shows every door, done and closed ones too. An agent that waits is
  chosen before a door; with nobody waiting, the first door is.
- **The stoker** (#24, owner 2026-10-09): `f` turns it on or off, `n`
  starts a night that ends at `night_ends`. The header shows `stoker` or
  `night → 07:00` in `accent` after the host. The stoker is Machine's
  row `stoker` (#372; the dock that held it is gone): `⏎` opens its view,
  the card `STOKED <since> → <end> · N`: one line for each step
  (time, the session's match, name, pane, then `before → after` or the
  skip reason), the `RESUME:` line under each compact, two lines for each
  step in a pane under 60 columns. `Enter` marks it seen and folds it. Its
  events show in the strip's row. The night door ("Try a
  night") sits with the doors and folds after the first run.
  While a run is in charge the whole console wears the night (§2.1) and the
  word takes the `night` token. The first key or second tap that acts on a
  session (an act's `Enter`, `x`, `a`) asks in the consent box `The stoker
  is on. Take over?  y rests it while you work · n keeps it on`, once a run
  (#45, owner 2026-10-11). What was pressed is held and runs after the
  answer; any other key drops both. `y` rests the stoker: the day look,
  `stoker rests` in `muted`, `f` wakes it; it wakes itself 15 minutes after
  the builder's last key in tmux (any client, any pane) or a console, or 2
  minutes after the last console closed (a dropped link or a restart of the
  service is not leaving). Every run that ends leaves
  a card, 0 steps included: `NIGHT|STOKED <since> → <end> · ready N/M`, then
  `N watched · N were full · N compacted · N waited · Nk tokens given back`
  (two lines on a phone), then each session of the start that is not ready
  with why in `warn`, then each one it chose not to compact with why in
  `muted` (`69% · finishes ~79% · left alone`), then the steps, each with
  the verdict that called for it under it in `muted`. Ready: alive, not
  stopped by the plan's limit, not waiting, not past the line. The stoker
  decides each session by its pace (#59, owner 2026-10-12): tokens per point
  of its progress bar against compact_at; one that finishes under it is left
  alone, one whose next 10 points would cross it is compacted at the end of
  a step (a turn that moved its bar), one past it at once; without a pace
  compact_at or compact_tokens, the first. A rest is the transcript's turn
  end, not Claude Code's busy flag (background work keeps that busy); a
  session resting while its subagents work reads `agents`, not idle. A
  limit that stopped sessions during
  the run is the card's first line, in `warn`: `limit out <from> → <reset>`;
  a session it stops is named `out until <reset>`. Every card is kept in
  `stoker-runs.jsonl`.
- **Lists** (owner, 2026-10-08): `/` searches the open tab (every key is
  text until `⏎` keeps it or `esc` clears it; a tab change ends it). On the
  board a search narrows every column; an empty result keeps each column's
  name with `· 0` and says `nothing matches "<text>" · esc clears`. The
  board has no sort: its columns are the grouping. `s` sorts Panes by the
  next column, and a tap on a column header does too. On Git, `space` marks a worktree that is
  safe to remove (or says why not), `X` marks every safe one, and `x` with a
  typed `y` removes the marked ones: one guarded act each, then one summary
  ("removed 11, skipped 1: it has changes").
- **The door "Pair a device"** (design/0009): under `SET UP`, with the why
  `answer your agents from your phone`. `Enter` opens the pair page. It
  shows no diff and no argv: the page is its preview. It folds when one or
  more devices of kind `phone` open this host. `x` and a typed `y` close it,
  as every door. `matchblox setup` shows it with the other doors.
- **DEVICES · N** (design/0009): on Machine, after the detached busy
  loops and before the top processes. One row for each key that opens this
  host, phones first: kind, name, fingerprint. The last row is `+ pair a
  device`, and `Enter` on it opens the pair page. `x` on a device and a
  typed `y` remove it, with its backup (the flash names it), as `matchblox
  devices rm` does. With no devices only the `+` row shows. In a console of
  another host, `DEVICES` has one row, `run matchblox pair on <host>`.
- **The pair page** (design/0009): a layer over the console, as the forms are,
  and it takes the whole screen. It shows the front-on box (§3) with the QR
  code on its label, then `Scan with the matchblox app, or paste the link.`
  and the countdown in `muted`, then the key line `c copies the link · esc
  stops`. It fits 100 × 40. In a smaller terminal the code shows without the
  box. Under 61 × 33 the page says `Make this terminal 61 × 33 or larger to
  show the code, or press c to copy the link.` It polls each 100 ms. The
  steps: the phone connects (the knock, `A device is here…` or `<name> is
  here…`), the device claims the code (the opening, then `Paired <name>
  (<fp>). Not yours? x on it in DEVICES.`), and in the console two more
  beats. At beat 3, `<name> is in.`: the page folds to a one-line strip on
  the key line and the keys go back to the shared console, so the device can
  answer. `esc` with nothing else to cancel dismisses the strip. At beat 4
  the strip says once `<name> <verb> <session>` for 1.5 s. Without beat 3 the
  page folds after 60 s. `matchblox pair` in a terminal is the same page as a
  program of its own; without a terminal it prints the plain QR and link.
- **The device guard** (design/0009, owner 2026-10-21): a device sees
  `DEVICES` but cannot pair or remove. The console asks tmux for the client
  active last; when its tty is a device's, `Enter` on the door or on `+ pair
  a device` says `Pair from the host's own terminal.` and `x` on a device
  says `Remove devices from the host's own terminal.` It guards against a
  mistake, not an attacker.
- **After a jump** (owner, 2026-10-08; #372): when `Enter` takes the
  person to an agent, the console chooses the first card of `NEEDS YOU`, so
  the way back lands on it.

## 7. Copy

- Plans, specs, docs and on-screen text use ASD-STE100: short sentences,
  one instruction each, active voice.
- Docs, the README and the site lead with what the reader gets and what to
  do. They never explain why matchblox is built the way it is, defend a
  choice ("never a guess", "so that…") or praise matchblox. The why lives in
  design/ and the ledger.
- A status is a glyph and a word: `✦ busy`, `╿ asks`, `! compact`,
  `▲ 92 °C`.
- An empty state is one sentence (and the action, when there is one):
  "nothing needs you".
- An error tells the fix: "the service (pid 4242) does not answer: kill
  4242, then start matchblox again".
- Every command the console runs is shown before it runs, as the exact argv.
- The pair page and the app's pair screens (design/0009), exactly:
  - Page: `Scan with the matchblox app, or paste the link.`, `c copies the
    link · esc stops`, `link copied`, `A device is here…`, `<name> is
    here…`, `Paired <name> (<fp>). Not yours? x on it in DEVICES.`, `<name>
    is in. Answer an agent from it, or esc to go back.`, `<name> <verb>
    <session>`, `The code expired. Enter pairs again.` and `The code
    expired. Run matchblox pair again.`, `Stopped. The code no longer
    works.`, and under an offer that failed, `Enter tries again · esc goes
    back`. In the console, under the key line when a row is free: `Port 22.
    For another port, run matchblox pair --port <n>.`
  - Guard: `Pair from the host's own terminal.` and `Remove devices from the
    host's own terminal.`
  - Door: `Pair a device`, `answer your agents from your phone`.
  - App: `Run matchblox pair on your host, or open Pair a device in its
    console.`, `That is not a matchblox pair link. Copy it again with c on
    the pair page.`, and the system's `Paste` button.
  - App failures have no Pair button, because the scan is the consent: a
    refusal that needs a new code ends `Scan the code again.`; a host key
    that does not match says `<address> is not <host>. Check the address,
    then tap Try again.`, with the Address field. The messages say `this
    device`, not `iPhone`, because the app runs on an iPad too.
- Public text names no real machine, person or company. The demo host is
  `ws-1`. Its sessions build an invented app, Hearth: `hearth-api`,
  `flint-auth`, `spark-docs`, `kindle-web`, `ember-billing`, Codex in
  `cinder-ci` and OpenCode in `wick-mobile`, on `example.com` accounts
  (#51, owner 2026-10-11).

## 8. The site

- **The story:** once, everyone carried a matchbox to light a fire wherever
  they went. matchblox is the one you carry to every terminal: the fire is
  an idea, and keeping it burning is to keep building it. **One fire for
  each view:** only the hero's match burns; other motifs are the box, the
  drawer and the striker.
- **The first screen:** the header; the hero, with the news line ("New ·
  <what is new> · Changelog →", to `CHANGELOG.md`), the line ("Light an idea.
  Keep it burning."), one sentence and the install block on the left
  and the strike canvas on the right; and at the bottom centre the invite
  to scroll: a closed matchbox whose drawer slides out, over "Open the box".
  On a phone the canvas comes first and the invite follows the install.
- **Tags:** a feature that is not released yet has the tag "Soon".
- **Then:** the replay of the real console, which starts when it scrolls
  into view; three short blocks; the motto "Light the match. Keep it
  burning."; the links; the footer (From Blox Engineering · Docs · GitHub ·
  Discord · Changelog · bloxng.com). The docs (docs.matchblox.com) use the
  same tokens and type, and load nothing from another site.
- **Then:** the replay plays on an iPhone Duo in the middle of the stage, a
  CSS body with a notch. Folded it plays the phone (44×31); open it plays
  the duo (104×38, landscape, the console's desk layout) at about the same
  height. From 600px, where the open Duo is half as wide again, it unfolds
  sideways once, partway through; narrower, it stays folded and readable
  unless the visitor opens it. A tap, Enter or Space folds and unfolds it,
  and the run carries on from the same moment; the stage keeps its tallest
  height, so the page below never jumps. Each line keeps its columns: a
  glyph Plex Mono lacks gets a one-column cell (in the still frame too),
  and the font shrinks to the largest size that fits the glass. Without
  script the open Duo's still frame stays; with reduced motion the phone's
  last frame stands, folded, and a tap shows the duo's.
- **README:** the same recordings, as `www/demo/replay-desk.svg` and
  `www/demo/replay-phone.svg` side by side; the docs show the desk's.
- **Type:** IBM Plex Sans (variable) for text, IBM Plex Mono 400 and 500 for
  commands, labels and the replay. Both are served from the site.
- **Install block:** one framed block with tabs (Script, Go), a `$` prompt,
  the command, and Copy joined to it; under it the platform and "read the
  script first ↗". On a phone the command wraps; it is never cut.
- **Replay:** recorded frames of the real console (`TestReplay`), drawn in
  the site's tokens, so it follows light and dark. It shows the list
  beside the chat on the demo machine `ws-1`: the console opens on the
  list, `NEEDS YOU` first; a digit marks flint-auth's answer and the same
  digit sends it; flint-auth strikes into `WORKING`; `g` opens the chain
  login, and `esc` shows every chain. The demo
  service runs on the demo clock. A still frame is in the HTML for no
  script and for reduced motion.
- **Rules:** everything loads from the site itself: `script-src 'self'`,
  `connect-src 'self'`, no inline script or style, no third-party resource.
  No horizontal scroll at 390 px. Check light and dark at 390 and 1280 px.

## 9. Pocket

The iOS app's home and the way back from a live console (design
2026-11-24 pocket home).

- **Home:** hosts lead (full rows; tap opens; swipe left asks to remove),
  then one `Live Activity` row (real hosts only) with its one-tap
  `show  sessions · usage · auto` line under it, then a quiet
  `text − N pt +` line, then the footer (`demo · privacy ↗ · ♥ sponsor ↗`
  and the app version). No key belt on home.
- **`‹ host`:** when a live console sits behind home, the top line returns
  to that console as it was.
- **`BOX` stamp:** on the matchbox drawer's tray floor, bottom left, same
  ink and edge as `EDIT MINE` (`BeltLook.stampInk` / `stampEdge`). The agent
  tag sits one place to its right. Hit area at least 44×44 pt. VoiceOver:
  `Home, the box`. Two taps from a live console: open the drawer, then
  `BOX`.
- **First run:** with no host, home opens (not the scanner). The canon mark
  plays once (§3 / §5 open), then the quiet first-run home. Reduce Motion
  skips the play; the “once” flag still sets.
- **BOX teach:** after the first pair (or demo) from empty, the drawer opens
  once to show `BOX`, then closes. Reduce Motion skips the open; the flag
  still sets.
- **The merge sheet** (2026-12-29): `Merge #214` is its one gold button. The
  end is a sign and words in headline type: `✓ Merged #214` in `fg` with the
  success haptic, `✗` in `neg` or, with no answer, `!` in `warn`, each with
  the error haptic. The button goes when there is nothing left to merge
  here. A pull request that is only behind says `Update its branch, then
  merge` in the sidebar.
- **Search** (2026-12-31): a magnifying glass left of `⚙`. The field takes the
  place of the limits line, so the list keeps its place, and the machine
  chips stay: a chip narrows the search. What it finds are plain rows under
  their groups, with no folds. No match on one machine offers every machine.
- **Text size:** on home as a convenience; pinch on the terminal stays
  primary. The size is not on the Live Activity screen.

## 10. The island

The Live Activity and the buzz of the phone, with the app closed (design
0010). The match glyphs stay §4; the colours are §2; `Tokens.swift` mirrors
`internal/app/theme.go`. Two faces share one activity, and each update
carries both, so the choice lives on the phone. In the app's words the
setting is `Live Activity`; code names stay (`Island*`).

- **Sessions:** the horizontal match of the console. The lock screen has
  `▰ work-1  ✦ 5 ╿ 2` over the name of the session and its state word.
  Compact: a small match and the state word. Minimal: the front of the
  match. Expanded: the match, the percent and `Answer` (or `Open`).
- **Usage:** the lock screen has `▰ work-1` and, at the right while the
  stoker runs, `stoker` in its token. Under it one row for each account:
  its name, then each window as in the Dock: `5h`, the bar, the percent,
  `· 14:10`. Then the account's forecast: `lasts the week` in `muted`, or
  `out Fri ~20:00` in `warn`. No match on this face.
- **Compact Usage:** the burning match of the top session on the left, the
  tightest window of all accounts on the right (`5h 61%`, coloured as its
  bar). With nothing on, `▰` stands in for the match. **Minimal:** a short
  bar of that window. **Expanded:** the rows of the first two accounts, and
  `Open`.
- **Bars:** `accent` below 60 %, `warn` from 60 %, `neg` from 90 %, as the
  Dock.
- **A wait breaks through.** On the Usage face a new wait shows the
  Sessions face for 60 s, the match breathing and `╿ waits`, then Usage
  comes back. While any session waits, minimal Usage shows `╿` over the
  short bar, and compact shows `╿` before the percent, in `accent`. An agent
  that waits is never hidden.
- **Auto:** Usage while the stoker runs, else Sessions.
- **Unknown numbers:** a session the phone has no name for says
  `session 12`; an account says `account 3`.
- **Copy:** `push: <why>` on the Machine tab when a send fails;
  `island: open matchblox on the phone to renew` when the activity needs the
  app; `That session ended.` when a tap finds the session gone.
- **The setting** (`Live Activity` in the app, on home): `Follow` (one host
  or none, the host opened last by default), `Show` (`Sessions`, `Usage`,
  `Auto (Usage while the stoker runs)`; `Sessions` by default) and `Buzz`
  for each host (on). A host out of reach says `work-1 is not reachable: it
  changes at the next connect`.
- **One island at a time:** the widget draws nothing for a state whose
  `host` is not the followed host.
