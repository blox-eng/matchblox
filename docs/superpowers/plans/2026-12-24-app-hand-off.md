# Plan: the hand off in the app (part 1 of the session pane)

Spec: docs/superpowers/specs/2026-12-24-app-session-pane-design.md
Spec approved: 2026-12-24
Test command: go test ./...
Plan approved: 2026-12-24 by owner (the build was asked with the spec)
Next: builder:build

**Goal:** on the phone or the Mac, the builder picks the agent and the
account that carry a session on, sees each account's login and limits
first, and sees the hand off run, arrive or fail.

**Architecture:** the two chat acts the app has gain fields
(`chat-destinations`, `chat-handoff`), and two acts are new
(`chat-handoff-cancel`, `chat-restart`). A hand off from an app that names
`when` runs in the background under one record a pane; the record is in
the state, so the phone list of this machine and of a desk shows it. The
service reuses `switchAgent` and the move as they are. The app draws one
sheet and two cards from a model that `swift test` checks.

**Two pull requests.** Tasks 1 to 9 are the host (Go). Tasks 10 to 14 are
the app (Swift). The host ships first: an app of today asks without
`full` and names no `when`, so it gets the answers of today.

## Global constraints

- A note is one line of at most `proto.ExtraLimit()` characters (333), and
  passes `proto.CheckExtra`.
- An account moves a conversation only for Claude Code (`checkMove`).
- The words for the agent are its session's name or its agent's name
  (`AgentMark.name`). Limits read `5h 25% · week 84%`.
- One gold button in a view. Signs: `╿` asks, `✦` works, `✗` failed, `!`
  warns. Copy in ASD-STE100.
- Public repository: demo names only (`hearth-api`, `flint-auth`, `work`,
  `personal`, `alice@work.example`). Grep each staged diff against the
  deny-list.
- macOS runs `internal/service` near its time limit: each new test waits on
  a clock or a channel the test owns, never on a sleep of seconds.
- This machine has no Swift toolchain. Tasks 10 to 14 are checked by the
  `ios` workflow on the pull request (`swift test`, the app and Mac builds)
  and by the simulator test.

## Review focus

1. An account folder is removed between the sheet and the tap. The hand off
   is refused in words, and the session is as it was. (Task 4)
2. The service restarts during a hand off. No record is left, the row is
   the pane's session again, and the app shows no card that waits for ever.
   (Tasks 5 and 12)
3. A phone and the console hand off the same pane at one time. The second
   is refused with "switching already", and one record lives. (Task 4)
4. The session is on a machine whose matchblox is older. The desk relays,
   the answer has no `now`, and the app shows the picker of today with
   "Update matchblox on ws-1 to see accounts and limits." (Tasks 2 and 11)
5. A note has a line break or a control character. It is refused with the
   words of `CheckExtra`. (Task 4)

## File map

- `internal/proto/chat.go` (change): the new fields, acts and the record.
- `internal/proto/phone.go` (change): a meter's `out`; a row's hand off;
  the row of a pane with no agent.
- `internal/state/state.go` (change): `Handoffs` in the doc.
- `internal/accounts/moverun.go` (change): the move says when it copied.
- `internal/service/destinations.go` (create): the answer to
  `chat-destinations`.
- `internal/service/handoff.go` (create): the record, its steps, its end
  and its failure; cancel and restart.
- `internal/service/chatread.go` (change): routes the acts; a record's id
  names its pane's session.
- `internal/service/lifecycle.go` (change): `switchAgent` reports steps.
- `internal/service/service.go` (change): the loop watches the records.
- `internal/service/destinations_test.go`, `handoff_test.go` (create).
- `ios/MatchbloxKit/Sources/MatchbloxKit/ChatTranscript.swift`,
  `PhoneState.swift` (change): the fields.
