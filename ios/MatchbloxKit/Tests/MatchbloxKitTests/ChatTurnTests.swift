import XCTest
import MatchbloxKit

final class ChatTurnTests: XCTestCase {
    /// 10:00:00 of the turn the tests read.
    private let start = Date(timeIntervalSince1970: 1_798_452_000)

    /// An entry written `after` seconds past 10:00:00; with nil, one that names no time.
    private func entry(
        _ id: String, _ kind: String, after: TimeInterval? = nil, text: String? = nil, extra: [String: String] = [:]
    ) -> ChatEntry {
        ChatEntry(
            id: id, at: "1:\(id)", kind: kind, text: text ?? "text of \(id)", extra: extra, segment: 1,
            time: after.map { start.addingTimeInterval($0) }
        )
    }

    /// A message, then `steps` tool calls with their results, the last entry at `last` seconds.
    private func worked(steps: Int, first: TimeInterval?, last: TimeInterval?) -> [ChatEntry] {
        var entries = [entry("u", "user", after: first)]
        for step in 1...steps {
            let at = step == steps ? last : first
            entries.append(entry("t\(step)", "tool", after: at, extra: ["call": "c\(step)"]))
            entries.append(entry("r\(step)", "result", after: at, extra: ["call": "c\(step)"]))
        }
        return entries
    }

    func testATurnIsTheMessageTheWorkAndTheAnswer() {
        let turns = ChatTurn.turns([
            entry("u", "user"), entry("th", "thinking"),
            entry("t", "tool", extra: ["call": "c1"]), entry("r", "result", extra: ["call": "c1"]),
            entry("a1", "assistant", text: "interim"),
            entry("d", "diff", extra: ["call": "c2", "path": "a.go"]),
            entry("a2", "assistant", text: "done"),
        ], working: false)
        XCTAssertEqual(turns.count, 1)
        XCTAssertEqual(turns[0].id, "u")
        XCTAssertEqual(turns[0].opener.map(\.id), ["u"])
        XCTAssertEqual(turns[0].answer.map(\.text), ["done"])
        XCTAssertEqual(turns[0].steps, 2)
        XCTAssertTrue(turns[0].work.contains { $0.text == "interim" })
        XCTAssertFalse(turns[0].running)
    }

    func testTheLineSaysTheTimeAndTheSteps() {
        let turn = ChatTurn.turns(worked(steps: 9, first: 0, last: 134), working: false)[0]
        XCTAssertEqual(turn.seconds, 134)
        XCTAssertEqual(turn.line(now: start.addingTimeInterval(9000)), "Worked 2m 14s · 9 steps")
    }

    func testTheSpansOfATurn() {
        func line(_ last: TimeInterval) -> String? {
            ChatTurn.turns(worked(steps: 1, first: 0, last: last), working: false)[0].line(now: start)
        }
        XCTAssertEqual(line(41), "Worked 41s · 1 step")
        XCTAssertEqual(line(3780), "Worked 1h 03m · 1 step")
        XCTAssertEqual(line(0.4), "1 step")
        let thought = ChatTurn.turns([entry("u", "user", after: 0), entry("th", "thinking", after: 12), entry("a", "assistant", after: 12)], working: false)[0]
        XCTAssertEqual(thought.line(now: start), "Worked 12s")
        let said = ChatTurn.turns([entry("u", "user", after: 0), entry("a", "assistant", after: 3)], working: false)[0]
        XCTAssertNil(said.line(now: start))
    }

    func testAFailedStepIsCounted() {
        var entries = worked(steps: 9, first: 0, last: 134)
        entries[4].extra["error"] = "true"
        let turn = ChatTurn.turns(entries, working: false)[0]
        XCTAssertEqual(turn.failed, 1)
        XCTAssertEqual(turn.line(now: start), "Worked 2m 14s · 9 steps · 1 failed")
    }

    func testNoTimeGivesTheStepsAlone() {
        let turn = ChatTurn.turns(worked(steps: 9, first: nil, last: nil), working: false)[0]
        XCTAssertNil(turn.seconds)
        XCTAssertEqual(turn.line(now: start), "9 steps")
    }

