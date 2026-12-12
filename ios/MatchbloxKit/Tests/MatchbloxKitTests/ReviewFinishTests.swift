import XCTest
@testable import MatchbloxKit

final class ReviewFinishTests: XCTestCase {
    func testOkWithCommentsSaysItDiscardsThemAndAsksAConfirm() {
        let finish = ReviewSample.finish(comments: 2)
        XCTAssertEqual(finish.okLabel, "discard 2 comments and push")
        XCTAssertTrue(finish.asksConfirm)
        XCTAssertEqual(finish.sendLabel, "send 2 comments to api-fix")

        let one = ReviewSample.finish(comments: 1)
        XCTAssertEqual(one.okLabel, "discard 1 comment and push")
        XCTAssertEqual(one.sendLabel, "send 1 comment to api-fix")

        let none = ReviewSample.finish(comments: 0)
        XCTAssertEqual(none.okLabel, "ok to push")
        XCTAssertFalse(none.asksConfirm)
    }

    func testSendAsksTheCheckBeforeTheAct() async throws {
        let log = ReviewLog()
        let outcome = await ReviewSample.finish(comments: 2)
            .send(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .done("2 comments sent to api-fix"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-send:"])
        let acts = await log.acts
        let act = try XCTUnwrap(acts.first)
        XCTAssertEqual(act.recID, "review-send:%3")
        XCTAssertEqual(try ReviewSample.text(act)["head"] as? String, "3f9a2c1d")
    }

    func testOkAsksTheCheckBeforeTheAct() async {
        let log = ReviewLog()
        let outcome = await ReviewSample.finish(comments: 0)
            .ok(typed: "", via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .done("ok to push sent to api-fix"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-ok:"])
    }

    func testOkWithCommentsTypesYesThenChecksThenDiscardsThenOks() async throws {
        let log = ReviewLog()
        let outcome = await ReviewSample.finish(comments: 2)
            .ok(typed: "yes", via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .done("ok to push sent to api-fix"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-discard:", "act review-ok:"])
        let acts = await log.acts
        let discard = try XCTUnwrap(acts.first)
        XCTAssertEqual(try ReviewSample.text(discard)["typed"] as? String, "yes")
    }

    /// A held push's card goes for good with a dismiss: the check first, then the act with the
    /// push the comments read named. The push itself still waits.
    func testDismissDropsAHeldPushsCard() async throws {
        let log = ReviewLog()
        let finish = ReviewSample.finish(comments: 0)
        XCTAssertTrue(finish.canDismiss)
        let outcome = await finish.dismiss(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .done("api-fix's card is dismissed · the push still waits"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-dismiss:"])
        let acts = await log.acts
        let act = try XCTUnwrap(acts.first)
        XCTAssertEqual(act.recID, "review-dismiss:%3")
        let text = try ReviewSample.text(act)
        XCTAssertEqual(text["branch"] as? String, "api-fix")
        XCTAssertEqual(text["over"] as? String, "9e8d7c6b")
        XCTAssertEqual(text["head"] as? String, "3f9a2c1d")
    }

    /// Only a push that waits has a card to dismiss; a pushed head with no review has none.
    func testOnlyAWaitingCardIsDismissed() async {
        var card = ReviewSample.card
        card.state = "pushed-unreviewed"
        let finish = ReviewFinish(card: card, shown: ReviewSample.shown, comments: ReviewComments(pushFor: ReviewSample.push))
        XCTAssertFalse(finish.canDismiss)
        let log = ReviewLog()
        let outcome = await finish.dismiss(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("only the card of a held push is dismissed"))
        let lines = await log.lines
        XCTAssertEqual(lines, [])
    }

    func testAFailedCheckSendsNothing() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        let failed = StubOwnerCheck(passes: false, log: log)
        let sent = await ReviewSample.finish(comments: 2).send(via: host, check: failed)
        let ok = await ReviewSample.finish(comments: 2).ok(typed: "yes", via: host, check: failed)
        XCTAssertEqual(sent, .notChecked)
        XCTAssertEqual(ok, .notChecked)
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "check"])
    }

    func testTheHostsRefusalIsShownAsItSaysIt() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("review-ok:", with: .refused("api-fix has a newer commit · review it first"))
        let outcome = await ReviewSample.finish(comments: 0).ok(typed: "", via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("api-fix has a newer commit · review it first"))
    }

    func testARefusedDiscardSendsNoOk() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("review-discard:", with: .refused("review: type yes to discard the comments"))
        let outcome = await ReviewSample.finish(comments: 2).ok(typed: "yes", via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("review: type yes to discard the comments"))
        let lines = await log.lines
        XCTAssertEqual(lines, ["check", "act review-discard:"])
    }

    func testNoCommentsSendsNothing() async {
        let log = ReviewLog()
        let outcome = await ReviewSample.finish(comments: 0)
            .send(via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(outcome, .refused("no comments to send"))
        let lines = await log.lines
        XCTAssertEqual(lines, [])
    }

    /// A ready branch is already on the remote: the finish approves it, it pushes nothing (#618).
    func testReadyWords() async {
        let push = ReviewFor(branch: "docs-quick-start", remote: "origin", url: "t:0a1b2c3d", over: "3f9a2c1d")
        let none = ReviewSample.finish(comments: 0, push: push, card: ReviewSample.readyCard)
        XCTAssertEqual(none.okLabel, "approve")
        XCTAssertEqual(none.okNote, "Face ID comes next. docs gets the review ok line.")
        XCTAssertFalse(none.canDismiss)
        XCTAssertEqual(ReviewSample.finish(comments: 2, push: push, card: ReviewSample.readyCard).okLabel, "discard 2 comments and approve")

        let log = ReviewLog()
        _ = await none.ok(typed: "", via: StubReviewHost(log: log), check: StubOwnerCheck(passes: true, log: log))
        let reasons = await log.reasons
        XCTAssertEqual(reasons, ["Approve docs-quick-start."])

        let held = ReviewSample.finish(comments: 0)
        XCTAssertEqual(held.okLabel, "ok to push")
        XCTAssertEqual(held.okNote, "Face ID comes next. The agent pushes on the review ok line.")
        let heldLog = ReviewLog()
        _ = await held.ok(typed: "", via: StubReviewHost(log: heldLog), check: StubOwnerCheck(passes: true, log: heldLog))
        let heldReasons = await heldLog.reasons
        XCTAssertEqual(heldReasons, ["Push api-fix."])
    }
}
