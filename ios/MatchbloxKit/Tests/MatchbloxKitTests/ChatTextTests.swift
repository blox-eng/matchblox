import Foundation
import XCTest
@testable import MatchbloxKit

final class ChatTextTests: XCTestCase {
    /// Agent text can be steered by a repo or a web page: only a web link stays a link, and
    /// every text stays.
    func testChatLinksKeepOnlyTheWeb() {
        let text = ChatText.markdown("[x](matchblox://pair?a=b) [y](javascript:alert(1)) [z](https://example.com) [w](HTTP://example.org)")
        XCTAssertEqual(String(text.characters), "x y z w")
        let links = text.runs.compactMap { run in run.link.map { (String(text[run.range].characters), $0.absoluteString) } }
        XCTAssertEqual(links.map(\.0), ["z", "w"])
        XCTAssertEqual(links.first?.1, "https://example.com")
    }

    func testOnlyHTTPAndHTTPSAreWebLinks() throws {
        XCTAssertTrue(ChatText.isWebLink(try XCTUnwrap(URL(string: "https://example.com"))))
        XCTAssertTrue(ChatText.isWebLink(try XCTUnwrap(URL(string: "Http://example.com"))))
        XCTAssertFalse(ChatText.isWebLink(try XCTUnwrap(URL(string: "matchblox://pair?a=b"))))
        XCTAssertFalse(ChatText.isWebLink(try XCTUnwrap(URL(string: "file:///etc/hosts"))))
        XCTAssertFalse(ChatText.isWebLink(try XCTUnwrap(URL(string: "notes/plan.md"))))
    }

    /// A Claude tool row with no path names what the call runs, not its input JSON.
    func testAToolRowReadsItsCommand() {
        XCTAssertEqual(ChatText.toolSummary(#"{"command":"npm test\nnpm run lint","description":"Run the tests"}"#), "npm test")
        XCTAssertEqual(ChatText.toolSummary(#"{"pattern":"TODO","path":"src"}"#), "TODO")
        XCTAssertEqual(ChatText.toolSummary(#"{"url":"https://example.com/docs","prompt":"read it"}"#), "https://example.com/docs")
        XCTAssertEqual(ChatText.toolSummary("ls -la\nmore"), "ls -la")
        XCTAssertNil(ChatText.toolSummary(""))
    }

    /// A Codex exec row names the command the decoder found in its code.
    func testACodexExecRowReadsTheCommandFound() {
        let code = #"text(await tools.exec_command({cmd:"git log --oneline",max_output_tokens:500}))"#
        XCTAssertEqual(ChatText.toolSummary(code, command: "git log --oneline"), "git log --oneline")
        XCTAssertEqual(ChatText.toolSummary(code, command: ""), String(code.prefix(120)))
        XCTAssertEqual(ChatText.toolSummary(code), String(code.prefix(120)))
    }

    /// The card shows the comments: the pasted review without its first line, which the
    /// header says.
    func testAReviewCardBody() {
        XCTAssertEqual(ChatText.reviewBody("Review of api against main: 1 comment.\n\n1. a.go:3\n   x\n   y\n"), "1. a.go:3\n   x\n   y")
        XCTAssertEqual(ChatText.reviewBody("one line"), "one line")
    }

    func testAReviewCardHeader() {
        XCTAssertEqual(ChatText.reviewHeader(["comments": "2", "against": "a1b2c3d"]), "Review · 2 comments")
        XCTAssertEqual(ChatText.reviewHeader(["comments": "1"]), "Review · 1 comment")
        XCTAssertEqual(ChatText.reviewHeader([:]), "Review")
    }

    func testAMessageCardNamesItsSenderAndReceiver() {
        XCTAssertEqual(ChatText.messageHeader(["from": "api", "to": "web-cart"]), "api → web-cart")
        XCTAssertEqual(ChatText.messageHeader(["from": "api"]), "api")
        XCTAssertEqual(ChatText.messageHeader(["from": "api", "to": ""]), "api")
        XCTAssertEqual(ChatText.messageHeader(["to": "web-cart"]), "An agent → web-cart")
        XCTAssertEqual(ChatText.messageHeader([:]), "An agent")
    }
}
