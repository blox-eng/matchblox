import XCTest
import MatchbloxKit

final class ChatWireTests: XCTestCase {
    private func decode<T: Decodable>(_: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    private func keys(_ value: some Encodable) throws -> Set<String> {
        let object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(value))
        return Set(try XCTUnwrap(object as? [String: Any]).keys)
    }

    /// The JSON of each frame as `TestChatFramesRoundTrip` pins it in internal/proto/chat_test.go.
    func testChatFramesDecode() throws {
        XCTAssertEqual(
            try decode(ChatOpen.self, #"{"id":"a1b2c3d4e5f6","host":"build-box","n":40}"#),
            ChatOpen(id: "a1b2c3d4e5f6", host: "build-box", n: 40)
        )
        XCTAssertEqual(
            try decode(ChatResume.self, #"{"id":"a1b2c3d4e5f6","n":40,"after":"1765900000000000000:812|u7#0"}"#),
            ChatResume(id: "a1b2c3d4e5f6", n: 40, after: "1765900000000000000:812|u7#0")
        )
        XCTAssertEqual(
            try decode(ChatOlder.self, #"{"stream":"c1","before":"1765900000000000000:0","n":40}"#),
            ChatOlder(stream: "c1", before: "1765900000000000000:0", n: 40)
        )
        XCTAssertEqual(try decode(ChatClose.self, #"{"stream":"c1"}"#), ChatClose(stream: "c1"))

        let entries = #"{"stream":"c1","entries":["#
            + #"{"id":"divider:1765900000000000000","at":"1765900000000000000:-1","kind":"divider","text":"Switched from Codex to Claude","segment":1765900000000000000},"#
            + #"{"id":"u7#0","at":"1765900000000000000:812","kind":"tool","text":"{\"file_path\":\"main.go\"}","extra":{"call":"t1","name":"Read","path":"main.go"},"segment":1765900000000000000}],"#
            + #""more":true,"replace":true,"older":true}"#
        XCTAssertEqual(try decode(ChatEntries.self, entries), ChatEntries(
            stream: "c1",
            entries: [
                ChatEntry(id: "divider:1765900000000000000", at: "1765900000000000000:-1", kind: "divider",
                          text: "Switched from Codex to Claude", segment: 1765900000000000000),
                ChatEntry(id: "u7#0", at: "1765900000000000000:812", kind: "tool", text: #"{"file_path":"main.go"}"#,
                          extra: ["call": "t1", "name": "Read", "path": "main.go"], segment: 1765900000000000000),
            ],
            more: true, replace: true, older: true
        ))

        let old = #"{"stream":"","entries":null,"code":"old","err":"This machine needs a matchblox update to show chat."}"#
        XCTAssertEqual(try decode(ChatEntries.self, old), ChatEntries(
            code: PaneCode.old, err: "This machine needs a matchblox update to show chat."
        ))
        XCTAssertEqual(try decode(ChatEntries.self, #"{"stream":"c1"}"#), ChatEntries(stream: "c1"), "a missing list reads as empty")

        XCTAssertEqual(try keys(ChatOpen(id: "a1b2c3d4e5f6", n: 40)), ["id", "n"], "the desk's own session sends no host")
        XCTAssertEqual(try keys(ChatResume(id: "a1b2c3d4e5f6", host: "build-box", n: 40, after: "1:2|u1#0")), ["id", "host", "n", "after"])
    }

    /// The app asks for the reviews it sent: `"reviews":true`, as proto.ChatOpen reads it.
    func testChatAsksForReviews() throws {
        XCTAssertEqual(try keys(ChatOpen(id: "a1", n: 40, messages: true, reviews: true)), ["id", "n", "messages", "reviews"])
        XCTAssertEqual(
            try keys(ChatResume(id: "a1", n: 40, after: "1:2|u1#0", messages: true, reviews: true)),
            ["id", "n", "after", "messages", "reviews"]
        )
    }

    /// A full chat-destinations names the session's change (`proto.ChatChange`), or why it has
    /// none; an older host sends neither.
    func testDestinationsReadTheChange() throws {
        let full = try decode(ChatDestinations.self, #"{"pane":"%1","choices":[],"state":"rests","change":{"branch":"fix/retry","base":"main","head":"a1b2c3d4","files":2,"added":3,"removed":1,"comments":0}}"#)
        XCTAssertEqual(full.change, ChatChange(branch: "fix/retry", base: "main", head: "a1b2c3d4", files: 2, added: 3, removed: 1, comments: 0))
        XCTAssertEqual(full.changeError, "")
        let unread = try decode(ChatDestinations.self, #"{"pane":"%1","choices":[],"change_error":"Git cannot read the change of api."}"#)
        XCTAssertNil(unread.change)
        XCTAssertEqual(unread.changeError, "Git cannot read the change of api.")
        let old = try decode(ChatDestinations.self, #"{"pane":"%1","choices":[]}"#)
        XCTAssertNil(old.change)
        XCTAssertEqual(old.changeError, "")
    }

    /// The app asks for messages between agents: `"messages":true`, as proto.ChatOpen reads it.
    func testChatAsksForMessages() throws {
        XCTAssertEqual(try keys(ChatOpen(id: "a1", n: 40, messages: true)), ["id", "n", "messages"])
        XCTAssertEqual(try keys(ChatResume(id: "a1", n: 40, after: "1:2|u1#0", messages: true)), ["id", "n", "after", "messages"])
        XCTAssertEqual(
            try decode(ChatOpen.self, #"{"id":"a1","n":40,"messages":true}"#),
            ChatOpen(id: "a1", n: 40, messages: true)
        )
        let message = #"{"id":"u9#0","at":"7:3","kind":"message","text":"line one\nline two","extra":{"from":"api","pane":"%3","to":"web-cart","id":"m1","time":"2026-12-23T10:00:00Z"},"segment":7}"#
        XCTAssertEqual(try decode(ChatEntry.self, message), ChatEntry(
            id: "u9#0", at: "7:3", kind: "message", text: "line one\nline two",
            extra: ["from": "api", "pane": "%3", "to": "web-cart", "id": "m1", "time": "2026-12-23T10:00:00Z"], segment: 7
        ))
    }
}
