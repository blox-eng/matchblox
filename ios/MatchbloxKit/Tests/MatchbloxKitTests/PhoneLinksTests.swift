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

    /// Two computers both say they are desk: their own sessions stay apart under their paired
    /// names.
    func testTwoHostsClaimingOneNameStayApart() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "desk"), "desk")
        XCTAssertEqual(links.add(id: 2, label: "laptop"), "laptop")
        let a = links.claim(asking("desk", ask: "toolu_a"), for: 1)
        let b = links.claim(asking("desk", ask: "toolu_b"), for: 2)
        XCTAssertEqual(a.sessions.map(\.host), ["desk"])
        XCTAssertEqual(b.host, "laptop")
        XCTAssertEqual(b.sessions.map(\.host), ["laptop"])
    }

    /// The same state claimed twice is the same state: home skips a frame that changes nothing,
    /// and works out its rows and the pairing only for one that does (owner, 2026-12-05: the lag).
    func testTheSameStateClaimedTwiceIsTheSame() {
        var links = PhoneLinks()
        _ = links.add(id: 1, label: "desk")
        let state = asking("desk", ask: "toolu_a")
        XCTAssertEqual(links.claim(state, for: 1), links.claim(state, for: 1))
        XCTAssertNotEqual(links.claim(state, for: 1), links.claim(asking("desk", ask: "toolu_b"), for: 1))
    }

    /// A desk's list names the other machines it reaches: their rows keep those names, and the
    /// desk's own rows and its entry in `hosts` take the paired name.
    func testTheRowsOfAnotherMachineKeepTheirName() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "Desk"), "Desk")
        var state = asking("desk", ask: "toolu_a")
        state.sessions.append(PhoneSession(pane: "%2", name: "docs", host: "build-box", word: "idle"))
        state.hosts = [PhoneHost(name: "desk", reachable: true), PhoneHost(name: "build-box", reachable: true)]
        let claimed = links.claim(state, for: 1)
        XCTAssertEqual(claimed.sessions.map(\.host), ["Desk", "build-box"])
        XCTAssertEqual(claimed.hosts.map(\.name), ["Desk", "build-box"])
        XCTAssertEqual(DeskList(state: claimed, chip: .own).groups.flatMap(\.rows).map(\.name), ["api"])
    }

    /// The desk is paired as build-box and also lists a machine named build-box: whose row is
    /// whose comes from the desk's own name, not the paired one. The desk's own answer goes with
    /// no host, the other machine's names it, and the two rows stay two.
    func testAMachineNamedLikeThePairingStaysAnotherMachine() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "build-box"), "build-box")
        var state = asking("desk", ask: "toolu_a")
        state.sessions.append(PhoneSession(pane: "%1", name: "docs", host: "build-box", word: "idle"))
        let claimed = links.claim(state, for: 1)
        XCTAssertEqual(claimed.sessions.map(\.host), ["build-box", "build-box"])
        XCTAssertEqual(claimed.sessions.map(\.own), [true, false])
        XCTAssertEqual(claimed.sessions.map(\.answerHost), ["", "build-box"])
        XCTAssertNotEqual(claimed.sessions[0].linkKey, claimed.sessions[1].linkKey)
    }

    /// Two paired hosts with one label get two names, so neither takes the other's sessions.
    func testTwoPairedHostsWithOneLabelGetTwoNames() {
        var links = PhoneLinks()
        XCTAssertEqual(links.add(id: 1, label: "desk"), "desk")
        XCTAssertEqual(links.add(id: 2, label: "desk"), "desk 2")
        links.remove(id: 1)
        XCTAssertEqual(links.add(id: 3, label: "desk"), "desk")
    }
}
