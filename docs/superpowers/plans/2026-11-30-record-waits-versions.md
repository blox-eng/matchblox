Spec: docs/superpowers/specs/2026-11-30-record-waits-versions-design.md
Spec approved: 2026-11-30
Test command: go test ./...  (iOS tasks also run `swift test --package-path ios/MatchbloxKit` and `make -C ios build`, which runs xcodebuild. Both come from .github/workflows/ios.yml.)
Plan approved: 2026-11-30 by the owner
Next: builder:build

## Notes read before the plan

- main already holds #553 (commit "fix(numbers): the ⌥N numbers get a file of their own (#552) (#553)"). `internal/numbers/numbers.go` writes `alt-numbers.json`, and `takeOver` (line 66) moves a pre-#553 array out of `numbers.json`.
- The spec's Experience part 3 says `alt-numbers.json` "becomes an object". The approved Call says array and map files move to a new name. This plan follows the Call: `alt-numbers.v2.json`, `holds.v2.json`, `recover.v2.json`, `starts.v2.json`.
- `testdata/menus` was not read. Fixtures are named only. The plan fixture for Claude Code's plan menu does not exist yet. The builder captures it from a live Claude Code (task 15).

## File map

Create:
- internal/statefile/statefile.go: read, migrate and write one versioned state file. Holds the newer-format and does-not-parse errors with the console words.
- internal/statefile/statefile_test.go: the helper's tests.
- internal/service/record.go: `checkRecord`, the Form 2 section and word check.
- internal/service/record_test.go: the record check and its notice.
- internal/service/phoneanswer.go: answer tickets, minted for a buzz and checked by `choose`.
- internal/service/phoneanswer_test.go: the phone act source's tests.
- cmd/matchblox/answer.go: `matchblox push answer <id>`, which the gate runs for a phone.
- cmd/matchblox/answer_test.go: its tests.
- testdata/menus/claude-plan-<version>.txt: Claude Code's plan-mode exit menu, captured live.
- testdata/push/answer-vector.json: one sealed buzz with answer data, read by the Go and the Swift tests.
- ios/MatchbloxKit/Sources/MatchbloxKit/BuzzAnswer.swift: decodes the sealed answer, and holds the action specs (ids, titles, unlock flag).
- ios/MatchbloxKit/Tests/MatchbloxKitTests/BuzzAnswerTests.swift: its tests.
- ios/Matchblox/AnswerStrip.swift: the Approve and Reject strip above the belt.
- ios/Matchblox/PhoneAnswer.swift: sends a notification answer over the paired ssh key and posts the result.

Change:
- cmd/matchblox/main.go: set `statefile.Build = version`. Open each store through its new reader. Report each store that is off.
- internal/state/state.go: `Doc` gains `Off []string` and the version head. `Write` and `Read` go through statefile.
- internal/state/used.go: `used.json` goes through statefile. `KeepBrokenUsed` goes.
- internal/service/used.go: a used.json that is off is never written.
- internal/service/history.go: a state.json that is off is not written.
- internal/service/service.go: `storeOff` collects store errors into `Doc.Off`. Hello and act take a phone client. `mergeQueue` keeps the record flags.
- internal/app/machines.go: the Machine tab shows each `Doc.Off` line.
- internal/app/summary.go, or the file that holds `app.Summary`: `matchblox status --text` prints the off lines.
- internal/push/numbers.go: `numbers.json` gets format 2. A newer file stays and push is off.
- internal/push/sender.go: `starts.v2.json`. The buzz seals the answer data. An `Answers` callback.
- internal/push/payload.go: `RegisterRequest.Answers`, the `Sealed` plaintext type and `Answer`.
- internal/push/seal.go: `SealedBuzz` builds the plaintext: a line, or JSON with the line and the answer.
- cmd/matchblox/push.go: `wirePush` uses the newer-format words. It hands the sender the service's `Answers`.
- internal/numbers/numbers.go: `alt-numbers.v2.json`. It never moves a file aside.
- internal/holds/holds.go: `holds.v2.json`. It never moves a file aside.
- internal/recovery/recovery.go: `recover.v2.json`. `Moved` goes.
- internal/chains/chains.go: `saved` gets the version head.
- internal/service/chains.go: `loadChains` never renames. A chains store that is off lives in memory and is not saved.
- internal/stoker/store.go: `stoker.json` through statefile. It never moves a file aside.
- internal/stoker/driven.go: `driven.json` through statefile.
- internal/stoker/family.go: `link.json` through statefile.
- internal/ships/ships.go: `ships.json` through statefile. A file that is off is not saved.
- internal/service/matchcontext.go: the Form 2 template, the brief text, `unwrittenRecord` for both templates, and the refresh text.
- internal/service/refresh.go: the refresh request names the sections.
- internal/service/workspace.go: `workAnswer` carries the record flag. `setWorks` sets `Session.Record` while the match rests.
- internal/service/notice.go: `delivery` carries the record notice. `news` adds it. `heard` marks it told.
- internal/sample/sampler.go: `Session.Record`, `Session.Wait` and `Session.WaitTool`. `readPanes` and `readMenus` set the wait kind.
- internal/said/menu.go: `WaitOf(screen)` gives approval, plan or none, and the tool.
- internal/menu/menu.go: `Answers(options, agent)` gives the approve and reject digits, or none.
- internal/proto/proto.go: `ClientPhone`, `Act.Ticket`, `Act.Phone` (`json:"-"`), `QuestionChanged`.
- internal/service/choose.go: accepts a ticketed phone act. Uses the `QuestionChanged` words.
- internal/remote/remote.go: `PushAnswerCommand`.
- cmd/matchblox/gate.go: `gateDecision` maps `matchblox push answer` for a phone key with an id.
- cmd/matchblox/register.go: `pushCmd` routes `answer` as well as `register`.
- internal/app/boardcard.go: `cardSaid` gives `waits: approval · Bash`, `waits: plan` and `waits: question`.
- internal/app/siderow.go: `sideRow` shows the record flag.
- internal/app/keys.go: the board's Approve key (`a`) and Reject key (`n`).
- internal/app/boardkeys.go: `answerKey`, `cardBelt` approve and reject tokens, and the new words in `sendAnswer`.
- internal/app/sidekeys.go: `beltActs` adds Approve and Reject.
- internal/app/model.go: the press routes `a` and `n` on a card that waits for an approval or a plan.
- internal/keycmd/keycmd.go: `TapKeys` gains `a` and `n` at the end.
- internal/panes/home.go: `TapKeysArgv` binds the two new slots. No code change; its test covers them.
- ios/MatchbloxKit/Sources/MatchbloxKit/BoardBelt.swift: reads the `a` and `n` tokens as `approve` and `reject`, outside the three card keys.
- ios/MatchbloxKit/Sources/MatchbloxKit/Buzz.swift and IslandLook.swift (`BuzzPayload`): open a sealed JSON or a plain line. Add the answer category.
- ios/MatchbloxBuzz/NotificationService.swift: sets the answer category and `userInfo["answer"]`.
- ios/Matchblox/MatchbloxApp.swift: registers the two categories and handles Approve and Decline.
- ios/Matchblox/Registration.swift: sends `answers: true`.
- ios/Matchblox/BeltView.swift (or ConsoleView.swift, where the belt is placed): shows `AnswerStrip` above the belt.
- DESIGN.md: the Approve and Reject strip, the row's wait words and the record flag.
- CHANGELOG.md: the Unreleased entry.
- www/index.html: the Pocket section names approving from the phone.
- Existing tests whose words change: internal/service/choose_test.go (`TestChooseRefusesAChangedMenu`), internal/service/matchcontext_test.go (blank record cases), internal/service/refresh_test.go, internal/holds, internal/recovery, internal/numbers and internal/stoker tests that expect a `.bad-` file.

## Tasks

### Part 3: versioned state files

**1. A shared helper reads, migrates and writes one versioned state file**

