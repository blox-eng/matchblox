# Review before the push

An agent's push that touches CI, sign-in, secrets or another sensitive
path waits for your read before it leaves your machine; the
[gate](#the-gate) can stop more. You read it file by file, as on a pull
request. You leave a comment on a line,
and the comments go to that agent. Or you say the change is ok, and the
agent pushes.

## The review

`D` on the desk puts the review of the chosen match in the agent seat. It
opens for a session on this machine only. The diff is against the branch
the match started from.

The review shows one file at a time. Its head names the match, the
branch the diff is against, and the files with their `+n −n`; above the
diff, the file's name, its `+n −n` and its place, such as `2/9`.

A large diff opens on the file list instead, and reads each file when it
opens. Each file shows `+n −n`, a bar of what it adds and takes away, and
a mark: `○` not read yet, `✓` read, `✎` has a comment. The commits follow
the files. `⏎` opens the chosen file; `f` goes back to the list.

The diff has two line numbers, added rows and removed rows in their own
colours, the changed words marked inside a row. A long run of
unchanged lines folds to `⋯ 23 unchanged lines`. Text from the diff
shows as text: an escape sequence in a file never moves your terminal.

The keys are on the [keys page](keys.md#the-review). In short: `]` and
`[` go from file to file, `n` and `p` from hunk to hunk, `c` comments the
line, and `⏎` sends the comments. `y` says the head is ok to push.

### Comments

`c` opens a comment on the chosen line. `⏎` adds it. A comment left
empty takes the line's comment away. With no comment open, `⏎` sends
every comment to that agent's pane as one message: each comment with its
`file:line` and the line of code. Nothing goes to any other pane.

matchblox keeps each comment you add, sent or not, so `esc` leaves the
review and the comments wait for your return. When a comment could not
be kept, `esc` asks first: `leave 1 comment that was not saved? type
yes`. When the
agent commits again, the card comes back for the new head, and the
comments you sent show under `sent at 3f9a2c1`.

### Ok to push

`y` with no comment approves this head. The agent's pane gets one line:
`review ok · push 3f9a2c1`. The agent then pushes that head. A new
commit asks for a review again.

`y` with comments asks `discard 2 comments and push? type yes` first.

## When a push waits

matchblox holds the `git push` of an agent that runs in a match. When
the gate says the change needs your read, the push fails with:

```
push waits: review waits in NEEDS YOU · why: ci, auth · head 3f9a2c1
```

The agent stops and waits for the `review ok` line. The match shows in
`NEEDS YOU`, parked or not, and the header counts it:

```
ux-pass  review waits · 3 commits · 4 files +212 −38
why  ci .github/workflows/test.yml
```

Your own push never waits. The hold acts only on a push from inside a
match. A `git push` from your own terminal, in the same repository, goes
out as before. The repository's own `pre-push` hook still runs first, and
still fails the push when it fails.

A push that trips nothing goes out, and nothing shows.

When matchblox cannot set up the hold for a match, the match's row says
why, such as `push not held · hooks not written: …`, and its pushes go
out unread.

## The gate

Set the gate in `config.toml`, under `[review]`. The default is
`sensitive`.

```toml
[review]
gate = "sensitive"            # off | sensitive | careful | every

[review.repos."acme/shop"]
gate = "careful"              # this repository's own gate
```

A repository is `owner/name`, from its `origin` remote. Each stop holds
what the stop before it holds, and more:

| A push waits when it… | `why` | `off` | `sensitive` | `careful` | `every` |
|---|---|---|---|---|---|
| changes a path in `[review.surfaces]` | the surface's label | | ● | ● | ● |
| deletes a test file | `tests` | | ● | ● | ● |
| rewrites pushed history (a force push) | `history` | | ● | ● | ● |
| changes a path you commented on in this repository's last 5 reviews | `yours` | | | ● | ● |
| changes over 300 lines, added and removed | `size` | | | ● | ● |
| goes to the default branch | `default-branch` | | | ● | ● |
| does anything | `every` | | | | ● |

A push with no new commit and no changed file has nothing to read. It
waits only when it rewrites pushed history, and then its card says what it
drops: `review waits · rewrites history · drops 2 commits`.

A test file is `*_test.*`, `*.test.*`, `*.spec.*`, or a file under
`test/` or `tests/`.

### Surfaces

A surface is a label and its path globs. These are the defaults:

```toml
[review.surfaces]
auth          = ["**/auth/**", "**/login/**", "**/session*", "**/session*/**"]
money         = ["**/billing/**", "**/payment*/**"]
uploads       = ["**/upload*/**"]
webhooks      = ["**/webhook*/**"]
secrets       = ["**/.env*", "**/*secret*", "**/*secret*/**", "**/*.pem", "**/*.key"]
ci            = [".github/workflows/**", ".gitlab-ci.yml", ".circleci/**"]
agent-tools   = ["**/.claude/**", "AGENTS.md", "CLAUDE.md", "**/hooks/**"]
personal-data = ["**/users/**", "**/people/**"]
migrations    = ["**/migrations/**", "**/*.sql"]
lockfiles     = ["go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock"]
```

A label you set replaces that label's globs. The other labels keep their
defaults.

## Pushed without review

A push can go around the hold: `git push --no-verify`, or a push from
outside matchblox. The scan looks at each match's remote branch every few
seconds. When it finds a head that the gate would hold and that nobody
approved, `NEEDS YOU` shows:

```
ux-pass  pushed without review · D review it now · head 3f9a2c1
```

The change is already out. `D` opens it: read it, and send comments for
a fix, or `y` to approve the head. The card then leaves.

## Which session gets the card

A review belongs to the session that pushed it, in the checkout it pushed
from. Each push the hold judges, whether it waits or goes, notes the
hook's own process line (its process, its parent, and so on up), its
checkout (a git worktree counts as its own), the branch and the head.
matchblox gives the card for that checkout and branch to the session
whose tmux pane runs that process line, and `D` opens that checkout. It
never takes the pane from the agent's environment, which the agent can
set. A pane owns only the review of the checkout it pushed from last, and
never a push from before its tmux server started.

Two agents started in one folder that each push from a worktree of their
own each get only their own card, and a head pushed without review,
which every worktree of the repository sees, shows once: in the
checkout it was pushed from. Two agents that share one checkout each
get the card of the head they pushed. A card of a branch its checkout is
no longer on does not open another branch's diff: it says
`the review is of <branch>, and <folder> is on <other> · check out <branch> there to review it`.

When no noted push names a live session (the pane closed, the push came
from a plain shell, a sandbox kept the hook from writing its note, or the
agent pushed with `--no-verify`), the card goes to a live session that
started in that checkout or a folder below it: the one whose pane pushed
there last, else the first. It shows on that session's row and on the
phone, and `D` opens it.

A hook that cannot write its note says so in one line,
`matchblox: this push is not noted (…)`, and names the folder to let the
agent write. The push is decided as any other.

Only when no live session is in that checkout does matchblox show the
review under a `no session · <folder>` row in `NEEDS YOU`, with the line
`start a session in <folder> to review it`. That row sends no phone card
and counts in no `need you` number: nothing can act on it until a session
starts there. The note of a checkout that was deleted is forgotten, and
so is a note 14 days old whose pane has closed.

## The review cannot read

When matchblox cannot read a match's change, the card says so, with the
reason:

```
ux-pass  the review cannot read · config.toml does not parse: …
```

Fix what the reason names: a `config.toml` that does not parse, a
checkout git cannot read, a remote with no default branch. The next scan
reads it again. Until then the card stays in `NEEDS YOU`.

## Rules from your comments

When you write the same kind of comment again and again, matchblox
proposes a rule for it. `NEEDS YOU` shows the rule, the comments it comes
from, and where it can live: 1 a line in `AGENTS.md`, 2 a guard (a
lint rule or a test), 3 a gate trigger. `y` starts a match on its own
`rule/…` branch that puts the rule in place, and that branch comes back
to you as a review. `n` drops the proposal. Nothing changes without
your `y`.

A model reads your comments to find the repeats. After you send a
review, matchblox runs the first agent CLI in `agents` that can answer
without a session (today `claude`), once, with every tool off:

- **What is sent:** the text of the last 30 comments you sent on that
  repository, each with its file path, and the rules already proposed
  or decided there. No code, no diff, no repository name, nothing else.
- **When:** after a send, at most once per repository every 10 minutes.
  A call has 60 seconds.
- **What comes back:** a rule is kept only when it cites 3 of your
  comments or more, from 2 reviews or more, and is one sentence of 120
  characters or fewer. A call that fails is written to the service's
  log with the reason, shows nothing, and runs again on your next send.

To turn it off:

```toml
[review]
learn = "off"                 # auto (the default) | off
```

With `off`, matchblox sends your comments nowhere.

## What the gate is for

The gate guards against honest mistakes. It stops a careless push, and it
makes every skip visible. It is not a lock against an agent that sets out
to get around it. An agent runs as you, with a shell and your
credentials, and can always push past a check on your own machine. Each
review aims to make the next agent's work on the repository better.

## Limits

- A tag pushed with `--no-verify` is not seen by the scan. The scan reads
  branches only. The hold still asks about a tag pushed the normal way.
- `D` and `y` reach this machine's matches only. A match on another host
  is reviewed from a console on that host.