- `ios/MatchbloxKit/Sources/MatchbloxKit/Handoff.swift` (create): the
  sheet's and the cards' model, no view.
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/HandoffTests.swift` (create).
- `ios/Shared/HandoffSheet.swift`, `HandoffCard.swift`, `LimitCard.swift`
  (create): the views.
- `ios/Shared/ChatTranscriptView.swift` (change): the chip, the sheet, the
  cards; the old picker stays for an old host.
- `ios/Shared/ChatDemoView.swift`, `ios/MatchbloxUITests/SessionTests.swift`
  (change): the demo's hand off uses the sheet.
- `docs/phone.md`, `docs/privacy.md`, `CHANGELOG.md`, `www/index.html`
  (change).

## Interfaces

```go
// proto/chat.go
const (
	ChatHandoffCancelAct = "chat-handoff-cancel"
	ChatRestartAct       = "chat-restart"
	ChatFull             = "full" // Act.Text of chat-destinations from an app that knows these fields
)

type ChatDestination struct {
	Agent   string       `json:"agent"`
	Account string       `json:"account"`
	Login   string       `json:"login,omitempty"`  // email and plan, as state.Login.Login
	Meters  []PhoneMeter `json:"meters,omitempty"`
	AsOf    time.Time    `json:"as_of,omitzero"`   // zero: the meters are live
	Keeps   bool         `json:"keeps,omitempty"`  // the conversation stays
	Most    bool         `json:"most,omitempty"`   // the most room, of those that keep it
	No      string       `json:"no,omitempty"`     // why the row takes no pick
	Fix     string       `json:"fix,omitempty"`
}

type ChatDestinations struct { // adds
	Now   *ChatDestination `json:"now,omitempty"`
	State string           `json:"state,omitempty"` // rests, works, asks
}

// ChatHandoff is chat-handoff's Act.Text. When "": an app of today.
type ChatHandoff struct {
	Agent, Account, Note string
	When string // after, now
}

type HandoffEnd struct{ Agent, Account string }

// Handoff is one pane's hand off, in state.Doc.Handoffs.
type Handoff struct {
	ID    string     `json:"id"`              // 12 hex digits: proto.IsPhoneID holds
	Pane  string     `json:"pane"`
	Name  string     `json:"name"`
	From  HandoffEnd `json:"from"`
	To    HandoffEnd `json:"to"`
	Kind  string     `json:"kind"`            // agent, account
	Step  int        `json:"step"`            // 0 waits for the turn's end; 1 to 3
	Err   string     `json:"err,omitempty"`
	Lines []string   `json:"lines,omitempty"` // the pane's last lines, at most 6
	Back  bool       `json:"back,omitempty"`  // a move that went back: the old agent runs
	At    time.Time  `json:"at"`
}

