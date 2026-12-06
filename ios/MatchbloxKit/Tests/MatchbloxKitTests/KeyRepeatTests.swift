import XCTest
@testable import MatchbloxKit

/// A held belt key repeats as a keyboard's does (the owner, 2026-12-05: "I can't hold a key to
/// delete all stuff"): after half a second, ten times a second, until the finger lifts.
final class KeyRepeatTests: XCTestCase {
    func testTheEditingAndArrowKeysRepeat() {
        for id in ["⌫", "←", "→", "↑", "↓"] {
            XCTAssertTrue(KeyRepeat.repeats(id), id)
        }
    }

    /// A key that acts once never repeats: a held Return, Esc or ^C would send it again and
    /// again, and a console key or a command would run twice.
    func testAKeyThatActsOnceDoesNotRepeat() {
        for id in ["⏎", "Esc", "^C", "◂", "Tab", "/", "board.x", "compact", KeyBar.ctrl, KeyBar.wheel] {
            XCTAssertFalse(KeyRepeat.repeats(id), id)
        }
    }

    func testItRepeatsAsAKeyboardDoes() {
        XCTAssertEqual(KeyRepeat.delay, .milliseconds(500))
        XCTAssertEqual(KeyRepeat.interval, .milliseconds(100))
    }
}
