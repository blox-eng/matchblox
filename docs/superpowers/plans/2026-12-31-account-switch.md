Spec: docs/superpowers/specs/2026-12-30-sessions-talk-switch-start-design.md
Spec approved: 2026-12-30
Test command: go test ./...
Plan approved: no
Next: builder:build

# A session moves to another account and stays one conversation

The second of the spec's three pull requests: "A switch to another
account". A `fix`. Branch `fix/account-switch`, cut from the lines fix.

## What was found first (2026-12-31)

- The odd name is Claude Code's. After a `/login` inside a session it
  copied the conversation: a new id, a title of a prompt and `(Branch)`.
  The first conversation was written under one login, the copy under the
  other. `--name` is not the cause; it is the cure.
- That `/login` wrote the new login into the account's folder. Both
  account folders of the owner's machine now hold one login, so every
  switch between them is refused as "same login".
- `internal/accounts` already links a folder to the agent's home
  (`Prepare`, mode `LikeDefault`). It links the setup only. The
  conversations (`projects`), `history.jsonl`, `plans`, `todos`, `tasks`
  are real folders in each account. That is why a switch copies.

## File map

- `internal/accounts/prepare.go` (change) — the lists of what an account
  shares with the agent's home.
- `internal/accounts/unify.go` (create) — moves one account's own history
  into the agent's home and leaves links; moves one conversation.
- `internal/accounts/unify_test.go` (create) — its tests.
- `internal/accounts/config.go` (create) — brings the MCP servers and the
  trusted folders of the home into an account's `.claude.json` at a start.
- `internal/accounts/mcp.go` (change) — loses the copy on request; keeps
  the merge that `config.go` calls.
- `internal/accounts/conversation.go` (delete) — the copy of a
  conversation.
- `internal/accounts/moverun.go` (change) — a failed start stays failed
  and says why; no silent way back.
- `internal/chat/claude.go` (change) — reads a conversation's title; shows
  a conversation that Claude Code copied as one.
- `internal/service/move.go` (change) — the switch: stop, prove the end,
  share the conversation, resume in the same pane with its title.
- `internal/service/handoff.go` (change) — the refusals with their fixes,
  the failed row with its two actions, the log lines.
- `internal/service/destinations.go` (change) — the words of each refusal.
- `internal/service/accountacts.go`, `internal/proto/accounts.go`,
  `internal/app/accountsheet.go` (change) — `Copy configs` leaves; the
  same-login note names its fix.
- `internal/app/lifeform.go` (change) — Switch agent opens on the
  session's own agent.
- `internal/service/lifecycle.go` (change) — each start of an agent on an
  account syncs the account's config first.
- `docs/accounts.md`, `CHANGELOG.md` (change).

## Tasks

### Task 1: an account shares its history with the agent's home

- **Files:** `prepare.go`, `prepare_test.go`, `own_test.go`.
- **Test first:** `TestLikeDefaultLinksTheHistory`: after `Prepare(home,
  "claude", folder, LikeDefault)` the entries `projects`, `history.jsonl`,
  `plans`, `todos`, `tasks`, `transcripts` are links into `~/.claude`;
  `.credentials.json`, `.claude.json`, `sessions` are not. The same for
  Codex: `sessions`, `archived_sessions`, `history.jsonl` are links;
  `auth.json`, `log`, `installation_id` are not.
- **Run:** `go test ./internal/accounts -run 'LinksTheHistory|Own'`.
  Before: fails, `projects` is not a link. After: passes.
- **Do:** add the names to `shared`. An entry the home lacks is made
  there first (an empty folder or file, mode 0700/0600), then linked.
- **Done when:** the test passes and `TestOwnListsMatchTheAgentsSeen`
  still passes.
- **Commit:** `fix(accounts): an account shares its history with the agent's home`

### Task 2: one conversation moves into the home, and nothing is lost

- **Surface: files outside the repository; credentials.**
- **Files:** `unify.go`, `unify_test.go`.
- **Test first (hostile input, written first):**
  `TestShareConversationRefusesAPathOutOfTheFolder`: ids `../x`, `a/b`,
  an empty id, and an id whose file is a link to `.credentials.json` are
  refused; nothing is moved. `TestShareConversationNeverFollowsALinkOut`:
  a project folder that is a link out of the account is refused.
  Then: `TestShareConversationMovesItOnce` (the file and its side folder
  `<id>/` are in `~/.claude/projects/<project>/`, a link stays at the old
  place, the bytes are the same); `...IsDoneWhenItIsAlreadyALink` (a
  second call changes nothing); `...KeepsBothOnAClash` (the home has a
  different file of that name: the account's file gets the account's
  name added, both stay, the call returns an error that names both).
- **Run:** `go test ./internal/accounts -run ShareConversation`. Before:
  does not compile. After: passes.
- **Do:** `ShareConversation(home, agent, folder, project, id string)
  error`. Rename inside one file system; across file systems copy,
  check the size and the hash, then rename the source to
  `<name>.moved-<time>`. It deletes nothing. `folder == ""` (the home
  itself) is done at once.
