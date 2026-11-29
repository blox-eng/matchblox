import XCTest
import MatchbloxKit

/// A host Pocket reached before is tried again for as long as the console is on screen: iOS
/// brings its network back after Pocket is active, and a phone moves between networks. Only a
/// failure that needs the person leaves the console.
final class QuietRetryTests: XCTestCase {
    private let start = ContinuousClock.now

    func testAKnownHostIsTriedAgainAfter1Then2Then4Then8ThenEvery10Seconds() {
        var quiet = QuietRetry(reachedBefore: true)
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start), .retry(after: .seconds(1), says: false))
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start + .seconds(1)), .retry(after: .seconds(2), says: false))
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start + .seconds(3)), .retry(after: .seconds(4), says: false))
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start + .seconds(7)), .retry(after: .seconds(8), says: false))
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start + .seconds(15)), .retry(after: .seconds(10), says: false))
        XCTAssertEqual(quiet.next(after: .closed("eof"), at: start + .seconds(25)), .retry(after: .seconds(10), says: true))
    }

    func testAnUnreachableKnownHostIsTriedAgain() {
        var quiet = QuietRetry(reachedBefore: true)
        XCTAssertEqual(quiet.next(after: .unreachable, at: start), .retry(after: .seconds(1), says: false))
    }

    func testPast20SecondsItSaysSoAndNeverGivesUp() {
        var quiet = QuietRetry(reachedBefore: true)
        _ = quiet.next(after: .unreachable, at: start)
        XCTAssertEqual(quiet.next(after: .unreachable, at: start + .seconds(20)), .retry(after: .seconds(2), says: true))
        for minute in 1...60 {
            guard case .retry(_, says: true) = quiet.next(after: .unreachable, at: start + .seconds(60 * minute)) else {
                return XCTFail("gave up after \(minute) minutes")
            }
        }
    }

    func testAChangedHostKeyOrARefusedKeyLeavesTheConsoleAtOnce() {
        var changed = QuietRetry(reachedBefore: true)
        XCTAssertEqual(changed.next(after: .hostKeyChanged, at: start), .leave)
        var refused = QuietRetry(reachedBefore: true)
        XCTAssertEqual(refused.next(after: .refused, at: start), .leave)
    }

    /// A host never reached may have a wrong address: the Reach screen is where it is fixed.
    func testAHostNeverReachedLeavesForTheReachScreen() {
        var quiet = QuietRetry(reachedBefore: false)
        XCTAssertEqual(quiet.next(after: .unreachable, at: start), .leave)
    }
}
