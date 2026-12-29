import XCTest
import MatchbloxKit

final class PlacesTests: XCTestCase {
    func testTheFirstPlaceIsAThousand() {
        XCTAssertEqual(Places.between(above: nil, below: nil), 1000)
    }

    func testATopDropGoesAboveTheFirst() {
        XCTAssertEqual(Places.between(above: nil, below: 1000), 2000)
    }

    func testABottomDropHalvesTheLast() {
        XCTAssertEqual(Places.between(above: 1000, below: nil), 500)
    }

    func testADropBetweenTakesTheMidpoint() {
        XCTAssertEqual(Places.between(above: 2000, below: 1000), 1500)
    }

    func testADropAmongPlacedRowsSetsOnePlace() {
        // b moves above a: one act, for b.
        let moves = Places.moves([2000, 1000, 0], from: 1, to: 0)
        XCTAssertEqual(moves.map(\.index), [1])
        XCTAssertGreaterThan(moves[0].place, 2000)
    }

    func testATopDropAmongUnplacedRowsSetsOnePlace() {
        // c moves to the top of three rows with no place: a place above 0 leads them all.
        let moves = Places.moves([0, 0, 0], from: 2, to: 0)
        XCTAssertEqual(moves.map(\.index), [2])
        XCTAssertEqual(moves[0].place, 1000)
    }

    func testADropBetweenUnplacedRowsPlacesTheGroup() {
        // a moves between b and c, none placed: no number fits, so each takes a place in the new
        // order b, a, c.
        let moves = Places.moves([0, 0, 0], from: 0, to: 2)
        let byIndex = Dictionary(uniqueKeysWithValues: moves.map { ($0.index, $0.place) })
        XCTAssertEqual(byIndex[1], 3000)
        XCTAssertEqual(byIndex[0], 2000)
        XCTAssertEqual(byIndex[2], 1000)
    }

    func testADropDownTheGroupLandsBelowItsNeighbour() {
        // a (top) moves below c: offset 3 counts a before it leaves.
        let moves = Places.moves([3000, 2000, 1000], from: 0, to: 3)
        XCTAssertEqual(moves.map(\.index), [0])
        XCTAssertLessThan(moves[0].place, 1000)
        XCTAssertGreaterThan(moves[0].place, 0)
    }

    func testADropInPlaceSendsNothing() {
        XCTAssertTrue(Places.moves([2000, 1000], from: 0, to: 0).isEmpty)
        XCTAssertTrue(Places.moves([2000, 1000], from: 0, to: 1).isEmpty)
    }

    func testAPlaceActCarriesTheNumber() {
        let s = PhoneSession(id: "1", pane: "%3", name: "api", host: "desk", word: "busy")
        let act = PhoneAct.place(s, at: 2500)
        XCTAssertEqual(act.recID, "place:%3")
        XCTAssertEqual(act.text, "2500")
        XCTAssertEqual(PhoneAct.place(s, at: 1250.5).text, "1250.5")
    }

    func testAnOldDeskSendsNoPlace() throws {
        let json = #"{"id":"1","pane":"%1","name":"a","host":"desk","word":"busy"}"#
        let s = try JSONDecoder().decode(PhoneSession.self, from: Data(json.utf8))
        XCTAssertEqual(s.place, 0)
    }

    /// A drag in SHIP has its own act: it orders the merges, and no other group.
    func testADragInShipSetsShipPlaces() {
        let row = PhoneSession(id: "a1", pane: "%1", name: "kindle-web", host: "desk", word: "idle")
        XCTAssertEqual(PhoneAct.queuePlace(row, at: 2500), PhoneAct(recID: "queue-place:%1", text: "2500", confirm: "", id: "a1"))
        XCTAssertEqual(PhoneAct.place(row, at: 2500), PhoneAct(recID: "place:%1", text: "2500", confirm: "", id: "a1"))
    }
}
