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

    /// A branch ready for review is no row of NEEDS YOU: the line says where it stays (#618).
    func testAReadyBranchOutOfReachSaysItStaysUnderItsSession() async {
        let log = ReviewLog()
        let host = StubReviewHost(name: "desk", log: log, reachable: false)
        let line = "desk is not reached · docs-quick-start stays under docs"

        let loaded = await ReviewSession.load(ReviewSample.readyCard, from: host)
        XCTAssertEqual(loaded, .unreached(line))
        let push = ReviewFor(branch: "docs-quick-start", remote: "origin", url: "t:0a1b2c3d", over: "3f9a2c1d")
        let ok = await ReviewSample.finish(comments: 0, push: push, card: ReviewSample.readyCard)
            .ok(typed: "", via: host, check: StubOwnerCheck(passes: true, log: log))
        XCTAssertEqual(ok, .unreached(line))
    }

    func testTheLineNamesTheHost() {
        XCTAssertEqual(ReviewSession.unreached(host: "desk", card: ReviewSample.card), "desk is not reached · the review stays in NEEDS YOU")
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
        let read = try ReviewSample.text(acts[0])
        XCTAssertEqual(read["branch"] as? String, "api-fix", "the read names the card's branch, so the desk picks that card")
        XCTAssertEqual(read["head"] as? String, "3f9a2c1d")
        let comments2 = try ReviewSample.text(acts[1])
        XCTAssertEqual(comments2["dir"] as? String, "t:9f8e7d6c5b4a39281706f5e4")
        XCTAssertEqual(comments2["branch"] as? String, "api-fix")
        XCTAssertEqual(comments2["base"] as? String, "1a2b3c4d", "the change shown is base..head")
    }

    /// A read the desk cannot serve says why in its own words: fetch first, or an older
    /// matchblox on the machine.
    func testAReadTheDeskRefusesShowsItsWords() async {
        for why in ["fetch first: the remote has api-fix and this clone has none of it", "update matchblox on build-box"] {
            let host = StubReviewHost(log: ReviewLog())
            await host.answer("review:", with: .refused(why))
            let loaded = await ReviewSession.load(ReviewSample.card, from: host)
            XCTAssertEqual(loaded, .failed(why))
        }
    }

    func testAReadThatDoesNotDecodeSaysSo() async {
        let log = ReviewLog()
        let host = StubReviewHost(log: log)
        await host.answer("review:", with: .answered(Data("{}".utf8)))
        let loaded = await ReviewSession.load(ReviewSample.card, from: host)
        XCTAssertEqual(loaded, .failed("the review from build-box did not read"))
    }
}