    /// A host may send any number as a time: one no clock holds gives no time, and never
    /// stops the app.
    func testAnOddTimeGivesNoTime() {
        let far = Date(timeIntervalSince1970: 1e300)
        let entries = [
            entry("u", "user", after: 0),
            ChatEntry(id: "t", at: "1:t", kind: "tool", text: "t", extra: ["call": "c"], segment: 1, time: far),
            ChatEntry(id: "r", at: "1:r", kind: "result", text: "r", extra: ["call": "c"], segment: 1, time: far),
        ]
        let turn = ChatTurn.turns(entries, working: false)[0]
        XCTAssertNil(turn.seconds)
        XCTAssertEqual(turn.line(now: start), "1 step")
        let running = ChatTurn.turns([entry("u", "user", after: 0), entry("t", "tool", after: 1)], working: true)[0]
        XCTAssertEqual(running.line(now: far), "Working · 1 step")
        let turns = ChatTurn.turns([entry("a", "user", after: 0), entry("x", "assistant", after: 0)] + entries, working: false)
        XCTAssertEqual(ChatNewLine(seen: "a", turns: turns, now: start)?.text, "New since you looked · 1 turn")
    }

    func testATimeBeforeTheMessageGivesNoTime() {
        let turn = ChatTurn.turns(worked(steps: 9, first: 600, last: 30), working: false)[0]
        XCTAssertNil(turn.seconds)
        XCTAssertEqual(turn.line(now: start), "9 steps")
    }

    func testAWindowThatStartsInsideATurn() {
        let turns = ChatTurn.turns([
            entry("t", "tool", after: 0, extra: ["call": "c1"]), entry("a1", "assistant", after: 90),
            entry("u", "user", after: 100), entry("a2", "assistant", after: 101),
        ], working: false)
        XCTAssertEqual(turns.map(\.id), ["t", "u"])
        XCTAssertTrue(turns[0].opener.isEmpty)
        // The window does not hold the turn's start: no time, never a short one.
        XCTAssertNil(turns[0].seconds)
        XCTAssertEqual(turns[0].line(now: start), "1 step")
    }

    func testAPlanAndAQuestionAreNeverFolded() {
        let turn = ChatTurn.turns([
            entry("u", "user"), entry("t", "tool", extra: ["call": "c1"]),
            entry("a", "assistant", text: "Here is the plan."),
            entry("p", "plan", extra: ["call": "c2"]), entry("pr", "result", extra: ["call": "c2"]),
            entry("q", "question"),
        ], working: false)[0]
        XCTAssertEqual(turn.open.map(\.id), ["p", "pr", "q"])
        XCTAssertEqual(turn.work.map(\.id), ["t"])
        // The words before a plan are not folded either.
        XCTAssertEqual(turn.answer.map(\.id), ["a"])
        XCTAssertEqual(turn.tail.map(\.id), ["a", "p", "pr", "q"])
    }

    func testADividerIsATurnOfItsOwn() {
        let turns = ChatTurn.turns([
            entry("u1", "user"), entry("a1", "assistant"), entry("div", "divider"), entry("a2", "assistant"),
        ], working: true)
        XCTAssertEqual(turns.map(\.id), ["u1", "div", "a2"])
        XCTAssertTrue(turns[1].isDivider)
        XCTAssertEqual(turns.map(\.running), [false, false, true])
    }

    func testChangedFilesAreEachCountedOnce() {
        let turn = ChatTurn.turns([
            entry("u", "user"),
            entry("d1", "diff", extra: ["call": "c1", "path": "a.go"]),
            entry("d2", "diff", extra: ["call": "c2", "path": "a.go"]),
            entry("d3", "diff", extra: ["call": "c3", "path": "b.go"]),
            entry("d4", "diff", extra: ["call": "c4", "path": "c.go"]),
            entry("r4", "result", extra: ["call": "c4", "error": "true"]),
        ], working: false)[0]
        XCTAssertEqual(turn.changed, ["a.go", "b.go"])
        XCTAssertEqual(turn.changedLine, "Changed 2 files")
        XCTAssertEqual(turn.failed, 1)
        let one = ChatTurn.turns([
            entry("u", "user"), entry("d", "diff", extra: ["call": "c", "path": "a.go"]), entry("r", "result", extra: ["call": "c"]),
        ], working: false)[0]
        XCTAssertEqual(one.changedLine, "Changed 1 file")
        XCTAssertNil(ChatTurn.turns([entry("u", "user"), entry("a", "assistant")], working: false)[0].changedLine)
    }

    func testOnlyTheLastTurnRuns() {
        let turns = ChatTurn.turns([
            entry("u1", "user", after: 0), entry("t1", "tool", after: 5), entry("a1", "assistant", after: 9),
            entry("u2", "user", after: 60), entry("t2", "tool", after: 70),
        ], working: true)
        XCTAssertEqual(turns.map(\.running), [false, true])
        XCTAssertEqual(turns[0].line(now: start.addingTimeInterval(194)), "Worked 9s · 1 step")
        XCTAssertEqual(turns[1].line(now: start.addingTimeInterval(194)), "Working 2m 14s · 1 step")
        XCTAssertEqual(ChatTurn.turns(worked(steps: 2, first: nil, last: nil), working: true)[0].line(now: start), "Working · 2 steps")
    }

