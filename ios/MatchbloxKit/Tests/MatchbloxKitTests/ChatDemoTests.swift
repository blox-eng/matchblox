import XCTest
@testable import MatchbloxKit

final class ChatDemoTests: XCTestCase {
    func testAReplyAfterTheSwitchStaysInTheSameConversation() {
        var chat = ChatDemo()
        let before = chat.entries
        chat.switchTo(.codex)

        XCTAssertEqual(chat.entries, before + [.switched(from: .claude, to: .codex)])
        XCTAssertTrue(chat.send(ChatDemo.followUp))
        XCTAssertEqual(Array(chat.entries.prefix(before.count)), before)
        XCTAssertEqual(chat.entries.dropLast().last, .message(nil, ChatDemo.followUp))
        guard case let .message(.codex, reply) = chat.entries.last else {
            return XCTFail("The reply must come from the selected harness")
        }
        XCTAssertTrue(reply.contains("three-attempt cap"))
    }

    func testSameHarnessAndBlankDraftLeaveTheConversationAlone() {
        var chat = ChatDemo()
        let before = chat.entries
        chat.switchTo(.claude)
        XCTAssertFalse(chat.send(" \n"))
        XCTAssertEqual(chat.entries, before)
    }
}
