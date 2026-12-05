import XCTest
@testable import MatchbloxKit

/// One comment a line, edited where the line is: a commented line opens its comment, an empty
/// save takes it away, and a marker shows on each commented line.
final class ReviewCommentTests: XCTestCase {
    /// `api/limits.go`'s first hunk: 0 context, 1 removed (old 11), 2 added (new 11).
    private func nav(kept: [ReviewComment] = [ReviewSample.comment("old words", line: 11)]) -> ReviewNav {
        var nav = ReviewNav(card: ReviewSample.card, before: .steer)
        nav.loaded(ReviewSample.review, comments: kept)
        nav.open(file: 0)
        return nav
    }

    func testReopeningACommentedLineEditsItsComment() throws {
        var nav = nav()
        nav.choose(line: 2)
        XCTAssertNil(nav.press(.comment))
        let edit = try XCTUnwrap(nav.editing)
        XCTAssertFalse(edit.isNew)
        XCTAssertEqual(edit.comment.text, "old words")
        XCTAssertEqual(edit.comment.place, "api/limits.go:11")

        let sent = try XCTUnwrap(nav.save("  new words "))
        XCTAssertEqual(sent.text, "new words")
        nav.saved(sent)
        XCTAssertEqual(nav.comments.map(\.text), ["new words"], "one comment a line, never two")
        XCTAssertEqual(nav.cursor?.hunk, 0, "an edit stays on its hunk")
    }

    func testSavingEmptyTextRemovesTheComment() throws {
        var nav = nav()
        nav.choose(line: 2)
        _ = nav.press(.comment)
        let removal = try XCTUnwrap(nav.save("   "))
        XCTAssertEqual(removal.text, "")
        XCTAssertEqual(removal.place, "api/limits.go:11")

        let act = ReviewActs.comment(removal, pane: "%3", head: "3f9a2c1d", dir: "t:9f8e7d6c", for: ReviewFor(branch: "api-fix"))
        let comment = try XCTUnwrap(ReviewSample.text(act)["comment"] as? [String: Any])
        XCTAssertEqual(comment["text"] as? String, "", "an empty text takes the line's comment away on the host")
        XCTAssertEqual(comment["line"] as? Int, 11)

        nav.saved(removal)
        XCTAssertTrue(nav.comments.isEmpty)
        XCTAssertNil(nav.comment(atLine: 2))
    }

    func testAnEmptyNewCommentSendsNothing() {
        var nav = nav(kept: [])
        _ = nav.press(.comment)
        XCTAssertNil(nav.save(""))
        XCTAssertNil(nav.editing)
    }

    func testTheMarkerShowsOnCommentedLines() {
        var nav = nav()
        XCTAssertNotNil(nav.comment(atLine: 2))
        XCTAssertNil(nav.comment(atLine: 1), "the removed line has the same number on its old side: no comment")
        XCTAssertNil(nav.comment(atLine: 0))

        nav.choose(line: 1)
        _ = nav.press(.comment)
        if let sent = nav.save("Why drop the error?") { nav.saved(sent) }
        XCTAssertEqual(nav.roll(-1), .scrollback, "back to the hunk just commented")
        XCTAssertEqual(nav.comment(atLine: 1)?.side, "old")
        XCTAssertEqual(nav.comment(atLine: 1)?.text, "Why drop the error?")
    }

    func testCommentsReadAgainReplaceTheKeptOnes() {
        var nav = nav()
        nav.refreshed(comments: [])
        XCTAssertNil(nav.comment(atLine: 2))
    }

    // MARK: A tap opens the field

    func testATapOpensTheLinesCommentInPlace() throws {
        var nav = nav()
        nav.tap(line: 2)
        XCTAssertEqual(nav.editing?.line, 2)
        XCTAssertEqual(nav.editing?.comment.text, "old words", "a commented line opens its comment to edit")
        XCTAssertEqual(nav.cursor?.chosen, 2)

        nav.tap(line: 1)
        let edit = try XCTUnwrap(nav.editing)
        XCTAssertEqual(edit.line, 1)
        XCTAssertTrue(edit.isNew)
        XCTAssertEqual(edit.comment.side, "old")
    }

    func testDismissingTheFieldSavesNothingAndTheHeadStillRolls() {
        var nav = nav()
        nav.tap(line: 2)
        nav.dismiss()
        XCTAssertNil(nav.editing)
        XCTAssertEqual(nav.comments.map(\.text), ["old words"])
        XCTAssertEqual(nav.screen, .hunks)
        XCTAssertEqual(nav.roll(1), .scrollback)
        XCTAssertEqual(nav.cursor?.hunk, 1)
    }

    func testATapOffAHunkOpensNothing() {
        var nav = ReviewNav(card: ReviewSample.card, before: .steer)
        nav.loaded(ReviewSample.review)
        nav.tap(line: 0)
        XCTAssertNil(nav.editing, "the files list has no lines")
        nav.open(file: 0)
        nav.tap(line: 99)
        XCTAssertNil(nav.editing)
    }

    // MARK: Comments show

    func testTheFilesListCountsEachFilesComments() {
        let nav = nav(kept: [ReviewSample.comment("one", line: 11), ReviewSample.comment("two", line: 41)])
        XCTAssertEqual(nav.commentCount(file: 0), 2)
        XCTAssertEqual(nav.commentCount(file: 2), 0)
        XCTAssertEqual(nav.commentCount(file: 9), 0)
        XCTAssertEqual(ReviewNav.commentWords(2), "2 comments")
        XCTAssertEqual(ReviewNav.commentWords(1), "1 comment")
        XCTAssertNil(ReviewNav.commentWords(0))
    }
}
