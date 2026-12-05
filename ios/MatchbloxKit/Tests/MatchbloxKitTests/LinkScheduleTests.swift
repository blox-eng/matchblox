import XCTest
import MatchbloxKit

/// One link per computer carries the Needs you feed and every open pane: its clock decides when
/// it dials, pings, dims and hangs up.
final class LinkScheduleTests: XCTestCase {
    private let t = ContinuousClock.now

    func testForegroundConnects() {
        var link = LinkSchedule()
        XCTAssertEqual(link.on(.foreground, at: t), [.dial])
    }

    func testBackgroundKeepsTheLink30s() {
        var link = live(at: t)
        XCTAssertEqual(link.on(.background, at: t), [])
        for s in 1...29 {
            _ = link.on(.heard, at: t + .seconds(s))
            XCTAssertFalse(link.tick(at: t + .seconds(s)).contains(.hangUp), "hung up at \(s) s")
        }
        XCTAssertEqual(link.tick(at: t + .seconds(29)), [])
        XCTAssertEqual(link.tick(at: t + .seconds(30)), [.hangUp])
    }

    func testForegroundProbesAndResetsTheBackoff() {
        var link = LinkSchedule()
        _ = link.on(.foreground, at: t)
        XCTAssertEqual(link.on(.dialFailed(.unreachable), at: t), [])
        XCTAssertEqual(link.tick(at: t + .seconds(1)), [.dial])
        XCTAssertEqual(link.on(.dialFailed(.unreachable), at: t + .seconds(1)), [])
        XCTAssertEqual(link.tick(at: t + .seconds(3)), [.dial])
        XCTAssertEqual(link.on(.dialFailed(.unreachable), at: t + .seconds(3)), [])
        XCTAssertEqual(link.tick(at: t + .seconds(7)), [.dial])
        _ = link.on(.dialed, at: t + .seconds(7))
        _ = link.on(.background, at: t + .seconds(8))

        XCTAssertEqual(link.on(.foreground, at: t + .seconds(9)), [.ping])
        XCTAssertEqual(link.tick(at: t + .seconds(10)), [])
        XCTAssertEqual(link.tick(at: t + .seconds(11)), [.dial])

        XCTAssertEqual(link.on(.dialFailed(.unreachable), at: t + .seconds(11)), [])
        XCTAssertEqual(link.tick(at: t + .seconds(12)), [.dial], "the backoff starts again at 1 s")
    }

    func testAPongKeepsTheLink() {
        var link = live(at: t)
        XCTAssertEqual(link.on(.foreground, at: t), [.ping])
        _ = link.on(.pong, at: t + .seconds(1))
        XCTAssertEqual(link.tick(at: t + .seconds(2)), [])
    }

    func testSilenceIsDeadAt12s() {
        var link = live(at: t)
        _ = link.on(.heard, at: t)
        XCTAssertEqual(link.tick(at: t + .seconds(11)), [.ping])
        XCTAssertEqual(link.tick(at: t + .seconds(12)), [.dead, .dial])
    }

    func testRetryIsCappedAt2sWhileASessionShows() {
        XCTAssertEqual(waits(sessionShown: true, count: 4), [.seconds(1), .seconds(2), .seconds(2), .seconds(2)])
        XCTAssertEqual(waits(sessionShown: false, count: 5), [.seconds(1), .seconds(2), .seconds(4), .seconds(8), .seconds(10)])
    }

    /// A session that opens during a long wait cuts it to 2 s: Opening… never sits 10 s.
    func testASessionShownCutsALongWaitTo2s() {
        var link = LinkSchedule()
        _ = link.on(.foreground, at: t)
        var now = t
        for _ in 0..<5 {
            _ = link.on(.dialFailed(.unreachable), at: now)
            while link.tick(at: now) != [.dial] { now += .milliseconds(100) }
        }
        _ = link.on(.dialFailed(.unreachable), at: now)
        XCTAssertEqual(link.tick(at: now + .seconds(3)), [], "the wait is past 2 s before a session shows")
        _ = link.on(.sessionShown(true), at: now + .seconds(3))
        XCTAssertEqual(link.tick(at: now + .milliseconds(4900)), [])
        XCTAssertEqual(link.tick(at: now + .seconds(5)), [.dial], "the session's wait ends 2 s after it shows")
    }

    func testPathBackDialsAtOnce() {
        var link = LinkSchedule()
        _ = link.on(.foreground, at: t)
        _ = link.on(.dialFailed(.unreachable), at: t)
        XCTAssertEqual(link.on(.pathSatisfied, at: t + .milliseconds(300)), [.dial])
        XCTAssertEqual(link.tick(at: t + .seconds(1)), [], "dialed once, not again at the wait's end")
    }

    func testPingEvery5s() {
        var link = live(at: t)
        XCTAssertEqual(link.tick(at: t + .seconds(5)), [.ping])
        _ = link.on(.heard, at: t + .seconds(6))
        XCTAssertEqual(link.tick(at: t + .seconds(10)), [.ping])

        _ = link.on(.background, at: t + .seconds(10))
        for s in stride(from: 15, through: 35, by: 5) {
            _ = link.on(.heard, at: t + .seconds(s - 4))
            XCTAssertEqual(link.tick(at: t + .seconds(s)), [.ping], "in the background grace at \(s) s")
        }
        XCTAssertEqual(link.tick(at: t + .seconds(40)), [.hangUp])
        XCTAssertEqual(link.tick(at: t + .seconds(45)), [], "no ping once hung up")

        var waiting = LinkSchedule()
        _ = waiting.on(.foreground, at: t)
        _ = waiting.on(.dialFailed(.unreachable), at: t)
        XCTAssertEqual(waiting.tick(at: t + .milliseconds(900)), [], "no ping while the link is down")
    }

    func testARefusedOrChangedKeyStopsUntilTryAgain() {
        for failure in [ConnectFailure.refused, .hostKeyChanged] {
            var link = LinkSchedule()
            _ = link.on(.foreground, at: t)
            XCTAssertEqual(link.on(.dialFailed(failure), at: t), [.stop(failure)])
            XCTAssertEqual(link.tick(at: t + .seconds(60)), [])
            XCTAssertEqual(link.on(.pathSatisfied, at: t + .seconds(60)), [])
            XCTAssertEqual(link.on(.tryAgain, at: t + .seconds(61)), [.dial])
        }
    }

    private func live(at instant: ContinuousClock.Instant) -> LinkSchedule {
        var link = LinkSchedule()
        _ = link.on(.foreground, at: instant)
        _ = link.on(.dialed, at: instant)
        return link
    }

    private func waits(sessionShown: Bool, count: Int) -> [Duration] {
        var link = LinkSchedule()
        _ = link.on(.sessionShown(sessionShown), at: t)
        _ = link.on(.foreground, at: t)
        var now = t
        var waits: [Duration] = []
        for _ in 0..<count {
            _ = link.on(.dialFailed(.unreachable), at: now)
            var wait = Duration.zero
            while link.tick(at: now + wait) != [.dial], wait < .seconds(60) {
                wait += .milliseconds(100)
            }
            waits.append(wait)
            now += wait
        }
        return waits
    }
}
