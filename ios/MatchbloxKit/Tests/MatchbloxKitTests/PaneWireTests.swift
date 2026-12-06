import XCTest
import MatchbloxKit

final class PaneWireTests: XCTestCase {
    private func keys(_ value: some Encodable) throws -> Set<String> {
        let object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(value))
        return Set(try XCTUnwrap(object as? [String: Any]).keys)
    }

    func testPaneOpenSendsNoLines() throws {
        let hostile = Data(#"{"id":"a1b2c3d4e5f6","cols":40,"rows":20,"lines":999999,"pane":"%0","server":"x"}"#.utf8)
        let decoded = try JSONDecoder().decode(PaneOpen.self, from: hostile)
        XCTAssertEqual(try keys(decoded), ["id", "cols", "rows"])

        let resuming = PaneOpen(id: "a1b2c3d4e5f6", cols: 40, rows: 20, resume: PaneResume(stream: "s1", seq: 7))
        XCTAssertEqual(try keys(resuming), ["id", "cols", "rows", "resume"])
    }

    private func check<T: Codable & Equatable>(_: T.Type, _ json: Data, _ want: Any, _ kind: String) throws {
        let decoded = try JSONDecoder().decode(T.self, from: json)
        let again = try JSONDecoder().decode(T.self, from: JSONEncoder().encode(decoded))
        XCTAssertEqual(again, decoded, kind)
        XCTAssertEqual(decoded, want as? T, kind)
    }

    func testPaneWireMatchesTheGoVector() throws {
        var screen = PaneSnapshot(
            seq: 7, cols: 40, rows: 20, cursorX: 2, cursorY: 19, alt: true, cursorOn: true,
            keypadCursor: true, keypad: true, scrollUpper: 3, scrollLower: 9, text: "\u{1b}[1mready\u{1b}[0m\r\n> "
        )
        screen.mouseAny = true
        screen.mouseSGR = true
        let want: [Any] = [
            PaneOpen(id: "a1b2c3d4e5f6", cols: 40, rows: 20, resume: PaneResume(stream: "s1", seq: 7)),
            PaneOpened(stream: "s1", resumed: true, snapshot: screen),
            PaneOpened(stream: "", err: "the session ended", code: PaneCode.gone),
            PaneOpened(stream: "", err: "a phone shows at most 8 panes at once", code: PaneCode.full),
            PaneOpen(id: "b2c3d4e5f6a1", host: "build-box", cols: 40, rows: 20),
            PaneOpened(stream: "", err: "the desk does not list this session", code: PaneCode.notListed),
            PaneOutput(stream: "s1", seq: 8, data: Data([0x1b, 0x5b, 0x4b, 0x6f, 0x6b, 0x0d, 0x0a, 0x00, 0xff])),
            PaneOutput(stream: "s1", seq: 9, reset: screen),
            PaneInput(stream: "s1", data: Data("yes\r".utf8)),
            PaneSize(stream: "s1", cols: 60, rows: 30),
            PaneClose(stream: "s1"),
            PaneEnded(stream: "s1", why: "gone"),
        ]

        let entries = try XCTUnwrap(JSONSerialization.jsonObject(with: testdata("phone/pane.json")) as? [[String: Any]])
        XCTAssertEqual(entries.count, want.count)
        for (entry, value) in zip(entries, want) {
            let kind = try XCTUnwrap(entry["kind"] as? String)
            let json = try JSONSerialization.data(withJSONObject: XCTUnwrap(entry["json"]))
            switch kind {
            case "open": try check(PaneOpen.self, json, value, kind)
            case "opened": try check(PaneOpened.self, json, value, kind)
            case "output": try check(PaneOutput.self, json, value, kind)
            case "input": try check(PaneInput.self, json, value, kind)
            case "size": try check(PaneSize.self, json, value, kind)
            case "close": try check(PaneClose.self, json, value, kind)
            case "ended": try check(PaneEnded.self, json, value, kind)
            default: XCTFail("unknown kind \(kind)")
            }
        }
    }
}
