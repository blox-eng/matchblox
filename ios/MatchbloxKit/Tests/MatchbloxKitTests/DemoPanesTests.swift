import XCTest
import MatchbloxKit

final class DemoPanesTests: XCTestCase {
    private struct Out<B: Encodable>: Encodable {
        let kind: String
        let id: String?
        let body: B
    }

    private struct In<B: Decodable>: Decodable {
        let kind: String
        let id: String?
        let body: B
    }

    private struct NoBody: Codable {}

    private func line<B: Encodable>(_ kind: String, _ body: B, id: String? = nil) throws -> Data {
        try JSONEncoder().encode(Out(kind: kind, id: id, body: body)) + Data([0x0A])
    }

    private func only<B: Decodable>(_ lines: [Data], _: B.Type) throws -> In<B> {
        XCTAssertEqual(lines.count, 1)
        return try JSONDecoder().decode(In<B>.self, from: XCTUnwrap(lines.first))
    }

    private func history(_ snapshot: PaneSnapshot) -> Int {
        snapshot.text.split(separator: "\n", omittingEmptySubsequences: false).count - snapshot.rows
    }

    func testDemoPanesAnswersTheWire() throws {
        let fixture = try testdata("phone/demo-panes.json")
        // The phone opens every listed row through desk, each by its own id: desk's own as desk's,
        // build-box's as relayed to build-box. A headless head has no pane.
        for state in try PhoneState.decodeList(testdata("phone/demo.json")) {
            let panes = try DemoPanes(fixture: fixture, host: state.host)
            for session in state.sessions where !session.headless {
                let pane = session.host == state.host ? panes.panes[session.id] : panes.relayed[session.host]?[session.id]
                XCTAssertNotNil(pane, "\(session.name) on \(session.host)")
            }
        }

        var desk = try DemoPanes(fixture: fixture, host: "desk")
        let hello = try JSONSerialization.jsonObject(with: desk.hello(panes: true)) as? [String: Any]
        let says = try XCTUnwrap(hello?["body"] as? [String: Any])
        XCTAssertEqual(says["phone"] as? Bool, true)
        XCTAssertEqual(says["panes"] as? Bool, true)

        let list = try only(desk.answer(line("open", PaneOpen(id: "a3c65041dd67", cols: 60, rows: 20), id: "r1")), PaneOpened.self)
        XCTAssertEqual(list.kind, "opened")
        XCTAssertEqual(list.id, "r1")
        let listScreen = try XCTUnwrap(list.body.snapshot)
        XCTAssertGreaterThanOrEqual(history(listScreen), 1500)

        let limits = try only(desk.answer(line("open", PaneOpen(id: "cb3d218f65b7", cols: 60, rows: 20), id: "r2")), PaneOpened.self)
        let limitsScreen = try XCTUnwrap(limits.body.snapshot)
        XCTAssertEqual(history(limitsScreen), 2600)

        let echo = try only(desk.answer(line("input", PaneInput(stream: list.body.stream, data: Data("hi".utf8)))), PaneOutput.self)
        XCTAssertEqual(echo.kind, "output")
        XCTAssertEqual(echo.body.stream, list.body.stream)
        XCTAssertTrue(String(decoding: echo.body.data, as: UTF8.self).contains("hi"))

        let pong = try only(desk.answer(line("ping", NoBody())), NoBody.self)
        XCTAssertEqual(pong.kind, "pong")

        let gone = try only(desk.answer(line("open", PaneOpen(id: "ffffffffffff", cols: 60, rows: 20), id: "r3")), PaneOpened.self)
        XCTAssertEqual(gone.body.code, PaneCode.gone)
        XCTAssertNil(gone.body.snapshot)
    }

    /// The demo desk opens build-box's sessions only when the open names build-box, as the desk
    /// relays them; an open that names the wrong machine is one the desk never listed.
    func testTheDemoDeskRelaysBuildBoxsPanes() throws {
        var desk = try DemoPanes(fixture: testdata("phone/demo-panes.json"), host: "desk")
        let remote = "36a41287087d"
        XCTAssertNil(desk.panes[remote], "build-box's pane is desk's own")

        let relayed = try only(desk.answer(line("open", PaneOpen(id: remote, host: "build-box", cols: 60, rows: 20), id: "r1")), PaneOpened.self)
        let screen = try XCTUnwrap(relayed.body.snapshot, "no screen: \(relayed.body)")
        XCTAssertTrue(screen.text.contains("api-fix · billing · build-box"), screen.text)
        XCTAssertEqual(desk.machine(of: relayed.body.stream), "build-box")
        let echo = try only(desk.answer(line("input", PaneInput(stream: relayed.body.stream, data: Data("hi".utf8)))), PaneOutput.self)
        XCTAssertTrue(String(decoding: echo.body.data, as: UTF8.self).contains("hi"))

        let unnamed = try only(desk.answer(line("open", PaneOpen(id: remote, cols: 60, rows: 20), id: "r2")), PaneOpened.self)
        XCTAssertEqual(unnamed.body.code, PaneCode.notListed)
        let wrong = try only(desk.answer(line("open", PaneOpen(id: "4e0b36a4abf1", host: "build-box", cols: 60, rows: 20), id: "r3")), PaneOpened.self)
        XCTAssertEqual(wrong.body.code, PaneCode.notListed)
        let own = try only(desk.answer(line("open", PaneOpen(id: "4e0b36a4abf1", cols: 60, rows: 20), id: "r4")), PaneOpened.self)
        XCTAssertEqual(desk.machine(of: own.body.stream), "")
    }

