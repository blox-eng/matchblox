import XCTest
import MatchbloxKit

final class CardsTests: XCTestCase {
    private let utc = TimeZone(identifier: "UTC")!

    private func at(_ hm: String) -> Date {
        ISO8601DateFormatter().date(from: "2026-11-29T\(hm):00Z")!
    }

    /// The vector of the phone's own card rules, kept until Pocket's home reads `DeskList`.
    private func hosts() throws -> [PhoneState] {
        try PhoneState.decodeList(testdata("phone/cards.json"))
    }

    private func session(_ name: String, in hosts: [PhoneState]) -> PhoneSession {
        hosts.flatMap(\.sessions).first { $0.name == name }!
    }

    private func cards(_ hosts: [PhoneState], _ marks: [String: Marks] = [:], now: String = "09:41") -> Cards {
        Cards(states: hosts, marks: marks, now: at(now), timeZone: utc)
    }

    private func word(_ name: String, in cards: Cards) -> String? {
        cards.other.first { $0.session.name == name }?.word
    }

    func testCardsAreAsksApprovalsAndUnseenTurns() throws {
        let c = cards(try hosts())
        XCTAssertEqual(c.cards.map(\.session.name), ["ios-native-list", "rate-limits", "invoice-pdf", "pocket-belt", "docs-site"])
        XCTAssertEqual(c.cards.map(\.kind), [.asks, .allow, .asks, .done, .done])
        XCTAssertEqual(c.other.map(\.session.name), ["billing-fix", "desk-frame", "old-spike", "landing-copy"])
        XCTAssertEqual(c.other.map(\.word), ["Working", "Working", "Held", "Working"])
    }

    func testHeldOutFailedAndRetryAreNeverCards() {
        let asks = PhoneAsk(id: "toolu_5", questions: [PhoneQuestion(question: "Go on?", options: [PhoneOption(label: "Yes")])])
        let state = PhoneState(host: "desk", sessions: [
            PhoneSession(pane: "%1", name: "parked", host: "desk", word: "held", ask: asks, turnEnd: at("09:30")),
            PhoneSession(pane: "%2", name: "spent", host: "desk", word: "out", permits: true, turnEnd: at("09:30")),
            PhoneSession(pane: "%3", name: "broken", host: "desk", word: "failed", turnEnd: at("09:30")),
            PhoneSession(pane: "%4", name: "again", host: "desk", word: "retry", turnEnd: at("09:30")),
        ])
        let c = Cards(state: state, now: at("09:41"), timeZone: utc)
        XCTAssertTrue(c.cards.isEmpty)
        XCTAssertEqual(c.other.map(\.word), ["Held", "Out of limit", "Failed", "Retry"])
    }

    func testGroupsByChainByDefault() throws {
        let groups = cards(try hosts()).groups()
        XCTAssertEqual(groups.map(\.name), ["ios-native-list", "rate-limits", "invoice-pdf", "No chain"])
        XCTAssertEqual(groups.map(\.cards.count), [2, 1, 1, 1])
        XCTAssertEqual(groups.last?.cards.map(\.session.name), ["docs-site"])
    }

    func testGroupsByRepoAndComputer() throws {
        var states = try hosts()
        let byRepo = cards(states).groups(by: .repo)
        XCTAssertEqual(byRepo.map(\.name), ["matchblox", "billing", "site"])
        XCTAssertEqual(byRepo.map(\.cards.count), [2, 2, 1])
        XCTAssertEqual(byRepo[1].cards.map(\.session.name), ["rate-limits", "invoice-pdf"])

        let byComputer = cards(states).groups(by: .computer)
        XCTAssertEqual(byComputer.map(\.name), ["desk", "build-box"])
        XCTAssertEqual(byComputer.map(\.cards.count), [3, 2])

        states[1].sessions[0].repo = ""
        XCTAssertEqual(cards(states).groups(by: .repo).map(\.name), ["matchblox", "billing", "No repo"])
    }

    func testNewestCardOnTopOfItsPile() throws {
        var states = try hosts()
        XCTAssertEqual(cards(states).groups()[0].cards.map(\.session.name), ["ios-native-list", "pocket-belt"])

        states[0].sessions[2].turnEnd = at("09:42")
        states[0].sessions[2].statusAt = at("09:42")
        let groups = cards(states, now: "09:43").groups()
        XCTAssertEqual(groups[0].name, "ios-native-list")
        XCTAssertEqual(groups[0].cards.map(\.session.name), ["pocket-belt", "ios-native-list"])
    }

    func testEverySessionIsACardOrOther() throws {
        let states = try hosts()
        let c = cards(states)
        let all = states.flatMap(\.sessions).map { "\($0.host) \($0.pane)" }
        let shown = c.cards.map(\.id) + c.other.map(\.id)
        XCTAssertEqual(c.cards.count, 5)
        XCTAssertEqual(c.other.count, 4)
        XCTAssertEqual(shown.count, all.count)
        XCTAssertEqual(Set(shown), Set(all))
    }

