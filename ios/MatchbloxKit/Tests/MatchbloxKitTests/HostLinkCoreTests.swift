import XCTest
import MatchbloxKit

/// A computer the test plays: each dial is a new connection, each line the link writes is kept.
private actor FakeLink: LinkTransport {
    private(set) var dials = 0
    private(set) var written: [Data] = []
    private var failures: [ConnectFailure]
    private var host: AsyncStream<Data>.Continuation?
    /// The line a refused open stops with, as the app's transport says for a key Face ID did not unlock.
    private let locked: String?

    init(failures: [ConnectFailure] = [], locked: String? = nil) {
        self.failures = failures
        self.locked = locked
    }

    func stopLine(for failure: ConnectFailure) -> String? {
        failure == .refused ? locked : nil
    }

    func open() async throws(ConnectFailure) -> AsyncStream<Data> {
        dials += 1
        if !failures.isEmpty { throw failures.removeFirst() }
        let (stream, host) = AsyncStream<Data>.makeStream()
        self.host = host
        return stream
    }

    /// The next open line waits in `write` until `releaseOpen`, as a write does on a dying link.
    private var holdNextOpen = false
    private var heldOpen: CheckedContinuation<Void, Never>?

    func holdTheNextOpen() { holdNextOpen = true }

    func releaseOpen() {
        heldOpen?.resume()
        heldOpen = nil
    }

    func write(_ data: Data) async {
        written.append(data)
        guard holdNextOpen, String(decoding: data, as: UTF8.self).contains(#""kind":"open""#) else { return }
        holdNextOpen = false
        await withCheckedContinuation { heldOpen = $0 }
    }

    func close() {
        host?.finish()
        host = nil
    }

    func say(_ line: String) {
        host?.yield(Data((line + "\n").utf8))
    }

    /// The next open fails so.
    func fail(_ failure: ConnectFailure) {
        failures.append(failure)
    }

}

/// The lines of one kind the link wrote, as JSON objects.
private func sent(_ kind: String, on link: FakeLink) async -> [[String: Any]] {
    await link.written.compactMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] }
        .filter { $0["kind"] as? String == kind }
}

/// The link's clock, which a test moves past a wait at once.
private final class LinkClock: @unchecked Sendable {
    private let lock = NSLock()
    private var shift = Duration.zero

    func advance(_ by: Duration) {
        lock.lock()
        shift += by
        lock.unlock()
    }

    var now: ContinuousClock.Instant {
        lock.lock()
        defer { lock.unlock() }
        return ContinuousClock.now + shift
    }
}

private final class Seen: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [String] = []

    func add(_ item: String) {
        lock.lock()
        items.append(item)
        lock.unlock()
    }

    var all: [String] {
        lock.lock()
        defer { lock.unlock() }
        return items
    }
}

final class HostLinkCoreTests: XCTestCase {
    private let id = "a1b2c3d4e5f6"

    private func hello(panes: Bool = true) -> String {
        #"{"kind":"hello","body":{"version":\#(PhoneStream.version),"host":"desk","phone":true,"panes":\#(panes)}}"#
    }

    private func snapshot(seq: UInt64, text: String = "ready") -> PaneSnapshot {
        PaneSnapshot(seq: seq, cols: 80, rows: 24, cursorX: 0, cursorY: 0, alt: false, cursorOn: true,
                     keypadCursor: false, keypad: false, scrollUpper: 0, scrollLower: 23, text: text)
    }

