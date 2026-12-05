Spec: docs/superpowers/specs/2026-12-03-pocket-one-list-design.md
Spec approved: 2026-12-03
Test command: go vet ./... && go test -race -timeout 18m ./... && swift test --package-path ios/MatchbloxKit (UI tests: `make -C ios uitest` on macOS CI, workflow `ios-demo`)
Plan approved: 2026-12-03 by the owner
Next: builder:build

# Plan: Pocket shows every machine in the desk's own list

Base: branch `build/one-list` off `build/pane-stream-pocket` (#591). The session screen, `PaneWire` and the raw console setting exist only there. Main has none of them.

## What exists today

- The list rules are methods of the console's `Model` (`internal/app`). `refresh` (`lists.go:162`) runs `groupOf` (`sessions.go:51`), `waitOf`, `holdOf`, `indexChains`/`addHeads`/`headRow`/`headless`/`needGroup`/`together` (`fuse.go`), `groupRanks` and `needOrder` (`lists.go:210,235`). They read the merged sessions, the queue, each host's holds, stokers and chains, and `hostOrder` (`lists.go:100`). The view filters (`inBoard` in `boardcols.go`, `inView`/`boardHost` in `sidehosts.go`, `inSpace` in `spaces.go`, the search) are applied by the views that draw, not by `refresh`. They stay in the console, untouched.
- `park:` and a `release:` of the builder's hold are refused unless the act comes from a console (`actions.go:235`, `a.Console`, set for `ClientConsole` at `service.go:1401`). `park:` toggles.
- Only the console dials other machines: `Shell.openTicked` (`layers.go:164`) → `opt.Open` → `remote.Connect` (`remote.go:346`, `ssh … matchblox serve --stdio`). On a peer link it reads `KindSnapshot`/`KindResult`/`KindScreen`/`KindCopy` and sends acts (`sendPeerID`, `peers.go:134`) and `watch:`/`keys:` acts (`chatwatch.go`). Jumps and login checks use separate interactive ssh (`remote.JumpSSH`, `login.go`) and are not data links.
- The service knows no other host. The phone feed is `proto.Phone(s.cur, s.hostName())` (`service.go:1204`), with no group, order or hold time. Phone acts are limited to `pick:`, ticketed `choose:`, `review*:` and `proposal-*:` (`service.go:1370-1384`). The pane stream resolves ids only in `s.cur` (`panes.go:29`); an unknown id gets `CodeGone`.
- Holds have no end time (`internal/holds/holds.go`). Park/release are `park:`/`release:` acts (`internal/service/holds.go`). Kill is `kill:<pane>` with `Confirm:"y"`, and `Text:"anyway"` for a working or waiting session (`lifecycle.go:44,273`).
- Pocket computes its own groups and marks: `Cards.swift` (`Cards`, `Grouping`, `Marks`), `HeadStops.swift`, `NeedsYouModel` (`marks`, `grouping`, `head`, `space`). Home is `NeedsYouView` + `SidebarView` + `PileView` + `HeadControl`. Each directly paired host is its own `Link`, keyed by `Host.fingerprint` (the SSH host-key fingerprint).
- "ws-1" is only an example host name in docs and tests. The spec's "`ws-1` narrowed set" means the console's `s` host view (`boardHost`).

## Settled here (gaps from the spec's second cold read)

- **Host order:** home first, then the hosts file order (`hosts.Read`), hidden hosts included, as `linked()` does today.
- **Wait times:** each host's own `proto.State.Queue[].Since`, as today. The relay carries the state unchanged.
- **"Asks":** `asks = s.AtMenu() || s.Permits || s.Asks || s.Ask != nil` on `sample.Session`. That covers a drawn menu, a permit, an adapter-less agent's question, and an adapter's question (the same `Ask` the phone gets today). The phone reads a computed `asks` bool and never derives it.
- **Row host:** `desklist.Row.Host` is `""` for the machine that builds the list, and the hosts-file name for the others. The console maps `""` to `m.opt.Host`, and the phone list maps it to `s.hostName()`, each at its own edge.
- **Group order:** the desk sends the rows already in group order (`groupRanks`). The phone starts a new group each time `group` changes, and knows no group order of its own.
- **Holds from the phone and the relay:** the relay link says hello as `ClientConsole`, with the desk's own key, the same trust as today's console link. The desk forwards an act only after its own checks (Task 5 for a console, Task 8 for a phone). A phone holds with `park:` and `Text:"on"`, and releases with `Text:"off"`. Both are idempotent, and they are allowed only from a phone, for a listed pane. A console's `park:` with no text keeps toggling.
- **Host keys:** the remote's hello gains `HostKeys []string`, the SHA256 fingerprints of its own SSH host keys, and `Host8`, the id its push already uses. The desk passes both on in `PhoneHost`. The phone dedupes when any of `HostKeys` equals its pinned `Host.fingerprint`. The desk's relayed push uses the remote's `Host8` in `apns-collapse-id`.
- **A new host key:** a host whose key is not known yet has status `blocked`, why "new machine: run matchblox connect build-box on desk". The console's connect prompt (`connectask.go`) stays. After it, the console sends `redial:<host>`, and the service dials again.
- **Relayed open:** `PaneOpen` and `Act` get a `Host` field. `""` means the desk itself.
- **Not listed:** a new `CodeNotListed = "notlisted"`. The service keeps the phone ids it listed in the last 24 h for each host. An id it never listed, or an unknown host, gets `notlisted`. An id it listed that is gone gets `gone`.
- **No double push:** the desk's push for a relayed row sets `apns-collapse-id = Host8 + pane`, with the remote's own `Host8`. A direct pairing's push from that machine sets the same id, so the phone shows one notification.
- **The "one link" check:** it means one `matchblox serve --stdio` from `desk` on `build-box`. Jumps stay on interactive ssh. See Calls.

## File map

Go
- `internal/desklist/desklist.go` (create) — the list rules as pure code: `Build(in Input) []Row`, from `groupOf` … `together`.
- `internal/desklist/desklist_test.go` (create) — the rules' tests and the golden fixture of two hosts.
- `internal/app/sessions.go`, `fuse.go`, `lists.go` (change) — `refresh` calls `desklist.Build`, then applies its view filters. The moved code is deleted.
- `internal/holds/holds.go` (change) — `Hold.Until`, `Hold.UntilAsks`, `Store.Expire(now, asks)`.
- `internal/service/holds.go` (change) — the `snooze:` act; expiry on each doc.
- `internal/proto/proto.go`, `phone.go`, `pane.go` (change) — `Act.Host`, `PaneOpen.Host`, `CodeNotListed`, `PhoneSession.Group/Asks/Headless/HeldUntil`, `PhoneState.Hosts []PhoneHost`, `Hello.List`, `KindHosts`.
- `internal/service/hostlinks.go` (create) — dials each host in the hosts file, keeps its state, redials, and reports its status.
- `internal/service/relay.go` (create) — forwards acts, watch screens and pane streams to a host link, and maps results back.
- `internal/service/service.go` (change) — the phone allow-list, the phone list from `desklist`, `KindHosts` to consoles.
- `internal/service/panes.go` (change) — `Host` on open, `notlisted`.
- `internal/push/sender.go` (change) — pushes for relayed rows, the collapse id.
- `internal/app/peers.go`, `layers.go`, `chatwatch.go`, `model.go` (change) — the console reads hosts from `KindHosts` and sends acts with `Host`; it dials nothing.
- `cmd/matchblox/main.go` (change) — `openHost` no longer dials peers; the service gets the hosts path.
- `testdata/phone/demo.json`, `pane.json`, `testdata/desklist/two-hosts.json` (change/create) — the shared vectors (edited with the Edit tool).

iOS
- `ios/MatchbloxKit/Sources/MatchbloxKit/PhoneState.swift` (change) — decodes the new fields and `hosts`.
- `ios/MatchbloxKit/Sources/MatchbloxKit/DeskList.swift` (create) — the rows of one chip choice: a filter over the desk's order, no sorting.
- `Cards.swift`, `HeadStops.swift` and their tests (delete) — the phone's own rules.
- `ios/Matchblox/NeedsYouModel.swift` (change) — one list from the desk, chips, acts; no marks, grouping, head or space.
- `ios/Matchblox/NeedsYouView.swift` (change) — chips, limits line, groups, rows, tap and long press, notices.
- `ios/Matchblox/RowSwipes.swift` (create) — hold, snooze and kill swipes and the kill confirmation.
- `SidebarView.swift`, `PileView.swift`, `HeadControl.swift` (delete) — gone from home.
- `ios/Matchblox/SessionView.swift`, `PaneWire` callers (change) — open with `Host`; the reconnect line.
- `ios/Matchblox/HostsView.swift` (change) — the ⚙ screen: the direct-pairing notice.
- `ios/Matchblox/NotificationAnswer.swift` (change) — answers a relayed row through the desk.
- `ios/MatchbloxUITests/NeedsYouTests.swift` (change) — rewritten for the new home.

Docs
- `docs/phone.md`, `docs/remote.md`, `CHANGELOG.md`, `www/` (change) — what the owner can now do.

## Tasks

### Task 1: one copy of the list rules

- **Files:** `internal/desklist/desklist.go`, `desklist_test.go`, `testdata/desklist/two-hosts.json`, `internal/app/sessions.go`, `fuse.go`, `lists.go`.
- **Test first:** `TestBuildMatchesTheConsoleOrder`. Row hosts are `""` (desk) and `"build-box"`. Input: the fixture of two hosts (desk + build-box), with a menu, a permit, a queue wait from yesterday and one from now, a hold, a chain with a head and a headless head, and two sessions of the same name on both hosts. Assert the rows' `(host, name, group)` order equals the order the console drew before the move. Capture that order once from `refresh` on the old code as the golden file. Also `TestAsksIsMenuPermitOrAsk`: a session in WAITS by its queue only has `Asks == false`; one with `Ask != nil` and no menu has `Asks == true`.
- **Run:** `go test ./internal/desklist/ ./internal/app/`. Before: fails, because the package does not exist. After: passes, and every existing `internal/app` test passes.
- **Do:** create `desklist.Input{Hosts []HostState}`, where `HostState` is `{Name string; State proto.State}` in host order. Create `Row{Host, Key, Session sample.Session, Group int, Asks, Head, Headless bool, Chain string}`. Move `groupOf`, `waitOf`, `holdOf`, `indexChains`, `addHeads`, `headRow`, `headless`, `needGroup`, `groupRanks`, `needOrder` and `together` in as functions over `Input`. `hostOrder` is the index in `Input.Hosts`. Drop stoker sessions first, as `refresh` does. `refresh` builds `Input` from `m.homeAll` and `m.peers`, calls `Build`, then applies `inBoard`/`inView`/`inSpace` and the search.
- **Done when:** both tests pass, and no rule function is left in `internal/app` (`grep -n "func (m Model) groupOf" internal/app` is empty).
- **Commit:** `refactor(desklist): one copy of the list rules for the console and the phone`

### Task 2: a hold can end by itself

- **Files:** `internal/holds/holds.go`, `holds_test.go`, `internal/service/holds.go`, its test.
- **Test first:** `TestExpireLiftsAHoldPastItsEnd`: a hold with `Until = now-1s` is gone after `Expire(now, …)`; one with `Until = now+1m` stays. `TestExpireLiftsUntilAsksWhenItAsks`: `UntilAsks` lifts only when the asks function says true for its session. Service: `TestSnoozeActHoldsAndLifts`: a `snooze:%3` act with `Text:"15m"` holds; after the clock passes 15 min, the next doc has no hold.
- **Run:** `go test ./internal/holds/ ./internal/service/ -run 'Expire|Snooze'`. Before: does not compile. After: passes.
- **Do:** add `Until time.Time` and `UntilAsks bool` (json `until,omitzero`, `until_asks,omitempty`) to `Hold`, and `Store.Expire(now time.Time, asks func(Hold) bool) []Hold`. Add the `snooze:<pane>` act: `Text` is `15m`, `1h` or `asks`, and any other text is refused with "Snooze takes 15m, 1h or asks". On each doc, call `Expire` and `republish` when it lifted any hold.
- **Done when:** the three tests pass.
- **Commit:** `feat(holds): a snooze is a hold that lifts itself`

### Task 3: the wire names a host, a group and a not-listed id

- **Files:** `internal/proto/proto.go`, `phone.go`, `pane.go`, `phone_test.go`, `pane_test.go`, `testdata/phone/pane.json`.
- **Test first:** extend `TestPhoneGoldenMatchesTheVector` and `TestPaneWireMatchesTheVector` with the new fields: a `build-box` row in WAITS with `asks:true`, a held row with `held_until`, a headless head, `hosts` with one reachable and one unreachable host (`why`, `host_keys`, `host8`), `open` with `host`, and an `opened` with `code:"notlisted"`.
- **Run:** `go test ./internal/proto/`. Before: the vectors differ. After: passes; the vectors are updated with the Edit tool.
- **Do:** add `Act.Host`, `PaneOpen.Host`, `CodeNotListed`, `PhoneSession{Group string; Asks, Headless bool; HeldUntil time.Time}`, `PhoneHost{Name, Fingerprint string; Reachable bool; Why string; Meters []PhoneMeter}`, `PhoneState.Hosts`, `Hello.List bool`, `Hello.HostKeys []string`, `Hello.Host8 string`, `Hello.Relay bool`, and `KindHosts` with `HostsState{Hosts []HostLink}`, where `HostLink` is `{Name, Status, Why string; State *State}`. The demo.json vector moves to Task 7, where the list code writes it.
- **Done when:** the proto tests pass.
- **Commit:** `feat(proto): the phone list names each row's machine and group`

### Task 4: the desk's service dials the other machines

- **Files:** `internal/service/hostlinks.go`, `hostlinks_test.go`, `cmd/matchblox/main.go`.
- Surface: secrets
- **Test first:** with a fake `Dial` (`func(ctx, host) (transport.Conn, error)`): `TestHostLinksDialEachHostInOrder` (two hosts, states kept in file order); `TestHostLinksRedialWithBackoff` (250 ms doubling to 10 s); `TestABlockingErrorStopsRedials` (`remote.ErrHostKeyChanged` → status `blocked`, why "host key changed: check it on desk", no more dials); `TestANewHostKeyWaitsForConnect` (an unknown key → `blocked`, why "new machine: run matchblox connect build-box on desk"; a `redial:build-box` act dials again). Hostile: `TestAHostNamedLikeAFlagIsNeverDialed`: `HostLinks` given the names `-oProxyCommand=x` and `a b` checks each with `remote.ValidHost` and never calls `Dial` for them (`hosts.Read` already drops them; this guards a second caller). `TestNoKeyMaterialInStatus`: every status and why string for a failed dial holds no `BEGIN`, no path under `.ssh`, and no fingerprint of the desk's key.
- **Run:** `go test -race ./internal/service/ -run HostLinks`. Before: fails. After: passes.
- **Do:** `HostLinks{Dial; Hosts func() []string}` with one goroutine per host. The hello is `ClientConsole`, with `Reads:["review"]` as the console's. It keeps the last `proto.State` per host and a status (`live`, `reaching`, `blocked`). It re-reads the hosts file on change. `main.go` passes `hosts.Path()` and `remote.Connect` with `remote.KeyPath(home)` to the service. The service answers its own hello with `HostKeys` (from `/etc/ssh/ssh_host_*_key.pub`) and `Host8`.
- **Done when:** the tests pass.
- **Commit:** `feat(service): the desk dials every machine in its hosts file`

### Task 5: acts and watch screens go through the desk

- **Files:** `internal/service/relay.go`, `relay_test.go`, `service.go`.
- Surface: an agent's tools
- **Test first:** with two in-process services joined by a pipe: `TestARelayedActRunsOnItsHost` (`park:%3` with `Host:"build-box"` holds on build-box, and the result returns with the console's act id); `TestAWatchOnAHostStreamsItsScreen`. Hostile: `TestAnActForAnUnknownHostIsRefused` ("build-box is not in this desk's hosts"); `TestARelayKeepsTheRemoteChecks`: a relayed `kill:%3` with no `Confirm` is refused by the remote with its own words.
- **Run:** `go test -race ./internal/service/ -run Relay`. Before: fails. After: passes.
- **Do:** for an act with `Host != ""`, look up the link. Unknown host → refuse. Not live → refuse with the link's why. Otherwise send it on with a new id, map the result back, and pass `KindScreen`/`KindCopy` back to the asking console.
- **Done when:** the tests pass.
- **Commit:** `feat(service): the desk carries acts to the machine that runs the agent`

### Task 6: the console reads every machine from the service

- **Files:** `internal/app/peers.go`, `layers.go`, `chatwatch.go`, `model.go`, `remote.go`, `cmd/matchblox/main.go`, their tests.
- **Test first:** `TestConsoleDrawsHostsFromTheService`: a fake home conn sends `KindHosts` with build-box live and the console's list shows build-box's sessions. `TestConsoleSendsPeerActsHome`: an act on a build-box row goes to the home conn with `Host:"build-box"`. `TestConsoleShowsABlockedHost`: status `blocked` draws the same host row and words as `remote.ErrHostKeyChanged` does today. `TestOpenDialsNoPeer`: `Shell.openTicked` calls `Open` for `""` (this machine) only, also when the first ticked host is `build-box`.
- **Run:** `go test ./internal/app/ ./cmd/matchblox/`. Before: fail. After: pass, and every existing peer-row, refusal and chat-watch test still passes after it moves onto `KindHosts`.
- **Do:** `m.peers` keeps its role as the per-host view, but it is filled from `KindHosts`. `sendPeerID` and `watchConn` send home with `Host`. Delete `dialPeer`, `peerRedial` and the per-peer conns. `openOn` opens only the local service. After the connect prompt, the console sends `redial:<host>`. Jumps and login checks stay as they are (Calls).
- **Done when:** the tests pass. By hand, on two machines: with the console open on desk, `pgrep -af 'matchblox serve --stdio'` on build-box shows one process.
- **Commit:** `refactor(app): the console reads other machines from its own service`

### Task 7: the phone gets the desk's list of every machine

- **Files:** `internal/service/service.go`, `phonelist.go` (create), `phonelist_test.go`, `internal/proto/phone_test.go`, `testdata/phone/demo.json`.
- Surface: authentication
- **Test first:** `TestPhoneListIsTheConsoleOrder`: the Task 1 fixture through the service gives the phone rows in the console's order, each with its host and group. `TestPhoneHostsNameReachability`: a reaching host is `reachable:false` with why "not reachable — desk tries again", and its rows are left out. `TestHelloSaysList`. `TestPhoneHostsCarryTheRemoteHostKeys`. `TestPhoneGoldenMatchesTheVector` changes: it writes demo.json from `testdata/desklist/two-hosts.json` through the phone list code, so Swift reads exactly what `Build` gives.
- **Run:** `go test ./internal/service/ -run PhoneList`. Before: fails. After: passes.
- **Do:** `phoneStateFor` builds `desklist.Input` from `s.cur` plus `HostLinks`, calls `Build`, and maps rows to `PhoneSession` in order, with `""` mapped to `s.hostName()`. `hosts` carries each host's meters, `HostKeys`, `Host8` and status.
- **Done when:** the tests pass.
- **Commit:** `feat(service): the phone gets the desk's own list of every machine`

### Task 8: the phone can hold, snooze, kill and open on any listed machine, and nothing else

- **Files:** `internal/service/service.go`, `panes.go`, `relay.go`, `push/sender.go`, their tests.
- Surface: authentication, an agent's tools
- **Test first (hostile first):**
  - `TestPhoneOpensOnlyListedSessions`: `open{id, host:"build-box"}` for an id never listed → `notlisted`; `host:"evil"` → `notlisted` and no dial; `host:"-oProxyCommand=x"` → `notlisted`; a listed id that ended → `gone`.
  - `TestPhoneActsStayInTheAllowList`: `keys:`, `watch:` and `release-all` from a phone → refused; `park:`, `release:`, `snooze:` and `kill:` → allowed only for a listed pane on a listed host.
  - `TestPhoneKillNeedsItsConfirm`: `kill:` without `Confirm:"y"` → refused.
  - `TestPhoneParkTwiceStaysHeld`: two `park:` with `Text:"on"` → held; `Text:"off"` → free; a `park:` from a phone with no text → refused. A console's `park:` still toggles.
  - Then the happy path: `TestRelayedPaneStreams` (open, output, input, size and close through desk, with resume after a dropped link) and `TestRelayedWaitPushesOnceWithCollapseID`.
- **Run:** `go test -race ./internal/service/ ./internal/push/ -run 'Phone|Relayed'`. Before: fails. After: passes.
- **Do:** add `park:` (with `on`/`off` only), `snooze:` and `kill:` (with `Confirm:"y"` and `Text:"anyway"`, sent by the phone's own kill confirmation) to the phone allow-list, each checked against the listed ids of its host. Relay pane kinds for `Host != ""` to the link. The remote accepts pane kinds from a console link that says `Hello.Relay = true`, with the device name `relay:<desk>`. A remote too old for that answers the open with an error, and the phone shows "Update matchblox on build-box to open its sessions". Keep the listed ids per host for 24 h. Add `push.Sender.OnHost(name, host8 string, st proto.State)`, called on each new state of a host link. It buzzes for that host's new waits as `OnDoc` does for the local doc, with the host name in the payload and a ticket minted by the desk. Every buzz sets `apns-collapse-id`. A ticketed `choose:` for a relayed row is checked on the desk, then sent on as `pick:`.
- **Done when:** the tests pass.
- **Commit:** `feat(service): the phone reaches every listed session through the desk`

### Task 9: Pocket reads the desk's list

- **Files:** `PhoneState.swift`, `DeskList.swift`, `DeskListTests.swift`, `PhoneStateTests.swift`, `PhoneLinksTests.swift` (drop its `Cards`/`Marks` uses); delete `Cards.swift`, `HeadStops.swift`, `PileLayout.swift` and their tests.
- **Test first:** `testDeskListKeepsTheDesksOrder`: demo.json, chip `All` → the rows in file order, a new group each time `group` changes, no group without rows. `testAChipShowsOneMachine`: chip `build-box` → only its rows and its meters. `testAnOldDeskHasNoList`: a hello without `list` → `DeskList.outdated == true`.
- **Run:** `swift test --package-path ios/MatchbloxKit --filter 'DeskList|PhoneState'`. Before: does not compile. After: passes; the full Kit suite passes.
- **Do:** decode the new fields. `DeskList(state:chip:)` filters and splits into groups and never sorts.
- **Done when:** the tests pass, and `grep -rnE "struct Cards|enum Grouping|struct Marks\b|struct HeadStops" ios/MatchbloxKit/Sources` is empty.
- **Commit:** `feat(pocket): read the desk's list instead of sorting on the phone`

### Task 10: one home screen

- **Files:** `NeedsYouModel.swift`, `NeedsYouView.swift`, `MatchbloxApp.swift`, `NeedsYouTests.swift`; delete `SidebarView.swift`, `PileView.swift`, `HeadControl.swift`; and, moved from Task 9, `Cards.swift`, `HeadStops.swift`, `PileLayout.swift`, their tests (`CardsTests`, `HeadStopsTests`), the `Cards`/`Marks` uses in `PhoneLinksTests.swift`, and `testdata/phone/cards.json`; move the UI tests (`NeedsYouTests`, `SessionTests`, `DemoConsoleTests`) and the `-demoGone` id in `DemoPaneStream.swift` to the new demo names and ids.
- **Test first (UI, demo):**
  - `testHomeIsOneList`: no `Sidebar` button, no grouping switcher, no `head` element; the groups show in desk order.
  - `testChipsSwitchMachines`: tap `build-box` → only its rows and its limits line; tap `All` → both.
  - `testTapOpensSheetOnlyWhenItAsks`: an asking row opens `AnswerSheet`; a WORKING row and a turn-ended WAITS row open the session.
  - `testLongPressOpensTheSession` on an asking row.
  - `testHeadlessHeadSaysSo`: tap shows "This chain runs without a pane".
  - `testUnreachableMachineSaysSo`: `-demoBuildBoxDown` → grey chip and "build-box: not reachable — desk tries again".
  - `testOldDeskSaysUpdate`: `-demoOldDesk` → "Update matchblox on desk to see every machine".
  - `testOpensOnAll`.
- **Run:** `make -C ios uitest` (CI `ios-demo`). Before: fails. After: passes.
- **Do:** the model holds the links, the desk's `PhoneState`, `chip` (default `All`), `sheet`, `banner` and `toast`. It drops `marks`, `grouping`, `open`, `head` and `space`. The view: a chips row, the limits line, groups of rows, ⚙ → `HostsView`. The demo stream gains `build-box` rows and the `-demoBuildBoxDown`/`-demoOldDesk` flags.
- **Done when:** the UI tests pass (`make -C ios uitest`, in the `ios-demo` run on the PR), and `grep -rnE "struct Cards|enum Grouping|struct Marks\b|struct HeadStops" ios/MatchbloxKit/Sources` is empty.
- **Commit:** `feat(pocket): one home list with a chip per machine`

### Task 11: swipe to hold, snooze or kill

- **Files:** `RowSwipes.swift`, `NeedsYouView.swift`, `NeedsYouModel.swift`, `NeedsYouTests.swift`.
- Surface: an agent's tools
- **Test first (UI, demo, `-demoActLog`):**
  - `testFullSwipeRightHolds`: the row moves to HELD and the act `park:<pane>` with `host` is logged; Undo sends `release:`.
  - `testFullSwipeLeftSnoozes15m`: `snooze:` with `15m`.
  - `testSnoozeOffersThreeTimes`: 15 min, 1 h, "Until it asks again".
  - Hostile: `testKillAlwaysAsks`: a full left swipe never sends `kill:`; the Kill button shows "Kill api-fix on build-box?"; Cancel sends nothing; Kill sends `kill:` with `confirm:"y"`, `text:"anyway"`.
- **Run:** `make -C ios uitest`. Before: fails. After: passes.
- **Do:** leading swipe: Hold (full swipe). Trailing swipe: Snooze (full swipe = 15 min) and Kill (never full). Kill opens a confirmation dialog with a destructive button. Acts go through `NeedsYouModel.send` with the row's host.
- **Done when:** the UI tests pass.
- **Commit:** `feat(pocket): swipe a row to hold, snooze or kill it`

### Task 12: a session on another machine opens like a local one

- **Files:** `SessionView.swift`, `PaneWire.swift` (Kit), their tests.
- **Test first:** Kit `testOpenCarriesTheHost` (the open body has `host:"build-box"`), `testNotListedSaysSo` (`notlisted` → "That session is not on this list"). UI `testRemoteSessionOpensAndGoesBack` (demo build-box row → session → type, scroll, ◂ home), `testDroppedLinkSaysReconnecting` (`-demoDropPane` → "build-box dropped — reconnecting", then back).
- **Run:** `swift test --package-path ios/MatchbloxKit --filter Pane` and `make -C ios uitest`. Before: fails. After: passes.
- **Do:** pass the row's host into the open and resume. Map `notlisted` and the reconnect state to the spec's words.
- **Done when:** the tests pass.
- **Commit:** `feat(pocket): open a session on any machine the desk reaches`

### Task 13: one pairing, one notification

- **Files:** `NeedsYouModel.swift`, `HostsView.swift`, `NotificationAnswer.swift`, `NeedsYouTests.swift`.
- **Test first:** UI `testDirectPairingShowsOnce`: a demo host that is also paired directly (same fingerprint as a desk `hosts` entry) shows its rows once. ⚙ shows "build-box now comes through desk — Remove the direct pairing", and the button removes the pairing. Kit `testAnswerForARelayedRowGoesToTheDesk`: the answer's target is the desk host, with `host:"build-box"`.
- **Run:** `make -C ios uitest` and `swift test --package-path ios/MatchbloxKit`. Before: fails. After: passes.
- **Do:** skip the link for any directly paired host whose fingerprint is in the desk's `hosts`. Route a notification answer for a relayed row to the desk.
- **Done when:** the tests pass.
- **Commit:** `feat(pocket): a machine the desk reaches needs no pairing of its own`

### Task 13b: the island jumps to the next row that waits, on any machine

- **Files:** `internal/push/sender.go` (`island`, `Build`), `internal/push/island_test.go`, `ios/MatchbloxKit/Sources/MatchbloxKit/IslandState.swift`, `IslandLook.swift`, `ios/MatchbloxIsland/SessionsFace.swift`, `IslandWidget.swift`, their tests.
- **Test first:** Go `TestIslandTopIsTheFirstWaitingRowOfEveryMachine`: the Task 1 fixture → the island's `top` is the list's first WAITS FOR YOU row (here on build-box), with `host` and `asks`, and `need` counts every machine's waiting rows. `TestIslandQuietWithNothingWaiting`. Kit `testIslandLinkOpensTheTopRowOnItsMachine`: the link names build-box's session through the desk; an asking top opens the answer sheet route.
- **Run:** `go test ./internal/push/ -run Island` and `swift test --package-path ios/MatchbloxKit --filter Island`. Before: fail (the island ranks one machine with its own rules). After: pass.
- **Do:** the desk's `island` takes its top and counts from the `desklist` rows over every host, not from `push.Build`'s own ranking. `IslandState.Top` gains `host` and `asks`. The faces show the machine name next to the session. The tap link opens the top row (sheet when it asks). Design: a mockup of the compact, expanded and lock-screen faces goes to the owner as an artifact before this task's UI commit.
- **Done when:** the tests pass, and the owner has seen the mockup.
- **Commit:** `feat(island): the island jumps to the next session that waits, on any machine`

### Task 14: docs and landing

- **Files:** `docs/phone.md`, `docs/remote.md`, `CHANGELOG.md` (Unreleased), `www/`.
- **Test first:** the docs check (`go test ./internal/docscheck/`) and `.github/scripts/landing-guard.sh "feat(pocket): …" <body> origin/main`.
- **Run:** before: `grep -n "through the desk" docs/phone.md` finds nothing. After: it finds the new section, and the guard passes.
- **Do:** describe one pairing, the desk relay, the chips, the swipes and the older-desk notice. The changelog headline has at most 7 words.
- **Done when:** the docs check and the landing guard pass.
- **Commit:** `docs: Pocket shows every machine through the desk`

### Task 15: review

- Load `builder:review` with the spec, this plan and the test command. Fix each Critical and Important finding test-first; at most two rounds.
- A TestFlight build from the branch goes to the owner. The merge waits for the owner's approval of that build.

## Lens findings

Engineering
- Scope: about 30 files and 4 new parts (`desklist`, `hostlinks`, `relay`, `RowSwipes`). That is over the smell line, and the owner chose "all at once" knowing it (spec ruling). No change, because each part serves a ruling. Cut: no new console screen, no repo filter, no phone-side hold list.
- Reuse: `remote.Connect`, `remote.ValidHost`, `hosts.Read`, the existing `park:`/`release:`/`kill:` acts and the pane stream code. No new dependency.
- Boundaries: the service owns the per-host states and the list. The console and the phone only read them. One owner per fact.
- Production failures: a host's ssh hangs (Task 4, redial backoff); a host key changes (Task 4, blocked); the desk restarts while a phone streams a build-box pane (Task 8, resume test); the hosts file has an invalid line (Task 4 hostile test); an old desk (Task 10, `testOldDeskSaysUpdate`); an old remote matchblox that refuses `ClientRelay` panes (added to Task 8: the opened says "Update matchblox on build-box to open its sessions").
- Regression: the console's peer rows, refusal words, chat watch and host rows. Task 6 keeps their tests and moves them onto `KindHosts`. The console's order is pinned by the Task 1 golden before the move.
- Performance: `Build` runs once per doc over every host's sessions (estimated: under 200 sessions). The service already builds the doc per change. The phone list adds one pass. Home renders at most a few hundred rows in a `LazyVStack`; the iPhone 13 check is a manual device check (Calls).

Design
- States of home: empty (no session on any machine: "Nothing needs you. Agents show here as they start." — Task 10); loading (the chips' dots pulse until the first list); errors (unreachable host, old desk, not listed, dropped session — Tasks 10 and 12); success (the list). Rated 8: a 10 also names when the desk last heard from a reachable host. No change, because the spec does not ask for it.
- Kill confirmation: names the session and the machine; a destructive red button; Cancel is the default. Rated 9.
- One actor, one job: home = the owner choosing what to answer or open. ⚙ is a separate screen.

Architecture
- The contract is in `internal/proto` and pinned by the `testdata/phone` vectors that Go and Swift both read (the project's rule).
- Old clients: Swift ignores unknown keys, so 0.9.x Pocket reads the new list. An old desk is detected by `Hello.List` (Task 10).
- The same write twice: a repeated `park:` toggles in today's code. A phone that retries a hold would undo it. Changed: Task 8 makes a phone `park:` idempotent (hold, never toggle), with the test `TestPhoneParkTwiceStaysHeld`.
- Agent tools: the phone's acts are an allow-list with a test per act (Task 8).

## Calls

- The relay link uses the desk's own key with console trust on the remote, as today's console link does. The desk's checks are the gate for the phone. Cost if wrong: a desk compromise reaches build-box, which is already true today.

- Confirmed by the owner, 2026-12-03 (approval of this plan): the spec's done-when line "no second SSH link (`ss` shows one)" is read as "one `matchblox serve --stdio` from desk on build-box". Jumps into a pane and login checks stay on interactive ssh, because they are terminals for the owner, not data links. Cost if wrong: moving jumps onto the service is a second, larger change.
- The iPhone 13 scroll check (spec done-when) runs by hand on a device; CI has no device.
- The build branch is based on #591's branch, so #591 merges first or together with this work.

## Spec check

| Spec line | Task |
|---|---|
| build-box's sessions show, each named build-box | Task 7, Task 10 |
| Same group and order on the desk and the phone | Task 1 (golden), Task 7, Task 9 |
| A chip shows one machine and its limits; All shows both | Task 9, Task 10 |
| A tap on an asking row opens the sheet; on a working row opens the session | Task 10 |
| A build-box session opens, types, scrolls, ◂ goes home | Task 12 |
| build-box off → grey chip and the line | Task 4, Task 7, Task 10 |
| No sidebar, no switcher, no step ball | Task 10 |
| An unlisted id or host → "That session is not on this list" | Task 8, Task 12 |
| 40 sessions scroll with no dropped frames | Calls (device check) |
| Full right swipe holds; Undo | Task 2, Task 8, Task 11 |
| Snooze 15 min holds and comes back | Task 2, Task 11 |
| Kill asks first; Cancel; Kill ends | Task 8, Task 11 |
| One serve link from desk to build-box | Task 6 |
| Anti-goal: different groups or order | Task 1, Task 9 |
| Anti-goal: a tap answers without the question shown | Task 10 |
| Anti-goal: a swipe kills with no confirmation | Task 11 |
| Anti-goal: the phone opens what desk does not list | Task 8 |
| Anti-goal: desk's key reaches the phone | Task 4 (`TestNoKeyMaterialInStatus`), Task 7 |
| Anti-goal: an unreachable machine shows an empty list with no word | Task 7, Task 10 |
| Anti-goal: 40 sessions stutter | Calls (device check) |
| Older desk notice | Task 10 |
| Long press opens | Task 10 |
| Headless head line | Task 10 |
| Direct-pairing notice | Task 13 |
| Reconnect line | Task 12 |
| Relayed notifications, no double push | Task 8, Task 13 |
| The island names and opens the first waiting row of any machine | Task 13b |

## Cold read

Cold read: 2026-12-03, 1 fresh reader. Blocker 1, major 11, nit 5. Fixed 16, contested 0, for the person 1, declined 0. Second read: 14 left (blocker 1, major 9, nit 4). They are not fixed here, because a fix after the second read gets no reader. `build` takes each as a plan change (its section 5), before the task it names:
- Blocker, Tasks 3/7: `TestPhoneGoldenMatchesTheVector` is in `internal/proto` and cannot call the service's list code. The demo.json golden moves to `internal/service`.
- Major, Holds: Undo sends `park:` `off`, not `release:`. The desk turns a phone `on`/`off` into a toggle only when the hold state differs, so the remote's console toggle stays correct.
- Major, Task 1: also move `isStoker`, `teamsOf`, `headOf`, `agentOf`, `spotsOf`, `repoOf` and `chainsOf`, and return the chain index the console draws with. Build home's `Input` from `homeAll` and `m.chains`.
- Major, Task 1: `refresh` applies no view filter. Leave the filters where they are.
- Major, Task 6: keep `openOn`'s remote-home case through the service (open home, show the ticked host first), not a direct dial.
- Major, Task 6: `HostLink` also carries the peer's `Hello`, `Lost`, `Redialing` and `Backoff` for `helloOf`, `refusal` and the mismatch checks.
- Major, Task 3: `PhoneHost` has `HostKeys` and `Host8`, not `Fingerprint`.
- Major, Task 8: acts name a pane; the check maps the pane to the listed `PhoneID` of that host.
- Major, runs: each task's `-run` names every one of its tests.
- Major, snooze: a 30 s timer runs `Expire`, and a lifted hold whose row asks goes through the push path (test in Task 2).
- Nits: the console golden comes from an `internal/app` test on the old code; drop `release-all`; Task 9 deletes Kit files only after Task 10 stops using them (merge the deletes into Task 10); snooze on a held session replaces its end time, and a stoker's hold is refused with "The stoker holds this session".

For the person: the spec ruling says the console "dials none itself". This plan keeps jumps and login checks on interactive ssh (Calls, second item).

## Changes during build

- Task 1, done-when: `grep -n "func (m Model) groupOf" internal/app` cannot be empty. Existing `internal/app` tests call `m.groupOf`, `m.holdOf`, `m.agentOf` and `m.teamsOf`, and they stay unchanged. So `groupOf`, `waitOf`, `holdOf`, `headRow`, `needGroup`, `isStoker`, `teamsOf`, `headOf`, `agentOf` and `repoOf` stay on `Model` as one-line calls into `desklist`, which holds every rule body. The check is now: no rule body is left in `internal/app` (`indexChains`, `addHeads`, `headless`, `groupRanks`, `needOrder`, `together` and `spotsOf` are gone, and `chainAlive` is `desklist.Alive`).
- Task 1, signature: `Build(in Input) ([]Row, Index)`. `Index` is the chain index the console draws with (`Of`, `Need`, `Present`, `Shown`, `Heads`, `Repo`, `Spots`); `Model.chainIx` is a `desklist.Index`. `Row.Key` is `desklist.Key{Host, PID}`. `Input.Hosts[0]` is the machine that builds the list: its rows have `Host == ""`, and `Session.Host` is always the `HostState.Name`.
- Task 1, chain repo label: `Index.Repo` names a chain's repo from `Hosts[0]`'s git report, for every host, as the console did. Nothing in the console reads it today.

- Owner, 2026-12-03, after approval: the Live Activity joins the scope. Added Task 13b and a spec done-when line.
- Task 2, signature: `Store.Expire(now, asks) ([]Hold, error)`. A hold file that will not write keeps the holds and says why, as `Prune` does; the doc shows it under `holds:`.
- Task 2, "until it asks": a hold snoozed on a session that asks now would lift at once. `Expire` lifts an `UntilAsks` hold only on an ask after it saw the session ask nothing since the hold (kept in memory, like `seen`). After a restart, a session that still asks stays held until its next ask.
- Task 2, `snooze:` is one of `yours`, as `park:` is: console only until Task 8 lets the phone send it.
- Task 3, Swift vector reader: `PaneWireTests.testPaneWireMatchesTheGoVector` (MatchbloxKit) reads `testdata/phone/pane.json` and checks its entry count, so it fails from Task 3 until Swift's `PaneOpen` gains `host` and `PaneCode` gains `notlisted`, with the two new entries in its `want`. Done in Task 3's own commit instead (this session, inline), so no commit leaves the Swift test red. `swift` does not run on the Linux build host; CI proves it.
- Task 3, round-trip tests: `TestPhoneStateNamesHostsAndGroups` (phone_test.go) and `TestHostsAndRelayFieldsRoundTrip` (proto_test.go) pin the new keys, and check that an old list, act and hello carry none of them. `TestPhoneGoldenMatchesTheVector` and demo.json are unchanged (they move to `internal/service` in Task 7).
- Task 4, run: `go test -race ./internal/service/ -run 'HostLinks|Blocking|NewHostKey|NamedLikeAFlag|NoKeyMaterial|HelloNamesItsHostKeys'`, so every Task 4 test runs. Added `TestHostLinksRedialFromTheStartAfterALiveLink`, `TestHostLinksFollowTheHostsFile` and `TestTheServiceHelloNamesItsHostKeys`.
- Task 4, names: the why's fix names the service's own host name, "desk" in the tests. A name that is not `remote.ValidHost` gets no link and no row. A failed dial's why never quotes ssh: it maps ssh's known words ("Connection refused", "timed out", …) to fixed text, else "the link ended", so no key, key file or fingerprint reaches a status. The link's hello also sets `Relay`.
- Task 4, `redial:<host>` is one of `yours` (console only); a host not in the hosts file is refused. The hosts file is read again every 2 s, and a kept host keeps its link.
- Task 4, Host8 is `push.Host8` of `/etc/ssh/ssh_host_ed25519_key.pub` (`setup.DefaultHostKey`), the key push tags with. `Service.HostKeyFiles` is the test seam.
- Task 5, run: `go test -race ./internal/service/ -run 'Relay|UnknownHost|WatchOnAHost'`. Added `TestARelayFromAPhoneIsRefused` (a phone's act with `Host` is refused until Task 8) and `TestARelayFromNoConsoleIsRefused`: only an act the desk itself takes as `Console` (a console hello, not in an agent's pane) is relayed, because the link carries it with a console's trust. The desk clears `Host` and `From` before it sends the act on. A host's screens and copies go to the last console that relayed a `watch:` to it (the remote watches one pane per link); a console that leaves stops getting them. An act in flight when the link drops is refused with "<host> is not reachable: the link ended", although the host may have run it.
- Task 6, service: a console whose hello says `List` gets `KindHosts` on each change of a link. A host's `State` goes to a console only when it is new to that console: its history in the first, found and used then and when they change, as a console's own snapshots do. A remote of another version is `blocked` with its `Hello`, not redialed every 250 ms.
- Task 6, relay limits from Task 5: `Act.Viewer`, `Screen.Host`/`Viewer` and `Copy.Host` are new. The desk names each console a viewer; the remote keeps one watch per viewer of a desk's link (`Hello.Relay`), each with its own loop, and each screen names its viewer, so several consoles watch panes on one host (`TestTwoConsolesWatchTwoPanesOnOneHost`). A console's relayed screens and copies go through its own queue of 16, oldest dropped, so a console that stops reading stalls no link and no other console (`TestASlowConsoleStallsNoOther`).
- Task 6, from the Task 5 check: a watch is kept only after the host takes it (`TestARefusedWatchTakesNoStream`); after a relink the desk asks each console's watch again, and a watch the host now refuses ends with a screen that says why (`TestAWatchSurvivesARelink`); a relayed act waits on the console's connection, not the service (`TestALeavingConsoleEndsItsRelayedWait`); a copy goes to each console that watches on that host, named by it (`TestARelayedCopyGoesToTheWatchingConsole`).
- Task 6, from the Task 4 check: a desk's link (`Hello.Relay`) leaves the remote alone, so its stoker rests (`TestADesksLinkLeavesTheMachineAlone`); the demo's hello names no host keys of the machine it runs on (`TestTheDemoHelloNamesNoHostKeys`); `TestHostLinksFollowTheHostsFile` also checks the dropped host's conn closes (it did: the test lacked the check); a lost link's last state and hello stay in `HostLink`, and the console draws that host as lost from its status, not as current rows.
- Task 6, console: the console's peers stay the Shell's hosts (the hosts file, as the service's); `KindHosts` only fills them, and a host the console does not list yet is kept for when it does. `Shell.openOn` opens `""` alone; a console shown first on build-box (this machine hidden, or `matchblox build-box`) has this machine as its hidden home and build-box as its first peer, and its header names build-box as a lone home did. `remote.BlockedWhy`/`BlockedErr` hold the blocked words both sides use, so a blocked row draws today's words. A home loss is every peer's loss too: their acts went through it. A late result of an act lost with its link is dropped (`goneActs`).
- Task 6, tests changed because the console dials no host (each keeps what it asserts about the screen and the acts; acts "on ws" are now acts on the home conn with `Host: ws`, read through `fakeConn.peerView`): `TestPeerLostRedialsOnItsOwn` is `TestPeerLostWaitsForTheServicesRedial` (no closed peer conn, no redial tick; the console sends nothing); `TestMismatchedPeerClosesItsConn` is `TestMismatchedPeerTakesNoActs`; `TestLateMessageOfAnOldPeerConnIsDropped` is gone (no peer conn; the epoch of `TestLostPeerWaitingToDialIsNotSilent` covers late ticks); try-again tests assert `redial:<host>` home; `TestRemovedHostsStaleRedialDialsNothing`, `TestASlowHostNeverStallsTheConsole`, `TestAnUpdatedHostShowsItsNewRelease`, `TestChatWatchesAgainAfterAPeerRedials` and `TestPeerStartWatchesForSilence` feed the service's link in place of a dial; tests that read `opened` expect `""` alone. Three tests asserted that a peer still acts with home lost (`TestCtrlOOnAnotherHostsRowGoesIntoItsPane`, `TestAnswerToAPeerWhileHomeIsDown`, `TestStokerTakeOverRefusedByItsHost`), and `TestHomeLossKeepsThePeersPartOfABatch` (now `TestHomeLossFailsTheWholeBatch`) that a peer's removal outlives it: with one link they now assert the act is refused with its words, and that the batch ends.
- Task 6, from the Task 6 check: a watch's first screen may come before its result, so the desk passes the screens of a watch it asked (the flake of `TestAWatchSurvivesARelink`, `TestAWatchsFirstScreenMayComeBeforeItsResult`); a refused watch leaves the console's own (`TestARefusedWatchTakesNoStream`, rewritten); a watch refused after a relink ends with a screen naming the host (`TestAWatchRefusedAfterARelinkEnds`); a leaving console sends `relay-forget` (`TestALeavingConsoleEndsItsWatchOnTheHost`) and its watch is kept only while its connection lives (`TestAWatchTakenAfterItsConsoleLeftIsKeptByNoOne`); `matchblox ws-1` counts no hidden host (`TestAConsoleOpenedAloneOnAHostCountsNothingHidden`); `TestMismatchedPeerTakesNoActs` sends an act; test hygiene.
- Task 7, run: `go test ./internal/service/ ./internal/proto/ -run 'PhoneList|PhoneHosts|HelloSaysList|PhoneGolden|PhoneVector'`. Added `TestPhoneListCarriesTheSnoozeEnd` (a snoozed hold's `held_until` reaches the row).
- Task 7, the golden (second-read blocker): `TestPhoneGoldenMatchesTheVector` is in `internal/service` (`phonelist_test.go`). It writes demo.json from `testdata/desklist/two-hosts.json` through `phoneStateFor`, with build-box live and fixed fake host keys, when run with `-phone-vector <file>`. demo.json stays a list of `PhoneState`, now of one: desk's list of both machines, with `hosts`. The proto test is `TestPhoneVectorIsWhatProtoWrites`: the vector decodes and writes back byte for byte.
- Task 7, `phoneStateFor(reviews, keys, host8)`: this machine's host keys come from the hello of the same connection, so a snapshot reads no key file. A reaching link keeps its last state; the phone list leaves its rows out all the same. A live link's `Hello` gives `HostKeys`/`Host8`; a lost one's last hello still names them. `chains` are every live machine's, home first; `meters` stay home's, and each host carries its own in `hosts`. A head whose agent is gone has no pane and `headless:true`.
- Task 7, Swift until Tasks 9–10: the fixture's sessions have no said lines, agent, repo or times, so these break on the new demo.json: `PhoneStateTests.testDecodesTheSharedVector` (expects hosts `["desk","build-box"]`, 6 and 3 sessions, `ios-native-list` …); every `CardsTests` test that reads `hosts()` (10) and every `HeadStopsTests` test that reads `vector()` (names and counts of the old cards); `DemoPanesTests.testDemoPanesAnswersTheWire` (the new ids have no pane in `demo-panes.json`); the UI tests that open the demo by its old names (`NeedsYouTests`, "Needs you · 5", `DemoConsoleTests`, `SessionTests`). `DemoPhoneStream` makes one feed, desk, whose rows name build-box. `PhoneStreamTests` still passes. Task 9 rewrites the Kit readers and Task 10 the demo and UI tests against this vector (and `demo-panes.json` keyed by its ids).
- Ruling, the owner, 2026-12-04 (first relayed by a peer session, then confirmed by the owner): one hop. The phone sees the paired machine and the machines in its hosts file, nothing deeper. A desk's link says hello without `List`, so a host sends it no `KindHosts` and its state holds only its own sessions (`TestTwoDesksListingEachOtherShowEachSessionOnce`: desk and laptop, each in the other's hosts file, list each session once).
- Ruling, the owner, 2026-12-04: `TestLateMessageOfAnOldPeerConnIsDropped` goes, with no replacement: the console has no peer conn, and the service's relink tests cover late messages.
- Task 7, from the Task 7 check, a machine listed twice: `HostLinks` never dials a host named `Self` (`TestAHostsFileNamingItselfListsOnce`). A link whose hello names one of this machine's host keys or its Host8 (an ssh alias that reaches back) closes before it sends a hello, and is `blocked` with why "this is desk itself"; it gives no rows and waits for a redial (`TestALinkThatReachesBackToItselfIsDropped`). Test services read no host key file by default (`newTest`): two in one process are two machines.
- Task 7, from the Task 7 check, trusted keys: a remote's hello may claim any key. `HostLinks.Known` (`Service.KnownKeys`; production `remote.KnownKeys`: `ssh -G` names the known_hosts line and files, `ssh-keygen -F <name> -l -f <file>` reads them, revoked and CA lines skipped) gives the keys ssh accepts for the host; the link's hello keeps only the claimed keys in that set, and Host8 only when it is one of theirs (`TestARemoteClaimingAnotherKeyIsNotTrusted`). Nil `Known` trusts no key.
- Task 7, from the Task 7 check: only a live link names `HostKeys`/`Host8` to the phone; a lost or blocked one's last hello no longer does (`TestAStaleLinkSendsNoKeys`, replacing "a lost one's last hello still names them" above). A live link with no state yet is `reachable: false` with why "linking…" (`TestALinkWithNoStateYetSaysLinking`).
- Task 8, run: `go test -race ./internal/service/ ./internal/push/ -run 'Phone|Relayed'` selects every Task 8 test. Added `TestPhoneUnpairedActsOnNoOtherMachine`, `TestRelayedChooseIsCheckedOnTheDesk`, `TestRelayedOpenOnAnOldRemoteSaysUpdate`, `TestRelayedWaitsKeepTheirOwnPace`, `TestRelayedEventPostsItsCollapseID`, `TestRelayedOpenFromAnAgentsPaneIsRefused`, and the push wiring `TestRelayedWaitPushesOnceWithCollapseID` in `internal/service` beside the Sender's own `TestRelayedWaitBuzzesWithTheHostsCollapseID`.
- Task 8, park on/off: the remote's `park:` itself takes `Text` `""` (toggle, a console's z), `on` or `off`, so a phone's hold is one act there, not a desk-side read of the last state and a toggle (no race with a console's z). A link needs the same `proto.Version`, so every remote knows `on`/`off`. The phone's `on`/`off` rule and the desk's checks stay on the desk.
- Task 8, the allow list: a phone's `park:` (`on`/`off`), `snooze:` and `kill:` (`Confirm:"y"`, `Text:"anyway"` as the remote asks) go for a pane whose session's phone id the desk listed on that host in the last 24 h, from a paired device only (`phoneOf`); else "That session is not on this list". On another machine the phone's `pick:` and ticketed `choose:` go the same way. Every other act with a `Host`, and `release:` (Undo is `park:` `off`), stays refused with the phone's words. `release-all` does not exist; the test sends it and it is refused. The ids are kept per host from each phone snapshot the desk sends.
- Task 8, the ticketed `choose:` for a relayed row is sent on as `choose:` with console trust and `Confirm:"y"`, not as `pick:` (`pick:` answers a question tool; `choose:` is what checks the remote's live menu). The desk mints the ticket from a new relay-only act, `menu:<pane>`, which answers the menu's approve and reject picks with no ticket (`Result.Body`); a ticket names its host, so build-box's ticket answers nothing on the desk.
- Task 8, relayed panes: the desk keeps each relayed stream's output in its own ring, numbered as the phone knows it. A phone that drops resumes on the desk; a desk link to build-box that drops resumes on build-box over the next link (`relay:<desk>` names the stream there; the link's hello now names the desk). When build-box cannot resume, its fresh screen goes to the phone as a reset on the same stream. A host that never comes back leaves the phone's stream silent until the phone closes it.
- Task 8, push: `Buzz` gains `name` (the machine) and `via` (the desk's Host8), and `Event.CollapseID` goes to the relay as `collapse_id`; the worker (`worker/push.js`) sends it as `apns-collapse-id` on a device alert only (≤ 64 printable bytes, else 400). Each machine keeps its own 30 s buzz pace. A review's buzz takes `Host8 + pane + "/review"`, so it never hides a wait's.
- Task 8 check fixes, a row's own session: a phone's `park:`, `snooze:` and `kill:` carry the row's phone id in a new `Act.ID` (`id`; Task 11 sends it from the row). The desk acts only while that id was listed in the last 24 h and is the session in the pane now, else "That session ended" (an id never listed, or none: "That session is not on this list"; a listed host whose link is down: "build-box is not reachable now"). The desk then sends the session's `PID`/`Start` with the act, and the machine that acts (desk or build-box) refuses `park:`, `snooze:` and `kill:` with "That session ended" when another agent is in the pane: a desk's view of build-box lags it (`TestAStaleRowKillsNoNewSession`, `TestAStaleRowParksNoNewSession`, `TestALaggingDeskKillsNoNewSession`, `TestARowListedLongAgoActsOnNothing`). A console's acts name no `PID` and keep their own checks. A relayed `pick:` and ticketed `choose:` still name only the pane: the session in it must be one the desk listed, and the ticket names its agent.
- Task 8 check fixes, a lost machine: a host taken out of the hosts file ends each of its phone streams with "build-box is not in this desk's hosts"; a host that becomes blocked ends them with "build-box is not reachable: <the link's why>"; a lost link ends them after `proto.PaneGrace` with no relink, with the same words (`TestARemovedHostEndsItsStreams`, `TestABlockedHostEndsItsStreams`, `TestALostLinkEndsItsStreamsAfterTheGrace`, `TestALinkBackWithinTheGraceKeepsItsStreams`). This replaces "a host that never comes back leaves the phone's stream silent" above. An ended stream counts toward no cap on the desk.
- Task 8 check fixes, the rest: a phone's open on the desk itself of an id never listed is `notlisted`, a listed one that ended is `gone` (`TestPhoneOpensOnlyListedSessionsHere`; `TestOpenUnknownIDSaysGone` is `TestOpenUnknownIDSaysNotListed`, and the tests' `listed` helper notes its sessions as listed). A host with no trusted Host8 buzzes with no collapse id at all (`TestAnUntrustedHostBuzzesWithNoCollapseID`). Added `TestABuildBoxTicketAnswersNothingOnTheDesk`, `TestOnlyADesksLinkReadsAMenu` and `TestALostLinkListsNoSessionsToAct`.
- Task 8, known limit: build-box counts every phone stream a desk opens against one cap of 8, as the device `relay:<desk>`, so two phones paired with one desk share it there.
- Task 9, deletes move to Task 10: the app's home (`NeedsYouModel`, `NeedsYouView`, `PileView`) still uses `Cards`, `Marks`, `Grouping`, `HeadStops` and `PileLayout`, so `Cards.swift`, `HeadStops.swift`, `PileLayout.swift`, their tests and `PhoneLinksTests`' `Cards`/`Marks` uses stay until Task 10 drops their last caller. Task 9's grep done-when moves to Task 10. Until then `CardsTests` and `HeadStopsTests` read the old two-machine vector, frozen as `testdata/phone/cards.json`; Task 10 deletes it with them.
- Task 9, the old desk: `PhoneStream.Event.live` gains `list` (the hello's `list`, `false` when absent), and `DeskList(state:chip:list:)` takes it; `outdated` is `!list`. `testAnOldDeskHasNoList` drives a `PhoneStream` with a hello without `list`. `DeskList` also carries `meters` (the chip's machine's, or under `All` the paired machine's) and `hosts` (the chip's machines, with reach and why) for Task 10's chips and limits line.
- Task 9, demo data: `testdata/desklist/two-hosts.json` gains each session's agent, folder (with a git report, for the repo), said lines and times, each machine's `at` and limits, and a snooze end on `parked`; the console order and its golden are unchanged. demo.json is written from it (`-phone-vector`), and `demo-panes.json` is one computer, desk, with a pane for every listed row by its id (the phone opens each through desk), so `DemoPanesTests` reads the new ids. The demo feed says `list`, and moves snooze ends and each machine's meters to now. The UI tests that open the demo by its old names and ids (`NeedsYouTests`, `SessionTests`, `DemoConsoleTests`, `-demoGone`'s id in `DemoPaneStream`) stay Task 10's.
- Task 10, acts name their machine: an answer from the sheet on a build-box row must reach build-box, not the desk's own pane of the same number. Swift's `PhoneAct` gains `host` (left out of the wire when empty, as Go's `omitempty`), and `NeedsYouModel.send` sets it from the row (`PickMarkTests.testAnActForAnotherMachineNamesIt`). Task 11's swipes send through the same path.
- Task 10, rows route by link: `PhoneLinks.claim` names only the paired computer's own sessions and its `hosts` entry after the pairing; the rows of other machines keep the desk's names. Every row carries the id of the link it came on, and answers and opens go back on it, so `PhoneLinks.link(of:)` is gone (`testTheRowsOfAnotherMachineKeepTheirName`). Two paired desks add their rows to the group of the same name, the first desk's first; Task 13 drops a machine that shows twice.
- Task 10, the demo's question: the demo had no question the sheet can answer (`Allow the edit?` had no options). It gets `Yes` and `No` in `testdata/desklist/two-hosts.json` and `demo.json` (the Go golden and vector tests pass unchanged). The demo moves an answered row to the top of WORKING, as the desk would.
- Task 10, agreed with a peer session: the review cards stay on home as a REVIEW group over the desk's groups, each row opening `ReviewEntry` (the demo has none, so no UI test covers it); and BOX from a session lays home over that session, `‹` going back to it as it was (`Router.box`, `RouterTests.testBoxFromASessionGoesBackToIt`, UI `SessionTests.testBoxFromASessionGoesBackToIt`, replacing `testBoxOpensHome`).
- Task 10, raw console: with no computer names in a header any more, a raw console opens from ⚙ and the computer's row there, or from a row when `Raw console` is on (as a card did). The model drops `toast` with the clears that set it; Task 11 brings its own for Undo.
- Task 10 check, for Task 12: an open can reach the desk before any list has gone to that phone (a notification, the Live Activity, a kept session or a link after the service restarts) and get `notlisted`. Task 12 makes the first open wait for the phone's first list, or retry once on `notlisted`, and shows "That session is not on this list" only after that. Also Task 12: a tap on a `build-box` row that asks nothing opens with its host; the demo hid this because its pane fixture holds every row under desk.
- Task 10 check, for Task 13: when two paired desks both reach `build-box`, its reach comes from the desk whose rows it shows, so a "not reachable" line never sits beside live `build-box` rows.
- Task 10 check, own rows: `PhoneLinks.claim` marks the paired computer's own sessions `own` (not on the wire) before it names them after the pairing. An answer's host (`PhoneSession.answerHost`) and a row's id (`linkKey`) come from that mark, not from `host == label`, so a listed machine named like the pairing stays another machine (`testAMachineNamedLikeThePairingStaysAnotherMachine`).
- Task 10 fixes, for Task 13: when the pairing label equals the name of a machine the desk lists, the chip row shows two chips of that name and one chip matches both. Task 13's one-pairing work keys chips by link and host, not by name.
- Task 11, Undo is `park:` with `off`, not `release:`: the desk's phone allow list refuses `release:` from a phone (Task 8). `testFullSwipeRightHolds` checks Undo sends `park:%3` with `text=off`.
- Task 11, a row act names its row: Swift's `PhoneAct` gains `id` (the row's phone id, left out of the wire when empty, so an answer's body is unchanged), and `PhoneAct.park(_:on:)`, `.snooze(_:_:)` and `.kill(_:)` build the acts the desk takes: `park:<pane>` with `on`/`off`, `snooze:<pane>` with `15m`, `1h` or `asks` (`Snooze`), and `kill:<pane>` with `confirm:"y"` and `text:"anyway"`, sent only from the phone's own confirmation (`PickMarkTests.testARowActCarriesItsIDAndHost`). `NeedsYouModel.send` sets `host` as for an answer, and takes `what` for its refusal words ("the hold was not sent").
- Task 11, one tap cannot both snooze 15 min and offer three ends, because a SwiftUI swipe button runs the same action on a tap and a full swipe. So the left swipe has three buttons, as Mail's Trash, Flag and More: `15 min` at the edge (the full swipe), `Snooze`, which offers 15 min, 1 h and "Until it asks again", and `Kill` innermost (never full). A held row's right swipe is `Let go` (`park:` `off`), as Mail's read toggles. A snooze also shows its line with Undo for 5 s ("Snoozed 15 min · Undo"), except on a row that was held already, where Undo would lift the first hold too. A headless row or one with no pane has no swipes. VoiceOver has Hold (or Let go), Snooze 15 min, Snooze 1 h, Snooze until it asks again and Kill (which still asks) as custom actions; no UI test reads them (XCUITest lists no custom actions).
- Task 11, the demo feed acts as the desk's allow list: a row act needs its `id`, a hold moves the row to the top of HELD, Undo puts it back where it stood, a snooze sets `held_until`, and a kill needs `confirm:"y"` and `anyway`. `-demoActLog` adds `demo-act-last`, every field of the last act, which the swipe tests read.

- Task 12, the cold start: `HostLinkCore` holds every open on a desk whose hello says `list` until that connection's first list, so the desk has listed the id to this phone; an older desk's opens go at the hello as before (`testAnOpenBeforeTheFirstListWaitsForIt`). An open whose tap names no machine (a link, a buzz, the kept place: `SessionTarget.machine` is nil) takes it from that list, so a kept build-box session opens on build-box. The kept place still stores no machine. After a desk restart, build-box's rows are listed only once its link is up, so a kept build-box session opened before that still gets "That session is not on this list"; Try again opens it.
- Task 12, a row's open: `SessionTarget.machine` is the row's `answerHost`; `HostLinkCore.openPane(id:host:cols:rows:)` sends it in the open and in every resume (`testOpenCarriesTheHost`). The session's top bar and its opening and ended lines name build-box; the lines about this phone's link ("Can't reach desk", pairing, the 8-session cap, an old matchblox) name desk (`PaneScreen.via`).
- Task 12, a dropped build-box: the desk sends a phone nothing while it relinks, so the phone reads the drop from the desk's list: while `hosts` says build-box is not reachable, the open build-box session is dimmed under "build-box dropped — reconnecting", with no Try again (Try again redials desk, which did not drop), and it is live again with no tap when the list says reachable (`PaneEvent.machineDropped`/`machineBack`, `PaneScreenTests.testADroppedMachineSaysReconnecting`). A stream the desk ends for its machine (removed, blocked, lost past the grace) shows the desk's own words with Try again, not "ended" (`testAMachineTheDeskLostSaysWhy`).
- Task 12, "This session ended": a session that ends keeps today's behaviour, back to home with "<name> ended on <machine>" (now build-box for its sessions), which names the session; the spec's "This session ended" and ◂ are read as that. `testAnEndedSessionGoesBackWithItsLine` and `testAGoneSessionGoesBackWithItsLine` are unchanged.
- Task 12, the demo: `demo-panes.json` holds desk's panes and build-box's, and `DemoPanes` serves build-box's only to an open that names build-box (an open naming the wrong machine is `notlisted`, as on the desk), so `testRemoteSessionOpensAndGoesBack` exercises the host path (`DemoPanesTests.testTheDemoDeskRelaysBuildBoxsPanes`). Its scroll is a swipe back into the pane's 300 history lines; the match head's wheel is not driven by a UI test. `-demoDropPane`: 3 s after a build-box session opens, the demo desk lists build-box as not reachable, without its rows, for 5 s.
- Task 13, the match: a directly paired computer is one with a desk's machine only when a live desk lists that machine as reachable and its `host_keys` hold the key the phone pinned at pairing (`OnePairing`, Kit). Never a name, and never a Host8 alone (32 bits, and the desk sends it beside the keys anyway). A desk that is not live, an entry not reachable, or one with no keys hides nothing (`OnePairingTests`, hostile first). The demo's computers have no pairing of their own, so each demo feed's key is its state's own entry's.
- Task 13, which computer gives way: only a paired computer that lists no machine of its own is hidden behind a desk, since its rows then lose nothing. Two desks that list each other keep both pairings, and each one's listing of the other goes (`testTwoDesksListingEachOtherKeepBothPairings`).
- Task 13, two desks, one machine: the one that reaches it now shows it, else the first paired. The keys a desk vouched for are kept while it lists the machine by that name, so when desk loses build-box and laptop (or build-box's own pairing) still shows it, desk's "not reachable" line goes (`testTheReachComesFromTheDeskWhoseRowsShow`, `testADeskThatLosesTheMachineGivesItBack`). Kept keys only hide a desk's own entry, never a pairing.
- Task 13, chips: a chip is keyed by its link and its source (the paired computer's own, or a machine its desk lists by name), never by name. `DeskList.Chip` gains `.own`; `.machine(name)` no longer matches the paired computer's own rows (`PhoneLinksTests.testTheRowsOfAnotherMachineKeepTheirName` now asks `.own`). Two shown machines of one name read "build-box via laptop" on the listed one's chip.
- Task 13, ⚙: "build-box now comes through desk" with a "Remove the direct pairing" button, which asks first ("remove" / "keep") and then removes the pairing as a host's remove does. The demo's direct build-box (`-demoDirectBuildBox`, a feed paired before desk) is dropped from the model.
- Task 13, notifications: a relayed buzz's answer and tap go to the desk (`BuzzEvent.target`, its `via`) and the answer names the machine (`BuzzAnswer.requestLine(pick:host:)`; `matchblox push answer` reads `host`, checked by `remote.ValidHost`, and sends it on the choose act: `TestAnswerForARelayedRowNamesItsMachine`). A buzz with `via` but no `name` is not a relay. Home's new-ask banner follows the deduped rows. Not done: a directly paired build-box still buzzes on its own, as it registered; the buzz stops with its pairing, which ⚙ now offers to remove. Turning its buzz off while desk covers it needs a registration with build-box, which runs only at a raw console's open.
- Task 13, the registration: `RegisterRequest` says `reads: ["review"]`, as the hello does, so the host sends this app a review's buzz (`IslandPrefsTests.testTheRequestIsOneLineGoReads`).
- Task 13b, data and routing first: the faces (`SessionsFace`, `IslandWidget`, the lock screen, previews) wait for the owner's OK of the mockup, so the data, the link and the app's routing go in one commit and the faces in a second. Until then the faces draw a build-box top by its number alone, and its tap already goes to build-box.
- Task 13b, the island's list: `push.Island(doc, machines, …)` is `Build`'s usage, stoker and reviews, with the top, `need`, `wait`, `burn` and the lock screen's `needs` from `desklist.Build` over the desk (named `""`) and `Sender.Machines` (`Service.IslandMachines`: live links with a state only, so a machine the desk dials again or that refused it hands in nothing, not even its last state: `TestIslandMachinesAreTheLiveOnes`). A row counts and leads by its own group, not its chain's: a working or cold chain match listed under WAITS FOR YOU with its chain does not wait for you, so the fixture counts 5, not 7. A row leads and is named only with a session id, which its number needs; a row with none still counts. A review that needs the owner still leads, as home's REVIEW group does. Another machine's chain is left off the island: its id would take the name of a desk chain with the same id.
- Task 13b, the fixture: `two-hosts.json` gives desk's api-fix, build-box's question and build-box's api-fix a session id, so they can lead. The goldens are unchanged. The push tests' queue rows gain their pane (`%<id>`), as a hook's rows always have, since the desk's list matches a queue row by its pane; `secretDoc` asks at a drawn menu, since a session the limit stops is QUIET on the list.
- Task 13b, names: `names` (the phone's register reply) names the sessions of every live machine too, so a build-box top has its name (`TestNamesNameTheSessionsOfEveryLiveMachine`). A session that is new since the phone last registered shows by number until the next register, as on the desk.
- Task 13b, the link: `OpenLink` gains `machine` (checked as `remote.ValidHost` is) and `ask`: `matchblox://open?host=<desk>&id=<id>&machine=build-box&ask=1`. `IslandLook.link` sends the top's; a relayed buzz's tap names its machine too (`BuzzPayload.link`). The app opens an asking link's row in home's answer sheet (`NeedsYouModel.row(named:on:)`, `OpenLink.names`), else the session on that machine (`Router.target` carries the machine). Before the first list names the row, an asking link opens the session.
- Task 13 check fixes: `OnePairing` groups the listings whose kept keys meet into one machine before anything else, the reachable listing first, else the first; the machine's keys are all of its listings'. A direct pairing gives way only to a machine whose listing vouches for its key now, and its rows come through the listing that shows the machine, so a desk that lists the machine by part of its keys can no longer leave it shown twice (`testAMachineShowsOnceWhenTwoDesksSharePartOfItsKeys`). The dead `$0.source.link != feed.link` guard is gone. Home's chips and "not reachable" lines move to Kit (`MachineChips`, tested in `MachineChipsTests`): a listing whose keys no desk named says no "not reachable" line beside a reachable chip of its name (`OnePairing.knowsKeys(of:)`). The old-matchblox line skips a hidden direct pairing. `DeskList`'s machine chip never falls back to the desk's own limits. Not proven by a test: the real-host remove from ⚙'s direct block (a UI test pairs only demo hosts) and `NeedsYouModel.meters`.
- Esc at rest (ruling 2026-12-04): a session's Steer is the same ten keys one cell each (`KeyCatalog.sessionSteer`), and its cell is sized so six cells fill the screen (`BeltGeometry(width:layout:inSession:)`), so `◂ ↑ ↓ ⏎ Esc ^C` rest on the screen, each about 58 pt wide at 375 pt and 62 pt at 402 pt, 44 pt tall, and Tab comes one page on. ↑ ↓ ⏎ give up their double width there rather than Esc and ^C going under 44 pt (nine cells would be 37 pt). The console's Steer and Board, and a session's Commands and Mine, keep the home row's seven cells. VoiceOver reads the six left to right, as it reads any belt's keys on the screen. `testSteersEscAndInterruptAreOnePageFromHome` gives way to `testASessionsSteerRestsEscAndInterruptBesideTheHomeRow`; the UI test no longer turns the belt.
- Pairing cross-check (ruling 2026-12-04): a direct pairing gives way only when, on top of the key match, its own live feed lists exactly the sessions (by phone id) that the desk's showing listing lists for that machine. A row with no id proves nothing. While they differ, the direct pairing shows and the desk's rows for that machine are hidden, as for any paired computer that shows by itself, so the machine is never shown twice as live and a desk's made-up rows never replace the real ones (`testADeskListingMadeUpSessionsHidesNoPairing`). Settling: a pairing that shows gives way only on a match, so a session that just started on one side only delays the give-way. A pairing that gave way holds through a difference shorter than `OnePairing.grace` (10 s), then shows. `OnePairing.settles` tells home when to look again, since no feed may change then (`NeedsYouModel.refreshPairing`). Not live: a pairing whose own feed is not live yet stays shown (the safer choice: nothing can check the desk's rows), so at launch build-box may show by its pairing until its feed is live and matches. A pairing that gave way after a match holds while its own feed is down, because the desk is how the phone reaches build-box from afar. A desk that swaps its rows then is caught once the feed is live again.
- Task 13b faces, the owner's design (2026-12-05 ruling in the spec): dots + one limit match on the compact and expanded island, the lock screen, and through the same Live Activity the Watch Smart Stack and CarPlay. Watch complications are out of this work (they need a watch widget target).
- Task 13b faces, the data: `ContentState` gains `dots` (one letter per row of the desk's list, in its order: `w` waits, `b` works, `i` idle or held, `d` finished its turn, `o` a limit stopped it; a review that needs the owner is `w`), at most `MaxDots` (24) with every wait kept, `more` (the rows past them) and `back` (the first stopped session's return). A dot that changes sends at once, as a count does. The largest start body (24 dots, 3 needs and a top on a 63-character machine, 4 accounts) is about 2 KB; the test holds it under 3 KB (`TestTheIslandsLiveActivityStaysWellUnder4KB`). An older desk sends no dots: the phone draws its `wait` and `burn` counts as dots.
- Task 13b faces, decisions: the payload carries no text, so "its question" is the ask's words by kind (`asks you a question`, `asks to run a command`, `finished its turn`, `waits for your review`). Minimal is one dot (the first wait, else the first session), which reads better than today's match at that size; with no session it is grey. The compact island with no session shows the host mark `▰`. The expanded island and the lock screen put the dots (rows of 12) and the match on one row, dots left; the Smart Stack and CarPlay put up to 12 dots in rows of 6 beside a short match. The machine tag shows on a session that needs the owner, not on the working line. "Stopped by a limit" is a session out and none working; with no working account, the match measures every account's 5 h window; "Back at" is the desk's `back`, else the top's return, else the first reset of a window the limit filled, else "Back soon". The Usage face stays for the stoker; its compact left is now the dots. The Watch Smart Stack and CarPlay draw the small Sessions face whatever the face setting. Cut with the old faces: the match as the top session (`IslandLook.match`, `word`, `compact`, `who`, `expandedWho`, `attention`, `rows`, `limitsLine`, `anythingOn`), the counts and host line of the Sessions face, the closed box and the minimal match of `MatchView`.
- Fix (fix/one-list-dupes, merged 2026-12-05): an older remote names no host keys in its hello; the desk then carries the keys its own ssh accepts for that host (known_hosts) and checks them again for being this machine. This changes Task 7's 'only the keys the hello claims' for remotes that claim none. Accepted by the coordinator: known_hosts is already the trust anchor.
- One group, one word (ruling 2026-12-05): `desklist.GroupNames` is `NEEDS YOU · WORKING · QUIET · HELD`, and the console's sidebar groups by it: a sidebar row keeps its own state (`sideState`: its glyph, `✓` or `╵`, and its words), and `sideState.group()` puts DONE and IDLE in QUIET. So a chain with a finished member and a working one now sits in WORKING (desk order), and QUIET orders newest first, as the desk list does. The header's `✓ N done` counts the finished rows in QUIET. The sidebar's own rules for NEEDS YOU (a review, a go, a ship that waits) stay the console's: the desk list does not know them yet.
- Reviews on the phone: the desk's list carries no review rows, so a review row sits right after its session's row in NEEDS YOU, or at the top of NEEDS YOU when its session is not there (it works, or is not listed), in the snapshot's order (`DeskList.needsYou`, Kit). A computer with reviews and no NEEDS YOU group gets one, first. NEEDS YOU's count counts a session once: a review right after its own session adds nothing, as the island counts a reviewed session once. The island's dots are unchanged: a reviewed session's `w` stays at its session's place in the desk's list. The demo gets two reviews with `-demoReview` for the UI test.
- Lag (owner, 2026-12-05), desk side: `stateFor` keeps a hash of the state each console and desk link last got and sends nothing when the next is the same; the parts that go once on a change (history, finds, used folders) go whenever they come. A phone's own snapshots are not deduped on the desk: the phone skips an equal one (below).
- Lag, phone side: a state frame equal to the link's last (after `PhoneLinks.claim`, which is pure) changes nothing; `now` moves only on the 15 s clock, which relative times in whole minutes need; home's lists and sections are worked out once per change of their inputs (chip, the pairing's hidden machines, each link's state, list and reviews) and cached; the pairing is worked out again only when a link's state, reach or list changed, or its grace ran out. An unchanged review snapshot is not stored again. No app unit-test target exists, so the Kit test covers the pure claim the skip rests on, and the UI tests the behaviour.
- One row per session (4c95607e): two paired computers that list each other send the same phone ids under different names, so home keeps one row per phone id across every link: a live link's row first, then the row of the link that runs the session, then the first paired link's; acts go through that row's link and answer host. Rows with no id all show.
- The live link wins (4c95607e): a desk's listing of a session another paired computer runs folds into that computer's chip, and the match holds while the desk lists it, so no "not reachable" line sits beside the computer's own rows. Both pairings stay live.
- Both claims stay (4c95607e): two links that each claim to run one session keep both rows; the plan's one-row rule does not guess between them.
- Bigger match frames (fff85102): the island's limit match is the old MatchView match again (burnt head, charred wood, flame, smoke), so the lock screen, the expanded island and the small layout give it more room than Task 13b's faces planned.
- One client.changed (c05afaac): the phone's send loop keeps the hash of the list it last sent and sends nothing when the next is the same; `stateFor` and the phone share one `client.changed`, not a phone-only copy.
- Grok Build (6c14c8ad, ruling 2026-12-05): Pocket, the console, the docs and the landing name the `cursor` agent Grok Build; ids, file paths, the `cursor_usage` key and Cursor's API names stay. The icon sources are in `ios/AgentIcons-SOURCES.md`.
- Review of #606: the island and a buzz name another machine by its tag (`push.MachineTag`: its trusted Host8, else a keyed hash of its name), never by its hosts-file name; the buzz names it only sealed, and the phone maps tags to names from the register reply's `machines`, which the widget and the notification extension can read where the live desk list is not at hand.
