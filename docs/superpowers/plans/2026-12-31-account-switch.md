Spec: docs/superpowers/specs/2026-12-30-sessions-talk-switch-start-design.md
Spec approved: 2026-12-30
Test command: go test ./...
Plan approved: 2026-12-31 by the owner
Next: builder:build

# A session moves to another account and stays one conversation

The second of the spec's three pull requests: "A switch to another
account". A `fix`. Branch `fix/account-switch`, cut from the lines fix.

Second version, 2026-12-31. The owner approved the plan on one condition:
each assumption is proven first, online and on this machine. The first
version did not pass its cold read (16 findings). This version holds the
proofs and answers each finding.

## Proven before the plan

Run on 2026-12-31 with Claude Code 2.1.358, one throwaway conversation in
a scratch folder, on the owner's two account folders.

| Fact | Proof |
|---|---|
| A conversation moved into `~/.claude/projects` and left as a link resumes on another account folder: same id, same title, the link stays a link, the file in the home grows. | Run: `claude -p --resume <id>` on the second folder. File 741 KB to 837 KB; `custom-title` unchanged. |
| Claude Code guards a conversation started with another account. `claude -p --resume` refuses it. | Run: `Failed to resume session: This session was started with … To continue on the current sign-in, add --allow-account-switch (same session) or --fork-session (a copy).` |
| Interactive, it asks: `Exit Claude Code`, `Change login`, `Copy to <account> and continue`, `Continue, and don't ask again`. | Run in a private tmux server; screen read. Changelog 2.1.339 says the same. |
| `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` on an interactive resume continues the same conversation with no question: same id, same title, no copy. | Run; then the file: 8 `custom-title` records of the first title, no `forkedFrom`. Changelog 2.1.339 and 2.1.341 name the variable. |
| A copy (`--fork-session`, or `Copy to … and continue`) has a new id and lands in the folder of the account that runs. `--name` on it wins over the `(Branch)` title. | Run: new id, title as given. |
| The odd name the owner saw is that copy: `/login` inside a session that hit its limit. `--name` is not its cause. | The two conversation files: `/login`, then `via: branch`, first under one login and the copy under the other. |
| That `/login` wrote the new login into the account's folder: all three folders hold one login now. | `oauthAccount` of the three `.claude.json` files. |
| One config folder for each account is the documented way to hold several accounts. | Claude Code docs, `CLAUDE_CONFIG_DIR`: "Useful for running multiple accounts side by side". |
| A login must never be shared by a copy or a link: a refresh in one folder ends the other's login, and a write replaces a link. | Claude Code issues 76561 and 91009; docs: "A refresh token works once". |
| Codex resumes with `sessions` as a link to another folder. A link for one rollout file fails. | Codex issues 56162 and 39504 (user reports, 0.147 to 0.172). |

## Not proven, and what proves it

- **A conversation whose history another account really produced.** The
  test changed the owner record of a conversation that one account wrote.
  Whether the service takes the history of another account is not
  tested. Proof: one switch after the owner signs an account in to the
  second login. Task 12 is that run; the pull request does not merge
  before it.
- **A Codex conversation on another ChatGPT account.** Nothing official
  found; one forum report of a refusal between a login and an API key.
  Proof: the same run with two Codex logins. Without it, Task 10 leaves
  this pull request.
- **A first message on an interactive resume** (`claude --resume <id>
  "<line>"`). Task 7 tests it live before its code.

## File map

- `internal/accounts/prepare.go` (change) — the history an account shares
  with the agent's home, in every setup mode.
- `internal/accounts/unify.go` (create) — moves one conversation, or one
  account's whole history, into the home and leaves links.
- `internal/accounts/unify_test.go` (create).
- `internal/accounts/config.go`, `config_test.go` (create) — brings MCP
  servers and trusted folders of the home into an account at a start.
- `internal/accounts/mcp.go` (change) — keeps the merge; loses the entry
  points `PlanMCP` and `CopyMCP` when nothing calls them.
- `internal/accounts/conversation.go`, `conversation_test.go` (delete).
- `internal/accounts/moverun.go`, `moverun_test.go` (change) — shares the
  conversation after the old agent ended; a failed start stays failed.
