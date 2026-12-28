# Review before the push

You review an agent's work where a team does: at the pull request. A
branch the agent pushes gets one card, `ready for review`, and waits for
nothing. Only a change that lands on the default branch can wait for
your read before it leaves your machine: a push to it, or a rewrite of
it, that touches CI, sign-in, secrets or another sensitive path; the
[gate](#the-gate) can stop more. You read the change file by file. You
leave a comment on a line, and the comments go to that agent. Or you say
the change is ok.

## The review

`D` on the desk puts the review of the chosen match in the agent seat. It
opens for a session on this machine, or on a peer: a peer's checkout is
read on that host, by matchblox there, over ssh. A card's diff is
exactly from the base its judgment measured, what the remote had (see
[pushed without review](#pushed-without-review)), to its head; the phone
shows the same. A session with no card diffs against the branch it
started from.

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
empty takes the line's comment away. On the phone, a comment can cover
lines: while a new comment is empty, tap a second line of the hunk, on
the same side. The comment goes on the lines between, as `a.go:12-15`;
a tap on the first line again makes it one line. A tap on any line of a
kept range opens it, and so does a tap on a line that has a comment: a
range never takes the place of one. A range covers 500 lines at most. The
console sends a range from the phone with all its lines. A host older than the app keeps one line a comment,
so there the second tap opens that line's comment. With no comment open, `⏎` sends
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
`review ok · push 3f9a2c1`, or `review ok · 3f9a2c1` when the branch is
pushed already. A push that waited for the ok then goes.

`y` with comments asks `discard 2 comments and push? type yes` first.

## Ready for review

A work branch is any branch but the remote's default one. A push to it
never waits, at any gate. Once the agent pushed it, its session's row
says:

```
ux-pass  ready for review · 3 commits · 4 files +212 −38
```

A session with several such branches has one line for them all:
`3 branches ready for review`. Each push updates its branch's entry; it
never adds a row.

The card reads the whole branch against the point where it left the
default branch, as its pull request does. It blocks nothing: it is not in
`NEEDS YOU`, counts in no `need you` number and goes to no phone. `D`
opens it; with several, `D` lists the branches and `⏎` opens the chosen
one. While a card of the session waits, the list starts with that card. `y` approves its head. The card then leaves,
and stays away while later pushes change only the files you approved,
also after a rebase or an amend. A push that changes another file brings
it back. The card also leaves once the branch is merged: when the
remote's default branch, as the service last asked it, holds each of its
files as the branch has them (a squash or a rebase merge too), or when
the remote no longer has the branch. The clone needs that commit to
compare: until it fetches, the line says `fetch first`. A branch pushed
to two remotes at one head is one line.

When the review cannot read a work branch, such as one that shares no
history with the default branch, the line says so and stays quiet:
`ready for review · the review cannot read · <reason>`. It is no
`NEEDS YOU` card and goes to no phone.

## When a push waits

matchblox holds the `git push` of an agent that runs in a match, when it
goes to the remote's default branch: a push of `main`, of another branch
onto `main`, a force push that rewrites it, or a delete of it. A tag
never waits. When the gate says the change needs your read, the push
fails with:

```
push waits: review waits in NEEDS YOU · why: ci, auth · head 3f9a2c1
```

The agent stops and waits for the `review ok` line. The match shows in
`NEEDS YOU`, and the header counts it. A held match stays in `HELD`
with its review until you let it go:

```
ux-pass  review waits · 3 commits · 4 files +212 −38
why  ci .github/workflows/test.yml
```

Your own push never waits. The hold acts only on a push from inside a
match. A `git push` from your own terminal, in the same repository, goes
out as before. The repository's own `pre-push` hook still runs first, and
still fails the push when it fails.

A push that trips nothing goes out, and nothing shows. A commit you or
the agent never pushed shows nothing either: the review is at the push.
A held push keeps its card while it is its branch's newest push to that
remote and the remote still has what it had then; a newer push that
goes, or the remote moving on (a merged pull request), clears it. Its
card reads the remote it went to, also one other than `origin`, and a
held delete of the default branch has a card too. `d` in the review of a
held push's card dismisses the card for good; the push still waits for
your `y`.

When matchblox cannot set up the hold for a match, the match's row says
why, such as `push not held · hooks not written: …`, and its pushes go
out unread.

The service judges the push. The agent's hook only asks it, over the
service's socket, and prints the answer. The service reads who pushed
from the kernel, never from what the agent says, and keeps what it lets
go in a signed record of its own (see
[what the gate guards](#what-the-gate-guards)). It answers only a push
from a checkout a session works in, and asks only a remote of that
checkout: a push to another URL waits when it goes to the default
branch, and goes otherwise. It waits at most 10 seconds for a remote's
answer, and judges four pushes at once, at most two of one session's;
past that, a push to the default branch waits with `push waits: matchblox
is judging other pushes · push again in a moment`, and any other push
goes.

### When matchblox is not running

With no service to ask, a push to a work branch goes, and its card shows
once the service runs again. A push or a delete of the default branch
waits; when the remote names no default branch, or cannot be read, that
is `main` and `master`:

```
push waits: matchblox is not running · start it, then push again
```

When the socket is there but the hook cannot connect to it, as in a
sandbox that blocks it, the same pushes wait with:

```
push waits: cannot reach matchblox (a sandbox may block its socket) · start it or allow its socket, then push again
```

## The gate

Set the gate in `config.toml`, under `[review]`. The default is
`sensitive`. The gate acts on what lands on the default branch only:
work branches never wait, at any stop.

```toml
[review]
gate = "sensitive"            # off | sensitive | careful | every

[review.repos."acme/shop"]
gate = "careful"              # this repository's own gate
```

A repository is `owner/name`, from the URL the push goes to, not from
`origin`, which the agent can point elsewhere. Each stop holds what the
stop before it holds, and more:

| A push to the default branch waits when it… | `why` | `off` | `sensitive` | `careful` | `every` |
|---|---|---|---|---|---|
| changes a path in `[review.surfaces]` | the surface's label | | ● | ● | ● |
| deletes a test file | `tests` | | ● | ● | ● |
| rewrites pushed history (a force push) | `history` | | ● | ● | ● |
| changes a path you commented on in this repository's last 5 reviews | `yours` | | | ● | ● |
| changes over 300 lines, added and removed | `size` | | | ● | ● |
| goes to the default branch | `default-branch` | | | ● | ● |
| does anything | `every` | | | | ● |

A push to the default branch with no new commit and no changed file
still meets its stop: at `careful` and `every` it waits for
`default-branch`. When it rewrites pushed history, its card says what it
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
outside matchblox. The service asks each match's remote itself, with its
own `git ls-remote`, at most once every 30 seconds per remote URL, and
keeps the answer. The clone's remote-tracking refs and reflogs, which the
agent writes, decide nothing. It asks every remote the checkout names,
and every one it named in the last 14 days: pointing `origin` elsewhere,
or removing it, does not stop the service asking the remote it knew.
Spellings of one GitHub repository (https, ssh, with or without `.git`,
any case) are one remote; any other URL is itself. When another spelling
answers otherwise than the one the service first knew, or a remote that
answered once stops answering, its default branch shows `the review
cannot read`. When the remote's default branch has a head
that no pass of the hold and no ok of yours covers, and the gate would
hold it, `NEEDS YOU` shows:

```
ux-pass  pushed without review · D review it now · head 3f9a2c1
```

The change is already out. `D` opens it: read it, and send comments for
a fix, or `y` to approve the head. The card then leaves. A work branch
pushed that way shows its `ready for review` card, as any other.

A head that came through a merged pull request into the default branch
was reviewed there, and shows no card. Before a card shows, the service
asks GitHub with `gh api repos/<owner>/<name>/commits/<head>/pulls`, run
as you, from its own records folder, in the background, for at most 10
seconds; meanwhile the card says `checking GitHub…`. It keeps a merged
answer, signed, and measures later pushes from that head. Any other
answer is asked again after a minute, then two, doubling to an hour; a
rate-limit answer waits a quarter of an hour at least. A remote through
a host alias of your ssh config (`gh-work:acme/app`) counts as GitHub when
`ssh -G` resolves the alias to github.com with user `git`. `ssh -G`
connects nowhere, but it runs your config's `Match exec` commands, as a
push to that host does. A `ProxyCommand`, a `core.sshCommand` or a
`url.<base>.insteadOf` can still send git elsewhere: the service asks
GitHub about the host your ssh config names. An alias that cannot be read,
or that reaches another host, says so in the card's note. When it cannot
ask (gh is not installed or not signed in, the remote is not on GitHub,
the API fails), the card shows and its note says why, such as `gh is not
signed in: the pull request was not checked`. Otherwise the remote does not say who pushed: a change
that someone else pushed straight to the default branch shows the same
card when the gate would hold it. The diff is measured from the last head
the hold let go, you approved, or the gate let stand, else from what the
remote had when the service first knew it. A head the clone does not
have shows the card with `fetch to review: this clone lacks 3f9a2c1`,
unless it came through a merged pull request or the gate is off: the
service never fetches into an agent's clone. Once the clone has it, it
is judged as any other, and the gate may clear it. A remote that
does not answer is read from its last answer; one that never answered
shows nothing new, and a held push keeps its card.

`y` binds the remote, the branch, the base the diff was read from and the
head. The same head measured from another base waits again. A dismissed
held card comes back when the agent asks the same push again.

## Which session gets the card

The service records each push it judges: the checkout, the branch, the
head, and the session that pushed. It finds that session itself, from
the process the kernel says is at the other end of its socket: it walks
that process's parents to a tmux pane, or to an agent that runs outside
tmux, by its name. It never takes a pane from the agent's environment,
which the agent can set. A sandbox that numbers its processes apart
changes nothing: the kernel gives the service the pid as the machine
sees it. The record keeps when that process started, so a pid that
another process takes later, after a tmux restart or a reboot, owns
nothing.

A card goes, in this order, to:

1. the session that pushed its head from that checkout;
2. the session that pushed its branch from that checkout, the latest
   first;
3. a live session that started in that checkout or a folder below it, or
   whose newest push is from it: the one that pushed there last first.

A git worktree is a checkout of its own. Two agents started in one
folder that each push from a worktree of their own each get only their
own card. A head that every worktree of the repository sees shows once:
in a checkout a live session owns, first in the one that pushed it. A
session with cards in several checkouts opens the one it pushed last
first. `D` reads the card at its own head and branch, which need not be
checked out: an agent on a work branch that pushed it to `main` gets the
card of that held head. With no card, `D` reads the folder the session
started in.

Only when no live session is in that checkout does matchblox show the
review under a `no session · <folder>` row in `NEEDS YOU`, with the full
path and the line `start a session in <folder> to review it`. That row
names no key, sends no phone card and counts in no `need you` number:
nothing can act on it until a session starts there. It shows only what
an agent pushed: your own commits in a checkout where no agent works are
no card. The record of a checkout that was deleted is forgotten, and so
is a record 14 days old. The service keeps 100 records per session and
500 in all; past that, the session that keeps the most gives way, so one
session's pushes never push out another's. A push is recorded only of a
commit the checkout has on a branch or a tag, and only from the pushing
session's own checkout: the one it started in, or a worktree of that
repository no other live session started in. A push from another
session's checkout gets its answer, and records nothing.

Only you act on a card: from a console the service can place, in a pane
of the tmux server matchblox reads or a terminal that is no agent's and
no other tmux server's, or from a paired phone. A process with neither,
such as one an agent started and detached, cannot review, approve,
dismiss or answer a rule.

This console check stops honest mistakes and an agent in a sandbox with
its own process namespace, whose processes the service cannot place. It
does not stop an agent that runs as you outside a sandbox: such an agent
can open a fresh terminal of its own, which reads as yours. See
[What the gate guards](#what-the-gate-guards).

## The review cannot read

When matchblox cannot read a match's change, the card says so, with the
reason:

```
ux-pass  the review cannot read · config.toml does not parse: …
```

Fix what the reason names: a `config.toml` that does not parse, or a
checkout git cannot read. The next scan reads it again. Until then the
card stays in `NEEDS YOU`. A work branch the review cannot read is a
quiet line, as [ready for review](#ready-for-review) says.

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

## What the gate guards

The gate keeps honest mistakes, and agents in a sandbox, from landing
changes on the default branch that you did not review. It is not a
security boundary against an agent that runs as you, outside a sandbox:
such an agent can push with `--no-verify`, or change files on your
machine directly. Then the gate only makes the change visible, as
[pushed without review](#pushed-without-review).

It stops a careless push, and it makes every skip visible. Only the service writes the passes it lets go,
the records of who pushed, the remotes' default branches it saw at a
match's launch and the mark that a review started: in a folder of its
own state, outside the reviews folder, each with a check that only its
key makes. An ok counts only with that check too, made for its
repository, branch and head. The git that the service and the desk run
to read a pushed change runs no signature check, pager, hook or external
diff that the checkout's config names, and reads the commits a push
sends: a replace ref or a grafts file changes nothing it judges or
shows. The key is
made at the first start, readable by you alone. A record any other hand
wrote is not read, and the service's log says so once:
`matchblox: review: records in <folder> that fail their check are not
read: 2`.

It is not a lock against an agent that sets out to get around it. An
agent that runs as you, outside a sandbox, with a shell and your
credentials, can read that key, or push past a check on your own machine.
A sandbox that keeps the agent out of matchblox's state folder keeps it
from writing a record that counts. Each review aims to make the next
agent's work on the repository better.

## Limits

- A tag never waits, and the scan reads branches only.
- `D` reads a peer's change, but comments, `y` and `d` reach this
  machine's service only. A peer's push is approved from a console on
  that host.