// proto/phone.go
type PhoneMeter struct{ /* … */ Out time.Time `json:"out,omitzero"` }
type PhoneSession struct{ /* … */ Handoff *Handoff `json:"handoff,omitempty"` }
```

Steps. Kind `agent`: 1 the record is written, 2 the old agent stops, 3 the
new agent starts. Kind `account`: 1 the old agent stops, 2 the
conversation is copied, 3 the agent starts.

## Tasks

### Task 1: a meter says when its account runs out

- Files: `internal/proto/phone.go`, `internal/proto/phone_test.go`.
- Test first: `TestAMeterCarriesOutWhenTheWeekRunsShort`: a doc with one
  limits account whose `Forecast.Out` is 2 days before the week window's
  reset. `Phone(doc, "ws-1")` gives that account's `wk` meter `Out` equal
  to the forecast, and its `5h` meter a zero `Out`. A second account whose
  forecast `Lasts`, and a third whose `Out` is after the reset, have a zero
  `Out`.
- Run: `go test ./internal/proto -run TestAMeterCarriesOut`. Before: fails,
  no field `Out`. After: passes.
- Do: add `Out` to `PhoneMeter`; `Phone` sets it on the week window.
  Export `func MetersOf(a limits.Account, label string, at time.Time)
  []PhoneMeter`, used here and in Task 2.
- Done when: the test passes and `go test ./internal/proto` passes.
- Commit: `feat(phone): a meter says when its account runs out before the reset`

### Task 2: the destinations name every account, its login and its limits

Surface: account logins (an email leaves the host for a paired phone)

- Files: `internal/proto/chat.go`, `internal/service/destinations.go`,
  `internal/service/destinations_test.go`, `internal/service/chatread.go`.
- Test first, on `moveTest`'s rig with a third Claude account `spare`
  signed in as `alice@home.example` `a1` (the login of the default):
  - `TestFullDestinationsNameEveryAccount`: the act with `Text:
    proto.ChatFull` for the Claude Code session on `default`. `Now` is
    claude/default with its login; `State` is `rests`. The Claude rows are
    `work` (`Keeps`, no `No`) and `spare` (`No` = "Same login as default.
    The limits are the same."). Each account of Codex has a row with
    `Keeps` false.
  - `TestDestinationsWithoutFullAreAsToday`: `Text: ""` gives one row an
    agent that is not the running one, and no `Now`, `Login` or `Meters`.
  - `TestAPhoneThatIsNotPairedGetsNoLogin` (hostile): the act as a phone
    with an unknown device, and as a phone for an id that was never
    listed. Each is refused, and the result has no body.
  - `TestARowThatIsNotSignedInSaysTheFix`: an account with no login has
    `No` = "Not signed in." and `Fix` = "Sign in: Machine › Accounts."
  - `TestAStaleReadingCarriesItsTime`: an account no session runs on, with
    `state.Login.Windows` read at 20:37, has those meters and `AsOf` 20:37;
    one with no reading has no meters; the account a session runs on has a
    zero `AsOf`.
  - `TestTheMostRoomIsOnAnotherLogin`: `now` at week 84% with an `Out`
    before the reset; `work` at 30% and a fourth account `side` at 10% on
    its own login. `side` has `Most`; `spare` (0%, same login) never has.
  - `TestDestinationsSayWorksAndAsks`: a busy session gives `works`; one
    with a pending permission gives `asks`.
- Run: `go test ./internal/service -run 'Destinations|MostRoom|NotSignedIn|StaleReading|NotPaired'`.
  Before: fails, no `ChatFull`. After: passes.
- Do: add the fields of Interfaces. `func (s *Service) destinations(x
  sample.Session, full bool) proto.ChatDestinations` in `destinations.go`;
  `chatAct`'s case calls it and keeps the pull requests as they are. The
  rows come from `s.cur.Logins` (Claude Code, Codex) and `s.startable()`
  (an agent with no accounts has one row, `default`, no login). A row of
  the running agent is listed only for Claude Code. The same-login test is
  `accounts.LoginOf(...).Same`, and any other error of `checkMove` is the
  row's `No`. Live meters are the `doc.Limits` account of the same folder;
  else the login's last reading.
- Done when: the seven tests pass.
- Commit: `feat(service): a hand off's choices name every account, its login and its limits`

### Task 3: the move says when it copied

- Files: `internal/accounts/moverun.go`, `internal/accounts/moverun_test.go`,
  `internal/service/move.go`.
- Test first: `TestAMoveMarksTheCopyBeforeTheAgentStarts`: `Move.run` with
  a stand-in agent writes the file `m.Copied` after the old agent ended and
  before the new agent's command runs. With `Copied` empty it writes none.
- Run: `go test ./internal/accounts -run TestAMoveMarksTheCopy`. Before:
  fails, no field. After: passes.
- Do: `Move.Copied string`; `moveSays` returns it as a third path
  (`copied`); `moveLaunch` sets it.
- Done when: the test and `go test ./internal/accounts ./internal/service -run Move` pass.
- Commit: `feat(accounts): a move says when it copied the conversation`

### Task 4: a hand off runs under one record, step by step

Surface: a phone's act that stops an agent

- Files: `internal/proto/chat.go`, `internal/state/state.go`,
  `internal/service/handoff.go`, `handoff_test.go`, `lifecycle.go`,
  `chatread.go`.
- Test first, each reading `s.cur.Handoffs` through a recorder of every
  broadcast doc:
  - `TestAHandOffToAnotherAgentShowsItsSteps`: `chat-handoff` with
    `{"agent":"codex","account":"default","when":"after"}` on a resting
    Claude Code session. The result's body is `{"id":…}` at once. The docs
    show one record of kind `agent` with steps 1, 2, 3 in order under that
    id, and one launch of Codex ran.
  - `TestAHandOffToAnotherAccountKeepsTheConversation`: to `claude` on
    `work`. Kind `account`, steps 1, 2, 3 under one id, and the
    conversation file is in `work`'s folder.
  - `TestAHandOffWithoutWhenIsAsToday`: the text of today's app. The act
    answers only after the switch, with no body, and no record is made.
  - `TestANoteGoesAfterTheHandoff`: `note: "Start with the failing test."`
    The new agent's first message is `proto.Handoff(note)`.
  - `TestANoteOf334CharactersIsRefused` (hostile): refused, the words name
    333, no record. `TestANoteWithALineBreakIsRefused`: the same for
    `"a\nb"`.
  - `TestAPickOfTheSameLoginIsRefused` (hostile): to `spare`. Refused with
    "the same login: the limits are the same", no record, nothing ran.
  - `TestASessionThatAsksIsNotHandedOff`: refused with the words of today;
    the session's pid is as it was.
  - `TestASecondHandOffOfAPaneIsRefused`: while the first is in step 1, a
    second act and a console `switch:` are each refused with "switching
    already".
  - `TestAHandOffToARemovedAccountIsRefused`: the folder of `work` is
    removed after the destinations were read. The record ends with the
    refusal in `Err`, and the session is as it was.
