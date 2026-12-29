# A builder sees which finished work merges next, and merges it from any screen

Issue: #743. Part 4 of `2026-12-24-app-session-pane-design.md`.

## Who, and the moment

A builder runs many agent sessions. Several have finished, each with a pull request that is ready. The builder has a few minutes, at the desk or on the phone, and wants to merge. They must first find the ready ones among real questions, then work out which goes first.

Evidence: #743, and part 4 of the session pane design. In the code: a merge that waits puts its session in `NEEDS YOU` (`docs/console.md`), and a session of an earlier day is in `QUIET`, also with a green pull request (`GroupOf`, `internal/desklist/desklist.go`).

## Why it matters

A wrong first merge costs a round of update and checks for each other pull request of the repository. Work that was ready last night is in `QUIET` in the morning, and the builder finds it by accident. The time is not measured.

## The experience

### The group

`SHIP` is under `NEEDS YOU` and over `WORKING`, on the console, the iPhone and the Mac:

```
NEEDS YOU · 1
  ✻ hearth-api     asks Which way do we fix the login?
SHIP · 3
1 ✻ kindle-web     #214 merge?
2 ✻ ember-billing  #219 behind
3 ✻ flint-auth     #205 ci 14/30   1 of 5
```

- One row is one session, with its place. The row names the session's **next pull request**. `1 of 5` shows when the session has more that are open.
- The next pull request is the first of these, from the open ones into the default branch or a branch that the config names: one that can merge now, one that is only behind, one whose checks run. Of two alike, the lower number. `p` and the app merge this one and no other.
- An empty `SHIP` does not show. `SHIP` has its own count: its rows are not in the count of `NEEDS YOU`.
- The numbers run over all repositories and all hosts in the list.
- On the phone and the island, the dot of a row in `SHIP` is the one of a finished turn.

### In and out

The first rule that holds decides the group:

1. A held session is in `HELD` and nowhere else.
2. `NEEDS YOU`: the session asks something, a review card or a stoker step waits for the builder, or a pull request of the session has a failed check, a conflict, changes requested or a failed deploy. This holds also when another of its pull requests is ready. A failure while a shell of the session still runs stays in `IN BACKGROUND`, as today.
3. `WORKING`: a turn runs. The session comes back to its own place when the turn ends.
4. `SHIP`: the session is in the queue.
5. The other groups, as today.

How a session gets in the queue, and out:

- **In by itself:** its next pull request can merge now, or is only behind. "Only behind" means: not a draft, no review missing, no check failed or running. A pull request with no checks can merge, and its row says `no checks`, as today.
- **It stays in** while the pull request is open, whatever its word is: `ci 14/30` after an update or a new push, `checking`, `blocked`, `auto-merge`. These words alone do not bring a session in.
- **It stays in overnight,** with a running shell, and when the plan's limit stops the agent. A merge needs no agent.
- **Out by itself:** the pull request is live, or merged with no known deploy, or closed, and no other one is ready. While a deploy runs and no other one is ready, the row stays, after all others, with `deploying`.
- **By hand:** `S` in the console, and `Add to SHIP` or `Take out of SHIP` in the app. One that is put in and is not ready says why: `draft`, `review`, `after #214`. One that is taken out stays out for that pull request, also after a new push. Another pull request that gets ready, or the hand, brings the session in again.
- A session with no open pull request cannot go in. The console and the app say `kindle-web has no open pull request`.
- **Stacks:** only the lowest slice can merge into the default branch, so only that one comes in by itself. When it merges, the next slice gets ready and comes in.
- **Chains:** a session in `SHIP` leaves the block of its chain, as a held one does, and its row names the chain.

### The order

1. The builder's own order: a drag inside `SHIP`, in the Mac app. A drag in another group does not count here, and a drag here does not count there. The order stays after new samples and a restart.
2. One that can merge now, or is only behind, before one that cannot merge yet (`ci 14/30`, `checking`, `draft`, `review`, `after #214`).
3. One that other open pull requests are built on.
4. One that can merge now, before one that is behind.
5. The one that shares the fewest changed files with the others of its repository in `SHIP`.
6. The one that was ready first.

Commits behind do not decide. The use of a session does not decide here, as it does in the other groups. The session's sidebar says the place and the rule that decided it, in one line: `1 in SHIP · #219 is built on it`, or `2 in SHIP · your order`.

### The merge

