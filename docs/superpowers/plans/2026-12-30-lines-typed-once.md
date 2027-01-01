Spec: docs/superpowers/specs/2026-12-30-sessions-talk-switch-start-design.md
Spec approved: 2026-12-30
Test command: go test ./...
Plan approved: 2026-12-30 by the owner (with the spec: "after you spec it continue")
Next: builder:build

# Plan: a line between sessions is typed once (pull request 1 of 3)

**Goal:** a session or the stoker sends a line to a session. The line is
typed at most once. A line that does not go is never typed again: the
host presses Enter for it when the prompt holds exactly that line, or
tells the sender. The sender and the peer log hear what happened.

The spec ships as three pull requests. This plan is the first: "A line
between sessions" and "Codex and Claude". The switch and the start get
their own plans.

**What the evidence shows** (peer log and transcripts, 2026-12-28 to 30):

1. A line is typed into a Claude session that began its turn seconds
   before. The sample still says that it rests, and nothing reads the
   live screen for the agent's working line.
2. The line does not show in the prompt within `peerShowWait`. `typeLine`
   presses `C-u`, which does not remove it, and reports "cleared".
3. The line goes back to the inbox and is typed again, up to `peerTries`
   times. The session later takes one message with 3 to 5 copies.
4. A send that is typed and cleared is logged as `inbox`/`queued`; a
   refused send is not logged.

**Architecture:**