- Run: `go test ./internal/service -run 'HandOff|Note|SameLogin|ThatAsks'`.
  Before: fails. After: passes.
- Do:
  - `state.Doc.Handoffs []proto.Handoff`.
  - `func (s *Service) switchAgentSteps(ctx, pane string, a proto.Act, step
    func(int)) proto.Result`; `switchAgent` calls it with nil. It calls
    `step(1)` before `refreshRecord` (kind `agent`) or before the respawn
    (kind `account`); `step(2)` before the respawn (`agent`) or when the
    move's `copied` file is seen in `moved` (`account`); `step(3)` when the
    respawn ran (`agent`) or with step 2 (`account`).
  - `handoff.go`: `type handoffRun`, `s.handoffs map[string]*handoffRun`
    by pane, `func (s *Service) startHandoff(ctx, x sample.Session, h
    proto.ChatHandoff, by picker) proto.Result`, `func (s *Service)
    handoffPane(id string) (string, bool)`, `applyHandoffsLocked`. The id
    is 6 bytes of `crypto/rand` in hex. The checks run before the record
    is made: the question, the note, the same login, `checkMove`. The run
    is a goroutine on the service's context.
  - A same agent with another account maps to `SwitchAgent.On`; another
    agent maps to `Agent`, `Account` (the consent check of today) and
    `On`.
- Done when: the ten tests pass, and `go test ./internal/service -run 'Switch|Move|Chat'` passes.
- Commit: `feat(service): a hand off from the app runs under one record, step by step`

### Task 5: the list shows a hand off under one id

- Files: `internal/proto/phone.go`, `phone_test.go`,
  `internal/service/chatread.go`, `phoneacts.go`, `handoff_test.go`.
- Test first:
  - `TestTheListKeepsOneRowAndOneIdThroughAHandOff`: `proto.Phone` on
    three docs: the old agent with the record in step 1; no session in the
    pane with the record in step 3; the new agent with no record. The
    first two have one row for the pane with `ID` the record's and
    `Handoff` set (the second has the record's `Name`, the new agent, and
    the word `hands off`). The third has the new session's own id.
  - `TestARecordsIdNamesItsPanesSession`: `chat-send`, `chat-view` and a
    chat open with the record's id reach the pane's session; with no
    session in the pane they are refused with `sessionEnded`.
  - `TestARecordIdOfAnotherPhoneIsNotListed` (hostile): an id that was
    never listed to a phone is refused with `notOnList`, also when a
    record has it.
  - `TestAServiceThatRestartsKeepsNoRecord`: a new `Service` on the same
    state path has no `Handoffs`, and the row has the session's own id.
- Run: `go test ./internal/proto ./internal/service -run 'OneRow|RecordsId|RecordId|KeepsNoRecord'`.
  Before: fails. After: passes.
- Do: `Phone` rewrites the id of a pane's row and adds the row of a pane
  with a record and no session. `chatAct` and `listedSession` resolve an
  id through `handoffPane` first.
- Done when: the four tests pass and `go test ./internal/proto ./internal/service -run Phone` passes.
- Commit: `feat(phone): a hand off shows in the list as one row under one id`

### Task 6: a hand off waits for the turn's end, and can be dropped

- Files: `internal/service/handoff.go`, `handoff_test.go`, `service.go`,
  `chatread.go`.
