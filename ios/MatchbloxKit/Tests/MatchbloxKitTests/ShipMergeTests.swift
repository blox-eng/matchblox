import XCTest
@testable import MatchbloxKit

final class ShipMergeTests: XCTestCase {
    private func ship(_ edit: (inout ChatShip) -> Void = { _ in }) -> ChatShip {
        var s = ChatShip()
        (s.isIn, s.place, s.can, s.first) = (true, 1, true, true)
        (s.repo, s.number, s.title, s.base, s.head) = ("acme/web", 214, "Export", "main", "4f1c2ab99d")
        s.checks = "30 checks passed"
        edit(&s)
        return s
    }

    private func merge(_ edit: (inout ChatShip) -> Void = { _ in }) -> ShipMerge? {
        ShipMerge(session: "kindle-web", id: "a1", pane: "%1", ship: ship(edit))
    }

    func testTheSheetSaysWhatMerges() throws {
        let m = try XCTUnwrap(merge())
        XCTAssertEqual(m.label, "Merge #214")
        XCTAssertEqual(m.title, "Export")
        XCTAssertEqual(m.lines, ["acme/web · into main", "commit 4f1c2ab", "30 checks passed"])
        XCTAssertNil(merge { $0.can = false })
        XCTAssertNil(merge { $0.first = false })
        XCTAssertNil(merge { $0.head = "" }, "with no commit the desk could not pin it")
    }

    /// Hostile: nothing leaves before the owner's check passes, and the act names the commit
    /// that the sheet showed.
    func testNothingIsSentBeforeTheCheck() async throws {
        let m = try XCTUnwrap(merge())
        var log = ReviewLog()
        let refused = await m.run(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: false, log: log))
        XCTAssertEqual(refused, .refused(ShipMerge.checkName + " did not pass · nothing merged"))
        var lines = await log.lines
        XCTAssertEqual(lines, ["check"])

        log = ReviewLog()
        let merged = await m.run(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(merged, .merged)
        lines = await log.lines
        XCTAssertEqual(lines, ["check", "act merge:"])
        let acts = await log.acts
        XCTAssertEqual(acts, [PhoneAct(recID: "merge:%1", text: #"{"base":"main","head":"4f1c2ab99d","number":214,"repo":"acme/web"}"#, confirm: "y", id: "a1")])
        let reasons = await log.reasons
        XCTAssertEqual(reasons, ["Merge #214 of acme/web into main."])
    }

    /// Each end has its own sign, and none shows before the end.
    func testEachEndHasItsSign() throws {
        var m = try XCTUnwrap(merge())
        XCTAssertNil(m.sign)
        XCTAssertTrue(m.begin())
        XCTAssertNil(m.sign)
        for (end, sign) in [(ShipMerge.Phase.merged, "✓"), (.refused("no"), "✗"), (.unknown("no answer"), "!")] {
            m.end(end)
            XCTAssertEqual(m.sign, sign)
        }
    }

    func testARefusalIsTheDesksWords() async throws {
        let m = try XCTUnwrap(merge())
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("merge:", with: .refused("#214 changed since you looked. Open it again, then merge."))
        let end = await m.run(via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(end, .refused("#214 changed since you looked. Open it again, then merge."))
    }

    /// The desk's gh was cut off: that is no refusal, and no second merge is offered.
    func testGitHubsLostAnswerIsNotARefusal() async throws {
        let m = try XCTUnwrap(merge())
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("merge:", with: .refused("No answer from GitHub. Check #214 before you try again."))
        let end = await m.run(via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(end, .unknown("No answer from GitHub. Check #214 before you try again."))
        await host.answer("merge:", with: .refused("In GitHub's queue: #214 merges there."))
        let queued = await m.run(via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(queued, .unknown("In GitHub's queue: #214 merges there."))
    }

    /// Hostile: the link drops after the check. The merge may have run, so the sheet neither
    /// says merged nor offers it again.
    func testALostAnswerIsNotMerged() async throws {
        var m = try XCTUnwrap(merge())
        let log = ReviewLog()
        let end = await m.run(via: StubReviewHost(name: "desk", log: log, reachable: false), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(end, .unknown("No answer from desk. Check #214 before you try again."))
        XCTAssertTrue(m.begin())
        m.end(end)
        XCTAssertFalse(m.canMerge)
        XCTAssertFalse(m.says.contains("Merged"))
    }

    /// Hostile: two taps are one merge.
    func testASecondTapDoesNothing() throws {
        var m = try XCTUnwrap(merge())
        XCTAssertTrue(m.begin())
        XCTAssertFalse(m.begin())
        XCTAssertEqual(m.says, "Merging #214…")
        m.end(.merged)
        XCTAssertFalse(m.begin())
        XCTAssertEqual(m.says, "Merged #214")
        m.end(.refused("Base branch was modified."))
        XCTAssertTrue(m.begin(), "after a refusal the builder can try again")
    }
}
