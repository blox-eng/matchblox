import XCTest
import MatchbloxKit

final class PhoneStateTests: XCTestCase {
    private func at(_ s: String) -> Date {
        ISO8601DateFormatter().date(from: s)!
    }

    func testDecodesTheSharedVector() throws {
        let states = try PhoneState.decodeList(testdata("phone/demo.json"))
        XCTAssertEqual(states.map(\.host), ["desk"])
        let desk = states[0]
        XCTAssertEqual(desk.at, at("2026-12-03T10:30:00Z"))
        XCTAssertEqual(desk.sessions.count, 17)
        XCTAssertEqual(Set(desk.sessions.map(\.host)), ["desk", "build-box"])

        let first = desk.sessions[0]
        XCTAssertEqual(first.id, "a3c65041dd67")
        XCTAssertEqual(first.name, "api-fix")
        XCTAssertEqual(first.pane, "%1")
        XCTAssertEqual(first.agent, "claude")
        XCTAssertEqual(first.host, "desk")
        XCTAssertEqual(first.repo, "billing")
        XCTAssertEqual(first.word, "idle")
        XCTAssertTrue(first.permits)
        XCTAssertEqual(first.said, ["The migration adds two columns to invoices.", "Run the migrations on the test database?"])
        XCTAssertEqual(first.turnEnd, at("2026-12-03T10:29:00Z"))
        XCTAssertEqual(first.group, "NEEDS YOU")
        XCTAssertTrue(first.asks)
        XCTAssertFalse(first.headless)
        XCTAssertNil(first.heldUntil)

        let question = try XCTUnwrap(desk.sessions.first { $0.host == "build-box" && $0.name == "question" })
        XCTAssertEqual(question.ask?.id, "t1")
        XCTAssertEqual(question.ask?.questions.first?.question, "Allow the edit?")
        XCTAssertTrue(question.asks)

        let docs = try XCTUnwrap(desk.sessions.first { $0.name == "docs" })
        XCTAssertEqual(docs.group, "NEEDS YOU")
        XCTAssertFalse(docs.asks, "a turn that ended asks nothing")

        let stoker = try XCTUnwrap(desk.sessions.first { $0.headless })
        XCTAssertEqual(stoker.host, "build-box")
        XCTAssertEqual(stoker.pane, "")
        XCTAssertEqual(stoker.group, "WORKING")

        let parked = try XCTUnwrap(desk.sessions.last)
        XCTAssertEqual(parked.word, "held")
        XCTAssertEqual(parked.group, "HELD")
        XCTAssertEqual(parked.heldUntil, at("2026-12-03T11:30:00Z"))

        XCTAssertEqual(desk.chains.map(\.name), ["chain-a", "chain-x"])
        XCTAssertEqual(desk.meters.map(\.account), ["Max", "Max"])
        XCTAssertEqual(desk.meters.first?.percent, 42)

        XCTAssertEqual(desk.hosts.map(\.name), ["desk", "build-box"])
        let buildBox = desk.hosts[1]
        XCTAssertEqual(buildBox.hostKeys, ["SHA256:YnVpbGQtYm94IGVkMjU1MTkgaG9zdCBrZXkgZmFrZQ"])
        XCTAssertEqual(buildBox.host8, "b0c1d2e3")
        XCTAssertTrue(buildBox.reachable)
        XCTAssertEqual(buildBox.why, "")
        XCTAssertEqual(buildBox.meters.map(\.percent), [63, 30])
        XCTAssertEqual(desk.hosts[0].meters, desk.meters)
    }

