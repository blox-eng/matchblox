Spec: docs/superpowers/specs/2026-12-02-pocket-pane-stream-design.md
Spec approved: 2026-12-02
Test command: go vet ./... && go test -race $(go list ./... | grep -v '/internal/demo$')  (iOS: cd ios && make test, on macOS CI)
Plan approved: 2026-12-02 by the owner (with the fixes of the eng review and the second read)
Next: builder:build

# Plan: Pocket opens a session as a stream of its pane

Part 1 of 2 (the native chat is part 2). Every iOS step runs on macOS only: this Linux host has
no Swift. `cd ios && make test` (MatchbloxKit) runs in the workflow `ios` (`.github/workflows/ios.yml`,
job `ios`); `make -C ios uitest` runs in the workflow `ios-demo` (`.github/workflows/ios-demo.yml`).
Push the branch to run `ios`; open a draft PR to run `ios-demo`.

The work ships as three pull requests, in order (the owner, 2026-12-02): **PR A, host pane stream**
(Tasks 1–23): additive, behind `Hello.Panes`; an old Pocket keeps working, `--open` included.
**PR B, Pocket** (Tasks 25–41): the native session screen, raw console, the TestFlight script.
**PR C, removal** (Tasks 42–46): the old tap path goes; it lands only after the owner approves
PR B's TestFlight build. Each PR has its own docs, changelog, landing check and review task.

## What the code has today

- The gate (`cmd/matchblox/gate.go:24` `gateMain`) reads `SSH_ORIGINAL_COMMAND`. A phone key line
  (`gate phone <id>`) maps `matchblox serve --stdio` to `serve --stdio --phone` (`:127`) and
  `matchblox console --open <n>` to the console (`:132`, `isOpen`); it then sends the `focus:<n>`
  act (`:73-77` `gateFocus`, `:185`; `sendFocus` `:195`, bounded 2 s). The key line's id is not
  passed to `serve`.
- `serveStdio` (`cmd/matchblox/main.go:1133`) joins stdin/stdout to the local service;
  `phoneRelay` (`:1150`) rewrites the phone's hello to `Client: phone` but keeps the phone's own
  `Device` field.
- The service's hello sets `Phone: true` (`internal/service/service.go:1170`); `HandlePeer`
  (`:1163`) marks a phone (`:1229`), sends it `proto.Phone` snapshots, and refuses every phone act
  but `pick:` and a ticketed `choose:` (`:1284-1296`, `phoneOnlyPicks` `:1134`). The loop reads
  only `KindAct` envelopes. `client` (`:1059`) has no pane streams.
- `focus:<n>` (`internal/service/focus.go:30`, dispatched at `internal/service/actions.go:157`)
  resolves a push number through `PushNumbers.SessionOf` (`internal/push/numbers.go:226`), puts a
  `state.Focus` (`internal/state/state.go:74`, `:168`) in the doc for `focusFor` 10 s (`:16`;
  expired at `service.go:767`). The console's `takeFocus` (`internal/app/model.go:1529`, called
  `:1157`) then `focusJump` (`:1603`) polls for the phone's tty for `focusWait` 10 s (`:1518`) and
  runs `remote.FocusArgv`.
- `remote.FocusArgv` (`internal/remote/remote.go:477`) writes the per-session
  `@matchblox_back` (`sample.BackOption`, `internal/sample/tmux.go:305`). The way back `goTo`
  (`internal/panes/home.go:174`) first writes it into the server-wide `@matchblox_to`
  (`goToOption`, `:180`, `set-option -g`); `internal/panes/flip.go:45-49` reads and writes the same
  option. Two clients pressing back at once share it.
- The phone id: `phoneID` (`internal/proto/phone.go:120`), 12 hex of sha256 of
  `pane/pid/start`, unexported. `proto` does not import `push`, `push` does not import `proto`;
  both import `sample`.
- Push: `internal/push/payload.go:1-5` says a payload carries only numbers; `Need` (`:38`), `Top`
  (`:55`), `Buzz` (`:84`) name sessions by `N`; the buzz is built at `internal/push/sender.go:352`.
- Sizing: `mux.SizedMark` and `Tmux.RestoreWindow` (`internal/mux/copysize.go:64-107`) mark a
  window with its old `window-size` and put it back; `Service.restoreSized`
  (`internal/service/size.go:12`, called at `service.go:527`) restores every marked window at
  start, on the builder's server and the stoker's only.
- `Service.tmuxVersion()` (`internal/service/lifecycle.go:159`) gives `tmux -V` without `tmux `.
  `tmuxtest.Server(t)` (`internal/tmuxtest/tmuxtest.go:21`) gives a test its own tmux server.
  Pane ids of another server read `%3@server` (`mux.OnServer`, `mux.SplitPane`).
- Pocket: `SSHSession` (`ios/MatchbloxKit/Sources/MatchbloxKit/SSHSession.swift:6`) is one
  connection with one channel; `open(command:pty:)` (`:37`). `HostPhoneFeed`
  (`ios/Matchblox/HostPhoneFeed.swift:53`) dials its own `SSHSession` per try, retried by
  `QuietRetry` (waits 1, 2, 4, 8, 10 s); the console dials another per screen. `PhoneStream`
  (`ios/MatchbloxKit/Sources/MatchbloxKit/PhoneStream.swift`) speaks the phone hello and emits
  `.fallback` for an old host; `NeedsYouModel.onFallback` (`ios/Matchblox/NeedsYouModel.swift:86`)
  and `MatchbloxApp.swift:220` then route to the console with `Opening.fallbackLine`.
- Routing: `MatchbloxApp` holds `linkOpens`, `route`, `jump`, `over`, `fromNeedsYou`
  (`ios/Matchblox/MatchbloxApp.swift:97-109`); `Route.console(Host, open: Int?)`
  (`Opening.swift:7`); a tap opens by number (`NeedsYouView.swift:440`, `OpenLink.swift:36`
  `command`, `IslandPrefs.swift:191-202`, `IslandLook.swift:95` and `:259`,
  `MatchbloxApp.swift:67-68`). `ConsoleView.jump(to:)` (`ConsoleView.swift:792`) reconnects on a
  number. `BOX` calls `openHome()` (`MatchbloxApp.swift:297`), which sets `over`.
- `AgentSignalFilter` is used only in `ConsoleView.swift:1069`. `UnlockGrace.window` is 300 s.
- The demo: `DemoPhoneStream` (`ios/Matchblox/DemoPhoneStream.swift`, added per computer by
  `NeedsYouModel.connect`, `NeedsYouModel.swift:150`) feeds Needs you in process from
  `testdata/phone/demo.json`, whose sessions already carry ids (`ios-native-list` on desk is
  `0826bd707857`, `rate-limits` `7f8905ec3101`, `pocket-belt` `7acd9832c4cd`); the console demo runs Go in process (`cmd/mbdemolib`).
  UI tests: `ios/MatchbloxUITests/{NeedsYouTests,DemoConsoleTests}.swift`.
- Unmerged: `origin/fix/demo-before-pairing` (it merges `fix/open-unnumbered-session`).

## File map

Host (Go):
- `internal/sample/phoneid.go` (create) — `PhoneID(Session) string`, the one hash.
- `internal/proto/phone.go` (change) — uses `sample.PhoneID`; adds `IsPhoneID`.
- `internal/proto/pane.go` (create) — the pane wire: kinds, bodies, `SnapshotLines`, `MaxInput`, `PaneSilence`, `PaneGrace`.
- `internal/proto/proto.go` (change) — `Hello.Panes`; drop the `Focus` alias.
- `internal/panestream/parse.go` (create) — control-mode line parser (output, blocks, pause, exit, window changes) and `%output` unescape.
- `internal/panestream/ctl.go` (create) — one `tmux -C` client: commands in order, one pane's output.
- `internal/panestream/snapshot.go` (create) — the capped snapshot through the control client.
- `internal/panestream/ring.go` (create) — sequence numbers and the resume ring.
- `internal/panestream/size.go` (create) — `Sizer`: the size rule with `on Pocket`, by window, counted.
- `internal/mux/pocketmark.go` (create) — `PocketMark`: everything a taken window needs back, and `RestorePocket`.
- `internal/service/size.go` (change) — restore pocket marks at start and after the first sample, on every server matchblox samples.
- `internal/panestream/version.go` (create) — `Streams(tmuxVersion) bool` (3.2 or later).
- `internal/service/panes.go` (create) — open, input, size, close, ping; the stream table and grace.
- `internal/service/panes_test.go`, `internal/service/panes_tmux_test.go` (create) — its tests.
- `internal/service/service.go` (change) — `HandlePeer` routes the pane kinds of a phone; hello `Panes`.
- `internal/service/focus.go`, `focus_test.go` (delete); `actions.go`, `state/state.go` (change) — the focus act goes.
- `internal/app/model.go` (change) — `takeFocus`, `focusJump`, `focusWait`, `focusAt` go; `focusGone` stays (the desk stand-in uses it).
- `internal/app/asker.go`, `internal/logos/logos.go`, `internal/panes/home.go`, `cmd/matchblox` `homeListing`, `internal/sample/tmux.go` (`ClientActivity`), `internal/mux/tmux.go` (`TypedAt`) (change) — client readers skip control clients (`#{client_control_mode}`).
- `cmd/matchblox/gate.go`, `gate_test.go` (change) — `--device <id>` for a phone's serve; `--open` goes.
- `cmd/matchblox/main.go`, `serve_test.go` (change) — `--device`; the relay sets `Device` from it.
- `cmd/matchblox/sshd_test.go` (change) — a pane opens through sshd and the gate; `internal/service/service.go` gains `SampleWith`, the test seam it needs.
- `internal/panes/home.go`, `flip.go`, `home_test.go`, `home_linux_test.go` (change) — the way back per client.
- `internal/push/payload.go`, `sender.go`, `state.go` (change) — the phone id in buzz and island; `numbers.go`, `numbers_test.go` (change) — `SessionOf` goes (Task 43).
- `testdata/push/*.json` (change), `testdata/phone/pane.json` (create), `testdata/phone/demo-panes.json` (create) — shared vectors and the demo's panes (`demo.json` already has ids).

Pocket (Swift):
- `ios/MatchbloxKit/Sources/MatchbloxKit/PaneWire.swift` (create) — Codable mirror of `proto/pane.go`.
- `.../PhoneStream.swift` (change) — `panes` from the hello, the pane kinds, ping; `.outdated` replaces `.fallback`.
- `.../LinkSchedule.swift` (create) — the link's clock: foreground connect, grace, probe, liveness, retry.
- `.../HostLinkCore.swift` (create) — one connection per computer over a `LinkTransport`; feed and streams share it.
- `.../PaneScreen.swift` (create) — one open session: snapshot, output order, resume, dim, input by stream.
- `.../Router.swift` (create) — the one route state; `Opening.swift` (change) — `Route` cases, `updateLine`, no `fallback`.
- `.../OpenLink.swift`, `IslandPrefs.swift`, `Return.swift`, `LastPlace.swift` (change) — links and places by phone id.
- `.../IslandState.swift`, `IslandLook.swift` (change) — `id` on `Need`, `Top`, `BuzzEvent`; links by id.
- `.../RawConsole.swift` (create) — the home setting.
- `.../HostStore.swift` (change) — the demo leaves once a computer is paired (carried).
- `ios/MatchbloxKit/Tests/MatchbloxKitTests/*Tests.swift` (create or change) — one file per Kit type above.
- `ios/Matchblox/HostLink.swift` (create; replaces `HostPhoneFeed.swift`, deleted) — `SSHSession` + device key as a `LinkTransport`, the app's link registry.
- `.../DemoPanes.swift` (create, Kit) and `ios/Matchblox/DemoPaneStream.swift` (create) — the demo's in-process pane stream: the answers, and their transport.
- `ios/Matchblox/AgentTerminalView.swift` (create) — the console's tuned terminal view, extracted: hardware keys, edit menu and selection, IME, belt and head; `ConsoleTerminalView.swift` (change) keeps only the tmux-only gestures on top of it.
- `ios/Matchblox/SessionView.swift` (create) — the native session screen: `AgentTerminalView` fed by `PaneScreen`, belt, `‹`.
- `ios/Matchblox/MatchbloxApp.swift`, `NeedsYouModel.swift`, `NeedsYouView.swift`, `HostsView.swift`, `ConsoleView.swift` (change) — the router, links by id, the setting, raw-only console.
- `ios/MatchbloxBuzz/NotificationService.swift` (change) — the buzz link by id.
- `ios/MatchbloxUITests/SessionTests.swift` (create) — the session screen on the demo.
- `ios/project.yml` (change) — bundles `testdata/phone/demo-panes.json`.

Docs (one change per PR):
- `CHANGELOG.md` (Unreleased) in each PR; `docs/phone.md` and `www/index.html` in PR B; `docs/phone.md` in PR C.

## Tasks

### PR A: host pane stream (Tasks 1–20)

Additive, behind `Hello.Panes`: an old Pocket keeps working, `--open` included (the owner, D6).

#### Task 1: one phone id, exported, with its form check

- **Files:** `internal/sample/phoneid.go`, `internal/sample/phoneid_test.go`, `internal/proto/phone.go`, `internal/proto/phone_test.go`.
- **Test first:** `TestPhoneIDIsTwelveHexOfPanePIDStart` — `sample.PhoneID(Session{Pane: "%3", PID: 41, Start: 9})` equals the first 12 hex of `sha256("%3/41/9")`, and `proto.Phone(doc, "desk").Sessions[0].ID` equals it. `TestIsPhoneID` — true for `a1b2c3d4e5f6`; false for `A1B2C3D4E5F6`, `a1b2c3d4e5f`, `a1b2c3d4e5f60`, `../../etc/pa`, `%3`, `""`.
- **Run:** `go test ./internal/sample ./internal/proto -run 'PhoneID'` — before: build fails, `sample.PhoneID` undefined. After: passes.
- **Do:** move the hash of `phoneID` to `sample.PhoneID(s Session) string`; `proto.Phone` calls it; delete `phoneID`; add `proto.IsPhoneID(v string) bool` (12 lowercase hex, as on commit `c52064c5`).
- **Done when:** both tests pass and no `phoneID` is left in `internal/proto`.
- **Commit:** `refactor(proto): one exported phone id, in sample`

#### Task 2: the service finds a listed agent pane by its phone id, and only that

Surface: authentication; an agent's tools
- **Files:** `internal/service/panes.go`, `internal/service/panes_test.go`.
- **Test first (hostile first):** `TestPaneOfPhoneIDRefusesWhatIsNotListed` — a service whose doc lists `api` (`%3`, pid 41) and `web` (`%5`, pid 52): `paneOfPhoneID(sample.PhoneID(Session{Pane: "%0", PID: 7}))` (a plain shell, not in the doc) → `errNotListed`; the id of build-box's `api` (`Session{Pane: "%3", PID: 99, Start: 4}`, another computer's pane) → `errNotListed`; `"%3"`, `"ABCDEF012345"` → `errNotListed` before any lookup. Then `TestPaneOfPhoneIDFindsEverySession` — `api` with `Number: 0`, `web` with `Number: 12`, and a session whose `SessionID` is still empty (the case of commit `fad8d709`) each resolve to their pane; a listed session with `Pane: ""` → `errOutsideTmux`.
- **Run:** `go test ./internal/service -run PaneOfPhoneID` — before: build fails. After: passes.
- **Do:** `func (s *Service) paneOfPhoneID(id string) (sample.Session, error)`: refuse a value that is not `proto.IsPhoneID`; under `s.mu`, walk `s.cur.Sessions`, match `sample.PhoneID(x) == id`; a match with an empty `Pane` returns `errOutsideTmux`; no match returns `errNotListed`. Never read a pane id from the request.
- **Done when:** both tests pass.
- **Commit:** `feat(service): a phone id names one listed agent pane`

