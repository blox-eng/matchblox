import XCTest
@testable import MatchbloxKit

final class ListHoldTests: XCTestCase {
    typealias G = ListHold.Group<String>

    private func order(_ shown: [G], _ fresh: [G]) -> [G] { ListHold.order(shown: shown, fresh: fresh) }

    func testStripKeepsAllSessionsInPlaceWithFreshStatus() {
        struct Row: Identifiable {
            let id: Int
            let busy: Bool
        }
        let fresh = (1...80).reversed().map { Row(id: $0, busy: $0 == 17) }
        let strip = ListHold.strip(shown: Array(0...78), fresh: fresh + [fresh[0]])
        XCTAssertEqual(strip.map(\.id), Array(1...78) + [80, 79])
        XCTAssertTrue(strip[16].busy)
        XCTAssertTrue(ListHold.strip(shown: [17], fresh: [Row]()).isEmpty)
    }

    func testHoldKeepsTheDrawnOrderInAGroup() {
        let got = order([G(name: "QUIET", ids: ["a", "b", "c"])], [G(name: "QUIET", ids: ["c", "a", "b"])])
        XCTAssertEqual(got, [G(name: "QUIET", ids: ["a", "b", "c"])])
    }

    func testHoldLetsAGroupChangeThrough() {
        let shown = [G(name: "NEEDS YOU", ids: ["x"]), G(name: "QUIET", ids: ["a", "b", "c"])]
        let fresh = [G(name: "NEEDS YOU", ids: ["b", "x"]), G(name: "QUIET", ids: ["c", "a"])]
        XCTAssertEqual(order(shown, fresh), [G(name: "NEEDS YOU", ids: ["b", "x"]), G(name: "QUIET", ids: ["a", "c"])])
    }

    func testHoldPlacesANewRow() {
        let got = order([G(name: "QUIET", ids: ["a", "b"])], [G(name: "QUIET", ids: ["b", "new", "a"])])
        XCTAssertEqual(got, [G(name: "QUIET", ids: ["a", "new", "b"])])
    }

    func testHoldDropsAGoneRow() {
        let got = order([G(name: "QUIET", ids: ["a", "gone", "b"])], [G(name: "QUIET", ids: ["b", "a"])])
        XCTAssertEqual(got, [G(name: "QUIET", ids: ["a", "b"])])
    }

    func testHeldJustBeforeFiveSeconds() {
        var clock = ListHold.Clock()
        let t = Date(timeIntervalSince1970: 1_000)
        clock.touched(at: t)
        XCTAssertTrue(clock.holds(at: t.addingTimeInterval(4.9)))
    }

    func testReleasedAtFiveSeconds() {
        var clock = ListHold.Clock()
        let t = Date(timeIntervalSince1970: 1_000)
        XCTAssertFalse(clock.holds(at: t), "an untouched list holds nothing")
        clock.touched(at: t)
        XCTAssertFalse(clock.holds(at: t.addingTimeInterval(ListHold.rest)))
    }

    func testATouchRestartsTheHold() {
        var clock = ListHold.Clock()
        let t = Date(timeIntervalSince1970: 1_000)
        clock.touched(at: t)
        clock.touched(at: t.addingTimeInterval(3))
        XCTAssertTrue(clock.holds(at: t.addingTimeInterval(7)))
    }

    func testHeldWhileThePointerRests() {
        var clock = ListHold.Clock()
        let t = Date(timeIntervalSince1970: 1_000)
        clock.pointer(over: true, at: t)
        XCTAssertTrue(clock.holds(at: t.addingTimeInterval(60)), "a resting pointer holds the list")
    }

    func testReleasedFiveSecondsAfterThePointerLeaves() {
        var clock = ListHold.Clock()
        let t = Date(timeIntervalSince1970: 1_000)
        clock.pointer(over: true, at: t)
        clock.pointer(over: false, at: t.addingTimeInterval(60))
        XCTAssertTrue(clock.holds(at: t.addingTimeInterval(64)))
        XCTAssertFalse(clock.holds(at: t.addingTimeInterval(65)))
    }
}
