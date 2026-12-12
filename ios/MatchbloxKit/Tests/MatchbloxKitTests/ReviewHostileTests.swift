import XCTest
@testable import MatchbloxKit

/// Surface: authentication. An ok to push leaves Pocket only after a passed Face ID check, and
/// only for the head the owner saw: never the head of a newer snapshot, never with no push read.
final class ReviewHostileTests: XCTestCase {
    func testNoOkWithoutAPassedCheck() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        for comments in [0, 2] {
            let outcome = await ReviewSample.finish(comments: comments)
                .ok(typed: "yes", via: host, check: StubOwnerCheck(passes: false, log: log))
            XCTAssertEqual(outcome, .notChecked)
        }
        let acts = await log.acts
        XCTAssertTrue(acts.isEmpty, "a failed check sent \(acts.map(\.recID))")
    }

    func testOkIsForTheHeadShownNotTheCardsNewerHead() async throws {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        var card = ReviewSample.card
        card.head = "77aa88bb"
        let finish = ReviewFinish(card: card, shown: ReviewSample.shown, comments: ReviewComments(pushFor: ReviewSample.push))

        let outcome = await finish.ok(typed: "", via: host, check: StubOwnerCheck(passes: true, log: log))

        XCTAssertEqual(outcome, .done("ok to push sent to api-fix"))
        let acts = await log.acts
        XCTAssertEqual(acts.map(\.recID), ["review-ok:%3"])
        let text = try ReviewSample.text(XCTUnwrap(acts.first))
        XCTAssertEqual(text["head"] as? String, "3f9a2c1d")
        XCTAssertEqual(text["dir"] as? String, "t:9f8e7d6c")
        XCTAssertEqual(text["url"] as? String, "t:0a1b2c3d")
        XCTAssertEqual(text["over"] as? String, "9e8d7c6b")
    }

    func testNoOkWithoutTheHeadOrThePushItIsFor() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        let check = StubOwnerCheck(passes: true, log: log)

        let noPush = await ReviewSample.finish(comments: 0, push: nil).ok(typed: "", via: host, check: check)
        XCTAssertEqual(noPush, .refused("api-fix changed · review it again"))

        var blank = ReviewSample.shown
        blank.review.head = ""
        let noHead = await ReviewFinish(card: ReviewSample.card, shown: blank, comments: ReviewComments(pushFor: ReviewSample.push))
            .ok(typed: "", via: host, check: check)
        XCTAssertEqual(noHead, .refused("api-fix changed · review it again"))

        let lines = await log.lines
        XCTAssertEqual(lines, [], "nothing is checked or sent for a push that is not known")
    }

    func testCommentsAreNotDiscardedWithoutATypedYes() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        for typed in ["", "y", "YES ", "no"] {
            let outcome = await ReviewSample.finish(comments: 2).ok(typed: typed, via: host, check: StubOwnerCheck(passes: true, log: log))
            XCTAssertEqual(outcome, .needsYes, typed)
        }
        let lines = await log.lines
        XCTAssertEqual(lines, [])
    }

    // MARK: A branch ready for review (#618)

    /// An approve names the push the comments read gave, byte for byte, and only after the check.
    func testReadyOkSendsTheReadsPushForUnchanged() async throws {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        let push = ReviewFor(branch: "docs-quick-start", remote: "origin", url: "t:0a1b2c3d", over: "3f9a2c1d")
        let finish = ReviewSample.finish(comments: 0, push: push, card: ReviewSample.readyCard)

        let outcome = await finish.ok(typed: "", via: host, check: StubOwnerCheck(passes: true, log: log))

        XCTAssertEqual(outcome, .done("docs-quick-start approved · docs gets the review ok line"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-ok:"], "the check comes before any act")
        let acts = await log.acts
        let text = try ReviewSample.text(XCTUnwrap(acts.first))
        XCTAssertEqual(text["branch"] as? String, "docs-quick-start")
        XCTAssertEqual(text["url"] as? String, "t:0a1b2c3d")
        XCTAssertEqual(text["over"] as? String, "3f9a2c1d")
        XCTAssertEqual(text["head"] as? String, "3f9a2c1d")
    }

    /// The check names the card's branch: a push read for another branch is not approved under
    /// that name. Nothing is checked or sent.
    func testReadyOkForAnotherBranchIsRefused() async {
        let log = ReviewLog()
        let push = ReviewFor(branch: "main", remote: "origin", url: "t:0a1b2c3d", over: "3f9a2c1d")
        let finish = ReviewSample.finish(comments: 0, push: push, card: ReviewSample.readyCard)
        let outcome = await finish.ok(typed: "", via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("docs changed · review it again"))
        let lines = await log.lines
        XCTAssertEqual(lines, [], "no check and no act for a branch the check would not name")
    }

    /// With no push read, a ready branch is not approved: nothing is checked or sent.
    func testReadyOkWithNoPushForIsRefused() async {
        let log = ReviewLog()
        let finish = ReviewSample.finish(comments: 0, push: nil, card: ReviewSample.readyCard)
        let outcome = await finish.ok(typed: "", via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("docs changed · review it again"))
        let lines = await log.lines
        XCTAssertEqual(lines, [])
    }
}
