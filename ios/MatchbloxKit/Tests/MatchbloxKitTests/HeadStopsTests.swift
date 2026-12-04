import XCTest
import MatchbloxKit

final class HeadStopsTests: XCTestCase {
    /// The vector of the phone's own card rules, kept until Pocket's home reads `DeskList`.
    private func vector() throws -> Cards {
        let states = try PhoneState.decodeList(testdata("phone/cards.json"))
        let now = ISO8601DateFormatter().date(from: "2026-11-29T09:41:00Z")!
        return Cards(states: states, now: now, timeZone: TimeZone(identifier: "UTC")!)
    }

    private func names(_ stops: HeadStops) -> [String] {
        stops.stops.map { stop in
            switch stop {
            case .pile(let group): return "pile " + group.name
            case .card(let card): return "card " + card.session.name
            case .other(let line): return "other " + line.session.name
            }
        }
    }

    func testAFoldedPileIsOneStop() throws {
        let c = try vector()
        let stops = HeadStops(groups: c.groups(), open: [], other: c.other)
        XCTAssertEqual(names(stops), [
            "pile ios-native-list", "card rate-limits", "card invoice-pdf", "card docs-site",
            "other billing-fix", "other desk-frame", "other old-spike", "other landing-copy",
        ])
        XCTAssertEqual(stops.index, 0)
    }

    func testAnOpenPileIsOneStopPerCard() throws {
        let c = try vector()
        let stops = HeadStops(groups: c.groups(), open: ["ios-native-list"], other: c.other)
        XCTAssertEqual(Array(names(stops).prefix(3)), ["card ios-native-list", "card pocket-belt", "card rate-limits"])
        XCTAssertEqual(stops.stops.count, 9)
    }

    func testStepClampsAtTheEnds() throws {
        let c = try vector()
        var stops = HeadStops(groups: c.groups(), open: [], other: c.other)
        stops.step(-1)
        XCTAssertEqual(stops.index, 0)
        stops.step(2)
        XCTAssertEqual(stops.index, 2)
        stops.step(100)
        XCTAssertEqual(stops.index, 7)
        stops.step(1)
        XCTAssertEqual(stops.index, 7)

        var empty = HeadStops(groups: [], open: [], other: [])
        empty.step(1)
        XCTAssertEqual(empty.index, 0)
        XCTAssertNil(empty.current)
        XCTAssertEqual(empty.tap(), HeadAction.none)
        XCTAssertEqual(empty.hold(), HeadAction.none)
    }

    func testTapOnAPileOpensItAndOnACardOpensTheSheet() throws {
        let c = try vector()
        var stops = HeadStops(groups: c.groups(), open: [], other: c.other)
        XCTAssertEqual(stops.tap(), .openPile("ios-native-list"))
        stops.step(1)
        XCTAssertEqual(stops.tap(), .sheet(c.cards[1]))
        XCTAssertEqual(c.cards[1].session.name, "rate-limits")
        stops.step(3)
        XCTAssertEqual(stops.tap(), .openSession(c.other[0].session))
    }

    func testHoldOpensTheSession() throws {
        let c = try vector()
        var stops = HeadStops(groups: c.groups(), open: [], other: c.other)
        XCTAssertEqual(stops.hold(), .openSession(c.cards[0].session))
        XCTAssertEqual(c.cards[0].session.name, "ios-native-list")
        stops.step(1)
        XCTAssertEqual(stops.hold(), .openSession(c.cards[1].session))
    }

    func testANewHighlightIsClampedToTheStops() throws {
        let c = try vector()
        XCTAssertEqual(HeadStops(groups: c.groups(), open: [], other: c.other, index: 40).index, 7)
        XCTAssertEqual(HeadStops(groups: c.groups(), open: [], other: c.other, index: -3).index, 0)
    }
}
