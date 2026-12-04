# Review records belong to the service (#604, part 2)

Approval: yes, 2026-12-04, with the rulings below. Owner, 2026-12-04: "lets also not lock ourselves making everything wait for a review, review is mostly done on a PR not on every commit".

## The person and the moment

The owner runs several agents and sees each held push on the desk or the phone. A review card must sit on the session that pushed it, and a push the owner did not review must never look reviewed.

## The problem (review rounds 3 and 4, 2026-12-04)

- The pre-push hook runs as the agent. It writes the pass record (`cmd/matchblox/prepush.go:195`) and the push record (`pushes%.json`) itself. An agent can write either file directly:
  - A forged pass hides a push from the owner: the scan reads it as reviewed (`internal/service/reviews.go:694`).
  - A forged push record moves another session's card to the agent's pane.
- Ownership still misses everyday cases:
  - A desk act on a session with no card fails.
  - A live session in a checkout gets a "no session" row.
  - A held push of a branch that is not checked out loses its card.
  - A rule proposal can come from a stale worktree.
  - A tie can go to an ownerless worktree.
  - A reused pid can move a card.

## The owner's ruling (2026-12-04)

Review happens at the PR, not at each push.
- A push to a work branch never waits. Its card says "ready for review" and does not block anything.
- Only a change that lands on the default branch can wait: a push or a merge to it, or a rewrite of it.
- One review covers the branch against its base, the way a PR does. It is approved once per head and updated by each push. An approval stays valid while later pushes add no new file.
- The stop levels (`sensitive`, `careful`, `every`) gate only changes that land on the default branch (owner, 2026-12-04). Work branches never wait at any level.

## The design

1. **The hook asks; the service decides and records.**
   - The hook sends one `push:` act over the service socket with the refs and the checkout.
   - The service reads the caller's pid from the kernel (`SO_PEERCRED` / `LOCAL_PEERPID`, already in `internal/transport`). It walks that pid's ancestry itself, with each pid's start time, to a sampled pane. Nothing the agent sends names the pane.
   - The service judges the push, writes the pass or the hold, and records the owner.
   - The hook only prints the answer.
2. **Only the service writes pass and push records.** It keeps them in its own state folder, outside every reviews root the agent is given. Each record carries an HMAC with a key the service holds:
   - The key is made at first start, 0600, and kept outside the reviews root.
   - The scan ignores a record whose HMAC is wrong, and logs it once.
   - Old unsigned passes are migrated once, at upgrade.
3. **No service:**
   - A work-branch push goes, and the scan shows it later as ready for review.
   - Only a push to the default branch waits, with "push waits: matchblox is not running · start it, then push again".
4. **Ownership rules, in order:**
   1. The pane whose process pushed this head.
   2. The pane that pushed this branch from this checkout.
   3. A live session whose start folder or newest push is in this checkout. On a tie, the one that pushed there last.
   4. Else a "no session" row with its full path. It is not counted in NEEDS YOU, and it shows no dead key hint.
5. **Desk and phone read the card.** Every act takes the folder and branch from the card, including on a session with no card, where the service gives the folder. A held push of a branch that is not checked out gets a card from the recorded head. Reading it uses `refs/heads/<branch>` and never the checkout's HEAD.
6. **Rule proposals come from a checkout with a live owner.**

## Non-goals

- Tamper-proofing against an unsandboxed agent that runs as the same user. It can read the key file, or push with `--no-verify`. The design stops forged records from sandboxed agents and from accidents. It also makes a forgery take deliberate work, never a stray write.
- A separate OS user for the service.

## Done when

- An agent that writes a pass file or a push record directly gets no pass and no card. The tests forge both.
- Each of these has a test, end to end through the service: two sessions in one checkout, worktrees, a subfolder start, a branch that is not checked out, a sandbox in its own pid namespace, a reused pid, a closed pane, a tmux restart, the service down, and an upgrade from v0.74.
- Review round 5 finds no Critical or Important issue.

## Rulings

- 2026-12-04: spec approved. Decided by: owner.
