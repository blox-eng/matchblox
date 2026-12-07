import XCTest
@testable import MatchbloxKit

final class DeckLayoutTests: XCTestCase {
    func testANarrowScreenShowsTheListUntilASessionOpens() {
        XCTAssertEqual(DeckLayout.of(wide: false, open: false, drawer: false, folded: false), .list)
        XCTAssertEqual(DeckLayout.of(wide: false, open: true, drawer: false, folded: false), .session(drawer: false))
    }

    func testOnANarrowScreenTheListSlidesInOverTheSession() {
        let layout = DeckLayout.of(wide: false, open: true, drawer: true, folded: false)
        XCTAssertEqual(layout, .session(drawer: true))
        XCTAssertTrue(layout.showsList)
    }

    func testADrawerLeftOpenWithNoSessionIsJustTheList() {
        XCTAssertEqual(DeckLayout.of(wide: false, open: false, drawer: true, folded: false), .list)
    }

    func testAWideScreenKeepsTheListBesideTheSession() {
        XCTAssertEqual(DeckLayout.of(wide: true, open: true, drawer: false, folded: false), .side(open: true))
        XCTAssertEqual(DeckLayout.of(wide: true, open: false, drawer: false, folded: false), .side(open: false))
    }

    func testAWideScreenFoldsTheListOnlyWhileASessionIsOpen() {
        XCTAssertEqual(DeckLayout.of(wide: true, open: true, drawer: false, folded: true), .folded)
        XCTAssertFalse(DeckLayout.folded.showsList)
        XCTAssertEqual(DeckLayout.of(wide: true, open: false, drawer: false, folded: true), .side(open: false))
    }
}
