import XCTest
@testable import MatchbloxKit

final class ReviewOfflineTests: XCTestCase {
    private let line = "build-box is not reached · the review stays in NEEDS YOU"

    func testAHostOutOfReachKeepsTheReviewWaiting() async {
        let log = ReviewLog()
        let host = StubReviewHost(name: "build-box", log: log, reachable: false)
        let check = StubOwnerCheck(passes: true, log: log)

        let loaded = await ReviewSession.load(ReviewSample.card, from: host)
        XCTAssertEqual(loaded, .unreached(line))
        let sent = await ReviewSample.finish(comments: 1).send(via: host, check: check)
        XCTAssertEqual(sent, .unreached(line))
        let ok = await ReviewSample.finish(comments: 0).ok(typed: "", via: host, check: check)
        XCTAssertEqual(ok, .unreached(line))
        let kept = await ReviewSession.keep(ReviewSample.comment(), card: ReviewSample.card, shown: ReviewSample.shown, via: host)
        XCTAssertEqual(kept, .unreached(line))
    }

    func testTheLineNamesTheHost() {
        XCTAssertEqual(ReviewSession.unreached(host: "desk"), "desk is not reached · the review stays in NEEDS YOU")
    }

    func testLoadReadsTheChangeThenItsComments() async throws {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        let vector = try ReviewWireTests.vector()
        await host.answer("review:", with: .answered(vector["review"]))
        await host.answer("review-comments:", with: .answered(vector["comments"]))

        let loaded = await ReviewSession.load(ReviewSample.card, from: host)
        guard case .ready(let shown, let comments) = loaded else { return XCTFail("loaded \(loaded)") }
        XCTAssertEqual(shown.review.head, "3f9a2c1d")
        XCTAssertEqual(comments.unsent.count, 1)
        let acts = await log.acts
        XCTAssertEqual(acts.map(\.recID), ["review:%3", "review-comments:%3"])
        XCTAssertEqual(try ReviewSample.text(acts[1])["dir"] as? String, "t:9f8e7d6c5b4a39281706f5e4")
    }

    func testAReadThatDoesNotDecodeSaysSo() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("review:", with: .answered(Data("{}".utf8)))
        let loaded = await ReviewSession.load(ReviewSample.card, from: host)
        XCTAssertEqual(loaded, .failed("the review from build-box did not read"))
    }
}
