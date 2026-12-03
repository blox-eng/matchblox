Spec: docs/superpowers/specs/2026-12-01-review-before-push-design.md
Spec approved: 2026-12-01
Test command: go vet ./... && go test -race $(go list ./... | grep -v '/internal/demo$')
Plan approved: 2026-12-01 by the owner
Next: builder:build

# Review before push — implementation plan

The owner reads an agent's change like a pull request, at the desk or on the phone, before it leaves the machine.
Three slices, each shipped on its own: **A** desk review and the gate (Tasks 1–12), **B** Pocket review (Tasks 13–14), **C** learning (Task 15). Task 16 reviews the whole change.

## What the code has today (main at 48ed4836)

- The native desk is built. `D` (`internal/app/review.go`, `askReview`) respawns the agent seat with `matchblox frame --kind=review` (`internal/app/frame.go`, `internal/app/reviewpane.go`). The review pane loads the diff (`internal/app/reviewdiff.go`: `loadReview`, `reviewBase`, `parseNumstat`, `splitSections`, `parseSection`), shows escapes as text (`reviewVisible`), caps a file at `reviewMaxLines` 4000 / `reviewMaxBytes` 400 KiB, lists untracked files, holds comments in memory (`reviewComment`), and sends one paste through its own conn (`reviewSend`). It reviews this machine's sessions only. Its keys: `↑↓`, page keys, `]` `[`, `c` comment, `⏎` send or open, `esc` leave. Tests: `internal/app/review_test.go` (35 tests, hostile ones included: `TestReviewPasteHitsOnlyThatPane`, `TestDiffEscapeStaysVisibleText`, `TestReviewSendKeepsTextOutOfTmuxOptions`).
- The diff is of the working tree against the merge base: committed, uncommitted and untracked changes together.
- The service records the branch each session started from (`internal/service/startbranch.go`, `recordStartBranch`, called in `lifecycle.go` after a confirmed start) into `state.Doc.StartBranch`. The review reads it (`startBranch`).
- The list ranks sessions in `internal/app/sidestate.go` (`sideStateOf`, `needCount`); a ship that waits reaches NEEDS YOU through `shipOf` (`internal/app/boardcols.go`).
- `internal/service/matchcontext.go` (`matchLaunch`) wraps a match's agent in `env MATCHBLOX_CONTEXT=…`; its bundle folder is a fresh `os.MkdirTemp` each launch.
- `cmd/matchblox/gate.go` is the ssh forced command; `cmd/matchblox/docs_test.go` lists `internalCommands`.
- `proto.Hello.Client` is `ClientConsole`, `ClientPhone` or `ClientCLI`. `internal/push` names sessions by number in payloads.
- `internal/transport/lock_unix.go` has a file lock; `lock_other.go` locks nothing. `internal/app/theme.go` holds the flame tokens; `internal/app/siderow.go` draws list rows.
- Pocket has five belt layouts (`ios/MatchbloxKit/Sources/MatchbloxKit/BeltLayouts.swift`). Host git is 2.43.

## File map

- `go.mod`, `go.sum` (change) — `github.com/bluekeyes/go-gitdiff` (Task 1), `github.com/alecthomas/chroma/v2` (Task 9).
- `internal/review/model.go`, `words.go`, `gate.go`, `store.go`, `hooks.go`, `learn.go` (create) — the model and `Parse`, changed words, the gate and its facts, the store, the hook forwarders, like comments.
- `internal/review/*_test.go`, `internal/review/testdata/` (create) — their tests.
- `internal/filelock/` (create) — the file lock, moved from `internal/transport`.
- `internal/app/reviewdiff.go` (change) — reads the model of `internal/review` in place of `parseSection`.
- `internal/app/reviewpane.go` (change) — lit drawing, side by side, `n` `p` `v` `s` `y`, stored comments, stat bars.
- `internal/app/theme.go` (change) — the lit tokens, their one owner in Go.
- `internal/app/sidestate.go`, `boardcols.go`, `siderow.go` (change) — the review card and its rank.
- `internal/config/config.go`, `config.example.toml` (change) — `[review]`.
- `internal/state/state.go` (change) — `Reviews`, `Proposals`.
- `internal/service/reviews.go` (create) — the scan's verdict per match; the review acts.
- `internal/service/startbranch.go`, `internal/service/matchcontext.go` (change) — the base into the store; the match env.
- `cmd/matchblox/prepush.go` (create), `cmd/matchblox/docs_test.go` (change) — the hooks git runs in a match.
- `internal/proto/proto.go` (change) — review acts, `Result.Body`.
- `internal/push/payload.go` (change) — the review buzz.
- `ios/…` (change, slices B and C) — the Pocket session's files.
- `DESIGN.md`, `design/0021-wedge-against-ade.md`, `docs/keys.md`, `docs/review.md`, `mkdocs.yml`, `www/…`, `CHANGELOG.md` (change).

## Slice A — desk review and the gate

### Task 1: git's diff becomes the review model