- **Done when:** the tests pass.
- **Commit:** `fix(accounts): a conversation moves into the agent's home, not a copy`

### Task 3: an account with no running agent joins the home

- **Surface: files outside the repository.**
- **Files:** `unify.go`, `unify_test.go`, `internal/service/accountacts.go`.
- **Test first (hostile first):** `TestUnifyLeavesAFolderWithALinkOut`.
  Then `TestUnifyMovesTheHistoryAndLinks`: an account with two projects
  and a `history.jsonl`; after `Unify`, every conversation is in the home,
  each newly shared entry is a link, `history.jsonl` of the home ends with
  the account's lines, and the old folders are kept as
  `projects.before-links-<time>` only if something could not move.
  `TestUnifyKeepsBothOnAClash`. `TestUnifyRunsAgainSafely`.
  Service: `TestAnAccountWithARunningAgentIsNotUnified`.
- **Run:** `go test ./internal/accounts -run Unify`, `go test
  ./internal/service -run Unified`.
- **Do:** `Unify(home, agent, folder, name string) (Report, error)`. The
  service calls it at its start and after a session ends, for each
  account that no live agent runs on. An account that waits says so in
  Accounts: `personal joins the shared history when its sessions end.`
- **Done when:** the tests pass.
- **Commit:** `fix(accounts): an account joins the shared history when no agent runs on it`

### Task 4: MCP servers and trust come with every start

- **Surface: credentials.**
- **Files:** `config.go`, `config_test.go`, `mcp.go`, `lifecycle.go`,
  `move.go`.
- **Test first (hostile first):** `TestSyncConfigNeverCarriesTheLogin`:
  the home's `.claude.json` holds `oauthAccount` and a token key; after
  `SyncConfig` the account's file has its own login unchanged. Then
  `TestSyncConfigAddsServersAndTrust`,
  `TestSyncConfigOfABrokenFileChangesNothing`.
- **Run:** `go test ./internal/accounts -run SyncConfig`.
- **Do:** `SyncConfig(home, folder string) error` reuses `addServers`,
  `addMissing` and `ShareTrust`. Each start and each resume of Claude Code
  on an account calls it first; a failure is logged and does not stop the
  start. `Copy configs` leaves the proto, the service act and the
  Accounts sheet, with their tests.
- **Done when:** the tests pass; `rg -n 'Copy configs' internal docs`
  finds nothing.
- **Commit:** `fix(accounts): MCP servers and trust come with every start, and Copy configs leaves`

### Task 5: a switch stops, shares and resumes, with the title

- **Files:** `move.go`, `move_test.go`, `chat/claude.go`,
  `chat/claude_test.go`, `conversation.go` (delete).
- **Test first:** `TestTitleOfAConversation` (the last `custom-title`
  record; none gives ""). `TestASwitchCopiesNothing`: after `moveLaunch`
  the target account has no second file; the home has the one file.
  `TestASwitchResumesWithTheTitle`: the argv holds `--resume <id> --name
  <title>`; with no title, the session's matchblox name.
  `TestASwitchTakesTheInheritedTokenOut`: the argv starts with `env -u
  CLAUDE_CODE_OAUTH_TOKEN`.
- **Run:** `go test ./internal/service -run ASwitch`, `go test
  ./internal/chat -run TitleOf`.
- **Do:** `chat.Title(path string) string`. `moveLaunch` calls
  `ShareConversation` for the source account, then builds the resume.
  The old process is proven gone first, as `moverun.go` does today.
- **Done when:** the tests pass.
- **Commit:** `fix(service): a switch shares the conversation and resumes it with its title`

### Task 6: a conversation that Claude Code copied is shown once

- **Files:** `chat/claude.go`, `chat/claude_test.go`,
  `internal/service/handoff.go`.
- **Test first:** `TestACopiedConversationIsReadOnce`: a transcript whose
  first records carry `forkedFrom` and then its own; the reader gives each
  turn once, in order, when it reads the first conversation and then the
  copy. `TestTheSessionFollowsTheNewID`: after a switch, the sample shows
  a new id in the pane; the hand off ends as done, and the chat's source
  is the new file from its first own record.
- **Run:** `go test ./internal/chat -run Copied`, `go test
  ./internal/service -run FollowsTheNewID`.
- **Do:** a record with `forkedFrom` is history of the first
  conversation; the reader starts a copy at its first record without it.
- **Done when:** the tests pass.
- **Commit:** `fix(chat): a conversation the agent copied is one chat`

### Task 7: a cut turn gets its line

- **Files:** `handoff.go`, `handoff_test.go`.
- **Test first:** `TestACutTurnGetsOneLine`: a switch with `Now` on a
  working session; when the new agent rests, it gets `This session moved
  to another account. Check if your last action finished, then carry on.`
  once. `TestASwitchAtRestSendsNothing`.
- **Run:** `go test ./internal/service -run 'CutTurn|SwitchAtRest'`.
- **Do:** the line goes through `sendToPane` as matchblox's own line, so
  it is typed once and logged like any other.
- **Commit:** `fix(service): a session cut by a switch is told to check its last action`

### Task 8: a switch that cannot work says why and how

