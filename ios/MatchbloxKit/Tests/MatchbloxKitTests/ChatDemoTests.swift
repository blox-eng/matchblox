import XCTest
@testable import MatchbloxKit

final class ChatDemoTests: XCTestCase {
    func testEachHarnessCanHandOffToEveryOtherHarnessInTheSameConversation() {
        for from in ChatDemo.Harness.allCases {
            for to in ChatDemo.Harness.allCases where from != to {
                var chat = ChatDemo()
                chat.handoff(to: from)
                let before = chat.entries

                XCTAssertFalse(chat.handoffTargets.contains(from))
                XCTAssertTrue(chat.handoffTargets.contains(to))
                XCTAssertEqual(chat.draft, ChatDemo.followUp)
                chat.handoff(to: to)

                XCTAssertEqual(chat.entries, before + [.switched(from: from, to: to)])
                XCTAssertEqual(chat.draft, ChatDemo.followUp)
                XCTAssertTrue(chat.send())
                XCTAssertTrue(chat.draft.isEmpty)
                XCTAssertEqual(Array(chat.entries.prefix(before.count)), before)
                XCTAssertEqual(chat.entries.dropLast().last, .message(nil, ChatDemo.followUp))
                guard case let .message(author, reply) = chat.entries.last else {
                    return XCTFail("The handoff must be followed by an agent reply")
                }
                XCTAssertEqual(author, to)
                XCTAssertTrue(reply.contains("three-attempt cap"))
            }
        }
    }

    func testSameHarnessAndBlankDraftLeaveTheConversationAlone() {
        var chat = ChatDemo()
        let before = chat.entries
        chat.handoff(to: .claude)
        chat.draft = " \n"
        XCTAssertFalse(chat.send())
        XCTAssertEqual(chat.entries, before)
    }
}