- `peerWait` also reads the live screen for the working line
  (`said`'s `workingRe`). A session that works takes no typed line.
- `typeLine` no longer clears a line that did not show, and no longer
  clears after a refused Enter. It tells its caller that the line is
  left in the prompt.
- New: the service keeps one `leftLine` a pane: the line, its sender's
  item, the agent's pid and start, and a count of rests. While a pane has
  one, nothing else is typed there. At each rest `settleLeft` reads the
  transcript and the prompt and ends it in one of three ways.
- The prompt is read with `inField` and `squash` of `wakes.go` (from the
  pull request of the stoker fixes, which this branch holds).
- `peerRecord` gains `Why`. Every return of `sendToPane` writes a row.

**Base:** the branch `fix/sessions-talk-switch-start` holds
`fix/stoker-deaf-and-guard`. The pull request waits until that one is
merged, then has `main` as its base.

## Global constraints

- A line is never typed twice, and Enter never goes on words that a
  person typed. Each new path has a test for both.
- macOS runs `internal/service` near its time limit (#745): no test
  sleeps. Set `peerShowWait` to zero in tests, as `peersend_test.go` does.
- Public repository: demo names only (`hearth-api`, `build-box`). Grep
  each staged diff against the deny-list.
- A changelog headline is at most 6 words.
- `fix` commits; no landing page change is needed for a fix.

## Review focus

1. **The line is in the prompt with other words.** A person typed before
   or after it. Enter must not go. Test in Task 3.
2. **The session took the line, and the host did not see it.** The
   transcript read fails or lags. The host must not press Enter on an
   empty prompt and must not type again. Test in Task 3.
3. **The agent in the pane changed.** A hand off or a restart: the left
   line belongs to the old agent. No Enter; the sender gets the note.
   Test in Task 3.
4. **The service restarts with a left line.** It is in memory only. The
   line stays in the prompt and no note goes. The docs say so; a test in
   Task 3 proves that nothing is typed after a restart.
5. **A wrapped line.** A long line wraps in the prompt. `inField` joins
   the rows; the compare uses `squash`. Test in Task 3.

## File map

- `internal/said/said.go` (change): `Working(screen string) bool`, from `workingRe`.
- `internal/said/said_test.go` (change): its tests.
- `internal/service/peersend.go` (change): `peerWait` reads the working line; `typeLine` leaves a line; `sendToPane` and `typeWaiting` keep it; every send logs.
- `internal/service/leftline.go` (create): `leftLine`, `keepLeft`, `settleLeft`, `tookLine`.
- `internal/service/leftline_test.go` (create): its tests.
- `internal/service/peersend_test.go` (change): the tests that expect a clear and a second try.
- `internal/service/refresh.go` (change): the refresh request follows the same rule.
- `internal/service/actions.go` (change): a plain send presses Enter only when the text shows.
- `cmd/matchblox` (change): `matchblox sends` lists the last sends that did not go.
- `docs/chains.md` or the page that documents `matchblox send`, `CHANGELOG.md` (change).

## Tasks

### Task 1: a session that works takes no typed line

Surface: remote input

**Test first:**

- Hostile input first, in `internal/service`,
  `TestALineIsNotTypedIntoATurnThatJustBegan`: the sample says that
  hearth-api rests; its screen shows `✻ Thinking… (2s · esc to
  interrupt)` over an empty prompt. `deliverAtRest` types nothing, and a
  direct `matchblox send` answers `waits for hearth-api: it is busy` with
  no key.
- `internal/said`, `TestWorkingReadsTheStatusLine`: the Claude and the
  Codex working lines give true; a transcript line that quotes
  `esc to interrupt` and a tip line give false (the cases of
  `said_test.go:243-276`).

**Run:** `go test ./internal/said ./internal/service -run 'Working|TurnThatJustBegan'`.
Before: `said.Working` undefined. After: pass.

**Do:** export `Working` in `said`; in `peerWait`, after the screen is
read and before the draft check, return `"it is busy"` when
`said.Working(screen)`.

**Done when:** both tests pass and the peer tests still pass.

**Commit:** `fix(service): no line is typed into a turn that runs`

### Task 2: a line that does not show is not cleared and not typed again

Surface: remote input

**Test first** (`internal/service/leftline_test.go`, with the fake mux of
`peersend_test.go`):

- Hostile input first, `TestALineThatNeverShowsIsTypedOnce`: the fake
  prompt never shows the line. One `send`, then three `deliverAtRest`
  ticks at rest: the mux got the line's text one time and `C-u` no time.
- `TestALeftLineIsOutOfTheInbox`: after that send, `lineWaits` is false
  and the hook's read of the inbox gives no line.
- `TestNothingElseIsTypedBesideALeftLine`: a second sender's line to the
  same session waits with `a line to it is in its prompt`.
- `TestTheSenderHearsThatItWaits`: the send's note is
  `waits for hearth-api: its prompt did not show the line`, never `sent`.
- `TestARefusedEnterLeavesTheLine`: the line shows, the Enter's guard
  refuses: no `C-u`; the line is kept as left.

**Run:** `go test ./internal/service -run 'Left|Peer|Wait'`. Before: the
new tests fail (the mux gets the text three times and `C-u`). After:
pass. Tests of `peersend_test.go` that expect a clear and a retry change
to the new rule; name each in the commit body.

**Do:**

1. `typeLine` returns `(res proto.Result, typed, left bool)`: `left` is
   true when a key went and the line did not go. It calls `clearLine` in
   no case. Delete `clearLine` if no caller remains.
2. `type leftLine struct{ line, lead, tag string; item chains.Item; rec peerRecord; pid int; start uint64; rests int; at time.Time }`
   and `s.left map[string]leftLine` by pane.
   `func (s *Service) keepLeft(x sample.Session, l leftLine)`.
3. `sendToPane`: on `left`, `keepLeft` and answer with the note above; do
   not post to the inbox. `typeWaiting`: on `left`, `keepLeft` and do not
   `GiveBack`. Both treat a pane with a left line as a reason to wait.
4. `refresh.go` takes the new return: a refresh request that is left is
   reported as today's "stuck" case.

**Done when:** the five tests pass.

**Commit:** `fix(service): a line that does not show is typed once`

### Task 3: the host settles a left line at the next rests

Surface: remote input

**Test first** (`leftline_test.go`):

- Hostile input first, `TestEnterNeverGoesOnAddedWords`: the prompt
  holds the line and `please wait` after it. Three rests: no Enter. The
  sender gets the note.
- `TestALeftLineInThePromptIsSent`: at the next rest the prompt holds
  exactly the line (also wrapped over two rows): one Enter goes, the
  record says `sent`, the sender gets `got your line`.
- `TestALineTheSessionTookIsDone`: the transcript has a message with the
  line since it was typed; the prompt is empty: no key, the record says
  `sent`.
- `TestAnEmptyPromptAndNoMessagePressesNothing`: three rests, then the
  note `hearth-api may not have your line: its prompt did not take it.
  Read its answer, or send the line again.`
- `TestALeftLineGoesWithItsAgent`: the pid in the pane changes: no key,
  the note goes, the pane takes lines again.
- `TestARestartTypesNothing`: a new service with the same state and
  inbox types nothing into that pane for that line.

**Run:** `go test ./internal/service -run 'Left'`. Before: fail (no
Enter, no note). After: pass.

**Do:**

1. `func (s *Service) settleLeft(ctx context.Context, x sample.Session, now time.Time)`,
   called from `deliverAtRest` for each resting session with a left line,
   under the pane's hold, after `peerWait`'s checks except the draft one:
   - `s.tookLine(x, l)`: done, `arrived`, log `sent`.
   - `inField(screen)` equals the line after `squash`: Enter with the
     guard `{PID, StartTicks, StokePane, Typed: the field's text}`, then
     `latchRest`; log `sent`.
   - else count the rest; at 3, or when the pid or start differ, post the
     note to the sender and log `not sent` with `Why`.
2. `func (s *Service) tookLine(x sample.Session, l leftLine) bool`: reads
   the session's transcript for a user entry that holds the line's text
   and is not older than `l.at`, with the reader that `chatmessage.go`
   uses for a `[from …]` line. A read that fails gives false.

**Done when:** the six tests pass.

**Commit:** `fix(service): a line left in the prompt is sent or reported`

### Task 4: every send has a log row, and a command shows the failures

**Test first:**

- `TestARefusedSendIsLogged`: a send to a session out of reach, and one
  from a sender that cannot be placed, each write one row with
  `result: "refused"` and `why`.
- `TestALogRowSaysWhatHappened`: typed and left gives
  `via: "typed", result: "left in the prompt"`, never `inbox`/`queued`.
- `TestAnUnplacedSenderHearsWhatToDo`: the answer is `matchblox cannot
  tell which session sends this. Run it inside the session's pane.`
- In `cmd/matchblox`, `TestSendsListsTheLastFailures`: a log of five rows
  with two that did not go prints those two, newest first, with time,
  from, to, result and why; an empty log prints `Every line went.`

**Run:** `go test ./internal/service ./cmd/matchblox -run 'Logged|LogRow|Unplaced|Sends'`.
Before: fail. After: pass.

**Do:** `peerRecord.Why string`; a `logPeer` at each return of
`sendToPane` and at the refusal for an unplaced sender; the command
`matchblox sends` reads `PeerLog`. The docs test must still pass: add the
command to the docs in Task 6.

**Done when:** the four tests pass.

**Commit:** `fix(service): each send is logged with its reason`

### Task 5: a plain send presses Enter only when its text shows

Surface: remote input

**Test first:** `TestAPlainSendWaitsForItsText`: the fake prompt shows
the text 300 ms after it is typed (fake clock): the Enter goes.
`TestAPlainSendThatNeverShowsPressesNothing`: no Enter; the answer says
`typed, not sent: hearth-api did not show the line`.

**Run:** `go test ./internal/service ./internal/stoker -run 'PlainSend|Message'`.
Before: fail (the guard reads the screen one time, at once). After: pass.

**Do:** the message path of `actions.go` waits with `showsLine` between
the two steps of `messageAction`, as `typeLine` does.

**Done when:** both tests pass, and the stoker's tests pass.

**Commit:** `fix(service): a send waits for its text before Enter`

### Task 6: the docs and a live check

**Do:**

1. The page that documents `matchblox send`: a line is typed once; what
   `sent` and `waits for` mean; the note after three rests; `matchblox
   sends`; a left line does not outlive a restart of the service.
2. `CHANGELOG.md`, Unreleased, Fixed: `Lines between sessions arrive once`.
3. Live check, needs the owner: update this machine, then send 20 lines
   between sessions that work and rest; run `matchblox sends`; read the
   receivers' transcripts for a line twice. With one live Codex session,
   send a line each way. Write the results in the pull request.

**Test first:** `go test ./internal/app -run Docs` fails while the docs
do not name `sends`; passes after.

**Commit:** `docs: a line between sessions is typed once`

### Task 7: review

Load `builder:review` with this plan, the spec and the test command. Fix
each Critical and Important finding test-first. At most two rounds.

## Changes during build

- Task 2 and Task 3 are one commit: a line that is left needs its end in
  the same change, or it would block its pane for ever.
- `typeLine` keeps its four results. "Left" is its `stuck` result: for a
  peer's line it no longer means "the clear failed", because no clear
  runs. The refresh request still clears, as before.
- `tookLine` reads the transcript file from the size it had when the
  line was typed, and looks for the line's text. No chat reader is
  needed.
- A rest counts only `restLatch` after the last one, so three rests are
  at least 15 seconds.
- `TestARestartTypesNothing` is not written: a left line is in memory
  and out of the inbox, so a new service has nothing to type. The docs
  say that the note does not come after a restart.
- Tests that described clear-and-retry are replaced:
  `TestALineThatDoesNotShowIsCleared`,
  `TestAQueuedLineThatDoesNotShowIsTriedAgain`,
  `TestAQueuedLineIsDroppedAfterThreeTries`,
  `TestAQueuedLineThatMayRemainIsDropped`.
- Review round 1 (2026-12-30), seven findings, all fixed test-first:
  a pane stays closed after the note until a turn ran there; an Enter
  that the agent drops makes a left line, and `sent` is said only when
  the line left the prompt; the transcript is read record by record for
  the line as a text of its own; some refusals had no log row; a guard
  over other words refuses at once. The docs say "three times, five
  seconds apart" where the spec says "three rests".
- Review round 2 (2026-12-30), one Important and three Minor findings,
  all fixed test-first and read by no reviewer after: a closed pane opens
  when a prompt that showed the line reads empty, and on no transcript
  record; a line that showed, then a turn, then an empty prompt is taken;
  the transcript is read from where the last read ended; a queued line
  that is left has one row.
- `matchblox sends` is not built: the log rows are. It is owed.
- The test host waits for the background prune at its end: a second
  sample in a test started one that outlived the test.
- Review round 3, asked for by the owner (2026-12-31), on the fixes of
  round 2: one Important finding, `sent` for a line that a person
  cleared while the transcript could say otherwise, and one unsaved
  `showed`. Both fixed test-first. A closed pane whose line never showed
  stays closed until a turn runs: kept, as the docs say.

## Lens findings

- **Engineering, scope.** Six files change and one is new. The switch and
  the start are out: their own plans.
- **Engineering, reuse.** `inField` and `squash` exist for the wake.
  Changed the plan: the branch holds the stoker fixes and uses them; no
  second prompt reader.
- **Engineering, failure: the transcript read lags.** Changed the plan:
  a read that fails is "not taken", and the only key that can follow is
  one Enter on a prompt that holds exactly the line (Task 3).
- **Engineering, regression.** Tests that expect clear-and-retry change.
  The refresh request shares `typeLine`: Task 2 keeps its behaviour and
  its tests run.
- **Engineering, performance.** One screen read and one transcript tail
  read for each pane with a left line at a rest: at most one a pane.
- **Design: every state.** Sent: `sent`. Waits: `waits for …: <why>`.
  Left: the note after three rests names what to do. Empty log: `Every
  line went.` No change.
- **Architecture: one owner.** A line is in the inbox or is a left line,
  never both (Task 2, `TestALeftLineIsOutOfTheInbox`).

## Cold read

Not cold-read: the owner reads this plan next, and no fresh reader ran.

## Spec lines and their tasks

| Spec line | Task |
|---|---|
| matchblox types a line at most once; it leaves the inbox | Task 2 |
| At the next three rests: done, Enter, or nothing | Task 3 |
| One note to the sender after the third rest or when the session ends | Task 3 |
| `sent` means the line showed and Enter went; else `waits for` | Task 2, Task 5 |
| A row for each send and refusal; one command shows the failures | Task 4 |
| Codex and Claude exchange a line; an unplaced sender is told | Task 3, Task 4, Task 6 live check |
| Anti-goal: one line two times, or a pile | Task 1, Task 2 |
| Anti-goal: `sent` for a line not taken | Task 2, Task 4 |
| Anti-goal: Enter on a person's words | Task 3 |
| Anti-goal: a refusal with no next step | Task 3, Task 4 |
| The switch; the start | Their own plans |
