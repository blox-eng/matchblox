import XCTest
import MatchbloxKit

final class ListLinesTests: XCTestCase {
    private func row(_ name: String, host: String = "desk", group: String = "WORKING", chain: String = "",
                     inBlock: Bool = false, dot: String = "", until: Date? = nil) -> PhoneSession {
        var s = PhoneSession(id: name, pane: "%" + name, name: name, host: host, word: "busy")
        s.group = group
        s.chainID = chain
        s.inBlock = inBlock
        s.dot = dot
        s.heldUntil = until
        return s
    }

    private let c1 = PhoneChain(name: "hearth", count: 2, id: "c1", host: "desk", step: 1, steps: 3)

    func testABlockDrawsItsHeadAndLinks() {
        let a = row("a", chain: "c1", inBlock: true), b = row("b", chain: "c1", inBlock: true)
        let lines = ListLines.lines(group: "WORKING", rows: [a, b], chains: [c1], held: [], open: [])
        XCTAssertEqual(lines, [.chainHead(c1, head: nil), .member(a, last: false), .member(b, last: true)])
    }

    func testAHeldMemberIsAMutedLineInItsBlock() {
        let a = row("a", chain: "c1", inBlock: true), b = row("b", chain: "c1", inBlock: true)
        let h = row("h", group: "HELD", chain: "c1")
        let lines = ListLines.lines(group: "WORKING", rows: [a, b], chains: [c1], held: [h], open: [])
        XCTAssertEqual(lines, [.chainHead(c1, head: nil), .member(a, last: false), .member(b, last: false),
                               .heldLine(h, last: true)])
    }

    func testALoneMemberIsAPlainRowThenItsHeldLine() {
        let a = row("a", chain: "c1")
        let until = Date(timeIntervalSince1970: 1_800_000_000)
        let h = row("h", group: "HELD", chain: "c1", until: until)
        let lines = ListLines.lines(group: "WORKING", rows: [a], chains: [], held: [h], open: [])
        XCTAssertEqual(lines, [.row(a), .heldLine(h, last: true)])
    }

    func testTwoHostsWithOneChainIDStayTwoBlocks() {
        let c1box = PhoneChain(name: "hearth", count: 2, id: "c1", host: "build-box", step: 2, steps: 2)
        let a = row("a", chain: "c1", inBlock: true), b = row("b", chain: "c1", inBlock: true)
        let x = row("x", host: "build-box", chain: "c1", inBlock: true)
        let y = row("y", host: "build-box", chain: "c1", inBlock: true)
        let lines = ListLines.lines(group: "WORKING", rows: [a, b, x, y], chains: [c1, c1box], held: [], open: [])
        XCTAssertEqual(lines, [.chainHead(c1, head: nil), .member(a, last: false), .member(b, last: true),
                               .chainHead(c1box, head: nil), .member(x, last: false), .member(y, last: true)])
    }

    func testAnOldDeskDrawsPlainRows() throws {
        let json = #"{"id":"1","pane":"%1","name":"a","agent":"","host":"desk","repo":"","chain":"hearth","word":"busy","busy":true}"#
        let a = try JSONDecoder().decode(PhoneSession.self, from: Data(json.utf8))
        XCTAssertEqual(a.chainID, "")
        XCTAssertFalse(a.inBlock)
        let old = try JSONDecoder().decode(PhoneChain.self, from: Data(#"{"name":"hearth","count":2}"#.utf8))
        let lines = ListLines.lines(group: "WORKING", rows: [a], chains: [old], held: [], open: [])
        XCTAssertEqual(lines, [.row(a)])
    }

    func testAHeldLineWithNoEndSaysHeld() {
        let a = row("a", chain: "c1")
        let h = row("h", group: "HELD", chain: "c1")
        let lines = ListLines.lines(group: "WORKING", rows: [a], chains: [], held: [h], open: [])
        XCTAssertEqual(lines.last, .heldLine(h, last: true))
    }

    func testQuietSplitsIntoQuietAndEndedFolds() {
        let q1 = row("q1", group: "QUIET", dot: "i"), q2 = row("q2", group: "QUIET", dot: "i")
        let e = row("e", group: "QUIET", dot: "d")
        let closed = ListLines.lines(group: "QUIET", rows: [q1, e, q2], chains: [], held: [], open: [])
        XCTAssertEqual(closed, [.fold(kind: .quiet, count: 2), .fold(kind: .ended, count: 1)])
        let open = ListLines.lines(group: "QUIET", rows: [q1, e, q2], chains: [], held: [], open: [.quiet])
        XCTAssertEqual(open, [.fold(kind: .quiet, count: 2), .row(q1), .row(q2), .fold(kind: .ended, count: 1)])
    }

    func testNoQuietRowsMeansNoFold() {
        XCTAssertEqual(ListLines.lines(group: "QUIET", rows: [], chains: [], held: [], open: []), [])
        let e = row("e", group: "QUIET", dot: "d")
        XCTAssertEqual(ListLines.lines(group: "QUIET", rows: [e], chains: [], held: [], open: []),
                       [.fold(kind: .ended, count: 1)])
    }

    func testAHeadRowIsTheBlocksHeadNotAMember() {
        var h = row("stoker", chain: "c1", inBlock: true)
        h.head = true
        let a = row("a", chain: "c1", inBlock: true), b = row("b", chain: "c1", inBlock: true)
        let lines = ListLines.lines(group: "WORKING", rows: [h, a, b], chains: [c1], held: [], open: [])
        XCTAssertEqual(lines, [.chainHead(c1, head: h), .member(a, last: false), .member(b, last: true)])
    }

    func testTheHeadLineCountsItsStepAndWaits() {
        XCTAssertEqual(PhoneChain(name: "hearth", count: 2, id: "c1", host: "desk", step: 1, steps: 3).headLine,
                       "≋ hearth · step 1 of 3 · 2")
        XCTAssertEqual(PhoneChain(name: "hearth", count: 1, id: "c1", host: "desk", step: 1, steps: 3, waits: 2).headLine,
                       "≋ hearth · step 1 of 3 · 1 + 2 wait")
        XCTAssertEqual(PhoneChain(name: "hearth", count: 2).headLine, "≋ hearth · 2")
    }

    func testTheDemoVectorDecodesItsBlocks() throws {
        let desk = try PhoneState.decodeList(testdata("phone/demo.json"))[0]
        let c1 = try XCTUnwrap(desk.chains.first { $0.id == "c1" && $0.host == "desk" })
        XCTAssertEqual(c1.steps, 2)
        XCTAssertTrue(desk.sessions.contains { $0.chainID == "c1" && $0.inBlock })
    }
}
