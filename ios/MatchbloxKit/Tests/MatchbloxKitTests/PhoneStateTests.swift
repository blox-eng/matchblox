import XCTest
import MatchbloxKit

final class PhoneStateTests: XCTestCase {
    /// A host from before ids opens only numbers: its state has no `opens_by_id`.
    func testAnOlderHostOpensOnlyNumbers() throws {
        let state = try PhoneState.decode(Data(#"{"host":"desk","sessions":[]}"#.utf8))
        XCTAssertFalse(state.opensByID)
    }

    func testDecodesTheSharedVector() throws {
        let hosts = try PhoneState.decodeList(testdata("phone/demo.json"))
        XCTAssertEqual(hosts.map(\.host), ["desk", "build-box"])
        XCTAssertTrue(hosts[0].opensByID)
        XCTAssertEqual(hosts[0].sessions.count, 6)
        XCTAssertEqual(hosts[1].sessions.count, 3)

        let list = hosts[0].sessions[0]
        XCTAssertEqual(list.id, "0826bd707857")
        XCTAssertEqual(list.name, "ios-native-list")
        XCTAssertEqual(list.number, 1)
        XCTAssertEqual(list.pane, "%1")
        XCTAssertEqual(list.repo, "matchblox")
        XCTAssertEqual(list.chain, "ios-native-list")
        XCTAssertEqual(list.word, "idle")
        XCTAssertFalse(list.busy)
        XCTAssertFalse(list.permits)
        XCTAssertEqual(list.ask?.id, "toolu_1")
        XCTAssertEqual(list.ask?.questions.count, 1)
        XCTAssertEqual(list.ask?.questions.first?.options.map(\.label), ["Phone state", "Drawn cells", "Both"])
        XCTAssertEqual(list.ask?.questions.first?.options.first?.description, "a trimmed snapshot from the service")
        XCTAssertEqual(list.ask?.questions.first?.multiSelect, false)
        XCTAssertEqual(list.said.count, 3)
        XCTAssertEqual(list.turnEnd, ISO8601DateFormatter().date(from: "2026-11-29T09:41:00Z"))

        let limits = hosts[0].sessions[1]
        XCTAssertTrue(limits.permits)
        XCTAssertNil(limits.ask)

        let busy = hosts[0].sessions[3]
        XCTAssertTrue(busy.busy)
        XCTAssertNil(busy.turnEnd)

        let docs = hosts[1].sessions[0]
        XCTAssertNil(docs.chain)
        XCTAssertEqual(hosts[1].sessions[1].ask?.questions.first?.options.first?.description, nil)

        XCTAssertEqual(hosts[0].chains.map(\.name), ["ios-native-list", "rate-limits"])
        XCTAssertEqual(hosts[0].chains.map(\.count), [3, 2])
        XCTAssertEqual(hosts[0].meters.first?.account, "Max")
        XCTAssertEqual(hosts[0].meters.first?.percent, 42)
        XCTAssertTrue(hosts[1].meters.isEmpty)
    }
}
