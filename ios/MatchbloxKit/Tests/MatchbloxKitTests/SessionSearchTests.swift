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
}
