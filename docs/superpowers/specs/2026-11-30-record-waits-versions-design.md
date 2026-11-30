# The owner sees what each match needs, approves it from the phone, and no build loses another build's state

Issue: #552 (parts 1, 2 and 3). The small numbers fix of part 3 ships alone in #553: the ⌥N numbers move to `alt-numbers.json`, and push keeps `numbers.json`. This work starts on a main that holds #553.

## Who, and the moment

The owner runs many matches on one host. Three moments go wrong:

- A match compacts. The next turn reads its task record (`handover.md`). Each agent writes the record in its own form, so the next turn cannot rely on it.
- A match waits. The row says only that it waits for the owner. The owner opens the chat to see whether it wants a yes, a plan review or an answer. On the phone, the owner opens Pocket, finds the row and types a digit.
- A build from another branch starts the service. It reads a state file that it does not understand, moves it aside and starts again.

Evidence: one busy host over three weeks (measured, from #552). 87 task records, 28 of them still "unknown". Median record 346 words, largest 8,981. Field names drift (`Next action`, `Next`, `NEXT`). The stoker found 72 matches not ready, 47 (65%) waited for the owner. `numbers.json` moved aside 17 times in three days.

## Why it matters

- A record that the next turn cannot read loses the work of a compaction: the match asks again, or redoes work (estimated: minutes per compaction, many per day).
- 65% of not-ready matches wait for the owner (measured). Each wait costs a trip into the chat to learn what kind of answer it needs.
- A moved-aside state file loses data silently: the phone renamed sessions from 158 back to 4 (measured).

## The experience

**1. The task record has one fixed form.**

- At launch, matchblox writes `handover.md`: the title `# Task record`, the line `Form: 2`, the `Workspace:` line as today, then eight `##` sections in this order: Request, Decisions, Files, Errors and fixes, Pending, Current work, Next step (one), Critical context. An empty section says `(none)`.
- Request holds the launch message in the owner's own words. It replaces the `Launch message (user-supplied text):` block. The check for an untouched record compares against the new template.
- The brief (`awareness.md`) tells the agent to merge new facts into the record, to remove facts that are no longer true, and to stay under the word limit.
- When the agent's turn ends, matchblox checks a record that holds `Form: 2`. A missing section, a section with another name or a record over the word limit shows on the row, for example `record: no Next step` or `record: 900/600 words`. The agent gets the same words, with the fix ("Add the section `## Next step`."), through the notice channel that already brings `[matchblox] since your last turn` (`internal/service/notice.go`). matchblox never types into the pane for this. The notice comes once for each change of the record, not on every turn.
- A record with no `Form: 2` line is from before this change. It shows nothing, and it stays as it is.

**2. A waiting match says what kind of answer it needs.**

- matchblox sorts each wait into one kind: **approval** (a tool permission menu), **plan** (the plan-mode exit menu) or **question** (every other wait, the ask-user tool's menu too).
- The row shows the kind: `waits: approval · Bash`, `waits: plan`, `waits: question`. The tool name shows only when the menu text names it. A row too narrow to show the question after `waits: question · ` shows the question alone; an approval and a plan keep their words.
- Approve picks the option that allows this one call: "Yes", never "Yes, and don't ask again". On a plan, Approve picks the yes that keeps manual approval of edits. Reject picks the "No" option. A menu with no such option gets no keys.
- On an approval or a plan, the console shows its approve and reject keys. One key press answers.
- In Pocket, when the row under the cursor waits for an approval or a plan, Approve and Reject appear above the belt. They use the belt's look and feel (`DESIGN.md`). One tap answers.
- The push notification for an approval or a plan carries Approve and Decline. The owner answers from the lock screen or the home screen. iOS asks for the unlock first. The notification carries what `choose` checks: the pane, the process, the digit, the option text and the menu signature. All of it travels inside the sealed part of the push (`internal/push/seal.go`), never in the clear part that Apple sees.
- Every answer, from the console, Pocket or a notification, goes through the signature check of `choose`. When the menu changed since the owner saw it, nothing is typed. The owner sees: "The question changed. Open the match to see it." The console uses the same words in place of today's "menu changed" text.
- A question gets no approve key. It opens the chat, as today.

**3. State files have a version, and a build never discards a newer one.**

- Each state file that holds data carries two top-level fields: the format number and the matchblox version that wrote it. In an object file they sit beside the other fields, so builds from before this change still read the file. `alt-numbers.json` is an array today and becomes an object. A build from before this change then moves it aside; this is accepted, because ⌥N numbers are only 1 to 9 and come back in one sample.
- A build that finds a newer format refuses to write the file. The console and `matchblox status` say: "numbers.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`." The build does not move the file and does not start again. That store stays off until then, as push does today.
- A build that finds an older format first copies the file to `<name>.v<old format>`. Then it migrates one step at a time, writes the new file and reads it back. The copy stays.
- A file with no format field is format 1. A file that does not parse stays where it is. Its store stays off, and the console names the file with the fix: "chains.json does not parse. Move it away, and matchblox starts it empty."

## Non-goals

- A new match state. Each kind is a kind of "waits for you".
- Migration of the task records that exist now.
- A version on cache files (limits, recommendations, view, doors, codex-seen, last-accounts, update, scan). A build may drop a cache.
- An approve key for a free question.
- Any other idea from DeepSeek Harness.

## Anti-goals (failure even if it works)

- An approval is answered for a menu the owner did not see: a stale notification, a menu that changed, or a pane that now holds another process.
- A notification answer approves a tool call while the phone is locked and in someone else's hand.
- A build moves, overwrites or deletes a state file that a newer build wrote.
- A migration leaves no readable file: the old file is gone and the new one is not written.
- matchblox rewrites the agent's record. It checks it; the agent writes it.
- The row flags a record from before this change as broken.

## Surfaces

- **An agent's tools** — an approval lets an agent run a tool. The harm: a yes reaches a menu the owner did not see. Anti-goal: the first one above. Guard: the `choose` signature check, on every path.
- **Authentication** — a notification answer is a new path from the phone to the host. The harm: an answer from a locked phone, or an answer that is not from the owner's paired phone. Anti-goal: the second one above. Guard: the action needs the unlock, and it travels over the phone's existing paired connection to the host.
- Checked and not touched: money, uploads, webhooks, secrets, CI, personal data.

## Rulings

- 2026-11-30 — One spec and one PR for parts 1, 2 and 3. Ways shown: one spec with three PRs (state files first), one spec with one PR, state files only. — because the owner wants one review and one release. — the owner.
- 2026-11-30 — Only state files that hold data get a version: numbers (push), alt-numbers, starts, state, chains, holds, recover, stoker, used, ships, driven, link. Caches stay as they are. — because losing a cache costs a refetch, and losing these files loses the owner's numbers, chains and holds. — the owner.
- 2026-11-30 — Pocket shows Approve and Reject above the belt, in the belt's design canon, and the notification carries Approve and Decline for the home screen and the lock screen. — because the owner wants one action from wherever the phone is. — the owner.
- 2026-11-30 — Every answer path goes through the `choose` signature check. — because it already refuses a changed menu (`internal/service/choose.go`). — the owner, with the spec.
- 2026-11-30 — Each recommendation under Calls to check is taken, and the chain night rule `never` is cut. — because the owner approved the spec with them. — the owner.
- 2026-11-30: spec approved. Decided by: the owner.
- 2026-11-30 — On a plan, Reject sends Esc. Ways shown: Esc, Approve only, option 3 ("Tell Claude what to change"). — because Claude Code 2.1.332's plan menu has no "No" option, and Esc there prints "Rejected Claude's plan" and leaves the agent in plan mode with an empty prompt (live capture). Esc goes through the same signature check as a digit. — the owner.
- 2026-12-01 — Pocket reopens the console it left from, on its session; Needs you or the hosts screen forgets it. Ways shown: reopen the console, keep the Needs you grouping and filter, both. — because the owner's hand check found that each launch started again from Needs you over every host. This changes the launch rule of the one-screen spec (2026-11-28) for a console left open. — the owner.

## Left to the builder

- How the record check finds sections (a heading match), and how the row shows the flag.
- How matchblox recognises a plan review: from Claude Code's plan menu, with a fixture in `testdata/menus`.
- The shape of the version field and the shared read/write helper for state files.
- How a notification action reaches the host over the paired connection, and how Pocket learns the wait kind from the console.

## Calls to check

- The word limit for a record? Recommendation: 600 words — because the median is 346 (measured) and the limit must flag only the long tail. Cost if wrong: the flag shows on good records, or never.
- The chain night rule `never` from #552? Recommendation: cut it — because the stoker already never types into a waiting session (`internal/service/hands.go:245`), so the rule changes nothing. Cost if wrong: an overnight approval reaches the phone at night; the owner can mute Pocket.
- How long is a notification answer valid? Recommendation: until the menu changes, with no clock — because the signature check already refuses a changed menu. Cost if wrong: an old notification approves the same menu hours later.
- An array or map state file (holds, recover, alt-numbers, starts) cannot take a format field without breaking older builds? Recommendation: it moves to a new name when it gains its format (`holds.json` → `holds.v2.json`). The old file stays as it was, so an older build reads its own last copy and moves nothing aside. Object files keep their name. — because a hold or a recovery must not be lost to a downgrade. Cost if wrong: a downgrade moves holds and recoveries aside.
- Which menus get Approve and Reject? Recommendation: only a menu with a known allow-once option ("Yes" in Claude Code, "Allow once" in opencode) and a known no option. Every other menu gets no keys. — because a guessed option can allow more than one call. Cost if wrong: an agent's approvals need the chat.
- How does a notification answer pass `choose`, which takes console acts only? Recommendation: a new act source for the paired phone. The tap counts as the confirm, and the phone sends the signature it got in the push. — because the check stays the same and only the caller changes. Cost if wrong: a second, weaker answer path.
- Does Request count toward the word limit? Recommendation: no — because the agent may not shorten the owner's words. Cost if wrong: a long launch message flags a good record.
- Where do the switch note (`captureNote`) and a switch's extra text go? Recommendation: under Critical context. Cost if wrong: the next match misses the capture.
- What runs when `state.json`, `used.json` or `link.json` is off? Recommendation: the service runs; only the feature of that file is off, and the console names it. Cost if wrong: one bad file stops the whole service.

## Done when

- [ ] Start a new match. Its `handover.md` has the eight sections. Delete `## Next step` from it. The row shows `record: no Next step`.
- [ ] A match whose record is over the word limit shows the count on its row.
- [ ] A match that asks to run a Bash command shows `waits: approval · Bash`. One console key answers it.
- [ ] In Pocket, the same match shows Approve and Reject above the belt. One tap answers it.
- [ ] The notification for that match carries Approve. On a locked phone, iOS asks for the unlock first. The match runs the command.
- [ ] Change the menu after the notification arrives, then tap Approve. Nothing is typed, and the phone says the question changed.
- [ ] A match in plan mode shows `waits: plan`, with approve and reject keys.
- [ ] Restart the service. The push numbers and the ⌥N numbers keep their values, and no file moves aside.
- [ ] Write `numbers.json` with a version higher than the build knows. Start the build. The file is unchanged, and the console says which build wrote it and how to go back.
- [ ] Start this build on a `chains.json` with no version. The chains are all there, and the file now has a version.
- [ ] In Pocket, open a session's console, then quit and relaunch Pocket. The same console opens, on that session, and `‹` goes to Needs you.
- [ ] Tap a notification for a session. That session opens, and no other.

## Cold read

Cold read: 2026-11-30, 1 fresh reader(s). Blocker 1, major 9, nit 6. Fixed 15, contested 0, for the person 0, declined 1. Second read: 15 left.

- Declined (nit): the iPhone done-when lines run only by hand on a paired, locked phone. They stay; the plan names the hand check.
- Second read, left for the person: the array and map file shapes (blocker), the menus that get keys, the notification path through `choose`, Request and the word limit, the switch note, a store that is off; these are under Calls to check. Also: the 600-word limit is still a call, and #553 must merge first. Nits: the done-when steps that end a turn, the key names, `.v<old>` overwrite, agents without hooks, and an agent that deletes `Form: 2`.
