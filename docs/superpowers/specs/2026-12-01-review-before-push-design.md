# The owner reads an agent's change like a pull request, at the desk or on the phone, before it leaves the machine

## Who, and the moment

The owner runs several matches at once. One match, `ux-pass`, finishes: three commits on its branch, not pushed.
The owner sits at the desk with the list beside the agent's pane, or is away with only the phone in hand after a buzz.
They want to skim the change file by file, as on a pull request, leave a comment on a line, and send the comments to the agent.
Only then does the agent push.
Evidence: the owner's request of 2026-11-30 ("skim over the diffs like I would on a GitHub PR … inline comments, on my own machine, like a review before we push remotely"); the `D` review of `2026-11-27-native-list-bar-chrome-design.md`; the review of the Pocket mockups by the Pocket session, 2026-12-01.

## What exists today

- NEEDS YOU on the desk and in Pocket (`internal/app/sidestate.go`), five Pocket belt layouts (`ios/MatchbloxKit/…/BeltLayouts.swift`), the match head that turns with the thumb's roll and scrolls today (`ios/Matchblox/HeadView.swift`).
- The `D` review of the native desk spec is built (`internal/app/review.go`, `reviewpane.go`, `reviewdiff.go`): a plain diff of the working tree with one-line comments sent to the agent. This spec changes how that review draws and adds the rest.
- `internal/gitscan` reads each match's checkout, read-only. `internal/push` sends encrypted payloads to the phone through the relay. `config.toml` holds the owner's settings (`internal/config`).
- No pre-push hold, no gate, no review on Pocket, nothing that keeps the owner's comments.

## Why it matters

- Today the agent pushes when it decides. The owner reads the change on GitHub after the push, or not at all. A fix costs a second push and a second CI run (estimated: one a day of agent work).
- On the phone the owner cannot read a change at all. A buzz that says "done" leads to a console, not to the code.
- The owner writes the same comment again and again. Nothing remembers it. The owner asked that matchblox learn from these reviews (not counted yet).

## The experience

### Desk: `D` review (extends the native desk `D`)

1. A match whose head the gate holds shows in NEEDS YOU: `ux-pass  review waits · 3 commits · 4 files +212 −38`, and a second line `why  ci .github/workflows/test.yml`.
2. The diff, its stats and its commits are against the match's base: the branch it started from, as the native desk spec defines it.
3. `D` replaces the agent pane with the review. Left: files by folder, each with `+n −n`, a stat bar and a mark (`○` not viewed, `✓` viewed, `✎` has a comment), then the commits.
4. Right: the diff in GitHub's form. Two line-number gutters, green added rows, red removed rows, the changed words marked inside a row, hunk headers with the function name, unchanged runs folded to `⋯ 23 unchanged lines`.
5. Keys: `]` `[` files, `n` `p` hunks, `v` viewed, `s` side by side (from 160 columns), `c` comment on the line. In the comment field `⏎` adds the comment. With no field open, `⏎` sends (as the native desk spec says).
6. Send puts one message in that agent's pane: each comment with its `file:line` and the source line. The card leaves NEEDS YOU. When the agent commits again, the card comes back for the new head, with the comments sent at the old head listed under `sent at 3f9a2c1`.
7. `y` in the review, with no comment, is "ok to push": it approves this head and puts one line in the agent's pane: `review ok · push 3f9a2c1`. With comments, `y` asks `discard 2 comments and push? type yes`.

### Pocket: the review belt

1. The buzz: `ux-pass · a review waits · 3 commits, not pushed. 4 files +212 −38.` Actions: Review, Later. No push from the buzz.
2. NEEDS YOU: the review card is on top, with a stat bar. A tap on the card opens its files. A waiting review counts in `● N need you`.
3. Files: summary, a row per file with stat bar and hunk count. The belt turns to REVIEW, a sixth layout beside the five.
4. One hunk a screen. In REVIEW the head's roll moves one hunk per detent instead of scrolling. A press of the head opens a comment on the chosen line.
5. A comment: say it (dictation) or type it. `⏎` adds it and moves to the next hunk.
6. Finish: each comment with its `file:line` and code line. `send 2 comments to ux-pass`. Push only from here: `ok to push` (no comments) or `discard 2 comments and push` (confirm), then Face ID. Either sends the same `review ok` line as the desk.
7. Back from files goes to NEEDS YOU. Back from finish goes to files. Leaving the review lights the belt that was lit before. A chat key opens that agent's session by its id (issues #571, #572).