#### Task 3: the pane wire, with a shared vector

Surface: personal data
- **Files:** `internal/proto/pane.go`, `internal/proto/pane_test.go`, `testdata/phone/pane.json`, `.github/workflows/ios.yml`, `.github/workflows/ios-demo.yml`.
- **Test first (hostile first):** `TestPaneOpenTakesNoLinesAndNoPane` — decode `{"id":"a1b2c3d4e5f6","cols":40,"rows":20,"lines":999999,"pane":"%0","server":"x"}` into `PaneOpen`; re-encode; the JSON has only `id`, `cols`, `rows`. Then `TestPaneWireMatchesTheVector` — `testdata/phone/pane.json` is one JSON array of `{"kind": <kind>, "json": <body>}`, one entry per body (fixed bytes, fixed seq); the test decodes each `json` into the type of its `kind` and compares with the Go value as decoded values (`reflect.DeepEqual`), never as bytes (`-update` writes the file).
- **Run:** `go test ./internal/proto -run Pane` — before: build fails. After `-update` once: passes, and again without the flag.
- **Do:** A nil `Resume` (and every nil pointer) is left out (`omitempty`); Swift leaves it out the same way (`encodeIfPresent`), Task 21. JSON tags snake_case, as the rest of `proto`: `id`, `cols`, `rows`, `resume`, `stream`, `seq`, `err`, `code`, `resumed`, `snapshot`, `cursor_x`, `cursor_y`, `alt`, `text`, `data`, `reset`, `why`. Kinds `KindOpen "open"`, `KindOpened "opened"`, `KindOutput "output"`, `KindInput "input"`, `KindSize "size"`, `KindClose "close"`, `KindEnded "ended"`, `KindPing "ping"`, `KindPong "pong"`. Bodies: `PaneOpen{ID; Cols, Rows int; Resume *PaneResume}`, `PaneResume{Stream string; Seq uint64}`, `PaneOpened{Stream, Err, Code string; Resumed bool; Snapshot *PaneSnapshot}` (codes `gone`, `notmux`, `tmux`, `refused`), `PaneSnapshot{Seq uint64; Cols, Rows, CursorX, CursorY int; Alt, CursorOn, KeypadCursor, Keypad bool; ScrollUpper, ScrollLower int; Text string}` (tags `alt`, `cursor_on`, `keypad_cursor`, `keypad`, `scroll_upper`, `scroll_lower`), `PaneOutput{Stream string; Seq uint64; Data []byte; Reset *PaneSnapshot}`, `PaneInput{Stream string; Data []byte}`, `PaneSize{Stream string; Cols, Rows int}`, `PaneClose{Stream string}`, `PaneEnded{Stream, Why string}`. Constants `SnapshotLines = 2000`, `MaxInput = 4096`, `PaneSilence = 15 * time.Second` (a phone with a stream that says nothing this long is dropped), `PaneGrace = 15 * time.Second` (a dropped link's streams wait this long): the window is back within 30 s of the drop. Add `testdata/phone/**` to the `paths` of both iOS workflows if absent.
- **Done when:** both tests pass without `-update`.
- **Commit:** `feat(proto): the pane stream's wire`

#### Task 4: read tmux control mode

- **Files:** `internal/panestream/parse.go`, `internal/panestream/parse_test.go`.
- **Test first:** `TestParseLine` — table: `%output %3 hi\015\012` → `Output{Pane: "%3", Data: "hi\r\n"}`; `%output %3 a\134b` → `a\b`; `%extended-output %3 120 : hi` (what tmux sends once `pause-after` is set; checked on tmux 3.4) → `Output{Pane: "%3", Data: "hi"}`; `%begin 1 2 1` / `%end 1 2 1` / `%error 1 2 1` → block marks with the command number; `%pause %3` → `Pause{"%3"}`; `%exit` → `Exit`; `%window-close @1`, `%unlinked-window-close @1`, `%layout-change @1 …` → `WindowChange{"@1"}`; `%window-renamed @1 x` → ignored; a line inside a block → `BlockLine`.
- **Run:** `go test ./internal/panestream -run Parse` — before: build fails. After: passes.
- **Do:** `parseLine(line []byte, inBlock bool) Event`; `%extended-output <pane> <age> … : <data>` is read as `%output` (the data starts after ` : `); `unescape(b []byte) []byte` turns `\ooo` into the byte and leaves every other byte.
- **Done when:** the test passes.
- **Commit:** `feat(panestream): read tmux control mode`

#### Task 5: one control client per stream, on the pane's server, that never sizes the window

- **Files:** `internal/panestream/ctl.go`, `internal/panestream/ctl_tmux_test.go`.
- **Test first:** `TestCtlStreamsOnlyItsPane` — on `tmuxtest.Server`, panes A and B in one session; `Open(ctx, server, A)`; `printf one` in A and `printf two` in B; within 2 s the client's `Output()` has `one`, never `two`. `TestCtlMovesNoClient` (hostile first; probe on tmux 3.4: `attach-session -t <pane>` made that pane's window current for every client of the session) — a desk client on window 1 of a session; `Open(ctx, server, B)` on a pane of window 2: the desk client's `#{window_id}` and `#{pane_id}` are unchanged. `TestCtlLeavesTheWindowSize` — a desk client (`tmux -L <server> -C attach` with `refresh-client -C 200x50`) holds the window at 200x50; `Open` a stream on it; `display -p '#{window_width}x#{window_height}'` still says `200x50`.
- **Run:** `go test -race ./internal/panestream ./internal/app ./internal/logos ./internal/panes ./internal/sample ./internal/mux -run 'Ctl|ControlClient'` — before: build fails (`panestream`), and the three skip tests fail (the control client is picked or counted). After: passes (skips without tmux).
- **Do:** `Open(ctx, server, pane string) (*Ctl, error)` reads the pane's `#{session_id}` (`display -p -t <pane>`) and starts `mux.Command(server, "-C", "attach-session", "-t", "$N", "-f", "ignore-size")` (the session, never the pane; add `read-only` to `-f` only if `TestInputReachesOnlyItsStreamsPane` still passes with it — check, and say which in the commit) with `exec.CommandContext` (no shell), then `refresh-client -f pause-after=2`. Never `refresh-client -C`. A reader goroutine parses lines; `Run(args ...string) (string, error)` writes one command line (each arg quoted for tmux) and waits for its `%end`/`%error`, in order. The reader never blocks: it appends this pane's output to a bounded buffer (1 MiB) that a sender goroutine drains, and answers `Run` at once, so `Run` (send-keys, `pane_dead`, a reset snapshot) never waits behind a stalled phone. `Output() <-chan []byte` carries only this pane's `%output`/`%extended-output`; `Paused() <-chan struct{}`; `Changed() <-chan struct{}` (a `WindowChange`); `Close()` kills the process. Commands and output share one reader, so a reply orders against the output around it.
- **Also (lens E2, eng review 3):** a control client is a tmux client, and matchblox reads clients in several places. `#{client_control}` is no format (it expands empty); use `#{client_control_mode}`, as `mux.Notice` does (`internal/mux/copysize.go:50`). Skip clients whose `#{client_control_mode}` is 1 in: the desk's tty pick for Enter (`deskOf`, `internal/app/asker.go`), `logos.Viewers` (`internal/logos/logos.go:127`, the service's TERM), `sample.ClientActivity` (read by the stoker, `internal/service/stoker.go:200`), `mux.TypedAt` (read at `internal/service/peersend.go:517`), and the console counts: `panes.ParseHomeList` counts `#{session_attached}` from list-sessions, which counts control clients, so the home count reads `list-clients -F '#{client_session}	#{client_control_mode}'` instead. Tests, each with a control client that attached last: `TestDeskOfSkipsAControlClient` (`internal/app`), `TestViewersSkipAControlClient` (`internal/logos`), `TestClientActivitySkipsAControlClient` (`internal/sample`), `TestTypedAtSkipsAControlClient` (`internal/mux`), `TestHomeListSkipsAControlClient` (`internal/panes`: a control client on console session `matchblox-2`; before: counted 1 and `phoneConsole` skips that console; after: 0). The `client-attached` hook (`internal/panes/home.go`) already sends `ViewerKey` only at a console; `TestAControlClientSendsNoViewerKey` keeps it so.
- **Also (change during build, Surface: an agent's tools):** a command's reply is not escaped, so a pane's own text can carry `%end <n> <t> <f>`, `%output %9 forged` or `%exit` inside a block. `Ctl.Run` closes a block only on the `%end`/`%error` whose number, time and flags equal its `%begin`'s; every other line inside the block is reply text, never an event. Hostile test first: `TestCtlRunIgnoresAForgedEnd` — a pane prints `%end 1 9999 1`, `%output %9 forged` and `%exit` into its history; `Run("capture-pane -p -t <pane> -S -50")` returns all three as text lines, `Output()` yields no `forged`, and the client stays open.
- **Done when:** the four `Ctl` tests and the six control-client tests pass under `-race`, each in its package.
- **Commit:** `feat(panestream): a control client for one pane`

#### Task 6: the snapshot: the screen and at most 2000 lines of history, in order

Surface: personal data; secrets
- **Files:** `internal/panestream/snapshot.go`, `internal/panestream/snapshot_tmux_test.go`.
- **Test first (hostile first):** `TestSnapshotHoldsAtMost2000LinesOfHistory` — a pane with `history-limit 10000` prints `TOKEN=abc` on its first line, then `seq 2 5000`; `Snapshot(ctl, pane)`: `Text` has no `TOKEN=abc`, has `5000`, and its line count is at most `proto.SnapshotLines + rows`. Then `TestSnapshotThenOutputIsInOrder` — `Snapshot`, then `printf after`: `after` comes on `Output()` and is not in `Text`. `TestSnapshotCutsAtTheCaptureEnd` (second read 12) — a pane prints `early` between `Open` and the capture, then `late` after it: `early` is in `Text` and never on `Output()` after the snapshot; `late` comes on `Output()` with a seq after the snapshot's. `TestSnapshotCarriesTheModes` — one pane per mode (the owner, D3): `printf '\033[?25l'` → `CursorOn` false; `'\033[?1h'` → `KeypadCursor` true; `'\033='` → `Keypad` true; `'\033[3;10r'` → `ScrollUpper` 2, `ScrollLower` 9; `'\033[?1049h'` → `Alt` true. `TestASnapshotOf2000StyledLinesIsUnder1MiB` (eng 8) — 2000 lines with colours: the encoded `opened` is under 1 MiB; the test logs its bytes and ms. `TestSnapshotCarriesTheCursor` — a pane that runs `sh -c 'printf ab; sleep 60'` (no prompt): `CursorX == 2`, `CursorY == 0`.
- **Run:** `go test -race ./internal/panestream -run Snapshot` — before: build fails. After: passes.
- **Do:** `Snapshot(c *Ctl, pane string) (proto.PaneSnapshot, error)` runs through `c.Run`: `display-message -p -t <pane> '#{cursor_x},#{cursor_y},#{alternate_on},#{pane_width},#{pane_height},#{cursor_flag},#{keypad_cursor_flag},#{keypad_flag},#{scroll_region_upper},#{scroll_region_lower}'`, then `capture-pane -p -e -t <pane> -S -<SnapshotLines>`. Output the control client read before the capture's `%end` is already in the snapshot: drop it; only output after `%end` goes on, after the snapshot's seq. The line count is a constant: nothing a phone sends reaches it. The service sets `Seq` (Task 7).
- **Done when:** the six tests pass.
- **Commit:** `feat(panestream): a capped snapshot in order with the output`

#### Task 7: sequence numbers and a resume ring

- **Files:** `internal/panestream/ring.go`, `internal/panestream/ring_test.go`.
- **Test first:** `TestRingResumes` — `r := NewRing(1 << 20)`; push 3 chunks (seq 1..3); `Since(1)` returns chunks 2 and 3; `Since(3)` returns none, ok. `TestRingTooOld` — with a 16-byte cap, push 10 chunks of 4 bytes; `Since(1)` returns ok=false (too old); `Since(9)` returns chunk 10. `TestRingResetStartsOver` — `Reset(seq)` drops the chunks; `Since(older)` is too old.
- **Run:** `go test ./internal/panestream -run Ring` — before: build fails. After: passes.
- **Do:** `NewRing(cap int) *Ring`; `Push(data []byte) uint64` (next seq), `Since(seq uint64) ([]Chunk, bool)` with `Chunk{Seq uint64; Data []byte}` (the caller fills `Stream` when it sends), `Reset(seq uint64)`, `Seq() uint64`. Cap 1 MiB in the service. "Too old" means: seq before the oldest kept chunk, or a stream the service no longer has.
- **Done when:** the three tests pass.
- **Commit:** `feat(panestream): sequence numbers and a resume ring`

#### Task 8: the size rule: the window takes the phone's size and says `on Pocket`, then gives it all back

- **Files:** `internal/panestream/size.go`, `internal/panestream/size_tmux_test.go`, `internal/mux/pocketmark.go`, `internal/mux/pocketmark_test.go`, `internal/service/size.go`, `internal/service/size_test.go`.
- **Test first (hostile first):** `TestTakeClampsTheSize` — `z := NewSizer()`; `z.Take(ctl, pane, 100000, 0)` sizes the window 500x5 (clamp 20..500 x 5..200). Then `TestTakeAndGive` — desk client 200x50 (as Task 5), a window-local `window-status-format` `#I:#W`; `z.Take(ctl, pane, 40, 20)`: the window is 40x20, its window-local formats are `#I:#W#[default] on Pocket` and (for the current one, unset before) the global value plus the suffix, and `@matchblox-pocket` is set; `z.Give(ctl, pane)`: 200x50, the window-local `window-status-format` is `#I:#W` again, `window-status-current-format` is unset again, no mark. `TestTwoStreamsGiveOnTheLast` — two takes on one window; the first give keeps 40x20; the second restores. `TestTakeZoomsASplitWindow` (the owner, D2) — the console beside the agent: `Take` zooms the agent pane; `Give` unzooms and `#{window_layout}` equals the one before. `TestLayoutRoundTripShrunkWhileZoomed` (eng 7) — take 40x20 on a split window, give: the layout string is the one before, after `select-layout`. `TestRestorePocketAfterACrash` (`internal/mux`) — take, then kill the control client without `Give`; `Tmux{Server: s}.RestorePocket(window, mark)` brings back size, formats and zoom. `TestRestoreCoversEveryServer` (`internal/service`) — a marked window on a third tmux server whose pane is in the first sample is restored after that sample.
- **Run:** `go test -race ./internal/panestream ./internal/mux ./internal/service -run 'Take|Give|RestorePocket|RestoreCovers'` — before: build fails. After: passes.
- **Do:** `mux.PocketMark = "@matchblox-pocket"`, a window option holding JSON `{"window_size": <window-local value or "">, "cols", "rows" (the size at the take), "fmt", "cur_fmt" (window-local values or ""), "zoomed": <was zoomed>, "layout": <#{window_layout}>}`; `Tmux.PocketWindows()` and `Tmux.RestorePocket(window, mark string) error` put each back (a `manual` window-size gets its size back; any other is set or unset, and tmux refits the window to its clients), then `select-layout` the kept layout and unzoom if the window was not zoomed, then drop the mark. Zoom is undone at `Give` and by the crash restore; `on Pocket` on the desk explains the zoom (the owner, D2). `panestream.Sizer` (one type, `NewSizer()`), keyed by server and window with a count; `Take(c *Ctl, pane string, cols, rows int) error` on the first take of a window reads the window-local values (`show-options -wqv`), writes the mark, zooms the pane if the window has more than one and is not zoomed, sets each window-local format to (its window-local value, else the global one) + `#[default] on Pocket`, then `resize-window -t <window> -x cols -y rows`; a later take only resizes. `Give(c *Ctl, pane string) error` on the last runs `RestorePocket`. The service keeps one `s.sizer` (made in `service.New`). `Service.restoreSized` also restores pocket marks, on every server matchblox samples: the builder's, the stoker's, and each server named by a pane in a sample (`mux.SplitPane`); it runs at start and once more after the first sample.
- **Done when:** the seven tests pass.
- **Commit:** `feat(panestream): the phone takes the window's size and the desk sees on Pocket`

#### Task 9: a phone opens a pane and gets its snapshot as the one reply

Surface: authentication; personal data
- **Files:** `internal/panestream/version.go`, `internal/panestream/version_test.go`, `internal/service/panes.go`, `internal/service/service.go`, `internal/service/panes_tmux_test.go`.
- **Test first (hostile first):** `TestOpenIsRefusedToAllButAPhone` — a console hello sends `open` for `api`'s id → `opened` with `Code: "refused"`, no control client started (count `Open` calls through a seam `s.openCtl`). `TestOpenFromAnAgentsPaneIsRefused` — a phone hello whose caller pid sits in `api`'s pane (`PeerPane` stub) → `refused`. `TestOpenUnknownIDSaysGone` — an id not listed → `Code: "gone"`; a listed session with no pane → `Code: "notmux"`. `TestOpenOnOldTmuxSaysTmux` — `s.tmuxV = "3.1"`, `s.tmuxAt = time.Now()` (the cache `tmuxVersion` reads, `lifecycle.go:159`) → `Code: "tmux"`; with it `TestStreams` (`panestream`): true for `3.2`, `3.2a`, `3.4`, `3.10`, `next-3.6`, `master`; false for `3.1c`, `2.9`, `none`, `""`. Then `TestOpenAnswersOnceWithTheSnapshot` — on `tmuxtest.Server` with `api` listed: the envelope answering `open` (id `o1`) is `opened` with envelope id `o1`, a `Stream` of 32 hex, `Snapshot.Text` holding the pane's marker; a later `printf more` arrives as `output` with `Seq` 1 more than the snapshot's.
- **Run:** `go test -race ./internal/panestream ./internal/service -run 'Open|Streams'` — before: build fails (`panestream.Streams`, `paneKind` undefined). After: passes.
- **Do:** in `HandlePeer`'s loop, route `KindOpen`, `KindInput`, `KindSize`, `KindClose`, `KindPing` to `s.paneKind(cl, h, pid, env)`; a non-phone client gets `opened{Code: "refused"}` for `open`, and an `error` envelope `pane streams go only to a phone` (with the request's envelope id) for `input`, `size`, `close` and `ping`. `paneOpen`: the phone is `s.phoneOf(h, pid, cl.from)` — `cl.from` is the act `HandlePeer` already builds from the caller's pid (`service.go:1226`, `callerPane`), so an open from an agent's pane finds no phone; empty → `refused`. Then `panestream.Streams(s.tmuxVersion())` (major.minor 3.2 or later, after an optional `next-`) else `tmux`; `paneOfPhoneID`: `errNotListed` → `gone`, `errOutsideTmux` → `notmux`; `panestream.Open` on the pane's server; `s.sizer.Take` with the asked size; `Snapshot` (cut at the capture's `%end`, Task 6); stream id 16 random bytes in hex; reply once with `opened`; then a goroutine drains the stream's buffer (Task 5) in 16 ms envelopes, pushes each into the stream's `Ring` and sends `output`. Keep streams in `cl.streams` (this connection) and `s.streams` (by id, with the device).
- **Done when:** the six tests pass.
- **Commit:** `feat(service): a phone opens an agent's pane by its id`

#### Task 10: keys reach only the pane of the stream they name

Surface: an agent's tools; authentication
- **Files:** `internal/service/panes.go`, `internal/service/panes_tmux_test.go`.
- **Test first (hostile first):** `TestInputReachesOnlyItsStreamsPane` — one phone connection opens `api` (stream A) then `web` (stream B, the one on screen); `input{Stream: A, Data: "ls-a"}` then `input{Stream: B, Data: "ls-b"}`: `capture-pane` of `api` holds `ls-a` and not `ls-b`; `web` holds `ls-b` and not `ls-a`. `TestInputOfAnotherConnectionIsRefused` — connection 2 sends `input` with connection 1's stream id → a `KindError`, and neither pane changed. `TestInputPastTheCapIsRefused` — 5000 bytes → an `error` envelope with the input's envelope id and the text `input over 4096 bytes`, nothing typed. `TestInputSendsControlBytes` — `\x03` reaches the pane as C-c (a `sleep 30` there ends).
- **Run:** `go test -race ./internal/service -run Input` — before: fails, input ignored. After: passes.
- **Do:** `paneInput`: find the stream in `cl.streams` only (never `s.streams`); refuse over `proto.MaxInput`; send through the stream's control client `send-keys -H -t <pane> <hex>…`, 512 bytes per command. The pane comes from the stream, fixed at open.
- **Done when:** the four tests pass.
- **Commit:** `feat(service): keys from the phone reach the pane of their stream`

#### Task 11: the phone's size, close, and an ended pane

- **Files:** `internal/service/panes.go`, `internal/service/panes_tmux_test.go`.
- **Test first:** `TestSizeResizesTheWindow` — `size{A, 50, 30}` → window 50x30. `TestCloseGivesTheSizeBack` — `close{A}` → desk size, no `on Pocket`, control client gone (`list-clients -F '#{client_control_mode}'` has no 1). `TestOneMissingSampleEndsNothing` (the owner, D4) — one sample without `api`'s session, then it is back: the stream goes on; two samples in a row without it: `ended`. `TestAnEndedPaneSaysEnded` — `api`'s session has a second pane; `kill-pane -t <api>` (the session lives on, no `%exit`) → `ended{A, Why: "gone"}` within 3 s, size given back.
- **Run:** `go test -race ./internal/service -run 'Size|Close|Ended'` — before: fails. After: passes.
- **Do:** `paneSize` debounces 100 ms and calls `s.sizer.Take(st.ctl, st.pane, cols, rows)`; on each `Ctl.Changed()` the stream runs `display -p -t <pane> '#{pane_dead}'` through its control client: an error (no such pane) or `1` means the pane ended. That (tmux's word: the pane dead or missing), `paneClose`, `%exit`, or two samples in a row without the session ends the stream — never one sample (the owner, D4): `s.sizer.Give(st.ctl, st.pane)`, `Ctl.Close`, drop from both tables, send `ended` unless the phone closed it.
- **Done when:** the four tests pass.
- **Commit:** `feat(service): a stream follows the phone's size and gives it back`

#### Task 12: a dropped link parks its streams, and the window is back within 30 s; resume within it

Surface: authentication
- **Files:** `internal/service/panes.go`, `internal/service/panes_test.go`.
- **Test first (hostile first):** `TestResumeOfAnotherDeviceIsRefused` — device `0123456789ab` opens A and drops; device `abcdef012345` sends `open{ID, Resume{A, seq}}` → a fresh stream with a snapshot (`Resumed: false`), and A stays parked for `0123456789ab`. `TestResumeReplaysWhatWasMissed` — `0123456789ab` drops at seq 5, the pane prints twice, it reconnects within `PaneGrace` with `Resume{A, 5}` → `opened{Stream: A, Resumed: true}` with no snapshot, then `output` 6 and 7. `TestResumeTooOldGetsASnapshot` — resume at a seq before the ring → `Resumed: false` with a snapshot. `TestASilentPhoneIsDropped` — with a fake clock, a phone connection with an open stream sends nothing for `PaneSilence` (15 s) → the service closes it. `TestTheWindowIsBackWithin30sOfADrop` — the phone's last ping at t; at t+15 s the link counts as dropped and A parks; at t+30 s the window is at its desk size and A is gone.
- **Run:** `go test -race ./internal/service -run 'Resume|Silent|Within30s'` — before: fails. After: passes.
- **Do:** a phone connection with any stream and no envelope for `proto.PaneSilence` is closed (the phone pings every 5 s, Task 23). On connection end, move its streams to parked with an `afterFunc(proto.PaneGrace)` that ends them as Task 11. `paneOpen` with `Resume`: the parked stream must have the same `h.Device` and the same phone id; then attach it to this connection, reply `Resumed: true`, send `Ring.Since(seq)` with the stream id filled in; else a fresh open. Answer `ping` with `pong`. Clock through `s.now` and an injectable `afterFunc`.
- **Done when:** the five tests pass.
- **Commit:** `feat(service): a stream resumes after a short drop and gives the window back within 30 s`

#### Task 13: flow control: a phone behind gets a fresh screen, not a backlog

Surface: personal data
- **Files:** `internal/service/panes.go`, `internal/service/panes_tmux_test.go`.
- **Test first (hostile first):** `TestAPausedPaneSendsAReset` — a phone connection that reads nothing for 3 s while `api` runs `yes | head -c 20000000`; then it reads: within 2 s it gets an `output` with `Reset` set (a snapshot whose history is at most `proto.SnapshotLines` lines), and the service's buffered bytes for the stream stayed under 2 MiB (expose `stream.pending()` to the test). `TestRunDoesNotWaitBehindAStalledPhone` (eng 4) — while the phone reads nothing, an `input` still lands in the pane within 1 s and a reset snapshot still comes when it reads again.
- **Run:** `go test -race ./internal/service -run Paused` — before: fails or runs out of memory. After: passes.
- **Do:** on `Ctl.Paused()`: `refresh-client -A '<pane>:continue'`, `Snapshot`, `Ring.Reset`, send `output{Reset}`. The reader's bounded buffer is Task 5's; past 1 MiB, or on a `%pause`, drop the queued output and do the same reset. The reset snapshot is cut at its capture's `%end` (Task 6).
- **Done when:** both tests pass.
- **Commit:** `feat(service): a slow phone gets the screen again, not every byte`

#### Task 14: the hello says pane streams

- **Files:** `internal/proto/proto.go`, `internal/service/service.go`, `internal/service/phone_test.go`.
- **Test first:** `TestServiceHelloSaysPanes` — the service's hello decodes with `Panes: true`.
- **Run:** `go test ./internal/service -run HelloSaysPanes` — before: fails. After: passes.
- **Do:** `Hello.Panes bool \`json:"panes,omitempty"\`` (a service that streams panes); set it beside `Phone: true`. `proto.Version` stays 1: an older phone ignores the field.
- **Done when:** the test passes.
- **Commit:** `feat(proto): the service says it streams panes`

#### Task 15: the gate hands the key line's id to the phone's stream

Surface: authentication
- **Files:** `cmd/matchblox/gate.go`, `cmd/matchblox/gate_test.go`, `cmd/matchblox/main.go`, `cmd/matchblox/serve_test.go`.
- **Test first (hostile first):** `TestPhoneRelaySetsTheDeviceOfTheKeyLine` — `phoneRelay` with device `0123456789ab` and a phone hello claiming `"device":"ffffffffffff"` → the service's hello has `Device: "0123456789ab"` (fails before: the relay keeps the phone's). Then `TestGatePhoneServeCarriesItsID` — `gateDecision("phone", "0123456789ab", ServeCommand)` → `serve --stdio --phone --device 0123456789ab`; without an id → no `--device` (fails before). Update `TestGatePhoneServeIsPhone` (`gate_test.go:128`) to expect `--device <id>`. Guard (passes before and after, keeps the rule): `TestGateRefusesADeviceInTheRequest` — a phone key sends `matchblox serve --stdio --device ffffffffffff` → exit 126.
- **Run:** `go test ./cmd/matchblox -run 'Relay|GatePhoneServe|GateRefusesADevice'` — before: the relay and gate-decision tests fail, the guard passes. After: all pass.
- **Do:** `gateDecision` appends `--device <id>` for a phone with a valid id (`setup.ValidPairID`); `main.go` adds `--device` beside `--phone`; `serveStdio(path, in, out, phone, device)`; `phoneRelay` sets `h.Device = device`, never the phone's. A stream from a line with no id gets `refused` on open (Task 9's `phoneOf`).
- **Done when:** the four tests pass.
- **Commit:** `fix(gate): a phone's stream names the device of its key line`

#### Task 16: a phone key opens a pane the way sshd runs the gate

Surface: authentication
- **Files:** `cmd/matchblox/sshd_test.go`, `internal/service/service.go`.
- **Test first (hostile first):** `TestALaptopKeyCannotOpenAPane` — the same sshd, a laptop key line (`gate`, no phone): its `open` gets `opened{Code: "refused"}` and no control client starts. Then `TestAPhoneKeyOpensAPaneOnARealSSHD` — `startSSHD`; the far home holds a phone key line `command="<bin> gate phone 0123456789ab"`; the test reads, sends and waits as below; the reply to `open` (envelope id `o1`) is `opened` with `Snapshot.Text` holding the pane's marker; then `input "echo hi\r"` shows `hi` in the pane. The test logs the snapshot's bytes and the ms from `open` to `opened` (eng 8).
- **Run:** `go test -race ./cmd/matchblox -run 'KeyOpensAPane|KeyCannotOpenAPane'` — before: build fails (`SampleWith` undefined). After: passes (skips without sshd or tmux).
- **Do:** the harness: `startSSHD` (its `SetEnv` gives the far side `XDG_RUNTIME_DIR=<dir>/run`); `server := tmuxtest.Server(t)` with one pane printing a marker, in this test process; `s := service.New(config.Default(), nil, nil)`, `s.SampleWith(func() sample.Snapshot { … one claude session at mux.OnServer(<bare pane>, server), pid of the pane … })`, `l := transport.Listen(filepath.Join(h.dir, "run", "matchblox", "matchblox.sock"))`, `go s.Serve(ctx, l)` (as `TestTheCLIsPaneComesFromItsProcess` does in `hook_process_test.go`), so the far `serve --stdio` finds this service and its tmux calls reach the test's server. Dial `ssh -T` with the phone key and `matchblox serve --stdio`, `TMUX` and `TMUX_PANE` unset; read envelopes in a loop and keep the service hello (`panes: true`), send the phone hello and `open{id}` with envelope id `o1`, then skip every envelope until the one of kind `opened` with id `o1` (5 s bound): never by position. The only product code: `func (s *Service) SampleWith(f func() sample.Snapshot)`, documented as a test seam (nil sampler only).
- **Done when:** both tests pass on the Linux CI job.
- **Commit:** `test(gate): a phone key opens a pane through sshd`

#### Task 17: buzzes and the island carry the phone id

Surface: personal data
- **Files:** `internal/push/payload.go`, `internal/push/sender.go`, `internal/push/state.go`, `internal/push/numbers.go`, `internal/push/*_test.go`, `testdata/push/buzz.json`, `testdata/push/content-state.json`.
- **Test first (hostile first):** `TestPayloadNamesSessionsOnlyByID` — a doc with session `api` in `/work/secret-client` at `%3`, pid 41: decode the buzz JSON and the content-state JSON into `map[string]any`; the buzz has exactly the keys `host`, `n`, `id`, `sealed`; each `needs` entry exactly `n`, `kind`, `id`; `top` exactly `n`, `state`, `pct`, `id` (and `out` when set); every `id` equals `sample.PhoneID(api)`; no value anywhere equals `api`, `%3`, `41` or a path. Then `TestBuzzAndIslandCarryTheID` — `Buzz.ID`, each `Need.ID`, `Top.ID` equal the phone id of their session, and the vectors match (`-update`).
- **Run:** `go test ./internal/push` — before: fails. After: passes.
- **Do:** add `ID string \`json:"id,omitempty"\`` to `Buzz`, `Need`, `Top`, from `sample.PhoneID`; the package comment says a payload names a session by its number (a label) and its phone id (a hash), never by name. The numbers stay the keys of the names in `RegisterReply`; `Numbers.SessionOf` goes with its only caller, the focus act, in Task 43. The existing payload size test stays under the APNs limit.
- **Done when:** both tests pass.
- **Commit:** `feat(push): a buzz and the island name the session by its phone id`

#### Task 18: the desk's way back goes to each client's own console

- **Files:** `internal/panes/home.go`, `internal/panes/flip.go`, `internal/panes/home_test.go`, `internal/panes/home_linux_test.go`.
- **Test first:** `TestTwoClientsGoBackAtOnceEachToItsOwn` (linux, tmuxtest) — consoles `matchblox` and `matchblox-2`; two clients in focus sessions whose `@matchblox_back` names each; both run the way back in one `tmux` command sequence: client 1 lands on `matchblox`, client 2 on `matchblox-2`; `show-options -gqv @matchblox_to` is empty. `TestTwoFlipsAtOnceEachJumpFromItsOwn` — the same with the flip key (`flip.go`): each jump reaches its own console; `@matchblox_jump` is not set server-wide.
- **Run:** `go test -race ./internal/panes -run 'WayBack|GoBack|FlipsAtOnce'` — before: fails (the second write wins). After: passes.
- **Do:** `goTo` and `flip.go` stop writing `@matchblox_to` and `@matchblox_jump` (`jumpOption`, also `set-option -g` in `flip.go:49`): one `run-shell -C` expands `consoleOf` (and the flip's pick) in the client's own context into the command it runs (inner formats written `##{…}`), so each client's target is a literal in its own command. Delete `goToOption` and `jumpOption`; update the argv string in `TestHomeKeyArgvBindsPrefixMAsTheKey`.
- **Done when:** the panes tests pass, the old way-back tests included.
- **Commit:** `fix(panes): two terminals going back at once each reach their own console`

#### Task 19: PR A's changelog, and its landing line

- **Files:** `CHANGELOG.md`.
- **Test first:** `sed -n '/^## \[Unreleased\]/,/^## \[0/p' CHANGELOG.md | rg -n 'Phones can stream an agent.s pane'` — before: fails. Guard: `.github/scripts/changelog-guard.sh` as CI runs it.
- **Run:** that command and the guard; then `.github/scripts/landing-guard.sh "feat(service): a phone can stream an agent's pane" <body-file> origin/main` with the PR body below. After: all pass.
- **Do:** under `## [Unreleased]`, `### Added` `Phones can stream an agent's pane` (6 words): `matchblox serve` streams a listed agent's pane to a paired phone, with `on Pocket` on the desk; tmux 3.2 or later. `### Changed` the way back per terminal (Task 18). `### Fixed` a control client no longer counts as a terminal. `docs/phone.md` waits for PR B (nothing a phone does changes yet). The PR body holds `Landing page: unchanged because no Pocket build opens a pane before PR B`.
- **Done when:** the check and both guards pass.
- **Commit:** `docs: the host streams panes to a phone`

#### Task 20: review PR A

- **Files:** none.
- **Do:** run `builder:review` on PR A (Tasks 1–19) against the spec, with the test command; an older Pocket still opens Needs you and, through `--open`, the console. Grep the diff against the deny-list before each push. Merge when green.
- **Done when:** no open blocker; PR A is merged.
- **Commit:** none.

### PR B: Pocket (Tasks 21–41)

Needs PR A on the host. The session screen, the router, raw console, the payload ids on Pocket, the TestFlight script.

#### Task 21: Pocket reads the pane wire

Surface: personal data
- **Files:** `ios/MatchbloxKit/Sources/MatchbloxKit/PaneWire.swift`, `ios/MatchbloxKit/Tests/MatchbloxKitTests/PaneWireTests.swift`.
- **Test first (hostile first):** `testPaneOpenSendsNoLines` — `PaneOpen(id:cols:rows:resume:)` encodes only `id`, `cols`, `rows`, `resume`. Then `testPaneWireMatchesTheGoVector` — for each `{kind, json}` entry of `testdata/phone/pane.json`, decode `json` into the type of `kind`, encode it, decode that again, and compare the two decoded values (`Equatable`), never bytes; and compare with the Swift value the test builds.
- **Run:** `cd ios && make test` — macOS CI only (workflow `ios`; no Swift on this host). Before: fails to compile, `PaneOpen` undefined. After: passes.
- **Do:** Codable, Equatable structs mirroring Task 3 (the mode fields included), with the same snake_case keys (`CodingKeys`), a nil `resume` left out (`encodeIfPresent`), as Go's `omitempty` does, `Data` for byte fields (base64, as Go encodes `[]byte`).
- **Done when:** both tests pass on `ios`.
- **Commit:** `feat(pocket): the pane stream's wire`

#### Task 22: the phone stream speaks panes and says what is too old

- **Files:** `.../PhoneStream.swift`, `.../Tests/MatchbloxKitTests/PhoneStreamTests.swift`, `ios/Matchblox/{NeedsYouModel,NeedsYouView,SidebarView,DemoPhoneStream,HostPhoneFeed}.swift`.
- **Test first:** `testAHostWithoutPanesSaysUpdateMatchblox` — a hello `{"phone":true,"version":1}` → `.live(host:"desk", panes: false)`. `testPaneKindsBecomeEvents` — `opened`, `output`, `ended`, `pong` lines → `.opened(requestID:, PaneOpened)`, `.output`, `.ended`, `.pong`. `testAnOldHostIsOutdatedNotFallback` — no `phone` → `.outdated(.host)`, and no `.fallback` case exists. `testOpenAndInputWriteLines` — `open(id:cols:rows:resume:)` returns a request id and writes one `open` line; `input(stream:data:)` writes one `input` line; neither writes before `.live`.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** read `panes` from the hello; `.live(host:)` becomes `.live(host:panes:)`; add the events and senders (`open`, `input`, `size`, `close`, `ping`); rename `.fallback(update:)` to `.outdated(Outdated)` and fix every caller: `NeedsYouModel` (its `Phase.fallback` becomes `.outdated`), `NeedsYouView.swift:392`, `:478`, `:487`, `SidebarView.swift:134`, `DemoPhoneStream` (`.live`), and `HostPhoneFeed` until Task 25 deletes it.
- **Done when:** the four tests pass.
- **Commit:** `feat(pocket): the phone stream opens panes`

#### Task 23: the link's clock

- **Files:** `.../LinkSchedule.swift`, `.../Tests/MatchbloxKitTests/LinkScheduleTests.swift`.
- **Test first:** `testForegroundConnects` — `.foreground` from idle → `.dial`. `testBackgroundKeepsTheLink30s` — `.background` at t, then `tick(t+29)` → nothing; `tick(t+30)` → `.hangUp`. `testForegroundProbesAndResetsTheBackoff` — after three failed dials, `.foreground` → `.ping`; no `.pong` by +2 s → `.dial` now with backoff at its first step. `testSilenceIsDeadAt12s` — live, last envelope at t; `tick(t+12)` → `.dead` (dimmed) then `.dial`. `testRetryIsCappedAt2sWhileASessionShows` — waits 1, 2, 2, 2 with `sessionShown`; 1, 2, 4, 8, 10 without. `testPathBackDialsAtOnce` — `.pathSatisfied` while waiting → `.dial`. `testPingEvery5s` — live from t: `tick(t+5)` → `.ping`, `tick(t+10)` → `.ping`, also during the background grace; while the link is down, no `.ping`.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** a pure value: `mutating func on(_ event: LinkEvent, at: ContinuousClock.Instant) -> [LinkAction]` and `mutating func tick(at:) -> [LinkAction]`. `LinkEvent`: `foreground`, `background`, `dialed`, `dialFailed(ConnectFailure)`, `heard` (any envelope), `pong`, `ended` (the transport closed), `pathSatisfied`, `sessionShown(Bool)`, `tryAgain`. `LinkAction`: `dial`, `ping`, `hangUp`, `dead` (dim what shows), `stop(ConnectFailure)`. On `background` the app's `HostLink` starts a background task whose expiration handler hangs up and ends the task (eng 9); the schedule's `hangUp` at 30 s does the same. Constants: ping 5 s (kept through the background grace, so the service, which drops a phone silent 15 s, sees the link live until the hang-up), dead 12 s (dim within 20 s of a drop), probe 2 s, grace 30 s, retry waits as tested. A refused key or a changed host key stops, as `QuietRetry` does.
- **Done when:** the seven tests pass.
- **Commit:** `feat(pocket): one clock for a computer's link`

#### Task 24: one open session, as a screen state

Surface: an agent's tools; secrets
- **Files:** `.../PaneScreen.swift`, `.../Opening.swift`, `.../Tests/MatchbloxKitTests/{PaneScreenTests,OpeningTests}.swift`.
- **Test first (hostile first):** `testInputCarriesOnlyThisScreensStream` — screen A live on stream `s-a`; `input([0x6c])` → `PaneInput(stream: "s-a")`; after `close()`, `input` → nil (no key is held for the next screen). `testOutputOfAnotherStreamIsIgnored` — an `output` for `s-b` changes nothing and returns no bytes. Then `testSnapshotFeedsOneResetFrame` — `apply(.opened(snapshot))` returns one byte array: `ESC c`, the text with `\r\n`, then `ESC [ y+1 ; x+1 H`. `testResumeContinuesInOrder` — outputs 6, 7 after resume at 5 feed in order; a duplicate 6 is dropped; a gap (9 after 7) asks for a reset (`.needsSnapshot`, acted on by `HostLinkCore`, Task 25). `testDropDimsAndKeepsTheFrame` — `.dimmed` keeps `lastFeed` and sets `reach = "Can't reach desk · trying again"`. `testSnapshotSetsTheModes` — one test per mode: cursor off → `ESC[?25l`; keypad cursor → `ESC[?1h`; keypad → `ESC=`; scroll region 2..9 → `ESC[3;10r`; alternate → `ESC[?1049h` before the screen lines. `testGoneEndsAndRefusedSaysPair` — `opened{code: "gone"}` → `.ended("api ended on desk")`; `refused` → the pair line. `testUpdateLines` — `Opening.updateLine(host: "desk", need: .matchblox)` = `Update matchblox on desk to open sessions in Pocket`; `.tmux` = `Update tmux on desk to 3.2 or later to open sessions in Pocket`; `.pocket` = `Update Pocket to open sessions on desk`.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** `enum PaneEvent` (here, so Task 25 can use it): `opened(PaneOpened)`, `output(PaneOutput)`, `ended(why: String)`, `dimmed`, `live`, `refused(code: String)`. `struct PaneScreen { var phase: Phase (opening|live|dimmed|ended(String)|refused(String)); var stream: String?; var seq: UInt64; var lastFeed: [UInt8] (the frame on screen, kept while dimmed); var reach: String? (the dim line); var needsSnapshot: Bool; mutating func apply(_ e: PaneEvent) -> [UInt8]?; func input(_ bytes: [UInt8]) -> PaneInput? }`. A snapshot frame is `ESC c`, the text, the cursor, then the modes: `ESC [ ? 25 l` when the cursor is off (DECTCEM), `ESC [ ? 1 h` (DECCKM), `ESC =` (DECKPAM), `ESC [ u ; l r` (DECSTBM, then the cursor again), `ESC [ ? 1049 h` before the screen part when alternate (the owner, D3). `opened{code: "gone"}` is `.ended("<name> ended on <computer>")`, routed as an ended session (eng 6); `refused` is `.refused("Can't open <name> on <computer>. Run matchblox pair on <computer> again.")`. Lines: `<name> ended on <computer>`, `Can't reach <computer> · trying again`, `Opening.updateLine(host:need:)` (new here, in `Opening.swift`) for the codes `tmux` and `matchblox` and outdated hosts; `Opening.fallbackLine` stays until Task 44; `<name> runs outside tmux on <computer>` for `notmux`. Nothing here writes to disk.
- **Done when:** the tests pass.
- **Commit:** `feat(pocket): an open session's screen state`

#### Task 25: one connection per computer, shared by Needs you and every session

Surface: authentication
- **Files:** `.../HostLinkCore.swift`, `.../Tests/MatchbloxKitTests/HostLinkCoreTests.swift`, `ios/Matchblox/HostLink.swift`, `ios/Matchblox/HostPhoneFeed.swift` (delete), `ios/Matchblox/NeedsYouModel.swift`.
- **Test first (hostile first):** `testAChangedHostKeyNeverRedials` — the fake transport fails with `.hostKeyChanged`: no second dial, the feed gets the fix line, and no `open` or `input` is written. Then `testOpenBeforeLiveWaitsForTheHello` (eng 5) — `openPane` before the hello: nothing is written; a hello with `panes` → one `open` line; a hello without → `refused(code: "matchblox")` and no line. `testDecodeIsOffTheMainThread` (eng 8) — the snapshot decode hook runs with `Thread.isMainThread == false`. `testFeedAndPaneShareOneDial` — a fake `LinkTransport`; subscribe the feed, then open a pane → `dials == 1`. `testADropReachesBothAndResumes` — the transport ends: the feed gets `.reaching`, the pane gets `.dimmed`; on the next dial the pane's `open` carries `Resume{stream, lastSeq}`. `testOutputGoesToItsStreamOnly` — two screens; an `output` for stream A reaches only A's subscriber. `testOpenLogsTheTime` — the log sink gets `pane open <id> first frame <ms> ms` with no pane text.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes; the app builds in `ios`.
- **Do:** `protocol LinkTransport { func open() async throws(ConnectFailure) -> AsyncStream<Data>; func write(_: Data) async; func close() async }`. `actor HostLinkCore` owns one `PhoneStream` over it, runs `LinkSchedule`, fans events out: `feed() -> AsyncStream<PhoneStream.Event>` (a `PhoneFeed`), `openPane(id:cols:rows:) -> AsyncStream<PaneEvent>`, `input`, `size`, `close`. `PaneEvent` is `PaneScreen.swift`'s (Task 24). An open asked before the link is live is held until `.live(host:panes:)` and decided from that hello: with `panes`, it is sent; without, `refused(code: "matchblox")`. Snapshots decode in this actor, off the main thread. On `PaneScreen`'s `.needsSnapshot`, `HostLinkCore` sends `close{stream}` and a fresh `open{id}`. `HostLink` logs `pane open <id> first frame <ms> ms, <bytes> bytes`. `ios/Matchblox/HostLink.swift`: an `SSHSession`-backed transport opening `matchblox serve --stdio` with the shared unlock (as `HostPhoneFeed.run` does), `NWPathMonitor` into the schedule, `beginBackgroundTask` for the grace, a `Logger(category: "link")`; `@MainActor final class Links` keeps one `HostLink` per host; `NeedsYouModel.connect` takes its feeds from `Links`. Replacement of `HostPhoneFeed`: this.
- **Done when:** the seven tests pass and the app builds.
- **Commit:** `feat(pocket): one connection per computer`

#### Task 26: links and places name a session by its phone id

Surface: authentication
- **Files:** `.../OpenLink.swift`, `.../IslandPrefs.swift`, `.../LastPlace.swift`, `.../Tests/MatchbloxKitTests/{OpenLinkTests,OpeningTests}.swift` (`LastPlace` is tested in `OpeningTests.swift`).
- **Test first (hostile first):** `testOpenLinkReadsOnlyAPhoneID` — `matchblox://open?host=f10f7812&id=a1b2c3d4e5f6` reads; `id=A1B2…`, `id=%3`, two `id`s, `id` with `session`, an unknown item → nil. `testANumberOnlyLinkOpensNeedsYou` — `?host=f10f7812&session=3` reads with `id == nil`, and `Opening.route(for:)` gives `.needsYou`. `testLastPlaceKeepsOnlyHostAndID` — `remember(.session(desk, id: "a1b2c3d4e5f6", name: "api"))` writes only the fingerprint and the id to the defaults suite.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** `OpenLink(host:id:)`, `url` with `id=` (a `session=` item still reads, for the console until Task 36); `Opening.route(for:)` gives `.session` for an id and `.needsYou` for a number alone; add `Route.session(Host, id: String, name: String)`; `LastPlace` remembers it.
- **Done when:** the tests pass.
- **Commit:** `feat(pocket): a tap names its session by phone id`

#### Task 27: one router owns the route and what lies over it

Surface: an agent's tools
- **Files:** `.../Router.swift`, `.../Tests/MatchbloxKitTests/RouterTests.swift`, `.../RawConsole.swift`.
- **Test first (hostile first):** `testOpeningAnotherSessionClosesTheFirst` — open api, then web: `router.closing == [api]` before `web` opens (a key typed in between has no stream). Then `testCardOpensFromNeedsYou` — base `.needsYou`, `open(card)` → `session(api, from: .needsYou)`; `back()` → `.needsYou`. `testBoxOpensHome` — from a session, `box()` → base `.hosts`, no session. `testASecondTapOnTheSameBuzzOpensAgain` — `open(link)` twice → same session, `opens` 1 then 2. `testRawConsoleOpensTheConsoleOnItsList` — `RawConsole` on: every `open` → `.console(host)` (no id); off: no input reaches `.console`. `testAFirstRouteThatIsASessionOpensOverNeedsYou` — `Router(first: .session(desk, id:, name:))` → base `.needsYou`, that session; `back()` → Needs you. `testBuzzWhileHomeIsOverTheRawConsole` — raw on, home over console, a link for that host → the console, home gone.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** the one model of an open session (second read 14): `SessionTarget{host: Host, id: String, name: String}` is what a tap names (a card, a link, a buzz, `LastPlace`); `SessionPlace{target: SessionTarget, from: Route}` is an open session and where `‹` returns; `enum Layer { case home, island }` is drawn over the raw console only. `Route.session` (Task 26) appears only in `LastPlace` and links; the router turns it into a `SessionPlace`: when `Opening.first` returns `.session(…)`, the router starts with base `.needsYou` and `session = SessionPlace(target, from: .needsYou)`. `struct Router { base: Route; session: SessionPlace?; layer: Layer? (home or island over the raw console only); opens: Int; closing: [SessionPlace] }` with `open(_ target: SessionTarget, from: Route, raw: Bool)`, `open(_ link: OpenLink, hosts:raw:)`, `back()`, `box()`, `go(_:)`. `RawConsole` reads and writes one `UserDefaults` bool (`pocket.rawConsole`), default off. Until Task 36 drops the argument, the raw route is `.console(host, open: nil)`. A computer row on home opens Needs you in native mode, its console in raw mode.
- **Done when:** the seven tests pass.
- **Commit:** `feat(pocket): one router for every route`

#### Task 28: the demo streams panes in process

- **Files:** `ios/MatchbloxKit/Sources/MatchbloxKit/DemoPanes.swift`, `.../Tests/MatchbloxKitTests/DemoPanesTests.swift`, `ios/Matchblox/DemoPaneStream.swift`, `ios/Matchblox/HostLink.swift`, `testdata/phone/demo-panes.json`, `ios/project.yml`.
- **Test first:** `testDemoPanesAnswersTheWire` — load `testdata/phone/demo-panes.json` and `demo.json`; every session of `demo.json` has a pane in `demo-panes.json` by its id; an `open` line for `ios-native-list` (`0826bd707857`) gets one `opened` line with a snapshot of at least 1500 history lines; `rate-limits` (`7f8905ec3101`) has 2600; an `input` line `hi` gets an `output` line holding `hi`; a `ping` gets a `pong`; an `open` for an id not in the file gets `Code: "gone"`.
- **Run:** `cd ios && make test` — macOS CI only (workflow `ios`). Before: fails, `DemoPanes` undefined. After: passes.
- **Do:** `struct DemoPanes` (Kit, pure): `answer(_ line: Data) -> [Data]` over the fixture (phone id → `{text, cols, rows, cursor}`), echoing input as output; its hello says `phone`, `panes`. `actor DemoPaneStream` (app) wraps it as a `LinkTransport`. How the two demo feeds fit: Needs you keeps `DemoPhoneStream`, one per demo computer (`NeedsYouModel.connect`, `NeedsYouModel.swift:150`), unchanged; `Links` gives the session screen, for a demo host, one `HostLinkCore` per demo computer label (`desk`, `build-box`) over a `DemoPaneStream`. Launch arguments (DEBUG): `-demoLinkDrop` ends the transport 3 s after an open and comes back 2 s later; `-demoNoPanes` drops `panes` from `DemoPaneStream`'s hello only, so it reaches the session screen (Needs you reads no `panes`); `-demoEnd` sends `ended` 3 s after an open; `-demoOldHost` makes desk's `DemoPhoneStream` yield `.outdated(.host)` (Task 30); `-demoSlowOpen` holds the snapshot 1 s; `-demoGone` answers `gone` for `rate-limits`. The fixtures: `ios-native-list` has 1500 history lines `line 1` … `line 1500`, then a screen of the agent's prompt; `rate-limits` has 2600 history lines `line 1` … `line 2600` (past the cap); each other session has one screen; one screen line holds `PANE-MARKER-7f3a` for the disk test (Task 30). The `ios-native-list` pane prints `tick <n>` every 10 s while open. `rate-limits` carries 2600 history lines, past the cap, for Task 31. Bundle `demo-panes.json` in `project.yml`.
- **Done when:** the test passes.
- **Commit:** `feat(pocket): the demo streams its panes in process`

#### Task 29: one tuned terminal view for the console and the session screen

Surface: an agent's tools
- **Files:** `ios/Matchblox/AgentTerminalView.swift`, `ios/Matchblox/ConsoleTerminalView.swift`, `ios/Matchblox/ConsoleView.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `testTheConsoleTerminalShowsItsLines` — raw console (`-rawConsole`) with `-uiTestTerminalText`: `demo-terminal`'s value holds the console's first row text (before: only the click note). Regression guard, passing before and after: `DemoConsoleTests` unchanged. The left-edge rule is tested on the session screen (Task 30, `testSwipeBackFromTheLeftEdgeIsNotASelection`).
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails (no `AgentTerminalView`, no text hook). After: passes.
- **Do:** extract from `ConsoleTerminalView` into `class AgentTerminalView: TerminalView` what both screens need (the owner, D5): hardware keys, the edit menu and selection, IME and marked text, the belt wiring (`Belts`), the match head's `scrollback` route, text size. `ConsoleTerminalView: AgentTerminalView` keeps only the tmux-only parts: wheel steps and `scrollBack.steps`, `readsMouse`/`inTmuxPane` routes, the click note, the board signals. `SessionView` uses `AgentTerminalView`. The left edge: `AgentTerminalView`'s pan, long-press and selection recognizers are told, through `gestureRecognizer(_:shouldRequireFailureOf:)`, to wait for the navigation controller's `interactivePopGestureRecognizer` (found from the hosting controller's `navigationController`) when the touch begins within 20 pt of the left edge, so the stack's pop wins there. DEBUG test hook (second read 16): with `-uiTestTerminalText`, the view's `accessibilityValue` is the visible lines joined by newlines, and a hidden `ui-test-rows` element lists each visible line with its row frame; today's value is only the click note (`ConsoleTerminalView.swift:199`), kept for the console's tests.
- **Done when:** the test and `DemoConsoleTests` pass, and the app builds.
- **Commit:** `refactor(pocket): one tuned terminal view for console and session`

#### Task 30: the native session screen

Surface: secrets; an agent's tools
- **Files:** `ios/Matchblox/SessionView.swift`, `ios/Matchblox/AnswerSheet.swift` (no change; the `Open session` button is there), `ios/Matchblox/MatchbloxApp.swift`, `ios/Matchblox/NeedsYouView.swift`, `ios/Matchblox/ConsoleView.swift`, `ios/Matchblox/DemoPhoneStream.swift`, `.../Return.swift`, `.../Tests/MatchbloxKitTests/ReturnTests.swift`, `ios/MatchbloxUITests/{SessionTests,NeedsYouTests,DemoConsoleTests}.swift`.
- **Test first (hostile first):** `testTheAppSwitcherSeesNoPane` (the spec's Secrets surface: no pane in the app switcher's snapshot) — launch with `-uiTestCoverLog`; open a session, `XCUIDevice.shared.press(.home)`, `app.activate()`: the `ui-test-log` element's value holds `cover` (recorded while inactive) and the pane shows again after. Then `testATapOpensTheSessionScreen` — launch with `-openDemoHost`; tap the `ios-native-list` card to open its sheet (`AnswerSheet`), then its `Open session`; `session-terminal` exists within 3 s and its value holds the demo pane's first screen line; no `demo-terminal` (the console) exists. `testBackReturnsToNeedsYou`, `testSwipeBackReturnsToNeedsYou` (edge swipe from x=0), `testBoxOpensHome` (home's title shows; no session). `testAnOutdatedHostStaysOnNeedsYou` — launch with `-demoOldHost`: Needs you stays, desk's row says `needs an update`, no `demo-terminal`. `testAGoneSessionGoesBackWithItsLine` (eng 6) — `-demoGone`, open `rate-limits` → Needs you with `rate-limits ended on desk`. `testNoPaneTextOnDisk` (Secrets: the phone keeps no pane text on disk) — open `ios-native-list`, close it, background the app; with `-uiTestScanContainer` the `ui-test-log` value says `clean`: no file under the app's data container (Documents, Library, tmp; not the bundle) holds `PANE-MARKER-7f3a`. `testSwipeBackFromTheLeftEdgeIsNotASelection` (the owner, D5) — edge-swipe from x=0 on an open session: Needs you shows, no text is selected, nothing is sent. `testOpeningSaysItsNameAfterAMoment` — `-demoSlowOpen`: `Opening ios-native-list on desk…` exists at 0.6 s and is gone once the pane draws.
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails. After: passes.
- **Do:** `MatchbloxApp` keeps one `@State var router = Router()` and drops `linkOpens`, `route`, `jump`, `over`, `fromNeedsYou`, `SessionJump`, and the `needsYou.onFallback` closure that routed to the console (the property itself goes in Task 44). The base route draws as today; a `NavigationStack` whose path is a `Binding<[SessionPlace]>` built from `router.session` (zero or one element; a pop calls `router.back()`) draws `SessionView` (native swipe-back for free). `SessionView`: a top bar with `‹` (`back-needs-you`, 44 pt) and the session's name and computer; an `AgentTerminalView` (Task 29) fed from `PaneScreen.apply`, `allowMouseReporting = false`, scrollback (lines above the screen) set to `SnapshotLines`, so it holds at most `SnapshotLines + rows` lines in all; the belt (`BeltView` through the shared belt wiring of Task 29) with `onBox` → `router.box()`, `onSend` → `PaneScreen.input`; the match head → `HeadRoute` `scrollback`. A `privacy-cover` view shows whenever `scenePhase != .active`. Before the snapshot: the top bar and an empty dark pane with no spinner for 400 ms, then the line `Opening <name> on <computer>…` under the bar until the pane draws (lens D1). `NeedsYouView.onSession` passes the `PhoneSession` (`id`, `name`). Opening a session sends `close` for the one before it. `open(_ url:)` calls `router.open(link, hosts:raw:)`; delete `SessionJump`, `ConsoleView`'s `jump:` and `jump(to:)`, and `Return.swift`'s `keepsConsole` and `jump` with their `ReturnTests` (`coverShows` and its tests stay). DEBUG launch arguments: `-rawConsole` sets `RawConsole` on (`DemoConsoleTests` launch with it; `NeedsYouTests.testHeadHoldOpensTheSession` and `testBackFromASessionReturnsToNeedsYou` wait for `session-terminal` in place of `demo-terminal`); `-uiTestScanContainer` walks the data container on each background and appends `clean` or `found` to `ui-test-log`; `-uiTestCoverLog` adds a hidden `ui-test-log` element whose value the session screen appends `cover` to each time the privacy cover shows.
- **Done when:** the ten UI tests pass.
- **Commit:** `feat(pocket): a tapped session opens on its pane`

#### Task 31: native scrolling and selection through 2000 lines

Surface: personal data
- **Files:** `ios/Matchblox/SessionView.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first (hostile first):** `testScrollbackStopsAtTheCap` — open `rate-limits`, whose snapshot carries 2600 history lines (past the cap, as a broken host might send) and a screen of `rows` lines: the terminal holds `SnapshotLines + rows` lines, so the top line it can reach is history `line 601`. Then `testScrollBack500LinesAndCopy` — open `ios-native-list` (1500 lines); swipe down on `session-terminal` (momentum on) until its value (the visible lines, Task 29's hook) holds `line 1000`, at most 40 swipes; long-press the row that holds it (its row from the hook's line list); `Copy` shows; tap it; `UIPasteboard.general.string` (read through the `ui-test-pasteboard` label that `-uiTestPasteboard` adds) contains `line 1000`.
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails (SwiftTerm keeps 500 lines by default, mouse reporting eats the drag). After: passes.
- **Do:** SwiftTerm's `TerminalOptions.scrollback` is `SnapshotLines` (Task 30's rule: `SnapshotLines + rows` lines in all), whatever the snapshot carries; keep the scroll view's deceleration; long-press selection and its edit menu stay SwiftTerm's; no wheel or mouse bytes go to the host in this screen. DEBUG `-uiTestPasteboard` adds a hidden `ui-test-pasteboard` label whose value follows `UIPasteboard.general.string` (`UIPasteboard.changedNotification`).
- **Done when:** both tests pass.
- **Commit:** `feat(pocket): scroll and copy a session with native gestures`

#### Task 32: the keyboard keeps the input line in view

- **Files:** `ios/Matchblox/SessionView.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `testTypedTextShowsAboveTheKeyboard` — open a session, tap the keyboard key on the belt, type `hello`; the terminal's row that holds `hello` (Task 29's hook gives each visible line and its frame) has `frame.maxY` below the top bar and above `app.keyboards.firstMatch.frame.minY`.
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails (the pane runs under the keyboard). After: passes.
- **Do:** the terminal view's bottom pins to `view.keyboardLayoutGuide.topAnchor` minus the belt; on each size change SwiftTerm reports, send `size(stream, cols, rows)` (debounced 150 ms), so the agent draws its input line in the rows left; scroll to the bottom on a typed key.
- **Done when:** the test passes.
- **Commit:** `fix(pocket): the keyboard leaves the agent's input line in view`

#### Task 33: a dropped link dims the screen and comes back by itself

- **Files:** `ios/Matchblox/SessionView.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `testADropDimsAndComesBack` — launch with `-demoLinkDrop`; open a session; within 20 s `Can't reach desk · trying again` and a `Try again` button show over the dimmed last screen (the terminal's value, Task 29's hook, still holds the old lines); within 5 s of the demo's link coming back (2 s after the drop) the line is gone and the screen is live, with no tap. `testAnEndedSessionGoesBackWithItsLine` — launch with `-demoEnd`, open `pocket-belt` → within 5 s, Needs you with `pocket-belt ended on desk`. `testAnOldComputerSaysUpdate` — launch with `-demoNoPanes`, tap a card → the session screen says `Update matchblox on desk to open sessions in Pocket`, and no `demo-terminal`.
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails. After: passes.
- **Do:** draw `PaneScreen.phase`: `.dimmed` → 50 % opacity over the kept frame, the line, `Try again` (asks `HostLink` to dial now); `.ended(line)` → `router.back()` and Needs you shows the line for 8 s; `.refused(line)` → the line in place of the pane, `‹` still works. The update line comes from `HostLinkCore.openPane` (`refused(code: "matchblox")` on a hello without `panes`, Task 25), which `PaneScreen` turns into `.refused(Opening.updateLine(host:need: .matchblox))` (Task 24) and `SessionView` draws. The demo flags are Task 28's.
- **Done when:** the three tests pass.
- **Commit:** `feat(pocket): a session out of reach says so and comes back`

#### Task 34: lock and return: the same session, current, with no blank frame

- **Files:** `ios/Matchblox/SessionView.swift`, `ios/Matchblox/HostLink.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `testReturnShowsTheSameSessionCurrent` (UI) — open a session; background 40 s (past the grace); activate: the same session shows and its value (Task 29's hook) holds a `tick` newer than the last one seen before; launched with `-uiTestFrameLog`, the `ui-test-log` value lists no `empty` frame between the two.
- **Run:** `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` — macOS only (`ios-demo`). Before: fails. After: passes.
- **Do:** on `.active`, `HostLink` gets `.foreground` (probe, Task 23); a resume or a fresh snapshot replaces the kept frame in one `feed` call (`PaneScreen` returns one reset frame), so the old frame stays until the new one is whole. Face ID asks as `UnlockGrace` does today. DEBUG `-uiTestFrameLog` makes `SessionView` append `frame` or `empty` (the terminal's text is blank) to the `ui-test-log` value after each feed.
- **Done when:** the test passes.
- **Commit:** `feat(pocket): back from the lock screen on the same session, caught up`

#### Task 35: a tap on a buzz or the island opens that session

- **Files:** `.../IslandState.swift`, `.../IslandLook.swift`, `.../Tests/MatchbloxKitTests/{IslandStateTests,BuzzTests}.swift`, `ios/MatchbloxBuzz/NotificationService.swift`, `ios/Matchblox/MatchbloxApp.swift`, `ios/MatchbloxUITests/SessionTests.swift`.
- **Test first:** `testIslandAndBuzzVectorsCarryTheID` — decode `testdata/push/content-state.json` and `buzz.json`: `top.id`, `needs[0].id`, `BuzzEvent.id` read. `testLinksOpenByID` — `IslandLook.link(state)` and `BuzzPayload.open(_:open:)` give `matchblox://open?host=…&id=…`; a state with no id gives the host-only link. `testAFailedSealStillOpensByID` — `BuzzPayload.open` with an `open` that throws returns nil (the placeholder alert stays), and `BuzzPayload.link(userInfo)` (new, used by the app's notification tap) still gives the `id=` link from the plain `BuzzEvent.id`.
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes; plus `SessionTests.testABuzzLinkOpensTheSessionTwice` (UI: open the demo's link URL twice; the same session opens both times) on `ios-demo`.
- **Do:** `id` on `Need`, `Top`, `BuzzEvent`; links by id; the notification tap in `AppDelegate` uses `BuzzPayload.link(userInfo)` when `userInfo["open"]` is absent. The router already opens a link (Task 30).
- **Done when:** the tests pass.
- **Commit:** `feat(pocket): a buzz and the island open the session they name`

#### Task 36: Raw console, a home setting, the old way and nothing more

- **Files:** `ios/Matchblox/HostsView.swift`, `ios/Matchblox/ConsoleView.swift`, `ios/Matchblox/MatchbloxApp.swift`, `.../Opening.swift`, `.../IslandPrefs.swift`, `.../Tests/MatchbloxKitTests/{OpeningTests,IslandPrefsTests}.swift`, `ios/MatchbloxUITests/DemoConsoleTests.swift`.
- **Test first:** `testRawConsoleOnOpensTheConsoleOnItsList` (UI) — turn `Raw console` on at home; tap a Needs you card: `demo-terminal` shows the console's list (its first row's text), no `session-terminal`. `testRawConsoleOffShowsNoConsole` — off: every path (card, head hold, home computer row) ends in `session-terminal` or Needs you, never `demo-terminal`. Carried from `87a17a87`: `testSilentMessageNamesTheFix` (Kit, `OpeningTests`) — `Opening.firstDrawWait == .seconds(15)` and `Opening.silentMessage(host:)` names Try again; a console with no output by then closes and its cover shows that line with `Try again`.
- **Run:** `cd ios && make test` (`ios`) and `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` (`ios-demo`) — macOS only. Before: fail. After: pass.
- **Do:** a `Raw console` toggle on home (`RawConsole`); `ConsoleView` loses `open:` and always runs `matchblox console` (the host's `--open` stays until PR C, for older Pocket builds — the owner, D6): delete `OpenLink.command`, `Opening.consoleCommand(host:open:)` (`IslandPrefs.swift`) and its tests, and `Route.console`'s `open:`. `OpenLink` keeps reading an old `session=` number, so an old link still parses; a number-only link opens Needs you (Task 26). `ConsoleView` keeps `AgentSignalFilter` (raw mode only) and its own `SSHSession` per console, as today. Re-apply `87a17a87` (`firstDrawWait`, `silentMessage`, the 15 s close) to the console without the number.
- **Done when:** the three tests pass.
- **Commit:** `feat(pocket): Raw console opens the console on its list`

#### Task 37: the demo leaves once a computer is paired (carried)

- **Files:** `.../HostStore.swift`, `.../HomeCopy.swift`, `ios/Matchblox/HostsView.swift`, `ios/Matchblox/MatchbloxApp.swift`, `.../Tests/MatchbloxKitTests/{DemoHostTests,HomeCopyTests}.swift`, `CHANGELOG.md`, `docs/phone.md`.
- **Test first:** the tests of commit `ad6c1fd9`, written again first: `DemoHostTests` — a demo saved beside a real host is not listed by `all()`; `upsert(.demo)` with a real host adds nothing; `offersDemo` is true only on an empty store; `HomeCopyTests` — the footer offers no demo. Before: they fail (`offersDemo` undefined, the demo listed).
- **Run:** `cd ios && make test` — macOS CI only (`ios`). Before: fails. After: passes.
- **Do:** re-apply the change by hand on the new router, not a cherry-pick (`MatchbloxApp` changed under it): `HostStore.all()` hides the demo beside a real host, `offersDemo`, `upsert` refuses the demo beside one; the scan route's `onDemo:` is `store.offersDemo ? { router.go(.demoScan) } : nil`; the home footer loses `demo`; `HomeCopy.showDemoInFooter` goes. Its `CHANGELOG.md` line under Unreleased `### Fixed` and its `docs/phone.md` lines as on that commit.
- **Done when:** the tests pass.
- **Commit:** `fix(pocket): the demo leaves once you pair a computer`

#### Task 38: PR B's docs and changelog

- **Files:** `docs/phone.md`, `CHANGELOG.md`.
- **Test first:** `rg -n '^## Open a session' docs/phone.md && sed -n '/^## \[Unreleased\]/,/^## \[0/p' CHANGELOG.md | rg -n 'Tap a session, land on its pane'` — before: fails. Guards that pass before and after: `go test ./cmd/matchblox -run Docs`, `.github/scripts/changelog-guard.sh`.
- **Run:** that command and both guards. After: all pass.
- **Do:** `docs/phone.md`: a section `## Open a session`: a tap opens the session's pane; `‹`, `BOX`, swipe-back; scroll, select, copy; the keyboard; lock and return; `Can't reach desk · trying again`; `on Pocket` on the desk, the zoom of a split window, and the size coming back; `Raw console`; the update lines; tmux 3.2 or later. `CHANGELOG.md` under `## [Unreleased]`: `### Added` with the headline `Tap a session, land on its pane` (7 words: Tap, a, session, land, on, its, pane), `### Fixed` the tap, the list, the keyboard, `BOX` (0.9.4), and the demo once paired.
- **Done when:** the check and both guards pass, and the docs name no machine, user or other product.
- **Commit:** `docs: Pocket opens a session on its pane`

#### Task 39: the landing says it

- **Files:** `www/index.html`.
- **Test first:** `.github/scripts/landing-guard.sh "feat(pocket): a tapped session opens on its pane" <body-file> origin/main` — before: fails (no `www/` change). After: passes.
- **Run:** that command, and `go test ./cmd/matchblox -run Landing`.
- **Do:** in the `#pocket` section, replace "puts the whole console on your iPhone" with the promise the owner gets now: get a buzz, tap it, and you are on that agent's screen, scroll it and type. Calm and user-first (`DESIGN.md`).
- **Done when:** the guard passes.
- **Commit:** `feat(www): a buzz opens the agent's screen`

#### Task 40: TestFlight build and the owner's manual script

- **Files:** none in the repo (the script lives in the PR body).
- **Test first:** none: the by-eye spec lines need a phone, a desk and the owner. The script below is the check.
- **Run:** a TestFlight build from this branch (`ios-release`, `.github/workflows/ios-release.yml`) — only after the owner's yes for this build; then the owner runs the script on a phone paired with desk and build-box.
- **Do:** put this script in the PR body, one checkbox per step: (1) Wi-Fi, ten taps in a row on ten Needs you cards on ten sessions, including sessions past 9 and with no number: each draws its pane within 1 s (by eye, or the `pane open … first frame <ms> ms` line of the `link` log). (2) A buzz, then the island: each opens the same session as its card; a second tap on the same buzz opens it again. (3) Airplane mode on with a session open: `Can't reach desk · trying again` over the dimmed screen within 20 s; off: live within 5 s with no tap. (4) Lock the phone 6 minutes (past the 300 s unlock grace; stricter than the spec's 5) while an agent writes; unlock and pass Face ID: the same session, with the new output, no blank frame. (5) On the desk, the session's window shows `on Pocket` while the phone shows it; after `‹`, and again 30 s after airplane mode on, the window is back at its desk size. (6) `Raw console` on: every tap opens the console on its list; off: no path shows the console. (7) build-box on matchblox v0.72.0: a tap says `Update matchblox on build-box to open sessions in Pocket`, and raw console works there. (8) A split window on desk zooms the agent's pane while on Pocket and unzooms after.
- **Done when:** the owner has checked every step.
- **Commit:** none.

#### Task 41: review PR B

- **Files:** none.
- **Do:** run `builder:review` on PR B (Tasks 21–40) against the spec, with the test command and the workflows `ios` and `ios-demo` green. Grep the diff against the deny-list before each push. Merge when green; PR C waits for the owner's approval of Task 40's TestFlight run.
- **Done when:** no open blocker; PR B is merged.
- **Commit:** none.

### PR C: removal (Tasks 42–46)

Lands only after the owner approves PR B's TestFlight build (Task 40).

#### Task 42: the gate opens no session by number any more

Surface: authentication
- **Files:** `cmd/matchblox/gate.go`, `cmd/matchblox/gate_test.go`.
- **Test first (hostile first):** `TestGateRefusesAnOpen` — a phone key with `matchblox console --open 3`, `matchblox console --open a1b2c3d4e5f6`, `tmux attach -t %3` → each exits 126 and no act reaches the service (the old `gateFocus` seam is gone; assert `gateRun` never called). `matchblox console` still runs the console.
- **Run:** `go test ./cmd/matchblox -run Gate` — before: `TestGateRefusesAnOpen` fails (the open runs). After: passes.
- **Do:** delete `openCommand`, `openTarget`, `isOpen`, `gateFocus`, `focusTimeout`, `sendFocus`, the `open` branch in `gateMain` and in `gateDecision`, and their tests (`TestOpenTarget*`, `TestGateOpenFocusesThenRunsTheConsole`, `TestGateFocusIsBounded`). The device mark stays for `matchblox console`. Replacement: Pocket opens a session with `open` on its service stream (Task 9).
- **Done when:** `go test ./cmd/matchblox` passes and `rg -n 'openTarget|gateFocus' cmd` is empty.
- **Commit:** `fix(gate): a phone opens a pane on its stream, never through the console`

#### Task 43: the old tap path leaves the host

Surface: authentication
- **Files:** `internal/service/focus.go`, `internal/service/focus_test.go` (delete), `internal/service/actions.go`, `internal/service/service.go`, `internal/state/state.go`, `internal/proto/proto.go`, `internal/push/numbers.go`, `internal/push/numbers_test.go`, `internal/app/model.go`, `internal/app/*_test.go`.
- **Test first (hostile first):** `TestAFocusActIsUnknown` (`internal/service/phone_test.go`) — a console sends `focus:3` with a tty → the result is an unknown-act error and the doc has no `focus` key. `TestAPhoneConsoleIsNeverMoved` (`internal/app`) — a snapshot JSON with `"focus":{…}` moves nothing (no `switch-client` run).
- **Run:** `go test -race ./internal/service ./internal/app ./internal/push` — before: fails (the focus runs). After: passes.
- **Do:** delete `focus.go`, `focusFor`, `FocusAct`, `expireFocus` and its call (`service.go:767`), the `focusPrefix` branch (`actions.go:157`), `state.Focus` and its field, `proto.Focus`, `push.Numbers.SessionOf` and its tests; in `model.go` delete `takeFocus`, `focusJump`, `focusWait`, `focusAt` and helpers only they use (`go vet` and the unused check find them). `focusGone` and the desk stand-in that says it (`internal/app/standin.go:241`, `boardport_test.go:244`) stay. `FocusArgv` and the desk's Enter (`internal/app/into.go`) stay. Replacement: the pane stream (Tasks 9–13).
- **Done when:** the tests pass, and `rg -n 'takeFocus|focusJump|focusWait|focusAt' internal/app`, `rg -n 'FocusAct|expireFocus|focusFor|focusPrefix' internal/service` and `rg -n 'SessionOf' internal/push` are empty.
- **Commit:** `refactor: the phone's focus act and the console's jump for it go`

#### Task 44: the old tap path leaves Pocket

- **Files:** `.../Opening.swift`, `ios/Matchblox/NeedsYouModel.swift`, `ios/Matchblox/NeedsYouView.swift`, `.../Tests/MatchbloxKitTests/OpeningTests.swift`.
- **Test first:** a removal, checked by search: `rg -n 'Opening\.fallback|fallbackLine|onFallback' ios/Matchblox ios/MatchbloxKit` — before: lists `Opening.fallback(host:)`, `Opening.fallbackLine`, `NeedsYouModel.onFallback` and their tests (Task 30 removed only the route that used them). After: empty. The behaviour (an outdated host stays on Needs you) is `testAnOutdatedHostStaysOnNeedsYou`, Task 30, and must still pass.
- **Run:** that `rg`, then `cd ios && make test` (`ios`) and `make -C ios uitest DESTINATION='platform=iOS Simulator,name=iPhone 16'` (`ios-demo`) — macOS only.
- **Do:** delete `Opening.fallback(host:)`, `Opening.fallbackLine` and its tests, `NeedsYouModel.onFallback`; `NeedsYouView` shows `Opening.updateLine` where it showed `fallbackLine`. Confirm `rg -n 'AgentSignalFilter' ios/Matchblox` lists only `ConsoleView.swift` (raw mode). Replacement: the outdated line in place, and `Raw console` by hand.
- **Done when:** the `rg` is empty and both iOS runs pass.
- **Commit:** `refactor(pocket): no automatic fallback to the console`

#### Task 45: PR C's changelog and docs

- **Files:** `CHANGELOG.md`, `docs/phone.md`.
- **Test first:** `sed -n '/^## \[Unreleased\]/,/^## \[0/p' CHANGELOG.md | rg -n 'console --open'` — before: fails. Guard: `.github/scripts/changelog-guard.sh`.
- **Run:** that command and the guard. After: both pass.
- **Do:** `### Removed` `matchblox console --open` (a tap opens the pane; update Pocket if an old build still opens the console). `docs/phone.md`: drop every line on `--open` and the automatic fallback. PR C's titles are `fix`/`refactor`, so the landing guard does not apply; if a `feat` title is used, the body says `Landing page: unchanged because PR C only removes the old tap path`.
- **Done when:** the check and the guard pass.
- **Commit:** `docs: the old tap path is gone`

#### Task 46: review PR C

- **Files:** none.
- **Do:** only after the owner approved Task 40's TestFlight build: run `builder:review` on PR C (Tasks 42–45) against the spec, with the test command and both iOS workflows. Grep the diff against the deny-list before each push.
- **Done when:** no open blocker; PR C is merged.
- **Commit:** none.

## Changes during build

- 2026-12-02, Task 5: `Ctl.Run` matches the closing `%end`/`%error` to its `%begin` by number, time and flags, with `TestCtlRunIgnoresAForgedEnd`. Reason: the checker of Task 4 showed on tmux 3.4 that a reply carries a pane's text unescaped, so an agent could end a snapshot early or forge output. Taken in an attended run without a separate yes because it hardens the spec's "a key reaches another session" and "stale screen" anti-goals and changes no scope; shown to the owner in the next report.

- 2026-12-02, Task 6: `Ctl.Run(ctx, args…)` honours its context; at the deadline it closes the control client and returns `ctx.Err()`, so a late reply can never be read as the next command's answer. `Snapshot(ctx, c, pane)` runs under one 2 s deadline; `Open` passes its ctx to `refresh-client`. Test: `TestCtlRunEndsAtItsDeadline` (on tmux 3.4 `run-shell 'sleep 5'` is answered at once and the next command waits, so the test sends `run-shell 'sleep 5'` first and puts a 200 ms deadline on a `display-message`: it returns an error within 1 s, and the next `Run` returns `errEnded`). Reason: the snapshot is on the open path, and a stalled tmux must not hang the phone's stream (found by the builder of Task 6).

- 2026-12-02, Task 7: `Snapshot` sends its `display-message` (modes, cursor) and its `capture-pane` as one control-mode line joined by a bare, unquoted `;` (on tmux 3.4 `\;` and quoted separators are literal arguments), so no pane output lands between them. `Ctl` sends several commands on one line through the unexported `runCut(ctx, cmds ...[]string) ([]string, error)`: each argument quoted as today, commands joined by ` ; `, one reply read per command, each block still matched to its own `%begin` (the forged-end guard), the cut at the last reply's `%end`; it stops at the first `%error`: on tmux 3.4 a failing command drops the rest of its line, which then sends no more replies, so none reaches the next `Run` (a parse error is one `%error` for the whole line). `Run` keeps one command. Tests: `TestSnapshotCursorMatchesItsText` (a pane writing nonstop; the cursor row holds the last line of `Text`, 20 runs), written first against the two-call `Snapshot`; `TestRunCutDrainsAfterAnError` (the first of two commands fails; the next `Run` gets its own reply). Nothing reads `Output()` while a snapshot runs. Reason: the checker of Task 6 saw two commands leave the cursor stale; the builder of Task 7 found by probe that only a bare `;` splits a line and that it yields one reply per command.
- 2026-12-02, Task 7: no separate sequence test after the snapshot: a ring numbers every later chunk higher by construction, so the test could not fail; TestSnapshotCutsAtTheCaptureEnd proves late output is neither doubled nor lost.

- 2026-12-02, Task 8: the mark also keeps `active`, the window's active pane at the take. `RestorePocket` runs, in order: put back or unset `window-size` (and `resize-window` for `manual`), `select-layout <layout>`, `select-pane -t <active>`, then `resize-pane -Z -t <active>` only if `zoomed` was true; the mark is dropped in a separate command, since tmux skips the rest of a line after a failing command. Added test: a window zoomed before the take comes back zoomed on the same active pane. Limit, not fixed: if the desk's size changes while the phone holds the window, `select-layout` with the old layout does nothing and the window keeps tmux's refit. Reason: the builder of Task 8 found by probe on tmux 3.4 that `select-layout` unzooms and that zooming makes the agent pane active on the desk.
- 2026-12-02, Task 8 (checker): (1) the newest take's pane is the one zoomed and active; when it is given back while an older take on another pane holds the window, the zoom moves back to that pane (`TestTheNewestTakeIsZoomed`); (2) a window the desk zoomed on another pane is unzoomed and the streamed pane zoomed, and Give brings the desk's zoom back on its pane (`TestTakeZoomsOverTheDesksZoom`); (3) the pocket restore runs right after the first sample, before any other step of the loop, and skips windows the service's Sizer holds (`Sizer.Holds`, `TestRestoreLeavesAHeldWindow`).

- 2026-12-02, Task 10 (checker): (1) an input goes as one `send-keys -H` of all its bytes, never 512-byte chunks (a 4096-byte input is a 20 KB control-mode line, probed on tmux 3.4), so an escape sequence or UTF-8 character stays whole and tmux takes each input between other clients'; `TestInputOfTheCapArrivesWhole` has two phones type 4096 bytes into one pane at once (one phone's bytes arrive in order even when chunked, so only the interleave can fail). (2) Keys never run tmux on the connection's read loop: each stream has a queue of `inputQueue` (16) inputs drained by its own goroutine; each send runs under 2 s from the connection's context; at the deadline the stream ends with `ended{Why: "stuck"}`; a full queue answers `input queue full`. `Ctl.Run` at its deadline now stops the client and returns at once, refusing every later `Run`, since on tmux 3.4 the server holds a control client's stdin and stdout and a stalled server kept `Close` waiting. `TestAStalledPaneDoesNotStallTheConnection` stops the pane's tmux server (stopping the client blocks nothing) and checks the connection answers within 500 ms with an error reply (`ping` gets its `pong` only in Task 12). Limit, not fixed: the window is given back on a stalled server only once it runs again.

- 2026-12-02, Task 11: (1) `paneSize` calls a new `Sizer.Resize(ctx, c, pane, cols, rows) error` (same clamp; only `resize-window` on the pane's window; nothing if the pane holds no take; takes untouched), debounced 100 ms, under the connection's context with a 2 s deadline; `internal/panestream/size.go` joins the task's files; test: a resize then one `Give` gives the window back. Reason: calling `Take` again appends a take per resize, so the last `Give` never came. (2) A pane has ended unless `display -p -t <pane> '#{pane_dead}'` answers exactly `0`: on tmux 3.4 a missing pane answers with an empty line, not an error; a pane kept by `remain-on-exit` sends no event and ends through the two-sample rule. (3) A sample that cannot read tmux does not count toward the two samples in a row (the same check as `sampleMissedLocked`); one line in `TestOneMissingSampleEndsNothing`. Reason: owner ruling D4, only tmux's word ends a stream. Found by the builder of Task 11 by probe. Then from the checker of Task 11: (4) the sample loop only decides that a stream ends; the end (`Give`, `Ctl.Close`, the `ended` send) runs off it, and the `ended` send waits at most 2 s, then the connection is closed (`TestAPhoneThatStopsReadingStallsNoSample`). (5) A stream's sizes go through its own serial worker, the one that types its keys, coalesced to the latest size, so the last size wins and a size queued after the end is dropped (`TestTheLastSizeWins`, through the `resizeWindow` seam). (6) The Sizer keeps each take as its pane and its stream's control client; `Resize` acts only for the window's newest take (`TestResizeOfAnOlderTakeDoesNothing`). (7) `TestCloseGivesTheSizeBack` compares the control-client count with the count before the open, since the test's desk is itself a control client.

- 2026-12-02, Task 12: (1) its tests live in `internal/service/panes_tmux_test.go`, beside the tmux helpers they need; the clock is one injectable `s.afterFunc` (silence, grace, send deadline), no `s.now`. (2) A stream's `work` and `followPane` run under the service's context, not the connection's: a parked stream outlives its connection, and a cancelled context would end it on the next window change or key. (3) A resume that fails (another device, another phone id, a seq out of the ring, a stream still attached) falls back to a fresh open; the parked stream waits out its grace. Then from the checker of Task 12: (4) every send to a phone connection has a 10 s deadline (`sendWait`, `phoneConn`); a send past it closes the connection, which parks its streams (the phone hello wraps the connection, so the close on the service's end reads the conn taken before it), so a link that dies mid-replay gives the window back within 30 s (`TestAPhoneThatStallsInTheReplayGivesTheWindowBack`). (5) `endStream`'s `ended` send takes the stream's `sendMu`, so it never overtakes a replay, and the pump sends nothing for an ended stream (`TestAnEndWaitsForTheReplay`). (6) Each park has its own token; a grace that fired late ends no later park (`TestALateGraceEndsNoNewPark`). (7) `tmuxtest.Server` fails a test whose server still has a `tmux -C` process at its end; the leftover client found was stopped (SIGSTOP) from a test process that died before its cleanups, so no current test leaks one.
- 2026-12-02, Task 15 (checker): a laptop key's `serve --stdio` stream is no longer a raw pipe: every hello on it reaches the service with no `Device` (`noDevice` in `cmd/matchblox/main.go`), so a hello claiming `client: phone` with a paired-looking id opens, resumes and answers nothing as a phone (`phoneOf` gives ""). `Client` is kept, so a phone on an old laptop line keeps its Needs you feed. Test: `TestALaptopStreamClaimingAPhoneOpensNoPane` (open gets `refused`; it names an unlisted id, since a listed fixture pane would start a control client on the default tmux server). `TestGateRefusesADeviceInTheRequest` was new in this task, not existing.

- 2026-12-02, Task 17: `testdata/push/buzz.json` gains `id` (rewritten with `-update`); `testdata/push/content-state.json` stays an older host's state, and `TestBuildMatchesTheFixture` sets `Top.ID` and `Needs[i].ID` after decoding it, which also proves old Pocket builds still decode the new state. The id joins `content-state.json` in PR B with Swift's `Top.id`, `Need.id` and `BuzzEvent.id`. Reason: `IslandStateTests.testAPlainDecoderReadsTheHostsDates` round-trips that fixture through today's `IslandState`, so an `id` there turns the iOS job red in PR A (found by the builder of Task 17).

- 2026-12-02, Task 18: (1) `@matchblox_flip` goes too: the race test showed it was the shared value that lost (both consoles read the second terminal's tty and pane); the tty and pane now reach `handIn` as text from the client's own `run-shell -C`. (2) `jumpOff`'s "every console" branch is removed: on tmux 3.4 `#{?1,…}` is false, so `aConsolePaneIn("1")` was always empty and the branch never ran; the jump goes to goTo's console, else `matchblox`, else the key passes through, as before. (3) The new tests live in `internal/panes/own_tmux_test.go`, beside the two-console helpers. (4) Checker: a client's console name reaches its commands only if `#{m/r:^[-_A-Za-z0-9]+$,…}` matches (never expanded as format text), else `matchblox`, so a back option or console name with `#(…)`, `"` or `}` runs nothing and still goes somewhere (`TestAHostileConsoleNameRunsNothing`). The rule is a plain word, not `^matchblox(-[0-9]{1,4})?$`: consoles run in place in sessions `0` and `desk` (`TestWayBackToSessionZero`, `TestJumpReachesAConsoleInSessionZero`) must keep their way back. (5) Checker: the guard made `JumpKeysArgv` 17.3 KB, over tmux's ~16,370-byte limit, so the jump's command is kept once in the constant option `@matchblox_jumpoff` (the same text for every client, so no race) and each ⌥ digit runs `#{E;s/<n>/N/:@matchblox_jumpoff}`; `JumpKeysArgv` is 2.9 KB. `TestTheKeyCommandsFitTmux` keeps it and `HomeKeyArgv` under 15,500 bytes.

- 2026-12-02, review rounds 1 to 3: (1) a phone holds at most 8 streams, live or parked, across its connections; the 9th open gets `opened{Code: "full"}` (`proto.CodeFull`) and the err "a phone shows at most 8 panes at once"; PR B shows "8 sessions are open on <computer>. Close one to open another." Test: `TestOpenPastTheCapIsRefused`. (2) Keys leave copy mode first: `Ctl.Type` sends `copy-mode -q -t <pane>` and the `send-keys -H` on one line (`copy-mode -q` answers with one reply in a mode or not). (3) The Sizer runs its tmux commands one server at a time, outside its lock, through a per-server turn; an open runs its control client, take and snapshot under one `keysWait` deadline, and a give under its own, so a stalled tmux fails one open, not every stream. (4) A Take reads `@matchblox-pocket` in its first batch and reuses a mark already there, so a reopen after a slow or failed give keeps the desk's size and formats. (5) A stream's window is given back in the background (`go s.giveBack`), so a close on a stalled tmux holds up neither its caller nor the phone's link.

- 2026-12-02, Task 32: the demo pane follows the phone's size, as the host's `Sizer` does: an open's snapshot takes the open's rows, with the cursor and `scroll_lower` on the last row (a short pane gets blank lines above), and a `size` message gets a reset snapshot at the new rows, the keys typed so far still on the prompt's line (`testTheDemoPaneFollowsThePhonesSize`). Reason: every demo pane had 20 rows with its cursor on row 20, so on a terminal of about 40 rows the echoed text sat mid-screen, above the keyboard, and `testTypedTextShowsAboveTheKeyboard` could not fail without the fix. Also: `HostLinkCore.size(id:cols:rows:)` replaces `size(stream:)`, keeps only the latest size asked before the session is live and sends it once it is (`testTheLatestSizeAskedBeforeLiveGoesOnceLive`), so a keyboard that rises during the open still reaches the host.

- 2026-12-03, Task 33: (1) `Try again` needs a way to dial now and `HostLinkCore` had none, so it gains `tryAgain()`, which hands `LinkSchedule` its existing `.tryAgain` event (a waiting link dials at once), with `HostLinkCoreTests.testTryAgainDialsAtOnce`; `SessionStream.tryAgain()` calls it. (2) `testAnEndedSessionGoesBackWithItsLine` passes before this task: Task 30 already sends an ended session back with its line for 8 s (`MatchbloxApp.followRouter`, `onEnded`), so the test stays as the guard and that part is not built again. (3) The refused line takes the pane's place, belt included; the top bar and `‹` stay. The demo flags the tests use (`-demoLinkDrop`, `-demoEnd`, `-demoNoPanes`) are Task 28's and match the timing: the drop comes 3 s after the open and lasts 2 s, the end 3 s after the open.

- 2026-12-03, Task 34: (1) `HostLink.swift` needs no change: `Links.scene(active:)` (Task 25) already hands every link `.foreground` on `.active` (the probe, or a dial after the grace) and Face ID asks under `UnlockGrace` through `SharedUnlock`; a resume continues the kept frame and a fresh screen is one reset frame in one feed (Task 24). So the task adds the DEBUG `-uiTestFrameLog` (`UITestLog.logsFrames`; `SessionStream.feed` logs `frame` or `empty` after each feed) and `testReturnShowsTheSameSessionCurrent`, which fails before only for the missing log. (2) From Task 24: `PaneScreen.lastFeed` kept the last fresh screen and all output since, so it grew without bound in a long session. It now keeps at most `PaneScreen.keptOutput` (1 MiB) after the fresh screen: the output that passes it still draws, the kept bytes drop back to the fresh screen (a whole frame, for a dimmed or redrawn screen) and `needsSnapshot` is set, so `HostLinkCore` reopens at once and the next fresh screen replaces it. 1 MiB is about a minute or more of a busy agent's redraws, so the fresh screen that resets the scroll comes rarely, and 8 sessions, each kept by `HostLinkCore` and `SessionStream`, hold at most 16 MiB of output. Test: `PaneScreenTests.testKeptOutputIsCapped`. Same commit.

- 2026-12-03, after Task 34: a return after the 30 s background grace said `Can't reach desk · trying again`, though Pocket had hung up on purpose. The grace's hang-up now gives each session `PaneEvent.held` (phase `.held`): the kept frame shows as it is, with no line and no keys, until the redial's resume or fresh screen; only a dial that then fails, or the 12 s silence, dims it with the reach line. `HostLinkCore` gains a `now` clock for its tests. Tests: `HostLinkCoreTests.testAHangUpAfterTheGraceSaysNothingIsWrong`, `testAFailedRedialAfterTheGraceDims`, and `testKeptOutputPastTheCapOpensAFreshScreen` for the reopen that the kept-output cap starts.

- 2026-12-03, Task 35: (1) `SessionTests.testABuzzLinkOpensTheSessionTwice` is dropped: no `matchblox://open` URL can name the demo host (its fingerprint `demo:this-phone` has no `host8`, and `OpenLink` takes only an 8-hex host), and making one would add product code for a test; `RouterTests.testASecondTapOnTheSameBuzzOpensAgain` (Task 30) already proves a second open of the same `id=` link opens the session again. (2) `OpenLink.pushed(host:id:)` keeps a pushed id only if `isPhoneID` takes it, else gives the host's link, which opens Needs you in native mode; the island, the buzz extension and the app's tap (`BuzzPayload.link`) all go through it, with `BuzzTests.testABadIDOpensNeedsYou`. A buzz or island with no id gives the host-only link too: no tap resolves a number. (3) `testdata/push/content-state.json` gains `top.id`, `needs` and `need` as `Build` writes them, so `TestBuildMatchesTheFixture` compares with it directly and `TestTheContentStateFixtureHasNoName` takes a 12-hex id and a need's kind; the widget's preview copy (`IslandPreviews.fixtureJSON`) stays without needs and ids, so only the previews that ask for a need show one.

- 2026-12-03, Task 31 (decided by the owner): at the very left edge of a session the swipe back wins, as in Safari and Mail; a hold anywhere else on a line selects, and the start handle drags the selection to the line's first letter. `testScrollBack500LinesAndCopy` holds on `1000`, past the edge, drags the start handle to the first letter and checks that Copy gives exactly `line 1000`. Reason: the edge belongs to back; three fixes that tried to have both a hold and the swipe back there each broke one side. The long-presses wait for the swipe back again, as before; the top row (`yDisp`) still follows a swipe's coast, so a hold after a swipe selects the text under the finger.

- 2026-12-03, Task 36: (1) with `Raw console` off, no computer opens its console: Needs you's computer names in its header and sidebar stay buttons that show the computer's state but are disabled (`onConsole` is nil; `testAnOutdatedHostStaysOnNeedsYou` reads them as buttons), the outdated line is plain text, and a computer row on home opens Needs you; turning the setting off while home is over the console leaves the console for home. (2) `ConsoleView.onNeedsYou` and its `‹` bar go: the raw console is a base route, home is a BOX away, and raw mode keeps no tap-to-pane way back. (3) `Opening.first(hosts:last:raw:)` takes the mode: a kept console opens Needs you with it off, a kept session its computer's console with it on (`OpeningTests.testRelaunchOpensTheConsoleLeftFromOnlyInRawMode`). (4) With the number gone, `PaneAgent.opened(at:)`, `openWindow` and their two tests had no caller and go; `LastPlace` keeps no session number. (5) The silent-console test lives in `OpeningTests`, as the task says, not `ReconnectDelayTests` as on `87a17a87`. (6) `Opening.route(for:)` still gives `.console(host)` for a host-only link; nothing but its tests calls it (the router decides).

- 2026-12-03, after Task 36: with `Raw console` off, the computer names in Needs you's header and sidebar are plain labels with the same state (static text, same identifiers), not disabled buttons: a control that does nothing is a dead end. `Opening.route(for:)` and its test go: the router is the one way to route a link; `testANumberOnlyLinkOpensNeedsYou` now opens its links through `Router.open`.

## Lens findings

Engineering lens:
- E1 Scope. New parts: the `internal/panestream` package, Pocket's one link per computer, the router — three, over the smell line of two. Each carries spec lines (the stream: open, scroll, resume; the link: one connection, drop, lock and return; the router: `‹`, `BOX`, swipe-back). Reused, not rebuilt: tmux control mode for reading panes, `mux.SizedMark`/`RestoreWindow` for the size, `PhoneStream` and `QuietRetry` on Pocket, SwiftTerm for drawing. No new dependency. No change, because each part maps to a spec line.
- E2 Architecture. A control client is a real tmux client; the desk's Enter, the graphics viewer count and the console counts read clients and would pick or count it. Changed: Task 5 gains four tests and the `client_control` skip.
- E3 Failures in production. The pane ends while open (Task 11); the phone's link drops (Task 12); the phone falls behind (Task 13); the computer restarts the service mid-stream (Task 8's `PocketMark` restore at start and after the first sample, on every sampled server); tmux older than 3.2 (Task 24's line). No gap left.
- E4 Regression. At risk: the desk's Enter and way back (Task 18 keeps `internal/panes` tests and adds the per-client test), the Needs you feed (Task 25 shares its connection; `PhoneStream` tests stay), the island payload (Task 17 keeps the payload size test under the APNs limit). No change, because each has a named test.
- E5 Performance. Per open: one control client and one capture of at most 2000 lines (estimated: about 200 KB for a busy agent pane, about 0.2 s on Wi-Fi); per output chunk: one frame. Scale: one phone, one to three open panes. The cheapest check: Task 16's test logs the open time.

Design lens:
- D1 The session screen had no loading state. Changed: Task 30 gains the 400 ms rule and `Opening api on desk…`.
- D2 Ratings. Session screen 9 (a 10 needs part 2's chat beside it); the dimmed "Can't reach desk · trying again" 9; the too-old lines 8 (they name the fix); raw console 8 (the old way, by design). No change below 8.
- D3 One actor, one job: the session screen serves the owner reading and answering one agent. No change.

Architecture lens:
- A1 The wire grows by new kinds on the phone's existing connection, announced by `Panes` in the hello; `proto.Version` stays, so old phones and old hosts keep working, and Pocket shows the too-old line for a host without `Panes`. No change.
- A2 One owner per fact: the service owns which pane a phone id names (Task 2) and the stream's sequence (Task 7); Pocket owns only its route. No change.

## Spec check

| Spec line | Task |
|---|---|
| Done: ten taps on ten sessions open the pane within 1 s, past 9 and unnumbered | 2, 9, 25 (open time in the link log), 28, 30, 40 |
| Done: buzz and island open the same session; a second tap opens it again | 17, 35, 27, 40 |
| Done: the keyboard up keeps the input line in view; typed text appears | 32 |
| Done: `BOX` opens home; `‹` and swipe-back return to Needs you | 27, 29, 30 |
| Spec step 4: `‹` returns home for a session opened from home | Calls (no session opens from home in native mode) |
| Done: scroll back 500 lines with momentum, select and copy | 29, 31 |
| Done: lock 5 min, unlock: new output, no blank frame | 40 (6 minutes: stricter than the spec's 5, past the 300 s unlock grace), with 12, 23, 34 |
| Done: airplane mode: `Can't reach desk · trying again` within 20 s; live within 5 s after | 23, 25, 33, 40 |
| Done: `on Pocket` on the desk; size back after `‹` or 30 s after a drop | 8, 11, 12, 40 |
| Done: `Raw console` on opens the console on its list; off, no path shows it | 27, 36, 44, 40 |
| Done: matchblox v0.72.0 says `Update matchblox on desk …`; raw still works | 14, 22, 33, 36, 44, 40 |
| Done: a key appears only in the session on screen (two sessions in turn) | 10, 24, 27 |
| Done: a repo test opens a pane as sshd runs the gate and gets the snapshot first | 16 |
| Anti-goal: a key reaches another session | 10, 24, 27 |
| Anti-goal: a stale screen shown as live | 23, 24, 33 |
| Anti-goal: the console TUI while raw mode is off | 27, 36, 44 |
| Anti-goal: the phone moves the desk's terminal, resizes without `on Pocket`, or leaves its size | 5 (`TestCtlMovesNoClient`), 8, 11, 12, 42, 43 |
| Anti-goal: output of a pane matchblox does not list, or more scrollback than the cap | 2, 3, 6, 9, 13 |
| Anti-goal: a tap lands on the list, a blank screen or a spinner with no way out | 24, 26, 30, 33, 44 |
| Surface: authentication | 2, 9, 10, 12, 15, 16, 42, 43 |
| Surface: personal data | 3, 6, 13, 17, 21, 31 |
| Surface: secrets (cap; no pane text on disk; the privacy cover) | 6, 24, 26, 30, 31 |
| Surface: an agent's tools | 2, 10, 24, 27, 29, 30 |
| Ruling: tap-path parts of #556 and #563 close unmerged; other fixes move here | Carried fixes below |

Carried fixes from `origin/fix/demo-before-pairing` (it merges `fix/open-unnumbered-session`):
- `ad6c1fd9` the demo leaves once paired — carried, Task 37.
- `c52064c5` a tap opens the session, numbered or not — carried in part: exported phone id and `IsPhoneID` (Task 1), ids in `demo.json` (already on this branch; used in Task 28); dropped: `--open <id>`, the focus by id, `opens_by_id` (the gate opens nothing; `Hello.Panes` says what a host can do).
- `fad8d709` a tap on an agent not read yet opens it — dropped as code (focus goes); its case is a test in Task 2.
- `87a17a87` a console that draws nothing offers Try again — carried into raw console, Task 36.
- `c57564cf` a retry reopens the session you tapped — dropped (by number, console); the router reopens by id (Tasks 27, 33).
- `4a5a7ca5` test: a buzz opens a session past the ninth — dropped (focus test); Task 2 and Task 17 cover past 9.
- `a67890e7` a tap outside tmux leaves the console be — dropped (focus); `notmux` in Tasks 2, 24.
- `2b112bef`, `2f2088db`, `6cf4c7e8`, `d80b470b`, `502ec658` (answer wait, `NoAnswer`, `HostSight` answers, the striking cover) — dropped: the tap path they fix is gone; the native screen has no cover.
- `1fb5d625` (`OpenTarget`), `89bdade7` (a console's kept target) — dropped: places are the router's, by id (Tasks 26, 27).

## Calls

- 2026-12-02, Task 9 check: a local process that is not under an agent's pane (for example a detached child of an agent) can say hello as a phone and open panes, and after Task 10 send keys. No block added: any process of the owner's user can already run `tmux capture-pane`/`send-keys` itself, the service socket is the user's only, and requiring a placed caller would also refuse the real phone relay. The gate's key line is the boundary for remote phones (Task 15). — proposed, not confirmed; shown to the owner 2026-12-02.

- One SSH channel per computer carries the Needs you feed and every pane stream, multiplexed by stream id on the `serve --stdio` connection — the fewest moving parts; the spec fixes one connection and leaves the channel layout open. `Raw console` keeps its own SSH connection per console, as today: it is the old way, unchanged.
- The wire is new envelope kinds with base64 bytes in JSON; `proto.Version` stays 1 and `Hello.Panes` is the capability — an older phone ignores the field, an older host lacks it, and the update line comes from it.
- One `tmux -C` client per open stream, attached to the pane's session, never sized with `refresh-client -C`; commands go through it so the snapshot orders exactly against the output. The phone shows one pane at a time, so one client per stream costs little.
- The snapshot is `capture-pane -p -e -S -2000` plus cursor and alternate-screen state; no request field can raise it.
- Resume: one seq per output message, a 1 MiB ring per stream; a dropped link parks its streams 15 s; "too old" is a seq before the ring or a stream gone, and gets a fresh snapshot. A resume must come from the same key line's device.
- The service learns a link dropped when the connection closes, or when a phone with a stream says nothing for 15 s (the phone pings every 5 s); its streams then wait 15 s more, so the window size returns within 30 s of the drop (RULING).
- Flow control: `pause-after=2`; on `%pause`, continue and send a capped reset snapshot; a 1 MiB send queue per stream; output coalesced per 16 ms.
- The size rule writes `mux.PocketMark` with everything it changes (window-size, size, both status formats, zoom) and `restoreSized` puts it back at start and after the first sample on every server matchblox samples (RULING), so a crash mid-stream is undone; "the size it had" means what the desk's clients make it when the phone leaves (tmux refits), not a number kept from before; sizes clamp to 20–500 x 5–200; a split window zooms the agent's pane while on Pocket; two streams on one window give it back on the last; `on Pocket` is a suffix on the window-local `window-status-format` and `window-status-current-format`.
- The keyboard: the phone resends its size when the keyboard rises, so the agent draws its input line in the rows left.
- Pocket's clock: ping 5 s, dead at 12 s, foreground probe 2 s then redial with the backoff reset, background grace 30 s, retry waits capped at 2 s while a session shows, and an `NWPathMonitor` redial at once.
- The router puts the session on a `NavigationStack` path, which gives iOS swipe-back; home and the island stay a layer only over the raw console.
- A computer row on home opens Needs you in native mode, its console in raw mode — native never shows the console. So spec step 4's "home for a session opened from home" is not reachable in native mode today; the router keeps `from`, so a session row on home would return there.
- A session outside tmux cannot stream: the screen says `<name> runs outside tmux on <computer>. Run it inside tmux to open it here.` (`notmux`). The spec does not name this case.
- The phone id moves to `sample.PhoneID` so `push` needs no `proto` import; it rides in the plain `Buzz`, `Need` and `Top` (a 12-hex hash, no name), so a tap opens it even when the notification extension cannot open the sealed part. "`PushNumbers` keeps only names" is read as: its numbers stay only as keys of the names the island shows; `SessionOf` goes, and no tap resolves a number. A link with a number and no id still parses and opens Needs you (RULING).
- The gate passes the key line's id as `--device`, and the relay overwrites the hello's `Device`: a resume and the open's `phoneOf` check then rest on the key line, never on the request.
- The demo's pane stream is Swift in process with a bundled fixture and local echo, so the UI tests need no host.
- An older Pocket's `matchblox console --open` keeps working until PR C; after it, a new host refuses it (exit 126) and the changelog tells the owner to update Pocket.
- The shared pane vector compares decoded values, never bytes (RULING), so key order and base64 padding cannot break it.
- `@matchblox_jump` goes per client with `@matchblox_to`: the flip key shares the same race.
- The sshd test needs one test seam, `Service.SampleWith`; the sampler is a concrete type the test cannot fake.
- tmux 3.2 or later is the claim by tmux's changelog (`pause-after`, `ignore-size`); it is tested on 3.4 only, with no CI matrix: the docs say "3.2 or later", the risk on 3.2/3.3 is named here (eng review 10).
- The reader of a control client never blocks: a bounded buffer per stream and a sender goroutine, so keys and resets never wait behind a slow phone (eng review 4).
- `refused` says `Can't open <name> on <computer>. Run matchblox pair on <computer> again.`: `refused` means only a key line without an id. The spec does not name it.
- `full` says `Pocket holds 8 sessions on <computer>. An unused one closes within 30 s; then tap Try again.`: a phone holds at most 8 streams at once, live or parked, and the 9th open gets `full`; a parked stream ends within 30 s of its link's drop (15 s silence, 15 s `PaneGrace`). The spec does not name it.
- Three PRs in order: A, host pane stream, additive behind `Hello.Panes`; B, Pocket; C, removal, only after the owner approves B's TestFlight build; docs, changelog and landing per PR — the owner, 2026-12-02.
- A split window zooms the agent's pane while the phone views it; `Give` and the crash restore undo it; `on Pocket` explains it — the owner, 2026-12-02.
- The snapshot carries the terminal modes (cursor on, keypad cursor, keypad, scroll region, alternate screen), and Pocket sets them after the text — the owner, 2026-12-02.
- A stream ends only on tmux's word (pane dead or missing) or after two samples in a row without the session, never on one sample — the owner, 2026-12-02.
- The session screen reuses the console's tuned terminal view (`AgentTerminalView`), without the tmux-only gestures; the left edge yields to the stack's interactive pop — the owner, 2026-12-02.
- The gate's `--open` keeps working until PR C, so old Pocket builds still open the console on a new host — the owner, 2026-12-02.
- The phone pings every 5 s; the service counts a link dropped after 15 s of silence and parks its streams 15 s more — the owner, 2026-12-02.
- The PocketMark holds everything to restore and is restored on every sampled tmux server — the owner, 2026-12-02.
- The shared pane vector compares decoded values — the owner, 2026-12-02.
- An old `session=` link still parses and opens Needs you — the owner, 2026-12-02.