- Test first:
  - `TestAHandOffAfterThisTurnWaits`: `when: after` on a working session.
    The record is in step 0, nothing ran, the session's pid is as it was.
    Then the sample shows the session at rest, `restWork` runs, and the
    record goes through steps 1 to 3.
  - `TestAWaitingHandOffIsDropped`: `chat-handoff-cancel` with the
    record's id in step 0. The record is gone and nothing ran. In step 1
    the cancel is refused with "The hand off runs now."
  - `TestAHandOffNowStopsTheTurn`: `when: now` on a working session. The
    switch runs with `Anyway` and `NoRefresh`, and step 1 has no wait.
  - `TestHandOffNowSkipsTheRecordWait`: a record in step 1 that waits for
    the task record; a second `chat-handoff` with the same pick and `when:
    now` ends the wait as `switchnow:` does.
  - `TestAWaitingHandOffEndsWithItsPhonesPairing` (hostile): the phone
    that picked it is removed. At the turn's end nothing runs, and the
    record has `Err` = "Didn't hand off: the phone that picked it is not
    paired any more."
- Run: `go test ./internal/service -run 'AfterThisTurn|IsDropped|HandOffNow|PhonesPairing'`.
  Before: fails. After: passes.
- Do: a record in step 0 holds the session's pid and start, as `nextMode`
  does. `func (s *Service) handoffsAtRest(ctx)` runs first in `restWork`.
  `endPicks` marks waiting records too. Route `ChatHandoffCancelAct` in
  `service.go` beside the other chat acts.
- Done when: the five tests pass.
- Commit: `feat(service): a hand off waits for the turn's end, and a tap drops it`

### Task 7: a failed start says so, and the old agent starts again

Surface: a phone's act that starts an agent

- Files: `internal/service/handoff.go`, `handoff_test.go`, `service.go`,
  `chatread.go`.
- Test first, with `s.Now` and `s.Capture` the test's own:
  - `TestANewAgentThatEndsFailsTheHandOff`: after step 3 the sample has no
    agent in the pane and the pane's command has ended. The record has
    `Err` = "Codex did not start." and `Lines` = the last 6 lines that are
    not blank of the captured screen.
  - `TestNoAgentAfter60SecondsFailsTheHandOff`: the pane lives, no agent
    is seen; at 59 s the record is in step 3 with no `Err`, at 60 s it has
    the `Err`.
  - `TestANewAgentEndsTheRecord`: the sample sees an agent with another
    pid in the pane. The record is gone.
  - `TestAMoveThatFailsGoesBack`: `paneWord` writes the move's report. The
    record has `Back`, `Err` = the report, and it stays while the old
    agent runs again.
  - `TestRestartStartsTheOldAgentAgain`: `chat-restart` with a failed
    record's id runs one respawn of `claude --resume <conversation>` on
    the old account and drops the record.
    `TestRestartIsRefusedWhileAnAgentRuns` (hostile): refused with "An
    agent runs in this session." `TestRestartOfAnUnknownIdIsRefused`
    (hostile).
  - `TestAFailedRecordIsDismissed`: `chat-handoff-cancel` on a failed
    record drops it. A pane that is gone drops its record too.
- Run: `go test ./internal/service -run 'FailsTheHandOff|EndsTheRecord|GoesBack|Restart|IsDismissed'`.
  Before: fails. After: passes.
- Do: `func (s *Service) watchHandoffs(now time.Time)` after `publish` in
  the loop. The old agent's restart is `resumeArgs(agent, id)` behind the
  old account's `accounts.EnvArgv`, in the pane's hold. `handoffLimit =
  time.Minute` is a variable.
- Done when: the eight tests pass, and `go test -race ./internal/service -run 'HandOff|Restart|Destinations'` passes.
- Commit: `feat(service): a hand off that fails says the host's words, and the old agent starts again`

### Task 8: the host's docs

- Files: `docs/phone.md`, `docs/privacy.md`, `CHANGELOG.md`.
- Check (no test sees prose): `rg -n "chat-handoff-cancel|chat-restart" docs/phone.md`
  and `rg -n "login of each account" docs/privacy.md` find nothing before
  and one line each after. `go test ./...` still passes.
- Do: `docs/phone.md` says what the two acts take and refuse.
  `docs/privacy.md` says: "The login of each account (its email and plan)
  goes to a paired phone, as the limits do." with today's date. The
  changelog line: "The app can ask a host for every account with its login
  and limits, and a hand off shows its steps."
