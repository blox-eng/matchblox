import XCTest
@testable import MatchbloxKit

final class VoiceDraftTests: XCTestCase {
    /// A hold that was allowed, heard `text` and was let go, finished.
    private func previewing(_ text: String, on target: String) -> VoiceDraft {
        var draft = VoiceDraft()
        let hold = draft.press(target: target)!
        XCTAssertTrue(draft.permit(true, for: hold))
        draft.heard(text, for: hold)
        XCTAssertEqual(draft.release(), hold)
        draft.finished(hold)
        return draft
    }

    func testPressListensToTheTarget() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        XCTAssertTrue(draft.permit(true, for: hold))
        XCTAssertEqual(draft.state, .listening(target: "%1"))
        XCTAssertTrue(draft.isLive(hold))
    }

    func testReleaseShowsThePreview() {
        XCTAssertEqual(previewing("run the tests", on: "%1").state, .preview(text: "run the tests", target: "%1"))
    }

    func testTheLastHeardTextWins() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        _ = draft.permit(true, for: hold)
        draft.heard("run the", for: hold)
        draft.heard("run the tests", for: hold)
        _ = draft.release()
        draft.finished(hold)
        XCTAssertEqual(draft.state, .preview(text: "run the tests", target: "%1"))
    }

    func testWordsHeardAfterTheKeyIsLetGoStillCount() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        _ = draft.permit(true, for: hold)
        _ = draft.release()
        XCTAssertEqual(draft.state, .finishing(target: "%1"))
        draft.heard("run the tests", for: hold)
        draft.finished(hold)
        XCTAssertEqual(draft.state, .preview(text: "run the tests", target: "%1"))
    }

    // The review's Critical: a key let go while macOS asks for the microphone must never record.
    func testReleaseBeforePermissionNeverRecords() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        XCTAssertNil(draft.release())
        XCTAssertEqual(draft.state, .idle)
        XCTAssertFalse(draft.permit(true, for: hold))
        XCTAssertFalse(draft.isLive(hold))
        XCTAssertEqual(draft.state, .idle)
    }

    func testAnOldFinishNeverEndsANewerHold() {
        var draft = VoiceDraft()
        let first = draft.press(target: "%1")!
        _ = draft.permit(true, for: first)
        draft.heard("old", for: first)
        _ = draft.release()
        let second = draft.press(target: "%1")!
        _ = draft.permit(true, for: second)
        draft.finished(first)
        draft.heard("stale", for: first)
        XCTAssertEqual(draft.state, .listening(target: "%1"))
        XCTAssertFalse(draft.isLive(first))
        draft.heard("new", for: second)
        _ = draft.release()
        draft.finished(second)
        XCTAssertEqual(draft.state, .preview(text: "new", target: "%1"))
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
        let hold = draft.press(target: "%1")!
        _ = draft.permit(true, for: hold)
        draft.heard("run", for: hold)
        draft.targetChanged(to: nil)
        XCTAssertEqual(draft.state, .idle)
        XCTAssertFalse(draft.isLive(hold))
        XCTAssertNil(draft.release())
        draft.finished(hold)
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

    func testNoTargetRefusesBeforeAskingForTheMicrophone() {
        var draft = VoiceDraft()
        XCTAssertNil(draft.press(target: nil))
        XCTAssertEqual(draft.state, .refused("Select a session first"))
    }

    func testDeniedNamesTheFix() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        XCTAssertFalse(draft.permit(false, for: hold))
        XCTAssertEqual(
            draft.state,
            .refused("Turn on Microphone and Speech Recognition for matchblox in System Settings › Privacy & Security")
        )
    }

    func testEmptySpeechReturnsToIdle() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        _ = draft.permit(true, for: hold)
        draft.heard(" \n ", for: hold)
        _ = draft.release()
        draft.finished(hold)
        XCTAssertEqual(draft.state, .idle)
    }

    func testHeardOutsideAHoldIsIgnored() {
        var draft = previewing("run the tests", on: "%1")
        draft.heard("something else", for: 1)
        XCTAssertEqual(draft.state, .preview(text: "run the tests", target: "%1"))
    }

    // The owner's first run: the key "let go at once". A start that fails says why, and stays.
    func testAFailedStartSaysWhy() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        _ = draft.permit(true, for: hold)
        draft.failed("this Mac has no speech model for bg-BG", for: hold)
        XCTAssertEqual(draft.state, .refused("Voice could not start: this Mac has no speech model for bg-BG"))
        XCTAssertFalse(draft.isLive(hold))
    }

    func testAnOldFailureChangesNothing() {
        var draft = VoiceDraft()
        let first = draft.press(target: "%1")!
        _ = draft.permit(true, for: first)
        let second = draft.press(target: "%1")!
        _ = draft.permit(true, for: second)
        draft.failed("late", for: first)
        XCTAssertEqual(draft.state, .listening(target: "%1"))
    }
}

final class VoiceTypingTests: XCTestCase {
    func testTypedWordsNeverPressEnter() {
        let bytes = VoiceDraft.typed("run the tests\r\nnow\u{1b}", bracketed: false)
        XCTAssertEqual(String(decoding: bytes, as: UTF8.self), "run the tests now")
    }

    func testAProgramThatTakesPastesGetsAPaste() {
        let bytes = VoiceDraft.typed("ship it", bracketed: true)
        XCTAssertEqual(String(decoding: bytes, as: UTF8.self), "\u{1b}[200~ship it\u{1b}[201~")
    }

    func testNoWordsTypeNothing() {
        XCTAssertEqual(VoiceDraft.typed(" \r ", bracketed: true), [])
    }

    func testARefusalSaysWhyAndDropsTheWords() {
        var draft = VoiceDraft()
        let hold = draft.press(target: "%1")!
        XCTAssertTrue(draft.permit(true, for: hold))
        draft.refuse("It asks a question")
        XCTAssertEqual(draft.state, .refused("It asks a question"))
        XCTAssertFalse(draft.isLive(hold))
    }
}