- `internal/service/move.go`, `move_test.go` (change) — the switch.
- `internal/service/lifecycle.go` (change) — the switch's steps; the
  config sync before each start.
- `internal/service/recover.go`, `handoff.go` (change) — the config sync;
  the failed row and its two actions; the log lines.
- `internal/service/destinations.go` (change) — the refusals' words.
- `internal/service/accountacts.go`, `internal/proto/accounts.go`,
  `internal/app/accountsheet.go`, `internal/app/keys.go`,
  `cmd/matchblox/accounts.go`, `cmd/matchblox/main.go` (change) — the
  copy of MCP servers on request leaves; the notes of an account.
- `internal/proto/chat.go`, `internal/service/chatread.go`,
  `internal/app/lifeform.go` (change) — `Try again`; Switch agent opens
  on the session's own agent.
- `docs/accounts.md`, `docs/console.md`, `docs/safety.md`, `CHANGELOG.md`
  (change).

## Tasks

### Task 1: every account shares its history with the agent's home

- **Files:** `prepare.go`, `prepare_test.go`, `own_test.go`.
- **Test first:** `TestEveryModeLinksTheHistory`: after `Prepare` in each
  of `LikeDefault`, `Copy` and `Empty`, the entries `projects`,
  `history.jsonl`, `plans`, `todos`, `tasks` (Claude Code) and `sessions`,
  `archived_sessions`, `history.jsonl` (Codex) are links into the home.
  `.credentials.json`, `.claude.json`, `sessions` (Claude Code) and
  `auth.json` (Codex) are never links. `TestHistoryTheHomeLacksIsMade`.
  `TestAnAccountsOwnHistoryIsNotReplaced`: a real `projects` folder in
  the account stays (Task 3 moves it).
- **Tests that change:** the own lists of `own_test.go` (lines 16 to 29)
  and the two assertions of `prepare_test.go` (lines 55 and 229) that
  name `projects`, `history.jsonl` and `sessions` as own.
- **Run:** `go test ./internal/accounts -run 'History|Own|LikeDefault|Codex'`.
  Before: fails, `projects` is no link. After: passes.
- **Do:** a list `history` for each agent, beside `shared`. `Prepare`
  calls a new `linkHistory(def, folder, agent)` after `share`, in every
  mode: it makes an entry the home lacks (0700, 0600), then links it. A
  copy never copies history: two copies would differ.
- **Commit:** `fix(accounts): every account shares its history with the agent's home`

### Task 2: one conversation moves into the home, and nothing is lost

- **Surface: files outside the repository; credentials.**
- **Files:** `unify.go`, `unify_test.go`.
- **Test first (hostile, written first):**
  `TestShareConversationRefusesAPathOutOfTheFolder`: the ids `../x`,
  `a/b`, the empty id, a project `..`, and an id whose file is a link to
  `.credentials.json` are refused; nothing moves.
  `TestShareConversationNeverFollowsALinkOut`.
  Then `TestShareConversationMovesItOnce` (the file and its side folder
  `<id>/` are in `~/.claude/projects/<project>/`; a link stays at the old
  place; the bytes are the same), `…IsDoneWhenItIsALink`,
  `…KeepsTheLongerOfTwoThatAgree` (the home holds the file that an older
  switch copied: one is the start of the other; the longer one stays in
  the home, the shorter goes to `<folder>/replaced-<time>/`),
  `…KeepsBothThatDiffer` (the account's file gets the account's name
  added; the error names both), `TestLinkConversationIntoAnAccount` (a
  target whose `projects` is a real folder gets a link to the one file).
- **Run:** `go test ./internal/accounts -run 'ShareConversation|LinkConversation'`.
  Before: does not compile. After: passes.
- **Do:** `ShareConversation(home, folder, project, id string) error` and
  `LinkConversation(home, folder, project, id string) error`, for Claude
  Code. A rename inside one file system; else a copy, a check of the
  size and the hash, and the source renamed aside. Nothing is deleted.
- **Commit:** `fix(accounts): a conversation moves into the agent's home, not a copy`

### Task 3: an account with no running agent joins the home

