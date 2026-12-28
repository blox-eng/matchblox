import XCTest
import MatchbloxKit

/// The feed's clock, which a test moves past a wait at once.
private final class FeedClock: @unchecked Sendable {
    private let lock = NSLock()
    private var at = Date(timeIntervalSince1970: 1_765_900_000)

    func advance(_ seconds: TimeInterval) {
        lock.lock()
        at += seconds
        lock.unlock()
    }

    var now: Date {
        lock.lock()
        defer { lock.unlock() }
        return at
    }
}

private struct Refused: Error {}

/// A refusal in the host's own words, as `HostLinkCore.answerChat` throws them.
private struct Said: LocalizedError {
    let errorDescription: String?
}

/// A mode switch as the feed asked its host for it.
private struct ModeAct: Equatable {
    let mode: String
    let confirmed: Bool
}

/// The host the test plays: it keeps each send, older page, answer and mode switch, and
/// refuses sends, answers and switches while told to.
private final class FeedHost: @unchecked Sendable {
    private let lock = NSLock()
    private var sentLines: [String] = []
    private var pages: [ChatOlder] = []
    private var answered: [ChatAnswer] = []
    private var switched: [ModeAct] = []
    private var refusing = false
    private var refusal: any Error = Refused()

    func refuse(_ on: Bool, with error: any Error = Refused()) {
        lock.lock()
        refusing = on
        refusal = error
        lock.unlock()
    }

    private var currentRefusal: any Error {
        lock.lock()
        defer { lock.unlock() }
        return refusal
    }

    var sent: [String] {
        lock.lock()
        defer { lock.unlock() }
        return sentLines
    }

    var older: [ChatOlder] {
        lock.lock()
        defer { lock.unlock() }
        return pages
    }

    var answers: [ChatAnswer] {
        lock.lock()
        defer { lock.unlock() }
        return answered
    }

    var modes: [ModeAct] {
        lock.lock()
        defer { lock.unlock() }
        return switched
    }

    var link: ChatLink {
        ChatLink(
            send: { line in
                if self.take(line) { throw Refused() }
            },
            older: { stream, before, n in self.page(ChatOlder(stream: stream, before: before, n: n)) },
            answer: { answer in
                if self.take(answer) { throw self.currentRefusal }
            },
            mode: { mode, confirmed in
                if self.take(ModeAct(mode: mode, confirmed: confirmed)) { throw self.currentRefusal }
            }
        )
    }

    private func take(_ act: ModeAct) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        switched.append(act)
        return refusing
    }

    private func take(_ answer: ChatAnswer) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        answered.append(answer)
        return refusing
    }

    private func take(_ line: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        sentLines.append(line)
        return refusing
    }

    private func page(_ older: ChatOlder) {
        lock.lock()
        pages.append(older)
        lock.unlock()
    }
}

@MainActor
final class ChatFeedTests: XCTestCase {
    private let clock = FeedClock()
    private let host = FeedHost()

    private func feed(n: Int = 40) -> ChatFeed {
        let clock = clock
        return ChatFeed(n: n, link: host.link, now: { clock.now })
    }

    private func entry(_ id: String, _ kind: String = "assistant", _ text: String? = nil) -> ChatEntry {
        ChatEntry(id: id, at: "1765900000000000000:\(id)", kind: kind, text: text ?? "text of \(id)", segment: 1_765_900_000_000_000_000)
    }

    private func ids(_ feed: ChatFeed) -> [String] {
        feed.entries.map(\.id)
    }

    func testOpenShowsTheWindow() {
        let chat = feed()
        XCTAssertEqual(chat.state, .loading)
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user"), entry("u2#0")], more: true))
        XCTAssertEqual(chat.state, .live)
        XCTAssertEqual(ids(chat), ["u1#0", "u2#0"])
        XCTAssertTrue(chat.more)
    }

    func testAppendKeepsOrderAndDropsDuplicates() {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0"), entry("u2#0")], more: true))
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u2#0"), entry("u3#0")]))
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u4#0")]))
        XCTAssertEqual(ids(chat), ["u1#0", "u2#0", "u3#0", "u4#0"])
        XCTAssertTrue(chat.more, "a batch that follows says nothing of older entries")
    }

