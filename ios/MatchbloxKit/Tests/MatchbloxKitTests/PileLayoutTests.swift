import XCTest
import MatchbloxKit

final class PileLayoutTests: XCTestCase {
    func testFoldedPileTucksTwoCards() {
        let pile = PileLayout.pile(heights: [100, 80, 90, 70], open: false)
        XCTAssertEqual(pile.places.count, 4)
        XCTAssertEqual(pile.places.map(\.offset), [0, 31, 32, 32])
        XCTAssertEqual(pile.places[0].scale, 1, accuracy: 1e-9)
        XCTAssertEqual(pile.places[1].scale, 0.945, accuracy: 1e-9)
        XCTAssertEqual(pile.places[2].scale, 0.89, accuracy: 1e-9)
        XCTAssertEqual(pile.places.map(\.visible), [true, true, true, false])
        XCTAssertEqual(pile.places.map(\.showsText), [true, false, false, false])
        XCTAssertEqual(pile.height, 122)
    }

    func testOpenPileStacksWithGap() {
        let pile = PileLayout.pile(heights: [100, 80, 90], open: true, gap: 8)
        XCTAssertEqual(pile.places.map(\.offset), [0, 108, 196])
        XCTAssertEqual(pile.places.map(\.scale), [1, 1, 1])
        XCTAssertEqual(pile.places.map(\.visible), [true, true, true])
        XCTAssertEqual(pile.places.map(\.showsText), [true, true, true])
        XCTAssertEqual(pile.height, 286)
    }

    func testOneCardIsItsOwnHeight() {
        XCTAssertEqual(PileLayout.pile(heights: [100], open: false).height, 100)
        XCTAssertEqual(PileLayout.pile(heights: [100, 60], open: false).height, 111)
        XCTAssertEqual(PileLayout.pile(heights: [], open: false), PileLayout.Pile(places: [], height: 0))
    }

    func testATallerTuckedCardNeverRisesAboveTheTop() {
        let pile = PileLayout.pile(heights: [60, 120], open: false)
        XCTAssertEqual(pile.places.map(\.offset), [0, 0])
        XCTAssertEqual(pile.height, 120)
    }
}