    /// A message sent while a step runs comes before the step's result.
    func testAResultAfterAQueuedMessageStaysWithItsStep() {
        let turns = ChatTurn.turns([
            entry("u1", "user"), entry("t1", "tool", extra: ["call": "c1"]),
            entry("u2", "user"), entry("r1", "result", extra: ["call": "c1", "error": "true"]), entry("a1", "assistant"),
        ], working: false)
        XCTAssertEqual(turns.map(\.id), ["u1", "u2"])
        XCTAssertEqual(turns[0].work.map(\.id), ["t1", "r1"])
        XCTAssertEqual([turns[0].steps, turns[0].failed], [1, 1])
        XCTAssertTrue(turns[1].work.isEmpty)
        XCTAssertEqual(turns[1].answer.map(\.id), ["a1"])
        XCTAssertEqual(ChatTurn.turn(holding: "r1", in: turns)?.id, "u1")
    }

    /// The agent waits on a permission for its next step, or was cut on it.
    func testATurnThatStoppedOnAStepShowsIt() {
        let entries = [
            entry("u1", "user"), entry("t1", "tool", extra: ["call": "c1"]), entry("r1", "result", extra: ["call": "c1"]),
            entry("a1", "assistant"), entry("t2", "tool", extra: ["call": "c2"]),
        ]
        let waits = ChatTurn.turns(entries, working: false)[0]
        XCTAssertEqual(waits.work.map(\.id), ["t1", "r1"])
        XCTAssertEqual(waits.tail.map(\.id), ["a1", "t2"])
        XCTAssertEqual(waits.steps, 1)
        // While the agent works, the step is one of the fold, which is open.
        XCTAssertEqual(ChatTurn.turns(entries, working: true)[0].work.map(\.id), ["t1", "r1", "a1", "t2"])
        // A turn before the last one is done: it stays folded.
        let before = ChatTurn.turns(entries + [entry("u2", "user"), entry("a2", "assistant")], working: false)[0]
        XCTAssertEqual(before.work.map(\.id), ["t1", "r1", "a1", "t2"])
    }

    func testTheTurnThatHoldsAnEntry() {
        let turns = ChatTurn.turns([
            entry("u1", "user"), entry("t1", "tool", extra: ["call": "c1"]), entry("r1", "result", extra: ["call": "c1"]),
            entry("todo", "todo", extra: ["call": "c9"]), entry("tr", "result", extra: ["call": "c9"]), entry("a1", "assistant"),
            entry("u2", "user"), entry("a2", "assistant"),
        ], working: false)
        // The result of a todo call has no row either: it is no step of the fold.
        XCTAssertEqual(turns[0].work.map(\.id), ["t1", "r1"])
        XCTAssertEqual(ChatTurn.turn(holding: "tr", in: turns)?.id, "u1")
        XCTAssertEqual(ChatTurn.turn(holding: "t1", in: turns)?.id, "u1")
        XCTAssertEqual(ChatTurn.turn(holding: "r1", in: turns)?.id, "u1")
        // A todo entry has no row, and its turn still holds it.
        XCTAssertEqual(ChatTurn.turn(holding: "todo", in: turns)?.id, "u1")
        XCTAssertEqual(ChatTurn.turn(holding: "a2", in: turns)?.id, "u2")
        XCTAssertNil(ChatTurn.turn(holding: "gone", in: turns))
    }