- **Surface: files outside the repository.**
- **Files:** `unify.go`, `unify_test.go`, `accountacts.go`,
  `internal/service/service.go` (the start), `internal/service/sample.go`
  or where a session's end is seen, `proto/accounts.go`,
  `accountsheet.go`.
- **Test first (hostile first):** `TestUnifyLeavesAFolderWithALinkOut`.
  `TestUnifyMovesTheHistoryAndLinks` (two projects and a `history.jsonl`;
  after it each conversation is in the home, each history entry is a
  link, the home's `history.jsonl` ends with the account's lines).
  `TestUnifyUsesTheRulesOfOneConversation` (the agree and differ cases of
  Task 2). `TestUnifyRunsAgainSafely`. `TestUnifyOfACodexAccount`.
  Service: `TestAnAccountWithARunningAgentIsNotUnified`,
  `TestAnAccountJoinsWhenItsLastSessionEnds`,
  `TestAWaitingAccountSaysSo`: `personal joins the shared history when
  its sessions end.`
- **Run:** `go test ./internal/accounts -run Unify`, `go test
  ./internal/service -run 'Unified|Joins|WaitingAccount'`.
- **Do:** `Unify(home, agent, folder, name string) (Report, error)`, for
  every setup mode. The service runs it at its start and when a session
  ends, for each account that no live agent runs on.
- **Commit:** `fix(accounts): an account joins the shared history when no agent runs on it`

### Task 4: MCP servers and trust come with every start

- **Surface: credentials.**
- **Files:** `config.go`, `config_test.go`, `mcp.go`, `lifecycle.go`
  (the starts near lines 537 and 1018), `recover.go` (near 501),
  `handoff.go` (`restartArgv`, near 612), `accountacts.go`,
  `proto/accounts.go`, `accountsheet.go`, `keys.go`,
  `cmd/matchblox/accounts.go`, `cmd/matchblox/main.go`, `docs/console.md`,
  `docs/safety.md`.
- **Test first (hostile first):** `TestSyncConfigNeverCarriesTheLogin`:
  the home's `.claude.json` holds `oauthAccount` and a token key; after
  `SyncConfig` the account's login is unchanged. Then
  `TestSyncConfigAddsServersAndTrust`,
  `TestSyncConfigOfABrokenFileChangesNothing`,
  `TestAStartSyncsTheAccount` (each of the four call sites),
  `TestABrokenHomeConfigStopsNoStart`.
- **Run:** `go test ./internal/accounts -run SyncConfig`, `go test
  ./internal/service -run 'StartSyncs|BrokenHomeConfig'`.
- **Do:** `SyncConfig(home, folder string) error` reuses `addServers`,
  `addMissing`, `addSignIns` and `ShareTrust`: what the copy on request
  does today, at each start. The act `AccountCopyMCP`, the key `copy MCP
  servers`, the command `accounts copy-mcp` and their tests leave. The
  command prints `MCP servers come with every start now.` and exits 0,
  so a script that calls it does not break.
- **Done when:** `rg -n 'copy-mcp|AccountCopyMCP|copy MCP servers'
  internal cmd docs/console.md docs/safety.md docs/accounts.md` finds only
  the command's one line.
- **Commit:** `fix(accounts): MCP servers and trust come with every start`

### Task 5: a switch stops, shares and resumes the same conversation

- **Files:** `move.go`, `move_test.go`, `moverun.go`, `moverun_test.go`,
  `lifecycle.go`, `conversation.go` and `conversation_test.go` (delete).
- **Test first:** `TestAMoveSharesAfterTheOldAgentEnded`: `Move.run`
  calls the share only after `waitEnd`; with the old agent alive nothing
  moves. `TestAMoveLinksIntoTheTarget`. `TestTheNewAgentContinuesTheSame
  Conversation`: `Move.New` holds `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1`,
  `--resume <id>`, and no `--name` and no `--fork-session`.
  `TestAMoveToTheDefaultTakesTheTokenOut`: for the default folder
  `Move.New` starts with `env -u CLAUDE_CONFIG_DIR -u
  CLAUDE_CODE_OAUTH_TOKEN`. `TestAMoveCopiesNothing`: no second file of
  the conversation exists after the run.
