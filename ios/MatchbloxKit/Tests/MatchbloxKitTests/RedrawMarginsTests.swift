import XCTest
@testable import MatchbloxKit

final class RedrawMarginsTests: XCTestCase {
    private func bytes(_ s: String) -> [UInt8] { Array(s.utf8) }

    /// The console's splash scrolled at 25 rows, and the phone was already 43 rows tall when the
    /// region's end came: its full redraw at 43 rows must start with the whole screen as the
    /// region, or the loading frame's line feeds scroll the header away.
    private let staleScrollThenRedraw =
        "\u{1b}[1;12r\u{1b}[H\u{1b}[2T\u{1b}[1;25r\u{1b}[16;14H▄▄" +
        "\u{1b}[H\u{1b}[2J ▰ matchblox · demo\r\n SESSIONS 0    machine\r\n"

    func testAFullRedrawResetsTheRegionFirst() {
        var f = RedrawMargins()
        XCTAssertEqual(
            f.feed(ArraySlice(bytes(staleScrollThenRedraw))),
            bytes(staleScrollThenRedraw.replacingOccurrences(of: "\u{1b}[2J", with: "\u{1b}[r\u{1b}[2J"))
        )
    }

    func testAClearSplitAcrossReads() {
        let stream = bytes(staleScrollThenRedraw)
        let want = bytes(staleScrollThenRedraw.replacingOccurrences(of: "\u{1b}[2J", with: "\u{1b}[r\u{1b}[2J"))
        for cut in 1..<stream.count {
            var f = RedrawMargins()
            XCTAssertEqual(f.feed(stream[..<cut]) + f.feed(stream[cut...]), want, "cut at \(cut)")
        }
    }

    func testOtherBytesPassUnchanged() {
        var f = RedrawMargins()
        let other = bytes("plain \u{1b}[2K\u{1b}[1;43r\u{1b}\u{1b}[2X\u{1b}[J text")
        XCTAssertEqual(f.feed(ArraySlice(other)), other)
    }

    func testAnEscapeAtTheEndWaitsForTheNextRead() {
        var f = RedrawMargins()
        XCTAssertEqual(f.feed(ArraySlice(bytes("a\u{1b}["))), bytes("a"))
        XCTAssertEqual(f.feed(ArraySlice(bytes("1mb"))), bytes("\u{1b}[1mb"))
    }
}