    private func envelope<B: Encodable>(_ kind: String, id: String? = nil, _ body: B) throws -> String {
        let json = try XCTUnwrap(String(data: JSONEncoder().encode(body), encoding: .utf8))
        let head = id.map { #","id":"\#($0)""# } ?? ""
        return #"{"kind":"\#(kind)"\#(head),"body":\#(json)}"#
    }

    private func until(_ what: String, tries: Int = 500, _ check: () async -> Bool) async {
        for _ in 0..<tries {
            if await check() { return }
            try? await Task.sleep(for: .milliseconds(10))
        }
        XCTFail("timed out waiting for \(what)")
    }

    /// Waits for the link's open of `id` and answers it with a fresh screen on `stream`.
    private func answerOpen(_ link: FakeLink, count: Int, stream: String, seq: UInt64) async throws {
        await until("open \(count)") { await sent("open", on: link).count >= count }
        let opens = await sent("open", on: link)
        let request = try XCTUnwrap(opens[count - 1]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: stream, snapshot: snapshot(seq: seq))))
    }

    func testTheReviewFeedHasTheCardsOfEachSnapshot() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "build-box")
        var feed = core.feed().makeAsyncIterator()
        let seen = Seen()
        let reading = Task {
            for await cards in core.reviewFeed() {
                seen.add(cards.reviews.map(\.name).joined(separator: ","))
            }
        }
        defer { reading.cancel() }

        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()
        let body = try XCTUnwrap(String(data: ReviewWireTests.vector()["snapshot"] ?? Data(), encoding: .utf8))
        await link.say(#"{"kind":"snapshot","body":\#(body)}"#)
        _ = await feed.next()

        await until("the card") { seen.all.last == "api-fix" }
    }

    func testChatDistinguishesAnOlderHostFromARetryableRead() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let refusals = [
            ("a phone answers questions, and a menu by the ticket its notification carried", true),
            ("unknown action", true),
            ("The host could not read this transcript", false)
        ]
        let session = id
        for (index, refusal) in refusals.enumerated() {
            let (reason, needsUpdate) = refusal
            let read = Task { try await core.chatDestinations(id: session, machine: nil) }
            await until("the chat read") { await sent("act", on: link).count > index }
            let requests = await sent("act", on: link)
            let request = try XCTUnwrap(requests[index]["id"] as? String)
            await link.say(try envelope("result", id: request, ["err": reason]))
            do {
                _ = try await read.value
                XCTFail("the host refused the read")
            } catch let error as ChatReadError {
                XCTAssertEqual(error.requiresHostUpdate, needsUpdate)
                XCTAssertEqual(error.canRetry, !needsUpdate)
            }
        }
    }

    /// The toggle keeps the view on the session's machine, and a refusal comes back in its words.
    func testAViewChoiceGoesToTheSessionsMachine() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        let kept = Task { try await core.keepChatView("terminal", id: session, machine: "build-box") }
        await until("the act") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "chat-view")
        XCTAssertEqual(body["text"] as? String, "terminal")
        XCTAssertEqual(body["id"] as? String, session)
        XCTAssertEqual(body["host"] as? String, "build-box")
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        await link.say(try envelope("result", id: request, ["err": "This session has no chat."]))
        do {
            try await kept.value
            XCTFail("the host refused the view")
        } catch let error as ChatReadError {
            XCTAssertEqual(error.errorDescription, "This session has no chat.")
        }
    }

    /// The session's snapshot, with the prompt its agent shows: `prompt` is its JSON.
    private func asking(_ prompt: String) -> String {
        #"{"kind":"snapshot","body":{"host":"desk","sessions":[{"id":"\#(id)","host":"desk","pane":"%1","name":"api-fix","word":"idle","prompt":\#(prompt)}]}}"#
    }

    /// An option that lets the agent run without asking goes with `confirm: "y"`, and only with
    /// the person's confirm; without it nothing is sent.
    func testAWideningAnswerCarriesTheConfirm() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        let auto = PhonePromptOption(n: 1, text: "Yes, and auto-accept edits", widens: true)
        await link.say(asking(#"{"kind":"plan","options":[{"n":1,"text":"Yes, and auto-accept edits","widens":true},{"n":2,"text":"No, keep planning"}],"sign":"s1","ticket":"t1"}"#))
        await until("the prompt") { await core.chatSession(id: session)?.prompt?.ticket == "t1" }

        do {
            try await core.answerChat(.choose(auto, sign: "s1"), id: session, machine: nil)
            XCTFail("a widening option went with no confirm")
        } catch is ChatReadError {}
        let unsent = await sent("act", on: link)
        XCTAssertTrue(unsent.isEmpty, "an unconfirmed widening option sent an act")

        let chosen = Task { try await core.answerChat(.choose(auto, sign: "s1", confirmed: true), id: session, machine: nil) }
        await until("the choice") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "choose:%1")
        XCTAssertEqual(body["confirm"] as? String, "y")
        XCTAssertEqual(body["ticket"] as? String, "t1")
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        await link.say(try envelope("result", id: request, [String: String]()))
        try await chosen.value
    }

    /// A menu is answered with `choose:` and the ticket and sign of the snapshot now, never with
    /// a card's old ones; a question with `pick:` and its call. A changed menu, or one with no
    /// ticket for this phone, sends nothing.
    func testAChatAnswerCarriesTheSnapshotsTicketAndSign() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        let no = PhonePromptOption(n: 2, text: "No, and tell Claude what to do differently", typed: true)
        await link.say(asking(#"{"kind":"permission","options":[{"n":1,"text":"Yes"},{"n":2,"text":"No, and tell Claude what to do differently","typed":true}],"sign":"s1","ticket":"t1"}"#))
        await until("the prompt") { await core.chatSession(id: session)?.prompt?.ticket == "t1" }

        let chosen = Task { try await core.answerChat(.choose(no, sign: "s1"), id: session, machine: "build-box") }
        await until("the choice") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "choose:%1")
        XCTAssertEqual(body["text"] as? String, "2\u{0}No, and tell Claude what to do differently\u{0}s1")
        XCTAssertEqual(body["ticket"] as? String, "t1")
        XCTAssertEqual(body["host"] as? String, "build-box")
        XCTAssertNil(body["pid"], "the app sends no pid")
        XCTAssertEqual(body["confirm"] as? String, "", "a narrow option carries no confirm")
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        await link.say(try envelope("result", id: request, [String: String]()))
        try await chosen.value

        do {
            try await core.answerChat(.choose(no, sign: "s0"), id: session, machine: nil)
            XCTFail("a card of a menu that changed answered it")
        } catch let error as ChatReadError {
            XCTAssertEqual(error.errorDescription, "The question changed. Open the match to see it.")
        }

        await link.say(asking(#"{"kind":"permission","options":[{"n":1,"text":"Yes"}],"sign":"s2"}"#))
        await until("the menu with no ticket") { await core.chatSession(id: session)?.prompt?.sign == "s2" }
        do {
            try await core.answerChat(.choose(PhonePromptOption(n: 1, text: "Yes"), sign: "s2"), id: session, machine: nil)
            XCTFail("a menu with no ticket was answered")
        } catch is ChatReadError {}
        let afterRefusals = await sent("act", on: link)
        XCTAssertEqual(afterRefusals.count, 1, "a refused answer sent an act")

        await link.say(asking(#"{"kind":"question","ask":"toolu_1","typed":true,"questions":[{"question":"Which cases?","options":[{"label":"HTTP 401"}]}]}"#))
        await until("the question") { await core.chatSession(id: session)?.prompt?.ask == "toolu_1" }
        let answer = PhoneAnswer(id: "toolu_1", choices: [PhoneChoice(picks: [1])])
        let picked = Task { try await core.answerChat(.pick(answer), id: session, machine: nil) }
        await until("the pick") { await sent("act", on: link).count == 2 }
        let picks = await sent("act", on: link)
        let pick = try XCTUnwrap(picks.last?["body"] as? [String: Any])
        XCTAssertEqual(pick["rec_id"] as? String, "pick:%1")
        XCTAssertEqual(pick["confirm"] as? String, "y")
        let text = try XCTUnwrap(pick["text"] as? String)
        XCTAssertEqual(try JSONDecoder().decode(PhoneAnswer.self, from: Data(text.utf8)), answer)
        let pickRequest = try XCTUnwrap(picks.last?["id"] as? String)
        await link.say(try envelope("result", id: pickRequest, [String: String]()))
        try await picked.value
    }

    /// A mode switch goes to the session's pane on its machine, with the confirm only when the
    /// person gave it; a refusal comes back in the service's words.
    func testAModeSwitchGoesToTheSessionsPane() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        await link.say(#"{"kind":"snapshot","body":{"host":"desk","sessions":[{"id":"\#(id)","host":"desk","pane":"%1","name":"api-fix","agent":"claude","word":"idle","mode":"default"}]}}"#)
        await until("the mode") { await core.chatSession(id: session)?.mode == "default" }

        let planned = Task { try await core.switchChatMode("plan", confirmed: false, id: session, machine: "build-box") }
        await until("the switch") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "mode:%1")
        XCTAssertEqual(body["id"] as? String, session)
        XCTAssertEqual(body["text"] as? String, "plan")
        XCTAssertEqual(body["confirm"] as? String, "")
        XCTAssertEqual(body["host"] as? String, "build-box")
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        let words = "Couldn't switch to plan mode. Switch it in the terminal."
        await link.say(try envelope("result", id: request, ["err": words]))
        do {
            try await planned.value
            XCTFail("the service refused the switch")
        } catch let error as ChatReadError {
            XCTAssertEqual(error.errorDescription, words)
        }

        let auto = Task { try await core.switchChatMode("auto", confirmed: true, id: session, machine: nil) }
        await until("the confirmed switch") { await sent("act", on: link).count == 2 }
        let autoActs = await sent("act", on: link)
        let confirmed = try XCTUnwrap(autoActs.last?["body"] as? [String: Any])
        XCTAssertEqual(confirmed["text"] as? String, "auto")
        XCTAssertEqual(confirmed["confirm"] as? String, "y")
        XCTAssertNil(confirmed["host"], "the desk's own session names no machine")
        let autoRequest = try XCTUnwrap(autoActs.last?["id"] as? String)
        await link.say(try envelope("result", id: autoRequest, [String: String]()))
        try await auto.value
    }

    func testChatCanReadAgainAfterAnUnansweredRequest() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        do {
            _ = try await core.chatDestinations(id: id, machine: nil)
            XCTFail("the host did not answer the first request")
        } catch let error as ChatReadError {
            XCTAssertTrue(error.canRetry)
        }

        let session = id
        let next = Task { try await core.chatDestinations(id: session, machine: nil) }
        await until("the next read") { await sent("act", on: link).count == 2 }
        let requests = await sent("act", on: link)
        let request = try XCTUnwrap(requests.last?["id"] as? String)
        await link.say(#"{"kind":"result","id":"\#(request)","body":{"body":{"pane":"%1","choices":[{"agent":"codex","account":"Work"}]}}}"#)
        let received = try await next.value
        XCTAssertEqual(received.choices.map(\.agent), ["codex"])
        XCTAssertEqual(received.choices.map(\.account), ["Work"])
    }

    /// The ask for the choices says `full`: a host that knows the word names every account.
    func testAskingSendsFull() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        let read = Task { try await core.chatDestinations(id: session, machine: nil) }
        await until("the ask") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "chat-destinations")
        XCTAssertEqual(body["text"] as? String, "full")
        XCTAssertEqual(body["id"] as? String, session)
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        await link.say(#"{"kind":"result","id":"\#(request)","body":{"body":{"pane":"%1","choices":[{"agent":"claude","account":"personal","keeps":true}],"now":{"agent":"claude","account":"work"},"state":"rests"}}}"#)
        let received = try await read.value
        XCTAssertTrue(received.isFull)
        XCTAssertEqual(received.state, "rests")
        XCTAssertEqual(received.choices.map(\.keeps), [true])
    }

    /// A hand off carries its note and its time, and gives the id of its record. An empty note
    /// is left out, and an older host's answer with no id gives none.
    func testHandoffSendsNoteAndWhen() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let session = id
        let to = ChatDestination(agent: "codex", account: "work", login: "alice@work.example")
        let handed = Task {
            try await core.handoffChat(to: to, note: "Start with the lint failure.", when: "after", id: session, machine: "build-box")
        }
        await until("the hand off") { await sent("act", on: link).count == 1 }
        let acts = await sent("act", on: link)
        let body = try XCTUnwrap(acts.first?["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "chat-handoff")
        XCTAssertEqual(body["confirm"] as? String, "y")
        XCTAssertEqual(body["id"] as? String, session)
        XCTAssertEqual(body["host"] as? String, "build-box")
        let text = try XCTUnwrap(body["text"] as? String)
        let pick = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: String])
        XCTAssertEqual(pick, ["agent": "codex", "account": "work", "note": "Start with the lint failure.", "when": "after"])
        let request = try XCTUnwrap(acts.first?["id"] as? String)
        await link.say(#"{"kind":"result","id":"\#(request)","body":{"body":{"id":"0a1b2c3d4e5f"}}}"#)
        let record = try await handed.value
        XCTAssertEqual(record, "0a1b2c3d4e5f")

        let plain = Task { try await core.handoffChat(to: to, note: "", when: "now", id: session, machine: nil) }
        await until("the second hand off") { await sent("act", on: link).count == 2 }
        let next = await sent("act", on: link)
        let plainBody = try XCTUnwrap(next.last?["body"] as? [String: Any])
        let plainText = try XCTUnwrap(plainBody["text"] as? String)
        let plainPick = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(plainText.utf8)) as? [String: String])
        XCTAssertEqual(plainPick, ["agent": "codex", "account": "work", "when": "now"])
        let plainRequest = try XCTUnwrap(next.last?["id"] as? String)
        await link.say(try envelope("result", id: plainRequest, [String: String]()))
        let none = try await plain.value
        XCTAssertNil(none, "an older host sends no id")
    }

    /// Dropping a hand off and starting the old agent again name the hand off's record.
    func testCancelAndRestartSendTheId() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let record = "0a1b2c3d4e5f"
        let dropped = Task { try await core.cancelHandoff(id: record, machine: "build-box") }
        await until("the drop") { await sent("act", on: link).count == 1 }
        let drops = await sent("act", on: link)
        let drop = try XCTUnwrap(drops.first?["body"] as? [String: Any])
        XCTAssertEqual(drop["rec_id"] as? String, "chat-handoff-cancel")
        XCTAssertEqual(drop["id"] as? String, record)
        XCTAssertEqual(drop["confirm"] as? String, "y")
        XCTAssertEqual(drop["host"] as? String, "build-box")
        let dropRequest = try XCTUnwrap(drops.first?["id"] as? String)
        await link.say(try envelope("result", id: dropRequest, [String: String]()))
        try await dropped.value

        let restarted = Task { try await core.restartAgent(id: record, machine: nil) }
        await until("the restart") { await sent("act", on: link).count == 2 }
        let restarts = await sent("act", on: link)
        let restart = try XCTUnwrap(restarts.last?["body"] as? [String: Any])
        XCTAssertEqual(restart["rec_id"] as? String, "chat-restart")
        XCTAssertEqual(restart["id"] as? String, record)
        XCTAssertEqual(restart["confirm"] as? String, "y")
        let restartRequest = try XCTUnwrap(restarts.last?["id"] as? String)
        await link.say(try envelope("result", id: restartRequest, ["err": "An agent runs in this pane."]))
        do {
            try await restarted.value
            XCTFail("the host refused the restart")
        } catch let error as ChatReadError {
            XCTAssertEqual(error.errorDescription, "An agent runs in this pane.")
        }
    }

    /// During a hand off the list names the pane's row by the record's id. The row is found by
    /// its pane then, and so is the session the pane holds when the record is gone.
    func testAPanesRowIsFoundWhateverItsId() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        let record = "0a1b2c3d4e5f"
        let other = #"{"id":"ffeeddccbbaa","host":"desk","pane":"%2","name":"flint-auth","word":"idle"}"#
        let handsOff = #"{"id":"\#(record)","host":"desk","pane":"%1","name":"hearth-api","agent":"claude","word":"busy","#
            + #""handoff":{"id":"\#(record)","pane":"%1","name":"hearth-api","#
            + #""from":{"agent":"claude","account":"work"},"to":{"agent":"codex","account":"work"},"kind":"agent","step":1}}"#
        await link.say(#"{"kind":"snapshot","body":{"host":"desk","sessions":[\#(other),\#(handsOff)]}}"#)
        await until("the record") { await core.chatSession(pane: "%1", on: nil)?.handoff?.step == 1 }
        let row = await core.chatSession(pane: "%1", on: "")
        XCTAssertEqual(row?.id, record)
        let far = await core.chatSession(pane: "%1", on: "build-box")
        XCTAssertNil(far, "a pane of another machine was found")
        let none = await core.chatSession(pane: "", on: nil)
        XCTAssertNil(none)

        let session = id
        let next = #"{"id":"\#(session)","host":"desk","pane":"%1","name":"hearth-api","agent":"codex","word":"idle"}"#
        await link.say(#"{"kind":"snapshot","body":{"host":"desk","sessions":[\#(other),\#(next)]}}"#)
        await until("the new session") { await core.chatSession(pane: "%1", on: nil)?.id == session }
        let arrived = await core.chatSession(pane: "%1", on: nil)
        XCTAssertNil(arrived?.handoff)
        XCTAssertEqual(arrived?.agent, "codex")
    }

    /// A chat's frames reach it by the open's id, then by its stream; after a drop it resumes
    /// after the newest entry it holds.
    func testAChatFollowsItsStreamAndResumesAfterADrop() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(50))
        var feed = core.feed().makeAsyncIterator()
        var chat = await core.openChat(id: id, n: 40).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()

        await until("the chat open") { await sent("chat-open", on: link).count == 1 }
        let opens = await sent("chat-open", on: link)
        let open = try XCTUnwrap(opens.first)
        let body = try XCTUnwrap(open["body"] as? [String: Any])
        XCTAssertEqual(body["id"] as? String, id)
        XCTAssertEqual(body["n"] as? Int, 40)
        XCTAssertNil(body["host"])
        XCTAssertEqual(body["messages"] as? Bool, true, "the app draws messages between agents")
        XCTAssertEqual(body["reviews"] as? Bool, true, "the app draws the reviews it sent")
        let request = try XCTUnwrap(open["id"] as? String)
        let window = ChatEntries(stream: "c1", entries: [ChatEntry(id: "u1#0", at: "7:0", kind: "user", text: "hi", segment: 7)], more: true)
        await link.say(try envelope("chat-entries", id: request, window))
        let first = await chat.next()
        XCTAssertEqual(first, window)

        let batch = ChatEntries(stream: "c1", entries: [ChatEntry(id: "u2#0", at: "7:90", kind: "assistant", text: "hello", segment: 7)])
        await link.say(try envelope("chat-entries", batch))
        let followed = await chat.next()
        XCTAssertEqual(followed, batch)

        await link.close()
        _ = await feed.next()
        await until("the second dial") { await link.dials == 2 }
        await link.say(hello())
        await until("the resume") { await sent("chat-resume", on: link).count == 1 }
        let resumes = await sent("chat-resume", on: link)
        let resume = try XCTUnwrap(resumes.first?["body"] as? [String: Any])
        XCTAssertEqual(resume["id"] as? String, id)
        XCTAssertEqual(resume["after"] as? String, "7:90|u2#0")
        XCTAssertEqual(resume["messages"] as? Bool, true)
        XCTAssertEqual(resume["reviews"] as? Bool, true)
        withExtendedLifetime(chat) {}
    }

    /// The desk lost the machine a relayed chat ran on: the chat opens again after the newest
    /// entry it holds, and the dead stream's line never reaches it.
    func testARelayedChatThatEndsResumes() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        var chat = await core.openChat(id: id, host: "build-box", n: 40).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()
        await until("the chat open") { await sent("chat-open", on: link).count == 1 }
        let opens = await sent("chat-open", on: link)
        let request = try XCTUnwrap(opens.first?["id"] as? String)
        let window = ChatEntries(stream: "c1", entries: [ChatEntry(id: "u1#0", at: "7:0", kind: "user", text: "hi", segment: 7)])
        await link.say(try envelope("chat-entries", id: request, window))
        let first = await chat.next()
        XCTAssertEqual(first, window)

        await link.say(try envelope("chat-entries", ChatEntries(stream: "c1", err: "build-box: the link ended")))
        await until("the resume") { await sent("chat-resume", on: link).count == 1 }
        let resumes = await sent("chat-resume", on: link)
        let resume = try XCTUnwrap(resumes.first?["body"] as? [String: Any])
        XCTAssertEqual(resume["after"] as? String, "7:0|u1#0")
        XCTAssertEqual(resume["host"] as? String, "build-box")

        let resumed = ChatEntries(stream: "c2", entries: [ChatEntry(id: "u2#0", at: "7:40", kind: "assistant", text: "back", segment: 7)])
        let again = try XCTUnwrap(resumes.first?["id"] as? String)
        await link.say(try envelope("chat-entries", id: again, resumed))
        let next = await chat.next()
        XCTAssertEqual(next, resumed, "the chat hears the resume, not the dead stream's line")
        let resumesAfter = await sent("chat-resume", on: link)
        XCTAssertEqual(resumesAfter.count, 1)
    }

    /// A chat left before its answer: the host opened it anyway, so its stream closes once.
    func testLeavingAChatWhileOpeningClosesItsStream() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        let leaving = await core.openChat(id: id, n: 40)
        let reading = Task { for await _ in leaving {} }
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the chat open") { await sent("chat-open", on: link).count == 1 }
        reading.cancel()
        try await Task.sleep(for: .milliseconds(100))

        let opens = await sent("chat-open", on: link)
        let request = try XCTUnwrap(opens.first?["id"] as? String)
        await link.say(try envelope("chat-entries", id: request, ChatEntries(stream: "c1")))
        await until("the close") { await sent("chat-close", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let closes = await sent("chat-close", on: link)
        XCTAssertEqual(closes.count, 1)
        XCTAssertEqual((closes.first?["body"] as? [String: Any])?["stream"] as? String, "c1")
    }

    func testAChangedHostKeyNeverRedials() async throws {
        let link = FakeLink(failures: [.hostKeyChanged, .hostKeyChanged])
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()

        let first = await feed.next()
        XCTAssertEqual(first, .error(Opening.feedStopLine(.hostKeyChanged, host: "desk")))

        _ = await core.openPane(id: id, cols: 80, rows: 24)
        await core.input(PaneInput(stream: "s-a", data: Data("y\r".utf8)))
        try await Task.sleep(for: .milliseconds(1500))
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
        let written = await link.written
        XCTAssertEqual(written, [])
    }

    func testAnOpeningSessionHearsWhenTheLinkStops() async throws {
        let link = FakeLink(failures: [.hostKeyChanged])
        let core = HostLinkCore(transport: link, label: "desk")
        let fix = Opening.feedStopLine(.hostKeyChanged, host: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()

        let stop = await pane.next()
        XCTAssertEqual(stop, .stopped(line: fix))
        let after = await pane.next()
        XCTAssertNil(after, "the stream ends after the stop")

        var screen = PaneScreen(name: "api", host: "desk")
        _ = screen.apply(.stopped(line: fix))
        XCTAssertEqual(screen.phase, .refused(fix))

        var late = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        let lateStop = await late.next()
        XCTAssertEqual(lateStop, .stopped(line: fix))
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
    }

    func testFaceIDStopsTheFeedAndSessionsWithOneLine() async throws {
        let faceID = Opening.faceIDLine
        let link = FakeLink(failures: [.refused], locked: faceID)
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the feed's dial") { await link.dials == 1 }
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()

        let fed = await feed.next()
        XCTAssertEqual(fed, .error(faceID))
        let stop = await pane.next()
        XCTAssertEqual(stop, .stopped(line: faceID))
        XCTAssertNotEqual(faceID, Opening.feedStopLine(.refused, host: "desk"))
    }

    /// Try again on a stopped session dials again and sends its open, not the stop at once.
    func testTryAgainReopensAStoppedSession() async throws {
        let link = FakeLink(failures: [.hostKeyChanged])
        let core = HostLinkCore(transport: link, label: "desk")
        var first = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        let stop = await first.next()
        XCTAssertEqual(stop, .stopped(line: Opening.feedStopLine(.hostKeyChanged, host: "desk")))

        await core.tryAgain()
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("the redial") { await link.dials == 2 }
        await link.say(hello())
        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        let opened = await pane.next()
        guard case .opened? = opened else { return XCTFail("the reopen heard \(String(describing: opened))") }
    }

    func testOpenBeforeLiveWaitsForTheHello() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        let waiting = await core.openPane(id: id, cols: 80, rows: 24)
        await until("a dial") { await link.dials == 1 }
        let early = await link.written
        XCTAssertEqual(early, [])

        await link.say(hello(panes: true))
        await until("the open") { await sent("open", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let opens = await sent("open", on: link)
        XCTAssertEqual(opens.count, 1)
        XCTAssertEqual((opens.first?["body"] as? [String: Any])?["id"] as? String, id)
        withExtendedLifetime(waiting) {}

        let old = FakeLink()
        let oldCore = HostLinkCore(transport: old, label: "desk")
        var pane = await oldCore.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await old.dials == 1 }
        await old.say(hello(panes: false))
        let refused = await pane.next()
        XCTAssertEqual(refused, .refused(code: "matchblox"))
        let none = await sent("open", on: old)
        XCTAssertTrue(none.isEmpty)
    }

    /// A desk's hello that says it sends its list of every machine.
    private func listHello() -> String {
        #"{"kind":"hello","body":{"version":\#(PhoneStream.version),"host":"desk","phone":true,"panes":true,"list":true}}"#
    }

    /// The desk's list: one session of its own and `id` on build-box.
    private func list() -> String {
        #"{"kind":"snapshot","body":{"host":"desk","sessions":[{"id":"0a0b0c0d0e0f","host":"desk","pane":"%1","name":"docs"},{"id":"\#(id)","host":"build-box","pane":"%4","name":"api"}]}}"#
    }

    /// A session of another machine opens through the desk: its open, and its resume after a
    /// drop, name the machine. The desk's own session names none.
    func testOpenCarriesTheHost() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(50))
        var feed = core.feed().makeAsyncIterator()
        var remote = await core.openPane(id: id, host: "build-box", cols: 80, rows: 24).makeAsyncIterator()
        let own = await core.openPane(id: "0a0b0c0d0e0f", host: "", cols: 80, rows: 24)
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()
        await until("two opens") { await sent("open", on: link).count == 2 }
        let bodies = await sent("open", on: link).compactMap { $0["body"] as? [String: Any] }
        let remoteOpen = try XCTUnwrap(bodies.first { $0["id"] as? String == id })
        XCTAssertEqual(remoteOpen["host"] as? String, "build-box")
        let ownOpen = try XCTUnwrap(bodies.first { $0["id"] as? String == "0a0b0c0d0e0f" })
        XCTAssertNil(ownOpen["host"], "the desk's own session names a machine")

        let opens = await sent("open", on: link)
        let request = try XCTUnwrap(opens.first { ($0["body"] as? [String: Any])?["id"] as? String == id }?["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-a", snapshot: snapshot(seq: 5))))
        _ = await remote.next()
        await link.close()
        _ = await feed.next()
        await until("the second dial") { await link.dials == 2 }
        await link.say(hello())
        await until("the resume") {
            await sent("open", on: link).contains { ($0["body"] as? [String: Any])?["resume"] != nil }
        }
        let reopens = await sent("open", on: link)
        let resume = try XCTUnwrap(reopens.compactMap { $0["body"] as? [String: Any] }.first { $0["resume"] != nil })
        XCTAssertEqual(resume["host"] as? String, "build-box")
        withExtendedLifetime((remote, own)) {}
    }

    /// Cold start: a kept session, a buzz or a link opens before the desk sent this phone any
    /// list, and the desk refuses an id it never listed to it. So the open waits for the first
    /// list, shows no refusal meanwhile, and finds its machine there when the tap named none.
    func testAnOpenBeforeTheFirstListWaitsForIt() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(listHello())
        try await Task.sleep(for: .milliseconds(200))
        let early = await sent("open", on: link)
        XCTAssertEqual(early.count, 0, "the open went before the desk's first list")

        await link.say(list())
        await until("the open") { await sent("open", on: link).count == 1 }
        let sentOpens = await sent("open", on: link)
        let open = try XCTUnwrap(sentOpens.first)
        let body = try XCTUnwrap(open["body"] as? [String: Any])
        XCTAssertEqual(body["host"] as? String, "build-box", "the open did not find its machine in the list")
        let request = try XCTUnwrap(open["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-a", snapshot: snapshot(seq: 1))))
        let first = await pane.next()
        guard case .opened(let opened)? = first, opened.snapshot != nil else {
            return XCTFail("the first event was \(String(describing: first)), not the screen")
        }

        // The list came already: the next open goes at once, and the desk's own session names
        // no machine.
        let own = await core.openPane(id: "0a0b0c0d0e0f", cols: 80, rows: 24)
        await until("the second open") { await sent("open", on: link).count == 2 }
        let both = await sent("open", on: link)
        let second = try XCTUnwrap(both.last?["body"] as? [String: Any])
        XCTAssertNil(second["host"], "the desk's own session names a machine")
        withExtendedLifetime(own) {}
    }

    @MainActor
    func testDecodeIsOffTheMainThread() async throws {
        let link = FakeLink()
        let onMain = Seen()
        let core = HostLinkCore(transport: link, label: "desk", snapshotRead: { onMain.add("\(Thread.isMainThread)") })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        _ = await pane.next()
        XCTAssertEqual(onMain.all, ["false"])
    }

    func testFeedAndPaneShareOneDial() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        let pane = await core.openPane(id: id, cols: 80, rows: 24)
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        let live = await feed.next()
        XCTAssertEqual(live, .live(host: "desk", panes: true))
        await until("the open") { await sent("open", on: link).count == 1 }
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
        withExtendedLifetime(pane) {}
    }

    /// A failed dial waits a second before the next; Try again dials at once.
    func testTryAgainDialsAtOnce() async throws {
        let link = FakeLink(failures: [.unreachable])
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        let waiting = await feed.next()
        guard case .reaching? = waiting else { return XCTFail("the feed heard \(String(describing: waiting)), not the wait") }

        await core.tryAgain()
        try await Task.sleep(for: .milliseconds(300))
        let dials = await link.dials
        XCTAssertEqual(dials, 2)
    }

    /// While a session shows, a dropped link redials within 2 s each time, not after the
    /// feed's longer waits.
    func testRetryWhileASessionShowsWaitsAtMost2s() async throws {
        let link = FakeLink(failures: Array(repeating: .unreachable, count: 5))
        let clock = LinkClock()
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(20), now: { clock.now })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        for dials in 1...5 {
            let dimmed = await pane.next()
            XCTAssertEqual(dimmed, .dimmed, "dial \(dials) failed")
            clock.advance(.seconds(2))
            await until("dial \(dials + 1) within 2 s", tries: 50) { await link.dials == dials + 1 }
        }
        withExtendedLifetime(core) {}
    }

    func testADropReachesBothAndResumes() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(50))
        var feed = core.feed().makeAsyncIterator()
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()
        try await answerOpen(link, count: 1, stream: "s-a", seq: 5)
        _ = await pane.next()
        await link.say(try envelope("output", PaneOutput(stream: "s-a", seq: 6, data: Data("ok".utf8))))
        _ = await pane.next()

        await link.close()
        let drop = await feed.next()
        guard case .reaching? = drop else { return XCTFail("the feed heard \(String(describing: drop)), not the drop") }
        let dimmed = await pane.next()
        XCTAssertEqual(dimmed, .dimmed)

        await until("the second dial") { await link.dials == 2 }
        await link.say(hello())
        await until("the second open") { await sent("open", on: link).count == 2 }
        let opens = await sent("open", on: link)
        let body = try XCTUnwrap(opens[1]["body"] as? [String: Any])
        let resume = try XCTUnwrap(body["resume"] as? [String: Any])
        XCTAssertEqual(resume["stream"] as? String, "s-a")
        XCTAssertEqual(resume["seq"] as? Int, 6)
        withExtendedLifetime(pane) {}
    }

    /// A link live on session `s-a`, the session's screen drawn by its events as the app draws it.
    private func liveSession(_ link: FakeLink, clock: LinkClock) async throws -> (HostLinkCore, AsyncStream<PaneEvent>.Iterator, PaneScreen) {
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(50), now: { clock.now })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        try await answerOpen(link, count: 1, stream: "s-a", seq: 5)
        var screen = PaneScreen(name: id, host: "desk")
        let opened = await pane.next()
        _ = screen.apply(try XCTUnwrap(opened))
        XCTAssertEqual(screen.phase, .live)
        return (core, pane, screen)
    }

    /// Pocket hangs up on purpose past the background grace: nothing is wrong, so the session
    /// keeps its frame with no line and takes no keys; back in front it redials and resumes.
    func testAHangUpAfterTheGraceSaysNothingIsWrong() async throws {
        let link = FakeLink()
        let clock = LinkClock()
        let (core, events, shown) = try await liveSession(link, clock: clock)
        var pane = events
        var screen = shown
        let frame = screen.lastFeed

        await core.scene(active: false)
        clock.advance(LinkSchedule.backgroundGrace + .seconds(1))
        let held = await pane.next()
        XCTAssertEqual(held, .held)
        _ = screen.apply(try XCTUnwrap(held))
        XCTAssertEqual(screen.phase, .held)
        XCTAssertNil(screen.reach)
        XCTAssertEqual(screen.lastFeed, frame)
        XCTAssertNil(screen.input([0x6c]), "a held screen takes no keys")

        await core.scene(active: true)
        await until("the redial") { await link.dials == 2 }
        await link.say(hello())
        await until("the second open") { await sent("open", on: link).count == 2 }
        let opens = await sent("open", on: link)
        let body = try XCTUnwrap(opens[1]["body"] as? [String: Any])
        XCTAssertEqual((body["resume"] as? [String: Any])?["stream"] as? String, "s-a")
        let request = try XCTUnwrap(opens[1]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-a", resumed: true)))
        let resumed = await pane.next()
        _ = screen.apply(try XCTUnwrap(resumed))
        XCTAssertEqual(screen.phase, .live)
        XCTAssertNil(screen.reach)
    }

    /// A held session whose redial fails is out of reach: it dims and says so.
    func testAFailedRedialAfterTheGraceDims() async throws {
        let link = FakeLink()
        let clock = LinkClock()
        let (core, events, shown) = try await liveSession(link, clock: clock)
        var pane = events
        var screen = shown

        await core.scene(active: false)
        clock.advance(LinkSchedule.backgroundGrace + .seconds(1))
        let held = await pane.next()
        _ = screen.apply(try XCTUnwrap(held))
        XCTAssertEqual(screen.phase, .held)

        await link.fail(.unreachable)
        await core.scene(active: true)
        let dimmed = await pane.next()
        XCTAssertEqual(dimmed, .dimmed)
        _ = screen.apply(try XCTUnwrap(dimmed))
        XCTAssertEqual(screen.phase, .dimmed)
        XCTAssertEqual(screen.reach, "Can't reach desk · trying again")
    }

    /// Output past `PaneScreen.keptOutput` asks a fresh screen for the session at once: the link
    /// closes the old stream, opens anew with no resume, and the fresh screen replaces the frame.
    func testKeptOutputPastTheCapOpensAFreshScreen() async throws {
        let link = FakeLink()
        let (core, events, shown) = try await liveSession(link, clock: LinkClock())
        var pane = events
        var screen = shown

        let long = PaneOutput(stream: "s-a", seq: 6, data: Data(repeating: 0x78, count: PaneScreen.keptOutput + 1))
        await link.say(try envelope("output", long))
        let past = await pane.next()
        _ = screen.apply(try XCTUnwrap(past))
        XCTAssertTrue(screen.needsSnapshot)

        await until("the fresh open") { await sent("open", on: link).count == 2 }
        let closes = await sent("close", on: link)
        XCTAssertEqual((closes.first?["body"] as? [String: Any])?["stream"] as? String, "s-a")
        let opens = await sent("open", on: link)
        XCTAssertNil((opens[1]["body"] as? [String: Any])?["resume"], "a fresh open resumes nothing")

        let request = try XCTUnwrap(opens[1]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-b", snapshot: snapshot(seq: 1, text: "fresh"))))
        let opened = await pane.next()
        let fresh = screen.apply(try XCTUnwrap(opened))
        XCTAssertEqual(screen.lastFeed, fresh)
        XCTAssertFalse(screen.needsSnapshot)
        XCTAssertEqual(screen.stream, "s-b")
        XCTAssertTrue(String(decoding: screen.lastFeed, as: UTF8.self).contains("fresh"))
        withExtendedLifetime(core) {}
    }

    /// The owner leaves a session before its first frame: the host opened it anyway, so its
    /// answer's stream closes at once and the desk gets its window back.
    func testLeavingWhileOpeningClosesTheStreamWhenItOpens() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        let leaving = await core.openPane(id: id, cols: 80, rows: 24)
        let reading = Task { for await _ in leaving {} }
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }
        reading.cancel()
        try await Task.sleep(for: .milliseconds(100))

        try await answerOpen(link, count: 1, stream: "s-x", seq: 1)
        await until("the close") { await sent("close", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let closes = await sent("close", on: link)
        XCTAssertEqual(closes.count, 1)
        XCTAssertEqual((closes.first?["body"] as? [String: Any])?["stream"] as? String, "s-x")

        var again = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        try await answerOpen(link, count: 2, stream: "s-y", seq: 1)
        let opened = await again.next()
        guard case .opened(let answer)? = opened else { return XCTFail("the second open heard \(String(describing: opened))") }
        XCTAssertEqual(answer.stream, "s-y")
        let after = await sent("close", on: link)
        XCTAssertEqual(after.count, 1, "the second open's stream stays open")
    }

    func testOutputGoesToItsStreamOnly() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var a = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        var b = await core.openPane(id: "0826bd707857", cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("two opens") { await sent("open", on: link).count == 2 }
        let opens = await sent("open", on: link)
        for open in opens {
            let request = try XCTUnwrap(open["id"] as? String)
            let pane = try XCTUnwrap((open["body"] as? [String: Any])?["id"] as? String)
            let stream = pane == id ? "s-a" : "s-b"
            await link.say(try envelope("opened", id: request, PaneOpened(stream: stream, snapshot: snapshot(seq: 1))))
        }
        _ = await a.next()
        _ = await b.next()

        let forA = PaneOutput(stream: "s-a", seq: 2, data: Data("for a".utf8))
        let forB = PaneOutput(stream: "s-b", seq: 2, data: Data("for b".utf8))
        await link.say(try envelope("output", forA))
        await link.say(try envelope("output", forB))
        let gotA = await a.next()
        let gotB = await b.next()
        XCTAssertEqual(gotA, .output(forA))
        XCTAssertEqual(gotB, .output(forB))
    }

    /// The keyboard can change the terminal's rows before the session is live: the latest size
    /// goes once it is, and none before.
    func testTheLatestSizeAskedBeforeLiveGoesOnceLive() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }
        await core.size(id: id, cols: 60, rows: 12)
        await core.size(id: id, cols: 70, rows: 14)
        let early = await sent("size", on: link)
        XCTAssertTrue(early.isEmpty, "a size went before the session was live: \(early)")

        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        _ = await pane.next()
        await until("the size") { await sent("size", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let sizes = await sent("size", on: link)
        XCTAssertEqual(sizes.count, 1)
        let body = try XCTUnwrap(sizes.first?["body"] as? [String: Any])
        XCTAssertEqual(body["stream"] as? String, "s-a")
        XCTAssertEqual(body["cols"] as? Int, 70)
        XCTAssertEqual(body["rows"] as? Int, 14)
    }

    func testOpenLogsTheTime() async throws {
        let link = FakeLink()
        let lines = Seen()
        let core = HostLinkCore(transport: link, label: "desk", log: { lines.add($0) })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }
        let opens = await sent("open", on: link)
        let request = try XCTUnwrap(opens[0]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-a", snapshot: snapshot(seq: 1, text: "secret token"))))
        _ = await pane.next()

        XCTAssertEqual(lines.all.count, 1)
        let line = try XCTUnwrap(lines.all.first)
        XCTAssertNotNil(line.range(of: #"^pane open a1b2c3d4e5f6 first frame \d+ ms, \d+ bytes$"#, options: .regularExpression), line)
        XCTAssertFalse(line.contains("secret"))
    }

    /// A paste longer than the host takes in one input (4096 bytes) goes in order, in pieces.
    func testALongPasteGoesInPiecesTheHostTakes() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        _ = await pane.next()

        let paste = Data((0..<10_000).map { UInt8(0x61 + $0 % 26) })
        await core.input(PaneInput(stream: "s-a", data: paste))
        await until("three inputs") { await sent("input", on: link).count == 3 }
        let pieces = try await sent("input", on: link).map { line in
            let body = try XCTUnwrap(line["body"] as? [String: Any])
            return try XCTUnwrap(Data(base64Encoded: try XCTUnwrap(body["data"] as? String)))
        }
        XCTAssertEqual(pieces.map(\.count), [4096, 4096, 1808])
        XCTAssertEqual(pieces.reduce(Data(), +), paste)
    }

    /// An open still being written when the link drops belongs to the old connection: the new
    /// one opens the session again, so it does not stay dimmed on a live link.
    func testAnOpenWrittenAcrossADropOpensAgain() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        let pane = await core.openPane(id: id, cols: 80, rows: 24)
        let draining = Task { for await _ in pane {} }
        defer { draining.cancel() }
        await until("a dial") { await link.dials == 1 }
        await link.holdTheNextOpen()
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }

        await link.close()
        await core.tryAgain()
        await until("a redial") { await link.dials == 2 }
        await link.releaseOpen()
        try await Task.sleep(for: .milliseconds(100))
        await link.say(hello())
        await until("a second open") { await sent("open", on: link).count == 2 }
    }
}
