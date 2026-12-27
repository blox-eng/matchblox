import XCTest
@testable import MatchbloxKit

final class ReviewNavTests: XCTestCase {
    private func nav(before: BeltLayout = .commands) -> ReviewNav {
        var nav = ReviewNav(card: ReviewSample.card, before: before)
        nav.loaded(ReviewSample.review)
        return nav
    }

    /// One hunk of `a.go`: ctx 10, then del/add 11, 12 and 13 (rows 1 to 6: del at odd rows).
    private func rangeNav(ranges: Bool = true) -> ReviewNav {
        var nav = ReviewNav(card: ReviewSample.card, before: .commands)
        nav.loaded(Review(head: "3f9a2c1d", files: [
            ReviewFile(old: "a.go", new: "a.go", added: 3, removed: 3, hunks: [ReviewSample.hunk(10, changed: 3)]),
        ]), ranges: ranges)
        nav.open(file: 0)
        return nav
    }

    func testASecondTapMakesARange() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "")
        XCTAssertEqual(nav.editing?.comment.line, 11)
        XCTAssertEqual(nav.editing?.comment.end, 13)
        XCTAssertEqual(nav.editing?.comment.place, "a.go:11-13")
        XCTAssertEqual(nav.cursor?.span, 2...6)
    }

    func testASecondTapOnTheOtherSideStartsAgain() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 3, draft: "")
        XCTAssertEqual(nav.editing?.comment.side, "old")
        XCTAssertEqual(nav.editing?.comment.line, 12)
        XCTAssertEqual(nav.editing?.comment.end, 0)
    }

    func testATapAboveMakesTheRangeFromThere() {
        var nav = rangeNav()
        nav.tap(line: 6)
        nav.tap(line: 2, draft: "")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:11-13")
    }

    func testATapOnTheChosenLineDropsTheRange() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "")
        nav.tap(line: 2, draft: "")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:11")
        XCTAssertEqual(nav.cursor?.span, 2...2)
    }

    /// A tap while the field holds words opens that line's own comment, as before ranges.
    func testATapWithWordsInTheFieldMakesNoRange() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "why")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:13")
    }

    /// A kept range marks each of its rows; its text shows once, under its last line.
    func testAKeptRangeMarksItsRows() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "")
        let comment = nav.save("say why")!
        nav.saved(comment)
        nav.open(file: 0)
        XCTAssertTrue(nav.isMarked(line: 4))
        XCTAssertFalse(nav.isMarked(line: 0))
        XCTAssertEqual((0...6).map { nav.comments(under: $0).map(\.text) }, [[], [], [], [], [], [], ["say why"]])
    }

    /// A host from before ranges keeps one line a comment: a second tap makes no range there.
    func testAnOldHostMakesNoRange() {
        var nav = rangeNav(ranges: false)
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:13")
    }

    /// A tap up to a line that has a comment opens that comment: a range from there would take
    /// its place on the host, and its words with it.
    func testATapOnACommentNeverMakesARange() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.saved(nav.save("keep me")!)
        nav.open(file: 0)
        nav.tap(line: 6)
        nav.tap(line: 2, draft: "")
        XCTAssertEqual(nav.editing?.isNew, false)
        XCTAssertEqual(nav.editing?.comment.text, "keep me")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:11")
    }

    /// Any row of a kept range opens it, its field under the last row; an edit keeps its lines,
    /// and an empty one takes it away.
    func testEachRowOfAKeptRangeOpensIt() throws {
        for row in [2, 4, 6] {
            var nav = rangeNav()
            nav.tap(line: 2)
            nav.tap(line: 6, draft: "")
            nav.saved(nav.save("say why")!)
            nav.open(file: 0)
            nav.tap(line: row)
            XCTAssertEqual(nav.editing?.comment.text, "say why", "row \(row)")
            XCTAssertEqual(nav.editing?.line, 6, "row \(row)")
            XCTAssertEqual(nav.cursor?.span, 2...6, "row \(row)")
            XCTAssertEqual(nav.comments(under: 6), [], "the open comment is in its field")
            let edited = try XCTUnwrap(nav.save("say why not"))
            XCTAssertEqual(edited.place, "a.go:11-13")
            nav.saved(edited)
            XCTAssertEqual(nav.comments(under: 6).map(\.text), ["say why not"])
            nav.tap(line: row)
            nav.saved(try XCTUnwrap(nav.save("")))
            XCTAssertFalse(nav.isMarked(line: 4))
        }
    }

    /// The host refuses a range of more lines than it keeps, so no tap makes one.
    func testARangeEndsAtTheHostsLimit() {
        let lines = (1...501).map { ReviewLine(kind: "add", new: $0, text: "x") }
        var nav = ReviewNav(card: ReviewSample.card, before: .commands)
        nav.loaded(Review(head: "3f9a2c1d", files: [ReviewFile(new: "a.go", hunks: [ReviewHunk(lines: lines)])]), ranges: true)
        nav.open(file: 0)
        nav.tap(line: 0)
        nav.tap(line: 499, draft: "")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:1-500")
        nav.tap(line: 500, draft: "")
        XCTAssertEqual(nav.editing?.comment.place, "a.go:501")
    }

    /// A tap on a kept range's first row opens the range, its text to edit.
    func testATapOnAKeptRangeOpensIt() {
        var nav = rangeNav()
        nav.tap(line: 2)
        nav.tap(line: 6, draft: "")
        nav.saved(nav.save("say why")!)
        nav.open(file: 0)
        nav.tap(line: 2)
        XCTAssertEqual(nav.editing?.isNew, false)
        XCTAssertEqual(nav.editing?.comment.place, "a.go:11-13")
        XCTAssertEqual(nav.editing?.comment.text, "say why")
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
