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

    func testAPressCommentsOnTheChosenLineInPlaceThenMovesOn() throws {
        var nav = nav()
        XCTAssertNil(nav.press(.comment), "a press on the files list comments on nothing")
        XCTAssertNil(nav.editing)

        nav.open(file: 0)
        nav.choose(line: 2)
        XCTAssertNil(nav.press(.comment))
        XCTAssertEqual(nav.screen, .hunks, "the comment opens in place, under its line")
        let edit = try XCTUnwrap(nav.editing)
        XCTAssertEqual(edit.line, 2)
        XCTAssertEqual(edit.comment.place, "api/limits.go:11")
        XCTAssertEqual(edit.comment.side, "new")
        XCTAssertTrue(edit.isNew)

        let sent = try XCTUnwrap(nav.save("Say which file failed."))
        nav.saved(sent)
        XCTAssertNil(nav.editing)
        XCTAssertEqual(nav.cursor?.hunk, 1, "⏎ adds a new comment and moves to the next hunk")

        nav.open(file: 0)
        nav.choose(line: 1)
        XCTAssertNil(nav.press(.comment))
        XCTAssertNil(nav.press(.back))
        XCTAssertNil(nav.editing, "back cancels the comment")
        XCTAssertEqual(nav.screen, .hunks, "and keeps the hunk")
    }

    func testTheHeadRollsHunksOnlyOnAHunk() {
        var nav = nav()
        XCTAssertEqual(nav.roll(1), .nothing)
        nav.open(file: 0)
        XCTAssertEqual(nav.roll(1), .scrollback)
        XCTAssertEqual(nav.cursor?.hunk, 1)
    }

    func testBoxThenBackRestoresThePlace() throws {
        var nav = nav()
        nav.open(file: 0)
        _ = nav.roll(1)
        nav.tap(line: 1)
        let place = nav.place
        XCTAssertEqual(place, ReviewPlace(head: "3f9a2c1d", screen: .hunks, stop: 1, line: 1))

        var again = ReviewNav(card: ReviewSample.card, before: .commands)
        again.loaded(ReviewSample.review, comments: [ReviewSample.comment()])
        XCTAssertEqual(again.screen, .files)
        again.restore(place)
        XCTAssertEqual(again.screen, .hunks)
        XCTAssertEqual(again.cursor?.file, 0)
        XCTAssertEqual(again.cursor?.hunk, 1)
        XCTAssertEqual(again.cursor?.chosen, 1)
        XCTAssertNil(again.editing, "the field does not come back open")
        XCTAssertEqual(again.comments.count, 1, "the comments are kept")
    }

    func testAPlaceOfAnotherHeadIsNotRestored() {
        var nav = nav()
        nav.restore(ReviewPlace(head: "77aa88bb", screen: .hunks, stop: 2, line: 0))
        XCTAssertEqual(nav.screen, .files)
        nav.restore(ReviewPlace(head: "3f9a2c1d", screen: .hunks, stop: 99, line: 0))
        XCTAssertEqual(nav.screen, .files, "a stop past the change is not restored")
    }

    /// A session can hold several ready branches: each keeps its own place for the box (#618).
    func testEachBranchOfASessionKeepsItsOwnPlace() {
        var places = ReviewPlaces()
        let a = ReviewSample.readyCard
        var b = a
        b.branch = "docs-tour"
        let place = ReviewPlace(head: "3f9a2c1d", screen: .hunks, stop: 1, line: 0)
        places.keep(place, for: a)
        XCTAssertNil(places.take(for: b), "another branch of the session has no place")
        XCTAssertEqual(places.take(for: a), place, "opening the other branch kept this one's place")
        XCTAssertNil(places.take(for: a), "a place opens once")
    }
}