- Commit: `docs: the host's part of the hand off, and what leaves the host`

### Task 9: review and ship of the host

`builder:review` on the branch with this plan, the spec and `go test
./...`; then `builder:ship`. The pull request's title starts with `feat`,
and its body holds `Landing page: unchanged because the app that shows
this ships in the next pull request`.

### Task 10: the app reads the new fields

- Files: `ChatTranscript.swift`, `PhoneState.swift`,
  `Tests/MatchbloxKitTests/HandoffTests.swift`, `HostLinkCoreTests.swift`.
- Test first: `fullDestinationsDecode` (the JSON of Task 2's first test);
  `destinationsOfAnOldHostDecode` (no `now`: `isFull` is false);
  `aMeterDecodesOut`; `aRowDecodesItsHandoff`; `askingSendsFull` (the act's
  text is `full`); `handoffSendsNoteAndWhen`; `cancelAndRestartSendTheId`.
- Run: `swift test --package-path ios/MatchbloxKit --filter HandoffTests`
  (the `ios` workflow). Before: does not compile. After: passes.
- Do: the fields of Interfaces in Swift; `chatDestinations` sends `full`;
  `handoffChat(to:note:when:id:machine:) -> String?` (the record's id);
  `cancelHandoff(id:machine:)`, `restartAgent(id:machine:)`.
- Commit: `feat(app): the app reads a hand off's accounts, limits and steps`

### Task 11: the sheet's model

- Files: `Handoff.swift`, `HandoffTests.swift`.
- Test first, one for each state the canvas draws:
  `theSheetGroupsTheChoices` (the titles "Claude Code on another account ·
  keeps the conversation" and "Another agent · starts from the task
  record"); `aRowThatCannotHelpTakesNoPick`; `theLimitsLineReads` ("5h 25%
  · week 84%", and "as of Mon 20:37", and "Limits not read");
  `nowSaysWhenItRunsOut` ("runs out Thu ~16:00"); `theStepsFollowThePick`
  (the three lines of each kind); `theButtonNamesThePick` ("Hand off to
  Codex · work", "Continue on personal"); `whileItWorksTheSheetAsksWhen`
  (default `after`); `whileItAsksTheButtonShowsTheQuestion`;
  `aNoteIsForAnotherAgentOnly` and its count against 333;
  `anOldHostShowsTheOldPicker` ("Update matchblox on ws-1 to see accounts
  and limits.").
- Do: `public struct HandoffSheetModel` from `ChatDestinations`, the
  session's name and the host's name; `public struct HandoffCardModel`
  from a `Handoff` (the title, the three step lines with the step's sign,
  and for a failure the lines and the acts "Start Claude Code again", "Try
  Codex again", "Open terminal"; for `back`: "It went back to work.", "Try
  personal again"); `public struct LimitCardModel` (shown once for each
  `out`; "Not now" keeps the `out` it hid).
- Commit: `feat(app): the hand off sheet's rows, steps and words`

### Task 12: the sheet, the chip and the cards

- Files: `HandoffSheet.swift`, `HandoffCard.swift`, `LimitCard.swift`,
  `ChatTranscriptView.swift`, `ChatModeChip.swift`.
- Test first (model): `theChipReadsAfterThisTurn`;
  `theAppFollowsTheRecordsId` (the feed stays on the record's id, then on
  the pane's new session, and the arrival line reads "Claude Code · work →
  Codex · work · 14:02"); `aRecordThatIsGoneLeavesNoCard` (the service
  restarted: no card, the input is on).
- Do: the views draw the models with `Theme`'s tokens, as the canvas
  screens Main, HandoffMove, HandoffWorks, HandoffAsks, HandoffWait,
  HandoffDone, HandoffFail and Limit. The chip by the input opens the
  sheet; the sidebar's button opens it too. While a record lives the input
  is off and the draft is kept. A tap on the chip in step 0 offers "Do not
  hand off". The old `handoffChoices` stays for an old host.
- Commit: `feat(app): pick the agent and the account that carry a session on`

### Task 13: the simulator hands off

- Files: `ChatDemoView.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- Test first: `testHandOffPicksAnAccount` (opens the sheet from the chip,
  picks `personal`, taps the button, sees the three steps and the arrival
  line); `testAWaitingHandOffIsDropped`; `testAFailedStartRecovers` (the
  demo fails the start; "Start Claude Code again" brings the input back).
- Do: the demo's chat gives the sheet a `ChatDestinations` and plays a
  record's steps.
- Commit: `test(app): the simulator hands off, drops a hand off and recovers`

### Task 14: the app's docs, the landing page, review and ship

- `docs/phone.md` (the sheet, with its states), `CHANGELOG.md`,
  `www/index.html` (one line, the page stays under 480 words).
- Then `builder:review` on the whole change with this plan, the spec and
  `go test ./...`, and `builder:ship`.

## Spec lines and their tasks

| Spec line | Task |
|---|---|
| Destinations of three Claude accounts, two of one login; with and without `full` | Task 2 |
| A resting session to another account: the conversation, steps 1 to 3 under one id | Tasks 3, 4, 5 |
| A resting session to another agent: that kind's steps | Task 4 |
| `when: after` while it works: step 0, cancel, then the run | Task 6 |
| A session that asks is refused | Task 4 |
| The new agent's command ends; 60 seconds with no agent; restart | Task 7 |
| A move fails: the old agent runs, the record says it went back | Task 7 |
| A note of 334 characters is refused | Task 4 |
| `out` before the reset; the most room on another login | Tasks 1, 2 |
| The app draws the sheet for each state, a stale reading, a row with no limits | Task 11 |
| The simulator hands off, cancels and recovers | Task 13 |
| Anti-goal: one tap and no confirm | Task 11 (`theButtonNamesThePick`), Task 13 |
| Anti-goal: the same login offered as a way out | Tasks 2, 4 |
| Anti-goal: a state with no action | Tasks 7, 12 |
| Anti-goal: a second gold button | Task 12, review |
| Anti-goal: a word for the agent that is not its name | Task 11 |
| What leaves the host: the login | Tasks 2, 8 |

## Lens findings

- Engineering: `switchAgent` blocks its caller for up to 3 minutes. The
  app's act must answer at once, so the run is a goroutine. Changed:
  Task 4 keeps the blocking path for an act with no `when`.
- Engineering: the move's pane copies after the old agent ends, and the
  service could not see it. Added Task 3.
- Engineering: a record in memory is lost at a restart. No change, because
  the pane's session is then listed as itself, and Task 5 tests it.
- Design: a failed move's old agent runs again, so "a new agent in the
  pane" would end the record before the builder saw it. Changed: a failed
  record stays until it is dismissed (Task 7).
- Design: the arrival line needs both ends after the record is gone.
  Changed: the app keeps the last record it saw (Task 12).
- Architecture: old app and new host, new app and old host, and a desk
  that relays to an old host each have a test (Tasks 2, 4, 10, 11).

## Changes during build

- Task 3: `moveSays` keeps its two paths, and `moveCopied(dir)` names
  the third. Reason: the callers of `moveSays` need no change.
- Before Task 1, the first full run of the suite had one failure and the
  second had none. The output was cut, so the test is not named.
- Task 4: the record is `state.Handoff`, with the alias
  `proto.HandoffRecord`. Reason: `proto.Handoff` is a function already,
  and `proto` imports `state`.
- Task 4: a hand off to a row with `No` is refused on the host with the
  row's words. Reason: a row that cannot help takes no pick.
- Task 5: every place that reads a row's id resolves a record's id, not
  only `chatAct` and `listedSession`: the terminal open, the chat open,
  the desk's relays and the answer tickets. The row of a pane with no
  agent goes first in its group.
- Tasks 6 and 7, from the commit security review of Task 4: the phone's
  pairing is checked again right before the old agent is replaced, a far
  host learns of a removed phone as it does for a mode pick, and a record
  ends when the new agent is seen, so a finished hand off does not hold
  the pane.
- Task 7: the terminal opens on a failed hand off by the record's id.
  Reason: the failure card offers "Open terminal".
- After Task 7: a pane is kept when its command ends for the time of a
  hand off (tmux closes it otherwise, and no card could show). A failed
  record goes after one hour. A relayed hand off goes on when the phone's
  request ends. Reason: the failure card of the spec, and two findings of
  the commit security review.