- **Tests that change:** `move_test.go` near lines 165 and 253 and
  `moverun_test.go` near 160 and 195 (the copy and its mark); each gets
  its replacement above.
- **Do:** `Move` gains `Home` and `Project`. `moveLaunch` copies nothing;
  its `copied` return, `Move.Copied` and `Segments.Switch(From: copied)`
  leave: the chat reads on in the same file. The variable is set only on
  this resume: the owner asked for this switch.
- **Run:** `go test ./internal/accounts -run 'AMove|Move'`, `go test
  ./internal/service -run 'Move|Switch'`.
- **Commit:** `fix(service): a switch shares the conversation and continues it`

### Task 6: an account's notes name the fix

- **Files:** `accountsheet.go`, `destinations.go`, `move.go`,
  `handoff.go`, `lifeform.go`, tests beside each.
- **Test first:** `TestRefusalsNameTheirFix`, a table. Each case asserts
  that no tmux step ran.
  - same login: `Same login as work. The limits are the same.` + `Sign
    personal in to another login: Machine › Accounts.`
  - no conversation: `hearth-api has no conversation to move yet. Send it
    one message first.`
  - two panes (two live sessions with one conversation id): `hearth-api
    is open in two panes. Close one first.`
  `TestAnAccountThatHoldsAnothersLoginSaysSo`: `personal now holds the
  login of work. Sign it in again.` `TestSwitchOpensOnTheSessionsAgent`.
- **Tests that change:** `TestMoveRefusals` (`move_test.go`, near 124)
  and the wordings at `move.go:63`, `handoff.go:252`, `lifeform.go:335`.
- **Run:** `go test ./internal/service -run 'Refusals|MoveRefusals'`,
  `go test ./internal/app -run 'AnothersLogin|SwitchOpens'`.
- **Commit:** `fix: a switch that cannot work names the fix before anything stops`

### Task 7: a cut turn gets its line

- **Live check first:** in a private tmux server, `claude --resume <id>
  "<line>"` on a throwaway conversation starts a turn with that line.
  If it does not, the task stops and the plan changes.
- **Files:** `move.go`, `move_test.go`, `lifecycle.go`.
- **Test first:** `TestACutTurnGetsOneLine`: a switch with `Now` on a
  working session; `Move.New` ends with `This session moved to another
  account. Check if your last action finished, then carry on.`
  `TestASwitchAtRestSendsNothing`. `TestTheLineIsOneArgument` (hostile:
  the line is a constant; a session name with `--` or a quote is never
  part of an argument).
- **Run:** `go test ./internal/service -run 'CutTurn|SwitchAtRest|OneArgument'`.
- **Commit:** `fix(service): a session cut by a switch is told to check its last action`

### Task 8: a failed start stays visible

- **Files:** `moverun.go`, `moverun_test.go`, `handoff.go`,
  `handoff_test.go`, `proto/chat.go`, `chatread.go`, `lifeform.go`, the
  app's row of a failed hand off.
- **Test first:** `TestAFailedStartDoesNotGoBack`: the new agent ends at
  once; no old agent starts; the record says `hearth-api did not start on
  personal: <reason>.` `TestStartItAgainOnTheOldAccount` (the act that
  exists, `restartHandoff`). `TestTryTheNewAccountAgain` (a new act).
  `TestAHandOffWritesItsSteps`: start, each step, and the end or the
  failure are one line each on the service's standard error; a session
  name with a newline or an escape stays one line (`logWord`).
- **Tests that change:** the fall-back tests of `moverun_test.go`
  (`…GoesBackWhen…`, `…FallsBackWhen…`); each gets its replacement.
- **Run:** `go test ./internal/accounts -run FailedStart`, `go test
  ./internal/service -run 'FailedStart|StartItAgain|TryTheNew|WritesItsSteps'`.
- **Commit:** `fix(service): a switch that fails says so and offers both ways on`

### Task 9: the docs and the changelog say it

- **Files:** `docs/accounts.md`, `docs/console.md`, `docs/safety.md`,
  `CHANGELOG.md`.
