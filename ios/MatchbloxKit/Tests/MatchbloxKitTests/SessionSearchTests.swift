import XCTest
@testable import MatchbloxKit

final class SessionSearchTests: XCTestCase {
    private let s = PhoneSession(pane: "%3", name: "Checkout flow", agent: "claude", host: "build-box", repo: "shop-web", word: "idle")

    func testAnEmptyQueryFindsEverySession() {
        XCTAssertTrue(SessionSearch.matches(s, query: ""))
        XCTAssertTrue(SessionSearch.matches(s, query: "   "))
    }

    func testItFindsByNameRepoMachineAndAgent() {
        XCTAssertTrue(SessionSearch.matches(s, query: "check"))
        XCTAssertTrue(SessionSearch.matches(s, query: "shop"))
        XCTAssertTrue(SessionSearch.matches(s, query: "build-box"))
        XCTAssertTrue(SessionSearch.matches(s, query: "claude"))
    }

    func testCaseAndAccentsDoNotMatter() {
        XCTAssertTrue(SessionSearch.matches(s, query: "CHECKOUT"))
        XCTAssertTrue(SessionSearch.matches(PhoneSession(pane: "%4", name: "Café menu", host: "desk", word: "idle"), query: "cafe"))
    }

    func testEveryWordMustMatchSomewhere() {
        XCTAssertTrue(SessionSearch.matches(s, query: "flow build"))
        XCTAssertFalse(SessionSearch.matches(s, query: "flow desk"))
    }

    func testItFindsByPullRequestNumber() {
        var s = s
        s.ship = PhoneShip(number: 214, word: "merge?")
        XCTAssertTrue(SessionSearch.matches(s, query: "214"))
        XCTAssertTrue(SessionSearch.matches(s, query: "#214"))
        XCTAssertTrue(SessionSearch.matches(s, query: "21"), "found while the number is typed")
        XCTAssertFalse(SessionSearch.matches(s, query: "14"), "a number matches from its start")
        XCTAssertFalse(SessionSearch.matches(s, query: "#"), "a bare # names no pull request")
    }

    func testItFindsAChainByItsName() {
        var s = s
        s.chain = "hearth"
        XCTAssertTrue(SessionSearch.matches(s, query: "hearth"))
    }

    func testItFindsAReviewByNameOrBranch() {
        let card = ReviewCard(id: "a1", pane: "%2", name: "docs", branch: "docs-quick-start")
        XCTAssertTrue(SessionSearch.matches(card, query: "docs"))
        XCTAssertTrue(SessionSearch.matches(card, query: "Quick start"))
        XCTAssertTrue(SessionSearch.matches(card, query: " "))
        XCTAssertFalse(SessionSearch.matches(card, query: "pocket"))
    }
}
