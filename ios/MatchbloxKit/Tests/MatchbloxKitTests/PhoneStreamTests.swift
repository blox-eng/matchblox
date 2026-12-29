import XCTest
import MatchbloxKit

private actor Written {
    private(set) var lines: [Data] = []

    func add(_ data: Data) {
        lines.append(data)
    }
}

final class PhoneStreamTests: XCTestCase {
    private let endedAt = ISO8601DateFormatter().date(from: "2026-11-29T09:45:00Z")!

    private func open() -> (PhoneStream, AsyncStream<Data>.Continuation, Written) {
        let (input, feed) = AsyncStream<Data>.makeStream()
        let written = Written()
        let at = endedAt
        let stream = PhoneStream(input: input, write: { await written.add($0) }, now: { at })
        return (stream, feed, written)
    }

    private func line(_ json: String) -> Data {
        Data((json + "\n").utf8)
    }

    private func phoneHello(version: Int = PhoneStream.version) -> Data {
        line(#"{"kind":"hello","body":{"version":\#(version),"binary":"matchblox","host":"desk","os":"linux","arch":"arm64","phone":true}}"#)
    }

    private func object(_ data: Data) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
    }

    private func result(_ id: String, err: String) -> Data {
        let body = try! JSONSerialization.data(withJSONObject: ["act_id": id, "err": err])
        var data = Data(#"{"kind":"result","id":"\#(id)","body":"#.utf8)
        data.append(body)
        data.append(Data("}\n".utf8))
        return data
    }

    func testSendsAPhoneHelloAndReadsSnapshots() async throws {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()

        feed.yield(phoneHello())
        let live = await events.next()
        XCTAssertEqual(live, .live(host: "desk", panes: false))

        let lines = await written.lines
        XCTAssertEqual(lines.count, 1)
        XCTAssertEqual(lines.first?.last, 0x0A)
        let hello = try object(XCTUnwrap(lines.first))
        XCTAssertEqual(hello["kind"] as? String, "hello")
        let body = try XCTUnwrap(hello["body"] as? [String: Any])
        XCTAssertEqual(body["version"] as? Int, PhoneStream.version)
        XCTAssertEqual(body["client"] as? String, "phone")
        XCTAssertEqual(body["reads"] as? [String], ["review", "chat", "ship"], "the phone draws review cards, follows chats and draws SHIP")
        XCTAssertEqual(body.count, 3)

        let hosts = try XCTUnwrap(JSONSerialization.jsonObject(with: testdata("phone/demo.json")) as? [Any])
        var snapshot = Data(#"{"kind":"snapshot","body":"#.utf8)
        snapshot.append(try JSONSerialization.data(withJSONObject: hosts[0]))
        snapshot.append(Data("}\n".utf8))
        let half = snapshot.count / 2
        feed.yield(snapshot.prefix(half))
        feed.yield(snapshot.suffix(from: half))

        let expected = try PhoneState.decodeList(testdata("phone/demo.json"))[0]
        let state = await events.next()
        XCTAssertEqual(state, .state(expected))
    }

    /// Names every event, with no default: a `fallback` case left in the stream's events
    /// fails to compile here.
    private func name(_ event: PhoneStream.Event) -> String {
        switch event {
        case .live: "live"
        case .state: "state"
        case .result: "result"
        case .error: "error"
        case .outdated: "outdated"
        case .opened: "opened"
        case .output: "output"
        case .ended: "ended"
        case .chat: "chat"
        case .pong: "pong"
        case .reaching: "reaching"
        }
    }

    func testAnOldHostIsOutdatedNotFallback() async {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()

        feed.yield(line(#"{"kind":"hello","body":{"version":1,"binary":"matchblox","host":"desk","os":"linux","arch":"arm64"}}"#))
        let first = await events.next()
        XCTAssertEqual(first, .outdated(.host))
        XCTAssertEqual(first.map(name), "outdated")
        let end = await events.next()
        XCTAssertNil(end)
        let lines = await written.lines
        XCTAssertTrue(lines.isEmpty)

        let sent = await stream.send(PhoneAct(recID: "pick:%1", text: "{}", confirm: "y"), id: "a1")
        XCTAssertFalse(sent)
        let after = await written.lines
        XCTAssertTrue(after.isEmpty)
    }

    func testAnotherVersionIsOutdated() async {
        let (newer, newerFeed, newerWritten) = open()
        var newerEvents = newer.events().makeAsyncIterator()
        newerFeed.yield(phoneHello(version: PhoneStream.version + 1))
        let pocket = await newerEvents.next()
        XCTAssertEqual(pocket, .outdated(.pocket))
        let newerEnd = await newerEvents.next()
        XCTAssertNil(newerEnd)
        let newerLines = await newerWritten.lines
        XCTAssertTrue(newerLines.isEmpty)

        let (older, olderFeed, olderWritten) = open()
        var olderEvents = older.events().makeAsyncIterator()
        olderFeed.yield(phoneHello(version: PhoneStream.version - 1))
        let host = await olderEvents.next()
        XCTAssertEqual(host, .outdated(.host))
        let olderEnd = await olderEvents.next()
        XCTAssertNil(olderEnd)
        let olderLines = await olderWritten.lines
        XCTAssertTrue(olderLines.isEmpty)
    }

    func testAHostWithoutPanesSaysUpdateMatchblox() async {
        let (older, olderFeed, _) = open()
        var olderEvents = older.events().makeAsyncIterator()
        olderFeed.yield(line(#"{"kind":"hello","body":{"phone":true,"version":1,"host":"desk"}}"#))
        let olderLive = await olderEvents.next()
        XCTAssertEqual(olderLive, .live(host: "desk", panes: false))

        let (newer, newerFeed, _) = open()
        var newerEvents = newer.events().makeAsyncIterator()
        newerFeed.yield(line(#"{"kind":"hello","body":{"phone":true,"panes":true,"version":1,"host":"desk"}}"#))
        let newerLive = await newerEvents.next()
        XCTAssertEqual(newerLive, .live(host: "desk", panes: true))
    }

    func testPaneKindsBecomeEvents() async {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(line(#"{"kind":"hello","body":{"phone":true,"panes":true,"version":1,"host":"desk"}}"#))
        _ = await events.next()

        feed.yield(line(#"{"kind":"opened","id":"r1","body":{"stream":"s-a","err":"","code":"","resumed":false,"snapshot":{"seq":5,"cols":80,"rows":24,"cursor_x":2,"cursor_y":1,"alt":false,"cursor_on":true,"keypad_cursor":false,"keypad":false,"scroll_upper":0,"scroll_lower":23,"text":"$ ls"}}}"#))
        let opened = await events.next()
        let snapshot = PaneSnapshot(
            seq: 5, cols: 80, rows: 24, cursorX: 2, cursorY: 1, alt: false, cursorOn: true,
            keypadCursor: false, keypad: false, scrollUpper: 0, scrollLower: 23, text: "$ ls"
        )
        XCTAssertEqual(opened, .opened(requestID: "r1", PaneOpened(stream: "s-a", snapshot: snapshot)))

        feed.yield(line(#"{"kind":"output","body":{"stream":"s-a","seq":6,"data":"aGk="}}"#))
        let output = await events.next()
        XCTAssertEqual(output, .output(PaneOutput(stream: "s-a", seq: 6, data: Data("hi".utf8))))

        feed.yield(line(#"{"kind":"ended","body":{"stream":"s-a","why":"gone"}}"#))
        let ended = await events.next()
        XCTAssertEqual(ended, .ended(PaneEnded(stream: "s-a", why: "gone")))

        feed.yield(line(#"{"kind":"pong","body":{}}"#))
        let pong = await events.next()
        XCTAssertEqual(pong, .pong)
    }

    func testOpenAndInputWriteLines() async throws {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()

        let early = await stream.open(id: "0826bd707857", cols: 80, rows: 24, resume: nil)
        XCTAssertNil(early)
        let earlyInput = await stream.input(stream: "s-a", data: Data([0x6c]))
        XCTAssertFalse(earlyInput)
        let none = await written.lines
        XCTAssertTrue(none.isEmpty)

        feed.yield(line(#"{"kind":"hello","body":{"phone":true,"panes":true,"version":1,"host":"desk"}}"#))
        _ = await events.next()

        let opened = await stream.open(id: "0826bd707857", cols: 80, rows: 24, resume: nil)
        let request = try XCTUnwrap(opened)
        var lines = await written.lines
        XCTAssertEqual(lines.count, 2)
        let sent = try object(lines[1])
        XCTAssertEqual(sent["kind"] as? String, "open")
        XCTAssertEqual(sent["id"] as? String, request)
        let body = try XCTUnwrap(sent["body"] as? [String: Any])
        XCTAssertEqual(body["id"] as? String, "0826bd707857")
        XCTAssertEqual(body["cols"] as? Int, 80)
        XCTAssertEqual(body["rows"] as? Int, 24)
        XCTAssertEqual(body.count, 3)

        let typed = await stream.input(stream: "s-a", data: Data([0x6c]))
        XCTAssertTrue(typed)
        lines = await written.lines
        XCTAssertEqual(lines.count, 3)
        let input = try object(lines[2])
        XCTAssertEqual(input["kind"] as? String, "input")
        let keys = try XCTUnwrap(input["body"] as? [String: Any])
        XCTAssertEqual(keys["stream"] as? String, "s-a")
        XCTAssertEqual(keys["data"] as? String, "bA==")

        _ = await stream.size(stream: "s-a", cols: 60, rows: 20)
        _ = await stream.close(stream: "s-a")
        _ = await stream.ping()
        lines = await written.lines
        XCTAssertEqual(try lines.dropFirst(3).map { try object($0)["kind"] as? String }, ["size", "close", "ping"])
    }

    func testAResultErrorReachesTheCaller() async throws {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        let act = PhoneAct(recID: "pick:%3", text: #"{"choices":[{"picks":[1]}],"id":"toolu_1"}"#, confirm: "y")
        let sent = await stream.send(act, id: "a1")
        XCTAssertTrue(sent)
        let lines = await written.lines
        XCTAssertEqual(lines.count, 2)
        let envelope = try object(lines[1])
        XCTAssertEqual(envelope["kind"] as? String, "act")
        XCTAssertEqual(envelope["id"] as? String, "a1")
        let body = try XCTUnwrap(envelope["body"] as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "pick:%3")
        XCTAssertEqual(body["confirm"] as? String, "y")
        XCTAssertEqual(body["text"] as? String, act.text)

        feed.yield(result("a1", err: "the answer does not read: unexpected end of JSON input"))
        let failed = await events.next()
        XCTAssertEqual(failed, .result(actID: "a1", .failed("the answer does not read: unexpected end of JSON input")))

        feed.yield(line(#"{"kind":"result","id":"a2","body":{"act_id":"a2"}}"#))
        let done = await events.next()
        XCTAssertEqual(done, .result(actID: "a2", .sent))

        feed.yield(line(#"{"kind":"error","body":{"text":"bad act"}}"#))
        let error = await events.next()
        XCTAssertEqual(error, .error("bad act"))
    }

    func testAnAskGetsItsResultsBodyAndTheFeedDoesNot() async throws {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        let asked = Task { await stream.ask(PhoneAct(recID: "review:%3", text: "", confirm: ""), id: "r1") }
        while await written.lines.count < 2 { await Task.yield() }
        let sentLines = await written.lines
        let envelope = try object(sentLines[1])
        XCTAssertEqual(envelope["kind"] as? String, "act")
        XCTAssertEqual(envelope["id"] as? String, "r1")

        feed.yield(line(#"{"kind":"result","id":"r1","body":{"act_id":"r1","body":{"dir":"t:9f","against":"main"}}}"#))
        let answered = await asked.value
        let reply = try XCTUnwrap(answered)
        XCTAssertNil(reply.err)
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: XCTUnwrap(reply.body)) as? [String: Any])
        XCTAssertEqual(body["against"] as? String, "main")

        feed.yield(line(#"{"kind":"error","body":{"text":"bad act"}}"#))
        let next = await events.next()
        XCTAssertEqual(next, .error("bad act"), "the asked result is the asker's alone")

        let refused = Task { await stream.ask(PhoneAct(recID: "review-ok:%3", text: "{}", confirm: "y"), id: "r2") }
        while await written.lines.count < 3 { await Task.yield() }
        feed.yield(result("r2", err: "api-fix has a newer commit · review it first"))
        let no = await refused.value
        XCTAssertEqual(no?.err, "api-fix has a newer commit · review it first")
        XCTAssertNil(no?.body)
    }

    func testAnAskEndsWithTheStream() async {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()
        let early = await stream.ask(PhoneAct(recID: "review:%3", text: "", confirm: ""), id: "r0")
        XCTAssertNil(early, "nothing is asked before the hello")

        feed.yield(phoneHello())
        _ = await events.next()
        let asked = Task { await stream.ask(PhoneAct(recID: "review:%3", text: "", confirm: ""), id: "r1") }
        while await written.lines.count < 2 { await Task.yield() }
        feed.finish()
        let reply = await asked.value
        XCTAssertNil(reply)
    }

    func testASnapshotsReviewCardsAreKept() async throws {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        var snapshot = Data(#"{"kind":"snapshot","body":"#.utf8)
        snapshot.append(try XCTUnwrap(ReviewWireTests.vector()["snapshot"]))
        snapshot.append(Data("}\n".utf8))
        feed.yield(snapshot)
        guard case .state(let state)? = await events.next() else { return XCTFail("no state") }
        XCTAssertEqual(state.host, "build-box")
        let reviews = await stream.reviews
        XCTAssertEqual(reviews.reviews.map(\.name), ["api-fix"])
    }

    /// An older desk (no `list` in its hello, no group on its rows) judges each session's clone
    /// whole: every branch pushed from it comes as a review card of every session there, under the
    /// session's one phone id.
    func testAnOlderDeskListsEachSessionsReviewOnce() async throws {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(line(#"{"kind":"hello","body":{"version":\#(PhoneStream.version),"binary":"matchblox","host":"desk","os":"linux","arch":"amd64","tmux":"3.4","phone":true,"panes":true}}"#))
        guard case .live(_, _, let list)? = await events.next() else { return XCTFail("no hello") }
        XCTAssertFalse(list)

        func card(_ id: String, _ pane: String, _ name: String, _ branch: String, _ state: String) -> String {
            #"{"id":"\#(id)","number":1,"pane":"\#(pane)","name":"\#(name)","branch":"\#(branch)","head":"9f3c1d2","state":"\#(state)","commits":2,"files":3,"added":40,"removed":5}"#
        }
        let api = "a1b2c3d4e5f6", billing = "0826bd707857"
        let reviews = [
            card(api, "%3", "api-fix", "feat-a", "pushed-unreviewed"),
            card(api, "%3", "api-fix", "feat-b", "pushed-unreviewed"),
            card(api, "%3", "api-fix", "api-fix", "waits"),
            card(billing, "%4", "billing", "feat-a", "pushed-unreviewed"),
            card(billing, "%4", "billing", "feat-b", "pushed-unreviewed"),
            card(billing, "%4", "billing", "billing", "cannot-read"),
        ].joined(separator: ",")
        let sessions = #"{"id":"\#(api)","number":1,"pane":"%3","name":"api-fix","agent":"claude","host":"desk","repo":"shop","word":"idle","busy":false,"status_at":"2026-11-29T09:40:00Z","turn_end":"2026-11-29T09:40:00Z"},{"id":"\#(billing)","number":2,"pane":"%4","name":"billing","agent":"claude","host":"desk","repo":"shop","word":"busy","busy":true,"status_at":"2026-11-29T09:44:00Z"}"#
        let snapshot = line(#"{"kind":"snapshot","body":{"host":"desk","at":"2026-11-29T09:45:00Z","sessions":[\#(sessions)],"reviews":[\#(reviews)]}}"#)
        for _ in 0..<3 {
            feed.yield(snapshot)
            guard case .state(let state)? = await events.next() else { return XCTFail("no state") }
            XCTAssertEqual(state.sessions.map(\.id), [api, billing])
        }
        let waiting = await stream.reviews.waiting
        XCTAssertEqual(waiting.map(\.id), [api, billing], "one review row per session, in the desk's order")
        XCTAssertEqual(waiting.map(\.branch), ["feat-a", "feat-a"], "a head pushed without review first, as the desk shows it")
    }

    func testAStreamEndSaysTheFeedReachesAgain() async {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        feed.finish()
        let ended = await events.next()
        XCTAssertEqual(ended, .reaching(since: endedAt, says: false))
        let end = await events.next()
        XCTAssertNil(end)
        let sent = await stream.send(PhoneAct(recID: "pick:%1", text: "{}", confirm: "y"), id: "a1")
        XCTAssertFalse(sent)
    }

    func testARefusalOfAGoneQuestionReadsAsGone() async {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        let gone = [
            "the session in %3 no longer asks",
            "the session asks another question now",
            "the session in %3 no longer waits on that question",
        ]
        for (i, err) in gone.enumerated() {
            feed.yield(result("a\(i)", err: err))
            let event = await events.next()
            XCTAssertEqual(event, .result(actID: "a\(i)", .gone(err)))
        }

        feed.yield(result("a9", err: "desk refused the answer: the session is held"))
        let failed = await events.next()
        XCTAssertEqual(failed, .result(actID: "a9", .failed("desk refused the answer: the session is held")))
    }

    /// The host's guard found the pane not showing the question: it typed nothing and said so
    /// only in `skipped`.
    func testASkippedPickIsNotSent() async {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        feed.yield(line(#"{"kind":"result","id":"a","body":{"act_id":"a","skipped":["the pane %3 does not show question 1"]}}"#))
        let skipped = await events.next()
        XCTAssertEqual(skipped, .result(actID: "a", .gone("the pane %3 does not show question 1")))

        feed.yield(line(#"{"kind":"result","id":"b","body":{"act_id":"b","skipped":["the session in %3 no longer waits on that question"]}}"#))
        let waits = await events.next()
        XCTAssertEqual(waits, .result(actID: "b", .gone("the session in %3 no longer waits on that question")))
    }

    func testAnyOtherSkipFails() async {
        let (stream, feed, _) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(phoneHello())
        _ = await events.next()

        feed.yield(line(#"{"kind":"result","id":"a","body":{"act_id":"a","skipped":["the pane %3 is gone","the agent left"]}}"#))
        let skipped = await events.next()
        XCTAssertEqual(skipped, .result(actID: "a", .failed("the pane %3 is gone; the agent left")))

        // Something was typed, so the question is not gone untouched.
        feed.yield(line(#"{"kind":"result","id":"b","body":{"act_id":"b","ran":[["send-keys","1"]],"skipped":["the pane %3 does not show question 2"]}}"#))
        let partly = await events.next()
        XCTAssertEqual(partly, .result(actID: "b", .failed("the pane %3 does not show question 2")))
    }

    func testNothingIsReadBeforeTheServiceHello() async {
        let (stream, feed, written) = open()
        var events = stream.events().makeAsyncIterator()
        feed.yield(line(#"{"kind":"snapshot","body":{"host":"desk","sessions":[]}}"#))
        feed.yield(phoneHello())
        let first = await events.next()
        XCTAssertEqual(first, .live(host: "desk", panes: false))
        let lines = await written.lines
        XCTAssertEqual(lines.count, 1)
    }
}
