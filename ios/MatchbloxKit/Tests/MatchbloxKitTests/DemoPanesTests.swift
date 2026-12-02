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
        for state in try PhoneState.decodeList(testdata("phone/demo.json")) {
            let panes = try DemoPanes(fixture: fixture, host: state.host)
            for session in state.sessions {
                XCTAssertNotNil(panes.panes[session.id], "\(session.name) on \(state.host)")
            }
        }

        var desk = try DemoPanes(fixture: fixture, host: "desk")
        let hello = try JSONSerialization.jsonObject(with: desk.hello(panes: true)) as? [String: Any]
        let says = try XCTUnwrap(hello?["body"] as? [String: Any])
        XCTAssertEqual(says["phone"] as? Bool, true)
        XCTAssertEqual(says["panes"] as? Bool, true)

        let list = try only(desk.answer(line("open", PaneOpen(id: "0826bd707857", cols: 60, rows: 20), id: "r1")), PaneOpened.self)
        XCTAssertEqual(list.kind, "opened")
        XCTAssertEqual(list.id, "r1")
        let listScreen = try XCTUnwrap(list.body.snapshot)
        XCTAssertGreaterThanOrEqual(history(listScreen), 1500)

        let limits = try only(desk.answer(line("open", PaneOpen(id: "7f8905ec3101", cols: 60, rows: 20), id: "r2")), PaneOpened.self)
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
}