**Files:** `go.mod`, `go.sum`, `internal/review/model.go`, `internal/review/model_test.go`, `internal/review/testdata/*.diff`
**Test first:** `TestParseKeepsGitsFacts`, one fixture each:
- a rename with edits → `Status: "renamed"`, old and new names, hunks;
- `Binary files a/x.png and b/x.png differ` → `Binary: true`, no hunks;
- `\ No newline at end of file` → `NoEOL` on the line before, no extra line;
- a quoted path `"b/caf\303\251.go"` → `café.go`;
- a mode change → both modes, no hunks;
- line numbers: context has old and new, removed has old only, added has new only;
- `@@ -38,6 +38,9 @@ func readSources()` → `Func: "func readSources()"`.
`TestParseKeepsBytes`: a line holding `\x1b]0;pwned\x07` comes back byte for byte (Task 9 escapes it when it draws).
**Run:** `go test ./internal/review -run TestParse -count=1` — before: does not build; after: passes.
**Do:** `Parse(diff []byte) ([]File, error)` wraps `gitdiff.Parse`. Types, all with JSON tags:
- `Review{Session, Repo, Branch, Base, Head, Upstream string; Note string; Commits []Commit; Files []File}`; `Commit{Hash, Subject string}`.
- `File{Old, New string; Status string ("added"|"deleted"|"renamed"|"copied"|"modified"); Binary, TooLarge bool; OldMode, NewMode uint32; Added, Removed int; Hunks []Hunk}`.
- `Hunk{OldStart, NewStart int; Func string; Lines []Line}`; `Line{Kind string ("ctx"|"add"|"del"); Old, New int; Text string; NoEOL bool; Marks []Span}`; `Span{From, To int}` (byte offsets in `Text`).
No git call in this file.
**Done when:** both tests pass.
**Commit:** `feat(review): git's diff becomes one review model`

### Task 2: the changed words are marked

**Files:** `internal/review/words.go`, `internal/review/words_test.go`
**Test first:** `TestMarksChangedWords`: removed `	if err != nil { return nil, err }`, added `	if err != nil {` → the removed line has one span covering exactly `return nil, err }` (no space before it); the added line has none. `TestNoMarksWhenLinesDiffer`: removed `x := 1`, added `log.Printf("skip")` → no marks. `TestMarksPairInOrder`: 2 removed then 3 added → pairs 1–1 and 2–2; the third added line has no marks.
**Run:** `go test ./internal/review -run TestMarks -count=1` — before: fails; after: passes.
**Do:** `Mark(h *Hunk)`. Pair each run of removed lines with the run of added lines after it, in order. Tokens: identifiers and numbers, single punctuation, runs of space. Edit script over tokens. Count shared tokens without space tokens; when they are under 40% of the longer line's non-space tokens, mark nothing. A span covers changed tokens joined across single spaces, trimmed of space at both ends. `Parse` calls `Mark` for each hunk.
**Done when:** the three tests pass.
**Commit:** `feat(review): changed words in a line are marked`

### Task 3: the desk review reads the model