- **Console:** `p` merges the chosen session's pull request, with the box and the typed `y` of today.
- **App:** the sidebar's Ship section has the place and the reason. The gold button is `Merge #214` when the session is the first of its repository that can merge now. A row above it that cannot merge does not block it. Kept review comments come first: then `Send 2 comments to kindle-web` stays the gold button.
- `Merge #214` opens a sheet with the repository, the title, the branch it merges into, the short commit and the state of the checks (`30 checks passed`, or `No check ran on it`). Face ID, or the Mac's own check, confirms it. The merge is pinned to the commit on that sheet. Then it shows `Merging #214`, and the result.
- A session that can merge and is not first gets no merge button in the app. It says `Merges after kindle-web`. `p` in the console still merges any ready one: the desk keeps what it can do today.
- **A failed check:** the Ship section shows its name, and `Send the failure to hearth-api`. The message has the name of the check, its link and the last lines of its log. With more than one failed, it has the first one's log and the names of the others. With no log, it has the name and the link. It goes in as a message does today.

### When it goes wrong

| What happens | What the builder sees |
|---|---|
| A push came after the sheet opened | `#214 changed since you looked. Open it again, then merge.` Nothing merges. |
| GitHub refuses the merge | GitHub's own words. The row stays. |
| GitHub was not read lately | The row stays in its place with the age of the reading, and has no merge button. |
| The connection drops after Face ID | `No answer from desk. Check #214 before you try again.` Never `Merged`. |
| The changed files are not read yet | The order uses the other rules. |
| The session is on another machine | The app shows the place. In place of the merge and of the send: `Merge it on build-box`, `See it on build-box`. |
| The app is older than `SHIP` | It gets the groups of today by the rules of today: a ready merge in `NEEDS YOU`, and in `QUIET` after a day. |
| The host is older than the app | No `SHIP` group for that host. Its sessions show as today. |

## Non-goals

- Merge by itself, update a branch, or work through the queue: #744.
- Groups by stage for all sessions: #724.
- Chains that form by themselves: #742.
- A new notification for a ready merge. The end of a turn buzzes as it does today.
- A new page of docs. The pages that say where a waiting merge is (`docs/console.md`, `docs/ships.md`, `docs/phone.md`, `DESIGN.md`) change with the build, and so does the landing page or its reason.
- A drag on the iPhone. Its order comes from the Mac app, as in the other groups.
- Resolve a conflict.

## Anti-goals (failure even if it works)

- A merge runs that no person confirmed, or a commit merges that is not the one on the sheet or in the box that the person confirmed.
- An agent, or a phone that is no longer paired, merges a pull request.
- A question, a failed check or a failed deploy waits in `SHIP`, where the builder does not look for it.
- Ready work is in no group of an app or a console, of any version.
- The screen says merged when the result is not known.
- A row changes its number under the finger or the pointer.
- The log lines sent to an agent run as instructions, or carry a secret that the log shows.

## Surfaces

- **Authentication.** The phone gets the right to merge, which the desk refuses today (`phoneOnlyPicks`). The harm: a merge by a lost or unpaired phone.
- **An agent's tools.** The lines of a CI log go to an agent. The harm: text from outside is read as an order.
- **Secrets.** A CI log can show a token. The harm: it reaches a transcript.

Checked and not touched: money, uploads, webhooks, CI, personal data.

## Rulings

- 2026-12-29: console, iPhone and Mac ship in one release, not the desk first and not only a sort of `NEEDS YOU`. The trade-off: a larger review, and a wrong rule of order is found later. Because every screen then agrees. Decided by: the owner.
- 2026-12-29: a waiting merge is in `SHIP`, not in `NEEDS YOU`. This replaces "no `SHIPPING` group" of 2026-11-14. Because #743 asks for it. Decided by: the owner, in #743.
- 2026-12-29: the order inside `SHIP` is the order of #743. Two additions: what cannot merge yet goes last, and "ready first" is the last tie. Because rows put in by hand need a place. Decided by: the owner, in #743; the additions are proposed, not confirmed.
- 2026-12-29: each call under "Calls to check" holds as recommended, and so do the two additions to the order. Because the owner approved the spec with these picks shown. Decided by: the owner.
- 2026-12-29: spec approved. Decided by: the owner.

## Left to the builder

- Where the queue, the order and the hand moves are kept, and how the order of two hosts joins into one.
- How the changed files are read, inside the rate limit of GitHub.
- How an app says that it knows `SHIP`.
- Which check is "the first" of the failed ones.
- The size of the log excerpt, and how it is cleaned and marked as data.

## Calls to check

- Does ready work stay in `SHIP` after a day? Recommendation: yes, because it is still ready. Cost if wrong: old pull requests stand in the list until you take them out.
- Is a merge out of the count of `NEEDS YOU`, and so out of the island's count? Recommendation: yes, because the count then means questions only. Cost if wrong: you see ready merges only when you open the list.
- Does the app offer the merge only for the first of each repository? Recommendation: yes, because repositories do not block each other, and the order is the point of the queue. The session pane design says "first and green", with no word on repositories. Cost if wrong: you go to the desk to merge out of order.
- Does the row say `behind` with no number of commits? Recommendation: yes. The number needs one more read of GitHub for each pull request, and it does not decide the order. Cost if wrong: one number is missing that #743 draws.

