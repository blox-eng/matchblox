# Accounts in the console: plan

Spec: docs/superpowers/specs/2026-12-21-accounts-in-the-console-design.md
Spec approved: 2026-12-21
Test command: go vet ./... && go test ./...
Plan approved: 2026-12-21 by the owner (one yes for plan, build and merge, given with the spec)
Next: builder:build

## File map

- `internal/accounts/login.go` (create) — reads which login a folder holds: email, plan and an id that stays in the process.
- `internal/accounts/jsonfile.go` (create) — changes keys of an agent's JSON file by an atomic replace, and keeps every other key and the mode.
- `internal/accounts/mcp.go` (create) — copies MCP servers and their sign-ins between two Claude Code folders.
- `internal/accounts/trust.go` (create) — adds the default's trusted folders to an account.
- `internal/accounts/remove.go` (create) — moves an account aside and deletes its sign-in.
- `internal/accounts/conversation.go` (create) — copies one Claude Code conversation to another account.
- `internal/proto/accounts.go` (create) — the acts of the Accounts view and their payloads.
- `internal/state/state.go` (change) — `Doc.Logins`, the rows of the view.
- `internal/service/accountrows.go` (create) — builds the rows: login, twin, usage, live sessions, sign-in state.
- `internal/service/accountacts.go` (create) — add, sign in, remove, copy MCP servers.
- `internal/service/move.go` (create) — moves a session to another account.
- `internal/service/actions.go`, `lifecycle.go` (change) — one dispatch line each, and the account a switch names.
- `cmd/matchblox/accounts.go` (create) — `matchblox accounts`, `accounts copy-mcp`, and the hidden step that runs in a moved pane.
- `cmd/matchblox/life.go`, `main.go` (change) — `switch --account`.
- `internal/app/accountsview.go` (create) — the view, its box and its form.
- `internal/app/devices.go`, `tabs.go`, `keys.go`, `lifeform.go` (change) — the Machine row, the keys, the account line of `A`.
- `docs/keys.md`, `docs/agents.md`, `docs/safety.md`, `docs/limits.md`, `DESIGN.md`, `CHANGELOG.md`, `www/index.html` (change) — what the builder reads.

Each file `x.go` has its tests in `x_test.go`.

## Tasks

### Task 1: a folder says which login it holds
- **Files:** `internal/accounts/login.go`.
- **Test first:** `TestLoginOf`: a Claude folder with `oauthAccount` gives its email, `Max` and an id of account and organization; one email in two organizations gives two ids; a folder with no file gives no login and no error; a broken file gives an error. `TestLoginOfDefaultReadsTheHome`: the default's file is `~/.claude.json`, not `~/.claude/.claude.json`. Codex reads the claims of `auth.json`.
- **Run:** `go test ./internal/accounts -run LoginOf`: fails to build, then passes.
- **Do:** `LoginOf(home, agent, folder string) (Login, error)`; `folder == ""` is the default. `Login.ID` has no JSON name.
- **Done when:** both tests pass.
- **Commit:** `feat(accounts): a folder says which login it holds`
- Surface: credentials.