### The gate: when a push waits

The owner sets one stop in `config.toml`:

```toml
[review]
gate = "sensitive"            # off | sensitive | careful | every

[review.repos."acme/shop"]
gate = "careful"

[review.surfaces]             # labels and path globs; these are the defaults
auth    = ["**/auth/**", "**/login/**", "**/session*", "**/session*/**"]
money   = ["**/billing/**", "**/payment*/**"]
uploads = ["**/upload*/**"]
webhooks = ["**/webhook*/**"]
secrets = ["**/.env*", "**/*secret*", "**/*secret*/**", "**/*.pem", "**/*.key"]
ci      = [".github/workflows/**", ".gitlab-ci.yml", ".circleci/**"]
agent-tools = ["**/.claude/**", "AGENTS.md", "CLAUDE.md", "**/hooks/**"]
personal-data = ["**/users/**", "**/people/**"]
migrations = ["**/migrations/**", "**/*.sql"]
lockfiles = ["go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock"]
```

| A push waits when it… | off | sensitive | careful | every |
|---|---|---|---|---|
| changes a path in `review.surfaces` (the label shows after `why`) | | ● | ● | ● |
| deletes a test file | | ● | ● | ● |
| rewrites pushed history (a force push) | | ● | ● | ● |
| changes a path the owner commented on in this repository's last 5 reviews | | | ● | ● |
| changes over 300 lines | | | ● | ● |
| goes to the default branch | | | ● | ● |
| anything | | | | ● |

A push that trips no trigger goes out, and nothing shows. A held push from inside a match fails with:
`push waits: review waits in NEEDS YOU · why: ci, auth · head 3f9a2c1`. The agent stops and waits for the `review ok` line.
"ok to push" approves that head only. A new commit asks again.

### What it learns

Each sent comment is kept with its repository, file, line and text. When the owner writes a like comment a third time, NEEDS YOU shows a rule proposal: the rule, the three comments, and where it lives (an `AGENTS.md` line, a lint or test guard, a gate trigger). `y` on that card starts a new match that builds the guard on its own branch, and that branch comes back as a review. `n` drops the proposal. Nothing changes the gate, the agents' rules or the harness without that `y`.

### When it goes wrong

- No git folder: `No changes to review: ux-pass has no git folder.`
- Base branch gone: `main is gone on ws-1. The diff shows against origin/main.`
- No changes: `ux-pass has no changes against main.`
- A diff too large to draw: the file list shows; each file opens on its own; a file over the cap shows `limits/big.json · 48,210 lines · too large to draw · open in your editor`.
- A binary file: `assets/logo.png · binary · 12 KB → 14 KB`.
- The host is out of reach from Pocket: `ws-1 is not reached · the review stays in NEEDS YOU`.
- A newer head on the host when Pocket approves: `ux-pass has a newer commit · review it first`.
- A push skips the hold (`--no-verify`, a push from outside matchblox): on its next scan, `internal/gitscan` sees the match's remote branch at a head that the gate would hold and that has no approval. NEEDS YOU shows `ux-pass pushed without review · head 3f9a2c1 · D review it now`. Never silent.

## Non-goals

- Posting review comments to GitHub, reviewers other than the owner, reply threads.
- An editor, a staging area, or editing the diff in place.
- A web app or a browser view of the review.
- matchblox running `git push`, or running the tests, itself. The agent pushes and tests.
- Restyling the drawer's existing five layouts. The drawer that does not open with the keyboard up is its own bug (#576), owned by the Pocket work.
- A structural (syntax-tree) diff.
- Judging whether the agent fixed a comment.

## Anti-goals (failure even if it works)

- A push goes out that the gate should have held, and nothing in NEEDS YOU says so.
- The owner's own push from their own terminal waits on matchblox.
- matchblox's hold replaces, skips or reorders a repository's own pre-push hook.
- One tap on a buzz or on the NEEDS YOU belt approves a push that the owner never opened.
- Comments the owner wrote are lost without a confirm.
- "ok to push" on Pocket approves a head the owner did not see.
- File text from the diff moves the terminal (escape sequences run instead of showing as text).
- Code from a diff reaches the push relay or a notification payload.
- The learning changes a rule, a guard or the gate with no `y` from the owner.

