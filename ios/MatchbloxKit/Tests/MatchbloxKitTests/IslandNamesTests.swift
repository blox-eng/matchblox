import XCTest
@testable import MatchbloxKit

final class IslandNamesTests: XCTestCase {
    func testRepeatedMarksGetOrdinalsInDisplayOrder() {
        let names = IslandNames(accounts: [1: "openai", 2: "anthropic", 3: "openai"])
        let accounts = [3, 2, 1].map { AccountUse(n: $0, windows: [], lasts: true) }
        XCTAssertEqual(accounts.indices.map { names.accountOrdinal(at: $0, in: accounts) }, [1, nil, 2])
    }

    func testAccountLabelsResolveToTheSharedProviderMarks() {
        let names = IslandNames(accounts: [1: "anthropic plan one", 2: "openai plan two", 3: "cursor plan three", 4: "other"])
        XCTAssertEqual((1...3).compactMap { names.accountAgent($0).flatMap(AgentMark.asset) },
                       ["agent-claude", "agent-codex", "agent-grok"])
        XCTAssertNil(names.accountAgent(4))
        XCTAssertNil(names.accountAgent(5))
    }

    func testAnUnknownNumberIsNamedByItsNumber() {
        let n = IslandNames(sessions: [3: "api"], accounts: [1: "work"])
        XCTAssertEqual(n.session(3), "api")
        XCTAssertEqual(n.session(12), "session 12")
        XCTAssertEqual(n.account(1), "work")
        XCTAssertEqual(n.account(3), "account 3")
    }

    func testNamesRoundTripAndLiveInTheGroupUnderTheHost() throws {
        let n = IslandNames(sessions: [3: "api", 12: "web"], accounts: [1: "work"])
        let back = try JSONDecoder().decode(IslandNames.self, from: JSONEncoder().encode(n))
        XCTAssertEqual(back, n)
        XCTAssertEqual(IslandNames.fileName(host: "f10f7812"), "island-names-f10f7812.json")
    }
}