- **Check:** `go test ./internal/app -run Docs`, `go test
  ./internal/docscheck`.
- **Commit:** `docs: accounts share one history, and a switch moves nothing`

### Task 10: Codex switches the same way (only after its live proof)

- **Files:** `move.go` (`checkMove` refuses every agent but Claude Code
  today), `destinations.go` (near 49), `moverun.go` (the check
  `sessions/<pid>.json` and the word "claude" are Claude Code's own),
  tests beside each.
- **Test first:** `TestACodexSwitchResumes`: the account's environment,
  then `codex resume <id>`. `TestACodexSwitchWaitsForTheSharedHistory`:
  an account whose `sessions` is still its own folder is refused with
  `personal joins the shared history when its sessions end.`
  `TestACodexSwitchOfTheSameLoginIsRefused`.
- **Commit:** `fix(service): a Codex session switches account with its own resume`

### Task 11: the review

`builder:review` on the whole change, with this plan, the spec and `go
test ./...`.

### Task 12: one real switch, before the merge

With two logins: one session, one switch each way, at rest and with
`Now`. Seen: the same conversation id, the same title, the chat goes on,
the limits of the new account show. The result goes into the pull
request. A failure sends the work back to the task it concerns.

## Lens findings

- Engineering: a move of files under a running agent can split a
  conversation. The share runs in `Move.run` after the old agent is
  proven gone (Task 5); an account joins only with no agent on it
  (Task 3).
- Engineering: Claude Code already keeps one conversation across
  accounts when it is told to. So the first version's task "a copied
  conversation is shown once" is gone, and no name is passed.
- Engineering: a login file is never linked or copied (Task 1, Task 4):
  a refresh in one folder would end the other's login.
- Design: an account that waits to join is a state with no action; its
  line says when it ends by itself (Task 3).
- Architecture: the home's `.claude.json` is read at each start; a
  broken file stops no start (Task 4).
- Security: ids and project names come from disk and from the wire;
  Tasks 2, 3 and 7 carry their hostile tests first.

## Calls

- Spec item 5 goes back to the approved text: matchblox passes no name.
  The change proposed on 2026-12-31 is withdrawn.
- Spec item 1 says that Codex's `config.toml` is merged at each start.
  It is a link today and stays one: no merge is needed. Proposed, not
  confirmed.
- The command `accounts copy-mcp` stays as one line that says what
  replaced it. Proposed, not confirmed.
- OpenCode accounts are a new ability and get their own pull request.
  Proposed, not confirmed.
- A `/login` inside a session of an account still changes that account's
  login, and Claude Code still asks its question there. matchblox only
  says so in Accounts (Task 6).

## Spec lines and their tasks

| Spec line | Task |
|---|---|
| 1. The folder holds only what is private; the rest is links | Task 1, Task 3 |
| 2. No copy of MCP servers or of a conversation on request | Task 2, Task 4, Task 5 |
| 3. A switch stops and resumes in the same pane; nothing is copied | Task 5, Task 10 |
| 4. A cut turn gets one line | Task 7 |
| 5. The session keeps its name, place and chat; the agent keeps its title | Task 5, Task 12 |
| 6. A switch that cannot work says why before anything stops | Task 6 |
| 7. A failure after the stop offers both ways on | Task 8 |
| 8. Switch agent opens on the session's own agent | Task 6 |
| 9. Each hand off writes its steps to the journal | Task 8 |
| 10. Today's folders are moved once; nothing is deleted | Task 2, Task 3 |
| Anti-goal: two copies of one conversation that differ | Task 1, Task 2, Task 5 |
| Anti-goal: the move loses a conversation, a setting or a login | Task 2, Task 3 |
| Anti-goal: a login becomes a link that another account reads | Task 1, Task 4 |
| Anti-goal: a refusal with no next step | Task 6, Task 8 |
| Call: two accounts on one linked `projects` | Proven above (one file, two folders); Task 12 |

## Cold read

2026-12-31, a fresh reader with the plan, the spec and the code: "cannot
build as written", 16 findings. Each is answered in this version: the
tests that change are named (1, 6, 13), every mode is decided (2), the
new step of `Prepare` is named (3), the share runs after the old agent
ended and reaches the target (4, 5), the argv under test is `Move.New`
(7), the real names of the copy on request are used (8), the call sites
are listed (9), Codex has its own task and limits (10), Task 3 lists its
files and the rule for old copies (11), the cut-turn line is a first
message, not a peer line (12), `Try again` is a new act (14), the copied
conversation's task is gone (15), and each spec line has a task or a
call (16). This version is not cold-read again.

## Changes during build

- 2026-12-31, Task 7's live check: `claude --resume <id> "<line>"` in a
  private tmux server continued the same conversation and started a turn
  with that line (Claude Code 2.1.358). The task is built as written.
- Task 1: five more tests assumed that an account holds no history
  (`TestCopyIsIndependent`, `TestEmptySharesNothing`, three of
  `copy_test.go`) and one of the service wrote a file at
  `<account>/projects`; each is changed. A history name with an extension
  is made as a file, the others as folders. `Prepare` makes the agent's
  home when it is missing, so no link dangles.
- Task 2: `ErrBothKept` says that two files that differ are both in the
  home; a caller goes on. A link to a conversation must point at exactly
  its place in the home. `LinkConversation` shares the target's own old
  copy first, so that the home's file is the one resumed.
- Task 3: `internal/state/state.go` changes too: `Login` gains `Note`.
  A link inside a history folder never enters the home; it goes to
  `replaced-<time>/`. `history.jsonl` is appended, not replaced. An
  account joins at the service's start and when its last session ends.
- Task 4: `SyncConfig` is the old copy plus `ShareTrust`; `PlanMCP`,
  `CopyMCP` and `MCPCount` leave. The sync of a restart is in
  `restartHandoff`, since `restartArgv` only builds the command. A
  missing home file is silent; a broken one writes one line. An account
  set up `empty` gets the MCP servers from its second start. An MCP
  server's own sign-in is added with no question now; `docs/safety.md`
  holds the warning. `docs/accounts.md` does not exist: the words are in
  `docs/agents.md`, `docs/keys.md` and `README.md`.
- Task 5: `Segments.Switch(From: …)` stays, fed by the size of the
  conversation at the launch and not by a copy: without it the chat
  would show the conversation twice. The default's folder takes no part
  in the share and the link. `Move.Old` is unchanged. A move with no
  `Home` is not loaded.
- Task 7: the line reaches the agent in the move's 0600 file and as one
  argument; no shell reads it. A security check of the Task 5 commit
  found that the conversation id was no longer checked after
  `conversation.go` left. One rule, `accounts.ConversationID`, now
  refuses an id with a leading dash, a separator, a space or a quote in
  `checkMove`, in `loadMove` and in the share (`TestASwitchRefusesAnIdThatIsNoId`).
- Task 6: no new note field. `state.Login.Same` already names the account
  whose login a folder holds, so the console and `matchblox accounts`
  build the sentence from it, on a line of its own beside the join note.
  A refusal with an id that is no id says `Start a new session for it.`
  The phone's refusal is its row's reason with its fix. A session that
  waits at a prompt is cut like one that works, and the read right before
  the respawn decides it: `moveLaunch` runs after that read.
- Task 8: `Move.Old` and the fall-back left: no agent starts by itself.
  `Old` is back as data only, for the person's `o` in the pane, built as
  in Task 5 (no `--name`, no dialog variable, no line of a cut turn). A
  record of the phone keeps its pane, and the move ends there with no key
  (`Move.Stays`); the new act is `chat-retry`. A switch from the console
  has no record, as the console shows none: its pane asks `o`, `n` or
  `Enter`, and writes no word to the service after the first failure. The
  service learns which agent runs from its samples; the seat and the chat
  follow (`TestTheSeatFollowsTheAgentThatRunsAfterAFailedSwitch`), but an
  `n` later than `segments.PendingFor` (10 minutes) shows no change of
  account in the chat. A failed record lasts one hour and does not
  survive a restart of the service (`TestAServiceThatRestartsKeepsNoRecord`
  stands); the dead pane keeps the reason. The phone app has no Try again
  until Swift sends `chat-retry`. `state.Handoff.Back` stays on the wire
  and is never set. The log lines begin with `matchblox: hand off`.
- Task 9: `docs/accounts.md` does not exist. The words are in
  `docs/agents.md` (Switch and move, One history), `docs/keys.md`,
  `docs/console.md`, `docs/safety.md`, `docs/phone.md`, `README.md` and
  `CHANGELOG.md`, which lists the whole branch.

### Review round 1

- Finding 1: of two files of one id that differ, the one a session ran on
  keeps the id. `ShareConversation` keeps the account's and moves the
  home's to `<account>/replaced-<time>/differs/projects/<project>/<id>.jsonl`;
  `LinkConversation` keeps the home's; `Unify` keeps the newer one, and of
  two of one time the longer. Side folders follow the same rule. No
  `<id>.<account>.jsonl` is made any more, and `Unify` takes no account
  name. `ErrBothKept` names both paths. Only a file that differs goes
  below `differs`: a shorter duplicate and the account's own
  `history.jsonl` are whole in the home and go to `replaced-<time>/` as
  before, with no word. A row says so while its folder holds a
  `replaced-*/differs` folder (`accounts.CopiesThatDiffer`), and only
  when the join has nothing else to say. Its words are those of round 2.
- Finding 2: the join runs only when no agent can write the history.
  `unifyWhenIdle` changes nothing after a sample that missed
  (`sampleMissedLocked`), and the run of the service's start stays owed
  (`joinLive` is nil until it ran). `unify` waits while the old agent of
  a hand off's record still runs on the folder (`oldAgentOn`).
  `accounts.Unify` looks itself before it moves anything (`liveAgent`):
  a running pid of `<folder>/sessions/*.json`, with the start time where
  the file and `/proc` give one, and on Linux a process of the same user
  whose `CLAUDE_CONFIG_DIR` or `CODEX_HOME` is the folder; it returns
  `ErrAgentRuns`. The row says the `JoinsLater` line, and the service
  looks again after `joinAgainAfter` (30 s), also for a folder a start
  held. Any process with the variable holds the folder, not only an
  agent: a helper that an agent left running, or a shell that exports
  the variable, holds the join until it ends. `Unify` returns an error
  only: nobody read its `Report`.
- Finding 3: a move with `Stays` whose old agent did not end returns after
  its report and reads no key. The pane says `go on with: claude --resume
  <id>` only when the old agent has ended and the conversation is a file
  in the home (`Move.inHome`); when the share failed before that it says
  `the conversation is still on <from>`. `failedHandoff` refuses both acts
  while the record's old pid still runs (`runsStill`: the pid, with the
  start the sample saw): `End claude (pid n) first.` The tests of the
  service read a `/proc` of their own (`accountTest` sets `procs`), so a
  fake pid is never a process of the machine.