## Surfaces

- Secrets — the diff can hold a secret. It travels only over the existing console connection to Pocket, never through the push relay or a notification. Anti-goal above.
- Authentication — "ok to push" on Pocket asks Face ID and is bound to one head. Anti-goal above.
- An agent's tools — the hold changes what an agent's `git push` does, and the review text goes into an agent's pane. Anti-goals above: own push untouched, repository hooks kept, text only to that pane.
- CI — the gate reads workflow changes as a trigger only; it changes no CI.
- Checked, not touched: money, uploads, webhooks, personal data.

## Rulings

- 2026-11-27 — `D` replaces the agent pane; comments go to the agent only. — the owner (native desk spec).
- 2026-11-30 — the diff looks as good as GitHub's on desk and phone: green and red rows, word marks, two gutters, stat bars, side by side on a wide desk. — the owner.
- 2026-12-01 — the diff comes from git itself; the model is parsed with `bluekeyes/go-gitdiff`. Fixes we need go upstream as pull requests from our fork; `go.mod` points at upstream, and at the fork only while a needed fix waits upstream. — the owner.
- 2026-12-01 — one pure-Go review model (files, hunks, lines, changed words, comment anchors) serves both the TUI and Pocket. delta, diffnav and difftastic are not embedded: they paint a terminal, which Pocket and comment anchors cannot use. — the owner (approved with the spec).
- 2026-12-01 — push only from Finish; no push key on the buzz or the NEEDS YOU belt; discarding comments asks a confirm. — the owner.
- 2026-12-01 — a waiting review counts in `need you`. — the owner.
- 2026-12-01 — the gate decides by rules the owner can read; a model may only propose a trigger or a rule. — the owner.
- 2026-12-01 — how to slice it. Ways: (1) one spec, built in three slices: desk review and gate, then Pocket review, then learning — one model proven on both surfaces, each slice ships alone; (2) desk and gate only, Pocket in its own later spec — smallest, but Pocket's buzz leads nowhere meanwhile; (3) Pocket first — the owner's away moment first, but no desk to test the model against. Pick: (1). — the owner.
- 2026-12-01 — the gate's default stop is `sensitive`. — the owner.
- 2026-12-01 — the drawer keeps today's look; REVIEW joins it as a sixth layout. — the owner.
- 2026-12-01 — the diff has syntax colours, in a palette from the matchblox canon; the diff colours are `DESIGN.md` tokens with light-theme values. — the owner. The palette is "lit": added code an ember wash with flame-amber signs, changed words in flame-core with a glow (bold in a terminal); removed code ash grey, its changed words struck; syntax in cool tones. — the owner.
- 2026-12-01 — answers to the second cold read. — the owner (approved with the spec):
  - The scan checks the gate on each new head of a match, so the card shows before any push.
  - Size and surface triggers read the same range as the review: base to head; "lines" are added plus removed.
  - A test file: `*_test.*`, `*.test.*`, `*.spec.*`, or a path under `test/` or `tests/`.
  - One review is one send or one approval. "Last 5 reviews" counts per repository.
  - An owner's label in `[review.surfaces]` replaces that label's default; other labels keep theirs.
  - The repository key is `owner/name` from the `origin` remote.
  - Approvals and kept comments live in the service's state, per repository and branch (a match's own folder is new on each launch): one store that the desk, Pocket, the hold and the scan read. Changed 2026-12-01 after the plan's cold read; the owner is told.
  - On Pocket a tap chooses a line; the head's press comments on it, else on the first changed line of the hunk.
  - Comments not sent stay with their head until sent or discarded; `esc` and Back keep them.
  - Pocket shows a rule proposal as a card with `y` and `n`, as the desk does.
  - `why` labels are the lower-case surface labels everywhere (`why  ci`).
  - This work builds on the native desk plan's Task 8 and keeps its caps (4000 lines, 400 KiB).
  - The words are "push waits" and "waits", never "held": HELD is a park in the list.
  - "The belt that was lit before" is the belt layout picked before REVIEW.
  - The push after `y` is checked with a stand-in agent that pushes on the `review ok` line; the like-comment check uses three fixture comments; the Pocket lines are checked by hand on a TestFlight build.
