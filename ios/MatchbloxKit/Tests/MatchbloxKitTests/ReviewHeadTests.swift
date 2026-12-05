import XCTest
@testable import MatchbloxKit

final class ReviewHeadTests: XCTestCase {
    private func at(_ cursor: ReviewCursor) -> [Int] { [cursor.file, cursor.hunk] }

    func testOneDetentMovesOneHunk() {
        var cursor = ReviewCursor(ReviewSample.review)
        XCTAssertEqual(at(cursor), [0, 0])
        XCTAssertEqual(cursor.step(1), .scrollback)
        XCTAssertEqual(at(cursor), [0, 1])
        XCTAssertEqual(cursor.step(1), .scrollback)
        XCTAssertEqual(at(cursor), [2, 0], "a file with no hunks is passed over")
        XCTAssertEqual(cursor.step(-1), .scrollback)
        XCTAssertEqual(at(cursor), [0, 1])
    }

    func testDetentsAddUpAndStopAtTheEnds() {
        var cursor = ReviewCursor(ReviewSample.review)
        XCTAssertEqual(cursor.step(-1), .end)
        XCTAssertEqual(at(cursor), [0, 0])
        XCTAssertEqual(cursor.step(2), .scrollback)
        XCTAssertEqual(at(cursor), [2, 0])
        XCTAssertEqual(cursor.step(1), .end)
        XCTAssertEqual(cursor.step(5), .end)
        XCTAssertEqual(at(cursor), [2, 0])
        XCTAssertEqual(cursor.step(-9), .scrollback, "a step past the start stops on the first hunk")
        XCTAssertEqual(at(cursor), [0, 0])
    }

    func testTheChosenLineIsTheFirstChangeUntilATap() throws {
        var cursor = ReviewCursor(ReviewSample.review)
        XCTAssertEqual(cursor.chosen, 1)
        let removed = try XCTUnwrap(cursor.anchor())
        XCTAssertEqual(removed.side, "old")
        XCTAssertEqual(removed.line, 11)
        XCTAssertEqual(removed.code, "\t\treturn err")

        cursor.choose(line: 2)
        XCTAssertEqual(cursor.anchor()?.side, "new")
        cursor.choose(line: 0)
        XCTAssertEqual(cursor.anchor()?.side, "new", "a context line is commented on its new side")
        cursor.choose(line: 99)
        XCTAssertEqual(cursor.chosen, 0, "a tap off the hunk changes nothing")

        cursor.step(1)
        XCTAssertEqual(cursor.chosen, 1, "a new hunk starts at its first change")
    }

    func testOpenGoesToAFilesFirstHunk() {
        var cursor = ReviewCursor(ReviewSample.review)
        XCTAssertTrue(cursor.open(file: 2))
        XCTAssertEqual(at(cursor), [2, 0])
        XCTAssertFalse(cursor.open(file: 1), "a binary file has no hunk to open")
        XCTAssertEqual(at(cursor), [2, 0])
    }

    func testARenamedFileNamesItsOldName() throws {
        let review = Review(head: "3f9a2c1d", files: [ReviewFile(old: "api/old.go", new: "api/new.go", status: "renamed", hunks: [ReviewSample.hunk(1)])])
        let comment = try XCTUnwrap(ReviewCursor(review).anchor())
        XCTAssertEqual(comment.file, "api/new.go")
        XCTAssertEqual(comment.old, "api/old.go")
    }

    func testAReviewWithNoHunksHasNoCursor() {
        var cursor = ReviewCursor(Review(head: "3f9a2c1d", files: [ReviewFile(new: "a.png", binary: true)]))
        XCTAssertTrue(cursor.isEmpty)
        XCTAssertNil(cursor.anchor())
        XCTAssertEqual(cursor.step(1), .end)
    }
}