- **Files:** `destinations.go`, `handoff.go`, `accountsheet.go`,
  `lifeform.go`, tests beside each.
- **Test first:** `TestRefusalsNameTheirFix`, a table: same login →
  `Same login as work. The limits are the same.` + `Sign personal in to
  another login: Machine › Accounts.`; no conversation → `hearth-api has
  no conversation to move yet. Send it one message first.`; two panes →
  `hearth-api is open in two panes. Close one first.`
  `TestTheSameLoginNoteNamesItsCause`: Accounts shows `Same login as
  work. A /login inside a session changes the account's login. Sign
  personal in again.` `TestSwitchOpensOnTheSessionsAgent`.
  Each refusal is refused before any step runs: the test asserts no tmux
  step.
- **Run:** `go test ./internal/service -run Refusals`, `go test
  ./internal/app -run 'SameLoginNote|SwitchOpens'`.
- **Commit:** `fix: a switch that cannot work names the fix before anything stops`

### Task 9: a failed start stays visible

- **Files:** `moverun.go`, `moverun_test.go`, `handoff.go`,
  `handoff_test.go`.
- **Test first:** `TestAFailedStartDoesNotGoBack`: the new agent ends at
  once; no old agent starts; the record says `hearth-api did not start on
  personal: <reason>.` with the actions `Start it again on work` and `Try
  personal again`. Each action has its own test.
  `TestAHandOffWritesItsSteps`: start, each step and the end or the
  failure are lines on the service's standard error, one line each, with
  no control characters from a session's name (`logWord`).
- **Run:** `go test ./internal/accounts -run FailedStart`, `go test
  ./internal/service -run 'FailedStart|WritesItsSteps'`.
- **Do:** today's four fall-back tests of `moverun_test.go` change to the
  new behaviour; none is deleted without its replacement.
- **Commit:** `fix(service): a switch that fails says so and offers both ways on`

### Task 10: Codex switches the same way

- **Files:** `move.go`, `move_test.go`, `handoff.go`.
- **Test first:** `TestACodexSwitchResumes`: the argv is the account's
  environment, then `codex resume <id>`; the rollout is in the home's
  `sessions`. `TestACodexSwitchOfTheSameLoginIsRefused`.
- **Run:** `go test ./internal/service -run CodexSwitch`.
- **Commit:** `fix(service): a Codex session switches account with its own resume`

### Task 11: the docs and the changelog say it

- **Files:** `docs/accounts.md`, `CHANGELOG.md`.
- **Check:** `go test ./internal/app -run Docs` and `go test
  ./internal/docscheck`.
- **Commit:** `docs: accounts share one history, and a switch moves nothing`

### Task 12: the review

`builder:review` on the whole change, with this plan, the spec and `go
test ./...`.

## Lens findings

- Engineering: a move of files under a running agent can split a
  conversation. Changed: Task 3 moves an account only when no agent runs
  on it, and Task 2 moves one conversation after its agent is proven
  gone. A switch therefore never waits for Task 3.
- Engineering: "record the login at sign-in to see a changed login" is a
  new store for one note. No change to the plan beyond Task 8's note:
  the same-login check that exists already sees it.
- Design: an account that waits to join the history is a state with no
  action. Changed: its line says when it ends by itself (Task 3).
- Architecture: the home's `.claude.json` is read at each start. A broken
  file must not stop a start (Task 4 logs and goes on).
- Security: a conversation id and a project name come from disk and from
  the wire. Tasks 2 and 3 carry the hostile tests first.

## Calls

- OpenCode accounts are not in this plan. matchblox has no OpenCode
  account today, so that is a new ability (`feat`), and this pull request
  is a `fix`. Proposed: its own pull request after the start from the
  phone. Proposed, not confirmed.
- Item 5 of the spec changed after the finding (the title is passed).
  Proposed, not confirmed.
- A live test of one switch needs two logins. The owner signs one account
  in to the second login; until then Tasks 5, 6 and 10 are proven by
  tests only.

## Spec lines and their tasks

| Spec line | Task |
|---|---|
| 1. The folder holds only what is private; the rest is links | Task 1, Task 3 |
| 2. No copy of MCP servers or a conversation; `Copy configs` leaves | Task 2, Task 4, Task 5 |
| 3. A switch stops and resumes in the same pane; nothing is copied | Task 5, Task 10 |
| 4. A cut turn gets one line | Task 7 |
| 5. The session keeps its name, place and chat; one conversation | Task 5, Task 6 |
| 6. A switch that cannot work says why before anything stops | Task 8 |
| 7. A failure after the stop offers both ways on | Task 9 |
| 8. Switch agent opens on the session's own agent | Task 8 |
| 9. Each hand off writes its steps to the journal | Task 9 |
| 10. Today's folders are moved once; nothing is deleted | Task 2, Task 3 |
| Anti-goal: a login reaches another account | Task 1, Task 2, Task 4 (hostile tests) |
| Anti-goal: a conversation is lost or split | Task 2, Task 3 |

## Cold read

Not cold-read: the plan was written at the end of a long session. It is
read cold before the build starts.

## Changes during build