- Files: internal/statefile/statefile.go, internal/statefile/statefile_test.go, cmd/matchblox/main.go.
- Test first:
  - `TestNoFormatIsFormat1`: write `{"a":1}`. `File{Name:"x.json",Format:2,Steps:{1:id}}.Read(&v)` copies the bytes to `x.json.v1`, writes `x.json` with `"format":2,"written_by":"test"`, and v.A == 1.
  - `TestANewerFormatIsNeverWritten`: write `{"format":3,"written_by":"0.72.0"}`. Read returns `*NewerError`. Its `Error()` is exactly ``x.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`.`` A later `Write` returns the same error. The bytes and the mod time do not change, and no other file appears in the dir.
  - `TestABrokenFileStays`: write `{nope`. Read returns `*BrokenError`, whose text is "x.json does not parse. Move it away, and matchblox starts it empty." The file is unchanged and nothing is renamed.
  - `TestAFailedMigrationKeepsTheOldFile`: a step returns an error. `x.json` keeps its old bytes, `x.json.v1` exists, and Read returns the error.
  - `TestAMigrationReadsItsFileBack`: the write goes through a stub that writes bad bytes. Read returns an error and the `.v1` copy stays.
  - `TestAnOldNameMovesToANewName`: `File{Name:"h.v2.json",Old:"h.json"}` with `h.json` = `[1,2]`. Read writes `h.v2.json` and leaves `h.json` byte for byte. No `.v1` copy is made: the old file is the copy.
  - `TestTheNewNameWins`: when both files exist, only `h.v2.json` is read.
  - `TestWriteChecksTheDiskFirst`: Read sees format 2. Then a newer file appears on disk. Write returns `*NewerError` and does not rename.
- Run: `go test ./internal/statefile/`. Before: build fails (no package). After: ok.
- Do:
  - Write `type Head struct{ Format int "json:\"format,omitempty\""; WrittenBy string "json:\"written_by,omitempty\"" }` and `var Build = "dev"`.
  - Write `type File struct{ Dir, Name, Old string; Format int; Steps map[int]func([]byte) ([]byte, error) }`.
  - `Read(v any) error`: read Name, else Old. Decode a Head. A missing field is format 1. Newer gives `*NewerError{File, Format, Known, By}`. A bad parse gives `*BrokenError{File}`. Older: copy to `Name+".v"+old` (only when the source is Name), run the steps one by one, write atomically (temp file, chmod 0600, rename), read back, then unmarshal into v.
  - `Write(v any) error`: read the head of the file on disk first, and refuse a newer one. Marshal v, set `format` and `written_by` at the top level, then write atomically.
  - Missing file: return `fs.ErrNotExist` unwrapped-compatible, so stores keep "missing is empty".
  - In cmd/matchblox/main.go `init`, set `statefile.Build = version`.
- Done when: the eight tests pass and `go vet ./internal/statefile/` is clean.
- Commit: `feat(statefile): a state file carries its format and the build that wrote it (#552)`

**2. A store that is off shows on Machine and in `matchblox status`**

- Files: internal/state/state.go, internal/service/service.go, internal/app/machines.go, the file of `app.Summary`, cmd/matchblox/main.go.
- Test first:
  - `TestAnOffStoreShowsOnMachine` (internal/app): a snapshot doc with `Off: ["chains.json does not parse. Move it away, and matchblox starts it empty."]`. The Machine tab's lines hold that text.
  - `TestStatusTextNamesAnOffStore` (internal/app, on `Summary`): the text holds the same line.
  - `TestStoreOffKeepsTheServiceRunning` (internal/service): `s.storeOff("holds", &statefile.BrokenError{File:"holds.v2.json"})`. Then a sample still publishes, and `doc.Off` holds the words once.
- Run: `go test ./internal/app/ ./internal/service/ -run 'OffStore|StoreOff'`. Before: fail (no field). After: ok.
- Do: add `Off []string "json:\"off,omitempty\""` to `state.Doc`. Add `Service.off map[string]string` and `storeOff(name string, err error)`. Copy it, sorted, into `s.cur.Off` in the publish path next to `s.cur.Push = s.PushOff` (service.go:746). Show each line on Machine under the push line. Add the lines to `Summary`. In cmd/matchblox/main.go (lines 951 to 972), pass each Open error to `s.storeOff`, keeping today's stderr line.
- Done when: the three tests pass. An off line reads the same in the console and in `status --text`.
- Commit: `feat(state): the console and status name a state file that is off (#552)`

**3. numbers.json gets a version, and a newer one stays as it is**

- Files: internal/push/numbers.go, cmd/matchblox/push.go, internal/push/numbers_test.go.
- Test first:
  - `TestNumbersFromANewerBuildStay`: write `numbers.json` = `{"format":3,"written_by":"0.72.0","sessions":{"a":4}}`. `OpenNumbers(dir)` errors with the NewerError words. The bytes are unchanged and no `.bad-*` or `.v*` file appears. `wirePush` sets `PushOff` to `"push: numbers.json was written by matchblox 0.72.0 (format 3, this build knows 2). Install 0.72.0 again, or run `matchblox update`."`.
  - `TestNumbersWithNoVersionKeepTheirValues`: a format 1 file with `sessions:{"a":158}`. After Open and a new `Session("b")`: a is 158, b is 159, `numbers.json.v1` exists, and the file has `"format":2`.
  - `TestRecoverStillTakesBackBadFiles`: `recover()` still reads `numbers.json.bad-*`.
- Run: `go test ./internal/push/ -run Numbers`. Before: fail. After: ok.
- Do: embed `statefile.Head` in `numState`. In `OpenNumbers` (numbers.go:63), read through `statefile.File{Dir:dir, Name:"numbers.json", Format:2, Steps:{1: identity}}`. In `save` (numbers.go:257), write through it. Keep `writeAtomic` for the others until they move.
- Done when: the tests pass, and push stays off on a newer file, as today for a bad one.
- Commit: `feat(push): numbers.json carries its format; a newer one keeps push off (#552)`

**4. starts.json moves to starts.v2.json**

- Files: internal/push/sender.go, internal/push/sender_test.go.
- Test first:
  - `TestStartsMoveToANewName`: `starts.json` = `{"<key>":"2026-11-30T10:00:00Z"}`. `loadStarts` keeps that start. `starts.v2.json` holds `{"format":2,...,"starts":{...}}`. `starts.json` is unchanged.
  - `TestNewerStartsAreNotWritten`: with `starts.v2.json` at format 3, `saveStarts` writes nothing, and `Status()` says why.
- Run: `go test ./internal/push/ -run Starts`. Before: fail. After: ok.
- Do: write `type startsFile struct{ statefile.Head; Starts map[string]time.Time "json:\"starts\"" }`, with step 1→2 wrapping the map. `loadStarts` (sender.go:110) returns the map and an off error. `saveStarts` (sender.go:121) skips while off.
- Done when: both tests pass. An older build still reads its own `starts.json`.
- Commit: `feat(push): island starts keep a versioned file of their own (#552)`

**5. ⌥N numbers move to alt-numbers.v2.json and are never moved aside**

- Files: internal/numbers/numbers.go, internal/numbers/numbers_test.go.
- Test first:
  - `TestAltNumbersSurviveARestart`: Assign gives 3 members 1, 2, 3. Open again: Peek gives 1, 2, 3. There is no `*.bad-*` file in the dir.
  - `TestOldAltNumbersMigrateAndStay`: `alt-numbers.json` = array. After Open, `alt-numbers.v2.json` holds format 2 and `alt-numbers.json` is unchanged.
  - `TestABrokenAltNumbersFileTurnsNumbersOff`: Open returns `*BrokenError`, and the file stays.
  - Keep the #553 takeOver tests green.
- Run: `go test ./internal/numbers/`. Before: fail. After: ok.
- Do: `path()` (numbers.go:33) becomes `alt-numbers.v2.json`, with `Old: "alt-numbers.json"`. Wrap the entries as `{head, "numbers":[...]}`. Delete the `.bad-` rename in `Open` (numbers.go:54). `takeOver` still renames a pre-#553 array into `alt-numbers.json` before the migrate.
- Done when: the tests pass, and done-when line "Restart the service..." holds for the ⌥N numbers.
- Commit: `fix(numbers): ⌥N numbers keep a versioned file and never move aside (#552)`

**6. Holds and the recovery record move to v2 names and are never moved aside**

- Files: internal/holds/holds.go, internal/recovery/recovery.go, cmd/matchblox/main.go, and their tests.
- Test first:
  - `TestHoldsMigrateToANewName`: `holds.json` array → `holds.v2.json`. Holds are kept, and the old file is unchanged.
  - `TestABrokenHoldsFileTurnsParkingOff`: Open errors with BrokenError. No rename happens. main reports "parking is off" plus the words.
  - `TestRecoveryMigratesToANewName` and `TestABrokenRecoveryRecordStays`: the same pattern for `recover.json` → `recover.v2.json`.
- Run: `go test ./internal/holds/ ./internal/recovery/`. Before: fail. After: ok.
- Do: replace the `.bad-` blocks at holds.go:62 and recovery.go:120 with statefile reads. Wrap `{head,"holds":[...]}` and `{head,"entries":[...]}`. `save` writes through statefile. Remove `recovery.Store.Moved` and its print in main.go (line 969).
- Done when: no `os.Rename` of a data file remains in either package, outside the temp-file swap.
- Commit: `fix(holds): holds and recoveries keep versioned files and never move aside (#552)`

**7. chains.json gets a version, and a bad one stays where it is**

- Files: internal/chains/chains.go, internal/service/chains.go, internal/service/notice.go, internal/service/peersend.go, the chains tests.
- Test first:
  - `TestChainsWithNoVersionAreKept` (internal/service): a format 1 `chains.json` with two chains. `chainsLocked()` has both. The file now has `"format":2`, and `chains.json.v1` exists. (Done-when line 10.)
  - `TestABrokenChainsFileStays`: `{nope`. The file keeps its bytes and there is no `.bad` file. `saveChainsLocked` writes nothing. `doc.Off` holds "chains.json does not parse. Move it away, and matchblox starts it empty."
  - `TestNewerChainsAreNotWritten`: format 3 → not written, and off shows.
- Run: `go test ./internal/chains/ ./internal/service/ -run Chains`. Before: fail. After: ok.
- Do: add `statefile.Head` to `saved` in chains.go (line ~605) and read and write it in `Load` and `Save`. In `loadChains` (service/chains.go:544), drop the rename. On error, set `s.chainsOff` and call `s.storeOff`. `saveChainsLocked` returns nil while off.
- Done when: the tests pass, and the two `"matchblox: chains.json:"` prints still log real write errors.
- Commit: `fix(chains): chains.json carries its format and is never moved aside (#552)`

**8. state.json and used.json get versions, and the service runs when they are off**

- Files: internal/state/state.go, internal/state/used.go, internal/service/used.go, internal/service/history.go, cmd/matchblox/main.go.
- Test first:
  - `TestANewerStateFileIsNotWritten`: state.json at format 3. The recorder does not write it, and `Off` names it.
  - `TestABrokenUsedFileIsNotWrittenOver`: used.json `{nope`. `addUsed` keeps the bytes, makes no `.broken` file, and the list in memory still ranks.
  - `TestStatusReadsAVersionedStateFile`: `state.Read` of a format 2 file works.
- Run: `go test ./internal/state/ ./internal/service/ -run 'StateFile|UsedFile'`. Before: fail. After: ok.
- Do: embed `Head` in `Doc` and `Used`. `writeJSON` (state.go:190) goes through statefile. Delete `KeepBrokenUsed`. `loadUsed` records off. `addUsed` skips the write while off. The recorder (history.go:25) skips while off.
- Done when: the tests pass, and with state.json off the service keeps sampling and serving consoles.
- Commit: `fix(state): state.json and used.json carry their format; a bad one stays (#552)`

**9. The stoker's files and ships.json get versions**

- Files: internal/stoker/store.go, internal/stoker/driven.go, internal/stoker/family.go, internal/ships/ships.go, internal/service/family.go, and the tests.
- Test first:
  - `TestABrokenStokerModeStays`: the file is unchanged, and Open returns BrokenError (no `.bad-`).
  - `TestNewerDrivenGrantsNothing`: driven.json at format 3. `ReadDriven` returns NewerError, and the guard's merge allowance is false.
  - `TestLinkMigrates`: link.json format 1 → 2.
  - `TestABrokenShipsFileIsNotWrittenOver`: ships.json `{nope`. The tracker runs, and `save` writes nothing.
- Run: `go test ./internal/stoker/ ./internal/ships/`. Before: fail. After: ok.
- Do: route `ReadMode`, the mode write, `ReadDriven`/`WriteDriven` and `ReadLink`/`WriteLink` through statefile. Replace the rename at store.go:84. `ships.load` (ships.go:213) sets `t.off`, and `save` returns nil while off.
- Done when: `grep -rn '\.bad-' internal` shows only the push `recover()` reader of old files.
- Commit: `fix(stoker): stoker, driven, link and ships files carry their format (#552)`

### Part 1: the task record

**10. Launch writes the Form 2 record, and the brief asks to keep it**

- Files: internal/service/matchcontext.go, internal/service/refresh.go, internal/service/matchcontext_test.go, internal/service/refresh_test.go.
- Test first:
  - `TestLaunchWritesTheFormTwoRecord`: `matchLaunch` with first = "Fix exports". handover.md starts `# Task record\n\nForm: 2\nWorkspace: <dir>\n`, then the eight `## ` headings in order. Request holds "Fix exports". Every other section holds `(none)`.
  - `TestASwitchPutsTheCaptureUnderCriticalContext`: with old set, Critical context holds `captureNote`, then the switch's extra quoted. The record has no "Launch message" line.
  - `TestUnwrittenRecordKnowsBothTemplates`: a Form 2 blank with the launch gives (launch, true). The old v1 blank (today's `blankRecord`) still gives true. A Form 2 record with one fact in Decisions gives false.
  - `TestEarlierRefreshKnowsTheLastRelease`: today's `refreshNext` text still reads as a refresh.
- Run: `go test ./internal/service/ -run 'FormTwo|CriticalContext|UnwrittenRecord|EarlierRefresh'`. Before: fail. After: ok.
- Do:
  - Rename today's `blankRecord` (matchcontext.go:37) to `blankRecordV1` and keep `launchHeading` for it.
  - Add `recordSections = []string{"Request","Decisions","Files","Errors and fixes","Pending","Current work","Next step","Critical context"}` and `formRecord(dir, request, critical string) string`.
  - In `matchLaunch` (line 103), build the checkpoint with `formRecord`. The Request is `said.Clean(first)` or `(none)`. Critical holds `captureNote` and, when `proto.HandoffExtra` gives one, the extra.
  - In the brief (lines 90 to 98), say: keep the eight sections; merge new facts in; remove facts that are no longer true; one step under Next step; never change Request; stay under 600 words outside Request.
  - `unwrittenRecord` (line 387) tries Form 2 first, then v1.
  - Change `refreshNext` (line 253) to name the sections. Keep today's text as `releasedRefreshNext2` in `earlierRefresh`.
  - Update the blank-record cases in matchcontext_test.go and refresh_test.go to the new template.
- Done when: the tests pass. A new match's handover.md matches done-when line 1's eight sections.
- Commit: `feat(service): a new match's task record has one fixed form (#552)`

**11. checkRecord finds a missing section and an overlong record**

- Files: internal/service/record.go, internal/service/record_test.go.
- Test first: `TestCheckRecord`, a table on `checkRecord(text) (flag, fix string)`:
  - The Form 2 blank gives "", "".
  - No `## Next step` gives `record: no Next step` and ``Add the section `## Next step`.``
  - `## Next action` in its place gives `record: no Next step`.
  - An extra `## Notes` gives `record: extra section Notes` and "Move it under one of the eight sections."
  - 900 words outside Request gives `record: 900/600 words` and "Merge or remove facts until it is under 600 words. Request does not count."
  - 2000 words inside Request only gives "".
  - A `## Next step` line inside a ``` fence does not count as a heading.
  - No `Form: 2` line gives "" (the anti-goal on old records).
  - `TestCheckRecordLeavesTheFileAsItIs`: the bytes and the mod time are unchanged after a check through `fillWork`.
- Run: `go test ./internal/service/ -run CheckRecord`. Before: fail (undefined). After: ok.
- Do: write `const recordWordLimit = 600`. Find headings as lines matching `^## (.+)$` outside fences, and compare by exact name. The first missing section in order wins, then the first extra section, then the word count (`strings.Fields` over every line outside Request). Return the first flag only.
- Done when: the table passes. The function does no IO.
- Commit: `feat(service): matchblox checks a Form 2 record's sections and length (#552)`

**12. The row shows the record flag once the turn ends**

- Files: internal/sample/sampler.go, internal/service/workspace.go, internal/app/siderow.go, internal/service/workspace_test.go, an internal/app row test.
- Test first:
  - `TestARestingMatchShowsItsRecordFlag` (service): a resting session with a Form 2 record missing Next step. After `s.works.wait()` and a merge, `Session.Record == "record: no Next step"`.
  - `TestABusyMatchKeepsItsLastFlag`: the record changes while the session works. Record keeps its old value until the session rests.
  - `TestAnOldRecordShowsNothing`: a v1 record gives an empty Record.
  - `TestTheRowShowsTheRecordFlag` (app): `boardMatch` with Record set. `sideRow` has a second line that holds `record: no Next step`.
- Run: `go test ./internal/service/ ./internal/app/ -run RecordFlag`. Before: fail. After: ok.
- Do:
  - Add `Record string "json:\"record,omitempty\""` to `Session` beside `Work` (sampler.go:71).
  - `workAnswer` (workspace.go:175) gains `record, fix string` and a sha256 of the bytes.
  - `fillWork` (line 275) calls `checkRecord(string(b))` on the bytes it already reads.
  - `setWorks` (line 317) sets `Record` only when `x.Resting()`, else keeps the sampled value. The service keeps the last value per pane in `s.records`, so a sample does not clear it mid-turn.
  - In `sideRow` (siderow.go:39), add the flag to `says` (` · ` between) and make `two` true when Record is set.
- Done when: the tests pass. Done-when lines 1 and 2 hold in a live run.
- Commit: `feat(app): a match's row names what its task record misses (#552)`

**13. The agent hears the record's fix once for each change**

- Files: internal/service/notice.go, internal/service/record_test.go.
- Test first:
  - `TestRecordNoticeComesOncePerChange`: a flagged resting session. The first `news` gives `[matchblox] your task record: no Next step. Add the section `## Next step`.`. After `heard`, a second `news` gives nothing. A new write that still lacks the section gives the notice again.
  - `TestAnUnheardRecordNoticeComesBack`: `unheard` means the next `news` gives it again.
  - `TestAFixedRecordSaysNothing`.
  - `TestTheRecordCheckNeverTypes`: `s.Actions.Run` records no argv during the whole flow.
- Run: `go test ./internal/service/ -run RecordNotice`. Before: fail. After: ok.
- Do: add `record struct{ session string; sum [32]byte; text string }` to `delivery` (notice.go:23). In `news` (line 38), after the inbox block, append the notice when `x.Record != ""`, `s.recordTold[x.SessionID] != sum` and it is not held. `holdLocked` and `heard` mirror the `cleared` handling. Codex has no hooks, so it sees only the row flag. Say so in a comment.
- Done when: the tests pass, and `news` stays the only channel.
- Commit: `feat(service): the agent hears its record's fix through the notice channel, once (#552)`

### Part 2: waits

**14. matchblox sorts a wait into approval, plan or question, and finds the approve and reject options**

- Files: internal/said/menu.go, internal/menu/menu.go, their tests, testdata/menus/claude-plan-<version>.txt.
- Test first:
  - `TestWaitOfReadsRealCaptures` (said): claude-bash-2.1.331.txt gives (Approval, "Bash"). The new plan capture gives (Plan, ""). toppings.txt gives (None, ""). unknown-wording.txt gives (None, "").
  - `TestAnswersPickAllowOnce` (menu): on the claude-bash fixture's options, `Answers(opts, "claude")` gives approve 1 ("Yes") and reject 3 (starts "No").
  - `TestAnswersOnAPlanKeepManualEdits`: approve is the option that starts "Yes" and holds "manually approve edits". Reject starts "No".
  - Hostile `TestDontAskAgainIsNeverApprove`: options {1:"Yes, and don't ask again for rm commands", 2:"No"} give ok == false.
  - `TestAMenuWithNoNoGetsNoKeys`: {1:"Yes", 2:"Maybe"} gives false.
  - `TestOpencodeAllowOnce`: {1:"Allow once", 2:"Allow always", 3:"Reject"} with agent "opencode" gives approve 1 and reject 3. Check the labels against internal/said/canary_standins_test.go first. If the reject label differs, use that label.
- Run: `go test ./internal/said/ ./internal/menu/ -run 'WaitOf|Answers|DontAsk|NoNo|Opencode'`. Before: fail. After: ok.
- Do:
  - Capture Claude Code's plan exit menu with `tmux capture-pane -p` into the fixture, named like the bash ones.
  - `WaitOf(screen)`: Plan when the menu's options hold a "manually approve edits" yes. Approval when `Explain` decides `RulePermits`. The tool is a `^(\w+) command$` header or an `Edit`/`Write`/`Read` header in the lines above the menu, else "".
  - `Answers(opts map[int]string, agent string) (approve, reject int, ok bool)`: exact "Yes" (claude, codex) or "Allow once" (opencode). Reject is the first option that starts "No" (or opencode's reject label). ok only when both are found.
- Done when: the tests pass. No guessed option ever comes back.
- Commit: `feat(said): a wait reads as an approval, a plan or a question (#552)`

**15. The sample carries the wait kind**

- Files: internal/sample/sampler.go, internal/sample/sampler_test.go (or the readMenus test file).
- Test first: `TestReadMenusSetsTheWaitKind`: Capture returns `chooseScreen` (the bash menu). The session has `Wait == "approval"` and `WaitTool == "Bash"`. On a plain prompt both are empty.
- Run: `go test ./internal/sample/ -run WaitKind`. Before: fail. After: ok.
- Do: add `Wait string "json:\"wait,omitempty\""` and `WaitTool string "json:\"wait_tool,omitempty\""`. Set them in `readPanes` (line 1244), after `said.Screen`, and in `readMenus` (line 1284), from `said.WaitOf` on the same text.
- Done when: the test passes. Consoles receive the fields.
- Commit: `feat(sample): a session says what kind of answer its wait needs (#552)`

**16. The row says the kind of the wait**

- Files: internal/app/boardcard.go, an internal/app test.
- Test first: `TestTheRowSaysTheWaitKind`, a table on `cardSaid`:
  - A permission wait with Wait "approval" and tool "Bash" gives says starting `waits: approval · Bash`.
  - Approval with no tool gives `waits: approval`.
  - Plan gives `waits: plan`.
  - A question wait, or an ask-tool wait, gives `waits: question`.
  - The question text still follows after ` · `.
- Run: `go test ./internal/app/ -run WaitKind`. Before: fail. After: ok.
- Do: in `cardSaid` (boardcard.go:46), for a session the queue says waits (`waitsFor`), lead `says` with `waitWords(s)`. Keep the row's right-hand word (`asks` / `waits`) as it is: no new match state.
- Done when: done-when line 3's row text and line 7's `waits: plan` show.
- Commit: `feat(app): a waiting row says approval, plan or question (#552)`

**17. One refusal sentence for a changed menu**

- Files: internal/proto/proto.go, internal/service/choose.go, internal/app/boardkeys.go, internal/service/choose_test.go.
- Test first: change `TestChooseRefusesAChangedMenu` to expect `res.Err == proto.QuestionChanged`, which is "The question changed. Open the match to see it." Add an app test: `sendAnswer` with an empty sign returns the same words.
- Run: `go test ./internal/service/ ./internal/app/ -run 'ChangedMenu|QuestionChanged'`. Before: fail. After: ok.
- Do: add `const QuestionChanged = "The question changed. Open the match to see it."`. Use it at choose.go:99 and boardkeys.go:201.
- Done when: `grep -rn "menu changed" internal` finds no user-facing string.
- Commit: `fix(app): a changed menu says the question changed, in the same words everywhere (#552)`

**18. One console key approves, one key rejects**

Surface: an agent's tools.

- Files: internal/app/keys.go, internal/app/boardkeys.go, internal/app/model.go, internal/app/sidekeys.go, internal/app tests.
- Test first (helpers `boardMatch`, `boardState`, `sideConsole`, `showScreen`, `pressOn`, `boardFake(m).acts()`):
  - `TestOneKeyApproves`: the bash menu screen shown, Wait approval. After peekDead, `a` once sends one `choose:%N` act with text `1\x00Yes\x00<sign of the shown screen>` and Confirm "y".
  - `TestOneKeyRejects`: `n` sends option 3.
  - Hostile `TestNoKeyRightAfterANewMenu`: `a` within peekDead sends nothing and says "look at <name>'s question first".
  - Hostile `TestNoApproveOnDontAskAgainOnly`: a menu whose only yes is "Yes, and don't ask again..." gives no act, and the key line has no approve key.
  - `TestAQuestionGetsNoApproveKey`.
  - `TestNStillStopsTheNightElsewhere`: on a card with no approval wait, `n` runs `stokerKey(true)` as today.
  - The service refusing a stale sign: `TestChooseRefusesAChangedMenu` (task 17) covers it.
- Run: `go test ./internal/app/ -run 'OneKey|NoKey|NoApprove|ApproveKey|NStill'`. Before: fail. After: ok.
- Do:
  - Add `Approve: bind(ks("a"),"a","approve")` and `Reject: bind(ks("n"),"n","reject")` to `boardKeys`.
  - Write `answerKey(s, approve bool)` in boardkeys.go: take `texts` from `m.digitMenu(s)` and `menu.Answers(texts, s.Agent)`. Apply the `peekDead` and `cannotReach` guards as `answerFromChat` does. Then `m.sendAnswer(s, n, texts)`.
  - In `press` (model.go ~1987), route `a` and `n` to `answerKey` before Night and WasInto only when the chosen card's Wait is approval or plan and `Answers` is ok.
  - Show the two keys first in the card's key line.
- Done when: the tests pass, and done-when line 3's "one console key answers it" holds.
- Commit: `feat(app): one key approves or rejects a waiting tool call (#552)`

**19. Pocket shows Approve and Reject above the belt**

Surface: an agent's tools.

- Files: internal/app/boardkeys.go, internal/app/sidekeys.go, internal/keycmd/keycmd.go, ios/MatchbloxKit/Sources/MatchbloxKit/BoardBelt.swift, ios/Matchblox/AnswerStrip.swift, ios/Matchblox/BeltView.swift (or ConsoleView.swift), DESIGN.md, the tests.
- Test first:
  - Go `TestBeltSaysApproveAndReject`: on an approval card, `beltValue()` starts `a,n,1,2,3;` or similar within `beltMax`. With no approval it has no `a`.
  - Go `TestATapApprovesAtOnce`: `beltTap("a", tty)` from a pocket client sends one choose act with no arming step.
  - Hostile Go `TestATapFromAnotherTerminalDoesNothing`: a tty that is not a pocket client gets the existing notice and no act.
  - Go `TestTapKeysArgvBindsApprove` (panes): slots 966 and 967 map to `a` and `n`.
  - Swift `BoardBeltTests.testApproveAndRejectFromTheValue`: `BoardBelt(said: "a,n,1;up")` has approve and reject true, and card == ["1"].
  - Swift `testAnOldValueHasNoStrip`.
- Run: `go test ./internal/app/ ./internal/panes/ -run 'Belt|Tap'`; `swift test --package-path ios/MatchbloxKit --filter BoardBeltTests`; `make -C ios build`. Before: fail. After: ok and the build passes.
- Do:
  - `cardBelt` (boardkeys.go:496) adds Approve and Reject beltKeys (Act, On) ahead of the digits.
  - `beltWord` keeps them as card tokens.
  - `beltActs` (sidekeys.go:365) adds the two bindings.
  - Append `a` and `n` to `keycmd.TapKeys` (keycmd.go:90), at the end so the old slots stay.
  - Swift: parse `a` and `n` into `approve` and `reject` flags, not into `card`.
  - Write `AnswerStrip`, two keys in `BeltLook`'s accent and stamp (DESIGN.md's belt canon), placed above the belt while either flag is set. A tap sends `TapKey("a")` or `TapKey("n")`.
  - In DESIGN.md, add the strip to the belt paragraph (around line 375).
- Done when: the tests pass, the app builds, and a hand check on a phone shows the strip on an approval row (done-when line 4).
- Commit: `feat(ios): Pocket approves or rejects a waiting tool call in one tap (#552)`

**20. `choose` accepts an answer from the paired phone, by ticket**

Surface: authentication. Surface: an agent's tools.

- Files: internal/proto/proto.go, internal/service/phoneanswer.go, internal/service/choose.go, internal/service/service.go, internal/service/phoneanswer_test.go.
- Test first (reuse `chooseTest` and `chooseScreen`):
  - `TestAPhoneAnswerWithItsTicketTypes`: `s.mintTicket("%3", device)` on the live screen. An act with `Phone: device`, `Ticket`, the text and the sign, and no Confirm, types "1".
  - Hostile `TestAPhoneActWithNoTicketIsRefused`: Err is "not sent: only the console or your paired phone answers a menu". Nothing ran.
  - Hostile `TestATicketOfAnotherDeviceIsRefused`.
  - Hostile `TestATicketWorksOnce`: the second use is refused.
  - Hostile `TestAPhoneAnswerAfterTheMenuChangedTypesNothing`: the screen changes after minting. Err is `proto.QuestionChanged`. Nothing ran.
  - Hostile `TestAPhoneAnswerToAnotherProcessTypesNothing`: the pid or start differs. Refused.
  - Hostile `TestAPhoneHelloFromAnAgentsPaneIsNotAPhone`: `HandlePeer` with a pid inside an agent's pane and Client "phone" leaves `a.Phone` empty.
- Run: `go test ./internal/service/ -run 'Phone|Ticket'`. Before: fail. After: ok.
- Do:
  - Add `ClientPhone = "phone"`, `Hello.Device` (wire), `Act.Ticket` (wire) and `Act.Phone string "json:\"-\""`.
  - In `HandlePeer` (service.go:1245), set `a.Phone = h.Device` only when `h.Client == ClientPhone`, `setup.ValidPairID(h.Device)` and `pid <= 0 || !s.agentsPane(a)`.
  - phoneanswer.go: `ticket{pane string; pid int; start uint64; sign, approve, reject string; device string}`, with 128-bit random hex ids in `s.tickets` (memory only, at most 64, the newest win). `mintTicket(pane, device) (push.Answer, bool)` reads `s.liveScreen`, `menu.Read`, `menu.Sign` and `menu.Answers`. `takeTicket(a)` checks device, pane, pid, start, text and sign, then deletes the ticket.
  - In `choose` (choose.go:59): `if !s.aConsole(a.Console, a) && !s.takeTicket(pane, a)`, refuse. A ticket counts as the confirm. Every check below stays the same.
- Done when: the seven tests pass, and the old console tests stay green.
- Commit: `feat(service): choose takes an answer from the paired phone, by a one-use ticket (#552)`

**21. The buzz for an approval carries the sealed answer data**

Surface: authentication.

- Files: internal/push/payload.go, internal/push/seal.go, internal/push/sender.go, cmd/matchblox/push.go, cmd/matchblox/register.go, testdata/push/answer-vector.json, internal/push/sender_test.go, internal/push/seal_test.go.
- Test first:
  - `TestTheBuzzSealsTheAnswer`: a registration with `Answers: true`, and `Sender.Answers` returning an Answer. Open the sealed bytes with the test key: the JSON has line, pane, pid, start, sign, approve {n, text}, reject {n, text} and ticket.
  - Hostile `TestTheClearPartNamesNothing`: the APNs payload outside `sealed` holds no pane, sign, option text or ticket.
  - `TestAnOldPhoneGetsTheLine`: with `Answers: false`, the plaintext is the line, as today.
  - `TestABuzzWaitsForTheMenuToDraw`: the session has MenuUnread and the wait is under 5 s old. No buzz goes with this doc. The next doc after the menu is read buzzes with the answer.
  - `TestAQuestionBuzzHasNoAnswer`.
  - `TestAnswerVector`: `SealedBuzz` of the fixture's input, opened with the fixture key, equals the fixture's plaintext.
- Run: `go test ./internal/push/ -run 'Answer|ClearPart|OldPhone|MenuToDraw'`. Before: fail. After: ok.
- Do:
  - Add `RegisterRequest.Answers bool "json:\"answers,omitempty\""`.
  - Add `type Answer struct{ Pane string; PID int; Start uint64; Sign string; Approve, Reject Pick; Ticket string }` and `type SealedBuzz struct{ Line string "json:\"line\""; Answer *Answer "json:\"answer,omitempty\"" }`.
  - `Sender.Answers func(sessionID, device string) (Answer, bool)`: `buzz` (sender.go:258) calls it per registration when `r.Answers` is set and the item waits for an approval or a plan. It seals JSON then, else the line.
  - Hold the buzz while the doc session's `MenuUnread` is set and the wait is under 5 s old.
  - `wirePush` sets `p.Answers = s.MintAnswer`, which looks the session up by id and calls `mintTicket`.
  - `registerMain` keeps `Answers`.
- Done when: the tests pass. Only the HPKE plaintext ever holds answer data.
- Commit: `feat(push): an approval's buzz carries a sealed one-use answer (#552)`

**22. The gate runs `matchblox push answer` for a paired phone**

Surface: authentication.

- Files: internal/remote/remote.go, cmd/matchblox/gate.go, cmd/matchblox/register.go, cmd/matchblox/answer.go, cmd/matchblox/answer_test.go, cmd/matchblox/gate_test.go.
- Test first:
  - Extend the gate table: `{"phone", id, "matchblox push answer"}` gives `[push answer id]`.
  - Hostile: a laptop key with the same command is refused. `phone` with no id is refused with the old-line words. `"matchblox push answer; id"` and `"matchblox push answer x"` are refused.
  - `TestAnswerMainSendsOneAct`: a fake service socket. One request line gives one act with `Hello{Client:"phone", Device:id}`, `RecID: "choose:%3"`, Ticket, PID, Start and Text. The reply line is `{"ok":true}`.
  - `TestAnswerMainSaysTheQuestionChanged`: the service refuses. The reply is `{"ok":false,"error":"The question changed. Open the match to see it."}`.
  - Hostile `TestAnswerMainRefusesALongLine`: over 4 KiB is refused before any dial.
- Run: `go test ./cmd/matchblox/ -run 'Gate|AnswerMain'`. Before: fail. After: ok.
- Do: add `PushAnswerCommand = "matchblox push answer"`. Add a case in `gateDecision` (gate.go:113) beside register. In `pushCmd` (register.go:27), accept `answer <id>`. `answerMain` reads one bounded line with the same deadline goroutine as `registerMain`, dials `transport.SocketPath()`, sends the act and prints the result.
- Done when: the tests pass, and the gate never maps the command for a laptop key.
- Commit: `feat(gate): a paired phone sends a menu answer through the gate (#552)`

**23. The notification carries Approve and Decline, behind the unlock**

Surface: authentication.

- Files: ios/MatchbloxKit/Sources/MatchbloxKit/BuzzAnswer.swift, Buzz.swift, IslandLook.swift (`BuzzPayload`), ios/MatchbloxBuzz/NotificationService.swift, ios/Matchblox/MatchbloxApp.swift, ios/Matchblox/PhoneAnswer.swift, ios/Matchblox/Registration.swift, ios/MatchbloxKit/Tests/MatchbloxKitTests/BuzzAnswerTests.swift, BuzzTests.swift.
- Test first (Swift):
  - Hostile `testEveryAnswerActionNeedsTheUnlock`: every entry of `BuzzAnswer.actions` has `authenticationRequired == true`, and none opens to the foreground.
  - `testAnswerVectorOpens`: testdata/push/answer-vector.json opens to the line and the Answer.
  - `testAPlainLineStillOpens`: the old seal-vector still gives the line and no answer.
  - `testAQuestionGetsThePlainCategory`.
  - `testTheRequestLine`: `BuzzAnswer.requestLine(pick: .approve)` is one JSON line with ticket, pane, pid, start, digit 1, "Yes" and sign.
- Run: `swift test --package-path ios/MatchbloxKit --filter 'BuzzAnswer|Buzz'`; `make -C ios build`. Before: fail. After: ok and the build passes.
- Do:
  - `BuzzPayload.open` decodes `SealedBuzz` JSON when the text starts with `{`, else uses the whole text as the line.
  - NotificationService sets `categoryIdentifier = BuzzPayload.answerCategory` and `userInfo["answer"]` when an answer is there.
  - AppDelegate registers both categories. The actions are Approve and Decline, each built from `BuzzAnswer.actions` with `.authenticationRequired` and without `.foreground`.
  - On `didReceive` with an answer action, `PhoneAnswer.send`:
    - `beginBackgroundTask`.
    - Find the host by `host8(fingerprint)` in `HostStore` and take its `DeviceKey`.
    - Open `SSHSession` with `open(command: "matchblox push answer", pty: nil)`, write the line and read one reply within 15 s.
    - Post a local notification: "Approved: <n>" or "Declined: <n>", or the reply's error text, which is "The question changed. Open the match to see it." for a changed menu.
    - Call the completion handler at the end.
  - Registration sends `answers: true`.
- Done when: the tests pass and the app builds. The hand check on a paired, locked phone covers done-when lines 5 and 6: iOS asks for the unlock, the command runs, and after a menu change the phone says the question changed.
- Commit: `feat(ios): approve or decline from the lock screen, after the unlock (#552)`

**24. The changelog names what the owner can do now**

- Files: CHANGELOG.md.
- Test first: the existing docs checks (`go test ./internal/docscheck/`) still pass with the new entry.
- Run: `go test ./internal/docscheck/`. Before: ok. After: ok.
- Do: under `## [Unreleased]`, add `### Added`:
  - "**Approve a tool call from your phone.**" Follow it with two or three plain sentences: the row says approval, plan or question; one key, one tap or a notification answers; a changed question types nothing.
  - A second bullet, "**The task record has one form.**"
  - Under `### Fixed`, "**A newer build's state stays put.**"
  - Each headline is 7 words or fewer.
- Done when: the entry reads in the owner's terms, with no internal names.
- Commit: `docs(changelog): approvals from the phone, one record form, versioned state (#552)`

**25. The landing page says Pocket approves**

- Files: www/index.html.
- Test first: `.github/scripts/landing-guard.sh "feat: ..." <body-file> origin/main` passes with a `www/` change.
- Run: the guard script. Before: it fails for a feat title with no www change. After: ok.
- Do: in the Pocket section (`id="pocket"`, around line 251), add one calm line: a buzz for a tool call carries Approve and Decline, and the phone asks for the unlock first. Keep DESIGN.md's tone.
- Done when: the guard passes, and the page renders with no new layout.
- Commit: `docs(www): Pocket answers an approval from the lock screen (#552)`

**26. Review**

- Run `builder:review` on the branch, against docs/superpowers/specs/2026-11-30-record-waits-versions-design.md, with `go test ./...`, `swift test --package-path ios/MatchbloxKit` and `make -C ios build`.
- Do: check each done-when line and each anti-goal against the table below. Run the hand checks for done-when lines 4 to 6 on a paired phone.
- Done when: the review has no open blocker.

## Changes during build

- After the hand check (2026-12-01): a tapped notification opened another session, because the push numbers taken back from moved-aside files could stand for two sessions (86f2a18c, tests in `internal/push/numbers_test.go`). Pocket now reopens the console it left from (`LastPlace`, tests in `OpeningTests.swift`), as the owner ruled.
- Task 14: the live plan menu (`testdata/menus/claude-plan-2.1.332.txt`) has no "No" option. Approve is option 2, "Yes, manually approve edits". Reject on a plan is the Esc key, not a digit (spec ruling of 2026-11-30). `menu.Answers` returns the reject as a key, so a plan's reject is Esc. `choose` sends it only after the same signature check. Every later task that sends Reject (18 to 23) uses that key.
- Task 7: a store that came up off re-reads its file before a write and never writes over a repaired file (43b5329f); tasks 8 and 9 follow the same rule.
- Task 10/11: the launch Request is quoted with `> `, and a switch carries a Request only from the service's memory (875a37d7).

## Lens findings

**Engineering**

- Size: the work touches about 45 files in one PR, by ruling. Change: the 25 tasks each end green, and part 3 goes first because it is self-contained and lowers the risk of the rest.
- Ordering: the off-store plumbing comes before any store moves. Change: task 2 sits before tasks 3 to 9, so each store task can assert the console words.
- Risk, signatures: the sampler reads screens with `Capture`, while `choose` reads with `liveScreen`, which may join wrapped lines. A sign from the sample could never match. Change: the push answer is minted from `liveScreen` at buzz time (task 20, `mintTicket`). The console signs its own watched screen, as `sendAnswer` does today.
- Risk, timing: Claude Code fires the permission hook before it draws the menu (`unreadGrace`, unread.go). A buzz sent at once would have no answer. Change: task 21 holds the buzz up to 5 s while `MenuUnread` is set.
- Risk, record check: a record checked mid-turn may be half written. Change: the flag is published only while the match rests (task 12). The check reuses `fillWork`'s read, so no new loop and no IO under `s.mu`.
- Risk, old records: matches launched before the upgrade keep the v1 template. Change: `unwrittenRecord` knows both (task 10), so `captureMatch` stays right for them.
- Risk, downgrade loop: an older build drops `format` when it writes an object file. The next upgrade migrates again and overwrites `<name>.v1`. No change: the copy then holds the newest old-format state, which is what a downgrade reads. The test in task 1 pins the overwrite.
- Testing: hostile cases are table rows in Go where possible. The lock-screen unlock cannot run in CI. No change, because the spec's cold read accepted a hand check, and task 23 names it.

**Design**

- Row text: `waits: approval · Bash` leads the second line, and the question follows. The record flag joins the same line after ` · ` and forces a second line. Change: tasks 12 and 16 assert the exact strings.
- Keys: `a` approve and `n` reject, only on a card that waits for an approval or a plan with known options. `n` keeps stop-night everywhere else. Change: task 18 adds a test that `n` still stops the night elsewhere. A wrong `n` only rejects, which is the safe side.
- One tap: Pocket's go arms on the first tap (`armGo`). The spec rules one tap for Approve. No change to the spec. The guards are `peekDead`, so no answer lands within 400 ms of a new menu, plus the signature check. Task 18 tests the peekDead refusal.
- Pocket: the strip sits above the belt in the belt's stamp and accent. The digits stay on the belt for other options. An older app ignores the unknown tokens (BoardBelt drops unknown tokens). Change: task 19 adds `testAnOldValueHasNoStrip`.
- Error words: one sentence everywhere, "The question changed. Open the match to see it." It lives in `proto.QuestionChanged`. Change: task 17 comes before the key and phone tasks.
- Store words: the exact spec sentences come from one helper type, so the console, `status` and serve.log agree. Change: task 1 tests the `Error()` text.

**Architecture**

- Phone to host: a local agent can dial the service socket and claim `Client: "phone"`, and it can read the pane and compute a sign. A signature alone does not prove the owner. Change: the service mints a one-use ticket per buzz and per device, held in memory only. It travels only inside the HPKE seal, and `choose` takes a phone act only with it (task 20). The gate's forced command gives the device id from the key line (task 22).
- The ticket has no clock. It dies when it is used, when the service restarts, or when the menu changes, because the sign check refuses it. No change: this follows the "until the menu changes" Call.
- One check for every path: the console, Pocket's belt (which is the console) and the phone all end in `choose`. Pocket's belt needs no ticket. Change: none needed; task 20 only widens the caller check.
- State-file boundary: object files keep their names and add two top-level fields. Arrays and maps move to `.v2.json` names and leave the old file for older builds. A newer or broken file is never written, renamed or deleted, and its store stays off. Change: tasks 3 to 9 delete every `.bad-` rename. The plan follows the Call over the Experience line for `alt-numbers`.
- `driven.json` off means the guard grants nothing. Change: task 9 tests it, because an off grant file must fail closed.
- Build version: `main.version` is set by ldflags in cmd/matchblox, so stores cannot import it. Change: `statefile.Build` is set in `init` (task 1).

## Done-when and anti-goals by task

| Spec line | Task |
|---|---|
| New match's record has eight sections; delete Next step and the row says `record: no Next step` | 10, 11, 12 |
| A record over the limit shows its count on the row | 11, 12 |
| A Bash approval shows `waits: approval · Bash`; one console key answers | 14, 15, 16, 18 |
| Pocket shows Approve and Reject above the belt; one tap answers | 19 |
| The notification carries Approve; a locked phone asks for the unlock; the command runs | 20, 21, 22, 23 (hand check) |
| Menu changed after the notification: nothing typed, the phone says the question changed | 17, 20, 23 (hand check) |
| Plan mode shows `waits: plan` with approve and reject keys | 14, 16, 18 |
| Restart: push and ⌥N numbers keep their values, no file moves aside | 3, 5 |
| A newer `numbers.json` stays unchanged; the console names the build and the way back | 1, 2, 3 |
| `chains.json` with no version: all chains kept, the file now has a version | 1, 7 |
| Anti-goal: an approval answered for a menu the owner did not see | 17, 18, 20 |
| Anti-goal: a notification approves while the phone is locked or in another hand | 20, 22, 23 |
| Anti-goal: a build moves, overwrites or deletes a newer build's file | 1, 3 to 9 |
| Anti-goal: a migration leaves no readable file | 1 |
| Anti-goal: matchblox rewrites the agent's record | 11, 13 |
| Anti-goal: the row flags a pre-change record as broken | 11, 12 |


## Changes after the cold read

This section amends the tasks above. Where a task and this section differ, this section wins. Each line names its task.

**Part 3**

- Task 1, `Read`: a file whose top level is not a JSON object is format 1 with an empty `written_by`. `Read` decodes the head only from an object. Test: `TestAnArrayFileIsFormat1`.
- Task 1, `Write`: `Write` reads the head on disk first. It refuses both a newer format (`NewerError`) and a file that does not parse (`BrokenError`). The refusal lives only in `statefile.Write`; stores keep no flag of their own for it. Test: `TestWriteRefusesABrokenFile`.
- Task 1, read-back seam: `File` gets an unexported `write func(path string, b []byte) error`, nil means the atomic write. `TestAMigrationReadsItsFileBack` sets it to write a truncated file and asserts that `Read` returns `BrokenError` and the `.v1` copy holds the old bytes. Add `TestASecondMigrationOverwritesTheCopy`: migrate from format 1 twice, and `<name>.v1` holds the second old file.
- Task 1, small: tests set `statefile.Build = "test"`. Each `File` literal sets `Dir: t.TempDir()`. "Missing" means `errors.Is(err, fs.ErrNotExist)`. A format with no migration step returns `GapError` ("<name> has format <n>, and this build has no step from it"), and the store stays off.
- Task 2: the push line is drawn in `internal/app/panels.go` (`m.push`, line 74); off lines draw beside it there. Replace `internal/app/machines.go` in the file map with `panels.go`. An off line is `<store>: <sentence>`, for example `holds: holds.v2.json was written by matchblox 0.72.0 …`. Tests assert the full line.
- Task 2, locking: `storeOff(name string, err error)` takes its own small mutex `offMu`, never `s.mu`. `loadChains` returns `(*chains.Store, error)`; its caller (`chainsLocked`) calls `storeOff` after it, which is safe because `offMu` is separate.
- Task 3: `TestNumbersFromANewerBuildStay` moves to `cmd/matchblox/push_test.go` and calls `wirePush` with a temp dir. The push line reads `push: numbers.json was written by …`: `OpenNumbers` returns the statefile error unwrapped, and `wirePush` drops its `"numbers: "` prefix. Run: `go test ./internal/push/ ./cmd/matchblox/ -run 'Numbers|Recover'`. `TestRecoverStillTakesBackBadFiles` is a guard that passes before and after; it is not a failing test.
- Task 4: `Status()` gives `starts: <sentence>`. The caller of `loadStarts` is `NewSender` (`internal/push/sender.go:90`). It keeps the error, and `Status()` reports it; `wirePush` passes it to `storeOff`. Drop the untestable "older build" line; the test asserts instead that `starts.json` keeps its bytes after a save.
- Task 5: `takeOver` keeps moving a pre-#553 array to `alt-numbers.json`; when `alt-numbers.v2.json` exists, `Open` reads only the v2 file. This is accepted: ⌥N numbers come back in one sample. `TestABrokenAltNumbersFileTurnsNumbersOff` breaks `alt-numbers.v2.json`.
- Task 6: "parking is off" is asserted in `cmd/matchblox/main_test.go`. Removing `Moved` changes `cmd/matchblox/main.go:968-970` in this task. Run: `go test ./internal/holds/ ./internal/recovery/ ./cmd/matchblox/`.
- Task 7: the chains file keeps its name. `chains.Store.MarshalJSON` adds `format` and `written_by` through `saved`, so the bytes compared against `wrote` already hold the head, and an unchanged store still skips the write. `Load` and `Save` keep their path argument; statefile takes `Dir` and `Name` from `filepath.Split(path)`. Add `internal/service/notice.go`, `internal/service/peersend.go` and the field `chainsOff` in `internal/service/service.go` to the file map. All three tests live in `internal/service`.
- Task 8: `state.Read` (used by `matchblox status`) reads only. It never migrates and never writes. Only the service's `Write` migrates. `Head` is not embedded in `Doc`; `state.Write` adds it at marshal time. The recorder reads the head once at start and caches it; a write checks the cached head, not the disk.
- Task 9: add `internal/service/driven.go` (the `merge:@` grants, line 113) and `internal/service/family.go` to the file map. The done-when check is `grep -rn '\.bad-' --include='*.go' internal | grep -v _test.go`, which prints only the comment and the reader in `internal/push/numbers.go`.

**Part 1**

- Task 10: the record opens with three lines, in order: `# Task record`, `Form: 2`, `Workspace: …`. `Form: 2` must be line 2. Request holds the owner's first launch words; on a switch it keeps the outgoing match's Request, and the switch text goes under Critical context with the capture note, each as a `> ` quote. `unwrittenRecord` counts a Form 2 record as unwritten when every section other than Request and Critical context still says `(none)`. The `refreshNext` change is in `matchcontext.go`; fix the file map. `recordWordLimit = 600` is defined in this task, not in task 11. The brief says "Write `(none)` for an empty section", not "unknown".
- Task 11: words count in every line after `Workspace:` and outside Request, headings excluded. `TestCheckRecordLeavesTheFileAsItIs` moves to task 12.
- Task 12: the per-file sum lives in `s.records map[string]recordSeen{sum [32]byte; flag string; told bool}` in `internal/service/service.go` (add it to the file map). The flag goes after the wait words, joined by ` · `, and is cut first when the line is too long. Run: `-run 'Record'`.
- Task 13: `news` reads `s.records[pane]`. Run: `-run 'Record'`.

**Part 2**

- Task 14: the opencode labels are in `internal/said/said_test.go:79`. Opencode draws buttons with no digits, so it gets no keys; `TestOpencodeAllowOnce` becomes `TestOpencodeGetsNoKeys`. Only Claude Code's "Yes" gets keys in this PR.
- Task 16: a permission wait that `WaitOf` cannot read still says `waits: approval`, with no tool name and no keys. Only a wait that is not a permission and not a plan says `waits: question`.
- Task 17: the app test is `TestAChangedMenuSaysTheQuestionChanged` in `internal/app/boardkeys_test.go`.
- Task 18: `a` and `n` answer only on a card that waits for an approval or a plan with known options, and only while the chat shows that card. Add `a` and `n` to `shadowsMain` for the card layer, so `TestKeymapsHaveNoCollisions` passes. From the list, `a` and `n` keep their main meanings. Done-when line 3 means: open the card, press `a`.
- Task 19: the belt value is exactly `a,n,1,2,3;up` when a card waits for an approval with known options, and the old value otherwise. Go asserts that string; Swift parses it in `testABeltWithApproveShowsTheStrip`.
- Task 20: a phone act is refused when `a.From` is any session pane (`sessionAt(a.From)` finds a session), not only a stoker pane. `TestAPhoneHelloFromAnAgentsPaneIsNotAPhone` uses an ordinary agent pane.
- Task 21: the plaintext builder is `sealedLine` in `seal.go`; the payload type keeps its name `Buzz`. `testdata/push/answer-vector.json` is written by `go test ./internal/push/ -run Vector -update`. A buzz waits while `MenuUnread` is set, up to 5 s from the queue item's `At`; after that it buzzes with no answer data.
- Lens findings: read "26 tasks". The overwrite test is `TestASecondMigrationOverwritesTheCopy` (task 1).

## Cold read

Cold read: 2026-11-30, 2 fresh reader(s). Blocker 2, major 22, nit 10. Fixed 32, contested 0, for the person 0, declined 2 (hand-run checks; line-number nits already right). Second read: 21 left.

Second read: 2026-11-30, the owner took each recommendation below. Each one wins over the task text and over "Changes after the cold read". A push for the CI run of tasks 19 and 23 still waits for its own yes.

- Blocker: `storeOff` is unexported but called from `cmd/matchblox`. Recommendation: export it as `Service.StoreOff`.
- Blocker: `recordTitle` ends with a blank line, so `Form: 2` sits on line 3. Recommendation: `Form: 2` is the first non-empty line after the title; tests assert that.
- Major: `a` and `n` in the chat. Recommendation: they answer only when the chat's input line is empty; any typed text keeps them as letters.
- Major: who owns the off state. Recommendation: `statefile.Write` refuses on every write by reading the head, so a fixed file works again with no restart; drop `chainsOff`, `t.off` and the "while off" skips.
- Major: Request on a switch. Recommendation: copy the outgoing Request when it is Form 2; otherwise Request holds the outgoing launch block, quoted, and `launch` is that text.
- Major: the key of `s.records`. Recommendation: the session id, so a `/clear` gives a fresh notice.
- Major: Codex keys. Recommendation: only Claude Code in this PR.
- Major: a permission wait. Recommendation: `Permits` or a queue item in state permission.
- Major: the plan menu wording waits for the live fixture (task 14). Recommendation: the builder captures it first and writes the rule from it.
- Major: tasks 19 and 23 run Swift only in CI. Recommendation: the builder pushes the branch for those two tasks and quotes the CI run.
- Nits: the belt string depends on the option count; `stoker.ReadMode` from setup reads only; the off prefixes are the file names; one type name, `sealedLine`; `answerMain` skips snapshots; three guard checks cannot fail.