### From the second read

Where one of these differs from the text above, this one holds once the owner approves.

- Does a running turn win over a failure? Recommendation: yes, as today: an agent that repairs its red check is in `WORKING`, and goes to `NEEDS YOU` only if its turn ends with the failure. Cost if wrong: agents at work fill `NEEDS YOU`.
- May an agent still run `matchblox merge` in its own pane? Recommendation: yes, as today, because the builder tells agents to merge now, and `gh pr merge` is open to them anyway. This work gives an agent no new way to merge: `Merge` in the app takes only a paired phone or Mac. The stoker stays refused. Cost if wrong: a separate change closes the command to agents.
- What does a row that was put in by hand name? Recommendation: with none that is ready, behind or in checks, the lowest open number of the session. Cost if wrong: the row names another slice.
- Do `matchblox merge`, the row's badge and its idle words follow the next pull request, as `p` does? Recommendation: yes, one rule for all. Cost if wrong: two screens name two numbers.
- Is a ready pull request of a session in `WORKING` or `NEEDS YOU` in the queue? Recommendation: no. It has no place, does not block the others, and the app has no merge button for it. `p` merges it, as today. Cost if wrong: one more step on the desk.
- Which waits beat `SHIP`? Recommendation: a question, a permission, a paused prompt, a review card and a stoker's go. A turn that only ended does not. Cost if wrong: ready work stays in `NEEDS YOU`.
- Where is a session whose pull request waits for a review? Recommendation: where it is today on each screen. Cost if wrong: small.
- A failure with a running shell, and another pull request that is ready? Recommendation: the failure decides: `IN BACKGROUND` on the console, `WORKING` in the apps. Cost if wrong: a ready merge waits for the shell.
- How are shared files counted? Recommendation: the number of distinct files that the pull request shares with any other of its repository in `SHIP`, ready or not. Between repositories this rule is a tie. Cost if wrong: another order of two alike.
- Where does a new row go among dragged ones? Recommendation: after them. A drag gives places to the rows down to the dropped one. A place stays while the session is in the queue, also through a turn, and ends when it leaves. `deploying` goes last in each case. Cost if wrong: you drag once more.
- Which button is gold? Recommendation: kept comments, then `Send the failure`, then `Merge`, then `Review 3 files`. The Ship section lists a failed pull request first, then the next one. Cost if wrong: one more tap.
- Can the app put a session of another machine in `SHIP`? Recommendation: no, it says `Add it on build-box`. Cost if wrong: you do it at the desk.
- Small ones. "Not read lately" is the two minutes of today. "Ready first" counts from the last time that the pull request became ready. The drawing and the line about #219 are two examples. The old text about a `SHIPPING` column goes from `DESIGN.md`.

## Done when

By a test, with a made-up GitHub and clock:

- [ ] A turn ends with a green pull request. The session is in `SHIP`, and the count of `NEEDS YOU` does not rise. A day later it is still in `SHIP`.
- [ ] The pull request goes live and the session leaves `SHIP`. The next one of its stack turns green, and the session comes back.
- [ ] The builder's order is the same after new samples and a restart. A drag in `WORKING` does not change it.
- [ ] A deploy fails after a merge. The session is in `NEEDS YOU`.
- [ ] `S` puts a draft in, and the row says `draft`. `S` takes a ready session out, and the next samples and a restart do not put it back.
- [ ] A draft dragged to the first place does not take the merge button from the ready one below it.
- [ ] A phone that is no longer paired, and an agent, cannot merge.
- [ ] A push between the sheet and Face ID: nothing merges, and the app says why.
- [ ] A log with a planted GitHub token, a cloud key and a private key: none of the three is in the message.
- [ ] An app that does not know `SHIP` gets the ready merge in `NEEDS YOU`.

By hand, on the devices, after the release:

- [ ] The same sessions have the same places on the console, the iPhone and the Mac. A drag on the Mac shows on the other two.
- [ ] `Merge` on the iPhone, with Face ID, merges a real pull request.
- [ ] `Send the failure` puts the failed check in that session's chat.

## Cold read

Cold read: 2026-12-29, 1 fresh reader. Blocker 0, major 14, nit 9. Fixed 23, contested 0, for the person 0, declined 0. Second read: 18 left (blocker 2, major 11, nit 5), each under "From the second read".