    func testSnoozeHidesFor15Minutes() throws {
        let states = try hosts()
        var marks = Marks()
        marks.snooze(session("ios-native-list", in: states), now: at("09:41"))

        let snoozed = cards(states, ["desk": marks])
        XCTAssertFalse(snoozed.cards.map(\.session.name).contains("ios-native-list"))
        XCTAssertEqual(word("ios-native-list", in: snoozed), "Snoozed until 9:56")

        let still = Cards(states: states, marks: ["desk": marks], now: at("09:55").addingTimeInterval(59), timeZone: utc)
        XCTAssertFalse(still.cards.map(\.session.name).contains("ios-native-list"))

        let back = cards(states, ["desk": marks], now: "09:56")
        XCTAssertTrue(back.cards.map(\.session.name).contains("ios-native-list"))
        XCTAssertNil(word("ios-native-list", in: back))
    }

    func testClearKeepsTheSessionInOther() throws {
        let states = try hosts()
        var marks = Marks()
        marks.clear(session("pocket-belt", in: states))
        marks.clear(session("ios-native-list", in: states))

        let c = cards(states, ["desk": marks])
        XCTAssertEqual(c.cards.map(\.session.name), ["rate-limits", "invoice-pdf", "docs-site"])
        XCTAssertEqual(word("pocket-belt", in: c), "Cleared")
        XCTAssertEqual(word("ios-native-list", in: c), "Cleared")
        XCTAssertEqual(c.cards.count + c.other.count, 9)
    }

    func testAClearedSessionReturnsWhenItAsksAgain() throws {
        var states = try hosts()
        var marks = Marks()
        marks.clear(session("ios-native-list", in: states))
        marks.clear(session("pocket-belt", in: states))

        states[0].sessions[0].ask?.id = "toolu_2"
        states[0].sessions[2].turnEnd = at("09:45")
        let c = cards(states, ["desk": marks], now: "09:46")
        XCTAssertTrue(c.cards.map(\.session.name).contains("ios-native-list"))
        XCTAssertTrue(c.cards.map(\.session.name).contains("pocket-belt"))
    }

    func testMarksOfOneHostLeaveTheOtherAlone() throws {
        let states = try hosts()
        var marks = Marks()
        marks.clear(session("ios-native-list", in: states))
        // build-box's %1 is docs-site: desk's marks are not its marks.
        let c = cards(states, ["desk": marks])
        XCTAssertTrue(c.cards.map(\.session.name).contains("docs-site"))
    }

    func testATurnIsSeenAfterOpen() throws {
        var states = try hosts()
        var marks = Marks()
        marks.open(session("pocket-belt", in: states))

        let seen = cards(states, ["desk": marks])
        XCTAssertFalse(seen.cards.map(\.session.name).contains("pocket-belt"))
        XCTAssertEqual(word("pocket-belt", in: seen), "Idle")

        states[0].sessions[2].turnEnd = at("09:50")
        let next = cards(states, ["desk": marks], now: "09:51")
        XCTAssertTrue(next.cards.map(\.session.name).contains("pocket-belt"))
    }

    /// The host lists agents outside tmux with no pane: each is still its own card, line and mark.
    func testPanelessSessionsStayApart() {
        let state = PhoneState(host: "desk", sessions: [
            PhoneSession(id: "e4", number: 4, pane: "", name: "outside-a", host: "desk", word: "idle", turnEnd: at("09:30")),
            PhoneSession(id: "e5", number: 5, pane: "", name: "outside-b", host: "desk", word: "idle", turnEnd: at("09:31")),
            PhoneSession(id: "e6", number: 6, pane: "", name: "outside-c", host: "desk", word: "busy"),
            PhoneSession(id: "e7", number: 7, pane: "", name: "outside-d", host: "desk", word: "busy"),
        ])
        let c = Cards(state: state, now: at("09:41"), timeZone: utc)
        XCTAssertEqual(Set(c.cards.map(\.id)).count, 2)
        XCTAssertEqual(Set(c.other.map(\.id)).count, 2)

        var marks = Marks()
        marks.clear(state.sessions[0])
        let cleared = Cards(state: state, marks: marks, now: at("09:41"), timeZone: utc)
        XCTAssertEqual(cleared.cards.map(\.session.name), ["outside-b"])
        XCTAssertEqual(word("outside-a", in: cleared), "Cleared")
    }

    /// Past 9 agents the host sends no number, and each agent outside tmux is named claude: only
    /// the id tells them apart.
    func testPanelessSessionsWithNoNumberStayApart() {
        let state = PhoneState(host: "desk", sessions: [
            PhoneSession(id: "a1f0", pane: "", name: "claude", host: "desk", word: "idle", turnEnd: at("09:30")),
            PhoneSession(id: "b2e1", pane: "", name: "claude", host: "desk", word: "idle", turnEnd: at("09:31")),
        ])
        XCTAssertNotEqual(state.sessions[0].key, state.sessions[1].key)

        var marks = Marks()
        marks.clear(state.sessions[0])
        let cleared = Cards(state: state, marks: marks, now: at("09:41"), timeZone: utc)
        XCTAssertEqual(cleared.cards.map(\.session.id), ["b2e1"])
    }

    func testMarksRoundTrip() throws {
        let states = try hosts()
        var marks = Marks()
        marks.snooze(session("rate-limits", in: states), now: at("09:41"))
        marks.clear(session("ios-native-list", in: states))
        let back = try JSONDecoder().decode(Marks.self, from: JSONEncoder().encode(marks))
        XCTAssertEqual(back, marks)
    }
}