- Finding 4: `removeAccount` answers `work is removed: its conversations
  stay in ~/.claude` (`~/.codex` for Codex) for a joined account, read
  before the removal; an account that never joined answers as before.
- Finding 5: a start or a switch on an account while its history joins is
  refused with `work joins the shared history now. Start it again in a
  moment.` (`proto.JoinsNow`, `holdForJoin`). It does not wait.

### Review round 2

- Finding 1: `accounts.Unify` refuses with a `HeldError` (it is
  `ErrAgentRuns`): the first pid that holds the folder, its short name
  from `/proc/<pid>/stat`, how many more, and whether it is a Claude Code
  of the folder's registry. The row says `work joins the shared history
  when pid 4242 (air) ends. An agent left it running.`
  (`proto.JoinsWhenEnds`), with `and 3 more end. An agent left them
  running.` for several. For an agent of the registry the second sentence
  is left out: nobody left it, and it ends by itself. The name goes
  through `logWord`. The line is a `!` line; `JoinsLater` stays for a
  sampled session, the old agent of a switch and a start that holds the
  folder.
- Finding 2: `mover.tree` and `mover.file` read each entry again right
  before they move it. One that is no file by then (the link a share
  left) goes to `replaced-<time>/`; nothing of the home moves out for it,
  and `tree` follows no folder that became a link, which had moved the
  home's own side file out. `moveLaunch` holds both config folders of a
  move from the join (`moveBegins`) until `moved` has the pane's word
  (`moveOver`), from the console and from the phone alike; a move that
  never says anything holds them for `moveHolds` (90 s). Not covered by
  the hold: a console pane that waits longer than that for a slow old
  agent (finding 4) and shares afterwards. There the old agent holds the
  account while it runs. The first part did not keep the files right
  there: a share between the join's look at a file and its move left a
  link over the home's file (review round 3, finding 1).
- Finding 3: the rule stays (the newer file keeps the id); the words
  change. The row of a `replaced-*/differs` folder is a `!` line and says
  `work keeps another version of a conversation in
  replaced-<time>/differs. It may be the newer one: look, and move it
  back over ~/.claude/projects/<project>/<id>.jsonl while no session runs
  on it.` (`proto.KeepsAnotherVersion`). For several files it gives their
  number, the folder and `the same paths in ~/.claude`. It counts the
  files of the first `differs` folder only; a second folder shows once
  the first is gone. The file's path comes from disk and goes through
  `logWord`; the folder's name did not (review round 3, finding 3).
  The line is long: at 40 columns it takes about eight lines of the sheet.
- Finding 4: a console's move (no `Stays`) whose old agent did not end
  says `kill <pid> ends it. This pane asks how to go on once it has
  ended. Enter closes this pane.` and waits for that pid with no limit
  (`untilOldEnded`, the check of `waitEnd` as `runs`). `Enter` alone or a
  closed input closes the pane at once; any other line starts nothing.
  Once the pid has ended the pane says so, shares the conversation, says
  `go on with: claude --resume <id>` (or where the conversation is) and
  asks `o`, `n` or `Enter` (`ask`, which now takes how to read a line:
  one read of the terminal is in flight from the wait). No agent starts
  before an answer. The service has the first reason as the move's
  report already, and gets no later word, as after any first failure.
- `docs/safety.md` says what the look at `/proc/<pid>/environ` reads and
  keeps.

### After review round 2: MCP sign-ins

- 2027-01-01: a start copies MCP servers and trusted folders only; a
  sign-in is copied once, on a typed y (Accounts, c). Reason: review check
  secrets/CWE-201 on SyncConfig: a token reached an account with no
  consent. Decided by: the owner.

### Review round 3

- Finding 1: the mover gives a file its name in the home with a hard link
  and then removes the old name (`moveNew`), so it never replaces: a name
  that a share has just taken answers `file exists`, the join says so and
  looks again at its next turn. A new name that is no file is taken back.
  `moveOver` keeps the hold of a move whose old agent still runs, and
  `moveUnderWay` lets it go `moveHolds` (90 s) after that agent has
  ended: the console pane that waits for it shares under the hold. `runs`
  lost its check of a pid of 0, which both callers rule out.
- Finding 2: `HeldError.Agent` is true also when one of the processes
  that hold the folder has the agent's own name (`codex`, `claude`): a
  Codex has no registry, so a `codex exec` of a script was called a
  process an agent left. Its row now ends after `ends.`, and
  `docs/agents.md` says to look at what a process runs before the kill.
- Finding 3: the name of the `replaced-*` folder goes through `logWord`
  as well, like the file's path: the row of a copy that differs holds no
  control character of a name on disk.

### Review round 3, second pass

- Finding 1: `moveUnderWay` gives the pid of the old agent when the move
  said that it has not ended and it still runs. The rows of both accounts
  then say `joins the shared history when pid <n> ends.`
  (`proto.JoinsWhenEnds`, no name, no second sentence: nobody left it) in
  place of the `JoinsLater` line, which named sessions that do not exist.
  `docs/agents.md` says that this agent does not end by itself.
- Finding 2: where `os.Link` answers `EPERM`, `ENOTSUP`, `EOPNOTSUPP` or
  `ENOSYS` for a file (FAT, a VM's shared folder, some network mounts),
  `moveNew` looks at the new name once more and renames, as the mover did
  before the hard link. A name that is taken by then stays, with
  `file exists`. The hold of the account covers the instant between the
  look and the rename. Not tried on such a file system: a test stands in
  for `os.Link`.
