import XCTest
import MatchbloxKit

final class ReconnectDelayTests: XCTestCase {
    func testALongSessionWithOutputEndsAndWaitsForATap() {
        var delay = ReconnectDelay()
        XCTAssertEqual(delay.next(after: .seconds(60), sawOutput: true), .ended)
        XCTAssertEqual(delay.next(after: ReconnectDelay.steady, sawOutput: true), .ended)
    }

    func testThreeShortSessionsInARowStop() {
        var delay = ReconnectDelay()
        XCTAssertEqual(delay.next(after: .milliseconds(300), sawOutput: true), .reconnect(after: .seconds(1)))
        XCTAssertEqual(delay.next(after: .seconds(1), sawOutput: true), .reconnect(after: .seconds(2)))
        XCTAssertEqual(delay.next(after: .zero, sawOutput: true), .stop)
    }

    func testASessionWithNoOutputIsShort() {
        var delay = ReconnectDelay()
        XCTAssertEqual(delay.next(after: .seconds(60), sawOutput: false), .reconnect(after: .seconds(1)))
        XCTAssertEqual(delay.next(after: .seconds(60), sawOutput: false), .reconnect(after: .seconds(2)))
        XCTAssertEqual(delay.next(after: .seconds(60), sawOutput: false), .stop)
    }

    func testALongSessionResetsTheCount() {
        var delay = ReconnectDelay()
        _ = delay.next(after: .zero, sawOutput: false)
        _ = delay.next(after: .zero, sawOutput: false)
        XCTAssertEqual(delay.next(after: .seconds(30), sawOutput: true), .ended)
        XCTAssertEqual(delay.next(after: .zero, sawOutput: false), .reconnect(after: .seconds(1)))
    }

    func testStopsAtOnceMessage() {
        XCTAssertEqual(
            Opening.stopsAtOnceMessage(host: "ws-1"),
            "matchblox console on ws-1 stops at once. Run matchblox console on the host to see why, then tap Try again."
        )
    }

    /// A console that drew nothing, or only a stale tmux screen, left a blinking cursor with no
    /// way out but the host. The line counts down to Pocket's own try, then names the button.
    func testNoAnswerMessageCountsThenNamesTheFix() {
        XCTAssertEqual(
            Opening.noAnswerMessage(host: "ws-1", retryIn: 7),
            "matchblox on ws-1 doesn't answer. Trying again in 7 s."
        )
        XCTAssertEqual(
            Opening.noAnswerMessage(host: "ws-1", retryIn: nil),
            "matchblox on ws-1 still doesn't answer. Tap Try again."
        )
        XCTAssertEqual(Opening.answerWait, .seconds(15))
    }

    /// Pocket keeps trying on its own for 2 minutes from the first silence, then leaves it to
    /// the button: a console that never answers is not reopened forever. An answer resets it.
    func testPocketTriesOnItsOwnForTwoMinutesUntilAnAnswer() {
        var tries = NoAnswer()
        let first = ContinuousClock.now
        XCTAssertEqual(tries.count(at: first), 10)
        XCTAssertEqual(tries.count(at: first + .seconds(25)), 10)
        XCTAssertEqual(tries.count(at: first + .seconds(119)), 10)
        XCTAssertNil(tries.count(at: first + .seconds(120)))
        XCTAssertNil(tries.count(at: first + .seconds(500)))
        tries.answered()
        XCTAssertEqual(tries.count(at: first + .seconds(600)), 10)
        XCTAssertEqual(Opening.retryFor, .seconds(120))
    }

    func testEndedMessage() {
        XCTAssertEqual(Opening.endedMessage(host: "ws-1"), "matchblox console on ws-1 ended.")
    }
}
