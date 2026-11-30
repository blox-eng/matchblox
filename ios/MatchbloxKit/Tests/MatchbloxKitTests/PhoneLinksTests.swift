import XCTest
import MatchbloxKit

final class PhoneLinksTests: XCTestCase {
    private let at = Date(timeIntervalSince1970: 1_000_000)

    private func asking(_ host: String, ask: String) -> PhoneState {
        PhoneState(host: host, at: at, sessions: [
            PhoneSession(number: 1, pane: "%1", name: "api", host: host, word: "idle",
                         ask: PhoneAsk(id: ask, questions: [PhoneQuestion(question: "Go?", options: [PhoneOption(label: "Yes")])]),
                         statusAt: at, turnEnd: at),
        ])
    }

    /// Two computers both say they are desk: their sessions stay apart under their paired names,
    /// and a card routes to the link it came on.
    func testTwoHostsClaimingOneNameStayApart() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "desk"), "desk")
        XCTAssertEqual(links.add(id: 2, label: "laptop"), "laptop")
        let a = links.claim(asking("desk", ask: "toolu_a"), for: 1)
        let b = links.claim(asking("desk", ask: "toolu_b"), for: 2)
        XCTAssertEqual(b.host, "laptop")
        XCTAssertEqual(b.sessions.map(\.host), ["laptop"])

        let cards = Cards(states: [a, b], now: at)
        XCTAssertEqual(cards.cards.count, 2)
        XCTAssertEqual(Set(cards.cards.map(\.id)).count, 2)
        let fromB = cards.cards.first { $0.session.ask?.id == "toolu_b" }!
        XCTAssertEqual(links.link(of: fromB.session), 2)
        let fromA = cards.cards.first { $0.session.ask?.id == "toolu_a" }!
        XCTAssertEqual(links.link(of: fromA.session), 1)

        var marks: [String: Marks] = [:]
        marks[fromA.session.host, default: Marks()].clear(fromA.session)
        XCTAssertEqual(Cards(states: [a, b], marks: marks, now: at).cards.map { $0.session.ask?.id }, ["toolu_b"])
    }

    /// Two paired hosts with one label get two names, so neither takes the other's sessions.
    func testTwoPairedHostsWithOneLabelGetTwoNames() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "desk"), "desk")
        XCTAssertEqual(links.add(id: 2, label: "desk"), "desk 2")
        links.remove(id: 1)
        XCTAssertNil(links.link(of: PhoneSession(pane: "%1", name: "x", host: "desk", word: "idle")))
        XCTAssertEqual(links.add(id: 3, label: "desk"), "desk")
    }

    func testASessionOfNoLinkRoutesNowhere() {
        let links = PhoneLinks()
        XCTAssertNil(links.link(of: PhoneSession(pane: "%1", name: "x", host: "desk", word: "idle")))
    }
}
