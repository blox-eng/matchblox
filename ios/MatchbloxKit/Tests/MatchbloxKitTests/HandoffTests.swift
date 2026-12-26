import XCTest
import MatchbloxKit

final class HandoffTests: XCTestCase {
    private let utc = TimeZone(identifier: "UTC")!

    private func at(_ text: String) -> Date {
        ISO8601DateFormatter().date(from: text)!
    }

    /// A Tuesday morning.
    private var now: Date { at("2026-12-22T09:00:00Z") }
    private var monday: Date { at("2026-12-21T20:37:00Z") }
    private var thursday: Date { at("2026-12-24T16:00:00Z") }
    private var sunday: Date { at("2026-12-27T22:00:00Z") }

    private func decode<T: Decodable>(_: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    private func object(_ value: some Encodable) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(value)) as? [String: Any])
    }

    // MARK: the wire

    /// The answer to `full`, as `TestFullDestinationsNameEveryAccount` reads it in
    /// internal/service/destinations_test.go.
    func testFullDestinationsDecode() throws {
        let json = #"{"pane":"%1","choices":["#
            + #"{"agent":"claude","account":"personal","login":"alice@home.example","meters":["#
            + #"{"account":"personal","window":"5h","percent":3},"#
            + #"{"account":"personal","window":"wk","percent":11,"resets":"2026-12-27T22:00:00Z"}],"#
            + #""as_of":"2026-12-21T20:37:00Z","keeps":true,"most":true},"#
            + #"{"agent":"claude","account":"client","login":"alice@work.example","keeps":true,"#
            + #""no":"Same login as work. The limits are the same."},"#
            + #"{"agent":"codex","account":"side","no":"Not signed in.","fix":"Sign in: Machine › Accounts."},"#
            + #"{"agent":"cursor-agent","account":"default"}],"#
            + #""now":{"agent":"claude","account":"work","login":"alice@work.example","meters":["#
            + #"{"account":"work","window":"wk","percent":84,"resets":"2026-12-27T22:00:00Z","out":"2026-12-24T16:00:00Z"}]},"#
            + #""state":"works"}"#
        let got = try decode(ChatDestinations.self, json)

        XCTAssertTrue(got.isFull)
        XCTAssertEqual(got.state, "works")
        XCTAssertEqual(got.now, ChatDestination(
            agent: "claude", account: "work", login: "alice@work.example",
            meters: [PhoneMeter(account: "work", window: "wk", percent: 84, resets: sunday, out: thursday)]
        ))
        XCTAssertEqual(got.choices, [
            ChatDestination(
                agent: "claude", account: "personal", login: "alice@home.example",
                meters: [
                    PhoneMeter(account: "personal", window: "5h", percent: 3),
                    PhoneMeter(account: "personal", window: "wk", percent: 11, resets: sunday)
                ],
                asOf: monday, keeps: true, most: true
            ),
            ChatDestination(agent: "claude", account: "client", login: "alice@work.example", keeps: true,
                            no: "Same login as work. The limits are the same."),
            ChatDestination(agent: "codex", account: "side", no: "Not signed in.", fix: "Sign in: Machine › Accounts."),
            ChatDestination(agent: "cursor-agent", account: "default")
        ])
    }

    /// An older host names an agent and an account, and no `now`.
    func testDestinationsOfAnOldHostDecode() throws {
        let got = try decode(ChatDestinations.self, #"{"pane":"%1","choices":[{"agent":"codex","account":"work"}]}"#)

        XCTAssertFalse(got.isFull)
        XCTAssertNil(got.now)
        XCTAssertEqual(got.state, "")
        XCTAssertEqual(got.choices, [ChatDestination(agent: "codex", account: "work")])
        XCTAssertEqual(got.choices.first?.login, "")
        XCTAssertEqual(got.choices.first?.meters, [])
        XCTAssertNil(got.choices.first?.asOf)
    }

    func testAMeterDecodesOut() throws {
        let json = #"{"account":"work","window":"wk","percent":84,"resets":"2026-12-27T22:00:00Z","out":"2026-12-24T16:00:00Z"}"#
        let meter = try decode(PhoneMeter.self, json)

        XCTAssertEqual(meter, PhoneMeter(account: "work", window: "wk", percent: 84, resets: sunday, out: thursday))
        XCTAssertEqual(meter.out, thursday)
        XCTAssertEqual(try object(meter)["out"] as? String, "2026-12-24T16:00:00Z")

        let lasts = try decode(PhoneMeter.self, #"{"account":"work","window":"wk","percent":20}"#)
        XCTAssertNil(lasts.out)
        XCTAssertNil(try object(lasts)["out"])
    }

    /// The row of a pane in a hand off carries the record, under the record's id.
    func testARowDecodesItsHandoff() throws {
        let json = #"{"id":"0a1b2c3d4e5f","pane":"%1","name":"hearth-api","agent":"codex","host":"ws-1","word":"hands off","#
            + #""handoff":{"id":"0a1b2c3d4e5f","pane":"%1","name":"hearth-api","#
            + #""from":{"agent":"claude","account":"work"},"to":{"agent":"codex","account":"work"},"#
            + #""kind":"agent","step":3,"err":"Codex did not start.","lines":["codex: not signed in. Run codex login."],"#
            + #""at":"2026-12-22T09:00:00Z"}}"#
        let row = try decode(PhoneSession.self, json)

        let record = HandoffRecord(
            id: "0a1b2c3d4e5f", pane: "%1", name: "hearth-api",
            from: HandoffEnd(agent: "claude", account: "work"), to: HandoffEnd(agent: "codex", account: "work"),
            kind: "agent", step: 3, err: "Codex did not start.", lines: ["codex: not signed in. Run codex login."], at: now
        )
        XCTAssertEqual(row.handoff, record)
        XCTAssertTrue(row.holdsNoAgent)
        XCTAssertEqual(try JSONDecoder().decode(PhoneSession.self, from: JSONEncoder().encode(row)), row)

        let moved = try decode(HandoffRecord.self, #"{"id":"0a1b2c3d4e5f","pane":"%1","name":"hearth-api","#
            + #""from":{"agent":"claude","account":"work"},"to":{"agent":"claude","account":"personal"},"#
            + #""kind":"account","step":3,"err":"the copy failed","back":true,"at":"2026-12-22T09:00:00Z"}"#)
        XCTAssertTrue(moved.back)
        XCTAssertEqual(moved.kind, HandoffRecord.accountKind)
        XCTAssertEqual(moved.lines, [])

        let plain = try decode(PhoneSession.self, #"{"id":"a1b2c3d4e5f6","pane":"%2","name":"flint-auth","host":"ws-1","word":"idle"}"#)
        XCTAssertNil(plain.handoff)
        XCTAssertFalse(plain.holdsNoAgent)
        XCTAssertNil(try object(plain)["handoff"])
    }

    /// The hand off of before the sheet holds the agent and the account, whatever else the
    /// choice holds: an older host reads it.
    func testAnOldHandOffStillSendsAgentAndAccountOnly() throws {
        let choice = ChatDestination(
            agent: "codex", account: "work", login: "alice@work.example",
            meters: [PhoneMeter(account: "work", window: "wk", percent: 0)], asOf: monday, keeps: false, most: false
        )
        let old = try XCTUnwrap(try object(ChatHandoff(to: choice)) as? [String: String])
        XCTAssertEqual(old, ["agent": "codex", "account": "work"])

        let new = try XCTUnwrap(try object(ChatHandoff(to: choice, note: "Start with the lint failure.", when: ChatHandoff.after)) as? [String: String])
        XCTAssertEqual(new, ["agent": "codex", "account": "work", "note": "Start with the lint failure.", "when": "after"])

        let fromOldHost = try decode(ChatDestination.self, #"{"agent":"codex","account":"work"}"#)
        XCTAssertEqual(Set(try object(fromOldHost).keys), ["agent", "account"])
    }

    // MARK: the sheet

    private func full(state: String = "rests", out: Date? = nil) -> ChatDestinations {
        ChatDestinations(
            pane: "%1",
            choices: [
                ChatDestination(
                    agent: "claude", account: "personal", login: "alice@home.example",
                    meters: [
                        PhoneMeter(account: "personal", window: "5h", percent: 3),
                        PhoneMeter(account: "personal", window: "wk", percent: 11, resets: sunday)
                    ],
                    asOf: monday, keeps: true, most: true
                ),
                ChatDestination(agent: "claude", account: "client", login: "alice@work.example", keeps: true,
                                no: "Same login as work. The limits are the same."),
                ChatDestination(agent: "codex", account: "work", login: "alice@work.example",
                                meters: [PhoneMeter(account: "work", window: "wk", percent: 0)]),
                ChatDestination(agent: "cursor-agent", account: "default"),
                ChatDestination(agent: "codex", account: "side", no: "Not signed in.", fix: "Sign in: Machine › Accounts.")
            ],
            now: ChatDestination(
                agent: "claude", account: "work", login: "alice@work.example",
                meters: [
                    PhoneMeter(account: "work", window: "5h", percent: 25),
                    PhoneMeter(account: "work", window: "wk", percent: 84, resets: sunday, out: out)
                ]
            ),
            state: state
        )
    }

    private func sheet(_ destinations: ChatDestinations) -> HandoffSheetModel {
        HandoffSheetModel(destinations, session: "hearth-api", host: "ws-1", now: now, zone: utc)
    }

    private func row(_ model: HandoffSheetModel, _ title: String) throws -> HandoffSheetModel.Row {
        try XCTUnwrap(model.choices.first { $0.title == title }, title)
    }

    /// The sheet with the row of `title` picked.
    private func picked(_ title: String, state: String = "rests") throws -> HandoffSheetModel {
        var model = sheet(full(state: state))
        let choice = try row(model, title)
        model.pick(choice)
        return model
    }

    func testTheSheetGroupsTheChoices() throws {
        let model = sheet(full())

        XCTAssertEqual(model.title, "Hand off hearth-api")
        XCTAssertFalse(model.isOldHost)
        XCTAssertNil(model.updateLine)
        XCTAssertEqual(model.nowRow?.title, "Claude Code · work")
        XCTAssertEqual(model.nowRow?.login, "alice@work.example")
        XCTAssertEqual(model.groups.map(\.line), [
            "Claude Code on another account · keeps the conversation",
            "Another agent · starts from the task record"
        ])
        XCTAssertEqual(model.groups.first?.rows.map(\.title), ["Claude Code · personal", "Claude Code · client"])
        XCTAssertEqual(model.groups.last?.rows.map(\.title), ["Codex · work", "Grok Build · default", "Codex · side"])
        XCTAssertEqual(model.choices.count, 5)

        let fromCodex = ChatDestinations(
            pane: "%3", choices: [ChatDestination(agent: "claude", account: "work")],
            now: ChatDestination(agent: "codex", account: "default"), state: "rests"
        )
        XCTAssertEqual(sheet(fromCodex).groups.map(\.line), ["Another agent · starts from the task record"])
    }

    func testARowThatCannotHelpTakesNoPick() throws {
        var model = sheet(full())
        let same = try row(model, "Claude Code · client")
        let signedOut = try row(model, "Codex · side")

        XCTAssertFalse(same.canPick)
        XCTAssertEqual(same.reason, "Same login as work. The limits are the same.")
        XCTAssertFalse(signedOut.canPick)
        XCTAssertEqual(signedOut.no, "Not signed in.")
        XCTAssertEqual(signedOut.fix, "Sign in: Machine › Accounts.")
        XCTAssertEqual(signedOut.reason, "Not signed in. Sign in: Machine › Accounts.")
        XCTAssertNil(signedOut.room)

        model.pick(same)
        XCTAssertNil(model.picked)
        XCTAssertNil(model.button)
        XCTAssertNil(model.start)
        XCTAssertEqual(model.steps, [])

        let open = try row(model, "Codex · work")
        XCTAssertTrue(open.canPick)
        XCTAssertNil(open.reason)
        model.pick(open)
        XCTAssertEqual(model.picked, open.destination)
        model.pick(signedOut)
        XCTAssertEqual(model.picked, open.destination, "the pick stays")
    }

    func testTheLimitsLineReads() throws {
        let model = sheet(full())

        XCTAssertEqual(model.nowRow?.limits, "5h 25% · week 84%")
        XCTAssertEqual(model.nowRow?.percent, 84)

        let stale = try row(model, "Claude Code · personal")
        XCTAssertEqual(stale.limits, "5h 3% · week 11% · as of Mon 20:37")
        XCTAssertEqual(stale.percent, 11)
        XCTAssertEqual(stale.login, "alice@home.example")

        let notRead = try row(model, "Grok Build · default")
        XCTAssertEqual(notRead.limits, "Limits not read")
        XCTAssertNil(notRead.percent)
        XCTAssertNil(notRead.login)

        let oneWindow = sheet(ChatDestinations(
            pane: "%1",
            choices: [ChatDestination(agent: "codex", account: "work", meters: [PhoneMeter(account: "work", window: "5h", percent: 41.6)])],
            now: ChatDestination(agent: "claude", account: "work"), state: "rests"
        ))
        XCTAssertEqual(oneWindow.choices.first?.limits, "5h 42%")
        XCTAssertEqual(oneWindow.choices.first?.percent, 41.6)
    }

    func testNowSaysWhenItRunsOut() {
        XCTAssertEqual(sheet(full(out: thursday)).runsOut, "runs out Thu ~16:00")
        XCTAssertNil(sheet(full()).runsOut)
    }

    func testTheStepsFollowThePick() throws {
        let agent = try picked("Codex · work")
        XCTAssertEqual(agent.steps, [
            "hearth-api writes its task record.",
            "Claude Code stops. The pane and the branch stay.",
            "Codex starts on work and reads the record."
        ])
        XCTAssertEqual(agent.room, "Codex · work has its whole week left.")

        let move = try picked("Claude Code · personal")
        XCTAssertEqual(move.steps, [
            "Claude Code stops on work.",
            "The conversation is copied to personal.",
            "Claude Code goes on there. Nothing is lost."
        ])
        XCTAssertEqual(move.room, "personal has 89% of its week left. It resets Sun 22:00.")

        XCTAssertEqual(sheet(full()).steps, [], "no pick")
        XCTAssertNil(sheet(full()).room)
    }

    func testTheButtonNamesThePick() throws {
        XCTAssertNil(sheet(full()).button, "no pick: the button is off")
        XCTAssertNil(sheet(full()).start)

        let agent = try picked("Codex · work")
        XCTAssertEqual(agent.button, "Hand off to Codex · work")
        XCTAssertEqual(agent.start?.destination.agent, "codex")
        XCTAssertEqual(agent.start?.destination.account, "work")
        XCTAssertEqual(agent.start?.when, "after")

        let move = try picked("Claude Code · personal")
        XCTAssertEqual(move.button, "Continue on personal")
        XCTAssertEqual(move.start?.destination.account, "personal")
    }

    func testWhileItWorksTheSheetAsksWhen() throws {
        XCTAssertFalse(sheet(full()).asksWhen, "a session that rests")

        var model = try picked("Codex · work", state: "works")
        XCTAssertTrue(model.asksWhen)
        XCTAssertEqual(model.when, "after")
        XCTAssertEqual(HandoffSheetModel.whenTitle(model.when), "After this turn")
        XCTAssertEqual(model.button, "Hand off after this turn")
        XCTAssertEqual(model.steps.first, "When the turn ends, hearth-api writes its task record.")
        XCTAssertEqual(model.start?.when, "after")

        model.when = ChatHandoff.now
        XCTAssertEqual(HandoffSheetModel.whenTitle(model.when), "Now")
        XCTAssertEqual(model.button, "Hand off to Codex · work")
        XCTAssertEqual(model.steps.first, "Claude Code stops in the middle of its turn. It writes no new task record.")
        XCTAssertEqual(model.start?.when, "now")

        var move = try picked("Claude Code · personal", state: "works")
        XCTAssertEqual(move.button, "Continue on personal")
        move.when = ChatHandoff.now
        XCTAssertEqual(move.start?.when, "now")
    }

    func testWhileItAsksTheButtonShowsTheQuestion() throws {
        let model = try picked("Codex · work", state: "asks")

        XCTAssertTrue(model.showsQuestion)
        XCTAssertEqual(model.button, "Show the question")
        XCTAssertNil(model.start, "no hand off starts")
        XCTAssertEqual(model.steps, [])
        XCTAssertFalse(model.offersNote)
        XCTAssertFalse(model.asksWhen)
        XCTAssertEqual(model.asksLines, ["hearth-api asks you a question.", "Answer it first: a hand off would lose it."])

        XCTAssertEqual(sheet(full(state: "asks")).button, "Show the question", "with no pick too")
        XCTAssertEqual(sheet(full()).asksLines, [])
    }

    func testANoteIsForAnotherAgentOnly() throws {
        var agent = try picked("Codex · work")
        XCTAssertTrue(agent.offersNote)
        XCTAssertEqual(agent.noteLabel, "Add for Codex (optional)")
        XCTAssertEqual(agent.noteLeft, 333)

        agent.note = "  Start with the lint failure. "
        XCTAssertEqual(agent.noteLeft, 333 - 28)
        XCTAssertTrue(agent.noteFits)
        XCTAssertEqual(agent.start?.note, "Start with the lint failure.")

        agent.note = String(repeating: "a", count: 333)
        XCTAssertEqual(agent.noteLeft, 0)
        XCTAssertNotNil(agent.start)

        agent.note = String(repeating: "a", count: 334)
        XCTAssertEqual(agent.noteLeft, -1)
        XCTAssertFalse(agent.noteFits)
        XCTAssertNil(agent.start, "the host refuses a longer note")

        agent.note = "one line\nand a second"
        XCTAssertFalse(agent.noteFits)
        XCTAssertNil(agent.start)

        var move = try picked("Claude Code · personal")
        move.note = String(repeating: "a", count: 334)
        XCTAssertFalse(move.offersNote)
        XCTAssertNil(move.noteLabel)
        XCTAssertEqual(move.start?.note, "", "a move takes no note")

        XCTAssertFalse(sheet(full()).offersNote, "no pick")
    }

    func testAnOldHostShowsTheOldPicker() throws {
        var model = sheet(ChatDestinations(pane: "%1", choices: [
            ChatDestination(agent: "codex", account: "work"),
            ChatDestination(agent: "opencode", account: "default")
        ]))

        XCTAssertTrue(model.isOldHost)
        XCTAssertEqual(model.updateLine, "Update matchblox on ws-1 to see accounts and limits.")
        XCTAssertNil(model.nowRow)
        XCTAssertNil(model.runsOut)
        XCTAssertEqual(model.groups, [])
        XCTAssertEqual(model.choices.map(\.title), ["Codex · work", "OpenCode · default"])
        XCTAssertFalse(model.asksWhen)
        XCTAssertFalse(model.showsQuestion)

        let choice = try row(model, "Codex · work")
        model.pick(choice)
        XCTAssertEqual(model.button, "Hand off to Codex · work")
        XCTAssertEqual(model.steps, [])
        XCTAssertFalse(model.offersNote)
        XCTAssertEqual(model.start?.destination, ChatDestination(agent: "codex", account: "work"))
        XCTAssertEqual(model.start?.note, "")
        XCTAssertEqual(model.start?.when, "", "the hand off of before: no note and no time")
    }

    // MARK: the cards

    private func record(
        kind: String = "agent", to: HandoffEnd = HandoffEnd(agent: "codex", account: "work"), step: Int,
        err: String = "", lines: [String] = [], back: Bool = false
    ) -> HandoffRecord {
        HandoffRecord(
            id: "0a1b2c3d4e5f", pane: "%1", name: "hearth-api", from: HandoffEnd(agent: "claude", account: "work"), to: to,
            kind: kind, step: step, err: err, lines: lines, back: back, at: now
        )
    }

    func testTheCardShowsTheStepThatRuns() {
        let card = HandoffCardModel(record(step: 2), agentRuns: false)
        XCTAssertEqual(card.title, "Handing off to Codex · work")
        XCTAssertNil(card.sign)
        XCTAssertFalse(card.failed)
        XCTAssertFalse(card.waits)
        XCTAssertEqual(card.steps.map(\.text), ["hearth-api writes its task record", "Claude Code stops…", "Codex starts on work"])
        XCTAssertEqual(card.steps.map(\.state), [.done, .now, .toDo])
        XCTAssertEqual(card.steps.map(\.sign), ["✓", "✦", "·"])
        XCTAssertEqual(card.inputLine, "Codex starts…")
        XCTAssertEqual(card.buttons, [])
        XCTAssertNil(card.says)

        let first = HandoffCardModel(record(step: 1), agentRuns: true)
        XCTAssertEqual(first.steps.map(\.sign), ["✦", "·", "·"])
        XCTAssertEqual(first.buttons.map(\.title), ["Hand off now"])
        XCTAssertEqual(first.buttons.map(\.act), [.now])

        let waits = HandoffCardModel(record(step: 0), agentRuns: true)
        XCTAssertTrue(waits.waits)
        XCTAssertEqual(HandoffCardModel.waitLine, "after this turn")
        XCTAssertEqual(waits.steps.map(\.state), [.toDo, .toDo, .toDo])
        XCTAssertEqual(waits.steps.map(\.text), ["hearth-api writes its task record", "Claude Code stops", "Codex starts on work"])
        XCTAssertEqual(waits.buttons.map(\.title), ["Do not hand off"])
        XCTAssertEqual(waits.buttons.map(\.act), [.drop])
        XCTAssertNil(waits.inputLine, "the old agent still takes a message")

        let personal = HandoffEnd(agent: "claude", account: "personal")
        let move = HandoffCardModel(record(kind: "account", to: personal, step: 1), agentRuns: true)
        XCTAssertEqual(move.title, "Handing off to Claude Code · personal")
        XCTAssertEqual(move.steps.map(\.text), ["Claude Code stops on work…", "The conversation goes to personal", "Claude Code starts on personal"])
        XCTAssertEqual(move.buttons, [])

        let arrived = at("2026-12-22T14:02:00Z")
        XCTAssertEqual(HandoffCardModel.arrival(record(step: 3), at: arrived, zone: utc), "Claude Code · work → Codex · work · 14:02")
    }

    func testAFailedStartOffersTheOldAgentAgain() {
        let failed = record(step: 3, err: "Codex did not start.", lines: ["codex: not signed in. Run codex login."])
        let card = HandoffCardModel(failed, agentRuns: false)

        XCTAssertTrue(card.failed)
        XCTAssertEqual(card.sign, "✗")
        XCTAssertEqual(card.title, "Codex did not start")
        XCTAssertEqual(card.err, "Codex did not start.")
        XCTAssertEqual(card.lines, ["codex: not signed in. Run codex login."])
        XCTAssertTrue(card.noAgentRuns)
        XCTAssertEqual(card.says, "hearth-api runs no agent now. The conversation and the task record are kept.")
        XCTAssertEqual(card.buttons.map(\.title), ["Start Claude Code again", "Open terminal"])
        XCTAssertEqual(card.buttons.map(\.act), [.restart, .terminal], "the host reads no choices for a pane with no agent")
        XCTAssertEqual(card.inputLine, "No agent runs")
        XCTAssertEqual(card.steps.map(\.text).last, "Codex starts on work", "a failed step does not run")

        let row = PhoneSession(id: "0a1b2c3d4e5f", pane: "%1", name: "hearth-api", agent: "codex", host: "ws-1", word: "hands off",
                               handoff: failed)
        XCTAssertEqual(HandoffCardModel(session: row), card)
        XCTAssertNil(HandoffCardModel(session: PhoneSession(pane: "%2", name: "flint-auth", host: "ws-1", word: "idle")))

        let refused = HandoffCardModel(record(step: 1, err: "This phone is not paired."), agentRuns: true)
        XCTAssertFalse(refused.noAgentRuns)
        XCTAssertEqual(refused.says, "Claude Code runs as before.")
        XCTAssertEqual(refused.buttons.map(\.act), [.retry, .terminal])
    }

    func testAMoveThatWentBackSaysSo() {
        let personal = HandoffEnd(agent: "claude", account: "personal")
        let card = HandoffCardModel(record(kind: "account", to: personal, step: 3, err: "the copy failed", back: true), agentRuns: true)

        XCTAssertTrue(card.failed)
        XCTAssertEqual(card.sign, "✗")
        XCTAssertEqual(card.err, "the copy failed")
        XCTAssertEqual(card.says, "It went back to work.")
        XCTAssertFalse(card.noAgentRuns)
        XCTAssertEqual(card.buttons.map(\.title), ["Try personal again", "Open terminal"])
        XCTAssertEqual(card.buttons.map(\.act), [.retry, .terminal])
        XCTAssertNil(card.inputLine)

        let gone = HandoffCardModel(record(kind: "account", to: personal, step: 3, err: "Claude Code did not start."), agentRuns: false)
        XCTAssertEqual(gone.says, "hearth-api runs no agent now. The conversation is kept.")
        XCTAssertEqual(gone.buttons.map(\.title), ["Start Claude Code again", "Open terminal"])

        let died = HandoffCardModel(record(kind: "account", to: personal, step: 3, err: "the copy failed", back: true), agentRuns: false)
        XCTAssertTrue(died.noAgentRuns, "the old agent ended after the move went back")
        XCTAssertEqual(died.buttons.map(\.act), [.restart, .terminal])
        XCTAssertEqual(died.inputLine, "No agent runs")
    }

    func testTheLimitCardShowsOnceForAForecast() throws {
        XCTAssertNil(LimitCardModel(full(), now: now, zone: utc), "the week lasts: no card")

        let card = try XCTUnwrap(LimitCardModel(full(out: thursday), now: now, zone: utc))
        XCTAssertEqual(card.sign, "!")
        XCTAssertEqual(card.title, "work runs out Thu ~16:00")
        XCTAssertEqual(card.detail, "The week on work is at 84%. personal has 89% left and keeps this conversation.")
        XCTAssertEqual(card.most?.account, "personal")
        XCTAssertEqual(card.button, "Continue on personal")
        XCTAssertEqual(LimitCardModel.otherChoices, "Other choices")
        XCTAssertEqual(LimitCardModel.notNow, "Not now")

        XCTAssertEqual(card.hides, sunday, "Not now keeps the week, not the forecast")
        XCTAssertNil(LimitCardModel(full(out: thursday), hidden: card.hides, now: now, zone: utc), "Not now hides this week")
        let later = at("2026-12-25T09:00:00Z")
        XCTAssertNil(LimitCardModel(full(out: later), hidden: card.hides, now: now, zone: utc), "a new forecast of the same week stays hidden")
        XCTAssertNil(LimitCardModel(full(out: now), hidden: card.hides, now: now, zone: utc), "at 100% the forecast is the reading's time")
        let lastWeek = at("2026-12-20T00:00:00Z")
        let again = try XCTUnwrap(LimitCardModel(full(out: later), hidden: lastWeek, now: now, zone: utc), "a new week shows again")
        XCTAssertEqual(again.title, "work runs out Fri ~09:00")

        let alone = ChatDestinations(
            pane: "%1", choices: [ChatDestination(agent: "codex", account: "work")],
            now: ChatDestination(agent: "claude", account: "work",
                                 meters: [PhoneMeter(account: "work", window: "wk", percent: 84, resets: sunday, out: thursday)]),
            state: "rests"
        )
        let other = try XCTUnwrap(LimitCardModel(alone, now: now, zone: utc))
        XCTAssertNil(other.most)
        XCTAssertNil(other.button, "only Other choices")
        XCTAssertEqual(other.detail, "The week on work is at 84%.")
    }
}
