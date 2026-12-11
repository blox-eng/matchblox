import XCTest
@testable import MatchbloxKit

final class StokerFaceTests: XCTestCase {
    func testPressListensAndTicks() {
        var face = StokerFace()
        XCTAssertEqual(face.press(), .tick)
        XCTAssertEqual(face.state, .listen)
    }

    func testReleaseWithWordsWorks() {
        var face = StokerFace()
        face.press()
        let step = face.release(heard: "who waits")
        XCTAssertTrue(step.wantsAnswer)
        XCTAssertEqual(step.feel, .none)
        XCTAssertEqual(face.state, .work)
    }

    func testReleaseWithNoWordsRestsQuietly() {
        var face = StokerFace()
        face.press()
        let step = face.release(heard: "  \n")
        XCTAssertFalse(step.wantsAnswer)
        XCTAssertEqual(face.state, .rest)
    }

    func testAnswerSpeaksThenRests() {
        var face = StokerFace()
        face.press()
        face.release(heard: "who waits")
        XCTAssertEqual(face.answered(), .none)
        XCTAssertEqual(face.state, .speak)
        XCTAssertEqual(face.spoke(), .pulse)
        XCTAssertEqual(face.state, .rest)
    }

    func testPressWhileSpeakingCutsIn() {
        var face = StokerFace()
        face.press()
        face.release(heard: "who waits")
        face.answered()
        XCTAssertEqual(face.press(), .tick)
        XCTAssertEqual(face.state, .listen)
    }

    func testNeedsYouNeverGrowsTheFlame() {
        var face = StokerFace()
        XCTAssertNil(face.line)
        XCTAssertEqual(face.setNeedsYou(true), .twoTaps)
        XCTAssertEqual(face.state, .rest)
        XCTAssertEqual(face.line, "A session needs you")
        XCTAssertEqual(face.setNeedsYou(true), .none, "no second tap while it still waits")
        face.press()
        XCTAssertNil(face.line, "the line shows only at rest")
        XCTAssertEqual(face.setNeedsYou(false), .none)
    }

    func testCancelStopsListeningWithoutAnAnswer() {
        var face = StokerFace()
        face.press()
        face.cancel()
        XCTAssertEqual(face.state, .rest)
    }
}
