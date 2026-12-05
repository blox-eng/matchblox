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
}