    /// The demo pane takes the phone's rows, as a host sizes it: its prompt on the bottom row at
    /// the open, and again after a size message, with the keys typed so far still on it.
    func testTheDemoPaneFollowsThePhonesSize() throws {
        var desk = try DemoPanes(fixture: testdata("phone/demo-panes.json"), host: "desk")
        let belt = try only(desk.answer(line("open", PaneOpen(id: "4e0b36a4abf1", cols: 60, rows: 40), id: "r1")), PaneOpened.self)
        let tall = try XCTUnwrap(belt.body.snapshot)
        XCTAssertEqual(tall.rows, 40)
        XCTAssertEqual(tall.cursorY, 39)
        XCTAssertEqual(tall.scrollLower, 39)
        let tallLines = tall.text.components(separatedBy: "\n")
        XCTAssertEqual(tallLines.count, 40)
        XCTAssertEqual(tallLines.last, "> ")

        _ = try desk.answer(line("input", PaneInput(stream: belt.body.stream, data: Data("hi".utf8))))
        let resized = try only(desk.answer(line("size", PaneSize(stream: belt.body.stream, cols: 60, rows: 12))), PaneOutput.self)
        XCTAssertEqual(resized.kind, "output")
        XCTAssertEqual(resized.body.stream, belt.body.stream)
        XCTAssertEqual(resized.body.seq, 2)
        let short = try XCTUnwrap(resized.body.reset)
        XCTAssertEqual(short.rows, 12)
        XCTAssertEqual(short.cursorY, 11)
        XCTAssertEqual(short.cursorX, 4)
        XCTAssertEqual(short.scrollLower, 11)
        XCTAssertEqual(short.text.components(separatedBy: "\n").last, "> hi")

        let stray = try desk.answer(line("size", PaneSize(stream: "demo-99", cols: 60, rows: 12)))
        XCTAssertEqual(stray, [])
    }

    /// A tick prints above the prompt, as an agent's output does: the line the builder types stays
    /// whole, and the next key lands at its end. A tick in the middle of typed text cut it in two
    /// (`testADropDimsAndComesBack`, 2026-12-30: "> l", then "tick 2ive-again").
    func testATickLeavesTheTypedLineWhole() throws {
        var desk = try DemoPanes(fixture: testdata("phone/demo-panes.json"), host: "desk")
        let ticking = try XCTUnwrap(desk.panes.first { $0.value.tick == true }?.key, "no demo pane ticks")
        let opened = try only(desk.answer(line("open", PaneOpen(id: ticking, cols: 20, rows: 20), id: "r1")), PaneOpened.self)
        let stream = opened.body.stream

        _ = try desk.answer(line("input", PaneInput(stream: stream, data: Data("li".utf8))))
        let short = try only(desk.tick(1), PaneOutput.self)
        XCTAssertEqual(String(decoding: short.body.data, as: UTF8.self), "\r\u{1B}[Jtick 1\r\n> li")

        // 2 of the prompt and 40 typed take three rows of 20: the tick goes above the first.
        _ = try desk.answer(line("input", PaneInput(stream: stream, data: Data(String(repeating: "x", count: 38).utf8))))
        let typed = "> li" + String(repeating: "x", count: 38)
        let long = try only(desk.tick(2), PaneOutput.self)
        XCTAssertEqual(String(decoding: long.body.data, as: UTF8.self), "\u{1B}[2A\r\u{1B}[Jtick 2\r\n" + typed)

        // Turned to 60 columns the same line is one row.
        _ = try desk.answer(line("size", PaneSize(stream: stream, cols: 60, rows: 12)))
        let wide = try only(desk.tick(3), PaneOutput.self)
        XCTAssertEqual(String(decoding: wide.body.data, as: UTF8.self), "\r\u{1B}[Jtick 3\r\n" + typed)
    }
}