    /// An older desk sends none of the list's fields: each reads as empty.
    func testAnOldStateReadsWithoutTheListsFields() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a3c65041dd67","pane":"%1","name":"api-fix","host":"desk","word":"idle","busy":false}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertTrue(state.hosts.isEmpty)
        let row = try XCTUnwrap(state.sessions.first)
        XCTAssertEqual(row.group, "")
        XCTAssertFalse(row.asks)
        XCTAssertFalse(row.headless)
        XCTAssertNil(row.heldUntil)
    }

    /// The desk names each session's view: chat or terminal, and none for an agent with no chat.
    func testASessionCarriesTheDesksView() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a","pane":"%1","name":"api-fix","host":"desk","word":"idle","view":"terminal"},{"id":"b","pane":"%2","name":"docs","host":"desk","word":"idle"}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertEqual(state.sessions.map(\.view), ["terminal", ""])
        let again = try PhoneState.decode(JSONEncoder().encode(state))
        XCTAssertEqual(again.sessions.map(\.view), ["terminal", ""])
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(state.sessions[1])) as? [String: Any]
        XCTAssertNil(plain?["view"])
    }

    /// The desk names what the agent asks now, with every key of `said.Prompt` and
    /// `said.Question` as Go writes them. A session that asks nothing has none.
    func testASessionCarriesItsPrompt() throws {
        let json = #"""
        {"host":"desk","sessions":[
          {"id":"a","pane":"%1","name":"api-fix","host":"desk","word":"idle","prompt":{"kind":"plan","tool":"Bash","detail":"go test ./...","title":"Would you like to proceed?","options":[{"n":1,"text":"Yes"},{"n":2,"text":"No, and tell Claude what to do differently","typed":true}],"questions":[{"question":"Which cases?","header":"Cases","options":[{"label":"HTTP 401","description":"One request"},{"label":"Timeout"}],"multiSelect":true}],"ask":"toolu_1","typed":true,"plan":"Retry timeouts only.","sign":"s1","ticket":"t1"}},
          {"id":"b","pane":"%2","name":"docs","host":"desk","word":"idle"}
        ]}
        """#
        let state = try PhoneState.decode(Data(json.utf8))
        let prompt = try XCTUnwrap(state.sessions[0].prompt)
        XCTAssertEqual(prompt.kind, "plan")
        XCTAssertEqual(prompt.tool, "Bash")
        XCTAssertEqual(prompt.detail, "go test ./...")
        XCTAssertEqual(prompt.title, "Would you like to proceed?")
        XCTAssertEqual(prompt.options, [
            PhonePromptOption(n: 1, text: "Yes"),
            PhonePromptOption(n: 2, text: "No, and tell Claude what to do differently", typed: true),
        ])
        XCTAssertEqual(prompt.questions, [
            PhoneQuestion(question: "Which cases?", header: "Cases", options: [
                PhoneOption(label: "HTTP 401", description: "One request"), PhoneOption(label: "Timeout"),
            ], multiSelect: true),
        ])
        XCTAssertEqual(prompt.ask, "toolu_1")
        XCTAssertTrue(prompt.typed)
        XCTAssertEqual(prompt.plan, "Retry timeouts only.")
        XCTAssertEqual(prompt.sign, "s1")
        XCTAssertEqual(prompt.ticket, "t1")
        XCTAssertTrue(prompt.answerable)
        XCTAssertNil(state.sessions[1].prompt)

        var unticketed = prompt
        unticketed.ticket = ""
        XCTAssertFalse(unticketed.answerable, "a menu with no ticket of this phone's is answered in the terminal")
        let question = PhonePrompt(kind: "question", questions: prompt.questions, ask: "toolu_1")
        XCTAssertTrue(question.answerable, "a question is answered by its call, with no ticket")

        let again = try PhoneState.decode(JSONEncoder().encode(state))
        XCTAssertEqual(again.sessions.map(\.prompt), state.sessions.map(\.prompt))
    }

    /// An option that lets the agent run without asking says so; one with no `widens` does not.
    func testAnOptionThatRunsWithoutAskingSaysSo() throws {
        let json = #"[{"n":1,"text":"Yes, and auto-accept edits","widens":true},{"n":2,"text":"Yes, and manually approve edits"}]"#
        let options = try JSONDecoder().decode([PhonePromptOption].self, from: Data(json.utf8))
        XCTAssertEqual(options, [
            PhonePromptOption(n: 1, text: "Yes, and auto-accept edits", widens: true),
            PhonePromptOption(n: 2, text: "Yes, and manually approve edits"),
        ])
        XCTAssertTrue(options[0].widens)
        XCTAssertFalse(options[1].widens)
        let again = try JSONDecoder().decode([PhonePromptOption].self, from: JSONEncoder().encode(options))
        XCTAssertEqual(again, options)
    }

    /// The desk names a Claude session's permission mode; a Codex session has none, and an
    /// empty mode stays off the wire.
    func testASessionCarriesItsMode() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a","pane":"%1","name":"api-fix","agent":"claude","host":"desk","word":"idle","mode":"plan"},{"id":"b","pane":"%2","name":"docs","agent":"codex","host":"desk","word":"idle"}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertEqual(state.sessions.map(\.mode), ["plan", ""])
        let again = try PhoneState.decode(JSONEncoder().encode(state))
        XCTAssertEqual(again.sessions.map(\.mode), ["plan", ""])
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(state.sessions[1])) as? [String: Any]
        XCTAssertNil(plain?["mode"])
    }

    /// A machine says how full a session's context is when it knows; the key stays off the wire
    /// when it does not.
    func testASessionDecodesItsContext() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a","pane":"%1","name":"api-fix","agent":"claude","host":"desk","word":"busy","context_pct":72.4},{"id":"b","pane":"%2","name":"docs","agent":"codex","host":"desk","word":"idle"}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertEqual(state.sessions.map(\.contextPct), [72.4, nil])
        let again = try PhoneState.decode(JSONEncoder().encode(state))
        XCTAssertEqual(again.sessions, state.sessions)
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(state.sessions[1])) as? [String: Any]
        XCTAssertNil(plain?["context_pct"])
    }

    /// A host may send any number: one outside 0 to 100 shows no level, and never stops the app.
    func testAnOddContextLevelShowsNone() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a","pane":"%1","name":"a","agent":"claude","host":"desk","word":"busy","context_pct":72.6},{"id":"b","pane":"%2","name":"b","agent":"claude","host":"desk","word":"busy","context_pct":1e300},{"id":"c","pane":"%3","name":"c","agent":"claude","host":"desk","word":"busy","context_pct":-4}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertEqual(state.sessions.map(\.contextPercent), [73, nil, nil])
    }

    /// The desk names the mode a pick made mid-turn waits to switch to, and why the last such
    /// switch failed; both stay off the wire when empty.
    func testASessionCarriesItsNextMode() throws {
        let json = #"{"host":"desk","sessions":[{"id":"a","pane":"%1","name":"api-fix","agent":"claude","host":"desk","word":"busy","mode":"default","next":"plan"},{"id":"b","pane":"%2","name":"docs","agent":"claude","host":"desk","word":"idle","mode":"default","mode_failed":"Couldn't switch to plan mode. Switch it in the terminal."}]}"#
        let state = try PhoneState.decode(Data(json.utf8))
        XCTAssertEqual(state.sessions.map(\.next), ["plan", ""])
        XCTAssertEqual(state.sessions.map(\.modeFailed), ["", "Couldn't switch to plan mode. Switch it in the terminal."])
        let again = try PhoneState.decode(JSONEncoder().encode(state))
        XCTAssertEqual(again.sessions, state.sessions)
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(PhoneSession(pane: "%1", name: "x", host: "desk", word: "idle"))) as? [String: Any]
        XCTAssertNil(plain?["next"])
        XCTAssertNil(plain?["mode_failed"])
    }

    /// The phone writes the list's fields back as the desk does, and leaves out the empty ones.
    func testTheListsFieldsRoundTrip() throws {
        let desk = try PhoneState.decodeList(testdata("phone/demo.json"))[0]
        let again = try PhoneState.decode(JSONEncoder().encode(desk))
        XCTAssertEqual(again, desk)

        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(PhoneSession(pane: "%1", name: "x", host: "desk", word: "idle"))) as? [String: Any]
        for key in ["group", "asks", "headless", "held_until"] {
            XCTAssertNil(plain?[key], key)
        }
    }
}