    func testAnEntryDecodesItsTime() throws {
        let timed = try JSONDecoder().decode(ChatEntry.self, from: Data(#"{"id":"a","kind":"tool","time":"2026-12-28T10:00:05Z"}"#.utf8))
        XCTAssertEqual(timed.time, ISO8601DateFormatter().date(from: "2026-12-28T10:00:05Z"))
        let fraction = try JSONDecoder().decode(ChatEntry.self, from: Data(#"{"id":"a","kind":"tool","time":"2026-12-28T10:00:05.250Z"}"#.utf8))
        let whole = try XCTUnwrap(timed.time)
        XCTAssertEqual(try XCTUnwrap(fraction.time).timeIntervalSince(whole), 0.25, accuracy: 0.001)
        // Go writes a fraction without its last zeros.
        for (text, part) in [("05.25Z", 0.25), ("05.1Z", 0.1)] {
            let short = try JSONDecoder().decode(ChatEntry.self, from: Data(#"{"id":"a","kind":"tool","time":"2026-12-28T10:00:\#(text)"}"#.utf8))
            XCTAssertEqual(try XCTUnwrap(short.time).timeIntervalSince(whole), part, accuracy: 0.001)
        }
        let untimed = try JSONDecoder().decode(ChatEntry.self, from: Data(#"{"id":"a","kind":"tool"}"#.utf8))
        XCTAssertNil(untimed.time)
        // A time the app cannot read costs the entry its time, not the chat its entry.
        let odd = try JSONDecoder().decode(ChatEntry.self, from: Data(#"{"id":"a","kind":"tool","time":"soon"}"#.utf8))
        XCTAssertEqual(odd.id, "a")
        XCTAssertNil(odd.time)
        let again = try JSONDecoder().decode(ChatEntry.self, from: JSONEncoder().encode(timed))
        XCTAssertEqual(again, timed)
    }

    // MARK: the line of the last visit

    /// Three turns: the second starts at 10:10, the third ends `minutes` after that.
    private func visits(minutes: Double?) -> [ChatTurn] {
        ChatTurn.turns([
            entry("u1", "user", after: 0), entry("a1", "assistant", after: 5),
            entry("u2", "user", after: minutes == nil ? nil : 600), entry("a2", "assistant", after: minutes == nil ? nil : 700),
            entry("u3", "user", after: minutes == nil ? nil : 900),
            entry("a3", "assistant", after: minutes.map { 600 + $0 * 60 }),
        ], working: false)
    }

    func testTwoNewTurns() {
        let line = ChatNewLine(seen: "a1", turns: visits(minutes: 41.5), now: start)
        XCTAssertEqual(line?.text, "New since you looked · 2 turns · 41 min")
        XCTAssertEqual(line?.after, "u1")
        XCTAssertEqual(ChatNewLine(seen: "a1", turns: visits(minutes: 63), now: start)?.text, "New since you looked · 2 turns · 1h 03m")
    }

    func testNothingNew() {
        XCTAssertNil(ChatNewLine(seen: "a3", turns: visits(minutes: 41), now: start))
        XCTAssertNil(ChatNewLine(seen: "u3", turns: visits(minutes: 41), now: start))
        XCTAssertNil(ChatNewLine(seen: nil, turns: visits(minutes: 41), now: start))
    }

    func testASeenEntryOutsideTheWindow() {
        XCTAssertNil(ChatNewLine(seen: "long-gone", turns: visits(minutes: 41), now: start))
        XCTAssertNil(ChatNewLine(seen: "a1", turns: [], now: start))
    }

    func testNoTimeGivesTheTurnsAlone() {
        let line = ChatNewLine(seen: "a2", turns: visits(minutes: nil), now: start)
        XCTAssertEqual(line?.text, "New since you looked · 1 turn")
        XCTAssertEqual(line?.after, "u2")
    }

    // MARK: the store of the last visit

    private func store() throws -> (ChatSeen, UserDefaults) {
        let suite = "chat-seen-tests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        return (ChatSeen(defaults: defaults), defaults)
    }

    func testTheLastVisitIsKeptByChat() throws {
        let (seen, _) = try store()
        let api = ChatSeen.key(link: "desk", machine: nil, session: "a1b2c3d4e5f6")
        let web = ChatSeen.key(link: "desk", machine: "build-box", session: "a1b2c3d4e5f6")
        XCTAssertNil(seen.entry(for: api))
        seen.set("u7#0", for: api)
        seen.set("u9#2", for: web)
        seen.set("u8#0", for: api)
        XCTAssertEqual(seen.entry(for: api), "u8#0")
        XCTAssertEqual(seen.entry(for: web), "u9#2")
    }

    func testTheStoreKeepsTheNewestChats() throws {
        let (seen, defaults) = try store()
        for n in 0..<(ChatSeen.limit + 5) { seen.set("e\(n)", for: "chat \(n)") }
        seen.set("again", for: "chat 5")
        XCTAssertNil(seen.entry(for: "chat 4"))
        XCTAssertEqual(seen.entry(for: "chat 5"), "again")
        XCTAssertEqual(seen.entry(for: "chat 6"), "e6")
        XCTAssertEqual(seen.entry(for: "chat \(ChatSeen.limit + 4)"), "e\(ChatSeen.limit + 4)")
        XCTAssertEqual((defaults.array(forKey: "chat-seen") ?? []).count, ChatSeen.limit)
    }

    func testADividerIsNoNewTurn() {
        let turns = ChatTurn.turns([entry("u1", "user"), entry("a1", "assistant"), entry("div", "divider")], working: false)
        XCTAssertNil(ChatNewLine(seen: "a1", turns: turns, now: start))
    }
}