**Files:** `internal/review/git.go`, `internal/review/git_test.go`, `internal/app/reviewdiff.go`, `internal/app/review_test.go`
**Test first:** in `internal/review` (temp repositories with a bare `origin`): `TestBaseMovedIntact` (the cases of today's `TestReviewBaseFallsBack` and `TestReviewBaseGone`, now on `review.Base`); `TestLoadCommitted`: `Load` diffs `<base>...HEAD`, three commits give three `Commit` in order, uncommitted edits are not in it; `TestRemoteHead`: after `git push origin HEAD` with no `-u`, the pushed hash (from `refs/remotes/origin/<branch>`, else `@{upstream}`); `TestRepoKey`: `git@github.com:acme/shop.git`, `https://github.com/acme/shop`, `ssh://git@host:22/acme/shop.git` → `acme/shop`, no `origin` → the folder name; `TestDefaultBranch`: `refs/remotes/origin/HEAD`'s branch, else `main`. In `internal/app`: `TestReviewShowsARename`: a renamed file with edits shows `old → new` and its hunks (today it shows two files). `TestReviewQuotedPath`: `café.go` shows by its name, not `"caf\303\251.go"`. `TestReviewMarksChangedWords`: the hunk of Task 2's fixture carries its marks into `reviewLine`. Every existing test of `internal/app/review_test.go` stays green (the regression guard: base, gone base, too large, untracked, escapes).
**Run:** `go test ./internal/review ./internal/app -count=1` — before: the new tests fail; after: all pass.
**Do:** `loadReview` and `loadReviewFile` run git as today, then `review.Parse`; `reviewFile` and `reviewLine` take their fields from the model (`reviewLine` gains `marks []review.Span` and keeps `text` through `reviewVisible`, shifting the marks to the visible text). `parseSection` and `splitSections` go. `reviewBase` moves to `review.Base(git func(args ...string) (string, error), recorded string) (against, sha string, gone bool)`, unchanged in behaviour. New in `internal/review/git.go`, for the hook and the service, which have no review pane: `Load(ctx, run gitscan.Runner, dir, base string) (Review, error)` (committed changes only: `git -c core.quotePath=false diff --no-color --no-ext-diff --no-textconv --histogram -M <base>...HEAD`, `git log --format=%h%x00%s <base>..HEAD`, `git rev-parse HEAD`), `RemoteHead`, `RepoKey`, `DefaultBranch`. `loadReview` also reads `git rev-parse HEAD` into `reviewDiff.head` and counts the uncommitted files (`git status --porcelain`) into `reviewDiff.dirty`.
**Done when:** the whole `internal/app` package passes.
**Commit:** `refactor(app): the desk review reads one review model`

### Task 4: the `[review]` settings

**Files:** `internal/config/config.go`, `internal/config/config_test.go`, `config.example.toml`
**Test first:** `TestReviewDefaults`: no section → `Gate "sensitive"` and the spec's ten labels with their globs. `TestReviewLabelReplaces`: `[review.surfaces] ci = ["build/**"]` → `ci` is `["build/**"]`, `auth` keeps its default. `TestReviewRepoStop`: `[review.repos."acme/shop"] gate = "every"` → `StopFor("acme/shop") == "every"`, others `"sensitive"`. `TestReviewBadStop`: `gate = "strict"` → error `review.gate is "strict": use off, sensitive, careful or every`.
**Run:** `go test ./internal/config -run TestReview -count=1` — before: fails; after: passes.
**Do:** `Review{Gate string; Repos map[string]RepoReview; Surfaces map[string][]string}`; `RepoReview{Gate string}`; `(Review) StopFor(repo string) string`; `(Review) SurfacesOrDefault() map[string][]string`. The default globs are one Go literal, their only owner. `config.example.toml` shows the section.
**Done when:** the four tests pass.
**Commit:** `feat(config): a review section sets when a push waits`

### Task 5: approvals and comments are kept per repository and branch

**Files:** `internal/review/store.go`, `internal/review/store_test.go`
**Test first:** `TestApprovalBindsOneHead`: approve `3f9a2c1` → approved; `8b0e4d2` → not. `TestUnsentCommentsSurvive`: two comments, open the store again (a relaunched match) → both there, unsent. `TestSendMovesComments`: `Sent(head)` moves them under `sent at <head>`; a new head lists them there. `TestSendTwiceIsOneSend`: a second `Sent` with none unsent → `ErrNothingToSend`. `TestTwoApprovalsAtOnce`: two goroutines approve one head → one record, no error. `TestDiscardNeedsYes`: `Discard(head, "")` → error, comments kept; `Discard(head, "yes")` → cleared. `TestHistoryIsPerRepo`: entries of `acme/shop` never show in the store of `acme/web`. `TestBaseIsKeptOnce`: `SetBase("main")` then `SetBase("dev")` → `Base()` is `main`.
**Run:** `go test ./internal/review -run 'TestApproval|TestUnsent|TestSend|TestTwoApprovals|TestDiscard|TestHistory|TestBaseIsKept' -race -count=1` — before: fails; after: passes.
**Do:** `Open(root, repo, branch string) (*Store, error)`; `root` is `<matchblox state>/reviews`. Files: `<root>/<repo with / as %2F>/<branch with / as %2F>.json` (approvals, comments) and `<root>/<repo…>/history.jsonl` (one `Entry{Repo, Branch, Head, Files []string, Comments []Comment, Kind ("send"|"ok"), At}` per send or approval). Writes: temp file and rename, under a file lock in a new package `internal/filelock` (the code of `internal/transport/lock_unix.go` and `lock_other.go` moved there; `internal/transport` imports it). Methods: `SetBase(base)` (writes only when no base is kept), `Base() string`, `Comment(c)`, `Unsent(head)`, `Sent(head)`, `Approve(head, from string)` with `from` `"desk"` or `"pocket"`, `Approved(head) bool`, `Discard(head, typed string)`, `History() []Entry` (this repository's). `Comment{File string; Line int; Side ("old"|"new"); Code string (the source line); Text string; Head string; At time.Time}`.
**Done when:** the eight tests pass.
**Commit:** `feat(review): approvals and comments outlive a match`

### Task 6: the gate's verdict for one head

**Files:** `internal/review/gate.go`, `internal/review/gate_test.go`
**Test first:** `TestGateTable`, one row per trigger and stop of the spec's table:
- `.github/workflows/test.yml` changed → `sensitive` waits, why `ci .github/workflows/test.yml`; `off` goes.
- `web/package-lock.json` changed → waits at `sensitive` (`lockfiles`; a pattern with no `/` matches the base name at any depth).
- `auth/token.go` at the root → waits (`auth`; `**` matches zero or more segments).
- `limits/sources_test.go` deleted → waits (`tests`); `foo/test/x.js` deleted → waits; `src/testing.go` deleted → goes.
- `Facts.Rewrites` → waits at `sensitive` (`history`).
- 301 changed lines (added plus removed) → waits at `careful` (`size`), goes at `sensitive`.
- a path in `Facts.Commented` → waits at `careful` (`yours`).
- `Facts.ToDefault` → waits at `careful` (`default-branch`).
- a one-line change → waits at `every` only (`every`).
`TestGateWhyIsLowerCase`: each label matches `^[a-z-]+$`. `TestFactsFromRemote`: remote branch at a commit that is not an ancestor of `HEAD` → `Rewrites`; branch equals the default branch → `ToDefault`.
**Run:** `go test ./internal/review -run 'TestGate|TestFacts' -count=1` — before: fails; after: passes.
**Do:** `Decide(stop string, r Review, f Facts, surfaces map[string][]string) Verdict`; `Facts{Rewrites, ToDefault bool; Commented []string}`; `Verdict{Waits bool; Why []Reason}`; `Reason{Label, Path string}`. Test files: base name matches `*_test.*`, `*.test.*` or `*.spec.*`, or a path segment is `test` or `tests`. `FactsFor(ctx, run, dir string, r Review, history []Entry) Facts` reads the remote branch head, the default branch and the last 5 history entries of this repository; the scan and the hook both call it, so the card and the hold agree. The hook then overrides `Rewrites` and `ToDefault` from git's ref lines on stdin.
**Done when:** the three tests pass.
**Commit:** `feat(review): the gate says if a push waits, and why`

### Task 7: a match's push waits for the review; every other hook still runs

Surface: an agent's tools
**Files:** `cmd/matchblox/prepush.go`, `cmd/matchblox/prepush_test.go`, `cmd/matchblox/docs_test.go`, `internal/review/hooks.go`, `internal/service/matchcontext.go`, `internal/service/startbranch.go`, their tests
**Test first** (temp repo with a bare remote):
- `TestHoldStopsAMatchPush`: match env; a commit touching `.github/workflows/x.yml`; `git push` fails; stderr has `push waits: review waits in NEEDS YOU · why: ci · head <short>`.
- `TestApprovedHeadGoes`: approve the head → the push goes; a new commit → waits again.
- `TestOwnPushGoes` (hostile, the owner's push): same repo, no match env → the push goes; `prepush` never runs.
- `TestRepoHookStillRuns` (hostile): the repo's `pre-push` exits 1 → the push fails with that hook's message even with an approved head; it gets the same args and stdin. Run with the hook in `.git/hooks`, with `core.hooksPath=.husky` in the repo config, with `core.hooksPath` in the global config, and inside a linked worktree.
- `TestOtherHooksStillRun` (hostile): the repo's `pre-commit` exits 1 → a commit in the match fails; its `commit-msg` still edits the message.
- `TestNoLoopOnOwnFolder`: the repo's `core.hooksPath` is the match hooks folder itself → no recursion, the gate still decides.
- `TestHoldNoMatchEnvGoes`: `MATCHBLOX_MATCH` unset → the forwarders only run the repo's hooks.
- `TestStartBranchGoesToTheStore`: `recordStartBranch("ux-pass", "main")` for a session on branch `ux-pass` → that store's base is `main`; a second call with `dev` leaves it. `TestKeepsOtherGitConfigEnv`: service env `GIT_CONFIG_COUNT=1` with one pair → the match gets count 2 and both pairs.
- `TestLaunchEnvAddsHold`: `matchLaunch`'s argv holds `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=core.hooksPath`, `GIT_CONFIG_VALUE_0=<state>/hooks`, `MATCHBLOX_MATCH=<bundle>`, `MATCHBLOX_REVIEWS=<state>/reviews`, and still `MATCHBLOX_CONTEXT`; the base is recorded.
**Run:** `go test ./cmd/matchblox ./internal/service -run 'TestHold|TestApprovedHead|TestOwnPush|TestRepoHook|TestOtherHooks|TestNoLoop|TestLaunchEnv|TestStartBranchGoes|TestKeepsOtherGit' -count=1` — before: fails; after: passes.
**Do:**
- `<state>/hooks/` holds one forwarder per hook name of githooks(5), each `exec <absolute path of the running matchblox (os.Executable)> prepush <name> "$@"`. The service writes it on start and when the binary path changes.
- `matchblox prepush <name> [args]`: (1) find the repo's own hooks folder by running `git config core.hooksPath` with `GIT_CONFIG_COUNT` removed from the env (covers repo, worktree, global and included config), relative to `git rev-parse --show-toplevel`; else `$(git rev-parse --git-common-dir)/hooks`. If that folder is ours, skip step 2. (2) Run the repo's hook of that name with the same args and stdin, if it exists and is executable; exit with its code when it fails. (3) Only for `pre-push` with `MATCHBLOX_MATCH` set: load config (`config.Path()`), `review.Load`, `FactsFor` with stdin's ref lines, the store from `MATCHBLOX_REVIEWS`; exit 1 with the message when `Decide` waits and the head is not approved. No service call: the hold decides when the service is down.
- `matchLaunch` adds the env. It keeps any `GIT_CONFIG_COUNT` already in the service's env: our key goes at the next index and the count grows by one.
- The base: `recordStartBranch` (`internal/service/startbranch.go`) also calls `Store.SetBase` for the session's repository and branch, so the hook, which has no service, reads the same base the desk review reads. `SetBase` keeps the first record. No record → `review.Base`'s fallbacks.
- Forwarders are written by `review.WriteHooks(dir, exe string) error`, which the service calls on start and the tests call directly.
- `prepush` joins `internalCommands`.
**Done when:** the ten tests pass.
**Commit:** `feat: a match's push waits for the owner's review when the gate says so`

### Task 8: the service knows which matches wait, and which pushed without review

**Files:** `internal/state/state.go`, `internal/service/reviews.go`, `internal/service/reviews_test.go`
**Test first:** `TestScanMarksAWaitingReview`: a match head with a `ci` change → `Doc.Reviews` has one `Summary{Session, Repo, Branch, Head: "3f9a2c1", Commits: 3, Files: 4, Added: 212, Removed: 38, Why: [{ci, .github/workflows/test.yml}], State: "waits"}`. `TestScanDiffsOnlyOnNewHead`: the same head on two scans → `git diff` runs once (the cheap `rev-parse` calls run each scan). `TestPushedWithoutReview`: `RemoteHead` equals a head that waits and has no approval → `State: "pushed-unreviewed"`. `TestApprovedIsNotListed`: an approval on the same head drops the entry on the next scan. `BenchmarkScan50`: 50 fake matches, no new head, one scan. `TestNoDiffTextInState`: the JSON of `Doc.Reviews` holds no line text of the diff.
**Run:** `go test ./internal/service -run 'TestScan|TestPushedWithout|TestApprovedIs|TestNoDiffText' -bench BenchmarkScan50 -count=1` — before: fails; after: passes.
**Do:** `review.Summary` as in the test. On each scan, for each match whose session has a checkout: `rev-parse HEAD` and `RemoteHead`; when either changed since the last scan, or the store file or the config changed (mtime), run `Load`, `FactsFor`, `Decide` and the store; keep the result per session in memory. `Doc.Reviews []review.Summary`. The diff text stays out of `Doc`; consoles ask for it (Task 10).
**Done when:** the five tests pass.
**Commit:** `feat: the service knows which match's push waits for a review`

### Task 9: the review draws the change, lit

**Files:** `go.mod`, `go.sum`, `internal/app/reviewpane.go`, `internal/app/review_test.go`, `internal/app/theme.go`, `internal/app/testdata/review/*`, `DESIGN.md`
**Test first** (golden files in a new `internal/app/testdata/review/`, written with the package's `-update` flag, whose help text this task widens to name the review goldens, and the true-colour profile `screens_test.go` sets):
- `TestReviewFileListBars`: the file list shows each file with `+n −n`, a five-cell stat bar and `○` `✓` `✎`, then the commits.
- `TestReviewDrawsLit`: the spec's `limits/sources.go` hunk at 120 columns → two gutters, ember added rows with a flame-amber `+`, ash removed rows with `−`, changed added words bold flame-core on the word wash, changed removed words struck ash, syntax in the cool tones, unchanged runs folded to `⋯ 23 unchanged lines`.
- `TestReviewSideBySide`: 160 columns with side by side on → old left, new right, empty fill for one-sided lines.
- `TestDiffEscapeStaysVisibleText` (today's) still passes with colour on.
- `TestLitTokensHaveOneOwner`: reads the repository; no hex of the lit set appears in `internal/app` outside `theme.go`.
- `TestLitContrast`: each text token on its row reaches 4.5:1, dark and light.
**Run:** `go test ./internal/app -run 'TestReviewFileList|TestReviewDraws|TestReviewSideBy|TestDiffEscape|TestLit' -count=1` — before: fails; after: passes.
**Do:** `reviewLine`, `reviewDiffRows` and `reviewFileList` draw from the model with the lit tokens. Syntax: `chroma/v2` lexer by file name, tokens mapped to four tones. Dark values: ember row `#22180D`, ember gutter `#2B1E0F` / `#B98F44`, sign `#F5A54A`, word wash `#5A3510` with `#FFD27A` bold; ash row `#17171A`, ash gutter `#1D1D21` / `#8A8C96`, ash sign `#8E96A8`, ash text `#8C8A88`, ash word `#2C2D33` / `#9A9CA6` struck; hunk `#161A22` / `#8E96A8`; syntax keyword `#A9B6CC`, string `#B9C79E`, function `#F2EADB`, comment `#9A907F`. Light values: drawn on the canvas for the owner, who picks them before this task merges; `TestLitContrast` checks the pick. `DESIGN.md` gets a "Diff" section with each token's two values.
**Done when:** the six tests pass, and the whole `internal/app` package.
**Commit:** `feat: the review draws a change lit: new code burns, old code is ash`

### Task 10: the review keeps comments, and `y` is ok to push

Surface: an agent's tools
**Files:** `internal/app/reviewpane.go`, `internal/app/review_test.go`, `internal/proto/proto.go`, `internal/service/reviews.go`, `internal/service/reviews_test.go`
**Test first:**
- `TestStaleHeadRefused` (hostile, first): `review-ok` names `3f9a2c1` while the match is at `8b0e4d2` → `ux-pass has a newer commit · review it first`; no approval is stored.
- `TestReviewNewKeys`: `n` `p` hunks, `v` viewed (`✓` in the list), `s` side by side; `s` under 160 columns says `side by side needs 160 columns` in the foot.
- `TestCommentsOutliveThePane`: two comments, `esc`, `D` again → both are there, unsent (they went to the service with `review-comment`).
- `TestYWithNoCommentApproves`: `y` → `review-ok` with the head; the store approves it; one paste `review ok · push 3f9a2c1`.
- `TestYWithCommentsAsks`: `y` with two comments → `discard 2 comments and push? type yes`; `yes` discards and approves; anything else keeps them.
- `TestYSaysWhatStaysOut`: with two uncommitted files the foot after `y` reads `ok to push 3f9a2c1 · 2 files not committed stay out of it`.
- `TestNewHeadShowsSentComments`: a new head lists the earlier comments under `sent at <old head>`.
- Today's `TestTwoCommentsSendOnePaste`, `TestReviewPasteHitsOnlyThatPane`, `TestReviewSendKeepsTextOutOfTmuxOptions` stay green; a send also marks the stored comments sent.
**Run:** `go test ./internal/app ./internal/service -run 'TestStaleHead|TestReviewNewKeys|TestCommentsOutlive|TestYWith|TestYSays|TestNewHead|TestTwoComments|TestReviewPaste|TestReviewSendKeeps' -count=1` — before: the new tests fail; after: all pass.
**Do:** acts served in `internal/service/reviews.go`: `review-comment:<pane>`, `review-comments:<pane>` (read), `review-ok:<pane>`, `review-discard:<pane>`, each with `Act.Text` holding JSON `{head, …}`; the service checks the pane is that session's and the head is current, writes the store, and pastes the `review ok` line through `paste.go`. `proto.Result` gets `Body json.RawMessage` for the read. The pane keeps its own send path.
**Done when:** the listed tests pass, and the whole `internal/app` package.
**Commit:** `feat: a review keeps its comments, and y lets the agent push`

### Task 11: the review card in NEEDS YOU

**Files:** `internal/app/sidestate.go`, `internal/app/boardcols.go`, `internal/app/siderow.go`, `internal/app/model.go`, their tests
**Test first:**
- `TestReviewCardInNeedsYou`: a waiting `Summary` → `sideNeed`; rows `review waits · 3 commits · 4 files +212 −38` and `why  ci .github/workflows/test.yml`; `needCount` counts it.
- `TestPushedWithoutReviewCard`: `pushed without review · head 3f9a2c1 · D review it now`.
- `TestReviewIsNotHeld`: a waiting review never shows in HELD; no row says "held".
- `TestDeskReadsReviews`: the desk console's hello sends `Reads: ["review"]`.
**Run:** `go test ./internal/app -count=1` (the whole package: rank and counts change) — before: the four fail; after: all pass.
**Do:** `reviewOf(s)` beside `shipOf`; `sideStateOf` returns `sideNeed` when a review waits; the two card lines in `siderow.go`. `proto.Hello` gets `Reads []string`.
**Done when:** the whole `internal/app` package passes.
**Commit:** `feat: a review that waits shows in NEEDS YOU, with why`

### Task 12: the words outside the app

**Files:** `design/0021-wedge-against-ade.md`, `docs/keys.md`, `docs/review.md` (new), `mkdocs.yml`, `www/` (one landing line), `CHANGELOG.md`
**Test first:** `TestDocsNameReviewKeys` in `internal/docscheck`: the keys page lists `D`, `c`, `⏎`, `y`, `s`, `v`, and the review page names `[review]`, its four stops and the hold's message.
**Run:** `go test ./internal/docscheck -count=1` — before: fails; after: passes. Then the landing guard with slice A's pull request title (`feat: …`) and body — passes.
**Do:** non-goal 3 gets the spec's wording. The landing gets one line: an agent's change waits for your read before it leaves your machine.
**Done when:** the docs test and the landing guard pass.
**Commit:** `docs: a review before the push, and when a push waits`

## Slice B — Pocket review

### Task 13: Pocket can read a review and act on it

Surface: secrets; authentication
**Files:** `internal/proto/proto.go`, `internal/proto/proto_test.go`, `internal/service/reviews.go`, `internal/push/payload.go`, their tests
**Test first:**
- `TestReviewOverTheConsole`: a console that sent `Hello.Reads: ["review"]` gets the full model for `review:<pane>`.
- `TestOlderConsoleGetsNoReviews`: a hello with no `Reads` gets no review cards and no review buzz.
- `TestReviewBuzzHasNoCode` (hostile): the buzz for a waiting review holds the session number, the counts and the why labels; the diff line `AWS_SECRET=abc` and every file path are absent from the payload's plain text, before it is encrypted.
- `TestPocketOkBindsTheHead`: Task 10's stale-head refusal, through an act from a console whose hello has `Client: ClientPhone`; the store records `from: "pocket"`.
- `TestOneBuzzPerHead`: a new waiting head sends one review buzz; later scans of the same head send none.
**Run:** `go test ./internal/proto ./internal/service ./internal/push -run 'TestReviewOver|TestOlderConsole|TestReviewBuzz|TestPocketOk|TestOneBuzz' -count=1` — before: fails; after: passes.
**Do:** review kinds go only to a console whose hello `Reads` holds `review` (Task 11 adds the field). The buzz kind `review` names the session by number, as other buzzes do; the phone shows the name.
**Done when:** the five tests pass.
**Commit:** `feat: Pocket reads a review and sends its comments or its ok`

### Task 14: the REVIEW belt on Pocket

Surface: authentication
**Files:** `ios/MatchbloxKit/…/BeltLayouts.swift`, `ios/MatchbloxKit/…` (review navigation and state, testable), `ios/Matchblox/…` (screens), `ios/MatchbloxKit/Tests/…`
**Test first** (in `MatchbloxKit`, which `make test` runs): `testReviewIsTheSixthLayout`; `ReviewNavTests`: card → files; back from files → NEEDS YOU; back from finish → files; leaving REVIEW picks the layout picked before; a chat key opens the session by id. `ReviewHeadTests`: one detent moves one hunk. `ReviewFinishTests` with a stub of the Face ID check (a protocol over `LAContext`): ok with comments reads `discard 2 comments and push` and asks a confirm; both ask the stub before the act; a failed check sends nothing. `ReviewOfflineTests`: host out of reach → `ws-1 is not reached · the review stays in NEEDS YOU`. Colours come from the lit tokens of `DESIGN.md` (one Swift file holds them).
**Run:** `cd ios && make test` — before: fails; after: passes.
**Do:** the Pocket session builds this task; it owns these files and the TestFlight loop. Screens follow the canvas. The drawer keeps today's look; REVIEW joins it.
**Manual script (TestFlight, the owner):** buzz → Review opens files; roll the head: one hunk per detent; tap line 42, press the head, say a comment, `⏎`; finish → send; the agent's pane gets the paste. New commit → review → ok to push → Face ID → the pane gets `review ok`.
**Done when:** `make test` passes and the owner runs the manual script on TestFlight.
**Commit:** `feat(ios): review a change on Pocket, one hunk a detent`

## Slice C — learning

### Task 15: a third like comment proposes a rule

**Files:** `internal/review/learn.go`, `internal/review/learn_test.go`, `internal/service/reviews.go`, `internal/proto/proto.go`, `internal/state/state.go`, `internal/app/sidestate.go`, `internal/app/siderow.go`; Pocket's card by the Pocket session
**Test first:** `TestThirdLikeCommentProposes`, one repository's history with: "Skipped with no word. Say which file and why." · "This fails silently — say which file failed and why." · "No message when the file is skipped: name the file and the reason." → one proposal holding the three. `TestUnlikeDoesNotJoin`: "Rename this variable to count." joins no cluster. `TestTwoDoNotPropose`. `TestOtherRepoDoesNotCount`. `TestNoLeavesAllAsItWas`: `n` writes only a dismissal of that cluster (`<repo>/proposals.json`); the store's comments and history, the config and `AGENTS.md` are byte for byte the same; the next scan proposes it no more. `TestYesStartsAMatch`: `y` sends today's `new:session` act with `Branch: "rule/<slug>"` and a prompt naming the rule, the three comments and the place the owner picked; nothing else changes.
**Run:** `go test ./internal/review ./internal/app -run 'TestThirdLike|TestUnlike|TestTwoDo|TestOtherRepo|TestNoLeaves|TestYesStarts' -count=1` — before: fails; after: passes.
**Do:** keywords of a comment: lower-case words, minus the stop words `a an the and or but no not with which when what this that it is are was be to of in on for at by as so do does`, each with one of `ing`, `ed`, `ly`, `s` cut from its end (word over the suffix by 2 letters or more), then a doubled last consonant made single. A comment joins a cluster of its repository when it shares 2 keywords or more with any member. A cluster of 3 makes one proposal (`Doc.Proposals`, sent to consoles that read `review`). The card has `1` `2` `3` for the place (`AGENTS.md` line, guard, gate trigger; `1` is picked first), `y` and `n`.
**Done when:** the six tests pass.
**Commit:** `feat: a comment you keep writing becomes a rule you approve`

### Task 16: review the whole change

**Do:** load `builder:review`. Spec: `docs/superpowers/specs/2026-12-01-review-before-push-design.md`. Test command: the header's. The hostile tests of Tasks 7, 9, 10 and 13 still pass. Grep the diff against the machine's deny-list. Run the landing guard.
**Done when:** the review has no open Critical or Important finding and no open check on a touched surface.

## Lens findings

- Scope: two new parts — the `review` package and the `prepush` hooks; the desk review is extended, not rebuilt. The hooks must decide without the service (git runs them).
- Scope: `chroma/v2` (pure Go, MIT) is new; the owner ruled syntax colours in and nothing in the module highlights code.
- Scope: delta, diffnav and difftastic are not used — the spec's ruling.
- Architecture: one owner per fact. git owns the diff; `internal/review` the model, the facts and the verdict; the store (per repository and branch, under the matchblox state) approvals, comments and history; the service which match waits; consoles draw and send acts. The hooks read git, config and the store, never the service.
- Architecture: production failures — the service down at push time (Task 7 decides alone); a relaunched match (Task 5 keys by repository and branch); a repo that sets `core.hooksPath` (Task 7 forwards every hook); a push without `-u` (Task 3 reads `refs/remotes/origin/<branch>`).
- Architecture: the card and the hold agree because both call `FactsFor` (Task 6).
- Architecture: two approvals at once, and a send twice — Task 5. A client that cannot read reviews — Task 13.
- Tests: regression — list rank and counts (Task 11 runs the whole `internal/app` package); `matchLaunch`'s argv (Task 7 keeps `MATCHBLOX_CONTEXT`); `gate` untouched (Task 7 adds a new command).
- Performance: per scan, two `rev-parse` per match; a full diff only on a new head (Task 8). A diff is capped per file (Task 3). Scale: tens of matches per host; above that unknown — the cheapest check is timing the scan with 50 fake matches in `reviews_test.go`, added to Task 8 as `BenchmarkScan50`.
- Design: every state — loading, empty, each error, success — Tasks 3, 9, 10, 11; "waits", never "held" — Task 11.
- Tools for agents: the hooks change the agent's `git push`; the docs and the hold's message say so (Tasks 7, 12). Send and ok are the person's acts.

## Spec check

| Spec line | Task |
|---|---|
| `D` shows files with stat bars, a lit hunk, side by side at 160 | Task 9, Task 11 |
| `\033]0;pwned\007` shows as text | Task 9 |
| two comments and `⏎` → one message to that pane only | Task 10 |
| `sensitive` makes a workflow change wait; card says `why  ci` | Task 7, Task 11 |
| `off` lets it go; a repository at `every` waits on one line | Task 4, Task 6 |
| the owner's own push goes with no wait | Task 7 |
| a repository's own pre-push hook runs and can fail the push | Task 7 |
| after `y` the pane gets `review ok`, the push goes; a new commit waits | Task 7, Task 10 |
| `--no-verify` shows `pushed without review` | Task 3, Task 8, Task 11 |
| Pocket: buzz → files, one hunk a detent, press comments, finish sends | Task 14 |
| Pocket: ok asks Face ID; a newer head refuses | Task 10, Task 13, Task 14 |
| Pocket: `ws-1 is not reached` | Task 14 |
| no diff text in a relay payload | Task 8, Task 13 |
| `DESIGN.md` names the lit tokens; TUI and Pocket draw only from them | Task 9, Task 14 |
| non-goal 3 reads the new wording | Task 12 |
| a third like comment proposes; `y` starts a match; `n` changes nothing | Task 15 |
| Anti-goal: a push that should wait goes out unseen | Task 7, Task 8 |
| Anti-goal: the owner's own push waits | Task 7 |
| Anti-goal: a repository hook replaced or skipped | Task 7 |
| Anti-goal: one tap approves an unopened push | Task 13, Task 14 |
| Anti-goal: comments lost without a confirm | Task 5, Task 10 |
| Anti-goal: Pocket approves a head it did not see | Task 10, Task 13 |
| Anti-goal: escape sequences run | Task 9 |
| Anti-goal: code reaches the relay | Task 8, Task 13 |
| Anti-goal: learning changes a rule with no `y` | Task 15 |
| Surface secrets | Task 13 |
| Surface authentication | Task 10, Task 13, Task 14 |
| Surface an agent's tools | Task 7, Task 10 |
| Surface CI (a trigger only) | Task 6 |

## Calls

- The native desk is built on main; this work extends its `D` review, as the spec's ruling of 2026-11-27 says.
- `internal/service/matchcontext.go` has working-tree changes that are not this work's. Task 7 starts from `main` in its own worktree and touches only `matchLaunch`'s env and the base record.
- Slice B's Swift task and slice C's Pocket card belong to the Pocket session, after Task 13 merges.
- The like-comment rule (2 shared keywords) is a first guess, tuned on the owner's real comments after slice C ships.

## Changes during build

- 2026-12-01: the plan was written against a stale checkout (v0.59). On main (v0.72) the native desk and its `D` review exist, and the service records start branches. Slice A now extends `internal/app/reviewdiff.go` and `reviewpane.go` (Tasks 3, 9, 10, 11 rewritten), moves `reviewBase` into `internal/review`, and records the hook's base from `recordStartBranch`. Scope and done-when lines are unchanged. Approved by the owner, 2026-12-01.

- 2026-12-01, Task 2: `TestMarksChangedWords` asked for a span without the trailing `}`, which the token rules cannot give (the added line has no `}`). The expectation now covers `return nil, err }`. The spec leaves the method to the builder.

- 2026-12-01, Task 8 (after its check failed): the scan re-derived the hold's decision and stayed silent on a force push, an unreviewed push under a newer commit, and git errors. Change: (1) one decision function in `internal/review` (`Judge`) that the hold and the scan both call, the hold with the remote's answer (`ls-remote`), the scan with the clone's remote-tracking refs; (2) the hold records each push it lets through (`Store.Pass(remoteRef, sha)`); (3) the scan measures a branch on the remote from its last approved or passed ancestor (else the merge base with the default branch), and a remote head with no approval or pass that the gate would hold is `pushed-unreviewed`; a remote head that is not a descendant of the last pass is a rewrite; (4) a git error gives a `cannot-read` summary with its reason, never nothing; a per-match timeout; (5) the scan runs git only for a match whose refs or HEAD changed (stat of the git dir's `HEAD`, `logs/HEAD`, `packed-refs`, `refs/remotes/<remote>/<branch>`). Scope and done-when lines unchanged.

- 2026-12-01, security review of the scan: the scan runs no network git (a match's repo config can name commands for git to run), and reads with fsmonitor, hooks, external diff, ssh and every transport off. That a tag pushed with `--no-verify` is out of the scan's reach: done in docs/review.md. Each remote's default branch and its commit are recorded once, at the first launch, before the agent runs, and never overwritten (the hold records nothing); the scan always judges the default branch from that record, never from `<remote>/HEAD`.

- 2026-12-01, security review: an ok counts only for the remote and ref it was given for (`refs/heads/<branch>` on its push remote). The checker's "an ok holds when the remote branch has another name" is dropped: it let an ok given on a branch settle a push of the same head to the default branch or as a tag. `git push origin feat:topic` waits after an ok for feat, on purpose.

- 2026-12-01: the owner ruled the gate's threat model (spec Rulings): honest mistakes. Declined on that ruling: the per-repository quiet-start marker finding (an agent would have to push a new repository's branch before the first scan, on purpose). Fixed instead: the default-branch baseline moves forward when the remote-tracking ref's reflog says `fetch`, so others' work on main is never a card; only `update by push` moves are judged.

- 2026-12-01: security review of 754ddd8d — declined on the threat-model ruling: a reflog-inferred fetch replacing the recorded anchor, and fetch entries taken at their word (both need a forged reflog). Kept for the next fix round: a reflog read capped at 100 entries can hide an honest unreviewed push older than the window.

- 2026-12-02, Task 15: the checker measured the keyword rule on 20 realistic comments: 0 of 3 real repeats found, 2 false rules (chaining through common words). The owner ruled a model proposes (spec Rulings). Task 15 is reworked: `review.Proposer` runs the agent CLI headless with no tools, the comments fenced as data, JSON out, validated; at most one call per repository per 10 minutes after a send; a failed call is logged and retried on the next send. Also fixed: a unique slug (no `rule/rule` collision), and the first message gives each comment room.

- 2026-12-02, Task 15 fix: a typed first message stays at 500 characters; the rule's brief is the service's own (`Act.Brief`, never on the wire) and goes up to 1200 (`proto.CheckBrief`). Security review: a rule with a control, format or bidi character is dropped; the card draws the rule and the comments as visible text.

- 2026-12-02: review round 1 fixed (a20eb9f2..9b924987). The owner kept the hook forwarders for every hook name (a 50-commit rebase in a match ≈ 1 s): a repository hook added mid-session must still run.

- 2026-12-03, Task 14: "back from files → NEEDS YOU" becomes "back from files → home (`onClose`)". Home is being replaced by one list, so the review is one view, `ReviewEntry(review:host:onClose:)`, that home calls from its review row and that hands back with `onClose`; a chat key hands back the session's id. The REVIEW belt is offered in the drawer only while a review shows (`BeltLayout.picked` elsewhere), and is never saved as the person's pick. The head's detents reach the review through `HeadDriver.onNotches`, before any speed, so one detent is one hunk. The wire is pinned by a Go-written vector, `testdata/phone/review.json` (`TestReviewWireMatchesTheVector`), which the Kit tests decode.

- 2026-12-04, Task 14 after the owner's TestFlight ride: a comment opens in place under its line, never on a page of its own. A tap on a line, or a press of the head, opens that line's comment with its text to edit, or a new one; one comment a line; an emptied comment is taken away (`review-comment:` with no text); ✕, back or a tap off the lines closes it unsaved. A new comment still moves on to the next hunk; an edit stays. Kept comments show under their lines with a marker, as a count on each file, and on Finish. `BOX` keeps the review's place (screen, hunk, line, by head) and opens the box; the review opens there again. A back from the box straight into the review needs the router: `Router.box()` drops the open session today.

## Cold read

Cold read: 2026-12-01, 2 fresh readers. Blocker 3, major 19, nit 16. Fixed 35, contested 0, for the person 1, declined 2. Second read: 21 left (blocker 2, major 12, nit 7), listed for the owner with the approval request.

- For the person: building before the native desk (Calls, first line).
- Declined (nit, Task 16): the deny-list is outside the repository on purpose; the reviewer of this machine reads it.
- Declined (nit): "Cold read: pending" was the placeholder for this record.
- Second read: the owner approved the plan with the 21 fixes proposed in the chat on 2026-12-01; they are in the tasks above (base record, lit contrast, task order, store base, `internal/filelock`, scan refresh, benchmark, session to pane, `Result.Body`, desk `Reads`, Pocket's `from`, one buzz per head, remembered `n`, place keys, light values on the canvas, test placement, golden folder, `WriteHooks`, `GIT_CONFIG_COUNT`, `docs/review.md`).