### Task 2: MCP servers and their sign-ins copy to another account
- **Files:** `internal/accounts/jsonfile.go`, `mcp.go`.
- **Test first:** `TestCopyMCPAddsWhatIsMissing` (user servers, a folder's own servers, sign-ins; the report counts them); `TestCopyMCPKeepsWhatIsThere` (another URL under one name stays, a sign-in with a token stays, one with no token is filled); `TestCopyMCPNeverCarriesTheLogin` (`claudeAiOauth` and `oauthAccount` of the target are byte for byte as before); `TestCopyMCPKeepsUnknownKeysAndMode` (a large number and an unknown key survive, the mode is 0600); `TestCopyMCPBrokenTargetChangesNothing`.
- **Run:** `go test ./internal/accounts -run CopyMCP`: fails to build, then passes.
- **Do:** `PlanMCP(from, to Folder) (MCPCount, error)` counts and writes nothing; `CopyMCP` writes. Objects are read as `map[string]json.RawMessage`. The file is read again right before the replace, and a file that changed meanwhile is merged again, three times at most.
- **Done when:** the five tests pass.
- **Commit:** `feat(accounts): copy MCP servers and their sign-ins`
- Surface: credentials.

### Task 3: an account trusts the folders the default trusts
- **Files:** `internal/accounts/trust.go`.
- **Test first:** `TestShareTrust` adds only `hasTrustDialogAccepted: true`; an untrusted folder stays out; the account's other project keys stay; a broken default changes nothing and gives an error.
- **Run:** `go test ./internal/accounts -run ShareTrust`.
- **Do:** `ShareTrust(home, folder string) error`, called before Claude Code starts on an account: a new session, a switch, a move.
- **Done when:** the test passes, and a service test shows a start on an account calls it.
- **Commit:** `feat(accounts): an account trusts what the default trusts (#719)`

### Task 4: remove keeps the conversations and deletes the sign-in
- **Files:** `internal/accounts/remove.go`.
- **Test first:** `TestRemove`: the folder is at `~/.matchblox/removed/claude/work`, `projects/` is in it, `.credentials.json` is gone; a second `work` gets the date and a number; `TestRemoveFollowsNoLink`: a folder that is a link is refused, and links inside to the default leave the default whole.
- **Run:** `go test ./internal/accounts -run Remove`.
- **Do:** `Remove(home, agent, name string, now time.Time) (string, error)`: delete the sign-in first, then rename.
- **Done when:** both pass.
- **Commit:** `feat(accounts): remove an account and keep its conversations`
- Surface: deletion.

### Task 5: a conversation copies to another account
- **Files:** `internal/accounts/conversation.go`.
- **Test first:** `TestCopyConversation`: the file and the folder beside it arrive, equal in bytes; an older copy at the target is kept as `<id>.jsonl.<date>`; a target that already holds the same bytes is left alone; an id of `../x` is refused; a conversation that is not there gives `ErrNoConversation`.
- **Run:** `go test ./internal/accounts -run CopyConversation`.
- **Do:** `CopyConversation(from, to, id string, now time.Time) error` finds `projects/*/<id>.jsonl`, writes a temporary file beside the target and renames it.
- **Done when:** the test passes.
- **Commit:** `feat(accounts): copy a conversation to another account`

### Task 6: the state lists each account with its login and usage
- **Files:** `internal/proto/accounts.go`, `internal/state/state.go`, `internal/service/accountrows.go`.
- **Test first:** `TestLoginRows`: two folders with one login, the later names the earlier; an idle login shows its last stored reading and its time; a login with none has no windows; live sessions are counted per folder; the JSON holds no id.
- **Run:** `go test ./internal/service -run LoginRows`.
- **Do:** `Doc.Logins map[string][]Login`, read when an account file changes, by size and time, not at each sample.
- **Done when:** the test passes.
- **Commit:** `feat(service): the state lists every account with its login`

### Task 7: add, sign in, remove and copy from a client
- **Files:** `internal/service/accountacts.go`, `actions.go`.
- **Test first:** `TestAccountActsNeedY`; `TestAccountActsAreTheBuilders` (an agent's pane, the stoker and a phone are refused); `TestAccountSignInArgv` (the tmux command holds `claude auth login` with the folder's `CLAUDE_CONFIG_DIR`, none for the default, and no token variable); `TestAccountRemoveRefusedWhileLive`; `TestAccountAddStartsASignIn`; `TestAccountCopyMCP`.
- **Run:** `go test ./internal/service -run TestAccount`.
- **Do:** acts `account:add`, `account:signin`, `account:remove`, `account:copy-mcp`. The sign-in runs in a tmux session `signin-<name>`, which ends with its command. The account lock of a start guards each act.
- **Done when:** the six tests pass.
- **Commit:** `feat(service): add, sign in, remove and copy accounts`
- Surface: credentials, process control.

### Task 8: a session moves to another account
- **Files:** `internal/service/move.go`, `lifecycle.go`, `cmd/matchblox/accounts.go`.
- **Test first:** `TestMoveKeepsTheConversation` (the argv resumes the id on the target, in the launch folder, with no prompt); `TestMoveRefusals` (same login, not signed in, no conversation, another agent than Claude Code, a changed pid, no `y`); `TestMoveCopyFailureLeavesTheAgent`; with tmux and a fake agent `TestMoveFallsBack`: the new agent ends at once, and the old account's conversation runs in the same pane.
- **Run:** `go test ./internal/service ./cmd/matchblox -run Move`.
- **Do:** the switch act with the session's own agent and an account is a move. The service copies and checks, then respawns the pane with `matchblox move-run`, a hidden command: it completes the copy, runs the agent on the target, and when that fails within 5 s runs it on the old account and says why.
- **Done when:** the four tests pass.
- **Commit:** `feat(service): a session moves to another account and keeps its conversation`
- Surface: process control.

### Task 9: the commands
- **Files:** `cmd/matchblox/accounts.go`, `life.go`, `main.go`.
- **Test first:** `TestSwitchActAccount` (`--account` without `--agent` takes the session's agent); `TestCliAccounts` (rows and `--json`); `TestCliAccountsCopyMCP`.
- **Run:** `go test ./cmd/matchblox -run 'SwitchAct|CliAccounts'`.
- **Done when:** they pass.
- **Commit:** `feat(cli): matchblox accounts, and switch --account`

### Task 10: the Accounts view
- **Files:** `internal/app/accountsview.go`, `devices.go`, `tabs.go`, `keys.go`.
- **Test first:** `TestAccountsOpensFromMachine`; `TestAccountsRows` (twin in `warn`, `no reading yet`, `not signed in`); `TestAccountsKeys` (`Enter`, `n`, `c`, `x`, `Esc`; a box runs on `y` only); `TestAccountsAddTwoInARow`; the view at 40, 80 and 200 columns has no line over the width.
- **Run:** `go test ./internal/app -run Accounts`.
- **Done when:** they pass.
- **Commit:** `feat(console): see, add, sign in and remove accounts under Machine`

### Task 11: the account line of A
- **Files:** `internal/app/lifeform.go`.
- **Test first:** `TestSwitchOpensAsBefore`; `TestSwitchPicksAnAccount`; `TestSwitchSameAgentIsAMove` (no start or extras line, the box says the conversation goes on); `TestSwitchWithOneAgentOpensOnAMove`.
- **Run:** `go test ./internal/app -run Switch`.
- **Done when:** they pass, with every older switch test.
- **Commit:** `feat(console): A moves a session to another account`

### Task 12: the pages say it
- **Files:** the docs, `DESIGN.md`, `CHANGELOG.md`, `www/index.html`.
- **Test first:** the docs tests of `cmd/matchblox` and `.github/scripts/landing-guard.sh`.
- **Done when:** both pass, and the lines the spec names are changed.
- **Commit:** `docs: accounts in the console`

### Task 13: the review
- `builder:review` on the whole branch, with the spec and the test command. Then the live check with two real logins, with the owner.

## Changes during build

- Tasks 6 and 7 are one commit: the rows and the acts share the name of the sign-in session.
- Task 7: an act of an account is refused from a caller with no known pane, from another desk and over a link. A security review of the commit named the first and the last.
- Task 7: a new account also gets the default's first-run mark, so its first session opens on the prompt.
- Task 8: the pane's part of a move is `internal/accounts/moverun.go`, beside the copy it finishes. It goes back when the agent ends with an error within 10 s, not 5 s: a busy machine starts an agent slowly.
- Task 9: `accounts copy-mcp` works on the files itself. The service takes account acts from a console only.

## Lens findings

- Engineering: more than eight files. Each new file holds one job, and the shared ones get a few lines, as another branch changes them now. No change.
- Engineering: Claude Code writes `.claude.json` often while sessions run. Task 2 reads it again before the replace. A write in the last millisecond can still be lost, as between two Claude Code sessions today.
- Engineering: regression of `A`. Task 11 keeps every older switch test and adds one for the first screen.
- Design: the sign-in warning in the copy box is long on a phone. The box wraps, as consent does.
- Architecture: an older service gets `account:` acts it does not know. The view shows only when the state has `Logins`.
- Architecture: an older service would read a move as a switch to the same agent and refuse it. No change.

## Spec to tasks

| Spec line | Task |
|---|---|
| Add an account with no environment variable | 7, 10 |
| Two folders with one login show it | 1, 6, 10 |
| Move with `A`; the next answer knows the conversation | 5, 8, 11, live check in 13 |
| The same with `matchblox switch` | 9 |
| Any key but `y` changes nothing | 7, 8, 10 |
| An idle move sends no turn | 8 |
| A failed copy or a new agent that ends goes back | 8 |
| Same login, or not signed in: refused | 8 |
| Sign in again on `default` | 7, 10 |
| Remove | 4, 7, 10 |
| No trust question | 3 |
| `c` copies what is missing | 2, 7, 9, 10 |
| The pages | 12 |
| Anti-goal: a conversation lost, or two agents on one | 5, 8 |
| Anti-goal: a token or link leaks | 1, 2, 6, 7 |
| Anti-goal: a copied sign-in replaces one that works | 2 |
| Anti-goal: words about limits | 12 |

## Cold read

Not cold-read: the owner asked for the build now, and the spec had its cold read.
