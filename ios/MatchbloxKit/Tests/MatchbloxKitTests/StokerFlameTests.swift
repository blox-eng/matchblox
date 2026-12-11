import XCTest
@testable import MatchbloxKit

final class StokerFlameTests: XCTestCase {
    func testBaseSizes() {
        XCTAssertEqual(StokerFlame.size(.rest), 0)
        XCTAssertEqual(StokerFlame.size(.listen), 0.5)
        XCTAssertEqual(StokerFlame.size(.work), 0.72)
        XCTAssertEqual(StokerFlame.size(.speak), 0.9)
    }

    func testOneMotionEach() {
        XCTAssertEqual(StokerFlame.motion(for: .listen, reduceMotion: false),
                       .init(part: .flame, from: 1, to: 1.04, period: 3.0))
        XCTAssertEqual(StokerFlame.motion(for: .work, reduceMotion: false),
                       .init(part: .flame, from: 1, to: 1.07, period: 1.6))
        XCTAssertEqual(StokerFlame.motion(for: .rest, reduceMotion: false),
                       .init(part: .ember, from: 0.55, to: 1, period: 4.2))
        XCTAssertNil(StokerFlame.motion(for: .speak, reduceMotion: false), "speaking moves with the words, not a loop")
    }

    func testWordPulseIsBounded() {
        XCTAssertEqual(StokerFlame.wordPulse(length: 0), 1)
        XCTAssertEqual(StokerFlame.wordPulse(length: -3), 1)
        XCTAssertLessThanOrEqual(StokerFlame.wordPulse(length: 40), 1.14)
        XCTAssertLessThanOrEqual(StokerFlame.wordPulse(length: 10_000), 1.14)
        XCTAssertGreaterThan(StokerFlame.wordPulse(length: 5), 1)
        XCTAssertLessThan(StokerFlame.wordPulse(length: 2), StokerFlame.wordPulse(length: 12))
    }

    func testReduceMotionStopsEverything() {
        for state in [StokerFace.State.rest, .listen, .work, .speak] {
            XCTAssertNil(StokerFlame.motion(for: state, reduceMotion: true))
        }
        XCTAssertEqual(StokerFlame.size(.work), 0.72, "the size still shows the state")
        XCTAssertEqual(StokerFlame.wordPulse(length: 12, reduceMotion: true), 1)
    }
}
