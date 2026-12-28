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

    /// The demo opens on a turn a machine would send: its line and its files are the ones the
    /// UI tests read.
    func testTheDemoOpensOnATurn() {
        guard case let .turn(turn) = ChatDemo().entries.first else { return XCTFail("the demo does not open on a turn") }
        XCTAssertEqual(turn.opener.map(\.text), ["Fix the retry loop. Retry timeouts only, and keep the three-attempt limit."])
        XCTAssertEqual(turn.line(now: Date()), "Worked 2m 14s · 9 steps")
        XCTAssertEqual(turn.changedLine, "Changed 3 files")
        XCTAssertEqual(turn.answer.count, 1)
        XCTAssertEqual(turn.failed, 0)
    }

    /// The demo shows a review the app sent, as the host draws one: a review entry with its
    /// comments, then the agent's answer.
    func testTheDemoHasASentReview() {
        let chat = ChatDemo()
        let reviews = chat.entries.enumerated().filter { if case .review = $0.element { true } else { false } }
        XCTAssertEqual(reviews.count, 1)
        guard let (i, entry) = reviews.first, case let .review(extra, text) = entry else { return }
        XCTAssertEqual(ChatText.reviewHeader(extra), "Review · 2 comments")
        XCTAssertTrue(text.hasPrefix("Review of api-fix against main: 2 comments."), text)
        guard case .message(.claude?, _) = chat.entries[i + 1] else { return XCTFail("no answer after the review") }
    }

    func testSameHarnessAndBlankDraftLeaveTheConversationAlone() {
        var chat = ChatDemo()
        let before = chat.entries
        chat.handoff(to: .claude)
        chat.draft = " \n"
        XCTAssertFalse(chat.send())
        XCTAssertEqual(chat.entries, before)
    }

    func testAccountSelectionAndResumeKeepTheDraftAndAttachments() {
        var chat = ChatDemo()
        chat.attach(["notes.md", "notes.md"])
        chat.handoff(to: .codex, account: "Personal", resume: true)
        XCTAssertEqual(chat.entries.last, .resumed(.codex, "Personal"))

        chat.reachLimit()
        XCTAssertEqual(chat.account, "Work")
        XCTAssertEqual(chat.entries.last, .resumed(.codex, "Work"))
        XCTAssertEqual(chat.draft, ChatDemo.followUp)
        XCTAssertEqual(chat.files, ["notes.md"])

        chat.reachLimit()
        XCTAssertTrue(chat.atLimit)
        XCTAssertFalse(chat.send())
        XCTAssertNil(chat.preferredAccount(for: .codex))
    }

    /// The same agent goes on, on another of its accounts: nothing is added to the conversation.
    func testAMoveKeepsTheAgentAndTheConversation() {
        var chat = ChatDemo()
        let before = chat.entries
        XCTAssertEqual(chat.account, "Work")
        chat.move(to: "Personal")
        XCTAssertEqual(chat.harness, .claude)
        XCTAssertEqual(chat.account, "Personal")
        XCTAssertEqual(chat.entries, before)

        chat.move(to: "Spare")
        XCTAssertEqual(chat.account, "Personal", "an account the agent does not have took the move")
    }

    func testQuestionGuardsHandoffAndKeepsTheDraft() {
        var chat = ChatDemo()
        chat.askQuestion()
        chat.handoff(to: .codex)
        XCTAssertEqual(chat.harness, .claude)
        XCTAssertFalse(chat.send())
        chat.answerQuestion("Both")
        XCTAssertFalse(chat.needsAnswer)
        XCTAssertEqual(chat.draft, ChatDemo.followUp)
        XCTAssertTrue(chat.send())
    }

    /// The demo's agent puts each kind of prompt; an answer leaves the line of what was chosen,
    /// then the typed line, and the composer comes back.
    func testEachPromptKindIsAnsweredWithTheLineOfTheChoice() {
        XCTAssertEqual(ChatDemo.prompts.map(\.kind), ["permission", "question", "plan", "trust", "menu"])
        for prompt in ChatDemo.prompts {
            XCTAssertTrue(prompt.answerable, prompt.kind)
        }
        var chat = ChatDemo()
        let before = chat.entries
        chat.ask(ChatDemo.prompts[0])
        XCTAssertEqual(chat.prompt, ChatDemo.prompts[0])
        XCTAssertTrue(chat.needsAnswer)
        XCTAssertFalse(chat.canSend)

        chat.answerPrompt("No, and tell Claude what to do differently", typed: " Run only the retry tests ")
        XCTAssertNil(chat.prompt)
        XCTAssertFalse(chat.needsAnswer)
        XCTAssertEqual(Array(chat.entries.dropFirst(before.count).prefix(2)), [
            .chose("No, and tell Claude what to do differently"), .message(nil, "Run only the retry tests"),
        ])
        guard case .message(.claude?, _) = chat.entries.last else {
            return XCTFail("the agent goes on after the answer")
        }
    }

    /// The demo's options that let the agent run without asking are marked, and go only with the
    /// person's confirm, as a machine takes them; any other option goes at a tap.
    func testTheDemosWideningOptionsGoOnlyConfirmed() {
        let permission = ChatDemo.prompts[0], plan = ChatDemo.prompts[2]
        XCTAssertEqual(permission.options.map(\.widens), [false, true, false])
        XCTAssertEqual(plan.options.map(\.widens), [true, false, false])
        XCTAssertFalse(ChatDemo.prompts.dropFirst(3).flatMap(\.options).contains(where: \.widens))

        var chat = ChatDemo()
        chat.ask(plan)
        let bare = chat.choose(plan.options[0])
        XCTAssertFalse(bare, "a widening option with no confirm")
        XCTAssertEqual(chat.prompt, plan, "the plan still waits")
        let confirmed = chat.choose(plan.options[0], confirmed: true)
        XCTAssertTrue(confirmed)
        XCTAssertNil(chat.prompt)
        XCTAssertTrue(chat.entries.contains(.chose("Yes, and auto-accept edits")))

        chat.ask(plan)
        let narrow = chat.choose(plan.options[1])
        XCTAssertTrue(narrow, "a narrow option goes at a tap")
        XCTAssertNil(chat.prompt)
    }

    /// The demo's Claude has a mode that switches; widening asks first; another agent has none.
    func testTheDemosClaudeSwitchesModesAndOtherAgentsHaveNone() {
        var chat = ChatDemo()
        XCTAssertEqual(chat.mode, .default)
        XCTAssertTrue(chat.switchMode(to: .plan))
        XCTAssertEqual(chat.mode, .plan)
        XCTAssertFalse(chat.switchMode(to: .auto), "a widening switch with no confirm")
        XCTAssertEqual(chat.mode, .plan)
        XCTAssertTrue(chat.switchMode(to: .auto, confirmed: true))
        XCTAssertEqual(chat.mode, .auto)

        chat.handoff(to: .codex)
        XCTAssertNil(chat.mode, "Codex has no modes")
        XCTAssertFalse(chat.switchMode(to: .plan))
        chat.handoff(to: .claude)
        XCTAssertEqual(chat.mode, .default)
    }

    /// While the demo's Claude works, a picked mode waits for its turn to end; the running
    /// mode cancels it.
    func testTheDemosClaudeQueuesAModeWhileItWorks() {
        var chat = ChatDemo()
        XCTAssertTrue(chat.send())
        XCTAssertTrue(chat.working)
        XCTAssertTrue(chat.switchMode(to: .plan))
        XCTAssertEqual(chat.mode, .default, "the running mode stays")
        XCTAssertEqual(chat.next, .plan)
        XCTAssertFalse(chat.switchMode(to: .auto), "a widening pick still asks")
        XCTAssertEqual(chat.next, .plan)
        XCTAssertTrue(chat.switchMode(to: .default))
        XCTAssertNil(chat.next, "the running mode cancels")
        XCTAssertTrue(chat.switchMode(to: .plan))
        chat.endTurn(chat.turn)
        XCTAssertFalse(chat.working)
        XCTAssertEqual(chat.mode, .plan)
        XCTAssertNil(chat.next)
        XCTAssertTrue(chat.switchMode(to: .default))
        XCTAssertEqual(chat.mode, .default, "an idle agent switches at once")
    }

    /// A second send starts a new turn: the end of the first one does not end it.
    func testAnEarlierTurnsEndLeavesTheNextTurnRunning() {
        var chat = ChatDemo()
        XCTAssertTrue(chat.send())
        let first = chat.turn
        chat.draft = "and the 403 case"
        XCTAssertTrue(chat.send())
        XCTAssertTrue(chat.switchMode(to: .plan))
        chat.endTurn(first)
        XCTAssertTrue(chat.working, "the second turn still runs")
        XCTAssertEqual(chat.mode, .default)
        XCTAssertEqual(chat.next, .plan)
        chat.endTurn(chat.turn)
        XCTAssertFalse(chat.working)
        XCTAssertEqual(chat.mode, .plan)
    }
}