    func testReplaceSwapsTheWindow() {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0"), entry("u2#0")], more: true))
        chat.receive(ChatEntries(stream: "c1", entries: [entry("v1#0"), entry("v2#0")], replace: true))
        XCTAssertEqual(ids(chat), ["v1#0", "v2#0"])
        XCTAssertFalse(chat.more)
    }

    func testOlderPrependsAndKeepsTheAnchor() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u3#0"), entry("u4#0")], more: true))
        let first = chat.entries[0].at
        await chat.older()
        XCTAssertEqual(host.older, [ChatOlder(stream: "c1", before: first, n: 40)])

        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0"), entry("u2#0"), entry("u3#0")], older: true))
        XCTAssertEqual(ids(chat), ["u1#0", "u2#0", "u3#0", "u4#0"])
        XCTAssertEqual(chat.anchor, "u3#0", "the entry on screen stays in place")
        XCTAssertFalse(chat.more)

        await chat.older()
        XCTAssertEqual(host.older.count, 1, "with no older entries, nothing is asked")
    }

    func testASentMessageShowsAtOnceAsSending() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        let sent = chat.send("fix the test")
        XCTAssertEqual(chat.sending.map(\.text), ["fix the test"])
        XCTAssertEqual(chat.sending.first?.phase, .sending)
        await sent.value
        XCTAssertEqual(host.sent, ["fix the test"])
        XCTAssertEqual(chat.sending.first?.phase, .sending, "it waits for the transcript")
    }

    func testTheTranscriptConfirmsTheSendingBubble() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user", "fix the test")]))
        await chat.send("fix the test").value
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user", "fix the test")], replace: true))
        XCTAssertEqual(chat.sending.count, 1, "an entry the chat had before the send confirms nothing")

        clock.advance(30)
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u9#0", "user", "  fix the test\n")]))
        XCTAssertTrue(chat.sending.isEmpty)
        XCTAssertEqual(chat.entries.filter { $0.text.contains("fix the test") }.count, 2)
    }

    func testAFailedSendShowsRetry() async throws {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        host.refuse(true)
        await chat.send("fix the test").value
        let bubble = try XCTUnwrap(chat.sending.first)
        XCTAssertEqual(bubble.phase, .failed("Not sent. Tap to retry."))

        host.refuse(false)
        let again = chat.retry(bubble.id)
        XCTAssertEqual(chat.sending.first?.phase, .sending)
        await again.value
        XCTAssertEqual(host.sent, ["fix the test", "fix the test"])
        XCTAssertEqual(chat.sending.count, 1, "a retry keeps one bubble")
        XCTAssertEqual(chat.sending.first?.phase, .sending)
    }

    func testAnUnconfirmedSendSaysSoAfter60s() async throws {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        await chat.send("fix the test").value
        clock.advance(59)
        chat.tick()
        XCTAssertEqual(chat.sending.first?.phase, .sending)
        clock.advance(1)
        chat.tick()
        let bubble = try XCTUnwrap(chat.sending.first)
        XCTAssertEqual(bubble.phase, .unconfirmed("Sent, not in the chat yet."))

        await chat.retry(bubble.id).value
        XCTAssertEqual(host.sent, ["fix the test"], "a message that went is never sent twice")
        XCTAssertEqual(chat.sending.first?.phase, .unconfirmed("Sent, not in the chat yet."))
    }

    func testALateTranscriptLineClearsAnUnconfirmedBubble() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        await chat.send("also run the linter").value
        clock.advance(90)
        chat.tick()
        XCTAssertEqual(chat.sending.first?.phase, .unconfirmed("Sent, not in the chat yet."))

        chat.receive(ChatEntries(stream: "c1", entries: [entry("u2#0", "user", "also run the linter")]))
        XCTAssertTrue(chat.sending.isEmpty, "the transcript has it at last")
        XCTAssertEqual(chat.entries.filter { $0.text == "also run the linter" }.count, 1)
    }

    func testWorkingFromSendUntilTheTurnEnds() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        XCTAssertFalse(chat.working)
        let sent = chat.send("fix the test")
        XCTAssertTrue(chat.working, "the dots show at once")
        XCTAssertFalse(chat.turnRuns, "the last turn is the one before the message, and it is done")
        await sent.value
        chat.session(busy: false)
        XCTAssertTrue(chat.working, "the agent has not taken the message yet")
        chat.session(busy: true)
        XCTAssertTrue(chat.working)
        XCTAssertFalse(chat.turnRuns, "the transcript does not hold the message yet")

        chat.receive(ChatEntries(stream: "c1", entries: [entry("u2#0", "user", "fix the test")]))
        XCTAssertTrue(chat.working, "the agent still works on it")
        XCTAssertTrue(chat.turnRuns)
        chat.session(busy: false)
        XCTAssertFalse(chat.working)

        chat.session(busy: true)
        XCTAssertTrue(chat.working, "a turn the terminal started shows too")
    }

    func testAMessageSentWhileTheAgentWorksLeavesItsTurnRunning() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user")]))
        chat.session(busy: true)
        XCTAssertTrue(chat.turnRuns)
        await chat.send("and run lint").value
        XCTAssertTrue(chat.turnRuns)
    }

    func testOpenTimesOut() {
        let chat = feed()
        clock.advance(4)
        chat.tick()
        XCTAssertEqual(chat.state, .loading)
        clock.advance(1)
        chat.tick()
        XCTAssertEqual(chat.state, .failed("Can't open this chat. Open the terminal."))
    }

    func testAWindowAfterTheOpenWaitStillPages() {
        let chat = feed()
        clock.advance(5)
        chat.tick()
        XCTAssertEqual(chat.state, .failed("Can't open this chat. Open the terminal."))
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")], more: true))
        XCTAssertEqual(chat.state, .live)
        XCTAssertTrue(chat.more)
    }

    func testTheDotsStopWhenTheTurnEndedBeforeTheConfirm() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        await chat.send("fix the test").value
        chat.session(busy: true)
        chat.session(busy: false)
        XCTAssertTrue(chat.working, "the transcript lacks the message yet")
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u2#0", "user", "fix the test")]))
        XCTAssertFalse(chat.working)
    }

    func testTheDotsStopWhenASendIsNotConfirmed() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        await chat.send("fix the test").value
        clock.advance(60)
        chat.tick()
        XCTAssertFalse(chat.working)
    }

    func testEmpty() {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1"))
        XCTAssertEqual(chat.state, .empty)
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user")]))
        XCTAssertEqual(chat.state, .live)
    }

    func testAnOldHostShowsTheUpdateLine() {
        let chat = feed()
        chat.receive(ChatEntries(code: PaneCode.old, err: "This machine needs a matchblox update to show chat."))
        XCTAssertEqual(chat.state, .needsUpdate)

        let refused = feed()
        refused.receive(ChatEntries(code: PaneCode.notListed))
        XCTAssertEqual(refused.state, .failed("Can't open this chat. Open the terminal."))
    }

    /// Entries live only in memory: after a close, no file Pocket can write, and no default, holds
    /// their text.
    func testEntriesAreNeverStored() async throws {
        let start = Date().addingTimeInterval(-1)
        let secret = "entry-\(UUID().uuidString)"
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user", "ask \(secret)"), entry("u2#0", "assistant", secret)]))
        await chat.send("again \(secret)").value
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u3#0", "user", "again \(secret)")]))
        chat.close()
        XCTAssertTrue(chat.entries.isEmpty)
        XCTAssertTrue(chat.sending.isEmpty)

        UserDefaults.standard.synchronize()
        let defaults = UserDefaults.standard.dictionaryRepresentation().values.map { "\($0)" }
        XCTAssertFalse(defaults.contains { $0.contains(secret) }, "a default holds an entry")

        let files = FileManager.default
        var roots = [files.temporaryDirectory]
        if let bundle = Bundle.main.bundleIdentifier {
            for place in [FileManager.SearchPathDirectory.cachesDirectory, .applicationSupportDirectory] {
                roots += files.urls(for: place, in: .userDomainMask).map { $0.appendingPathComponent(bundle) }
            }
        }
        let needle = Data(secret.utf8)
        let keys: [URLResourceKey] = [.isRegularFileKey, .contentModificationDateKey, .fileSizeKey]
        for root in roots {
            guard let walk = files.enumerator(at: root, includingPropertiesForKeys: keys, errorHandler: { _, _ in true }) else { continue }
            for case let url as URL in walk {
                guard let values = try? url.resourceValues(forKeys: Set(keys)), values.isRegularFile == true,
                      let changed = values.contentModificationDate, changed >= start,
                      (values.fileSize ?? 0) < 8 << 20,
                      let bytes = try? Data(contentsOf: url) else { continue }
                XCTAssertNil(bytes.range(of: needle), "\(url.lastPathComponent) holds an entry")
            }
        }
    }

    // MARK: Prompts

    private let yes = PhonePromptOption(n: 1, text: "Yes")
    private let always = PhonePromptOption(n: 2, text: "Yes, and don't ask again for go test commands", widens: true)
    private let tellIt = PhonePromptOption(n: 3, text: "No, and tell Claude what to do differently", typed: true)

    private func permission(ticket: String = "t1", sign: String = "s1") -> PhonePrompt {
        PhonePrompt(
            kind: "permission", tool: "Bash", detail: "go test ./...", title: "Do you want to proceed?",
            options: [yes, always, tellIt], sign: sign, ticket: ticket
        )
    }

    private func questions() -> PhonePrompt {
        PhonePrompt(kind: "question", questions: [
            PhoneQuestion(question: "Which cases?", options: [PhoneOption(label: "HTTP 401"), PhoneOption(label: "Timeout")], multiSelect: true),
            PhoneQuestion(question: "Where?", options: [PhoneOption(label: "retry_test.go"), PhoneOption(label: "client_test.go")]),
        ], ask: "toolu_1", typed: true)
    }

    /// A tap shows the answer at once, before the host replies; the card settles into its line
    /// when the snapshot no longer shows the prompt, under the entry it came after.
    func testAnAnswerShowsAtOnceAndSettlesWhenThePromptClears() async throws {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "tool", #"{"command":"go test ./..."}"#)]))
        chat.session(prompt: permission())
        XCTAssertEqual(chat.prompt?.phase, .open)
        XCTAssertEqual(chat.prompt?.after, "u1#0")

        let answered = try XCTUnwrap(chat.choose(yes))
        XCTAssertEqual(chat.prompt?.phase, .answering("Yes"), "the answer shows before any reply")
        await answered.value
        XCTAssertEqual(host.answers, [.choose(yes, sign: "s1")])

        chat.session(prompt: permission(ticket: "t2"))
        XCTAssertEqual(chat.prompt?.phase, .answering("Yes"), "the same menu, before its redraw, keeps the answer")
        XCTAssertNil(chat.choose(always), "an answered card takes no second answer")

        chat.session(prompt: nil)
        XCTAssertNil(chat.prompt)
        XCTAssertEqual(chat.chosen.map(\.text), ["Yes"])
        XCTAssertEqual(chat.chosen.first?.after, "u1#0")
        XCTAssertEqual(host.answers.count, 1)
    }

    /// An option that lets the agent run without asking goes only with the person's confirm,
    /// and carries it; any other option goes at a tap, with no confirm.
    func testAWideningOptionGoesOnlyConfirmed() async throws {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        chat.session(prompt: permission())
        XCTAssertNil(chat.choose(always), "a widening option with no confirm")
        XCTAssertEqual(chat.prompt?.phase, .open, "the card stays open")
        XCTAssertTrue(host.answers.isEmpty)

        await chat.choose(always, confirmed: true)?.value
        XCTAssertEqual(chat.prompt?.phase, .answering(always.text))
        XCTAssertEqual(host.answers, [.choose(always, sign: "s1", confirmed: true)])

        let other = feed()
        other.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        other.session(prompt: permission())
        await other.choose(yes, confirmed: true)?.value
        XCTAssertEqual(host.answers.last, ChatAnswer.choose(yes, sign: "s1"), "a narrow option carries no confirm")
    }

    /// A refused answer brings the card back with its words; the next snapshot's ticket goes
    /// with the next tap.
    func testARefusedAnswerBringsTheCardBack() async throws {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        chat.session(prompt: permission())
        host.refuse(true)
        await chat.choose(yes)?.value
        XCTAssertEqual(chat.prompt?.phase, .failed("Not sent. Tap to try again."))
        XCTAssertTrue(chat.chosen.isEmpty)

        chat.session(prompt: permission(ticket: "t2"))
        XCTAssertEqual(chat.prompt?.prompt.ticket, "t2")
        XCTAssertEqual(chat.prompt?.phase, .failed("Not sent. Tap to try again."), "a new ticket is not an answer")

        host.refuse(false)
        await chat.choose(always, confirmed: true)?.value
        XCTAssertEqual(chat.prompt?.phase, .answering(always.text))
        XCTAssertEqual(host.answers.count, 2)
    }

    /// The person answered in the terminal first: the card goes, with no error and no line.
    func testAPromptTheTerminalAnsweredClosesTheCard() {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        chat.session(prompt: permission())
        chat.session(prompt: nil)
        XCTAssertNil(chat.prompt)
        XCTAssertTrue(chat.chosen.isEmpty)
        XCTAssertTrue(host.answers.isEmpty)
    }

    /// An answer whose refusal comes after the prompt cleared leaves no line that says it went.
    func testAnAnswerRefusedAfterThePromptClearedLeavesNoLine() async {
        let chat = feed()
        chat.session(prompt: permission())
        host.refuse(true)
        let answered = chat.choose(yes)
        chat.session(prompt: nil)
        await answered?.value
        XCTAssertNil(chat.prompt)
        XCTAssertTrue(chat.chosen.isEmpty)
    }

    /// A typed option takes the person's line; the line goes to the agent as a message once its
    /// screen no longer shows the menu.
    func testATypedOptionSendsItsLineOnceThePromptIsGone() async {
        let chat = feed()
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0")]))
        chat.session(prompt: permission())
        XCTAssertNil(chat.choose(tellIt), "a typed option needs its line")
        XCTAssertNil(chat.choose(tellIt, typed: "  \n"))
        XCTAssertTrue(host.answers.isEmpty)

        await chat.choose(tellIt, typed: " run only the retry tests ")?.value
        XCTAssertEqual(host.answers, [.choose(tellIt, sign: "s1")])
        XCTAssertTrue(chat.sending.isEmpty, "the line waits until the menu is gone")

        chat.session(prompt: nil)
        XCTAssertEqual(chat.sending.map(\.text), ["run only the retry tests"])
        XCTAssertEqual(chat.chosen.map(\.text), [tellIt.text])
    }

    /// Questions are stepped through on the phone and go in one pick: each question's picks and
    /// typed line, as `said.Answer` takes them.
    func testQuestionsGoInOnePick() async throws {
        let chat = feed()
        chat.session(prompt: questions())
        XCTAssertNil(chat.pick([PhoneChoice(picks: [1])]), "every question needs its answer")
        XCTAssertNil(chat.pick([PhoneChoice(picks: [1]), PhoneChoice(picks: [1, 2])]), "a single choice takes one answer")
        XCTAssertNil(chat.pick([PhoneChoice(picks: [3]), PhoneChoice(picks: [1])]), "an option the question lacks")
        XCTAssertNil(chat.choose(yes), "a question is answered by a pick, not a menu choice")

        let choices = [PhoneChoice(picks: [1, 2]), PhoneChoice(picks: [], text: "integration_test.go")]
        let picked = try XCTUnwrap(chat.pick(choices))
        XCTAssertEqual(chat.prompt?.phase, .answering("HTTP 401, Timeout · integration_test.go"))
        await picked.value
        XCTAssertEqual(host.answers, [.pick(PhoneAnswer(id: "toolu_1", choices: choices))])
    }

    /// A menu whose snapshot gave this phone no ticket is answered in the terminal: nothing is sent.
    func testAMenuWithNoTicketSendsNothing() {
        let chat = feed()
        chat.session(prompt: permission(ticket: ""))
        XCTAssertNil(chat.choose(yes))
        XCTAssertEqual(chat.prompt?.phase, .open)
        XCTAssertTrue(host.answers.isEmpty)
    }

    /// A new menu in place of the answered one settles the answer and opens its own card.
    func testANewPromptSettlesTheAnsweredOne() async {
        let chat = feed()
        chat.session(prompt: permission())
        await chat.choose(yes)?.value
        chat.session(prompt: permission(sign: "s2"))
        XCTAssertEqual(chat.chosen.map(\.text), ["Yes"])
        XCTAssertEqual(chat.prompt?.phase, .open)
        XCTAssertEqual(chat.prompt?.prompt.sign, "s2")
    }

    /// A prompt that shows before the chat's first window still keeps its answer's line under
    /// the entry it answered: the window's newest.
    func testAPromptBeforeTheWindowKeepsItsLineUnderTheWindowsNewest() async {
        let chat = feed()
        chat.session(prompt: permission())
        XCTAssertNil(chat.prompt?.after)
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u1#0", "user"), entry("u2#0", "tool")]))
        XCTAssertEqual(chat.prompt?.after, "u2#0")
        chat.receive(ChatEntries(stream: "c1", entries: [entry("u3#0")]))
        XCTAssertEqual(chat.prompt?.after, "u2#0", "a later batch does not move it")

        await chat.choose(yes)?.value
        chat.session(prompt: nil)
        XCTAssertEqual(chat.chosen.first?.after, "u2#0")
    }

    /// A refusal that says what to do shows its own words; any other, the generic ones.
    func testARefusalWithItsOwnWordsShowsThem() async {
        let chat = feed()
        chat.session(prompt: permission())
        host.refuse(true, with: Said(errorDescription: "The question changed. Open the match to see it."))
        await chat.choose(yes)?.value
        XCTAssertEqual(chat.prompt?.phase, .failed("The question changed. Open the match to see it."))

        host.refuse(true, with: Said(errorDescription: "Answer this in the terminal."))
        await chat.choose(yes)?.value
        XCTAssertEqual(chat.prompt?.phase, .failed("Answer this in the terminal."))

        host.refuse(true, with: Said(errorDescription: "pane %1 cannot be read"))
        await chat.choose(yes)?.value
        XCTAssertEqual(chat.prompt?.phase, .failed("Not sent. Tap to try again."))
    }

    /// The same menu again, with a fresh ticket more than 2 s after the answer, is a new ask the
    /// answer did not end: the card opens again. Sooner, it is the menu before its redraw.
    func testTheSameMenuWithAFreshTicketLaterOpensTheCardAgain() async {
        let chat = feed()
        chat.session(prompt: permission(ticket: "t1"))
        await chat.choose(tellIt, typed: "run only the retry tests")?.value
        clock.advance(1)
        chat.session(prompt: permission(ticket: "t2"))
        XCTAssertEqual(chat.prompt?.phase, .answering(tellIt.text))

        clock.advance(1.5)
        chat.session(prompt: permission(ticket: "t1"))
        XCTAssertEqual(chat.prompt?.phase, .answering(tellIt.text), "the ticket it answered with is no fresh one")
        chat.session(prompt: permission(ticket: "t3"))
        XCTAssertEqual(chat.prompt?.phase, .open)
        XCTAssertEqual(chat.prompt?.prompt.ticket, "t3")

        chat.session(prompt: nil)
        XCTAssertTrue(chat.chosen.isEmpty, "an answer the menu outlived leaves no line")
        XCTAssertTrue(chat.sending.isEmpty, "nor sends its typed line")
    }

    /// The chip shows the snapshot's mode; a session with no mode, or one this app does not
    /// know, shows none.
    func testTheChipShowsTheSessionsMode() {
        let chat = feed()
        XCTAssertNil(chat.mode, "no snapshot, no chip")
        chat.session(mode: "acceptEdits")
        XCTAssertEqual(chat.mode, .acceptEdits)
        chat.session(mode: "")
        XCTAssertNil(chat.mode, "a Codex session has no mode")
        chat.session(mode: "dream")
        XCTAssertNil(chat.mode, "a mode newer than this app shows no chip")
    }

    /// A pick shows the new mode before any reply, sends the `mode:` act, and settles on the
    /// snapshot: an older snapshot does not flip it back, the snapshot's own mode does.
    func testASwitchShowsAtOnceAndSettlesOnTheSnapshot() async throws {
        let chat = feed()
        chat.session(mode: "default")
        let switching = try XCTUnwrap(chat.switchMode(to: .plan))
        XCTAssertEqual(chat.mode, .plan, "the new mode shows before any reply")
        XCTAssertNil(chat.switchMode(to: .default), "one switch at a time")
        await switching.value
        XCTAssertEqual(host.modes, [ModeAct(mode: "plan", confirmed: false)])

        chat.session(mode: "default")
        XCTAssertEqual(chat.mode, .plan, "a snapshot from before the switch keeps the new mode")
        chat.session(mode: "plan")
        XCTAssertEqual(chat.mode, .plan)
        chat.session(mode: "default")
        XCTAssertEqual(chat.mode, .default, "once settled, the snapshot wins: the terminal switched it back")
    }

    /// A switch the snapshot never shows gives way to the snapshot after a moment.
    func testASwitchTheSnapshotNeverShowsGivesWay() async throws {
        let chat = feed()
        chat.session(mode: "default")
        await chat.switchMode(to: .plan)?.value
        clock.advance(3)
        chat.session(mode: "default")
        XCTAssertEqual(chat.mode, .default)
    }

    /// A refused switch puts the chip back and says why, in the service's words, for a while.
    func testARefusedSwitchShowsTheWordsAndGoesBack() async throws {
        let chat = feed()
        chat.session(mode: "default")
        let words = "Couldn't switch to plan mode. Switch it in the terminal."
        host.refuse(true, with: Said(errorDescription: words))
        await chat.switchMode(to: .plan)?.value
        XCTAssertEqual(chat.mode, .default, "the chip goes back")
        XCTAssertEqual(chat.modeRefusal, words)

        clock.advance(6)
        chat.tick()
        XCTAssertNil(chat.modeRefusal, "the words go after a while")

        host.refuse(true, with: Said(errorDescription: words))
        await chat.switchMode(to: .plan)?.value
        host.refuse(false)
        let again = chat.switchMode(to: .plan)
        XCTAssertNil(chat.modeRefusal, "a new switch clears the old words")
        await again?.value
        XCTAssertEqual(chat.mode, .plan)
    }

    /// The phone never widens a mode without the person's confirm in that moment: accept edits,
    /// auto and bypass send nothing unconfirmed, and carry the confirm when confirmed. Plan and
    /// default need none.
    func testAWideningSwitchNeedsTheConfirm() async throws {
        let chat = feed()
        chat.session(mode: "default")
        for mode in [ChatMode.acceptEdits, .auto, .bypassPermissions] {
            XCTAssertNil(chat.switchMode(to: mode), mode.rawValue)
            XCTAssertEqual(chat.mode, .default, mode.rawValue)
        }
        XCTAssertTrue(host.modes.isEmpty, "an unconfirmed widening sent an act")

        await chat.switchMode(to: .auto, confirmed: true)?.value
        XCTAssertEqual(host.modes, [ModeAct(mode: "auto", confirmed: true)])
        chat.session(mode: "auto")
        await chat.switchMode(to: .plan, confirmed: true)?.value
        XCTAssertEqual(host.modes.last, ModeAct(mode: "plan", confirmed: false), "a narrowing carries no confirm")
    }

    /// A session with no mode, or a pick of the mode it is in, sends nothing.
    func testNoModeOrTheSameModeSendsNothing() {
        let chat = feed()
        chat.session(mode: "")
        XCTAssertNil(chat.switchMode(to: .plan))
        chat.session(mode: "plan")
        XCTAssertNil(chat.switchMode(to: .plan))
        XCTAssertTrue(host.modes.isEmpty)
    }

    /// Each mode's look: plan tints the input and has its placeholder, accept edits marks edit
    /// rows Applied, auto and bypass tint amber with their line. Only the widening modes ask.
    func testEachModesLook() {
        XCTAssertEqual(ChatMode.allCases.map(\.rawValue), ["default", "acceptEdits", "plan", "auto", "bypassPermissions"])
        XCTAssertEqual(ChatMode.plan.tint, .plan)
        XCTAssertEqual(ChatMode.plan.placeholder, "Plan with Claude…")
        XCTAssertEqual(ChatMode.acceptEdits.editLabel, "Applied")
        XCTAssertEqual(ChatMode.default.editLabel, "Changed")
        for mode in [ChatMode.auto, .bypassPermissions] {
            XCTAssertEqual(mode.tint, .amber, mode.rawValue)
            XCTAssertEqual(mode.note, "Runs without asking", mode.rawValue)
        }
        XCTAssertEqual(ChatMode.default.tint, .plain)
        XCTAssertNil(ChatMode.default.placeholder)
        XCTAssertNil(ChatMode.default.note)
        XCTAssertEqual(ChatMode.allCases.filter(\.widens), [.acceptEdits, .auto, .bypassPermissions])
        XCTAssertEqual(ChatMode.widenQuestion, "Runs without asking. Switch?")
    }

    /// A pick while the agent works waits for its turn to end: the chip keeps the running mode
    /// and shows the picked one as "after this turn", and the snapshot settles it.
    func testAPickMidTurnShowsAfterThisTurn() async throws {
        let chat = feed()
        chat.session(busy: true)
        chat.session(mode: "default")
        let picking = try XCTUnwrap(chat.switchMode(to: .plan))
        XCTAssertEqual(chat.mode, .default, "the running mode stays until the turn ends")
        XCTAssertEqual(chat.next, .plan, "the pick shows at once")
        XCTAssertEqual(chat.nextLabel, "Plan · after this turn")
        XCTAssertEqual(chat.nextNote, "Plan applies after this turn.")
        await picking.value
        XCTAssertEqual(host.modes, [ModeAct(mode: "plan", confirmed: false)])

        chat.session(mode: "default", next: "")
        XCTAssertEqual(chat.next, .plan, "a snapshot from before the pick keeps it")
        chat.session(mode: "default", next: "plan")
        XCTAssertEqual(chat.next, .plan)
        chat.session(busy: false)
        chat.session(mode: "plan", next: "")
        XCTAssertEqual(chat.mode, .plan)
        XCTAssertNil(chat.next, "the turn ended and the switch ran")
        XCTAssertNil(chat.nextNote)
    }

    /// The latest pick mid-turn replaces a queued one; the queued mode again sends nothing.
    func testTheLatestPickMidTurnReplacesTheQueuedOne() async throws {
        let chat = feed()
        chat.session(busy: true)
        chat.session(mode: "default", next: "plan")
        XCTAssertNil(chat.switchMode(to: .plan), "the mode already queued")
        await chat.switchMode(to: .acceptEdits, confirmed: true)?.value
        XCTAssertEqual(chat.next, .acceptEdits)
        XCTAssertEqual(host.modes, [ModeAct(mode: "acceptEdits", confirmed: true)])
        chat.session(mode: "default", next: "acceptEdits")
        XCTAssertEqual(chat.next, .acceptEdits)
    }

    /// Picking the running mode mid-turn cancels the queued one, with no confirm: it widens
    /// nothing. With nothing queued it sends nothing.
    func testPickingTheRunningModeMidTurnCancels() async throws {
        let chat = feed()
        chat.session(busy: true)
        chat.session(mode: "auto")
        XCTAssertNil(chat.switchMode(to: .auto), "nothing queued, nothing to cancel")
        chat.session(mode: "auto", next: "plan")
        let cancelling = try XCTUnwrap(chat.switchMode(to: .auto))
        XCTAssertNil(chat.next, "the cancel shows at once")
        XCTAssertEqual(chat.mode, .auto)
        await cancelling.value
        XCTAssertEqual(host.modes, [ModeAct(mode: "auto", confirmed: false)], "a cancel carries no confirm")
        chat.session(mode: "auto", next: "plan")
        XCTAssertNil(chat.next, "a snapshot from before the cancel keeps it cancelled")
        chat.session(mode: "auto", next: "")
        XCTAssertNil(chat.next)
    }

    /// A widening pick mid-turn still needs the person's confirm when it is picked.
    func testAWideningPickMidTurnNeedsTheConfirm() async throws {
        let chat = feed()
        chat.session(busy: true)
        chat.session(mode: "plan")
        XCTAssertNil(chat.switchMode(to: .auto))
        XCTAssertNil(chat.next)
        XCTAssertTrue(host.modes.isEmpty, "an unconfirmed widening sent an act")
        await chat.switchMode(to: .auto, confirmed: true)?.value
        XCTAssertEqual(chat.next, .auto)
        XCTAssertEqual(host.modes, [ModeAct(mode: "auto", confirmed: true)])
    }

    /// A refused pick mid-turn shows the service's words and queues nothing.
    func testARefusedPickMidTurnQueuesNothing() async throws {
        let chat = feed()
        chat.session(busy: true)
        chat.session(mode: "default")
        host.refuse(true, with: Said(errorDescription: "This session ended."))
        await chat.switchMode(to: .plan)?.value
        XCTAssertNil(chat.next)
        XCTAssertEqual(chat.modeRefusal, "This session ended.")
    }

    /// A queued switch that failed at the turn's end says why for a while, once.
    func testAQueuedSwitchThatFailedSaysWhy() {
        let chat = feed()
        let words = "Couldn't switch to plan mode. Switch it in the terminal."
        chat.session(mode: "default", next: "", failed: words)
        XCTAssertEqual(chat.modeRefusal, words)
        XCTAssertNil(chat.next)
        clock.advance(6)
        chat.tick()
        XCTAssertNil(chat.modeRefusal)
        chat.session(mode: "default", next: "", failed: words)
        XCTAssertNil(chat.modeRefusal, "the same failure again is not news")
    }
}