- 2026-12-01 — non-goal 3 of `design/0021-wedge-against-ade.md` becomes "A diff-review IDE (editing, staging, review threads), a prompt editor, or owning the agent's own TUI chrome. A local review that goes to the agent is in.", in the pull request of slice 1. — the owner.
- 2026-12-01 — the native desk and its `D` review are on main (found at build start); this work extends that review. The ruling to build before the desk is void. — recorded by the builder; the owner is told.
- 2026-12-01 — the gate guards against honest mistakes, not a hostile agent: an agent runs as the owner with a shell and credentials and can always push around a local gate. The gate stops a careless push and makes every skip visible; findings that need an agent to forge local git state are declined with this ruling. The goal of each review is to make future agent work on the repository better. — the owner.
- 2026-12-02 — a model proposes the rules: after a sent review, one small call to the agent CLI the owner already uses (no tools, the comments passed as data) reads the repository's recent comments and proposes a rule only for a real repeat; the owner still approves each with `y`. The keyword rule was measured and missed every paraphrased repeat (0 of 3) with 2 false rules. — the owner.
- 2026-12-01: spec approved. Decided by: the owner.

## Left to the builder

- The changed-word method (delta's pairing and edit distance is the reference), the thresholds, the token rules.
- How a comment anchor survives a new commit (line text plus nearby context is the reference).
- How the hold reaches only a match's push (the reference: the hook passes through when no match environment is set).
- The wire shape of the review model to Pocket, inside `internal/proto`.
- How "like comments" are matched for a rule proposal.
- The size caps for "too large to draw", and how often the scan looks for a push without review.

## Done when

- [ ] On the desk, `D` on a match with three commits shows its files with stat bars, and a hunk with two gutters, green and red rows and marked changed words; `s` at 160 columns shows it side by side.
- [ ] A file with `\033]0;pwned\007` in it shows those bytes as text in the review, and the terminal title stays the same.
- [ ] Two comments and `⏎` put one message in that match's pane only, with each `file:line` and code line.
- [ ] With the gate at `sensitive`, an agent's push that changes `.github/workflows/test.yml` fails with `push waits: review waits…`; the card says `why  ci`.
- [ ] With the gate at `off`, the same push goes out. With `[review.repos."<repo>"] gate = "every"`, a one-line change in that repository is held.
- [ ] The owner's own `git push` from a plain terminal in the same repository goes out with no wait.
- [ ] A repository's own pre-push hook still runs, and still fails the push when it fails.
- [ ] After `y` the agent's pane gets `review ok · push <head>`, and the push of that head goes out; a new commit after it is held again.
- [ ] A held head pushed with `--no-verify` from a match shows `pushed without review` in NEEDS YOU after the next scan.
- [ ] On Pocket, the buzz opens the files; in REVIEW the head's roll moves one hunk per detent; its press opens a comment on the chosen line; finish sends the comments to that agent.
- [ ] On Pocket, "ok to push" asks Face ID; with a newer head on the host it says `ux-pass has a newer commit · review it first`.
- [ ] No diff text appears in a push relay payload (a test on the payload builder).
- [ ] `DESIGN.md` names the lit diff tokens (ember row, flame-amber sign, flame-core word, ash row, struck ash word, cool syntax) with dark and light values, and the TUI and Pocket draw only from them.
- [ ] Non-goal 3 of `design/0021-wedge-against-ade.md` reads the new wording.
- [ ] A third like comment shows a rule proposal in NEEDS YOU; `y` starts a match on its own branch; `n` leaves everything as it was.

## Cold read

Cold read: 2026-12-01, 1 fresh reader. Blocker 2, major 9, nit 5. Fixed 13, contested 0, for the person 2, declined 1. Second read: 18 left (major 12, nit 6), answered by the owner's choices and under Rulings as proposed answers.
Changed after the read: Non-goals, Rulings, Calls to check.

- Declined (nit 16): "Cold read: pending" was the placeholder for this record.
- For the person: the four "proposed, not confirmed" rulings (major 10), and non-goal 3 of `design/0021` (nit 14), both in Rulings and Calls to check.
