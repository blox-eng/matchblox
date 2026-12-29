# Ships

A ship is a pull request one of your sessions drives. matchblox follows
each one from open to live, and puts it on the row of the session that
drives it. So the list shows which PR runs, which waits for your merge
and which is stuck, and why.

## Which pull requests

A session drives a pull request when its own transcript shows it, the
strongest first:

1. it created it (`gh pr create` and the PR's URL);
2. it pushed its branch, and an open PR has that branch as its head;
3. it acted on it with `gh pr merge`, `checks`, `view`, `edit`, `ready` or
   `comment`, naming it by number or by URL.

A PR named only in what an agent wrote does not count, and neither does a
PR's URL anywhere else in a command: in `curl`, `echo`, `gh api`, a
commit message or a PR's body it is a mention. The open PR of a
session's worktree counts too. Each transcript is read whole once, then
only what it adds.

## Which session owns it

A ship names the session that owns it now. Matchblox finds the owner
again on every sample, and never keeps a pane or a name:

1. a session in a worktree on the PR's head branch owns it, if the PR is
   open and its head is a branch of the repository itself: a fork's
   branch of the same name is another branch;
2. else the session with the strongest, then the newest evidence owns it,
   if it still runs;
3. else no session owns it.

So a session that moves to a new pane, resumes or changes branch takes its
ships along. A pane that another session takes over takes none of them.
`matchblox ships --json` gives the owner in `session`: its `name`, `pane`,
`session_id` and `since`, when it became the owner. A ship that no session
owns has no `name`, `pane` or `session_id`, and `since` says since when.
A ship that no session owns has no row in the console's list, and it
does not count as needing you. A ship that a session owns is the badge
on the row of that session. Message the owner by its name, never by its
pane.

A Claude Code `/clear` starts a new session id. A ship that the old id
found goes to the new one when it sits on the PR's branch, else it has no
session.

## The track

```
 #4551 Rate limits on the public API     4m
   ●━◉┄○┄○┄○  CI · 6 of 9 jobs
```

The five stages are `open → ci → green → merged → live`. A done stage is
`●`, the current one `◉`: `warn` while it runs on its own, the accent when
it waits for your merge, and `✕` in `neg` when it is stuck. The note says the
state in words:

| Note | It means |
|---|---|
| `CI · 6 of 9 jobs · 12m` | The checks run, for 12 minutes so far. |
| `CI failed · <job>` | A check failed. |
| `conflicts with main`, `behind main` | It cannot merge as it is. |
| `draft` | It is a draft. |
| `waits for review`, `changes requested` | A review holds it. |
| `waits for a required check` | Its checks passed, but a branch rule still blocks the merge. |
| `checking mergeability` | GitHub has not worked out yet whether it merges. |
| `green · waits for your merge` | Every check passed: `p` merges it. |
| `no checks · waits for your merge` | It can merge, but no check ran on it. It never says green: nothing tested it. `p` merges it. |
| `auto-merge on` | It merges by itself. |
| `merged · deploying · 2h` | Merged, and a run on the merge commit has been going for 2 hours. |
| `merged · deploy queued · 1h` | Merged, and the runs on the merge commit have waited an hour to start. |
| `live` | Every run on the merge commit finished, none failed, and one of them deploys. |
| `merged` | The same, but matchblox knows no run that deploys. |
| `state unknown · <why>` | GitHub could not be read, or not lately. Nothing is guessed. |

A failed, cancelled or skipped run counts when a newer run of the same
workflow on the default branch passed: the default branch is healthy, and a
newer deploy carried the change. A ship that
is live or merged for good leaves the list at the end of that day.

A run deploys when the name of its workflow says so: `deploy`, `release` or
`publish`. To count only the workflows that deploy a repository, name them in
the [config](config.md):

```toml
[ships.deploy]
"owner/name" = ["Release"]
```

## In the list

A row shows its session's leading ship at the right, in a word or two, and
how many more the session drives: `#4551 ci failed +4`. The leading ship is
the one that most needs you: stuck, then waiting for your merge, in flight,
merged, live. `→` opens the row, with each ship on its track.

| Word | It means |
|---|---|
| `draft`, `open` | It is a draft, or no check has started yet. |
| `ci 6/9`, `ci failed` | 6 of 9 checks finished, or one failed. |
| `no checks` | It can merge, and nothing tested it. |
| `after #4551` | It merges into the branch of #4551, so it waits for that one. `p` does not merge it. |
| `other base` | It merges into a branch that is not the default one. `p` does not merge it, unless the config names that branch. |
| `retarget` | The pull request it is built on merged or closed, and its branch stayed. Change its base first: a merge would not reach the default branch. |
| `conflicts`, `behind`, `changes`, `blocked` | It does not merge as it is. |
| `review`, `merge?` | It waits for a review, or for your merge. |
| `checking`, `auto-merge` | GitHub works out if it merges, or merges it by itself. |
| `deploying`, `no deploy` | Merged, and its runs have not finished, or one failed. |
| `merged`, `live` | Merged and done, or merged and deployed. |
| `ci 6/9 · 6m old` | GitHub did not answer for 6 minutes. This is what it said last. A narrow row says `ci 6/9 6m`. |

matchblox offers a merge only into the default branch. To allow another, name
it in the [config](config.md):

```toml
[ships.targets]
"owner/name" = ["develop"]
```

A ship that is stuck while its session does not work and left no shell
running puts the session in `NEEDS YOU`. One that is ready to merge puts it
in `SHIP`. See [The list](console.md#the-list).

## The merge queue

`SHIP` is the group of the work that waits to merge, in the order it merges:

```
SHIP · 3
1 ✻ kindle-web     #214 merge?
2 ✻ ember-billing  #219 behind
3 ✻ flint-auth     #205 ci 14/30   1 of 5
```

A row is one session, and names its **next pull request**: one that can
merge now, else one that is only behind, else one whose checks run. Of two
alike, the lower number goes first. `1 of 5` says that five are open.
In the console, the session's own number stays at the left of its turn:
`⌥1` … `⌥9` go to that one. A narrow list leaves out `1 of 5`, and the
opened row says it.

- **In by itself:** the next pull request can merge now, or is only behind.
- **It stays** while the pull request is open, also overnight, during new
  checks and when the plan's limit stops the agent. A merge needs no agent.
- **Out by itself:** the pull request is live, merged with no deploy that
  matchblox knows, or closed, and no other is ready. While a deploy runs, the
  row stays last, with `deploying`.
- **By hand:** `S` in the list, or `Add to SHIP` and `Take out of SHIP` in the
  app. A row that you put in and that is not ready says why: `draft`,
  `review`, `after #214`. One that you take out stays out for each pull
  request that was ready then, also after a push: one that gets ready later
  brings it in again. A session with no open pull request cannot go in.
- **A stack** comes in from the bottom. The next slice comes in when the one
  under it merges.

The first rule that tells two rows apart decides their order:

1. your own order: a drag inside `SHIP` in the Mac app;
2. one that can merge, or is only behind, before one that cannot merge yet;
3. one that other open pull requests are built on;
4. one that can merge now, before one that is behind;
5. the one that shares the fewest changed files with the others of its
   repository in `SHIP`;
6. the one that was ready first.

The sidebar of the session in the app says its place and the rule that
decided it, such as `2 in SHIP · your order`. A merge from the app is in
[The session's sidebar](phone.md#the-sessions-sidebar).

| Key | What it does |
|---|---|
| `p` | In the list, merges the chosen session's next pull request when it waits for your merge, whatever its place in `SHIP`: a box shows `gh pr merge <n> --squash --match-head-commit <sha>` (the repository's merge method, pinned to the commit that was read), and a typed `y` runs it. It is offered only on a read from the last two minutes. On any other session it says `no ship of <name> waits for a merge`. |
| `S` | In the list, puts the chosen session in `SHIP`, or takes it out. |
| `Ctrl+O` | Goes into the pane of the session that drives the ship, to tell it what to do. |

`matchblox merge <who>` is the CLI twin of `p`: it merges the same pull
request of the session, with the same merge words, and it refuses with the same
words (`no ship of <name> waits for a merge`).

`x` kills the match. It never merges. The session's menu (`m`) copies the
link of the pull request.

## Reading GitHub

The service reads GitHub with `gh`, one query per repository a minute, and
only while a ship is in flight. It shares GitHub's rate limit with every
agent on the machine: when less than a tenth is left it stops until the
limit resets, and a notice says until when. Without `gh`, or with `gh` not
signed in, the ships still list, with `state unknown · gh not signed in`,
and the notice says `run gh auth login`. A `gh` with an invalid token
counts as not signed in: GitHub then refuses it with the small limit of a
signed-out address, and matchblox does not take that for the rate limit.
A repository that cannot be read is asked again after a minute, then less
and less often, up to every 30 minutes; a PR that was never read leaves
the list after a day.

What the service found, and how far it read each transcript, is kept in
`~/.local/state/matchblox/ships.json`, so a restart reads only what is new.
