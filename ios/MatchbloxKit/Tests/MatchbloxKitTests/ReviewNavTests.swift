import XCTest
@testable import MatchbloxKit

final class ReviewNavTests: XCTestCase {
    private func nav(before: BeltLayout = .commands) -> ReviewNav {
        var nav = ReviewNav(card: ReviewSample.card, before: before)
        nav.loaded(ReviewSample.review)
        return nav
    }

    func testCardOpensFiles() {
        let nav = ReviewNav(card: ReviewSample.card, before: .steer)
        XCTAssertEqual(nav.screen, .files)
        XCTAssertEqual(nav.layout, .review)
    }

    func testBackFromFilesCloses() {
        var nav = nav()
        XCTAssertEqual(nav.press(.back), .close)
    }

    func testBackFromAHunkGoesToFiles() {
        var nav = nav()
        nav.open(file: 2)
        XCTAssertEqual(nav.screen, .hunks)
        XCTAssertEqual(nav.cursor?.file, 2)
        XCTAssertNil(nav.press(.back))
        XCTAssertEqual(nav.screen, .files)
    }

    func testBackFromFinishGoesToFiles() {
        var nav = nav()
        nav.open(file: 0)
        XCTAssertNil(nav.press(.finish))
        XCTAssertEqual(nav.screen, .finish)
        XCTAssertNil(nav.press(.back))
        XCTAssertEqual(nav.screen, .files)
    }

    func testLeavingReviewPicksTheLayoutPickedBefore() {
        XCTAssertEqual(nav(before: .commands).leave, .commands)
        XCTAssertEqual(nav(before: .board).leave, .board)
        XCTAssertEqual(nav(before: .review).leave, .steer, "REVIEW is never the layout to go back to")
    }

    func testAChatKeyOpensTheSessionByID() {
        var nav = nav()
        XCTAssertEqual(nav.press(.chat), .chat(id: "a1b2c3d4e5f6"))
        nav.open(file: 0)
        XCTAssertEqual(nav.press(.chat), .chat(id: "a1b2c3d4e5f6"))
    }

    func testAPressCommentsOnTheChosenLineThenMovesOn() throws {
        var nav = nav()
        XCTAssertNil(nav.press(.comment), "a press on the files list comments on nothing")
        XCTAssertEqual(nav.screen, .files)

        nav.open(file: 0)
        nav.choose(line: 2)
        XCTAssertNil(nav.press(.comment))
        XCTAssertEqual(nav.screen, .comment)
        let anchor = try XCTUnwrap(nav.anchor)
        XCTAssertEqual(anchor.place, "api/limits.go:11")
        XCTAssertEqual(anchor.side, "new")

        nav.commented()
        XCTAssertEqual(nav.screen, .hunks)
        XCTAssertEqual(nav.cursor?.hunk, 1, "⏎ adds the comment and moves to the next hunk")

        nav.open(file: 0)
        XCTAssertNil(nav.press(.comment))
        XCTAssertNil(nav.press(.back))
        XCTAssertEqual(nav.screen, .hunks, "back from a comment keeps the hunk")
    }

    func testTheHeadRollsHunksOnlyOnAHunk() {
        var nav = nav()
        XCTAssertEqual(nav.roll(1), .nothing)
        nav.open(file: 0)
        XCTAssertEqual(nav.roll(1), .scrollback)
        XCTAssertEqual(nav.cursor?.hunk, 1)
    }
}
