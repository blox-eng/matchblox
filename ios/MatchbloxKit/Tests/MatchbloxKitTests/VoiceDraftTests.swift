import XCTest
@testable import MatchbloxKit

final class VoiceDraftTests: XCTestCase {
    private func previewing(_ text: String, on target: String) -> VoiceDraft {
        var draft = VoiceDraft()
        draft.press(target: target, allowed: true)
        draft.heard(text)
        draft.release()
        return draft
    }

    func testPressListensToTheTarget() {
        var draft = VoiceDraft()
        draft.press(target: "%1", allowed: true)
        XCTAssertEqual(draft.state, .listening(target: "%1"))
    }

    func testReleaseShowsThePreview() {
        XCTAssertEqual(previewing("run the tests", on: "%1").state, .preview(text: "run the tests", target: "%1"))
    }

    func testTheLastHeardTextWins() {
        var draft = VoiceDraft()
        draft.press(target: "%1", allowed: true)
        draft.heard("run the")
        draft.heard("run the tests")
        draft.release()
        XCTAssertEqual(draft.state, .preview(text: "run the tests", target: "%1"))
    }

    func testSendReturnsCleanTextOnce() {
        var draft = previewing("run the tests", on: "%1")
        let sent = draft.send()
        XCTAssertEqual(sent?.text, "run the tests")
        XCTAssertEqual(sent?.target, "%1")
        XCTAssertEqual(draft.state, .idle)
        XCTAssertNil(draft.send())
    }

    func testEscDrops() {
        var draft = previewing("run the tests", on: "%1")
        draft.drop()
        XCTAssertEqual(draft.state, .idle)
        XCTAssertNil(draft.send())
    }

    func testChangingTargetDropsThePreview() {
        var draft = previewing("run the tests", on: "%1")
        draft.targetChanged(to: "%2")
        XCTAssertEqual(draft.state, .idle)
        XCTAssertNil(draft.send())
    }

    func testChangingTargetWhileListeningStops() {
        var draft = VoiceDraft()
        draft.press(target: "%1", allowed: true)
        draft.heard("run")
        draft.targetChanged(to: nil)
        XCTAssertEqual(draft.state, .idle)
        draft.release()
        XCTAssertEqual(draft.state, .idle)
    }

    func testCleanStripsControlCharacters() {
        XCTAssertEqual(VoiceDraft.clean("run\nthe\u{1b}[A tests\r"), "run the [A tests")
        XCTAssertEqual(VoiceDraft.clean("  a\t\tb  "), "a b")
        XCTAssertEqual(VoiceDraft.clean("\u{7f}\u{0}"), "")
    }

    func testSendNeverCarriesAControlCharacter() {
        var draft = previewing("yes\r\nrm", on: "%1")
        XCTAssertEqual(draft.send()?.text, "yes rm")
    }

    func testNoTargetRefuses() {
        var draft = VoiceDraft()
        draft.press(target: nil, allowed: true)
        XCTAssertEqual(draft.state, .refused("Select a session first"))
    }

    func testDeniedNamesTheFix() {
        var draft = VoiceDraft()
        draft.press(target: "%1", allowed: false)
        XCTAssertEqual(
            draft.state,
            .refused("Turn on Microphone and Speech Recognition for matchblox in System Settings › Privacy & Security")
        )
    }

    func testEmptySpeechReturnsToIdle() {
        var draft = VoiceDraft()
        draft.press(target: "%1", allowed: true)
        draft.heard(" \n ")
        draft.release()
        XCTAssertEqual(draft.state, .idle)
    }

    func testHeardOutsideListeningIsIgnored() {
        var draft = previewing("run the tests", on: "%1")
        draft.heard("something else")
        XCTAssertEqual(draft.state, .preview(text: "run the tests", target: "%1"))
    }
}
