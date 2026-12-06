import XCTest
@testable import MatchbloxKit

final class PaneKeyTests: XCTestCase {
    /// `◂ matchblox` on a session leaves it: it typed "matchblox" into the agent's input.
    func testTheHomeKeyGoesBack() throws {
        XCTAssertEqual(PaneKey(HomeKey.bytes), .back)
        XCTAssertEqual(PaneKey(try XCTUnwrap(KeyBar.bytes(for: "◂"))), .back)
    }

    /// A console's act (`m`, `c`, `z`…) and the board's answer never reach a pane.
    func testConsoleCodesAreNotTyped() {
        for key in ["m", "c", "z", "s", "x"] {
            XCTAssertEqual(PaneKey(BoardBelt.tap(key)), .drop, key)
        }
        XCTAssertEqual(PaneKey(BoardBelt.answer), .drop)
    }

    /// Every other key reaches the agent as it is: Return, Esc, Ctrl-C, a letter.
    func testAgentKeysAreSent() {
        for bytes: [UInt8] in [[0x0d], [0x1b], [0x03], Array("y".utf8), Array("\u{1b}[A".utf8)] {
            XCTAssertEqual(PaneKey(bytes), .send(bytes))
        }
    }
}
