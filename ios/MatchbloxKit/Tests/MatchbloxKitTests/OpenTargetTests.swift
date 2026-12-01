import XCTest
@testable import MatchbloxKit

final class OpenTargetTests: XCTestCase {
    private let marks = ConsoleSignal(";marks")
    private func pane(_ p: String) -> ConsoleSignal { ConsoleSignal("claude;pane=\(p)") }

    /// A failed open, Try again and a reconnect open the tapped session again.
    func testTheTargetStaysUntilTheConsoleWasLive() {
        var open = OpenTarget(.id("0826bd707857"))
        open.connecting()
        XCTAssertFalse(open.ended())
        open.connecting()
        XCTAssertEqual(open.session, .id("0826bd707857"))
    }

    /// The console lands in the tapped pane: a reconnect opens it again. The console's marks
    /// before the jump do not count as leaving it.
    func testALandedTargetStaysWhileThePersonStaysInIt() {
        var open = OpenTarget(.number(12))
        open.connecting()
        open.becameLive()
        XCTAssertFalse(open.heard(marks))
        XCTAssertFalse(open.heard(pane("%1")))
        XCTAssertFalse(open.heard(pane("%1")))
        XCTAssertFalse(open.ended())
        XCTAssertEqual(open.session, .number(12))
    }

    /// The person went back to the list, or into another session: the next connect opens where
    /// the console is, not the first tapped session.
    func testLeavingTheLandedPaneEndsTheTarget() {
        for away in [marks, pane("%7")] {
            var open = OpenTarget(.id("0826bd707857"))
            open.connecting()
            open.becameLive()
            _ = open.heard(pane("%1"))
            XCTAssertTrue(open.heard(away))
            XCTAssertNil(open.session)
            XCTAssertFalse(open.heard(away))
        }
    }

    /// A live console where the open never landed (the session ended, or tmux sends no signal)
    /// keeps no target: "That session ended." does not come back on each return.
    func testALiveConnectionThatNeverLandedEndsTheTarget() {
        var open = OpenTarget(.id("0826bd707857"))
        open.connecting()
        open.becameLive()
        _ = open.heard(marks)
        XCTAssertTrue(open.ended())
        XCTAssertNil(open.session)
        XCTAssertFalse(open.ended())
    }

    /// A tap on the island sets a new target, landed nowhere yet.
    func testAJumpSetsANewTarget() {
        var open = OpenTarget(nil)
        XCTAssertFalse(open.heard(pane("%1")))
        open.jump(to: .number(3))
        open.connecting()
        open.becameLive()
        XCTAssertFalse(open.heard(pane("%4")))
        XCTAssertEqual(open.session, .number(3))
    }
}
